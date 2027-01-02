package spec

import "github.com/compozy/compozy/internal/api/contract"

// registrySubagentOperations describes the roster and subagent lifecycle actions.
func registrySubagentOperations() []OperationSpec {
	const subagentPath = "/api/workspaces/{workspace_id}/subagents/{subagent_id}"
	return []OperationSpec{
		workspaceSessionCatalogListOperation(),
		subagentMutationOperation(
			httpMethodPost,
			subagentPath+"/archive",
			"archiveSubagent",
			"Archive a settled subagent",
			nil,
		),
		subagentMutationOperation(
			httpMethodPost,
			subagentPath+"/unarchive",
			"unarchiveSubagent",
			"Restore an archived subagent",
			nil,
		),
		subagentMutationOperation(
			httpMethodPatch,
			subagentPath,
			"renameSubagent",
			"Rename a delegated subagent",
			contract.SubagentRenameRequest{},
		),
		listSessionSubagentsOperation(),
		{
			Method:      httpMethodGet,
			Path:        subagentPath,
			AppAccess:   AppAccessAllowed,
			OperationID: "getSubagent",
			Summary:     "Read one subagent",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{
				pathParam("workspace_id", "Workspace id"),
				pathParam("subagent_id", "Subagent id"),
			},
			Responses: subagentResponses(200, contract.SubagentPayload{}),
		},
		{
			Method:      httpMethodPost,
			Path:        subagentPath + "/cancel",
			AppAccess:   AppAccessAllowed,
			OperationID: "cancelSubagent",
			Summary:     "Cancel a delegated subagent",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileSelector(
				pathParam("workspace_id", "Workspace id"),
				pathParam("subagent_id", "Subagent id"),
			),
			RequestBody: contract.SubagentCancelRequest{},
			Responses: append(subagentResponses(202, contract.SubagentCancelPayload{}),
				ResponseSpec{Status: 409, Description: "Subagent is not cancelable", Body: contract.ErrorPayload{}}),
		},
		{
			Method:      httpMethodPost,
			Path:        subagentPath + "/return",
			AppAccess:   AppAccessAllowed,
			OperationID: "returnSubagent",
			Summary:     "Retry failed subagent returns",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileSelector(
				pathParam("workspace_id", "Workspace id"),
				pathParam("subagent_id", "Subagent id"),
			),
			Responses: append(
				subagentResponses(202, contract.SubagentPayload{}),
				ResponseSpec{
					Status:      409,
					Description: "Subagent return expired or unnecessary",
					Body:        contract.ErrorPayload{},
				},
			),
		},
		deleteSubagentOperation(subagentPath),
	}
}

func deleteSubagentOperation(path string) OperationSpec {
	return OperationSpec{
		Method:      httpMethodDelete,
		Path:        path,
		AppAccess:   AppAccessAllowed,
		OperationID: "deleteSubagent",
		Summary:     "Delete a delegated subagent and its child session",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			pathParam("workspace_id", "Workspace id"),
			pathParam("subagent_id", "Subagent id"),
			sessionProcessPolicyParameter(),
			boolQueryParam("with_children", "Also delete descendants of the subagent's child session"),
		),
		Responses: append(
			append(
				[]ResponseSpec{{Status: 204, Description: specNoContentDescription}},
				subagentErrorResponses()...,
			),
			ResponseSpec{
				Status:      409,
				Description: "Subagent cannot be deleted or process termination could not be verified",
				Body:        contract.ErrorPayload{},
			},
		),
	}
}

func listSessionSubagentsOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/subagents",
		AppAccess:   AppAccessAllowed,
		OperationID: "listSessionSubagents", Summary: "List a session's subagents", Tags: []string{specSessionsKey},
		Transports: []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Parent session id"),
			enumQueryParam("origin", "Subagent origin", []string{"delegated", "provider_native"}),
			enumQueryParam(
				"archived",
				"Archive filter. Defaults to include for archived parents and exclude otherwise.",
				[]string{specExcludeKey, specIncludeKey, specOnlyKey},
			),
			queryParam("status", "Comma-separated subagent statuses", false),
			intQueryParam("limit", "Subagents per page (default 50, maximum 200)"),
			queryParam("cursor", "Opaque next_cursor from the previous page", false),
			enumQueryParam(
				"order",
				"Row order: newest first (default), or most urgent first (waiting, working, failed, queued, settled) then newest",
				[]string{"newest", "urgency"},
			),
		},
		Responses: subagentResponses(200, contract.SubagentListPayload{}),
	}
}

func subagentMutationOperation(method, path, id, summary string, request any) OperationSpec {
	return OperationSpec{
		Method:      method,
		Path:        path,
		OperationID: id,
		Summary:     summary,
		AppAccess:   AppAccessAllowed,
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			pathParam("workspace_id", "Workspace id"),
			pathParam("subagent_id", "Subagent id"),
		),
		RequestBody: request,
		Responses: append(subagentResponses(200, contract.SubagentPayload{}),
			ResponseSpec{Status: 409, Description: "Subagent lifecycle conflict", Body: contract.ErrorPayload{}}),
	}
}

func subagentResponses(status int, body any) []ResponseSpec {
	return append(
		[]ResponseSpec{{Status: status, Description: specSuccessDescription, Body: body}},
		subagentErrorResponses()...,
	)
}

func subagentErrorResponses() []ResponseSpec {
	return []ResponseSpec{
		{Status: 400, Description: cmdPaletteInvalidRequestDescription, Body: contract.ErrorPayload{}},
		{Status: 403, Description: "Capability denied", Body: contract.ErrorPayload{}},
		{Status: 404, Description: "Session or subagent not found", Body: contract.ErrorPayload{}},
		{Status: 503, Description: "Subagents unavailable", Body: contract.ErrorPayload{}},
		{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
	}
}

func workspaceSessionCatalogListOperation() OperationSpec {
	operation := sessionCatalogListOperation()
	operation.Path = "/api/workspaces/{workspace_id}/sessions"
	operation.OperationID = "listWorkspaceSessions"
	parameters := []ParameterSpec{pathParam("workspace_id", "Workspace id")}
	for _, parameter := range operation.Parameters {
		switch parameter.Name {
		case specWorkspaceIDKey, "all_workspaces", sessionCatalogWorkspaceMatchParam:
			continue
		}
		parameters = append(parameters, parameter)
	}
	operation.Parameters = parameters
	return operation
}
