-- +goose Up
-- add column "annotation_outcome" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_outcome` text NULL;
-- add column "annotation_left" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_left` integer NOT NULL DEFAULT 0;
