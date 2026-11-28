# 01-airlock-v1-poc — the short version

> For the human. Detail lives in [HANDOVER.md](HANDOVER.md); test results in [TEST-REPORT.md](TEST-REPORT.md).

## What happened
- Airlock v1 exists. One command, and you have a jump host that isn't a jump host:
  ```bash
  docker compose up -d --build     # ~3–6 min the first time; go make coffee, it's earned
  make creds                       # passwords for admin, alice, bob
  ```
- **SSH** on port 2222 (the approved D1 menu, themes and all), **web** on <http://localhost:8080> (the approved round-03 home + workspace).
- Sessions start from a curated catalogue, detach, resume from SSH *or* the web, and get taken over politely.
- **SSH key self-service** in both UIs, **admin UI**, quotas, idle policy, audit log. Your old jump host is filing for early retirement.
- Your **manual test checklist** is in the [README](../../README.md#manual-test-checklist). 11 sections. Yes, you have to do it. 🙂

## What it looks like
```mermaid
flowchart LR
  you([you]) -->|ssh :2222| sg[ssh-gateway]
  you -->|browser :8080| wg[web-gateway]
  sg & wg -->|secret-authenticated API| core[core]
  core --> pg[(postgres)]
  core -->|unix socket, no TCP| dind[DinD]
  dind --> s[[your session<br/>uid 100xx, no caps]]
  s -.->|ssh demo@demo-target| t[pretend server]
```

```mermaid
stateDiagram-v2
  [*] --> starting: New session
  starting --> running
  running --> running: detach / resume / takeover
  running --> ended: Stop · idle 5m · DinD restart
  ended --> starting: Recreate (newer or same image)
  ended --> [*]: Remove · 7 days
```

## Proof it works
- `make test`: unit tests for the config parser and precedence, SSH key validation, WebSocket framing, the prefix keys, the session state machine, the Docker client and the "gateways never touch the DB" rule.
- `make e2e`: 12 end-to-end checks against the live stack, including the ones you care about:
  - sessions can't reach Postgres, the Core API or the Docker API (no TCP 2375 anywhere)
  - home survives Stop + Recreate, `/tmp` doesn't
  - a gateway restart keeps sessions; a DinD restart ends them with reason *outage*

- The Tester's first run caught 3 real bugs (and that 3 of my E2E checks could never fail 🙈), including **sessions being able to push images to the registry**. Fixed: the registry now needs credentials only the Core has. Run 2: all green.

## Honest bits (PoC limits)
- **DinD is privileged** and dev-only. Kubernetes drivers are stubs that say "not implemented".
- **Home quotas are soft**: measured every 20 s, new sessions blocked when full, writes not blocked. bob has 0.5 GiB so you can watch it fail quickly.
- **Writable root filesystem** in sessions (Airlock writes the passwd entry before start).
- Resuming replays recent output instead of a perfect screen. `clear` is your friend.
- Small gaps: no image logos, EOL images aren't deleted from the runtime, no image search in the SSH picker. Outbound connection logging wasn't attempted.

## Things you need to decide / look at
All of these are **PoC defaults, not decisions** — they're in [HANDOVER.md](HANDOVER.md#poc-defaults-pending-the-human):
- **Q7a** objects removed from the config file → kept, become UI-managed.
- **Q8** ended session retention → 7 days.
- **Q22** theme → per user, shared by SSH and web.
- **Q23** palette → `Ctrl+Shift+Space` (or `Ctrl+Shift+L`).
- **Q24** `Ctrl-g` in the web terminal → always goes to the shell.
- **Q25** landing page → home screen. **Q26** closing a tab → detach, no warning.
- **Q28** editor groups → max 2. **Q29** "Keep alive" → opens the session in a tab. **Q30** font size → only in All settings.
- **Q31** toasts → remind at 5 min / 98 %, stack cap 3 + "+N more".
- **Internal API auth** → shared secret from a file (mTLS later?).
- The demo **idle timeout is 5 minutes** so you can see sessions end. Production default stays 8 h.

## What's next
- You test, you decide, the Kubernetes driver gets its turn.
