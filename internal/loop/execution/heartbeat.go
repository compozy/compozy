package execution

import (
	"context"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/hooks"
)

const (
	DefaultLeaseDuration = 5 * time.Minute
	MaxLeaseDuration     = 24 * time.Hour
	observationTimeout   = 30 * time.Second
)

// Usage captures monotonic token usage and lease renewal duration on a heartbeat.
type Usage struct {
	TokensUsed    int64
	LeaseDuration time.Duration
}

// HeartbeatMutation records one verified lease extension and optional monotonic usage bump.
type HeartbeatMutation struct {
	previous    Lease
	claimToken  string
	at          time.Time
	leaseUntil  time.Time
	tokensUsed  int64
	recordUsage bool
}

func (m HeartbeatMutation) Previous() Lease       { return m.previous }
func (m HeartbeatMutation) ClaimToken() string    { return m.claimToken }
func (m HeartbeatMutation) At() time.Time         { return m.at }
func (m HeartbeatMutation) LeaseUntil() time.Time { return m.leaseUntil }
func (m HeartbeatMutation) TokensUsed() int64     { return m.tokensUsed }
func (m HeartbeatMutation) HasUsage() bool        { return m.recordUsage }

// HookDispatcher dispatches all 9 post-commit and pre-claim Loop execution hooks.
type HookDispatcher interface {
	DispatchLoopExecutionEnqueued(
		context.Context,
		hooks.LoopExecutionEnqueuedPayload,
	) (hooks.LoopExecutionEnqueuedPayload, error)
	DispatchLoopExecutionPreClaim(
		context.Context,
		hooks.LoopExecutionPreClaimPayload,
	) (hooks.LoopExecutionPreClaimPayload, error)
	DispatchLoopExecutionClaimed(
		context.Context,
		hooks.LoopExecutionClaimedPayload,
	) (hooks.LoopExecutionClaimedPayload, error)
	DispatchLoopExecutionLeaseExtended(
		context.Context,
		hooks.LoopExecutionLeaseExtendedPayload,
	) (hooks.LoopExecutionLeaseExtendedPayload, error)
	DispatchLoopExecutionLeaseExpired(
		context.Context,
		hooks.LoopExecutionLeaseExpiredPayload,
	) (hooks.LoopExecutionLeaseExpiredPayload, error)
	DispatchLoopExecutionLeaseRecovered(
		context.Context,
		hooks.LoopExecutionLeaseRecoveredPayload,
	) (hooks.LoopExecutionLeaseRecoveredPayload, error)
	DispatchLoopExecutionReleased(
		context.Context,
		hooks.LoopExecutionReleasedPayload,
	) (hooks.LoopExecutionReleasedPayload, error)
	DispatchLoopExecutionCompleted(
		context.Context,
		hooks.LoopExecutionTerminalPayload,
	) (hooks.LoopExecutionTerminalPayload, error)
	DispatchLoopExecutionFailed(
		context.Context,
		hooks.LoopExecutionTerminalPayload,
	) (hooks.LoopExecutionTerminalPayload, error)
}

var _ HookDispatcher = (*hooks.Hooks)(nil)

// Heartbeat extends an active fenced lease and dispatches loop.execution.lease_extended post-commit.
func (s *Service) Heartbeat(ctx context.Context, fence Fence, usage Usage) (Lease, error) {
	fence, err := fence.Normalize()
	if err != nil {
		return Lease{}, err
	}
	if usage.LeaseDuration == 0 {
		usage.LeaseDuration = DefaultLeaseDuration
	}
	if usage.TokensUsed < 0 || usage.LeaseDuration < 0 || usage.LeaseDuration > MaxLeaseDuration {
		return Lease{}, fmt.Errorf("%w: heartbeat requires nonnegative usage and a lease of at most 24 hours", ErrValidation)
	}
	var mutation HeartbeatMutation
	err = s.store.WithExecutionMutation(ctx, "heartbeat execution", func(store mutationStore) error {
		current, readErr := store.ReadExecutionLease(ctx, fence.Key)
		if readErr != nil {
			return readErr
		}
		now := s.now().UTC()
		if fenceErr := current.requireFence(fence, now); fenceErr != nil {
			return fenceErr
		}
		mutation = HeartbeatMutation{
			previous:    current,
			claimToken:  fence.ClaimToken,
			at:          now,
			leaseUntil:  now.Add(usage.LeaseDuration),
			tokensUsed:  max(current.TokensUsed, usage.TokensUsed),
			recordUsage: usage.TokensUsed > 0,
		}
		return store.HeartbeatExecution(ctx, mutation)
	})
	if err != nil {
		return Lease{}, err
	}
	renewed := mutation.previous
	renewed.HeartbeatAt = mutation.at
	renewed.LeaseUntil = mutation.leaseUntil
	renewed.TokensUsed = mutation.tokensUsed
	s.publishHeartbeat(ctx, mutation)
	return renewed, nil
}

func (s *Service) publishHeartbeat(ctx context.Context, mutation HeartbeatMutation) {
	if s.hooks == nil {
		return
	}
	owner := mutation.previous
	payload := hooks.LoopExecutionLeaseExtendedPayload{
		PayloadBase: hooks.PayloadBase{
			Event:     hooks.HookLoopExecutionLeaseExtended,
			Timestamp: mutation.at,
		},
		ProfileID:   owner.ReadScope.ProfileID,
		WorkspaceID: owner.WorkspaceID,
		ExecutionID: owner.ExecutionID,
		LoopRunID:   owner.RunID,
		LoopName:    owner.LoopName,
		NodeID:      owner.NodeID,
		Kind:        string(owner.Kind),
		Attempt:     owner.Attempt,
		SessionID:   owner.SessionID,
		AgentName:   owner.AgentName,
		Status:      string(owner.Status),
		LeaseUntil:  mutation.leaseUntil,
		TokensUsed:  mutation.tokensUsed,
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observationTimeout)
	defer cancel()
	if _, err := s.hooks.DispatchLoopExecutionLeaseExtended(hookCtx, payload); err != nil {
		s.logger.WarnContext(hookCtx, "execution: lease hook failed", "hook_event", payload.Event,
			"execution_id", owner.ExecutionID, "loop_run_id", owner.RunID,
			"workspace_id", owner.WorkspaceID, "profile_id", owner.ReadScope.ProfileID, "error", err)
	}
}
