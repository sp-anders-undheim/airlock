# HANDOVER — 04-auth-oidc

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Roadmap stage B part 2 (v2) is implemented: an **OIDC provider for the web** written with the standard library (code flow + PKCE, state, nonce, discovery, JWKS with rotation, RS/ES verification), the **gateway/Core redirect split** (gateway relays, Core holds secrets and tokens), the OIDC **login page** (SSO button + folded *Local account*), OIDC **access requests**, the **popup step-up** before adding SSH keys (with *Continue in this tab*), keys-only SSH for OIDC accounts, **Keycloak** in the `auth-sim` profile, **6 OIDC-mode E2E checks** (18/18 in the dev loop) and the **SAML research note** (recommendation: don't implement; pending the human). With 03, stage B is done. Tester: run T1 FAIL (one major: open redirect), fixed; run T2 PASS. **Work item done.**

## Current state

See [STATUS.md](STATUS.md) (`done`) and [TEST-REPORT.md](TEST-REPORT.md). Everything in [PLAN.md](PLAN.md) "Scope" is built. `make test` passes; E2E: default 12/12, LDAP 19/19, OIDC 19/19 (fresh Keycloak, repeatable).

Tester findings and resolutions:

| Run | # | Finding | Resolution |
|-----|---|---------|------------|
| T1 | F1 (major, security) | Open redirect: the step-up `return` value (`/\evil.example`, `/<TAB>/evil.example`, `/<LF>/…`) reached the "continue" page and browsers left the origin | Fixed: `internal/localpath` (no `//`, backslash, control or space characters, no scheme/host; ≤ 200 chars) used by the Core (`validReturn`) and the gateway (`oidcDone`); unit tests + E2E check "the step-up return path can't be turned into an open redirect". T2: 21 payloads × 2 paths in Chromium, none left localhost |
| T1 | F2 (minor, dev only) | Keycloak `start-dev` (embedded H2) sometimes lost its users when stopped right after sign-ins, making the IdP-down E2E check flaky | Mitigated: `stop_grace_period: 30s` on `keycloak` and a 5 s settle pause in the E2E (Tester). T2 could not reproduce, but stops were clean anyway, so the grace period is unproven. `make up-oidc` re-seeds users if it happens |
| T1 | F3 (minor) | Step-up without a web session showed *Wrong username or password.* | Fixed: shows the Core's *Sign in first.* |
| T1 | F4 (cosmetic) | Step-up modal sits near the top, hint placement, one icon | Accepted: app-wide modal style; icons are placeholders in the mockups |

## What was built

| Path | Purpose |
|------|---------|
| `internal/core/config/auth.go` | `OIDCConfig`: `issuer`, `discovery_url` (default issuer + well-known), `client_id`, `client_secret_file`, `redirect_url` (required), `scopes` (default `openid profile email`), `username_claim` (default `preferred_username`), `ca_file`, `insecure` (needed for `http://` issuer/discovery, dev only), `timeout` (default 10 s) |
| `internal/core/auth/jwt.go` | JWKS parsing (RSA ≥ 2048 bits, EC P-256/P-384 with on-curve check via `crypto/ecdh`; `use=enc` skipped), compact JWS split, signature verification (RS256/384/512 PKCS#1 v1.5, ES256/384 raw r‖s), claim checks (`iss`, `aud` incl. arrays, `azp`, `exp` ± 60 s, `iat` within 10 min, `nonce`, optional `auth_time`) |
| `internal/core/auth/oidc.go` | Provider: lazy discovery (cached 1 h; old document kept if a refresh fails; issuer must match config), JWKS cache refreshed on unknown `kid` (at most every 10 s), `AuthURL` (S256 challenge; step-up adds `prompt=login`, `max_age=0`), `Exchange` (`client_secret_basic` with RFC 6749 form-encoding, PKCE verifier, never follows redirects), `VerifyIDToken`, `Check` (discovery + JWKS for the admin view) |
| `internal/core/auth/oidcflow.go` | `Flow`/`FlowStore`, `Start` (random state, nonce, verifier; state and browser binding stored as SHA-256 hashes; 10-minute TTL), `Finish` (single-use `Take`, expiry, binding check in constant time, IdP error, code exchange, verification; `auth_time ≥ flow start` for step-ups), `Set.ExternalLogin` |
| `internal/core/auth/oidc_test.go` | Fake issuer on `httptest` (discovery, rotatable JWKS, token endpoint checking client secret and PKCE): RS256/ES256 success, bad iss/aud/azp/nonce/exp/iat, missing username claim, `none` and HS256 refused, forged signature, step-up `auth_time` stale/missing, replayed/unknown/expired state, binding mismatch, IdP error, refused exchange, key rotation + rate limit, discovery issuer mismatch, IdP down |
| `internal/core/store/migrations/0003_oidc.sql` | `oidc_flows` |
| `internal/core/app/oidc.go` | `dbFlows` (Postgres FlowStore, `DELETE … RETURNING`), `LoginInfo`, `OIDCStart` (step-up requires an OIDC web session), `OIDCCallback` (session / request session / error with the approved texts / step-up), `oidcStepUp` (same user, sets `fresh_until`), `expireOIDCFlows` (reconciler, 1 h after expiry) |
| `internal/core/app/login.go`, `user.go`, `providers.go`, `reconcile.go` | Password re-auth refused for OIDC accounts (`use_sso`); `Overview.fresh`; OIDC provider view; flow sweep |
| `internal/core/server/server.go` | `GET /v1/web/login-info`, `POST /v1/oidc/start` (optional web token header), `POST /v1/oidc/callback` |
| `internal/webgw/oidc.go` | `GET /login/info`, `GET /login/oidc/start?purpose=login\|stepup&return=…`, `GET /login/oidc/callback`; cookie `airlock_oidc` (binding, SameSite=Lax, path `/login/oidc`, 10 min); `oidcDone` renders a same-origin page (html/template) |
| `internal/webgw/static/js/oidc-done.js` | Continues to `data-next` (same-site navigation, so the Strict session cookie is sent); in a step-up popup posts `{type:'airlock-stepup', ok}` to the opener and closes; on a failed full-page step-up stores the message in `sessionStorage` |
| `internal/webgw/static/login.html`, `js/login.js`, `css/airlock.css` | OIDC layout from `/login/info`: *Sign in with <name>* + `<details>` *Local account*; errors from the SSO flow (`src=sso`) above the button, local errors inside the opened section |
| `internal/webgw/static/js/common.js` | `A.reauth`: nothing asked while `me.fresh`; OIDC → `A.reauthSSO` (popup, *Waiting for …*, polls `/api/me` every 1.5 s for `fresh`, listens for the popup message, *Popup blocked? Continue in this tab*) |
| `internal/webgw/static/js/settings.js` | `#sshkeys-new` (return from the full-page step-up) opens *New key*; shows a stored step-up error |
| `internal/webgw/static/js/admin.js` | *Login & keys* OIDC panel (issuer, discovery, client ID + secret file, claim, scopes, redirect URI, SSH = keys only, *● discovery OK*) |
| `images/keycloak/start.sh`, `seed.sh`, `kc.sh` | Keycloak 26.4 `start-dev` with `--hostname=http://localhost:8180 --hostname-backchannel-dynamic=true`; idempotent seed (realm, confidential client with PKCE S256 and the secret from `.secrets/oidc_client_secret`, users `olivia.oidc`, `nora.noacct`, `admin`); `kc.sh` = kcadm as bootstrap admin (used by the E2E) |
| `compose.yaml` | `keycloak` (profile `auth-sim`, port 8180, networks `directory` + `idp`, volume `keycloak-data`, health on :9000), `keycloak-seed` (one-shot); core `depends_on keycloak-seed (required: false)` |
| `config/airlock.oidc.jsonc` | Demo config in OIDC mode (`display_name` "Keycloak") |
| `cmd/airlock-core/main.go` | Builds the OIDC provider; gen-secrets adds `kc_admin_password`, `oidc_client_secret`, `kc_user_password` |
| `Makefile` | `up-oidc`, `reset-oidc`; `creds` prints the Keycloak users' password |
| `scripts/e2e/oidc_checks.py`, `scripts/e2e/e2e.py` | Auto-detected OIDC checks: login page mode; login + step-up (incl. a step-up completed by another person → refused) + key + SSH with the key + password banner; access request; unknown/replayed state and a callback in another browser (binding); provider mismatch; IdP down |
| `work/04-auth-oidc/SAML-RESEARCH.md` | B6 research note and recommendation |

## How to run / test

```bash
make test
make up-oidc && make e2e          # 12 + 6 OIDC checks; Keycloak first start ~40 s
make up-ldap && make e2e          # 12 + 7 LDAP checks (03)
make up && make e2e               # 12 checks, static only
make reset-oidc                   # re-create only Keycloak
docker compose --profile auth-sim exec -T keycloak bash /seed/kc.sh get users -r airlock   # inspect the IdP
```

Manual: README "OIDC mode (Keycloak)". Never type generated `.secrets` passwords into browser tools; create a throwaway Keycloak user with `kc.sh` instead (see the E2E helper `kc_user`).

## Decisions made

| Decision | Alternatives | Reason |
|----------|--------------|--------|
| **Split:** gateway serves `/login/oidc/start` + `/callback` and relays `state`, `code` and a binding cookie; the Core creates/consumes flows, holds verifier, nonce and client secret, exchanges the code and verifies the token | Gateway does the exchange | Client secret is Core-only (Arch §1); gateways stay credential-free |
| Flows in Postgres (`oidc_flows`), hashed state and binding, single use (`DELETE … RETURNING`), 10 min | Signed cookie with the flow | "No session state in memory"; replay protection needs server-side single use |
| **Browser binding cookie** `airlock_oidc` (random, SameSite=Lax) checked at the callback | State only | Prevents login CSRF / injecting someone else's code into a victim's browser |
| Callback answers with a same-origin "continue" page instead of a 302 | 302 to `/` | The callback is a cross-site navigation; a redirect chain from it would not carry the SameSite=Strict session cookie (the user would look logged out) |
| `client_secret_basic` with form-encoded ID/secret (RFC 6749 §2.3.1) | `client_secret_post` | Default method of Entra ID, PingFederate and Keycloak |
| ID token claims only, no userinfo call | userinfo | Username, name and e-mail are in the ID token with the default scopes |
| Supported algorithms RS256/384/512, ES256/384; RSA keys < 2048 bits ignored | Also PS256/EdDSA | Covers Entra (RS256), PingFederate and Keycloak defaults; more can be added in `verifySig` |
| `iat` must be within 10 minutes; clock skew 60 s | No `iat` bound | Limits the use of old tokens; tokens are fresh from the token endpoint anyway |
| Step-up: `prompt=login`, `max_age=0`, `auth_time ≥ flow start − 30 s`, the verified username must be the web session's user | Trust `prompt=login` | IdPs may ignore `prompt`; `auth_time` is the verifiable signal (OIDC Core §3.1.2.1) |
| Popup completion: `postMessage` from the same-origin last page **and** polling `/api/me` `fresh` | Only `postMessage` | Some IdPs set COOP and sever `window.opener` |
| A sign-in counts as the step-up (fresh 5 min) and the UI skips the modal while `fresh` | Always ask | Q44: "valid for 5 minutes"; v1 asked every time, contrary to the doc |
| Password re-auth (`POST /v1/web/reauth`) refused for OIDC accounts (400 `use_sso`) | Fall through to *wrong password* | Clear contract; the UI never offers it |
| Discovery fetched lazily and cached 1 h (old document kept when a refresh fails) | Fetch at start | The Core starts while the IdP is down; local accounts keep working |
| Keycloak hostname v2: `--hostname=http://localhost:8180 --hostname-backchannel-dynamic=true`, Core uses `discovery_url` on `keycloak:8080` | Same hostname for both | The browser and the Core reach Keycloak under different names; issuer stays the public URL, token/JWKS come back on the internal name |
| E2E browser stand-in treats `localhost` cookies like a browser (sends `Secure` cookies over http://localhost) | HTTPS for Keycloak | Browsers treat localhost as a secure context; Python's cookiejar doesn't |
| `auth-sim` contains both Samba and Keycloak (Q36), so `make up-ldap` also starts Keycloak (and the Core waits for its seed) | Two profiles | The decided profile is one `auth-sim`; cost ~40 s and ~0.5–1 GB RAM in dev only |
| **SAML: recommend dropping it** (broker for SAML-only IdPs) | Implement with crewjam/saml | See SAML-RESEARCH.md; pending the human's confirmation; docs say "pending" |

No new dependencies.

## Design changes

- `docs/03-architecture.md` (+ summary) v0.7 → v0.8: §3 OIDC provider, redirect split, step-up per provider; §10.2 OIDC row (v2, stdlib) and SAML row (not planned, pending).
- `docs/02-ux-flows.md` (+ summary) v0.8 → v0.9: §2.8 sign-in counts as the step-up, *Continue in this tab* returns to *New key*, failure message.
- `docs/04-open-questions.md` (+ summary) v0.9 → v0.10: backlog notes (SAML via broker, pending; directory/IdP sync for disabled accounts).
- `docs/roadmap/B-auth-providers.md` (+ summary) v0.4 → v0.5 and `docs/roadmap/README.md` (+ summary) v0.2 → v0.3: stage B **done**.
- Behaviour change: the web no longer asks for the step-up within 5 minutes of a sign-in or a confirmation (v1 asked on every *New key*).

## Plan changes

- None beyond PLAN.md. The "other person completes the step-up" E2E check needs two browsers (Keycloak's `prompt=login` re-authenticates the session's user, so a single browser can't switch users).

## States not mocked up

- The callback's interim page (*Signing you in…*, or the error text): visible for a fraction of a second.
- Step-up failure: the modal closes and an alert *Confirm it's you* shows the one-line error (e.g. *Sign-in with Keycloak failed. Try again.*).
- `#login@oidc` with *Airlock is not reachable* (Core down) uses the amber box above the SSO button.

## Known issues / gotchas

- With discovery cached, a stopped IdP shows up as the **browser** failing to reach it (the Core still builds the authorize URL). After a Core restart while the IdP is down, Airlock itself shows *Can't reach <IdP>*. The E2E accepts both.
- A third party who gets hold of a callback URL (state + code) can't use it (binding), but opening it consumes the flow, so the real user has to start again.
- The popup path depends on the browser allowing `window.open` from the click handler; otherwise *Continue in this tab*.
- Keycloak `start-dev` uses its embedded H2 database in `keycloak-data`; fine for dev only. It has lost seeded users when killed right after sign-ins (TEST-REPORT F2); `make up-oidc` re-seeds them (the seed is idempotent).
- OIDC accounts have no password over SSH by design; the *last way to log in* warning on deleting the last key applies to them (`has_password` is false).

## Next steps

1. Human: confirm the SAML recommendation and the directory-sync backlog item.
2. Next roadmap stages (see `docs/roadmap/README.md`); stage F builds on access requests and the provider column.

## References

- Design docs: `docs/roadmap/B-auth-providers.md`, `docs/02-ux-flows.md` §2.1/§2.8/§3.1/§5, `docs/03-architecture.md` §1/§3/§10.2, `docs/04-open-questions.md` Q2, Q3, Q27, Q39, Q44
- Mockups: `mockups/web/auth/APPROVED.md` (OIDC states `@oidc`)
- Related work items: `work/03-auth-ldap-requests` (provider set, access requests, auth-sim, E2E structure), `work/02-auth-mockups`, `work/01-airlock-v1-poc`
- Specs: OpenID Connect Core 1.0 §3.1, RFC 6749 §2.3.1, RFC 7636 (PKCE)
