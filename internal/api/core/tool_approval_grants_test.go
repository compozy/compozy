package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestToolApprovalGrantHandlers(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse grant creation and revocation for an always-on descendant", func(t *testing.T) {
		t.Parallel()
		sessions := sessionManagerStub{status: func(_ context.Context, id string) (*session.Info, error) {
			info := &session.Info{ID: id, AgentName: "coder", State: session.StateActive, WorkspaceID: "registry-ws",
				ProfileID: store.DefaultProfileID}
			if id == "main" {
				info.InstanceID = "instance"
			} else {
				info.Lineage = &store.SessionLineage{ParentSessionID: "main"}
			}
			return info, nil
		}}
		engine := newToolApprovalGrantHandlerFixture(&stubToolApprovalGrantService{}, sessions)
		for _, method := range []string{http.MethodPut, http.MethodDelete} {
			target := "/tool-approval-grants?workspace_id=alpha"
			if method == http.MethodDelete {
				target = "/tool-approval-grants/grant-id?workspace_id=alpha"
			}
			request := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader("{}"))
			request.Header.Set(agentidentity.HeaderSessionID, "child")
			request.Header.Set(agentidentity.HeaderAgent, "coder")
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusForbidden || payload.Code != "tool_approval_grants_denied" {
				t.Fatalf("method=%s status=%d body=%s", method, response.Code, response.Body.String())
			}
		}
	})

	for _, tc := range []struct {
		name        string
		session     string
		permissions toolspkg.PermissionMode
		status      int
		code        string
	}{
		{
			name: "Should send a session that must ask to the native tools", session: "asks",
			permissions: toolspkg.PermissionModeApproveReads, status: http.StatusForbidden,
			code: string(toolspkg.ReasonApprovalSelfDenied),
		},
		{
			name: "Should refuse the shell of an always-on session", session: "main",
			permissions: toolspkg.PermissionModeApproveAll, status: http.StatusForbidden,
			code: "tool_approval_grants_denied",
		},
		{
			name: "Should revoke from the shell of an approve-all session", session: "free",
			permissions: toolspkg.PermissionModeApproveAll, status: http.StatusNoContent,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sessions := sessionManagerStub{status: func(_ context.Context, id string) (*session.Info, error) {
				info := &session.Info{
					ID: id, AgentName: "coder", State: session.StateActive, WorkspaceID: "registry-ws",
					ProfileID: store.DefaultProfileID, EffectivePermissions: string(tc.permissions),
				}
				if id == "main" {
					info.InstanceID = "instance"
				}
				return info, nil
			}}
			revoked := false
			engine := newToolApprovalGrantHandlerFixture(&stubToolApprovalGrantService{
				revokeFn: func(context.Context, string, string, string) error {
					revoked = true
					return nil
				},
			}, sessions)
			request := httptest.NewRequestWithContext(
				t.Context(), http.MethodDelete, "/tool-approval-grants/grant-1?workspace_id=alpha", http.NoBody,
			)
			request.Header.Set(agentidentity.HeaderShellSession, tc.session)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			if response.Code != tc.status || revoked != (tc.status == http.StatusNoContent) {
				t.Fatalf("revoke = %d %s, revoked = %v", response.Code, response.Body, revoked)
			}
			if tc.code == "" {
				return
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode refusal: %v", err)
			}
			if payload.Code != tc.code {
				t.Fatalf("refusal = %#v, want %s", payload, tc.code)
			}
		})
	}

	t.Run("Should set an agent-wide grant in the resolved workspace", func(t *testing.T) {
		t.Parallel()

		service := &stubToolApprovalGrantService{
			putFn: func(_ context.Context, grant toolspkg.ApprovalGrant) (toolspkg.ApprovalGrant, error) {
				if grant.WorkspaceID != "registry-ws" || grant.AgentName != "codex" || grant.InputDigest != "" {
					t.Fatalf("PutApprovalGrant() key = %#v, want registry-ws/codex agent-wide", grant.ApprovalGrantKey)
				}
				grant.ID = "grant-wide"
				grant.CreatedAt = toolApprovalGrantHandlerFixture().CreatedAt
				grant.LastUsedAt = grant.CreatedAt
				return grant, nil
			},
		}
		engine := newToolApprovalGrantHandlerFixture(service)
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPut,
			"/tool-approval-grants?workspace_id=alpha",
			strings.NewReader(`{
				"tool_id":"compozy__approval_probe",
				"decision":"allow",
				"scope":"agent",
				"agent_name":"codex"
			}`),
		)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)

		if response.Code != http.StatusOK {
			t.Fatalf("PUT status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ToolApprovalGrantResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("Unmarshal(PUT body) error = %v", err)
		}
		if payload.Grant.ID != "grant-wide" || payload.Grant.AgentName != "codex" || payload.Grant.InputDigest != "" {
			t.Fatalf("PUT payload = %#v, want stored agent-wide grant", payload)
		}
	})

	t.Run("Should reject an invalid wider scope without calling the store", func(t *testing.T) {
		t.Parallel()

		engine := newToolApprovalGrantHandlerFixture(&stubToolApprovalGrantService{})
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPut,
			"/tool-approval-grants?workspace_id=alpha",
			strings.NewReader(`{"tool_id":"compozy__approval_probe","decision":"allow","scope":"input"}`),
		)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)

		if response.Code != http.StatusBadRequest || response.Body.Len() == 0 {
			t.Fatalf("PUT invalid status/body = %d/%q, want 400/non-empty", response.Code, response.Body.String())
		}
	})

	t.Run("Should list only the resolved workspace grants", func(t *testing.T) {
		t.Parallel()

		service := &stubToolApprovalGrantService{
			listFn: func(_ context.Context, scope store.ReadScope, workspaceID string) ([]toolspkg.ApprovalGrant, error) {
				if scope.ProfileID != store.DefaultProfileID || scope.AllProfiles {
					t.Fatalf("ListApprovalGrants scope = %#v, want default profile", scope)
				}
				if workspaceID != "registry-ws" {
					t.Fatalf("ListApprovalGrants workspace_id = %q, want registry-ws", workspaceID)
				}
				return []toolspkg.ApprovalGrant{toolApprovalGrantHandlerFixture()}, nil
			},
		}
		engine := newToolApprovalGrantHandlerFixture(service)
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/tool-approval-grants?workspace_id=alpha",
			http.NoBody,
		)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)

		if response.Code != http.StatusOK {
			t.Fatalf("GET status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.ToolApprovalGrantListResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("Unmarshal(GET body) error = %v", err)
		}
		if payload.Total != 1 || len(payload.Grants) != 1 || payload.Grants[0].WorkspaceID != "registry-ws" {
			t.Fatalf("GET payload = %#v, want one registry-ws grant", payload)
		}
	})

	t.Run("Should revoke in the resolved workspace and return an empty body", func(t *testing.T) {
		t.Parallel()

		service := &stubToolApprovalGrantService{
			revokeFn: func(_ context.Context, profileID, workspaceID, id string) error {
				if profileID != store.DefaultProfileID {
					t.Fatalf("RevokeApprovalGrant profile_id = %q, want %q", profileID, store.DefaultProfileID)
				}
				if workspaceID != "registry-ws" || id != "grant-1" {
					t.Fatalf("RevokeApprovalGrant(%q, %q), want registry-ws/grant-1", workspaceID, id)
				}
				return nil
			},
		}
		engine := newToolApprovalGrantHandlerFixture(service)
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			"/tool-approval-grants/grant-1?workspace_id=alpha",
			http.NoBody,
		)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)

		if response.Code != http.StatusNoContent || response.Body.Len() != 0 {
			t.Fatalf("DELETE status/body = %d/%q, want 204/empty", response.Code, response.Body.String())
		}
	})

	t.Run("Should return the same not found response for any invisible grant id", func(t *testing.T) {
		t.Parallel()

		service := &stubToolApprovalGrantService{
			revokeFn: func(context.Context, string, string, string) error {
				return toolspkg.ErrApprovalGrantNotFound
			},
		}
		engine := newToolApprovalGrantHandlerFixture(service)
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			"/tool-approval-grants/foreign-grant?workspace_id=alpha",
			http.NoBody,
		)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)

		if response.Code != http.StatusNotFound || response.Body.Len() == 0 {
			t.Fatalf("DELETE invisible status/body = %d/%q, want 404/non-empty", response.Code, response.Body.String())
		}
	})

	t.Run("Should require an explicit workspace query", func(t *testing.T) {
		t.Parallel()

		engine := newToolApprovalGrantHandlerFixture(&stubToolApprovalGrantService{})
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/tool-approval-grants",
			http.NoBody,
		)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)

		if response.Code != http.StatusBadRequest || response.Body.Len() == 0 {
			t.Fatalf(
				"GET missing workspace status/body = %d/%q, want 400/non-empty",
				response.Code,
				response.Body.String(),
			)
		}
	})
}

func newToolApprovalGrantHandlerFixture(service ToolApprovalGrantService, sessions ...SessionManager) *gin.Engine {
	gin.SetMode(gin.TestMode)
	resolver := workspaceResolveServiceStub{
		resolve: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
			return workspacepkg.ResolvedWorkspace{
				ID: "registry-ws", Name: "alpha",
				WorkspaceID: "public-ws",
			}, nil
		},
	}
	handlers := NewBaseHandlers(&BaseHandlerConfig{
		TransportName:  "tool-approval-grants-test",
		ApprovalGrants: service,
		Workspaces:     resolver,
	})
	if len(sessions) > 0 {
		handlers.Sessions = sessions[0]
	}
	engine := gin.New()
	engine.PUT("/tool-approval-grants", handlers.SetToolApprovalGrant)
	engine.GET("/tool-approval-grants", handlers.ListToolApprovalGrants)
	engine.DELETE("/tool-approval-grants/:id", handlers.RevokeToolApprovalGrant)
	return engine
}

func toolApprovalGrantHandlerFixture() toolspkg.ApprovalGrant {
	now := time.Date(2026, time.July, 15, 12, 0, 0, 0, time.UTC)
	return toolspkg.ApprovalGrant{
		ID:          "grant-1",
		WorkspaceID: "registry-ws",
		AgentName:   "codex",
		ToolID:      "compozy__approval_probe",
		InputDigest: "sha256:abc",
		Decision:    toolspkg.ApprovalGrantAllow,
		CreatedAt:   now,
		LastUsedAt:  now,
	}
}

type stubToolApprovalGrantService struct {
	lookupFn func(context.Context, toolspkg.ApprovalGrantKey) (toolspkg.ApprovalGrant, bool, error)
	putFn    func(context.Context, toolspkg.ApprovalGrant) (toolspkg.ApprovalGrant, error)
	listFn   func(context.Context, store.ReadScope, string) ([]toolspkg.ApprovalGrant, error)
	revokeFn func(context.Context, string, string, string) error
}

var _ ToolApprovalGrantService = (*stubToolApprovalGrantService)(nil)

func (s *stubToolApprovalGrantService) LookupApprovalGrant(
	ctx context.Context,
	key toolspkg.ApprovalGrantKey,
) (toolspkg.ApprovalGrant, bool, error) {
	if s.lookupFn != nil {
		return s.lookupFn(ctx, key)
	}
	return toolspkg.ApprovalGrant{}, false, nil
}

func (s *stubToolApprovalGrantService) PutApprovalGrant(
	ctx context.Context,
	grant toolspkg.ApprovalGrant,
) (toolspkg.ApprovalGrant, error) {
	if s.putFn != nil {
		return s.putFn(ctx, grant)
	}
	return toolspkg.ApprovalGrant{}, errors.New("unexpected PutApprovalGrant call")
}

func (s *stubToolApprovalGrantService) ListApprovalGrants(
	ctx context.Context,
	scope store.ReadScope,
	workspaceID string,
) ([]toolspkg.ApprovalGrant, error) {
	if s.listFn != nil {
		return s.listFn(ctx, scope, workspaceID)
	}
	return []toolspkg.ApprovalGrant{}, nil
}

func (s *stubToolApprovalGrantService) RevokeApprovalGrant(
	ctx context.Context,
	profileID string,
	workspaceID string,
	id string,
) error {
	if s.revokeFn != nil {
		return s.revokeFn(ctx, profileID, workspaceID, id)
	}
	return errors.New("unexpected RevokeApprovalGrant call")
}
