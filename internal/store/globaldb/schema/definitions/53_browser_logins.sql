-- One import source per CompozyOS profile. The codes are fixed and never contain a site or an account.
-- chosen_sites is the choice of the operator. A lost key and a clear keep it, because the site rows can end.
CREATE TABLE browser_login_imports (
  profile_id TEXT NOT NULL PRIMARY KEY,
  source TEXT NOT NULL DEFAULT '',
  source_profile TEXT NOT NULL DEFAULT '',
  source_profile_name TEXT NOT NULL DEFAULT '',
  all_sites INTEGER NOT NULL DEFAULT 0 CHECK (all_sites IN (0, 1)),
  chosen_sites TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(chosen_sites)),
  keep_in_sync INTEGER NOT NULL DEFAULT 0 CHECK (keep_in_sync IN (0, 1)),
  state TEXT NOT NULL DEFAULT 'none' CHECK (state IN ('none', 'imported', 'active', 'paused')),
  paused_reason TEXT NOT NULL DEFAULT '' CHECK (paused_reason IN (
    '', 'key_access', 'key_locked', 'key_lost', 'protection_missing',
    'source_missing', 'format_unknown', 'file_access'
  )),
  last_error_code TEXT NOT NULL DEFAULT '',
  kept_count INTEGER NOT NULL DEFAULT 0 CHECK (kept_count >= 0),
  offer_dismissed_at INTEGER NOT NULL DEFAULT 0,
  last_synced_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

-- The status names who wrote the login in the jar. The Agents browser profile has no desktop jar.
CREATE TABLE browser_login_import_sites (
  profile_id TEXT NOT NULL,
  browser_profile TEXT NOT NULL,
  runtime TEXT NOT NULL CHECK (runtime IN ('desktop', 'headless')),
  site TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('waiting', 'applying', 'imported', 'kept', 'excluded', 'removing')),
  replace INTEGER NOT NULL DEFAULT 0 CHECK (replace IN (0, 1)),
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, browser_profile, runtime, site),
  CHECK (browser_profile <> 'compozy_agents' OR runtime = 'headless')
);

CREATE TRIGGER browser_login_import_sites_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_login_import_sites
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

-- The Keychain record key seals each row. The associated data binds the owner, the site and the revision.
-- source_profile is the Chrome profile of the fingerprint. A sync never mixes the cookies of two of them.
CREATE TABLE browser_login_records (
  profile_id TEXT NOT NULL,
  browser_profile TEXT NOT NULL,
  site TEXT NOT NULL,
  sealed BLOB NOT NULL,
  revision TEXT NOT NULL CHECK (revision <> ''),
  fingerprint BLOB NOT NULL,
  source_profile TEXT NOT NULL DEFAULT '',
  profile_gen INTEGER NOT NULL CHECK (profile_gen > 0),
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (profile_id, browser_profile, site)
);

CREATE TRIGGER browser_login_records_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_login_records
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
