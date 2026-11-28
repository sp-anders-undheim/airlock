package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// AuthConfig selects the external auth provider next to the always-on static provider (Q39). At most one of LDAP
// and OIDC may be set. The section is bootstrap-only: it is read at start-up and a change needs a Core restart,
// because it references secret files that only the Core reads (Arch §1, §9).
type AuthConfig struct {
	LDAP *LDAPConfig `json:"ldap"`
	OIDC *OIDCConfig `json:"oidc"`
}

// LDAPConfig is the LDAP / Active Directory provider (stage B2).
type LDAPConfig struct {
	DisplayName      string         `json:"display_name"`
	URLs             []string       `json:"urls"`
	StartTLS         bool           `json:"start_tls"`
	Insecure         bool           `json:"insecure"` // allows plain ldap:// without TLS (dev only)
	CAFile           string         `json:"ca_file"`
	TLSServerName    string         `json:"tls_server_name"`
	BindDN           string         `json:"bind_dn"`
	BindPasswordFile string         `json:"bind_password_file"`
	BaseDN           string         `json:"base_dn"`
	UserFilter       string         `json:"user_filter"`
	UPNLogin         bool           `json:"upn_login"`
	UPNFilter        string         `json:"upn_filter"`
	ActiveDirectory  *bool          `json:"active_directory"`
	Attributes       LDAPAttributes `json:"attributes"`
	Timeout          string         `json:"timeout"`

	TimeoutDur time.Duration `json:"-"`
}

// LDAPAttributes maps directory attributes to the Airlock user.
type LDAPAttributes struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

// OIDCConfig is the OIDC provider (stage B3). Implemented in work item 04; validated here so that the
// "only one external provider" rule (Q39) holds from the start.
type OIDCConfig struct {
	DisplayName      string   `json:"display_name"`
	Issuer           string   `json:"issuer"`
	ClientID         string   `json:"client_id"`
	ClientSecretFile string   `json:"client_secret_file"`
	RedirectURL      string   `json:"redirect_url"`
	Scopes           []string `json:"scopes"`
	UsernameClaim    string   `json:"username_claim"`
	CAFile           string   `json:"ca_file"`
}

// Default AD filters. {user} is replaced by the escaped login name.
const (
	DefaultLDAPUserFilter = "(&(objectClass=user)(sAMAccountName={user}))"
	DefaultLDAPUPNFilter  = "(&(objectClass=user)(userPrincipalName={user}))"
)

// External returns the name of the configured external provider ("ldap", "oidc" or "").
func (a *AuthConfig) External() string {
	switch {
	case a.LDAP != nil:
		return "ldap"
	case a.OIDC != nil:
		return "oidc"
	}
	return ""
}

// Validate checks the section and applies defaults.
func (a *AuthConfig) Validate() error {
	if a.LDAP != nil && a.OIDC != nil {
		return fmt.Errorf("auth: configure at most one external provider (ldap or oidc), not both (Q39)")
	}
	if a.LDAP != nil {
		if err := a.LDAP.validate(); err != nil {
			return fmt.Errorf("auth.ldap: %w", err)
		}
	}
	if a.OIDC != nil {
		if err := a.OIDC.validate(); err != nil {
			return fmt.Errorf("auth.oidc: %w", err)
		}
	}
	return nil
}

func (l *LDAPConfig) validate() error {
	if l.DisplayName == "" {
		l.DisplayName = "Directory"
	}
	if len(l.URLs) == 0 {
		return fmt.Errorf("urls: at least one server URL is required")
	}
	for _, s := range l.URLs {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return fmt.Errorf("urls: bad URL %q", s)
		}
		switch u.Scheme {
		case "ldaps":
			if l.StartTLS {
				return fmt.Errorf("urls: start_tls is for ldap:// URLs, not %q", s)
			}
		case "ldap":
			if !l.StartTLS && !l.Insecure {
				return fmt.Errorf("urls: plain %q needs start_tls: true (or insecure: true, dev only)", s)
			}
		default:
			return fmt.Errorf("urls: %q must start with ldaps:// or ldap://", s)
		}
	}
	if l.BindDN == "" || l.BindPasswordFile == "" {
		return fmt.Errorf("bind_dn and bind_password_file are required (search, then bind)")
	}
	if l.BaseDN == "" {
		return fmt.Errorf("base_dn is required")
	}
	if l.UserFilter == "" {
		l.UserFilter = DefaultLDAPUserFilter
	}
	if l.UPNFilter == "" {
		l.UPNFilter = DefaultLDAPUPNFilter
	}
	for name, f := range map[string]string{"user_filter": l.UserFilter, "upn_filter": l.UPNFilter} {
		if !strings.Contains(f, "{user}") || !strings.HasPrefix(f, "(") || !strings.HasSuffix(f, ")") {
			return fmt.Errorf("%s must be a parenthesised LDAP filter containing {user}", name)
		}
	}
	if l.ActiveDirectory == nil {
		t := true
		l.ActiveDirectory = &t
	}
	if l.Attributes.Username == "" {
		l.Attributes.Username = "sAMAccountName"
	}
	if l.Attributes.DisplayName == "" {
		l.Attributes.DisplayName = "displayName"
	}
	if l.Attributes.Email == "" {
		l.Attributes.Email = "mail"
	}
	l.TimeoutDur = 5 * time.Second
	if l.Timeout != "" {
		d, err := time.ParseDuration(l.Timeout)
		if err != nil || d < 100*time.Millisecond || d > time.Minute {
			return fmt.Errorf("timeout must be a duration between 100ms and 1m")
		}
		l.TimeoutDur = d
	}
	return nil
}

// IsActiveDirectory reports whether AD specifics (userAccountControl) apply.
func (l *LDAPConfig) IsActiveDirectory() bool { return l.ActiveDirectory == nil || *l.ActiveDirectory }

func (o *OIDCConfig) validate() error {
	if o.DisplayName == "" {
		o.DisplayName = "SSO"
	}
	u, err := url.Parse(o.Issuer)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("issuer must be an https:// URL")
	}
	if o.ClientID == "" || o.ClientSecretFile == "" {
		return fmt.Errorf("client_id and client_secret_file are required")
	}
	if o.UsernameClaim == "" {
		o.UsernameClaim = "preferred_username"
	}
	if len(o.Scopes) == 0 {
		o.Scopes = []string{"openid", "profile", "email"}
	}
	return nil
}

// SameAuth reports whether two auth sections are equal (used to warn when a hot reload changes them).
func SameAuth(a, b AuthConfig) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
