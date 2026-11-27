# ssh-main-menu — round 01

**Surface:** cli · **Designer:** CLI Designer (agent) · **Date:** 2026-11-27

## Brief

The whole SSH experience after login, end to end ([docs/02-ux-flows.md](../../../../docs/02-ux-flows.md) §1, §2.2–§2.5):

- main menu: sessions, MOTD, quota, idle policy
- new session: image → tag (`latest` preselected) → optional name → *Starting…* → fake shell (`ls`, `whoami`, `pwd`, `hostname`, `exit`)
- detach key back to the menu (pressing it twice sends it to the program)
- resume, restart (including the *newer image available* prompt), stop, remove
- takeover message, idle-timeout warning, errors (session limit, failed pull, not responding)
- non-interactive shortcuts (`ls`, `resume N`, `new image:tag`) in `snapshots/shortcuts.txt`

## Changes since previous round

- First round.

## Variants

| Variant | Idea | Trade-off explored |
|---------|------|--------------------|
| A — Classic box | The docs' sketch made real: one framed screen, a session table, a `[N] New session` style legend, centred dialog boxes, a status bar in the shell. | Most familiar and closest to the docs. Everything is visible, but it's text-heavy, every step is a full screen, and dialogs cover the list. |
| B — Split panes | lazygit/k9s style: sessions on the left (ending in a `+ New session` row), details on the right, a one-line key bar. Images and tags are side-by-side columns. Short confirms (`stop`, `remove`, `restart`) are asked in the status line as `[y/N]`; big dialogs take over the right pane. The shell has a tmux-like tab bar listing every session. | Very informative (digest, scratch use, idle, detach key always visible) and you never lose the list. It needs more width, and two-line rows mean fewer sessions fit. |
| C — Palette *(partly exploration)* | Borderless, fzf/command-palette style. One list holds sessions *and* the images you can start. `/` searches everything (`ans 2.15` → `ansible:2.15`), Enter does the obvious thing, and `→` opens a small context menu (session actions, or tags for an image). Confirmations are plain full pages. **Exploration:** the detach key is a tmux-like **prefix** (`Ctrl-\ d` detaches, `Ctrl-\ Ctrl-\` sends it, `Ctrl-\ ?` gives help, `Ctrl-\ l` lists sessions), the shell has **no status bar**, and the optional name step is skipped. | Fastest for power users and calmest to look at. It's less discoverable, the prefix chord is not what the docs describe (Q6), and with no status bar it's easier to forget you're inside Airlock (the prompt still says so). |

### Detach key

All variants default to **`Ctrl-\`**. It isn't used by bash/readline, tmux, screen, Docker (`Ctrl-p Ctrl-q`), telnet (`Ctrl-]`), Cisco (`Ctrl-^`), OpenSSH (`~.`) or k9s. Its only common meaning is SIGQUIT, which the session never sees because Airlock intercepts it, and pressing it twice still sends it. It's configurable under **O → Settings**, where clashing keys (`Ctrl-a`, `Ctrl-b`, `Ctrl-p`, `Ctrl-]`) are shown but blocked.

- A and B: a single key. Press it once to detach; press it twice within 0.5 s to send it to the program.
- C: a prefix. `Ctrl-\` then `d`. There's no timing, and room for more in-session commands later.

### Terminal notes

- Every screen is designed for **80×24**. Below 60×18 a "terminal too small" notice is shown. Resizing redraws.
- **Monochrome / `NO_COLOR`:** nothing relies on colour alone. The selection uses `▶` plus reverse video, state uses `●`/`○`, warnings use `!` and errors `✗`.
- **ASCII fallback:** `--ascii` (or `AIRLOCK_ASCII=1`) maps box drawing and symbols to `+-|>*o#` etc. In B/C, `⏎` becomes `<` and `→` becomes `>`. See `snapshots/main.ascii.txt`.
- Keys: arrows **and** `j`/`k`/`g`/`G`, Enter, Esc, single letters. No mouse.

### Implementation note (mockup only)

B and C load variant A's `main.py` with `importlib` and subclass its `App`. They share the fake data, state machine, snapshot harness and curses loop, and only override layout and navigation. So `variant-a/main.py` must stay next to them. This is mockup plumbing, not a design decision.

## How to view / run

Nothing to install: Python 3 standard library only.

```bash
cd mockups/cli/ssh-main-menu/round-01
python3 variant-a/main.py          # or variant-b / variant-c, interactive
NO_COLOR=1 python3 variant-b/main.py
python3 variant-c/main.py --ascii

python3 variant-a/main.py --snapshot list       # states
python3 variant-a/main.py --snapshot takeover   # print one screen
python3 variant-a/main.py ls                    # simulated shortcut output
python3 variant-a/main.py new ansible:2.15      # shortcut straight into a session
```

Pre-rendered screens: `variant-*/snapshots/*.txt` (compare them side by side on GitHub).

Demo hooks, the same in all variants:

- In the menu, `!` cycles: idle warning → takeover → *not responding* error → clear.
- In the fake shell, type `takeover` to simulate someone opening the session from the web.
- Starting `network-tools:1.3` fails on purpose (pull timeout); `R` retries successfully.
- Starting a 4th session shows the session-limit error.
