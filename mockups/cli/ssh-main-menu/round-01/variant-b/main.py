#!/usr/bin/env python3
"""Airlock SSH main menu, round 01, variant B: "Split panes".

Throwaway prototype. Fake data only, no network, no Docker, no SSH.
Python 3 standard library only (curses).

Layout in the style of lazygit/k9s: the sessions list on the left (ending in
a "+ New session" row), details of the selected item on the right, a
one-line key bar at the bottom. Images and tags are picked in two side-by-side
columns. Short confirmations are asked in the status line; bigger dialogs
(newer image, takeover, errors) take over the right pane.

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

LW = 30   # width of the left pane
clip = A.clip


def paragraphs(lines):
    """Join hard-wrapped dialog lines (from variant A) into paragraphs;
    indented and empty lines stay as they are."""
    out, buf = [], ""
    for line in lines:
        if line and not line.startswith(" "):
            buf = f"{buf} {line}" if buf else line
            continue
        if buf:
            out.append(buf)
            buf = ""
        out.append(" " + line.strip().replace("  (this session)", " (yours)")
                   if line else "")
    return out + ([buf] if buf else [])


def wrap(lines, width):
    out = []
    for line in lines:
        ind = " " * (len(line) - len(line.lstrip()))
        out += textwrap.wrap(line, width, subsequent_indent=ind) or [""]
    return out


class AppB(A.App):
    CRUMB = {"new-image": "New session › image", "new-tag": "New session › tag",
             "new-name": "New session › name", "starting": "Starting",
             "help": "Help", "settings": "Settings"}
    MAIN_KEYS = [("N", "new"), ("⏎", "attach"), ("R", "restart"),
                 ("S", "stop"), ("D", "remove"), ("I", "images"),
                 ("O", "settings"), ("?", "help")]

    # ---- navigation: the session list ends with a "+ New session" row ----
    def sel_session(self):
        n = len(self.sessions)
        self.sel = max(0, min(self.sel, n))
        return self.sessions[self.sel] if self.sel < n else None

    def key_main(self, k):
        if k in ("UP", "DOWN", "j", "k", "HOME", "END", "g", "G"):
            self.sel = self.nav(k, len(self.sessions) + 1, self.sel)
            return
        if k == "ENTER" and self.sel_session() is None:
            self.flash = None
            return self.act_new()
        super().key_main("h" if k == "?" else k)

    # ---- frame: title bar, MOTD/banner line, status line, key bar ---------
    def render_frame(self, c):
        w, h = c.w, c.h
        c.fill(0, 0, w, "bar")
        c.put(0, 0, " Airlock ", "barkey")
        crumb = self.CRUMB.get(self.mode, "")
        if self.catalogue_only and self.mode in ("new-image", "new-tag"):
            crumb = "Image catalogue"
        if self.mode == "starting" and self.start and \
                self.start["verb"] == "Restarting":
            crumb = "Restarting"
        if crumb:
            c.put(0, 9, "› " + crumb, "bar")
        used = round(A.HOME_USED / A.HOME_TOTAL * 10)
        c.rput(0, w, f"{A.USER} │ home {A.HOME_USED}/{A.HOME_TOTAL:.0f} GiB "
                     f"{'█' * used}{'░' * (10 - used)} ", "bar")
        if self.banner:
            c.put(1, 1, clip(self.banner[1], w - 2), self.banner[0])
        else:
            c.put(1, 1, "Message of the day: ", "dim")
            c.put(1, 21, clip(A.MOTD, w - 22))
        if self.flash and self.mode != "settings":
            c.put(h - 2, 1, clip(self.flash[1], w - 2), self.flash[0])
        if self.mode == "main" and not self.modal:
            self.legend(c, 0, self.MAIN_KEYS)

    def legend(self, c, y, items, cols=3):
        """Variant B draws every legend as the bottom key bar."""
        w, h = c.w, c.h
        c.fill(h - 1, 0, w, "bar")
        x = 0
        for key, label in items:
            key = {"Enter": "⏎"}.get(key, key)
            if x + len(key) + len(label) + 3 > w:
                break
            c.put(h - 1, x, f" {key}", "barkey")
            c.put(h - 1, x + len(key) + 1, f" {label.lower()} ", "bar")
            x += len(key) + len(label) + 3

    def panes(self, c, ltitle, rtitle, focus="L", lright="", rright="",
              rstyle=None):
        ph = c.h - 4
        lf = focus == "L"
        c.box(2, 0, ph, LW, ltitle, lright, style="frame" if lf else "dim",
              tstyle="title" if lf else "dim")
        rs = rstyle or ("dim" if lf else "frame")
        c.box(2, LW, ph, c.w - LW, rtitle, rright, style=rs,
              tstyle=rstyle or ("dim" if lf else "title"))

    # ---- left pane: sessions ------------------------------------------------
    def draw_sessions(self, c, ghost=None, active=True):
        y = 3
        for i, s in enumerate(self.sessions):
            on = active and i == self.sel
            st = "sel" if on else "n"
            warn = s["idle"] == "7h 35m"
            icon = "!" if warn else ("●" if s["state"] == "running" else "○")
            c.fill(y, 1, LW - 2, st)
            c.put(y, 2, f"{'▶' if on else ' '} #{s['id']} "
                        f"{clip(self.ref(s), 19):<19} {icon}", st)
            if warn:
                sub, sst = f"{s['name'] or 'no name'} · stops in 25m", "warn"
            elif s["state"] == "running":
                sub, sst = f"{s['name'] or 'no name'} · {s['att']} " \
                           f"{s['age']}", "dim"
            else:
                sub, sst = f"{s['name'] or 'no name'} · stopped {s['age']}", \
                    "dim"
            c.put(y + 1, 5, clip(sub, LW - 6), sst)
            y += 2
        if ghost:
            sid, ref, note = ghost
            c.put(y, 2, f"  #{sid} {clip(ref, 19):<19} …", "acc")
            c.put(y + 1, 5, note, "err" if note == "failed" else "dim")
            y += 2
        y += 1
        full = len(self.sessions) >= A.MAX_SESSIONS
        on = active and self.sel == len(self.sessions)
        c.fill(y, 1, LW - 2, "sel" if on else "n")
        c.put(y, 2, f"{'▶' if on else ' '} + New session" +
              (f" ({A.MAX_SESSIONS}/{A.MAX_SESSIONS} used)" if full else ""),
              "sel" if on else ("dim" if full else "acc"))
        free = A.MAX_SESSIONS - len(self.sessions) - (1 if ghost else 0)
        if free > 0:
            c.put(y + 1, 6, f"{free} free slot{'s' if free > 1 else ''}",
                  "dim")

    # ---- main: list left, details right ------------------------------------
    def render_main(self, c):
        s = self.sel_session()
        n = f"Sessions {len(self.sessions)}/{A.MAX_SESSIONS}"
        if s:
            self.panes(c, n, f"#{s['id']} {self.ref(s)}", rright=s["name"])
            self.draw_sessions(c)
            self.draw_details(c, s)
        else:
            self.panes(c, n, "New session")
            self.draw_sessions(c)
            self.draw_new_hint(c)

    def latest_version(self, image):
        img = next(i for i in self.images if i["name"] == image)
        return img["tags"][0][1].split(",")[0].lstrip("= ")

    def draw_details(self, c, s):
        x, y, iw, h = LW + 2, 3, c.w - LW - 4, c.h
        run = s["state"] == "running"
        latest = self.latest_version(s["image"])
        ver = s["tag"] if s["tag"] != "latest" else \
            ("2.16" if s["newer"] else latest)
        rows = [("State", ("● running · " + (s["att"] or "detached")) if run
                 else "○ stopped", "ok" if run else "dim")]
        rows.append(("Uptime", s["age"] + (f"   idle {s['idle']}"
                                           if s["idle"] else ""), "n")
                    if run else ("Stopped", f"for {s['age']}", "n"))
        if s["idle"] == "7h 35m":
            rows.append(("", "! stops in 25 min unless you attach", "warn"))
        rows.append(("Version", f"{ver}  {s['digest']}", "n"))
        if s["newer"] and s["tag"] == "latest":
            rows.append(("", f"↑ newer {latest}: R restarts onto it",
                         "acc"))
        rows += [("Scratch", f"/scratch  {s['scratch']} of 10 GiB", "n"),
                 ("Home", f"~  {A.HOME_USED} / {A.HOME_TOTAL:.0f} GiB", "n"),
                 ("Policy", A.POLICY, "n")]
        for label, val, st in rows:
            c.put(y, x, label, "dim")
            c.put(y, x + 10, clip(val, iw - 10), st)
            y += 1
        c.put(h - 8, x, "⏎", "key")
        c.put(h - 8, x + 2, "attach" if run else "start and attach")
        c.put(h - 7, x, "R", "key")
        c.put(h - 7, x + 2, "restart   ")
        c.put(h - 7, x + 12, "S", "key")
        c.put(h - 7, x + 14, "stop   ")
        c.put(h - 7, x + 21, "D", "key")
        c.put(h - 7, x + 23, "remove")
        c.put(h - 5, x, clip(f"Detach key inside a session: "
                             f"{self.detach_name}", iw), "dim")
        c.put(h - 4, x, "(O to change it)", "dim")

    def draw_new_hint(self, c):
        x, y, iw = LW + 2, 3, c.w - LW - 4
        if len(self.sessions) >= A.MAX_SESSIONS:
            lines = [("warn", f"! You have {A.MAX_SESSIONS} of "
                              f"{A.MAX_SESSIONS} sessions."),
                     ("n", "Remove one you don't need (D) first.")]
        else:
            favs = "   ".join("★ " + i["name"] for i in self.sorted_images()
                              if i["fav"])
            lines = [("n", "Start a container from an approved image."),
                     ("", ""), ("dim", "Favourites"), ("n", "  " + favs),
                     ("", ""),
                     ("n", "⏎  pick image → tag (latest is preselected)"),
                     ("", ""), ("dim", "Skip the menu next time:"),
                     ("dim", f"  ssh -t {A.USER}@airlock new ansible:2.15")]
        for st, line in lines:
            c.put(y, x, clip(line, iw), st)
            y += 1

    # ---- new session: images | tags ---------------------------------------
    def render_new_image(self, c, focus="L"):
        imgs = self.sorted_images()
        img = imgs[self.img_sel]
        self.panes(c, "Images", f"Tags · {img['name']}", focus)
        y = 3
        for kind, v in self.image_rows():
            if kind == "hdr":
                c.put(y, 2, v, "dim")
            else:
                on = v is img
                st = ("sel" if focus == "L" else "b") if on else "n"
                c.fill(y, 1, LW - 2, st)
                c.put(y, 2, f"{'▶' if on else ' '} "
                            f"{'★' if v['fav'] else ' '} {v['name']}", st)
            y += 1
        x, iw = LW + 2, c.w - LW - 4
        y = 3
        for i, (tag, note) in enumerate(img["tags"]):
            on = focus == "R" and i == self.tag_sel
            st = "sel" if on else "n"
            c.fill(y, LW + 1, c.w - LW - 2, st)
            c.put(y, x, f"{'▶' if on else ' '} {tag:<8}", st)
            if note:
                dep = "deprecated" in note
                c.put(y, x + 11, clip(("! " if dep else "") + note, iw - 11),
                      st if on else ("warn" if dep else "dim"))
            y += 1
        y += 1
        for line in wrap([img["desc"]], iw):
            c.put(y, x, line, "dim")
            y += 1
        y += 1
        if focus == "L":
            hint = "latest is preselected. → or ⏎ to change it."
        elif img["tags"][self.tag_sel][0] == "latest":
            hint = "Moving tag: a restart can offer a newer version."
        else:
            hint = "Pinned tag: a restart reuses exactly this version."
        for line in wrap([hint], iw):
            c.put(y, x, line, "dim")
            y += 1
        if focus == "L":
            self.legend(c, 0, [("⏎", "tags"), ("f", "★ favourite"),
                               ("Esc", "back")])
        else:
            self.legend(c, 0, [("⏎", "continue"), ("↑↓", "tag"),
                               ("Esc", "images")])

    def render_new_tag(self, c):
        self.render_new_image(c, focus="R")

    def render_new_name(self, c):
        img = self.sorted_images()[self.img_sel]
        tag = img["tags"][self.tag_sel][0]
        self.panes(c, f"Sessions {len(self.sessions)}/{A.MAX_SESSIONS}",
                   "New session", "R")
        self.draw_sessions(c, ghost=(self.next_id(), f"{img['name']}:{tag}",
                                     "new"), active=False)
        x, y = LW + 2, 3
        rows = [("Image", f"{img['name']}:{tag}"),
                ("Number", f"#{self.next_id()}"),
                ("Home", "~ (shared by all your sessions)"),
                ("Scratch", "a new, empty 10 GiB /scratch")]
        for label, val in rows:
            c.put(y, x, label, "dim")
            c.put(y, x + 10, val)
            y += 1
        y += 1
        c.put(y, x, "Name", "dim")
        c.put(y, x + 10, "[" + (self.name_buf + "█").ljust(21) + "]", "input")
        c.put(y + 1, x + 10, "optional · letters, digits, - _ .", "dim")
        self.legend(c, 0, [("⏎", "start session"), ("Esc", "back")])

    def render_starting(self, c):
        st = self.start
        el = self.elapsed()
        ref = f"{st['image']}:{st['tag']}"
        exists = any(s["id"] == st["sid"] for s in self.sessions)
        self.panes(c, f"Sessions {len(self.sessions)}/{A.MAX_SESSIONS}",
                   f"{st['verb']} #{st['sid']} {ref}", "R",
                   rstyle="err" if st["failed"] else None)
        self.draw_sessions(c, active=False, ghost=None if exists else (
            st["sid"], ref, "failed" if st["failed"] else "starting"))
        x, y, iw = LW + 2, 3, c.w - LW - 4
        t = 0
        spin = "⠋⠙⠹⠸"[int(el * 8) % 4]
        for i, (label, d) in enumerate(A.START_STEPS):
            label = label.format(ref=st["ref"])
            if st["verb"] == "Restarting" and i == 2:
                label = "Fresh scratch (old one wiped)"
            if st["failed"] and st.get("fail_step") == i:
                c.put(y, x, clip("✗ " + label, iw - 8), "err")
                c.rput(y, x + iw, "FAILED", "err")
            elif el >= t + d:
                c.put(y, x, clip("✓ " + label, iw - 6))
                c.rput(y, x + iw, "done", "ok")
            elif el >= t and not st["failed"]:
                if i == 1:
                    frac = (el - t) / d
                    n = int(frac * 8)
                    c.put(y, x, clip(spin + " " + label, iw - 21), "b")
                    c.rput(y, x + iw, "█" * n + "░" * (8 - n) +
                           f" {int(frac * 340):>3}/340 MB", "acc")
                else:
                    c.put(y, x, clip(spin + " " + label, iw - 3), "b")
                    c.rput(y, x + iw, "…", "b")
            else:
                c.put(y, x, clip("· " + label, iw), "dim")
            t += d
            y += 1
        y += 1
        if st["failed"]:
            msg = [st["failed"], "", "Nothing was created. The registry may "
                   "be busy; try again in a minute.", "Reference: err-31be09"]
            for i, line in enumerate(wrap(msg, iw)):
                c.put(y + i, x, line, "err" if i < 2 else "dim")
            self.legend(c, 0, [("R", "retry"), ("Esc", "back to menu")])
        else:
            c.put(y, x, "You'll be attached as soon as it's ready."
                  if st["after"] == "attach" else
                  "You'll be back in the menu when it's ready.", "dim")
            self.legend(c, 0, [("Esc", "cancel")])

    # ---- dialogs: short ones inline, big ones in the right pane ------------
    INLINE = ("stop", "remove", "restart")

    def render_modal(self, c):
        m = self.modal
        w, h = c.w, c.h
        if m["kind"] in self.INLINE:
            s = m["data"]
            q = {"stop": "Processes killed; home + scratch kept.",
                 "remove": f"Deletes it + scratch ({s['scratch']}). "
                           "Home kept.",
                 "restart": f"Home kept, scratch ({s['scratch']}) wiped."
                 }[m["kind"]]
            c.fill(h - 2, 0, w)
            c.put(h - 2, 1, clip(f"{m['title']} {q}", w - 9),
                  "err" if m["style"] == "err" else "warn")
            c.rput(h - 2, w - 1, "[y/N]", "key")
            self.legend(c, 0, [("y", m["buttons"][0][1]), ("n", "cancel"),
                               ("Esc", "cancel")])
            return
        bst = {"err": "err", "warn": "warn"}.get(m["style"], "frame")
        tag = "! " if m["style"] in ("err", "warn") else ""
        c.box(2, LW, h - 4, w - LW, tag + m["title"], style=bst, tstyle=bst)
        x, iw = LW + 2, w - LW - 4
        for i, line in enumerate(wrap(paragraphs(m["lines"]), iw)):
            c.put(4 + i, x, line)
        by = h - 3 - len(m["buttons"])
        for i, (key, label) in enumerate(m["buttons"]):
            c.put(by + i, x, f"[{key}]", "key")
            c.put(by + i, x + len(key) + 3, label)
        self.legend(c, 0, m["buttons"])

    # ---- shell: tmux-like tab bar with every session -----------------------
    def render_shell(self, c):
        super().render_shell(c)
        w, h = c.w, c.h
        c.fill(h - 1, 0, w, "bar")
        c.put(h - 1, 0, " airlock ", "barkey")
        x = 9
        for s in self.sessions:
            cur = s is self.cur
            lab = f" {s['id']}:{self.ref(s)}{'*' if cur else ''} "
            c.put(h - 1, x, lab, "barkey" if cur else "bar")
            x += len(lab)
        d = self.detach_name
        if self.detach_pending:
            right = f" {d} again: send it "
        elif self.status_flash:
            right = f" {self.status_flash} "
        else:
            right = f" {d} menu "
        c.rput(h - 1, w, right, "barkey")


def shortcuts_b():
    d = A.DETACH_OPTIONS[A.DEFAULT_DETACH][0]
    u = f"{A.USER}@airlock"
    js = ",\n ".join(f'{{"id":{s["id"]},"image":"{s["image"]}:{s["tag"]}",'
                  f'"state":"{s["state"]}"}}' for s in A.SESSIONS)
    return "\n".join([
        f"$ ssh {u} ls",
        A.ls_text(A.SESSIONS),
        "",
        f"$ ssh {u} ls -q                  # ids only, for shell loops",
        "\n".join(str(s["id"]) for s in A.SESSIONS),
        "",
        f"$ ssh {u} ls --json              # one JSON array",
        f"[{js}]",
        "",
        f"$ ssh -t {u} resume              # most recent session",
        "airlock ▸ #1 ansible:latest (deploy): newer image 2.17 available,",
        "          R in the menu restarts onto it.",
        f"airlock ▸ attached to #1. {d} = menu, {d} {d} = send {d}",
        f"{A.USER}@ansible:latest #1 ~ $",
        "",
        f"$ ssh -t {u} new ansible:2.15",
        "airlock ▸ #3 ansible:2.15  pull ████████ 340/340 MB  start ✓",
        f"airlock ▸ attached to #3. {d} = menu",
        f"{A.USER}@ansible:2.15 #3 ~ $",
        "",
        f"$ ssh -t {u} resume 5",
        f"airlock ▸ error: no session #5 (you have #1, #2)        exit 2",
    ])


if __name__ == "__main__":
    A.VARIANT, A.VARIANT_NAME = "B", "Split panes"
    A.App = AppB
    A.shortcuts_text = shortcuts_b
    A.main()
