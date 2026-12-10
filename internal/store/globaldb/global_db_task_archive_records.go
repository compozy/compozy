package globaldb

import (
	"errors"
	"fmt"
)

func (e *taskArchiveExporter) exportTasks() error {
	where, args := e.scopeWhere("profile_id", "workspace_id")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		profile_id AS _scope_profile_id,
		COALESCE(workspace_id, '') AS _scope_workspace_id,
		id, profile_id, identifier, scope, workspace_id, parent_task_id, title, description,
		priority, max_attempts, status, approval_policy, approval_state, owner_kind, owner_ref,
		created_by_kind, created_by_ref, origin_kind, origin_ref, created_at, updated_at, closed_at,
		metadata_json, current_run_id, paused, paused_by, paused_at, paused_reason,
		max_runtime_seconds, spawn_failure_count, last_spawn_error,
		review_policy, review_max_rounds, review_round, last_review_id, last_review_outcome,
		review_circuit_opened_at, review_circuit_reason, auto_enqueue_on_ready,
		needs_attention_reason, needs_attention_at, needs_attention_by_kind, needs_attention_by_ref,
		wake_creator, grant_ceiling
	FROM archived_tasks` + where + ` ORDER BY created_at ASC, id ASC`
	return e.exportSimpleTable(TaskArchiveRecordTask, query, args, nil)
}

type archivedRunSideTables struct {
	idemByRun     map[string][]map[string]any
	reqCapsByRun  map[string][]string
	prefCapsByRun map[string][]string
	starvByRun    map[string][]map[string]any
}

func (e *taskArchiveExporter) loadArchivedRunSideTables() (archivedRunSideTables, error) {
	idemByRun, err := e.loadGroupedArchiveMaps(
		`SELECT run_id AS _group_key, idempotency_key, origin_kind, origin_ref, created_at
		 FROM archived_task_run_idempotency
		 ORDER BY run_id ASC, idempotency_key ASC, origin_kind ASC, origin_ref ASC`,
	)
	if err != nil {
		return archivedRunSideTables{}, fmt.Errorf("store: load archived run idempotency: %w", err)
	}
	reqCapsByRun, err := e.loadGroupedArchiveStrings(
		`SELECT run_id, capability_id FROM archived_task_run_required_capabilities
		 ORDER BY run_id ASC, capability_id ASC`,
	)
	if err != nil {
		return archivedRunSideTables{}, fmt.Errorf("store: load archived required capabilities: %w", err)
	}
	prefCapsByRun, err := e.loadGroupedArchiveStrings(
		`SELECT run_id, capability_id FROM archived_task_run_preferred_capabilities
		 ORDER BY run_id ASC, capability_id ASC`,
	)
	if err != nil {
		return archivedRunSideTables{}, fmt.Errorf("store: load archived preferred capabilities: %w", err)
	}
	starvByRun, err := e.loadGroupedArchiveMaps(
		`SELECT run_id AS _group_key, wake_count, first_starved_at, last_wake_at,
		        escalation_tier, spawn_requested_at, starved_event_at, updated_at
		 FROM archived_task_run_starvation
		 ORDER BY run_id ASC`,
	)
	if err != nil {
		return archivedRunSideTables{}, fmt.Errorf("store: load archived run starvation: %w", err)
	}
	return archivedRunSideTables{
		idemByRun:     idemByRun,
		reqCapsByRun:  reqCapsByRun,
		prefCapsByRun: prefCapsByRun,
		starvByRun:    starvByRun,
	}, nil
}

func (e *taskArchiveExporter) exportRuns() error {
	side, err := e.loadArchivedRunSideTables()
	if err != nil {
		return err
	}

	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(r.workspace_id, t.workspace_id, '')")
	// Deliberately omit r.claim_token so raw bearer tokens are never read or serialized.
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(r.workspace_id, t.workspace_id, '') AS _scope_workspace_id,
		r.id, r.task_id, r.workspace_id, r.worktree_id, r.status, r.attempt, r.recovery_count,
		r.previous_run_id, r.failure_kind, r.claimed_by_kind, r.claimed_by_ref, r.session_id,
		r.origin_kind, r.origin_ref, r.idempotency_key, r.designation_group_id,
		r.resolved_worktree_mode, r.resolved_worktree_ref, r.queued_at, r.claimed_at,
		r.started_at, r.ended_at, r.error, r.metadata_json, r.result_json, r.summary,
		r.claimed_agent_name, r.terminalized_by_session_id, r.terminalized_by_agent_name,
		r.terminalized_by_actor_kind, r.terminalized_by_actor_ref, r.review_required,
		r.review_request_round, r.review_policy_snapshot, r.review_request_id, r.parent_run_id,
		r.review_id, r.review_round, r.continuation_reason, r.missing_work_json,
		r.next_round_guidance, r.claim_token_hash, r.lease_until, r.heartbeat_at,
		r.run_kind, r.loop_run_id, r.tokens_used
	FROM archived_task_runs AS r
	LEFT JOIN archived_tasks AS t ON t.id = r.task_id` + where + ` ORDER BY r.queued_at ASC, r.id ASC`

	rows, err := e.db.QueryContext(e.ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: query run archive rows: %w", err)
	}
	cols, err := rows.Columns()
	if err != nil {
		return errors.Join(fmt.Errorf("store: columns for run archive rows: %w", err), rows.Close())
	}
	for rows.Next() {
		profileID, workspaceID, rowMap, scanErr := scanScopedArchiveRow(rows, cols)
		if scanErr != nil {
			return errors.Join(fmt.Errorf("store: scan run archive row: %w", scanErr), rows.Close())
		}
		runID := archiveRowString(rowMap, "id")
		if idem := side.idemByRun[runID]; len(idem) > 0 {
			rowMap["idempotency"] = idem
		}
		if reqCaps := side.reqCapsByRun[runID]; len(reqCaps) > 0 {
			rowMap["required_capabilities"] = reqCaps
		}
		if prefCaps := side.prefCapsByRun[runID]; len(prefCaps) > 0 {
			rowMap["preferred_capabilities"] = prefCaps
		}
		if starv := side.starvByRun[runID]; len(starv) > 0 {
			rowMap["starvation"] = starv[0]
		}
		if err := e.emitMap(TaskArchiveRecordRun, profileID, workspaceID, rowMap); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("store: iterate run archive rows: %w", err)
	}
	return nil
}

func (e *taskArchiveExporter) exportEvents() error {
	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		ev.id, ev.event_seq, ev.task_id, ev.run_id, ev.event_type, ev.actor_kind,
		ev.actor_id, ev.origin_kind, ev.origin_ref, ev.payload_json, ev.timestamp
	FROM archived_task_events AS ev
	LEFT JOIN archived_tasks AS t ON t.id = ev.task_id` + where + ` ORDER BY ev.event_seq ASC, ev.id ASC`
	return e.exportSimpleTable(TaskArchiveRecordEvent, query, args, nil)
}

func (e *taskArchiveExporter) exportReviews() error {
	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		rv.review_id, rv.task_id, rv.run_id, rv.parent_review_id, rv.policy, rv.review_round,
		rv.attempt, rv.status, rv.outcome, rv.confidence, rv.reason, rv.delivery_id,
		rv.missing_work_json, rv.next_round_guidance, rv.review_text, rv.reviewer_session_id,
		rv.reviewer_agent_name, rv.reviewed_by_kind, rv.reviewed_by_ref, rv.requested_at,
		rv.routed_at, rv.started_at, rv.reviewed_at, rv.deadline_at, rv.created_at, rv.updated_at
	FROM archived_task_run_reviews AS rv
	LEFT JOIN archived_tasks AS t ON t.id = rv.task_id` + where + ` ORDER BY rv.created_at ASC, rv.review_id ASC`
	return e.exportSimpleTable(TaskArchiveRecordReview, query, args, nil)
}

func (e *taskArchiveExporter) exportBlocks() error {
	recurrences, err := e.loadGroupedArchiveMaps(
		`SELECT task_id || char(0) || kind AS _group_key, kind, count, updated_at
		 FROM archived_task_block_recurrences
		 ORDER BY task_id ASC, kind ASC`,
	)
	if err != nil {
		return fmt.Errorf("store: load archived block recurrences: %w", err)
	}
	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(b.workspace_id, t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(b.workspace_id, t.workspace_id, '') AS _scope_workspace_id,
		b.id, b.workspace_id, b.task_id, b.kind, b.reason, b.details_json,
		b.created_by_kind, b.created_by_ref, b.created_at, b.expires_at,
		b.cleared_at, b.cleared_by_kind, b.cleared_by_ref, b.clear_note
	FROM archived_task_blocks AS b
	LEFT JOIN archived_tasks AS t ON t.id = b.task_id` + where + ` ORDER BY b.created_at ASC, b.id ASC`

	rows, err := e.db.QueryContext(e.ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: query block archive rows: %w", err)
	}
	cols, err := rows.Columns()
	if err != nil {
		return errors.Join(fmt.Errorf("store: columns for block archive rows: %w", err), rows.Close())
	}
	covered := make(map[string]bool)
	for rows.Next() {
		profileID, workspaceID, rowMap, scanErr := scanScopedArchiveRow(rows, cols)
		if scanErr != nil {
			return errors.Join(fmt.Errorf("store: scan block archive row: %w", scanErr), rows.Close())
		}
		taskID := archiveRowString(rowMap, "task_id")
		kind := archiveRowString(rowMap, "kind")
		key := taskID + "\x00" + kind
		if rec := recurrences[key]; len(rec) > 0 {
			rowMap["recurrence"] = rec[0]
			covered[key] = true
		}
		if err := e.emitMap(TaskArchiveRecordBlock, profileID, workspaceID, rowMap); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("store: iterate block archive rows: %w", err)
	}
	return e.exportOrphanBlockRecurrences(covered)
}

func (e *taskArchiveExporter) exportOrphanBlockRecurrences(covered map[string]bool) error {
	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		r.task_id, r.kind, r.count, r.updated_at
	FROM archived_task_block_recurrences AS r
	LEFT JOIN archived_tasks AS t ON t.id = r.task_id` + where + ` ORDER BY r.task_id ASC, r.kind ASC`

	rows, err := e.db.QueryContext(e.ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: query block recurrence archive rows: %w", err)
	}
	cols, err := rows.Columns()
	if err != nil {
		return errors.Join(fmt.Errorf("store: columns for block recurrence rows: %w", err), rows.Close())
	}
	for rows.Next() {
		profileID, workspaceID, rowMap, scanErr := scanScopedArchiveRow(rows, cols)
		if scanErr != nil {
			return errors.Join(fmt.Errorf("store: scan block recurrence row: %w", scanErr), rows.Close())
		}
		taskID := archiveRowString(rowMap, "task_id")
		kind := archiveRowString(rowMap, "kind")
		if covered[taskID+"\x00"+kind] {
			continue
		}
		rowMap["block_kind"] = "recurrence"
		if err := e.emitMap(TaskArchiveRecordBlock, profileID, workspaceID, rowMap); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("store: iterate block recurrence rows: %w", err)
	}
	return nil
}

func (e *taskArchiveExporter) exportDependencies() error {
	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		d.task_id, d.depends_on_task_id, d.kind, d.created_at
	FROM archived_task_dependencies AS d
	LEFT JOIN archived_tasks AS t ON t.id = d.task_id` + where +
		` ORDER BY d.created_at ASC, d.task_id ASC, d.depends_on_task_id ASC`
	return e.exportSimpleTable(TaskArchiveRecordDependency, query, args, nil)
}
