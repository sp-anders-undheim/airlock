package app

import (
	"context"
	"database/sql"
	"errors"

	"airlock/internal/api"
)

// Deactivation by SCIM (B7) and the directory sync (B8): the account is disabled, its web sessions end and its
// running sessions are stopped (home kept). Only the source that disabled an account re-enables it, so an admin's
// disable is never undone by the IdP or the directory (users.disabled_by).

// Disable sources (users.disabled_by).
const (
	DisabledByAdmin     = "admin"
	DisabledBySCIM      = "scim"
	DisabledByDirectory = "directory"
)

// deactivate disables an account and ends its sessions. It returns false when it was already disabled.
func (a *App) deactivate(ctx context.Context, userID int64, username, source, reason string) (bool, error) {
	res, err := a.DB.ExecContext(ctx, `UPDATE users SET disabled=TRUE, disabled_by=$2 WHERE id=$1 AND NOT disabled`, userID, source)
	n, err := rowsAffected(res, err)
	if err != nil {
		return false, err
	}
	if _, err := a.DB.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id=$1`, userID); err != nil {
		return false, err
	}
	list, err := a.querySessions(ctx, `s.user_id=$1 AND s.state<>'ended'`, userID)
	if err != nil {
		return false, err
	}
	for i := range list {
		a.endSession(ctx, &list[i], api.ReasonAdmin, "account deactivated ("+source+")", nil)
	}
	if n == 1 {
		a.Audit.Emit(ctx, auditSys("user.deactivated", username, map[string]any{"username": username, "source": source, "reason": reason,
			"sessions_ended": len(list)}))
	}
	return n == 1, nil
}

// reactivate re-enables an account that source disabled. It returns false when nothing changed (enabled already,
// or disabled by somebody else).
func (a *App) reactivate(ctx context.Context, userID int64, username, source string) (bool, error) {
	res, err := a.DB.ExecContext(ctx, `UPDATE users SET disabled=FALSE, disabled_by=NULL, deprovisioned_at=NULL
		WHERE id=$1 AND disabled AND disabled_by=$2`, userID, source)
	n, err := rowsAffected(res, err)
	if err != nil {
		return false, err
	}
	if n == 1 {
		a.Audit.Emit(ctx, auditSys("user.reactivated", username, map[string]any{"username": username, "source": source}))
	}
	return n == 1, nil
}

// disabledBy returns who disabled an account ("" when enabled or disabled through the config file).
func (a *App) disabledBy(ctx context.Context, userID int64) (string, error) {
	var by sql.NullString
	err := a.DB.QueryRowContext(ctx, `SELECT disabled_by FROM users WHERE id=$1`, userID).Scan(&by)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return by.String, err
}
