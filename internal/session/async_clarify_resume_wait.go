package session

import (
	"context"
	"errors"
	"time"
)

// AwaitAsyncResume lets a terminal request wait for its specific Codex run.
// Lookup never starts an inactive session and the wait holds no manager lock.
func (m *Manager) AwaitAsyncResume(ctx context.Context, sessionID, originRun string) (string, int64, bool) {
	sess, err := m.lookup(sessionID)
	if err != nil {
		return "", 0, false
	}
	proc := sess.nativeACPProcess()
	if proc == nil {
		return "", 0, false
	}
	return proc.AwaitAsyncResume(ctx, originRun)
}

// asyncResumeSlotPoll is the re-evaluation interval while a slot is busy. It
// is the only wake source for the narrow window in which a competitor has
// claimed the session slot but has not yet published its ACP sink; the sink
// probe is polled at this cadence. Event channels below still wake immediately
// for setup completion and turn teardown.
const asyncResumeSlotPoll = 20 * time.Millisecond

// waitForAsyncResumeSlot blocks until the busy session slot produces one
// state-change signal worth re-evaluating: the competitor's setup completes,
// the captured turn's completion channel closes (teardown finished), or the
// poll tick fires (sink publication / a busy flag with no turn channel). It is
// single-shot: the caller's admission loop re-probes the ACP sink and retries
// the atomic claim, which is the only place that decides steer-vs-attach.
//
// The snapshot is taken under one lock so the turn id and its channel are a
// consistent pair. A competitor that replaces the captured turn cannot make
// this wait block on the competitor's channel: the captured channel closes when
// its owner clears, and the poll tick re-checks state.
//
// The ACP sink is re-probed at snapshot time; a live steerable sink yields
// errAsyncResumeLiveTurn immediately. Caller cancellation is the escape hatch;
// there is deliberately no fixed deadline, because a synchronous turn.end
// hook may legitimately hold the slot longer than any short timeout and the
// elicitation answer is already accepted regardless of this handler (#2220).
func waitForAsyncResumeSlot(
	ctx context.Context,
	sess *Session,
	onWait func(),
	starter externalTurnStarter,
	answerText string,
) error {
	if sess == nil {
		return errors.New("session: session is required")
	}
	if ctx == nil {
		return errors.New("session: context is required")
	}

	done, setupCount, setupDone := sess.asyncSlotSnapshot()
	if watchAsyncResume(starter, answerText) {
		return errAsyncResumeLiveTurn
	}
	if onWait != nil {
		onWait()
	}

	ticker := time.NewTicker(asyncResumeSlotPoll)
	defer ticker.Stop()

	// Only arm the setup channel while a setup is genuinely held. Once setup
	// finishes the channel is closed but retained, so selecting it at count 0
	// would be an immediate (and pointless) wake; the poll covers that state.
	var setupCh <-chan struct{}
	if setupCount > 0 {
		setupCh = setupDone
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-setupCh:
		// Competitor finished setup; its sink may now be published.
		return nil
	case <-done:
		// The captured turn's teardown closed its identity-specific channel.
		return nil
	case <-ticker.C:
		// Re-probe for a sink publication or re-attempt the claim.
		return nil
	}
}
