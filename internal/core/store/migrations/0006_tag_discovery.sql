-- Stage C3/C4 (work item 07): tag discovery, rules (Q40/Q41), detected metadata with overrides, EOL cleanup.
-- v1 was never released (H6): no data migration; run `make reset` after pulling.

-- Tag state replaces the approved flag.
ALTER TABLE image_tags DROP COLUMN approved;
ALTER TABLE image_tags ADD COLUMN state TEXT NOT NULL DEFAULT 'approved';      -- approved | discovered | ignored
ALTER TABLE image_tags ADD COLUMN source TEXT NOT NULL DEFAULT 'admin';        -- how it got its state: config | admin | rule | tracked | discovery
ALTER TABLE image_tags ADD COLUMN source_detail TEXT NOT NULL DEFAULT '';      -- rule pattern, admin username, …
ALTER TABLE image_tags ADD COLUMN state_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE image_tags ADD COLUMN deprecated_source TEXT NOT NULL DEFAULT '';  -- '' | config | admin | rule (admin also for an explicit undeprecate)
ALTER TABLE image_tags ADD COLUMN deprecated_detail TEXT NOT NULL DEFAULT '';  -- e.g. "keep newest 4", admin username
ALTER TABLE image_tags ADD COLUMN deprecated_at TIMESTAMPTZ;
ALTER TABLE image_tags ADD COLUMN created_at TIMESTAMPTZ;                      -- image config "created" of the current digest
ALTER TABLE image_tags ADD COLUMN first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE image_tags ADD COLUMN moved_at TIMESTAMPTZ;                        -- when Airlock first saw the current digest
ALTER TABLE image_tags ADD COLUMN labels JSONB NOT NULL DEFAULT '{}';          -- contract labels of the current digest
ALTER TABLE image_tags ADD COLUMN eol_reached_at TIMESTAMPTZ;                  -- set once (image.tag_eol)
ALTER TABLE image_tags ADD COLUMN local_removed_at TIMESTAMPTZ;                -- EOL cleanup done
CREATE INDEX image_tags_state_idx ON image_tags (state);
-- published_at (0001) is the push time used for "newest": created when plausible, else first seen (decision D2).

-- Effective metadata stays in description/tools plus the new columns; detected values and overrides are kept apart.
ALTER TABLE images ADD COLUMN group_name TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN version TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN docs_url TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN detected JSONB NOT NULL DEFAULT '{}';            -- catalogue.Detected
ALTER TABLE images ADD COLUMN overrides JSONB NOT NULL DEFAULT '{}';           -- catalogue.Overrides: a present field sticks
ALTER TABLE images ADD COLUMN detected_from TEXT NOT NULL DEFAULT '';          -- tag the labels were read from
ALTER TABLE images ADD COLUMN detected_at TIMESTAMPTZ;
ALTER TABLE images ADD COLUMN detect_error TEXT NOT NULL DEFAULT '';
ALTER TABLE images ADD COLUMN rules JSONB;                                     -- catalogue.Rules; NULL = no rules (manual image)
ALTER TABLE images ADD COLUMN checked_at TIMESTAMPTZ;                          -- last discovery run
ALTER TABLE images ADD COLUMN check_error TEXT NOT NULL DEFAULT '';            -- error kind of the last run ('' = ok)
ALTER TABLE images ADD COLUMN registry_tags INTEGER NOT NULL DEFAULT 0;        -- tags in the registry at the last run
ALTER TABLE images ADD COLUMN created_by TEXT NOT NULL DEFAULT '';

CREATE TABLE registry_rule_defaults (
  registry   TEXT PRIMARY KEY REFERENCES registries(key) ON UPDATE CASCADE ON DELETE CASCADE,
  rules      JSONB NOT NULL,
  managed_by TEXT NOT NULL DEFAULT 'ui',                                       -- config (registry.registries[].rule_defaults) | ui
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
