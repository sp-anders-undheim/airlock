package sshgw

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"airlock/internal/api"
	"airlock/internal/tui"
)

// ---------------------------------------------------------------- intro

type introItem struct {
	label, sub, key string
	subWarn         bool
	blank           bool
	run             func()
}

func (u *UI) active() []api.Session {
	var out []api.Session
	if u.ov == nil {
		return out
	}
	for _, s := range u.ov.Sessions {
		if s.State != api.StateEnded {
			out = append(out, s)
		}
	}
	return out
}

func (u *UI) session(n int) *api.Session {
	if u.ov == nil {
		return nil
	}
	for i := range u.ov.Sessions {
		if u.ov.Sessions[i].Number == n {
			return &u.ov.Sessions[i]
		}
	}
	return nil
}

func (u *UI) atLimit() bool {
	return u.ov != nil && u.ov.Limits.Active >= u.ov.Limits.MaxSessions
}

func (u *UI) introItems() []introItem {
	var items []introItem
	act := u.active()
	if u.ov != nil && u.ov.LastUsed > 0 && len(act) > 0 {
		if s := u.session(u.ov.LastUsed); s != nil {
			sub, warn := u.sessionSub(s)
			n := s.Number
			items = append(items, introItem{label: fmt.Sprintf("Resume #%d %s", s.Number, s.Ref), sub: sub, subWarn: warn, key: "r",
				run: func() { u.openSession(n) }})
		}
	}
	newSub := ""
	if len(act) == 0 {
		newSub = "pick an image; latest tag preselected"
	} else if u.atLimit() {
		newSub = fmt.Sprintf("all %d slots in use", u.ov.Limits.MaxSessions)
	}
	items = append(items, introItem{label: "New session", sub: newSub, key: "n", run: u.startNew})
	items = append(items, introItem{blank: true})
	cnt, max := 0, 0
	if u.ov != nil {
		cnt, max = u.ov.Limits.Active, u.ov.Limits.MaxSessions
	}
	items = append(items,
		introItem{label: fmt.Sprintf("Your sessions (%d/%d)", cnt, max), key: "s", run: func() { u.goSessions() }},
		introItem{label: "Options", key: "o", run: u.openOptions},
		introItem{label: "Help", key: "?", run: func() { u.prevView = u.view; u.view = "help" }},
		introItem{label: "Quit", key: "q", run: func() { u.quit = true }},
	)
	return items
}

// idleWarn reports whether the idle warning should show: at most 30 min left, or 80 % of a shorter timeout
// (the same rule as the web toasts).
func (u *UI) idleWarn(s *api.Session) bool {
	if s.IdleEndsAt == nil || s.Attached || s.State != api.StateRunning || u.ov == nil {
		return false
	}
	limit := time.Duration(float64(u.ov.Policy.IdleTimeoutSec)*0.8) * time.Second
	if limit > 30*time.Minute {
		limit = 30 * time.Minute
	}
	return time.Until(*s.IdleEndsAt) <= limit
}

func (u *UI) sessionSub(s *api.Session) (string, bool) {
	if u.idleWarn(s) {
		left := time.Until(*s.IdleEndsAt)
		{
			return fmt.Sprintf("! stops in %s unless you attach", agoShort(left)), true
		}
	}
	parts := []string{}
	if s.Name != "" {
		parts = append(parts, s.Name)
	}
	parts = append(parts, s.State)
	if s.LastUsedAt != nil {
		parts = append(parts, "last used "+since(s.LastUsedAt)+agoSuffix(s.LastUsedAt))
	}
	return strings.Join(parts, " · "), false
}

// agoPhrase renders "2d 3h ago", or "just now" (never "just now ago").
func agoPhrase(d time.Duration) string {
	if d < time.Minute {
		return "just now"
	}
	return ago(d) + " ago"
}

func agoSuffix(t *time.Time) string {
	if t != nil && time.Since(*t) >= time.Minute {
		return " ago"
	}
	return ""
}

func agoShort(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d min", int(d.Minutes())+1)
	}
	return ago(d)
}

var logo = [2]string{"▄▀█ █ █▀█ █   █▀█ █▀▀ █▄▀", "█▀█ █ █▀▄ █▄▄ █▄█ █▄▄ █ █"}

func (u *UI) drawIntro(s *tui.Screen) {
	if u.ascii {
		s.PutCenter(0, u.w, 2, "A I R L O C K", "logo1")
	} else {
		s.PutCenter(0, u.w, 2, logo[0], "logo1")
		s.PutCenter(0, u.w, 3, logo[1], "logo2")
	}
	greet := "Welcome, " + u.actor.User
	if len(u.active()) > 0 {
		greet = "Welcome back, " + u.actor.User
	}
	s.PutCenter(0, u.w, 5, greet, "b")
	for _, a := range u.active() {
		if u.idleWarn(&a) {
			idle := since(a.DetachedAt)
			if idle == "just now" {
				idle = "under a minute"
			}
			s.PutCenter(0, u.w, 6, fmt.Sprintf("! #%d %s stops in %s: no terminal attached for %s.", a.Number, a.Ref,
				agoShort(time.Until(*a.IdleEndsAt)), idle), "warn")
			break
		}
	}
	items := u.introItems()
	if u.sel >= len(items) || items[u.sel].blank {
		u.sel = 0
	}
	x0 := u.w/2 - 23
	x1 := u.w/2 + 21
	y := 8
	for i, it := range items {
		if it.blank {
			y++
			continue
		}
		st := "n"
		mark := "  "
		if i == u.sel {
			st, mark = "sel", "▶ "
			s.Fill(x0, y, x1-x0+2, 1, ' ', "sel")
		}
		s.Put(x0, y, mark+it.label, st)
		s.Put(x1, y, it.key, map[bool]string{true: "sel", false: "key"}[i == u.sel])
		y++
		if it.sub != "" {
			ss := "dim"
			if it.subWarn {
				ss = "warn"
			}
			s.Put(x0+3, y, it.sub, ss)
			y++
		}
	}
	if u.ov != nil && u.ov.MOTD != "" {
		s.PutCenter(0, u.w, u.h-6, tui.Trunc("Message of the day: "+u.ov.MOTD, u.w-6), "acc")
	}
	if u.flash != "" {
		st := "ok"
		if u.fwarn {
			st = "warn"
		}
		s.PutCenter(0, u.w, u.h-5, tui.Trunc(u.flash, u.w-6), st)
	}
	s.PutCenter(0, u.w, u.h-4, "↑↓ move   ⏎ select   or press the letter", "dim")
}

func (u *UI) keyIntro(k tui.Key) {
	items := u.introItems()
	move := func(d int) {
		for i := 0; i < len(items); i++ {
			u.sel = (u.sel + d + len(items)) % len(items)
			if !items[u.sel].blank {
				return
			}
		}
	}
	switch {
	case k.Type == tui.KUp || (k.Type == tui.KRune && k.Rune == 'k'):
		move(-1)
	case k.Type == tui.KDown || (k.Type == tui.KRune && k.Rune == 'j') || k.Type == tui.KTab:
		move(1)
	case k.Type == tui.KEnter:
		if u.sel < len(items) && !items[u.sel].blank {
			u.flash = ""
			items[u.sel].run()
		}
	case k.Type == tui.KRune:
		for i, it := range items {
			if !it.blank && it.key == string(k.Rune) {
				u.sel = i
				u.flash = ""
				it.run()
				return
			}
		}
	}
}

// ---------------------------------------------------------------- sessions table

func (u *UI) goSessions() {
	u.prevView = "intro"
	u.view = "sessions"
	u.sel = 0
	if u.ov != nil && u.ov.LastUsed > 0 {
		for i, s := range u.ov.Sessions {
			if s.Number == u.ov.LastUsed {
				u.sel = i
			}
		}
	}
}

func (u *UI) sessions() []api.Session {
	if u.ov == nil {
		return nil
	}
	return u.ov.Sessions
}

func (u *UI) drawSessions(s *tui.Screen) {
	y := 1
	if u.ov != nil && u.ov.MOTD != "" {
		s.Put(2, y, tui.Trunc("Message of the day: "+u.ov.MOTD, u.w-5), "acc")
	}
	y = 3
	if u.ov != nil {
		s.Put(2, y, fmt.Sprintf("Your sessions (%d/%d)", u.ov.Limits.Active, u.ov.Limits.MaxSessions), "b")
		s.PutRight(u.w-3, y, "policy: "+u.ov.Policy.Text, "dim")
	}
	y++
	s.Put(4, y, "#   IMAGE              NAME      STATE     TERMINAL   UPTIME", "dim")
	y++
	list := u.sessions()
	if u.sel >= len(list) {
		u.sel = max(0, len(list)-1)
	}
	maxRows := u.h - 15
	start := 0
	if u.sel >= maxRows {
		start = u.sel - maxRows + 1
	}
	for i := start; i < len(list) && i < start+maxRows; i++ {
		ss := list[i]
		mark := "  "
		st := "n"
		if i == u.sel {
			mark, st = "▶ ", "sel"
			s.Fill(2, y, u.w-4, 1, ' ', "sel")
		}
		dot, stateStyle := "●", "ok"
		state := ss.State
		term := "-"
		uptime := ""
		extra := ""
		switch ss.State {
		case api.StateRunning:
			term = "detached"
			if ss.Attached {
				term = "attached"
				if ss.AttachChannel != "" {
					term = ss.AttachChannel
				}
			}
			uptime = since(ss.StartedAt)
			if ss.NewerDigest != "" {
				extra = "newer image"
			}
			if ss.TagDeprecated {
				extra = "! deprecated"
			}
			if u.idleWarn(&ss) {
				extra = "! " + agoShort(time.Until(*ss.IdleEndsAt)) + " left"
			}
		case api.StateStarting:
			dot, stateStyle = "◌", "acc"
			uptime = "starting…"
		case api.StateEnded:
			dot, stateStyle = "○", "dim"
			uptime = endedShort(&ss)
		}
		name := ss.Name
		if name == "" {
			name = "-"
		}
		x := s.Put(2, y, mark+tui.Pad(fmt.Sprintf("#%d", ss.Number), 4)+tui.Pad(ss.Ref, 19)+tui.Pad(name, 10), st)
		if i == u.sel {
			stateStyle = "sel"
		}
		x = s.Put(x, y, dot+" ", stateStyle)
		x = s.Put(x, y, tui.Pad(state, 8)+tui.Pad(term, 11), st)
		x = s.Put(x, y, tui.Pad(uptime, 9), st)
		if extra != "" {
			es := "acc"
			if strings.HasPrefix(extra, "!") {
				es = "warn"
			}
			if i == u.sel {
				es = "sel"
			}
			s.Put(x, y, extra, es)
		}
		y++
	}
	if u.ov != nil {
		for i := u.ov.Limits.Active; i < u.ov.Limits.MaxSessions && y < u.h-10; i++ {
			s.Put(4, y, "-   (free slot)", "dim")
			y++
		}
	}
	if len(list) == 0 {
		s.Put(4, y, "No sessions yet. Press N to start one.", "dim")
	}
	ly := u.h - 10
	s.HLine(2, ly, u.w-4, "dim")
	enterLabel := "[Enter] Attach / recreate"
	rLabel := "[R] Restart/Recreate"
	u.legend(s, ly+1, "[N] New session", enterLabel, "[I] Image catalogue")
	u.legend(s, ly+2, rLabel, "[S] Stop", "[D] Remove")
	u.legend(s, ly+3, "[F] Favourites", "[O] Options", "[H] Help")
	u.legend(s, ly+4, "[Esc] Back to intro")
	s.Put(3, ly+6, "↑↓ or j k to move, 1-9 to jump to a session", "dim")
	if u.flash != "" {
		st := "ok"
		if u.fwarn {
			st = "warn"
		}
		s.Put(3, ly+7, tui.Trunc(u.flash, u.w-6), st)
	}
}

func endedShort(s *api.Session) string {
	switch s.EndedReason {
	case api.ReasonIdleTimeout:
		return "idle"
	case api.ReasonUserStop:
		return "stopped " + since(s.EndedAt)
	case api.ReasonStopOnDisconnect:
		return "disconnected"
	case api.ReasonOutage:
		return "outage"
	case api.ReasonAdmin:
		return "by admin"
	case api.ReasonError:
		return "error"
	}
	return s.EndedReason
}

func (u *UI) keySessions(k tui.Key) {
	list := u.sessions()
	var cur *api.Session
	if u.sel < len(list) {
		cur = &list[u.sel]
	}
	r := k.Rune
	if k.Type == tui.KRune && r >= 'A' && r <= 'Z' {
		r += 32
	}
	switch {
	case k.Type == tui.KUp || (k.Type == tui.KRune && r == 'k'):
		if u.sel > 0 {
			u.sel--
		}
	case k.Type == tui.KDown || (k.Type == tui.KRune && r == 'j'):
		if u.sel < len(list)-1 {
			u.sel++
		}
	case k.Type == tui.KEsc || (k.Type == tui.KRune && r == 'q'):
		u.view, u.sel, u.flash = "intro", 0, ""
	case k.Type == tui.KRune && r >= '1' && r <= '9':
		for i, s := range list {
			if s.Number == int(r-'0') {
				u.sel = i
			}
		}
	case k.Type == tui.KEnter:
		if cur != nil {
			u.openSession(cur.Number)
		}
	case k.Type == tui.KRune && r == 'n':
		u.startNew()
	case k.Type == tui.KRune && (r == 'i' || r == 'f'):
		u.openCatalogue()
	case k.Type == tui.KRune && r == 'o':
		u.openOptions()
	case k.Type == tui.KRune && (r == 'h' || r == '?'):
		u.prevView, u.view = "sessions", "help"
	case k.Type == tui.KRune && r == 'r' && cur != nil:
		u.confirmRelaunch(cur)
	case k.Type == tui.KRune && r == 's' && cur != nil:
		u.confirmStop(cur)
	case k.Type == tui.KRune && r == 'd' && cur != nil:
		u.confirmRemove(cur)
	}
}

// openSession attaches to a running session, recreates an ended one, or follows a starting one.
func (u *UI) openSession(n int) {
	s := u.session(n)
	if s == nil {
		return
	}
	switch s.State {
	case api.StateRunning:
		u.attachTo(n)
	case api.StateStarting:
		u.stN, u.stSess, u.stNew = n, s, false
		u.view = "starting"
	case api.StateEnded:
		u.relaunch(s, nil, false)
	}
}

func (u *UI) confirmStop(s *api.Session) {
	if s.State == api.StateEnded {
		u.setFlash(fmt.Sprintf("#%d has already ended. [R] recreates it, [D] removes it.", s.Number), true)
		return
	}
	n, ref := s.Number, s.Ref
	u.dlg = &dialog{title: fmt.Sprintf("Stop #%d %s?", n, ref), lines: []string{
		"Running processes are killed and the container is removed.",
		"Your home (~) is kept; [R] or Enter recreates the session later.",
	}, legend: "[Y] Stop   [N] Cancel", keys: func(k tui.Key) bool {
		switch {
		case k.Type == tui.KRune && (k.Rune == 'y' || k.Rune == 'Y'):
			if err := u.call("POST", fmt.Sprintf("/v1/sessions/%d/stop", n), nil, nil); err != nil {
				u.dlg = nil
				u.apiError("Can't stop the session", err)
				return false
			}
			u.setFlash(fmt.Sprintf("#%d %s stopped.", n, ref), false)
			u.refresh()
			return true
		case k.Type == tui.KEsc || (k.Type == tui.KRune && strings.ContainsRune("nNq", k.Rune)):
			return true
		}
		return false
	}}
}

func (u *UI) confirmRemove(s *api.Session) {
	if s.State != api.StateEnded {
		u.setFlash(fmt.Sprintf("Only ended sessions can be removed. Stop #%d first ([S]).", s.Number), true)
		return
	}
	n, ref := s.Number, s.Ref
	u.dlg = &dialog{title: fmt.Sprintf("Remove #%d %s?", n, ref), warn: true, lines: []string{
		"This removes the session from your list. It can't be undone.", "", "Your home (~) is not touched.",
	}, legend: "[Y] Remove   [N] Cancel", keys: func(k tui.Key) bool {
		switch {
		case k.Type == tui.KRune && (k.Rune == 'y' || k.Rune == 'Y'):
			if err := u.call("POST", fmt.Sprintf("/v1/sessions/%d/remove", n), nil, nil); err != nil {
				u.dlg = nil
				u.apiError("Can't remove the session", err)
				return false
			}
			u.setFlash(fmt.Sprintf("#%d removed.", n), false)
			u.refresh()
			return true
		case k.Type == tui.KEsc || (k.Type == tui.KRune && strings.ContainsRune("nNq", k.Rune)):
			return true
		}
		return false
	}}
}

// confirmRelaunch restarts a running session (with confirmation) or recreates an ended one.
func (u *UI) confirmRelaunch(s *api.Session) {
	switch s.State {
	case api.StateEnded:
		u.relaunch(s, nil, false)
	case api.StateRunning:
		cp := *s
		if offerNewestTag(s) {
			// The tag question below is the confirmation.
			u.relaunch(&cp, nil, true)
			return
		}
		u.dlg = &dialog{title: fmt.Sprintf("Restart #%d %s?", s.Number, s.Ref), lines: []string{
			"Restart recreates the container: running processes are killed,",
			"your home (~) is kept and everything else is reset.",
		}, legend: "[Y] Restart   [N] Cancel", keys: func(k tui.Key) bool {
			switch {
			case k.Type == tui.KRune && (k.Rune == 'y' || k.Rune == 'Y'):
				u.dlg = nil
				u.relaunch(&cp, nil, true)
				return false
			case k.Type == tui.KEsc || (k.Type == tui.KRune && strings.ContainsRune("nNq", k.Rune)):
				return true
			}
			return false
		}}
	}
}

// offerNewestTag: the session's tag is deprecated and the image has a newer usable tag (Q41, work item 08 E4).
func offerNewestTag(s *api.Session) bool {
	return s.TagDeprecated && s.NewestTag != "" && s.NewestTag != s.Tag
}

// relaunch calls restart/recreate; it first offers the newest tag when the session's tag is deprecated, and asks
// "use newer / keep current" when the tag moved.
func (u *UI) relaunch(s *api.Session, useNewer *bool, restart bool) {
	if !offerNewestTag(s) {
		u.relaunchTag(s, useNewer, "", restart)
		return
	}
	cp := *s
	verb := "Recreate"
	if restart {
		verb = "Restart"
	}
	eol := ""
	if s.TagEOL != "" {
		eol = " (end of life " + s.TagEOL + ")"
	}
	u.dlg = &dialog{title: fmt.Sprintf("%s #%d %s", verb, s.Number, s.Ref), warn: true, lines: []string{
		fmt.Sprintf("Tag %s is deprecated%s.", s.Tag, eol),
		fmt.Sprintf("The newest tag of %s is %s.", s.Image, s.NewestTag), "",
		verb + " recreates the container: home is kept, everything else is reset.",
	}, legend: fmt.Sprintf("[U] Use %s   [K] Keep %s   [Esc] Cancel", s.NewestTag, s.Tag), keys: func(k tui.Key) bool {
		switch {
		case k.Type == tui.KRune && (k.Rune == 'u' || k.Rune == 'U'):
			u.dlg = nil
			u.relaunchTag(&cp, useNewer, cp.NewestTag, restart)
			return false
		case k.Type == tui.KRune && (k.Rune == 'k' || k.Rune == 'K'):
			u.dlg = nil
			u.relaunchTag(&cp, useNewer, "", restart)
			return false
		case k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q'):
			return true
		}
		return false
	}}
}

// relaunchTag calls restart/recreate; tag switches the session to another tag ("" = keep).
func (u *UI) relaunchTag(s *api.Session, useNewer *bool, tag string, restart bool) {
	action := "recreate"
	if restart {
		action = "restart"
	}
	var out api.Session
	err := u.call("POST", fmt.Sprintf("/v1/sessions/%d/%s", s.Number, action), api.ActionRequest{UseNewer: useNewer, Tag: tag}, &out)
	if err != nil {
		var ae interface{ Error() string } = err
		if code := coreErrCode(err); code == "newer_available" {
			d := coreErrDetails(err)
			cp := *s
			verb := "Recreate"
			if restart {
				verb = "Restart"
			}
			pub := ""
			if t, ok := d["newer_created"].(string); ok {
				if tt, err := time.Parse(time.RFC3339Nano, t); err == nil {
					pub = " (published " + agoPhrase(time.Since(tt)) + ")"
				}
			}
			cur := fmt.Sprintf("  Current: %-6s %s  (this session)", strOr(d["current_version"], "?"), shortDigest(d["current_digest"]))
			nw := fmt.Sprintf("  Newer:   %-6s %s", strOr(d["newer_version"], "?"), shortDigest(d["newer_digest"]))
			u.dlg = &dialog{title: fmt.Sprintf("%s #%d %s", verb, s.Number, s.Ref), warn: true, lines: []string{
				fmt.Sprintf("A newer %s is available%s.", s.Ref, pub), "", cur, nw, "",
				verb + " recreates the container: home is kept, everything else is reset.",
			}, legend: "[U] Use newer   [K] Keep current version   [Esc] Cancel", keys: func(k tui.Key) bool {
				switch {
				case k.Type == tui.KRune && (k.Rune == 'u' || k.Rune == 'U'):
					t := true
					u.dlg = nil
					u.relaunchTag(&cp, &t, tag, restart)
					return false
				case k.Type == tui.KRune && (k.Rune == 'k' || k.Rune == 'K'):
					f := false
					u.dlg = nil
					u.relaunchTag(&cp, &f, tag, restart)
					return false
				case k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q'):
					return true
				}
				return false
			}}
			return
		}
		u.apiError("Can't "+action+" #"+strconv.Itoa(s.Number), ae.(error))
		return
	}
	u.stN, u.stSess, u.stNew = s.Number, &out, false
	u.view = "starting"
	u.flash = ""
}

func strOr(v any, def string) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return def
}

func shortDigest(v any) string {
	s, _ := v.(string)
	s = strings.TrimPrefix(s, "sha256:")
	if len(s) > 8 {
		s = s[:8]
	}
	return "sha256:" + s
}

// ---------------------------------------------------------------- picker (new session, catalogue)

type pickRow struct {
	header string
	img    int // index into u.cat, -1 for headers, -2 for custom path
}

// catMatches reports whether an image matches the picker search: name, description or a tool, case-insensitive.
func catMatches(c api.CatalogueImage, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || strings.Contains(strings.ToLower(c.Name), q) || strings.Contains(strings.ToLower(c.Description), q) {
		return true
	}
	for _, t := range c.Tools {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}
	return false
}

func (u *UI) pickRows() []pickRow {
	var rows []pickRow
	q := string(u.nFilter)
	var favs, rest []int
	for i, c := range u.cat {
		if !catMatches(c, q) {
			continue
		}
		if c.Favourite {
			favs = append(favs, i)
		} else {
			rest = append(rest, i)
		}
	}
	if len(favs) > 0 {
		rows = append(rows, pickRow{header: "★ Favourites", img: -1})
		for _, i := range favs {
			rows = append(rows, pickRow{img: i})
		}
	}
	head := "All approved images"
	if q != "" {
		head = "Matches"
	}
	if len(rest) > 0 || len(favs) == 0 {
		rows = append(rows, pickRow{header: head, img: -1})
	}
	for _, i := range rest {
		rows = append(rows, pickRow{img: i})
	}
	if u.ov != nil && u.ov.User.Has("image:custom") && !u.catMode {
		rows = append(rows, pickRow{img: -2})
	}
	return rows
}

func (u *UI) startNew() {
	u.refresh()
	if u.atLimit() {
		u.apiError("", fakeErr("limit"))
		return
	}
	if u.ov != nil && u.ov.Home.Full {
		u.errorDialog("Your home is full", "Free up space in your home directory before starting a new session.")
		return
	}
	u.catMode = false
	u.openPicker("new")
}

func (u *UI) openCatalogue() {
	u.catMode = true
	u.openPicker("catalogue")
}

func (u *UI) openPicker(view string) {
	u.loadCatalogue()
	if u.view != "new" && u.view != "catalogue" && u.view != "name" && u.view != "custom" {
		u.prevView = u.view
	}
	u.view = view
	u.nFocus = 0
	u.nFilter, u.nFiltering, u.nScroll = nil, false, 0
	u.firstMatch()
}

// firstMatch selects the first image row (after a new search or when the picker opens).
func (u *UI) firstMatch() {
	u.nImg = -1
	for _, r := range u.pickRows() {
		if r.img != -1 {
			u.nImg = r.img
			break
		}
	}
	u.nScroll = 0
	u.defaultTag()
}

func (u *UI) defaultTag() {
	u.nTag = 0
	if u.nImg < 0 || u.nImg >= len(u.cat) {
		return
	}
	for i, t := range u.cat[u.nImg].Tags {
		if t.Tag == "latest" && !t.EndOfLife {
			u.nTag = i
			return
		}
	}
	for i, t := range u.cat[u.nImg].Tags {
		if !t.EndOfLife {
			u.nTag = i
			return
		}
	}
}

func (u *UI) drawPicker(s *tui.Screen) {
	if u.catMode {
		s.Put(2, 1, "Approved images", "b")
	} else if u.ov != nil {
		s.Put(2, 1, fmt.Sprintf("Session %d of %d: pick an image, then a tag", u.ov.Limits.Active+1, u.ov.Limits.MaxSessions), "b")
	}
	lw := 24
	bh := u.h - 6
	leftStyle, rightStyle := "frame", "pane"
	if u.nFocus == 1 {
		leftStyle, rightStyle = "pane", "frame"
	}
	rows := u.pickRows()
	shown := 0
	for _, r := range rows {
		if r.img >= 0 {
			shown++
		}
	}
	boxTitle := "Images"
	if len(u.nFilter) > 0 {
		boxTitle = fmt.Sprintf("Images %d/%d", shown, len(u.cat))
	}
	s.Box(1, 2, lw, bh, leftStyle, boxTitle, map[bool]string{true: "title", false: "dim"}[u.nFocus == 0])
	switch {
	case u.nFiltering:
		s.Put(3, 3, "/ ", "acc")
		s.Put(5, 3, tui.Pad(tui.Trunc(string(u.nFilter), lw-8), lw-8), "input")
		u.cursorPos = [2]int{5 + len([]rune(tui.Trunc(string(u.nFilter), lw-8))), 3}
	case len(u.nFilter) > 0:
		s.Put(3, 3, tui.Trunc("/ "+string(u.nFilter), lw-4), "acc")
	default:
		s.Put(3, 3, "/ search", "dim")
	}
	// Scroll the list so the selected image stays visible.
	avail := bh - 3
	selRow := 0
	for i, r := range rows {
		if r.img == u.nImg && r.img != -1 {
			selRow = i
		}
	}
	if selRow < u.nScroll {
		u.nScroll = selRow
		if selRow > 0 && rows[selRow-1].img == -1 {
			u.nScroll = selRow - 1
		}
	}
	if selRow >= u.nScroll+avail {
		u.nScroll = selRow - avail + 1
	}
	if u.nScroll > len(rows)-1 {
		u.nScroll = 0
	}
	y := 4
	if shown == 0 && len(u.nFilter) > 0 {
		s.Put(3, y+1, tui.Trunc("No images match.", lw-4), "dim")
	}
	for _, r := range rows[u.nScroll:] {
		if y >= 2+bh-1 {
			break
		}
		switch {
		case r.img == -1:
			s.Put(3, y, r.header, "dim")
		case r.img == -2:
			st, mark := "n", "  "
			if u.nImg == -2 {
				mark = "▶ "
				st = map[bool]string{true: "sel", false: "psel"}[u.nFocus == 0]
			}
			s.Put(3, y, tui.Pad(mark+"Custom image path…", lw-4), st)
		default:
			c := u.cat[r.img]
			label := "  " + c.Name
			if c.Favourite {
				label = "★ " + c.Name
			}
			st, mark := "n", "  "
			if r.img == u.nImg {
				mark = "▶ "
				st = map[bool]string{true: "sel", false: "psel"}[u.nFocus == 0]
			}
			s.Put(3, y, tui.Pad(mark+label, lw-4), st)
		}
		y++
	}
	rx := 1 + lw
	rw := u.w - rx - 1
	title := "tags"
	if u.nImg >= 0 && u.nImg < len(u.cat) {
		title = u.cat[u.nImg].Name + " · tags"
	} else if u.nImg == -2 {
		title = "custom image"
	}
	s.Box(rx, 2, rw, bh, rightStyle, title, map[bool]string{true: "title", false: "dim"}[u.nFocus == 1])
	y = 3
	if u.nImg == -2 {
		for _, l := range tui.Wrap("Start any image from an approved registry, for example registry:5000/airlock/base:1.1. You have the image:custom permission.", rw-4) {
			s.Put(rx+2, y, l, "n")
			y++
		}
	} else if u.nImg >= 0 && u.nImg < len(u.cat) {
		c := u.cat[u.nImg]
		for i, t := range c.Tags {
			mark := "  "
			st := "n"
			if i == u.nTag && u.nFocus == 1 {
				mark, st = "▶ ", "sel"
			}
			info := ""
			switch {
			case t.EndOfLife:
				info = "✗ end of life " + t.EOL
				st = "dim"
			case t.Deprecated && t.EOL != "":
				info = "! deprecated, EOL " + t.EOL
			case t.Deprecated:
				info = "! deprecated"
			case t.Version != "" && t.Tag != t.Version:
				info = "= " + t.Version
				if t.PublishedAt != nil {
					info += ", published " + agoPhrase(time.Since(*t.PublishedAt))
				}
			case t.PublishedAt != nil:
				info = "published " + agoPhrase(time.Since(*t.PublishedAt))
			}
			line := mark + tui.Pad(t.Tag, 9) + info
			s.Put(rx+2, y, tui.Pad(line, rw-4), st)
			if strings.HasPrefix(info, "!") && st != "sel" {
				s.Put(rx+2+2+9, y, info, "warn")
			}
			y++
		}
		y++
		desc := c.Description
		if len(c.Tools) > 0 {
			desc += "\nTools: " + strings.Join(c.Tools, ", ")
		}
		for _, l := range tui.Wrap(desc, rw-4) {
			if y >= 2+bh-3 {
				break
			}
			s.Put(rx+2, y, l, "n")
			y++
		}
		y++
		hint := "latest is preselected: ⏎ twice starts it."
		if u.nFocus == 1 && u.nTag < len(c.Tags) && c.Tags[u.nTag].Tag == "latest" {
			hint = "Moving tag: a restart can offer a newer version."
		} else if u.nFocus == 1 {
			hint = "Pinned tag: stays on this version."
		}
		if y < 2+bh-1 {
			s.Put(rx+2, y, hint, "dim")
		}
	}
	ly := u.h - 4
	if u.nFocus == 0 && u.nFiltering {
		u.legend(s, ly, "[Enter] Done", "[↑↓] Images", "[Esc] Clear search")
	} else if u.nFocus == 0 {
		esc := "[Esc] Back"
		if len(u.nFilter) > 0 {
			esc = "[Esc] Clear search"
		}
		u.legend(s, ly, "[Enter] Tags", "[/] Search", "[f] ★ Favourite", esc)
	} else {
		u.legend(s, ly, "[Enter] "+map[bool]string{true: "New session", false: "Continue"}[u.catMode], "[↑↓] Tag", "[Esc] Images")
	}
	if u.flash != "" {
		s.Put(3, ly+1, tui.Trunc(u.flash, u.w-6), map[bool]string{true: "warn", false: "ok"}[u.fwarn])
	}
}

func (u *UI) keyPicker(k tui.Key) {
	rows := u.pickRows()
	var sel []int
	for _, r := range rows {
		if r.img != -1 {
			sel = append(sel, r.img)
		}
	}
	pos := 0
	for i, v := range sel {
		if v == u.nImg {
			pos = i
		}
	}
	if u.nFocus == 0 && u.nFiltering {
		switch k.Type {
		case tui.KEsc:
			u.nFilter, u.nFiltering = nil, false
			u.firstMatch()
		case tui.KEnter, tui.KDown, tui.KUp, tui.KTab:
			u.nFiltering = false
		default:
			if buf, ok := editField(u.nFilter, k, 40, func(r rune) bool { return r >= ' ' }); ok {
				u.nFilter = buf
				u.firstMatch()
			}
		}
		return
	}
	if u.nFocus == 0 {
		switch {
		case k.Type == tui.KRune && (k.Rune == '/' || isSearchStart(k.Rune)):
			u.nFiltering = true
			if k.Rune != '/' {
				u.nFilter = append(u.nFilter, k.Rune)
				u.firstMatch()
			}
		case k.Type == tui.KEsc && len(u.nFilter) > 0:
			u.nFilter = nil
			u.firstMatch()
		case k.Type == tui.KUp || (k.Type == tui.KRune && k.Rune == 'k'):
			if pos > 0 {
				u.nImg = sel[pos-1]
				u.defaultTag()
			}
		case k.Type == tui.KDown || (k.Type == tui.KRune && k.Rune == 'j'):
			if pos < len(sel)-1 {
				u.nImg = sel[pos+1]
				u.defaultTag()
			}
		case k.Type == tui.KEnter || k.Type == tui.KRight:
			if u.nImg == -2 {
				u.nCustom = nil
				u.view = "custom"
				return
			}
			if u.nImg >= 0 && u.nImg < len(u.cat) {
				u.nFocus = 1
			}
		case k.Type == tui.KRune && (k.Rune == 'f' || k.Rune == 'F'):
			if u.nImg >= 0 && u.nImg < len(u.cat) {
				c := u.cat[u.nImg]
				method := "PUT"
				if c.Favourite {
					method = "DELETE"
				}
				if err := u.call(method, "/v1/favourites/"+url.PathEscape(c.Name), nil, nil); err == nil {
					name := c.Name
					u.loadCatalogue()
					for i, cc := range u.cat {
						if cc.Name == name {
							u.nImg = i
						}
					}
					u.refresh()
				}
			}
		case k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q'):
			u.back()
		}
		return
	}
	c := u.cat[u.nImg]
	switch {
	case k.Type == tui.KUp || (k.Type == tui.KRune && k.Rune == 'k'):
		for i := u.nTag - 1; i >= 0; i-- {
			if !c.Tags[i].EndOfLife {
				u.nTag = i
				break
			}
		}
	case k.Type == tui.KDown || (k.Type == tui.KRune && k.Rune == 'j'):
		for i := u.nTag + 1; i < len(c.Tags); i++ {
			if !c.Tags[i].EndOfLife {
				u.nTag = i
				break
			}
		}
	case k.Type == tui.KEnter:
		if u.nTag < len(c.Tags) && !c.Tags[u.nTag].EndOfLife {
			if u.catMode {
				u.refresh()
				if u.atLimit() {
					u.apiError("", fakeErr("limit"))
					return
				}
			}
			u.nImage, u.nTagS, u.nName = c.Name, c.Tags[u.nTag].Tag, nil
			u.view = "name"
		}
	case k.Type == tui.KEsc || k.Type == tui.KLeft || (k.Type == tui.KRune && k.Rune == 'q'):
		u.nFocus = 0
	}
}

// isSearchStart: typing a letter or digit that is not a picker hotkey (j k f q) starts the search.
func isSearchStart(r rune) bool {
	if strings.ContainsRune("jkfFq", r) {
		return false
	}
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-'
}

func (u *UI) back() {
	u.flash = ""
	if u.prevView == "" || u.prevView == u.view {
		u.view = "intro"
	} else {
		u.view = u.prevView
	}
	u.sel = 0
	if u.view == "sessions" {
		u.goSessions()
	}
}

// ---------------------------------------------------------------- name + custom + starting

func (u *UI) drawName(s *tui.Screen) {
	s.Put(2, 2, "Name it (optional)", "b")
	s.Put(4, 4, "Image:   "+u.nImage+":"+u.nTagS, "n")
	if u.ov != nil {
		s.Put(4, 5, fmt.Sprintf("Number:  #%d   (%d of %d sessions)", u.nextNumber(), u.ov.Limits.Active+1, u.ov.Limits.MaxSessions), "n")
		s.Put(4, 6, fmt.Sprintf("Disk:    home ~ (%s / %s), mounted at /home/%s", gib(u.ov.Home.UsedBytes), gibQuota(u.ov.Home.QuotaBytes), u.actor.User), "n")
		s.Put(4, 7, fmt.Sprintf("Limits:  %g CPU · %s RAM", u.ov.Limits.CPUs, gibQuota(int64(u.ov.Limits.MemoryMiB)<<20)), "n")
	}
	s.Put(4, 9, "Name:    [", "n")
	field := string(u.nName)
	s.Put(14, 9, tui.Pad(field, 22), "input")
	s.Put(36, 9, "]", "n")
	u.cursorPos = [2]int{14 + len([]rune(field)), 9}
	s.Put(13, 10, "letters, digits, - _ .   Leave empty to skip.", "dim")
	if u.flash != "" {
		s.Put(4, 12, tui.Trunc(u.flash, u.w-8), "warn")
	}
	s.HLine(2, u.h-6, u.w-4, "dim")
	u.legend(s, u.h-4, "[Enter] Start session", "[Esc] Back")
}

func (u *UI) nextNumber() int {
	used := map[int]bool{}
	if u.ov != nil {
		for _, s := range u.ov.Sessions {
			used[s.Number] = true
		}
	}
	for i := 1; ; i++ {
		if !used[i] {
			return i
		}
	}
}

func editField(buf []rune, k tui.Key, max int, allow func(rune) bool) ([]rune, bool) {
	switch k.Type {
	case tui.KBackspace:
		if len(buf) > 0 {
			buf = buf[:len(buf)-1]
		}
		return buf, true
	case tui.KCtrl:
		if k.Rune == 'u' {
			return nil, true
		}
	case tui.KRune:
		if k.Rune != 0 && len(buf) < max && allow(k.Rune) {
			return append(buf, k.Rune), true
		}
		return buf, true
	case tui.KPaste:
		for _, r := range strings.TrimSpace(k.Text) {
			if len(buf) < max && allow(r) {
				buf = append(buf, r)
			}
		}
		return buf, true
	}
	return buf, false
}

func nameRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'
}

func (u *UI) keyName(k tui.Key) {
	switch k.Type {
	case tui.KEsc:
		u.flash = ""
		if strings.Contains(u.nImage, "/") {
			u.view = "custom"
		} else {
			u.view = map[bool]string{true: "catalogue", false: "new"}[u.catMode]
		}
		return
	case tui.KEnter:
		var out api.Session
		err := u.call("POST", "/v1/sessions", api.CreateSessionRequest{Image: u.nImage, Tag: u.nTagS, Name: string(u.nName)}, &out)
		if err != nil {
			if coreErrCode(err) == "bad_name" {
				u.setFlash(err.Error(), true)
				return
			}
			u.apiError("Can't start a new session", err)
			return
		}
		u.flash = ""
		u.stN, u.stSess, u.stNew = out.Number, &out, true
		u.view = "starting"
		return
	}
	u.nName, _ = editField(u.nName, k, 32, nameRune)
}

func (u *UI) drawCustom(s *tui.Screen) {
	s.Put(2, 2, "Custom image path", "b")
	s.Put(4, 4, "Image:   [", "n")
	field := string(u.nCustom)
	vis := field
	if len([]rune(vis)) > u.w-20 {
		vis = "…" + string([]rune(vis)[len([]rune(vis))-(u.w-21):])
	}
	s.Put(14, 4, tui.Pad(vis, u.w-20), "input")
	u.cursorPos = [2]int{14 + len([]rune(vis)), 4}
	s.Put(13, 5, "repository[:tag] in an approved registry, e.g. registry:5000/airlock/base:1.1", "dim")
	s.HLine(2, u.h-6, u.w-4, "dim")
	u.legend(s, u.h-4, "[Enter] Continue", "[Esc] Back")
}

func (u *UI) keyCustom(k tui.Key) {
	switch k.Type {
	case tui.KEsc:
		u.view = "new"
		return
	case tui.KEnter:
		ref := strings.TrimSpace(string(u.nCustom))
		if ref == "" {
			return
		}
		repo, tag := ref, "latest"
		if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
			repo, tag = ref[:i], ref[i+1:]
		}
		u.nImage, u.nTagS, u.nName = repo, tag, nil
		u.view = "name"
		return
	}
	u.nCustom, _ = editField(u.nCustom, k, 200, func(r rune) bool { return r > ' ' && r < 0x7f })
}

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (u *UI) pollStarting() {
	var s api.Session
	if err := u.call("GET", fmt.Sprintf("/v1/sessions/%d", u.stN), nil, &s); err != nil {
		return
	}
	u.stSess = &s
	if s.State == api.StateRunning {
		u.refresh()
		u.attachTo(s.Number)
	}
}

func (u *UI) drawStarting(s *tui.Screen) {
	ss := u.stSess
	if ss == nil {
		return
	}
	title := fmt.Sprintf("Starting #%d %s", ss.Number, ss.Ref)
	if ss.Name != "" {
		title += " (" + ss.Name + ")"
	}
	s.Put(2, 2, title, "b")
	y := 4
	failed := ss.State == api.StateEnded
	for _, st := range ss.Steps {
		icon, is := "·", "dim"
		right, rs := "", "dim"
		switch st.Status {
		case "done":
			icon, is, right, rs = "✓", "ok", "done", "dim"
		case "running":
			icon, is = spinner[u.spin%len(spinner)], "acc"
			if st.Total > 0 {
				fill := int(float64(st.Current) / float64(st.Total) * 12)
				right = strings.Repeat("█", fill) + strings.Repeat("░", 12-fill) + fmt.Sprintf(" %d/%d MB", st.Current>>20, st.Total>>20)
				rs = "acc"
			}
		case "failed":
			icon, is, right, rs = "✗", "err", "FAILED", "err"
		}
		s.Put(4, y, icon, is)
		s.Put(6, y, tui.Trunc(st.Name, u.w-34), map[bool]string{true: "n", false: "dim"}[st.Status != "pending"])
		if right != "" {
			s.PutRight(u.w-4, y, right, rs)
		}
		y++
	}
	y++
	if failed {
		for _, l := range tui.Wrap(ss.Error+" Reference: "+ss.ErrorRef, u.w-10) {
			s.Put(4, y, l, "warn")
			y++
		}
		u.legend(s, u.h-4, "[R] Retry", "[Esc] Back to menu")
		return
	}
	s.Put(4, y, "You'll be attached as soon as it's ready.", "dim")
	u.legend(s, u.h-4, "[Esc] Cancel")
}

func (u *UI) keyStarting(k tui.Key) {
	ss := u.stSess
	if ss == nil {
		u.view = "intro"
		return
	}
	failed := ss.State == api.StateEnded
	switch {
	case failed && k.Type == tui.KRune && (k.Rune == 'r' || k.Rune == 'R'):
		t := true
		u.relaunch(ss, &t, false)
	case k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q'):
		if !failed {
			_ = u.call("POST", fmt.Sprintf("/v1/sessions/%d/stop", ss.Number), nil, nil)
		}
		if u.stNew {
			_ = u.call("POST", fmt.Sprintf("/v1/sessions/%d/remove", ss.Number), nil, nil)
		}
		u.refresh()
		u.view, u.sel = "intro", 0
	}
}

// ---------------------------------------------------------------- dispatch

func (u *UI) handleKey(k tui.Key) {
	if u.w < 60 || u.h < 18 {
		if k.Type == tui.KRune && k.Rune == 'q' {
			u.quit = true
		}
		return
	}
	if k.Type == tui.KCtrl && k.Rune == 'c' && u.view == "intro" && u.dlg == nil {
		return
	}
	if u.dlg != nil {
		if u.dlg.keys(k) {
			u.dlg = nil
		}
		return
	}
	switch u.view {
	case "intro":
		u.keyIntro(k)
	case "sessions":
		u.keySessions(k)
	case "new", "catalogue":
		u.keyPicker(k)
	case "name":
		u.keyName(k)
	case "custom":
		u.keyCustom(k)
	case "starting":
		u.keyStarting(k)
	case "options":
		u.keyOptions(k)
	case "help":
		u.keyHelp(k)
	}
}
