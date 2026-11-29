package registry

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseChallenges(t *testing.T) {
	chs := ParseChallenges([]string{
		`Bearer realm="https://auth.docker.io/token",service="registry.docker.io",scope="repository:library/alpine:pull"`,
		`Basic realm="Harbor, \"quoted\"" , Bearer realm=https://h/t`,
	})
	if len(chs) != 3 {
		t.Fatalf("got %d challenges: %+v", len(chs), chs)
	}
	if chs[0].Scheme != "bearer" || chs[0].Params["realm"] != "https://auth.docker.io/token" ||
		chs[0].Params["service"] != "registry.docker.io" || chs[0].Params["scope"] != "repository:library/alpine:pull" {
		t.Errorf("bearer: %+v", chs[0])
	}
	if chs[1].Scheme != "basic" || chs[1].Params["realm"] != `Harbor, "quoted"` {
		t.Errorf("basic: %+v", chs[1])
	}
	if chs[2].Scheme != "bearer" || chs[2].Params["realm"] != "https://h/t" {
		t.Errorf("unquoted: %+v", chs[2])
	}
}

func TestParseURLAndReferences(t *testing.T) {
	cases := []struct {
		in, str, prefix, ref, api string
	}{
		{"proget.example.com/docker-ops/", "proget.example.com/docker-ops", "proget.example.com/docker-ops/", "proget.example.com/docker-ops/airlock/ansible", "proget.example.com"},
		{"http://registry:5000/airlock", "http://registry:5000/airlock", "registry:5000/airlock/", "registry:5000/airlock/airlock/ansible", "registry:5000"},
		{"https://Harbor.Example.com", "harbor.example.com", "harbor.example.com/", "harbor.example.com/airlock/ansible", "harbor.example.com"},
		{"docker.io", "docker.io", "docker.io/", "docker.io/airlock/ansible", "registry-1.docker.io"},
	}
	for _, c := range cases {
		e, err := ParseURL(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if e.String() != c.str || e.RefPrefix() != c.prefix || e.Reference("airlock/ansible") != c.ref || e.APIHost() != c.api {
			t.Errorf("%s: got %s %s %s %s", c.in, e.String(), e.RefPrefix(), e.Reference("airlock/ansible"), e.APIHost())
		}
		if p, ok := e.PathOf(c.ref); !ok || p != "airlock/ansible" {
			t.Errorf("%s: PathOf(%s) = %q %v", c.in, c.ref, p, ok)
		}
	}
	hub, _ := ParseURL("docker.io")
	if hub.Reference("alpine") != "docker.io/library/alpine" || hub.Repo("alpine") != "library/alpine" {
		t.Errorf("docker hub official image: %s", hub.Reference("alpine"))
	}
	if p, ok := hub.PathOf("docker.io/library/alpine"); !ok || p != "alpine" {
		t.Errorf("hub PathOf: %q %v", p, ok)
	}
	ops, _ := ParseURL("proget.example.com/docker-ops")
	if _, ok := ops.PathOf("proget.example.com/docker-dev/airlock/x"); ok {
		t.Error("PathOf matched another feed")
	}
	for _, bad := range []string{"ftp://x", "user@host/x", "host/UPPER", "host/a//b", "", "host?x=1", "-host"} {
		if _, err := ParseURL(bad); err == nil {
			t.Errorf("ParseURL(%q) accepted", bad)
		}
	}
	if !ValidKey("proget-ops") || ValidKey("Proget") || ValidKey("1x") || ValidPath("a//b") || !ValidPath("airlock/ansible-ee") {
		t.Error("ValidKey/ValidPath")
	}
}

// Two feeds on one host, each with its own login and a path-scoped token: credentials are picked by registry key.
func TestTokenFlowTwoFeedsOneHost(t *testing.T) {
	ctx := context.Background()
	f := newFake(t, "token")
	f.Users["ops-bot"], f.Users["dev-bot"] = "ops-secret", "dev-secret"
	f.Access["ops-bot"], f.Access["dev-bot"] = "docker-ops/", "docker-dev/"
	f.AddImage("docker-ops/airlock/ansible", "2.18", nil)
	f.AddImage("docker-dev/airlock/ansible", "2.19-rc1", nil)

	ops := f.client(t, "docker-ops", AuthToken, "ops-bot", "ops-secret")
	dev := f.client(t, "docker-dev", AuthToken, "dev-bot", "dev-secret")
	if tags, err := ops.Tags(ctx, "airlock/ansible"); err != nil || !reflect.DeepEqual(tags, []string{"2.18"}) {
		t.Fatalf("ops tags: %v %v", tags, err)
	}
	if tags, err := dev.Tags(ctx, "airlock/ansible"); err != nil || !reflect.DeepEqual(tags, []string{"2.19-rc1"}) {
		t.Fatalf("dev tags: %v %v", tags, err)
	}
	// The ops login can't read the dev feed.
	wrong := f.client(t, "docker-dev", AuthToken, "ops-bot", "ops-secret")
	if _, err := wrong.Tags(ctx, "airlock/ansible"); ErrorKind(err) != KindAuth {
		t.Fatalf("ops creds on dev feed: %v", err)
	}
	// A bad password fails at the token server.
	bad := f.client(t, "docker-ops", AuthToken, "ops-bot", "nope")
	if _, err := bad.Tags(ctx, "airlock/ansible"); ErrorKind(err) != KindAuth {
		t.Fatalf("bad password: %v", err)
	}
	// Tokens are cached per scope.
	before := f.TokenRequests()
	if _, err := ops.Tags(ctx, "airlock/ansible"); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.Digest(ctx, "airlock/ansible", "2.18"); err != nil {
		t.Fatal(err)
	}
	if f.TokenRequests() != before {
		t.Errorf("token not reused: %d new token requests", f.TokenRequests()-before)
	}
	// An expired token is refreshed.
	ops.now = func() time.Time { return time.Now().Add(time.Hour) }
	if _, err := ops.Tags(ctx, "airlock/ansible"); err != nil || f.TokenRequests() != before+1 {
		t.Errorf("expired token: err=%v requests=%d", err, f.TokenRequests()-before)
	}
	// Ping answers the challenge without a scope.
	if err := dev.Ping(ctx); err != nil {
		t.Errorf("ping: %v", err)
	}
}

func TestTagsPagination(t *testing.T) {
	ctx := context.Background()
	f := newFake(t, "anonymous")
	f.PageSize = 2
	for _, tg := range []string{"1.0", "1.1", "1.2", "2.0", "latest"} {
		f.AddImage("airlock/base", tg, nil)
	}
	c := f.client(t, "airlock", AuthAnonymous, "", "")
	tags, err := c.Tags(ctx, "base")
	if err != nil || !reflect.DeepEqual(tags, []string{"1.0", "1.1", "1.2", "2.0", "latest"}) {
		t.Fatalf("tags: %v %v", tags, err)
	}
	if _, err := c.Tags(ctx, "missing"); ErrorKind(err) != KindNotFound {
		t.Errorf("missing repo: %v", err)
	}
}

func TestNextLinkStaysOnOrigin(t *testing.T) {
	cur, _ := http.NewRequest("GET", "https://r.example.com/v2/a/tags/list?n=2", nil)
	if u, err := nextLink(cur.URL, `</v2/a/tags/list?n=2&last=b>; rel="next"`); err != nil || u != "https://r.example.com/v2/a/tags/list?n=2&last=b" {
		t.Errorf("relative: %q %v", u, err)
	}
	if _, err := nextLink(cur.URL, `<https://evil.example.com/v2/a/tags/list>; rel="next"`); err == nil {
		t.Error("cross-origin pagination link accepted")
	}
	if u, _ := nextLink(cur.URL, `<https://r.example.com/x>; rel="prev"`); u != "" {
		t.Error("non-next link followed")
	}
}

func TestBasicAuth(t *testing.T) {
	ctx := context.Background()
	f := newFake(t, "basic")
	f.Users["airlock"] = "pw"
	f.Access["airlock"] = ""
	f.AddImage("airlock/base", "1.0", nil)
	if _, err := f.client(t, "airlock", AuthBasic, "airlock", "pw").Tags(ctx, "base"); err != nil {
		t.Fatalf("basic: %v", err)
	}
	if _, err := f.client(t, "airlock", AuthBasic, "airlock", "bad").Tags(ctx, "base"); ErrorKind(err) != KindAuth {
		t.Errorf("bad password: %v", err)
	}
	if _, err := f.client(t, "airlock", AuthAnonymous, "", "").Tags(ctx, "base"); ErrorKind(err) != KindAuth {
		t.Errorf("anonymous on a basic registry: %v", err)
	}
	// Credentials that can't be read (missing file, lost key) are reported as such.
	ep, _ := ParseURL("http://" + f.Host() + "/airlock")
	c, _ := New(Options{Key: "x", Endpoint: ep, Auth: AuthBasic, Creds: func() (Creds, error) { return Creds{}, errors.New("key missing") }})
	if _, err := c.Tags(ctx, "base"); ErrorKind(err) != KindCredentials {
		t.Errorf("unreadable credentials: %v", err)
	}
}

func TestAnonymousTokenFlow(t *testing.T) {
	f := newFake(t, "token")
	f.Access[""] = "library/"
	f.AddImage("library/alpine", "3.20", nil)
	c := f.client(t, "library", AuthToken, "", "")
	if tags, err := c.Tags(context.Background(), "alpine"); err != nil || len(tags) != 1 {
		t.Fatalf("anonymous token: %v %v", tags, err)
	}
}

func TestImageConfigAndDigest(t *testing.T) {
	ctx := context.Background()
	f := newFake(t, "token")
	f.Users["bot"] = "pw"
	f.Access["bot"] = "airlock/"
	labels := map[string]string{"airlock.description": "Ansible toolbox", "airlock.tools": "ansible,git", "org.opencontainers.image.version": "2.18"}
	idx := f.AddImage("airlock/ansible", "2.18", labels, "linux/arm64", "linux/amd64")
	single := f.AddImage("airlock/base", "1.0", map[string]string{"airlock.version": "1.0"})
	c := f.client(t, "", AuthToken, "bot", "pw")

	ic, err := c.ImageConfig(ctx, "airlock/ansible", "2.18", DefaultPlatform)
	if err != nil {
		t.Fatal(err)
	}
	if ic.Digest != idx || ic.Labels["airlock.description"] != "Ansible toolbox" || ic.Platform != DefaultPlatform || ic.Created.IsZero() {
		t.Errorf("index config: %+v", ic)
	}
	if _, err := c.ImageConfig(ctx, "airlock/ansible", "2.18", Platform{OS: "linux", Architecture: "s390x"}); ErrorKind(err) != KindNotFound {
		t.Errorf("missing platform: %v", err)
	}
	if ic, err := c.ImageConfig(ctx, "airlock/base", "1.0", DefaultPlatform); err != nil || ic.Labels["airlock.version"] != "1.0" || ic.Digest != single {
		t.Errorf("single manifest: %+v %v", ic, err)
	}
	if d, err := c.Digest(ctx, "airlock/ansible", "2.18"); err != nil || d != idx {
		t.Errorf("digest: %s %v", d, err)
	}
	if _, err := c.Digest(ctx, "airlock/ansible", "nope"); ErrorKind(err) != KindNotFound {
		t.Errorf("unknown tag: %v", err)
	}
}

// Blob downloads that redirect to another host (CDN, S3) must not carry the registry credentials.
func TestRedirectDropsAuthorization(t *testing.T) {
	f := newFake(t, "basic")
	f.Users["bot"] = "pw"
	f.Access["bot"] = ""
	f.AddImage("airlock/base", "1.0", map[string]string{"a": "b"})
	var seen []string
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		if b, ok := f.Repos["airlock/base"].Blobs[strings.TrimPrefix(r.URL.Path, "/blob/")]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer cdn.Close()
	// Same machine, different host name: net/http compares host names when deciding to forward credentials.
	f.BlobRedirect = strings.Replace(cdn.URL, "127.0.0.1", "localhost", 1)
	ic, err := f.client(t, "airlock", AuthBasic, "bot", "pw").ImageConfig(context.Background(), "base", "1.0", DefaultPlatform)
	if err != nil || ic.Labels["a"] != "b" {
		t.Fatalf("redirected blob: %+v %v", ic, err)
	}
	if len(seen) != 1 || seen[0] != "" {
		t.Errorf("Authorization leaked to the redirect target: %q", seen)
	}
}

func TestCustomCA(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	ep, err := ParseURL(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := New(Options{Key: "x", Endpoint: ep})
	if err := plain.Ping(context.Background()); ErrorKind(err) != KindTLS {
		t.Errorf("untrusted certificate: %v", err)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	trusted, err := New(Options{Key: "x", Endpoint: ep, CAPEM: ca})
	if err != nil {
		t.Fatal(err)
	}
	if err := trusted.Ping(context.Background()); err != nil {
		t.Errorf("custom CA: %v", err)
	}
	if _, err := New(Options{Key: "x", Endpoint: ep, CAPEM: []byte("not pem")}); err == nil {
		t.Error("bad CA accepted")
	}
}

func TestRateLimitAndHTTPRealm(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		http.Error(w, `{"errors":[{"code":"TOOMANYREQUESTS","message":"pull rate limit"}]}`, http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ep, _ := ParseURL(srv.URL)
	c, _ := New(Options{Key: "x", Endpoint: ep})
	err := c.Ping(context.Background())
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindRateLimited || e.RetryAfter != 30*time.Second || !strings.Contains(e.Msg, "pull rate limit") {
		t.Errorf("rate limit: %v", err)
	}
	// An https registry must not send credentials to a plain-http realm.
	hs, _ := New(Options{Key: "x", Endpoint: Endpoint{Scheme: "https", Host: "r.example.com"}, Auth: AuthToken,
		Creds: func() (Creds, error) { return Creds{"u", "p"}, nil }})
	if err := hs.fetchToken(context.Background(), map[string]string{"realm": "http://evil.example.com/token"}, ""); err == nil {
		t.Error("plain-http realm accepted for an https registry")
	}
}

func TestCatalog(t *testing.T) {
	ctx := context.Background()
	f := newFake(t, "token")
	f.Users["bot"] = "pw"
	f.PageSize = 2
	f.Catalog = []string{"docker-ops/airlock/ansible", "docker-ops/airlock/base", "docker-dev/airlock/x", "docker-ops/tools/kubectl"}
	c := f.client(t, "docker-ops", AuthToken, "bot", "pw")
	got, err := c.Catalog(ctx, 0)
	if err != nil || !reflect.DeepEqual(got, []string{"airlock/ansible", "airlock/base", "tools/kubectl"}) {
		t.Fatalf("catalog: %v %v", got, err)
	}
	if got, _ := c.Catalog(ctx, 1); len(got) != 1 {
		t.Errorf("limit: %v", got)
	}
	hub, _ := New(Options{Key: "hub", Endpoint: Endpoint{Scheme: "https", Host: "docker.io"}})
	if _, err := hub.Catalog(ctx, 0); ErrorKind(err) != KindUnsupported {
		t.Errorf("docker hub catalog: %v", err)
	}
}
