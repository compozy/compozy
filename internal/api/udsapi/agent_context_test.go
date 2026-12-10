package udsapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type agentContextServiceFunc func(context.Context, *session.Info) (contract.AgentContextPayload, error)

func TestAgentContextReturnsSituationPayload(t *testing.T) {
	t.Parallel()

	t.Run("Should return the situation payload for the caller session", func(t *testing.T) {
		t.Parallel()

		manager := activeAgentSessionManager(t)
		handlers := newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t))
		handlers.AgentContextService = agentContextServiceFunc(
			func(_ context.Context, info *session.Info) (contract.AgentContextPayload, error) {
				if info.ID != "sess-agent" || info.AgentName != "coder" {
					t.Fatalf("ContextForSession() info = %#v, want caller session", info)
				}
				return contract.AgentContextPayload{
					Self: contract.AgentIdentityPayload{
						SessionID: info.ID,
						AgentName: info.AgentName,
						Provider:  info.Provider,
					},
					Workspace: contract.AgentWorkspacePayload{ID: info.WorkspaceID, RootDir: info.Workspace},
					Session: contract.AgentSessionPayload{
						ID:    info.ID,
						State: info.State,

						CreatedAt: info.CreatedAt,
						UpdatedAt: info.UpdatedAt,
					},
					LoopExecution: contract.AgentLoopExecutionContextPayload{
						Available:   true,
						ExecutionID: "exec-1",
						LoopRunID:   "run-1",
						NodeID:      "node-1",
						Status:      "running",
					},
					Capabilities: contract.AgentCapabilitySectionPayload{},
					Limits: contract.AgentLimitsPayload{
						ContextSectionLimit:      20,
						MaxActiveExecutionLeases: 4,
					},
					Provenance: contract.AgentContextProvenancePayload{
						GeneratedAt: time.Date(2026, 4, 26, 10, 0, 0, 0, time.UTC),
						Source:      "test",
					},
				}, nil
			},
		)
		engine := newTestRouter(t, handlers)

		recorder := performAgentKernelRequest(
			t,
			engine,
			http.MethodGet,
			"/api/agent/context",
			nil,
			agentKernelHeaders(),
		)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
		}

		var response contract.AgentContextResponse
		decodeJSONResponse(t, recorder, &response)
		if response.Context.Self.SessionID != "sess-agent" ||
			response.Context.Workspace.ID != "ws-1" ||
			!response.Context.LoopExecution.Available ||
			response.Context.LoopExecution.ExecutionID != "exec-1" ||
			response.Context.Limits.MaxActiveExecutionLeases != 4 {
			t.Fatalf("context = %#v, want validated situation payload", response.Context)
		}
	})
}

func TestAgentCoordinatorConfigRouteReturnsGone(t *testing.T) {
	t.Parallel()

	t.Run("Should return 410 task_surface_removed for retired coordinator config", func(t *testing.T) {
		t.Parallel()

		manager := activeAgentSessionManager(t)
		handlers := newTestHandlers(t, manager, stubObserver{}, newTestHomePaths(t))
		engine := newTestRouter(t, handlers)

		recorder := performAgentKernelRequest(
			t,
			engine,
			http.MethodGet,
			"/api/agent/coordinator/config",
			nil,
			agentKernelHeaders(),
		)
		if recorder.Code != http.StatusGone {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusGone, recorder.Body.String())
		}

		var response contract.RetiredSurfaceErrorPayload
		decodeJSONResponse(t, recorder, &response)
		if response.Code != core.RetiredTaskSurfaceCode || response.Replacement == "" {
			t.Fatalf("payload = %#v, want %s with replacement", response, core.RetiredTaskSurfaceCode)
		}
	})
}

func (f agentContextServiceFunc) ContextForSession(
	ctx context.Context,
	info *session.Info,
) (contract.AgentContextPayload, error) {
	return f(ctx, info)
}

func activeAgentSessionManager(t *testing.T) *stubSessionManager {
	t.Helper()

	return &stubSessionManager{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id != "sess-agent" {
				return nil, session.ErrSessionNotFound
			}
			now := time.Date(2026, 4, 26, 10, 0, 0, 0, time.UTC)
			return &session.Info{
				ID:          "sess-agent",
				ProfileID:   store.DefaultProfileID,
				Name:        "worker",
				AgentName:   "coder",
				Provider:    "test-provider",
				WorkspaceID: "ws-1",
				Workspace:   "/workspace/project",

				Type:      session.SessionTypeUser,
				State:     session.StateActive,
				CreatedAt: now,
				UpdatedAt: now,
			}, nil
		},
	}
}

func performAgentKernelRequest(
	t *testing.T,
	engine http.Handler,
	method string,
	path string,
	body []byte,
	headers map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, path, bytesReader(body))
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder
}

func agentKernelHeaders() map[string]string {
	return map[string]string{
		agentidentity.HeaderSessionID: "sess-agent",
		agentidentity.HeaderAgent:     "coder",
	}
}

func bytesReader(body []byte) *bytes.Reader {
	if body == nil {
		return bytes.NewReader(nil)
	}
	return bytes.NewReader(body)
}
