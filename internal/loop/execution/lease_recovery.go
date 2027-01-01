package execution

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
)

const (
	// LeaseRecoveryExhaustedReason identifies an execution whose shared attempt + recovery budget is spent.
	LeaseRecoveryExhaustedReason = "lease_recovery_exhausted"
	maxRecoveryReasonBytes       = 4 * 1024
)

// ExpiredLeaseRecovery requests deterministic recovery of stale Loop execution leases.
type ExpiredLeaseRecovery struct {
	deferredLeases map[string]string
	Now            time.Time
	Reason         string
	Limit          int
	Actor          actor.Context
}

// DeferLeaseRecovery keeps an interrupted attempt pending for this daemon only.
// Boot registers these leases before activation. Maintenance reads the immutable set.
func (s *Service) DeferLeaseRecovery(exec *Execution) {
	if s.deferredLeases == nil {
		s.deferredLeases = make(map[string]string)
	}
	s.deferredLeases[exec.ID] = exec.ClaimTokenHash
}

// LeaseRecoveryDeferred excludes only the original lease, never a subsequent claim.
func (s *Service) LeaseRecoveryDeferred(exec *Execution) bool {
	return leaseDeferred(s.deferredLeases, exec)
}

func (r ExpiredLeaseRecovery) Deferred(exec *Execution) bool {
	return leaseDeferred(r.deferredLeases, exec)
}

func leaseDeferred(leases map[string]string, exec *Execution) bool {
	hash, found := leases[exec.ID]
	return found && hash == exec.ClaimTokenHash
}

func (r ExpiredLeaseRecovery) Normalize(defaultNow time.Time) (ExpiredLeaseRecovery, error) {
	if r.Now.IsZero() {
		r.Now = defaultNow
	}
	r.Now = r.Now.UTC()
	r.Reason = actor.RedactClaimTokens(strings.TrimSpace(r.Reason))
	if r.Now.IsZero() {
		return ExpiredLeaseRecovery{}, fmt.Errorf("%w: expired lease recovery time is required", ErrValidation)
	}
	if r.Limit < 0 {
		return ExpiredLeaseRecovery{}, fmt.Errorf("%w: expired lease recovery limit must be nonnegative", ErrValidation)
	}
	if len(r.Reason) > maxRecoveryReasonBytes {
		return ExpiredLeaseRecovery{}, fmt.Errorf("%w: expired lease recovery reason exceeds limit", ErrPayloadTooLarge)
	}
	return r, nil
}

// ExpiredLeaseRecoveryResult records one recovered execution lease and its previous owner state.
// Identity rules:
//   - Coordinator: same row requeued, fence/binding cleared, NO recovery_count increment.
//   - Worker / GoalSegment: same row requeued, fence/binding cleared, recovery_count + 1
//     while attempt + recovery_count < max_attempts; otherwise Exhausted=true -> needs_attention.
type ExpiredLeaseRecoveryResult struct {
	Execution              Execution
	PreviousStatus         Status
	PreviousSessionID      string
	PreviousLeaseUntil     time.Time
	PreviousClaimTokenHash string
	Reason                 string
	Exhausted              bool
}

// BootRecoveryAction identifies one boot-time non-terminal execution recovery transition.
type BootRecoveryAction string

const (
	BootRecoveryRequeue     BootRecoveryAction = "requeue"
	BootRecoveryMarkRunning BootRecoveryAction = "mark_running"
	BootRecoveryFail        BootRecoveryAction = "fail"
)

func (a BootRecoveryAction) Valid() bool {
	switch a {
	case BootRecoveryRequeue, BootRecoveryMarkRunning, BootRecoveryFail:
		return true
	default:
		return false
	}
}

// BootRecoveryRequest describes daemon-observed recovery of one active execution after restart.
type BootRecoveryRequest struct {
	Key            Key
	Action         BootRecoveryAction
	Reason         string
	SessionState   string
	Classification string
	Detail         string
	StopRequired   bool
}

func (r BootRecoveryRequest) Normalize() (BootRecoveryRequest, error) {
	key, err := r.Key.Normalize()
	if err != nil {
		return BootRecoveryRequest{}, err
	}
	if key.ReadScope.AllProfiles {
		return BootRecoveryRequest{}, fmt.Errorf("%w: boot recovery requires one profile", ErrValidation)
	}
	r.Key = key
	if !r.Action.Valid() {
		return BootRecoveryRequest{}, fmt.Errorf("%w: invalid boot recovery action %q", ErrValidation, r.Action)
	}
	r.Reason = actor.RedactClaimTokens(strings.TrimSpace(r.Reason))
	r.SessionState = actor.RedactClaimTokens(strings.TrimSpace(r.SessionState))
	r.Classification = actor.RedactClaimTokens(strings.TrimSpace(r.Classification))
	r.Detail = actor.RedactClaimTokens(strings.TrimSpace(r.Detail))
	if r.Reason == "" {
		return BootRecoveryRequest{}, fmt.Errorf("%w: boot recovery reason is required", ErrValidation)
	}
	if len(r.Reason) > maxRecoveryReasonBytes ||
		len(r.SessionState) > actor.MaxReferenceBytes ||
		len(r.Classification) > actor.MaxReferenceBytes ||
		len(r.Detail) > maxRecoveryReasonBytes {
		return BootRecoveryRequest{}, ErrPayloadTooLarge
	}
	return r, nil
}

// BootRecoveryMutation carries a validated non-terminal boot recovery into the store writer tx.
type BootRecoveryMutation struct {
	previous  Lease
	action    BootRecoveryAction
	startedAt time.Time
	at        time.Time
	reason    string
}

func (m BootRecoveryMutation) Previous() Lease            { return m.previous }
func (m BootRecoveryMutation) Action() BootRecoveryAction { return m.action }
func (m BootRecoveryMutation) StartedAt() time.Time       { return m.startedAt }
func (m BootRecoveryMutation) At() time.Time              { return m.at }
func (m BootRecoveryMutation) Reason() string             { return m.reason }

// RecoverExpired requeues or exhausts stale leases and emits loop.execution.lease_expired and
// loop.execution.lease_recovered hooks post-commit.
func (s *Service) RecoverExpired(
	ctx context.Context,
	request ExpiredLeaseRecovery,
	principal actor.Context,
) ([]ExpiredLeaseRecoveryResult, error) {
	if err := requireSettlementAuthority(principal); err != nil {
		return nil, err
	}
	normalized, err := request.Normalize(s.now().UTC())
	if err != nil {
		return nil, err
	}
	normalized.Actor = principal
	normalized.deferredLeases = s.deferredLeases
	results, err := s.store.RecoverExpiredExecutions(ctx, normalized)
	if err != nil {
		return nil, err
	}
	for idx := range results {
		result := &results[idx]
		s.publishLeaseExpired(ctx, result, principal, normalized.Now)
		if !result.Exhausted {
			s.publishLeaseRecoveredFromExpiration(ctx, result, principal, normalized.Now)
		}
	}
	return results, nil
}

// RecoverOnBoot applies requeue or mark_running boot recovery for a non-terminal execution
// and emits loop.execution.lease_recovered post-commit.
// Failure recovery with optional session stop uses ExecuteTerminalCommand.
func (s *Service) RecoverOnBoot(
	ctx context.Context,
	request BootRecoveryRequest,
	principal actor.Context,
) (*Execution, error) {
	if err := requireSettlementAuthority(principal); err != nil {
		return nil, err
	}
	normalized, err := request.Normalize()
	if err != nil {
		return nil, err
	}
	if normalized.Action == BootRecoveryFail {
		return nil, fmt.Errorf(
			"%w: boot failure recovery must execute through a durable terminal command",
			ErrValidation,
		)
	}
	var (
		previous  Lease
		recovered Execution
		at        = s.now().UTC()
	)
	err = s.store.WithExecutionMutation(ctx, "recover execution on boot", func(store mutationStore) error {
		current, readErr := store.ReadExecutionLease(ctx, normalized.Key)
		if readErr != nil {
			return readErr
		}
		previous = current
		rec, recErr := s.applyBootRecoveryMutation(ctx, store, current, normalized, at)
		recovered = rec
		return recErr
	})
	if err != nil {
		return nil, err
	}
	if previous.Status != StatusRunning || normalized.Action != BootRecoveryMarkRunning {
		s.publishLeaseRecovered(ctx, &recovered, previous.Status, previous.SessionID, previous.LeaseUntil,
			string(normalized.Action), normalized.Reason, at, principal)
	}
	return &recovered, nil
}

func (s *Service) applyBootRecoveryMutation(
	ctx context.Context,
	store mutationStore,
	current Lease,
	normalized BootRecoveryRequest,
	at time.Time,
) (Execution, error) {
	switch normalized.Action {
	case BootRecoveryRequeue:
		canRequeue := current.Status == StatusClaimed ||
			(current.Kind.Normalize() == KindGoalSegment &&
				(current.Status == StatusStarting || current.Status == StatusRunning))
		if !canRequeue {
			return Execution{}, fmt.Errorf(
				"%w: execution %q cannot requeue from %q",
				ErrInvalidStatusTransition,
				current.ExecutionID,
				current.Status,
			)
		}
		return store.RecoverExecutionOnBoot(ctx, BootRecoveryMutation{
			previous: current,
			action:   BootRecoveryRequeue,
			at:       at,
			reason:   normalized.Reason,
		})
	case BootRecoveryMarkRunning:
		switch current.Status {
		case StatusClaimed, StatusStarting:
		case StatusRunning:
			return s.store.GetExecution(ctx, current.ExecutionID)
		default:
			return Execution{}, fmt.Errorf(
				"%w: execution %q cannot mark running from %q",
				ErrInvalidStatusTransition,
				current.ExecutionID,
				current.Status,
			)
		}
		if strings.TrimSpace(current.SessionID) == "" {
			return Execution{}, fmt.Errorf(
				"%w: execution %q cannot recover to running without a session binding",
				ErrInvalidStatusTransition,
				current.ExecutionID,
			)
		}
		return store.RecoverExecutionOnBoot(ctx, BootRecoveryMutation{
			previous:  current,
			action:    BootRecoveryMarkRunning,
			startedAt: at,
			at:        at,
			reason:    normalized.Reason,
		})
	default:
		return Execution{}, fmt.Errorf("%w: unsupported boot recovery action %q", ErrValidation, normalized.Action)
	}
}

func (s *Service) publishLeaseExpired(
	ctx context.Context,
	result *ExpiredLeaseRecoveryResult,
	principal actor.Context,
	at time.Time,
) {
	if s.hooks == nil || result == nil {
		return
	}
	lease := result.Execution.Lease()
	payload := hooks.LoopExecutionLeaseExpiredPayload{
		Event:                     hooks.HookLoopExecutionLeaseExpired,
		Timestamp:                 at,
		LoopExecutionClaimContext: claimHookContext(lease, principal),
		Status:                    string(result.Execution.Status),
		PreviousStatus:            string(result.PreviousStatus),
		PreviousSessionID:         strings.TrimSpace(result.PreviousSessionID),
		PreviousLeaseUntil:        result.PreviousLeaseUntil,
		ExpiredAt:                 at,
		RecoveryCount:             result.Execution.RecoveryCount,
		Reason:                    strings.TrimSpace(result.Reason),
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observationTimeout)
	defer cancel()
	if _, err := s.hooks.DispatchLoopExecutionLeaseExpired(hookCtx, payload); err != nil {
		s.logger.WarnContext(hookCtx, "execution: lease expired hook failed", "hook_event", payload.Event,
			"execution_id", result.Execution.ID, "loop_run_id", result.Execution.LoopRunID, "error", err)
	}
}

func (s *Service) publishLeaseRecoveredFromExpiration(
	ctx context.Context,
	result *ExpiredLeaseRecoveryResult,
	principal actor.Context,
	at time.Time,
) {
	if result == nil {
		return
	}
	s.publishLeaseRecovered(
		ctx,
		&result.Execution,
		result.PreviousStatus,
		result.PreviousSessionID,
		result.PreviousLeaseUntil,
		string(BootRecoveryRequeue),
		strings.TrimSpace(result.Reason),
		at,
		principal,
	)
}

func (s *Service) publishLeaseRecovered(
	ctx context.Context,
	exec *Execution,
	previousStatus Status,
	previousSessionID string,
	previousLeaseUntil time.Time,
	action string,
	reason string,
	at time.Time,
	principal actor.Context,
) {
	if s.hooks == nil || exec == nil {
		return
	}
	lease := exec.Lease()
	payload := hooks.LoopExecutionLeaseRecoveredPayload{
		Event:                     hooks.HookLoopExecutionLeaseRecovered,
		Timestamp:                 at,
		LoopExecutionClaimContext: claimHookContext(lease, principal),
		Status:                    string(exec.Status),
		PreviousStatus:            string(previousStatus),
		PreviousSessionID:         strings.TrimSpace(previousSessionID),
		PreviousLeaseUntil:        previousLeaseUntil,
		RecoveredAt:               at,
		RecoveryAction:            strings.TrimSpace(action),
		RecoveryReason:            strings.TrimSpace(reason),
		RecoveryCount:             exec.RecoveryCount,
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observationTimeout)
	defer cancel()
	if _, err := s.hooks.DispatchLoopExecutionLeaseRecovered(hookCtx, payload); err != nil {
		s.logger.WarnContext(hookCtx, "execution: lease recovered hook failed", "hook_event", payload.Event,
			"execution_id", exec.ID, "loop_run_id", exec.LoopRunID, "error", err)
	}
}
