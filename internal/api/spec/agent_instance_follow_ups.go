package spec

import "github.com/compozy/compozy/internal/api/contract"

func agentInstanceFollowUpOperations() []OperationSpec {
	const path = "/api/agent-instances/{id}/follow-ups"
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        path,
			OperationID: "listAgentInstanceFollowUps",
			Summary:     "List commitments and expected replies",
			Parameters: []ParameterSpec{
				pathParam("id", "Instance ID"),
				queryParam("state", "Filter by open, snoozed, done or dismissed", false),
			},
			Responses: []ResponseSpec{{Status: 200, Description: "Follow-ups", Body: contract.FollowUpsResponse{}}},
		},
		{Method: httpMethodPost, Path: path, OperationID: "addAgentInstanceFollowUp", Summary: "Add a manual follow-up",
			Parameters: []ParameterSpec{pathParam("id", "Instance ID")}, RequestBody: contract.AddFollowUpRequest{},
			Responses: []ResponseSpec{
				{Status: 201, Description: specCreatedDescription, Body: contract.FollowUpResponse{}},
			},
		},
		{
			Method:      httpMethodPatch,
			Path:        path + "/{follow_up_id}",
			OperationID: "updateAgentInstanceFollowUp",
			Summary:     "Change the expected answer, reschedule, snooze, complete or dismiss a follow-up",
			Parameters: []ParameterSpec{
				pathParam("id", "Instance ID or @owner to resolve the instance from the follow-up"),
				pathParam("follow_up_id", "Follow-up ID"),
			},
			RequestBody: contract.UpdateFollowUpRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Updated", Body: contract.FollowUpResponse{}},
				{Status: 403, Description: "This change requires the operator", Body: contract.ErrorPayload{}},
			},
		},
	}
}
