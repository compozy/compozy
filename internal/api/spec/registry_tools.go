package spec

import "github.com/compozy/compozy/internal/api/contract"

const specAgentOrProfileNotFoundDescription = "Agent or profile not found"

func registryToolOperations() []OperationSpec {
	return []OperationSpec{
		listToolsOperationSpec(),
		searchToolsOperationSpec(),
		getToolOperationSpec(),
		createToolApprovalOperationSpec(),
		invokeToolOperationSpec(),
		listSessionToolsOperationSpec(),
		searchSessionToolsOperationSpec(),
	}
}
func listToolsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/tools",
		AppAccess:   AppAccessDenied,
		OperationID: "listTools",
		Summary:     "List operator-visible registry tools",
		Tags:        []string{specToolsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			enumQueryParam(
				"view",
				"Use summary for pickers and tables. The default is full.",
				[]string{"summary", "full"},
			),
			queryParam("workspace_id", "Effective workspace id", false),
			queryParam(specWorkspaceKey, "Effective workspace reference", false),
			queryParam("session_id", "Effective session id", false),
			queryParam("agent_name", "Effective agent name", false),
		),
		Responses: []ResponseSpec{
			{
				Status:            200,
				Description:       "The default projection includes schemas. Use view=summary to get the compact JSON representation.",
				Body:              contract.ToolsResponse{},
				AdditionalContent: map[string]any{contract.ToolSummaryMediaType: contract.ToolSummariesResponse{}},
			},
			{Status: 304, Description: "The visible registry projection has not changed"},
			profileOrToolResponse(400, "Invalid view or profile selection"),
			profileOrToolResponse(404, specAgentOrProfileNotFoundDescription),
			profileToolResponse(409, "Profile archived or unavailable"),
			{Status: 500, Description: specInternalDaemonErrorDescription, Body: contract.ToolErrorResponse{}},
			{Status: 503, Description: specToolRegistryUnavailableDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func searchToolsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/tools/search",
		AppAccess:   AppAccessDenied,
		OperationID: "searchTools",
		Summary:     "Search operator-visible registry tools (default 20, maximum 100 per page)",
		Tags:        []string{specToolsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(),
		RequestBody: contract.ToolSearchRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.ToolsResponse{}},
			profileOrToolResponse(400, "Malformed search request or invalid profile selection"),
			profileOrToolResponse(404, specAgentOrProfileNotFoundDescription),
			profileToolResponse(409, "Profile archived or unavailable"),
			{Status: 500, Description: specInternalDaemonErrorDescription, Body: contract.ToolErrorResponse{}},
			{Status: 503, Description: specToolRegistryUnavailableDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func getToolOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/tools/{id}",
		AppAccess:   AppAccessDenied,
		OperationID: "getTool",
		Summary:     "Get one operator-visible registry tool",
		Tags:        []string{specToolsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			pathParam("id", "Canonical tool id"),
			queryParam("workspace_id", "Effective workspace id", false),
			queryParam(specWorkspaceKey, "Effective workspace reference", false),
			queryParam("session_id", "Effective session id", false),
			queryParam("agent_name", "Effective agent name", false),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.ToolResponse{}},
			profileOrToolResponse(400, "Invalid tool id or profile selection"),
			profileOrToolResponse(404, "Tool or profile not found"),
			profileToolResponse(409, "Profile archived or unavailable"),
			{Status: 500, Description: specInternalDaemonErrorDescription, Body: contract.ToolErrorResponse{}},
			{Status: 503, Description: specToolRegistryUnavailableDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func createToolApprovalOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/tools/{id}/approvals",
		AppAccess:   AppAccessDenied,
		OperationID: "createToolApproval",
		Summary:     "Mint a local single-use approval token for one tool invocation",
		Tags:        []string{specToolsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(pathParam("id", "Canonical tool id")),
		RequestBody: contract.ToolApprovalRequest{},
		Responses: []ResponseSpec{
			{Status: 201, Description: specCreatedDescription, Body: contract.ToolApprovalResponse{}},
			profileOrToolResponse(400, "Invalid approval request or profile selection"),
			{Status: 403, Description: "Approval denied", Body: contract.ToolErrorResponse{}},
			profileOrToolResponse(404, "Tool or profile not found"),
			profileToolResponse(409, "Profile archived or unavailable"),
			{Status: 500, Description: specInternalDaemonErrorDescription, Body: contract.ToolErrorResponse{}},
			{Status: 503, Description: "Tool approval service unavailable", Body: contract.ErrorPayload{}},
		},
	}
}
func invokeToolOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/tools/{id}/invoke",
		AppAccess:   AppAccessDenied,
		OperationID: "invokeTool",
		Summary:     "Invoke a registry tool through executable dispatch",
		Tags:        []string{specToolsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(pathParam("id", "Canonical tool id")),
		RequestBody: contract.ToolInvokeRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Completed", Body: contract.ToolInvokeResponse{}},
			{Status: 202, Description: "Approval required", Body: contract.ToolErrorResponse{}},
			{
				Status: 400, Description: "Invalid request, remote_caller_override_forbidden or tool_not_forwardable",
				Bodies: responseBodiesOf(
					responseBodyOf[contract.ProfileErrorPayload](),
					responseBodyOf[contract.ToolErrorResponse](),
					responseBodyOf[contract.ErrorPayload](),
				),
			},
			{
				Status: 403, Description: "Invocation denied or remote_scope_denied",
				Bodies: responseBodiesOf(
					responseBodyOf[contract.ToolErrorResponse](),
					responseBodyOf[contract.ErrorPayload](),
				),
			},
			profileOrToolResponse(404, "Tool or profile not found"),
			profileOrToolResponse(409, "Tool conflict or profile archived or unavailable"),
			{Status: 422, Description: "Tool unavailable or not executable", Body: contract.ToolErrorResponse{}},
			{Status: 500, Description: specInternalDaemonErrorDescription, Body: contract.ToolErrorResponse{}},
			{Status: 502, Description: "Backend adapter failure", Body: contract.ToolErrorResponse{}},
			{Status: 503, Description: specToolRegistryUnavailableDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func listSessionToolsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/tools",
		AppAccess:   AppAccessAllowed,
		OperationID: "listSessionTools",
		Summary:     "List session-callable registry tools",
		Tags:        []string{specSessionsKey, specToolsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			queryParam("agent_name", "Effective agent name", false),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.ToolsResponse{}},
			sessionToolNotFoundResponse(),
			{Status: 500, Description: specInternalDaemonErrorDescription, Body: contract.ToolErrorResponse{}},
			{Status: 503, Description: specToolRegistryUnavailableDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func searchSessionToolsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/tools/search",
		AppAccess:   AppAccessAllowed,
		OperationID: "searchSessionTools",
		Summary:     "Search session-callable registry tools",
		Tags:        []string{specSessionsKey, specToolsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		RequestBody: contract.ToolSearchRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.ToolsResponse{}},
			{Status: 400, Description: "Malformed search request", Body: contract.ToolErrorResponse{}},
			sessionToolNotFoundResponse(),
			{Status: 500, Description: specInternalDaemonErrorDescription, Body: contract.ToolErrorResponse{}},
			{Status: 503, Description: specToolRegistryUnavailableDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionToolNotFoundResponse() ResponseSpec {
	return ResponseSpec{
		Status: 404, Description: "Session or agent not found",
		Bodies: responseBodiesOf(
			responseBodyOf[contract.ErrorPayload](),
			responseBodyOf[contract.ToolErrorResponse](),
		),
	}
}

func profileToolResponse(status int, description string) ResponseSpec {
	return ResponseSpec{Status: status, Description: description, Body: contract.ProfileErrorPayload{}}
}

func profileOrToolResponse(status int, description string) ResponseSpec {
	return ResponseSpec{
		Status: status, Description: description,
		Bodies: responseBodiesOf(
			responseBodyOf[contract.ProfileErrorPayload](),
			responseBodyOf[contract.ToolErrorResponse](),
		),
	}
}
