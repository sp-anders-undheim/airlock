package sshgw

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"airlock/internal/api"
	"airlock/internal/coreclient"
	"airlock/internal/prefix"
	"airlock/internal/sshkeys"
	"airlock/internal/tui"
)

type evKind int

const (
	evInput evKind = iota
	evResize
	evTick
	evEOF
)

type event struct {
	kind evKind
	data []byte
	w, h int
}

type dialog struct {
	title  string
	warn   bool
	lines  []string
	legend string
	keys   func(k tui.Key) bool // returns true when the dialog should close
}

// UI is one interactive SSH session (the menu TUI).
type UI struct {
	ctx     context.Context
	g       *Gateway
	core    *coreclient.Client
	actor   coreclient.Actor
	loginFP string
	ch      ssh.Channel
	env     map[string]string
	term    string

	w, h     int
	baseMode tui.ColorMode
	ascii    bool
	events   chan event
	parser   tui.Parser
	lastRef  time.Time

	ov   *api.Overview
	cat  []api.CatalogueImage
	keys *api.KeysResponse

	view  string
	sel   int
	dlg   *dialog
	flash string
	fwarn bool

	// new session / catalogue
	catMode       bool
	nImg, nTag    int
	nFocus        int
	nName         []rune
	nImage, nTagS string
	nCustom       []rune
	nFilter       []rune // image search (work item 08, E3)
	nFiltering    bool   // typing goes to the search field
	nScroll       int

	// starting
	stN    int
	stSess *api.Session
	stNew  bool
	spin   int

	// options
	optCat, optSel, optFocus int
	origTheme, origAccent    string
	keyStage                 int // 0 list, 1 paste, 2 title
	keyInput                 []rune
	keyErr                   string
	keyParsed                *sshkeys.Key

	helpSel     int
	prevView    string
	cursorPos   [2]int
	noticeShown map[int]bool
	quit        bool
	code        int
}

func newUI(ctx context.Context, g *Gateway, actor coreclient.Actor, loginFP string, ch ssh.Channel, pty *ptyInfo, env map[string]string, resize chan [2]int) *UI {
	u := &UI{ctx: ctx, g: g, core: g.Core, actor: actor, loginFP: loginFP, ch: ch, env: env, term: pty.term,
		w: pty.cols, h: pty.rows, events: make(chan event, 64), noticeShown: map[int]bool{}, view: "intro"}
	_, noColor := env["NO_COLOR"]
	u.baseMode = tui.DetectMode(pty.term, env["COLORTERM"], noColor)
	u.ascii = tui.DetectASCII(env)
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := ch.Read(buf)
			if n > 0 {
				u.events <- event{kind: evInput, data: append([]byte(nil), buf[:n]...)}
			}
			if err != nil {
				u.events <- event{kind: evEOF}
				return
			}
		}
	}()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case d := <-resize:
				u.events <- event{kind: evResize, w: d[0], h: d[1]}
			}
		}
	}()
	go func() {
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				select {
				case u.events <- event{kind: evTick}:
				default:
				}
			}
		}
	}()
	return u
}

func (u *UI) write(s string) { _, _ = io.WriteString(u.ch, s) }

func (u *UI) enterTUI() { u.write("\x1b[?1049h\x1b[?2004h\x1b[?25l\x1b[H\x1b[2J") }
func (u *UI) leaveTUI() { u.write("\x1b[0m\x1b[?2004l\x1b[?25h\x1b[?1049l") }

func (u *UI) cctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(u.ctx, 30*time.Second)
}

func (u *UI) call(method, path string, body, out any) error {
	ctx, cancel := u.cctx()
	defer cancel()
	return u.core.Do(ctx, u.actor, method, path, body, out)
}

func (u *UI) refresh() {
	var ov api.Overview
	if err := u.call("GET", "/v1/me", nil, &ov); err != nil {
		u.setFlash("Can't reach Airlock right now: "+err.Error(), true)
		return
	}
	u.ov = &ov
	u.lastRef = time.Now()
}

func (u *UI) loadCatalogue() {
	var c []api.CatalogueImage
	if err := u.call("GET", "/v1/catalogue", nil, &c); err == nil {
		u.cat = c
	}
}

func (u *UI) loadKeys() {
	var k api.KeysResponse
	if err := u.call("GET", "/v1/keys", nil, &k); err == nil {
		u.keys = &k
	}
}

func (u *UI) setFlash(s string, warn bool) { u.flash, u.fwarn = s, warn }

func (u *UI) prefs() api.Prefs {
	if u.ov == nil {
		return api.Prefs{Theme: "default", Accent: "rich", Prefix: prefix.Default}
	}
	return u.ov.Prefs
}

func (u *UI) prefixChoice() prefix.Choice { return prefix.Lookup(u.prefs().Prefix) }

func (u *UI) detachHint() string { return u.prefixChoice().Name + " q" }

// Run is the main loop. It returns the exit code.
func (u *UI) Run() int {
	u.enterTUI()
	defer u.leaveTUI()
	u.refresh()
	u.showNotice()
	u.draw()
	for !u.quit {
		ev, ok := <-u.events
		if !ok {
			break
		}
		redraw := true
		switch ev.kind {
		case evEOF:
			return 0
		case evResize:
			u.w, u.h = ev.w, ev.h
			u.write("\x1b[H\x1b[2J")
		case evTick:
			redraw = u.tick()
		case evInput:
			for _, k := range u.parser.Feed(ev.data) {
				u.handleKey(k)
				if u.quit {
					break
				}
			}
		}
		if u.quit {
			break
		}
		if redraw {
			u.draw()
		}
	}
	return u.code
}

func (u *UI) tick() bool {
	if u.view == "starting" {
		u.spin++
		u.pollStarting()
		return true
	}
	if time.Since(u.lastRef) > 5*time.Second && u.dlg == nil && u.keyStage == 0 {
		u.refresh()
		if u.view == "intro" {
			u.showNotice()
		}
		return true
	}
	return false
}

func (u *UI) styles() map[string]tui.Spec {
	p := u.prefs()
	return tui.Styles(tui.ThemeByName(p.Theme), p.Accent)
}

func (u *UI) mode() tui.ColorMode {
	if tui.ThemeByName(u.prefs().Theme).Mono {
		return tui.Mono
	}
	return u.baseMode
}

func (u *UI) draw() {
	s := tui.NewScreen(u.w, u.h, u.styles(), u.mode(), u.ascii)
	if u.w < 60 || u.h < 18 {
		y := u.h/2 - 2
		s.PutCenter(0, u.w, y, fmt.Sprintf("Terminal too small (%dx%d).", u.w, u.h), "warn")
		s.PutCenter(0, u.w, y+1, "Airlock needs at least 60x18.", "n")
		s.PutCenter(0, u.w, y+2, "Resize, or press q to quit.", "dim")
		u.ch.Write(s.Render())
		return
	}
	crumb := map[string]string{"sessions": "Your sessions", "new": "New session", "name": "New session", "starting": "Starting",
		"catalogue": "Image catalogue", "options": "Options", "help": "Help", "custom": "New session"}[u.view]
	title := "Airlock"
	if crumb != "" {
		title += " › " + crumb
	}
	s.Box(0, 0, u.w, u.h, "frame", title, "title")
	user := u.actor.User
	s.Put(u.w-4-len(user), 0, " "+user+" ", "b")
	u.footer(s)
	switch u.view {
	case "intro":
		u.drawIntro(s)
	case "sessions":
		u.drawSessions(s)
	case "new", "catalogue":
		u.drawPicker(s)
	case "name":
		u.drawName(s)
	case "custom":
		u.drawCustom(s)
	case "starting":
		u.drawStarting(s)
	case "options":
		u.drawOptions(s)
	case "help":
		u.drawHelp(s)
	}
	if u.dlg != nil {
		u.drawDialog(s)
	}
	out := s.Render()
	if pos := u.cursorPos; pos[0] > 0 && u.dlg == nil {
		out = append(out, fmt.Sprintf("\x1b[%d;%dH\x1b[?25h", pos[1]+1, pos[0]+1)...)
	}
	u.cursorPos = [2]int{}
	u.ch.Write(out)
}

func (u *UI) footer(s *tui.Screen) {
	y := u.h - 2
	if u.ov != nil {
		hm := u.ov.Home
		x := s.Put(2, y, "Home "+gib(hm.UsedBytes)+" / "+gibQuota(hm.QuotaBytes)+" ", "n")
		meterStyle := "acc"
		if hm.Warn {
			meterStyle = "err"
		}
		filled := int(hm.Percent / 10)
		if filled > 10 {
			filled = 10
		}
		if hm.UsedBytes > 0 && filled == 0 {
			filled = 1
		}
		s.Put(x, y, strings.Repeat("█", filled), meterStyle)
		s.Put(x+filled, y, strings.Repeat("░", 10-filled), "dim")
		if hm.Warn {
			s.Put(x+11, y, fmt.Sprintf("! %.0f%% full", hm.Percent), "err")
		}
	}
	s.PutRight(u.w-2, y, "Detach: "+u.detachHint()+"  ", "dim")
}

func (u *UI) legend(s *tui.Screen, y int, items ...string) {
	x := 3
	for _, it := range items {
		if it == "" {
			continue
		}
		if i := strings.Index(it, "]"); strings.HasPrefix(it, "[") && i > 0 {
			s.Put(x, y, it[:i+1], "key")
			s.Put(x+len([]rune(it[:i+1])), y, it[i+1:], "n")
		} else {
			s.Put(x, y, it, "n")
		}
		w := len([]rune(it)) + 3
		if w < 25 {
			w = 25
		}
		x += w
	}
}

func (u *UI) drawDialog(s *tui.Screen) {
	d := u.dlg
	w := min(66, u.w-8)
	lines := []string{}
	for _, l := range d.lines {
		lines = append(lines, tui.Wrap(l, w-6)...)
	}
	h := len(lines) + 5
	x := (u.w - w) / 2
	y := max(2, (u.h-h)/2)
	s.Fill(x, y, w, h, ' ', "n")
	title := d.title
	tstyle := "title"
	if d.warn {
		title = "! " + title
		tstyle = "warn"
	}
	s.Box(x, y, w, h, "frame", title, tstyle)
	for i, l := range lines {
		st := "n"
		if strings.HasPrefix(l, "!") {
			st = "warn"
		}
		s.Put(x+3, y+2+i, l, st)
	}
	lx := x + 3
	for _, part := range strings.Split(d.legend, "   ") {
		if i := strings.Index(part, "]"); strings.HasPrefix(part, "[") && i > 0 {
			s.Put(lx, y+h-2, part[:i+1], "key")
			s.Put(lx+len([]rune(part[:i+1])), y+h-2, part[i+1:], "n")
		} else {
			s.Put(lx, y+h-2, part, "n")
		}
		lx += len([]rune(part)) + 3
	}
}

func (u *UI) errorDialog(title string, lines ...string) {
	u.dlg = &dialog{title: title, warn: true, lines: lines, legend: "[Enter] OK", keys: func(k tui.Key) bool {
		return k.Type == tui.KEnter || k.Type == tui.KEsc || (k.Type == tui.KRune && k.Rune == 'q')
	}}
}

// apiError turns a Core error into dialog lines.
func (u *UI) apiError(title string, err error) {
	switch coreclient.Code(err) {
	case "limit":
		max := 0
		if u.ov != nil {
			max = u.ov.Limits.MaxSessions
		}
		u.errorDialog("Can't start a new session", fmt.Sprintf("You already have %d of %d sessions.", max, max), "",
			"Stop or remove one you don't need ([S] / [D] in Your sessions), or ask an admin to raise your limit.")
	case "home_full":
		u.errorDialog("Your home is full", err.Error(), "", "Free up space in ~ (for example from a running session), or ask an admin for more space.")
	default:
		u.errorDialog(title, err.Error())
	}
}

func gib(n int64) string {
	g := float64(n) / (1 << 30)
	if g < 10 {
		return fmt.Sprintf("%.1f", g)
	}
	return fmt.Sprintf("%.0f", g)
}

func gibQuota(n int64) string {
	g := float64(n) / (1 << 30)
	if g == float64(int64(g)) {
		return fmt.Sprintf("%d GiB", int64(g))
	}
	return fmt.Sprintf("%.1f GiB", g)
}

// ago renders a duration like "2h 14m", "3d 2h", "5m" or "just now".
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

func since(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return ago(time.Since(*t))
}
