#!/usr/bin/env python3
r"""Airlock SSH main menu, round 01, variant C: "Palette".

Throwaway prototype. Fake data only, no network, no Docker, no SSH.
Python 3 standard library only (curses).

Borderless and keyboard-first, in the style of fzf or a command palette. One
list holds your sessions and the images you can start. "/" searches everything
("ans 2.15" finds ansible:2.15), Enter does the obvious thing, and → (or Tab,
l, Space) opens a small context menu: actions for a session, tags for an
image. Confirmations are full pages, without boxes.

EXPLORATION: the detach key is a *prefix* (tmux style): Ctrl-\ then d
detaches, Ctrl-\ Ctrl-\ sends Ctrl-\ to the program, Ctrl-\ ? shows more. The
docs only describe a single detach key (Q6). The shell has no status bar at all.
The optional name step is skipped (exploration too).

It reuses the state machine, fake data, snapshot harness and curses loop of
variant A (../variant-a/main.py) and only overrides layout and navigation.

  python3 main.py                      interactive menu
  python3 main.py ls | resume [N] | new IMAGE[:TAG]    simulated shortcuts
  python3 main.py --snapshot <state>   print a screen as plain text
  python3 main.py --snapshot list      list the snapshot states
  options: --ascii, --size WxH

Demo hooks: "!" in the menu cycles idle warning / takeover / error. In the
fake shell type "takeover". Starting network-tools:1.3 fails on purpose.
"""
import importlib.util
import sys
import textwrap
from pathlib import Path

sys.dont_write_bytecode = True
_A_PATH = Path(__file__).resolve().parent.parent / "variant-a" / "main.py"
_spec = importlib.util.spec_from_file_location("airlock_r01_variant_a", _A_PATH)
A = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(A)
A.ASCII_MAP.update({ord("⏎"): "<", ord("→"): ">"})
_setup_a = A.setup
clip = A.clip
NAV = ("UP", "DOWN", "HOME", "END")
VIM = ("j", "k", "g", "G")


def paragraphs(lines):
    out, buf = [], ""
    for line in lines:
        if line and not line.startswith(" "):
            buf = f"{buf} {line}" if buf else line
            continue
        if buf:
            out.append(buf)
            buf = ""
        out.append(line)
    return out + ([buf] if buf else [])


def wrap(lines, width):
    out = []
    for line in lines:
        ind = " " * (len(line) - len(line.lstrip()))
        out += textwrap.wrap(line, width, subsequent_indent=ind) or [""]
    return out


class AppC(A.App):
    def __init__(self):
        super().__init__()
        self.csel = 0
        self.top = 0
        self.query = ""
        self.filtering = False
        self.all_tags = False
        self.popup = None
        self.prefix = False
        self.row_y = {}

    # ---- the one list: sessions first, then "new image:tag" entries ------
    def items(self):
        q = self.query.lower().split()

        def ok(text):
            return all(t in text.lower() for t in q)
        out = [("sess", s) for s in self.sessions
               if ok(f"#{s['id']} {self.ref(s)} {s['name']} {s['state']}")]
        for img in self.sorted_images():
            tags = img["tags"] if (q or self.all_tags) else img["tags"][:1]
            for tag, note in tags:
                if ok(f"new {img['name']}:{tag} {img['desc']}"):
                    out.append(("new", img, tag, note))
        return out

    def cur_item(self):
        its = self.items()
        if not its:
            return None
        self.csel = max(0, min(self.csel, len(its) - 1))
        return its[self.csel]

    def sel_session(self):
        it = self.cur_item()
        if it and it[0] == "sess":
            self.sel = self.sessions.index(it[1])
            return it[1]
        return None

    def focus_session(self, s):
        self.query, self.filtering = "", False
        if s in self.sessions:
            self.csel = self.sessions.index(s)

    def detach(self, reason="detach"):
        s = self.cur
        super().detach(reason)
        self.focus_session(s)

    def finish_start(self):
        super().finish_start()
        if self.mode == "main":
            self.focus_session(self.sessions[self.sel])

    def activate(self, it):
        if not it:
            return
        if it[0] == "sess":
            self.focus_session(it[1])
            self.act_attach(it[1])
        else:
            self.start_new(it[1], it[2])

    def start_new(self, img, tag):
        if len(self.sessions) >= A.MAX_SESSIONS:
            return self.act_new()   # shows the "limit reached" page
        self.query, self.filtering = "", False
        self.begin_start(img["name"], tag, "", self.next_id(), "attach")

    # ---- keys -------------------------------------------------------------
    def key_main(self, k):
        its = self.items()
        if self.filtering:
            if k == "ESC":
                self.filtering, self.query, self.csel = False, "", 0
            elif k == "BS":
                if self.query:
                    self.query, self.csel = self.query[:-1], 0
                else:
                    self.filtering = False
            elif k in NAV:
                self.csel = self.nav(k, len(its), self.csel)
            elif k == "ENTER":
                self.activate(self.cur_item())
            elif k in ("TAB", "RIGHT"):
                self.open_popup(self.cur_item())
            elif len(k) == 1 and k.isprintable():
                self.query, self.csel = self.query + k, 0
            return
        if k in NAV + VIM:
            self.csel = self.nav(k, len(its), self.csel)
            return
        self.flash = None
        it = self.cur_item()
        kl = k.lower() if len(k) == 1 else k
        if k == "/":
            self.filtering, self.query, self.csel = True, "", 0
        elif k == "ENTER":
            self.activate(it)
        elif k in ("TAB", "RIGHT", "l", " "):
            self.open_popup(it)
        elif kl == "n":
            self.csel = next((i for i, x in enumerate(its) if x[0] == "new"),
                             self.csel)
            self.flash = ("dim", "⏎ starts the latest tag, → picks another "
                                 "tag, / searches.")
        elif kl == "i":
            self.all_tags = not self.all_tags
        elif kl == "f":
            if it and it[0] == "new":
                it[1]["fav"] = not it[1]["fav"]
                key = (it[1]["name"], it[2])
                self.csel = next(i for i, x in enumerate(self.items())
                                 if x[0] == "new" and (x[1]["name"], x[2]) == key)
            else:
                self.flash = ("dim", "Move to an image to (un)mark it with f.")
        elif len(k) == 1 and k.isdigit():
            self.csel = next((i for i, x in enumerate(its) if x[0] == "sess"
                              and x[1]["id"] == int(k)), self.csel)
        elif kl in ("r", "s", "d") and not (it and it[0] == "sess"):
            self.flash = ("dim", "Move to a session first (↑).")
        else:
            super().key_main("h" if k == "?" else k)

    def open_popup(self, it):
        if not it:
            return
        if it[0] == "sess":
            s = it[1]
            rows = [("⏎", "attach" if s["state"] == "running"
                     else "start and attach"), ("r", "restart…"),
                    ("s", "stop…"), ("d", "remove…")]
            title = f"#{s['id']} {self.ref(s)}"
        else:
            rows = list(it[1]["tags"])
            title = f"{it[1]['name']}: pick a tag"
        self.popup = {"it": it, "rows": rows, "sel": 0, "title": title}
        self.mode = "popup"

    def key_popup(self, k):
        p = self.popup
        if k in NAV + VIM:
            p["sel"] = self.nav(k, len(p["rows"]), p["sel"])
            return
        if k in ("ESC", "LEFT", "h", "q"):
            self.mode, self.popup = "main", None
            return
        it = p["it"]
        if it[0] == "sess":
            act = p["rows"][p["sel"]][0] if k in ("ENTER", "RIGHT", "l") \
                else (k.lower() if len(k) == 1 and k.lower() in "rsd" else None)
            if act:
                self.mode, self.popup = "main", None
                if act == "⏎":
                    self.activate(it)
                else:
                    self.focus_session(it[1])
                    A.App.key_main(self, act)
        elif k in ("ENTER", "RIGHT", "l"):
            self.mode, self.popup = "main", None
            self.start_new(it[1], p["rows"][p["sel"]][0])

    # ---- shell: prefix key instead of a plain detach key -------------------
    def enter_shell(self, s, takeover_from=None):
        super().enter_shell(s, takeover_from)
        d = self.detach_name
        self.scroll = [f"[airlock] Detach: {d} then d.  {d} ? for more."
                       if x.startswith("[airlock] Detach:") else x
                       for x in self.scroll]

    def key_shell(self, k):
        d = self.detach_name
        if self.prefix:
            self.prefix = False
            if k == self.detach_key:
                self.status_flash = f"sent {d} to the program"
            elif k in ("d", "D"):
                self.detach()
            elif k == "l":
                self.scroll.append("[airlock] " + "  ".join(
                    f"#{s['id']} {self.ref(s)} "
                    f"({'this one' if s is self.cur else s['state']})"
                    for s in self.sessions))
            elif k == "?":
                self.scroll += [
                    f"[airlock] {d} d       detach to the menu, the session "
                    "keeps running",
                    f"[airlock] {d} l       list your sessions",
                    f"[airlock] {d} {d}  send {d} to the program"]
            elif k != "ESC":
                self.status_flash = f"{d} {k}: not an airlock command " \
                                    f"({d} ? lists them)"
            return
        if k == self.detach_key:
            self.prefix = True
            self.status_flash = None
            return
        super().key_shell(k)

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
            for key, label in [("airlock ›", ""), ("d", "detach"),
                               ("l", "sessions"), ("?", "help"),
                               (d, f"send {d}"), ("esc", "cancel")]:
                c.put(h - 1, x, f" {key}", "barkey")
                c.put(h - 1, x + len(key) + 1, f" {label} " if label else "",
                      "bar")
                x += len(key) + len(label) + (3 if label else 1)
        elif self.status_flash:
            c.put(h - 1, 0, f"[airlock] {self.status_flash}", "dim")

    # ---- frame: one header line, MOTD, flash line, hint line ---------------
    CRUMB = {"starting": "starting", "help": "help", "settings": "settings"}

    def render_frame(self, c):
        w, h = c.w, c.h
        crumb = self.CRUMB.get(self.mode, "")
        if self.mode == "starting" and self.start["verb"] == "Restarting":
            crumb = "restarting"
        c.put(0, 1, "airlock" + (f" › {crumb}" if crumb else ""), "title")
        x = 10 + (len(crumb) + 3 if crumb else 0)
        right = f"detach {self.detach_name} d · ? help"
        c.put(0, x, clip(f"{A.USER} · {len(self.sessions)}/{A.MAX_SESSIONS} "
                         f"sessions · home {A.HOME_USED}/{A.HOME_TOTAL:.0f} "
                         "GiB", w - x - len(right) - 3), "dim")
        c.rput(0, w - 1, right, "dim")
        if self.banner:
            c.put(1, 1, clip(self.banner[1], w - 2), self.banner[0])
        else:
            c.put(1, 1, clip("motd: " + A.MOTD, w - 2), "dim")
        if self.flash and self.mode != "settings":
            c.put(h - 2, 1, clip(self.flash[1], w - 2), self.flash[0])

    def legend(self, c, y, items, cols=3):
        """Variant C draws every legend as one quiet hint line."""
        w, h = c.w, c.h
        c.fill(h - 1, 0, w)
        x = 1
        for i, (key, label) in enumerate(items):
            key = {"Enter": "⏎", "ENTER": "⏎", "Esc": "esc"}.get(
                key, key.lower() if len(key) == 1 else key)
            label = label[:1].lower() + label[1:]
            if x + len(key) + len(label) + 4 > w:
                break
            if i:
                c.put(h - 1, x, "·", "dim")
                x += 2
            c.put(h - 1, x, key, "key")
            c.put(h - 1, x + len(key) + 1, label, "dim")
            x += len(key) + len(label) + 2

    # ---- main list ----------------------------------------------------------
    def render_main(self, c):
        w, h = c.w, c.h
        if self.filtering:
            c.put(3, 1, "/", "key")
            c.put(3, 3, self.query + "█", "input")
        else:
            c.put(3, 1, "/ search sessions, images and tags", "dim")
        c.hline(4, 1, w - 2)
        its = self.items()
        it = self.cur_item()
        rows = [("hdr", f"SESSIONS {len(self.sessions)}/{A.MAX_SESSIONS}")]
        idx = [i for i, x in enumerate(its) if x[0] == "sess"]
        rows += [("item", i) for i in idx] or [("note", "no match"
                                                if self.query else "none yet")]
        rows += [("gap",), ("hdr", "NEW SESSION" + (
            "   all tags" if self.query or self.all_tags else
            "   latest tags · i shows all"))]
        idx = [i for i, x in enumerate(its) if x[0] == "new"]
        rows += [("item", i) for i in idx] or [("note", "no image matches")]
        top_y, avail = 5, h - 3 - 5
        sel_row = next((r for r, x in enumerate(rows)
                        if x == ("item", self.csel)), 0)
        self.top = max(min(self.top, sel_row), sel_row - avail + 1, 0)
        self.top = min(self.top, max(0, len(rows) - avail))
        self.row_y = {}
        for r, row in enumerate(rows[self.top:self.top + avail]):
            y = top_y + r
            if row[0] == "hdr":
                c.put(y, 1, row[1], "dim")
            elif row[0] == "note":
                c.put(y, 3, row[1], "dim")
            elif row[0] == "item":
                self.row_y[row[1]] = y
                self.draw_item(c, y, its[row[1]], row[1] == self.csel)
        if self.top:
            c.rput(top_y, w - 1, "↑ more", "dim")
        if self.top + avail < len(rows):
            c.rput(h - 3, w - 1, "↓ more", "dim")
        if self.filtering:
            hint = [("⏎", "choose"), ("→", "options"), ("↑↓", "move"),
                    ("esc", "clear")]
        elif it and it[0] == "sess":
            hint = [("⏎", "attach" if it[1]["state"] == "running" else
                     "start"), ("→", "actions"), ("/", "search"),
                    ("n", "new"), ("o", "settings"), ("q", "quit")]
        else:
            hint = [("⏎", "start " + (f"{it[1]['name']}:{it[2]}" if it
                                       else "")), ("→", "other tag"),
                    ("/", "search"), ("f", "★"), ("i", "all tags"),
                    ("q", "quit")]
        self.legend(c, 0, hint)

    def draw_item(self, c, y, it, on):
        w = c.w
        st = "sel" if on else "n"
        c.fill(y, 1, w - 2, st)
        if it[0] == "sess":
            s = it[1]
            if s["state"] == "running":
                status = f"running · {s['att']} · {s['age']}"
            else:
                status = f"stopped · {s['age']}"
            c.put(y, 1, f"{'▶' if on else ' '} {s['id']}  "
                        f"{clip(self.ref(s), 19):<19} "
                        f"{clip(s['name'] or '-', 9):<9} {status}", st)
            extra, xs = "", "acc"
            if s["idle"] == "7h 35m":
                extra, xs = "! stops in 25m", "warn"
            elif s["newer"] and s["tag"] == "latest":
                extra = "↑ newer image"
            if extra:
                c.rput(y, w - 2, extra, st if on else xs)
        else:
            img, tag, note = it[1], it[2], it[3]
            c.put(y, 1, f"{'▶' if on else ' '} {'★' if img['fav'] else ' '} "
                        f"{clip(img['name'] + ':' + tag, 21):<21} ", st)
            if tag == "latest":
                txt, ts = img["desc"], "dim"
            else:
                txt, ts = note, ("warn" if "deprecated" in note else "dim")
            c.put(y, 28, clip(txt, w - 30), st if on else ts)

    def render_popup(self, c):
        self.render_main(c)
        p = self.popup
        sess = p["it"][0] == "sess"
        bw = 30 if sess else 46
        bh = len(p["rows"]) + 2
        ry = self.row_y.get(self.csel, 6)
        y0 = ry + 1 if ry + 1 + bh <= c.h - 2 else max(2, ry - bh)
        x = 6
        c.box(y0, x, bh, bw, p["title"], style="frame", tstyle="title")
        for i, (a, b) in enumerate(p["rows"]):
            on = i == p["sel"]
            st = "sel" if on else "n"
            c.fill(y0 + 1 + i, x + 1, bw - 2, st)
            if sess:
                c.put(y0 + 1 + i, x + 2, f"{'▶' if on else ' '} {b:<20}"
                                         f"{a:>3}", st)
            else:
                note = b or ("default" if a == "latest" else "")
                c.put(y0 + 1 + i, x + 2, f"{'▶' if on else ' '} {a:<8}", st)
                c.put(y0 + 1 + i, x + 13, clip(note, bw - 15), st if on else
                      ("warn" if "deprecated" in note else "dim"))
        self.legend(c, 0, [("⏎", "choose"), ("↑↓", "move"), ("esc", "back")]
                    if not sess else [("⏎", "choose"), ("r", "restart"),
                                      ("s", "stop"), ("d", "remove"),
                                      ("esc", "back")])

    # ---- dialogs are plain pages --------------------------------------------
    def render_modal(self, c):
        w, h = c.w, c.h
        for y in range(2, h):
            c.fill(y, 0, w)
        m = self.modal
        st = {"err": "err", "warn": "warn"}.get(m["style"], "title")
        mark = {"err": "✗ ", "warn": "! "}.get(m["style"], "? ")
        c.put(3, 1, mark + m["title"], st)
        c.hline(4, 1, w - 2)
        y = 6
        for line in wrap(paragraphs(m["lines"]), w - 6):
            c.put(y, 3, line)
            y += 1
        y += 1
        x = 3
        for key, label in m["buttons"]:
            key = {"Enter": "⏎", "Esc": "esc"}.get(key, key.lower())
            c.put(y, x, key, "key")
            c.put(y, x + len(key) + 1, label.lower())
            x += len(key) + len(label) + 5

    def render_help(self, c):
        d = self.detach_name
        lines = [
            ("title", "Menu"),
            ("n", "  ↑↓ j k   move           ⏎  attach / start     → l  more"),
            ("n", "  /        search all     n  go to new session  i  all tags"),
            ("n", "  r restart   s stop   d remove   f ★   o settings   q quit"),
            ("", ""),
            ("title", f"Inside a session: prefix {d}"),
            ("n", f"  {d} d      detach: back here, the session keeps running"),
            ("n", f"  {d} l      list your sessions        {d} ?   help"),
            ("n", f"  {d} {d} send {d} to the program"),
            ("", ""),
            ("title", "Shortcuts (skip this menu)"),
            ("n", f"  ssh -t {A.USER}@airlock resume [N]       attach to #N "
                  "or the latest"),
            ("n", f"  ssh -t {A.USER}@airlock new ansible:2.15 start and attach"),
            ("n", f"  ssh {A.USER}@airlock ls                  tab-separated "
                  "when piped"),
        ]
        for i, (st, line) in enumerate(lines):
            c.put(3 + i, 1, clip(line, c.w - 2), st)
        self.legend(c, 0, [("esc", "back")])

    def render_settings(self, c):
        super().render_settings(c)
        for y in (2, 3, 4):
            c.fill(y, 0, c.w)
        c.put(2, 3, "Prefix key", "title")
        c.put(3, 3, "Press it, then d to detach. Press it twice to send it to "
                    "the program.", "dim")


def setup_c(a, state):
    if state == "new-image":
        a.key("n")
    elif state == "new-tag":
        a.key("n")
        a.key("RIGHT")
    elif state == "filter":
        a.key("/")
        for ch in "ans 2.15":
            a.key(ch)
    elif state == "actions":
        a.key("RIGHT")
    elif state == "shell-prefix":
        _setup_a(a, "shell")
        a.key(a.detach_key)
    elif state == "error":
        A.add_s3(a, "k8s-tools", "1.30", "", "detached")
        a.key("n")
        a.key("ENTER")
    else:
        _setup_a(a, state)


def shortcuts_c():
    d = A.DETACH_OPTIONS[A.DEFAULT_DETACH][0]
    u = f"{A.USER}@airlock"
    rows = [(s["id"], f"{s['image']}:{s['tag']}", s["name"] or "-",
             s["state"], s["att"] or "-", sec)
            for s, sec in zip(A.SESSIONS, (8040, 86400))]
    return "\n".join([
        f"$ ssh {u} ls                   # on a terminal: aligned, header",
        A.ls_text(A.SESSIONS),
        "",
        f"$ ssh {u} ls | cat             # piped: TSV, no header, seconds",
        *("\t".join(str(v) for v in r) for r in rows),
        "",
        f"$ ssh {u} ls | awk '$4==\"running\"{{print $1}}'",
        "1",
        "",
        f"$ ssh -t {u} new ansible:2.15",
        "airlock: #3 ansible:2.15 starting… ready (4 s)",
        f"airlock: detach with {d} then d",
        f"{A.USER}@ansible:2.15 #3 ~ $",
        "",
        f"$ ssh -t {u} new ansibel",
        "airlock: no image \"ansibel\". Did you mean ansible?",
        "exit 2",
        "",
        f"$ ssh -t {u} resume            # most recent: #1",
        f"airlock: attached to #1 ansible:latest (deploy). {d} d to detach",
    ])


if __name__ == "__main__":
    A.VARIANT, A.VARIANT_NAME = "C", "Palette"
    A.App = AppC
    A.setup = setup_c
    A.shortcuts_text = shortcuts_c
    A.STATES = ["main", "new-image", "new-tag", "filter", "actions",
                "starting", "shell", "shell-prefix", "detached", "takeover",
                "idle-warning", "restart-newer-image", "restart-confirm",
                "stop-confirm", "remove-confirm", "error", "error-pull",
                "settings", "help", "too-small", "shortcuts"]
    A.main()
