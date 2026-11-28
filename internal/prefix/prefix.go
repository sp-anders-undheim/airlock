// Package prefix implements the in-session prefix key state machine (UX §2.4): the user presses the prefix
// (default Ctrl-g), then a command key. There is no timeout.
package prefix

import "strings"

// Action is what the gateway must do for a key.
type Action int

const (
	Forward      Action = iota // forward the bytes in Result.Out to the session
	ShowBar                    // the prefix was pressed: show the key bar
	Detach                     // prefix q
	ListSessions               // prefix l
	Help                       // prefix ?
	Cancel                     // prefix Esc: hide the bar
	Unknown                    // prefix + an unbound key: hide the bar, show "not an airlock key"
)

// Choice is an offered or blocked prefix key (Options › Detach key).
type Choice struct {
	Name    string // "Ctrl-g"
	ID      string // "C-g"
	Byte    byte
	Allowed bool
	Note    string
}

// Choices lists the offered and blocked keys in display order.
var Choices = []Choice{
	{"Ctrl-g", "C-g", 0x07, true, "default · same key on every layout"},
	{"Ctrl-t", "C-t", 0x14, true, "rarely used (transpose chars)"},
	{`Ctrl-\`, `C-\`, 0x1c, true, "needs AltGr on Nordic keyboards"},
	{"Ctrl-o", "C-o", 0x0f, true, "clashes with nano 'save'"},
	{"Ctrl-a", "C-a", 0x01, false, "blocked: bash line start, screen"},
	{"Ctrl-b", "C-b", 0x02, false, "blocked: tmux"},
	{"Ctrl-p", "C-p", 0x10, false, "blocked: Docker, bash history"},
	{"Ctrl-]", "C-]", 0x1d, false, "blocked: telnet escape"},
}

// Default is the default prefix id.
const Default = "C-g"

// Lookup returns the allowed choice for an id, falling back to the default.
func Lookup(id string) Choice {
	for _, c := range Choices {
		if c.Allowed && strings.EqualFold(c.ID, id) {
			return c
		}
	}
	return Choices[0]
}

// Valid reports whether id is an allowed prefix.
func Valid(id string) bool {
	for _, c := range Choices {
		if c.Allowed && c.ID == id {
			return true
		}
	}
	return false
}

// Machine is the state machine. It is fed input one chunk at a time.
type Machine struct {
	Prefix  byte
	pending bool
}

// Result of feeding one byte.
type Result struct {
	Action Action
	Out    []byte
}

// Pending reports whether the prefix was pressed and a command key is awaited.
func (m *Machine) Pending() bool { return m.pending }

// Feed processes a chunk and returns the resulting actions in order. Consecutive forwarded bytes are merged.
func (m *Machine) Feed(in []byte) []Result {
	var res []Result
	var fwd []byte
	flush := func() {
		if len(fwd) > 0 {
			res = append(res, Result{Action: Forward, Out: fwd})
			fwd = nil
		}
	}
	for i := 0; i < len(in); i++ {
		b := in[i]
		if !m.pending {
			if b == m.Prefix {
				flush()
				m.pending = true
				res = append(res, Result{Action: ShowBar})
				continue
			}
			fwd = append(fwd, b)
			continue
		}
		m.pending = false
		switch {
		case b == m.Prefix:
			res = append(res, Result{Action: Forward, Out: []byte{m.Prefix}})
		case b == 'q' || b == 'Q' || b == 'd':
			res = append(res, Result{Action: Detach})
		case b == 'l' || b == 'L':
			res = append(res, Result{Action: ListSessions})
		case b == '?' || b == 'h':
			res = append(res, Result{Action: Help})
		case b == 0x1b:
			// Swallow an escape sequence (e.g. an arrow key) as a single "cancel".
			j := i + 1
			if j < len(in) && (in[j] == '[' || in[j] == 'O') {
				j++
				for j < len(in) && !(in[j] >= 0x40 && in[j] <= 0x7e) {
					j++
				}
				if j < len(in) {
					i = j
					res = append(res, Result{Action: Unknown})
					continue
				}
			}
			res = append(res, Result{Action: Cancel})
		default:
			res = append(res, Result{Action: Unknown})
		}
	}
	flush()
	return res
}
