package jsonc

import (
	"strings"
	"testing"
)

func TestStripKeepsStrings(t *testing.T) {
	in := `{
  // line comment
  "url": "http://x//y", /* block */ "a": "/* not a comment */",
  "esc": "quote \" // still string",
  /* multi
     line */ "n": 1
}`
	var v map[string]any
	if err := Unmarshal([]byte(in), &v); err != nil {
		t.Fatal(err)
	}
	if v["url"] != "http://x//y" || v["a"] != "/* not a comment */" || v["esc"] != `quote " // still string` || v["n"].(float64) != 1 {
		t.Fatalf("unexpected: %#v", v)
	}
}

func TestStripPreservesLines(t *testing.T) {
	in := "{\n/* a\nb */\n\"x\": }"
	var v map[string]any
	err := Unmarshal([]byte(in), &v)
	if err == nil || !strings.Contains(err.Error(), "line 4") {
		t.Fatalf("want line 4 error, got %v", err)
	}
}

func TestErrors(t *testing.T) {
	for _, in := range []string{`{"a":1, /* open`, `{"a":1,}`, `{"a":"x`, `{"a":1} {"b":2}`} {
		var v map[string]any
		if err := Unmarshal([]byte(in), &v); err == nil {
			t.Errorf("expected error for %q", in)
		}
	}
}

func TestUnknownField(t *testing.T) {
	var v struct{ A int }
	if err := Unmarshal([]byte(`{"A":1,"B":2}`), &v); err == nil {
		t.Fatal("expected unknown field error")
	}
}
