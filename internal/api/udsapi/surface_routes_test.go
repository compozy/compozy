package udsapi

import (
	"slices"
	"strings"
	"testing"

	apispec "github.com/compozy/compozy/internal/api/spec"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
)

// Suite: the UDS router against the published operation registry.
// Invariant: every operation the spec declares for the UDS transport is routed
// on the UDS router, so the published x-compozy-transports contract is reachable.
// Owning layer: internal/api/udsapi. Canonical suite: this file.
func TestUDSSurfaceRoutesMatchDocumentedSpecOperations(t *testing.T) {
	t.Parallel()
	t.Run("Should route every published surface operation over UDS", func(t *testing.T) {
		t.Parallel()

		engine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t)))
		udsRoutes := apitestutil.RoutesFromEngine(engine.Routes(), isDocumentedSurfaceRoute)
		httpRoutes := apitestutil.DocumentedRoutesForTransport(apispec.TransportHTTP, isDocumentedSurfaceRoute)
		if !slices.Equal(udsRoutes, httpRoutes) {
			t.Fatalf("UDS surface routes = %v, want documented HTTP routes %v", udsRoutes, httpRoutes)
		}
		specRoutes := apitestutil.DocumentedRoutesForTransport(apispec.TransportUDS, isDocumentedSurfaceRoute)
		if !slices.Equal(udsRoutes, specRoutes) {
			t.Fatalf("UDS surface routes = %v, want documented UDS routes %v", udsRoutes, specRoutes)
		}
	})
}

// isDocumentedSurfaceRoute matches the surface routes in both the engine form
// (`:session_id`) and the published spec form (`{session_id}`).
func isDocumentedSurfaceRoute(path string) bool {
	return strings.Contains(path, "/sessions/") && strings.Contains(path, "/surfaces")
}
