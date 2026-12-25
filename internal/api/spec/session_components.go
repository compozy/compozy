package spec

import "github.com/compozy/compozy/internal/api/contract"

func sessionComponentOperations() []OperationSpec {
	const path = "/api/sessions/{session_id}/components"
	parameters := []ParameterSpec{
		pathParam("session_id", "Session id"),
		queryParam("profile", "Profile owning the session", false),
	}
	actionParameters := append(append([]ParameterSpec(nil), parameters...), pathParam("block_id", "Component block id"))
	return []OperationSpec{
		{
			Method: httpMethodPost, Path: "/api/session-components/image", OperationID: "readComponentImage",
			Summary: "Read a public HTTPS image for the local transcript",
			Tags:    []string{specSessionsKey}, Transports: []Transport{TransportHTTP},
			Stability: schemaStabilityExperimental, AppAccess: AppAccessDenied,
			RequestBody: contract.ComponentImageRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Raster image", Body: binaryResponse{}, ContentType: specBinaryContentType},
				{Status: 400, Description: "Invalid image request", Body: contract.ErrorPayload{}},
				{Status: 415, Description: "Unsupported image type or size", Body: contract.ErrorPayload{}},
				{Status: 502, Description: "Image unavailable", Body: contract.ErrorPayload{}},
			},
		},
		{
			Method: httpMethodGet, Path: path + "/library", OperationID: "getSessionComponentLibrary",
			Summary: "Get the OpenUI library for the session's workspace and profile",
			Tags:    []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Stability: schemaStabilityExperimental, AppAccess: AppAccessAllowed,
			Parameters: parameters,
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionComponentLibraryResponse{}},
				{Status: 403, Description: "Workspace access denied", Body: contract.ErrorPayload{}},
				{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			},
		},
		resolveSessionComponentOperation(path, parameters),
		{
			Method: httpMethodGet, Path: path + "/{block_id}/actions", OperationID: "getSessionComponentActions",
			Summary: "List the snapshot action ids currently available to the operator",
			Tags:    []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Stability: schemaStabilityExperimental, AppAccess: AppAccessDenied,
			Parameters: actionParameters,
			Responses: []ResponseSpec{
				{Status: 200, Description: "Available action ids", Body: contract.SessionComponentActionsResponse{}},
				{Status: 403, Description: "component_action_forbidden", Body: contract.ErrorPayload{}},
				{Status: 404, Description: "Session or component block not found", Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodPost,
			Path:        path + "/{block_id}/actions/{action_id}",
			OperationID: "runSessionComponentAction",
			Summary:     "Run an action by its persisted component reference",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Stability:   schemaStabilityExperimental,
			AppAccess:   AppAccessDenied,
			Parameters:  append(actionParameters, pathParam("action_id", "Action id in the component")),
			RequestBody: contract.RunSessionComponentActionRequest{},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Action completed", Body: contract.RunSessionComponentActionResponse{}},
				{Status: 202, Description: "Tool approval pending", Body: contract.RunSessionComponentActionResponse{}},
				{Status: 403, Description: "component_action_forbidden", Body: contract.ErrorPayload{}},
				{
					Status:      404,
					Description: "component_block_not_found, component_action_not_found or component_live_not_found",
					Body:        contract.ErrorPayload{},
				},
				{
					Status:      409,
					Description: "component_extension_inactive or component_action_stale",
					Body:        contract.ErrorPayload{},
				},
				{Status: 422, Description: "component_action_invalid_input", Body: contract.ErrorPayload{}},
			},
		},
	}
}

// resolveSessionComponentOperation documents the resolve route that persists one OpenUI node.
func resolveSessionComponentOperation(path string, parameters []ParameterSpec) OperationSpec {
	return OperationSpec{
		Method: httpMethodPost, Path: path + "/resolve", OperationID: "resolveSessionComponent",
		Summary: "Resolve and persist one OpenUI extension node",
		Tags:    []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
		Stability: schemaStabilityExperimental, AppAccess: AppAccessAllowed,
		Parameters:  parameters,
		RequestBody: contract.ResolveSessionComponentRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Finalized snapshot", Body: contract.ResolveSessionComponentResponse{}},
			{
				Status:      400,
				Description: "Aggregate or invalid profile selection",
				Body:        contract.ProfileErrorPayload{},
			},
			{Status: 403, Description: "Workspace access denied", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "component_extension_inactive", Body: contract.ErrorPayload{}},
			{Status: 422, Description: "component_unknown, component_props_invalid or component_resolve_limit",
				Body: contract.ErrorPayload{}},
		},
	}
}
