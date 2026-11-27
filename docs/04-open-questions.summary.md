# Airlock — Open Questions (the short version)

> Status: **Draft v0.3** · Human edition · Full version: [04-open-questions.md](04-open-questions.md)

## ✅ Decided (look at us, making decisions)
- **Q1:** disconnect behaviour is an admin setting. v1 idle = "no terminal attached".
- **Q6 / Q6a:** detach = **`Ctrl-g` then `q`** (a prefix, changeable per user). Nordic keyboards, rejoice: no AltGr gymnastics.
- **Q7:** the config file wins. UI values are kept as "shadowed" and come back when the config key is removed.
- **Q12:** ping and traceroute work without extra capabilities. No tcpdump in v1.
- **Q13:** no serial. **Q14:** no HA on a single host. On Kubernetes, sessions survive gateway restarts.
- Restart = recreate, with a "newer image?" prompt. No SSH server in sessions. DinD for development. One storage pool.

## ❓ Open, and needed fairly soon
| # | Question |
|---|----------|
| Q5 | Long-form name (AirLTS ≠ Ubuntu, promise) |
| Q7a | Objects removed from the config file: delete, or keep and hand to the UI? |
| Q8 | How long stopped sessions stick around |
| Q10 | Which images and roles get opt-in `sudo` |
| Q18 | Which storage service provides the pool (**PoC blocker**) |
| Q22 | Is the SSH theme the same setting as the web theme? |

## 📌 Pinned for later
- SSH login with SSO (Q2), MFA (Q3), network restrictions (Q4), backups (Q11), credentials (Q15)
- Multiple storage pools: placement and removal (Q16–Q17)
- More Docker modes (Q19), more idle rules (Q20), a net-diag image (Q21)

## Things you need to decide / look at
- **Q18 first.** No storage, no homes, no Airlock. 😬
