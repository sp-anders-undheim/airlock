"""SCIM 2.0 E2E checks (roadmap stage B7, work item 05). Run by provisioning_checks.py in OIDC mode when the Core has
SCIM configured (config/airlock.oidc.jsonc). The test plays an Entra ID style provisioning client against
http://localhost:8080/scim/v2 with the bearer token from .secrets/scim_token; Keycloak is the IdP people sign in with.
"""
import json
import os
import secrets
import urllib.error
import urllib.parse
import urllib.request

import oidc_checks

PATCH_OP = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
USER_SCHEMA = "urn:ietf:params:scim:schemas:core:2.0:User"
GROUP_SCHEMA = "urn:ietf:params:scim:schemas:core:2.0:Group"
ERROR_SCHEMA = "urn:ietf:params:scim:api:messages:2.0:Error"


class SCIM:
    """Minimal SCIM client (Entra-like headers)."""

    def __init__(self, web, token):
        self.base = web + "/scim/v2"
        self.token = token

    def req(self, method, path, body=None, token=None, raw=None, headers=None):
        h = {"Content-Type": "application/scim+json", "Accept": "application/scim+json", "User-Agent": "Airlock-E2E-SCIM (Entra-like)"}
        tok = self.token if token is None else token
        if tok:
            h["Authorization"] = "Bearer " + tok
        h.update(headers or {})
        data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
        r = urllib.request.Request(self.base + path, data=data, method=method, headers=h)
        try:
            resp = urllib.request.urlopen(r, timeout=30)
            code, hdrs, text = resp.status, resp.headers, resp.read().decode()
        except urllib.error.HTTPError as e:
            code, hdrs, text = e.code, e.headers, e.read().decode()
        try:
            out = json.loads(text) if text.strip() else None
        except ValueError:
            out = {"_raw": text[:300]}
        return code, out, hdrs

    def ok(self, method, path, body=None, want=(200,)):
        code, out, hdrs = self.req(method, path, body)
        assert code in want, f"SCIM {method} {path} -> {code} {json.dumps(out)[:300]}"
        return out, hdrs

    def patch(self, kind, rid, *ops, want=(200, 204)):
        return self.ok("PATCH", f"/{kind}/{rid}", {"schemas": [PATCH_OP], "Operations": list(ops)}, want)[0]

    def find_user(self, name):
        out, _ = self.ok("GET", "/Users?filter=" + urllib.parse.quote(f'userName eq "{name}"'))
        return out


def user_body(name, display=None, ext=None, active=True):
    return {"schemas": [USER_SCHEMA], "userName": name, "externalId": ext or ("ext-" + name), "active": active,
            "displayName": display or "Scim " + name, "name": {"formatted": display or "Scim " + name, "givenName": "Scim", "familyName": name},
            "emails": [{"value": f"{name}@idp.airlock.test", "type": "work", "primary": True}]}


def run(t, c):
    web = t.WEB
    token = open(os.path.join(t.ROOT, ".secrets/scim_token")).read().strip()
    s = SCIM(web, token)
    kc = c.kc
    state = {"groups": []}

    def cleanup():
        for gid in state["groups"]:
            s.req("DELETE", f"/Groups/{gid}")
    c.cleanups.insert(0, cleanup)

    def sso(user):
        b = oidc_checks.Browser(web)
        url, _ = b.sso(user, kc.pw)
        return b, url

    # ------------------------------------------------------------------ auth + discovery
    def auth():
        wrong = "wrong-" + secrets.token_hex(16)
        for tok in ("", wrong):
            code, out, hdrs = s.req("GET", "/Users", token=tok)
            assert code == 401 and "Bearer" in (hdrs.get("WWW-Authenticate") or ""), (code, out, dict(hdrs))
            assert out and ERROR_SCHEMA in out.get("schemas", []) and out.get("status") == "401", out
        # the auth scheme is case-insensitive (RFC 7235), Basic and query tokens are not accepted
        code, _, _ = s.req("GET", "/Users", token="", headers={"Authorization": "bearer " + token})
        assert code == 200, f"lower-case bearer scheme: {code}"
        for hdr in ("Basic " + token, "Bearer " + token[:-1]):
            assert s.req("GET", "/Users", token="", headers={"Authorization": hdr})[0] == 401, hdr[:6]
        # a signed-in admin's cookie is not a SCIM credential
        adm = c.admin()
        code, _, _ = s.req("GET", "/Users", token="", headers={"Cookie": "airlock_session=" + adm.token})
        assert code == 401, code
        evs = adm.api("GET", "/admin/audit?limit=50&type=scim.auth_failure")
        assert evs and evs[0]["channel"] == "scim", evs[:1]
        assert wrong not in json.dumps(evs) and token not in json.dumps(evs), "a token value reached the audit log"
    t.check("SCIM: requests without, with a wrong bearer token or with a session cookie get 401 (audited without the token)", auth)

    def discovery():
        out, hdrs = s.ok("GET", "/ServiceProviderConfig")
        assert hdrs.get("Content-Type", "").startswith("application/scim+json"), dict(hdrs)
        assert out["patch"]["supported"] is True and out["bulk"]["supported"] is False and out["filter"]["supported"] is True, out
        out, _ = s.ok("GET", "/ResourceTypes")
        assert {r["name"] for r in out["Resources"]} >= {"User", "Group"}, out
        out, _ = s.ok("GET", "/Schemas")
        assert {r["id"] for r in out["Resources"]} >= {USER_SCHEMA, GROUP_SCHEMA}, [r["id"] for r in out["Resources"]]
    t.check("SCIM: discovery endpoints (ServiceProviderConfig, ResourceTypes, Schemas)", discovery)

    # ------------------------------------------------------------------ create -> SSO without a request
    def create_login():
        c.reset_settings()
        name = kc.user("e2e.scim")
        c.accounts.append(name)
        out, hdrs = s.ok("POST", "/Users", user_body(name), want=(201,))
        assert out["id"] and out["userName"] == name and out["active"] is True, out
        assert hdrs.get("Location", "").endswith("/scim/v2/Users/" + out["id"]), dict(hdrs)
        state["user"], state["uid"] = name, out["id"]
        code, err, _ = s.req("POST", "/Users", user_body(name))
        assert code == 409 and err.get("scimType") == "uniqueness", (code, err)
        lst = s.find_user(name)
        assert lst["totalResults"] == 1 and lst["Resources"][0]["id"] == out["id"], lst
        assert s.ok("GET", f"/Users/{out['id']}")[0]["userName"] == name
        page, _ = s.ok("GET", "/Users?startIndex=1&count=1")
        assert page["itemsPerPage"] == 1 and page["startIndex"] == 1 and page["totalResults"] >= 1, page
        u = c.user(name)
        assert u["managed_by"] == "scim" and u["provider"] == "oidc" and u["roles"] == ["user"], u
        assert any(e["data"].get("source") == "scim" for e in c.audit("user.created", name)), "user.created (scim) not audited"
        b, url = sso(name)  # auto-provisioning is off and no request was made: SCIM created the account
        assert b.cookie("airlock_session") and b.call("GET", "/api/me")[1]["user"]["username"] == name, url
    t.check("SCIM: POST /Users creates an account (409 on repeat, filter + paging); the person signs in without a request", create_login)

    # ------------------------------------------------------------------ groups -> roles
    def group_roles():
        uid, name = state["uid"], state["user"]
        gname = "E2E Ops " + secrets.token_hex(3)
        c.setting("scim.group_roles", [{"group": gname, "roles": ["admin", "user"]}])
        g, _ = s.ok("POST", "/Groups", {"schemas": [GROUP_SCHEMA], "displayName": gname, "externalId": "ext-" + gname,
                                        "members": [{"value": uid}]}, want=(201,))
        state["groups"].append(g["id"])
        assert [m["value"] for m in g["members"]] == [uid], g
        u = c.user(name)
        assert sorted(u["roles"]) == ["admin", "user"] and u.get("roles_from_scim"), u
        c.admin().api("PATCH", f"/admin/users/{name}", {"roles": ["user"]}, ok=(409,))
        lst, _ = s.ok("GET", "/Groups?excludedAttributes=members&filter=" + urllib.parse.quote(f'displayName eq "{gname}"'))
        assert lst["totalResults"] == 1 and "members" not in lst["Resources"][0], lst
        # Entra: remove one member with a value filter in the path
        s.patch("Groups", g["id"], {"op": "Remove", "path": f'members[value eq "{uid}"]'})
        u = c.user(name)
        assert u["roles"] == ["user"] and not u.get("roles_from_scim"), u
        # Entra: add members; Okta: remove with a value array
        s.patch("Groups", g["id"], {"op": "Add", "path": "members", "value": [{"value": uid}]})
        assert sorted(c.user(name)["roles"]) == ["admin", "user"]
        s.patch("Groups", g["id"], {"op": "remove", "path": "members", "value": [{"value": uid}]})
        u = c.user(name)
        assert u["roles"] == ["user"] and not u.get("roles_from_scim"), u
        assert s.ok("GET", f"/Groups/{g['id']}")[0].get("members") == [], "group should have no members"
    t.check("SCIM: a mapped group gives its roles (locked for admins); Entra and Okta member removals restore the default roles", group_roles)

    # ------------------------------------------------------------------ active=false / reactivate
    def deactivate():
        uid, name = state["uid"], state["user"]
        b, url = sso(name)
        assert b.cookie("airlock_session"), url
        key, n = c.key_and_session(b.call, name)  # the SSO sign-in counts as the step-up for the key
        code, out, err = c.ssh(name, ["ls"], key=key)
        assert code == 0 and "IMAGE" in out, (code, out, err)
        out = s.patch("Users", uid, {"op": "Replace", "path": "active", "value": "False"})  # Entra sends booleans as strings
        assert out["active"] is False, out
        u = c.wait_inactive(name)
        assert u["disabled"] and u["disabled_by"] == "scim", u
        b.call("GET", "/api/me", ok=(401,))
        code, out, err = c.ssh(name, ["ls"], key=key)
        assert code == 255, f"SSH key login must be refused: {code} {err}"
        b2, url = sso(name)
        assert not b2.cookie("airlock_session") and oidc_checks.error_of(url)[0] == "This account is disabled.", url
        assert any(e["data"].get("source") == "scim" for e in c.audit("user.deactivated", name)), "user.deactivated not audited"
        # Entra's other form: replace without a path, value object with "active"
        out = s.patch("Users", uid, {"op": "replace", "value": {"active": True}})
        assert out["active"] is True and not c.user(name)["disabled"], out
        code, out, err = c.ssh(name, ["ls"], key=key)
        assert code == 0, f"key login after reactivation: {code} {err}"
        b3, _ = sso(name)
        assert b3.call("GET", f"/api/sessions/{n}")[1]["state"] == "ended", "the running session must have been ended"
        state["browser"] = b3
    t.check("SCIM: active=false ends web and running sessions and refuses key logins; reactivation lets the person back in", deactivate)

    def admin_locks():
        name = state["user"]
        adm = c.admin()
        out = adm.api("PATCH", f"/admin/users/{name}", {"display_name": "Renamed"}, ok=(409,))
        assert (out or {}).get("code") == "managed_by_scim", out
        out = s.patch("Users", state["uid"], {"op": "replace", "path": "displayName", "value": "Scim Renamed"})
        assert out["displayName"] == "Scim Renamed" and c.user(name)["display_name"] == "Scim Renamed", out
        for path in ("id", "meta", "meta.created"):
            code, err, _ = s.req("PATCH", f"/Users/{state['uid']}", {"schemas": [PATCH_OP], "Operations": [
                {"op": "replace", "path": path, "value": "x"}]})
            assert code == 400 and err.get("scimType") in ("mutability", "invalidPath", "invalidValue"), (path, code, err)
        code, err, _ = s.req("PATCH", f"/Users/{state['uid']}", {"schemas": [PATCH_OP], "Operations": [
            {"op": "replace", "path": "userName", "value": "someone.else"}]})
        assert code == 400, (code, err)
        # TEST-REPORT 05 T1 F3: invalid 'active' values and removing required attributes are refused, nothing changes
        for op in ({"op": "replace", "path": "active", "value": "notabool"}, {"op": "replace", "path": "active", "value": 0},
                   {"op": "replace", "path": "active", "value": None}, {"op": "replace", "value": {"active": "no"}},
                   {"op": "remove", "path": "active"}, {"op": "remove", "path": "userName"}):
            code, err, _ = s.req("PATCH", f"/Users/{state['uid']}", {"schemas": [PATCH_OP], "Operations": [op]})
            assert code == 400 and err.get("scimType") in ("invalidValue", "mutability"), (op, code, err)
        u = c.user(name)
        assert not u["disabled"] and u["username"] == name, u
        body = user_body(name)
        body["active"] = "maybe"
        code, err, _ = s.req("PUT", f"/Users/{state['uid']}", body)
        assert code == 400 and err.get("scimType") == "invalidValue", (code, err)
    t.check("SCIM: admins can't rename a SCIM account (409); SCIM can; id/meta/userName immutable, invalid active refused (400)", admin_locks)

    def delete():
        uid, name = state["uid"], state["user"]
        code, _, _ = s.req("DELETE", f"/Users/{uid}")
        assert code == 204, code
        code, err, _ = s.req("GET", f"/Users/{uid}")
        assert code == 404 and ERROR_SCHEMA in err.get("schemas", []), (code, err)
        assert s.find_user(name)["totalResults"] == 0
        u = c.user(name)
        assert u and u["disabled"] and u.get("deprovisioned_at") and u["managed_by"] == "scim", u
        state["browser"].call("GET", "/api/me", ok=(401,))
        # POST of the same userName brings the (soft-deleted) account back
        out, _ = s.ok("POST", "/Users", user_body(name), want=(201,))
        u = c.user(name)
        assert out["active"] is True and not u["disabled"] and not u.get("deprovisioned_at"), (out, u)
        s.req("DELETE", f"/Users/{out['id']}")
    t.check("SCIM: DELETE is a soft delete (GET 404, account disabled + deprovisioned); a new POST re-activates it", delete)

    # ------------------------------------------------------------------ names SCIM can't claim, adoption
    def static_names():
        for name in ("alice", "admin"):
            code, err, _ = s.req("POST", "/Users", user_body(name))
            assert code == 409 and err.get("scimType") == "uniqueness", (name, code, err)
            assert s.find_user(name)["totalResults"] == 0, f"static account {name} visible over SCIM"
        all_names = {r["userName"] for r in s.ok("GET", "/Users?count=1000")[0]["Resources"]}
        assert not all_names & {"admin", "alice", "bob"}, all_names
        assert c.user("alice")["managed_by"] == "config"
        # TEST-REPORT 05 T1 F1: no Unicode case folding ('İ', Kelvin sign) onto existing names; system names reserved
        for name in ("al\u0130ce", "\u212Aate", "root", "nobody", "www-data"):
            code, err, _ = s.req("POST", "/Users", user_body(name))
            assert code == 400 and err.get("scimType") == "invalidValue", (name, code, err)
        tw = f"e2e.kix{secrets.token_hex(3)}"
        c.accounts.append(tw)
        c.admin().api("POST", "/admin/users", {"username": tw, "roles": ["user"], "provider": "oidc"})
        code, err, _ = s.req("POST", "/Users", user_body(tw.replace("i", "\u0130", 1)))
        assert code == 400 and c.user(tw)["managed_by"] != "scim", (code, err, c.user(tw))
        assert s.find_user(tw.replace("i", "\u0130", 1))["totalResults"] == 0
        assert s.find_user(tw.upper())["totalResults"] == 1, "ASCII case-insensitive userName filter"
    t.check("SCIM: static accounts are invisible and can't be claimed (409); Unicode-folded and system names are refused (400)", static_names)

    def adoption():
        adm = c.admin()
        n1, n2 = f"e2e.adp{secrets.token_hex(3)}", f"e2e.adq{secrets.token_hex(3)}"
        c.accounts += [n1, n2]
        for n in (n1, n2):
            adm.api("POST", "/admin/users", {"username": n, "roles": ["user"], "provider": "oidc"})
        # Entra first looks the person up, then PATCHes the found resource
        lst = s.find_user(n1)
        assert lst["totalResults"] == 1, lst
        s.patch("Users", lst["Resources"][0]["id"], {"op": "replace", "path": "externalId", "value": "ext-" + n1},
                {"op": "replace", "path": "displayName", "value": "Adopted One"})
        u = c.user(n1)
        assert u["managed_by"] == "scim" and u["display_name"] == "Adopted One", u
        # Okta/Ping POST straight away: the existing account is adopted, not refused
        out, _ = s.ok("POST", "/Users", user_body(n2, display="Adopted Two"), want=(201,))
        assert out["userName"] == n2 and c.user(n2)["managed_by"] == "scim", out
        assert c.audit("scim.user.adopted", n2), "scim.user.adopted not audited"
    t.check("SCIM: existing OIDC accounts are adopted (PATCH after a filter lookup, or POST)", adoption)

    def limits():
        big = json.dumps(user_body("e2e.big")).encode()[:-1] + b', "pad": "' + b"x" * (1 << 20) + b'"}'
        code, err, _ = s.req("POST", "/Users", raw=big)
        assert code == 413, (code, err)
        code, err, _ = s.req("POST", "/Users", raw=b"{not json")
        assert code == 400 and err.get("scimType") == "invalidSyntax", (code, err)
        code, err, _ = s.req("GET", "/Users?filter=" + urllib.parse.quote('userName eq "x" and ('))
        assert code == 400 and err.get("scimType") == "invalidFilter", (code, err)
        code, err, _ = s.req("GET", "/Users/does-not-exist")
        assert code == 404, (code, err)
    t.check("SCIM: oversized (413), malformed bodies and filters (400) and unknown ids (404) are answered in SCIM format", limits)
