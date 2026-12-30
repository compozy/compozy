-- +goose Up
-- create index "idx_session_prompt_admissions_case_recovery" to table: "session_prompt_admissions"
CREATE INDEX `idx_session_prompt_admissions_case_recovery` ON `session_prompt_admissions` (`created_at`, `id`) WHERE origin_json IS NOT NULL OR human_ingress = 1;
-- create index "idx_session_prompt_admissions_case_turn" to table: "session_prompt_admissions"
CREATE INDEX `idx_session_prompt_admissions_case_turn` ON `session_prompt_admissions` (`turn_id`, `id`) WHERE turn_id <> '';
-- create index "idx_session_input_queue_case_turn" to table: "session_input_queue"
CREATE INDEX `idx_session_input_queue_case_turn` ON `session_input_queue` (`turn_id`, `id`, `prompt_admission_id`) WHERE turn_id <> '';
-- create index "idx_case_attempts_session_case" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_session_case` ON `case_attempts` (`session_id`, `case_id`, `started_at`, `id`);
-- create index "idx_case_attempts_whole_session_case" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_whole_session_case` ON `case_attempts` (`session_id`, `case_id`) WHERE whole_session = 1;
-- create index "idx_case_attempt_turns_session_start" to table: "case_attempt_turns"
CREATE INDEX `idx_case_attempt_turns_session_start` ON `case_attempt_turns` (`session_id`, `started_at` DESC, `turn_id` DESC);
-- create index "idx_case_attempt_turns_turn" to table: "case_attempt_turns"
CREATE INDEX `idx_case_attempt_turns_turn` ON `case_attempt_turns` (`turn_id`, `attempt_id`);
