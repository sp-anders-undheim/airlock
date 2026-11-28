# PLAN — 04-auth-oidc

> Written before coding. Author: Implementer · Date: 2026-11-28 · Approval: [../03-auth-ldap-requests/PROMPT.md](../03-auth-ldap-requests/PROMPT.md) section "Work item 04" (the prompt is the approval)

## Goal

Roadmap stage B, second half (v2): an **OIDC provider for the web** (standard library only) next to the static provider, the OIDC login page, OIDC access requests, the **popup step-up** before adding SSH keys, keys-only SSH for OIDC accounts, **Keycloak** in the `auth-sim` profile, OIDC-mode E2E, and the **SAML research note** (B6). When done, stage B is `done`.

## Context read

- Everything listed in `work/03-auth-ldap-requests/PLAN.md`, plus `work/03-auth-ldap-requests/HANDOVER.md` and `TEST-REPORT.md` (provider set, request sessions, audit reasons, auth-sim, E2E structure).
- `mockups/web/auth/APPROVED.md`: `#login@oidc`, `#login-local@oidc`, `#login-wrong@oidc`, `#login-down@oidc`, `#login-oidcerr@oidc`, `#login-conflict@oidc`, `#stepup@oidc`, `#stepup-wait@oidc`, `#admin-precreate@oidc`, `#admin-provider@oidc` and their screenshots.
- `docs/02-ux-flows.md` §2.1 (OIDC: keys only + banner), §2.8 (OIDC step-up popup), §3.1 (OIDC login layout and errors); Arch §1, §3, §9, §10.2; Q2, Q3, Q27, Q39, Q44.

## Scope

- [ ] `internal/core/auth/oidc.go`: discovery, JWKS cache (refresh on unknown `kid`, rate-limited), JWT verification (RS256/384/512, ES256/384; `none` and HMAC refused), claims (`iss`, `aud`/`azp`, `exp`, `iat`, `nonce`, `auth_time` for step-up), authorization URL (code flow, PKCE S256, `state`, `nonce`; step-up adds `prompt=login`, `max_age=0`), code exchange (`client_secret_basic`), username claim, reachability check. Config validation (http issuer only with `insecure`, `discovery_url` override for container networks, CA file).
- [ ] `internal/core/auth/oidcflow.go`: the login flow orchestration behind a `FlowStore` interface (Postgres in the app, in-memory in tests): single-use `state`, 10-minute expiry, browser binding, purpose `login`/`stepup`.
- [ ] Unit tests with a **fake issuer** on `httptest` (discovery, JWKS rotation and unknown `kid`, RS256 and ES256, bad `iss`/`aud`/`nonce`/`exp`/`iat`/`alg`, replayed and expired `state`, binding mismatch, `auth_time` for step-up).
- [ ] Migration `0003_oidc.sql`: `oidc_flows`.
- [ ] Core: `GET /v1/web/login-info`, `POST /v1/oidc/start`, `POST /v1/oidc/callback`; OIDC login → web session / request session / mismatch / disabled / failure, with audit; step-up sets the 5-minute `fresh_until` on the linked web session after checking the user and `auth_time`; `POST /v1/web/reauth` refuses OIDC accounts (they use the popup); `Overview.fresh` so the UI skips the modal inside the 5-minute window (Q44).
- [ ] Web gateway: `GET /login/info`, `GET /login/oidc/start`, `GET /login/oidc/callback` (binding cookie `airlock_oidc`, SameSite=Lax; the callback answers with a small same-origin page that continues the navigation so the SameSite=Strict session cookie is sent).
- [ ] Web UI (approved texts): OIDC login page (SSO button, folded *Local account*, error states), step-up popup modal with *Waiting for …*, *Popup blocked? Continue in this tab*, auto-open of *New key* after the full-redirect fallback; admin *Login & keys* OIDC view; *Add user* hint for OIDC.
- [ ] SSH: OIDC accounts are keys-only; a password attempt gets `Airlock: use an SSH key. Add one at <web URL>` (already routed in 03; verified in E2E).
- [ ] `auth-sim`: Keycloak (realm `airlock`, confidential client with PKCE, test users from `.secrets`), `config/airlock.oidc.jsonc`, `make up-oidc`, `make reset-oidc`.
- [ ] E2E (OIDC mode): OIDC login on the web, step-up, add an SSH key, SSH with that key, password over SSH → banner, access request flow, invalid/replayed `state` rejected, provider mismatch, local admin logs in while Keycloak is down.
- [ ] `SAML-RESEARCH.md` (B6) + summary in `SUMMARY.md`.
- [ ] Docs: Arch §3/§9/§10.2 (+ summary), UX if needed, README, roadmap B `done` (+ README index and summaries).

## Out of scope

- SAML implementation; device-code flow and SSH certificates (Q2b/c); group → role mapping; refresh tokens and logout at the IdP (RP-initiated logout); userinfo endpoint (the ID token claims are enough).

## Approach: the gateway / Core split (decided here)

```
browser            web gateway                                   Core                                IdP
  │ GET /login/oidc/start?purpose=login                                                               │
  │──────────────────▶ binding := random; Set-Cookie airlock_oidc=binding (Lax, /login/oidc, 10 min)  │
  │                   POST /v1/oidc/start {purpose, return, binding} ──▶ state, nonce, verifier (PKCE) │
  │                                                     stored in oidc_flows (hashes, 10 min, single use)
  │◀── 302 authorize URL (code, S256 challenge, state, nonce [, prompt=login, max_age=0]) ◀───────────│
  │──────────────────────────────────────────────────────────────────────────────────────────────────▶│
  │◀── 302 /login/oidc/callback?code&state ─────────────────────────────────────────────────────────── │
  │──────────────────▶ POST /v1/oidc/callback {state, code, error, binding} ──▶ consume flow (DELETE … RETURNING),
  │                                                     check binding hash + expiry, exchange code (client secret,
  │                                                     verifier), verify ID token, map identity (Q39)
  │                   ◀── session | request | stepup | error ──────────────│
  │◀── 200 tiny page: continue to / (or /request, or close the popup / back to settings), or 302 /login?error=…
```

- **The client secret, the code exchange, the PKCE verifier, the nonce and all token verification stay in the Core** (Arch §1). The gateway only relays the browser's `state`, `code` and binding cookie; it never sees a token.
- **No state in gateway memory:** flows live in `oidc_flows` (Postgres), hashed `state`, single use, 10 minutes.
- **Browser binding:** the `airlock_oidc` cookie value must match the flow (hash) → no login CSRF / state injection.
- **SameSite:** the callback arrives as a cross-site navigation, so the gateway answers with a same-origin page (`/static/js/oidc-done.js`, no inline script) that continues to `/`; the follow-up navigation is same-site and carries the Strict session cookie.
- **Step-up:** `purpose=stepup` needs the caller's web session; the flow stores its token hash; the callback checks that the verified username is the session's user and that `auth_time ≥ flow start − 30 s`, then sets `fresh_until = now + 5 min`. The popup page posts a message to its opener and closes; the modal also polls `/api/me` (`fresh`) in case the IdP severed the opener (COOP). *Continue in this tab* returns to `/settings#sshkeys-new`, which opens *New key*.
- **Keycloak in containers:** the browser reaches it at `http://localhost:8180`, the Core at `http://keycloak:8080`. Keycloak runs with `--hostname=http://localhost:8180 --hostname-backchannel-dynamic=true`, so the issuer and the authorization endpoint use the public name while the Core fetches discovery from `discovery_url` (`http://keycloak:8080/…`) and gets back-channel token/JWKS endpoints.

## Test strategy

- Unit (Implementer, `make test`): config validation; JWT/JWKS/claims and flow tests against an `httptest` fake issuer; the routing for OIDC identities reuses `auth.Set` (03 tests).
- Delegated to Tester: `make e2e` on the default stack, in LDAP mode and in OIDC mode (`make up-oidc`); UI states against the approved OIDC screenshots; security checks (client secret only in the Core, no tokens at the gateways, cookies).

## Risks

- Keycloak hostname/back-channel settings differ between versions (pinned image tag, verified by hand first).
- Browsers may sever `window.opener` after the IdP round trip; mitigated by polling `fresh`.
- Keycloak start-up time and memory (~0.5–1 GB): health check with generous bounded timeouts.

## Open questions / decisions needed

- None blocking. The split above is the decision the stage file asked the work item to make.
