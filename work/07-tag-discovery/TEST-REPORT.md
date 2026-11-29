# TEST REPORT — 07-tag-discovery

Tests run by the Implementer (no subagents in this work item, see [PROMPT.md](PROMPT.md)), following the format in `.github/agents/tester.agent.md`.

## Run T2 — 2026-11-29 09:20 — PASS

Final code (`4ef88fa`), from a clean state: `make reset && make up && make e2e`, then `make test`.

### Summary
| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| Unit + vet | `make test` | 18 packages ok | 0 | 0 | 0 | ~1 min |
| E2E default (static auth, `ui_managed: true`) | `make reset && make up && make e2e` | 32 | 0 | 0 | 0 | 2 min 08 s |

Environment: DinD runtime (Docker 29.10.1 inside DinD, host Docker 29.9.2), Docker Compose stack from `compose.yaml`, config `config/airlock.jsonc`, commit `4ef88fa`. Logs: `test-logs/s7-reset-up.log`, `test-logs/r2-default-e2e.log`, `test-logs/r2-make-test.log`.

### Failures
None.

### Flaky tests
None observed (no check failed in T1 or T2, so no re-runs were needed).

### Fixes applied
None in this run.

### Not tested
- The minimal admin UI (`internal/webgw/static/js/admin.js`) was not exercised in a browser (no browser automation in this work item). It passed `node --check`; its API calls are the ones the E2E checks cover.
- Kubernetes `RemoveImage` (stub returns `ErrNotImplemented`; stage E).
- Docker Hub discovery against the real Hub (only the detect endpoint was probed once by hand; the 1 h floor and 5-fetch bound are code paths without an E2E).

## Run T1 — 2026-11-29 09:07 — PASS

Code at `6d15199` (same product code as T2; T2 only adds docs). Stack started with `make up` on data from earlier dev runs (reset at the start of the session), then LDAP and OIDC modes.

### Summary
| Suite | Command | Passed | Failed | Flaky | Skipped | Duration |
|-------|---------|--------|--------|-------|---------|----------|
| Unit + vet | `scripts/go.sh vet ./...`, `scripts/go.sh test ./...` | all ok | 0 | 0 | 0 | ~1 min |
| E2E default | `make up && make e2e` | 32 | 0 | 0 | 0 | 1 min 55 s |
| E2E LDAP | `make up-ldap && make e2e` | 45 | 0 | 0 | 0 | 2 min 21 s |
| E2E OIDC | `make up-oidc && make e2e` | 51 | 0 | 0 | 0 | 3 min 53 s |

Environment: as T2. Logs: `test-logs/r1-default-e2e.log`, `r1-ldap-e2e.log`, `r1-oidc-e2e.log`.

### Failures
None. During development (catalogue checks only, `c1-cat.log`): the EOL check failed once because the check inspected DinD images without `-H unix:///var/run/dind/docker.sock` (test-side, fixed before T1).

### Tests added
- `scripts/e2e/catalogue_checks.py` (11 checks, run in every auth mode; wired into `scripts/e2e/e2e.py` after the registry checks):
  - `detect` — labels pre-fill description/tools/version/source without a pull; rule matches pre-ticked; `sha-…` ignored; `path_not_found`
  - `create` — add image by registry + path; description overridden, tools detected; rules approve x.y + `latest` (tracked); `sha-` ignored
  - `discover_new` — new release tag (`make publish-tag`) → discovered → auto-approved by rule; older release auto-deprecated (keep newest 2, EOL +30 days); `pr-` ignored; `-rc` stays discovered; audited
  - `override_sticks` — a newer tag with other labels updates the detected description; the override stays (`image.metadata_detected` lists it as overridden)
  - `dry_run_equals_save` — the dry-run plan equals the plan saving applies; `admin.image.rules_saved`
  - `user_catalogue` — discovered/ignored tags never listed nor startable; tags newest first; `moving`, version and links exposed
  - `inbox_and_activity` — cross-image inbox, bulk ignore (audited), activity feed of automatic changes
  - `rule_defaults` — config registry defaults locked (409), UI defaults for `local-dev`, bad regex 400, reset to built-in (D6)
  - `config_image_publish` — `make publish IMAGE=ansible VERSION=1.<n>` → auto-approved by the config rules; pinned tags kept; config image read-only (409)
  - `eol_cleanup` — session on a deprecated tag keeps running and shows `tag_deprecated`/`tag_eol`/`newest_tag`; EOL tag refuses new sessions; local image kept while in use, removed after the session ends; `image.tag_eol` and `image.local_removed` audited
  - `audit_no_secrets` — catalogue audit events and component logs contain no registry secret
- Unit tests: `internal/core/catalogue/catalogue_test.go` (presets, custom/anchored regex, ignore pattern, tracked, keep newest N, older than X days, grace days, moving/pinned/admin-decided/unknown-time never deprecated, idempotent plan = dry run equals real run, label precedence, JSON/CSV tools, URL cleaning, override stickiness, manual fields, newest ordering, detection tag pick), `discover_test.go` (fake registry: pagination, ignored without fetch, fetch bound, rate limit with Retry-After, auth failure, not found), `internal/core/app/discovery_test.go` (EOL cleanup selection: in use by tag or digest, shared digest, removed; audit hints).

### Fixes applied (test side)
- `scripts/e2e/registry_checks.py`: the UI-registry image is now created with a description. Creating an image whose path has nothing to detect needs a description since C3 (intentional behaviour change).

### Suggestions
- Add a browser smoke test for the admin catalogue once work item 08 replaces the minimal UI.
- An E2E for Docker Hub back-off would need a registry that answers 429; the fake registry covers it in unit tests.
