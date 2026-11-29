package catalogue

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"airlock/internal/core/registry"
	"airlock/internal/core/registry/registrytest"
)

func fakeClient(t *testing.T, f *registrytest.Fake, user, pw string) *registry.Client {
	t.Helper()
	ep, err := registry.ParseURL("http://" + f.Host() + "/airlock")
	if err != nil {
		t.Fatal(err)
	}
	var creds registry.CredsFunc
	if user != "" {
		creds = func() (registry.Creds, error) { return registry.Creds{Username: user, Password: pw}, nil }
	}
	c, err := registry.New(registry.Options{Key: "local", Endpoint: ep, Auth: "token", Creds: creds})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDiscoverAgainstFakeRegistry(t *testing.T) {
	f := registrytest.New(t, "token")
	f.Users["bot"] = "pw"
	f.Access["bot"] = "airlock/"
	f.PageSize = 2 // several pages of tags/list
	for i := 0; i < 5; i++ {
		f.AddImage("airlock/ansible", fmt.Sprintf("2.%d", 10+i), map[string]string{LabelVersion: fmt.Sprintf("2.%d.0", 10+i), "noise": "x"})
	}
	f.AddImage("airlock/ansible", "latest", map[string]string{LabelVersion: "2.14.0"})
	for i := 0; i < 3; i++ {
		f.AddImage("airlock/ansible", fmt.Sprintf("sha-%d", i), nil)
	}
	c := fakeClient(t, f, "bot", "pw")
	r := mustRules(t, Rules{ReleasePreset: PresetXY, Tracked: []string{"latest"}, IgnorePattern: `^sha-`})
	ctx := context.Background()

	d, err := Discover(ctx, c, "ansible", map[string]bool{"2.10": true}, r, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.RegistryTags) != 9 {
		t.Fatalf("pagination: %d tags", len(d.RegistryTags))
	}
	got := map[string]NewTag{}
	for _, n := range d.New {
		got[n.Tag] = n
	}
	// Ignored tags are stored without any config fetch; tracked first, then the newest versions up to the bound.
	for _, tag := range []string{"sha-0", "sha-1", "sha-2"} {
		if !got[tag].Ignored {
			t.Errorf("%s not ignored", tag)
		}
	}
	for _, tag := range []string{"latest", "2.14", "2.13"} {
		n, ok := got[tag]
		if !ok || n.Ignored || n.Digest == "" || n.Created.IsZero() {
			t.Errorf("%s not fetched: %+v", tag, n)
		}
	}
	if got["2.14"].Version != "2.14.0" || got["2.14"].Labels["noise"] != "" {
		t.Errorf("labels: %+v", got["2.14"])
	}
	if _, ok := got["2.10"]; ok || d.Deferred != 2 {
		t.Errorf("known tag listed or deferred wrong: deferred=%d", d.Deferred)
	}

	// Rate limit during config fetches: what was read is kept, the rest deferred, the error returned.
	known := map[string]bool{}
	for _, tag := range d.RegistryTags {
		known[tag] = true
	}
	delete(known, "2.11")
	delete(known, "2.12")
	f.AddImage("airlock/ansible", "2.15", nil)
	delete(known, "2.15")
	before := f.Requests("manifests")
	f.RateLimit(0, 0)
	d2, err := Discover(ctx, &limitAfterTags{c: c, f: f}, "ansible", known, r, 10)
	if registry.ErrorKind(err) != registry.KindRateLimited {
		t.Fatalf("want rate_limited, got %v", err)
	}
	if e := (*registry.Error)(nil); !errors.As(err, &e) || e.RetryAfter.Seconds() != 30 {
		t.Errorf("Retry-After not kept: %v", err)
	}
	if len(d2.New) != 0 || d2.Deferred != 3 || f.Requests("manifests") != before {
		t.Errorf("rate limited run: new=%d deferred=%d manifests=%d", len(d2.New), d2.Deferred, f.Requests("manifests")-before)
	}

	// Auth failure on the tag list is returned as auth_failed.
	if _, err := Discover(ctx, fakeClient(t, f, "bot", "wrong"), "ansible", nil, r, 3); registry.ErrorKind(err) != registry.KindAuth {
		t.Errorf("want auth_failed, got %v", err)
	}
	// Unknown path: not_found.
	if _, err := Discover(ctx, c, "nope", nil, r, 3); registry.ErrorKind(err) != registry.KindNotFound {
		t.Errorf("want not_found, got %v", err)
	}
}

// limitAfterTags rate-limits the registry right after the tag list, so the first config fetch gets a 429.
type limitAfterTags struct {
	c *registry.Client
	f *registrytest.Fake
}

func (l *limitAfterTags) Tags(ctx context.Context, path string) ([]string, error) {
	tags, err := l.c.Tags(ctx, path)
	l.f.RateLimit(1, 30)
	return tags, err
}

func (l *limitAfterTags) ImageConfig(ctx context.Context, path, ref string, p registry.Platform) (*registry.ImageConfig, error) {
	return l.c.ImageConfig(ctx, path, ref, p)
}
