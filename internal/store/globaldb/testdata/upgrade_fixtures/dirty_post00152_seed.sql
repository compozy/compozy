-- Post-00152 dirty/edge-case upgrade fixture seed at schema 00198 (191..198).
-- Covers pending 00199 usage_cost_repair_state, dangling logical references,
-- NULL vs empty workspace equality (IT-007), scope-mismatched nonzero-token row (IT-054),
-- imported Loop total offset, and empty-profile loop_config / loop_ui_annotations /
-- loop_admission_claims rows (both cleanly backfillable and unassignable/conflicting).

INSERT INTO profiles (id, name, color, icon, emoji, state, created_at, archived_at)
VALUES ('01K00000000000000000000002', 'secondary', '#4cb782', 'briefcase', NULL, 'active', '2026-11-01T00:00:00Z', NULL);

INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at) VALUES
	('ws-dirty-alpha', '__WS_DIRTY_ALPHA_ROOT__', '[]', 'dirty-alpha', 'coder', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z'),
	('ws-dirty-beta', '__WS_DIRTY_BETA_ROOT__', '[]', 'dirty-beta', 'coder', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z');

-- Sessions + agent_reported token_stats/token_usage_daily to trigger migration 00199 cost repair.
INSERT INTO sessions (
	id, profile_id, name, agent_name, provider, workspace_id, scope,
	session_type, state, created_at, updated_at
) VALUES
	('sess-dirty-cost-repair', '00000000000000000000000000', 'Pending Cost Repair', 'coder', 'claude', 'ws-dirty-alpha', 'workspace',
	 'user', 'stopped', '2026-11-05T12:00:00Z', '2026-11-05T12:05:00Z'),
	('sess-dirty-cost-estimated', '00000000000000000000000000', 'Preserved Estimated Cost', 'reviewer', 'claude', 'ws-dirty-alpha', 'workspace',
	 'user', 'stopped', '2026-11-05T12:00:00Z', '2026-11-05T12:05:00Z');

INSERT INTO token_stats (
	id, session_id, agent_name, total_tokens, total_cost, cost_currency,
	cost_status, cost_source, turn_count, updated_at
) VALUES
	('tok-dirty-reported', 'sess-dirty-cost-repair', 'coder', 120, 6.5, 'USD',
	 'actual', 'agent_reported', 2, '2026-11-05T12:05:00Z'),
	('tok-dirty-estimated', 'sess-dirty-cost-estimated', 'reviewer', 80, 2.75, 'USD',
	 'estimated', 'catalog_config', 2, '2026-11-05T12:05:00Z');

INSERT INTO token_usage_daily (
	day, profile_id, workspace_id, agent_name, total_tokens, total_cost, cost_currency,
	cost_status, cost_source, turn_count, updated_at
) VALUES
	('__COST_REPAIR_DAY__', '00000000000000000000000000', 'ws-dirty-alpha', 'coder', 120, 6.5, 'USD',
	 'actual', 'agent_reported', 2, '2026-11-05T12:05:00Z'),
	('__COST_REPAIR_DAY__', '00000000000000000000000000', 'ws-dirty-alpha', 'reviewer', 80, 2.75, 'USD',
	 'estimated', 'catalog_config', 2, '2026-11-05T12:05:00Z');

-- Loop runs:
-- 1. lr-dirty-ok: valid run with clean + unparseable-metadata + dangling-logical-ref runs.
-- 2. lr-dirty-scope: stores imported total (7000) > sum of runs (5000 = 1500 valid + 3500 scope-mismatched) (IT-054).
-- 3. lr-dirty-user-scope: workspace_id='' paired with NULL workspace_id task/run (IT-007).
INSERT INTO loop_runs (
	id, profile_id, workspace_id, loop_name, status, generation,
	last_progress_at, budget_tokens, tokens_used, inputs_json,
	created_at, started_at, origin_kind
) VALUES
	('lr-dirty-ok', '00000000000000000000000000', 'ws-dirty-alpha', 'shared-loop', 'running', 1,
	 '2026-11-05T12:00:00Z', 50000, 1300, '{}',
	 '2026-11-05T11:00:00Z', '2026-11-05T11:00:00Z', 'catalog'),
	('lr-dirty-scope', '00000000000000000000000000', 'ws-dirty-alpha', 'scope-loop', 'running', 1,
	 '2026-11-05T12:00:00Z', 50000, 7000, '{}',
	 '2026-11-05T11:05:00Z', '2026-11-05T11:05:00Z', 'catalog'),
	('lr-dirty-user-scope', '00000000000000000000000000', '', 'user-scope-loop', 'running', 1,
	 '2026-11-05T12:00:00Z', 50000, 400, '{}',
	 '2026-11-05T11:10:00Z', '2026-11-05T11:10:00Z', 'catalog');

INSERT INTO loop_generations (loop_run_id, generation, parent_generation, origin, created_at) VALUES
	('lr-dirty-ok', 1, 0, 'initial', '2026-11-05T11:00:00Z'),
	('lr-dirty-scope', 1, 0, 'initial', '2026-11-05T11:05:00Z'),
	('lr-dirty-user-scope', 1, 0, 'initial', '2026-11-05T11:10:00Z');

-- Empty-profile (profile_id='') loop_config, loop_ui_annotations, and loop_admission_claims:
-- both cleanly backfillable (preserving existing scoped rows) and unassignable/conflicting.
INSERT INTO loop_config (workspace_id, profile_id, loop_name, iteration_cap, budget_tokens) VALUES
	('ws-dirty-alpha', '', 'shared-loop', 9, 40000),
	('ws-dirty-alpha', '00000000000000000000000000', 'shared-loop', 4, 25000),
	('ws-ghost-unregistered', '', 'orphan-loop', 5, 10000);

INSERT INTO loop_ui_annotations (workspace_id, profile_id, loop_name, node_id, x, y) VALUES
	('ws-dirty-alpha', '', 'shared-loop', 'step_1', 120.0, 80.0),
	('ws-dirty-alpha', '00000000000000000000000000', 'shared-loop', 'step_1', 250.0, 90.0),
	('ws-ghost-unregistered', '', 'orphan-loop', 'n1', 10.0, 20.0);

INSERT INTO loop_admission_claims (
	profile_id, workspace_id, loop_name, source_key, event_key, loop_run_id,
	claimed_at, expires_at, suppressed_count
) VALUES
	-- Cleanly backfillable: binds to winner lr-dirty-ok (ws-dirty-alpha, default profile).
	('', 'ws-dirty-alpha', 'shared-loop', 'src-clean', 'evt-1', 'lr-dirty-ok',
	 '2026-11-05T11:00:00Z', '2026-11-12T11:00:00Z', 0),
	-- Unassignable: winner loop_run_id does not exist.
	('', 'ws-dirty-alpha', 'shared-loop', 'src-orphan', 'evt-missing', 'lr-missing-winner',
	 '2026-11-05T11:00:00Z', '2026-11-12T11:00:00Z', 1),
	-- Conflicting: scoped row already exists for default profile on the same (workspace, loop, source, event).
	('', 'ws-dirty-alpha', 'shared-loop', 'src-conflict', 'evt-dup', 'lr-dirty-ok',
	 '2026-11-05T11:00:00Z', '2026-11-12T11:00:00Z', 2),
	('00000000000000000000000000', 'ws-dirty-alpha', 'shared-loop', 'src-conflict', 'evt-dup', 'lr-dirty-scope',
	 '2026-11-05T11:05:00Z', '2026-11-12T11:05:00Z', 0);

-- Tasks for dirty cases.
INSERT INTO tasks (
	id, profile_id, scope, workspace_id, title, priority, max_attempts, status,
	approval_policy, approval_state, created_by_kind, created_by_ref, origin_kind, origin_ref,
	created_at, updated_at, metadata_json
) VALUES
	('task-dirty-ok', '00000000000000000000000000', 'workspace', 'ws-dirty-alpha',
	 'Dirty fixture valid Loop cell', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-11-05T11:00:00Z', '2026-11-05T11:10:00Z', '{"loop_run_id":"lr-dirty-ok","generation":1,"node_id":"step_ok","item_index":0,"attempt":1,"epoch":1}'),
	('task-dirty-bad-meta', '00000000000000000000000000', 'workspace', 'ws-dirty-alpha',
	 'Open worker with malformed metadata_json', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-11-05T11:01:00Z', '2026-11-05T11:01:00Z', NULL),
	('task-dirty-dangling-loop', '00000000000000000000000000', 'workspace', 'ws-dirty-alpha',
	 'Run pointing to nonexistent loop_run_id', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-11-05T11:02:00Z', '2026-11-05T11:02:00Z', NULL),
	('task-dirty-scope-ok', '00000000000000000000000000', 'workspace', 'ws-dirty-alpha',
	 'Scope-matched Loop cell', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-11-05T11:05:00Z', '2026-11-05T11:10:00Z', '{"loop_run_id":"lr-dirty-scope","generation":1,"node_id":"step_scope","item_index":0,"attempt":1,"epoch":1}'),
	('task-dirty-scope-mismatch', '01K00000000000000000000002', 'workspace', 'ws-dirty-beta',
	 'Scope-mismatched Loop row with nonzero tokens', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-11-05T11:06:00Z', '2026-11-05T11:11:00Z', '{"loop_run_id":"lr-dirty-scope","generation":1,"node_id":"step_bad_scope","item_index":0,"attempt":1,"epoch":1}'),
	('task-dirty-user-scope', '00000000000000000000000000', 'global', NULL,
	 'User-scope Loop cell with NULL workspace_id matching empty string', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-11-05T11:10:00Z', '2026-11-05T11:10:00Z', '{"loop_run_id":"lr-dirty-user-scope","generation":1,"node_id":"step_user","item_index":0,"attempt":1,"epoch":1}');

-- Task runs covering dangling logical refs, malformed metadata, scope mismatch with tokens, and NULL == ''.
INSERT INTO task_runs (
	id, task_id, workspace_id, status, attempt, previous_run_id,
	claimed_by_kind, claimed_by_ref, session_id, origin_kind, origin_ref,
	queued_at, started_at, ended_at, metadata_json, result_json,
	run_kind, loop_run_id, tokens_used
) VALUES
	-- Valid terminal Loop run carrying dangling logical session_id and previous_run_id (tolerated & logged per _spec.md:256).
	('run-dirty-ok-dangling-refs', 'task-dirty-ok', 'ws-dirty-alpha', 'completed', 2, 'run-ghost-predecessor',
	 'daemon', 'loop-worker', 'sess-ghost-deleted', 'daemon', 'loop.coordinator',
	 '2026-11-05T11:00:00Z', '2026-11-05T11:01:00Z', '2026-11-05T11:10:00Z',
	 '{"generation":1,"node_id":"step_ok","item_index":0,"attempt":2,"epoch":1}', '{"ok":true}',
	 'worker', 'lr-dirty-ok', 1000),
	-- Unclassifiable open worker (malformed JSON metadata) with nonzero tokens -> quarantined_by_upgrade + quarantined_tokens.
	('run-dirty-bad-meta', 'task-dirty-bad-meta', 'ws-dirty-alpha', 'queued', 1, NULL,
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator',
	 '2026-11-05T11:01:00Z', NULL, NULL,
	 '{not-valid-json', NULL,
	 'worker', 'lr-dirty-ok', 300),
	-- Dangling loop_run_id pointing to nonexistent Loop -> quarantined_by_upgrade.
	('run-dirty-dangling-loop', 'task-dirty-dangling-loop', 'ws-dirty-alpha', 'queued', 1, NULL,
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator',
	 '2026-11-05T11:02:00Z', NULL, NULL,
	 '{"generation":1,"node_id":"orphan","item_index":0,"attempt":1,"epoch":1}', NULL,
	 'worker', 'lr-does-not-exist', 250),
	-- Scope-matched valid run on lr-dirty-scope (1500 tokens).
	('run-dirty-scope-ok', 'task-dirty-scope-ok', 'ws-dirty-alpha', 'completed', 1, NULL,
	 'daemon', 'loop-worker', NULL, 'daemon', 'loop.coordinator',
	 '2026-11-05T11:05:00Z', '2026-11-05T11:06:00Z', '2026-11-05T11:10:00Z',
	 '{"generation":1,"node_id":"step_scope","item_index":0,"attempt":1,"epoch":1}', '{"ok":true}',
	 'worker', 'lr-dirty-scope', 1500),
	-- Scope-mismatched run on lr-dirty-scope (owning task is in secondary profile + ws-dirty-beta) with 3500 tokens (IT-054).
	('run-dirty-scope-mismatch', 'task-dirty-scope-mismatch', 'ws-dirty-beta', 'completed', 1, NULL,
	 'daemon', 'loop-worker', NULL, 'daemon', 'loop.coordinator',
	 '2026-11-05T11:06:00Z', '2026-11-05T11:07:00Z', '2026-11-05T11:11:00Z',
	 '{"generation":1,"node_id":"step_bad_scope","item_index":0,"attempt":1,"epoch":1}', '{"mismatched":true}',
	 'worker', 'lr-dirty-scope', 3500),
	-- NULL workspace_id paired with lr-dirty-user-scope workspace_id='' -> MUST migrate cleanly as workspace_id='' (IT-007).
	('run-dirty-user-scope', 'task-dirty-user-scope', NULL, 'queued', 1, NULL,
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator',
	 '2026-11-05T11:10:00Z', NULL, NULL,
	 '{"generation":1,"node_id":"step_user","item_index":0,"attempt":1,"epoch":1}', NULL,
	 'worker', 'lr-dirty-user-scope', 400);
