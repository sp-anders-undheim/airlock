# Feedback — user-main round 01

> Recorded verbatim from chat by the Web Designer agent, 2026-11-27.

## Overall
- Favourite variant: A ("General winner, keep this design language")
- Direction for next round: A's design language; add home/start screens (C's layout in A's style) and workspace variants with B's tabs, footer, storage and palette.
- Variants for next round: 5 (home-simple, home-medium, home-complex, workspace-1, workspace-2)

## Variant A — Sidebar workspace
- General winner, keep this design language
- When doing the actual implementation replace icons with iconpack/svg
- Theme picker should be inside some sort of user setting when pressing your avatar/username
- Collapse sidebar button needs to be a tiny bit bigger
- Should support tabs similar to variant B, right click on tab for options:
  - Detach
  - Restart
  - Stop
  - Support for split tabs by right click or drag and drop tab header
- MOTD could probably pop up at the center-bottom and be dismissable.

## Variant B — Terminal-first tabs
- Like the simple home storage usage up top
- Command (ctrl-g) is a nice touch, this can be implemented top-centered. However we need to find a different shortcut, ctrl-g gives me the "word search" in browser.
- We can probably borrow the footer with buttons for detach, restart, stop and split

## Variant C — Launcher → full-screen terminal
- Not a big fan, but if we combined the general layout with the design language from variant A we could maybe create some sort of "home/start" screen

## Open questions (see README.md)
- Q-A (web palette/shortcut key): Ctrl-g conflicts with browser find; find a different shortcut (see Variant B).
- Q-B (theme per user, shared with SSH — Q22): not answered; theme picker moves into the user settings menu.
- Q-C (split panes in v1?): wanted (split via tab right-click or drag and drop of the tab header).
- Q-D (detached tab close behaviour): not answered.

## Approved?
- [ ] Yes, variant ___ (with tweaks below)
- Not yet. Round 02 requested.
