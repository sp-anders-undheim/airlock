package tui

import (
	"strings"
	"testing"
)

func TestParser(t *testing.T) {
	var p Parser
	keys := p.Feed([]byte("a\x1b[A\x1b[B\r\x1b\x7f\x03"))
	want := []KeyType{KRune, KUp, KDown, KEnter, KEsc}
	for i, w := range want {
		if keys[i].Type != w {
			t.Fatalf("%d: %v", i, keys[i])
		}
	}
	// "\x1b\x7f": ESC followed by a normal key reports Esc then the key
	if keys[5].Type != KBackspace || keys[6].Type != KCtrl || keys[6].Rune != 'c' {
		t.Fatalf("%+v", keys[5:])
	}
}

func TestBracketedPasteAcrossChunks(t *testing.T) {
	var p Parser
	k := p.Feed([]byte("\x1b[200~ssh-ed25519 AAAA"))
	if len(k) != 0 {
		t.Fatal("paste must not emit keys before it ends")
	}
	k = p.Feed([]byte("B3 me@x\x1b[201~q"))
	if len(k) != 2 || k[0].Type != KPaste || k[0].Text != "ssh-ed25519 AAAAB3 me@x" || k[1].Rune != 'q' {
		t.Fatalf("%+v", k)
	}
}

func TestScreenAndFallbacks(t *testing.T) {
	s := NewScreen(20, 3, Styles(ThemeByName("nord"), "rich"), Color256, false)
	s.Box(0, 0, 20, 3, "frame", "Airlock", "title")
	if !strings.HasPrefix(s.Text(), "┌─ Airlock ─") || !strings.Contains(s.Text(), "┘") {
		t.Fatalf("%q", s.Text())
	}
	if !strings.Contains(string(s.Render()), "38;5;110") {
		t.Fatal("256 colour codes expected")
	}
	s.Mode = Color16
	if strings.Contains(string(s.Render()), "38;5;") {
		t.Fatal("16-colour mode must not emit 256 codes")
	}
	s.Mode = Mono
	if strings.Contains(string(s.Render()), "38;") {
		t.Fatal("mono must not emit colours")
	}
	s.ASCII = true
	if !strings.HasPrefix(s.Text(), "+- Airlock -") {
		t.Fatalf("%q", s.Text())
	}
}

func TestDetect(t *testing.T) {
	if DetectMode("xterm-256color", "", false) != Color256 || DetectMode("xterm", "", false) != Color16 ||
		DetectMode("xterm-256color", "", true) != Mono {
		t.Fatal("mode")
	}
	if !DetectASCII(map[string]string{"LANG": "C"}) || DetectASCII(map[string]string{"LANG": "en_US.UTF-8"}) || DetectASCII(nil) {
		t.Fatal("ascii")
	}
	if Nearest16(196) != 9 || Nearest16(231) != 15 {
		t.Fatal(Nearest16(196), Nearest16(231))
	}
}
