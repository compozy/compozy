-- +goose Up
CREATE TABLE `autonomy_events` (`id` text NOT NULL, `workspace_id` text NOT NULL, `profile_id` text NULL, `task_set` text NULL, `task_id` text NULL, `kind` text NOT NULL, `at` integer NOT NULL, `run_id` text NULL, `commit` text NULL, `reason` text NULL, PRIMARY KEY (`id`), CHECK (kind IN ('delivery', 'rework', 'blocked', 'first_evidence')), CHECK (reason IS NULL OR reason IN ('gate_rejected', 'review_rework', 'invalid_output')));
CREATE UNIQUE INDEX `idx_autonomy_events_dedupe` ON `autonomy_events` (`workspace_id`, ifnull(`task_set`, ''), ifnull(`task_id`, ''), `kind`, ifnull(`run_id`, ''), ifnull(`commit`, ''));
CREATE INDEX `idx_autonomy_events_scope_at` ON `autonomy_events` (`workspace_id`, `profile_id`, `at`, `id`);

-- +goose Down
DROP TABLE `autonomy_events`;
