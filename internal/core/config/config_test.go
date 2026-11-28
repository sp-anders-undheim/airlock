package config

import (
	"strings"
	"testing"
)

const sample = `{
  // demo
  "registry": {"allow": ["registry:5000/"]},
  "settings": {"session.idle_timeout": "300s", /* inline */ "motd": "hi // there"},
  "users": [{"username": "alice", "roles": ["user"], "password_file": "/x"}],
  "images": [{"name": "base", "repository": "registry:5000/airlock/base",
              "tags": [{"tag": "latest"}, {"tag": "1.0", "deprecated": true, "eol": "2027-01-31"}]}]
}`

func TestParse(t *testing.T) {
	f, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Settings["session.idle_timeout"]) != `"5m"` || string(f.Settings["motd"]) != `"hi // there"` {
		t.Fatalf("settings not normalized: %s", f.Settings["session.idle_timeout"])
	}
	if f.Runtime.Driver != "docker" || len(f.Storage.Pools) != 1 || f.Storage.Pools[0].Name != "main" {
		t.Fatal("defaults")
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"unknown setting": `{"settings": {"nope": 1}}`,
		"bad user":        `{"users": [{"username": "Al ice"}]}`,
		"dup image":       `{"images": [{"name":"a","repository":"r/a"},{"name":"a","repository":"r/a"}]}`,
		"registry":        `{"registry":{"allow":["registry:5000/"]},"images":[{"name":"a","repository":"docker.io/x"}]}`,
		"repo with tag":   `{"images":[{"name":"a","repository":"r/a:1"}]}`,
		"eol":             `{"images":[{"name":"a","repository":"r/a","tags":[{"tag":"1","eol":"31.12.2026"}]}]}`,
		"unknown field":   `{"userz": []}`,
		"two pools":       `{"storage":{"pools":[{"name":"a"},{"name":"b"}]}}`,
	}
	for name, in := range cases {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestRepository(t *testing.T) {
	for _, r := range []string{"registry:5000/airlock/base", "ghcr.io/org/img", "alpine"} {
		if !ValidRepository(r) {
			t.Error(r)
		}
	}
	for _, r := range []string{"registry:5000/airlock/base:1", "x@sha256:abc", strings.Repeat("a", 300), "UPPER/x"} {
		if ValidRepository(r) {
			t.Error(r)
		}
	}
}

const ldapOK = `"ldap": {"display_name": "Active Directory", "urls": ["ldaps://dc1:636"], "bind_dn": "CN=svc",
  "bind_password_file": "/s/pw", "base_dn": "DC=corp"}`

func TestAuthLDAP(t *testing.T) {
	f, err := Parse([]byte(`{"server": {"web_url": "https://airlock.example.com/"}, "auth": {` + ldapOK + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	l := f.Auth.LDAP
	if f.Auth.External() != "ldap" || l.UserFilter != DefaultLDAPUserFilter || l.Attributes.Username != "sAMAccountName" ||
		!l.IsActiveDirectory() || l.TimeoutDur.Seconds() != 5 || f.Server.WebURL != "https://airlock.example.com" {
		t.Fatalf("defaults not applied: %+v %q", l, f.Server.WebURL)
	}
	if f, err := Parse([]byte(`{}`)); err != nil || f.Auth.External() != "" {
		t.Fatal("no auth section must mean static only")
	}
}

func TestAuthErrors(t *testing.T) {
	ldap := func(extra string) string {
		return `{"auth": {"ldap": {"urls": ["ldaps://dc1"], "bind_dn": "x", "bind_password_file": "/f", "base_dn": "b"` + extra + `}}}`
	}
	cases := map[string]string{
		"both providers":   `{"auth": {` + ldapOK + `, "oidc": {"issuer": "https://idp", "client_id": "a", "client_secret_file": "/f", "redirect_url": "https://a/cb"}}}`,
		"oidc http":        `{"auth": {"oidc": {"issuer": "http://idp", "client_id": "a", "client_secret_file": "/f", "redirect_url": "https://a/cb"}}}`,
		"oidc no redirect": `{"auth": {"oidc": {"issuer": "https://idp", "client_id": "a", "client_secret_file": "/f"}}}`,
		"plain ldap":       `{"auth": {"ldap": {"urls": ["ldap://dc1"], "bind_dn": "x", "bind_password_file": "/f", "base_dn": "b"}}}`,
		"starttls+ldaps":   ldap(`, "start_tls": true`),
		"no urls":          `{"auth": {"ldap": {"bind_dn": "x", "bind_password_file": "/f", "base_dn": "b"}}}`,
		"inline password":  `{"auth": {"ldap": {"urls": ["ldaps://dc1"], "bind_dn": "x", "bind_password": "secret", "base_dn": "b"}}}`,
		"no password file": `{"auth": {"ldap": {"urls": ["ldaps://dc1"], "bind_dn": "x", "base_dn": "b"}}}`,
		"filter":           ldap(`, "user_filter": "(uid=x)"`),
		"timeout":          ldap(`, "timeout": "2h"`),
		"scheme":           `{"auth": {"ldap": {"urls": ["http://dc1"], "bind_dn": "x", "bind_password_file": "/f", "base_dn": "b"}}}`,
		"web_url":          `{"server": {"web_url": "airlock.example.com"}}`,
		"oidc secret":      `{"auth": {"oidc": {"issuer": "https://idp", "client_id": "a"}}}`,
	}
	for name, in := range cases {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	_, err := Parse([]byte(cases["both providers"]))
	if err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("both providers: unclear error %v", err)
	}
	for _, ok := range []string{ldap(`, "start_tls": true, "urls": ["ldap://dc1"]`), ldap(`, "insecure": true, "urls": ["ldap://dc1"]`)} {
		if _, err := Parse([]byte(ok)); err != nil {
			t.Errorf("expected ok: %v", err)
		}
	}
}

func TestAuthOIDC(t *testing.T) {
	f, err := Parse([]byte(`{"auth": {"oidc": {"display_name": "Entra ID", "issuer": "https://login.example.com/t/v2.0/", "client_id": "a",
		"client_secret_file": "/f", "redirect_url": "https://airlock.example.com/login/oidc/callback"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	o := f.Auth.OIDC
	if f.Auth.External() != "oidc" || o.Issuer != "https://login.example.com/t/v2.0" || o.UsernameClaim != "preferred_username" ||
		o.DiscoveryURL != "https://login.example.com/t/v2.0/.well-known/openid-configuration" || len(o.Scopes) != 3 {
		t.Fatalf("defaults: %+v", o)
	}
	if _, err := Parse([]byte(`{"auth": {"oidc": {"issuer": "http://kc:8080/realms/a", "insecure": true, "client_id": "a",
		"client_secret_file": "/f", "redirect_url": "http://localhost:8080/login/oidc/callback"}}}`)); err != nil {
		t.Fatalf("insecure dev issuer: %v", err)
	}
}

func TestUsernames(t *testing.T) {
	for _, u := range []string{"alice", "carol.jensen", "svc-x_1", "a"} {
		if !ValidUsername(u) {
			t.Error(u)
		}
	}
	for _, u := range []string{"Carol", "carol.", "a..b", ".a", "1a", "a b", "a@b", strings.Repeat("a", 33)} {
		if ValidUsername(u) {
			t.Error(u)
		}
	}
}

func TestUsernameMappingAndSCIM(t *testing.T) {
	m := UsernameMapping{StripDomains: []string{"@Corp.Example"}}
	if err := m.validate(); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"Carol.Jensen@corp.example": "carol.jensen",
		"carol@other.example":       "carol@other.example", // unlisted domain: kept (and invalid as a username)
		" bob ":                     "bob",
		"@corp.example":             "@corp.example",
		"E2E.K\u0130X@corp.example": "e2e.k\u0130x", // only ASCII is folded: İ stays (and the name is invalid)
		"\u212Aim":                  "\u212Aim",
	} {
		if got := m.Map(in); got != want {
			t.Errorf("Map(%q) = %q, want %q", in, got, want)
		}
	}
	if err := (&UsernameMapping{StripDomains: []string{"nodot"}}).validate(); err == nil {
		t.Error("a domain without a dot must be refused")
	}
	if err := (&AuthConfig{SCIM: &SCIMConfig{TokenFile: "/x"}}).Validate(); err == nil {
		t.Error("SCIM without an external provider must be refused")
	}
}

func TestReservedUsernames(t *testing.T) {
	for _, n := range []string{"root", "nobody", "www-data", "systemd-network"} {
		if ValidUsername(n) {
			t.Errorf("%s must be reserved", n)
		}
	}
	if !ValidUsername("rootkit.fan") || !ValidUsername("carol.jensen") {
		t.Error("ordinary names must stay valid")
	}
}
