// Package coreclient is the gateways' client for the internal Core API. It is the only way the gateways reach the
// Core; they never touch the state store or the runtime.
package coreclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"airlock/internal/api"
	"airlock/internal/logx"
	"airlock/internal/ws"
)

// Client talks to the Core.
type Client struct {
	Base   string // e.g. http://core:7000
	secret string
	HTTP   *http.Client
}

// Actor identifies who a request is made for.
type Actor struct {
	User     string
	WebToken string
	// RequestToken is a limited request-access session (web gateway, /request pages only).
	RequestToken string
	Channel      string
	IP           string
	Client       string
}

// APIError is a non-2xx answer from the Core.
type APIError struct {
	Status int
	Body   api.Error
}

func (e *APIError) Error() string { return e.Body.Error }

// Code returns the error code of err if it is an APIError.
func Code(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Body.Code
	}
	return ""
}

// Status returns the HTTP status of err if it is an APIError.
func Status(err error) int {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 0
}

// New creates a client. secretFile holds the shared secret.
func New(base, secretFile string) (*Client, error) {
	b, err := os.ReadFile(secretFile)
	if err != nil {
		return nil, fmt.Errorf("read core secret: %w", err)
	}
	s := strings.TrimSpace(string(b))
	if len(s) < 16 {
		return nil, errors.New("core secret is too short")
	}
	return &Client{Base: strings.TrimRight(base, "/"), secret: s, HTTP: &http.Client{Timeout: 60 * time.Second}}, nil
}

func (c *Client) headers(ctx context.Context, a Actor, h http.Header) {
	h.Set("Authorization", "Bearer "+c.secret)
	if id := logx.RequestID(ctx); id != "" {
		h.Set(logx.HeaderRequestID, id)
	} else {
		h.Set(logx.HeaderRequestID, logx.NewID("r-"))
	}
	if a.User != "" {
		h.Set(api.HeaderUser, a.User)
	}
	if a.WebToken != "" {
		h.Set(api.HeaderWebToken, a.WebToken)
	}
	if a.RequestToken != "" {
		h.Set(api.HeaderRequestToken, a.RequestToken)
	}
	if a.Channel != "" {
		h.Set(api.HeaderChannel, a.Channel)
	}
	if a.IP != "" {
		h.Set(api.HeaderClientIP, a.IP)
	}
	if a.Client != "" {
		h.Set(api.HeaderClient, sanitize(a.Client))
	}
}

func sanitize(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

// Do performs a JSON request. body and out may be nil.
func (c *Client) Do(ctx context.Context, a Actor, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	resp, err := c.Raw(ctx, a, method, path, rd, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return ReadError(resp)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// ReadError converts a non-2xx response into an *APIError.
func ReadError(resp *http.Response) error {
	ae := &APIError{Status: resp.StatusCode}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err := json.Unmarshal(b, &ae.Body); err != nil || ae.Body.Error == "" {
		ae.Body.Error = fmt.Sprintf("core: %s", resp.Status)
	}
	return ae
}

// Raw performs a request and returns the response unread (used by the web gateway's /api proxy).
func (c *Client) Raw(ctx context.Context, a Actor, method, path string, body io.Reader, extra http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return nil, err
	}
	for k, vs := range extra {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	c.headers(ctx, a, req.Header)
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.HTTP.Do(req)
}

// Attach opens the terminal stream of a session (WebSocket to the Core).
func (c *Client) Attach(ctx context.Context, a Actor, number, cols, rows int) (*ws.Conn, error) {
	u, err := url.Parse(c.Base)
	if err != nil {
		return nil, err
	}
	u.Scheme = "ws"
	u.Path = fmt.Sprintf("/v1/sessions/%d/attach", number)
	u.RawQuery = url.Values{"cols": {fmt.Sprint(cols)}, "rows": {fmt.Sprint(rows)}}.Encode()
	h := http.Header{}
	c.headers(ctx, a, h)
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, err := ws.Dial(dctx, u.String(), h, nil)
	if err != nil {
		var he *ws.HandshakeError
		if errors.As(err, &he) {
			ae := &APIError{Status: he.Status}
			if json.Unmarshal([]byte(he.Body), &ae.Body) != nil || ae.Body.Error == "" {
				ae.Body.Error = he.Error()
			}
			return nil, ae
		}
		return nil, err
	}
	return conn, nil
}
