package extensionpkg

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestExtensionDispatchFailure(t *testing.T) {
	t.Parallel()
	for _, code := range []toolspkg.ErrorCode{toolspkg.ErrorCodeTimedOut, toolspkg.ErrorCodeCanceled} {
		rpc := subprocess.NewRPCError(
			-32010,
			"Tool failed",
			map[string]any{"code": code, "message": "No upstream response."},
		)
		failure := extensionDispatchFailure("ext__mail__send", rpc)
		typed, ok := errors.AsType[*toolspkg.ToolError](failure)
		if !ok || failure != typed || typed.Code != code || !errors.Is(typed, rpc) {
			t.Fatalf("expected an ambiguous %s reply, got %T: %v", code, failure, failure)
		}
	}
}

func TestExtensionToolCallErrorShouldRestoreStructuredOperatorFailure(t *testing.T) {
	t.Parallel()

	t.Run("Should restore a trusted tool error envelope from RPC data", func(t *testing.T) {
		t.Parallel()

		toolID := toolspkg.ToolID("ext__spec_cycle__import_tasks")
		remote := toolspkg.NewOperatorToolError(
			toolspkg.ErrorCodeInvalidInput,
			toolID,
			"No task set matched .compozy/tasks/launch/task_*.md.",
			toolspkg.ErrToolInvalidInput,
			"No task set matched .compozy/tasks/launch/task_*.md.",
			"Create the matching task set, then retry the run.",
			toolspkg.ReasonDependencyMissing,
		)
		data, err := json.Marshal(remote)
		if err != nil {
			t.Fatalf("Marshal(remote tool error) error = %v", err)
		}
		rpcErr := subprocess.NewRPCError(-32010, remote.Message, nil)
		rpcErr.Data = data

		restored := extensionToolCallError(toolID, rpcErr)

		toolErr, toolErrMatched := errors.AsType[*toolspkg.ToolError](restored)
		if !toolErrMatched {
			t.Fatalf("extensionToolCallError() type = %T, want *tools.ToolError", restored)
		}
		if toolErr.Code != toolspkg.ErrorCodeInvalidInput || toolErr.ToolID != toolID ||
			toolErr.PublicMessage != remote.Message || toolErr.Operator == nil || toolErr.Operator.Cause != remote.Operator.Cause ||
			toolErr.Operator.Recovery != remote.Operator.Recovery {
			t.Fatalf("extensionToolCallError() = %#v, want restored operator failure", toolErr)
		}
		if !errors.Is(restored, rpcErr) {
			t.Fatal("extensionToolCallError() did not preserve the RPC cause")
		}
	})

	t.Run("Should keep an RPC error generic when structured data is malformed", func(t *testing.T) {
		t.Parallel()

		rpcErr := subprocess.NewRPCError(-32010, "tool failed", nil)
		rpcErr.Data = json.RawMessage(`{"code":"not_a_tool_error","message":"unsafe"}`)

		if got := extensionToolCallError("ext__spec_cycle__import_tasks", rpcErr); got != rpcErr {
			t.Fatalf("extensionToolCallError(malformed) = %T %v, want original RPC error", got, got)
		}
	})
}

func TestExtensionToolCallErrorMapsStandardRPCErrorsToDeterministicToolCodes(t *testing.T) {
	t.Parallel()

	t.Run("Should map JSON-RPC invalid params to tool_invalid_input", func(t *testing.T) {
		t.Parallel()

		// open-design reports a missing artifact as a standard JSON-RPC -32602 with the
		// concrete reason only in data.error (sdk/go NewInvalidParamsError shape).
		rpcErr := subprocess.NewRPCError(-32602, "Invalid params", map[string]any{
			"error": "open-design: read artifact \"docs/design/example/index.html\": no such file",
		})

		restored := extensionToolCallError("ext__open_design__lint_artifact", rpcErr)

		toolErr, ok := errors.AsType[*toolspkg.ToolError](restored)
		if !ok {
			t.Fatalf("extensionToolCallError(-32602) type = %T, want *tools.ToolError", restored)
		}
		if toolErr.Code != toolspkg.ErrorCodeInvalidInput {
			t.Fatalf("Code = %q, want %q", toolErr.Code, toolspkg.ErrorCodeInvalidInput)
		}
		if toolErr.ToolID != "ext__open_design__lint_artifact" {
			t.Fatalf("ToolID = %q, want the calling tool", toolErr.ToolID)
		}
		if !strings.Contains(toolErr.Message, "no such file") || toolErr.PublicMessage != toolErr.Message {
			t.Fatalf("Message = %q, want the concrete data.error detail preserved", toolErr.Message)
		}
		if !errors.Is(restored, rpcErr) {
			t.Fatal("extensionToolCallError() did not preserve the RPC cause")
		}
		if !errors.Is(restored, toolspkg.ErrToolInvalidInput) {
			t.Fatal("extensionToolCallError() did not wrap ErrToolInvalidInput")
		}
	})

	t.Run("Should map JSON-RPC method not found to tool_not_found", func(t *testing.T) {
		t.Parallel()

		rpcErr := subprocess.NewRPCError(-32601, "Method not found", map[string]any{
			"method": "tools/call",
		})

		restored := extensionToolCallError("ext__missing__tool", rpcErr)

		toolErr, ok := errors.AsType[*toolspkg.ToolError](restored)
		if !ok {
			t.Fatalf("extensionToolCallError(-32601) type = %T, want *tools.ToolError", restored)
		}
		if toolErr.Code != toolspkg.ErrorCodeNotFound {
			t.Fatalf("Code = %q, want %q", toolErr.Code, toolspkg.ErrorCodeNotFound)
		}
		if !errors.Is(restored, toolspkg.ErrToolNotFound) {
			t.Fatal("extensionToolCallError() did not wrap ErrToolNotFound")
		}
	})

	t.Run("Should use data.message when data.error is absent", func(t *testing.T) {
		t.Parallel()

		rpcErr := subprocess.NewRPCError(-32602, "Invalid params", map[string]any{
			"message": "path escapes workspace",
		})

		restored := extensionToolCallError("ext__x__y", rpcErr)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](restored)
		if !ok {
			t.Fatalf("type = %T, want *tools.ToolError", restored)
		}
		if toolErr.Message != "path escapes workspace" {
			t.Fatalf("Message = %q, want data.message detail", toolErr.Message)
		}
	})

	t.Run("Should map standard codes for non-object JSON data", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name        string
			data        json.RawMessage
			wantMessage string
		}{
			{name: "Should preserve a bare string as the detail", data: json.RawMessage(`"file missing"`), wantMessage: "file missing"},
			{name: "Should fall back to the protocol message for an array payload", data: json.RawMessage(`["a","b"]`), wantMessage: "Invalid params"},
			{name: "Should fall back to the protocol message for a numeric payload", data: json.RawMessage(`42`), wantMessage: "Invalid params"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				rpcErr := subprocess.NewRPCError(-32602, "Invalid params", nil)
				rpcErr.Data = tc.data

				restored := extensionToolCallError("ext__open_design__lint_artifact", rpcErr)
				toolErr, ok := errors.AsType[*toolspkg.ToolError](restored)
				if !ok {
					t.Fatalf("data=%s type = %T, want *tools.ToolError", tc.data, restored)
				}
				if toolErr.Code != toolspkg.ErrorCodeInvalidInput {
					t.Fatalf("data=%s Code = %q, want %q", tc.data, toolErr.Code, toolspkg.ErrorCodeInvalidInput)
				}
				if !errors.Is(restored, rpcErr) || !errors.Is(restored, toolspkg.ErrToolInvalidInput) {
					t.Fatalf("data=%s cause chain lost rpc/sentinel", tc.data)
				}
				if toolErr.Message != tc.wantMessage {
					t.Fatalf("data=%s Message = %q, want %q", tc.data, toolErr.Message, tc.wantMessage)
				}
			})
		}
	})

	t.Run("Should map standard codes even without a data payload", func(t *testing.T) {
		t.Parallel()

		rpcErr := subprocess.NewRPCError(-32602, "Invalid params", nil)

		restored := extensionToolCallError("ext__open_design__lint_artifact", rpcErr)

		toolErr, ok := errors.AsType[*toolspkg.ToolError](restored)
		if !ok {
			t.Fatalf("extensionToolCallError(-32602, no data) type = %T, want *tools.ToolError", restored)
		}
		if toolErr.Code != toolspkg.ErrorCodeInvalidInput || toolErr.Message != "Invalid params" {
			t.Fatalf("mapped = %#v, want invalid_input with the protocol message", toolErr)
		}
	})

	t.Run("Should preserve the RPC cause and keep internal failures retryable", func(t *testing.T) {
		t.Parallel()

		rpcErr := subprocess.NewRPCError(-32603, "Internal error", map[string]any{
			"error": "workspace unavailable",
		})

		got := extensionToolCallError("ext__open_design__lint_artifact", rpcErr)
		cause, ok := errors.AsType[*subprocess.RPCError](got)
		detail, mapped := errors.AsType[*toolspkg.ToolError](got)
		if !ok || cause != rpcErr || !mapped || detail.Code != toolspkg.ErrorCodeBackendFailed ||
			!errors.Is(got, toolspkg.ErrToolBackendFailed) || detail.PublicMessage != "workspace unavailable" {
			t.Fatalf("extensionToolCallError(-32603) = %T %v, want retryable RPC failure with the reason", got, got)
		}
	})

	t.Run("Should keep data.error when data.message has the wrong type", func(t *testing.T) {
		t.Parallel()

		rpcErr := subprocess.NewRPCError(-32602, "Invalid params", nil)
		rpcErr.Data = json.RawMessage(`{"error":"specific reason","message":42}`)

		restored := extensionToolCallError("ext__x__y", rpcErr)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](restored)
		if !ok {
			t.Fatalf("type = %T, want *tools.ToolError", restored)
		}
		if toolErr.Message != "specific reason" {
			t.Fatalf("Message = %q, want the valid data.error despite mistyped data.message", toolErr.Message)
		}
	})

	t.Run("Should keep data.message when data.error has the wrong type", func(t *testing.T) {
		t.Parallel()

		rpcErr := subprocess.NewRPCError(-32602, "Invalid params", nil)
		rpcErr.Data = json.RawMessage(`{"error":{},"message":"specific reason"}`)

		restored := extensionToolCallError("ext__x__y", rpcErr)
		toolErr, ok := errors.AsType[*toolspkg.ToolError](restored)
		if !ok {
			t.Fatalf("type = %T, want *tools.ToolError", restored)
		}
		if toolErr.Message != "specific reason" {
			t.Fatalf("Message = %q, want the valid data.message despite mistyped data.error", toolErr.Message)
		}
	})
}

func TestExtensionToolCallErrorShouldRestoreDomainFailure(t *testing.T) {
	t.Parallel()
	t.Run("Should expose extension code and details with the standard error status", func(t *testing.T) {
		t.Parallel()
		id := toolspkg.ToolID("ext__swarm__add")
		err := subprocess.NewRPCError(-32010, "Tool failed", json.RawMessage(`{
			"code":"tool_conflict","domain_code":"limit_live_members",
			"message":"No free member slots.","details":{"limit":2,"live":1,"adding":1}
		}`))
		got, ok := errors.AsType[*toolspkg.ToolError](extensionToolCallError(id, err))
		if !ok || got.Code != "limit_live_members" || got.PublicMessage != "No free member slots." ||
			got.HTTPStatus != 409 || string(got.RemoteDetails["adding"]) != "1" {
			t.Fatalf("restored failure = %#v", got)
		}
	})
}
