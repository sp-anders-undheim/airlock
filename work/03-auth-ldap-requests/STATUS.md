# STATUS — 03-auth-ldap-requests

**State:** done
**Last updated:** 2026-11-28 21:00 by Implementer

## Checklist
- [x] Plan written
- [x] Config: `server.web_url`, `auth.ldap` / `auth.oidc` validation, usernames with dots
- [x] go-ldap vendored, Arch §10.2 updated, depcheck extended
- [x] Provider set + routing (Q39) + LDAP provider + fake LDAP server tests
- [x] Migration 0002, access requests (Core API, expiry, limits, audit)
- [x] SSH gateway banners + canonical usernames
- [x] Web gateway: login states, request-access pages, admin pages, step-up texts
- [x] auth-sim profile (Samba AD DC), `config/airlock.ldap.jsonc`, `make up-ldap`
- [x] E2E checks in LDAP mode
- [x] Unit tests passing
- [x] Tester run T1 (default stack + LDAP mode): PASS, 4 minor findings; F1–F3 fixed, F4 accepted (see TEST-REPORT.md, HANDOVER.md)
- [x] Docs (Arch v0.7, UX v0.8, README, roadmap B v0.4), HANDOVER.md and SUMMARY.md updated

## Blockers
- none

## Log
- 2026-11-28 21:00 F1 (NUL login → 500) fixed, F2 timing mitigated, F3 `make reset-ldap`; unit tests + LDAP E2E 19/19 again. State done.
- 2026-11-28 20:50 Tester run T1: PASS (unit; default 12/12; LDAP 19/19 ×3 from a fresh Samba; security clean), 4 minor findings.
- 2026-11-28 20:05 HANDOVER and README written; Tester started (default stack + LDAP mode).
- 2026-11-28 19:50 Dev-loop E2E in LDAP mode: 19/19 (after fixing a test helper).
- 2026-11-28 19:40 auth-sim (Samba AD DC) up; UI checked in a browser against the approved screenshots; Referrer-Policy fix.
- 2026-11-28 19:25 Gateways + web UI committed.
- 2026-11-28 19:10 Core (provider set, LDAP, access requests, migration 0002) committed; unit tests green.
- 2026-11-28 18:40 Plan written; baseline `make test` green.
