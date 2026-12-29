package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
)

func sessionRowsOperation(workspace bool) OperationSpec {
	path, id := "/api/sessions/rows", "listSessionRows"
	params := []ParameterSpec{
		queryParam("workspace_id", "Workspace ID or path", false),
		boolQueryParam("all_workspaces", "Read sessions across workspaces"),
		workspaceIDsQueryParam("Select projects or @user with all_workspaces=true"),
		sessionMatchQueryParam(sessionCatalogWorkspaceMatchParam, "Project match mode for workspace_ids"),
	}
	if workspace {
		path, id = "/api/workspaces/{workspace_id}/sessions/rows", "listWorkspaceSessionRows"
		params = []ParameterSpec{pathParam("workspace_id", "Workspace ID")}
	}
	params = append(params, ParameterSpec{
		Name: "session_id", In: specParameterInQuery, Kind: specArrayKind, Required: true,
		Description: "Repeat this parameter for each session. The first occurrence determines the order.",
		MinItems:    1, MaxItems: new(uint64(session.MaxListLimit)),
	}, boolQueryParam("include_health", "Include session health"), sessionIncludeCapabilitiesQueryParam())
	return OperationSpec{
		Method: httpMethodGet, Path: path, AppAccess: AppAccessAllowed, OperationID: id,
		Summary: "Read session rows by ID", Tags: []string{specSessionsKey},
		Transports: []Transport{TransportHTTP, TransportUDS}, Parameters: withProfileScope(params...),
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "Rows omit list-specific labels. Missing IDs include unknown and inaccessible sessions.",
				Body:        contract.SessionRowsResponse{},
			},
			{
				Status:      400,
				Description: "Invalid scope or session IDs (session_ids_required or session_ids_limit)",
				Body:        contract.ErrorPayload{},
			},
			{Status: 403, Description: sessionCatalogDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: specWorkspaceNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 410, Description: workspaceRootMissingDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Session rows are unavailable", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
