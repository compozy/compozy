package core

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/sessionmove"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/internal/worktree"
)

func (h *BaseHandlers) AddComputerProject(c *gin.Context) {
	if p, remote := remotehost.PrincipalFromContext(c.Request.Context()); remote {
		RespondRemoteError(c, remotehost.OperatorRouteRejection(c.Request.URL.Path, p.Browser))
		return
	}
	if !projectOperator(c) || computers.CarriesClaimToken(c.Request) {
		c.AbortWithStatusJSON(http.StatusForbidden, contract.ErrorPayload{
			Code: "operator_only", Error: uilocale.FromRequest(c.Request).Text("native_placement_project_operator"),
		})
		return
	}
	var input contract.AddComputerProjectRequest
	if err := decodeStrictJSONBody(c, &input); err != nil || strings.TrimSpace(input.WorkspaceID) == "" {
		invalidComputerBody(c)
		return
	}
	if !h.computersReady(c) || !h.moveReady(c) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), worktree.MoveProjectTimeout+30*time.Second)
	defer cancel()
	ws, err := h.Workspaces.ResolveRegistration(ctx, input.WorkspaceID)
	if err != nil {
		h.respondError(c, StatusForWorkspaceError(err), err)
		return
	}
	if ws.ID != input.WorkspaceID || ws.ArchivedAt != nil {
		invalidComputerBody(c)
		return
	}
	target, err := h.Computers.Get(ctx, computerID(c))
	if err != nil {
		h.computerResult(c, 0, nil, err)
		return
	}
	result, key, err := h.MoveCoordinator.AddComputerProject(ctx, &target, ws.Name, ws.RootDir)
	if err != nil {
		respondProjectError(c, err, target.Name, ws.Name)
		return
	}
	status := http.StatusOK
	if result.Created != nil {
		if *result.Created {
			status = http.StatusCreated
		}
		if !h.readProjectCapacity(ctx, key, &result) {
			c.AbortWithStatusJSON(http.StatusBadGateway, contract.ErrorPayload{
				Code:  "computer_request_failed",
				Error: uilocale.FromRequest(c.Request).Text("native_placement_project_retry"),
			})
			return
		}
	}
	c.JSON(status, result)
}

func (h *BaseHandlers) readProjectCapacity(
	ctx context.Context,
	key string,
	result *contract.AddComputerProjectResponse,
) bool {
	var answer contract.HostCapacityResponse
	status, err := h.placementRPC(ctx, result.ComputerID, http.MethodPost, contract.HostCapacityPath,
		contract.HostCapacityRequest{RepositoryKey: key}, &answer)
	if err != nil || status != http.StatusOK || answer.State == "" || answer.State == "no_answer" ||
		answer.WorkspaceID != result.WorkspaceID {
		return false
	}
	missing := make([]contract.ComputerProjectMissing, 0, len(answer.Missing))
	for _, item := range answer.Missing {
		switch item.State {
		case hostAgentMissing, hostProviderMissing, hostModelMissing:
			missing = append(missing, contract.ComputerProjectMissing(item))
		}
	}
	result.Missing = &missing
	return true
}

func respondProjectError(c *gin.Context, err error, computer, project string) {
	failure := sessionmove.Failure(err)
	switch failure.Code {
	case "project_no_origin", "computer_not_ready", "remote_scope_denied", "move_clone_failed":
		failure.Message = uilocale.FromRequest(c.Request).Format("native_placement_"+failure.Code, map[string]string{
			placementComputerParam: computer, placementProjectParam: project,
			"scope": failure.Scope, placementMessageParam: failure.Message,
		})
	}
	c.AbortWithStatusJSON(FailureStatus(c, failure.Status, err), contract.ErrorPayload{
		Code: failure.Code, Error: failure.Message,
	})
}
