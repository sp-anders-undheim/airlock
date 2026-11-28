package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"airlock/internal/api"
	"airlock/internal/core/auth"
	"airlock/internal/localpath"
)

// OIDC web sign-in and step-up (B3). The web gateway relays the browser's redirect; everything secret (client
// secret, PKCE verifier, nonce, tokens) stays here.

// dbFlows stores OIDC flows in oidc_flows (no state in memory).
type dbFlows struct{ db *sql.DB }

func (s dbFlows) Save(ctx context.Context, f auth.Flow) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO oidc_flows (state_hash, binding_hash, nonce, verifier, purpose, web_token, return_to, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, f.StateHash, f.BindingHash, f.Nonce, f.Verifier, f.Purpose, f.WebToken, f.ReturnTo, f.Created, f.Expires)
	return err
}

func (s dbFlows) Take(ctx context.Context, h string) (*auth.Flow, error) {
	var f auth.Flow
	err := s.db.QueryRowContext(ctx, `DELETE FROM oidc_flows WHERE state_hash=$1
		RETURNING state_hash, binding_hash, nonce, verifier, purpose, web_token, return_to, created_at, expires_at`, h).
		Scan(&f.StateHash, &f.BindingHash, &f.Nonce, &f.Verifier, &f.Purpose, &f.WebToken, &f.ReturnTo, &f.Created, &f.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &f, err
}

// LoginInfo tells the login page which layout to show (LDAP mode = one form; OIDC mode = SSO button + local form).
type LoginInfo struct {
	External    string `json:"external,omitempty"` // "", "ldap" or "oidc"
	DisplayName string `json:"display_name,omitempty"`
}

// LoginInfo returns the login page's mode (no secrets).
func (a *App) LoginInfo() LoginInfo {
	if a.Auth.External == nil {
		return LoginInfo{}
	}
	return LoginInfo{External: a.Auth.External.Name(), DisplayName: a.Auth.External.DisplayName()}
}

func (a *App) oidc() *auth.OIDC {
	o, _ := a.Auth.External.(*auth.OIDC)
	return o
}

// validReturn accepts only local paths (no open redirects).
func validReturn(s string) string { return localpath.Or(s, "") }

// OIDCStartRequest starts a sign-in or a step-up.
type OIDCStartRequest struct {
	Purpose  string `json:"purpose"`
	ReturnTo string `json:"return_to"`
	Binding  string `json:"binding"`
}

// OIDCResult is a finished OIDC flow.
type OIDCResult struct {
	Kind     string       `json:"kind"` // session | request | stepup
	Token    string       `json:"token,omitempty"`
	ReturnTo string       `json:"return_to,omitempty"`
	Identity api.Identity `json:"identity"`
}

func (a *App) oidcError(err error, purpose, returnTo string) *Error {
	name := a.Auth.ProviderName(auth.ProviderOIDC)
	e := &Error{Status: http.StatusUnauthorized, Code: "oidc_failed", Msg: "Sign-in with " + name + " failed. Try again."}
	switch {
	case errors.Is(err, auth.ErrUnavailable):
		e = &Error{Status: http.StatusServiceUnavailable, Code: "provider_unavailable", Msg: "Can't reach " + name + ". Try again later."}
	case errors.Is(err, auth.ErrMismatch):
		e = &Error{Status: http.StatusForbidden, Code: "provider_mismatch", Msg: "This " + name + " account can't sign in to Airlock."}
	case errors.Is(err, auth.ErrDisabled):
		e = &Error{Status: http.StatusForbidden, Code: "disabled", Msg: "This account is disabled."}
	}
	e.Details = map[string]any{"purpose": purpose, "return_to": returnTo}
	return e
}

// OIDCStart creates a flow and returns the IdP's authorization URL. A step-up needs the caller's web session.
func (a *App) OIDCStart(ctx context.Context, in OIDCStartRequest, act *Actor) (string, error) {
	o := a.oidc()
	if o == nil {
		return "", errf(http.StatusNotFound, "no_oidc", "OIDC is not configured")
	}
	start := auth.FlowStart{Purpose: in.Purpose, ReturnTo: validReturn(in.ReturnTo), Binding: in.Binding}
	if in.Purpose == auth.PurposeStepUp {
		if act == nil || act.WebToken == "" || act.ID.Provider != auth.ProviderOIDC {
			return "", errf(http.StatusForbidden, "stepup_not_allowed", "Sign in first.")
		}
		start.WebToken = act.WebToken
	}
	u, err := o.Start(ctx, dbFlows{a.DB}, start)
	if err != nil {
		if errors.Is(err, auth.ErrUnavailable) {
			return "", a.oidcError(err, in.Purpose, start.ReturnTo)
		}
		return "", errf(http.StatusBadRequest, "bad_request", "%s", err.Error())
	}
	return u, nil
}

// OIDCCallback finishes a flow: a web session, a request-access session (no account yet) or a step-up.
func (a *App) OIDCCallback(ctx context.Context, cb auth.Callback, ip, client string) (*OIDCResult, error) {
	o := a.oidc()
	if o == nil {
		return nil, errf(http.StatusNotFound, "no_oidc", "OIDC is not configured")
	}
	flow, id, err := o.Finish(ctx, dbFlows{a.DB}, cb)
	purpose, ret := auth.PurposeLogin, ""
	if flow != nil {
		purpose, ret = flow.Purpose, flow.ReturnTo
	}
	data := map[string]any{"method": "oidc", "provider": auth.ProviderOIDC, "client": client}
	if err != nil {
		if !auth.IsAuthFailure(err) {
			return nil, err
		}
		data["reason"] = auth.Reason(err)
		typ := "login.failure"
		if purpose == auth.PurposeStepUp {
			typ = "login.reauth_failure"
		}
		a.loginEvent(ctx, typ, "", "web", ip, data)
		return nil, a.oidcError(err, purpose, ret)
	}
	if purpose == auth.PurposeStepUp {
		return a.oidcStepUp(ctx, flow, id, ip, data)
	}
	res, err := a.Auth.ExternalLogin(ctx, id)
	if acc, perr := a.provisionOrNil(ctx, err, res, "web", ip); perr != nil {
		err = perr
	} else if acc != nil {
		res, err = &auth.Result{Account: acc, External: id}, nil
	}
	if errors.Is(err, auth.ErrNoAccount) {
		a.loginEvent(ctx, "login.no_account", id.Username, "web", ip, data)
		if !a.accessRequestsOn(ctx) {
			e := a.noAccessError()
			e.Details = map[string]any{"purpose": purpose, "return_to": ret}
			return nil, e
		}
		tok, err := a.startRequestSession(ctx, id, ip, client)
		if err != nil {
			return nil, err
		}
		return &OIDCResult{Kind: api.LoginRequest, Token: tok, Identity: api.Identity{Username: id.Username, DisplayName: id.DisplayName,
			Email: id.Email, Provider: id.Provider, ProviderName: a.Auth.ProviderName(id.Provider)}}, nil
	}
	if err != nil {
		if errors.Is(err, auth.ErrMismatch) {
			owner := ""
			if res != nil && res.Account != nil {
				owner = res.Account.Provider
			}
			a.loginEvent(ctx, "auth.provider_mismatch", id.Username, "web", ip, map[string]any{"provider": auth.ProviderOIDC, "account_provider": owner})
		}
		data["reason"] = auth.Reason(err)
		a.loginEvent(ctx, "login.failure", id.Username, "web", ip, data)
		if errors.Is(err, auth.ErrBadUsername) {
			e := a.badUsernameError(auth.ProviderOIDC, id.RawUsername)
			e.Details = map[string]any{"purpose": purpose, "return_to": ret}
			return nil, e
		}
		return nil, a.oidcError(err, purpose, ret)
	}
	a.syncExternal(ctx, res)
	hint := ""
	if o.Config().IDPLogout {
		hint = id.IDToken
	}
	w, err := a.startWebSession(ctx, res.Account, "oidc", ip, client, hint)
	if err != nil {
		return nil, err
	}
	return &OIDCResult{Kind: api.LoginSession, Token: w.Token, Identity: w.Identity, ReturnTo: ret}, nil
}

// oidcStepUp marks the web session that started the step-up as fresh, if the IdP re-authenticated the same person.
func (a *App) oidcStepUp(ctx context.Context, flow *auth.Flow, id *auth.ExternalIdentity, ip string, data map[string]any) (*OIDCResult, error) {
	var user, provider string
	err := a.DB.QueryRowContext(ctx, `SELECT u.username, u.provider FROM web_sessions w JOIN users u ON u.id=w.user_id
		WHERE w.token_hash=$1 AND w.expires_at > now() AND NOT u.disabled`, flow.WebToken).Scan(&user, &provider)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if user == "" || provider != auth.ProviderOIDC || auth.NormalizeLogin(id.Username) != user {
		data["reason"] = "stepup_other_user"
		a.loginEvent(ctx, "login.reauth_failure", user, "web", ip, data)
		return nil, a.oidcError(auth.ErrInvalid, auth.PurposeStepUp, flow.ReturnTo)
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE web_sessions SET fresh_until=now() + make_interval(secs => $2) WHERE token_hash=$1`,
		flow.WebToken, freshWindow.Seconds()); err != nil {
		return nil, err
	}
	a.loginEvent(ctx, "login.reauth", user, "web", ip, map[string]any{"provider": auth.ProviderOIDC, "method": "oidc"})
	return &OIDCResult{Kind: "stepup", ReturnTo: flow.ReturnTo}, nil
}

// expireOIDCFlows removes flows well after they expired (an expired flow is still reported as "expired" for a while).
func (a *App) expireOIDCFlows(ctx context.Context) {
	_, _ = a.DB.ExecContext(ctx, `DELETE FROM oidc_flows WHERE expires_at < now() - interval '1 hour'`)
}
