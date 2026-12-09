package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/gate"
)

const loopRequestAgentsField = "agents"

func applyCoordinatorGenerationSnapshotIntentsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	snapshot looppkg.GenerationSnapshot,
	at time.Time,
) error {
	payload, err := looppkg.GenerationSnapshotPayloadFrom(snapshot.Payload)
	if err != nil {
		return err
	}
	if snapshot.Generation <= 0 {
		return fmt.Errorf("%w: generation snapshot generation must be positive", looppkg.ErrValidation)
	}
	if err := closeSettledRunAgentBindings(ctx, exec, &runAgentSnapshotSettlement{
		Payload:    payload,
		Generation: snapshot.Generation,
		TerminalAt: at,
	}); err != nil {
		return err
	}
	var provenance looppkg.GenerationIntent
	if generationSnapshotRequiresProvenance(&payload, snapshot.Generation, run.Generation) {
		provenance, err = persistGenerationProvenanceWithExecutor(ctx, exec, run, snapshot, &payload, at)
		if err != nil {
			return err
		}
	}
	if err := persistGenerationVerdictsWithExecutor(
		ctx, exec, run, snapshot.Generation, payload.Verdicts, at,
	); err != nil {
		return err
	}
	if err := persistGenerationBestUpdateWithExecutor(
		ctx, exec, run, snapshot.Generation, payload.BestUpdate,
	); err != nil {
		return err
	}
	if err := applyStrategyCancellationsWithExecutor(
		ctx, exec, run, snapshot.Generation, payload.StrategyCancellations,
	); err != nil {
		return err
	}
	if err := appendGenerationLifecycleEventsWithExecutor(
		ctx, exec, run, snapshot.Generation, provenance, &payload, at,
	); err != nil {
		return err
	}
	return appendRequestOpenedEventsWithExecutor(ctx, exec, run, snapshot.Generation, payload.Requests)
}

func appendRequestOpenedEventsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	requests []looppkg.RequestIntent,
) error {
	for i := range requests {
		request := &requests[i]
		payload := map[string]any{
			loopRunEventPayloadKeyGeneration: generation,
			loopRunEventPayloadKeyNodeID:     request.NodeID,
			loopRunEventPayloadKeyItemIndex:  request.ItemIndex,
			loopRunEventPayloadKeyKind:       request.Kind,
			loopRunEventPayloadKeyPrompt:     request.Prompt,
			"context":                        request.ContextPreview,
			"expect":                         request.AnswerSchema,
			"decisions":                      request.Decisions,
			loopRequestAgentsField:           request.Agents,
			loopRunEventPayloadKeyExpiresAt:  request.ExpiresAt,
		}
		if err := appendLoopRunEventWithExecutor(
			ctx, exec, run.ID, run.WorkspaceID, loopRunEventRequestOpened, payload, request.OpenedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

func generationSnapshotRequiresProvenance(
	payload *looppkg.GenerationSnapshotPayload,
	generation int,
	currentGeneration int,
) bool {
	if payload.GenerationProvenance != nil || generation > currentGeneration {
		return true
	}
	for i := range payload.Events {
		if payload.Events[i].Kind == looppkg.GenerationLifecycleEventGenerationStarted {
			return true
		}
	}
	return false
}

func persistGenerationProvenanceWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	snapshot looppkg.GenerationSnapshot,
	payload *looppkg.GenerationSnapshotPayload,
	at time.Time,
) (looppkg.GenerationIntent, error) {
	if payload.GenerationProvenance != nil {
		provenance := *payload.GenerationProvenance
		if provenance.Generation != int64(snapshot.Generation) {
			return looppkg.GenerationIntent{}, fmt.Errorf(
				"%w: generation provenance %d does not match snapshot generation %d",
				looppkg.ErrValidation, provenance.Generation, snapshot.Generation,
			)
		}
		if err := insertLoopGenerationWithExecutor(ctx, exec, run.ID, provenance, at); err != nil {
			return looppkg.GenerationIntent{}, err
		}
		return provenance, nil
	}
	return getLoopGenerationIntentWithExecutor(ctx, exec, run.ID, snapshot.Generation)
}

func getLoopGenerationIntentWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	generation int,
) (looppkg.GenerationIntent, error) {
	var parentGeneration int64
	var origin string
	err := exec.QueryRowContext(
		ctx,
		`SELECT parent_generation, origin FROM loop_generations WHERE loop_run_id = ? AND generation = ?`,
		string(runID),
		generation,
	).Scan(&parentGeneration, &origin)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return looppkg.GenerationIntent{}, fmt.Errorf(
				"%w: generation provenance is required for loop run %q generation %d",
				looppkg.ErrValidation, runID, generation,
			)
		}
		return looppkg.GenerationIntent{}, fmt.Errorf(
			"store: get generation provenance for loop run %q generation %d: %w", runID, generation, err,
		)
	}
	provenance := looppkg.GenerationIntent{
		Generation:       int64(generation),
		ParentGeneration: parentGeneration,
		Origin:           looppkg.GenerationOrigin(origin),
	}
	if err := provenance.Validate(); err != nil {
		return looppkg.GenerationIntent{}, fmt.Errorf("store: validate persisted generation provenance: %w", err)
	}
	return provenance, nil
}

func persistGenerationVerdictsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	verdicts []gate.VerdictIntent,
	at time.Time,
) error {
	for i := range verdicts {
		if err := insertLoopGateVerdictWithExecutor(ctx, exec, run.ID, generation, verdicts[i], at); err != nil {
			return err
		}
	}
	return nil
}

func persistGenerationBestUpdateWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	best *gate.BestUpdateIntent,
) error {
	if best == nil {
		return nil
	}
	if best.Generation != int64(generation) {
		return fmt.Errorf(
			"%w: generation best update %d does not match snapshot generation %d",
			looppkg.ErrValidation, best.Generation, generation,
		)
	}
	return updateLoopRunBestWithExecutor(ctx, exec, run.WorkspaceID, run.ID, &best.Generation, &best.Score)
}

func applyStrategyCancellationsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	intents []looppkg.StrategyCancellationIntent,
) error {
	for i := range intents {
		intent := &intents[i]
		requestResult, err := exec.ExecContext(
			ctx,
			`UPDATE loop_requests
			 SET state = 'canceled', resolved_at = ?, actor_kind = ?, actor_id = ?
			 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
			   AND state = 'pending'`,
			intent.At.UTC(), intent.ActorKind, intent.ActorID,
			run.ID, generation, intent.NodeID, intent.ItemIndex,
		)
		if err != nil {
			return fmt.Errorf("store: cancel strategy request cell: %w", err)
		}
		affected, err := requestResult.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: inspect strategy request cancellation: %w", err)
		}
		if _, err := exec.ExecContext(
			ctx,
			`UPDATE loop_node_waits SET claim_state = 'claimed',
			 claimed_by_kind = ?, claimed_by_id = ?, claimed_at = ?
			 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND item_index = ?
			   AND claim_state IN ('waiting','intervention_required')`,
			intent.ActorKind, intent.ActorID, intent.At.UTC(),
			run.ID, generation, intent.NodeID, intent.ItemIndex,
		); err != nil {
			return fmt.Errorf("store: claim strategy-canceled wait cell: %w", err)
		}
		if affected == 0 {
			continue
		}
		if err := appendLoopRunEventWithExecutor(
			ctx, exec, run.ID, run.WorkspaceID, loopRunEventRequestCanceled,
			map[string]any{
				loopRunEventPayloadKeyGeneration: generation,
				loopRunEventPayloadKeyNodeID:     intent.NodeID,
				loopRunEventPayloadKeyItemIndex:  intent.ItemIndex,
				loopRunEventPayloadKeyActorKind:  intent.ActorKind,
				loopRunEventPayloadKeyActorID:    intent.ActorID,
				loopRunEventPayloadKeyReason:     intent.ReasonCode,
			},
			intent.At.UTC(),
		); err != nil {
			return err
		}
	}
	return nil
}

func appendGenerationLifecycleEventsWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	provenance looppkg.GenerationIntent,
	payload *looppkg.GenerationSnapshotPayload,
	at time.Time,
) error {
	hasGenerationStarted := false
	for i := range payload.Events {
		event := &payload.Events[i]
		if event.Kind == looppkg.GenerationLifecycleEventGenerationStarted {
			hasGenerationStarted = true
		}
		if err := appendGenerationLifecycleEventWithExecutor(
			ctx, exec, run, generation, provenance, payload.Verdicts, event, at,
		); err != nil {
			return err
		}
	}
	if !hasGenerationStarted && generation > run.Generation {
		return appendLoopGenerationStartedEventWithExecutor(ctx, exec, run, provenance, at)
	}
	return nil
}

func appendGenerationLifecycleEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	provenance looppkg.GenerationIntent,
	verdicts []gate.VerdictIntent,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	switch event.Kind {
	case looppkg.GenerationLifecycleEventGenerationStarted:
		return appendLoopGenerationStartedEventWithExecutor(ctx, exec, run, provenance, at)
	case looppkg.GenerationLifecycleEventGateVerdict:
		return appendGenerationGateVerdictEvent(ctx, exec, run, generation, verdicts, event, at)
	case looppkg.GenerationLifecycleEventNodeRetryScheduled:
		return appendRetryScheduledEffectEventWithExecutor(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventNodeSucceeded,
		looppkg.GenerationLifecycleEventNodeFailed,
		looppkg.GenerationLifecycleEventNodeCanceled:
		return appendNodeOutcomeEffectEventWithExecutor(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventNodeQuarantined:
		return appendNodeQuarantinedEffectEventWithExecutor(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventNodeAttentionFlagged:
		return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID,
			loopRunEventNodeAttentionFlagged, map[string]any{
				loopRunEventPayloadKeyGeneration:    generation,
				loopRunEventPayloadKeyNodeID:        event.NodeID,
				loopRunEventPayloadKeyItemIndex:     event.ItemIndex,
				loopRunEventPayloadKeyAttentionFlag: event.AttentionFlag,
				"producer_node_id":                  event.AttentionProducerNodeID,
				loopRunEventPayloadKeyReason:        event.Reason,
			}, at)
	case looppkg.GenerationLifecycleEventNodePaused:
		return appendGenerationNodePausedEvent(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventNodeWaitStarted:
		return appendGenerationNodeWaitStartedEvent(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventNodeWaitResumed:
		return appendGenerationNodeWaitResumedEvent(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventTargetBreakerTransition:
		return appendTargetBreakerTransitionEventWithExecutor(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventPredicateDiagnostic:
		return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID,
			loopRunEventPredicateDiagnostic, map[string]any{
				loopRunEventPayloadKeyGeneration: generation,
				"predicate":                      event.Predicate,
				loopRunEventPayloadKeyCode:       event.DiagnosticCode,
				loopRunEventPayloadKeyReason:     event.Reason,
				"cost":                           event.Cost,
				"cost_limit":                     event.CostLimit,
				"warning":                        event.Warning,
			}, at)
	case looppkg.GenerationLifecycleEventRouteTaken:
		return appendGenerationRouteTakenEvent(ctx, exec, run, generation, event, at)
	case looppkg.GenerationLifecycleEventBranchPruned:
		return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID,
			loopRunEventBranchPruned, map[string]any{
				loopRunEventPayloadKeyGeneration: generation,
				loopRunEventPayloadKeyNodeID:     event.NodeID,
				"item_indexes":                   event.ItemIndexes,
				loopRunEventPayloadKeyReason:     event.Reason,
			}, at)
	default:
		return nil
	}
}

func generationVerdictByGateInstance(
	verdicts []gate.VerdictIntent,
	gateID string,
	itemIndex int,
) (gate.VerdictIntent, bool) {
	trimmedGateID := strings.TrimSpace(gateID)
	for i := range verdicts {
		if verdicts[i].GateID == trimmedGateID && verdicts[i].ItemIndex == itemIndex {
			return verdicts[i], true
		}
	}
	return gate.VerdictIntent{}, false
}
