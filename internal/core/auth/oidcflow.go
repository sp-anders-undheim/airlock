package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"time"
)

// OIDC login flows. A flow is created when the browser starts a sign-in (or a step-up) and is consumed exactly
// once by the callback. The Core keeps flows in the state store (FlowStore), never in memory, so any Core
// replica (and a restarted Core) can finish them.

// Flow purposes.
const (
	PurposeLogin  = "login"
	PurposeStepUp = "stepup"
)

// flowTTL bounds how long a user may spend at the IdP.
const flowTTL = 10 * time.Minute

// Flow is one pending authorization request. Secrets (state, browser binding) are stored as hashes.
type Flow struct {
	StateHash   string
	BindingHash string
	Nonce       string
	Verifier    string // PKCE code verifier
	Purpose     string
	WebToken    string // hashed web session token (step-up only)
	ReturnTo    string
	Created     time.Time
	Expires     time.Time
}

// FlowStore persists flows. Take must delete the flow it returns (single use) and return (nil, nil) if none.
type FlowStore interface {
	Save(ctx context.Context, f Flow) error
	Take(ctx context.Context, stateHash string) (*Flow, error)
}

// FlowStart describes a new flow.
type FlowStart struct {
	Purpose  string
	ReturnTo string
	Binding  string // random value the gateway also put into a browser cookie
	WebToken string // hashed web token of the session asking for a step-up
}

// Callback is what the browser brought back from the IdP plus the gateway's binding cookie.
type Callback struct {
	State   string `json:"state"`
	Code    string `json:"code"`
	Error   string `json:"error"`
	Binding string `json:"binding"`
}

// HashSecret hashes a flow secret for storage.
func HashSecret(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func randomString() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b64.EncodeToString(b)
}

// Start creates a flow and returns the IdP authorization URL.
func (o *OIDC) Start(ctx context.Context, store FlowStore, in FlowStart) (string, error) {
	if in.Purpose != PurposeLogin && in.Purpose != PurposeStepUp {
		return "", errors.New("unknown purpose")
	}
	if len(in.Binding) < 16 {
		return "", errors.New("browser binding missing")
	}
	state, verifier := randomString(), randomString()
	challenge := sha256.Sum256([]byte(verifier))
	now := o.now()
	f := Flow{StateHash: HashSecret(state), BindingHash: HashSecret(in.Binding), Nonce: randomString(), Verifier: verifier,
		Purpose: in.Purpose, WebToken: in.WebToken, ReturnTo: in.ReturnTo, Created: now, Expires: now.Add(flowTTL)}
	u, err := o.AuthURL(ctx, state, f.Nonce, b64.EncodeToString(challenge[:]), in.Purpose == PurposeStepUp)
	if err != nil {
		return "", err
	}
	if err := store.Save(ctx, f); err != nil {
		return "", err
	}
	return u, nil
}

// Finish consumes the flow named by the callback's state, exchanges the code and verifies the ID token. The flow
// is returned even on failure once it was found, so the caller knows the purpose (login page vs. step-up popup).
func (o *OIDC) Finish(ctx context.Context, store FlowStore, cb Callback) (*Flow, *ExternalIdentity, error) {
	if cb.State == "" {
		return nil, nil, fail(ErrInvalid, ProviderOIDC, "state_missing")
	}
	f, err := store.Take(ctx, HashSecret(cb.State))
	if err != nil {
		return nil, nil, err
	}
	if f == nil {
		// Unknown, already used (replay) or swept after expiry.
		return nil, nil, fail(ErrInvalid, ProviderOIDC, "state_invalid")
	}
	if !o.now().Before(f.Expires) {
		return f, nil, fail(ErrInvalid, ProviderOIDC, "state_expired")
	}
	if subtle.ConstantTimeCompare([]byte(HashSecret(cb.Binding)), []byte(f.BindingHash)) != 1 {
		return f, nil, fail(ErrInvalid, ProviderOIDC, "binding_mismatch")
	}
	if cb.Error != "" {
		o.Log.Info("oidc: the IdP returned an error", "error", truncate(cb.Error, 100))
		return f, nil, fail(ErrInvalid, ProviderOIDC, "idp_error")
	}
	if cb.Code == "" {
		return f, nil, fail(ErrInvalid, ProviderOIDC, "code_missing")
	}
	raw, err := o.Exchange(ctx, cb.Code, f.Verifier)
	if err != nil {
		return f, nil, err
	}
	var minAuth time.Time
	if f.Purpose == PurposeStepUp {
		minAuth = f.Created
	}
	id, err := o.VerifyIDToken(ctx, raw, f.Nonce, minAuth)
	return f, id, err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ExternalLogin maps an identity from a redirect provider (OIDC) to an account, with the same rules as a password
// login (Q39): no account → ErrNoAccount, a name owned by another provider → ErrMismatch.
func (s *Set) ExternalLogin(ctx context.Context, id *ExternalIdentity) (*Result, error) {
	return s.externalResult(ctx, id)
}
