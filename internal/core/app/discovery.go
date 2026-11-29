package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"airlock/internal/core/catalogue"
	"airlock/internal/core/registry"
	"airlock/internal/core/runtime"
	"airlock/internal/core/settings"
)

// Discovery bounds (decision D3): config fetches per image and run, and Docker Hub's minimum interval.
const (
	maxConfigFetches    = 20
	maxConfigFetchesHub = 5
	hubMinInterval      = time.Hour
)

// DiscoveryResult is the outcome of one image's discovery run.
type DiscoveryResult struct {
	Image        string          `json:"image"`
	RegistryTags int             `json:"registry_tags"`
	New          []string        `json:"new"`     // new tags listed as discovered
	Ignored      int             `json:"ignored"` // new tags matching the ignore pattern
	Deferred     int             `json:"deferred"`
	Plan         *catalogue.Plan `json:"plan,omitempty"`
	Error        string          `json:"error,omitempty"`   // registry error kind
	Skipped      string          `json:"skipped,omitempty"` // no_rules (config image without rules) | rate_limited (back-off)
}

// discoveryEnabled: a config image without rules gets no discovery (decision D1).
func discoveryEnabled(im *imageInfo) bool { return !(im.MB == "config" && im.Rules == nil) }

func (a *App) registryIsHub(ctx context.Context, key string) bool {
	e, err := a.registryEntry(ctx, key)
	return err == nil && e.row.Endpoint.APIHost() == "registry-1.docker.io"
}

// recordCheck stores the outcome of a discovery run on the image (tags < 0: keep the old count). A new error kind
// is audited once (image.check_failed).
func (a *App) recordCheck(ctx context.Context, im *imageInfo, tags int, err error) {
	kind := ""
	if err != nil {
		kind = registryErrKind(err)
	}
	_, _ = a.DB.ExecContext(ctx, `UPDATE images SET checked_at=now(), check_error=$2, registry_tags=CASE WHEN $3 >= 0 THEN $3 ELSE registry_tags END
		WHERE id=$1`, im.ID, kind, tags)
	if kind != "" && kind != im.CheckError {
		a.Audit.Emit(ctx, auditSys("image.check_failed", "", map[string]any{"image": im.Name, "registry": im.Registry, "path": im.Path,
			"kind": kind, "error": truncate(err.Error(), 300)}))
	}
	im.CheckError = kind
}

// discoverImage lists the image's tags, stores new ones (discovered or ignored), applies the rules and refreshes
// the detected metadata.
func (a *App) discoverImage(ctx context.Context, im *imageInfo, trigger string) *DiscoveryResult {
	res := &DiscoveryResult{Image: im.Name, New: []string{}}
	if !discoveryEnabled(im) {
		res.Skipped = "no_rules"
		return res
	}
	if a.cat.blocked(im.Registry) {
		res.Skipped, res.Error = "rate_limited", registry.KindRateLimited
		return res
	}
	c, err := a.registryClient(ctx, im.Registry)
	if err != nil {
		a.recordCheck(ctx, im, -1, err)
		res.Error = registryErrKind(err)
		return res
	}
	maxFetch := maxConfigFetches
	if c.Endpoint().APIHost() == "registry-1.docker.io" {
		maxFetch = maxConfigFetchesHub
	}
	known := map[string]bool{}
	rows, err := a.DB.QueryContext(ctx, `SELECT tag FROM image_tags WHERE image_id=$1`, im.ID)
	if err != nil {
		res.Error = "internal"
		return res
	}
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			known[t] = true
		}
	}
	rows.Close()
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	d, err := catalogue.Discover(cctx, c, im.Path, known, im.Rules, maxFetch)
	cancel()
	a.cat.noteRateLimit(im.Registry, err)
	a.setRegistryStatus(ctx, im.Registry, err)
	if d == nil {
		a.recordCheck(ctx, im, -1, err)
		res.Error = registryErrKind(err)
		return res
	}
	if err != nil {
		res.Error = registryErrKind(err)
	}
	now := time.Now()
	for _, n := range d.New {
		if n.Ignored {
			reason := ""
			if im.Rules != nil {
				reason = "ignore pattern " + im.Rules.IgnorePattern
			}
			if _, err := a.DB.ExecContext(ctx, `INSERT INTO image_tags (image_id, tag, position, state, source, source_detail)
				VALUES ($1,$2,1000,'ignored','discovery',$3) ON CONFLICT DO NOTHING`, im.ID, n.Tag, reason); err == nil {
				res.Ignored++
			}
			continue
		}
		labels, _ := json.Marshal(nonNilMap(n.Labels))
		var created any
		if !n.Created.IsZero() {
			created = n.Created
		}
		pushed := catalogue.PushTime(n.Created, now, now)
		if _, err := a.DB.ExecContext(ctx, `INSERT INTO image_tags (image_id, tag, position, state, source, digest, version, labels,
			created_at, published_at, moved_at, checked_at)
			VALUES ($1,$2,1000,'discovered','discovery',$3,$4,$5,$6,$7,now(),CASE WHEN $3 <> '' THEN now() END) ON CONFLICT DO NOTHING`,
			im.ID, n.Tag, n.Digest, n.Version, labels, created, pushed); err == nil {
			res.New = append(res.New, n.Tag)
		}
	}
	res.RegistryTags, res.Deferred = len(d.RegistryTags), d.Deferred
	a.recordCheck(ctx, im, len(d.RegistryTags), err)
	if len(res.New) > 0 || res.Ignored > 0 {
		a.Audit.Emit(ctx, auditSys("image.tag_discovered", "", map[string]any{"image": im.Name, "registry": im.Registry, "path": im.Path,
			"tags": res.New, "ignored": res.Ignored, "deferred": res.Deferred, "trigger": trigger}))
	}
	if im.Rules != nil {
		p, err := a.runRules(ctx, im, im.Rules, trigger)
		if err != nil {
			a.Log.Warn("discovery: rules", "image", im.Name, "error", err.Error())
		} else {
			res.Plan = &p
		}
	}
	a.refreshMetadata(ctx, im)
	return res
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// refreshMetadata re-reads detected metadata from the newest approved tag whose labels are known. Overrides stick.
func (a *App) refreshMetadata(ctx context.Context, im *imageInfo) {
	var tag string
	var lb []byte
	err := a.DB.QueryRowContext(ctx, `SELECT tag, labels FROM image_tags WHERE image_id=$1 AND state='approved' AND digest<>''
		ORDER BY published_at DESC NULLS LAST, position LIMIT 1`, im.ID).Scan(&tag, &lb)
	if err != nil {
		return
	}
	var labels map[string]string
	_ = json.Unmarshal(lb, &labels)
	d := catalogue.Detect(labels)
	var from string
	_ = a.DB.QueryRowContext(ctx, `SELECT detected_from FROM images WHERE id=$1`, im.ID).Scan(&from)
	changed := detectedChanges(im.Detected, d)
	if len(changed) == 0 && from == tag {
		return
	}
	b, _ := json.Marshal(d)
	if _, err := a.DB.ExecContext(ctx, `UPDATE images SET detected=$2, detected_from=$3, detected_at=now(), detect_error='' WHERE id=$1`, im.ID, b, tag); err != nil {
		return
	}
	_ = applyEffective(ctx, a.DB, im.ID)
	if len(changed) > 0 {
		var sticky []string
		for _, f := range changed {
			if slices.Contains(im.Overrides.Fields(), f) {
				sticky = append(sticky, f)
			}
		}
		a.Audit.Emit(ctx, auditSys("image.metadata_detected", "", map[string]any{"image": im.Name, "from_tag": tag, "fields": changed,
			"overridden": nonNil(sticky)}))
	}
	im.Detected = d
}

// detectedChanges lists the fields whose detected value changed.
func detectedChanges(old, cur catalogue.Detected) []string {
	var out []string
	o, c := old.Metadata, cur.Metadata
	if o.Description != c.Description {
		out = append(out, catalogue.FieldDescription)
	}
	if !slices.Equal(o.Tools, c.Tools) && !(len(o.Tools) == 0 && len(c.Tools) == 0) {
		out = append(out, catalogue.FieldTools)
	}
	if o.Version != c.Version {
		out = append(out, catalogue.FieldVersion)
	}
	if o.SourceURL != c.SourceURL {
		out = append(out, catalogue.FieldSourceURL)
	}
	if o.DocsURL != c.DocsURL {
		out = append(out, catalogue.FieldDocsURL)
	}
	if o.Group != c.Group {
		out = append(out, catalogue.FieldGroup)
	}
	return out
}

func (a *App) listImageInfos(ctx context.Context, where string, args ...any) ([]*imageInfo, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT `+imageInfoCols+` FROM images WHERE `+where+` ORDER BY checked_at NULLS FIRST, name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*imageInfo
	for rows.Next() {
		im, err := scanImageInfo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, im)
	}
	return out, rows.Err()
}

// maybeDiscover runs discovery for the images that are due (catalogue.discovery_interval; Docker Hub at most hourly).
func (a *App) maybeDiscover(ctx context.Context) {
	snap, err := a.Snapshot(ctx)
	if err != nil {
		return
	}
	every := snap.Duration(settings.KeyDiscoveryInterval)
	if every <= 0 || !a.cat.run.TryLock() {
		return
	}
	defer a.cat.run.Unlock()
	list, err := a.listImageInfos(ctx, `TRUE`)
	if err != nil {
		return
	}
	for _, im := range list {
		if ctx.Err() != nil {
			return
		}
		if !discoveryEnabled(im) {
			continue
		}
		due := every
		if a.registryIsHub(ctx, im.Registry) {
			due = max(due, hubMinInterval)
		}
		if im.CheckedAt.Valid && time.Since(im.CheckedAt.Time) < due {
			continue
		}
		a.discoverImage(ctx, im, "schedule")
	}
}

// CheckImagesNow runs discovery for every image (ignoring the interval, honouring rate-limit back-offs), the digest
// check and the EOL cleanup (admin "Check all now").
func (a *App) CheckImagesNow(ctx context.Context) []*DiscoveryResult {
	a.cat.run.Lock()
	out := []*DiscoveryResult{}
	if list, err := a.listImageInfos(ctx, `TRUE`); err == nil {
		for _, im := range list {
			if discoveryEnabled(im) {
				out = append(out, a.discoverImage(ctx, im, "check"))
			}
		}
	}
	a.cat.run.Unlock()
	a.checkImages(ctx)
	a.processEOL(ctx)
	return out
}

// AdminCheckImage runs discovery, the digest check and the EOL cleanup for one image ("Check now").
func (a *App) AdminCheckImage(ctx context.Context, act *Actor, name string) (*DiscoveryResult, error) {
	im, err := a.loadImage(ctx, name)
	if err != nil {
		return nil, err
	}
	a.cat.run.Lock()
	res := a.discoverImage(ctx, im, "check")
	a.cat.run.Unlock()
	a.checkImages(ctx)
	a.processEOL(ctx)
	a.adminEvent(ctx, act, "image.checked", map[string]any{"image": name, "new": res.New, "error": res.Error})
	return res, nil
}

// --- end of life (Arch §2: the reconciler removes images whose tags reached end of life)

// eolTag is one tag of an image with at least one EOL tag, for the cleanup selection.
type eolTag struct {
	ImageID               int64
	Image, Registry, Path string
	Repo, Tag, Digest     string
	EOLPassed, Removed    bool
}

// sessionUse is a non-ended session's image use.
type sessionUse struct{ Registry, Path, Tag, Digest string }

// eolRemoval is what the cleanup removes for one tag.
type eolRemoval struct {
	Tag  eolTag
	Refs []string
}

// selectEOLRemovals picks EOL tags no session uses and the local references to remove: repo:tag, plus repo@digest
// when no live (not end-of-life) tag of the same image has that digest. A shared digest with a live tag stays.
func selectEOLRemovals(tags []eolTag, used []sessionUse) []eolRemoval {
	var out []eolRemoval
	for _, t := range tags {
		if !t.EOLPassed || t.Removed {
			continue
		}
		inUse := false
		for _, s := range used {
			if s.Registry == t.Registry && s.Path == t.Path && (s.Tag == t.Tag || t.Digest != "" && s.Digest == t.Digest) {
				inUse = true
				break
			}
		}
		if inUse {
			continue
		}
		refs := []string{t.Repo + ":" + t.Tag}
		if t.Digest != "" {
			shared := false
			for _, o := range tags {
				if o.ImageID == t.ImageID && o.Tag != t.Tag && !o.EOLPassed && o.Digest == t.Digest {
					shared = true
				}
			}
			if !shared {
				refs = append(refs, t.Repo+"@"+t.Digest)
			}
		}
		out = append(out, eolRemoval{Tag: t, Refs: refs})
	}
	return out
}

// processEOL audits tags that reached end of life (once) and removes their local images when no session uses them
// (decision D4: immediately).
func (a *App) processEOL(ctx context.Context) {
	rows, err := a.DB.QueryContext(ctx, `UPDATE image_tags t SET eol_reached_at=now() FROM images i
		WHERE i.id=t.image_id AND t.eol < current_date AND t.eol_reached_at IS NULL RETURNING i.name, t.tag, t.eol`)
	if err == nil {
		for rows.Next() {
			var name, tag string
			var eol time.Time
			if rows.Scan(&name, &tag, &eol) == nil {
				a.Audit.Emit(ctx, auditSys("image.tag_eol", "", map[string]any{"image": name, "tag": tag, "eol": eol.Format("2006-01-02")}))
			}
		}
		rows.Close()
	}
	rows, err = a.DB.QueryContext(ctx, `SELECT t.image_id, i.name, i.registry, i.path, t.tag, t.digest, COALESCE(t.eol < current_date, FALSE),
		t.local_removed_at IS NOT NULL
		FROM image_tags t JOIN images i ON i.id=t.image_id
		WHERE t.image_id IN (SELECT image_id FROM image_tags WHERE eol < current_date AND local_removed_at IS NULL)`)
	if err != nil {
		return
	}
	var tags []eolTag
	for rows.Next() {
		var t eolTag
		if rows.Scan(&t.ImageID, &t.Image, &t.Registry, &t.Path, &t.Tag, &t.Digest, &t.EOLPassed, &t.Removed) == nil {
			t.Repo = a.imageRef(ctx, t.Registry, t.Path)
			if t.Repo != "" {
				tags = append(tags, t)
			}
		}
	}
	rows.Close()
	if len(tags) == 0 {
		return
	}
	var used []sessionUse
	if rows, err = a.DB.QueryContext(ctx, `SELECT registry, path, tag, digest FROM sessions WHERE state<>'ended'`); err != nil {
		return
	}
	for rows.Next() {
		var s sessionUse
		if rows.Scan(&s.Registry, &s.Path, &s.Tag, &s.Digest) == nil {
			used = append(used, s)
		}
	}
	rows.Close()
	for _, r := range selectEOLRemovals(tags, used) {
		ok := true
		for _, ref := range r.Refs {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := a.RT.RemoveImage(cctx, ref)
			cancel()
			if errors.Is(err, runtime.ErrNotImplemented) {
				return
			}
			if err != nil {
				// Docker refuses (409) while a container still uses the image: retried on the next run.
				a.Log.Info("eol cleanup: not removed yet", "ref", ref, "error", err.Error())
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if res, err := a.DB.ExecContext(ctx, `UPDATE image_tags SET local_removed_at=now() WHERE image_id=$1 AND tag=$2 AND local_removed_at IS NULL`,
			r.Tag.ImageID, r.Tag.Tag); err == nil {
			if n, _ := res.RowsAffected(); n == 1 {
				a.Audit.Emit(ctx, auditSys("image.local_removed", "", map[string]any{"image": r.Tag.Image, "tag": r.Tag.Tag, "refs": r.Refs,
					"reason": "end of life"}))
			}
		}
	}
}
