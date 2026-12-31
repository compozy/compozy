package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) ListWorktrees(c *gin.Context) {
	scope, ok := h.worktreeWorkspaceScope(c)
	if !ok {
		return
	}
	refresh, ok := h.worktreeBoolQuery(c, "refresh")
	if !ok {
		return
	}
	includeRemoved, ok := h.worktreeBoolQuery(c, "include_removed")
	if !ok {
		return
	}

	listing, err := h.Worktrees.ListDetails(c.Request.Context(), scope.RegistryID, refresh, includeRemoved)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	if err := h.enrichWorktreeListingOwners(c.Request.Context(), listing); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, WorktreesPayloadFromListing(listing, includeRemoved))
}

func (h *BaseHandlers) CreateWorktree(c *gin.Context) {
	scope, ok := h.worktreeWorkspaceScope(c)
	if !ok {
		return
	}
	var request contract.CreateWorktreeRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("api: decode create worktree request: %w", err))
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	item, err := h.Worktrees.CreateAccepted(c.Request.Context(), scope.RegistryID, worktree.CreateOptions{
		ProfileID: mutationScope.ProfileID,
		Name:      strings.TrimSpace(request.Name), Branch: strings.TrimSpace(request.Branch),
		BaseRef: strings.TrimSpace(request.BaseRef), ExistingBranch: strings.TrimSpace(request.ExistingBranch),
		Path: strings.TrimSpace(request.Path), Origin: worktree.OriginManual,
	})
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	if err := h.enrichWorktreeOwner(c.Request.Context(), item); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusAccepted, contract.WorktreeResponse{
		Worktree: WorktreePayloadFromInspection(&worktree.Inspection{
			Worktree: *item, AgentActivity: worktree.AgentActivityIdle,
		}),
	})
}

func (h *BaseHandlers) AdoptWorktree(c *gin.Context) {
	scope, ok := h.worktreeWorkspaceScope(c)
	if !ok {
		return
	}
	var request contract.AdoptWorktreeRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("api: decode adopt worktree request: %w", err))
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	item, err := h.Worktrees.Adopt(
		c.Request.Context(),
		mutationScope.ProfileID,
		scope.RegistryID,
		strings.TrimSpace(request.Path),
	)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	if err := h.enrichWorktreeOwner(c.Request.Context(), item); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, contract.WorktreeResponse{
		Worktree: WorktreePayloadFromInspection(&worktree.Inspection{
			Worktree: *item, AgentActivity: worktree.AgentActivityIdle,
		}),
	})
}

func (h *BaseHandlers) InspectWorktree(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	var inspection *worktree.Inspection
	var err error
	if scope.Resolved.RootMissing {
		var item *worktree.Worktree
		item, err = h.Worktrees.Resolve(c.Request.Context(), scope.RegistryID, id)
		if err == nil {
			inspection = &worktree.Inspection{
				Worktree: *item,
				Repo:     worktree.RepoState{Diagnostic: workspaceRootMissingCode},
			}
		}
	} else {
		inspection, err = h.Worktrees.Inspect(c.Request.Context(), scope.RegistryID, id)
	}
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	if err := h.enrichWorktreeOwner(c.Request.Context(), &inspection.Worktree); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, WorktreeInspectionPayload(inspection))
}

func (h *BaseHandlers) GetWorktreeStatus(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	refresh, ok := h.worktreeBoolQuery(c, "refresh")
	if !ok {
		return
	}
	refreshForge, ok := h.worktreeBoolQuery(c, "forge")
	if !ok {
		return
	}
	details, err := h.Worktrees.StatusDetails(
		c.Request.Context(), scope.RegistryID, id, refresh, refreshForge,
	)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	status := WorktreeStatusPayloadFromStatus(details.Status)
	if status == nil {
		status = &contract.WorktreeStatusPayload{}
	}
	c.JSON(http.StatusOK, contract.WorktreeStatusResponse{
		WorktreeID: details.WorktreeID,
		Status:     *status,
		Forge:      WorktreeForgePayloadFromStatus(details.ForgeStatus),
	})
}

func (h *BaseHandlers) GetWorktreeExitPlan(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	var plan *worktree.ExitPlan
	var err error
	if paths := c.QueryArray("include"); len(paths) > 0 {
		scoped, supports := h.Worktrees.(interface {
			ExitPlanForPaths(context.Context, string, string, []string) (*worktree.ExitPlan, error)
		})
		if !supports {
			h.respondError(c, http.StatusBadRequest, errors.New("api: scoped exit plan unavailable"))
			return
		}
		plan, err = scoped.ExitPlanForPaths(c.Request.Context(), scope.RegistryID, id, paths)
	} else {
		plan, err = h.Worktrees.ExitPlan(c.Request.Context(), scope.RegistryID, id)
	}
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	c.JSON(http.StatusOK, WorktreeExitPlanPayload(plan))
}

func (h *BaseHandlers) PrepareWorktreeExitPlan(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	preparer, supports := h.Worktrees.(interface {
		PrepareExitPlan(context.Context, string, string) (*worktree.ExitPlan, error)
	})
	if !supports {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: exit preparation unavailable"))
		return
	}
	plan, err := preparer.PrepareExitPlan(c.Request.Context(), scope.RegistryID, id)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	c.JSON(http.StatusOK, WorktreeExitPlanPayload(plan))
}

func (h *BaseHandlers) RunWorktreeExitAction(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	var request contract.RunWorktreeExitActionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("api: decode worktree exit action: %w", err))
		return
	}
	if !validWorktreeExitAction(request.Action) {
		h.respondError(c, http.StatusBadRequest, errors.New("api: invalid worktree exit action"))
		return
	}
	exitRequest := worktree.ExitActionRequest{
		Action:        worktree.ExitAction(request.Action),
		Message:       request.Message,
		Title:         request.Title,
		Body:          request.Body,
		Draft:         request.Draft,
		Base:          request.Base,
		IncludePaths:  request.IncludePaths,
		ExpectedScope: request.ExpectedScope,
	}
	exitRequest.DeliveryID, exitRequest.ExpectedHead = request.DeliveryID, request.ExpectedHead
	var opID string
	var err error
	if request.Action == "deliver" {
		caller, ok := h.requireAgentCaller(c, "worktree.deliver")
		if !ok {
			return
		}
		managed, ok := h.Worktrees.(interface {
			SubmitManagedDelivery(context.Context, string, string, string, worktree.ExitActionRequest) (string, error)
		})
		if !ok {
			h.respondError(c, http.StatusServiceUnavailable, worktree.ErrForgeUnavailable)
			return
		}
		if caller.Session.WorkspaceID != scope.RegistryID {
			h.respondError(c, http.StatusForbidden, errors.New("api: delivery caller belongs to another workspace"))
			return
		}
		opID, err = managed.SubmitManagedDelivery(
			c.Request.Context(),
			scope.RegistryID,
			id,
			caller.Session.ID,
			exitRequest,
		)
	} else {
		opID, err = h.Worktrees.RunExitAction(c.Request.Context(), scope.RegistryID, id, exitRequest)
	}
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	c.JSON(http.StatusAccepted, contract.WorktreeExitOperationResponse{OperationID: opID})
}

func (h *BaseHandlers) CancelWorktreeExitAction(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	var request contract.CancelWorktreeExitActionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("api: decode worktree exit cancel: %w", err))
		return
	}
	opID := strings.TrimSpace(request.OperationID)
	if opID == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("api: op_id is required"))
		return
	}
	if err := h.Worktrees.CancelExitAction(c.Request.Context(), scope.RegistryID, id, opID); err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	c.Status(http.StatusNoContent)
}

func validWorktreeExitAction(action contract.WorktreeExitAction) bool {
	switch worktree.ExitAction(action) {
	case worktree.ExitActionDeliver,
		worktree.ExitActionCommit,
		worktree.ExitActionCommitPush,
		worktree.ExitActionPush,
		worktree.ExitActionOpenPR:
		return true
	default:
		return false
	}
}

func (h *BaseHandlers) CancelWorktreeCreate(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	if err := h.Worktrees.CancelCreate(c.Request.Context(), scope.RegistryID, id); err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RemoveWorktree authorizes the saved target before delegating checkout removal.
// Lifecycle refusals retain their structured 409 payload, including force risks.
// An explicit delete_branch request answers 200 with the branch outcome.
func (h *BaseHandlers) RemoveWorktree(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	id, ok = h.worktreeMutationTarget(c, scope.RegistryID, id)
	if !ok {
		return
	}
	force, ok := h.worktreeBoolQuery(c, "force")
	if !ok {
		return
	}
	deleteBranch, ok := h.worktreeBoolQuery(c, worktreeDeleteBranchQuery)
	if !ok {
		return
	}
	confirm, ok := h.worktreeBoolQuery(c, "confirm_submodules")
	if !ok {
		return
	}
	var refusal *worktree.RemovalRefusal
	var err error
	if confirm {
		if force || deleteBranch {
			h.respondError(
				c,
				http.StatusBadRequest,
				errors.New("api: confirm_submodules cannot include force or delete_branch"),
			)
			return
		}
		remover, supported := h.Worktrees.(worktreeSubmoduleRemover)
		if !supported {
			h.respondError(c, http.StatusConflict, worktree.ErrSafetyCheckFailed)
			return
		}
		refusal, err = remover.RemoveWithSubmodules(c.Request.Context(), scope.RegistryID, id)
	} else {
		refusal, err = h.Worktrees.Remove(c.Request.Context(), scope.RegistryID, id, force)
	}
	if refusal != nil {
		c.JSON(http.StatusConflict, WorktreeRemovalRefusalPayload(*refusal))
		return
	}
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	h.respondWorktreeCleanup(c, scope.RegistryID, id, deleteBranch, force)
}

// RemoveDiscoveredWorktree deletes a Git-only checkout named by its listed path.
// No registry row owns it, so the caller only needs mutation authority. Refusals
// share the record removal 409 payload so clients reuse one force escalation.
func (h *BaseHandlers) RemoveDiscoveredWorktree(c *gin.Context) {
	scope, ok := h.worktreeWorkspaceScope(c)
	if !ok {
		return
	}
	var request contract.RemoveDiscoveredWorktreeRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("api: decode remove discovered worktree request: %w", err))
		return
	}
	selection, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	refusal, err := h.Worktrees.RemoveDiscovered(
		c.Request.Context(), scope.RegistryID, request.Path,
		worktree.RemoveDiscoveredOptions{
			ProfileID: selection.ProfileID, Force: request.Force, ExpectStale: request.ExpectStale,
		},
	)
	if refusal != nil {
		c.JSON(http.StatusConflict, WorktreeRemovalRefusalPayload(*refusal))
		return
	}
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	c.Status(http.StatusNoContent)
}

// DismissWorktree authorizes metadata cleanup without deleting files or history.
// The lifecycle service owns repeated-request and concurrent-state handling.
// Only an explicit delete_branch request touches Git, after the record is dismissed.
func (h *BaseHandlers) DismissWorktree(c *gin.Context) {
	scope, id, ok := h.worktreeRoute(c)
	if !ok {
		return
	}
	id, ok = h.worktreeMutationTarget(c, scope.RegistryID, id)
	if !ok {
		return
	}
	deleteBranch, ok := h.worktreeBoolQuery(c, worktreeDeleteBranchQuery)
	if !ok {
		return
	}
	force, ok := h.worktreeBoolQuery(c, "force")
	if !ok {
		return
	}
	if err := h.Worktrees.Dismiss(c.Request.Context(), scope.RegistryID, id); err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	h.respondWorktreeCleanup(c, scope.RegistryID, id, deleteBranch, force)
}

const worktreeDeleteBranchQuery = "delete_branch"

// respondWorktreeCleanup completes a successful removal or dismissal. Callers
// that did not opt into branch deletion keep the established 204 response.
func (h *BaseHandlers) respondWorktreeCleanup(c *gin.Context, workspaceID, id string, deleteBranch, force bool) {
	if !deleteBranch {
		c.Status(http.StatusNoContent)
		return
	}
	ctx, cancel := sessionChangeContext(c)
	defer cancel()
	branch, err := CleanupBranchOutcome(ctx, h.Worktrees, workspaceID, id, force)
	if err != nil {
		h.respondError(c, StatusForWorktreeError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.WorktreeCleanupResponse{Branch: branch})
}

func (h *BaseHandlers) worktreeWorkspaceScope(c *gin.Context) (workspaceScope, bool) {
	if h.Worktrees == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: worktree service is required"))
		return workspaceScope{}, false
	}
	return h.resolveWorkspaceScope(c)
}

func (h *BaseHandlers) worktreeRoute(c *gin.Context) (workspaceScope, string, bool) {
	scope, ok := h.worktreeWorkspaceScope(c)
	if !ok {
		return workspaceScope{}, "", false
	}
	id := strings.TrimSpace(c.Param("worktree_id"))
	if id == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("api: worktree_id path is required"))
		return workspaceScope{}, "", false
	}
	return scope, id, true
}

func (h *BaseHandlers) worktreeBoolQuery(c *gin.Context, key string) (bool, bool) {
	raw, exists := c.GetQuery(key)
	if !exists {
		return false, true
	}
	value, err := ParseOptionalBool(raw)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("api: invalid %s: %w", key, err))
		return false, false
	}
	return value, true
}
