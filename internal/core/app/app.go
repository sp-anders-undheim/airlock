// Package app is the Core's business logic: users, sessions, catalogue, keys, settings, the reconciler and admin
// operations. It is the only layer that touches the state store, the runtime driver and the storage driver.
package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"airlock/internal/api"
	"airlock/internal/core/audit"
	"airlock/internal/core/auth"
	"airlock/internal/core/config"
	"airlock/internal/core/registry"
	"airlock/internal/core/runtime"
	"airlock/internal/core/settings"
	"airlock/internal/core/storage"
	"airlock/internal/logx"
)

// Version is the Airlock version string.
var Version = "0.1.0-poc"

// App wires the Core together.
type App struct {
	DB         *sql.DB
	RT         runtime.Driver
	Storage    storage.Driver
	Pool       string
	Users      *auth.Store // accounts, identities and SSH login keys of every provider
	Auth       *auth.Set   // password logins: static + at most one external provider (Q39)
	Audit      *audit.Sink
	Log        *slog.Logger
	ServerName string
	SSHHint    string
	WebURL     string             // public web address for SSH login messages (server.web_url)
	SCIM       *config.SCIMConfig // SCIM service provider (B7); nil when not configured
	// RegistryUI is registry.ui_managed (bootstrap): admins may add and edit registries in the UI.
	RegistryUI bool
	// Keyring encrypts UI-entered registry credentials (Q42); nil when no key file is configured.
	Keyring *registry.Keyring
	// RegistryTransport overrides the registry clients' HTTP transport (tests).
	RegistryTransport http.RoundTripper
	regs              registrySet

	// scimLast is the time of the last authenticated SCIM request (admin view; per Core instance).
	scimLast atomic.Int64
	cfgMu    sync.RWMutex
	cfg      *config.File

	// prefetching guards concurrent background pulls of the same image.
	prefetching    sync.Map
	prefetchNotice sync.Once
	nudgeOnce      sync.Once
	nudge          chan struct{}
	// startLocks serialises session starts per user (user id → *sync.Mutex).
	startLocks sync.Map
	// cat holds tag discovery state (run lock, registry back-off after rate limits).
	cat catalogueState
}

// Error is an application error with an HTTP status and a stable code.
type Error struct {
	Status  int
	Code    string
	Msg     string
	Details map[string]any
}

func (e *Error) Error() string { return e.Msg }

func errf(status int, code, format string, a ...any) *Error {
	return &Error{Status: status, Code: code, Msg: fmt.Sprintf(format, a...)}
}

// AsError converts err into an *Error (500 for unknown errors).
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Status: http.StatusInternalServerError, Code: "internal", Msg: "internal error"}
}

// Actor is the authenticated caller of an operation.
type Actor struct {
	ID       *api.Identity
	UserID   int64
	UID      int
	Channel  string
	IP       string
	Client   string
	WebToken string // hashed web token when the request came from the web gateway
	Fresh    bool   // web step-up marker is valid
}

func (a *Actor) audit(typ string, data map[string]any) audit.Event {
	return audit.Event{Type: typ, User: a.ID.Username, Channel: a.Channel, IP: a.IP, Data: data}
}

// Config returns the active config file.
func (a *App) Config() *config.File {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg
}

// Snapshot loads all settings.
func (a *App) Snapshot(ctx context.Context) (*settings.Snapshot, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT key, ui_value, config_value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cfg, ui := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	for rows.Next() {
		var k string
		var u, c []byte
		if err := rows.Scan(&k, &u, &c); err != nil {
			return nil, err
		}
		if u != nil {
			ui[k] = u
		}
		if c != nil {
			cfg[k] = c
		}
	}
	return settings.NewSnapshot(cfg, ui), rows.Err()
}

// ResolveUser builds an Actor for a username (the user must exist and not be disabled).
func (a *App) ResolveUser(ctx context.Context, username string) (*Actor, error) {
	var act Actor
	var disabled bool
	err := a.DB.QueryRowContext(ctx, `SELECT id, uid, disabled FROM users WHERE username=$1`, username).Scan(&act.UserID, &act.UID, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(http.StatusUnauthorized, "unknown_user", "unknown user")
	}
	if err != nil {
		return nil, err
	}
	if disabled {
		return nil, errf(http.StatusForbidden, "disabled", "account disabled")
	}
	id, err := a.identity(ctx, username)
	if err != nil {
		return nil, err
	}
	act.ID = id
	return &act, nil
}

// limits computes the effective quotas of a user.
func (a *App) limits(snap *settings.Snapshot, username string, roles []string) api.Limits {
	return api.Limits{
		MaxSessions: int(snap.Quota("max_sessions", username, roles)),
		HomeBytes:   int64(snap.Quota("home_gib", username, roles) * (1 << 30)),
		CPUs:        snap.Quota("cpus", username, roles),
		MemoryMiB:   int(snap.Quota("memory_gib", username, roles) * 1024),
		MaxKeys:     snap.Int("keys.max_per_user"),
	}
}

func policyOf(snap *settings.Snapshot) api.Policy {
	p := api.Policy{
		IdlePolicy:     snap.String("session.idle_policy"),
		IdleTimeoutSec: int(snap.Duration("session.idle_timeout").Seconds()),
		RetentionSec:   int(snap.Duration("session.retention").Seconds()),
	}
	p.Text = p.IdlePolicy
	if p.IdlePolicy == settings.PolicyIdleTimeout {
		p.Text += " " + settings.FormatDuration(time.Duration(p.IdleTimeoutSec)*time.Second)
	}
	return p
}

func motdHash(s string) string {
	if s == "" {
		return ""
	}
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

// HashToken hashes a web token for storage.
func HashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

func auditSys(typ, user string, data map[string]any) audit.Event {
	return audit.Event{Type: typ, User: user, Channel: "system", Data: data}
}

func newRef() string { return logx.NewID("err-")[:10] }

func nullTime(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}
