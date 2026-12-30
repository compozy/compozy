package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func registryAutomationOperations() []OperationSpec {
	operations := []OperationSpec{
		listAutomationJobsOperationSpec(),
		createAutomationJobOperationSpec(),
		getAutomationJobOperationSpec(),
		updateAutomationJobOperationSpec(),
		deleteAutomationJobOperationSpec(),
		triggerAutomationJobOperationSpec(),
		listAutomationJobRunsOperationSpec(),
		listAutomationTriggersOperationSpec(),
		createAutomationTriggerOperationSpec(),
		getAutomationTriggerOperationSpec(),
		updateAutomationTriggerOperationSpec(),
		deleteAutomationTriggerOperationSpec(),
		listAutomationTriggerRunsOperationSpec(),
		listAutomationRunsOperationSpec(),
		getAutomationRunOperationSpec(),
		cancelAutomationRunOperationSpec(),
		deliverGlobalWebhookOperationSpec(),
		deliverWorkspaceWebhookOperationSpec(),
	}
	for index := range operations {
		operations[index].Parameters = ensureProfileParameters(
			operations[index].Parameters,
			operations[index].Method == httpMethodGet,
		)
	}
	return operations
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
func createAutomationJobOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        specAutomationJobsPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "createAutomationJob",
		Summary:     "Create an automation job",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(),
		RequestBody: contract.CreateJobRequest{},
		Responses: []ResponseSpec{
			{Status: 422, Description: "Invalid schedule timezone or expiration", Body: contract.ErrorPayload{}},
			{Status: 201, Description: specCreatedDescription, Body: contract.JobResponse{}},
			{
				Status:      400,
				Description: "Invalid automation job request",
				Body:        contract.ErrorPayload{},
			},
			{Status: 409, Description: "Automation job conflict", Body: contract.ErrorPayload{}},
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
func getAutomationJobOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specAPIAutomationJobsIDPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "getAutomationJob",
		Summary:     "Get one automation job",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation job id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.JobResponse{}},
			{
				Status:      404,
				Description: specAutomationJobNotFoundDescription,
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
func updateAutomationJobOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPatch,
		Path:        specAPIAutomationJobsIDPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "updateAutomationJob",
		Summary:     "Update one automation job",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation job id"),
		},
		RequestBody: contract.UpdateJobRequest{},
		Responses: []ResponseSpec{
			{Status: 422, Description: "Invalid schedule timezone or expiration", Body: contract.ErrorPayload{}},
			{Status: 200, Description: "OK", Body: contract.JobResponse{}},
			{
				Status:      400,
				Description: "Invalid automation job update",
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      404,
				Description: specAutomationJobNotFoundDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 409, Description: "Automation job conflict", Body: contract.ErrorPayload{}},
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
func deleteAutomationJobOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodDelete,
		Path:        specAPIAutomationJobsIDPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "deleteAutomationJob",
		Summary:     "Delete one automation job",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation job id"),
		},
		Responses: []ResponseSpec{
			{Status: 204, Description: specNoContentDescription},
			{
				Status:      400,
				Description: "Invalid automation job delete request",
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      404,
				Description: specAutomationJobNotFoundDescription,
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
func triggerAutomationJobOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/automation/jobs/{id}/trigger",
		AppAccess:   AppAccessAllowed,
		OperationID: "triggerAutomationJob",
		Summary:     "Start one automation job and return its admission receipt",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation job id"),
			boolQueryParam("wait", "Wait for completion (default false); execution continues after the wait ends"),
			queryParam("timeout",
				"Completion wait budget when wait=true (default 1m; positive duration up to 24h). "+
					"On expiry returns the running admission receipt", false),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Admitted run with id and running status, or final result when wait=true; " +
				"task and Loop targets retain delegated status", Body: contract.RunResponse{}},
			{Status: 400, Description: "Invalid wait or completion budget", Body: contract.ErrorPayload{}},
			{
				Status:      404,
				Description: specAutomationJobNotFoundDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      409,
				Description: "Automation run conflict or expired job (automation_job_expired)",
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
func listAutomationJobRunsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/automation/jobs/{id}/runs",
		AppAccess:   AppAccessAllowed,
		OperationID: "listAutomationJobRuns",
		Summary:     "List run history for one automation job",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(
			pathParam("id", "Automation job id"),
			enumQueryParam("status", "Filter by run status", automationRunStatusValues()),
			dateTimeQueryParam("since", "Only runs started since this timestamp"),
			dateTimeQueryParam("until", "Only runs started before this timestamp"),
			queryParam("cursor", "Continue after page.next_cursor with unchanged filters", false),
			intQueryParam("limit", "Page size (default 50, maximum 200; zero uses default)"),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.RunsResponse{}},
			{
				Status:      400,
				Description: specInvalidAutomationRunFilterDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      404,
				Description: specAutomationJobNotFoundDescription,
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
func listAutomationTriggersOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specAutomationTriggersPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "listAutomationTriggers",
		Summary:     "List automation triggers",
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
			enumQueryParam("source", "Filter by trigger source", automationSourceValues()),
			automationTriggerTargetParam(),
			queryParam("agent_name", "Filter by exact agent name", false),
			boolQueryParam("enabled", "Filter by enabled state"),
			queryParam("event", "Filter by trigger event", false),
			queryParam("q", "Search triggers by definition or filter fields", false),
			queryParam("cursor", "Continue after this automation trigger cursor", false),
			intQueryParam("limit", "Maximum number of records to return"),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.TriggersResponse{}},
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
func createAutomationTriggerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        specAutomationTriggersPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "createAutomationTrigger",
		Summary:     "Create an automation trigger",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(),
		RequestBody: contract.CreateTriggerRequest{},
		Responses: []ResponseSpec{
			{Status: 201, Description: specCreatedDescription, Body: contract.TriggerResponse{}},
			{
				Status:      400,
				Description: "Invalid automation trigger request",
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      409,
				Description: "Automation trigger conflict",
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
func getAutomationTriggerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specAPIAutomationTriggersIDPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "getAutomationTrigger",
		Summary:     "Get one automation trigger",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation trigger id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.TriggerResponse{}},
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
func updateAutomationTriggerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPatch,
		Path:        specAPIAutomationTriggersIDPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "updateAutomationTrigger",
		Summary:     "Update one automation trigger",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation trigger id"),
		},
		RequestBody: contract.UpdateTriggerRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.TriggerResponse{}},
			{
				Status:      400,
				Description: "Invalid automation trigger update",
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      404,
				Description: specAutomationTriggerNotFoundDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      409,
				Description: "Automation trigger conflict",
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
func deleteAutomationTriggerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodDelete,
		Path:        specAPIAutomationTriggersIDPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "deleteAutomationTrigger",
		Summary:     "Delete one automation trigger",
		Tags:        []string{specAutomationKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("id", "Automation trigger id"),
		},
		Responses: []ResponseSpec{
			{Status: 204, Description: specNoContentDescription},
			{
				Status:      400,
				Description: "Invalid automation trigger delete request",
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
