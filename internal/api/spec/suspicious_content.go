package spec

import "github.com/compozy/compozy/internal/api/contract"

func suspiciousContentOperations() []OperationSpec {
	const path = "/api/agent-instances/{id}/suspicious-content"
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        path,
			OperationID: "listAgentInstanceSuspiciousContent",
			Summary:     "List held items. Only the operator receives the redacted text.",
			Parameters:  []ParameterSpec{pathParam("id", "Instance ID")},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Held items", Body: contract.SuspiciousContentListResponse{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        path + "/{item_id}/release",
			OperationID: "releaseAgentInstanceSuspiciousContent",
			Summary:     "Release the stored text once or dismiss the item (operator only)",
			Parameters:  []ParameterSpec{pathParam("id", "Instance ID"), pathParam("item_id", "Held item ID")},
			RequestBody: contract.SuspiciousContentReleaseRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Updated item", Body: contract.SuspiciousContentReleaseResponse{}},
			},
		},
	}
}
