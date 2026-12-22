package spec

import "github.com/compozy/compozy/internal/api/contract"

func providerAdapterOperations() []OperationSpec {
	return []OperationSpec{
		providerAdapterOperation("check", "checkProviderAdapter",
			"Read the npm registry for a newer adapter release without an install", 200,
			ResponseSpec{Status: 502, Description: "npm registry check failed", Body: contract.ErrorPayload{}}),
		providerAdapterOperation("update", "updateProviderAdapter",
			"Start an install of the newest adapter release for new sessions", 202),
		providerAdapterOperation("rollback", "rollbackProviderAdapter",
			"Use the previous adapter version for new sessions", 200),
	}
}

func providerAdapterOperation(
	action, operationID, summary string, status int, extra ...ResponseSpec,
) OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/providers/{provider_id}/adapter/" + action,
		AppAccess:   AppAccessDenied,
		OperationID: operationID,
		Summary:     summary,
		Tags:        []string{specProvidersKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  []ParameterSpec{pathParam("provider_id", "CompozyOS provider id")},
		Responses: append([]ResponseSpec{
			{Status: status, Description: "Adapter status after the action", Body: contract.ProviderAdapterResponse{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: specProviderNotFoundDescription, Body: contract.ErrorPayload{}},
			{
				Status: 409,
				Description: "The provider has no managed adapter, another adapter operation is in progress, " +
					"or no previous version is installed",
				Body: contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		}, extra...),
	}
}
