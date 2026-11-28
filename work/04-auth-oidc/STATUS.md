# STATUS — 04-auth-oidc

**State:** in-progress
**Last updated:** 2026-11-28 21:10 by Implementer

## Checklist
- [x] Plan written
- [ ] OIDC provider (discovery, JWKS, JWT, PKCE, flows) + fake-issuer unit tests
- [ ] Migration 0003, Core endpoints, step-up, login-info
- [ ] Web gateway redirect endpoints, OIDC login page, popup step-up UI, admin OIDC view
- [ ] Keycloak in auth-sim, config/airlock.oidc.jsonc, make up-oidc
- [ ] E2E in OIDC mode
- [ ] SAML research note (B6)
- [ ] Unit tests passing
- [ ] Tester run (default, LDAP, OIDC), see TEST-REPORT.md
- [ ] Docs, HANDOVER.md and SUMMARY.md updated; stage B done

## Blockers
- none

## Log
- 2026-11-28 21:10 Plan written (gateway/Core split decided).
