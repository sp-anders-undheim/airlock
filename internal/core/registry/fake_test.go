package registry

import (
	"strings"
	"testing"

	"airlock/internal/core/registry/registrytest"
)

// fakeRegistry wraps the shared fake (registrytest) with a client constructor.
type fakeRegistry struct{ *registrytest.Fake }

func newFake(t *testing.T, mode string) *fakeRegistry {
	return &fakeRegistry{registrytest.New(t, mode)}
}

func (f *fakeRegistry) client(t *testing.T, feed, auth, user, pw string) *Client {
	t.Helper()
	ep, err := ParseURL("http://" + f.Host() + "/" + feed)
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
