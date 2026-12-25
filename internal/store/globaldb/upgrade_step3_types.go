package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const (
	upgradeDispositionRetired     = "retired_by_upgrade"
	upgradeDispositionQuarantined = "quarantined_by_upgrade"

	upgradeQuarantineReasonUnclassified = "upgrade_unclassified"
	upgradeQuarantineReasonTaskGate     = "retired_task_gate"
	upgradePauseReasonQuarantine        = "upgrade_quarantine"

	upgradeRetiredPreClaimNoticeKey = "retired_task_pre_claim_hook"

	archivedTaskTablePrefix       = "archived_"
	upgradeRunKindCoordinator     = "coordinator"
	upgradeRetiredPreClaimEvent   = "task.run.pre_claim"
	upgradeDanglingReferenceEvent = "upgrade.dangling_reference"
	upgradeLoopRunEventsTable     = "loop_run_events"
	upgradeLoopRunIDField         = "loop_run_id"

	upgradeStatusQueued         = "queued"
	upgradeStatusClaimed        = "claimed"
	upgradeStatusStarting       = "starting"
	upgradeStatusRunning        = "running"
	upgradeStatusFailed         = "failed"
	upgradeStatusNeedsAttention = "needs_attention"
	upgradeActorKindDaemon      = "daemon"

	tableLoopExecutionTerminalCommands = "loop_execution_terminal_commands"
	tableTaskRetirementLog             = "task_retirement_log"
	loopRunEventPayloadKeyCode         = "code"
)

// archivedTaskFamilyTables lists all 17 Task-family tables archived in migration 00239
// (excluding scheduler_pause, which remains live).
var archivedTaskFamilyTables = []string{
	"tasks",
	"task_blocks",
	"task_block_recurrences",
	"task_dependencies",
	"task_designation_rollups",
	"task_events",
	"task_triage_state",
	"task_execution_profiles",
	"task_profile_agents",
	"task_profile_capabilities",
	"task_runs",
	"task_run_idempotency",
	"task_run_preferred_capabilities",
	"task_run_required_capabilities",
	"task_run_reviews",
	"task_run_starvation",
	"task_run_terminal_commands",
}

var archivedTaskFamilyTableSet = func() map[string]bool {
	set := make(map[string]bool, len(archivedTaskFamilyTables))
	for _, table := range archivedTaskFamilyTables {
		set[table] = true
	}
	return set
}()

var loopSubstrateNewTables = []string{
	"loop_executions",
	"loop_cell_state",
	"loop_execution_idempotency",
	"loop_execution_capabilities",
	tableLoopExecutionTerminalCommands,
	tableTaskRetirementLog,
}

var loopSubstrateContextTables = []string{
	"loop_substrate_migration_context",
	"loop_substrate_migration_executions",
	"loop_substrate_migration_cell_state",
	"loop_substrate_migration_retirement",
	"loop_substrate_migration_quarantined_tokens",
	"loop_substrate_migration_node_quarantines",
	"loop_substrate_migration_node_pauses",
	"loop_substrate_migration_node_pause_cells",
	"loop_substrate_migration_run_pauses",
	"loop_substrate_migration_notices",
	"loop_substrate_migration_terminal_commands",
}

var loopSubstrateRetiredTriggers = []string{
	"trg_task_runs_terminal_command_guard",
	"trg_task_runs_terminal_command_delete_guard",
	"trg_tasks_terminal_command_delete_guard",
	"tasks_profile_owner_immutable",
	"tasks_profile_owner_active",
}

var loopSubstrateRequiredTriggers = []string{
	"trg_loop_executions_terminal_command_guard",
	"trg_loop_executions_terminal_command_delete_guard",
	"trg_loop_runs_terminal_command_delete_guard",
	"loop_executions_profile_owner_immutable",
	"loop_executions_profile_owner_active",
	"loop_executions_workspace_insert_guard",
	"loop_executions_workspace_update_guard",
	"workspace_archive_cleanup_before_delete",
	"workspace_scope_cleanup_after_delete",
}

func archivedTaskTableName(name string) string {
	if archivedTaskFamilyTableSet[name] {
		return archivedTaskTablePrefix + name
	}
	return name
}

type upgradeFKViolationKey struct {
	Table      string
	RowID      int64
	RowIDValid bool
	Parent     string
	FKID       int64
}

type upgradeSessionQueueBaseline struct {
	RowID                 int64
	GoalInputBatchMaxRow  sql.NullInt64
	InitialStatus         string
	InitialExecutionID    string
	BoundToCopiedLoopExec bool
}

type loopSubstrateBaseline struct {
	RecordedAt             string
	PreExistingFKs         map[upgradeFKViolationKey]int
	TaskTableCounts        map[string]int64
	TotalTaskRuns          int64
	CopiedExecutions       int64
	QuarantinedRuns        int64
	RetiredOpenRuns        int64
	TerminalNonLoopRuns    int64
	QuarantinedTasks       int64
	CopiedCellStates       int64
	CopiedIdempotency      int64
	CopiedCapabilities     int64
	CopiedTerminalCommands int64
	AppendedQuarantineEvts int64
	PerLoopTokenSums       map[string]int64
	QuarantinedTokenSums   map[string]int64
	LoopRunEventsCount     int64
	LoopRunEventsMaxSeq    int64
	LoopRunEventsDigest    string
	SQLiteSequenceMarks    map[string]int64
	LoopRunsRowIDs         map[string]int64
	LoopRequestsRowIDs     map[string]int64
	SessionQueueRowIDs     map[string]upgradeSessionQueueBaseline
	AutomationRunsRowIDs   map[string]int64
	PreClaimHookCount      int
	PreClaimHookSources    []string
}

type upgradeLoopRunRow struct {
	ID          string
	ProfileID   string
	WorkspaceID string
	Status      string
}

type upgradeTaskRow struct {
	ID             string
	ProfileID      string
	WorkspaceID    sql.NullString
	ParentTaskID   sql.NullString
	Title          string
	Priority       string
	MaxAttempts    int64
	Status         string
	ApprovalPolicy string
	ApprovalState  string
	OwnerKind      sql.NullString
	Paused         int64
	PausedBy       string
	PausedAt       sql.NullString
	PausedReason   string
	MetadataJSON   sql.NullString
	UpdatedAt      string
}

type upgradeTaskRunRow struct {
	ID                   string
	TaskID               string
	WorkspaceID          sql.NullString
	WorktreeID           sql.NullString
	Status               string
	Attempt              int64
	RecoveryCount        int64
	PreviousRunID        sql.NullString
	FailureKind          string
	ClaimedByKind        sql.NullString
	ClaimedByRef         sql.NullString
	SessionID            sql.NullString
	OriginKind           string
	OriginRef            string
	IdempotencyKey       sql.NullString
	DesignationGroupID   string
	ResolvedWorktreeMode string
	ResolvedWorktreeRef  string
	QueuedAt             string
	MetadataJSON         sql.NullString
	ClaimToken           sql.NullString
	RunKind              string
	LoopRunID            sql.NullString
	TokensUsed           int64
}

const loopSubstrateMigrationContextDDL = `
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
DELETE FROM loop_substrate_migration_context;
DELETE FROM loop_substrate_migration_executions;
DELETE FROM loop_substrate_migration_cell_state;
DELETE FROM loop_substrate_migration_retirement;
DELETE FROM loop_substrate_migration_quarantined_tokens;
DELETE FROM loop_substrate_migration_node_quarantines;
DELETE FROM loop_substrate_migration_node_pauses;
DELETE FROM loop_substrate_migration_node_pause_cells;
DELETE FROM loop_substrate_migration_run_pauses;
DELETE FROM loop_substrate_migration_notices;
DELETE FROM loop_substrate_migration_terminal_commands;
`

func createLoopSubstrateMigrationContextTables(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, loopSubstrateMigrationContextDDL); err != nil {
		return fmt.Errorf("globaldb: prepare loop substrate migration context tables: %w", err)
	}
	return nil
}

func classifyExecutionKindAndCell(
	run upgradeTaskRunRow,
	cell upgradeCellIdentity,
	isOpen bool,
) (string, sql.NullInt64, sql.NullString, sql.NullInt64, sql.NullInt64, sql.NullInt64, string) {
	switch run.RunKind {
	case upgradeRunKindCoordinator:
		return upgradeRunKindCoordinator, sql.NullInt64{}, sql.NullString{}, sql.NullInt64{},
			sql.NullInt64{}, sql.NullInt64{}, ""
	case "worker":
		kind := "worker"
		var goalEpoch sql.NullInt64
		if cell.GoalControlEpoch.Valid {
			kind = "goal_segment"
			goalEpoch = cell.GoalControlEpoch
		}
		if cell.HasCell && cell.HasCellEpoch {
			return kind,
				sql.NullInt64{Int64: cell.Generation, Valid: true},
				sql.NullString{String: cell.NodeID, Valid: true},
				sql.NullInt64{Int64: cell.ItemIndex, Valid: true},
				sql.NullInt64{Int64: cell.CellEpoch, Valid: true},
				goalEpoch, ""
		}
		if isOpen {
			return "", sql.NullInt64{}, sql.NullString{}, sql.NullInt64{},
				sql.NullInt64{}, sql.NullInt64{}, "missing_cell_metadata"
		}
		return kind, sql.NullInt64{}, sql.NullString{}, sql.NullInt64{},
			sql.NullInt64{}, goalEpoch, ""
	default:
		return "", sql.NullInt64{}, sql.NullString{}, sql.NullInt64{},
			sql.NullInt64{}, sql.NullInt64{}, "invalid_run_kind"
	}
}

func normalizeUpgradeWorkspace(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func normalizeNullableJSON(value sql.NullString) sql.NullString {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return sql.NullString{}
	}
	return value
}

func normalizeUpgradePriority(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "low", "medium", "high", "urgent":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "medium"
	}
}

func normalizeUpgradeMaxAttempts(value int64) int64 {
	if value >= 1 && value <= 10 {
		return value
	}
	return 3
}

func isOpenExecutionStatus(status string) bool {
	switch status {
	case upgradeStatusQueued, upgradeStatusClaimed, upgradeStatusStarting, upgradeStatusRunning:
		return true
	default:
		return false
	}
}

func isOpenNonLoopRunStatus(status string) bool {
	return isOpenExecutionStatus(status) || status == upgradeStatusNeedsAttention
}

func isValidExecutionStatus(status string) bool {
	switch status {
	case upgradeStatusQueued, upgradeStatusClaimed, upgradeStatusStarting, upgradeStatusRunning,
		goalJudgeStatusCompleted, upgradeStatusFailed, caseStatusCanceled, upgradeStatusNeedsAttention:
		return true
	default:
		return false
	}
}

func isValidActorKind(kind string) bool {
	switch kind {
	case "human", "agent_session", "automation", "extension", upgradeActorKindDaemon:
		return true
	default:
		return false
	}
}

func isValidOriginKind(kind string) bool {
	switch kind {
	case "cli", "web", "uds", "http", "automation", "extension", "agent_session", upgradeActorKindDaemon:
		return true
	default:
		return false
	}
}

func isValidWorktreeMode(mode string) bool {
	switch mode {
	case "", "none", "ref", "per_run":
		return true
	default:
		return false
	}
}
