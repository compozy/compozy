CREATE TABLE automation_job_catalog_entries (
			job_id                   TEXT PRIMARY KEY REFERENCES automation_jobs(id) ON DELETE CASCADE,
			scope                    TEXT NOT NULL,
			workspace_id             TEXT NOT NULL DEFAULT '',
			source                   TEXT NOT NULL,
			source_rank              INTEGER NOT NULL,
			name                     TEXT NOT NULL,
			loop_name                TEXT NOT NULL DEFAULT '',
			enabled                  BOOLEAN NOT NULL,
			target                   TEXT NOT NULL DEFAULT '',
			search_name              TEXT NOT NULL,
			search_agent_name        TEXT NOT NULL,
			search_prompt            TEXT NOT NULL,
			search_scope             TEXT NOT NULL,
			search_source            TEXT NOT NULL,
			search_schedule_mode     TEXT NOT NULL,
			search_schedule_expr     TEXT NOT NULL,
			search_schedule_interval TEXT NOT NULL,
			search_schedule_time     TEXT NOT NULL
		);

CREATE TABLE automation_job_overlays (
		job_id            TEXT PRIMARY KEY,
		enabled_override  BOOLEAN NOT NULL,
		updated_at        TEXT NOT NULL
	);

CREATE TABLE automation_jobs (
		id           TEXT PRIMARY KEY,
		profile_id   TEXT NOT NULL REFERENCES profiles(id),
		scope        TEXT NOT NULL CHECK (scope IN ('global', 'workspace')),
		name         TEXT NOT NULL,
		agent_name   TEXT NOT NULL,
		workspace_id TEXT REFERENCES workspaces(id) ON DELETE CASCADE,
		prompt       TEXT NOT NULL,
		schedule     TEXT,
		task         TEXT,
		enabled      BOOLEAN NOT NULL DEFAULT 1,
		retry        TEXT NOT NULL,
		fire_limit   TEXT NOT NULL,
		source       TEXT NOT NULL DEFAULT 'dynamic',
		target_kind  TEXT NOT NULL DEFAULT 'agent' CHECK (target_kind IN ('agent', 'loop', 'agent_instance')),
		loop_workspace_id TEXT REFERENCES workspaces(id) ON DELETE CASCADE,
		loop_name    TEXT,
		loop_inputs  TEXT,
		loop_input_mapping TEXT,
		loop_input_command TEXT,
		created_at   TEXT NOT NULL,
		updated_at   TEXT NOT NULL,
		grant_ceiling TEXT NOT NULL DEFAULT '',
		target_instance_scope TEXT NOT NULL DEFAULT '',
		expires_at TEXT,
		delivery_mode TEXT NOT NULL DEFAULT 'check' CHECK (delivery_mode IN ('check', 'report_always', 'act')),
		respect_quiet_window INTEGER NOT NULL DEFAULT 1 CHECK (respect_quiet_window IN (0, 1)),
		required_reads TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(required_reads) AND json_type(required_reads) = 'array'),
		failure_limit INTEGER NOT NULL DEFAULT 0 CHECK (failure_limit >= 0),
		authored_by TEXT NOT NULL DEFAULT '' CHECK (authored_by IN ('', 'operator', 'agent', 'config', 'package')),
		author_level TEXT NOT NULL DEFAULT '' CHECK (author_level IN ('', 'deny-all', 'approve-reads', 'approve-edits', 'auto', 'approve-all')),
		author_words_json TEXT NOT NULL DEFAULT '' CHECK (author_words_json = '' OR json_valid(author_words_json)),
		author_instance_id TEXT NOT NULL DEFAULT '',
        precheck_json TEXT NOT NULL DEFAULT 'null' CHECK (json_valid(precheck_json)),
        action_id TEXT NOT NULL DEFAULT '',
        action_linked_by TEXT NOT NULL DEFAULT '',
		CHECK (delivery_mode <> 'act' OR (
			authored_by <> '' AND author_words_json <> '' AND (authored_by <> 'agent' OR author_level <> '')
		)),
		CHECK (
			(scope = 'global' AND workspace_id IS NULL) OR
			(scope = 'workspace' AND workspace_id IS NOT NULL)
		)
	);

CREATE TABLE automation_suggestions (
		id           TEXT PRIMARY KEY,
		profile_id   TEXT NOT NULL REFERENCES profiles(id),
		workspace_id TEXT REFERENCES workspaces(id) ON DELETE CASCADE,
		source       TEXT NOT NULL CHECK (source IN ('catalog', 'usage', 'integration')),
		dedup_key    TEXT NOT NULL,
		status       TEXT NOT NULL CHECK (status IN ('pending', 'accepted', 'dismissed')),
		payload      TEXT NOT NULL CHECK (json_valid(payload) AND json_type(payload) = 'object'),
		created_at   TEXT NOT NULL,
		resolved_at  TEXT,
		evidence_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'array'),
		person_only INTEGER NOT NULL DEFAULT 0 CHECK (person_only IN (0, 1)),
		CHECK (
			(status = 'pending' AND resolved_at IS NULL) OR
			(status IN ('accepted', 'dismissed') AND resolved_at IS NOT NULL)
		)
	);

CREATE TABLE automation_runs (
        workspace_id TEXT,
        attribution TEXT NOT NULL DEFAULT 'unknown' CHECK (attribution IN ('recorded', 'derived', 'unknown')),
		id         TEXT PRIMARY KEY,
		profile_id TEXT REFERENCES profiles(id),
		job_id     TEXT,
		trigger_id TEXT,
		session_id TEXT,
		task_id    TEXT,
		task_run_id TEXT,
		status     TEXT NOT NULL,
		attempt    INTEGER NOT NULL DEFAULT 1,
		started_at TEXT,
		ended_at   TEXT,
		error      TEXT,
		loop_run_id TEXT REFERENCES loop_runs(id) ON DELETE SET NULL
	, fire_id TEXT, scheduled_at TEXT, delivery_error TEXT, delivery_error_at TEXT, metadata_json TEXT NOT NULL DEFAULT '{}',
		queue_session_id TEXT,
		queue_message_id TEXT,
		turn_id TEXT
	);

CREATE TABLE "automation_scheduler_state" (
			job_id                       TEXT PRIMARY KEY,
			next_run_at                  TEXT,
			last_run_at                  TEXT,
			last_scheduled_at            TEXT,
			last_fire_id                 TEXT NOT NULL DEFAULT '',
			schedule_hash                TEXT NOT NULL DEFAULT '',
			catch_up_policy              TEXT NOT NULL DEFAULT 'skip_missed'
				CHECK (catch_up_policy IN ('skip_missed', 'coalesce', 'replay', 'run_once_on_catchup')),
			misfire_grace_seconds        INTEGER NOT NULL DEFAULT 0
				CHECK (misfire_grace_seconds >= 0),
			consecutive_resume_failures  INTEGER NOT NULL DEFAULT 0
				CHECK (consecutive_resume_failures >= 0),
			last_misfire_at              TEXT,
			misfire_count                INTEGER NOT NULL DEFAULT 0
				CHECK (misfire_count >= 0),
			updated_at                   TEXT NOT NULL,
			deferred_until               TEXT,
			held_for_sign_in            INTEGER NOT NULL DEFAULT 0 CHECK (held_for_sign_in IN (0, 1))
		);

CREATE TABLE automation_trigger_catalog_entries (
			trigger_id           TEXT PRIMARY KEY REFERENCES automation_triggers(id) ON DELETE CASCADE,
			scope                TEXT NOT NULL,
			workspace_id         TEXT NOT NULL DEFAULT '',
			event                TEXT NOT NULL,
			source               TEXT NOT NULL,
			source_rank          INTEGER NOT NULL,
			name                 TEXT NOT NULL,
			loop_name            TEXT NOT NULL DEFAULT '',
			enabled              BOOLEAN NOT NULL,
			target               TEXT NOT NULL DEFAULT '',
			search_name          TEXT NOT NULL,
			search_agent_name    TEXT NOT NULL,
			search_prompt        TEXT NOT NULL,
			search_scope         TEXT NOT NULL,
			search_source        TEXT NOT NULL,
			search_event         TEXT NOT NULL,
			search_endpoint_slug TEXT NOT NULL,
			search_webhook_id    TEXT NOT NULL
		);

CREATE TABLE automation_trigger_catalog_filter_terms (
			trigger_id TEXT NOT NULL REFERENCES automation_triggers(id) ON DELETE CASCADE,
			value      TEXT NOT NULL,
			PRIMARY KEY (trigger_id, value)
		);

CREATE TABLE automation_trigger_overlays (
		trigger_id        TEXT PRIMARY KEY,
		enabled_override  BOOLEAN NOT NULL,
		updated_at        TEXT NOT NULL
	);

CREATE TABLE automation_triggers (
 grant_ceiling TEXT NOT NULL DEFAULT '',
		id            TEXT PRIMARY KEY,
		profile_id    TEXT NOT NULL REFERENCES profiles(id),
		scope         TEXT NOT NULL CHECK (scope IN ('global', 'workspace')),
		name          TEXT NOT NULL,
		agent_name    TEXT NOT NULL,
		workspace_id  TEXT REFERENCES workspaces(id) ON DELETE CASCADE,
		prompt        TEXT NOT NULL,
		event         TEXT NOT NULL,
		filter        TEXT,
        filter_rules_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(filter_rules_json)),
        template_id TEXT NOT NULL DEFAULT '',
        template_config_json TEXT NOT NULL DEFAULT '',
		enabled       BOOLEAN NOT NULL DEFAULT 1,
		retry         TEXT NOT NULL,
		fire_limit    TEXT NOT NULL,
		source        TEXT NOT NULL DEFAULT 'dynamic',
		webhook_id    TEXT,
		endpoint_slug TEXT,
		webhook_secret_ref TEXT,
		target_kind   TEXT NOT NULL DEFAULT 'agent' CHECK (target_kind IN ('agent', 'loop', 'agent_instance')),
        target_instance_scope TEXT NOT NULL DEFAULT '',
		loop_workspace_id TEXT REFERENCES workspaces(id) ON DELETE CASCADE,
		loop_name     TEXT,
		loop_inputs   TEXT,
		loop_input_mapping TEXT,
		loop_input_command TEXT,
		created_at    TEXT NOT NULL,
		updated_at    TEXT NOT NULL,
		CHECK (
			(scope = 'global' AND workspace_id IS NULL) OR
			(scope = 'workspace' AND workspace_id IS NOT NULL)
		)
	);

CREATE TABLE automation_watch_events (
	seq          INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id       TEXT NOT NULL,
	job_id       TEXT NOT NULL DEFAULT '',
	trigger_id   TEXT NOT NULL DEFAULT '',
	session_id   TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL CHECK (status IN ('completed', 'failed')),
	attempt      INTEGER NOT NULL,
	started_at   TEXT,
	ended_at     TEXT,
	error        TEXT NOT NULL DEFAULT '',
	agent_name   TEXT NOT NULL DEFAULT '',
	workspace_id TEXT NOT NULL DEFAULT '',
	retry_json   TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_automation_job_catalog_order
			ON automation_job_catalog_entries(source_rank, name, job_id);

CREATE INDEX idx_automation_job_catalog_workspace_order
			ON automation_job_catalog_entries(workspace_id, source_rank, name, job_id);

CREATE INDEX idx_automation_jobs_enabled ON automation_jobs(enabled);

CREATE INDEX idx_automation_jobs_profile ON automation_jobs(profile_id, id);

CREATE INDEX idx_automation_jobs_instance_target
			ON automation_jobs(profile_id, agent_name, workspace_id) WHERE target_kind = 'agent_instance';

CREATE INDEX idx_automation_jobs_loop_target
			ON automation_jobs(loop_name, loop_workspace_id) WHERE target_kind = 'loop';

CREATE INDEX idx_automation_runs_job ON automation_runs(job_id);

CREATE INDEX idx_automation_runs_session ON automation_runs(session_id) WHERE session_id IS NOT NULL;

CREATE INDEX idx_automation_runs_loop_run ON automation_runs(loop_run_id);

CREATE INDEX idx_automation_runs_started ON automation_runs(started_at);

CREATE INDEX idx_automation_runs_status ON automation_runs(status);

CREATE INDEX idx_automation_runs_trigger ON automation_runs(trigger_id);

CREATE INDEX idx_automation_scheduler_misfire
			ON automation_scheduler_state(last_misfire_at);

CREATE INDEX idx_automation_scheduler_next_run
			ON automation_scheduler_state(next_run_at);

CREATE INDEX idx_automation_suggestions_profile_workspace_status
			ON automation_suggestions(profile_id, workspace_id, status, created_at, id);

CREATE UNIQUE INDEX automation_suggestions_profile_workspace_dedup_key
			ON automation_suggestions(profile_id, workspace_id, dedup_key);

CREATE INDEX idx_automation_trigger_catalog_order
			ON automation_trigger_catalog_entries(source_rank, name, trigger_id);

CREATE INDEX idx_automation_trigger_catalog_workspace_order
			ON automation_trigger_catalog_entries(workspace_id, source_rank, name, trigger_id);

CREATE INDEX idx_automation_triggers_enabled ON automation_triggers(enabled);

CREATE INDEX idx_automation_triggers_event ON automation_triggers(event);

CREATE INDEX idx_automation_triggers_profile ON automation_triggers(profile_id, id);

CREATE INDEX idx_automation_triggers_loop_target
			ON automation_triggers(loop_name, loop_workspace_id) WHERE target_kind = 'loop';

CREATE INDEX idx_automation_watch_events_workspace_status_seq
			ON automation_watch_events(workspace_id, status, seq);

CREATE UNIQUE INDEX uq_automation_jobs_global_name ON automation_jobs(name) WHERE scope = 'global';

CREATE UNIQUE INDEX uq_automation_jobs_workspace_name ON automation_jobs(workspace_id, name) WHERE scope = 'workspace';

CREATE UNIQUE INDEX uq_automation_runs_fire_id
			ON automation_runs(fire_id) WHERE fire_id IS NOT NULL;

CREATE UNIQUE INDEX uq_automation_triggers_global_name ON automation_triggers(name) WHERE scope = 'global';

CREATE UNIQUE INDEX uq_automation_triggers_webhook_id ON automation_triggers(webhook_id) WHERE webhook_id IS NOT NULL;

CREATE UNIQUE INDEX uq_automation_triggers_workspace_name ON automation_triggers(workspace_id, name) WHERE scope = 'workspace';

CREATE TRIGGER automation_watch_events_after_insert
AFTER INSERT ON automation_runs
WHEN NEW.status IN ('completed', 'failed')
BEGIN
	INSERT INTO automation_watch_events (
		run_id, job_id, trigger_id, session_id, status, attempt,
		started_at, ended_at, error, agent_name, workspace_id, retry_json
	) VALUES (
		NEW.id,
		COALESCE(NEW.job_id, ''),
		COALESCE(NEW.trigger_id, ''),
		COALESCE(NEW.session_id, ''),
		NEW.status,
		NEW.attempt,
		NEW.started_at,
		NEW.ended_at,
		COALESCE(NEW.error, ''),
		COALESCE(
			(SELECT agent_name FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT agent_name FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		),
		COALESCE(
			NULLIF((SELECT workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			NULLIF((SELECT workspace_id FROM loop_runs WHERE id = NEW.loop_run_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			''
		),
		COALESCE(
			(SELECT retry FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT retry FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		)
	);
END;

CREATE TRIGGER automation_watch_events_after_terminal_update
AFTER UPDATE OF status ON automation_runs
WHEN NEW.status IN ('completed', 'failed') AND OLD.status NOT IN ('completed', 'failed')
BEGIN
	INSERT INTO automation_watch_events (
		run_id, job_id, trigger_id, session_id, status, attempt,
		started_at, ended_at, error, agent_name, workspace_id, retry_json
	) VALUES (
		NEW.id,
		COALESCE(NEW.job_id, ''),
		COALESCE(NEW.trigger_id, ''),
		COALESCE(NEW.session_id, ''),
		NEW.status,
		NEW.attempt,
		NEW.started_at,
		NEW.ended_at,
		COALESCE(NEW.error, ''),
		COALESCE(
			(SELECT agent_name FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT agent_name FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		),
		COALESCE(
			NULLIF((SELECT workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			NULLIF((SELECT workspace_id FROM loop_runs WHERE id = NEW.loop_run_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			''
		),
		COALESCE(
			(SELECT retry FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT retry FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		)
	);
END;

CREATE INDEX idx_automation_runs_job_latest ON automation_runs(job_id, started_at DESC, id DESC) WHERE job_id IS NOT NULL;

CREATE INDEX idx_automation_runs_trigger_latest ON automation_runs(trigger_id, started_at DESC, id DESC) WHERE trigger_id IS NOT NULL;

CREATE TABLE automation_prechecks (
    owner_kind TEXT NOT NULL CHECK (owner_kind IN ('job','trigger')),
    owner_id TEXT NOT NULL,
    change_key TEXT NOT NULL DEFAULT '',
    ref_digest TEXT NOT NULL,
    generation INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL DEFAULT '',
    pending_state TEXT NOT NULL DEFAULT '',
    pending_items_json TEXT NOT NULL DEFAULT '',
    pending_run_id TEXT NOT NULL DEFAULT '',
    pending_receipt TEXT NOT NULL DEFAULT '',
    last_checked_at TEXT NOT NULL DEFAULT '',
    last_changed_at TEXT NOT NULL DEFAULT '',
    failure_streak INTEGER NOT NULL DEFAULT 0,
    last_error_code TEXT NOT NULL DEFAULT '',
    next_check_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (owner_kind, owner_id)
);
CREATE INDEX automation_precheck_run ON automation_prechecks(pending_run_id) WHERE pending_run_id <> '';

CREATE TABLE automation_change_effects (
    job_id TEXT NOT NULL,
    change_key TEXT NOT NULL,
    effect_digest TEXT NOT NULL,
    run_id TEXT NOT NULL,
    tool_id TEXT NOT NULL,
    target TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('sent','confirmed')),
    result_json TEXT NOT NULL DEFAULT '',
    at TEXT NOT NULL,
    attempt INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (job_id, change_key, effect_digest)
);

CREATE TABLE automation_discarded_events (
    id TEXT PRIMARY KEY,
    trigger_id TEXT NOT NULL DEFAULT '',
    job_id TEXT NOT NULL DEFAULT '',
    delivery_id TEXT NOT NULL,
    rule_index INTEGER NOT NULL,
    title TEXT NOT NULL,
    summary TEXT NOT NULL,
    content_digest TEXT NOT NULL,
    routing_json TEXT NOT NULL,
    payload BLOB NOT NULL,
    replay_run_id TEXT NOT NULL DEFAULT '',
    at TEXT NOT NULL,
    CHECK ((job_id = '') <> (trigger_id = '')),
    UNIQUE (job_id, trigger_id, delivery_id)
);
CREATE INDEX automation_discarded_owner ON automation_discarded_events(job_id, trigger_id, at DESC, id DESC);
CREATE INDEX automation_discarded_expiry ON automation_discarded_events(at);
