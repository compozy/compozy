package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func listAutomationRunsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/automation/runs",
		AppAccess:   AppAccessAllowed,
		OperationID: "listAutomationRuns",
		Summary:     "List automation runs",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			queryParam("workspace_id", "Filter by source project; @user selects User", false),
			boolQueryParam("all_workspaces", "Read every run, including unknown attribution"),
			workspaceIDsQueryParam("Source project IDs or @user; excludes unknown attribution"),
			queryParam("cursor", "Opaque source-filter-bound cursor", false),
			queryParam("job_id", "Filter by automation job id", false),
			queryParam("trigger_id", "Filter by automation trigger id", false),
			enumQueryParam("status", "Filter by run status", automationRunStatusValues()),
			dateTimeQueryParam("since", "Only runs started since this timestamp"),
			dateTimeQueryParam("until", "Only runs started before this timestamp"),
			intQueryParam("limit", "Page size (default 50, maximum 200; zero uses default)"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.RunsResponse{}},
			{
				Status:      400,
				Description: specInvalidAutomationRunFilterDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      503,
				Description: specAutomationManagerIsNotConfiguredDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      500,
				Description: specInternalServerErrorDescription,
				Body:        contract.ErrorPayload{},
			},
		},
	}
}

func getAutomationRunOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/automation/runs/{id}",
		AppAccess:   AppAccessAllowed,
		OperationID: "getAutomationRun",
		Summary:     "Get one automation run",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation run id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.RunResponse{}},
			{Status: 404, Description: "Automation run not found", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specAutomationManagerIsNotConfiguredDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      500,
				Description: specInternalServerErrorDescription,
				Body:        contract.ErrorPayload{},
			},
		},
	}
}

func listAutomationTriggerRunsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/automation/triggers/{id}/runs",
		AppAccess:   AppAccessAllowed,
		OperationID: "listAutomationTriggerRuns",
		Summary:     "List run history for one automation trigger",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation trigger id"),
			enumQueryParam("status", "Filter by run status", automationRunStatusValues()),
			dateTimeQueryParam("since", "Only runs started since this timestamp"),
			dateTimeQueryParam("until", "Only runs started before this timestamp"),
			queryParam("cursor", "Continue after page.next_cursor with unchanged filters", false),
			intQueryParam("limit", "Page size (default 50, maximum 200; zero uses default)"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.RunsResponse{}},
			{
				Status:      400,
				Description: specInvalidAutomationRunFilterDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      404,
				Description: specAutomationTriggerNotFoundDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      503,
				Description: specAutomationManagerIsNotConfiguredDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      500,
				Description: specInternalServerErrorDescription,
				Body:        contract.ErrorPayload{},
			},
		},
	}
}

func cancelAutomationRunOperationSpec() OperationSpec {
	return OperationSpec{
		Method: httpMethodPost, Path: "/api/automation/runs/{id}/cancel", AppAccess: AppAccessAllowed,
		OperationID: "cancelAutomationRun", Summary: "Cancel an orphaned automation run",
		Tags: []string{specAutomationKey}, Transports: []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{pathParam("id", "Automation run id")},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Canceled run or unchanged terminal run", Body: contract.RunResponse{}},
			{Status: 404, Description: "Automation run not found", Body: contract.ErrorPayload{}},
			{
				Status: 409, Description: "Run may still be executing or changed concurrently",
				Body: contract.ErrorPayload{},
			},
			{Status: 503, Description: specAutomationManagerIsNotConfiguredDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func listAutomationJobsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specAutomationJobsPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "listAutomationJobs",
		Summary:     "List automation jobs",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(
			enumQueryParam(
				specScopeKey,
				"Filter by automation scope",
				append(automationScopeValues(), "user", workspaceaccess.UserSelector),
			),
			queryParam("workspace_id", "Filter by workspace id", false),
			boolQueryParam("all_workspaces", "Read every definition"),
			workspaceIDsQueryParam("Project IDs or @user; requires all_workspaces=true"),
			enumQueryParam("source", "Filter by job source", automationSourceValues()),
			automationJobTargetParam(),
			queryParam("agent_name", "Filter by exact agent name", false),
			boolQueryParam("enabled", "Filter by enabled state"),
			queryParam(
				"q",
				"Search jobs by name, agent, prompt, scope, source, or schedule",
				false,
			),
			queryParam("cursor", "Continue after this automation job cursor", false),
			intQueryParam("limit", "Maximum number of records to return"),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.JobsResponse{}},
			{Status: 400, Description: "Invalid automation filter", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specAutomationManagerIsNotConfiguredDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      500,
				Description: specInternalServerErrorDescription,
				Body:        contract.ErrorPayload{},
			},
		},
	}
}
