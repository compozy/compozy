package browser

import (
	"context"
	"time"
)

// A later close of the same tab must not change a monitor wake from before a restart.
func (m *Manager) BrowserCloseReason(ctx context.Context, profile, workspace, id string, start, end time.Time) string {
	if workspace == "" {
		workspace = userWorkspace
	}
	a := Actor{ProfileID: profile, WorkspaceID: workspace}
	db, _, err := m.storage(ctx, a)
	if err != nil {
		return ""
	}
	row, err := db.GetBrowserTab(ctx, profile, id)
	if err != nil || !row.ClosedAt.Valid || row.ClosedAt.Int64 < start.UnixMilli() ||
		row.ClosedAt.Int64 > end.UnixMilli() {
		return ""
	}
	return row.CloseReason
}
