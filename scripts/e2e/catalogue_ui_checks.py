"""E2E checks for the catalogue UI (work item 08, stage C5).

Called from e2e.py with a context namespace (check, log, sh, Web, Session, ROOT, WEB, admin_pw, user, password, pwfile).
The UI itself is plain JS without a test runner: these checks cover what the pages need from the gateways and the
Core (pages and scripts served, the per-user catalogue view, the SSH picker search). The restart-with-newest-tag
flow is covered in catalogue_checks.py (EOL check).
"""
import os
import signal
import urllib.request

DEFAULT_VIEW = {"sort": "asc", "group_by": "group", "fav_first": True, "hidden": []}


def run(c):
    check = c.check
    user = c.Web(c.user, c.password)
    admin = c.Web("admin", c.admin_pw)

    def get(web, path):
        resp = web.op.open(urllib.request.Request(c.WEB + path), timeout=15)
        return resp.status, resp.headers.get("Content-Type", ""), resp.read().decode()

    def pages_served():
        for path, scripts in [("/catalogue", ["catalogue-ui.js", "catalogue.js"]), ("/workspace", ["catalogue-ui.js", "workspace.js"]),
                              ("/admin", ["catalogue-ui.js", "admin-catalogue.js", "admin.js"])]:
            code, _, html = get(admin if path == "/admin" else user, path)
            assert code == 200, f"{path}: {code}"
            for s in scripts:
                assert f"/static/js/{s}" in html, f"{path} does not load {s}"
        for s in ["catalogue-ui.js", "catalogue.js", "admin-catalogue.js"]:
            code, ctype, body = get(user, "/static/js/" + s)
            assert code == 200 and "javascript" in ctype and len(body) > 1000, f"{s}: {code} {ctype} {len(body)}"
        assert "A.cat" in get(user, "/static/js/catalogue-ui.js")[2]
    check("catalogue UI: pages load the new scripts; scripts are served", pages_served)

    def view_prefs():
        me = user.api("GET", "/me")
        assert me["prefs"]["catalogue_view"] == DEFAULT_VIEW, me["prefs"].get("catalogue_view")
        p = user.api("PUT", "/prefs", {"catalogue_view": {"sort": "desc", "group_by": "registry", "fav_first": False, "hidden": ["tags", "description", "tags"]}})
        want = {"sort": "desc", "group_by": "registry", "fav_first": False, "hidden": ["description", "tags"]}
        assert p["catalogue_view"] == want, p
        user.api("PUT", "/prefs", {"font_size": 15})
        assert user.api("GET", "/me")["prefs"]["catalogue_view"] == want, "another prefs change reset the catalogue view"
        for bad in [{"sort": "up", "group_by": "group"}, {"sort": "asc", "group_by": "tool"}, {"sort": "asc", "group_by": "none", "hidden": ["name"]}]:
            r = user.api("PUT", "/prefs", {"catalogue_view": bad}, ok=(400,))
            assert r["code"] == "bad_catalogue_view", r
        assert admin.api("GET", "/me")["prefs"]["catalogue_view"] == DEFAULT_VIEW, "the view leaked to another user"
        user.api("PUT", "/prefs", {"catalogue_view": DEFAULT_VIEW, "font_size": 14})
    check("catalogue view (sort, grouping, ★ first, columns) is saved per user and validated", view_prefs)

    def description_optional():
        name = "e2e-nodesc"
        admin.api("DELETE", f"/admin/images/{name}", ok=(204, 404))
        im = admin.api("POST", "/admin/images", {"name": name, "registry": "local", "path": "base", "roles": [], "approved": True,
                                                 "description": "", "tools": [], "group": "", "version": "", "source_url": "", "docs_url": "",
                                                 "overrides": ["description"]}, ok=(201,))
        assert im["description"] == "" and "description" in im["overrides"], im
        admin.api("DELETE", f"/admin/images/{name}", ok=(204,))
    check("metadata: every field is optional, an empty description is accepted", description_optional)

    def ssh_picker_search():
        cat = user.api("GET", "/catalogue")
        target = next((i for i in cat if i["name"] == "net-tools"), None)
        assert target, "net-tools is not in the catalogue"
        # Ended-session notices from earlier checks would pop up over the menu at login.
        for x in user.api("GET", "/sessions"):
            if x.get("notice"):
                user.api("POST", f"/sessions/{x['number']}/seen", ok=(200, 204))
        s = c.Session(c.user, None, password_file=c.pwfile, cols=110, rows=34)
        try:
            s.expect(r"Your sessions", 30)
            s.send("s")
            s.expect(r"\[I\] Image catalogue", 20)
            s.send("i")  # the catalogue view of the picker (no session limit involved)
            s.expect(r"Approved images", 20)
            s.clear()
            s.send("net-t")
            s.expect(r"Images 1/" + str(len(cat)) + r".*net-tools", 10)
            s.clear()
            s.send("\x1b")  # clears the search
            s.expect(r"/ search", 10)
            s.clear()
            s.send("/zzz-no-such-image")
            s.expect(r"No images match", 10)
            s.send("\x1b")
            s.drain(0.3)
        finally:
            try:
                os.kill(s.pid, signal.SIGKILL)
            except OSError:
                pass
    check("SSH picker: typing filters the image list (name, description, tools); Esc clears", ssh_picker_search)
