package loop

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
)

// PauseNode parks one authored node across its live cells.
func (s *service) PauseNode(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	itemIndex *int,
	mode NodePauseMode,
	reason string,
	principal actor.Context,
) (NodePauseResult, error) {
	if _, err := s.requireMutableRun(ctx, ws, runID, principal); err != nil {
		return NodePauseResult{}, err
	}
	store, ok := s.store.(NodePauseStore)
	if !ok {
		return NodePauseResult{}, fmt.Errorf("%w: node pause store is unavailable", ErrActionDependencyMissing)
	}
	mutation := NodePauseMutation{
		WorkspaceID: ws,
		RunID:       runID,
		NodeID:      nodeID,
		ItemIndex:   cloneIntPointer(itemIndex),
		Mode:        mode,
		Reason:      strings.TrimSpace(reason),
		Actor:       principal,
		RequestedAt: s.now().UTC(),
	}
	result, err := store.PauseNode(ctx, mutation)
	if err != nil || mode != NodePauseCancel || len(result.SessionIDs) == 0 {
		return result, err
	}
	if err := s.deliverSessionCancellation(ctx, result.SessionIDs, mutation.Reason); err != nil {
		return result, err
	}
	return result, nil
}

// ResumeNode releases one node pause using the requested retry policy.
func (s *service) ResumeNode(
	ctx context.Context,
	ws WorkspaceID,
	runID RunID,
	nodeID NodeID,
	itemIndex *int,
	mode NodeResumeMode,
	principal actor.Context,
) (NodeResumeResult, error) {
	if _, err := s.requireMutableRun(ctx, ws, runID, principal); err != nil {
		return NodeResumeResult{}, err
	}
	store, ok := s.store.(NodePauseStore)
	if !ok {
		return NodeResumeResult{}, fmt.Errorf("%w: node pause store is unavailable", ErrActionDependencyMissing)
	}
	result, err := store.ResumeNode(ctx, NodeResumeMutation{
		WorkspaceID: ws,
		RunID:       runID,
		NodeID:      nodeID,
		ItemIndex:   cloneIntPointer(itemIndex),
		Mode:        mode,
		Actor:       principal,
		RequestedAt: s.now().UTC(),
	})
	if err != nil {
		return NodeResumeResult{}, err
	}
	activationCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), execution.DefaultLeaseDuration)
	defer cancel()
	if result.Coordinator != nil && s.coordinatorActivator != nil {
		s.coordinatorActivator.ActivateCoordinatorRun(activationCtx, result.Coordinator)
	}
	if s.workerRunActivator != nil {
		for idx := range result.Workers {
			s.workerRunActivator.ActivateWorkerRun(activationCtx, &result.Workers[idx])
		}
	}
	return result, nil
}

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}
	return new(*value)
}
