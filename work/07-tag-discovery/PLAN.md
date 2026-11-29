# PLAN — 07-tag-discovery

> Written before coding. Author: Implementer · Date: 2026-11-29 · Prompt: [PROMPT.md](PROMPT.md) (no subagents in this item)

## Goal

Stage C items **C3 + C4** (backend + API): the Core reads image labels from the registry and pre-fills metadata with sticky per-field overrides; it lists every catalogue image's tags on a schedule, inserts new ones as *discovered* (or *ignored*), applies the per-image auto-approve / auto-deprecate rules (Q40/Q41) with a dry run and per-registry defaults, audits every automatic change, and removes local images of end-of-life tags once no session uses them. The approved catalogue UI is work item 08; here the existing admin UI only gets small functional adaptations.

## Context read

- `AGENTS.md` (§6.1 bounded commands), `.github/agents/implementer.agent.md`, `.github/agents/tester.agent.md`
- `docs/roadmap/C-image-catalogue.md` v0.3 (C3, C4, out of scope, acceptance criteria)
- `work/06-registry-client/HANDOVER.md`, `PLAN.md` (H1–H7), `TEST-REPORT.md`
- `docs/03-architecture.md` v0.10 §2, §6 (C5, C7), §6.1, §8, §9/§9.1 (Q7a), §10.2
- `docs/02-ux-flows.md` v0.12 §4, §5 (*Image catalogue*)
- `docs/04-open-questions.md` v0.13: Q40, Q41, Q42 decided; Q7a open (objects removed from config)
- `mockups/web/image-catalogue/APPROVED.md` + round-02 screenshots `admin-image`, `admin-rules`, `admin-discovered`, `add-detected` (behaviour and API shape only)
- Code: `internal/core/registry` (client, fake), `internal/core/app/{reconcile,admin,user,configapply,registries,sessions}.go`, `internal/core/runtime`, `internal/core/settings`, `internal/core/server/server.go`, `internal/webgw/static/js/admin.js`, `images/seed.sh`, `scripts/e2e/*`

## Design

### New package `internal/core/catalogue` (pure logic, Core only, standard library)

Everything that decides something is a pure function, so it is unit-tested without PostgreSQL and the reconciler, the *save rules* path and the dry run share one code path.

| File | Contents |
|------|----------|
| `rules.go` | `Rules` (JSON shape below), presets, `Normalize` (compile + validate), `BuiltinDefaults`, `Summary` |
| `evaluate.go` | `Tag` (state as stored), `Evaluate(rules, tags, now) Plan`, `WaitReason` (why a discovered tag waits) |
| `labels.go` | `Detect(labels) Metadata` (C3 precedence), `ParseTools`, `Effective(detected, overrides)` |
| `order.go` | `PushTime` (created vs first seen), `SortNewest`, `NaturalLess` (version-aware tag compare) |
| `discover.go` | `Source` interface (`Tags`, `ImageConfig`; implemented by `*registry.Client`), `Discover(ctx, src, path, known, rules, limit)` → new tags with their config data, bounded config fetches |

### Rules (Q40/Q41) — JSON shape (stored as JSONB, same shape in the config file and the API)

```jsonc
{
  "release_preset": "x.y",              // x.y | x.y.z | YYYY.MM | custom
  "release_pattern": "^\\d+\\.\\d+$",   // custom only; presets fill it in. Go regexp, wrapped as ^(?:…)$, ≤ 200 chars
  "auto_approve": true,                 // approve discovered tags matching the release pattern
  "tracked": ["latest", "production"],  // tracked moving tags: auto-approved, never deprecated
  "ignore_pattern": "^sha-|^pr-",       // searched, not anchored (^sha- = prefix): matching tags never reach the inbox; "" = none
  "keep_newest": 4,                     // auto-deprecate: keep the newest N approved release tags; 0 = off
  "older_than_days": 0,                 // also deprecate release tags older than X days; 0 = off (never the newest one)
  "eol_days": 30                        // grace: end of life = deprecation date + N days (1–3650)
}
```

- **Release tag** = a tag matching the release pattern. Only release tags are auto-approved by pattern and auto-deprecated.
- **Newest** = push time (see Q-B), tie-break: version-aware tag compare (`NaturalLess`).
- **Keep newest N:** rank the *approved*, non-tracked release tags newest first; every one at rank ≥ N that is not deprecated and has no admin decision on deprecation gets `deprecated`, `eol = today + eol_days`, `deprecated_source = rule`, detail `keep newest N`.
- **Older than X days:** approved release tags pushed before `now − X days` are deprecated too, except the newest release tag (an image that stopped releasing keeps one usable tag).
- **Never auto-deprecated:** tracked tags, config-pinned tags, tags with `deprecated_source = admin` (an admin *Undeprecate* sticks), tags already deprecated.
- **Ignore pattern:** new tags matching it are `ignored` (no config fetch). When the pattern changes, discovered tags that now match become ignored and rule-ignored tags that no longer match become discovered again. Admin-ignored tags stay ignored.
- **Auto-approve:** discovered tags that match the release pattern (when `auto_approve`) or are tracked → `approved`, `source = rule` (detail = pattern) or `tracked`.
- **Image without rules** (`rules` NULL, e.g. a config image without `rules`): discovery still lists tags (all *discovered*, reason *no auto-approve rule*) — see Q-A for config images.
- **Dry run** = `Evaluate(proposed rules, current tag rows)`; **saving** rules runs exactly the same `Evaluate` on the same rows and applies the plan. So the dry run is by construction what saving does. Newly listed registry tags come in through discovery runs (scheduled or *Check now*), which also call `Evaluate`.

### State store: migration `0006_tag_discovery.sql`

v1 was never released (H6): no data migration; `make reset` after pulling.

```sql
-- image_tags: state replaces the approved flag
ALTER TABLE image_tags DROP COLUMN approved;
ALTER TABLE image_tags ADD COLUMN state TEXT NOT NULL DEFAULT 'approved';      -- approved | discovered | ignored
ALTER TABLE image_tags ADD COLUMN source TEXT NOT NULL DEFAULT 'admin';        -- how it got its state: config | admin | rule | tracked | discovery
ALTER TABLE image_tags ADD COLUMN source_detail TEXT NOT NULL DEFAULT '';      -- rule pattern, admin username, …
ALTER TABLE image_tags ADD COLUMN state_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE image_tags ADD COLUMN deprecated_source TEXT NOT NULL DEFAULT '';  -- '' | config | admin | rule (admin also for an explicit undeprecate)
ALTER TABLE image_tags ADD COLUMN deprecated_detail TEXT NOT NULL DEFAULT '';  -- e.g. "keep newest 4", admin username
ALTER TABLE image_tags ADD COLUMN deprecated_at TIMESTAMPTZ;
ALTER TABLE image_tags ADD COLUMN created_at TIMESTAMPTZ;                      -- config blob "created" of the current digest
ALTER TABLE image_tags ADD COLUMN first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE image_tags ADD COLUMN moved_at TIMESTAMPTZ;                        -- when Airlock first saw the current digest
ALTER TABLE image_tags ADD COLUMN labels JSONB NOT NULL DEFAULT '{}';          -- contract labels of the current digest (C5 keys only)
ALTER TABLE image_tags ADD COLUMN eol_reached_at TIMESTAMPTZ;                  -- set once, for the image.tag_eol event
ALTER TABLE image_tags ADD COLUMN local_removed_at TIMESTAMPTZ;                -- EOL cleanup done
CREATE INDEX image_tags_state_idx ON image_tags (state);
-- published_at (existing) = push time used for "newest": created when plausible, else moved_at/first_seen_at (Q-B)

-- images: effective metadata stays in description/tools (+ new columns); detected and overridden values are kept apart
ALTER TABLE images ADD COLUMN group_name TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN version TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN docs_url TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN detected JSONB NOT NULL DEFAULT '{}';            -- {description, tools, version, source_url, docs_url, group}
ALTER TABLE images ADD COLUMN overrides JSONB NOT NULL DEFAULT '{}';           -- field -> value; a present key sticks
ALTER TABLE images ADD COLUMN detected_from TEXT NOT NULL DEFAULT '';          -- tag the labels were read from
ALTER TABLE images ADD COLUMN detected_at TIMESTAMPTZ;
ALTER TABLE images ADD COLUMN detect_error TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN rules JSONB;                                     -- NULL = no rules (manual image)
ALTER TABLE images ADD COLUMN checked_at TIMESTAMPTZ;                          -- last discovery run
ALTER TABLE images ADD COLUMN check_error TEXT NOT NULL DEFAULT '';            -- error kind of the last run ('' = ok)
ALTER TABLE images ADD COLUMN registry_tags INTEGER NOT NULL DEFAULT 0;        -- tags in the registry at the last run
ALTER TABLE images ADD COLUMN created_by TEXT NOT NULL DEFAULT '';

CREATE TABLE registry_rule_defaults (
  registry   TEXT PRIMARY KEY REFERENCES registries(key) ON UPDATE CASCADE ON DELETE CASCADE,
  rules      JSONB NOT NULL,
  managed_by TEXT NOT NULL DEFAULT 'ui',                                       -- config (registry.registries[].rule_defaults) | ui
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Effective metadata per field = override if present, else detected value. Fields: `description`, `tools`, `version`, `source_url`, `docs_url`, `group`. When the admin saves a field and nothing was detected for it, the value is stored as an override (*manual*). Metadata source per image for the 08 table: `labels` (no overrides), `overridden` (≥ 1 override and something detected), `manual` (nothing detected).

### Label precedence (C3)

| Field | Labels, first non-empty wins |
|-------|------------------------------|
| description | `airlock.description`, `org.opencontainers.image.description` |
| tools | `airlock.tools` (see Q-E), else empty |
| version | `airlock.version`, `org.opencontainers.image.version` (also stored per tag) |
| source_url | `org.opencontainers.image.source` |
| docs_url | `org.opencontainers.image.documentation` |
| group | `airlock.group` (optional label) |

Platform `linux/amd64` (already in `registry.Client.ImageConfig`). Values are length-limited (description 500, tool 64 × 50, URLs 500 and `http(s)://` only).

### Discovery, rules and checks in the reconciler

Per run (`catalogue.discovery_interval`, a new duration setting, UI-editable and config-lockable, `0` = off; also *Check now*):

1. Per catalogue image with discovery enabled: `Tags(path)` (paginated). On error: `images.check_error` = kind, registry status updated; `rate_limited` → back off that registry until `Retry-After` (default 15 min) and skip its other images this run.
2. New tags: matching the ignore pattern → `ignored` (no further request). Others → fetch `ImageConfig` (bounded: ≤ 20 config fetches per image per run, ≤ 5 for Docker Hub) → insert `discovered` with digest, version, created, labels, push time. Tags beyond the bound are inserted on later runs.
3. `Evaluate(rules)` → apply plan (approve, ignore/unignore, deprecate + EOL), each change audited, reason stored on the row.
4. Detected metadata refreshed from the **newest approved tag** (labels stored per tag); overrides stick.
5. One `image.tag_discovered` event per image and run (tags + ignored count), only when something new appeared.

The existing 60 s digest check of approved tags (`checkImages`) stays (prefetch + *newer available*, v1 behaviour) but takes version, labels and created time from the **config blob** instead of the pull, records `moved_at`, skips deprecated-past-EOL tags and honours the rate-limit back-off.

### EOL and cleanup

- Auto-deprecation sets `deprecated`, `eol = today + eol_days` (grace per rule, default 30).
- A tag whose EOL date passed: `image.tag_eol` once (`eol_reached_at`); it already can't start sessions (`resolveImage`).
- Cleanup: EOL tags with `local_removed_at IS NULL` and **no non-ended session** on that registry + path with the same tag or digest → `RT.RemoveImage(repo:tag)`, plus `repo@digest` when no other live tag of the image has that digest. Not-found counts as removed. Docker refuses to remove an image a container uses (409) → retried next run. Audited `image.local_removed`.
- New runtime method `RemoveImage(ctx, ref) error`: Docker driver (`DELETE /images/{ref}`, not forced); Kubernetes stub `ErrNotImplemented` (cleanup skipped; kubelet GC handles images in stage E).

### Admin API (permission `admin:images`, relayed by the web gateway under `/api/admin/…`)

| Method + path | Purpose |
|---------------|---------|
| `GET /v1/admin/images` | list (extended: group, version, links, detected, overrides, metadata source, rules + summary, discovered/ignored counts, last check, error; tags with state, source, reason, deprecation reason, push time, moving, local removal) |
| `GET /v1/admin/images/{name}` | one image (same shape) |
| `POST /v1/admin/images/detect` | `{registry, path, tag?, rules?}` → detected fields (+ label names), the tag read, platform, digest, registry tags with rule result (`approve` pre-ticked / `discovered` / `ignored`), counts, the rules used (registry defaults unless given). Errors: `registry_auth_failed` (502, with registry key), `path_not_found` (404), other `registry_<kind>` |
| `POST /v1/admin/images` / `PUT …/{name}` | save: + `group`, `version`, `source_url`, `docs_url`, `overrides` (field names the admin overrides), `rules` (create: registry defaults when omitted), `approve_tags` (create: initial tags; default `latest` when present). Detection runs server-side; description required |
| `GET /v1/admin/images/{name}/rules` | `{rules, source: image|none, defaults, presets, locked}` |
| `PUT /v1/admin/images/{name}/rules` | save + apply → the applied plan (`admin.image.rules_saved` + automatic events) |
| `POST /v1/admin/images/{name}/rules/dry-run` | plan for proposed rules, nothing written |
| `POST /v1/admin/images/{name}/tags/{tag}/approve` | `{tracked: bool}`; *Approve as tracked* also adds the tag to the rule's tracked list |
| `POST /v1/admin/images/{name}/tags/{tag}/ignore` | ignore a discovered tag |
| `POST /v1/admin/discovered/bulk` | `{action: approve|ignore, items: [{image, tag}]}` |
| `GET /v1/admin/discovered` | cross-image inbox (`?registry=`): image, registry, tag, version, push time, why it waits |
| `GET /v1/admin/catalogue/activity` | automatic changes of the last N days (`?days=7`, from the audit log) |
| `POST /v1/admin/images/check` | existing; now discovery + digest check + EOL cleanup (async; `?wait=1` synchronous for tests) |
| `POST /v1/admin/images/{name}/check` | *Check now* for one image (synchronous, returns the run result) |
| `GET/PUT /v1/admin/registries/{key}/rule-defaults` | per-registry defaults (locked when set in the config file) |

`PUT /v1/admin/images/{name}/tags/{tag}` stays (manual tag add, deprecate with EOL, undeprecate) and records `source/deprecated_source = admin`.

### User catalogue

`api.CatalogueImage` + `group`, `version`, `source_url`, `docs_url`; `api.CatalogueTag` + `moving` (tracked tag). Only `state = approved` tags; tags ordered **newest first** by push time (tie: moving first, then version-aware), so 08 takes the first 3. Discovered and ignored tags never reach users (API, SSH picker, web).

### Config file

- `images[].rules` (optional, rules object), `images[].group` (optional). `description`/`tools` stay optional; a value set in the file is the effective value (locked), an empty one falls back to detection.
- `registry.registries[].rule_defaults` (optional): defaults for new images of that registry, locked in the UI.
- Config-listed tags are pinned (`source = config`, never auto-deprecated, their `deprecated`/`eol` come from the file). `ApplyConfig` only deletes **config-sourced** tags that left the file; discovered / rule-approved tags of config images stay in the DB (see Q-A).
- Dev `config/airlock.jsonc`: `local` gets rule defaults (x.y, auto-approve, track `latest`, ignore `^sha-|^pr-`, keep 4, 30 d); `ansible` gets `rules` so `make publish IMAGE=ansible VERSION=1.x` shows discovery + auto-approve.

### Image contract and dev pipeline

- Arch §6 C5: recommend `org.opencontainers.image.description|version|source|documentation` next to `airlock.*`; `airlock.group` optional.
- `images/*/Dockerfile`: add the OCI labels; `DESCRIPTION` build arg (default = today's text) so the E2E can push a tag with different labels.
- `images/seed.sh publish-tag IMAGE PATH TAG [VERSION] [DESCRIPTION]`: build `images/IMAGE` and push it as `registry:5000/airlock/PATH:TAG` (E2E: release, `-rc`, `sha-…` tags on a throwaway path). `make publish-tag …` wrapper.

### Audit events (Arch §8)

Core (`channel system`): `image.tag_discovered` (per image per run: `tags`, `ignored`), `image.tag_auto_approved` (`tag`, `by: rule|tracked`, `rule`), `image.tag_auto_ignored`, `image.tag_auto_deprecated` (`tag`, `reason`, `eol`), `image.tag_eol`, `image.local_removed` (`tag`, `refs`), `image.metadata_detected` (changed field names, from tag), `image.check_failed` (on transition to an error kind). Admin: `admin.image.rules_saved` (summary + plan counts), `admin.image.tag_approved` (`tracked`), `admin.image.tag_ignored`, `admin.registry.rule_defaults_saved`, plus the existing `admin.image.saved|deleted|tag_saved|tag_deleted`. Never a credential.

### Minimal admin UI (`admin.js`)

Per image panel: discovered tags with *Approve* / *Ignore* / *Approve as tracked*, approved tags with the reason text (*auto-approved by rule …*, *auto-deprecated: keep newest 4*), a plain rules form with *Dry run* and *Save rules*, *Check now*, detected vs overridden metadata in the edit form, the `catalogue.discovery_interval` setting row. No mockup styling (08).

## Scope

- [ ] `registrytest` fake (moved from `fake_test.go`, + rate limit, created time per image, request counter)
- [ ] `internal/core/catalogue` + unit tests
- [ ] Migration 0006, config (`rules`, `group`, `rule_defaults`), setting `catalogue.discovery_interval`
- [ ] Discovery + rules + metadata refresh in the reconciler; checkImages from config blob
- [ ] Admin API (detect, save, rules, dry run, defaults, tag actions, bulk, inbox, activity, check)
- [ ] EOL cleanup + `RuntimeDriver.RemoveImage`
- [ ] User catalogue fields + ordering
- [ ] Image contract labels, `seed.sh publish-tag`
- [ ] Minimal admin UI
- [ ] E2E `scripts/e2e/catalogue_checks.py`; default + LDAP + OIDC runs; TEST-REPORT.md
- [ ] Docs (Arch §6/§8/§9, UX §4/§5 if needed, stage C, roadmap README, README) in both versions

## Out of scope

- The approved catalogue / add-image / registries UI (08), SSH picker search (08)
- Removing tags that disappeared from the registry (recorded only; see risks)
- Vulnerability scans, signatures, building images (G9)
- Kubernetes image cleanup (stage E; the stub returns `ErrNotImplemented`)

## Approach / steps (small commits)

1. Plan + questions (this file) → human answers.
2. `registrytest` fake; `catalogue` package with unit tests.
3. Migration, config, settings; adapt existing queries (`approved` → `state`).
4. Discovery/rules/metadata in the app + reconciler; RemoveImage + EOL cleanup.
5. Admin API + server routes; user catalogue.
6. Image labels, seed `publish-tag`, dev config.
7. Minimal admin UI.
8. E2E checks, runs in three modes, TEST-REPORT.md.
9. Docs, STATUS, HANDOVER, SUMMARY.

## Test strategy

- Unit (`make test`): rule evaluation (presets, custom regex, ignore, tracked, keep N, older than X, grace days, moving never deprecated, admin undeprecate sticks, pinned tags, dry run == apply), label precedence and override stickiness, newest ordering (created vs first seen, natural compare), discovery against the fake registry (pagination, new/ignored split, bounded fetches, rate limit with Retry-After, auth failure), EOL cleanup selection (in use vs unused, shared digest).
- E2E (by me, no subagents; `scripts/e2e/catalogue_checks.py`): publish → discovered → auto-approved; `sha-…` ignored; older release auto-deprecated with EOL +30 d; audited without secrets; detect pre-fills description/tools; override sticks after a new tag with other labels; dry run == save; discovered tags not in the user catalogue; EOL cleanup only when unused. Default mode full, LDAP and OIDC smoke.

## Risks

- `make reset` needed (schema change; H6).
- BuildKit in DinD may produce identical digests for identical inputs; E2E publishes unique versions per run.
- Many auto-approved tags + prefetch could pull a lot; prefetch skips deprecated tags and keep-newest bounds the set.
- Tags removed from the registry stay approved in the DB and fail on pull; only recorded (`registry_tags` count), handled later.
- Docker Hub anonymous limits: config fetches count as pulls; bounded per run plus interval floor (Q-C).

## Decisions (human, 2026-11-29)

All recommendations accepted, no further notes.

| # | Decision |
|---|----------|
| D1 (Q-A) | **(a)** Config images may carry `rules`; listed tags are pinned; discovered / rule-approved tags live in the DB, visible but read-only in the UI; a config image without `rules` gets no discovery. |
| D2 (Q-B) | Newest = config blob `created` when plausible (≥ 2000-01-01, ≤ now + 1 day), else first time Airlock saw the digest. Same for moving tags. |
| D3 (Q-C) | `catalogue.discovery_interval` default **15 min** (`0` = off); `docker.io` registries at most every **1 h** and ≤ **5** config fetches per image per run. |
| D4 (Q-D) | EOL cleanup **immediately** once the EOL date has passed and no session uses the tag. |
| D5 (Q-E) | `airlock.tools`: comma-separated, or a JSON array when the value starts with `[`. |
| D6 (Q-F) | Built-in rule defaults: preset `x.y.z`, **auto-approve off**, track `latest`, ignore `^sha-|^pr-`, keep newest 4, older-than off, EOL 30 days. |
| D7 (Q-G) | Rule defaults of config registries are UI-editable unless the file sets `rule_defaults` on that registry (then locked). |

## Questions for the human (answered, see Decisions)

- **Q-A Config-managed images** (recommend **a**): (a) the config file may carry `rules`; listed tags are pinned; discovered / rule-approved tags live in the DB and are visible but read-only in the UI; a config image without `rules` gets no discovery (v1 behaviour). (b) No discovery for config images. (c) Config `tags` are extra approved tags on top of rule results (UI actions allowed).
- **Q-B "Newest"** (recommend): config blob `created` when plausible (after 2000-01-01, not more than 1 day in the future), else the first time Airlock saw the digest. Same rule for moving tags (a moved tag gets the new image's time).
- **Q-C Discovery interval**: default **15 min** (`catalogue.discovery_interval`, `0` = off); registries on `docker.io` never more often than **1 h**, and at most 5 config fetches per image per run there.
- **Q-D EOL cleanup timing** (recommend): **immediately** once the EOL date has passed and no session uses the tag (next reconciler pass).
- **Q-E `airlock.tools` format** (recommend): comma-separated as today, **and** a JSON array when the value starts with `[`.
- **Q-F Built-in rule defaults** for registries without their own defaults (recommend): release preset `x.y.z`, **auto-approve off** (inbox only), track `latest`, ignore `^sha-|^pr-`, keep newest 4, older-than off, EOL 30 days. Auto-approve is opted in per registry (rule defaults) or per image.
- **Q-G Rule defaults for config registries** (recommend): UI-editable, unless the file sets `rule_defaults` on that registry (then locked).
