package registry

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Creds are registry credentials (a password or an access token as the password).
type Creds struct{ Username, Password string }

// CredsFunc returns the credentials at use time, so password files are read per use and UI-entered credentials
// are decrypted only when needed. It returns an error when they can't be read (missing file, lost key).
type CredsFunc func() (Creds, error)

// Options configure a Client.
type Options struct {
	Key      string
	Endpoint Endpoint
	Auth     string    // anonymous | basic | token
	Creds    CredsFunc // nil means anonymous
	CAPEM    []byte    // extra trusted CA certificates (PEM), on top of the system pool
	Timeout  time.Duration
	// Transport overrides the HTTP transport (tests). CAPEM is ignored when set.
	Transport http.RoundTripper
}

// Client talks to one named registry. It is safe for concurrent use and caches bearer tokens per scope.
type Client struct {
	key   string
	ep    Endpoint
	auth  string
	creds CredsFunc
	hc    *http.Client
	now   func() time.Time

	mu     sync.Mutex
	tokens map[string]cachedToken
	basic  bool // the registry asked for Basic auth: send it up front from now on
}

type cachedToken struct {
	token   string
	expires time.Time
}

// Limits that keep a misbehaving registry from exhausting the Core.
const (
	maxManifestBytes = 4 << 20
	maxConfigBytes   = 8 << 20
	maxListBytes     = 16 << 20
	maxPages         = 200
	maxListItems     = 20000
	pageSize         = 1000
)

// New creates a client.
func New(o Options) (*Client, error) {
	if o.Auth == "" {
		o.Auth = AuthAnonymous
	}
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	rt := o.Transport
	if rt == nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = http.ProxyFromEnvironment
		if len(o.CAPEM) > 0 {
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			if !pool.AppendCertsFromPEM(o.CAPEM) {
				return nil, errors.New("custom CA: no PEM certificate found")
			}
			t.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		}
		rt = t
	}
	c := &Client{key: o.Key, ep: o.Endpoint, auth: o.Auth, creds: o.Creds, now: time.Now, tokens: map[string]cachedToken{}}
	if c.auth == AuthAnonymous {
		c.creds = nil
	}
	c.hc = &http.Client{Transport: rt, Timeout: o.Timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		// net/http drops Authorization when the redirect leaves the original domain (blob redirects to a CDN).
		return nil
	}}
	return c, nil
}

// Key is the registry key this client belongs to.
func (c *Client) Key() string { return c.key }

// Endpoint is the registry endpoint.
func (c *Client) Endpoint() Endpoint { return c.ep }

func (c *Client) base() string { return c.ep.Scheme + "://" + c.ep.APIHost() + "/v2/" }

func repoScope(repo string) string { return "repository:" + repo + ":pull" }

// --- errors

// Error kinds, shown as the registry's connection status in the admin UI.
const (
	KindAuth        = "auth_failed"
	KindNotFound    = "not_found"
	KindRateLimited = "rate_limited"
	KindTLS         = "tls_error"
	KindUnreachable = "unreachable"
	KindBadResponse = "bad_response"
	KindCredentials = "credentials_unavailable"
	KindUnsupported = "unsupported"
)

// Error is a classified registry error. Messages never contain credentials.
type Error struct {
	Kind       string
	Status     int
	Msg        string
	RetryAfter time.Duration
	Err        error // underlying cause, e.g. ErrKeyMissing
}

func (e *Error) Unwrap() error { return e.Err }

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("%s (%d): %s", e.Kind, e.Status, e.Msg)
	}
	return e.Kind + ": " + e.Msg
}

// ErrorKind returns the kind of a registry error, or "" for other errors.
func ErrorKind(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

func classifyNetErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var (
		cv  *tls.CertificateVerificationError
		ua  x509.UnknownAuthorityError
		hn  x509.HostnameError
		ci  x509.CertificateInvalidError
		rhe tls.RecordHeaderError
	)
	switch {
	case errors.As(err, &cv), errors.As(err, &ua), errors.As(err, &hn), errors.As(err, &ci), errors.As(err, &rhe):
		return &Error{Kind: KindTLS, Msg: err.Error()}
	}
	return &Error{Kind: KindUnreachable, Msg: err.Error()}
}

// statusError turns a non-2xx response into an Error (the body is read for the registry's error message).
func statusError(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	msg := http.StatusText(resp.StatusCode)
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	var body struct {
		Errors []struct{ Code, Message string } `json:"errors"`
	}
	if json.Unmarshal(b, &body) == nil && len(body.Errors) > 0 {
		msg = strings.TrimSpace(body.Errors[0].Code + " " + body.Errors[0].Message)
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	e := &Error{Status: resp.StatusCode, Msg: msg}
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		e.Kind = KindAuth
	case http.StatusNotFound:
		e.Kind = KindNotFound
	case http.StatusTooManyRequests:
		e.Kind = KindRateLimited
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			e.RetryAfter = time.Duration(s) * time.Second
		}
	default:
		e.Kind = KindBadResponse
	}
	return e
}

// --- auth

func (c *Client) credentials() (Creds, bool, error) {
	if c.creds == nil {
		return Creds{}, false, nil
	}
	cr, err := c.creds()
	if err != nil {
		return Creds{}, false, &Error{Kind: KindCredentials, Msg: err.Error(), Err: err}
	}
	return cr, cr.Username != "" || cr.Password != "", nil
}

func (c *Client) authorize(req *http.Request, scope string) error {
	c.mu.Lock()
	t, ok := c.tokens[scope]
	basic := c.basic
	c.mu.Unlock()
	if ok && c.now().Before(t.expires) {
		req.Header.Set("Authorization", "Bearer "+t.token)
		return nil
	}
	if basic {
		cr, have, err := c.credentials()
		if err != nil {
			return err
		}
		if have {
			req.SetBasicAuth(cr.Username, cr.Password)
		}
	}
	return nil
}

func (c *Client) handleChallenge(ctx context.Context, chs []Challenge, scope string) error {
	var bearer, basic *Challenge
	for i := range chs {
		switch chs[i].Scheme {
		case "bearer":
			bearer = &chs[i]
		case "basic":
			basic = &chs[i]
		}
	}
	switch {
	case bearer != nil:
		return c.fetchToken(ctx, bearer.Params, scope)
	case basic != nil:
		_, have, err := c.credentials()
		if err != nil {
			return err
		}
		if !have {
			return &Error{Kind: KindAuth, Status: http.StatusUnauthorized, Msg: "the registry requires credentials"}
		}
		c.mu.Lock()
		c.basic = true
		c.mu.Unlock()
		return nil
	}
	return &Error{Kind: KindAuth, Status: http.StatusUnauthorized, Msg: "unauthorized without a supported challenge"}
}

// fetchToken runs the Docker token flow: GET realm?service=…&scope=… with Basic credentials when the registry has
// them, and caches the token for scope.
func (c *Client) fetchToken(ctx context.Context, params map[string]string, scope string) error {
	realm, err := url.Parse(params["realm"])
	if err != nil || realm.Host == "" {
		return &Error{Kind: KindBadResponse, Msg: "token challenge without a usable realm"}
	}
	// Credentials go to the realm, so an https registry must not send them to a plain-http realm.
	if realm.Scheme != "https" && !(realm.Scheme == "http" && c.ep.Scheme == "http") {
		return &Error{Kind: KindBadResponse, Msg: "token realm must use https"}
	}
	q := realm.Query()
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	reqScope := scope
	if reqScope == "" {
		reqScope = params["scope"]
	}
	if reqScope != "" {
		q.Set("scope", reqScope)
	}
	realm.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return &Error{Kind: KindBadResponse, Msg: err.Error()}
	}
	cr, have, err := c.credentials()
	if err != nil {
		return err
	}
	if have {
		req.SetBasicAuth(cr.Username, cr.Password)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return classifyNetErr(err)
	}
	defer resp.Body.Close()
	if err := statusError(resp); err != nil {
		var e *Error
		if errors.As(err, &e) && e.Kind == KindBadResponse && resp.StatusCode == http.StatusBadRequest {
			e.Kind = KindAuth
		}
		return err
	}
	var tr struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr); err != nil {
		return &Error{Kind: KindBadResponse, Msg: "token response: " + err.Error()}
	}
	tok := tr.Token
	if tok == "" {
		tok = tr.AccessToken
	}
	if tok == "" {
		return &Error{Kind: KindBadResponse, Msg: "token response without a token"}
	}
	ttl := time.Duration(tr.ExpiresIn) * time.Second
	if ttl < 60*time.Second {
		ttl = 60 * time.Second // the spec's minimum
	}
	c.mu.Lock()
	c.tokens[scope] = cachedToken{token: tok, expires: c.now().Add(ttl - 10*time.Second)}
	c.mu.Unlock()
	return nil
}

// do sends a request, answering one auth challenge. The caller closes the body and checks the status.
func (c *Client) do(ctx context.Context, method, u, scope string, hdr http.Header) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, u, nil)
		if err != nil {
			return nil, &Error{Kind: KindBadResponse, Msg: err.Error()}
		}
		for k, v := range hdr {
			req.Header[k] = v
		}
		if err := c.authorize(req, scope); err != nil {
			return nil, err
		}
		resp, err := c.hc.Do(req)
		if err != nil {
			return nil, classifyNetErr(err)
		}
		if resp.StatusCode != http.StatusUnauthorized || attempt == 1 {
			return resp, nil
		}
		chs := ParseChallenges(resp.Header.Values("WWW-Authenticate"))
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		c.mu.Lock()
		delete(c.tokens, scope)
		c.mu.Unlock()
		if err := c.handleChallenge(ctx, chs, scope); err != nil {
			return nil, err
		}
	}
}

func (c *Client) get(ctx context.Context, u, scope string, hdr http.Header) (*http.Response, error) {
	resp, err := c.do(ctx, http.MethodGet, u, scope, hdr)
	if err != nil {
		return nil, err
	}
	if err := statusError(resp); err != nil {
		resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

// --- API

// Ping checks reachability, TLS and credentials (GET /v2/, answering the auth challenge).
func (c *Client) Ping(ctx context.Context) error {
	resp, err := c.get(ctx, c.base(), "", nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// nextLink returns the rel="next" target of a Link header, resolved against cur. It must stay on the same origin.
func nextLink(cur *url.URL, link string) (string, error) {
	for _, part := range strings.Split(link, ",") {
		segs := strings.Split(part, ";")
		target := strings.TrimSpace(segs[0])
		if !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
			continue
		}
		next := false
		for _, p := range segs[1:] {
			k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
			if strings.EqualFold(k, "rel") && strings.Trim(v, `"`) == "next" {
				next = true
			}
		}
		if !next {
			continue
		}
		u, err := cur.Parse(target[1 : len(target)-1])
		if err != nil {
			return "", &Error{Kind: KindBadResponse, Msg: "bad Link header"}
		}
		if u.Scheme != cur.Scheme || u.Host != cur.Host {
			return "", &Error{Kind: KindBadResponse, Msg: "pagination link leaves the registry"}
		}
		return u.String(), nil
	}
	return "", nil
}

// list follows paginated list endpoints and returns the values of field from every page.
func (c *Client) list(ctx context.Context, u, scope, field string, limit int) ([]string, error) {
	var out []string
	for page := 0; u != "" && page < maxPages; page++ {
		resp, err := c.get(ctx, u, scope, http.Header{"Accept": {"application/json"}})
		if err != nil {
			return nil, err
		}
		var body map[string]json.RawMessage
		err = json.NewDecoder(io.LimitReader(resp.Body, maxListBytes)).Decode(&body)
		link := resp.Header.Get("Link")
		resp.Body.Close()
		if err != nil {
			return nil, &Error{Kind: KindBadResponse, Msg: "list response: " + err.Error()}
		}
		var items []string
		if raw := body[field]; len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &items); err != nil {
				return nil, &Error{Kind: KindBadResponse, Msg: "list response: " + err.Error()}
			}
		}
		out = append(out, items...)
		if len(out) >= limit {
			return out[:limit], nil
		}
		cur, _ := url.Parse(u)
		if u, err = nextLink(cur, link); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Tags lists all tags of an image path (following pagination).
func (c *Client) Tags(ctx context.Context, path string) ([]string, error) {
	repo := c.ep.Repo(path)
	return c.list(ctx, c.base()+repo+"/tags/list?n="+strconv.Itoa(pageSize), repoScope(repo), "tags", maxListItems)
}

// Catalog lists image paths under the registry's feed path through the _catalog API (up to limit entries).
// Docker Hub has no catalogue API.
func (c *Client) Catalog(ctx context.Context, limit int) ([]string, error) {
	if c.ep.dockerHub() {
		return nil, &Error{Kind: KindUnsupported, Msg: "Docker Hub has no catalogue API"}
	}
	if limit <= 0 || limit > maxListItems {
		limit = maxListItems
	}
	repos, err := c.list(ctx, c.base()+"_catalog?n="+strconv.Itoa(pageSize), "registry:catalog:*", "repositories", maxListItems)
	if err != nil {
		if e := (*Error)(nil); errors.As(err, &e) && (e.Kind == KindNotFound || e.Status == http.StatusMethodNotAllowed) {
			return nil, &Error{Kind: KindUnsupported, Msg: "the registry has no catalogue API"}
		}
		return nil, err
	}
	var out []string
	for _, r := range repos {
		path := r
		if c.ep.Prefix != "" {
			if !strings.HasPrefix(r, c.ep.Prefix+"/") {
				continue
			}
			path = r[len(c.ep.Prefix)+1:]
		}
		if ValidPath(path) {
			out = append(out, path)
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Manifest media types the client accepts.
const (
	MediaOCIIndex        = "application/vnd.oci.image.index.v1+json"
	MediaOCIManifest     = "application/vnd.oci.image.manifest.v1+json"
	MediaDockerList      = "application/vnd.docker.distribution.manifest.list.v2+json"
	MediaDockerManifest  = "application/vnd.docker.distribution.manifest.v2+json"
	acceptManifestHeader = MediaOCIIndex + ", " + MediaDockerList + ", " + MediaOCIManifest + ", " + MediaDockerManifest
)

func manifestURL(c *Client, repo, ref string) string {
	return c.base() + repo + "/manifests/" + url.PathEscape(ref)
}

// Digest returns the current manifest digest of path:ref without downloading layers (HEAD, GET as fallback).
// For multi-arch images it is the index digest, the same digest a runtime records for the tag.
func (c *Client) Digest(ctx context.Context, path, ref string) (string, error) {
	repo := c.ep.Repo(path)
	hdr := http.Header{"Accept": {acceptManifestHeader}}
	resp, err := c.do(ctx, http.MethodHead, manifestURL(c, repo, ref), repoScope(repo), hdr)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if err := statusError(resp); err == nil {
		if d := resp.Header.Get("Docker-Content-Digest"); validDigest(d) {
			return d, nil
		}
	} else if k := ErrorKind(err); k != KindBadResponse {
		return "", err
	}
	m, err := c.Manifest(ctx, path, ref)
	if err != nil {
		return "", err
	}
	return m.Digest, nil
}

func validDigest(d string) bool {
	h, ok := strings.CutPrefix(d, "sha256:")
	if !ok || len(h) != 64 {
		return false
	}
	_, err := hex.DecodeString(h)
	return err == nil
}

func sha256Digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// Manifest is a raw manifest or index.
type Manifest struct {
	MediaType string
	Digest    string
	Body      []byte
}

// Manifest fetches the manifest (or index) of path:ref; ref is a tag or a digest. A digest ref is verified.
func (c *Client) Manifest(ctx context.Context, path, ref string) (*Manifest, error) {
	repo := c.ep.Repo(path)
	resp, err := c.get(ctx, manifestURL(c, repo, ref), repoScope(repo), http.Header{"Accept": {acceptManifestHeader}})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return nil, classifyNetErr(err)
	}
	if len(b) > maxManifestBytes {
		return nil, &Error{Kind: KindBadResponse, Msg: "manifest too large"}
	}
	d := sha256Digest(b)
	if strings.HasPrefix(ref, "sha256:") && d != ref {
		return nil, &Error{Kind: KindBadResponse, Msg: "manifest digest mismatch"}
	}
	var head struct {
		MediaType     string `json:"mediaType"`
		SchemaVersion int    `json:"schemaVersion"`
	}
	_ = json.Unmarshal(b, &head)
	mt := head.MediaType
	if mt == "" {
		mt, _, _ = strings.Cut(resp.Header.Get("Content-Type"), ";")
	}
	if head.SchemaVersion == 1 {
		return nil, &Error{Kind: KindUnsupported, Msg: "schema 1 manifests are not supported"}
	}
	return &Manifest{MediaType: mt, Digest: d, Body: b}, nil
}

// Platform selects one image of a multi-arch index.
type Platform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Variant      string `json:"variant,omitempty"`
}

// DefaultPlatform is what the runtimes run (linux/amd64).
var DefaultPlatform = Platform{OS: "linux", Architecture: "amd64"}

func (p Platform) String() string {
	s := p.OS + "/" + p.Architecture
	if p.Variant != "" {
		s += "/" + p.Variant
	}
	return s
}

// ImageConfig is what the image config blob says about an image (labels drive metadata detection).
type ImageConfig struct {
	Digest   string // digest of the tag's manifest or index
	Labels   map[string]string
	Created  time.Time
	Platform Platform
}

type descriptor struct {
	MediaType string    `json:"mediaType"`
	Digest    string    `json:"digest"`
	Size      int64     `json:"size"`
	Platform  *Platform `json:"platform"`
}

// ImageConfig reads the image config of path:ref for platform through manifest + config blob (no pull).
func (c *Client) ImageConfig(ctx context.Context, path, ref string, platform Platform) (*ImageConfig, error) {
	m, err := c.Manifest(ctx, path, ref)
	if err != nil {
		return nil, err
	}
	top := m.Digest
	if m.MediaType == MediaOCIIndex || m.MediaType == MediaDockerList {
		var idx struct {
			Manifests []descriptor `json:"manifests"`
		}
		if err := json.Unmarshal(m.Body, &idx); err != nil {
			return nil, &Error{Kind: KindBadResponse, Msg: "index: " + err.Error()}
		}
		var pick *descriptor
		for i := range idx.Manifests {
			d := &idx.Manifests[i]
			if d.Platform == nil || d.Platform.OS != platform.OS || d.Platform.Architecture != platform.Architecture {
				continue
			}
			if platform.Variant != "" && d.Platform.Variant != platform.Variant {
				continue
			}
			pick = d
			break
		}
		if pick == nil || !validDigest(pick.Digest) {
			return nil, &Error{Kind: KindNotFound, Msg: "no " + platform.String() + " image in the index"}
		}
		if m, err = c.Manifest(ctx, path, pick.Digest); err != nil {
			return nil, err
		}
	}
	var man struct {
		Config descriptor `json:"config"`
	}
	if err := json.Unmarshal(m.Body, &man); err != nil || !validDigest(man.Config.Digest) {
		return nil, &Error{Kind: KindBadResponse, Msg: "manifest without a config descriptor"}
	}
	if man.Config.Size > maxConfigBytes {
		return nil, &Error{Kind: KindBadResponse, Msg: "image config too large"}
	}
	repo := c.ep.Repo(path)
	resp, err := c.get(ctx, c.base()+repo+"/blobs/"+man.Config.Digest, repoScope(repo), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxConfigBytes+1))
	if err != nil {
		return nil, classifyNetErr(err)
	}
	if len(b) > maxConfigBytes || sha256Digest(b) != man.Config.Digest {
		return nil, &Error{Kind: KindBadResponse, Msg: "image config digest mismatch"}
	}
	var cfg struct {
		Created      time.Time `json:"created"`
		OS           string    `json:"os"`
		Architecture string    `json:"architecture"`
		Variant      string    `json:"variant"`
		Config       struct {
			Labels map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, &Error{Kind: KindBadResponse, Msg: "image config: " + err.Error()}
	}
	if cfg.Config.Labels == nil {
		cfg.Config.Labels = map[string]string{}
	}
	return &ImageConfig{Digest: top, Labels: cfg.Config.Labels, Created: cfg.Created,
		Platform: Platform{OS: cfg.OS, Architecture: cfg.Architecture, Variant: cfg.Variant}}, nil
}
