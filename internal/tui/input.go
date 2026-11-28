package tui

import (
	"unicode/utf8"
)

// KeyType classifies a key event.
type KeyType int

const (
	KRune KeyType = iota
	KEnter
	KEsc
	KUp
	KDown
	KLeft
	KRight
	KTab
	KBackTab
	KBackspace
	KDelete
	KHome
	KEnd
	KPgUp
	KPgDn
	KPaste
	KCtrl // Rune holds the letter (e.g. 'c' for Ctrl-C)
)

// Key is one input event.
type Key struct {
	Type KeyType
	Rune rune
	Text string // KPaste
}

// Parser turns raw terminal input into keys. It keeps bracketed paste state across reads.
type Parser struct {
	pasting bool
	paste   []byte
}

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

func hasPrefix(b []byte, p string) bool { return len(b) >= len(p) && string(b[:len(p)]) == p }

func indexOf(b []byte, p string) int {
	for i := 0; i+len(p) <= len(b); i++ {
		if string(b[i:i+len(p)]) == p {
			return i
		}
	}
	return -1
}

// Feed parses one chunk. A lone ESC at the end of a chunk is treated as the Esc key (escape sequences arrive in
// one chunk over SSH).
func (p *Parser) Feed(in []byte) []Key {
	var keys []Key
	for len(in) > 0 {
		if p.pasting {
			if i := indexOf(in, pasteEnd); i >= 0 {
				p.paste = append(p.paste, in[:i]...)
				keys = append(keys, Key{Type: KPaste, Text: string(p.paste)})
				p.pasting, p.paste = false, nil
				in = in[i+len(pasteEnd):]
				continue
			}
			if len(p.paste) < 1<<20 {
				p.paste = append(p.paste, in...)
			}
			return keys
		}
		if hasPrefix(in, pasteStart) {
			p.pasting = true
			in = in[len(pasteStart):]
			continue
		}
		c := in[0]
		switch {
		case c == 0x1b:
			k, n := parseEscape(in)
			keys = append(keys, k)
			in = in[n:]
			continue
		case c == '\r' || c == '\n':
			keys = append(keys, Key{Type: KEnter})
			if c == '\r' && len(in) > 1 && in[1] == '\n' {
				in = in[1:]
			}
		case c == '\t':
			keys = append(keys, Key{Type: KTab})
		case c == 0x7f || c == 0x08:
			keys = append(keys, Key{Type: KBackspace})
		case c < 0x20:
			keys = append(keys, Key{Type: KCtrl, Rune: rune(c + 0x60)})
		default:
			r, n := utf8.DecodeRune(in)
			if r == utf8.RuneError && n <= 1 {
				in = in[1:]
				continue
			}
			keys = append(keys, Key{Type: KRune, Rune: r})
			in = in[n:]
			continue
		}
		in = in[1:]
	}
	return keys
}

func parseEscape(in []byte) (Key, int) {
	if len(in) == 1 {
		return Key{Type: KEsc}, 1
	}
	if in[1] == '[' || in[1] == 'O' {
		j := 2
		for j < len(in) && !(in[j] >= 0x40 && in[j] <= 0x7e) {
			j++
		}
		if j >= len(in) {
			return Key{Type: KEsc}, len(in)
		}
		seq := string(in[2:j])
		final := in[j]
		n := j + 1
		switch final {
		case 'A':
			return Key{Type: KUp}, n
		case 'B':
			return Key{Type: KDown}, n
		case 'C':
			return Key{Type: KRight}, n
		case 'D':
			return Key{Type: KLeft}, n
		case 'H':
			return Key{Type: KHome}, n
		case 'F':
			return Key{Type: KEnd}, n
		case 'Z':
			return Key{Type: KBackTab}, n
		case '~':
			switch seq {
			case "3":
				return Key{Type: KDelete}, n
			case "1", "7":
				return Key{Type: KHome}, n
			case "4", "8":
				return Key{Type: KEnd}, n
			case "5":
				return Key{Type: KPgUp}, n
			case "6":
				return Key{Type: KPgDn}, n
			}
		}
		return Key{Type: KRune, Rune: 0}, n
	}
	// ESC followed by a normal key (Alt+key): report Esc and let the next key be parsed separately.
	return Key{Type: KEsc}, 1
}
