package spec

import "github.com/compozy/compozy/internal/api/contract"

func projectDeclarationOperations() []OperationSpec {
	const path = "/api/settings/project-declarations"
	const approval = path + "/{id}/approval"
	scope := []ParameterSpec{
		queryParam("workspace_id", "Workspace ID", true),
		queryParam("profile", "Profile name", false),
	}
	id := pathParam("id", "Project declaration ID")
	responses := func(body any, conflict string) []ResponseSpec {
		return []ResponseSpec{
			{Status: 200, Description: "OK", Body: body},
			{Status: 400, Description: "Invalid declaration request", Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Project or declaration not found", Body: contract.ErrorPayload{}},
			{Status: 409, Description: conflict, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Settings are unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		}
	}
	return []OperationSpec{
		{
			Method: httpMethodGet, Path: path, AppAccess: AppAccessDenied,
			OperationID: "listProjectDeclarations", Summary: "List project declarations and their approval states",
			Tags: []string{specSettingsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Parameters: scope, Responses: responses(contract.ProjectDeclarationsResponse{}, "The declaration changed"),
		},
		{
			Method: httpMethodPut, Path: approval, AppAccess: AppAccessDenied,
			OperationID: "approveProjectDeclaration", Summary: "Approve the reviewed version of a project declaration",
			Tags: []string{specSettingsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{id}, RequestBody: contract.ProjectDeclarationApprovalRequest{},
			Responses: responses(
				contract.ProjectDeclarationResponse{},
				"The declaration changed, or CompozyOS saved the approval but could not confirm that the hook is active",
			),
		},
		{
			Method:      httpMethodDelete,
			Path:        approval,
			AppAccess:   AppAccessDenied,
			OperationID: "revokeProjectDeclaration",
			Summary:     "Revoke approval for a project declaration",
			Tags:        []string{specSettingsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: append(
				[]ParameterSpec{id},
				scope...),
			Responses: responses(
				contract.ProjectDeclarationResponse{},
				"The declaration changed, or CompozyOS could not remove the hook. The hook can still run",
			),
		},
	}
}
