package workspace

import (
	"context"
)

type ArchiveBlocker struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

type BusyError struct {
	Blockers []ArchiveBlocker `json:"blockers"`
}

func (e *BusyError) Error() string {
	return "workspace has active sessions, live Loops, or enabled automations"
}

func (r *Resolver) SetArchived(ctx context.Context, ref string, archived bool) (Workspace, error) {
	ws, err := r.Get(ctx, ref)
	if err != nil {
		return Workspace{}, err
	}
	updated, err := r.store.SetWorkspaceArchived(ctx, ws.ID, archived)
	if err != nil {
		return Workspace{}, err
	}
	updated.RootMissing = ws.RootMissing
	r.clearMissingRoot(ws.ID, false, "")
	r.Invalidate(ws.ID)
	op := "unarchive"
	if archived {
		op = "archive"
	}
	if hookErr := r.notifyChangeHook(ctx, op, ws.ID); hookErr != nil {
		r.logger.Warn(
			"workspace: archive state updated before derived resource sync failed",
			"workspace_id", ws.ID,
			"archived", archived,
			"error", hookErr,
		)
	}
	return updated, nil
}
