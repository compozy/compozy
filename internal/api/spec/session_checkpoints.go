package spec

import "github.com/compozy/compozy/internal/api/contract"

const (
	specDeviceScopeRequired      = "The device lacks a required scope"
	specSessionOrMessageNotFound = "Session or message not found"
)

func sessionCheckpointOperations() []OperationSpec {
	profileOrRequestError := responseBodiesOf(
		responseBodyOf[contract.ErrorPayload](),
		responseBodyOf[contract.ProfileErrorPayload](),
	)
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
				{Status: 400, Description: "Invalid checkpoint query", Bodies: profileOrRequestError},
				{Status: 403, Description: specDeviceScopeRequired, Body: contract.ErrorPayload{}},
				{Status: 404, Description: specSessionNotFoundDescription, Bodies: profileOrRequestError},
				{Status: 409, Description: "The checkpoint cursor expired", Bodies: profileOrRequestError},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/rewind/preview",
			AppAccess:   AppAccessAllowed,
			OperationID: "previewSessionRewind",
			Summary:     "Preview discarded messages. Only the file plan and recovery details require files:read.",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileSelector(
				pathParam("workspace_id", "Workspace id"),
				pathParam("session_id", "Session id"),
			),
			RequestBody: contract.SessionRewindPreviewRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionRewindPreviewResponse{}},
				{Status: 400, Description: "Invalid rewind target or file page", Bodies: profileOrRequestError},
				{Status: 403, Description: specDeviceScopeRequired, Body: contract.ErrorPayload{}},
				{Status: 404, Description: specSessionOrMessageNotFound, Bodies: profileOrRequestError},
				{
					Status:      409,
					Description: "The session is ineligible or the plan changed",
					Bodies:      profileOrRequestError,
				},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		checkoutRecoveryOperation(profileOrRequestError),
	}
}

func checkoutRecoveryOperation(profileOrRequestError responseBodies) OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/checkpoints/recover",
		AppAccess:   AppAccessDenied,
		OperationID: "recoverCheckoutRewind",
		Summary:     "Acknowledge inspected records with the recovery token and report refs pending cleanup",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(pathParam("workspace_id", "Workspace id")),
		RequestBody: contract.CheckoutRewindRecoverRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.CheckoutRewindRecoverResponse{}},
			{
				Status:      400,
				Description: "Invalid checkout, recovery token or acknowledgment",
				Bodies:      profileOrRequestError,
			},
			{
				Status:      403,
				Description: "Only an operator with files:write can acknowledge recovery",
				Body:        contract.ErrorPayload{},
			},
			{Status: 404, Description: "Workspace or recovery record not found", Bodies: profileOrRequestError},
			{
				Status:      409,
				Description: "The recovery records changed or recovery remains incomplete",
				Bodies:      profileOrRequestError,
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
