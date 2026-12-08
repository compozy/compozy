package acp

import (
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// TestHandleInboundAuthStatusUpdateNotificationIgnored pins the routing fix for
// compozy/compozy#2173. auth/status_update is a JSON-RPC notification (no id)
// pushed by the Claude Code ACP adapter; the daemon does not act on it yet but
// must accept it instead of returning method-not-found, which the SDK logs at
// ERROR level for every frame.
func TestHandleInboundAuthStatusUpdateNotificationIgnored(t *testing.T) {
	t.Parallel()

	proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
	params := json.RawMessage(`{"authMode":"native_cli","status":"updated"}`)

	result, reqErr := proc.handleInbound(t.Context(), authStatusUpdateMethod, params)
	if reqErr != nil {
		t.Fatalf("handleInbound(%s) error = %v, want nil for a notification", authStatusUpdateMethod, reqErr)
	}
	if result != nil {
		t.Fatalf("handleInbound(%s) result = %#v, want nil", authStatusUpdateMethod, result)
	}
}

// TestHandleInboundUnknownRequestStillMethodNotFound is the release side of the
// notification rule: an unknown method that carries an id is a real request and
// must keep receiving the JSON-RPC -32601 method-not-found error.
func TestHandleInboundUnknownRequestStillMethodNotFound(t *testing.T) {
	t.Parallel()

	proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)

	_, reqErr := proc.handleInbound(t.Context(), "acp/test_unknown_request", json.RawMessage(`{}`))
	if reqErr == nil {
		t.Fatal("handleInbound(unknown request) error = nil, want method-not-found RequestError")
	}
	if reqErr.Code != -32601 {
		t.Fatalf("unknown request code = %d, want -32601", reqErr.Code)
	}
}

// TestAuthStatusUpdateNotificationFrameDoesNotLogError drives the real SDK
// connection over in-memory pipes with the exact frame shape from
// compozy/compozy#2173 and asserts the SDK dispatch loop no longer emits the
// "failed to handle notification" ERROR line. The ignored notification is
// recorded at debug level through the process logger. Both log sinks use the
// package's mutex-protected lockedBuffer because the SDK and handler write
// from worker goroutines while the test polls.
func TestAuthStatusUpdateNotificationFrameDoesNotLogError(t *testing.T) {
	t.Parallel()

	proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)

	var appLogs lockedBuffer
	proc.logger = slog.New(slog.NewTextHandler(&appLogs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	var sdkLogs lockedBuffer
	sdkLogger := slog.New(slog.NewTextHandler(&sdkLogs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	// The SDK reads agent frames from agentReader; the test acts as the agent
	// and writes frames to agentWriter. SDK writes (responses) go to io.Discard.
	agentReader, agentWriter := io.Pipe()
	conn := acpsdk.NewConnectionWithOptions(
		proc.handleInbound,
		io.Discard,
		agentReader,
		acpsdk.ConnectionOptions{
			NotificationQueueOverflow: acpsdk.NotificationQueueOverflowBlock,
		},
	)
	conn.SetLogger(sdkLogger)
	t.Cleanup(func() { _ = agentWriter.Close() })

	frame := `{"jsonrpc":"2.0","method":"auth/status_update","params":{"authMode":"native_cli"}}` + "\n"
	if _, err := agentWriter.Write([]byte(frame)); err != nil {
		t.Fatalf("write notification frame: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(appLogs.String(), "acp.inbound_notification_ignored") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if strings.Contains(sdkLogs.String(), "failed to handle notification") {
		t.Fatalf("SDK logged a notification handling ERROR:\n%s", sdkLogs.String())
	}
	if !strings.Contains(appLogs.String(), "acp.inbound_notification_ignored") {
		t.Fatalf("expected debug ignore record for %s; application log:\n%s", authStatusUpdateMethod, appLogs.String())
	}
}
