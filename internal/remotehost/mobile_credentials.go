package remotehost

import (
	"slices"

	"github.com/compozy/compozy/internal/remoteproto"
)

var credentialListQuery = []string{"all_profiles", "session", "cursor", "limit"}
var mobileCredentialOperations = []MobileOperation{
	{Method: "GET", Fields: []string{}, Route: "/api/credentials/requests", Query: credentialListQuery},
	{Method: "GET", Fields: []string{}, Route: "/api/credentials/requests/:id", Query: []string{}},
	{
		Method: "POST",
		Route:  "/api/credentials/requests/:id/approve",
		Fields: []string{"proof"},
		Nested: map[string][]string{"proof": {"jws"}},
	},
	{Method: "POST", Route: "/api/credentials/requests/:id/deny", Fields: []string{}},
	{Method: "GET", Fields: []string{}, Route: "/api/credentials/grants", Query: credentialListQuery},
	{Method: "DELETE", Route: "/api/credentials/grants/:id", Fields: []string{}},
	{Method: "GET", Fields: []string{}, Route: "/api/credentials/signing-context", Query: []string{}},
	{Method: "GET", Fields: []string{}, Route: "/api/credentials/approvers", Query: []string{}},
	{Method: "POST", Route: "/api/credentials/approvers/challenges", Fields: []string{"kind"}},
	{Method: "POST", Route: "/api/credentials/approvers", Fields: []string{"name", "registration", "jws"}},
	{
		Method: "POST",
		Route:  "/api/credentials/approvers/:id/confirm",
		Fields: []string{"code", "proof"},
		Nested: map[string][]string{"proof": {"jws"}},
	},
	{Method: "DELETE", Route: "/api/credentials/approvers/:id", Fields: []string{}},
}

func (h *Host) CredentialDeviceAllowed(id remoteproto.DeviceID) bool {
	_, run, _ := h.deviceState()
	if run == nil {
		return false
	}
	snapshot := run.sessions.Snapshot()
	return snapshot.Linked && slices.ContainsFunc(snapshot.Devices, func(d remoteproto.SnapshotDevice) bool {
		return d.DeviceID == id && len(d.JKTs) > 0 && slices.Contains(d.Scopes, remoteproto.ScopeSessions)
	})
}
