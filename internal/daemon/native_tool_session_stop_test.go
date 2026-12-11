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
				StubSessionManager: *nativeTestSessionManager("ws-native"),
			}
			manager.StatusFn = func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder",
					WorkspaceID: "ws-native", State: testCase.state,
				}, nil
			}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				Sessions: manager, Workspaces: nativeTestWorkspaceService(t),
			}, nativeApproveAllPolicyInputs())
			scope := toolspkg.Scope{WorkspaceID: "ws-native", SessionID: "sess-caller", AgentName: "coder"}

			result, err := registry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionStop, Input: json.RawMessage(`{"session_id":"sess-target"}`),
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
