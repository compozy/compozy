-- Pre-00152 upgrade fixture seed at schema 00150 (< 152).
-- Covers home-root workspace registration ('ws-home-legacy' with reserved name 'user'),
-- profiles whose state lives ONLY in sibling workspace/user-* journals or clientstate.db (IT-052),
-- and legacy Task/Loop/Event/Cost rows crossing 00152 + 00190-00191 + 00199 + 00239.

-- Three extra profiles with ZERO rows in sessions/tasks/loop_runs in compozy.db:
-- prf_journal_only exists only in workspaces/ws-home-legacy/compozy.db
-- prf_user_journal exists only in workspaces/user-legacy/compozy.db
-- prf_layout_only  exists only in state/clientstate.db (window_manager snapshot)
INSERT INTO profiles (id, name, color, icon, emoji, state, created_at, archived_at) VALUES
	('01K00000000000000000000003', 'journal-only', '#3b82f6', 'terminal', NULL, 'active', '2026-09-01T00:00:00Z', NULL),
	('01K00000000000000000000004', 'user-journal', '#10b981', 'terminal', NULL, 'active', '2026-09-01T00:00:00Z', NULL),
	('01K00000000000000000000005', 'layout-only', '#f59e0b', 'layout', NULL, 'active', '2026-09-01T00:00:00Z', NULL);

-- Home-root registration with reserved name 'user' + normal project workspace.
INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at) VALUES
	('ws-home-legacy', '__HOME_DIR__', '[]', 'user', 'coder', '2026-09-01T00:00:00Z', '2026-09-01T00:00:00Z'),
	('ws-proj-legacy', '__WS_PROJ_LEGACY_ROOT__', '[]', 'legacy-app', 'coder', '2026-09-01T00:00:00Z', '2026-09-01T00:00:00Z');

INSERT INTO sessions (
	id, profile_id, name, agent_name, provider, workspace_id, scope,
	session_type, state, effective_workspace_access, created_at, updated_at
) VALUES
	('sess-legacy-home', '00000000000000000000000000', 'Legacy Home Session', 'coder', 'claude', 'ws-home-legacy', 'workspace',
	 'user', 'stopped', 'unrestricted', '2026-09-01T10:00:00Z', '2026-09-01T10:30:00Z'),
	('sess-legacy-proj', '00000000000000000000000000', 'Legacy Project Session', 'coder', 'claude', 'ws-proj-legacy', 'workspace',
	 'user', 'active', '', '2026-09-01T10:05:00Z', '2026-09-01T10:35:00Z');

INSERT INTO session_health (
	session_id, workspace_id, agent_name, state, health,
	active_prompt, attachable, eligible_for_wake, updated_at
) VALUES
	('sess-legacy-home', 'ws-home-legacy', 'coder', 'stopped', 'healthy', 0, 1, 0, '2026-09-01T10:30:00Z'),
	('sess-legacy-proj', 'ws-proj-legacy', 'coder', 'idle', 'healthy', 0, 1, 1, '2026-09-01T10:35:00Z');

-- Agent-reported token stats to exercise 00199 usage cost repair across full 150 -> head upgrade.
INSERT INTO token_stats (
	id, session_id, agent_name, total_tokens, total_cost, cost_currency,
	cost_status, cost_source, turn_count, updated_at
) VALUES
	('tok-legacy-reported', 'sess-legacy-proj', 'coder', 60, 4.5, 'USD',
	 'actual', 'agent_reported', 2, '2026-09-01T10:35:00Z');

INSERT INTO token_usage_daily (
	day, profile_id, workspace_id, agent_name, total_tokens, total_cost, cost_currency,
	cost_status, cost_source, turn_count, updated_at
) VALUES
	('__COST_REPAIR_DAY__', '00000000000000000000000000', 'ws-proj-legacy', 'coder', 60, 4.5, 'USD',
	 'actual', 'agent_reported', 2, '2026-09-01T10:35:00Z');

-- event_summaries still in compozy.db (crosses 00152 workspace rewrite + 00190-00191 telemetry relocation).
INSERT INTO event_summaries (
	seq, id, profile_id, session_id, workspace_id, type, agent_name,
	content_json, summary, timestamp, provider, outcome
) VALUES
	(77, 'ev-legacy-home', '00000000000000000000000000', 'sess-legacy-home', 'ws-home-legacy', 'task.status_changed', 'coder',
	 '{"workspace_id":"ws-home-legacy"}', 'Legacy home event', '2026-09-01T10:15:00Z', 'claude', 'info'),
	(78, 'ev-legacy-proj', '00000000000000000000000000', 'sess-legacy-proj', 'ws-proj-legacy', 'session.created', 'coder',
	 '{"workspace_id":"ws-proj-legacy"}', 'Legacy project event', '2026-09-01T10:20:00Z', 'claude', 'info');

-- Loop template config rows expanded across all discovered profiles by 00152.
INSERT INTO loop_config (workspace_id, profile_id, loop_name, iteration_cap) VALUES
	('ws-home-legacy', '', 'legacy-loop', 5),
	('', '', 'legacy-loop', 3);

-- Legacy Loop runs (one on home-root registration, one on project workspace).
INSERT INTO loop_runs (
	id, profile_id, workspace_id, loop_name, status, generation,
	last_progress_at, budget_tokens, tokens_used, inputs_json,
	created_at, started_at, origin_kind, grant_ceiling
) VALUES
	('lr-legacy-home', '00000000000000000000000000', 'ws-home-legacy', 'legacy-loop', 'running', 1,
	 '2026-09-01T10:25:00Z', 30000, 2100, '{}',
	 '2026-09-01T10:00:00Z', '2026-09-01T10:00:00Z', 'catalog', 'unrestricted'),
	('lr-legacy-proj', '00000000000000000000000000', 'ws-proj-legacy', 'legacy-loop', 'running', 1,
	 '2026-09-01T10:30:00Z', 30000, 1400, '{}',
	 '2026-09-01T10:05:00Z', '2026-09-01T10:05:00Z', 'catalog', '');

INSERT INTO loop_generations (loop_run_id, generation, parent_generation, origin, created_at) VALUES
	('lr-legacy-home', 1, 0, 'initial', '2026-09-01T10:00:00Z'),
	('lr-legacy-proj', 1, 0, 'initial', '2026-09-01T10:05:00Z');

INSERT INTO loop_run_events (watch_seq, id, loop_run_id, workspace_id, seq, kind, payload_json, at) VALUES
	(11, 'lre-legacy-home-1', 'lr-legacy-home', 'ws-home-legacy', 1, 'generation_started', '{"generation":1}', '2026-09-01T10:00:01Z'),
	(12, 'lre-legacy-proj-1', 'lr-legacy-proj', 'ws-proj-legacy', 1, 'generation_started', '{"generation":1}', '2026-09-01T10:05:01Z');

-- Legacy Tasks and TaskRuns (home-root Loop worker + coordinator, project Loop worker + terminal command, standalone task).
INSERT INTO tasks (
	id, profile_id, scope, workspace_id, title, priority, max_attempts, status,
	approval_policy, approval_state, created_by_kind, created_by_ref, origin_kind, origin_ref,
	created_at, updated_at, metadata_json, grant_ceiling
) VALUES
	('loop.lr-legacy-home.coordinator', '00000000000000000000000000', 'workspace', 'ws-home-legacy',
	 'Legacy home Loop coordinator', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-09-01T10:00:00Z', '2026-09-01T10:00:00Z', NULL, 'unrestricted'),
	('task-legacy-home-worker', '00000000000000000000000000', 'workspace', 'ws-home-legacy',
	 'Legacy home Loop worker', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-09-01T10:01:00Z', '2026-09-01T10:01:00Z', '{"loop_run_id":"lr-legacy-home","generation":1,"node_id":"step_home","item_index":0,"attempt":1,"epoch":1}', 'unrestricted'),
	('task-legacy-proj-worker', '00000000000000000000000000', 'workspace', 'ws-proj-legacy',
	 'Legacy project Loop worker with terminal command', 'medium', 3, 'in_progress',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-09-01T10:05:00Z', '2026-09-01T10:30:00Z', '{"loop_run_id":"lr-legacy-proj","generation":1,"node_id":"step_proj","item_index":0,"attempt":1,"epoch":1}', ''),
	('task-legacy-standalone', '00000000000000000000000000', 'workspace', 'ws-home-legacy',
	 'Legacy standalone task on home workspace', 'medium', 3, 'ready',
	 'none', 'not_required', 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-09-01T10:10:00Z', '2026-09-01T10:10:00Z', NULL, 'unrestricted');

INSERT INTO task_runs (
	id, task_id, workspace_id, status, attempt,
	claimed_by_kind, claimed_by_ref, session_id, origin_kind, origin_ref,
	queued_at, started_at, metadata_json, claim_token, claim_token_hash, lease_until,
	run_kind, loop_run_id, tokens_used
) VALUES
	('run-legacy-home-coord', 'loop.lr-legacy-home.coordinator', 'ws-home-legacy', 'queued', 1,
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator',
	 '2026-09-01T10:00:00Z', NULL, NULL, NULL, NULL, NULL,
	 'coordinator', 'lr-legacy-home', 0),
	('run-legacy-home-worker', 'task-legacy-home-worker', 'ws-home-legacy', 'queued', 1,
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator',
	 '2026-09-01T10:01:00Z', NULL,
	 '{"generation":1,"node_id":"step_home","item_index":0,"attempt":1,"epoch":1}', NULL, NULL, NULL,
	 'worker', 'lr-legacy-home', 2100),
	('run-legacy-proj-worker', 'task-legacy-proj-worker', 'ws-proj-legacy', 'running', 1,
	 'agent_session', 'sess-legacy-proj', 'sess-legacy-proj', 'daemon', 'loop.coordinator',
	 '2026-09-01T10:05:00Z', '2026-09-01T10:06:00Z',
	 '{"generation":1,"node_id":"step_proj","item_index":0,"attempt":1,"epoch":1}',
	 'COMPOZY_CLAIM_fixture_legacy_proj_0009', 'sha256:legacy-proj-hash', '2026-12-08T12:00:00Z',
	 'worker', 'lr-legacy-proj', 1400),
	('run-legacy-standalone', 'task-legacy-standalone', 'ws-home-legacy', 'queued', 1,
	 NULL, NULL, NULL, 'cli', 'compozy-cli',
	 '2026-09-01T10:10:00Z', NULL, NULL, NULL, NULL, NULL,
	 'worker', NULL, 0);

INSERT INTO task_run_terminal_commands (
	command_id, run_id, task_id, workspace_id, kind, phase,
	source_status, source_session_id, source_claim_token_hash, source_lease_until,
	intent_json, actor_json, command_at, admitted_at, updated_at
) VALUES (
	'cmd-legacy-proj-admitted', 'run-legacy-proj-worker', 'task-legacy-proj-worker', 'ws-proj-legacy',
	'canceled', 'admitted', 'running', 'sess-legacy-proj', 'sha256:legacy-proj-hash', '2026-12-08T12:00:00Z',
	'{"version":2,"event_ids":["tev-legacy-cmd-1","tev-legacy-cmd-2"],"cancellation":{"request":{"reason":"legacy stop"},"reconcile_task":true},"stop_required":true,"stop_reason":"cancellation"}',
	'{"actor":{"kind":"human","ref":"operator"},"origin":{"kind":"cli","ref":"compozy-cli"},"authority":{"read":true,"write":true,"create_global":true,"create_workspace":true},"scope":{"operator":true}}',
	'2026-09-01T10:30:00Z', '2026-09-01T10:30:01Z', '2026-09-01T10:30:01Z'
);
