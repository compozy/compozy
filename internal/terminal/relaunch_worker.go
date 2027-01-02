package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	startFailedReason     = "start_failed"
	scopeChangedReason    = "scope_changed"
	notCommandReason      = "not_command"
	disabledRestartReason = "disabled"
	expiredRestartReason  = "expired"
)

type RelaunchBoot struct {
	RestartID      string
	Report         func(context.Context, RunRef, string, RelaunchInfo)
	Paused         bool
	StoppedThrough time.Time
}

func (m *Service) StartRelaunch(ctx context.Context, ready <-chan struct{}, policy RelaunchBoot) error {
	if m.records == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.stopping.Load() {
		return ErrShuttingDown
	}
	if m.relaunchDone != nil {
		return nil
	}
	worker, cancel := context.WithCancel(ctx)
	m.cancelRelaunch = cancel
	m.relaunchDone = make(chan struct{})
	go func() {
		defer close(m.relaunchDone)
		defer cancel()
		select {
		case <-worker.Done():
			return
		case <-ready:
		}
		m.resumeCommands(worker, policy)
	}()
	return nil
}

func (m *Service) resumeCommands(ctx context.Context, boot RelaunchBoot) {
	rows, err := m.records.ListEndedTerminalRecords(ctx, RecordScope{AllWorkspaces: true, AllProfiles: true})
	if err != nil {
		m.logger.WarnContext(ctx, "terminal: cannot read pending starts")
		return
	}
	// Recovery or retention can end a captured attempt before the worker sees it.
	if boot.RestartID != "" {
		if err := m.records.SettleInactiveTerminalRestarts(ctx, boot.RestartID); err != nil {
			m.logger.WarnContext(ctx, "terminal: cannot settle inactive starts", "error", err)
		}
	}
	slots := make(chan struct{}, 4)
	var workers sync.WaitGroup
	defer workers.Wait()
	for _, row := range rows {
		if !row.pending() {
			continue
		}
		workers.Go(func() {
			m.resumeCommand(ctx, row, boot, slots)
			if boot.Report != nil && ctx.Err() == nil && !m.stopping.Load() {
				m.reportRelaunch(ctx, row, boot)
			}
		})
	}
}

func (m *Service) reportRelaunch(ctx context.Context, previous Record, boot RelaunchBoot) {
	current, err := m.lookupRecord(ctx, previous.RunRef, true)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return
	}
	var result RelaunchInfo
	switch {
	case current.Relaunch != nil:
		result = *current.Relaunch
		if result.State == RelaunchPending || result.State == RelaunchStarting {
			return
		}
	case current.State == Live && current.Run > previous.Run && current.Window != nil && current.Window.Attempts > 0:
		// An operator can turn off future starts while this run waits for readiness.
		result.State = RelaunchUnconfirmed
	case err == nil && !current.Restartable:
		result.Reason = disabledRestartReason
	}
	boot.Report(ctx, previous.RunRef, previous.SessionID, result)
}

func (r Record) pending() bool {
	return r.Window != nil && r.Restartable && r.State == EndedState && r.Relaunch != nil &&
		r.Relaunch.State == RelaunchPending
}

func (r Record) blockedBy(boot RelaunchBoot, now time.Time) string {
	switch {
	case boot.Paused:
		return "crash_loop"
	case !boot.StoppedThrough.IsZero() && !r.Window.LostAt.After(boot.StoppedThrough):
		return "operator_stop"
	case r.Window.LostAt.IsZero() || now.Before(r.Window.LostAt) || now.Sub(r.Window.LostAt) > 24*time.Hour:
		return expiredRestartReason
	case r.Window.Attempts >= 3 && now.Sub(r.Window.FirstAttempt) < 10*time.Minute:
		return "attempt_limit"
	case r.SeqLimit >= SequenceLimit:
		return sequenceExhausted
	case r.PID <= 0 && r.EndReason != DidNotStart:
		// A crash can occur between process creation and persistence of its identity.
		return previousUncertain
	}
	return r.NotRunnableReason
}

func (r Record) retryAt() time.Time {
	switch r.Window.Attempts {
	case 1:
		return r.EndedAt.Add(5 * time.Second)
	case 2:
		return r.EndedAt.Add(30 * time.Second)
	default:
		return time.Time{}
	}
}

func (m *Service) resumeCommand(ctx context.Context, r Record, boot RelaunchBoot, slots chan struct{}) {
	for r.pending() && ctx.Err() == nil && !m.stopping.Load() {
		if delay := r.retryAt().Sub(m.now()); delay > 0 && r.blockedBy(boot, m.now()) == "" {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		result, err := m.startPending(ctx, r, boot)
		if err == nil && !m.stopping.Load() {
			m.awaitReadiness(ctx, result)
		}
		<-slots
		if ctx.Err() != nil || m.stopping.Load() {
			return
		}
		next, retry := m.relaunchAfterAttempt(ctx, r, err)
		if !retry {
			return
		}
		r = next
	}
}

func (m *Service) relaunchAfterAttempt(ctx context.Context, previous Record, failure error) (Record, bool) {
	next, err := m.lookupRecord(ctx, previous.RunRef, true)
	if err != nil {
		return Record{}, false
	}
	if !next.pending() {
		// Registration can fail before a live session can publish an exit.
		if next.Run == previous.Run+1 && next.Relaunch != nil && next.Relaunch.Reason == previousUncertain {
			m.notifyRelaunch(ctx, next.info())
		}
		return Record{}, false
	}
	if next.Run == previous.Run {
		m.stopRelaunch(ctx, previous, failure)
		return Record{}, false
	}
	if next.Run != previous.Run+1 || next.Window.Attempts == 0 {
		return Record{}, false
	}
	if errors.Is(failure, credential.ErrApprovalRequired) {
		m.stopRelaunch(ctx, next, failure)
		return Record{}, false
	}
	return next, true
}

func (m *Service) startPending(ctx context.Context, r Record, boot RelaunchBoot) (*session, error) {
	current, err := m.lookupRecord(ctx, r.RunRef, true)
	if err != nil {
		return nil, err
	}
	if current.Run != r.Run || !current.pending() {
		return nil, recordMissing()
	}
	if reason := current.blockedBy(boot, m.now()); reason != "" {
		return nil, unavailableRun(reason)
	}
	raw, err := m.records.GetTerminalLaunch(ctx, r.RunRef)
	if err != nil {
		return nil, err
	}
	var launch launchRequest
	if json.Unmarshal([]byte(raw), &launch) != nil || len(launch.Argv) == 0 || launch.Shell {
		return nil, unavailableRun(notCommandReason)
	}
	ws := r.WorkspaceID
	if ws == "" {
		ws = workspaceaccess.UserSelector
	}
	req := ExecRequest{automatic: true, previous: &current, WS: ws, Worktree: r.WorktreeID, Cwd: r.Cwd,
		Command: launch.Argv[0], Args: launch.Argv[1:], Env: launch.Env, Visible: launch.Visible,
		Credentials: launch.Credentials, Restartable: true, Ready: r.Ready,
		Actor: Actor{Kind: ActorKindHuman, ID: OperatorActorID, ProfileID: r.ProfileID, relaunch: true}}
	if r.OwnerKind != "operator" {
		if r.OwnerKind != sessionOwnerKind || r.SessionID == "" {
			return nil, ErrApprovalRequired
		}
		authority, err := m.authority(ctx, req)
		if err != nil {
			return nil, err
		}
		req.Actor.Kind, req.Actor.ID, req.Actor.SessionID = ActorKindAgent, authority.Agent, r.SessionID
	}
	result, err := m.Exec(ctx, req)
	if err != nil {
		return nil, err
	}
	return result.started, nil
}

func (m *Service) stopRelaunch(ctx context.Context, r Record, err error) {
	state := RelaunchInfo{State: RelaunchStopped, Reason: startFailedReason, Port: r.port()}
	blocked, isBlocked := errors.AsType[*relaunchBlocked](err)
	switch {
	case isBlocked:
		state = blocked.info
	case errors.Is(err, ErrApprovalRequired),
		errors.Is(err, credential.ErrApprovalRequired),
		errors.Is(err, ErrPolicyDenied):
		state.Reason = commandReasonApprovalRequired
	case errors.Is(err, ErrSessionScope):
		state.Reason = "session_unavailable"
	default:
		if failure, ok := errors.AsType[*Error](err); ok {
			state.Reason = relaunchFailureReason(failure)
		}
	}
	m.logger.WarnContext(
		ctx,
		"terminal: automatic start stopped",
		"terminal_id",
		r.ID,
		"run",
		r.Run,
		"reason",
		state.Reason,
	)
	if err := m.records.UpdateTerminalRelaunch(ctx, r.RunRef, state); err == nil {
		r.Relaunch = &state
		m.notifyRelaunch(ctx, r.info())
	}
}

func relaunchFailureReason(failure *Error) string {
	switch failure.Code {
	case ErrorCodeRestartableSecret, ErrorCodeRestartableStdin:
		return secretLaunchReason
	case ErrorCodeInvalidCwd, ErrorCodeWorktreeMissing, ErrorCodeWorktreeNotFound, ErrorCodeWorktreeNotReady:
		return scopeChangedReason
	case ErrorCodeRunAgainUnavailable:
		if failure.Reason == credential.ErrOwnerUnavailable.Code {
			return "session_unavailable"
		}
		switch failure.Reason {
		case "operator_stop",
			"crash_loop",
			previousUncertain,
			expiredRestartReason,
			disabledRestartReason,
			"attempt_limit",
			sequenceExhausted,
			scopeChangedReason,
			notCommandReason,
			secretLaunchReason:
			return failure.Reason
		}
	}
	return startFailedReason
}

type relaunchBlocked struct{ info RelaunchInfo }

func (b *relaunchBlocked) Error() string { return b.info.Reason }

func (r *execRun) relaunchResult() *ExecResult {
	r.finishCaptureRead()
	info := r.item.Info()
	return &ExecResult{
		started:      r.item,
		relaunched:   &info,
		TerminalID:   &info.ID,
		StillRunning: true,
		Untrusted:    true,
	}
}
