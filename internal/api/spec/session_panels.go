package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/sessionpanel"
)

func sessionPanelOperations() []OperationSpec {
	const base = "/api/workspaces/{workspace_id}/sessions/{session_id}/panels"
	ops := []struct {
		method, suffix, id, summary string
		params                      []ParameterSpec
		request, response           any
		status                      int
		errors                      []int
	}{
		{httpMethodGet, "", "listSessionPanels", "List session panels", nil, nil,
			sessionpanel.PanelListResponse{}, 200, []int{404, 503}},
		{httpMethodGet, "/{panel}", "readSessionPanel", "Read a session panel as data", []ParameterSpec{
			queryParam("tab", "Select one panel tab", false),
			{Name: "after", In: specParameterInQuery, Description: "Collection sequence cursor",
				Kind: specIntegerKey, Format: specFormatInt64, Minimum: new(float64(0))},
			{Name: "limit", In: specParameterInQuery, Description: "Maximum collection items",
				Kind: specIntegerKey, Format: "int32", Minimum: new(float64(1)), Maximum: new(float64(200))},
			queryParam("part", "Read one part of the panel", false),
			queryParam("cursor", "Continue the part from its next value", false),
		}, nil, sessionpanel.PanelReadResponse{}, 200, []int{400, 404, 503}},
		{
			httpMethodPost,
			"/{panel}/open",
			"openSessionPanel",
			"Open a live session panel",
			[]ParameterSpec{clientWorkspaceHeaderParam()},
			sessionpanel.PanelOpenRequest{},
			sessionpanel.PanelOpenResponse{},
			201,
			[]int{400, 401, 404, 409, 503, 504},
		},
		{httpMethodPost, "/{panel}/actions", "invokeSessionPanelAction", "Run a session panel action", nil,
			sessionpanel.PanelActionRequest{}, sessionpanel.PanelActionResponse{}, 200, []int{400, 403, 404, 409, 503}},
	}
	result := make([]OperationSpec, 0, len(ops))
	for _, op := range ops {
		parameters := []ParameterSpec{pathParam("workspace_id", "Workspace ID"), pathParam("session_id", "Session ID")}
		if op.suffix != "" {
			parameters = append(parameters, pathParam("panel", "Canonical panel ID"))
		}
		parameters = append(parameters, op.params...)
		responses := []ResponseSpec{{Status: op.status, Description: "Success", Body: op.response}}
		for _, status := range op.errors {
			responses = append(responses, ResponseSpec{
				Status: status, Description: "Session panel error", Body: contract.SessionPanelErrorResponse{},
			})
		}
		result = append(result, OperationSpec{
			Method: op.method, Path: base + op.suffix, OperationID: op.id,
			Summary: op.summary, AppAccess: AppAccessDenied, Stability: schemaStabilityExperimental,
			Tags:       []string{specSessionsKey},
			Transports: []Transport{TransportHTTP, TransportUDS}, Parameters: withProfileSelector(parameters...),
			RequestBody: op.request, Responses: responses,
		})
	}
	return result
}
