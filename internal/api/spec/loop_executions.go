package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/execution"
)

func loopExecutionOperations() []OperationSpec {
	list, aggregate := loopExecutionListOperations()
	detail, result := loopExecutionDetailOperations()
	return []OperationSpec{list, aggregate, detail, result, loopExecutionSummaryOperation()}
}

func loopExecutionListOperations() (OperationSpec, OperationSpec) {
	list := loopOperation(
		httpMethodGet,
		loopRunPath()+"/executions",
		"listLoopExecutions",
		"List Loop executions",
		nil,
		withProfileScope(append([]ParameterSpec{workspaceIDParam(), loopRunIDParam()},
			loopExecutionQueryParams()...)...),
		[]ResponseSpec{
			ok(contract.LoopExecutionsResponse{}),
			badRequest(),
			notFound(specLoopRunNotFound),
			loopUnavailable(),
			internalError(),
		},
	)
	aggregate := list
	aggregate.Path, aggregate.OperationID = "/api/loop-executions", "listLoopExecutionsAggregate"
	aggregate.AppAccess = AppAccessDenied
	aggregate.Parameters = withProfileScope(append(
		loopExecutionBreadthParams(),
		append(
			[]ParameterSpec{queryParam("run_id", "Filter by Loop run", false)},
			loopExecutionQueryParams()...)...)...)
	return list, aggregate
}

func loopExecutionDetailOperations() (OperationSpec, OperationSpec) {
	keyParams := withProfileScope(workspaceIDParam(), loopRunIDParam(), pathParam("execution_id", "Execution ID"))
	missing := ResponseSpec{Status: 404, Description: "Loop execution not found", Body: contract.LoopExecutionError{}}
	detail := loopOperation(
		httpMethodGet,
		loopRunPath()+"/executions/{execution_id}",
		"getLoopExecution",
		"Inspect one Loop execution",
		nil,
		keyParams,
		[]ResponseSpec{
			ok(contract.LoopExecutionResponse{}),
			badRequest(),
			missing,
			loopUnavailable(),
			internalError(),
		},
	)
	offset := intQueryParam("offset", "Byte offset, including the end of the result")
	offset.Format, offset.Minimum = specFormatInt64, new(float64(0))
	limit := intQueryParam("limit", "Maximum bytes to return; zero uses 64 KiB")
	limit.Minimum = new(float64(0))
	limit.Maximum = new(float64(execution.MaxResultPageBytes))
	limit.Default = execution.MaxResultPageBytes
	result := loopOperation(
		httpMethodGet,
		detail.Path+"/result",
		"readLoopExecutionResult",
		"Read one exact byte page of a Loop execution result",
		nil,
		append(keyParams, offset, limit),
		[]ResponseSpec{
			ok(contract.LoopExecutionResultResponse{}),
			badRequest(),
			missing,
			loopUnavailable(),
			internalError(),
		},
	)
	return detail, result
}

func loopExecutionSummaryOperation() OperationSpec {
	summary := loopOperation(
		httpMethodGet,
		"/api/loop-executions/summary",
		"summarizeLoopExecutions",
		"Count finished worker and Goal executions by day",
		nil,
		withProfileScope(append(
			loopExecutionBreadthParams(),
			dateTimeQueryParam("ended_since", "Include executions ended at or after this time"),
			enumQueryParam("group_by", "Group counts by day", []string{"day"}),
			summaryTimeZoneQueryParam(),
		)...),
		[]ResponseSpec{
			ok(contract.LoopExecutionSummaryResponse{}),
			badRequest(),
			forbidden(),
			loopUnavailable(),
			internalError(),
		},
	)
	summary.AppAccess = AppAccessDenied
	return summary
}

func summarizeFinishedSessionsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/sessions/finished-summary",
		AppAccess:   AppAccessDenied,
		OperationID: "summarizeFinishedSessions",
		Summary:     "Count normally finished user sessions by day",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(append(
			loopExecutionBreadthParams(),
			dateTimeQueryParam("ended_since", "Include sessions ended at or after this time"),
			enumQueryParam("group_by", "Group counts by day", []string{"day"}),
			summaryTimeZoneQueryParam(),
		)...),
		Responses: []ResponseSpec{
			ok(contract.FinishedSessionsSummaryResponse{}),
			badRequest(),
			forbidden(),
			{Status: 503, Description: specObserveNotConfiguredDescription, Body: contract.ErrorPayload{}},
			internalError(),
		},
	}
}

func summaryTimeZoneQueryParam() ParameterSpec {
	return queryParam(
		"tz",
		"Client IANA time zone name (for example, America/New_York); defaults to daemon local time",
		false,
	)
}

func loopExecutionQueryParams() []ParameterSpec {
	limit := intQueryParam("limit", "Maximum executions to return; zero uses the default")
	limit.Minimum = new(float64(0))
	limit.Maximum = new(float64(execution.MaxPageSize))
	limit.Default = execution.DefaultPageSize
	return []ParameterSpec{
		queryParam("node_id", "Filter by node", false),
		{
			Name:        specKindKey,
			In:          specParameterInQuery,
			Kind:        specArrayKind,
			Description: "Repeatable execution kind: coordinator, worker, or goal_segment",
		},
		enumQueryParam("status", "Filter by execution status", loopExecutionStatusValues()),
		dateTimeQueryParam("ended_since", "Include executions ended at or after this time"),
		queryParam("cursor", "Opaque cursor bound to this profile, workspace, and filter selection", false),
		limit,
	}
}

func loopExecutionBreadthParams() []ParameterSpec {
	return []ParameterSpec{
		boolQueryParam("all_workspaces", "Read all registered projects and User scope"),
		{
			Name:        specWorkspaceIDKey,
			In:          specParameterInQuery,
			Kind:        specArrayKind,
			Description: "Repeatable project IDs or @user",
		},
	}
}

func loopExecutionKindValues() []string {
	return []string{
		string(execution.KindCoordinator),
		string(execution.KindWorker),
		string(execution.KindGoalSegment),
	}
}

func loopExecutionStatusValues() []string {
	return []string{
		string(execution.StatusQueued),
		string(execution.StatusClaimed),
		string(execution.StatusStarting),
		string(execution.StatusRunning),
		string(execution.StatusCompleted),
		string(execution.StatusFailed),
		string(execution.StatusCanceled),
		string(execution.StatusNeedsAttention),
	}
}
