# image-catalogue — round 01

**Surface:** web · **Designer:** Web Designer role · **Date:** 2026-11-29 · **Roadmap:** [stage C](../../../../docs/roadmap/C-image-catalogue.md), item **C5** (catalogue UI, formerly stage D)

## Brief

Design the catalogue UI for C1–C4: named registries (feeds) with their own credentials, image = registry key + path, metadata detected from image labels, tag discovery with auto-approve and auto-deprecation rules. It must stay usable with ~50 images. Four screens per variant:

1. **User catalogue** ([UX §4](../../../../docs/02-ux-flows.md#4-image-catalogue-user-view)): browse and pick images. Search, tool filter, grouping, favourites first, compact list vs cards, and a tag picker (default `latest`, approved / deprecated / end of life, "newer available" for moving tags).
2. **Admin catalogue** ([UX §5](../../../../docs/02-ux-flows.md#5-admin-interface-web-only)): images, their tags, **discovered (not approved) tags**, auto-approve and auto-deprecation rules per image, audit hints ("auto-approved by rule …"), and detected vs overridden metadata.
3. **Add image**: registry dropdown + path with suggestions from the registry's catalogue API (Docker Hub has none), detected description/tools/version/source/docs from `airlock.*` and `org.opencontainers.image.*` labels with per-field override, discovered tags to approve, and rules. States: detecting, detected, nothing detected (manual), and errors (auth failed, path not found).
4. **Admin registries**: key, base URL with feed path, auth type (anonymous, basic, token flow), credentials (never shown back: *set* / *replace*), TLS / custom CA, connection test, *Managed by config* (read-only) vs UI-managed (only with `registry.ui_managed: true`), two feeds on the same host with different credentials.

Decided before the round (not asked again): **2 variants**, **no image logos** (UX §5 mentions logos; they're left out of both variants, see *Left open*).

Style follows the approved [user-main](../../user-main/APPROVED.md) (header: logo · search bar · home meter · avatar; Nord colours) and [auth](../../auth/APPROVED.md) (admin layout with left nav; *Managed by config* lock tags; minimal text) mockups.

## Changes since previous round

First round.

## Variants

| Variant | Idea | Trade-off explored |
|---------|------|--------------------|
| [A · Console](variant-a.html) | **Dense table/list first.** Users get one full-width table grouped by group (or registry, or none) with a toolbar; the row expands inline to the tag picker and *Start*. Admins get a sortable table of all 51 images, a full-page image view (tags, discovered tags, rules, metadata stacked), a cross-image *Discovered tags* inbox, and a single-page *Add image* form with a live "how users will see it" preview. Registries are one table grouped by host. | Maximum density and keyboard flow (`/`, `↑↓`, `Enter`, `f`, `s`); everything on one scrollable page. Costs: wide tables need horizontal scroll at 1024 px; details are a click away (no permanent preview); long pages. |
| [B · Master-detail](variant-b.html) | **Facets + cards + detail pane.** Users filter with a left facet column (show, groups, tools with counts), browse cards (or a compact two-line list), and pick a tag in a permanent right-hand detail pane with *Start*. Admins get image list (grouped by registry, badges) → tabbed detail (*Tags · Metadata · Rules · Access · Activity*), an inbox entry at the top of the list, and a 4-step *Add image* modal. Registries are a list grouped by host → detail form. | Context always visible (no navigation to see tags); friendlier for browsing and for occasional admins. Costs: three panes leave less room per pane at 1024 px; cards show fewer images per screen than A's table; more clicks between tabs. |

### States in each variant

Hover the yellow **Mockup state** pill (bottom-left) or use the URL hash.

| Screen | Variant A (`variant-a.html#…`) | Variant B (`variant-b.html#…`) |
|---|---|---|
| User catalogue | `user` (list, grouped, ★ first) · `user-tags` (row expanded: tag picker, ↑ newer than your #1) · `user-search` ("dump" matches tools) · `user-tools` (tool dropdown, kubectl) · `user-registry` (grouped by registry) · `user-cards` · `user-empty` | `user` (cards + detail, ↑ newer) · `user-compact` (compact list, deprecated tag picked) · `user-filter` (tool facets psql + sqlplus) · `user-empty` |
| Admin catalogue | `admin` (51 images, problem banner) · `admin-image` (discovered + approved tags with audit hints, rules summary, metadata detected vs overridden) · `admin-rules` (rule editor + dry run) · `admin-discovered` (inbox, bulk approve, automatic changes) | `admin` (Tags tab) · `admin-meta` (detected vs override, side by side) · `admin-rules` (presets + timeline) · `admin-activity` · `admin-inbox` · `admin-locked` (config-managed image) |
| Add image | `add-suggest` · `add-detecting` · `add-detected` · `add-manual` (Docker Hub, no labels) · `add-err-auth` · `add-err-path` | `add-suggest` (step 1, repository browser) · `add-err-auth` · `add-err-path` · `add-detecting` · `add-detected` · `add-manual` · `add-tags` (step 3) · `add-rules` (step 4) |
| Registries | `reg` · `reg-edit` (harbor-sec, custom CA) · `reg-new` (test OK) · `reg-test-fail` (TLS: unknown authority) · `reg-locked` (`ui_managed: false`) | `reg` (proget-dev, config) · `reg-edit` (harbor-sec) · `reg-test-fail` (jfrog-platform: 401) · `reg-new` · `reg-locked` |

### Fake data (same in both variants)

- **Registries:** `proget-ops` (`proget.example.com/docker-ops/`, token flow, config) and `proget-dev` (`proget.example.com/docker-dev/`, token flow, **different user**, config) on the same host; `jfrog-platform` (Artifactory, basic, UI-managed, **401 since 09:12**); `harbor-sec` (Harbor, token flow with a robot account, **custom CA**, UI-managed); `dockerhub` (anonymous, **no `_catalog`**, rate-limited).
- **51 images** in 7 groups (Automation, Cloud & Kubernetes, Databases, Network, Security, Dev & scripting, Ops & storage). alice (roles `user`, `dba`) sees 49: `pentest-lite` and `forensics` are restricted to `security`. Favourites: ansible, k8s-tools, db-clients, net-tools. 3 Docker Hub images have manual metadata; `awx-cli`, `mail-tools`, `base` are config-managed.
- **ansible** is the showcase: `latest` = 2.18 (moved 2 h ago; alice's #1 runs 2.17 → *newer available*), tracked `production` = 2.17, 2.18 auto-approved by rule, 2.14 auto-deprecated (keep newest 4, EOL 28 Dec), 2.13 end of life, discovered `2.19-rc1` and `nightly`, 14 `sha-…` tags ignored, description overridden (the 2.18 label changed, override kept).

## Proposals for open questions (labelled in the mockups)

| Question | Variant A proposes | Variant B proposes |
|---|---|---|
| **Q40** auto-approve rule shape | **Both, per image:** a release-tag pattern (with presets x.y · x.y.z · YYYY.MM · custom) **plus** a list of tracked moving tags, plus an **ignore pattern** (e.g. `^sha-|^pr-`) so CI tags never reach the inbox. New images start from **per-registry rule defaults** (a *Rule defaults* tab). | **Named presets** (*Release x.y + latest*, *Semver x.y.z + latest*, *Monthly YYYY.MM*, *Track latest only*, *Manual*, *Custom…*) defined once and picked per image; a registry can name its default preset. Editing a preset changes every image that uses it; per-image extra tracked tags allowed (ansible adds `production`). |
| **Q41** auto-deprecation | **Keep newest N** release tags (default 4), optional *older than X days*, **end of life 30 days** after deprecation. Tracked moving tags never deprecated. Sessions on a deprecated tag keep running and see *! deprecated*; Restart offers the newest tag; after EOL the tag can't start new sessions and its local image is removed once unused. A **dry run** shows what saving would do. | **Keep newest N *or* older than X days, whichever first** (defaults 4 / 365), **end of life 14 days** after deprecation. Same session behaviour. A **timeline** ("what happens with these rules") instead of a dry-run list. |
| **Q42** credential key | Not answered; both show *Credentials are encrypted with the Core's key file … never returned* with a **Q42 open** tag. | same |

Other small proposals (both variants unless noted):

- **Group** is a new admin field per image (Automation, Databases, …) used for grouping. It could also come from a label such as `airlock.group`; not decided.
- Discovered tags have **Approve / Ignore** (and *Approve as tracked* for moving tags); ignoring can become an ignore pattern.
- Registries list shows **status per registry** (OK / 401 / rate-limited); problems also show as a banner on the catalogue (A) or a count badge on the nav entry (both).
- Config-file registries show the **secret file path**, never the secret (as in the approved Login & keys page). UI-managed ones show *● set · Replace…*.
- Variant B only: *What changed in 2.18*, a diff of the `airlock.tools` labels between tags, as a cheap changelog for UX §4 ("a changelog"). Labelled *Proposal*.
- Variant A only: per-image *How users will see it* preview while adding.

## Left open (deliberately)

- **Image logos:** left out, as decided. UX §5 still lists "set a description and logo" for admins; on approval, the doc should drop or defer logos.
- **SSH TUI picker with search** (C5 optional CLI round): not part of this round.
- **New session modal** in the workspace (approved in user-main) will need the same search and tool filter for 50 images; not re-mocked here. Expect it to reuse whichever user catalogue variant wins.
- **Access tab / role restriction** details, **Rule defaults** / **Rule presets** pages, **Edit image** (move to another registry = change the key), **Remove image** confirmation: not drawn.
- **Light theme:** dark (Nord) only, consistent with the approved rounds.
- At **1024 px** A's admin table scrolls horizontally and A's add-image preview column hides; B's three panes get narrower. Both are in the screenshots.

## How to view / run

```bash
xdg-open mockups/web/image-catalogue/round-01/index.html   # gallery, offline, no build
xdg-open mockups/web/image-catalogue/round-01/variant-a.html#admin-image
```

Screenshots from the self-check (1440×900, `-1024` = 1024×768): [screenshots/](screenshots/) as `variant-<a|b>-<state>[-1024].png`.

Feedback goes into [FEEDBACK.md](FEEDBACK.md), or just tell me in chat and I'll write it there.
