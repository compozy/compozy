package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func claimActiveApprovalWait(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	decision looppkg.GateDecisionRecord,
) error {
	wait, found, err := loadUniqueActiveApprovalWait(ctx, exec, run.ID, decision)
	if err != nil || !found {
		return err
	}
	payload, err := json.Marshal(map[string]any{
		watchEventsPayloadDecisionKey: decision.Decision, "criterion_id": decision.CriterionID,
	})
	if err != nil {
		return fmt.Errorf("store: marshal approval wait decision: %w", err)
	}
	actorKind := strings.TrimSpace(string(decision.Actor.Actor.Kind))
	actorID := strings.TrimSpace(decision.Actor.Actor.Ref)
	result, err := exec.ExecContext(ctx, `UPDATE loop_node_waits SET claim_state = 'resumed',
		claimed_by_kind = ?, claimed_by_id = ?, claimed_at = ?, ahead_payload_json = ?,
		next_escalation_at = NULL WHERE loop_run_id = ? AND generation = ? AND node_id = ?
		AND item_index = ? AND kind = 'approval_escalation'
		AND claim_state IN ('waiting','intervention_required') AND issued_epoch = ?`,
		actorKind, actorID, decision.DecidedAt.UTC(), string(payload), wait.LoopRunID,
		wait.Generation, wait.NodeID, wait.ItemIndex, wait.IssuedEpoch)
	if err != nil {
		return fmt.Errorf("store: claim active approval wait: %w", err)
	}
	if err := requireSingleWaitMutation(result); err != nil {
		return err
	}
	if err := rearmDecidedApprovalGate(ctx, exec, wait, decision.Decision); err != nil {
		return err
	}
	parkedFor := max(decision.DecidedAt.UTC().Sub(wait.CreatedAt.UTC()), 0)
	if err := shiftLoopWallClockIfUnparked(ctx, exec, run.ID, parkedFor); err != nil {
		return err
	}
	return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID,
		loopRunEventNodeWaitResumed, map[string]any{
			loopRunEventPayloadKeyGeneration:  wait.Generation,
			loopRunEventPayloadKeyNodeID:      wait.NodeID,
			loopRunEventPayloadKeyItemIndex:   wait.ItemIndex,
			loopRunEventPayloadKeyIssuedEpoch: wait.IssuedEpoch,
			loopRunEventPayloadKeyActorKind:   actorKind,
			loopRunEventPayloadKeyActorID:     actorID,
			loopRunEventPayloadKeyWaitKind:    looppkg.NodeWaitKindApprovalEscalation,
			"decision":                        decision.Decision,
		}, decision.DecidedAt)
}

func loadUniqueActiveApprovalWait(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	decision looppkg.GateDecisionRecord,
) (looppkg.NodeWait, bool, error) {
	var activeCount int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM loop_node_waits
		WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND kind = 'approval_escalation'
		AND claim_state IN ('waiting','intervention_required')`,
		runID, decision.Generation, decision.GateID).Scan(&activeCount); err != nil {
		return looppkg.NodeWait{}, false, fmt.Errorf("store: count active approval waits: %w", err)
	}
	if activeCount == 0 {
		return looppkg.NodeWait{}, false, nil
	}
	if activeCount > 1 {
		return looppkg.NodeWait{}, false, fmt.Errorf(
			"%w: gate %q has %d active approval waits but the decision has no item identity",
			looppkg.ErrTransitionConflict,
			decision.GateID,
			activeCount,
		)
	}
	var wait looppkg.NodeWait
	var itemIndex int64
	err := exec.QueryRowContext(ctx, `SELECT loop_run_id, generation, node_id, item_index,
		issued_epoch, created_at FROM loop_node_waits WHERE loop_run_id = ? AND generation = ?
		AND node_id = ? AND kind = 'approval_escalation'
		AND claim_state IN ('waiting','intervention_required')`,
		runID, decision.Generation, decision.GateID).Scan(
		&wait.LoopRunID, &wait.Generation, &wait.NodeID, &itemIndex, &wait.IssuedEpoch, &wait.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return looppkg.NodeWait{}, false, fmt.Errorf(
			"%w: active approval wait disappeared",
			looppkg.ErrTransitionConflict,
		)
	}
	if err != nil {
		return looppkg.NodeWait{}, false, fmt.Errorf("store: load active approval wait: %w", err)
	}
	wait.ItemIndex = int(itemIndex)
	return wait, true, nil
}

func rearmDecidedApprovalGate(
	ctx context.Context,
	exec globalSQLExecutor,
	wait looppkg.NodeWait,
	decision looppkg.GateDecision,
) error {
	if decision == looppkg.GateDecisionReject {
		return nil
	}
	affected, err := sqlcgen.New(exec).RearmLoopApprovalGate(ctx, sqlcgen.RearmLoopApprovalGateParams{
		LoopRunID: string(wait.LoopRunID), Generation: int64(wait.Generation),
		NodeID: string(wait.NodeID), ItemIndex: int64(wait.ItemIndex), ExpectedEpoch: wait.IssuedEpoch,
	})
	if err != nil {
		return fmt.Errorf("store: rearm decided approval gate: %w", err)
	}
	if affected != 1 {
		return fmt.Errorf("%w: approval gate changed before its decision", looppkg.ErrTransitionConflict)
	}
	return nil
}
