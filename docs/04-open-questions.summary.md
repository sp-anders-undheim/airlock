# Airlock — Open Questions (the short version)

> Status: **Draft v0.7** · Human edition · Full version: [04-open-questions.md](04-open-questions.md)

## ✅ Decided (look at us, making decisions)
- **Q1:** disconnect behaviour is an admin setting. v1 idle = "no terminal attached".
- **Q6 / Q6a:** detach = **`Ctrl-g` then `q`** (a prefix, changeable per user). Nordic keyboards, rejoice: no AltGr gymnastics.
- **Q7:** the config file wins. UI values are kept as "shadowed" and come back when the config key is removed. The file is **JSON with comments**.
- **Q12:** ping and traceroute work without extra capabilities. No tcpdump in v1.
- **Q13:** no serial. **Q14:** no HA on a single host. On Kubernetes, sessions survive gateway restarts.
- **Q18:** storage = **any compatible CSI StorageClass**, with **Longhorn** by default. Dev on DinD gets soft quotas.
- **Storage words:** backend / driver / pool (= one connection, one in v1) / volume.
- **Home is the only persistent thing.** Scratch is dead, long live 10 GiB homes.
- **Sessions:** `starting → running → ended`. Outages and idle timeouts end sessions, and nothing is auto-recreated. You get a *Recreate* button.
- **DinD = dev/PoC only.** Production = Kubernetes, even on one host (k3s).
- **Go**, standard library first, vendored, about 2 dependencies in v1. Vanilla JS + xterm.js on the web. PostgreSQL everywhere.
- **Separate images** (core, ssh-gateway, web-gateway, init), one repo, one version tag.
- No SSH server in sessions. Restart = recreate, with a "newer image?" prompt.
- **Q27:** users manage their own SSH login keys in SSH Options and web All settings…, with New and Delete only. Stored in PostgreSQL, DSA rejected, max 10, fresh login before adding on the web. Also the v1 answer to SSH-with-SSO (Q2a).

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
| Q35 | B | LDAP: our own small client or vendor `go-ldap`? |
| Q36 | B | Which fake AD/IdP for the dev stack? (Suggested: Samba AD DC + Keycloak) |
| Q37 | B | Access requests: notifications, default role, expiry |
| Q38 | B | UIDs from AD `uidNumber`, or Airlock's own? |
| Q39 | B | Static `admin` vs AD `admin`, and keeping break-glass safe |
| Q40 | C | Auto-approve rule: tag pattern, tracked tags, both? |
| Q41 | C | Auto-deprecation: keep newest N, by age, grace period? |
| Q42 | C | Where the key for encrypted registry passwords lives |
| Q43 | X | VM isolation when nodes are a mix of bare metal and VMs |

## 📌 Pinned for later
- SSH login with SSO (Q2; keys are the v1 route, LDAP password over SSH comes in stage B, certificates and device code later), MFA (Q3, the IdP's job for web logins), network restrictions (Q4), backups (Q11, maybe via Longhorn's backup target), credentials (Q15)
- SSH key expiry and stricter key rules (Q34)
- SFTP to home and shared volumes (Q32, now roadmap stage H), offloading to a data lake (Q33)
- Multiple storage pools: placement and removal (Q16–Q17)
- More Docker modes (Q19), more idle rules (Q20), a net-diag image (Q21)

## Things you need to decide / look at
- **Stage B is next (v2):** Q35–Q39 are the ones the implementer will hit first. Q36 (the simulator) is needed before anything else.
- **Q18 is done**, so storage is no longer blocking the PoC. 🎉
- Q8 (ended session retention) and Q7a are the next ones the implementer will hit.
- Then skim Q23–Q31 before anyone implements the web workspace.
