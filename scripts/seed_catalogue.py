#!/usr/bin/env python3
"""Dev helper: seed ~50 catalogue images through the admin API (work item 08, E5), to check that the catalogue stays
usable with many images. The images reuse the sample paths in the local registry (base, net-tools, ansible), so they
can really be started. Names, groups, descriptions and tools are typed in as overrides.

  make seed-catalogue      (or: python3 scripts/seed_catalogue.py)
  make unseed-catalogue    (or: python3 scripts/seed_catalogue.py --remove)

Needs the running stack and .secrets/admin_password. Stdlib only.
"""
import http.cookiejar
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
WEB = os.environ.get("AIRLOCK_WEB", "http://localhost:8080")
PATHS = ["base", "net-tools", "ansible"]

# (name, group, description, tools, roles)
IMAGES = [
    ("awx-cli", "Automation", "Talk to AWX and Automation Controller from the shell.", "awx 24.6, ansible-core, jq", []),
    ("opentofu", "Automation", "OpenTofu, a drop-in replacement for Terraform.", "tofu 1.8, tflint, terragrunt", []),
    ("packer", "Automation", "VM template builds for vSphere.", "packer 1.11, govc, ansible-core", []),
    ("puppet-bolt", "Automation", "Bolt tasks and plans against Puppet nodes.", "bolt 3.30, pdk, ruby 3.2", []),
    ("salt-tools", "Automation", "Salt SSH and salt-call for legacy minions.", "salt-ssh 3007, python 3.11", []),
    ("terraform", "Automation", "Terraform with linters for infrastructure changes.", "terraform 1.9, tflint, terragrunt, tfsec, infracost", []),
    ("alpine-k8s", "Cloud & Kubernetes", "Community kubectl and Helm bundle.", "kubectl, helm, kustomize, aws-iam-authenticator", []),
    ("argocd-cli", "Cloud & Kubernetes", "Argo CD and Argo Rollouts CLIs.", "argocd 2.12, kubectl-argo-rollouts, kubectl", []),
    ("aws-cli", "Cloud & Kubernetes", "AWS CLI v2 with the SSM plugin and eksctl.", "aws 2.18, session-manager-plugin, eksctl, kubectl", []),
    ("azure-cli", "Cloud & Kubernetes", "Azure CLI with Bicep and kubelogin.", "az 2.65, bicep, kubelogin, pwsh", []),
    ("cloud-sdk", "Cloud & Kubernetes", "Google Cloud SDK.", "gcloud, gsutil, bq, kubectl", []),
    ("flux-cli", "Cloud & Kubernetes", "Flux CD with SOPS for GitOps repositories.", "flux 2.4, sops, age, kubectl", []),
    ("helm-dev", "Cloud & Kubernetes", "Chart development and linting.", "helm 3.16, ct, helm-docs, kubeconform", []),
    ("k8s-tools", "Cloud & Kubernetes", "kubectl, Helm and friends for cluster work.", "kubectl 1.31, helm 3.16, k9s, kustomize, stern, kubectx", []),
    ("openshift-cli", "Cloud & Kubernetes", "OpenShift oc client with kubectl and Helm.", "oc 4.16, kubectl 1.29, helm", []),
    ("rancher-cli", "Cloud & Kubernetes", "Rancher CLI with kubectl.", "rancher 2.9, kubectl", []),
    ("vault-cli", "Cloud & Kubernetes", "Vault and Consul CLIs for secrets work.", "vault 1.17, consul 1.19, jq", []),
    ("cqlsh", "Databases", "Cassandra cqlsh and nodetool.", "cqlsh 6.2, nodetool", []),
    ("db-clients", "Databases", "All database clients in one image.", "psql 16, sqlplus 23, mysql 8.4, mongosh 2.3, redis-cli, sqlcmd", []),
    ("elastic-tools", "Databases", "Elasticdump and OpenSearch helpers.", "elasticdump, opensearch-cli, curl, jq", []),
    ("mongodb-tools", "Databases", "mongosh with dump and restore tools.", "mongosh 2.3, mongodump, mongorestore", []),
    ("mssql-tools", "Databases", "sqlcmd and bcp for SQL Server.", "sqlcmd 18, bcp", []),
    ("mysql-shell", "Databases", "MySQL Shell with the dump utilities.", "mysqlsh 8.4, mysqldump", []),
    ("oracle-client", "Databases", "Oracle Instant Client with SQL*Plus and SQLcl.", "sqlplus 23, sqlcl, impdp, expdp", []),
    ("postgres-tools", "Databases", "psql, pg_dump and pgcli.", "psql 16, pg_dump, pgcli, pgbadger", []),
    ("redis-tools", "Databases", "redis-cli and RedisInsight CLI helpers.", "redis-cli 7.4, rdb-tools", []),
    ("dev-go", "Development", "Go toolchain with linters.", "go 1.23, golangci-lint, delve, gopls", []),
    ("dev-java", "Development", "JDK 21 with Maven and Gradle.", "java 21, maven 3.9, gradle 8.10", []),
    ("dev-node", "Development", "Node.js LTS with pnpm and yarn.", "node 22, npm, pnpm, yarn", []),
    ("dev-python", "Development", "Python with uv, poetry and common linters.", "python 3.12, uv, poetry, ruff, mypy", []),
    ("dev-rust", "Development", "Rust stable with cargo tools.", "rustc 1.82, cargo, clippy, rust-analyzer", []),
    ("git-tools", "Development", "Git with LFS, gh and glab.", "git 2.47, git-lfs, gh, glab, pre-commit", []),
    ("dns-tools", "Network", "DNS debugging toolbox.", "dig, kdig, drill, dnsperf", []),
    ("iperf", "Network", "Bandwidth and latency testing.", "iperf3, mtr, ping", []),
    ("snmp-tools", "Network", "SNMP walk and trap tools.", "snmpwalk, snmpget, snmptrapd", []),
    ("tcpdump-tools", "Network", "Packet capture without Wireshark.", "tcpdump, tshark, ngrep", []),
    ("vpn-client", "Network", "OpenVPN and WireGuard client tools.", "openvpn, wg, ip", []),
    ("forensics", "Security", "Disk and memory forensics tools.", "volatility3, sleuthkit, yara", ["security"]),
    ("nmap-tools", "Security", "Port scanning and service detection.", "nmap 7.95, masscan, ncat", []),
    ("pentest-lite", "Security", "A light pentest kit for internal checks.", "nmap, nikto, sqlmap, hydra", ["security"]),
    ("sec-tools", "Security", "Scanners for images and code.", "trivy 0.56, grype, syft, semgrep", []),
    ("ssl-tools", "Security", "Certificate and TLS checks.", "openssl 3.3, testssl.sh, cfssl, step", []),
    ("backup-tools", "Storage", "restic, borg and rclone.", "restic 0.17, borg 1.4, rclone 1.68", []),
    ("ceph-tools", "Storage", "Ceph client and RBD tools.", "ceph 19, rbd, rados", []),
    ("minio-client", "Storage", "MinIO client for S3 buckets.", "mc, s3cmd, aws", []),
    ("nfs-tools", "Storage", "NFS and SMB client tools.", "showmount, smbclient, mount.nfs", []),
    ("jq-yq", "", "jq, yq and friends for JSON and YAML.", "jq 1.7, yq 4.44, gron", []),
    ("office-docs", "", "Pandoc and LibreOffice for document conversion.", "pandoc 3.5, libreoffice, texlive", []),
]

SEED_MARK = "seeded by make seed-catalogue"


class Web:
    def __init__(self, user, password):
        self.jar = http.cookiejar.CookieJar()
        self.op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        data = urllib.parse.urlencode({"username": user, "password": password}).encode()
        self.op.open(urllib.request.Request(WEB + "/login", data=data), timeout=15)
        assert any(c.name == "airlock_session" for c in self.jar), "admin web login failed"

    def api(self, method, path, body=None):
        req = urllib.request.Request(WEB + "/api" + path, method=method, headers={"X-Airlock-CSRF": "1", "Content-Type": "application/json"},
                                     data=json.dumps(body).encode() if body is not None else None)
        try:
            resp = self.op.open(req, timeout=120)
            code, text = resp.status, resp.read().decode()
        except urllib.error.HTTPError as e:
            code, text = e.code, e.read().decode()
        return code, (json.loads(text) if text.strip() else None)


def main():
    remove = "--remove" in sys.argv[1:]
    pw = open(os.path.join(ROOT, ".secrets", "admin_password")).read().strip()
    w = Web("admin", pw)
    code, existing = w.api("GET", "/admin/images")
    assert code == 200, f"list images: {code} {existing}"
    have = {i["name"]: i for i in existing}
    if remove:
        n = 0
        for name, *_ in IMAGES:
            if name in have and have[name].get("managed_by") == "ui":
                code, out = w.api("DELETE", f"/admin/images/{name}")
                print(f"remove {name}: {code}" + ("" if code in (200, 204) else f" {out}"))
                n += code in (200, 204)
        print(f"removed {n} seeded image(s)")
        return
    code, roles = w.api("GET", "/admin/roles")
    if not any(r["name"] == "security" for r in roles or []):
        code, out = w.api("PUT", "/admin/roles/security", {"description": "Security team (" + SEED_MARK + ")", "permissions": ["session:use"]})
        print(f"role security: {code}")
    added = 0
    for i, (name, group, desc, tools, roles) in enumerate(IMAGES):
        if name in have:
            continue
        body = {"name": name, "registry": "local", "path": PATHS[i % len(PATHS)], "roles": roles, "approved": True,
                "description": desc, "tools": [t.strip() for t in tools.split(",")], "group": group, "version": "", "source_url": "", "docs_url": "",
                "overrides": ["description", "tools", "group"]}
        code, out = w.api("POST", "/admin/images", body)
        if code != 201:
            print(f"add {name}: {code} {out}")
            continue
        added += 1
        print(f"add {name}: ok ({len(out.get('tags', []))} tags)")
    print(f"added {added} image(s); the catalogue now has {len(have) + added} image(s)")


if __name__ == "__main__":
    main()
