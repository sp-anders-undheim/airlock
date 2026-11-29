package registry

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeRegistry is an in-process Registry v2 with a separate token server. Users get path-scoped access, like two
// ProGet feeds on one host with different logins.
type fakeRegistry struct {
	t        *testing.T
	mode     string            // token | basic | anonymous
	users    map[string]string // user -> password
	access   map[string]string // user -> repo prefix ("" key = anonymous access)
	repos    map[string]*fakeRepo
	catalog  []string
	pageSize int
	// blobRedirect sends blob requests to this base URL (a second server) with a 307.
	blobRedirect string

	mu            sync.Mutex
	tokenRequests int
	tokens        map[string]fakeToken
	authSeen      []string // Authorization headers of non-token requests

	srv, tokSrv *httptest.Server
}

type fakeToken struct{ user, scope string }

type fakeRepo struct {
	tags      []string
	manifests map[string]fakeManifest // by tag and by digest
	blobs     map[string][]byte
}

type fakeManifest struct {
	mediaType string
	body      []byte
}

func newFake(t *testing.T, mode string) *fakeRegistry {
	f := &fakeRegistry{t: t, mode: mode, users: map[string]string{}, access: map[string]string{}, repos: map[string]*fakeRepo{},
		tokens: map[string]fakeToken{}, pageSize: 1000}
	f.tokSrv = httptest.NewServer(http.HandlerFunc(f.serveToken))
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() { f.srv.Close(); f.tokSrv.Close() })
	return f
}

func (f *fakeRegistry) host() string { return strings.TrimPrefix(f.srv.URL, "http://") }

func (f *fakeRegistry) client(t *testing.T, feed, auth, user, pw string) *Client {
	t.Helper()
	ep, err := ParseURL("http://" + f.host() + "/" + feed)
	if err != nil {
		t.Fatal(err)
	}
	var creds CredsFunc
	if user != "" {
		creds = func() (Creds, error) { return Creds{Username: user, Password: pw}, nil }
	}
	c, err := New(Options{Key: "k-" + strings.ReplaceAll(feed, "/", "-"), Endpoint: ep, Auth: auth, Creds: creds})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fakeRegistry) allowed(user, repo string) bool {
	p, ok := f.access[user]
	return ok && strings.HasPrefix(repo, p)
}

func (f *fakeRegistry) checkBasic(r *http.Request) (string, bool) {
	u, p, ok := r.BasicAuth()
	if !ok {
		return "", false
	}
	return u, f.users[u] == p && p != ""
}

func (f *fakeRegistry) serveToken(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.tokenRequests++
	f.mu.Unlock()
	user := ""
	if _, _, has := r.BasicAuth(); has {
		u, ok := f.checkBasic(r)
		if !ok {
			http.Error(w, `{"errors":[{"code":"UNAUTHORIZED","message":"bad credentials"}]}`, http.StatusUnauthorized)
			return
		}
		user = u
	}
	scope := r.URL.Query().Get("scope")
	if r.URL.Query().Get("service") != "fake-registry" {
		http.Error(w, "bad service", http.StatusBadRequest)
		return
	}
	// Like real token servers: the token is issued, but only with the access the user has.
	granted := ""
	if strings.HasPrefix(scope, "repository:") {
		repo := strings.TrimSuffix(strings.TrimPrefix(scope, "repository:"), ":pull")
		if f.allowed(user, repo) {
			granted = scope
		}
	} else if scope == "registry:catalog:*" && user != "" {
		granted = scope
	}
	f.mu.Lock()
	tok := fmt.Sprintf("tok-%d", len(f.tokens)+1)
	f.tokens[tok] = fakeToken{user: user, scope: granted}
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"token": tok, "expires_in": 300})
}

func (f *fakeRegistry) challenge(w http.ResponseWriter, scope string) {
	switch f.mode {
	case "token":
		v := fmt.Sprintf(`Bearer realm="%s/token",service="fake-registry"`, f.tokSrv.URL)
		if scope != "" {
			v += fmt.Sprintf(`,scope="%s"`, scope)
		}
		w.Header().Set("WWW-Authenticate", v)
	case "basic":
		w.Header().Set("WWW-Authenticate", `Basic realm="fake"`)
	}
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(`{"errors":[{"code":"UNAUTHORIZED","message":"authentication required"}]}`))
}

// authorized checks the request's credentials for scope ("" = just /v2/).
func (f *fakeRegistry) authorized(r *http.Request, repo, scope string) bool {
	f.mu.Lock()
	f.authSeen = append(f.authSeen, r.Header.Get("Authorization"))
	f.mu.Unlock()
	switch f.mode {
	case "anonymous":
		return true
	case "basic":
		u, ok := f.checkBasic(r)
		return ok && (repo == "" || f.allowed(u, repo))
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	f.mu.Lock()
	ft, ok := f.tokens[tok]
	f.mu.Unlock()
	return ok && (scope == "" || ft.scope == scope)
}

func (f *fakeRegistry) serve(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/v2/")
	if r.URL.Path == "/v2/" {
		if !f.authorized(r, "", "") {
			f.challenge(w, "")
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if p == "_catalog" {
		if !f.authorized(r, "", "registry:catalog:*") {
			f.challenge(w, "registry:catalog:*")
			return
		}
		f.page(w, r, "repositories", f.catalog)
		return
	}
	var repo, kind, ref string
	for _, k := range []string{"/tags/list", "/manifests/", "/blobs/"} {
		if i := strings.LastIndex(p, k); i > 0 {
			repo, kind, ref = p[:i], strings.Trim(k, "/"), p[i+len(k):]
			break
		}
	}
	rp := f.repos[repo]
	scope := "repository:" + repo + ":pull"
	if !f.authorized(r, repo, scope) {
		f.challenge(w, scope)
		return
	}
	if rp == nil {
		http.Error(w, `{"errors":[{"code":"NAME_UNKNOWN","message":"repository name not known to registry"}]}`, http.StatusNotFound)
		return
	}
	switch kind {
	case "tags/list":
		f.page(w, r, "tags", rp.tags)
	case "manifests":
		m, ok := rp.manifests[ref]
		if !ok {
			http.Error(w, `{"errors":[{"code":"MANIFEST_UNKNOWN"}]}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", m.mediaType)
		w.Header().Set("Docker-Content-Digest", sha256Digest(m.body))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(m.body)
	case "blobs":
		if f.blobRedirect != "" {
			http.Redirect(w, r, f.blobRedirect+"/blob/"+ref, http.StatusTemporaryRedirect)
			return
		}
		b, ok := rp.blobs[ref]
		if !ok {
			http.Error(w, "", http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

// page serves a list with n/last pagination and a relative Link header.
func (f *fakeRegistry) page(w http.ResponseWriter, r *http.Request, field string, all []string) {
	items := append([]string(nil), all...)
	sort.Strings(items)
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if n <= 0 || n > f.pageSize {
		n = f.pageSize
	}
	start := 0
	if last := r.URL.Query().Get("last"); last != "" {
		start = sort.SearchStrings(items, last) + 1
	}
	end := min(start+n, len(items))
	if end < len(items) {
		q := url.Values{"n": {strconv.Itoa(n)}, "last": {items[end-1]}}
		w.Header().Set("Link", fmt.Sprintf(`<%s?%s>; rel="next"`, r.URL.Path, q.Encode()))
	}
	_ = json.NewEncoder(w).Encode(map[string]any{field: items[start:end]})
}

// addImage stores an image with a config blob carrying labels; platforms > 1 makes an OCI index (plus an
// attestation entry like BuildKit adds).
func (f *fakeRegistry) addImage(repo, tag string, labels map[string]string, platforms ...string) string {
	rp := f.repos[repo]
	if rp == nil {
		rp = &fakeRepo{manifests: map[string]fakeManifest{}, blobs: map[string][]byte{}}
		f.repos[repo] = rp
	}
	rp.tags = append(rp.tags, tag)
	if len(platforms) == 0 {
		platforms = []string{"linux/amd64"}
	}
	var descs []map[string]any
	var single fakeManifest
	for _, pl := range platforms {
		os, arch, _ := strings.Cut(pl, "/")
		cfg, _ := json.Marshal(map[string]any{"created": "2026-11-20T10:00:00Z", "os": os, "architecture": arch,
			"config": map[string]any{"Labels": labels}})
		cd := sha256Digest(cfg)
		rp.blobs[cd] = cfg
		man, _ := json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": MediaOCIManifest,
			"config": map[string]any{"mediaType": "application/vnd.oci.image.config.v1+json", "digest": cd, "size": len(cfg)}})
		m := fakeManifest{mediaType: MediaOCIManifest, body: man}
		rp.manifests[sha256Digest(man)] = m
		single = m
		descs = append(descs, map[string]any{"mediaType": MediaOCIManifest, "digest": sha256Digest(man), "size": len(man),
			"platform": map[string]string{"os": os, "architecture": arch}})
	}
	if len(platforms) == 1 {
		rp.manifests[tag] = single
		return sha256Digest(single.body)
	}
	descs = append([]map[string]any{{"mediaType": MediaOCIManifest, "digest": "sha256:" + strings.Repeat("ab", 32), "size": 1,
		"platform": map[string]string{"os": "unknown", "architecture": "unknown"}}}, descs...)
	idx, _ := json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": MediaOCIIndex, "manifests": descs})
	im := fakeManifest{mediaType: MediaOCIIndex, body: idx}
	rp.manifests[tag] = im
	rp.manifests[sha256Digest(idx)] = im
	return sha256Digest(idx)
}
