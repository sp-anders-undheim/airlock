"""kubectl helpers for the E2E checks on kind (stage E, work item 10). Stdlib only."""
import json
import os
import subprocess
import time

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
CTX = os.environ.get("AIRLOCK_KUBE_CONTEXT", "kind-airlock")
NS = "airlock"
SESSIONS = "airlock-sessions"
DEV = "airlock-dev"
RELEASE = "airlock"


def kubectl(args, timeout=120, input=None):
    """Run kubectl with the dev context; returns CompletedProcess (text)."""
    return subprocess.run(["kubectl", "--context", CTX] + args, capture_output=True, text=True, timeout=timeout, cwd=ROOT, input=input)


def kjson(args, timeout=60):
    r = kubectl(args + ["-o", "json"], timeout=timeout)
    if r.returncode != 0:
        raise AssertionError(f"kubectl {' '.join(args)}: {r.stderr.strip()[:300]}")
    return json.loads(r.stdout)


def pods(ns, selector):
    return kjson(["-n", ns, "get", "pods", "-l", selector])["items"]


def ready(pod):
    return any(c["type"] == "Ready" and c["status"] == "True" for c in pod.get("status", {}).get("conditions", []))


def wait_ready(ns, selector, timeout=180):
    end = time.time() + timeout
    while time.time() < end:
        ps = [p for p in pods(ns, selector) if not p["metadata"].get("deletionTimestamp")]
        if ps and all(ready(p) for p in ps):
            return ps
        time.sleep(2)
    raise AssertionError(f"{ns}/{selector}: not ready after {timeout}s")


def component(name):
    return f"app.kubernetes.io/instance={RELEASE},app.kubernetes.io/component={name}"


def restart(deploys, timeout=180):
    """kubectl rollout restart + wait for the rollout."""
    names = [f"deploy/{RELEASE}-{d}" for d in deploys]
    r = kubectl(["-n", NS, "rollout", "restart"] + names, timeout=60)
    assert r.returncode == 0, r.stderr
    for n in names:
        r = kubectl(["-n", NS, "rollout", "status", n, f"--timeout={timeout}s"], timeout=timeout + 10)
        assert r.returncode == 0, r.stderr


def scale(deploy, replicas, ns=NS, timeout=180):
    """Scale a deployment and wait until it has that many ready pods (0 = gone)."""
    r = kubectl(["-n", ns, "scale", f"deploy/{deploy}", f"--replicas={replicas}"], timeout=60)
    assert r.returncode == 0, r.stderr
    sel = kjson(["-n", ns, "get", f"deploy/{deploy}"])["spec"]["selector"]["matchLabels"]
    selector = ",".join(f"{k}={v}" for k, v in sel.items())
    end = time.time() + timeout
    while time.time() < end:
        ps = pods(ns, selector)
        if replicas == 0 and not ps:
            return
        if replicas > 0 and len([p for p in ps if ready(p) and not p["metadata"].get("deletionTimestamp")]) >= replicas:
            return
        time.sleep(2)
    raise AssertionError(f"{ns}/{deploy}: did not reach {replicas} ready replicas")


def logs(selector, ns=NS, since="30m"):
    r = kubectl(["-n", ns, "logs", "-l", selector, f"--since={since}", "--tail=-1", "--prefix", "--max-log-requests=10"], timeout=120)
    return r.stdout


def psql(sql):
    """Run SQL in the bundled PostgreSQL (dev); returns stdout (-At)."""
    r = kubectl(["-n", NS, "exec", "-i", f"{RELEASE}-postgresql-0", "--", "psql", "-U", "airlock", "-d", "airlock", "-At", "-c", sql], timeout=60)
    assert r.returncode == 0, r.stderr
    return r.stdout


def node_has_image(ref):
    """True when the kind worker's containerd has the image (crictl inspecti)."""
    r = subprocess.run(["docker", "exec", "airlock-worker", "crictl", "inspecti", ref], capture_output=True, text=True, timeout=60)
    return r.returncode == 0


def exec_in(ns, pod, cmd, container=None, timeout=60):
    args = ["-n", ns, "exec", pod]
    if container:
        args += ["-c", container]
    return kubectl(args + ["--"] + cmd, timeout=timeout)


def sync_secrets():
    """Re-create the airlock-secrets Secret from .secrets/ (after a test changed a secret file)."""
    r = kubectl(["-n", NS, "create", "secret", "generic", "airlock-secrets", "--from-file=.secrets", "--dry-run=client", "-o", "yaml"])
    assert r.returncode == 0, r.stderr
    r = kubectl(["apply", "-f", "-"], input=r.stdout)
    assert r.returncode == 0, r.stderr


# Shell prefixes for the dev directory and IdP (used in t.sh(...) command strings by the auth checks).
SAMBA_EXEC = f"kubectl --context {CTX} -n {DEV} exec -i deploy/samba --"
KEYCLOAK_EXEC = f"kubectl --context {CTX} -n {DEV} exec -i deploy/keycloak --"


def keycloak_seed(timeout=600):
    """Re-run the Keycloak seed Job (deploy/dev/keycloak-seed-job.yaml) and wait for it."""
    kubectl(["-n", DEV, "delete", "job", "keycloak-seed", "--ignore-not-found", "--wait=true"], timeout=120)
    r = kubectl(["apply", "-f", "deploy/dev/keycloak-seed-job.yaml"])
    assert r.returncode == 0, r.stderr
    r = kubectl(["-n", DEV, "wait", "--for=condition=Complete", "job/keycloak-seed", f"--timeout={timeout}s"], timeout=timeout + 10)
    assert r.returncode == 0, r.stderr
