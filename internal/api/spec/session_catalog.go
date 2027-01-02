package spec

import "github.com/compozy/compozy/internal/api/contract"

const (
	subagentVisibilityDescription = "Subagent visibility defaults to include. Use exclude to hide local subagents " +
		"and keep those started by another computer. Use only for all subagents."
	sessionCatalogDeniedDescription        = "Catalog access denied (session_label_forbidden for label queries)"
	sessionCatalogKindParam                = "kind"
	sessionCatalogWorkspaceMatchParam      = "workspace_match"
	agentIdentityDeniedDescription         = "Agent identity is denied"
	sessionAttentionUnavailableDescription = "Session attention is unavailable"
	finishedAutomationParamDescription     = "Exclude settled automation-run sessions; " +
		"search, type, parent, root, archive=only and later=only reads ignore it"
	automationParamDescription = "Exclude every automation job or trigger run session the operator has not prompted, " +
		"whatever its state; search, type, parent, root, archive=only and later=only reads ignore it"
	automationFacetsParamDescription = "Exclude every automation job or trigger run session the operator has not " +
		"prompted from the counts, whatever its state; facets ignore the text query, so the counts keep excluding " +
		"runs a search can list. type, parent, root, archive=only and later=only reads ignore it"
)

func sessionCatalogOperations() []OperationSpec {
	return append(sessionLabelOperations(), []OperationSpec{
		sessionCatalogListOperation(),
		sessionRowsOperation(false),
		sessionRowsOperation(true),
		sessionCatalogFacetsOperation(),
		sessionCatalogStreamOperation(),
		sessionMessagesOperation(),
		sessionWaitOperation(),
		sessionPromptCancelOperation(),
		sessionQuotaWaitCancelOperation(),
		sessionPresenceOperation(),
		sessionInteractionsOperation(),
		sessionPendingInteractionsOperation(),
		sessionAttentionSummaryOperation(),
		sessionAgentChoicesOperation(),
	}...)
}

func sessionPromptCancelOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/cancel",
		AppAccess:   AppAccessAllowed,
		OperationID: "cancelSessionPrompt",
		Summary:     "Cancel the active session prompt",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Cancellation result", Body: contract.SessionPromptCancelResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionWaitOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/wait",
		AppAccess:   AppAccessAllowed,
		OperationID: "waitForSession",
		Summary:     "Wait for a session state",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		RequestBody: contract.SessionWaitRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Wait completed or timed out", Body: contract.SessionWaitResponse{}},
			{Status: 400, Description: "Malformed wait request", Body: contract.ErrorPayload{}},
			{Status: 404, Description: authoredContextSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Wait limit reached or registration in use", Body: contract.ErrorPayload{}},
			{Status: 410, Description: "Session gone or wait registration expired", Body: contract.ErrorPayload{}},
			{Status: 422, Description: "Invalid wait request", Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Session wait is unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionCatalogListOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specSessionsPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "listSessions",
		Summary:     "List sessions",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  sessionCatalogListParameters(),
		Responses:   sessionCatalogListResponses(),
	}
}

func sessionIncludeCapabilitiesQueryParam() ParameterSpec {
	return boolQueryParam(
		"include_capabilities",
		"Include the slash commands, the provider capabilities and the permission policy of each session. "+
			"The default is true. With false, these fields are empty and a page is small; "+
			"the read of one session always has them.",
	)
}

// sessionCatalogListParameters lists the catalog read's filters: scope and
// population first, then the shelf visibilities, ordering and paging.
func sessionCatalogListParameters() []ParameterSpec {
	params := []ParameterSpec{
		queryParam("workspace_id", "Workspace id or path", false),
		boolQueryParam("all_workspaces", "Use the explicit all-workspaces aggregate"),
		workspaceIDsQueryParam("Project IDs or @user; repeatable, requires all_workspaces"),
		sessionMatchQueryParam(sessionCatalogWorkspaceMatchParam, "Project match mode; requires workspace_ids"),
		boolQueryParam("include_health", "Include metadata-only health for returned sessions"),
		sessionIncludeCapabilitiesQueryParam(),
		boolQueryParam(
			"include_ancestors",
			"Include ancestors outside the ranked page without changing the total or cursor. "+
				"Pinned order ignores this option with the default matching scope.",
		),
		sessionAncestorScopeQueryParam(),
		boolQueryParam("skip_total", "Omit the exact catalog count for a bounded cursor read"),
		boolQueryParam("exclude_instance_main", "Exclude always-on main sessions from the page and its total"),
		sessionInstanceThreadsQueryParam(),
		boolQueryParam("exclude_finished_automation", finishedAutomationParamDescription),
		boolQueryParam("exclude_automation", automationParamDescription),
		enumQueryParam(
			"state",
			"Filter by exact session state",
			[]string{"starting", specActiveKey, "stopping", specStoppedKey},
		),
		enumQueryParam("type", "Filter by exact session type", sessionCatalogTypeValues()),
		queryParam("agent", "Filter by exact agent definition name; cannot be combined with agents", false),
		queryParam("annotation_namespace", "Filter by exact session annotation namespace", false),
		queryParam("annotation_key", "Filter by exact session annotation group key", false),
	}
	params = append(params, sessionCatalogKindAgentModelParameters()...)
	params = append(params, sessionCatalogRowParameters()...)
	params = append(params, sessionLabelParameters()...)
	return withProfileScope(params...)
}

func sessionCatalogRowParameters() []ParameterSpec {
	return []ParameterSpec{
		enumQueryParam(
			"subagents",
			subagentVisibilityDescription,
			[]string{specIncludeKey, specExcludeKey, specOnlyKey},
		),
		enumQueryParam("children", "Managed child visibility", []string{specIncludeKey, specExcludeKey}),
		queryParam("parent", "Filter by exact parent session id", false),
		queryParam("root", "Filter by exact root session id (includes the root itself)", false),
		queryParam(
			"exclude_root",
			"Leave out this session and every session rooted at it (for example, a session's own tree)",
			false,
		),
		queryParam("worktree", "Filter by exact bound worktree id", false),
		queryParam("folder", "Filter by session folder id or @root for unfoldered sessions; "+
			"descendants follow their thread's folder. Requires one workspace and profile", false),
		queryParam(
			"q",
			"Search session id, name, agent, or provider; title_agent searches visible title and agent",
			false,
		),
		enumQueryParam(
			"search_fields",
			"Select visible title/agent search instead of the default catalog fields",
			[]string{"title_agent"},
		),
		boolQueryParam("resumable", "Only list sessions eligible for explicit attach"),
		boolQueryParam("attention", "Only list sessions in the needs-you attention class"),
		{
			Name:        "board_column",
			In:          specParameterInQuery,
			Kind:        specArrayKind,
			Description: "Repeatable board column filter: needs_you, working, waiting, in_review, done",
		},
		queryParam("badge", "Filter by comma-separated exact session badges", false),
		enumQueryParam(
			"archive",
			"Archived session visibility",
			[]string{specExcludeKey, specOnlyKey, specIncludeKey},
		),
		enumQueryParam(
			"later",
			"Visibility of sessions parked in Later; excluded by default",
			[]string{specExcludeKey, specOnlyKey, specIncludeKey},
		),
		enumQueryParam(
			"pinned",
			"Visibility of pinned sessions and the subtrees their pins carry; included by default",
			[]string{specExcludeKey, specOnlyKey, specIncludeKey},
		),
		enumQueryParam(
			"sort",
			"Stable session ordering; pinned (the operator's Pinned order, pages by pin with each pin's "+
				"subtree) requires pinned=only",
			[]string{
				"recent",
				"created",
				"name",
				"last_activity",
				"attention",
				"navigator",
				"manual",
				"pinned",
				"label",
			},
		),
		queryParam("cursor", "Opaque next_cursor from the previous page", false),
		intQueryParam("limit", "Sessions per page (1-100)"),
	}
}

func sessionCatalogKindAgentModelParameters() []ParameterSpec {
	return []ParameterSpec{
		{
			Name: sessionCatalogKindParam, In: specParameterInQuery, Kind: specArrayKind,
			Enum:        []string{"root", "child", "subagent", "always_on"},
			Description: "Repeatable session kinds; any selected value matches",
		},
		sessionMatchQueryParam("kind_match", "Session kind match mode"),
		{
			Name: "agents", In: specParameterInQuery, Kind: specArrayKind,
			Description: "Repeatable exact agent definition names; cannot be combined with agent",
		},
		sessionMatchQueryParam("agents_match", "Agent match mode"),
		{
			Name: "model", In: specParameterInQuery, Kind: specArrayKind,
			Description: "Repeatable effective provider/model selectors; provider/* matches any model of that provider",
		},
		sessionMatchQueryParam("model_match", "Model match mode"),
	}
}

func sessionMatchQueryParam(name, description string) ParameterSpec {
	param := enumQueryParam(name, description, []string{"is", "is_not"})
	param.Default = "is"
	return param
}

func sessionAncestorScopeQueryParam() ParameterSpec {
	param := enumQueryParam(
		"ancestor_scope",
		"With include_ancestors, matching applies the list filters; thread includes all authorized ancestors",
		[]string{"matching", "thread"},
	)
	param.Default = "matching"
	return param
}

func sessionPresenceOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/presence",
		AppAccess:   AppAccessAllowed,
		OperationID: "updateSessionPresence",
		Summary:     "Update operator session presence",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		RequestBody: contract.SessionPresenceRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Presence lease acquired", Body: contract.SessionPresenceResponse{}},
			{Status: 204, Description: "Presence lease renewed or released"},
			{Status: 400, Description: "Invalid presence request", Body: contract.ErrorPayload{}},
			{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Session or lease not found", Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Presence lease ownership mismatch", Body: contract.ErrorPayload{}},
			{Status: 503, Description: sessionAttentionUnavailableDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionPendingInteractionsOperation() OperationSpec {
	operation := sessionInteractionsOperation()
	operation.Path = "/api/workspaces/{workspace_id}/sessions/{session_id}/pending-interactions"
	operation.OperationID = "listSessionPendingInteractions"
	return operation
}

func sessionInteractionsOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/interactions",
		AppAccess:   AppAccessAllowed,
		OperationID: "listSessionInteractions",
		Summary:     "List pending session interactions",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			boolQueryParam("descendants", "Include descendant sessions in the same workspace and profile"),
			enumQueryParam(
				"status",
				"Filter by interaction status",
				[]string{specPendingKey, "orphaned", "resolved", "timed_out", "canceled"},
			),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionInteractionsResponse{}},
			{Status: 400, Description: "Invalid interaction status", Body: contract.ErrorPayload{}},
			{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: authoredContextSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: sessionAttentionUnavailableDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionAttentionSummaryOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/sessions/attention-summary",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionAttentionSummary",
		Summary:     "Get exact session attention counts",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionAttentionSummaryPayload{}},
			{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: sessionAttentionUnavailableDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionCatalogTypeValues() []string {
	return []string{specUserKey, "system", "coordinator", "spawned"}
}

func sessionCatalogStreamOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/sessions/catalog-stream",
		AppAccess:   AppAccessDenied,
		OperationID: "streamSessionCatalog",
		Summary:     "Stream session catalog changes across workspaces",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(
			queryParam("workspace_id", "Workspace id or path", false),
			boolQueryParam("all_workspaces", "Subscribe to the explicit all-workspaces aggregate"),
			optionalLastEventIDHeaderParam("Resume after this catalog sequence"),
			lastEventIDQueryParam(),
		),
		Responses: []ResponseSpec{
			{Status: 101, Description: specEventStreamUpgrade},
			{
				Status: 200,
				Description: "Profile-scoped session catalog event stream for the selected workspace " +
					"or explicit owner-labeled all-workspaces aggregate",
				Bodies: responseBodiesOf(
					responseBodyOf[contract.SessionCatalogEventPayload](),
					responseBodyOf[contract.SessionAttentionEventPayload](),
					responseBodyOf[contract.OperatorNotificationEventPayload](),
					responseBodyOf[contract.AgentInstancePayload](),
					responseBodyOf[contract.MCPAuthGrantRejectedEventPayload](),
					responseBodyOf[contract.SessionMessagePayload](),
				),
				ContentType: specContentTypeEventStream,
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Session catalog stream is unavailable", Body: contract.ErrorPayload{}},
		},
	}
}

func sessionCatalogFacetsOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/sessions/facets",
		AppAccess:   AppAccessAllowed,
		OperationID: "listSessionFacets",
		Summary:     "Count session catalog facets",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(append([]ParameterSpec{
			boolQueryParam("exclude_instance_main", "Exclude always-on main sessions from all session counts"),
			sessionInstanceThreadsQueryParam(),
			boolQueryParam("exclude_finished_automation", finishedAutomationParamDescription),
			boolQueryParam("exclude_automation", automationFacetsParamDescription),
			queryParam("workspace_id", "Workspace id or path", false),
			boolQueryParam("all_workspaces", "Use the explicit all-workspaces aggregate"),
			workspaceIDsQueryParam("Project IDs or @user; repeatable, requires all_workspaces"),
			sessionMatchQueryParam(sessionCatalogWorkspaceMatchParam, "Project match mode; requires workspace_ids"),
			queryParam("worktree", "Filter by bound worktree id", false),
			queryParam("agent", "Filter by exact agent definition name; cannot be combined with agents", false),
			queryParam("annotation_namespace", "Filter by exact session annotation namespace", false),
			queryParam("annotation_key", "Filter by exact session annotation group key", false),
			enumQueryParam(
				"subagents",
				subagentVisibilityDescription,
				[]string{specIncludeKey, specExcludeKey, specOnlyKey},
			),
			enumQueryParam("children", "Managed child visibility", []string{"include", "exclude"}),
			queryParam("parent", "Filter by exact parent session id", false),
			queryParam("root", "Filter by exact root session id (includes the root itself)", false),
			queryParam(
				"exclude_root",
				"Leave out this session and every session rooted at it (for example, a session's own tree)",
				false,
			),
			boolQueryParam("resumable", "Only count sessions eligible for explicit attach"),
			enumQueryParam(
				"state",
				"Filter by exact session state",
				[]string{"starting", "active", "stopping", specStoppedKey},
			),
			enumQueryParam("type", "Filter by exact session type", sessionCatalogTypeValues()),
			enumQueryParam(
				"archive",
				"Archived session visibility",
				[]string{specExcludeKey, specOnlyKey, specIncludeKey},
			),
			enumQueryParam(
				"later",
				"Visibility of sessions parked in Later; excluded by default",
				[]string{specExcludeKey, specOnlyKey, specIncludeKey},
			),
			enumQueryParam(
				"pinned",
				"Visibility of pinned sessions and the subtrees their pins carry; included by default",
				[]string{specExcludeKey, specOnlyKey, specIncludeKey},
			),
		}, sessionFacetExtraParameters()...)...),
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "Exact scope counts, independent of text query and selected badge",
				Body:        contract.SessionCatalogFacetsResponse{},
			},
			{Status: 400, Description: "Invalid catalog scope or filters", Body: contract.ErrorPayload{}},
			{Status: 403, Description: sessionCatalogDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: specWorkspaceNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Stale label catalog", Body: contract.ErrorPayload{}},
			{Status: 410, Description: workspaceRootMissingDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Session catalog facets are unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionCatalogListResponses() []ResponseSpec {
	return []ResponseSpec{
		{Status: 200, Description: "OK", Body: contract.SessionCatalogResponse{}},
		{Status: 400, Description: "Invalid session list query or cursor", Body: contract.ErrorPayload{}},
		{Status: 403, Description: sessionCatalogDeniedDescription, Body: contract.ErrorPayload{}},
		{Status: 404, Description: specWorkspaceNotFoundDescription, Body: contract.ErrorPayload{}},
		{Status: 409, Description: "Stale label catalog", Body: contract.ErrorPayload{}},
		{Status: 410, Description: workspaceRootMissingDescription, Body: contract.ErrorPayload{}},
		{
			Status:      503,
			Description: "Paged session catalog or workspace resolver is unavailable",
			Body:        contract.ErrorPayload{},
		},
		{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
	}
}

// sessionInstanceThreadsQueryParam documents the always-on thread mode shared by
// the catalog page and its facets.
func sessionInstanceThreadsQueryParam() ParameterSpec {
	return enumQueryParam(
		"instance_threads",
		"Include (default), exclude, or keep only always-on instance threads: each always-on main session "+
			"and the sessions nested under it. Forks and continuations of a main are not part of its thread. "+
			"exclude wins over exclude_instance_main; only ignores it. Responses echo the applied value.",
		contract.SessionCatalogInstanceThreadsValues(),
	)
}
