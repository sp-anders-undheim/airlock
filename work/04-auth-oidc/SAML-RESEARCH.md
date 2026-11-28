# SAML research note (roadmap stage B, B6)

> Work item 04-auth-oidc · 2026-11-28 · Author: Implementer · Status: research only, **no SAML code** (B6). The human-facing summary is in [SUMMARY.md](SUMMARY.md) ("SAML in one breath").

## Question

Should Airlock implement SAML 2.0 web sign-in (the original candidate for PingFederate, Arch §3) now that it has an OIDC provider, and if so, with which library?

## What SAML would add over OIDC for our IdPs

| IdP | OIDC support | SAML support | What SAML would add for Airlock |
|-----|--------------|--------------|--------------------------------|
| **PingFederate** | Full OpenID Provider (authorization code + PKCE, discovery, JWKS); OIDC "clients" are configured next to SAML SP connections | Full SAML 2.0 IdP | Nothing functional. Some organisations route all PingFederate apps through SAML out of habit or because the attribute contracts and adapters already exist; that is a process preference, not a capability gap |
| **Microsoft Entra ID** | Microsoft identity platform v2 endpoints, OIDC with PKCE, group/role claims, conditional access and MFA apply equally | SAML 2.0 "enterprise application" SSO | Nothing for a web app like Airlock. Microsoft recommends OIDC/OAuth for new applications; conditional access, MFA and sign-in logs work the same way |
| **Keycloak** (dev) | Full | Full | Nothing |

Capabilities Airlock needs (web sign-in, MFA delegated to the IdP (Q3), a forced re-authentication for the key step-up (Q27/Q44: `prompt=login` + `max_age=0` + `auth_time`), a username claim, display name and e-mail) are all covered by OIDC. SAML's equivalent of the step-up is `ForceAuthn="true"` plus checking `AuthnInstant`; it adds nothing OIDC lacks.

Things SAML genuinely has that OIDC doesn't, and why they don't matter here:

- **IdP-initiated SSO** (user clicks the app tile in the IdP portal): Entra and PingFederate can also launch an OIDC app from their portals (they hit Airlock's `/login/oidc/start`, which starts an SP-initiated flow). IdP-initiated SAML is also a known CSRF/replay risk.
- **Encrypted assertions** (XML Encryption): with OIDC the ID token travels back-channel from the token endpoint over TLS, never through the browser, so there is nothing to encrypt.
- **Legacy-only IdPs** (an on-premises IdP that speaks only SAML): none of the target IdPs (PingFederate, Entra ID) is in that situation. If one appears later, an OIDC↔SAML broker (Keycloak, PingFederate itself) is the cheaper answer.

## XML signature risks

SAML's security rests on XML Signature (XMLDSig) over parts of an XML document that also passes through the user's browser. This combination has produced a long series of critical authentication bypasses in every ecosystem:

- **Signature wrapping (XSW):** the signature references an element by ID; the attacker moves the signed element and inserts an unsigned one where the application reads claims. The verifier says "valid", the application reads the attacker's data. Defence needs strict structural checks (exactly one assertion, the verified element is the one consumed), which libraries have repeatedly got wrong.
- **Canonicalization (C14N) and parser differentials:** the signature is computed over a canonical form; differences between the canonicalizer, the signature verifier and the data extractor (comments, namespaces, entity handling) let documents mean different things at different stages.
- **XML round-trip mutation:** Go's `encoding/xml` did not round-trip some documents faithfully, so a document could change meaning between verification and parsing (Go issue family behind CVE-2020-29509/29510/29511; the Mattermost `xml-roundtrip-validator` exists only to detect this).
- **Key confusion:** verifiers that trust a certificate embedded in the message (`KeyInfo`) instead of the configured IdP certificate.
- **Other XML hazards:** entity expansion and huge inputs (DoS), deflate bombs on the redirect binding, XSS through ACS URLs.

Track record of the Go candidates (public advisories):

| Library | Advisory | Severity | Fixed in |
|---------|----------|----------|----------|
| `github.com/crewjam/saml` | CVE-2020-27846: signature verification bypass via Go `encoding/xml` | Critical (9.8) | 0.4.3 |
| `github.com/crewjam/saml` | CVE-2022-41912: authentication bypass with multiple `Assertion` elements (verified one, read another) | Critical (9.8) | 0.4.9 |
| `github.com/crewjam/saml` | Unbounded `flate.NewReader` input on the redirect binding (DoS) | Moderate | 0.4.13 |
| `github.com/crewjam/saml` | ACS Location not validated per binding → XSS in the IdP context | Moderate | 0.4.14 |
| `github.com/russellhaering/goxmldsig` | CVE-2020-15216: signature validation bypass (attacker can modify a signed document) | Critical | 1.1.0 |
| `github.com/russellhaering/gosaml2` / goxmldsig | CVE-2020-29509 family: auth bypass via `encoding/xml` round-trip mutations | Critical | gosaml2 0.6.0 |
| `github.com/RobotsAndPencils/go-saml` | CVE-2023-48703: `xmlsec1` trusts embedded keys → self-signed assertions accepted | High (7.5) | none (archived) |

The libraries are maintained and the listed issues are fixed, but the pattern is structural: SAML puts a security-critical XML canonicalisation + signature engine on the attack surface of a jump host's login, and every few years another bypass is found.

## Dependency cost against Arch §10.2

| | OIDC (built in 04) | SAML via crewjam/saml |
|-|---------------------|-----------------------|
| Third-party Go modules | **0** (standard library: `net/http`, `crypto/rsa`, `crypto/ecdsa`, `encoding/json`) | `crewjam/saml` + `russellhaering/goxmldsig` + `beevik/etree` + `mattermost/xml-roundtrip-validator` + `jonboulle/clockwork`, and `golang-jwt/jwt` for its `samlsp` session middleware (which Airlock wouldn't use, but it is in the module graph) |
| Our own security-critical code | ~600 lines: JWS RS/ES verification, JWKS, claims, PKCE flow (unit-tested against a fake issuer) | XML DSig/C14N is not something to write ourselves; we would depend entirely on the library's correctness |
| Attack surface | JSON parsing of a back-channel token from a TLS endpoint; browser carries only `code` and `state` | XML parsing of an attacker-controlled document posted by the browser (HTTP-POST binding) |
| Operational | Discovery + JWKS rotation automatic | Metadata exchange, certificate rollover by hand or metadata URL, clock skew on `NotOnOrAfter` |

Arch §10.2 asks for the standard library first and a justification for every module. SAML fails that test today: there is no capability gap to justify ~6 modules and an XML signature engine on the login path.

Alternatives if SAML is ever unavoidable (an IdP that only speaks SAML):

1. **Broker:** run Keycloak (or the organisation's PingFederate) as an OIDC provider that federates the SAML IdP. Airlock stays OIDC-only; the XML risk lives in a component built for it. Fits Q39 (one external provider) unchanged.
2. **Library:** `crewjam/saml` (SP side only, pinned, `govulncheck` in CI), behind the existing `External` interface as a third `begin_web_login/complete_web_login` provider. Estimated effort: 1 work item including mockups for the SSO button (same layout as OIDC), metadata config, E2E with Keycloak as SAML IdP.

## Recommendation

**Drop SAML from the roadmap; do not implement it.** Keep it as a backlog note with the broker alternative: "If an IdP only speaks SAML, federate it through an OIDC broker (Keycloak/PingFederate) instead of adding SAML to Airlock." Revisit only if a concrete customer IdP can't do OIDC and no broker is acceptable; then use option 2 with a security review of the pinned library version.

Consequences if the human accepts:

- `docs/roadmap/B-auth-providers.md`: B6 outcome = dropped (broker route).
- `docs/03-architecture.md` §10.2: the SAML row becomes "Not planned: OIDC covers PingFederate and Entra ID; SAML-only IdPs go through an OIDC broker".
- `docs/04-open-questions.md` backlog: "SAML-only IdPs: OIDC broker" (no new open question).

The docs were updated in work item 04 with this recommendation marked as **pending the human's confirmation**.

## Sources

- Public advisories for `crewjam/saml`, `russellhaering/goxmldsig`/`gosaml2` and `RobotsAndPencils/go-saml` (GitHub Security Advisories / NVD; summarised in R. Haering's SAML vulnerability research gist, 2026).
- OpenID Connect Core 1.0 §3.1 (code flow, `prompt`, `max_age`, `auth_time`), RFC 7636 (PKCE); SAML 2.0 Core (`ForceAuthn`, `AuthnInstant`).
- Microsoft identity platform documentation (OIDC recommended for new web applications); PingFederate administrator documentation (OpenID Provider and SAML IdP roles).
