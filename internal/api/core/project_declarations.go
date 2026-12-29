package core

import (
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/gin-gonic/gin"
)

func projectOperator(c *gin.Context) bool {
	_, app := AppTokenFromContext(c.Request.Context())
	return !app && session.ActingRemoteCaller(c.Request.Context()) == nil &&
		!hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) &&
		strings.TrimSpace(c.GetHeader(agentidentity.HeaderShellSession)) == ""
}

func (h *BaseHandlers) recordProjectAgentWrite(
	c *gin.Context,
	workspaceID, profileName string,
	before *compozyconfig.AgentDef,
	after compozyconfig.AgentDef,
	result *contract.AgentResponse,
) {
	recorder, ok := h.Settings.(settingspkg.ProjectAgentRecorder)
	if !ok || workspaceID == "" || !projectOperator(c) {
		return
	}
	if err := recorder.RecordProjectAgentWrite(
		h.settingsMutationContext(c),
		workspaceID,
		profileName,
		before,
		after,
	); err != nil {
		result.WarningCodes = append(make([]string, len(result.Warnings)), "project_agent_approval_failed")
		result.Warnings = append(result.Warnings, "CompozyOS saved the agent. Review its project approval in Settings.")
	}
}

func projectDeclarationPayload(item settingspkg.ProjectDeclaration) contract.ProjectDeclarationPayload {
	details := make([]contract.ProjectDeclarationDetail, len(item.Details))
	for i, detail := range item.Details {
		details[i] = contract.ProjectDeclarationDetail{Field: detail.Field, Value: detail.Value}
	}
	return contract.ProjectDeclarationPayload{
		ID: item.ID, Kind: item.Kind, Source: item.Source, Name: item.Name, Details: details,
		State: item.State, Active: item.Active, Digest: item.Digest, ApprovedAt: item.ApprovedAt,
	}
}

func (h *BaseHandlers) declarationService(
	c *gin.Context,
	workspaceID string,
) (settingspkg.ProjectDeclarationService, bool) {
	if strings.TrimSpace(workspaceID) == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("workspace_id is required"))
		return nil, false
	}
	service, ok := h.Settings.(settingspkg.ProjectDeclarationService)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errSettingsServiceUnavailable)
	}
	return service, ok
}

func (h *BaseHandlers) ListProjectDeclarations(c *gin.Context) {
	workspaceID := c.Query("workspace_id")
	service, ok := h.declarationService(c, workspaceID)
	if !ok {
		return
	}
	items, err := service.ListProjectDeclarations(c.Request.Context(), workspaceID, c.Query("profile"))
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}
	result := contract.ProjectDeclarationsResponse{Declarations: make([]contract.ProjectDeclarationPayload, len(items))}
	for i, item := range items {
		result.Declarations[i] = projectDeclarationPayload(item)
	}
	c.JSON(http.StatusOK, result)
}

func (h *BaseHandlers) ChangeProjectDeclarationApproval(c *gin.Context) {
	if !projectOperator(c) {
		h.respondError(c, http.StatusForbidden, &settingspkg.ProjectDeclarationError{
			Code: "project_declaration_operator_only", Message: "Only the operator can change project approvals.",
		})
		return
	}
	var body contract.ProjectDeclarationApprovalRequest
	revoke := c.Request.Method == http.MethodDelete
	if revoke {
		body.WorkspaceID = c.Query("workspace_id")
		body.Profile = c.Query("profile")
	} else {
		if err := decodeStrictJSONBody(c, &body); err != nil {
			h.respondError(c, http.StatusBadRequest, err)
			return
		}
		if strings.TrimSpace(body.Digest) == "" {
			h.respondError(c, http.StatusBadRequest, errors.New("digest is required"))
			return
		}
	}
	service, ok := h.declarationService(c, body.WorkspaceID)
	if !ok {
		return
	}
	ctx, id := h.settingsMutationContext(c), c.Param("id")
	var item settingspkg.ProjectDeclaration
	var err error
	if revoke {
		item, err = service.RevokeProjectDeclaration(ctx, body.WorkspaceID, body.Profile, id)
	} else {
		item, err = service.ApproveProjectDeclaration(ctx, body.WorkspaceID, body.Profile, id, body.Digest)
	}
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.ProjectDeclarationResponse{Declaration: projectDeclarationPayload(item)})
}
