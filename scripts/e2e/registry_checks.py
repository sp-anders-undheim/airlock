"""E2E checks for named registries, the Core's registry client and UI-managed credentials (work item 06).

Called from e2e.py with a context namespace (check, log, sh, Web, ROOT, admin_pw, user, password, ui_managed).
The full set (UI-managed registries, lost key) needs `registry.ui_managed: true` (config/airlock.jsonc); with it off
(LDAP/OIDC configs) only the read-only checks and the `ui_managed_off` answer are exercised.
"""
import base64
import json
import os
import time

UI_SECRET = "e2e-ui-secret-" + base64.b32encode(os.urandom(10)).decode().lower()


def run(c):
    check, sh, log = c.check, c.sh, c.log
    admin = c.Web("admin", c.admin_pw)
    st = {"admin": admin}
    file_secrets = {}
    for name in ["registry_password", "registry_dev_password", "registry_credentials_key"]:
        try:
            v = open(os.path.join(c.ROOT, ".secrets", name)).read().strip()
            if v:
                file_secrets[name] = v
        except OSError:
            pass
    assert {"registry_password", "registry_dev_password"} <= set(file_secrets), "registry password files missing in .secrets"

    def secrets():
        out = dict(file_secrets)
        if c.ui_managed:
            out["ui_secret"] = UI_SECRET
        return out

    def no_secret(obj, where):
        text = obj if isinstance(obj, str) else json.dumps(obj)
        for name, v in secrets().items():
            assert v not in text, f"{name} leaked in {where}"

    def api(method, path, body=None, ok=(200, 201, 202, 204)):
        r = st["admin"].api(method, path, body, ok=ok)
        no_secret(r if r is not None else "", f"{method} {path}")
        return r

    def code_is(r, code):
        assert r and r.get("code") == code, f"expected code {code}, got {r}"

    def wait_core():
        end = time.time() + 120
        while time.time() < end:
            if "healthy" in sh("docker compose ps --format '{{.Health}}' core").stdout.replace("unhealthy", ""):
                return
            time.sleep(2)
        raise AssertionError("core did not become healthy")

    # a
    def list_registries():
        v = api("GET", "/admin/registries")
        assert v["ui_managed"] is c.ui_managed, v["ui_managed"]
        regs = {r["key"]: r for r in v["registries"]}
        assert {"local", "local-dev", "dockerhub"} <= set(regs), list(regs)
        for k, f in [("local", "/secrets/registry_password"), ("local-dev", "/secrets/registry_dev_password")]:
            cr = regs[k]["credential"]
            assert cr == {"set": True, "source": "file", "file": f}, (k, cr)
            assert regs[k]["managed_by"] == "config" and regs[k]["auth"] == "basic", regs[k]
        assert regs["local"]["ref_prefix"] == "registry:5000/airlock/" and regs["local-dev"]["ref_prefix"] == "registry:5000/dev/", regs
        assert regs["dockerhub"]["auth"] == "anonymous" and not regs["dockerhub"]["credential"]["set"], regs["dockerhub"]
        hosts = [r["host"] for r in v["registries"]]
        assert hosts == sorted(hosts), f"not grouped by host: {hosts}"
        for k in ["local", "local-dev", "dockerhub"]:
            one = api("GET", f"/admin/registries/{k}")
            assert one["key"] == k
    check("registries: list shows local/local-dev/dockerhub with file credentials and no secret", list_registries)

    # b
    def test_config_registries():
        for k in ["local", "local-dev"]:
            r = api("POST", f"/admin/registries/{k}/test")
            assert r["status"] == "ok", (k, r["status"], r.get("status_detail"), r.get("test_log"))
            assert r.get("test_log"), "test log missing"
        if not c.ui_managed:
            r = api("POST", "/admin/registries", {"key": "e2e-off", "url": "http://registry:5000/off", "auth": "anonymous"}, ok=(409,))
            code_is(r, "ui_managed_off")
            return
        r = api("POST", "/admin/registries", {"key": "e2e-dup", "url": "http://registry:5000/dev", "auth": "basic",
                                              "username": "x", "password": UI_SECRET}, ok=(409,))
        code_is(r, "duplicate_url")
        api("DELETE", "/admin/registries/local-bad", ok=(204, 404))
        api("POST", "/admin/registries", {"key": "local-bad", "url": "http://registry:5000/team", "auth": "basic",
                                          "username": "airlock", "password": "wrong"}, ok=(201,))
        r = api("POST", "/admin/registries/local-bad/test")
        assert r["status"] == "auth_failed", (r["status"], r.get("status_detail"))
        r = api("POST", "/admin/registries/local/test")
        assert r["status"] == "ok", r
    check("registries: test ok for local/local-dev; duplicate URL 409; same host wrong login -> auth_failed (creds by key)",
          test_config_registries)

    # h
    def catalog():
        r = api("GET", "/admin/registries/local/catalog?q=base")
        assert r["supported"] is True and "base" in r["paths"], r
        r = api("GET", "/admin/registries/dockerhub/catalog?q=x")
        assert r["supported"] is False, r
    check("registries: catalogue suggestions for local (supported, has base), dockerhub unsupported", catalog)

    # f
    def admin_images():
        api("DELETE", "/admin/images/e2e-img", ok=(204, 404))
        api("POST", "/admin/images", {"name": "e2e-img", "registry": "local", "path": "base", "description": "e2e",
                                      "tools": [], "roles": [], "approved": True}, ok=(200, 201, 204))
        try:
            r = api("POST", "/admin/images", {"name": "e2e-img2", "registry": "nope", "path": "base", "approved": True}, ok=(400,))
            code_is(r, "unknown_registry")
            r = api("POST", "/admin/images", {"name": "e2e-img2", "registry": "local", "path": "base:1.0", "approved": True}, ok=(400,))
            code_is(r, "bad_path")
            imgs = {i["name"]: i for i in api("GET", "/admin/images")}
            e = imgs["e2e-img"]
            assert (e["registry"], e["path"], e["repository"]) == ("local", "base", "registry:5000/airlock/base"), e
            d = imgs["base-dev"]
            assert (d["registry"], d["path"], d["repository"]) == ("local-dev", "base", "registry:5000/dev/base"), d
        finally:
            api("DELETE", "/admin/images/e2e-img", ok=(204, 404))
    check("admin images: registry + path, computed repository; unknown_registry / bad_path rejected", admin_images)

    # e + g
    def sessions_by_key():
        web = c.Web(c.user, c.password)
        st["web"] = web
        made = []
        try:
            for image, tag, repo in [("base-dev", "1.1", "registry:5000/dev/base"), ("base", "latest", "registry:5000/airlock/base")]:
                n = web.api("POST", "/sessions", {"image": image, "tag": tag, "name": "reg-" + image})["number"]
                made.append((web, n))
                s = web.wait_state(n, "running", 240)
                assert s["repository"] == repo, (image, s["repository"])
                if image == "base":
                    st["base_n"] = n
            n = st["admin"].api("POST", "/sessions", {"image": "registry:5000/dev/base", "tag": "1.1", "name": "reg-custom"})["number"]
            made.append((st["admin"], n))
            st["admin"].wait_state(n, "running", 240)
            r = st["admin"].api("POST", "/sessions", {"image": "ghcr.io/foo/bar", "tag": "latest"}, ok=(400,))
            code_is(r, "bad_image")
            # registry:2 has no per-repo ACL, so prove the second login is actually used for the dev feed.
            reg = sh("docker compose logs --no-color registry", 60).stdout.splitlines()
            assert any("auth.user.name=airlock-dev" in l and 'vars.name="dev/base"' in l for l in reg), \
                "registry never saw the airlock-dev login on dev/base"
        finally:
            st["made"] = made
    check("sessions: base-dev (local-dev login) and base (local) run; custom path in a registry runs; ghcr.io/foo/bar -> bad_image",
          sessions_by_key)

    def newer_after_publish():
        n = st.get("base_n")
        assert n, "no base:latest session from the previous check"
        web = st["web"]
        before = web.session(n)
        # A rebuild of an existing version is cached by BuildKit (same digest), so re-runs publish a unique version.
        ver = "1.2" if before.get("version") != "1.2" and "1.2." not in before.get("version", "") else f"1.2.{int(time.time())}"
        log(f"publishing base {ver} (session #{n} runs version {before.get('version')!r})")
        r = sh(f"timeout 600 make publish IMAGE=base VERSION={ver}", timeout=660)
        assert r.returncode == 0, r.stdout[-400:] + r.stderr[-400:]
        end = time.time() + 120
        s = before
        while time.time() < end:
            st["admin"].api("POST", "/admin/images/check", ok=(200, 202, 204))
            s = web.session(n)
            if s.get("newer_digest"):
                break
            time.sleep(5)
        assert s.get("newer_digest") and s["newer_digest"] != before.get("digest"), \
            f"no newer flag after publish (digest {before.get('digest')}, newer {s.get('newer_digest')!r})"
    check("tag moved: make publish base 1.2 + images/check flags the running base:latest session as newer", newer_after_publish)

    def cleanup_sessions():
        for w, n in st.get("made", []):
            try:
                w.api("POST", f"/sessions/{n}/stop", ok=(200, 202, 204, 409))
                w.api("POST", f"/sessions/{n}/remove", ok=(200, 202, 204, 404, 409))
            except AssertionError as e:
                log(f"session cleanup #{n}: {e}")
    cleanup_sessions()

    if not c.ui_managed:
        return

    # c + d
    def ui_lifecycle():
        api("DELETE", "/admin/images/e2e-ui-img", ok=(204, 404))
        api("DELETE", "/admin/registries/e2e-ui", ok=(204, 404))
        r = api("POST", "/admin/registries", {"key": "e2e-ui", "url": "http://registry:5000/e2e", "auth": "basic",
                                              "username": "airlock", "password": UI_SECRET}, ok=(201,))
        assert r["credential"]["set"] is True and r["credential"]["source"] == "ui" and r["managed_by"] == "ui", r
        out = sh("docker compose exec -T postgres psql -U airlock -d airlock -At -c "
                 f"\"SELECT length(secret_enc), position(convert_to('{UI_SECRET}','UTF8') in secret_enc), "
                 f"position(convert_to('{UI_SECRET}','UTF8') in convert_to(coalesce(password_file,'')||username||url,'UTF8')) "
                 "FROM registries WHERE key='e2e-ui'\"").stdout.strip()
        ln, pos, pos2 = out.split("|")
        assert int(ln) > len(UI_SECRET) and pos == "0" and pos2 == "0", f"secret_enc not encrypted: {out}"
        r = api("PUT", "/admin/registries/e2e-ui", {"key": "e2e-ui", "url": "http://registry:5000/e2e", "auth": "basic",
                                                    "username": "airlock", "password": "", "catalog": False})
        assert r["credential"]["set"] is True and r["credential"]["source"] == "ui" and r["catalog"] is False, r
        api("POST", "/admin/registries/e2e-ui/test")
        for m in ["PUT", "DELETE"]:
            body = {"key": "local", "url": "http://registry:5000/airlock", "auth": "anonymous"} if m == "PUT" else None
            code_is(api(m, "/admin/registries/local", body, ok=(409,)), "managed_by_config")
        api("POST", "/admin/images", {"name": "e2e-ui-img", "registry": "e2e-ui", "path": "base", "approved": False,
                                      "description": "e2e (nothing to detect: the description is required, C3)"}, ok=(200, 201, 204))
        code_is(api("DELETE", "/admin/registries/e2e-ui", ok=(409,)), "in_use")
        api("DELETE", "/admin/images/e2e-ui-img", ok=(204,))
        api("DELETE", "/admin/registries/e2e-ui", ok=(204,))
        api("GET", "/admin/registries/e2e-ui", ok=(404,))
    check("UI registry: create (credential source ui, no secret), encrypted at rest, edit keeps credential, "
          "config registry 409 managed_by_config, in_use 409, delete 204", ui_lifecycle)

    # i
    def lost_key():
        keyf = os.path.join(c.ROOT, ".secrets/registry_credentials_key")
        backup = os.path.join(c.tmp, "registry_credentials_key.bak")
        orig = open(keyf).read()
        open(backup, "w").write(orig)
        try:
            assert sh("docker compose stop core", 120).returncode == 0
            open(keyf, "w").write(base64.b64encode(os.urandom(32)).decode() + "\n")
            assert sh("docker compose start core", 120).returncode == 0
            wait_core()
            st["admin"] = c.Web("admin", c.admin_pw)
            r = api("GET", "/admin/registries/local-bad")
            assert r["status"] == "key_missing", r
            ev = api("GET", "/admin/audit?type=registry.credentials_unreadable&limit=20")
            assert any("local-bad" in json.dumps(e["data"]) for e in ev), ev
            assert api("POST", "/admin/registries/local/test")["status"] == "ok", "config registry affected by the lost key"
        finally:
            sh("docker compose stop core", 120)
            open(keyf, "w").write(orig)
            sh("docker compose start core", 120)
            wait_core()
            st["admin"] = c.Web("admin", c.admin_pw)
        r = api("GET", "/admin/registries/local-bad")
        assert r["status"] != "key_missing", f"status still key_missing after restoring the key: {r['status']}"
    check("lost key: Core starts, UI registry shows key_missing, audited; restored key clears it", lost_key)

    def audit_and_logs():
        api("DELETE", "/admin/registries/local-bad", ok=(204, 404))
        # Admin actions are audited as admin.registry.* (like admin.image.*), system events as registry.*.
        ev = api("GET", "/admin/audit?type=admin.registry.&limit=500") + api("GET", "/admin/audit?type=registry.&limit=500")
        types = {e["type"] for e in ev}
        need = {"admin.registry.created", "admin.registry.updated", "admin.registry.deleted", "admin.registry.tested",
                "registry.credentials_unreadable"}
        assert need <= types, f"missing audit events: {need - types}"
        upd = [e for e in ev if e["type"] == "admin.registry.updated" and e["data"].get("registry") == "e2e-ui"]
        assert upd and upd[0]["data"].get("changed") == ["catalog"], f"edit with empty password must not change the credential: {upd[:1]}"
        logs = sh("docker compose logs --no-color core web-gateway ssh-gateway", 120).stdout
        assert len(logs) > 1000, "no logs captured"
        no_secret(logs, "docker compose logs")
    check("audit: admin.registry.created|updated|deleted|tested + registry.credentials_unreadable present without secrets; no secret in logs",
          audit_and_logs)
