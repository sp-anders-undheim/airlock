package registry

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestKeyringRotationAndLoss(t *testing.T) {
	k1, k2 := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	old, _ := NewKeyring(k1)
	ct, err := old.Seal([]byte("s3cret"), "proget-ops")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("s3cret")) {
		t.Fatal("plaintext in ciphertext")
	}
	// Bound to the registry key.
	if _, _, err := old.Open(ct, "proget-dev"); err == nil {
		t.Error("ciphertext opened for another registry")
	}
	// Rotation: new key first, old key still decrypts and reports "not current".
	rotated, _ := NewKeyring(k2, k1)
	pt, current, err := rotated.Open(ct, "proget-ops")
	if err != nil || string(pt) != "s3cret" || current {
		t.Fatalf("rotated open: %q %v %v", pt, current, err)
	}
	ct2, _ := rotated.Seal(pt, "proget-ops")
	if _, current, err := rotated.Open(ct2, "proget-ops"); err != nil || !current {
		t.Errorf("re-encrypted: %v %v", current, err)
	}
	// Lost key.
	onlyNew, _ := NewKeyring(k2)
	if _, _, err := onlyNew.Open(ct, "proget-ops"); !errors.Is(err, ErrKeyMissing) {
		t.Errorf("lost key: %v", err)
	}
	// Tampering.
	ct2[len(ct2)-1] ^= 1
	if _, _, err := rotated.Open(ct2, "proget-ops"); err == nil {
		t.Error("tampered ciphertext opened")
	}
	if _, err := NewKeyring(k1, k1); err == nil {
		t.Error("duplicate key accepted")
	}
	if _, err := NewKeyring([]byte("short")); err == nil {
		t.Error("short key accepted")
	}
}

func TestLoadKeyring(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "key")
	if err := os.WriteFile(p, []byte(GenerateKey()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKeyring([]string{p}); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad")
	_ = os.WriteFile(bad, []byte(base64.StdEncoding.EncodeToString([]byte("too short"))), 0o600)
	if _, err := LoadKeyring([]string{bad}); err == nil {
		t.Error("short key file accepted")
	}
	if _, err := LoadKeyring([]string{filepath.Join(dir, "missing")}); err == nil {
		t.Error("missing file accepted")
	}
}
