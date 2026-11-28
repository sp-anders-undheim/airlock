# STATUS — 05-auth-provisioning

**State:** done
**Last updated:** 2026-11-29 00:40 by Implementer

## Checklist
- [x] Plan written and approved (D1–D4)
- [x] Migration 0004, settings `json` kind, config (`auth.scim`, `username_mapping`, `idp_logout`), gen-secrets
- [x] Auto-provisioning rules (LDAP group/filter/OU, OIDC claim/e-mail domain) + access-request switch
- [x] Deactivate helper (disable, end web + running sessions)
- [x] SCIM 2.0 (Users, Groups, group → roles) + gateway relay
- [x] LDAP directory sync + guard
- [x] Username mapping + invalid-username messages
- [x] OIDC RP-initiated logout
- [x] Hygiene fixes
- [x] Admin Provisioning panel + user tags + login/request states
- [x] Unit tests passing
- [x] E2E checks (LDAP + OIDC mode) and Tester run, see TEST-REPORT.md
- [x] Docs (Arch, UX, open questions, roadmap B, README), HANDOVER.md and SUMMARY.md

## Blockers
- none

## Log
- 2026-11-29 00:40 Tester T2: PASS (F1–F3 and reserved names verified; LDAP 28/28, OIDC 34/34). State done; stage B done.
- 2026-11-29 00:00 Fixed T1 findings (574a8de) and reserved usernames (296cbcb); handover + summary.
- 2026-11-28 23:55 Tester T1: FAIL (F1 major: Unicode case folding merges identities; F2, F3 minor); all suites green.
- 2026-11-28 23:30 First Tester session hung on a tool-approval prompt; replaced by a fresh session.
- 2026-11-28 23:10 Core, gateway, UI, configs and seeds committed (090c0e5, b7dadc1); `make test` green; SCIM smoke test through the gateway OK. E2E authoring + runs delegated to the Tester. (Hygiene items in the E2E scripts are part of the Tester's task.)
- 2026-11-28 22:40 Plan approved by the human (extend stage B, strip_domains, no mockups, sync 15m / guard max(5,10%)).
