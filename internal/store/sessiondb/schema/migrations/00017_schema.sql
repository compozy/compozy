-- +goose Up
-- add column "content_encoding" to table: "events"
ALTER TABLE `events` ADD COLUMN `content_encoding` integer NOT NULL DEFAULT 0;
-- add column "content_encoding" to table: "transcript_entries"
ALTER TABLE `transcript_entries` ADD COLUMN `content_encoding` integer NOT NULL DEFAULT 0;
-- add column "content_encoding" to table: "transcript_entry_parts"
ALTER TABLE `transcript_entry_parts` ADD COLUMN `content_encoding` integer NOT NULL DEFAULT 0;
-- create "content_blobs" table
CREATE TABLE `content_blobs` (`hash` blob NOT NULL, `encoding` integer NOT NULL, `size` integer NOT NULL, `data` blob NOT NULL, PRIMARY KEY (`hash`));
