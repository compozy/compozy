-- +goose Up
-- create "memory_notes" table
CREATE TABLE `memory_notes` (`id` integer NULL, `profile_id` text NOT NULL, `origin` text NOT NULL, `agent_name` text NOT NULL, `entry_digest` text NOT NULL, `archived` integer NOT NULL, `content` text NOT NULL, PRIMARY KEY (`id`), CHECK (archived IN (0, 1))) STRICT;
-- create index "memory_notes_profile_id_origin_agent_name_entry_digest" to table: "memory_notes"
CREATE UNIQUE INDEX `memory_notes_profile_id_origin_agent_name_entry_digest` ON `memory_notes` (`profile_id`, `origin`, `agent_name`, `entry_digest`);
-- create virtual table "memory_notes_fts"
CREATE VIRTUAL TABLE memory_notes_fts USING fts5(
	content, content='memory_notes', content_rowid='id', tokenize='trigram remove_diacritics 1'
);
-- apply declarative trigger "memory_notes_fts_delete" on table "memory_notes"
-- +goose StatementBegin
CREATE TRIGGER memory_notes_fts_delete AFTER DELETE ON memory_notes BEGIN
	INSERT INTO memory_notes_fts(memory_notes_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
END;
-- +goose StatementEnd
-- apply declarative trigger "memory_notes_fts_insert" on table "memory_notes"
-- +goose StatementBegin
CREATE TRIGGER memory_notes_fts_insert AFTER INSERT ON memory_notes BEGIN
	INSERT INTO memory_notes_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;
-- +goose StatementEnd
-- apply declarative trigger "memory_notes_fts_update" on table "memory_notes"
-- +goose StatementBegin
CREATE TRIGGER memory_notes_fts_update AFTER UPDATE OF id, content ON memory_notes BEGIN
	INSERT INTO memory_notes_fts(memory_notes_fts, rowid, content)
	VALUES ('delete', OLD.id, compozy_search_key(OLD.content));
	INSERT INTO memory_notes_fts(rowid, content) VALUES (NEW.id, compozy_search_key(NEW.content));
END;
-- +goose StatementEnd
