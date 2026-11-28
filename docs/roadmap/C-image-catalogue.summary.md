# Stage C — Image catalogue (the short version)

> Status: **Draft v0.1** · Human edition · Planned · Full version: [C-image-catalogue.md](C-image-catalogue.md) · Former stage **D** lives here now.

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

## Mockups will answer
- Several registries and feeds: how do they show up?
- 10, 50 images: search, filters, grouping, list vs cards?
- The new add-image flow with detected metadata and tag rules.
- Bonus: search in the SSH image picker. Logos: in or out?

## Not in C
- Building or scanning images (still never), cosign signatures.

## Things you need to decide / look at
- **Q40:** what does an auto-approve rule look like? Pattern, tracked tags, both?
- **Q41:** auto-deprecation: keep newest N, by age, both? How long is the grace period before EOL?
- **Q42:** where the encryption key for UI-entered registry passwords lives, and what happens when someone loses it.
