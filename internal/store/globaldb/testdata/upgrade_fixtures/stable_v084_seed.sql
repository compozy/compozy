-- Stable v0.8.4 (schema 00236) rich upgrade fixture seed.
-- Covers all Task statuses, all TaskRun statuses, all 17 Task-family archive tables,
-- active/paused/watching/quarantined/Goal Loop runs, metadata-less coordinators,
-- confirmed-death resume continuation, Goal binding retry witness, pending terminal
-- commands, job.task automation, and profile/workspace isolation.

-- Secondary active profile (26-char ULID) for multi-profile isolation tests.
INSERT INTO profiles (id, name, color, icon, emoji, state, created_at, archived_at)
VALUES ('01K00000000000000000000002', 'work', '#4cb782', 'briefcase', NULL, 'active', '2026-12-01T00:00:00Z', NULL);

-- Project workspaces.
INSERT INTO workspaces (id, root_dir, add_dirs, name, default_agent, created_at, updated_at) VALUES
	('ws-alpha', '__WS_ALPHA_ROOT__', '[]', 'alpha', 'coder', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z'),
	('ws-beta', '__WS_BETA_ROOT__', '[]', 'beta', 'coder', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z');

-- Persisted scheduler pause (IT-025).
INSERT OR REPLACE INTO scheduler_pause (id, paused, paused_by, paused_at, reason, updated_at)
VALUES (1, 1, 'operator', '2026-12-08T09:00:00Z', 'fixture maintenance pause', '2026-12-08T09:00:00Z');

-- Sessions covering retired Task tool policies (IT-015), stored coordinator session (IT-055),
-- open non-Loop session (IT-014), stopped Loop worker session (IT-010), terminal-command session (IT-011),
-- active Goal sessions (IT-012/IT-040), confirmed-death predecessor (IT-039),
-- and finished-summary scoping/exclusions (IT-058).
INSERT INTO sessions (
	id, profile_id, name, agent_name, provider, workspace_id, scope,
	session_type, state, spawn_role, permission_policy_json,
	created_at, updated_at
) VALUES
	('sess-user-task-policy', '00000000000000000000000000', 'Saved Policy Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'stopped', NULL, '{"tools":["compozy__task_read","compozy__task_create","compozy__session_list"],"tools_mode":"list","mcp_servers_mode":"list"}',
	 '2026-12-07T09:00:00Z', '2026-12-07T10:00:00Z'),
	('sess-coordinator-stored', '00000000000000000000000000', 'Legacy Coordinator', 'coordinator', 'claude', 'ws-alpha', 'workspace',
	 'coordinator', 'stopped', NULL, '{}',
	 '2026-12-07T09:30:00Z', '2026-12-07T10:30:00Z'),
	('sess-standalone-running', '00000000000000000000000000', 'Open Non-Loop Task Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'active', NULL, '{}',
	 '2026-12-08T08:00:00Z', '2026-12-08T08:30:00Z'),
	('sess-loop-running-stopped', '00000000000000000000000000', 'Loop Worker Stopped Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'stopped', NULL, '{}',
	 '2026-12-08T08:05:00Z', '2026-12-08T08:35:00Z'),
	('sess-loop-terminal-cmd', '00000000000000000000000000', 'Loop Terminal Stop Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'active', NULL, '{}',
	 '2026-12-08T08:10:00Z', '2026-12-08T08:40:00Z'),
	('sess-goal-origin', '00000000000000000000000000', 'Goal Origin Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'active', NULL, '{}',
	 '2026-12-08T08:15:00Z', '2026-12-08T08:45:00Z'),
	('sess-goal-prev', '00000000000000000000000000', 'Goal Prior Binding Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'stopped', NULL, '{}',
	 '2026-12-08T08:16:00Z', '2026-12-08T08:46:00Z'),
	('sess-goal-active', '00000000000000000000000000', 'Goal Bound Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'active', NULL, '{}',
	 '2026-12-08T08:20:00Z', '2026-12-08T08:50:00Z'),
	('sess-death-prev', '00000000000000000000000000', 'Confirmed Dead Worker Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'stopped', NULL, '{}',
	 '2026-12-08T08:25:00Z', '2026-12-08T08:55:00Z'),
	('sess-finished-normal', '00000000000000000000000000', 'Finished Normal Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'stopped', NULL, '{}',
	 '2026-12-08T09:00:00Z', '2026-12-08T10:00:00Z'),
	('sess-finished-autotitle', '00000000000000000000000000', 'Auto Title Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'stopped', 'auto-title', '{}',
	 '2026-12-08T09:05:00Z', '2026-12-08T10:05:00Z'),
	('sess-finished-verify', '00000000000000000000000000', 'Verification Session', 'coder', 'claude', 'ws-alpha', 'workspace',
	 'user', 'stopped', 'verification', '{}',
	 '2026-12-08T09:10:00Z', '2026-12-08T10:10:00Z'),
	('sess-secondary-profile', '01K00000000000000000000002', 'Secondary Profile Session', 'coder', 'claude', 'ws-beta', 'workspace',
	 'user', 'stopped', NULL, '{}',
	 '2026-12-08T09:15:00Z', '2026-12-08T10:15:00Z'),
	('sess-beta-termcmd', '00000000000000000000000000', 'Beta Terminal Command Session', 'coder', 'claude', 'ws-beta', 'workspace',
	 'user', 'active', NULL, '{}',
	 '2026-12-08T09:20:00Z', '2026-12-08T09:25:00Z');

INSERT INTO session_health (
	session_id, workspace_id, agent_name, state, health,
	active_prompt, attachable, eligible_for_wake, updated_at
) VALUES
	('sess-standalone-running', 'ws-alpha', 'coder', 'idle', 'healthy', 0, 1, 1, '2026-12-08T08:30:00Z'),
	('sess-loop-running-stopped', 'ws-alpha', 'coder', 'stopped', 'dead', 0, 0, 0, '2026-12-08T08:35:00Z'),
	('sess-loop-terminal-cmd', 'ws-alpha', 'coder', 'prompting', 'healthy', 1, 1, 0, '2026-12-08T08:40:00Z'),
	('sess-goal-active', 'ws-alpha', 'coder', 'idle', 'healthy', 0, 1, 1, '2026-12-08T08:50:00Z');

-- Executed Loop definition snapshots (project workspaces use profile_id = '' at schema 00236).
INSERT INTO loop_definition_snapshots (
	profile_id, workspace_id, definition_digest, definition_version,
	definition_json, byte_size, created_at, last_used_at
) VALUES
	('', 'ws-alpha', '__ACTIVE_DEF_DIGEST__', 1, '__ACTIVE_DEF_JSON__', __ACTIVE_DEF_BYTES__, '2026-12-08T08:00:00Z', '2026-12-08T09:00:00Z'),
	('', 'ws-alpha', '__WATCH_DEF_DIGEST__', 1, '__WATCH_DEF_JSON__', __WATCH_DEF_BYTES__, '2026-12-08T08:00:00Z', '2026-12-08T09:00:00Z'),
	('', 'ws-beta', '__ACTIVE_DEF_DIGEST__', 1, '__ACTIVE_DEF_JSON__', __ACTIVE_DEF_BYTES__, '2026-12-08T08:00:00Z', '2026-12-08T09:00:00Z');

-- Loop runs covering active execution, node states, paused Loop, metadata-less coordinators,
-- quarantined nonzero-token row, retired watch-events, active Goal, and secondary profile.
INSERT INTO loop_runs (
	id, profile_id, workspace_id, loop_name, status, generation,
	last_progress_at, budget_tokens, budget_wall_sec, budget_on_exceeded,
	tokens_used, pause_requested, inputs_json,
	created_at, iteration_cap, started_by_kind, started_by_ref,
	started_origin_kind, started_origin_ref, started_at,
	definition_version, definition_digest, origin_kind, origin_session_id
) VALUES
	('lr-active', '00000000000000000000000000', 'ws-alpha', 'fixture-delivery', 'running', 1,
	 '2026-12-08T09:00:00Z', 100000, 3600, 'halt',
	 8000, 0, '{}',
	 '2026-12-08T08:00:00Z', 5, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:00:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'catalog', NULL),
	('lr-node-states', '00000000000000000000000000', 'ws-alpha', 'fixture-delivery', 'running', 1,
	 '2026-12-08T09:00:00Z', 100000, 3600, 'halt',
	 1200, 0, '{}',
	 '2026-12-08T08:05:00Z', 5, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:05:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'catalog', NULL),
	('lr-paused', '00000000000000000000000000', 'ws-alpha', 'fixture-delivery', 'paused', 1,
	 '2026-12-08T08:50:00Z', 100000, 3600, 'halt',
	 500, 1, '{}',
	 '2026-12-08T08:10:00Z', 5, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:10:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'catalog', NULL),
	('lr-coord-queued-nometadata', '00000000000000000000000000', 'ws-alpha', 'fixture-delivery', 'running', 1,
	 '2026-12-08T09:00:00Z', 100000, 3600, 'halt',
	 0, 0, '{}',
	 '2026-12-08T08:15:00Z', 5, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:15:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'catalog', NULL),
	('lr-coord-leased-nometadata', '00000000000000000000000000', 'ws-alpha', 'fixture-delivery', 'running', 1,
	 '2026-12-08T09:00:00Z', 100000, 3600, 'halt',
	 0, 0, '{}',
	 '2026-12-08T08:20:00Z', 5, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:20:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'catalog', NULL),
	('lr-quarantined-tokens', '00000000000000000000000000', 'ws-alpha', 'fixture-delivery', 'running', 1,
	 '2026-12-08T09:00:00Z', 10000, 3600, 'halt',
	 6000, 0, '{}',
	 '2026-12-08T08:25:00Z', 5, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:25:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'catalog', NULL),
	('lr-watch-retired', '00000000000000000000000000', 'ws-alpha', 'fixture-watch-retired', 'watching', 1,
	 '2026-12-08T09:00:00Z', 50000, 1800, 'halt',
	 0, 0, '{"target_task_id":"task-standalone-completed","target_run_id":"run-loop-completed-bytes","workflow_id":"wf-fixture"}',
	 '2026-12-08T08:30:00Z', 3, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:30:00Z',
	 1, '__WATCH_DEF_DIGEST__', 'catalog', NULL),
	('lr-goal-active', '00000000000000000000000000', 'ws-alpha', 'goal', 'running', 1,
	 '2026-12-08T09:01:00Z', 100000, 3600, 'halt',
	 3200, 0, '{}',
	 '2026-12-08T08:35:00Z', 10, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:35:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'session', 'sess-goal-origin'),
	('lr-beta-secondary', '01K00000000000000000000002', 'ws-beta', 'fixture-delivery', 'running', 1,
	 '2026-12-08T09:00:00Z', 50000, 1800, 'halt',
	 750, 0, '{}',
	 '2026-12-08T08:40:00Z', 5, 'human', 'operator',
	 'cli', 'compozy-cli', '2026-12-08T08:40:00Z',
	 1, '__ACTIVE_DEF_DIGEST__', 'catalog', NULL);

INSERT INTO loop_generations (loop_run_id, generation, parent_generation, origin, created_at) VALUES
	('lr-active', 1, 0, 'initial', '2026-12-08T08:00:00Z'),
	('lr-node-states', 1, 0, 'initial', '2026-12-08T08:05:00Z'),
	('lr-paused', 1, 0, 'initial', '2026-12-08T08:10:00Z'),
	('lr-coord-queued-nometadata', 1, 0, 'initial', '2026-12-08T08:15:00Z'),
	('lr-coord-leased-nometadata', 1, 0, 'initial', '2026-12-08T08:20:00Z'),
	('lr-quarantined-tokens', 1, 0, 'initial', '2026-12-08T08:25:00Z'),
	('lr-watch-retired', 1, 0, 'initial', '2026-12-08T08:30:00Z'),
	('lr-goal-active', 1, 0, 'initial', '2026-12-08T08:35:00Z'),
	('lr-beta-secondary', 1, 0, 'initial', '2026-12-08T08:40:00Z');

INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at) VALUES
	('blob:lr-active:step_done', '{"artifact":"exact-utf8-✓-bytes","size":42}', 42, '2026-12-08T08:02:00Z', '2026-12-08T08:02:00Z');

-- Monotonic loop_run_events with high-water watch_seq = 50 (IT-013, IT-049).
INSERT INTO loop_run_events (watch_seq, id, loop_run_id, workspace_id, seq, kind, payload_json, at) VALUES
	(10, 'lre-active-1', 'lr-active', 'ws-alpha', 1, 'generation_started', '{"generation":1}', '2026-12-08T08:00:01Z'),
	(20, 'lre-active-2', 'lr-active', 'ws-alpha', 2, 'node_succeeded', '{"generation":1,"node_id":"step_done","item_index":0,"task_id":"task-loop-done","task_run_id":"run-loop-completed-bytes","run_status":"completed"}', '2026-12-08T08:02:00Z'),
	(30, 'lre-active-3', 'lr-active', 'ws-alpha', 3, 'token_tick', '{"task_run_id":"run-loop-completed-bytes","tokens_used":4200}', '2026-12-08T08:02:01Z'),
	(40, 'lre-paused-1', 'lr-paused', 'ws-alpha', 1, 'status_changed', '{"from":"running","to":"paused","cause":"operator"}', '2026-12-08T08:50:00Z'),
	(50, 'lre-goal-1', 'lr-goal-active', 'ws-alpha', 1, 'goal_turn_completed', '{"generation":1,"node_id":"converge","turn":2}', '2026-12-08T08:55:00Z');

-- Generation outputs for all Loop runs, including parked watch-events pending refs (IT-017/IT-047),
-- node lifecycle states (IT-009), confirmed-death resume (IT-039), and active Goal (IT-012).
INSERT INTO loop_generation_outputs (
	loop_run_id, generation, node_id, item_index, status, output_ref,
	task_run_id, attempt, next_attempt_at, epoch,
	goal_status, goal_turns_used, goal_turn_limit
) VALUES
	('lr-active', 1, 'step_done', 0, 'succeeded', 'blob:lr-active:step_done', 'run-loop-completed-bytes', 1, NULL, 1, NULL, NULL, NULL),
	('lr-active', 1, 'step_queued', 0, 'enqueued', NULL, 'run-loop-queued', 1, NULL, 1, NULL, NULL, NULL),
	('lr-active', 1, 'step_running', 0, 'running', NULL, 'run-loop-running-stopped', 1, NULL, 1, NULL, NULL, NULL),
	('lr-active', 1, 'step_stopping', 0, 'running', NULL, 'run-loop-termcmd-stop', 1, NULL, 1, NULL, NULL, NULL),
	('lr-active', 1, 'step_resume', 0, 'enqueued', NULL, 'run-loop-death-resume', 2, NULL, 2, NULL, NULL, NULL),
	('lr-active', 1, 'step_gated', 0, 'enqueued', NULL, 'run-loop-task-gated', 1, NULL, 1, NULL, NULL, NULL),
	('lr-active', 1, 'step_task_paused', 0, 'enqueued', NULL, 'run-loop-task-paused', 1, NULL, 1, NULL, NULL, NULL),
	('lr-node-states', 1, 'node_paused', 0, 'paused', NULL, 'run-node-paused-queued', 1, NULL, 1, NULL, NULL, NULL),
	('lr-node-states', 1, 'node_approval', 0, 'waiting', NULL, NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-node-states', 1, 'node_retrying', 0, 'retrying', NULL, 'run-node-retrying-prev', 1, '2026-12-08T10:30:00Z', 1, NULL, NULL, NULL),
	('lr-node-states', 1, 'node_waiting', 0, 'waiting', NULL, NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-node-states', 1, 'node_quarantined', 0, 'quarantined', NULL, NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-paused', 1, 'step_done', 0, 'succeeded', NULL, 'run-paused-done', 1, NULL, 1, NULL, NULL, NULL),
	('lr-quarantined-tokens', 1, 'step_done', 0, 'succeeded', NULL, 'run-quar-valid', 1, NULL, 1, NULL, NULL, NULL),
	('lr-watch-retired', 1, 'watch_task_done', 0, 'waiting',
	 '{"kind":"watch_events_pending","subscriptions":[{"kind":"task.run.completed","filter":"event.task_id == inputs.target_task_id"}],"cursors":{"task_events":5},"cursor_version":1}',
	 NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-watch-retired', 1, 'watch_coord_spawn', 0, 'waiting',
	 '{"kind":"watch_events_pending","subscriptions":[{"kind":"coordinator.spawned","filter":"event.payload.workflow_id == inputs.workflow_id"}],"cursors":{"event_summaries":2},"cursor_version":1}',
	 NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-watch-retired', 1, 'watch_mixed', 0, 'waiting',
	 '{"kind":"watch_events_pending","subscriptions":[{"kind":"task.blocked","filter":"event.task_id == inputs.target_task_id"},{"kind":"loop.node.terminal","filter":"event.payload.run_status == \"completed\""}],"cursors":{"task_events":5,"loop_run_events":20},"cursor_version":1}',
	 NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-watch-retired', 1, 'watch_retired_field', 0, 'waiting',
	 '{"kind":"watch_events_pending","subscriptions":[{"kind":"loop.node.terminal","filter":"event.payload.task_run_id == inputs.target_run_id"}],"cursors":{"loop_run_events":20},"cursor_version":1}',
	 NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-watch-retired', 1, 'watch_live_status', 0, 'waiting',
	 '{"kind":"watch_events_pending","subscriptions":[{"kind":"loop.node.terminal","filter":"event.payload.run_status == \"completed\""}],"cursors":{"loop_run_events":20},"cursor_version":1}',
	 NULL, 1, NULL, 1, NULL, NULL, NULL),
	('lr-goal-active', 1, 'converge', 0, 'awaiting_goal', NULL, 'run-goal-seg-active', 1, NULL, 1, 'active', 2, 10),
	('lr-beta-secondary', 1, 'step_done', 0, 'succeeded', NULL, 'run-beta-secondary-done', 1, NULL, 1, NULL, NULL, NULL);

-- Node controls, waits, and approval requests for lr-node-states (IT-009) and death-resume streak (IT-039).
INSERT INTO loop_node_controls (
	loop_run_id, node_id, paused, pause_actor_kind, pause_actor_id, pause_reason, pause_requested_at,
	quarantined, quarantine_entry_json, quarantined_at,
	death_resume_streak, revision, updated_at
) VALUES
	('lr-node-states', 'node_paused', 1, 'human', 'operator', 'hold for review', '2026-12-08T08:40:00Z',
	 0, NULL, NULL, 0, 1, '2026-12-08T08:40:00Z'),
	('lr-node-states', 'node_quarantined', 0, NULL, NULL, NULL, NULL,
	 1, '{"node_id":"node_quarantined","input_ref":"loop-run:lr-node-states:node:node_quarantined:input","episodes":[{"generation":1,"quarantined_at":"2026-12-08T08:45:00Z","attempts":[{"node_id":"node_quarantined","attempt":1,"failure_class":"transport","failure_code":"provider_down","cause":"upstream unavailable","disposition":"quarantined","started_at":"2026-12-08T08:44:00Z","ended_at":"2026-12-08T08:45:00Z"}]}]}',
	 '2026-12-08T08:45:00Z', 0, 1, '2026-12-08T08:45:00Z'),
	('lr-active', 'step_resume', 0, NULL, NULL, NULL, NULL,
	 0, NULL, NULL, 1, 1, '2026-12-08T08:55:00Z');

INSERT INTO loop_node_waits (
	loop_run_id, generation, node_id, item_index, kind, resume_at, claim_state, issued_epoch, created_at
) VALUES
	('lr-node-states', 1, 'node_waiting', 0, 'timer', '2026-12-08T12:00:00Z', 'waiting', 1, '2026-12-08T08:42:00Z'),
	('lr-node-states', 1, 'node_approval', 0, 'request', NULL, 'waiting', 1, '2026-12-08T08:43:00Z');

INSERT INTO loop_requests (
	workspace_id, loop_run_id, generation, node_id, item_index, kind, state,
	prompt, context_preview_json, decisions_json, opened_at
) VALUES
	('ws-alpha', 'lr-node-states', 1, 'node_approval', 0, 'review', 'pending',
	 'Approve deployment stage?', '{}', '["approve","reject"]', '2026-12-08T08:43:00Z');

-- Active Goal state: session bindings (failed epoch 1 + creating epoch 2), retry witness (IT-040),
-- checkpoint, turns, judge attempts, pending prompt queue row, and frozen cleanup row (IT-012).
INSERT INTO loop_session_bindings (
	loop_run_id, handle, binding_epoch, binding_attempt_id, session_id, workspace_id,
	creation_profile_ref, policy_spec_digest, creation_digest, ownership, state,
	failure_code, created_at, activated_at, failed_at, closed_at
) VALUES
	('lr-goal-active', 'goal:primary', 1, 'bind-att-1', 'sess-goal-prev', 'ws-alpha',
	 'prof-ref-1', 'policy-dig-1', 'create-dig-1', 'run-owned', 'failed',
	 'provider_unavailable', '2026-12-08T09:00:00Z', NULL, '2026-12-08T09:01:00Z', NULL),
	('lr-goal-active', 'goal:primary', 2, 'bind-att-2', 'sess-goal-active', 'ws-alpha',
	 'prof-ref-1', 'policy-dig-1', 'create-dig-2', 'run-owned', 'creating',
	 NULL, '2026-12-08T09:01:00Z', NULL, NULL, NULL);

INSERT INTO loop_goal_binding_retry_witnesses (
	loop_run_id, handle, failed_binding_epoch, request_digest, created_at
) VALUES
	('lr-goal-active', 'goal:primary', 1, '__GOAL_WITNESS_DIGEST__', '2026-12-08T09:01:00Z');

INSERT INTO loop_goal_checkpoints (
	loop_run_id, generation, node_id, item_index, control_epoch,
	phase, goal_status, turns_used, turn_limit, broken_streak, recovery_streak,
	task_run_id, queue_entry_id, prompt_id, prompt_kind, prompt_attempt,
	context_state, usage_sequence, usage_pending_after_sequence,
	session_id, binding_handle, binding_epoch, context_nudge_ratio,
	control_grant_id, control_grant_consumed, judge_attempt_id, updated_at
) VALUES
	('lr-goal-active', 1, 'converge', 0, 2,
	 'queued', 'active', 2, 10, 0, 0,
	 'run-goal-seg-active', 'q-goal-prompt-2', 'goal-prompt-2', 'continuation', 2,
	 'known', 4, NULL,
	 'sess-goal-active', 'goal:primary', 2, 0.8,
	 0, 1, 'judge-att-1', '2026-12-08T09:01:00Z');

INSERT INTO loop_goal_turns (
	loop_run_id, seq, generation, node_id, item_index, turn,
	session_id, binding_handle, binding_epoch, prompt_id, prompt_attempt,
	usage_base_tokens, result_status, stop_reason, reason_code, verdict_outcome,
	tokens_used, actor_kind, actor_id, started_at, ended_at
) VALUES
	('lr-goal-active', 1, 1, 'converge', 0, 1,
	 'sess-goal-prev', 'goal:primary', 1, 'goal-prompt-0', 0,
	 0, 'completed', 'end_turn', NULL, 'rejected',
	 1400, 'daemon', 'goal-runtime', '2026-12-08T08:40:00Z', '2026-12-08T08:45:00Z'),
	('lr-goal-active', 2, 1, 'converge', 0, 2,
	 'sess-goal-prev', 'goal:primary', 1, 'goal-prompt-1', 0,
	 1400, 'completed', 'end_turn', NULL, 'rejected',
	 1800, 'daemon', 'goal-runtime', '2026-12-08T08:46:00Z', '2026-12-08T08:55:00Z');

INSERT INTO loop_goal_judge_attempts (
	attempt_id, loop_run_id, generation, node_id, item_index, turn,
	judge_digest, status, outcome, tokens_used, usage_base_tokens, started_at, completed_at
) VALUES
	('judge-att-1', 'lr-goal-active', 1, 'converge', 0, 2,
	 'sha256:judge-fixture-1', 'completed', 'rejected', 350, 1400, '2026-12-08T08:55:00Z', '2026-12-08T08:56:00Z');

INSERT INTO loop_session_cleanup (
	cleanup_id, workspace_id, loop_run_id, source_kind, source_id, source_epoch,
	session_id, cause, created_at, completed_at
) VALUES
	('cleanup-goal-prev', 'ws-alpha', 'lr-goal-active', 'task-run', 'run-goal-seg-prev', 0,
	 'sess-goal-prev', 'reseed', '2026-12-08T09:01:00Z', NULL);

-- Standalone (non-Loop) Tasks covering every Task status + global scope + secondary profile.
INSERT INTO tasks (
	id, profile_id, identifier, scope, workspace_id, parent_task_id,
	title, description, priority, max_attempts, status,
	approval_policy, approval_state, owner_kind, owner_ref,
	created_by_kind, created_by_ref, origin_kind, origin_ref,
	created_at, updated_at, closed_at, metadata_json,
	paused, paused_by, paused_at, paused_reason,
	review_policy, review_round, last_review_outcome,
	needs_attention_reason, needs_attention_at, needs_attention_by_kind, needs_attention_by_ref
) VALUES
	('task-standalone-draft', '00000000000000000000000000', 'T-1', 'workspace', 'ws-alpha', NULL,
	 'Draft standalone task', 'Draft description', 'low', 3, 'draft',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-07T08:00:00Z', '2026-12-07T08:00:00Z', NULL, '{"source":"fixture"}',
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-pending', '00000000000000000000000000', 'T-2', 'workspace', 'ws-alpha', NULL,
	 'Pending standalone task', 'Pending description', 'medium', 3, 'pending',
	 'none', 'not_required', 'human', 'operator',
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-07T08:05:00Z', '2026-12-07T08:05:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-ready', '00000000000000000000000000', 'T-3', 'workspace', 'ws-alpha', NULL,
	 'Ready standalone task', 'Ready description', 'high', 4, 'ready',
	 'none', 'not_required', 'pool', 'default',
	 'human', 'operator', 'web', 'web-ui',
	 '2026-12-07T08:10:00Z', '2026-12-07T08:10:00Z', NULL, NULL,
	 0, '', NULL, '', 'on_success', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-blocked', '00000000000000000000000000', 'T-4', 'workspace', 'ws-alpha', NULL,
	 'Blocked standalone task', 'Waiting on dependency and block', 'medium', 3, 'blocked',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-07T08:15:00Z', '2026-12-07T08:15:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-needs-attn', '00000000000000000000000000', 'T-5', 'workspace', 'ws-alpha', NULL,
	 'Needs attention standalone task', 'Escalated task', 'urgent', 3, 'needs_attention',
	 'none', 'not_required', NULL, NULL,
	 'daemon', 'scheduler', 'daemon', 'scheduler',
	 '2026-12-07T08:20:00Z', '2026-12-07T08:20:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL,
	 'starvation limit reached', '2026-12-07T08:25:00Z', 'daemon', 'scheduler'),
	('task-standalone-in-progress', '00000000000000000000000000', 'T-6', 'workspace', 'ws-alpha', NULL,
	 'In-progress standalone task', 'Open non-Loop work retired on upgrade', 'high', 3, 'in_progress',
	 'none', 'not_required', 'agent_session', 'sess-standalone-running',
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-08T08:00:00Z', '2026-12-08T08:30:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-completed', '00000000000000000000000000', 'T-7', 'workspace', 'ws-alpha', NULL,
	 'Completed standalone task', 'Reviewed and finished', 'medium', 3, 'completed',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-07T07:00:00Z', '2026-12-07T07:30:00Z', '2026-12-07T07:30:00Z', NULL,
	 0, '', NULL, '', 'on_success', 1, 'approved', NULL, NULL, NULL, NULL),
	('task-standalone-failed', '00000000000000000000000000', 'T-8', 'workspace', 'ws-alpha', NULL,
	 'Failed standalone task', 'Operator forced failure', 'medium', 3, 'failed',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-07T07:10:00Z', '2026-12-07T07:40:00Z', '2026-12-07T07:40:00Z', NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-canceled', '00000000000000000000000000', 'T-9', 'workspace', 'ws-beta', NULL,
	 'Canceled standalone task in beta', 'Canceled in ws-beta', 'low', 3, 'canceled',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-07T07:20:00Z', '2026-12-07T07:50:00Z', '2026-12-07T07:50:00Z', NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-global-queued', '00000000000000000000000000', 'T-10', 'global', NULL, NULL,
	 'Global queued task', 'User-scoped queued task with starvation', 'medium', 3, 'ready',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-08T07:00:00Z', '2026-12-08T07:00:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-claimed', '00000000000000000000000000', 'T-11', 'workspace', 'ws-alpha', NULL,
	 'Claimed standalone task', 'Has a claimed run', 'medium', 3, 'in_progress',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-08T07:05:00Z', '2026-12-08T07:05:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-starting', '00000000000000000000000000', 'T-12', 'workspace', 'ws-alpha', NULL,
	 'Starting standalone task', 'Has a starting run', 'medium', 3, 'in_progress',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-08T07:10:00Z', '2026-12-08T07:10:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-run-attn', '00000000000000000000000000', 'T-13', 'workspace', 'ws-alpha', NULL,
	 'Standalone task with needs_attention run', 'Has a needs_attention run', 'medium', 3, 'needs_attention',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-08T07:15:00Z', '2026-12-08T07:15:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL,
	 'run needs attention', '2026-12-08T07:16:00Z', 'daemon', 'scheduler'),
	('task-standalone-beta-secondary', '01K00000000000000000000002', 'T-14', 'workspace', 'ws-beta', NULL,
	 'Secondary profile standalone task', 'Scoped to work profile', 'medium', 3, 'completed',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-07T08:00:00Z', '2026-12-07T08:30:00Z', '2026-12-07T08:30:00Z', NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL),
	('task-standalone-with-termcmd', '00000000000000000000000000', 'T-15', 'workspace', 'ws-beta', NULL,
	 'Beta task with pending terminal command', 'Exercises workspace delete after archive (IT-038)', 'medium', 3, 'in_progress',
	 'none', 'not_required', NULL, NULL,
	 'human', 'operator', 'cli', 'compozy-cli',
	 '2026-12-08T09:20:00Z', '2026-12-08T09:25:00Z', NULL, NULL,
	 0, '', NULL, '', 'none', 0, NULL, NULL, NULL, NULL, NULL);

-- Loop-backed Tasks (coordinators, workers, Goal segment, task-gated, task-paused, parked cell with no run).
INSERT INTO tasks (
	id, profile_id, scope, workspace_id, title, priority, max_attempts, status,
	approval_policy, approval_state, created_by_kind, created_by_ref, origin_kind, origin_ref,
	created_at, updated_at, metadata_json, paused, paused_by, paused_at, paused_reason
) VALUES
	('loop.lr-active.coordinator', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop coordinator fixture-delivery', 'medium', 3, 'in_progress',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:00:00Z', '2026-12-08T08:00:00Z', '{"loop_run_id":"lr-active","loop_name":"fixture-delivery","workspace_id":"ws-alpha"}',
	 0, '', NULL, ''),
	('task-loop-done', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell step_done', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:00:01Z', '2026-12-08T08:02:00Z', '{"loop_run_id":"lr-active","generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-queued', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell step_queued', 'high', 4, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:03:00Z', '2026-12-08T08:03:00Z', '{"loop_run_id":"lr-active","generation":1,"node_id":"step_queued","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-running', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell step_running', 'medium', 3, 'in_progress',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:05:00Z', '2026-12-08T08:35:00Z', '{"loop_run_id":"lr-active","generation":1,"node_id":"step_running","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-stopping', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell step_stopping', 'medium', 3, 'in_progress',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:10:00Z', '2026-12-08T08:40:00Z', '{"loop_run_id":"lr-active","generation":1,"node_id":"step_stopping","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-resume', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell step_resume', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:25:00Z', '2026-12-08T08:55:00Z', '{"loop_run_id":"lr-active","generation":1,"node_id":"step_resume","item_index":0,"attempt":2,"epoch":2}',
	 0, '', NULL, ''),
	('task-loop-gated', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell step_gated with retired manual approval gate', 'medium', 3, 'ready',
	 'manual', 'pending', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:26:00Z', '2026-12-08T08:26:00Z', '{"loop_run_id":"lr-active","generation":1,"node_id":"step_gated","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-paused', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell step_task_paused with operator task pause', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:27:00Z', '2026-12-08T08:27:00Z', '{"loop_run_id":"lr-active","generation":1,"node_id":"step_task_paused","item_index":0,"attempt":1,"epoch":1}',
	 1, 'human', '2026-12-08T08:28:00Z', 'operator task pause'),
	('task-loop-node-paused', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell node_paused', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:40:00Z', '2026-12-08T08:40:00Z', '{"loop_run_id":"lr-node-states","generation":1,"node_id":"node_paused","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-node-retrying', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Loop cell node_retrying', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:41:00Z', '2026-12-08T08:41:00Z', '{"loop_run_id":"lr-node-states","generation":1,"node_id":"node_retrying","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-node-quarantined-cell', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Parked quarantined Loop cell with no run', 'medium', 3, 'needs_attention',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:45:00Z', '2026-12-08T08:45:00Z', '{"loop_run_id":"lr-node-states","generation":1,"node_id":"node_quarantined","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-loop-paused-done', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Paused Loop completed cell', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:10:00Z', '2026-12-08T08:15:00Z', '{"loop_run_id":"lr-paused","generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('loop.lr-coord-queued-nometadata.coordinator', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Queued coordinator without metadata', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:15:00Z', '2026-12-08T08:15:00Z', NULL,
	 0, '', NULL, ''),
	('loop.lr-coord-leased-nometadata.coordinator', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Leased coordinator without metadata', 'medium', 3, 'in_progress',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:20:00Z', '2026-12-08T08:20:00Z', NULL,
	 0, '', NULL, ''),
	('task-quar-valid', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Quarantined Loop valid cell', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:25:00Z', '2026-12-08T08:26:00Z', '{"loop_run_id":"lr-quarantined-tokens","generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, ''),
	('task-quar-nonzero', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Quarantined worker without cell metadata and nonzero tokens', 'medium', 3, 'ready',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:27:00Z', '2026-12-08T08:27:00Z', NULL,
	 0, '', NULL, ''),
	('task-goal-active', '00000000000000000000000000', 'workspace', 'ws-alpha',
	 'Active Goal segment cell', 'high', 3, 'in_progress',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:35:00Z', '2026-12-08T09:01:00Z', '{"loop_run_id":"lr-goal-active","generation":1,"node_id":"converge","item_index":0,"attempt":1,"epoch":1,"goal_segment_epoch":2}',
	 0, '', NULL, ''),
	('task-beta-secondary-done', '01K00000000000000000000002', 'workspace', 'ws-beta',
	 'Secondary profile Loop cell', 'medium', 3, 'completed',
	 'none', 'not_required', 'daemon', 'loop.coordinator', 'daemon', 'loop.coordinator',
	 '2026-12-08T08:40:00Z', '2026-12-08T08:45:00Z', '{"loop_run_id":"lr-beta-secondary","generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 0, '', NULL, '');

-- Task runs covering ALL 8 statuses (queued, claimed, starting, running, completed, failed, canceled, needs_attention),
-- raw claim tokens (for redaction proofs), Loop executions, metadata-less coordinators, Goal segment, and death-resume.
INSERT INTO task_runs (
	id, task_id, workspace_id, status, attempt, recovery_count, previous_run_id, failure_kind,
	claimed_by_kind, claimed_by_ref, session_id, origin_kind, origin_ref, idempotency_key,
	designation_group_id, queued_at, claimed_at, started_at, ended_at, error,
	metadata_json, result_json, claim_token, claim_token_hash, lease_until, heartbeat_at,
	run_kind, loop_run_id, tokens_used
) VALUES
	-- Standalone non-Loop runs across all 8 statuses:
	('run-standalone-queued', 'task-standalone-global-queued', NULL, 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'cli', 'compozy-cli', 'idem-standalone-queued',
	 '', '2026-12-08T07:00:00Z', NULL, NULL, NULL, NULL,
	 '{"kind":"standalone"}', NULL, NULL, NULL, NULL, NULL,
	 'worker', NULL, 0),
	('run-standalone-claimed', 'task-standalone-claimed', 'ws-alpha', 'claimed', 1, 0, NULL, '',
	 'daemon', 'worker-pool', NULL, 'cli', 'compozy-cli', 'idem-standalone-claimed',
	 '', '2026-12-08T07:05:00Z', '2026-12-08T07:06:00Z', NULL, NULL, NULL,
	 NULL, NULL, 'COMPOZY_CLAIM_fixture_standalone_claimed_0001', 'sha256:standalone-claimed-hash', '2026-12-08T12:00:00Z', '2026-12-08T07:06:00Z',
	 'worker', NULL, 0),
	('run-standalone-starting', 'task-standalone-starting', 'ws-alpha', 'starting', 1, 0, NULL, '',
	 'daemon', 'worker-pool', NULL, 'cli', 'compozy-cli', 'idem-standalone-starting',
	 '', '2026-12-08T07:10:00Z', '2026-12-08T07:11:00Z', NULL, NULL, NULL,
	 NULL, NULL, 'COMPOZY_CLAIM_fixture_standalone_starting_0002', 'sha256:standalone-starting-hash', '2026-12-08T12:00:00Z', '2026-12-08T07:11:00Z',
	 'worker', NULL, 0),
	('run-standalone-running', 'task-standalone-in-progress', 'ws-alpha', 'running', 1, 0, NULL, '',
	 'agent_session', 'sess-standalone-running', 'sess-standalone-running', 'cli', 'compozy-cli', 'idem-standalone-running',
	 '', '2026-12-08T08:00:00Z', '2026-12-08T08:01:00Z', '2026-12-08T08:02:00Z', NULL, NULL,
	 NULL, NULL, 'COMPOZY_CLAIM_fixture_standalone_running_0003', 'sha256:standalone-running-hash', '2026-12-08T12:00:00Z', '2026-12-08T08:30:00Z',
	 'worker', NULL, 420),
	('run-standalone-completed', 'task-standalone-completed', 'ws-alpha', 'completed', 1, 0, NULL, '',
	 'daemon', 'worker-pool', NULL, 'cli', 'compozy-cli', 'idem-standalone-completed',
	 'dg-standalone-1', '2026-12-07T07:00:00Z', '2026-12-07T07:01:00Z', '2026-12-07T07:02:00Z', '2026-12-07T07:30:00Z', NULL,
	 '{"review_checked":true}', '{"ok":true}', NULL, 'sha256:standalone-completed-hash', NULL, NULL,
	 'worker', NULL, 610),
	('run-standalone-failed', 'task-standalone-failed', 'ws-alpha', 'failed', 1, 0, NULL, 'operator_forced',
	 'daemon', 'worker-pool', NULL, 'cli', 'compozy-cli', 'idem-standalone-failed',
	 '', '2026-12-07T07:10:00Z', '2026-12-07T07:11:00Z', '2026-12-07T07:12:00Z', '2026-12-07T07:40:00Z', 'operator forced failure',
	 NULL, NULL, NULL, 'sha256:standalone-failed-hash', NULL, NULL,
	 'worker', NULL, 150),
	('run-standalone-canceled', 'task-standalone-canceled', 'ws-beta', 'canceled', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'cli', 'compozy-cli', 'idem-standalone-canceled',
	 '', '2026-12-07T07:20:00Z', NULL, NULL, '2026-12-07T07:50:00Z', 'canceled by operator',
	 NULL, NULL, NULL, NULL, NULL, NULL,
	 'worker', NULL, 0),
	('run-standalone-needs-attn', 'task-standalone-run-attn', 'ws-alpha', 'needs_attention', 1, 1, NULL, '',
	 NULL, NULL, NULL, 'cli', 'compozy-cli', 'idem-standalone-attn',
	 '', '2026-12-08T07:15:00Z', NULL, NULL, NULL, 'lease recovery exhausted',
	 NULL, NULL, NULL, NULL, NULL, NULL,
	 'worker', NULL, 95),
	('run-standalone-beta-secondary', 'task-standalone-beta-secondary', 'ws-beta', 'completed', 1, 0, NULL, '',
	 'daemon', 'worker-pool', NULL, 'cli', 'compozy-cli', 'idem-standalone-beta-sec',
	 '', '2026-12-07T08:00:00Z', '2026-12-07T08:01:00Z', '2026-12-07T08:02:00Z', '2026-12-07T08:30:00Z', NULL,
	 NULL, '{"profile":"work"}', NULL, 'sha256:beta-sec-hash', NULL, NULL,
	 'worker', NULL, 300),
	('run-standalone-termcmd', 'task-standalone-with-termcmd', 'ws-beta', 'running', 1, 0, NULL, '',
	 'agent_session', 'sess-beta-termcmd', 'sess-beta-termcmd', 'cli', 'compozy-cli', 'idem-standalone-termcmd',
	 '', '2026-12-08T09:20:00Z', '2026-12-08T09:21:00Z', '2026-12-08T09:22:00Z', NULL, NULL,
	 NULL, NULL, 'COMPOZY_CLAIM_fixture_beta_termcmd_0004', 'sha256:beta-termcmd-hash', '2026-12-08T12:00:00Z', '2026-12-08T09:25:00Z',
	 'worker', NULL, 50),

	-- Loop-owned runs for lr-active (sum = 4200 + 1800 + 900 + 1100 = 8000):
	('run-loop-active-coord', 'loop.lr-active.coordinator', 'ws-alpha', 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator', 'loop.coordinator.lr-active.1',
	 '', '2026-12-08T08:00:00Z', NULL, NULL, NULL, NULL,
	 NULL, NULL, NULL, NULL, NULL, NULL,
	 'coordinator', 'lr-active', 0),
	('run-loop-completed-bytes', 'task-loop-done', 'ws-alpha', 'completed', 1, 0, NULL, '',
	 'daemon', 'loop-worker', NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-active.step_done.1',
	 '', '2026-12-08T08:00:01Z', '2026-12-08T08:00:02Z', '2026-12-08T08:00:03Z', '2026-12-08T08:02:00Z', NULL,
	 '{"generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 '{"artifact":"exact-utf8-✓-bytes","size":42}',
	 NULL, 'sha256:loop-done-hash', NULL, NULL,
	 'worker', 'lr-active', 4200),
	('run-loop-queued', 'task-loop-queued', 'ws-alpha', 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-active.step_queued.1',
	 '', '2026-12-08T08:03:00Z', NULL, NULL, NULL, NULL,
	 '{"generation":1,"node_id":"step_queued","item_index":0,"attempt":1,"epoch":1}',
	 NULL, NULL, NULL, NULL, NULL,
	 'worker', 'lr-active', 0),
	('run-loop-running-stopped', 'task-loop-running', 'ws-alpha', 'running', 1, 0, NULL, '',
	 'agent_session', 'sess-loop-running-stopped', 'sess-loop-running-stopped', 'daemon', 'loop.coordinator', 'loop.worker.lr-active.step_running.1',
	 '', '2026-12-08T08:05:00Z', '2026-12-08T08:05:05Z', '2026-12-08T08:05:10Z', NULL, NULL,
	 '{"generation":1,"node_id":"step_running","item_index":0,"attempt":1,"epoch":1}',
	 NULL, 'COMPOZY_CLAIM_fixture_loop_running_0005', 'sha256:loop-running-hash', '2026-12-08T12:00:00Z', '2026-12-08T08:35:00Z',
	 'worker', 'lr-active', 1800),
	('run-loop-termcmd-stop', 'task-loop-stopping', 'ws-alpha', 'running', 1, 0, NULL, '',
	 'agent_session', 'sess-loop-terminal-cmd', 'sess-loop-terminal-cmd', 'daemon', 'loop.coordinator', 'loop.worker.lr-active.step_stopping.1',
	 '', '2026-12-08T08:10:00Z', '2026-12-08T08:10:05Z', '2026-12-08T08:10:10Z', NULL, NULL,
	 '{"generation":1,"node_id":"step_stopping","item_index":0,"attempt":1,"epoch":1}',
	 NULL, 'COMPOZY_CLAIM_fixture_loop_stop_0006', 'sha256:loop-stop-hash', '2026-12-08T12:00:00Z', '2026-12-08T08:40:00Z',
	 'worker', 'lr-active', 900),
	('run-loop-death-prev', 'task-loop-resume', 'ws-alpha', 'failed', 1, 0, NULL, '',
	 'agent_session', 'sess-death-prev', 'sess-death-prev', 'daemon', 'loop.coordinator', 'loop.worker.lr-active.step_resume.1',
	 '', '2026-12-08T08:25:00Z', '2026-12-08T08:25:05Z', '2026-12-08T08:25:10Z', '2026-12-08T08:54:00Z', 'confirmed_session_death',
	 '{"generation":1,"node_id":"step_resume","item_index":0,"attempt":1,"epoch":1}',
	 NULL, NULL, 'sha256:loop-death-prev-hash', NULL, NULL,
	 'worker', 'lr-active', 1100),
	('run-loop-death-resume', 'task-loop-resume', 'ws-alpha', 'queued', 2, 0, 'run-loop-death-prev', '',
	 NULL, NULL, NULL, 'daemon', 'loop.death-resume:lr-active', 'loop.death-resume.lr-active.1.step_resume.0.2',
	 '', '2026-12-08T08:55:00Z', NULL, NULL, NULL, NULL,
	 '{"generation":1,"node_id":"step_resume","item_index":0,"attempt":2,"epoch":2,"continuation_kind":"death_resume","resume_from_task_run_id":"run-loop-death-prev","resume_from_session_id":"sess-death-prev"}',
	 NULL, NULL, NULL, NULL, NULL,
	 'worker', 'lr-active', 0),
	('run-loop-task-gated', 'task-loop-gated', 'ws-alpha', 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-active.step_gated.1',
	 '', '2026-12-08T08:26:00Z', NULL, NULL, NULL, NULL,
	 '{"generation":1,"node_id":"step_gated","item_index":0,"attempt":1,"epoch":1}',
	 NULL, NULL, NULL, NULL, NULL,
	 'worker', 'lr-active', 0),
	('run-loop-task-paused', 'task-loop-paused', 'ws-alpha', 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-active.step_task_paused.1',
	 '', '2026-12-08T08:27:00Z', NULL, NULL, NULL, NULL,
	 '{"generation":1,"node_id":"step_task_paused","item_index":0,"attempt":1,"epoch":1}',
	 NULL, NULL, NULL, NULL, NULL,
	 'worker', 'lr-active', 0),

	-- Loop runs for lr-node-states and lr-paused:
	('run-node-paused-queued', 'task-loop-node-paused', 'ws-alpha', 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-node-states.node_paused.1',
	 '', '2026-12-08T08:40:00Z', NULL, NULL, NULL, NULL,
	 '{"generation":1,"node_id":"node_paused","item_index":0,"attempt":1,"epoch":1}',
	 NULL, NULL, NULL, NULL, NULL,
	 'worker', 'lr-node-states', 0),
	('run-node-retrying-prev', 'task-loop-node-retrying', 'ws-alpha', 'failed', 1, 0, NULL, '',
	 'daemon', 'loop-worker', NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-node-states.node_retrying.1',
	 '', '2026-12-08T08:41:00Z', '2026-12-08T08:41:05Z', '2026-12-08T08:41:10Z', '2026-12-08T08:42:00Z', 'transient error',
	 '{"generation":1,"node_id":"node_retrying","item_index":0,"attempt":1,"epoch":1}',
	 NULL, NULL, 'sha256:node-retrying-hash', NULL, NULL,
	 'worker', 'lr-node-states', 1200),
	('run-paused-done', 'task-loop-paused-done', 'ws-alpha', 'completed', 1, 0, NULL, '',
	 'daemon', 'loop-worker', NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-paused.step_done.1',
	 '', '2026-12-08T08:10:00Z', '2026-12-08T08:11:00Z', '2026-12-08T08:12:00Z', '2026-12-08T08:15:00Z', NULL,
	 '{"generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 '{"ok":true}', NULL, 'sha256:paused-done-hash', NULL, NULL,
	 'worker', 'lr-paused', 500),

	-- Metadata-less coordinators (IT-045): one queued with admitted terminal command, one leased:
	('run-coord-queued-nometadata', 'loop.lr-coord-queued-nometadata.coordinator', 'ws-alpha', 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator', 'loop.coordinator.lr-coord-queued-nometadata.1',
	 '', '2026-12-08T08:15:00Z', NULL, NULL, NULL, NULL,
	 NULL, NULL, NULL, NULL, NULL, NULL,
	 'coordinator', 'lr-coord-queued-nometadata', 0),
	('run-coord-leased-nometadata', 'loop.lr-coord-leased-nometadata.coordinator', 'ws-alpha', 'claimed', 1, 0, NULL, '',
	 'daemon', 'loop.coordinator', NULL, 'daemon', 'loop.coordinator', 'loop.coordinator.lr-coord-leased-nometadata.1',
	 '', '2026-12-08T08:20:00Z', '2026-12-08T08:20:05Z', NULL, NULL, NULL,
	 NULL, NULL, 'COMPOZY_CLAIM_fixture_coord_leased_0007', 'sha256:coord-leased-hash', '2026-12-08T23:59:59Z', '2026-12-08T08:20:05Z',
	 'coordinator', 'lr-coord-leased-nometadata', 0),

	-- Quarantined nonzero-token worker with no cell metadata (IT-046 & IT-050):
	('run-quar-valid', 'task-quar-valid', 'ws-alpha', 'completed', 1, 0, NULL, '',
	 'daemon', 'loop-worker', NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-quarantined-tokens.step_done.1',
	 '', '2026-12-08T08:25:00Z', '2026-12-08T08:25:05Z', '2026-12-08T08:25:10Z', '2026-12-08T08:26:00Z', NULL,
	 '{"generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 '{"ok":true}', NULL, 'sha256:quar-valid-hash', NULL, NULL,
	 'worker', 'lr-quarantined-tokens', 1500),
	('run-quar-nonzero', 'task-quar-nonzero', 'ws-alpha', 'queued', 1, 0, NULL, '',
	 NULL, NULL, NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-quarantined-tokens.unknown.1',
	 '', '2026-12-08T08:27:00Z', NULL, NULL, NULL, NULL,
	 NULL, NULL, NULL, NULL, NULL, NULL,
	 'worker', 'lr-quarantined-tokens', 4500),

	-- Active Goal segment run (IT-012/IT-040):
	('run-goal-seg-active', 'task-goal-active', 'ws-alpha', 'running', 1, 0, NULL, '',
	 'daemon', 'goal-runtime', 'sess-goal-active', 'daemon', 'loop.coordinator', 'loop.goal.lr-goal-active.converge.2',
	 '', '2026-12-08T08:35:00Z', '2026-12-08T08:35:05Z', '2026-12-08T08:35:10Z', NULL, NULL,
	 '{"generation":1,"node_id":"converge","item_index":0,"attempt":1,"epoch":1,"goal_segment_epoch":2}',
	 NULL, 'COMPOZY_CLAIM_fixture_goal_seg_0008', 'sha256:goal-seg-hash', '2026-12-08T12:00:00Z', '2026-12-08T09:01:00Z',
	 'worker', 'lr-goal-active', 3200),

	-- Secondary profile Loop run (IT-027/IT-043):
	('run-beta-secondary-done', 'task-beta-secondary-done', 'ws-beta', 'completed', 1, 0, NULL, '',
	 'daemon', 'loop-worker', NULL, 'daemon', 'loop.coordinator', 'loop.worker.lr-beta-secondary.step_done.1',
	 '', '2026-12-08T08:40:00Z', '2026-12-08T08:40:05Z', '2026-12-08T08:40:10Z', '2026-12-08T08:45:00Z', NULL,
	 '{"generation":1,"node_id":"step_done","item_index":0,"attempt":1,"epoch":1}',
	 '{"workspace":"beta","profile":"work"}', NULL, 'sha256:beta-loop-done-hash', NULL, NULL,
	 'worker', 'lr-beta-secondary', 750);

-- Set current_run_id projections before inserting terminal commands (whose trigger guards task_runs updates).
UPDATE tasks SET current_run_id = 'run-standalone-running' WHERE id = 'task-standalone-in-progress';
UPDATE tasks SET current_run_id = 'run-standalone-completed' WHERE id = 'task-standalone-completed';
UPDATE tasks SET current_run_id = 'run-standalone-failed' WHERE id = 'task-standalone-failed';
UPDATE tasks SET current_run_id = 'run-standalone-canceled' WHERE id = 'task-standalone-canceled';
UPDATE tasks SET current_run_id = 'run-standalone-queued' WHERE id = 'task-standalone-global-queued';
UPDATE tasks SET current_run_id = 'run-standalone-termcmd' WHERE id = 'task-standalone-with-termcmd';
UPDATE tasks SET current_run_id = 'run-loop-queued' WHERE id = 'task-loop-queued';
UPDATE tasks SET current_run_id = 'run-loop-running-stopped' WHERE id = 'task-loop-running';
UPDATE tasks SET current_run_id = 'run-loop-termcmd-stop' WHERE id = 'task-loop-stopping';
UPDATE tasks SET current_run_id = 'run-loop-death-resume' WHERE id = 'task-loop-resume';
UPDATE tasks SET current_run_id = 'run-goal-seg-active' WHERE id = 'task-goal-active';

-- Remaining Task-family archive tables (every one of the 17 tables populated for IT-019 export):
INSERT INTO task_run_idempotency (idempotency_key, origin_kind, origin_ref, run_id, created_at) VALUES
	('idem-standalone-completed', 'cli', 'compozy-cli', 'run-standalone-completed', '2026-12-07T07:00:00Z'),
	('loop.worker.lr-active.step_queued.1', 'daemon', 'loop.coordinator', 'run-loop-queued', '2026-12-08T08:03:00Z'),
	('loop.death-resume.lr-active.1.step_resume.0.2', 'daemon', 'loop.death-resume:lr-active', 'run-loop-death-resume', '2026-12-08T08:55:00Z');

INSERT INTO task_run_required_capabilities (run_id, capability_id) VALUES
	('run-standalone-completed', 'cap.code_review'),
	('run-loop-queued', 'cap.go_build');

INSERT INTO task_run_preferred_capabilities (run_id, capability_id) VALUES
	('run-standalone-completed', 'cap.fast_model'),
	('run-loop-queued', 'cap.fast_model');

INSERT INTO task_run_starvation (
	run_id, wake_count, first_starved_at, last_wake_at, escalation_tier, updated_at
) VALUES
	('run-standalone-queued', 3, '2026-12-08T07:05:00Z', '2026-12-08T07:15:00Z', 1, '2026-12-08T07:15:00Z');

INSERT INTO task_run_reviews (
	review_id, task_id, run_id, policy, review_round, attempt, status, outcome,
	confidence, reason, review_text, reviewer_agent_name, reviewed_by_kind, reviewed_by_ref,
	requested_at, routed_at, started_at, reviewed_at, created_at, updated_at
) VALUES
	('rev-standalone-1', 'task-standalone-completed', 'run-standalone-completed', 'on_success', 1, 1,
	 'recorded', 'approved', 0.95, 'all checks passed', 'Looks good to ship.', 'reviewer', 'daemon', 'reviewer-runtime',
	 '2026-12-07T07:25:00Z', '2026-12-07T07:26:00Z', '2026-12-07T07:27:00Z', '2026-12-07T07:29:00Z',
	 '2026-12-07T07:25:00Z', '2026-12-07T07:29:00Z');

UPDATE tasks SET last_review_id = 'rev-standalone-1' WHERE id = 'task-standalone-completed';

INSERT INTO task_blocks (
	id, workspace_id, task_id, kind, reason, details_json,
	created_by_kind, created_by_ref, created_at
) VALUES
	('blk-standalone-1', 'ws-alpha', 'task-standalone-blocked', 'needs_input', 'Awaiting design confirmation',
	 '{"question":"Confirm API field"}', 'human', 'operator', '2026-12-07T08:16:00Z');

INSERT INTO task_block_recurrences (task_id, kind, count, updated_at) VALUES
	('task-standalone-blocked', 'needs_input', 2, '2026-12-07T08:16:00Z');

INSERT INTO task_dependencies (task_id, depends_on_task_id, kind, created_at) VALUES
	('task-standalone-blocked', 'task-standalone-ready', 'blocks', '2026-12-07T08:15:00Z');

INSERT INTO task_execution_profiles (
	task_id, coordinator_mode, worker_mode, worker_agent_name, worktree_mode, created_at, updated_at
) VALUES
	('task-standalone-ready', 'inherit', 'select', 'coder', 'none', '2026-12-07T08:10:00Z', '2026-12-07T08:10:00Z');

INSERT INTO task_profile_agents (task_id, role, preference, agent_name) VALUES
	('task-standalone-ready', 'worker', 'preferred', 'coder');

INSERT INTO task_profile_capabilities (task_id, role, preference, capability_id) VALUES
	('task-standalone-ready', 'worker', 'required', 'cap.go_build');

INSERT INTO task_triage_state (
	task_id, actor_kind, actor_id, is_read, archived, dismissed, last_seen_activity_at, updated_at
) VALUES
	('task-standalone-ready', 'human', 'operator', 1, 0, 0, '2026-12-07T08:12:00Z', '2026-12-07T08:12:00Z');

INSERT INTO task_designation_rollups (designation_group_id, task_id, summary_json, created_at) VALUES
	('dg-standalone-1', 'task-standalone-completed', '{"runs":1,"completed":1}', '2026-12-07T07:30:00Z');

INSERT INTO task_events (
	id, event_seq, task_id, run_id, event_type, actor_kind, actor_id,
	origin_kind, origin_ref, payload_json, timestamp
) VALUES
	('tev-1', 1, 'task-standalone-completed', 'run-standalone-completed', 'task.run.completed',
	 'daemon', 'worker-pool', 'daemon', 'worker-pool', '{"previous_run_status":"running"}', '2026-12-07T07:30:00Z'),
	('tev-2', 2, 'task-standalone-blocked', NULL, 'task.blocked',
	 'human', 'operator', 'cli', 'compozy-cli', '{"block_id":"blk-standalone-1","kind":"needs_input","reason":"Awaiting design confirmation"}', '2026-12-07T08:16:00Z'),
	('tev-3', 3, 'task-standalone-failed', 'run-standalone-failed', 'task.run.failed',
	 'human', 'operator', 'cli', 'compozy-cli', '{"error":"operator forced failure"}', '2026-12-07T07:40:00Z'),
	('tev-4', 4, 'task-standalone-canceled', 'run-standalone-canceled', 'task.status_changed',
	 'human', 'operator', 'cli', 'compozy-cli', '{"from_status":"ready","to_status":"canceled"}', '2026-12-07T07:50:00Z'),
	('tev-5', 5, 'task-standalone-beta-secondary', 'run-standalone-beta-secondary', 'task.run.completed',
	 'daemon', 'worker-pool', 'daemon', 'worker-pool', '{"previous_run_status":"running"}', '2026-12-07T08:30:00Z');

-- Terminal run commands (inserted after task_runs updates; strict version=2 intents).
INSERT INTO task_run_terminal_commands (
	command_id, run_id, task_id, workspace_id, kind, phase,
	source_status, source_session_id, source_claim_token_hash, source_lease_until,
	intent_json, actor_json, command_at, admitted_at, updated_at
) VALUES
	('cmd-loop-stop-req', 'run-loop-termcmd-stop', 'task-loop-stopping', 'ws-alpha', 'canceled', 'stop_requested',
	 'running', 'sess-loop-terminal-cmd', 'sha256:loop-stop-hash', '2026-12-08T12:00:00Z',
	 '{"version":2,"event_ids":["tev-cmd-stop-1","tev-cmd-stop-2"],"cancellation":{"request":{"reason":"operator stop"},"reconcile_task":true},"stop_required":true,"stop_reason":"cancellation"}',
	 '{"actor":{"kind":"human","ref":"operator"},"origin":{"kind":"cli","ref":"compozy-cli"},"authority":{"read":true,"write":true,"create_global":true,"create_workspace":true},"scope":{"operator":true}}',
	 '2026-12-08T08:40:00Z', '2026-12-08T08:40:01Z', '2026-12-08T08:40:02Z'),
	('cmd-coord-queued-admitted', 'run-coord-queued-nometadata', 'loop.lr-coord-queued-nometadata.coordinator', 'ws-alpha', 'canceled', 'admitted',
	 'queued', '', '', NULL,
	 '{"version":2,"event_ids":["tev-cmd-coord-1"],"cancellation":{"request":{"reason":"coordinator cancel"},"reconcile_task":true},"stop_required":false,"stop_reason":"cancellation"}',
	 '{"actor":{"kind":"daemon","ref":"loop.coordinator"},"origin":{"kind":"daemon","ref":"loop.coordinator"},"authority":{"read":true,"write":true,"create_global":true,"create_workspace":true},"scope":{"operator":true}}',
	 '2026-12-08T08:16:00Z', '2026-12-08T08:16:01Z', '2026-12-08T08:16:01Z'),
	('cmd-standalone-beta-admitted', 'run-standalone-termcmd', 'task-standalone-with-termcmd', 'ws-beta', 'canceled', 'admitted',
	 'running', 'sess-beta-termcmd', 'sha256:beta-termcmd-hash', '2026-12-08T12:00:00Z',
	 '{"version":2,"event_ids":["tev-cmd-beta-1","tev-cmd-beta-2"],"cancellation":{"request":{"reason":"workspace delete test"},"reconcile_task":true},"stop_required":true,"stop_reason":"cancellation"}',
	 '{"actor":{"kind":"human","ref":"operator"},"origin":{"kind":"cli","ref":"compozy-cli"},"authority":{"read":true,"write":true,"create_global":true,"create_workspace":true},"scope":{"operator":true}}',
	 '2026-12-08T09:25:00Z', '2026-12-08T09:25:01Z', '2026-12-08T09:25:01Z');

-- Session input queue rows: one bound to open non-Loop run (IT-014 invalidation),
-- and one bound to the active Goal (IT-012 preservation + task_run_id -> execution_id rename).
INSERT INTO session_input_queue (
	id, session_id, status, mode, delivery, text,
	task_run_id, enqueued_at, updated_at,
	loop_run_id, owner_kind, owner_epoch, binding_epoch, prompt_id, prompt_kind,
	prompt_attempt, dispatchable, origin_class
) VALUES
	('q-standalone-nonloop', 'sess-standalone-running', 'queued', 'queue', 'after_turn', 'Continue non-loop task',
	 'run-standalone-running', '2026-12-08T08:30:00Z', '2026-12-08T08:30:00Z',
	 NULL, NULL, NULL, NULL, NULL, NULL,
	 0, 1, 'synthetic'),
	('q-goal-prompt-2', 'sess-goal-active', 'queued', 'queue', 'after_turn', 'Continue active Goal convergence',
	 'run-goal-seg-active', '2026-12-08T09:01:00Z', '2026-12-08T09:01:00Z',
	 'lr-goal-active', 'goal', 2, 2, 'goal-prompt-2', 'continuation',
	 2, 1, 'synthetic');

-- Stored automation jobs & history: one retired job.task (IT-016) and one surviving agent job (IT-001).
INSERT INTO automation_jobs (
	id, profile_id, scope, name, agent_name, workspace_id, prompt,
	schedule, task, enabled, retry, fire_limit, source, target_kind,
	created_at, updated_at
) VALUES
	('job-legacy-task', '00000000000000000000000000', 'global', 'legacy-task-job', 'coder', NULL,
	 'Triage overnight backlog items', '{"mode":"every","interval":"24h"}',
	 '{"title":"Nightly triage","description":"Retired job.task automation entry"}', 1,
	 '{"strategy":"none"}', '{"max":12,"window":"1h"}', 'config', 'agent',
	 '2026-12-07T06:00:00Z', '2026-12-07T06:00:00Z'),
	('job-surviving-agent', '00000000000000000000000000', 'workspace', 'surviving-agent-job', 'coder', 'ws-alpha',
	 'Summarize daily status', '{"mode":"every","interval":"24h"}',
	 NULL, 1,
	 '{"strategy":"none"}', '{"max":12,"window":"1h"}', 'dynamic', 'agent',
	 '2026-12-07T06:05:00Z', '2026-12-07T06:05:00Z');

INSERT INTO automation_runs (
	id, profile_id, job_id, workspace_id, attribution, task_id, task_run_id,
	status, attempt, started_at, ended_at, metadata_json
) VALUES
	('arun-legacy-task', '00000000000000000000000000', 'job-legacy-task', 'ws-alpha', 'recorded',
	 'task-standalone-completed', 'run-standalone-completed',
	 'completed', 1, '2026-12-07T07:00:00Z', '2026-12-07T07:30:00Z', '{}');
