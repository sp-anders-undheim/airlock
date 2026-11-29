package catalogue

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func mustRules(t *testing.T, r Rules) *Rules {
	t.Helper()
	if err := r.Normalize(); err != nil {
		t.Fatal(err)
	}
	return &r
}

func TestRulesPresetsAndPatterns(t *testing.T) {
	cases := []struct {
		preset, pattern string
		match, miss     []string
	}{
		{PresetXY, "", []string{"2.18", "10.0"}, []string{"2.18.1", "v2.18", "2.19-rc1", "latest"}},
		{PresetXYZ, "", []string{"1.2.3"}, []string{"1.2", "1.2.3-rc1"}},
		{PresetYearMo, "", []string{"2024.11"}, []string{"24.11", "2024.1", "2024.11.1"}},
		// Custom patterns are anchored even when written without ^ and $.
		{PresetCustom, `v\d+`, []string{"v1", "v22"}, []string{"xv1", "v1-rc"}},
		{"", `\d+\.\d+-lts`, []string{"1.2-lts"}, []string{"1.2"}},
	}
	for _, c := range cases {
		r := mustRules(t, Rules{ReleasePreset: c.preset, ReleasePattern: c.pattern})
		for _, m := range c.match {
			if !r.IsRelease(m) {
				t.Errorf("%s %q: %q should match", c.preset, c.pattern, m)
			}
		}
		for _, m := range c.miss {
			if r.IsRelease(m) {
				t.Errorf("%s %q: %q should not match", c.preset, c.pattern, m)
			}
		}
	}
	bad := []Rules{
		{ReleasePreset: "x"},
		{ReleasePreset: PresetCustom},
		{ReleasePreset: PresetCustom, ReleasePattern: "("},
		{ReleasePreset: PresetCustom, ReleasePattern: strings.Repeat("a", 201)},
		{IgnorePattern: "[", ReleasePreset: PresetXY},
		{ReleasePreset: PresetXY, Tracked: []string{"bad tag"}},
		{ReleasePreset: PresetXY, KeepNewest: -1},
		{ReleasePreset: PresetXY, EOLDays: 9999},
	}
	for i, r := range bad {
		if err := r.Normalize(); err == nil {
			t.Errorf("bad rules %d accepted: %+v", i, r)
		}
	}
	r := mustRules(t, Rules{ReleasePreset: PresetXY, Tracked: []string{"latest", " latest ", "production"}, IgnorePattern: `^sha-|^pr-`})
	if r.EOLDays != DefaultEOLDays || !reflect.DeepEqual(r.Tracked, []string{"latest", "production"}) {
		t.Errorf("normalize: %+v", r)
	}
	if !r.IsIgnored("sha-abc") || !r.IsIgnored("pr-12") || r.IsIgnored("2.1") {
		t.Error("ignore pattern")
	}
	// A tracked tag is never ignored, even when it matches the ignore pattern.
	r2 := mustRules(t, Rules{ReleasePreset: PresetXY, Tracked: []string{"sha-main"}, IgnorePattern: `^sha-`})
	if r2.IsIgnored("sha-main") {
		t.Error("tracked tag ignored")
	}
	if p, err := ParseRules([]byte(`{"release_preset":"x.y","auto_approve":true,"keep_newest":4}`)); err != nil || !p.AutoApprove || p.ReleasePattern != Presets[PresetXY] {
		t.Errorf("parse: %+v %v", p, err)
	}
	if p, err := ParseRules([]byte("null")); p != nil || err != nil {
		t.Error("null rules")
	}
	d := BuiltinDefaults()
	if d.AutoApprove || d.ReleasePreset != PresetXYZ || !d.IsTracked("latest") || d.KeepNewest != 4 || d.EOLDays != 30 || !d.IsIgnored("sha-1") {
		t.Errorf("builtin defaults (D6): %+v", d)
	}
}

var now = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func ago(days int) *time.Time {
	t := now.AddDate(0, 0, -days)
	return &t
}

func changes(p Plan) map[string]string {
	out := map[string]string{}
	for _, c := range p.Changes {
		out[c.Tag] = c.Action + ":" + c.Reason
	}
	return out
}

// apply mimics what the Core writes for a plan.
func apply(tags []Tag, p Plan) []Tag {
	out := slices.Clone(tags)
	for _, c := range p.Changes {
		for i := range out {
			if out[i].Tag != c.Tag {
				continue
			}
			switch c.Action {
			case "approve":
				out[i].State, out[i].Source = StateApproved, c.By
			case "ignore":
				out[i].State, out[i].Source = StateIgnored, SourceRule
			case "unignore":
				out[i].State, out[i].Source = StateDiscovered, SourceRule
			case "deprecate":
				out[i].Deprecated, out[i].DeprecatedSource = true, SourceRule
			}
		}
	}
	return out
}

func ansibleTags() []Tag {
	return []Tag{
		{Tag: "latest", State: StateApproved, Source: SourceTracked, Pushed: ago(0)},
		{Tag: "production", State: StateDiscovered, Pushed: ago(12)},
		{Tag: "2.19-rc1", State: StateDiscovered, Pushed: ago(0)},
		{Tag: "2.18", State: StateDiscovered, Pushed: ago(0)},
		{Tag: "2.17", State: StateApproved, Source: SourceAdmin, Pushed: ago(21)},
		{Tag: "2.16", State: StateApproved, Source: SourceRule, Pushed: ago(60)},
		{Tag: "2.15", State: StateApproved, Source: SourceAdmin, Pushed: ago(120)},
		{Tag: "2.14", State: StateApproved, Source: SourceRule, Pushed: ago(210)},
		{Tag: "2.13", State: StateApproved, Source: SourceAdmin, Deprecated: true, DeprecatedSource: SourceAdmin, Pushed: ago(365)},
		{Tag: "sha-abc", State: StateDiscovered, Pushed: ago(1)},
		{Tag: "nightly", State: StateDiscovered, Pushed: ago(0)},
	}
}

func TestEvaluateAnsibleShowcase(t *testing.T) {
	r := mustRules(t, Rules{ReleasePreset: PresetXY, AutoApprove: true, Tracked: []string{"latest", "production"}, IgnorePattern: `^sha-|^pr-`, KeepNewest: 4})
	p := Evaluate(r, ansibleTags(), now)
	want := map[string]string{
		"production": "approve:tracked moving tag",
		"2.18":       "approve:" + Presets[PresetXY],
		"sha-abc":    "ignore:ignore pattern ^sha-|^pr-",
		"2.14":       "deprecate:keep newest 4",
	}
	if got := changes(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes:\n got %v\nwant %v", got, want)
	}
	for _, c := range p.Changes {
		if c.Action == "deprecate" && c.EOL != "2026-12-29" {
			t.Errorf("EOL = deprecation + 30 days: %s", c.EOL)
		}
	}
	if !reflect.DeepEqual(p.StaysApproved, []string{"latest", "production", "2.18", "2.17", "2.16", "2.15"}) {
		t.Errorf("stays approved: %v", p.StaysApproved)
	}
	if !reflect.DeepEqual(p.Deprecated, []string{"2.13"}) || p.Ignored != 1 || p.Total != 11 {
		t.Errorf("deprecated %v ignored %d total %d", p.Deprecated, p.Ignored, p.Total)
	}
	if len(p.Waiting) != 2 || p.Waiting[0].Tag != "2.19-rc1" || p.Waiting[0].Reason != "doesn't match "+Presets[PresetXY] {
		t.Errorf("waiting: %+v", p.Waiting)
	}
	// The dry run is the real run: applying the plan and evaluating again changes nothing more.
	again := Evaluate(r, apply(ansibleTags(), p), now)
	if len(again.Changes) != 0 {
		t.Errorf("not idempotent: %+v", again.Changes)
	}
	if c := p.Counts(); c["approve"] != 2 || c["deprecate"] != 1 || c["ignore"] != 1 {
		t.Errorf("counts %v", c)
	}
}

func TestEvaluateDeprecationGuards(t *testing.T) {
	r := mustRules(t, Rules{ReleasePreset: PresetXY, Tracked: []string{"1.0"}, KeepNewest: 1, EOLDays: 7})
	tags := []Tag{
		{Tag: "1.5", State: StateApproved, Pushed: ago(1)},
		{Tag: "1.4", State: StateApproved, Pushed: ago(2), Pinned: true},                  // config tag
		{Tag: "1.3", State: StateApproved, Pushed: ago(3), DeprecatedSource: SourceAdmin}, // admin undeprecated it
		{Tag: "1.2", State: StateApproved},                                                // not checked yet
		{Tag: "1.1", State: StateApproved, Pushed: ago(5)},
		{Tag: "1.0", State: StateApproved, Pushed: ago(6)}, // tracked: a moving tag is never deprecated
		{Tag: "0.9", State: StateDiscovered, Pushed: ago(7)},
	}
	p := Evaluate(r, tags, now)
	if got := changes(p); !reflect.DeepEqual(got, map[string]string{"1.1": "deprecate:keep newest 1"}) {
		t.Errorf("changes %v", got)
	}
	if p.Changes[0].EOL != "2026-12-06" {
		t.Errorf("grace days: %s", p.Changes[0].EOL)
	}
	// auto-approve off: discovered release tags wait.
	if p.Waiting[0].Reason != "auto-approve is off" {
		t.Errorf("wait reason %q", p.Waiting[0].Reason)
	}
}

func TestEvaluateOlderThan(t *testing.T) {
	r := mustRules(t, Rules{ReleasePreset: PresetXY, OlderThanDays: 180})
	tags := []Tag{
		{Tag: "3.0", State: StateApproved, Pushed: ago(400)},
		{Tag: "2.0", State: StateApproved, Pushed: ago(300)},
		{Tag: "1.0", State: StateApproved, Pushed: ago(100)},
	}
	p := Evaluate(r, tags, now)
	if got := changes(p); !reflect.DeepEqual(got, map[string]string{"3.0": "deprecate:older than 180 days", "2.0": "deprecate:older than 180 days"}) {
		t.Errorf("changes %v", got)
	}
	// The newest release tag is never deprecated by age, so an image that stopped releasing keeps one tag.
	p = Evaluate(r, tags[:2], now)
	if got := changes(p); !reflect.DeepEqual(got, map[string]string{"3.0": "deprecate:older than 180 days"}) {
		t.Errorf("newest kept: %v", got)
	}
}

func TestEvaluateIgnoreChangesAndNoRules(t *testing.T) {
	r := mustRules(t, Rules{ReleasePreset: PresetXY, IgnorePattern: `^pr-`})
	tags := []Tag{
		{Tag: "sha-1", State: StateIgnored, Source: SourceDiscovery}, // pattern changed: back to the inbox
		{Tag: "sha-2", State: StateIgnored, Source: SourceAdmin},     // an admin ignored it: stays
		{Tag: "pr-7", State: StateDiscovered},
	}
	p := Evaluate(r, tags, now)
	want := map[string]string{"sha-1": "unignore:no longer matches the ignore pattern", "pr-7": "ignore:ignore pattern ^pr-"}
	if got := changes(p); !reflect.DeepEqual(got, want) {
		t.Errorf("changes %v", got)
	}
	p = Evaluate(nil, tags, now)
	if len(p.Changes) != 0 || p.Waiting[0].Reason != "no auto-approve rule (manual image)" {
		t.Errorf("no rules: %+v", p)
	}
}

func TestNewestOrdering(t *testing.T) {
	seen := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	created := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if PushTime(created, seen, now) != created {
		t.Error("plausible created")
	}
	for _, c := range []time.Time{{}, time.Unix(0, 0), now.Add(48 * time.Hour)} {
		if PushTime(c, seen, now) != seen {
			t.Errorf("implausible created %v must fall back to first seen", c)
		}
	}
	less := [][2]string{{"1.9", "1.10"}, {"2.9", "2.10.0"}, {"1.2", "1.2.1"}, {"v1", "v02"}, {"a", "b"}, {"1.1", "1.01"}}
	for _, l := range less {
		if !NaturalLess(l[0], l[1]) || NaturalLess(l[1], l[0]) {
			t.Errorf("NaturalLess(%s, %s)", l[0], l[1])
		}
	}
	tags := []Tag{{Tag: "1.9", Pushed: ago(3)}, {Tag: "unknown"}, {Tag: "1.10", Pushed: ago(3)}, {Tag: "2.0", Pushed: ago(1)}}
	SortNewest(tags)
	var got []string
	for _, x := range tags {
		got = append(got, x.Tag)
	}
	if !reflect.DeepEqual(got, []string{"2.0", "1.10", "1.9", "unknown"}) {
		t.Errorf("newest first: %v", got)
	}
}

func TestDetectPrecedenceAndOverrides(t *testing.T) {
	d := Detect(map[string]string{
		LabelOCIDescription: "OCI description", LabelDescription: "Airlock description",
		LabelTools: "ansible-core, git,, git", LabelOCIVersion: "2.17.6",
		LabelOCISource: "https://git.example.com/airlock-images", LabelOCIDocs: "javascript:alert(1)", "other": "x",
	})
	if d.Description != "Airlock description" || !reflect.DeepEqual(d.Tools, []string{"ansible-core", "git"}) || d.Version != "2.17.6" ||
		d.SourceURL != "https://git.example.com/airlock-images" || d.DocsURL != "" {
		t.Errorf("detect: %+v", d.Metadata)
	}
	if d.Labels[FieldDescription] != LabelDescription || d.Labels[FieldVersion] != LabelOCIVersion || d.Count() != 4 {
		t.Errorf("labels used: %v", d.Labels)
	}
	if d2 := Detect(map[string]string{LabelOCIDescription: "only OCI", LabelVersion: "1.0", LabelOCIVersion: "9"}); d2.Description != "only OCI" || d2.Version != "1.0" {
		t.Errorf("fallbacks: %+v", d2.Metadata)
	}
	if got := ParseTools(`["kubectl", "helm", "kubectl"]`); !reflect.DeepEqual(got, []string{"kubectl", "helm"}) {
		t.Errorf("JSON tools: %v", got)
	}
	if got := ParseTools(`[broken`); len(got) != 0 {
		t.Errorf("broken JSON: %v", got)
	}
	if got := Detect(nil); got.Count() != 0 || got.Tools == nil {
		t.Errorf("nothing detected: %+v", got)
	}

	// The admin overrides the description; tools stay detected. A later tag with other labels keeps the override.
	ov := BuildOverrides(Metadata{Description: "Ansible EE for AWX jobs", Tools: d.Tools}, []string{FieldDescription}, d)
	if !reflect.DeepEqual(ov.Fields(), []string{FieldDescription}) {
		t.Fatalf("override fields %v", ov.Fields())
	}
	later := Detect(map[string]string{LabelDescription: "New label text", LabelTools: "ansible-core,python3"})
	e := Effective(later.Metadata, ov)
	if e.Description != "Ansible EE for AWX jobs" || !reflect.DeepEqual(e.Tools, []string{"ansible-core", "python3"}) {
		t.Errorf("override must stick, detected fields follow labels: %+v", e)
	}
	if MetadataSource(later, ov) != "overridden" || MetadataSource(later, Overrides{}) != "labels" || MetadataSource(Detected{}, ov) != "manual" {
		t.Error("metadata source")
	}
	// Nothing detected: values typed by hand are stored as overrides (manual); empty fields are not.
	m := BuildOverrides(Metadata{Description: "Hand written", Group: "Automation"}, nil, Detect(nil))
	if !reflect.DeepEqual(m.Fields(), []string{FieldDescription, FieldGroup}) {
		t.Errorf("manual fields %v", m.Fields())
	}
	if ContractLabels(map[string]string{"x": "y", LabelTools: "a"})[LabelTools] != "a" || len(ContractLabels(map[string]string{"x": "y"})) != 0 {
		t.Error("contract labels")
	}
}

func TestPickDetectTag(t *testing.T) {
	r := mustRules(t, Rules{ReleasePreset: PresetXY, IgnorePattern: `^sha-`})
	cases := []struct {
		tags []string
		want string
	}{
		{[]string{"1.0", "latest"}, "latest"},
		{[]string{"1.9", "1.10", "sha-zzz", "nightly"}, "1.10"},
		{[]string{"sha-1", "nightly", "edge"}, "nightly"},
	}
	for _, c := range cases {
		if got := PickDetectTag(c.tags, r, ""); got != c.want {
			t.Errorf("%v: %s, want %s", c.tags, got, c.want)
		}
	}
	if PickDetectTag([]string{"latest"}, r, "1.0") != "1.0" {
		t.Error("requested tag")
	}
}
