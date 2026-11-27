# user-main — round 02

**Surface:** web · **Designer:** Web Designer agent · **Date:** 2026-11-27

## Brief

Round 01's variant A won. This round keeps **A's design language** (dark Nord default, same typography, colours and components) and explores two things:

1. **Home / start screen**: 3 variants of increasing detail, each with normal, empty and quota-near-full states, linking into the workspace.
2. **Workspace**: 2 variants that add B's tabs, footer, storage meter and command palette to A.

Sources: [docs/02-ux-flows.md](../../../../docs/02-ux-flows.md) §1 (lifecycle, takeover, restart with a newer image, idle policy), §3 (dashboard, tabs and split panes, clipboard, theme/font), §4 (catalogue, favourites, deprecated tags), §6 (shared directories, nice to have); [docs/01-overview.md](../../../../docs/01-overview.md) glossary; [mockups/cli/ssh-main-menu/APPROVED.md](../../../cli/ssh-main-menu/APPROVED.md) for wording (*Resume #N*, *Your sessions (n/max)*, step list, takeover and idle texts, theme names); [round-01/FEEDBACK.md](../round-01/FEEDBACK.md).

> **Implementation note: icons.** All icons in these mockups (emoji and unicode such as ⏏ ↻ ■ ◫ 📦 🏠) are **placeholders**. The real implementation uses an icon pack / SVG icons.

## Changes since round 01

| Feedback (round 01) | Change in round 02 | Where |
|---|---|---|
| A: general winner, keep this design language | All 5 variants use A's palette, type and components | all |
| A: replace icons with an icon pack / SVG later | Implementation note above and on the gallery page | README, index |
| A: theme picker inside user settings (avatar/username) | Theme picker removed from the header. Clicking **alice ▾** opens settings: a dropdown in ws-1 and the home screens, a right-hand drawer in ws-2 | `#settings` |
| A: collapse-sidebar button a bit bigger | 30×30 px framed button (was a bare 16 px glyph) | ws-1 |
| A: tabs like B; right-click → Detach, Restart, Stop, split | Tab strip; right-click a tab → *Detach · Restart… · Stop… · Split right · Split down · Rename…* | `#tab-menu` |
| A: split by right-click or drag and drop of the tab header | Drag a tab onto the terminal. ws-1: highlighted edge drop zones. ws-2: dock compass + preview. Both work in the mockup (drag a tab) | `#drop-zone`, `#split`, `#split-down` |
| A: MOTD pops up centre-bottom, dismissable | MOTD toast at centre-bottom with ✕ (comes back only when the message changes) | all, `#running` |
| B: simple home storage usage up top | `🏠 Home ▬▬ 1.2 / 5 GiB` in the header on every screen; turns red at ≥ 90 % | all |
| B: command palette top-centred, but not Ctrl-g | Search bar centred in the header + palette dropping from the top; shortcut **Ctrl+Shift+Space** (see below) | `#palette` |
| B: borrow the footer with Detach, Restart, Stop, Split | ws-1: one global footer acting on the focused pane. ws-2: a footer per pane | all workspace states |
| C: launcher layout in A's language as a home/start screen | home-medium is exactly that; home-simple and home-complex bracket it | home-* |

Also fixed: `Ctrl+Shift+B` (round 01 sidebar shortcut) is the bookmarks bar in Chrome and the library in Firefox, so it was dropped. The sidebar toggle is now in the palette. Tab-switch hints `Alt+1/2` were dropped too, because Alt+digit switches browser tabs on Linux/Windows and is a readline argument prefix.

## Command palette shortcut: `Ctrl+Shift+Space`

Shown on the header search bar, in the footer, in the attach hint line and in the palette itself.

| Check | Result |
|---|---|
| Browser defaults (Chrome, Edge, Firefox on Windows/Linux) | No default binding. For comparison: Ctrl+G / Ctrl+Shift+G = find next/prev, Ctrl+K/L/E = address bar, Ctrl+Shift+P = Firefox private window, Ctrl+Shift+A = Chrome tab search / Firefox add-ons, Ctrl+Shift+I/J/K/C = dev tools, Ctrl+Shift+B = bookmarks, Ctrl+T/W/N (+Shift) can't be intercepted at all. |
| Shell / readline / vim / tmux | A terminal can't send Ctrl+Shift+Space as its own byte: it is the same NUL as Ctrl+Space (readline/emacs *set-mark*). We intercept it **only when Shift is held**, so Ctrl+Space still reaches the shell. tmux (Ctrl-b), screen (Ctrl-a), vim and nano don't use it. Nothing is taken away from the terminal. |
| Ergonomics | Two-hand chord, same position on Nordic and US layouts, no AltGr. Familiar "Ctrl+Shift+something opens a command list" pattern (VS Code's Ctrl+Shift+P). |
| Risks | Some input-method setups use Ctrl+Space or Ctrl+Shift (layout switch) themselves. Needs a quick check with real users' OS/IME. Fallbacks: the palette is always one click away (header search bar), and settings offer **Ctrl+Shift+L** as the alternative. |

`Ctrl-g` stays the **SSH** prefix (`Ctrl-g q` detach). In the web, Ctrl-g goes straight to the shell. See open question 3.

Single-letter keys (`R` resume, `N` new session) only work when focus is **not** in a terminal (home screens, modals, sidebar).

## Variants

### Home / start screen

| Variant | Idea | Trade-off explored |
|---|---|---|
| **home-simple** | One centred column: *Resume #1*, *New session…*, *Your sessions (n/3)* rows, a home storage bar and an SSH hint. Almost 1:1 with the SSH intro screen (`R`, `N`). | Fastest to read and to build, same mental model as SSH. Little room for anything else (limits, messages, catalogue news). |
| **home-medium** | Round 01 C's launcher in A's style: Resume and New session cards (with ★ favourites), a sessions table with Open/Restart/Stop/Start/Remove, then four cards: Home storage · Limits · SSH access · Messages (where the dismissed MOTD lives). | Everything a user needs on one screen without scrolling at 1440×900. The info cards are mostly static, so they may be ignored after day one. |
| **home-complex** | Dashboard: detailed session cards (version + digest, start time, terminal, scratch usage, CPU/RAM, idle timer, *newer image* notice), image-catalogue news (newer `latest`, deprecations with EOL, new images), recent activity, home + per-session scratch storage, shared directories (labelled *nice to have*), SSH help with host key and `~/.ssh/config` snippet. | Very informative for power users and support. Needs more backend data (live CPU/RAM, activity log, digests) and scrolls at 1024×768. |

States: `#normal`, `#quota` (home 94 % + 3/3 sessions, New session disabled with the reason), `#empty`, `#palette`, `#settings`, plus `#idle` in simple and medium. Resume / Open / New session link to `workspace-1.html` (any workspace variant would do).

### Workspace

Both variants have: tabs (one tab = one attachment; a tab can hold a split), the tab context menu, drag-and-drop splitting, a footer with Detach · Restart · Stop · Split, the header storage meter, the top-centre palette, settings behind the avatar, the MOTD toast, and the new-session modal (image → tag → optional name, deprecated `2.14` flagged with EOL, end-of-life `2.13` struck out and disabled, details pane) followed by starting/pull-progress.

| | **workspace-1 · Sidebar + tabs + global footer** | **workspace-2 · Home tab + pane footers** |
|---|---|---|
| Session overview | A's sidebar, kept (sessions, favourites, links). 30 px collapse button → 48 px rail | **No sidebar.** A pinned **⌂ Home** tab holds the session table, favourites, storage and SSH info. A *☰ Sessions 2/3 ▾* button on the tab strip lists everything, including stopped sessions |
| Footer | **One** footer under the terminal area; acts on the **focused pane** | **Each pane has its own footer** with its own buttons; the unfocused one is dimmed |
| Drag to split | Four **edge drop zones** light up; the hot one shows a dashed outline and label | **Dock compass** (▲ ◀ tab ▶ ▼) in the middle of the pane, with a preview of where the new pane goes. Dropping on the middle opens it as a plain tab |
| Settings | Dropdown under the avatar (theme swatches, font size, copy-on-select, palette key) | Right-hand **drawer** with more room (theme previews, font, paste behaviour, keys) |
| Starting / pull error | Card in the new tab with step list and progress bar (A's look) | **Boot log** printed in the tab's terminal; the footer turns into *Cancel* / *Retry · Pick another image · Close tab* |
| Takeover | Modal overlay on the terminal | Warning strip on top of a dimmed terminal (B's look) |
| "Collapse" | Sidebar collapses (bigger button, as asked) | Nothing to collapse, so the same-size button hides header + tabs (**focus mode**); hover the top edge to get them back |
| Trade-off | Always-visible overview, closest to round 01 A. Costs ~250 px width (48 px collapsed) | Maximum terminal width and a single navigation model (everything is a tab). Overview is one click away, not always visible |

States in both: `running`, `tab-menu`, `split`, `split-down`, `drop-zone`, `palette`, `settings`, `new`, `new-deprecated`, `starting`, `pull-error`, `takeover`, `idle`, `quota`, `empty`, plus `collapsed` (ws-1) and `home`, `focus` (ws-2).

Fake data: alice; `#1 ansible:latest (deploy)` running, newer image available; `#2 db-clients:2.3` stopped; `#3 k8s-tools:latest (prod-eu)`, or `ansible:2.15 (lab)` while starting, or the failing `network-tools:1.3`. Home 1.2 / 5 GiB (4.7 in the quota state). Idle policy 8h.

## Self-check

Every state was rendered in an iframe at exactly **1440×900**, plus **1024×768** for the main states of each variant. All screenshots are in [screenshots/](screenshots/) as `<variant>-<state>[-1024].png`, and `index.png` shows the gallery. No JavaScript errors. Fixed during the check:

- ws-2: the drag preview covered the pane footer
- ws-2: the Remove button rendered as a red block (emoji)
- ws-2: the progress bar used shaded block characters
- home-complex: the activity list mentioned a session that doesn't exist in the normal state
- the empty states said "last login"
- shortcuts that clash with browsers (`Ctrl+Shift+B`, `Alt+1/2`)

Known and accepted: at 1024 px the footer status text truncates with "…", and home-complex scrolls.

## Open questions for the human

1. **Home: how much?** Simple, medium or complex? Or a mix, such as medium with complex's session details on hover or expand?
2. **Workspace: sidebar (ws-1) or Home tab (ws-2)?** Also pick the footer style (global vs per pane), the drop-zone style (edges vs compass) and the settings style (dropdown vs drawer). These can be mixed.
3. **Shortcut:** is `Ctrl+Shift+Space` OK on your machines (IME, OS)? Should the web terminal **also** honour the SSH prefix (`Ctrl-g q` detaches when the terminal has focus, like over SSH), or should Ctrl-g always go to the shell in the web?
4. **Landing page after login:** always the home screen, or straight into the workspace (with home one click away)?
5. **Splits:** is "a split lives inside one tab" right? Do we need more than 2 panes per tab in v1?
6. Still open from round 01: **closing a browser tab** detaches (session keeps running) with no warning, OK? And is the **theme per user and shared with SSH** (Q22)?
7. ws-2's settings drawer shows **SSH public keys · manage**. That's not in the design docs yet. Do we want SSH key management in the web UI?
8. home-complex needs **live CPU/RAM, digests and an activity log**. Worth the backend work for v1?

## How to view / run

```bash
xdg-open mockups/web/user-main/round-02/index.html   # or double-click it; works offline
```
