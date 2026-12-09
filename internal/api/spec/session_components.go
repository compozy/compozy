package spec

import "github.com/compozy/compozy/internal/api/contract"

func sessionComponentOperations() []OperationSpec {
	const path = "/api/sessions/{session_id}/components"
	parameters := []ParameterSpec{
		pathParam("session_id", "Session id"),
		queryParam("profile", "Profile owning the session", false),
	}
	return []OperationSpec{
		{
			Method: httpMethodGet, Path: path + "/library", OperationID: "getSessionComponentLibrary",
			Summary: "Get the OpenUI library for the session's workspace and profile",
			Tags:    []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Stability: schemaStabilityExperimental, AppAccess: AppAccessDenied,
			Parameters: parameters,
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionComponentLibraryResponse{}},
				{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method: httpMethodPost, Path: path + "/resolve", OperationID: "resolveSessionComponent",
			Summary: "Resolve and persist one OpenUI extension node",
			Tags:    []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Stability: schemaStabilityExperimental, AppAccess: AppAccessDenied,
			Parameters:  parameters,
			RequestBody: contract.ResolveSessionComponentRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Finalized snapshot", Body: contract.ResolveSessionComponentResponse{}},
				{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
				{Status: 409, Description: "component_extension_inactive", Body: contract.ErrorPayload{}},
				{Status: 422, Description: "component_unknown, component_props_invalid or component_resolve_limit",
					Body: contract.ErrorPayload{}},
			},
		},
	}
}
