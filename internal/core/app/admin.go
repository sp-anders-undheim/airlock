package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"airlock/internal/api"
	"airlock/internal/core/auth"
	"airlock/internal/core/config"
	"airlock/internal/core/registry"
	"airlock/internal/core/settings"
)

var errManaged = &Error{Status: http.StatusConflict, Code: "managed_by_config", Msg: "Managed by config: change it in the config file."}

// AdminUser is a user as shown in the admin UI.
type AdminUser struct {
	Username     string     `json:"username"`
	DisplayName  string     `json:"display_name"`
	Roles        []string   `json:"roles"`
	Disabled     bool       `json:"disabled"`
	Provider     string     `json:"provider"`
	ProviderName string     `json:"provider_name"`
	Email        string     `json:"email"`
	ManagedBy    string     `json:"managed_by"`
	HasPassword  bool       `json:"has_password"`
	UID          int        `json:"uid"`
	CreatedAt    time.Time  `json:"created_at"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
	Active       int        `json:"active_sessions"`
	Keys         int        `json:"keys"`
	HomeUsed     int64      `json:"home_used"`
	HomeQuota    int64      `json:"home_quota"`
	// Provisioning (B7/B8): who disabled the account, a SCIM soft delete, roles set by SCIM groups.
	DisabledBy    string     `json:"disabled_by,omitempty"`
	Deprovisioned *time.Time `json:"deprovisioned_at,omitempty"`
	RolesFromSCIM bool       `json:"roles_from_scim,omitempty"`
}

// AdminUserInput creates or updates a user. Nil fields are left unchanged on update.
type AdminUserInput struct {
	Username    string    `json:"username"`
	DisplayName *string   `json:"display_name"`
	Password    *string   `json:"password"`
	Roles       *[]string `json:"roles"`
	Disabled    *bool     `json:"disabled"`
	// Provider is "static" (default) or the external provider, for users created in advance (B4).
	Provider string `json:"provider"`
}

func (a *App) adminEvent(ctx context.Context, act *Actor, typ string, data map[string]any) {
	a.Audit.Emit(ctx, act.audit("admin."+typ, data))
}

// AdminListUsers lists all users.
func (a *App) AdminListUsers(ctx context.Context) ([]AdminUser, error) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT u.username, u.display_name, u.roles, u.disabled, u.provider, u.email, u.managed_by, u.password_hash<>'', u.uid,
		u.created_at, u.last_login_at,
		(SELECT count(*) FROM sessions s WHERE s.user_id=u.id AND s.state<>'ended'),
		(SELECT count(*) FROM ssh_keys k WHERE k.user_id=u.id),
		COALESCE((SELECT used_bytes FROM volumes v WHERE v.user_id=u.id), 0),
		COALESCE(u.disabled_by, ''), u.deprovisioned_at, u.roles_from_scim
		FROM users u ORDER BY u.username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminUser{}
	for rows.Next() {
		var u AdminUser
		var last, deprov sql.NullTime
		if err := rows.Scan(&u.Username, &u.DisplayName, pq.Array(&u.Roles), &u.Disabled, &u.Provider, &u.Email, &u.ManagedBy, &u.HasPassword, &u.UID,
			&u.CreatedAt, &last, &u.Active, &u.Keys, &u.HomeUsed, &u.DisabledBy, &deprov, &u.RolesFromSCIM); err != nil {
			return nil, err
		}
		u.LastLoginAt = nullTime(last)
		u.Deprovisioned = nullTime(deprov)
		u.ProviderName = a.Auth.ProviderName(u.Provider)
		u.HomeQuota = int64(snap.Quota("home_gib", u.Username, u.Roles) * (1 << 30))
		out = append(out, u)
	}
	return out, rows.Err()
}

func (a *App) checkRoles(ctx context.Context, roles []string) error {
	for _, r := range roles {
		var n int
		if err := a.DB.QueryRowContext(ctx, `SELECT count(*) FROM roles WHERE name=$1`, r).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return errf(http.StatusBadRequest, "unknown_role", "unknown role %q", r)
		}
	}
	return nil
}

func validPassword(pw string) error {
	if len(pw) < 8 {
		return errf(http.StatusBadRequest, "weak_password", "passwords need at least 8 characters")
	}
	return nil
}

// AdminCreateUser creates a UI-managed user: a local account (optionally with a password) or an external user
// in advance, who can then log in without an access request (B4).
func (a *App) AdminCreateUser(ctx context.Context, act *Actor, in AdminUserInput) error {
	in.Username = strings.TrimSpace(in.Username)
	if in.Provider == "" {
		in.Provider = auth.ProviderStatic
	}
	if in.Provider != auth.ProviderStatic {
		in.Username = auth.NormalizeLogin(in.Username)
		if in.Provider != a.Auth.ExternalName() {
			return errf(http.StatusBadRequest, "bad_provider", "unknown provider %q", in.Provider)
		}
		if in.Password != nil && *in.Password != "" {
			return errf(http.StatusBadRequest, "external_password", "%s users have no Airlock password.", a.Auth.ProviderName(in.Provider))
		}
	}
	if !config.ValidUsername(in.Username) {
		return errf(http.StatusBadRequest, "bad_username", "usernames: lowercase letters, digits, '.', - and _, starting with a letter (max 32)")
	}
	roles := []string{"user"}
	if in.Roles != nil {
		roles = *in.Roles
	}
	if err := a.checkRoles(ctx, roles); err != nil {
		return err
	}
	hash := ""
	if in.Password != nil && *in.Password != "" {
		if err := validPassword(*in.Password); err != nil {
			return err
		}
		hash = auth.HashPassword(*in.Password)
	}
	dn := ""
	if in.DisplayName != nil {
		dn = strings.TrimSpace(*in.DisplayName)
	}
	_, err := a.DB.ExecContext(ctx, `INSERT INTO users (username, display_name, password_hash, roles, provider, managed_by) VALUES ($1,$2,$3,$4,$5,'ui')`,
		in.Username, dn, hash, pq.Array(roles), in.Provider)
	var pe *pq.Error
	if errors.As(err, &pe) && pe.Code == "23505" {
		return errf(http.StatusConflict, "exists", "user %q already exists", in.Username)
	}
	if err != nil {
		return err
	}
	a.Audit.Emit(ctx, act.audit("user.created", map[string]any{"username": in.Username, "roles": roles, "provider": in.Provider, "source": "admin"}))
	// A pending request of the same person is settled by the account.
	var reqID int64
	if a.DB.QueryRowContext(ctx, `UPDATE access_requests SET status='approved', decided_at=now(), decided_by=$3, roles=$4
		WHERE provider=$1 AND username=$2 AND status='pending' RETURNING id`, in.Provider, in.Username, act.ID.Username, pq.Array(roles)).Scan(&reqID) == nil {
		a.Audit.Emit(ctx, act.audit("access.approved", map[string]any{"id": reqID, "username": in.Username, "provider": in.Provider, "roles": roles, "source": "user_created"}))
	}
	return nil
}

func (a *App) userManagedBy(ctx context.Context, username string) (int64, string, error) {
	id, mb, _, err := a.userRow(ctx, username)
	return id, mb, err
}

func (a *App) userRow(ctx context.Context, username string) (int64, string, string, error) {
	var id int64
	var mb, provider string
	err := a.DB.QueryRowContext(ctx, `SELECT id, managed_by, provider FROM users WHERE username=$1`, username).Scan(&id, &mb, &provider)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", "", errf(http.StatusNotFound, "no_user", "no user %q", username)
	}
	return id, mb, provider, err
}

// AdminUpdateUser changes roles, display name, disabled flag or password.
func (a *App) AdminUpdateUser(ctx context.Context, act *Actor, username string, in AdminUserInput) error {
	id, mb, provider, err := a.userRow(ctx, username)
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	if in.Password != nil && provider != auth.ProviderStatic {
		return errf(http.StatusBadRequest, "external_password", "Password is managed in %s.", a.Auth.ProviderName(provider))
	}
	var fromSCIM bool
	if err := a.DB.QueryRowContext(ctx, `SELECT roles_from_scim FROM users WHERE id=$1`, id).Scan(&fromSCIM); err != nil {
		return err
	}
	if mb == "scim" && in.DisplayName != nil {
		return errf(http.StatusConflict, "managed_by_scim", "Managed by SCIM: change the name in the identity provider.")
	}
	if fromSCIM && in.Roles != nil {
		return errf(http.StatusConflict, "roles_from_scim", "Roles are set by SCIM groups: change the group membership in the identity provider.")
	}
	data := map[string]any{"username": username}
	if in.Roles != nil {
		if err := a.checkRoles(ctx, *in.Roles); err != nil {
			return err
		}
		if username == act.ID.Username && !contains(*in.Roles, "admin") && contains(act.ID.Roles, "admin") {
			return errf(http.StatusBadRequest, "self_lockout", "you can't remove your own admin role")
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE users SET roles=$2 WHERE id=$1`, id, pq.Array(*in.Roles)); err != nil {
			return err
		}
		data["roles"] = *in.Roles
	}
	if in.DisplayName != nil {
		if _, err := a.DB.ExecContext(ctx, `UPDATE users SET display_name=$2 WHERE id=$1`, id, strings.TrimSpace(*in.DisplayName)); err != nil {
			return err
		}
		data["display_name"] = *in.DisplayName
	}
	if in.Disabled != nil {
		if username == act.ID.Username && *in.Disabled {
			return errf(http.StatusBadRequest, "self_lockout", "you can't disable yourself")
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE users SET disabled=$2, disabled_by=CASE WHEN $2 THEN $3 ELSE NULL END,
			deprovisioned_at=CASE WHEN $2 THEN deprovisioned_at ELSE NULL END WHERE id=$1`, id, *in.Disabled, DisabledByAdmin); err != nil {
			return err
		}
		if *in.Disabled {
			_, _ = a.DB.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id=$1`, id)
		}
		data["disabled"] = *in.Disabled
	}
	if in.Password != nil {
		if err := validPassword(*in.Password); err != nil {
			return err
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, id, auth.HashPassword(*in.Password)); err != nil {
			return err
		}
		data["password_reset"] = true
	}
	a.adminEvent(ctx, act, "user.updated", data)
	return nil
}

// AdminDeleteUser ends the user's sessions, deletes their home volume and removes the user.
func (a *App) AdminDeleteUser(ctx context.Context, act *Actor, username string) error {
	id, mb, err := a.userManagedBy(ctx, username)
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	if username == act.ID.Username {
		return errf(http.StatusBadRequest, "self_lockout", "you can't delete yourself")
	}
	list, err := a.querySessions(ctx, `s.user_id=$1 AND s.state<>'ended'`, id)
	if err != nil {
		return err
	}
	for i := range list {
		a.endSession(ctx, &list[i], api.ReasonAdmin, "", act)
	}
	var vol string
	if a.DB.QueryRowContext(ctx, `SELECT name FROM volumes WHERE user_id=$1`, id).Scan(&vol) == nil {
		if err := a.Storage.Delete(ctx, vol); err != nil {
			a.Log.Warn("delete volume", "volume", vol, "error", err.Error())
		}
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM users WHERE id=$1`, id); err != nil {
		return err
	}
	for _, f := range settings.QuotaFields {
		_, _ = a.DB.ExecContext(ctx, `DELETE FROM settings WHERE key=$1 AND config_value IS NULL`, "quota.user."+username+"."+f)
	}
	a.adminEvent(ctx, act, "user.deleted", map[string]any{"username": username, "volume": vol})
	return nil
}

// AdminRole is a role as shown in the admin UI.
type AdminRole struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	ManagedBy   string   `json:"managed_by"`
	Users       int      `json:"users"`
}

// AdminListRoles lists roles.
func (a *App) AdminListRoles(ctx context.Context) ([]AdminRole, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT r.name, r.description, r.permissions, r.managed_by,
		(SELECT count(*) FROM users u WHERE r.name = ANY(u.roles)) FROM roles r ORDER BY r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminRole{}
	for rows.Next() {
		var r AdminRole
		if err := rows.Scan(&r.Name, &r.Description, pq.Array(&r.Permissions), &r.ManagedBy, &r.Users); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AdminSaveRole creates or updates a UI-managed role.
func (a *App) AdminSaveRole(ctx context.Context, act *Actor, r AdminRole) error {
	if !config.ValidUsername(r.Name) {
		return errf(http.StatusBadRequest, "bad_name", "role names: lowercase letters, digits, - and _")
	}
	for _, p := range r.Permissions {
		if !contains(AllPermissions, p) {
			return errf(http.StatusBadRequest, "bad_permission", "unknown permission %q", p)
		}
	}
	var mb string
	err := a.DB.QueryRowContext(ctx, `SELECT managed_by FROM roles WHERE name=$1`, r.Name).Scan(&mb)
	if err == nil && mb == "config" {
		return errManaged
	}
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO roles (name, description, permissions, managed_by) VALUES ($1,$2,$3,'ui')
		ON CONFLICT (name) DO UPDATE SET description=$2, permissions=$3`, r.Name, r.Description, pq.Array(nonNil(r.Permissions))); err != nil {
		return err
	}
	a.adminEvent(ctx, act, "role.saved", map[string]any{"role": r.Name, "permissions": r.Permissions})
	return nil
}

// AdminDeleteRole deletes an unused UI-managed role.
func (a *App) AdminDeleteRole(ctx context.Context, act *Actor, name string) error {
	var mb string
	var users int
	err := a.DB.QueryRowContext(ctx, `SELECT managed_by, (SELECT count(*) FROM users WHERE $1 = ANY(roles)) FROM roles WHERE name=$1`, name).Scan(&mb, &users)
	if errors.Is(err, sql.ErrNoRows) {
		return errf(http.StatusNotFound, "no_role", "no role %q", name)
	}
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	if users > 0 {
		return errf(http.StatusConflict, "role_in_use", "%d user(s) still have this role", users)
	}
	_, err = a.DB.ExecContext(ctx, `DELETE FROM roles WHERE name=$1`, name)
	a.adminEvent(ctx, act, "role.deleted", map[string]any{"role": name})
	return err
}

// AdminSettings returns every known setting with its precedence state, plus the quota overrides in use.
func (a *App) AdminSettings(ctx context.Context) ([]settings.Resolved, error) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]settings.Resolved, 0, len(snap.Values))
	for _, v := range snap.Values {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// AdminSetSetting stores a UI value. Settings defined in the config file are locked.
func (a *App) AdminSetSetting(ctx context.Context, act *Actor, key string, value json.RawMessage) error {
	norm, err := settings.Validate(key, value)
	if err != nil {
		return errf(http.StatusBadRequest, "bad_setting", "%s", err.Error())
	}
	var cfgVal []byte
	var oldUI []byte
	_ = a.DB.QueryRowContext(ctx, `SELECT config_value, ui_value FROM settings WHERE key=$1`, key).Scan(&cfgVal, &oldUI)
	if cfgVal != nil && string(cfgVal) != "null" {
		return errManaged
	}
	var v any = []byte(norm)
	if string(norm) == "null" {
		v = nil
	}
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO settings (key, ui_value, updated_at, updated_by) VALUES ($1,$2,now(),$3)
		ON CONFLICT (key) DO UPDATE SET ui_value=$2, updated_at=now(), updated_by=$3`, key, v, act.ID.Username); err != nil {
		return err
	}
	a.Audit.Emit(ctx, act.audit("setting.changed", map[string]any{"key": key, "source": "ui", "old": raw(oldUI), "new": raw(norm)}))
	if strings.HasPrefix(key, "quota.") && strings.HasSuffix(key, ".home_gib") {
		a.resizeHomes(ctx)
	}
	a.settingChanged(ctx, key)
	return nil
}

// settingChanged applies side effects of a changed setting at once (the reconciler would catch up later).
func (a *App) settingChanged(ctx context.Context, key string) {
	if key == settings.KeySCIMGroupRoles {
		a.recomputeAllGroupRoles(ctx)
	}
}

// AdminClearSetting removes the UI value (the setting falls back to the default).
func (a *App) AdminClearSetting(ctx context.Context, act *Actor, key string) error {
	if _, ok := settings.Lookup(key); !ok {
		return errf(http.StatusBadRequest, "bad_setting", "unknown setting %q", key)
	}
	var cfgVal []byte
	_ = a.DB.QueryRowContext(ctx, `SELECT config_value FROM settings WHERE key=$1`, key).Scan(&cfgVal)
	if cfgVal != nil {
		return errManaged
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE settings SET ui_value=NULL, updated_at=now(), updated_by=$2 WHERE key=$1`, key, act.ID.Username); err != nil {
		return err
	}
	a.Audit.Emit(ctx, act.audit("setting.changed", map[string]any{"key": key, "source": "ui", "change": "cleared"}))
	a.settingChanged(ctx, key)
	return nil
}

// resizeHomes asks the storage driver to apply the current home quotas (a no-op for soft-quota docker volumes).
func (a *App) resizeHomes(ctx context.Context) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT v.name, u.username, u.roles FROM volumes v JOIN users u ON u.id=v.user_id`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var name, user string
		var roles []string
		if rows.Scan(&name, &user, pq.Array(&roles)) == nil {
			_ = a.Storage.Resize(ctx, name, int64(snap.Quota("home_gib", user, roles)*(1<<30)))
		}
	}
}

// AdminImage is a catalogue image as shown in the admin UI.
type AdminImage struct {
	Name     string `json:"name"`
	Registry string `json:"registry"` // registry key
	Path     string `json:"path"`     // path inside the registry
	// Repository is the full reference without tag (read-only, computed from registry + path).
	Repository  string     `json:"repository"`
	Description string     `json:"description"`
	Tools       []string   `json:"tools"`
	Roles       []string   `json:"roles"`
	Approved    bool       `json:"approved"`
	ManagedBy   string     `json:"managed_by"`
	Tags        []AdminTag `json:"tags"`
}

// AdminTag is one tag in the admin UI.
type AdminTag struct {
	Tag         string     `json:"tag"`
	Approved    bool       `json:"approved"`
	Deprecated  bool       `json:"deprecated"`
	EOL         string     `json:"eol"`
	Digest      string     `json:"digest"`
	Version     string     `json:"version"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	CheckedAt   *time.Time `json:"checked_at,omitempty"`
	InUse       int        `json:"in_use"`
}

// AdminListImages lists the whole catalogue including unapproved entries.
func (a *App) AdminListImages(ctx context.Context) ([]AdminImage, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT i.id, i.name, i.registry, i.path, i.description, i.tools, i.roles, i.approved, i.managed_by FROM images i ORDER BY i.name`)
	if err != nil {
		return nil, err
	}
	var out []AdminImage
	var ids []int64
	for rows.Next() {
		var im AdminImage
		var id int64
		if err := rows.Scan(&id, &im.Name, &im.Registry, &im.Path, &im.Description, pq.Array(&im.Tools), pq.Array(&im.Roles), &im.Approved, &im.ManagedBy); err != nil {
			rows.Close()
			return nil, err
		}
		im.Tags = []AdminTag{}
		out = append(out, im)
		ids = append(ids, id)
	}
	rows.Close()
	for i, id := range ids {
		out[i].Repository = a.imageRef(ctx, out[i].Registry, out[i].Path)
		trows, err := a.DB.QueryContext(ctx, `SELECT t.tag, t.approved, t.deprecated, t.eol, t.digest, t.version, t.published_at, t.checked_at,
			(SELECT count(*) FROM sessions s WHERE s.registry=$2 AND s.path=$3 AND s.tag=t.tag AND s.state<>'ended')
			FROM image_tags t WHERE t.image_id=$1 ORDER BY t.position, t.tag`, id, out[i].Registry, out[i].Path)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var t AdminTag
			var eol, pub, chk sql.NullTime
			if err := trows.Scan(&t.Tag, &t.Approved, &t.Deprecated, &eol, &t.Digest, &t.Version, &pub, &chk, &t.InUse); err != nil {
				trows.Close()
				return nil, err
			}
			if eol.Valid {
				t.EOL = eol.Time.Format("2006-01-02")
			}
			t.PublishedAt, t.CheckedAt = nullTime(pub), nullTime(chk)
			out[i].Tags = append(out[i].Tags, t)
		}
		trows.Close()
	}
	if out == nil {
		out = []AdminImage{}
	}
	return out, nil
}

func (a *App) imageManaged(ctx context.Context, name string) (int64, string, error) {
	var id int64
	var mb string
	err := a.DB.QueryRowContext(ctx, `SELECT id, managed_by FROM images WHERE name=$1`, name).Scan(&id, &mb)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", errf(http.StatusNotFound, "unknown_image", "no image %q", name)
	}
	return id, mb, err
}

// AdminSaveImage creates or updates a UI-managed image (tags are managed separately).
func (a *App) AdminSaveImage(ctx context.Context, act *Actor, im AdminImage, create bool) error {
	if !config.ValidImageName(im.Name) {
		return errf(http.StatusBadRequest, "bad_name", "image names: lowercase letters, digits, - and _")
	}
	im.Path = strings.Trim(strings.TrimSpace(im.Path), "/")
	if !registry.ValidPath(im.Path) {
		return errf(http.StatusBadRequest, "bad_path", "path must be the image path inside the registry without tag, e.g. airlock/tools")
	}
	if _, err := a.registryEntry(ctx, im.Registry); err != nil {
		return errf(http.StatusBadRequest, "unknown_registry", "pick one of the configured registries")
	}
	if err := a.checkRoles(ctx, im.Roles); err != nil {
		return err
	}
	_, mb, err := a.imageManaged(ctx, im.Name)
	exists := err == nil
	if exists && mb == "config" {
		return errManaged
	}
	if create && exists {
		return errf(http.StatusConflict, "exists", "image %q already exists", im.Name)
	}
	if !create && !exists {
		return err
	}
	if create {
		var id int64
		if err := a.DB.QueryRowContext(ctx, `INSERT INTO images (name, registry, path, description, tools, roles, approved, managed_by) VALUES ($1,$2,$3,$4,$5,$6,$7,'ui') RETURNING id`,
			im.Name, im.Registry, im.Path, im.Description, pq.Array(nonNil(im.Tools)), pq.Array(nonNil(im.Roles)), im.Approved).Scan(&id); err != nil {
			return err
		}
		_, _ = a.DB.ExecContext(ctx, `INSERT INTO image_tags (image_id, tag, approved) VALUES ($1, 'latest', TRUE) ON CONFLICT DO NOTHING`, id)
	} else if _, err := a.DB.ExecContext(ctx, `UPDATE images SET registry=$2, path=$3, description=$4, tools=$5, roles=$6, approved=$7 WHERE name=$1`,
		im.Name, im.Registry, im.Path, im.Description, pq.Array(nonNil(im.Tools)), pq.Array(nonNil(im.Roles)), im.Approved); err != nil {
		return err
	}
	a.adminEvent(ctx, act, "image.saved", map[string]any{"image": im.Name, "registry": im.Registry, "path": im.Path, "approved": im.Approved, "roles": im.Roles, "created": create})
	return nil
}

// AdminDeleteImage removes a UI-managed image from the catalogue (running sessions are not affected).
func (a *App) AdminDeleteImage(ctx context.Context, act *Actor, name string) error {
	_, mb, err := a.imageManaged(ctx, name)
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	_, err = a.DB.ExecContext(ctx, `DELETE FROM images WHERE name=$1`, name)
	_, _ = a.DB.ExecContext(ctx, `DELETE FROM favourites WHERE image_name=$1`, name)
	a.adminEvent(ctx, act, "image.deleted", map[string]any{"image": name})
	return err
}

// AdminSaveTag adds or updates a tag of a UI-managed image (approve, deprecate with an end-of-life date).
func (a *App) AdminSaveTag(ctx context.Context, act *Actor, image string, t AdminTag) error {
	id, mb, err := a.imageManaged(ctx, image)
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	if !config.ValidTag(t.Tag) {
		return errf(http.StatusBadRequest, "bad_tag", "invalid tag %q", t.Tag)
	}
	var eol any
	if t.EOL != "" {
		if _, err := time.Parse("2006-01-02", t.EOL); err != nil {
			return errf(http.StatusBadRequest, "bad_eol", "end of life must be YYYY-MM-DD")
		}
		eol = t.EOL
	}
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO image_tags (image_id, tag, approved, deprecated, eol, position)
		VALUES ($1,$2,$3,$4,$5,(SELECT COALESCE(max(position),0)+1 FROM image_tags WHERE image_id=$1))
		ON CONFLICT (image_id, tag) DO UPDATE SET approved=$3, deprecated=$4, eol=$5`, id, t.Tag, t.Approved, t.Deprecated, eol); err != nil {
		return err
	}
	a.adminEvent(ctx, act, "image.tag_saved", map[string]any{"image": image, "tag": t.Tag, "approved": t.Approved, "deprecated": t.Deprecated, "eol": t.EOL})
	return nil
}

// AdminDeleteTag removes a tag of a UI-managed image.
func (a *App) AdminDeleteTag(ctx context.Context, act *Actor, image, tag string) error {
	id, mb, err := a.imageManaged(ctx, image)
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	_, err = a.DB.ExecContext(ctx, `DELETE FROM image_tags WHERE image_id=$1 AND tag=$2`, id, tag)
	a.adminEvent(ctx, act, "image.tag_deleted", map[string]any{"image": image, "tag": tag})
	return err
}

// AdminStopSession ends any user's session (reason admin).
func (a *App) AdminStopSession(ctx context.Context, act *Actor, username string, number int) error {
	list, err := a.querySessions(ctx, `u.username=$1 AND s.number=$2`, username, number)
	if err != nil {
		return err
	}
	if len(list) == 0 || list[0].State == api.StateEnded {
		return errf(http.StatusNotFound, "no_session", "no active session %s #%d", username, number)
	}
	a.endSession(ctx, &list[0], api.ReasonAdmin, "", act)
	return nil
}

// Stats is the admin statistics page.
type Stats struct {
	Sessions struct {
		Starting int `json:"starting"`
		Running  int `json:"running"`
		Attached int `json:"attached"`
		Ended    int `json:"ended"`
	} `json:"sessions"`
	Active   []AdminSession   `json:"active"`
	PerImage []map[string]any `json:"per_image"`
	Storage  []map[string]any `json:"storage"`
	Logins   []map[string]any `json:"logins"`
	Users    int              `json:"users"`
}

// AdminSession is one active session in the stats view.
type AdminSession struct {
	User     string     `json:"user"`
	Number   int        `json:"number"`
	Ref      string     `json:"ref"`
	Name     string     `json:"name"`
	State    string     `json:"state"`
	Attached bool       `json:"attached"`
	Channel  string     `json:"channel"`
	Started  *time.Time `json:"started_at,omitempty"`
}

// AdminStats computes the statistics page.
func (a *App) AdminStats(ctx context.Context) (*Stats, error) {
	var st Stats
	_ = a.DB.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE state='starting'), count(*) FILTER (WHERE state='running'),
		count(*) FILTER (WHERE state='running' AND attached), count(*) FILTER (WHERE state='ended') FROM sessions`).
		Scan(&st.Sessions.Starting, &st.Sessions.Running, &st.Sessions.Attached, &st.Sessions.Ended)
	_ = a.DB.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&st.Users)
	list, err := a.querySessions(ctx, `s.state<>'ended'`)
	if err != nil {
		return nil, err
	}
	st.Active = []AdminSession{}
	for _, r := range list {
		st.Active = append(st.Active, AdminSession{User: r.Username, Number: r.Number, Ref: r.Image + ":" + r.Tag, Name: r.Name, State: r.State,
			Attached: r.Attached, Channel: r.AttachChannel, Started: nullTime(r.StartedAt)})
	}
	q := func(query string, cols ...string) []map[string]any {
		out := []map[string]any{}
		rows, err := a.DB.QueryContext(ctx, query)
		if err != nil {
			a.Log.Error("stats query failed", "error", err.Error())
			return out
		}
		defer rows.Close()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if rows.Scan(ptrs...) != nil {
				continue
			}
			m := map[string]any{}
			for i, c := range cols {
				if b, ok := vals[i].([]byte); ok {
					vals[i] = string(b)
				}
				m[c] = vals[i]
			}
			out = append(out, m)
		}
		return out
	}
	st.PerImage = q(`WITH starts AS (SELECT data->>'image' AS image, count(*) AS n FROM audit_events
		WHERE type IN ('session.create','session.recreate','session.restart') AND ts > now() - interval '30 days' GROUP BY 1)
		SELECT st.image, st.n, (SELECT count(*) FROM sessions s WHERE s.image || ':' || s.tag = st.image AND s.state<>'ended')
		FROM starts st ORDER BY 2 DESC, 1`, "image", "starts", "active")
	st.Storage = q(`SELECT u.username, v.name, v.pool, v.used_bytes, v.measured_at FROM volumes v JOIN users u ON u.id=v.user_id ORDER BY v.used_bytes DESC`,
		"user", "volume", "pool", "used_bytes", "measured_at")
	st.Logins = q(`SELECT to_char(date_trunc('day', ts), 'YYYY-MM-DD') AS day, count(*) FILTER (WHERE type='login.success'),
		count(*) FILTER (WHERE type='login.failure'), count(DISTINCT username) FILTER (WHERE type='login.success')
		FROM audit_events WHERE type IN ('login.success','login.failure') AND ts > now() - interval '14 days' GROUP BY 1 ORDER BY 1`,
		"day", "success", "failure", "users")
	return &st, nil
}

// AdminAudit returns recent audit events.
func (a *App) AdminAudit(ctx context.Context, limit int, typePrefix string) ([]map[string]any, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT ts, type, username, channel, ip, request_id, data FROM audit_events
		WHERE type LIKE $2 || '%' ORDER BY id DESC LIMIT $1`, limit, typePrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var ts time.Time
		var typ, user, ch, ip, rid string
		var data []byte
		if rows.Scan(&ts, &typ, &user, &ch, &ip, &rid, &data) != nil {
			continue
		}
		out = append(out, map[string]any{"ts": ts, "type": typ, "user": user, "channel": ch, "ip": ip, "request_id": rid, "data": json.RawMessage(data)})
	}
	return out, rows.Err()
}
