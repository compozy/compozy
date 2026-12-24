-- +goose Up
-- create "indexed_sessions" table
CREATE TABLE `indexed_sessions` (`session_id` text NOT NULL, `generation` integer NOT NULL DEFAULT 0, `indexed_sequence` integer NOT NULL DEFAULT 0, `format` integer NOT NULL, `state` text NOT NULL, `failure_code` text NOT NULL DEFAULT '', `checked_at` integer NOT NULL DEFAULT 0, PRIMARY KEY (`session_id`), CHECK (state IN ('pending', 'ready', 'failed'))) STRICT;
-- create "messages" table
CREATE TABLE `messages` (`id` integer NULL, `session_id` text NOT NULL, `entry_key` text NOT NULL, `sequence` integer NOT NULL, `author` text NOT NULL, `occurred_at` integer NOT NULL, `content` text NOT NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `indexed_sessions` (`session_id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (author IN ('operator', 'agent', 'session', 'automation'))) STRICT;
-- create index "messages_session_id_entry_key" to table: "messages"
CREATE UNIQUE INDEX `messages_session_id_entry_key` ON `messages` (`session_id`, `entry_key`);
-- create index "messages_by_session" to table: "messages"
CREATE INDEX `messages_by_session` ON `messages` (`session_id`, `sequence`);
-- create index "messages_by_time" to table: "messages"
CREATE INDEX `messages_by_time` ON `messages` (`occurred_at` DESC);
-- create "tool_targets" table
CREATE TABLE `tool_targets` (`id` integer NULL, `session_id` text NOT NULL, `kind` text NOT NULL, `action` text NOT NULL, `target` text NOT NULL, `uses` integer NOT NULL, `last_sequence` integer NOT NULL, `last_at` integer NOT NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `indexed_sessions` (`session_id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (kind IN ('file', 'command'))) STRICT;
-- create index "tool_targets_session_id_action_target" to table: "tool_targets"
CREATE UNIQUE INDEX `tool_targets_session_id_action_target` ON `tool_targets` (`session_id`, `action`, `target`);
-- create "tool_target_uses" table
CREATE TABLE `tool_target_uses` (`target_id` integer NOT NULL, `session_id` text NOT NULL, `sequence` integer NOT NULL, `uses` integer NOT NULL, `used_at` integer NOT NULL, PRIMARY KEY (`target_id`, `sequence`), CONSTRAINT `0` FOREIGN KEY (`target_id`) REFERENCES `tool_targets` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE) STRICT;
-- create index "tool_target_uses_by_entry" to table: "tool_target_uses"
CREATE INDEX `tool_target_uses_by_entry` ON `tool_target_uses` (`session_id`, `sequence`);
-- create virtual table "messages_fts"
CREATE VIRTUAL TABLE messages_fts USING fts5(
	content, content='messages', content_rowid='id', tokenize='trigram remove_diacritics 1'
);
-- create virtual table "tool_targets_fts"
CREATE VIRTUAL TABLE tool_targets_fts USING fts5(
	target, content='tool_targets', content_rowid='id', tokenize='trigram remove_diacritics 1'
);
-- apply declarative trigger "messages_fts_delete" on table "messages"
-- +goose StatementBegin
CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
	INSERT INTO messages_fts(messages_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
END;
-- +goose StatementEnd
-- apply declarative trigger "messages_fts_insert" on table "messages"
-- +goose StatementBegin
CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
	INSERT INTO messages_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;
-- +goose StatementEnd
-- apply declarative trigger "messages_fts_update" on table "messages"
-- +goose StatementBegin
CREATE TRIGGER messages_fts_update AFTER UPDATE OF id, content ON messages BEGIN
	INSERT INTO messages_fts(messages_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
	INSERT INTO messages_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;
-- +goose StatementEnd
-- apply declarative trigger "tool_targets_fts_delete" on table "tool_targets"
-- +goose StatementBegin
CREATE TRIGGER tool_targets_fts_delete AFTER DELETE ON tool_targets BEGIN
	INSERT INTO tool_targets_fts(tool_targets_fts, rowid, target)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.target));
END;
-- +goose StatementEnd
-- apply declarative trigger "tool_targets_fts_insert" on table "tool_targets"
-- +goose StatementBegin
CREATE TRIGGER tool_targets_fts_insert AFTER INSERT ON tool_targets BEGIN
	INSERT INTO tool_targets_fts(rowid, target) VALUES (NEW.id, compozy_search_key(NEW.target));
END;
-- +goose StatementEnd
-- apply declarative trigger "tool_targets_fts_update" on table "tool_targets"
-- +goose StatementBegin
CREATE TRIGGER tool_targets_fts_update AFTER UPDATE OF id, target ON tool_targets BEGIN
	INSERT INTO tool_targets_fts(tool_targets_fts, rowid, target)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.target));
	INSERT INTO tool_targets_fts(rowid, target) VALUES (NEW.id, compozy_search_key(NEW.target));
END;
-- +goose StatementEnd
