#!/usr/bin/env python3
r"""Airlock SSH main menu, round 02, variant D1: "Intro + themes".

Throwaway prototype. Fake data only, no network, no Docker, no SSH.
Python 3 standard library only (curses).

Combines round-01 feedback:
  - a simple, centred intro screen first (Resume last / New session /
    Your sessions / Options / Help / Quit)
  - "Your sessions" keeps variant A's table and feel
  - list views (image catalogue, new-session picker, Options, Help) use
    variant B's split panes
  - inside a session it's as quiet as variant C: one hint line on attach,
    no status bar
  - themes (Default, Solarized, Nord, Gruvbox, Dracula, Monochrome) with Rich or
    Muted accents, previewed live in Options
  - detach is a prefix: Ctrl-g then q (Ctrl-g Ctrl-g sends Ctrl-g)

It reuses the state machine, fake data and helpers of round 01 variant A
(../../round-01/variant-a/main.py) and overrides layout, navigation and colour.

  python3 main.py                        interactive
  python3 main.py ls | resume [N] | new IMAGE[:TAG]
  python3 main.py --snapshot <state>     plain-text screen (list: --snapshot list)
  options: --theme NAME --accent rich|muted --ansi --ascii --size WxH
  python3 main.py --gallery > themes.html   every theme, rendered as HTML

Demo hooks: "!" on the intro or in Your sessions cycles idle warning /
takeover / error. In the shell type "takeover". network-tools:1.3 fails to pull.
"""
import curses
import html
import importlib.util
import locale
import os
import sys
import textwrap
from pathlib import Path

sys.dont_write_bytecode = True
_A_PATH = (Path(__file__).resolve().parent.parent.parent / "round-01" /
           "variant-a" / "main.py")
_spec = importlib.util.spec_from_file_location("airlock_r01_variant_a", _A_PATH)
A = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(A)
A.ASCII_MAP.update({ord("⏎"): "<", ord("→"): ">", ord("←"): "<",
                    ord("▄"): "_", ord("▀"): "^"})
clip = A.clip
NAV = ("UP", "DOWN", "HOME", "END")
VIM = ("j", "k", "g", "G")

# --------------------------------------------------------------------------
# Detach prefix keys. Ctrl-g is the same physical key on every layout,
# unlike Ctrl-\ (AltGr on Nordic keyboards).
# --------------------------------------------------------------------------
PREFIX_OPTIONS = [
    ("Ctrl-g", "C-g", True, "default · same key on every layout"),
    ("Ctrl-t", "C-t", True, "rarely used (transpose chars)"),
    ("Ctrl-\\", "C-\\", True, "needs AltGr on Nordic keyboards"),
    ("Ctrl-o", "C-o", True, "clashes with nano 'save'"),
    ("Ctrl-a", "C-a", False, "blocked: bash line start, screen"),
    ("Ctrl-b", "C-b", False, "blocked: tmux"),
    ("Ctrl-p", "C-p", False, "blocked: Docker, bash history"),
    ("Ctrl-]", "C-]", False, "blocked: telnet escape"),
]

# --------------------------------------------------------------------------
# Themes: xterm-256 colour indices. bg None = the terminal's own background.
# --------------------------------------------------------------------------
THEMES = {
    "default": dict(label="Default", desc="your terminal colours + cyan",
                    bg=None, panel=237, fg=252, dim=245, accent=38,
                    accent2=81, sel=31, selfg=231, bar=24, barfg=231,
                    ok=71, warn=178, err=167, logo=(38, 31)),
    "solarized": dict(label="Solarized", desc="dark, calm blue and yellow",
                      bg=234, panel=235, fg=246, dim=241, accent=33,
                      accent2=37, sel=33, selfg=230, bar=33, barfg=230,
                      ok=64, warn=136, err=160, logo=(136, 166)),
    "nord": dict(label="Nord", desc="cool arctic blues",
                 bg=236, panel=238, fg=253, dim=245, accent=110,
                 accent2=109, sel=67, selfg=255, bar=67, barfg=255,
                 ok=144, warn=222, err=131, logo=(110, 67)),
    "gruvbox": dict(label="Gruvbox", desc="warm retro browns",
                    bg=235, panel=237, fg=223, dim=245, accent=214,
                    accent2=108, sel=214, selfg=235, bar=208, barfg=235,
                    ok=142, warn=214, err=167, logo=(214, 208)),
    "dracula": dict(label="Dracula", desc="purple and pink",
                    bg=236, panel=238, fg=253, dim=103, accent=141,
                    accent2=212, sel=141, selfg=236, bar=141, barfg=236,
                    ok=84, warn=228, err=203, logo=(212, 141)),
    "monochrome": dict(label="Monochrome", desc="no colour (as with NO_COLOR)",
                       mono=True),
}
ACCENTS = {"rich": "coloured bars and frames",
           "muted": "colour on keys and states"}

MONO = {  # name: (fg, bg, attrs); used for Monochrome and NO_COLOR
    "n": set(), "b": {"bold"}, "dim": {"dim"}, "title": {"bold"},
    "frame": set(), "sel": {"reverse", "bold"}, "bar": {"reverse"},
    "barkey": {"reverse", "bold"}, "key": {"bold"}, "ok": {"bold"},
    "warn": {"bold"}, "err": {"bold"}, "acc": {"bold"},
    "input": {"underline"}, "logo1": {"bold"}, "logo2": set(),
    "pane": {"dim"}, "psel": {"bold", "underline"},
}


def style_spec(theme, accent):
    """Style name -> (fg, bg, attrs), shared by curses, ANSI and HTML."""
    t = THEMES[theme]
    if t.get("mono"):
        return {k: (None, None, v) for k, v in MONO.items()}
    rich = accent == "rich"
    bg = t["bg"]

    def s(fg, b=None, *attrs):
        return (fg, bg if b is None else b, set(attrs))
    return {
        "n": s(t["fg"]), "b": s(t["fg"], None, "bold"), "dim": s(t["dim"]),
        "title": s(t["accent"] if rich else t["fg"], None, "bold"),
        "frame": s(t["accent"] if rich else t["dim"]),
        "sel": s(t["selfg"], t["sel"], "bold") if rich
        else s(t["fg"], t["panel"], "bold"),
        "bar": s(t["barfg"], t["bar"]) if rich else s(t["fg"], t["panel"]),
        "barkey": s(t["barfg"], t["bar"], "bold") if rich
        else s(t["accent"], t["panel"], "bold"),
        "key": s(t["accent2"] if rich else t["accent"], None, "bold"),
        "ok": s(t["ok"]), "warn": s(t["warn"], None, "bold"),
        "err": s(t["err"], None, "bold"),
        "acc": s(t["accent2"] if rich else t["accent"]),
        "input": s(t["fg"], t["panel"], "underline"),
        "logo1": s(t["logo"][0] if rich else t["accent"], None, "bold"),
        "logo2": s(t["logo"][1] if rich else t["dim"]),
        "pane": s(t["dim"]),
        "psel": s(t["fg"], t["panel"], "bold"),
    }


def xterm_hex(n):
    if n is None:
        return None
    base = ["000000", "800000", "008000", "808000", "000080", "800080",
            "008080", "c0c0c0", "808080", "ff0000", "00ff00", "ffff00",
            "0000ff", "ff00ff", "00ffff", "ffffff"]
    if n < 16:
        return "#" + base[n]
    if n < 232:
        n -= 16
        lv = [0, 95, 135, 175, 215, 255]
        return "#%02x%02x%02x" % (lv[n // 36], lv[n // 6 % 6], lv[n % 6])
    g = 8 + (n - 232) * 10
    return "#%02x%02x%02x" % (g, g, g)


def segments(canvas, y):
    x = 0
    while x < canvas.w:
        s = canvas.st[y][x]
        x2 = x
        while x2 < canvas.w and canvas.st[y][x2] == s:
            x2 += 1
        yield s, "".join(canvas.ch[y][x:x2])
        x = x2


def to_ansi(canvas, spec):
    sgr = {"bold": "1", "dim": "2", "underline": "4", "reverse": "7"}
    out = []
    for y in range(canvas.h):
        line = ""
        for name, seg in segments(canvas, y):
            fg, bg, attrs = spec.get(name, spec["n"])
            codes = ["0"] + [sgr[a] for a in sorted(attrs)]
            if fg is not None:
                codes.append(f"38;5;{fg}")
            if bg is not None:
                codes.append(f"48;5;{bg}")
            line += f"\x1b[{';'.join(codes)}m{seg}"
        out.append(line + "\x1b[0m")
    return "\n".join(out)


def to_html(canvas, spec, ascii_mode=False):
    dfg, dbg = "#d0d0d0", "#1c1c1c"   # a typical dark terminal
    rows = []
    for y in range(canvas.h):
        row = ""
        for name, seg in segments(canvas, y):
            fg, bg, attrs = spec.get(name, spec["n"])
            f, b = xterm_hex(fg) or dfg, xterm_hex(bg) or dbg
            if "reverse" in attrs:
                f, b = b, f
            css = f"color:{f};background:{b}"
            if "bold" in attrs:
                css += ";font-weight:bold"
            if "dim" in attrs:
                css += ";opacity:.6"
            if "underline" in attrs:
                css += ";text-decoration:underline"
            if ascii_mode:
                seg = seg.translate(A.ASCII_MAP)
            row += f'<span style="{css}">{html.escape(seg)}</span>'
        rows.append(row)
    return "\n".join(rows)


def wrap(lines, width):
    out = []
    for line in lines:
        ind = " " * (len(line) - len(line.lstrip()))
        out += textwrap.wrap(line, width, subsequent_indent=ind) or [""]
    return out


OPT_CATS = ["Appearance", "Detach key", "Limits & policy", "About"]
HELP = {
    "Getting started": [
        "Airlock gives you containers with approved tools. Each one is a "
        "session: it keeps running when you disconnect.",
        "",
        "Resume (r) jumps back into the session you used last. New "
        "session (n) picks an image; the latest tag is preselected.",
        "",
        "Your home (~) is shared by all your sessions and kept forever. "
        "/scratch belongs to one session and is wiped on restart.",
    ],
    "Inside a session": [
        "{d} q      detach; the session keeps running",
        "{d} l      list your sessions",
        "{d} ?      help",
        "{d} {d}  send {d} to the program",
        "",
        "exit in the shell ends the attachment; the idle policy then "
        "decides when the session stops.",
        "",
        "The prefix can be changed in Options > Detach key.",
    ],
    "Shortcuts": [
        "Skip the menu from your own terminal:",
        "",
        "ssh -t alice@airlock resume      last session",
        "ssh -t alice@airlock resume 2    session #2",
        "ssh -t alice@airlock new ansible:2.15",
        "ssh alice@airlock ls             script-friendly list",
    ],
    "Files": [
        "sftp alice@airlock puts files in your home (~). No session needs "
        "to be running.",
        "",
        "Inside a session, pull from Git or the artifact store as usual.",
    ],
    "Idle & limits": [
        "You can have 3 sessions. A session with no terminal attached "
        "stops after 8 h (idle-timeout 8h). You get a warning on the intro "
        "screen 30 min before.",
        "",
        "Stopped sessions keep home and scratch. Remove deletes the "
        "container and its scratch, never your home.",
    ],
}


BaseApp = A.App   # main() later points A.App at the D class


class AppD(BaseApp):
    VARIANT = "D1"
    ascii = False

    def __init__(self):
        super().__init__()
        self.mode = "home"
        self.back = "home"
        self.home_sel = 0
        self.last_id = 1
        self.theme, self.accent = "default", "rich"
        self.preview = None
        self.pending = None
        self.prefix = False
        self.opt_cat = self.opt_sel = 0
        self.opt_focus = "L"
        self.help_sel = 0

    @property
    def detach_name(self):
        return PREFIX_OPTIONS[self.detach_i][0]

    @property
    def detach_key(self):
        return PREFIX_OPTIONS[self.detach_i][1]

    def look(self):
        return self.preview or (self.theme, self.accent)

    # ---- intro ------------------------------------------------------------
    def last_session(self):
        return next((s for s in self.sessions if s["id"] == self.last_id),
                    self.sessions[0] if self.sessions else None)

    def home_items(self):
        last = self.last_session()
        items = [("resume", last)] if last else []
        items += [("new", None), ("sessions", None), ("options", None),
                  ("help", None), ("quit", None)]
        return items

    HOT = {"r": "resume", "n": "new", "s": "sessions", "o": "options",
           "?": "help", "h": "help", "q": "quit"}

    def key_home(self, k):
        its = self.home_items()
        if k in NAV + VIM:
            self.home_sel = self.nav(k, len(its), self.home_sel)
            return
        kind = None
        if k in ("ENTER", "RIGHT", "l"):
            kind = its[min(self.home_sel, len(its) - 1)][0]
        elif len(k) == 1 and k.lower() in self.HOT:
            kind = self.HOT[k.lower()]
        elif k == "C-d":
            kind = "quit"
        elif k == "!":
            self.demo_cycle()
        if kind:
            self.flash = None
            self.go(kind)

    def go(self, kind):
        self.back = self.mode
        if kind == "resume" and self.last_session():
            self.act_attach(self.last_session())
        elif kind == "new":
            self.act_new()
        elif kind == "sessions":
            self.mode = "main"
        elif kind == "options":
            self.mode, self.opt_focus = "options", "L"
        elif kind == "help":
            self.mode = "help"
        elif kind == "quit":
            self.quit = True

    # ---- routing back to where you came from ------------------------------
    def act_new(self):
        if self.mode in ("home", "main"):
            self.back = self.mode
        super().act_new()

    def key_main(self, k):
        if k in ("ESC", "LEFT"):
            self.mode, self.flash = "home", None
            return
        if len(k) == 1 and k.lower() in "ho?":
            self.back = "main"
            self.mode = "options" if k.lower() == "o" else "help"
            self.opt_focus = "L"
            return
        if len(k) == 1 and k.lower() in "if":
            self.back = "main"
        super().key_main(k)

    def key_new_image(self, k):
        if k in ("ESC", "LEFT", "h"):
            self.mode, self.flash = self.back, None
            self.catalogue_only = False
            return
        super().key_new_image(k)

    def key_starting(self, k):
        super().key_starting(k)
        if self.mode == "main" and self.back == "home":
            self.mode = "home"

    def finish_start(self):
        super().finish_start()
        if self.mode == "main" and self.back == "home":
            self.mode = "home"

    def set_idle_warning(self):
        super().set_idle_warning()
        self.flash = None   # the intro already says it twice

    def demo_cycle(self):
        super().demo_cycle()
        if self.mode == "main" and self.back == "home":
            self.mode = "home"

    # ---- session: minimal, prefix key -------------------------------------
    def enter_shell(self, s, takeover_from=None):
        super().enter_shell(s, takeover_from)
        self.last_id = s["id"]
        self.prefix = False
        d = self.detach_name
        name = f" ({s['name']})" if s["name"] else ""
        self.scroll = [x for x in self.scroll if x.startswith("[airlock] Took")]
        self.scroll += [f"[airlock] #{s['id']} {self.ref(s)}{name} · "
                        f"{d} q detaches · {d} ? help", ""]

    def detach(self, reason="detach"):
        super().detach(reason)
        self.mode = "home"
        self.home_sel = 0
        self.prefix = False

    def key_shell(self, k):
        d = self.detach_name
        if self.prefix:
            self.prefix = False
            if k == self.detach_key:
                self.status_flash = f"sent {d} to the program"
            elif k in ("q", "Q"):
                self.detach()
            elif k == "l":
                self.scroll.append("[airlock] " + "   ".join(
                    f"#{s['id']} {self.ref(s)}"
                    f"{' (this one)' if s is self.cur else ''}"
                    for s in self.sessions))
            elif k == "?":
                self.scroll += [
                    f"[airlock] {d} q  detach (session keeps running)",
                    f"[airlock] {d} l  list sessions    {d} {d}  send {d}"]
            elif k != "ESC":
                self.status_flash = f"{d} {k}: not an airlock key ({d} ? " \
                                    "lists them)"
            return
        if k == self.detach_key:
            self.prefix, self.status_flash = True, None
            return
        self.status_flash = None
        BaseApp.key_shell(self, k)

    # ---- Options and Help ---------------------------------------------------
    def opt_rows(self):
        if self.opt_cat == 0:
            return [("theme", n) for n in THEMES] + \
                   [("accent", a) for a in ACCENTS]
        if self.opt_cat == 1:
            return [("key", i) for i in range(len(PREFIX_OPTIONS))]
        return []

    def key_options(self, k):
        if self.opt_focus == "L":
            if k in NAV + VIM:
                self.opt_cat = self.nav(k, len(OPT_CATS), self.opt_cat)
                self.flash = None
            elif k in ("ENTER", "RIGHT", "l") and self.opt_rows():
                self.opt_focus = "R"
                self.pending = (self.theme, self.accent)
                self.opt_sel = list(THEMES).index(self.theme) \
                    if self.opt_cat == 0 else self.detach_i
                self.flash = None
            elif k in ("ESC", "LEFT", "h", "q"):
                self.mode, self.flash = self.back, None
            return
        rows = self.opt_rows()
        if k in NAV + VIM:
            self.opt_sel = self.nav(k, len(rows), self.opt_sel)
            kind, v = rows[self.opt_sel]
            if kind == "theme":
                self.pending = (v, self.pending[1])
            elif kind == "accent":
                self.pending = (self.pending[0], v)
            if self.opt_cat == 0:
                self.preview = self.pending
        elif k in ("ESC", "LEFT", "h"):
            self.preview, self.opt_focus, self.flash = None, "L", None
        elif k == "ENTER" and self.opt_cat == 0:
            self.theme, self.accent = self.pending
            self.preview, self.opt_focus = None, "L"
            t = THEMES[self.theme]
            self.flash = ("ok", f"Theme {t['label']}" + (
                "" if t.get("mono") else f", {self.accent} accents") +
                ". Saved for your account.")
        elif k == "ENTER" and self.opt_cat == 1:
            opt = PREFIX_OPTIONS[self.opt_sel]
            if opt[2]:
                self.detach_i, self.opt_focus = self.opt_sel, "L"
                self.flash = ("ok", f"Detach is now {opt[0]} then q.")
            else:
                self.flash = ("err", f"{opt[0]} can't be used: "
                                     f"{opt[3][9:]}.")

    def key_help(self, k):
        if k in NAV + VIM:
            self.help_sel = self.nav(k, len(HELP), self.help_sel)
        elif k in ("ESC", "LEFT", "h", "q", "?"):
            self.mode = self.back

    # ---- frame --------------------------------------------------------------
    def crumb(self):
        if self.mode in ("new-image", "new-tag") and self.catalogue_only:
            return "Image catalogue"
        if self.mode == "starting" and self.start:
            return self.start["verb"]
        return {"main": "Your sessions", "new-image": "New session",
                "new-tag": "New session", "new-name": "New session",
                "options": "Options", "help": "Help"}.get(self.mode, "")

    def render_frame(self, c):
        w, h = c.w, c.h
        cr = self.crumb()
        c.box(0, 0, h, w, "Airlock" + (f" › {cr}" if cr else ""), A.USER,
              style="frame")
        used = round(A.HOME_USED / A.HOME_TOTAL * 10)
        c.put(h - 2, 3, f"Home {A.HOME_USED} / {A.HOME_TOTAL:.0f} GiB ", "dim")
        c.put(h - 2, 20, "█" * used, "acc")
        c.put(h - 2, 20 + used, "░" * (10 - used), "dim")
        c.rput(h - 2, w - 3, f"Detach: {self.detach_name} q", "dim")

    def legend(self, c, y, items, cols=3):
        if self.mode == "main":
            items = [("Esc", "Back to intro") if key == "Q" else (key, lab)
                     for key, lab in items]
        super().legend(c, y, items, cols)

    def pane_geo(self, c):
        lw = 24
        return 2, c.h - 6, 2, lw, 2 + lw, c.w - 4 - lw

    def panes(self, c, lt, rt, focus="L"):
        top, ph, lx, lw, rx, rw = self.pane_geo(c)
        for x, wd, title, f in ((lx, lw, lt, "L"), (rx, rw, rt, "R")):
            on = focus == f
            c.box(top, x, ph, wd, title, style="frame" if on else "pane",
                  tstyle="title" if on else "dim")

    def pane_row(self, c, y, x, wd, text, on, focused, style="n"):
        st = ("sel" if focused else "psel") if on else style
        c.fill(y, x, wd, st)
        c.put(y, x + 1, clip(("▶ " if on else "  ") + text, wd - 1), st)

    def bottom(self, c, items, cols=3):
        if self.flash and self.mode != "home":
            c.put(c.h - 3, 4, clip(self.flash[1], c.w - 8), self.flash[0])
        BaseApp.legend(self, c, c.h - 4, items, cols)

    # ---- intro (D1: centred) -------------------------------------------------
    LOGO = ["▄▀█ █ █▀█ █   █▀█ █▀▀ █▄▀", "█▀█ █ █▀▄ █▄▄ █▄█ █▄▄ █ █"]

    def draw_logo(self, c, y, x=None):
        lines = ["A I R L O C K", ""] if self.ascii else self.LOGO
        for i, line in enumerate(lines):
            xx = (c.w - len(line)) // 2 if x is None else x
            c.put(y + i, xx, line, "logo1" if i == 0 else "logo2")

    def home_label(self, kind, s):
        n = len(self.sessions)
        return {"resume": (f"Resume #{s['id']} {self.ref(s)}" if s else "",
                           "r"),
                "new": ("New session", "n"),
                "sessions": (f"Your sessions ({n}/{A.MAX_SESSIONS})", "s"),
                "options": ("Options", "o"), "help": ("Help", "?"),
                "quit": ("Quit", "q")}[kind]

    def home_sub(self, kind, s):
        if kind == "resume":
            if s["idle"] == "7h 35m":
                return "! stops in 25 min unless you attach", "warn"
            if s["state"] != "running":
                return f"{s['name'] or 'no name'} · stopped · Enter starts " \
                       "it", "dim"
            ago = "just now" if s["idle"] in ("0m", "") else \
                f"{s['idle']} ago"
            return f"{s['name'] or 'no name'} · running · last used {ago}", \
                "dim"
        if kind == "new" and not self.sessions:
            return "pick an image; latest tag preselected", "dim"
        if kind == "new" and len(self.sessions) >= A.MAX_SESSIONS:
            return f"all {A.MAX_SESSIONS} slots in use", "dim"
        return None

    def home_list(self, c, x, y, bw):
        its = self.home_items()
        self.home_sel = min(self.home_sel, len(its) - 1)
        gap_after = 1 if self.sessions else 0
        for i, (kind, s) in enumerate(its):
            on = i == self.home_sel
            label, hk = self.home_label(kind, s)
            st = "sel" if on else ("b" if i <= gap_after else "n")
            c.fill(y, x, bw, st)
            c.put(y, x + 1, ("▶ " if on else "  ") + clip(label, bw - 6), st)
            c.rput(y, x + bw - 1, hk, st if on else "key")
            y += 1
            sub = self.home_sub(kind, s)
            if sub:
                c.put(y, x + 4, clip(sub[0], bw - 5), sub[1])
                y += 1
            if i == gap_after:
                y += 1
        return y

    def render_home(self, c):
        w, h = c.w, c.h
        self.draw_logo(c, 2)
        greet = (f"Welcome back, {A.USER}" if self.sessions
                 else f"Welcome, {A.USER}")
        c.put(5, (w - len(greet)) // 2, greet, "b")
        if self.banner:
            b = clip(self.banner[1], w - 6)
            c.put(6, (w - len(b)) // 2, b, self.banner[0])
        bw = 46
        self.home_list(c, (w - bw) // 2, 8, bw)
        motd = clip("Message of the day: " + A.MOTD, w - 6)
        c.put(h - 6, (w - len(motd)) // 2, motd, "dim")
        if self.flash:
            f = clip(self.flash[1], w - 6)
            c.put(h - 5, (w - len(f)) // 2, f, self.flash[0])
        hint = "↑↓ move   ⏎ select   or press the letter"
        c.put(h - 4, (w - len(hint)) // 2, hint, "dim")

    # ---- image picker / catalogue (B's panes) ---------------------------------
    def render_new_image(self, c, focus="L"):
        top, ph, lx, lw, rx, rw = self.pane_geo(c)
        imgs = self.sorted_images()
        img = imgs[self.img_sel]
        c.put(1, 3, "Approved images" if self.catalogue_only else
              f"Session {len(self.sessions) + 1} of {A.MAX_SESSIONS}: "
              "pick an image, then a tag", "dim")
        self.panes(c, "Images", f"{img['name']} · tags", focus)
        y = top + 1
        for kind, v in self.image_rows():
            if kind == "hdr":
                c.put(y, lx + 2, v, "dim")
            else:
                self.pane_row(c, y, lx + 1, lw - 2,
                              ("★ " if v["fav"] else "  ") + v["name"],
                              v is img, focus == "L")
            y += 1
        x, iw = rx + 2, rw - 4
        y = top + 1
        for i, (tag, note) in enumerate(img["tags"]):
            on = focus == "R" and i == self.tag_sel
            dep = "deprecated" in note
            self.pane_row(c, y, rx + 1, rw - 2, f"{tag:<9}", on, True)
            if note:
                c.put(y, x + 11, clip(("! " if dep else "") + note, iw - 11),
                      "sel" if on else ("warn" if dep else "dim"))
            y += 1
        y += 1
        for line in wrap([img["desc"]], iw):
            c.put(y, x, line)
            y += 1
        y += 1
        if focus == "L":
            hint = "latest is preselected: ⏎ twice starts it."
        elif img["tags"][self.tag_sel][0] == "latest":
            hint = "Moving tag: a restart can offer a newer version."
        else:
            hint = "Pinned tag: a restart reuses exactly this version."
        for line in wrap([hint], iw):
            c.put(y, x, line, "dim")
            y += 1
        if focus == "L":
            self.bottom(c, [("Enter", "Tags"), ("f", "★ Favourite"),
                            ("Esc", "Back")])
        else:
            self.bottom(c, [("Enter", "Continue"), ("↑↓", "Tag"),
                            ("Esc", "Images")])

    def render_new_tag(self, c):
        self.render_new_image(c, focus="R")

    # ---- Options (panes) ------------------------------------------------------
    def render_options(self, c):
        top, ph, lx, lw, rx, rw = self.pane_geo(c)
        c.put(1, 3, "Your personal settings, saved for your account.", "dim")
        self.panes(c, "Options", OPT_CATS[self.opt_cat], self.opt_focus)
        for i, name in enumerate(OPT_CATS):
            self.pane_row(c, top + 1 + i, lx + 1, lw - 2, name,
                          i == self.opt_cat, self.opt_focus == "L")
        x, y, iw = rx + 2, top + 1, rw - 4
        [self.opt_appearance, self.opt_keys, self.opt_policy,
         self.opt_about][self.opt_cat](c, x, y, iw, rx)
        if self.opt_focus == "L":
            self.bottom(c, [("Enter", "Change"), ("↑↓", "Category"),
                            ("Esc", "Back")])
        elif self.opt_cat == 0:
            self.bottom(c, [("↑↓", "Preview live"), ("Enter", "Keep"),
                            ("Esc", "Revert")])
        else:
            self.bottom(c, [("Enter", "Use this key"), ("Esc", "Back")])

    def opt_appearance(self, c, x, y, iw, rx):
        focus = self.opt_focus == "R"
        cur = self.pending if focus else (self.theme, self.accent)
        mono = THEMES[cur[0]].get("mono")
        rows = self.opt_rows()
        c.put(y, x, "Theme", "title")
        y += 1
        for i, (kind, v) in enumerate(rows):
            if kind == "accent" and rows[i - 1][0] == "theme":
                y += 1
                c.put(y, x, "Accents", "title")
                y += 1
            on = focus and i == self.opt_sel
            chosen = cur[0] == v if kind == "theme" else cur[1] == v
            label = THEMES[v]["label"] if kind == "theme" else v.title()
            desc = THEMES[v]["desc"] if kind == "theme" else (
                "n/a for Monochrome" if mono else ACCENTS[v])
            st = "dim" if kind == "accent" and mono else "n"
            self.pane_row(c, y, rx + 1, iw + 2,
                          f"{'(•)' if chosen else '( )'} {label:<11}", on,
                          True, st)
            c.put(y, x + 18, clip(desc, iw - 18),
                  "sel" if on else "dim")
            y += 1
        y += 1
        c.put(y, x, "Sample", "dim")
        x2 = x + 8
        for txt, st in (("● running", "ok"), ("! 25m left", "warn"),
                        ("✗ failed", "err"), ("[N]", "key")):
            c.put(y, x2, txt, st)
            x2 += len(txt) + 2
        c.put(y + 1, x + 8, " ▶ selected row ", "sel")
        c.put(y + 1, x + 26, " bar ", "bar")

    def opt_keys(self, c, x, y, iw, rx):
        d = self.detach_name
        for line in wrap([f"Inside a session press the prefix, then q to "
                          f"detach. Prefix twice sends it to the program. "
                          f"Now: {d} q."], iw):
            c.put(y, x, line, "dim")
            y += 1
        y += 1
        for i, (label, _, ok, note) in enumerate(PREFIX_OPTIONS):
            on = self.opt_focus == "R" and i == self.opt_sel
            mark = "(•)" if i == self.detach_i else ("( )" if ok else " - ")
            self.pane_row(c, y, rx + 1, iw + 2, f"{mark} {label:<7}", on, True,
                          "n" if ok else "dim")
            c.put(y, x + 14, clip(note, iw - 14),
                  "sel" if on else ("dim" if ok else "err"))
            y += 1

    def opt_policy(self, c, x, y, iw, rx):
        rows = [("Sessions", f"{len(self.sessions)} of {A.MAX_SESSIONS}"),
                ("Idle", f"{A.POLICY}: a session with no"),
                ("", "terminal attached stops after 8 h"),
                ("Home", f"{A.HOME_USED} / {A.HOME_TOTAL:.0f} GiB, kept "
                         "forever"),
                ("Scratch", "10 GiB per session, wiped on"),
                ("", "restart and remove")]
        for k, v in rows:
            c.put(y, x, k, "dim")
            c.put(y, x + 10, clip(v, iw - 10))
            y += 1
        c.put(y + 1, x, "Set by your admin.", "dim")

    def opt_about(self, c, x, y, iw, rx):
        for k, v in (("Server", "airlock.example.com"),
                     ("You", f"{A.USER} from 10.20.4.17"),
                     ("Mockup", f"round 02, variant {self.VARIANT}")):
            c.put(y, x, k, "dim")
            c.put(y, x + 10, v)
            y += 1

    # ---- Help (panes) ---------------------------------------------------------
    def render_help(self, c):
        top, ph, lx, lw, rx, rw = self.pane_geo(c)
        topics = list(HELP)
        self.panes(c, "Help", topics[self.help_sel], "L")
        for i, name in enumerate(topics):
            self.pane_row(c, top + 1 + i, lx + 1, lw - 2, name,
                          i == self.help_sel, True)
        d = self.detach_name
        lines = [x.replace("{d}", d) for x in HELP[topics[self.help_sel]]]
        for i, line in enumerate(wrap(lines, rw - 4)[:ph - 2]):
            c.put(top + 1 + i, rx + 2, line)
        self.bottom(c, [("↑↓", "Topic"), ("Esc", "Back")])

    # ---- shell (C's minimal look) --------------------------------------------
    def render_shell(self, c):
        w, h = c.w, c.h
        bottom = 1 if (self.prefix or self.status_flash) else 0
        lines = []
        for line in self.scroll + [self.prompt() + self.inp]:
            while len(line) > w:
                lines.append(line[:w])
                line = line[w:]
            lines.append(line)
        lines = lines[-(h - bottom):]
        for i, line in enumerate(lines):
            c.put(i, 0, line, "dim" if line.startswith("[airlock]") else "n")
        if len(lines[-1]) < w:
            c.put(len(lines) - 1, len(lines[-1]), "█")
        d = self.detach_name
        if self.prefix:
            c.fill(h - 1, 0, w, "bar")
            x = 0
            for key, label in [("airlock ›", ""), ("q", "detach"),
                               ("l", "sessions"), ("?", "help"),
                               (d, f"send {d}"), ("Esc", "cancel")]:
                c.put(h - 1, x, f" {key}", "barkey")
                if label:
                    c.put(h - 1, x + len(key) + 1, f" {label} ", "bar")
                x += len(key) + len(label) + (3 if label else 1)
        elif self.status_flash:
            c.put(h - 1, 0, f"[airlock] {self.status_flash}", "dim")


# --------------------------------------------------------------------------
# Snapshot states
# --------------------------------------------------------------------------
def setup_d(a, state):
    keys = {
        "home": "", "sessions": "s", "new-image": "n", "new-tag": "n ENTER",
        "new-name": "n ENTER j j ENTER l a b", "catalogue": "s i",
        "options": "o", "options-theme": "o ENTER j j",
        "options-accent": "o ENTER G", "options-keys": "o j ENTER",
        "help": "? j", "restart-newer-image": "s r",
        "remove-confirm": "s j d", "stop-confirm": "s s",
    }
    if state in keys:
        for k in keys[state].split():
            a.key(k)
    elif state == "home-empty":
        a.sessions.clear()
    elif state == "idle-warning":
        a.set_idle_warning()
    elif state == "shell-prefix":
        A.setup(a, "shell")
        a.key(a.detach_key)
    elif state == "detached":
        A.setup(a, "shell")
        a.key(a.detach_key)
        a.key("q")
    elif state == "error":
        A.add_s3(a, "k8s-tools", "1.30", "", "detached")
        a.key("n")
    else:
        A.setup(a, state)


STATES = ["home", "home-empty", "idle-warning", "sessions", "new-image",
          "new-tag", "new-name", "starting", "error-pull", "shell",
          "shell-prefix", "detached", "takeover", "restart-newer-image",
          "remove-confirm", "stop-confirm", "error", "catalogue", "options",
          "options-theme", "options-accent", "options-keys", "help",
          "too-small", "shortcuts"]
GALLERY_STATES = ["home", "sessions", "options-theme"]


def shortcuts_d():
    d = PREFIX_OPTIONS[0][0]
    u = f"{A.USER}@airlock"
    return "\n".join([
        f"$ ssh {u}                        # intro screen",
        "",
        f"$ ssh {u} ls",
        A.ls_text(A.SESSIONS),
        "",
        f"$ ssh {u} ls --json",
        A.ls_text(A.SESSIONS, "json"),
        "",
        f"$ ssh -t {u} resume             # last used: #1",
        f"airlock: attached to #1 ansible:latest (deploy). {d} q detaches.",
        f"{A.USER}@ansible:latest #1 ~ $",
        "",
        f"$ ssh -t {u} new ansible:2.15",
        "airlock: #3 ansible:2.15 · pulling 340 MB … starting … ready",
        f"airlock: {d} q detaches.",
        f"{A.USER}@ansible:2.15 #3 ~ $",
        "",
        f"$ ssh -t {u} resume 5; echo $?",
        "airlock: no session #5. You have #1, #2.",
        "2",
    ])


# --------------------------------------------------------------------------
# Rendering entry points
# --------------------------------------------------------------------------
def make_app(cls, state, theme=None, accent=None):
    a = cls()
    if theme:
        a.theme = theme
    if accent:
        a.accent = accent
    setup_d(a, state)
    return a


def gallery(cls):
    out = ["<!doctype html><meta charset=utf-8>",
           f"<title>Airlock round 02 variant {cls.VARIANT}: themes</title>",
           "<style>body{background:#111;color:#ccc;font:14px sans-serif}"
           "pre{font:13px/1.15 'DejaVu Sans Mono',Menlo,Consolas,monospace;"
           "margin:0;display:inline-block;border:1px solid #333}"
           ".row{display:flex;gap:16px;flex-wrap:wrap;margin:8px 0 24px}"
           "h2{margin:24px 0 4px}</style>",
           f"<h1>Variant {cls.VARIANT}: every theme × accent</h1>",
           "<p>Generated by <code>main.py --gallery</code>. Default uses the "
           "terminal background, shown here as #1c1c1c.</p>"]
    for name, t in THEMES.items():
        for accent in (["rich"] if t.get("mono") else ["rich", "muted"]):
            out.append(f"<h2>{t['label']}" +
                       ("" if t.get("mono") else f" · {accent}") + "</h2>")
            out.append('<div class="row">')
            spec = style_spec(name, accent)
            for st in GALLERY_STATES:
                a = make_app(cls, st, name, accent)
                out.append(f"<pre title='{st}'>"
                           f"{to_html(a.render(80, 24), spec)}</pre>")
            out.append("</div>")
    return "\n".join(out)


def curses_styles(look, color):
    theme, accent = look
    if color and curses.COLORS >= 256 or THEMES[theme].get("mono") \
            or not color:
        spec = style_spec("monochrome" if not color else theme, accent)
    else:   # 8/16 colours: fall back to variant A's basic palette
        st = A.init_styles(True)
        st.update(logo1=st["title"], logo2=st["acc"], pane=st["dim"],
                  psel=st["b"])
        return st
    attr = {"bold": curses.A_BOLD, "dim": curses.A_DIM,
            "reverse": curses.A_REVERSE, "underline": curses.A_UNDERLINE}
    out, pairs = {}, {}
    for name, (fg, bg, attrs) in spec.items():
        a = 0
        for at in attrs:
            a |= attr[at]
        if fg is not None or bg is not None:
            key = (fg, bg)
            if key not in pairs:
                pairs[key] = len(pairs) + 1
                curses.init_pair(pairs[key], -1 if fg is None else fg,
                                 -1 if bg is None else bg)
            a |= curses.color_pair(pairs[key])
        out[name] = a
    return out


def curses_main(stdscr, app, ascii_mode):
    A.KEYMAP_INT = {curses.KEY_UP: "UP", curses.KEY_DOWN: "DOWN",
                    curses.KEY_LEFT: "LEFT", curses.KEY_RIGHT: "RIGHT",
                    curses.KEY_ENTER: "ENTER", curses.KEY_BACKSPACE: "BS",
                    curses.KEY_RESIZE: "RESIZE", curses.KEY_HOME: "HOME",
                    curses.KEY_END: "END"}
    if hasattr(curses, "set_escdelay"):
        curses.set_escdelay(25)
    curses.raw()
    stdscr.keypad(True)
    stdscr.timeout(100)
    try:
        curses.curs_set(0)
    except curses.error:
        pass
    color = curses.has_colors() and "NO_COLOR" not in os.environ
    if color:
        curses.start_color()
        try:
            curses.use_default_colors()
        except curses.error:
            pass
    look, styles = None, None
    while not app.quit:
        app.tick()
        if app.look() != look:
            look = app.look()
            styles = curses_styles(look, color)
        h, w = stdscr.getmaxyx()
        A.draw(stdscr, app.render(w, h), styles, ascii_mode)
        try:
            ch = stdscr.get_wch()
        except curses.error:
            continue
        k = A.norm_key(ch)
        if k == "ESC":
            k = A.read_escape(stdscr)
        if k == "RESIZE":
            continue
        if w < 60 or h < 18:
            if k in ("q", "Q"):
                break
            continue
        app.key(k)


def main(cls=AppD):
    args = sys.argv[1:]
    opts = {}
    for flag in ("--theme", "--accent", "--size"):
        if flag in args:
            i = args.index(flag)
            opts[flag] = args[i + 1]
            del args[i:i + 2]
    flags = {a for a in args if a in ("--ascii", "--ansi", "--gallery")}
    args = [a for a in args if a not in flags]
    ascii_mode = "--ascii" in flags or os.environ.get("AIRLOCK_ASCII") == "1"
    cls.ascii = ascii_mode
    theme = opts.get("--theme", "default")
    accent = opts.get("--accent", "rich")
    if theme not in THEMES or accent not in ACCENTS:
        raise SystemExit(f"themes: {', '.join(THEMES)}; accents: rich, muted")
    size = tuple(int(v) for v in opts.get("--size", "80x24").split("x"))
    A.App = cls
    A.shortcuts_text = shortcuts_d
    if "--gallery" in flags:
        print(gallery(cls))
        return
    if args and args[0] == "--snapshot":
        state = args[1] if len(args) > 1 else "list"
        if state == "list":
            print("\n".join(STATES))
            return
        if state == "shortcuts":
            print(shortcuts_d())
            return
        a = make_app(cls, state, theme, accent)
        w, h = (50, 14) if state == "too-small" else size
        canvas = a.render(w, h)
        if "--ansi" in flags:
            print(to_ansi(canvas, style_spec(*a.look())))
        else:
            out = canvas.text()
            print(out.translate(A.ASCII_MAP) if ascii_mode else out)
        return
    app = A.run_shortcut(args) if args else cls()
    if app is None:
        return
    app.theme, app.accent = theme, accent
    locale.setlocale(locale.LC_ALL, "")
    os.environ.setdefault("ESCDELAY", "25")
    curses.wrapper(curses_main, app, ascii_mode)


if __name__ == "__main__":
    main()
