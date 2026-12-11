package spec

import "github.com/compozy/compozy/internal/api/contract"

func surfaceInventoryOperationSpec() OperationSpec {
	return OperationSpec{
		Method: httpMethodGet, Path: "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces",
		AppAccess: AppAccessDenied, OperationID: "listSessionSurfaces", Summary: "List live session surfaces",
		Tags: []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{pathParam("workspace_id", "Workspace id"), pathParam("session_id", "Session id")},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Live session surfaces", Body: contract.SurfaceInventoryResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func clearSurfaceOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/clear",
		AppAccess:   AppAccessDenied,
		OperationID: "clearSessionSurface",
		Summary:     "Clear a live session surface",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("surface_id", "Surface id"),
		},
		RequestBody: contract.ClearSurfaceRequest{},
		Responses: []ResponseSpec{
			{Status: 204, Description: specNoContentDescription},
			{Status: 400, Description: "Invalid revision", Body: contract.ErrorPayload{}},
			{Status: 403, Description: "Operator access required", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Surface revision changed", Body: contract.ErrorPayload{}},
		},
	}
}

func surfaceActionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/actions",
		AppAccess:   AppAccessDenied,
		OperationID: "postSessionSurfaceAction",
		Summary:     "Queue an authenticated A2UI surface action as the next session prompt",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("surface_id", "Surface id"),
		},
		RequestBody: contract.SurfaceActionRequest{},
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "Surface action accepted by the idle session",
				Body:        contract.SendPromptResultResponse{},
			},
			{Status: 202, Description: "Surface action queued", Body: contract.SendPromptResultResponse{}},
			{Status: 400, Description: "Invalid surface action", Body: contract.ErrorPayload{}},
			{Status: 403, Description: "Action requires an authenticated operator", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Stale revision or an undeclared action", Body: contract.ErrorPayload{}},
			{Status: 413, Description: "Session input queue is full", Body: contract.ErrorPayload{}},
			{Status: 422, Description: "Unsupported A2UI feature", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
