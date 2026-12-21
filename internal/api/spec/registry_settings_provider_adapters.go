package spec

import "github.com/compozy/compozy/internal/api/contract"

const specAPISettingsProviderAdaptersPath = "/api/settings/provider-adapters"

func getSettingsProviderAdaptersOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specAPISettingsProviderAdaptersPath,
		AppAccess:   AppAccessDenied,
		OperationID: "getSettingsProviderAdapters",
		Summary:     "Read the managed ACP adapter settings section",
		Tags:        []string{specSettingsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SettingsProviderAdaptersResponse{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func updateSettingsProviderAdaptersOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPatch,
		Path:        specAPISettingsProviderAdaptersPath,
		AppAccess:   AppAccessDenied,
		OperationID: "updateSettingsProviderAdapters",
		Summary:     "Update the managed ACP adapter settings section",
		Tags:        []string{specSettingsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		RequestBody: contract.SettingsProviderAdaptersUpdateRequest{},
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "OK",
				Body:        contract.SettingsApplyResponse{},
				Headers:     settingsRevisionDeprecationHeaders(),
			},
			{Status: 400, Description: specInvalidSettingsPayloadDescription, Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: specConflictingSettingsChangeDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
