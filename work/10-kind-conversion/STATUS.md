# STATUS — 10-kind-conversion

**State:** in-progress
**Last updated:** 2026-11-29 17:30 by Implementer

## Checklist
- [x] Plan written (human decisions H1–H3)
- [ ] Compose stack stopped, TopoLVM spike done and recorded
- [ ] `internal/core/kube` client + tests
- [ ] `airlock-init prepare-user` / `usage`, `internal/passwd`
- [ ] Runtime driver (pod spec, validator, pull secrets, exec) + tests
- [ ] Storage driver (PVC, helper pod, resize, usage) + tests
- [ ] App/reconciler changes; Docker code and config removed
- [ ] Helm chart + `helm lint/template` in `make test`
- [ ] `deploy/dev` + Makefile on kind
- [ ] E2E ported; default suite green on kind from `make down && make up`
- [ ] LDAP / OIDC suites (stretch) state recorded
- [ ] compose.yaml removed, README/docs updated
- [ ] HANDOVER.md and SUMMARY.md updated

## Blockers
- none

## Log
- 2026-11-29 17:30 Plan written; human chose host build + crane for seeding (H1), JSON kubeconfig (H2), host-generated secrets (H3).
