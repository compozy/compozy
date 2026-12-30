package spec

import "github.com/compozy/compozy/internal/api/contract"

const specAPISettingsAlwaysOnPath = "/api/settings/always-on"

func getSettingsAlwaysOnOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specAPISettingsAlwaysOnPath,
		AppAccess:   AppAccessDenied,
		OperationID: "getSettingsAlwaysOn",
		Summary:     "Read the always-on settings",
		Tags:        []string{specSettingsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SettingsAlwaysOnResponse{}},
			{Status: 400, Description: specInvalidSettingsScopeDescription, Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: specConflictingSettingsChangeDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func updateSettingsAlwaysOnOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPatch,
		Path:        specAPISettingsAlwaysOnPath,
		AppAccess:   AppAccessDenied,
		OperationID: "updateSettingsAlwaysOn",
		Summary:     "Update the always-on settings",
		Tags:        []string{specSettingsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		RequestBody: contract.UpdateSettingsAlwaysOnRequest{},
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
