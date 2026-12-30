-- +goose Up
-- add column "through_seq" to table: "case_pull_request_pending"
ALTER TABLE `case_pull_request_pending` ADD COLUMN `through_seq` integer NOT NULL DEFAULT 9223372036854775807;
-- create "case_attempt_clock" table
CREATE TABLE `case_attempt_clock` (`id` integer NULL, `last_seq` integer NOT NULL, PRIMARY KEY (`id`), CHECK (id = 1));
-- Continue above the existing per-session sequences without changing any attempt or fact.
INSERT INTO case_attempt_clock (id, last_seq) SELECT 1, COALESCE(MAX(session_seq), 0) FROM case_attempts;
-- Older observations had no cutoff. Preserve their current members and exclude all later arrivals.
UPDATE case_pull_request_pending SET through_seq = (SELECT last_seq FROM case_attempt_clock WHERE id = 1);
-- drop trigger "case_attempt_session_insert" before applying its declarative change
DROP TRIGGER IF EXISTS `case_attempt_session_insert`;
-- drop trigger "case_attempt_session_link" before applying its declarative change
DROP TRIGGER IF EXISTS `case_attempt_session_link`;
-- apply declarative trigger "case_attempt_session_insert" on table "case_attempts"
-- +goose StatementBegin
CREATE TRIGGER case_attempt_session_insert AFTER INSERT ON case_attempts
WHEN NEW.session_id <> ''
BEGIN
    UPDATE case_attempt_clock SET last_seq = last_seq + 1 WHERE id = 1;
    UPDATE case_attempts SET session_seq = (SELECT last_seq FROM case_attempt_clock WHERE id = 1) WHERE id = NEW.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "case_attempt_session_link" on table "case_attempts"
-- +goose StatementBegin
CREATE TRIGGER case_attempt_session_link AFTER UPDATE OF session_id ON case_attempts
WHEN NEW.session_id <> '' AND OLD.session_id <> NEW.session_id
BEGIN
    UPDATE case_attempt_clock SET last_seq = last_seq + 1 WHERE id = 1;
    UPDATE case_attempts SET session_seq = (SELECT last_seq FROM case_attempt_clock WHERE id = 1) WHERE id = NEW.id;
END;
-- +goose StatementEnd
