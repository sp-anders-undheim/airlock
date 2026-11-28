// Package sshkeys validates user-supplied SSH public keys (UX §2.8, Arch §3.1). The Core's check is authoritative;
// the SSH gateway uses the same function for its quick pre-check.
package sshkeys

import (
	"crypto/ecdsa"
	"crypto/rsa"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// MaxTitle is the maximum title length.
const MaxTitle = 64

// Key is a validated public key.
type Key struct {
	Type        string // e.g. ssh-ed25519
	Label       string // e.g. ED25519
	Bits        int
	Canonical   string // "<type> <base64>" without options or comment
	Fingerprint string // SHA256:...
	Comment     string
	Public      ssh.PublicKey `json:"-"`
}

// Error is a user-facing validation error.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func fail(msg string) error { return &Error{Msg: msg} }

// PrivateKeyMsg is shown when someone pastes a private key.
const PrivateKeyMsg = "This looks like a private key. Never paste it anywhere. Paste the .pub file."

var allowed = map[string]string{
	ssh.KeyAlgoED25519:    "ED25519",
	ssh.KeyAlgoECDSA256:   "ECDSA",
	ssh.KeyAlgoECDSA384:   "ECDSA",
	ssh.KeyAlgoECDSA521:   "ECDSA",
	ssh.KeyAlgoRSA:        "RSA",
	ssh.KeyAlgoSKED25519:  "ED25519-SK",
	ssh.KeyAlgoSKECDSA256: "ECDSA-SK",
}

// LooksPrivate reports whether s resembles a private key.
func LooksPrivate(s string) bool {
	u := strings.ToUpper(s)
	return strings.Contains(u, "PRIVATE KEY") || strings.HasPrefix(strings.TrimSpace(s), "PuTTY-User-Key-File") ||
		strings.Contains(u, "BEGIN OPENSSH")
}

// Parse validates one authorized_keys style line.
func Parse(line string) (*Key, error) {
	if LooksPrivate(line) {
		return nil, fail(PrivateKeyMsg)
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if line == "" {
		return nil, fail("Paste a public key: one line starting with ssh-ed25519, ecdsa-sha2-…, ssh-rsa or sk-….")
	}
	if strings.ContainsAny(line, "\r\n") {
		return nil, fail("Paste exactly one key, on one line.")
	}
	first := strings.Fields(line)[0]
	switch {
	case first == ssh.KeyAlgoDSA:
		return nil, fail("DSA keys (ssh-dss) are not allowed: they are 1024-bit only and removed from current OpenSSH. Use ed25519.")
	case strings.HasSuffix(first, "-cert-v01@openssh.com"):
		return nil, fail("SSH certificates are not supported here. Paste the plain public key (.pub).")
	}
	pub, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		if _, ok := allowed[first]; !ok && !strings.Contains(first, "=") {
			return nil, fail("Unknown key type " + quote(first) + ". Allowed: ssh-ed25519, ecdsa-sha2-nistp256/384/521, ssh-rsa (2048+ bits), sk-ssh-ed25519, sk-ecdsa-sha2-nistp256.")
		}
		return nil, fail("This is not a valid SSH public key. Paste the whole line from your .pub file.")
	}
	if len(options) > 0 {
		return nil, fail("Remove the authorized_keys options (like from= or command=) in front of the key.")
	}
	if len(strings.TrimSpace(string(rest))) > 0 {
		return nil, fail("Paste exactly one key, on one line.")
	}
	t := pub.Type()
	if strings.HasSuffix(t, "-cert-v01@openssh.com") {
		return nil, fail("SSH certificates are not supported here. Paste the plain public key (.pub).")
	}
	if t == ssh.KeyAlgoDSA {
		return nil, fail("DSA keys (ssh-dss) are not allowed: they are 1024-bit only and removed from current OpenSSH. Use ed25519.")
	}
	label, ok := allowed[t]
	if !ok {
		return nil, fail("Key type " + quote(t) + " is not allowed.")
	}
	bits := 256
	if cpk, ok := pub.(ssh.CryptoPublicKey); ok {
		switch k := cpk.CryptoPublicKey().(type) {
		case *rsa.PublicKey:
			bits = k.N.BitLen()
		case *ecdsa.PublicKey:
			bits = k.Curve.Params().BitSize
		}
	}
	if t == ssh.KeyAlgoRSA && bits < 2048 {
		return nil, fail("RSA keys need at least 2048 bits (this one has " + itoa(bits) + "). Use ed25519 or a larger RSA key.")
	}
	comment = strings.TrimSpace(comment)
	return &Key{
		Type:        t,
		Label:       label,
		Bits:        bits,
		Canonical:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))),
		Fingerprint: ssh.FingerprintSHA256(pub),
		Comment:     comment,
		Public:      pub,
	}, nil
}

// CleanTitle validates a key title.
func CleanTitle(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fail("A title is required.")
	}
	if len([]rune(s)) > MaxTitle {
		return "", fail("The title can be at most 64 characters.")
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", fail("The title contains control characters.")
		}
	}
	return s, nil
}

// DefaultTitle derives the title from the comment (truncated to MaxTitle).
func DefaultTitle(comment string) string {
	r := []rune(strings.TrimSpace(comment))
	if len(r) > MaxTitle {
		r = r[:MaxTitle]
	}
	return string(r)
}

// IsUserError reports whether err is a user-facing validation error.
func IsUserError(err error) bool {
	var e *Error
	return errors.As(err, &e)
}

func quote(s string) string {
	if len(s) > 40 {
		s = s[:40] + "…"
	}
	return "\"" + s + "\""
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
