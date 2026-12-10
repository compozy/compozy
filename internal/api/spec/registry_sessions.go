package spec

import "github.com/compozy/compozy/internal/api/contract"

func registrySessionOperations() []OperationSpec {
	return append([]OperationSpec{
		createSessionOperationSpec(),
		refreshSessionPullRequestOperation(),
		sessionWorkCandidatesOperation(),
		sessionLinkedWorkOperation(httpMethodGet, "listSessionLinkedWork", "List session linked work"),
		sessionLinkedWorkOperation(httpMethodPost, "addSessionWorkLink", "Link work to a session"),
		sessionLinkedWorkOperation(httpMethodDelete, "removeSessionWorkLink", "Unlink session work"),
		sessionLinkedWorkRefreshOperation(),
		getSessionByIDOperationSpec(),
		getSessionOwnerOperationSpec(),
		getSessionOperationSpec(),
		renameSessionOperationSpec(),
		setSessionParentOperationSpec(),
		clearSessionParentOperationSpec(),
		moveSessionToProfileOperationSpec(),
		getSessionCommandsOperationSpec(),
		getSessionMCPOperationSpec(),
		checkSessionMCPOperationSpec(),
		searchSessionFilesOperationSpec(),
		compactSessionOperationSpec(),
		deleteSessionOperationSpec(),
		stopSessionOperationSpec(),
		archiveSessionOperationSpec(),
		archiveStoppedSessionsOperationSpec(),
		sessionDescendantsOperationSpec(),
		unarchiveSessionOperationSpec(),
		moveSessionToLaterOperationSpec(),
		resumeSessionFromLaterOperationSpec(),
		pinSessionOperationSpec(true),
		pinSessionOperationSpec(false),
		markSessionSeenOperationSpec(),
		attachSessionOperationSpec(),
		uploadSessionAttachmentOperationSpec(),
		readSessionAttachmentBytesOperationSpec(),
		deleteSessionAttachmentOperationSpec(),
		forkSessionWorktreeOperationSpec(),
		sessionWorktreeBindingOperationSpec(true),
		sessionWorktreeBindingOperationSpec(false),
		setSessionRuntimeOperationSpec(),
		clearSessionRuntimeOperationSpec(),
		sendSessionPromptOperationSpec(),
		steerSessionPromptOperationSpec(),
		listSessionInputsOperationSpec(),
		clearSessionInputsOperationSpec(),
		replaceSessionInputOperationSpec(),
		promoteSessionInputOperationSpec(),
		cancelQueuedSessionPromptOperationSpec(),
		surfaceInventoryOperationSpec(),
		clearSurfaceOperationSpec(),
		surfaceActionOperationSpec(),
		getSessionRecapOperationSpec(),
		getSessionUsageOperationSpec(),
		getSessionUsageTurnsOperationSpec(),
		repairSessionOperationSpec(),
		listSessionEventsOperationSpec(),
		getSessionHistoryOperationSpec(),
		globalSessionHistoryOperation(listSessionEventsOperationSpec()),
		globalSessionHistoryOperation(getSessionHistoryOperationSpec()),
		approveSessionOperationSpec(),
	}, sessionHistoryCleanupOperations()...)
}

// renameSessionOperationSpec describes renaming within the selected session owner profile.
func renameSessionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPatch,
		Path:        specWorkspaceSessionPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "renameSession",
		Summary:     "Rename one user session",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		),
		RequestBody: contract.RenameSessionRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionResponse{}},
			{Status: 400, Description: "Invalid session name", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Session rename unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func forkSessionWorktreeOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/worktree-fork",
		AppAccess:   AppAccessDenied,
		OperationID: "forkSessionToWorktree",
		Summary:     "Fork a live session into a worktree",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Origin session id"),
		},
		RequestBody: contract.ForkSessionWorktreeRequest{},
		Responses: []ResponseSpec{
			{Status: 201, Description: specCreatedDescription, Body: contract.SessionResponse{}},
			{Status: 400, Description: "Confirmation or one worktree target is missing", Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Session, workspace, or worktree not found", Body: contract.ErrorPayload{}},
			{
				Status:      409,
				Description: "Origin session is busy or worktree is unavailable",
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: specNewWorkAdmissionUnavailableDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func createSessionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        specSessionsPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "createSession",
		Summary:     "Create a session",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(),
		RequestBody: contract.CreateSessionRequest{},
		Responses: []ResponseSpec{
			{Status: 201, Description: specCreatedDescription, Body: contract.SessionResponse{}},
			{Status: 400, Description: "Invalid create request", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specWorkspaceNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Session creation conflict", Body: contract.ErrorPayload{}},
			{Status: 503, Description: specNewWorkAdmissionUnavailableDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func getSessionOwnerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/sessions/{session_id}/owner",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionOwner",
		Summary:     "Get a session owner; Global history has an empty workspace id",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("session_id", "Session id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionOwner{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func getSessionByIDOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/sessions/{session_id}",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionByID",
		Summary:     "Get one session snapshot by id",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(
			pathParam("session_id", "Session id"),
			boolQueryParam("include_health", "Include metadata-only session health when available"),
			boolQueryParam("skip_mcp_summary", "Omit the MCP summary when the caller only needs session metadata"),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func getSessionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specWorkspaceSessionPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "getSession",
		Summary:     "Get one session snapshot",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			boolQueryParam("include_health", "Include metadata-only session health when available"),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func deleteSessionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodDelete,
		Path:        specWorkspaceSessionPath,
		AppAccess:   AppAccessAllowed,
		OperationID: "deleteSession",
		Summary:     "Delete one session and remove it from persisted history",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			sessionProcessPolicyParameter(),
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			boolQueryParam(
				"with_children",
				"Also delete the session's child sessions, recursively, deepest first; a failure leaves the rest in place",
			),
		),
		Responses: []ResponseSpec{
			{Status: 204, Description: specNoContentDescription},
			{Status: 400, Description: "Invalid process policy or with_children value", Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Process cleanup could not be verified", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sendSessionPromptOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt",
		AppAccess:   AppAccessAllowed,
		OperationID: "sendSessionPrompt",
		Stream:      "ai-sdk-ui-message-stream-v1",
		Summary:     "Send, queue, interrupt, or steer a session prompt",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		RequestBody: contract.SendPromptRequest{},
		Responses: []ResponseSpec{
			promptStreamResponse(),
			promptSuccessResponse(201, "Side chat opened"),
			promptSuccessResponse(202, "Prompt queued, steering accepted, or Goal command started"),
			promptDeriveErrorResponse(400, "Invalid prompt request"),
			promptGoalErrorResponse(404, "Session or attachment not found"),
			promptGoalErrorResponse(409, specSessionPromptConflictDescription),
			{Status: 413, Description: "Session input queue is full", Body: contract.ErrorPayload{}},
			promptGoalErrorResponse(422, "Goal command is invalid or cannot transition"),
			promptDeriveErrorResponse(503, specNewWorkAdmissionUnavailableDescription),
			{
				Status:      504,
				Description: "Session reload timed out and transcript replay failed (session_rebind_timeout)",
				Body:        contract.ErrorPayload{},
			},
			promptDeriveErrorResponse(500, specInternalServerErrorDescription),
		},
	}
}
func steerSessionPromptOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/steer",
		AppAccess:   AppAccessAllowed,
		OperationID: "steerSessionPrompt",
		Summary:     "Stage steering input for the active session turn",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		RequestBody: contract.SteerPromptRequest{},
		Responses: []ResponseSpec{
			{Status: 202, Description: "Prompt steering accepted", Body: contract.SendPromptResultResponse{}},
			{Status: 400, Description: "Invalid steer request", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: specSessionPromptConflictDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func cancelQueuedSessionPromptOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodDelete,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue/{queue_entry_id}",
		AppAccess:   AppAccessAllowed,
		OperationID: "cancelQueuedSessionPrompt",
		Summary:     "Cancel a queued session prompt entry",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("queue_entry_id", "Queue entry id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Queued prompt canceled", Body: contract.SendPromptResultResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func surfaceInventoryOperationSpec() OperationSpec {
	return OperationSpec{
		Method: httpMethodGet, Path: "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces",
		AppAccess: AppAccessDenied, OperationID: "listSessionSurfaces", Summary: "List live session surfaces",
		Tags: []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{pathParam("workspace_id", "Workspace id"), pathParam("session_id", "Session id")},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Live session surfaces", Body: contract.SurfaceInventoryResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func clearSurfaceOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/clear",
		AppAccess:   AppAccessDenied,
		OperationID: "clearSessionSurface",
		Summary:     "Clear a live session surface",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("surface_id", "Surface id"),
		},
		RequestBody: contract.ClearSurfaceRequest{},
		Responses: []ResponseSpec{
			{Status: 204, Description: specNoContentDescription},
			{Status: 400, Description: "Invalid revision", Body: contract.ErrorPayload{}},
			{Status: 403, Description: "Operator access required", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Surface revision changed", Body: contract.ErrorPayload{}},
		},
	}
}

func surfaceActionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/actions",
		AppAccess:   AppAccessDenied,
		OperationID: "postSessionSurfaceAction",
		Summary:     "Queue an authenticated A2UI surface action as the next session prompt",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("surface_id", "Surface id"),
		},
		RequestBody: contract.SurfaceActionRequest{},
		Responses: []ResponseSpec{
			{Status: 202, Description: "Surface action queued", Body: contract.SendPromptResultResponse{}},
			{Status: 400, Description: "Invalid surface action", Body: contract.ErrorPayload{}},
			{Status: 403, Description: "Action requires an authenticated operator", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Stale revision or an undeclared action", Body: contract.ErrorPayload{}},
			{Status: 413, Description: "Session input queue is full", Body: contract.ErrorPayload{}},
			{Status: 422, Description: "Unsupported A2UI feature", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func listSessionInputsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue",
		AppAccess:   AppAccessAllowed,
		OperationID: "listSessionInputs",
		Summary:     "List pending session input",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Pending session input", Body: contract.SessionInputListResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func replaceSessionInputOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPut,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue/{queue_entry_id}",
		AppAccess:   AppAccessAllowed,
		OperationID: "replaceSessionInput",
		Summary:     "Replace queued session input atomically",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("queue_entry_id", "Queue entry id"),
		},
		RequestBody: contract.ReplaceSessionInputRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Queued input replaced", Body: contract.SessionInputResponse{}},
			{Status: 400, Description: "Invalid input replacement", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func promoteSessionInputOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue/{queue_entry_id}/steer",
		AppAccess:   AppAccessAllowed,
		OperationID: "promoteSessionInput",
		Summary:     "Promote queued session input to steering",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("queue_entry_id", "Queue entry id"),
		},
		RequestBody: contract.PromoteSessionInputRequest{},
		Responses: []ResponseSpec{
			{Status: 202, Description: "Queued input promoted to steering", Body: contract.SendPromptResultResponse{}},
			{Status: 400, Description: "Invalid steering promotion", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: specSessionPromptConflictDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func getSessionRecapOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/recap",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionRecap",
		Summary:     "Get a deterministic session recap",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			intQueryParam("limit", "Maximum recent messages to include"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionRecapResponse{}},
			{Status: 400, Description: "Invalid recap query", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func getSessionUsageOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/usage",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionUsage",
		Summary:     "Get aggregated token usage for a session",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionUsageResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func getSessionUsageTurnsOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/usage/turns",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionUsageTurns",
		Summary:     "Get per-turn session usage and native compaction markers",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionUsageTurnsResponse{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func repairSessionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/repair",
		AppAccess:   AppAccessDenied,
		OperationID: "repairSession",
		Summary:     "Inspect and repair an interrupted session transcript",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			boolQueryParam("dry_run", "Report planned repairs without persisting new events"),
			boolQueryParam("force", "Allow repair for stopped sessions whose stop reason is not crash or error"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionRepairResponse{}},
			{Status: 400, Description: "Invalid repair options", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
func approveSessionOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/approve",
		AppAccess:   AppAccessAllowed,
		OperationID: "approveSession",
		Summary:     "Approve or deny an interactive permission request",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		RequestBody: contract.ApproveSessionRequest{},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionApprovalResponse{}},
			{Status: 400, Description: "Invalid approval request", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func promptStreamResponse() ResponseSpec {
	response := promptSuccessResponse(200,
		"Prompt accepted or Goal command completed; streams UI message chunks for an active turn",
	)
	response.AdditionalContent = map[string]any{specContentTypeEventStream: contract.PromptStreamChunk{}}
	response.Headers = map[string]ParameterSpec{"x-vercel-ai-ui-message-stream": {
		Kind: specStringKey, Enum: []string{"v1"}, Description: "Present on the event-stream response",
	}}
	return response
}
