CREATE TABLE scheduler_pause (
	id         INTEGER PRIMARY KEY CHECK (id = 1),
	paused     INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
	paused_by  TEXT NOT NULL DEFAULT '',
	paused_at  TEXT,
	reason     TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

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

CREATE INDEX idx_loop_executions_open
	ON loop_executions(queued_at ASC, id ASC)
	WHERE status IN ('queued', 'claimed', 'starting', 'running');

CREATE INDEX idx_loop_execution_idempotency_execution
	ON loop_execution_idempotency(execution_id);

CREATE INDEX idx_loop_execution_capabilities_lookup
	ON loop_execution_capabilities(preference, capability_id, execution_id);

CREATE INDEX idx_loop_execution_terminal_commands_phase
	ON loop_execution_terminal_commands(phase, admitted_at, execution_id);

CREATE INDEX idx_task_retirement_log_scope
	ON task_retirement_log(profile_id, workspace_id, subject_kind, subject_id);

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
