package spec

import (
	"net/http"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
)

const componentLiveSessionNotFound = "Live session not found"

func sessionComponentLiveOperations() []OperationSpec {
	const path = "/api/sessions/{session_id}/components/{block_id}/live"
	const viewPath = path + "/{view_session}"
	base := []ParameterSpec{
		pathParam("session_id", "Session id"),
		pathParam("block_id", "Component block id"),
		queryParam("profile", "Profile owning the session", false),
	}
	view := append(slices.Clone(base), pathParam("view_session", "Opaque view session id"))
	mutation := append(
		slices.Clone(view),
		headerParam(contract.SessionComponentLiveTokenHeader, "Opaque live control token"),
	)
	ops := []OperationSpec{
		openSessionComponentLiveOperation(path, base),
		streamSessionComponentLiveOperation(viewPath, view),
		admitSessionComponentLiveEventOperation(viewPath, mutation),
		closeSessionComponentLiveOperation(viewPath, mutation),
	}
	for index := range ops {
		op := &ops[index]
		op.Tags = []string{specSessionsKey}
		op.Transports = []Transport{TransportHTTP, TransportUDS}
		op.Stability = schemaStabilityExperimental
		op.AppAccess = AppAccessDenied
	}
	return ops
}

func componentLiveError(status int, description string) ResponseSpec {
	return ResponseSpec{Status: status, Description: description, Body: contract.ErrorPayload{}}
}

func openSessionComponentLiveOperation(path string, base []ParameterSpec) OperationSpec {
	return OperationSpec{
		Method: httpMethodPost, Path: path, OperationID: "openSessionComponentLive",
		Summary: "Open a live transcript component", Parameters: base,
		Responses: []ResponseSpec{
			{
				Status:      http.StatusOK,
				Description: "Live session and first frame",
				Body:        contract.OpenSessionComponentLiveResponse{},
			},
			componentLiveError(http.StatusNotFound, "Component block or agent session not found"),
			componentLiveError(
				http.StatusConflict,
				"Component does not support live updates or its extension is inactive",
			),
			componentLiveError(http.StatusTooManyRequests, "Live session limit reached"),
		},
	}
}

func streamSessionComponentLiveOperation(viewPath string, view []ParameterSpec) OperationSpec {
	return OperationSpec{
		Method: httpMethodGet, Path: viewPath + "/stream", OperationID: "streamSessionComponentLive",
		Summary:    "Stream live transcript component frames",
		Parameters: append(slices.Clone(view), queryParam("token", "Opaque stream token", true)),
		Responses: []ResponseSpec{
			{Status: 101, Description: specEventStreamUpgrade},
			{
				Status: http.StatusOK, Description: "component.live.frame and component.live.closed events",
				ContentType: specContentTypeEventStream,
				Bodies: responseBodiesOf(
					responseBodyOf[contract.SessionComponentLiveFrame](),
					responseBodyOf[contract.SessionComponentLiveClosedEvent](),
				),
			},
			componentLiveError(http.StatusForbidden, "Invalid stream token"),
			componentLiveError(http.StatusNotFound, componentLiveSessionNotFound),
			componentLiveError(http.StatusGone, "Live session has closed"),
		},
	}
}

func admitSessionComponentLiveEventOperation(viewPath string, mutation []ParameterSpec) OperationSpec {
	return OperationSpec{
		Method: httpMethodPost, Path: viewPath + "/events", OperationID: "admitSessionComponentLiveEvent",
		Summary: "Dispatch a live component handler", Parameters: mutation,
		RequestBody: contract.SessionComponentLiveEventRequest{},
		Responses: []ResponseSpec{
			{
				Status:      http.StatusAccepted,
				Description: "Event accepted",
				Body:        contract.SessionComponentLiveEventResponse{},
			},
			componentLiveError(http.StatusBadRequest, "Invalid event request"),
			componentLiveError(http.StatusForbidden, "Invalid live control token"),
			componentLiveError(http.StatusNotFound, componentLiveSessionNotFound),
			componentLiveError(http.StatusConflict, "Stale frame revision or handler already running"),
			componentLiveError(http.StatusGone, "Live session has closed"),
		},
	}
}

func closeSessionComponentLiveOperation(viewPath string, mutation []ParameterSpec) OperationSpec {
	return OperationSpec{
		Method: httpMethodDelete, Path: viewPath, OperationID: "closeSessionComponentLive",
		Summary: "Close a live transcript component", Parameters: mutation,
		Responses: []ResponseSpec{
			{
				Status:      http.StatusOK,
				Description: "Live session closed",
				Body:        contract.CloseSessionComponentLiveResponse{},
			},
			componentLiveError(http.StatusForbidden, "Invalid live control token"),
			componentLiveError(http.StatusNotFound, componentLiveSessionNotFound),
		},
	}
}
