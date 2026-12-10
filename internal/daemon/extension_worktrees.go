package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

type extensionWorktreeSessionReader interface {
	ListSessions(context.Context, store.SessionListQuery) ([]store.SessionInfo, error)
}

func (g daemonWorktreeSessionGuard) LandingSessionWorktree(
	ctx context.Context, workspaceID, profileID, sessionID string,
) (string, error) {
	reader, ok := g.registry.(extensionWorktreeSessionReader)
	if !ok {
		return "", errors.New("session inventory is unavailable")
	}
	rows, err := reader.ListSessions(ctx, store.SessionListQuery{
		ID: sessionID, WorkspaceID: workspaceID, ReadScope: store.ReadScope{ProfileID: profileID},
		Archive: store.SessionArchiveInclude, Limit: 1,
	})
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errors.New("landing session is outside the worktree scope or does not exist")
	}
	return rows[0].WorktreeID, nil
}
