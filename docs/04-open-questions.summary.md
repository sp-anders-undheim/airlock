# Airlock — Open Questions (the short version)

> Status: **Draft v0.16** · Human edition · Full version: [04-open-questions.md](04-open-questions.md)

## ✅ Decided (look at us, making decisions)
- **Q1:** disconnect behaviour is an admin setting. v1 idle = "no terminal attached".
- **Q6 / Q6a:** detach = **`Ctrl-g` then `q`** (a prefix, changeable per user). Nordic keyboards, rejoice: no AltGr gymnastics.
- **Q7:** the config file wins. UI values are kept as "shadowed" and come back when the config key is removed. The file is **JSON with comments**.
- **Q12:** ping and traceroute work without extra capabilities. No tcpdump in v1.
- **Q13:** no serial. **Q14:** no HA on a single host. On Kubernetes, sessions survive gateway restarts.
- **Q18:** storage = **any compatible CSI StorageClass**, now with **RWO** as the baseline and **TopoLVM** as the reference (re-decided in stage E; Longhorn is out; the TopoLVM spike passed in work item 10). ⚠️ Not replicated, so backups (Q11) are **required before production**.
- **Storage words:** backend / driver / pool (= one connection, one in v1) / volume.
- **Home is the only persistent thing.** Scratch is dead, long live 10 GiB homes.
- **Sessions:** `starting → running → ended`. Outages and idle timeouts end sessions, and nothing is auto-recreated. You get a *Recreate* button.
- **Kubernetes everywhere**, dev included (kind). DinD was retired in stage E.
- **Go**, standard library first, vendored, about 2 dependencies in v1. Vanilla JS + xterm.js on the web. PostgreSQL everywhere.
- **Separate images** (core, ssh-gateway, web-gateway, init), one repo, one version tag.
- No SSH server in sessions. Restart = recreate, with a "newer image?" prompt.
- **Q27:** users manage their own SSH login keys in SSH Options and web All settings…, with New and Delete only. Stored in PostgreSQL, DSA rejected, max 10, fresh login before adding on the web. Also the v1 answer to SSH-with-SSO (Q2a).
- **Q35–Q39 (stage B):** vendor `go-ldap`; Samba AD + Keycloak as the fake corporate world; access requests via an admin badge (30-day expiry, retry after 7 days); UIDs from Airlock; **static + one external provider (LDAP *or* OIDC)**, usernames unique, break-glass can't be shadowed.
- **Q44 (auth UX):** disabled AD accounts get the generic error, rejection notes allowed, local login folded in OIDC mode, 5-minute step-up for key adds, OIDC users pre-created by exact username. And the UI never says "break-glass".

- **Q45 (auto-provisioning):** off / all / ordered rules with roles (LDAP group, filter, OU; OIDC claim, e-mail domain), applied once at creation; plus a switch to turn access requests off.
- **Q46 (SCIM):** users + groups → roles; leavers lose sessions at once; DELETE is a soft delete that keeps the home.
- **Q47 (directory sync):** LDAP leavers get disabled every 15 min, with a guard against "oops, wrong `base_dn`". Plus UPN mapping, honest messages for weird usernames, and sign-out at the IdP.
- **Q48 (SAML):** not happening. OIDC broker if a SAML-only IdP ever shows up.
- **Q40 / Q41 (tag rules, stage C):** per image: release-tag pattern + tracked moving tags + ignore pattern, from per-registry defaults; keep the newest 4, end of life 30 days later, moving tags never deprecated, dry run first.
- **Q42 (registry password key):** AES-256-GCM with a key file only the Core sees. Rotate by listing a new key first. Lose it and admins re-type the passwords; nothing crashes.
- **Stage E (2026-11-29), the Kubernetes package deal:**
  - **Q49:** everything dev on **kind**; DinD and Compose are deleted (tag `dind-edition` keeps the memories). Samba AD and Keycloak move into kind too, never into the real chart.
  - **Q50:** Helm only. **Q51:** PostgreSQL external, optional bundled one for test/single host.
  - **Q52:** a one-trick chown helper for new homes; sessions stay "restricted" by Core rule, with an optional API-server rule "UID X mounts only `home-uX`".
  - **Q53:** namespace-only RBAC, optional cluster read. **Q54:** we only claim kind until k3s/RKE2 is validated.
  - **Q55:** the Core keeps session pull Secrets; Airlock's own pull secret is a separate thing, configured twice if needed.
  - **Q56:** separate secrets per gateway + one-time SSH password tickets. (One gateway bug used to = anyone, admin included. Not any more.)

## ❓ Open, and needed fairly soon
| # | Question |
|---|----------|
| Q5 | Long-form name (AirLTS ≠ Ubuntu, promise) |
| Q7a | Objects removed from the config file: delete, or keep and hand to the UI? |
| Q8 | How long ended sessions stick around in the list |
| Q10 | Which images and roles get opt-in `sudo` |
| Q22 | Is the SSH theme the same setting as the web theme? (Web mockups already borrowed the SSH theme names.) |

## 🌐 Open, from the web mockups (user-main round 03)
Not blockers, but the implementer will trip over them. Details in [04-open-questions.md](04-open-questions.md).

| # | Question |
|---|----------|
| Q23 | Is `Ctrl+Shift+Space` safe on real setups (IME!), fallback `Ctrl+Shift+L`? |
| Q24 | Does `Ctrl-g q` detach in the browser too, or does `Ctrl-g` always go to the shell? |
| Q25 | After web login: home screen, or straight into the workspace? |
| Q26 | Closing a browser tab detaches silently. OK, or nag? |
| Q28 | Max editor groups: 2, or a 2×2 grid for the ambitious? |
| Q29 | Idle toast *Keep alive*: open the tab, or a new "extend 8h" policy? |
| Q30 | Font size − / + in the avatar menu for screen sharing, or only in settings? |
| Q31 | Toast re-reminders (idle 5 min, quota 98 %) and a stack cap? |

## 🗺️ Open, from the [roadmap](roadmap/README.summary.md)
| # | Stage | Question |
|---|-------|----------|
| Q43 | X | VM isolation when nodes are a mix of bare metal and VMs |

## 📌 Pinned for later
- SSH login with SSO (Q2; keys are the v1 route, LDAP password over SSH comes in stage B, certificates and device code later), MFA (Q3, the IdP's job for web logins), network restrictions (Q4), credentials (Q15)
- ⚠️ **Backups (Q11): required before production** (TopoLVM homes aren't replicated)
- SSH key expiry and stricter key rules (Q34)
- SFTP to home and shared volumes (Q32, now roadmap stage H), offloading to a data lake (Q33)
- Multiple storage pools: placement and removal (Q16–Q17)
- More idle rules (Q20), a net-diag image (Q21). More Docker modes (Q19): dropped with DinD.
- Backlog from stage B: group → role re-sync on every sign-in, ending sessions when an *admin* disables someone, and web login brute-force throttling

## Things you need to decide / look at
- **Stage B (v2)** grew provisioning (work item 05): auto-provisioning, SCIM, directory sync. Nothing waiting on you here right now; the backlog items above are yours to prioritise whenever.
- **Q18 is done** (again), and stage E's questions Q49–Q56 too. 🎉
- Q8 (ended session retention) and Q7a are the next ones the implementer will hit.
- Then skim Q23–Q31 before anyone implements the web workspace.
