package kube

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"airlock/internal/ws"
)

func testClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	tlsCfg := srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	return New(Config{Host: srv.URL, TLS: tlsCfg, Token: "tok"})
}

func TestStatusErrorMapping(t *testing.T) {
	c := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		codes := map[string][2]any{"/nf": {404, "NotFound"}, "/ae": {409, "AlreadyExists"}, "/cf": {409, "Conflict"},
			"/fb": {403, "Forbidden"}, "/q": {403, "Forbidden"}, "/gone": {410, "Expired"}}
		c := codes[r.URL.Path]
		msg := "x"
		if r.URL.Path == "/q" {
			msg = `pods "p" is forbidden: exceeded quota: q`
		}
		w.WriteHeader(c[0].(int))
		fmt.Fprintf(w, `{"kind":"Status","reason":%q,"message":%q}`, c[1], msg)
	}))
	ctx := context.Background()
	cases := []struct {
		path string
		is   func(error) bool
	}{{"/nf", IsNotFound}, {"/ae", IsAlreadyExists}, {"/cf", IsConflict}, {"/fb", IsForbidden}, {"/q", IsQuotaExceeded}, {"/gone", IsGone}}
	for _, tc := range cases {
		err := c.Do(ctx, "GET", tc.path, nil, nil, nil)
		if err == nil || !tc.is(err) {
			t.Errorf("%s: got %v", tc.path, err)
		}
	}
	if err := c.Do(ctx, "GET", "/ae", nil, nil, nil); IsConflict(err) {
		t.Error("AlreadyExists must not count as a conflict")
	}
}

func TestWatchBookmarksAndGone(t *testing.T) {
	c := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("watch") != "1" || q.Get("allowWatchBookmarks") != "true" || q.Get("labelSelector") != "a=b" {
			w.WriteHeader(400)
			return
		}
		if q.Get("resourceVersion") == "old" {
			fmt.Fprintln(w, `{"type":"ERROR","object":{"kind":"Status","code":410,"reason":"Expired","message":"too old"}}`)
			return
		}
		fmt.Fprintln(w, `{"type":"ADDED","object":{"metadata":{"name":"p1","resourceVersion":"5"}}}`)
		fmt.Fprintln(w, `{"type":"BOOKMARK","object":{"metadata":{"resourceVersion":"9"}}}`)
	}))
	var names []string
	rv, err := c.Watch(context.Background(), "/api/v1/pods", map[string][]string{"labelSelector": {"a=b"}}, "1", 5, func(e Event) error {
		var p Pod
		_ = json.Unmarshal(e.Object, &p)
		names = append(names, e.Type+":"+p.Metadata.Name)
		return nil
	})
	if err != nil || rv != "9" || strings.Join(names, ",") != "ADDED:p1" {
		t.Fatalf("rv=%q err=%v names=%v", rv, err, names)
	}
	_, err = c.Watch(context.Background(), "/api/v1/pods", map[string][]string{"labelSelector": {"a=b"}}, "old", 5, func(Event) error { return nil })
	if !IsGone(err) {
		t.Fatalf("want gone, got %v", err)
	}
}

func TestExecV5(t *testing.T) {
	got := make(chan string, 4)
	c := testClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/s/pods/p/exec" || r.Header.Get("Authorization") != "Bearer tok" ||
			r.Header.Get("Sec-WebSocket-Protocol") != ExecProtocol || strings.Join(r.URL.Query()["command"], " ") != "/airlock/airlock-init attach" ||
			r.URL.Query().Get("stdin") != "true" || r.URL.Query().Get("container") != "session" {
			http.Error(w, `{"kind":"Status","reason":"BadRequest","message":"bad"}`, 400)
			return
		}
		conn, err := ws.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(ws.OpBinary, append([]byte{chStdout}, "hello "...))
		_ = conn.WriteMessage(ws.OpBinary, append([]byte{chStderr}, "warn"...))
		for {
			_, m, err := conn.ReadMessage()
			if err != nil {
				return
			}
			got <- fmt.Sprint(m[0]) + ":" + string(m[1:])
			if m[0] == chClose {
				_ = conn.WriteMessage(ws.OpBinary, append([]byte{chStdout}, "world"...))
				_ = conn.WriteMessage(ws.OpBinary, append([]byte{chError}, `{"status":"Failure","reason":"NonZeroExitCode","details":{"causes":[{"reason":"ExitCode","message":"3"}]}}`...))
				return
			}
		}
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := c.Exec(ctx, "s", "p", "session", []string{"/airlock/airlock-init", "attach"}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Write([]byte("ls\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if a, b := <-got, <-got; a != "0:ls\n" || b != "255:\x00" {
		t.Fatalf("stdin frames %q %q", a, b)
	}
	out, err := io.ReadAll(s)
	var ee *ExitError
	if string(out) != "hello world" || !asExit(err, &ee) || ee.Code != 3 || s.Stderr() != "warn" {
		t.Fatalf("out=%q err=%v stderr=%q", out, err, s.Stderr())
	}
	if _, err := c.Exec(ctx, "s", "p", "other", []string{"x"}, false); err == nil || statusOf(err) == nil || statusOf(err).Code != 400 {
		t.Fatalf("handshake error not mapped: %v", err)
	}
}

func asExit(err error, ee **ExitError) bool {
	e, ok := err.(*ExitError)
	*ee = e
	return ok
}

func TestKubeconfigJSON(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	dir := t.TempDir()
	kc := map[string]any{"current-context": "kind-airlock",
		"clusters": []any{map[string]any{"name": "c1", "cluster": map[string]any{"server": srv.URL + "/",
			"certificate-authority-data": base64.StdEncoding.EncodeToString(caPEM)}}},
		"contexts": []any{map[string]any{"name": "kind-airlock", "context": map[string]any{"cluster": "c1", "user": "u1", "namespace": "ns"}}},
		"users":    []any{map[string]any{"name": "u1", "user": map[string]any{"token": "abc"}}}}
	b, _ := json.Marshal(kc)
	p := filepath.Join(dir, "kc.json")
	_ = os.WriteFile(p, b, 0o600)
	cfg, err := FromKubeconfig(p, "")
	if err != nil || cfg.Host != srv.URL || cfg.Token != "abc" || cfg.Namespace != "ns" || cfg.TLS.RootCAs == nil {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
	if _, err := New(cfg).Version(context.Background()); !IsNotFound(err) {
		t.Fatalf("TLS with kubeconfig CA failed: %v", err)
	}
	_ = os.WriteFile(p, []byte("apiVersion: v1\nkind: Config\n"), 0o600)
	if _, err := FromKubeconfig(p, ""); err == nil || !strings.Contains(err.Error(), "JSON kubeconfigs only") {
		t.Fatalf("YAML must be refused with a hint: %v", err)
	}
}
