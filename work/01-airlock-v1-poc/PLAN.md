# PLAN — 01-airlock-v1-poc

> Written before coding. Author: Implementer · Date: 2026-11-28
> Approval: the mission prompt ([PROMPT.md](PROMPT.md)) is the approval; no human check-in.

## Goal

Airlock v1 as a local proof of concept: `docker compose up -d --build` brings up Postgres, DinD, a local registry,
`airlock-core`, `airlock-ssh-gateway` (port 2222) and `airlock-web-gateway` (port 8080). Users log in over SSH and
in the browser, start sessions from a curated catalogue, detach and resume from either side, manage SSH keys, and
admins use the admin UI.

## Context read

- `AGENTS.md`, `.github/agents/implementer.agent.md`, skills `work-item`, `dual-docs`
- `docs/01-overview.md` (all), `docs/02-ux-flows.md` (all, v0.6), `docs/03-architecture.md` (all, v0.4),
  `docs/04-open-questions.md` (v0.6)
- `mockups/cli/ssh-main-menu/APPROVED.md` + `round-02/variant-d1/snapshots/*.txt` + `THEMES`/`style_spec()` in `main.py`
- `mockups/web/user-main/APPROVED.md` + `round-03/screenshots/*` (home, workspace, split, new, toasts)

## Architecture of the PoC (how the pieces talk)

```
browser ──HTTP/WS──▶ web-gateway ─┐                       ┌─ postgres      (network: backend, internal)
ssh ─────SSH───────▶ ssh-gateway ─┼─HTTP+WS (secret)─▶ core ┤
                                  │  (network: frontend)   └─ unix socket ─▶ dind ─▶ session containers
                                                                     (volume dind-sock)   (network: sessions + registry)
```

- **Core API**: JSON over HTTP on `core:7000`, `Authorization: Bearer <secret from file>`, `X-Request-ID`
  propagated. Gateways send the acting identity (`X-Airlock-User`, or `X-Airlock-Web-Token` resolved by the Core).
- **Terminal path**: gateway ⇄ (own RFC 6455 WebSocket) ⇄ Core ⇄ Docker **exec** of `airlock-init attach` (hijacked
  HTTP, stdcopy demux) ⇄ unix socket ⇄ `airlock-init` multiplexer (PID 1) ⇄ PTY ⇄ shell. A small framed protocol
  (`internal/muxproto`) carries data, resize, takeover and exit messages end to end. One attachment at a time; a
  new client kicks the old one with a takeover frame.
- **No session state in memory**: sessions, attachments (who/where/when), starting progress, web logins and prefs live
  in Postgres. Live relays are just connections; when the Core restarts it marks every session detached.
- **Session containers**: user UID (10000 + user id), `cap-drop ALL`, `no-new-privileges`, restart `no`, CPU/memory/PID
  limits, labels `airlock.*`, home volume `airlock-home-<user>` at `/home/<user>`, `airlock-init` bind-mounted
  read-only at `/airlock`. passwd/group entries are written with the Docker archive API before start (writable
  root fs, recorded as a PoC limitation). Home ownership is fixed once per volume by a short-lived root helper
  container with only `CAP_CHOWN`, running the static `airlock-init chown`.

## Scope (priority order from PROMPT.md)

- [ ] P0 1 repo skeleton, vendoring, dependency-boundary test
- [ ] P0 2 JSONC config + precedence + hot reload (poll + SIGHUP) + audit
- [ ] P0 3 Postgres store with embedded migrations
- [ ] P0 4 Core API with shared secret, request IDs, slog JSON
- [ ] P0 5 static AuthProvider (argon2id), public key login
- [ ] P0 6 RuntimeDriver + Docker driver (own REST client over unix socket, hijack, pull by tag → digest)
- [ ] P0 7 StorageDriver + docker storage driver (named volume per user, pool `main`, soft quota via `/system/df`)
- [ ] P0 8 airlock-init (PID 1, env, prompt, HISTFILE, persistent multiplexer, takeover, resize)
- [ ] P0 9 session lifecycle (starting/running/ended, stop/restart/recreate/remove, limit, reasons, notices)
- [ ] P0 10 reconciler (idle policy, outage, leftovers, retention, starting timeouts, usage, newer image)
- [ ] P0 11 SSH gateway (auth, host key, intro, sessions, new flow, prefix keys, shortcuts)
- [ ] P0 12 web gateway (login, home, workspace with xterm.js over own WebSocket, actions, cards)
- [ ] P0 13 compose stack, Dockerfiles, sample images, seed helper, README
- [ ] P1 14 SSH Options/dialogs/colour + ASCII fallback/too small/resize/bracketed paste
- [ ] P1 15 SSH key self-service (SSH + web, fresh-login modal)
- [ ] P1 16 web palette, avatar menu, meter, editor groups, DnD, sidebar collapse, tab hover/menu, toasts, SVG icons
- [ ] P1 17 web All settings…
- [ ] P1 18 admin UI (users, keys limit, catalogue, quotas, stats, policy, MOTD; config-locked + shadowed)
- [ ] P1 19 catalogue view, favourites, deprecated/EOL
- [ ] P1 20 audit events to stdout + file

## Out of scope

As listed in PROMPT.md "Out of scope" (Kubernetes drivers beyond a stub, LDAP/OIDC/SAML, MFA, SFTP, editor,
file transfer, shared dirs, multiple pools, backups, egress policy, NET_RAW, extra idle conditions, key expiry,
root images, expansion requests, outbound connection logging (stretch only), recording, live admin overview,
maintenance mode, HA, all-in-one image, signing, FIPS, CI).

## Approach / steps

1. Skeleton: `go.mod` (Go 1.27), vendor `x/crypto` + `lib/pq`, `scripts/go.sh` runs Go in `golang:1.27-alpine`.
2. Shared libs: `jsonc`, `ws`, `muxproto`, `api` types, `coreclient`, `sshkeys`, `prefix`, `logx`.
3. Core: store + migrations, settings precedence, config load/watch, auth, docker client/driver, storage, sessions,
   reconciler, HTTP API, audit.
4. airlock-init.
5. Web gateway + assets (xterm.js 6.0.0 + addon-fit 0.11.0 vendored with sha256).
6. SSH gateway + TUI.
7. Dockerfile (targets per component), compose.yaml, sample images, seed helper, Makefile, e2e script.
8. Bring the stack up, iterate, hand the E2E run to the Tester, fix, docs.

## Test strategy

- Unit (`make test`, in `golang:1.27-alpine`): jsonc + precedence, SSH key validation, WebSocket framing, prefix state
  machine, session state machine + limits, Docker client against a fake HTTP server on a unix socket, muxproto,
  dependency boundary (`go list -deps`).
- Delegated to Tester: `scripts/e2e.sh` against the live stack (all bullets of PROMPT.md §5) and the README manual
  checklist walk-through; writes `TEST-REPORT.md`.

## Risks

- DinD details (socket permissions, containerd image store digests, volume ownership) → verified early.
- Re-attach screen state: no terminal emulator in init; a ring buffer of recent output is replayed on attach (good
  enough for shells; full-screen apps redraw on the resize nudge).
- Scope is huge; P1 items slip from the bottom first and are listed in HANDOVER/SUMMARY.

## Open questions / decisions needed

None blocking. PoC defaults from PROMPT.md (Q7a, Q8, Q22–Q26, Q28–Q31, restart hint, internal API auth, idle
policy) are applied and recorded in HANDOVER.md "Decisions made (PoC defaults, pending the human)".
