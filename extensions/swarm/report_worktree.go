package swarm

import (
	"context"
	"log/slog"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func readWorktreeReport(ctx context.Context, c call, a actor) (worktreeReport, error) {
	var id string
	var result worktreeReport
	err := c.db.QueryRowContext(ctx, `SELECT COALESCE(worktree_id, ''), COALESCE(branch, '')
		FROM members WHERE swarm_id = ? AND name = ?`, a.swarmID, a.name).
		Scan(&id, &result.Branch)
	if err != nil || id == "" {
		return result, err
	}
	var facts contracts.WorktreesGetResult
	err = c.host.Request(ctx, sdk.HostAPIMethodWorktreesGet, contracts.WorktreesGetParams{
		WorkspaceID: c.workspace, WorktreeID: id,
	}, &facts)
	if err != nil {
		if code, _ := hostError(err); code != codeWorktreeNotFound {
			slog.WarnContext(ctx, "Swarm report worktree facts unavailable", "member", a.name, "error", err)
		}
		return result, nil
	}
	result.Branch = firstNonempty(facts.Branch, result.Branch)
	result.Ahead, result.Uncommitted = new(facts.Ahead), new(facts.ChangedFiles)
	return result, nil
}
