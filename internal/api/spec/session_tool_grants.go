package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
)

func sessionToolGrantOperations() []OperationSpec {
	const base = "/api/workspaces/{workspace_id}/sessions/{session_id}/tool-grants"
	scope := []ParameterSpec{pathParam("workspace_id", "Workspace ID"), pathParam("session_id", "Session ID")}
	return []OperationSpec{
		sessionToolGrantOperation(httpMethodGet, base, "listSessionToolGrants", "List session tool grants",
			scope, contract.SessionToolGrantListResponse{}),
		sessionToolGrantOperation(
			httpMethodDelete,
			base+"/{grant}",
			"revokeSessionToolGrant",
			"Revoke a session tool grant",
			append(scope, pathParam("grant", "Grant ID")),
			store.SessionToolGrantRevocation{},
		),
	}
}

func sessionToolGrantOperation(method, path, id, summary string, params []ParameterSpec, result any) OperationSpec {
	return OperationSpec{
		Method: method, Path: path, OperationID: id, Summary: summary, AppAccess: AppAccessDenied,
		Tags: []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileSelector(params...),
		Responses: []ResponseSpec{
			{Status: 200, Description: "Success", Body: result},
			{Status: 403, Description: "Operator access required", Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Session or grant not found", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Session tool grants are unavailable", Body: contract.ErrorPayload{}},
		},
	}
}
