# ssh-main-menu — round 02

**Surface:** cli · **Designer:** CLI Designer (agent) · **Date:** 2026-11-27

## Brief

The same end-to-end SSH flow as round 01 ([docs/02-ux-flows.md](../../../../docs/02-ux-flows.md) §1, §2.2–§2.5), now with an intro screen, themes and a Nordic-friendly detach key. Round 02 explores *within* one direction, "variant D", which combines the parts of A, B and C that you liked.

## Changes since previous round

Feedback: [round-01/FEEDBACK.md](../round-01/FEEDBACK.md). Follow-up answers came in chat.

| Change | Feedback it addresses |
|--------|-----------------------|
| New **intro screen** after login: *Resume #N* (last used) if you have sessions, otherwise *New session*; then New session, Your sessions, Options, Help, Quit. Letter hotkeys `r n s o ? q`. It's never skipped. | "missing a simplified intro screen" |
| **Your sessions** is variant A's table, unchanged (`Esc` goes back to the intro). | "I like the general feel of variant A" |
| **Split panes** (variant B) for list views: new-session image/tag picker, image catalogue, Options (categories \| settings), Help (topics \| text). | "B would be great for list/management views" |
| **Inside a session** it's variant C's minimal look: one dim hint line when you attach, which scrolls away, and no status bar. A key bar only appears after you press the prefix. | "When connected, I like variant C" |
| **Themes** in Options › Appearance: Default, Solarized, Nord, Gruvbox, Dracula, Monochrome. Each colour theme comes with **Rich** or **Muted** accents. Moving through the list recolours the whole screen live; `Enter` keeps it, `Esc` reverts. | "more colour… a theme picker" |
| **Detach is a prefix, `Ctrl-g` then `q`.** `Ctrl-g Ctrl-g` sends `Ctrl-g` to the program, `Ctrl-g l` lists sessions, `Ctrl-g ?` gives help. You can pick the prefix in Options › Detach key: `Ctrl-g`, `Ctrl-t`, `Ctrl-\`, `Ctrl-o`. `Ctrl-a/b/p/]` are shown but blocked. | "`Ctrl-\` is bad on Norwegian keyboards"; your idea of `Ctrl-a q`, but on a key that doesn't clash (see below) |

### Why `Ctrl-g` and not `Ctrl-a`

`Ctrl-a` is bash/readline *start-of-line* and the GNU screen prefix, and §2.4 of the docs says to avoid it. Checking every Ctrl+letter:
- c, d, h, i, j, m, s, q and z are terminal controls.
- a, b, e, f, k, n, p, r, u, w and y are everyday readline keys.
- x and o are nano's exit and save.
- v is vim's visual-block key.

Only **`Ctrl-g`** (just "cancel" in emacs/less) and **`Ctrl-t`** (rarely used *transpose*) are free. Both are the same physical key on Norwegian, Swedish, German and US layouts. Using a prefix also means a stray single press never detaches anyone.

> ⚠️ The docs describe a single detach key (Q6, "pressing it twice sends it through"). A prefix + `q` is a change to that. If it's approved, `docs/02-ux-flows.md` §2.4 and Q6 get updated.

## Variants

| Variant | Idea | Trade-off explored |
|---------|------|--------------------|
| D1 — Intro, centred | The logo, a greeting and a centred list of big menu items. *Resume* has a second line saying what it will open (name, state, "last used 2h ago", or an idle warning). | Calm and obvious, and you can't miss what Enter does. But the intro shows only one session; the rest are one key (`s`) away. |
| D2 — Intro + preview *(exploration)* | The same menu as a narrow column, with a **preview pane** on the right that follows the selection: your sessions (with the "last" one marked) on *Resume*/*Your sessions*, favourite images on *New session*, current theme and detach key on *Options*. | More informative on the first screen and closer to B. It's busier, and the menu labels have to be shorter. |

Everything apart from the intro screen is identical in D1 and D2.

### Terminal notes

- Designed for **80×24**; below 60×18 a "terminal too small" notice is shown.
- **256 colours** get the full themes. With **8/16 colours** it falls back to round 01's basic palette. **`NO_COLOR`** or the *Monochrome* theme uses bold, dim and reverse only. Meaning never relies on colour alone (`▶`, `●/○`, `!`, `✗`).
- **ASCII:** `--ascii` or `AIRLOCK_ASCII=1`. The block-letter logo becomes `A I R L O C K` (see `snapshots/home.ascii.txt`).
- The themes and accents need a real decision later: is the setting per user or per device, and does it carry over to the web UI?

### Implementation note (mockup only)

D1 imports round 01's `variant-a/main.py` (state machine, fake data, curses helpers), and D2 imports D1. Keep the folders where they are.

## How to view / run

Nothing to install: Python 3 standard library only.

```bash
cd mockups/cli/ssh-main-menu/round-02
python3 variant-d1/main.py                          # or variant-d2
python3 variant-d1/main.py --theme gruvbox --accent muted
NO_COLOR=1 python3 variant-d2/main.py

python3 variant-d1/main.py --snapshot list          # states
python3 variant-d1/main.py --snapshot home --theme dracula --ansi   # coloured, in your terminal
```

- **See all the colours without running anything:** open `variant-d1/themes.html` (or `-d2`) in a browser. It shows every theme × accent for the intro, Your sessions and Options. Regenerate it with `main.py --gallery > themes.html`.
- Plain-text screens: `variant-*/snapshots/*.txt`.

Demo hooks:
- `!` on the intro or in Your sessions cycles idle warning → takeover → error.
- Type `takeover` in the fake shell.
- `network-tools:1.3` fails to pull.
- A 4th session hits the limit.
