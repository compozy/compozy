package spec

import "github.com/compozy/compozy/internal/api/contract"

func moveSessionToLaterOperationSpec() OperationSpec {
	return sessionLaterOperationSpec(
		"later",
		"moveSessionToLater",
		"Stop a session and its children and park them in Later, with an optional reason and return time",
		contract.MoveSessionToLaterRequest{},
		"Invalid Move to Later request",
		"Active always-on mains return session_later_instance_main before any stop. "+
			"Subagents follow their parent. A session stop can also fail.",
	)
}

func resumeSessionFromLaterOperationSpec() OperationSpec {
	return sessionLaterOperationSpec(
		"resume-later",
		"resumeSessionFromLater",
		"Return a parked session, and optionally its parked children, to the normal flow",
		contract.ResumeSessionFromLaterRequest{},
		"Invalid Back from Later request",
		"The session could not leave Later",
	)
}

func markSessionSeenOperationSpec() OperationSpec {
	return OperationSpec{
		Method:              httpMethodPost,
		Path:                "/api/workspaces/{workspace_id}/sessions/{session_id}/mark-seen",
		AppAccess:           AppAccessAllowed,
		OperationID:         "markSessionSeen",
		Summary:             "Mark the current occurrence as seen. Set acknowledge_blockers to silence pending requests without answering them.",
		RequestBody:         contract.SessionMarkSeenRequest{},
		RequestBodyOptional: true,
		Tags:                []string{specSessionsKey},
		Transports:          []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		),
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionResponse{}},
			{
				Status:      400,
				Description: "Conflicting profile selectors (profile_selection_conflict)",
				Body:        contract.ErrorPayload{},
			},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{
				Status:      409,
				Description: "attention_requires_action or attention_changed",
				Body:        contract.ErrorPayload{},
			},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func sessionLaterOperationSpec(
	action string,
	operationID string,
	summary string,
	body any,
	invalidDescription string,
	conflictDescription string,
) OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/" + action,
		AppAccess:   AppAccessAllowed,
		OperationID: operationID,
		Summary:     summary,
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		),
		RequestBody:         body,
		RequestBodyOptional: true,
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionResponse{}},
			{Status: 400, Description: invalidDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 409, Description: conflictDescription, Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func markSessionsSeenOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/sessions/mark-seen",
		AppAccess:   AppAccessDenied,
		OperationID: "markSessionsSeen",
		Summary:     "Mark sessions as seen in one profile. Choose up to 500 session IDs, one family, one workspace or all workspaces.",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(),
		RequestBody: contract.SessionMarkSeenBatchRequest{},
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "Marked includes acknowledged sessions. Failures include attention_changed. Dry runs predict counts without writes.",
				Body:        contract.SessionMarkSeenBatchResponse{},
			},
			{Status: 400, Description: "invalid_request or profile_selection_conflict", Body: contract.ErrorPayload{}},
			{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Workspace or session not found", Body: contract.ErrorPayload{}},
			{
				Status:      503,
				Description: specServiceUnavailableDependentServiceMissingDescription,
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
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
