package globaldb

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/compozy/compozy/internal/actor"
)

// TaskArchiveSchemaVersion is the JSONL envelope schema_version for compozy tasks-archive export.
const TaskArchiveSchemaVersion = 1

// TaskArchiveRecordKind identifies one of the 10 JSONL record types defined in the export contract.
type TaskArchiveRecordKind string

const (
	TaskArchiveRecordTask            TaskArchiveRecordKind = "task"
	TaskArchiveRecordRun             TaskArchiveRecordKind = "run"
	TaskArchiveRecordEvent           TaskArchiveRecordKind = "event"
	TaskArchiveRecordReview          TaskArchiveRecordKind = "review"
	TaskArchiveRecordBlock           TaskArchiveRecordKind = "block"
	TaskArchiveRecordDependency      TaskArchiveRecordKind = "dependency"
	TaskArchiveRecordProfile         TaskArchiveRecordKind = "profile"
	TaskArchiveRecordTriage          TaskArchiveRecordKind = "triage"
	TaskArchiveRecordTerminalCommand TaskArchiveRecordKind = "terminal_command"
	TaskArchiveRecordRetirement      TaskArchiveRecordKind = "retirement"
)

// TaskArchiveRecord is a single JSONL line emitted by compozy tasks-archive export.
type TaskArchiveRecord struct {
	Record        TaskArchiveRecordKind `json:"record"`
	SchemaVersion int                   `json:"schema_version"`
	ProfileID     string                `json:"profile_id"`
	WorkspaceID   string                `json:"workspace_id"`
	Data          json.RawMessage       `json:"data"`
}

// TaskArchiveExportFilter scopes an archive export by profile and optional workspace.
type TaskArchiveExportFilter struct {
	ProfileID   string
	AllProfiles bool
	// WorkspaceID filters to one workspace when non-nil ("" matches User-scoped / NULL workspace rows).
	WorkspaceID *string
}

// TaskArchiveExportSummary reports the total and per-kind counts emitted by an export.
type TaskArchiveExportSummary struct {
	TotalRecords int64
	ByRecord     map[TaskArchiveRecordKind]int64
}

// ProfileArchiveQueryer is the minimal read interface shared by *sql.DB, *sql.Tx, and ProfileWriteExecutor.
type ProfileArchiveQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// ExportTaskArchive streams redacted Task-archive records matching filter to emit in deterministic order.
// Raw claim tokens are never selected or emitted.
func (g *GlobalDB) ExportTaskArchive(
	ctx context.Context,
	filter TaskArchiveExportFilter,
	emit func(TaskArchiveRecord) error,
) (TaskArchiveExportSummary, error) {
	if g == nil || g.readDB == nil {
		return TaskArchiveExportSummary{}, errors.New("store: global database is required")
	}
	return ExportTaskArchiveFromDB(ctx, g.readDB, filter, emit)
}

// ExportTaskArchiveFromDB streams redacted Task-archive records directly from db.
func ExportTaskArchiveFromDB(
	ctx context.Context,
	db *sql.DB,
	filter TaskArchiveExportFilter,
	emit func(TaskArchiveRecord) error,
) (TaskArchiveExportSummary, error) {
	if db == nil {
		return TaskArchiveExportSummary{}, errors.New("store: archive database is required")
	}
	if ctx == nil {
		return TaskArchiveExportSummary{}, errors.New("store: archive export context is required")
	}
	if emit == nil {
		return TaskArchiveExportSummary{}, errors.New("store: archive export callback is required")
	}
	normalized, err := normalizeTaskArchiveFilter(filter)
	if err != nil {
		return TaskArchiveExportSummary{}, err
	}
	summary := TaskArchiveExportSummary{
		ByRecord: make(map[TaskArchiveRecordKind]int64, 10),
	}
	exporter := &taskArchiveExporter{
		ctx:     ctx,
		db:      db,
		filter:  normalized,
		summary: &summary,
		emit:    emit,
	}
	for _, fn := range []func() error{
		exporter.exportTasks,
		exporter.exportRuns,
		exporter.exportEvents,
		exporter.exportReviews,
		exporter.exportBlocks,
		exporter.exportDependencies,
		exporter.exportProfiles,
		exporter.exportTriage,
		exporter.exportTerminalCommands,
		exporter.exportRetirements,
	} {
		if err := fn(); err != nil {
			return summary, err
		}
	}
	return summary, nil
}

// ExportTaskArchiveJSONL streams redacted Task-archive records matching filter as JSONL to w.
func (g *GlobalDB) ExportTaskArchiveJSONL(
	ctx context.Context,
	filter TaskArchiveExportFilter,
	w io.Writer,
) (TaskArchiveExportSummary, error) {
	if g == nil || g.readDB == nil {
		return TaskArchiveExportSummary{}, errors.New("store: global database is required")
	}
	return ExportTaskArchiveJSONLFromDB(ctx, g.readDB, filter, w)
}

// ExportTaskArchiveJSONLFromDB streams redacted Task-archive JSONL records directly from db to w.
func ExportTaskArchiveJSONLFromDB(
	ctx context.Context,
	db *sql.DB,
	filter TaskArchiveExportFilter,
	w io.Writer,
) (TaskArchiveExportSummary, error) {
	if w == nil {
		return TaskArchiveExportSummary{}, errors.New("store: archive export writer is required")
	}
	buf := bufio.NewWriter(w)
	summary, err := ExportTaskArchiveFromDB(ctx, db, filter, func(record TaskArchiveRecord) error {
		encoded, marshalErr := json.Marshal(record)
		if marshalErr != nil {
			return fmt.Errorf("store: marshal task archive record %q: %w", record.Record, marshalErr)
		}
		if actor.ContainsRawClaimToken(string(encoded)) {
			return fmt.Errorf("store: raw claim token detected in %q archive record", record.Record)
		}
		if _, writeErr := buf.Write(encoded); writeErr != nil {
			return fmt.Errorf("store: write task archive record: %w", writeErr)
		}
		if writeErr := buf.WriteByte('\n'); writeErr != nil {
			return fmt.Errorf("store: write task archive newline: %w", writeErr)
		}
		return nil
	})
	if err != nil {
		return summary, err
	}
	if err := buf.Flush(); err != nil {
		return summary, fmt.Errorf("store: flush task archive export: %w", err)
	}
	return summary, nil
}

// CountProfileArchivedTaskRecords returns the total archived Task-family and retirement rows
// owned by profileID (for profile delete plans, Business Rule 17).
func (g *GlobalDB) CountProfileArchivedTaskRecords(ctx context.Context, profileID string) (int, error) {
	if g == nil || g.readDB == nil {
		return 0, errors.New("store: global database is required")
	}
	return CountProfileArchivedTaskRecordsWithQueryer(ctx, g.readDB, profileID)
}

// CountProfileArchivedTaskRecordsWithQueryer counts all archived Task-family and retirement rows
// owned by profileID using an existing queryer or transaction.
func CountProfileArchivedTaskRecordsWithQueryer(
	ctx context.Context,
	q ProfileArchiveQueryer,
	profileID string,
) (int, error) {
	if q == nil {
		return 0, errors.New("store: archive queryer is required")
	}
	if ctx == nil {
		return 0, errors.New("store: archive count context is required")
	}
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return 0, errors.New("store: profile_id is required")
	}
	const (
		byTaskFilter = ` WHERE task_id IN (SELECT id FROM archived_tasks WHERE profile_id = ?)`
		byRunFilter  = ` WHERE run_id IN (` +
			`SELECT r.id FROM archived_task_runs AS r ` +
			`JOIN archived_tasks AS t ON t.id = r.task_id WHERE t.profile_id = ?)`
	)
	queries := []struct {
		label string
		sql   string
	}{
		{"archived_tasks", `SELECT COUNT(*) FROM archived_tasks WHERE profile_id = ?`},
		{"archived_task_blocks", `SELECT COUNT(*) FROM archived_task_blocks` + byTaskFilter},
		{"archived_task_block_recurrences", `SELECT COUNT(*) FROM archived_task_block_recurrences` + byTaskFilter},
		{"archived_task_dependencies", `SELECT COUNT(*) FROM archived_task_dependencies` + byTaskFilter},
		{"archived_task_designation_rollups", `SELECT COUNT(*) FROM archived_task_designation_rollups` + byTaskFilter},
		{"archived_task_events", `SELECT COUNT(*) FROM archived_task_events` + byTaskFilter},
		{"archived_task_triage_state", `SELECT COUNT(*) FROM archived_task_triage_state` + byTaskFilter},
		{"archived_task_execution_profiles", `SELECT COUNT(*) FROM archived_task_execution_profiles` + byTaskFilter},
		{"archived_task_profile_agents", `SELECT COUNT(*) FROM archived_task_profile_agents` + byTaskFilter},
		{
			"archived_task_profile_capabilities",
			`SELECT COUNT(*) FROM archived_task_profile_capabilities` + byTaskFilter,
		},
		{"archived_task_runs", `SELECT COUNT(*) FROM archived_task_runs` + byTaskFilter},
		{"archived_task_run_idempotency", `SELECT COUNT(*) FROM archived_task_run_idempotency` + byRunFilter},
		{
			"archived_task_run_preferred_capabilities",
			`SELECT COUNT(*) FROM archived_task_run_preferred_capabilities` + byRunFilter,
		},
		{
			"archived_task_run_required_capabilities",
			`SELECT COUNT(*) FROM archived_task_run_required_capabilities` + byRunFilter,
		},
		{"archived_task_run_reviews", `SELECT COUNT(*) FROM archived_task_run_reviews` + byTaskFilter},
		{"archived_task_run_starvation", `SELECT COUNT(*) FROM archived_task_run_starvation` + byRunFilter},
		{
			"archived_task_run_terminal_commands",
			`SELECT COUNT(*) FROM archived_task_run_terminal_commands` + byTaskFilter,
		},
		{tableTaskRetirementLog, `SELECT COUNT(*) FROM task_retirement_log WHERE profile_id = ?`},
	}
	total := 0
	for _, entry := range queries {
		var count int
		if err := q.QueryRowContext(ctx, entry.sql, profileID).Scan(&count); err != nil {
			return 0, fmt.Errorf("store: count %s for profile %q: %w", entry.label, profileID, err)
		}
		total += count
	}
	return total, nil
}

type profileArchivedTaskDeleteStmt struct {
	label string
	sql   string
}

var profileArchivedTaskDeleteStatements = []profileArchivedTaskDeleteStmt{
	{
		label: "clear archived_task_runs parent_run_id",
		sql: `UPDATE archived_task_runs SET parent_run_id = NULL
				WHERE parent_run_id IN (
					SELECT r.id FROM archived_task_runs AS r
					JOIN archived_tasks AS t ON t.id = r.task_id
					WHERE t.profile_id = ?
				)`,
	},
	{
		label: "clear archived_task_runs review_id",
		sql: `UPDATE archived_task_runs SET review_id = NULL
				WHERE review_id IN (
					SELECT rv.review_id FROM archived_task_run_reviews AS rv
					JOIN archived_tasks AS t ON t.id = rv.task_id
					WHERE t.profile_id = ?
				)`,
	},
	{
		label: "clear archived_task_runs review_request_id",
		sql: `UPDATE archived_task_runs SET review_request_id = NULL
				WHERE review_request_id IN (
					SELECT rv.review_id FROM archived_task_run_reviews AS rv
					JOIN archived_tasks AS t ON t.id = rv.task_id
					WHERE t.profile_id = ?
				)`,
	},
	{
		label: "clear archived_tasks parent_task_id",
		sql: `UPDATE archived_tasks SET parent_task_id = NULL
				WHERE parent_task_id IN (SELECT id FROM archived_tasks WHERE profile_id = ?)`,
	},
	{
		label: "clear archived_tasks current_run_id",
		sql: `UPDATE archived_tasks SET current_run_id = NULL
				WHERE profile_id = ?
				   OR current_run_id IN (
					SELECT r.id FROM archived_task_runs AS r
					JOIN archived_tasks AS t ON t.id = r.task_id
					WHERE t.profile_id = ?
				)`,
	},
	{
		label: "delete archived_task_run_terminal_commands",
		sql: `DELETE FROM archived_task_run_terminal_commands
				WHERE task_id IN (SELECT id FROM archived_tasks WHERE profile_id = ?)`,
	},
	{
		label: "delete archived_task_blocks",
		sql: `DELETE FROM archived_task_blocks
				WHERE task_id IN (SELECT id FROM archived_tasks WHERE profile_id = ?)`,
	},
	{
		label: "delete archived_task_runs",
		sql: `DELETE FROM archived_task_runs
				WHERE task_id IN (SELECT id FROM archived_tasks WHERE profile_id = ?)`,
	},
	{
		label: "delete archived_tasks",
		sql:   `DELETE FROM archived_tasks WHERE profile_id = ?`,
	},
	{
		label: "delete task_retirement_log",
		sql:   `DELETE FROM task_retirement_log WHERE profile_id = ?`,
	},
}

// DeleteProfileArchivedTaskRecordsWithExecutor deletes all archived Task-family and retirement rows
// owned by profileID inside an active profile-deletion transaction before deleting the profile row.
func DeleteProfileArchivedTaskRecordsWithExecutor(
	ctx context.Context,
	exec ProfileWriteExecutor,
	profileID string,
) error {
	if exec == nil {
		return errors.New("store: profile write executor is required")
	}
	if ctx == nil {
		return errors.New("store: archive delete context is required")
	}
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return errors.New("store: profile_id is required")
	}
	for _, stmt := range profileArchivedTaskDeleteStatements {
		args := []any{profileID}
		if strings.Count(stmt.sql, "?") == 2 {
			args = append(args, profileID)
		}
		if _, err := exec.ExecContext(ctx, stmt.sql, args...); err != nil {
			return fmt.Errorf("store: %s for profile %q: %w", stmt.label, profileID, err)
		}
	}
	return nil
}

func normalizeTaskArchiveFilter(filter TaskArchiveExportFilter) (TaskArchiveExportFilter, error) {
	profileID := strings.TrimSpace(filter.ProfileID)
	if filter.AllProfiles && profileID != "" {
		return TaskArchiveExportFilter{}, errors.New(
			"store: task archive export cannot specify both profile_id and all_profiles",
		)
	}
	if !filter.AllProfiles && profileID == "" {
		return TaskArchiveExportFilter{}, errors.New("store: task archive export requires profile_id or all_profiles")
	}
	normalized := TaskArchiveExportFilter{
		ProfileID:   profileID,
		AllProfiles: filter.AllProfiles,
	}
	if filter.WorkspaceID != nil {
		ws := strings.TrimSpace(*filter.WorkspaceID)
		normalized.WorkspaceID = &ws
	}
	return normalized, nil
}
