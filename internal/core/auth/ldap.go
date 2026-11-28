package auth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"airlock/internal/core/config"
)

// adAccountDisable is the ACCOUNTDISABLE bit of userAccountControl.
const adAccountDisable = 0x2

// LDAP is the LDAP / Active Directory provider (stage B2): a service account binds and searches for the user,
// then the Core binds as the found DN with the given password. LDAPS or StartTLS only, unless insecure is set.
type LDAP struct {
	cfg *config.LDAPConfig
	tls *tls.Config
	Log *slog.Logger
	now func() time.Time
}

var (
	_ External        = (*LDAP)(nil)
	_ PasswordChecker = (*LDAP)(nil)
)

// NewLDAP builds the provider. The CA file is read once; the bind password file is read on every login, so a
// rotated secret works without a restart.
func NewLDAP(cfg *config.LDAPConfig, log *slog.Logger) (*LDAP, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: cfg.TLSServerName}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("auth.ldap.ca_file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("auth.ldap.ca_file: no PEM certificates in %s", cfg.CAFile)
		}
		tc.RootCAs = pool
	}
	if _, err := os.Stat(cfg.BindPasswordFile); err != nil {
		return nil, fmt.Errorf("auth.ldap.bind_password_file: %w", err)
	}
	if log == nil {
		log = slog.Default()
	}
	return &LDAP{cfg: cfg, tls: tc, Log: log, now: time.Now}, nil
}

func (l *LDAP) Name() string        { return ProviderLDAP }
func (l *LDAP) DisplayName() string { return l.cfg.DisplayName }
func (l *LDAP) Capabilities() Capabilities {
	return Capabilities{Password: true, PublicKey: true}
}

// Config returns the provider's configuration (no secrets in it, only file paths).
func (l *LDAP) Config() *config.LDAPConfig { return l.cfg }

func isNetwork(err error) bool {
	return ldap.IsErrorWithCode(err, ldap.ErrorNetwork)
}

// connect dials the configured servers in order and returns the first working connection.
func (l *LDAP) connect() (*ldap.Conn, string, error) {
	var lastErr error
	for _, raw := range l.cfg.URLs {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		tc := l.tls.Clone()
		if tc.ServerName == "" {
			tc.ServerName = u.Hostname()
		}
		conn, err := ldap.DialURL(raw, ldap.DialWithDialer(&net.Dialer{Timeout: l.cfg.TimeoutDur}), ldap.DialWithTLSConfig(tc))
		if err != nil {
			lastErr = err
			continue
		}
		conn.SetTimeout(l.cfg.TimeoutDur)
		if u.Scheme == "ldap" && l.cfg.StartTLS {
			if err := conn.StartTLS(tc); err != nil {
				conn.Close()
				lastErr = err
				continue
			}
		}
		return conn, raw, nil
	}
	return nil, "", lastErr
}

func (l *LDAP) unavailable(reason string, err error) error {
	l.Log.Warn("ldap unavailable", "reason", reason, "error", fmt.Sprint(err))
	return fail(ErrUnavailable, ProviderLDAP, reason)
}

// serviceBind connects and binds as the service account.
func (l *LDAP) serviceBind() (*ldap.Conn, error) {
	pw, err := os.ReadFile(l.cfg.BindPasswordFile)
	if err != nil {
		return nil, l.unavailable("bind_password_file", err)
	}
	conn, _, err := l.connect()
	if err != nil {
		return nil, l.unavailable("unreachable", err)
	}
	if err := conn.Bind(l.cfg.BindDN, strings.TrimSpace(string(pw))); err != nil {
		conn.Close()
		if isNetwork(err) {
			return nil, l.unavailable("unreachable", err)
		}
		return nil, l.unavailable("service_bind_failed", err)
	}
	return conn, nil
}

func (l *LDAP) attrs() []string {
	a := []string{l.cfg.Attributes.Username, l.cfg.Attributes.DisplayName, l.cfg.Attributes.Email}
	if l.cfg.IsActiveDirectory() {
		a = append(a, "userAccountControl")
	}
	return a
}

// CheckPassword implements PasswordChecker: search, then bind.
func (l *LDAP) CheckPassword(ctx context.Context, login, password string) (*ExternalIdentity, error) {
	if password == "" {
		// An LDAP simple bind with an empty password is an unauthenticated bind and "succeeds" (RFC 4513 §5.1.2).
		return nil, fail(ErrInvalid, ProviderLDAP, "empty_password")
	}
	if login == "" || len(login) > 256 || strings.ContainsRune(login, 0) {
		return nil, fail(ErrInvalid, ProviderLDAP, "unknown_user")
	}
	conn, err := l.serviceBind()
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	filter := l.cfg.UserFilter
	if l.cfg.UPNLogin && strings.Contains(login, "@") {
		filter = l.cfg.UPNFilter
	}
	filter = strings.ReplaceAll(filter, "{user}", ldap.EscapeFilter(login))
	timeLimit := int(l.cfg.TimeoutDur.Seconds())
	if timeLimit < 1 {
		timeLimit = 1
	}
	res, err := conn.Search(ldap.NewSearchRequest(l.cfg.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, timeLimit, false,
		filter, l.attrs(), nil))
	switch {
	case ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) || (err == nil && len(res.Entries) > 1):
		return nil, fail(ErrInvalid, ProviderLDAP, "ambiguous_user")
	case err != nil && isNetwork(err):
		return nil, l.unavailable("unreachable", err)
	case err != nil:
		return nil, l.unavailable("search_failed", err)
	case len(res.Entries) == 0:
		return nil, fail(ErrInvalid, ProviderLDAP, "unknown_user")
	}
	e := res.Entries[0]
	if l.cfg.IsActiveDirectory() {
		if uac, err := strconv.ParseInt(e.GetAttributeValue("userAccountControl"), 10, 64); err == nil && uac&adAccountDisable != 0 {
			// AD refuses the bind anyway; the person gets the generic message (Q44), the reason goes to the audit log.
			return nil, fail(ErrInvalid, ProviderLDAP, "directory_account_disabled")
		}
	}
	if err := conn.Bind(e.DN, password); err != nil {
		switch {
		case ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials):
			return nil, fail(ErrInvalid, ProviderLDAP, "wrong_password")
		case isNetwork(err):
			return nil, l.unavailable("unreachable", err)
		}
		return nil, fail(ErrInvalid, ProviderLDAP, "bind_refused")
	}
	raw := e.GetAttributeValue(l.cfg.Attributes.Username)
	id := &ExternalIdentity{Provider: ProviderLDAP, Username: l.cfg.UsernameMapping.Map(raw), RawUsername: raw, DN: e.DN,
		DisplayName: e.GetAttributeValue(l.cfg.Attributes.DisplayName), Email: e.GetAttributeValue(l.cfg.Attributes.Email)}
	if id.Username == "" {
		return nil, fail(ErrInvalid, ProviderLDAP, "no_username_attribute")
	}
	return id, nil
}

// Reachability is the result of a provider check for the admin view.
type Reachability struct {
	OK        bool      `json:"ok"`
	Server    string    `json:"server,omitempty"`
	Millis    int64     `json:"ms"`
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// Check connects, binds as the service account and reads the search base (admin "Sign-in providers" status).
func (l *LDAP) Check(ctx context.Context) Reachability {
	start := l.now()
	r := Reachability{CheckedAt: start.UTC()}
	pw, err := os.ReadFile(l.cfg.BindPasswordFile)
	if err != nil {
		r.Error = "bind password file unreadable"
		return r
	}
	conn, server, err := l.connect()
	if err != nil {
		r.Error = "unreachable: " + errText(err)
		return r
	}
	defer conn.Close()
	r.Server = server
	if err := conn.Bind(l.cfg.BindDN, strings.TrimSpace(string(pw))); err != nil {
		r.Error = "service account bind failed: " + errText(err)
		return r
	}
	if _, err := conn.Search(ldap.NewSearchRequest(l.cfg.BaseDN, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 5, false,
		"(objectClass=*)", []string{"1.1"}, nil)); err != nil {
		r.Error = "search base not readable: " + errText(err)
		return r
	}
	r.OK = true
	r.Millis = l.now().Sub(start).Milliseconds()
	return r
}

func errText(err error) string {
	var le *ldap.Error
	if errors.As(err, &le) && le.Err != nil {
		return le.Err.Error()
	}
	return err.Error()
}
