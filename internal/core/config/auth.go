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
	SCIM *SCIMConfig `json:"scim"`
}

// SCIMConfig enables the SCIM 2.0 service provider (B7): the IdP provisions accounts of the external provider.
type SCIMConfig struct {
	// TokenFile holds the bearer token the IdP sends; read on every request so it can be rotated.
	TokenFile string `json:"token_file"`
}

// UsernameMapping turns the provider's username into an Airlock username (B9): e.g. a UPN
// carol.jensen@corp.example becomes carol.jensen when corp.example is listed. A name with an unlisted domain stays
// as it is (and is invalid, because Airlock usernames can't contain "@").
type UsernameMapping struct {
	StripDomains []string `json:"strip_domains"`
}

// LDAPConfig is the LDAP / Active Directory provider (stage B2).
type LDAPConfig struct {
	DisplayName      string          `json:"display_name"`
	URLs             []string        `json:"urls"`
	StartTLS         bool            `json:"start_tls"`
	Insecure         bool            `json:"insecure"` // allows plain ldap:// without TLS (dev only)
	CAFile           string          `json:"ca_file"`
	TLSServerName    string          `json:"tls_server_name"`
	BindDN           string          `json:"bind_dn"`
	BindPasswordFile string          `json:"bind_password_file"`
	BaseDN           string          `json:"base_dn"`
	UserFilter       string          `json:"user_filter"`
	UPNLogin         bool            `json:"upn_login"`
	UPNFilter        string          `json:"upn_filter"`
	ActiveDirectory  *bool           `json:"active_directory"`
	Attributes       LDAPAttributes  `json:"attributes"`
	Timeout          string          `json:"timeout"`
	UsernameMapping  UsernameMapping `json:"username_mapping"`

	TimeoutDur time.Duration `json:"-"`
}

// LDAPAttributes maps directory attributes to the Airlock user.
type LDAPAttributes struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

// OIDCConfig is the OIDC provider for the web (stage B3): authorization code flow with PKCE.
type OIDCConfig struct {
	DisplayName string `json:"display_name"`
	// Issuer must equal the "iss" claim and the discovery document's issuer.
	Issuer string `json:"issuer"`
	// DiscoveryURL overrides where the Core fetches /.well-known/openid-configuration (e.g. a container-network
	// name when the browser and the Core reach the IdP under different names). Default: issuer + well-known path.
	DiscoveryURL     string          `json:"discovery_url"`
	ClientID         string          `json:"client_id"`
	ClientSecretFile string          `json:"client_secret_file"`
	RedirectURL      string          `json:"redirect_url"` // the web gateway's /login/oidc/callback as the browser sees it
	Scopes           []string        `json:"scopes"`
	UsernameClaim    string          `json:"username_claim"`
	CAFile           string          `json:"ca_file"`
	Insecure         bool            `json:"insecure"` // allows http:// issuer and discovery URLs (dev only)
	Timeout          string          `json:"timeout"`
	UsernameMapping  UsernameMapping `json:"username_mapping"`
	// IDPLogout sends the browser to the IdP's end_session_endpoint on sign-out (RP-initiated logout, B9).
	IDPLogout bool `json:"idp_logout"`
	// PostLogoutRedirectURL is where the IdP sends the browser back to (default: server.web_url + "/login").
	PostLogoutRedirectURL string `json:"post_logout_redirect_url"`

	TimeoutDur time.Duration `json:"-"`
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
	if a.SCIM != nil {
		if a.External() == "" {
			return fmt.Errorf("auth.scim: needs an external provider (ldap or oidc); SCIM accounts belong to it")
		}
		if a.SCIM.TokenFile == "" {
			return fmt.Errorf("auth.scim: token_file is required")
		}
	}
	return nil
}

func (m *UsernameMapping) validate() error {
	for i, d := range m.StripDomains {
		d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
		if !strings.Contains(d, ".") || strings.ContainsAny(d, "@ /") {
			return fmt.Errorf("username_mapping.strip_domains: bad domain %q", m.StripDomains[i])
		}
		m.StripDomains[i] = d
	}
	return nil
}

// Map applies the mapping to a provider username: trimmed, lower-cased, a listed domain stripped.
func (m UsernameMapping) Map(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if at := strings.LastIndexByte(name, '@'); at > 0 {
		for _, d := range m.StripDomains {
			if name[at+1:] == d {
				return name[:at]
			}
		}
	}
	return name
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
	if err := l.UsernameMapping.validate(); err != nil {
		return err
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
	o.Issuer = strings.TrimRight(o.Issuer, "/")
	for name, raw := range map[string]string{"issuer": o.Issuer, "discovery_url": o.DiscoveryURL, "redirect_url": o.RedirectURL} {
		if raw == "" && name != "issuer" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return fmt.Errorf("%s must be an https:// URL", name)
		}
		if u.Scheme == "http" && !o.Insecure && name != "redirect_url" {
			return fmt.Errorf("%s: plain http needs insecure: true (dev only)", name)
		}
	}
	if o.RedirectURL == "" {
		return fmt.Errorf("redirect_url is required (the web gateway's /login/oidc/callback)")
	}
	if o.DiscoveryURL == "" {
		o.DiscoveryURL = o.Issuer + "/.well-known/openid-configuration"
	}
	if o.ClientID == "" || o.ClientSecretFile == "" {
		return fmt.Errorf("client_id and client_secret_file are required")
	}
	o.TimeoutDur = 10 * time.Second
	if o.Timeout != "" {
		d, err := time.ParseDuration(o.Timeout)
		if err != nil || d < 500*time.Millisecond || d > time.Minute {
			return fmt.Errorf("timeout must be a duration between 500ms and 1m")
		}
		o.TimeoutDur = d
	}
	if err := o.UsernameMapping.validate(); err != nil {
		return err
	}
	if o.PostLogoutRedirectURL != "" {
		if u, err := url.Parse(o.PostLogoutRedirectURL); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return fmt.Errorf("post_logout_redirect_url must be an absolute http(s) URL")
		}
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
