package compozysdk

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	// HostAPIMethodWorktreesGet requests the Git state of a working copy.
	HostAPIMethodWorktreesGet HostAPIMethod = "worktrees/get"
	// HostAPIMethodWorktreesRemove requests removal of a working copy.
	HostAPIMethodWorktreesRemove HostAPIMethod = "worktrees/remove"
)

// GetWorktree reads the live Git facts of a working copy the extension created.
func (h *HostAPI) GetWorktree(
	ctx context.Context, params contracts.WorktreesGetParams,
) (contracts.WorktreesGetResult, error) {
	var result contracts.WorktreesGetResult
	err := h.Request(ctx, HostAPIMethodWorktreesGet, params, &result)
	return result, err
}

// RemoveWorktree removes a working copy after the host's safety checks pass.
func (h *HostAPI) RemoveWorktree(
	ctx context.Context, params contracts.WorktreesRemoveParams,
) (contracts.WorktreesRemoveResult, error) {
	var result contracts.WorktreesRemoveResult
	err := h.Request(ctx, HostAPIMethodWorktreesRemove, params, &result)
	return result, err
}
