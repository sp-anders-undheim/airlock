# HANDOVER — 08-catalogue-ui

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Stage C item **C5** is built: the approved catalogue design (`mockups/web/image-catalogue/APPROVED.md`, round 02 A *Console*) for users (dense table, sort, column chooser, grouping, search, tool filter, Start session modal) and admins (image table with filter chips, image page, rules editor with a live dry run, discovered-tags inbox, activity, rule defaults per registry, add/edit image page, registries table + one modal for add/edit/view), the workspace *New session* modal reuses the catalogue helpers, the SSH image picker has type-to-filter search, and Restart/Recreate on a deprecated tag offers the newest tag (web + SSH). Human decisions E1–E5 in [PLAN.md](PLAN.md). With this, **stage C is done**. Unit tests green; E2E default 35/35, LDAP 48/48, OIDC 54/54.

## Current state

- All STATUS.md items done.
- Unit tests green (`make test`). E2E (run by the Implementer): default **35/35** (from `make reset`), LDAP **48/48**, OIDC **54/54**. The first default run failed the new SSH search check only (an ended-session notice covered the menu, and `sshdrive.expect` clears its buffer on a match); fixed in the test.
- Browser checks (VS Code browser tools, 1440 and 1024 wide, with `make seed-catalogue`): user table, column chooser (saved and restored after reload), search + empty state, Start session modal (3 newest, Show all, start → workspace), workspace New session modal (search by tool, tool filter, 3 newest + Show all), deprecated-tag restart dialog, admin image table, image page, rules editor + dry run, add image (suggestions, detection, tick list, rules pre-fill, preview row, save), edit image (override + group), inbox, rule defaults (edit), registries table, add registry with a wrong password → Test → 401 banner → Delete. No JS errors (`pageerror`) on any page.
- There is no JS test runner in the repo (vanilla JS, no build step); JS syntax was checked with `node --check` in a `node:22-alpine` container (not part of `make test`).
- The stack is left running in **default mode**.

## What was built

| Path | Purpose |
|------|---------|
| `internal/core/store/migrations/0007_catalogue_view.sql` | `prefs.catalogue_view JSONB NOT NULL DEFAULT '{}'` |
| `internal/api/api.go` | `Prefs.CatalogueView *CatalogueView` (`sort` asc\|desc, `group_by` group\|registry\|none, `fav_first`, `hidden` ⊆ `CatalogueColumns`), `DefaultCatalogueView()` |
| `internal/core/app/user.go` | `Prefs` reads the view (`storedCatalogueView`: empty/broken → default), `UpdatePrefs` validates (`validCatalogueView`, code `bad_catalogue_view`; hidden de-duplicated and sorted). nil in an update = unchanged; view changes are not audited (UI noise) |
| `internal/core/app/user_view_test.go` | Validation + stored-value tests |
| `internal/webgw/static/js/catalogue-ui.js` | **Shared** (`A.cat`): `matches(img, q, tool)` (name, description, tools), `allTools`, `toolName` ("ansible-core 2.18" → "ansible-core"), `defaultTag` (latest if usable, else newest usable), `counts`, `mySessions`, `newerThan` (a live session on that tag runs an older build: `newer_digest` or version differs), `visibleTags` (3 newest + the selected one, or all), `showAllLabel`, `tagInfo`, `chips`, `userRow` (one user-list row; also the admin preview), `colgroup`/`headCells` (fixed layout, CSS vars `--cw-*`), `toggleFavourite`, `startModal` |
| `internal/webgw/static/js/catalogue.js` + `catalogue.html` | User catalogue page (full width, no left nav). Sections: ★ Favourites (when *★ first*), then groups A–Z with *Other* last (E2) or registries A–Z or flat; sort inside sections; foldable sections; column chooser popover (`c`), Registry auto-hidden while grouped by registry, Tools shows 8 chips when Description is hidden; keys `/` `↑↓`/`j k` `Enter` `f` `c`; view saved with `PUT /api/prefs {catalogue_view}` (debounced 400 ms) |
| `internal/webgw/static/js/pages.js` | Help page only now (the old catalogue code was removed) |
| `internal/webgw/static/js/workspace.js` + `workspace.html` | New session modal: search matches tools, tool `<select>`, 3 newest + *Show all*, default badge, ↑ newer-than-your-session marker; sidebar badge and hovercard row *! deprecated · EOL*; restart goes through `A.relaunch` when the tag is deprecated |
| `internal/webgw/static/js/home.js` | *! deprecated* badge on session rows |
| `internal/webgw/static/js/common.js` | `A.relaunch(s, restart, useNewer, tag)`: when `tag_deprecated` and `newest_tag` differ from the tag, asks *Use &lt;newest&gt;* / *Keep &lt;tag&gt;* first and sends `{tag}`; the newer-available follow-up keeps the chosen tag. New icons `play`, `columns`, `db`, `robot` |
| `internal/webgw/static/js/admin.js` | Shell only for the catalogue: hash routing uses the first segment (`#images/...`), nav sub-item *Registries* under *Image catalogue*, badges (discovered tags; registries with problems), `A.adm = {settingRow, lock, managed, fail, render, rel, info, loadSettings}` for the new module. The old plain image forms were removed |
| `internal/webgw/static/js/admin-catalogue.js` | `A.admCat`: routes `#images` (table), `#images/discovered`, `#images/activity`, `#images/defaults`, `#images/add`, `#images/i/<name>`, `#images/i/<name>/rules` (inline rules editor), `#images/i/<name>/edit`, `#registries`. `counts()` (cached `M.discovered`, `M.regs`), `ruleShort`, `rulesText`, `rulesEditor(opts)` (shared by image rules, add-image (embedded, `onChange` re-runs detect with the rules) and rule defaults; live dry run debounced 350 ms), `planView`, `openRegistry(key, replace)` (one modal: add / edit / view), `regStatus` |
| `internal/webgw/static/css/airlock.css` | Two new sections at the end: *image catalogue* (user table, popover, Start modal) and *admin catalogue + registries* |
| `internal/webgw/static/admin.html` | Loads `catalogue-ui.js`, `admin-catalogue.js`, then `admin.js` |
| `internal/sshgw/views.go`, `ui.go` | Picker search: `catMatches` (pure), `pickRows` filters (favourites section kept; header *Matches* while searching), `firstMatch`, `isSearchStart` (letters/digits/`-` except the hotkeys `j k f F q`), `/` starts the search, `Esc` clears, `Enter`/`↓`/`↑`/`Tab` leave the field; box title *Images n/m*; list scrolls to keep the selection visible (`nScroll`). Relaunch: `offerNewestTag`, `relaunch` asks *[U] Use newest / [K] Keep*, `relaunchTag` sends `ActionRequest.Tag`; running restart skips the plain confirmation when the tag question is shown; session list shows *! deprecated* |
| `internal/sshgw/picker_test.go` | Search tests |
| `scripts/seed_catalogue.py`, `Makefile` | `make seed-catalogue` (48 images over the sample paths `base`/`net-tools`/`ansible`, 8 groups + ungrouped, two images restricted to role `security`, which it creates) and `make unseed-catalogue` (removes those names if UI-managed) |
| `scripts/e2e/catalogue_ui_checks.py`, `scripts/e2e/e2e.py` | 3 new E2E checks (pages load the scripts and the scripts are served; per-user view saved/validated/isolated; SSH picker search) |
| `scripts/e2e/catalogue_checks.py` | EOL check extended: restart with `{tag: newest_tag}` switches the session (E4) |

## How to run / test

```bash
make test
make reset && make up && make e2e      # default mode
make up-ldap && make e2e               # LDAP
make up-oidc && make e2e               # OIDC
make up                                # back to default mode
make seed-catalogue                    # ~50 images to look at; make unseed-catalogue removes them
```

Browser: http://localhost:8080/catalogue (user), http://localhost:8080/admin#images and `#registries` (admin). Credentials: `make creds`.

## Decisions made

Human decisions E1–E5: [PLAN.md](PLAN.md) "Decisions (human)". Implementation decisions:

| Decision | Alternatives | Reason |
|----------|--------------|--------|
| Shared `catalogue-ui.js` loaded by catalogue, workspace and admin pages | Copy code per page | The approval asks the two pickers to behave the same; the admin preview must be *the* user row |
| Admin catalogue in its own file (`admin-catalogue.js`) with a narrow `A.adm` interface | Grow `admin.js` | `admin.js` was ~700 lines already |
| Hash routes for admin sub-pages (`#images/i/<name>/rules` etc.) | In-memory state | Back button and reload work; links from the inbox/activity |
| Rules editor dry run runs live (debounced) instead of a *Dry run* button | Button | The mockup shows the dry run next to the form; the API is cheap (stored tags only) |
| Add image: detection runs 900 ms after typing stops, at once on Enter or a suggestion; the rules editor re-runs detection (700 ms) so the tick list follows the rules | Only a *Detect* button | Mockup flow (*detecting… → detected*) |
| Add image sends `overrides` = overridden fields + fields without a label that have a value; `group` counts as overridden when it differs from the detected group | Send all fields | Matches 07's server semantics (manual values are overrides) |
| Group field is a text input with a `<datalist>` of existing groups | Dropdown only | Admins must be able to create a group |
| *Approve as tracked* is the primary action for tags without digits (e.g. `nightly`), secondary (*as tracked*) for others | Always both equal | Mockup: moving tags get *Approve as tracked* |
| Registry modal *Test connection* tests the **saved** settings; on Add it appears after saving | Test unsaved input | The Core's test endpoint works on stored registries; stated in the modal hint |
| Registry URL input keeps the scheme (`http://registry:5000/airlock`) | Host + path only (mockup) | The config format and `ValidateRegistry` need the scheme for http registries |
| Catalogue view not audited | Audit `prefs.changed` | Clicking a sort header would flood the audit log |
| SSH: typing a letter starts the search (except hotkeys) | Only `/` | "Type to filter" (approved ssh-main-menu style); `/` works too |

## Design changes

- `docs/02-ux-flows.md` (+ summary) v0.13 → v0.14: §2.3 SSH picker search and the deprecated-tag restart question; §4 view saved per user on the server (E1), group order A–Z with *Other* last (E2), keys, restart asks *Use newest / Keep* on web and SSH (E4), the workspace New session modal reuse.
- `docs/roadmap/C-image-catalogue.md` (+ summary) v0.4 → v0.5: 08 done (E1–E5), CLI round skipped (E3), stage **done**.
- `docs/roadmap/README.md` (+ summary) v0.6 → v0.7: stage C done.
- `README.md`: admin checklist rows (image catalogue, registries), new section *Image catalogue UI*, `make seed-catalogue`, e2e description, migration 0007 note.
- `docs/03-architecture.md`, `docs/04-open-questions.md`: unchanged (E1–E5 are work-item decisions; no open question touched).

## Plan changes

- `scripts/go.sh fmt ./internal/...` also reformatted a few files from work item 07 (whitespace only: `admin_catalogue.go`, `admin_images.go`, `catalogue.go`, `configapply.go`, `discovery.go`, `reconcile.go`, `catalogue/*.go`, `registry/fake_test.go`, `runtime/kubernetes/kubernetes.go`); committed with the first UI commit.
- The SSH search E2E opens the picker from *Your sessions* › `i` (catalogue mode) so the session limit can't interfere.

## Feedback round 1 (human, 2026-11-29)

| Feedback | Change |
|----------|--------|
| Add image: long tag lists (`library/ubuntu`, 768 tags) | Tags card is a scroll box (sticky header) with a tag search and *Show 10/20/50/100 rows*; the controls are built once (focus kept) |
| Changing a rule reloaded the tag list and the Rules card showed *Pick a path first.* (bug: every rule change re-ran `/detect`, which set `detecting` and blanked both cards) | Rule results are evaluated in the browser (`classify`, mirrors `catalogue.Evaluate` for a new image: ignore (searched, never tracked) → tracked → release pattern (anchored) → keep newest N / older than X among tags with a push time). Ticks follow the rules unless the admin ticked/unticked a tag by hand (`st.manual`). Only a changed ignore pattern (or a pattern JS can't compile) triggers a quiet `/detect` with the rules in the background (*updating the tag list*), because tags hidden by the old pattern were never listed. The Rules editor is no longer re-inserted on redraws |
| Description should be optional | Core: the `description_required` check in `AdminSaveImage` is removed; UI: no `*`, no footer warning. Design change: Arch §6.2 v0.12 (the approved mockup's *Description is required* line is superseded) |
| *Nothing detected* message too long | Now *Nothing detected. image:tag has no labels. Fill in the fields by hand.* |
| Add registry should default to *Anonymous* | Done |
| 📌 for config-pinned tags | Lock-icon pill (`.cfg`), tooltip *Pinned in the config file* |
| User catalogue search lost focus on every key | `drawBar()` re-appended the search box; the toolbar is now built once (`buildBar`) and only updated. The workspace New session modal had the same pattern and is fixed too |
| `+n` tool chips: show all tools on hover | `title` with the full list on the chips and on `+n` |

E2E after the round: default **36/36** (new check: empty description accepted). LDAP/OIDC were not re-run (no auth-related change; last run 48/48 and 54/54).

## Known issues / gotchas

- No JS unit tests (no runner, no build step by design). Use `node --check` in a container for syntax and the browser tools for behaviour.
- The admin image table loads all images and the discovered list on every render (fine at 50; paginate if catalogues reach hundreds).
- The *Images (n)* count only shows on the Images tab (other tabs don't load the image list).
- The add-image page shows a detection error briefly while a partial path is typed (debounced 900 ms).
- Client-side rule evaluation uses JS regexes; Go-only syntax (e.g. inline flags `(?i)`) falls back to a server `/detect` and shows *pattern not valid here*. The server stays the authority on save.
- Docker Hub: only ≤ 5 tags get a push time at detection, so *keep newest N* marks nothing as *would be deprecated at once* there (same as the Core: unknown push time is never auto-deprecated).
- `make seed-catalogue` creates role `security` and 48 images; `make unseed-catalogue` removes the images, not the role.
- The registry modal can't test unsaved changes (saved settings only).
- From work item 07, still open: tags deleted from the registry stay in the DB; Kubernetes image cleanup (`RemoveImage`) is not implemented.

## Next steps

1. Stage C is done. Next stages per `docs/roadmap/README.md` (E Kubernetes, F users/roles UI, G admin operations, H SFTP).
2. Optional polish: per-tag changelog (not in the approved design), pagination for very large catalogues, testing unsaved registry settings.

## References

- Design: `docs/02-ux-flows.md` §2.3, §4, §5; `docs/03-architecture.md` §6.1, §6.2; `docs/roadmap/C-image-catalogue.md`
- Mockups: `mockups/web/image-catalogue/APPROVED.md` (round 02 A)
- Previous items: `work/06-registry-client`, `work/07-tag-discovery` (API shapes in its HANDOVER)
