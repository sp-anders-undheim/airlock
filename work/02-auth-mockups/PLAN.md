# PLAN — 02-auth-mockups

> Written before any mockup work. Author: Web Designer (role adopted by the main agent) · Date: 2026-11-28

## Goal

First work item of roadmap stage **B (v2, auth providers)**: run the web mockup rounds for every screen B adds or changes, until the human approves a variant. Output: `mockups/web/auth/APPROVED.md`, which the LDAP and OIDC implementation work items build on.

## Context read

- `docs/roadmap/B-auth-providers.md` v0.2 (scope B1–B6, decisions Q35–Q39 taken by the human on 2026-11-28)
- `docs/02-ux-flows.md` §2.1 (SSH login), §2.8 (SSH keys, fresh-login modal), §3 (web chrome), §3.1 (login), §5 (admin)
- `docs/03-architecture.md` §3, §3.1 (providers, step-up marker for web key adds)
- `docs/04-open-questions.md` v0.8 (Q2, Q3, Q27, Q35–Q39)
- `mockups/web/user-main/APPROVED.md` (approved visual style: Nord default, header, avatar menu, toasts)
- Current implementation: `internal/webgw/static/login.html`, `internal/webgw/static/js/admin.js` (admin sections: Users & roles, Login & keys, Image catalogue, Quotas, Statistics, Session policy, MOTD, Audit log)
- `work/01-airlock-v1-poc/HANDOVER.md`

## Decisions that shape the mockups (from the human, 2026-11-28)

- One external provider at a time: `static` + `ldap` **or** `static` + `oidc` (Q39). The login page has exactly two modes, LDAP mode and OIDC mode; there is never more than one SSO button.
- Usernames are globally unique; one provider per account; no linking (Q39).
- Access requests: in-app badge + audit only, default role `user` pre-selected, 30-day expiry, one open request per (provider, username), re-request 7 days after a rejection (Q37).
- UIDs from Airlock's sequence (Q38): no UID field in the admin UI.
- Number of variants in round 01: **2** (human).

## Scope

- [ ] Round 01 in `mockups/web/auth/round-01/` with 2 variants (`variant-a.html`, `variant-b.html`), `index.html`, `README.md`, `FEEDBACK.md`, screenshots
- States per variant:
  - Login in LDAP mode and OIDC mode; errors: wrong credentials, disabled Airlock account, directory/IdP unreachable, OIDC callback error (expired/state mismatch)
  - Request access (form), request sent, request still pending, request rejected, request expired
  - OIDC fresh-login step-up before adding an SSH key (and the return/confirmed state)
  - Admin: access requests (pending list + nav badge), approve dialog, reject dialog, empty list, pre-create external user, Users table with provider column, read-only provider card
- SSH message texts (no TUI round), written in the round README
- Iterate rounds on feedback; write `APPROVED.md`; update `docs/02-ux-flows.md` (+ summary) if the approval changes the documented UX

## Out of scope

- Any production code (stage B implementation is the next work items)
- The full users UI at scale (stage F), All settings… page design (separate round, see user-main APPROVED)
- SAML screens

## Approach / steps

1. Update stage B docs with the human's decisions (B file, roadmap index, open questions, Arch §3) — done in the plan commit.
2. Build variant A and B as self-contained HTML (Nord style from user-main), every state reachable through the yellow *Mockup state* pill and URL hash.
3. Gallery `index.html`, `README.md` from the template (brief, variants, SSH texts, open questions), `FEEDBACK.md`.
4. Self-check: screenshots at 1440×900 (+1024×768 for login and admin list) into `round-01/screenshots/`.
5. Present to the human; process feedback in later rounds; approval.

## Test strategy

- Mockups are non-functional: no unit tests. Self-check by screenshots in the browser tool (or headless Chromium if the browser tool is unavailable).
- No Tester run.

## Risks

- OIDC step-up: popup vs full redirect is a real UX/technical trade-off (popup blockers vs losing page state). Both variants explore one each.
- Error messages must not leak account existence (wrong password vs unknown user stay indistinguishable).

## Open questions / decisions needed

- Raised inside the round README for the human (e.g. disabled-directory-account wording, reject note to the user, how prominent break-glass login is in OIDC mode). New Q numbers only if they survive approval.
