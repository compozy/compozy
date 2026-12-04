package daemon

import (
	"context"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/session"
	verdictpkg "github.com/compozy/compozy/internal/session/verdict"
)

// verdictReaperStopDetail marks a session this sweep interrupted, so a stop that
// succeeded without its archive is recognized and retried on the next boot.
const verdictReaperStopDetail = "verdict session interrupted by daemon restart"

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
	// Boot reconciliation can stop an interrupted verdict session before this sweep
	// sees it, which persists the shutdown detail instead of this sweep's own.
	_, restartDetail := session.DaemonShutdownStopCause(true)
	for _, info := range infos {
		if info == nil || !info.VerdictOnly || info.ArchivedAt != nil {
			continue
		}
		// Only sessions the restart interrupted are swept. A verdict-only session that
		// already stopped is a completed record the owning loop or extension keeps
		// visible, so archiving it at boot would erase history rather than repair it.
		// The exception is a session this sweep stopped but could not archive: its
		// own stop detail identifies it, so the archive is retried instead of lost.
		switch info.State {
		case session.StateStopped:
			// Persisted session metadata carries the stop detail but not the stop
			// cause, so the detail is the only thing a restart can match on. The
			// host-visible prefix identifies an extension verdict whose archive
			// failed, which is retried instead of being erased with the loop's
			// intentionally visible judge record.
			//
			// Boot reconciliation runs RecoverPendingStops before this sweep, and
			// that recovery turns an interrupted StateStarting session into
			// StateStopped with the "start did not complete" detail. Recognizing
			// that outcome keeps the interrupted verdict out of the unarchived set
			// on every later boot.
			if info.StopDetail != verdictReaperStopDetail && info.StopDetail != restartDetail &&
				info.StopDetail != session.ResumeStopDetailStartIncomplete &&
				!strings.HasPrefix(info.StopDetail, verdictpkg.HostVisibleStopDetailPrefix) {
				continue
			}
		case session.StateStarting, session.StateActive, session.StateStopping:
			if err := manager.StopWithCause(
				ctx,
				info.ID,
				session.CauseFailed,
				verdictReaperStopDetail,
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
