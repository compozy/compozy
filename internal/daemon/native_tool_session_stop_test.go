package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestNativeSessionStopLegacyPayloadKeepsTerminalState(t *testing.T) {
	// Invariant: the legacy stop response reports the target's own terminal
	// state, so an orphaned residual row is not reported as "stopped".
	// Owner: native session stop contract; canonical suite: native tool session stop.
	const (
		workspaceID = "ws-native"
		callerID    = "sess-caller"
		targetID    = "sess-target"
	)
	for _, testCase := range []struct {
		name      string
		state     session.State
		wantState string
	}{
		{name: "Should report a stopped session as stopped", state: session.StateStopped, wantState: "stopped"},
		{name: "Should report an orphaned session as orphaned", state: session.StateOrphaned, wantState: "orphaned"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			manager := &nativeOrchestrationSessionManager{
				StubSessionManager: *nativeTestSessionManager(workspaceID),
			}
			manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				switch id {
				case callerID:
					return &session.Info{
						ID: callerID, ProfileID: store.DefaultProfileID, AgentName: "creator",
						WorkspaceID: workspaceID, State: session.StateActive,
					}, nil
				case targetID:
					return &session.Info{
						ID: targetID, ProfileID: store.DefaultProfileID, AgentName: "worker",
						WorkspaceID: workspaceID, State: testCase.state,
					}, nil
				default:
					return nil, session.ErrSessionNotFound
				}
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
			}, nativeApproveAllPolicyInputs())
			scope := toolspkg.Scope{
				WorkspaceID: workspaceID, SessionID: callerID, AgentName: "creator",
				ProfileID: store.DefaultProfileID,
			}

			result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionStop,
				Input:  json.RawMessage(`{"session_id":"` + targetID + `"}`),
			})
			if err != nil {
				t.Fatalf("Registry.Call(session_stop) error = %v", err)
			}
			if !strings.Contains(string(result.Structured), `"state":"`+testCase.wantState+`"`) {
				t.Fatalf("session_stop result = %s, want state %q", result.Structured, testCase.wantState)
			}
			if !strings.Contains(string(result.Structured), `"outcome":"already-stopped"`) {
				t.Fatalf("session_stop result = %s, want the already-stopped outcome", result.Structured)
			}
		})
	}
}
