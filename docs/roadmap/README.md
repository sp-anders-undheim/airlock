# Airlock — Roadmap

> Status: **Draft v0.9**. v0.9: `stage-e` merged into `main` after work item 10 (human decision; open acceptance criteria go to work item 11 on `main`). v0.8: stage E **started as v4** on the branch `stage-e` (plan v0.3: DinD removed, kind for dev and CI, RWO homes with TopoLVM, Helm chart; Q49–Q56 decided; work items 09–11). The last DinD state is the tag `dind-edition`. v0.7: work item 08 done, stage C **done** (v3). v0.6: work items 06 and 07 of stage C done. v0.5: stage C started as **v3** (work items 06–08). Lists the planned stages after the v1 PoC. Each stage is described briefly in its own file; the detailed design is written when the stage starts (in a work item `PLAN.md` and, where needed, the design docs). v0.2: stage B started as **v2**. v0.3: stage B **done** (work items 03 and 04). v0.4: stage B extended with provisioning (B7–B9, work item 05), back to in-progress, then done again (work item 05 finished).

## 1. Stages, versions and work items

| Concept | Meaning | Example |
|---------|---------|---------|
| **Stage** | A planned area of work, identified by a **letter** (`A`, `B`, …). Letters only identify a stage; they don't set the order. | `B` = Auth providers |
| **Version** | The order in which stages are actually implemented: `v1`, `v2`, … A version normally implements one stage. | `B` → `v2` |
| **Work item** | One coherent implementation task under `work/NN-slug/` (see the `work-item` skill). A version can span several work items, for example a mockup round and an implementation. | `work/02-…` |

Rules:

- A letter is **never reused**. A stage that is merged or dropped keeps its row in the table below, with a pointer to where its scope went.
- New stages take the next free letter. `X` is reserved for research stages that may never become a version.
- When a stage starts, set its *Status* to `in-progress`, fill in *Version*, and list its work items. When it ends, set `done`.
- New open questions raised by a stage are added to [04-open-questions.md](../04-open-questions.md) with the next free `Q` number, and the stage file links to them.
- Each stage file has a `.summary.md` twin (dual-docs skill). Keep them in sync and bump `Status: Draft vX.Y` in both.

## 2. Stage table

| Stage | Title | Status | Version | Depends on | Work items | File |
|-------|-------|--------|---------|------------|------------|------|
| A | v1 proof of concept | done | v1 | — | `work/01-airlock-v1-poc` | — |
| B | Auth providers (LDAP, OIDC, provisioning/SCIM; SAML dropped) | **done** | **v2** | — | `work/02-auth-mockups` ✅, `work/03-auth-ldap-requests` ✅, `work/04-auth-oidc` ✅, `work/05-auth-provisioning` ✅ | [B-auth-providers.md](B-auth-providers.md) |
| C | Image catalogue: registries, tags, auto-detection, UI | **done** | **v3** | — (D's scope merged in) | `work/06-registry-client` ✅, `work/07-tag-discovery` ✅, `work/08-catalogue-ui` ✅ | [C-image-catalogue.md](C-image-catalogue.md) |
| D | *Image catalogue frontend* | **merged into C** | — | — | — | see [C](C-image-catalogue.md) |
| E | Kubernetes runtime and storage drivers; DinD removed; kind for dev | **in-progress** (`stage-e` merged into `main`) | **v4** | — | `work/09-kind-bootstrap`, `work/10-kind-conversion`, `work/11-kind-stabilize` | [E-kubernetes.md](E-kubernetes.md) |
| F | Users and roles UI at scale | planned | — | B (access requests, provider column) | — | [F-users-roles-ui.md](F-users-roles-ui.md) |
| G | Admin operations: live sessions, maintenance mode, broadcast | planned | — | F mockups (shared admin layout) | — | [G-admin-operations.md](G-admin-operations.md) |
| H | SFTP/SCP to home (Q32) | planned | — | E | — | [H-sftp.md](H-sftp.md) |
| X | Research: workspace virtualization (VM isolation) | research | — | E | — | [X-workspace-virtualization.md](X-workspace-virtualization.md) |

D was merged into C on the human's request (2026-11-28): the frontend changes depend on the backend data model (registry key + path, tag rules), so they are designed (mockups first) and implemented together.

## 3. Dependencies

```mermaid
flowchart LR
  A[A · v1 PoC ✅] --> B[B · Auth providers<br/>v2 ✅]
  A --> C[C · Image catalogue<br/>incl. former D · v3 ✅]
  A --> E[E · Kubernetes]
  B --> F[F · Users & roles UI]
  F -.->|admin layout| G[G · Admin operations]
  E --> H[H · SFTP]
  E --> X[X · Virtualization research]
```

Solid arrows are hard dependencies. The dotted arrow means G should reuse the admin layout that F's mockups establish; G can still start first if F's mockups are approved early.

## 4. Things that apply to every stage

- Read [AGENTS.md](../../AGENTS.md) and the design docs before starting. The design docs remain the source of truth; a stage file is a scope statement, not a design.
- UI changes start with a mockup round (Web Designer or CLI Designer role, `mockup-rounds` skill) before implementation.
- Dependency policy (Arch §10.2) applies: standard library first; any new dependency must be justified, vendored and listed in the architecture doc.
- Every stage ends with `make test` and `make e2e` passing, plus new E2E checks for the stage's main flows.

## 5. Stage file template

Each stage file uses these sections: **Goal**, **Why**, **In scope**, **Out of scope**, **Dependencies**, **Mockups / research needed**, **Open questions**, **Acceptance criteria**, **Candidate work items**.
