package sshgw

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/crypto/ssh"

	"airlock/internal/api"
	"airlock/internal/coreclient"
)

// Exit codes of the shortcuts (approved design): 0 ok, 2 error, 3 session limit reached.
const (
	exitOK    = 0
	exitError = 2
	exitLimit = 3
)

func (g *Gateway) runExec(ctx context.Context, actor coreclient.Actor, loginFP string, ch ssh.Channel, cmdline string, pty *ptyInfo,
	env map[string]string, resize chan [2]int) {
	args := strings.Fields(cmdline)
	errf := func(code int, format string, a ...any) {
		fmt.Fprintf(ch.Stderr(), "airlock: "+format+"\r\n", a...)
		exitStatus(ch, code)
	}
	if len(args) == 0 {
		errf(exitError, "empty command")
		return
	}
	call := func(method, path string, body, out any) error {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return g.Core.Do(cctx, actor, method, path, body, out)
	}
	switch args[0] {
	case "ls":
		var list []api.Session
		if err := call("GET", "/v1/sessions", nil, &list); err != nil {
			errf(exitError, "%v", err)
			return
		}
		if len(args) > 1 && args[1] == "--json" {
			for _, s := range list {
				var name any
				if s.Name != "" {
					name = s.Name
				}
				rec := map[string]any{"id": s.Number, "image": s.Ref, "name": name, "state": s.State, "tty": s.Attached}
				if s.State == api.StateEnded {
					rec["reason"] = s.EndedReason
				}
				if s.NewerDigest != "" {
					rec["newer_image"] = true
				}
				b, _ := json.Marshal(rec)
				fmt.Fprintf(ch, "%s\n", b)
			}
			exitStatus(ch, exitOK)
			return
		}
		tw := tabwriter.NewWriter(ch, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tIMAGE\tNAME\tSTATE\tTERMINAL\tUPTIME")
		for _, s := range list {
			name := s.Name
			if name == "" {
				name = "-"
			}
			term, up := "-", "-"
			switch s.State {
			case api.StateRunning:
				term = "detached"
				if s.Attached {
					term = "attached"
				}
				up = strings.ReplaceAll(strings.Replace(since(s.StartedAt), "just now", "<1m", 1), " ", "")
			case api.StateEnded:
				up = endedShort(&s)
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", s.Number, s.Ref, name, s.State, term, up)
		}
		tw.Flush()
		exitStatus(ch, exitOK)
	case "resume", "new":
		if pty == nil {
			errf(exitError, "%s needs a terminal: use ssh -t", args[0])
			return
		}
		u := newUI(ctx, g, actor, loginFP, ch, pty, env, resize)
		u.refresh()
		if u.ov == nil {
			errf(exitError, "can't reach Airlock right now")
			return
		}
		var target *api.Session
		if args[0] == "resume" {
			if len(args) > 1 {
				n, err := strconv.Atoi(strings.TrimPrefix(args[1], "#"))
				if err == nil {
					target = u.session(n)
				}
				if target == nil {
					var have []string
					for _, s := range u.ov.Sessions {
						have = append(have, "#"+strconv.Itoa(s.Number))
					}
					if len(have) == 0 {
						errf(exitError, "no session %s. You have no sessions.", args[1])
					} else {
						errf(exitError, "no session %s. You have %s.", args[1], strings.Join(have, ", "))
					}
					return
				}
			} else {
				target = u.session(u.ov.LastUsed)
				if target == nil {
					errf(exitError, "you have no running sessions. Start one with: new IMAGE[:TAG]")
					return
				}
			}
			if target.State == api.StateEnded {
				errf(exitError, "#%d has ended (%s). Recreate it from the menu.", target.Number, target.EndedText)
				return
			}
		} else {
			if len(args) < 2 {
				errf(exitError, "usage: new IMAGE[:TAG]")
				return
			}
			image, tag := args[1], "latest"
			if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
				image, tag = image[:i], image[i+1:]
			}
			name := ""
			if len(args) > 2 {
				name = args[2]
			}
			var s api.Session
			if err := call("POST", "/v1/sessions", api.CreateSessionRequest{Image: image, Tag: tag, Name: name}, &s); err != nil {
				if coreclient.Code(err) == "limit" {
					errf(exitLimit, "session limit reached (%d/%d)", u.ov.Limits.Active, u.ov.Limits.MaxSessions)
				} else {
					errf(exitError, "%v", err)
				}
				return
			}
			fmt.Fprintf(ch, "airlock: #%d %s ·", s.Number, s.Ref)
			lastStep := ""
			deadline := time.Now().Add(15 * time.Minute)
			for s.State == api.StateStarting && time.Now().Before(deadline) {
				for _, st := range s.Steps {
					if st.Status == "running" {
						label := strings.ToLower(strings.Fields(st.Name)[0])
						if label != lastStep {
							if strings.HasPrefix(label, "pulling") && st.Total > 0 {
								fmt.Fprintf(ch, " pulling %d MB …", st.Total>>20)
							} else {
								fmt.Fprintf(ch, " %s …", label)
							}
							lastStep = label
						}
					}
				}
				time.Sleep(500 * time.Millisecond)
				if err := call("GET", fmt.Sprintf("/v1/sessions/%d", s.Number), nil, &s); err != nil {
					break
				}
			}
			if s.State != api.StateRunning {
				fmt.Fprint(ch, "\r\n")
				errf(exitError, "#%d failed to start: %s (%s)", s.Number, s.Error, s.ErrorRef)
				return
			}
			fmt.Fprint(ch, " ready\r\n")
			target = &s
		}
		pf := u.prefixChoice()
		fmt.Fprintf(ch, "airlock: attached to #%d %s. %s q detaches.\r\n", target.Number, target.Ref, pf.Name)
		res := u.relay(target, false)
		switch res.kind {
		case "detach", "list":
			fmt.Fprintf(ch, "\r\nairlock: detached from #%d; it keeps running.\r\n", target.Number)
			exitStatus(ch, exitOK)
		case "exit":
			fmt.Fprintf(ch, "\r\nairlock: the shell in #%d exited.\r\n", target.Number)
			exitStatus(ch, exitOK)
		case "takeover":
			fmt.Fprintf(ch, "\r\nairlock: #%d was taken over by another terminal; it keeps running.\r\n", target.Number)
			exitStatus(ch, exitOK)
		case "ended":
			errf(exitError, "#%d ended (%s)", target.Number, res.text)
		case "eof":
		default:
			errf(exitError, "%s", res.text)
		}
	default:
		errf(exitError, "unknown command %q. Try: ls, ls --json, resume [N], new IMAGE[:TAG] (or plain ssh for the menu).", args[0])
	}
}
