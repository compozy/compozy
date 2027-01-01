package spec

import "github.com/compozy/compozy/internal/api/contract"

func automationCheckOperations() []OperationSpec {
	operations := []OperationSpec{
		{
			Method: httpMethodPost, Path: specAPIAutomationJobsIDPath + "/precheck/test",
			AppAccess: AppAccessAllowed, OperationID: "testAutomationPrecheck",
			Summary:    "Test a saved precheck without changing its position",
			Parameters: []ParameterSpec{pathParam("id", "Job ID")},
			Responses:  automationCheckResponses(contract.AutomationPrecheckResponse{}),
		},
		{
			Method: httpMethodGet, Path: "/api/automation/trigger-templates",
			AppAccess: AppAccessAllowed, OperationID: "listAutomationTriggerTemplates",
			Summary:   "List trigger templates and their filter fields",
			Responses: automationCheckResponses(contract.AutomationTriggerTemplatesResponse{}),
		},
		{
			Method: httpMethodGet, Path: specAPIAutomationJobsIDPath + "/discarded",
			AppAccess: AppAccessAllowed, OperationID: "listAutomationJobDiscardedEvents",
			Summary:    "List discarded events for a job",
			Parameters: []ParameterSpec{pathParam("id", "Job ID")},
			Responses:  automationCheckResponses(contract.AutomationDiscardedEventsResponse{}),
		},
		{
			Method: httpMethodGet, Path: specAPIAutomationTriggersIDPath + "/discarded",
			AppAccess: AppAccessAllowed, OperationID: "listAutomationTriggerDiscardedEvents",
			Summary:    "List discarded events for a trigger",
			Parameters: []ParameterSpec{pathParam("id", "Trigger ID")},
			Responses:  automationCheckResponses(contract.AutomationDiscardedEventsResponse{}),
		},
		{
			Method: httpMethodPost, Path: "/api/automation/discarded/{event_id}/run",
			AppAccess: AppAccessDenied, OperationID: "replayAutomationDiscardedEvent",
			Summary:    "Run a saved event once or return its previous run. Only the operator can use this operation.",
			Parameters: []ParameterSpec{pathParam("event_id", "Discarded event ID")},
			Responses:  automationCheckResponses(contract.RunResponse{}),
		},
	}
	for i := range operations {
		operations[i].Tags = []string{specAutomationKey}
		operations[i].Transports = []Transport{TransportHTTP, TransportUDS}
	}
	return operations
}

func automationCheckResponses(body any) []ResponseSpec {
	return []ResponseSpec{
		{Status: 200, Description: "OK", Body: body},
		{Status: 400, Description: "Invalid automation request", Body: contract.ErrorPayload{}},
		{Status: 403, Description: "Access denied", Body: contract.ErrorPayload{}},
		{Status: 404, Description: "Automation or event not found", Body: contract.ErrorPayload{}},
		{Status: 409, Description: "Automation conflict", Body: contract.ErrorPayload{}},
		{Status: 422, Description: "Invalid precheck", Body: contract.ErrorPayload{}},
		{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		{Status: 503, Description: specAutomationManagerIsNotConfiguredDescription, Body: contract.ErrorPayload{}},
	}
}
