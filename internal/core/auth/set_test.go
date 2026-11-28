package auth

import (
	"context"
	"errors"
	"testing"
)

type fakeAccounts map[string]*Account

func (f fakeAccounts) Account(_ context.Context, u string) (*Account, error) { return f[u], nil }

type fakeExt struct {
	name   string
	people map[string]struct{ pw, canon string } // login -> password + canonical username
	calls  []string
	down   bool
}

func (f *fakeExt) Name() string               { return f.name }
func (f *fakeExt) DisplayName() string        { return "Active Directory" }
func (f *fakeExt) Capabilities() Capabilities { return Capabilities{Password: true} }
func (f *fakeExt) CheckPassword(_ context.Context, login, pw string) (*ExternalIdentity, error) {
	f.calls = append(f.calls, login)
	if f.down {
		return nil, fail(ErrUnavailable, f.name, "unreachable")
	}
	p, ok := f.people[login]
	if !ok {
		return nil, fail(ErrInvalid, f.name, "unknown_user")
	}
	if p.pw != pw {
		return nil, fail(ErrInvalid, f.name, "wrong_password")
	}
	return &ExternalIdentity{Provider: f.name, Username: p.canon, DisplayName: "X"}, nil
}

// fakeOIDC has no password check.
type fakeOIDC struct{}

func (fakeOIDC) Name() string               { return "oidc" }
func (fakeOIDC) DisplayName() string        { return "Entra ID" }
func (fakeOIDC) Capabilities() Capabilities { return Capabilities{WebRedirect: true} }

func TestSetRouting(t *testing.T) {
	accs := fakeAccounts{
		"admin":      {ID: 1, Username: "admin", Provider: "static", PasswordHash: HashPassword("local-pw")},
		"dave.olsen": {ID: 2, Username: "dave.olsen", Provider: "ldap"},
		"off":        {ID: 3, Username: "off", Provider: "ldap", Disabled: true},
		"offlocal":   {ID: 4, Username: "offlocal", Provider: "static", PasswordHash: HashPassword("local-pw"), Disabled: true},
		"olduser":    {ID: 5, Username: "olduser", Provider: "oidc"},
	}
	ext := &fakeExt{name: "ldap", people: map[string]struct{ pw, canon string }{
		"admin":           {"ad-pw", "admin"},
		"admin@corp.test": {"ad-pw", "admin"},
		"dave.olsen":      {"dave-pw", "dave.olsen"},
		"DAVE.OLSEN":      {"dave-pw", "Dave.Olsen"},
		"dave@corp.test":  {"dave-pw", "Dave.Olsen"},
		"carol.jensen":    {"carol-pw", "carol.jensen"},
		"off":             {"off-pw", "off"},
		"bad":             {"bad-pw", "Bad Name!"},
	}}
	s := &Set{Accounts: accs, External: ext}
	ctx := context.Background()

	type tc struct {
		login, pw string
		err       error
		reason    string
		user      string
		extCalled bool
	}
	cases := []tc{
		{"admin", "local-pw", nil, "", "admin", false},
		// A local account is never checked against the directory, even with the directory password.
		{"admin", "ad-pw", ErrInvalid, "wrong_password", "", false},
		{" Admin ", "local-pw", nil, "", "admin", false},
		{"offlocal", "local-pw", ErrDisabled, "account_disabled", "", false},
		{"offlocal", "wrong", ErrInvalid, "wrong_password", "", false},
		{"dave.olsen", "dave-pw", nil, "", "dave.olsen", true},
		{"DAVE.OLSEN", "dave-pw", nil, "", "dave.olsen", true},
		{"dave@corp.test", "dave-pw", nil, "", "dave.olsen", true},
		{"dave.olsen", "nope", ErrInvalid, "wrong_password", "", true},
		{"off", "off-pw", ErrDisabled, "account_disabled", "", true},
		{"carol.jensen", "carol-pw", ErrNoAccount, "no_account", "", true},
		{"nobody", "x", ErrInvalid, "unknown_user", "", true},
		// A UPN that resolves to a local account's name: rejected and flagged (Q39).
		{"admin@corp.test", "ad-pw", ErrMismatch, "provider_mismatch", "", true},
		// Authenticated, but the directory name can't be an Airlock username: a distinct error (shown only now).
		{"bad", "bad-pw", ErrBadUsername, "invalid_username", "", true},
		{"olduser", "x", ErrInvalid, "provider_not_configured", "", false},
		{"", "x", ErrInvalid, "unknown_user", "", false},
		{"carol.jensen\x00", "carol-pw", ErrInvalid, "unknown_user", "", false},
		{"admin\n", "local-pw", nil, "", "admin", false}, // trailing whitespace is trimmed
		{"ad\x01min", "local-pw", ErrInvalid, "unknown_user", "", false},
		{"\xff\xfe", "x", ErrInvalid, "unknown_user", "", false},
		// Unicode case mapping must not merge names: "İ" (U+0130) and the Kelvin sign are not "i" and "k".
		{"ADM\u0130N", "local-pw", ErrInvalid, "unknown_user", "", true},
		{"\u212Aaro", "x", ErrInvalid, "unknown_user", "", true},
	}
	for _, c := range cases {
		ext.calls = nil
		res, err := s.Password(ctx, c.login, c.pw)
		if c.err == nil && err != nil || c.err != nil && !errors.Is(err, c.err) || Reason(err) != c.reason {
			t.Errorf("%q/%q: want %v %q, got %v", c.login, c.pw, c.err, c.reason, err)
			continue
		}
		if c.user != "" && (res == nil || res.Account == nil || res.Account.Username != c.user) {
			t.Errorf("%q: want account %s, got %+v", c.login, c.user, res)
		}
		if (len(ext.calls) > 0) != c.extCalled {
			t.Errorf("%q: directory called=%v, want %v", c.login, ext.calls, c.extCalled)
		}
	}
	// No account: the identity is handed back for the access request.
	res, err := s.Password(ctx, "carol.jensen", "carol-pw")
	if !errors.Is(err, ErrNoAccount) || res == nil || res.External == nil || res.External.Username != "carol.jensen" {
		t.Fatalf("no account: %v %+v", err, res)
	}
	// Directory down: local accounts still work, directory accounts report unavailable.
	ext.down = true
	if _, err := s.Password(ctx, "admin", "local-pw"); err != nil {
		t.Fatalf("local admin must not need the directory: %v", err)
	}
	if _, err := s.Password(ctx, "dave.olsen", "dave-pw"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want unavailable, got %v", err)
	}

	// Static only: unknown users never reach a provider.
	s2 := &Set{Accounts: accs}
	if _, err := s2.Password(ctx, "carol.jensen", "carol-pw"); !errors.Is(err, ErrInvalid) || Reason(err) != "unknown_user" {
		t.Fatalf("static only: %v", err)
	}
	if _, err := s2.Password(ctx, "dave.olsen", "dave-pw"); Reason(err) != "provider_not_configured" {
		t.Fatalf("static only, ldap account: %v", err)
	}
	// OIDC mode: OIDC accounts have no password login.
	s3 := &Set{Accounts: accs, External: fakeOIDC{}}
	if _, err := s3.Password(ctx, "olduser", "x"); !errors.Is(err, ErrUseKey) {
		t.Fatalf("oidc password: %v", err)
	}
	if s3.ProviderName("oidc") != "Entra ID" || s3.ProviderName("static") != "Local" || s3.ProviderName("ldap") != "ldap" {
		t.Fatal("provider names")
	}
}
