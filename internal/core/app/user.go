package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/crypto/ssh"

	"airlock/internal/api"
	"airlock/internal/core/audit"
	"airlock/internal/core/auth"
	"airlock/internal/prefix"
	"airlock/internal/sshkeys"
)

// Overview returns everything a UI needs for its main screen.
func (a *App) Overview(ctx context.Context, act *Actor) (*api.Overview, error) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	o := &api.Overview{User: *act.ID, ServerName: a.ServerName, SSHHint: a.SSHHint, Version: Version, ServerTime: time.Now().UTC(),
		LoginChannel: act.Channel}
	if o.ServerName == "" {
		o.ServerName = "airlock"
	}
	if o.SSHHint == "" {
		o.SSHHint = "ssh " + act.ID.Username + "@airlock"
	} else {
		o.SSHHint = strings.ReplaceAll(o.SSHHint, "{user}", act.ID.Username)
	}
	if o.Prefs, err = a.Prefs(ctx, act); err != nil {
		return nil, err
	}
	if o.Sessions, err = a.ListSessions(ctx, act); err != nil {
		return nil, err
	}
	o.Limits = a.limits(snap, act.ID.Username, act.ID.Roles)
	for _, s := range o.Sessions {
		if s.State != api.StateEnded {
			o.Limits.Active++
		}
	}
	o.Policy = policyOf(snap)
	o.MOTD = snap.String("motd")
	o.MOTDHash = motdHash(o.MOTD)
	o.Home = api.Home{Volume: "airlock-home-" + act.ID.Username, Pool: a.Pool, QuotaBytes: o.Limits.HomeBytes}
	var measured sql.NullTime
	err = a.DB.QueryRowContext(ctx, `SELECT name, pool, used_bytes, measured_at FROM volumes WHERE user_id=$1`, act.UserID).
		Scan(&o.Home.Volume, &o.Home.Pool, &o.Home.UsedBytes, &measured)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	o.Home.MeasuredAt = nullTime(measured)
	if o.Home.QuotaBytes > 0 {
		o.Home.Percent = float64(o.Home.UsedBytes) * 100 / float64(o.Home.QuotaBytes)
		o.Home.Warn = o.Home.Percent >= 90
		o.Home.Full = o.Home.UsedBytes >= o.Home.QuotaBytes
	}
	var best time.Time
	for _, s := range o.Sessions {
		if s.LastUsedAt != nil && s.State != api.StateEnded && s.LastUsedAt.After(best) {
			best, o.LastUsed = *s.LastUsedAt, s.Number
		}
	}
	if o.LastUsed == 0 {
		for _, s := range o.Sessions {
			if s.State != api.StateEnded {
				o.LastUsed = s.Number
			}
		}
	}
	return o, nil
}

// Prefs returns the user's preferences (Q22 PoC default: per user, shared by SSH and web).
func (a *App) Prefs(ctx context.Context, act *Actor) (api.Prefs, error) {
	p := api.Prefs{Theme: "default", Accent: "rich", Prefix: prefix.Default, PaletteKey: "ctrl+shift+space", FontSize: 14}
	err := a.DB.QueryRowContext(ctx, `SELECT theme, accent, prefix, palette_key, font_size, motd_seen FROM prefs WHERE user_id=$1`, act.UserID).
		Scan(&p.Theme, &p.Accent, &p.Prefix, &p.PaletteKey, &p.FontSize, &p.MOTDSeen)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT image_name FROM favourites WHERE user_id=$1 ORDER BY image_name`, act.UserID)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	p.Favourites = []string{}
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			p.Favourites = append(p.Favourites, n)
		}
	}
	return p, nil
}

// Themes offered in SSH and web (same names, UX §2.7).
var Themes = []string{"default", "solarized", "nord", "gruvbox", "dracula", "monochrome"}

// UpdatePrefs changes the given fields (zero values are ignored).
func (a *App) UpdatePrefs(ctx context.Context, act *Actor, in api.Prefs) (api.Prefs, error) {
	cur, err := a.Prefs(ctx, act)
	if err != nil {
		return cur, err
	}
	changed := map[string]any{}
	if in.Theme != "" && in.Theme != cur.Theme {
		if !contains(Themes, in.Theme) {
			return cur, errf(http.StatusBadRequest, "bad_theme", "unknown theme %q", in.Theme)
		}
		cur.Theme, changed["theme"] = in.Theme, in.Theme
	}
	if in.Accent != "" && in.Accent != cur.Accent {
		if in.Accent != "rich" && in.Accent != "muted" {
			return cur, errf(http.StatusBadRequest, "bad_accent", "accent must be rich or muted")
		}
		cur.Accent, changed["accent"] = in.Accent, in.Accent
	}
	if in.Prefix != "" && in.Prefix != cur.Prefix {
		if !prefix.Valid(in.Prefix) {
			return cur, errf(http.StatusBadRequest, "bad_prefix", "this detach prefix is not allowed")
		}
		cur.Prefix, changed["prefix"] = in.Prefix, in.Prefix
	}
	if in.PaletteKey != "" && in.PaletteKey != cur.PaletteKey {
		if in.PaletteKey != "ctrl+shift+space" && in.PaletteKey != "ctrl+shift+l" {
			return cur, errf(http.StatusBadRequest, "bad_palette_key", "palette shortcut must be ctrl+shift+space or ctrl+shift+l")
		}
		cur.PaletteKey, changed["palette_key"] = in.PaletteKey, in.PaletteKey
	}
	if in.FontSize != 0 && in.FontSize != cur.FontSize {
		if in.FontSize < 9 || in.FontSize > 28 {
			return cur, errf(http.StatusBadRequest, "bad_font_size", "font size must be 9–28")
		}
		cur.FontSize, changed["font_size"] = in.FontSize, in.FontSize
	}
	if in.MOTDSeen != "" {
		cur.MOTDSeen = in.MOTDSeen
	}
	_, err = a.DB.ExecContext(ctx, `INSERT INTO prefs (user_id, theme, accent, prefix, palette_key, font_size, motd_seen) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (user_id) DO UPDATE SET theme=$2, accent=$3, prefix=$4, palette_key=$5, font_size=$6, motd_seen=$7`,
		act.UserID, cur.Theme, cur.Accent, cur.Prefix, cur.PaletteKey, cur.FontSize, cur.MOTDSeen)
	if err == nil && len(changed) > 0 {
		a.Audit.Emit(ctx, act.audit("prefs.changed", changed))
	}
	return cur, err
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Catalogue returns the approved images visible to the caller, favourites first.
func (a *App) Catalogue(ctx context.Context, act *Actor) ([]api.CatalogueImage, error) {
	prefs, err := a.Prefs(ctx, act)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT i.name, i.repository, i.description, i.tools, i.roles, t.tag, t.version, t.deprecated, t.eol, t.published_at
		FROM images i JOIN image_tags t ON t.image_id=i.id WHERE i.approved AND t.approved ORDER BY i.name, t.position, t.tag`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.CatalogueImage
	idx := map[string]int{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for rows.Next() {
		var im api.CatalogueImage
		var roles []string
		var t api.CatalogueTag
		var eol, pub sql.NullTime
		if err := rows.Scan(&im.Name, &im.Repository, &im.Description, pq.Array(&im.Tools), pq.Array(&roles), &t.Tag, &t.Version,
			&t.Deprecated, &eol, &pub); err != nil {
			return nil, err
		}
		if len(roles) > 0 && !intersects(roles, act.ID.Roles) {
			continue
		}
		if eol.Valid {
			t.EOL = eol.Time.Format("2006-01-02")
			t.EndOfLife = eol.Time.Before(today)
		}
		t.PublishedAt = nullTime(pub)
		i, ok := idx[im.Name]
		if !ok {
			im.Favourite = contains(prefs.Favourites, im.Name)
			out = append(out, im)
			i = len(out) - 1
			idx[im.Name] = i
		}
		out[i].Tags = append(out[i].Tags, t)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Favourite && !out[j].Favourite })
	return out, rows.Err()
}

// SetFavourite marks or unmarks an image as favourite.
func (a *App) SetFavourite(ctx context.Context, act *Actor, image string, on bool) error {
	if on {
		var n int
		if err := a.DB.QueryRowContext(ctx, `SELECT count(*) FROM images WHERE name=$1`, image).Scan(&n); err != nil || n == 0 {
			return errf(http.StatusNotFound, "unknown_image", "no image %q", image)
		}
		_, err := a.DB.ExecContext(ctx, `INSERT INTO favourites (user_id, image_name) VALUES ($1,$2) ON CONFLICT DO NOTHING`, act.UserID, image)
		return err
	}
	_, err := a.DB.ExecContext(ctx, `DELETE FROM favourites WHERE user_id=$1 AND image_name=$2`, act.UserID, image)
	return err
}

// ---- SSH keys (UX §2.8, Arch §3.1)

// ListKeys returns the user's stored keys (bootstrap keys from the config file are not listed).
func (a *App) ListKeys(ctx context.Context, act *Actor) (*api.KeysResponse, error) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT id, title, type, bits, fingerprint, created_at, last_used_at, last_used_ip FROM ssh_keys
		WHERE user_id=$1 ORDER BY created_at, id`, act.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &api.KeysResponse{Keys: []api.SSHKey{}, Max: snap.Int("keys.max_per_user"), HasPassword: act.ID.HasPassword}
	for rows.Next() {
		var k api.SSHKey
		var used sql.NullTime
		if err := rows.Scan(&k.ID, &k.Title, &k.Type, &k.Bits, &k.Fingerprint, &k.CreatedAt, &used, &k.LastUsedIP); err != nil {
			return nil, err
		}
		k.LastUsedAt = nullTime(used)
		k.Label = keyLabel(k.Type)
		out.Keys = append(out.Keys, k)
	}
	return out, rows.Err()
}

func keyLabel(t string) string {
	switch t {
	case "ssh-ed25519":
		return "ED25519"
	case "sk-ssh-ed25519@openssh.com":
		return "ED25519-SK"
	case "sk-ecdsa-sha2-nistp256@openssh.com":
		return "ECDSA-SK"
	case "ssh-rsa":
		return "RSA"
	}
	if strings.HasPrefix(t, "ecdsa-") {
		return "ECDSA"
	}
	return strings.ToUpper(t)
}

// AddKey validates and stores a login key. Web adds need a fresh login (step-up marker).
func (a *App) AddKey(ctx context.Context, act *Actor, req api.AddKeyRequest) (*api.SSHKey, error) {
	if act.Channel == "web" && !act.Fresh {
		return nil, errf(http.StatusForbidden, "reauth_required", "Please log in again to add a key.")
	}
	k, err := sshkeys.Parse(req.Key)
	if err != nil {
		return nil, errf(http.StatusBadRequest, "bad_key", "%s", err.Error())
	}
	title := req.Title
	if strings.TrimSpace(title) == "" {
		title = sshkeys.DefaultTitle(k.Comment)
	}
	if title, err = sshkeys.CleanTitle(title); err != nil {
		return nil, errf(http.StatusBadRequest, "bad_title", "%s", err.Error())
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	max := snap.Int("keys.max_per_user")
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id=$1 FOR UPDATE`, act.UserID); err != nil {
		return nil, err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM ssh_keys WHERE user_id=$1`, act.UserID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= max {
		return nil, errf(http.StatusConflict, "key_limit", "Key limit reached (%d/%d).", n, max)
	}
	var dup int
	_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM ssh_keys WHERE user_id=$1 AND fingerprint=$2`, act.UserID, k.Fingerprint).Scan(&dup)
	if dup > 0 {
		return nil, errf(http.StatusConflict, "duplicate_key", "You already added this key (%s).", k.Fingerprint)
	}
	out := api.SSHKey{Title: title, Type: k.Type, Label: k.Label, Bits: k.Bits, Fingerprint: k.Fingerprint}
	if err := tx.QueryRowContext(ctx, `INSERT INTO ssh_keys (user_id, title, type, bits, public_key, fingerprint) VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id, created_at`, act.UserID, title, k.Type, k.Bits, k.Canonical, k.Fingerprint).Scan(&out.ID, &out.CreatedAt); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.Audit.Emit(ctx, act.audit("sshkey.added", map[string]any{"type": k.Type, "bits": k.Bits, "fingerprint": k.Fingerprint, "title": title}))
	return &out, nil
}

// DeleteKey deletes one of the user's keys.
func (a *App) DeleteKey(ctx context.Context, act *Actor, id int64) error {
	var t, fp, title string
	err := a.DB.QueryRowContext(ctx, `DELETE FROM ssh_keys WHERE id=$1 AND user_id=$2 RETURNING type, fingerprint, title`, id, act.UserID).Scan(&t, &fp, &title)
	if errors.Is(err, sql.ErrNoRows) {
		return errf(http.StatusNotFound, "no_key", "no such key")
	}
	if err != nil {
		return err
	}
	a.Audit.Emit(ctx, act.audit("sshkey.deleted", map[string]any{"type": t, "fingerprint": fp, "title": title}))
	return nil
}

// ---- Logins

func (a *App) loginEvent(ctx context.Context, typ, user, channel, ip string, data map[string]any) {
	a.Audit.Emit(ctx, audit.Event{Type: typ, User: user, Channel: channel, IP: ip, Data: data})
}

// AuthPassword verifies a password (SSH gateway). Success is only audited when the gateway reports the completed login.
func (a *App) AuthPassword(ctx context.Context, user, pw, channel, ip string) (*api.Identity, error) {
	id, err := a.Auth.AuthenticatePassword(ctx, user, pw)
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) || errors.Is(err, auth.ErrDisabled) {
			a.loginEvent(ctx, "login.failure", user, channel, ip, map[string]any{"method": "password", "provider": a.Auth.Name(), "error": err.Error()})
			return nil, errf(http.StatusUnauthorized, "invalid_credentials", "invalid credentials")
		}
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
	id, _, err := a.Auth.AuthenticatePublicKey(ctx, user, pk)
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) || errors.Is(err, auth.ErrDisabled) {
			return nil, errf(http.StatusUnauthorized, "invalid_credentials", "invalid credentials")
		}
		return nil, err
	}
	id.Method = "publickey"
	return id, nil
}

// LoginResult records the outcome of an SSH handshake (last used key, audit).
func (a *App) LoginResult(ctx context.Context, ev api.LoginEvent, channel, ip, client string) {
	data := map[string]any{"method": ev.Method, "provider": a.Auth.Name(), "client": client}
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

const webSessionTTL = 12 * time.Hour
const freshWindow = 5 * time.Minute

// WebLogin checks a password and creates a web session.
func (a *App) WebLogin(ctx context.Context, user, pw, ip, client string) (*api.WebLoginResponse, error) {
	id, err := a.Auth.AuthenticatePassword(ctx, user, pw)
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) || errors.Is(err, auth.ErrDisabled) {
			a.loginEvent(ctx, "login.failure", user, "web", ip, map[string]any{"method": "password", "provider": a.Auth.Name(), "client": client, "error": err.Error()})
			return nil, errf(http.StatusUnauthorized, "invalid_credentials", "Wrong username or password.")
		}
		return nil, err
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	_, err = a.DB.ExecContext(ctx, `INSERT INTO web_sessions (token_hash, user_id, expires_at, fresh_until, ip, client)
		SELECT $1, id, now() + make_interval(secs => $3), now() + make_interval(secs => $4), $5, $6 FROM users WHERE username=$2`,
		HashToken(tok), user, webSessionTTL.Seconds(), freshWindow.Seconds(), ip, client)
	if err != nil {
		return nil, err
	}
	_, _ = a.DB.ExecContext(ctx, `UPDATE users SET last_login_at=now() WHERE username=$1`, user)
	a.loginEvent(ctx, "login.success", user, "web", ip, map[string]any{"method": "password", "provider": a.Auth.Name(), "client": client})
	id.Method = "password"
	return &api.WebLoginResponse{Token: tok, Identity: *id}, nil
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

// WebReauth refreshes the step-up marker after the user typed the password again.
func (a *App) WebReauth(ctx context.Context, act *Actor, pw string) error {
	if _, err := a.Auth.AuthenticatePassword(ctx, act.ID.Username, pw); err != nil {
		a.loginEvent(ctx, "login.reauth_failure", act.ID.Username, "web", act.IP, nil)
		// 403, not 401: the web session is still valid, only this password was wrong.
		return errf(http.StatusForbidden, "invalid_credentials", "Wrong password.")
	}
	_, err := a.DB.ExecContext(ctx, `UPDATE web_sessions SET fresh_until=now() + make_interval(secs => $2) WHERE token_hash=$1`, act.WebToken, freshWindow.Seconds())
	a.loginEvent(ctx, "login.reauth", act.ID.Username, "web", act.IP, nil)
	return err
}

// WebLogout ends one web session, or all of the user's web sessions.
func (a *App) WebLogout(ctx context.Context, act *Actor, all bool) error {
	var err error
	if all {
		_, err = a.DB.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id=$1`, act.UserID)
	} else {
		_, err = a.DB.ExecContext(ctx, `DELETE FROM web_sessions WHERE token_hash=$1`, act.WebToken)
	}
	a.loginEvent(ctx, "logout", act.ID.Username, "web", act.IP, map[string]any{"everywhere": all})
	return err
}
