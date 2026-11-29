# HANDOVER — 06-registry-client

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Stage C1 + C2 are built: **named registries** (config + UI-managed with encrypted credentials), the Core's own **Registry v2 client** (`internal/core/registry`), images stored as **registry key + path**, pulls with **credentials by key**, digest checks through the client (no Docker `/distribution` any more), and a registry **admin API**. The dev stack has two feeds on `registry:5000` with different logins (`local`, `local-dev`). Human decisions H1–H7 are in [PLAN.md](PLAN.md). **Done**: unit tests green, E2E default 21/21, LDAP 34/34, OIDC 40/40 ([TEST-REPORT.md](TEST-REPORT.md)). Next: work item 07 (tag discovery).

## Current state

- Unit tests green (`make test`).
- E2E green in all three modes. T1 by the Tester (one test-side fix `fe03e66`; 9 registry checks added in `bd1e9df`, `scripts/e2e/registry_checks.py`); T2 by the Implementer on the final build. The human asked the Implementer to take over because subagents have been getting stuck. The Tester was not stuck; it was stopped after the OIDC run.
- Web UI: only the **minimal** change to the existing admin image form (registry dropdown + path). The approved registries modal, admin catalogue and add-image flow are work item 08.

## What was built

| Path | Purpose |
|------|---------|
| `internal/core/registry/ref.go` | `Endpoint` (scheme, host, feed path) from `ParseURL`; `Repo`, `Reference`, `RefPrefix`, `PathOf`; Docker Hub mapping (`docker.io` → API host `registry-1.docker.io`, `library/` for one-segment paths); `ValidKey`, `ValidPath` (distribution grammar) |
| `internal/core/registry/challenge.go` | `WWW-Authenticate` parser (RFC 7235, quoted strings, several challenges) |
| `internal/core/registry/client.go` | `Client`: anonymous / basic / Docker token flow (token cache per scope, refresh on expiry, realm must be https unless the registry itself is http), `Ping`, `Tags` and `Catalog` with `Link` pagination (same-origin only, caps), `Digest` (HEAD + GET fallback), `Manifest`, `ImageConfig` (OCI index / manifest list → platform, config blob verified by digest). Custom CA on top of the system pool. Classified errors `Error{Kind}`: `auth_failed`, `not_found`, `rate_limited` (+`Retry-After`), `tls_error`, `unreachable`, `bad_response`, `credentials_unavailable`, `unsupported` |
| `internal/core/registry/secret.go` | `Keyring` (Q42): AES-256-GCM, format `v1 | key id (8 bytes of SHA-256(key)) | nonce | sealed`, AAD = registry key; `LoadKeyring(files)` (base64 32-byte keys, first = current), `Seal`, `Open` (reports "not current" for rotation), `ErrKeyMissing`, `GenerateKey` |
| `internal/core/registry/*_test.go` | Fake registry + separate token server (`fake_test.go`): path-scoped tokens per user (two feeds on one host), basic, anonymous, pagination, OCI index, blob redirect to another host; keyring tests |
| `internal/core/config/config.go` | `registry.ui_managed`, `registry.credentials_key_files`, `registry.registries[]` (`key`, `url`, `auth`, `username`, `password_file`, `ca_file`, `catalog`, `allow_custom`); `ValidateRegistry` (shared with the UI path); images have `registry` + `path`. Old keys (`allow`, `auth`, `repository`) are unknown fields → parse error (H6) |
| `internal/core/store/migrations/0005_registries.sql` | `registries` table; `images.repository` dropped, `images.registry` (FK, `ON UPDATE CASCADE`) + `images.path`; `sessions.registry`, `sessions.path`, `sessions.custom`. Deletes old `images` rows (H6) |
| `internal/core/app/registries.go` | Client cache per key (`registrySet`, rebuilt when a row changes), `credsFor` (password file read per use / UI secret decrypted per use), `pullAuth`, `imageRef`, `registryForRef` + `pickRegistry` (longest prefix among `allow_custom` registries), `syncRegistries` (config → DB, release per Q7a), `RekeyCredentials` (start-up), `setRegistryStatus`, admin API (`AdminListRegistries`, `AdminGetRegistry`, `AdminSaveRegistry`, `AdminDeleteRegistry`, `AdminTestRegistry`, `AdminRegistryCatalog`) |
| `internal/core/app/sessions.go` | `imageChoice{Name, Registry, Path, Repository, Tag, Custom}`; custom paths resolved to a registry; pull with `pullAuth`; `checkNewer` via the client; Relaunch re-resolves catalogue images (follows a registry move) |
| `internal/core/app/reconcile.go` | `checkImages` uses the client for digests, pulls with the key's credential, records registry status |
| `internal/core/app/admin.go`, `user.go`, `internal/api/api.go` | Admin images: `registry` + `path` (+ computed read-only `repository`); user catalogue: `registry` field |
| `internal/core/runtime/runtime.go`, `docker/driver.go`, `docker/client.go`, `kubernetes/` | `Pull(…, auth PullAuth, …)`; `RemoteDigest` and `DistributionDigest` removed |
| `internal/core/server/server.go` | Routes `/v1/admin/registries[/{key}[/test|/catalog]]` (`admin:images`); admin info: `registry_prefixes`, `registry_ui_managed` |
| `cmd/airlock-core/main.go` | Keyring load, `RegistryUI`, `RekeyCredentials` at start-up, warning when bootstrap registry keys change on reload; gen-secrets: `registry_dev_password`, `registry_credentials_key`, htpasswd with users `airlock` + `airlock-dev` |
| `config/*.jsonc` | Registries `local` (`http://registry:5000/airlock`, user `airlock`), `local-dev` (`http://registry:5000/dev`, user `airlock-dev`), `dockerhub` (anonymous); `airlock.jsonc` has `ui_managed: true` + key file and an extra image `base-dev` from `local-dev` |
| `compose.yaml` | Internal network `registries` (Core + registry) |
| `images/seed.sh` | Pushes `registry:5000/dev/base:1.1` (second feed) |
| `internal/webgw/static/js/admin.js` | Image form: registry dropdown + path + reference preview; registry list in the lead text |
| `scripts/e2e/registry_checks.py`, `scripts/e2e/e2e.py` | 9 registry E2E checks (Tester); the full set needs `ui_managed: true` (default config), LDAP/OIDC configs exercise the read-only part and `ui_managed_off` |

## How to run / test

```bash
make test
make reset && make up && make e2e   # H6: old local data must be wiped (migration 0005 drops old image rows); 21 checks
make up-ldap && make e2e             # 34
make up-oidc && make e2e             # 40
# Registry API through the web gateway (admin web session): GET/POST /api/admin/registries, PUT/DELETE /api/admin/registries/{key},
# POST /api/admin/registries/{key}/test, GET /api/admin/registries/{key}/catalog?q=
```

## Decisions made

See PLAN.md "Decisions (human)" H1–H7. Implementation decisions:

| Decision | Alternatives | Reason |
|----------|--------------|--------|
| Credentials resolved per use (`CredsFunc`) | Read at start-up | Password files can rotate without restart (like the SCIM token); UI secrets stay encrypted in memory |
| `sessions.custom` column | Infer from name/path | A catalogue session must follow its image when an admin moves it to another registry (C2); custom sessions keep their path |
| Registry status from the reconciler's digest checks and *Test connection* | A separate prober | No extra traffic; good enough for the admin table |
| `RemoteDigest` removed from the runtime interface | Keep both | One path for digests; Kubernetes (E) has no `/distribution` |
| Token realm must be https unless the registry is http | Allow any | Credentials go to the realm |
| Unique reference prefix per registry | Allow duplicates | A custom reference must map to exactly one registry |

## Design changes

- `docs/03-architecture.md` (+ summary) v0.9 → v0.10: new §6.1 *Registries* (named registries, client, credentials by key, Q42 encryption, rotation, lost key, custom CA limitation); C6 reworded; §8 `admin.registry.*` and `registry.credentials_*` audit events; §9 registries hot-reload, only `ui_managed` and the key files are bootstrap, example; §10.2 rows for the registry client and AES-GCM (standard library); §10.3 Core secrets.
- `docs/04-open-questions.md` (+ summary) v0.12 → v0.13: **Q40, Q41, Q42 decided** (human, 2026-11-29).
- `docs/02-ux-flows.md` (+ summary) v0.11 → v0.12: §5 Registries: Q42 key, *credentials unreadable, re-enter*, a registry in use can't be removed.
- `docs/roadmap/C-image-catalogue.md` (+ summary) v0.2 → v0.3: stage in progress as **v3**, work items 06–08, decisions; no v1 migration.
- `docs/roadmap/README.md` (+ summary) v0.4 → v0.5: stage C in progress (v3).
- `README.md`: *Registries* section, admin checklist row, config notes, upgrade note (`make reset`).

## Plan changes

- Added `sessions.path` and `sessions.custom` (not in the first plan) for exact matching and registry moves.
- Added the compose network `registries`: the Core never talked to the dev registry directly before. (It made the E2E isolation check probe an unroutable address; fixed test-side in `fe03e66`.)
- E2E checks were written by the Tester; the final run was done by the Implementer (human request).

## Known issues / gotchas

- A custom CA must also be trusted by the runtime that pulls (DinD `/etc/docker/certs.d/<host>/ca.crt`, containerd on nodes); not automated.
- In the dev stack every helper container mounts `./.secrets`, including the credentials key; production must mount the key into the Core only.
- `registry:2` has no per-repository ACL, so the two dev logins can technically read both feeds; per-feed scoping is covered by the httptest fake.
- Admin audit events carry the `admin.` prefix (`admin.registry.created`, …) like every other admin action; Core-originated ones don't (`registry.credentials_rekeyed`, `registry.credentials_unreadable`).
- Registry connection status is updated by *Test connection*, by catalogue lookups and by the reconciler's digest checks (ok if any check of that registry succeeded in the run). A registry with no catalogue images and never tested shows an empty status.
- The UI only has the minimal image form; there is no registries page yet (work item 08). Use the API.
- Key rotation end to end (two key files) is unit-tested only.

## Next steps

1. Work item **07-tag-discovery** (C3 + C4): build on `registry.Client.Tags` and `ImageConfig` (labels, created time, platform pick already there). Q40/Q41 are decided (see `docs/04-open-questions.md`). Version/published data still comes from the pull in `checkImages`; 07 should take it from the config blob instead. Image contract §6 C5 should then recommend the OCI labels.
2. Work item **08-catalogue-ui**: the registries table + modal (states `reg-*` in the approved mockup) on top of `/api/admin/registries` (`ui_managed` flag in the list response decides Add/Edit vs View).
3. Stage E: Kubernetes pulls need `imagePullSecrets` built from `pullAuth` per registry key.

## References

- Design: `docs/roadmap/C-image-catalogue.md`, `docs/03-architecture.md` §6/§9/§10, `docs/04-open-questions.md` Q40–Q42
- Mockups: `mockups/web/image-catalogue/APPROVED.md` (registries `reg-*` states)
- Previous item: `work/05-auth-provisioning`
