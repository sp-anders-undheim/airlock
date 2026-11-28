# STATUS — 04-auth-oidc

**State:** testing
**Last updated:** 2026-11-28 21:50 by Implementer

## Checklist
- [x] Plan written
- [x] OIDC provider (discovery, JWKS, JWT, PKCE, flows) + fake-issuer unit tests
- [x] Migration 0003, Core endpoints, step-up, login-info
- [x] Web gateway redirect endpoints, OIDC login page, popup step-up UI, admin OIDC view
- [x] Keycloak in auth-sim, config/airlock.oidc.jsonc, make up-oidc
- [x] E2E in OIDC mode
- [x] SAML research note (B6)
- [x] Unit tests passing
- [ ] Tester run (default, LDAP, OIDC), see TEST-REPORT.md
- [ ] Docs, HANDOVER.md and SUMMARY.md updated; stage B done

## Blockers
- none

## Log
- 2026-11-28 21:50 Docs (Arch v0.8, UX v0.9, open questions v0.10, roadmap B done), SAML note, HANDOVER; Tester started.
- 2026-11-28 21:35 Real-browser check: SSO login, step-up via "Continue in this tab" → New key opens.
- 2026-11-28 21:25 OIDC E2E 18/18 (dev loop).
- 2026-11-28 21:20 Keycloak in auth-sim; discovery/back-channel verified.
- 2026-11-28 21:15 OIDC provider + fake-issuer tests green.
- 2026-11-28 21:10 Plan written (gateway/Core split decided).
