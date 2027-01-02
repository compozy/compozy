package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/computers"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type monitorSessionManager interface {
	Status(context.Context, string) (*session.Info, error)
	EnqueueSyntheticWake(context.Context, string, session.SyntheticPromptOpts) (store.SessionInputQueueEntry, error)
}

// monitorWakeLedger lets a replayed wake detect that its queue entry was already admitted.
type monitorWakeLedger interface {
	SyntheticWakeAdmitted(context.Context, string, string) (bool, error)
}

type sessionCatalogChangePublisher interface {
	PublishSessionCatalogChanged(context.Context, string)
}

// monitorSessionWaker admits a fired monitor to its owning session's durable
// input queue and returns once it is queued: an idle session starts a turn, a
// busy one runs it after the turn. It never reads the woken turn.
type monitorSessionWaker struct {
	draining        func() bool
	sessions        func() monitorSessionManager
	workspaceAccess func() workspaceaccess.Policy
	approvalGrants  func() toolspkg.ApprovalGrantStore
}

func (w *monitorSessionWaker) WakeSession(ctx context.Context, notification monitorpkg.Notification) error {
	sessions := w.sessions()
	if sessions == nil {
		return errors.New("daemon: session manager is unavailable")
	}
	sessionID := notification.Monitor.SessionID
	if guard, ok := sessions.(interface {
		GuardMonitorMoveWake(context.Context, string) (context.Context, func(), error)
	}); ok {
		moveCtx, releaseMove, err := guard.GuardMonitorMoveWake(ctx, sessionID)
		if err != nil {
			return monitorMoveWakeError(sessionID, err)
		}
		defer releaseMove()
		ctx = moveCtx
	}
	info, err := sessions.Status(ctx, sessionID)
	switch {
	case errors.Is(err, session.ErrSessionNotFound),
		errors.Is(err, store.ErrSessionNotFound),
		errors.Is(err, store.ErrSessionSuperseded):
		return fmt.Errorf("%w: %s", monitorpkg.ErrSessionGone, sessionID)
	case err != nil:
		return fmt.Errorf("daemon: read monitor session %q: %w", sessionID, err)
	case info == nil:
		return fmt.Errorf("%w: %s", monitorpkg.ErrSessionGone, sessionID)
	}
	// A stopped session is the user's decision; a monitor must not revive it.
	// A session still starting is transient and retried by the monitor service.
	if info.State == session.StateStopping || info.State == session.StateStopped {
		return w.stoppedOwnerError(sessionID, info)
	}
	if notification.Monitor.Kind == monitorpkg.KindSession {
		var denied bool
		notification.Monitor.Targets = notification.Outcome.Targets
		notification.Outcome.Targets, denied = core.VisibleMonitorTargets(
			ctx,
			sessions,
			w.accessPolicy(),
			w.grantStore(),
			info,
			&notification.Monitor,
			workspaceaccess.SeamTool,
		)
		if denied {
			notification.Outcome.Reason = "access_denied"
		}
	}
	messageID := notification.WakeMessageID()
	// The queue only dedupes entries that are still queued or dispatching; a wake that was already sent
	// before a restart must not start a second turn.
	if ledger, ok := sessions.(monitorWakeLedger); ok {
		admitted, err := ledger.SyntheticWakeAdmitted(ctx, sessionID, messageID)
		if err != nil {
			return fmt.Errorf("daemon: read monitor wake ledger for %q: %w", sessionID, err)
		}
		if admitted {
			return nil
		}
	}
	if _, err := sessions.EnqueueSyntheticWake(ctx, sessionID, session.SyntheticPromptOpts{
		MessageID: messageID,
		Priority:  1,
		Message:   notification.Message(),
		Metadata: acp.PromptSyntheticMeta{
			Kind:        acp.PromptSyntheticKindMonitor,
			Reason:      "monitor_" + notification.Outcome.Reason,
			Summary:     notification.Monitor.Description,
			WakeEventID: notification.Monitor.ID,
		},
		CoalesceKey: monitorpkg.CoalescedWakeKey,
		Coalesce: &store.SessionInputCoalesce{
			CompactText:  notification.CompactMessage(),
			MaxFullBytes: monitorpkg.MaxCoalescedWakeBytes,
			MaxMembers:   monitorpkg.MaxCoalescedWakes,
		},
	}); err != nil {
		return monitorMoveWakeError(sessionID, err)
	}
	return nil
}

func monitorMoveWakeError(sessionID string, err error) error {
	if moved, ok := errors.AsType[*session.ErrSessionMoved](err); ok {
		return fmt.Errorf("%w: %s moved (%s)", monitorpkg.ErrSessionGone, sessionID, moved.MoveID)
	}
	return fmt.Errorf("daemon: deliver monitor wake to %q: %w", sessionID, err)
}

// monitorLifecycleObserver cancels a session's monitors when it stops, so a
// stopped or removed session never keeps watches, history, or cap slots.
type monitorLifecycleObserver struct {
	monitors *monitorpkg.Service
	// restarting reports that the daemon is stopping sessions for a restart. The session's own stop
	// classification is cleared before observers run, so the daemon's restart intent is authoritative.
	restarting func() bool
}

func (o monitorLifecycleObserver) OnSessionCreated(context.Context, *session.Session) {}

func (o monitorLifecycleObserver) OnSessionStopped(_ context.Context, stopped *session.Session) {
	if o.monitors == nil || stopped == nil {
		return
	}
	info := stopped.Info()
	if info.StopCause == session.CauseMove || info.StopReason == store.StopSessionMove {
		return
	}
	// The stop cause is recorded when the stop is requested; the persisted reason is classified later.
	shutdown := info.StopCause == session.CauseShutdown || info.StopReason == store.StopShutdown ||
		(o.restarting != nil && o.restarting())
	o.release(stopped.ID, shutdown)
}

// release applies the stop's authority to the owner's monitors. A daemon restart interrupts the owner,
// so its monitors survive for Recover to decide at boot. Every other stop is a decision, and nothing
// the session registered may outlive it.
func (o monitorLifecycleObserver) release(sessionID string, shutdown bool) {
	if shutdown {
		o.monitors.SuspendSession(sessionID)
		return
	}
	o.monitors.CancelSession(sessionID)
}

type monitorOwnerManager interface {
	MonitorOwnerBinding(context.Context, string) (string, error)
	ResumeMonitorOwner(context.Context, string, string) error
}

// monitorSessionOwners captures owner bindings and resumes restart-interrupted owners
// through the session manager, which owns restart eligibility.
type monitorSessionOwners struct {
	sessions func() any
}

func (o monitorSessionOwners) manager() (monitorOwnerManager, error) {
	manager, ok := o.sessions().(monitorOwnerManager)
	if !ok {
		return nil, errors.New("daemon: session manager cannot resume monitor owners")
	}
	return manager, nil
}

func (o monitorSessionOwners) ReportMonitorInterruption(ctx context.Context, id, monitorID, reason string) error {
	manager, ok := o.sessions().(interface {
		ReportMonitorInterruption(context.Context, string, string, string) error
	})
	if !ok {
		return errors.New("daemon: session manager cannot record monitor interruptions")
	}
	err := manager.ReportMonitorInterruption(ctx, id, monitorID, reason)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) ||
		errors.Is(err, store.ErrSessionSuperseded) {
		return monitorpkg.ErrSessionGone
	}
	return err
}

func (o monitorSessionOwners) Binding(ctx context.Context, sessionID string) (string, error) {
	manager, err := o.manager()
	if err != nil {
		return "", err
	}
	binding, err := manager.MonitorOwnerBinding(ctx, sessionID)
	if errors.Is(err, store.ErrSessionSuperseded) {
		return "", monitorpkg.ErrSessionGone
	}
	return binding, err
}

func (o monitorSessionOwners) Resume(ctx context.Context, sessionID, binding string) error {
	manager, err := o.manager()
	if err != nil {
		return err
	}
	err = manager.ResumeMonitorOwner(ctx, sessionID, binding)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, session.ErrMonitorOwnerStopped):
		return monitorpkg.ErrOwnerStopped
	case session.MoveErrorCode(err) == "session_moved":
		return monitorMoveWakeError(sessionID, err)
	case errors.Is(err, session.ErrSessionNotFound),
		errors.Is(err, store.ErrSessionNotFound),
		errors.Is(err, store.ErrSessionSuperseded):
		return monitorpkg.ErrSessionGone
	}
	if ineligible, ok := errors.AsType[*session.MonitorOwnerIneligibleError](err); ok {
		return &monitorpkg.OwnerIneligibleError{Reason: ineligible.Reason}
	}
	return err
}

// ScheduleOwners lets the session manager resume independent owners together after a restart.
func (o monitorSessionOwners) ScheduleOwners(
	ctx context.Context, sessionIDs []string, resume func(context.Context, string),
) {
	if manager, ok := o.sessions().(interface {
		ScheduleMonitorOwners(context.Context, []string, func(context.Context, string))
	}); ok {
		manager.ScheduleMonitorOwners(ctx, sessionIDs, resume)
		return
	}
	for _, sessionID := range sessionIDs {
		resume(ctx, sessionID)
	}
}

var _ sessionLifecycleObserver = monitorLifecycleObserver{}
var _ monitorpkg.OwnerScheduler = monitorSessionOwners{}

// monitorTerminalWatcher resolves a terminal in the monitor owner's profile and
// waits on it through the same Wait path compozy__terminal_wait uses.
type monitorTerminalWatcher struct {
	terminals func() terminalpkg.Manager
}

func (w *monitorTerminalWatcher) WatchTerminal(
	ctx context.Context,
	spec *monitorpkg.Spec,
) (monitorpkg.Watch, error) {
	manager := w.terminals()
	if manager == nil {
		return nil, fmt.Errorf("terminal service is unavailable: %w", terminalpkg.ErrServiceUnavailable)
	}
	handle, err := manager.Handle(ctx, spec.WorkspaceID, spec.ProfileID, terminalpkg.ID(spec.TerminalID))
	if err != nil {
		return nil, err
	}
	info := handle.Info()
	if info.Ended != nil {
		return nil, terminalpkg.ErrNotFound
	}
	if err := info.CheckRun(int(spec.Run)); err != nil {
		return nil, err
	}
	command := info.Shell
	if source, ok := handle.(interface{ MonitorCommand() string }); ok {
		command = source.MonitorCommand()
	}
	spec.SetTerminalContext(command, info.Cwd)
	condition := terminalpkg.WaitCondition{
		Until: spec.Until, Pattern: spec.Pattern, TimeoutMs: int(spec.Timeout.Milliseconds()),
	}
	return func(waitCtx context.Context) (monitorpkg.Outcome, error) {
		result, err := handle.Wait(waitCtx, condition)
		if err != nil {
			return monitorpkg.Outcome{}, err
		}
		if result == nil {
			return monitorpkg.Outcome{}, errors.New("terminal wait returned no result")
		}
		return monitorpkg.Outcome{Reason: result.Reason, ExitCode: result.ExitCode, Output: result.Screen}, nil
	}, nil
}

func (d *Daemon) newSessionMonitorService(
	ctx context.Context, state *bootState, options ...monitorpkg.Option,
) (*monitorpkg.Service, error) {
	state.sessionWatchGate = make(chan struct{})
	logger := state.logger
	if logger == nil {
		logger = slog.Default()
	}
	waker := &monitorSessionWaker{
		draining:        d.IsDraining,
		workspaceAccess: func() workspaceaccess.Policy { return state.accessPolicy },
		approvalGrants: func() toolspkg.ApprovalGrantStore {
			return state.deps.ApprovalGrants
		},
		sessions: func() monitorSessionManager {
			if manager, ok := state.sessions.(monitorSessionManager); ok {
				return manager
			}
			return nil
		},
	}
	watcher := &monitorTerminalWatcher{terminals: func() terminalpkg.Manager {
		if state.terminals == nil {
			return nil
		}
		return state.terminals
	}}
	// Every change to a session's monitors re-reads its catalog row, so lists and
	// the open session see the summary move. The service calls this off the
	// monitor and session-manager paths, bounded and canceled at shutdown.
	publish := func(publishCtx context.Context, sessionID string) {
		if manager, ok := state.sessions.(sessionCatalogChangePublisher); ok {
			manager.PublishSessionCatalogChanged(publishCtx, sessionID)
		}
	}
	opts := []monitorpkg.Option{
		monitorpkg.WithBrowserSource(browserMonitorSource{state}),
		monitorpkg.WithLogger(logger),
		monitorpkg.WithObserver(publish),
		monitorpkg.WithOwners(monitorSessionOwners{sessions: func() any { return state.sessions }}),
		monitorpkg.WithPullRequests(lateMonitorPullRequests{source: func() *sessionMonitorPullRequests {
			return state.monitorPullRequests
		}}),
		monitorpkg.WithSessionTargets(monitorSessionTargets{sessions: func() any { return state.sessions }}),
		monitorpkg.WithSessionWatchGate(state.sessionWatchGate),
		monitorpkg.WithRemoteReader(
			remoteMonitorReader{registry: func() *computers.Registry { return state.runtimeWorkers.computers }},
		),
	}
	if persistence, ok := state.registry.(monitorpkg.Store); ok {
		opts = append(opts, monitorpkg.WithStore(persistence))
	}
	service, err := monitorpkg.NewService(ctx, watcher, waker, append(opts, options...)...)
	if err != nil {
		return nil, fmt.Errorf("daemon: create session monitor service: %w", err)
	}
	return service, nil
}

// recoverBootMonitors restores durable monitors after interrupted owners have been
// resumed, so a recovered wake finds its owner already admitted or reports why not.
func recoverBootMonitors(ctx context.Context, state *bootState) error {
	if state.restartPaused || state.sessionMonitors == nil {
		return nil
	}
	if err := state.sessionMonitors.Recover(ctx); err != nil {
		return fmt.Errorf("daemon: recover session monitors: %w", err)
	}
	return nil
}

func (w *monitorSessionWaker) stoppedOwnerError(sessionID string, info *session.Info) error {
	if info.StopCause == session.CauseShutdown || info.StopReason == store.StopShutdown {
		return monitorpkg.ErrOwnerStopping
	}
	if w.draining != nil && w.draining() {
		return errors.New("daemon: monitor owner is stopping during drain")
	}
	return fmt.Errorf("%w: %s is %s", monitorpkg.ErrSessionGone, sessionID, info.State)
}
