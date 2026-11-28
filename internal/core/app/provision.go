package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/lib/pq"

	"airlock/internal/core/auth"
	"airlock/internal/core/settings"
)

// Auto-provisioning (B7, work item 05): a person the external provider authenticated, but who has no account yet,
// gets one at once when the auth.auto_provision setting says so (mode all, or the first matching rule). Rules are
// applied only when the account is created (H5); afterwards admins or SCIM manage roles and disabling.

// provisionDecision is the outcome of the auto-provisioning setting for one identity.
type provisionDecision struct {
	Roles []string
	Rule  string   // label of the matching rule ("" for mode all)
	Notes []string // audit notes (e.g. claim overage, rule errors)
}

// ruleDir checks directory-dependent rules (LDAP group and filter rules).
type ruleDir interface {
	Matches(dn, filter string) (bool, error)
	GroupFilter(groupDN string) string
}

// claimValues flattens a claim into strings (a string, or an array of strings/numbers).
func claimValues(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			switch s := e.(type) {
			case string:
				out = append(out, s)
			case fmt.Stringer:
				out = append(out, s.String())
			}
		}
		return out
	case fmt.Stringer: // json.Number
		return []string{t.String()}
	case bool:
		return []string{fmt.Sprint(t)}
	}
	return nil
}

// lookupClaim finds a claim by exact name, then as a dotted path into nested objects (Keycloak's
// realm_access.roles).
func lookupClaim(claims map[string]any, name string) (any, bool) {
	if v, ok := claims[name]; ok {
		return v, true
	}
	var cur any = claims
	for _, part := range strings.Split(name, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// matchClaim reports whether the claim contains any of values (case-insensitive). A claim that the IdP moved out of
// the token (Entra "group overage": _claim_names) never matches; the note says why.
func matchClaim(claims map[string]any, name string, values []string) (bool, string) {
	v, ok := lookupClaim(claims, name)
	if !ok {
		if names, _ := claims["_claim_names"].(map[string]any); names != nil {
			if _, over := names[name]; over {
				return false, "claim_overage:" + name
			}
		}
		return false, ""
	}
	for _, have := range claimValues(v) {
		for _, want := range values {
			if strings.EqualFold(have, want) {
				return true, ""
			}
		}
	}
	return false, ""
}

// matchEmailDomain reports whether email is in domain; an e-mail the IdP marks as unverified never matches.
func matchEmailDomain(email string, verified *bool, domain string) bool {
	if verified != nil && !*verified {
		return false
	}
	email = strings.ToLower(strings.TrimSpace(email))
	return strings.HasSuffix(email, "@"+domain) && len(email) > len(domain)+1
}

// decideProvision applies the setting to an identity. It returns nil when the person is not auto-provisioned.
// dir is opened lazily (only LDAP group/filter rules need it) and may be nil outside LDAP mode.
func decideProvision(ap settings.AutoProvision, id *auth.ExternalIdentity, dir func() (ruleDir, error)) (*provisionDecision, error) {
	switch ap.Mode {
	case settings.ProvisionAll:
		return &provisionDecision{Roles: ap.Roles}, nil
	case settings.ProvisionRules:
	default:
		return nil, nil
	}
	var notes []string
	for _, r := range ap.Rules {
		if p := r.Provider(); p != "" && p != id.Provider {
			continue
		}
		matched := false
		switch r.Type() {
		case settings.RuleClaim:
			var note string
			matched, note = matchClaim(id.Claims, r.Claim, r.Values)
			if note != "" {
				notes = append(notes, note)
			}
		case settings.RuleEmailDomain:
			matched = matchEmailDomain(id.Email, id.EmailVerified, r.EmailDomain)
		case settings.RuleLDAPOU:
			matched = id.DN != "" && auth.DNUnder(id.DN, r.LDAPOU)
		case settings.RuleLDAPGroup, settings.RuleLDAPFilter:
			if id.DN == "" || dir == nil {
				continue
			}
			d, err := dir()
			if err != nil {
				return nil, err
			}
			filter := r.LDAPFilter
			if r.Type() == settings.RuleLDAPGroup {
				filter = d.GroupFilter(r.LDAPGroup)
			}
			ok, err := d.Matches(id.DN, filter)
			if errors.Is(err, auth.ErrUnavailable) {
				return nil, err
			}
			if err != nil {
				notes = append(notes, "rule_error:"+r.Label())
				continue
			}
			matched = ok
		}
		if matched {
			return &provisionDecision{Roles: r.Roles, Rule: r.Label(), Notes: notes}, nil
		}
	}
	if len(notes) > 0 {
		return &provisionDecision{Notes: notes}, nil // no match, but worth auditing
	}
	return nil, nil
}

// lazyDir opens one service-account session for all directory rules of a login.
type lazyDir struct {
	l *auth.LDAP
	s *auth.DirSession
}

func (d *lazyDir) open(ctx context.Context) (ruleDir, error) {
	if d.s == nil {
		s, err := d.l.Session(ctx)
		if err != nil {
			return nil, err
		}
		d.s = s
	}
	return d, nil
}

func (d *lazyDir) Matches(dn, filter string) (bool, error) { return d.s.Matches(dn, filter) }
func (d *lazyDir) GroupFilter(g string) string             { return d.l.GroupFilter(g) }
func (d *lazyDir) close() {
	if d.s != nil {
		d.s.Close()
	}
}

// accessRequestsOn reports whether people without an account may request access (auth.access_requests).
func (a *App) accessRequestsOn(ctx context.Context) bool {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return true
	}
	return snap.Bool(settings.KeyAccessRequests)
}

// noAccessError is the answer for a person without an account when access requests are switched off.
func (a *App) noAccessError() *Error {
	return &Error{Status: http.StatusForbidden, Code: "no_access", Msg: "You don't have access to Airlock. Ask an administrator.",
		Details: map[string]any{"banner": a.sshBanner("you don't have access. Ask an administrator.", "")}}
}

// autoProvision creates the account of an external identity when the setting says so. It returns (nil, nil) when
// the person is not auto-provisioned.
func (a *App) autoProvision(ctx context.Context, id *auth.ExternalIdentity, channel, ip string) (*auth.Account, error) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	ap := snap.AutoProvision()
	if ap.Mode == settings.ProvisionOff {
		return nil, nil
	}
	var dir func() (ruleDir, error)
	if l, ok := a.Auth.External.(*auth.LDAP); ok && id.Provider == auth.ProviderLDAP {
		ld := &lazyDir{l: l}
		defer ld.close()
		dir = func() (ruleDir, error) { return ld.open(ctx) }
	}
	dec, err := decideProvision(ap, id, dir)
	if err != nil {
		return nil, err
	}
	if dec == nil || len(dec.Roles) == 0 {
		if dec != nil {
			a.loginEvent(ctx, "auth.auto_provision_skipped", id.Username, channel, ip, map[string]any{"provider": id.Provider, "notes": dec.Notes})
		}
		return nil, nil
	}
	roles, missing, err := a.existingRoles(ctx, dec.Roles)
	if err != nil {
		return nil, err
	}
	data := map[string]any{"username": id.Username, "provider": id.Provider, "roles": roles, "source": "auto_provision"}
	if dec.Rule != "" {
		data["rule"] = dec.Rule
	}
	if len(missing) > 0 {
		data["missing_roles"] = missing
	}
	if len(dec.Notes) > 0 {
		data["notes"] = dec.Notes
	}
	if len(roles) == 0 {
		a.loginEvent(ctx, "auth.auto_provision_skipped", id.Username, channel, ip, data)
		return nil, nil
	}
	_, err = a.DB.ExecContext(ctx, `INSERT INTO users (username, display_name, email, roles, provider, managed_by) VALUES ($1,$2,$3,$4,$5,'ui')`,
		id.Username, id.DisplayName, id.Email, pq.Array(roles), id.Provider)
	var pe *pq.Error
	if errors.As(err, &pe) && pe.Code == "23505" {
		// Created concurrently (a second login at the same moment): use it if it is this provider's account.
		acc, aerr := a.Users.Account(ctx, id.Username)
		if aerr != nil || acc == nil || acc.Provider != id.Provider || acc.Disabled {
			return nil, err
		}
		return acc, nil
	}
	if err != nil {
		return nil, err
	}
	a.loginEvent(ctx, "user.created", id.Username, channel, ip, data)
	var reqID int64
	if a.DB.QueryRowContext(ctx, `UPDATE access_requests SET status='approved', decided_at=now(), decided_by='system', roles=$3
		WHERE provider=$1 AND username=$2 AND status='pending' RETURNING id`, id.Provider, id.Username, pq.Array(roles)).Scan(&reqID) == nil {
		a.loginEvent(ctx, "access.approved", id.Username, channel, ip, map[string]any{"id": reqID, "username": id.Username,
			"provider": id.Provider, "roles": roles, "source": "auto_provision"})
	}
	return a.Users.Account(ctx, id.Username)
}

// existingRoles splits roles into those that exist and those that don't.
func (a *App) existingRoles(ctx context.Context, roles []string) (have, missing []string, err error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT name FROM roles WHERE name = ANY($1)`, pq.Array(roles))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	exists := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, nil, err
		}
		exists[n] = true
	}
	for _, r := range roles {
		if exists[r] {
			have = append(have, r)
		} else {
			missing = append(missing, r)
		}
	}
	return have, missing, rows.Err()
}
