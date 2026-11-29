# Stage H — SFTP/SCP to home

> Status: **Draft v0.2** (v0.2: DinD removed and RWO homes, after stage E v0.3) · Stage status: **planned** · Index: [README.md](README.md) · Open question: **Q32** (pinned).

## Goal

Let users transfer files to and from their **home** (later also shared directories) with SFTP and SCP through the SSH gateway, **without a running session**.

## Why

- File transfer between zones is a daily task (DBA persona, Overview §5). In v1 users can only move files from inside a session (onward `scp` from the container).
- Q32 pinned this for later; SFTP into a session's ephemeral filesystem was already rejected.

## Current state (v1)

- The SSH gateway rejects the `subsystem` request (SFTP); an `scp` exec request is not a known shortcut, so it fails. SSH Options › About tells users that SFTP/SCP to Airlock isn't available.
- The gateway has no access to volumes by design (trust boundary, Arch §1). Only the Core talks to the runtime and storage.

## In scope

- **Transport path:** the gateway accepts the `sftp` subsystem (and `scp` via SFTP-backed `scp -s`, the OpenSSH 9 default) and relays the byte stream through the Core to a **file-transfer helper** that has the user's home mounted, running as the user's UID with the same hardening as a session (no network, cap-drop ALL, small limits). The gateway still never touches volumes.
- **Helper lifecycle:** started on demand per transfer connection, removed when it closes; it does not count toward the session limit. A short-lived Pod mounting the user's PVC; with RWO homes (Q18) it must run on the node where the home is attached (same placement rules as sessions, stage E §E3).
- **SFTP server:** inside the helper, either `airlock-init` gets an SFTP server mode or the helper image ships one. Candidate library from Q32: `github.com/pkg/sftp` (dependency policy applies; it would live in `airlock-init`, which today has no `x/*` dependencies — that boundary decision is part of H).
- **Quota:** writes fail with a clear error when the home is full (hard quota from the CSI backend; with a soft-quota dev pool, checked before start).
- **Audit:** connection start/end and file operations (open for write, remove, rename) with paths and sizes — the "file transfer audit" backlog item.
- Classic `scp` (the legacy protocol) is out unless trivial.

## Out of scope

- Web upload/download and a file browser (UX §3.4, later).
- Shared directories (UX §6) — H should be designed so `/shared/<name>` can be added later.

## Dependencies

- **E** (Kubernetes runtime and storage; there is no DinD path any more).

## Mockups / research needed

- No UI mockups. Research: `pkg/sftp` vs a minimal own implementation; where the SFTP server runs (init binary vs helper image); helper start latency (aim: transfer starts in a few seconds).

## Open questions

| # | Question |
|---|----------|
| Q32 | Pinned: SFTP/SCP to home and shared volumes, candidate `github.com/pkg/sftp`. H resolves it. |

## Acceptance criteria

- `sftp -P 2222 alice@host` and `scp -P 2222 file alice@host:` work with a password or key, without a running session, and land in alice's home with the right owner.
- A user can't reach another user's home or anything outside their home.
- A full home rejects writes with a clear error.
- Transfers are audited.
- `make test` and `make e2e` (new SFTP checks) pass.

## Candidate work items

1. SFTP relay + helper Pod + audit + E2E on kind.
