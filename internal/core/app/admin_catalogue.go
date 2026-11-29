package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lib/pq"

	"airlock/internal/core/catalogue"
	"airlock/internal/core/config"
	"airlock/internal/core/registry"
)

// --- detection (add-image flow)

// DetectRequest asks the Core to read an image's labels and tags before it is added.
type DetectRequest struct {
	Registry string           `json:"registry"`
	Path     string           `json:"path"`
	Tag      string           `json:"tag"`   // optional: the tag to read labels from
	Rules    *catalogue.Rules `json:"rules"` // optional: evaluate these instead of the registry defaults
}

// DetectTag is one registry tag with the rule result (approve = pre-ticked in the add-image flow).
type DetectTag struct {
	Tag         string     `json:"tag"`
	Result      string     `json:"result"` // approve | discovered | ignored
	Reason      string     `json:"reason"`
	Deprecate   bool       `json:"deprecate,omitempty"` // approved, but auto-deprecated at once (beyond keep newest N)
	Moving      bool       `json:"moving,omitempty"`
	Version     string     `json:"version,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
}

// DetectResult is what the add-image form pre-fills.
type DetectResult struct {
	Registry    string             `json:"registry"`
	Path        string             `json:"path"`
	Reference   string             `json:"reference"`
	Tag         string             `json:"tag"` // the tag the labels were read from
	Platform    string             `json:"platform"`
	Digest      string             `json:"digest"`
	Detected    catalogue.Detected `json:"detected"`
	Fields      int                `json:"fields_detected"`
	Tags        []DetectTag        `json:"tags"` // without ignored tags
	TagsTotal   int                `json:"tags_total"`
	Ignored     int                `json:"ignored"`
	Rules       *catalogue.Rules   `json:"rules"`
	RulesSource string             `json:"rules_source"` // request | registry | builtin
	Existing    string             `json:"existing,omitempty"`
}

// detectFetches bounds the config reads of the detection preview.
const detectFetches = 10

// AdminDetect reads labels and tags of registry + path without adding anything (no pull). Errors: unknown
// registry (400), path_not_found (404), registry_<kind> (502, e.g. registry_auth_failed with the registry key).
func (a *App) AdminDetect(ctx context.Context, req DetectRequest) (*DetectResult, error) {
	req.Path = strings.Trim(strings.TrimSpace(req.Path), "/")
	if !registry.ValidPath(req.Path) {
		return nil, errf(http.StatusBadRequest, "bad_path", "path must be the image path inside the registry without tag, e.g. airlock/tools")
	}
	if req.Tag != "" && !config.ValidTag(req.Tag) {
		return nil, errf(http.StatusBadRequest, "bad_tag", "invalid tag %q", req.Tag)
	}
	if _, err := a.registryEntry(ctx, req.Registry); err != nil {
		return nil, errf(http.StatusBadRequest, "unknown_registry", "pick one of the configured registries")
	}
	out := &DetectResult{Registry: req.Registry, Path: req.Path, Reference: a.imageRef(ctx, req.Registry, req.Path), Tags: []DetectTag{},
		Platform: registry.DefaultPlatform.String()}
	if req.Rules != nil {
		if err := req.Rules.Normalize(); err != nil {
			return nil, ruleErr(err)
		}
		out.Rules, out.RulesSource = req.Rules, "request"
	} else {
		out.Rules, out.RulesSource, _ = a.ruleDefaults(ctx, req.Registry)
	}
	_ = a.DB.QueryRowContext(ctx, `SELECT name FROM images WHERE registry=$1 AND path=$2 ORDER BY name LIMIT 1`, req.Registry, req.Path).Scan(&out.Existing)
	c, err := a.registryClient(ctx, req.Registry)
	if err != nil {
		return nil, registryAppError(req.Registry, err)
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	fetches := detectFetches
	if c.Endpoint().APIHost() == "registry-1.docker.io" {
		fetches = maxConfigFetchesHub
	}
	d, err := catalogue.Discover(cctx, c, req.Path, nil, out.Rules, fetches)
	a.setRegistryStatus(ctx, req.Registry, err)
	if d == nil {
		if registry.ErrorKind(err) == registry.KindNotFound {
			return nil, &Error{Status: http.StatusNotFound, Code: "path_not_found", Msg: "path not found in registry " + req.Registry,
				Details: map[string]any{"registry": req.Registry, "path": req.Path}}
		}
		return nil, registryAppError(req.Registry, err)
	}
	out.TagsTotal = len(d.RegistryTags)
	fetched := map[string]catalogue.NewTag{}
	now := time.Now()
	var states []catalogue.Tag
	for _, n := range d.New {
		fetched[n.Tag] = n
		st := catalogue.Tag{Tag: n.Tag, State: catalogue.StateDiscovered}
		if n.Ignored {
			st.State = catalogue.StateIgnored
		} else if !n.Created.IsZero() || n.Digest != "" {
			p := catalogue.PushTime(n.Created, now, now)
			st.Pushed = &p
		}
		states = append(states, st)
	}
	// Tags beyond the fetch bound are evaluated too (without a push time).
	for _, t := range d.RegistryTags {
		if _, ok := fetched[t]; !ok {
			states = append(states, catalogue.Tag{Tag: t, State: catalogue.StateDiscovered})
		}
	}
	plan := catalogue.Evaluate(out.Rules, states, now)
	result := map[string]DetectTag{}
	for _, ch := range plan.Changes {
		r := result[ch.Tag]
		switch ch.Action {
		case "approve":
			r.Result, r.Reason = "approve", ch.Reason
			if ch.By == catalogue.SourceRule {
				r.Reason = "matches " + ch.Reason
			}
		case "deprecate":
			r.Deprecate = true
		}
		result[ch.Tag] = r
	}
	for _, w := range plan.Waiting {
		result[w.Tag] = DetectTag{Result: "discovered", Reason: w.Reason}
	}
	catalogue.SortNewest(states)
	for _, st := range states {
		if st.State == catalogue.StateIgnored {
			out.Ignored++
			continue
		}
		r := result[st.Tag]
		r.Tag, r.Moving, r.PublishedAt = st.Tag, out.Rules.IsTracked(st.Tag), st.Pushed
		r.Version = fetched[st.Tag].Version
		out.Tags = append(out.Tags, r)
	}
	// Labels: from the requested tag, else latest, else the newest-looking release tag.
	out.Tag = catalogue.PickDetectTag(d.RegistryTags, out.Rules, req.Tag)
	out.Detected = catalogue.Detect(nil)
	if out.Tag != "" {
		if n, ok := fetched[out.Tag]; ok && n.Digest != "" {
			out.Detected, out.Digest = catalogue.Detect(n.Labels), n.Digest
		} else {
			cfg, err := c.ImageConfig(cctx, req.Path, out.Tag, registry.DefaultPlatform)
			if err != nil {
				if registry.ErrorKind(err) == registry.KindNotFound {
					return nil, &Error{Status: http.StatusNotFound, Code: "tag_not_found", Msg: "tag " + out.Tag + " not found",
						Details: map[string]any{"registry": req.Registry, "path": req.Path, "tag": out.Tag}}
				}
				return nil, registryAppError(req.Registry, err)
			}
			out.Detected, out.Digest = catalogue.Detect(catalogue.ContractLabels(cfg.Labels)), cfg.Digest
		}
	}
	out.Fields = out.Detected.Count()
	return out, nil
}

// --- rules

// RulesView is an image's rules page.
type RulesView struct {
	Image          string            `json:"image"`
	Rules          *catalogue.Rules  `json:"rules"` // null = no rules (manual image)
	Summary        string            `json:"summary"`
	Locked         bool              `json:"locked"` // config image (decision D1)
	Defaults       *catalogue.Rules  `json:"defaults"`
	DefaultsSource string            `json:"defaults_source"` // registry | builtin
	Presets        map[string]string `json:"presets"`
}

// AdminImageRules returns an image's rules and its registry's defaults.
func (a *App) AdminImageRules(ctx context.Context, name string) (*RulesView, error) {
	im, err := a.loadImage(ctx, name)
	if err != nil {
		return nil, err
	}
	def, src, _ := a.ruleDefaults(ctx, im.Registry)
	return &RulesView{Image: name, Rules: im.Rules, Summary: im.Rules.Summary(), Locked: im.MB == "config", Defaults: def,
		DefaultsSource: src, Presets: catalogue.Presets}, nil
}

// RulesInput saves (or dry-runs) rules; null rules = remove the rules (manual image).
type RulesInput struct {
	Rules *catalogue.Rules `json:"rules"`
}

// RulesSaved is the result of saving rules: the rules and the plan that was applied.
type RulesSaved struct {
	Rules *catalogue.Rules `json:"rules"`
	Plan  catalogue.Plan   `json:"plan"`
}

// AdminDryRunRules evaluates proposed rules on the image's stored tags; nothing is written. Saving the same rules
// applies exactly this plan (same evaluation, same tags).
func (a *App) AdminDryRunRules(ctx context.Context, name string, in RulesInput) (*catalogue.Plan, error) {
	im, err := a.loadImage(ctx, name)
	if err != nil {
		return nil, err
	}
	if in.Rules != nil {
		if err := in.Rules.Normalize(); err != nil {
			return nil, ruleErr(err)
		}
	}
	tags, err := loadTagStates(ctx, a.DB, im, false)
	if err != nil {
		return nil, err
	}
	p := catalogue.Evaluate(in.Rules, tags, time.Now())
	return &p, nil
}

// AdminSaveImageRules stores an image's rules and applies them at once (audited).
func (a *App) AdminSaveImageRules(ctx context.Context, act *Actor, name string, in RulesInput) (*RulesSaved, error) {
	im, err := a.loadImage(ctx, name)
	if err != nil {
		return nil, err
	}
	if im.MB == "config" {
		return nil, errManaged
	}
	if in.Rules != nil {
		if err := in.Rules.Normalize(); err != nil {
			return nil, ruleErr(err)
		}
	}
	b, _ := json.Marshal(in.Rules)
	if in.Rules == nil {
		b = nil
	}
	if _, err := a.DB.ExecContext(ctx, `UPDATE images SET rules=$2 WHERE id=$1`, im.ID, b); err != nil {
		return nil, err
	}
	im.Rules = in.Rules
	p, err := a.runRules(ctx, im, in.Rules, "rules_saved")
	if err != nil {
		return nil, err
	}
	c := p.Counts()
	a.adminEvent(ctx, act, "image.rules_saved", map[string]any{"image": name, "rules": in.Rules.Summary(), "approved": c["approve"],
		"deprecated": c["deprecate"], "ignored": c["ignore"], "unignored": c["unignore"]})
	return &RulesSaved{Rules: in.Rules, Plan: p}, nil
}

// --- tag actions (discovered tags)

// AdminTagAction approves or ignores a tag. Approve as tracked also adds the tag to the rule's tracked list.
func (a *App) AdminTagAction(ctx context.Context, act *Actor, name, tag, action string, tracked bool) error {
	im, err := a.loadImage(ctx, name)
	if err != nil {
		return err
	}
	if im.MB == "config" {
		return errManaged
	}
	var state string
	if err := a.DB.QueryRowContext(ctx, `SELECT state FROM image_tags WHERE image_id=$1 AND tag=$2`, im.ID, tag).Scan(&state); errors.Is(err, sql.ErrNoRows) {
		return errf(http.StatusNotFound, "unknown_tag", "%s has no tag %q", name, tag)
	} else if err != nil {
		return err
	}
	switch action {
	case "approve":
		src := catalogue.SourceAdmin
		if tracked {
			src = catalogue.SourceTracked
			if im.Rules != nil && !im.Rules.IsTracked(tag) {
				r := im.Rules.Clone()
				r.Tracked = append(r.Tracked, tag)
				if err := r.Normalize(); err != nil {
					return ruleErr(err)
				}
				b, _ := json.Marshal(r)
				if _, err := a.DB.ExecContext(ctx, `UPDATE images SET rules=$2 WHERE id=$1`, im.ID, b); err != nil {
					return err
				}
			}
		}
		if _, err := a.DB.ExecContext(ctx, `UPDATE image_tags SET state='approved', source=$3, source_detail=$4, state_at=now()
			WHERE image_id=$1 AND tag=$2`, im.ID, tag, src, act.ID.Username); err != nil {
			return err
		}
		a.adminEvent(ctx, act, "image.tag_approved", map[string]any{"image": name, "tag": tag, "tracked": tracked, "was": state})
	case "ignore":
		if _, err := a.DB.ExecContext(ctx, `UPDATE image_tags SET state='ignored', source='admin', source_detail=$3, state_at=now()
			WHERE image_id=$1 AND tag=$2`, im.ID, tag, act.ID.Username); err != nil {
			return err
		}
		a.adminEvent(ctx, act, "image.tag_ignored", map[string]any{"image": name, "tag": tag, "was": state})
	default:
		return errf(http.StatusBadRequest, "bad_action", "action must be approve or ignore")
	}
	return nil
}

// BulkTagItem is one tag in a bulk action.
type BulkTagItem struct {
	Image string `json:"image"`
	Tag   string `json:"tag"`
}

// BulkTagRequest approves or ignores several discovered tags (the inbox).
type BulkTagRequest struct {
	Action string        `json:"action"` // approve | ignore
	Items  []BulkTagItem `json:"items"`
}

// BulkTagResult reports per item.
type BulkTagResult struct {
	Done   int               `json:"done"`
	Failed []map[string]any `json:"failed"`
}

// AdminBulkTags runs AdminTagAction for each item (at most 500).
func (a *App) AdminBulkTags(ctx context.Context, act *Actor, req BulkTagRequest) (*BulkTagResult, error) {
	if req.Action != "approve" && req.Action != "ignore" {
		return nil, errf(http.StatusBadRequest, "bad_action", "action must be approve or ignore")
	}
	if len(req.Items) > 500 {
		return nil, errf(http.StatusBadRequest, "too_many", "at most 500 tags per request")
	}
	out := &BulkTagResult{Failed: []map[string]any{}}
	for _, it := range req.Items {
		if err := a.AdminTagAction(ctx, act, it.Image, it.Tag, req.Action, false); err != nil {
			msg := err.Error()
			var ae *Error
			if errors.As(err, &ae) {
				msg = ae.Msg
			}
			out.Failed = append(out.Failed, map[string]any{"image": it.Image, "tag": it.Tag, "error": msg})
			continue
		}
		out.Done++
	}
	return out, nil
}

// InboxItem is a discovered tag waiting for an admin (cross-image inbox).
type InboxItem struct {
	Image       string     `json:"image"`
	Registry    string     `json:"registry"`
	Path        string     `json:"path"`
	Tag         string     `json:"tag"`
	Version     string     `json:"version,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	Reason      string     `json:"reason"`
	Rules       string     `json:"rules"`
	ManagedBy   string     `json:"managed_by"`
}

// AdminInbox lists discovered tags of all images (optionally of one registry), newest first.
func (a *App) AdminInbox(ctx context.Context, registryKey string) ([]InboxItem, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT i.name, i.registry, i.path, i.rules, i.managed_by, t.tag, t.version, t.published_at
		FROM image_tags t JOIN images i ON i.id=t.image_id WHERE t.state='discovered' AND ($1 = '' OR i.registry=$1)
		ORDER BY t.published_at DESC NULLS LAST, i.name, t.tag LIMIT 1000`, registryKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxItem{}
	for rows.Next() {
		var it InboxItem
		var rb []byte
		var pub sql.NullTime
		if err := rows.Scan(&it.Image, &it.Registry, &it.Path, &rb, &it.ManagedBy, &it.Tag, &it.Version, &pub); err != nil {
			return nil, err
		}
		r, _ := catalogue.ParseRules(rb)
		it.PublishedAt, it.Reason, it.Rules = nullTime(pub), catalogue.WaitReason(r, it.Tag), r.Summary()
		out = append(out, it)
	}
	return out, rows.Err()
}

// activityTypes are the automatic catalogue changes shown in the admin "Activity" feed (all audited).
var activityTypes = []string{"image.tag_discovered", "image.tag_auto_approved", "image.tag_auto_ignored", "image.tag_auto_unignored",
	"image.tag_auto_deprecated", "image.tag_moved", "image.tag_eol", "image.local_removed", "image.metadata_detected", "image.check_failed"}

// AdminCatalogueActivity returns the automatic catalogue changes of the last days (from the audit log).
func (a *App) AdminCatalogueActivity(ctx context.Context, days int) ([]map[string]any, error) {
	if days <= 0 || days > 90 {
		days = 7
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT ts, type, data FROM audit_events WHERE type = ANY($1) AND ts > now() - make_interval(days => $2)
		ORDER BY id DESC LIMIT 500`, pq.Array(activityTypes), days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var ts time.Time
		var typ string
		var data []byte
		if rows.Scan(&ts, &typ, &data) == nil {
			out = append(out, map[string]any{"ts": ts, "type": typ, "data": json.RawMessage(data)})
		}
	}
	return out, rows.Err()
}
