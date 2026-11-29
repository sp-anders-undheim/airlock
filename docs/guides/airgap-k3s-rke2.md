# Air-gapped deployment on k3s or RKE2

**Status:** Draft v0.1 (work item 10). **Not validated.** Only kind is tested (Q54). The production validation on k3s
or RKE2 with TopoLVM on a real disk is a later work item (`docs/roadmap/E-kubernetes.md`, "Production validation").
Until then, treat this guide as the intended procedure, not a tested one. Human version:
[airgap-k3s-rke2.summary.md](airgap-k3s-rke2.summary.md).

Scope: one cluster without internet access, an internal OCI registry, Airlock installed with the Helm chart
`deploy/helm/airlock`. Not covered: the hardening items deferred to later work (Q56 per-gateway secrets and SSH
login tickets, the optional admission policy, the full air-gap checklist) and per-role session egress rules (Q4).

## 1. What runs where

| Component | Namespace | Notes |
|-----------|-----------|-------|
| `airlock-core` | `airlock` (release namespace) | 1 replica, strategy `Recreate`, talks to the Kubernetes API in-cluster |
| `airlock-ssh-gateway`, `airlock-web-gateway` | `airlock` | Stateless; SSH host key shared through a Secret |
| PostgreSQL | external (recommended) or bundled `airlock-postgresql` | Bundled = single instance, no backups, no HA (Q51) |
| Session pods `airlock-s<id>-g<gen>`, homes `home-u<uid>`, helper pods `prepare-home-u<uid>`, pull Secrets `airlock-pull-<key>` | `airlock-sessions` | Created by the Core. PSA labels: enforce `baseline`, warn/audit `restricted` (Q52) |
| TopoLVM | `topolvm-system` | Storage for homes (Q18): hard quota and online expansion |

The Core needs network access to the Kubernetes API, PostgreSQL, the internal registry (registry API, for resolving
digests and tag discovery) and the identity provider (LDAP/OIDC). The nodes (containerd) need access to the internal
registry. Nothing needs the internet.

## 2. Prerequisites

| Item | Requirement |
|------|-------------|
| Kubernetes | 1.31 or newer (chart `kubeVersion: >=1.31.0-0`) |
| Distribution | k3s or RKE2 (no preference, Q54) |
| CNI | Must enforce NetworkPolicy. k3s: the embedded network policy controller (on unless `--disable-network-policy`). RKE2: the default Canal enforces it. **Without enforcement, sessions can reach the Core API and PostgreSQL directly; the chart's ingress policies are the only thing preventing that.** |
| Storage | TopoLVM: `lvm2` on every node that holds homes and one volume group per node (example `airlock-vg`). Fallbacks in the decided order: OpenEBS LVM LocalPV, then a local-path provisioner with `hard_quota: false` (no hard quota) |
| Registry | An internal OCI registry with TLS (Harbor, ProGet, JFrog, Distribution …). Its CA must be trusted by containerd on every node **and** by the Core (`global.caBundle`) |
| Load balancer / ingress | SSH needs a TCP entry point (LoadBalancer or NodePort). k3s ships ServiceLB; RKE2 needs `enable-servicelb: true`, MetalLB, or a NodePort. Web: an Ingress controller (both distributions bundle one) or a NodePort |
| Tools | `kubectl`, `helm` 3.x; `crane` or `skopeo` for mirroring; `docker` on the connected build host |

## 3. Collect the artifacts (connected side)

Do this on a machine with internet access and a checkout of this repository, then move the result across the air
gap.

### 3.1 Distribution artifacts

| Distribution | Files | Source |
|--------------|-------|--------|
| k3s | `k3s` binary, `k3s-airgap-images-<arch>.tar.zst`, `install.sh` | k3s GitHub release, `https://get.k3s.io` |
| RKE2 | `rke2.linux-<arch>.tar.gz`, `rke2-images.linux-<arch>.tar.zst`, `sha256sum-<arch>.txt`, `install.sh` | RKE2 GitHub release, `https://get.rke2.io` |

Pick a release with Kubernetes ≥ 1.31.

### 3.2 Airlock images

The images are built from the repository `Dockerfile` (targets `airlock-core`, `airlock-ssh-gateway`,
`airlock-web-gateway`, `airlock-init`). Use one version tag for all four (example `0.4.0`):

```bash
V=0.4.0
for t in airlock-core airlock-ssh-gateway airlock-web-gateway airlock-init; do
  docker build --target "$t" -t "$t:$V" .
  docker save "$t:$V" -o "$t-$V.tar"
done
```

`airlock-init` is not a deployment: the Core copies it into every session pod (init container `init-bin`). It must be
in the internal registry like the others.

### 3.3 Third-party images and charts

```bash
mkdir -p airgap && cd airgap
helm package ../deploy/helm/airlock                      # airlock-<version>.tgz
helm repo add topolvm https://topolvm.github.io/topolvm
helm pull topolvm/topolvm --version 17.3.1               # the version used on kind (app 0.42.1)
# List every image the TopoLVM chart uses with your values (see §5 for the values file):
helm template t topolvm-17.3.1.tgz -f topolvm-values.yaml | grep -E '^\s*image:' | sort -u
crane pull <each listed image> <name>.tar
crane pull postgres:17-alpine postgres-17-alpine.tar     # only if postgresql.enabled
```

### 3.4 Session images

Session images (the catalogue, for example `images/base`, `images/ansible`, `images/net-tools`) are ordinary images
in the internal registry. Requirement: the image ships `/etc/passwd` and `/etc/group` (the `init-user` init container
builds the user's entries from the image's own files). Build or `crane pull` them like above.

## 4. Install the distribution (air-gapped side)

### 4.1 Registry mirror and trust (both distributions)

Write `/etc/rancher/k3s/registries.yaml` (k3s) or `/etc/rancher/rke2/registries.yaml` (RKE2) on **every** node before
the first start. Example for `registry.internal` with an internal CA:

```yaml
mirrors:
  registry.internal:
    endpoint: ["https://registry.internal"]
configs:
  registry.internal:
    tls:
      ca_file: /etc/rancher/ca/internal-ca.crt
    # auth: only if Airlock's own images need a login on the node. Session images don't: the Core creates
    # per-registry pull Secrets in airlock-sessions (Q55).
```

Optionally add mirrors for `docker.io` and others that point at the internal registry, so third-party chart
references resolve without edits.

### 4.2 k3s

```bash
sudo mkdir -p /var/lib/rancher/k3s/agent/images/
sudo cp k3s-airgap-images-<arch>.tar.zst /var/lib/rancher/k3s/agent/images/
sudo install -m 0755 k3s /usr/local/bin/k3s
INSTALL_K3S_SKIP_DOWNLOAD=true sh install.sh          # agents: also K3S_URL=… K3S_TOKEN=…
```

Keep the bundled ServiceLB and Traefik unless you have replacements. Do **not** pass `--disable-network-policy`.
The bundled local-path provisioner is only the last-resort storage fallback (`hard_quota: false`).

### 4.3 RKE2

```bash
sudo mkdir -p /root/rke2-artifacts && sudo cp rke2* sha256sum-<arch>.txt /root/rke2-artifacts/
sudo INSTALL_RKE2_ARTIFACT_PATH=/root/rke2-artifacts sh install.sh
sudo systemctl enable --now rke2-server
```

Useful `/etc/rancher/rke2/config.yaml` keys: `system-default-registry: registry.internal` (system images from the
internal registry) and `enable-servicelb: true` (LoadBalancer for SSH). With `profile: cis`, RKE2 sets a cluster-wide
default Pod Security level of `restricted`; the chart labels `airlock-sessions` with `enforce: baseline` (needed for the
root prepare-home helper, Q52), and namespace labels take precedence over the default. Airlock's own pods are
`restricted`-compliant; check the bundled PostgreSQL if you use it, or use an external database.

## 5. Storage: TopoLVM

On every node that should hold homes:

```bash
sudo vgcreate airlock-vg /dev/<disk>
kubectl label node <node> airlock.dev/storage=topolvm    # or change the nodeSelectors in the values
```

Start from `deploy/dev/topolvm-values.yaml` (copy it to `topolvm-values.yaml`). It disables the webhooks (no
cert-manager), uses `xfs` (no root-owned `lost+found` in homes), `WaitForFirstConsumer` and volume expansion, and
creates the StorageClass `topolvm-airlock`. Point its image repositories at the internal registry (or rely on the
`registries.yaml` mirrors). With webhooks disabled, the controller still mounts the Secret `topolvm-webhook-tls`;
create a self-signed one first (as `scripts/dev/kind.sh` does):

```bash
kubectl create namespace topolvm-system
openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj /CN=topolvm-webhook -keyout tls.key -out tls.crt
kubectl -n topolvm-system create secret tls topolvm-webhook-tls --cert=tls.crt --key=tls.key
helm install topolvm topolvm-17.3.1.tgz -n topolvm-system -f topolvm-values.yaml --wait --timeout 10m
```

Each node keeps its own VG. Homes are `ReadWriteOnce`: the Core places a user's sessions on the node that holds the
home and shows *Your home is on a node that is unavailable or in maintenance* when that node is down.

## 6. Push the images

From the admin machine inside the air gap (example layout: Airlock under `registry.internal/airlock`, session images
under `registry.internal/sessions`):

```bash
R=registry.internal
for t in airlock-core airlock-ssh-gateway airlock-web-gateway airlock-init; do
  crane push "$t-$V.tar" "$R/airlock/$t:$V"
done
crane push postgres-17-alpine.tar "$R/airlock/postgres:17-alpine"   # bundled PostgreSQL only
crane push base-1.0.tar "$R/sessions/base:1.0"
```

`skopeo copy docker-archive:<file>.tar docker://<dest>` works as well.

## 7. Secrets

The chart never generates secrets. It takes one Secret with the Core's secret files (`secrets.existingSecret`,
mounted at `/secrets`) and one with the SSH host key (`sshGateway.hostKey.existingSecret`, key
`ssh_host_ed25519_key`). Only the Core mounts the full Secret; the gateways get `core_api_secret` only.

| Key | Content | Needed |
|-----|---------|--------|
| `core_api_secret` | Random, ≥ 32 chars; shared by the Core and the gateways | always |
| `postgres_password` | Database password (key name: `database.passwordKey`) | always |
| `registry_credentials_key` | `openssl rand -base64 32` (encrypts UI-entered registry credentials, Q42) | if `registry.credentials_key_files` is set |
| `registry_password`, … | One file per registry login referenced by `password_file` in the config | per registry |
| `admin_password`, … | Local users' password files referenced by the config | local users |
| `ldap_bind_password`, `oidc_client_secret`, `scim_token` | Auth providers | per provider |

`airlock-core gen-secrets DIR` writes random values for all dev names (including Samba/Keycloak simulator files you
can delete). Run it on the connected side
(`docker run --rm -v "$PWD/secrets:/secrets" --entrypoint /usr/local/bin/airlock-core airlock-core:$V gen-secrets /secrets`)
or write the files with `openssl rand`.

```bash
kubectl create namespace airlock
kubectl -n airlock create secret generic airlock-secrets --from-file=./secrets/
ssh-keygen -q -t ed25519 -N '' -C airlock-host-key -f ssh_host_ed25519_key
kubectl -n airlock create secret generic airlock-ssh-hostkey --from-file=ssh_host_ed25519_key
kubectl -n airlock create configmap airlock-ca --from-file=ca.crt=internal-ca.crt
```

## 8. Airlock configuration

Write the config file (JSONC, `docs/03-architecture.md` §9) starting from `config/airlock.jsonc`. Differences from the
dev file:

| Setting | Dev (kind) | Air-gapped |
|---------|-----------|------------|
| `server.web_url`, `server.ssh_hint` | `localhost` | The real host names and ports |
| `runtime.kubernetes.init_image` | `airlock-init:dev` | `registry.internal/airlock/airlock-init:<V>` (filled in automatically only when the chart renders `config`) |
| `runtime.kubernetes.dns_config` | search `airlock-dev.svc.cluster.local` | Remove (dev only) |
| `storage.pools[].kubernetes.storage_class` | `topolvm-airlock` | Your TopoLVM StorageClass; a local-path fallback needs `"hard_quota": false` |
| `registry.registries` | `registry:5000/...`, `docker.io` | Internal registry URLs only; drop `docker.io` |
| `registry.registries[].password_file` | `/secrets/registry_password` | Keys in your Secret |
| Auth (`config/airlock.ldap.jsonc`, `config/airlock.oidc.jsonc`) | Samba/Keycloak simulators | Real LDAP/OIDC; `ca_file: /etc/airlock-ca/ca.crt` when the CA comes from `global.caBundle` |

Put it in a ConfigMap. It is mounted as a directory (no `subPath`), so edits hot-reload:

```bash
kubectl -n airlock create configmap airlock-config --from-file=airlock.jsonc
```

Alternative: put the config under `config:` in the values; the chart renders it and fills in
`runtime.kubernetes.namespace`, `init_image` and `service_account`.

## 9. Install Airlock

`values-airgap.yaml`:

```yaml
global:
  imageRegistry: registry.internal/airlock     # prefix for every Airlock image, incl. airlock-init and postgres
  imagePullSecrets: []                          # node-level auth in registries.yaml, or Secret names here
  caBundle:
    existingConfigMap: airlock-ca               # the Core trusts the internal CA (registry, LDAP, OIDC)

images:
  core:       {tag: "0.4.0"}
  sshGateway: {tag: "0.4.0"}
  webGateway: {tag: "0.4.0"}
  init:       {tag: "0.4.0"}

existingConfigMap: airlock-config
configFile: airlock.jsonc
secrets:
  existingSecret: airlock-secrets

database:
  host: postgres.internal                       # external PostgreSQL (recommended)
  sslmode: require
# postgresql: {enabled: true, storageClass: <class>}   # bundled; test and single-host installs only (Q51)

sshGateway:
  hostKey: {existingSecret: airlock-ssh-hostkey}
  service: {type: LoadBalancer, port: 22, externalTrafficPolicy: Local}   # source IPs in the audit log
webGateway:
  secureCookie: true
  ingress: {enabled: true, className: "", host: airlock.internal, tlsSecret: airlock-web-tls}

networkPolicy: {enabled: true}
rbac: {clusterRead: false}                      # true: node names in outage details, expansion check (Q53)
```

```bash
helm upgrade --install airlock airlock-<version>.tgz -n airlock -f values-airgap.yaml --wait --timeout 10m
```

To pin by digest, set `images.<x>.digest` (wins over `tag`).

## 10. Verify

```bash
kubectl -n airlock get pods                                        # core, gateways (and postgresql) Ready
kubectl -n airlock logs deploy/airlock-core | grep -iE 'missing|forbidden|error' | tail
kubectl get ns airlock-sessions --show-labels                      # pod-security.kubernetes.io/* labels
kubectl get sc                                                     # TopoLVM class, allowVolumeExpansion true
```

At start-up the Core checks every RBAC verb it needs (`Driver.Ping`, SelfSubjectAccessReview) and logs the missing
ones. Then log in on the web and start a session (steps *Checking quota → Resolving image → Preparing home → Pulling
image → Starting container*). Check `airlock-sessions`: a pod, a PVC `home-u<uid>`, a Secret `airlock-pull-<key>`,
no leftover `prepare-home-*` pod. From inside a session, the Core Service and PostgreSQL must be unreachable.

## 11. Known gaps (as of work item 10)

- Not validated on k3s/RKE2; only kind (`work/10-kind-conversion/HANDOVER.md`).
- Session egress is not restricted yet (Q4): sessions can reach anything the cluster network routes to, including
  the internal registry (they hold no credentials for it).
- `image.local_removed` is never emitted: the kubelet's image GC removes images, not Airlock.
- A Core crash during `prepare-home` leaves the helper pod until that user's next session start.
- Resize failures are audited (`volume.resize_failed`) but not shown in the admin UI.
- Q56 (per-gateway secrets, SSH login tickets) is open: every gateway holds the shared `core_api_secret`.
