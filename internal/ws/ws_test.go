package ws

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAcceptKeyRFCExample(t *testing.T) {
	if got := AcceptKey("dGhlIHNhbXBsZSBub25jZQ=="); got != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("got %s", got)
	}
}

func TestFrameRoundTrip(t *testing.T) {
	for _, n := range []int{0, 5, 125, 126, 65535, 65536, 70000} {
		p := bytes.Repeat([]byte{'x'}, n)
		for _, masked := range []bool{false, true} {
			var buf bytes.Buffer
			var m *[4]byte
			if masked {
				m = &[4]byte{1, 2, 3, 4}
			}
			if err := WriteFrame(&buf, true, OpBinary, p, m); err != nil {
				t.Fatal(err)
			}
			f, err := ReadFrame(&buf, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			if !f.Fin || f.Op != OpBinary || f.Masked != masked || !bytes.Equal(f.Payload, p) {
				t.Fatalf("n=%d masked=%v mismatch", n, masked)
			}
		}
	}
}

func TestRFCMaskedHelloExample(t *testing.T) {
	// RFC 6455 §5.7: a single-frame masked text message containing "Hello".
	wire := []byte{0x81, 0x85, 0x37, 0xfa, 0x21, 0x3d, 0x7f, 0x9f, 0x4d, 0x51, 0x58}
	f, err := ReadFrame(bytes.NewReader(wire), 100)
	if err != nil || string(f.Payload) != "Hello" || !f.Masked {
		t.Fatalf("got %+v %v", f, err)
	}
}

func TestBadFrames(t *testing.T) {
	cases := map[string][]byte{
		"rsv":             {0xC1, 0x00},
		"long control":    append([]byte{0x89, 126, 0, 126}, make([]byte, 126)...),
		"fragmented ping": {0x09, 0x00},
		"bad opcode":      {0x83, 0x00},
	}
	for name, wire := range cases {
		if _, err := ReadFrame(bytes.NewReader(wire), 1000); !errors.Is(err, ErrProtocol) {
			t.Errorf("%s: want protocol error, got %v", name, err)
		}
	}
	if _, err := ReadFrame(bytes.NewReader([]byte{0x82, 126, 0x10, 0x00}), 100); !errors.Is(err, ErrTooBig) {
		t.Errorf("want too big, got %v", err)
	}
}

func TestEchoServerClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, SameOrigin)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			op, p, err := c.ReadMessage()
			if err != nil {
				return
			}
			_ = c.WriteMessage(op, p)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/x", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("ab"), 40000)
	if err := c.WriteMessage(OpBinary, big); err != nil {
		t.Fatal(err)
	}
	op, p, err := c.ReadMessage()
	if err != nil || op != OpBinary || !bytes.Equal(p, big) {
		t.Fatalf("echo mismatch: %v", err)
	}
	// fragmented text with an interleaved ping
	c.writeFrame(false, OpText, []byte("hel"))
	c.writeFrame(true, OpPing, []byte("p"))
	c.writeFrame(true, OpContinuation, []byte("lo"))
	op, p, err = c.ReadMessage()
	if err != nil || op != OpText || string(p) != "hello" {
		t.Fatalf("fragmented: %q %v", p, err)
	}
	c.Close()
}

func TestOriginRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = Upgrade(w, r, SameOrigin)
	}))
	defer srv.Close()
	h := http.Header{"Origin": {"http://evil.example"}}
	_, err := Dial(context.Background(), strings.Replace(srv.URL, "http", "ws", 1), h, nil)
	var he *HandshakeError
	if !errors.As(err, &he) || he.Status != http.StatusForbidden {
		t.Fatalf("want 403, got %v", err)
	}
}
