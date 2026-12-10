package spec

import "github.com/compozy/compozy/internal/api/contract"

const specExtensionComponentsPath = specAPIExtensionsPath + "/components"

func listExtensionComponentsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specExtensionComponentsPath,
		AppAccess:   AppAccessDenied,
		Stability:   schemaStabilityExperimental,
		OperationID: "listExtensionComponents",
		Summary:     "List transcript component declarations and their status",
		Tags:        []string{specExtensionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			queryParam("extension", "Filter by exact extension name", false),
			queryParam("workspace", specExtensionWorkspaceParamDescription, false),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.ExtensionComponentsResponse{}},
			{Status: 400, Description: cmdPaletteInvalidRequestDescription, Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: specExtensionServiceIsNotConfiguredDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func renderExtensionComponentOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        specExtensionComponentsPath + "/render",
		AppAccess:   AppAccessDenied,
		Stability:   schemaStabilityExperimental,
		OperationID: "renderExtensionComponent",
		Summary:     "Preview a transcript component without saving it",
		Tags:        []string{specExtensionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(),
		RequestBody: contract.RenderExtensionComponentRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.RenderExtensionComponentResponse{}},
			{Status: 400, Description: cmdPaletteInvalidRequestDescription, Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Component extension is inactive", Body: contract.ErrorPayload{}},
			{
				Status:      422,
				Description: "Unknown component, invalid props, or invalid block",
				Body:        contract.ErrorPayload{},
			},
			{Status: 503, Description: "Component extension is unavailable", Body: contract.ErrorPayload{}},
			{Status: 504, Description: "Component render timed out", Body: contract.ErrorPayload{}},
		},
	}
}
