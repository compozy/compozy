package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
)

func sessionNavigationOperations() []OperationSpec {
	operations := []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search",
			AppAccess:   AppAccessAllowed,
			OperationID: "searchSessionTranscript",
			Summary:     "Search retained transcript messages by literal text or by words",
			Tags:        []string{specSessionsKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{
				pathParam("workspace_id", "Workspace id"),
				pathParam("session_id", "Session id"),
				{
					Name:        "q",
					In:          specParameterInQuery,
					Description: "Case-insensitive text; 1 to 4096 bytes",
					Required:    true,
					Kind:        specStringKey,
				},
				transcriptMatchQueryParam(),
				intQueryParam(
					"limit",
					"Maximum matches; defaults to 200, capped at 1000; truncated reports omitted matches",
				),
			},
			Responses: sessionNavigationResponses(contract.SessionTranscriptSearchResponse{}),
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/outline",
			AppAccess:   AppAccessAllowed,
			OperationID: "getSessionTranscriptOutline",
			Summary:     "Get the full retained sent-message trail with reply previews",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{
				pathParam("workspace_id", "Workspace id"),
				pathParam("session_id", "Session id"),
			},
			Responses: sessionNavigationResponses(contract.SessionTranscriptOutlineResponse{}),
		},
	}
	for _, operation := range operations {
		operations = append(operations, globalSessionHistoryOperation(operation))
	}
	return operations
}

func sessionNavigationResponses(body any) []ResponseSpec {
	return []ResponseSpec{
		{Status: 200, Description: "OK", Body: body},
		{Status: 400, Description: specInvalidFilterDescription, Body: contract.ErrorPayload{}},
		{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
		{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		{Status: 503, Description: specTranscriptIncompatibleDescription, Body: contract.ErrorPayload{}},
	}
}

func transcriptMatchQueryParam() ParameterSpec {
	param := enumQueryParam(
		"match",
		"literal finds the text as typed in any field; words finds messages that have every word and "+
			"\"exact phrase\", without accents, and adds segments",
		transcript.SearchMatchModeValues(),
	)
	param.Default = string(transcript.SearchMatchLiteral)
	return param
}
