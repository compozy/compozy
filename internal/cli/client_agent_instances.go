package cli

import (
	"context"
	"net/http"
	"net/url"

	"github.com/compozy/compozy/internal/api/contract"
)

type agentInstancesClient interface {
	ListAgentInstances(context.Context, url.Values) (contract.AgentInstanceListResponse, error)
	CreateAgentInstance(context.Context, contract.AgentInstanceCreateRequest) (contract.AgentInstanceResponse, error)
	AdoptAgentInstance(context.Context, contract.AgentInstanceAdoptRequest) (contract.AgentInstanceResponse, error)
	MutateAgentInstance(context.Context, string, string) (contract.AgentInstanceResponse, error)
	AgentInstanceReports(context.Context, string, url.Values) (contract.AgentInstanceReportsResponse, error)
}

var _ agentInstancesClient = (*daemonClient)(nil)

func (c *daemonClient) ListAgentInstances(
	ctx context.Context,
	query url.Values,
) (contract.AgentInstanceListResponse, error) {
	var result contract.AgentInstanceListResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-instances", query, nil, &result)
	return result, err
}

func (c *daemonClient) CreateAgentInstance(
	ctx context.Context,
	body contract.AgentInstanceCreateRequest,
) (contract.AgentInstanceResponse, error) {
	var result contract.AgentInstanceResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent-instances", nil, body, &result)
	return result, err
}

func (c *daemonClient) AdoptAgentInstance(
	ctx context.Context,
	body contract.AgentInstanceAdoptRequest,
) (contract.AgentInstanceResponse, error) {
	var result contract.AgentInstanceResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/agent-instances/adopt", nil, body, &result)
	return result, err
}

func (c *daemonClient) MutateAgentInstance(
	ctx context.Context,
	id, action string,
) (contract.AgentInstanceResponse, error) {
	var result contract.AgentInstanceResponse
	method, path := http.MethodPost, "/api/agent-instances/"+url.PathEscape(id)
	switch action {
	case workspaceArchiveAction:
		method = http.MethodDelete
	case configShowKey:
		method = http.MethodGet
	default:
		path += "/" + action
	}
	var response any = &result
	if action == workspaceArchiveAction {
		response = nil
	}
	err := c.doJSON(ctx, method, path, nil, nil, response)
	return result, err
}

func (c *daemonClient) AgentInstanceReports(
	ctx context.Context,
	id string,
	query url.Values,
) (contract.AgentInstanceReportsResponse, error) {
	var result contract.AgentInstanceReportsResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/agent-instances/"+url.PathEscape(id)+"/reports", query, nil, &result)
	return result, err
}

type agentInstanceChecksClient interface {
	CheckAgentInstance(
		context.Context,
		string,
		contract.AgentInstanceCheckRequest,
	) (contract.AgentInstanceCheckResponse, error)
	SetAgentInstanceChecks(context.Context, string, bool) (contract.AgentInstanceResponse, error)
}

type agentInstanceBudgetClient interface {
	SetAgentInstanceDailyBudget(context.Context, string, contract.AgentInstanceDailyBudgetInput) (
		contract.AgentInstanceResponse, error)
}

var _ agentInstanceBudgetClient = (*daemonClient)(nil)

func (c *daemonClient) SetAgentInstanceDailyBudget(
	ctx context.Context, id string, input contract.AgentInstanceDailyBudgetInput,
) (contract.AgentInstanceResponse, error) {
	var result contract.AgentInstanceResponse
	err := c.doJSON(ctx, http.MethodPatch, "/api/agent-instances/"+url.PathEscape(id), nil,
		contract.AgentInstanceUpdateRequest{DailyBudget: &input}, &result)
	return result, err
}

var _ agentInstanceChecksClient = (*daemonClient)(nil)

func (c *daemonClient) CheckAgentInstance(
	ctx context.Context,
	id string,
	request contract.AgentInstanceCheckRequest,
) (contract.AgentInstanceCheckResponse, error) {
	var result contract.AgentInstanceCheckResponse
	err := c.doJSON(
		ctx,
		http.MethodPost,
		"/api/agent-instances/"+url.PathEscape(id)+"/check",
		nil,
		request,
		&result,
	)
	return result, err
}

func (c *daemonClient) SetAgentInstanceChecks(
	ctx context.Context,
	id string,
	enabled bool,
) (contract.AgentInstanceResponse, error) {
	var result contract.AgentInstanceResponse
	err := c.doJSON(
		ctx,
		http.MethodPatch,
		"/api/agent-instances/"+url.PathEscape(id),
		nil,
		contract.AgentInstanceUpdateRequest{ChecksEnabled: &enabled},
		&result,
	)
	return result, err
}

// agentInstanceMainClearer clears one session conversation in its workspace scope.
type agentInstanceMainClearer interface {
	ClearSessionConversation(ctx context.Context, workspaceRef, sessionID string) (SessionRecord, error)
}

var _ agentInstanceMainClearer = (*daemonClient)(nil)

// ClearSessionConversation restarts a session with a fresh conversation under the same id.
func (c *daemonClient) ClearSessionConversation(
	ctx context.Context,
	workspaceRef, sessionID string,
) (SessionRecord, error) {
	workspace, err := requirePathValue("workspace_id", workspaceRef)
	if err != nil {
		return SessionRecord{}, err
	}
	target, err := requirePathValue("session_id", sessionID)
	if err != nil {
		return SessionRecord{}, err
	}
	var response contract.SessionResponse
	path := "/api/workspaces/" + url.PathEscape(workspace) + "/sessions/" + url.PathEscape(target) + "/clear"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, nil, &response); err != nil {
		return SessionRecord{}, err
	}
	return response.Session, nil
}
