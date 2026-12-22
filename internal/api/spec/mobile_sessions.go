package spec

import "github.com/compozy/compozy/internal/api/contract"

func mobileSessionOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/mobile/session-options",
			AppAccess:   AppAccessAllowed,
			OperationID: "getMobileSessionOptions",
			Summary:     "List the workspaces and agents a phone can pick for a new session",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{
				queryParam(
					specWorkspaceIDKey,
					"Registered workspace whose agents to list. Without it the list has the global agents",
					false,
				),
			},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.MobileSessionOptionsResponse{}},
				{
					Status:      400,
					Description: authoredContextInvalidProfileSelectionDescription,
					Body:        contract.ErrorPayload{},
				},
				{Status: 404, Description: specWorkspaceNotFoundDescription, Body: contract.ErrorPayload{}},
				{Status: 422, Description: "Invalid workspace configuration", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/mobile/runtime-options",
			AppAccess:   AppAccessAllowed,
			OperationID: "getMobileRuntimeOptions",
			Summary:     "List the providers and models a phone can select for a session",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.MobileRuntimeOptionsResponse{}},
				{
					Status:      400,
					Description: authoredContextInvalidProfileSelectionDescription,
					Body:        contract.ErrorPayload{},
				},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
				{
					Status:      503,
					Description: modelCatalogModelCatalogUnavailableDescription,
					Body:        contract.ErrorPayload{},
				},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/interactions/{request_id}",
			AppAccess:   AppAccessAllowed,
			OperationID: "getSessionInteraction",
			Summary:     "Get the stored outcome of one session interaction",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{
				pathParam("workspace_id", "Workspace id"),
				pathParam("session_id", "Session id"),
				pathParam("request_id", "Provider request id or interaction id"),
			},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionInteractionOutcomeResponse{}},
				{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
				{
					Status: 404,
					Description: "Session not found, or interaction_not_found for an unknown request " +
						"or one settled more than 24 hours ago",
					Body: contract.ErrorPayload{},
				},
				{Status: 503, Description: sessionAttentionUnavailableDescription, Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			},
		},
	}
}
