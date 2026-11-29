-- Stage C (work item 06): named registries; an image is a registry key + path (C1, C2).
-- v1 was never released (H6): old catalogue rows are dropped and the config file re-creates its images.

CREATE TABLE registries (
  key           TEXT PRIMARY KEY,
  url           TEXT NOT NULL,                       -- [http://]host[:port][/feed/path], canonical form
  auth          TEXT NOT NULL DEFAULT 'anonymous',   -- anonymous | basic | token
  username      TEXT NOT NULL DEFAULT '',
  password_file TEXT NOT NULL DEFAULT '',            -- config registries: secret file read by the Core per use
  secret_enc    BYTEA,                               -- UI registries: password/token, AES-256-GCM (Q42)
  secret_key_id TEXT NOT NULL DEFAULT '',            -- id of the key that sealed secret_enc
  ca_file       TEXT NOT NULL DEFAULT '',            -- config registries: extra CA (PEM file)
  ca_pem        TEXT NOT NULL DEFAULT '',            -- UI registries: extra CA (PEM, public data)
  catalog       BOOLEAN NOT NULL DEFAULT TRUE,       -- _catalog API for path suggestions
  allow_custom  BOOLEAN NOT NULL DEFAULT TRUE,       -- image:custom paths may use this registry
  managed_by    TEXT NOT NULL DEFAULT 'ui',          -- config | ui
  status        TEXT NOT NULL DEFAULT '',            -- last check: ok or an error kind (auth_failed, key_missing, …)
  status_detail TEXT NOT NULL DEFAULT '',
  checked_at    TIMESTAMPTZ,
  test_log      TEXT NOT NULL DEFAULT '',            -- last "Test connection" log (never contains secrets)
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

DELETE FROM images;
ALTER TABLE images DROP COLUMN repository;
ALTER TABLE images ADD COLUMN registry TEXT NOT NULL REFERENCES registries(key) ON UPDATE CASCADE;
ALTER TABLE images ADD COLUMN path TEXT NOT NULL;
CREATE INDEX images_registry_path ON images (registry, path);

-- The registry key + path a session pulls from (start, recreate). sessions.repository stays the full reference.
ALTER TABLE sessions ADD COLUMN registry TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN path TEXT NOT NULL DEFAULT '';
-- TRUE when started from a custom path (image:custom) rather than a catalogue image. A catalogue session follows its
-- image when an admin moves it to another registry (mirror) and is recreated from the new location.
ALTER TABLE sessions ADD COLUMN custom BOOLEAN NOT NULL DEFAULT FALSE;
