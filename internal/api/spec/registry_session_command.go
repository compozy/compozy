package spec

import "github.com/compozy/compozy/internal/api/contract"

func invokeSessionCommandOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/commands/{name}/invoke",
		AppAccess:   AppAccessDenied,
		OperationID: "invokeSessionCommand",
		Summary:     "Invoke one advertised agent command in a session",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("name", "Bare command name"),
		},
		RequestBody: contract.SessionCommandInvokeRequest{},
		Responses: []ResponseSpec{
			{
				Status:      202,
				Description: "Command accepted",
				Body:        contract.SessionCommandInvokeResponse{},
			},
			{
				Status:      400,
				Description: "invalid_command, or session_not_promptable for a stopped session",
				Body:        contract.ErrorPayload{},
			},
			{Status: 403, Description: "Operator human ingress required", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{
				Status: 409,
				Description: "session_busy, command_not_advertised, catalog_revision_mismatch, " +
					"command_unavailable, or command_rewritten",
				Body: contract.ErrorPayload{},
			},
			{
				Status:      422,
				Description: "command_not_agent_scoped or command_agent_mismatch",
				Body:        contract.ErrorPayload{},
			},
			{Status: 503, Description: "Command catalog unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
