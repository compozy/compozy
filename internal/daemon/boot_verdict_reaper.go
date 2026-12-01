package daemon

import (
	"context"
	"log/slog"

	"github.com/compozy/compozy/internal/session"
)

type verdictArchiveManager interface {
	StopWithCause(context.Context, string, session.StopCause, string) error
	Archive(context.Context, string, string) (*session.Info, error)
}

func reapBootVerdictSessions(ctx context.Context, sessions SessionManager, logger *slog.Logger, infos []*session.Info) {
	manager, ok := sessions.(verdictArchiveManager)
	if !ok {
		logger.WarnContext(ctx, "daemon: verdict session archive unavailable")
		return
	}
	for _, info := range infos {
		if info == nil || !info.VerdictOnly || info.ArchivedAt != nil {
			continue
		}
		// Only sessions the restart interrupted are swept. A verdict-only session that
		// already stopped is a completed record the owning loop or extension keeps
		// visible, so archiving it at boot would erase history rather than repair it.
		switch info.State {
		case session.StateStarting, session.StateActive, session.StateStopping:
			if err := manager.StopWithCause(
				ctx,
				info.ID,
				session.CauseFailed,
				"verdict session interrupted by daemon restart",
			); err != nil {
				logger.WarnContext(ctx, "daemon: stop interrupted verdict session", "session_id", info.ID, "error", err)
				continue
			}
		default:
			continue
		}
		if _, err := manager.Archive(ctx, info.WorkspaceID, info.ID); err != nil {
			logger.WarnContext(ctx, "daemon: archive interrupted verdict session", "session_id", info.ID, "error", err)
		}
	}
}
