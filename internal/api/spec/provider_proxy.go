package spec

import (
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/providerproxy"
)

func providerProxyOperations() []OperationSpec {
	var ops []OperationSpec
	for _, op := range []struct {
		method, id, path, summary string
		body                      any
	}{
		{httpMethodGet, "getProviderProxy", "", "Read the provider proxy state", nil},
		{httpMethodPut, "connectProviderProxy", "", "Check and save the provider proxy", providerproxy.ConnectRequest{}},
		{httpMethodPatch, "updateProviderProxy", "", "Change the provider proxy settings", providerproxy.Patch{}},
		{httpMethodDelete, "disconnectProviderProxy", "", "Delete the provider proxy connection", nil},
		{httpMethodPost, "checkProviderProxy", "/check", "Check the provider proxy", nil},
	} {
		ops = append(ops, OperationSpec{
			Method: op.method, Path: "/api/provider-proxy" + op.path, OperationID: op.id,
			Summary: op.summary + " (experimental)", RequestBody: op.body,
			Stability: schemaStabilityExperimental, AppAccess: AppAccessDenied,
			Tags: []string{specProvidersKey}, Transports: []Transport{TransportHTTP, TransportUDS},
			Responses: []ResponseSpec{
				{Status: 200, Description: "Provider proxy state", Body: providerproxy.Status{}},
				{Status: 400, Description: "Invalid connection", Body: contract.ErrorPayload{}},
				{Status: 403, Description: "Operator required", Body: contract.ErrorPayload{}},
				{Status: 500, Description: "Cannot save the connection", Body: contract.ErrorPayload{}},
				{Status: 503, Description: "Service unavailable", Body: contract.ErrorPayload{}},
			}})
	}
	ops = append(ops, OperationSpec{
		Method:      httpMethodPost,
		Path:        "/api/provider-proxy/accounts/{account_id}/recheck",
		OperationID: "recheckProviderProxyAccount",
		Summary:     "Recheck one provider proxy account (experimental)",
		Stability:   schemaStabilityExperimental,
		AppAccess:   AppAccessDenied,
		Tags:        []string{specProvidersKey},
		Transports:  []Transport{TransportHTTP, TransportUDS},
		Parameters:  []ParameterSpec{pathParam("account_id", "Provider proxy account ID")},
		Responses: []ResponseSpec{
			{Status: 200, Description: "Provider proxy state", Body: providerproxy.Status{}},
			{Status: 400, Description: "Invalid connection", Body: contract.ErrorPayload{}},
			{Status: 403, Description: "Operator required", Body: contract.ErrorPayload{}},
			{Status: 404, Description: "Provider proxy account not found", Body: contract.ErrorPayload{}},
			{Status: 409, Description: "Provider proxy account cannot be rechecked", Body: contract.ErrorPayload{}},
			{Status: 500, Description: "Cannot recheck the provider proxy account", Body: contract.ErrorPayload{}},
			{Status: 503, Description: "Service unavailable", Body: contract.ErrorPayload{}},
		},
	})
	return ops
}
