package acp

import (
	"encoding/json"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
)

// TestHandleInboundAuthStatusUpdateNotificationIgnored pins the routing fix for
// compozy/compozy#2173. auth/status_update is a JSON-RPC notification (no id)
// from the Claude Code ACP adapter. The daemon accepts it without changing the turn.
func TestHandleInboundAuthStatusUpdateNotificationIgnored(t *testing.T) {
	t.Parallel()

	proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
	for method, params := range map[string]string{
		authStatusUpdateMethod:  `{"authMode":"native_cli","status":"updated"}`,
		quotaStatusUpdateMethod: `{"pools":[{"id":"five_hour","status":"exhausted"}]}`,
	} {
		result, reqErr := proc.handleInbound(t.Context(), method, json.RawMessage(params))
		if reqErr != nil {
			t.Fatalf("handleInbound(%s) error = %v, want nil for a notification", method, reqErr)
		}
		if result != nil {
			t.Fatalf("handleInbound(%s) result = %#v, want nil", method, result)
		}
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
	conn := acpsdk.NewConnection(
		proc.handleInbound,
		io.Discard,
		agentReader,
		acpsdk.WithNotificationBackpressure(),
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

// Invariant: a notification that the daemon does not know leaves one debug record for its method, and
// each other record of the SDK keeps its level.
func TestConnectionLoggerRecordsAnUnknownNotificationOnce(t *testing.T) {
	t.Parallel()

	proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
	var logs lockedBuffer
	logger := newConnectionLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	var responses lockedBuffer
	agentReader, agentWriter := io.Pipe()
	conn := acpsdk.NewConnection(proc.handleInbound, &responses, agentReader, acpsdk.WithNotificationBackpressure())
	conn.SetLogger(logger)
	t.Cleanup(func() { _ = agentWriter.Close() })

	// The request comes last, so its answer proves that the connection handled both notifications.
	frames := `{"jsonrpc":"2.0","method":"future/status_update","params":{}}` + "\n" +
		`{"jsonrpc":"2.0","method":"future/status_update","params":{}}` + "\n" +
		`{"jsonrpc":"2.0","id":7,"method":"future/request","params":{}}` + "\n"
	if _, err := agentWriter.Write([]byte(frames)); err != nil {
		t.Fatalf("write frames: %v", err)
	}
	testutil.Eventually(t, "an answer to the unknown request", 10*time.Second, func() bool {
		return strings.Contains(responses.String(), `"code":-32601`)
	})

	output := logs.String()
	if strings.Contains(output, "level=ERROR") || strings.Count(output, inboundNotificationIgnoredLog) != 1 {
		t.Fatalf("connection log = %s, want one debug record for the unknown notification", output)
	}
	logger.Error("failed to send request", "method", "session/prompt", "err", io.ErrClosedPipe)
	if !strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("connection log = %s, want the unrelated error", logs.String())
	}
}

// Invariant: a line that is not a message never reaches the log in full.
func TestConnectionLoggerBoundsAnUnreadableLine(t *testing.T) {
	t.Parallel()

	var logs lockedBuffer
	logger := newConnectionLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	line := "npm warn " + strings.Repeat("x ", 4<<10) + "end-of-line"
	logger.Error("failed to parse incoming message", "err", "invalid character", "raw", line)

	output := logs.String()
	if strings.Contains(output, "end-of-line") || !strings.Contains(output, "npm warn") ||
		!strings.Contains(output, "raw_bytes="+strconv.Itoa(len(line))) {
		t.Fatalf("connection log = %s, want the size and the start of the line", output)
	}
}

func TestSDKLoggerProtectsSessionCredentials(t *testing.T) {
	t.Parallel()

	const secret = "test-session-token"
	proc := &AgentProcess{}
	if err := proc.setSessionMCPServers([]acpsdk.McpServer{{Http: &acpsdk.McpServerHttpInline{
		Headers: []acpsdk.HttpHeader{{Name: "Authorization", Value: "Bearer " + secret}},
	}}}, nil); err != nil {
		t.Fatal(err)
	}
	var logs lockedBuffer
	logger := newSDKLogger(proc, newConnectionLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	logger.Error("failed to parse incoming message", "err", "invalid "+secret, "raw", "unexpected "+secret, "len", 4096)
	output := logs.String()
	if strings.Contains(output, secret) || !strings.Contains(output, "unexpected") ||
		!strings.Contains(output, "raw_bytes=4096") {
		t.Fatalf("the SDK log must preserve the original size and remove the credential: %s", output)
	}
}
