// Package auth holds the AuthProvider interface (Arch §3) and the v1 "static" provider: users defined in the config
// file or the admin UI, stored in PostgreSQL, with argon2id password hashes and SSH public keys.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/lib/pq"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/ssh"

	"airlock/internal/api"
)

var (
	// ErrInvalid means wrong credentials or unknown user (deliberately indistinguishable).
	ErrInvalid = errors.New("invalid credentials")
	// ErrDisabled means the account is disabled.
	ErrDisabled = errors.New("account disabled")
)

// Capabilities of a provider.
type Capabilities struct {
	Password    bool
	PublicKey   bool
	WebRedirect bool
	Groups      bool
}

// Provider is one authentication source. LDAP, OIDC and SAML providers implement this later.
type Provider interface {
	Name() string
	Capabilities() Capabilities
	AuthenticatePassword(ctx context.Context, user, password string) (*api.Identity, error)
	// AuthenticatePublicKey checks whether key may log in as user and returns the matched fingerprint.
	AuthenticatePublicKey(ctx context.Context, user string, key ssh.PublicKey) (*api.Identity, string, error)
	Lookup(ctx context.Context, user string) (*api.Identity, error)
}

// Static is the static provider backed by the users table.
type Static struct {
	DB *sql.DB
}

var _ Provider = (*Static)(nil)

func (s *Static) Name() string { return "static" }

func (s *Static) Capabilities() Capabilities { return Capabilities{Password: true, PublicKey: true} }

type userRow struct {
	id       int64
	hash     string
	disabled bool
}

func (s *Static) row(ctx context.Context, user string) (*userRow, error) {
	var r userRow
	err := s.DB.QueryRowContext(ctx, `SELECT id, password_hash, disabled FROM users WHERE username=$1 AND provider='static'`, user).
		Scan(&r.id, &r.hash, &r.disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalid
	}
	return &r, err
}

// dummyHash keeps the timing of unknown-user logins close to real ones.
var dummyHash = HashPassword("airlock-dummy-password")

func (s *Static) AuthenticatePassword(ctx context.Context, user, password string) (*api.Identity, error) {
	r, err := s.row(ctx, user)
	if err != nil {
		VerifyPassword(dummyHash, password)
		return nil, err
	}
	if r.hash == "" || !VerifyPassword(r.hash, password) {
		return nil, ErrInvalid
	}
	if r.disabled {
		return nil, ErrDisabled
	}
	return s.Lookup(ctx, user)
}

func (s *Static) AuthenticatePublicKey(ctx context.Context, user string, key ssh.PublicKey) (*api.Identity, string, error) {
	r, err := s.row(ctx, user)
	if err != nil {
		return nil, "", err
	}
	fp := ssh.FingerprintSHA256(key)
	canon := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	var stored string
	err = s.DB.QueryRowContext(ctx, `SELECT public_key FROM ssh_keys WHERE user_id=$1 AND fingerprint=$2
		UNION ALL SELECT public_key FROM bootstrap_keys WHERE user_id=$1 AND fingerprint=$2 LIMIT 1`, r.id, fp).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrInvalid
	}
	if err != nil {
		return nil, "", err
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(canon)) != 1 {
		return nil, "", ErrInvalid
	}
	if r.disabled {
		return nil, "", ErrDisabled
	}
	id, err := s.Lookup(ctx, user)
	if err != nil {
		return nil, "", err
	}
	id.Fingerprint = fp
	return id, fp, nil
}

func (s *Static) Lookup(ctx context.Context, user string) (*api.Identity, error) {
	var id api.Identity
	var roles []string
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT username, display_name, roles, password_hash FROM users WHERE username=$1`, user).
		Scan(&id.Username, &id.DisplayName, pq.Array(&roles), &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	id.Roles = roles
	id.Provider = s.Name()
	id.HasPassword = hash != ""
	if id.DisplayName == "" {
		id.DisplayName = id.Username
	}
	perms, err := Permissions(ctx, s.DB, roles)
	if err != nil {
		return nil, err
	}
	id.Permissions = perms
	return &id, nil
}

// Permissions resolves the union of the permissions of roles.
func Permissions(ctx context.Context, db *sql.DB, roles []string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT unnest(permissions) FROM roles WHERE name = ANY($1)`, pq.Array(roles))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return out, rows.Err()
}

// Argon2id parameters (RFC 9106 second recommended option, scaled for a small service).
const (
	argonTime    = 2
	argonMemory  = 32 * 1024
	argonThreads = 2
	argonKeyLen  = 32
)

// HashPassword returns a PHC-formatted argon2id hash.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// VerifyPassword checks pw against a PHC argon2id hash.
func VerifyPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 1<<20 || t > 10 || p == 0 {
		return false
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
