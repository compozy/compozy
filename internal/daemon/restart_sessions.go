package daemon

import (
	"context"
	"fmt"
	"math"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type restartSessionManager interface {
	CaptureRestartInterruptions(context.Context, []*session.Info) error
	PrepareDaemonShutdown(context.Context, bool) error
	ResumeInterruptedSessions(context.Context, session.CheckpointResumeFilter) error
}

type sessionPromptStateReader interface {
	IsPrompting(string) bool
}

func recoverBootPendingStops(ctx context.Context, sessions SessionManager) error {
	if recoverer, ok := sessions.(sessionPendingStopRecoverer); ok {
		if err := recoverer.RecoverPendingStops(ctx); err != nil {
			return fmt.Errorf("daemon: recover pending session stops: %w", err)
		}
	}
	return nil
}

// captureBootRestartInterruptions records the interrupted turn of each session with a bounded worker
// pool, because each capture opens one session database. It ends before any later pass starts.
func captureBootRestartInterruptions(
	ctx context.Context, state *bootState, infos []*session.Info, report globaldb.MigrationProgressFunc,
) error {
	recoverer, ok := state.sessions.(restartSessionManager)
	if !ok {
		return nil
	}
	startedAt := time.Now()
	candidates := bootSessionsFor(infos, bootSessionCaptureCandidate)
	progress := startBootSessionProgress(report, globaldb.MigrationStageSessionRecovery, len(candidates))
	defer progress.finish()
	// A failed capture stops new jobs. The running jobs keep ctx and close their databases normally.
	group, failed := errgroup.WithContext(ctx)
	group.SetLimit(bootSessionWorkers)
	for _, info := range candidates {
		if failed.Err() != nil {
			break
		}
		group.Go(func() error {
			if err := recoverer.CaptureRestartInterruptions(ctx, []*session.Info{info}); err != nil {
				return fmt.Errorf("daemon: capture interrupted sessions: %w", err)
			}
			progress.advance(1)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("daemon: capture interrupted sessions canceled: %w", err)
	}
	state.logger.InfoContext(ctx, "daemon: boot restart capture complete",
		"inspected_sessions", len(candidates),
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	return nil
}

// WithCheckpointBootRetry sets the attempt limit and exponential backoff base.
// Nonpositive settings use the default of four attempts and a 50 ms base.
func WithCheckpointBootRetry(attempts int, baseDelay time.Duration) Option {
	return func(d *Daemon) {
		d.checkpointBootAttempts = attempts
		d.checkpointBootBaseDelay = baseDelay
	}
}

// Retry only when no checkout filter is available. Both recovery passes stay
// behind this step, including when sign-in defers the entire boot sequence.
func (d *Daemon) recoverBootCheckpointRewinds(ctx context.Context, state *bootState) *session.CheckpointResumeFilter {
	manager, ok := state.sessions.(interface {
		RecoverCheckpointRewinds(context.Context, func(string) bool) (*session.CheckpointResumeFilter, error)
	})
	if !ok {
		return session.NewCheckpointResumeFilter()
	}
	watermarks := state.sessionWatermarks
	attempts, delay := d.checkpointBootAttempts, d.checkpointBootBaseDelay
	if attempts <= 0 {
		attempts = 4
	}
	if delay <= 0 {
		delay = 50 * time.Millisecond
	}
	for attempt := range attempts {
		if attempt > 0 {
			delay = min(delay, time.Duration(math.MaxInt64/2)) * 2
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(delay):
			}
		}
		blocked, err := manager.RecoverCheckpointRewinds(ctx, watermarks.rewindClear)
		if err != nil {
			state.logger.ErrorContext(ctx, "session checkpoint recovery failed", "attempt", attempt+1, "error", err)
		}
		if blocked != nil {
			return blocked
		}
	}
	return nil
}

func resumeBootInterruptedSessions(
	ctx context.Context,
	sessions SessionManager,
	blocked session.CheckpointResumeFilter,
	watermarks *bootSessionWatermarks,
) error {
	if recoverer, ok := sessions.(restartSessionManager); ok {
		return recoverer.ResumeInterruptedSessions(ctx, blocked.WithSettledRestarts(watermarks.restartSettled))
	}
	return nil
}

// Recovery can submit provider prompts, so tools and transports must already be listening.
func recoverBootDelegatedSessions(ctx context.Context, state *bootState) error {
	if state.subagents != nil {
		if err := state.subagents.Recover(ctx); err != nil {
			return fmt.Errorf("daemon: recover subagents: %w", err)
		}
	}
	return nil
}

// daemonShutdownBeginner closes agent-runtime admission before the shutdown drains.
type daemonShutdownBeginner interface {
	BeginDaemonShutdown(restart bool)
}

// beginSessionShutdown tells the session manager that shutdown has begun. It is distinct from the
// operator drain, which only closes new-work admission and can be reopened.
func (d *Daemon) beginSessionShutdown(sessions SessionManager) {
	if beginner, ok := sessions.(daemonShutdownBeginner); ok {
		beginner.BeginDaemonShutdown(d.restartInProgress())
	}
}

func (d *Daemon) prepareShutdownSessions(ctx context.Context, sessions SessionManager) error {
	d.mu.Lock()
	restart, grace := d.restartRequested, d.config.Daemon.ShutdownGrace
	d.mu.Unlock()
	// The drain leaves a reserve of the teardown for the checkpoint capture below: an interrupted
	// turn is only resumed by the next boot when its checkpoint was captured.
	if wait := restartDrainBudget(ctx, grace); restart && wait > 0 {
		if busy := waitSessionDrain(ctx, sessions, wait); busy > 0 {
			d.runtimeLogger().Info("daemon: restart drain ended with turns still running",
				"running_turns", busy,
				"drain_ms", wait.Milliseconds(),
			)
		}
	}
	if recoverer, ok := sessions.(restartSessionManager); ok {
		return recoverer.PrepareDaemonShutdown(ctx, restart)
	}
	return nil
}

// waitSessionDrain gives running turns up to wait to finish and returns how many were still running.
// It returns as soon as none is left. Turns blocked on the operator are never waited for.
func waitSessionDrain(ctx context.Context, sessions SessionManager, wait time.Duration) int {
	reader, ok := sessions.(sessionPromptStateReader)
	if !ok {
		return 0
	}
	drainCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		busy := 0
		for _, info := range sessions.List() {
			if info != nil && reader.IsPrompting(info.ID) && !sessionWaitsOnOperator(info) {
				busy++
			}
		}
		if busy == 0 {
			return 0
		}
		select {
		case <-drainCtx.Done():
			return busy
		case <-ticker.C:
		}
	}
}

// sessionWaitsOnOperator reports a turn blocked on an approval, a clarification or another pending
// interaction. Only the operator can release it, so no drain wait helps it finish.
func sessionWaitsOnOperator(info *session.Info) bool {
	return info.PendingPermissionCount > 0 || info.PendingClarifyCount > 0 ||
		session.HasBlockingInteraction(info.PendingInteractions)
}

// restartInProgress reports that the daemon is shutting down to relaunch itself, so session stops are
// interruptions rather than decisions.
func (d *Daemon) restartInProgress() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.restartRequested
}
