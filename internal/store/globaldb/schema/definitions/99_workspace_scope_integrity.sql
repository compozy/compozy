CREATE TRIGGER session_folders_workspace_insert_guard
BEFORE INSERT ON session_folders
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER session_folders_workspace_update_guard
BEFORE UPDATE OF workspace_id ON session_folders
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER workspace_placements_workspace_insert_guard
BEFORE INSERT ON workspace_placements
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER workspace_placements_workspace_update_guard
BEFORE UPDATE OF workspace_id ON workspace_placements
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER sessions_workspace_insert_guard
BEFORE INSERT ON sessions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER sessions_workspace_update_guard
BEFORE UPDATE OF workspace_id ON sessions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER session_health_workspace_insert_guard
BEFORE INSERT ON session_health
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER session_health_workspace_update_guard
BEFORE UPDATE OF workspace_id ON session_health
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_revisions_workspace_insert_guard
BEFORE INSERT ON agent_heartbeat_revisions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_revisions_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_heartbeat_revisions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_snapshots_workspace_insert_guard
BEFORE INSERT ON agent_heartbeat_snapshots
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_snapshots_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_heartbeat_snapshots
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_wake_events_workspace_insert_guard
BEFORE INSERT ON agent_heartbeat_wake_events
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_wake_events_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_heartbeat_wake_events
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_wake_state_workspace_insert_guard
BEFORE INSERT ON agent_heartbeat_wake_state
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_heartbeat_wake_state_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_heartbeat_wake_state
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_soul_revisions_workspace_insert_guard
BEFORE INSERT ON agent_soul_revisions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_soul_revisions_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_soul_revisions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_soul_snapshots_workspace_insert_guard
BEFORE INSERT ON agent_soul_snapshots
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_soul_snapshots_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_soul_snapshots
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER dead_entities_workspace_insert_guard
BEFORE INSERT ON dead_entities
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER dead_entities_workspace_update_guard
BEFORE UPDATE OF workspace_id ON dead_entities
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER tool_approval_grants_workspace_insert_guard
BEFORE INSERT ON tool_approval_grants
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER tool_approval_grants_workspace_update_guard
BEFORE UPDATE OF workspace_id ON tool_approval_grants
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;

-- This trigger references sessions and must be recreated after any sessions table rebuild.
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

CREATE TRIGGER attention_workspace_mutes_workspace_insert_guard
BEFORE INSERT ON attention_workspace_mutes
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;

CREATE TRIGGER attention_workspace_mutes_workspace_update_guard
BEFORE UPDATE OF workspace_id ON attention_workspace_mutes
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;

CREATE TRIGGER tool_approval_pending_workspace_insert_guard
BEFORE INSERT ON tool_approval_pending
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;

CREATE TRIGGER tool_approval_pending_workspace_update_guard
BEFORE UPDATE OF workspace_id ON tool_approval_pending
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;

CREATE TRIGGER loop_executions_workspace_insert_guard
BEFORE INSERT ON loop_executions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;

CREATE TRIGGER loop_executions_workspace_update_guard
BEFORE UPDATE OF workspace_id ON loop_executions
WHEN NEW.workspace_id <> OLD.workspace_id
BEGIN SELECT RAISE(ABORT, 'workspace_owner_immutable'); END;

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
