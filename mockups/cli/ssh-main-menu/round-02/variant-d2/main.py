#!/usr/bin/env python3
"""Airlock SSH main menu, round 02, variant D2: "Intro + session preview".

Identical to D1 (../variant-d1/main.py) except the intro screen. EXPLORATION:
the menu sits on the left and a read-only preview of your sessions sits on the
right, so you see what "Resume" will open before pressing Enter. The preview
follows the menu: on Resume it highlights that session, on New session it
lists your favourite images, and so on.

Run exactly like D1:
  python3 main.py [--theme NAME --accent rich|muted]
  python3 main.py --snapshot <state> | --gallery
"""
import importlib.util
import sys
from pathlib import Path

sys.dont_write_bytecode = True
_D1 = Path(__file__).resolve().parent.parent / "variant-d1" / "main.py"
_spec = importlib.util.spec_from_file_location("airlock_r02_variant_d1", _D1)
D = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(D)
A, clip = D.A, D.clip


class AppD2(D.AppD):
    VARIANT = "D2"

    def home_label(self, kind, s):
        if kind == "resume":
            return f"Resume last (#{s['id']})", "r"
        return super().home_label(kind, s)

    def home_sub(self, kind, s):
        return None   # the preview pane on the right shows the details

    def render_home(self, c):
        w, h = c.w, c.h
        self.draw_logo(c, 2, x=4)
        greet = (f"Welcome back, {A.USER}" if self.sessions
                 else f"Welcome, {A.USER}")
        c.put(2, 33, greet, "b")
        c.put(3, 33, clip(A.MOTD, w - 36), "dim")
        if self.banner:
            c.put(4, 4, clip(self.banner[1], w - 8), self.banner[0])
        top, ph = 6, h - 10
        lw = 30
        c.box(top, 2, ph, lw, "Start", style="frame", tstyle="title")
        self.home_list(c, 3, top + 1, lw - 2)
        rx, rw = 2 + lw, w - 4 - lw
        kind, sess = self.home_items()[self.home_sel]
        title, lines = self.peek(kind, sess)
        c.box(top, rx, ph, rw, title, style="pane", tstyle="dim")
        y = top + 1
        for item in lines[:ph - 2]:
            if isinstance(item, tuple) and item[0] == "row":
                _, txt, on = item
                st = "psel" if on else "n"
                c.fill(y, rx + 1, rw - 2, st)
                c.put(y, rx + 2, clip(txt, rw - 4), st)
            else:
                txt, st = item if isinstance(item, tuple) else (item, "n")
                c.put(y, rx + 2, clip(txt, rw - 4), st)
            y += 1
        if self.flash:
            c.put(h - 4, 4, clip(self.flash[1], w - 8), self.flash[0])
        else:
            c.put(h - 4, 4, "↑↓ move   ⏎ select   or press the letter",
                  "dim")

    def peek(self, kind, sess):
        n = len(self.sessions)
        if kind in ("resume", "sessions"):
            rows = []
            for s in self.sessions:
                icon = "!" if s["idle"] == "7h 35m" else (
                    "●" if s["state"] == "running" else "○")
                last = "  ← last" if s is self.last_session() else ""
                rows.append(("row", f"{icon} #{s['id']} {self.ref(s):<16}"
                             f"{s['state']:<8}{last}",
                             kind == "resume" and s is sess))
                sub = s["name"] or "no name"
                if s["newer"] and s["tag"] == "latest":
                    sub += " · newer image available"
                rows.append((f"     {sub}", "dim"))
            if not rows:
                rows.append(("No sessions yet.", "dim"))
            hint = ("⏎ attaches to the highlighted session"
                    if kind == "resume" else "⏎ opens the full table")
            return f"Your sessions {n}/{A.MAX_SESSIONS}", \
                rows + ["", (hint, "dim")]
        if kind == "new":
            favs = [i for i in self.sorted_images() if i["fav"]]
            rows = [("Favourites", "dim")]
            rows += [f"★ {i['name']:<11}{clip(i['desc'], 28)}" for i in favs]
            rows += ["", (f"{len(self.images)} approved images in total.",
                          "dim")]
            if n >= A.MAX_SESSIONS:
                rows += ["", (f"! All {A.MAX_SESSIONS} slots in use. Remove "
                              "one first.", "warn")]
            return "New session", rows
        if kind == "options":
            t = D.THEMES[self.theme]
            return "Options", [f"Theme       {t['label']}, {self.accent}",
                               f"Detach key  {self.detach_name} q",
                               "Limits      read-only, set by admin"]
        if kind == "help":
            d = self.detach_name
            return "Help", [f"{d} q   detach from a session",
                            "ssh -t alice@airlock resume",
                            "ssh alice@airlock ls"]
        return "Quit", [("Your sessions keep running.", "dim"),
                        (f"Idle policy: {A.POLICY}.", "dim")]


if __name__ == "__main__":
    D.main(AppD2)
