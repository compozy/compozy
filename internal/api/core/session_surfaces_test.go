package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
	"github.com/gin-gonic/gin"
)

// Suite: the shared A2UI surface routes. Invariant: the inventory, clear and
// action operations behave identically on every transport that serves them, and
// only an authenticated operator may act on a surface.
// Owning layer: internal/api/core. Canonical suite: this file.

// surfaceSessionManager adds the surface capabilities the shared routes need to
// the shared session manager stub.
type surfaceSessionManager struct {
	*testutil.StubSessionManager
}

func (m *surfaceSessionManager) ClearSurface(_ context.Context, _ string, surfaceID string, revision int) error {
	if surfaceID != "booking" || revision != 2 {
		return a2ui.Errorf(a2ui.ReasonStaleRevision, "/expected_revision", "stale")
	}
	return nil
}

func (m *surfaceSessionManager) InspectSurfaces(
	_ context.Context,
	_ string,
) ([]session.SurfaceInspection, error) {
	return []session.SurfaceInspection{
		{SurfaceID: "booking", CatalogID: "compozy/ui/v1", Origin: "sess-123", Revision: 2, ComponentCount: 3},
	}, nil
}

func newSurfaceFixture(t *testing.T, manager *surfaceSessionManager) handlerFixture {
	t.Helper()
	fixture := newHandlerFixture(
		t,
		manager.StubSessionManager,
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(gin.Recovery())
	core.RegisterSessionSurfaceRoutes(
		engine.Group("/api/workspaces/:workspace_id/sessions"),
		fixture.Handlers,
	)
	fixture.Engine = engine
	return fixture
}

func newSurfaceSessionManager(t *testing.T) *surfaceSessionManager {
	t.Helper()
	manager := &surfaceSessionManager{StubSessionManager: testSessionManager("ws-workspace", "sess-123")}
	manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
		return &session.Info{
			ID:          id,
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-workspace",
			State:       session.StateActive,
		}, nil
	}
	return manager
}

func TestSessionSurfaceRoutes(t *testing.T) {
	t.Parallel()

	t.Run("Should list the live surfaces of one session", func(t *testing.T) {
		t.Parallel()
		fixture := newSurfaceFixture(t, newSurfaceSessionManager(t))
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/api/workspaces/ws-workspace/sessions/sess-123/surfaces",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
		}
		var result contract.SurfaceInventoryResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Surfaces) != 1 || result.Surfaces[0].SurfaceID != "booking" ||
			result.Surfaces[0].Revision != 2 {
			t.Fatalf("inventory = %#v", result)
		}
	})

	t.Run("Should clear a surface at the displayed revision", func(t *testing.T) {
		t.Parallel()
		fixture := newSurfaceFixture(t, newSurfaceSessionManager(t))
		path := "/api/workspaces/ws-workspace/sessions/sess-123/surfaces/booking/clear"
		for _, tc := range []struct {
			body   string
			status int
		}{
			{body: `{"expected_revision":2}`, status: http.StatusNoContent},
			{body: `{"expected_revision":1}`, status: http.StatusConflict},
			{body: `{"expected_revision":0}`, status: http.StatusBadRequest},
		} {
			response := performRequest(t, fixture.Engine, http.MethodPost, path, []byte(tc.body))
			if response.Code != tc.status {
				t.Fatalf(
					"clear %s: status = %d, want %d; body = %s",
					tc.body,
					response.Code,
					tc.status,
					response.Body.String(),
				)
			}
		}
	})

	t.Run("Should queue a validated surface action through the existing input queue", func(t *testing.T) {
		t.Parallel()
		var got session.SendPromptOpts
		manager := newSurfaceSessionManager(t)
		manager.SendPromptFn = func(
			_ context.Context, _ string, opts session.SendPromptOpts,
		) (session.SendPromptResult, error) {
			got = opts
			return session.SendPromptResult{
				Status:        "queued",
				Mode:          session.BusyInputModeQueue,
				Delivery:      store.SessionInputDeliveryAfterTurn,
				QueueEntryID:  "entry-1",
				QueuePosition: 2,
			}, nil
		}
		fixture := newSurfaceFixture(t, manager)
		body := []byte(
			`{"action":{"version":"1.0","action":{"name":"confirm","surfaceId":"booking",` +
				`"sourceComponentId":"button","timestamp":"2026-12-02T12:00:00Z","context":{}}},` +
				`"expected_revision":3,"idempotency_key":"action-1"}`,
		)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/api/workspaces/ws-workspace/sessions/sess-123/surfaces/booking/actions",
			body,
		)
		if response.Code != http.StatusAccepted {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
		}
		if got.SurfaceAction == nil || got.SurfaceAction.SurfaceID != "booking" ||
			got.SurfaceAction.ExpectedRevision != 3 ||
			got.IdempotencyKey != "action-1" ||
			got.Mode != session.BusyInputModeQueue {
			t.Fatalf("admission = %#v", got)
		}
	})

	t.Run("Should report a stale revision as a conflict", func(t *testing.T) {
		t.Parallel()
		manager := newSurfaceSessionManager(t)
		manager.SendPromptFn = func(
			_ context.Context, _ string, _ session.SendPromptOpts,
		) (session.SendPromptResult, error) {
			return session.SendPromptResult{},
				a2ui.Errorf(a2ui.ReasonStaleRevision, "/expected_revision", "stale")
		}
		fixture := newSurfaceFixture(t, manager)
		body := []byte(
			`{"action":{"version":"1.0","action":{"name":"confirm","surfaceId":"booking",` +
				`"sourceComponentId":"button","timestamp":"2026-12-02T12:00:00Z","context":{}}},` +
				`"expected_revision":1,"idempotency_key":"action-1"}`,
		)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/api/workspaces/ws-workspace/sessions/sess-123/surfaces/booking/actions",
			body,
		)
		if response.Code != http.StatusConflict {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
		}
	})
}
