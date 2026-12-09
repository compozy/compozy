package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

// Completion captures a token-fenced successful execution settlement.
type Completion struct {
	Result         json.RawMessage
	ControlPending bool
	TokensUsed     int64
	At             time.Time
}

// Failure captures a token-fenced failed execution settlement.
type Failure struct {
	Error      string
	Metadata   json.RawMessage
	TokensUsed int64
	At         time.Time
}

// TerminalState reports the settled terminal execution identity and status.
type TerminalState struct {
	ExecutionID string
	Status      Status
}

// TerminalMutation carries verified settlement state into the single SQLite writer tx.
// Store implementations preserve:
// - late large results stay bounded on the original execution without mutating a newer cell;
// - late and pending-control tokens still count toward Loop totals;
// - execution.completed / execution.failed events append in the same tx for worker/goal_segment only.
type TerminalMutation struct {
	previous       Lease
	status         Status
	result         json.RawMessage
	controlPending bool
	failure        Failure
	tokensUsed     int64
	at             time.Time
	principal      actor.Context
}

func (m *TerminalMutation) Previous() Lease          { return m.previous }
func (m *TerminalMutation) Status() Status           { return m.status }
func (m *TerminalMutation) Result() json.RawMessage  { return m.result }
func (m *TerminalMutation) ControlPending() bool     { return m.controlPending }
func (m *TerminalMutation) Failure() Failure         { return m.failure }
func (m *TerminalMutation) TokensUsed() int64        { return m.tokensUsed }
func (m *TerminalMutation) At() time.Time            { return m.at }
func (m *TerminalMutation) Principal() actor.Context { return m.principal }

// Complete settles a fenced worker or Goal-segment execution as completed and dispatches
// loop.execution.completed post-commit.
func (s *Service) Complete(
	ctx context.Context, fence Fence, completion Completion, principal actor.Context,
) (*TerminalState, error) {
	completion, err := completion.normalize(s.maxResultBytes)
	if err != nil {
		return nil, err
	}
	return s.settle(ctx, fence, &TerminalMutation{
		status:         StatusCompleted,
		result:         completion.Result,
		controlPending: completion.ControlPending,
		tokensUsed:     completion.TokensUsed,
		at:             completion.At,
		principal:      principal,
	})
}

// Fail settles a fenced worker, Goal-segment, or coordinator execution as failed and dispatches
// loop.execution.failed post-commit.
func (s *Service) Fail(
	ctx context.Context, fence Fence, failure Failure, principal actor.Context,
) (*TerminalState, error) {
	failure, err := failure.normalize()
	if err != nil {
		return nil, err
	}
	return s.settle(ctx, fence, &TerminalMutation{
		status:     StatusFailed,
		failure:    failure,
		tokensUsed: failure.TokensUsed,
		at:         failure.At,
		principal:  principal,
	})
}

func (s *Service) settle(
	ctx context.Context, fence Fence, mutation *TerminalMutation,
) (*TerminalState, error) {
	fence, err := fence.Normalize()
	if err != nil {
		return nil, err
	}
	if err := requireSettlementAuthority(mutation.principal); err != nil {
		return nil, err
	}
	if mutation.at.IsZero() {
		mutation.at = s.now().UTC()
	}
	err = s.store.WithExecutionMutation(ctx, "settle execution", func(store mutationStore) error {
		current, err := store.ReadExecutionLease(ctx, fence.Key)
		if err != nil {
			return err
		}
		if err := current.requireFence(fence, mutation.at); err != nil {
			return err
		}
		if err := current.requireSettlementActor(mutation.principal.Actor); err != nil {
			return err
		}
		if !current.Kind.IsAction() && (current.Kind != KindCoordinator || mutation.status != StatusFailed) {
			return fmt.Errorf("%w: coordinator completion requires a Loop advancement plan", ErrValidation)
		}
		mutation.previous = current
		mutation.tokensUsed = max(mutation.tokensUsed, current.TokensUsed)
		return store.SettleExecution(ctx, mutation)
	})
	if err != nil {
		return nil, err
	}
	state := &TerminalState{ExecutionID: fence.ExecutionID, Status: mutation.status}
	return state, s.publishTerminal(ctx, mutation)
}
