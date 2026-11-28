package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	"airlock/internal/api"
	"airlock/internal/core/audit"
	"airlock/internal/core/auth"
)

// Logins: SSH password and public key checks, web logins, the web step-up and request-access sessions.
// Password logins go through the provider set (Q39); failures are audited with the provider and a reason, and
// the caller gets a message that never tells unknown users apart from wrong passwords.

const webSessionTTL = 12 * time.Hour

// freshWindow is the web step-up lifetime for adding SSH keys (Q44).
const freshWindow = 5 * time.Minute

func (a *App) loginEvent(ctx context.Context, typ, user, channel, ip string, data map[string]any) {
	// The user field may hold a raw login as typed (up to the request size limit): keep the audit log bounded.
	a.Audit.Emit(ctx, audit.Event{Type: typ, User: truncate(user, maxAuditLogin), Channel: channel, IP: ip, Data: data})
}

// sshBanner builds an SSH login message (UX §2.1). url is appended when the public web URL is configured.
func (a *App) sshBanner(text, urlPrefix string) string {
	if urlPrefix != "" && a.WebURL != "" {
		text += " " + urlPrefix + " " + a.WebURL
	}
	return "Airlock: " + text + "\n"
}

// loginFailure audits a failed password login and maps it to the error the gateways show. res is the partial
// result from the provider set (external identity for no-account and mismatch cases).
func (a *App) loginFailure(ctx context.Context, err error, res *auth.Result, login, channel, ip, client string) error {
	if !auth.IsAuthFailure(err) {
		return err
	}
	provider, reason := auth.FailedProvider(err), auth.Reason(err)
	user := auth.NormalizeLogin(login)
	if res != nil && res.External != nil {
		user = res.External.Username
	}
	data := map[string]any{"method": "password", "provider": provider, "reason": reason}
	if client != "" {
		data["client"] = client
	}
	if user != auth.NormalizeLogin(login) {
		data["login"] = truncate(login, maxAuditLogin)
	}
	pname := a.Auth.ProviderName(provider)
	e := &Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Msg: "Wrong username or password."}
	switch {
	case errors.Is(err, auth.ErrDisabled):
		e = &Error{Status: http.StatusForbidden, Code: "disabled", Msg: "This account is disabled.",
			Details: map[string]any{"banner": a.sshBanner("this account is disabled.", "")}}
	case errors.Is(err, auth.ErrUnavailable):
		e = &Error{Status: http.StatusServiceUnavailable, Code: "provider_unavailable", Msg: "Can't reach " + pname + ". Try again later.",
			Details: map[string]any{"banner": a.sshBanner("can't reach "+pname+". Try again later.", "")}}
	case errors.Is(err, auth.ErrUseKey):
		e.Details = map[string]any{"banner": a.sshBanner("use an SSH key.", "Add one at")}
	case errors.Is(err, auth.ErrMismatch):
		owner := ""
		if res != nil && res.Account != nil {
			owner = res.Account.Provider
		}
		a.loginEvent(ctx, "auth.provider_mismatch", user, channel, ip, map[string]any{"provider": provider, "account_provider": owner, "login": login})
		e = &Error{Status: http.StatusForbidden, Code: "provider_mismatch", Msg: "This " + pname + " account can't sign in to Airlock."}
	case errors.Is(err, auth.ErrBadUsername):
		raw := user
		if res != nil && res.External != nil && res.External.RawUsername != "" {
			raw = res.External.RawUsername
		}
		e = a.badUsernameError(provider, raw)
	case errors.Is(err, auth.ErrNoAccount):
		a.loginEvent(ctx, "login.no_account", user, channel, ip, data)
		if !a.accessRequestsOn(ctx) {
			return a.noAccessError()
		}
		e = &Error{Status: http.StatusForbidden, Code: "no_account", Msg: "You don't have access to Airlock yet."}
		if res != nil && res.External != nil {
			st, serr := a.accessState(ctx, *res.External)
			if serr != nil {
				return serr
			}
			switch st.State {
			case api.AccessPending:
				e.Code, e.Details = "request_pending", map[string]any{"banner": a.sshBanner("your access request is waiting for an admin.", "")}
			case api.AccessRejected:
				e.Code, e.Details = "request_rejected", map[string]any{"banner": a.sshBanner("your access request was rejected.", "")}
			default:
				e.Details = map[string]any{"banner": a.sshBanner("you don't have access yet.", "Request it at")}
			}
		}
		return e
	}
	a.loginEvent(ctx, "login.failure", user, channel, ip, data)
	return e
}

// maxAuditLogin bounds a raw login name stored in the audit log.
const maxAuditLogin = 256

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// badUsernameError: the provider authenticated the person, but their name can't be an Airlock username (B9).
func (a *App) badUsernameError(provider, raw string) *Error {
	pname := a.Auth.ProviderName(provider)
	return &Error{Status: http.StatusForbidden, Code: "bad_username",
		Msg:     "Your " + pname + " username “" + truncate(raw, 64) + "” can't be used in Airlock. Ask an administrator.",
		Details: map[string]any{"banner": a.sshBanner("your "+pname+" username can't be used here. Ask an administrator.", "")}}
}

// provisionOrNil auto-provisions the identity of an ErrNoAccount result; nil when the person stays without account.
func (a *App) provisionOrNil(ctx context.Context, err error, res *auth.Result, channel, ip string) (*auth.Account, error) {
	if !errors.Is(err, auth.ErrNoAccount) || res == nil || res.External == nil {
		return nil, nil
	}
	return a.autoProvision(ctx, res.External, channel, ip)
}

// identity builds the identity of an existing account.
func (a *App) identity(ctx context.Context, username string) (*api.Identity, error) {
	id, err := a.Users.Lookup(ctx, username)
	if err != nil {
		return nil, err
	}
	id.ProviderName = a.Auth.ProviderName(id.Provider)
	return id, nil
}

// syncExternal refreshes the display name and e-mail of an external account from the directory.
func (a *App) syncExternal(ctx context.Context, res *auth.Result) {
	if res.External == nil || res.Account == nil {
		return
	}
	_, _ = a.DB.ExecContext(ctx, `UPDATE users SET display_name=CASE WHEN $2<>'' THEN $2 ELSE display_name END, email=$3
		WHERE id=$1 AND (display_name IS DISTINCT FROM $2 AND $2<>'' OR email IS DISTINCT FROM $3)`,
		res.Account.ID, res.External.DisplayName, res.External.Email)
}

// AuthPassword verifies a password (SSH gateway). Success is only audited when the gateway reports the completed
// login (/v1/auth/result).
func (a *App) AuthPassword(ctx context.Context, user, pw, channel, ip string) (*api.Identity, error) {
	res, err := a.Auth.Password(ctx, user, pw)
	if acc, perr := a.provisionOrNil(ctx, err, res, channel, ip); perr != nil {
		return nil, a.loginFailure(ctx, perr, res, user, channel, ip, "")
	} else if acc != nil {
		res, err = &auth.Result{Account: acc, External: res.External}, nil
	}
	if err != nil {
		return nil, a.loginFailure(ctx, err, res, user, channel, ip, "")
	}
	a.syncExternal(ctx, res)
	id, err := a.identity(ctx, res.Account.Username)
	if err != nil {
		return nil, err
	}
	id.Method = "password"
	return id, nil
}

// AuthPublicKey checks whether a public key may log in as user. Probing is not audited.
func (a *App) AuthPublicKey(ctx context.Context, user, key string) (*api.Identity, error) {
	pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil {
		return nil, errf(http.StatusBadRequest, "bad_key", "bad key")
	}
	id, _, err := a.Users.AuthenticatePublicKey(ctx, auth.NormalizeLogin(user), pk)
	if err != nil {
		if auth.IsAuthFailure(err) {
			// No banner: a key probe only proves knowledge of the public key.
			return nil, errf(http.StatusUnauthorized, "invalid_credentials", "invalid credentials")
		}
		return nil, err
	}
	id.ProviderName = a.Auth.ProviderName(id.Provider)
	id.Method = "publickey"
	return id, nil
}

// LoginResult records the outcome of an SSH handshake (last used key, audit).
func (a *App) LoginResult(ctx context.Context, ev api.LoginEvent, channel, ip, client string) {
	provider := ""
	if acc, err := a.Users.Account(ctx, ev.Username); err == nil && acc != nil {
		provider = acc.Provider
	}
	data := map[string]any{"method": ev.Method, "provider": provider, "client": client}
	if ev.Fingerprint != "" {
		data["fingerprint"] = ev.Fingerprint
	}
	if !ev.Success {
		data["error"] = ev.Error
		a.loginEvent(ctx, "login.failure", ev.Username, channel, ip, data)
		return
	}
	_, _ = a.DB.ExecContext(ctx, `UPDATE users SET last_login_at=now() WHERE username=$1`, ev.Username)
	if ev.Fingerprint != "" {
		_, _ = a.DB.ExecContext(ctx, `UPDATE ssh_keys k SET last_used_at=now(), last_used_ip=$3 FROM users u
			WHERE u.id=k.user_id AND u.username=$1 AND k.fingerprint=$2`, ev.Username, ev.Fingerprint, ip)
	}
	a.loginEvent(ctx, "login.success", ev.Username, channel, ip, data)
}

// ---- Web sessions (login state lives in the state store, not in the web gateway)

// WebLogin checks a password and creates a web session, or a limited request-access session for a person the
// external provider knows but who has no account yet (B4).
func (a *App) WebLogin(ctx context.Context, user, pw, ip, client string) (*api.WebLoginResponse, error) {
	res, err := a.Auth.Password(ctx, user, pw)
	if acc, perr := a.provisionOrNil(ctx, err, res, "web", ip); perr != nil {
		return nil, a.loginFailure(ctx, perr, res, user, "web", ip, client)
	} else if acc != nil {
		res, err = &auth.Result{Account: acc, External: res.External}, nil
	}
	if errors.Is(err, auth.ErrNoAccount) && res != nil && res.External != nil {
		a.loginEvent(ctx, "login.no_account", res.External.Username, "web", ip,
			map[string]any{"method": "password", "provider": res.External.Provider, "client": client})
		if !a.accessRequestsOn(ctx) {
			return nil, a.noAccessError()
		}
		tok, err := a.startRequestSession(ctx, res.External, ip, client)
		if err != nil {
			return nil, err
		}
		return &api.WebLoginResponse{Kind: api.LoginRequest, Token: tok, Identity: api.Identity{Username: res.External.Username,
			DisplayName: res.External.DisplayName, Email: res.External.Email, Provider: res.External.Provider,
			ProviderName: a.Auth.ProviderName(res.External.Provider)}}, nil
	}
	if err != nil {
		return nil, a.loginFailure(ctx, err, res, user, "web", ip, client)
	}
	a.syncExternal(ctx, res)
	return a.startWebSession(ctx, res.Account, "password", ip, client, "")
}

// startWebSession creates a normal web session for an account (fresh for the step-up window).
// idTokenHint is the raw OIDC ID token, kept for RP-initiated logout ("" for other sign-ins).
func (a *App) startWebSession(ctx context.Context, acc *auth.Account, method, ip, client, idTokenHint string) (*api.WebLoginResponse, error) {
	tok := randomToken()
	_, err := a.DB.ExecContext(ctx, `INSERT INTO web_sessions (token_hash, user_id, expires_at, fresh_until, ip, client, id_token_hint)
		VALUES ($1, $2, now() + make_interval(secs => $3), now() + make_interval(secs => $4), $5, $6, $7)`,
		HashToken(tok), acc.ID, webSessionTTL.Seconds(), freshWindow.Seconds(), ip, client, idTokenHint)
	if err != nil {
		return nil, err
	}
	_, _ = a.DB.ExecContext(ctx, `UPDATE users SET last_login_at=now() WHERE id=$1`, acc.ID)
	a.loginEvent(ctx, "login.success", acc.Username, "web", ip, map[string]any{"method": method, "provider": acc.Provider, "client": client})
	id, err := a.identity(ctx, acc.Username)
	if err != nil {
		return nil, err
	}
	id.Method = method
	return &api.WebLoginResponse{Kind: api.LoginSession, Token: tok, Identity: *id}, nil
}

// ResolveWebToken maps a web token to an actor.
func (a *App) ResolveWebToken(ctx context.Context, tok string) (*Actor, error) {
	h := HashToken(tok)
	var user string
	var fresh sql.NullTime
	err := a.DB.QueryRowContext(ctx, `UPDATE web_sessions w SET last_seen_at=now() FROM users u
		WHERE w.token_hash=$1 AND u.id=w.user_id AND w.expires_at > now() RETURNING u.username, w.fresh_until`, h).Scan(&user, &fresh)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(http.StatusUnauthorized, "not_logged_in", "not logged in")
	}
	if err != nil {
		return nil, err
	}
	act, err := a.ResolveUser(ctx, user)
	if err != nil {
		return nil, err
	}
	act.WebToken = h
	act.Fresh = fresh.Valid && fresh.Time.After(time.Now())
	return act, nil
}

// WebReauth refreshes the step-up marker after the user typed the password again. Local accounts are checked
// with their hash, LDAP accounts against the directory (Q27, Q44).
func (a *App) WebReauth(ctx context.Context, act *Actor, pw string) error {
	if act.ID.Provider == auth.ProviderOIDC {
		return errf(http.StatusBadRequest, "use_sso", "Sign in again with %s.", a.Auth.ProviderName(auth.ProviderOIDC))
	}
	res, err := a.Auth.Password(ctx, act.ID.Username, pw)
	if err == nil && (res.Account == nil || res.Account.Username != act.ID.Username) {
		err = errors.New("re-authenticated as somebody else")
	}
	if err != nil {
		a.loginEvent(ctx, "login.reauth_failure", act.ID.Username, "web", act.IP,
			map[string]any{"provider": act.ID.Provider, "reason": auth.Reason(err)})
		if errors.Is(err, auth.ErrUnavailable) {
			return errf(http.StatusServiceUnavailable, "provider_unavailable", "Can't reach %s. Try again later.", a.Auth.ProviderName(act.ID.Provider))
		}
		// 403, not 401: the web session is still valid, only this password was wrong.
		return errf(http.StatusForbidden, "invalid_credentials", "Wrong password.")
	}
	_, err = a.DB.ExecContext(ctx, `UPDATE web_sessions SET fresh_until=now() + make_interval(secs => $2) WHERE token_hash=$1`, act.WebToken, freshWindow.Seconds())
	a.loginEvent(ctx, "login.reauth", act.ID.Username, "web", act.IP, map[string]any{"provider": act.ID.Provider})
	return err
}

// WebLogout ends one web session, or all of the user's web sessions. For an OIDC session with idp_logout it
// returns the IdP's end-session URL (RP-initiated logout), where the gateway sends the browser next.
func (a *App) WebLogout(ctx context.Context, act *Actor, all bool) (string, error) {
	var err error
	hint := ""
	if all {
		_, err = a.DB.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id=$1`, act.UserID)
	} else {
		err = a.DB.QueryRowContext(ctx, `DELETE FROM web_sessions WHERE token_hash=$1 RETURNING id_token_hint`, act.WebToken).Scan(&hint)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
	}
	data := map[string]any{"everywhere": all}
	logoutURL := ""
	if o := a.oidc(); o != nil && hint != "" && err == nil {
		post := o.Config().PostLogoutRedirectURL
		if post == "" && a.WebURL != "" {
			post = strings.TrimRight(a.WebURL, "/") + "/login"
		}
		logoutURL = o.EndSessionURL(ctx, hint, post)
		data["idp_logout"] = logoutURL != ""
	}
	a.loginEvent(ctx, "logout", act.ID.Username, "web", act.IP, data)
	return logoutURL, err
}
