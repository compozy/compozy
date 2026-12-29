package spec

import "github.com/compozy/compozy/internal/api/contract"

func agentInstanceDecisionOperations() []OperationSpec {
	id := pathParam("id", "Instance ID")
	result := []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/agent-instances/{id}/decisions",
			OperationID: "listAgentInstanceDecisions",
			Summary:     "List redacted action decisions in reverse time order",
			Parameters: []ParameterSpec{
				id,
				queryParam("since", "Earliest RFC3339 timestamp", false),
				queryParam("cursor", "Next page cursor", false),
				boolQueryParam("without_question", "Show only actions that ran without an operator decision"),
				intQueryParam("limit", "Page size from 1 to 100"),
			},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Action decisions", Body: contract.AgentInstanceDecisionsResponse{}},
			},
		},
	}
	for _, op := range []struct{ method, id, summary string }{
		{httpMethodGet, "listAgentInstanceAlwaysAsk", "List subjects that require an operator decision"},
		{httpMethodPut, "addAgentInstanceAlwaysAsk", "Require an operator decision for a tool or command"},
		{httpMethodDelete, "removeAgentInstanceAlwaysAsk", "Remove an operator decision rule"},
	} {
		spec := OperationSpec{
			Method:      op.method,
			Path:        "/api/agent-instances/{id}/always-ask",
			OperationID: op.id,
			Summary:     op.summary,
			Parameters:  []ParameterSpec{id},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Current rule subjects", Body: contract.AgentInstanceAlwaysAskResponse{}},
			},
		}
		if op.method != httpMethodGet {
			spec.RequestBody = contract.AgentInstanceAlwaysAskRequest{}
		}
		result = append(result, spec)
	}
	return result
}
