"""OIDC-mode E2E checks (roadmap stage B, work item 04). Run by e2e.py when the Core reports an OIDC provider
(`make up-oidc`, auth-sim profile with Keycloak). A tiny browser stand-in follows the redirects to Keycloak,
submits its login form and comes back through Airlock's callback.
"""
import html
import json
import os
import re
import secrets
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request
import http.cookiejar


class Recorder(urllib.request.HTTPRedirectHandler):
    def __init__(self):
        self.seen = []
        self.stop_at = None  # don't follow redirects to URLs containing this

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        self.seen.append(newurl)
        if self.stop_at and self.stop_at in newurl:
            return None
        return super().redirect_request(req, fp, code, msg, headers, newurl)


class Browser:
    def __init__(self, web):
        self.web = web
        self.jar = http.cookiejar.CookieJar()
        self.rec = Recorder()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar), self.rec)

    def open(self, url, data=None):
        # Browsers treat http://localhost as a secure context and send Secure cookies there (Keycloak sets its
        # session cookies Secure); Python's cookiejar doesn't, so behave like a browser for localhost.
        for c in self.jar:
            if c.domain.startswith("localhost"):
                c.secure = False
        try:
            resp = self.op.open(urllib.request.Request(url, data=data), timeout=30)
            return resp.geturl(), resp.read().decode("utf-8", "replace")
        except urllib.error.HTTPError as e:
            return e.geturl(), e.read().decode("utf-8", "replace")
        except urllib.error.URLError as e:
            return (self.rec.seen[-1] if self.rec.seen else url), "UNREACHABLE: " + str(e.reason)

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

    def sso(self, user, pw, start="/login/oidc/start"):
        """Runs a sign-in (or step-up) through Keycloak. Returns (final_url, done_page_attrs or None)."""
        self.rec.seen = []
        url, page = self.open(self.web + start)
        if "kc-form-login" in page:
            m = re.search(r'<form[^>]*id="kc-form-login"[^>]*>', page)
            action = html.unescape(re.search(r'action="([^"]+)"', m.group(0)).group(1))
            url, page = self.open(action, urllib.parse.urlencode({"username": user, "password": pw, "credentialId": ""}).encode())
        done = None
        if 'data-mode="' in page:
            done = {k: html.unescape(v) for k, v in re.findall(r'data-(mode|ok|next|msg)="([^"]*)"', page)}
            if done.get("ok") == "true":  # what oidc-done.js does: continue to the next page (same-site navigation)
                url, page = self.open(self.web + done["next"])
        return url, done

    def callback_urls(self):
        return [u for u in self.rec.seen if "/login/oidc/callback" in u]


def error_of(url):
    q = urllib.parse.parse_qs(urllib.parse.urlparse(url).query)
    return (q.get("error") or [""])[0], (q.get("level") or [""])[0]


def run(t):
    web = t.WEB
    kcpw = open(os.path.join(t.ROOT, ".secrets/kc_user_password")).read().strip()
    pwfile = os.path.join(t.tmp, "kcpw")
    with open(pwfile, "w") as f:
        f.write(kcpw + "\n")
    created_kc, state = [], {}
    name = "Keycloak"

    def admin():
        return t.Web("admin", open(os.path.join(t.ROOT, ".secrets/admin_password")).read().strip())

    def kc(args, check=True):
        r = t.sh("docker compose --profile auth-sim exec -T keycloak bash /seed/kc.sh " + args, timeout=120)
        if check and r.returncode != 0:
            raise AssertionError(f"kcadm {args[:40]} failed: {r.stderr[-300:]}")
        return r

    def kc_user(prefix, first, last):
        u = f"{prefix}{secrets.token_hex(3)}"
        kc(f"create users -r airlock -s username={u} -s enabled=true -s firstName={first} -s lastName={last} -s email={u}@idp.airlock.test -s emailVerified=true")
        kc(f"set-password -r airlock --username {u} --new-password '{kcpw}'")
        created_kc.append(u)
        return u

    def audit(adm, typ, user):
        evs = adm.api("GET", f"/admin/audit?limit=200&type={typ}")
        return [e for e in evs if e["type"] == typ and (e["user"] == user or (e.get("data") or {}).get("username") == user)]

    def ssh(user, args, pw=None, key=None):
        env = dict(os.environ)
        cmd = ["ssh", "-p", "2222", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=INFO"]
        if key:
            cmd += ["-i", key, "-o", "IdentitiesOnly=yes", "-o", "PasswordAuthentication=no", "-o", "KbdInteractiveAuthentication=no"]
        else:
            env.update(AIRLOCK_PWFILE=pw, SSH_ASKPASS=os.path.join(t.ROOT, "scripts/e2e/askpass.sh"), SSH_ASKPASS_REQUIRE="force")
            cmd += ["-o", "PubkeyAuthentication=no", "-o", "NumberOfPasswordPrompts=1"]
        p = subprocess.run(cmd + [f"{user}@localhost"] + args, capture_output=True, text=True, timeout=60, env=env, stdin=subprocess.DEVNULL)
        return p.returncode, p.stdout, p.stderr

    def login_page():
        info = json.loads(urllib.request.urlopen(web + "/login/info", timeout=15).read())
        assert info == {"external": "oidc", "display_name": name}, info
    t.check("OIDC: the login page is in OIDC mode (Sign in with Keycloak + local account)", login_page)

    # ------------------------------------------------------------------ login, step-up, key, SSH
    def oidc_login_key_ssh():
        adm = admin()
        adm.api("DELETE", "/admin/users/olivia.oidc", ok=(204, 404))
        adm.api("POST", "/admin/users", {"username": "olivia.oidc", "roles": ["user"], "provider": "oidc"})
        b = Browser(web)
        url, done = b.sso("olivia.oidc", kcpw)
        assert b.cookie("airlock_session") and not error_of(url)[0], (url, done)
        _, me = b.call("GET", "/api/me")
        u = me["user"]
        assert u["username"] == "olivia.oidc" and u["provider"] == "oidc" and u["provider_name"] == name and u["display_name"] == "Olivia Ortiz", u
        assert any(e["data"].get("method") == "oidc" for e in audit(adm, "login.success", "olivia.oidc")), "oidc login not audited"
        # Password step-up is not for OIDC accounts; the IdP popup is.
        b.call("POST", "/api/web/reauth", {"password": kcpw}, ok=(400,))
        url, done = b.sso("olivia.oidc", kcpw, "/login/oidc/start?purpose=stepup&return=" + urllib.parse.quote("/settings#sshkeys-new"))
        assert done and done["mode"] == "stepup" and done["ok"] == "true" and done["next"] == "/settings#sshkeys-new", done
        assert any(e["data"].get("provider") == "oidc" for e in audit(adm, "login.reauth", "olivia.oidc")), "step-up not audited"
        assert b.call("GET", "/api/me")[1]["fresh"] is True
        # The step-up must re-authenticate the same person. Olivia's browser starts it, somebody else signs in at
        # the IdP (fresh browser), and the callback comes back to Olivia's browser: refused, session not fresh-ened.
        other = kc_user("e2e.oth", "Otto", "Other")
        b.rec.stop_at, b.rec.seen = "localhost:8180", []
        b.open(web + "/login/oidc/start?purpose=stepup")
        b.rec.stop_at = None
        authz = next(u for u in b.rec.seen if u.startswith("http://localhost:8180/"))
        c = Browser(web)
        c.rec.stop_at = "/login/oidc/callback"
        _, page = c.open(authz)
        m = re.search(r'<form[^>]*id="kc-form-login"[^>]*>', page)
        c.open(html.unescape(re.search(r'action="([^"]+)"', m.group(0)).group(1)),
               urllib.parse.urlencode({"username": other, "password": kcpw, "credentialId": ""}).encode())
        cb = c.callback_urls()[-1]
        _, page = b.open(cb)
        assert 'data-mode="stepup"' in page and 'data-ok="false"' in page, page[:300]
        assert any(e["data"].get("reason") == "stepup_other_user" for e in audit(adm, "login.reauth_failure", "olivia.oidc")), "other-user step-up not audited"
        key = os.path.join(t.tmp, "oidc_ed25519")
        if os.path.exists(key):
            os.remove(key)
            os.remove(key + ".pub")
        t.sh(f"ssh-keygen -q -t ed25519 -N '' -C olivia@laptop -f {key}")
        _, added = b.call("POST", "/api/keys", {"key": open(key + ".pub").read().strip(), "title": ""}, ok=(201,))
        assert added["title"] == "olivia@laptop", added
        code, out, err = ssh("olivia.oidc", ["ls"], key=key)
        assert code == 0 and "IMAGE" in out, (code, out, err)
        code, out, err = ssh("olivia.oidc", ["ls"], pw=pwfile)
        assert code == 255 and "Airlock: use an SSH key. Add one at http://localhost:8080" in err, err
        state["olivia"] = b
    t.check("OIDC: a user signs in on the web, passes the step-up, adds an SSH key and logs in over SSH with it (passwords refused with the banner)", oidc_login_key_ssh)

    # ------------------------------------------------------------------ access request
    def oidc_request():
        user = kc_user("e2e.oreq", "Rhea", "Request")
        b = Browser(web)
        url, done = b.sso(user, kcpw)
        assert url.endswith("/request") and b.cookie("airlock_request") and not b.cookie("airlock_session"), (url, done)
        _, st = b.call("GET", "/request/state")
        assert st["state"] == "none" and st["provider"] == "oidc" and st["provider_name"] == name and st["display_name"] == "Rhea Request", st
        _, st = b.call("POST", "/request/submit", {"reason": "E2E OIDC"})
        assert st["state"] == "pending", st
        adm = admin()
        req = next(r for r in adm.api("GET", "/admin/access-requests?status=pending")["requests"] if r["username"] == user)
        adm.api("POST", f"/admin/access-requests/{req['id']}/approve", {"roles": ["user"]}, ok=(204,))
        state["approved"] = user
        b2 = Browser(web)
        url, done = b2.sso(user, kcpw)
        assert b2.cookie("airlock_session") and b2.call("GET", "/api/me")[1]["user"]["provider"] == "oidc", (url, done)
    t.check("OIDC: a user without an account requests access, an admin approves, the user signs in", oidc_request)

    # ------------------------------------------------------------------ state, mismatch
    def bad_state():
        b = Browser(web)
        url, _ = b.open(web + "/login/oidc/callback?state=made-up&code=x")
        assert error_of(url)[0] == f"Sign-in with {name} failed. Try again.", url
        # Replay a real callback URL: the state was consumed on first use.
        b = Browser(web)
        url, done = b.sso("olivia.oidc", kcpw)
        cbs = b.callback_urls()
        assert b.cookie("airlock_session") and cbs, (url, cbs)
        url, _ = b.open(cbs[-1])
        assert error_of(url)[0] == f"Sign-in with {name} failed. Try again.", url
        # A callback taken to another browser (no binding cookie) is refused even with a fresh state and code.
        a = Browser(web)
        a.rec.stop_at = "/login/oidc/callback"
        a.sso("olivia.oidc", kcpw)
        cbs = a.callback_urls()
        assert cbs, "no callback URL captured"
        other = Browser(web)
        url, _ = other.open(cbs[-1])
        assert error_of(url)[0] == f"Sign-in with {name} failed. Try again." and not other.cookie("airlock_session"), url
        adm = admin()
        reasons = {e["data"].get("reason") for e in adm.api("GET", "/admin/audit?limit=100&type=login.failure") if e["data"].get("provider") == "oidc"}
        assert {"state_invalid", "binding_mismatch"} <= reasons, reasons
    t.check("OIDC: an unknown or replayed state, or a callback from another browser, is rejected and audited", bad_state)

    def mismatch():
        b = Browser(web)
        url, done = b.sso("admin", kcpw)  # the IdP's "admin" must never become the local admin (Q39)
        assert error_of(url)[0] == f"This {name} account can't sign in to Airlock." and not b.cookie("airlock_session"), url
        assert audit(admin(), "auth.provider_mismatch", "admin"), "auth.provider_mismatch not audited"
    t.check("OIDC: an IdP account named like a local account can't sign in (provider mismatch audited)", mismatch)

    def no_open_redirect():
        # Regression for TEST-REPORT 04 F1: browsers treat "/\\host" and paths with tabs/newlines as other origins.
        for bad in ["/%5Cevil.example", "/%09/evil.example", "/%0A/evil.example", "//evil.example", "https://evil.example"]:
            b = Browser(web)
            _, page = b.open(web + "/login/oidc/start?purpose=stepup&return=" + bad)
            nxt = dict(re.findall(r'data-(mode|ok|next|msg)="([^"]*)"', page)).get("next")
            assert nxt == "/settings#sshkeys", (bad, nxt)
            assert "Sign in first." in page, page[:300]
    t.check("OIDC: the step-up return path can't be turned into an open redirect", no_open_redirect)

    # ------------------------------------------------------------------ RP-initiated logout (work item 05, P5)
    def rp_logout():
        b = Browser(web)
        b.sso("olivia.oidc", kcpw)
        assert b.cookie("airlock_session"), "SSO sign-in failed"
        req = urllib.request.Request(web + "/logout", data=b"", method="POST", headers={"X-Airlock-CSRF": "1"})
        resp = b.op.open(req, timeout=30)
        page = resp.read().decode()
        attrs = {k: html.unescape(v) for k, v in re.findall(r'data-(mode|ok|next|msg)="([^"]*)"', page)}
        assert resp.status == 200 and resp.geturl() == web + "/logout" and attrs.get("mode") == "logout", (resp.status, resp.geturl(), page[:300])
        nxt = attrs.get("next", "")
        assert nxt.startswith("http://localhost:8180/realms/airlock/protocol/openid-connect/logout?"), nxt
        q = urllib.parse.parse_qs(urllib.parse.urlparse(nxt).query)
        assert q.get("id_token_hint") and q.get("client_id") == ["airlock"], q
        assert q.get("post_logout_redirect_uri") == [web + "/login"], q
        assert not b.cookie("airlock_session"), "the Airlock session cookie must be cleared"
        # Follow it like oidc-done.js: Keycloak ends its session and sends the browser back to /login.
        url, _ = b.open(nxt)
        assert urllib.parse.urlparse(url).path == "/login" and url.startswith(web), url
        _, page = b.open(web + "/login/oidc/start")
        assert "kc-form-login" in page, "the IdP session must be gone (Keycloak should ask for the password again)"
    t.check("OIDC: Sign out ends the IdP session too (RP-initiated logout back to /login)", rp_logout)

    # ------------------------------------------------------------------ IdP down
    def idp_down():
        # Stopping Keycloak (start-dev, embedded H2) right after the logins above sometimes loses its users on the
        # next start (seen on fresh volumes); give it a moment to settle first. See TEST-REPORT 04 (F2).
        time.sleep(5)
        r = t.sh("docker compose --profile auth-sim stop keycloak", timeout=120)
        assert r.returncode == 0, r.stderr
        try:
            assert admin().api("GET", "/me")["user"]["username"] == "admin"
            b = Browser(web)
            url, page = b.open(web + "/login/oidc/start")
            err, level = error_of(url)
            # With discovery cached the Core still sends the browser to the IdP, which the browser can't reach;
            # without it (e.g. after a Core restart) Airlock says so itself.
            assert (err == f"Can't reach {name}. Try again later." and level == "warn") or \
                (page.startswith("UNREACHABLE") and url.startswith("http://localhost:8180/")), (url, page[:100])
            assert not b.cookie("airlock_session")
        finally:
            t.sh("docker compose --profile auth-sim start keycloak", timeout=120)
            end = time.time() + 240
            while time.time() < end and "healthy" not in t.sh("docker compose --profile auth-sim ps --format '{{.Health}}' keycloak").stdout:
                time.sleep(3)
            # Keycloak's H2 store has lost its users after a restart before (TEST-REPORT 04 F2): re-run the idempotent seed.
            r = t.sh("docker compose --profile auth-sim run --rm keycloak-seed", timeout=180)
            if r.returncode != 0:
                t.log(f"keycloak-seed after the restart failed: {r.stderr[-300:]}")
        b = Browser(web)
        b.sso("olivia.oidc", kcpw)
        assert b.cookie("airlock_session"), "OIDC sign-in after the IdP restart"
    t.check("OIDC: the local admin still logs in when Keycloak is down; SSO shows 'can't reach'", idp_down)

    # cleanup
    try:
        adm = admin()
        for u in ["olivia.oidc", state.get("approved")]:
            if u:
                adm.api("DELETE", f"/admin/users/{u}", ok=(204, 404))
    except Exception as e:  # noqa: BLE001
        t.log(f"oidc cleanup (users) failed: {e}")
    for u in created_kc:
        uid = kc(f"get users -r airlock -q username={u} -q exact=true --fields id --format csv --noquotes", check=False).stdout.strip()
        if uid:
            kc(f"delete users/{uid} -r airlock", check=False)
