"""LDAP-mode E2E checks (roadmap stage B, work item 03). Run by e2e.py when the Core reports an LDAP provider
(`make up-ldap`, auth-sim profile with the simulated Active Directory in images/samba-ad).

Every run creates its own directory people with samba-tool (random names), so runs are repeatable even though
access requests are history (a rejection blocks a new request for 7 days).
"""
import json
import os
import secrets
import time
import urllib.error
import urllib.parse
import urllib.request
import http.cookiejar

ERR_WRONG = "Wrong username or password."


class Browser:
    """Form login like a browser; follows redirects and keeps cookies."""

    def __init__(self, web, user, password):
        self.web = web
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        data = urllib.parse.urlencode({"username": user, "password": password}).encode()
        resp = self.op.open(urllib.request.Request(web + "/login", data=data), timeout=30)
        self.url = resp.geturl()
        q = urllib.parse.parse_qs(urllib.parse.urlparse(self.url).query)
        self.error = (q.get("error") or [""])[0]
        self.level = (q.get("level") or [""])[0]

    def cookie(self, name):
        return next((c.value for c in self.jar if c.name == name), None)

    def call(self, method, path, body=None, ok=(200, 201, 204)):
        req = urllib.request.Request(self.web + path, method=method, headers={"X-Airlock-CSRF": "1", "Content-Type": "application/json"},
                                     data=json.dumps(body).encode() if body is not None else None)
        try:
            resp = self.op.open(req, timeout=30)
            code, text = resp.status, resp.read().decode()
        except urllib.error.HTTPError as e:
            code, text = e.code, e.read().decode()
        if code not in ok:
            raise AssertionError(f"{method} {path} -> {code} {text[:300]}")
        return code, (json.loads(text) if text.strip() else None)


def run(t):
    """t provides: check, log, sh, ssh_run, Web, ROOT, WEB, admin (Web), tmp."""
    web = t.WEB
    adpw = open(os.path.join(t.ROOT, ".secrets/ad_user_password")).read().strip()
    pwfile = os.path.join(t.tmp, "adpw")
    with open(pwfile, "w") as f:
        f.write(adpw + "\n")
    badfile = os.path.join(t.tmp, "adbad")
    with open(badfile, "w") as f:
        f.write("not-the-password\n")
    created_ad = []
    state = {}

    def admin():
        return t.Web("admin", open(os.path.join(t.ROOT, ".secrets/admin_password")).read().strip())

    def samba(args, check=True):
        r = t.sh("docker compose exec -T samba samba-tool " + args, timeout=60)
        if check and r.returncode != 0:
            raise AssertionError(f"samba-tool {args.split()[0:2]} failed: {r.stderr[-300:]}")
        return r

    def ad_user(prefix, given, surname):
        name = f"{prefix}{secrets.token_hex(3)}"
        samba(f"user create {name} '{adpw}' --given-name={given} --surname={surname} --mail-address={name}@corp.airlock.test")
        created_ad.append(name)
        return name

    def ssh_banner(user, pw):
        """SSH password login with LogLevel INFO (OpenSSH hides auth banners at ERROR). Returns (exit, stderr)."""
        env = dict(os.environ, AIRLOCK_PWFILE=pw, SSH_ASKPASS=os.path.join(t.ROOT, "scripts/e2e/askpass.sh"), SSH_ASKPASS_REQUIRE="force")
        import subprocess
        p = subprocess.run(["ssh", "-p", "2222", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=INFO",
                            "-o", "PubkeyAuthentication=no", "-o", "NumberOfPasswordPrompts=1", f"{user}@localhost", "ls"],
                           capture_output=True, text=True, timeout=60, env=env, stdin=subprocess.DEVNULL)
        return p.returncode, p.stderr

    def audit(adm, typ, user):
        """Events about user: as the actor, or as the subject of an admin action (data.username)."""
        evs = adm.api("GET", f"/admin/audit?limit=200&type={typ}")
        return [e for e in evs if e["type"] == typ and (e["user"] == user or (e.get("data") or {}).get("username") == user)]

    def reasons(adm, user):
        return {e["data"].get("reason") for e in audit(adm, "login.failure", user)}

    def status_with_cookie(path, cookie):
        """GET path with only the given cookie (tokens must not work under the other cookie name)."""
        req = urllib.request.Request(web + path, headers={"Cookie": cookie, "X-Airlock-CSRF": "1"})
        try:
            return urllib.request.urlopen(req, timeout=30).status
        except urllib.error.HTTPError as e:
            return e.code

    # ------------------------------------------------------------------ directory user with an account
    def directory_login():
        adm = admin()
        adm.api("DELETE", "/admin/users/dave.olsen", ok=(204, 404))
        adm.api("POST", "/admin/users", {"username": "dave.olsen", "roles": ["user"], "provider": "ldap"})
        b = Browser(web, "dave.olsen", adpw)
        assert b.cookie("airlock_session") and not b.error, f"web login failed: {b.url}"
        _, me = b.call("GET", "/api/me")
        u = me["user"]
        assert u["provider"] == "ldap" and u["provider_name"] == "Active Directory" and u["display_name"] == "Dave Olsen", u
        assert u["email"] == "dave.olsen@corp.airlock.test", "directory e-mail not synced: " + json.dumps(u)
        b2 = Browser(web, "dave.olsen@corp.airlock.test", adpw)
        assert b2.call("GET", "/api/me")[1]["user"]["username"] == "dave.olsen", "UPN login must map to the account"
        code, out, err = t.ssh_run("dave.olsen", "ls", pwfile)
        assert code == 0 and "IMAGE" in out, (code, out, err)
        code, out, err = t.ssh_run("DAVE.OLSEN", "ls", pwfile)
        assert code == 0, f"case-insensitive SSH login failed: {err}"
        state["dave"] = b
    t.check("LDAP: directory user logs in on the web and over SSH with the AD password (UPN and case-insensitive too)", directory_login)

    def stepup():
        b = state["dave"]
        b.call("POST", "/api/web/reauth", {"password": "wrong"}, ok=(403,))
        b.call("POST", "/api/web/reauth", {"password": adpw}, ok=(204,))
    t.check("LDAP: the web step-up for an LDAP user checks the directory password", stepup)

    # ------------------------------------------------------------------ rejections
    def rejections():
        adm = admin()
        for user, pw in [("dave.olsen", "wrong-password"), ("mallory", adpw), ("nobody-" + secrets.token_hex(3), adpw)]:
            b = Browser(web, user, pw)
            assert b.error == ERR_WRONG and not b.cookie("airlock_session") and not b.cookie("airlock_request"), (user, b.url)
        for user in ["dave.olsen", "mallory"]:
            code, err = ssh_banner(user, badfile if user == "dave.olsen" else pwfile)
            assert code == 255 and "Airlock:" not in err, f"{user}: no extra SSH text expected: {err}"
        time.sleep(1)
        assert "wrong_password" in reasons(adm, "dave.olsen"), reasons(adm, "dave.olsen")
        assert "directory_account_disabled" in reasons(adm, "mallory"), reasons(adm, "mallory")
        unknown = [e for e in adm.api("GET", "/admin/audit?limit=200&type=login.failure") if e["user"].startswith("nobody-")]
        assert unknown and unknown[0]["data"]["reason"] == "unknown_user" and unknown[0]["data"]["provider"] == "ldap", unknown[:1]
    t.check("LDAP: wrong password, disabled AD account and unknown user are rejected with the generic text and audited with the reason", rejections)

    # ------------------------------------------------------------------ Q39: local account named like a directory user
    def local_wins():
        adm = admin()
        b = Browser(web, "admin", adpw)  # the AD user "admin" has the AD password, the local admin doesn't
        assert b.error == ERR_WRONG and not b.cookie("airlock_session"), b.url
        fails = [e for e in audit(adm, "login.failure", "admin") if e["data"].get("provider") == "static"]
        assert fails and fails[0]["data"]["reason"] == "wrong_password", fails[:1]
        b = Browser(web, "admin@corp.airlock.test", adpw)
        assert b.error == "This Active Directory account can't sign in to Airlock." and not b.cookie("airlock_session"), b.url
        assert audit(adm, "auth.provider_mismatch", "admin"), "auth.provider_mismatch not audited"
        code, out, err = t.ssh_run("admin", "ls", pwfile)
        assert code == 255, "the AD password must not open the local admin over SSH"
    t.check("LDAP: a local account named like a directory user can't be logged into via LDAP (provider mismatch audited)", local_wins)

    # ------------------------------------------------------------------ access request -> approve -> login -> session
    def request_approve():
        user = ad_user("e2e.req", "Erin", "Request")
        b = Browser(web, user, adpw)
        assert b.url.endswith("/request") and b.cookie("airlock_request") and not b.cookie("airlock_session"), b.url
        _, st = b.call("GET", "/request/state")
        assert st["state"] == "none" and st["username"] == user and st["display_name"] == "Erin Request" and st["provider_name"] == "Active Directory", st
        b.call("GET", "/api/me", ok=(401,))  # the request session is not a web session
        for p in ("/api/me", "/api/sessions", "/api/keys", "/api/admin/info"):
            assert status_with_cookie(p, "airlock_session=" + b.cookie("airlock_request")) == 401, f"request token accepted as a web session: {p}"
        code, err = ssh_banner(user, pwfile)
        assert code == 255 and "Airlock: you don't have access yet. Request it at http" in err, err
        b.call("POST", "/request/submit", {"reason": "x" * 501}, ok=(400,))
        _, st = b.call("POST", "/request/submit", {"reason": "E2E: need net-tools"})
        assert st["state"] == "pending", st
        b.call("POST", "/request/submit", {"reason": "again"}, ok=(409,))
        b = Browser(web, user, adpw)
        assert b.call("GET", "/request/state")[1]["state"] == "pending"
        code, err = ssh_banner(user, pwfile)
        assert "Airlock: your access request is waiting for an admin." in err, err
        adm = admin()
        counts = adm.api("GET", "/admin/access-requests/counts")
        assert counts["pending"] >= 1, counts
        req = next(r for r in adm.api("GET", "/admin/access-requests?status=pending")["requests"] if r["username"] == user)
        assert req["reason"] == "E2E: need net-tools" and req["email"] == f"{user}@corp.airlock.test", req
        adm.api("POST", f"/admin/access-requests/{req['id']}/approve", {"roles": ["user"]}, ok=(204,))
        state["approved_user"] = user  # cleaned up even if a later step fails
        adm.api("POST", f"/admin/access-requests/{req['id']}/approve", {"roles": ["user"]}, ok=(409,))
        assert audit(adm, "access.requested", user) and audit(adm, "access.approved", user), "access audit events missing"
        assert any(e["data"].get("source") == "access_request" for e in audit(adm, "user.created", user)), "user.created missing"
        assert b.call("GET", "/request/state")[1]["state"] == "approved"
        w = Browser(web, user, adpw)
        assert w.cookie("airlock_session") and not w.error, w.url
        assert status_with_cookie("/request/state", "airlock_request=" + w.cookie("airlock_session")) == 401, "web session accepted as a request session"
        _, s = w.call("POST", "/api/sessions", {"image": "base", "tag": "latest"}, ok=(200, 201, 202))
        n = s["number"]
        end = time.time() + 180
        while time.time() < end:
            s = w.call("GET", f"/api/sessions/{n}")[1]
            if s["state"] in ("running", "ended"):
                break
            time.sleep(1)
        assert s["state"] == "running", s
        code, out, err = t.ssh_run(user, "ls", pwfile)
        assert code == 0 and "base:latest" in out, (code, out, err)
        w.call("POST", f"/api/sessions/{n}/stop")
        state["approved_user"] = user
    t.check("LDAP: a user without an account requests access, an admin approves with roles, the user logs in and starts a session", request_approve)

    def request_reject():
        user = ad_user("e2e.rej", "Rita", "Reject")
        b = Browser(web, user, adpw)
        b.call("POST", "/request/submit", {"reason": ""})
        adm = admin()
        req = next(r for r in adm.api("GET", "/admin/access-requests?status=pending")["requests"] if r["username"] == user)
        adm.api("POST", f"/admin/access-requests/{req['id']}/reject", {"note": "Ask your team lead."}, ok=(204,))
        b = Browser(web, user, adpw)
        _, st = b.call("GET", "/request/state")
        assert st["state"] == "rejected" and st["note"] == "Ask your team lead." and st["retry_from"], st
        b.call("POST", "/request/submit", {"reason": "please"}, ok=(409,))
        code, err = ssh_banner(user, pwfile)
        assert "Airlock: your access request was rejected." in err, err
        assert audit(adm, "access.rejected", user), "access.rejected not audited"
        assert any(r["username"] == user for r in adm.api("GET", "/admin/access-requests?status=rejected")["requests"])
    t.check("LDAP: a rejected request shows the rejected page (note, retry date) and blocks a new request", request_reject)

    # ------------------------------------------------------------------ directory down
    def directory_down():
        r = t.sh("docker compose --profile auth-sim stop samba", timeout=120)
        assert r.returncode == 0, r.stderr
        try:
            b = admin()
            assert b.api("GET", "/me")["user"]["username"] == "admin"
            b = Browser(web, "dave.olsen", adpw)
            assert b.error == "Can't reach Active Directory. Try again later." and b.level == "warn", b.url
            code, err = ssh_banner("dave.olsen", pwfile)
            assert "Airlock: can't reach Active Directory. Try again later." in err, err
            check = admin().api("GET", "/admin/providers/check")
            assert check and not check["ok"], check
        finally:
            t.sh("docker compose --profile auth-sim start samba", timeout=120)
            end = time.time() + 180
            while time.time() < end and "healthy" not in t.sh("docker compose --profile auth-sim ps --format '{{.Health}}' samba").stdout:
                time.sleep(2)
        assert Browser(web, "dave.olsen", adpw).cookie("airlock_session"), "directory login after the restart"
    t.check("LDAP: the local admin still logs in when Samba is stopped; directory users see 'can't reach'", directory_down)

    # cleanup
    try:
        adm = admin()
        for u in ["dave.olsen", state.get("approved_user")]:
            if u:
                adm.api("DELETE", f"/admin/users/{u}", ok=(204, 404))
    except Exception as e:  # noqa: BLE001
        t.log(f"ldap cleanup (users) failed: {e}")
    for u in created_ad:
        samba(f"user delete {u}", check=False)
