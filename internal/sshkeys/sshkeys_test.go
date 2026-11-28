package sshkeys

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func authLine(t *testing.T, k any, comment string) string {
	t.Helper()
	pub, err := ssh.NewPublicKey(k)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		s += " " + comment
	}
	return s
}

func TestValidKeys(t *testing.T) {
	edPub, _, _ := ed25519.GenerateKey(rand.Reader)
	ec, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	for _, tc := range []struct {
		line  string
		label string
		bits  int
	}{
		{authLine(t, edPub, "alice@laptop"), "ED25519", 256},
		{authLine(t, &ec.PublicKey, "ec"), "ECDSA", 384},
		{authLine(t, &rk.PublicKey, ""), "RSA", 2048},
	} {
		k, err := Parse("  " + tc.line + "  ")
		if err != nil {
			t.Fatalf("%s: %v", tc.label, err)
		}
		if k.Label != tc.label || k.Bits != tc.bits || !strings.HasPrefix(k.Fingerprint, "SHA256:") {
			t.Fatalf("%+v", k)
		}
		if strings.Contains(k.Canonical, "alice@laptop") {
			t.Fatal("canonical must not contain the comment")
		}
	}
	k, _ := Parse(authLine(t, edPub, "alice@laptop"))
	if k.Comment != "alice@laptop" || DefaultTitle(k.Comment) != "alice@laptop" {
		t.Fatal("comment")
	}
}

func TestRejected(t *testing.T) {
	edPub, _, _ := ed25519.GenerateKey(rand.Reader)
	small, _ := rsa.GenerateKey(rand.Reader, 1024)
	good := authLine(t, edPub, "c")
	cases := map[string]string{
		"private":     "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----",
		"rsa private": "-----BEGIN RSA PRIVATE KEY-----",
		"dsa":         "ssh-dss AAAAB3NzaC1kc3MAAACBAP comment",
		"cert":        "ssh-ed25519-cert-v01@openssh.com AAAAIHNzaC1lZDI1NTE5LWNlcnQ= c",
		"options":     `from="10.0.0.1",no-pty ` + good,
		"command":     `command="/bin/true" ` + good,
		"small rsa":   authLine(t, &small.PublicKey, "x"),
		"garbage":     "ssh-ed25519 not-base64!!",
		"unknown":     "ssh-foo AAAA",
		"two keys":    good + "\n" + good,
		"empty":       "   ",
	}
	for name, line := range cases {
		_, err := Parse(line)
		if err == nil || !IsUserError(err) {
			t.Errorf("%s: expected user error, got %v", name, err)
		}
	}
	if _, err := Parse(cases["private"]); err.Error() != PrivateKeyMsg {
		t.Errorf("private key message: %v", err)
	}
}

func TestTitle(t *testing.T) {
	if _, err := CleanTitle(""); err == nil {
		t.Fatal("empty")
	}
	if _, err := CleanTitle(strings.Repeat("x", 65)); err == nil {
		t.Fatal("long")
	}
	if s, err := CleanTitle(" yubikey "); err != nil || s != "yubikey" {
		t.Fatal(s, err)
	}
	if len([]rune(DefaultTitle(strings.Repeat("é", 80)))) != 64 {
		t.Fatal("default title truncation")
	}
}
