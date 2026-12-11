-- Intentionally executed under PRAGMA foreign_keys = OFF on Fixture 2 to establish
-- a genuine pre-existing foreign-key violation (IT-054: boot succeeds; Step 5 fails
-- only on NEW violations relative to the Step 3 baseline).
INSERT INTO task_runs (
	id, task_id, workspace_id, status, attempt, origin_kind, origin_ref,
	queued_at, metadata_json, run_kind, loop_run_id, tokens_used
) VALUES (
	'run-dirty-orphan-fk', 'task-ghost-missing', 'ws-dirty-alpha', 'queued', 1, 'daemon', 'loop.coordinator',
	'2026-11-05T11:15:00Z', '{"generation":1,"node_id":"ghost","item_index":0,"attempt":1,"epoch":1}',
	'worker', 'lr-dirty-ok', 175
);
