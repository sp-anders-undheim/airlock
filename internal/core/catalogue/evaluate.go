package catalogue

import (
	"sort"
	"strconv"
	"time"
)

// Tag states.
const (
	StateApproved   = "approved"
	StateDiscovered = "discovered"
	StateIgnored    = "ignored"
)

// Tag sources: how a tag got its state (stored with the tag for the admin UI's audit hints).
const (
	SourceConfig    = "config"
	SourceAdmin     = "admin"
	SourceRule      = "rule"
	SourceTracked   = "tracked"
	SourceDiscovery = "discovery"
)

// Tag is a tag as stored, the input of Evaluate.
type Tag struct {
	Tag              string
	State            string
	Source           string
	Deprecated       bool
	DeprecatedSource string // "" | config | admin | rule
	Pushed           *time.Time
	Pinned           bool // listed in the config file
}

// Change is one automatic change.
type Change struct {
	Tag    string `json:"tag"`
	Action string `json:"action"` // approve | ignore | unignore | deprecate
	By     string `json:"by"`     // rule | tracked
	Reason string `json:"reason"`
	EOL    string `json:"eol,omitempty"` // YYYY-MM-DD (deprecate)
}

// Waiting is a discovered tag that stays in the inbox, with the reason.
type Waiting struct {
	Tag    string `json:"tag"`
	Reason string `json:"reason"`
}

// Plan is what the rules do to a set of tags. The dry run shows it, saving the rules and discovery apply it.
type Plan struct {
	Changes       []Change  `json:"changes"`
	StaysApproved []string  `json:"stays_approved"`
	Deprecated    []string  `json:"already_deprecated"`
	Waiting       []Waiting `json:"stays_discovered"`
	Ignored       int       `json:"ignored"`
	Total         int       `json:"total"`
}

// Counts returns how many changes of each action the plan has.
func (p *Plan) Counts() map[string]int {
	out := map[string]int{"approve": 0, "ignore": 0, "unignore": 0, "deprecate": 0}
	for _, c := range p.Changes {
		out[c.Action]++
	}
	return out
}

// Evaluate applies rules to tags at time now. It is pure: the caller writes the changes.
//
//   - Discovered tags matching the ignore pattern become ignored; tags ignored by a rule that no longer match come
//     back as discovered. Tags an admin ignored stay ignored.
//   - Discovered tracked tags are approved (by tracked); discovered release tags are approved when auto-approve is on.
//   - Auto-deprecation ranks the approved, non-tracked release tags newest first: ranks ≥ keep_newest are deprecated
//     ("keep newest N"); with older_than_days, tags pushed before now − X days are deprecated too, except the newest.
//     Tracked, config-pinned, admin-decided and not-yet-checked (unknown push time) tags are never auto-deprecated.
func Evaluate(r *Rules, tags []Tag, now time.Time) Plan {
	p := Plan{Changes: []Change{}, StaysApproved: []string{}, Deprecated: []string{}, Waiting: []Waiting{}, Total: len(tags)}
	state := make([]string, len(tags))
	for i, t := range tags {
		state[i] = t.State
		if r == nil {
			continue
		}
		switch {
		case t.State == StateDiscovered && r.IsIgnored(t.Tag):
			state[i] = StateIgnored
			p.Changes = append(p.Changes, Change{Tag: t.Tag, Action: "ignore", By: SourceRule, Reason: "ignore pattern " + r.IgnorePattern})
		case t.State == StateIgnored && t.Source != SourceAdmin && !r.IsIgnored(t.Tag):
			state[i] = StateDiscovered
			p.Changes = append(p.Changes, Change{Tag: t.Tag, Action: "unignore", By: SourceRule, Reason: "no longer matches the ignore pattern"})
		}
		if state[i] != StateDiscovered {
			continue
		}
		switch {
		case r.IsTracked(t.Tag):
			state[i] = StateApproved
			p.Changes = append(p.Changes, Change{Tag: t.Tag, Action: "approve", By: SourceTracked, Reason: "tracked moving tag"})
		case r.AutoApprove && r.IsRelease(t.Tag):
			state[i] = StateApproved
			p.Changes = append(p.Changes, Change{Tag: t.Tag, Action: "approve", By: SourceRule, Reason: r.ReleasePattern})
		}
	}
	deprecated := map[int]bool{}
	if r.DeprecationOn() {
		var cand []int
		for i, t := range tags {
			if state[i] == StateApproved && r.IsRelease(t.Tag) && !r.IsTracked(t.Tag) {
				cand = append(cand, i)
			}
		}
		sort.SliceStable(cand, func(a, b int) bool { return newer(tags[cand[a]], tags[cand[b]]) })
		eol := now.UTC().AddDate(0, 0, r.EOLDays).Format("2006-01-02")
		cutoff := now.AddDate(0, 0, -r.OlderThanDays)
		for rank, i := range cand {
			t := tags[i]
			if t.Deprecated || t.Pinned || t.DeprecatedSource == SourceAdmin || t.Pushed == nil {
				continue
			}
			reason := ""
			switch {
			case r.KeepNewest > 0 && rank >= r.KeepNewest:
				reason = "keep newest " + strconv.Itoa(r.KeepNewest)
			case r.OlderThanDays > 0 && rank > 0 && t.Pushed.Before(cutoff):
				reason = "older than " + strconv.Itoa(r.OlderThanDays) + " days"
			}
			if reason != "" {
				deprecated[i] = true
				p.Changes = append(p.Changes, Change{Tag: t.Tag, Action: "deprecate", By: SourceRule, Reason: reason, EOL: eol})
			}
		}
	}
	for i, t := range tags {
		switch state[i] {
		case StateApproved:
			if t.Deprecated {
				p.Deprecated = append(p.Deprecated, t.Tag)
			} else if !deprecated[i] {
				p.StaysApproved = append(p.StaysApproved, t.Tag)
			}
		case StateDiscovered:
			p.Waiting = append(p.Waiting, Waiting{Tag: t.Tag, Reason: WaitReason(r, t.Tag)})
		case StateIgnored:
			p.Ignored++
		}
	}
	return p
}

// WaitReason says why a discovered tag is not approved automatically.
func WaitReason(r *Rules, tag string) string {
	switch {
	case r == nil:
		return "no auto-approve rule (manual image)"
	case !r.AutoApprove && r.IsRelease(tag):
		return "auto-approve is off"
	case !r.AutoApprove:
		return "auto-approve is off; doesn't match " + r.ReleasePattern
	default:
		return "doesn't match " + r.ReleasePattern
	}
}

// newer orders tags newest first: by push time (unknown last), then version-aware by tag name (higher first).
func newer(a, b Tag) bool {
	switch {
	case a.Pushed != nil && b.Pushed != nil && !a.Pushed.Equal(*b.Pushed):
		return a.Pushed.After(*b.Pushed)
	case a.Pushed != nil && b.Pushed == nil:
		return true
	case a.Pushed == nil && b.Pushed != nil:
		return false
	}
	return NaturalLess(b.Tag, a.Tag)
}

// SortNewest sorts tags newest first (push time, then version-aware tag name).
func SortNewest(tags []Tag) {
	sort.SliceStable(tags, func(i, j int) bool { return newer(tags[i], tags[j]) })
}
