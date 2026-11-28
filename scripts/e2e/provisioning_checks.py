"""Provisioning E2E checks (roadmap stage B7-B9, work item 05). Run by e2e.py when the Core has an external provider:
auto-provisioning rules, the access-request switch, the LDAP directory sync, invalid usernames (both modes) and,
in OIDC mode with SCIM configured, the SCIM checks in scim_checks.py.

Every check sets the provisioning settings it needs; at the end (also on failure) they are cleared back to their
defaults (auto_provision off, access_requests on, scim.group_roles empty). All directory/IdP people are random and
deleted again, together with their Airlock accounts.
"""
import json
import os
import secrets
import subprocess
import time

import ldap_checks
import oidc_checks

SETTINGS = ("auth.auto_provision", "auth.access_requests", "scim.group_roles")
NO_ACCESS = "You don't have access to Airlock. Ask an administrator."
NO_ACCESS_BANNER = "Airlock: you don't have access. Ask an administrator."
DOMAIN_DN = "DC=corp,DC=airlock,DC=test"
USERS_DN = "CN=Users," + DOMAIN_DN


class Ctx:
    """Shared helpers for the provisioning and SCIM checks."""

    def __init__(self, t):
        self.t = t
        self.web = t.WEB
        self.accounts = []  # Airlock accounts to delete at the end
        self.cleanups = []  # directory/IdP cleanups, run at the end even when a check failed

    def admin(self):
        return self.t.Web("admin", open(os.path.join(self.t.ROOT, ".secrets/admin_password")).read().strip())

    def setting(self, key, value):
        self.admin().api("PUT", f"/admin/settings/{key}", {"value": value}, ok=(204,))

    def reset_settings(self):
        adm = self.admin()
        for k in SETTINGS:
            adm.api("DELETE", f"/admin/settings/{k}", ok=(204, 404))

    def user(self, name, adm=None):
        """The admin view of an account (None if it doesn't exist)."""
        return next((u for u in (adm or self.admin()).api("GET", "/admin/users") if u["username"] == name), None)

    def audit(self, typ, user, adm=None):
        evs = (adm or self.admin()).api("GET", f"/admin/audit?limit=300&type={typ}")
        return [e for e in evs if e["type"] == typ and (e["user"] == user or (e.get("data") or {}).get("username") == user)]

    def ssh(self, user, args, pw=None, key=None):
        """SSH with LogLevel INFO (auth banners visible). Returns (exit code, stdout, stderr)."""
        env = dict(os.environ)
        cmd = ["ssh", "-p", "2222", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=INFO",
               "-o", "ConnectTimeout=10"]
        if key:
            cmd += ["-i", key, "-o", "IdentitiesOnly=yes", "-o", "PasswordAuthentication=no", "-o", "KbdInteractiveAuthentication=no"]
        else:
            env.update(AIRLOCK_PWFILE=pw, SSH_ASKPASS=os.path.join(self.t.ROOT, "scripts/e2e/askpass.sh"), SSH_ASKPASS_REQUIRE="force")
            cmd += ["-o", "PubkeyAuthentication=no", "-o", "NumberOfPasswordPrompts=1"]
        p = subprocess.run(cmd + [f"{user}@localhost"] + args, capture_output=True, text=True, timeout=60, env=env, stdin=subprocess.DEVNULL)
        return p.returncode, p.stdout, p.stderr

    def keypair(self, name):
        key = os.path.join(self.t.tmp, f"prov_{name}")
        for f in (key, key + ".pub"):
            if os.path.exists(f):
                os.remove(f)
        self.t.sh(f"ssh-keygen -q -t ed25519 -N '' -C {name}@e2e -f {key}")
        return key

    def key_and_session(self, call, name):
        """With a fresh web login (call = Browser.call): add an SSH key and start a running session. Returns (key, n)."""
        key = self.keypair(name)
        call("POST", "/api/keys", {"key": open(key + ".pub").read().strip(), "title": ""}, ok=(201,))
        _, s = call("POST", "/api/sessions", {"image": "base", "tag": "latest"}, ok=(200, 201, 202))
        n = s["number"]
        end = time.time() + 180
        while time.time() < end:
            s = call("GET", f"/api/sessions/{n}")[1]
            if s["state"] in ("running", "ended"):
                break
            time.sleep(1)
        assert s["state"] == "running", s
        return key, n

    def wait_inactive(self, name, timeout=60):
        """Waits until the account has no running sessions (admin view `active_sessions`)."""
        end = time.time() + timeout
        u = None
        while time.time() < end:
            u = self.user(name)
            if u and u["active_sessions"] == 0:
                return u
            time.sleep(2)
        raise AssertionError(f"{name} still has running sessions: {u}")

    def cleanup_accounts(self):
        try:
            adm = self.admin()
            for u in self.accounts:
                adm.api("DELETE", f"/admin/users/{u}", ok=(204, 404))
        except Exception as e:  # noqa: BLE001
            self.t.log(f"provisioning cleanup (accounts) failed: {e}")


def run(t):
    c = Ctx(t)
    try:
        if "ldap" in t.external:
            run_ldap(t, c)
        if "oidc" in t.external:
            run_oidc(t, c)
            if c.admin().api("GET", "/admin/provisioning")["scim"].get("enabled"):
                import scim_checks
                scim_checks.run(t, c)
    finally:
        try:
            c.reset_settings()
        except Exception as e:  # noqa: BLE001
            t.log(f"provisioning cleanup (settings) failed: {e}")
        c.cleanup_accounts()
        for fn in c.cleanups:
            try:
                fn()
            except Exception as e:  # noqa: BLE001
                t.log(f"provisioning cleanup failed: {e}")


# ====================================================================== LDAP mode (Samba AD)
def run_ldap(t, c):
    web = t.WEB
    Browser = ldap_checks.Browser
    adpw = open(os.path.join(t.ROOT, ".secrets/ad_user_password")).read().strip()
    pwfile = os.path.join(t.tmp, "prov_adpw")
    with open(pwfile, "w") as f:
        f.write(adpw + "\n")
    created_ad, containers, made_role = [], [], []
    c.cleanups.append(lambda: ldap_cleanup(t, c, created_ad, containers, made_role))

    def samba(args, check=True):
        r = t.sh("docker compose exec -T samba samba-tool " + args, timeout=60)
        if check and r.returncode != 0:
            raise AssertionError(f"samba-tool {args.split()[0:2]} failed: {r.stderr[-300:]}")
        return r

    def ad_user(prefix, extra=""):
        name = f"{prefix}{secrets.token_hex(3)}"
        samba(f"user create {name} '{adpw}' --use-username-as-cn --given-name=Prov --surname=Test --mail-address={name}@corp.airlock.test {extra}")
        created_ad.append(name)
        c.accounts.append(name)
        return name

    def rules(*rs, mode="rules"):
        c.setting("auth.auto_provision", {"mode": mode, "rules": list(rs)})

    def provisioned(name, roles, rule=None):
        """The account exists with these roles and its creation is audited as auto-provisioned."""
        adm = c.admin()
        u = c.user(name, adm)
        assert u and u["provider"] == "ldap" and sorted(u["roles"]) == sorted(roles) and not u["disabled"], u
        evs = [e for e in c.audit("user.created", name, adm) if e["data"].get("source") == "auto_provision"]
        assert evs, f"user.created (source auto_provision) not audited for {name}"
        if rule:
            assert evs[0]["data"].get("rule") == rule, evs[0]

    def not_provisioned(name):
        """Without a matching rule the person gets the request page (requests on) and no account."""
        b = Browser(web, name, adpw)
        assert b.url.endswith("/request") and b.cookie("airlock_request") and not b.cookie("airlock_session"), b.url
        assert c.user(name) is None, f"{name} must not get an account"

    adm = c.admin()
    if not any(r["name"] == "image-custom" for r in adm.api("GET", "/admin/roles")):
        adm.api("PUT", "/admin/roles/image-custom", {"description": "E2E: custom images", "permissions": ["image:custom"]}, ok=(204,))
        made_role.append("image-custom")

    def mode_all():
        c.setting("auth.access_requests", True)
        rules(mode="all")
        user = ad_user("e2e.all")
        b = Browser(web, user, adpw)
        assert b.cookie("airlock_session") and not b.error, b.url
        assert b.call("GET", "/api/me")[1]["user"]["username"] == user
        provisioned(user, ["user"])
        # SSH password logins auto-provision too
        user2 = ad_user("e2e.ssh")
        code, out, err = c.ssh(user2, ["ls"], pw=pwfile)
        assert code == 0 and "IMAGE" in out, (code, out, err)
        provisioned(user2, ["user"])
    t.check("PROV/LDAP: mode 'all' creates an account (role user) on the first web or SSH password login, audited as auto_provision", mode_all)

    def pending_approved():
        c.reset_settings()
        user = ad_user("e2e.pend")
        b = Browser(web, user, adpw)
        _, st = b.call("POST", "/request/submit", {"reason": "E2E pending"})
        assert st["state"] == "pending", st
        rules(mode="all")
        w = Browser(web, user, adpw)
        assert w.cookie("airlock_session") and not w.error, w.url
        adm = c.admin()
        assert any(r["username"] == user for r in adm.api("GET", "/admin/access-requests?status=approved")["requests"]), "request not approved"
        assert not any(r["username"] == user for r in adm.api("GET", "/admin/access-requests?status=pending")["requests"]), "still pending"
        assert any(e["data"].get("source") == "auto_provision" for e in c.audit("access.approved", user, adm)), "access.approved not audited"
        assert b.call("GET", "/request/state")[1]["state"] == "approved"
    t.check("PROV/LDAP: a pending access request is approved when the person is auto-provisioned", pending_approved)

    def group_rule():
        c.setting("auth.access_requests", True)
        rules({"name": "E2E nested", "ldap_group": "CN=airlock-users," + USERS_DN, "roles": ["user", "image-custom"]})
        member = ad_user("e2e.grp")
        samba(f"group addmembers airlock-dba {member}")  # airlock-dba is a member of airlock-users (nested)
        b = Browser(web, member, adpw)
        assert b.cookie("airlock_session") and not b.error, b.url
        provisioned(member, ["user", "image-custom"], rule="E2E nested")
        not_provisioned(ad_user("e2e.nogrp"))
    t.check("PROV/LDAP: an ldap_group rule matches nested membership (airlock-dba in airlock-users) and gives the rule's roles", group_rule)

    def filter_rule():
        dept = "E2E-" + secrets.token_hex(3)
        rules({"ldap_filter": f"(department={dept})", "roles": ["user"]})
        inside = ad_user("e2e.flt", f"--department={dept}")
        b = Browser(web, inside, adpw)
        assert b.cookie("airlock_session") and not b.error, b.url
        provisioned(inside, ["user"])
        not_provisioned(ad_user("e2e.noflt", "--department=Other"))
    t.check("PROV/LDAP: an ldap_filter rule is evaluated against the user's own entry", filter_rule)

    def ou_rule():
        ctr = f"e2e{secrets.token_hex(3)}"
        dn = f"CN={ctr},{USERS_DN}"
        r = t.sh(f"printf 'dn: {dn}\\nobjectClass: container\\n' | docker compose exec -T samba ldbadd -H /var/lib/samba/private/sam.ldb", timeout=60)
        assert r.returncode == 0, r.stderr[-300:]
        containers.append(dn)
        rules({"name": "E2E OU", "ldap_ou": dn.lower(), "roles": ["user"]})  # DN comparison is case-insensitive
        inside = ad_user("e2e.ou", f"--userou='CN={ctr},CN=Users'")
        b = Browser(web, inside, adpw)
        assert b.cookie("airlock_session") and not b.error, b.url
        provisioned(inside, ["user"], rule="E2E OU")
        not_provisioned(ad_user("e2e.noou"))
    t.check("PROV/LDAP: an ldap_ou rule matches people under that DN only", ou_rule)

    def requests_off():
        c.reset_settings()
        early = ad_user("e2e.cls")
        rb = Browser(web, early, adpw)  # a request session opened while requests were still on
        assert rb.cookie("airlock_request"), rb.url
        c.setting("auth.access_requests", False)
        rules({"ldap_group": "CN=airlock-dba," + USERS_DN, "roles": ["user"]})
        user = ad_user("e2e.off")
        b = Browser(web, user, adpw)
        assert b.error == NO_ACCESS and not b.cookie("airlock_session") and not b.cookie("airlock_request"), b.url
        code, err = ldap_checks_banner(c, user, pwfile)
        assert code == 255 and NO_ACCESS_BANNER in err and "http" not in err and "Request it at" not in err, err
        assert rb.call("GET", "/request/state")[1]["state"] == "closed"
        _, out = rb.call("POST", "/request/submit", {"reason": "please"}, ok=(403,))
        assert out.get("code") == "requests_off", out
        assert c.user(user) is None and c.user(early) is None
    t.check("PROV/LDAP: no matching rule + access requests off: 'no access' text, SSH banner without URL, request page closed", requests_off)

    def bad_username():
        c.reset_settings()
        user = ad_user("9e2e")  # sAMAccountName starting with a digit: not a valid Airlock username
        b = Browser(web, user, adpw)
        assert b.error == f"Your Active Directory username “{user}” can't be used in Airlock. Ask an administrator." and \
            not b.cookie("airlock_session") and not b.cookie("airlock_request"), b.url
        code, err = ldap_checks_banner(c, user, pwfile)
        assert "Airlock: your Active Directory username can't be used here. Ask an administrator." in err, err
        b = Browser(web, user, "wrong-" + adpw)  # only after a successful authentication (no enumeration)
        assert b.error == ldap_checks.ERR_WRONG, b.url
    t.check("PROV/LDAP: a directory user with an unusable username gets a clear text and banner (only with the right password)", bad_username)

    def unicode_twin():
        # TEST-REPORT 05 T1 F1: 'İ' (U+0130) must not be case-folded onto 'i' and reach another person's account.
        c.reset_settings()
        h = secrets.token_hex(3)
        victim, twin = f"e2e.kix{h}", f"e2e.k\u0130x{h}"
        for n in (victim, twin):
            samba(f"user create '{n}' '{adpw}' --use-username-as-cn")
            created_ad.append(n)
        c.accounts.append(victim)
        c.admin().api("POST", "/admin/users", {"username": victim, "roles": ["user"], "provider": "ldap"})
        b = Browser(web, twin, adpw)
        assert not b.cookie("airlock_session") and b.error == \
            f"Your Active Directory username “{twin}” can't be used in Airlock. Ask an administrator.", (b.url, b.error)
        code, err = ldap_checks_banner(c, twin, pwfile)
        assert code == 255 and "can't be used here" in err, (code, err)
        assert Browser(web, victim, adpw).call("GET", "/api/me")[1]["user"]["username"] == victim
    t.check("PROV/LDAP: a directory name differing only by a Unicode case fold (İ) can't reach another account", unicode_twin)

    def directory_sync():
        c.reset_settings()
        rules(mode="all")
        user = ad_user("e2e.sync")
        b = Browser(web, user, adpw)
        assert b.cookie("airlock_session"), b.url
        key, n = c.key_and_session(b.call, user)
        code, out, err = c.ssh(user, ["ls"], key=key)
        assert code == 0 and "IMAGE" in out, (code, out, err)
        samba(f"user disable {user}")
        run = c.admin().api("POST", "/admin/provisioning/ldap-sync")
        assert run["result"] == "ok" and run["disabled"] >= 1, run
        u = c.wait_inactive(user)
        assert u["disabled"] and u["disabled_by"] == "directory", u
        assert any(e["data"].get("source") == "directory" for e in c.audit("user.deactivated", user)), "user.deactivated not audited"
        b.call("GET", "/api/me", ok=(401,))  # web session gone
        code, out, err = c.ssh(user, ["ls"], key=key)
        assert code == 255, f"SSH key login must be refused: {code} {out} {err}"
        samba(f"user enable {user}")
        run = c.admin().api("POST", "/admin/provisioning/ldap-sync")
        assert run["result"] == "ok" and run["reenabled"] >= 1, run
        u = c.user(user)
        assert not u["disabled"] and not u.get("disabled_by"), u
        code, out, err = c.ssh(user, ["ls"], key=key)
        assert code == 0, f"SSH key login after re-enable: {code} {err}"
        w = Browser(web, user, adpw)
        s = w.call("GET", f"/api/sessions/{n}")[1]
        assert s["state"] == "ended", s
        assert c.admin().api("GET", "/admin/provisioning")["ldap_sync"]["runs"][0]["reenabled"] >= 1
    t.check("PROV/LDAP: directory sync disables an AD-disabled user (key login refused, sessions ended) and re-enables them", directory_sync)



def ldap_cleanup(t, c, created_ad, containers, made_role):
    c.cleanup_accounts()
    for u in created_ad:
        t.sh(f"docker compose exec -T samba samba-tool user delete {u}", timeout=60)
    for dn in containers:
        t.sh(f"docker compose exec -T samba ldbdel -H /var/lib/samba/private/sam.ldb '{dn}'", timeout=60)
    for r in made_role:
        c.admin().api("DELETE", f"/admin/roles/{r}", ok=(204, 404, 409))


def ldap_checks_banner(c, user, pwfile):
    code, out, err = c.ssh(user, ["ls"], pw=pwfile)
    return code, err


# ====================================================================== OIDC mode (Keycloak)
class KC:
    """Throwaway Keycloak people (kcadm via images/keycloak/kc.sh); deleted by cleanup()."""

    def __init__(self, t):
        self.t = t
        self.pw = open(os.path.join(t.ROOT, ".secrets/kc_user_password")).read().strip()
        self.created = []

    def kc(self, args, check=True):
        r = self.t.sh("docker compose --profile auth-sim exec -T keycloak bash /seed/kc.sh " + args, timeout=120)
        if check and r.returncode != 0:
            raise AssertionError(f"kcadm {args[:40]} failed: {r.stderr[-300:]}")
        return r

    def user(self, prefix, email=None, verified=True, group=None):
        u = f"{prefix}{secrets.token_hex(3)}"
        email = email or f"{u}@idp.airlock.test"
        self.kc(f"create users -r airlock -s username={u} -s enabled=true -s firstName=Prov -s lastName=Test -s email={email} "
                f"-s emailVerified={'true' if verified else 'false'}")
        self.created.append(u)
        self.kc(f"set-password -r airlock --username {u} --new-password '{self.pw}'")
        if group:
            uid = self.id("users", f"username={u}")
            gid = self.id("groups", f"search={group}")
            self.kc(f"update users/{uid}/groups/{gid} -r airlock -n")
        return u

    def id(self, kind, query):
        out = self.kc(f"get {kind} -r airlock -q {query} -q exact=true --fields id --format csv --noquotes").stdout.strip()
        assert out, f"keycloak: no {kind} for {query}"
        return out.splitlines()[0]

    def cleanup(self):
        for u in self.created:
            uid = self.kc(f"get users -r airlock -q username={u} -q exact=true --fields id --format csv --noquotes", check=False).stdout.strip()
            if uid:
                self.kc(f"delete users/{uid} -r airlock", check=False)


def run_oidc(t, c):
    web = t.WEB
    kc = KC(t)
    c.kc = kc
    c.cleanups.append(kc.cleanup)
    error_of = oidc_checks.error_of

    def sso(user):
        b = oidc_checks.Browser(web)
        url, done = b.sso(user, kc.pw)
        return b, url

    def provisioned(name, roles, rule=None):
        adm = c.admin()
        u = c.user(name, adm)
        assert u and u["provider"] == "oidc" and sorted(u["roles"]) == sorted(roles) and not u["disabled"], u
        evs = [e for e in c.audit("user.created", name, adm) if e["data"].get("source") == "auto_provision"]
        assert evs, f"user.created (source auto_provision) not audited for {name}"
        if rule:
            assert evs[0]["data"].get("rule") == rule, evs[0]

    def to_request(name):
        b, url = sso(name)
        assert url.endswith("/request") and b.cookie("airlock_request") and not b.cookie("airlock_session"), url
        assert c.user(name) is None, f"{name} must not get an account"

    def claim_rule():
        c.reset_settings()
        c.setting("auth.auto_provision", {"mode": "rules", "rules": [
            {"name": "E2E admins", "claim": "groups", "values": ["airlock-admins"], "roles": ["admin", "user"]}]})
        user = kc.user("e2e.adm", group="airlock-admins")
        c.accounts.append(user)
        b, url = sso(user)
        assert b.cookie("airlock_session") and not error_of(url)[0], url
        provisioned(user, ["admin", "user"], rule="E2E admins")
        other = kc.user("e2e.ops", group="airlock-ops")  # in a group, but not the rule's
        c.accounts.append(other)
        to_request(other)
    t.check("PROV/OIDC: a claim rule (groups contains airlock-admins) creates the account with roles admin,user", claim_rule)

    def email_rule():
        dom = f"e2e{secrets.token_hex(3)}.test"
        c.setting("auth.auto_provision", {"mode": "rules", "rules": [{"email_domain": dom, "roles": ["user"]}]})
        user = kc.user("e2e.dom")
        kc.kc(f"update users/{kc.id('users', 'username=' + user)} -r airlock -s email={user}@{dom}")
        c.accounts.append(user)
        b, url = sso(user)
        assert b.cookie("airlock_session") and not error_of(url)[0], url
        provisioned(user, ["user"])
        unverified = kc.user("e2e.unv", email=f"x{secrets.token_hex(2)}@{dom}", verified=False)
        c.accounts.append(unverified)
        to_request(unverified)  # an e-mail the IdP marks as unverified never matches
    t.check("PROV/OIDC: an email_domain rule matches verified e-mail addresses of that domain only", email_rule)

    def requests_off():
        c.reset_settings()
        c.setting("auth.access_requests", False)
        user = kc.user("e2e.nac")
        c.accounts.append(user)
        b, url = sso(user)
        assert url.startswith(web + "/login") and error_of(url)[0] == NO_ACCESS, url
        assert not b.cookie("airlock_session") and not b.cookie("airlock_request")
        assert c.user(user) is None
    t.check("PROV/OIDC: with access requests off a person without an account lands on /login with the 'no access' text", requests_off)

    def bad_username():
        c.reset_settings()
        user = kc.user("9e2e")  # preferred_username starting with a digit
        b, url = sso(user)
        assert url.startswith(web + "/login") and \
            error_of(url)[0] == f"Your Keycloak username “{user}” can't be used in Airlock. Ask an administrator.", url
        assert not b.cookie("airlock_session") and not b.cookie("airlock_request")
    t.check("PROV/OIDC: an IdP user whose username can't be an Airlock username gets a clear text", bad_username)
