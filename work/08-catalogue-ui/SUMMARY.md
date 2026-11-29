# SUMMARY — 08-catalogue-ui

> Human edition · Details for the next AI: [HANDOVER.md](HANDOVER.md)

## What happened
- **The approved catalogue design is real now (C5).** Users get one dense table: ★ favourites first, groups A–Z, search (`/`), tool filter, A–Z / Z–A, a column chooser, and a bright **▶** on every row that opens the *Start session* modal (3 newest tags, *Show all*, About, name).
- **Your view follows you.** Sort, columns, grouping and ★-first live on the server (E1), not in one browser's attic.
- **Admins got the whole console:** image table with filter chips and a registry-problem banner, an image page (discovered + approved tags with the *auto-approved by rule …* hints, Deprecate/EOL/Unapprove), a **rules editor whose dry run updates while you type**, a discovered-tags inbox with bulk actions, an activity feed, and rule defaults per registry.
- **Add image** = pick registry, type a path (suggestions from `_catalog`), watch labels fill in, tick tags, tweak rules, and see the exact user row on top before you click *Add image*.
- **Registries** have their table (grouped by host) and one modal for add / edit / view. Passwords go in, never come out.
- **Workspace *New session*** uses the same search, tool filter and 3-newest tag list. **SSH picker** filters as you type (E3). 50 images, no scrolling marathons.
- **Deprecated tag?** Restart now asks *Use 2.18* / *Keep 2.14*, on the web and over SSH (E4). The session lists say *! deprecated*.
- `make seed-catalogue` drops ~50 sample images in for the "is it still usable with 50?" test (E5). It is.
- No new dependencies. Still vanilla JS with no build step — your future self says thanks.

```mermaid
flowchart LR
  user[User table] -->|▶ / Enter| modal[Start session modal] --> ws[Workspace]
  admin[Admin table] --> page[Image page] --> rules[Rules + live dry run]
  admin --> add[Add image: registry + path] -->|labels, tags, rules| page
  admin --> inbox[Discovered inbox] -->|bulk approve| page
  regs[Registries modal] --> add
```

## Your decisions (all recommendations accepted)
| # | Decision |
|---|----------|
| E1 | Catalogue view saved per user on the server |
| E2 | Groups A–Z, ungrouped images last under *Other* |
| E3 | SSH search built directly, no CLI mockup round |
| E4 | Restart/Recreate on a deprecated tag offers the newest tag, web + SSH |
| E5 | `make seed-catalogue` for the 50-image check |

## Tests
- Unit tests green (view validation, SSH picker search).
- E2E: **default 35/35** (from `make reset`), **LDAP 48/48**, **OIDC 54/54**. 3 new UI checks (pages + scripts, saved view, SSH search) and the restart-on-newest-tag step. One test-side hiccup on the first run (a pop-up notice hid the SSH menu), fixed.
- Clicked through every approved state in a browser at 1440 and 1024 px. The robots pressed all the buttons so you don't have to (but you should).

## How to see it
- `make seed-catalogue`, log in as `alice`, avatar › *Image catalogue*.
- As `admin`: *Admin › Image catalogue* and *Registries*.

## Your feedback, round 1 ✅
- Ubuntu's 768 tags now live in a scroll box with a search and 10/20/50/100 rows.
- Changing a rule updates the *Rule result* column instantly — no reload, and the Rules card stays put (that was a real bug, well spotted).
- Description is optional; *Nothing detected* got shorter; new registries start as *Anonymous*; pinned tags get the lock pill instead of 📌.
- Searching the catalogue no longer kicks you out of the search box after every letter (the workspace picker had the same habit, also fixed). Hover the tool chips to see them all.
- Default E2E: 36/36.

## Things you need to decide / look at
- Nothing blocking. **Stage C is done.** Have a look, and say if anything in the UI feels off before we move on to the next stage.
