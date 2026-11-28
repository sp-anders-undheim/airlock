package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"airlock/internal/core/auth"
	"airlock/internal/core/settings"
)

// Directory sync (B8, work item 05): the reconciler looks up every LDAP account in the directory every
// auth.ldap_sync.interval. A deleted or AD-disabled entry disables the Airlock account (which ends its web and
// running sessions and so its SSH key logins); an entry that is active again re-enables accounts the sync disabled.
// A failing directory never changes anything, and a run that would disable too many accounts is refused (guard).

// syncLock is the advisory lock that keeps two Cores from syncing at the same time.
const syncLock = 0x41495253 // "AIRS"

type syncAccount struct {
	ID          int64
	Username    string
	Disabled    bool
	DisabledBy  string
	DisplayName string
	Email       string
}

// Sync action kinds.
const (
	syncDisable  = "disable"
	syncReenable = "reenable"
	syncRefresh  = "refresh"
)

type syncAction struct {
	Account syncAccount
	Kind    string
	Reason  string
	Entry   auth.DirEntry
}

// planSync compares the accounts with the directory entries found for them (pure).
func planSync(accs []syncAccount, found map[string]auth.DirEntry) []syncAction {
	var out []syncAction
	for _, acc := range accs {
		e, ok := found[acc.Username]
		switch {
		case !ok && !acc.Disabled:
			out = append(out, syncAction{Account: acc, Kind: syncDisable, Reason: "directory_missing"})
		case ok && e.Disabled && !acc.Disabled:
			out = append(out, syncAction{Account: acc, Kind: syncDisable, Reason: "directory_disabled", Entry: e})
		case ok && !e.Disabled && acc.Disabled && acc.DisabledBy == DisabledByDirectory:
			out = append(out, syncAction{Account: acc, Kind: syncReenable, Entry: e})
		case ok && (e.DisplayName != "" && e.DisplayName != acc.DisplayName || e.Email != acc.Email):
			out = append(out, syncAction{Account: acc, Kind: syncRefresh, Entry: e})
		}
	}
	return out
}

// syncGuardLimit is the most accounts one run may disable: max(5, 10 % of the LDAP accounts).
func syncGuardLimit(accounts int) int {
	return max(5, accounts/10)
}

// SyncRun is one directory sync run (admin view).
type SyncRun struct {
	StartedAt time.Time `json:"started_at"`
	Millis    int       `json:"ms"`
	Result    string    `json:"result"` // ok | error | guard
	Checked   int       `json:"checked"`
	Disabled  int       `json:"disabled"`
	Reenabled int       `json:"reenabled"`
	Detail    string    `json:"detail,omitempty"`
}

// maybeSyncDirectory runs the sync when the interval has passed since the last run (reconciler).
func (a *App) maybeSyncDirectory(ctx context.Context) {
	l, ok := a.Auth.External.(*auth.LDAP)
	if !ok {
		return
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return
	}
	every := snap.Duration(settings.KeyLDAPSyncInterval)
	if every <= 0 {
		return
	}
	var last time.Time
	_ = a.DB.QueryRowContext(ctx, `SELECT COALESCE(max(started_at), 'epoch') FROM ldap_sync_runs`).Scan(&last)
	if time.Since(last) < every {
		return
	}
	_, _ = a.syncDirectory(ctx, l)
}

// DirectorySyncNow runs the sync at once (admin "Run now").
func (a *App) DirectorySyncNow(ctx context.Context, act *Actor) (*SyncRun, error) {
	l, ok := a.Auth.External.(*auth.LDAP)
	if !ok {
		return nil, errf(http.StatusConflict, "no_ldap", "The directory sync needs an LDAP provider.")
	}
	a.adminEvent(ctx, act, "auth.ldap_sync.requested", nil)
	return a.syncDirectory(context.WithoutCancel(ctx), l)
}

func (a *App) syncDirectory(ctx context.Context, l *auth.LDAP) (*SyncRun, error) {
	conn, err := a.DB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var got bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, syncLock).Scan(&got); err != nil || !got {
		return nil, errf(http.StatusConflict, "sync_running", "A directory sync is already running.")
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, syncLock)

	run := &SyncRun{StartedAt: time.Now().UTC(), Result: "ok"}
	accs, err := a.ldapAccounts(ctx)
	if err == nil && len(accs) > 0 {
		err = a.applySync(ctx, l, accs, run)
	}
	if err != nil {
		run.Result, run.Detail = "error", err.Error()
		if auth.IsAuthFailure(err) {
			run.Detail = "directory unavailable (" + auth.Reason(err) + ")"
		}
	}
	run.Checked = len(accs)
	run.Millis = int(time.Since(run.StartedAt).Milliseconds())
	_, _ = a.DB.ExecContext(ctx, `INSERT INTO ldap_sync_runs (started_at, millis, result, checked, disabled, reenabled, detail)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, run.StartedAt, run.Millis, run.Result, run.Checked, run.Disabled, run.Reenabled, run.Detail)
	_, _ = a.DB.ExecContext(ctx, `DELETE FROM ldap_sync_runs WHERE id NOT IN (SELECT id FROM ldap_sync_runs ORDER BY id DESC LIMIT 50)`)
	if run.Result != "ok" || run.Disabled > 0 || run.Reenabled > 0 {
		a.Audit.Emit(ctx, auditSys("auth.ldap_sync.run", "", map[string]any{"result": run.Result, "checked": run.Checked,
			"disabled": run.Disabled, "reenabled": run.Reenabled, "detail": run.Detail, "ms": run.Millis}))
	}
	if run.Result == "error" {
		a.Log.Warn("directory sync failed", "detail", run.Detail)
	}
	return run, nil
}

func (a *App) ldapAccounts(ctx context.Context) ([]syncAccount, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT id, username, disabled, COALESCE(disabled_by,''), display_name, email
		FROM users WHERE provider=$1 AND deprovisioned_at IS NULL ORDER BY username`, auth.ProviderLDAP)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []syncAccount
	for rows.Next() {
		var s syncAccount
		if err := rows.Scan(&s.ID, &s.Username, &s.Disabled, &s.DisabledBy, &s.DisplayName, &s.Email); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a *App) applySync(ctx context.Context, l *auth.LDAP, accs []syncAccount, run *SyncRun) error {
	s, err := l.Session(ctx)
	if err != nil {
		return err
	}
	names := make([]string, len(accs))
	for i, acc := range accs {
		names[i] = acc.Username
	}
	found, err := s.Lookup(names)
	s.Close()
	if err != nil {
		return err
	}
	plan := planSync(accs, found)
	disables := 0
	for _, p := range plan {
		if p.Kind == syncDisable {
			disables++
		}
	}
	if limit := syncGuardLimit(len(accs)); disables > limit {
		run.Result = "guard"
		run.Detail = fmt.Sprintf("refused: would disable %d of %d accounts (limit %d); check base_dn and user_filter", disables, len(accs), limit)
		a.Audit.Emit(ctx, auditSys("auth.ldap_sync.guard", "", map[string]any{"would_disable": disables, "accounts": len(accs), "limit": limit}))
		return nil
	}
	var errs []error
	for _, p := range plan {
		switch p.Kind {
		case syncDisable:
			if ok, err := a.deactivate(ctx, p.Account.ID, p.Account.Username, DisabledByDirectory, p.Reason); err != nil {
				errs = append(errs, err)
			} else if ok {
				run.Disabled++
			}
		case syncReenable:
			if ok, err := a.reactivate(ctx, p.Account.ID, p.Account.Username, DisabledByDirectory); err != nil {
				errs = append(errs, err)
			} else if ok {
				run.Reenabled++
			}
		}
		if p.Kind != syncDisable && p.Entry.Username != "" {
			_, _ = a.DB.ExecContext(ctx, `UPDATE users SET display_name=CASE WHEN $2<>'' THEN $2 ELSE display_name END, email=$3 WHERE id=$1`,
				p.Account.ID, p.Entry.DisplayName, p.Entry.Email)
		}
	}
	return errors.Join(errs...)
}

// syncRuns returns the latest directory sync runs (admin view).
func (a *App) syncRuns(ctx context.Context, n int) ([]SyncRun, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT started_at, millis, result, checked, disabled, reenabled, detail
		FROM ldap_sync_runs ORDER BY id DESC LIMIT $1`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SyncRun{}
	for rows.Next() {
		var r SyncRun
		if err := rows.Scan(&r.StartedAt, &r.Millis, &r.Result, &r.Checked, &r.Disabled, &r.Reenabled, &r.Detail); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
