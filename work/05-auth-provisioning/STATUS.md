# STATUS — 05-auth-provisioning

**State:** in-progress
**Last updated:** 2026-11-28 22:40 by Implementer

## Checklist
- [x] Plan written and approved (D1–D4)
- [ ] Migration 0004, settings `json` kind, config (`auth.scim`, `username_mapping`, `idp_logout`), gen-secrets
- [ ] Auto-provisioning rules (LDAP group/filter/OU, OIDC claim/e-mail domain) + access-request switch
- [ ] Deactivate helper (disable, end web + running sessions)
- [ ] SCIM 2.0 (Users, Groups, group → roles) + gateway relay
- [ ] LDAP directory sync + guard
- [ ] Username mapping + invalid-username messages
- [ ] OIDC RP-initiated logout
- [ ] Hygiene fixes
- [ ] Admin Provisioning panel + user tags + login/request states
- [ ] Unit tests passing
- [ ] E2E checks (LDAP + OIDC mode) and Tester run, see TEST-REPORT.md
- [ ] Docs (Arch, UX, open questions, roadmap B, README), HANDOVER.md and SUMMARY.md

## Blockers
- none

## Log
- 2026-11-28 22:40 Plan approved by the human (extend stage B, strip_domains, no mockups, sync 15m / guard max(5,10%)).
