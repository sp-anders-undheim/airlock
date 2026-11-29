# image-catalogue — round 02

**Surface:** web · **Designer:** Web Designer role · **Date:** 2026-11-29 · **Roadmap:** [stage C](../../../../docs/roadmap/C-image-catalogue.md), item **C5** (catalogue UI)

## Brief

Same four screens as [round 01](../round-01/README.md): **user catalogue** ([UX §4](../../../../docs/02-ux-flows.md#4-image-catalogue-user-view)), **admin catalogue** and **add image** ([UX §5](../../../../docs/02-ux-flows.md#5-admin-interface-web-only)), and **admin registries**. Same fake data (51 images, 5 registries / feeds), same Nord style, no image logos.

Round 01 picked **variant A · Console** (dense table first) and dropped B. This round applies the [round-01 feedback](../round-01/FEEDBACK.md) to A only. Admin catalogue had no feedback and is unchanged.

## Changes since previous round

| # | Feedback | What changed | States |
|---|----------|--------------|--------|
| 1 | Remove the cards view | The List / Cards toggle and the user cards are gone. The user catalogue is the list only. | all `user-*` |
| 2 | Sortable A–Z / Z–A on image name | The **Image** header is clickable, with an arrow (▲ A–Z, ▼ Z–A) and the direction in words next to it. See *Sort, grouping and favourites* below. | `user`, `user-za` |
| 3 | Column chooser | A **▥ Columns** button at the right of the toolbar opens a checklist: Description, Tools, Default tag, Tags, Registry. **Image** is listed but locked ("always shown"). When columns are hidden, the button shows a count (`2/5`). It has a *Reset to default* link, and the choice is saved per user. | `user-cols`, `user-hidden` |
| 4 | Always-visible, icon-only, highlighted Start button | Every row ends with a small **▶** button filled with the accent colour. It's always visible, with the tooltip and aria-label "Start session". The hover-only "Start ▸" is gone. | all list states |
| 5 | Start session in a modal, showing the 3 latest approved tags, expandable | Clicking ▶ (or <kbd>Enter</kbd> on a row) opens a **Start session · &lt;image&gt;** modal instead of expanding the row. The modal lists the **3 newest approved tags**, then **▾ Show all N tags (1 deprecated, 1 end of life)**. The expanded list shows deprecated tags with their EOL date. End-of-life tags are struck through and can't be picked. The moving `latest` tag shows "↑ newer than your session #1 (runs 2.17)". The right side of the modal has About (tools, image ref, registry, links, your sessions) and the session name. The footer has Start / Cancel / favourite. | `user-start`, `user-start-all`, and `#user-start~<image>` from any row |
| 6 | Card footers are noisy | The only remaining card, the add-image **"How users will see it"** preview, is now **one real user-list row**. It uses the same columns and the same ▶ button, with no footer. It moved to the top of the page, full width, so it's always in view. The registry summary stays in the right column. | `add-*` |
| 7 | Edit registry in a modal, same modal for Add, config entries read-only | The inline form under the table is replaced by one **registry modal** with key, base URL (host + feed path), auth (Anonymous / Basic / Token flow), write-only credentials (*● set · Replace…* or a password field), TLS (system or custom CA), catalogue API support, last test and a test log. **Edit** is used for UI-managed registries. **Add registry** uses the same modal with an editable key. **Config-file** rows now have a **View** button that opens the same modal read-only, with the 🔒 *Managed by config* tag, a banner pointing to `airlock.jsonc`, disabled fields, the credential shown as its `password_file` path, and a working *Test connection*. The banner's *Replace credentials…* now opens jfrog-platform's modal, with the rejected password replaced inline. | `reg-edit`, `reg-edit~jfrog-platform`, `reg-new`, `reg-test-fail`, `reg-view` |

Other fixes made during the self-check:

- At 1024 px, the add-image form went back to one column. A round-01 media query had been lost.
- The user table now uses a fixed layout with narrower columns below 1200 px, so the ▶ button never gets pushed off-screen.
- The config file is named `airlock.jsonc` with hot reload, to match [architecture §9](../../../../docs/03-architecture.md). It is no longer a made-up YAML path.

### Sort, grouping and favourites (decision to confirm)

- The sort orders images **inside each section**. The sections themselves stay in a fixed order:
  1. **★ Favourites** first, when "★ first" is ticked
  2. then the groups in the admin's order (or the registries in config order when grouped by registry)
- So Z–A reverses the images in every group, but **Favourites stays on top and the group order doesn't change**.
- For one flat A–Z / Z–A list, use *Group by: None* and untick *★ first*.
- The default is **A–Z**. The choice is saved per user, like the columns.

### Column defaults (decision to confirm)

- **All five columns are shown by default**, which is the round-01 layout.
- The *Registry* column is hidden automatically while the list is grouped by registry, because it would repeat the group header. The chooser shows it greyed out with a note.
- When *Description* is hidden, the first visible column takes the free width, and Tools shows up to 8 chips instead of 4.

### Interpretation of "3 latest approved images"

- The modal is for one image, so this was read as the **3 latest approved tags of that image**.
- "Latest" means newest by push time, with a moving tag counted by when it last moved. For `ansible` that gives `latest`, `production` and `2.18`.
- Discovered (unapproved) tags never show to users.

## Variants

| Variant | Idea | Trade-off explored |
|---------|------|--------------------|
| A · Console | Round-01 A refined: dense list only, name sort, column chooser, always-visible ▶ that opens a Start session modal, registries edited in a modal. | Modals for the two focused tasks (start, edit registry) instead of inline expansion. You get more focus and keep the list stable, but the tag list sits one click further away than in round 01's expanding row. |

## States

- **User catalogue:**
  - `user` (default list, grouped, ★ first, A–Z)
  - `user-za`
  - `user-cols`
  - `user-hidden` (description, tags and registry hidden)
  - `user-start`
  - `user-start-all`
  - `user-search`
  - `user-tools`
  - `user-registry`
  - `user-empty`
- **Admin catalogue:**
  - `admin`
  - `admin-image`
  - `admin-rules`
  - `admin-discovered`
- **Add image:**
  - `add-suggest`
  - `add-detecting`
  - `add-detected`
  - `add-manual`
  - `add-err-auth`
  - `add-err-path`
- **Registries:**
  - `reg`
  - `reg-edit`
  - `reg-edit~jfrog-platform`
  - `reg-new`
  - `reg-test-fail`
  - `reg-view`
  - `reg-locked`

Screenshots are at 1440×900 for every state. There are also 1024×768 shots for `user`, `user-hidden`, `user-start`, `user-start-all`, `add-detected` and `reg-edit`.

## Left open

These are carried over from round 01, with no feedback yet:

- Q40 / Q41 rule proposals
- the group field (set by the admin, or read from a label)
- the "What changed" diff
- image logos (still left out)

## How to view / run

Open `index.html` (the gallery) or `variant-a.html` directly. Both work offline. In the mockup, hover the yellow **Mockup state** pill (bottom-left) to switch states.

```bash
xdg-open mockups/web/image-catalogue/round-02/index.html
```
