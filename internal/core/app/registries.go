package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"

	"airlock/internal/core/config"
	"airlock/internal/core/registry"
	"airlock/internal/core/runtime"
)

// registryRow is one row of the registries table.
type registryRow struct {
	Key, URL, Auth, Username, PasswordFile string
	SecretEnc                              []byte
	SecretKeyID, CAFile, CAPEM             string
	Catalog, AllowCustom                   bool
	ManagedBy, Status, StatusDetail        string
	CheckedAt                              sql.NullTime
	TestLog                                string
	Endpoint                               registry.Endpoint
}

const registryCols = `key, url, auth, username, password_file, secret_enc, secret_key_id, ca_file, ca_pem, catalog, allow_custom,
 managed_by, status, status_detail, checked_at, test_log`

func scanRegistry(sc interface{ Scan(...any) error }) (*registryRow, error) {
	var r registryRow
	if err := sc.Scan(&r.Key, &r.URL, &r.Auth, &r.Username, &r.PasswordFile, &r.SecretEnc, &r.SecretKeyID, &r.CAFile, &r.CAPEM,
		&r.Catalog, &r.AllowCustom, &r.ManagedBy, &r.Status, &r.StatusDetail, &r.CheckedAt, &r.TestLog); err != nil {
		return nil, err
	}
	ep, err := registry.ParseURL(r.URL)
	if err != nil {
		return nil, err
	}
	r.Endpoint = ep
	return &r, nil
}

// fingerprint covers everything a client is built from (the secret by hash only).
func (r *registryRow) fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%s|%s|%x|%s|%s", r.Key, r.URL, r.Auth, r.Username, r.PasswordFile, r.SecretEnc, r.CAFile, r.CAPEM)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// registrySet caches one client per registry key (clients cache bearer tokens), rebuilt when the row changes.
type registrySet struct {
	mu    sync.Mutex
	byKey map[string]*regEntry
}

type regEntry struct {
	row    *registryRow
	fp     string
	client *registry.Client
	err    error // the client could not be built (e.g. an unreadable CA)
}

// loadRegistries refreshes the client cache from the state store.
func (a *App) loadRegistries(ctx context.Context) error {
	rows, err := a.DB.QueryContext(ctx, `SELECT `+registryCols+` FROM registries`)
	if err != nil {
		return err
	}
	var list []*registryRow
	for rows.Next() {
		r, err := scanRegistry(rows)
		if err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	a.regs.mu.Lock()
	defer a.regs.mu.Unlock()
	old := a.regs.byKey
	a.regs.byKey = map[string]*regEntry{}
	for _, r := range list {
		fp := r.fingerprint()
		if e, ok := old[r.Key]; ok && e.fp == fp && e.err == nil {
			// Same connection: keep the client (and its token cache), take the fresh row (status etc.).
			a.regs.byKey[r.Key] = &regEntry{row: r, fp: fp, client: e.client}
			continue
		}
		e := &regEntry{row: r, fp: fp}
		e.client, e.err = a.newRegistryClient(r)
		a.regs.byKey[r.Key] = e
	}
	return nil
}

func (a *App) newRegistryClient(r *registryRow) (*registry.Client, error) {
	ca := []byte(r.CAPEM)
	if r.CAFile != "" {
		b, err := os.ReadFile(r.CAFile)
		if err != nil {
			return nil, fmt.Errorf("custom CA: %w", err)
		}
		ca = b
	}
	return registry.New(registry.Options{Key: r.Key, Endpoint: r.Endpoint, Auth: r.Auth, Creds: a.credsFor(r), CAPEM: ca,
		Transport: a.RegistryTransport})
}

// credsFor returns the credential source of a registry: the password file (read per use) or the encrypted UI secret
// (decrypted per use). Credentials never leave the Core.
func (a *App) credsFor(r *registryRow) registry.CredsFunc {
	key, user, file, enc := r.Key, r.Username, r.PasswordFile, r.SecretEnc
	switch {
	case r.Auth == registry.AuthAnonymous:
		return nil
	case file != "":
		return func() (registry.Creds, error) {
			b, err := os.ReadFile(file)
			if err != nil {
				return registry.Creds{}, fmt.Errorf("password file of registry %s is unreadable", key)
			}
			return registry.Creds{Username: user, Password: strings.TrimSpace(string(b))}, nil
		}
	case enc != nil:
		return func() (registry.Creds, error) {
			if a.Keyring == nil {
				return registry.Creds{}, registry.ErrKeyMissing
			}
			pw, _, err := a.Keyring.Open(enc, key)
			if err != nil {
				return registry.Creds{}, err
			}
			return registry.Creds{Username: user, Password: string(pw)}, nil
		}
	case user != "":
		return func() (registry.Creds, error) { return registry.Creds{Username: user}, nil }
	}
	return nil
}

func (a *App) registryEntry(ctx context.Context, key string) (*regEntry, error) {
	for attempt := 0; attempt < 2; attempt++ {
		a.regs.mu.Lock()
		e := a.regs.byKey[key]
		a.regs.mu.Unlock()
		if e != nil {
			if e.err != nil {
				return nil, errf(http.StatusBadGateway, "registry_config", "registry %s: %s", key, e.err.Error())
			}
			return e, nil
		}
		if attempt == 0 {
			if err := a.loadRegistries(ctx); err != nil {
				return nil, err
			}
		}
	}
	return nil, errf(http.StatusNotFound, "unknown_registry", "no registry %q", key)
}

// registryClient returns the client of a registry key.
func (a *App) registryClient(ctx context.Context, key string) (*registry.Client, error) {
	e, err := a.registryEntry(ctx, key)
	if err != nil {
		return nil, err
	}
	return e.client, nil
}

// imageRef renders the full reference (without tag) of registry key + path, or "" when the key is unknown.
func (a *App) imageRef(ctx context.Context, key, path string) string {
	e, err := a.registryEntry(ctx, key)
	if err != nil {
		return ""
	}
	return e.row.Endpoint.Reference(path)
}

// pullAuth resolves the pull credential of a registry key for the runtime (per pull, so two feeds on one host use
// different logins).
func (a *App) pullAuth(ctx context.Context, key string) (runtime.PullAuth, error) {
	e, err := a.registryEntry(ctx, key)
	if err != nil {
		return runtime.PullAuth{}, err
	}
	fn := a.credsFor(e.row)
	if fn == nil {
		return runtime.PullAuth{}, nil
	}
	cr, err := fn()
	if err != nil {
		return runtime.PullAuth{}, errf(http.StatusBadGateway, "registry_credentials", "registry %s: %s", key, err.Error())
	}
	return runtime.PullAuth{ServerAddress: e.row.Endpoint.Host, Username: cr.Username, Password: cr.Password}, nil
}

// registryForRef finds the registry a custom image reference (without tag) belongs to: the longest matching
// reference prefix among registries that allow custom paths.
func (a *App) registryForRef(ctx context.Context, ref string) (key, path string, ok bool) {
	if err := a.loadRegistries(ctx); err != nil {
		return "", "", false
	}
	a.regs.mu.Lock()
	defer a.regs.mu.Unlock()
	return pickRegistry(a.regs.byKey, ref)
}

func pickRegistry(regs map[string]*regEntry, ref string) (key, path string, ok bool) {
	best := -1
	for k, e := range regs {
		if !e.row.AllowCustom {
			continue
		}
		pre := e.row.Endpoint.RefPrefix()
		if p, found := e.row.Endpoint.PathOf(ref); found && (len(pre) > best || (len(pre) == best && k < key)) {
			key, path, ok, best = k, p, true, len(pre)
		}
	}
	return key, path, ok
}

// --- config sync

// syncRegistries upserts the config file's registries (managed_by config) inside the ApplyConfig transaction.
// Registries removed from the file stay and become UI-managed (Q7a default), keeping their password file.
func syncRegistries(ctx context.Context, tx *sql.Tx, f *config.File, ev func(string, map[string]any)) error {
	keep := map[string]bool{}
	for _, r := range f.Registry.Registries {
		keep[r.Key] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO registries (key, url, auth, username, password_file, ca_file, catalog, allow_custom, managed_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'config')
			ON CONFLICT (key) DO UPDATE SET url=$2, auth=$3, username=$4, password_file=$5, ca_file=$6, catalog=$7, allow_custom=$8,
			  managed_by='config', secret_enc=NULL, secret_key_id='', ca_pem='',
			  updated_at=CASE WHEN (registries.url, registries.auth, registries.username, registries.password_file, registries.ca_file,
			    registries.catalog, registries.allow_custom, registries.managed_by) IS DISTINCT FROM ($2,$3,$4,$5,$6,$7,$8,'config')
			    THEN now() ELSE registries.updated_at END`,
			r.Key, r.URL, r.Auth, r.Username, r.PasswordFile, r.CAFile, r.CatalogOn(), r.AllowCustomOn()); err != nil {
			return err
		}
		// Rule defaults set in the file are locked (decision D7); removed from the file they become UI-managed.
		if r.Defaults != nil {
			b, _ := json.Marshal(r.Defaults)
			if _, err := tx.ExecContext(ctx, `INSERT INTO registry_rule_defaults (registry, rules, managed_by, updated_by) VALUES ($1,$2,'config','config')
				ON CONFLICT (registry) DO UPDATE SET rules=$2, managed_by='config', updated_by='config',
				  updated_at=CASE WHEN registry_rule_defaults.rules IS DISTINCT FROM $2::jsonb THEN now() ELSE registry_rule_defaults.updated_at END`,
				r.Key, b); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE registry_rule_defaults SET managed_by='ui' WHERE registry=$1 AND managed_by='config'`, r.Key); err != nil {
			return err
		}
	}
	return releaseObjects(ctx, tx, "registries", "key", keep, ev)
}

// RekeyCredentials runs at start-up (Q42): UI credentials sealed with an older key are re-encrypted with the
// current key; credentials whose key is gone are flagged key_missing (re-enter in the UI). Both are audited.
func (a *App) RekeyCredentials(ctx context.Context) {
	rows, err := a.DB.QueryContext(ctx, `SELECT key, secret_enc, status FROM registries WHERE secret_enc IS NOT NULL`)
	if err != nil {
		a.Log.Error("registry credentials: list", "error", err.Error())
		return
	}
	type item struct {
		key, status string
		enc         []byte
	}
	var items []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.key, &it.enc, &it.status) == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	var rekeyed, missing []string
	for _, it := range items {
		if a.Keyring == nil {
			if it.status != "key_missing" {
				missing = append(missing, it.key)
			}
			continue
		}
		pt, current, err := a.Keyring.Open(it.enc, it.key)
		switch {
		case err != nil:
			if it.status != "key_missing" {
				missing = append(missing, it.key)
			}
		case !current:
			ct, err := a.Keyring.Seal(pt, it.key)
			if err == nil {
				_, err = a.DB.ExecContext(ctx, `UPDATE registries SET secret_enc=$2, secret_key_id=$3 WHERE key=$1`, it.key, ct, a.Keyring.KeyID())
			}
			if err == nil {
				rekeyed = append(rekeyed, it.key)
			}
		case it.status == "key_missing":
			_, _ = a.DB.ExecContext(ctx, `UPDATE registries SET status='', status_detail='' WHERE key=$1`, it.key)
		}
	}
	for _, k := range missing {
		_, _ = a.DB.ExecContext(ctx, `UPDATE registries SET status='key_missing', status_detail=$2, checked_at=now() WHERE key=$1`,
			k, "credentials unreadable: the encryption key is not configured; re-enter the credential")
	}
	if len(rekeyed) > 0 {
		a.Audit.Emit(ctx, auditSys("registry.credentials_rekeyed", "system", map[string]any{"registries": rekeyed}))
	}
	if len(missing) > 0 {
		a.Log.Error("registry credentials unreadable: the key that encrypted them is not configured", "registries", missing)
		a.Audit.Emit(ctx, auditSys("registry.credentials_unreadable", "system", map[string]any{"registries": missing}))
	}
}

// setRegistryStatus records the outcome of a registry call for the admin view (ok or an error kind).
func (a *App) setRegistryStatus(ctx context.Context, key string, err error) {
	status, detail := "ok", ""
	if err != nil {
		status, detail = registryErrKind(err), truncate(err.Error(), 300)
	}
	_, _ = a.DB.ExecContext(ctx, `UPDATE registries SET status=$2, status_detail=$3, checked_at=now() WHERE key=$1`, key, status, detail)
}

func registryErrKind(err error) string {
	if errors.Is(err, registry.ErrKeyMissing) {
		return "key_missing"
	}
	if k := registry.ErrorKind(err); k != "" {
		return k
	}
	return registry.KindBadResponse
}

// registryAppError maps a registry error to an API error (502, code registry_<kind>).
func registryAppError(key string, err error) error {
	var ae *Error
	if errors.As(err, &ae) {
		return ae
	}
	kind := registryErrKind(err)
	st := http.StatusBadGateway
	if kind == registry.KindNotFound {
		st = http.StatusNotFound
	}
	return &Error{Status: st, Code: "registry_" + kind, Msg: fmt.Sprintf("registry %s: %s", key, err.Error()),
		Details: map[string]any{"registry": key, "kind": kind}}
}

// --- admin API

// RegistryCredential describes a credential without revealing it.
type RegistryCredential struct {
	Set    bool   `json:"set"`
	Source string `json:"source,omitempty"` // file | ui
	File   string `json:"file,omitempty"`   // password_file path (config registries)
}

// AdminRegistry is a registry as shown in the admin UI. It never contains a secret.
type AdminRegistry struct {
	Key          string             `json:"key"`
	URL          string             `json:"url"`
	Host         string             `json:"host"`
	FeedPath     string             `json:"feed_path"`
	RefPrefix    string             `json:"ref_prefix"`
	Auth         string             `json:"auth"`
	Username     string             `json:"username"`
	Credential   RegistryCredential `json:"credential"`
	CA           string             `json:"ca"` // system | custom
	CAFile       string             `json:"ca_file,omitempty"`
	CAPEM        string             `json:"ca_pem,omitempty"` // public certificate data (UI registries)
	Catalog      bool               `json:"catalog"`
	AllowCustom  bool               `json:"allow_custom"`
	ManagedBy    string             `json:"managed_by"`
	Images       int                `json:"images"`
	Status       string             `json:"status"`
	StatusDetail string             `json:"status_detail,omitempty"`
	CheckedAt    *time.Time         `json:"checked_at,omitempty"`
	TestLog      string             `json:"test_log,omitempty"`
}

// AdminRegistries is the registries view.
type AdminRegistries struct {
	UIManaged  bool            `json:"ui_managed"`
	Registries []AdminRegistry `json:"registries"`
}

func (r *registryRow) toAdmin(images int) AdminRegistry {
	v := AdminRegistry{Key: r.Key, URL: r.URL, Host: r.Endpoint.Host, FeedPath: r.Endpoint.Prefix, RefPrefix: r.Endpoint.RefPrefix(),
		Auth: r.Auth, Username: r.Username, CA: "system", CAFile: r.CAFile, CAPEM: r.CAPEM, Catalog: r.Catalog,
		AllowCustom: r.AllowCustom, ManagedBy: r.ManagedBy, Images: images, Status: r.Status, StatusDetail: r.StatusDetail,
		CheckedAt: nullTime(r.CheckedAt), TestLog: r.TestLog}
	if r.CAFile != "" || r.CAPEM != "" {
		v.CA = "custom"
	}
	switch {
	case r.PasswordFile != "":
		v.Credential = RegistryCredential{Set: true, Source: "file", File: r.PasswordFile}
	case r.SecretEnc != nil:
		v.Credential = RegistryCredential{Set: true, Source: "ui"}
	}
	return v
}

// AdminListRegistries lists all registries (grouped by host in the UI).
func (a *App) AdminListRegistries(ctx context.Context) (*AdminRegistries, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT `+registryCols+`, (SELECT count(*) FROM images i WHERE i.registry=r.key) FROM registries r`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &AdminRegistries{UIManaged: a.RegistryUI, Registries: []AdminRegistry{}}
	for rows.Next() {
		var n int
		var r registryRow
		if err := rows.Scan(&r.Key, &r.URL, &r.Auth, &r.Username, &r.PasswordFile, &r.SecretEnc, &r.SecretKeyID, &r.CAFile, &r.CAPEM,
			&r.Catalog, &r.AllowCustom, &r.ManagedBy, &r.Status, &r.StatusDetail, &r.CheckedAt, &r.TestLog, &n); err != nil {
			return nil, err
		}
		r.Endpoint, _ = registry.ParseURL(r.URL)
		out.Registries = append(out.Registries, r.toAdmin(n))
	}
	sort.Slice(out.Registries, func(i, j int) bool {
		x, y := out.Registries[i], out.Registries[j]
		if x.Host != y.Host {
			return x.Host < y.Host
		}
		return x.Key < y.Key
	})
	return out, rows.Err()
}

func (a *App) getRegistry(ctx context.Context, key string) (*registryRow, int, error) {
	r, err := scanRegistry(a.DB.QueryRowContext(ctx, `SELECT `+registryCols+` FROM registries WHERE key=$1`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, errf(http.StatusNotFound, "unknown_registry", "no registry %q", key)
	}
	if err != nil {
		return nil, 0, err
	}
	var n int
	_ = a.DB.QueryRowContext(ctx, `SELECT count(*) FROM images WHERE registry=$1`, key).Scan(&n)
	return r, n, nil
}

// AdminGetRegistry returns one registry.
func (a *App) AdminGetRegistry(ctx context.Context, key string) (*AdminRegistry, error) {
	r, n, err := a.getRegistry(ctx, key)
	if err != nil {
		return nil, err
	}
	v := r.toAdmin(n)
	return &v, nil
}

// RegistryInput is an add/edit request. Password is write-only: empty keeps the stored credential.
type RegistryInput struct {
	Key             string  `json:"key"`
	URL             string  `json:"url"`
	Auth            string  `json:"auth"`
	Username        string  `json:"username"`
	Password        string  `json:"password"`
	ClearCredential bool    `json:"clear_credential"`
	CAPEM           *string `json:"ca_pem"`
	Catalog         *bool   `json:"catalog"`
	AllowCustom     *bool   `json:"allow_custom"`
}

var errRegistryUIOff = errf(http.StatusConflict, "ui_managed_off", "registries are managed in the config file (registry.ui_managed is off)")

// AdminSaveRegistry adds (create) or edits a UI-managed registry. Needs registry.ui_managed.
func (a *App) AdminSaveRegistry(ctx context.Context, act *Actor, in RegistryInput, create bool) (*AdminRegistry, error) {
	if !a.RegistryUI {
		return nil, errRegistryUIOff
	}
	if a.Keyring == nil {
		return nil, errf(http.StatusConflict, "no_key", "no credentials key is configured")
	}
	var old *registryRow
	if !create {
		r, _, err := a.getRegistry(ctx, in.Key)
		if err != nil {
			return nil, err
		}
		if r.ManagedBy == "config" {
			return nil, errManaged
		}
		old = r
	}
	if old != nil {
		// Omitted flags keep their stored values on edit.
		if in.Catalog == nil {
			in.Catalog = &old.Catalog
		}
		if in.AllowCustom == nil {
			in.AllowCustom = &old.AllowCustom
		}
	}
	cr := config.Registry{Key: in.Key, URL: in.URL, Auth: in.Auth, Username: strings.TrimSpace(in.Username), Catalog: in.Catalog, AllowCustom: in.AllowCustom}
	if err := config.ValidateRegistry(&cr, false); err != nil {
		return nil, errf(http.StatusBadRequest, "bad_registry", "%s", err.Error())
	}
	if len(in.Password) > 4096 {
		return nil, errf(http.StatusBadRequest, "bad_registry", "password or token too long")
	}
	// Credential: keep, replace or clear (write-only). A registry released from the config file keeps its
	// password file until a new credential is entered.
	enc, keyID, pwFile := []byte(nil), "", ""
	if old != nil && !in.ClearCredential && in.Password == "" && cr.Auth != registry.AuthAnonymous {
		enc, keyID, pwFile = old.SecretEnc, old.SecretKeyID, old.PasswordFile
	}
	if in.Password != "" && cr.Auth != registry.AuthAnonymous {
		ct, err := a.Keyring.Seal([]byte(in.Password), cr.Key)
		if err != nil {
			return nil, err
		}
		enc, keyID, pwFile = ct, a.Keyring.KeyID(), ""
	}
	if cr.Auth == registry.AuthBasic && enc == nil && pwFile == "" {
		return nil, errf(http.StatusBadRequest, "bad_registry", "basic auth needs a password or token")
	}
	if cr.Auth == registry.AuthAnonymous {
		cr.Username = ""
	}
	ca := ""
	if old != nil {
		ca = old.CAPEM
	}
	if in.CAPEM != nil {
		ca = strings.TrimSpace(*in.CAPEM)
	}
	row := &registryRow{Key: cr.Key, URL: cr.URL, Auth: cr.Auth, Username: cr.Username, PasswordFile: pwFile, SecretEnc: enc, SecretKeyID: keyID,
		CAPEM: ca, Catalog: cr.CatalogOn(), AllowCustom: cr.AllowCustomOn(), ManagedBy: "ui", Endpoint: cr.Endpoint}
	if len(ca) > 64<<10 {
		return nil, errf(http.StatusBadRequest, "bad_registry", "custom CA too large")
	}
	if _, err := a.newRegistryClient(row); err != nil {
		return nil, errf(http.StatusBadRequest, "bad_registry", "%s", err.Error())
	}
	// The reference prefix must be unique, or an image reference would be ambiguous.
	if err := a.loadRegistries(ctx); err != nil {
		return nil, err
	}
	a.regs.mu.Lock()
	for k, e := range a.regs.byKey {
		if k != cr.Key && e.row.Endpoint.RefPrefix() == cr.Endpoint.RefPrefix() {
			a.regs.mu.Unlock()
			return nil, errf(http.StatusConflict, "duplicate_url", "registry %s already uses %s", k, cr.URL)
		}
	}
	a.regs.mu.Unlock()
	var encArg any
	if enc != nil {
		encArg = enc
	}
	if create {
		res, err := a.DB.ExecContext(ctx, `INSERT INTO registries (key, url, auth, username, secret_enc, secret_key_id, ca_pem, catalog, allow_custom, managed_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'ui') ON CONFLICT (key) DO NOTHING`,
			row.Key, row.URL, row.Auth, row.Username, encArg, keyID, ca, row.Catalog, row.AllowCustom)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, errf(http.StatusConflict, "exists", "registry %q already exists", row.Key)
		}
	} else if _, err := a.DB.ExecContext(ctx, `UPDATE registries SET url=$2, auth=$3, username=$4, secret_enc=$5, secret_key_id=$6, ca_pem=$7,
		catalog=$8, allow_custom=$9, password_file=$10, status='', status_detail='', updated_at=now() WHERE key=$1 AND managed_by='ui'`,
		row.Key, row.URL, row.Auth, row.Username, encArg, keyID, ca, row.Catalog, row.AllowCustom, pwFile); err != nil {
		return nil, err
	}
	data := map[string]any{"registry": row.Key, "url": row.URL, "auth": row.Auth, "username": row.Username,
		"credential_set": enc != nil || pwFile != "", "custom_ca": ca != "", "catalog": row.Catalog, "allow_custom": row.AllowCustom}
	typ := "registry.created"
	if !create {
		typ = "registry.updated"
		data["changed"] = registryChanges(old, row, in.Password != "" || (in.ClearCredential && old.SecretEnc != nil))
	}
	a.adminEvent(ctx, act, typ, data)
	_ = a.loadRegistries(ctx)
	return a.AdminGetRegistry(ctx, row.Key)
}

func registryChanges(old, cur *registryRow, credChanged bool) []string {
	var ch []string
	add := func(name string, changed bool) {
		if changed {
			ch = append(ch, name)
		}
	}
	add("url", old.URL != cur.URL)
	add("auth", old.Auth != cur.Auth)
	add("username", old.Username != cur.Username)
	add("credential", credChanged || (old.SecretEnc != nil) != (cur.SecretEnc != nil) || old.PasswordFile != cur.PasswordFile)
	add("ca", old.CAPEM != cur.CAPEM)
	add("catalog", old.Catalog != cur.Catalog)
	add("allow_custom", old.AllowCustom != cur.AllowCustom)
	if ch == nil {
		ch = []string{}
	}
	return ch
}

// AdminDeleteRegistry removes a UI-managed registry that no image uses.
func (a *App) AdminDeleteRegistry(ctx context.Context, act *Actor, key string) error {
	if !a.RegistryUI {
		return errRegistryUIOff
	}
	r, n, err := a.getRegistry(ctx, key)
	if err != nil {
		return err
	}
	if r.ManagedBy == "config" {
		return errManaged
	}
	if n > 0 {
		return &Error{Status: http.StatusConflict, Code: "in_use", Msg: fmt.Sprintf("%d image(s) use registry %s; move or remove them first", n, key),
			Details: map[string]any{"images": n}}
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM registries WHERE key=$1`, key); err != nil {
		var pe *pq.Error
		if errors.As(err, &pe) && pe.Code == "23503" {
			return errf(http.StatusConflict, "in_use", "images use registry %s", key)
		}
		return err
	}
	a.adminEvent(ctx, act, "registry.deleted", map[string]any{"registry": key})
	_ = a.loadRegistries(ctx)
	return nil
}

// AdminTestRegistry checks reachability, TLS, credentials and the catalogue API, and stores the result and a log
// (also for config registries).
func (a *App) AdminTestRegistry(ctx context.Context, act *Actor, key string) (*AdminRegistry, error) {
	r, _, err := a.getRegistry(ctx, key)
	if err != nil {
		return nil, err
	}
	var log []string
	logf := func(format string, args ...any) {
		log = append(log, time.Now().UTC().Format("15:04:05")+" "+fmt.Sprintf(format, args...))
	}
	client, cerr := a.newRegistryClient(r)
	status, detail := "ok", ""
	if cerr != nil {
		logf("configuration error: %s", cerr.Error())
		status, detail = "bad_config", cerr.Error()
	} else {
		logf("GET %s://%s/v2/ (auth: %s)", r.Endpoint.Scheme, r.Endpoint.APIHost(), r.Auth)
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := client.Ping(cctx)
		cancel()
		if err != nil {
			status, detail = registryErrKind(err), err.Error()
			logf("failed: %s", err.Error())
		} else {
			logf("API reachable, credentials accepted")
			if r.Catalog {
				cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				paths, err := client.Catalog(cctx, 1000)
				cancel()
				switch {
				case err == nil:
					logf("catalogue API: %d image path(s) under %s", len(paths), r.Endpoint.RefPrefix())
				case registry.ErrorKind(err) == registry.KindUnsupported:
					logf("catalogue API not available: path suggestions off")
				default:
					logf("catalogue API: %s (path suggestions unavailable)", err.Error())
				}
			} else {
				logf("catalogue API disabled for this registry")
			}
		}
	}
	text := strings.Join(log, "\n")
	_, _ = a.DB.ExecContext(ctx, `UPDATE registries SET status=$2, status_detail=$3, checked_at=now(), test_log=$4 WHERE key=$1`,
		key, status, truncate(detail, 300), text)
	a.adminEvent(ctx, act, "registry.tested", map[string]any{"registry": key, "status": status})
	return a.AdminGetRegistry(ctx, key)
}

// CatalogSuggestions is the answer to a path suggestion request.
type CatalogSuggestions struct {
	Supported bool     `json:"supported"`
	Paths     []string `json:"paths"`
	Message   string   `json:"message,omitempty"`
}

// AdminRegistryCatalog suggests image paths from the registry's _catalog API (filtered by q).
func (a *App) AdminRegistryCatalog(ctx context.Context, key, q string) (*CatalogSuggestions, error) {
	r, _, err := a.getRegistry(ctx, key)
	if err != nil {
		return nil, err
	}
	out := &CatalogSuggestions{Paths: []string{}}
	if !r.Catalog {
		out.Message = "This registry has no catalogue API; type the path."
		return out, nil
	}
	client, err := a.registryClient(ctx, key)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	paths, err := client.Catalog(cctx, 5000)
	if registry.ErrorKind(err) == registry.KindUnsupported {
		out.Message = "This registry has no catalogue API; type the path."
		return out, nil
	}
	if err != nil {
		a.setRegistryStatus(ctx, key, err)
		return nil, registryAppError(key, err)
	}
	out.Supported = true
	q = strings.ToLower(strings.TrimSpace(q))
	for _, p := range paths {
		if q == "" || strings.Contains(p, q) {
			out.Paths = append(out.Paths, p)
			if len(out.Paths) >= 50 {
				break
			}
		}
	}
	return out, nil
}
