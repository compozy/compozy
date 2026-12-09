package spec

import "github.com/compozy/compozy/internal/api/contract"

func registryAgentRuntimeOperations() []OperationSpec {
	return []OperationSpec{
		getAgentMeOperationSpec(),
		getAgentContextOperationSpec(),
		spawnAgentSessionOperationSpec(),
		notifyOperatorOperationSpec(),
	}
}

func notifyOperatorOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/agent/notify",
		AppAccess:   AppAccessDenied,
		OperationID: "notifyOperator",
		Summary:     "Notify live operator clients from the calling agent",
		Tags:        []string{specAgentKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		RequestBody: contract.AgentNotifyRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Notification outcome", Body: contract.AgentNotifyResponse{}},
			{
				Status:      401,
				Description: specAgentCallerIdentityIsMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      403,
				Description: specForbiddenWorkspaceOrPermissionMismatchDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 422, Description: "Invalid notification", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func getAgentMeOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/agent/me",
		AppAccess:   AppAccessDenied,
		OperationID: "getAgentMe",
		Summary:     "Resolve the calling agent session",
		Tags:        []string{specAgentKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.AgentMeResponse{}},
			{Status: 401, Description: specAgentCallerIdentityIsMissingDescription, Body: contract.ErrorPayload{}},
			{
				Status:      403,
				Description: specForbiddenWorkspaceOrPermissionMismatchDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 404, Description: "Caller session not found", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func getAgentContextOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/agent/context",
		AppAccess:   AppAccessDenied,
		OperationID: "getAgentContext",
		Summary:     "Return the bounded calling-agent situation context",
		Tags:        []string{specAgentKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.AgentContextResponse{}},
			{Status: 401, Description: specAgentCallerIdentityIsMissingDescription, Body: contract.ErrorPayload{}},
			{
				Status:      403,
				Description: specForbiddenWorkspaceOrPermissionMismatchDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 404, Description: "Caller session not found", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func spawnAgentSessionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/agent/spawn",
		AppAccess:   AppAccessDenied,
		OperationID: "spawnAgentSession",
		Summary:     "Spawn a narrowed child session for the calling agent",
		Tags:        []string{specAgentKey, specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		RequestBody: contract.AgentSpawnRequest{},
		Responses: []ResponseSpec{
			{Status: 201, Description: specCreatedDescription, Body: contract.AgentSpawnResponse{}},
			{Status: 401, Description: specAgentCallerIdentityIsMissingDescription, Body: contract.ErrorPayload{}},
			{Status: 403, Description: "Spawn permission denied", Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Spawn limit conflict", Body: contract.ErrorPayload{}},
			{Status: 422, Description: "Invalid spawn request", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
