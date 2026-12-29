CREATE TABLE indexed_sessions (
	session_id       TEXT PRIMARY KEY,
	generation       INTEGER NOT NULL DEFAULT 0,
	indexed_sequence INTEGER NOT NULL DEFAULT 0,
	format           INTEGER NOT NULL,
	state            TEXT NOT NULL CHECK (state IN ('pending', 'ready', 'failed')),
	failure_code     TEXT NOT NULL DEFAULT '',
	checked_at       INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE messages (
	id           INTEGER PRIMARY KEY,
	session_id   TEXT NOT NULL REFERENCES indexed_sessions(session_id) ON DELETE CASCADE,
	entry_key    TEXT NOT NULL,
	sequence     INTEGER NOT NULL,
	author       TEXT NOT NULL CHECK (author IN ('operator', 'agent', 'session', 'automation')),
	occurred_at  INTEGER NOT NULL,
	content      TEXT NOT NULL,
	sender_title TEXT NOT NULL DEFAULT '',
	UNIQUE (session_id, entry_key)
) STRICT;

CREATE INDEX messages_by_session ON messages(session_id, sequence);

CREATE INDEX messages_by_time ON messages(occurred_at);

CREATE TABLE tool_targets (
	id            INTEGER PRIMARY KEY,
	session_id    TEXT NOT NULL REFERENCES indexed_sessions(session_id) ON DELETE CASCADE,
	kind          TEXT NOT NULL CHECK (kind IN ('file', 'command')),
	action        TEXT NOT NULL,
	target        TEXT NOT NULL,
	uses          INTEGER NOT NULL,
	last_sequence INTEGER NOT NULL,
	last_at       INTEGER NOT NULL,
	UNIQUE (session_id, action, target)
) STRICT;

CREATE INDEX tool_targets_by_time ON tool_targets(kind, last_at DESC);

CREATE TABLE tool_target_uses (
	target_id  INTEGER NOT NULL REFERENCES tool_targets(id) ON DELETE CASCADE,
	session_id TEXT NOT NULL,
	sequence   INTEGER NOT NULL,
	uses       INTEGER NOT NULL,
	used_at    INTEGER NOT NULL,
	PRIMARY KEY (target_id, sequence)
) STRICT;

CREATE INDEX tool_target_uses_by_entry ON tool_target_uses(session_id, sequence);

CREATE VIRTUAL TABLE messages_fts USING fts5(
	content, content='messages', content_rowid='id', tokenize='trigram remove_diacritics 1'
);

CREATE VIRTUAL TABLE tool_targets_fts USING fts5(
	target, content='tool_targets', content_rowid='id', tokenize='trigram remove_diacritics 1'
);

CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
	INSERT INTO messages_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;

CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
	INSERT INTO messages_fts(messages_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
END;

CREATE TRIGGER messages_fts_update AFTER UPDATE OF id, content ON messages BEGIN
	INSERT INTO messages_fts(messages_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
	INSERT INTO messages_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;

CREATE TRIGGER tool_targets_fts_insert AFTER INSERT ON tool_targets BEGIN
	INSERT INTO tool_targets_fts(rowid, target) VALUES (NEW.id, compozy_search_key(NEW.target));
END;

CREATE TRIGGER tool_targets_fts_delete AFTER DELETE ON tool_targets BEGIN
	INSERT INTO tool_targets_fts(tool_targets_fts, rowid, target)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.target));
END;

CREATE TRIGGER tool_targets_fts_update AFTER UPDATE OF id, target ON tool_targets BEGIN
	INSERT INTO tool_targets_fts(tool_targets_fts, rowid, target)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.target));
	INSERT INTO tool_targets_fts(rowid, target) VALUES (NEW.id, compozy_search_key(NEW.target));
END;

CREATE TABLE memory_notes (
	id           INTEGER PRIMARY KEY,
	profile_id   TEXT NOT NULL,
	origin       TEXT NOT NULL,
	agent_name   TEXT NOT NULL,
	entry_digest TEXT NOT NULL,
	archived     INTEGER NOT NULL CHECK (archived IN (0, 1)),
	content      TEXT NOT NULL,
	UNIQUE (profile_id, origin, agent_name, entry_digest)
) STRICT;

CREATE VIRTUAL TABLE memory_notes_fts USING fts5(
	content, content='memory_notes', content_rowid='id', tokenize='trigram remove_diacritics 1'
);

CREATE TRIGGER memory_notes_fts_insert AFTER INSERT ON memory_notes BEGIN
	INSERT INTO memory_notes_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;

CREATE TRIGGER memory_notes_fts_delete AFTER DELETE ON memory_notes BEGIN
	INSERT INTO memory_notes_fts(memory_notes_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
END;

CREATE TRIGGER memory_notes_fts_update AFTER UPDATE OF id, content ON memory_notes BEGIN
	INSERT INTO memory_notes_fts(memory_notes_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
	INSERT INTO memory_notes_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;
