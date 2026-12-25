package automation

import (
	"context"

	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"

	"github.com/compozy/compozy/internal/session"
)

func earliestNextFire(states []ScheduledJobState) (time.Time, bool) {
	var (
		next time.Time
		set  bool
	)
	for _, state := range states {
		if state.NextRun == nil || state.NextRun.IsZero() {
			continue
		}
		if !set || state.NextRun.Before(next) {
			next = *state.NextRun
			set = true
		}
	}
	return next, set
}

type managerSessionObserver struct {
	manager *Manager
}

func (o managerSessionObserver) OnSessionCreated(ctx context.Context, sess *session.Session) {
	if o.manager != nil {
		o.manager.fireSessionEvent(
			ctx, sess, sessionEventCreated, "automation.manager.session_created_trigger_failed",
		)
	}
}

func (o managerSessionObserver) OnSessionStopped(ctx context.Context, sess *session.Session) {
	if o.manager != nil {
		o.manager.fireSessionEvent(
			ctx, sess, sessionEventStopped, "automation.manager.session_stopped_trigger_failed",
		)
	}
}

func (managerSessionObserver) OnAgentEvent(context.Context, string, any) {
}

type managerHookTelemetrySink struct {
	manager *Manager
}

func (s managerHookTelemetrySink) WriteHookRecord(
	ctx context.Context,
	sessionID string,
	record hookspkg.HookRunRecord,
) error {
	if s.manager != nil {
		s.manager.fireHookRecord(ctx, sessionID, record)
	}
	return nil
}
