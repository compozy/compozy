package spec

import "github.com/compozy/compozy/internal/api/contract"

func scheduledRestartOperations() []OperationSpec {
	const path = contract.ScheduledRestartsPath
	id := []ParameterSpec{pathParam("id", "Scheduled restart ID")}
	operations := []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        contract.RestartImpactPath,
			OperationID: "getRestartImpact",
			Summary:     "Show what a daemon restart affects",
		},
		{
			Method:      httpMethodGet,
			Path:        path,
			OperationID: "getOpenScheduledRestart",
			Summary:     "Get the open restart schedule",
		},
		{
			Method:      httpMethodGet,
			Path:        path + "/{id}",
			OperationID: "getScheduledRestart",
			Summary:     "Get one restart schedule",
			Parameters:  id,
		},
		{
			Method:      httpMethodPost,
			Path:        path,
			OperationID: "scheduleRestart",
			Summary:     "Schedule a restart or update when idle",
			RequestBody: contract.ScheduleRestartRequest{},
		},
		{
			Method:      httpMethodPost,
			Path:        path + "/{id}/answer",
			OperationID: "answerScheduledRestart",
			Summary:     "Answer a scheduled restart",
			RequestBody: contract.ScheduledRestartAnswer{},
			Parameters:  id,
		},
	}
	for i := range operations {
		op := &operations[i]
		op.Parameters = withProfileScope(op.Parameters...)
		op.AppAccess = AppAccessDenied
		op.Tags = []string{specSettingsKey}
		op.Transports = []Transport{TransportHTTP, TransportUDS}
		result := ResponseSpec{Status: 200, Description: "OK", Body: contract.ScheduledRestartResponse{}}
		if op.Path == contract.RestartImpactPath {
			result.Body = contract.RestartImpact{}
		}
		if op.OperationID == "scheduleRestart" {
			result.Status = 202
			result.Description = "Scheduled"
		}
		op.Responses = []ResponseSpec{result,
			{Status: 400, Description: "Invalid request", Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 404, Description: "No scheduled restart", Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Schedule changed or already open", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Restart service unavailable", Body: contract.ErrorPayload{}},
		}
	}
	return operations
}
