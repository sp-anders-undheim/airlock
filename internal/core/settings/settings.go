// Package settings implements Airlock's scalar settings and the config-file precedence rules (Arch §9.1):
// effective value = config file value (locked) ?? admin UI value ?? built-in default. A UI value hidden by a config
// value is "shadowed" and comes back when the key is removed from the config file.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Def describes a known setting.
type Def struct {
	Key     string
	Kind    string // string | text | duration | int | float | enum
	Default string // JSON
	Enum    []string
	Min     float64
	Max     float64
	Label   string
	Group   string
}

// Idle policies (UX §1.1).
const (
	PolicyStopOnDisconnect = "stop-on-disconnect"
	PolicyIdleTimeout      = "idle-timeout"
	PolicyKeepRunning      = "keep-running"
)

// QuotaFields are the per-user/per-role overridable quota fields.
var QuotaFields = []string{"home_gib", "cpus", "memory_gib", "max_sessions"}

var defs = []Def{
	{Key: "session.idle_policy", Kind: "enum", Default: `"idle-timeout"`, Enum: []string{PolicyStopOnDisconnect, PolicyIdleTimeout, PolicyKeepRunning}, Label: "Idle policy", Group: "policy"},
	{Key: "session.idle_timeout", Kind: "duration", Default: `"8h"`, Min: 60, Max: 30 * 86400, Label: "Idle timeout (no terminal attached)", Group: "policy"},
	{Key: "session.retention", Kind: "duration", Default: `"7d"`, Min: 60, Max: 365 * 86400, Label: "Ended session retention", Group: "policy"},
	{Key: "keys.max_per_user", Kind: "int", Default: `10`, Min: 0, Max: 100, Label: "Max SSH keys per user", Group: "keys"},
	{Key: "motd", Kind: "text", Default: `""`, Label: "Message of the day", Group: "motd"},
	{Key: "quota.default.home_gib", Kind: "float", Default: `10`, Min: 0.1, Max: 10000, Label: "Home size (GiB)", Group: "quota"},
	{Key: "quota.default.cpus", Kind: "float", Default: `1`, Min: 0.1, Max: 64, Label: "CPUs per session", Group: "quota"},
	{Key: "quota.default.memory_gib", Kind: "float", Default: `2`, Min: 0.125, Max: 512, Label: "Memory per session (GiB)", Group: "quota"},
	{Key: "quota.default.max_sessions", Kind: "int", Default: `3`, Min: 0, Max: 50, Label: "Max sessions", Group: "quota"},
	{Key: KeyAutoProvision, Kind: "json", Default: `{"mode":"off","roles":["user"],"rules":[]}`, Label: "Auto-provisioning", Group: "auth"},
	{Key: KeyAccessRequests, Kind: "bool", Default: `true`, Label: "Access requests", Group: "auth"},
	{Key: KeySCIMGroupRoles, Kind: "json", Default: `[]`, Label: "SCIM group → roles", Group: "auth"},
	{Key: KeyLDAPSyncInterval, Kind: "duration", Default: `"15m"`, Min: 0, Max: 7 * 86400, Label: "Directory sync interval (0 = off)", Group: "auth"},
	{Key: KeyDiscoveryInterval, Kind: "duration", Default: `"15m"`, Min: 0, Max: 7 * 86400, Label: "Tag discovery interval (0 = off)", Group: "catalogue"},
}

// KeyDiscoveryInterval is how often the Core lists the tags of catalogue images (stage C4, decision D3).
const KeyDiscoveryInterval = "catalogue.discovery_interval"

// Defs returns the static definitions.
func Defs() []Def { return defs }

// Lookup returns the definition of key, including dynamic quota.role.<r>.<f> and quota.user.<u>.<f> keys.
func Lookup(key string) (Def, bool) {
	for _, d := range defs {
		if d.Key == key {
			return d, true
		}
	}
	parts := strings.Split(key, ".")
	// Usernames may contain dots (quota.user.carol.jensen.home_gib); role names may not.
	if len(parts) > 4 && parts[0] == "quota" && parts[1] == "user" {
		parts = []string{parts[0], parts[1], strings.Join(parts[2:len(parts)-1], "."), parts[len(parts)-1]}
	}
	if len(parts) == 4 && parts[0] == "quota" && (parts[1] == "role" || parts[1] == "user") &&
		(validName(parts[2]) || parts[1] == "user" && validUser(parts[2])) {
		if d, ok := Lookup("quota.default." + parts[3]); ok {
			d.Key = key
			d.Default = "null"
			return d, true
		}
	}
	return Def{}, false
}

func validName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func validUser(s string) bool {
	return !strings.HasPrefix(s, ".") && !strings.HasSuffix(s, ".") && !strings.Contains(s, "..") &&
		validName(strings.ReplaceAll(s, ".", "-"))
}

// ParseDuration accepts Go durations plus a "d" (days) suffix, e.g. "7d", "8h", "5m".
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil {
			return 0, fmt.Errorf("bad duration %q", s)
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	return time.ParseDuration(s)
}

// FormatDuration renders a duration compactly: 8h, 7d, 5m, 1h30m.
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return "0m"
	}
	if d%(24*time.Hour) == 0 {
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	}
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	s := int((d % time.Minute) / time.Second)
	var b strings.Builder
	if h > 0 {
		fmt.Fprintf(&b, "%dh", h)
	}
	if m > 0 {
		fmt.Fprintf(&b, "%dm", m)
	}
	if s > 0 && h == 0 {
		fmt.Fprintf(&b, "%ds", s)
	}
	return b.String()
}

// Validate checks raw against the definition of key and returns a normalized JSON value.
// "null" is allowed for override keys (it means "no override").
func Validate(key string, raw json.RawMessage) (json.RawMessage, error) {
	d, ok := Lookup(key)
	if !ok {
		return nil, fmt.Errorf("unknown setting %q", key)
	}
	raw = bytes.TrimSpace(raw)
	if string(raw) == "null" {
		if d.Default == "null" {
			return raw, nil
		}
		return nil, fmt.Errorf("%s: a value is required", key)
	}
	switch d.Kind {
	case "string", "text":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("%s: expected a string", key)
		}
		if len(s) > 2000 {
			return nil, fmt.Errorf("%s: too long", key)
		}
		return json.Marshal(s)
	case "enum":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("%s: expected a string", key)
		}
		for _, e := range d.Enum {
			if e == s {
				return json.Marshal(s)
			}
		}
		return nil, fmt.Errorf("%s: must be one of %s", key, strings.Join(d.Enum, ", "))
	case "duration":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("%s: expected a duration string like \"8h\" or \"7d\"", key)
		}
		dur, err := ParseDuration(s)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", key, err)
		}
		if sec := dur.Seconds(); sec < d.Min || sec > d.Max {
			return nil, fmt.Errorf("%s: out of range", key)
		}
		if dur == 0 {
			return json.Marshal("0")
		}
		return json.Marshal(FormatDuration(dur))
	case "bool":
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, fmt.Errorf("%s: expected true or false", key)
		}
		return json.Marshal(b)
	case "json":
		v, ok := jsonValidators[key]
		if !ok {
			return nil, fmt.Errorf("%s: no validator", key)
		}
		return v(raw)
	case "int", "float":
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil {
			var s string
			if json.Unmarshal(raw, &s) != nil {
				return nil, fmt.Errorf("%s: expected a number", key)
			}
			if f, err = strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
				return nil, fmt.Errorf("%s: expected a number", key)
			}
		}
		if math.IsNaN(f) || f < d.Min || f > d.Max {
			return nil, fmt.Errorf("%s: must be between %g and %g", key, d.Min, d.Max)
		}
		if d.Kind == "int" {
			if f != math.Trunc(f) {
				return nil, fmt.Errorf("%s: must be a whole number", key)
			}
			return json.Marshal(int64(f))
		}
		return json.Marshal(f)
	}
	return nil, errors.New("unsupported kind")
}

// Resolved is the effective state of one setting.
type Resolved struct {
	Key      string          `json:"key"`
	Value    json.RawMessage `json:"value"`
	Source   string          `json:"source"` // config | ui | default
	Locked   bool            `json:"locked"`
	Shadowed json.RawMessage `json:"shadowed,omitempty"` // UI value hidden by the config file
	Default  json.RawMessage `json:"default"`
	Kind     string          `json:"kind"`
	Enum     []string        `json:"enum,omitempty"`
	Label    string          `json:"label,omitempty"`
	Group    string          `json:"group,omitempty"`
}

func isSet(v json.RawMessage) bool { return len(v) > 0 && string(bytes.TrimSpace(v)) != "null" }

// Resolve applies the precedence rules to one key.
func Resolve(key string, configVal, uiVal json.RawMessage) Resolved {
	d, _ := Lookup(key)
	r := Resolved{Key: key, Default: json.RawMessage(d.Default), Kind: d.Kind, Enum: d.Enum, Label: d.Label, Group: d.Group}
	if r.Default == nil {
		r.Default = json.RawMessage("null")
	}
	switch {
	case isSet(configVal):
		r.Value, r.Source, r.Locked = configVal, "config", true
		if isSet(uiVal) {
			r.Shadowed = uiVal
		}
	case isSet(uiVal):
		r.Value, r.Source = uiVal, "ui"
	default:
		r.Value, r.Source = r.Default, "default"
	}
	return r
}

// Change is a config-driven transition worth auditing.
type Change struct {
	Key  string
	Old  json.RawMessage
	New  json.RawMessage
	Kind string // set | changed | removed
}

// DiffConfig compares the previously applied config values with the new ones.
func DiffConfig(old, new map[string]json.RawMessage) []Change {
	var out []Change
	keys := map[string]bool{}
	for k := range old {
		keys[k] = true
	}
	for k := range new {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		o, n := old[k], new[k]
		switch {
		case isSet(o) && !isSet(n):
			out = append(out, Change{k, o, nil, "removed"})
		case !isSet(o) && isSet(n):
			out = append(out, Change{k, nil, n, "set"})
		case isSet(o) && isSet(n) && !bytes.Equal(compact(o), compact(n)):
			out = append(out, Change{k, o, n, "changed"})
		}
	}
	return out
}

func compact(v json.RawMessage) []byte {
	var b bytes.Buffer
	if json.Compact(&b, v) != nil {
		return v
	}
	return b.Bytes()
}

// Snapshot is a resolved view of all stored settings with typed getters.
type Snapshot struct {
	Values map[string]Resolved
}

// NewSnapshot builds a snapshot from stored config and UI values.
func NewSnapshot(configVals, uiVals map[string]json.RawMessage) *Snapshot {
	s := &Snapshot{Values: map[string]Resolved{}}
	for _, d := range defs {
		s.Values[d.Key] = Resolve(d.Key, configVals[d.Key], uiVals[d.Key])
	}
	for k := range configVals {
		if _, ok := s.Values[k]; !ok {
			if _, known := Lookup(k); known {
				s.Values[k] = Resolve(k, configVals[k], uiVals[k])
			}
		}
	}
	for k := range uiVals {
		if _, ok := s.Values[k]; !ok {
			if _, known := Lookup(k); known {
				s.Values[k] = Resolve(k, configVals[k], uiVals[k])
			}
		}
	}
	return s
}

func (s *Snapshot) raw(key string) json.RawMessage {
	if r, ok := s.Values[key]; ok {
		return r.Value
	}
	if d, ok := Lookup(key); ok {
		return json.RawMessage(d.Default)
	}
	return nil
}

// String returns a string setting.
func (s *Snapshot) String(key string) string {
	var v string
	_ = json.Unmarshal(s.raw(key), &v)
	return v
}

// Float returns a numeric setting and whether it is set (not null).
func (s *Snapshot) Float(key string) (float64, bool) {
	r := s.raw(key)
	if !isSet(r) {
		return 0, false
	}
	var f float64
	if json.Unmarshal(r, &f) != nil {
		return 0, false
	}
	return f, true
}

// Bool returns a boolean setting.
func (s *Snapshot) Bool(key string) bool {
	var b bool
	_ = json.Unmarshal(s.raw(key), &b)
	return b
}

// Int returns an integer setting (0 if unset).
func (s *Snapshot) Int(key string) int {
	f, _ := s.Float(key)
	return int(f)
}

// Duration returns a duration setting.
func (s *Snapshot) Duration(key string) time.Duration {
	d, _ := ParseDuration(s.String(key))
	return d
}

// Quota resolves a quota field for a user: user override, then the most generous role override, then the default.
func (s *Snapshot) Quota(field, user string, roles []string) float64 {
	if v, ok := s.Float("quota.user." + user + "." + field); ok {
		return v
	}
	best, found := 0.0, false
	for _, r := range roles {
		if v, ok := s.Float("quota.role." + r + "." + field); ok && (!found || v > best) {
			best, found = v, true
		}
	}
	if found {
		return best
	}
	v, _ := s.Float("quota.default." + field)
	return v
}
