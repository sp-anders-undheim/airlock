package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"airlock/internal/core/auth"
	"airlock/internal/core/config"
	"airlock/internal/core/scim"
	"airlock/internal/core/settings"
)

// SCIM 2.0 service provider (B7, work item 05). The IdP's provisioning connector (Entra ID, Okta, PingOne, …)
// creates, updates, deactivates and soft-deletes accounts of the configured external provider and pushes groups,
// which the scim.group_roles setting maps to Airlock roles. Static accounts and accounts of another provider are
// invisible to SCIM (Q39). Deactivation ends web and running sessions (H12); DELETE is a soft delete (H13).

const scimMaxResults = 200

type scimUser struct {
	ID           int64
	SCIMID       string
	Username     string
	SCIMUsername string
	DisplayName  string
	Email        string
	ExternalID   string
	Disabled     bool
	DisabledBy   string
	ManagedBy    string
	Created      time.Time
}

const scimUserCols = `id, COALESCE(scim_id,''), username, scim_username, display_name, email, external_id, disabled,
	COALESCE(disabled_by,''), managed_by, created_at`

func scanSCIMUser(sc interface{ Scan(...any) error }) (scimUser, error) {
	var u scimUser
	err := sc.Scan(&u.ID, &u.SCIMID, &u.Username, &u.SCIMUsername, &u.DisplayName, &u.Email, &u.ExternalID, &u.Disabled,
		&u.DisabledBy, &u.ManagedBy, &u.Created)
	return u, err
}

// SCIMEnabled reports whether the SCIM endpoint is configured.
func (a *App) SCIMEnabled() bool { return a.SCIM != nil && a.Auth.External != nil }

func (a *App) scimProvider() string { return a.Auth.ExternalName() }

func (a *App) scimBase() string { return strings.TrimRight(a.WebURL, "/") + "/scim/v2" }

// usernameMapping returns the external provider's username mapping (B9).
func (a *App) usernameMapping() config.UsernameMapping {
	switch e := a.Auth.External.(type) {
	case *auth.LDAP:
		return e.Config().UsernameMapping
	case *auth.OIDC:
		return e.Config().UsernameMapping
	}
	return config.UsernameMapping{}
}

// SCIMAuth checks a SCIM request's bearer token against the token file (read on every request, so it can be
// rotated). Failures are audited without the token.
func (a *App) SCIMAuth(ctx context.Context, token, ip, client string) error {
	if !a.SCIMEnabled() {
		return scim.Errorf(http.StatusNotFound, "", "SCIM is not configured")
	}
	b, err := os.ReadFile(a.SCIM.TokenFile)
	want := strings.TrimSpace(string(b))
	if err != nil || len(want) < 16 {
		a.Log.Error("scim token file unreadable or too short", "file", a.SCIM.TokenFile)
		return scim.Errorf(http.StatusInternalServerError, "", "SCIM token is not set up")
	}
	x, y := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(want))
	if token == "" || subtle.ConstantTimeCompare(x[:], y[:]) != 1 {
		a.loginEvent(ctx, "scim.auth_failure", "", "scim", ip, map[string]any{"client": truncate(client, 120), "token_sent": token != ""})
		return scim.Errorf(http.StatusUnauthorized, "", "invalid bearer token")
	}
	a.scimLast.Store(time.Now().Unix())
	return nil
}

func (a *App) scimEvent(ctx context.Context, typ, user string, data map[string]any) {
	a.loginEvent(ctx, typ, user, "scim", "", data)
}

// ---- users

func (a *App) scimEnsureIDs(ctx context.Context) {
	_, _ = a.DB.ExecContext(ctx, `UPDATE users SET scim_id=gen_random_uuid()::text
		WHERE provider=$1 AND scim_id IS NULL AND deprovisioned_at IS NULL`, a.scimProvider())
}

func (a *App) scimUsers(ctx context.Context, extra string, args ...any) ([]scimUser, error) {
	args = append([]any{a.scimProvider()}, args...)
	rows, err := a.DB.QueryContext(ctx, `SELECT `+scimUserCols+` FROM users
		WHERE provider=$1 AND scim_id IS NOT NULL AND deprovisioned_at IS NULL`+extra+` ORDER BY username`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []scimUser
	for rows.Next() {
		u, err := scanSCIMUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (a *App) scimUserByID(ctx context.Context, id string) (*scimUser, error) {
	a.scimEnsureIDs(ctx)
	list, err := a.scimUsers(ctx, ` AND scim_id=$2`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, scim.Errorf(http.StatusNotFound, "", "user %s not found", id)
	}
	return &list[0], nil
}

func (a *App) scimUserRes(u scimUser) map[string]any {
	name := u.SCIMUsername
	if name == "" {
		name = u.Username
	}
	res := map[string]any{
		"schemas":     []any{scim.SchemaUser},
		"id":          u.SCIMID,
		"userName":    name,
		"displayName": u.DisplayName,
		"name":        map[string]any{"formatted": u.DisplayName},
		"active":      !u.Disabled,
		"meta": map[string]any{"resourceType": "User", "created": u.Created.UTC().Format(time.RFC3339),
			"lastModified": u.Created.UTC().Format(time.RFC3339), "location": a.scimBase() + "/Users/" + u.SCIMID},
	}
	if u.Email != "" {
		res["emails"] = []any{map[string]any{"value": u.Email, "type": "work", "primary": true}}
	}
	if u.ExternalID != "" {
		res["externalId"] = u.ExternalID
	}
	return res
}

// SCIMListUsers answers GET /Users (filter, startIndex, count).
func (a *App) SCIMListUsers(ctx context.Context, q url.Values) (map[string]any, error) {
	a.scimEnsureIDs(ctx)
	users, err := a.scimUsers(ctx, "")
	if err != nil {
		return nil, err
	}
	var match func(u scimUser, res map[string]any) bool
	if fs := q.Get("filter"); fs != "" {
		f, err := scim.ParseFilter(fs)
		if err != nil {
			return nil, err
		}
		match = func(_ scimUser, res map[string]any) bool { return f.Match(res) }
		if attr, v, ok := scim.SimpleEq(f); ok && attr == "username" {
			// The IdP looks people up by the name it knows (e.g. a UPN); the username mapping may have shortened it.
			mapped := a.usernameMapping().Map(v)
			match = func(u scimUser, _ map[string]any) bool {
				return config.ASCIILower(u.SCIMUsername) == config.ASCIILower(v) || u.Username == mapped
			}
		}
	}
	all := []any{}
	for _, u := range users {
		res := a.scimUserRes(u)
		if match == nil || match(u, res) {
			all = append(all, res)
		}
	}
	start, lo, hi := scim.Page(q.Get("startIndex"), q.Get("count"), len(all), scimMaxResults)
	return scim.ListResponse(all[lo:hi], len(all), start), nil
}

// SCIMGetUser answers GET /Users/{id}.
func (a *App) SCIMGetUser(ctx context.Context, id string) (map[string]any, error) {
	u, err := a.scimUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return a.scimUserRes(*u), nil
}

// userFields are the attributes Airlock takes from a SCIM user resource.
type userFields struct {
	UserName    string
	DisplayName string
	Email       string
	ExternalID  string
	Active      bool
}

// field returns a top-level attribute, matching the name case-insensitively.
func field(res map[string]any, name string) any {
	if v, ok := res[name]; ok {
		return v
	}
	for k, v := range res {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func boolOf(v any, def bool) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true":
			return true
		case "false":
			return false
		}
	}
	return def
}

func extractUser(res map[string]any) userFields {
	f := userFields{UserName: str(field(res, "userName")), ExternalID: str(field(res, "externalId")), Active: boolOf(field(res, "active"), true)}
	f.DisplayName = str(field(res, "displayName"))
	if name, ok := field(res, "name").(map[string]any); ok && f.DisplayName == "" {
		f.DisplayName = str(field(name, "formatted"))
		if f.DisplayName == "" {
			f.DisplayName = strings.TrimSpace(str(field(name, "givenName")) + " " + str(field(name, "familyName")))
		}
	}
	if emails, ok := field(res, "emails").([]any); ok {
		var primary, work, first string
		for _, e := range emails {
			m, _ := e.(map[string]any)
			v := str(field(m, "value"))
			switch {
			case v == "":
			case boolOf(field(m, "primary"), false) && primary == "":
				primary = v
			case strings.EqualFold(str(field(m, "type")), "work") && work == "":
				work = v
			}
			if first == "" {
				first = v
			}
		}
		f.Email = primary
		if f.Email == "" {
			f.Email = work
		}
		if f.Email == "" {
			f.Email = first
		}
	}
	if len(f.DisplayName) > 200 {
		f.DisplayName = f.DisplayName[:200]
	}
	return f
}

func decodeResource(body []byte) (map[string]any, error) {
	var res map[string]any
	if err := json.Unmarshal(body, &res); err != nil || res == nil {
		return nil, scim.Errorf(http.StatusBadRequest, "invalidSyntax", "the request body is not a JSON object")
	}
	return res, nil
}

// defaultRoles are the roles of a new SCIM account that is in no mapped group: the auto-provisioning default.
func (a *App) defaultRoles(ctx context.Context) []string {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return []string{"user"}
	}
	have, _, err := a.existingRoles(ctx, snap.AutoProvision().Roles)
	if err != nil || have == nil {
		return []string{}
	}
	return have
}

// SCIMCreateUser answers POST /Users. An existing account of the same provider that SCIM doesn't manage yet (for
// example approved from an access request, or soft-deleted earlier) is adopted instead of refused.
func (a *App) SCIMCreateUser(ctx context.Context, body []byte) (map[string]any, error) {
	res, err := decodeResource(body)
	if err != nil {
		return nil, err
	}
	if err := checkUserRes(res, false); err != nil {
		return nil, err
	}
	f := extractUser(res)
	if f.UserName == "" {
		return nil, scim.Errorf(http.StatusBadRequest, "invalidValue", "userName is required")
	}
	name := a.usernameMapping().Map(f.UserName)
	if !config.ValidUsername(name) {
		return nil, scim.Errorf(http.StatusBadRequest, "invalidValue",
			"userName %q can't be used as an Airlock username (lower-case letters, digits, '.', '-', '_'; max 32); configure username_mapping.strip_domains", f.UserName)
	}
	var id int64
	var provider, managedBy string
	var deprov sql.NullTime
	err = a.DB.QueryRowContext(ctx, `SELECT id, provider, managed_by, deprovisioned_at FROM users WHERE username=$1`, name).Scan(&id, &provider, &managedBy, &deprov)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		roles := a.defaultRoles(ctx)
		err = a.DB.QueryRowContext(ctx, `INSERT INTO users (username, display_name, email, roles, provider, managed_by, scim_id, scim_username, external_id)
			VALUES ($1,$2,$3,$4,$5,'scim',gen_random_uuid()::text,$6,$7) RETURNING id`,
			name, f.DisplayName, f.Email, pq.Array(roles), a.scimProvider(), f.UserName, f.ExternalID).Scan(&id)
		var pe *pq.Error
		if errors.As(err, &pe) && pe.Code == "23505" {
			return nil, scim.Errorf(http.StatusConflict, "uniqueness", "userName %q already exists", f.UserName)
		}
		if err != nil {
			return nil, err
		}
		a.scimEvent(ctx, "user.created", name, map[string]any{"username": name, "provider": a.scimProvider(), "roles": roles, "source": "scim"})
		a.settlePendingRequest(ctx, name, roles)
	case err != nil:
		return nil, err
	case provider != a.scimProvider() || managedBy == "config":
		// Q39: SCIM can't claim a local account's name (or another provider's).
		return nil, scim.Errorf(http.StatusConflict, "uniqueness", "userName %q already exists", f.UserName)
	case managedBy == "scim" && !deprov.Valid:
		return nil, scim.Errorf(http.StatusConflict, "uniqueness", "userName %q already exists", f.UserName)
	default:
		if _, err := a.DB.ExecContext(ctx, `UPDATE users SET managed_by='scim', deprovisioned_at=NULL,
			scim_id=COALESCE(scim_id, gen_random_uuid()::text) WHERE id=$1`, id); err != nil {
			return nil, err
		}
		a.scimEvent(ctx, "scim.user.adopted", name, map[string]any{"username": name, "was_deprovisioned": deprov.Valid})
	}
	u, err := a.scimUserRow(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := a.scimApply(ctx, u, f, true); err != nil {
		return nil, err
	}
	return a.scimRender(ctx, id)
}

func (a *App) scimUserRow(ctx context.Context, id int64) (*scimUser, error) {
	u, err := scanSCIMUser(a.DB.QueryRowContext(ctx, `SELECT `+scimUserCols+` FROM users WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (a *App) scimRender(ctx context.Context, id int64) (map[string]any, error) {
	u, err := a.scimUserRow(ctx, id)
	if err != nil {
		return nil, err
	}
	return a.scimUserRes(*u), nil
}

func (a *App) settlePendingRequest(ctx context.Context, username string, roles []string) {
	var reqID int64
	if a.DB.QueryRowContext(ctx, `UPDATE access_requests SET status='approved', decided_at=now(), decided_by='scim', roles=$3
		WHERE provider=$1 AND username=$2 AND status='pending' RETURNING id`, a.scimProvider(), username, pq.Array(roles)).Scan(&reqID) == nil {
		a.scimEvent(ctx, "access.approved", username, map[string]any{"id": reqID, "username": username, "provider": a.scimProvider(),
			"roles": roles, "source": "scim"})
	}
}

// scimApply writes the SCIM attributes of an account and handles active transitions.
func (a *App) scimApply(ctx context.Context, u *scimUser, f userFields, created bool) error {
	if !created && f.UserName != "" && a.usernameMapping().Map(f.UserName) != u.Username {
		return scim.Errorf(http.StatusBadRequest, "mutability", "userName can't change (Airlock accounts can't be renamed)")
	}
	scimName := u.SCIMUsername
	if f.UserName != "" {
		scimName = f.UserName
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE users SET display_name=$2, email=$3, external_id=$4, scim_username=$5, managed_by='scim' WHERE id=$1`,
		u.ID, f.DisplayName, f.Email, f.ExternalID, scimName); err != nil {
		return err
	}
	changed := map[string]any{}
	if f.DisplayName != u.DisplayName {
		changed["display_name"] = f.DisplayName
	}
	if f.Email != u.Email {
		changed["email"] = f.Email
	}
	if len(changed) > 0 && !created {
		changed["username"] = u.Username
		a.scimEvent(ctx, "scim.user.updated", u.Username, changed)
	}
	if f.Active {
		_, err := a.reactivate(ctx, u.ID, u.Username, DisabledBySCIM)
		return err
	}
	_, err := a.deactivate(ctx, u.ID, u.Username, DisabledBySCIM, "scim_inactive")
	return err
}

// SCIMReplaceUser answers PUT /Users/{id}.
func (a *App) SCIMReplaceUser(ctx context.Context, id string, body []byte) (map[string]any, error) {
	u, err := a.scimUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	res, err := decodeResource(body)
	if err != nil {
		return nil, err
	}
	if err := checkUserRes(res, false); err != nil {
		return nil, err
	}
	if err := a.scimApply(ctx, u, extractUser(res), false); err != nil {
		return nil, err
	}
	return a.scimRender(ctx, u.ID)
}

// SCIMPatchUser answers PATCH /Users/{id}.
func (a *App) SCIMPatchUser(ctx context.Context, id string, body []byte) (map[string]any, error) {
	u, err := a.scimUserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	ops, err := scim.ParsePatch(body)
	if err != nil {
		return nil, err
	}
	res := a.scimUserRes(*u)
	if err := scim.ApplyPatch(res, ops); err != nil {
		return nil, err
	}
	if err := checkUserRes(res, true); err != nil {
		return nil, err
	}
	if err := a.scimApply(ctx, u, extractUser(res), false); err != nil {
		return nil, err
	}
	return a.scimRender(ctx, u.ID)
}

// checkUserRes rejects user resources Airlock can't apply: active must be a boolean (or "true"/"false", as Entra
// sends it), and after a PATCH userName and active must still be there (they are required in Airlock's view).
func checkUserRes(res map[string]any, patched bool) error {
	act := field(res, "active")
	switch v := act.(type) {
	case nil:
		if patched {
			return scim.Errorf(http.StatusBadRequest, "invalidValue", "active can't be removed")
		}
	case bool:
	case string:
		if l := strings.ToLower(strings.TrimSpace(v)); l != "true" && l != "false" {
			return scim.Errorf(http.StatusBadRequest, "invalidValue", "active must be true or false")
		}
	default:
		return scim.Errorf(http.StatusBadRequest, "invalidValue", "active must be true or false")
	}
	if patched && str(field(res, "userName")) == "" {
		return scim.Errorf(http.StatusBadRequest, "invalidValue", "userName can't be removed")
	}
	return nil
}

// SCIMDeleteUser answers DELETE /Users/{id}: a soft delete. The account is disabled (sessions end), marked
// deprovisioned and unlinked from SCIM; an admin deletes it (and its home) later.
func (a *App) SCIMDeleteUser(ctx context.Context, id string) error {
	u, err := a.scimUserByID(ctx, id)
	if err != nil {
		return err
	}
	if _, err := a.deactivate(ctx, u.ID, u.Username, DisabledBySCIM, "scim_deleted"); err != nil {
		return err
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE users SET deprovisioned_at=now(), scim_id=NULL, roles_from_scim=FALSE WHERE id=$1`, u.ID); err != nil {
		return err
	}
	_, _ = a.DB.ExecContext(ctx, `DELETE FROM scim_group_members WHERE user_id=$1`, u.ID)
	a.scimEvent(ctx, "scim.user.deprovisioned", u.Username, map[string]any{"username": u.Username})
	return nil
}

// ---- groups

type scimGroup struct {
	ID, DisplayName, ExternalID string
	Created, Updated            time.Time
}

func (a *App) scimGroups(ctx context.Context, where string, args ...any) ([]scimGroup, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT id, display_name, external_id, created_at, updated_at FROM scim_groups`+where+` ORDER BY lower(display_name)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []scimGroup
	for rows.Next() {
		var g scimGroup
		if err := rows.Scan(&g.ID, &g.DisplayName, &g.ExternalID, &g.Created, &g.Updated); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (a *App) scimGroupByID(ctx context.Context, id string) (*scimGroup, error) {
	list, err := a.scimGroups(ctx, ` WHERE id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, scim.Errorf(http.StatusNotFound, "", "group %s not found", id)
	}
	return &list[0], nil
}

func (a *App) scimMembers(ctx context.Context, groupID string) ([]any, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT u.scim_id, u.username FROM scim_group_members m JOIN users u ON u.id=m.user_id
		WHERE m.group_id=$1 AND u.scim_id IS NOT NULL ORDER BY u.username`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"value": id, "display": name, "$ref": a.scimBase() + "/Users/" + id, "type": "User"})
	}
	return out, rows.Err()
}

func (a *App) scimGroupRes(ctx context.Context, g scimGroup, members bool) (map[string]any, error) {
	res := map[string]any{
		"schemas":     []any{scim.SchemaGroup},
		"id":          g.ID,
		"displayName": g.DisplayName,
		"meta": map[string]any{"resourceType": "Group", "created": g.Created.UTC().Format(time.RFC3339),
			"lastModified": g.Updated.UTC().Format(time.RFC3339), "location": a.scimBase() + "/Groups/" + g.ID},
	}
	if g.ExternalID != "" {
		res["externalId"] = g.ExternalID
	}
	if members {
		m, err := a.scimMembers(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		res["members"] = m
	}
	return res, nil
}

func excludesMembers(q url.Values) bool {
	for _, v := range strings.Split(q.Get("excludedAttributes"), ",") {
		if strings.EqualFold(strings.TrimSpace(v), "members") {
			return true
		}
	}
	return false
}

// SCIMListGroups answers GET /Groups.
func (a *App) SCIMListGroups(ctx context.Context, q url.Values) (map[string]any, error) {
	groups, err := a.scimGroups(ctx, "")
	if err != nil {
		return nil, err
	}
	var f scim.Filter
	if fs := q.Get("filter"); fs != "" {
		if f, err = scim.ParseFilter(fs); err != nil {
			return nil, err
		}
	}
	all := []any{}
	for _, g := range groups {
		// Filters may test members, so render them; drop them afterwards when excluded.
		res, err := a.scimGroupRes(ctx, g, true)
		if err != nil {
			return nil, err
		}
		if f != nil && !f.Match(res) {
			continue
		}
		if excludesMembers(q) {
			delete(res, "members")
		}
		all = append(all, res)
	}
	start, lo, hi := scim.Page(q.Get("startIndex"), q.Get("count"), len(all), scimMaxResults)
	return scim.ListResponse(all[lo:hi], len(all), start), nil
}

// SCIMGetGroup answers GET /Groups/{id}.
func (a *App) SCIMGetGroup(ctx context.Context, id string, q url.Values) (map[string]any, error) {
	g, err := a.scimGroupByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return a.scimGroupRes(ctx, *g, !excludesMembers(q))
}

type groupFields struct {
	DisplayName string
	ExternalID  string
	Members     []string // SCIM user ids
	HasMembers  bool
}

func extractGroup(res map[string]any) groupFields {
	f := groupFields{DisplayName: str(field(res, "displayName")), ExternalID: str(field(res, "externalId"))}
	mv := field(res, "members")
	f.HasMembers = mv != nil
	if ms, ok := mv.([]any); ok {
		for _, m := range ms {
			if mm, ok := m.(map[string]any); ok {
				if v := str(field(mm, "value")); v != "" {
					f.Members = append(f.Members, v)
				}
			}
		}
	}
	return f
}

// SCIMCreateGroup answers POST /Groups.
func (a *App) SCIMCreateGroup(ctx context.Context, body []byte) (map[string]any, error) {
	res, err := decodeResource(body)
	if err != nil {
		return nil, err
	}
	f := extractGroup(res)
	if f.DisplayName == "" || len(f.DisplayName) > 256 {
		return nil, scim.Errorf(http.StatusBadRequest, "invalidValue", "displayName is required (at most 256 characters)")
	}
	var id string
	err = a.DB.QueryRowContext(ctx, `INSERT INTO scim_groups (display_name, external_id) VALUES ($1,$2) RETURNING id`, f.DisplayName, f.ExternalID).Scan(&id)
	var pe *pq.Error
	if errors.As(err, &pe) && pe.Code == "23505" {
		return nil, scim.Errorf(http.StatusConflict, "uniqueness", "group %q already exists", f.DisplayName)
	}
	if err != nil {
		return nil, err
	}
	a.scimEvent(ctx, "scim.group.created", "", map[string]any{"group": f.DisplayName, "id": id})
	if err := a.scimSetMembers(ctx, id, f.Members); err != nil {
		return nil, err
	}
	g, err := a.scimGroupByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return a.scimGroupRes(ctx, *g, true)
}

// scimSetMembers replaces a group's members (unknown or foreign user ids are ignored) and recomputes the roles of
// everyone who joined or left.
func (a *App) scimSetMembers(ctx context.Context, groupID string, scimIDs []string) error {
	before, err := a.groupMemberIDs(ctx, groupID)
	if err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM scim_group_members WHERE group_id=$1`, groupID); err != nil {
		return err
	}
	if len(scimIDs) > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO scim_group_members (group_id, user_id)
			SELECT $1, id FROM users WHERE scim_id = ANY($2) AND provider=$3 ON CONFLICT DO NOTHING`,
			groupID, pq.Array(scimIDs), a.scimProvider()); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE scim_groups SET updated_at=now() WHERE id=$1`, groupID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	after, err := a.groupMemberIDs(ctx, groupID)
	if err != nil {
		return err
	}
	return a.recomputeGroupRoles(ctx, append(before, after...))
}

func (a *App) groupMemberIDs(ctx context.Context, groupID string) ([]int64, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT user_id FROM scim_group_members WHERE group_id=$1`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (a *App) scimWriteGroup(ctx context.Context, g *scimGroup, f groupFields, current []string) (map[string]any, error) {
	if f.DisplayName == "" {
		f.DisplayName = g.DisplayName
	}
	_, err := a.DB.ExecContext(ctx, `UPDATE scim_groups SET display_name=$2, external_id=$3, updated_at=now() WHERE id=$1`, g.ID, f.DisplayName, f.ExternalID)
	var pe *pq.Error
	if errors.As(err, &pe) && pe.Code == "23505" {
		return nil, scim.Errorf(http.StatusConflict, "uniqueness", "group %q already exists", f.DisplayName)
	}
	if err != nil {
		return nil, err
	}
	members := current
	if f.HasMembers {
		members = f.Members
	}
	if err := a.scimSetMembers(ctx, g.ID, members); err != nil {
		return nil, err
	}
	if f.DisplayName != g.DisplayName {
		// The mapping matches names: a rename can change roles.
		ids, _ := a.groupMemberIDs(ctx, g.ID)
		if err := a.recomputeGroupRoles(ctx, ids); err != nil {
			return nil, err
		}
	}
	a.scimEvent(ctx, "scim.group.updated", "", map[string]any{"group": f.DisplayName, "id": g.ID, "members": len(members)})
	ng, err := a.scimGroupByID(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	return a.scimGroupRes(ctx, *ng, true)
}

func memberValues(res map[string]any) []string {
	var out []string
	if ms, ok := res["members"].([]any); ok {
		for _, m := range ms {
			if mm, ok := m.(map[string]any); ok {
				if v := str(mm["value"]); v != "" {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// SCIMReplaceGroup answers PUT /Groups/{id}.
func (a *App) SCIMReplaceGroup(ctx context.Context, id string, body []byte) (map[string]any, error) {
	g, err := a.scimGroupByID(ctx, id)
	if err != nil {
		return nil, err
	}
	res, err := decodeResource(body)
	if err != nil {
		return nil, err
	}
	f := extractGroup(res)
	f.HasMembers = true // PUT replaces the whole resource: no members means none
	return a.scimWriteGroup(ctx, g, f, nil)
}

// SCIMPatchGroup answers PATCH /Groups/{id} (renames and member changes).
func (a *App) SCIMPatchGroup(ctx context.Context, id string, body []byte) (map[string]any, error) {
	g, err := a.scimGroupByID(ctx, id)
	if err != nil {
		return nil, err
	}
	ops, err := scim.ParsePatch(body)
	if err != nil {
		return nil, err
	}
	res, err := a.scimGroupRes(ctx, *g, true)
	if err != nil {
		return nil, err
	}
	if err := scim.ApplyPatch(res, ops); err != nil {
		return nil, err
	}
	f := extractGroup(res)
	f.Members, f.HasMembers = memberValues(res), true
	return a.scimWriteGroup(ctx, g, f, nil)
}

// SCIMDeleteGroup answers DELETE /Groups/{id}.
func (a *App) SCIMDeleteGroup(ctx context.Context, id string) error {
	g, err := a.scimGroupByID(ctx, id)
	if err != nil {
		return err
	}
	ids, err := a.groupMemberIDs(ctx, id)
	if err != nil {
		return err
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM scim_groups WHERE id=$1`, id); err != nil {
		return err
	}
	a.scimEvent(ctx, "scim.group.deleted", "", map[string]any{"group": g.DisplayName, "id": id})
	return a.recomputeGroupRoles(ctx, ids)
}

// ---- group → roles

// mappedRoles computes the roles from a user's groups (pure). ok is false when no group is mapped.
func mappedRoles(mapping []settings.GroupRole, groups [][2]string) (roles []string, ok bool) {
	set := map[string]bool{}
	for _, m := range mapping {
		for _, g := range groups {
			if strings.EqualFold(m.Group, g[0]) || g[1] != "" && m.Group == g[1] {
				ok = true
				for _, r := range m.Roles {
					set[r] = true
				}
			}
		}
	}
	for r := range set {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	return roles, ok
}

// recomputeGroupRoles applies the scim.group_roles mapping to users: a user in at least one mapped group gets
// exactly the mapped roles (locked in the admin UI); a user who left all mapped groups falls back to the default
// roles and becomes admin-managed again.
func (a *App) recomputeGroupRoles(ctx context.Context, userIDs []int64) error {
	if len(userIDs) == 0 {
		return nil
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return err
	}
	mapping := snap.GroupRoles()
	seen := map[int64]bool{}
	for _, id := range userIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if err := a.recomputeUserRoles(ctx, id, mapping); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) recomputeUserRoles(ctx context.Context, id int64, mapping []settings.GroupRole) error {
	var username string
	var current []string
	var fromSCIM bool
	err := a.DB.QueryRowContext(ctx, `SELECT username, roles, roles_from_scim FROM users WHERE id=$1 AND managed_by='scim' AND deprovisioned_at IS NULL`, id).
		Scan(&username, pq.Array(&current), &fromSCIM)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT g.display_name, g.external_id FROM scim_group_members m JOIN scim_groups g ON g.id=m.group_id WHERE m.user_id=$1`, id)
	if err != nil {
		return err
	}
	var groups [][2]string
	for rows.Next() {
		var n, e string
		if err := rows.Scan(&n, &e); err != nil {
			rows.Close()
			return err
		}
		groups = append(groups, [2]string{n, e})
	}
	rows.Close()
	want, ok := mappedRoles(mapping, groups)
	switch {
	case ok:
		want, _, err = a.existingRoles(ctx, want)
		if err != nil {
			return err
		}
	case fromSCIM:
		want = a.defaultRoles(ctx)
	default:
		return nil // admin-managed roles stay as they are
	}
	sorted := append([]string(nil), current...)
	sort.Strings(sorted)
	if want == nil {
		want = []string{}
	}
	if strings.Join(sorted, ",") == strings.Join(want, ",") && fromSCIM == ok {
		return nil
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE users SET roles=$2, roles_from_scim=$3 WHERE id=$1`, id, pq.Array(want), ok); err != nil {
		return err
	}
	if strings.Join(sorted, ",") != strings.Join(want, ",") {
		a.scimEvent(ctx, "user.roles_changed", username, map[string]any{"username": username, "roles": want, "previous": current, "source": "scim_group"})
	}
	return nil
}

// recomputeAllGroupRoles re-applies the mapping to every SCIM account (reconciler; picks up mapping changes).
func (a *App) recomputeAllGroupRoles(ctx context.Context) {
	if !a.SCIMEnabled() {
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT id FROM users WHERE managed_by='scim' AND deprovisioned_at IS NULL`)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := a.recomputeGroupRoles(ctx, ids); err != nil {
		a.Log.Warn("scim group roles", "error", err.Error())
	}
}

// SCIMStatus is the admin view of the SCIM endpoint.
type SCIMStatus struct {
	Enabled     bool       `json:"enabled"`
	Endpoint    string     `json:"endpoint,omitempty"`
	TokenFile   string     `json:"token_file,omitempty"`
	LastRequest *time.Time `json:"last_request,omitempty"`
	Users       int        `json:"users"`
	Groups      int        `json:"groups"`
	Deprovision int        `json:"deprovisioned"`
}

func (a *App) scimStatus(ctx context.Context) SCIMStatus {
	if !a.SCIMEnabled() {
		return SCIMStatus{}
	}
	st := SCIMStatus{Enabled: true, Endpoint: a.scimBase(), TokenFile: a.SCIM.TokenFile}
	if t := a.scimLast.Load(); t > 0 {
		lt := time.Unix(t, 0).UTC()
		st.LastRequest = &lt
	}
	_ = a.DB.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE managed_by='scim' AND deprovisioned_at IS NULL),
		count(*) FILTER (WHERE deprovisioned_at IS NOT NULL), (SELECT count(*) FROM scim_groups) FROM users`).Scan(&st.Users, &st.Deprovision, &st.Groups)
	return st
}

// SCIMBase is the public SCIM endpoint (for meta.location).
func (a *App) SCIMBase() string { return a.scimBase() }
