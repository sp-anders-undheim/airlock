// Package ws is Airlock's own RFC 6455 WebSocket implementation (server and client), used by the web gateway
// (browser terminals), the Core (attach endpoint) and the gateways (attach client). No extensions, no subprotocol
// negotiation beyond echoing one requested value.
package ws

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	OpContinuation = 0x0
	OpText         = 0x1
	OpBinary       = 0x2
	OpClose        = 0x8
	OpPing         = 0x9
	OpPong         = 0xA

	CloseNormal          = 1000
	CloseGoingAway       = 1001
	CloseProtocolError   = 1002
	CloseInvalidPayload  = 1007
	ClosePolicyViolation = 1008
	CloseTooBig          = 1009
	CloseInternalError   = 1011

	guid = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
)

// MaxMessageSize bounds a reassembled message.
var MaxMessageSize = 16 << 20

var (
	ErrProtocol = errors.New("ws: protocol error")
	ErrTooBig   = errors.New("ws: message too big")
)

// CloseError is returned by ReadMessage when the peer sent a close frame.
type CloseError struct {
	Code   int
	Reason string
}

func (e *CloseError) Error() string { return fmt.Sprintf("ws: closed (%d %s)", e.Code, e.Reason) }

// Frame is one decoded wire frame.
type Frame struct {
	Fin     bool
	Op      byte
	Masked  bool
	Payload []byte
}

// AcceptKey computes Sec-WebSocket-Accept for a Sec-WebSocket-Key.
func AcceptKey(key string) string {
	h := sha1.Sum([]byte(key + guid))
	return base64.StdEncoding.EncodeToString(h[:])
}

// WriteFrame encodes one frame. If mask is non-nil the payload is masked with it (client to server).
func WriteFrame(w io.Writer, fin bool, op byte, payload []byte, mask *[4]byte) error {
	hdr := make([]byte, 0, 14)
	b0 := op & 0x0F
	if fin {
		b0 |= 0x80
	}
	hdr = append(hdr, b0)
	var mbit byte
	if mask != nil {
		mbit = 0x80
	}
	n := len(payload)
	switch {
	case n <= 125:
		hdr = append(hdr, mbit|byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, mbit|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, mbit|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	if mask != nil {
		hdr = append(hdr, mask[:]...)
		masked := make([]byte, n)
		for i := range payload {
			masked[i] = payload[i] ^ mask[i&3]
		}
		payload = masked
	}
	if _, err := w.Write(append(hdr, payload...)); err != nil {
		return err
	}
	return nil
}

// ReadFrame decodes one frame and unmasks the payload. maxSize bounds the payload length.
func ReadFrame(r io.Reader, maxSize int) (Frame, error) {
	var f Frame
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return f, err
	}
	if h[0]&0x70 != 0 {
		return f, fmt.Errorf("%w: reserved bits set", ErrProtocol)
	}
	f.Fin = h[0]&0x80 != 0
	f.Op = h[0] & 0x0F
	f.Masked = h[1]&0x80 != 0
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return f, err
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return f, err
		}
		n = binary.BigEndian.Uint64(b[:])
		if n>>63 != 0 {
			return f, fmt.Errorf("%w: bad length", ErrProtocol)
		}
	}
	if f.Op >= 0x8 {
		if !f.Fin || n > 125 {
			return f, fmt.Errorf("%w: bad control frame", ErrProtocol)
		}
	} else if f.Op > OpBinary {
		return f, fmt.Errorf("%w: unknown opcode %d", ErrProtocol, f.Op)
	}
	if n > uint64(maxSize) {
		return f, ErrTooBig
	}
	var mask [4]byte
	if f.Masked {
		if _, err := io.ReadFull(r, mask[:]); err != nil {
			return f, err
		}
	}
	f.Payload = make([]byte, n)
	if _, err := io.ReadFull(r, f.Payload); err != nil {
		return f, err
	}
	if f.Masked {
		for i := range f.Payload {
			f.Payload[i] ^= mask[i&3]
		}
	}
	return f, nil
}

// Conn is a WebSocket connection. ReadMessage must be called from one goroutine; writes are safe for concurrent use.
type Conn struct {
	nc       net.Conn
	br       *bufio.Reader
	isClient bool
	wmu      sync.Mutex
	closed   bool
	Subproto string
}

func newConn(nc net.Conn, br *bufio.Reader, isClient bool) *Conn {
	if br == nil {
		br = bufio.NewReader(nc)
	}
	return &Conn{nc: nc, br: br, isClient: isClient}
}

// NetConn exposes the underlying connection (for deadlines and addresses).
func (c *Conn) NetConn() net.Conn { return c.nc }

func (c *Conn) writeFrame(fin bool, op byte, p []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed && op != OpClose {
		return net.ErrClosed
	}
	var mask *[4]byte
	if c.isClient {
		var m [4]byte
		if _, err := rand.Read(m[:]); err != nil {
			return err
		}
		mask = &m
	}
	return WriteFrame(c.nc, fin, op, p, mask)
}

// WriteMessage sends one unfragmented message.
func (c *Conn) WriteMessage(op byte, p []byte) error { return c.writeFrame(true, op, p) }

// WriteText sends a text message.
func (c *Conn) WriteText(s string) error { return c.WriteMessage(OpText, []byte(s)) }

// Ping sends a ping control frame.
func (c *Conn) Ping() error { return c.writeFrame(true, OpPing, nil) }

// CloseWithCode sends a close frame (best effort) and closes the connection.
func (c *Conn) CloseWithCode(code int, reason string) error {
	if len(reason) > 120 {
		reason = reason[:120]
	}
	p := binary.BigEndian.AppendUint16(nil, uint16(code))
	p = append(p, reason...)
	_ = c.nc.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_ = c.writeFrame(true, OpClose, p)
	c.wmu.Lock()
	c.closed = true
	c.wmu.Unlock()
	return c.nc.Close()
}

// Close closes with a normal close code.
func (c *Conn) Close() error { return c.CloseWithCode(CloseNormal, "") }

// ReadMessage returns the next text or binary message, answering pings and handling fragmentation.
func (c *Conn) ReadMessage() (byte, []byte, error) {
	var op byte
	var buf []byte
	inMsg := false
	for {
		f, err := ReadFrame(c.br, MaxMessageSize)
		if err != nil {
			if errors.Is(err, ErrTooBig) {
				_ = c.CloseWithCode(CloseTooBig, "too big")
			} else if errors.Is(err, ErrProtocol) {
				_ = c.CloseWithCode(CloseProtocolError, "protocol error")
			}
			return 0, nil, err
		}
		if c.isClient == f.Masked {
			_ = c.CloseWithCode(CloseProtocolError, "masking")
			return 0, nil, fmt.Errorf("%w: wrong masking", ErrProtocol)
		}
		switch f.Op {
		case OpPing:
			_ = c.writeFrame(true, OpPong, f.Payload)
			continue
		case OpPong:
			continue
		case OpClose:
			ce := &CloseError{Code: 1005}
			if len(f.Payload) >= 2 {
				ce.Code = int(binary.BigEndian.Uint16(f.Payload))
				ce.Reason = string(f.Payload[2:])
			}
			_ = c.CloseWithCode(CloseNormal, "")
			return 0, nil, ce
		case OpContinuation:
			if !inMsg {
				_ = c.CloseWithCode(CloseProtocolError, "unexpected continuation")
				return 0, nil, fmt.Errorf("%w: unexpected continuation", ErrProtocol)
			}
		default:
			if inMsg {
				_ = c.CloseWithCode(CloseProtocolError, "expected continuation")
				return 0, nil, fmt.Errorf("%w: expected continuation", ErrProtocol)
			}
			op = f.Op
			inMsg = true
		}
		if len(buf)+len(f.Payload) > MaxMessageSize {
			_ = c.CloseWithCode(CloseTooBig, "too big")
			return 0, nil, ErrTooBig
		}
		buf = append(buf, f.Payload...)
		if f.Fin {
			if op == OpText && !utf8.Valid(buf) {
				_ = c.CloseWithCode(CloseInvalidPayload, "invalid utf-8")
				return 0, nil, fmt.Errorf("%w: invalid utf-8", ErrProtocol)
			}
			return op, buf, nil
		}
	}
}

func headerHasToken(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// SameOrigin accepts requests whose Origin header (if present) matches the Host header.
func SameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// Upgrade performs the server handshake. checkOrigin may be nil (no check).
func Upgrade(w http.ResponseWriter, r *http.Request, checkOrigin func(*http.Request) bool) (*Conn, error) {
	if r.Method != http.MethodGet || !headerHasToken(r.Header, "Connection", "upgrade") ||
		!headerHasToken(r.Header, "Upgrade", "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.Error(w, "websocket upgrade required", http.StatusBadRequest)
		return nil, errors.New("ws: not a websocket handshake")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if dec, err := base64.StdEncoding.DecodeString(key); err != nil || len(dec) != 16 {
		http.Error(w, "bad Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, errors.New("ws: bad key")
	}
	if checkOrigin != nil && !checkOrigin(r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return nil, errors.New("ws: origin not allowed")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return nil, errors.New("ws: hijack unsupported")
	}
	nc, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	sub := ""
	if p := r.Header.Get("Sec-WebSocket-Protocol"); p != "" {
		sub = strings.TrimSpace(strings.Split(p, ",")[0])
	}
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + AcceptKey(key) + "\r\n"
	if sub != "" {
		resp += "Sec-WebSocket-Protocol: " + sub + "\r\n"
	}
	resp += "\r\n"
	_ = nc.SetDeadline(time.Time{})
	if _, err := nc.Write([]byte(resp)); err != nil {
		nc.Close()
		return nil, err
	}
	c := newConn(nc, rw.Reader, false)
	c.Subproto = sub
	return c, nil
}

// HandshakeError carries a non-101 response from the server.
type HandshakeError struct {
	Status int
	Body   string
}

func (e *HandshakeError) Error() string {
	return fmt.Sprintf("ws: handshake failed: %d %s", e.Status, strings.TrimSpace(e.Body))
}

// Dial opens a client connection. rawURL uses ws://, http://, wss:// or https://. dial may be nil to use a plain
// TCP (or, for wss/https, a default TLS) dialer; with TLS and a custom dial, dial must return the TLS connection.
func Dial(ctx context.Context, rawURL string, header http.Header, dial func(ctx context.Context) (net.Conn, error)) (*Conn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	secure := u.Scheme == "wss" || u.Scheme == "https"
	if !secure && u.Scheme != "ws" && u.Scheme != "http" {
		return nil, fmt.Errorf("ws: unsupported scheme %q", u.Scheme)
	}
	host := u.Host
	if u.Port() == "" {
		if secure {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	var nc net.Conn
	switch {
	case dial != nil:
		nc, err = dial(ctx)
	case secure:
		d := tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12}}
		nc, err = d.DialContext(ctx, "tcp", host)
	default:
		var d net.Dialer
		nc, err = d.DialContext(ctx, "tcp", host)
	}
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(dl)
	}
	var kb [16]byte
	_, _ = rand.Read(kb[:])
	key := base64.StdEncoding.EncodeToString(kb[:])
	var sb strings.Builder
	fmt.Fprintf(&sb, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", u.RequestURI(), u.Host, key)
	for k, vs := range header {
		for _, v := range vs {
			if strings.ContainsAny(k+v, "\r\n") {
				nc.Close()
				return nil, errors.New("ws: invalid header")
			}
			fmt.Fprintf(&sb, "%s: %s\r\n", k, v)
		}
	}
	sb.WriteString("\r\n")
	if _, err := nc.Write([]byte(sb.String())); err != nil {
		nc.Close()
		return nil, err
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		nc.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		nc.Close()
		return nil, &HandshakeError{Status: resp.StatusCode, Body: string(body)}
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != AcceptKey(key) {
		nc.Close()
		return nil, errors.New("ws: bad Sec-WebSocket-Accept")
	}
	_ = nc.SetDeadline(time.Time{})
	c := newConn(nc, br, true)
	c.Subproto = resp.Header.Get("Sec-WebSocket-Protocol")
	return c, nil
}
