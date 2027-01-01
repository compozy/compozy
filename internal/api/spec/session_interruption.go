package spec

import "github.com/compozy/compozy/internal/api/contract"

func continueInterruptedOperation() OperationSpec {
	return OperationSpec{
		Method: httpMethodPost, Path: "/api/sessions/{session_id}/continue-interrupted",
		AppAccess: AppAccessAllowed, OperationID: "continueInterruptedSession",
		Summary: "Continue a turn that a daemon restart interrupted",
		Tags:    []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
		Parameters:  withProfileSelector(pathParam("session_id", "Session id")),
		RequestBody: contract.ContinueInterruptedRequest{},
		Responses: []ResponseSpec{
			{
				Status:      202,
				Description: "The continuation is pending or already started",
				Body:        contract.ContinueInterruptedResponse{},
			},
			{Status: 400, Description: "Invalid interruption ID", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{
				Status:      409,
				Description: "The interruption is absent, stale or ineligible",
				Body:        contract.ContinueInterruptedError{},
			},
			{Status: 503, Description: specNewWorkAdmissionUnavailableDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
