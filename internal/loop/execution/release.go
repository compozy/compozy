package execution

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
)

const maxReleaseReasonBytes = 4 * 1024

// SessionRelease identifies a structural daemon cleanup releasing all leases bound to one session.
type SessionRelease struct {
	ReadScope   actor.ReadScope
	WorkspaceID string
	SessionID   string
	Reason      string
}

func (r SessionRelease) Normalize() (SessionRelease, error) {
	scope, err := (Scope{ReadScope: r.ReadScope, WorkspaceID: r.WorkspaceID}).Normalize()
	if err != nil {
		return SessionRelease{}, err
	}
	if scope.ReadScope.AllProfiles {
		return SessionRelease{}, fmt.Errorf("%w: session release requires one profile", ErrValidation)
	}
	r.ReadScope, r.WorkspaceID = scope.ReadScope, scope.WorkspaceID
	r.SessionID = strings.TrimSpace(r.SessionID)
	r.Reason = actor.RedactClaimTokens(strings.TrimSpace(r.Reason))
	if r.SessionID == "" {
		return SessionRelease{}, fmt.Errorf("%w: session id is required", ErrValidation)
	}
	if len(r.SessionID) > actor.MaxReferenceBytes || len(r.Reason) > maxReleaseReasonBytes {
		return SessionRelease{}, fmt.Errorf(
			"%w: session release exceeds the reference or reason limit",
			ErrPayloadTooLarge,
		)
	}
	return r, nil
}

// ReleaseMutation clears lease ownership and returns the execution row to queued.
type ReleaseMutation struct {
	previous Lease
	reason   string
	at       time.Time
}

func (m ReleaseMutation) Previous() Lease { return m.previous }
func (m ReleaseMutation) Reason() string  { return m.reason }
func (m ReleaseMutation) At() time.Time   { return m.at }

// Release releases one token-fenced lease back to queued and dispatches loop.execution.released.
func (s *Service) Release(
	ctx context.Context,
	fence Fence,
	reason string,
	principal actor.Context,
) (Lease, error) {
	fence, err := fence.Normalize()
	if err != nil {
		return Lease{}, err
	}
	if err := requireSettlementAuthority(principal); err != nil {
		return Lease{}, err
	}
	reason = actor.RedactClaimTokens(strings.TrimSpace(reason))
	if len(reason) > maxReleaseReasonBytes {
		return Lease{}, fmt.Errorf("%w: release reason exceeds limit", ErrPayloadTooLarge)
	}
	var previous Lease
	at := s.now().UTC()
	err = s.store.WithExecutionMutation(ctx, "release execution lease", func(store mutationStore) error {
		current, readErr := store.ReadExecutionLease(ctx, fence.Key)
		if readErr != nil {
			return readErr
		}
		if fenceErr := current.requireFence(fence, at); fenceErr != nil {
			return fenceErr
		}
		if actorErr := current.requireSettlementActor(principal.Actor); actorErr != nil {
			return actorErr
		}
		previous = current
		return store.ReleaseExecution(ctx, ReleaseMutation{previous: current, reason: reason, at: at})
	})
	if err != nil {
		return Lease{}, err
	}
	s.publishReleased(ctx, previous, reason, at, principal)
	released := previous
	released.Status = StatusQueued
	released.SessionID = ""
	released.ClaimTokenHash = ""
	released.ClaimedBy = actor.Ref{}
	released.LeaseUntil = time.Time{}
	return released, nil
}

// ReleaseSession uses persisted session ownership instead of a raw claim token for daemon cleanup.
func (s *Service) ReleaseSession(
	ctx context.Context,
	release SessionRelease,
	principal actor.Context,
) ([]Key, error) {
	if err := requireSettlementAuthority(principal); err != nil {
		return nil, err
	}
	release, err := release.Normalize()
	if err != nil {
		return nil, err
	}
	var previous []Lease
	at := s.now().UTC()
	err = s.store.WithExecutionMutation(ctx, "release session execution leases", func(store mutationStore) error {
		var readErr error
		previous, readErr = store.ListSessionExecutionLeases(ctx, release)
		if readErr != nil {
			return readErr
		}
		for _, lease := range previous {
			if err := store.ReleaseExecution(ctx, ReleaseMutation{
				previous: lease,
				reason:   release.Reason,
				at:       at,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	keys := make([]Key, 0, len(previous))
	for _, lease := range previous {
		keys = append(keys, lease.Key)
		s.publishReleased(ctx, lease, release.Reason, at, principal)
	}
	return keys, nil
}

func (s *Service) publishReleased(
	ctx context.Context,
	previous Lease,
	reason string,
	at time.Time,
	principal actor.Context,
) {
	if s.hooks == nil {
		return
	}
	payload := hooks.LoopExecutionReleasedPayload{
		PayloadBase: hooks.PayloadBase{
			Event:     hooks.HookLoopExecutionReleased,
			Timestamp: at,
		},
		LoopExecutionClaimContext: claimHookContext(previous, principal),
		Status:                    string(StatusQueued),
		PreviousStatus:            string(previous.Status),
		PreviousLeaseUntil:        previous.LeaseUntil,
		Reason:                    reason,
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observationTimeout)
	defer cancel()
	if _, err := s.hooks.DispatchLoopExecutionReleased(hookCtx, payload); err != nil {
		s.logger.WarnContext(hookCtx, "execution: release hook failed", "hook_event", payload.Event,
			"execution_id", previous.ExecutionID, "loop_run_id", previous.RunID,
			"workspace_id", previous.WorkspaceID, "profile_id", previous.ReadScope.ProfileID, "error", err)
	}
}
