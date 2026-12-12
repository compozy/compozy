package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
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
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{ID: id, WorkspaceID: "ws-command", AgentName: "coder"}, nil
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

// Invariant: the accepted command receipt leaves its turn's event stream with an
// owner: the handler's drain registry holds it, and the transport's shutdown
// joins it instead of leaving an untracked goroutine behind.
func TestInvokeSessionCommandHandlerOwnsItsEventDrain(t *testing.T) {
	t.Parallel()
	events := make(chan acp.AgentEvent)
	stub := &sessionCommandInvokeManagerStub{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{ID: id, WorkspaceID: "ws-command", AgentName: "coder"}, nil
		},
		result: session.AgentCommandResult{
			TurnID:          "turn-1",
			ResolvedCommand: "compact",
			Advertised:      true,
			Events:          events,
		},
	}
	handlers := newSessionCommandHandlers(stub)
	engine := gin.New()
	engine.POST(
		"/workspaces/:workspace_id/sessions/:session_id/commands/:name/invoke",
		handlers.InvokeSessionCommand,
	)

	response := performRequest(
		t,
		engine,
		http.MethodPost,
		"/workspaces/ws-command/sessions/sess-command/commands/compact/invoke",
		[]byte("{}"),
	)
	if response.Code != http.StatusAccepted {
		t.Fatalf("invoke status = %d, want %d; body=%s", response.Code, http.StatusAccepted, response.Body.String())
	}

	shutdown := make(chan error, 1)
	go func() { shutdown <- handlers.ShutdownCommandEventDrains(context.Background()) }()
	select {
	case err := <-shutdown:
		t.Fatalf("ShutdownCommandEventDrains() returned before the drain ended: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(events)
	select {
	case err := <-shutdown:
		if err != nil {
			t.Fatalf("ShutdownCommandEventDrains() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ShutdownCommandEventDrains() did not join the finished drain")
	}
}

func TestInvokeSessionCommandHandlerMapsDomainErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		err     error
		status  int
		code    string
		details map[string]string
	}{
		{
			name:   "invalid command",
			err:    session.ErrInvalidCommand,
			status: http.StatusBadRequest,
			code:   "invalid_command",
		},
		{
			name:   "builtin or skill",
			err:    session.ErrCommandNotAgentScoped,
			status: http.StatusUnprocessableEntity,
			code:   "command_not_agent_scoped",
		},
		{
			name: "unavailable command keeps its catalog reason",
			err: &session.CommandUnavailableError{
				Name:   "deploy",
				Reason: "Wait for the current turn to finish.",
			},
			status:  http.StatusConflict,
			code:    "command_unavailable",
			details: map[string]string{"unavailable_reason": "Wait for the current turn to finish."},
		},
		{
			name:   "catalog revision mismatch",
			err:    session.ErrCommandCatalogRevisionMismatch,
			status: http.StatusConflict,
			code:   "catalog_revision_mismatch",
		},
		{
			name:   "rewritten command",
			err:    session.ErrCommandRewritten,
			status: http.StatusConflict,
			code:   "command_rewritten",
		},
		{
			name:   "agent mismatch",
			err:    session.ErrCommandAgentMismatch,
			status: http.StatusUnprocessableEntity,
			code:   "command_agent_mismatch",
		},
		{
			name:   "non-operator ingress",
			err:    session.ErrCommandIngressForbidden,
			status: http.StatusForbidden,
			code:   "forbidden",
		},
		{
			name:   "busy command path",
			err:    session.ErrPromptInProgress,
			status: http.StatusConflict,
			code:   "session_busy",
		},
		{
			name:   "stopped session",
			err:    session.ErrSessionNotActive,
			status: http.StatusBadRequest,
			code:   "session_not_promptable",
		},
	} {
		t.Run("Should map "+test.name, func(t *testing.T) {
			t.Parallel()
			stub := &sessionCommandInvokeManagerStub{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{ID: id, WorkspaceID: "ws-command"}, nil
				},
				err: test.err,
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
			if response.Code != test.status {
				t.Fatalf(
					"status = %d, want %d; body=%s",
					response.Code,
					test.status,
					response.Body.String(),
				)
			}
			var payload contract.ErrorPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("json.Unmarshal(error) error = %v", err)
			}
			if payload.Code != test.code {
				t.Fatalf("error code = %q, want %q", payload.Code, test.code)
			}
			if len(test.details) > 0 {
				if !reflect.DeepEqual(payload.Details, test.details) {
					t.Fatalf("error details = %#v, want %#v", payload.Details, test.details)
				}
			}
		})
	}
}

func TestInvokeSessionCommandHandlerMapsRefusal(t *testing.T) {
	t.Parallel()
	stub := &sessionCommandInvokeManagerStub{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{ID: id, WorkspaceID: "ws-command"}, nil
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
