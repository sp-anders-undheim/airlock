# 04-auth-oidc — the short version

> For the human. Short, bullets, a bit of fun. Full detail: [HANDOVER.md](HANDOVER.md) · SAML deep dive: [SAML-RESEARCH.md](SAML-RESEARCH.md).

## What happened
- **"Sign in with <your IdP>"** works: Entra ID, PingFederate or Keycloak via OIDC. Code flow + PKCE + state + nonce, discovery, key rotation. **Zero new dependencies**: it's ~600 lines of standard-library Go and a test suite that throws forged, expired, wrong-audience and `alg: none` tokens at it.
- **The gateway never sees a token.** It just walks the browser to the IdP and back; the Core keeps the client secret and does the checking. A cookie ties each sign-in to the browser that started it, so nobody can slip you their login.
- **Login page in OIDC mode:** one big *Sign in with Keycloak* button and a folded *Local account* for `admin` and friends. Exactly like the mockup.
- **Adding an SSH key** asks OIDC people to sign in again in a **popup** (`prompt=login`, `max_age=0`, and we check `auth_time`, because IdPs sometimes "forget" `prompt`). Popup blocked? *Continue in this tab* brings you back to *New key*. And right after signing in, nobody asks twice (5-minute window, as Q44 said all along).
- **OIDC people over SSH:** keys only. Try a password and you get `Airlock: use an SSH key. Add one at http://localhost:8080`.
- **Access requests** work the same for OIDC people as for AD people.
- **Keycloak** joined Samba in the `auth-sim` profile: `make up-oidc`. **6 more E2E checks** (18/18), including "IdP down, local admin still gets in" and "someone else finishes your step-up → refused".

## What it looks like
```mermaid
sequenceDiagram
  actor B as Browser
  participant W as Web gateway
  participant C as Core
  participant I as IdP (Keycloak / Entra)
  B->>W: Sign in with Keycloak
  W->>C: start (binding cookie hash)
  C-->>W: authorize URL (PKCE, state, nonce)
  W-->>B: 302 to IdP
  B->>I: log in (MFA is the IdP's job)
  I-->>B: 302 /login/oidc/callback?code&state
  B->>W: callback (+ binding cookie)
  W->>C: state, code, binding
  C->>I: code + secret + PKCE verifier → ID token
  C->>C: verify signature, iss, aud, exp, nonce → account?
  C-->>W: session / request access / "can't sign in"
  W-->>B: tiny page → continue to Home
```

## SAML in one breath
- PingFederate and Entra ID both do OIDC properly; SAML would add **nothing** Airlock needs.
- SAML means verifying XML signatures on a document the browser carries. That's how you get "signature wrapping" and a fresh critical CVE every couple of years (the Go libraries had three authentication bypasses).
- It would also cost ~6 modules against our "standard library first" rule.
- **Recommendation: don't build it.** If an IdP ever only speaks SAML, put an OIDC broker (Keycloak, PingFederate) in front. ⚠️ This is a recommendation, not yet a decision: **your call**.

## Things you should know
- 🛡️ The Tester found a real **open redirect** (a sneaky `return=/\evil.example` after the step-up). Fixed with one strict check shared by Core and gateway, re-tested with 42 nasty URLs in a real browser, and now part of `make e2e`. Final score: default 12/12, LDAP 19/19, OIDC 19/19.
- Keycloak's dev mode occasionally forgets its users if you yank it mid-flight. Dev-only; `make up-oidc` puts them back.
- Stage **B is done** 🎉: LDAP, OIDC, access requests, both simulators, E2E in all three modes.
- `make up-ldap` now also starts Keycloak (same `auth-sim` profile, as decided in Q36). Your laptop will notice; it'll cope.
- Behaviour change: the web no longer asks "confirm it's you" right after you've signed in.

## Things you need to decide / look at
- ⚠️ **SAML: drop it (broker if ever needed)?** The docs say "pending" until you nod.
- ⚠️ From 03, still open: disabling someone **in AD/the IdP** doesn't stop their SSH **key** logins. Want a "directory sync disables Airlock accounts" item on the backlog? (It's noted there as a suggestion.)
- Have a look at `make up-oidc` → <http://localhost:8080> → *Sign in with Keycloak* (users in README › OIDC mode).

## What's next
- Pick the next roadmap stage (`docs/roadmap/README.md`). Stage F (users & roles UI at scale) builds directly on the access requests and provider column.
