package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
)

type SubagentListQuery struct {
	Archived string
	Origin   string
	Status   string
	Limit    int
	Cursor   string
}

type sessionSubagentsClient interface {
	ListSessionSubagents(context.Context, string, SubagentListQuery) (contract.SubagentListPayload, error)
	GetSubagent(context.Context, string, string) (contract.SubagentPayload, error)
	CancelSubagent(context.Context, string, string, string) (contract.SubagentCancelPayload, error)
	DeleteSubagent(context.Context, string, string, bool, contract.SessionProcessPolicy) error
	SetSubagentArchived(context.Context, string, string, bool) (contract.SubagentPayload, error)
	RenameSubagent(context.Context, string, string, string) (contract.SubagentPayload, error)
}

var _ sessionSubagentsClient = (*daemonClient)(nil)

func (c *daemonClient) ListSessionSubagents(
	ctx context.Context,
	id string,
	query SubagentListQuery,
) (contract.SubagentListPayload, error) {
	var result contract.SubagentListPayload
	path, err := c.sessionScopedPath(ctx, id, "/subagents")
	if err != nil {
		return result, subagentClientError(err, "session_not_found", "Session "+id+" not found.")
	}
	values := url.Values{}
	if query.Archived != "" {
		values.Set("archived", query.Archived)
	}
	if query.Origin != "" {
		values.Set("origin", query.Origin)
	}
	if query.Status != "" {
		values.Set("status", query.Status)
	}
	if query.Cursor != "" {
		values.Set("cursor", query.Cursor)
	}
	if query.Limit != 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	err = c.doJSON(ctx, http.MethodGet, path, values, nil, &result)
	return result, subagentClientError(err, "session_not_found", "Session "+id+" not found.")
}

func (c *daemonClient) GetSubagent(ctx context.Context, workspaceID, id string) (contract.SubagentPayload, error) {
	var result contract.SubagentPayload
	if workspaceID == "" {
		return c.findSubagent(ctx, id)
	}
	path, err := subagentClientPath(workspaceID, id)
	if err != nil {
		return result, err
	}
	err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &result)
	return result, subagentClientError(err, "subagent_not_found", "subagent "+id+" not found")
}

func (c *daemonClient) CancelSubagent(
	ctx context.Context,
	workspaceID, id, reason string,
) (contract.SubagentCancelPayload, error) {
	var result contract.SubagentCancelPayload
	path, err := subagentClientPath(workspaceID, id)
	if err != nil {
		return result, err
	}
	err = c.doJSON(ctx, http.MethodPost, path+"/cancel", nil, contract.SubagentCancelRequest{Reason: reason}, &result)
	return result, subagentClientError(err, "subagent_not_found", "subagent "+id+" not found")
}

// DeleteSubagent permanently removes a delegated subagent and its child session.
// The daemon answers 204 with no body.
func (c *daemonClient) DeleteSubagent(
	ctx context.Context, workspaceID, id string, withChildren bool, policy contract.SessionProcessPolicy,
) error {
	path, err := subagentClientPath(workspaceID, id)
	if err != nil {
		return err
	}
	err = c.doJSON(ctx, http.MethodDelete, path, sessionDeleteQuery(withChildren, policy), nil, nil)
	return subagentMutationClientError(err)
}

func (c *daemonClient) SetSubagentArchived(
	ctx context.Context, workspaceID, id string, archive bool,
) (contract.SubagentPayload, error) {
	suffix := "/unarchive"
	if archive {
		suffix = "/archive"
	}
	return c.mutateSubagent(ctx, workspaceID, id, http.MethodPost, suffix, nil)
}

func (c *daemonClient) RenameSubagent(
	ctx context.Context, workspaceID, id, title string,
) (contract.SubagentPayload, error) {
	return c.mutateSubagent(ctx, workspaceID, id, http.MethodPatch, "", contract.SubagentRenameRequest{Title: title})
}

func (c *daemonClient) mutateSubagent(
	ctx context.Context, workspaceID, id, method, suffix string, request any,
) (contract.SubagentPayload, error) {
	var result contract.SubagentPayload
	path, err := subagentClientPath(workspaceID, id)
	if err != nil {
		return result, err
	}
	err = c.doJSON(ctx, method, path+suffix, nil, request, &result)
	return result, subagentMutationClientError(err)
}

func subagentMutationClientError(err error) error {
	if apiError, ok := errors.AsType[*daemonAPIError](err); ok && apiError.payload.Code != "" {
		return fmt.Errorf("%s: %w", apiError.payload.Code, err)
	}
	return err
}

func subagentClientPath(workspaceID, id string) (string, error) {
	workspaceID, err := requirePathValue("workspace_id", workspaceID)
	if err != nil {
		return "", err
	}
	id, err = requirePathValue("subagent_id", id)
	if err != nil {
		return "", err
	}
	return "/api/workspaces/" + url.PathEscape(workspaceID) + "/subagents/" + url.PathEscape(id), nil
}

func subagentClientError(err error, notFoundCode, notFoundMessage string) error {
	if err == nil {
		return nil
	}
	apiError, ok := errors.AsType[*daemonAPIError](err)
	if !ok {
		return err
	}
	if apiError.statusCode == http.StatusNotFound {
		return fmt.Errorf("%s: %s", notFoundCode, notFoundMessage)
	}
	if apiError.payload.Code != "" {
		return fmt.Errorf("%s: %s", apiError.payload.Code, apiError.payload.Error)
	}
	return err
}

// findSubagent resolves a globally unique ID through authorized workspace routes.
func (c *daemonClient) findSubagent(ctx context.Context, id string) (contract.SubagentPayload, error) {
	workspaces, err := c.ListWorkspaces(ctx)
	if err != nil {
		return contract.SubagentPayload{}, err
	}
	for _, workspace := range workspaces {
		path, err := subagentClientPath(workspace.ID, id)
		if err != nil {
			return contract.SubagentPayload{}, err
		}
		var row contract.SubagentPayload
		err = c.doJSON(ctx, http.MethodGet, path, nil, nil, &row)
		if err == nil {
			return row, nil
		}
		apiError, ok := errors.AsType[*daemonAPIError](err)
		if !ok || apiError.statusCode != http.StatusNotFound {
			return row, err
		}
	}
	return contract.SubagentPayload{}, fmt.Errorf("subagent_not_found: subagent %s not found", id)
}
