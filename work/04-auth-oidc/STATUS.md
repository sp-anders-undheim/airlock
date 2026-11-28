# STATUS — 04-auth-oidc

**State:** done
**Last updated:** 2026-11-28 23:30 by Implementer

## Checklist
- [x] Plan written
- [x] OIDC provider (discovery, JWKS, JWT, PKCE, flows) + fake-issuer unit tests
- [x] Migration 0003, Core endpoints, step-up, login-info
- [x] Web gateway redirect endpoints, OIDC login page, popup step-up UI, admin OIDC view
- [x] Keycloak in auth-sim, config/airlock.oidc.jsonc, make up-oidc
- [x] E2E in OIDC mode
- [x] SAML research note (B6)
- [x] Unit tests passing
- [x] Tester runs T1 (FAIL: open redirect, fixed) and T2 (PASS), see TEST-REPORT.md
- [x] Docs, HANDOVER.md and SUMMARY.md updated; stage B done

## Blockers
- none

## Log
- 2026-11-28 23:30 Tester T2: PASS (F1 fix confirmed, E2E 19/19). State done; stage B done.
- 2026-11-28 23:00 Fixed F1 (open redirect, shared localpath check), F2 (Keycloak stop grace), F3 (step-up text); E2E 19/19.
- 2026-11-28 22:50 Tester T1: FAIL (F1 major open redirect; F2–F4 minor); default 12/12, LDAP 19/19, OIDC 18/18 after a test-side fix.
- 2026-11-28 21:50 Docs (Arch v0.8, UX v0.9, open questions v0.10, roadmap B done), SAML note, HANDOVER; Tester started.
- 2026-11-28 21:35 Real-browser check: SSO login, step-up via "Continue in this tab" → New key opens.
- 2026-11-28 21:25 OIDC E2E 18/18 (dev loop).
- 2026-11-28 21:20 Keycloak in auth-sim; discovery/back-channel verified.
- 2026-11-28 21:15 OIDC provider + fake-issuer tests green.
- 2026-11-28 21:10 Plan written (gateway/Core split decided).
