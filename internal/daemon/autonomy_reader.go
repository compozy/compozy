package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store/workspacedb"
)

// workspaceAutonomyEventSource reads autonomy events through the daemon-owned
// workspace pool, so observe/autonomy never opens a second handle or re-runs
// migrations, and removal-pending workspaces keep their guard.
type workspaceAutonomyEventSource struct {
	databases *workspacedb.Pool
}

func (s workspaceAutonomyEventSource) QueryAutonomyEvents(
	ctx context.Context,
	workspaceID string,
	query workspacedb.AutonomyQuery,
) ([]workspacedb.AutonomyEvent, error) {
	if s.databases == nil {
		return nil, errors.New("daemon: autonomy event source requires the workspace pool")
	}
	db, err := s.databases.Open(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return db.QueryAutonomyEvents(ctx, query)
}
