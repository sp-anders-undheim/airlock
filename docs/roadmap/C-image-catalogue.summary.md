# Stage C — Image catalogue (the short version)

> Status: **Draft v0.5** · Human edition · **Done ✅ (v3)** · Full version: [C-image-catalogue.md](C-image-catalogue.md) · Former stage **D** lives here now.

## What you get
- **Named registries:** `proget-ops`, `jfrog-dba`, `harbor`, `dockerhub`… each with its own login. Two feeds on one ProGet host? Fine.
- **Add image = pick registry from a dropdown + type a path.** No more copy-pasting full repo URLs.
- **Auto-detected description and tools** from image labels. Detected = default, you can override. Nothing detected = you type, like a caveman.
- **Tag discovery:** Airlock lists tags itself and shows new ones as "discovered".
- **Rules:** auto-approve (e.g. semver tags, or tracking `latest`/`production`) and auto-deprecate old tags.
- **Config flag** to let admins add registries in the UI. Credentials are stored **encrypted** in Postgres.
- **A catalogue UI that survives 10+ images and several feeds** (mockups first).

```mermaid
flowchart LR
  P[Image pipeline] -->|push tags| R[(Registry / feed)]
  R -->|tags list + labels| Core
  Core -->|rule match| A[auto-approved]
  Core -->|no match| D[discovered → admin]
  Core -->|too old| X[auto-deprecated → EOL]
```

## Mockups: approved ✅
[image-catalogue APPROVED.md](../../mockups/web/image-catalogue/APPROVED.md): round 02, *Console*. Two rounds, one veto on cards.
- Users: one dense table, sort, column chooser, ▶ opens a Start session modal (3 newest tags).
- Admins: image table, discovered-tags inbox, rules with a dry run, add image = registry + path, registries in a modal.
- **Logos: out.** The SSH image picker got search too (no CLI round needed: you type, it filters).

## Not in C
- Building or scanning images (still never), cosign signatures.

## How it's being built
| Work item | What | Status |
|-----------|------|--------|
| 06 registry-client | named registries, own registry client, encrypted UI credentials, image = registry + path | ✅ |
| 07 tag-discovery | labels → metadata, discovered tags, approve/deprecate rules, EOL cleanup (backend + API) | ✅ |
| 08 catalogue-ui | the approved mockup, SSH picker search, restart offers the newest tag, `make seed-catalogue` | ✅ |

## Decided (2026-11-29)
- **Q40:** per image: release-tag pattern + tracked moving tags + ignore pattern, from per-registry defaults.
- **Q41:** keep newest 4, end of life 30 days later, moving tags never deprecated, running sessions keep going, dry run first.
- **Q42:** AES-256-GCM, key file only the Core reads, rotation via a key list, lost key = re-enter the passwords.
- No v1 migration: v1 never shipped, so `make reset` and move on.
- **E1–E5 (work item 08):** your catalogue view lives on the server, groups go A–Z (*Other* last), SSH search without a mockup round, Restart offers the newest tag everywhere, 50 sample images on demand.

## Things you need to decide / look at
- Nothing. Stage C is done — try `make seed-catalogue` and scroll (or rather, don't: search).
