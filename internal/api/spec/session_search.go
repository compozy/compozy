package spec

import "github.com/compozy/compozy/internal/api/contract"

const (
	specSessionSearchPath             = "/api/sessions/search"
	sessionSearchLabelsConflictDetail = "A label of the filter changed or the label catalog revision is old"
)

func sessionSearchOperations() []OperationSpec {
	return []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        specSessionSearchPath,
			AppAccess:   AppAccessDenied,
			OperationID: "searchSessions",
			Summary:     "Search sessions by title and by the text of their messages",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters:  sessionSearchParameters(),
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionSearchResponse{}},
				{
					Status: 400,
					Description: "session_search_query_required, session_search_query_too_long or " +
						"session_search_parameter_invalid",
					Body: contract.ErrorPayload{},
				},
				{Status: 403, Description: sessionCatalogDeniedDescription, Body: contract.ErrorPayload{}},
				{Status: 404, Description: "Project or profile does not exist", Body: contract.ErrorPayload{}},
				{Status: 409, Description: sessionSearchLabelsConflictDetail, Body: contract.ErrorPayload{}},
				{Status: 410, Description: workspaceRootMissingDescription, Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
				{
					Status: 503, Description: specServiceUnavailableDependentServiceMissingDescription,
					Body: contract.ErrorPayload{},
				},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        specSessionSearchPath + "/preview",
			AppAccess:   AppAccessDenied,
			OperationID: "previewSessionSearch",
			Summary:     "Read the messages around one search match and a window of the matches of its session",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: withProfileScope(
				queryParam("session_id", "Session to read, as match.session_id names it", true),
				sessionSearchSequenceParameter(),
				queryParam(
					"q",
					"Search text of at most 512 bytes; its words mark the messages, its filters do not",
					false,
				),
				ParameterSpec{
					Name: "from", In: specParameterInQuery, Kind: specArrayKind, Enum: []string{"me", specAgentKey},
					Description: "Repeatable author of the matches; without it, the matches of every author count",
				},
			),
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionSearchPreviewResponse{}},
				{
					Status: 400, Description: "session_search_query_too_long or session_search_parameter_invalid",
					Body: contract.ErrorPayload{},
				},
				{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
				{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
				{Status: 409, Description: "session_search_match_gone", Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
				{
					Status: 503, Description: specServiceUnavailableDependentServiceMissingDescription,
					Body: contract.ErrorPayload{},
				},
			},
		},
	}
}

func sessionSearchSequenceParameter() ParameterSpec {
	param := intQueryParam(
		"sequence",
		"Message to select and center of the matches; "+
			"without it, the answer has the last five messages and the first matches",
	)
	param.Format = specFormatInt64
	return param
}

func sessionSearchParameters() []ParameterSpec {
	archive := enumQueryParam("archive", "Archived sessions", []string{specIncludeKey, specOnlyKey, specExcludeKey})
	archive.Default = specIncludeKey
	later := enumQueryParam("later", "Later sessions", []string{specIncludeKey, specOnlyKey, specExcludeKey})
	later.Default = specIncludeKey
	params := []ParameterSpec{
		queryParam(
			"q",
			"Text to find, 1 to 512 bytes. Every word must match in one message or title. Supports \"exact phrase\", "+
				"from:, project:, agent:, before:, after:, is:, file: and cmd:",
			true,
		),
		intQueryParam("limit", "Results in each group, 1 to 50; defaults to 20"),
		archive,
		later,
		queryParam("badge", "Filter by comma-separated exact session badges before each group limit", false),
		queryParam("workspace_id", "Workspace id or path", false),
		boolQueryParam("all_workspaces", "Use the explicit all-workspaces aggregate"),
		workspaceIDsQueryParam("Project IDs or @user; repeatable, requires all_workspaces"),
		sessionMatchQueryParam(sessionCatalogWorkspaceMatchParam, "Project match mode; requires workspace_ids"),
		queryParam("agent", "Filter by exact agent definition name; cannot be combined with agents", false),
		sessionIncludeCapabilitiesQueryParam(),
	}
	params = append(params, sessionCatalogKindAgentModelParameters()...)
	for _, param := range sessionLabelParameters() {
		switch param.Name {
		case "label", "exclude_label", "unlabeled", "without_label_group", "label_catalog_revision":
			params = append(params, param)
		}
	}
	return withProfileScope(params...)
}
