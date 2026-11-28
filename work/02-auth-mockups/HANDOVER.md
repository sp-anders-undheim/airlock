# HANDOVER — 02-auth-mockups

> Audience: the next AI agent, assumed to have **zero context**. Be complete and precise. No jokes required.

## TL;DR

Roadmap stage **B (auth providers) started as v2** on 2026-11-28. The human decided Q35–Q39 and asked for **mockups first** with **2 variants**. Round 01 of `mockups/web/auth/` offered variant A "Classic card" and variant B "Split screen + inbox"; the human chose **A**. Round 02 (`mockups/web/auth/round-02/auth.html`) is A with the human's feedback applied (no "break-glass" wording, no SSH info on the login page, much less text) and was **approved** on 2026-11-28 ("This is perfect, I approve"). `mockups/web/auth/APPROVED.md` is the implementation reference. **This work item is done.** No production code was written. Next: the implementation, started from `work/03-auth-ldap-requests/PROMPT.md`.

## Current state

See [STATUS.md](STATUS.md). Round 01 complete, feedback recorded in `round-01/FEEDBACK.md`. Round 02 complete (one file, 34 screenshots) and approved without tweaks. The 5 open questions were accepted with their proposed defaults and recorded as decided **Q44**.

## What was built

| Path | Purpose |
|------|---------|
| `mockups/web/auth/round-01/variant-a.html` | Variant A: centred-card login (one form for AD + local; OIDC mode folds break-glass), separate admin *Access requests* page with dialogs, popup step-up |
| `mockups/web/auth/round-01/variant-b.html` | Variant B: split-screen login (AD/Local tabs; OIDC shows SSO + local form), request stepper, request inbox on *Users & roles* with one-click approve, add-user drawer with AD lookup, full-redirect step-up with countdown |
| `mockups/web/auth/round-01/index.html` | Gallery with state links and iframe previews |
| `mockups/web/auth/round-01/README.md` | Brief, variants table, **SSH message texts**, open questions 1–5 for the human |
| `mockups/web/auth/round-01/FEEDBACK.md` | Empty feedback template incl. the open questions |
| `mockups/web/auth/round-01/screenshots/` | `variant-<x>-<state>[-oidc][-1024].png`, `index.png` |
| `mockups/web/auth/round-02/auth.html` | **Current candidate**: round-01 variant A with the text feedback applied (same states and hash mechanics) |
| `mockups/web/auth/round-02/README.md` | What changed and why, exact new texts, trimmed SSH texts, open questions with defaults |
| `mockups/web/auth/round-02/index.html`, `FEEDBACK.md`, `screenshots/` | Gallery, empty feedback template, `auth-<state>[-oidc][-1024].png` |

Mockup mechanics: URL hash = state; append `@oidc` for OIDC mode (default LDAP mode). The yellow *Mockup state* pill (bottom-left, hover) lists the states and the two modes. States: `login`, `login-local`, `login-wrong`, `login-disabled`, `login-down`, `login-oidcerr`, `login-conflict`, `request`, `request-sent`, `request-pending`, `request-rejected`, `request-expired`, `stepup`, `stepup-wait` (A only), `stepup-done`, `admin-requests`, `admin-approve`, `admin-reject`, `admin-requests-empty`, `admin-users`, `admin-precreate`, `admin-provider`.

## How to run / test

```bash
xdg-open mockups/web/auth/round-01/index.html
# Screenshots were made with Playwright's bundled headless shell (no Node/Python Playwright needed):
CH=$(ls -d ~/.cache/ms-playwright/chromium_headless_shell-*/*/chrome-headless-shell | head -1)
timeout 30 $CH --headless --no-sandbox --disable-gpu --hide-scrollbars --window-size=1440,900 \
  --virtual-time-budget=1500 --screenshot=out.png "file://$PWD/mockups/web/auth/round-01/variant-a.html#login@oidc"
```

## Decisions made

Decided by the **human** on 2026-11-28 (recorded in `docs/04-open-questions.md` *Decided* and `docs/roadmap/B-auth-providers.md` §Decisions):

- **Q35:** vendor `github.com/go-ldap/ldap/v3` (+ `go-asn1-ber`, `Azure/go-ntlmssp`, `google/uuid`); justify each in Arch §10.2 when vendoring.
- **Q36:** Samba AD DC + Keycloak behind compose profile `auth-sim`; in-process fakes for unit tests.
- **Q37:** in-app notification (admin nav badge + audit) only; **email/SNMP later** (backlog). Default role `user` pre-selected on approval. Pending requests expire after 30 days. One open request per (provider, username); re-request 7 days after rejection.
- **Q38:** UIDs always from `user_uid_seq`; directory `uidNumber` is a later opt-in (backlog).
- **Q39:** usernames globally unique, one provider per account, other providers rejected and audited (`auth.provider_mismatch`). **Only `static` + at most ONE external provider (`ldap` or `oidc`) per deployment** (human clarified: "static_plus_one"); config with both is an error; no linking. Consequence: E2E auth checks run twice (LDAP config, OIDC config).
- **Process:** mockup round first, no code until a variant is approved; 2 variants.

Designer decisions in round 01 (open to feedback):
- SSH messages use `ssh.BannerError` (present in vendored `x/crypto`, `vendor/golang.org/x/crypto/ssh/server.go`); wrong password / unknown user print nothing extra (no account enumeration).
- Step-up window shown as 5 minutes (Arch §3.1 only says "short-lived").

Human feedback on round 01 (2026-11-28): variant A chosen; don't call local accounts "break-glass" in the UI (UI label: "Local account" / "Local"); no SSH key information on the login screen; remove unnecessary text (examples in `round-01/FEEDBACK.md`). Applied in round 02: errors are one line with no sub-text and no ref codes (details belong in the audit log); no explanatory lead paragraphs in the admin pages. Keep this minimal-text style in the implementation.

## Design changes

- `docs/roadmap/B-auth-providers.md` (+ summary) v0.1 → v0.2: stage in progress (v2); B1 rewritten from "provider chain" to "static + one external provider"; Q35–Q39 decisions; B4 details; B5 simulator decided and E2E runs per mode; dependency note; acceptance criteria (both-providers config rejected; static can't be logged into via external); work items list.
- `docs/roadmap/README.md` (+ summary) v0.1 → v0.2: B = in-progress, v2, work item `work/02-auth-mockups`.
- `docs/04-open-questions.md` (+ summary) v0.7 → v0.8: Q35–Q39 moved to *Decided*; backlog: access-request email/SNMP notifications, directory UID opt-in.
- `docs/03-architecture.md` (+ summary) v0.5 → v0.6: §3 "several providers can be chained" → static + at most one external provider.
- At approval: `docs/02-ux-flows.md` (+ summary) v0.6 → v0.7 (§2.1 SSH login per provider + SSH texts, §2.8 step-up per provider, §3.1 web login + request access, §5 admin: Users & roles provider column/add external user, Access requests, Login & keys provider view); `docs/04-open-questions.md` (+ summary) v0.8 → v0.9 (Q44); `docs/roadmap/B-auth-providers.md` (+ summary) v0.2 → v0.3 and `docs/roadmap/README.md` (+ summary) (work items 03/04).

## Plan changes

- None

## Known issues / gotchas

- `config/airlock.jsonc` had an **uncommitted change by the human** (`registry.allow` + `docker.io/`) when this item started. It was deliberately left unstaged; don't commit it as part of this item.
- The *All settings…* page is still not designed (user-main APPROVED); the step-up states use a placeholder SSH keys panel labelled as such.
- Variant B's *Test lookup* / *Test discovery* button on Login & keys is a new idea, labelled as an exploration in the mockup.

## Next steps
1. Implementation of stage B: follow `work/03-auth-ldap-requests/PROMPT.md` (work item 03: provider set + LDAP + access requests + `auth-sim` + E2E; then work item 04: OIDC + step-up + SAML research note).
2. `mockups/web/auth/APPROVED.md` lists states that were not mocked up (rejected/expired/approved tabs, edit external user); design them in the same minimal style.

## References

- Design docs: `docs/roadmap/B-auth-providers.md`, `docs/02-ux-flows.md` §2.1/§2.8/§3/§5, `docs/03-architecture.md` §3/§3.1, `docs/04-open-questions.md` Q2, Q3, Q27, Q35–Q39
- Mockups: `mockups/web/user-main/APPROVED.md` (style), `mockups/web/auth/round-01/`
- Related work items: `work/01-airlock-v1-poc` (v1, static provider, current login/admin implementation)
