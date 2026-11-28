package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"airlock/internal/core/config"
)

func newTestLDAP(t *testing.T, f *fakeLDAP, ca string, mut func(c *config.LDAPConfig)) *LDAP {
	t.Helper()
	pwFile := filepath.Join(t.TempDir(), "bind_pw")
	os.WriteFile(pwFile, []byte(f.bindPW+"\n"), 0o600)
	c := &config.LDAPConfig{DisplayName: "Active Directory", URLs: []string{f.url()}, CAFile: ca, BindDN: f.bindDN,
		BindPasswordFile: pwFile, BaseDN: "DC=corp,DC=test", UPNLogin: true, Timeout: "2s"}
	if mut != nil {
		mut(c)
	}
	if err := (&config.AuthConfig{LDAP: c}).Validate(); err != nil {
		t.Fatal(err)
	}
	l, err := NewLDAP(c, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func wantReason(t *testing.T, err error, base error, reason string) {
	t.Helper()
	if !errors.Is(err, base) || Reason(err) != reason {
		t.Fatalf("want %v/%s, got %v", base, reason, err)
	}
}

func TestLDAPSearchThenBind(t *testing.T) {
	pki := newPKI(t)
	f := startFake(t, pki, true)
	l := newTestLDAP(t, f, pki.caFile, nil)
	ctx := context.Background()

	id, err := l.CheckPassword(ctx, "carol.jensen", "Carol-pw-1")
	if err != nil {
		t.Fatal(err)
	}
	if id.Username != "carol.jensen" || id.DisplayName != "Carol Jensen" || id.Email != "carol@corp.test" || id.Provider != "ldap" {
		t.Fatalf("identity: %+v", id)
	}
	if n := len(f.binds); n != 2 || f.binds[0] != f.bindDN || f.binds[1] != "CN=Carol Jensen,OU=Staff,DC=corp,DC=test" {
		t.Fatalf("expected service bind then user bind, got %v", f.binds)
	}
	// UPN login resolves to the sAMAccountName.
	if id, err := l.CheckPassword(ctx, "carol.jensen@corp.test", "Carol-pw-1"); err != nil || id.Username != "carol.jensen" {
		t.Fatalf("upn login: %v %+v", err, id)
	}
	// Case-insensitive directory; the username is lower-cased by the username mapping, the raw value kept.
	if id, err := l.CheckPassword(ctx, "DAVE.OLSEN", "Dave-pw-1"); err != nil || id.Username != "dave.olsen" || id.RawUsername != "Dave.Olsen" {
		t.Fatalf("case: %v %+v", err, id)
	}

	_, err = l.CheckPassword(ctx, "carol.jensen", "nope")
	wantReason(t, err, ErrInvalid, "wrong_password")
	_, err = l.CheckPassword(ctx, "nobody", "x")
	wantReason(t, err, ErrInvalid, "unknown_user")
	_, err = l.CheckPassword(ctx, "mallory", "Mallory-pw-1")
	wantReason(t, err, ErrInvalid, "directory_account_disabled")
	_, err = l.CheckPassword(ctx, "twin", "Twin-pw-1")
	wantReason(t, err, ErrInvalid, "ambiguous_user")
	// Filter injection: the wildcard and parentheses are escaped, so nothing matches.
	for _, evil := range []string{"*", "carol*", "x)(sAMAccountName=carol.jensen", "carol.jensen)(|(a=*"} {
		_, err = l.CheckPassword(ctx, evil, "Carol-pw-1")
		wantReason(t, err, ErrInvalid, "unknown_user")
	}
	// An empty password must never reach the server (it would be an unauthenticated bind).
	before := len(f.binds)
	_, err = l.CheckPassword(ctx, "carol.jensen", "")
	wantReason(t, err, ErrInvalid, "empty_password")
	if len(f.binds) != before {
		t.Fatal("empty password was sent to the server")
	}

	// Without the AD check, the disabled flag is not read.
	l2 := newTestLDAP(t, f, pki.caFile, func(c *config.LDAPConfig) { no := false; c.ActiveDirectory = &no })
	if _, err := l2.CheckPassword(ctx, "mallory", "Mallory-pw-1"); err != nil {
		t.Fatalf("generic LDAP: %v", err)
	}
	// UPN login switched off: the UPN goes through the sAMAccountName filter and finds nobody.
	l3 := newTestLDAP(t, f, pki.caFile, func(c *config.LDAPConfig) { c.UPNLogin = false })
	_, err = l3.CheckPassword(ctx, "carol.jensen@corp.test", "Carol-pw-1")
	wantReason(t, err, ErrInvalid, "unknown_user")
}

func TestLDAPStartTLSAndFailover(t *testing.T) {
	pki := newPKI(t)
	f := startFake(t, pki, false)
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := "ldap://" + closed.Addr().String()
	closed.Close()
	l := newTestLDAP(t, f, pki.caFile, func(c *config.LDAPConfig) {
		c.StartTLS = true
		c.URLs = []string{dead, f.url()}
	})
	if _, err := l.CheckPassword(context.Background(), "carol.jensen", "Carol-pw-1"); err != nil {
		t.Fatalf("starttls + failover: %v", err)
	}
	if r := l.Check(context.Background()); !r.OK || r.Server != f.url() {
		t.Fatalf("reachability: %+v", r)
	}
}

func TestLDAPUnavailable(t *testing.T) {
	pki := newPKI(t)
	f := startFake(t, pki, true)
	ctx := context.Background()

	// Unknown CA: the TLS handshake fails, which counts as unreachable (never falls back to plain text).
	other := newPKI(t)
	l := newTestLDAP(t, f, other.caFile, nil)
	_, err := l.CheckPassword(ctx, "carol.jensen", "Carol-pw-1")
	wantReason(t, err, ErrUnavailable, "unreachable")

	// Wrong service account password.
	l = newTestLDAP(t, f, pki.caFile, nil)
	os.WriteFile(l.cfg.BindPasswordFile, []byte("wrong"), 0o600)
	_, err = l.CheckPassword(ctx, "carol.jensen", "Carol-pw-1")
	wantReason(t, err, ErrUnavailable, "service_bind_failed")
	if r := l.Check(ctx); r.OK || r.Error == "" {
		t.Fatalf("check should fail: %+v", r)
	}

	// Nothing listening at all; bounded by the timeout.
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := closed.Addr().String()
	closed.Close()
	l = newTestLDAP(t, f, pki.caFile, func(c *config.LDAPConfig) { c.URLs = []string{"ldaps://" + addr} })
	start := time.Now()
	_, err = l.CheckPassword(ctx, "carol.jensen", "Carol-pw-1")
	wantReason(t, err, ErrUnavailable, "unreachable")
	if time.Since(start) > 5*time.Second {
		t.Fatal("unreachable check took too long")
	}
}
