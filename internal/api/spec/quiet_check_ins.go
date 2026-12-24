package spec

import "github.com/compozy/compozy/internal/api/contract"

func agentInstanceQuietOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/agent-instances/quiet-check-ins",
		OperationID: "listAgentInstanceQuietCheckIns",
		Summary:     "Read quiet groups and failed sources across recorded check-ins",
		Parameters: []ParameterSpec{
			queryParam("instance", "Instance ID", false),
			queryParam("workspace", "Workspace selector", false),
			queryParam("since", "Inclusive RFC3339 start", false),
			queryParam("until", "Exclusive RFC3339 end", false),
			queryParam("reason", "Quiet reason; totals and source failures ignore this filter", false),
		},
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "Recorded check-in groups and source failures",
				Body:        contract.QuietCheckInsResponse{},
			},
		},
	}
}
