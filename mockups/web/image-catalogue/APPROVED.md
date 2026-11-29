# image-catalogue — APPROVED

**Approved:** [round 02](round-02/), [variant-a.html](round-02/variant-a.html) (*A · Console*, dense table first) · 2026-11-29 · approved by the human in chat ("approved") · commit `fd56793`
**Feedback:** [round-01/FEEDBACK.md](round-01/FEEDBACK.md) (A chosen, B dropped, 7 change requests) → applied in round 02 with no further feedback
**Lineage:** round 01 A (Console) vs B (Master-detail) → round 02 A only
**Roadmap:** [stage C](../../../docs/roadmap/C-image-catalogue.md), item C5 (catalogue UI)

Open it: `xdg-open mockups/web/image-catalogue/round-02/index.html` (offline, no build). Every state is reachable through the yellow **Mockup state** pill (bottom-left) or a URL hash, e.g. `variant-a.html#user-start`. Reference screenshots: [round-02/screenshots/](round-02/screenshots/) as `variant-a-<state>[-1024].png` (1440×900, plus 1024×768 for `user`, `user-hidden`, `user-start`, `user-start-all`, `add-detected`, `reg-edit`).

> The mockups are throwaway. Copy the behaviour and the layout, never the code. The yellow *Mockup state* pill is mockup-only.

The admin catalogue screens had no round-02 changes; their reference is the same in [round-01/variant-a.html](round-01/variant-a.html) and round 02. Use round 02.

## What was approved

### User catalogue (`user-*`)

| Area | Behaviour | States |
|------|-----------|--------|
| Layout | One full-width **table**, list only (**no cards view**). Sections: **★ Favourites** first (toggle *★ first*), then groups in the admin's order. *Group by*: group · registry · none. | `user`, `user-registry` |
| Toolbar | Search (`/`; matches name, description and tools), **tool filter** dropdown, *Group by*, *★ first*, **▥ Columns**. | `user-search`, `user-tools` |
| Sort | Clickable **Image** header, ▲ A–Z / ▼ Z–A. Sorts **inside each section**; the favourites section and the group order stay fixed. Default A–Z, saved per user. | `user`, `user-za` |
| Columns | **▥ Columns** checklist: Description, Tools, Default tag, Tags, Registry. **Image is always shown** (listed, locked). Button shows `n/5` when columns are hidden; *Reset to default*; saved per user. Default: all five shown. *Registry* auto-hides (greyed out in the chooser) while grouped by registry. With Description hidden, Tools shows up to 8 chips instead of 4. | `user-cols`, `user-hidden` |
| Start button | Every row ends with an **always-visible, icon-only ▶ button in the accent colour** (tooltip / aria-label *Start session*). `Enter` on a focused row does the same. | all list states |
| Start session modal | Title *Start session · &lt;image&gt;*. Lists the **3 newest approved tags** (by push time; a moving tag counts from when it last moved; `ansible` → `latest`, `production`, `2.18`), then **▾ Show all N tags (x deprecated, y end of life)**. Deprecated tags show `! deprecated · EOL <date>`; end-of-life tags are struck through and disabled. A moving tag newer than one of the user's running sessions shows *↑ newer than your session #1 (runs 2.17)*. Right side: About (tools, image ref, registry, source/docs links, your sessions on this image) and the optional session name. Footer: **Start** · Cancel · ☆ favourite. **Discovered (unapproved) tags never show to users.** | `user-start`, `user-start-all` |
| Empty | No match: *No images match "cobol".* · *Searched names, descriptions and tools in 49 images.* · **Clear search**. | `user-empty` |
| Role-restricted images | Not shown at all to users without the role (alice sees 49 of 51). | `user` |

### Admin catalogue (`admin-*`)

| Area | Behaviour | States |
|------|-----------|--------|
| Image table | All images (51): image, registry, path, tags, discovered count, rules (approve · deprecate), metadata source (`● labels` / `✎ overridden` / `manual`), access, sessions, last checked. Filter chips: *All · Discovered tags · Check problems · Manual metadata · 🔒 Config*. A banner lists registry problems (e.g. `jfrog-platform` 401). Config-managed images show 🔒 *Managed by config*. | `admin` |
| Image page | One scrollable page: **discovered tags** (Approve · Ignore · *Approve as tracked* for moving tags), **approved tags** (digest, version, published, state, audit hint such as *auto-approved by rule `x.y`* / *auto-deprecated: keep newest 4*), **rules** summary, **metadata** with *detected* vs *overridden* per field (an override sticks when a later tag brings different labels). | `admin-image` |
| Rule editor | Auto-approve and auto-deprecate per image with a **dry run** ("saving would approve …, deprecate …"). See *Proposals for Q40 / Q41* below. | `admin-rules` |
| Discovered-tags inbox | Cross-image list of discovered tags, bulk Approve / Ignore, plus a feed of recent automatic changes (all audited). | `admin-discovered` |

### Add image (`add-*`)

| Area | Behaviour | States |
|------|-----------|--------|
| Form | One page. **Registry dropdown** (named registries with status) + **path** field with suggestions from the registry's catalogue API (`_catalog`; Docker Hub has none, the field then says so and accepts free text). Image name (defaults to the last path segment), group, roles. | `add-suggest` |
| Detection | After path entry the Core reads manifest + config blob (no pull): *detecting…* → fields pre-filled from `airlock.description` / `org.opencontainers.image.description`, `airlock.tools`, `airlock.version` / `org.opencontainers.image.version`, `.source`, `.documentation`, each with a `● detected` marker and an **override** control. Nothing detected → fields empty, *Description is required*. | `add-detecting`, `add-detected`, `add-manual` |
| Tags + rules | Discovered tags listed with checkboxes (rule matches pre-ticked), rules section (pattern, tracked tags, ignore pattern, keep newest N, EOL days). | `add-detected` |
| Preview | **"How users will see it"** at the top, full width: **one real user-list row** (same columns, same ▶ button), **no footer line**. | `add-*` |
| Errors | Inline on the path field: *authentication failed (401) on `jfrog-platform`* with a link to the registry; *path not found*. | `add-err-auth`, `add-err-path` |
| Footer bar | Save summary (*Adds `ansible-ee` with 5 approved tags · audited as `image.created`*) and **Add image**. | `add-detected` |

### Admin registries (`reg-*`)

| Area | Behaviour | States |
|------|-----------|--------|
| List | One table **grouped by host** (two ProGet feeds on `proget.example.com` with different credentials): key (with 🔒 config / UI source), base URL + feed path, auth type, credentials (*● set* or `password_file` path), TLS, image count, connection status (OK / 401 / rate-limited / TLS error). Rows: **Edit** (UI-managed) or **View** (config). **Add registry** button only when `registry.ui_managed: true`. | `reg`, `reg-locked` |
| Registry modal | **One modal for Edit, Add and View.** Fields: key (editable on Add only), base URL (host + feed path), auth (Anonymous · Basic · Token flow), credentials (**write-only**: *● set · Replace…* or a password field; never returned), TLS (system CAs or custom CA), catalogue API support, last test + test log, **Test connection**. | `reg-edit`, `reg-edit~jfrog-platform`, `reg-new`, `reg-test-fail` |
| Config-file registry | Same modal **read-only**: 🔒 *Managed by config* tag, banner pointing to `airlock.jsonc`, disabled fields, credential shown as its `password_file` path. *Test connection* still works. | `reg-view` |
| UI flag off | `ui_managed: false`: no Add, every row is View. | `reg-locked` |

## Tweaks agreed but not mocked up

None from the human beyond round 02. Carried from the user-main approval: **icons are placeholders**; use the project's icon pack / SVG icons in the implementation, keeping meanings and tooltips.

## Proposals for open questions (shown in the approved variant, labelled *Proposal*)

Approving the variant does **not** close these questions. The implementation plan must confirm them with the human before coding (Implementer rule: plans that touch an open question need sign-off). The proposal is the recommended starting point.

| ID | Proposal in variant A |
|----|-----------------------|
| **Q40** auto-approve | **Per image, both:** a release-tag pattern (presets x.y · x.y.z · YYYY.MM · custom regex) **plus** a list of tracked moving tags (`latest`, `production`), **plus an ignore pattern** (e.g. `^sha-|^pr-`) so CI tags never reach the inbox. New images start from **per-registry rule defaults** (page not drawn). |
| **Q41** auto-deprecate | **Keep newest N** release tags (default 4), optional *older than X days*, **end of life 30 days** after deprecation. Tracked moving tags are never deprecated. Sessions on a deprecated tag keep running and show *! deprecated*; Restart offers the newest tag; after EOL the tag can't start new sessions and its local image is removed once unused. **Dry run** before saving. |
| **Q42** credential key | Not answered. Mockups only say *Credentials are encrypted with the Core's key file … never returned* with a *Q42 open* tag. |

## Notes for the Implementer

- **Logos are out** (decided before round 01). UX §5 no longer lists logos for admins.
- **Group** is a new admin-set field per image, used for grouping and ordering. Whether it can also come from a label (`airlock.group`) is not decided; implement the admin field, the label is optional.
- **Per-user preferences:** sort direction, hidden columns, *Group by*, *★ first* are saved per user (server side next to favourites, or `localStorage` if the plan prefers; settle in the plan).
- **Workspace New session modal** (approved in [user-main](../user-main/APPROVED.md)): it should reuse the catalogue's search, tool filter and the 3-newest-tags + *Show all* tag list so the two pickers behave the same with 50 images.
- **SSH TUI picker** with search: not mocked; C5 lists it as optional. Follow the approved [ssh-main-menu](../../cli/ssh-main-menu/APPROVED.md) split-pane style (type to filter), or run a small CLI round.
- **Security:** credentials are never returned by the API and never reach the gateways; the modal only shows *set* / *Replace…* or, for config entries, the `password_file` path.
- **Fake data** (seed for 50-image tests): registries `proget-ops` + `proget-dev` (same host `proget.example.com`, feeds `docker-ops/` and `docker-dev/`, token flow, different users, config), `jfrog-platform` (basic, UI, 401), `harbor-sec` (token flow, robot account, custom CA, UI), `dockerhub` (anonymous, no `_catalog`, rate-limited). 51 images in 7 groups; `pentest-lite`, `forensics` restricted to `security`; `ansible` showcase (`latest` = 2.18 moved 2 h ago, `production` = 2.17, 2.14 auto-deprecated EOL 28 Dec, 2.13 end of life, discovered `2.19-rc1`, `nightly`, 14 ignored `sha-…` tags, description overridden).
- **Sizes:** checked at 1440×900 and 1024×768. The user table uses a fixed layout with narrower columns below 1200 px so ▶ never leaves the screen; the admin table may scroll horizontally at 1024 px.
- **States not shown** (design in the same style during implementation): Access tab / role restriction editor, *Rule defaults* page per registry, Edit image (incl. moving to another registry = changing the key), Remove image / Remove registry confirmations, light theme, the SSH picker.

## Changes to the design docs

This approval changed the documented UX, so these were updated in the same commit:

- `docs/02-ux-flows.md` (+ summary) v0.10 → v0.11: §4 *Image catalogue (user view)* describes the approved list, sort, columns and Start session modal, and notes that the per-tag changelog is not in the approved design; §5 *Image catalogue* row drops logos and adds registries, detected metadata, discovered tags and rules; new *Registries* row.
- `docs/roadmap/C-image-catalogue.md` (+ summary) v0.1 → v0.2: C5 web mockups approved, logos decided out, Q40/Q41 proposals referenced.
- `docs/04-open-questions.md` (+ summary) v0.11 → v0.12: Q40 / Q41 note the mockup proposal; still open.
