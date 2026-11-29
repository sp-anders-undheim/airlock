# PLAN — 06-registry-client

> Written before coding. Author: Implementer · Date: 2026-11-29

## Goal

Stage C1 + C2: Airlock knows **named registries** (key, reference prefix with feed path, auth type, credentials, TLS/custom CA) and has its **own Registry v2 client** in the Core (anonymous, basic, Docker token flow, pagination, manifests, config blobs, `_catalog`). Images are stored as **registry key + path**. Credentials are picked **by key**, so two feeds on one host can use different logins. With `registry.ui_managed: true` admins can add registries through the API with **encrypted** credentials (Q42). The v1 config (`registry.allow[]`, `registry.auth[]`, `images[].repository`) and v1 data (`images.repository`) are migrated.

## Stage C split (proposal)

| # | Work item | Roadmap | Contents |
|---|-----------|---------|----------|
| 06 | `06-registry-client` (this) | C1, C2 | Named registries (config + DB, hot reload), Registry v2 client (`internal/core/registry`), credentials by key, encrypted UI-managed credentials (Q42), registry admin **API** (list/view/add/edit/delete/test/catalogue suggestions), image = key + path in config, DB, API, sessions and pulls; digest checks through the own client instead of Docker `/distribution`; v1 config/data migration; dev stack with two feeds; **minimal** adaptation of the existing admin image form (registry dropdown + path) so nothing breaks. No new UI design. |
| 07 | `07-tag-discovery` | C3, C4 | Label detection from manifest + config blob (OCI index → `linux/amd64`), per-field overrides that stick, `group` field; tag listing on a schedule → discovered tags; auto-approve / auto-deprecate rules (Q40/Q41) with dry run; per-registry rule defaults; audit of every automatic change; EOL local-image cleanup; `make publish` flow; image contract §6 recommends OCI labels. Backend + API only. |
| 08 | `08-catalogue-ui` | C5 | Approved mockup (round 02 variant A): user catalogue table (search, tool filter, group by, ★ first, sort, column chooser, per-user prefs), Start session modal, admin image table + image page + rule editor + discovered inbox, add-image flow with preview, registries table + modal, SSH picker search, reuse in the workspace New session modal, 50-image seed. |

Why this cut: 06 changes the data model and the trust boundary (credentials) that everything else builds on, and can be tested headless; 07 is reconciler/rule logic that is pure and well unit-testable on top of 06's client; 08 is the large UI item and needs the 07 API (detected metadata, discovered tags, rules). An alternative was to put the registries modal into 06; rejected because it would design-split one approved mockup across two items.

## Context read

- `AGENTS.md`, `.github/agents/implementer.agent.md`
- `docs/roadmap/C-image-catalogue.md` v0.2 (C1–C5, acceptance criteria, Q40–Q42), `docs/roadmap/README.md` v0.4
- `mockups/web/image-catalogue/APPROVED.md` + round-02 `variant-a.html` states `reg`, `reg-edit`, `reg-new`, `reg-view`, `reg-locked`, `reg-test-fail`, `add-*`
- `docs/02-ux-flows.md` §4, §5 (Image catalogue, Registries rows); `docs/03-architecture.md` §2, §6, §9, §10.2/§10.3; `docs/04-open-questions.md` Q7a, Q40–Q42
- Code: `internal/core/config/config.go`, `store/migrations/0001_init.sql`, `runtime/runtime.go`, `runtime/docker/{driver,client}.go`, `app/{admin,sessions,reconcile,configapply,user}.go`, `api/api.go`, `cmd/airlock-core/main.go`, `compose.yaml` (registry), `images/seed.sh`, `config/*.jsonc`
- `work/05-auth-provisioning/HANDOVER.md` (conventions: settings vs bootstrap config, secret files read per use, audit style, depcheck)

## Design (proposal, to be confirmed — see "Questions for the human")

### Config (`registry` section)

```jsonc
"registry": {
  "ui_managed": false,                                   // bootstrap: allow adding/editing registries in the UI
  "credentials_key_files": ["/secrets/registry_creds_key"], // bootstrap, Core only; first = current (Q42)
  "registries": [
    { "key": "local", "url": "http://registry:5000/airlock", // scheme optional (https default); host[:port] + feed path
      "auth": "basic", "username": "airlock", "password_file": "/secrets/registry_password",
      "ca_file": "", "catalog": true, "allow_custom": true },
    { "key": "dockerhub", "url": "docker.io", "auth": "anonymous", "catalog": false }
  ]
}
"images": [ { "name": "base", "registry": "local", "path": "base", … } ]
```

- `key`: `^[a-z][a-z0-9-]{0,31}$`. `auth`: `anonymous` | `basic` | `token` (token = Docker token flow with optional username/password; `basic` also follows a token challenge if the registry answers with one). Image reference = `<host>[:port]/<feed path>/<path>`; `docker.io` maps to the API host `registry-1.docker.io` and one-segment paths get `library/`.
- `registry.registries` **hot-reloads** (password files are read per use, like the SCIM token), so images that reference a new registry can be added without a restart. `ui_managed` and the key files stay bootstrap-only.
- `registry.allow[]` is replaced: custom image paths (C6, `image:custom`) must start with the reference prefix of a registry that has `allow_custom` (default true).

### State store (migration `0005_registries.sql`)

- `registries`: `key` PK, `url`, `auth`, `username`, `password_file`, `secret_enc BYTEA` (UI only), `secret_key_id`, `ca_pem` (UI) / `ca_file` (config), `catalog`, `allow_custom`, `managed_by`, `last_test_at`, `last_test_ok`, `last_test_log` (no secrets), timestamps.
- `images`: drop `repository`, add `registry` (key) + `path`.
- `sessions`: add `registry` (key used for pulls on start/recreate). `sessions.repository` stays the full reference that was started (historical snapshot).

### Registry client (`internal/core/registry`, Core only, standard library)

- `Client{Registry, Creds, HTTP}`: `Ping`, `Tags(path)` (with `Link` pagination, `n`), `Catalog(prefix)` (paginated, capped), `Digest(path, tag)` (HEAD manifest, `Docker-Content-Digest`, GET fallback), `Manifest` + `ConfigBlob` (Docker v2 / OCI manifest, manifest list / OCI index → platform pick; used in 07).
- Auth: anonymous → on `401` parse `WWW-Authenticate` (`Bearer realm,service,scope` or `Basic`) → token request (basic auth when credentials) → cache token per (registry key, scope) until `expires_in`. Credentials never sent to a different host on redirects (blob redirects to S3/CDN).
- TLS: system pool + optional custom CA (PEM). Timeouts, body size limits, error classes (`auth_failed`, `not_found`, `rate_limited` with `Retry-After`, `tls`, `unreachable`) for the UI status column.
- `depcheck`: the gateways must not link `internal/core/registry` or the crypto helper.

### Credentials and encryption (Q42 proposal)

- AES-256-GCM (stdlib). Ciphertext = `version | key id (8 bytes of SHA-256(key)) | nonce | sealed`, AAD = registry key (a ciphertext can't be moved to another registry row).
- Key file: 32 random bytes (base64), Core-only mount (Compose secret / Kubernetes Secret). `gen-secrets` creates it for dev. Required only when `ui_managed` is on (start-up error otherwise).
- **Rotation:** `credentials_key_files` is a list; the first key encrypts, all keys decrypt. At start-up the Core re-encrypts rows that use an older key and audits `registry.credentials_rekeyed`; the operator then removes the old file.
- **Lost key:** the Core starts; affected UI registries show *credentials unreadable — re-enter* (status `key_missing`), pulls from them fail with a clear error, audited once. Admins re-enter the credential. No backdoor/recovery. Config-file registries are unaffected (password files).
- Never returned: API shows `credential: {set: bool, source: "ui"|"file", file: "<path>"}` only. Write-only fields on PUT (empty = keep). Never logged, never in audit data, never in test logs.

### Pulls

- `runtime.Driver.Pull(ctx, repo, ref, auth runtime.PullAuth, progress)`: the Core resolves the credential **by registry key** and passes it per pull (Docker: `X-Registry-Auth` per request, so two feeds on one host work). `runtime.Driver.RemoteDigest` is removed; digest checks use the registry client (also what E needs).
- Known limit: a custom CA must also be trusted by the runtime that pulls (DinD `/etc/docker/certs.d/<host>/ca.crt`, containerd on nodes). Documented; not automated in 06.

### Admin API (Core, relayed by the web gateway like other admin routes; permission `admin:images`)

- `GET /v1/admin/registries` (+ `ui_managed` flag), `GET /v1/admin/registries/{key}`, `POST` / `PUT` / `DELETE` (409 `managed_by_config`, 409 `ui_managed_off`, 409 `in_use` when images reference it), `POST …/{key}/test` (ping + auth + catalogue probe, stores status/log), `GET …/{key}/catalog?q=` (path suggestions; `catalog_unsupported` for Docker Hub).
- Admin images: `registry` + `path` instead of `repository` (`repository` returned read-only as the computed reference). User catalogue API: add `registry` (key) and keep `repository` (computed). Gateways never get credentials.
- Audit: `registry.created|updated|deleted|tested` (UI, with fields changed, never secrets), `config.applied` counts registries.

### v1 migration (H6: none needed)

- Config: the old keys `registry.allow` / `registry.auth` / `images[].repository` are removed; all shipped `config/*.jsonc` are converted. Old local dev data is cleared with `make reset`.
- Data: migration 0005 drops `images.repository` and adds `registry` + `path`; no backfill.

### Dev stack

- htpasswd with two users (`airlock`, `airlock-dev`) on `registry:5000`; config registries `local` (feed `airlock/`, user `airlock`) and `local-dev` (feed `dev/`, user `airlock-dev`), plus `dockerhub` anonymous. Shows two keys on one host with different credentials end to end. Path-scoped permissions per feed are covered by the httptest fake (registry:2 has no per-repo ACL).

## Scope

- [ ] Config: `registry.registries`, `ui_managed`, `credentials_key_files`, `images[].registry/path`, validation, reference prefix parsing, v1 keys rejected with a helpful error
- [ ] Migration 0005 + config sync of registries (managed_by, release per Q7a default)
- [ ] `internal/core/registry`: client (auth flows, pagination, digest, manifest/config blob, catalogue), error classes, custom CA
- [ ] Credential encryption (keyring, rotation re-encrypt, lost-key status) + `gen-secrets` key file
- [ ] Runtime `Pull` with per-pull auth by key; `RemoteDigest` → registry client in `checkImages` and `checkNewer`
- [ ] Sessions: `registry` column, custom paths resolved to a registry (`allow_custom`)
- [ ] Admin registry API + image API with key + path; user catalogue `registry` field; web gateway relay; minimal admin image form change
- [ ] Dev stack (htpasswd users, configs, seed), `depcheck` rule
- [ ] Unit tests; Tester: `make test`, `make e2e` (+ new registry E2E checks)
- [ ] Docs: Arch §2/§6(C6)/§9/§10.2, UX §5 note, open questions Q42 (+ Q40/Q41 if decided now), roadmap C + README (stage C in-progress), README; HANDOVER/SUMMARY

## Out of scope

- Label detection, discovered tags, rules, EOL cleanup (07). Catalogue/registries UI design work (08). Kubernetes `imagePullSecrets` (E). Signature verification. Distributing a custom CA to the runtime.

## Approach / steps (small commits)

1. Plan commit; questions to the human.
2. `internal/core/registry`: auth challenge parser, token flow, client + httptest fake registry (tests first).
3. Credential crypto package + tests.
4. Config model + validation + converted config files.
5. Migration 0005, registry sync in `ApplyConfig`.
6. Runtime pull auth, digest checks via the client, sessions/custom paths.
7. Admin/user API, web gateway relay, minimal admin form, depcheck.
8. Dev stack (htpasswd users, seed), `make test`; Tester for `make e2e` + new checks.
9. Docs (dual), STATUS/HANDOVER/SUMMARY, roadmap README → stage C in-progress.

## Test strategy

- Unit (Implementer): `WWW-Authenticate` parsing (quoted values, commas, multiple challenges); fake registry via `httptest` with **token flow** (realm on a separate token server, scope check, expiry/refresh), **basic**, **anonymous**; **tag pagination** via `Link` (3 pages), catalogue pagination; **two feeds on one host with different credentials** (path-scoped tokens: key A can read `feed-a/*` only, key B `feed-b/*` only; wrong key → `auth_failed`); manifest list → platform pick; HEAD digest + GET fallback; redirect to another host drops `Authorization`; custom CA via `httptest.NewTLSServer`; rate-limit classification. Crypto: round trip, wrong AAD, key rotation, lost key. Config: validation, prefix matching (longest wins), docker.io mapping, v1 keys rejected.
- Delegated to Tester: `make test`, `make e2e` (default; LDAP/OIDC smoke), new E2E checks: registries list without secrets, UI add/edit/test with `ui_managed` on (separate config overlay), credential never in any API response or gateway log, two keys on `registry:5000` with different users (one wrong → 401 status, the other pulls), session start via key + path, digest/"newer" flow after `make publish`.

## Risks

- Registry quirks (ProGet/JFrog/Harbor/Docker Hub token endpoints, `_catalog` paging and permissions) can only be simulated; real-registry testing is the human's.
- Custom CA for the runtime pull is not automated (see Pulls).
- Removing `RemoteDigest` from the runtime interface touches the Kubernetes stub (trivial).
- Existing local dev data must be cleared (`make reset`) after pulling this change (H6).

## Decisions (human, 2026-11-29)

| # | Decision |
|---|----------|
| H1 | Split 06/07/08 accepted as proposed. |
| H2 | **Q40** accepted: per image, release-tag pattern + tracked moving tags + ignore pattern, starting from per-registry defaults (built in 07). |
| H3 | **Q41** accepted: keep newest 4 release tags, optional *older than X days*, EOL 30 days after deprecation, moving tags never deprecated, running sessions continue, dry run before saving (built in 07). |
| H4 | **Q42** accepted: AES-256-GCM, Core-only key file(s); list of key files (first encrypts, all decrypt), re-encrypt at start-up; lost key → Core starts, registries show *credentials unreadable, re-enter*, audited. |
| H5 | No new dependencies (standard library only). |
| H6 | **No backward compatibility**: v1 was never released. Old config keys are simply removed (unknown keys → error is fine), no data backfill code; local dev data is cleared (`make reset`) instead. Migration 0005 just changes the schema. |
| H7 | Registries **hot-reload** from the config file. |

## Questions for the human (answered, see Decisions)

1. **Q40 / Q41** (implemented in 07, decided now): accept the mockup proposal? Per image: release-tag pattern + tracked moving tags + ignore pattern; per-registry defaults for new images; keep newest **4**, optional *older than X days*, EOL **+30 days**, moving tags never deprecated, running sessions continue, dry run before saving.
2. **Q42**: AES-256-GCM key file(s) as above, rotation by key list + re-encrypt at start-up, lost key = re-enter credentials.
3. **Dependencies**: none (stdlib only).
4. **v1 migration**: hard-reject old config keys with a helpful error vs. a one-version compatibility shim; data backfill by longest prefix, unmatched images hidden + flagged.
