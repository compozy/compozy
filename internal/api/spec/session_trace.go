package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
)

func sessionTraceOperations() []OperationSpec {
	operation := OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/trace",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionTrace",
		Summary:     "Read the turns and tool calls of a session without their input and output",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			traceLimitParam(),
			queryParam("before", "Opaque next_before cursor; returns older calls", false),
			queryParam("after", "Opaque next_after cursor; returns calls that changed", false),
			dateTimeQueryParam("since", "Return calls that started at or after this RFC 3339 time"),
			dateTimeQueryParam("until", "Return calls that started before this RFC 3339 time"),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionTraceResponse{}},
			{Status: 400, Description: "Invalid range, limit or cursor (invalid_input)", Body: contract.ErrorPayload{}},
			{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: specTranscriptIncompatibleDescription, Body: contract.ErrorPayload{}},
		},
	}
	return []OperationSpec{operation, globalSessionHistoryOperation(operation)}
}

func traceLimitParam() ParameterSpec {
	limit := intQueryParam("limit", "Maximum calls, and turns without a call")
	limit.Minimum, limit.Maximum = new(float64(1)), new(float64(transcript.MaxTraceLimit))
	limit.Default = transcript.DefaultTraceLimit
	return limit
}
