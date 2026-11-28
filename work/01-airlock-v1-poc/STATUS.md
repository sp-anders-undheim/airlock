# STATUS — 01-airlock-v1-poc

**State:** testing
**Last updated:** 2026-11-28 13:40 by Implementer

## Checklist
- [x] Plan written
- [x] Skeleton, vendoring, shared libs (jsonc, ws, muxproto, api, coreclient, sshkeys, prefix, logx, tui)
- [x] Core (store + migrations, config + hot reload, settings precedence, auth, docker driver, storage, sessions, reconciler, API, audit)
- [x] airlock-init (PID 1, multiplexer, attach, prepare-home)
- [x] Web gateway + UI (home, workspace, settings, catalogue, help) + admin UI
- [x] SSH gateway + TUI + shortcuts
- [x] Compose stack, Dockerfile, sample images, seed helper, Makefile, e2e script
- [x] Unit tests passing (`make test`), `go vet` clean
- [x] E2E passing in the Implementer's dev loop (12/12)
- [ ] Tester run, see TEST-REPORT.md
- [x] README, HANDOVER.md and SUMMARY.md written; docs/03-architecture (+ summary) v0.5

## Blockers
- none

## Log
- 2026-11-28 13:40 Docs written; Tester running clean-clone bring-up, unit tests, E2E and the README checklist.
- 2026-11-28 13:20 README with manual checklist; newer-image, quota, hot reload and TUI key flows verified by hand.
- 2026-11-28 13:00 E2E 12/12 pass.
- 2026-11-28 12:50 Web UI complete, verified in a browser (home, workspace, takeover, split, palette, modal).
- 2026-11-28 12:40 Stack up; fixed home ownership (Docker copy-up → NoCopy), DinD BuildKit DNS, session DNS search domain.
- 2026-11-28 12:20 SSH gateway, TUI, init, web gateway server.
- 2026-11-28 12:00 Core packages.
- 2026-11-28 11:50 Plan written.
