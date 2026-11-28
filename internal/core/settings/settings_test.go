package settings

import (
	"encoding/json"
	"testing"
	"time"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestPrecedence(t *testing.T) {
	// default
	r := Resolve("session.idle_timeout", nil, nil)
	if r.Source != "default" || string(r.Value) != `"8h"` || r.Locked {
		t.Fatalf("%+v", r)
	}
	// UI value
	r = Resolve("session.idle_timeout", nil, raw(`"2h"`))
	if r.Source != "ui" || string(r.Value) != `"2h"` || r.Locked {
		t.Fatalf("%+v", r)
	}
	// config wins, locks, and shadows the UI value
	r = Resolve("session.idle_timeout", raw(`"5m"`), raw(`"2h"`))
	if r.Source != "config" || string(r.Value) != `"5m"` || !r.Locked || string(r.Shadowed) != `"2h"` {
		t.Fatalf("%+v", r)
	}
	// removed from config: falls back to the shadowed UI value
	r = Resolve("session.idle_timeout", nil, raw(`"2h"`))
	if r.Source != "ui" || string(r.Value) != `"2h"` {
		t.Fatalf("%+v", r)
	}
	// config without UI value: nothing shadowed
	r = Resolve("motd", raw(`"hi"`), nil)
	if r.Shadowed != nil || !r.Locked {
		t.Fatalf("%+v", r)
	}
}

func TestDiffConfig(t *testing.T) {
	old := map[string]json.RawMessage{"a": raw(`1`), "b": raw(`"x"`), "c": raw(`true`)}
	nw := map[string]json.RawMessage{"a": raw(` 1 `), "b": raw(`"y"`), "d": raw(`2`)}
	ch := DiffConfig(old, nw)
	want := map[string]string{"b": "changed", "c": "removed", "d": "set"}
	if len(ch) != 3 {
		t.Fatalf("%+v", ch)
	}
	for _, c := range ch {
		if want[c.Key] != c.Kind {
			t.Errorf("%s: %s", c.Key, c.Kind)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := map[string]string{
		"session.idle_policy":           `"keep-running"`,
		"session.idle_timeout":          `"5m"`,
		"session.retention":             `"7d"`,
		"keys.max_per_user":             `12`,
		"quota.default.cpus":            `1.5`,
		"quota.user.alice.home_gib":     `20`,
		"quota.user.carol.jensen.cpus":  `2`,
		"quota.role.admin.max_sessions": `null`,
		"motd":                          `"Maintenance Sat"`,
	}
	for k, v := range ok {
		if _, err := Validate(k, raw(v)); err != nil {
			t.Errorf("%s=%s: %v", k, v, err)
		}
	}
	bad := map[string]string{
		"session.idle_policy":        `"never"`,
		"session.idle_timeout":       `"soon"`,
		"keys.max_per_user":          `1.5`,
		"quota.default.cpus":         `-1`,
		"quota.default.max_sessions": `null`,
		"nope":                       `1`,
		"quota.user.Al!ce.home_gib":  `1`,
		"quota.role.a.b.cpus":        `1`,
		"quota.user.a..b.cpus":       `1`,
	}
	for k, v := range bad {
		if _, err := Validate(k, raw(v)); err == nil {
			t.Errorf("%s=%s: expected error", k, v)
		}
	}
	if n, _ := Validate("session.idle_timeout", raw(`"480m"`)); string(n) != `"8h"` {
		t.Errorf("normalize: %s", n)
	}
}

func TestQuota(t *testing.T) {
	s := NewSnapshot(
		map[string]json.RawMessage{"quota.default.max_sessions": raw(`3`), "quota.role.admin.max_sessions": raw(`5`)},
		map[string]json.RawMessage{"quota.user.bob.max_sessions": raw(`1`), "quota.role.ops.max_sessions": raw(`4`), "quota.default.max_sessions": raw(`2`)},
	)
	if v := s.Quota("max_sessions", "alice", []string{"user"}); v != 3 {
		t.Errorf("default (config wins over ui): %v", v)
	}
	if v := s.Quota("max_sessions", "carol", []string{"ops", "admin"}); v != 5 {
		t.Errorf("most generous role: %v", v)
	}
	if v := s.Quota("max_sessions", "bob", []string{"admin"}); v != 1 {
		t.Errorf("user override: %v", v)
	}
	if s.Duration("session.retention") != 7*24*time.Hour || s.String("session.idle_policy") != "idle-timeout" {
		t.Error("defaults")
	}
}

func TestDurations(t *testing.T) {
	for in, want := range map[string]string{"8h": "8h", "7d": "7d", "90s": "1m30s", "5m": "5m", "36h": "36h", "48h": "2d"} {
		d, err := ParseDuration(in)
		if err != nil || FormatDuration(d) != want {
			t.Errorf("%s -> %s (%v)", in, FormatDuration(d), err)
		}
	}
}

func TestProvisioningSettings(t *testing.T) {
	ok := []string{
		`{"mode":"off"}`,
		`{"mode":"all","roles":["user"]}`,
		`{"mode":"rules","rules":[{"name":"admins","ldap_group":"CN=Airlock Admins,OU=Groups,DC=corp,DC=example","roles":["admin","user"]},
			{"ldap_filter":"(&(employeeType=FTE)(department=Net\\29))","roles":["user"]},{"ldap_ou":"OU=Staff,DC=corp","roles":["user"]},
			{"claim":"groups","values":["0b1c-…"],"roles":["user"]},{"email_domain":"@Corp.Example","roles":["user"]}]}`,
	}
	for _, v := range ok {
		if _, err := Validate(KeyAutoProvision, json.RawMessage(v)); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	bad := []string{
		`{"mode":"sometimes"}`,
		`{"mode":"rules","rules":[]}`,
		`{"mode":"all","rules":[{"ldap_group":"CN=a","claim":"x","values":["y"],"roles":["user"]}]}`, // two matchers
		`{"mode":"all","rules":[{"claim":"groups","roles":["user"]}]}`,                               // no values
		`{"mode":"all","rules":[{"ldap_filter":"(a=1","roles":["user"]}]}`,                           // unbalanced
		`{"mode":"all","rules":[{"ldap_group":"Airlock Admins","roles":["user"]}]}`,                  // not a DN
		`{"mode":"all","rules":[{"email_domain":"corp","roles":["user"]}]}`,
		`{"mode":"all","rules":[{"ldap_ou":"OU=x","roles":[]}]}`, // no roles
		`{"mode":"all","rules":[{"ldap_ou":"OU=x","roles":["Bad Role"]}]}`,
		`{"mode":"all","typo":1}`,
	}
	for _, v := range bad {
		if _, err := Validate(KeyAutoProvision, json.RawMessage(v)); err == nil {
			t.Errorf("%s: want an error", v)
		}
	}
	norm, _ := Validate(KeyAutoProvision, json.RawMessage(`{"mode":"rules","rules":[{"email_domain":"@Corp.Example","roles":["user"]}]}`))
	snap := NewSnapshot(nil, map[string]json.RawMessage{KeyAutoProvision: norm})
	if ap := snap.AutoProvision(); ap.Mode != "rules" || ap.Roles[0] != "user" || ap.Rules[0].EmailDomain != "corp.example" {
		t.Fatalf("snapshot: %+v", ap)
	}
	if !NewSnapshot(nil, nil).Bool(KeyAccessRequests) || NewSnapshot(nil, nil).AutoProvision().Mode != "off" {
		t.Fatal("defaults: requests on, auto-provisioning off")
	}
	if _, err := Validate(KeySCIMGroupRoles, json.RawMessage(`[{"group":"Airlock Admins","roles":["admin"]}]`)); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(KeySCIMGroupRoles, json.RawMessage(`[{"group":"","roles":["admin"]}]`)); err == nil {
		t.Fatal("empty group must be refused")
	}
	if v, err := Validate(KeyLDAPSyncInterval, json.RawMessage(`"0"`)); err != nil || string(v) != `"0"` {
		t.Fatalf("interval 0 (off): %s %v", v, err)
	}
}
