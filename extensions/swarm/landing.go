package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// Helpers continue to land in the checkout of the member that added them.
func landingForChild(ctx context.Context, q rowQuery, id, parent string) (string, error) {
	if parent != roleLead {
		return "", nil
	}
	var landing string
	err := q.QueryRowContext(ctx, "SELECT landing_worktree_id FROM swarms WHERE id=?", id).Scan(&landing)
	if err != nil {
		return "", fmt.Errorf("swarm %s: read child landing checkout: %w", id, err)
	}
	return landing, nil
}

func landingTarget(ctx context.Context, c call, id, parent string) (*contracts.WorktreeLandedIn, error) {
	var landing string
	const query = "SELECT landing_worktree_id FROM swarms WHERE id = ? AND lead_session_id = ?"
	err := c.db.QueryRowContext(ctx, query, id, parent).Scan(&landing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("swarm %s: read retirement target: %w", id, err)
	}
	if landing != "" {
		return &contracts.WorktreeLandedIn{WorktreeID: landing}, nil
	}
	return &contracts.WorktreeLandedIn{SessionID: parent}, nil
}

func removeRetiredCheckout(ctx context.Context, c call, id, worktreeID, landedIn string) (bool, error) {
	target, err := landingTarget(ctx, c, id, landedIn)
	if err != nil {
		return false, err
	}
	if target.WorktreeID == worktreeID {
		return false, nil
	}
	var result contracts.WorktreesRemoveResult
	err = c.host.Request(ctx, sdk.HostAPIMethodWorktreesRemove, contracts.WorktreesRemoveParams{
		WorkspaceID: c.workspace, WorktreeID: worktreeID, LandedIn: target,
	}, &result)
	if code, _ := hostError(err); code == codeWorktreeNotFound {
		return true, nil
	}
	return result.Removed && err == nil, err
}
