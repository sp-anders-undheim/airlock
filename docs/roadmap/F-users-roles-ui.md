# Stage F — Users and roles UI at scale

> Status: **Draft v0.1** · Stage status: **planned** · Index: [README.md](README.md)

## Goal

Redesign the admin *Users & roles* and *Quotas* areas so they work with **100+ users**: search and filters, a **user detail view** (usage, quotas, sessions, logins, provider), and **per-user quota changes** from that view instead of the global Quotas tab.

## Why

- The v1 admin UI was built without mockups ("working over pretty") and lists every user on one page.
- The overview expects about 40 Airlock users, but the old jump hosts had ~160 accounts; F designs for **100+** to leave headroom, especially once directory users can request access (B).
- Per-user quota overrides (`quota.user.<user>.<f>`) are only reachable through the global Quotas tab today, which won't scale.

## Current state (v1)

- Admin pages in `internal/webgw/static/admin.html` and `js/admin.js`: users & roles, login & keys, catalogue, quotas, statistics, policy, MOTD, audit log; locked/shadowed values shown.
- Quota resolution: user override > most generous role override > default (`internal/core/settings`).
- No user detail view, no search, no paging.

## In scope

- **Mockup rounds first** (Web Designer role) answering:
  - How does the list look with 100 users? Search (username, display name, email), filters (role, provider, disabled, has running sessions, near quota), sorting, paging or virtual scrolling.
  - A **user detail view** (click a user): profile and provider, roles, status, home usage vs quota, running and ended sessions (with admin *Stop*), recent logins, SSH key *count and last use* (no key contents, Q27), recent audit events.
  - **Per-user quota overrides** edited in the user view, showing where the effective value comes from (default, role, user override, config lock). The Quotas tab keeps defaults and role overrides, plus a list of users with overrides.
  - Pending **access requests** from B, integrated into the users area.
  - Bulk actions (assign role, disable) — in or out, decided in the mockups.
- The API: paged and filtered user listing, a user detail endpoint aggregating usage, sessions and logins.
- Implementation of the approved mockups.

## Out of scope

- Live session overview across all users (stage G).
- Home expansion request flow (Q9) — could be added later to the user view.
- Group → role mapping (backlog).
- Viewing or revoking a user's SSH keys (Q27 says admins can't).

## Dependencies

- **B**: access requests and the provider column must exist (or be mocked consistently).
- G should reuse F's admin layout (dotted dependency in the index).

## Mockups / research needed

- Web mockup rounds: users list at 100+, user detail, quota editing, access requests.

## Open questions

- Q9 (home expansion requests) may fit in the user view; not decided here.
- New questions from the mockup rounds get Q numbers then.

## Acceptance criteria

- With 150 seeded users, the list loads fast, search and filters work, and the user detail view shows usage, quotas, sessions and logins.
- An admin changes one user's home quota from the detail view; the effective value and its source are shown; config-locked values stay locked.
- Access requests from B can be approved from the users area.
- `make test` and `make e2e` pass.

## Candidate work items

1. Web mockup rounds for the admin users area.
2. API (paging, filters, user detail) + implementation of the approved mockups.
