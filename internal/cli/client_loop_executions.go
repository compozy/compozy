package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	loopExecutionNotFoundCode       = "loop_execution_not_found"
	loopExecutionResultNotFoundCode = "loop_execution_result_not_found"
)

type loopExecutionClient interface {
	ListLoopExecutions(context.Context, string, LoopExecutionsQuery) (execution.List, error)
	GetLoopExecution(context.Context, string, string, string) (execution.Detail, error)
	ReadLoopExecutionResult(context.Context, string, string, string, int64, int64) (execution.ResultPage, error)
}

var _ loopExecutionClient = (*daemonClient)(nil)

type LoopExecutionsQuery struct {
	RunID         string
	NodeID        string
	Kinds         []string
	Status        string
	Cursor        string
	Limit         int
	AllWorkspaces bool
}

func (c *daemonClient) ListLoopExecutions(
	ctx context.Context,
	workspaceID string,
	query LoopExecutionsQuery,
) (execution.List, error) {
	values := url.Values{}
	setLoopListQueryValue(values, loopNodeIDJSONKey, query.NodeID)
	setLoopListQueryValue(values, automationStatusKey, query.Status)
	setLoopListQueryValue(values, "cursor", query.Cursor)
	for _, kind := range trimNonEmptyStrings(query.Kinds) {
		values.Add(cliKindKey, kind)
	}
	values.Set(listLimitField, strconv.Itoa(query.Limit))
	path := "/api/loop-executions"
	switch {
	case query.AllWorkspaces:
		values.Set("all_workspaces", toolBoolTrue)
		setLoopListQueryValue(values, agentKernelRunIDKey, query.RunID)
	case strings.TrimSpace(query.RunID) == "":
		values.Add(cliWorkspaceIDKey, workspaceID)
	default:
		path = loopRunPath(workspaceID, query.RunID) + "/executions"
	}
	var response contract.LoopExecutionsResponse
	if err := c.doJSON(ctx, http.MethodGet, path, values, nil, &response); err != nil {
		return execution.List{}, err
	}
	return response, nil
}

func (c *daemonClient) GetLoopExecution(
	ctx context.Context,
	workspaceID string,
	runID string,
	executionID string,
) (execution.Detail, error) {
	var response contract.LoopExecutionResponse
	path := loopExecutionPath(workspaceID, runID, executionID)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return execution.Detail{}, err
	}
	return response, nil
}

func (c *daemonClient) ReadLoopExecutionResult(
	ctx context.Context,
	workspaceID string,
	runID string,
	executionID string,
	offset int64,
	limit int64,
) (execution.ResultPage, error) {
	values := url.Values{
		loopExecutionOffsetKey: {strconv.FormatInt(offset, 10)},
		listLimitField:         {strconv.FormatInt(limit, 10)},
	}
	var response contract.LoopExecutionResultResponse
	path := loopExecutionPath(workspaceID, runID, executionID) + "/result"
	if err := c.doJSON(ctx, http.MethodGet, path, values, nil, &response); err != nil {
		return execution.ResultPage{}, err
	}
	return response, nil
}

func loopExecutionPath(workspaceID, runID, executionID string) string {
	return loopRunPath(workspaceID, runID) + "/executions/" + url.PathEscape(strings.TrimSpace(executionID))
}

func parseLoopExecutionAPIError(statusCode int, status string, body []byte) (bool, error) {
	var payload contract.LoopExecutionError
	if json.Unmarshal(body, &payload) != nil ||
		(payload.Code != loopExecutionNotFoundCode && payload.Code != loopExecutionResultNotFoundCode) {
		return false, nil
	}
	return true, &daemonAPIError{
		statusCode: statusCode,
		status:     status,
		payload: contract.ErrorPayload{
			Code:  payload.Code,
			Error: redactToolDiagnostic(payload.Message),
		},
	}
}
