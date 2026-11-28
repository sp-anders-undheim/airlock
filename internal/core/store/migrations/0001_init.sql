-- Airlock v1 schema. Applied by the Core's own migration runner (internal/core/store).

CREATE SEQUENCE user_uid_seq START 10001;

CREATE TABLE users (
  id            BIGSERIAL PRIMARY KEY,
  username      TEXT NOT NULL UNIQUE,
  display_name  TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL DEFAULT '',
  roles         TEXT[] NOT NULL DEFAULT '{}',
  disabled      BOOLEAN NOT NULL DEFAULT FALSE,
  provider      TEXT NOT NULL DEFAULT 'static',
  managed_by    TEXT NOT NULL DEFAULT 'ui',
  uid           INTEGER NOT NULL UNIQUE DEFAULT nextval('user_uid_seq'),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_login_at TIMESTAMPTZ
);

CREATE TABLE roles (
  name        TEXT PRIMARY KEY,
  description TEXT NOT NULL DEFAULT '',
  permissions TEXT[] NOT NULL DEFAULT '{}',
  managed_by  TEXT NOT NULL DEFAULT 'ui'
);

-- Keys defined for config-file users. Used for login only, never listed to the user (Arch §3.1).
CREATE TABLE bootstrap_keys (
  user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  fingerprint TEXT NOT NULL,
  public_key  TEXT NOT NULL,
  PRIMARY KEY (user_id, fingerprint)
);

CREATE TABLE ssh_keys (
  id           BIGSERIAL PRIMARY KEY,
  user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  title        TEXT NOT NULL,
  type         TEXT NOT NULL,
  bits         INTEGER NOT NULL,
  public_key   TEXT NOT NULL,
  fingerprint  TEXT NOT NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_used_at TIMESTAMPTZ,
  last_used_ip TEXT NOT NULL DEFAULT '',
  UNIQUE (user_id, fingerprint)
);

CREATE TABLE images (
  id          BIGSERIAL PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  repository  TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  tools       TEXT[] NOT NULL DEFAULT '{}',
  roles       TEXT[] NOT NULL DEFAULT '{}',
  approved    BOOLEAN NOT NULL DEFAULT TRUE,
  managed_by  TEXT NOT NULL DEFAULT 'ui',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE image_tags (
  id           BIGSERIAL PRIMARY KEY,
  image_id     BIGINT NOT NULL REFERENCES images(id) ON DELETE CASCADE,
  tag          TEXT NOT NULL,
  position     INTEGER NOT NULL DEFAULT 0,
  approved     BOOLEAN NOT NULL DEFAULT TRUE,
  deprecated   BOOLEAN NOT NULL DEFAULT FALSE,
  eol          DATE,
  digest       TEXT NOT NULL DEFAULT '',
  version      TEXT NOT NULL DEFAULT '',
  published_at TIMESTAMPTZ,
  checked_at   TIMESTAMPTZ,
  UNIQUE (image_id, tag)
);

CREATE TABLE favourites (
  user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  image_name TEXT NOT NULL,
  PRIMARY KEY (user_id, image_name)
);

CREATE TABLE volumes (
  id          BIGSERIAL PRIMARY KEY,
  user_id     BIGINT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
  name        TEXT NOT NULL UNIQUE,
  pool        TEXT NOT NULL,
  kind        TEXT NOT NULL DEFAULT 'home',
  prepared    BOOLEAN NOT NULL DEFAULT FALSE,
  used_bytes  BIGINT NOT NULL DEFAULT 0,
  measured_at TIMESTAMPTZ,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
  id             BIGSERIAL PRIMARY KEY,
  user_id        BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  number         INTEGER NOT NULL,
  name           TEXT NOT NULL DEFAULT '',
  image          TEXT NOT NULL,
  tag            TEXT NOT NULL,
  repository     TEXT NOT NULL,
  digest         TEXT NOT NULL DEFAULT '',
  version        TEXT NOT NULL DEFAULT '',
  state          TEXT NOT NULL,
  generation     INTEGER NOT NULL DEFAULT 0,
  container_id   TEXT NOT NULL DEFAULT '',
  cpus           DOUBLE PRECISION NOT NULL DEFAULT 1,
  memory_mib     INTEGER NOT NULL DEFAULT 2048,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  started_at     TIMESTAMPTZ,
  ended_at       TIMESTAMPTZ,
  ended_reason   TEXT NOT NULL DEFAULT '',
  ended_detail   TEXT NOT NULL DEFAULT '',
  notice_pending BOOLEAN NOT NULL DEFAULT FALSE,
  attached       BOOLEAN NOT NULL DEFAULT FALSE,
  attach_id      TEXT NOT NULL DEFAULT '',
  attach_channel TEXT NOT NULL DEFAULT '',
  attach_client  TEXT NOT NULL DEFAULT '',
  attach_ip      TEXT NOT NULL DEFAULT '',
  attached_at    TIMESTAMPTZ,
  detached_at    TIMESTAMPTZ,
  last_used_at   TIMESTAMPTZ,
  steps          JSONB NOT NULL DEFAULT '[]',
  error          TEXT NOT NULL DEFAULT '',
  error_ref      TEXT NOT NULL DEFAULT '',
  newer_digest   TEXT NOT NULL DEFAULT '',
  newer_version  TEXT NOT NULL DEFAULT '',
  newer_created  TIMESTAMPTZ,
  UNIQUE (user_id, number)
);
CREATE INDEX sessions_state_idx ON sessions (state);

CREATE TABLE prefs (
  user_id     BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  theme       TEXT NOT NULL DEFAULT 'default',
  accent      TEXT NOT NULL DEFAULT 'rich',
  prefix      TEXT NOT NULL DEFAULT 'C-g',
  palette_key TEXT NOT NULL DEFAULT 'ctrl+shift+space',
  font_size   INTEGER NOT NULL DEFAULT 14,
  motd_seen   TEXT NOT NULL DEFAULT ''
);

-- Settings precedence (Arch §9.1): effective = config_value ?? ui_value ?? built-in default.
-- ui_value is "shadowed" while config_value is set.
CREATE TABLE settings (
  key          TEXT PRIMARY KEY,
  ui_value     JSONB,
  config_value JSONB,
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_by   TEXT NOT NULL DEFAULT ''
);

CREATE TABLE web_sessions (
  token_hash   TEXT PRIMARY KEY,
  user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at   TIMESTAMPTZ NOT NULL,
  fresh_until  TIMESTAMPTZ,
  ip           TEXT NOT NULL DEFAULT '',
  client       TEXT NOT NULL DEFAULT ''
);

CREATE TABLE audit_events (
  id         BIGSERIAL PRIMARY KEY,
  ts         TIMESTAMPTZ NOT NULL DEFAULT now(),
  type       TEXT NOT NULL,
  username   TEXT NOT NULL DEFAULT '',
  channel    TEXT NOT NULL DEFAULT '',
  ip         TEXT NOT NULL DEFAULT '',
  request_id TEXT NOT NULL DEFAULT '',
  data       JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_events_ts_idx ON audit_events (ts);
CREATE INDEX audit_events_type_ts_idx ON audit_events (type, ts);
