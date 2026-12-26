package spec

import (
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
)

func credentialOperations() []OperationSpec {
	var ops []OperationSpec
	add := func(method, path, id, summary string, params []ParameterSpec, body, response any, status int) {
		if path[0] != '/' {
			path = "/api/credentials/" + path
		}
		responses := []ResponseSpec{{Status: status, Description: http.StatusText(status), Body: response}}
		if id == "createCredentialRequest" {
			responses = append(
				responses,
				ResponseSpec{Status: 200, Description: "Existing request or grant", Body: response},
			)
		}
		for _, code := range []int{400, 403, 404, 409, 429, 500, 503} {
			responses = append(
				responses,
				ResponseSpec{Status: code, Description: http.StatusText(code), Body: contract.ErrorPayload{}},
			)
		}
		ops = append(
			ops,
			OperationSpec{
				Method:      method,
				Path:        path,
				OperationID: id,
				Summary:     summary,
				AppAccess:   AppAccessDenied,
				Tags: []string{
					"credentials",
				},
				Transports:  []Transport{TransportHTTP, TransportUDS},
				Parameters:  params,
				RequestBody: body,
				Responses:   responses,
			},
		)
	}
	id := []ParameterSpec{pathParam("id", "Credential record ID")}
	credentialSourceOperations(add)
	credentialRequestOperations(add, id)
	credentialAccessOperations(add, id)
	credentialApproverOperations(add, id)
	return ops
}

type addCredentialOperation func(
	method, path, id, summary string,
	params []ParameterSpec,
	body, response any,
	status int,
)

func credentialPage(extra ...ParameterSpec) []ParameterSpec {
	return withProfileScope(
		append(
			extra,
			queryParam("session", "Session ID", false),
			queryParam("cursor", "Next page cursor", false),
			intQueryParam("limit", "Page size up to 200"),
		)...)
}

func credentialSourceOperations(add addCredentialOperation) {
	profile := withProfileSelector()
	add(
		"GET",
		"source",
		"getCredentialSource",
		"Read the credential connection",
		profile,
		nil,
		contract.CredentialSourceResponse{},
		200,
	)
	add(
		"PUT",
		"source",
		"putCredentialSource",
		"Connect a credential source",
		profile,
		contract.PutCredentialSourceRequest{},
		contract.PutCredentialSourceResponse{},
		200,
	)
	add("DELETE", "source", "deleteCredentialSource", "Disconnect the credential source", profile, nil, nil, 204)
	add(
		"POST",
		"source/check",
		"checkCredentialSource",
		"Check the credential connection",
		profile,
		nil,
		contract.CheckCredentialSourceResponse{},
		200,
	)
	add("GET", "items", "listCredentialItems", "List item names", profile, nil, contract.CredentialItemsResponse{}, 200)
	add(
		"GET",
		"items/fields",
		"listCredentialFields",
		"List field names",
		withProfileSelector(queryParam("ref", "Item reference", true)),
		nil,
		contract.CredentialFieldsResponse{},
		200,
	)
}

func credentialRequestOperations(add addCredentialOperation, id []ParameterSpec) {
	add(
		"POST",
		"/api/workspaces/{workspace_id}/sessions/{id}/credential-requests",
		"createCredentialRequest",
		"Request access for a session",
		[]ParameterSpec{
			pathParam("workspace_id", "Workspace ID"),
			pathParam("id", "Session ID"),
		},
		contract.CreateCredentialRequest{},
		contract.CreateCredentialResponse{},
		201,
	)
	add(
		"GET",
		"requests",
		"listCredentialRequests",
		"List credential requests",
		credentialPage(queryParam("status", "Request status", false)),
		nil,
		contract.CredentialRequestsResponse{},
		200,
	)
	add(
		"GET",
		"requests/{id}",
		"getCredentialRequest",
		"Read a credential request",
		id,
		nil,
		contract.CredentialRequestResponse{},
		200,
	)
	add(
		"POST",
		"requests/{id}/approve",
		"approveCredentialRequest",
		"Approve access with a signature",
		id,
		contract.ApproveCredentialRequest{},
		contract.CredentialRequestResponse{},
		200,
	)
	add(
		"POST",
		"requests/{id}/deny",
		"denyCredentialRequest",
		"Deny access",
		id,
		nil,
		contract.CredentialRequestResponse{},
		200,
	)
	add(
		"POST",
		"requests/{id}/cancel",
		"cancelCredentialRequest",
		"Cancel a credential request",
		id,
		nil,
		contract.CredentialRequestResponse{},
		200,
	)
}

func credentialAccessOperations(add addCredentialOperation, id []ParameterSpec) {
	add(
		"GET",
		"grants",
		"listCredentialGrants",
		"List active access",
		credentialPage(),
		nil,
		contract.CredentialGrantsResponse{},
		200,
	)
	add("DELETE", "grants/{id}", "revokeCredentialGrant", "Revoke access", id, nil, nil, 204)
	add(
		"GET",
		"uses",
		"listCredentialUses",
		"Read the access history",
		credentialPage(queryParam("since", "Start time in RFC 3339", false)),
		nil,
		contract.CredentialUsesResponse{},
		200,
	)
}

func credentialApproverOperations(add addCredentialOperation, id []ParameterSpec) {
	add(
		"GET",
		"signing-context",
		"getCredentialSigningContext",
		"Read the approval authority",
		nil,
		nil,
		contract.CredentialSigningContextResponse{},
		200,
	)
	add(
		"GET",
		"approvers",
		"listCredentialApprovers",
		"List approval devices",
		nil,
		nil,
		contract.CredentialApproversResponse{},
		200,
	)
	add(
		"POST",
		"approvers/challenges",
		"createCredentialChallenge",
		"Start device registration",
		nil,
		contract.CredentialChallengeRequest{},
		contract.CredentialChallengeResponse{},
		201,
	)
	add(
		"POST",
		"approvers",
		"addCredentialApprover",
		"Register an approval device",
		nil,
		contract.AddCredentialApproverRequest{},
		contract.CredentialApproverResponse{},
		201,
	)
	add(
		"POST",
		"approvers/{id}/confirm",
		"confirmCredentialApprover",
		"Confirm an approval device",
		id,
		contract.ConfirmCredentialApproverRequest{},
		contract.CredentialApproverResponse{},
		200,
	)
	add("DELETE", "approvers/{id}", "removeCredentialApprover", "Remove an approval device", id, nil, nil, 204)
}
