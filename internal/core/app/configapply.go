package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"

	"github.com/lib/pq"

	"airlock/internal/core/audit"
	"airlock/internal/core/auth"
	"airlock/internal/core/catalogue"
	"airlock/internal/core/config"
	"airlock/internal/core/settings"
	"airlock/internal/sshkeys"
)

// AllPermissions are the built-in permissions (Arch §3).
var AllPermissions = []string{"session:use", "image:custom", "admin:users", "admin:images", "admin:quotas", "admin:stats", "admin:settings"}

var builtinRoles = []config.Role{
	{Name: "user", Description: "Can use sessions", Permissions: []string{"session:use"}},
	{Name: "admin", Description: "Airlock administrator", Permissions: AllPermissions},
	{Name: "image-custom", Description: "May start custom image paths", Permissions: []string{"image:custom"}},
}

// SetConfig stores the config (bootstrap sections) without applying objects.
func (a *App) SetConfig(f *config.File) {
	a.cfgMu.Lock()
	a.cfg = f
	a.cfgMu.Unlock()
}

// ApplyConfig reflects the config file into the state store (settings, roles, users, images) following Arch §9.1.
// Objects that disappear from the file are kept and become UI-managed (Q7a PoC default).
func (a *App) ApplyConfig(ctx context.Context, f *config.File) error {
	a.SetConfig(f)
	var events []audit.Event
	ev := func(typ string, data map[string]any) {
		events = append(events, audit.Event{Type: typ, User: "config", Channel: "config", Data: data})
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// --- settings
	old := map[string]json.RawMessage{}
	ui := map[string]json.RawMessage{}
	rows, err := tx.QueryContext(ctx, `SELECT key, config_value, ui_value FROM settings`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k string
		var c, u []byte
		if err := rows.Scan(&k, &c, &u); err != nil {
			rows.Close()
			return err
		}
		if c != nil {
			old[k] = c
		}
		if u != nil {
			ui[k] = u
		}
	}
	rows.Close()
	changes := settings.DiffConfig(old, f.Settings)
	for _, c := range changes {
		var val any
		if c.New != nil {
			val = []byte(c.New)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, config_value, updated_at, updated_by) VALUES ($1, $2, now(), 'config')
			ON CONFLICT (key) DO UPDATE SET config_value=EXCLUDED.config_value, updated_at=now(), updated_by='config'`, c.Key, val); err != nil {
			return err
		}
		data := map[string]any{"key": c.Key, "change": c.Kind, "source": "config", "old": raw(c.Old), "new": raw(c.New)}
		if u, ok := ui[c.Key]; ok {
			if c.Kind == "removed" {
				data["restored_ui_value"] = raw(u)
			} else {
				data["shadowed_ui_value"] = raw(u)
			}
		}
		ev("setting.changed", data)
	}

	// --- roles
	var roleCount int
	_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM roles`).Scan(&roleCount)
	if roleCount == 0 {
		for _, r := range builtinRoles {
			if _, err := tx.ExecContext(ctx, `INSERT INTO roles (name, description, permissions, managed_by) VALUES ($1,$2,$3,'ui') ON CONFLICT DO NOTHING`,
				r.Name, r.Description, pq.Array(r.Permissions)); err != nil {
				return err
			}
		}
	}
	inCfg := map[string]bool{}
	for _, r := range f.Roles {
		inCfg[r.Name] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO roles (name, description, permissions, managed_by) VALUES ($1,$2,$3,'config')
			ON CONFLICT (name) DO UPDATE SET description=$2, permissions=$3, managed_by='config'`, r.Name, r.Description, pq.Array(nonNil(r.Permissions))); err != nil {
			return err
		}
	}
	if err := releaseObjects(ctx, tx, "roles", "name", inCfg, ev); err != nil {
		return err
	}

	// --- users
	inCfg = map[string]bool{}
	for _, u := range f.Users {
		inCfg[u.Username] = true
		var id int64
		var hash string
		err := tx.QueryRowContext(ctx, `SELECT id, password_hash FROM users WHERE username=$1`, u.Username).Scan(&id, &hash)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		newHash := ""
		switch {
		case u.PasswordHash != "":
			newHash = u.PasswordHash
		case u.PasswordFile != "":
			newHash = hash
			b, rerr := os.ReadFile(u.PasswordFile)
			if rerr != nil {
				a.Log.Error("config user password file unreadable", "user", u.Username, "error", rerr.Error())
			} else if pw := strings.TrimSpace(string(b)); pw != "" && !auth.VerifyPassword(hash, pw) {
				newHash = auth.HashPassword(pw)
			}
		}
		roles := u.Roles
		if roles == nil {
			roles = []string{"user"}
		}
		if err == sql.ErrNoRows {
			if err := tx.QueryRowContext(ctx, `INSERT INTO users (username, display_name, password_hash, roles, disabled, managed_by)
				VALUES ($1,$2,$3,$4,$5,'config') RETURNING id`, u.Username, u.DisplayName, newHash, pq.Array(roles), u.Disabled).Scan(&id); err != nil {
				return err
			}
			ev("user.created", map[string]any{"username": u.Username, "roles": roles, "source": "config"})
		} else if _, err := tx.ExecContext(ctx, `UPDATE users SET display_name=$2, password_hash=$3, roles=$4, disabled=$5, managed_by='config' WHERE id=$1`,
			id, u.DisplayName, newHash, pq.Array(roles), u.Disabled); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM bootstrap_keys WHERE user_id=$1`, id); err != nil {
			return err
		}
		for _, line := range u.SSHKeys {
			k, perr := sshkeys.Parse(line)
			if perr != nil {
				a.Log.Error("config user key rejected", "user", u.Username, "error", perr.Error())
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO bootstrap_keys (user_id, fingerprint, public_key) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
				id, k.Fingerprint, k.Canonical); err != nil {
				return err
			}
		}
	}
	if err := releaseObjects(ctx, tx, "users", "username", inCfg, ev); err != nil {
		return err
	}

	// --- registries (before images, which reference them by key)
	if err := syncRegistries(ctx, tx, f, ev); err != nil {
		return err
	}

	// --- images (decision D1: config tags are pinned; discovered and rule-approved tags stay in the DB)
	inCfg = map[string]bool{}
	for _, im := range f.Images {
		inCfg[im.Name] = true
		var rules any
		if im.ParsedRules != nil {
			b, _ := json.Marshal(im.ParsedRules)
			rules = b
		}
		// Values set in the file are the effective values (locked overrides); empty ones fall back to detection.
		var ov catalogue.Overrides
		if im.Description != "" {
			ov.Description = &im.Description
		}
		if len(im.Tools) > 0 {
			ov.Tools = &im.Tools
		}
		if im.Group != "" {
			ov.Group = &im.Group
		}
		ovb, _ := json.Marshal(ov)
		var id int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO images (name, registry, path, roles, approved, managed_by, overrides, rules, created_by)
			VALUES ($1,$2,$3,$4,TRUE,'config',$5,$6,'config')
			ON CONFLICT (name) DO UPDATE SET registry=$2, path=$3, roles=$4, approved=TRUE, managed_by='config', overrides=$5, rules=$6
			RETURNING id`, im.Name, im.Registry, im.Path, pq.Array(nonNil(im.Roles)), ovb, rules).Scan(&id); err != nil {
			return err
		}
		if err := applyEffective(ctx, tx, id); err != nil {
			return err
		}
		var tags []string
		for i, t := range im.Tags {
			tags = append(tags, t.Tag)
			var eol any
			if t.EOL != "" {
				eol = t.EOL
			}
			depSrc := ""
			if t.Deprecated {
				depSrc = catalogue.SourceConfig
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO image_tags (image_id, tag, position, state, source, deprecated, eol, deprecated_source, deprecated_at)
				VALUES ($1,$2,$3,'approved','config',$4,$5,$6,CASE WHEN $4 THEN now() END)
				ON CONFLICT (image_id, tag) DO UPDATE SET position=$3, state='approved', source='config', source_detail='',
				  state_at=CASE WHEN image_tags.state='approved' AND image_tags.source='config' THEN image_tags.state_at ELSE now() END,
				  deprecated=$4, eol=$5, deprecated_source=$6,
				  deprecated_at=CASE WHEN $4 AND NOT image_tags.deprecated THEN now() WHEN $4 THEN image_tags.deprecated_at END`,
				id, t.Tag, i, t.Deprecated, eol, depSrc); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM image_tags WHERE image_id=$1 AND source='config' AND NOT (tag = ANY($2))`, id, pq.Array(tags)); err != nil {
			return err
		}
	}
	if err := releaseObjects(ctx, tx, "images", "name", inCfg, ev); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := a.loadRegistries(ctx); err != nil {
		a.Log.Error("load registries", "error", err.Error())
	}
	for _, e := range events {
		a.Audit.Emit(ctx, e)
	}
	a.Audit.Emit(ctx, audit.Event{Type: "config.applied", User: "config", Channel: "config",
		Data: map[string]any{"settings_changed": len(changes), "users": len(f.Users), "images": len(f.Images), "roles": len(f.Roles),
			"registries": len(f.Registry.Registries)}})
	return nil
}

// releaseObjects turns config-managed objects that are no longer in the file into UI-managed ones (Q7a default).
func releaseObjects(ctx context.Context, tx *sql.Tx, table, col string, keep map[string]bool, ev func(string, map[string]any)) error {
	rows, err := tx.QueryContext(ctx, `SELECT `+col+` FROM `+table+` WHERE managed_by='config'`)
	if err != nil {
		return err
	}
	var gone []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		if !keep[n] {
			gone = append(gone, n)
		}
	}
	rows.Close()
	for _, n := range gone {
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET managed_by='ui' WHERE `+col+`=$1`, n); err != nil {
			return err
		}
		ev("config.object_released", map[string]any{"kind": table, "name": n, "now": "ui-managed"})
	}
	return nil
}

func raw(v json.RawMessage) any {
	if v == nil {
		return nil
	}
	return v
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// StartupRecovery runs once when the Core starts: relays died with the previous process, so every session is
// detached; sessions caught in "starting" are ended with an error.
func (a *App) StartupRecovery(ctx context.Context) {
	if _, err := a.DB.ExecContext(ctx, `UPDATE sessions SET attached=FALSE, attach_id='', detached_at=now() WHERE attached`); err != nil {
		a.Log.Error("startup: detach all", "error", err.Error())
	}
	list, err := a.querySessions(ctx, `s.state='starting'`)
	if err != nil {
		a.Log.Error("startup: list starting", "error", err.Error())
		return
	}
	for i := range list {
		a.endSession(ctx, &list[i], "error", "the Core restarted while the session was starting", nil)
	}
}
