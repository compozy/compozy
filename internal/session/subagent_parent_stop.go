package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

var (
	// errDelegateQuotaWait marks a stopped child that keeps its quota wait after its parent stopped.
	errDelegateQuotaWait = errors.New("session: cancel the quota wait of a stopped delegate")
	// errDelegateInspection marks a delegate whose state could not be read.
	errDelegateInspection = errors.New("session: inspect delegate lineage")
)

// retireParentDelegate stops one delegate of a stopped parent. No sweep finds a stopped child, and its wait
// can open it again, so a failed read or a failed cancellation of that wait gets more attempts here.
func (s *subagentService) retireParentDelegate(
	ctx context.Context, row *store.SessionSubagent, current func() bool,
) error {
	delay := subagentFinalizeBackoff
	for attempt := 1; ; attempt++ {
		stopCtx, cancel := context.WithTimeout(ctx, s.stopBudget())
		err := s.stopParentDelegate(stopCtx, row)
		cancel()
		retryable := errors.Is(err, errDelegateQuotaWait) || errors.Is(err, errDelegateInspection)
		if !retryable || attempt == subagentFinalizeAttempts {
			return err
		}
		if !waitForSubagentFinalize(ctx, delay) {
			return errors.Join(err, ctx.Err())
		}
		delay = min(2*delay, subagentFinalizeMaxDelay)
		stands, standsErr := s.parentStopStands(ctx, row.ParentSessionID, current)
		if standsErr != nil {
			return errors.Join(err, standsErr)
		}
		if !stands {
			return nil
		}
	}
}

// parentStopStands reports whether the parent is still stopped. A resumed parent owns its children again.
func (s *subagentService) parentStopStands(ctx context.Context, parent string, current func() bool) (bool, error) {
	if current != nil {
		return current(), nil
	}
	snap, err := s.runtime.Snapshot(ctx, parent)
	if errors.Is(err, ErrSessionNotFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("session: read parent %q of a stopped delegate: %w", parent, err)
	}
	return snap.Info == nil || !liveState(snap.Info.State) || snap.Info.State == StateStopping, nil
}

// retireStoppedDelegate ends the waits of a stopped child. done is false when the child still needs a stop,
// because a resume is active or the child has no saved state.
func (s *subagentService) retireStoppedDelegate(
	ctx context.Context, row *store.SessionSubagent, info *Info, settled bool,
) (done bool, err error) {
	if err := s.cancelStoppedDelegateQuotaWaits(ctx, row, info, settled); err != nil {
		return false, err
	}
	id := *row.ChildSessionID
	if runtime, ok := s.runtime.(managerSubagentRuntime); ok && runtime.m.HasActiveResumeOrLive(id) {
		return false, nil
	}
	if settled {
		return true, s.OnParentStopped(ctx, id)
	}
	return info != nil, nil
}

// cancelStoppedDelegateQuotaWaits ends the waits of a stopped child that its parent still owns.
func (s *subagentService) cancelStoppedDelegateQuotaWaits(
	ctx context.Context, row *store.SessionSubagent, info *Info, settled bool,
) error {
	if info == nil {
		return nil
	}
	autoStops := info.Lineage != nil && info.Lineage.AutoStopOnParent &&
		info.Lineage.ParentSessionID == row.ParentSessionID
	if settled && !autoStops {
		return nil
	}
	runtime, ok := s.runtime.(managerSubagentRuntime)
	if !ok || runtime.m.preservesQuotaWaitsForStop(ctx, "", CauseUserRequested, "") {
		return nil
	}
	if err := runtime.m.CancelStoppedSessionQuotaWaits(ctx, *row.ChildSessionID); err != nil {
		return fmt.Errorf("%w: %w", errDelegateQuotaWait, err)
	}
	return nil
}
