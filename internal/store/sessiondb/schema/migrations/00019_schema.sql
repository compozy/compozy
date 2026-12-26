-- +goose Up
-- add column "updated_sequence" to table: "transcript_entry_parts"
ALTER TABLE `transcript_entry_parts` ADD COLUMN `updated_sequence` integer NOT NULL DEFAULT 0;
-- create index "idx_transcript_changed_parts" to table: "transcript_entry_parts"
CREATE INDEX `idx_transcript_changed_parts` ON `transcript_entry_parts` (`entry_key`, `updated_sequence`, `part_index`);
