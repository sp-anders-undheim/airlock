#!/usr/bin/env python3
"""Airlock SSH main menu, round 01, variant A: "Classic box".

Throwaway prototype. Fake data only, no network, no Docker, no SSH.
Python 3 standard library only (curses).

  python3 main.py                      interactive menu
  python3 main.py ls | resume [N] | new IMAGE[:TAG]    simulated shortcuts
  python3 main.py --snapshot <state>   print a screen as plain text
  python3 main.py --snapshot list      list the snapshot states
  options: --ascii (ASCII box drawing), --size WxH (snapshot size, default 80x24)

Demo hooks: in the menu press "!" to cycle demo events (idle warning,
takeover, error). In the fake shell, type "takeover" to simulate someone
opening the session from the web. Starting network-tools:1.3 fails on purpose.
"""
import copy
import curses
import locale
import os
import sys
import time

VARIANT = "A"
VARIANT_NAME = "Classic box"

# --------------------------------------------------------------------------
# Fake data (from docs/02-ux-flows.md)
# --------------------------------------------------------------------------
USER = "alice"
MOTD = "Maintenance Sat 06:00-08:00"
MAX_SESSIONS = 3
HOME_USED, HOME_TOTAL = 1.2, 5.0
POLICY = "idle-timeout 8h"

IMAGES = [
    {"name": "ansible", "fav": True,
     "desc": "Ansible 2.17, ansible-lint, Python 3.12, sshpass, git",
     "tags": [("latest", "= 2.17, published 2 days ago"), ("2.16", ""),
              ("2.15", ""), ("2.14", "deprecated, EOL 2026-12-31")]},
    {"name": "k8s-tools", "fav": True,
     "desc": "kubectl, helm, k9s, kustomize, stern",
     "tags": [("latest", "= 1.31, published 5 days ago"), ("1.30", ""),
              ("1.29", "")]},
    {"name": "db-clients", "fav": False,
     "desc": "psql, mysql, sqlcmd, mongosh, redis-cli",
     "tags": [("latest", "= 2.4, published 3 weeks ago"), ("2.3", ""),
              ("2.2", "")]},
    {"name": "network-tools", "fav": False,
     "desc": "nmap, tcpdump, mtr, dig, iperf3, netcat",
     "tags": [("latest", "= 1.4, published 2 months ago"), ("1.3", "")]},
    {"name": "python-dev", "fav": False,
     "desc": "Python 3.12, uv, pip, git, build-essential",
     "tags": [("latest", "= 3.12, published 1 week ago"),
              ("3.11", "deprecated, EOL 2026-12-01")]},
]

SESSIONS = [
    {"id": 1, "image": "ansible", "tag": "latest", "name": "deploy",
     "state": "running", "att": "detached", "age": "2h 14m",
     "idle": "2h 14m", "digest": "sha256:3f9a1c0d", "newer": True,
     "scratch": "3.4 GiB"},
    {"id": 2, "image": "db-clients", "tag": "2.3", "name": "",
     "state": "stopped", "att": "", "age": "1d", "idle": "",
     "digest": "sha256:9b07e2aa", "newer": False, "scratch": "1.1 GiB"},
]

DETACH_OPTIONS = [
    # (label, key name, allowed, note)
    ("Ctrl-\\", "C-\\", True, "default; unused by shells, tmux, screen, k9s"),
    ("Ctrl-_", "C-_", True, "same as Ctrl-/ on most keyboards; readline undo"),
    ("F12", "F12", True, "function key; some terminals grab it"),
    ("Ctrl-g", "C-g", True, "clashes with emacs/nano/less cancel"),
    ("Ctrl-a", "C-a", False, "blocked: screen, bash start-of-line"),
    ("Ctrl-b", "C-b", False, "blocked: tmux prefix"),
    ("Ctrl-p", "C-p", False, "blocked: Docker detach, bash history"),
    ("Ctrl-]", "C-]", False, "blocked: telnet escape"),
]
DEFAULT_DETACH = 0

FAKE_LS = ["ansible.cfg  inventories/  playbooks/  README.md  roles/"]

# --------------------------------------------------------------------------
# Canvas: a character grid with one style per cell
# --------------------------------------------------------------------------
ASCII_MAP = str.maketrans({
    "┌": "+", "┐": "+", "└": "+", "┘": "+", "├": "+", "┤": "+", "┬": "+",
    "┴": "+", "─": "-", "│": "|", "═": "=", "▶": ">", "★": "*", "●": "*",
    "○": "o", "…": ".", "█": "#", "░": ".", "✓": "+", "✗": "x", "·": ".",
    "›": ">", "⠋": "|", "⠙": "/", "⠹": "-", "⠸": "\\", "↑": "^", "↓": "v",
    "•": "*",
})


class Canvas:
    def __init__(self, w, h):
        self.w, self.h = w, h
        self.ch = [[" "] * w for _ in range(h)]
        self.st = [["n"] * w for _ in range(h)]
        self.cursor = None

    def put(self, y, x, text, style="n"):
        if not 0 <= y < self.h:
            return
        for i, c in enumerate(text):
            if 0 <= x + i < self.w:
                self.ch[y][x + i] = c
                self.st[y][x + i] = style

    def fill(self, y, x, w, style="n", c=" "):
        self.put(y, x, c * w, style)

    def rput(self, y, xr, text, style="n"):
        """Right-align text so it ends at column xr (exclusive)."""
        self.put(y, xr - len(text), text, style)

    def box(self, y, x, h, w, title="", right="", style="n", tstyle="title"):
        self.put(y, x, "┌" + "─" * (w - 2) + "┐", style)
        for r in range(y + 1, y + h - 1):
            self.put(r, x, "│", style)
            self.fill(r, x + 1, w - 2)
            self.put(r, x + w - 1, "│", style)
        self.put(y + h - 1, x, "└" + "─" * (w - 2) + "┘", style)
        if title:
            self.put(y, x + 2, f" {title} ", tstyle)
        if right:
            self.rput(y, x + w - 2, f" {right} ", tstyle)

    def hline(self, y, x, w, style="dim"):
        self.put(y, x, "─" * w, style)

    def text(self):
        return "\n".join("".join(r).rstrip() for r in self.ch)


def clip(s, n):
    return s if len(s) <= n else s[: max(0, n - 1)] + "…"


# --------------------------------------------------------------------------
# The app (state machine + rendering)
# --------------------------------------------------------------------------
START_STEPS = [
    ("Checking quota", 0.4),
    ("Pulling {ref}", 1.6),
    ("Creating scratch volume (10 GiB)", 0.5),
    ("Mounting home /home/alice", 0.4),
    ("Starting container", 0.8),
]


class App:
    def __init__(self):
        self.sessions = copy.deepcopy(SESSIONS)
        self.images = copy.deepcopy(IMAGES)
        self.mode = "main"
        self.sel = 0
        self.img_sel = 0
        self.tag_sel = 0
        self.name_buf = ""
        self.modal = None
        self.flash = None          # (style, text)
        self.banner = None         # (style, text) persistent warning
        self.demo_i = 0
        self.detach_i = DEFAULT_DETACH
        self.set_sel = DEFAULT_DETACH
        self.catalogue_only = False
        self.start = None
        self.fake_elapsed = None   # snapshot override
        self.cur = None
        self.scroll = []
        self.inp = ""
        self.detach_pending = None
        self.status_flash = None
        self.quit = False

    # ---- helpers --------------------------------------------------------
    @property
    def detach_name(self):
        return DETACH_OPTIONS[self.detach_i][0]

    @property
    def detach_key(self):
        return DETACH_OPTIONS[self.detach_i][1]

    def sorted_images(self):
        return sorted(self.images, key=lambda i: (not i["fav"], i["name"]))

    def sel_session(self):
        if not self.sessions:
            return None
        self.sel = max(0, min(self.sel, len(self.sessions) - 1))
        return self.sessions[self.sel]

    def ref(self, s):
        return f"{s['image']}:{s['tag']}"

    def next_id(self):
        used = {s["id"] for s in self.sessions}
        i = 1
        while i in used:
            i += 1
        return i

    def set_modal(self, kind, title, lines, buttons, style="n", data=None):
        self.modal = {"kind": kind, "title": title, "lines": lines,
                      "buttons": buttons, "style": style, "data": data}

    # ---- actions --------------------------------------------------------
    def act_new(self):
        if len(self.sessions) >= MAX_SESSIONS:
            self.set_modal("error", "Can't start a new session", [
                f"You already have {MAX_SESSIONS} of {MAX_SESSIONS} sessions.",
                "",
                "Remove one you don't need ([D] in the menu),",
                "or ask an admin to raise your limit.",
            ], [("Enter", "OK")], style="err")
            return
        self.catalogue_only = False
        self.mode = "new-image"
        self.img_sel = 0

    def act_attach(self, s):
        if s["state"] == "stopped":
            self.begin_start(s["image"], s["tag"], s["name"], s["id"], "attach")
        else:
            self.enter_shell(s, takeover_from=("web" if s["att"] == "attached"
                                               else None))

    def begin_start(self, image, tag, name, sid, after, verb="Starting"):
        self.start = {"image": image, "tag": tag, "name": name, "sid": sid,
                      "after": after, "t0": time.time(), "verb": verb,
                      "ref": f"{image}:{tag}", "failed": None}
        self.mode = "starting"

    def finish_start(self):
        st = self.start
        s = next((x for x in self.sessions if x["id"] == st["sid"]), None)
        if s is None:
            s = {"id": st["sid"], "image": st["image"], "tag": st["tag"],
                 "name": st["name"], "state": "running", "att": "detached",
                 "age": "0m", "idle": "0m", "digest": "sha256:c41d77e0",
                 "newer": False, "scratch": "0 GiB"}
            self.sessions.append(s)
            self.sessions.sort(key=lambda x: x["id"])
        s.update(state="running", age="0m", idle="0m")
        if st["verb"] == "Restarting":
            s["scratch"] = "0 GiB"
        self.sel = self.sessions.index(s)
        self.start = None
        if st["after"] == "attach":
            self.enter_shell(s)
        else:
            self.mode = "main"
            self.flash = ("ok", f"#{s['id']} {self.ref(s)} restarted. "
                                "Home kept, scratch wiped.")

    def enter_shell(self, s, takeover_from=None):
        self.cur = s
        s["att"] = "attached"
        s["idle"] = ""
        self.mode = "shell"
        self.inp = ""
        self.scroll = []
        self.banner = None
        if takeover_from:
            self.scroll.append(f"[airlock] Took over #{s['id']} from "
                               f"{takeover_from}. The other terminal was "
                               "disconnected.")
        self.scroll += [
            f"[airlock] Attached to #{s['id']} {self.ref(s)}"
            f"{' (' + s['name'] + ')' if s['name'] else ''}."
            "  home: ~   scratch: /scratch",
            f"[airlock] Detach: {self.detach_name}  (press twice to send it"
            " to the program)",
            "",
        ]

    def detach(self, reason="detach"):
        s = self.cur
        s["att"] = "detached"
        s["idle"] = "0m"
        self.mode = "main"
        self.sel = self.sessions.index(s)
        self.cur = None
        if reason == "detach":
            self.flash = ("ok", f"Detached from #{s['id']}. It keeps running "
                                f"({POLICY}).")
        elif reason == "exit":
            self.flash = ("ok", f"Shell exited. #{s['id']} keeps running "
                                f"detached ({POLICY}).")

    def demo_takeover(self):
        s = self.cur
        self.detach(reason="takeover")
        self.flash = None
        self.set_modal("takeover", "Session taken over", [
            f"#{s['id']} {self.ref(s)} was opened from the web",
            "at 14:02 (Firefox, 10.20.4.17).",
            "",
            "Only one terminal can be attached at a time, so",
            "this one was disconnected. The session keeps running.",
        ], [("Enter", "Take it back"), ("Esc", "Back to menu")],
            style="warn", data=s)

    def demo_cycle(self):
        evs = ["idle", "takeover", "error", "clear"]
        ev = evs[self.demo_i % len(evs)]
        self.demo_i += 1
        if ev == "idle":
            self.set_idle_warning()
        elif ev == "takeover":
            self.cur = self.sessions[0]
            self.cur["att"] = "attached"
            self.demo_takeover()
        elif ev == "error":
            self.set_modal("error", "Couldn't attach", [
                f"#{self.sessions[0]['id']} is not responding.",
                "",
                "The container is running but the shell did not start",
                "within 10 s. Try [R] Restart, or ask an admin.",
                "Reference: err-7f3a2c",
            ], [("Enter", "OK")], style="err")
        else:
            self.banner = None
            self.flash = None

    def set_idle_warning(self):
        s = self.sessions[0]
        s["idle"] = "7h 35m"
        self.banner = ("warn", f"! #{s['id']} {self.ref(s)} stops in 25 min: "
                               "no terminal attached for 7h 35m.")
        self.flash = ("warn", "Attach to it (Enter) to keep it running.")

    # ---- key handling ----------------------------------------------------
    def key(self, k):
        if k is None:
            return
        if self.modal:
            return self.key_modal(k)
        getattr(self, "key_" + self.mode.replace("-", "_"))(k)

    def nav(self, k, n, cur):
        if not n:
            return 0
        if k in ("UP", "k"):
            return (cur - 1) % n
        if k in ("DOWN", "j"):
            return (cur + 1) % n
        if k in ("HOME", "g"):
            return 0
        if k in ("END", "G"):
            return n - 1
        return cur

    def key_main(self, k):
        if k not in ("UP", "DOWN", "j", "k"):
            self.flash = None
        self.sel = self.nav(k, len(self.sessions), self.sel)
        s = self.sel_session()
        kl = k.lower() if len(k) == 1 else k
        if kl == "n":
            self.act_new()
        elif k == "ENTER" and s:
            self.act_attach(s)
        elif len(k) == 1 and k in "123456789":
            m = [x for x in self.sessions if x["id"] == int(k)]
            if m:
                self.sel = self.sessions.index(m[0])
        elif kl == "r" and s:
            self.ask_restart(s)
        elif kl == "s" and s:
            if s["state"] == "stopped":
                self.flash = ("dim", f"#{s['id']} is already stopped. "
                                     "Enter starts it, D removes it.")
            else:
                self.set_modal("stop", f"Stop #{s['id']} {self.ref(s)}?", [
                    "Running processes are killed.",
                    "Home and scratch are kept; Enter starts it again.",
                ], [("Y", "Stop"), ("N", "Cancel")], data=s)
        elif kl == "d" and s:
            self.set_modal("remove", f"Remove #{s['id']} {self.ref(s)}?", [
                "This deletes the container and its scratch",
                f"(/scratch, {s['scratch']}). It can't be undone.",
                "",
                "Your home (~) is not touched.",
            ], [("Y", "Remove"), ("N", "Cancel")], style="err", data=s)
        elif kl in ("i", "f"):
            self.catalogue_only = True
            self.mode = "new-image"
            self.img_sel = 0
            if kl == "f":
                self.flash = ("dim", "Press f on an image to (un)mark it as "
                                     "a favourite.")
        elif kl in ("h", "?"):
            self.mode = "help"
        elif kl == "o":
            self.mode = "settings"
            self.set_sel = self.detach_i
        elif kl == "q" or k == "C-d":
            self.quit = True
        elif k == "!":
            self.demo_cycle()

    def ask_restart(self, s):
        if s["tag"] == "latest" and s["newer"]:
            self.set_modal("newer", f"Restart #{s['id']} {self.ref(s)}", [
                f"A newer {self.ref(s)} is available",
                "(published 2 days ago).",
                "",
                f"  Current: 2.16  {s['digest']}  (this session)",
                "  Newer:   2.17  sha256:c41d77e0",
                "",
                "Restart recreates the container: home is kept,",
                f"scratch is wiped ({s['scratch']}).",
            ], [("U", "Use newer"), ("K", "Keep current version"),
                ("Esc", "Cancel")], style="warn", data=s)
        else:
            self.set_modal("restart", f"Restart #{s['id']} {self.ref(s)}?", [
                "Restart recreates the container from the same image.",
                "",
                "  ✓ home (~) is kept",
                f"  ✗ scratch (/scratch, {s['scratch']}) is wiped",
                "  ✗ running processes are killed",
            ], [("Y", "Restart"), ("N", "Cancel")], data=s)

    def key_modal(self, k):
        m = self.modal
        kind, s = m["kind"], m["data"]
        kl = k.lower() if len(k) == 1 else k
        if kind == "error":
            if k in ("ENTER", "ESC") or kl == "q":
                self.modal = None
        elif kind == "takeover":
            if k == "ENTER":
                self.modal = None
                self.enter_shell(s, takeover_from="web")
            elif k == "ESC" or kl == "q":
                self.modal = None
        elif kind == "newer":
            if kl in ("u", "k"):
                self.modal = None
                self.begin_start(s["image"], s["tag"], s["name"], s["id"],
                                 "menu", verb="Restarting")
                if kl == "u":
                    s["newer"] = False
                else:
                    self.start["ref"] = f"{s['image']}@{s['digest']}"
            elif k == "ESC" or kl == "n":
                self.modal = None
        elif kind in ("restart", "stop", "remove"):
            if kl == "y" or (k == "ENTER" and kind != "remove"):
                self.modal = None
                if kind == "restart":
                    self.begin_start(s["image"], s["tag"], s["name"], s["id"],
                                     "menu", verb="Restarting")
                elif kind == "stop":
                    s.update(state="stopped", att="", idle="", age="0m")
                    self.flash = ("ok", f"#{s['id']} stopped. Scratch kept.")
                    self.banner = None
                else:
                    self.sessions.remove(s)
                    self.flash = ("ok", f"#{s['id']} removed. Home untouched.")
                    self.banner = None
            elif kl == "n" or k in ("ESC", "ENTER"):
                self.modal = None

    def key_new_image(self, k):
        imgs = self.sorted_images()
        self.img_sel = self.nav(k, len(imgs), self.img_sel)
        if k in ("ESC", "LEFT", "h"):
            self.mode = "main"
            self.flash = None
        elif k in ("ENTER", "RIGHT", "l"):
            self.tag_sel = 0
            self.mode = "new-tag"
        elif k == "f":
            img = imgs[self.img_sel]
            img["fav"] = not img["fav"]
            self.img_sel = self.sorted_images().index(img)

    def key_new_tag(self, k):
        img = self.sorted_images()[self.img_sel]
        self.tag_sel = self.nav(k, len(img["tags"]), self.tag_sel)
        if k in ("ESC", "LEFT", "h"):
            self.mode = "new-image"
        elif k in ("ENTER", "RIGHT", "l"):
            if self.catalogue_only:
                self.catalogue_only = False
                if len(self.sessions) >= MAX_SESSIONS:
                    self.mode = "main"
                    return self.act_new()
            self.name_buf = ""
            self.mode = "new-name"

    def key_new_name(self, k):
        img = self.sorted_images()[self.img_sel]
        tag = img["tags"][self.tag_sel][0]
        if k == "ESC":
            self.mode = "new-tag"
        elif k == "ENTER":
            self.begin_start(img["name"], tag, self.name_buf.strip(),
                             self.next_id(), "attach")
        elif k == "BS":
            self.name_buf = self.name_buf[:-1]
        elif len(k) == 1 and (k.isalnum() or k in "-_.") \
                and len(self.name_buf) < 20:
            self.name_buf += k

    def key_starting(self, k):
        st = self.start
        if st and st["failed"]:
            if k in ("r", "R"):
                st.update(t0=time.time(), failed=None, retry_ok=True)
            elif k in ("ESC", "ENTER", "q"):
                self.start = None
                self.mode = "main"
        elif k in ("ESC", "C-c"):
            self.start = None
            self.mode = "main"
            self.flash = ("dim", "Start cancelled. Nothing was created.")

    def key_shell(self, k):
        if k == self.detach_key:
            now = time.time()
            if self.detach_pending and now - self.detach_pending < 0.5:
                self.detach_pending = None
                self.status_flash = f"sent {self.detach_name} to the session"
            else:
                self.detach_pending = now
            return
        self.detach_pending = None
        self.status_flash = None
        if k == "ENTER":
            self.run_cmd(self.inp)
            self.inp = ""
        elif k == "BS":
            self.inp = self.inp[:-1]
        elif k == "C-c":
            self.scroll.append(self.prompt() + self.inp + "^C")
            self.inp = ""
        elif k == "C-d" and not self.inp:
            self.run_cmd("exit")
        elif k == "C-l":
            self.scroll = []
        elif len(k) == 1 and k.isprintable():
            self.inp += k

    def prompt(self):
        s = self.cur
        return f"{USER}@{self.ref(s)} #{s['id']} ~ $ "

    def run_cmd(self, cmd):
        self.scroll.append(self.prompt() + cmd)
        c = cmd.strip()
        if c == "":
            return
        if c == "ls":
            self.scroll += FAKE_LS if self.cur["image"] == "ansible" else \
                ["notes.md  scripts/  dumps/"]
        elif c == "whoami":
            self.scroll.append(USER)
        elif c == "pwd":
            self.scroll.append(f"/home/{USER}")
        elif c == "hostname":
            self.scroll.append(f"airlock-{USER}-{self.cur['id']}")
        elif c == "exit":
            self.scroll.append("logout")
            self.detach(reason="exit")
        elif c == "takeover":
            self.demo_takeover()
        elif c == "help":
            self.scroll += ["fake shell: ls, whoami, pwd, hostname, exit,",
                            "takeover (simulate a web user taking over)"]
        else:
            self.scroll.append(f"bash: {c.split()[0]}: command not found")

    def key_help(self, k):
        if k in ("ESC", "ENTER", "q", "h", "?"):
            self.mode = "main"

    def key_settings(self, k):
        self.set_sel = self.nav(k, len(DETACH_OPTIONS), self.set_sel)
        if k == "ENTER":
            opt = DETACH_OPTIONS[self.set_sel]
            if opt[2]:
                self.detach_i = self.set_sel
                self.flash = ("ok", f"Detach key is now {opt[0]}.")
                self.mode = "main"
            else:
                self.flash = ("err", f"{opt[0]} can't be used: "
                                     f"{opt[3][9:]}.")
        elif k in ("ESC", "q"):
            self.mode = "main"
            self.flash = None

    def tick(self, now=None):
        now = now or time.time()
        if self.mode == "shell" and self.detach_pending and \
                now - self.detach_pending >= 0.5:
            self.detach_pending = None
            self.detach()
        if self.mode == "starting" and self.start and not self.start["failed"]:
            el = self.elapsed(now)
            if self.start["ref"] == "network-tools:1.3" and el > 1.2 \
                    and not self.start.get("retry_ok"):
                self.start["failed"] = ("Pull failed: registry.example.com "
                                        "timed out after 3 retries.")
                self.start["fail_step"] = 1
            elif el >= sum(d for _, d in START_STEPS):
                self.finish_start()

    def elapsed(self, now=None):
        if self.fake_elapsed is not None:
            return self.fake_elapsed
        return (now or time.time()) - self.start["t0"]

    # ---- rendering ---------------------------------------------------------
    def render(self, w, h):
        c = Canvas(w, h)
        if w < 60 or h < 18:
            msg = [f"Terminal too small ({w}x{h}).",
                   "Airlock needs at least 60x18.",
                   "Resize, or press q to quit."]
            for i, line in enumerate(msg):
                c.put(h // 2 - 1 + i, max(0, (w - len(line)) // 2), line,
                      "warn" if i == 0 else "n")
            return c
        if self.mode == "shell":
            self.render_shell(c)
        else:
            self.render_frame(c)
            getattr(self, "render_" + self.mode.replace("-", "_"))(c)
        if self.modal:
            self.render_modal(c)
        return c

    def render_frame(self, c):
        w, h = c.w, c.h
        sub = {"new-image": "New session › Image",
               "new-tag": "New session › Image › Tag",
               "new-name": "New session › Image › Tag › Name",
               "starting": "Starting", "help": "Help", "settings": "Settings"}
        if self.catalogue_only and self.mode in ("new-image", "new-tag"):
            sub[self.mode] = "Image catalogue"
        if self.start and self.start["verb"] == "Restarting":
            sub["starting"] = "Restarting"
        title = "Airlock" + (f" › {sub[self.mode]}" if self.mode in sub else "")
        c.box(0, 0, h, w, title, USER, style="frame")
        used = HOME_USED / HOME_TOTAL
        bar = "█" * round(used * 10) + "░" * (10 - round(used * 10))
        c.put(h - 2, 3, f"Home {HOME_USED} / {HOME_TOTAL:.0f} GiB {bar}", "dim")
        c.rput(h - 2, w - 3, f"Detach key: {self.detach_name}", "dim")

    def legend(self, c, y, items, cols=3):
        cw = (c.w - 4) // cols
        for i, (key, label) in enumerate(items):
            r, col = divmod(i, cols)
            x = 4 + col * cw
            c.put(y + r, x, f"[{key}]", "key")
            c.put(y + r, x + len(key) + 2, f" {label}")

    def render_main(self, c):
        w = c.w
        c.put(1, 3, "Message of the day: ", "dim")
        c.put(1, 23, clip(MOTD, w - 27))
        if self.banner:
            c.put(2, 3, clip(self.banner[1], w - 6), self.banner[0])
        y = 3
        c.put(y, 3, f"Your sessions ({len(self.sessions)}/{MAX_SESSIONS})",
              "title")
        c.rput(y, w - 3, f"policy: {POLICY}", "dim")
        y += 1
        c.put(y, 5, f"{'#':<4}{'IMAGE':<19}{'NAME':<10}{'STATE':<10}"
                    f"{'TERMINAL':<11}{'UPTIME':<8}", "dim")
        y += 1
        for i, s in enumerate(self.sessions):
            on = i == self.sel
            st = "● running" if s["state"] == "running" else "○ stopped"
            extra = ""
            if s["newer"] and s["tag"] == "latest":
                extra = "newer image"
            if s["state"] == "running" and s["idle"] == "7h 35m":
                extra = "! 25m left"
            line = (f"{'▶ ' if on else '  '}#{s['id']:<3}"
                    f"{clip(self.ref(s), 18):<19}"
                    f"{clip(s['name'] or '-', 9):<10}{st:<10}"
                    f"{s['att'] or '-':<11}{s['age']:<8}")
            style = "sel" if on else "n"
            c.fill(y + i, 3, w - 6, style)
            c.put(y + i, 3, line, style)
            if extra:
                c.put(y + i, 3 + len(line), extra, "sel" if on else
                      ("warn" if "!" in extra else "acc"))
        for i in range(len(self.sessions), MAX_SESSIONS):
            c.put(y + i, 5, f"{'-':<4}(free slot)", "dim")
        y += MAX_SESSIONS + 1
        if self.flash:
            c.put(y, 3, clip(self.flash[1], w - 6), self.flash[0])
        y += 1
        if self.modal:
            return   # keep the dialog uncluttered
        c.hline(y, 3, w - 6)
        y += 1
        self.legend(c, y, [("N", "New session"), ("Enter", "Attach / resume"),
                           ("I", "Image catalogue"), ("R", "Restart"),
                           ("S", "Stop"), ("D", "Remove"),
                           ("F", "Favourites"), ("O", "Settings"),
                           ("H", "Help"), ("Q", "Quit")])
        c.put(y + 5, 4, "↑↓ or j k to move, 1-3 to jump to a session", "dim")

    def image_rows(self):
        rows = []
        imgs = self.sorted_images()
        favs = [i for i in imgs if i["fav"]]
        rest = [i for i in imgs if not i["fav"]]
        if favs:
            rows.append(("hdr", "★ Favourites"))
            rows += [("img", i) for i in favs]
        rows.append(("hdr", "All approved images"))
        rows += [("img", i) for i in rest]
        return rows

    def render_new_image(self, c):
        w = c.w
        y = 2
        c.put(y, 3, "Approved images" if self.catalogue_only
              else "Pick an image", "title")
        c.rput(y, w - 3, f"session {len(self.sessions) + 1} of "
                         f"{MAX_SESSIONS}", "dim")
        sel_img = self.sorted_images()[self.img_sel]
        for kind, v in self.image_rows():
            y += 1
            if kind == "hdr":
                c.put(y, 4, v, "dim")
                continue
            on = v is sel_img
            c.fill(y, 3, w - 6, "sel" if on else "n")
            c.put(y, 3, ("▶ " if on else "  ") + ("★ " if v["fav"] else "  ")
                  + f"{v['name']:<15}" + clip(v["desc"], w - 28),
                  "sel" if on else "n")
        y = c.h - 7
        c.hline(y, 3, w - 6)
        c.put(y + 1, 4, f"{sel_img['name']}: {len(sel_img['tags'])} tags, "
                        f"latest {sel_img['tags'][0][1].lstrip('= ')}", "dim")
        if self.flash:
            c.put(y + 2, 4, self.flash[1], self.flash[0])
        self.legend(c, y + 3, [("Enter", "Choose tag"), ("f", "★ favourite"),
                               ("Esc", "Back")])

    def render_new_tag(self, c):
        w = c.w
        img = self.sorted_images()[self.img_sel]
        y = 2
        c.put(y, 3, f"Pick a tag for {img['name']}", "title")
        c.put(y + 1, 3, clip(img["desc"], w - 6), "dim")
        y += 2
        for i, (tag, note) in enumerate(img["tags"]):
            y += 1
            on = i == self.tag_sel
            st = "sel" if on else "n"
            c.fill(y, 3, w - 6, st)
            label = tag + ("  (default)" if tag == "latest" else "")
            c.put(y, 3, ("▶ " if on else "  ") + f"{label:<20}", st)
            if note:
                dep = "deprecated" in note
                c.put(y, 25, ("! " if dep else "") + note,
                      st if on else ("warn" if dep else "dim"))
        y = c.h - 7
        c.hline(y, 3, w - 6)
        tag = img["tags"][self.tag_sel][0]
        c.put(y + 1, 4, "Moving tag: a restart can offer a newer version."
              if tag == "latest" else
              "Pinned tag: a restart reuses exactly this version.", "dim")
        self.legend(c, y + 3, [("Enter", "Continue"), ("Esc", "Back"),
                               ("↑↓", "Change tag")])

    def render_new_name(self, c):
        w = c.w
        img = self.sorted_images()[self.img_sel]
        tag = img["tags"][self.tag_sel][0]
        y = 2
        c.put(y, 3, "Name it (optional)", "title")
        y += 2
        rows = [("Image:", f"{img['name']}:{tag}"),
                ("Number:", f"#{self.next_id()}   ({len(self.sessions) + 1} "
                            f"of {MAX_SESSIONS} sessions)"),
                ("Disk:", f"home ~ ({HOME_USED} / {HOME_TOTAL:.0f} GiB) + "
                          "a new 10 GiB scratch")]
        for i, (k, v) in enumerate(rows):
            c.put(y + i, 5, k, "dim")
            c.put(y + i, 14, v)
        c.put(y + 4, 5, "Name:", "dim")
        c.put(y + 4, 14, "[" + (self.name_buf + "█").ljust(21) + "]", "input")
        c.put(y + 5, 14, "letters, digits, - _ .   Leave empty to skip.",
              "dim")
        y = c.h - 7
        c.hline(y, 3, w - 6)
        self.legend(c, y + 3, [("Enter", "Start session"), ("Esc", "Back")])

    def render_starting(self, c):
        w = c.w
        st = self.start
        el = self.elapsed()
        y = 2
        c.put(y, 3, f"{st['verb']} #{st['sid']} {st['image']}:{st['tag']}"
                    f"{' (' + st['name'] + ')' if st['name'] else ''}",
              "title")
        y += 2
        t = 0
        spin = "⠋⠙⠹⠸"[int(el * 8) % 4]
        for i, (label, d) in enumerate(START_STEPS):
            label = label.format(ref="airlock/" + st["ref"])
            if st["verb"] == "Restarting" and i == 2:
                label = "Wiping scratch, creating a fresh one (10 GiB)"
            if st["failed"] and st.get("fail_step") == i:
                c.put(y + i, 5, "✗ " + label, "err")
                c.put(y + i, w - 12, "FAILED", "err")
            elif el >= t + d:
                c.put(y + i, 5, "✓ " + label)
                c.put(y + i, w - 12, "done", "ok")
            elif el >= t and not st["failed"]:
                c.put(y + i, 5, spin + " " + label, "b")
                if i == 1:
                    frac = (el - t) / d
                    n = int(frac * 12)
                    c.put(y + i, w - 28, "█" * n + "░" * (12 - n) +
                          f" {int(frac * 340):>3}/340 MB", "acc")
                else:
                    c.put(y + i, w - 12, "…", "b")
            else:
                c.put(y + i, 5, "· " + label, "dim")
            t += d
        y += len(START_STEPS) + 1
        if st["failed"]:
            c.put(y, 5, st["failed"], "err")
            c.put(y + 1, 5, "Nothing was created. The registry may be busy;",
                  "dim")
            c.put(y + 2, 5, "try again in a minute. Reference: err-31be09",
                  "dim")
            self.legend(c, c.h - 4, [("R", "Retry"), ("Esc", "Back to menu")])
        else:
            c.put(y, 5, "You'll be attached as soon as it's ready."
                  if st["after"] == "attach" else
                  "You'll be back in the menu when it's ready.", "dim")
            self.legend(c, c.h - 4, [("Esc", "Cancel")])

    def render_help(self, c):
        d = self.detach_name
        lines = [
            ("title", "Menu keys"),
            ("n", "  ↑↓ or j k  move         Enter  attach (starts it if stopped)"),
            ("n", "  N new   R restart   S stop   D remove   I images"),
            ("n", "  F favourites   O settings   H help   Q quit"),
            ("", ""),
            ("title", "Inside a session"),
            ("n", f"  {d:<14}detach: back here, the session keeps running"),
            ("n", f"  {d + ' ' + d:<14}send the key itself to the program"),
            ("n", "  exit          leave the shell (then the idle policy applies)"),
            ("", ""),
            ("title", "Shortcuts (skip this menu)"),
            ("n", f"  ssh -t {USER}@airlock resume [N]        attach to #N or the latest"),
            ("n", f"  ssh -t {USER}@airlock new ansible:2.15  start and attach"),
            ("n", f"  ssh {USER}@airlock ls [--json]          list sessions"),
        ]
        for i, (st, line) in enumerate(lines):
            c.put(2 + i, 3, clip(line, c.w - 6), st)
        self.legend(c, c.h - 4, [("Esc", "Back")])

    def render_settings(self, c):
        w = c.w
        c.put(2, 3, "Detach key", "title")
        c.put(3, 3, "Leaves a session running and returns to this menu. "
                    "Press it twice to", "dim")
        c.put(4, 3, "send it to the program instead.", "dim")
        for i, (label, _, ok, note) in enumerate(DETACH_OPTIONS):
            on = i == self.set_sel
            st = "sel" if on else ("n" if ok else "dim")
            c.fill(6 + i, 3, w - 6, st)
            mark = "(•)" if i == self.detach_i else ("( )" if ok else " - ")
            c.put(6 + i, 3, ("▶ " if on else "  ") + f"{mark} {label:<9}"
                  + clip(note, w - 25), st)
        c.put(15, 3, "Idle policy (set by your admin): " + POLICY, "dim")
        if self.flash:
            c.put(16, 3, self.flash[1], self.flash[0])
        self.legend(c, c.h - 4, [("Enter", "Use this key"), ("Esc", "Back")])

    def render_modal(self, c):
        m = self.modal
        bw = min(c.w - 8, 64)
        bh = len(m["lines"]) + 5
        x = (c.w - bw) // 2
        y = max(1, min(9, c.h - bh - 2))   # keep the session list visible
        bst = {"err": "err", "warn": "warn"}.get(m["style"], "frame")
        tag = "! " if m["style"] in ("err", "warn") else ""
        for r in range(y, y + bh):
            c.fill(r, x - 2, bw + 4)
        c.box(y, x, bh, bw, tag + m["title"], style=bst, tstyle=bst)
        for i, line in enumerate(m["lines"]):
            c.put(y + 2 + i, x + 3, clip(line, bw - 6))
        bx = x + 3
        for key, label in m["buttons"]:
            c.put(y + bh - 2, bx, f"[{key}]", "key")
            c.put(y + bh - 2, bx + len(key) + 2, f" {label}")
            bx += len(key) + len(label) + 6

    def render_shell(self, c):
        w, h = c.w, c.h
        lines = []
        for line in self.scroll + [self.prompt() + self.inp]:
            while len(line) > w:
                lines.append(line[:w])
                line = line[w:]
            lines.append(line)
        lines = lines[-(h - 1):]
        for i, line in enumerate(lines):
            c.put(i, 0, line, "dim" if line.startswith("[airlock]") else "n")
        if len(lines[-1]) < w:
            c.put(len(lines) - 1, len(lines[-1]), "█")
        s = self.cur
        c.fill(h - 1, 0, w, "bar")
        c.put(h - 1, 0, f" Airlock │ #{s['id']} {self.ref(s)} │ {USER} ", "bar")
        if self.detach_pending:
            right = f" detaching… ({self.detach_name} again = send it) "
        elif self.status_flash:
            right = f" {self.status_flash} "
        else:
            right = f" {self.detach_name}: detach to menu "
        c.rput(h - 1, w, right, "barkey")


# --------------------------------------------------------------------------
# Snapshot states
# --------------------------------------------------------------------------
def add_s3(a, image="ansible", tag="2.15", name="lab", att=""):
    a.sessions.append({"id": 3, "image": image, "tag": tag, "name": name,
                       "state": "running", "att": att, "age": "5m",
                       "idle": "", "digest": "sha256:c41d77e0",
                       "newer": False, "scratch": "0.2 GiB"})
    return a.sessions[-1]


def setup(a, state):
    if state == "main":
        pass
    elif state == "new-image":
        a.key("n")
    elif state == "new-tag":
        a.key("n")
        a.key("ENTER")
    elif state == "new-name":
        a.key("n")
        a.key("ENTER")
        a.key("j")
        a.key("j")
        a.key("ENTER")
        for ch in "lab":
            a.key(ch)
    elif state == "starting":
        a.begin_start("ansible", "2.15", "lab", 3, "attach")
        a.fake_elapsed = 1.25
    elif state == "error-pull":
        a.begin_start("network-tools", "1.3", "", 3, "attach")
        a.fake_elapsed = 1.3
        a.tick()
    elif state == "shell":
        a.enter_shell(add_s3(a))
        for cmd in ("whoami", "ls", "kubectl get pods"):
            a.run_cmd(cmd)
        a.inp = "ansible-playbook site.yml"
    elif state == "detached":
        setup(a, "shell")
        a.detach()
    elif state == "takeover":
        a.cur = a.sessions[0]
        a.demo_takeover()
    elif state == "idle-warning":
        a.set_idle_warning()
    elif state == "restart-newer-image":
        a.key("r")
    elif state == "restart-confirm":
        a.sessions[0]["newer"] = False
        a.key("r")
    elif state == "stop-confirm":
        a.key("s")
    elif state == "remove-confirm":
        a.key("j")
        a.key("d")
    elif state == "error":
        add_s3(a, "k8s-tools", "1.30", "", "detached")
        a.key("n")
    elif state == "settings":
        a.key("o")
        a.key("j")
    elif state == "help":
        a.key("h")
    elif state == "too-small":
        pass
    else:
        raise SystemExit(f"unknown state {state!r}; try --snapshot list")


STATES = ["main", "new-image", "new-tag", "new-name", "starting", "shell",
          "detached", "takeover", "idle-warning", "restart-newer-image",
          "restart-confirm", "stop-confirm", "remove-confirm", "error",
          "error-pull", "settings", "help", "too-small", "shortcuts"]


# --------------------------------------------------------------------------
# Non-interactive shortcuts
# --------------------------------------------------------------------------
def ls_text(sessions, fmt="table"):
    if fmt == "json":
        import json
        return "\n".join(json.dumps({
            "id": s["id"], "image": f"{s['image']}:{s['tag']}",
            "name": s["name"] or None, "state": s["state"],
            "tty": s["att"] == "attached"}, separators=(",", ":"))
            for s in sessions)
    out = [f"{'ID':<4}{'IMAGE':<20}{'NAME':<10}{'STATE':<9}{'TERMINAL':<10}"
           "UPTIME"]
    for s in sessions:
        out.append(f"{s['id']:<4}{s['image'] + ':' + s['tag']:<20}"
                   f"{s['name'] or '-':<10}{s['state']:<9}"
                   f"{s['att'] or '-':<10}{s['age'].replace(' ', '')}")
    return "\n".join(out)


def shortcuts_text():
    d = DETACH_OPTIONS[DEFAULT_DETACH][0]
    u = f"{USER}@airlock"
    return "\n".join([
        f"$ ssh {u} ls",
        ls_text(SESSIONS),
        "",
        f"$ ssh {u} ls --json          # NDJSON; tty = a terminal is attached",
        ls_text(SESSIONS, "json"),
        "",
        f"$ ssh -t {u} resume 2",
        "airlock: starting #2 db-clients:2.3 ... ready",
        f"airlock: attached to #2. Detach: {d} (twice = send it)",
        f"{USER}@db-clients:2.3 #2 ~ $",
        "",
        f"$ ssh -t {u} new ansible:2.15",
        "airlock: pulling airlock/ansible:2.15 ... done",
        f"airlock: started #3 ansible:2.15. Detach: {d} (twice = send it)",
        f"{USER}@ansible:2.15 #3 ~ $",
        "",
        f"$ ssh -t {u} resume 5; echo \"exit=$?\"",
        f"airlock: no session #5. You have #1, #2 (see: ssh {u} ls)",
        "exit=2",
        "",
        f"$ ssh {u} resume 1               # forgot -t",
        f"airlock: resume needs a terminal. Use: ssh -t {u} resume 1",
    ])


def run_shortcut(argv):
    cmd = argv[0]
    app = App()
    if cmd == "ls":
        print(ls_text(app.sessions, "json" if "--json" in argv else "table"))
        return None
    if cmd == "resume":
        n = int(argv[1]) if len(argv) > 1 else app.sessions[0]["id"]
        s = next((x for x in app.sessions if x["id"] == n), None)
        if not s:
            ids = ", ".join(f"#{x['id']}" for x in app.sessions)
            print(f"airlock: no session #{n}. You have {ids} "
                  f"(see: ssh {USER}@airlock ls)", file=sys.stderr)
            sys.exit(2)
        app.sel = app.sessions.index(s)
        app.act_attach(s)
        return app
    if cmd == "new":
        img, _, tag = (argv[1] if len(argv) > 1 else "ansible").partition(":")
        tag = tag or "latest"
        im = next((i for i in app.images if i["name"] == img), None)
        if not im or tag not in [t for t, _ in im["tags"]]:
            print(f"airlock: unknown image {img}:{tag}. "
                  f"Try: ssh -t {USER}@airlock  (then I for the catalogue)",
                  file=sys.stderr)
            sys.exit(2)
        if len(app.sessions) >= MAX_SESSIONS:
            print(f"airlock: you already have {MAX_SESSIONS} of "
                  f"{MAX_SESSIONS} sessions", file=sys.stderr)
            sys.exit(3)
        app.begin_start(img, tag, "", app.next_id(), "attach")
        return app
    print(f"airlock: unknown command {cmd!r}. "
          "Try: ls, resume [N], new IMAGE[:TAG]", file=sys.stderr)
    sys.exit(2)


# --------------------------------------------------------------------------
# curses front-end
# --------------------------------------------------------------------------
KEYMAP_INT = {}


def norm_key(ch):
    if isinstance(ch, str):
        o = ord(ch)
        if ch in ("\n", "\r"):
            return "ENTER"
        if o == 27:
            return "ESC"
        if o in (127, 8):
            return "BS"
        if o == 9:
            return "TAB"
        if o < 32:
            return {28: "C-\\", 29: "C-]", 30: "C-^", 31: "C-_"}.get(
                o, "C-" + chr(o + 96))
        return ch
    return KEYMAP_INT.get(ch)


def init_styles(color):
    A = curses
    st = {"n": 0, "b": A.A_BOLD, "dim": A.A_DIM, "title": A.A_BOLD,
          "sel": A.A_REVERSE | A.A_BOLD, "bar": A.A_REVERSE,
          "barkey": A.A_REVERSE | A.A_BOLD, "key": A.A_BOLD,
          "ok": A.A_BOLD, "warn": A.A_BOLD, "err": A.A_BOLD,
          "acc": A.A_BOLD, "frame": 0, "input": A.A_UNDERLINE}
    if color:
        A.start_color()
        try:
            A.use_default_colors()
            bg = -1
        except curses.error:
            bg = A.COLOR_BLACK
        pairs = {"ok": A.COLOR_GREEN, "warn": A.COLOR_YELLOW,
                 "err": A.COLOR_RED, "acc": A.COLOR_CYAN,
                 "key": A.COLOR_CYAN, "frame": A.COLOR_CYAN}
        for i, (name, fg) in enumerate(pairs.items(), start=1):
            A.init_pair(i, fg, bg)
            st[name] = st[name] | A.color_pair(i)
        A.init_pair(20, A.COLOR_BLACK, A.COLOR_CYAN)
        st["sel"] = A.color_pair(20) | A.A_BOLD
        A.init_pair(21, A.COLOR_WHITE, A.COLOR_BLUE)
        st["bar"] = A.color_pair(21)
        st["barkey"] = A.color_pair(21) | A.A_BOLD
    return st


def draw(stdscr, canvas, styles, ascii_mode):
    stdscr.erase()
    for y in range(canvas.h):
        x = 0
        while x < canvas.w:
            s = canvas.st[y][x]
            x2 = x
            while x2 < canvas.w and canvas.st[y][x2] == s:
                x2 += 1
            seg = "".join(canvas.ch[y][x:x2])
            if ascii_mode:
                seg = seg.translate(ASCII_MAP)
            if y == canvas.h - 1 and x2 == canvas.w:
                seg = seg[:-1]   # never write the bottom-right cell
            try:
                stdscr.addstr(y, x, seg, styles.get(s, 0))
            except curses.error:
                pass
            x = x2
    stdscr.refresh()


def read_escape(stdscr):
    """Decode raw CSI/SS3 arrow sequences that ncurses didn't (some clients
    ignore keypad-transmit mode). A lone Esc stays Esc."""
    stdscr.timeout(30)
    try:
        nxt = stdscr.get_wch()
    except curses.error:
        stdscr.timeout(100)
        return "ESC"
    seq = ""
    if nxt in ("[", "O"):
        while True:
            try:
                c = stdscr.get_wch()
            except curses.error:
                break
            if not isinstance(c, str):
                break
            seq += c
            if c.isalpha() or c == "~":
                break
    stdscr.timeout(100)
    return {"A": "UP", "B": "DOWN", "C": "RIGHT", "D": "LEFT", "H": "HOME",
            "F": "END", "24~": "F12"}.get(seq, "ESC")


def curses_main(stdscr, app, ascii_mode):
    global KEYMAP_INT
    KEYMAP_INT = {curses.KEY_UP: "UP", curses.KEY_DOWN: "DOWN",
                  curses.KEY_LEFT: "LEFT", curses.KEY_RIGHT: "RIGHT",
                  curses.KEY_ENTER: "ENTER", curses.KEY_BACKSPACE: "BS",
                  curses.KEY_RESIZE: "RESIZE", curses.KEY_F12: "F12",
                  curses.KEY_HOME: "HOME", curses.KEY_END: "END"}
    if hasattr(curses, "set_escdelay"):
        curses.set_escdelay(25)   # Esc must feel instant
    curses.raw()   # so Ctrl-\ and Ctrl-c reach us instead of signalling
    stdscr.keypad(True)
    stdscr.timeout(100)
    try:
        curses.curs_set(0)
    except curses.error:
        pass
    styles = init_styles(curses.has_colors() and "NO_COLOR" not in os.environ)
    while not app.quit:
        app.tick()
        h, w = stdscr.getmaxyx()
        draw(stdscr, app.render(w, h), styles, ascii_mode)
        try:
            ch = stdscr.get_wch()
        except curses.error:
            continue
        k = norm_key(ch)
        if k == "ESC":
            k = read_escape(stdscr)
        if os.environ.get("AIRLOCK_KEYLOG"):
            open(os.environ["AIRLOCK_KEYLOG"], "a").write(f"{ch!r} {k!r} {app.mode}\n")
        if k == "RESIZE":
            continue
        if w < 60 or h < 18:
            if k in ("q", "Q"):
                break
            continue
        app.key(k)


def main():
    args = sys.argv[1:]
    ascii_mode = "--ascii" in args or os.environ.get("AIRLOCK_ASCII") == "1"
    args = [a for a in args if a != "--ascii"]
    size = (80, 24)
    if "--size" in args:
        i = args.index("--size")
        size = tuple(int(v) for v in args[i + 1].lower().split("x"))
        del args[i:i + 2]
    if args and args[0] == "--snapshot":
        state = args[1] if len(args) > 1 else "list"
        if state == "list":
            print("\n".join(STATES))
            return
        if state == "shortcuts":
            out = shortcuts_text()
        else:
            app = App()
            setup(app, state)
            w, h = (50, 14) if state == "too-small" else size
            out = app.render(w, h).text()
        print(out.translate(ASCII_MAP) if ascii_mode else out)
        return
    app = run_shortcut(args) if args else App()
    if app is None:
        return
    locale.setlocale(locale.LC_ALL, "")
    os.environ.setdefault("ESCDELAY", "25")
    curses.wrapper(curses_main, app, ascii_mode)


if __name__ == "__main__":
    main()
