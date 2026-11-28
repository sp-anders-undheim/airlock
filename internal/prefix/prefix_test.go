package prefix

import (
	"reflect"
	"testing"
)

func acts(rs []Result) []Action {
	var a []Action
	for _, r := range rs {
		a = append(a, r.Action)
	}
	return a
}

func TestPassThrough(t *testing.T) {
	m := &Machine{Prefix: 0x07}
	rs := m.Feed([]byte("ls -la\r"))
	if len(rs) != 1 || rs[0].Action != Forward || string(rs[0].Out) != "ls -la\r" {
		t.Fatalf("%+v", rs)
	}
}

func TestDetach(t *testing.T) {
	m := &Machine{Prefix: 0x07}
	rs := m.Feed([]byte{'a', 0x07, 'q', 'b'})
	want := []Action{Forward, ShowBar, Detach, Forward}
	if !reflect.DeepEqual(acts(rs), want) {
		t.Fatalf("%v", acts(rs))
	}
}

func TestPrefixAcrossChunksNoTimeout(t *testing.T) {
	m := &Machine{Prefix: 0x07}
	if a := acts(m.Feed([]byte{0x07})); !reflect.DeepEqual(a, []Action{ShowBar}) || !m.Pending() {
		t.Fatal(a)
	}
	rs := m.Feed([]byte{0x07})
	if len(rs) != 1 || rs[0].Action != Forward || rs[0].Out[0] != 0x07 || m.Pending() {
		t.Fatalf("%+v", rs)
	}
}

func TestOtherKeys(t *testing.T) {
	m := &Machine{Prefix: 0x14}
	cases := map[string]Action{"l": ListSessions, "?": Help, "\x1b": Cancel, "x": Unknown, "\x1b[A": Unknown}
	for in, want := range cases {
		rs := m.Feed(append([]byte{0x14}, in...))
		if len(rs) != 2 || rs[1].Action != want {
			t.Errorf("%q: %v", in, acts(rs))
		}
	}
}

func TestChoices(t *testing.T) {
	if !Valid("C-g") || Valid("C-a") || Valid("C-b") || Lookup("C-b").ID != "C-g" || Lookup(`C-\`).Byte != 0x1c {
		t.Fatal("choices")
	}
}
