-- Stage B (v2), work item 05: provisioning (B7 auto-provisioning + SCIM, B8 directory sync, B9 RP logout).

-- SCIM link (RFC 7643 "id" and "externalId") of an account; NULL when the IdP doesn't manage it.
ALTER TABLE users ADD COLUMN scim_id TEXT UNIQUE;
ALTER TABLE users ADD COLUMN external_id TEXT NOT NULL DEFAULT '';
-- userName as the IdP sent it (e.g. a UPN), echoed back so the IdP's matching keeps working when the username
-- mapping strips a domain.
ALTER TABLE users ADD COLUMN scim_username TEXT NOT NULL DEFAULT '';
-- Who disabled the account: admin | scim | directory (NULL when enabled or disabled through the config file).
-- SCIM and the directory sync only re-enable accounts they disabled themselves.
ALTER TABLE users ADD COLUMN disabled_by TEXT;
-- Set by a SCIM DELETE (soft delete): the account stays disabled until an admin deletes it (home kept).
ALTER TABLE users ADD COLUMN deprovisioned_at TIMESTAMPTZ;
-- TRUE while the roles are set by the SCIM group → roles mapping (locked in the admin UI).
ALTER TABLE users ADD COLUMN roles_from_scim BOOLEAN NOT NULL DEFAULT FALSE;

-- SCIM groups pushed by the IdP; mapped to Airlock roles by the scim.group_roles setting.
CREATE TABLE scim_groups (
  id           TEXT PRIMARY KEY DEFAULT gen_random_uuid()::text,
  display_name TEXT NOT NULL,
  external_id  TEXT NOT NULL DEFAULT '',
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX scim_groups_name_idx ON scim_groups (lower(display_name));

CREATE TABLE scim_group_members (
  group_id TEXT NOT NULL REFERENCES scim_groups(id) ON DELETE CASCADE,
  user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (group_id, user_id)
);
CREATE INDEX scim_group_members_user_idx ON scim_group_members (user_id);

-- OIDC RP-initiated logout: the raw ID token of the sign-in, sent as id_token_hint (Core DB only).
ALTER TABLE web_sessions ADD COLUMN id_token_hint TEXT NOT NULL DEFAULT '';

-- LDAP directory sync runs for the admin view (the reconciler keeps the last 50).
CREATE TABLE ldap_sync_runs (
  id          BIGSERIAL PRIMARY KEY,
  started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  millis      INTEGER NOT NULL DEFAULT 0,
  result      TEXT NOT NULL,              -- ok | error | guard
  checked     INTEGER NOT NULL DEFAULT 0,
  disabled    INTEGER NOT NULL DEFAULT 0,
  reenabled   INTEGER NOT NULL DEFAULT 0,
  detail      TEXT NOT NULL DEFAULT ''
);
