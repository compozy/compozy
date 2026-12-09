package spec

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

const (
	specSchedulerKey                         = "scheduler"
	specSchedulerServiceIsNotConfiguredError = "Scheduler service is not configured"
)

func registrySchedulerAndObserveOperations() []OperationSpec {
	operations := []OperationSpec{
		getSchedulerOperationSpec(),
		pauseSchedulerOperationSpec(),
		resumeSchedulerOperationSpec(),
		drainSchedulerOperationSpec(),
		getObserveOverviewOperationSpec(),
		getPermissionRollupOperationSpec(),
		getPermissionEntriesOperationSpec(),
		summarizeFinishedSessionsOperationSpec(),
	}
	for index := range operations {
		if strings.HasPrefix(operations[index].Path, specAPISchedulerPath) {
			continue
		}
		operations[index].Parameters = ensureProfileParameters(
			operations[index].Parameters,
			operations[index].Method == httpMethodGet,
		)
	}
	return operations
}

func getSchedulerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        specAPISchedulerPath,
		AppAccess:   AppAccessDenied,
		OperationID: "getScheduler",
		Summary:     "Get scheduler pause state and Loop execution queue pressure",
		Tags:        []string{specSchedulerKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SchedulerStatusResponse{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: specSchedulerServiceIsNotConfiguredError, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func pauseSchedulerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:              httpMethodPost,
		Path:                specAPISchedulerPausePath,
		AppAccess:           AppAccessDenied,
		OperationID:         "pauseScheduler",
		Summary:             "Pause scheduler dispatch and Loop execution claims",
		Tags:                []string{specSchedulerKey},
		Transports:          []Transport{TransportHTTP, TransportUDS},
		RequestBody:         contract.SchedulerPauseRequest{},
		RequestBodyOptional: true,
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SchedulerStatusResponse{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 422, Description: "Invalid scheduler pause request", Body: contract.ErrorPayload{}},
			{Status: 503, Description: specSchedulerServiceIsNotConfiguredError, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func resumeSchedulerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:              httpMethodPost,
		Path:                specAPISchedulerResumePath,
		AppAccess:           AppAccessDenied,
		OperationID:         "resumeScheduler",
		Summary:             "Resume scheduler dispatch and Loop execution claims",
		Tags:                []string{specSchedulerKey},
		Transports:          []Transport{TransportHTTP, TransportUDS},
		RequestBody:         contract.SchedulerResumeRequest{},
		RequestBodyOptional: true,
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SchedulerStatusResponse{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 422, Description: "Invalid scheduler resume request", Body: contract.ErrorPayload{}},
			{Status: 503, Description: specSchedulerServiceIsNotConfiguredError, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func drainSchedulerOperationSpec() OperationSpec {
	return OperationSpec{
		Method:              httpMethodPost,
		Path:                specAPISchedulerDrainPath,
		AppAccess:           AppAccessDenied,
		OperationID:         "drainScheduler",
		Summary:             "Pause the scheduler and wait for active Loop execution claims to drain",
		Tags:                []string{specSchedulerKey},
		Transports:          []Transport{TransportHTTP, TransportUDS},
		RequestBody:         contract.SchedulerDrainRequest{},
		RequestBodyOptional: true,
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SchedulerDrainResponse{}},
			{Status: 400, Description: "Malformed scheduler drain request", Body: contract.ErrorPayload{}},
			{Status: 403, Description: specForbiddenDescription, Body: contract.ErrorPayload{}},
			{Status: 422, Description: "Invalid scheduler drain request", Body: contract.ErrorPayload{}},
			{Status: 503, Description: specSchedulerServiceIsNotConfiguredError, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
