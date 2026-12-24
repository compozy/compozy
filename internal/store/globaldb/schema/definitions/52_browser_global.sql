CREATE TABLE vault_browser_policies (
  profile_id TEXT NOT NULL,
  ref TEXT NOT NULL REFERENCES vault_secrets(ref) ON DELETE CASCADE,
  allowed_origins_json TEXT NOT NULL CHECK (json_valid(allowed_origins_json)),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, ref)
);

CREATE INDEX idx_vault_browser_policies_ref ON vault_browser_policies (ref);

-- A pending purge must survive removal of its workspace.
CREATE TABLE pending_desktop_partition_purges (
  purge_id TEXT PRIMARY KEY,
  partition TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  workspace_id TEXT NOT NULL,
  profile_gen INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('staged','pending','acknowledged')) DEFAULT 'staged',
  requested_at INTEGER NOT NULL,
  acknowledged_at INTEGER
);

CREATE INDEX idx_desktop_partition_purges_status
  ON pending_desktop_partition_purges (status, requested_at, purge_id);
CREATE INDEX idx_desktop_partition_purges_partition
  ON pending_desktop_partition_purges (partition) WHERE status = 'pending';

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

CREATE TRIGGER browser_profiles_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_profiles
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

CREATE TABLE browser_recent_urls (
	profile_id TEXT NOT NULL,
	url TEXT NOT NULL,
	title TEXT NOT NULL,
	browser_profile TEXT NOT NULL,
	visited_at INTEGER NOT NULL,
	PRIMARY KEY (profile_id, url)
);

CREATE TRIGGER browser_recent_urls_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_recent_urls
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

CREATE TRIGGER browser_recent_urls_limit
AFTER INSERT ON browser_recent_urls
BEGIN
	DELETE FROM browser_recent_urls WHERE profile_id = NEW.profile_id AND url IN (
		SELECT url FROM browser_recent_urls WHERE profile_id = NEW.profile_id
		ORDER BY visited_at DESC, url LIMIT -1 OFFSET 32
	);
END;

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

CREATE TABLE browser_certificate_trusts (
  profile_id TEXT NOT NULL,
  browser_profile TEXT NOT NULL,
  origin TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  error_code TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, browser_profile, origin, fingerprint, error_code),
  FOREIGN KEY (profile_id, browser_profile) REFERENCES browser_profiles(profile_id, id) ON DELETE CASCADE
);

CREATE TRIGGER browser_certificate_trusts_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_certificate_trusts
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
