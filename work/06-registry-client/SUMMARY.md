# 06-registry-client: the short version

> For the human. The full story is in [HANDOVER.md](HANDOVER.md), test details in [TEST-REPORT.md](TEST-REPORT.md).

## What happened
- **Stage C has started (v3)** and is split into three work items: **06 registry client** (this one, done), **07 tag discovery**, **08 catalogue UI**.
- **Named registries:** each one has a key, a URL including the feed path, an auth type (anonymous / basic / token flow) and an optional custom CA. Two ProGet feeds on one host with different logins now work, because credentials are picked **by key**, not by host.
- **Images are now registry key + path** (`local` + `base`). The full reference is computed. Moving an image to a mirror means changing one key.
- **Airlock has its own registry client** (standard library only): token flow, pagination, digests, image labels. It no longer asks the Docker daemon, which helps Kubernetes later because Kubernetes doesn't have one.
- **Registries can be added in the UI** when `registry.ui_managed` is on (API only for now; the pretty modal is 08). Passwords are encrypted with AES-256-GCM and the API never returns them.
- **Zero new dependencies.** The supply chain auditors may now exhale.

## What it looks like
```mermaid
flowchart LR
  img["image base-dev<br/>= local-dev + base"] --> reg["local-dev<br/>registry:5000/dev<br/>user airlock-dev"]
  img2["image base<br/>= local + base"] --> reg2["local<br/>registry:5000/airlock<br/>user airlock"]
  core[Core registry client] -->|digests, tags, labels| reg & reg2
  admin[Admin API] -->|password, write-only| core -->|AES-256-GCM| db[(Postgres)]
```

## Your decisions, now written into the docs
- **Q40 / Q41:** the mockup's tag rules (pattern + tracked + ignore; keep newest 4, EOL +30 days, dry run). Built in 07.
- **Q42:** key file only the Core reads; rotation via a list of key files; a lost key means *credentials unreadable, re-enter*. Nothing crashes, but someone retypes passwords.
- **No v1 migration:** the old `registry.allow` / `auth` / `repository` keys are gone.

## ⚠️ You need to do this once
- **Run `make reset && make up`.** The database schema changed and old local data won't fit. (Yes, this wipes your dev data. You said that's fine.)

## Tests
- Unit tests: green, including a fake registry with a token server, pagination, and two feeds on one host with different logins.
- E2E: default 21/21, LDAP 34/34, OIDC 40/40.
- About the Tester: it wasn't stuck this time. It had finished every suite except a last re-run, so I stopped it and ran the final default pass myself. The one failure it found (an isolation check hanging on the new network) was test-side and is fixed.

## Things you need to decide / look at
- Nothing blocking.
- The **custom CA** for a registry is trusted by Airlock's client, but the runtime that pulls (DinD or the nodes) must trust it too. Airlock won't distribute CAs. Shout if you want that.
- An optional CLI mockup round for the SSH picker search before 08? Default: no, follow the approved SSH menu style.

## What's next
- **07 tag-discovery:** labels → description and tools, discovered tags, approve/deprecate rules, EOL cleanup.
