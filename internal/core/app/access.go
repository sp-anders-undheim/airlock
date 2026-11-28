package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"

	"airlock/internal/api"
	"airlock/internal/core/auth"
)

// Access request rules (Q37).
const (
	requestTTL        = 30 * 24 * time.Hour // pending requests expire after 30 days
	rejectCooldown    = 7 * 24 * time.Hour  // a new request is possible 7 days after a rejection
	maxReasonLen      = 500
	requestSessionTTL = 30 * time.Minute
)

// RequestActor is the holder of a limited request-access session.
type RequestActor struct {
	Token string // hashed
	auth.ExternalIdentity
	IP, Client string
}

type requestRow struct {
	id         int64
	status     string
	reason     string
	note       string
	created    time.Time
	expires    time.Time
	decided    *time.Time
	hasAccount bool
}

// deriveState computes what the person sees from their latest request (nil = never requested).
func deriveState(r *requestRow, now time.Time) api.AccessState {
	var s api.AccessState
	if r == nil {
		s.State = api.AccessNone
		return s
	}
	created := r.created
	s.RequestedAt = &created
	s.DecidedAt = r.decided
	switch r.status {
	case "pending":
		if now.Before(r.expires) {
			s.State = api.AccessPending
		} else {
			s.State, s.PreviousReason = api.AccessExpired, r.reason
		}
	case "expired":
		s.State, s.PreviousReason = api.AccessExpired, r.reason
	case "rejected":
		retry := created
		if r.decided != nil {
			retry = *r.decided
		}
		retry = retry.Add(rejectCooldown)
		if now.Before(retry) {
			s.State, s.RetryFrom, s.Note = api.AccessRejected, &retry, r.note
		} else {
			s = api.AccessState{State: api.AccessNone}
		}
	case "approved":
		if r.hasAccount {
			s.State = api.AccessApproved
		} else {
			// The account was deleted after the approval: the person may ask again.
			s = api.AccessState{State: api.AccessNone}
		}
	default:
		s = api.AccessState{State: api.AccessNone}
	}
	return s
}

// canSubmit reports whether a new request may be created in state st.
func canSubmit(st api.AccessState) *Error {
	switch st.State {
	case api.AccessNone, api.AccessExpired:
		return nil
	case api.AccessPending:
		return errf(http.StatusConflict, "already_pending", "Your request is already waiting for an admin.")
	case api.AccessRejected:
		return &Error{Status: http.StatusConflict, Code: "too_soon", Msg: "You can request again from " + st.RetryFrom.Format("2 Jan") + ".",
			Details: map[string]any{"retry_from": st.RetryFrom}}
	}
	return errf(http.StatusConflict, "has_access", "You already have access. Sign in again.")
}

func cleanReason(s string) (string, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxReasonLen {
		return "", errf(http.StatusBadRequest, "bad_reason", "The reason can have at most %d characters.", maxReasonLen)
	}
	return s, nil
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// startRequestSession creates a limited request-access session after a successful external authentication.
func (a *App) startRequestSession(ctx context.Context, id *auth.ExternalIdentity, ip, client string) (string, error) {
	tok := randomToken()
	_, err := a.DB.ExecContext(ctx, `INSERT INTO request_sessions (token_hash, provider, username, display_name, email, expires_at, ip, client)
		VALUES ($1,$2,$3,$4,$5, now() + make_interval(secs => $6), $7, $8)`,
		HashToken(tok), id.Provider, id.Username, id.DisplayName, id.Email, requestSessionTTL.Seconds(), ip, client)
	return tok, err
}

// ResolveRequestToken maps a request-access token to its holder.
func (a *App) ResolveRequestToken(ctx context.Context, tok string) (*RequestActor, error) {
	ra := &RequestActor{Token: HashToken(tok)}
	err := a.DB.QueryRowContext(ctx, `SELECT provider, username, display_name, email FROM request_sessions WHERE token_hash=$1 AND expires_at > now()`,
		ra.Token).Scan(&ra.Provider, &ra.Username, &ra.DisplayName, &ra.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(http.StatusUnauthorized, "not_logged_in", "not logged in")
	}
	return ra, err
}

// EndRequestSession signs the holder out.
func (a *App) EndRequestSession(ctx context.Context, ra *RequestActor) error {
	_, err := a.DB.ExecContext(ctx, `DELETE FROM request_sessions WHERE token_hash=$1`, ra.Token)
	return err
}

func (a *App) latestRequest(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, provider, username string) (*requestRow, error) {
	var r requestRow
	var decided sql.NullTime
	err := q.QueryRowContext(ctx, `SELECT id, status, reason, decision_note, created_at, expires_at, decided_at,
		EXISTS (SELECT 1 FROM users u WHERE u.username=r.username AND u.provider=r.provider)
		FROM access_requests r WHERE provider=$1 AND username=$2 ORDER BY created_at DESC, id DESC LIMIT 1`, provider, username).
		Scan(&r.id, &r.status, &r.reason, &r.note, &r.created, &r.expires, &decided, &r.hasAccount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.decided = nullTime(decided)
	return &r, nil
}

func (a *App) accessState(ctx context.Context, id auth.ExternalIdentity) (*api.AccessState, error) {
	a.ExpireAccessRequests(ctx)
	r, err := a.latestRequest(ctx, a.DB, id.Provider, id.Username)
	if err != nil {
		return nil, err
	}
	st := deriveState(r, time.Now())
	if st.State != api.AccessPending && st.State != api.AccessApproved && !a.accessRequestsOn(ctx) {
		st = api.AccessState{State: api.AccessClosed}
	}
	st.Provider, st.ProviderName, st.Username, st.DisplayName, st.Email = id.Provider, a.Auth.ProviderName(id.Provider), id.Username, id.DisplayName, id.Email
	return &st, nil
}

// AccessState returns the request-access page state for the holder of a request session.
func (a *App) AccessState(ctx context.Context, ra *RequestActor) (*api.AccessState, error) {
	return a.accessState(ctx, ra.ExternalIdentity)
}

// SubmitAccessRequest creates a pending request (one open request per provider and username, Q37).
func (a *App) SubmitAccessRequest(ctx context.Context, ra *RequestActor, in api.AccessRequestInput) (*api.AccessState, error) {
	reason, err := cleanReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if !a.accessRequestsOn(ctx) {
		return nil, errf(http.StatusForbidden, "requests_off", "Access requests are switched off. Ask an administrator.")
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Serialise submissions of the same person.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, ra.Provider+"/"+ra.Username); err != nil {
		return nil, err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE username=$1)`, ra.Username).Scan(&exists); err != nil {
		return nil, err
	}
	if exists {
		return nil, errf(http.StatusConflict, "has_access", "You already have access. Sign in again.")
	}
	r, err := a.latestRequest(ctx, tx, ra.Provider, ra.Username)
	if err != nil {
		return nil, err
	}
	if e := canSubmit(deriveState(r, time.Now())); e != nil {
		return nil, e
	}
	if r != nil && r.status == "pending" {
		// Expired but not swept yet.
		if _, err := tx.ExecContext(ctx, `UPDATE access_requests SET status='expired', decided_at=now() WHERE id=$1`, r.id); err != nil {
			return nil, err
		}
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO access_requests (provider, username, display_name, email, reason, expires_at)
		VALUES ($1,$2,$3,$4,$5, now() + make_interval(secs => $6)) RETURNING id`,
		ra.Provider, ra.Username, ra.DisplayName, ra.Email, reason, requestTTL.Seconds()).Scan(&id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	a.loginEvent(ctx, "access.requested", ra.Username, "web", ra.IP, map[string]any{"id": id, "provider": ra.Provider, "reason": reason})
	return a.AccessState(ctx, ra)
}

// ExpireAccessRequests ends pending requests older than 30 days and old request sessions.
func (a *App) ExpireAccessRequests(ctx context.Context) {
	rows, err := a.DB.QueryContext(ctx, `UPDATE access_requests SET status='expired', decided_at=now()
		WHERE status='pending' AND expires_at <= now() RETURNING id, provider, username`)
	if err != nil {
		a.Log.Error("expire access requests", "error", err.Error())
		return
	}
	var evs []map[string]any
	for rows.Next() {
		var id int64
		var p, u string
		if rows.Scan(&id, &p, &u) == nil {
			evs = append(evs, map[string]any{"id": id, "provider": p, "username": u})
		}
	}
	rows.Close()
	for _, d := range evs {
		a.Audit.Emit(ctx, auditSys("access.expired", d["username"].(string), d))
	}
	_, _ = a.DB.ExecContext(ctx, `DELETE FROM request_sessions WHERE expires_at <= now()`)
}

// ---- admin side

const requestCols = `id, provider, username, display_name, email, reason, status, created_at, expires_at, decided_at, decided_by, decision_note, roles`

func (a *App) scanRequest(sc interface{ Scan(...any) error }) (api.AccessRequest, error) {
	var r api.AccessRequest
	var decided sql.NullTime
	err := sc.Scan(&r.ID, &r.Provider, &r.Username, &r.DisplayName, &r.Email, &r.Reason, &r.Status, &r.CreatedAt, &r.ExpiresAt, &decided,
		&r.DecidedBy, &r.Note, pq.Array(&r.Roles))
	r.DecidedAt = nullTime(decided)
	r.ProviderName = a.Auth.ProviderName(r.Provider)
	if r.Roles == nil {
		r.Roles = []string{}
	}
	return r, err
}

// AdminAccessCounts returns the number of requests per status (the nav badge uses "pending").
func (a *App) AdminAccessCounts(ctx context.Context) (map[string]int, error) {
	a.ExpireAccessRequests(ctx)
	out := map[string]int{"pending": 0, "rejected": 0, "expired": 0, "approved": 0}
	rows, err := a.DB.QueryContext(ctx, `SELECT status, count(*) FROM access_requests GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}

// AdminAccessRequests lists requests of one status (newest first; pending: oldest first, they expire first).
func (a *App) AdminAccessRequests(ctx context.Context, status string) (*api.AccessRequestList, error) {
	if status == "" {
		status = "pending"
	}
	if status != "pending" && status != "rejected" && status != "expired" && status != "approved" {
		return nil, errf(http.StatusBadRequest, "bad_status", "unknown status %q", status)
	}
	counts, err := a.AdminAccessCounts(ctx)
	if err != nil {
		return nil, err
	}
	order := "decided_at DESC NULLS LAST, id DESC"
	if status == "pending" {
		order = "created_at, id"
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT `+requestCols+` FROM access_requests WHERE status=$1 ORDER BY `+order+` LIMIT 500`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &api.AccessRequestList{Counts: counts, Requests: []api.AccessRequest{}}
	for rows.Next() {
		r, err := a.scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out.Requests = append(out.Requests, r)
	}
	return out, rows.Err()
}

func (a *App) pendingRequestTx(ctx context.Context, tx *sql.Tx, id int64) (api.AccessRequest, error) {
	r, err := a.scanRequest(tx.QueryRowContext(ctx, `SELECT `+requestCols+` FROM access_requests WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, errf(http.StatusNotFound, "no_request", "no such request")
	}
	if err != nil {
		return r, err
	}
	if r.Status != "pending" || !time.Now().Before(r.ExpiresAt) {
		return r, errf(http.StatusConflict, "not_pending", "This request is no longer pending.")
	}
	return r, nil
}

// AdminApproveRequest creates the account with the request's provider and the chosen roles.
func (a *App) AdminApproveRequest(ctx context.Context, act *Actor, id int64, roles []string) error {
	if len(roles) == 0 {
		roles = []string{"user"}
	}
	if err := a.checkRoles(ctx, roles); err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := a.pendingRequestTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if r.Provider != a.Auth.ExternalName() {
		return errf(http.StatusConflict, "provider_not_configured", "%s is no longer configured.", r.ProviderName)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO users (username, display_name, email, roles, provider, managed_by) VALUES ($1,$2,$3,$4,$5,'ui')`,
		r.Username, r.DisplayName, r.Email, pq.Array(roles), r.Provider)
	var pe *pq.Error
	if errors.As(err, &pe) && pe.Code == "23505" {
		return errf(http.StatusConflict, "exists", "The username %q is already taken.", r.Username)
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE access_requests SET status='approved', decided_at=now(), decided_by=$2, roles=$3 WHERE id=$1`,
		id, act.ID.Username, pq.Array(roles)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.Audit.Emit(ctx, act.audit("access.approved", map[string]any{"id": id, "username": r.Username, "provider": r.Provider, "roles": roles}))
	a.Audit.Emit(ctx, act.audit("user.created", map[string]any{"username": r.Username, "provider": r.Provider, "roles": roles, "source": "access_request"}))
	return nil
}

// AdminRejectRequest rejects a pending request with an optional note shown to the person.
func (a *App) AdminRejectRequest(ctx context.Context, act *Actor, id int64, note string) error {
	note, err := cleanReason(note)
	if err != nil {
		return errf(http.StatusBadRequest, "bad_note", "The note can have at most %d characters.", maxReasonLen)
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	r, err := a.pendingRequestTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE access_requests SET status='rejected', decided_at=now(), decided_by=$2, decision_note=$3 WHERE id=$1`,
		id, act.ID.Username, note); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.Audit.Emit(ctx, act.audit("access.rejected", map[string]any{"id": id, "username": r.Username, "provider": r.Provider, "note": note}))
	return nil
}
