# STATUS — 03-auth-ldap-requests

**State:** in-progress
**Last updated:** 2026-11-28 19:40 by Implementer

## Checklist
- [x] Plan written
- [ ] Config: `server.web_url`, `auth.ldap` / `auth.oidc` validation, usernames with dots
- [ ] go-ldap vendored, Arch §10.2 updated, depcheck extended
- [ ] Provider set + routing (Q39) + LDAP provider + fake LDAP server tests
- [ ] Migration 0002, access requests (Core API, expiry, limits, audit)
- [ ] SSH gateway banners + canonical usernames
- [ ] Web gateway: login states, request-access pages, admin pages, step-up texts
- [ ] auth-sim profile (Samba AD DC), `config/airlock.ldap.jsonc`, `make up-ldap`
- [ ] E2E checks in LDAP mode
- [ ] Unit tests passing
- [ ] Tester run (default stack + LDAP mode), see TEST-REPORT.md
- [ ] Docs (Arch, README, roadmap), HANDOVER.md and SUMMARY.md updated

## Blockers
- none

## Log
- 2026-11-28 19:40 Plan written; baseline `make test` green.
