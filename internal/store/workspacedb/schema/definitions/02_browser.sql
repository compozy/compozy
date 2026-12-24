CREATE TABLE browser_profiles (
	profile_id TEXT NOT NULL,
	id TEXT NOT NULL,
	name TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('persistent')),
	partition_hash TEXT NOT NULL,
	profile_gen INTEGER NOT NULL DEFAULT 1,
	cookie_sync_blob BLOB,
	cookie_synced_at INTEGER,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (profile_id, id)
);

CREATE TRIGGER browser_profiles_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_profiles
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

CREATE TABLE browser_tabs (
	id TEXT PRIMARY KEY,
	profile_id TEXT NOT NULL,
	browser_profile TEXT NOT NULL,
	creator_kind TEXT NOT NULL,
	creator_id TEXT NOT NULL,
	owner_session_id TEXT NOT NULL DEFAULT '',
	owner_loop_run_id TEXT NOT NULL DEFAULT '',
	autonomous INTEGER NOT NULL DEFAULT 0,
	vault_tainted INTEGER NOT NULL DEFAULT 0,
	tainted_secret_refs_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tainted_secret_refs_json)),
	last_url TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	viewport_json TEXT NOT NULL,
	zoom REAL NOT NULL DEFAULT 1.0,
	color_scheme TEXT NOT NULL DEFAULT 'system',
	opener_tab_id TEXT,
	closed_at INTEGER,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	background INTEGER,
	last_url_failed INTEGER,
	requested_runtime TEXT,
	anchor_session_id TEXT NOT NULL DEFAULT '',
	home_session_id TEXT,
	position INTEGER NOT NULL DEFAULT 0,
	pinned INTEGER NOT NULL DEFAULT 0,
	muted INTEGER NOT NULL DEFAULT 0,
	favicon_url TEXT NOT NULL DEFAULT '',
	shelved_at INTEGER,
	close_reason TEXT NOT NULL DEFAULT '',
	revision INTEGER NOT NULL DEFAULT 1,
	life INTEGER NOT NULL DEFAULT 1,
	position_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(position_json))
);

CREATE INDEX idx_browser_tabs_home
	ON browser_tabs (profile_id, home_session_id, closed_at, position);
CREATE INDEX idx_browser_tabs_profile_open
	ON browser_tabs (profile_id, closed_at, updated_at DESC);
CREATE INDEX idx_browser_tabs_loop_run
	ON browser_tabs (owner_loop_run_id) WHERE owner_loop_run_id != '' AND closed_at IS NULL;

CREATE TRIGGER browser_tabs_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_tabs
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

CREATE TABLE browser_tab_groups (
	profile_id TEXT NOT NULL,
	home_session_id TEXT NOT NULL,
	creator_key TEXT NOT NULL,
	color INTEGER NOT NULL,
	seq INTEGER NOT NULL,
	PRIMARY KEY (profile_id, home_session_id, creator_key)
);

CREATE TRIGGER browser_tab_groups_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_tab_groups
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

CREATE TABLE browser_artifacts (
	id TEXT PRIMARY KEY,
	tab_id TEXT,
	profile_id TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('screenshot','download','annotation')),
	filename TEXT NOT NULL,
	mime_type TEXT NOT NULL,
	digest TEXT NOT NULL,
	path TEXT NOT NULL,
	bytes INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	dismissed_at INTEGER
);

CREATE INDEX idx_browser_artifacts_profile
	ON browser_artifacts (profile_id, created_at DESC);
CREATE INDEX idx_browser_artifacts_expires
	ON browser_artifacts (expires_at, id);

CREATE TRIGGER browser_artifacts_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_artifacts
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

CREATE TABLE browser_journal_entries (
	id TEXT PRIMARY KEY,
	tab_id TEXT NOT NULL,
	profile_id TEXT NOT NULL,
	actor_kind TEXT NOT NULL,
	actor_id TEXT NOT NULL,
	session_id TEXT,
	loop_run_id TEXT,
	kind TEXT NOT NULL,
	url TEXT NOT NULL,
	summary TEXT NOT NULL,
	detail_json TEXT,
	artifact_id TEXT REFERENCES browser_artifacts(id) ON DELETE SET NULL,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	tab_title TEXT,
	actor_label TEXT,
	outcome TEXT,
	error_code TEXT
);

CREATE INDEX idx_browser_journal_tab_time
	ON browser_journal_entries (profile_id, tab_id, created_at DESC, id DESC);
CREATE INDEX idx_browser_journal_session
	ON browser_journal_entries (profile_id, session_id, created_at DESC);
CREATE INDEX idx_browser_journal_created
	ON browser_journal_entries (created_at, id);

CREATE TRIGGER browser_journal_entries_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_journal_entries
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;

CREATE TABLE browser_recent_urls (
	profile_id TEXT NOT NULL,
	url TEXT NOT NULL,
	title TEXT NOT NULL,
	favicon_url TEXT,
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

CREATE TABLE browser_login_requests (
	id TEXT PRIMARY KEY,
	tab_id TEXT NOT NULL,
	profile_id TEXT NOT NULL,
	requester_actor_kind TEXT NOT NULL,
	requester_actor_id TEXT NOT NULL,
	session_id TEXT,
	reason TEXT NOT NULL,
	expected_url_pattern TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL CHECK (status IN ('pending','completed','canceled','timed_out','tab_closed','interrupted')),
	delivery_mode TEXT NOT NULL CHECK (delivery_mode IN ('inline','wake')),
	delivery_state TEXT NOT NULL DEFAULT 'pending' CHECK (delivery_state IN ('pending','delivered','acknowledged')),
	created_at INTEGER NOT NULL,
	deadline_at INTEGER NOT NULL,
	resolved_at INTEGER,
	resolved_by_actor_id TEXT,
	close_reason TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX idx_browser_login_one_pending
	ON browser_login_requests (profile_id, tab_id) WHERE status = 'pending';

CREATE TRIGGER browser_login_requests_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_login_requests
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
