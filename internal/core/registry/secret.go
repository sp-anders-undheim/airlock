package registry

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Keyring encrypts UI-entered registry credentials (Q42): AES-256-GCM with keys read from Core-only files. The
// first key encrypts; every key decrypts, so a key can be rotated by putting the new file first, letting the Core
// re-encrypt at start-up and then removing the old file.
type Keyring struct {
	keys []ringKey
}

type ringKey struct {
	id   [8]byte
	aead cipher.AEAD
}

const sealVersion = 1

// ErrKeyMissing means a ciphertext was sealed with a key that is not in the keyring (lost or removed key file).
var ErrKeyMissing = errors.New("the credential was encrypted with a key that is not configured (re-enter the credential)")

// NewKeyring builds a keyring from raw 32-byte keys; the first one is current.
func NewKeyring(raw ...[]byte) (*Keyring, error) {
	k := &Keyring{}
	for i, r := range raw {
		if len(r) != 32 {
			return nil, fmt.Errorf("credentials key %d: need 32 bytes, got %d", i+1, len(r))
		}
		b, err := aes.NewCipher(r)
		if err != nil {
			return nil, err
		}
		g, err := cipher.NewGCM(b)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(r)
		var id [8]byte
		copy(id[:], sum[:8])
		for _, o := range k.keys {
			if o.id == id {
				return nil, fmt.Errorf("credentials key %d is listed twice", i+1)
			}
		}
		k.keys = append(k.keys, ringKey{id: id, aead: g})
	}
	if len(k.keys) == 0 {
		return nil, errors.New("no credentials key configured")
	}
	return k, nil
}

// LoadKeyring reads base64-encoded 32-byte keys from files (first = current).
func LoadKeyring(files []string) (*Keyring, error) {
	var raw [][]byte
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("credentials key file: %w", err)
		}
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil {
			return nil, fmt.Errorf("credentials key file %s: not base64", f)
		}
		raw = append(raw, k)
	}
	return NewKeyring(raw...)
}

// GenerateKey returns a new random key in the key file format (base64 of 32 bytes).
func GenerateKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

// KeyID returns the id of the current key (hex), stored next to ciphertexts for the admin view.
func (k *Keyring) KeyID() string { return fmt.Sprintf("%x", k.keys[0].id) }

func aad(registryKey string) []byte { return []byte("airlock-registry-credential:" + registryKey) }

// Seal encrypts a secret for registryKey. The registry key is bound as additional data, so a ciphertext copied to
// another registry row does not decrypt.
func (k *Keyring) Seal(secret []byte, registryKey string) ([]byte, error) {
	cur := k.keys[0]
	nonce := make([]byte, cur.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{sealVersion}, cur.id[:]...)
	out = append(out, nonce...)
	return cur.aead.Seal(out, nonce, secret, aad(registryKey)), nil
}

// Open decrypts a ciphertext. current reports whether it was sealed with the current key (false: re-encrypt).
func (k *Keyring) Open(ct []byte, registryKey string) (secret []byte, current bool, err error) {
	if len(ct) < 1+8+12+16 || ct[0] != sealVersion {
		return nil, false, errors.New("credential ciphertext is malformed")
	}
	for i, rk := range k.keys {
		if !bytes.Equal(ct[1:9], rk.id[:]) {
			continue
		}
		ns := rk.aead.NonceSize()
		pt, err := rk.aead.Open(nil, ct[9:9+ns], ct[9+ns:], aad(registryKey))
		if err != nil {
			return nil, false, errors.New("credential ciphertext does not authenticate")
		}
		return pt, i == 0, nil
	}
	return nil, false, ErrKeyMissing
}
