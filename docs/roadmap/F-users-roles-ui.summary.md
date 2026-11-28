# Stage F — Users and roles UI (the short version)

> Status: **Draft v0.1** · Human edition · Planned · Full version: [F-users-roles-ui.md](F-users-roles-ui.md)

## The problem
- v1 admin UI: one long list, no search. Fine for alice and bob, less fine for 100 people with creative usernames.
- Per-user quotas live in the global Quotas tab. With 100 users, that's a scavenger hunt.

## What you get (after mockups)
- **Search + filters:** name, email, role, provider, disabled, running sessions, "nearly full home".
- **Click a user → detail view:** provider, roles, home usage vs quota, sessions (with *Stop*), recent logins, key count and last use (not the keys themselves, Q27 still stands), audit trail.
- **Change one user's quota from their page**, with a "this value comes from: default / role / override / config 🔒" hint.
- **Access requests** from stage B show up here.
- Quotas tab keeps defaults + role overrides + "who has overrides".

```mermaid
flowchart LR
  L[Users list<br/>search · filters · paging] -->|click| D[User detail]
  D --> Q[Quota override]
  D --> S[Sessions · Stop]
  D --> A[Audit trail]
  R[Access requests] -->|approve| L
```

## Not in F
- Live session overview for everyone (that's G), home expansion requests (Q9), group → role mapping.

## Things you need to decide / look at
- Bulk actions (assign role, disable many): want them? The mockups will ask you anyway.
- F waits for B, because access requests and providers need to exist first.
