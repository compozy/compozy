package session

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// A terminal write can lose SQLite writer admission to a busy writer. Before the
// retry, a lost settlement left the delegation running with no child session and
// no error: nothing woke the parent and nothing ever finalized the row.
const (
	subagentFinalizeAttempts    = 5
	subagentFinalizeAttemptTime = defaultLifecycleTimeout
	subagentFinalizeBackoff     = 100 * time.Millisecond
	subagentFinalizeMaxDelay    = time.Second
	// subagentFinalizeBudget covers every attempt and its backoff, so a caller
	// context that expires mid-attempt cannot cancel the remaining retries.
	subagentFinalizeBudget = 30 * time.Second
)

// finalizeSubagentWithRetry settles a delegation, retrying only the failure mode
// where the store could not admit the write in time.
func (s *subagentService) finalizeSubagentWithRetry(
	ctx context.Context,
	in store.SubagentFinalize,
) (settled store.SessionSubagent, changed bool, err error) {
	err = s.retrySubagentWrite(ctx, func(ctx context.Context) error {
		var writeErr error
		settled, changed, writeErr = s.store.FinalizeSubagent(ctx, in)
		return writeErr
	})
	if changed && err == nil && settled.FilesJSON != "" {
		s.removeFiles(ctx, in.ID, false)
		s.retainLocalFiles(ctx, &settled)
	}
	return settled, changed, err
}

// markFirstPromptAdmitted records that the child owns the task. Without the mark the settlement of
// the child waits for a prompt that already ran, so a canceled caller must not cancel the write.
func (s *subagentService) markFirstPromptAdmitted(ctx context.Context, id string) error {
	return s.retrySubagentWrite(ctx, func(ctx context.Context) error {
		return s.store.MarkFirstPromptAdmitted(ctx, id)
	})
}

// retrySubagentWrite repeats a transition that the store could not admit in time. The attempts have
// their own budget, so they outlive a canceled or expired caller.
func (s *subagentService) retrySubagentWrite(ctx context.Context, write func(context.Context) error) error {
	retryCtx, cancelRetry := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancelRetry()
	delay := subagentFinalizeBackoff
	var lastErr error
	for attempt := range subagentFinalizeAttempts {
		if attempt > 0 {
			if !waitForSubagentFinalize(retryCtx, delay) {
				return errors.Join(lastErr, retryCtx.Err())
			}
			delay = min(2*delay, subagentFinalizeMaxDelay)
		}
		attemptCtx, cancel := context.WithTimeout(retryCtx, subagentFinalizeAttemptTime)
		err := write(attemptCtx)
		cancel()
		if err == nil || !isSubagentWriteRetryable(err) {
			return err
		}
		lastErr = err
	}
	return lastErr
}

// isSubagentWriteRetryable reports whether the write failed because admission
// timed out, rather than because the row or the request is invalid.
func isSubagentWriteRetryable(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || store.IsSQLiteBusy(err)
}

func waitForSubagentFinalize(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
