package spec

import (
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
)

func agentReachOperations() []OperationSpec {
	capability := remoteHostOperation(
		http.MethodGet,
		contract.RemoteAgentReachPath,
		"getAgentReach",
		"Read the agent protocol and the current nonce",
		nil,
		ResponseSpec{Status: 200, Description: "Agent reach capability", Body: contract.AgentReachResponse{}},
	)
	poll := remoteHostOperation(
		http.MethodPost,
		contract.RemoteReplyPollPath,
		"pollRemoteReplies",
		"Wait up to 25 seconds for reply revisions",
		contract.RemoteReplyPollRequest{},
		ResponseSpec{Status: 200, Description: "Revisions after each cursor", Body: contract.RemoteReplyPollResponse{}},
	)
	find := remoteHostOperation(
		http.MethodPost,
		contract.RemoteReplyFindPath,
		"findRemoteReply",
		"Find a reply watch by request ID",
		contract.RemoteReplyFindRequest{},
		ResponseSpec{Status: 200, Description: "Reply watch identity", Body: contract.RemoteReplyFindResponse{}},
	)
	ack := remoteHostOperation(
		http.MethodPost,
		contract.RemoteReplyAckPath,
		"ackRemoteReply",
		"Acknowledge all revisions through the specified revision",
		contract.RemoteReplyAckRequest{},
		ResponseSpec{Status: 204, Description: "Acknowledgement accepted"},
	)
	ops := []OperationSpec{capability, poll, find, ack}
	for i := range ops {
		ops[i].Transports = []Transport{TransportHTTP}
	}
	return ops
}

func sessionMessagesOperation() OperationSpec {
	return OperationSpec{
		Method:      httpMethodGet,
		Path:        contract.SessionMessagesPath,
		AppAccess:   AppAccessDenied,
		OperationID: "listSessionMessages",
		Summary:     "List message deliveries without message text",
		Tags:        []string{specSessionsKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters: withProfileScope(
			queryParam("workspace_id", "Workspace ID or path", false),
			boolQueryParam("all_workspaces", "Include all readable workspaces"),
			dateTimeQueryParam("since", "Start time within the last seven days. The default is one hour ago."),
			intQueryParam("limit", "Page size from 1 to 500. The default is 100."),
			queryParam("cursor", "Continuation cursor from the previous page", false)),
		Responses: []ResponseSpec{
			{Status: 200, Description: "Message deliveries", Body: contract.SessionMessagesResponse{}},
			{Status: 400, Description: "Invalid range or cursor", Body: contract.ErrorPayload{}},
			{Status: 403, Description: sessionCatalogDeniedDescription, Body: contract.ErrorPayload{}},
			{Status: 500, Description: specInternalServerErrorDescription, Body: contract.ErrorPayload{}},
		},
	}
}
