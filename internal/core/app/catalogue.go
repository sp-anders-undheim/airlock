package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/lib/pq"

	"airlock/internal/core/catalogue"
	"airlock/internal/core/registry"
)

// Stage C3/C4 (work item 07): detected metadata with overrides, tag discovery, rules (Q40/Q41), EOL cleanup.
// The decisions live in internal/core/catalogue (pure); this file loads and writes the state.

type execQueryer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// catalogueState is the Core's in-memory discovery state (per Core instance).
type catalogueState struct {
	mu      sync.Mutex
	run     sync.Mutex           // one discovery run at a time (scheduled or "Check now")
	backoff map[string]time.Time // registry key -> no requests before (rate limits, Retry-After)
}

func (c *catalogueState) blocked(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.backoff[key])
}

// noteRateLimit backs a registry off after a 429 (Retry-After, at least 1 minute, default 15 minutes).
func (c *catalogueState) noteRateLimit(key string, err error) {
	var e *registry.Error
	if !errors.As(err, &e) || e.Kind != registry.KindRateLimited {
		return
	}
	wait := e.RetryAfter
	if wait <= 0 {
		wait = 15 * time.Minute
	}
	wait = max(wait, time.Minute)
	c.mu.Lock()
	if c.backoff == nil {
		c.backoff = map[string]time.Time{}
	}
	c.backoff[key] = time.Now().Add(wait)
	c.mu.Unlock()
}

// imageInfo is a catalogue image as needed by discovery and rules.
type imageInfo struct {
	ID                        int64
	Name, Registry, Path, MB  string
	Rules                     *catalogue.Rules
	CheckedAt                 sql.NullTime
	CheckError                string
	Detected                  catalogue.Detected
	Overrides                 catalogue.Overrides
}

const imageInfoCols = `id, name, registry, path, managed_by, rules, checked_at, check_error, detected, overrides`

func scanImageInfo(sc interface{ Scan(...any) error }) (*imageInfo, error) {
	var im imageInfo
	var rules, det, ov []byte
	if err := sc.Scan(&im.ID, &im.Name, &im.Registry, &im.Path, &im.MB, &rules, &im.CheckedAt, &im.CheckError, &det, &ov); err != nil {
		return nil, err
	}
	im.Rules, _ = catalogue.ParseRules(rules)
	_ = json.Unmarshal(det, &im.Detected)
	_ = json.Unmarshal(ov, &im.Overrides)
	if im.Detected.Labels == nil {
		im.Detected.Labels = map[string]string{}
	}
	return &im, nil
}

func (a *App) loadImage(ctx context.Context, name string) (*imageInfo, error) {
	im, err := scanImageInfo(a.DB.QueryRowContext(ctx, `SELECT `+imageInfoCols+` FROM images WHERE name=$1`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errf(http.StatusNotFound, "unknown_image", "no image %q", name)
	}
	return im, err
}

// applyEffective writes the effective metadata (override, else detected) into the columns users see.
func applyEffective(ctx context.Context, q execQueryer, id int64) error {
	var det, ov []byte
	if err := q.QueryRowContext(ctx, `SELECT detected, overrides FROM images WHERE id=$1`, id).Scan(&det, &ov); err != nil {
		return err
	}
	var d catalogue.Detected
	var o catalogue.Overrides
	_ = json.Unmarshal(det, &d)
	_ = json.Unmarshal(ov, &o)
	e := catalogue.Effective(d.Metadata, o)
	_, err := q.ExecContext(ctx, `UPDATE images SET description=$2, tools=$3, version=$4, source_url=$5, docs_url=$6, group_name=$7 WHERE id=$1`,
		id, e.Description, pq.Array(nonNil(e.Tools)), e.Version, e.SourceURL, e.DocsURL, e.Group)
	return err
}

// ruleDefaults returns the rules new images of a registry start from (decision D6/D7) and where they come from.
func (a *App) ruleDefaults(ctx context.Context, key string) (*catalogue.Rules, string, bool) {
	var b []byte
	var mb string
	err := a.DB.QueryRowContext(ctx, `SELECT rules, managed_by FROM registry_rule_defaults WHERE registry=$1`, key).Scan(&b, &mb)
	if err == nil {
		if r, perr := catalogue.ParseRules(b); perr == nil && r != nil {
			return r, "registry", mb == "config"
		}
	}
	return catalogue.BuiltinDefaults(), "builtin", false
}

// RuleDefaultsView is the per-registry rule defaults page.
type RuleDefaultsView struct {
	Registry string            `json:"registry"`
	Rules    *catalogue.Rules  `json:"rules"`
	Source   string            `json:"source"` // registry | builtin
	Locked   bool              `json:"locked"` // set in the config file (decision D7)
	Summary  string            `json:"summary"`
	Presets  map[string]string `json:"presets"`
}

// AdminRuleDefaults returns a registry's rule defaults.
func (a *App) AdminRuleDefaults(ctx context.Context, key string) (*RuleDefaultsView, error) {
	if _, err := a.registryEntry(ctx, key); err != nil {
		return nil, errf(http.StatusNotFound, "unknown_registry", "no registry %q", key)
	}
	r, src, locked := a.ruleDefaults(ctx, key)
	return &RuleDefaultsView{Registry: key, Rules: r, Source: src, Locked: locked, Summary: r.Summary(), Presets: catalogue.Presets}, nil
}

// AdminSaveRuleDefaults stores a registry's rule defaults (new images start from them; existing images keep theirs);
// nil resets them to the built-in defaults.
func (a *App) AdminSaveRuleDefaults(ctx context.Context, act *Actor, key string, r *catalogue.Rules) (*RuleDefaultsView, error) {
	if _, err := a.registryEntry(ctx, key); err != nil {
		return nil, errf(http.StatusNotFound, "unknown_registry", "no registry %q", key)
	}
	if _, _, locked := a.ruleDefaults(ctx, key); locked {
		return nil, errManaged
	}
	if r == nil {
		// Null resets the registry to the built-in defaults.
		if _, err := a.DB.ExecContext(ctx, `DELETE FROM registry_rule_defaults WHERE registry=$1`, key); err != nil {
			return nil, err
		}
		a.adminEvent(ctx, act, "registry.rule_defaults_saved", map[string]any{"registry": key, "rules": "built-in defaults"})
		return a.AdminRuleDefaults(ctx, key)
	}
	if err := r.Normalize(); err != nil {
		return nil, ruleErr(err)
	}
	b, _ := json.Marshal(r)
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO registry_rule_defaults (registry, rules, managed_by, updated_by) VALUES ($1,$2,'ui',$3)
		ON CONFLICT (registry) DO UPDATE SET rules=$2, updated_by=$3, updated_at=now()`, key, b, act.ID.Username); err != nil {
		return nil, err
	}
	a.adminEvent(ctx, act, "registry.rule_defaults_saved", map[string]any{"registry": key, "rules": r.Summary()})
	return a.AdminRuleDefaults(ctx, key)
}

func ruleErr(err error) error {
	var re *catalogue.RuleError
	if errors.As(err, &re) {
		return &Error{Status: http.StatusBadRequest, Code: "bad_rules", Msg: re.Error(), Details: map[string]any{"field": re.Field}}
	}
	return err
}

// --- tag rows for evaluation

func loadTagStates(ctx context.Context, q execQueryer, im *imageInfo, lock bool) ([]catalogue.Tag, error) {
	sqlText := `SELECT tag, state, source, deprecated, deprecated_source, published_at FROM image_tags WHERE image_id=$1 ORDER BY position, tag`
	if lock {
		sqlText += ` FOR UPDATE`
	}
	rows, err := q.QueryContext(ctx, sqlText, im.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalogue.Tag
	for rows.Next() {
		var t catalogue.Tag
		var pub sql.NullTime
		if err := rows.Scan(&t.Tag, &t.State, &t.Source, &t.Deprecated, &t.DeprecatedSource, &pub); err != nil {
			return nil, err
		}
		if pub.Valid {
			p := pub.Time
			t.Pushed = &p
		}
		t.Pinned = im.MB == "config" && t.Source == catalogue.SourceConfig
		out = append(out, t)
	}
	return out, rows.Err()
}

// applyPlan writes a plan's changes and returns the audit events (emitted by the caller after commit).
func applyPlan(ctx context.Context, q execQueryer, im *imageInfo, p catalogue.Plan, trigger string) ([]map[string]any, error) {
	var evs []map[string]any
	for _, c := range p.Changes {
		var err error
		data := map[string]any{"image": im.Name, "registry": im.Registry, "path": im.Path, "tag": c.Tag, "reason": c.Reason, "trigger": trigger}
		switch c.Action {
		case "approve":
			_, err = q.ExecContext(ctx, `UPDATE image_tags SET state='approved', source=$3, source_detail=$4, state_at=now()
				WHERE image_id=$1 AND tag=$2 AND state='discovered'`, im.ID, c.Tag, c.By, c.Reason)
			data["type"], data["by"] = "image.tag_auto_approved", c.By
		case "ignore":
			_, err = q.ExecContext(ctx, `UPDATE image_tags SET state='ignored', source='rule', source_detail=$3, state_at=now()
				WHERE image_id=$1 AND tag=$2 AND state='discovered'`, im.ID, c.Tag, c.Reason)
			data["type"] = "image.tag_auto_ignored"
		case "unignore":
			_, err = q.ExecContext(ctx, `UPDATE image_tags SET state='discovered', source='discovery', source_detail='', state_at=now()
				WHERE image_id=$1 AND tag=$2 AND state='ignored'`, im.ID, c.Tag)
			data["type"] = "image.tag_auto_unignored"
		case "deprecate":
			_, err = q.ExecContext(ctx, `UPDATE image_tags SET deprecated=TRUE, eol=$3, deprecated_source='rule', deprecated_detail=$4, deprecated_at=now()
				WHERE image_id=$1 AND tag=$2 AND NOT deprecated`, im.ID, c.Tag, c.EOL, c.Reason)
			data["type"], data["eol"] = "image.tag_auto_deprecated", c.EOL
		}
		if err != nil {
			return nil, err
		}
		evs = append(evs, data)
	}
	return evs, nil
}

func (a *App) emitAuto(ctx context.Context, evs []map[string]any) {
	for _, d := range evs {
		typ, _ := d["type"].(string)
		delete(d, "type")
		a.Audit.Emit(ctx, auditSys(typ, "", d))
	}
}

// runRules evaluates rules on the image's stored tags and applies the plan in one transaction.
func (a *App) runRules(ctx context.Context, im *imageInfo, r *catalogue.Rules, trigger string) (catalogue.Plan, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return catalogue.Plan{}, err
	}
	defer tx.Rollback()
	tags, err := loadTagStates(ctx, tx, im, true)
	if err != nil {
		return catalogue.Plan{}, err
	}
	p := catalogue.Evaluate(r, tags, time.Now())
	evs, err := applyPlan(ctx, tx, im, p, trigger)
	if err != nil {
		return p, err
	}
	if err := tx.Commit(); err != nil {
		return p, err
	}
	a.emitAuto(ctx, evs)
	return p, nil
}
