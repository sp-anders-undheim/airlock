You are the **Implementer** for Airlock ([.github/agents/implementer.agent.md](../../.github/agents/implementer.agent.md)). Follow [AGENTS.md](../../AGENTS.md), the `work-item` skill and the `dual-docs` skill.

> ## ⚠️ Do not use subagents in this work item
>
> **Do not start any subagent**: no Tester, explore, task or general-purpose agent. Subagents have recently kept getting stuck. This overrides AGENTS.md §7 and the implementer role's "delegate to the Tester" rule **for this work item only**.
>
> - Run everything yourself: `make test`, `make reset`/`make up`/`make up-ldap`/`make up-oidc` and `make e2e`.
> - Give every command a `timeout` and write noisy output to `work/07-tag-discovery/test-logs/<run>-<suite>.log` (git-ignored). Show only `tail`/`grep` of logs in your context.
> - Write the E2E checks and `TEST-REPORT.md` yourself, following the format and rules in [.github/agents/tester.agent.md](../../.github/agents/tester.agent.md).
> - Never start an interactive program without a timeout. No browser automation tools: they hang on approval prompts.

## Mission

Implement roadmap **stage C (v3), items C3 + C4**, as work item **`work/07-tag-discovery/`** (this directory):

- **Metadata auto-detection (C3):** read labels from the registry and pre-fill metadata. Per-field overrides stick.
- **Tag discovery (C4):** list each catalogue image's tags on a schedule. New tags become *discovered*.
- **Rules:** auto-approve and auto-deprecate rules (Q40/Q41, decided), with a dry run and per-registry defaults.
- **Audit:** every automatic change is audited.
- **EOL cleanup:** remove local images once their tags reach end of life.

This is the **backend + API** work item. The approved catalogue UI is **work item 08** (`08-catalogue-ui`), so don't build the mockup screens here. Keep the existing admin UI working, with at most small functional adaptations (see Scope).

Stage C split (decided, H1 in `work/06-registry-client/PLAN.md`):

| # | Work item | Status |
|---|-----------|--------|
| 06 | `06-registry-client`: named registries, own Registry v2 client, encrypted UI credentials, image = registry key + path | ✅ done |
| 07 | `07-tag-discovery` (this) | to do |
| 08 | `08-catalogue-ui`: approved web mockup, registries modal, SSH picker search | later |

## Read first (in this order)

1. [AGENTS.md](../../AGENTS.md), especially §6.1: bounded commands, no huge heredocs, small output.
2. The stage file: [docs/roadmap/C-image-catalogue.md](../../docs/roadmap/C-image-catalogue.md) (v0.3). Read C3, C4, *Out of scope* and the acceptance criteria.
3. [work/06-registry-client/HANDOVER.md](../06-registry-client/HANDOVER.md), then its `PLAN.md` (decisions H1–H7) and `TEST-REPORT.md`. This is the code you build on.
4. Design docs (the full versions are the source of truth):
   - [docs/03-architecture.md](../../docs/03-architecture.md) v0.10: §2 (the reconciler removes EOL images), §6 image contract (C5 labels, C7 pipeline), **§6.1 Registries**, §8 audit, §9 config precedence and Q7a, §10.2 dependency policy
   - [docs/02-ux-flows.md](../../docs/02-ux-flows.md) v0.12: §4 (users never see discovered tags; deprecated/EOL behaviour; *newest 3 tags* ordering by push time), §5 *Image catalogue* row
   - [docs/04-open-questions.md](../../docs/04-open-questions.md) v0.13: **Q40, Q41, Q42 decided**, Q7a (objects removed from config)
5. The approved web design (for behaviour and API shape, not UI work): [mockups/web/image-catalogue/APPROVED.md](../../mockups/web/image-catalogue/APPROVED.md). Read the *Admin catalogue* and *Add image* tables and *Proposals for open questions*. Open `round-02/variant-a.html#admin-image`, `#admin-rules`, `#admin-discovered`, `#add-detected` and `#add-manual`, or look at the screenshots in `round-02/screenshots/`. The API you build must be able to feed those screens in 08. Mockup code is never copied.

## Decisions you must follow

- **Q40, auto-approve (decided).** Rules are **per image**:
  - a **release-tag pattern**: presets `x.y`, `x.y.z`, `YYYY.MM`, or a custom regex (Go `regexp`, anchored, length-limited);
  - **plus** a list of **tracked moving tags** (`latest`, `production`);
  - **plus** an **ignore pattern** (e.g. `^sha-|^pr-`) so CI tags never reach the discovered inbox.
  
  New images start from **per-registry rule defaults**.
- **Q41, auto-deprecate (decided).**
  - Keep the **newest N** release tags (default **4**), with an optional *older than X days*.
  - A deprecated tag reaches **end of life 30 days** after deprecation (the grace period is configurable per rule, default 30).
  - **Tracked moving tags are never deprecated.**
  - Running sessions on a deprecated tag keep running and show *deprecated*. Restart offers the newest tag.
  - After EOL the tag can't start new sessions, and its **local image is removed once no session uses it**.
  - A **dry run** shows exactly what saving a rule would approve or deprecate before anything is saved.
- **C3 metadata.**
  - Description: `airlock.description`, else `org.opencontainers.image.description`.
  - Tools: `airlock.tools`, else empty.
  - Version: `airlock.version`, else `org.opencontainers.image.version`.
  - Links: `org.opencontainers.image.source` and `.documentation`.
  - Detected values are defaults. Each field can be **overridden**, and an override **sticks** when later tags bring different labels. Nothing detected means the admin fills it in, and the description is required.
  - Multi-arch images: pick `linux/amd64` (already in `registry.Client.ImageConfig`).
- **Group:** a new admin-set field per image, used for grouping and ordering in 08. The `airlock.group` label is optional; implement the field, the label is nice to have.
- **Every automatic change is audited** and must be visible later as an audit hint in the admin UI (*auto-approved by rule `x.y`*, *auto-deprecated: keep newest 4*). Store the reason on the tag row, not only in the audit log.
- **Credentials never leave the Core.** Not in API responses, not to the gateways, not in logs or audit data.
- **Airlock never builds images** (G9). `images/seed.sh publish` stands in for the external pipeline.
- **Standard library only.** No new dependencies are expected. Anything else needs the human's approval first (ask with the `ask_user` tool).
- v1 was never released (H6), so schema changes don't need data migrations. Tell the human to run `make reset` if the schema changes incompatibly.

## Where things are today (after 06)

- `internal/core/registry`:
  - `Client.Tags(path)` follows pagination.
  - `Client.ImageConfig(path, ref, platform)` returns labels, created time, the platform and the top-level digest, with no pull.
  - `Client.Digest`.
  - Errors are classified; `ErrorKind` returns the kind.
  - Test fake: `fake_test.go`. It lives in a `_test` file, so to reuse it from `internal/core/app` tests, move it into a small test-helper package (e.g. `internal/core/registry/registrytest`).
- `internal/core/app/registries.go`: client cache per registry key (`registryClient`, `pullAuth`, `imageRef`), `setRegistryStatus`, admin registry API.
- `internal/core/app/reconcile.go` `checkImages`: per approved tag it gets the digest through the client, pulls moved tags (prefetch) and writes `digest`, `version`, `published_at`. Version and published time still come **from the pull**; take them from the config blob instead. `RunReconciler` runs `checkImages` on a timer.
- `images` table: `name`, `registry`, `path`, `description`, `tools[]`, `roles[]`, `approved`, `managed_by`.
- `image_tags` table: `tag`, `position`, `approved`, `deprecated`, `eol`, `digest`, `version`, `published_at`, `checked_at`.
- Config images (`config/*.jsonc`, `images[]`) list their tags explicitly. `ApplyConfig` (`configapply.go`) syncs them and deletes tags that aren't in the file.
- Admin image API: `/v1/admin/images[...]` in `internal/core/server/server.go` and `internal/core/app/admin.go`. User catalogue: `app/user.go` `Catalogue`; it must never return discovered or ignored tags.
- Existing admin UI (`internal/webgw/static/js/admin.js`): one panel per image with a tag table and Approve/Deprecate/Save EOL buttons, plus a minimal add/edit form (registry dropdown + path).
- Dev stack ([compose.yaml](../../compose.yaml)):
  - `registry:5000` with feeds `airlock/` (key `local`) and `dev/` (key `local-dev`).
  - The Core reaches it over the internal `registries` network.
  - The `seed-images` service runs [images/seed.sh](../../images/seed.sh) (`seed`; `make publish IMAGE=… VERSION=…` builds, pushes the version and moves `latest`).
  - The sample `images/*/Dockerfile` have `airlock.*` labels only.

## Scope of 07

1. **Data model** (new migration `0006_…`):
   - Tag state: approved / discovered / ignored, plus deprecated and EOL as today.
   - Tag source and reason: `config` / `admin` / `rule` / `discovery` / `tracked`, with the rule text for audit hints.
   - Push or created time for "newest" ordering.
   - Image metadata: detected vs overridden per field (description, tools, version, source URL, docs URL), `group`, and the last detection time and error.
   - Rules per image, and rule defaults per registry.
   - Write the exact schema in `PLAN.md`.
2. **Detection:**
   - `POST /v1/admin/images/detect` (registry + path [+ tag]) returns the detected fields for the add-image flow, plus the discovered tags with the rule matches pre-ticked.
   - Errors map cleanly to the mockup's inline errors (`auth_failed` on a registry, *path not found*).
   - Saving an image stores detected and overridden values.
   - The reconciler refreshes detected values from the newest approved tag. Overrides stick.
3. **Discovery:**
   - On a schedule (a new setting, e.g. `catalogue.discovery_interval`, UI-editable and config-lockable like other settings; `0` = off), list tags per catalogue image.
   - Insert new ones as *discovered*, or *ignored* when they match the ignore pattern.
   - Apply the auto-approve rule, then the auto-deprecate rule.
   - Rate limits: respect `rate_limited` and `Retry-After`; never hammer Docker Hub.
   - Also offer a manual *check now*.
4. **Rules API:**
   - Get and save an image's rules.
   - **Dry run** (same evaluation code as the reconciler, nothing written).
   - Per-registry rule defaults (get/save).
   - Discovered-tags actions: Approve, Ignore, *Approve as tracked*, bulk approve/ignore.
   - A cross-image discovered-tags inbox endpoint plus a feed of recent automatic changes (from the audit log or the tag reason columns).
5. **Deprecation and EOL:**
   - Auto-deprecate sets `deprecated` and `eol = now + grace days`.
   - EOL cleanup: tags past EOL with no session using them get their local image removed. Add `RemoveImage` to the runtime driver interface: implement it in the Docker driver, stub it in the Kubernetes driver.
   - Audit every step.
   - Keep the v1 moving-tag behaviour (prefetch, "newer available").
6. **Config-managed images:** decide with the human (see Questions) how discovery and rules apply to images defined in the config file. Config tags are locked (Arch §9.1).
7. **User side:**
   - Discovered and ignored tags never reach users.
   - The catalogue API orders tags so 08 can show the "3 newest approved tags" (by push time; a moving tag counts from when it last moved).
   - Expose `group`, `version`, `source`/`docs` links and the per-tag `published_at`.
8. **Image contract:**
   - Update Arch §6 C5 to recommend the OCI labels (`org.opencontainers.image.description|version|source|documentation`) next to `airlock.*`.
   - Add those labels to `images/*/Dockerfile`.
   - Let `seed.sh` push extra tag shapes for the E2E rule tests (e.g. a CI tag `sha-…` and an `-rc` tag), or add a `publish-tag` command.
9. **Minimal admin UI adaptation only:**
   - The existing admin catalogue must keep working and show discovered tags with Approve / Ignore buttons and the reason text.
   - A plain rules form is OK.
   - No mockup-styled screens: that's 08.
10. **Audit events:** e.g. `image.tag_discovered` (one event per run per image, not per tag), `image.tag_auto_approved`, `image.tag_auto_deprecated`, `image.tag_eol`, `image.local_removed`, `admin.image.rules_saved`, `admin.image.tag_ignored`. List them in Arch §8.

## Questions to ask the human before coding (use the `ask_user` tool)

After `PLAN.md` is written and committed, **stop and ask** in one form. Include your recommendation as the default for each question:

- **Config-managed images:** run discovery and rules for them? Options:
  - (a) the config file may carry `rules` and only lists pinned tags; discovered/approved tags of config images live in the DB and are visible but read-only;
  - (b) no discovery for config images;
  - (c) config `tags` become "extra approved tags" on top of rule results.
- **Which time is "newest"?** The config blob's `created` (set by the builder; reproducible builds may zero it), or the first time Airlock saw the digest. Recommend: `created` when plausible, else first-seen.
- **Default discovery interval** (e.g. 15 min) and a per-registry minimum for anonymous Docker Hub.
- **EOL cleanup timing:** immediately once unused, or after a short grace period?
- **`airlock.tools` format:** comma-separated (as today), or also accept a JSON array?
- Anything else in your plan that touches an open question or deviates from the design docs.

Only after the answers: record them in `PLAN.md` as *Decisions (human)* and start coding.

## Testing (all by you, no subagents)

- **Unit tests** (fast, keep green before every commit):
  - rule evaluation: presets, custom regex, ignore pattern, tracked tags, keep newest N, older than X days, grace days; moving tags never deprecated; the dry run equals the real run;
  - label precedence and override stickiness;
  - newest-ordering;
  - discovery against the fake registry: pagination, rate limit, auth failure;
  - EOL cleanup selection (in use vs unused).
- **E2E** (`scripts/e2e/`, extend `registry_checks.py` or add `catalogue_checks.py`), run in **default mode**, plus at least a smoke pass in LDAP and OIDC modes:
  - `make publish` of a new release tag → discovered → auto-approved by the rule;
  - a CI tag `sha-…` → ignored;
  - an older release tag auto-deprecated with EOL +30 days;
  - all of it audited without secrets;
  - add-image detection pre-fills description and tools from labels; an override sticks after a new tag with different labels;
  - the dry run matches what saving does;
  - discovered tags are not visible in the user catalogue;
  - EOL cleanup removes the local image only when no session uses it.
- Run `make test`, `make reset && make up && make e2e` (default), `make up-ldap && make e2e`, `make up-oidc && make e2e`.
  - Every run gets a `timeout`.
  - Re-run each failure up to 3 times to separate flaky from real failures.
  - Leave the stack in default mode at the end.
- Write `work/07-tag-discovery/TEST-REPORT.md` yourself, in the tester format.

## Definition of Done

- The C3/C4 acceptance criteria in the stage file are met and covered by E2E checks: an admin adds an image by registry + path with pre-filled description and tools (API level here; UI in 08); new tags pushed with `make publish` appear as discovered; tags matching the rule are auto-approved; old tags are auto-deprecated; everything is audited.
- `make test` and `make e2e` pass in default, LDAP and OIDC modes.
- No secret in API responses, logs, audit data or the gateways. No new dependency without approval.
- Docs updated in both versions, with the `Status: Draft` lines bumped:
  - Arch §6 C5 (OCI labels), §6.1 if needed, §8 audit events, §9 the new setting;
  - UX §4/§5 if behaviour details changed;
  - the stage C file (07 status);
  - `docs/roadmap/README.md` work item list;
  - README (how to see discovery and rules in the dev stack).
- `STATUS.md` is `done`. `HANDOVER.md` lets an agent with no context continue with **08-catalogue-ui**: list the API endpoints 08 needs, with their response shapes. `SUMMARY.md` is written for the human (short, light-hearted, mermaid where useful, ends with *Things you need to decide / look at*). Everything is committed in small `[07-tag-discovery] …` commits with the `Co-authored-by: Copilot <223556219+Copilot@users.noreply.github.com>` trailer.
