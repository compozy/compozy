package journal

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	retryBlockAttempt = 3
	retryMinInterval  = 50 * time.Millisecond
	// A busy store recovers in moments. Any other failure, such as a full disk or a damaged database,
	// lasts until somebody repairs it.
	retryBusyMaxInterval   = 400 * time.Millisecond
	retryRepairMaxInterval = 30 * time.Second
	failureLogInterval     = time.Minute

	failureTransient         = "transient"
	failurePermanent         = "permanent"
	failureIdentityCollision = "identity_collision"
)

// recordUntilDurable retries one row until the store has it. It never drops the row. It reports false
// when the lane context ends first.
func (l *terminalLane) recordUntilDurable(ctx context.Context, command pendingCommand) bool {
	var failureLog recordFailureLog
	for attempt := 1; ; attempt++ {
		attemptCtx, cancelAttempt := context.WithTimeout(ctx, laneCleanupTimeout)
		err := l.service.Record(attemptCtx, l.info.WS, command.row)
		cancelAttempt()
		if err == nil {
			l.completeRow()
			command.result <- nil
			return true
		}
		if ctx.Err() != nil {
			l.failAll(command, err, context.Cause(ctx))
			return false
		}
		l.service.writeFailures.Add(1)
		kind := recordFailureKind(err)
		if failureLog.due(kind, l.service.now()) {
			l.service.logger.Warn("terminal journal: append failure; retaining row",
				"workspace_id", l.info.WS, "terminal_id", l.info.ID,
				"command_id", command.row.ID, "attempt", attempt, "kind", kind, "error", err,
			)
		}
		if attempt >= retryBlockAttempt {
			l.setAuditBlocked()
		}
		if !l.waitForRetry(ctx, recordRetryDelay(attempt, kind)) {
			l.failAll(command, err, context.Cause(ctx))
			return false
		}
	}
}

// waitForRetry ends early for a new row or a close, because both make a recovered store worth a try.
func (l *terminalLane) waitForRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-l.wake:
		return true
	case <-ctx.Done():
		return false
	}
}

func recordFailureKind(err error) string {
	switch {
	case store.IsSQLiteBusy(err) || errors.Is(err, context.DeadlineExceeded):
		return failureTransient
	case store.IsSQLiteIdentityConstraint(err):
		return failureIdentityCollision
	default:
		return failurePermanent
	}
}

func recordRetryDelay(attempt int, kind string) time.Duration {
	limit := retryRepairMaxInterval
	if kind == failureTransient {
		limit = retryBusyMaxInterval
	}
	delay := retryMinInterval
	for step := 1; step < attempt && delay < limit; step++ {
		delay *= 2
	}
	return min(delay, limit)
}

// recordFailureLog keeps a long outage readable. It reports the first failure, each change of the
// failure kind, and then one line for each interval.
type recordFailureLog struct {
	kind     string
	loggedAt time.Time
}

func (f *recordFailureLog) due(kind string, now time.Time) bool {
	if kind == f.kind && now.Sub(f.loggedAt) < failureLogInterval {
		return false
	}
	f.kind, f.loggedAt = kind, now
	return true
}
