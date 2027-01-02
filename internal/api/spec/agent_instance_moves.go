package spec

import (
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/remoteproto"
)

func agentMoveOperations() []OperationSpec {
	const start = "/api/agent-instances/{id}/computer-move"
	const status = "/api/agent-instance-moves/{id}"
	req := contract.AgentInstanceMoveRequest{}
	result := contract.AgentInstanceMoveResponse{}
	agent := []ParameterSpec{pathParam("id", "Instance ID")}
	move := []ParameterSpec{pathParam("id", "Agent move ID")}
	return []OperationSpec{
		{
			Method:      httpMethodPost,
			Path:        start + "/preflight",
			OperationID: "preflightAgentInstanceMove",
			Summary:     "Check whether an agent can move to another computer",
			Parameters:  agent,
			RequestBody: req,
			Responses:   []ResponseSpec{ok(result)},
		},
		{
			Method:      httpMethodPost,
			Path:        start,
			OperationID: "startAgentInstanceMove",
			Summary:     "Move an agent to another computer",
			Parameters:  agent,
			RequestBody: req,
			Responses: []ResponseSpec{
				{Status: http.StatusAccepted, Description: specAcceptedDescription, Body: result},
			},
		},
		{Method: httpMethodGet, Path: status, OperationID: "getAgentInstanceMove",
			Summary: "Read the status of an agent move", Parameters: move, Responses: []ResponseSpec{ok(result)}},
		{
			Method:      httpMethodPost,
			Path:        status + "/cancel",
			OperationID: "cancelAgentInstanceMove",
			Summary:     "Cancel an agent move before confirmation",
			Parameters:  move,
			Responses:   []ResponseSpec{ok(result)},
		},
		{Method: httpMethodPost, Path: status + "/restore-here", OperationID: "restoreAgentInstanceMove",
			Summary: "Restore the local copy of an agent", Parameters: move, Responses: []ResponseSpec{ok(result)}},
	}
}

func agentMovePeerOperations() []OperationSpec {
	var ops []OperationSpec
	for _, op := range instancemove.PeerOperations {
		protocol := headerParam(instancemove.ProtocolHeader, "Agent move protocol version")
		protocol.Enum = []string{remoteproto.AgentInstanceMoveProtocol}
		spec := OperationSpec{Method: httpMethodPost, Path: instancemove.PeerPath + "{id}/" + op,
			OperationID: op + "PeerAgentInstanceMove", Summary: "Exchange agent move data between linked computers",
			Parameters: []ParameterSpec{pathParam("id", "Agent move ID"), protocol}, Tags: []string{specAgentsKey},
			AppAccess: AppAccessDenied, Stability: schemaStabilityExperimental, Transports: []Transport{TransportHTTP},
			RequestBody: instancemove.Message{}, Responses: moveResponses(http.StatusOK, instancemove.Reply{})}
		if op == movePeerPayload {
			spec.RequestBody = []byte{}
			spec.RequestContentType = requestOctetStream
		}
		ops = append(ops, spec)
	}
	return ops
}
