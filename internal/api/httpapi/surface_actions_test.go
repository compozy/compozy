package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

func TestSurfaceActionHandler(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		admissionErr error
		result       session.SendPromptResult
		status       int
	}{
		{
			name: "Should queue the validated surface action",
			result: session.SendPromptResult{
				Status:        "queued",
				Mode:          session.BusyInputModeQueue,
				Delivery:      store.SessionInputDeliveryAfterTurn,
				QueueEntryID:  "entry-1",
				QueuePosition: 2,
			},
			status: http.StatusAccepted,
		},
		{
			name: "Should accept the action directly on an idle session",
			result: session.SendPromptResult{
				Status:   "accepted",
				Mode:     session.BusyInputModeQueue,
				Delivery: store.SessionInputDeliveryDirect,
			},
			status: http.StatusOK,
		},
		{name: "Should report a stale revision", admissionErr: a2ui.Errorf(a2ui.ReasonStaleRevision, "/expected_revision", "stale"), status: http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got session.SendPromptOpts
			manager := &stubSessionManager{
				SendPromptFn: func(_ context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
					got = opts
					if tc.admissionErr != nil {
						return session.SendPromptResult{}, tc.admissionErr
					}
					return tc.result, nil
				},
			}
			handlers := newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t))
			engine := newTestRouter(t, handlers)
			body := []byte(
				`{"action":{"version":"1.0","action":{"name":"confirm","surfaceId":"booking","sourceComponentId":"button","timestamp":"2026-12-02T12:00:00Z","context":{}}},"expected_revision":3,"idempotency_key":"action-1"}`,
			)
			response := performRequest(
				t,
				engine,
				http.MethodPost,
				"/api/workspaces/ws-workspace/sessions/sess-123/surfaces/booking/actions",
				body,
			)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, tc.status, response.Body.String())
			}
			if got.SurfaceAction == nil || got.SurfaceAction.SurfaceID != "booking" ||
				got.SurfaceAction.ExpectedRevision != 3 ||
				got.IdempotencyKey != "action-1" ||
				got.Mode != session.BusyInputModeQueue {
				t.Fatalf("admission = %#v", got)
			}
			if tc.admissionErr == nil {
				var result contract.SendPromptResultResponse
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.Prompt.Status != tc.result.Status || result.Prompt.QueueEntryID != tc.result.QueueEntryID {
					t.Fatalf("response = %#v, want status %q", result, tc.result.Status)
				}
			}
		})
	}
}

type surfaceInspectorStub struct{ *stubSessionManager }

func (s *surfaceInspectorStub) ClearSurface(_ context.Context, _ string, surfaceID string, revision int) error {
	if surfaceID != "booking" || revision != 2 {
		return a2ui.Errorf(a2ui.ReasonStaleRevision, "/expected_revision", "stale")
	}
	return nil
}

func (s *surfaceInspectorStub) InspectSurfaces(_ context.Context, _ string) ([]session.SurfaceInspection, error) {
	return []session.SurfaceInspection{
		{SurfaceID: "booking", CatalogID: "compozy/ui/v1", Origin: "sess-123", Revision: 2, ComponentCount: 3},
	}, nil
}

func TestSurfaceInventoryHandler(t *testing.T) {
	t.Parallel()
	t.Run("Should return the authoritative surface summaries", func(t *testing.T) {
		t.Parallel()
		manager := &surfaceInspectorStub{
			stubSessionManager: &stubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					info := newSessionInfo(id)
					info.WorkspaceID = "ws-workspace"
					return info, nil
				},
			},
		}
		handlers := newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t))
		response := performRequest(
			t,
			newTestRouter(t, handlers),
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
		if len(result.Surfaces) != 1 || result.Surfaces[0].SurfaceID != "booking" || result.Surfaces[0].Revision != 2 {
			t.Fatalf("inventory = %#v", result)
		}
	})
}

func TestClearSurfaceHandler(t *testing.T) {
	t.Parallel()
	manager := &surfaceInspectorStub{stubSessionManager: &stubSessionManager{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			info := newSessionInfo(id)
			info.WorkspaceID = "ws-workspace"
			return info, nil
		},
	}}
	handlers := newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t))
	engine := newTestRouter(t, handlers)
	path := "/api/workspaces/ws-workspace/sessions/sess-123/surfaces/booking/clear"
	for _, tc := range []struct {
		body   string
		status int
	}{
		{body: `{"expected_revision":2}`, status: http.StatusNoContent},
		{body: `{"expected_revision":1}`, status: http.StatusConflict},
		{body: `{"expected_revision":0}`, status: http.StatusBadRequest},
	} {
		response := performRequest(t, engine, http.MethodPost, path, []byte(tc.body))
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
}
