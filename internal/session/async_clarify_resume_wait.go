package session

import (
	"context"
	"errors"
	"time"
)

// asyncResumeSlotPoll is the fallback polling interval used only when a
// session owns the slot without a completion channel.
const asyncResumeSlotPoll = 20 * time.Millisecond

// asyncResumeAdmissionRetry is the short yield used when no setup counter is
// held but the slot is briefly busy; asyncResumeAdmissionSafety bounds a single
// event wait so state is re-evaluated periodically without giving up.
const (
	asyncResumeAdmissionRetry  = 20 * time.Millisecond
	asyncResumeAdmissionSafety = time.Second
)

// waitForCompetingAdmission blocks until the session's exclusive setup counter
// reaches zero (the competing claim finished setup and either published its sink
// or rolled back). When no setup is held it yields briefly so the competing
// claim can publish; a safety tick re-evaluates state without giving up.
func waitForCompetingAdmission(ctx context.Context, sess *Session) error {
	sess.mu.RLock()
	count := sess.promptSetupCount
	done := sess.promptSetupDone
	sess.mu.RUnlock()
	if count == 0 || done == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(asyncResumeAdmissionRetry):
			return nil
		}
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(asyncResumeAdmissionSafety):
		return nil
	}
}

// waitForAsyncResumeSlot waits for the originating prompt turn to release the
// session turn ownership. The ACP process slot is checked implicitly by
// BeginExternalTurn, which rejects a second active sink; the session ownership
// is the authoritative admission gate for beginExclusivePromptSetupForRequest.
//
// The wait is event-driven on currentPromptDone, which clearPromptState closes
// only after the terminal turn.end hooks have run and CurrentTurnID is cleared.
// A fixed short deadline here could give up while a legitimate synchronous
// turn.end hook is still finalizing; the elicitation handler would still send
// Accept, so the adapter's steered turn would then have no sink and its events
// would be dropped (#2220 review). Caller cancellation is the escape hatch.
//
// starter is re-probed after the atomic slot snapshot: a queued turn B can claim
// the slot and publish a live steerable sink in the gap between the caller's
// top-level probe and this snapshot. Waiting on B's channel would withhold
// Accept for B's whole turn, so such a sink yields errAsyncResumeLiveTurn back
// to the admission probe instead (#2220 round-9 Major).
func waitForAsyncResumeSlot(ctx context.Context, sess *Session, onWait func(), starter externalTurnStarter) error {
	if sess == nil {
		return errors.New("session: session is required")
	}
	if ctx == nil {
		return errors.New("session: context is required")
	}
	// Snapshot the turn id and its completion channel as one pair so a
	// clear-and-reclaim (A clears, B claims) interleaved between two separate
	// lock reads cannot make us wait on B's channel instead of A's (#2220
	// review Major).
	turnID, done := sess.currentTurnSlotSnapshot()
	if turnID == "" {
		return nil
	}
	// B may have claimed the slot and published a live sink before the snapshot.
	// It is a valid steer target; do not block on its completion channel.
	if asyncLiveTurnID(starter) != "" {
		return errAsyncResumeLiveTurn
	}
	if done != nil {
		if onWait != nil {
			onWait()
		}
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// Defensive fallback for an ownership record without a completion channel.
	// Poll until the captured turn releases ownership (cleared or replaced by a
	// newer claim); the caller's admission loop then re-probes and contends.
	ticker := time.NewTicker(asyncResumeSlotPoll)
	defer ticker.Stop()
	if onWait != nil {
		onWait()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if sess.CurrentTurnID() != turnID {
				return nil
			}
		}
	}
}
