-- +goose Up
-- add column "session_seq" to table: "case_attempts"
ALTER TABLE `case_attempts` ADD COLUMN `session_seq` integer NOT NULL DEFAULT 0;
-- create index "idx_case_attempts_membership" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_membership` ON `case_attempts` (`session_id`, `case_id`, `session_seq`);
-- create index "idx_case_attempts_stalled" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_stalled` ON `case_attempts` (`session_id`, `case_id`, `started_at`, `id`) WHERE ended_at = '' AND last_status = 'stalled';
-- create index "idx_case_facts_pull_request" to table: "case_facts"
CREATE INDEX `idx_case_facts_pull_request` ON `case_facts` (`case_id`, `url`, `at`) WHERE kind = 'outcome' AND outcome_kind = 'pull_request';
-- create "case_pull_request_links" table
CREATE TABLE `case_pull_request_links` (`fact_id` text NOT NULL, `session_id` text NOT NULL, `case_id` text NOT NULL, `url` text NOT NULL, `attempt_id` text NOT NULL, `evidence` text NOT NULL, `through_seq` integer NOT NULL, `origin_only` integer NOT NULL, PRIMARY KEY (`fact_id`, `session_id`), CONSTRAINT `0` FOREIGN KEY (`fact_id`) REFERENCES `case_facts` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "idx_case_pull_request_links_latest" to table: "case_pull_request_links"
CREATE INDEX `idx_case_pull_request_links_latest` ON `case_pull_request_links` (`case_id`, `url`, `session_id`);
-- apply declarative trigger "case_attempt_session_insert" on table "case_attempts"
-- +goose StatementBegin
CREATE TRIGGER case_attempt_session_insert AFTER INSERT ON case_attempts
WHEN NEW.session_id <> ''
BEGIN
    UPDATE case_attempts SET session_seq = (
        SELECT MAX(session_seq) + 1 FROM case_attempts WHERE session_id = NEW.session_id AND case_id = NEW.case_id
    ) WHERE id = NEW.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "case_attempt_session_link" on table "case_attempts"
-- +goose StatementBegin
CREATE TRIGGER case_attempt_session_link AFTER UPDATE OF session_id ON case_attempts
WHEN NEW.session_id <> '' AND OLD.session_id <> NEW.session_id
BEGIN
    UPDATE case_attempts SET session_seq = (
        SELECT MAX(session_seq) + 1 FROM case_attempts WHERE session_id = NEW.session_id AND case_id = NEW.case_id
    ) WHERE id = NEW.id;
END;
-- +goose StatementEnd
