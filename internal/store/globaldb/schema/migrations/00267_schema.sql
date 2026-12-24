-- +goose Up
-- create "cases" table
CREATE TABLE `cases` (`id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL DEFAULT '', `origin_kind` text NOT NULL, `origin_label` text NOT NULL DEFAULT '', `source_id` text NOT NULL DEFAULT '', `source_ref` text NOT NULL DEFAULT '', `instance_id` text NOT NULL DEFAULT '', `title` text NOT NULL DEFAULT '', `state` text NOT NULL DEFAULT 'settled', `worked` integer NOT NULL DEFAULT 0, `needs_operator` integer NOT NULL DEFAULT 0, `sessions` integer NOT NULL DEFAULT 0, `attempts` integer NOT NULL DEFAULT 0, `failures` integer NOT NULL DEFAULT 0, `retries` integer NOT NULL DEFAULT 0, `again` integer NOT NULL DEFAULT 0, `stalls` integer NOT NULL DEFAULT 0, `waiting_operator` integer NOT NULL DEFAULT 0, `gaps` integer NOT NULL DEFAULT 0, `last_agent` text NOT NULL DEFAULT '', `last_agent_role` text NOT NULL DEFAULT '', `outcome_kind` text NOT NULL DEFAULT '', `opened_at` text NOT NULL, `updated_at` text NOT NULL, `observed_at` text NOT NULL DEFAULT '', `closed_at` text NULL, `revision` integer NOT NULL DEFAULT 1, `summarized_revision` integer NOT NULL DEFAULT 0, `backfilled` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (state IN ('in_progress', 'needs_operator', 'stalled', 'delivered', 'resolved', 'no_action', 'failed', 'regressed', 'settled', 'unknown')), CHECK (worked IN (0, 1)), CHECK (needs_operator IN (0, 1)), CHECK (backfilled IN (0, 1)));
-- create index "idx_cases_catalog" to table: "cases"
CREATE INDEX `idx_cases_catalog` ON `cases` (`profile_id`, `needs_operator` DESC, `updated_at` DESC, `id` DESC);
-- create index "idx_cases_workspace" to table: "cases"
CREATE INDEX `idx_cases_workspace` ON `cases` (`workspace_id`, `profile_id`);
-- create index "idx_cases_retention" to table: "cases"
CREATE INDEX `idx_cases_retention` ON `cases` (`closed_at`) WHERE closed_at IS NOT NULL;
-- create index "idx_cases_dirty" to table: "cases"
CREATE INDEX `idx_cases_dirty` ON `cases` (`id`) WHERE revision <> summarized_revision;
-- create "case_changes" table
CREATE TABLE `case_changes` (`seq` integer NULL PRIMARY KEY AUTOINCREMENT, `case_id` text NOT NULL, CONSTRAINT `0` FOREIGN KEY (`case_id`) REFERENCES `cases` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "case_changes_case_id" to table: "case_changes"
CREATE UNIQUE INDEX `case_changes_case_id` ON `case_changes` (`case_id`);
-- create trigger "case_changes_insert"
-- +goose StatementBegin
CREATE TRIGGER case_changes_insert AFTER INSERT ON cases
BEGIN
    DELETE FROM case_changes WHERE case_id = NEW.id;
    INSERT INTO case_changes (case_id) VALUES (NEW.id);
END;
-- +goose StatementEnd
-- create trigger "case_changes_update"
-- +goose StatementBegin
CREATE TRIGGER case_changes_update AFTER UPDATE OF revision ON cases
WHEN NEW.revision <> OLD.revision
BEGIN
    DELETE FROM case_changes WHERE case_id = NEW.id;
    INSERT INTO case_changes (case_id) VALUES (NEW.id);
END;
-- +goose StatementEnd
-- create "case_keys" table
CREATE TABLE `case_keys` (`profile_id` text NOT NULL, `workspace_id` text NOT NULL DEFAULT '', `origin_kind` text NOT NULL, `source_id` text NOT NULL DEFAULT '', `source_ref` text NOT NULL DEFAULT '', `key_kind` text NOT NULL, `key` text NOT NULL, `case_id` text NOT NULL, PRIMARY KEY (`profile_id`, `workspace_id`, `origin_kind`, `source_id`, `source_ref`, `key_kind`, `key`), CONSTRAINT `0` FOREIGN KEY (`case_id`) REFERENCES `cases` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (key_kind IN ('explicit', 'signal_key')));
-- create index "idx_case_keys_case" to table: "case_keys"
CREATE INDEX `idx_case_keys_case` ON `case_keys` (`case_id`);
-- create "case_signals" table
CREATE TABLE `case_signals` (`id` text NULL, `case_id` text NOT NULL, `signal_key` text NOT NULL, `title` text NOT NULL DEFAULT '', `summary` text NOT NULL DEFAULT '', `url` text NOT NULL DEFAULT '', `attributes` text NOT NULL DEFAULT '{}', `first_seen_at` text NOT NULL, `last_seen_at` text NOT NULL, `present` integer NOT NULL DEFAULT 1, `occurrences` integer NOT NULL DEFAULT 1, `status` text NOT NULL DEFAULT 'open', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`case_id`) REFERENCES `cases` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (json_valid(attributes)), CHECK (present IN (0, 1)), CHECK (status IN ('open', 'resolved')));
-- create index "case_signals_case_id_signal_key" to table: "case_signals"
CREATE UNIQUE INDEX `case_signals_case_id_signal_key` ON `case_signals` (`case_id`, `signal_key`);
-- create index "idx_case_signals_url" to table: "case_signals"
CREATE INDEX `idx_case_signals_url` ON `case_signals` (`url`);
-- create "case_attempts" table
CREATE TABLE `case_attempts` (`id` text NULL, `case_id` text NOT NULL, `kind` text NOT NULL, `caller_attempt_id` text NULL, `caller_session_id` text NOT NULL DEFAULT '', `caller_title` text NOT NULL DEFAULT '', `caller_agent_name` text NOT NULL DEFAULT '', `session_id` text NOT NULL DEFAULT '', `workspace_id` text NOT NULL DEFAULT '', `profile_id` text NOT NULL, `whole_session` integer NOT NULL DEFAULT 0, `subagent_id` text NOT NULL DEFAULT '', `report_id` text NOT NULL DEFAULT '', `proposal_index` text NOT NULL DEFAULT '', `admission_id` text NOT NULL DEFAULT '', `agent_name` text NOT NULL DEFAULT '', `role` text NOT NULL DEFAULT '', `title` text NOT NULL DEFAULT '', `prior_attempt_id` text NULL, `shared` integer NOT NULL DEFAULT 0, `last_status` text NOT NULL DEFAULT 'unknown', `started_at` text NOT NULL DEFAULT '', `ended_at` text NOT NULL DEFAULT '', `error` text NOT NULL DEFAULT '', `session_deleted_at` text NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`case_id`) REFERENCES `cases` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (kind IN ('check', 'pick', 'delegated', 'prompted')), CHECK (whole_session IN (0, 1)), CHECK (shared IN (0, 1)));
-- create index "idx_case_attempts_subagent" to table: "case_attempts"
CREATE UNIQUE INDEX `idx_case_attempts_subagent` ON `case_attempts` (`case_id`, `subagent_id`) WHERE subagent_id <> '' AND kind = 'delegated';
-- create index "idx_case_attempts_proposal" to table: "case_attempts"
CREATE UNIQUE INDEX `idx_case_attempts_proposal` ON `case_attempts` (`case_id`, `report_id`, `proposal_index`) WHERE report_id <> '' AND proposal_index <> '';
-- create index "idx_case_attempts_session" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_session` ON `case_attempts` (`session_id`);
-- create index "idx_case_attempts_time" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_time` ON `case_attempts` (`case_id`, `started_at`);
-- create index "idx_case_attempts_workspace" to table: "case_attempts"
CREATE INDEX `idx_case_attempts_workspace` ON `case_attempts` (`workspace_id`);
-- create "case_attempt_turns" table
CREATE TABLE `case_attempt_turns` (`session_id` text NOT NULL, `turn_id` text NOT NULL, `attempt_id` text NOT NULL, `rule` text NOT NULL, `started_at` text NOT NULL DEFAULT '', `ended_at` text NOT NULL DEFAULT '', `outcome` text NOT NULL DEFAULT '', PRIMARY KEY (`session_id`, `turn_id`, `attempt_id`), CONSTRAINT `0` FOREIGN KEY (`attempt_id`) REFERENCES `case_attempts` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "idx_case_attempt_turns_attempt" to table: "case_attempt_turns"
CREATE INDEX `idx_case_attempt_turns_attempt` ON `case_attempt_turns` (`attempt_id`);
-- create "case_attempt_signals" table
CREATE TABLE `case_attempt_signals` (`attempt_id` text NOT NULL, `signal_id` text NOT NULL, `evidence` text NOT NULL, `rule` text NOT NULL DEFAULT '', PRIMARY KEY (`attempt_id`, `signal_id`), CONSTRAINT `0` FOREIGN KEY (`signal_id`) REFERENCES `case_signals` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`attempt_id`) REFERENCES `case_attempts` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (evidence IN ('recorded', 'derived', 'unknown')));
-- create index "idx_case_attempt_signals_signal" to table: "case_attempt_signals"
CREATE INDEX `idx_case_attempt_signals_signal` ON `case_attempt_signals` (`signal_id`);
-- create "case_facts" table
CREATE TABLE `case_facts` (`id` text NULL, `case_id` text NOT NULL, `attempt_id` text NULL, `signal_id` text NULL, `kind` text NOT NULL, `at` text NOT NULL, `stated_by` text NOT NULL DEFAULT '', `outcome_kind` text NOT NULL DEFAULT '', `label` text NOT NULL DEFAULT '', `url` text NOT NULL DEFAULT '', `strength` integer NOT NULL DEFAULT 0, `note` text NOT NULL DEFAULT '', `author_session_id` text NOT NULL DEFAULT '', `request_key` text NULL, `detail` text NOT NULL DEFAULT '{}', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`case_id`) REFERENCES `cases` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (strength BETWEEN 0 AND 3), CHECK (json_valid(detail)));
-- create index "idx_case_facts_request" to table: "case_facts"
CREATE UNIQUE INDEX idx_case_facts_request ON case_facts(case_id, stated_by, request_key, COALESCE(attempt_id, ''), COALESCE(signal_id, '')) WHERE request_key IS NOT NULL;
-- create index "idx_case_facts_time" to table: "case_facts"
CREATE INDEX `idx_case_facts_time` ON `case_facts` (`case_id`, `at`, `id`);
-- create index "idx_case_facts_attempt" to table: "case_facts"
CREATE INDEX `idx_case_facts_attempt` ON `case_facts` (`attempt_id`);
