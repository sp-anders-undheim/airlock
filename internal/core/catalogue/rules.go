// Package catalogue holds the Core's pure catalogue logic for stage C3/C4: tag rules (Q40/Q41) and their evaluation,
// label detection with overrides, "newest" ordering and tag discovery against a registry. It has no database access,
// so the reconciler, the "save rules" path and the dry run share exactly the same decisions.
package catalogue

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Release-tag presets (Q40).
const (
	PresetXY     = "x.y"
	PresetXYZ    = "x.y.z"
	PresetYearMo = "YYYY.MM"
	PresetCustom = "custom"
)

// Presets maps a preset name to its pattern.
var Presets = map[string]string{
	PresetXY:     `^\d+\.\d+$`,
	PresetXYZ:    `^\d+\.\d+\.\d+$`,
	PresetYearMo: `^\d{4}\.\d{2}$`,
}

const (
	maxPattern = 200
	maxTracked = 20
	// DefaultEOLDays is the grace period between deprecation and end of life (Q41).
	DefaultEOLDays = 30
	// DefaultKeepNewest is the default "keep newest N" (Q41).
	DefaultKeepNewest = 4
)

// Rules are the auto-approve and auto-deprecate rules of one image (Q40/Q41). The same JSON shape is used in the
// state store, the config file and the API.
type Rules struct {
	ReleasePreset  string   `json:"release_preset"`
	ReleasePattern string   `json:"release_pattern"`
	AutoApprove    bool     `json:"auto_approve"`
	Tracked        []string `json:"tracked"`
	IgnorePattern  string   `json:"ignore_pattern"`
	KeepNewest     int      `json:"keep_newest"`
	OlderThanDays  int      `json:"older_than_days"`
	EOLDays        int      `json:"eol_days"`

	release, ignore *regexp.Regexp
}

// BuiltinDefaults are the rules for new images of a registry without its own defaults (decision D6): auto-approve
// off (inbox only), track latest, ignore CI tags, keep newest 4, end of life 30 days after deprecation.
func BuiltinDefaults() *Rules {
	r := &Rules{ReleasePreset: PresetXYZ, Tracked: []string{"latest"}, IgnorePattern: `^sha-|^pr-`,
		KeepNewest: DefaultKeepNewest, EOLDays: DefaultEOLDays}
	_ = r.Normalize()
	return r
}

// RuleError is a validation error of one field.
type RuleError struct{ Field, Msg string }

func (e *RuleError) Error() string { return e.Field + ": " + e.Msg }

var tagRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// compile compiles a pattern; anchored patterns must match the whole tag (release tags), the others are searched
// (ignore patterns such as ^sha- are prefixes).
func compile(field, p string, anchored bool) (*regexp.Regexp, error) {
	if len(p) > maxPattern {
		return nil, &RuleError{field, fmt.Sprintf("at most %d characters", maxPattern)}
	}
	expr := p
	if anchored {
		expr = `^(?:` + p + `)$`
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, &RuleError{field, "not a valid regular expression: " + err.Error()}
	}
	return re, nil
}

// Normalize validates the rules, fills in the preset pattern and compiles the patterns. It must be called before
// the rules are used (ParseRules does it).
func (r *Rules) Normalize() error {
	if r.ReleasePreset == "" {
		r.ReleasePreset = PresetCustom
		if r.ReleasePattern == "" {
			r.ReleasePreset = PresetXYZ
		}
	}
	if p, ok := Presets[r.ReleasePreset]; ok {
		r.ReleasePattern = p
	} else if r.ReleasePreset != PresetCustom {
		return &RuleError{"release_preset", "one of x.y, x.y.z, YYYY.MM, custom"}
	}
	r.ReleasePattern = strings.TrimSpace(r.ReleasePattern)
	if r.ReleasePattern == "" {
		return &RuleError{"release_pattern", "a custom pattern is required"}
	}
	var err error
	if r.release, err = compile("release_pattern", r.ReleasePattern, true); err != nil {
		return err
	}
	r.IgnorePattern = strings.TrimSpace(r.IgnorePattern)
	r.ignore = nil
	if r.IgnorePattern != "" {
		if r.ignore, err = compile("ignore_pattern", r.IgnorePattern, false); err != nil {
			return err
		}
	}
	var tracked []string
	for _, t := range r.Tracked {
		t = strings.TrimSpace(t)
		if t == "" || slices.Contains(tracked, t) {
			continue
		}
		if !tagRe.MatchString(t) {
			return &RuleError{"tracked", fmt.Sprintf("%q is not a valid tag", t)}
		}
		tracked = append(tracked, t)
	}
	if len(tracked) > maxTracked {
		return &RuleError{"tracked", fmt.Sprintf("at most %d tracked tags", maxTracked)}
	}
	r.Tracked = tracked
	if r.Tracked == nil {
		r.Tracked = []string{}
	}
	if r.KeepNewest < 0 || r.KeepNewest > 1000 {
		return &RuleError{"keep_newest", "0 (off) to 1000"}
	}
	if r.OlderThanDays < 0 || r.OlderThanDays > 36500 {
		return &RuleError{"older_than_days", "0 (off) to 36500"}
	}
	if r.EOLDays == 0 {
		r.EOLDays = DefaultEOLDays
	}
	if r.EOLDays < 1 || r.EOLDays > 3650 {
		return &RuleError{"eol_days", "1 to 3650"}
	}
	return nil
}

// ParseRules decodes and normalizes rules; nil or "null" gives nil (no rules).
func ParseRules(b []byte) (*Rules, error) {
	if len(b) == 0 || string(b) == "null" {
		return nil, nil
	}
	var r Rules
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, &RuleError{"rules", err.Error()}
	}
	if err := r.Normalize(); err != nil {
		return nil, err
	}
	return &r, nil
}

// Clone returns a normalized copy.
func (r *Rules) Clone() *Rules {
	if r == nil {
		return nil
	}
	c := *r
	c.Tracked = slices.Clone(r.Tracked)
	_ = c.Normalize()
	return &c
}

// IsRelease reports whether tag matches the release pattern.
func (r *Rules) IsRelease(tag string) bool {
	return r != nil && r.release != nil && r.release.MatchString(tag)
}

// IsIgnored reports whether tag matches the ignore pattern (tracked tags are never ignored).
func (r *Rules) IsIgnored(tag string) bool {
	return r != nil && r.ignore != nil && r.ignore.MatchString(tag) && !r.IsTracked(tag)
}

// IsTracked reports whether tag is a tracked moving tag.
func (r *Rules) IsTracked(tag string) bool { return r != nil && slices.Contains(r.Tracked, tag) }

// DeprecationOn reports whether any auto-deprecation rule is set.
func (r *Rules) DeprecationOn() bool { return r != nil && (r.KeepNewest > 0 || r.OlderThanDays > 0) }

// Summary is a one-line description for audit data and the admin UI.
func (r *Rules) Summary() string {
	if r == nil {
		return "no rules"
	}
	var p []string
	if r.AutoApprove {
		p = append(p, "approve release tags matching "+r.ReleasePattern)
	} else {
		p = append(p, "release tags "+r.ReleasePattern+" (auto-approve off)")
	}
	if len(r.Tracked) > 0 {
		p = append(p, "track "+strings.Join(r.Tracked, ", "))
	}
	if r.IgnorePattern != "" {
		p = append(p, "ignore "+r.IgnorePattern)
	}
	if r.KeepNewest > 0 {
		p = append(p, "keep newest "+strconv.Itoa(r.KeepNewest))
	}
	if r.OlderThanDays > 0 {
		p = append(p, "deprecate older than "+strconv.Itoa(r.OlderThanDays)+" days")
	}
	if r.DeprecationOn() {
		p = append(p, "end of life "+strconv.Itoa(r.EOLDays)+" days after deprecation")
	}
	return strings.Join(p, " · ")
}
