package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentmemory"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// sessionScopeNotifyManager adds operator notification delivery to the shared session stub.
type sessionScopeNotifyManager struct {
	*apitest.StubSessionManager
	notifications int
}

var _ operatorNotificationPublisher = (*sessionScopeNotifyManager)(nil)

func (m *sessionScopeNotifyManager) PublishOperatorNotification(
	context.Context,
	session.NotifyRequest,
) (session.NotifyResult, error) {
	m.notifications++
	return session.NotifyResult{Outcome: session.NotifyOutcomeDelivered}, nil
}

func newSessionScopeMonitorService(t *testing.T) *monitorpkg.Service {
	t.Helper()
	service, err := monitorpkg.NewService(t.Context(), nil, &monitorSessionWaker{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := service.Shutdown(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	return service
}

func newSessionScopeRegistry(
	t *testing.T,
) (*toolspkg.RuntimeRegistry, *sessionScopeNotifyManager, *monitorpkg.Service) {
	t.Helper()
	service := newSessionScopeMonitorService(t)
	sessions := &sessionScopeNotifyManager{StubSessionManager: nativeTestSessionManager("ws-1")}
	registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
		Sessions:     sessions,
		Workspaces:   nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
		Monitors:     func() *monitorpkg.Service { return service },
		AgentMemory:  agentmemory.NewStore(t.TempDir()),
		AgentCatalog: nativeAgentCatalogStub{},
	}, nativeApproveAllPolicyInputs())
	return registry, sessions, service
}

// Invariant: a session-scoped tool without a caller session is a scope denial, not a
// schema failure, and carries operator guidance. Owner: native tool dispatch.
func TestNativeSessionScopedToolsRequireCallerSession(t *testing.T) {
	t.Parallel()
	registry, _, service := newSessionScopeRegistry(t)
	scope := toolspkg.Scope{WorkspaceID: "ws-1"}

	for _, tc := range []struct {
		name  string
		id    toolspkg.ToolID
		input string
	}{
		{"Should refuse monitor_list without a caller session", toolspkg.ToolIDMonitorList, `{}`},
		{
			"Should refuse monitor_create without a caller session",
			toolspkg.ToolIDMonitorCreate,
			`{"kind":"timer","delay_seconds":5,"description":"wait"}`,
		},
		{
			"Should refuse monitor_cancel without a caller session",
			toolspkg.ToolIDMonitorCancel,
			`{"monitor_id":"mon-1"}`,
		},
		{
			"Should report the scope before a schema failure without a caller session",
			toolspkg.ToolIDMonitorCancel,
			`{}`,
		},
		{"Should refuse notify without a caller session", toolspkg.ToolIDNotify, `{"title":"t","body":"b"}`},
		{"Should refuse agent_memory_changes without a caller session", toolspkg.ToolIDAgentMemoryChanges, `{}`},
		{"Should refuse agent_memory_add without a caller session", toolspkg.ToolIDAgentMemoryAdd, `{"text":"note"}`},
		{"Should refuse agent_memory_replace without a caller session", toolspkg.ToolIDAgentMemoryReplace, `{"match":"old","text":"new"}`},
		{"Should refuse agent_memory_remove without a caller session", toolspkg.ToolIDAgentMemoryRemove, `{"match":"note"}`},
		{
			"Should refuse agent_memory_search without a caller session",
			toolspkg.ToolIDAgentMemorySearch,
			`{"query":"x"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: tc.id,
				Input:  json.RawMessage(tc.input),
			})
			requireToolCode(t, err, toolspkg.ErrorCodeDenied)
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSessionRequired)
			toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || toolErr.Operator == nil ||
				toolErr.Operator.Cause != toolspkg.SessionRequiredCause ||
				toolErr.Operator.Recovery != toolspkg.SessionRequiredRecovery {
				t.Fatalf("operator guidance = %#v, want static session cause and recovery", toolErr)
			}
		})
	}

	if len(service.List("sess-1")) != 0 {
		t.Fatal("a sessionless call created a monitor")
	}
}

// Invariant: the handler guard keeps the same contract for internal or remote paths that
// bypass the projection-derived admission check.
func TestNativeSessionHandlerGuards(t *testing.T) {
	t.Parallel()
	service := newSessionScopeMonitorService(t)
	sessions := &sessionScopeNotifyManager{StubSessionManager: nativeTestSessionManager("ws-1")}
	native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
		Sessions:   sessions,
		Workspaces: nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
		Monitors:   func() *monitorpkg.Service { return service },
	}}
	scope := toolspkg.Scope{WorkspaceID: "ws-1"}

	for _, tc := range []struct {
		name  string
		call  toolspkg.NativeToolFunc
		id    toolspkg.ToolID
		input string
	}{
		{"Should refuse monitor_list in the handler", native.monitorList, toolspkg.ToolIDMonitorList, `{}`},
		{
			"Should refuse monitor_create in the handler",
			native.monitorCreate,
			toolspkg.ToolIDMonitorCreate,
			`{"kind":"timer","delay_seconds":5,"description":"wait"}`,
		},
		{
			"Should refuse monitor_cancel in the handler",
			native.monitorCancel,
			toolspkg.ToolIDMonitorCancel,
			`{"monitor_id":"mon-1"}`,
		},
		{"Should refuse notify in the handler", native.notifyOperator, toolspkg.ToolIDNotify, `{"title":"t","body":"b"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: tc.id,
				Input:  json.RawMessage(tc.input),
			})
			requireToolCode(t, err, toolspkg.ErrorCodeDenied)
			requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSessionRequired)
		})
	}

	_, _, err := native.agentMemoryCaller(t.Context(), scope, toolspkg.ToolIDAgentMemorySearch)
	requireToolCode(t, err, toolspkg.ErrorCodeDenied)
	requireToolReason(t, err, toolspkg.ErrToolDenied, toolspkg.ReasonSessionRequired)
}

// Invariant: with a caller session the same tools keep their current behavior.
func TestNativeSessionScopedToolsKeepSessionBehavior(t *testing.T) {
	t.Parallel()
	registry, sessions, _ := newSessionScopeRegistry(t)
	scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1"}

	if _, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDMonitorList,
		Input:  json.RawMessage(`{}`),
	}); err != nil {
		t.Fatalf("monitor_list with a session = %v", err)
	}

	if _, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDNotify,
		Input:  json.RawMessage(`{"title":"t","body":"b"}`),
	}); err != nil {
		t.Fatalf("notify with a session = %v", err)
	}
	if sessions.notifications != 1 {
		t.Fatalf("notify deliveries = %d, want 1", sessions.notifications)
	}

	_, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
		ToolID: toolspkg.ToolIDMonitorCancel,
		Input:  json.RawMessage(`{}`),
	})
	requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
	requireToolReason(t, err, toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid)
	toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
	if !ok || toolErr.Operator == nil || toolErr.Operator.Cause != `"$.monitor_id": required field missing` {
		t.Fatalf("schema operator guidance = %#v", toolErr)
	}
}

// Invariant: availability reports session_required without a caller session and stays
// scoped so one scope never reuses another scope's answer.
func TestNativeSessionAwareAvailability(t *testing.T) {
	t.Parallel()
	service := newSessionScopeMonitorService(t)
	sessions := &sessionScopeNotifyManager{StubSessionManager: nativeTestSessionManager("ws-1")}
	native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
		Sessions:     sessions,
		Workspaces:   nativeTestWorkspaceServiceWithRoot(t, t.TempDir()),
		Monitors:     func() *monitorpkg.Service { return service },
		AgentMemory:  agentmemory.NewStore(t.TempDir()),
		AgentCatalog: nativeAgentCatalogStub{},
	}}
	bindings := native.bindings()

	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDMonitorCreate,
		toolspkg.ToolIDMonitorList,
		toolspkg.ToolIDMonitorCancel,
		toolspkg.ToolIDNotify,
		toolspkg.ToolIDAgentMemorySearch,
	} {
		binding, ok := bindings[id]
		if !ok || binding.availability == nil {
			t.Fatalf("%s binding availability is missing", id)
		}
		if binding.availability.Shared {
			t.Fatalf("%s availability is shared; a session-dependent answer must stay scoped", id)
		}
		if got := binding.availability.Check(t.Context(), toolspkg.Scope{SessionID: "sess-1"}); !got.Executable {
			t.Fatalf("%s availability with a session = %#v, want executable", id, got)
		}
		got := binding.availability.Check(t.Context(), toolspkg.Scope{})
		if got.Executable || !slices.Contains(got.ReasonCodes, toolspkg.ReasonSessionRequired) {
			t.Fatalf("%s availability without a session = %#v, want session_required", id, got)
		}
	}
}

// Invariant: tool diagnostics reflect the caller session in status and callability.
func TestNativeSessionAwareToolInfo(t *testing.T) {
	t.Parallel()
	t.Run("Should validate and activate the complete schema of a shortened MCP tool", func(t *testing.T) {
		t.Parallel()
		schema := json.RawMessage(
			`{"type":"object","properties":{"first":{"type":"object","properties":{"second":{"type":"object","properties":{"third":{"type":"object","properties":{"value":{"type":"number"}},"default":{"padding":"` + strings.Repeat(
				"p",
				1100,
			) + `"}}}}}}}}`,
		)
		source := toolspkg.SourceRef{Kind: toolspkg.SourceMCP, Owner: "echo", RawServerName: "echo"}
		exec := &sessionMCPExecutorStub{
			descriptors: []toolspkg.MCPToolDescriptor{{RawName: "echo", ReadOnly: true, InputSchema: schema}},
		}
		provider, err := toolspkg.NewMCPProvider(
			toolspkg.MCPSourceListerFunc(func(context.Context) ([]toolspkg.SourceRef, error) {
				return []toolspkg.SourceRef{source}, nil
			}),
			exec,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		limit := 1000
		inputs := nativeApproveAllPolicyInputs()
		inputs.ExternalDefault = toolspkg.ExternalDefaultEnabled
		registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
			SchemaMaxBytes: func() int { return limit },
			Sessions:       nativeTestSessionManager("ws-1"),
			Workspaces:     nativeTestWorkspaceService(t),
		}, toolspkg.NewStaticPolicyInputResolver(inputs), nil, toolspkg.WithProviders(provider))
		scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1"}
		const id = toolspkg.ToolID("mcp__echo__echo")
		for _, form := range []string{"short", "full"} {
			ctx, ids := toolspkg.WithCatalogDiscovery(t.Context())
			result, err := registry.Call(
				ctx,
				scope,
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDToolInfo,
					Input:  json.RawMessage(`{"tool_id":"mcp__echo__echo"}`),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			var payload struct {
				Tool toolspkg.ToolView `json:"tool"`
				Form string            `json:"listed_schema"`
			}
			if err := json.Unmarshal(result.Structured, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Form != form || !payload.Tool.Availability.Executable || !payload.Tool.Decision.Callable ||
				!slices.Contains(
					ids(),
					id,
				) || !strings.Contains(string(payload.Tool.Descriptor.InputSchema), `"value":{"type":"number"}`) {
				t.Fatalf("tool_info returned %s with activations %v", result.Structured, ids())
			}
			_, err = registry.Call(
				t.Context(),
				scope,
				toolspkg.CallRequest{
					ToolID: id,
					Input:  json.RawMessage(`{"first":{"second":{"third":{"value":"x"}}}}`),
				},
			)
			if !errors.Is(err, toolspkg.ErrToolInvalidInput) {
				t.Fatalf("invalid nested number was not refused: %v", err)
			}
			limit = 0
		}
	})
	registry, _, _ := newSessionScopeRegistry(t)

	withoutSession, err := registry.DiagnosticGet(
		t.Context(), toolspkg.Scope{WorkspaceID: "ws-1"}, toolspkg.ToolIDMonitorList,
	)
	if err != nil {
		t.Fatal(err)
	}
	if withoutSession.Availability.Executable || withoutSession.Decision.Callable ||
		!slices.Contains(withoutSession.Decision.ReasonCodes, toolspkg.ReasonSessionRequired) {
		t.Fatalf("sessionless diagnostic = %#v, want unavailable with session_required", withoutSession)
	}

	withSession, err := registry.DiagnosticGet(
		t.Context(),
		toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1"},
		toolspkg.ToolIDMonitorList,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !withSession.Availability.Executable || !withSession.Decision.Callable {
		t.Fatalf("session diagnostic = %#v, want available and callable", withSession)
	}
}
func TestSessionLabelGrants(t *testing.T) {
	t.Parallel()
	t.Run("Should deny catalog and assignment tools when the source is disabled", func(t *testing.T) {
		t.Parallel()
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Sessions: nativeTestSessionManager("ws-1"), Workspaces: nativeTestWorkspaceService(t),
		}, toolsDisabledPolicyInputs())
		scope := toolspkg.Scope{SessionID: "sess-1", WorkspaceID: "ws-1"}
		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionLabelCatalog, toolspkg.ToolIDSessionLabelManage, toolspkg.ToolIDSessionLabelsGet, toolspkg.ToolIDSessionLabelsUpdate} {
			view, err := registry.DiagnosticGet(t.Context(), scope, id)
			if err != nil || view.Decision.Callable ||
				!slices.Contains(view.Decision.ReasonCodes, toolspkg.ReasonSourceDisabled) {
				t.Fatalf("%s decision %+v %v", id, view.Decision, err)
			}
		}
	})
}
