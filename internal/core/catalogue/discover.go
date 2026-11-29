package catalogue

import (
	"context"
	"errors"
	"slices"
	"sort"
	"time"

	"airlock/internal/core/registry"
)

// Source is what discovery needs from a registry (implemented by *registry.Client).
type Source interface {
	Tags(ctx context.Context, path string) ([]string, error)
	ImageConfig(ctx context.Context, path, ref string, platform registry.Platform) (*registry.ImageConfig, error)
}

// NewTag is a tag seen in the registry for the first time.
type NewTag struct {
	Tag     string
	Ignored bool // matched the ignore pattern: stored as ignored, no config fetched
	Digest  string
	Labels  map[string]string // contract labels only
	Version string
	Created time.Time
	Err     string // config fetch failed with this error kind (the tag is still listed)
}

// Discovery is the result of listing one image's tags.
type Discovery struct {
	RegistryTags []string
	New          []NewTag
	// Deferred counts new tags left for a later run because of the per-run config fetch limit.
	Deferred int
}

// Discover lists the tags of path and reads the image config of new ones (known = tags already stored). New tags
// matching the ignore pattern are returned as ignored without a config fetch. At most maxFetch configs are read
// (tracked tags first, then version-aware newest first); the rest are deferred. A rate limit during the config
// fetches ends the run early: what was read is returned together with the error.
func Discover(ctx context.Context, src Source, path string, known map[string]bool, r *Rules, maxFetch int) (*Discovery, error) {
	tags, err := src.Tags(ctx, path)
	if err != nil {
		return nil, err
	}
	d := &Discovery{RegistryTags: tags}
	var fetch []string
	for _, t := range tags {
		if known[t] {
			continue
		}
		if r.IsIgnored(t) {
			d.New = append(d.New, NewTag{Tag: t, Ignored: true})
			continue
		}
		fetch = append(fetch, t)
	}
	sort.SliceStable(fetch, func(i, j int) bool {
		ti, tj := r.IsTracked(fetch[i]), r.IsTracked(fetch[j])
		if ti != tj {
			return ti
		}
		return NaturalLess(fetch[j], fetch[i])
	})
	if len(fetch) > maxFetch {
		d.Deferred = len(fetch) - maxFetch
		fetch = fetch[:maxFetch]
	}
	for i, t := range fetch {
		cfg, err := src.ImageConfig(ctx, path, t, registry.DefaultPlatform)
		if err != nil {
			kind := registry.ErrorKind(err)
			if kind == registry.KindRateLimited || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				d.Deferred += len(fetch) - i
				return d, err
			}
			if kind == "" {
				kind = registry.KindBadResponse
			}
			d.New = append(d.New, NewTag{Tag: t, Err: kind})
			continue
		}
		labels := ContractLabels(cfg.Labels)
		d.New = append(d.New, NewTag{Tag: t, Digest: cfg.Digest, Labels: labels, Version: Detect(labels).Version, Created: cfg.Created})
	}
	return d, nil
}

// PickDetectTag chooses the tag whose labels pre-fill metadata in the add-image flow: the requested one, else
// latest, else the version-aware highest release tag, else the highest non-ignored tag.
func PickDetectTag(tags []string, r *Rules, want string) string {
	if want != "" {
		return want
	}
	if slices.Contains(tags, "latest") {
		return "latest"
	}
	best, bestRel := "", false
	for _, t := range tags {
		if r.IsIgnored(t) {
			continue
		}
		rel := r.IsRelease(t)
		if best == "" || rel && !bestRel || rel == bestRel && NaturalLess(best, t) {
			best, bestRel = t, rel
		}
	}
	return best
}
