package spec

import "github.com/compozy/compozy/internal/api/contract"

func sessionCheckpointOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/checkpoints",
			AppAccess:   AppAccessAllowed,
			OperationID: "listSessionCheckpoints",
			Summary:     "List active user checkpoints from newest to oldest",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileSelector(
				pathParam("workspace_id", "Workspace id"),
				pathParam("session_id", "Session id"),
				queryParam("q", "Search the full prompt before pagination", false),
				intQueryParam("limit", "Checkpoints per page (default 50, maximum 200)"),
				queryParam("cursor", "Cursor from the previous page for the same query", false),
			),
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionCheckpointsResponse{}},
				{Status: 400, Description: "Invalid checkpoint query", Body: contract.ErrorPayload{}},
				{Status: 403, Description: "The device lacks a required scope", Body: contract.ErrorPayload{}},
				{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
				{Status: 409, Description: "The checkpoint cursor expired", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/rewind/preview",
			AppAccess:   AppAccessAllowed,
			OperationID: "previewSessionRewind",
			Summary:     "Preview discarded messages and the file restore plan with files:read",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileSelector(
				pathParam("workspace_id", "Workspace id"),
				pathParam("session_id", "Session id"),
			),
			RequestBody: contract.SessionRewindPreviewRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionRewindPreviewResponse{}},
				{Status: 400, Description: "Invalid rewind target or file page", Body: contract.ErrorPayload{}},
				{Status: 403, Description: "The device lacks a required scope", Body: contract.ErrorPayload{}},
				{Status: 404, Description: "Session or message not found", Body: contract.ErrorPayload{}},
				{
					Status:      409,
					Description: "The session is ineligible or the plan changed",
					Body:        contract.ErrorPayload{},
				},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        "/api/workspaces/{workspace_id}/checkpoints/recover",
			AppAccess:   AppAccessDenied,
			OperationID: "recoverCheckoutRewind",
			Summary:     "Acknowledge an incomplete restore after inspection and release its recovery refs",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters:  withProfileSelector(pathParam("workspace_id", "Workspace id")),
			RequestBody: contract.CheckoutRewindRecoverRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.CheckoutRewindRecoverResponse{}},
				{Status: 400, Description: "Invalid checkout or acknowledgment", Body: contract.ErrorPayload{}},
				{
					Status:      403,
					Description: "Only an operator with files:write can acknowledge recovery",
					Body:        contract.ErrorPayload{},
				},
				{Status: 404, Description: "Workspace or recovery record not found", Body: contract.ErrorPayload{}},
				{
					Status:      409,
					Description: "The checkout cannot release its recovery refs",
					Body:        contract.ErrorPayload{},
				},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
	}
}
