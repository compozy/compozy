package cli

import (
	"context"

	"errors"
	"fmt"

	"net/http"
	"net/url"
	"path/filepath"

	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type workspacePathNotRegisteredError struct {
	path string
}

func (e *workspacePathNotRegisteredError) Error() string {
	if e == nil {
		return "cli: workspace path is not registered"
	}
	return fmt.Sprintf("cli: workspace path %q is not registered", e.path)
}

func (c *daemonClient) CreateWorkspace(
	ctx context.Context,
	request WorkspaceCreateRequest,
) (WorkspaceRecord, error) {
	var response struct {
		Workspace WorkspaceRecord `json:"workspace"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/workspaces", nil, request, &response); err != nil {
		return WorkspaceRecord{}, err
	}
	return response.Workspace, nil
}

func (c *daemonClient) ListWorkspaces(ctx context.Context) ([]WorkspaceRecord, error) {
	var response struct {
		Workspaces []WorkspaceRecord `json:"workspaces"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/workspaces", nil, nil, &response); err != nil {
		return nil, err
	}
	return response.Workspaces, nil
}

func (c *daemonClient) GetWorkspace(ctx context.Context, ref string) (WorkspaceDetailRecord, error) {
	var response WorkspaceDetailRecord
	err := c.readWorkspace(ctx, ref, nil, &response)
	return response, err
}

func (c *daemonClient) GetWorkspaceRegistration(ctx context.Context, ref string) (WorkspaceRecord, error) {
	var response contract.WorkspaceResponse
	err := c.readWorkspace(ctx, ref, url.Values{"registration_only": {toolBoolTrue}}, &response)
	return response.Workspace, err
}

func (c *daemonClient) readWorkspace(ctx context.Context, ref string, query url.Values, response any) error {
	routeRef, err := c.workspaceRouteRef(ctx, ref)
	if err != nil {
		return err
	}
	segment := url.PathEscape(routeRef)
	if c.target.computerID != "" {
		// The remote router query-unescapes values when routing an escaped path.
		segment = strings.ReplaceAll(segment, "+", "%2B")
	}
	path := "/api/workspaces/" + segment
	return c.doJSON(ctx, http.MethodGet, path, query, nil, response)
}

func (c *daemonClient) workspaceRouteRef(ctx context.Context, ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", errWorkspaceReferenceRequired
	}
	if c.target.computerID != "" || !workspaceRefLooksLikePath(trimmed) {
		return trimmed, nil
	}
	target, err := canonicalCLIWorkspacePath(trimmed)
	if err != nil {
		return "", err
	}
	workspaces, err := c.ListWorkspaces(ctx)
	if err != nil {
		return "", fmt.Errorf("cli: list workspaces before resolving path %q: %w", target, err)
	}
	return nearestCLIWorkspaceRoute(target, workspaces)
}

func nearestCLIWorkspaceRoute(target string, workspaces []WorkspaceRecord) (string, error) {
	target, err := canonicalCLIWorkspacePath(target)
	if err != nil {
		return "", err
	}
	candidates := make([]workspacepkg.EnclosingRootCandidate, 0, len(workspaces))
	for _, workspace := range workspaces {
		root, err := canonicalCLIWorkspacePath(workspace.RootDir)
		if err != nil {
			continue
		}
		id := strings.TrimSpace(workspace.ID)
		if id == "" {
			continue
		}
		candidates = append(candidates, workspacepkg.EnclosingRootCandidate{ID: id, Root: root})
	}
	if nearest, ok := workspacepkg.SelectNearestEnclosingRoot(target, candidates); ok {
		return nearest.ID, nil
	}
	return "", &workspacePathNotRegisteredError{path: target}
}

func workspaceRefLooksLikePath(ref string) bool {
	return filepath.IsAbs(ref) ||
		strings.HasPrefix(ref, ".") ||
		strings.Contains(ref, string(filepath.Separator))
}

func canonicalCLIWorkspacePath(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", errors.New("cli: workspace path is required")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("cli: resolve workspace path %q: %w", path, err)
	}
	cleaned := filepath.Clean(abs)
	resolved, err := filepath.EvalSymlinks(cleaned)
	if err == nil {
		return resolved, nil
	}
	return "", fmt.Errorf("cli: resolve workspace path %q: %w", cleaned, err)
}

func (c *daemonClient) UpdateWorkspace(
	ctx context.Context,
	ref string,
	request WorkspaceUpdateRequest,
) (WorkspaceRecord, error) {
	var response struct {
		Workspace WorkspaceRecord `json:"workspace"`
	}
	path := "/api/workspaces/" + url.PathEscape(strings.TrimSpace(ref))
	if err := c.doJSON(ctx, http.MethodPatch, path, nil, request, &response); err != nil {
		return WorkspaceRecord{}, err
	}
	return response.Workspace, nil
}

func (c *daemonClient) DeleteWorkspace(ctx context.Context, ref string) error {
	path := "/api/workspaces/" + url.PathEscape(strings.TrimSpace(ref))
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil)
}

func (c *daemonClient) GetAgentSoul(
	ctx context.Context,
	name string,
	query AgentQuery,
) (AgentSoulRecord, error) {
	var response AgentSoulRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/soul"
	if err := c.doJSON(ctx, http.MethodGet, path, agentValues(query), nil, &response); err != nil {
		return AgentSoulRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) ValidateAgentSoul(
	ctx context.Context,
	name string,
	request AgentSoulValidateRequest,
) (AgentSoulRecord, error) {
	var response AgentSoulRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/soul/validate"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return AgentSoulRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) PutAgentSoul(
	ctx context.Context,
	name string,
	request AgentSoulPutRequest,
) (AgentSoulMutationRecord, error) {
	var response AgentSoulMutationRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/soul"
	if err := c.doJSON(ctx, http.MethodPut, path, nil, request, &response); err != nil {
		return AgentSoulMutationRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) DeleteAgentSoul(
	ctx context.Context,
	name string,
	request AgentSoulDeleteRequest,
) (AgentSoulMutationRecord, error) {
	var response AgentSoulMutationRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/soul"
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, request, &response); err != nil {
		return AgentSoulMutationRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) ListAgentSoulHistory(
	ctx context.Context,
	name string,
	request AgentSoulHistoryRequest,
) (AgentSoulHistoryRecord, error) {
	var response AgentSoulHistoryRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/soul/history"
	if err := c.doJSON(ctx, http.MethodGet, path, agentSoulHistoryValues(request), nil, &response); err != nil {
		return AgentSoulHistoryRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) RollbackAgentSoul(
	ctx context.Context,
	name string,
	request AgentSoulRollbackRequest,
) (AgentSoulMutationRecord, error) {
	var response AgentSoulMutationRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/soul/rollback"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return AgentSoulMutationRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) GetAgentHeartbeat(
	ctx context.Context,
	name string,
	query AgentQuery,
) (AgentHeartbeatRecord, error) {
	var response AgentHeartbeatRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat"
	if err := c.doJSON(ctx, http.MethodGet, path, agentValues(query), nil, &response); err != nil {
		return AgentHeartbeatRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) ValidateAgentHeartbeat(
	ctx context.Context,
	name string,
	request AgentHeartbeatValidateRequest,
) (AgentHeartbeatRecord, error) {
	var response AgentHeartbeatRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat/validate"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return AgentHeartbeatRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) PutAgentHeartbeat(
	ctx context.Context,
	name string,
	request AgentHeartbeatPutRequest,
) (AgentHeartbeatMutationRecord, error) {
	var response AgentHeartbeatMutationRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat"
	if err := c.doJSON(ctx, http.MethodPut, path, nil, request, &response); err != nil {
		return AgentHeartbeatMutationRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) DeleteAgentHeartbeat(
	ctx context.Context,
	name string,
	request AgentHeartbeatDeleteRequest,
) (AgentHeartbeatMutationRecord, error) {
	var response AgentHeartbeatMutationRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat"
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, request, &response); err != nil {
		return AgentHeartbeatMutationRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) ListAgentHeartbeatHistory(
	ctx context.Context,
	name string,
	request AgentHeartbeatHistoryRequest,
) (AgentHeartbeatHistoryRecord, error) {
	var response AgentHeartbeatHistoryRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat/history"
	if err := c.doJSON(ctx, http.MethodGet, path, agentHeartbeatHistoryValues(request), nil, &response); err != nil {
		return AgentHeartbeatHistoryRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) RollbackAgentHeartbeat(
	ctx context.Context,
	name string,
	request AgentHeartbeatRollbackRequest,
) (AgentHeartbeatMutationRecord, error) {
	var response AgentHeartbeatMutationRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat/rollback"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return AgentHeartbeatMutationRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) GetAgentHeartbeatStatus(
	ctx context.Context,
	name string,
	request AgentHeartbeatStatusRequest,
) (AgentHeartbeatStatusRecord, error) {
	var response AgentHeartbeatStatusRecord
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat/status"
	if err := c.doJSON(ctx, http.MethodGet, path, agentHeartbeatStatusValues(request), nil, &response); err != nil {
		return AgentHeartbeatStatusRecord{}, err
	}
	return response, nil
}

func (c *daemonClient) WakeAgentHeartbeat(
	ctx context.Context,
	name string,
	request AgentHeartbeatWakeRequest,
) (AgentHeartbeatWakeDecisionRecord, error) {
	var response contract.HeartbeatWakeResponse
	path := "/api/agents/" + url.PathEscape(strings.TrimSpace(name)) + "/heartbeat/wake"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, request, &response); err != nil {
		return AgentHeartbeatWakeDecisionRecord{}, err
	}
	return response.Decision, nil
}

func (c *daemonClient) ListArchivedWorkspaces(ctx context.Context) ([]WorkspaceRecord, error) {
	var response contract.WorkspacesResponse
	if err := c.doJSON(
		ctx,
		http.MethodGet,
		"/api/workspaces",
		url.Values{"archived": {toolBoolTrue}},
		nil,
		&response,
	); err != nil {
		return nil, err
	}
	return response.Workspaces, nil
}

func (c *daemonClient) SetWorkspaceArchived(ctx context.Context, ref string, archived bool) (WorkspaceRecord, error) {
	action := workspaceUnarchiveAction
	if archived {
		action = workspaceArchiveAction
	}
	var response contract.WorkspaceResponse
	path := "/api/workspaces/" + url.PathEscape(strings.TrimSpace(ref)) + "/" + action
	if err := c.doJSON(ctx, http.MethodPost, path, nil, nil, &response); err != nil {
		return WorkspaceRecord{}, err
	}
	return response.Workspace, nil
}
