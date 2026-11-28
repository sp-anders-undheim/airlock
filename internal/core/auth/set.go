package auth

import (
	"context"
	"errors"
	"strings"

	"airlock/internal/core/config"
)

// Set is the provider set of a deployment: the static provider (always on) plus at most one external provider
// (Q39). Usernames are globally unique and every account belongs to exactly one provider.
type Set struct {
	Accounts Accounts
	External External // nil when only static accounts exist
}

// Result is a successful password login.
type Result struct {
	Account  *Account
	External *ExternalIdentity // set for external logins
}

// dummyHash keeps the timing of unknown-user logins close to real ones.
var dummyHash = HashPassword("airlock-dummy-password")

// NormalizeLogin trims and lower-cases a login name (usernames are lower-case; directories are case-insensitive).
func NormalizeLogin(login string) string { return strings.ToLower(strings.TrimSpace(login)) }

// ProviderName returns the display name of a provider: "Local" for static accounts, the configured display name
// of the external provider, or the raw name for a provider that is no longer configured.
func (s *Set) ProviderName(provider string) string {
	if provider == ProviderStatic || provider == "" {
		return "Local"
	}
	if s.External != nil && s.External.Name() == provider {
		return s.External.DisplayName()
	}
	return provider
}

// ExternalName returns the configured external provider's name, or "".
func (s *Set) ExternalName() string {
	if s.External == nil {
		return ""
	}
	return s.External.Name()
}

// Password checks a password login (SSH, web login and web re-authentication):
//
//   - an existing account is checked against its own provider only, so a static account is never checked
//     against the directory;
//   - an unknown username is checked against the external provider; success without an account is ErrNoAccount
//     (the access request flow), success for a name owned by another provider is ErrMismatch.
func (s *Set) Password(ctx context.Context, login, password string) (*Result, error) {
	name := NormalizeLogin(login)
	if name == "" || len(name) > 256 {
		VerifyPassword(dummyHash, password)
		return nil, fail(ErrInvalid, "", "unknown_user")
	}
	acc, err := s.Accounts.Account(ctx, name)
	if err != nil {
		return nil, err
	}
	if acc != nil {
		return s.accountPassword(ctx, acc, strings.TrimSpace(login), password)
	}
	pc, ok := s.External.(PasswordChecker)
	if s.External == nil || !ok {
		VerifyPassword(dummyHash, password)
		return nil, fail(ErrInvalid, "", "unknown_user")
	}
	id, err := pc.CheckPassword(ctx, strings.TrimSpace(login), password)
	if err != nil {
		return nil, err
	}
	return s.externalResult(ctx, id)
}

func (s *Set) accountPassword(ctx context.Context, acc *Account, login, password string) (*Result, error) {
	switch {
	case acc.Provider == ProviderStatic:
		if acc.PasswordHash == "" {
			VerifyPassword(dummyHash, password)
			return nil, fail(ErrInvalid, ProviderStatic, "no_password")
		}
		if !VerifyPassword(acc.PasswordHash, password) {
			return nil, fail(ErrInvalid, ProviderStatic, "wrong_password")
		}
		if acc.Disabled {
			return nil, fail(ErrDisabled, ProviderStatic, "account_disabled")
		}
		return &Result{Account: acc}, nil
	case s.External == nil || s.External.Name() != acc.Provider:
		VerifyPassword(dummyHash, password)
		return nil, fail(ErrInvalid, acc.Provider, "provider_not_configured")
	}
	pc, ok := s.External.(PasswordChecker)
	if !ok {
		return nil, fail(ErrUseKey, acc.Provider, "password_not_supported")
	}
	id, err := pc.CheckPassword(ctx, login, password)
	if err != nil {
		return nil, err
	}
	if NormalizeLogin(id.Username) != acc.Username {
		// The directory resolved the login to somebody else (e.g. a UPN that maps to another account).
		return s.externalResult(ctx, id)
	}
	if acc.Disabled {
		return nil, fail(ErrDisabled, acc.Provider, "account_disabled")
	}
	return &Result{Account: acc, External: id}, nil
}

// externalResult maps a successful external authentication to an account (Q39).
func (s *Set) externalResult(ctx context.Context, id *ExternalIdentity) (*Result, error) {
	name := NormalizeLogin(id.Username)
	id.Username = name
	if !config.ValidUsername(name) {
		return nil, fail(ErrInvalid, id.Provider, "invalid_username")
	}
	acc, err := s.Accounts.Account(ctx, name)
	if err != nil {
		return nil, err
	}
	switch {
	case acc == nil:
		return &Result{External: id}, fail(ErrNoAccount, id.Provider, "no_account")
	case acc.Provider != id.Provider:
		return &Result{Account: acc, External: id}, fail(ErrMismatch, id.Provider, "provider_mismatch")
	case acc.Disabled:
		return nil, fail(ErrDisabled, id.Provider, "account_disabled")
	}
	return &Result{Account: acc, External: id}, nil
}

// IsAuthFailure reports whether err is an expected login failure (as opposed to an internal error).
func IsAuthFailure(err error) bool {
	for _, e := range []error{ErrInvalid, ErrDisabled, ErrUnavailable, ErrNoAccount, ErrMismatch, ErrUseKey} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
