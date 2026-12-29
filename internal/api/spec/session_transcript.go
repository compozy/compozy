package spec

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/getkin/kin-openapi/openapi3"
)

const specTranscriptIncompatibleDescription = "Transcript projection is incompatible"

func sessionTranscriptOperations() []OperationSpec {
	operations := []OperationSpec{
		{
			Method:      httpMethodGet,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript",
			AppAccess:   AppAccessAllowed,
			OperationID: "getSessionTranscript",
			Summary:     "Get a bounded materialized transcript page",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters: []ParameterSpec{
				pathParam("workspace_id", "Workspace id"),
				pathParam("session_id", "Session id"),
				intQueryParam(
					"limit",
					"Maximum page size; defaults to the newest 200 entries and is capped at 1000",
				),
				beforeSequenceQueryParam(
					"Return entries whose stable start sequence is before this cursor",
				),
				toolImagesQueryParam(),
				toolDetailsQueryParam(),
			},
			Responses: []ResponseSpec{
				{Status: 200, Description: "OK", Body: contract.SessionTranscriptResponse{}},
				{Status: 400, Description: specInvalidFilterDescription, Body: contract.ErrorPayload{}},
				{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
				{Status: 503, Description: specTranscriptIncompatibleDescription, Body: contract.ErrorPayload{}},
			},
		},
		{
			Method:      httpMethodGet,
			Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/stream",
			AppAccess:   AppAccessAllowed,
			OperationID: "streamSession",
			Summary:     "Stream raw session events or fenced transcript changes",
			Tags:        []string{specSessionsKey},
			Transports:  []Transport{TransportHTTP, TransportUDS},
			Parameters:  sessionTranscriptStreamParameters(),
			Responses: []ResponseSpec{
				{Status: 101, Description: specEventStreamUpgrade},
				{
					Status:      200,
					Description: "Session event stream",
					Bodies:      sessionStreamBodies(),
					ContentType: specContentTypeEventStream,
				},
				{Status: 400, Description: specInvalidFilterDescription, Body: contract.ErrorPayload{}},
				{Status: 404, Description: specSessionNotFoundDescription, Body: contract.ErrorPayload{}},
				{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
				{Status: 503, Description: specTranscriptIncompatibleDescription, Body: contract.ErrorPayload{}},
			},
		},
	}
	return append(
		operations,
		globalSessionHistoryOperation(operations[0]),
		globalSessionHistoryOperation(operations[1]),
		inheritedSessionTranscriptOperation(),
		globalSessionHistoryOperation(inheritedSessionTranscriptOperation()),
		sessionTranscriptImageOperation(),
		globalSessionHistoryOperation(sessionTranscriptImageOperation()),
		sessionTranscriptToolOperation(),
		globalSessionHistoryOperation(sessionTranscriptToolOperation()),
	)
}

func sessionTranscriptStreamParameters() []ParameterSpec {
	return []ParameterSpec{
		pathParam("workspace_id", "Workspace id"),
		pathParam("session_id", "Session id"),
		lastEventIDQueryParam(),
		optionalLastEventIDHeaderParam(
			"Resume after the last applied SSE cursor; transcript reconnects also require epoch and generation",
		),
		afterSequenceQueryParam("Initial cursor when Last-Event-ID is not supplied"),
		enumQueryParam(
			"frames",
			"Frame mode; transcript is the default and raw preserves persisted event frames",
			[]string{contract.SessionStreamFrameRaw, contract.SessionStreamFrameTranscript},
		),
		transcriptFenceQueryParam("epoch", "Expected transcript epoch for a fenced reconnect"),
		transcriptFenceQueryParam(
			"generation",
			"Expected materialized projection generation for a fenced reconnect",
		),
		intQueryParam("limit", "Maximum entries per transcript snapshot or change batch"),
		boolQueryParam(
			"parts_patch",
			"Send changed parts of an active transcript entry after its first full revision",
		),
		toolImagesQueryParam(),
		toolDetailsQueryParam(),
	}
}

func toolDetailsQueryParam() ParameterSpec {
	param := enumQueryParam(
		"tool_details",
		"Use reference to omit large settled tool results. Raw frames require inline.",
		[]string{contract.SessionToolDetailsInline, contract.SessionToolDetailsReference},
	)
	param.Default = contract.SessionToolDetailsInline
	return param
}

func sessionTranscriptToolOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/tools/{tool_call_id}",
		AppAccess:   AppAccessAllowed,
		OperationID: "readSessionTranscriptTool",
		Summary:     "Read one complete tool call and its transcript revision",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("tool_call_id", "Tool call ID from the transcript part"),
			queryParam("entry_id", "Message ID of the transcript entry", true),
			toolImagesQueryParam(),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionTranscriptToolResponse{}},
			{Status: 400, Description: "Missing entry ID or invalid image mode", Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Session, entry or tool call not found", Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: specTranscriptIncompatibleDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func toolImagesQueryParam() ParameterSpec {
	param := enumQueryParam(
		"tool_images",
		"inline keeps the image bytes in each tool output; reference replaces them with a tool_images "+
			"list of {mime, bytes, digest} in the output, and is not available for raw frames",
		[]string{contract.SessionToolImagesInline, contract.SessionToolImagesReference},
	)
	param.Default = contract.SessionToolImagesInline
	return param
}

func sessionTranscriptImageOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/images/{digest}",
		AppAccess:   AppAccessAllowed,
		OperationID: "readSessionTranscriptImage",
		Summary:     "Read one image of a tool output that a transcript page references",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Session id"),
			pathParam("digest", "Digest of the image reference; hexadecimal SHA-256 of the image bytes"),
			queryParam("tool_call_id", "toolCallId of the transcript part that holds the reference", true),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Image bytes", Body: binaryResponse{}, ContentType: specBinaryContentType},
			{Status: 206, Description: "Image byte range", Body: binaryResponse{}, ContentType: specBinaryContentType},
			{Status: 400, Description: "Invalid digest or tool call id", Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Session or image not found", Body: contract.ErrorPayload{}},
			{Status: 416, Description: specRangeUnsatisfiableText},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: specTranscriptIncompatibleDescription, Body: contract.ErrorPayload{}},
		},
	}
}

func inheritedSessionTranscriptOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/inherited",
		AppAccess:   AppAccessAllowed,
		OperationID: "getSessionInheritedTranscript",
		Summary:     "Get a bounded page of a derived session's source transcript through the derive cut",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: []ParameterSpec{
			pathParam("workspace_id", "Workspace id"),
			pathParam("session_id", "Derived child session id"),
			intQueryParam("limit", "Maximum page size; defaults to the newest 200 entries and is capped at 1000"),
			beforeSequenceQueryParam("Return inherited entries whose stable start sequence is before this cursor"),
			toolImagesQueryParam(),
			enumQueryParam(
				"tool_details",
				"Inherited tools retain all content",
				[]string{contract.SessionToolDetailsInline},
			),
		},
		Responses: []ResponseSpec{
			{Status: 200, Description: "OK", Body: contract.SessionTranscriptResponse{}},
			{Status: 400, Description: specInvalidFilterDescription, Body: contract.ErrorPayload{}},
			{
				Status:      404,
				Description: "Session not found or source transcript unavailable (inherited_transcript_unavailable)",
				Body:        contract.ErrorPayload{},
			},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
			{Status: 503, Description: specTranscriptIncompatibleDescription, Body: contract.ErrorPayload{}},
		},
	}
}

// Global history keeps the same paging/navigation contract, scoped by profile
// and an explicitly workspace-free owner instead of a removed synthetic project.
func globalSessionHistoryOperation(operation OperationSpec) OperationSpec {
	operation.Path = strings.Replace(operation.Path, "/workspaces/{workspace_id}", "", 1)
	operation.OperationID = strings.Replace(operation.OperationID, "Session", "GlobalSession", 1)
	operation.Summary += " for a Global session"
	parameters := make([]ParameterSpec, 0, len(operation.Parameters))
	for _, parameter := range operation.Parameters {
		if parameter.In != "path" || parameter.Name != specWorkspaceIDKey {
			parameters = append(parameters, parameter)
		}
	}
	operation.Parameters = withProfileScope(parameters...)
	return operation
}

func transcriptFenceQueryParam(name string, description string) ParameterSpec {
	return ParameterSpec{
		Name:        name,
		In:          openapi3.ParameterInQuery,
		Description: description,
		Required:    false,
		Kind:        specIntegerKey,
		Format:      specFormatInt64,
	}
}

func sessionStreamBodies() responseBodies {
	return overlappingResponseBodiesOf(
		responseBodyOf[contract.SubagentsSnapshotEvent](),
		responseBodyOf[contract.SubagentUpdatedEvent](),
		responseBodyOf[contract.SubagentRemovedEvent](),
		responseBodyOf[contract.SessionUsageChangedPayload](),
		responseBodyOf[contract.SessionConsumerDegradedPayload](),
		responseBodyOf[contract.SessionEventPayload](),
		responseBodyOf[contract.TranscriptSnapshotPayload](),
		responseBodyOf[contract.TranscriptDeltaPayload](),
		responseBodyOf[contract.GoalSnapshotChangedPayload](),
		responseBodyOf[contract.SessionCommandsChangedPayload](),
		responseBodyOf[contract.ErrorPayload](),
	)
}
