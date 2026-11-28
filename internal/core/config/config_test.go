package config

import (
	"strings"
	"testing"
)

const sample = `{
  // demo
  "registry": {"allow": ["registry:5000/"]},
  "settings": {"session.idle_timeout": "300s", /* inline */ "motd": "hi // there"},
  "users": [{"username": "alice", "roles": ["user"], "password_file": "/x"}],
  "images": [{"name": "base", "repository": "registry:5000/airlock/base",
              "tags": [{"tag": "latest"}, {"tag": "1.0", "deprecated": true, "eol": "2027-01-31"}]}]
}`

func TestParse(t *testing.T) {
	f, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Settings["session.idle_timeout"]) != `"5m"` || string(f.Settings["motd"]) != `"hi // there"` {
		t.Fatalf("settings not normalized: %s", f.Settings["session.idle_timeout"])
	}
	if f.Runtime.Driver != "docker" || len(f.Storage.Pools) != 1 || f.Storage.Pools[0].Name != "main" {
		t.Fatal("defaults")
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"unknown setting": `{"settings": {"nope": 1}}`,
		"bad user":        `{"users": [{"username": "Al ice"}]}`,
		"dup image":       `{"images": [{"name":"a","repository":"r/a"},{"name":"a","repository":"r/a"}]}`,
		"registry":        `{"registry":{"allow":["registry:5000/"]},"images":[{"name":"a","repository":"docker.io/x"}]}`,
		"repo with tag":   `{"images":[{"name":"a","repository":"r/a:1"}]}`,
		"eol":             `{"images":[{"name":"a","repository":"r/a","tags":[{"tag":"1","eol":"31.12.2026"}]}]}`,
		"unknown field":   `{"userz": []}`,
		"two pools":       `{"storage":{"pools":[{"name":"a"},{"name":"b"}]}}`,
	}
	for name, in := range cases {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestRepository(t *testing.T) {
	for _, r := range []string{"registry:5000/airlock/base", "ghcr.io/org/img", "alpine"} {
		if !ValidRepository(r) {
			t.Error(r)
		}
	}
	for _, r := range []string{"registry:5000/airlock/base:1", "x@sha256:abc", strings.Repeat("a", 300), "UPPER/x"} {
		if ValidRepository(r) {
			t.Error(r)
		}
	}
}
