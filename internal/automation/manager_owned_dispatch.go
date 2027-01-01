package automation

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
)

// maxOwnedDispatchDuration bounds one execution that the manager owns.
const maxOwnedDispatchDuration = 168 * time.Hour

const (
	admissionPending int32 = iota
	admissionAccepted
	admissionCanceled
)

type triggerDispatchOutcome struct {
	result TriggerResult
	err    error
}

// startOwnedDispatch runs work under the lifetime of the manager, not of the caller. The caller can
// cancel work only until work calls accept. Shutdown cancels and joins every owned dispatch.
func (m *Manager) startOwnedDispatch(
	ctx context.Context,
	work func(ctx context.Context, accept func()),
) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.running {
		return ErrManagerNotRunning
	}
	runtimeCtx := m.runtimeCtx
	m.ownedRuns.Go(func() {
		// Request deadlines bound the response; daemon shutdown owns the detached execution.
		dispatchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), maxOwnedDispatchDuration)
		defer cancel()
		stop := context.AfterFunc(runtimeCtx, cancel)
		defer stop()
		var admissionState atomic.Int32
		stopCaller := context.AfterFunc(ctx, func() {
			if admissionState.CompareAndSwap(admissionPending, admissionCanceled) {
				cancel()
			}
		})
		defer stopCaller()
		work(dispatchCtx, func() {
			if admissionState.CompareAndSwap(admissionPending, admissionAccepted) {
				stopCaller()
			}
		})
	})
	return nil
}

// dispatchUntilAccepted returns when the run is stored and accepted, or when the dispatch ends
// before that. An accepted run continues after the caller disconnects.
func (m *Manager) dispatchUntilAccepted(
	ctx context.Context,
	dispatch func(ctx context.Context, accepted func(Run)) (TriggerResult, error),
) (TriggerResult, error) {
	if ctx == nil {
		return TriggerResult{}, errors.New("automation: trigger dispatch context is required")
	}
	accepted := make(chan Run, 1)
	done := make(chan triggerDispatchOutcome, 1)
	if err := m.startOwnedDispatch(ctx, func(ctx context.Context, accept func()) {
		answered := false
		result, err := dispatch(ctx, func(run Run) {
			accept()
			// A retry reserves the same run again. The caller already has its answer.
			if !answered {
				answered = true
				accepted <- run
			}
		})
		if answered && err != nil {
			m.logger.Warn("automation.manager.accepted_trigger_failed", "error", err)
		}
		done <- triggerDispatchOutcome{result: result, err: err}
	}); err != nil {
		return TriggerResult{}, err
	}

	var outcome triggerDispatchOutcome
	select {
	case run := <-accepted:
		return acceptedTriggerResult(run), nil
	case outcome = <-done:
	case <-ctx.Done():
		outcome.err = ctx.Err()
	}
	// Prefer the admission snapshot even if a short turn has already completed.
	select {
	case run := <-accepted:
		return acceptedTriggerResult(run), nil
	default:
		return outcome.result, outcome.err
	}
}

func acceptedTriggerResult(run Run) TriggerResult {
	return TriggerResult{Matched: 1, Runs: []Run{run}}
}

// fireSessionEvent starts the triggers of one session event and returns. The source session waits
// for its observers, so it must not wait for an agent turn.
func (m *Manager) fireSessionEvent(ctx context.Context, sess *session.Session, event string, failureLog string) {
	if sess == nil {
		return
	}
	engine, runtimeCtx, ok := m.triggerRuntime()
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(sess.ID)
	warn := func(err error) {
		m.logger.Warn(failureLog, "session_id", sessionID, "error", err)
	}
	envelope, err := sessionEnvelope(event, sess)
	if err != nil {
		warn(err)
		return
	}
	registrations, err := engine.matchActivation(ctx, envelope)
	if err != nil {
		warn(err)
		return
	}
	if len(registrations) == 0 {
		return
	}
	m.startEventDispatch(ctx, runtimeCtx, engine.events, sessionID, func(ctx context.Context) {
		if _, err := engine.dispatchPreMatched(ctx, envelope, registrations); err != nil {
			warn(err)
		}
	})
}

func (m *Manager) fireHookRecord(ctx context.Context, sessionID string, record hookspkg.HookRunRecord) {
	engine, runtimeCtx, ok := m.triggerRuntime()
	// Most hooks have no trigger. Compare the name before the session read of each hook run.
	if !ok || !engine.acceptsHookCompletion(record.HookName) {
		return
	}
	m.startEventDispatch(ctx, runtimeCtx, engine.events, sessionID, func(ctx context.Context) {
		if _, err := engine.FireHookCompletion(ctx, sessionID, record); err != nil {
			m.logger.Warn(
				"automation.manager.hook_completion_trigger_failed",
				"session_id", strings.TrimSpace(sessionID),
				"hook", record.HookName,
				"error", err,
			)
		}
	})
}

// startEventDispatch runs event work without the values of the source session, because the writers
// in its context close with it. Only the hook nesting level continues: it ends a chain in which the
// session of a trigger fires that trigger again.
func (m *Manager) startEventDispatch(
	source context.Context,
	runtimeCtx context.Context,
	events *eventAdmission,
	sessionID string,
	work func(ctx context.Context),
) {
	ctx, err := hookspkg.ContinueDispatch(runtimeCtx, source, m.dispatcher.nextSessionDepth(sessionID))
	if err != nil {
		m.logger.Debug(
			"automation.manager.event_trigger_nesting_limit",
			"session_id", strings.TrimSpace(sessionID),
			"error", err,
		)
		return
	}
	previous, complete := events.order()
	if err := m.startOwnedDispatch(ctx, func(ctx context.Context, _ func()) {
		defer complete()
		if previous != nil {
			select {
			case <-ctx.Done():
				return
			case <-previous:
			}
		}
		work(ctx)
	}); err != nil {
		complete()
		m.logger.Debug(
			"automation.manager.event_trigger_stopped",
			"session_id", strings.TrimSpace(sessionID),
			"error", err,
		)
	}
}
