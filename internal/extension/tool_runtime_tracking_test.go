package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestManagerCallToolTracksInvocationForExactCallLifetime(t *testing.T) {
	t.Parallel()

	rpcFailure := errors.New("extension failed")
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"Should track a successful RPC until it returns", nil},
		{"Should track a failed RPC until it returns", rpcFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			process := newFakeProcess(123)
			tracker := &extensionToolCallTrackerStub{}
			manager := NewManager(nil, WithExtensionToolCallTracker(tracker))
			manager.extensions["question-tool"] = &managedExtension{
				info: ExtensionInfo{Capabilities: CapabilitiesConfig{
					Provides: []string{extensionprotocol.CapabilityToolProvider},
				}},
				process: process,
				active:  true,
				initialize: &subprocess.InitializeResponse{
					ImplementedMethods: []string{string(extensionprotocol.ExtensionServiceMethodToolsCall)},
				},
			}

			var progressActive bool
			ctx := toolspkg.WithHostedWaitProgress(t.Context(), func() func() {
				progressActive = true
				return func() { progressActive = false }
			})
			process.callFn = func(_ context.Context, method string, params any, result any) error {
				if !progressActive {
					t.Fatal("hosted progress is inactive during the extension RPC")
				}
				if method != string(extensionprotocol.ExtensionServiceMethodToolsCall) {
					t.Fatalf("process method = %q, want tools/call", method)
				}
				request, ok := params.(toolspkg.ExtensionToolCallRequest)
				if !ok {
					t.Fatalf("process params = %T, want ExtensionToolCallRequest", params)
				}
				if request.SessionID != "sess-1" || request.InvocationID != "inv-1" {
					t.Fatalf("tracked tool request = %#v", request)
				}
				if tc.err != nil {
					return tc.err
				}
				response := result.(*toolspkg.ExtensionToolCallResponse)
				response.Result = toolspkg.ToolResult{Content: []toolspkg.ToolContent{{Type: "text", Text: "done"}}}
				return nil
			}

			result, err := manager.CallTool(ctx, "question-tool", toolspkg.ExtensionToolCallRequest{
				ToolID:    toolspkg.ToolID("ext__question_tool__ask"),
				Handler:   "ask",
				SessionID: "sess-1",
				Input:     json.RawMessage(`{}`),
			})
			if !errors.Is(err, tc.err) {
				t.Fatalf("CallTool() error = %v, want %v", err, tc.err)
			}
			if tc.err == nil && (len(result.Content) != 1 || result.Content[0].Text != "done") {
				t.Fatalf("CallTool() result = %#v, want done", result)
			}
			if tracker.finished != 1 {
				t.Fatalf("tracker cleanup count = %d, want 1", tracker.finished)
			}
			if progressActive {
				t.Fatal("hosted progress continued after the extension RPC")
			}
		})
	}
}

type extensionToolCallTrackerStub struct {
	finished int
}

func (s *extensionToolCallTrackerStub) BeginExtensionToolCall(
	ctx context.Context,
	key InstanceKey,
	req toolspkg.ExtensionToolCallRequest,
) (string, func(), error) {
	if ctx == nil || ctx.Err() != nil {
		return "", nil, errors.New("unexpected tracking context")
	}
	if key.Name != "question-tool" || req.SessionID != "sess-1" {
		return "", nil, errors.New("unexpected tracking scope")
	}
	return "inv-1", func() { s.finished++ }, nil
}
