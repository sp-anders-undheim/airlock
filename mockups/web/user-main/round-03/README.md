# user-main — round 03

**Surface:** web · **Designer:** Web Designer agent · **Date:** 2026-11-28

## Brief

Round 02's winners were **home-simple** and **workspace-1**. This round applies the human's notes ([round-02/FEEDBACK.md](../round-02/FEEDBACK.md)) and produces **one variant per screen**:

- `home.html`, evolved from home-simple
- `workspace.html`, evolved from workspace-1

Sources: [docs/02-ux-flows.md](../../../../docs/02-ux-flows.md) §1.1 (idle policy: idle = no terminal attached), §3 (web experience, tabs and split panes); [docs/01-overview.md](../../../../docs/01-overview.md) glossary; [mockups/cli/ssh-main-menu/APPROVED.md](../../../cli/ssh-main-menu/APPROVED.md) for wording.

> **Implementation note: icons.** All icons (emoji and unicode such as ⏏ ↻ ■ ◫ ⇄ 📦) are **placeholders**. The real implementation uses an icon pack / SVG icons.

## Changes since round 02

| Feedback (round 02) | Change in round 03 | Where |
|---|---|---|
| Winners: home-simple + workspace-1 | One variant each, same design language (Nord default, same components) | `home.html`, `workspace.html` |
| Theme picker goes inside "All settings…" (designed later) | The avatar menu is now **account + navigation only**: *⚙ All settings… (theme, font, keys)*, Image catalogue, Keyboard shortcuts, Help & SSH access, Sign out. *All settings…* opens a **placeholder** that lists what it will hold (Appearance/theme, Terminal, Keys, Account). The palette entry also says *All settings…*. Font size, copy on select and the palette key moved out of the menu too (see Q3) | `#settings`, `#all-settings` (both files) |
| Remove "Favourites · quick start" from the sidebar | Removed. Favourites only appear at the top of the **New session** modal. The empty state also lost its three favourite cards; it now has one *New session…* button and a line saying favourites are in the picker | `workspace.html` sidebar, `#empty`, `#new` |
| Splits need their own tab strip, VS Code style | Splits are now **editor groups**. Each group has its own tab strip, its own ＋ (new session in this group) and group actions (⋯, ✕ close group). **Side by side** → two tab strips at the top (`#split`). **Stacked** → the lower group's tab strip sits in the middle (`#split-down`). The focused group has the accent line on its active tab and a lighter strip; the unfocused group has a darker strip, a grey line and a dimmed terminal, and its actions show only on hover. A 5 px sash between groups resizes them. The context menu gained *Move to other group*; the palette gained *Move tab to other group* and *Focus other group* | `#split`, `#split-down`, `#tab-menu`, `#palette` |
| (same) drag and drop | VS Code-style drop overlay on the target group. With one group: drop on an edge half to split (`#drop-zone`, *Split right · #3 opens in a new group*). With two groups: drop on the other group to **move** the tab there; an insertion marker shows the position on its tab strip (`#drop-move`). Live drag works in the mockup | `#drop-zone`, `#drop-move` |
| Tab and terminal header are redundant; remove the header | The pane header bar is gone, and **the tab is the header**. The tab shows the state dot, `#n image:tag`, the name, a compact **↑** badge for a newer image, ⇄ SSH when taken over and the pull **%** while starting. Full details are in a **hover card** on the tab (state, image + version, update, scratch, limits); see `#tab-hover`. The footer status bar carries the rest: state, uptime, where attached, scratch, the newer-image hint, and **which group is focused** (*▣ Group 2 of 2 · right*) | `#tab-hover`, footer |
| Footer with split | The footer always acts on the **focused group's active tab**; the group label on the right makes that explicit | footer |
| Idle/quota warnings become pop-ups near the "Mockup state" pill, so the terminal never resizes | Banners removed. Warnings are **floating toasts, bottom-right**, overlaying the terminal (the terminal size never changes). **Idle**: *#1 ansible:latest (deploy) stops in 25 min* with **Keep alive · open #1 in a tab** and *Let it stop*. **Quota**: *Home is 94% full* with a meter, **Manage storage…** and *Remind me at 98%*. Both have ✕. They stack upwards (`#toasts`) | `#idle`, `#quota`, `#toasts` |
| (same) no collisions | The yellow **Mockup state** pill moved to the **bottom-left**, over the sidebar. The MOTD stays centre-bottom, but it is centred in the space **left of** the warning column, so the two never overlap, even at 1024 px (`#toasts` shows MOTD + idle + quota together) | all |

Small fixes found during the self-check:

- The header search bar is narrower (`30vw`) so it no longer runs into the storage meter at 1024 px (this also happened in round 02).
- Below 1200 px the footer drops the *Ctrl+Shift+Space commands* hint, so the status text has room.
- Session #1 uptime is now **3d 2h** (it was 2h 14m, which didn't fit with "newer image published 2 days ago"). Home shows the same.

## Final edit (after review, same round)

The human asked for one last in-place tweak to `workspace.html` (request recorded in [FEEDBACK.md](FEEDBACK.md)). It **supersedes** the footer rows in the table above.

| Request | Change |
|---|---|
| Remove the text right of "Airlock" in the header (e.g. *#1 ansible:latest · deploy*) | The header context text is gone in every state. The header is now: logo · search bar · home meter · avatar. `home.html` is unchanged: its header only says *Home*, not session context. |
| Move Detach / Restart / Stop / Split from the footer to icon buttons where the favourites used to be (above *Home*), visible only while the session is active | **The footer is removed**, and the terminal area fills the full height. A compact **session actions** block sits in the sidebar above the Home / Image catalogue / Help links: a one-line caption (`● #1 ansible:latest deploy`) and five icon buttons, **⏏ Detach · ↻ Restart… · ■ Stop… │ ◫ Split right · ⬓ Split down**. Each has a tooltip with the label, a short explanation and the SSH equivalent where there is one (`Ctrl-g q`, `Ctrl-g r`). Restart shows a small **↑** when a newer image exists. |

Decisions:

- **What the buttons target:** the **focused group's active tab**, same as the old footer. With two groups the caption says which one (*#3 k8s-tools:latest · right group*); otherwise it shows the session name.
- **When they show:** only when that tab is a **running, attached** session. They're hidden in `empty`, `starting`, `pull-error` and `takeover`. They stay visible in `idle`, `quota` and `toasts`, because the focused tab is running there.
- **Split as two buttons** (right, down) rather than a ▾ menu: one click, no popup. With two groups open (the v1 maximum) both are **disabled**, with a tooltip saying to close a group first or drag the tab to the other group.
- **Collapsed sidebar:** the caption hides and the buttons **stack vertically** in the 48 px rail, with a thin divider before the split buttons (`#collapsed`, `workspace-collapsed-1024.png`).
- **Footer-only info:** the focused-group label (*▣ Group 2 of 2 · right*) moved into the caption. Uptime, where attached, scratch and the newer-image hint were already in the **tab hover card**, so they were dropped. *Ctrl+Shift+Space commands* is still in the search bar and in the terminal hint line.
- **Toasts** now sit 14 px above the bottom edge of the terminal area. Before, they sat above the footer. MOTD centre-bottom and the warning stack on the right still don't overlap at 1024 px.
- The mockup-only rule that moved the yellow state pill up when the sidebar was collapsed is gone, because there is no footer button row for it to avoid any more.

Re-shot: every `workspace-*.png` at 1440×900, the 1024×768 set plus a new `workspace-collapsed-1024.png`, and `index.png`. No JavaScript errors.

## Variants

| Variant | Idea | States |
|---|---|---|
| **home.html** | Round 02 home-simple: Resume, New session, Your sessions (n/3), home bar, SSH hint, MOTD toast. Avatar menu → *All settings…* | `normal`, `idle`, `quota`, `empty`, `palette`, `settings`, `all-settings` |
| **workspace.html** | Round 02 workspace-1 + editor groups, no terminal header, no sidebar favourites, warning toasts | `running`, `tab-hover`, `tab-menu`, `split`, `split-down`, `drop-zone`, `drop-move`, `palette`, `settings`, `all-settings`, `collapsed`, `new`, `new-deprecated`, `starting`, `pull-error`, `takeover`, `idle`, `quota`, `toasts`, `empty` |

Home links go to `workspace.html`, and the workspace's logo and ⌂ Home link go to `home.html`.

### Interaction notes for the implementer

- **One session, one tab.** Only one terminal can be attached to a session at a time, so a session can't be open in two groups. VS Code's "split = duplicate the editor" therefore becomes: *Split right/down* **moves** the tab into a new group. If it is the only tab in its group, the new group opens with a session picker (other running session, or New session).
- **Max 2 groups in v1** (see Q1). With two groups, edge drop zones are off and dropping on the other group moves the tab.
- Closing a group (✕ on its strip) detaches its tabs; the sessions keep running. Closing the last tab of a group closes the group.
- ＋ on a group's strip opens the New session modal; the new session opens **in that group** (the modal subtitle says so).
- **Toasts** never take keyboard focus away from the terminal. Warnings stay until dismissed or resolved (attaching #1 resolves the idle toast; freeing space resolves the quota toast). Planned re-show rules: idle reminds again at 5 min left; quota reminds at 98 %. The MOTD comes back only when the message changes.

## Self-check

Rendered with headless Chromium at **1440×900** for every state, plus **1024×768** for `running`, `split`, `split-down`, `drop-zone`, `drop-move`, `toasts`, `tab-menu`, `idle` (workspace) and `normal`, `quota` (home). Screenshots are in [screenshots/](screenshots/) as `<file>-<state>[-1024].png`, and `index.png` is the gallery. No JavaScript errors.

Checked: both split layouts at 1024 px (tab strips stay on one line, and the unfocused group's actions hide), MOTD and warning toasts side by side at 1024 px without overlap, the context menu and hover card anchored to the right tab, and the mockup pill not covering toasts.

## Open questions for the human

1. **Max groups:** is **2 groups** enough for v1, or do you want 3–4 (for example a 2×2 grid)? The session limit is 3, so more than 3 groups makes no sense.
2. **"Keep alive"** on the idle toast currently means *open #1 in a tab*, because v1 measures idle only as "no terminal attached" (§1.1). Do you want a separate *Extend by 8h* that doesn't attach? That would be a new policy feature (admin-configurable).
3. **Avatar menu:** should a quick **font size − / +** stay in the menu (handy when sharing a screen), or does everything go into *All settings…*?
4. **Toasts:** OK with the re-show rules (idle at 5 min, quota at 98 %)? Should we cap the stack (for example 3, with "+N more")?
5. Still open from round 02 (unanswered): Q3 `Ctrl+Shift+Space` and Ctrl-g in the web, Q4 landing page after login, Q6 closing a browser tab detaches without a warning + theme shared with SSH, Q7 SSH key management in the web UI.

## How to view / run

```bash
xdg-open mockups/web/user-main/round-03/index.html   # or double-click it; works offline
```
