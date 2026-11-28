// Package auth holds Airlock's authentication modules (Arch §3): the account store (identities, roles,
// SSH login keys for every provider), the always-on static provider (argon2id password hashes) and at most one
// external provider (LDAP now, OIDC later). Set routes a password login to the right provider (Q39).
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

// Provider names stored in users.provider.
const (
	ProviderStatic = "static"
	ProviderLDAP   = "ldap"
	ProviderOIDC   = "oidc"
)

var (
	// ErrInvalid means wrong credentials or unknown user (deliberately indistinguishable for the caller).
	ErrInvalid = errors.New("invalid credentials")
	// ErrDisabled means an Airlock admin disabled the account (only reported after a correct password).
	ErrDisabled = errors.New("account disabled")
	// ErrUnavailable means the external provider could not be reached or failed.
	ErrUnavailable = errors.New("provider unavailable")
	// ErrNoAccount means the external provider authenticated the person, but there is no Airlock account.
	ErrNoAccount = errors.New("no airlock account")
	// ErrMismatch means the external identity's username belongs to an account of another provider (Q39).
	ErrMismatch = errors.New("username belongs to another provider")
	// ErrUseKey means the account's provider has no password login (OIDC): use an SSH key.
	ErrUseKey = errors.New("password login not available for this account")
	// ErrBadUsername means the provider authenticated the person, but their (mapped) username is not a valid
	// Airlock username. Only reported after a successful authentication, so it reveals nothing to a guesser.
	ErrBadUsername = errors.New("username can't be used in airlock")
)

// Failure wraps one of the errors above with the provider that decided and an audit reason.
type Failure struct {
	Err      error
	Provider string
	Reason   string
}

func (f *Failure) Error() string { return f.Err.Error() + " (" + f.Reason + ")" }
func (f *Failure) Unwrap() error { return f.Err }

func fail(err error, provider, reason string) error {
	return &Failure{Err: err, Provider: provider, Reason: reason}
}

// Reason returns the audit reason of err ("" if it has none).
func Reason(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Reason
	}
	return ""
}

// FailedProvider returns the provider that rejected the login ("" if unknown).
func FailedProvider(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Provider
	}
	return ""
}

// Capabilities of a provider.
type Capabilities struct {
	Password    bool
	PublicKey   bool
	WebRedirect bool
	Groups      bool
}

// ExternalIdentity is what an external provider says about a person.
type ExternalIdentity struct {
	Provider    string `json:"provider"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`

	// Inputs for auto-provisioning rules (B7); kept in memory for the current login only, never stored.
	RawUsername   string         `json:"-"` // the provider's name before the username mapping
	DN            string         `json:"-"` // LDAP: the user's entry
	Claims        map[string]any `json:"-"` // OIDC: the verified ID token claims
	EmailVerified *bool          `json:"-"` // OIDC: email_verified, when present
	IDToken       string         `json:"-"` // OIDC: the raw ID token (id_token_hint for RP-initiated logout)
}

// External is the external provider of a deployment (LDAP or OIDC).
type External interface {
	Name() string        // "ldap" | "oidc"
	DisplayName() string // e.g. "Active Directory"
	Capabilities() Capabilities
}

// PasswordChecker is implemented by external providers that check passwords (LDAP).
type PasswordChecker interface {
	CheckPassword(ctx context.Context, login, password string) (*ExternalIdentity, error)
}

// Account is one row of the users table, as far as login routing needs it.
type Account struct {
	ID           int64
	Username     string
	Provider     string
	PasswordHash string
	Disabled     bool
}

// Accounts looks up accounts by exact username; it returns (nil, nil) when there is none.
type Accounts interface {
	Account(ctx context.Context, username string) (*Account, error)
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

// Store is the account store in PostgreSQL. Public key logins work for accounts of every provider (Q27, B2).
type Store struct {
	DB *sql.DB
}

var _ Accounts = (*Store)(nil)

// Account implements Accounts.
func (s *Store) Account(ctx context.Context, username string) (*Account, error) {
	if !plausibleLogin(username) {
		return nil, nil
	}
	var a Account
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, provider, password_hash, disabled FROM users WHERE username=$1`, username).
		Scan(&a.ID, &a.Username, &a.Provider, &a.PasswordHash, &a.Disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// Lookup returns the identity of an existing account.
func (s *Store) Lookup(ctx context.Context, user string) (*api.Identity, error) {
	var id api.Identity
	var roles []string
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT username, display_name, email, roles, password_hash, provider FROM users WHERE username=$1`, user).
		Scan(&id.Username, &id.DisplayName, &id.Email, pq.Array(&roles), &hash, &id.Provider)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	id.Roles = roles
	id.HasPassword = hash != "" || id.Provider == ProviderLDAP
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

// AuthenticatePublicKey checks whether key may log in as user (stored keys and config bootstrap keys) and returns
// the matched fingerprint.
func (s *Store) AuthenticatePublicKey(ctx context.Context, user string, key ssh.PublicKey) (*api.Identity, string, error) {
	acc, err := s.Account(ctx, user)
	if err != nil {
		return nil, "", err
	}
	if acc == nil {
		return nil, "", fail(ErrInvalid, "", "unknown_user")
	}
	fp := ssh.FingerprintSHA256(key)
	canon := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	var stored string
	err = s.DB.QueryRowContext(ctx, `SELECT public_key FROM ssh_keys WHERE user_id=$1 AND fingerprint=$2
		UNION ALL SELECT public_key FROM bootstrap_keys WHERE user_id=$1 AND fingerprint=$2 LIMIT 1`, acc.ID, fp).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", fail(ErrInvalid, acc.Provider, "unknown_key")
	}
	if err != nil {
		return nil, "", err
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(canon)) != 1 {
		return nil, "", fail(ErrInvalid, acc.Provider, "unknown_key")
	}
	if acc.Disabled {
		return nil, "", fail(ErrDisabled, acc.Provider, "account_disabled")
	}
	id, err := s.Lookup(ctx, acc.Username)
	if err != nil {
		return nil, "", err
	}
	id.Fingerprint = fp
	return id, fp, nil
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
