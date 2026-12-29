package remotehost

import (
	"net/http"
	"net/url"
)

const (
	mobileApprovals         = "/api/tools/approvals"
	mobileOperationsByOwner = "/api/agent-instances/:id/operations"
)

// The handler verifies the owner and the held origin before it returns a request or accepts a decision.
var mobileHeldActions = []MobileOperation{
	{
		Method: http.MethodGet,
		Route:  mobileApprovals,
		Fields: []string{},
		Query:  []string{"state", "session_id", "instance_id"},
	},
	{Method: http.MethodGet, Route: mobileApprovals + "/:id", Fields: []string{}, Query: []string{}},
	{Method: http.MethodPost, Route: mobileApprovals + "/:id/resolve", Fields: []string{"decision", "edits", "note"}},
	{Method: http.MethodGet, Route: mobileOperationsByOwner, Fields: []string{}, Query: []string{"state"}},
	{Method: http.MethodPost, Route: mobileOperationsByOwner + "/:operation_id/resolve", Fields: []string{"sent"}},
}

func admitMobileActionQuery(route string, query url.Values) error {
	switch route {
	case mobileApprovals:
		if states, present := query["state"]; present && (len(states) != 1 || states[0] != "pending") {
			return FieldNotAllowedForDeviceKind("state")
		}
		for _, name := range []string{"instance_id", "session_id"} {
			if values, present := query[name]; present && (len(values) != 1 || values[0] == "") {
				return FieldNotAllowedForDeviceKind(name)
			}
		}
	case mobileOperationsByOwner:
		if states := query["state"]; len(states) != 1 || states[0] != "uncertain" {
			return FieldNotAllowedForDeviceKind("state")
		}
	}
	return nil
}
