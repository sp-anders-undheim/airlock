package muxproto

import (
	"bytes"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	_ = Write(&buf, Data, []byte("hello"))
	_ = Write(&buf, Resize, Size(132, 43))
	_ = Write(&buf, Takeover, nil)
	typ, p, err := Read(&buf)
	if err != nil || typ != Data || string(p) != "hello" {
		t.Fatal("data")
	}
	typ, p, _ = Read(&buf)
	c, r, ok := ParseSize(p)
	if typ != Resize || !ok || c != 132 || r != 43 {
		t.Fatal("resize")
	}
	typ, p, _ = Read(&buf)
	if typ != Takeover || len(p) != 0 {
		t.Fatal("takeover")
	}
}

func TestTooBig(t *testing.T) {
	if err := Write(&bytes.Buffer{}, Data, make([]byte, MaxPayload+1)); err != ErrTooBig {
		t.Fatal(err)
	}
	wire := []byte{1, 0xFF, 0xFF, 0xFF, 0xFF}
	if _, _, err := Read(bytes.NewReader(wire)); err != ErrTooBig {
		t.Fatal(err)
	}
}
