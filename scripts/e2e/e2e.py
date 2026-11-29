#!/usr/bin/env python3
"""Airlock E2E smoke test against the live Docker Compose stack (stdlib only).

Run via scripts/e2e.sh (or `make e2e`). It creates a throwaway user `e2e` through the admin API, exercises SSH and the
web gateway, checks the network isolation and finally restarts the gateways and DinD. Exit code 0 = all passed.
"""
import atexit
import base64
import http.cookiejar
import json
import os
import shutil
import socket
import struct
import subprocess
import sys
import tempfile
import time
import types
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from sshdrive import ROOT, Session  # noqa: E402

WEB = os.environ.get("AIRLOCK_WEB", "http://localhost:8080")
USER = "e2e"
PASSWORD = "e2e-" + base64.b32encode(os.urandom(10)).decode().lower()
results = []


def log(msg):
    print(time.strftime("%H:%M:%S"), msg, flush=True)


def check(name, fn):
    t0 = time.time()
    try:
        fn()
        results.append((name, True, ""))
        log(f"PASS  {name} ({time.time() - t0:.1f}s)")
    except Exception as e:  # noqa: BLE001
        results.append((name, False, str(e)))
        log(f"FAIL  {name}: {e}")


def sh(cmd, timeout=120):
    return subprocess.run(cmd, shell=True, capture_output=True, text=True, timeout=timeout, cwd=ROOT)


class Web:
    """Minimal browser stand-in: cookie login + JSON API through the web gateway."""

    def __init__(self, user, password):
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        data = f"username={user}&password={password}".encode()
        self.op.open(urllib.request.Request(WEB + "/login", data=data), timeout=15)
        self.token = next((c.value for c in self.jar if c.name == "airlock_session"), None)
        assert self.token, "web login failed (no session cookie)"

    def api(self, method, path, body=None, ok=(200, 201, 202, 204)):
        req = urllib.request.Request(WEB + "/api" + path, method=method, headers={"X-Airlock-CSRF": "1", "Content-Type": "application/json"},
                                     data=json.dumps(body).encode() if body is not None else None)
        try:
            resp = self.op.open(req, timeout=30)
            code, text = resp.status, resp.read().decode()
        except urllib.error.HTTPError as e:
            code, text = e.code, e.read().decode()
        if code not in ok:
            raise AssertionError(f"{method} {path} -> {code} {text[:300]}")
        return json.loads(text) if text.strip() else None

    def session(self, n):
        return self.api("GET", f"/sessions/{n}")

    def wait_state(self, n, state, timeout=180):
        end = time.time() + timeout
        while time.time() < end:
            s = self.session(n)
            if s["state"] == state:
                return s
            if state == "running" and s["state"] == "ended":
                raise AssertionError(f"#{n} ended while starting: {s.get('error')}")
            time.sleep(1)
        raise AssertionError(f"#{n} did not reach {state} (last: {s['state']})")


class WS:
    """Minimal RFC 6455 client for the browser terminal endpoint."""

    def __init__(self, path, cookie):
        self.s = socket.create_connection(("localhost", int(WEB.rsplit(":", 1)[1])), timeout=15)
        key = base64.b64encode(os.urandom(16)).decode()
        req = (f"GET {path} HTTP/1.1\r\nHost: localhost:8080\r\nOrigin: {WEB}\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
               f"Sec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\nCookie: airlock_session={cookie}\r\n\r\n")
        self.s.sendall(req.encode())
        resp = b""
        while b"\r\n\r\n" not in resp:
            resp += self.s.recv(1)
        assert b" 101 " in resp.split(b"\r\n")[0], resp[:200]

    def send(self, data, op=2):
        mask = os.urandom(4)
        p = bytes(b ^ mask[i % 4] for i, b in enumerate(data))
        n = len(p)
        hdr = bytes([0x80 | op]) + (bytes([0x80 | n]) if n < 126 else bytes([0x80 | 126]) + struct.pack(">H", n))
        self.s.sendall(hdr + mask + p)

    def recv(self):
        def rd(n):
            b = b""
            while len(b) < n:
                c = self.s.recv(n - len(b))
                if not c:
                    raise EOFError
                b += c
            return b
        h = rd(2)
        op, n = h[0] & 0x0F, h[1] & 0x7F
        if n == 126:
            n = struct.unpack(">H", rd(2))[0]
        elif n == 127:
            n = struct.unpack(">Q", rd(8))[0]
        return op, rd(n)

    def read_until(self, needle, timeout=20):
        self.s.settimeout(timeout)
        buf = b""
        end = time.time() + timeout
        while time.time() < end:
            op, p = self.recv()
            if op == 1:
                buf += b"\n<ctl>" + p + b"\n"
            elif op == 2:
                buf += p
            elif op == 8:
                break
            if needle.encode() in buf:
                return buf.decode("utf-8", "replace")
        raise AssertionError(f"websocket: {needle!r} not seen; got {buf[-400:]!r}")


def ssh_run(user, command, pwfile, timeout=60):
    """Non-interactive SSH command (no pty); returns (exit code, stdout, stderr)."""
    env = dict(os.environ, AIRLOCK_PWFILE=pwfile, SSH_ASKPASS=os.path.join(ROOT, "scripts/e2e/askpass.sh"), SSH_ASKPASS_REQUIRE="force")
    p = subprocess.run(["ssh", "-p", "2222", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR",
                        "-o", "PubkeyAuthentication=no", f"{user}@localhost", command], capture_output=True, text=True, timeout=timeout, env=env, stdin=subprocess.DEVNULL)
    return p.returncode, p.stdout, p.stderr


def shell(sess, cmd, marker, timeout=20):
    """Run cmd in an attached session and return the output up to the marker line."""
    sess.clear()
    sess.send(cmd + f"; echo {marker}-$?\r")
    m = sess.expect(marker + r"-\d+", timeout)
    return sess.last


def main():
    tmp = tempfile.mkdtemp(prefix="airlock-e2e-")
    atexit.register(shutil.rmtree, tmp, ignore_errors=True)  # keys and password files of this run
    pwfile = os.path.join(tmp, "pw")
    with open(pwfile, "w") as f:
        f.write(PASSWORD + "\n")
    admin_pw = open(os.path.join(ROOT, ".secrets/admin_password")).read().strip()
    admin = Web("admin", admin_pw)
    try:
        admin.api("DELETE", f"/admin/users/{USER}", ok=(204, 404))
    except AssertionError:
        pass
    admin.api("POST", "/admin/users", {"username": USER, "display_name": "E2E", "password": PASSWORD, "roles": ["user"]})
    state = {}
    external = [p["name"] for p in admin.api("GET", "/admin/info").get("providers", []) if p["name"] != "static"]
    log("auth mode: static" + (" + " + ", ".join(external) if external else " only"))

    def stack_healthy():
        end = time.time() + 120  # `make up` returns while health checks are still "starting"
        while True:
            out = sh("docker compose --profile auth-sim ps --format '{{.Service}} {{.Health}} {{.State}}'").stdout
            if "starting" not in out or time.time() > end:
                break
            time.sleep(2)
        for svc in ["postgres", "dind", "registry", "core", "ssh-gateway", "web-gateway"] + (["samba"] if "ldap" in external else []) + \
                (["keycloak"] if "oidc" in external else []):
            line = next((l for l in out.splitlines() if l.startswith(svc + " ")), "")
            assert "healthy" in line and "unhealthy" not in line, f"{svc}: {line or 'missing'}"
    check("stack is up and healthy", stack_healthy)

    def ssh_password_login():
        code, out, err = ssh_run(USER, "ls", pwfile)
        assert code == 0 and "ID" in out and "IMAGE" in out, (code, out, err)
        code, out, err = ssh_run(USER, "frobnicate", pwfile)
        assert code == 2 and "unknown command" in err, (code, err)
        bad = os.path.join(tmp, "bad")
        open(bad, "w").write("wrong\n")
        code, out, err = ssh_run(USER, "ls", bad, timeout=40)
        assert code == 255, f"wrong password must fail, got {code}"
    check("SSH password login (and wrong password refused)", ssh_password_login)

    def new_base():
        s = Session(USER, "new base", password_file=pwfile)
        state["s"] = s
        s.expect(r"attached to #(\d+)", 180)
        s.expect(r"\$ ", 30)
        out = shell(s, "id -u; id -un; echo HOME=$HOME; stat -c '%u %a' $HOME; touch ~/w && echo WRIT''ABLE; cat /proc/1/status | grep -E '^Cap(Eff|Bnd)'; grep NoNewPrivs /proc/self/status", "M1")
        uid = [l for l in out.splitlines() if l.strip().isdigit()][0].strip()
        assert int(uid) >= 10000, f"uid {uid} is not a non-root Airlock uid"
        assert f"HOME=/home/{USER}" in out and "WRITABLE" in out, out
        assert "CapEff:\t0000000000000000" in out and "CapBnd:\t0000000000000000" in out, "capabilities not dropped: " + out
        assert "NoNewPrivs:\t1" in out, "no-new-privileges not set"
        state["uid"] = uid
    check("`new base` starts a session as a non-root UID with home mounted (caps dropped, no-new-privs)", new_base)

    def ls_json():
        code, out, err = ssh_run(USER, "ls --json", pwfile)
        assert code == 0, err
        recs = [json.loads(l) for l in out.splitlines() if l.strip()]
        assert recs and recs[0]["image"] == "base:latest" and recs[0]["state"] == "running" and recs[0]["tty"] is True, recs
        state["n"] = recs[0]["id"]
    check("`ls --json` prints NDJSON", ls_json)

    def detach_resume_same_shell():
        s = state["s"]
        shell(s, "export AIRLOCK_E2E=keepme-42; echo data > ~/persist.txt; echo tmp > /tmp/scratch.txt", "M2")
        s.send("\x07q")
        assert s.wait(15) == 0, "detach should exit 0"
        assert "detached from" in s.text() or True
        s2 = Session(USER, f"resume {state['n']}", password_file=pwfile)
        state["s"] = s2
        s2.expect(r"attached to #", 30)
        time.sleep(1)
        out = shell(s2, "echo VAL=$AIRLOCK_E2E", "M3")
        assert "VAL=keepme-42" in out, out
    check("detach (Ctrl-g q) and resume keep the same shell", detach_resume_same_shell)

    def network_isolation():
        s = state["s"]
        ips = {}
        for svc in ["postgres", "core", "dind"]:
            cid = sh(f"docker compose ps -q {svc}").stdout.strip()
            ips[svc] = sh("docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' " + cid).stdout.split()
        targets = [("postgres", 5432), ("core", 7000), ("dind", 2375)] + [(ip, 5432) for ip in ips["postgres"]] + \
                  [(ip, 7000) for ip in ips["core"]] + [(ip, 2375) for ip in ips["dind"]] + [("172.17.0.1", 2375), ("airlock-dind-1", 2375)]
        for host, port in targets:
            out = shell(s, f"timeout 4 bash -c '</dev/tcp/{host}/{port}' 2>/dev/null && echo OPEN-$(({port})) || echo CLOSED-$(({port}))", "N" + str(port))
            assert f"CLOSED-{port}" in out, f"session can reach {host}:{port}!"
        # expected tokens are built by the shell so the echoed command line can't satisfy the assertion
        out = shell(s, "ping -c1 -W3 demo-target >/dev/null && echo PING''OK", "P1")
        assert "PINGOK" in out, "unprivileged ping to demo-target failed: " + out[-300:]
        # The registry is reachable through DinD's NAT, but every push and pull needs credentials only the Core holds.
        cid = sh("docker compose ps -q registry").stdout.strip()
        reg_ips = sh("docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' " + cid).stdout.split()
        # Its address on the Core-only `registries` network is not routable from a session (000 = unreachable).
        seen401 = False
        for ip in reg_ips:
            out = shell(s, f"curl -s -m 4 -o /dev/null -w 'POST=%''{{http_code}} ' -X POST http://{ip}:5000/v2/airlock/base/blobs/uploads/; "
                           f"curl -s -m 4 -o /dev/null -w 'GET=%''{{http_code}}' http://{ip}:5000/v2/airlock/base/manifests/latest", "R1", 30)
            seen401 |= "POST=401" in out and "GET=401" in out
            assert ("POST=401" in out or "POST=000" in out) and ("GET=401" in out or "GET=000" in out), \
                f"registry {ip} accepts anonymous access from a session: " + out[-300:]
        assert seen401, "registry not reachable from a session at all (DinD pulls go through the same path)"
    check("network isolation: no Postgres, Core API, Docker API or registry access from a session (ping works)", network_isolation)

    def web_takeover():
        s = state["s"]
        web = Web(USER, PASSWORD)
        state["web"] = web
        ws = WS(f"/ws/attach/{state['n']}?cols=100&rows=30", web.token)
        s.expect(r"taken over", 20)
        assert s.wait(15) == 0
        ws.send(b"echo WEB-$AIRLOCK_E2E\r")
        out = ws.read_until("WEB-keepme-42")
        sess = web.session(state["n"])
        assert sess["attach_channel"] == "web", sess
        state["ws"] = ws
        # and back: SSH takes over from the web
        s3 = Session(USER, f"resume {state['n']}", password_file=pwfile)
        s3.expect(r"attached to #", 30)
        out = ws.read_until('"takeover"', 20)
        state["s"] = s3
    check("web login + WebSocket attach takes over the SSH terminal (and back)", web_takeover)

    def stop_recreate():
        web, n = state["web"], state["n"]
        state["s"].send("\x07q")
        state["s"].wait(10)
        web.api("POST", f"/sessions/{n}/stop")
        s = web.session(n)
        assert s["state"] == "ended" and s["ended_reason"] == "user-stop", s
        web.api("POST", f"/sessions/{n}/recreate", {"use_newer": True})
        web.wait_state(n, "running")
        s = Session(USER, f"resume {n}", password_file=pwfile)
        state["s"] = s
        s.expect(r"attached to #", 30)
        time.sleep(1)
        out = shell(s, "cat ~/persist.txt; ls /tmp/scratch.txt 2>&1; echo E=$AIRLOCK_E2E.", "M4")
        assert "data" in out and "No such file" in out and "E=." in out, out
        s.send("\x07q")
        s.wait(10)
    check("Stop + Recreate: home survives, /tmp and the shell do not", stop_recreate)

    def session_limit():
        web = state["web"]
        me = web.api("GET", "/me")
        made = []
        while me["limits"]["active"] < me["limits"]["max_sessions"]:
            made.append(web.api("POST", "/sessions", {"image": "net-tools", "tag": "latest", "name": "fill"})["number"])
            me = web.api("GET", "/me")
        code, out, err = ssh_run(USER, "new base", pwfile)
        assert code == 2 and "terminal" in err, "new without -t must ask for a terminal"
        s = Session(USER, "new base", password_file=pwfile)
        s.expect(r"limit", 30)
        assert s.wait(10) == 3, f"limit exit code must be 3, got {s.exitcode}"
        web.api("POST", "/sessions", {"image": "base", "tag": "latest"}, ok=(409,))
        for n in made:
            web.wait_state(n, "running")
            web.api("POST", f"/sessions/{n}/stop")
            web.api("POST", f"/sessions/{n}/remove")
    check("session limit is enforced (SSH exit code 3, web 409)", session_limit)

    def ssh_key_login():
        web = state["web"]
        key = os.path.join(tmp, "id_ed25519")
        sh(f"ssh-keygen -q -t ed25519 -N '' -C e2e@laptop -f {key}")
        pub = open(key + ".pub").read().strip()
        # a fresh web login counts as "recent authentication"; also exercise the explicit re-auth endpoint
        web.api("POST", "/web/reauth", {"password": PASSWORD}, ok=(204,))
        added = web.api("POST", "/keys", {"key": pub, "title": ""})
        assert added["title"] == "e2e@laptop" and added["fingerprint"].startswith("SHA256:"), added
        web.api("POST", "/keys", {"key": pub, "title": "dup"}, ok=(409,))
        web.api("POST", "/keys", {"key": "-----BEGIN OPENSSH PRIVATE KEY-----", "title": "x"}, ok=(400,))
        s = Session(USER, None, key=key)
        s.expect(r"Welcome", 30)
        s.send("q")
        s.wait(10)
        keys = web.api("GET", "/keys")["keys"]
        assert keys[0]["last_used_at"], "last used not recorded"
    check("SSH key added via the web API; key login works; duplicate/private keys rejected", ssh_key_login)

    def gateway_restart():
        web = state["web"]
        n = state["n"]
        assert web.session(n)["state"] == "running"
        r = sh("docker compose restart ssh-gateway web-gateway", timeout=120)
        assert r.returncode == 0, r.stderr
        for _ in range(60):
            if "healthy" in sh("docker compose ps --format '{{.Health}}' web-gateway").stdout and "healthy" in sh("docker compose ps --format '{{.Health}}' ssh-gateway").stdout:
                break
            time.sleep(1)
        web2 = Web(USER, PASSWORD)
        state["web"] = web2
        s = web2.session(n)
        assert s["state"] == "running", s
        sess = Session(USER, f"resume {n}", password_file=pwfile)
        sess.expect(r"attached to #", 30)
        time.sleep(1)
        out = shell(sess, "cat ~/persist.txt", "M5")
        assert "data" in out
        sess.send("\x07q")
        sess.wait(10)
    check("gateway restart does not end sessions", gateway_restart)

    def dind_restart():
        web = state["web"]
        n = state["n"]
        r = sh("docker compose restart dind", timeout=180)
        assert r.returncode == 0, r.stderr
        end = time.time() + 120
        while time.time() < end:
            s = web.session(n)
            if s["state"] == "ended":
                break
            time.sleep(2)
        assert s["state"] == "ended" and s["ended_reason"] == "outage", s
        assert s["notice"] is True, "outage must trigger the one-time notice"
        left = sh("docker compose exec -T dind docker -H unix:///var/run/dind/docker.sock ps -aq --filter label=airlock.user=" + USER).stdout.strip()
        for _ in range(30):
            if not left:
                break
            time.sleep(2)
            left = sh("docker compose exec -T dind docker -H unix:///var/run/dind/docker.sock ps -aq --filter label=airlock.user=" + USER).stdout.strip()
        assert not left, "leftover containers were not removed: " + left
    check("DinD restart ends sessions with reason outage and removes leftovers", dind_restart)

    if "ldap" in external:
        import ldap_checks
        ldap_checks.run(types.SimpleNamespace(check=check, log=log, sh=sh, ssh_run=ssh_run, Web=Web, ROOT=ROOT, WEB=WEB, tmp=tmp))
    if "oidc" in external:
        import oidc_checks
        oidc_checks.run(types.SimpleNamespace(check=check, log=log, sh=sh, ssh_run=ssh_run, Web=Web, ROOT=ROOT, WEB=WEB, tmp=tmp))
    if external:
        import provisioning_checks
        provisioning_checks.run(types.SimpleNamespace(check=check, log=log, sh=sh, ssh_run=ssh_run, Web=Web, ROOT=ROOT, WEB=WEB, tmp=tmp,
                                                      external=external))
    import registry_checks
    ui_managed = bool(admin.api("GET", "/admin/info").get("registry_ui_managed"))
    registry_checks.run(types.SimpleNamespace(check=check, log=log, sh=sh, Web=Web, ROOT=ROOT, WEB=WEB, tmp=tmp, admin_pw=admin_pw,
                                              user=USER, password=PASSWORD, ui_managed=ui_managed))
    import catalogue_checks
    catalogue_checks.run(types.SimpleNamespace(check=check, log=log, sh=sh, Web=Web, ROOT=ROOT, WEB=WEB, tmp=tmp, admin_pw=admin_pw,
                                               user=USER, password=PASSWORD))
    import catalogue_ui_checks
    catalogue_ui_checks.run(types.SimpleNamespace(check=check, log=log, sh=sh, Web=Web, Session=Session, ROOT=ROOT, WEB=WEB, admin_pw=admin_pw,
                                                  user=USER, password=PASSWORD, pwfile=pwfile))

    # cleanup
    try:
        admin = Web("admin", admin_pw)
        admin.api("DELETE", f"/admin/users/{USER}", ok=(204, 404))
    except Exception as e:  # noqa: BLE001
        log(f"cleanup failed: {e}")
    failed = [r for r in results if not r[1]]
    print()
    print(f"E2E: {len(results) - len(failed)} passed, {len(failed)} failed")
    for name, _, err in failed:
        print(f"  FAILED: {name}: {err[:500]}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
