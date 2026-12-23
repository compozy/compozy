package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

const (
	// sessionTerminalCloseTimeout bounds the delay that idle shells add to a session stop.
	sessionTerminalCloseTimeout = 3 * time.Second
	archivedTerminalsLabel      = "archived session terminals"
)

// terminalSessionHome gives terminals the lineage reader of the Browser. It reads the session
// manager at each call, because the terminal service starts before it.
func terminalSessionHome(state *bootState) terminalpkg.SessionHomeResolver {
	directory := browserSessionDirectory{state}
	return func(ctx context.Context, workspaceID, profileID, sessionID string) (string, error) {
		home, err := directory.home(ctx, browserSessionScope(profileID, workspaceID), sessionID)
		if home != nil {
			return home.ID, err
		}
		if err == nil || errors.Is(err, browser.ErrSessionUnknown) {
			return "", fmt.Errorf("daemon: session %q: %w", sessionID, terminalpkg.ErrSessionScope)
		}
		return "", err
	}
}

type sessionTerminalCloser interface {
	CloseIdleSessionTerminals(ctx context.Context, sessionID string) (int, error)
}

func closeIdleSessionTerminals(
	ctx context.Context, terminals sessionTerminalCloser, logger *slog.Logger, sessionID string,
) {
	closeCtx, cancel := context.WithTimeout(ctx, sessionTerminalCloseTimeout)
	defer cancel()
	if _, err := terminals.CloseIdleSessionTerminals(closeCtx, sessionID); err != nil {
		logger.Warn("daemon: close idle session terminals", "session_id", sessionID, "error", err)
	}
}

// terminalSessionObserver closes the idle agent shells of a stopped session. It runs inside the
// stop, so the list of processes left running shows only busy terminals.
type terminalSessionObserver struct {
	terminals  sessionTerminalCloser
	logger     *slog.Logger
	restarting func() bool
}

var _ sessionLifecycleObserver = terminalSessionObserver{}

func (terminalSessionObserver) OnSessionCreated(context.Context, *session.Session) {}

func (o terminalSessionObserver) OnSessionStopped(ctx context.Context, stopped *session.Session) {
	if stopped == nil || stopped.ID == "" || (o.restarting != nil && o.restarting()) {
		return
	}
	info := stopped.Info()
	if !sessionStopEndsTerminals(info) {
		return
	}
	closeIdleSessionTerminals(context.WithoutCancel(ctx), o.terminals, o.logger, stopped.ID)
}

// sessionStopEndsTerminals is false when only the agent process stops and the conversation goes on.
// Then agent_idle_ttl owns the idle shells. A daemon shutdown closes every terminal by itself.
func sessionStopEndsTerminals(info *session.Info) bool {
	if info == nil || info.StopReason == store.StopSessionMove || info.StopReason == store.StopShutdown {
		return false
	}
	switch info.StopCause {
	case session.CauseMove, session.CauseShutdown, session.CauseInactivity,
		session.CauseClearConversation, session.CauseConversationRewind:
		return false
	default:
		return true
	}
}

// attachArchivedSessionTerminals closes the shells that were busy at the stop and are idle now. The
// catalog publishes under session locks, so the close runs on an owned worker.
func attachArchivedSessionTerminals(ctx context.Context, state *bootState) *ownedWorkerGroup {
	source, ok := state.sessions.(interface {
		AddSessionCatalogObserver(func(session.CatalogEvent))
	})
	if !ok || state.terminals == nil {
		return nil
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(cancel)
	source.AddSessionCatalogObserver(archivedSessionTerminals(workerCtx, worker, state.terminals, state.logger))
	return worker
}

func archivedSessionTerminals(
	ctx context.Context, worker *ownedWorkerGroup, terminals sessionTerminalCloser, logger *slog.Logger,
) func(session.CatalogEvent) {
	return func(event session.CatalogEvent) {
		sessionID := cmp.Or(event.SideSessionID, event.SessionID)
		if !event.Archived || event.ActivityOnly || event.Kind != session.CatalogEventUpserted || sessionID == "" {
			return
		}
		complete, ok := worker.Begin()
		if !ok {
			return
		}
		go func() {
			defer complete()
			closeIdleSessionTerminals(ctx, terminals, logger, sessionID)
		}()
	}
}
