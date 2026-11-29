# SUMMARY — 07-tag-discovery

> Human edition · Details for the next AI: [HANDOVER.md](HANDOVER.md) · Tests: [TEST-REPORT.md](TEST-REPORT.md)

## What happened
- **Labels fill in the catalogue (C3).** Add an image by registry + path and the Core reads description, tools, version, source and docs links straight from the registry (no pull). Override any field; the override **sticks** when the next tag says something else.
- **Tags find themselves (C4).** Every 15 min (or *Check now*) the Core lists each image's tags. New ones are *discovered*; CI junk (`sha-…`, `pr-…`) is *ignored* and never clutters the inbox.
- **Rules do the boring part (Q40/Q41).** Release pattern + tracked moving tags + ignore pattern; keep the newest N, end of life 30 days later. The **dry run** is the very same function as saving, so it can't lie.
- **EOL cleanup:** once a tag is past end of life *and* nobody uses it, its local image is deleted. Your disk says thanks.
- **Everything automatic is audited**, and the reason is stored on the tag (*auto-approved by rule `^\d+\.\d+$`*, *auto-deprecated: keep newest 4*).
- No new dependencies. Standard library all the way down.

```mermaid
stateDiagram-v2
  [*] --> discovered: new tag in registry
  [*] --> ignored: matches ignore pattern
  discovered --> approved: rule / tracked / admin
  discovered --> ignored: admin
  approved --> deprecated: keep newest N / admin
  deprecated --> endOfLife: +30 days
  endOfLife --> removed: no session uses it
```

## Your decisions (all recommendations accepted)
| # | Decision |
|---|----------|
| D1 | Config images get discovery only when the file gives them `rules`; listed tags stay pinned, the rest is read-only in the UI |
| D2 | "Newest" = build time (`created`), unless it's nonsense, then first seen |
| D3 | 15 min default; Docker Hub at most hourly, ≤ 5 config reads per image |
| D4 | EOL cleanup immediately once unused |
| D5 | `airlock.tools`: comma list or JSON array |
| D6 | Built-in defaults: auto-approve **off** (inbox only), track `latest`, ignore `^sha-\|^pr-`, keep 4, EOL 30 d |
| D7 | Rule defaults of config registries are editable unless the file sets them |

## Tests
- Unit tests green (rules, labels, ordering, discovery against a fake registry incl. 429s, EOL selection).
- E2E: **default 32/32** (from `make reset`), **LDAP 45/45**, **OIDC 51/51**. 11 new catalogue checks, e.g. `make publish` → discovered → auto-approved, `sha-` ignored, old release deprecated with EOL +30 d, override survives new labels, local image removed only after the session ends.
- First try on every mode. Suspicious, we know.

## How to see it
```bash
make reset && make up           # schema changed, sorry (v1 was never released)
make publish IMAGE=ansible VERSION=1.1   # then Admin › Image catalogue › ansible › Check now
make publish-tag IMAGE=base DEST=demo TAGS=1.0,latest   # then Add image → Detect labels and tags
```
More in the README section *Tag discovery and rules*.

## Things you need to decide / look at
- ⚠️ **Run `make reset`** after pulling: the database schema changed (migration 0006).
- The admin UI is the **plain functional version** (tables, a rules modal, override checkboxes). The pretty approved mockup is work item **08**. It wasn't clicked through in a browser; give it a quick look if you're curious.
- Tags that disappear from the registry stay in the catalogue for now (pulls would fail). Fine to leave for later, or want it in 08?
- Next up: **08-catalogue-ui**. Bring snacks, it's a big one.
