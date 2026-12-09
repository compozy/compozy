package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type upgradeSourceSnapshot struct {
	profiles            map[string]bool
	workspaces          map[string]string
	worktrees           map[string]bool
	sessions            map[string]bool
	loopRuns            map[string]upgradeLoopRunRow
	tasks               map[string]upgradeTaskRow
	taskRuns            []upgradeTaskRunRow
	gates               upgradeTaskGateInventory
	existingNodeControl map[string]sql.NullString
	existingOutputs     map[string]bool
	maxEventSeqByLoop   map[string]int64
	existingEventIDs    map[string]bool
}

func loadUpgradeSourceSnapshot(ctx context.Context, db *sql.DB, now string) (*upgradeSourceSnapshot, error) {
	snap := &upgradeSourceSnapshot{
		profiles:            make(map[string]bool),
		workspaces:          make(map[string]string),
		worktrees:           make(map[string]bool),
		sessions:            make(map[string]bool),
		loopRuns:            make(map[string]upgradeLoopRunRow),
		tasks:               make(map[string]upgradeTaskRow),
		existingNodeControl: make(map[string]sql.NullString),
		existingOutputs:     make(map[string]bool),
		maxEventSeqByLoop:   make(map[string]int64),
		existingEventIDs:    make(map[string]bool),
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
	if snap.taskRuns, err = loadUpgradeTaskRuns(ctx, db); err != nil {
		return nil, err
	}
	if snap.gates, err = loadUpgradeTaskGateInventory(ctx, db, now); err != nil {
		return nil, err
	}
	if err := loadUpgradeLoopNodeState(ctx, db, snap); err != nil {
		return nil, err
	}
	return snap, nil
}

func loadUpgradeWorkspaces(ctx context.Context, db *sql.DB, dst map[string]string) error {
	rows, err := db.QueryContext(ctx, "SELECT id, root_dir FROM workspaces")
	if err != nil {
		return fmt.Errorf("globaldb: load workspaces for upgrade: %w", err)
	}
	for rows.Next() {
		var id, rootDir string
		if err := rows.Scan(&id, &rootDir); err != nil {
			return errors.Join(fmt.Errorf("globaldb: scan workspace for upgrade: %w", err), rows.Close())
		}
		dst[id] = rootDir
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

func loadUpgradeTaskRuns(ctx context.Context, db *sql.DB) ([]upgradeTaskRunRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, task_id, workspace_id, worktree_id, status, attempt, recovery_count,
		       previous_run_id, failure_kind, claimed_by_kind, claimed_by_ref, session_id,
		       origin_kind, origin_ref, idempotency_key, designation_group_id,
		       resolved_worktree_mode, resolved_worktree_ref, queued_at, metadata_json,
		       claim_token, run_kind, loop_run_id, tokens_used
		FROM task_runs
		ORDER BY
			CASE status
				WHEN 'running' THEN 0
				WHEN 'starting' THEN 1
				WHEN 'claimed' THEN 2
				WHEN 'queued' THEN 3
				ELSE 4
			END ASC,
			attempt DESC,
			queued_at DESC,
			id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("globaldb: load task_runs for upgrade: %w", err)
	}
	result := make([]upgradeTaskRunRow, 0)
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
			return nil, errors.Join(fmt.Errorf("globaldb: scan task_run for upgrade: %w", err), rows.Close())
		}
		result = append(result, row)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("globaldb: iterate task_runs for upgrade: %w", err)
	}
	return result, nil
}

func loadUpgradeLoopNodeState(ctx context.Context, db *sql.DB, snap *upgradeSourceSnapshot) error {
	if err := loadUpgradeNodeControls(ctx, db, snap); err != nil {
		return err
	}
	if err := loadUpgradeGenerationOutputs(ctx, db, snap); err != nil {
		return err
	}
	if err := loadUpgradeLoopEventSeqs(ctx, db, snap); err != nil {
		return err
	}
	if err := loadStringSet(ctx, db, "SELECT id FROM loop_run_events", snap.existingEventIDs); err != nil {
		return fmt.Errorf("globaldb: load loop_run_events IDs for upgrade: %w", err)
	}
	return nil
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
		ctx, "SELECT loop_run_id, generation, node_id, item_index FROM loop_generation_outputs",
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
		snap.existingOutputs[fmt.Sprintf("%s\x00%d\x00%s\x00%d", loopRunID, gen, nodeID, idx)] = true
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
