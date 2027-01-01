package spec

import "github.com/compozy/compozy/internal/api/contract"

func registryAgentImportOperations() []OperationSpec {
	const plans = "/api/agent-imports/plans"
	ops := []OperationSpec{
		{Method: httpMethodGet, Path: "/api/agent-imports/sources", OperationID: "listAgentImportSources",
			Summary: "List local agents available for import", Parameters: withProfileSelector(),
			Responses: []ResponseSpec{{Status: 200, Description: "OK", Body: contract.AgentImportSources{}}}},
		{
			Method:      httpMethodPost,
			Path:        plans,
			OperationID: "planAgentImport",
			Summary:     "Preview an agent import",
			Parameters:  withProfileSelector(),
			RequestBody: contract.PlanAgentImportRequest{},
			Responses:   []ResponseSpec{{Status: 200, Description: "OK", Body: contract.AgentImportPlan{}}},
		},
		{
			Method:      httpMethodPost,
			Path:        plans + "/{id}/apply",
			OperationID: "applyAgentImport",
			Summary:     "Import selected items with routines paused",
			Parameters:  withProfileSelector(pathParam("id", "Agent import plan ID")),
			RequestBody: contract.ApplyAgentImportRequest{},
			Responses:   []ResponseSpec{{Status: 200, Description: "OK", Body: contract.AgentImportResult{}}},
		},
	}
	for i := range ops {
		op := &ops[i]
		op.AppAccess = AppAccessDenied
		op.Tags = []string{specAgentsKey}
		op.Transports = []Transport{TransportHTTP, TransportUDS}
		op.Responses = append(
			op.Responses,
			ResponseSpec{Status: 400, Description: "Invalid import selection", Body: contract.ErrorPayload{}},
			ResponseSpec{Status: 403, Description: "Only a person can import agents", Body: contract.ErrorPayload{}},
			ResponseSpec{Status: 404, Description: "Unknown source or expired plan", Body: contract.ErrorPayload{}},
			ResponseSpec{
				Status:      409,
				Description: "Agent name in use or source changed",
				Body:        contract.AgentImportConflict{},
			},
			ResponseSpec{Status: 503, Description: "Agent import unavailable", Body: contract.ErrorPayload{}},
		)
	}
	return ops
}
