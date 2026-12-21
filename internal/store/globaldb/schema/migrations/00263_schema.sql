-- +goose Up
ALTER TABLE vault_browser_policies RENAME TO legacy_browser_policies;
DROP INDEX idx_vault_browser_policies_ref;
DROP INDEX idx_vault_browser_policies_workspace;

CREATE TABLE vault_browser_policies (
  profile_id TEXT NOT NULL,
  ref TEXT NOT NULL REFERENCES vault_secrets(ref) ON DELETE CASCADE,
  allowed_origins_json TEXT NOT NULL CHECK (json_valid(allowed_origins_json)),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, ref)
);

CREATE INDEX idx_vault_browser_policies_ref ON vault_browser_policies (ref);

WITH origins AS (
  SELECT DISTINCT p.profile_id, p.ref, o.value AS origin
  FROM legacy_browser_policies p,
       json_each(CASE WHEN json_type(p.allowed_origins_json) = 'array'
                 THEN p.allowed_origins_json ELSE '[]' END) o
  WHERE o.type = 'text'
), owners AS (
  SELECT profile_id, ref, min(created_at) AS first_seen, max(updated_at) AS last_seen
  FROM legacy_browser_policies GROUP BY profile_id, ref
)
INSERT INTO vault_browser_policies (profile_id, ref, allowed_origins_json, created_at, updated_at)
SELECT p.profile_id, p.ref,
       (SELECT json_group_array(origin ORDER BY origin) FROM origins o
        WHERE o.profile_id = p.profile_id AND o.ref = p.ref),
       first_seen, last_seen
FROM owners p;
DROP TABLE legacy_browser_policies;

CREATE TABLE browser_profiles (
	profile_id TEXT NOT NULL,
	id TEXT NOT NULL,
	name TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('persistent')),
	partition_hash TEXT NOT NULL,
	profile_gen INTEGER NOT NULL DEFAULT 1,
	cookie_sync_blob BLOB,
	cookie_synced_at INTEGER,
	requested_runtime TEXT NOT NULL DEFAULT '',
	runtime_switched_at INTEGER NOT NULL DEFAULT 0,
	cleared_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (profile_id, id)
);

-- +goose StatementBegin
CREATE TRIGGER browser_profiles_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_profiles
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd

CREATE TABLE browser_recent_urls (
	profile_id TEXT NOT NULL,
	url TEXT NOT NULL,
	title TEXT NOT NULL,
	browser_profile TEXT NOT NULL,
	visited_at INTEGER NOT NULL,
	PRIMARY KEY (profile_id, url)
);

-- +goose StatementBegin
CREATE TRIGGER browser_recent_urls_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_recent_urls
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER browser_recent_urls_limit
AFTER INSERT ON browser_recent_urls
BEGIN
	DELETE FROM browser_recent_urls WHERE profile_id = NEW.profile_id AND url IN (
		SELECT url FROM browser_recent_urls WHERE profile_id = NEW.profile_id
		ORDER BY visited_at DESC, url LIMIT -1 OFFSET 32
	);
END;
-- +goose StatementEnd

CREATE TABLE browser_profile_resets (
  profile_id TEXT NOT NULL,
  storage_id TEXT NOT NULL,
  completed_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, storage_id)
);

CREATE TABLE pending_headless_profile_purges (
  profile_id TEXT NOT NULL,
  id TEXT NOT NULL,
  PRIMARY KEY (profile_id, id)
);

CREATE TABLE browser_profile_retirements (
  profile_id TEXT NOT NULL,
  id TEXT NOT NULL,
  retired_at INTEGER NOT NULL,
  last_generation INTEGER NOT NULL,
  PRIMARY KEY (profile_id, id)
);
