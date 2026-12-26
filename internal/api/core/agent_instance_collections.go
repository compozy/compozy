package core

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	profilepkg "github.com/compozy/compozy/internal/profile"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) instanceReady(c *gin.Context) bool {
	if h.AgentInstances == nil || h.AgentInstances.Service == nil {
		h.respondError(c, 503, errors.New("agent instances unavailable"))
		return false
	}
	return true
}

// userScopeWorkspaceRef names the User scope: a Global instance.
const userScopeWorkspaceRef = "@user"

func (h *BaseHandlers) CreateAgentInstance(c *gin.Context) {
	if !h.instanceReady(c) {
		return
	}
	var request contract.AgentInstanceCreateRequest
	if err := decodeAuthoredJSONBody(c, &request, false); err != nil {
		h.respondError(c, 422, err)
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok || !h.admitInstanceApproval(c, actor, "create") {
		return
	}
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	// A Global instance has no workspace to resolve; the service validates the definition.
	workspaceID := ""
	if request.Workspace != userScopeWorkspaceRef {
		target, err := h.resolveAuthoredAgentTargetForRequest(c, request.Workspace, request.Agent)
		if err != nil {
			h.respondError(c, 422, err)
			return
		}
		workspaceID = target.sessionWorkspaceID
	}
	instance, created, err := h.AgentInstances.Service.Create(
		c.Request.Context(),
		agentinstance.CreateRequest{
			Agent:     request.Agent,
			Workspace: workspaceID,
			Profile:   scope.ProfileID,
			Actor:     actor,
		},
	)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	payload, err := h.AgentInstances.Payload(c.Request.Context(), instance)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	payload.Created = created
	c.JSON(status, contract.AgentInstanceResponse{Instance: payload})
}
func (h *BaseHandlers) AdoptAgentInstance(c *gin.Context) {
	if !h.instanceReady(c) {
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	if !actor.Operator {
		h.instanceError(c, agentinstance.ErrForbidden)
		return
	}
	var request contract.AgentInstanceAdoptRequest
	if err := decodeAuthoredJSONBody(c, &request, false); err != nil {
		h.respondError(c, 422, err)
		return
	}
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	info, err := h.Sessions.Status(c.Request.Context(), request.SessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	instance, err := h.AgentInstances.Service.Adopt(
		c.Request.Context(),
		agentinstance.AdoptRequest{
			Agent:     request.Agent,
			Workspace: info.WorkspaceID,
			Profile:   scope.ProfileID,
			Actor:     actor,
			SessionID: request.SessionID,
		},
	)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	payload, err := h.AgentInstances.Payload(c.Request.Context(), instance)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(201, contract.AgentInstanceResponse{Instance: payload})
}
func (h *BaseHandlers) ListAgentInstances(c *gin.Context) {
	if !h.instanceReady(c) {
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	all, err := parseBoolQuery(c, "all_workspaces")
	if err != nil {
		h.respondError(c, 422, err)
		return
	}
	peers, err := parseBoolQuery(c, "peers")
	if err != nil {
		h.respondError(c, 422, err)
		return
	}
	if peers && c.Query("workspace") == "" {
		all = true
	}
	if all && !peers && !h.requireOperatorOrGrantedAgent(c, "agent instances") {
		return
	}
	query, err := h.agentInstanceListQuery(c, scope, all)
	if err != nil {
		h.respondError(c, 422, err)
		return
	}
	query.IncludeArchived = !peers && query.State == queryFilterArchivedValue
	var result contract.AgentInstanceListResponse
	if peers {
		result, err = h.AgentInstances.PeersPage(c.Request.Context(), query, actor, h.WorkspaceAccess, "")
	} else {
		result, err = h.AgentInstances.ListPage(c.Request.Context(), query, actor)
	}
	if err != nil {
		h.instanceError(c, err)
		return
	}

	c.JSON(200, result)
}

func (h *BaseHandlers) allowAgentDefinitionDeletion(c *gin.Context, profileID, workspaceID, name string) bool {
	if h.AgentInstances == nil || h.AgentInstances.Store == nil {
		return true
	}
	query := agentinstance.ListQuery{
		ProfileID:     profileID,
		WorkspaceID:   workspaceID,
		AllWorkspaces: workspaceID == "",
		Limit:         100,
	}
	for {
		rows, err := h.AgentInstances.Store.List(c.Request.Context(), query)
		if err != nil {
			h.instanceError(c, err)
			return false
		}
		for _, instance := range rows {
			if instance.AgentName == name {
				c.JSON(
					http.StatusConflict,
					contract.ErrorPayload{Error: "agent_has_instances", Code: "agent_has_instances"},
				)
				return false
			}
		}
		if len(rows) < query.Limit {
			return true
		}
		query.AfterID = rows[len(rows)-1].ID
	}
}

// ResolveInstanceWorkspace gives the workspace ID of a reference. The global agents and an empty reference
// have none.
func (h *BaseHandlers) ResolveInstanceWorkspace(ctx context.Context, ref string) (string, error) {
	if ref == "" || ref == userScopeWorkspaceRef {
		return "", nil
	}
	resolved, err := h.Workspaces.Resolve(ctx, ref)
	if workspacepkg.IsRootUnavailable(err) {
		// The stored agents and their history stay readable without the folder.
		registered, getErr := h.Workspaces.Get(ctx, ref)
		return registered.ID, getErr
	}
	return resolved.ID, err
}

func (h *BaseHandlers) agentInstanceListQuery(
	c *gin.Context,
	scope profilepkg.ReadScope,
	all bool,
) (agentinstance.ListQuery, error) {
	workspaceID, err := h.ResolveInstanceWorkspace(c.Request.Context(), c.Query("workspace"))
	if err != nil {
		return agentinstance.ListQuery{}, err
	}
	limit := 50
	if value := c.Query("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			return agentinstance.ListQuery{}, errors.New("limit must be from 1 to 100")
		}
		limit = parsed
	}
	return agentinstance.ListQuery{
		ProfileID: scope.ProfileID, AllProfiles: scope.AllProfiles,
		WorkspaceID: workspaceID, AllWorkspaces: all, AfterID: c.Query("cursor"),
		AgentName: c.Query("agent"), State: c.Query("state"), Limit: limit,
	}, nil
}
