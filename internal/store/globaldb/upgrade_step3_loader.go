package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const upgradeTaskRunBatchSize = 500

type upgradeTaskRunBatchCursor struct {
	Active     bool
	StatusRank int
	Attempt    int64
	QueuedAt   string
	ID         string
}

type upgradeSourceSnapshot struct {
	profiles            map[string]bool
	workspaces          map[string]upgradeWorkspaceRootSpec
	worktrees           map[string]bool
	sessions            map[string]bool
	loopRuns            map[string]upgradeLoopRunRow
	tasks               map[string]upgradeTaskRow
	gates               upgradeTaskGateInventory
	existingNodeControl map[string]sql.NullString
	existingOpenOutputs map[string]bool
	maxEventSeqByLoop   map[string]int64
	terminalCommands    map[string]stagedTerminalCommandRow
}

func loadUpgradeSourceSnapshot(ctx context.Context, db *sql.DB, now string) (*upgradeSourceSnapshot, error) {
	snap := &upgradeSourceSnapshot{
		profiles:            make(map[string]bool),
		workspaces:          make(map[string]upgradeWorkspaceRootSpec),
		worktrees:           make(map[string]bool),
		sessions:            make(map[string]bool),
		loopRuns:            make(map[string]upgradeLoopRunRow),
		tasks:               make(map[string]upgradeTaskRow),
		existingNodeControl: make(map[string]sql.NullString),
		existingOpenOutputs: make(map[string]bool),
		maxEventSeqByLoop:   make(map[string]int64),
		terminalCommands:    make(map[string]stagedTerminalCommandRow),
	}
	if err := loadStringSet(ctx, db, "SELECT id FROM profiles", snap.profiles); err != nil {
		return nil, fmt.Errorf("globaldb: load profiles for upgrade: %w", err)
	}
	if err := loadUpgradeWorkspaces(ctx, db, snap.workspaces); err != nil {
		return nil, err
	}
	if err := loadUpgradeWorktrees(ctx, db, snap.worktrees); err != nil {
		return nil, err
	}
	if err := loadStringSet(ctx, db, "SELECT id FROM sessions", snap.sessions); err != nil {
		return nil, fmt.Errorf("globaldb: load sessions for upgrade: %w", err)
	}
	if err := loadUpgradeLoopRuns(ctx, db, snap.loopRuns); err != nil {
		return nil, err
	}
	if err := loadUpgradeTasks(ctx, db, snap.tasks); err != nil {
		return nil, err
	}
	var err error
	if snap.gates, err = loadUpgradeTaskGateInventory(ctx, db, now); err != nil {
		return nil, err
	}
	if err := loadUpgradeLoopNodeState(ctx, db, snap); err != nil {
		return nil, err
	}
	if err := loadUpgradeTerminalCommands(ctx, db, snap.terminalCommands); err != nil {
		return nil, err
	}
	return snap, nil
}

func loadUpgradeWorkspaces(ctx context.Context, db *sql.DB, dst map[string]upgradeWorkspaceRootSpec) error {
	rows, err := db.QueryContext(ctx, "SELECT id, root_dir, COALESCE(add_dirs, '[]') FROM workspaces")
	if err != nil {
		return fmt.Errorf("globaldb: load workspaces for upgrade: %w", err)
	}
	for rows.Next() {
		var id, rootDir, addDirsRaw string
		if err := rows.Scan(&id, &rootDir, &addDirsRaw); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan workspace for upgrade: %w", err), rows.Close())
		}
		var addDirs []string
		if trimmed := strings.TrimSpace(addDirsRaw); trimmed != "" {
			if unmarshalErr := json.Unmarshal([]byte(trimmed), &addDirs); unmarshalErr != nil {
				addDirs = nil
			}
		}
		dst[id] = upgradeWorkspaceRootSpec{RootDir: rootDir, AddDirs: addDirs}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate workspaces for upgrade: %w", err)
	}
	return nil
}

func loadUpgradeWorktrees(ctx context.Context, db *sql.DB, dst map[string]bool) error {
	rows, err := db.QueryContext(ctx, "SELECT workspace_id, id FROM worktrees")
	if err != nil {
		return fmt.Errorf("globaldb: load worktrees for upgrade: %w", err)
	}
	for rows.Next() {
		var workspaceID, id string
		if err := rows.Scan(&workspaceID, &id); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan worktree for upgrade: %w", err), rows.Close())
		}
		dst[workspaceID+"\x00"+id] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate worktrees for upgrade: %w", err)
	}
	return nil
}

func loadUpgradeLoopRuns(ctx context.Context, db *sql.DB, dst map[string]upgradeLoopRunRow) error {
	rows, err := db.QueryContext(ctx, "SELECT id, profile_id, workspace_id, status FROM loop_runs")
	if err != nil {
		return fmt.Errorf("globaldb: load loop_runs for upgrade: %w", err)
	}
	for rows.Next() {
		var row upgradeLoopRunRow
		if err := rows.Scan(&row.ID, &row.ProfileID, &row.WorkspaceID, &row.Status); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan loop_run for upgrade: %w", err), rows.Close())
		}
		dst[row.ID] = row
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate loop_runs for upgrade: %w", err)
	}
	return nil
}

func loadUpgradeTasks(ctx context.Context, db *sql.DB, dst map[string]upgradeTaskRow) error {
	rows, err := db.QueryContext(ctx, `
		SELECT id, profile_id, workspace_id, parent_task_id, title, priority, max_attempts,
		       status, approval_policy, approval_state, owner_kind, paused, paused_by,
		       paused_at, paused_reason, metadata_json, updated_at
		FROM tasks
		ORDER BY updated_at DESC, id DESC
	`)
	if err != nil {
		return fmt.Errorf("globaldb: load tasks for upgrade: %w", err)
	}
	for rows.Next() {
		var row upgradeTaskRow
		if err := rows.Scan(
			&row.ID, &row.ProfileID, &row.WorkspaceID, &row.ParentTaskID, &row.Title,
			&row.Priority, &row.MaxAttempts, &row.Status, &row.ApprovalPolicy,
			&row.ApprovalState, &row.OwnerKind, &row.Paused, &row.PausedBy,
			&row.PausedAt, &row.PausedReason, &row.MetadataJSON, &row.UpdatedAt,
		); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan task for upgrade: %w", err), rows.Close())
		}
		dst[row.ID] = row
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate tasks for upgrade: %w", err)
	}
	return nil
}

func upgradeTaskRunStatusRank(status string) int {
	switch status {
	case upgradeStatusRunning:
		return 0
	case upgradeStatusStarting:
		return 1
	case upgradeStatusClaimed:
		return 2
	case upgradeStatusQueued:
		return 3
	default:
		return 4
	}
}

func loadUpgradeTaskRunBatch(
	ctx context.Context,
	tx *sql.Tx,
	cursor upgradeTaskRunBatchCursor,
	limit int,
) ([]upgradeTaskRunRow, upgradeTaskRunBatchCursor, error) {
	const rankExpr = `CASE status
		WHEN 'running' THEN 0
		WHEN 'starting' THEN 1
		WHEN 'claimed' THEN 2
		WHEN 'queued' THEN 3
		ELSE 4
	END`
	query := `
		SELECT id, task_id, workspace_id, worktree_id, status, attempt, recovery_count,
		       previous_run_id, failure_kind, claimed_by_kind, claimed_by_ref, session_id,
		       origin_kind, origin_ref, idempotency_key, designation_group_id,
		       resolved_worktree_mode, resolved_worktree_ref, queued_at, metadata_json,
		       claim_token, run_kind, loop_run_id, tokens_used
		FROM task_runs`
	args := make([]any, 0, 11)
	if cursor.Active {
		query += `
		WHERE (
			(` + rankExpr + ` > ?)
			OR (` + rankExpr + ` = ? AND attempt < ?)
			OR (` + rankExpr + ` = ? AND attempt = ? AND queued_at < ?)
			OR (` + rankExpr + ` = ? AND attempt = ? AND queued_at = ? AND id < ?)
		)`
		args = append(args,
			cursor.StatusRank,
			cursor.StatusRank, cursor.Attempt,
			cursor.StatusRank, cursor.Attempt, cursor.QueuedAt,
			cursor.StatusRank, cursor.Attempt, cursor.QueuedAt, cursor.ID,
		)
	}
	query += `
		ORDER BY ` + rankExpr + ` ASC, attempt DESC, queued_at DESC, id DESC
		LIMIT ?`
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, upgradeTaskRunBatchCursor{}, fmt.Errorf("globaldb: load task_runs batch for upgrade: %w", err)
	}
	result := make([]upgradeTaskRunRow, 0, min(limit, upgradeTaskRunBatchSize))
	for rows.Next() {
		var row upgradeTaskRunRow
		if err := rows.Scan(
			&row.ID, &row.TaskID, &row.WorkspaceID, &row.WorktreeID, &row.Status,
			&row.Attempt, &row.RecoveryCount, &row.PreviousRunID, &row.FailureKind,
			&row.ClaimedByKind, &row.ClaimedByRef, &row.SessionID, &row.OriginKind,
			&row.OriginRef, &row.IdempotencyKey, &row.DesignationGroupID,
			&row.ResolvedWorktreeMode, &row.ResolvedWorktreeRef, &row.QueuedAt,
			&row.MetadataJSON, &row.ClaimToken, &row.RunKind, &row.LoopRunID, &row.TokensUsed,
		); err != nil {
			return nil, upgradeTaskRunBatchCursor{}, errors.Join(
				fmt.Errorf("globaldb: scan task_run for upgrade: %w", err), rows.Close(),
			)
		}
		result = append(result, row)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, upgradeTaskRunBatchCursor{}, fmt.Errorf("globaldb: iterate task_runs batch for upgrade: %w", err)
	}
	var next upgradeTaskRunBatchCursor
	if len(result) > 0 {
		last := result[len(result)-1]
		next = upgradeTaskRunBatchCursor{
			Active:     true,
			StatusRank: upgradeTaskRunStatusRank(last.Status),
			Attempt:    last.Attempt,
			QueuedAt:   last.QueuedAt,
			ID:         last.ID,
		}
	}
	return result, next, nil
}

func loadUpgradeLoopNodeState(ctx context.Context, db *sql.DB, snap *upgradeSourceSnapshot) error {
	if err := loadUpgradeNodeControls(ctx, db, snap); err != nil {
		return err
	}
	if err := loadUpgradeGenerationOutputs(ctx, db, snap); err != nil {
		return err
	}
	return loadUpgradeLoopEventSeqs(ctx, db, snap)
}

func loadUpgradeNodeControls(ctx context.Context, db *sql.DB, snap *upgradeSourceSnapshot) error {
	ctrlRows, err := db.QueryContext(ctx, "SELECT loop_run_id, node_id, quarantine_entry_json FROM loop_node_controls")
	if err != nil {
		return fmt.Errorf("globaldb: load loop_node_controls for upgrade: %w", err)
	}
	for ctrlRows.Next() {
		var loopRunID, nodeID string
		var entry sql.NullString
		if err := ctrlRows.Scan(&loopRunID, &nodeID, &entry); err != nil {
			return errors.Join(
				fmt.Errorf("globaldb: scan loop_node_controls for upgrade: %w", err),
				ctrlRows.Close(),
			)
		}
		snap.existingNodeControl[loopRunID+"\x00"+nodeID] = entry
	}
	if err := errors.Join(ctrlRows.Err(), ctrlRows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate loop_node_controls for upgrade: %w", err)
	}
	return nil
}

func loadUpgradeGenerationOutputs(ctx context.Context, db *sql.DB, snap *upgradeSourceSnapshot) error {
	outRows, err := db.QueryContext(
		ctx,
		`SELECT loop_run_id, generation, node_id, item_index
		 FROM loop_generation_outputs
		 WHERE status NOT IN ('succeeded', 'failed', 'canceled', 'quarantined')`,
	)
	if err != nil {
		return fmt.Errorf("globaldb: load loop_generation_outputs for upgrade: %w", err)
	}
	for outRows.Next() {
		var loopRunID, nodeID string
		var gen, idx int64
		if err := outRows.Scan(&loopRunID, &gen, &nodeID, &idx); err != nil {
			return errors.Join(
				fmt.Errorf("globaldb: scan loop_generation_outputs for upgrade: %w", err),
				outRows.Close(),
			)
		}
		snap.existingOpenOutputs[fmt.Sprintf("%s\x00%d\x00%s\x00%d", loopRunID, gen, nodeID, idx)] = true
	}
	if err := errors.Join(outRows.Err(), outRows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate loop_generation_outputs for upgrade: %w", err)
	}
	return nil
}

func loadUpgradeLoopEventSeqs(ctx context.Context, db *sql.DB, snap *upgradeSourceSnapshot) error {
	seqRows, err := db.QueryContext(
		ctx, "SELECT loop_run_id, COALESCE(MAX(seq), 0) FROM loop_run_events GROUP BY loop_run_id",
	)
	if err != nil {
		return fmt.Errorf("globaldb: load loop_run_events max seq for upgrade: %w", err)
	}
	for seqRows.Next() {
		var loopRunID string
		var maxSeq int64
		if err := seqRows.Scan(&loopRunID, &maxSeq); err != nil {
			return errors.Join(
				fmt.Errorf("globaldb: scan loop_run_events max seq: %w", err),
				seqRows.Close(),
			)
		}
		snap.maxEventSeqByLoop[loopRunID] = maxSeq
	}
	if err := errors.Join(seqRows.Err(), seqRows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate loop_run_events max seq: %w", err)
	}
	return nil
}

func loadUpgradeTerminalCommands(
	ctx context.Context,
	db *sql.DB,
	dst map[string]stagedTerminalCommandRow,
) error {
	rows, err := db.QueryContext(ctx, `
		SELECT command_id, run_id, kind, phase, source_status, source_session_id,
		       source_claim_token_hash, source_lease_until,
		       intent_json, actor_json, command_at, admitted_at, updated_at
		FROM task_run_terminal_commands`,
	)
	if err != nil {
		return fmt.Errorf("globaldb: load task_run_terminal_commands for upgrade: %w", err)
	}
	for rows.Next() {
		var row stagedTerminalCommandRow
		if err := rows.Scan(
			&row.CommandID, &row.RunID, &row.Kind, &row.Phase, &row.SourceStatus, &row.SourceSessionID,
			&row.SourceClaimTokenHash, &row.SourceLeaseUntil,
			&row.IntentJSON, &row.ActorJSON, &row.CommandAt, &row.AdmittedAt, &row.UpdatedAt,
		); err != nil {
			return errors.Join(
				fmt.Errorf("globaldb: scan task_run_terminal_command for upgrade: %w", err),
				rows.Close(),
			)
		}
		dst[row.RunID] = row
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("globaldb: iterate task_run_terminal_commands for upgrade: %w", err)
	}
	return nil
}
