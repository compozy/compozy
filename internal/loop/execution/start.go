package execution

import (
	"context"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

// StartMutation transitions a claimed execution through starting and running inside a fenced tx.
type StartMutation struct {
	previous Lease
	status   Status
	at       time.Time
}

func (m StartMutation) Previous() Lease { return m.previous }
func (m StartMutation) Status() Status  { return m.status }
func (m StartMutation) At() time.Time   { return m.at }

// StartCoordinator advances a claimed coordinator execution from claimed -> starting -> running.
func (s *Service) StartCoordinator(ctx context.Context, fence Fence, principal actor.Context) (Lease, error) {
	return s.startExecution(ctx, fence, principal, true)
}

// StartAction advances a claimed worker or Goal-segment execution from claimed -> starting -> running.
func (s *Service) StartAction(ctx context.Context, fence Fence, principal actor.Context) (Lease, error) {
	return s.startExecution(ctx, fence, principal, false)
}

func (s *Service) startExecution(
	ctx context.Context,
	fence Fence,
	principal actor.Context,
	coordinatorOnly bool,
) (Lease, error) {
	fence, err := fence.Normalize()
	if err != nil {
		return Lease{}, err
	}
	if err := requireSettlementAuthority(principal); err != nil {
		return Lease{}, err
	}
	lifecycle := context.WithoutCancel(ctx)
	var started Lease
	for _, status := range []Status{StatusStarting, StatusRunning} {
		err := s.store.WithExecutionMutation(lifecycle, "start execution", func(store mutationStore) error {
			current, err := store.ReadExecutionLease(lifecycle, fence.Key)
			if err != nil {
				return err
			}
			now := s.now().UTC()
			if err := current.requireFence(fence, now); err != nil {
				return err
			}
			if err := current.requireSettlementActor(principal.Actor); err != nil {
				return err
			}
			if coordinatorOnly && current.Kind != KindCoordinator {
				return fmt.Errorf("%w: coordinator execution is required", ErrValidation)
			}
			if !coordinatorOnly && !current.Kind.IsAction() {
				return fmt.Errorf("%w: action execution is required", ErrValidation)
			}
			if status == StatusStarting && current.Status != StatusClaimed ||
				status == StatusRunning && current.Status != StatusStarting {
				return ErrInvalidStatusTransition
			}
			if err := store.StartExecution(
				lifecycle,
				StartMutation{previous: current, status: status, at: now},
			); err != nil {
				return err
			}
			started = current
			started.Status = status
			return nil
		})
		if err != nil {
			return Lease{}, err
		}
	}
	return started, nil
}
