package app

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"airlock/internal/api"
	"airlock/internal/core/settings"
	"airlock/internal/logx"
	"airlock/internal/muxproto"
	"airlock/internal/ws"
)

// PrepareAttach validates that the caller may attach to session number.
func (a *App) PrepareAttach(ctx context.Context, act *Actor, number int) (*sessRow, error) {
	r, err := a.getSession(ctx, act.UserID, number)
	if err != nil {
		return nil, err
	}
	if r.State != api.StateRunning || r.ContainerID == "" {
		return nil, errf(http.StatusConflict, "not_running", "#%d is %s", number, r.State)
	}
	return r, nil
}

// RunAttach relays a gateway WebSocket to the session's terminal multiplexer. It records the attachment in the
// state store (one attachment at a time; a new one takes over) and applies the disconnect policy on detach.
func (a *App) RunAttach(ctx context.Context, act *Actor, r *sessRow, cols, rows int, conn *ws.Conn) {
	log := logx.L(ctx).With("session", r.Number, "user", r.Username)
	attachID := logx.NewID("a-")
	defer conn.Close()
	takeover := r.Attached
	res, err := a.DB.ExecContext(ctx, `UPDATE sessions SET attached=TRUE, attach_id=$2, attach_channel=$3, attach_client=$4, attach_ip=$5,
		attached_at=now(), last_used_at=now(), detached_at=NULL WHERE id=$1 AND state='running'`, r.ID, attachID, act.Channel, act.Client, act.IP)
	if n, _ := rowsAffected(res, err); n != 1 {
		_ = conn.WriteText(control(api.Control{Type: "error", Text: "the session is not running"}))
		return
	}
	data := map[string]any{"session": r.Number, "image": r.Image + ":" + r.Tag}
	if takeover {
		data["takeover_from"] = r.AttachChannel
		data["takeover_from_ip"] = r.AttachIP
		a.Audit.Emit(ctx, act.audit("session.takeover", data))
	}
	a.Audit.Emit(ctx, act.audit("session.attach", data))

	ectx, cancel := context.WithTimeout(ctx, 20*time.Second)
	stream, err := a.RT.Exec(ectx, r.ContainerID, r.UID, []string{"/airlock/airlock-init", "attach"}, []string{"AIRLOCK_ATTACH_ID=" + attachID})
	cancel()
	if err != nil {
		log.Error("attach exec failed", "error", err.Error())
		_ = conn.WriteText(control(api.Control{Type: "error", Text: "could not reach the session's terminal"}))
		a.detach(context.WithoutCancel(ctx), act, r, attachID, "error")
		return
	}
	defer stream.Close()
	hello := append(muxproto.Size(cols, rows), attachID...)
	if err := muxproto.Write(stream, muxproto.Hello, hello); err != nil {
		a.detach(context.WithoutCancel(ctx), act, r, attachID, "error")
		return
	}
	done := make(chan string, 2)
	go func() {
		for {
			op, p, err := conn.ReadMessage()
			if err != nil {
				done <- "client"
				return
			}
			switch op {
			case ws.OpBinary:
				for len(p) > 0 {
					n := min(len(p), 32<<10)
					if muxproto.Write(stream, muxproto.Data, p[:n]) != nil {
						done <- "stream"
						return
					}
					p = p[n:]
				}
			case ws.OpText:
				var c api.Control
				if json.Unmarshal(p, &c) != nil {
					continue
				}
				switch c.Type {
				case "resize":
					_ = muxproto.Write(stream, muxproto.Resize, muxproto.Size(c.Cols, c.Rows))
				case "redraw":
					_ = muxproto.Write(stream, muxproto.Redraw, nil)
				case "detach":
					done <- "client"
					return
				}
			}
		}
	}()
	go func() {
		for {
			typ, p, err := muxproto.Read(stream)
			if err != nil {
				done <- "stream"
				return
			}
			switch typ {
			case muxproto.Data:
				if conn.WriteMessage(ws.OpBinary, p) != nil {
					done <- "client"
					return
				}
			case muxproto.Takeover:
				done <- "takeover"
				return
			case muxproto.Exit:
				done <- "exit"
				return
			}
		}
	}()
	why := <-done
	_ = stream.CloseWrite()
	_ = stream.Close()
	switch why {
	case "takeover":
		_ = conn.WriteText(control(api.Control{Type: "takeover"}))
	case "exit":
		_ = conn.WriteText(control(api.Control{Type: "exit"}))
	case "stream":
		var state, reason, detail string
		_ = a.DB.QueryRowContext(context.WithoutCancel(ctx), `SELECT state, ended_reason, ended_detail FROM sessions WHERE id=$1`, r.ID).Scan(&state, &reason, &detail)
		if state == api.StateEnded {
			_ = conn.WriteText(control(api.Control{Type: "ended", Text: reason}))
		} else {
			_ = conn.WriteText(control(api.Control{Type: "error", Text: "the connection to the session was lost"}))
		}
	}
	a.detach(context.WithoutCancel(ctx), act, r, attachID, why)
}

func control(c api.Control) string {
	b, _ := json.Marshal(c)
	return string(b)
}

// detach marks the attachment as gone (only if it is still the current one) and applies stop-on-disconnect.
func (a *App) detach(ctx context.Context, act *Actor, r *sessRow, attachID, why string) {
	res, err := a.DB.ExecContext(ctx, `UPDATE sessions SET attached=FALSE, attach_id='', detached_at=now() WHERE id=$1 AND attach_id=$2`, r.ID, attachID)
	if n, _ := rowsAffected(res, err); n != 1 {
		return
	}
	a.Audit.Emit(ctx, act.audit("session.detach", map[string]any{"session": r.Number, "image": r.Image + ":" + r.Tag, "why": why}))
	if why == "takeover" {
		return
	}
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return
	}
	if snap.String("session.idle_policy") == settings.PolicyStopOnDisconnect {
		list, err := a.querySessions(ctx, `s.id=$1`, r.ID)
		if err == nil && len(list) == 1 && list[0].State == api.StateRunning && !list[0].Attached {
			a.endSession(ctx, &list[0], api.ReasonStopOnDisconnect, "", nil)
		}
	}
}
