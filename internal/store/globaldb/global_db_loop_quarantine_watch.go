package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const watchRetirementClaimActorID = "watch-retirement"

var (
	_ looppkg.ParkedWatchRetirementStore = (*GlobalDB)(nil)
	_ looppkg.NodeWatchAmendStore        = (*LoopRepo)(nil)
	_ looppkg.NodeWatchAmendStore        = (*GlobalDB)(nil)
	_ looppkg.QuarantinedNodeReader      = (*LoopRepo)(nil)
	_ looppkg.QuarantinedNodeReader      = (*GlobalDB)(nil)
)

// QuarantineParkedWatchNode atomically quarantines one parked watch-events or event-backed
// wait node referencing a retired watch kind or filter field. Idempotent if already quarantined.
func (g *LoopRepo) QuarantineParkedWatchNode(
	ctx context.Context,
	req looppkg.ParkedWatchQuarantineRequest,
) (bool, error) {
	if err := g.checkReady(ctx, "quarantine parked watch node"); err != nil {
		return false, err
	}
	runID := looppkg.RunID(strings.TrimSpace(string(req.LoopRunID)))
	nodeID := looppkg.NodeID(strings.TrimSpace(string(req.NodeID)))
	if runID == "" || nodeID == "" || req.Generation < 1 ||
		len(req.QuarantineEntry) == 0 || !json.Valid(req.QuarantineEntry) {
		return false, fmt.Errorf("%w: parked watch quarantine request is incomplete", looppkg.ErrValidation)
	}
	at := req.At
	if at.IsZero() {
		at = g.now().UTC()
	} else {
		at = at.UTC()
	}
	applied := false
	err := g.withImmediateTransaction(ctx, "quarantine parked watch node", func(exec globalSQLExecutor) error {
		var txErr error
		applied, txErr = quarantineParkedWatchNodeWithExecutor(ctx, exec, &req, runID, nodeID, at)
		return txErr
	})
	if err != nil {
		return false, err
	}
	return applied, nil
}

func quarantineParkedWatchNodeWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	req *looppkg.ParkedWatchQuarantineRequest,
	runID looppkg.RunID,
	nodeID looppkg.NodeID,
	at time.Time,
) (bool, error) {
	run, err := getLoopRunByIDWithExecutor(ctx, exec, runID)
	if err != nil {
		return false, err
	}
	if run.Status.Terminal() {
		return false, nil
	}
	control, found, err := loadNodePauseControl(ctx, exec, run.WorkspaceID, runID, nodeID)
	if err != nil {
		return false, err
	}
	if found && (control.Quarantined || control.CancelState != "") {
		return false, nil
	}
	if err := upsertQuarantinedWatchControl(
		ctx, exec, runID, nodeID, found, control.Revision, req.QuarantineEntry, at,
	); err != nil {
		return false, err
	}
	if _, err := exec.ExecContext(
		ctx,
		`UPDATE loop_generation_outputs
		 SET status = 'quarantined', execution_id = NULL, next_attempt_at = NULL, epoch = epoch + 1
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ?
		   AND status IN ('waiting', 'pending', 'retrying', 'paused')`,
		string(runID), req.Generation, string(nodeID),
	); err != nil {
		return false, fmt.Errorf("store: quarantine parked watch output %s: %w", nodeID, err)
	}
	if _, err := exec.ExecContext(
		ctx,
		`UPDATE loop_node_waits
		 SET claim_state = 'claimed', claimed_by_kind = 'daemon', claimed_by_id = ?, claimed_at = ?
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ?
		   AND claim_state IN ('waiting', 'intervention_required')`,
		watchRetirementClaimActorID, at, string(runID), req.Generation, string(nodeID),
	); err != nil {
		return false, fmt.Errorf("store: retire parked watch wait %s: %w", nodeID, err)
	}
	payload := map[string]any{
		loopRunEventPayloadKeyGeneration:  req.Generation,
		loopRunEventPayloadKeyNodeID:      string(nodeID),
		loopRunEventPayloadKeyItemIndex:   max(0, req.ItemIndex),
		loopRunEventPayloadKeyReason:      strings.TrimSpace(req.Reason),
		loopRunEventPayloadKeyDisposition: looppkg.AttemptQuarantined,
		loopRunEventPayloadKeyEntry:       req.QuarantineEntry,
	}
	if err := appendLoopRunEventWithExecutor(
		ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodeQuarantined, payload, at,
	); err != nil {
		return false, err
	}
	return true, nil
}

func upsertQuarantinedWatchControl(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	nodeID looppkg.NodeID,
	found bool,
	expectedRevision int64,
	entry json.RawMessage,
	at time.Time,
) error {
	if !found {
		_, err := exec.ExecContext(
			ctx,
			`INSERT INTO loop_node_controls (
				loop_run_id, node_id, quarantined, quarantine_entry_json, quarantined_at, revision, updated_at
			) VALUES (?, ?, 1, ?, ?, 1, ?)`,
			string(runID), string(nodeID), string(entry), at, at,
		)
		if err != nil {
			return fmt.Errorf("store: insert quarantined watch control %s: %w", nodeID, err)
		}
		return nil
	}
	result, err := exec.ExecContext(
		ctx,
		`UPDATE loop_node_controls
		 SET quarantined = 1, quarantine_entry_json = ?, quarantined_at = ?,
		     revision = revision + 1, updated_at = ?
		 WHERE loop_run_id = ? AND node_id = ? AND quarantined = 0 AND revision = ?`,
		string(entry), at, at, string(runID), string(nodeID), expectedRevision,
	)
	if err != nil {
		return fmt.Errorf("store: update quarantined watch control %s: %w", nodeID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: inspect quarantined watch control %s: %w", nodeID, err)
	}
	if affected == 0 {
		return looppkg.ErrNodeBusy
	}
	return nil
}

// AmendQuarantinedNodeWatch persists an amended quarantine entry fenced by control revision.
func (g *LoopRepo) AmendQuarantinedNodeWatch(
	ctx context.Context,
	mutation looppkg.WatchAmendMutation,
) (looppkg.WatchAmendResult, error) {
	if err := g.checkReady(ctx, "amend quarantined Loop node watch"); err != nil {
		return looppkg.WatchAmendResult{}, err
	}
	if err := mutation.Validate(); err != nil {
		return looppkg.WatchAmendResult{}, err
	}
	var result looppkg.WatchAmendResult
	err := g.withImmediateTransaction(ctx, "amend quarantined Loop node watch", func(exec globalSQLExecutor) error {
		return amendQuarantinedNodeWatchWithExecutor(ctx, exec, &mutation, &result)
	})
	if err != nil {
		return looppkg.WatchAmendResult{}, err
	}
	return result, nil
}

func getLoopRunWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	ws looppkg.WorkspaceID,
	runID looppkg.RunID,
) (looppkg.Run, error) {
	row, err := sqlcgen.New(exec).GetLoopRun(ctx, sqlcgen.GetLoopRunParams{
		WorkspaceID: string(ws),
		ID:          string(runID),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return looppkg.Run{}, looppkg.ErrRunNotFound
		}
		return looppkg.Run{}, fmt.Errorf("store: get loop run: %w", err)
	}
	return loopRunFromGenerated(&row)
}

func amendQuarantinedNodeWatchWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	mutation *looppkg.WatchAmendMutation,
	result *looppkg.WatchAmendResult,
) error {
	run, err := getLoopRunWithExecutor(ctx, exec, mutation.WorkspaceID, mutation.RunID)
	if err != nil {
		return err
	}
	if run.Status.Terminal() {
		return loopLifecycleReasonError(
			looppkg.ReasonCodeRunTerminal,
			fmt.Errorf(
				"%w: terminal loop run %q cannot amend quarantined node",
				looppkg.ErrInvalidTransition,
				mutation.RunID,
			),
			string(run.Status),
			[]string{},
			runLifecycleWinner(run),
		)
	}
	control, found, err := loadNodePauseControl(ctx, exec, run.WorkspaceID, run.ID, mutation.NodeID)
	if err != nil {
		return err
	}
	if !found || !control.Quarantined {
		return fmt.Errorf("%w: node %q is not quarantined", looppkg.ErrNodeNotQuarantined, mutation.NodeID)
	}
	if control.CancelState != "" ||
		(mutation.ExpectedRevision != nil && control.Revision != *mutation.ExpectedRevision) {
		return fmt.Errorf("%w: node %q control revision changed", looppkg.ErrNodeBusy, mutation.NodeID)
	}
	res, err := exec.ExecContext(
		ctx,
		`UPDATE loop_node_controls
		 SET quarantine_entry_json = ?, revision = revision + 1, updated_at = ?
		 WHERE loop_run_id = ? AND node_id = ? AND quarantined = 1 AND revision = ?`,
		string(mutation.QuarantineEntry),
		mutation.RequestedAt.UTC(),
		string(run.ID),
		string(mutation.NodeID),
		control.Revision,
	)
	if err != nil {
		return fmt.Errorf("store: update amended quarantine entry for %s: %w", mutation.NodeID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: inspect amended quarantine write for %s: %w", mutation.NodeID, err)
	}
	if affected != 1 {
		return fmt.Errorf("%w: node %q changed concurrently", looppkg.ErrNodeBusy, mutation.NodeID)
	}
	updated, _, err := loadNodePauseControl(ctx, exec, run.WorkspaceID, run.ID, mutation.NodeID)
	if err != nil {
		return err
	}
	payload := map[string]any{
		loopRunEventPayloadKeyNodeID:    string(mutation.NodeID),
		loopRunEventPayloadKeyActorKind: string(mutation.Actor.Actor.Kind.Normalize()),
		loopRunEventPayloadKeyActorID:   strings.TrimSpace(mutation.Actor.Actor.Ref),
		loopRunEventPayloadKeyReason:    strings.TrimSpace(mutation.Reason),
		"revision":                      updated.Revision,
	}
	if err := appendLoopRunEventWithExecutor(
		ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodeAmended, payload, mutation.RequestedAt.UTC(),
	); err != nil {
		return err
	}
	result.Control = updated
	result.Applied = true
	return nil
}

// ListQuarantinedNodesByReason lists quarantined nodes filtered by profile scope and reason.
func (g *LoopRepo) ListQuarantinedNodesByReason(
	ctx context.Context,
	query looppkg.QuarantinedNodeQuery,
) ([]looppkg.QuarantinedNodeCandidate, error) {
	if err := g.checkReady(ctx, "list quarantined loop nodes by reason"); err != nil {
		return nil, err
	}
	normalized, err := query.Normalize()
	if err != nil {
		return nil, err
	}
	var hasCursor int64
	if normalized.HasCursor {
		hasCursor = 1
	}
	rows, err := g.readQueries.ListQuarantinedNodesByReason(ctx, sqlcgen.ListQuarantinedNodesByReasonParams{
		Reason:           sql.NullString{String: normalized.Reason, Valid: true},
		AllProfiles:      normalized.ReadScope.AllProfiles,
		ProfileID:        normalized.ReadScope.ProfileID,
		AllWorkspaces:    normalized.AllWorkspaces,
		WorkspaceID:      string(normalized.WorkspaceID),
		FilterRunID:      string(normalized.RunID),
		HasCursor:        hasCursor,
		AfterWorkspaceID: string(normalized.AfterWorkspaceID),
		AfterRunID:       string(normalized.AfterRunID),
		AfterNodeID:      string(normalized.AfterNodeID),
		PageLimit:        int64(normalized.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("store: list quarantined nodes by reason %q: %w", normalized.Reason, err)
	}
	out := make([]looppkg.QuarantinedNodeCandidate, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		out = append(out, looppkg.QuarantinedNodeCandidate{
			WorkspaceID:     looppkg.WorkspaceID(row.WorkspaceID),
			ProfileID:       row.ProfileID,
			RunID:           looppkg.RunID(row.LoopRunID),
			NodeID:          looppkg.NodeID(row.NodeID),
			ItemIndex:       int(row.ItemIndex.Int64),
			HasItemIndex:    row.ItemIndex.Valid,
			Reason:          normalized.Reason,
			Revision:        row.Revision,
			QuarantineEntry: json.RawMessage(row.QuarantineEntryJson),
		})
	}
	return out, nil
}
