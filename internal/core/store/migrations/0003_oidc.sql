-- Stage B (v2), work item 04: OIDC authorization flows (B3). One row per pending sign-in or step-up; consumed
-- (deleted) by the callback, so a state can be used once. Secrets are stored as hashes.
CREATE TABLE oidc_flows (
  state_hash   TEXT PRIMARY KEY,
  binding_hash TEXT NOT NULL,
  nonce        TEXT NOT NULL,
  verifier     TEXT NOT NULL,
  purpose      TEXT NOT NULL,            -- login | stepup
  web_token    TEXT NOT NULL DEFAULT '', -- hashed web session token (step-up)
  return_to    TEXT NOT NULL DEFAULT '',
  created_at   TIMESTAMPTZ NOT NULL,
  expires_at   TIMESTAMPTZ NOT NULL
);
CREATE INDEX oidc_flows_expires_idx ON oidc_flows (expires_at);
