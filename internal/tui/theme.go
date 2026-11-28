package tui

import "strings"

// Theme holds xterm-256 colour indices (bg -1 = the terminal's own background). Values follow the approved
// round-02 variant-d1 design (THEMES in the prototype).
type Theme struct {
	Name, Label, Desc                          string
	BG, Panel, FG, Dim, Accent, Accent2         int
	Sel, SelFG, Bar, BarFG, OK, Warn, Err       int
	Logo1, Logo2                               int
	Mono                                       bool
}

// Themes in display order.
var Themes = []Theme{
	{"default", "Default", "your terminal colours + cyan", -1, 237, 252, 245, 38, 81, 31, 231, 24, 231, 71, 178, 167, 38, 31, false},
	{"solarized", "Solarized", "dark, calm blue and yellow", 234, 235, 246, 241, 33, 37, 33, 230, 33, 230, 64, 136, 160, 136, 166, false},
	{"nord", "Nord", "cool arctic blues", 236, 238, 253, 245, 110, 109, 67, 255, 67, 255, 144, 222, 131, 110, 67, false},
	{"gruvbox", "Gruvbox", "warm retro browns", 235, 237, 223, 245, 214, 108, 214, 235, 208, 235, 142, 214, 167, 214, 208, false},
	{"dracula", "Dracula", "purple and pink", 236, 238, 253, 103, 141, 212, 141, 236, 141, 236, 84, 228, 203, 212, 141, false},
	{"monochrome", "Monochrome", "no colour (as with NO_COLOR)", -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, -1, true},
}

// ThemeByName returns a theme (default if unknown).
func ThemeByName(name string) Theme {
	for _, t := range Themes {
		if t.Name == name {
			return t
		}
	}
	return Themes[0]
}

var monoStyles = map[string]Spec{
	"n": {}, "b": {Bold: true}, "dim": {Dim: true}, "title": {Bold: true}, "frame": {}, "sel": {Reverse: true, Bold: true},
	"bar": {Reverse: true}, "barkey": {Reverse: true, Bold: true}, "key": {Bold: true}, "ok": {Bold: true}, "warn": {Bold: true},
	"err": {Bold: true}, "acc": {Bold: true}, "input": {Underline: true}, "logo1": {Bold: true}, "logo2": {}, "pane": {Dim: true},
	"psel": {Bold: true, Underline: true},
}

// Styles builds the style table for a theme and accent ("rich" or "muted"), following style_spec() of the design.
func Styles(t Theme, accent string) map[string]Spec {
	if t.Mono {
		out := map[string]Spec{}
		for k, v := range monoStyles {
			v.FG, v.BG = -1, -1
			out[k] = v
		}
		return out
	}
	rich := accent != "muted"
	bg := t.BG
	s := func(fg int, b int, attrs ...string) Spec {
		sp := Spec{FG: fg, BG: b}
		for _, a := range attrs {
			switch a {
			case "bold":
				sp.Bold = true
			case "underline":
				sp.Underline = true
			}
		}
		return sp
	}
	pick := func(a, b int) int {
		if rich {
			return a
		}
		return b
	}
	st := map[string]Spec{
		"n": s(t.FG, bg), "b": s(t.FG, bg, "bold"), "dim": s(t.Dim, bg),
		"title": s(pick(t.Accent, t.FG), bg, "bold"),
		"frame": s(pick(t.Accent, t.Dim), bg),
		"key":   s(pick(t.Accent2, t.Accent), bg, "bold"),
		"ok":    s(t.OK, bg), "warn": s(t.Warn, bg, "bold"), "err": s(t.Err, bg, "bold"),
		"acc":   s(pick(t.Accent2, t.Accent), bg),
		"input": s(t.FG, t.Panel, "underline"),
		"logo1": s(pick(t.Logo1, t.Accent), bg, "bold"),
		"logo2": s(pick(t.Logo2, t.Dim), bg),
		"pane":  s(t.Dim, bg),
		"psel":  s(t.FG, t.Panel, "bold"),
	}
	if rich {
		st["sel"] = s(t.SelFG, t.Sel, "bold")
		st["bar"] = s(t.BarFG, t.Bar)
		st["barkey"] = s(t.BarFG, t.Bar, "bold")
	} else {
		st["sel"] = s(t.FG, t.Panel, "bold")
		st["bar"] = s(t.FG, t.Panel)
		st["barkey"] = s(t.Accent, t.Panel, "bold")
	}
	return st
}

// DetectMode picks the colour mode from TERM, COLORTERM and NO_COLOR.
func DetectMode(term, colorterm string, noColor bool) ColorMode {
	switch {
	case noColor || term == "dumb" || term == "":
		return Mono
	case strings.Contains(term, "256") || colorterm != "" || strings.Contains(term, "kitty") || strings.Contains(term, "alacritty"):
		return Color256
	default:
		return Color16
	}
}

// DetectASCII reports whether box drawing should fall back to ASCII (non-UTF-8 locale or AIRLOCK_ASCII=1).
func DetectASCII(env map[string]string) bool {
	if env["AIRLOCK_ASCII"] == "1" {
		return true
	}
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := env[k]; v != "" {
			u := strings.ToUpper(v)
			return !strings.Contains(u, "UTF-8") && !strings.Contains(u, "UTF8")
		}
	}
	return false
}

var xterm16 = [16][3]int{
	{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
	{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
}

func rgb256(n int) [3]int {
	if n < 16 {
		return xterm16[n]
	}
	if n < 232 {
		n -= 16
		lv := [6]int{0, 95, 135, 175, 215, 255}
		return [3]int{lv[n/36], lv[n/6%6], lv[n%6]}
	}
	g := 8 + (n-232)*10
	return [3]int{g, g, g}
}

// Nearest16 maps an xterm-256 colour to the nearest of the 16 basic colours.
func Nearest16(n int) int {
	if n < 16 {
		return n
	}
	c := rgb256(n)
	best, bestD := 7, 1<<30
	for i, b := range xterm16 {
		d := (c[0]-b[0])*(c[0]-b[0]) + (c[1]-b[1])*(c[1]-b[1]) + (c[2]-b[2])*(c[2]-b[2])
		// Keep pure greys from mapping to coloured entries.
		if i == 0 && (c[0]+c[1]+c[2]) > 60 {
			d += 2000
		}
		if d < bestD {
			best, bestD = i, d
		}
	}
	return best
}
