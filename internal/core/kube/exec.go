package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"airlock/internal/ws"
)

// ExecProtocol is the only exec subprotocol Airlock speaks (Kubernetes ≥ 1.30; v5 adds the stdin close signal).
const ExecProtocol = "v5.channel.k8s.io"

// Channel numbers of the Kubernetes remote command protocol.
const (
	chStdin  = 0
	chStdout = 1
	chStderr = 2
	chError  = 3
	chClose  = 255
)

// ExitError is a command that ran but did not succeed (from the error channel).
type ExitError struct {
	Code    int
	Message string
}

func (e *ExitError) Error() string {
	if e.Code != 0 {
		return fmt.Sprintf("command exited with code %d", e.Code)
	}
	return "exec failed: " + e.Message
}

// ExecStream is a running exec: Read returns stdout, Write feeds stdin, CloseWrite closes stdin (v5).
type ExecStream struct {
	conn    *ws.Conn
	mu      sync.Mutex
	pending []byte
	stderr  bytes.Buffer
	err     error // set from the error channel
	done    bool
}

// Exec starts cmd in a container over WebSocket. stdin opens the stdin channel.
func (c *Client) Exec(ctx context.Context, namespace, pod, container string, cmd []string, stdin bool) (*ExecStream, error) {
	q := url.Values{}
	q.Set("container", container)
	for _, a := range cmd {
		q.Add("command", a)
	}
	q.Set("stdout", "true")
	q.Set("stderr", "true")
	if stdin {
		q.Set("stdin", "true")
	}
	u, err := url.Parse(c.cfg.Host)
	if err != nil {
		return nil, err
	}
	path := "/api/v1/namespaces/" + url.PathEscape(namespace) + "/pods/" + url.PathEscape(pod) + "/exec"
	target := u.Scheme + "://" + u.Host + path + "?" + q.Encode()
	h := http.Header{}
	h.Set("Sec-WebSocket-Protocol", ExecProtocol)
	c.authHeader(h)
	dial := func(ctx context.Context) (net.Conn, error) {
		hostport := u.Host
		if u.Port() == "" {
			hostport = net.JoinHostPort(u.Hostname(), map[bool]string{true: "443", false: "80"}[u.Scheme == "https"])
		}
		if u.Scheme != "https" {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", hostport)
		}
		cfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if c.cfg.TLS != nil {
			cfg = c.cfg.TLS.Clone()
		}
		cfg.NextProtos = []string{"http/1.1"}
		if cfg.ServerName == "" {
			cfg.ServerName = u.Hostname()
		}
		d := tls.Dialer{Config: cfg}
		return d.DialContext(ctx, "tcp", hostport)
	}
	conn, err := ws.Dial(ctx, target, h, dial)
	if err != nil {
		var he *ws.HandshakeError
		if errors.As(err, &he) {
			se := &StatusError{Code: he.Status, Method: http.MethodGet, Path: path, Message: he.Body}
			var st struct {
				Kind, Reason, Message string
			}
			if json.Unmarshal([]byte(he.Body), &st) == nil && st.Kind == "Status" {
				se.Reason, se.Message = st.Reason, st.Message
			}
			return nil, se
		}
		return nil, err
	}
	if conn.Subproto != "" && conn.Subproto != ExecProtocol {
		conn.Close()
		return nil, fmt.Errorf("exec: the API server chose subprotocol %q; Airlock needs %s (Kubernetes ≥ 1.31)", conn.Subproto, ExecProtocol)
	}
	return &ExecStream{conn: conn}, nil
}

// Read returns stdout data. At the end it returns io.EOF, or the command's failure from the error channel.
func (s *ExecStream) Read(p []byte) (int, error) {
	for {
		if len(s.pending) > 0 {
			n := copy(p, s.pending)
			s.pending = s.pending[n:]
			return n, nil
		}
		if s.done {
			if s.err != nil {
				return 0, s.err
			}
			return 0, io.EOF
		}
		op, msg, err := s.conn.ReadMessage()
		if err != nil {
			s.done = true
			continue
		}
		if op != ws.OpBinary || len(msg) == 0 {
			continue
		}
		switch msg[0] {
		case chStdout:
			s.pending = msg[1:]
		case chStderr:
			if s.stderr.Len() < 8<<10 {
				s.stderr.Write(msg[1:])
			}
		case chError:
			s.err = parseExecStatus(msg[1:])
		}
	}
}

// Stderr returns the first few KiB the command wrote to stderr.
func (s *ExecStream) Stderr() string { return s.stderr.String() }

func parseExecStatus(b []byte) error {
	var st struct {
		Status  string `json:"status"`
		Message string `json:"message"`
		Reason  string `json:"reason"`
		Details struct {
			Causes []struct {
				Reason  string `json:"reason"`
				Message string `json:"message"`
			} `json:"causes"`
		} `json:"details"`
	}
	if json.Unmarshal(b, &st) != nil || st.Status == "Success" {
		return nil
	}
	e := &ExitError{Message: st.Message}
	for _, c := range st.Details.Causes {
		if c.Reason == "ExitCode" {
			fmt.Sscanf(c.Message, "%d", &e.Code)
		}
	}
	return e
}

// Write sends stdin data.
func (s *ExecStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	buf := make([]byte, 1+len(p))
	buf[0] = chStdin
	copy(buf[1:], p)
	if err := s.conn.WriteMessage(ws.OpBinary, buf); err != nil {
		return 0, err
	}
	return len(p), nil
}

// CloseWrite closes stdin (v5 close signal).
func (s *ExecStream) CloseWrite() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn.WriteMessage(ws.OpBinary, []byte{chClose, chStdin})
}

// Close ends the exec.
func (s *ExecStream) Close() error { return s.conn.Close() }

// ExecOutput runs a short command without stdin and returns its stdout (bounded to 1 MiB).
func (c *Client) ExecOutput(ctx context.Context, namespace, pod, container string, cmd []string) ([]byte, error) {
	s, err := c.Exec(ctx, namespace, pod, container, cmd, false)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = s.conn.NetConn().SetReadDeadline(dl)
	}
	out, err := io.ReadAll(io.LimitReader(s, 1<<20))
	if err != nil {
		if msg := strings.TrimSpace(s.Stderr()); msg != "" {
			return out, fmt.Errorf("%w: %s", err, msg)
		}
		return out, err
	}
	return out, nil
}
