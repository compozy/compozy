-- +goose Up
-- Ensure Step-3 classification and baseline context tables exist for both live upgrades and empty-DB Atlas replay.
CREATE TABLE IF NOT EXISTS loop_substrate_migration_context (
	singleton   INTEGER PRIMARY KEY CHECK (singleton = 1),
	prepared_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_executions (
	run_id             TEXT PRIMARY KEY,
	profile_id         TEXT NOT NULL,
	workspace_id       TEXT NOT NULL,
	loop_run_id        TEXT NOT NULL,
	kind               TEXT NOT NULL,
	generation         INTEGER,
	node_id            TEXT,
	item_index         INTEGER,
	cell_epoch         INTEGER,
	goal_control_epoch INTEGER,
	priority           TEXT NOT NULL,
	max_attempts       INTEGER NOT NULL,
	metadata_json      TEXT,
	claim_token        TEXT
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_cell_state (
	loop_run_id   TEXT NOT NULL,
	generation    INTEGER NOT NULL,
	node_id       TEXT NOT NULL,
	item_index    INTEGER NOT NULL,
	label         TEXT NOT NULL,
	metadata_json TEXT,
	updated_at    TEXT NOT NULL,
	PRIMARY KEY (loop_run_id, generation, node_id, item_index)
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_retirement (
	subject_kind    TEXT NOT NULL,
	subject_id      TEXT NOT NULL,
	profile_id      TEXT NOT NULL,
	workspace_id    TEXT NOT NULL,
	disposition     TEXT NOT NULL,
	reason          TEXT NOT NULL,
	retired_at      TEXT NOT NULL,
	previous_status TEXT NOT NULL,
	PRIMARY KEY (subject_kind, subject_id)
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_quarantined_tokens (
	loop_run_id TEXT PRIMARY KEY,
	tokens      INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_node_quarantines (
	loop_run_id           TEXT NOT NULL,
	workspace_id          TEXT NOT NULL,
	generation            INTEGER NOT NULL,
	node_id               TEXT NOT NULL,
	item_index            INTEGER NOT NULL,
	is_control_primary    INTEGER NOT NULL,
	quarantine_entry_json TEXT NOT NULL,
	event_id              TEXT NOT NULL,
	event_seq             INTEGER NOT NULL,
	event_payload_json    TEXT NOT NULL,
	at                    TEXT NOT NULL,
	PRIMARY KEY (loop_run_id, generation, node_id, item_index)
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_node_pauses (
	loop_run_id        TEXT NOT NULL,
	node_id            TEXT NOT NULL,
	pause_actor_kind   TEXT NOT NULL,
	pause_actor_id     TEXT NOT NULL,
	pause_reason       TEXT NOT NULL,
	pause_requested_at TEXT NOT NULL,
	updated_at         TEXT NOT NULL,
	PRIMARY KEY (loop_run_id, node_id)
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_node_pause_cells (
	loop_run_id TEXT NOT NULL,
	generation  INTEGER NOT NULL,
	node_id     TEXT NOT NULL,
	item_index  INTEGER NOT NULL,
	PRIMARY KEY (loop_run_id, generation, node_id, item_index)
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_run_pauses (
	loop_run_id  TEXT PRIMARY KEY,
	pause_reason TEXT NOT NULL,
	actor_kind   TEXT NOT NULL,
	actor_id     TEXT NOT NULL,
	requested_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_notices (
	key        TEXT PRIMARY KEY,
	payload    TEXT NOT NULL,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS loop_substrate_migration_terminal_commands (
	run_id      TEXT PRIMARY KEY,
	intent_json TEXT NOT NULL CHECK (json_valid(intent_json))
);

-- Fail closed if 00237 is invoked directly on a non-empty database without Step-3 classification context.
CREATE TABLE loop_substrate_migration_guard (
	ready INTEGER NOT NULL CHECK (ready = 1)
);
INSERT INTO loop_substrate_migration_guard (ready)
SELECT CASE
	WHEN EXISTS (SELECT 1 FROM loop_substrate_migration_context WHERE singleton = 1)
	  OR (
		NOT EXISTS (SELECT 1 FROM task_runs)
		AND NOT EXISTS (SELECT 1 FROM tasks)
		AND NOT EXISTS (SELECT 1 FROM loop_runs)
		AND NOT EXISTS (SELECT 1 FROM task_run_terminal_commands)
	  )
	THEN 1
	ELSE 0
END;
DROP TABLE loop_substrate_migration_guard;

-- Extend loop_runs in place (preserving rowids).
ALTER TABLE loop_runs ADD COLUMN quarantined_tokens INTEGER NOT NULL DEFAULT 0 CHECK (quarantined_tokens >= 0);
ALTER TABLE loop_runs ADD COLUMN pause_reason TEXT;

CREATE INDEX idx_loop_runs_profile_catalog
	ON loop_runs(workspace_id, profile_id, loop_name, created_at DESC, id DESC, status);

-- Rename logical execution pointer columns in place (preserving rowids and goal_input_batch_max_rowid).
ALTER TABLE loop_generation_outputs RENAME COLUMN task_run_id TO execution_id;
ALTER TABLE loop_goal_checkpoints RENAME COLUMN task_run_id TO execution_id;
ALTER TABLE session_input_queue RENAME COLUMN task_run_id TO execution_id;

-- Create Loop-owned execution tables and retirement log.
CREATE TABLE loop_executions (
	id                     TEXT PRIMARY KEY CHECK (length(trim(id)) > 0),
	profile_id             TEXT NOT NULL REFERENCES profiles(id) ON DELETE RESTRICT,
	workspace_id           TEXT NOT NULL,
	loop_run_id            TEXT NOT NULL REFERENCES loop_runs(id) ON DELETE CASCADE,
	kind                   TEXT NOT NULL CHECK (kind IN ('coordinator', 'worker', 'goal_segment')),
	generation             INTEGER CHECK (generation IS NULL OR generation >= 1),
	node_id                TEXT CHECK (node_id IS NULL OR length(trim(node_id)) > 0),
	item_index             INTEGER CHECK (item_index IS NULL OR item_index >= 0),
	attempt                INTEGER NOT NULL DEFAULT 1 CHECK (attempt > 0),
	cell_epoch             INTEGER CHECK (cell_epoch IS NULL OR cell_epoch >= 0),
	goal_control_epoch     INTEGER CHECK (goal_control_epoch IS NULL OR goal_control_epoch >= 1),
	status                 TEXT NOT NULL CHECK (
		status IN (
			'queued', 'claimed', 'starting', 'running',
			'completed', 'failed', 'canceled', 'needs_attention'
		)
	),
	recovery_count         INTEGER NOT NULL DEFAULT 0 CHECK (recovery_count >= 0),
	max_attempts           INTEGER NOT NULL DEFAULT 3 CHECK (max_attempts > 0 AND max_attempts <= 10),
	previous_execution_id  TEXT,
	failure_kind           TEXT NOT NULL DEFAULT '' CHECK (
		failure_kind = '' OR failure_kind IN ('operator_forced')
	),
	claimed_by_kind        TEXT CHECK (
		claimed_by_kind IS NULL OR claimed_by_kind IN (
			'human', 'agent_session', 'automation', 'extension', 'daemon'
		)
	),
	claimed_by_ref         TEXT,
	claim_token            TEXT,
	claim_token_hash       TEXT,
	lease_until            TEXT,
	heartbeat_at           TEXT,
	session_id             TEXT,
	worktree_id            TEXT,
	resolved_worktree_mode TEXT NOT NULL DEFAULT '' CHECK (
		resolved_worktree_mode IN ('', 'none', 'ref', 'per_run')
	),
	resolved_worktree_ref  TEXT NOT NULL DEFAULT '',
	origin_kind            TEXT NOT NULL CHECK (
		origin_kind IN (
			'cli', 'web', 'uds', 'http', 'automation', 'extension', 'agent_session', 'daemon'
		)
	),
	origin_ref             TEXT NOT NULL,
	idempotency_key        TEXT,
	priority               TEXT NOT NULL DEFAULT 'medium' CHECK (
		priority IN ('low', 'medium', 'high', 'urgent')
	),
	metadata_json          TEXT CHECK (metadata_json IS NULL OR json_valid(metadata_json)),
	result_json            TEXT,
	error                  TEXT,
	tokens_used            INTEGER NOT NULL DEFAULT 0 CHECK (tokens_used >= 0),
	queued_at              TEXT NOT NULL,
	claimed_at             TEXT,
	started_at             TEXT,
	ended_at               TEXT,
	CHECK (
		(claimed_by_kind IS NULL AND claimed_by_ref IS NULL) OR
		(claimed_by_kind IS NOT NULL AND claimed_by_ref IS NOT NULL)
	),
	CHECK (status <> 'queued' OR session_id IS NULL),
	CHECK (
		(resolved_worktree_mode = 'ref') = (resolved_worktree_ref <> '')
	),
	CHECK (
		(kind = 'coordinator' AND generation IS NULL AND node_id IS NULL
		 AND item_index IS NULL AND cell_epoch IS NULL AND goal_control_epoch IS NULL)
		OR
		(kind = 'worker' AND goal_control_epoch IS NULL AND (
			status IN ('completed', 'failed', 'canceled', 'needs_attention')
			OR (generation IS NOT NULL AND node_id IS NOT NULL AND item_index IS NOT NULL AND cell_epoch IS NOT NULL)
		))
		OR
		(kind = 'goal_segment' AND (
			status IN ('completed', 'failed', 'canceled', 'needs_attention')
			OR (generation IS NOT NULL AND node_id IS NOT NULL AND item_index IS NOT NULL
			    AND cell_epoch IS NOT NULL AND goal_control_epoch IS NOT NULL)
		))
	),
	FOREIGN KEY (workspace_id, worktree_id)
		REFERENCES worktrees(workspace_id, id),
	UNIQUE (workspace_id, id)
);

CREATE TABLE loop_cell_state (
	loop_run_id   TEXT NOT NULL REFERENCES loop_runs(id) ON DELETE CASCADE,
	generation    INTEGER NOT NULL CHECK (generation >= 1),
	node_id       TEXT NOT NULL CHECK (length(trim(node_id)) > 0),
	item_index    INTEGER NOT NULL DEFAULT 0 CHECK (item_index >= 0),
	label         TEXT NOT NULL DEFAULT '',
	metadata_json TEXT CHECK (metadata_json IS NULL OR json_valid(metadata_json)),
	updated_at    TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (loop_run_id, generation, node_id, item_index)
);

CREATE TABLE loop_execution_idempotency (
	idempotency_key TEXT NOT NULL,
	origin_kind     TEXT NOT NULL CHECK (
		origin_kind IN (
			'cli', 'web', 'uds', 'http', 'automation', 'extension', 'agent_session', 'daemon'
		)
	),
	origin_ref      TEXT NOT NULL,
	execution_id    TEXT NOT NULL REFERENCES loop_executions(id) ON DELETE CASCADE,
	created_at      TEXT NOT NULL,
	PRIMARY KEY (idempotency_key, origin_kind, origin_ref)
);

CREATE TABLE loop_execution_capabilities (
	execution_id  TEXT NOT NULL REFERENCES loop_executions(id) ON DELETE CASCADE,
	preference    TEXT NOT NULL CHECK (preference IN ('required', 'preferred')),
	capability_id TEXT NOT NULL CHECK (length(trim(capability_id)) > 0),
	PRIMARY KEY (execution_id, preference, capability_id)
);

CREATE TABLE loop_execution_terminal_commands (
	command_id              TEXT NOT NULL UNIQUE,
	execution_id            TEXT NOT NULL PRIMARY KEY REFERENCES loop_executions(id) ON DELETE CASCADE,
	loop_run_id             TEXT NOT NULL REFERENCES loop_runs(id) ON DELETE CASCADE,
	workspace_id            TEXT NOT NULL,
	kind                    TEXT NOT NULL CHECK (
		kind IN ('completed', 'failed', 'canceled', 'needs_attention')
	),
	phase                   TEXT NOT NULL CHECK (
		phase IN ('admitted', 'stop_requested', 'stop_confirmed')
	),
	source_status           TEXT NOT NULL,
	source_session_id       TEXT NOT NULL,
	source_claim_token_hash TEXT NOT NULL,
	source_lease_until      TEXT,
	intent_json             TEXT NOT NULL CHECK (json_valid(intent_json)),
	actor_json              TEXT NOT NULL CHECK (json_valid(actor_json)),
	command_at              TEXT NOT NULL,
	admitted_at             TEXT NOT NULL,
	updated_at              TEXT NOT NULL
);

CREATE TABLE task_retirement_log (
	subject_kind    TEXT NOT NULL CHECK (subject_kind IN ('task', 'task_run')),
	subject_id      TEXT NOT NULL CHECK (length(trim(subject_id)) > 0),
	profile_id      TEXT NOT NULL DEFAULT '',
	workspace_id    TEXT NOT NULL DEFAULT '',
	disposition     TEXT NOT NULL CHECK (
		disposition IN ('retired_by_upgrade', 'quarantined_by_upgrade')
	),
	reason          TEXT NOT NULL DEFAULT '',
	retired_at      TEXT NOT NULL,
	previous_status TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (subject_kind, subject_id)
);

-- Create indexes on new tables.
CREATE UNIQUE INDEX uq_loop_executions_active_coordinator
	ON loop_executions(loop_run_id)
	WHERE kind = 'coordinator' AND status IN ('queued', 'claimed', 'starting', 'running');

CREATE UNIQUE INDEX uq_loop_executions_active_cell
	ON loop_executions(loop_run_id, generation, node_id, item_index)
	WHERE kind IN ('worker', 'goal_segment')
	  AND generation IS NOT NULL
	  AND node_id IS NOT NULL
	  AND item_index IS NOT NULL
	  AND status IN ('queued', 'claimed', 'starting', 'running');

CREATE INDEX idx_loop_executions_loop_queued
	ON loop_executions(loop_run_id, queued_at DESC, id DESC);

CREATE INDEX idx_loop_executions_loop_status
	ON loop_executions(loop_run_id, status, kind, queued_at DESC, id DESC);

CREATE INDEX idx_loop_executions_loop_cell
	ON loop_executions(loop_run_id, generation, node_id, item_index, attempt DESC, id DESC)
	WHERE generation IS NOT NULL AND node_id IS NOT NULL AND item_index IS NOT NULL;

CREATE INDEX idx_loop_executions_profile_queued
	ON loop_executions(profile_id, workspace_id, queued_at DESC, id DESC);

CREATE INDEX idx_loop_executions_summary_ended
	ON loop_executions(profile_id, workspace_id, ended_at DESC, id DESC)
	WHERE kind IN ('worker', 'goal_segment') AND ended_at IS NOT NULL;

CREATE INDEX idx_loop_executions_pending_claim
	ON loop_executions(status, lease_until, queued_at, id);

CREATE INDEX idx_loop_executions_active_lease_recovery
	ON loop_executions(status, lease_until, heartbeat_at, id);

CREATE INDEX idx_loop_executions_workspace_active
	ON loop_executions(workspace_id, status, lease_until)
	WHERE workspace_id <> '' AND status IN ('claimed', 'starting', 'running');

CREATE INDEX idx_loop_executions_session
	ON loop_executions(session_id)
	WHERE session_id IS NOT NULL;

CREATE INDEX idx_loop_executions_session_status
	ON loop_executions(session_id, status, lease_until)
	WHERE session_id IS NOT NULL;

CREATE INDEX idx_loop_executions_previous
	ON loop_executions(previous_execution_id)
	WHERE previous_execution_id IS NOT NULL;

CREATE INDEX idx_loop_executions_worktree
	ON loop_executions(worktree_id)
	WHERE worktree_id IS NOT NULL;

CREATE INDEX idx_loop_executions_status
	ON loop_executions(status);

CREATE INDEX idx_loop_execution_idempotency_execution
	ON loop_execution_idempotency(execution_id);

CREATE INDEX idx_loop_execution_capabilities_lookup
	ON loop_execution_capabilities(preference, capability_id, execution_id);

CREATE INDEX idx_loop_execution_terminal_commands_phase
	ON loop_execution_terminal_commands(phase, admitted_at, execution_id);

CREATE INDEX idx_task_retirement_log_scope
	ON task_retirement_log(profile_id, workspace_id, subject_kind, subject_id);

-- Rebuild loop_run_events to add execution.completed and execution.failed while preserving watch_seq and sqlite_sequence.
CREATE TABLE new_loop_run_events (
	watch_seq    INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
	id           TEXT NOT NULL UNIQUE,
	loop_run_id  TEXT NOT NULL,
	workspace_id TEXT NOT NULL,
	seq          INTEGER NOT NULL,
	kind         TEXT NOT NULL CHECK (kind IN (
				'node_running','node_succeeded','node_failed','node_quarantined','node_requeued',
				'node_paused','node_resumed','node_wait_started','node_wait_resumed',
				'duplicate_suppressed','node_canceled','node_attention_flagged',
				'node_attention_cleared','target_breaker_transition','gate_verdict',
				'generation_started','token_tick','needs_approval','status_changed',
				'goal_turn_started','goal_turn_completed','goal_status_changed','runtime_applied',
				'predicate_diagnostic','route_taken','node_retry_scheduled','stale_schedule_dropped',
				'late_arrival','effect_results','custom_event','request_opened','request_answered',
				'request_expired','request_canceled','node_amended','branch_pruned','run_forked',
				'execution.completed','execution.failed'
			)),
	payload_json TEXT NOT NULL CHECK (json_valid(payload_json)),
	at           TIMESTAMP NOT NULL,
	delivery_key TEXT
);

INSERT INTO new_loop_run_events (
	watch_seq, id, loop_run_id, workspace_id, seq, kind, payload_json, at, delivery_key
)
SELECT
	watch_seq, id, loop_run_id, workspace_id, seq, kind, payload_json, at, delivery_key
FROM loop_run_events;

UPDATE sqlite_sequence
SET seq = MAX(seq, COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'loop_run_events'), 0))
WHERE name = 'new_loop_run_events';

INSERT INTO sqlite_sequence(name, seq)
SELECT 'new_loop_run_events', seq
FROM sqlite_sequence
WHERE name = 'loop_run_events'
  AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'new_loop_run_events');

DROP TRIGGER IF EXISTS workspace_scope_cleanup_after_delete;
DROP TABLE loop_run_events;
ALTER TABLE new_loop_run_events RENAME TO loop_run_events;

CREATE INDEX idx_loop_run_events_run_seq
	ON loop_run_events(loop_run_id, seq);

CREATE INDEX idx_loop_run_events_watch_stream
	ON loop_run_events(workspace_id, watch_seq);

CREATE UNIQUE INDEX uq_loop_run_events_delivery
	ON loop_run_events(loop_run_id, delivery_key) WHERE delivery_key IS NOT NULL;

-- Copy verified Loop executions, parked cell state, side tables, and retirement records.
INSERT INTO loop_executions (
	id, profile_id, workspace_id, loop_run_id, kind,
	generation, node_id, item_index, attempt, cell_epoch, goal_control_epoch,
	status, recovery_count, max_attempts, previous_execution_id, failure_kind,
	claimed_by_kind, claimed_by_ref, claim_token, claim_token_hash, lease_until, heartbeat_at,
	session_id, worktree_id, resolved_worktree_mode, resolved_worktree_ref,
	origin_kind, origin_ref, idempotency_key, priority,
	metadata_json, result_json, error, tokens_used,
	queued_at, claimed_at, started_at, ended_at
)
SELECT
	tr.id, m.profile_id, m.workspace_id, m.loop_run_id, m.kind,
	m.generation, m.node_id, m.item_index, tr.attempt, m.cell_epoch, m.goal_control_epoch,
	tr.status, tr.recovery_count, m.max_attempts, tr.previous_run_id, tr.failure_kind,
	tr.claimed_by_kind, tr.claimed_by_ref, m.claim_token, tr.claim_token_hash, tr.lease_until, tr.heartbeat_at,
	tr.session_id, tr.worktree_id, tr.resolved_worktree_mode, tr.resolved_worktree_ref,
	tr.origin_kind, tr.origin_ref, tr.idempotency_key, m.priority,
	m.metadata_json, tr.result_json, tr.error, tr.tokens_used,
	tr.queued_at, tr.claimed_at, tr.started_at, tr.ended_at
FROM task_runs AS tr
JOIN loop_substrate_migration_executions AS m ON m.run_id = tr.id;

INSERT INTO loop_cell_state (
	loop_run_id, generation, node_id, item_index, label, metadata_json, updated_at
)
SELECT
	loop_run_id, generation, node_id, item_index, label, metadata_json, updated_at
FROM loop_substrate_migration_cell_state;

INSERT INTO loop_execution_idempotency (
	idempotency_key, origin_kind, origin_ref, execution_id, created_at
)
SELECT
	i.idempotency_key, i.origin_kind, i.origin_ref, i.run_id, i.created_at
FROM task_run_idempotency AS i
JOIN loop_executions AS e ON e.id = i.run_id;

INSERT OR IGNORE INTO loop_execution_capabilities (execution_id, preference, capability_id)
SELECT
	c.run_id, 'required', c.capability_id
FROM task_run_required_capabilities AS c
JOIN loop_executions AS e ON e.id = c.run_id
WHERE length(trim(c.capability_id)) > 0;

INSERT OR IGNORE INTO loop_execution_capabilities (execution_id, preference, capability_id)
SELECT
	c.run_id, 'preferred', c.capability_id
FROM task_run_preferred_capabilities AS c
JOIN loop_executions AS e ON e.id = c.run_id
WHERE length(trim(c.capability_id)) > 0;

INSERT INTO loop_execution_terminal_commands (
	command_id, execution_id, loop_run_id, workspace_id, kind, phase,
	source_status, source_session_id, source_claim_token_hash, source_lease_until,
	intent_json, actor_json, command_at, admitted_at, updated_at
)
SELECT
	tc.command_id, tc.run_id, e.loop_run_id, e.workspace_id, tc.kind, tc.phase,
	tc.source_status, tc.source_session_id, tc.source_claim_token_hash, tc.source_lease_until,
	COALESCE(mtc.intent_json, tc.intent_json), tc.actor_json, tc.command_at, tc.admitted_at, tc.updated_at
FROM task_run_terminal_commands AS tc
JOIN loop_executions AS e ON e.id = tc.run_id
LEFT JOIN loop_substrate_migration_terminal_commands AS mtc ON mtc.run_id = tc.run_id;

INSERT INTO task_retirement_log (
	subject_kind, subject_id, profile_id, workspace_id, disposition, reason, retired_at, previous_status
)
SELECT
	subject_kind, subject_id, profile_id, workspace_id, disposition, reason, retired_at, previous_status
FROM loop_substrate_migration_retirement;

-- Apply quarantined tokens, node quarantines, effective Task pauses, Loop run pauses, and migration notices.
UPDATE loop_runs
SET quarantined_tokens = quarantined_tokens + (
	SELECT qt.tokens
	FROM loop_substrate_migration_quarantined_tokens AS qt
	WHERE qt.loop_run_id = loop_runs.id
)
WHERE id IN (SELECT loop_run_id FROM loop_substrate_migration_quarantined_tokens);

INSERT INTO loop_node_controls (
	loop_run_id, node_id, quarantined, quarantine_entry_json, quarantined_at, revision, updated_at
)
SELECT
	loop_run_id, node_id, 1, quarantine_entry_json, at, 1, at
FROM loop_substrate_migration_node_quarantines
WHERE is_control_primary = 1
ON CONFLICT(loop_run_id, node_id) DO UPDATE SET
	quarantined = 1,
	quarantine_entry_json = excluded.quarantine_entry_json,
	quarantined_at = excluded.quarantined_at,
	revision = loop_node_controls.revision + 1,
	updated_at = excluded.updated_at;

UPDATE loop_generation_outputs
SET status = 'quarantined'
WHERE status NOT IN ('succeeded', 'failed', 'canceled', 'quarantined')
  AND EXISTS (
	SELECT 1
	FROM loop_substrate_migration_node_quarantines AS q
	WHERE q.loop_run_id = loop_generation_outputs.loop_run_id
	  AND q.generation = loop_generation_outputs.generation
	  AND q.node_id = loop_generation_outputs.node_id
	  AND q.item_index = loop_generation_outputs.item_index
);

INSERT INTO loop_run_events (
	id, loop_run_id, workspace_id, seq, kind, payload_json, at
)
SELECT
	event_id, loop_run_id, workspace_id, event_seq, 'node_quarantined', event_payload_json, at
FROM loop_substrate_migration_node_quarantines
ORDER BY loop_run_id ASC, event_seq ASC;

INSERT INTO loop_node_controls (
	loop_run_id, node_id, paused, pause_actor_kind, pause_actor_id,
	pause_reason, pause_requested_at, revision, updated_at
)
SELECT
	loop_run_id, node_id, 1, pause_actor_kind, pause_actor_id,
	pause_reason, pause_requested_at, 1, updated_at
FROM loop_substrate_migration_node_pauses
WHERE true
ON CONFLICT(loop_run_id, node_id) DO UPDATE SET
	paused = 1,
	pause_actor_kind = COALESCE(loop_node_controls.pause_actor_kind, excluded.pause_actor_kind),
	pause_actor_id = COALESCE(loop_node_controls.pause_actor_id, excluded.pause_actor_id),
	pause_reason = COALESCE(loop_node_controls.pause_reason, excluded.pause_reason),
	pause_requested_at = COALESCE(loop_node_controls.pause_requested_at, excluded.pause_requested_at),
	revision = CASE
		WHEN loop_node_controls.paused = 1 THEN loop_node_controls.revision
		ELSE loop_node_controls.revision + 1
	END,
	updated_at = CASE
		WHEN loop_node_controls.paused = 1 THEN loop_node_controls.updated_at
		ELSE excluded.updated_at
	END;

UPDATE loop_generation_outputs
SET status = 'paused'
WHERE status IN ('pending', 'enqueued')
  AND EXISTS (
	SELECT 1
	FROM loop_substrate_migration_node_pause_cells AS p
	WHERE p.loop_run_id = loop_generation_outputs.loop_run_id
	  AND p.generation = loop_generation_outputs.generation
	  AND p.node_id = loop_generation_outputs.node_id
	  AND p.item_index = loop_generation_outputs.item_index
);

UPDATE loop_runs
SET pause_requested = 1,
	pause_reason = COALESCE(
		NULLIF(pause_reason, ''),
		(SELECT rp.pause_reason FROM loop_substrate_migration_run_pauses AS rp WHERE rp.loop_run_id = loop_runs.id)
	),
	control_actor_kind = COALESCE(
		control_actor_kind,
		(SELECT rp.actor_kind FROM loop_substrate_migration_run_pauses AS rp WHERE rp.loop_run_id = loop_runs.id)
	),
	control_actor_id = COALESCE(
		control_actor_id,
		(SELECT rp.actor_id FROM loop_substrate_migration_run_pauses AS rp WHERE rp.loop_run_id = loop_runs.id)
	),
	control_requested_at = COALESCE(
		control_requested_at,
		(SELECT rp.requested_at FROM loop_substrate_migration_run_pauses AS rp WHERE rp.loop_run_id = loop_runs.id)
	)
WHERE id IN (SELECT loop_run_id FROM loop_substrate_migration_run_pauses);

INSERT OR IGNORE INTO migration_notices (key, payload, created_at)
SELECT key, payload, created_at
FROM loop_substrate_migration_notices;

-- Invalidate open queued/dispatching session input rows bound to non-Loop or quarantined runs.
UPDATE session_input_queue
SET status = 'canceled',
	dispatchable = 0,
	canceled_at = COALESCE(canceled_at, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	failure_summary = CASE
		WHEN failure_summary = '' THEN 'retired_by_upgrade'
		ELSE failure_summary
	END,
	updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE status IN ('queued', 'dispatching')
  AND execution_id <> ''
  AND execution_id NOT IN (SELECT id FROM loop_executions);

-- Lossless empty-profile backfill for persisted Loop state and admission claims.
INSERT INTO loop_config (
	profile_id, workspace_id, loop_name, human_gate_enabled, reattempt_strategy,
	enabled_checks_json, iteration_cap, budget_tokens, budget_wall_sec, budget_on_exceeded,
	no_progress_window, fan_out_width, gate_max_revisions,
	runtime_defaults_json, runtime_rules_json, environment_json
)
SELECT
	p.id, legacy.workspace_id, legacy.loop_name, legacy.human_gate_enabled, legacy.reattempt_strategy,
	legacy.enabled_checks_json, legacy.iteration_cap, legacy.budget_tokens, legacy.budget_wall_sec,
	legacy.budget_on_exceeded, legacy.no_progress_window, legacy.fan_out_width, legacy.gate_max_revisions,
	legacy.runtime_defaults_json, legacy.runtime_rules_json, legacy.environment_json
FROM loop_config AS legacy
CROSS JOIN profiles AS p
WHERE legacy.workspace_id <> ''
  AND legacy.profile_id = ''
  AND EXISTS (SELECT 1 FROM workspaces AS w WHERE w.id = legacy.workspace_id)
  AND NOT EXISTS (
	SELECT 1 FROM loop_config AS scoped
	WHERE scoped.workspace_id = legacy.workspace_id
	  AND scoped.profile_id = p.id
	  AND scoped.loop_name = legacy.loop_name
);

DELETE FROM loop_config AS legacy
WHERE legacy.workspace_id <> ''
  AND legacy.profile_id = ''
  AND EXISTS (SELECT 1 FROM workspaces AS w WHERE w.id = legacy.workspace_id)
  AND EXISTS (
	SELECT 1 FROM loop_config AS scoped
	WHERE scoped.profile_id <> ''
	  AND scoped.workspace_id IS legacy.workspace_id
	  AND scoped.loop_name IS legacy.loop_name
	  AND scoped.human_gate_enabled IS legacy.human_gate_enabled
	  AND scoped.reattempt_strategy IS legacy.reattempt_strategy
	  AND scoped.enabled_checks_json IS legacy.enabled_checks_json
	  AND scoped.iteration_cap IS legacy.iteration_cap
	  AND scoped.budget_tokens IS legacy.budget_tokens
	  AND scoped.budget_wall_sec IS legacy.budget_wall_sec
	  AND scoped.budget_on_exceeded IS legacy.budget_on_exceeded
	  AND scoped.no_progress_window IS legacy.no_progress_window
	  AND scoped.fan_out_width IS legacy.fan_out_width
	  AND scoped.gate_max_revisions IS legacy.gate_max_revisions
	  AND scoped.runtime_defaults_json IS legacy.runtime_defaults_json
	  AND scoped.runtime_rules_json IS legacy.runtime_rules_json
	  AND scoped.environment_json IS legacy.environment_json
);

INSERT INTO loop_ui_annotations (profile_id, workspace_id, loop_name, node_id, x, y)
SELECT p.id, legacy.workspace_id, legacy.loop_name, legacy.node_id, legacy.x, legacy.y
FROM loop_ui_annotations AS legacy
CROSS JOIN profiles AS p
WHERE legacy.workspace_id <> ''
  AND legacy.profile_id = ''
  AND EXISTS (SELECT 1 FROM workspaces AS w WHERE w.id = legacy.workspace_id)
  AND NOT EXISTS (
	SELECT 1 FROM loop_ui_annotations AS scoped
	WHERE scoped.workspace_id = legacy.workspace_id
	  AND scoped.profile_id = p.id
	  AND scoped.loop_name = legacy.loop_name
	  AND scoped.node_id = legacy.node_id
);

DELETE FROM loop_ui_annotations AS legacy
WHERE legacy.workspace_id <> ''
  AND legacy.profile_id = ''
  AND EXISTS (SELECT 1 FROM workspaces AS w WHERE w.id = legacy.workspace_id)
  AND EXISTS (
	SELECT 1 FROM loop_ui_annotations AS scoped
	WHERE scoped.profile_id <> ''
	  AND scoped.workspace_id IS legacy.workspace_id
	  AND scoped.loop_name IS legacy.loop_name
	  AND scoped.node_id IS legacy.node_id
	  AND scoped.x IS legacy.x
	  AND scoped.y IS legacy.y
);

UPDATE loop_admission_claims AS legacy
SET profile_id = (
	SELECT run.profile_id
	FROM loop_runs AS run
	WHERE run.id = legacy.loop_run_id
	  AND run.workspace_id = legacy.workspace_id
)
WHERE legacy.workspace_id <> ''
  AND legacy.profile_id = ''
  AND EXISTS (
	SELECT 1 FROM loop_runs AS run
	WHERE run.id = legacy.loop_run_id
	  AND run.workspace_id = legacy.workspace_id
	  AND NOT EXISTS (
		SELECT 1 FROM loop_admission_claims AS scoped
		WHERE scoped.workspace_id = legacy.workspace_id
		  AND scoped.profile_id = run.profile_id
		  AND scoped.loop_name = legacy.loop_name
		  AND scoped.source_key = legacy.source_key
		  AND scoped.event_key = legacy.event_key
	)
);

-- Drop Task terminal-command and profile triggers before archiving all 17 Task-family tables.
DROP TRIGGER IF EXISTS trg_task_runs_terminal_command_guard;
DROP TRIGGER IF EXISTS trg_task_runs_terminal_command_delete_guard;
DROP TRIGGER IF EXISTS trg_tasks_terminal_command_delete_guard;
DROP TRIGGER IF EXISTS tasks_profile_owner_immutable;
DROP TRIGGER IF EXISTS tasks_profile_owner_active;

-- Archive all 17 Task-family tables (leaving scheduler_pause live).
ALTER TABLE tasks RENAME TO archived_tasks;
ALTER TABLE task_blocks RENAME TO archived_task_blocks;
ALTER TABLE task_block_recurrences RENAME TO archived_task_block_recurrences;
ALTER TABLE task_dependencies RENAME TO archived_task_dependencies;
ALTER TABLE task_designation_rollups RENAME TO archived_task_designation_rollups;
ALTER TABLE task_events RENAME TO archived_task_events;
ALTER TABLE task_triage_state RENAME TO archived_task_triage_state;
ALTER TABLE task_execution_profiles RENAME TO archived_task_execution_profiles;
ALTER TABLE task_profile_agents RENAME TO archived_task_profile_agents;
ALTER TABLE task_profile_capabilities RENAME TO archived_task_profile_capabilities;
ALTER TABLE task_runs RENAME TO archived_task_runs;
ALTER TABLE task_run_idempotency RENAME TO archived_task_run_idempotency;
ALTER TABLE task_run_preferred_capabilities RENAME TO archived_task_run_preferred_capabilities;
ALTER TABLE task_run_required_capabilities RENAME TO archived_task_run_required_capabilities;
ALTER TABLE task_run_reviews RENAME TO archived_task_run_reviews;
ALTER TABLE task_run_starvation RENAME TO archived_task_run_starvation;
ALTER TABLE task_run_terminal_commands RENAME TO archived_task_run_terminal_commands;
DROP INDEX IF EXISTS task_run_terminal_commands_command_id;
CREATE UNIQUE INDEX archived_task_run_terminal_commands_command_id
	ON archived_task_run_terminal_commands(command_id);

-- Install Loop execution guard triggers, profile integrity triggers, and workspace cleanup triggers.
-- +goose StatementBegin
CREATE TRIGGER trg_loop_executions_terminal_command_guard
	BEFORE UPDATE ON loop_executions
	WHEN EXISTS (
		SELECT 1
		FROM loop_execution_terminal_commands
		WHERE execution_id = OLD.id
	)
	BEGIN
		SELECT RAISE(ABORT, 'loop execution terminal command in progress');
	END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_loop_executions_terminal_command_delete_guard
	BEFORE DELETE ON loop_executions
	WHEN EXISTS (
		SELECT 1
		FROM loop_execution_terminal_commands
		WHERE execution_id = OLD.id
	)
	BEGIN
		SELECT RAISE(ABORT, 'loop execution terminal command in progress');
	END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER trg_loop_runs_terminal_command_delete_guard
	BEFORE DELETE ON loop_runs
	WHEN EXISTS (
		SELECT 1
		FROM loop_execution_terminal_commands
		WHERE loop_run_id = OLD.id
	)
	BEGIN
		SELECT RAISE(ABORT, 'loop execution terminal command in progress');
	END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER loop_executions_profile_owner_immutable BEFORE UPDATE OF profile_id ON loop_executions
WHEN NEW.profile_id <> OLD.profile_id BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER loop_executions_profile_owner_active BEFORE INSERT ON loop_executions BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM loop_runs WHERE id = NEW.loop_run_id AND profile_id = NEW.profile_id AND workspace_id = NEW.workspace_id) THEN RAISE(ABORT, 'loop_execution_owner_mismatch') END;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER loop_executions_workspace_insert_guard
BEFORE INSERT ON loop_executions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER loop_executions_workspace_update_guard
BEFORE UPDATE OF workspace_id ON loop_executions
WHEN NEW.workspace_id <> OLD.workspace_id
BEGIN SELECT RAISE(ABORT, 'workspace_owner_immutable'); END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER workspace_archive_cleanup_before_delete
BEFORE DELETE ON workspaces
BEGIN
	UPDATE archived_task_runs
	SET parent_run_id = NULL
	WHERE parent_run_id IN (
		SELECT id FROM archived_task_runs
		WHERE workspace_id = OLD.id
		   OR task_id IN (SELECT id FROM archived_tasks WHERE workspace_id = OLD.id)
	);
	UPDATE archived_task_runs
	SET review_id = NULL
	WHERE review_id IN (
		SELECT review_id FROM archived_task_run_reviews
		WHERE task_id IN (SELECT id FROM archived_tasks WHERE workspace_id = OLD.id)
		   OR run_id IN (SELECT id FROM archived_task_runs WHERE workspace_id = OLD.id)
	);
	UPDATE archived_task_runs
	SET review_request_id = NULL
	WHERE review_request_id IN (
		SELECT review_id FROM archived_task_run_reviews
		WHERE task_id IN (SELECT id FROM archived_tasks WHERE workspace_id = OLD.id)
		   OR run_id IN (SELECT id FROM archived_task_runs WHERE workspace_id = OLD.id)
	);
	UPDATE archived_tasks
	SET parent_task_id = NULL
	WHERE parent_task_id IN (SELECT id FROM archived_tasks WHERE workspace_id = OLD.id);
	UPDATE archived_tasks
	SET current_run_id = NULL
	WHERE workspace_id = OLD.id
	   OR current_run_id IN (SELECT id FROM archived_task_runs WHERE workspace_id = OLD.id);
	DELETE FROM archived_task_run_terminal_commands
	WHERE workspace_id = OLD.id
	   OR task_id IN (SELECT id FROM archived_tasks WHERE workspace_id = OLD.id)
	   OR run_id IN (SELECT id FROM archived_task_runs WHERE workspace_id = OLD.id);
	DELETE FROM archived_task_blocks
	WHERE workspace_id = OLD.id
	   OR task_id IN (SELECT id FROM archived_tasks WHERE workspace_id = OLD.id);
	DELETE FROM archived_task_runs
	WHERE workspace_id = OLD.id
	   OR task_id IN (SELECT id FROM archived_tasks WHERE workspace_id = OLD.id);
	DELETE FROM archived_tasks WHERE workspace_id = OLD.id;
	DELETE FROM task_retirement_log WHERE workspace_id = OLD.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER workspace_scope_cleanup_after_delete
AFTER DELETE ON workspaces
BEGIN
    DELETE FROM attention_workspace_mutes WHERE workspace_id = OLD.id;
    DELETE FROM tool_approval_pending WHERE workspace_id = OLD.id;
	DELETE FROM loop_ui_annotations WHERE workspace_id = OLD.id;
	DELETE FROM loop_session_bindings WHERE workspace_id = OLD.id;
	DELETE FROM loop_run_events WHERE workspace_id = OLD.id;
	DELETE FROM loop_executions WHERE workspace_id = OLD.id;
	DELETE FROM loop_runs WHERE workspace_id = OLD.id;
	DELETE FROM loop_goal_session_outbox WHERE workspace_id = OLD.id;
	DELETE FROM loop_session_cleanup WHERE workspace_id = OLD.id;
	DELETE FROM loop_admission_claims WHERE workspace_id = OLD.id;
	DELETE FROM loop_node_lane_pauses WHERE workspace_id = OLD.id;
	DELETE FROM loop_node_amendments WHERE workspace_id = OLD.id;
	DELETE FROM loop_timetravel_ops WHERE workspace_id = OLD.id;
	DELETE FROM loop_requests WHERE workspace_id = OLD.id;
	DELETE FROM loop_gate_decisions WHERE workspace_id = OLD.id;
	DELETE FROM loop_definition_snapshots WHERE workspace_id = OLD.id;
	DELETE FROM loop_config WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_wake_events WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_wake_state WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_revisions WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_snapshots WHERE workspace_id = OLD.id;
	DELETE FROM agent_soul_revisions WHERE workspace_id = OLD.id;
	DELETE FROM agent_soul_snapshots WHERE workspace_id = OLD.id;
	DELETE FROM session_folders WHERE workspace_id = OLD.id;
	DELETE FROM workspace_placements WHERE workspace_id = OLD.id;
	DELETE FROM session_health WHERE workspace_id = OLD.id;
	DELETE FROM session_derivations WHERE workspace_id = OLD.id;
	DELETE FROM sessions WHERE workspace_id = OLD.id;
	DELETE FROM token_usage_daily WHERE workspace_id = OLD.id;
	INSERT OR IGNORE INTO telemetry_deleted_scopes(kind, scope_id) VALUES ('workspace', OLD.id);
	DELETE FROM tool_approval_grants WHERE workspace_id = OLD.id;
	DELETE FROM dead_entities WHERE workspace_id = OLD.id;
	DELETE FROM notification_cursors WHERE workspace_id = OLD.id;
	DELETE FROM skill_exposures WHERE workspace_id = OLD.id;
END;
-- +goose StatementEnd

-- Remove temporary Step-3 context tables so the final schema matches definitions cleanly.
DROP TABLE loop_substrate_migration_context;
DROP TABLE loop_substrate_migration_executions;
DROP TABLE loop_substrate_migration_cell_state;
DROP TABLE loop_substrate_migration_retirement;
DROP TABLE loop_substrate_migration_quarantined_tokens;
DROP TABLE loop_substrate_migration_node_quarantines;
DROP TABLE loop_substrate_migration_node_pauses;
DROP TABLE loop_substrate_migration_node_pause_cells;
DROP TABLE loop_substrate_migration_run_pauses;
DROP TABLE loop_substrate_migration_notices;
DROP TABLE loop_substrate_migration_terminal_commands;

-- +goose Down
SELECT 1;
