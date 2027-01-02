package daemon

import (
	"context"
	"errors"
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

// recoverBootPendingStops settles the stops that the previous daemon left open. A session that cannot
// settle is held back. Every other error belongs to the shared inventory and stops the start.
func recoverBootPendingStops(ctx context.Context, state *bootState) error {
	recoverer, ok := state.sessions.(sessionPendingStopRecoverer)
	if !ok {
		return nil
	}
	err := recoverer.RecoverPendingStops(ctx)
	if err == nil {
		return nil
	}
	unsettled, isolated := errors.AsType[*session.RecoveryError](err)
	if !isolated || ctx.Err() != nil {
		return fmt.Errorf("daemon: recover pending session stops: %w", err)
	}
	for index := range unsettled.Failures {
		state.holdSession(ctx, bootStepPendingStop, unsettled.Failures[index])
	}
	return nil
}

// captureBootRestartInterruptions records the interrupted turn of each session with a bounded worker
// pool, because each capture opens one session database. It ends before any later pass starts. A
// session whose capture fails is held back: its open decisions still explain the interruption when the
// next start tries the capture again.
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
	// Each job writes only its own index. The end of the start stops new jobs, and the running jobs
	// close their databases normally.
	captureErrs := make([]error, len(candidates))
	var group errgroup.Group
	group.SetLimit(bootSessionWorkers)
	for index, info := range candidates {
		if ctx.Err() != nil {
			break
		}
		group.Go(func() error {
			err := recoverer.CaptureRestartInterruptions(ctx, []*session.Info{info})
			if provider, ok := state.registry.(instanceRepositoryProvider); err == nil && ok && info.InstanceID != "" {
				read := state.sessions.Events
				if turns, ok := state.sessions.(operatorTurnReader); ok {
					read = turns.TurnEvents
				}
				err = recoverInterruptedOperatorTurn(ctx, provider.Instances(), info, read)
			}
			if canceled := bootPassCanceled(ctx, err); canceled != nil {
				return canceled
			}
			captureErrs[index] = err
			progress.advance(1)
			return nil
		})
	}
	err := group.Wait()
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("daemon: capture interrupted sessions canceled: %w", err)
	}
	failures := bootSessionFailures(candidates, captureErrs)
	for index := range failures {
		state.holdSession(ctx, bootStepRestartCapture, failures[index])
	}
	state.logger.InfoContext(ctx, "daemon: boot restart capture complete",
		"inspected_sessions", len(candidates),
		"failed_sessions", len(failures),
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

func resumeBootSessionsAndEnableWakes(
	ctx context.Context,
	state *bootState,
	blocked *session.CheckpointResumeFilter,
	childWakeRecovery chan<- func(context.Context),
) error {
	if state.spawnReaper != nil {
		defer state.spawnReaper.recoveringParents.Store(false)
	}
	watermarks := state.sessionWatermarks
	state.sessionWatermarks = nil
	if blocked == nil {
		state.logger.WarnContext(ctx, "Skipped interrupted session resume because checkpoint recovery did not finish")
		return ctx.Err()
	}
	recoverChildWakes, err := resumeBootInterruptedSessions(ctx, state.sessions, *blocked, watermarks)
	if err != nil {
		return err
	}
	if recoverChildWakes != nil {
		childWakeRecovery <- recoverChildWakes
	}
	if manager, ok := state.sessions.(*session.Manager); ok {
		manager.RecoverDeliveryChecks()
	}
	// The deferred queue continues after a failed step. Only a successful resume enables wakes.
	if state.browser != nil {
		state.browser.sessionRecovery.Store(blocked)
	}
	enableCredentialWakes(state, blocked)
	state.enableApprovalWakes()
	if err := state.recoverActRuns(ctx); err != nil {
		state.logger.WarnContext(ctx, "Instance maintenance will retry unresolved Act runs", "error", err)
	}
	return ctx.Err()
}

func resumeBootInterruptedSessions(
	ctx context.Context,
	sessions SessionManager,
	blocked session.CheckpointResumeFilter,
	watermarks *bootSessionWatermarks,
) (func(context.Context), error) {
	blocked = blocked.WithSettledRestarts(watermarks.restartSettled)
	if manager, ok := sessions.(*session.Manager); ok {
		return manager.ResumeInterruptedSessionsForBoot(ctx, blocked)
	}
	if recoverer, ok := sessions.(restartSessionManager); ok {
		return nil, recoverer.ResumeInterruptedSessions(ctx, blocked)
	}
	return nil, nil
}

// Recovery can submit provider prompts, so tools and transports must already be listening.
func recoverBootDelegatedSessions(ctx context.Context, state *bootState) error {
	if !state.restartPaused && state.subagents != nil {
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
		d.mu.Lock()
		resumable := !d.operatorStop
		d.mu.Unlock()
		beginner.BeginDaemonShutdown(resumable)
	}
}

func (d *Daemon) prepareShutdownSessions(ctx context.Context, sessions SessionManager) error {
	d.mu.Lock()
	restart, resumable, grace := d.restartRequested, !d.operatorStop, d.config.Daemon.ShutdownGrace
	d.mu.Unlock()
	// The drain leaves a reserve of the teardown for the checkpoint capture below: an interrupted
	// turn is only resumed by the next boot when its checkpoint was captured.
	if wait := restartDrainBudget(ctx, grace); restart && resumable && wait > 0 {
		if busy := waitSessionDrain(ctx, sessions, wait); busy > 0 {
			d.runtimeLogger().Info("daemon: restart drain ended with turns still running",
				"running_turns", busy,
				"drain_ms", wait.Milliseconds(),
			)
		}
	}
	if recoverer, ok := sessions.(restartSessionManager); ok {
		captureCtx, cancel := context.WithTimeout(ctx, restartCheckpointBudget)
		defer cancel()
		return recoverer.PrepareDaemonShutdown(captureCtx, resumable)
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

func (d *Daemon) interruptingSessions() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.operatorStop && (d.restartRequested || d.shutdown != nil)
}

// restartInProgress reports that the daemon is shutting down to relaunch itself, so session stops are
// interruptions rather than decisions.
func (d *Daemon) restartInProgress() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.restartRequested
}
