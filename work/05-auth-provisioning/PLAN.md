# PLAN — 05-auth-provisioning

> Written before coding. Author: Implementer (planning with the human) · Date: 2026-11-28 · Approval: **approved by the human 2026-11-28** (chat; D1–D4 below)

## Goal

Make external accounts manageable at enterprise scale without an admin approving every person: **auto-provisioning** of valid LDAP/OIDC users (all, or by ordered rules that also assign roles), a switch to **turn access requests off**, a **SCIM 2.0** service provider (Users + Groups → roles) so the IdP drives joiners/movers/leavers, an **LDAP directory sync** that disables leavers, a **username mapping** for UPN-style names, **OIDC RP-initiated logout**, and the hygiene fixes from the 03/04 test reports. Extends roadmap stage B (see "Decisions needed" D1).

## Context read

- `work/03-auth-ldap-requests/HANDOVER.md`, `TEST-REPORT.md` (provider set, access requests, Tester suggestions); `work/04-auth-oidc/HANDOVER.md`, `TEST-REPORT.md`, `SAML-RESEARCH.md`.
- `docs/roadmap/B-auth-providers.md` (B1–B6), `docs/roadmap/F-users-roles-ui.md`, `docs/03-architecture.md` §1/§3/§8/§9, `docs/04-open-questions.md` (Q7, Q27, Q37, Q39, Q44, backlog: group → role mapping, directory sync, SAML).
- Code: `internal/core/auth/{set,ldap,oidc,auth}.go`, `internal/core/app/{login,oidc,access,admin}.go`, `internal/core/settings/settings.go`, `internal/webgw/server.go`.

## Decisions already taken with the human (2026-11-28, chat)

| # | Topic | Decision |
|---|-------|----------|
| H1 | Work item | New item `05-auth-provisioning` (04 stays done) |
| H2 | Auto-allow switch | A **setting** (`auth.auto_provision`), UI-editable, config-lockable (Q7), hot reload; default `off` |
| H3 | Auto-allow model | `off` / `all` / `rules`: an **ordered rule list**, first match wins, each rule carries its **roles** |
| H4 | Rule types | Enterprise coverage. LDAP: **group DN (nested)**, **extra LDAP filter**, **OU/subtree**. OIDC: **claim + allowed values** (string or array claims; covers `groups` and `roles`), **e-mail domain** |
| H5 | When rules apply | **At account creation only**; afterwards admins (or SCIM) manage roles/disabling |
| H6 | Rules location | A setting too (UI-editable, config-lockable) |
| H7 | Default roles (mode `all`) | `user` |
| H8 | Deleted users with auto-allow on | Re-created on next sign-in (to block, disable instead) |
| H9 | Pending requests when auto-allow turns on | Approved automatically on the person's next sign-in |
| H10 | Access requests | New setting `auth.access_requests` (on/off, default on). Off → *You don't have access to Airlock.* without a request button; SSH banner without URL |
| H11 | SCIM scope | **Users + Groups**; mapping *SCIM group → Airlock roles* |
| H12 | SCIM `active=false` | Disable + end web logins + **end running sessions** (home kept) |
| H13 | SCIM `DELETE` | **Soft**: disable, mark deprovisioned; an admin deletes account + home later |
| H14 | Admin edits of SCIM users | Name, e-mail, active are *Managed by SCIM* (locked); roles editable unless set by group mapping; admins can still disable |
| H15 | Unknown users with SCIM on | The auto-allow and access-request settings decide (SCIM does not change that) |
| H16 | Extras in scope | LDAP directory sync; clear message for invalid directory usernames; hygiene fixes; OIDC RP-initiated logout |
| H17 | Extras to backlog | Ending sessions on a **manual** admin disable; web login brute-force throttling; access request e-mails |
| H18 | SAML | **Dropped**: SAML-only IdPs go through an OIDC broker (B6 recommendation confirmed) |

## Scope

### P1 Auto-provisioning and the access-request switch

- [ ] Settings (new `json` kind in `internal/core/settings` with a per-key validator; group `auth`):
  - `auth.auto_provision`: `{"mode": "off"|"all"|"rules", "roles": ["user"], "rules": [Rule…]}` (default `{"mode":"off"}`).
  - `auth.access_requests`: bool (default `true`).
- [ ] Rule shape (validated; unknown types and empty values rejected; ≤ 50 rules; roles must exist at evaluation time, missing roles are skipped and audited):
  - `{"name": "NetOps admins", "ldap_group": "CN=Airlock Admins,OU=Groups,DC=corp,…", "roles": ["admin","user"]}`: membership incl. nesting (AD: `memberOf:1.2.840.113556.1.4.1941:=`; non-AD: direct `memberOf`/`member`).
  - `{"ldap_filter": "(employeeType=FTE)", "roles": […]}`: evaluated as a base-object search on the user's DN with the service account.
  - `{"ldap_ou": "OU=Network,OU=Staff,DC=corp,…", "roles": […]}`: the user's DN is under the OU (parsed DN comparison, case-insensitive).
  - `{"claim": "groups", "values": ["<id-or-name>", …], "roles": […]}`: an ID-token claim (string or array) contains any value; Entra **group overage** (`_claim_names.groups`) counts as no match and is audited (`reason: groups_overage`).
  - `{"email_domain": "corp.example", "roles": […]}`: the `email` claim / `mail` attribute ends in `@domain`; for OIDC only when `email_verified` is not `false`.
  - A rule of the other provider's type is ignored (and flagged in the admin view).
- [ ] Flow (both `WebLogin`/`AuthPassword` for LDAP and `OIDCCallback`): on `ErrNoAccount` → evaluate → match ⇒ create the account (`managed_by='ui'`, `source: auto_provision`, rule name in the audit), settle a pending request (`access.approved`, `source: auto_provision`), continue as a normal login (web session / SSH login). No match ⇒ request session if `auth.access_requests` is on, otherwise `no_access` (web text and SSH banner without URL). LDAP SSH password logins also auto-provision.
- [ ] Rule inputs: the LDAP provider returns the user's DN and (only when rules need it) group/filter results; OIDC keeps the verified claims of the ID token in `ExternalIdentity.Claims` (in memory only, never stored).
- [ ] With `auth.access_requests` off: `/v1/access/me` POST refused; the request page shows the no-access state; pending requests stay visible to admins (they can still approve/reject).

### P2 SCIM 2.0 service provider (Core, standard library)

- [ ] Config (bootstrap-only, `auth` section): `auth.scim: {"token_file": "/secrets/scim_token"}`. Requires an external provider; SCIM accounts belong to it. Token file read on every request (rotation), compared in constant time; `gen-secrets` creates `scim_token`.
- [ ] Web gateway relays `/scim/v2/*` to the Core (`/v1/scim/*`), passing `Authorization` through unchanged; no cookies, body ≤ 1 MiB, never logs the header. Core answers 404 when SCIM isn't configured.
- [ ] Endpoints (RFC 7643/7644, `application/scim+json`): `ServiceProviderConfig`, `Schemas`, `ResourceTypes`; `Users` (GET list with `filter` (`eq`, `and`/`or`, `pr`; attributes `userName`, `externalId`, `id`, `emails.value`, `active`), `startIndex`/`count` paging; GET by id; POST; PUT; PATCH (`add`/`replace`/`remove`, with and without `path`, value-path filters for `emails[type eq "work"]`); DELETE); `Groups` (GET/filter by `displayName`/`externalId`, POST, PUT, PATCH members add/remove/replace, DELETE). Errors in SCIM error format (`uniqueness`, `invalidFilter`, `invalidValue`, `mutability`, `noTarget`).
- [ ] Entra/Okta quirks: case-insensitive `op` (`Replace`), booleans as strings (`"False"`), `active` without path in a `replace` value object, member removal as `remove` with `members[value eq "…"]`, `excludedAttributes=members`.
- [ ] Mapping: `userName` → Airlock username via the **username mapping** (P4); `name.formatted`/`displayName` → display name; primary/work e-mail → e-mail; `active`; `externalId` stored. SCIM `id` = a UUID per account (`users.scim_id`).
- [ ] Existing account with the same username and provider (e.g. approved earlier) → returned by `filter=userName eq` and **adopted** on PATCH/PUT (becomes `managed_by='scim'`). Static accounts and accounts of another provider are never visible; POST for their names → 409 `uniqueness` (Q39).
- [ ] `active=false` → disable, end web sessions, **end running sessions** (reason `deprovisioned`), audit `user.deactivated` (`source: scim`); `active=true` → re-enable (only accounts disabled by SCIM/sync, see `disabled_by`). DELETE → soft: disabled, `deprovisioned_at` set, SCIM link cleared (GET → 404); a later POST of the same userName re-activates the account (home kept). Admin UI: tag *Deprovisioned*, *Delete* removes account + home as today.
- [ ] Groups: stored (`scim_groups`, `scim_group_members`). Setting `scim.group_roles`: `[{"group": "<displayName or externalId>", "roles": [...]}]` (json kind). A SCIM user who is in at least one mapped group gets exactly the union of the mapped roles (recomputed on every group/member change and mapping change; roles then locked in the UI with *Set by SCIM group*); otherwise roles stay admin-managed (new SCIM users start with the `auth.auto_provision` default roles, `user`).
- [ ] Audit: `scim.user.created|updated|deactivated|reactivated|deprovisioned`, `scim.group.created|updated|deleted`, `scim.auth_failure` (no token values), `user.roles_changed` (`source: scim_group`).

### P3 LDAP directory sync

- [ ] Setting `auth.ldap_sync.interval` (duration, default `15m`, `0` = off; only meaningful in LDAP mode).
- [ ] The reconciler searches the directory for all `ldap` accounts (chunked OR filters of the configured username filter, service account). Entry gone → disable (`reason: directory_missing`); AD `userAccountControl` disabled → disable (`directory_disabled`). Disabling ends web sessions and running sessions (same helper as SCIM). Display name / e-mail refreshed.
- [ ] Re-enable when the entry is active again, **only** for accounts disabled by the sync (`users.disabled_by='directory'`); admin disables are never undone.
- [ ] Safety: any search error or unreachable directory → no changes; a run that would disable more than `max(5, 10 %)` of LDAP accounts is refused and audited (`auth.ldap_sync.guard`) and shown in the admin view.
- [ ] Audit `user.deactivated`/`user.reactivated` (`source: directory_sync`), `auth.ldap_sync.run` summary (counts, ms).

### P4 Username mapping and invalid usernames

- [ ] Config per provider: `auth.ldap.username_mapping` / `auth.oidc.username_mapping`: `{"strip_domains": ["corp.example"]}` (domains must match exactly; a name with an unlisted domain is invalid). Applied to the LDAP username attribute, the OIDC username claim and the SCIM `userName` (so SCIM and sign-in agree on the name).
- [ ] A person the provider authenticated but whose (mapped) name is not a valid Airlock username gets a clear text instead of *Wrong username or password.*: web *Your <provider> username “X” can't be used in Airlock. Ask an administrator.*, SSH banner *Airlock: your <provider> username can't be used here. Ask an administrator.*; audit reason `invalid_username` (unchanged). Only after a successful authentication (no enumeration).
- [ ] Admin docs: the username rule and the mapping.

### P5 OIDC RP-initiated logout

- [ ] Config `auth.oidc.idp_logout: true` (default false) and `post_logout_redirect_url` (default `<web_url>/login`). The Core keeps the raw ID token of a web session (`web_sessions.id_token_hint`, Core DB only, deleted with the session). *Sign out* of an OIDC session → the gateway redirects to the discovery `end_session_endpoint` with `id_token_hint`, `client_id`, `post_logout_redirect_uri` and `state`; without an `end_session_endpoint` → local sign-out only. *Sign out everywhere* stays local.
- [ ] Keycloak seed: `post.logout.redirect.uris` for the client.

### P6 Hygiene (from the 03/04 test reports)

- [ ] Client-cancelled requests: status 499, logged at WARN, not *internal error*; `provider_unavailable` logged at WARN.
- [ ] Audit `login.failure` truncates the raw login to 256 characters.
- [ ] E2E removes its `/tmp/airlock-e2e-*` directory; the LDAP E2E uses a random directory user instead of `dave.olsen`.
- [ ] Keycloak H2 robustness: E2E re-runs `keycloak-seed` after restarting Keycloak (T1 F2 follow-up).

### P7 UI (admin + user)

- [ ] Admin *Login & keys* → new **Provisioning** panel: auto-allow mode, ordered rule editor (type, value, roles, up/down, delete), access-requests switch, SCIM status (endpoint URL, token file, last request, user/group counts, group → roles mapping editor), LDAP sync status (interval, last run, result, guard trips, *Run now*). Locked values shown as *Managed by config* as elsewhere.
- [ ] *Users & roles*: tags *SCIM*, *Deprovisioned*, *Disabled by directory*; edit modal locks SCIM-managed fields and group-set roles with an explanatory hint.
- [ ] Login/request page: no-access state without request button; invalid-username text.
- [ ] Design: see D3.

### P8 Data model

- [ ] Migration `0004_provisioning.sql`: `users.scim_id UUID UNIQUE`, `users.external_id`, `users.disabled_by` (`admin`|`scim`|`directory`|NULL), `users.deprovisioned_at`, `managed_by` value `scim`; `scim_groups (id UUID, display_name UNIQUE, external_id, created_at, updated_at)`, `scim_group_members (group_id, user_id)`; `web_sessions.id_token_hint`; `ldap_sync_runs` (last runs for the admin view, trimmed to 50).

### P9 Tests

- [ ] Unit: settings validation (json kind, rules, group_roles); rule evaluation (pure functions per type, overage); LDAP group/filter/OU checks against the fake LDAP server (nested membership via the matching-rule OID); SCIM filter parser, PATCH engine (incl. Entra quirks), resource rendering, error format; username mapping; directory-sync diff + guard (pure); RP logout URL building.
- [ ] E2E LDAP mode (Samba): auto-provision `all`; group rule with a nested group → `admin`; filter rule; OU rule; no match + requests off → no-access text and banner; invalid username text; directory sync: AD-disabled user loses SSH key login and running session, re-enabled after directory re-enable; requests still work when on.
- [ ] E2E OIDC mode (Keycloak with a `groups` claim mapper + seeded groups): claim rule → roles; e-mail domain rule; SCIM (scripted Entra-style client): create user → SSO login works without a request; group → roles; member removal → role removed; `active=false` → web session gone, SSH key refused, running session ended; reactivate; DELETE → GET 404, account *Deprovisioned*; bad/missing token → 401; adoption of an existing approved account; static name → 409; RP logout redirects to Keycloak's end-session endpoint and back.
- [ ] Default stack: unchanged 12 checks.

### P10 Docs

- [ ] `docs/03-architecture.md` (+ summary): §3 provisioning (auto rules, SCIM, directory sync, username mapping, RP logout), §8 new audit events, §9 new settings and `auth.scim`; §10.2 no new dependencies, SAML row → dropped.
- [ ] `docs/02-ux-flows.md` (+ summary): §2.1 banners (no access without requests, invalid username), §3.1 login/request states, admin provisioning.
- [ ] `docs/04-open-questions.md` (+ summary): new decided rows Q45 (auto-provisioning), Q46 (SCIM), Q47 (directory sync), SAML decided (dropped); backlog: manual-disable ends sessions, web brute-force throttling, rules re-evaluated on every login, group → role mapping for LDAP/OIDC on every login.
- [ ] `docs/roadmap/B-auth-providers.md` + README (+ summaries): see D1.
- [ ] `README.md`: provisioning section, SCIM setup for Entra ID / Okta / PingOne (endpoint, token, attribute mappings), LDAP sync; `config/*.jsonc` examples; HANDOVER/STATUS/SUMMARY.

## Out of scope

- Ending sessions on a manual admin disable; web login brute-force throttling; access request e-mails (H17, backlog).
- Re-evaluating auto-allow rules or group → role mapping on every sign-in for LDAP/OIDC (H5; backlog).
- SCIM for static accounts; SCIM bulk operations (`/Bulk`), `/Me`, sorting, ETags (advertised as unsupported in `ServiceProviderConfig`); SCIM as a client (pushing to other systems).
- SAML (dropped, H18); device-code flow and SSH certificates (Q2b/c).
- Stage F's large-scale users UI (search/paging): only tags and locked fields are added here.

## Approach / steps

1. Migration 0004, settings `json` kind + validators, config (`auth.scim`, `username_mapping`, `idp_logout`), gen-secrets.
2. Rule engine (pure) + LDAP rule inputs (DN, group/filter/OU checks) + OIDC claims; auto-provision path in LDAP/OIDC logins; access-request switch.
3. Shared `deactivate(user, source)` helper (disable, end web sessions, end running sessions, audit).
4. SCIM package `internal/core/scim` (filter parser, PATCH engine, resources) + Core routes + gateway relay.
5. Directory sync in the reconciler + admin status endpoint.
6. Username mapping + invalid-username messages; RP logout; hygiene fixes.
7. UI (after D3), Keycloak/Samba seed changes, E2E checks (`provisioning_checks.py`, `scim_checks.py`).
8. Unit tests green → Tester (default, LDAP, OIDC suites + security probes for SCIM) → fixes → docs, HANDOVER, SUMMARY.

## Test strategy

- Unit (Implementer, `make test`): see P9.
- Delegated to Tester: `make e2e` on the default stack, in LDAP mode and in OIDC mode; SCIM security probes (token handling, cross-provider names, oversized/malformed bodies, filter injection, gateway never logs the token); UI checks of the new admin panel and states.

## Risks

- **SCIM client variance:** Entra, Okta and Ping each bend RFC 7644 differently; covered by a quirk list and Entra-style E2E requests, but a real tenant test is not possible here (documented as such).
- **Auto-provision widens access:** a too-broad `all` with a broad LDAP `base_dn` lets everyone in; the admin panel warns when mode is `all`, and every auto-created account is audited with the matching rule.
- **Directory sync mass-disable** on a misconfigured `base_dn`: the guard refuses large runs.
- **Group overage (Entra):** users in > 200 groups don't match `groups` claim rules; documented, `roles` claim (app roles) recommended.
- **Sync load:** chunked searches; 15 min default; one search per chunk of 50 accounts.
- Scope is large (≈ the size of 03); split into commits per step above.

## Decisions D1–D4 (human, 2026-11-28, at plan approval)

- **D1 — Roadmap placement:** extend **stage B** with B7 Provisioning (auto-allow, requests switch, SCIM), B8 Directory sync, B9 Username mapping + RP logout; stage B back to `in-progress` (v2).
- **D2 — Username mapping:** add `username_mapping.strip_domains` (P4).
- **D3 — UI design:** **no mockup round**; build in the approved minimal style and show screenshots at the end.
- **D4 — Directory sync defaults:** interval `15m`, guard `max(5, 10 %)`.
