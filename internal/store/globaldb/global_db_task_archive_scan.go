package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
)

type taskArchiveExporter struct {
	ctx     context.Context
	db      *sql.DB
	filter  TaskArchiveExportFilter
	summary *TaskArchiveExportSummary
	emit    func(TaskArchiveRecord) error
}

func (e *taskArchiveExporter) scopeWhere(profileExpr, workspaceExpr string) (string, []any) {
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if !e.filter.AllProfiles {
		clauses = append(clauses, profileExpr+" = ?")
		args = append(args, e.filter.ProfileID)
	}
	if e.filter.WorkspaceID != nil {
		clauses = append(clauses, "COALESCE("+workspaceExpr+", '') = ?")
		args = append(args, *e.filter.WorkspaceID)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func (e *taskArchiveExporter) emitMap(
	kind TaskArchiveRecordKind,
	profileID, workspaceID string,
	data map[string]any,
) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("store: marshal %s archive payload: %w", kind, err)
	}
	redacted := actor.RedactClaimTokenJSON(raw)
	if actor.HasRawClaimTokenField(redacted) || actor.ContainsRawClaimToken(string(redacted)) {
		return fmt.Errorf("store: raw claim token remained after redaction on %s archive record", kind)
	}
	record := TaskArchiveRecord{
		Record:        kind,
		SchemaVersion: TaskArchiveSchemaVersion,
		ProfileID:     actor.RedactClaimTokens(profileID),
		WorkspaceID:   actor.RedactClaimTokens(workspaceID),
		Data:          redacted,
	}
	if err := e.emit(record); err != nil {
		return err
	}
	e.summary.TotalRecords++
	e.summary.ByRecord[kind]++
	return nil
}

func (e *taskArchiveExporter) exportSimpleTable(
	kind TaskArchiveRecordKind,
	query string,
	args []any,
	extra map[string]any,
) error {
	rows, err := e.db.QueryContext(e.ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: query %s archive rows: %w", kind, err)
	}
	cols, err := rows.Columns()
	if err != nil {
		return errors.Join(fmt.Errorf("store: columns for %s archive rows: %w", kind, err), rows.Close())
	}
	for rows.Next() {
		profileID, workspaceID, rowMap, scanErr := scanScopedArchiveRow(rows, cols)
		if scanErr != nil {
			return errors.Join(fmt.Errorf("store: scan %s archive row: %w", kind, scanErr), rows.Close())
		}
		for key, val := range extra {
			rowMap[key] = val
		}
		if err := e.emitMap(kind, profileID, workspaceID, rowMap); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("store: iterate %s archive rows: %w", kind, err)
	}
	return nil
}

func archiveRowString(row map[string]any, key string) string {
	value, ok := row[key].(string)
	if !ok {
		return ""
	}
	return value
}

func (e *taskArchiveExporter) exportProfiles() error {
	agentsByTask, err := e.loadGroupedArchiveMaps(
		`SELECT task_id AS _group_key, role, preference, agent_name
		 FROM archived_task_profile_agents
		 ORDER BY task_id ASC, role ASC, preference ASC, agent_name ASC`,
	)
	if err != nil {
		return fmt.Errorf("store: load archived profile agents: %w", err)
	}
	capsByTask, err := e.loadGroupedArchiveMaps(
		`SELECT task_id AS _group_key, role, preference, capability_id
		 FROM archived_task_profile_capabilities
		 ORDER BY task_id ASC, role ASC, preference ASC, capability_id ASC`,
	)
	if err != nil {
		return fmt.Errorf("store: load archived profile capabilities: %w", err)
	}

	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		p.task_id, p.coordinator_mode, p.coordinator_agent_name, p.coordinator_provider,
		p.coordinator_model, p.coordinator_guidance, p.worker_mode, p.worker_agent_name,
		p.worker_provider, p.worker_model, p.worker_reasoning_effort, p.worker_speed,
		p.worker_acp_options_json, p.review_agent_name, p.review_provider, p.review_model,
		p.review_reasoning_effort, p.review_speed, p.review_acp_options_json,
		p.worktree_mode, p.worktree_ref, p.created_at, p.updated_at, p.runtime_mode
	FROM archived_task_execution_profiles AS p
	LEFT JOIN archived_tasks AS t ON t.id = p.task_id` + where + ` ORDER BY p.task_id ASC`

	rows, err := e.db.QueryContext(e.ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: query profile archive rows: %w", err)
	}
	cols, err := rows.Columns()
	if err != nil {
		return errors.Join(fmt.Errorf("store: columns for profile archive rows: %w", err), rows.Close())
	}
	emitted := make(map[string]bool)
	for rows.Next() {
		profileID, workspaceID, rowMap, scanErr := scanScopedArchiveRow(rows, cols)
		if scanErr != nil {
			return errors.Join(fmt.Errorf("store: scan profile archive row: %w", scanErr), rows.Close())
		}
		taskID := archiveRowString(rowMap, "task_id")
		emitted[taskID] = true
		if agents := agentsByTask[taskID]; len(agents) > 0 {
			rowMap["agents"] = agents
		}
		if caps := capsByTask[taskID]; len(caps) > 0 {
			rowMap["capabilities"] = caps
		}
		if err := e.emitMap(TaskArchiveRecordProfile, profileID, workspaceID, rowMap); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("store: iterate profile archive rows: %w", err)
	}
	return e.exportOrphanProfileChildren(emitted, agentsByTask, capsByTask)
}

func (e *taskArchiveExporter) exportOrphanProfileChildren(
	emitted map[string]bool,
	agentsByTask map[string][]map[string]any,
	capsByTask map[string][]map[string]any,
) error {
	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		ids.task_id
	FROM (
		SELECT task_id FROM archived_task_profile_agents
		UNION
		SELECT task_id FROM archived_task_profile_capabilities
	) AS ids
	LEFT JOIN archived_tasks AS t ON t.id = ids.task_id` + where + ` ORDER BY ids.task_id ASC`

	rows, err := e.db.QueryContext(e.ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: query orphan profile children: %w", err)
	}
	for rows.Next() {
		var profileID, workspaceID, taskID string
		if err := rows.Scan(&profileID, &workspaceID, &taskID); err != nil {
			return errors.Join(fmt.Errorf("store: scan orphan profile child: %w", err), rows.Close())
		}
		if emitted[taskID] {
			continue
		}
		rowMap := map[string]any{"task_id": taskID}
		if agents := agentsByTask[taskID]; len(agents) > 0 {
			rowMap["agents"] = agents
		}
		if caps := capsByTask[taskID]; len(caps) > 0 {
			rowMap["capabilities"] = caps
		}
		if err := e.emitMap(TaskArchiveRecordProfile, profileID, workspaceID, rowMap); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("store: iterate orphan profile children: %w", err)
	}
	return nil
}

func (e *taskArchiveExporter) exportTriage() error {
	where, args := e.scopeWhere("COALESCE(t.profile_id, '')", "COALESCE(t.workspace_id, '')")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	triageQuery := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		s.task_id, s.actor_kind, s.actor_id, s.is_read, s.archived, s.dismissed,
		s.last_seen_activity_at, s.updated_at
	FROM archived_task_triage_state AS s
	LEFT JOIN archived_tasks AS t ON t.id = s.task_id` + where +
		` ORDER BY s.task_id ASC, s.actor_kind ASC, s.actor_id ASC`
	if err := e.exportSimpleTable(
		TaskArchiveRecordTriage, triageQuery, args, map[string]any{"triage_kind": "triage_state"},
	); err != nil {
		return err
	}
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	rollupQuery := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(t.workspace_id, '') AS _scope_workspace_id,
		r.designation_group_id, r.task_id, r.summary_json, r.created_at
	FROM archived_task_designation_rollups AS r
	LEFT JOIN archived_tasks AS t ON t.id = r.task_id` + where +
		` ORDER BY r.created_at ASC, r.designation_group_id ASC`
	return e.exportSimpleTable(
		TaskArchiveRecordTriage, rollupQuery, args, map[string]any{"triage_kind": "designation_rollup"},
	)
}

func (e *taskArchiveExporter) exportTerminalCommands() error {
	where, args := e.scopeWhere(
		"COALESCE(t.profile_id, '')",
		"COALESCE(NULLIF(tc.workspace_id, ''), t.workspace_id, '')",
	)
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		COALESCE(t.profile_id, '') AS _scope_profile_id,
		COALESCE(NULLIF(tc.workspace_id, ''), t.workspace_id, '') AS _scope_workspace_id,
		tc.command_id, tc.run_id, tc.task_id, tc.workspace_id, tc.kind, tc.phase,
		tc.source_status, tc.source_session_id, tc.source_claim_token_hash, tc.source_lease_until,
		tc.intent_json, tc.actor_json, tc.command_at, tc.admitted_at, tc.updated_at
	FROM archived_task_run_terminal_commands AS tc
	LEFT JOIN archived_tasks AS t ON t.id = tc.task_id` + where + ` ORDER BY tc.admitted_at ASC, tc.command_id ASC`
	return e.exportSimpleTable(TaskArchiveRecordTerminalCommand, query, args, nil)
}

func (e *taskArchiveExporter) exportRetirements() error {
	where, args := e.scopeWhere("profile_id", "workspace_id")
	// #nosec G202 -- where clauses are built from constant column expressions and parameterized values.
	query := `SELECT
		profile_id AS _scope_profile_id,
		workspace_id AS _scope_workspace_id,
		subject_kind, subject_id, profile_id, workspace_id, disposition, reason, retired_at, previous_status
	FROM task_retirement_log` + where + ` ORDER BY subject_kind ASC, subject_id ASC`
	return e.exportSimpleTable(TaskArchiveRecordRetirement, query, args, nil)
}

func (e *taskArchiveExporter) loadGroupedArchiveMaps(query string) (map[string][]map[string]any, error) {
	rows, err := e.db.QueryContext(e.ctx, query)
	if err != nil {
		return nil, err
	}
	cols, err := rows.Columns()
	if err != nil {
		return nil, errors.Join(err, rows.Close())
	}
	grouped := make(map[string][]map[string]any)
	for rows.Next() {
		rowMap, scanErr := scanArchiveRowToMap(rows, cols)
		if scanErr != nil {
			return nil, errors.Join(scanErr, rows.Close())
		}
		key, _ := rowMap["_group_key"].(string)
		delete(rowMap, "_group_key")
		grouped[key] = append(grouped[key], rowMap)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return grouped, nil
}

func (e *taskArchiveExporter) loadGroupedArchiveStrings(query string) (map[string][]string, error) {
	rows, err := e.db.QueryContext(e.ctx, query)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		grouped[key] = append(grouped[key], actor.RedactClaimTokens(value))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return grouped, nil
}

func scanScopedArchiveRow(rows *sql.Rows, cols []string) (string, string, map[string]any, error) {
	rowMap, err := scanArchiveRowToMap(rows, cols)
	if err != nil {
		return "", "", nil, err
	}
	profileID, _ := rowMap["_scope_profile_id"].(string)
	workspaceID, _ := rowMap["_scope_workspace_id"].(string)
	delete(rowMap, "_scope_profile_id")
	delete(rowMap, "_scope_workspace_id")
	return profileID, workspaceID, rowMap, nil
}

func scanArchiveRowToMap(rows *sql.Rows, cols []string) (map[string]any, error) {
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	rowMap := make(map[string]any, len(cols))
	for i, col := range cols {
		if strings.EqualFold(col, "claim_token") {
			continue
		}
		rowMap[col] = normalizeArchiveColumnValue(col, values[i])
	}
	return rowMap, nil
}

func normalizeArchiveColumnValue(col string, raw any) any {
	switch typed := raw.(type) {
	case nil:
		return nil
	case []byte:
		return normalizeArchiveStringValue(col, string(typed))
	case string:
		return normalizeArchiveStringValue(col, typed)
	default:
		return typed
	}
}

func normalizeArchiveStringValue(col, value string) any {
	if strings.HasSuffix(col, "_json") {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" && json.Valid([]byte(trimmed)) {
			return actor.RedactClaimTokenJSON(json.RawMessage(trimmed))
		}
	}
	return actor.RedactClaimTokens(value)
}
