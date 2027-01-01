package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
)

type executionRecoveryStats struct {
	terminalSettled int
	requeued        int
	markedRunning   int
	failed          int
}

type executionSessionRecoveryEvidence struct {
	live           bool
	state          string
	classification string
	detail         string
	stopRequired   bool
}

type executionSessionStopper struct {
	sessions SessionManager
}

var _ execution.SessionStopper = executionSessionStopper{}

func (s executionSessionStopper) StopExecutionSession(
	ctx context.Context,
	sessionID string,
	reason execution.StopReason,
) error {
	if s.sessions == nil {
		return errors.New("daemon: execution session stopper requires a session manager")
	}
	trimmed := strings.TrimSpace(sessionID)
	if trimmed == "" {
		return nil
	}
	err := s.sessions.StopWithCause(
		session.WithDaemonStopActor(ctx), trimmed, executionStopCause(reason), executionStopDetail(reason),
	)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, session.ErrSessionNotActive) {
		return nil
	}
	return err
}

func executionStopCause(reason execution.StopReason) session.StopCause {
	switch reason {
	case execution.StopReasonCompleted:
		return session.CauseCompleted
	case execution.StopReasonFailed, execution.StopReasonRecovery:
		return session.CauseFailed
	default:
		return session.CauseUserRequested
	}
}

func executionStopDetail(reason execution.StopReason) string {
	switch reason {
	case execution.StopReasonCompleted:
		return "execution completed"
	case execution.StopReasonFailed:
		return "execution failed"
	case execution.StopReasonRecovery:
		return "execution orphaned on boot"
	default:
		return "execution canceled"
	}
}

// recoverBootLoopExecutions enforces steps 3-6 of boot recovery after session repair (step 1) and
// pending stop receipts (step 2):
//  3. pending terminal intents (RecoverTerminalCommandOnBoot)
//  4. retire parked watches referencing removed watch kinds/fields (loop.RetireParkedWatches)
//  5. interrupted Loops (confirmed-dead continuation / node pause)
//  6. lease recovery (RecoverExpired + active claimed/starting/running boot recovery)
//     followed by coordinator wake reconciliation before activation (step 7).
func recoverBootLoopExecutions(
	ctx context.Context,
	state *bootState,
	executions *execution.Service,
	store loopRuntimeStore,
	nowFn func() time.Time,
) error {
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	principal, err := actorpkg.DeriveDaemonContext("boot-recovery", "daemon.boot")
	if err != nil {
		return fmt.Errorf("daemon: derive boot recovery actor: %w", err)
	}
	// Step 3: pending terminal intents.
	terminalSettled, err := recoverPendingTerminalCommandsOnBoot(ctx, executions, state.sessions, principal)
	if err != nil {
		return err
	}
	// Step 4: retire parked watches before interrupted Loops and coordinator reconciliation.
	if err := retireBootParkedWatches(ctx, state, store, nowFn().UTC()); err != nil {
		return err
	}
	// Step 5: interrupted Loops fence cells before generic lease recovery requeues prior attempts.
	if state.loops != nil && state.loops.actions != nil {
		var deferLease func(*execution.Execution)
		if state.restartPaused {
			deferLease = executions.DeferLeaseRecovery
		}
		if err := state.loops.actions.recoverInterruptedRuns(ctx, principal, deferLease); err != nil {
			return err
		}
	}
	// Step 6: expired and active lease recovery.
	stats, err := recoverActiveExecutionLeasesOnBoot(
		ctx,
		executions,
		store,
		state.sessions,
		principal,
		nowFn,
		terminalSettled,
	)
	if err != nil {
		return err
	}
	logExecutionBootRecovery(state, stats)
	return reconcileBootLoopCoordinators(ctx, state, store, principal.Origin, nowFn().UTC())
}

func retireBootParkedWatches(
	ctx context.Context,
	state *bootState,
	store loopRuntimeStore,
	now time.Time,
) error {
	watchStore, ok := store.(looppkg.ParkedWatchRetirementStore)
	if !ok {
		return nil
	}
	report, err := looppkg.RetireParkedWatches(ctx, watchStore, now)
	if err != nil {
		return fmt.Errorf("daemon: retire parked Loop watches on boot: %w", err)
	}
	for _, itemErr := range report.Errors {
		if state.logger != nil {
			state.logger.WarnContext(
				ctx,
				"daemon: parked watch retirement failed for subscription",
				daemonWorkspaceIDKey, itemErr.WorkspaceID,
				daemonLoopRunIDKey, itemErr.LoopRunID,
				watchEventsPayloadNodeIDKey, itemErr.NodeID,
				"error", itemErr.Err,
			)
		}
	}
	if report.Quarantined > 0 && state.logger != nil {
		state.logger.InfoContext(
			ctx,
			"daemon: parked watch retirement complete",
			"scanned", report.Scanned,
			"quarantined", report.Quarantined,
			"errors", len(report.Errors),
		)
	}
	return nil
}

func reconcileBootLoopCoordinators(
	ctx context.Context,
	state *bootState,
	store loopRuntimeStore,
	origin actorpkg.Origin,
	now time.Time,
) error {
	reconciler, ok := store.(loopCoordinatorBootReconciler)
	if !ok {
		return nil
	}
	enqueued, err := reconciler.ReconcileLoopCoordinatorsOnBoot(ctx, origin, now)
	if err != nil {
		return fmt.Errorf("daemon: reconcile Loop coordinators on boot: %w", err)
	}
	if len(enqueued) > 0 && state.logger != nil {
		state.logger.InfoContext(
			ctx,
			"daemon: Loop coordinator boot reconcile complete",
			"enqueued_executions", len(enqueued),
		)
	}
	return nil
}

func recoverPendingTerminalCommandsOnBoot(
	ctx context.Context,
	executions *execution.Service,
	sessions SessionManager,
	principal actorpkg.Context,
) (int, error) {
	pending, err := executions.ListPendingTerminalCommands(ctx, principal)
	if err != nil {
		return 0, fmt.Errorf("daemon: list pending terminal commands on boot: %w", err)
	}
	settled := 0
	for idx := range pending {
		command := &pending[idx]
		evidence := execution.TerminalRecoveryEvidence{
			ExecutionID: command.ExecutionID,
			SessionID:   command.SessionID,
			Disposition: execution.TerminalRecoveryStopObserved,
		}
		if command.StopRequired && command.Phase != execution.TerminalCommandPhaseStopConfirmed {
			if sessions == nil {
				return 0, errors.New("daemon: terminal execution recovery requires a session manager")
			}
			observed, inspectErr := inspectExecutionSessionRecovery(ctx, sessions, command.SessionID)
			if inspectErr != nil {
				return 0, fmt.Errorf(
					"daemon: inspect session for terminal execution %q: %w",
					command.ExecutionID,
					inspectErr,
				)
			}
			evidence.State = observed.state
			evidence.Disposition = terminalRecoveryDisposition(observed)
		}
		if _, recoverErr := executions.RecoverTerminalCommandOnBoot(ctx, evidence, principal); recoverErr != nil {
			return 0, fmt.Errorf(
				"daemon: recover terminal execution %q on boot: %w",
				command.ExecutionID,
				recoverErr,
			)
		}
		settled++
	}
	return settled, nil
}

func recoverActiveExecutionLeasesOnBoot(
	ctx context.Context,
	executions *execution.Service,
	store loopRuntimeStore,
	sessions SessionManager,
	principal actorpkg.Context,
	nowFn func() time.Time,
	terminalSettled int,
) (executionRecoveryStats, error) {
	expired, err := executions.RecoverExpired(ctx, execution.ExpiredLeaseRecovery{
		Now:    nowFn().UTC(),
		Reason: executionRecoveryReasonBoot,
	}, principal)
	if err != nil {
		return executionRecoveryStats{}, fmt.Errorf("daemon: recover expired execution leases on boot: %w", err)
	}
	active, err := store.ListExecutionsByStatus(ctx, []execution.Status{
		execution.StatusClaimed,
		execution.StatusStarting,
		execution.StatusRunning,
	})
	if err != nil {
		return executionRecoveryStats{}, fmt.Errorf("daemon: list executions for boot recovery: %w", err)
	}
	stats := executionRecoveryStats{terminalSettled: terminalSettled, requeued: len(expired)}
	for idx := range active {
		exec := &active[idx]
		if executions.LeaseRecoveryDeferred(exec) {
			continue
		}
		req, err := planExecutionRecovery(ctx, sessions, exec)
		if err != nil {
			return executionRecoveryStats{}, fmt.Errorf(
				"daemon: plan boot recovery for execution %q: %w",
				exec.ID,
				err,
			)
		}
		if req == nil {
			continue
		}
		if err := applyExecutionBootRecovery(ctx, executions, exec, req, principal, nowFn().UTC()); err != nil {
			return executionRecoveryStats{}, fmt.Errorf(
				"daemon: recover execution %q on boot: %w",
				exec.ID,
				err,
			)
		}
		switch req.Action {
		case execution.BootRecoveryRequeue:
			stats.requeued++
		case execution.BootRecoveryMarkRunning:
			stats.markedRunning++
		case execution.BootRecoveryFail:
			stats.failed++
		}
	}
	return stats, nil
}

func applyExecutionBootRecovery(
	ctx context.Context,
	executions *execution.Service,
	exec *execution.Execution,
	req *execution.BootRecoveryRequest,
	principal actorpkg.Context,
	at time.Time,
) error {
	if req.Action != execution.BootRecoveryFail {
		_, err := executions.RecoverOnBoot(ctx, *req, principal)
		return err
	}
	failureMsg := firstRecoveryDetail(req.Detail, req.Reason, "execution orphaned on boot")
	audit := &execution.RecoveryAudit{
		Action:            execution.BootRecoveryFail,
		Reason:            req.Reason,
		SessionState:      req.SessionState,
		Classification:    req.Classification,
		Detail:            req.Detail,
		StopRequired:      req.StopRequired,
		PreviousStatus:    exec.Status,
		PreviousSessionID: strings.TrimSpace(exec.SessionID),
	}
	cmdID := fmt.Sprintf("boot-fail:%s:%d", strings.TrimSpace(exec.ID), at.UnixNano())
	cmd, err := execution.NewFailureTerminalCommand(
		cmdID,
		exec,
		execution.Failure{Error: failureMsg, At: at},
		principal,
		at,
		req.StopRequired,
		audit,
	)
	if err != nil {
		return err
	}
	_, err = executions.ExecuteTerminalCommand(ctx, cmd)
	return err
}

func logExecutionBootRecovery(state *bootState, stats executionRecoveryStats) {
	if state == nil || state.logger == nil {
		return
	}
	if stats.terminalSettled+stats.requeued+stats.markedRunning+stats.failed == 0 {
		return
	}
	state.logger.Info(
		"daemon: Loop execution boot recovery complete",
		"settled_terminal_commands", stats.terminalSettled,
		"requeued_executions", stats.requeued,
		"resumed_running_executions", stats.markedRunning,
		"failed_executions", stats.failed,
	)
}
