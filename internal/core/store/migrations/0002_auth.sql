-- Stage B (v2): external auth providers and access requests (roadmap B1, B2, B4; Q37, Q39).

-- E-mail address from the directory or IdP (empty for most local accounts).
ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '';

-- Access requests (Q37). One open (pending) request per (provider, username); history is kept.
CREATE TABLE access_requests (
  id            BIGSERIAL PRIMARY KEY,
  provider      TEXT NOT NULL,
  username      TEXT NOT NULL,
  display_name  TEXT NOT NULL DEFAULT '',
  email         TEXT NOT NULL DEFAULT '',
  reason        TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL DEFAULT 'pending',   -- pending | approved | rejected | expired
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at    TIMESTAMPTZ NOT NULL,
  decided_at    TIMESTAMPTZ,
  decided_by    TEXT NOT NULL DEFAULT '',
  decision_note TEXT NOT NULL DEFAULT '',
  roles         TEXT[] NOT NULL DEFAULT '{}'
);
CREATE UNIQUE INDEX access_requests_open_idx ON access_requests (provider, username) WHERE status = 'pending';
CREATE INDEX access_requests_who_idx ON access_requests (provider, username, created_at DESC);
CREATE INDEX access_requests_status_idx ON access_requests (status, created_at DESC);

-- Limited web sessions for people who authenticated with the external provider but have no account yet.
-- They can only read and submit their own access request and sign out; they never resolve to a user.
CREATE TABLE request_sessions (
  token_hash   TEXT PRIMARY KEY,
  provider     TEXT NOT NULL,
  username     TEXT NOT NULL,
  display_name TEXT NOT NULL DEFAULT '',
  email        TEXT NOT NULL DEFAULT '',
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at   TIMESTAMPTZ NOT NULL,
  ip           TEXT NOT NULL DEFAULT '',
  client       TEXT NOT NULL DEFAULT ''
);
