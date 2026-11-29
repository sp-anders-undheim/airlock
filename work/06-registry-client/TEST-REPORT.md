# TEST REPORT — 06-registry-client

## Run T2 — 2026-11-29 08:20–08:35 — PASS (Implementer, after the Tester session was stopped)

### Summary

The human asked the Implementer to take over the remaining runs because subagents have been getting stuck. The Tester session (T1) was **not** stuck: it had finished the unit, default, LDAP and OIDC suites. It was stopped after the OIDC run. A final default-mode run it had just started was killed and repeated here, on a fresh build that includes `1bb3cac` (committed after T1's default run).

| Suite | Result | Log |
|-------|--------|-----|
| `make test` (vet + unit) | PASS | `test-logs/T2-unit.log` |
| `make up` (rebuild, default mode) | PASS, all services healthy | `test-logs/T2-up.log` |
| `make e2e` default mode | **21/21 PASS** (12 existing + 9 registry checks) | `test-logs/T2-e2e-default.log` |

### Environment left behind

The stack is running in default mode (`make up`), on the build of `1bb3cac` plus the Tester's E2E commits.

## Run T1 — 2026-11-29 07:55–08:15 — PASS after one test-side fix (Tester)

### Results

| Suite | Result | Log |
|-------|--------|-----|
| `make test` | PASS | `test-logs/T1-unit.log` |
| `make reset && make up` | PASS | `test-logs/T1-reset.log`, `T1-up.log` |
| `make e2e` default, run 1 | 15/21. The network-isolation check hung on the registry's new address on the Core-only `registries` network (unreachable from sessions by design, so the probe waited until its timeout), and the checks after it cascaded (takeover, recreate and gateway restart timed out). The first registry checks then failed on stale state | `T1-e2e-default-1.log` |
| `make e2e` default, run 2 (after `fe03e66`) | **21/21 PASS** | `T1-e2e-default-2.log` |
| `make up-ldap && make e2e` | **34/34 PASS** (incl. the registry checks with `ui_managed: false`) | `T1-up-ldap.log`, `T1-e2e-ldap-1.log` |
| `make up-oidc && make e2e` | **40/40 PASS** | `T1-up-oidc.log`, `T1-e2e-oidc-1.log` |

### Fixes applied by Tester

- `fe03e66`: the isolation check probes every registry address. The address on the Core-only `registries` network is unroutable from a session, so `curl` hung past the shell timeout. The fix bounds `curl` (`-m 4`), accepts `000` (unreachable) per address and requires 401 on at least one address. Test-side only; the isolation guarantee is unchanged.

### Tests added (`bd1e9df`, `scripts/e2e/registry_checks.py`, wired into `e2e.py`)

1. Registries list: `local`, `local-dev`, `dockerhub`; file credentials show the path; no secret in any response.
2. *Test connection* is `ok` for `local` and `local-dev`. A duplicate URL gets 409 `duplicate_url`. A UI registry on the same host with a wrong login gets `auth_failed` while `local` stays `ok`, which shows credentials are picked by key.
3. Catalogue suggestions: `local` is supported and lists `base`; `dockerhub` is unsupported.
4. Admin images: registry + path and the computed `repository`; 400 `unknown_registry` and 400 `bad_path`.
5. Sessions: `base-dev` (the `local-dev` login) and `base` (`local`) both run; the custom path `registry:5000/dev/base:1.1` runs; `ghcr.io/foo/bar` gets `bad_image`.
6. Tag moved: `make publish` followed by `images/check` flags the running `base:latest` session as newer.
7. UI registry lifecycle (`ui_managed` on): create returns `source=ui` and no secret; the secret is encrypted at rest (`secret_enc` ≠ plaintext); an edit with an empty password keeps the credential; config registry gets 409 `managed_by_config`; in use gets 409 `in_use`; delete gets 204. With `ui_managed` off (LDAP/OIDC) the answer is 409 `ui_managed_off`.
8. Lost key: the Core starts, the UI registry shows `key_missing`, and `registry.credentials_unreadable` is audited; restoring the key clears the status.
9. Audit: `admin.registry.created|updated|deleted|tested` and `registry.credentials_unreadable` are present. No secret appears in the audit data or in the Core and gateway logs.

### Findings

None in product code.

### Not tested

- Key rotation with two key files end to end (only unit-tested: `TestKeyringRotationAndLoss`).
- Real ProGet, JFrog, Harbor and Docker Hub token endpoints (covered by the httptest fake only), and a custom CA against a real TLS registry.
- Per-feed permission scoping on a real registry. `registry:2` has no per-repository ACL; the fake covers it.
