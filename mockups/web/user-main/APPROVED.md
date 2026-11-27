# user-main — APPROVED

**Approved:** [round 03](round-03/): [home.html](round-03/home.html) and [workspace.html](round-03/workspace.html), including the final in-place edit (commit `23cf003`: no header crumb, footer replaced by sidebar session actions) · 2026-11-28 · approved by the human in chat ("Perfect, now we can commit")
**Feedback:** [round-03/FEEDBACK.md](round-03/FEEDBACK.md), and [round-02/FEEDBACK.md](round-02/FEEDBACK.md) / [round-01/FEEDBACK.md](round-01/FEEDBACK.md) for how we got here
**Lineage:** round 01 A (sidebar) + B (tabs, palette) + C (launcher) → round 02 *home-simple* + *workspace-1* → round 03

Open it: `xdg-open mockups/web/user-main/round-03/index.html` (offline, no build). Every state is reachable through the yellow **Mockup state** pill (bottom-left) or a URL hash, for example `workspace.html#split-down`. Reference screenshots are in [round-03/screenshots/](round-03/screenshots/) as `<file>-<state>[-1024].png` (1440×900, plus 1024×768 where marked).

> The mockups are throwaway. Copy the behaviour and the layout, never the code. The yellow *Mockup state* pill is mockup-only.

## What was approved

### Shared chrome (both screens)

| Area | Behaviour | Reference screenshot |
|------|-----------|----------------------|
| Header (40 px) | **Logo · centred search bar · home storage meter · avatar.** Nothing else: no session crumb in the workspace (removed in the final edit). Home says *Home* next to the logo. | `workspace-running`, `home-normal` |
| Home storage meter | `🏠 Home ▬▬ 1.2 / 5 GiB` on every screen. Turns red and bold at ≥ 90 %. | `workspace-quota`, `home-quota` |
| Search bar / command palette | The search bar (`Sessions, images, commands…`, width `min(440px, 30vw)`) opens the **command palette** dropping from the top centre. Shortcut **`Ctrl+Shift+Space`** (alternative offered in settings: `Ctrl+Shift+L`). Sections in the workspace: *Sessions* (running and stopped, Enter opens/starts), *Focused tab · #n* (Detach, Restart…, Stop…, Split right with…, Split down with…, Move tab to other group, Focus other group), *Airlock* (New session… `N`, Home, All settings…, Toggle sidebar). On the home screen: *Sessions* (open in workspace / start & open) and *Airlock* (New session… `N`, Image catalogue, All settings…, Help & SSH access); no *Focused tab* section. `↑↓` select, `Enter` run, `Esc` close. | `workspace-palette`, `home-palette` |
| Avatar menu | **Account + navigation only:** name, role, login type; *⚙ All settings… (theme, font, keys)*, Image catalogue, Keyboard shortcuts, Help & SSH access, Sign out (*sessions keep running*). No theme/font controls in the menu. | `workspace-settings`, `home-settings` |
| All settings… | **Placeholder** only. Planned content: Appearance (theme: Default, Solarized, Nord, Gruvbox, Dracula, Monochrome — same names as SSH), Terminal (font size, copy on select, paste behaviour), Keys (palette shortcut, SSH detach prefix — the placeholder says *read only*, but [docs/02-ux-flows.md](../../../docs/02-ux-flows.md) §2.4 lets users change the prefix from the web settings too; settle this in the settings round), Account (login type, sign out everywhere). Gets its own mockup round. | `workspace-all-settings`, `home-all-settings` |
| MOTD | Toast **centre-bottom**, dismissable with ✕; comes back only when the message changes. Centred in the space left of the warning column, so it never overlaps warning toasts. | `workspace-running`, `workspace-toasts` |
| Theme | Nord is the mockup default; CSS variables per theme with the SSH theme names. | — |

### Home screen (`home.html`, from round 02 *home-simple*)

| Area | Behaviour | Reference screenshot |
|------|-----------|----------------------|
| Layout | One centred column, 1:1 with the SSH intro: greeting + `n of 3 sessions · home x / 5 GiB`, **▶ Resume #n** (last used session; `R`), **＋ New session…** (`N`), **Your sessions (n/3)** rows (state dot, `#n`, image:tag, name, uptime/stopped, *Open ▸* / *Start ▸*), home storage bar, SSH hint (`ssh alice@airlock.example.com`). | `home-normal`, `home-normal-1024` |
| Idle warning | Inline on the Resume card: *! stops in 25 min: no terminal attached for 7h 35m (idle-timeout 8h)*. | `home-idle` |
| Quota + limit | Inline red banner *Your home is 94% full…*; *New session* disabled with *Session limit reached (3/3)…*. (Home is not a terminal, so an inline banner is fine here; the workspace uses toasts.) | `home-quota`, `home-quota-1024` |
| Empty | *Welcome, alice*, one-line explanation of session/home, *New session…* as the main card, no session list. | `home-empty` |

### Workspace (`workspace.html`, from round 02 *workspace-1*)

| Area | Behaviour | Reference screenshot |
|------|-----------|----------------------|
| Sidebar | *Sessions* list (state dot, `#n image:tag`, name; ↑ for newer image), ＋ New session (`N`), then the **session actions** block, then ⌂ Home · 📦 Image catalogue · ? Help & SSH access. **No favourites section** (favourites only appear in the New session picker). 30×30 px collapse button `⇤` → 48 px icon rail. | `workspace-running`, `workspace-collapsed`, `workspace-collapsed-1024` |
| Session action icon buttons | Above Home: caption `● #1 ansible:latest deploy` (with two groups: *#3 k8s-tools:latest · right group*) and five icon buttons **⏏ Detach · ↻ Restart… · ■ Stop… │ ◫ Split right · ⬓ Split down**. Tooltips give label, explanation and SSH equivalent (`Ctrl-g q`). Restart shows a small **↑** when a newer image exists. They act on the **focused group's active tab**, and are **only shown when that tab is a running, attached session** (hidden in empty, starting, pull-error and takeover). With two groups the split buttons are **disabled** with a tooltip (*Max 2 groups in v1: close a group first, or drag the tab to the other group*). Collapsed sidebar: caption hidden, buttons stacked vertically with a divider before the split pair. | `workspace-running`, `workspace-split`, `workspace-collapsed` |
| Tabs | **One tab = one attachment to one session.** The tab *is* the header: state dot, `#n image:tag`, name, compact **↑** (newer image), **⇄ SSH** when taken over, pull **%** while starting. ✕ = detach (session keeps running). **Hover card** with state, image + version, update, scratch, limits. | `workspace-tab-hover` |
| Tab right-click menu | Detach · Restart… · Stop… · Split right · Split down · Move to other group · Rename…. | `workspace-tab-menu`, `workspace-tab-menu-1024` |
| Split = VS Code editor groups | Each group has its **own tab strip**, its own ＋ (new session *in this group*) and group actions (⋯ more, ✕ close group). **Side by side** → two tab strips at the top. **Stacked** → the lower group's tab strip sits in the middle. Focused group: accent line on its active tab, lighter strip. Unfocused group: darker strip, grey line, dimmed terminal, actions on hover only. 5 px sash resizes. **Max 2 groups in v1.** | `workspace-split`, `workspace-split-down`, `*-1024` |
| Drag and drop | Drag a tab: with one group, edge halves of the terminal light up (*Split right · #3 opens in a new group*); with two groups, dropping on the other group **moves** the tab, with an insertion marker on its tab strip. Edge drop zones are off with two groups. | `workspace-drop-zone`, `workspace-drop-move` |
| No terminal header, no footer | The pane header bar and the footer status bar are both gone; the terminal fills the full height below the tab strip. | `workspace-running` |
| New session modal | Image list (★ favourites first) → tag list (`latest` preselected, `= 2.17 · 2 days ago`; deprecated `2.14` flagged `! deprecated · EOL 31 Dec`; end-of-life `2.13` struck out and disabled) → details pane → optional name. Opened from ＋ on a group strip, the session opens in that group (subtitle says so). | `workspace-new`, `workspace-new-deprecated` |
| Starting | Card in the new tab with step list and pull progress bar; tab shows the %. | `workspace-starting` |
| Pull error | Card with the failing step, a reference, and *↻ Retry (`R`) · Pick another image · Close tab*. | `workspace-pull-error` |
| Takeover | Card over the dimmed terminal when the session was taken over from SSH (tab shows ⇄ SSH): *#1 … was opened over SSH at 14:02 (client, source IP)*, *the session keeps running*, actions **Take it back** · Close tab · Switch to #3. Session action buttons are hidden. | `workspace-takeover` |
| Empty | No sessions: one *New session…* button, a line saying favourites are in the picker, palette tip and SSH hint. | `workspace-empty` |
| Idle / quota warnings | **Floating toasts, bottom-right**, 14 px above the bottom of the terminal area, overlaying it (the terminal **never resizes**). Idle: *#1 ansible:latest (deploy) stops in 25 min* with **Keep alive · open #1 in a tab** / *Let it stop* / ✕. Quota: *Home is 94% full* with a meter, **Manage storage…** / *Remind me at 98%* / ✕. They stack upwards. Never take keyboard focus from the terminal. | `workspace-idle`, `workspace-quota`, `workspace-toasts`, `*-1024` |

## Tweaks agreed but not mocked up

The implementation must include these. They are **not** in the round-03 files.

1. **Icons are placeholders.** All emoji and unicode glyphs (⏏ ↻ ■ ◫ ⬓ ⇄ 📦 ⚙ 🏠 🔍 …) must be replaced by a proper **icon pack / SVG icons** in the implementation. Keep the meanings and the tooltips.
2. **"All settings…" is still to be designed**, including the **theme picker** (and font size, copy on select, paste behaviour, keys, account). It gets its own mockup round (suggested screen name `mockups/web/user-settings/`). Until then the avatar menu links to it and nothing else in the UI changes theme.

## Notes for the Implementer

- **Navigation:** home links (*Resume*, *Open*, *New session*) go to the workspace; the workspace logo and ⌂ Home go back to the home screen. Which one is shown right after login is open (Q25).
- **One session, one tab.** Only one terminal can be attached to a session at a time (§1), so a session can't be open in two groups. *Split right/down* therefore **moves** the focused tab into a new group (VS Code would duplicate). If it is the only tab in its group, the new group opens with a session picker (another running session, or New session).
- **Groups:** closing a group (✕ on its strip) detaches its tabs; the sessions keep running. Closing the last tab of a group closes the group.
- **Targets:** the sidebar session actions and the palette's *Focused tab* section always act on the **focused group's active tab**.
- **Toasts:** warnings stay until dismissed or resolved (attaching #1 resolves the idle toast; freeing space resolves the quota toast). Proposed re-show rules: idle reminds again at 5 min left; quota reminds at 98 %. MOTD returns only when the message text changes. Stack cap still open (Q31).
- **Keyboard:** `Ctrl+Shift+Space` is intercepted only with Shift held, so `Ctrl+Space` (NUL, readline set-mark) still reaches the shell. Single-letter keys (`R`, `N`) only work when focus is **not** in a terminal. Dropped because they clash with browsers: `Ctrl+Shift+B`, `Alt+1/2`. In the web, `Ctrl-g` currently goes straight to the shell (Q24).
- **Restart SSH hint:** the mockup's tooltips and palette show *SSH: `Ctrl-g r`* for Restart. **`Ctrl-g r` is not part of the approved SSH design** ([cli/ssh-main-menu/APPROVED.md](../../cli/ssh-main-menu/APPROVED.md) has `Ctrl-g q`, `l`, `?`, `Ctrl-g`). Either drop the hint or add `Ctrl-g r` to the SSH prefix keys deliberately; don't ship a hint for a key that doesn't exist.
- **Fake data** used: alice; `#1 ansible:latest (deploy)` running 3d 2h with newer image 2.17; `#2 db-clients:2.3` stopped; `#3 k8s-tools:latest (prod-eu)`; starting `ansible:2.15 (lab)` (in the `idle`/`toasts` states it is running as #3 instead of k8s-tools, with #1 detached); failing `network-tools:1.3`. Home 1.2 / 5 GiB (4.7 in quota). Idle policy `idle-timeout` 8h. Session limit 3.
- **Sizes:** checked at 1440×900 and 1024×768. Below 1200 px nothing in the header should wrap; the search bar shrinks first.
- **States shown:** everything listed above (`home.html`: normal, idle, quota, empty, palette, settings, all-settings; `workspace.html`: running, tab-hover, tab-menu, split, split-down, drop-zone, drop-move, palette, settings, all-settings, collapsed, new, new-deprecated, starting, pull-error, takeover, idle, quota, toasts, empty).
- **States not shown** (design in the implementation, in the same style, or in a later round):
  - All settings… (incl. theme picker) — later round
  - Restart dialog with the *newer image* choice and Stop / Remove confirmations in the web (wording: see the SSH dialogs in [cli/ssh-main-menu/APPROVED.md](../../cli/ssh-main-menu/APPROVED.md))
  - Rename dialog, session picker for a new empty group
  - Image catalogue page, Help & SSH access page, Keyboard shortcuts overlay
  - Login page (§3.1), connection lost / reconnecting terminal, more than 3 sessions or a long image list
  - Light themes (Solarized is the only light one) beyond the CSS variables

### Open questions (carried from round 02 and round 03)

None were answered at approval; they are now tracked in [docs/04-open-questions.md](../../../docs/04-open-questions.md):

| ID | Question | From |
|----|----------|------|
| Q23 | Is `Ctrl+Shift+Space` OK for the command palette on real users' OS / IME setups (fallback `Ctrl+Shift+L`)? | round 02 Q3 |
| Q24 | Should the web terminal also honour the SSH prefix (`Ctrl-g q` detaches when the terminal has focus), or does `Ctrl-g` always go to the shell? | round 02 Q3 |
| Q25 | Landing page after web login: always the home screen, or straight into the workspace? | round 02 Q4 |
| Q26 | Closing a browser tab detaches (session keeps running) **without a warning**. OK? | round 02 Q6 / round 01 |
| Q27 | SSH public key management in the web UI (ties into Q2)? | round 02 Q7 |
| Q28 | Max editor groups in v1: 2, or 3–4 (e.g. a 2×2 grid; more than 3 is pointless with a limit of 3 sessions)? | round 03 Q1 |
| Q29 | Idle toast *Keep alive*: means "open in a tab" (v1 idle = no terminal attached), or a separate *Extend by 8h* without attaching (new admin-configurable policy)? | round 03 Q2 |
| Q30 | Quick font size − / + in the avatar menu (screen sharing), or only in All settings…? | round 03 Q3 |
| Q31 | Toast re-reminder thresholds (idle at 5 min left, quota at 98 %) and a stack cap (e.g. 3 + "+N more")? | round 03 Q4 |
| Q22 | (existing) Is the theme per user and shared between SSH and web? The web mockups use the same theme names as SSH. | round 02 Q6 |

Dropped from round 02: Q5 (split inside a tab; superseded by editor groups) and Q8 (live CPU/RAM, digests, activity log; only needed by *home-complex*, which was not chosen).

## Changes to the design docs

This approval changed the documented web UX, so these were updated in the same commit:

- `docs/02-ux-flows.md` (+ summary) v0.3 → v0.4:
  - §3 intro now points to this file and describes the shared chrome (header, palette, avatar menu, All settings…, MOTD).
  - §3.1 *Login* notes that the landing page is open (Q25).
  - §3.2 *Dashboard* (session cards) is replaced by **Home screen**, matching the approved layout.
  - §3.3 *Terminal workspace* describes the sidebar with session actions, tabs, editor groups and drag-and-drop, the new-session/starting/error/takeover/empty states and the warning toasts, and lists what is not designed yet. It states that tooltips must only show SSH keys that exist (no `Ctrl-g r`). Clipboard, theme/font settings and the in-browser editor stay planned. §2 (approved SSH design) is unchanged.
- `docs/04-open-questions.md` (+ summary) v0.3 → v0.4:
  - New Q23–Q31 (table above).
  - Q22 moved from below the backlog list into the *Open decisions* table (it was misplaced), and notes that the web mockups use the SSH theme names.
