package spec

import "github.com/compozy/compozy/internal/api/contract"

func restartReportOperations() []OperationSpec {
	const history = contract.DaemonRestartsPath
	const report = history + "/{id}"
	id := pathParam("id", "Restart ID")
	workspace := queryParam("workspace_id", "Limit the selection to one workspace", false)
	limit := intQueryParam("limit", "Return 1 to 50 entries. The default is 20.")
	cursor := queryParam("cursor", "Use next_cursor from the preceding report page", false)
	ops := []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        history,
			OperationID: "listDaemonRestarts",
			Summary:     "List daemon restarts, newest first",
			Parameters:  withProfileScope(workspace, limit),
		},
		{Method: httpMethodGet, Path: report, OperationID: "getDaemonRestart", Summary: "Read one restart report",
			Parameters: withProfileScope(id, workspace, limit, cursor)},
		{
			Method:      httpMethodPost,
			Path:        report + "/continue",
			OperationID: "continueDaemonRestart",
			Summary:     "Continue interrupted turns in the newest report",
			Parameters:  withProfileSelector(id, workspace),
		},
	}
	bodies := []any{contract.RestartHistory{}, contract.RestartReport{}, contract.RestartContinueResponse{}}
	for i := range ops {
		op := &ops[i]
		op.AppAccess = AppAccessDenied
		op.Tags = []string{specSettingsKey}
		op.Transports = []Transport{TransportHTTP, TransportUDS}
		op.Responses = []ResponseSpec{
			{Status: 200, Description: "OK", Body: bodies[i]},
			{Status: 400, Description: "Invalid request", Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Restart not found", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Restart service unavailable", Body: contract.ErrorPayload{}},
		}
	}
	return ops
}
