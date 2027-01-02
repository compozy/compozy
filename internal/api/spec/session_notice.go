package spec

import "github.com/compozy/compozy/internal/api/contract"

func sessionNoticeSeenOperation() OperationSpec {
	return OperationSpec{
		Method: httpMethodPost, Path: "/api/workspaces/{workspace_id}/sessions/{session_id}/notices/seen",
		AppAccess: AppAccessDenied, OperationID: "markSessionNoticeSeen",
		Summary: "Mark one session notice as seen", Tags: []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  []ParameterSpec{pathParam("workspace_id", "Workspace id"), pathParam("session_id", "Session id")},
		RequestBody: contract.SessionNoticeSeenRequest{},
		Responses: []ResponseSpec{
			{Status: 204, Description: "Notice receipt recorded"},
			{Status: 400, Description: "Invalid notice receipt", Body: contract.ErrorPayload{}},
			{Status: 403, Description: agentIdentityDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Session not found", Body: contract.ErrorPayload{}},
			{Status: 503, Description: sessionAttentionUnavailableDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
