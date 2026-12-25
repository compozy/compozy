package spec

import "github.com/compozy/compozy/internal/api/contract"

// sessionAgentChoicesOperation is the read of the agent switch. Apps do not get it, because they do not
// get the always-on agents of the management read either.
func sessionAgentChoicesOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/sessions/agent-choices",
		AppAccess:   AppAccessDenied,
		OperationID: "listSessionAgentChoices",
		Summary:     "List the agents a session can continue with and the main sessions of always-on agents",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			queryParam(
				specWorkspaceKey,
				"Workspace id, name, or path used to resolve workspace-local agents",
				false,
			),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionAgentChoicesResponse{}},
			{
				Status:      400,
				Description: authoredContextInvalidProfileSelectionDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: specWorkspaceNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Agent instances are unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
