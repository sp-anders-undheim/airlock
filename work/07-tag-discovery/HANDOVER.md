# HANDOVER — 07-tag-discovery

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Stage C items **C3 + C4** are built (backend + API + a minimal admin UI): label detection with sticky per-field overrides, scheduled tag discovery (`catalogue.discovery_interval`), per-image auto-approve / auto-deprecate rules (Q40/Q41) with a dry run and per-registry defaults, audit of every automatic change, and the EOL cleanup of local images. Human decisions D1–D7 are in [PLAN.md](PLAN.md). **Done**: unit tests green, E2E default 32/32 (from `make reset`), LDAP 45/45, OIDC 51/51 ([TEST-REPORT.md](TEST-REPORT.md)). Next: work item **08-catalogue-ui** builds the approved mockup on the API listed below.

## Current state

- All STATUS.md items done. No open failures.
- The approved catalogue UI is **not** built (08). `internal/webgw/static/js/admin.js` has plain forms: discovered tags with *Approve / Approve as tracked / Ignore*, approved tags with the audit hint, a rules modal with *Dry run* / *Save rules*, *Check now*, an add/edit form with *Detect labels and tags* and per-field *override* boxes, and the `catalogue.discovery_interval` setting row. Not exercised in a browser (no browser automation in this item).
- The stack is left running in **default mode**.

## What was built

| Path | Purpose |
|------|---------|
| `internal/core/catalogue/rules.go` | `Rules` (JSON shape, presets `x.y`/`x.y.z`/`YYYY.MM`/`custom`; release pattern anchored `^(?:…)$`, ignore pattern **searched** (not anchored); ≤ 200 chars; ≤ 20 tracked tags), `Normalize`, `ParseRules`, `BuiltinDefaults` (D6), `Summary`, `IsRelease/IsIgnored/IsTracked` (tracked tags are never ignored) |
| `internal/core/catalogue/evaluate.go` | `Tag` (stored state), `Evaluate(rules, tags, now) Plan` (ignore/unignore → approve (tracked / release) → keep newest N / older than X; never deprecates tracked, config-pinned, admin-decided or unknown-push-time tags; older-than never hits the newest), `WaitReason`, `SortNewest`; constants for states and sources |
| `internal/core/catalogue/labels.go` | `Detect` (C3 precedence, `Labels` = field → label used), `ParseTools` (CSV or JSON array, D5), `CleanURL` (http(s) only), `ContractLabels` (kept per tag), `Overrides` (pointer fields), `Effective`, `BuildOverrides` (manual entries count as overrides), `MetadataSource` |
| `internal/core/catalogue/order.go` | `PushTime` (D2: created when 2000-01-01 ≤ created ≤ now+1 day, else first seen), `NaturalLess` |
| `internal/core/catalogue/discover.go` | `Source` interface (= `*registry.Client`), `Discover` (tags/list; ignored without fetch; ≤ maxFetch config reads, tracked first then version-aware newest; stops at a 429 and returns the partial result + error), `PickDetectTag` |
| `internal/core/registry/registrytest/fake.go` | Shared fake Registry v2 + token server (moved from `registry/fake_test.go`, which is now a thin wrapper). Adds `Created`, `RateLimit(n, retryAfter)`, `Requests(kind)`, `TokenRequests()`, moving a tag with `AddImage` |
| `internal/core/store/migrations/0006_tag_discovery.sql` | Schema (see PLAN.md "State store"): `image_tags.state` replaces `approved`; source/reason/deprecation columns, `created_at`, `first_seen_at`, `moved_at`, `labels`, `eol_reached_at`, `local_removed_at`; `images.group_name`, `version`, `source_url`, `docs_url`, `detected`, `overrides`, `detected_from/at`, `rules`, `checked_at`, `check_error`, `registry_tags`, `created_by`; table `registry_rule_defaults` |
| `internal/core/app/catalogue.go` | Discovery state (run lock, registry back-off after 429), `imageInfo`, `applyEffective`, `ruleDefaults` + admin get/save (null = reset to built-in), `loadTagStates`, `applyPlan` (writes + audit events), `runRules` |
| `internal/core/app/discovery.go` | `discoverImage` (insert new tags, record check, audit, rules, metadata), `refreshMetadata` (newest approved tag with a digest), `maybeDiscover` (interval, Docker Hub ≥ 1 h), `CheckImagesNow`, `AdminCheckImage`, `selectEOLRemovals` (pure) + `processEOL` (`image.tag_eol` once, `RemoveImage`, `image.local_removed`) |
| `internal/core/app/admin_images.go` | `AdminImage` / `AdminTag` (shapes below), list/get, save (server-side detection, overrides, description required, initial discovery + approve tags), delete, tag save (admin decisions stick), tag delete, `tagHint` |
| `internal/core/app/admin_catalogue.go` | `AdminDetect`, rules view / dry run / save, `AdminTagAction` (approve, approve as tracked, ignore), bulk, inbox, activity |
| `internal/core/app/reconcile.go` | `checkImages`: version/labels/created from the config blob, `moved_at`, prefetch skipped for deprecated tags, `image.tag_moved`, back-off; loop runs `processEOL` every minute and `maybeDiscover` (goroutine, TryLock) every 30 s |
| `internal/core/app/configapply.go`, `registries.go` | Config images: `rules`, `group`, config `description/tools/group` → overrides; tags `source=config` (pinned), only config-sourced tags deleted on reload; `registry.registries[].rule_defaults` → `registry_rule_defaults` (`managed_by config`, released to `ui` when removed) |
| `internal/core/app/sessions.go`, `user.go`, `internal/api/api.go` | Session API: `tag_deprecated`, `tag_eol`, `newest_tag`; `ActionRequest.tag` switches a catalogue session to another approved tag on restart/recreate; catalogue: only `state='approved'`, newest first, `moving`, `group`, `version`, `source_url`, `docs_url` |
| `internal/core/runtime/*` | `Driver.RemoveImage(ctx, ref)`: Docker `DELETE /images/{ref}` (not forced, 404 = ok); Kubernetes stub `ErrNotImplemented` |
| `internal/core/config/config.go`, `settings/settings.go` | `images[].rules`, `images[].group`, `registry.registries[].rule_defaults` (validated with `catalogue.ParseRules`); setting `catalogue.discovery_interval` (duration, default 15m, group `catalogue`) |
| `internal/core/server/server.go` | Routes below (all `admin:images`) |
| `images/{base,net-tools,ansible}/Dockerfile` | OCI labels + `DESCRIPTION` build arg |
| `images/seed.sh`, `Makefile` | `publish-tag IMAGE PATH TAGS [VERSION [DESCRIPTION]]`; `make publish-tag IMAGE= DEST= TAGS= [VERSION=] [DESCRIPTION=]` |
| `config/*.jsonc` | `local` has `rule_defaults` (x.y, auto-approve, track latest, ignore `^sha-|^pr-`, keep 4, 30 d); `ansible` has the same `rules` |
| `scripts/e2e/catalogue_checks.py` | 11 E2E checks (all modes) |

## API for work item 08

All under the web gateway as `/api/admin/…` (Core: `/v1/admin/…`), permission `admin:images`, CSRF header as for other admin calls. Errors: `{"error": msg, "code": code, "details": {...}}`. `managed_by_config` (409) for any write to a config image or locked defaults.

### Images

`GET /admin/images` → `AdminImage[]`; `GET /admin/images/{name}` → `AdminImage`:

```jsonc
{ "name": "ansible", "registry": "local", "path": "ansible", "repository": "registry:5000/airlock/ansible",
  "description": "…", "tools": ["ansible-core"], "group": "", "version": "1.0", "source_url": "https://…", "docs_url": "https://…",  // effective values
  "roles": [], "approved": true, "managed_by": "config|ui",
  "overrides": ["description", "tools"],                       // overridden field names
  "rules": { /* Rules or null */ }, "rules_summary": "approve release tags matching ^\\d+\\.\\d+$ · track latest · …",
  "detected": { "description": "…", "tools": [], "version": "", "source_url": "", "docs_url": "", "group": "",
                "labels": { "description": "airlock.description", "version": "airlock.version" } },   // field -> label name used
  "detected_from": "latest", "detected_at": "…", "metadata_source": "labels|overridden|manual",
  "discovery": true,                                           // false: config image without rules (D1)
  "discovered": 2, "ignored": 14, "ignored_tags": ["sha-…"],  // ignored names capped at 200
  "registry_tags": 23, "checked_at": "…", "check_error": "",   // last discovery run; error = registry error kind
  "sessions": 3, "created_by": "admin", "created_at": "…",
  "tags": [ /* AdminTag, approved + discovered, newest first */ ] }
```

`AdminTag`:

```jsonc
{ "tag": "2.14", "state": "approved|discovered", "approved": true, "deprecated": true, "eol": "2026-12-28", "end_of_life": false,
  "digest": "sha256:…", "version": "2.14.12", "published_at": "…", "moved_at": "…", "checked_at": "…", "in_use": 1,
  "source": "config|admin|rule|tracked|discovery", "source_detail": "^\\d+\\.\\d+$ | admin username",
  "state_at": "…", "deprecated_source": "config|admin|rule", "deprecated_detail": "keep newest 4", "deprecated_at": "…",
  "moving": false, "pinned": false, "local_removed_at": "…",
  "hint": "auto-approved by rule ^\\d+\\.\\d+$ · auto-deprecated: keep newest 4",   // ready-made audit hint
  "wait_reason": "doesn't match ^\\d+\\.\\d+$" }                                  // discovered only
```

`POST /admin/images` (201) / `PUT /admin/images/{name}` (200) → `AdminImage`. Body: `name`, `registry`, `path`, `roles`, `approved`, the six metadata fields, `overrides` (field names; **send it** — omitted means the legacy form where only description/tools are compared with the detected values), on create optionally `rules` (default: registry defaults) and `approve_tags` (default: `latest` if the registry has it). Detection runs server-side; a field typed while nothing was detected becomes an override (*manual*). Errors: `bad_name`, `bad_path`, `unknown_registry`, `exists`, `bad_override`, `bad_metadata`, `bad_url`, `description_required`, `bad_rules`. Create also runs the first discovery (≤ 90 s) and the rules.

`DELETE /admin/images/{name}`; `PUT /admin/images/{name}/tags/{tag}` body `{approved, deprecated, eol}` (deprecate without `eol` = today + grace; `approved:false` on an approved tag = ignored; admin decisions stick against rules); `DELETE /admin/images/{name}/tags/{tag}`.

### Detection (add-image flow)

`POST /admin/images/detect` body `{registry, path, tag?, rules?}` → 

```jsonc
{ "registry": "local", "path": "demo", "reference": "registry:5000/airlock/demo", "tag": "latest", "platform": "linux/amd64",
  "digest": "sha256:…", "detected": { /* as above */ }, "fields_detected": 5,
  "tags": [ { "tag": "latest", "result": "approve", "reason": "tracked moving tag", "moving": true, "version": "1.0", "published_at": "…" },
            { "tag": "1.0", "result": "approve", "reason": "matches ^\\d+\\.\\d+$", "deprecate": false },
            { "tag": "1.3-rc1", "result": "discovered", "reason": "doesn't match ^\\d+\\.\\d+$" } ],   // ignored tags not listed
  "tags_total": 4, "ignored": 1, "rules": { /* used */ }, "rules_source": "request|registry|builtin", "existing": "" }
```

Versions/times only for the ≤ 10 configs read (≤ 5 on Docker Hub). Errors: `unknown_registry` (400), `bad_path`, `path_not_found` (404, `details.registry/path`), `tag_not_found`, `registry_auth_failed` / `registry_rate_limited` / `registry_unreachable` / … (502, `details.registry`, `details.kind`) → the mockup's inline *authentication failed (401) on `<key>`*.

### Rules

- `GET /admin/images/{name}/rules` → `{image, rules|null, summary, locked, defaults, defaults_source: registry|builtin, presets: {"x.y": "^\\d+\\.\\d+$", …}}`
- `POST /admin/images/{name}/rules/dry-run` body `{rules|null}` → `Plan`
- `PUT /admin/images/{name}/rules` body `{rules|null}` → `{rules, plan}` (applied plan; `null` = manual image)
- `Plan`: `{changes: [{tag, action: approve|ignore|unignore|deprecate, by: rule|tracked, reason, eol?}], stays_approved: [], already_deprecated: [], stays_discovered: [{tag, reason}], ignored: n, total: n}`
- `GET /admin/registries/{key}/rule-defaults` → `{registry, rules, source: registry|builtin, locked, summary, presets}`; `PUT` body `{rules}` (null = reset to built-in) → same.

### Discovered tags, checks, activity

- `POST /admin/images/{name}/tags/{tag}/approve` body `{tracked?: true}` (204; *Approve as tracked* also adds the tag to the rule's tracked list); `POST …/ignore` (204).
- `GET /admin/discovered[?registry=key]` → `[{image, registry, path, tag, version, published_at, reason, rules, managed_by}]` (newest first, ≤ 1000).
- `POST /admin/discovered/bulk` body `{action: approve|ignore, items: [{image, tag}]}` (≤ 500) → `{done, failed: [{image, tag, error}]}`.
- `GET /admin/catalogue/activity?days=7` → `[{ts, type, data}]` with types `image.tag_discovered|tag_auto_approved|tag_auto_ignored|tag_auto_unignored|tag_auto_deprecated|tag_moved|tag_eol|local_removed|metadata_detected|check_failed` (data: `image`, `tag`, `reason`, `by`, `eol`, `from_version`, `to_version`, `refs`, `trigger`, …).
- `POST /admin/images/{name}/check` → `{image, registry_tags, new: [], ignored, deferred, plan?, error?, skipped?}` (synchronous; also digest check + EOL cleanup). `POST /admin/images/check` (202, background) or `?wait=1` (200, array of the same).

### User side

`GET /api/catalogue` → images with `group`, `version`, `source_url`, `docs_url`; tags (approved only) **newest first**, each `{tag, version, deprecated, eol, end_of_life, published_at, moving}` → the Start session modal takes the first 3. Sessions carry `tag_deprecated`, `tag_eol`, `newest_tag`; `POST /api/sessions/{n}/restart|recreate` accepts `{"tag": "<newest>"}` to switch.

## How to run / test

```bash
make test
make reset && make up && make e2e      # 32 checks (11 catalogue); schema changed: reset after pulling
make up-ldap && make e2e               # 45
make up-oidc && make e2e               # 51
make up                                # back to default mode
make publish-tag IMAGE=base DEST=demo TAGS=1.0,latest DESCRIPTION="Demo"   # push extra tags (registry:5000/airlock/demo)
```

## Decisions made

Human decisions D1–D7: [PLAN.md](PLAN.md) "Decisions (human)". Implementation decisions:

| Decision | Alternatives | Reason |
|----------|--------------|--------|
| Pure `catalogue` package; dry run = save = reconciler (`Evaluate`) | Logic in SQL / app | Testable without PostgreSQL; "dry run equals real run" by construction |
| Dry run evaluates the **stored** tags; new registry tags arrive by discovery | List the registry in the dry run | Saving applies to stored tags, so this is exactly what saving does |
| Ignore pattern searched, release pattern anchored | Both anchored | `^sha-` is a prefix pattern; release patterns describe whole tags |
| `image_tags.state` replaces `approved` | Keep the bool + a state column | One source of truth; v1 data is reset anyway (H6) |
| Admin decisions stick (`deprecated_source=admin`, un-approve → `ignored` by admin) | Rule wins next run | Otherwise an admin's undeprecate/unapprove is silently reverted |
| Unknown push time → never auto-deprecated | Treat as oldest | A freshly added tag would be deprecated before its first check |
| Older-than never deprecates the newest release tag | Strict | An image that stopped releasing keeps one usable tag |
| Effective metadata stored in `images` columns; detected/overrides as JSONB | Compute on read | User catalogue queries stay simple; overrides stick by construction |
| Config `description`/`tools`/`group` = locked overrides; empty = detection | Config always wins with empty | Config images can rely on labels |
| Discovery in a goroutine with `TryLock`; one run at a time per Core | Inline in the loop | Registry round trips must not block idle/outage handling |
| Prefetch on digest change kept for all approved non-deprecated tags | Only moving tags | v1 behaviour; keep-newest bounds the set |
| `image.tag_moved` audit event | None | Feeds the mockup's *latest moved 2.17 → 2.18* activity row |
| Session `newest_tag` + `ActionRequest.tag` | UI-only | Q41 "Restart offers the newest tag" needs the Core to switch tags |
| `PUT rule-defaults` with `null` resets | Separate DELETE | Same endpoint; E2E cleanup |

## Design changes

- `docs/03-architecture.md` (+ summary) v0.10 → v0.11: C5 OCI labels and tools format; new §6.2 (detection, states, newest, rules JSON, defaults, dry run, discovery bounds and back-off, config images, digest checks, EOL cleanup); §4 `remove_image`; §8 catalogue audit events; §9 `catalogue.discovery_interval`, config `rules`/`group`/`rule_defaults`.
- `docs/02-ux-flows.md` (+ summary) v0.12 → v0.13: §4 "newest" definition, sessions on deprecated tags (`newest_tag`, restart switches tag); §5 tag states, *Unapprove* = ignored, admin undeprecate sticks, config images read-only.
- `docs/roadmap/C-image-catalogue.md` (+ summary) v0.3 → v0.4: 06 and 07 done.
- `docs/roadmap/README.md` (+ summary) v0.5 → v0.6.
- `README.md`: *Tag discovery and rules* section, admin checklist row, `make publish-tag`, e2e description.
- `docs/04-open-questions.md`: unchanged (Q40/Q41 were already decided; D1–D7 are work-item decisions, not catalogue questions). Q7a is still open.

## Plan changes

- Ignore pattern is searched (not anchored) — found when the unit tests failed; PLAN.md updated.
- Added beyond the plan: `image.tag_moved`, `image.tag_auto_unignored`, `admin.image.checked`; session `tag_deprecated`/`tag_eol`/`newest_tag` + restart tag switch; `PUT rule-defaults null` reset.
- `scripts/e2e/registry_checks.py`: one image creation now passes a description (required since C3).

## Known issues / gotchas

- **Schema change**: after pulling, `make reset && make up` (migration 0006 drops `image_tags.approved`).
- Tags deleted from the registry stay in the DB (approved tags would then fail to pull); `registry_tags` shows the count. Not handled yet.
- Discovery state (back-off, run lock) is per Core instance; several Core replicas would each discover (fine for now, single Core).
- Discovery of a brand-new image with hundreds of non-ignored tags fills in over several runs (≤ 20 config reads per run).
- BuildKit `created` = build time; reproducible builds (epoch 0) fall back to first-seen (D2).
- `processEOL` only removes images on the Docker driver; Kubernetes returns `ErrNotImplemented` and the cleanup stops silently.
- The minimal admin UI is functional, not pretty, and untested in a browser; 08 replaces it.
- `make publish IMAGE=ansible VERSION=…` in the E2E adds a new ansible tag on every run; keep-newest 4 deprecates old ones, so the dev registry slowly accumulates tags (harmless; `make reset` wipes it).

## Next steps

1. **08-catalogue-ui**: build the approved mockup (`mockups/web/image-catalogue/APPROVED.md`) on the API above: admin image table (filter chips from `discovered`, `check_error`, `metadata_source`, `managed_by`), image page (`tags[].hint`, rules editor with dry run, metadata detected vs overridden), discovered inbox + activity, add-image flow (`detect` → `POST /admin/images` with `overrides` and `approve_tags`), *Rule defaults* page per registry, registries modal; user catalogue + Start session modal (first 3 tags, `moving`, deprecated/EOL, `newest_tag` on restart); SSH picker search.
2. Later: handle tags removed from the registry; Kubernetes image cleanup (stage E).

## References

- Design: `docs/03-architecture.md` §6, §6.1, §6.2, §8, §9; `docs/02-ux-flows.md` §4, §5; `docs/roadmap/C-image-catalogue.md`; `docs/04-open-questions.md` Q40, Q41
- Mockups: `mockups/web/image-catalogue/APPROVED.md` (`admin-image`, `admin-rules`, `admin-discovered`, `add-detected`, `add-manual`, `add-err-*`)
- Previous item: `work/06-registry-client`
