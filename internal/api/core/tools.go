package core

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const (
	toolInvokeStatusCompleted = "completed"
	toolInvokeStatusCanceled  = "canceled"
	toolsetStatusExpanded     = "expanded"
	toolsetStatusDegraded     = "degraded"
)

// ListTools returns the operator-visible registry projection.
func (h *BaseHandlers) ListTools(c *gin.Context) {
	if h.Tools == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("tool registry is not configured"))
		return
	}
	scope, err := h.resolveOperatorToolScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	view := c.DefaultQuery("view", "full")
	if view != "summary" && view != "full" {
		h.respondToolError(c, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput, "", "Use view=summary or view=full.",
			toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid,
		))
		return
	}
	views, err := h.Tools.List(toolspkg.WithImmutableProjection(c.Request.Context()), scope)
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	h.writeToolList(c, views, view == "summary")
}

// SearchTools searches the operator-visible registry projection.
func (h *BaseHandlers) SearchTools(c *gin.Context) {
	req, ok := h.bindToolSearch(c)
	if !ok {
		return
	}
	if h.Tools == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("tool registry is not configured"))
		return
	}
	scope, err := h.resolveOperatorToolScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	scope = toolScopeFromSearch(scope, req)
	h.respondToolSearch(c, scope, req)
}

// GetTool returns one operator-visible tool projection.
func (h *BaseHandlers) GetTool(c *gin.Context) {
	if h.Tools == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("tool registry is not configured"))
		return
	}
	id, ok := h.toolIDParam(c)
	if !ok {
		return
	}
	scope, err := h.resolveOperatorToolScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	view, err := h.Tools.Get(c.Request.Context(), scope, id)
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.ToolResponse{Tool: ToolPayloadFromView(&view)})
}

// CreateToolApproval mints one daemon-memory approval reference for a concrete invocation. Only the operator
// can mint one.
func (h *BaseHandlers) CreateToolApproval(c *gin.Context) {
	if h.Tools == nil || h.ToolApprovals == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("tool approval service is not configured"))
		return
	}
	id, ok := h.toolIDParam(c)
	if !ok || !h.requireToolApprovalOperator(c, id) {
		return
	}
	var req contract.ToolApprovalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondToolError(c, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			id,
			fmt.Sprintf("%s: decode tool approval request: %v", h.transportName(), err),
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		))
		return
	}
	scope, err := h.resolveOperatorToolScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	effectiveScope, err := approvalScopeFromRequest(scope, req)
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	scope = effectiveScope
	if _, err := h.Tools.Get(c.Request.Context(), scope, id); err != nil {
		h.respondToolError(c, err)
		return
	}
	grant, err := h.ToolApprovals.CreateToolApproval(c.Request.Context(), scope, toolspkg.ApprovalTokenRequest{
		ToolID:      id,
		SessionID:   scope.SessionID,
		WorkspaceID: scope.WorkspaceID,
		AgentName:   scope.AgentName,
		Input:       cloneRawMessage(req.Input),
		InputDigest: req.InputDigest,
	})
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	c.JSON(http.StatusCreated, contract.ToolApprovalResponse{Approval: contract.ToolApprovalPayload{
		ApprovalToken: grant.ApprovalToken,
		ExpiresAt:     grant.ExpiresAt,
		ToolID:        grant.ToolID,
		InputDigest:   grant.InputDigest,
	}})
}

func (h *BaseHandlers) allowToolPrincipal(c *gin.Context, id toolspkg.ToolID) bool {
	switch id {
	case toolspkg.ToolIDSessionComputerMoveStart,
		toolspkg.ToolIDSessionComputerMoveCancel,
		toolspkg.ToolIDSessionComputerMoveConfirm:
		return h.moveOperator(c)
	case toolspkg.ToolIDSessionComputerMoveReleaseCheckout:
		return h.releaseCheckoutPrincipal(c, remoteproto.ScopeFilesW)
	default:
		return true
	}
}

// InvokeTool dispatches a concrete tool invocation through the registry.
func (h *BaseHandlers) InvokeTool(c *gin.Context) {
	id, ok := h.toolIDParam(c)
	if !ok || !h.allowToolPrincipal(c, id) {
		return
	}
	req, caller, ok := h.bindToolInvoke(c, id)
	if !ok {
		return
	}
	call, err := toolspkg.UnwrapRouterCall(toolspkg.CallRequest{
		ToolID:               id,
		Input:                cloneRawMessage(req.Input),
		ToolCallID:           req.ToolCallID,
		TurnID:               req.TurnID,
		CorrelationID:        req.CorrelationID,
		SensitiveInputFields: append([]string(nil), req.SensitiveInputFields...),
		ApprovalToken:        req.ApprovalToken,
	})
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	if call.RoutedBy != "" && !h.allowToolPrincipal(c, call.ToolID) {
		return
	}
	if h.Tools == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("tool registry is not configured"))
		return
	}
	scope, err := h.resolveOperatorToolScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	switch call.ToolID {
	case toolspkg.ToolIDSessionPrompt, toolspkg.ToolIDSessionToolGrantList, toolspkg.ToolIDSessionToolGrantRevoke:
		scope.ActorKind = string(workspaceaccess.OriginFromContext(c.Request.Context()).Kind)
	}
	scope.SessionID = firstNonEmpty(req.SessionID, scope.SessionID)
	scope.WorkspaceID = firstNonEmpty(req.WorkspaceID, scope.WorkspaceID)
	scope.AgentName = firstNonEmpty(req.AgentName, scope.AgentName)
	if caller != nil && !h.bindAgentDestination(c, &scope, call, caller) {
		return
	}
	call.SessionID = scope.SessionID
	call.WorkspaceID = scope.WorkspaceID
	call.AgentName = scope.AgentName
	result, err := h.Tools.Call(c.Request.Context(), scope, call)
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	response := contract.ToolInvokeResponse{
		ToolID:     id,
		Status:     toolInvokeStatusCompleted,
		Result:     result,
		Truncated:  result.Truncated,
		DurationMS: result.DurationMS,
		Events:     []contract.ToolCallEventPayload{},
	}
	if result.ComputerID != "" {
		response.Meta = &contract.ToolInvokeMetadata{ComputerID: result.ComputerID}
	}
	c.JSON(http.StatusOK, response)
}

// ListSessionTools returns the session/model-callable projection.
func (h *BaseHandlers) ListSessionTools(c *gin.Context) {
	if h.Tools == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("tool registry is not configured"))
		return
	}
	routeScope, routeSessionID, _, ok := h.routeSessionInWorkspace(c)
	if !ok {
		return
	}
	scope := h.sessionToolScope(c, routeScope.ID, routeSessionID)
	views, err := h.Tools.List(c.Request.Context(), scope)
	if err != nil {
		h.respondToolError(c, err)
		return
	}
	c.JSON(
		http.StatusOK,
		contract.ToolsResponse{Tools: ToolPayloadsFromViews(views), Count: len(views), Total: len(views)},
	)
}

// SearchSessionTools searches only within the session/model-callable projection.
func (h *BaseHandlers) SearchSessionTools(c *gin.Context) {
	req, ok := h.bindToolSearch(c)
	if !ok {
		return
	}
	if h.Tools == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("tool registry is not configured"))
		return
	}
	routeScope, routeSessionID, _, ok := h.routeSessionInWorkspace(c)
	if !ok {
		return
	}
	scope := h.sessionToolScope(c, routeScope.ID, routeSessionID)
	if reqWorkspaceID := strings.TrimSpace(
		req.WorkspaceID,
	); reqWorkspaceID != "" &&
		reqWorkspaceID != scope.WorkspaceID {
		h.respondError(c, http.StatusBadRequest, errors.New("workspace_id does not match path"))
		return
	}
	if reqSessionID := strings.TrimSpace(req.SessionID); reqSessionID != "" && reqSessionID != scope.SessionID {
		h.respondError(c, http.StatusBadRequest, errors.New("session_id does not match path"))
		return
	}
	scope.AgentName = firstNonEmpty(req.AgentName, scope.AgentName)
	h.respondToolSearch(c, scope, req)
}

// ToolPayloadsFromViews converts registry views into public DTOs.
func ToolPayloadsFromViews(views []toolspkg.ToolView) []contract.ToolPayload {
	payloads := make([]contract.ToolPayload, 0, len(views))
	for i := range views {
		payloads = append(payloads, ToolPayloadFromView(&views[i]))
	}
	return payloads
}

// ToolPayloadFromView converts one registry view into a public DTO.
func ToolPayloadFromView(view *toolspkg.ToolView) contract.ToolPayload {
	return contract.ToolPayload{
		Descriptor:   toolDescriptorPayload(&view.Descriptor),
		Availability: toolAvailabilityPayload(view.Availability),
		Decision:     toolDecisionPayload(view.Decision),
	}
}

// ToolsetPayloadsFromViews converts toolset projections into public DTOs.
func ToolsetPayloadsFromViews(views []toolspkg.ToolsetView) []contract.ToolsetPayload {
	payloads := make([]contract.ToolsetPayload, 0, len(views))
	for i := range views {
		payloads = append(payloads, ToolsetPayloadFromView(views[i]))
	}
	return payloads
}

// ToolsetPayloadFromView converts one toolset projection into a public DTO.
func ToolsetPayloadFromView(view toolspkg.ToolsetView) contract.ToolsetPayload {
	status := toolsetStatusExpanded
	if len(view.ReasonCodes) > 0 {
		status = toolsetStatusDegraded
	}
	return contract.ToolsetPayload{
		ID:            view.Toolset.ID,
		Tools:         append([]string(nil), view.Toolset.Tools...),
		Toolsets:      append([]toolspkg.ToolsetID(nil), view.Toolset.Toolsets...),
		ExpandedTools: append([]toolspkg.ToolID(nil), view.ExpandedTools...),
		Status:        status,
		ReasonCodes:   append([]toolspkg.ReasonCode(nil), view.ReasonCodes...),
	}
}

// toolDescriptorPayload detaches registry-owned descriptor data from transport DTOs.
func toolDescriptorPayload(d *toolspkg.Descriptor) contract.ToolDescriptorPayload {
	presentation := d.Presentation()
	metadata := d.ExecutionMetadata()
	return contract.ToolDescriptorPayload{
		Access:              string(toolspkg.AccessOf(*d)),
		CheckInWritable:     d.CheckInWritable(),
		ToolID:              d.ID,
		Backend:             toolBackendPayload(d.Backend),
		DisplayTitle:        presentation.DisplayTitle,
		FriendlyVerb:        presentation.FriendlyVerb,
		Preview:             presentation.Preview,
		Description:         d.Description,
		InputSchema:         cloneRawMessage(d.InputSchema),
		OutputSchema:        cloneRawMessage(d.OutputSchema),
		OutputViews:         metadata.OutputViews,
		InputSchemaDigest:   d.InputSchemaDigest,
		OutputSchemaDigest:  d.OutputSchemaDigest,
		Source:              toolSourcePayload(d.Source),
		Visibility:          d.Visibility,
		Risk:                d.Risk,
		RemoteScope:         metadata.RemoteScope,
		ReadOnly:            d.ReadOnly,
		Destructive:         d.Destructive,
		OpenWorld:           d.OpenWorld,
		RequiresInteraction: d.RequiresInteraction,
		ConcurrencySafe:     d.ConcurrencySafe,
		MaxResultBytes:      metadata.MaxResultBytes,
		Toolsets:            append([]toolspkg.ToolsetID(nil), d.Toolsets...),
		Tags:                append([]string(nil), d.Tags...),
		SearchHints:         append([]string(nil), d.SearchHints...),
	}
}

// toolBackendPayload preserves backend routing metadata without exposing registry internals.
func toolBackendPayload(backend toolspkg.BackendRef) contract.ToolBackendRefPayload {
	return contract.ToolBackendRefPayload{
		Kind:                 backend.Kind,
		ExtensionID:          backend.ExtensionID,
		Handler:              backend.Handler,
		MCPServer:            backend.MCPServer,
		MCPTool:              backend.MCPTool,
		NativeName:           backend.NativeName,
		RequiresCapabilities: append([]string(nil), backend.RequiresCapabilities...),
	}
}

// toolSourcePayload carries provenance fields needed for operator audits.
func toolSourcePayload(source toolspkg.SourceRef) contract.ToolSourceRefPayload {
	return contract.ToolSourceRefPayload{
		Kind:            source.Kind,
		Owner:           source.Owner,
		RawServerName:   source.RawServerName,
		RawToolName:     source.RawToolName,
		ResourceID:      source.ResourceID,
		ResourceVersion: source.ResourceVersion,
		WorkspaceID:     source.WorkspaceID,
		Scope:           source.Scope,
	}
}

// toolAvailabilityPayload keeps availability reasons stable across transports.
func toolAvailabilityPayload(availability toolspkg.Availability) contract.ToolAvailabilityPayload {
	return contract.ToolAvailabilityPayload{
		Registered:  availability.Registered,
		Enabled:     availability.Enabled,
		Available:   availability.Available,
		Authorized:  availability.Authorized,
		Executable:  availability.Executable,
		Conflicted:  availability.Conflicted,
		ReasonCodes: append([]toolspkg.ReasonCode(nil), availability.ReasonCodes...),
	}
}

// toolDecisionPayload exposes policy outcomes without sharing mutable registry state.
func toolDecisionPayload(decision toolspkg.EffectiveToolDecision) contract.ToolPolicyDecisionPayload {
	return contract.ToolPolicyDecisionPayload{
		VisibleToOperator:    decision.VisibleToOperator,
		VisibleToSession:     decision.VisibleToSession,
		Callable:             decision.Callable,
		ApprovalRequired:     decision.ApprovalRequired,
		SystemPermissionMode: decision.SystemPermissionMode,
		SessionPolicyResult:  decision.SessionPolicyResult,
		AgentPolicyResult:    decision.AgentPolicyResult,
		RegistryPolicyResult: decision.RegistryPolicyResult,
		SourcePolicyResult:   decision.SourcePolicyResult,
		AvailabilityResult:   decision.AvailabilityResult,
		HookResult:           decision.HookResult,
		ReasonCodes:          append([]toolspkg.ReasonCode(nil), decision.ReasonCodes...),
	}
}

// bindToolSearch normalizes malformed search input into the shared tool error contract.
func (h *BaseHandlers) bindToolSearch(c *gin.Context) (contract.ToolSearchRequest, bool) {
	var req contract.ToolSearchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondToolError(c, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			"",
			fmt.Sprintf("%s: decode tool search request: %v", h.transportName(), err),
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
			toolspkg.ReasonSchemaInvalid,
		))
		return contract.ToolSearchRequest{}, false
	}
	return req, true
}

// toolIDParam validates route IDs before they reach registry lookups.
func (h *BaseHandlers) toolIDParam(c *gin.Context) (toolspkg.ToolID, bool) {
	id := toolspkg.ToolID(strings.TrimSpace(c.Param("id")))
	if err := id.Validate(); err != nil {
		h.respondToolError(c, err)
		return "", false
	}
	return id, true
}

// sessionToolScope anchors session projections to the resolved route workspace and session IDs.
func (h *BaseHandlers) sessionToolScope(c *gin.Context, workspaceID string, sessionID string) toolspkg.Scope {
	return toolspkg.Scope{
		WorkspaceID: strings.TrimSpace(workspaceID),
		SessionID:   strings.TrimSpace(sessionID),
		AgentName:   strings.TrimSpace(c.Query("agent_name")),
	}
}

// toolScopeFromSearch lets request bodies narrow default scope without losing route context.
func toolScopeFromSearch(scope toolspkg.Scope, req contract.ToolSearchRequest) toolspkg.Scope {
	scope.WorkspaceID = firstNonEmpty(req.WorkspaceID, scope.WorkspaceID)
	scope.SessionID = firstNonEmpty(req.SessionID, scope.SessionID)
	scope.AgentName = firstNonEmpty(req.AgentName, scope.AgentName)
	return scope
}

func approvalScopeFromRequest(
	scope toolspkg.Scope,
	req contract.ToolApprovalRequest,
) (toolspkg.Scope, error) {
	sessionID, err := approvalScopeField("session_id", scope.SessionID, req.SessionID)
	if err != nil {
		return toolspkg.Scope{}, err
	}
	workspaceID, err := approvalScopeField("workspace_id", scope.WorkspaceID, req.WorkspaceID)
	if err != nil {
		return toolspkg.Scope{}, err
	}
	agentName, err := approvalScopeField("agent_name", scope.AgentName, req.AgentName)
	if err != nil {
		return toolspkg.Scope{}, err
	}
	scope.SessionID = sessionID
	scope.WorkspaceID = workspaceID
	scope.AgentName = agentName
	return scope, nil
}

func approvalScopeField(field string, scoped string, requested string) (string, error) {
	scoped = strings.TrimSpace(scoped)
	requested = strings.TrimSpace(requested)
	if scoped != "" && requested != "" && requested != scoped {
		return "", toolspkg.NewValidationError(
			field,
			toolspkg.ReasonApprovalTokenMismatch,
			field+" does not match approval scope",
		)
	}
	if requested != "" {
		return requested, nil
	}
	return scoped, nil
}
