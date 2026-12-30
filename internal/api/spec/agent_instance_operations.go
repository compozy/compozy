package spec

import "github.com/compozy/compozy/internal/api/contract"

func externalOperationRoutes() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/agent-instances/{id}/operations",
			OperationID: "listAgentInstanceOperations",
			Summary:     "List external actions for an agent instance",
			Parameters: []ParameterSpec{
				pathParam("id", "Instance ID. Phones can use @all with state=uncertain for the default profile."),
				queryParam("state", "Operation state", false),
			},
			Responses: []ResponseSpec{
				{Status: 200, Description: "External actions", Body: contract.AgentInstanceOperationsResponse{}},
				{Status: 400, Description: "Invalid state", Body: contract.ErrorPayload{}},
				callerIdentityRequired(),
			},
		},
		{
			Method:      httpMethodPost,
			Path:        "/api/agent-instances/{id}/operations/{operation_id}/resolve",
			OperationID: "resolveAgentInstanceOperation",
			Summary:     "Resolve an uncertain action with a verified read or an operator decision",
			Parameters: []ParameterSpec{
				pathParam("id", "Instance ID or @operation to use the recorded owner"),
				pathParam("operation_id", "Operation ID"),
			},
			RequestBody: contract.ResolveOperationRequest{},
			Responses: []ResponseSpec{{Status: 200, Description: "Resolved action", Body: contract.ExternalOperation{}},
				{Status: 400, Description: "Missing proof or decision", Body: contract.ErrorPayload{}},
				callerIdentityRequired(),
				{Status: 409, Description: "The operation is not uncertain", Body: contract.ErrorPayload{}}},
		},
	}
}
