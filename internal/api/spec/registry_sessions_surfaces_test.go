package spec

import (
	"slices"
	"testing"
)

// Suite: A2UI surface OpenAPI and transport registry.
// Invariant: every published surface operation declares the transports the daemon
// actually routes, so a client that trusts x-compozy-transports never calls a
// route the daemon does not serve.
// Owning layer: internal/api/spec. Canonical suite: this file.
func TestSurfaceOperationsSupportHTTPAndUDS(t *testing.T) {
	t.Parallel()

	t.Run("Should declare both transports for every surface operation", func(t *testing.T) {
		t.Parallel()

		want := map[string]string{
			"GET /api/workspaces/{workspace_id}/sessions/{session_id}/surfaces":                       "listSessionSurfaces",
			"POST /api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/clear":   "clearSessionSurface",
			"POST /api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/actions": "postSessionSurfaceAction",
		}
		seen := make(map[string]OperationSpec, len(want))
		for _, operation := range Operations() {
			key := operation.Method + " " + operation.Path
			if _, exists := want[key]; exists {
				seen[key] = operation
			}
		}
		if len(seen) != len(want) {
			t.Fatalf("surface operations found = %d, want %d; seen = %v", len(seen), len(want), seen)
		}
		for key, operation := range seen {
			if operation.OperationID != want[key] {
				t.Fatalf("%s operation ID = %q, want %q", key, operation.OperationID, want[key])
			}
			if !slices.Equal(operation.Transports, []Transport{TransportHTTP, TransportUDS}) {
				t.Fatalf("%s transports = %v, want [http uds]", key, operation.Transports)
			}
		}
	})
}
