package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

var (
	// errStopDeclined marks a guarded stop whose condition no longer holds. Nothing stopped.
	errStopDeclined = errors.New("session: stop declined")
	// errStopDeclinedEnded is the declined stop of a session that is no longer live.
	errStopDeclinedEnded = fmt.Errorf("%w: session ended", errStopDeclined)
)

// A stopGuard checks lifecycle ownership and can require an idle session at the stop transition.
type stopGuard struct {
	check                    func(context.Context, *Info) error
	guardHookPatch           bool
	idleOnly                 bool
	settleUnbound            bool
	sourceOnly               bool
	tryRecoveredConversation bool
}

// ParentStopOutcome reports what StopIfParentStopped did.
type ParentStopOutcome int

const (
	// ParentStopCommitted means the condition held and the session was stopped.
	ParentStopCommitted ParentStopOutcome = iota
	// ParentStopSuperseded means the session keeps running: it was resumed or taken
	// over, its parent came back, or the condition could not be read.
	ParentStopSuperseded
	// ParentStopEnded means the session already stopped or disappeared.
	ParentStopEnded
)

// StopIfParentStopped stops a spawned session only while its parent-stop binding
// still applies. The condition is decided in the same lifecycleMu section that
// moves the session to stopping. Resume and take-over change lineage under
// lifecycleMu, and a parent becomes live under it, so each of them orders entirely
// before the decision, which then declines, or after it, against a child already
// stopping. onCommitted runs once for a committed stop, even if a later step fails,
// and always before termination or launch cancellation begins. It runs without
// lifecycleMu. A condition that no longer holds is an outcome, not an error.
func (m *Manager) StopIfParentStopped(
	ctx context.Context,
	id string,
	detail string,
	onCommitted func(),
) (ParentStopOutcome, error) {
	if m == nil {
		return ParentStopEnded, errors.New("session: manager is required")
	}
	if ctx != nil && ctx.Value(stopActorContextKey{}) == nil {
		ctx = WithDaemonStopActor(ctx)
	}
	committed := false
	_, err := m.guardedStopWithCauseReceipt(
		ctx, id, CauseUserRequested, detail, &stopGuard{check: m.parentStopGuard}, func() {
			committed = true
			if onCommitted != nil {
				onCommitted()
			}
		},
	)
	switch {
	case committed:
		return ParentStopCommitted, err
	case errors.Is(err, errStopDeclinedEnded), errors.Is(err, ErrSessionNotFound):
		return ParentStopEnded, nil
	case errors.Is(err, errStopDeclined):
		return ParentStopSuperseded, nil
	case err != nil:
		return ParentStopSuperseded, err
	default:
		// Another stop owned the run: the session ended without this request.
		return ParentStopEnded, nil
	}
}

// commitStopIntent moves session to stopping, deciding run's guard atomically with
// that transition. A nil run is an unguarded stop. Lock order is goalStopMu or the
// launch commit, then lifecycleMu, then session.mu; lifecycleMu holders never stop a
// session. Only the in-memory transition needs the lock: from there on the session
// is stopping, which neither resume nor take-over admits. The caller persists after
// lifecycleMu is released.
func (m *Manager) commitStopIntent(
	ctx context.Context,
	session *Session,
	cause StopCause,
	detail string,
	run *sessionStopRun,
) (bool, <-chan struct{}, error) {
	if run == nil || run.guard == nil {
		return session.prepareStopWithIdleGuard(m.now(), cause, detail, false, m.stopActorForRequest(ctx, cause))
	}
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	current, ok := m.Get(session.ID)
	if !ok {
		return false, nil, errStopDeclinedEnded
	}
	if current != session {
		return false, nil, errStopDeclined
	}
	info := session.Info()
	if err := run.guard.check(ctx, info); err != nil {
		return false, nil, err
	}
	// A claimed run that finds the session stopping retries a stop whose persistence
	// failed. That stop already ran its callback, so this one must not repeat it.
	if info.State == StateStopping {
		run.onCommitted = nil
	}
	stopReason, _ := classifyStopReason(cause, nil, detail)
	if !isDaemonShutdownStop(stopReason, stopActorForRequest(ctx, cause), detail) {
		if err := m.cancelQuotaWaitsForLifecycle(ctx, session.ID, "session_stopped"); err != nil {
			return false, nil, err
		}
	}
	writeMeta, promptSetupDone, err := session.prepareStopWithIdleGuard(
		m.now(),
		cause,
		detail,
		run.guard.idleOnly,
		m.stopActorForRequest(ctx, cause),
	)
	run.stopCommitted = err == nil
	return writeMeta, promptSetupDone, err
}

// commitRecoveredStop decides run's guard for a session a previous daemon left
// stopping. Resume and take-over both refuse it while its process may run, so the
// decision needs no transition of its own.
func (m *Manager) commitRecoveredStop(
	ctx context.Context, run *sessionStopRun, meta *store.SessionMeta, cause StopCause, detail string,
) error {
	if run.guard == nil {
		return nil
	}
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	if _, active := m.Get(meta.ID); active || m.isPending(meta.ID) {
		return errStopDeclined
	}
	if err := run.guard.check(ctx, sessionInfoFromMeta(meta)); err != nil {
		return err
	}
	stopReason, _ := classifyStopReason(cause, nil, detail)
	if !isDaemonShutdownStop(stopReason, stopActorForRequest(ctx, cause), detail) {
		if err := m.cancelQuotaWaitsForLifecycle(ctx, meta.ID, "session_stopped"); err != nil {
			return err
		}
	}
	run.stopCommitted = true
	return nil
}

// parentStopGuard admits a live spawned session whose auto_stop_on_parent binding
// still names a parent that committed a stop or already stopped.
func (m *Manager) parentStopGuard(ctx context.Context, info *Info) error {
	if !liveState(info.State) {
		return errStopDeclinedEnded
	}
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	if info.Type != SessionTypeSpawned || !lineage.AutoStopOnParent || lineage.ParentSessionID == "" {
		return errStopDeclined
	}
	state, reason, err := m.sessionStopState(ctx, lineage.ParentSessionID)
	if err != nil {
		return fmt.Errorf("session: read parent %q of %q: %w", lineage.ParentSessionID, info.ID, err)
	}
	if (liveState(state) && state != StateStopping) || SubagentSurvivesParentStop(lineage, reason) ||
		(state == StateStopping && (reason == store.StopShutdown || reason == store.StopAgentCrashed || reason == "")) {
		return errStopDeclined
	}
	return nil
}

// SubagentSurvivesParentStop exempts a subagent whose parent stopped for daemon
// shutdown or a crash: the parent's next resume picks its subagents back up.
func SubagentSurvivesParentStop(lineage *store.SessionLineage, parentStop store.StopReason) bool {
	return lineage.SpawnRole == store.SubagentSpawnRole &&
		(parentStop == store.StopShutdown || parentStop == store.StopAgentCrashed)
}

// A pending start protects a child from stale stop metadata unless that start
// itself has already committed a stop. A deleted session reports no state.
func (m *Manager) sessionStopState(ctx context.Context, id string) (State, store.StopReason, error) {
	id = strings.TrimSpace(id)
	pending := m.isPending(id)
	if session, ok := m.Get(id); ok && session != nil {
		info := session.Info()
		if pending && info.State != StateStopping {
			return StateStarting, "", nil
		}
		if info.State == StateStopping && info.StopCause != CauseNone && info.StopCause != CauseProcessExited {
			reason, _ := classifyStopReason(info.StopCause, nil, info.StopDetail)
			return info.State, reason, nil
		}
		return info.State, info.StopReason, nil
	}
	if pending {
		return StateStarting, "", nil
	}
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	return State(meta.State), sessionMetaStopReason(&meta), nil
}

func liveState(state State) bool {
	return state == StateStarting || state == StateActive || state == StateStopping
}
