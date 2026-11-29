package app

import (
	"reflect"
	"testing"
)

func TestSelectEOLRemovals(t *testing.T) {
	repo := "registry:5000/airlock/ansible"
	tags := []eolTag{
		{ImageID: 1, Registry: "local", Path: "ansible", Repo: repo, Tag: "2.13", Digest: "sha256:a", EOLPassed: true},
		{ImageID: 1, Registry: "local", Path: "ansible", Repo: repo, Tag: "2.12", Digest: "sha256:b", EOLPassed: true},
		{ImageID: 1, Registry: "local", Path: "ansible", Repo: repo, Tag: "2.11", Digest: "sha256:c", EOLPassed: true},
		{ImageID: 1, Registry: "local", Path: "ansible", Repo: repo, Tag: "2.10", Digest: "sha256:d", EOLPassed: true, Removed: true},
		{ImageID: 1, Registry: "local", Path: "ansible", Repo: repo, Tag: "2.9", Digest: "", EOLPassed: true},
		// production still points to 2.11's digest: only the 2.11 tag reference may go.
		{ImageID: 1, Registry: "local", Path: "ansible", Repo: repo, Tag: "production", Digest: "sha256:c"},
		{ImageID: 1, Registry: "local", Path: "ansible", Repo: repo, Tag: "2.18", Digest: "sha256:e"},
	}
	used := []sessionUse{
		{Registry: "local", Path: "ansible", Tag: "2.13", Digest: "sha256:a"},   // running on the EOL tag
		{Registry: "local", Path: "ansible", Tag: "latest", Digest: "sha256:b"}, // latest pinned to 2.12's digest
		{Registry: "other", Path: "ansible", Tag: "2.9"},                        // another registry: no match
	}
	got := map[string][]string{}
	for _, r := range selectEOLRemovals(tags, used) {
		got[r.Tag.Tag] = r.Refs
	}
	want := map[string][]string{
		"2.11": {repo + ":2.11"},
		"2.9":  {repo + ":2.9"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("removals:\n got %v\nwant %v", got, want)
	}
	// Once the session on 2.13 ends, its tag and digest go too.
	got = map[string][]string{}
	for _, r := range selectEOLRemovals(tags[:1], nil) {
		got[r.Tag.Tag] = r.Refs
	}
	if !reflect.DeepEqual(got, map[string][]string{"2.13": {repo + ":2.13", repo + "@sha256:a"}}) {
		t.Errorf("unused: %v", got)
	}
}

func TestTagHint(t *testing.T) {
	cases := []struct {
		t    AdminTag
		want string
	}{
		{AdminTag{State: "approved", Source: "rule", SourceDetail: `^\d+\.\d+$`}, `auto-approved by rule ^\d+\.\d+$`},
		{AdminTag{State: "approved", Source: "rule", SourceDetail: `^\d+\.\d+$`, Deprecated: true, DeprecatedSource: "rule", DeprecatedDetail: "keep newest 4"},
			`auto-approved by rule ^\d+\.\d+$ · auto-deprecated: keep newest 4`},
		{AdminTag{State: "approved", Source: "tracked"}, "tracked moving tag"},
		{AdminTag{State: "approved", Source: "admin", SourceDetail: "admin"}, "approved by admin"},
		{AdminTag{State: "approved", Source: "config", Deprecated: true, DeprecatedSource: "config"}, "pinned in the config file · deprecated in the config file"},
		{AdminTag{State: "discovered", Source: "discovery"}, ""},
	}
	for _, c := range cases {
		if got := tagHint(&c.t); got != c.want {
			t.Errorf("hint %+v: %q, want %q", c.t, got, c.want)
		}
	}
}
