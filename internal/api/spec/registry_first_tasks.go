package spec

import "github.com/compozy/compozy/internal/api/contract"

func registryFirstTaskOperations() []OperationSpec {
	const runs = "/api/first-tasks/runs"
	workspace := queryParam("workspace", "Project ID, project name or @user for pasted text", true)
	locale := queryParam("locale", "Catalog language (en or pt-BR)", false)
	byID := withProfileSelector(pathParam("id", "First task run ID"), workspace)
	operations := []OperationSpec{
		{Method: httpMethodGet, Path: "/api/first-tasks", OperationID: "listFirstTasks",
			Summary: "Preview tasks, reads, provider and model", Parameters: withProfileSelector(workspace, locale,
				queryParam("provider", "Configured provider", false)),
			Responses: []ResponseSpec{{Status: 200, Description: "OK", Body: contract.FirstTaskCatalog{}}}},
		{Method: httpMethodPost, Path: runs, OperationID: "startFirstTask", Summary: "Run a confirmed first task",
			Parameters: withProfileSelector(), RequestBody: contract.StartFirstTaskRequest{},
			Responses: []ResponseSpec{{Status: 202, Description: "Accepted", Body: contract.FirstTaskRun{}}}},
		{
			Method:      httpMethodGet,
			Path:        runs + "/{id}",
			OperationID: "getFirstTaskRun",
			Summary:     "Read a first task result",
			Parameters:  byID,
			Responses:   []ResponseSpec{{Status: 200, Description: "OK", Body: contract.FirstTaskRun{}}},
		},
		{
			Method:      httpMethodPost,
			Path:        runs + "/{id}/cancel",
			OperationID: "cancelFirstTaskRun",
			Summary:     "Cancel a first task",
			Parameters:  byID,
			Responses:   []ResponseSpec{{Status: 200, Description: "OK", Body: contract.FirstTaskRun{}}},
		},
		{Method: httpMethodPost, Path: runs + "/{id}/routine", OperationID: "suggestFirstTaskRoutine",
			Summary: "Create a pending routine from a completed task", Parameters: append(byID, locale),
			Responses: []ResponseSpec{{Status: 200, Description: "OK", Body: contract.AutomationSuggestionResponse{}}}},
	}
	for i := range operations {
		op := &operations[i]
		op.AppAccess = AppAccessDenied
		op.Tags = []string{specOnboardingKey}
		op.Transports = []Transport{TransportHTTP, TransportUDS}
		op.Responses = append(op.Responses,
			ResponseSpec{Status: 400, Description: "Invalid task or input", Body: contract.ErrorPayload{}},
			ResponseSpec{Status: 403, Description: "Only a person can use first tasks", Body: contract.ErrorPayload{}},
			ResponseSpec{Status: 404, Description: "Unknown project or run", Body: contract.ErrorPayload{}},
			ResponseSpec{Status: 409, Description: "Active run, changed preview or pending limit",
				Body: contract.ErrorPayload{}},
			ResponseSpec{Status: 422, Description: "The provider cannot enforce read-only access",
				Body: contract.ErrorPayload{}},
			ResponseSpec{Status: 503, Description: "First tasks are unavailable", Body: contract.ErrorPayload{}})
	}
	return operations
}
