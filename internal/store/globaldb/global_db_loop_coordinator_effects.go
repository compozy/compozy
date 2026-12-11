package globaldb

import (
	"context"
	"fmt"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/gate"
)

func appendGenerationRouteTakenEvent(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	payload := map[string]any{
		loopRunEventPayloadKeyGeneration: generation,
		loopRunEventPayloadKeyNodeID:     event.NodeID,
		loopRunEventPayloadKeyItemIndex:  event.ItemIndex,
		loopRunEventPayloadKeyRoute:      event.SelectedRoute,
		loopRunEventPayloadKeyCause:      event.Reason,
	}
	if event.MatchedWhen != "" {
		payload[loopRunEventPayloadKeyMatchedWhen] = event.MatchedWhen
	}
	if event.DefaultRoute {
		payload[loopRunEventPayloadKeyDefault] = true
	}
	return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID, loopRunEventRouteTaken, payload, at)
}

func appendGenerationGateVerdictEvent(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	verdicts []gate.VerdictIntent,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	verdict, found := generationVerdictByGateInstance(verdicts, event.GateID, event.ItemIndex)
	if !found {
		return fmt.Errorf(
			"%w: gate_verdict event references unknown gate %q item %d",
			looppkg.ErrValidation, event.GateID, event.ItemIndex,
		)
	}
	return appendLoopGateVerdictEventWithExecutor(ctx, exec, run, generation, verdict, *event, at)
}

func appendGenerationNodePausedEvent(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodePaused,
		map[string]any{
			loopRunEventPayloadKeyGeneration: generation,
			loopRunEventPayloadKeyNodeID:     event.NodeID,
			loopRunEventPayloadKeyItemIndex:  event.ItemIndex,
			watchEventsPayloadAttemptKey:     event.Attempt,
			loopRunEventPayloadKeyActorKind:  event.ActorKind,
			loopRunEventPayloadKeyActorID:    event.ActorID,
			loopRunEventPayloadKeyReason:     event.Reason,
			"rule_id":                        event.RuleID,
		}, at)
}

func appendGenerationNodeWaitStartedEvent(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID,
		loopRunEventNodeWaitStarted, map[string]any{
			loopRunEventPayloadKeyGeneration:  generation,
			loopRunEventPayloadKeyNodeID:      event.NodeID,
			loopRunEventPayloadKeyItemIndex:   event.ItemIndex,
			loopRunEventPayloadKeyIssuedEpoch: event.IssuedEpoch,
			loopRunEventPayloadKeyWaitKind:    event.WaitKind,
			"resume_at":                       event.NextAttemptAt,
			"ahead_arrival":                   event.AheadArrival,
			"ahead_cursors":                   event.AheadCursors,
		}, at)
}

func appendGenerationNodeWaitResumedEvent(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	return appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID,
		loopRunEventNodeWaitResumed, map[string]any{
			loopRunEventPayloadKeyGeneration:  generation,
			loopRunEventPayloadKeyNodeID:      event.NodeID,
			loopRunEventPayloadKeyItemIndex:   event.ItemIndex,
			loopRunEventPayloadKeyIssuedEpoch: event.IssuedEpoch,
			loopRunEventPayloadKeyActorKind:   event.ActorKind,
			loopRunEventPayloadKeyActorID:     event.ActorID,
			loopRunEventPayloadKeyWaitKind:    event.WaitKind,
		}, at)
}

func appendRetryScheduledEffectEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	payload := map[string]any{
		loopRunEventPayloadKeyGeneration:  generation,
		loopRunEventPayloadKeyNodeID:      event.NodeID,
		loopRunEventPayloadKeyItemIndex:   event.ItemIndex,
		watchEventsPayloadAttemptKey:      event.Attempt,
		loopRunEventPayloadKeyIssuedEpoch: event.IssuedEpoch,
		loopNextAttemptAtColumn:           event.NextAttemptAt,
		"failure_class":                   event.FailureClass,
	}
	eventID, _, err := appendLoopRunEventWithIdentity(
		ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodeRetryScheduled, payload, at,
	)
	if err != nil {
		return err
	}
	return insertLoopEffectIntentsWithExecutor(ctx, exec, run, eventID, event.Effects, at)
}

func appendNodeOutcomeEffectEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	var kind string
	switch event.Kind {
	case looppkg.GenerationLifecycleEventNodeCanceled:
		kind = loopRunEventNodeCanceled
	case looppkg.GenerationLifecycleEventNodeFailed:
		kind = loopRunEventNodeFailed
	default:
		kind = loopRunEventNodeSucceeded
	}
	payload := map[string]any{
		loopRunEventPayloadKeyGeneration:  generation,
		loopRunEventPayloadKeyNodeID:      event.NodeID,
		loopRunEventPayloadKeyItemIndex:   event.ItemIndex,
		watchEventsPayloadAttemptKey:      event.Attempt,
		loopRunEventPayloadKeyDisposition: event.Disposition,
	}
	if event.Failure != nil {
		payload[loopRunEventPayloadKeyFailure] = event.Failure
	}
	eventID, _, err := appendLoopRunEventWithIdentity(ctx, exec, run.ID, run.WorkspaceID, kind, payload, at)
	if err != nil {
		return err
	}
	if event.Kind == looppkg.GenerationLifecycleEventNodeCanceled {
		if err := appendCanceledRequestEventsForNode(ctx, exec, run, generation, event.NodeID, at); err != nil {
			return err
		}
	}
	return insertLoopEffectIntentsWithExecutor(ctx, exec, run, eventID, event.Effects, at)
}

func appendCanceledRequestEventsForNode(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	nodeID string,
	at time.Time,
) (err error) {
	rows, err := exec.QueryContext(
		ctx,
		`SELECT item_index, actor_kind, actor_id FROM loop_requests
		 WHERE loop_run_id = ? AND generation = ? AND node_id = ? AND state = 'canceled'
		   AND resolved_at = ?`,
		run.ID, generation, nodeID, at.UTC(),
	)
	if err != nil {
		return err
	}
	defer func() { err = joinRowsCloseError(rows, err, "canceled Loop request rows") }()
	type canceledRequest struct {
		itemIndex int
		actorKind string
		actorID   string
	}
	requests := make([]canceledRequest, 0)
	for rows.Next() {
		var request canceledRequest
		if err := rows.Scan(&request.itemIndex, &request.actorKind, &request.actorID); err != nil {
			return err
		}
		requests = append(requests, request)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, request := range requests {
		if err := appendLoopRunEventWithExecutor(ctx, exec, run.ID, run.WorkspaceID,
			loopRunEventRequestCanceled, map[string]any{
				loopRunEventPayloadKeyGeneration: generation,
				loopRunEventPayloadKeyNodeID:     nodeID,
				loopRunEventPayloadKeyItemIndex:  request.itemIndex,
				loopRunEventPayloadKeyActorKind:  request.actorKind,
				loopRunEventPayloadKeyActorID:    request.actorID,
			}, at); err != nil {
			return err
		}
	}
	return nil
}

const (
	loopRunEventPayloadKeyDisposition = "disposition"
	loopRunEventPayloadKeyEntry       = "entry"
)

func appendNodeQuarantinedEffectEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	payload := map[string]any{
		loopRunEventPayloadKeyGeneration:  generation,
		loopRunEventPayloadKeyNodeID:      event.NodeID,
		loopRunEventPayloadKeyItemIndex:   event.ItemIndex,
		watchEventsPayloadAttemptKey:      event.Attempt,
		loopRunEventPayloadKeyDisposition: event.Disposition,
		loopRunEventPayloadKeyFailure:     event.Failure,
		loopRunEventPayloadKeyEntry:       event.QuarantineEntry,
	}
	eventID, _, err := appendLoopRunEventWithIdentity(
		ctx, exec, run.ID, run.WorkspaceID, loopRunEventNodeQuarantined, payload, at,
	)
	if err != nil {
		return err
	}
	return insertLoopEffectIntentsWithExecutor(ctx, exec, run, eventID, event.Effects, at)
}

func appendTargetBreakerTransitionEventWithExecutor(
	ctx context.Context,
	exec globalSQLExecutor,
	run looppkg.Run,
	generation int,
	event *looppkg.GenerationLifecycleEventIntent,
	at time.Time,
) error {
	return appendLoopRunEventWithExecutor(
		ctx, exec, run.ID, run.WorkspaceID, loopRunEventTargetBreakerTransition,
		map[string]any{
			loopRunEventPayloadKeyGeneration: generation,
			"family":                         event.TargetFamily,
			loopRunEventPayloadKeyTarget:     event.Target,
		},
		at,
	)
}
