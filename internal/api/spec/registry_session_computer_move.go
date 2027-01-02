package spec

import (
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionmove"
)

const movePeerPayload = "payload"

func sessionComputerMoveOperations() []OperationSpec {
	moveID := pathParam("move_id", "Computer move id")
	transports := []Transport{TransportHTTP, TransportUDS}
	public := append(publicComputerMoveOperations(moveID), sessionMoveCheckoutOperations()...)
	for i := range public {
		public[i].Tags = []string{specSessionsKey}
		public[i].Transports = transports
		if public[i].AppAccess == "" {
			public[i].AppAccess = AppAccessDenied
		}
	}
	return append(public, peerComputerMoveOperations(moveID)...)
}

func publicComputerMoveOperations(moveID ParameterSpec) []OperationSpec {
	const path = "/api/session-moves"
	return []OperationSpec{
		{
			Method:      httpMethodPost,
			Path:        path,
			OperationID: "startComputerMove",
			Summary:     "Start a session move to another computer",
			RequestBody: contract.StartComputerMoveRequest{},
			Responses:   moveResponses(http.StatusAccepted, contract.StartComputerMoveResponse{}),
		},
		{
			Method:      httpMethodPost,
			Path:        path + "/preflight",
			OperationID: "preflightComputerMove",
			Summary:     "Inspect a session and its move targets",
			RequestBody: contract.StartComputerMoveRequest{},
			Responses:   moveResponses(http.StatusOK, contract.ComputerMovePreflightResponse{}),
		},
		{
			Method:      httpMethodGet,
			Path:        path,
			OperationID: "listComputerMoves",
			Summary:     "List session moves without driving them",
			AppAccess:   AppAccessAllowed,
			Parameters:  []ParameterSpec{enumQueryParam("state", "Restrict the list to open moves", []string{"open"})},
			Responses:   moveResponses(http.StatusOK, contract.ComputerMoveListResponse{}),
		},
		{
			Method:      httpMethodGet,
			Path:        path + "/{move_id}",
			OperationID: "getComputerMove",
			Summary:     "Read a computer move without driving it",
			AppAccess:   AppAccessAllowed,
			Parameters:  []ParameterSpec{moveID},
			Responses:   moveResponses(http.StatusOK, contract.ComputerMoveStatusResponse{}),
		},
		{
			Method:      httpMethodPost,
			Path:        path + "/{move_id}/confirm",
			OperationID: "confirmComputerMove",
			Summary:     "Confirm a changed writer list",
			Parameters:  []ParameterSpec{moveID},
			RequestBody: contract.ConfirmComputerMoveRequest{},
			Responses:   moveResponses(http.StatusOK, contract.ComputerMoveStatusResponse{}),
		},
		{
			Method:      httpMethodPost,
			Path:        path + "/requests/{request_id}/dismiss",
			OperationID: "dismissComputerMove",
			Summary:     "Dismiss an agent move proposal",
			Parameters: []ParameterSpec{
				pathParam("request_id", "Computer move proposal id"),
			},
			RequestBody: contract.DismissComputerMoveRequest{},
			Responses:   moveResponses(http.StatusOK, contract.DismissComputerMoveResponse{}),
		},
		{
			Method:      httpMethodPost,
			Path:        path + "/{move_id}/cancel",
			OperationID: "cancelComputerMove",
			Summary:     "Cancel a session move before commitment",
			Parameters:  []ParameterSpec{moveID},
			Responses:   moveResponses(http.StatusOK, contract.CancelComputerMoveResponse{}),
		},
		{
			Method:      httpMethodGet,
			Path:        path + "/resolve",
			OperationID: "resolveComputerMoveChain",
			Summary:     "Resolve the current location of a moved session",
			AppAccess:   AppAccessAllowed,
			Parameters: []ParameterSpec{
				queryParam("computer", "Holding computer name or id", false),
				queryParam("session_id", "Session id at the start of the chain", true),
			},
			Responses: moveResponses(http.StatusOK, contract.ComputerMoveLocation{}),
		},
	}
}

func sessionMoveCheckoutOperations() []OperationSpec {
	const releasePath = "/api/sessions/{session_id}/release-checkout"
	sessionID := pathParam("session_id", "Moved session id on the holding computer")
	return []OperationSpec{
		{Method: httpMethodGet, Path: releasePath + "/preview", OperationID: "previewReleaseCheckout",
			Summary: "Preview release of a retained worktree", Parameters: []ParameterSpec{sessionID},
			Responses: moveResponses(http.StatusOK, contract.ReleaseCheckoutPreview{})},
		{
			Method:      httpMethodPost,
			Path:        releasePath,
			OperationID: "releaseCheckout",
			Summary:     "Release a retained worktree after review",
			Parameters:  []ParameterSpec{sessionID},
			RequestBody: contract.ReleaseCheckoutRequest{},
			Responses:   moveResponses(http.StatusOK, contract.ReleaseCheckoutResponse{}),
		},
	}
}

func moveResponses(status int, body any) []ResponseSpec {
	result := []ResponseSpec{{Status: status, Description: http.StatusText(status), Body: body}}
	for _, code := range []int{400, 402, 403, 404, 409, 413, 500, 502, 503, 504} {
		result = append(
			result,
			ResponseSpec{Status: code, Description: http.StatusText(code), Body: sessionmove.ErrorResponse{}},
		)
	}
	return result
}

func peerComputerMoveOperations(moveID ParameterSpec) []OperationSpec {
	type shape struct {
		id                string
		request, response any
	}
	shapes := map[string]shape{
		"inspect":      {"inspectComputerMoveSource", sessionmove.InspectRequest{}, sessionmove.Inspection{}},
		"check-target": {"checkComputerMoveTarget", sessionmove.CheckTargetRequest{}, session.MoveTargetInspection{}},
		"add-project": {
			"addPeerComputerMoveProject",
			sessionmove.AddProjectRequest{},
			contract.ComputerMoveProject{},
		},
		"list-open":      {"listPeerComputerMoves", nil, []sessionmove.Journal{}},
		"chain-location": {"getPeerComputerMoveChainLocation", nil, sessionmove.ChainLocation{}},
		"journal":        {"getPeerComputerMove", nil, sessionmove.Journal{}},
		"admit":          {"admitPeerComputerMove", sessionmove.AdmitRequest{}, sessionmove.Journal{}},
		"reconfirm":      {"reconfirmPeerComputerMove", sessionmove.ReconfirmRequest{}, sessionmove.Journal{}},
		specDismissKey: {
			"dismissPeerComputerMove",
			sessionmove.DismissRequest{},
			contract.DismissComputerMoveResponse{},
		},
		"progress":      {"reportPeerComputerMoveProgress", sessionmove.ProgressRequest{}, struct{}{}},
		"export":        {"exportPeerComputerMove", sessionmove.ExportRequest{}, session.MoveManifest{}},
		movePeerPayload: {"getPeerComputerMovePayload", nil, binaryResponse{}},
		"prepare":       {"preparePeerComputerMove", binaryResponse{}, session.MovePreparedReceipt{}},
		"decide":        {"decidePeerComputerMove", sessionmove.DecideRequest{}, sessionmove.DecisionResponse{}},
		"activate":      {"activatePeerComputerMove", sessionmove.DecisionDelivery{}, session.MoveActivationReceipt{}},
		"abort":         {"abortPeerComputerMove", sessionmove.DecisionDelivery{}, struct{}{}},
		"complete":      {"completePeerComputerMove", sessionmove.CompleteRequest{}, struct{}{}},
	}
	var ops []OperationSpec
	for _, route := range sessionmove.PeerRoutes() {
		body := shapes[route.Operation]
		scopes := []string{"sessions:operate"}
		for _, scope := range route.Scopes {
			scopes = append(scopes, string(scope))
		}
		op := OperationSpec{
			Method: route.Method,
			Path: sessionmove.PeerPath + strings.NewReplacer(":move_id", "{move_id}", ":request_id", "{request_id}").
				Replace(route.Path),
			OperationID: body.id,
			Summary:     "Computer move peer operation. Required scopes: " + strings.Join(scopes, ", "),
			Tags:        []string{specSessionsKey},
			AppAccess:   AppAccessDenied,
			Stability:   schemaStabilityExperimental,
			Transports: []Transport{
				TransportHTTP,
			},
			RequestBody: body.request,
			Responses:   moveResponses(http.StatusOK, body.response),
		}
		if strings.Contains(route.Path, ":move_id") {
			op.Parameters = append(op.Parameters, moveID)
		}
		switch route.Operation {
		case specDismissKey:
			op.Parameters = append(op.Parameters, pathParam("request_id", "Computer move proposal id"))
		case movePeerPayload:
			op.Parameters = append(op.Parameters, requiredIntQueryParam("attempt", "Exported transfer attempt"))
			op.Responses[0].ContentType = "multipart/mixed"
		case "prepare":
			op.Parameters = append(op.Parameters, headerParam(sessionmove.ControllerHeader, "Controller computer id"))
			op.RequestContentType = requestMultipartStream
		}
		ops = append(ops, op)
	}
	return ops
}
