# Stage C — Image catalogue (the short version)

> Status: **Draft v0.2** · Human edition · Planned · Full version: [C-image-catalogue.md](C-image-catalogue.md) · Former stage **D** lives here now.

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
- **Logos: out.** Still to do: search in the SSH image picker.

## Not in C
- Building or scanning images (still never), cosign signatures.

## Things you need to decide / look at
- **Q40:** what does an auto-approve rule look like? The mockup proposes pattern + tracked tags + ignore pattern, per image.
- **Q41:** auto-deprecation. The mockup proposes keep newest 4, end of life 30 days later, and a dry run.
- **Q42:** where the encryption key for UI-entered registry passwords lives, and what happens when someone loses it.
