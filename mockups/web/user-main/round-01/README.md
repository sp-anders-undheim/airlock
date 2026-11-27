# user-main — round 01

**Surface:** web · **Designer:** Web Designer agent · **Date:** 2026-11-27

## Brief

The main screen a user sees after logging in to the Airlock web UI: list and manage their sessions, start a new one, and work in the terminal. Sources:

- [docs/02-ux-flows.md](../../../../docs/02-ux-flows.md) §1 (session lifecycle, takeover, restart, idle policy), §3 (web: dashboard, terminal workspace, clipboard, theme/font), §4 (image catalogue: favourites, `latest` default, deprecated tags), §6 (shared directories, nice to have, not shown)
- [docs/01-overview.md](../../../../docs/01-overview.md) glossary (session, home, scratch, image, recreate, attachment)
- [mockups/cli/ssh-main-menu/APPROVED.md](../../../cli/ssh-main-menu/APPROVED.md) for wording and behaviour: *Resume #N*, *Your sessions (n/max)*, new-session flow image → tag → name → *Starting…* with step list and pull progress, pull error with reference and Retry, takeover dialog wording, idle warning wording, `Ctrl-g` prefix, theme names.

States shown in every variant (via the yellow **Mockup state** pill, or `#state` in the URL):

| State | A | B | C |
|-------|---|---|---|
| Empty (no sessions yet) | `#empty` | `#empty` | `#empty` |
| New session: image › tag › name | `#new` (modal) | `#new` (tab) | `#new` (page) |
| Starting… with pull progress | `#starting` | `#starting` | `#starting` |
| Pull error | `#pull-error` | `#pull-error` | `#pull-error` |
| Running terminal | `#running` | `#running`, `#split` | `#terminal` |
| Taken over from SSH | `#takeover` | `#takeover` | `#takeover` |
| Idle warning | `#idle` | `#idle` | `#idle` |
| Home quota near full (+ 3/3 session limit) | `#quota` | `#quota` | `#quota` |
| Extras | `#stopped` | `#palette` | `#home` (launcher) |

Fake data: alice; `#1 ansible:latest (deploy)` running with a newer image; `#2 db-clients:2.3` stopped; `#3` is `ansible:2.15 (lab)`, `k8s-tools:latest (prod-eu)` or the failing `network-tools:1.3`. Home 1.2 / 5 GiB (4.7 in the quota state). Policy idle-timeout 8h.

## Changes since previous round

- First round.

## Variants

| Variant | Idea | Trade-off explored |
|---------|------|--------------------|
| A · Sidebar workspace (dark, Nord) | Collapsible left sidebar with sessions, favourites quick-start and home quota; one terminal on the right with a thin toolbar (Detach, Restart, Stop). New session is a 3-column modal (images \| tags \| details + name), like the SSH split panes. Live theme dropdown with the six SSH theme names. | Always-visible overview and familiar "IDE" layout vs. ~250 px of permanent chrome next to the terminal (collapsible to 44 px). |
| B · Terminal-first tabs (dark, Dracula) | Browser-style tabs, one per attached session, split panes, a 24 px status line, and a command palette opened with the **same `Ctrl-g` prefix as SSH** (`q` detach, `n` new, `1–3` switch…). New session is a keyboard-driven tab with an `image:tag name` prompt (same syntax as `ssh … new`). | Maximum terminal space and keyboard speed vs. discoverability; stopped sessions live only in the palette and the New-session tab. Exploration: a tab = an attachment, so closing a tab detaches. |
| C · Launcher → full-screen terminal (light) | Dashboard that mirrors the SSH intro: big *Resume #1* card, *New session* card with favourites, *Your sessions* table, home/limits/SSH info cards. Opening a session goes full screen with an auto-hiding bar; detach (or a takeover) returns to the launcher, like SSH. New session is a page with 3 visible steps. | Calm, very discoverable and identical mental model to SSH vs. one session at a time and a page change for every switch. |

## Self-check

Screenshots at 1440×900 for every state, plus 1024×768 for each variant's main state, are in [screenshots/](screenshots/). Fixed during the check: toolbar buttons wrapping, flex gaps around inline `code` in banners, banner text taking the error colour, `- · -` placeholders in the sidebar, long session tabs overlapping the close button.

## Open questions for the human

1. **Shortcut key in the web UI.** Browsers own `Ctrl-T/W/N/K/L`, and the shell needs `Ctrl-K`. B reuses the SSH prefix `Ctrl-g` for a palette. Do we want that in every variant, so the web and SSH keys match?
2. **Theme (Q22).** A offers the six SSH theme names. Should the web theme be the same per-user setting as SSH?
3. **Split panes** are in the docs (§3.3). Only B shows them. Needed for v1, or later?
4. **Closing a browser tab** detaches the session (it keeps running under the idle policy). OK, or should we warn before closing?

## How to view / run

```bash
xdg-open mockups/web/user-main/round-01/index.html   # or double-click it; works offline
```
