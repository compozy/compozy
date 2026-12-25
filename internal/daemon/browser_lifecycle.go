package daemon

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/browser"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
)

type browserControlReleaser interface {
	TurnSettled(context.Context, browser.Actor) error
	SessionStopped(context.Context, string) error
	CloseLoopRunTabs(context.Context, string, browser.CloseReason) error
}

type browserLifecycleObserver struct {
	controls browserControlReleaser
}

func (o browserLifecycleObserver) OnLoopTerminal(ctx context.Context, payload hookspkg.LoopTerminalPayload) error {
	status := looppkg.Status(payload.Status)
	if payload.LoopRunID == "" || !status.Terminal() {
		return nil
	}
	reason := browser.CloseLoopEnded
	if status == looppkg.StatusCanceled {
		reason = browser.CloseLoopCanceled
	}
	return o.controls.CloseLoopRunTabs(ctx, payload.LoopRunID, reason)
}

func (o browserLifecycleObserver) turnEnded(ctx context.Context, run session.PromptRunIdentity) {
	if run.Generation <= 0 || run.SessionID == "" || run.RunID == "" {
		return
	}
	agent := browser.Actor{
		Kind:          browser.ActorAgent,
		ID:            run.SessionID,
		ProfileID:     run.ProfileID,
		WorkspaceID:   browserSessionScope(run.ProfileID, run.WorkspaceID).WorkspaceID,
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
	if events, ok := o.controls.(browser.SessionEvents); ok {
		info := stopped.Info()
		if err := events.SessionChanged(
			ctx,
			browserSessionScope(info.ProfileID, info.WorkspaceID),
			info.ID,
		); err != nil {
			slog.WarnContext(ctx, "Cannot update browser tabs after session stop", "session_id", info.ID, "error", err)
		}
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
