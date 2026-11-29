package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"airlock/internal/core/registry"
)

func regRow(t *testing.T, key, url string, allowCustom bool) *regEntry {
	t.Helper()
	ep, err := registry.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	return &regEntry{row: &registryRow{Key: key, URL: url, Endpoint: ep, AllowCustom: allowCustom}}
}

func TestPickRegistryLongestPrefix(t *testing.T) {
	regs := map[string]*regEntry{
		"host":     regRow(t, "host", "proget.example.com", true),
		"ops":      regRow(t, "ops", "proget.example.com/docker-ops", true),
		"dev":      regRow(t, "dev", "proget.example.com/docker-dev", false),
		"hub":      regRow(t, "hub", "docker.io", true),
		"registry": regRow(t, "registry", "http://registry:5000/airlock", true),
	}
	cases := []struct{ ref, key, path string }{
		{"proget.example.com/docker-ops/airlock/ansible", "ops", "airlock/ansible"},
		{"proget.example.com/other/x", "host", "other/x"},
		// dev doesn't allow custom paths; the host-wide registry still matches.
		{"proget.example.com/docker-dev/x", "host", "docker-dev/x"},
		{"docker.io/library/alpine", "hub", "alpine"},
		{"registry:5000/airlock/base", "registry", "base"},
	}
	for _, c := range cases {
		k, p, ok := pickRegistry(regs, c.ref)
		if !ok || k != c.key || p != c.path {
			t.Errorf("%s: got %s %s %v, want %s %s", c.ref, k, p, ok, c.key, c.path)
		}
	}
	if _, _, ok := pickRegistry(regs, "ghcr.io/org/img"); ok {
		t.Error("unknown registry matched")
	}
}

func TestCredsForSources(t *testing.T) {
	dir := t.TempDir()
	pwFile := filepath.Join(dir, "pw")
	_ = os.WriteFile(pwFile, []byte("from-file\n"), 0o600)
	kr, _ := registry.NewKeyring(bytes.Repeat([]byte{7}, 32))
	enc, _ := kr.Seal([]byte("from-ui"), "harbor-sec")
	a := &App{Keyring: kr}

	if a.credsFor(&registryRow{Key: "hub", Auth: registry.AuthAnonymous, Username: "ignored"}) != nil {
		t.Error("anonymous registry has credentials")
	}
	cr, err := a.credsFor(&registryRow{Key: "local", Auth: registry.AuthBasic, Username: "airlock", PasswordFile: pwFile})()
	if err != nil || cr.Password != "from-file" || cr.Username != "airlock" {
		t.Errorf("file: %+v %v", cr, err)
	}
	_, err = a.credsFor(&registryRow{Key: "local", Auth: registry.AuthBasic, Username: "u", PasswordFile: filepath.Join(dir, "gone")})()
	if err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("missing file: %v", err)
	}
	ui := &registryRow{Key: "harbor-sec", Auth: registry.AuthToken, Username: "robot$airlock", SecretEnc: enc}
	if cr, err := a.credsFor(ui)(); err != nil || cr.Password != "from-ui" {
		t.Errorf("ui: %+v %v", cr, err)
	}
	// Lost key: the Core still works, the credential is reported as unreadable.
	other, _ := registry.NewKeyring(bytes.Repeat([]byte{8}, 32))
	for _, b := range []*App{{Keyring: other}, {}} {
		if _, err := b.credsFor(ui)(); !errors.Is(err, registry.ErrKeyMissing) {
			t.Errorf("lost key: %v", err)
		}
	}
	if registryErrKind(&registry.Error{Kind: registry.KindCredentials, Err: registry.ErrKeyMissing}) != "key_missing" {
		t.Error("key_missing status")
	}
}

func TestAdminRegistryViewHasNoSecret(t *testing.T) {
	kr, _ := registry.NewKeyring(bytes.Repeat([]byte{7}, 32))
	enc, _ := kr.Seal([]byte("hunter2-token"), "harbor-sec")
	ep, _ := registry.ParseURL("harbor.example.com/airlock")
	r := &registryRow{Key: "harbor-sec", URL: ep.String(), Endpoint: ep, Auth: registry.AuthToken, Username: "robot",
		SecretEnc: enc, SecretKeyID: kr.KeyID(), CAPEM: "-----BEGIN CERTIFICATE-----", ManagedBy: "ui"}
	b, _ := json.Marshal(r.toAdmin(2))
	if bytes.Contains(b, []byte("hunter2")) || bytes.Contains(b, enc) || strings.Contains(string(b), "secret") {
		t.Fatalf("secret in admin view: %s", b)
	}
	v := r.toAdmin(2)
	if !v.Credential.Set || v.Credential.Source != "ui" || v.CA != "custom" || v.Host != "harbor.example.com" || v.FeedPath != "airlock" {
		t.Errorf("view: %+v", v)
	}
	f := (&registryRow{Key: "local", Auth: registry.AuthBasic, PasswordFile: "/secrets/registry_password"}).toAdmin(0)
	if f.Credential.Source != "file" || f.Credential.File != "/secrets/registry_password" {
		t.Errorf("file credential: %+v", f.Credential)
	}
}

func TestRegistryChanges(t *testing.T) {
	old := &registryRow{URL: "a", Auth: "basic", Username: "u", SecretEnc: []byte{1}, Catalog: true}
	cur := &registryRow{URL: "b", Auth: "basic", Username: "u", SecretEnc: []byte{2}, Catalog: false}
	got := strings.Join(registryChanges(old, cur, true), ",")
	if got != "url,credential,catalog" {
		t.Errorf("changes: %s", got)
	}
	if len(registryChanges(old, old, false)) != 0 {
		t.Error("no change reported as change")
	}
}
