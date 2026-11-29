# PLAN — 08-catalogue-ui

> Written before coding. Author: Implementer · Date: 2026-11-29 · No subagents in this item (human request: implementation and E2E by the Implementer).

## Goal

Stage C item **C5**: build the approved catalogue design ([mockups/web/image-catalogue/APPROVED.md](../../mockups/web/image-catalogue/APPROVED.md), round 02 variant A *Console*) on the API from work items 06 and 07: the user catalogue with the Start session modal, the admin catalogue (image table, image page, rules editor with dry run, discovered-tags inbox, activity, rule defaults), the add/edit-image page, the registries table + modal; reuse in the workspace *New session* modal; search in the SSH picker; the *Restart offers the newest tag* flow (Q41). After this, stage C is done.

## Context read

- `AGENTS.md`, `.github/agents/implementer.agent.md`, `work-item` + `dual-docs` skills
- `docs/roadmap/C-image-catalogue.md` v0.4 (C5, acceptance criteria)
- `docs/02-ux-flows.md` v0.13 §2.3, §4, §5 (*Image catalogue*, *Registries*)
- `docs/03-architecture.md` v0.11 §6.1, §6.2 (states, rules, newest)
- `mockups/web/image-catalogue/APPROVED.md`, round-02 `README.md`, screenshots (`user*`, `admin*`, `add-*`, `reg*`)
- `work/06-registry-client/HANDOVER.md` (registry admin API), `work/07-tag-discovery/HANDOVER.md` (catalogue admin API, user API)
- Code: `internal/webgw/static/{js/common.js,js/admin.js,js/pages.js,js/workspace.js,css/airlock.css,*.html}`, `internal/webgw/server.go`, `internal/core/app/{user.go,registries.go,admin_images.go,admin_catalogue.go}`, `internal/api/api.go`, `internal/sshgw/views.go`

## Decisions (human, 2026-11-29)

| # | Question | Decision |
|---|----------|----------|
| E1 | Where are the per-user catalogue view settings (sort, hidden columns, group by, ★ first) saved? | **Server side**, a JSONB column `prefs.catalogue_view` (follows the user across browsers) |
| E2 | Group order ("the admin's order"; no order field exists) | **Alphabetical**, images without a group last under *Other* |
| E3 | SSH picker search | **Build it directly** in the existing picker style (type to filter), no CLI round |
| E4 | Restart/Recreate on a deprecated tag | **Offer the newest tag** in web and SSH (uses `newest_tag` + `ActionRequest.tag` from 07) |
| E5 | 50-image check | Add a dev helper **`make seed-catalogue`** that creates ~50 UI images |

## Scope

### Backend (small)
- [ ] Migration `0007_catalogue_view.sql`: `prefs.catalogue_view JSONB NOT NULL DEFAULT '{}'`.
- [ ] `api.Prefs.CatalogueView *CatalogueView` (`sort` asc|desc, `group_by` group|registry|none, `fav_first` bool, `hidden` ⊆ {description, tools, default_tag, tags, registry}); validated in `UpdatePrefs`; unit test of the validation.

### Shared web module `static/js/catalogue-ui.js` (new)
- `A.cat.matches(img, q)` (name, description, tools), tool list, `A.cat.defaultTag(img)`, tag rows (3 newest + *Show all N tags (x deprecated, y end of life)*, deprecated/EOL markers, *↑ newer than your session #n*), `A.cat.userRow(img, cols, opts)` (one user-list row; used by the user table and the add-image preview), `A.cat.startModal(img, opts)`.

### User catalogue (`/catalogue`, new `static/js/catalogue.js`; `pages.js` keeps Help)
- [ ] Full-width dense table: toolbar (search `/`, tool filter, *Group by* group·registry·none, *★ first*, count, **▥ Columns** with `n/5`, *Reset to default*; Registry greyed while grouped by registry; Tools 8 chips when Description is hidden), sections (★ Favourites, groups A–Z, *Other*), sortable Image header (▲ A–Z / ▼ Z–A inside sections), ☆/★ per row, default tag `latest = 2.18 ↑`, tags `n tags · x dep.`, registry, accent ▶ button.
- [ ] Keys: `/` search, ↑↓ move, `Enter` start, `f` favourite, `c` columns; empty state *No images match "x"* + *Clear search*.
- [ ] Start session modal per APPROVED (tags left, About + Session right, footer Start · Cancel · ☆ favourite, *Starts image:tag = version*).
- [ ] Fixed table layout with narrower columns below 1200 px.

### Workspace New session modal
- [ ] Reuse: search matches tools, tool filter, 3 newest tags + *Show all*, newer-than-your-session hint. Keeps the 3-column picker and keys.

### Session restart on deprecated tag (E4)
- [ ] Web `A.relaunch`: when `tag_deprecated` and `newest_tag`, ask *Use `newest`* / *Keep `tag`*; send `{tag}`.
- [ ] SSH: the same question before restart/recreate.

### Admin (split: `admin.js` keeps the shell; new `static/js/admin-catalogue.js`)
- [ ] Nav: *Image catalogue* (badge = discovered tags) with the sub-item *Registries* (badge = registries with problems).
- [ ] Image catalogue page: header *Check all now* · *+ Add image*; tabs *Images (n)* · *Discovered tags (n)* · *Activity* · *Rule defaults*; registry problem banner; filter input, Registry / Group dropdowns, chips *All · Discovered tags · Check problems · Manual metadata · 🔒 Config*; table image, registry, path, tags (`n · x dep.`), discovered (`n new`), rules summary, metadata (`● labels` / `✎ n overridden` / `manual`), access, sessions, checked (`✗ 401` etc.). Discovery-interval setting row at the bottom.
- [ ] Image page `#images/i/<name>`: header (registry / path · group · access · sessions; Check now, Edit…, 🗑), info box (pulls from, last check, ignored count with names on demand), Discovered (Approve · Ignore · Approve as tracked), Approved tags (version, digest, published, status, how = hint, sessions, Deprecate… / Undeprecate / EOL… / Unapprove / ✕), add tag (manual), Rules summary + *Edit rules* inline editor (preset select, pattern, tracked chips, ignore, keep newest, older than, EOL days, dry run panel, Cancel / Save rules), Metadata table (shown to users / detected / label / state), config images read-only.
- [ ] Discovered inbox `#images/discovered`: select all, bulk Approve n / Ignore n, registry filter, per-row Approve / Ignore / Rules…; *Automatic changes · last 7 days* feed. Activity tab `#images/activity` (30 days).
- [ ] Rule defaults `#images/defaults`: one card per registry (summary, locked/config, edit with the same rules form, Reset to built-in).
- [ ] Add image `#images/add` / edit `#images/i/<name>/edit`: preview row on top, Source (registry dropdown with status, path with catalogue suggestions + inline errors with a registry link, name defaulting to the last path segment, group with existing groups, pulls-from), Metadata (value used, detected/overridden/no label, *Override* / *Use detected*), Tags (tick list from detect; create only), Rules (create only, defaults pre-filled), Access (roles, approved), right column registry card, footer bar *Adds `x` with n approved tags · audited as `image.created`* + **Add image** / **Save**.
- [ ] Registries `#registries`: table grouped by host (key + source, base URL + catalogue, auth, credentials, TLS, images, connection, Test / Edit|View), problem banner with *Replace credentials…*, *Add registry* only with `ui_managed`; one modal for Add / Edit / View (key, base URL, auth segmented, username, write-only password with *● set · Replace…*, TLS system/custom CA (PEM textarea), catalogue API, allow custom, last test + log, Delete… / Cancel / Test connection / Save).

### SSH picker (E3)
- [ ] Type to filter in the image list (name, description, tools), shows `n of m`.

### Dev / tests / docs
- [ ] `scripts/seed_catalogue.py` + `make seed-catalogue` (~50 UI images over the local registry paths, 7 groups, two role-restricted) and `make unseed-catalogue`.
- [ ] Unit tests: prefs validation (Go), SSH picker filter (Go). The repo has no JS test runner: JS is covered by E2E (API) and browser checks.
- [ ] E2E: prefs `catalogue_view` round trip and validation, static pages and scripts served, restart with a `tag` switch.
- [ ] Docs: UX §4/§5 (+ summaries) for E1/E2/E4, stage C → done, roadmap README, README.

## Out of scope

- Per-tag changelog, image logos (decided out), signature verification, a separate group order setting (E2), light theme work.
- Tags deleted from the registry, Kubernetes image cleanup (later, see 07 handover).

## Approach / steps

1. Backend: migration, prefs type + validation + tests; commit.
2. `catalogue-ui.js` + user catalogue page + CSS; browser check; commit.
3. Workspace modal reuse + restart-newest (web); commit.
4. Admin split: nav, image table, tabs, image page, rules editor, inbox, activity, rule defaults; commit.
5. Add/edit image page; registries page + modal; commit.
6. SSH picker search + restart newest; Go tests; commit.
7. Seed script; browser checks at 1440 and 1024 with 50 images; E2E checks; `make test`, `make e2e` (default, LDAP, OIDC); docs; handover.

## Test strategy

- Unit (Go): prefs validation; SSH picker filter.
- Browser (VS Code browser tools): the approved states compared with the screenshots at 1440×900 and 1024×768 with the seeded catalogue.
- E2E (by the Implementer, no Tester subagent): `make reset && make up && make e2e`, LDAP, OIDC. New checks in `scripts/e2e/catalogue_checks.py`.

## Risks

- A lot of vanilla JS without a test runner: keep helpers small, verify in a browser.
- `admin.js` is already large: the catalogue moves to its own file with a narrow interface (`A.adm`).
- Seeding 50 images runs detection + first discovery per image (local registry, fast); bounded by timeouts.

## Open questions / decisions needed

- None blocking (E1–E5 decided). Q40/Q41/Q42 were decided earlier.
