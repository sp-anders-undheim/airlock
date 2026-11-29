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
	"airlock/internal/core/catalogue"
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
		LoginChannel: act.Channel, Fresh: act.Fresh}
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
	var view []byte
	err := a.DB.QueryRowContext(ctx, `SELECT theme, accent, prefix, palette_key, font_size, motd_seen, catalogue_view FROM prefs WHERE user_id=$1`, act.UserID).
		Scan(&p.Theme, &p.Accent, &p.Prefix, &p.PaletteKey, &p.FontSize, &p.MOTDSeen, &view)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	p.CatalogueView = storedCatalogueView(view)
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
	if in.CatalogueView != nil {
		v, err := validCatalogueView(*in.CatalogueView)
		if err != nil {
			return cur, err
		}
		cur.CatalogueView = &v
	}
	view, _ := json.Marshal(cur.CatalogueView)
	_, err = a.DB.ExecContext(ctx, `INSERT INTO prefs (user_id, theme, accent, prefix, palette_key, font_size, motd_seen, catalogue_view) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (user_id) DO UPDATE SET theme=$2, accent=$3, prefix=$4, palette_key=$5, font_size=$6, motd_seen=$7, catalogue_view=$8`,
		act.UserID, cur.Theme, cur.Accent, cur.Prefix, cur.PaletteKey, cur.FontSize, cur.MOTDSeen, view)
	if err == nil && len(changed) > 0 {
		a.Audit.Emit(ctx, act.audit("prefs.changed", changed))
	}
	return cur, err
}

// validCatalogueView checks a catalogue view sent by a client; hidden columns are de-duplicated and sorted.
func validCatalogueView(v api.CatalogueView) (api.CatalogueView, error) {
	if v.Sort != "asc" && v.Sort != "desc" {
		return v, errf(http.StatusBadRequest, "bad_catalogue_view", "sort must be asc or desc")
	}
	if v.GroupBy != "group" && v.GroupBy != "registry" && v.GroupBy != "none" {
		return v, errf(http.StatusBadRequest, "bad_catalogue_view", "group_by must be group, registry or none")
	}
	seen := map[string]bool{}
	hidden := []string{}
	for _, c := range v.Hidden {
		if !contains(api.CatalogueColumns, c) {
			return v, errf(http.StatusBadRequest, "bad_catalogue_view", "unknown column %q", c)
		}
		if !seen[c] {
			seen[c] = true
			hidden = append(hidden, c)
		}
	}
	sort.Strings(hidden)
	v.Hidden = hidden
	return v, nil
}

// storedCatalogueView reads the stored view; an empty or broken value gives the default.
func storedCatalogueView(b []byte) *api.CatalogueView {
	def := api.DefaultCatalogueView()
	var v api.CatalogueView
	if len(b) == 0 || json.Unmarshal(b, &v) != nil {
		return &def
	}
	if v, err := validCatalogueView(v); err == nil {
		return &v
	}
	return &def
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Catalogue returns the approved images visible to the caller, favourites first. Only approved tags are listed
// (discovered and ignored tags never reach users), newest first by push time; on equal times moving tags come first,
// so the first three are the "3 newest approved tags" of the Start session modal (UX §4).
func (a *App) Catalogue(ctx context.Context, act *Actor) ([]api.CatalogueImage, error) {
	prefs, err := a.Prefs(ctx, act)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT i.name, i.registry, i.path, i.description, i.tools, i.roles, i.group_name, i.version, i.source_url,
		i.docs_url, i.rules, t.tag, t.version, t.deprecated, t.eol, t.published_at, t.source
		FROM images i JOIN image_tags t ON t.image_id=i.id WHERE i.approved AND t.state='approved'
		ORDER BY i.name, t.published_at DESC NULLS LAST, t.position, t.tag`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.CatalogueImage
	idx := map[string]int{}
	rules := map[string]*catalogue.Rules{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for rows.Next() {
		var im api.CatalogueImage
		var roles []string
		var t api.CatalogueTag
		var eol, pub sql.NullTime
		var path, source string
		var rb []byte
		if err := rows.Scan(&im.Name, &im.Registry, &path, &im.Description, pq.Array(&im.Tools), pq.Array(&roles), &im.Group, &im.Version,
			&im.SourceURL, &im.DocsURL, &rb, &t.Tag, &t.Version, &t.Deprecated, &eol, &pub, &source); err != nil {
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
			im.Repository = a.imageRef(ctx, im.Registry, path)
			rules[im.Name], _ = catalogue.ParseRules(rb)
			out = append(out, im)
			i = len(out) - 1
			idx[im.Name] = i
		}
		t.Moving = source == catalogue.SourceTracked || rules[im.Name].IsTracked(t.Tag)
		out[i].Tags = append(out[i].Tags, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		tags := out[i].Tags
		sort.SliceStable(tags, func(x, y int) bool {
			px, py := tags[x].PublishedAt, tags[y].PublishedAt
			switch {
			case px != nil && py != nil && !px.Equal(*py):
				return px.After(*py)
			case (px == nil) != (py == nil):
				return px != nil
			}
			return tags[x].Moving && !tags[y].Moving
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Favourite && !out[j].Favourite })
	return out, nil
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
