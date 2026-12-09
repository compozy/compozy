package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

func (c *step3Classifier) quarantineRun(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	task upgradeTaskRow,
	hasLoop bool,
	cell upgradeCellIdentity,
	reasonCode string,
	detail string,
) {
	loopRunID := strings.TrimSpace(run.LoopRunID.String)
	profileID := task.ProfileID
	if profileID == "" {
		profileID = loopRun.ProfileID
	}
	workspaceID := normalizeUpgradeWorkspace(run.WorkspaceID)
	if workspaceID == "" && hasLoop {
		workspaceID = loopRun.WorkspaceID
	}
	c.baseline.QuarantinedRuns++
	if hasLoop {
		c.baseline.QuarantinedTokenSums[loopRunID] += run.TokensUsed
	}
	retirementReason := reasonCode
	if detail != "" && detail != reasonCode {
		retirementReason = reasonCode + ":" + detail
	}
	c.retirements = append(c.retirements, stagedRetirementRow{
		SubjectKind:    "task_run",
		SubjectID:      run.ID,
		ProfileID:      profileID,
		WorkspaceID:    workspaceID,
		Disposition:    upgradeDispositionQuarantined,
		Reason:         retirementReason,
		RetiredAt:      c.now,
		PreviousStatus: run.Status,
	})
	slog.WarnContext(
		c.ctx,
		"upgrade.row_quarantined",
		"run_id", run.ID,
		upgradeLoopRunIDField, loopRunID,
		"reason", reasonCode,
		"detail", detail,
		"tokens_used", run.TokensUsed,
	)
	if !hasLoop {
		return
	}
	isOpen := isOpenExecutionStatus(run.Status)
	if cell.HasCell {
		outKey := fmt.Sprintf("%s\x00%d\x00%s\x00%d", loopRunID, cell.Generation, cell.NodeID, cell.ItemIndex)
		if isOpen || c.snap.existingOpenOutputs[outKey] {
			c.recordNodeQuarantine(loopRun, cell, run.Attempt, reasonCode, detail)
		}
		return
	}
	if isOpen && run.RunKind != upgradeRunKindCoordinator {
		c.recordRunPause(loopRunID, upgradePauseReasonQuarantine, "daemon", "upgrade")
	}
}

func (c *step3Classifier) recordNodeQuarantine(
	loopRun upgradeLoopRunRow,
	cell upgradeCellIdentity,
	attempt int64,
	reasonCode string,
	detail string,
) {
	cellKey := fmt.Sprintf("%s\x00%d\x00%s\x00%d", loopRun.ID, cell.Generation, cell.NodeID, cell.ItemIndex)
	if _, exists := c.nodeQuarantines[cellKey]; exists {
		return
	}
	ctrlKey := loopRun.ID + "\x00" + cell.NodeID
	existingEntry := c.snap.existingNodeControl[ctrlKey]
	entryJSON, eventPayloadJSON, err := buildUpgradeQuarantineJSON(
		existingEntry, loopRun.ID, cell.Generation, cell.NodeID, cell.ItemIndex,
		attempt, reasonCode, detail, c.now,
	)
	if err != nil {
		slog.WarnContext(c.ctx, "upgrade.row_quarantined", upgradeLoopRunIDField, loopRun.ID, "error", err)
		return
	}
	c.snap.existingNodeControl[ctrlKey] = sql.NullString{String: entryJSON, Valid: true}
	isPrimary := 0
	if !c.controlPrimary[ctrlKey] {
		c.controlPrimary[ctrlKey] = true
		isPrimary = 1
	} else {
		for _, row := range c.nodeQuarantines {
			if row.LoopRunID == loopRun.ID && row.NodeID == cell.NodeID && row.IsControlPrimary == 1 {
				row.QuarantineEntryJSON = entryJSON
			}
		}
	}
	c.snap.maxEventSeqByLoop[loopRun.ID]++
	eventSeq := c.snap.maxEventSeqByLoop[loopRun.ID]
	eventID := c.allocateUniqueEventID(
		fmt.Sprintf("upgrade-quarantine:%s:%d:%s:%d", loopRun.ID, cell.Generation, cell.NodeID, cell.ItemIndex),
	)
	c.nodeQuarantines[cellKey] = &stagedNodeQuarantineRow{
		LoopRunID:           loopRun.ID,
		WorkspaceID:         loopRun.WorkspaceID,
		Generation:          cell.Generation,
		NodeID:              cell.NodeID,
		ItemIndex:           cell.ItemIndex,
		IsControlPrimary:    isPrimary,
		QuarantineEntryJSON: entryJSON,
		EventID:             eventID,
		EventSeq:            eventSeq,
		EventPayloadJSON:    eventPayloadJSON,
		At:                  c.now,
	}
}

func (c *step3Classifier) recordNodePause(
	loopRunID string,
	generation int64,
	nodeID string,
	itemIndex int64,
	task upgradeTaskRow,
) {
	ctrlKey := loopRunID + "\x00" + nodeID
	if _, exists := c.nodePauses[ctrlKey]; !exists {
		actorKind := strings.TrimSpace(task.PausedBy)
		if !isValidActorKind(actorKind) {
			actorKind = upgradeActorKindDaemon
		}
		actorID := strings.TrimSpace(task.PausedBy)
		if actorID == "" {
			actorID = "upgrade"
		}
		reason := strings.TrimSpace(task.PausedReason)
		if reason == "" {
			reason = "task pause migrated on upgrade"
		}
		requestedAt := c.now
		if task.PausedAt.Valid && strings.TrimSpace(task.PausedAt.String) != "" {
			requestedAt = task.PausedAt.String
		}
		c.nodePauses[ctrlKey] = stagedNodePauseRow{
			LoopRunID:        loopRunID,
			NodeID:           nodeID,
			PauseActorKind:   actorKind,
			PauseActorID:     actorID,
			PauseReason:      reason,
			PauseRequestedAt: requestedAt,
			UpdatedAt:        c.now,
		}
	}
	cellKey := fmt.Sprintf("%s\x00%d\x00%s\x00%d", loopRunID, generation, nodeID, itemIndex)
	c.nodePauseCells[cellKey] = stagedNodePauseCell{
		LoopRunID:  loopRunID,
		Generation: generation,
		NodeID:     nodeID,
		ItemIndex:  itemIndex,
	}
}

func (c *step3Classifier) recordRunPause(loopRunID, pauseReason, actorKind, actorID string) {
	if existing, exists := c.runPauses[loopRunID]; exists && existing.PauseReason == upgradePauseReasonQuarantine {
		return
	}
	c.runPauses[loopRunID] = stagedRunPauseRow{
		LoopRunID:   loopRunID,
		PauseReason: pauseReason,
		ActorKind:   actorKind,
		ActorID:     actorID,
		RequestedAt: c.now,
	}
}

func (c *step3Classifier) classifyParkedCellTasks() {
	taskList := make([]upgradeTaskRow, 0, len(c.snap.tasks))
	for _, task := range c.snap.tasks {
		taskList = append(taskList, task)
	}
	slices.SortFunc(taskList, func(a, b upgradeTaskRow) int {
		return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(b.ID, a.ID))
	})
	for _, task := range taskList {
		if strings.HasPrefix(task.ID, "loop.") && strings.HasSuffix(task.ID, ".coordinator") {
			continue
		}
		cell, obj, err := parseUpgradeCellIdentity(task.MetadataJSON)
		if err != nil || obj == nil {
			continue
		}
		loopRunID, hasLoopField := jsonRawNonEmptyStringField(obj, upgradeLoopRunIDField)
		if !hasLoopField {
			continue
		}
		loopRun, exists := c.snap.loopRuns[loopRunID]
		if !exists || task.ProfileID != loopRun.ProfileID ||
			normalizeUpgradeWorkspace(task.WorkspaceID) != loopRun.WorkspaceID || !cell.HasCell {
			if !c.tasksWithRuns[task.ID] {
				c.baseline.QuarantinedTasks++
				c.retirements = append(c.retirements, stagedRetirementRow{
					SubjectKind:    "task",
					SubjectID:      task.ID,
					ProfileID:      task.ProfileID,
					WorkspaceID:    normalizeUpgradeWorkspace(task.WorkspaceID),
					Disposition:    upgradeDispositionQuarantined,
					Reason:         upgradeQuarantineReasonUnclassified + ":invalid_parked_cell",
					RetiredAt:      c.now,
					PreviousStatus: task.Status,
				})
			}
			continue
		}
		cellKey := fmt.Sprintf("%s\x00%d\x00%s\x00%d", loopRunID, cell.Generation, cell.NodeID, cell.ItemIndex)
		if _, seen := c.cellStates[cellKey]; seen {
			continue
		}
		c.cellStates[cellKey] = stagedCellStateRow{
			LoopRunID:    loopRunID,
			Generation:   cell.Generation,
			NodeID:       cell.NodeID,
			ItemIndex:    cell.ItemIndex,
			Label:        task.Title,
			MetadataJSON: normalizeNullableJSON(task.MetadataJSON),
			UpdatedAt:    task.UpdatedAt,
		}
	}
}

func (c *step3Classifier) logDanglingPreviousRuns() {
	for _, ref := range c.copiedPrevRefs {
		if !c.copiedIDs[ref.PreviousRunID] {
			slog.WarnContext(
				c.ctx, upgradeDanglingReferenceEvent,
				"kind", "previous_run_id", "run_id", ref.RunID, "previous_run_id", ref.PreviousRunID,
			)
		}
	}
	c.copiedPrevRefs = nil
}

func (c *step3Classifier) allocateUniqueEventID(base string) string {
	candidate := base
	for suffix := 2; c.eventIDExists(candidate); suffix++ {
		candidate = fmt.Sprintf("%s:%d", base, suffix)
	}
	c.allocatedEventIDs[candidate] = true
	return candidate
}

func (c *step3Classifier) eventIDExists(id string) bool {
	if c.allocatedEventIDs[id] {
		return true
	}
	if c.tx == nil {
		return false
	}
	var exists int
	if err := c.tx.QueryRowContext(
		c.ctx, "SELECT EXISTS(SELECT 1 FROM loop_run_events WHERE id = ?)", id,
	).Scan(&exists); err != nil {
		return false
	}
	return exists == 1
}

func (c *step3Classifier) classifyAndPersistContextTables(ctx context.Context, db *sql.DB) (retErr error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("globaldb: begin Step 3 context transaction: %w", err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			retErr = errors.Join(retErr, err)
		}
	}()
	c.tx = tx
	if err := createLoopSubstrateMigrationContextTables(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO loop_substrate_migration_context (singleton, prepared_at) VALUES (1, ?)`,
		c.now,
	); err != nil {
		return fmt.Errorf("globaldb: write Step 3 context marker: %w", err)
	}
	if err := c.classifyTaskRunsBatched(ctx, tx); err != nil {
		return err
	}
	if err := c.insertRemainingStagedRows(ctx, tx); err != nil {
		return err
	}
	if err := c.captureStagedSideTableCounts(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *step3Classifier) flushBatchExecutionAndRetirementRows(ctx context.Context, tx *sql.Tx) error {
	for _, row := range c.executions {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_executions (
				run_id, profile_id, workspace_id, loop_run_id, kind,
				generation, node_id, item_index, cell_epoch, goal_control_epoch,
				priority, max_attempts, metadata_json, claim_token
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.RunID, row.ProfileID, row.WorkspaceID, row.LoopRunID, row.Kind,
			row.Generation, row.NodeID, row.ItemIndex, row.CellEpoch, row.GoalControlEpoch,
			row.Priority, row.MaxAttempts, row.MetadataJSON, row.ClaimToken,
		); err != nil {
			return fmt.Errorf("globaldb: stage migrated execution %q: %w", row.RunID, err)
		}
	}
	c.executions = c.executions[:0]
	for _, row := range c.retirements {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_retirement (
				subject_kind, subject_id, profile_id, workspace_id, disposition, reason, retired_at, previous_status
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			row.SubjectKind, row.SubjectID, row.ProfileID, row.WorkspaceID,
			row.Disposition, row.Reason, row.RetiredAt, row.PreviousStatus,
		); err != nil {
			return fmt.Errorf("globaldb: stage retirement %s/%q: %w", row.SubjectKind, row.SubjectID, err)
		}
	}
	c.retirements = c.retirements[:0]
	for _, cmd := range c.terminalCommands {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_terminal_commands (run_id, intent_json)
			VALUES (?, ?)`,
			cmd.RunID, cmd.IntentJSON,
		); err != nil {
			return fmt.Errorf("globaldb: stage translated terminal command for run %q: %w", cmd.RunID, err)
		}
	}
	c.terminalCommands = c.terminalCommands[:0]
	return nil
}

func (c *step3Classifier) insertRemainingStagedRows(ctx context.Context, tx *sql.Tx) error {
	if err := c.flushBatchExecutionAndRetirementRows(ctx, tx); err != nil {
		return err
	}
	for _, cell := range c.cellStates {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_cell_state (
				loop_run_id, generation, node_id, item_index, label, metadata_json, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			cell.LoopRunID, cell.Generation, cell.NodeID, cell.ItemIndex,
			cell.Label, cell.MetadataJSON, cell.UpdatedAt,
		); err != nil {
			return fmt.Errorf("globaldb: stage cell state %q/%s: %w", cell.LoopRunID, cell.NodeID, err)
		}
	}
	for loopRunID, tokens := range c.baseline.QuarantinedTokenSums {
		if tokens == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_quarantined_tokens (loop_run_id, tokens) VALUES (?, ?)`,
			loopRunID, tokens,
		); err != nil {
			return fmt.Errorf("globaldb: stage quarantined tokens for %q: %w", loopRunID, err)
		}
	}
	if err := c.insertStagedQuarantineAndPauseRows(ctx, tx); err != nil {
		return err
	}
	return c.insertStagedRetiredPreClaimNotice(ctx, tx)
}

func (c *step3Classifier) insertStagedQuarantineAndPauseRows(ctx context.Context, tx *sql.Tx) error {
	for _, row := range c.nodeQuarantines {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_node_quarantines (
				loop_run_id, workspace_id, generation, node_id, item_index, is_control_primary,
				quarantine_entry_json, event_id, event_seq, event_payload_json, at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.LoopRunID, row.WorkspaceID, row.Generation, row.NodeID, row.ItemIndex, row.IsControlPrimary,
			row.QuarantineEntryJSON, row.EventID, row.EventSeq, row.EventPayloadJSON, row.At,
		); err != nil {
			return fmt.Errorf("globaldb: stage node quarantine %q/%s: %w", row.LoopRunID, row.NodeID, err)
		}
	}
	for _, row := range c.nodePauses {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_node_pauses (
				loop_run_id, node_id, pause_actor_kind, pause_actor_id, pause_reason, pause_requested_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			row.LoopRunID, row.NodeID, row.PauseActorKind, row.PauseActorID,
			row.PauseReason, row.PauseRequestedAt, row.UpdatedAt,
		); err != nil {
			return fmt.Errorf("globaldb: stage node pause %q/%s: %w", row.LoopRunID, row.NodeID, err)
		}
	}
	for _, row := range c.nodePauseCells {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_node_pause_cells (
				loop_run_id, generation, node_id, item_index
			) VALUES (?, ?, ?, ?)`,
			row.LoopRunID, row.Generation, row.NodeID, row.ItemIndex,
		); err != nil {
			return fmt.Errorf("globaldb: stage node pause cell %q/%s: %w", row.LoopRunID, row.NodeID, err)
		}
	}
	for _, row := range c.runPauses {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO loop_substrate_migration_run_pauses (
				loop_run_id, pause_reason, actor_kind, actor_id, requested_at
			) VALUES (?, ?, ?, ?, ?)`,
			row.LoopRunID, row.PauseReason, row.ActorKind, row.ActorID, row.RequestedAt,
		); err != nil {
			return fmt.Errorf("globaldb: stage run pause %q: %w", row.LoopRunID, err)
		}
	}
	return nil
}

func (c *step3Classifier) insertStagedRetiredPreClaimNotice(ctx context.Context, tx *sql.Tx) error {
	if c.baseline.PreClaimHookCount == 0 {
		return nil
	}
	payload, err := json.Marshal(map[string]any{
		"event":       upgradeRetiredPreClaimEvent,
		"replacement": "loop.execution.pre_claim",
		"count":       c.baseline.PreClaimHookCount,
		"sources":     c.baseline.PreClaimHookSources,
	})
	if err != nil {
		return fmt.Errorf("globaldb: encode retired pre_claim notice: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO loop_substrate_migration_notices (key, payload, created_at) VALUES (?, ?, ?)`,
		upgradeRetiredPreClaimNoticeKey, string(payload), c.now,
	); err != nil {
		return fmt.Errorf("globaldb: stage retired pre_claim notice: %w", err)
	}
	return nil
}

func (c *step3Classifier) captureStagedSideTableCounts(ctx context.Context, tx *sql.Tx) error {
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM task_run_idempotency AS i
		JOIN loop_substrate_migration_executions AS m ON m.run_id = i.run_id`,
	).Scan(&c.baseline.CopiedIdempotency); err != nil {
		return fmt.Errorf("globaldb: count copied idempotency rows: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM (
			SELECT c.run_id, 'required' AS pref, c.capability_id
			FROM task_run_required_capabilities AS c
			JOIN loop_substrate_migration_executions AS m ON m.run_id = c.run_id
			WHERE length(trim(c.capability_id)) > 0
			UNION
			SELECT c.run_id, 'preferred' AS pref, c.capability_id
			FROM task_run_preferred_capabilities AS c
			JOIN loop_substrate_migration_executions AS m ON m.run_id = c.run_id
			WHERE length(trim(c.capability_id)) > 0
		)`,
	).Scan(&c.baseline.CopiedCapabilities); err != nil {
		return fmt.Errorf("globaldb: count copied capability rows: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM task_run_terminal_commands AS tc
		JOIN loop_substrate_migration_executions AS m ON m.run_id = tc.run_id`,
	).Scan(&c.baseline.CopiedTerminalCommands); err != nil {
		return fmt.Errorf("globaldb: count copied terminal command rows: %w", err)
	}
	return nil
}
