# STATUS — 08-catalogue-ui

**State:** done
**Last updated:** 2026-11-29 by Implementer

## Checklist
- [x] Plan written, decisions E1–E5 (human)
- [x] Backend: prefs `catalogue_view` (migration 0007, validation, tests)
- [x] Shared `catalogue-ui.js` + user catalogue + Start session modal
- [x] Workspace New session modal reuse
- [x] Restart/recreate offers the newest tag (web + SSH)
- [x] Admin catalogue: table, tabs, image page, rules editor, inbox, activity, rule defaults
- [x] Add / edit image page
- [x] Registries page + modal
- [x] SSH picker search
- [x] Seed script (`make seed-catalogue`)
- [x] Browser checks (1440, 1024, 50 images)
- [x] Unit tests passing (`make test`)
- [x] E2E (by the Implementer, no Tester subagent): default **35/35** (from `make reset`), LDAP **48/48**, OIDC **54/54**
- [x] Docs, HANDOVER.md and SUMMARY.md

## Blockers
- none

## Log
- 2026-11-29 feedback round 1 (tags scroll box + search, client-side rule results, description optional, anonymous default, pin pill, search focus, tools tooltip); default E2E 36/36
- 2026-11-29 E2E all modes green (default 35, LDAP 48, OIDC 54); stack back in default mode
- 2026-11-29 first default run 34/35: the new SSH search check failed (ended-session notice over the menu; `expect` clears its buffer) → test fixed
- 2026-11-29 admin catalogue, add/edit image, registries, docs; browser-checked at 1440/1024 with 50 images
- 2026-11-29 plan; decisions E1–E5 (server-side view prefs, groups A–Z, SSH filter without CLI round, restart offers newest, seed helper)
