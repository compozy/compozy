-- Pre-00190 upgrade fixture seed at schema 00189 (< 190, post-00152).
-- event_summaries still lives inside compozy.db with no sibling telemetry.db yet,
-- plus pending 00199 usage_cost_repair_state and active Loop/Task rows so upgrading
-- crosses 00190-00191 (staged telemetry.db relocation) + 00199 + 00239.

INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at) VALUES
	('ws-pre190', '__WS_PRE190_ROOT__', '[]', 'pre190-app', 'coder', '2026-10-20T00:00:00Z', '2026-10-20T00:00:00Z');

INSERT INTO sessions (
	id, profile_id, name, agent_name, provider, workspace_id, scope,
	session_type, state, created_at, updated_at
) VALUES
	('sess-pre190-cost', '00000000000000000000000000', 'Pre-190 Cost Session', 'coder', 'claude', 'ws-pre190', 'workspace',
	 'user', 'stopped', '2026-10-20T12:00:00Z', '2026-10-20T12:05:00Z');

INSERT INTO token_stats (
	id, session_id, agent_name, total_tokens, total_cost, cost_currency,
	cost_status, cost_source, turn_count, updated_at
) VALUES
	('tok-pre190-reported', 'sess-pre190-cost', 'coder', 90, 5.25, 'USD',
	 'actual', 'agent_reported', 2, '2026-10-20T12:05:00Z');

INSERT INTO token_usage_daily (
	day, profile_id, workspace_id, agent_name, total_tokens, total_cost, cost_currency,
	cost_status, cost_source, turn_count, updated_at
) VALUES
	('__COST_REPAIR_DAY__', '00000000000000000000000000', 'ws-pre190', 'coder', 90, 5.25, 'USD',
	 'actual', 'agent_reported', 2, '2026-10-20T12:05:00Z');

-- event_summaries still in compozy.db with explicit seq high-water mark = 105.
INSERT INTO event_summaries (
	seq, id, profile_id, session_id, workspace_id, type, agent_name,
	content_json, task_id, run_id, summary, timestamp, provider, outcome
) VALUES
	(101, 'ev-pre190-1', '00000000000000000000000000', 'sess-pre190-cost', 'ws-pre190', 'session.created', 'coder',
	 '{"workspace_id":"ws-pre190"}', '', '', 'Session created before telemetry split', '2026-10-20T12:00:00Z', 'claude', 'info'),
	(102, 'ev-pre190-2', '00000000000000000000000000', 'sess-pre190-cost', 'ws-pre190', 'task.run.completed', 'coder',
	 '{"task_id":"task-pre190-loop"}', 'task-pre190-loop', 'run-pre190-loop-done', 'Loop task run completed', '2026-10-20T12:03:00Z', 'claude', 'info'),
	(105, 'ev-pre190-3', '00000000000000000000000000', '', '', 'settings.changed', '',
	 '{"key":"defaults.agent"}', '', '', 'User settings updated', '2026-10-20T12:04:00Z', '', 'info');

INSERT INTO loop_runs (
	id, profile_id, workspace_id, loop_name, status, generation,
	last_progress_at, budget_tokens, tokens_used, inputs_json,
	created_at, started_at, origin_kind
) VALUES
	('lr-pre190', '00000000000000000000000000', 'ws-pre190', 'pre190-loop', 'running', 1,
	 '2026-10-20T12:03:00Z', 25000, 1100, '{}',
	 '2026-10-20T12:00:00Z', '2026-10-20T12:00:00Z', 'catalog');

INSERT INTO loop_generations (loop_run_id, generation, parent_generation, origin, created_at) VALUES
	('lr-pre190', 1, 0, 'initial', '2026-10-20T12:00:00Z');

INSERT INTO loop_run_events (watch_seq, id, loop_run_id, workspace_id, seq, kind, payload_json, at) VALUES
	(15, 'lre-pre190-1', 'lr-pre190', 'ws-pre190', 1, 'node_succeeded',
	 '{"generation":1,"node_id":"build","item_index":0,"task_run_id":"run-pre190-loop-done"}', '2026-10-20T12:03:00Z');

INSERT INTO tasks (
	id, profile_id, scope, workspace_id, title, priority, max_attempts, status,
	approval_policy, approval_state, created_by_kind, created_by_ref, origin_kind, origin_ref,
	created_at, updated_at, metadata_json
) VALUES
	('task-pre190-loop', '00000000000000000000000000', 'workspace', 'ws-pre190',
	 'Pre-190 Loop worker cell', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-10-20T12:00:00Z', '2026-10-20T12:03:00Z', '{"loop_run_id":"lr-pre190","generation":1,"node_id":"build","item_index":0,"attempt":1,"epoch":1}'),
	('task-pre190-loop-queued', '00000000000000000000000000', 'workspace', 'ws-pre190',
	 'Pre-190 queued Loop worker cell', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-10-20T12:03:00Z', '2026-10-20T12:03:00Z', '{"loop_run_id":"lr-pre190","generation":1,"node_id":"verify","item_index":0,"attempt":1,"epoch":1}'),
	('task-pre190-standalone', '00000000000000000000000000', 'workspace', 'ws-pre190',
	 'Pre-190 standalone open task', 'medium', 3, 'ready',
	 'none', 'not_required', 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-10-20T12:01:00Z', '2026-10-20T12:01:00Z', NULL);

INSERT INTO task_runs (
	id, task_id, workspace_id, status, attempt,
	claimed_by_kind, claimed_by_ref, origin_kind, origin_ref,
	queued_at, started_at, ended_at, metadata_json, result_json,
	run_kind, loop_run_id, tokens_used
) VALUES
	('run-pre190-loop-done', 'task-pre190-loop', 'ws-pre190', 'completed', 1,
	 'daemon', 'loop-worker', 'daemon', 'loop.coordinator',
	 '2026-10-20T12:00:00Z', '2026-10-20T12:01:00Z', '2026-10-20T12:03:00Z',
	 '{"generation":1,"node_id":"build","item_index":0,"attempt":1,"epoch":1}', '{"ok":true}',
	 'worker', 'lr-pre190', 1100),
	('run-pre190-loop-queued', 'task-pre190-loop-queued', 'ws-pre190', 'queued', 1,
	 NULL, NULL, 'daemon', 'loop.coordinator',
	 '2026-10-20T12:03:00Z', NULL, NULL,
	 '{"generation":1,"node_id":"verify","item_index":0,"attempt":1,"epoch":1}', NULL,
	 'worker', 'lr-pre190', 0),
	('run-pre190-standalone', 'task-pre190-standalone', 'ws-pre190', 'queued', 1,
	 NULL, NULL, 'cli', 'compozy-cli',
	 '2026-10-20T12:01:00Z', NULL, NULL,
	 NULL, NULL,
	 'worker', NULL, 0);
