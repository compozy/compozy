package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	contract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

type hostAPIWorktreeService interface {
	Get(context.Context, string, string) (*worktree.Worktree, error)
	ExtensionFacts(context.Context, *worktree.Worktree) (int, int, bool, error)
	RemoveForExtension(context.Context, *worktree.Worktree, string) error
}

type hostAPIWorktreeSessionReader interface {
	ListSessions(context.Context, store.SessionListQuery) ([]store.SessionInfo, error)
}

// WithHostAPIWorktrees injects managed checkouts and the durable child creation receipts that identify their owner.
func WithHostAPIWorktrees(service hostAPIWorktreeService, sessions hostAPIWorktreeSessionReader) HostAPIOption {
	return func(h *HostAPIHandler) {
		h.managedWorktrees = service
		h.worktreeSessions = sessions
	}
}

func (h *HostAPIHandler) handleWorktreesGet(ctx context.Context, raw json.RawMessage) (any, error) {
	var params contract.WorktreesGetParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	item, err := h.requireOwnedWorktree(ctx, params.WorkspaceID, params.WorktreeID)
	if err != nil {
		return nil, err
	}
	if item.State == worktree.StateRemoved {
		return nil, worktreeRPCError(worktree.ErrNotFound)
	}
	ahead, changed, remote, err := h.managedWorktrees.ExtensionFacts(ctx, item)
	if err != nil {
		return nil, worktreeRPCError(err)
	}
	return contract.WorktreesGetResult{
		ID: item.ID, Path: item.Path, Branch: item.Branch, BaseCommit: item.CreatedHead,
		Ahead: ahead, ChangedFiles: changed, ExistsOnRemote: remote,
	}, nil
}

func (h *HostAPIHandler) handleWorktreesRemove(ctx context.Context, raw json.RawMessage) (any, error) {
	var params contract.WorktreesRemoveParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	item, err := h.requireOwnedWorktree(ctx, params.WorkspaceID, params.WorktreeID)
	if err != nil {
		return nil, err
	}
	var landedIn string
	if params.LandedIn != nil {
		landedIn = strings.TrimSpace(params.LandedIn.SessionID)
		if landedIn == "" {
			return nil, invalidParamsRPCError(errors.New("landed_in.session_id is required"))
		}
	}
	if err := h.managedWorktrees.RemoveForExtension(ctx, item, landedIn); err != nil {
		return nil, worktreeRPCError(err)
	}
	return contract.WorktreesRemoveResult{Removed: true}, nil
}

func (h *HostAPIHandler) requireOwnedWorktree(ctx context.Context, workspaceID, id string) (*worktree.Worktree, error) {
	workspaceID, err := h.resolveRequiredWorkspaceID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, invalidParamsRPCError(errors.New("worktree_id is required"))
	}
	if h.managedWorktrees == nil {
		return nil, unavailableRPCError(errors.New("extension: managed worktrees are unavailable"))
	}
	profileID, owner := hostAPIProfileID(ctx), hostAPIExtensionNameFromContext(ctx)
	item, err := h.managedWorktrees.Get(ctx, workspaceID, id)
	if err != nil {
		return nil, worktreeRPCError(err)
	}
	if item.ID != id || item.ProfileID != profileID {
		return nil, worktreeRPCError(worktree.ErrNotFound)
	}
	if item.ExtensionOwner != "" {
		if item.ExtensionOwner != owner {
			return nil, worktreeRPCError(worktree.ErrNotFound)
		}
		return item, nil
	}
	if h.worktreeSessions == nil {
		return nil, worktreeRPCError(worktree.ErrNotFound)
	}
	rows, err := h.worktreeSessions.ListSessions(ctx, store.SessionListQuery{
		WorkspaceID: workspaceID, ReadScope: store.ReadScope{ProfileID: profileID},
		Archive: store.SessionArchiveInclude, AnnotationFilter: &store.SessionAnnotationFilter{Namespace: owner},
	})
	if err != nil {
		return nil, err
	}
	if !extensionCreatedWorktree(rows, owner, id) {
		return nil, worktreeRPCError(worktree.ErrNotFound)
	}
	return item, nil
}

func extensionCreatedWorktree(rows []store.SessionInfo, owner, id string) bool {
	for i := range rows {
		row := &rows[i]
		if row.InitiatorKind != string(workspaceaccess.ActorExtension) || row.InitiatorID != owner {
			continue
		}
		// The child creation receipt records a requested checkout only for an owned worktree.
		var receipt struct {
			Intent struct {
				WorktreeID string `json:"worktree_id"`
			} `json:"intent"`
		}
		if json.Unmarshal([]byte(row.AnnotationIntent), &receipt) == nil && receipt.Intent.WorktreeID == id {
			return true
		}
	}
	return false
}

func worktreeRPCError(err error) error {
	for _, reason := range []error{
		worktree.ErrNotReady, worktree.ErrMissing, worktree.ErrSessionActive, worktree.ErrSessionBound,
		worktree.ErrDirtyRequiresForce, worktree.ErrUnpushedRequiresForce, worktree.ErrUnmerged,
		worktree.ErrStatusUnreadable, worktree.ErrSafetyCheckFailed, worktree.ErrOperationInProgress,
		worktree.ErrDeniedByHook, worktree.ErrRemovalFailed,
	} {
		if errors.Is(err, reason) {
			return hostAPICodedError(HostAPIInvalidParamsCode, "Worktree request refused", reason.Error(), reason)
		}
	}
	if errors.Is(err, worktree.ErrNotFound) {
		return hostAPICodedError(
			HostAPINotFoundCode,
			"Not found",
			worktree.ErrNotFound.Error(),
			worktree.ErrNotFound,
		)
	}
	return err
}
