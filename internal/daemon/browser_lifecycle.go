package daemon

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
)

type browserControlReleaser interface {
	TurnSettled(context.Context, browser.Actor) error
	SessionStopped(context.Context, string) error
}

type browserLifecycleObserver struct {
	controls browserControlReleaser
}

func (o browserLifecycleObserver) turnEnded(ctx context.Context, run session.PromptRunIdentity) {
	if run.Generation <= 0 || run.SessionID == "" || run.RunID == "" {
		return
	}
	agent := browser.Actor{
		Kind:          browser.ActorAgent,
		ID:            run.SessionID,
		ProfileID:     run.ProfileID,
		WorkspaceID:   run.WorkspaceID,
		RunID:         run.RunID,
		RunGeneration: uint64(run.Generation),
		LoopRunID:     run.LoopRunID,
	}
	if err := o.controls.TurnSettled(ctx, agent); err != nil {
		slog.WarnContext(
			ctx,
			"Cannot release browser control after the turn.",
			"session_id",
			run.SessionID,
			"error",
			err,
		)
	}
}

func (browserLifecycleObserver) OnSessionCreated(context.Context, *session.Session) {}

func (o browserLifecycleObserver) OnSessionStopped(ctx context.Context, stopped *session.Session) {
	if stopped == nil || stopped.ID == "" {
		return
	}
	if err := o.controls.SessionStopped(ctx, stopped.ID); err != nil {
		slog.WarnContext(
			ctx,
			"Cannot release browser control after session stop.",
			"session_id",
			stopped.ID,
			"error",
			err,
		)
	}
}
