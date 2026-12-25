-- +goose Up
-- add column "sender_title" to table: "messages"
ALTER TABLE `messages` ADD COLUMN `sender_title` text NOT NULL DEFAULT '';
