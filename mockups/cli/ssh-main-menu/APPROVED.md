# ssh-main-menu — APPROVED

**Approved:** [round 02, variant D1 — "Intro + themes"](round-02/variant-d1/) · 2026-11-27 · approved by the human in chat
**Feedback:** [round-02/FEEDBACK.md](round-02/FEEDBACK.md) (and [round-01/FEEDBACK.md](round-01/FEEDBACK.md) for how we got here)

Run it: `python3 mockups/cli/ssh-main-menu/round-02/variant-d1/main.py`. Reference screens are in [round-02/variant-d1/snapshots/](round-02/variant-d1/snapshots/), and the colours are in [round-02/variant-d1/themes.html](round-02/variant-d1/themes.html).

> The prototype is throwaway. Copy the behaviour, never the code.

## What was approved

| Area | Behaviour | Reference snapshot |
|------|-----------|--------------------|
| Intro screen | Shown after every interactive login, never skipped. Items: **Resume #N** (the session you used last; only when you have sessions), **New session**, **Your sessions (n/max)**, **Options**, **Help**, **Quit**. With no sessions, *New session* is first. Hotkeys `r n s o ? q`. Resume has a second line: name · state · "last used …", or the idle warning. MOTD and flash messages are centred below. | `home`, `home-empty`, `idle-warning`, `detached` |
| Your sessions | Round 01 variant A's table: `#`, image:tag, name, state (`●`/`○`), terminal, uptime, plus "newer image" and "! 25m left" markers, then a `[N] New session …` legend. `Esc` goes back to the intro. | `sessions` |
| List views | Split panes (from round 01 B): New session image \| tags, Image catalogue, Options categories \| settings, Help topics \| text. The focused pane has an accent border; the unfocused one is dim. | `new-image`, `new-tag`, `catalogue`, `options*`, `help` |
| New session | image → tag (`latest` preselected, deprecated tags flagged `!`) → optional name → *Starting…* with step list and pull progress → shell. A failed pull shows the failing step, a reference and `[R] Retry`. | `new-*`, `starting`, `error-pull` |
| Inside a session | Minimal (from round 01 C): one dim line on attach, `[airlock] #3 ansible:2.15 (lab) · Ctrl-g q detaches · Ctrl-g ? help`, then nothing but the shell. A key bar appears only after the prefix is pressed. | `shell`, `shell-prefix` |
| Detach | **Prefix `Ctrl-g`, then `q`.** `Ctrl-g Ctrl-g` sends `Ctrl-g` to the program, `Ctrl-g l` lists sessions, `Ctrl-g ?` gives help, and any other key gives a short "not an airlock key" note. Detach returns to the **intro** with *Resume* on the detached session. | `shell-prefix`, `detached` |
| Detach prefix setting | Options › Detach key: `Ctrl-g` (default), `Ctrl-t`, `Ctrl-\`, `Ctrl-o`. `Ctrl-a`, `Ctrl-b`, `Ctrl-p` and `Ctrl-]` are listed but blocked, with the reason. | `options-keys` |
| Themes | Options › Appearance: Default, Solarized, Nord, Gruvbox, Dracula, Monochrome. Each colour theme has **Rich** (coloured frame, bars, selection) or **Muted** (colour only on keys and states) accents. Default theme = Default + Rich. Colour values: `THEMES` and `style_spec()` in the prototype. | `options-theme`, `options-accent`, `themes.html` |
| Dialogs | Centred boxes over the current screen (restart, newer image, stop, remove, takeover, errors), with `!` for warnings and errors. Wording as in the snapshots. | `restart-newer-image`, `remove-confirm`, `stop-confirm`, `takeover`, `error` |
| Shortcuts | `ls` (aligned table, `--json` NDJSON), `resume [N]`, `new IMAGE[:TAG]`. Errors go to stderr with exit code 2 (3 = limit reached). | `shortcuts` |

## Tweaks agreed but not mocked up

The implementation must include these. They are **not** in the round-02 prototype.

1. **No live theme preview.** Moving through Theme/Accent only moves the cursor. **`Enter` applies** the highlighted theme or accent immediately (and saves it). The `(•)` mark shows the active value.
2. **Revert with `[R]`, not `Esc`.** In Appearance, `R` reverts to the theme and accent that were active when Options was opened. Show `[R] Revert` in the legend only after something has changed. (This is our reading of "[R] for revert". If the human meant "reset to the default theme", only the target changes.)
3. **`Esc` and `q` do the same thing while navigating:** go back one level (pane → category list → previous screen). Exceptions:
   - On the **intro**, `q` quits and `Esc` does nothing, so a stray Esc never logs you out.
   - In **text inputs** (session name), `q` is a letter and only `Esc` leaves.
   - In **dialogs**, `Esc`/`q` cancel.
   - In **Your sessions**, `q` now goes back to the intro like `Esc`. In the prototype it quits.
4. **Bottom-right corner of the border must be drawn.** The prototype skips the last screen cell, because curses raises an error when writing it. Draw it properly, for example with `insch`/`insstr` or by writing the cell and ignoring the error.

## Notes for the Implementer

- **Key handling:** read raw input (no ISIG), so `Ctrl-g`, `Ctrl-c` and `Ctrl-\` reach the gateway. In the session, the gateway intercepts only the chosen prefix; everything else is passed through byte for byte. The prefix state has **no timeout**.
- **`Ctrl-g` rationale:** of all Ctrl+letters, only `g` and `t` aren't used by the shell, nano, vim, tmux, screen or Docker, and both are on the same key on Nordic and US layouts. `Ctrl-\` needs AltGr on Nordic keyboards. Validate with real users (formerly Q6a).
- **Colours:** use 256 colours when available; with 8/16 colours fall back to a basic palette; with `NO_COLOR` or the *Monochrome* theme use bold, dim and reverse only. Meaning never depends on colour: always `▶`, `●/○`, `!`, `✗`.
- **ASCII fallback:** box drawing → `+-|`, the block-letter logo → `A I R L O C K`.
- **Sizes:** designed for 80×24. Below 60×18 show "terminal too small". Redraw on resize.
- **"Last used"** = the session whose terminal was attached most recently by this user (SSH or web).
- **States shown:** everything in `round-02/variant-d1/snapshots/`.
- **States not shown** (still to be designed in the implementation, in the same style):
  - image search when the catalogue is long
  - more than 3 sessions (scrolling table)
  - *custom image path* for `image:custom` users
  - the shared-directory UI
  - admin messages broadcast to users
- **Open questions:**
  - Is the theme a per-user setting shared with the web UI, or per device? (new **Q22**)
  - Does the web UI offer the same theme names?

## Changes to the design docs

This approval changed the documented UX, so these were updated in the same commit:

- `docs/02-ux-flows.md` (+ summary) v0.2 → v0.3:
  - §2.2 is now *Intro screen and Your sessions*.
  - §2.4 describes the prefix detach (`Ctrl-g q`).
  - New §2.7 *Options* covers themes, accents and the detach prefix.
- `docs/04-open-questions.md` (+ summary) v0.2 → v0.3:
  - Q6 is updated to the prefix model.
  - Q6a is decided: `Ctrl-g`.
  - New Q22: where the theme setting lives.
