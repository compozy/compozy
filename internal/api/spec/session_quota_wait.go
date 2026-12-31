package spec

import "github.com/compozy/compozy/internal/api/contract"

func sessionQuotaWaitCancelOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/quota-wait/cancel",
		AppAccess:   AppAccessAllowed,
		OperationID: "cancelSessionQuotaWait",
		Summary:     "Cancel a pending provider quota wait (experimental)",
		Stability:   schemaStabilityExperimental,
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
		},
		Responses: []ResponseSpec{
			{
				Status:      200,
				Description: "Quota wait cancellation result",
				Body:        contract.SessionQuotaWaitCancelResponse{},
			},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{
				Status:      501,
				Description: "Quota wait cancellation is not available on this session service",
				Body:        contract.ErrorPayload{},
			},
		},
	}
}
