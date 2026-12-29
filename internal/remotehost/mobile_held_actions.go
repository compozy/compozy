package remotehost

import (
	"net/http"
	"net/url"
)

const (
	stateField              = "state"
	mobileApprovals         = "/api/tools/approvals"
	mobileOperationsByOwner = "/api/agent-instances/:id/operations"
)

// The handler verifies the owner and the held origin before it returns a request or accepts a decision.
var mobileHeldActions = []MobileOperation{
	{
		Method: http.MethodGet,
		Route:  mobileApprovals,
		Fields: []string{},
		Query:  []string{stateField, "session_id", "instance_id"},
	},
	{Method: http.MethodGet, Route: mobileApprovals + "/:id", Fields: []string{}, Query: []string{}},
	{Method: http.MethodPost, Route: mobileApprovals + "/:id/resolve", Fields: []string{"decision", "edits", "note"}},
	{Method: http.MethodGet, Route: mobileOperationsByOwner, Fields: []string{}, Query: []string{stateField}},
	{Method: http.MethodPost, Route: mobileOperationsByOwner + "/:operation_id/resolve", Fields: []string{"sent"}},
}

func admitMobileActionQuery(route string, query url.Values) error {
	switch route {
	case mobileApprovals:
		if states, present := query[stateField]; present && (len(states) != 1 || states[0] != "pending") {
			return FieldNotAllowedForDeviceKind(stateField)
		}
		for _, name := range []string{"instance_id", "session_id"} {
			if values, present := query[name]; present && (len(values) != 1 || values[0] == "") {
				return FieldNotAllowedForDeviceKind(name)
			}
		}
	case mobileOperationsByOwner:
		if states := query[stateField]; len(states) != 1 || states[0] != "uncertain" {
			return FieldNotAllowedForDeviceKind(stateField)
		}
	}
	return nil
}
