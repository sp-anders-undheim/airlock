// Package registrytest is an in-process Registry v2 (plus a separate token server) for tests of the Core's registry
// client and everything built on it. It does not import the registry package, so that package's own tests can use it.
package registrytest

import (
	"crypto/sha256"
	"encoding/hex"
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
	"time"
)

// Media types served by the fake.
const (
	MediaOCIIndex    = "application/vnd.oci.image.index.v1+json"
	MediaOCIManifest = "application/vnd.oci.image.manifest.v1+json"
)

// Fake is a Registry v2 with a separate token server. Users get path-scoped access, like two ProGet feeds on one
// host with different logins.
type Fake struct {
	Mode     string            // token | basic | anonymous
	Users    map[string]string // user -> password
	Access   map[string]string // user -> repo prefix ("" key = anonymous access)
	Repos    map[string]*Repo
	Catalog  []string
	PageSize int
	// BlobRedirect sends blob requests to this base URL (a second server) with a 307.
	BlobRedirect string
	// Created is the "created" time written into the next config blobs (default 2026-11-20T10:00:00Z).
	Created time.Time

	mu            sync.Mutex
	tokenRequests int
	tokens        map[string]fakeToken
	requests      map[string]int // by kind: tags/list, manifests, blobs, _catalog
	rateLimit     int            // the next n registry requests get 429
	retryAfter    int

	Srv, TokSrv *httptest.Server
}

type fakeToken struct{ user, scope string }

// Repo is one repository.
type Repo struct {
	Tags      []string
	Manifests map[string]Manifest // by tag and by digest
	Blobs     map[string][]byte
}

// Manifest is a stored manifest or index.
type Manifest struct {
	MediaType string
	Body      []byte
}

// New starts the fake (closed with the test).
func New(t testing.TB, mode string) *Fake {
	f := &Fake{Mode: mode, Users: map[string]string{}, Access: map[string]string{}, Repos: map[string]*Repo{},
		tokens: map[string]fakeToken{}, requests: map[string]int{}, PageSize: 1000}
	f.TokSrv = httptest.NewServer(http.HandlerFunc(f.serveToken))
	f.Srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() { f.Srv.Close(); f.TokSrv.Close() })
	return f
}

// Host is host:port of the registry.
func (f *Fake) Host() string { return strings.TrimPrefix(f.Srv.URL, "http://") }

// TokenRequests counts requests to the token server.
func (f *Fake) TokenRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tokenRequests
}

// Requests counts registry requests of a kind (tags/list, manifests, blobs, _catalog).
func (f *Fake) Requests(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[kind]
}

// RateLimit makes the next n registry requests fail with 429 and Retry-After: retryAfter seconds.
func (f *Fake) RateLimit(n, retryAfter int) {
	f.mu.Lock()
	f.rateLimit, f.retryAfter = n, retryAfter
	f.mu.Unlock()
}

// Digest is the sha256 digest of b.
func Digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

func (f *Fake) allowed(user, repo string) bool {
	p, ok := f.Access[user]
	return ok && strings.HasPrefix(repo, p)
}

func (f *Fake) checkBasic(r *http.Request) (string, bool) {
	u, p, ok := r.BasicAuth()
	if !ok {
		return "", false
	}
	return u, f.Users[u] == p && p != ""
}

func (f *Fake) serveToken(w http.ResponseWriter, r *http.Request) {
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

func (f *Fake) challenge(w http.ResponseWriter, scope string) {
	switch f.Mode {
	case "token":
		v := fmt.Sprintf(`Bearer realm="%s/token",service="fake-registry"`, f.TokSrv.URL)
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
func (f *Fake) authorized(r *http.Request, repo, scope string) bool {
	switch f.Mode {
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

func (f *Fake) limited(w http.ResponseWriter) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rateLimit <= 0 {
		return false
	}
	f.rateLimit--
	w.Header().Set("Retry-After", strconv.Itoa(f.retryAfter))
	http.Error(w, `{"errors":[{"code":"TOOMANYREQUESTS","message":"rate limit"}]}`, http.StatusTooManyRequests)
	return true
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	if f.limited(w) {
		return
	}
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
		f.count("_catalog")
		if !f.authorized(r, "", "registry:catalog:*") {
			f.challenge(w, "registry:catalog:*")
			return
		}
		f.page(w, r, "repositories", f.Catalog)
		return
	}
	var repo, kind, ref string
	for _, k := range []string{"/tags/list", "/manifests/", "/blobs/"} {
		if i := strings.LastIndex(p, k); i > 0 {
			repo, kind, ref = p[:i], strings.Trim(k, "/"), p[i+len(k):]
			break
		}
	}
	f.count(kind)
	scope := "repository:" + repo + ":pull"
	if !f.authorized(r, repo, scope) {
		f.challenge(w, scope)
		return
	}
	f.mu.Lock()
	rp := f.Repos[repo]
	f.mu.Unlock()
	if rp == nil {
		http.Error(w, `{"errors":[{"code":"NAME_UNKNOWN","message":"repository name not known to registry"}]}`, http.StatusNotFound)
		return
	}
	switch kind {
	case "tags/list":
		f.mu.Lock()
		tags := append([]string(nil), rp.Tags...)
		f.mu.Unlock()
		f.page(w, r, "tags", tags)
	case "manifests":
		f.mu.Lock()
		m, ok := rp.Manifests[ref]
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"errors":[{"code":"MANIFEST_UNKNOWN"}]}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", m.MediaType)
		w.Header().Set("Docker-Content-Digest", Digest(m.Body))
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(m.Body)
	case "blobs":
		if f.BlobRedirect != "" {
			http.Redirect(w, r, f.BlobRedirect+"/blob/"+ref, http.StatusTemporaryRedirect)
			return
		}
		f.mu.Lock()
		b, ok := rp.Blobs[ref]
		f.mu.Unlock()
		if !ok {
			http.Error(w, "", http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

func (f *Fake) count(kind string) {
	f.mu.Lock()
	f.requests[kind]++
	f.mu.Unlock()
}

// page serves a list with n/last pagination and a relative Link header.
func (f *Fake) page(w http.ResponseWriter, r *http.Request, field string, all []string) {
	items := append([]string(nil), all...)
	sort.Strings(items)
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if n <= 0 || n > f.PageSize {
		n = f.PageSize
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

// AddImage stores (or moves) repo:tag to an image with a config blob carrying labels; platforms > 1 makes an OCI
// index (plus an attestation entry like BuildKit adds). It returns the tag's digest.
func (f *Fake) AddImage(repo, tag string, labels map[string]string, platforms ...string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	rp := f.Repos[repo]
	if rp == nil {
		rp = &Repo{Manifests: map[string]Manifest{}, Blobs: map[string][]byte{}}
		f.Repos[repo] = rp
	}
	found := false
	for _, t := range rp.Tags {
		found = found || t == tag
	}
	if !found {
		rp.Tags = append(rp.Tags, tag)
	}
	if len(platforms) == 0 {
		platforms = []string{"linux/amd64"}
	}
	created := "2026-11-20T10:00:00Z"
	if !f.Created.IsZero() {
		created = f.Created.UTC().Format(time.RFC3339Nano)
	}
	var descs []map[string]any
	var single Manifest
	for _, pl := range platforms {
		os, arch, _ := strings.Cut(pl, "/")
		cfg, _ := json.Marshal(map[string]any{"created": created, "os": os, "architecture": arch,
			"config": map[string]any{"Labels": labels}})
		cd := Digest(cfg)
		rp.Blobs[cd] = cfg
		man, _ := json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": MediaOCIManifest,
			"config": map[string]any{"mediaType": "application/vnd.oci.image.config.v1+json", "digest": cd, "size": len(cfg)}})
		m := Manifest{MediaType: MediaOCIManifest, Body: man}
		rp.Manifests[Digest(man)] = m
		single = m
		descs = append(descs, map[string]any{"mediaType": MediaOCIManifest, "digest": Digest(man), "size": len(man),
			"platform": map[string]string{"os": os, "architecture": arch}})
	}
	if len(platforms) == 1 {
		rp.Manifests[tag] = single
		return Digest(single.Body)
	}
	descs = append([]map[string]any{{"mediaType": MediaOCIManifest, "digest": "sha256:" + strings.Repeat("ab", 32), "size": 1,
		"platform": map[string]string{"os": "unknown", "architecture": "unknown"}}}, descs...)
	idx, _ := json.Marshal(map[string]any{"schemaVersion": 2, "mediaType": MediaOCIIndex, "manifests": descs})
	im := Manifest{MediaType: MediaOCIIndex, Body: idx}
	rp.Manifests[tag] = im
	rp.Manifests[Digest(idx)] = im
	return Digest(idx)
}
