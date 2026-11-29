"""E2E checks for tag discovery, rules and detected metadata (work item 07, stage C3/C4).

Called from e2e.py with a context namespace (check, log, sh, Web, ROOT, admin_pw, user, password). Every run pushes
to a fresh registry path (registry:5000/airlock/e2e-cat-<run>) with `make publish-tag`, so runs don't interfere.
Works in every auth mode: the rules are passed explicitly, the `local` rule defaults come from the config file.
"""
import datetime
import json
import os
import time

RULES = {"release_preset": "x.y", "auto_approve": True, "tracked": ["latest"], "ignore_pattern": "^sha-|^pr-",
         "keep_newest": 2, "older_than_days": 0, "eol_days": 30}


def run(c):
    check, sh, log = c.check, c.sh, c.log
    rid = time.strftime("%H%M%S") + os.urandom(2).hex()
    path = f"e2e-cat-{rid}"
    name = f"e2ecat{rid}"
    repo = f"registry:5000/airlock/{path}"
    admin = c.Web("admin", c.admin_pw)
    user = c.Web(c.user, c.password)
    st = {}
    secrets = {}
    for f in ["registry_password", "registry_dev_password", "registry_credentials_key"]:
        try:
            v = open(os.path.join(c.ROOT, ".secrets", f)).read().strip()
            if v:
                secrets[f] = v
        except OSError:
            pass

    def no_secret(obj, where):
        text = obj if isinstance(obj, str) else json.dumps(obj)
        for k, v in secrets.items():
            assert v not in text, f"{k} leaked in {where}"

    def api(method, p, body=None, ok=(200, 201, 202, 204)):
        r = admin.api(method, p, body, ok=ok)
        no_secret(r if r is not None else "", f"{method} {p}")
        return r

    def publish(tags, version, desc):
        cmd = f"timeout 600 make publish-tag IMAGE=base DEST={path} TAGS={tags} VERSION={version} DESCRIPTION='{desc}'"
        r = sh(cmd, timeout=660)
        assert r.returncode == 0, f"publish-tag failed: {r.stdout[-400:]} {r.stderr[-400:]}"

    def image():
        return api("GET", f"/admin/images/{name}")

    def tags_of(im):
        return {t["tag"]: t for t in im["tags"]}

    def audit(prefix, limit=500):
        ev = api("GET", f"/admin/audit?limit={limit}&type={prefix}")
        return [e for e in ev if (e.get("data") or {}).get("image") == name]

    today = datetime.date.today()

    # a
    def detect():
        publish("1.0", "1.0", "E2E catalogue v1")
        publish("1.1,latest", "1.1", "E2E catalogue v1")
        publish(f"sha-{rid}", "0.0", "CI build")
        d = api("POST", "/admin/images/detect", {"registry": "local", "path": path})
        assert d["tag"] == "latest" and d["reference"] == repo, d
        det = d["detected"]
        assert det["description"] == "E2E catalogue v1" and det["labels"]["description"] == "airlock.description", det
        assert "openssh-client" in det["tools"] and det["version"] == "1.1" and det["source_url"].startswith("https://"), det
        res = {t["tag"]: t["result"] for t in d["tags"]}
        assert res == {"latest": "approve", "1.1": "approve", "1.0": "approve"}, res
        assert d["ignored"] == 1 and d["tags_total"] == 4 and d["rules_source"] == "registry", d
        r = api("POST", "/admin/images/detect", {"registry": "local", "path": path + "-nope"}, ok=(404,))
        assert r["code"] == "path_not_found", r
    check("detect: labels pre-fill description/tools/version/source (no pull); rule matches pre-ticked; sha- ignored; path_not_found", detect)

    # b
    def create():
        api("DELETE", f"/admin/images/{name}", ok=(204, 404))
        r = api("POST", "/admin/images", {"name": name, "registry": "local", "path": path, "approved": True, "roles": [],
                                         "description": "Hand-written E2E description", "tools": [], "overrides": ["description"],
                                         "rules": RULES}, ok=(201,))
        st["created"] = True
        assert r["description"] == "Hand-written E2E description" and r["overrides"] == ["description"], r
        assert "openssh-client" in r["tools"] and r["metadata_source"] == "overridden", r
        t = tags_of(r)
        assert {k for k, v in t.items() if v["state"] == "approved"} == {"latest", "1.0", "1.1"}, t
        assert t["latest"]["moving"] and t["1.1"]["source"] == "rule" and t["latest"]["source"] == "tracked", t
        assert r["ignored"] == 1 and r["ignored_tags"] == [f"sha-{rid}"], r
        assert not any(v["deprecated"] for v in t.values()), t
    check("add image: registry + path, description overridden, tools detected, rules approve x.y + latest, sha- ignored", create)

    # c
    def discover_new():
        publish("1.2", "1.2", "E2E catalogue v2 with other labels")
        publish(f"pr-{rid}", "0.0", "PR build")
        publish("1.3-rc1", "1.3-rc1", "E2E catalogue rc")
        r = api("POST", f"/admin/images/{name}/check")
        assert set(r["new"]) == {"1.2", "1.3-rc1"} and r["ignored"] == 1 and not r.get("error"), r
        im = image()
        t = tags_of(im)
        assert t["1.2"]["state"] == "approved" and t["1.2"]["source"] == "rule", t["1.2"]
        assert t["1.2"]["hint"].startswith("auto-approved by rule ^\\d+\\.\\d+$"), t["1.2"]["hint"]
        assert t["1.3-rc1"]["state"] == "discovered" and "doesn't match" in t["1.3-rc1"]["wait_reason"], t["1.3-rc1"]
        old = t["1.0"]
        eol = (today + datetime.timedelta(days=30)).isoformat()
        assert old["deprecated"] and old["deprecated_source"] == "rule" and old["deprecated_detail"] == "keep newest 2", old
        assert old["eol"] == eol, (old["eol"], eol)
        assert old["hint"].endswith("auto-deprecated: keep newest 2"), old["hint"]
        assert not t["1.1"]["deprecated"] and not t["latest"]["deprecated"], t
        assert im["ignored"] == 2, im["ignored_tags"]
        types = {e["type"] for e in audit("image.tag_")}
        assert {"image.tag_discovered", "image.tag_auto_approved", "image.tag_auto_deprecated"} <= types, types
    check("discovery: new release tag auto-approved by rule; older release auto-deprecated (keep newest 2, EOL +30 d); "
          "pr- ignored; -rc stays discovered; audited", discover_new)

    # d
    def override_sticks():
        im = image()
        assert im["detected"]["description"] == "E2E catalogue v2 with other labels" and im["detected_from"] == "1.2", im["detected"]
        assert im["description"] == "Hand-written E2E description", im["description"]
        ev = audit("image.metadata_detected")
        assert any("description" in e["data"]["overridden"] for e in ev), ev
    check("metadata: a newer tag with other labels updates the detected value; the overridden description sticks", override_sticks)

    # e
    def dry_run_equals_save():
        rules = dict(RULES, keep_newest=1)
        dr = api("POST", f"/admin/images/{name}/rules/dry-run", {"rules": rules})
        dep = sorted(ch["tag"] for ch in dr["changes"] if ch["action"] == "deprecate")
        assert dep == ["1.1"], dr["changes"]
        assert image()["tags"] and not tags_of(image())["1.1"]["deprecated"], "dry run wrote something"
        saved = api("PUT", f"/admin/images/{name}/rules", {"rules": rules})
        assert saved["plan"]["changes"] == dr["changes"], (saved["plan"]["changes"], dr["changes"])
        t = tags_of(image())
        assert t["1.1"]["deprecated"] and t["1.1"]["deprecated_detail"] == "keep newest 1", t["1.1"]
        assert audit("admin.image.rules_saved"), "rules_saved not audited"
        api("PUT", f"/admin/images/{name}/rules", {"rules": RULES})
    check("rules: the dry run shows exactly what saving applies (keep newest 1 deprecates 1.1); audited", dry_run_equals_save)

    # f
    def user_catalogue():
        cat = {i["name"]: i for i in user.api("GET", "/catalogue")}
        im = cat[name]
        tags = [t["tag"] for t in im["tags"]]
        assert "1.3-rc1" not in tags and not any(t.startswith(("sha-", "pr-")) for t in tags), tags
        assert set(tags) == {"latest", "1.0", "1.1", "1.2"}, tags
        assert tags.index("1.2") < tags.index("1.1") < tags.index("1.0"), f"not newest first: {tags}"
        assert next(t for t in im["tags"] if t["tag"] == "latest")["moving"], im["tags"]
        assert im["version"] == "1.2" and im["source_url"].startswith("https://"), im
        r = user.api("POST", "/sessions", {"image": name, "tag": "1.3-rc1"}, ok=(404,))
        assert r["code"] == "unknown_tag", r
    check("user catalogue: discovered/ignored tags never shown nor startable; tags newest first; version and links exposed", user_catalogue)

    # g
    def inbox_and_activity():
        items = [i for i in api("GET", "/admin/discovered") if i["image"] == name]
        assert [i["tag"] for i in items] == ["1.3-rc1"] and items[0]["reason"], items
        r = api("POST", "/admin/discovered/bulk", {"action": "ignore", "items": [{"image": name, "tag": "1.3-rc1"}]})
        assert r["done"] == 1 and not r["failed"], r
        t = tags_of(image())
        assert "1.3-rc1" not in t and "1.3-rc1" in image()["ignored_tags"], t
        act = api("GET", "/admin/catalogue/activity?days=1")
        mine = [a for a in act if (a.get("data") or {}).get("image") == name]
        assert {"image.tag_auto_approved", "image.tag_auto_deprecated", "image.tag_discovered"} <= {a["type"] for a in mine}, mine[:5]
        assert any(e["type"] == "admin.image.tag_ignored" for e in audit("admin.image.tag_ignored")), "tag_ignored not audited"
    check("inbox: cross-image discovered tags, bulk ignore (audited); activity feed lists the automatic changes", inbox_and_activity)

    # h
    def rule_defaults():
        d = api("GET", "/admin/registries/local/rule-defaults")
        assert d["locked"] and d["source"] == "registry" and d["rules"]["auto_approve"], d
        r = api("PUT", "/admin/registries/local/rule-defaults", {"rules": RULES}, ok=(409,))
        assert r["code"] == "managed_by_config", r
        d = api("PUT", "/admin/registries/local-dev/rule-defaults", {"rules": dict(RULES, keep_newest=3)})
        assert not d["locked"] and d["rules"]["keep_newest"] == 3, d
        r = api("PUT", "/admin/registries/local-dev/rule-defaults", {"rules": dict(RULES, release_preset="custom", release_pattern="(")}, ok=(400,))
        assert r["code"] == "bad_rules", r
        d = api("PUT", "/admin/registries/local-dev/rule-defaults", {"rules": None})
        assert d["source"] == "builtin" and not d["rules"]["auto_approve"] and d["rules"]["release_preset"] == "x.y.z", d
    check("rule defaults: config registry locked (409), UI defaults saved for local-dev, bad regex rejected, reset to built-in (D6)", rule_defaults)

    # i
    def config_image_publish():
        ver = f"1.{int(time.time()) % 1000000}"
        log(f"make publish IMAGE=ansible VERSION={ver}")
        r = sh(f"timeout 900 make publish IMAGE=ansible VERSION={ver}", timeout=960)
        assert r.returncode == 0, f"make publish failed: {r.stdout[-400:]} {r.stderr[-400:]}"
        res = api("POST", "/admin/images/ansible/check")
        assert ver in res["new"], res
        t = tags_of(api("GET", "/admin/images/ansible"))
        assert t[ver]["state"] == "approved" and t[ver]["source"] == "rule" and not t[ver]["pinned"], t[ver]
        assert t["1.0"]["pinned"] and not t["1.0"]["deprecated"], t["1.0"]
        r = api("POST", f"/admin/images/ansible/tags/{ver}/ignore", ok=(409,))
        assert r["code"] == "managed_by_config", r
        r = api("PUT", "/admin/images/ansible/rules", {"rules": RULES}, ok=(409,))
        assert r["code"] == "managed_by_config", r
    check("config image: make publish ansible → discovered → auto-approved by its config rules; pinned tags kept; read-only (409)",
          config_image_publish)

    # j
    def eol_cleanup():
        for s in user.api("GET", "/sessions"):  # free the session limit
            if s["state"] != "ended":
                user.api("POST", f"/sessions/{s['number']}/stop", ok=(200, 202, 204, 409))
        n = user.api("POST", "/sessions", {"image": name, "tag": "1.0", "name": "eol"})["number"]
        st["session"] = n
        user.wait_state(n, "running", timeout=240)
        inspect = f"docker compose exec -T dind docker -H unix:///var/run/dind/docker.sock image inspect --format '{{{{.Id}}}}' {repo}:1.0"
        assert sh(inspect).returncode == 0, "image not local after the session start"
        yesterday = (today - datetime.timedelta(days=1)).isoformat()
        api("PUT", f"/admin/images/{name}/tags/1.0", {"approved": True, "deprecated": True, "eol": yesterday})
        s = user.api("GET", f"/sessions/{n}")
        assert s["state"] == "running" and s["tag_deprecated"] and s["tag_eol"] == yesterday and s["newest_tag"], s
        r = user.api("POST", "/sessions", {"image": name, "tag": "1.0"}, ok=(409,))
        assert r["code"] == "end_of_life", r
        api("POST", "/admin/images/check?wait=1")
        assert sh(inspect).returncode == 0, "local image removed while a session uses it"
        assert not tags_of(image())["1.0"].get("local_removed_at"), "marked removed while in use"
        assert audit("image.tag_eol"), "image.tag_eol not audited"
        # Q41 / work item 08 (E4): restart offers the newest tag; the restart request switches the session to it.
        newest = s["newest_tag"]
        user.api("POST", f"/sessions/{n}/restart", {"tag": newest, "use_newer": True}, ok=(200, 202))
        s = user.wait_state(n, "running", timeout=240)
        assert s["tag"] == newest and not s.get("tag_deprecated"), s
        user.api("POST", f"/sessions/{n}/stop", ok=(200, 202, 204))
        user.wait_state(n, "ended", timeout=60)
        api("POST", "/admin/images/check?wait=1")
        t = tags_of(image())["1.0"]
        assert t.get("local_removed_at") and "EOL cleanup" in t["hint"], t
        assert sh(inspect).returncode != 0, "local image still present after the EOL cleanup"
        ev = audit("image.local_removed")
        assert ev and f"{repo}:1.0" in ev[0]["data"]["refs"], ev
    check("EOL: running session keeps going (shows deprecated + newest tag), no new sessions; restart switches to the newest "
          "tag; local image removed only once unused; audited", eol_cleanup)

    # k
    def audit_no_secrets():
        ev = api("GET", "/admin/audit?limit=500&type=image.") + api("GET", "/admin/audit?limit=500&type=admin.image.")
        assert ev, "no catalogue audit events"
        no_secret(ev, "catalogue audit events")
        logs = sh("docker compose logs --no-color --since 30m core web-gateway ssh-gateway", timeout=120).stdout
        no_secret(logs, "component logs")
    check("audit: every automatic catalogue change is audited without secrets; no secret in the logs", audit_no_secrets)

    # cleanup
    try:
        if "session" in st:
            user.api("POST", f"/sessions/{st['session']}/stop", ok=(200, 202, 204, 409))
            user.api("POST", f"/sessions/{st['session']}/remove", ok=(200, 202, 204, 404, 409))
        admin.api("DELETE", f"/admin/images/{name}", ok=(204, 404))
        admin.api("PUT", "/admin/registries/local-dev/rule-defaults", {"rules": None})
    except Exception as e:  # noqa: BLE001
        log(f"catalogue cleanup failed: {e}")
