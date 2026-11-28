# Stage G — Admin operations

> Status: **Draft v0.1** · Stage status: **planned** · Index: [README.md](README.md)

## Goal

Give admins the day-to-day operational tools listed as "later" in UX §5: a **live session overview** with stop/kill, **maintenance mode**, and **broadcast messages**.

## Why

- v1 has only a simple admin *Stop* and a static MOTD. Running a patch window or chasing a runaway session needs more.
- These are the backlog items in `04-open-questions.md` ("Admin: live session overview with kill support, … MOTD and broadcast, maintenance mode").

## In scope

- **Live session overview:** all non-ended sessions across users, with user, image and tag (and "newer available"), state (attached/detached, channel, client IP), age, idle time, CPU/memory use where the runtime reports it. Filters and search. Actions: stop (ends with reason `admin`), stop many (e.g. everyone on a deprecated tag).
- **Maintenance mode:** an admin switch (and a config key) that blocks new sessions and recreates for non-admins, shows a banner in both UIs and the SSH intro, and optionally ends all sessions at a scheduled time after a warning.
- **Broadcast messages:** a message pushed to attached users now (web toast; SSH: a message the next time the menu is shown, and possibly an in-session notice — to be designed, since writing into a user's terminal stream is intrusive). The MOTD stays as the persistent message.
- Everything is audited.

## Out of scope

- Session recording and shadowing a user's terminal (backlog, privacy decisions needed).
- Home expansion request queue (Q9).

## Dependencies

- Reuse the admin layout from F's mockups (soft dependency).
- Works on both runtimes; resource usage numbers depend on E for Kubernetes.

## Mockups / research needed

- Web mockups: session overview, maintenance mode switch and banner, broadcast composer and toast.
- CLI: how a broadcast and the maintenance banner appear in the SSH menu (and whether anything appears inside a session).

## Open questions

- Whether broadcasts may be injected into an attached SSH terminal. Gets a Q number when G starts.

## Acceptance criteria

- An admin sees all running sessions live, filters by image tag, and stops several at once; users get the ended notice with reason `admin`.
- Maintenance mode blocks new sessions for non-admins in both UIs and the shortcuts (exit code documented) and shows the banner.
- A broadcast reaches attached web users within seconds and SSH users at the next menu view.
- `make test` and `make e2e` pass.

## Candidate work items

1. Mockup rounds (web + small CLI round).
2. Implementation.
