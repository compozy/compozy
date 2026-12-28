package swarm

import (
	"context"
	"fmt"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func archiveMemberSession(ctx context.Context, c call, id string) (string, error) {
	var result contracts.SessionStatus
	err := c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, contracts.SessionArchiveParams{
		WorkspaceID: c.workspace, SessionID: id, Processes: "terminate",
	}, &result)
	if err == nil {
		return "", nil
	}
	code, _ := hostError(err)
	if !incompleteProcessCleanup(code) {
		return "", fmt.Errorf("archive member %s with process cleanup: %w", id, err)
	}
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, target(c, id), &result); err != nil {
		return code, fmt.Errorf("archive member %s after process cleanup refusal: %w", id, err)
	}
	return code, nil
}

const (
	cleanupUnsupported = "processes_unsupported"
	cleanupIncomplete  = "processes_capture_incomplete"
)

// A shared helper can leave processes in the parent's checkout even after the helper retires.
func retainAfterCleanup(
	ctx context.Context,
	db *swarmStore,
	id string,
	m *lifecycleMember,
) (retirementWorktree, error) {
	if incompleteProcessCleanup(m.keptReason) {
		return retirementWorktree{Path: m.path, KeptReason: m.keptReason}, nil
	}
	if m.workspaceMode != checkoutOwn || m.worktreeID == "" {
		return retirementWorktree{}, nil
	}
	var reason string
	err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT worktree_kept_reason FROM members
		WHERE swarm_id = ? AND worktree_id = ? AND worktree_kept_reason IN (?, ?) ORDER BY rowid LIMIT 1), '')`,
		id, m.worktreeID, cleanupUnsupported, cleanupIncomplete).Scan(&reason)
	return retirementWorktree{Path: m.path, KeptReason: reason}, err
}

func incompleteProcessCleanup(reason string) bool {
	return reason == cleanupUnsupported || reason == cleanupIncomplete
}

func cleanupWarnings(reason string) []string {
	if !incompleteProcessCleanup(reason) {
		return nil
	}
	return []string{
		"This host cannot verify process termination. Stop any remaining member processes before removing its working copy.",
	}
}
