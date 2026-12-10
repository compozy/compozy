package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

type sessionCommandInvokeManagerStub struct {
	testutil.StubSessionManager
	received *session.AgentCommandRequest
	result   session.AgentCommandResult
	err      error
}

func (s *sessionCommandInvokeManagerStub) RequestAgentCommand(
	_ context.Context,
	id string,
	request session.AgentCommandRequest,
) (session.AgentCommandResult, error) {
	if s.received != nil {
		*s.received = request
	}
	if s.err != nil {
		return session.AgentCommandResult{}, s.err
	}
	result := s.result
	result.SessionID = id
	return result, nil
}

func newSessionCommandHandlers(stub *sessionCommandInvokeManagerStub) *core.BaseHandlers {
	return core.NewBaseHandlers(&core.BaseHandlerConfig{
		TransportName: "api-core-test",
		Sessions:      stub,
		Workspaces: testutil.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{ID: ref, Name: ref, WorkspaceID: ref}, nil
			},
		},
		Logger: testutil.DiscardLogger(),
	})
}

func TestInvokeSessionCommandHandler(t *testing.T) {
	t.Parallel()
	var received session.AgentCommandRequest
	stub := &sessionCommandInvokeManagerStub{
		StubSessionManager: testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, WorkspaceID: "ws-command", AgentName: "coder"}, nil
			},
		},
		received: &received,
		result: session.AgentCommandResult{
			TurnID:          "turn-1",
			ResolvedCommand: "compact",
			Advertised:      true,
		},
	}
	engine := gin.New()
	engine.POST(
		"/workspaces/:workspace_id/sessions/:session_id/commands/:name/invoke",
		newSessionCommandHandlers(stub).InvokeSessionCommand,
	)

	body, err := json.Marshal(map[string]any{
		"args": "keep decisions", "expected_catalog_revision": "rev-7",
	})
	if err != nil {
		t.Fatalf("json.Marshal(request) error = %v", err)
	}
	response := performRequest(
		t,
		engine,
		http.MethodPost,
		"/workspaces/ws-command/sessions/sess-command/commands/compact/invoke",
		body,
	)
	if response.Code != http.StatusAccepted {
		t.Fatalf(
			"invoke status = %d, want %d; body=%s",
			response.Code,
			http.StatusAccepted,
			response.Body.String(),
		)
	}
	var payload contract.SessionCommandInvokeResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("json.Unmarshal(invoke) error = %v", err)
	}
	if payload.SessionID != "sess-command" || payload.TurnID != "turn-1" ||
		payload.Kind != "agent_command" || payload.ResolvedCommand != "compact" ||
		!payload.Advertised || payload.Status != "accepted" {
		t.Fatalf("invoke payload = %#v, want accepted agent command receipt", payload)
	}
	if received.Name != "compact" || received.Args != "keep decisions" ||
		received.ExpectedCatalogRevision != "rev-7" {
		t.Fatalf("RequestAgentCommand request = %#v", received)
	}
}

func TestInvokeSessionCommandHandlerMapsRefusal(t *testing.T) {
	t.Parallel()
	stub := &sessionCommandInvokeManagerStub{
		StubSessionManager: testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, WorkspaceID: "ws-command"}, nil
			},
		},
		err: session.ErrCommandNotAdvertised,
	}
	engine := gin.New()
	engine.POST(
		"/workspaces/:workspace_id/sessions/:session_id/commands/:name/invoke",
		newSessionCommandHandlers(stub).InvokeSessionCommand,
	)

	response := performRequest(
		t,
		engine,
		http.MethodPost,
		"/workspaces/ws-command/sessions/sess-command/commands/deploy/invoke",
		[]byte("{}"),
	)
	if response.Code != http.StatusConflict {
		t.Fatalf(
			"refusal status = %d, want %d; body=%s",
			response.Code,
			http.StatusConflict,
			response.Body.String(),
		)
	}
	var payload contract.ErrorPayload
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("json.Unmarshal(error) error = %v", err)
	}
	if payload.Code != "command_not_advertised" {
		t.Fatalf("error code = %q, want command_not_advertised", payload.Code)
	}
}
