package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"airlock/internal/core/catalogue"
	"airlock/internal/core/config"
	"airlock/internal/core/registry"
)

// AdminImage is a catalogue image as shown in the admin UI (and the input of create/edit).
type AdminImage struct {
	Name     string `json:"name"`
	Registry string `json:"registry"` // registry key
	Path     string `json:"path"`     // path inside the registry
	// Repository is the full reference without tag (read-only, computed from registry + path).
	Repository string `json:"repository"`
	// Effective metadata (override, else detected).
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
	Group       string   `json:"group"`
	Version     string   `json:"version"`
	SourceURL   string   `json:"source_url"`
	DocsURL     string   `json:"docs_url"`
	Roles       []string `json:"roles"`
	Approved    bool     `json:"approved"`
	ManagedBy   string   `json:"managed_by"`
	// Overrides are the field names set by hand. Input: the fields the admin overrides (fields typed while nothing
	// was detected count as overridden too); omitted = the minimal admin form (description/tools compared with the
	// detected values, other overrides kept).
	Overrides []string `json:"overrides"`
	// Rules: input on create (omitted = the registry's defaults); afterwards use the rules endpoints. Null = none.
	Rules *catalogue.Rules `json:"rules"`
	// ApproveTags (create only) are approved right away (omitted: latest when the registry has it).
	ApproveTags []string `json:"approve_tags,omitempty"`

	Detected       *catalogue.Detected `json:"detected,omitempty"`
	DetectedFrom   string              `json:"detected_from,omitempty"`
	DetectedAt     *time.Time          `json:"detected_at,omitempty"`
	MetadataSource string              `json:"metadata_source,omitempty"` // labels | overridden | manual
	RulesSummary   string              `json:"rules_summary,omitempty"`
	Discovery      bool                `json:"discovery"` // discovery runs for this image (config images need rules, D1)
	Discovered     int                 `json:"discovered"`
	Ignored        int                 `json:"ignored"`
	IgnoredTags    []string            `json:"ignored_tags,omitempty"`
	RegistryTags   int                 `json:"registry_tags"`
	CheckedAt      *time.Time          `json:"checked_at,omitempty"`
	CheckError     string              `json:"check_error,omitempty"`
	Sessions       int                 `json:"sessions"`
	CreatedBy      string              `json:"created_by,omitempty"`
	CreatedAt      *time.Time          `json:"created_at,omitempty"`
	Tags           []AdminTag          `json:"tags"` // approved and discovered tags, newest first (ignored: names only)
}

// AdminTag is one tag in the admin UI. Approved/Deprecated/EOL are also the input of the tag save endpoint.
type AdminTag struct {
	Tag              string     `json:"tag"`
	State            string     `json:"state"` // approved | discovered | ignored
	Approved         bool       `json:"approved"`
	Deprecated       bool       `json:"deprecated"`
	EOL              string     `json:"eol"`
	EndOfLife        bool       `json:"end_of_life"`
	Digest           string     `json:"digest"`
	Version          string     `json:"version"`
	PublishedAt      *time.Time `json:"published_at,omitempty"` // push time ("newest", decision D2)
	MovedAt          *time.Time `json:"moved_at,omitempty"`
	CheckedAt        *time.Time `json:"checked_at,omitempty"`
	InUse            int        `json:"in_use"`
	Source           string     `json:"source"` // config | admin | rule | tracked | discovery
	SourceDetail     string     `json:"source_detail,omitempty"`
	StateAt          *time.Time `json:"state_at,omitempty"`
	DeprecatedSource string     `json:"deprecated_source,omitempty"` // config | admin | rule
	DeprecatedDetail string     `json:"deprecated_detail,omitempty"`
	DeprecatedAt     *time.Time `json:"deprecated_at,omitempty"`
	Moving           bool       `json:"moving"` // tracked moving tag (never auto-deprecated)
	Pinned           bool       `json:"pinned"` // listed in the config file
	LocalRemovedAt   *time.Time `json:"local_removed_at,omitempty"`
	Hint             string     `json:"hint"`                  // audit hint, e.g. "auto-approved by rule ^\d+\.\d+$"
	WaitReason       string     `json:"wait_reason,omitempty"` // discovered tags: why they wait
}

// tagHint is the admin UI's audit hint for a tag.
func tagHint(t *AdminTag) string {
	var p []string
	switch t.Source {
	case catalogue.SourceRule:
		p = append(p, "auto-approved by rule "+t.SourceDetail)
	case catalogue.SourceTracked:
		p = append(p, "tracked moving tag")
	case catalogue.SourceConfig:
		p = append(p, "pinned in the config file")
	case catalogue.SourceAdmin:
		if t.State == catalogue.StateIgnored {
			p = append(p, "ignored by "+orAdmin(t.SourceDetail))
		} else if t.State == catalogue.StateApproved {
			p = append(p, "approved by "+orAdmin(t.SourceDetail))
		}
	case catalogue.SourceDiscovery:
		if t.State == catalogue.StateIgnored && t.SourceDetail != "" {
			p = append(p, "ignored: "+t.SourceDetail)
		}
	}
	if t.Deprecated {
		switch t.DeprecatedSource {
		case catalogue.SourceRule:
			p = append(p, "auto-deprecated: "+t.DeprecatedDetail)
		case catalogue.SourceAdmin:
			p = append(p, "deprecated by "+orAdmin(t.DeprecatedDetail))
		case catalogue.SourceConfig:
			p = append(p, "deprecated in the config file")
		}
	}
	if t.LocalRemovedAt != nil {
		p = append(p, "local image removed "+t.LocalRemovedAt.UTC().Format("2006-01-02")+" (EOL cleanup)")
	}
	return strings.Join(p, " · ")
}

func orAdmin(s string) string {
	if s == "" {
		return "an admin"
	}
	return s
}

// AdminListImages lists the whole catalogue including unapproved entries.
func (a *App) AdminListImages(ctx context.Context) ([]AdminImage, error) {
	return a.adminImages(ctx, `TRUE`)
}

// AdminGetImage returns one image.
func (a *App) AdminGetImage(ctx context.Context, name string) (*AdminImage, error) {
	l, err := a.adminImages(ctx, `i.name=$1`, name)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, errf(http.StatusNotFound, "unknown_image", "no image %q", name)
	}
	return &l[0], nil
}

func (a *App) adminImages(ctx context.Context, where string, args ...any) ([]AdminImage, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT i.id, i.name, i.registry, i.path, i.description, i.tools, i.group_name, i.version, i.source_url,
		i.docs_url, i.roles, i.approved, i.managed_by, i.detected, i.overrides, i.detected_from, i.detected_at, i.rules, i.registry_tags,
		i.checked_at, i.check_error, i.created_by, i.created_at,
		(SELECT count(*) FROM sessions s WHERE s.registry=i.registry AND s.path=i.path AND NOT s.custom AND s.state<>'ended')
		FROM images i WHERE `+where+` ORDER BY i.name`, args...)
	if err != nil {
		return nil, err
	}
	var out []AdminImage
	var ids []int64
	var rulesList []*catalogue.Rules
	for rows.Next() {
		var im AdminImage
		var id int64
		var det, ov, rules []byte
		var detAt, chk sql.NullTime
		var created time.Time
		if err := rows.Scan(&id, &im.Name, &im.Registry, &im.Path, &im.Description, pq.Array(&im.Tools), &im.Group, &im.Version, &im.SourceURL,
			&im.DocsURL, pq.Array(&im.Roles), &im.Approved, &im.ManagedBy, &det, &ov, &im.DetectedFrom, &detAt, &rules, &im.RegistryTags,
			&chk, &im.CheckError, &im.CreatedBy, &created, &im.Sessions); err != nil {
			rows.Close()
			return nil, err
		}
		var d catalogue.Detected
		var o catalogue.Overrides
		_ = json.Unmarshal(det, &d)
		_ = json.Unmarshal(ov, &o)
		if d.Labels == nil {
			d.Labels = map[string]string{}
		}
		if d.Tools == nil {
			d.Tools = []string{}
		}
		im.Detected, im.Overrides, im.MetadataSource = &d, o.Fields(), catalogue.MetadataSource(d, o)
		im.Rules, _ = catalogue.ParseRules(rules)
		im.RulesSummary = im.Rules.Summary()
		im.Discovery = !(im.ManagedBy == "config" && im.Rules == nil)
		im.DetectedAt, im.CheckedAt, im.CreatedAt = nullTime(detAt), nullTime(chk), &created
		im.Tags = []AdminTag{}
		out = append(out, im)
		ids = append(ids, id)
		rulesList = append(rulesList, im.Rules)
	}
	rows.Close()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for i, id := range ids {
		out[i].Repository = a.imageRef(ctx, out[i].Registry, out[i].Path)
		trows, err := a.DB.QueryContext(ctx, `SELECT t.tag, t.state, t.deprecated, t.eol, t.digest, t.version, t.published_at, t.moved_at, t.checked_at,
			t.source, t.source_detail, t.state_at, t.deprecated_source, t.deprecated_detail, t.deprecated_at, t.local_removed_at,
			(SELECT count(*) FROM sessions s WHERE s.registry=$2 AND s.path=$3 AND s.tag=t.tag AND s.state<>'ended')
			FROM image_tags t WHERE t.image_id=$1 ORDER BY t.published_at DESC NULLS LAST, t.position, t.tag`, id, out[i].Registry, out[i].Path)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var t AdminTag
			var eol, pub, mov, chk, sat, dat, rem sql.NullTime
			if err := trows.Scan(&t.Tag, &t.State, &t.Deprecated, &eol, &t.Digest, &t.Version, &pub, &mov, &chk, &t.Source, &t.SourceDetail,
				&sat, &t.DeprecatedSource, &t.DeprecatedDetail, &dat, &rem, &t.InUse); err != nil {
				trows.Close()
				return nil, err
			}
			if t.State == catalogue.StateIgnored {
				out[i].Ignored++
				if len(out[i].IgnoredTags) < 200 {
					out[i].IgnoredTags = append(out[i].IgnoredTags, t.Tag)
				}
				continue
			}
			if eol.Valid {
				t.EOL = eol.Time.Format("2006-01-02")
				t.EndOfLife = eol.Time.Before(today)
			}
			t.Approved = t.State == catalogue.StateApproved
			t.PublishedAt, t.MovedAt, t.CheckedAt, t.StateAt, t.DeprecatedAt, t.LocalRemovedAt =
				nullTime(pub), nullTime(mov), nullTime(chk), nullTime(sat), nullTime(dat), nullTime(rem)
			t.Moving = rulesList[i].IsTracked(t.Tag) || t.Source == catalogue.SourceTracked
			t.Pinned = out[i].ManagedBy == "config" && t.Source == catalogue.SourceConfig
			if t.State == catalogue.StateDiscovered {
				out[i].Discovered++
				t.WaitReason = catalogue.WaitReason(rulesList[i], t.Tag)
			}
			t.Hint = tagHint(&t)
			out[i].Tags = append(out[i].Tags, t)
		}
		trows.Close()
	}
	if out == nil {
		out = []AdminImage{}
	}
	return out, nil
}

func (a *App) imageManaged(ctx context.Context, name string) (int64, string, error) {
	im, err := a.loadImage(ctx, name)
	if err != nil {
		return 0, "", err
	}
	return im.ID, im.MB, nil
}

func metadataOf(im *AdminImage) catalogue.Metadata {
	return catalogue.Metadata{Description: strings.TrimSpace(im.Description), Tools: im.Tools, Version: strings.TrimSpace(im.Version),
		SourceURL: strings.TrimSpace(im.SourceURL), DocsURL: strings.TrimSpace(im.DocsURL), Group: strings.TrimSpace(im.Group)}
}

// validateMetadata checks values an admin typed (labels are cleaned by the catalogue package instead).
func validateMetadata(m *catalogue.Metadata, overrides []string) error {
	for _, f := range overrides {
		if !slices.Contains(catalogue.Fields, f) {
			return errf(http.StatusBadRequest, "bad_override", "unknown metadata field %q", f)
		}
	}
	if len(m.Description) > catalogue.MaxDescription || len(m.Version) > catalogue.MaxVersion || len(m.Group) > catalogue.MaxGroup {
		return errf(http.StatusBadRequest, "bad_metadata", "description ≤ %d, version ≤ %d, group ≤ %d characters",
			catalogue.MaxDescription, catalogue.MaxVersion, catalogue.MaxGroup)
	}
	var tools []string
	for _, t := range m.Tools {
		t = strings.TrimSpace(t)
		if t == "" || slices.Contains(tools, t) {
			continue
		}
		if len(t) > catalogue.MaxTool {
			return errf(http.StatusBadRequest, "bad_metadata", "tool names ≤ %d characters", catalogue.MaxTool)
		}
		tools = append(tools, t)
	}
	if len(tools) > catalogue.MaxTools {
		return errf(http.StatusBadRequest, "bad_metadata", "at most %d tools", catalogue.MaxTools)
	}
	m.Tools = nonNil(tools)
	for _, u := range []string{m.SourceURL, m.DocsURL} {
		if u != "" && catalogue.CleanURL(u) != u {
			return errf(http.StatusBadRequest, "bad_url", "links must be http(s) URLs (%q)", u)
		}
	}
	return nil
}

// detectLabels reads the labels of the image's detection tag (latest, else the newest-looking release tag).
func (a *App) detectLabels(ctx context.Context, key, path string, r *catalogue.Rules) (catalogue.Detected, string, error) {
	c, err := a.registryClient(ctx, key)
	if err != nil {
		return catalogue.Detected{Labels: map[string]string{}}, "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tags, err := c.Tags(cctx, path)
	if err != nil {
		return catalogue.Detected{Labels: map[string]string{}}, "", err
	}
	tag := catalogue.PickDetectTag(tags, r, "")
	if tag == "" {
		return catalogue.Detected{Labels: map[string]string{}}, "", nil
	}
	cfg, err := c.ImageConfig(cctx, path, tag, registry.DefaultPlatform)
	if err != nil {
		return catalogue.Detected{Labels: map[string]string{}}, tag, err
	}
	return catalogue.Detect(catalogue.ContractLabels(cfg.Labels)), tag, nil
}

// AdminSaveImage creates or updates a UI-managed image. Detected metadata is read from the registry server-side;
// the admin's values become overrides per field (C3). Creating an image also runs discovery and its rules.
func (a *App) AdminSaveImage(ctx context.Context, act *Actor, in AdminImage, create bool) (*AdminImage, error) {
	if !config.ValidImageName(in.Name) {
		return nil, errf(http.StatusBadRequest, "bad_name", "image names: lowercase letters, digits, - and _")
	}
	in.Path = strings.Trim(strings.TrimSpace(in.Path), "/")
	if !registry.ValidPath(in.Path) {
		return nil, errf(http.StatusBadRequest, "bad_path", "path must be the image path inside the registry without tag, e.g. airlock/tools")
	}
	if _, err := a.registryEntry(ctx, in.Registry); err != nil {
		return nil, errf(http.StatusBadRequest, "unknown_registry", "pick one of the configured registries")
	}
	if err := a.checkRoles(ctx, in.Roles); err != nil {
		return nil, err
	}
	cur, err := a.loadImage(ctx, in.Name)
	exists := err == nil
	if exists && cur.MB == "config" {
		return nil, errManaged
	}
	if create && exists {
		return nil, errf(http.StatusConflict, "exists", "image %q already exists", in.Name)
	}
	if !create && !exists {
		return nil, err
	}
	m := metadataOf(&in)
	if err := validateMetadata(&m, in.Overrides); err != nil {
		return nil, err
	}
	var rules *catalogue.Rules
	var det catalogue.Detected
	detFrom := ""
	if create {
		if in.Rules != nil {
			if err := in.Rules.Normalize(); err != nil {
				return nil, ruleErr(err)
			}
			rules = in.Rules
		} else {
			rules, _, _ = a.ruleDefaults(ctx, in.Registry)
		}
		det, detFrom, _ = a.detectLabels(ctx, in.Registry, in.Path, rules)
	} else {
		rules, det = cur.Rules, cur.Detected
		if cur.Registry != in.Registry || cur.Path != in.Path {
			det, detFrom, _ = a.detectLabels(ctx, in.Registry, in.Path, rules)
		}
	}
	overridden := in.Overrides
	if overridden == nil {
		// Minimal admin form: only description and tools are edited; the other overrides stay.
		var old catalogue.Overrides
		if exists {
			old = cur.Overrides
		}
		eff := catalogue.Effective(det.Metadata, old)
		m.Version, m.SourceURL, m.DocsURL, m.Group = eff.Version, eff.SourceURL, eff.DocsURL, eff.Group
		for _, f := range old.Fields() {
			if f != catalogue.FieldDescription && f != catalogue.FieldTools {
				overridden = append(overridden, f)
			}
		}
		if m.Description != det.Description {
			overridden = append(overridden, catalogue.FieldDescription)
		}
		if !slices.Equal(m.Tools, det.Tools) && !(len(m.Tools) == 0 && len(det.Tools) == 0) {
			overridden = append(overridden, catalogue.FieldTools)
		}
	}
	ov := catalogue.BuildOverrides(m, overridden, det)
	if strings.TrimSpace(catalogue.Effective(det.Metadata, ov).Description) == "" {
		return nil, errf(http.StatusBadRequest, "description_required", "Description is required (nothing was detected from the labels).")
	}
	ovb, _ := json.Marshal(ov)
	detb, _ := json.Marshal(det)
	var id int64
	if create {
		rb, _ := json.Marshal(rules)
		if err := a.DB.QueryRowContext(ctx, `INSERT INTO images (name, registry, path, roles, approved, managed_by, detected, overrides, rules,
			detected_from, detected_at, created_by) VALUES ($1,$2,$3,$4,$5,'ui',$6,$7,$8,$9,CASE WHEN $9 <> '' THEN now() END,$10) RETURNING id`,
			in.Name, in.Registry, in.Path, pq.Array(nonNil(in.Roles)), in.Approved, detb, ovb, rb, detFrom, act.ID.Username).Scan(&id); err != nil {
			return nil, err
		}
	} else {
		id = cur.ID
		if _, err := a.DB.ExecContext(ctx, `UPDATE images SET registry=$2, path=$3, roles=$4, approved=$5, detected=$6, overrides=$7,
			detected_from=CASE WHEN $8 <> '' THEN $8 ELSE detected_from END WHERE id=$1`,
			id, in.Registry, in.Path, pq.Array(nonNil(in.Roles)), in.Approved, detb, ovb, detFrom); err != nil {
			return nil, err
		}
	}
	if err := applyEffective(ctx, a.DB, id); err != nil {
		return nil, err
	}
	data := map[string]any{"image": in.Name, "registry": in.Registry, "path": in.Path, "approved": in.Approved, "roles": in.Roles,
		"created": create, "overrides": ov.Fields()}
	if create {
		data["rules"] = rules.Summary()
		data["approved_tags"] = a.initialTags(ctx, act, in.Name, in.ApproveTags)
	}
	a.adminEvent(ctx, act, "image.saved", data)
	return a.AdminGetImage(ctx, in.Name)
}

// initialTags runs the first discovery of a new image, approves the requested tags (default: latest when the
// registry has it, or when the registry could not be read) and applies the rules.
func (a *App) initialTags(ctx context.Context, act *Actor, name string, want []string) []string {
	im, err := a.loadImage(ctx, name)
	if err != nil {
		return nil
	}
	dctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	a.cat.run.Lock()
	res := a.discoverImage(dctx, im, "created")
	a.cat.run.Unlock()
	cancel()
	if want == nil {
		want = []string{}
		var n int
		_ = a.DB.QueryRowContext(ctx, `SELECT count(*) FROM image_tags WHERE image_id=$1 AND tag='latest'`, im.ID).Scan(&n)
		if n > 0 || res.Error != "" {
			want = []string{"latest"}
		}
	}
	var approved []string
	for _, t := range want {
		if !config.ValidTag(t) {
			continue
		}
		if _, err := a.DB.ExecContext(ctx, `INSERT INTO image_tags (image_id, tag, state, source, source_detail, position)
			VALUES ($1,$2,'approved','admin',$3,(SELECT COALESCE(max(position),0)+1 FROM image_tags WHERE image_id=$1 AND position < 1000))
			ON CONFLICT (image_id, tag) DO UPDATE SET state='approved', source='admin', source_detail=$3, state_at=now()
			WHERE image_tags.state <> 'approved'`,
			im.ID, t, act.ID.Username); err == nil {
			approved = append(approved, t)
		}
	}
	if im.Rules != nil {
		_, _ = a.runRules(ctx, im, im.Rules, "created")
	}
	a.refreshMetadata(ctx, im)
	return nonNil(approved)
}

// AdminDeleteImage removes a UI-managed image from the catalogue (running sessions are not affected).
func (a *App) AdminDeleteImage(ctx context.Context, act *Actor, name string) error {
	_, mb, err := a.imageManaged(ctx, name)
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	_, err = a.DB.ExecContext(ctx, `DELETE FROM images WHERE name=$1`, name)
	_, _ = a.DB.ExecContext(ctx, `DELETE FROM favourites WHERE image_name=$1`, name)
	a.adminEvent(ctx, act, "image.deleted", map[string]any{"image": name})
	return err
}

// AdminSaveTag adds or updates a tag of a UI-managed image: approve (or un-approve = ignore, so a rule doesn't
// approve it again), deprecate with an end-of-life date (default: the rule's grace days) or undeprecate. An admin
// decision on deprecation sticks (the auto-deprecate rule leaves the tag alone).
func (a *App) AdminSaveTag(ctx context.Context, act *Actor, image string, t AdminTag) error {
	im, err := a.loadImage(ctx, image)
	if err != nil {
		return err
	}
	if im.MB == "config" {
		return errManaged
	}
	if !config.ValidTag(t.Tag) {
		return errf(http.StatusBadRequest, "bad_tag", "invalid tag %q", t.Tag)
	}
	var curState string
	var curDep bool
	err = a.DB.QueryRowContext(ctx, `SELECT state, deprecated FROM image_tags WHERE image_id=$1 AND tag=$2`, im.ID, t.Tag).Scan(&curState, &curDep)
	isNew := err == sql.ErrNoRows
	if err != nil && !isNew {
		return err
	}
	state := curState
	switch {
	case t.Approved:
		state = catalogue.StateApproved
	case curState == catalogue.StateApproved:
		state = catalogue.StateIgnored
	case isNew:
		state = catalogue.StateDiscovered
	}
	var eol any
	if t.EOL != "" {
		if _, err := time.Parse("2006-01-02", t.EOL); err != nil {
			return errf(http.StatusBadRequest, "bad_eol", "end of life must be YYYY-MM-DD")
		}
		eol = t.EOL
	} else if t.Deprecated && !curDep {
		days := catalogue.DefaultEOLDays
		if im.Rules != nil {
			days = im.Rules.EOLDays
		}
		eol = time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02")
	}
	depChanged := isNew && t.Deprecated || !isNew && t.Deprecated != curDep
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO image_tags (image_id, tag, state, source, source_detail, deprecated, eol, deprecated_source,
		deprecated_detail, deprecated_at, position)
		VALUES ($1,$2,$3,'admin',$4,$5,$6,CASE WHEN $5 THEN 'admin' ELSE '' END,CASE WHEN $5 THEN $4 ELSE '' END,CASE WHEN $5 THEN now() END,
		  (SELECT COALESCE(max(position),0)+1 FROM image_tags WHERE image_id=$1 AND position < 1000))
		ON CONFLICT (image_id, tag) DO UPDATE SET
		  state=$3,
		  source=CASE WHEN image_tags.state=$3 THEN image_tags.source ELSE 'admin' END,
		  source_detail=CASE WHEN image_tags.state=$3 THEN image_tags.source_detail ELSE $4 END,
		  state_at=CASE WHEN image_tags.state=$3 THEN image_tags.state_at ELSE now() END,
		  deprecated=$5, eol=$6,
		  deprecated_source=CASE WHEN $7 THEN 'admin' ELSE image_tags.deprecated_source END,
		  deprecated_detail=CASE WHEN $7 THEN $4 ELSE image_tags.deprecated_detail END,
		  deprecated_at=CASE WHEN $7 AND $5 THEN now() WHEN $7 THEN NULL ELSE image_tags.deprecated_at END`,
		im.ID, t.Tag, state, act.ID.Username, t.Deprecated, eol, depChanged); err != nil {
		return err
	}
	a.adminEvent(ctx, act, "image.tag_saved", map[string]any{"image": image, "tag": t.Tag, "state": state, "deprecated": t.Deprecated, "eol": eol})
	return nil
}

// AdminDeleteTag removes a tag of a UI-managed image (discovery lists it again if the registry still has it).
func (a *App) AdminDeleteTag(ctx context.Context, act *Actor, image, tag string) error {
	id, mb, err := a.imageManaged(ctx, image)
	if err != nil {
		return err
	}
	if mb == "config" {
		return errManaged
	}
	_, err = a.DB.ExecContext(ctx, `DELETE FROM image_tags WHERE image_id=$1 AND tag=$2`, id, tag)
	a.adminEvent(ctx, act, "image.tag_deleted", map[string]any{"image": image, "tag": tag})
	return err
}
