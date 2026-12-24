-- +goose Up
-- create index "idx_case_attempts_admission" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_admission` ON `case_attempts` (`admission_id`);
-- create index "idx_case_attempts_by_subagent" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_by_subagent` ON `case_attempts` (`subagent_id`);
-- create index "idx_case_facts_missing" to table: "case_facts"
CREATE INDEX `idx_case_facts_missing` ON `case_facts` (`at`, `id`) WHERE kind = 'write_missing';
