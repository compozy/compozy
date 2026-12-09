package loop

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"golang.org/x/sync/errgroup"
)

// CancelRun commits terminal truth before stopping every owned session.
func (s *service) CancelRun(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	reason string,
	principal actor.Context,
) error {
	return s.cancelRun(ctx, ws, runID, reason, principal)
}

// CancelNode fences and terminalizes one authored node across its live cells.
func (s *service) CancelNode(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	itemIndex *int,
	reason string,
	principal actor.Context,
) error {
	return s.cancelNode(ctx, ws, runID, nodeID, itemIndex, reason, principal)
}

func (s *service) cancelRun(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	reason string,
	principal actor.Context,
) error {
	store, mutation, err := s.prepareCancellation(ctx, ws, runID, "", reason, principal)
	if err != nil {
		return err
	}
	parentCloseActions, err := s.parentCloseActions(ctx, ws, runID)
	if err != nil {
		return err
	}
	mutation.Effects, err = s.renderCanceledEffects(ctx, ws, runID)
	if err != nil {
		return err
	}
	result, err := store.RequestRunCancellation(ctx, mutation)
	if err != nil {
		return err
	}
	if !result.Applied {
		return nil
	}
	if result.Terminal && result.Run.Status == StatusCanceled {
		s.interruptCoordinators(ctx, mutation)
	}
	s.revokeGoalPromptLeases(ctx, result.RevokedPromptLeases, TransitionCauseOperatorCancel)
	parentCloseErr := s.applyParentCloseActions(ctx, mutation, parentCloseActions)
	if result.Terminal {
		s.finishCommittedRunCancellation(ctx, mutation, &result)
	}
	return parentCloseErr
}

func (s *service) cancelNode(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	itemIndex *int,
	reason string,
	principal actor.Context,
) error {
	return s.cancelNodeWithGuard(ctx, ws, runID, nodeID, itemIndex, reason, nil, "", principal)
}

func (s *service) cancelNodeWithGuard(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	itemIndex *int,
	reason string,
	expectedRevision *int64,
	expectedQuarantineReason string,
	principal actor.Context,
) error {
	store, mutation, err := s.prepareCancellation(ctx, ws, runID, nodeID, reason, principal)
	if err != nil {
		return err
	}
	parentCloseActions, err := s.parentCloseActions(ctx, ws, runID)
	if err != nil {
		return err
	}
	parentCloseActions = parentCloseActionsForNode(parentCloseActions, nodeID, itemIndex)
	mutation.ItemIndex = cloneIntPointer(itemIndex)
	mutation.ExpectedRevision = expectedRevision
	mutation.ExpectedQuarantineReason = strings.TrimSpace(expectedQuarantineReason)
	mutation.Effects, err = s.renderNodeCanceledEffects(ctx, ws, runID, nodeID, itemIndex)
	if err != nil {
		return err
	}
	guarded := expectedRevision != nil || strings.TrimSpace(expectedQuarantineReason) != ""
	result, err := store.RequestNodeCancellation(ctx, mutation)
	if err != nil {
		return err
	}
	if result.Terminal || !result.Applied {
		if guarded {
			if result.Terminal {
				return reasonError(
					ReasonCodeRunTerminal,
					ErrInvalidTransition,
					map[string]string{metadataNodeIDKey: string(nodeID)},
				)
			}
			return reasonError(
				ReasonCodeNodeBusy,
				ErrNodeBusy,
				map[string]string{metadataNodeIDKey: string(nodeID)},
			)
		}
		return nil
	}
	parentCloseErr := s.applyParentCloseActions(ctx, mutation, parentCloseActions)
	s.activateCancellationResult(ctx, &result)
	s.stopCancellationSessions(ctx, mutation, result.SessionIDs)
	return parentCloseErr
}

func (s *service) renderNodeCanceledEffects(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	itemIndex *int,
) ([]RenderedEffectIntent, error) {
	run, err := s.store.GetLoopRun(ctx, ws, runID)
	if err != nil || run.Status.Terminal() {
		return nil, err
	}
	if strings.TrimSpace(run.DefinitionDigest) == "" {
		return nil, nil
	}
	snapshot, err := s.store.GetLoopDefinitionSnapshot(ctx, ws, run.ProfileID, run.DefinitionDigest)
	if err != nil {
		return nil, err
	}
	resolved, err := LoadExecutedDefinitionSnapshot(snapshot.Definition, run.DefinitionDigest)
	if err != nil {
		return nil, err
	}
	node, found := graphNode(resolved.Definition.Graph, nodeID)
	if !found {
		return nil, fmt.Errorf("%w: Loop node %q is not present in the executed definition", ErrValidation, nodeID)
	}
	resolvedItemIndex := 0
	if itemIndex != nil {
		resolvedItemIndex = *itemIndex
	}
	return RenderEffectIntents(node.OnCancel, EffectContextRequest{
		Run: &run, Trigger: EffectTriggerOnCancel, Generation: max(1, run.Generation),
		NodeID: nodeID, ItemIndex: resolvedItemIndex, Attempt: 1, Disposition: AttemptCanceled,
	})
}

func (s *service) prepareCancellation(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	reason string,
	principal actor.Context,
) (CancellationStore, CancellationMutation, error) {
	if _, err := s.requireMutableRun(ctx, ws, runID, principal); err != nil {
		return nil, CancellationMutation{}, err
	}
	store, ok := s.store.(CancellationStore)
	if !ok {
		return nil, CancellationMutation{}, fmt.Errorf(
			"%w: Loop cancellation store is unavailable",
			ErrActionDependencyMissing,
		)
	}
	mutation := CancellationMutation{
		WorkspaceID: ws, RunID: runID, NodeID: nodeID,
		Reason: strings.TrimSpace(reason), Actor: principal, RequestedAt: s.now().UTC(),
	}
	if err := mutation.Validate(nodeID != ""); err != nil {
		return nil, CancellationMutation{}, err
	}
	return store, mutation, nil
}

func (s *service) renderCanceledEffects(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
) ([]RenderedEffectIntent, error) {
	run, err := s.store.GetLoopRun(ctx, ws, runID)
	if err != nil || run.Status.Terminal() {
		return nil, err
	}
	if strings.TrimSpace(run.DefinitionDigest) == "" {
		return nil, nil
	}
	snapshot, err := s.store.GetLoopDefinitionSnapshot(ctx, ws, run.ProfileID, run.DefinitionDigest)
	if err != nil {
		return nil, err
	}
	resolved, err := LoadExecutedDefinitionSnapshot(snapshot.Definition, run.DefinitionDigest)
	if err != nil {
		return nil, err
	}
	effects, trigger := terminalEffectSpecs(resolved.Definition.Contract, StatusCanceled)
	return RenderEffectIntents(effects, EffectContextRequest{
		Run: &run, Trigger: trigger, Generation: max(1, run.Generation),
	})
}

func (s *service) deliverSessionCancellation(
	ctx context.Context,
	sessionIDs []string,
	reason string,
) error {
	if len(sessionIDs) == 0 {
		return nil
	}
	if s.cancellationSessions == nil {
		return fmt.Errorf("%w: Loop cancellation session controller is unavailable", ErrActionDependencyMissing)
	}
	deliveryCtx := context.WithoutCancel(ctx)
	var group errgroup.Group
	group.SetLimit(s.cancellationLimit)
	for _, sessionID := range sessionIDs {
		group.Go(func() error {
			stopCtx, cancel := context.WithTimeout(deliveryCtx, actionCancelMaxWait)
			defer cancel()
			if err := s.cancellationSessions.StopLoopSession(stopCtx, sessionID, reason); err != nil {
				return fmt.Errorf("stop Loop session %q: %w", sessionID, err)
			}
			return nil
		})
	}
	return group.Wait()
}

func (s *service) finishCommittedRunCancellation(
	ctx context.Context,
	mutation CancellationMutation,
	result *CancellationResult,
) {
	if result == nil {
		return
	}
	if !result.Terminal || result.Run.Status != StatusCanceled {
		return
	}
	s.dispatchCoordinatorTerminal(ctx, result.Run, TransitionCauseOperatorCancel, mutation.RequestedAt)
	s.stopCancellationSessions(ctx, mutation, result.SessionIDs)
}

// interruptCoordinators stops in-flight coordinator evaluations so a long gate command cannot
// outlive the canceled Run that owns it.
func (s *service) interruptCoordinators(ctx context.Context, mutation CancellationMutation) {
	if s.coordinatorInterrupt == nil {
		return
	}
	interrupted := s.coordinatorInterrupt.InterruptLoopCoordinatorRuns(string(mutation.RunID), mutation.Reason)
	if interrupted > 0 {
		s.logger.InfoContext(
			ctx,
			"loop cancellation interrupted in-flight coordinator evaluation",
			"workspace_id", mutation.WorkspaceID,
			"run_id", mutation.RunID,
			"interrupted", interrupted,
		)
	}
}

func (s *service) stopCancellationSessions(
	ctx context.Context,
	mutation CancellationMutation,
	sessionIDs []string,
) {
	if err := s.deliverSessionCancellation(ctx, sessionIDs, mutation.Reason); err != nil {
		s.logger.WarnContext(
			ctx,
			"loop cancellation session stop deferred",
			"workspace_id", mutation.WorkspaceID,
			"run_id", mutation.RunID,
			"node_id", mutation.NodeID,
			"actor_kind", mutation.Actor.Actor.Kind,
			"actor_id", mutation.Actor.Actor.Ref,
			"error", err,
		)
	}
}

func (s *service) activateCancellationResult(ctx context.Context, result *CancellationResult) {
	if result == nil || s.coordinatorActivator == nil || result.Coordinator == nil {
		return
	}
	activationCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), execution.DefaultLeaseDuration)
	defer cancel()
	s.coordinatorActivator.ActivateCoordinatorRun(activationCtx, *result.Coordinator)
}
