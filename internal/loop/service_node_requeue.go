package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
)

// RequeueNode clears one quarantine episode and reserves the next coordinator generation.
func (s *service) RequeueNode(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	reason string,
	principal actor.Context,
) (NodeRequeueResult, error) {
	return s.requeueNodeWithRevision(ctx, ws, runID, nodeID, reason, nil, principal)
}

func (s *service) requeueNodeWithRevision(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	reason string,
	expectedRevision *int64,
	principal actor.Context,
) (NodeRequeueResult, error) {
	run, err := s.requireMutableRun(ctx, ws, runID, principal)
	if err != nil {
		return NodeRequeueResult{}, err
	}
	store, ok := s.store.(NodeRequeueStore)
	if !ok {
		return NodeRequeueResult{}, fmt.Errorf("%w: node requeue store is unavailable", ErrActionDependencyMissing)
	}
	if controls, ok := s.store.(NodeControlReader); ok {
		nodeControls, listErr := controls.ListNodeControls(ctx, run.WorkspaceID, run.ID)
		if listErr != nil {
			return NodeRequeueResult{}, listErr
		}
		if control, found := nodeControlsByID(nodeControls)[NodeID(strings.TrimSpace(string(nodeID)))]; found &&
			control.Quarantined {
			entry, decodeErr := DecodeQuarantineEntry(control.QuarantineEntry)
			if decodeErr == nil && QuarantineEntryNeedsWatchAmend(entry) {
				return NodeRequeueResult{}, reasonError(
					ReasonCodeNodeAmendRequired,
					ErrNodeAmendRequired,
					map[string]string{
						metadataNodeIDKey:        string(nodeID),
						watchEventsPayloadReason: entry.Reason,
					},
				)
			}
		}
	}
	result, err := store.RequeueNode(ctx, NodeRequeueMutation{
		WorkspaceID:      ws,
		RunID:            runID,
		NodeID:           nodeID,
		Reason:           strings.TrimSpace(reason),
		ExpectedRevision: expectedRevision,
		Actor:            principal,
		RequestedAt:      s.now().UTC(),
	})
	if err != nil {
		return NodeRequeueResult{}, err
	}
	activationCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), execution.DefaultLeaseDuration)
	defer cancel()
	if s.coordinatorActivator != nil {
		s.coordinatorActivator.ActivateCoordinatorRun(activationCtx, &result.Coordinator)
	}
	if s.workerRunActivator != nil {
		for idx := range result.Workers {
			s.workerRunActivator.ActivateWorkerRun(activationCtx, &result.Workers[idx])
		}
	}
	return result, nil
}

// ResumeNodeWait atomically claims one manual wait payload and wakes its coordinator.
func (s *service) ResumeNodeWait(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	itemIndex int,
	payload json.RawMessage,
	principal actor.Context,
) (WaitResumeResult, error) {
	if err := principal.Validate(); err != nil {
		return WaitResumeResult{}, fmt.Errorf("%w: actor context: %w", ErrValidation, err)
	}
	if err := authorizeActorMutationScope(principal); err != nil {
		return WaitResumeResult{}, err
	}
	store, ok := s.store.(WaitAdmission)
	if !ok {
		return WaitResumeResult{}, fmt.Errorf("%w: wait admission store is unavailable", ErrActionDependencyMissing)
	}
	run, err := s.Get(ctx, ws, runID)
	if err != nil {
		return WaitResumeResult{}, err
	}
	if err := authorizeRunMutationProfile(*run, principal); err != nil {
		return WaitResumeResult{}, err
	}
	if err := rejectHistoricalRunMutation(*run); err != nil {
		return WaitResumeResult{}, err
	}
	resolved, err := s.pinnedResolvedDefinition(ctx, *run)
	if err != nil {
		return WaitResumeResult{}, err
	}
	claimedByKind := string(principal.Actor.Kind.Normalize())
	claimedByID := strings.TrimSpace(principal.Actor.Ref)
	if claimedByID == "" {
		claimedByID = claimedByKind
	}
	defaults := DefaultLifecycleConfig()
	admissionAttempts := *defaults.WaitAdmissionAttempts
	if resolved.EffectiveConfig.Lifecycle.WaitAdmissionAttempts != nil {
		admissionAttempts = *resolved.EffectiveConfig.Lifecycle.WaitAdmissionAttempts
	}
	result, err := store.ResumeWait(ctx, WaitResumeMutation{
		WorkspaceID:       ws,
		RunID:             runID,
		Generation:        run.Generation,
		NodeID:            nodeID,
		ItemIndex:         itemIndex,
		Payload:           append(json.RawMessage(nil), payload...),
		ClaimedByKind:     claimedByKind,
		ClaimedByID:       claimedByID,
		AdmissionAttempts: admissionAttempts,
		RequestedAt:       s.now().UTC(),
	})
	if err != nil {
		return WaitResumeResult{}, err
	}
	activationCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), execution.DefaultLeaseDuration)
	defer cancel()
	if result.Coordinator != nil && s.coordinatorActivator != nil {
		s.coordinatorActivator.ActivateCoordinatorRun(activationCtx, result.Coordinator)
	}
	return result, nil
}

// NodeLifecycleService exposes node-scoped control verbs implemented by the aggregate.
type NodeLifecycleService interface {
	PauseNode(
		context.Context,
		WorkspaceID,
		RunID,
		NodeID,
		*int,
		NodePauseMode,
		string,
		actor.Context,
	) (NodePauseResult, error)
	ResumeNode(
		context.Context,
		WorkspaceID,
		RunID,
		NodeID,
		*int,
		NodeResumeMode,
		actor.Context,
	) (NodeResumeResult, error)
	ResumeNodeWait(
		context.Context,
		WorkspaceID,
		RunID,
		NodeID,
		int,
		json.RawMessage,
		actor.Context,
	) (WaitResumeResult, error)
	RequeueNode(
		context.Context,
		WorkspaceID,
		RunID,
		NodeID,
		string,
		actor.Context,
	) (NodeRequeueResult, error)
	AmendQuarantinedWatch(context.Context, WatchAmendInput) (WatchAmendResult, error)
	RequeueQuarantinedByReason(context.Context, BulkNodeReasonInput) (BulkNodeResult, error)
	CancelQuarantinedByReason(context.Context, BulkNodeReasonInput) (BulkNodeResult, error)
	AmendQuarantinedByReason(context.Context, BulkWatchAmendInput) (BulkNodeResult, error)
}

var _ NodeLifecycleService = (*service)(nil)
