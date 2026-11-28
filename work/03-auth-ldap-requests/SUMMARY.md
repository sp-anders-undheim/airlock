# 03-auth-ldap-requests — the short version

> For the human. Short, bullets, a bit of fun. Full detail: [HANDOVER.md](HANDOVER.md).

## What happened
- Airlock now speaks **Active Directory**. Directory people log in on the **web and over SSH with their AD password**. Your local `admin` stays local: nobody in AD can "become" it, not even a user literally called `admin` (we tested; it's in the audit log as `auth.provider_mismatch`).
- **Access requests** are real: unknown-but-authenticated people get *You don't have access to Airlock yet* → **Request access**. Admins get a badge, a tab, Approve (pick roles) or Reject (with a note). Requests expire after 30 days; a rejected person can try again after 7.
- **SSH speaks human now** (one line, before *Permission denied*): `Airlock: you don't have access yet. Request it at http://localhost:8080`, *waiting for an admin*, *was rejected*, *this account is disabled*, *can't reach Active Directory*. Wrong passwords still get nothing, so no username fishing.
- **Admin pages:** provider column (*Local* / *Active Directory*), amber "N access requests waiting" banner, *Add user* can pre-create AD users (no password field, *Reset password* greyed out), and *Login & keys* shows the directory settings (secret **file paths** only) with a live *● reachable · 6 ms*.
- **A pretend AD for your laptop:** `make up-ldap` adds a Samba AD DC (realm `CORP.AIRLOCK.TEST`, LDAPS with its own CA) behind the `auth-sim` profile. The default stack stays as light as before.
- **E2E:** `make e2e` notices LDAP mode and runs 7 extra checks, including "unplug the directory, local admin still gets in".

## What it looks like
```mermaid
sequenceDiagram
  actor P as carol.jensen
  participant W as Web / SSH
  participant C as Core
  participant AD as Active Directory
  P->>W: username + AD password
  W->>C: check
  C->>AD: service bind → search → bind as Carol
  AD-->>C: ✓ (Carol Jensen, mail)
  C-->>W: no Airlock account → request page (web) / "request it at …" (SSH)
  P->>W: Request access ("Oracle migration")
  Note over C: admin: Approve… roles=user → account created
  P->>W: log in again → home, sessions, the works
```

## Things you should know
- ⚠️ **New dependency (approved in Q35):** `go-ldap/ldap/v3` plus `asn1-ber`, `go-ntlmssp`, `google/uuid`. Core only; a test makes sure the gateways can't import them.
- ⚠️ **Usernames may now contain dots** (`carol.jensen`) and logins are **case-insensitive** (`Admin` = `admin`). Needed for AD names.
- ⚠️ **Audit rename:** creating a user in the admin UI now logs `user.created` (was `admin.user.created`), same name as approvals and config users.
- 🐛 **Fixed an old bug:** *Sign out* in a real browser never worked (the strict referrer policy made browsers send `Origin: null` and `/logout` said "forbidden"). Nobody noticed, which says something about how often we sign out.
- **Keycloak moved to the OIDC item (04)**, because nothing here uses it yet.
- The `auth` section of the config is read at start-up only (it points at secret files). Change it, restart the Core.

## Try it
```bash
make up-ldap        # first time ~1 min extra for the domain
make creds          # AD users' password is the last line
# web: dave.olsen (needs an account: Admin › Users & roles › Add user › Active Directory)
#      carol.jensen (no account → request access), mallory (disabled in AD)
make up             # back to local accounts only
```

## Things you need to decide / look at
- ⚠️ **Disabling someone in AD doesn't stop their SSH *key* logins.** Keys live in Airlock and never ask the directory (that's the Q27 design); to cut someone off, disable them in Airlock too. If that's not OK, the fix is a periodic directory sync that disables Airlock accounts whose AD entry is disabled or gone. Say the word and it goes on the backlog.
- The Tester passed everything (unit, 12/12 default, 19/19 three times in LDAP mode) and found 4 minor things; 3 are fixed, the 4th is "some icons look different from the mockup", which the mockup told us to expect. Have a look at the request page and *Access requests* (README › LDAP mode) and tell me if the unmocked bits (the *approved* state, the read-only Rejected/Expired/Approved tabs) look right.

## What's next
- Work item **04**: OIDC (Entra ID / Keycloak), the popup step-up before adding SSH keys, Keycloak in `auth-sim`, and the SAML research note.
