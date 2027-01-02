package remotehost

import (
	"net/http"
	"slices"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	credentialProofField = "proof"
	credentialJWSField   = "jws"
)

var credentialListQuery = []string{"all_profiles", "session", "cursor", fieldLimit}
var mobileCredentialOperations = []MobileOperation{
	{Method: http.MethodGet, Fields: []string{}, Route: "/api/credentials/requests", Query: credentialListQuery},
	{Method: http.MethodGet, Fields: []string{}, Route: "/api/credentials/requests/:id", Query: []string{}},
	{
		Method: http.MethodPost,
		Route:  "/api/credentials/requests/:id/approve",
		Fields: []string{credentialProofField},
		Nested: map[string][]string{credentialProofField: {credentialJWSField}},
	},
	{Method: http.MethodPost, Route: "/api/credentials/requests/:id/deny", Fields: []string{}},
	{Method: http.MethodGet, Fields: []string{}, Route: "/api/credentials/grants", Query: credentialListQuery},
	{Method: http.MethodDelete, Route: "/api/credentials/grants/:id", Fields: []string{}},
	{Method: http.MethodGet, Fields: []string{}, Route: "/api/credentials/signing-context", Query: []string{}},
	{Method: http.MethodGet, Fields: []string{}, Route: "/api/credentials/approvers", Query: []string{}},
	{Method: http.MethodPost, Route: "/api/credentials/approvers/challenges", Fields: []string{"kind"}},
	{
		Method: http.MethodPost,
		Route:  "/api/credentials/approvers",
		Fields: []string{"name", "registration", credentialJWSField},
	},
	{
		Method: http.MethodPost,
		Route:  "/api/credentials/approvers/:id/confirm",
		Fields: []string{"code", credentialProofField},
		Nested: map[string][]string{credentialProofField: {credentialJWSField}},
	},
	{Method: http.MethodDelete, Route: "/api/credentials/approvers/:id", Fields: []string{}},
}

func (h *Host) CredentialDeviceAllowed(id remoteproto.DeviceID) bool {
	_, run, _ := h.deviceState()
	if run == nil {
		return false
	}
	return run.sessions.CredentialDeviceAllowed(id)
}

// Approval runs under the global writer. Snapshot reconciliation also needs that writer,
// so read the published admission state without acquiring the reconciliation lock.
func (s *Sessions) CredentialDeviceAllowed(id remoteproto.DeviceID) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.admission.blocked {
		return false
	}
	snapshot := s.admission.snapshot
	return snapshot.Linked && slices.ContainsFunc(snapshot.Devices, func(d remoteproto.SnapshotDevice) bool {
		return d.DeviceID == id && len(d.JKTs) > 0 && slices.Contains(d.Scopes, remoteproto.ScopeSessions)
	})
}
