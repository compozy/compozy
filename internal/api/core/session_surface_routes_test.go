package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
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
	cleared []clearedSurface
}

type clearedSurface struct {
	surfaceID string
	revision  int
}

func (m *surfaceSessionManager) ClearSurface(_ context.Context, _ string, surfaceID string, revision int) error {
	if surfaceID != "booking" || revision != 2 {
		return a2ui.Errorf(a2ui.ReasonStaleRevision, "/expected_revision", "stale")
	}
	m.cleared = append(m.cleared, clearedSurface{surfaceID: surfaceID, revision: revision})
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

// newSurfaceFixture builds the shared surface routes over a manager that carries the
// surface capabilities. The fixture helper copies the shared session stub, so the
// capability-bearing manager replaces the fixture's manager after the fixture is
// built; otherwise the route cannot reach the surface operations at all.
func newSurfaceFixture(t *testing.T, manager *surfaceSessionManager) handlerFixture {
	t.Helper()
	fixture := newSurfaceRouteFixture(t, manager.StubSessionManager)
	fixture.Handlers.Sessions = manager
	return fixture
}

// newSurfaceRouteFixture registers the shared surface routes over a plain session
// manager, for the case where the manager carries no surface capability at all.
func newSurfaceRouteFixture(t *testing.T, manager *testutil.StubSessionManager) handlerFixture {
	t.Helper()
	fixture := newHandlerFixture(
		t,
		manager,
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
	stub := testSessionManager("ws-workspace", "sess-123")
	stub.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
		return &session.Info{
			ID:          id,
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "ws-workspace",
			State:       session.StateActive,
		}, nil
	}
	return &surfaceSessionManager{StubSessionManager: stub}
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
			body    string
			status  int
			wantErr string
		}{
			{body: `{"expected_revision":2}`, status: http.StatusNoContent},
			{
				body: `{"expected_revision":1}`, status: http.StatusConflict,
				wantErr: "stale",
			},
			{
				body: `{"expected_revision":0}`, status: http.StatusBadRequest,
				wantErr: "expected_revision must be positive",
			},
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
			if tc.wantErr == "" {
				continue
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("clear %s: body = %s", tc.body, response.Body.String())
			}
			if !strings.Contains(payload.Error, tc.wantErr) {
				t.Fatalf(
					"clear %s: error = %q, want it to name %q",
					tc.body,
					payload.Error,
					tc.wantErr,
				)
			}
		}
	})

	t.Run("Should answer the inventory with the live surfaces and clear the revision it displayed", func(t *testing.T) {
		t.Parallel()
		manager := newSurfaceSessionManager(t)
		fixture := newSurfaceFixture(t, manager)
		inventory := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/api/workspaces/ws-workspace/sessions/sess-123/surfaces",
			nil,
		)
		if inventory.Code != http.StatusOK {
			t.Fatalf("inventory status = %d, body = %s", inventory.Code, inventory.Body.String())
		}
		var result contract.SurfaceInventoryResponse
		if err := json.Unmarshal(inventory.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Surfaces) != 1 || result.Surfaces[0].SurfaceID != "booking" {
			t.Fatalf("inventory = %#v", result)
		}
		cleared := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/api/workspaces/ws-workspace/sessions/sess-123/surfaces/booking/clear",
			[]byte(`{"expected_revision":2}`),
		)
		if cleared.Code != http.StatusNoContent {
			t.Fatalf("clear status = %d, body = %s", cleared.Code, cleared.Body.String())
		}
		if len(manager.cleared) != 1 || manager.cleared[0].surfaceID != "booking" ||
			manager.cleared[0].revision != result.Surfaces[0].Revision {
			t.Fatalf("cleared = %#v, want the displayed revision %d", manager.cleared, result.Surfaces[0].Revision)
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
		var payload contract.ErrorPayload
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("body = %s", response.Body.String())
		}
		if !strings.Contains(payload.Error, "stale") {
			t.Fatalf("error = %q, want it to name the stale revision", payload.Error)
		}
	})

	t.Run(
		"Should report the surfaces as unavailable when the manager carries no surface capability",
		func(t *testing.T) {
			t.Parallel()
			manager := testSessionManager("ws-workspace", "sess-123")
			fixture := newSurfaceRouteFixture(t, manager)
			response := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/api/workspaces/ws-workspace/sessions/sess-123/surfaces",
				nil,
			)
			if response.Code != http.StatusNotImplemented {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), "session surfaces are unavailable") {
				t.Fatalf("body = %s, want the unavailable reason", response.Body.String())
			}
		},
	)
}
