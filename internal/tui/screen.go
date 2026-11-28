// Package tui is Airlock's own minimal terminal UI toolkit for the SSH gateway: a cell grid rendered with ANSI
// escape sequences, themes with 256 → 16 colour → monochrome fallback, an ASCII fallback, and an input parser
// with bracketed paste. No curses, no TUI framework.
package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// ColorMode is the terminal's colour capability.
type ColorMode int

const (
	Color256 ColorMode = iota
	Color16
	Mono
)

// Spec is a resolved style: xterm-256 colour indices (-1 = terminal default) and attributes.
type Spec struct {
	FG, BG                        int
	Bold, Dim, Reverse, Underline bool
}

type cell struct {
	r     rune
	style string
}

// Screen is a cell grid.
type Screen struct {
	W, H   int
	cells  []cell
	Styles map[string]Spec
	Mode   ColorMode
	ASCII  bool
}

// NewScreen creates a blank screen.
func NewScreen(w, h int, styles map[string]Spec, mode ColorMode, ascii bool) *Screen {
	s := &Screen{W: w, H: h, Styles: styles, Mode: mode, ASCII: ascii}
	s.cells = make([]cell, w*h)
	s.Clear()
	return s
}

// Clear fills the screen with blanks in style "n".
func (s *Screen) Clear() {
	for i := range s.cells {
		s.cells[i] = cell{' ', "n"}
	}
}

// Put writes text at x,y (clipped). It returns the x after the text.
func (s *Screen) Put(x, y int, text, style string) int {
	if y < 0 || y >= s.H {
		return x + utf8.RuneCountInString(text)
	}
	for _, r := range text {
		if x >= 0 && x < s.W {
			s.cells[y*s.W+x] = cell{r, style}
		}
		x++
	}
	return x
}

// PutRight writes text so that it ends at column x (exclusive).
func (s *Screen) PutRight(x, y int, text, style string) {
	s.Put(x-utf8.RuneCountInString(text), y, text, style)
}

// PutCenter writes text centred between x0 and x1.
func (s *Screen) PutCenter(x0, x1, y int, text, style string) {
	n := utf8.RuneCountInString(text)
	s.Put(x0+(x1-x0-n)/2, y, text, style)
}

// Fill paints a rectangle.
func (s *Screen) Fill(x, y, w, h int, r rune, style string) {
	for yy := y; yy < y+h; yy++ {
		for xx := x; xx < x+w; xx++ {
			if xx >= 0 && xx < s.W && yy >= 0 && yy < s.H {
				s.cells[yy*s.W+xx] = cell{r, style}
			}
		}
	}
}

// Restyle changes the style of a span without changing its text.
func (s *Screen) Restyle(x, y, w int, style string) {
	if y < 0 || y >= s.H {
		return
	}
	for xx := x; xx < x+w; xx++ {
		if xx >= 0 && xx < s.W {
			s.cells[y*s.W+xx].style = style
		}
	}
}

// Box draws a frame with an optional title (" ─ title ─").
func (s *Screen) Box(x, y, w, h int, style, title, titleStyle string) {
	if w < 2 || h < 2 {
		return
	}
	s.Put(x, y, "┌", style)
	s.Put(x+w-1, y, "┐", style)
	s.Put(x, y+h-1, "└", style)
	s.Put(x+w-1, y+h-1, "┘", style)
	for i := x + 1; i < x+w-1; i++ {
		s.Put(i, y, "─", style)
		s.Put(i, y+h-1, "─", style)
	}
	for j := y + 1; j < y+h-1; j++ {
		s.Put(x, j, "│", style)
		s.Put(x+w-1, j, "│", style)
	}
	if title != "" {
		s.Put(x+1, y, "─ ", style)
		s.Put(x+3, y, Trunc(title, w-6), titleStyle)
		s.Put(x+3+utf8.RuneCountInString(Trunc(title, w-6)), y, " ", style)
	}
}

// HLine draws a horizontal rule.
func (s *Screen) HLine(x, y, w int, style string) {
	for i := 0; i < w; i++ {
		s.Put(x+i, y, "─", style)
	}
}

// Trunc shortens s to n runes with an ellipsis.
func Trunc(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	if n == 1 {
		return string(r[:1])
	}
	return string(r[:n-1]) + "…"
}

// Pad pads or truncates s to exactly n runes.
func Pad(s string, n int) string {
	s = Trunc(s, n)
	if c := utf8.RuneCountInString(s); c < n {
		s += strings.Repeat(" ", n-c)
	}
	return s
}

// Wrap breaks text into lines of at most n runes on spaces.
func Wrap(text string, n int) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		if utf8.RuneCountInString(para) <= n {
			out = append(out, para) // keep short lines as they are (alignment)
			continue
		}
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := ""
		for _, w := range words {
			switch {
			case line == "":
				line = w
			case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(w) <= n:
				line += " " + w
			default:
				out = append(out, line)
				line = w
			}
		}
		out = append(out, line)
	}
	return out
}

var asciiMap = map[rune]string{
	'┌': "+", '┐': "+", '└': "+", '┘': "+", '─': "-", '│': "|", '├': "+", '┤': "+",
	'▶': ">", '●': "*", '○': "o", '★': "*", '█': "#", '░': ".", '·': ".", '…': "~", '✓': "v", '✗': "x",
	'⠋': "-", '⠙': "\\", '⠹': "|", '⠸': "/", '⠼': "-", '⠴': "\\", '⠦': "|", '⠧': "/", '⠇': "-", '⠏': "|",
	'↑': "^", '↓': "v", '⏎': "<", '←': "<", '→': ">", '•': "*", '▄': " ", '▀': " ", '›': ">", '⇄': "<>", '—': "-", '–': "-",
}

func (s *Screen) glyph(r rune) string {
	if s.ASCII && r > 127 {
		if a, ok := asciiMap[r]; ok {
			return a
		}
		return "?"
	}
	return string(r)
}

func (s *Screen) sgr(name string) string {
	sp, ok := s.Styles[name]
	if !ok {
		sp = s.Styles["n"]
	}
	var parts []string
	parts = append(parts, "0")
	if sp.Bold {
		parts = append(parts, "1")
	}
	if sp.Dim {
		parts = append(parts, "2")
	}
	if sp.Underline {
		parts = append(parts, "4")
	}
	if sp.Reverse {
		parts = append(parts, "7")
	}
	if s.Mode != Mono {
		if sp.FG >= 0 {
			parts = append(parts, colorCode(sp.FG, false, s.Mode))
		}
		if sp.BG >= 0 {
			parts = append(parts, colorCode(sp.BG, true, s.Mode))
		}
	}
	return "\x1b[" + strings.Join(parts, ";") + "m"
}

func colorCode(c int, bg bool, mode ColorMode) string {
	if mode == Color256 {
		if bg {
			return fmt.Sprintf("48;5;%d", c)
		}
		return fmt.Sprintf("38;5;%d", c)
	}
	n := Nearest16(c)
	base := 30
	if bg {
		base = 40
	}
	if n >= 8 {
		return fmt.Sprint(base + 60 + n - 8)
	}
	return fmt.Sprint(base + n)
}

// Render returns the escape sequence that paints the whole screen.
func (s *Screen) Render() []byte {
	var b strings.Builder
	b.Grow(s.W * s.H * 4)
	b.WriteString("\x1b[?25l\x1b[H")
	for y := 0; y < s.H; y++ {
		fmt.Fprintf(&b, "\x1b[%d;1H", y+1)
		cur := ""
		for x := 0; x < s.W; x++ {
			c := s.cells[y*s.W+x]
			if c.style != cur {
				b.WriteString(s.sgr(c.style))
				cur = c.style
			}
			b.WriteString(s.glyph(c.r))
		}
	}
	b.WriteString("\x1b[0m")
	return []byte(b.String())
}

// Text returns the screen as plain text (for tests and snapshots).
func (s *Screen) Text() string {
	var b strings.Builder
	for y := 0; y < s.H; y++ {
		for x := 0; x < s.W; x++ {
			b.WriteString(s.glyph(s.cells[y*s.W+x].r))
		}
		b.WriteByte('\n')
	}
	return b.String()
}
