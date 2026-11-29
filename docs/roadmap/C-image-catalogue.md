# Stage C — Image catalogue (backend and frontend)

> Status: **Draft v0.5** · Stage status: **done** (v3) · Index: [README.md](README.md) · Includes the scope of the former stage **D** (merged 2026-11-28). v0.2: C5 web mockups approved ([mockups/web/image-catalogue/APPROVED.md](../../mockups/web/image-catalogue/APPROVED.md)); image logos are out. v0.3: stage started as **v3**; split into work items 06–08; Q40–Q42 decided; C1/C2 built in work item 06. v0.4: C3/C4 built in work item 07 (backend + API; details in [Arch §6.2](../03-architecture.md#62-metadata-detection-tag-discovery-and-rules)). v0.5: C5 built in work item 08 (decisions E1–E5); stage **done**.

## Goal

Make the catalogue work with several real registries and many images, with less manual work for admins: **named registries** with their own credentials, adding an image by **registry + path** from a dropdown, **auto-detected** description and tools, **tag discovery** with auto-approve and auto-deprecation rules, and a catalogue UI (admin and user) that stays usable with many feeds and 10+ images.

## Why

- Registries in use: **ProGet, JFrog Artifactory, Harbor, Docker Hub**. ProGet and JFrog often have several feeds with different permissions and logins.
- v1 needs the full repository path per image and a hand-maintained tag list. That doesn't scale, and it's error-prone.
- The image pipeline (C7) already publishes tags; Airlock should pick them up under admin-defined rules instead of an admin typing each one.

## Current state (v1)

- Config: `registry.allow[]` (prefixes such as `registry:5000/`) and `registry.auth[]` (`server`, `username`, `password_file`). Credentials are matched by server only, so two feeds on the same host can't have different credentials.
- `images` table: `name`, `repository` (full path), `description`, `tools[]`, `roles[]`, `approved`, `managed_by`. `image_tags`: `tag`, `position`, `approved`, `deprecated`, `eol`, `digest`, `version`, `published_at`, `checked_at`.
- The Core only talks to registries **through the Docker daemon** (`/images/create`, `/distribution/{ref}/json`). It can't list tags.
- The contract labels `airlock.description` and `airlock.tools` (C5) exist but are not read; only `airlock.version` is.
- The user catalogue (`internal/webgw/static/catalogue.html`, `js/pages.js`) and the admin catalogue (`js/admin.js`) were built without a mockup; the admin side is "working over pretty".

## In scope

### C1 Named registries (feeds)

- A registry gets a **key** (e.g. `proget-ops`), a base URL including the feed path (e.g. `proget.example.com/docker-ops/`), an auth type, credentials and TLS options (custom CA).
- Auth types to support: anonymous, basic (username + password/token), and the Docker **token flow** (`WWW-Authenticate: Bearer realm=…`), which Docker Hub, Harbor, JFrog and ProGet use. Credentials are picked **by registry key**, not by host, so feeds on one host can differ.
- Registries come from the config file (hot reload). With `registry.ui_managed: true`, admins can also **add registries in the UI**. UI-entered credentials are stored **encrypted in PostgreSQL** with a key read from a file (Core only; Q42 decided, Arch §6.1).
- `registry.allow[]` is replaced by the registry list: custom image paths (C6) must lie under a registry with `allow_custom` (default on). v1 was never released, so the old keys are simply gone (decided 2026-11-29).

### C2 Image = registry key + path

- An image record stores `registry` (key) + `path` (e.g. `airlock/ansible`) instead of the full `repository`. The admin form offers a **registry dropdown** and a path field (with suggestions from the registry's catalogue API where it is available).
- Moving an image to another registry (a mirror) changes the key, not every tag.
- No v1 data migration (never released): old local data is wiped with `make reset`.

### C3 Auto-detect metadata

- When an image or tag is added, the Core reads the image config **from the registry** (manifest + config blob through the Registry v2 API, no pull needed) and pre-fills:
  - description: `airlock.description`, else `org.opencontainers.image.description`
  - tools: `airlock.tools`, else empty
  - version, source and docs links: `airlock.version`, `org.opencontainers.image.version`, `.source`, `.documentation`
- Detected values are defaults. The admin can override each field, and an override sticks when later tags bring different labels. When nothing is detected, the admin fills in the fields by hand.
- Multi-arch images (OCI index): pick the platform the runtime uses (`linux/amd64` by default).
- The image contract (Arch §6, C5) is updated to recommend the OCI labels too.

### C4 Tag discovery and rules

- The reconciler lists tags through the Registry v2 API (`/v2/<path>/tags/list`, with pagination) for each catalogue image on a schedule. New tags show up as **discovered, not approved** for the admin.
- **Auto-approve rule** per image (shape is Q40): e.g. a pattern for new tags and/or a list of tracked moving tags (`latest`, `production`).
- **Auto-deprecation rule** per image (shape is Q41): e.g. keep the newest N approved tags, deprecate older ones with an end of life a number of days ahead.
- Every automatic change is audited and shown in the admin UI ("auto-approved by rule …").
- The v1 behaviour for moving tags (prefetch, "newer available") stays.
- Removing local images whose tags reached end of life (an Arch §2 duty not done in v1) is done here.

### C5 Catalogue UI (former stage D)

- **Web design approved** (2026-11-29): [mockups/web/image-catalogue/APPROVED.md](../../mockups/web/image-catalogue/APPROVED.md), round 02 variant A *Console*. It covers the user catalogue (dense table, sort, column chooser, ▶ Start session modal with the 3 newest tags), the admin catalogue (image table, image page, rules with dry run, discovered-tags inbox), the add-image flow and admin registries (one modal for add/edit/view). It answered the questions below as follows:
  - several registries and feeds: *Group by registry* for users, registries grouped by host for admins, registry key + path everywhere;
  - 10+ / 50 images: list only (no cards), search, tool filter, grouping, favourites first, sort, column chooser;
  - add image: registry dropdown, path with catalogue suggestions, detected metadata with per-field overrides, discovered tags, rules, a user-row preview;
  - **image logos: out** (UX §5 updated).
- Original brief (kept for history): mockup rounds first (Web Designer role) for the user catalogue, the admin catalogue and the add-image flow, answering:
  - What does the catalogue look like with several registries and feeds?
  - With 10+ (and 50) images: search, filter by tool, grouping, favourites first, compact list vs cards?
  - How does adding an image change with C1–C4: registry dropdown, path, detected metadata with overrides, discovered tags, rules?
- The SSH TUI image picker gets search for long catalogues (a v1 *not-mocked* gap), with a small CLI Designer round if needed. Built in work item 08 without a CLI round (E3): type to filter.
- Image logos (UX §5, a v1 gap): decided **out** in the mockup round.

## Out of scope

- Building or scanning images (G9: Airlock never builds). Vulnerability scan results from the registry may be shown later, but not in C.
- Signature verification (cosign) — separate work, not planned as a stage yet.
- Per-role network or capability differences between images (Q4, Q10, Q21).

## Dependencies

- None hard. Kubernetes (E) pulls through the kubelet, not the Docker daemon, so C's own registry client (C3, C4) also covers digest lookups that v1 does through Docker's `/distribution`. Pull credentials for Kubernetes (`imagePullSecrets`) are handled in E using C's registry records.

## Mockups / research needed

- ~~Web mockup rounds for C5 (user catalogue, admin catalogue, add-image flow).~~ Done: [image-catalogue APPROVED.md](../../mockups/web/image-catalogue/APPROVED.md) (also covers admin registries).
- ~~Optional CLI round for the SSH image picker with search.~~ Skipped (E3): the search was built in the existing picker style.
- Research: token-flow and catalogue-API quirks of ProGet, JFrog, Harbor and Docker Hub (Docker Hub has no `_catalog`; rate limits for anonymous pulls).

## Open questions

| # | Question |
|---|----------|
| Q40 | **Decided** (2026-11-29): per image, a release-tag pattern + tracked moving tags + an ignore pattern, starting from per-registry defaults (the mockup proposal). |
| Q41 | **Decided** (2026-11-29): keep newest N (default 4), optional *older than X days*, EOL 30 days after deprecation, moving tags never deprecated, running sessions continue, dry run before saving (the mockup proposal). |
| Q42 | **Decided** (2026-11-29): AES-256-GCM with a Core-only key file; rotation through a list of key files (first encrypts, all decrypt, re-encrypt at start-up); a lost key means *credentials unreadable, re-enter*, the Core still starts. See [Arch §6.1](../03-architecture.md#61-registries). |

## Acceptance criteria

- Two registries on the same host with different credentials work side by side (simulated with two local registries or two auth realms).
- An admin adds an image by picking a registry and typing a path; description and tools are pre-filled from labels and can be overridden.
- New tags pushed with `make publish` appear as discovered; tags matching the rule are auto-approved; old tags are auto-deprecated by the rule; all of it is audited.
- With the UI flag on, an admin adds a registry with credentials in the UI; the credentials are stored encrypted, never returned by the API, and never reach the gateways.
- The approved mockups are implemented; the catalogue stays usable with 50 seeded images.
- `make test` and `make e2e` pass.

## Work items

| Work item | Scope | Status |
|-----------|-------|--------|
| (mockups) | Web mockup rounds: user catalogue, admin catalogue, add-image flow, registries | done (approved 2026-11-29); the optional CLI picker round was skipped (E3) |
| [`work/06-registry-client`](../../work/06-registry-client/) | C1 + C2: named registries (config, UI-managed with encrypted credentials), own Registry v2 client, credentials by key, image = key + path, registry admin API, dev stack with two feeds on one host. v1 was never released, so no data migration (old local data is wiped) | done |
| [`work/07-tag-discovery`](../../work/07-tag-discovery/) | C3 + C4: label detection with overrides, tag discovery, auto-approve / auto-deprecate rules (Q40/Q41) with dry run and per-registry defaults, audit, EOL image cleanup. Backend + API + a minimal admin UI; human decisions D1–D7 (config images need `rules`, newest = created else first seen, 15 min / Docker Hub hourly, immediate EOL cleanup, tools as CSV or JSON, built-in defaults with auto-approve off, config `rule_defaults` locked) | done |
| [`work/08-catalogue-ui`](../../work/08-catalogue-ui/) | C5: the approved mockup (user catalogue, Start session modal, admin catalogue, add-image flow, registries modal), SSH picker search, reuse in the workspace New session modal; decisions E1–E5 (catalogue view saved per user on the server, groups A–Z with *Other* last, SSH search without a CLI round, Restart offers the newest tag on web and SSH, `make seed-catalogue` for the 50-image check) | done |
