package sshgw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"airlock/internal/api"
	"airlock/internal/coreclient"
	"airlock/internal/prefix"
	"airlock/internal/sshkeys"
	"airlock/internal/tui"
	"airlock/internal/ws"
)

func coreErrCode(err error) string { return coreclient.Code(err) }

func coreErrDetails(err error) map[string]any {
	var ae *coreclient.APIError
	if errors.As(err, &ae) && ae.Body.Details != nil {
		return ae.Body.Details
	}
	return map[string]any{}
}

func fakeErr(code string) error {
	return &coreclient.APIError{Status: 409, Body: api.Error{Code: code, Error: code}}
}

// ---------------------------------------------------------------- options

var optCats = []string{"Appearance", "Detach key", "SSH keys", "Limits & policy", "About"}

func (u *UI) openOptions() {
	u.prevView = u.view
	if u.prevView == "options" {
		u.prevView = "intro"
	}
	u.view = "options"
	u.optCat, u.optSel, u.optFocus, u.keyStage = 0, 0, 0, 0
	p := u.prefs()
	u.origTheme, u.origAccent = p.Theme, p.Accent
	u.loadKeys()
}

func (u *UI) setPrefs(p api.Prefs) {
	var out api.Prefs
	if err := u.call("PUT", "/v1/prefs", p, &out); err != nil {
		u.setFlash(err.Error(), true)
		return
	}
	if u.ov != nil {
		u.ov.Prefs = out
	}
}

func (u *UI) drawOptions(s *tui.Screen) {
	s.Put(2, 1, "Your personal settings, saved for your account (SSH and web).", "dim")
	lw := 24
	bh := u.h - 6
	ls, rs := "frame", "pane"
	if u.optFocus == 1 {
		ls, rs = "pane", "frame"
	}
	s.Box(1, 2, lw, bh, ls, "Options", map[bool]string{true: "title", false: "dim"}[u.optFocus == 0])
	for i, c := range optCats {
		st, mark := "n", "  "
		if i == u.optCat {
			mark = "▶ "
			st = map[bool]string{true: "sel", false: "psel"}[u.optFocus == 0]
		}
		s.Put(3, 3+i, tui.Pad(mark+c, lw-4), st)
	}
	rx := 1 + lw
	rw := u.w - rx - 1
	s.Box(rx, 2, rw, bh, rs, optCats[u.optCat], map[bool]string{true: "title", false: "dim"}[u.optFocus == 1])
	cx, cy := rx+2, 3
	cw := rw - 4
	ly := u.h - 4
	switch u.optCat {
	case 0:
		u.drawAppearance(s, cx, cy, cw)
		changed := u.prefs().Theme != u.origTheme || u.prefs().Accent != u.origAccent
		revert := ""
		if changed {
			revert = "[R] Revert"
		}
		if u.optFocus == 0 {
			u.legend(s, ly, "[Enter] Change", "[↑↓] Category", "[Esc] Back")
		} else {
			u.legend(s, ly, "[↑↓] Move", "[Enter] Apply", revert, "[Esc] Back")
		}
	case 1:
		pf := u.prefixChoice()
		lines := tui.Wrap("Inside a session press the prefix, then q to detach. Prefix twice sends it to the program. Now: "+pf.Name+" q.", cw)
		for _, l := range lines {
			s.Put(cx, cy, l, "n")
			cy++
		}
		cy++
		for i, c := range prefix.Choices {
			mark := "  "
			st := "n"
			if u.optFocus == 1 && i == u.optSel {
				mark, st = "▶ ", "sel"
			}
			radio := "( )"
			if c.ID == pf.ID {
				radio = "(•)"
			}
			if !c.Allowed {
				radio = " - "
				if st == "n" {
					st = "dim"
				}
			}
			s.Put(cx, cy, tui.Pad(mark+radio+" "+tui.Pad(c.Name, 7)+" "+c.Note, cw), st)
			cy++
		}
		if u.optFocus == 0 {
			u.legend(s, ly, "[Enter] Change", "[Esc] Back")
		} else {
			u.legend(s, ly, "[Enter] Use this key", "[Esc] Back")
		}
	case 2:
		u.drawKeys(s, cx, cy, cw, ly)
	case 3:
		if u.ov != nil {
			o := u.ov
			rows := [][2]string{
				{"Sessions", fmt.Sprintf("%d of %d in use (ended sessions don't count)", o.Limits.Active, o.Limits.MaxSessions)},
				{"Idle policy", o.Policy.Text},
				{"Retention", "ended sessions are removed after " + durText(o.Policy.RetentionSec)},
				{"Home quota", fmt.Sprintf("%s used of %s (soft quota)", gib(o.Home.UsedBytes)+" GiB", gibQuota(o.Home.QuotaBytes))},
				{"Per session", fmt.Sprintf("%g CPU · %s RAM", o.Limits.CPUs, gibQuota(int64(o.Limits.MemoryMiB)<<20))},
				{"SSH keys", fmt.Sprintf("up to %d", o.Limits.MaxKeys)},
			}
			for _, r := range rows {
				s.Put(cx, cy, tui.Pad(r[0], 13), "dim")
				s.Put(cx+13, cy, tui.Trunc(r[1], cw-13), "n")
				cy++
			}
			cy++
			for _, l := range tui.Wrap("Read only. Ask an Airlock admin if you need more.", cw) {
				s.Put(cx, cy, l, "dim")
				cy++
			}
		}
		u.legend(s, ly, "[Esc] Back")
	case 4:
		srv := "airlock"
		ver := ""
		if u.ov != nil {
			srv, ver = u.ov.ServerName, u.ov.Version
		}
		rows := [][2]string{{"Server", srv}, {"Version", ver}, {"User", u.actor.User}, {"Source", u.actor.IP},
			{"Client", u.actor.Client}, {"Terminal", fmt.Sprintf("%s, %dx%d", u.term, u.w, u.h)}}
		for _, r := range rows {
			s.Put(cx, cy, tui.Pad(r[0], 10), "dim")
			s.Put(cx+10, cy, tui.Trunc(r[1], cw-10), "n")
			cy++
		}
		u.legend(s, ly, "[Esc] Back")
	}
	if u.flash != "" {
		s.Put(3, ly+1, tui.Trunc(u.flash, u.w-6), map[bool]string{true: "warn", false: "ok"}[u.fwarn])
	}
}

func durText(sec int) string {
	d := time.Duration(sec) * time.Second
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
	return ago(d)
}

func (u *UI) appearanceRows() [][2]string {
	var rows [][2]string
	for _, t := range tui.Themes {
		rows = append(rows, [2]string{"theme", t.Name})
	}
	rows = append(rows, [2]string{"accent", "rich"}, [2]string{"accent", "muted"})
	return rows
}

func (u *UI) drawAppearance(s *tui.Screen, x, y, w int) {
	p := u.prefs()
	s.Put(x, y, "Theme", "b")
	y++
	rows := u.appearanceRows()
	for i, r := range rows {
		if i == len(tui.Themes) {
			y++
			s.Put(x, y, "Accents", "b")
			y++
		}
		active := (r[0] == "theme" && r[1] == p.Theme) || (r[0] == "accent" && r[1] == p.Accent)
		radio := "( )"
		if active {
			radio = "(•)"
		}
		label, desc := "", ""
		if r[0] == "theme" {
			t := tui.ThemeByName(r[1])
			label, desc = t.Label, t.Desc
		} else if r[1] == "rich" {
			label, desc = "Rich", "coloured bars and frames"
		} else {
			label, desc = "Muted", "colour on keys and states"
		}
		mark, st := "  ", "n"
		if u.optFocus == 1 && i == u.optSel {
			mark, st = "▶ ", "sel"
		}
		s.Put(x, y, tui.Pad(mark+radio+" "+tui.Pad(label, 11)+" "+desc, w), st)
		y++
	}
	y++
	if y < u.h-6 {
		x2 := s.Put(x, y, "Sample  ", "n")
		x2 = s.Put(x2, y, "● running", "ok")
		x2 = s.Put(x2, y, "  ", "n")
		x2 = s.Put(x2, y, "! 25m left", "warn")
		x2 = s.Put(x2, y, "  ", "n")
		x2 = s.Put(x2, y, "✗ failed", "err")
		x2 = s.Put(x2, y, "  ", "n")
		s.Put(x2, y, "[N]", "key")
		s.Put(x+9, y+1, "▶ selected row ", "sel")
		s.Put(x+26, y+1, " bar ", "bar")
	}
}

func (u *UI) drawKeys(s *tui.Screen, x, y, w, ly int) {
	if u.keys == nil {
		u.loadKeys()
	}
	k := u.keys
	if k == nil {
		s.Put(x, y, "Can't load your keys right now.", "warn")
		return
	}
	switch u.keyStage {
	case 1, 2:
		s.Put(x, y, "New key", "b")
		y += 2
		if u.keyStage == 1 {
			for _, l := range tui.Wrap("Paste your public key as one line (for example the output of cat ~/.ssh/id_ed25519.pub):", w) {
				s.Put(x, y, l, "n")
				y++
			}
			y++
			val := string(u.keyInput)
			vis := val
			if len([]rune(vis)) > w-2 {
				vis = "…" + string([]rune(vis)[len([]rune(vis))-(w-3):])
			}
			s.Put(x, y, tui.Pad(vis, w), "input")
			u.cursorPos = [2]int{x + len([]rune(vis)), y}
			y += 2
			if u.keyErr != "" {
				for _, l := range tui.Wrap(u.keyErr, w) {
					s.Put(x, y, l, "err")
					y++
				}
			}
			u.legend(s, ly, "[Enter] Check key", "[Esc] Cancel")
		} else {
			pk := u.keyParsed
			s.Put(x, y, tui.Pad("Type", 13)+pk.Type, "n")
			s.Put(x, y+1, tui.Pad("Fingerprint", 13)+tui.Trunc(pk.Fingerprint, w-13), "n")
			y += 3
			s.Put(x, y, "Title (pre-filled from the key comment):", "n")
			y++
			val := string(u.keyInput)
			s.Put(x, y, tui.Pad(val, min(w, 66)), "input")
			u.cursorPos = [2]int{x + len([]rune(val)), y}
			y += 2
			if u.keyErr != "" {
				s.Put(x, y, tui.Trunc(u.keyErr, w), "err")
			}
			u.legend(s, ly, "[Enter] Add key", "[Esc] Back")
		}
		return
	}
	s.Put(x, y, fmt.Sprintf("SSH keys (%d/%d)", len(k.Keys), k.Max), "b")
	y++
	if len(k.Keys) == 0 {
		y++
		s.Put(x, y, "No SSH keys yet.", "n")
		y++
		for _, l := range tui.Wrap("Find your public key with: cat ~/.ssh/id_ed25519.pub — then press N and paste it.", w) {
			s.Put(x, y, l, "dim")
			y++
		}
	}
	if u.optSel >= len(k.Keys) {
		u.optSel = max(0, len(k.Keys)-1)
	}
	for i, key := range k.Keys {
		mark, st := "  ", "n"
		if u.optFocus == 1 && i == u.optSel {
			mark, st = "▶ ", "sel"
		}
		fp := key.Fingerprint
		if len(fp) > 17 {
			fp = fp[:13] + "…" + fp[len(fp)-2:]
		}
		s.Put(x, y, tui.Pad(mark+tui.Pad(key.Title, 18)+" "+tui.Pad(key.Label, 10)+" "+fp, w), st)
		y++
	}
	if len(k.Keys) > 0 && u.optSel < len(k.Keys) {
		key := k.Keys[u.optSel]
		y++
		last := "never"
		if key.LastUsedAt != nil {
			last = key.LastUsedAt.Local().Format("2006-01-02 15:04")
			if key.LastUsedIP != "" {
				last += " from " + key.LastUsedIP
			}
		}
		for _, r := range [][2]string{{"Title", key.Title}, {"Type", key.Type}, {"Fingerprint", key.Fingerprint},
			{"Added", key.CreatedAt.Local().Format("2006-01-02")}, {"Last used", last}} {
			if y >= ly-1 {
				break
			}
			s.Put(x, y, tui.Pad(r[0], 12), "dim")
			s.Put(x+12, y, tui.Trunc(r[1], w-12), "n")
			y++
		}
	}
	newLabel := "[N] New key"
	if len(k.Keys) >= k.Max {
		newLabel = fmt.Sprintf("Key limit reached (%d/%d)", len(k.Keys), k.Max)
	}
	if u.optFocus == 0 {
		u.legend(s, ly, "[Enter] Manage keys", "[Esc] Back")
	} else {
		u.legend(s, ly, newLabel, "[D] Delete", "[Esc] Back")
	}
}

func (u *UI) keyOptions(k tui.Key) {
	if u.optFocus == 0 {
		switch {
		case k.Type == tui.KUp || (k.Type == tui.KRune && k.Rune == 'k'):
			if u.optCat > 0 {
				u.optCat--
			}
		case k.Type == tui.KDown || (k.Type == tui.KRune && k.Rune == 'j'):
			if u.optCat < len(optCats)-1 {
				u.optCat++
			}
		case k.Type == tui.KEnter || k.Type == tui.KRight:
			if u.optCat <= 2 {
				u.optFocus, u.optSel = 1, 0
				if u.optCat == 2 {
					u.loadKeys()
				}
			}
		case k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q'):
			u.flash = ""
			u.back()
		}
		return
	}
	switch u.optCat {
	case 0:
		rows := u.appearanceRows()
		switch {
		case k.Type == tui.KUp || (k.Type == tui.KRune && k.Rune == 'k'):
			if u.optSel > 0 {
				u.optSel--
			}
		case k.Type == tui.KDown || (k.Type == tui.KRune && k.Rune == 'j'):
			if u.optSel < len(rows)-1 {
				u.optSel++
			}
		case k.Type == tui.KEnter:
			r := rows[u.optSel]
			if r[0] == "theme" {
				u.setPrefs(api.Prefs{Theme: r[1]})
			} else {
				u.setPrefs(api.Prefs{Accent: r[1]})
			}
		case k.Type == tui.KRune && (k.Rune == 'r' || k.Rune == 'R'):
			u.setPrefs(api.Prefs{Theme: u.origTheme, Accent: u.origAccent})
		case k.Type == tui.KEsc || k.Type == tui.KLeft || (k.Type == tui.KRune && k.Rune == 'q'):
			u.optFocus = 0
		}
	case 1:
		switch {
		case k.Type == tui.KUp || (k.Type == tui.KRune && k.Rune == 'k'):
			if u.optSel > 0 {
				u.optSel--
			}
		case k.Type == tui.KDown || (k.Type == tui.KRune && k.Rune == 'j'):
			if u.optSel < len(prefix.Choices)-1 {
				u.optSel++
			}
		case k.Type == tui.KEnter:
			c := prefix.Choices[u.optSel]
			if !c.Allowed {
				u.setFlash(c.Name+" is "+c.Note+".", true)
				return
			}
			u.setPrefs(api.Prefs{Prefix: c.ID})
			u.setFlash("Detach is now "+c.Name+" q.", false)
		case k.Type == tui.KEsc || k.Type == tui.KLeft || (k.Type == tui.KRune && k.Rune == 'q'):
			u.optFocus, u.flash = 0, ""
		}
	case 2:
		u.keySSHKeys(k)
	}
}

func (u *UI) keySSHKeys(k tui.Key) {
	switch u.keyStage {
	case 1:
		switch k.Type {
		case tui.KEsc:
			u.keyStage, u.keyErr = 0, ""
		case tui.KEnter:
			line := strings.TrimSpace(string(u.keyInput))
			pk, err := sshkeys.Parse(line)
			if err != nil {
				u.keyErr = err.Error()
				return
			}
			u.keyParsed, u.keyErr = pk, ""
			u.keyInput = []rune(sshkeys.DefaultTitle(pk.Comment))
			u.keyStage = 2
		case tui.KPaste:
			u.keyInput = []rune(strings.TrimSpace(strings.ReplaceAll(k.Text, "\r", "")))
			u.keyErr = ""
			if sshkeys.LooksPrivate(k.Text) {
				u.keyInput = nil
				u.keyErr = sshkeys.PrivateKeyMsg
			}
		default:
			u.keyInput, _ = editField(u.keyInput, k, 16384, func(r rune) bool { return r >= ' ' })
		}
	case 2:
		switch k.Type {
		case tui.KEsc:
			u.keyStage, u.keyErr = 1, ""
			u.keyInput = []rune(u.keyParsed.Canonical + " " + u.keyParsed.Comment)
		case tui.KEnter:
			title, err := sshkeys.CleanTitle(string(u.keyInput))
			if err != nil {
				u.keyErr = err.Error()
				return
			}
			var out api.SSHKey
			if err := u.call("POST", "/v1/keys", api.AddKeyRequest{Key: u.keyParsed.Canonical + " " + u.keyParsed.Comment, Title: title}, &out); err != nil {
				u.keyErr = err.Error()
				return
			}
			u.keyStage, u.keyErr, u.keyInput = 0, "", nil
			u.loadKeys()
			u.setFlash("Key added: "+out.Fingerprint, false)
		default:
			u.keyInput, _ = editField(u.keyInput, k, 64, func(r rune) bool { return r >= ' ' })
		}
	default:
		keys := u.keys
		if keys == nil {
			return
		}
		r := k.Rune
		switch {
		case k.Type == tui.KUp || (k.Type == tui.KRune && r == 'k'):
			if u.optSel > 0 {
				u.optSel--
			}
		case k.Type == tui.KDown || (k.Type == tui.KRune && r == 'j'):
			if u.optSel < len(keys.Keys)-1 {
				u.optSel++
			}
		case k.Type == tui.KRune && (r == 'n' || r == 'N'):
			if len(keys.Keys) >= keys.Max {
				u.setFlash(fmt.Sprintf("Key limit reached (%d/%d).", len(keys.Keys), keys.Max), true)
				return
			}
			u.keyStage, u.keyInput, u.keyErr, u.flash = 1, nil, "", ""
		case k.Type == tui.KRune && (r == 'd' || r == 'D') && len(keys.Keys) > 0:
			u.confirmDeleteKey(keys.Keys[u.optSel], keys)
		case k.Type == tui.KEsc || k.Type == tui.KLeft || (k.Type == tui.KRune && r == 'q'):
			u.optFocus, u.flash = 0, ""
		}
	}
}

func (u *UI) confirmDeleteKey(key api.SSHKey, keys *api.KeysResponse) {
	lines := []string{"Title:        " + key.Title, "Fingerprint:  " + key.Fingerprint}
	if key.Fingerprint == u.loginFP {
		lines = append(lines, "", "! You're logged in with this key. This connection stays open, but the next login needs another key or your password.")
	}
	if len(keys.Keys) == 1 && !keys.HasPassword {
		lines = append(lines, "", "! This is your last way to log in over SSH. To get back in you'll need the web login or an admin.")
	}
	id := key.ID
	u.dlg = &dialog{title: "Delete this key?", warn: true, lines: lines, legend: "[Y] Delete   [N] Cancel", keys: func(k tui.Key) bool {
		switch {
		case k.Type == tui.KRune && (k.Rune == 'y' || k.Rune == 'Y'):
			if err := u.call("DELETE", fmt.Sprintf("/v1/keys/%d", id), nil, nil); err != nil {
				u.setFlash(err.Error(), true)
			} else {
				u.setFlash("Key deleted.", false)
			}
			u.loadKeys()
			u.optSel = 0
			return true
		case k.Type == tui.KEsc || (k.Type == tui.KRune && strings.ContainsRune("nNq", k.Rune)):
			return true
		}
		return false
	}}
}

// ---------------------------------------------------------------- help

var helpTopics = []string{"Getting started", "Inside a session", "Shortcuts", "Files", "Idle & limits"}

func (u *UI) helpText(i int) string {
	pf := u.prefixChoice().Name
	switch i {
	case 0:
		return "Airlock gives you a personal, disposable container from an approved image, with your persistent home directory mounted at ~.\n\nNew session: pick an image and tag; latest is preselected.\nResume: reattach to the session you used last.\n\nOnly ~ survives when a session ends. Everything else (/tmp, installed packages, processes) is reset."
	case 1:
		return pf + " q      detach; the session keeps running\n" + pf + " l      list your sessions\n" + pf + " ?      help\n" + pf + " " + pf + "  send " + pf + " to the program\n\nexit in the shell ends the attachment; the idle policy then decides when the session stops.\n\nThe prefix can be changed in Options > Detach key."
	case 2:
		return "ssh -t USER@airlock resume       attach to the last used session\nssh -t USER@airlock resume 2     attach to #2\nssh -t USER@airlock new base     new session from base:latest\nssh -t USER@airlock new base:1.0 pinned tag\nssh USER@airlock ls              list sessions\nssh USER@airlock ls --json       one JSON object per line\n\nErrors exit with 2 (3 = session limit reached)."
	case 3:
		return "Your home (~) is the only persistent storage, mounted in every session.\n\nMove files from inside a session as usual: scp, rsync, sftp or git to and from your targets.\n\nSFTP/SCP to Airlock itself is not available in v1."
	case 4:
		txt := "Sessions that are not attached are ended by the idle policy. Ended sessions keep their record so you can recreate them; home is kept."
		if u.ov != nil {
			txt += fmt.Sprintf("\n\nPolicy: %s\nSessions: %d of %d\nHome: %s of %s", u.ov.Policy.Text, u.ov.Limits.Active, u.ov.Limits.MaxSessions,
				gib(u.ov.Home.UsedBytes)+" GiB", gibQuota(u.ov.Home.QuotaBytes))
		}
		return txt
	}
	return ""
}

func (u *UI) drawHelp(s *tui.Screen) {
	lw := 24
	bh := u.h - 6
	s.Box(1, 2, lw, bh, "frame", "Help", "title")
	for i, t := range helpTopics {
		st, mark := "n", "  "
		if i == u.helpSel {
			st, mark = "sel", "▶ "
		}
		s.Put(3, 3+i, tui.Pad(mark+t, lw-4), st)
	}
	rx := 1 + lw
	rw := u.w - rx - 1
	s.Box(rx, 2, rw, bh, "pane", helpTopics[u.helpSel], "b")
	y := 3
	for _, l := range tui.Wrap(strings.ReplaceAll(u.helpText(u.helpSel), "USER", u.actor.User), rw-4) {
		if y >= 2+bh-1 {
			break
		}
		s.Put(rx+2, y, l, "n")
		y++
	}
	u.legend(s, u.h-4, "[↑↓] Topic", "[Esc] Back")
}

func (u *UI) keyHelp(k tui.Key) {
	switch {
	case k.Type == tui.KUp || (k.Type == tui.KRune && k.Rune == 'k'):
		if u.helpSel > 0 {
			u.helpSel--
		}
	case k.Type == tui.KDown || (k.Type == tui.KRune && k.Rune == 'j'):
		if u.helpSel < len(helpTopics)-1 {
			u.helpSel++
		}
	case k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q'):
		u.back()
	}
}

// ---------------------------------------------------------------- notices

// showNotice shows the ended-session notice (UX §1.2) once per session.
func (u *UI) showNotice() {
	if u.ov == nil || u.dlg != nil {
		return
	}
	for _, s := range u.ov.Sessions {
		if !s.Notice || u.noticeShown[s.Number] {
			continue
		}
		u.noticeShown[s.Number] = true
		cp := s
		at := ""
		if s.EndedAt != nil {
			at = " at " + s.EndedAt.Local().Format("15:04")
		}
		label := fmt.Sprintf("#%d %s", s.Number, s.Ref)
		if s.Name != "" {
			label += " (" + s.Name + ")"
		}
		seen := func() { _ = u.call("POST", fmt.Sprintf("/v1/sessions/%d/seen", cp.Number), nil, nil) }
		u.dlg = &dialog{title: label + " ended", warn: true, lines: []string{
			"Reason: " + s.EndedText + at + ".", "Everything outside your home directory was reset.",
		}, legend: "[Enter] Recreate   [D] Remove   [L] Later", keys: func(k tui.Key) bool {
			switch {
			case k.Type == tui.KEnter:
				seen()
				u.dlg = nil
				u.relaunch(&cp, nil, false)
				return false
			case k.Type == tui.KRune && (k.Rune == 'd' || k.Rune == 'D'):
				seen()
				_ = u.call("POST", fmt.Sprintf("/v1/sessions/%d/remove", cp.Number), nil, nil)
				u.refresh()
				return true
			case k.Type == tui.KEsc || (k.Type == tui.KRune && strings.ContainsRune("lLq", k.Rune)):
				seen()
				return true
			}
			return false
		}}
		return
	}
}

// ---------------------------------------------------------------- attach

type attachResult struct {
	kind string // detach | list | takeover | exit | ended | error | eof
	text string
}

// attachTo leaves the TUI, relays the terminal and comes back to the menu.
func (u *UI) attachTo(n int) {
	s := u.session(n)
	if s == nil {
		u.refresh()
		if s = u.session(n); s == nil {
			return
		}
	}
	u.leaveTUI()
	res := u.relay(s, true)
	if res.kind == "eof" {
		u.quit = true
		return
	}
	u.enterTUI()
	u.refresh()
	u.afterAttach(s, res)
}

func (u *UI) afterAttach(s *api.Session, res attachResult) {
	u.dlg = nil
	switch res.kind {
	case "detach":
		u.view, u.sel = "intro", 0
		pol := ""
		if u.ov != nil {
			pol = u.ov.Policy.Text
		}
		if u.ov != nil && u.ov.Policy.IdlePolicy == "stop-on-disconnect" {
			u.setFlash(fmt.Sprintf("Detached from #%d. It ends now (stop-on-disconnect).", s.Number), true)
		} else {
			u.setFlash(fmt.Sprintf("Detached from #%d. It keeps running (%s).", s.Number, pol), false)
		}
	case "list":
		u.goSessions()
		u.setFlash(fmt.Sprintf("Detached from #%d.", s.Number), false)
	case "exit":
		u.view, u.sel = "intro", 0
		u.setFlash(fmt.Sprintf("The shell in #%d exited. Resume starts a new shell in the same session.", s.Number), false)
	case "ended":
		u.view, u.sel = "intro", 0
		u.showNotice()
		if u.dlg == nil {
			u.setFlash(fmt.Sprintf("#%d ended.", s.Number), true)
		}
	case "takeover":
		u.view, u.sel = "intro", 0
		ns := u.session(s.Number)
		where, when, who := "another terminal", "", ""
		if ns != nil {
			if ns.AttachChannel == "web" {
				where = "the web"
			} else if ns.AttachChannel == "ssh" {
				where = "another SSH connection"
			}
			if ns.AttachedAt != nil {
				when = " at " + ns.AttachedAt.Local().Format("15:04")
			}
			who = fmt.Sprintf(" (%s, %s)", shortClient(ns.AttachClient), ns.AttachIP)
		}
		n := s.Number
		u.dlg = &dialog{title: "Session taken over", warn: true, lines: []string{
			fmt.Sprintf("#%d %s was opened from %s%s%s.", s.Number, s.Ref, where, when, who), "",
			"Only one terminal can be attached at a time, so this one was disconnected. The session keeps running.",
		}, legend: "[Enter] Take it back   [Esc] Back to menu", keys: func(k tui.Key) bool {
			if k.Type == tui.KEnter {
				u.dlg = nil
				u.attachTo(n)
				return false
			}
			return k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q')
		}}
	default:
		u.view = "intro"
		u.errorDialog("Connection to the session was lost", res.text)
	}
}

func shortClient(c string) string {
	c = strings.TrimPrefix(c, "SSH-2.0-")
	if c == "" {
		return "unknown client"
	}
	return tui.Trunc(c, 24)
}

func (u *UI) barText(s string) string {
	return fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[0;7m%s\x1b[0m\x1b8", u.h, tui.Pad(s, u.w))
}

func (u *UI) clearBar() string { return fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[0m\x1b[2K\x1b8", u.h) }

// relay attaches to a session and pumps bytes until detach, takeover, exit or error.
func (u *UI) relay(s *api.Session, hint bool) attachResult {
	ctx, cancel := context.WithCancel(u.ctx)
	defer cancel()
	conn, err := u.core.Attach(ctx, u.actor, s.Number, u.w, u.h)
	if err != nil {
		return attachResult{kind: "error", text: err.Error()}
	}
	defer conn.Close()
	pf := u.prefixChoice()
	u.write("\x1b[0m\x1b[H\x1b[2J")
	if hint {
		label := fmt.Sprintf("#%d %s", s.Number, s.Ref)
		if s.Name != "" {
			label += " (" + s.Name + ")"
		}
		u.write(fmt.Sprintf("\x1b[2m[airlock] %s · %s q detaches · %s ? help\x1b[0m\r\n", label, pf.Name, pf.Name))
	}
	msgs := make(chan attachResult, 1)
	go func() {
		for {
			op, p, err := conn.ReadMessage()
			if err != nil {
				msgs <- attachResult{kind: "error", text: "the connection to the session was lost"}
				return
			}
			if op == ws.OpBinary {
				if _, err := u.ch.Write(p); err != nil {
					msgs <- attachResult{kind: "eof"}
					return
				}
				continue
			}
			var c api.Control
			if json.Unmarshal(p, &c) == nil {
				switch c.Type {
				case "takeover", "exit", "ended":
					msgs <- attachResult{kind: c.Type, text: c.Text}
					return
				case "error":
					msgs <- attachResult{kind: "error", text: c.Text}
					return
				}
			}
		}
	}()
	m := &prefix.Machine{Prefix: pf.Byte}
	resize := func(cols, rows int) {
		b, _ := json.Marshal(api.Control{Type: "resize", Cols: cols, Rows: rows})
		_ = conn.WriteText(string(b))
	}
	nudge := func() {
		resize(u.w, max(1, u.h-1))
		resize(u.w, u.h)
	}
	barShown := false
	for {
		select {
		case r := <-msgs:
			if barShown {
				u.write(u.clearBar())
			}
			return r
		case ev := <-u.events:
			switch ev.kind {
			case evEOF:
				return attachResult{kind: "eof"}
			case evResize:
				u.w, u.h = ev.w, ev.h
				resize(u.w, u.h)
			case evInput:
				for _, r := range m.Feed(ev.data) {
					switch r.Action {
					case prefix.Forward:
						if barShown {
							u.write(u.clearBar())
							barShown = false
							nudge()
						}
						if err := conn.WriteMessage(ws.OpBinary, r.Out); err != nil {
							return attachResult{kind: "error", text: err.Error()}
						}
					case prefix.ShowBar:
						u.write(u.barText(fmt.Sprintf(" airlock › q detach  l sessions  ? help  %s send %s  Esc cancel", pf.Name, pf.Name)))
						barShown = true
					case prefix.Detach:
						u.write(u.clearBar())
						return attachResult{kind: "detach"}
					case prefix.ListSessions:
						u.write(u.clearBar())
						return attachResult{kind: "list"}
					case prefix.Help:
						u.write(u.barText(fmt.Sprintf(" airlock help › %s q detaches (the session keeps running) · %s l lists sessions · %s %s sends %s · any key closes",
							pf.Name, pf.Name, pf.Name, pf.Name, pf.Name)))
						barShown = true
					case prefix.Cancel:
						u.write(u.clearBar())
						barShown = false
						nudge()
					case prefix.Unknown:
						u.write(u.barText(fmt.Sprintf(" airlock › not an airlock key. %s q detaches, %s ? help", pf.Name, pf.Name)))
						barShown = true
					}
				}
			}
		}
	}
}
