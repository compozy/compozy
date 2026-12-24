-- +goose Up
-- drop index "messages_by_time" from table: "messages"
DROP INDEX `messages_by_time`;
-- create index "messages_by_time" to table: "messages"
CREATE INDEX `messages_by_time` ON `messages` (`occurred_at`);
