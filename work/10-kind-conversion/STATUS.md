# STATUS — 10-kind-conversion

**State:** done
**Last updated:** 2026-11-29 19:05 by Implementer

## Checklist
- [x] Plan written (human decisions H1–H3)
- [x] Compose stack stopped (volumes kept), TopoLVM spike done and recorded (passed)
- [x] `internal/core/kube` client + tests
- [x] `airlock-init prepare-user` / `usage`, `internal/passwd`
- [x] Runtime driver (pod spec, validator, pull secrets, exec) + tests
- [x] Storage driver (PVC, helper pod, resize, usage) + tests
- [x] App/reconciler changes; Docker code and config removed
- [x] Helm chart + `helm lint/template` in `make test`
- [x] `deploy/dev` + Makefile on kind
- [x] E2E ported; default suite green on kind from `make down && make up` (36/36, twice)
- [x] LDAP (49/49) / OIDC (55/55) suites green
- [x] compose.yaml removed, README/docs updated
- [x] HANDOVER.md and SUMMARY.md updated
- [x] Air-gapped k3s/RKE2 guide (`docs/guides/airgap-k3s-rke2.md`, draft, not validated)

## Blockers
- none

## Log
- 2026-11-29 19:05 Default E2E re-check on the running cluster: 36/36. Air-gapped k3s/RKE2 guide + summary; example values render with `helm template`; README links it.
- 2026-11-29 18:25 Final clean `make down && make up && make e2e`: 36/36; `make down` leaves 0 LVs.
- 2026-11-29 18:05 OIDC 55/55 after the harness fix (connection reset = unreachable).
- 2026-11-29 17:58 Clean run 36/36; found a leaked LV after `make down` → down deletes homes first.
- 2026-11-29 17:50 LDAP 49/49; OIDC 54/55 (IdP-down check).
- 2026-11-29 17:45 Design docs updated (E v0.4, Arch v0.14, Q v0.16), README for kind, Compose/DinD removed.
- 2026-11-29 17:42 Default E2E 36/36 after the restart-race fix and the post-rollout readiness wait.
- 2026-11-29 17:41 First default E2E on kind: 35/36 (restart race).
- 2026-11-29 17:38 First `make up` on kind complete (chart, dev tools, seeding via crane).
- 2026-11-29 17:20 Drivers, kube client, chart committed; unit tests green.
- 2026-11-29 17:15 TopoLVM spike passed (bind, ENOSPC at size, online expansion, LV removed with PVC).
- 2026-11-29 17:30 Plan written; human chose host build + crane for seeding (H1), JSON kubeconfig (H2), host-generated secrets (H3).
