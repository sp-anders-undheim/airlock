// Package audit writes Airlock's audit events (Arch §8) as structured JSON to stdout, to a JSON-lines file
// (standing in for the SIEM forwarder in the PoC) and to the audit_events table (used for statistics).
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"airlock/internal/logx"
)

// Event is one audit event.
type Event struct {
	Type    string         `json:"type"`
	User    string         `json:"user,omitempty"`
	Channel string         `json:"channel,omitempty"`
	IP      string         `json:"ip,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

// Sink fans events out to stdout, a file and the database.
type Sink struct {
	db   *sql.DB
	mu   sync.Mutex
	file *os.File
	log  *slog.Logger
}

// New opens the audit file (created if missing). path may be empty to disable the file.
func New(db *sql.DB, path string, log *slog.Logger) (*Sink, error) {
	s := &Sink{db: db, log: log}
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return nil, err
		}
		s.file = f
	}
	return s, nil
}

// Emit records an event. It never fails the caller; errors are logged.
func (s *Sink) Emit(ctx context.Context, ev Event) {
	if s == nil {
		return
	}
	now := time.Now().UTC()
	rid := logx.RequestID(ctx)
	if ev.Data == nil {
		ev.Data = map[string]any{}
	}
	line := map[string]any{"ts": now.Format(time.RFC3339Nano), "audit": true, "type": ev.Type, "user": ev.User,
		"channel": ev.Channel, "ip": ev.IP, "request_id": rid, "data": ev.Data}
	b, _ := json.Marshal(line)
	s.log.Info("audit", "type", ev.Type, "user", ev.User, "channel", ev.Channel, "ip", ev.IP, "request_id", rid, "data", ev.Data)
	if s.file != nil {
		s.mu.Lock()
		_, err := s.file.Write(append(b, '\n'))
		s.mu.Unlock()
		if err != nil {
			s.log.Error("audit file write failed", "error", err.Error())
		}
	}
	if s.db != nil {
		data, _ := json.Marshal(ev.Data)
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := s.db.ExecContext(dctx, `INSERT INTO audit_events (ts, type, username, channel, ip, request_id, data) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			now, ev.Type, ev.User, ev.Channel, ev.IP, rid, data); err != nil {
			s.log.Error("audit db write failed", "error", err.Error())
		}
	}
}
