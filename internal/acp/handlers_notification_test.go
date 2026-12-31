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
	"github.com/compozy/compozy/internal/redact"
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
	withBearer := func(t *testing.T) *AgentProcess {
		t.Helper()
		proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
		if err := proc.setSessionMCPServers([]acpsdk.McpServer{{Http: &acpsdk.McpServerHttpInline{
			Headers: []acpsdk.HttpHeader{{Name: "Authorization", Value: "Bearer " + secret}},
		}}}, nil); err != nil {
			t.Fatal(err)
		}
		return proc
	}

	t.Run("Should protect session credentials", func(t *testing.T) {
		t.Parallel()
		proc := withBearer(t)
		var logs lockedBuffer
		logger := newSDKLogger(proc, newConnectionLogger(slog.New(slog.NewTextHandler(&logs, nil))))
		logger.Error(
			"failed to parse incoming message",
			"err",
			"invalid "+secret,
			"raw",
			"unexpected "+secret,
			"len",
			4096,
		)
		output := logs.String()
		if strings.Contains(output, secret) || !strings.Contains(output, "unexpected") ||
			!strings.Contains(output, "raw_bytes=4096") {
			t.Fatal("the SDK log must preserve the original size and remove the credential")
		}
	})

	for _, tc := range []struct {
		name    string
		padding int
		want    string
	}{
		{
			name:    "Should redact the complete token at the SDK byte limit",
			padding: 1024 - len(secret),
			want:    strings.Repeat("x", 1024-len(secret)) + redact.Marker,
		},
		{
			name:    "Should hide the method when the SDK cuts the last token byte",
			padding: 1025 - len(secret),
			want:    redact.Marker,
		},
		{
			name:    "Should hide the method when the SDK retains only the first token byte",
			padding: 1023,
			want:    redact.Marker,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proc := withBearer(t)
			var logs lockedBuffer
			sink := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			reader, writer := io.Pipe()
			conn := acpsdk.NewConnection(proc.handleInbound, io.Discard, reader, acpsdk.WithNotificationBackpressure())
			conn.SetLogger(newSDKLogger(proc, newConnectionLogger(sink)))
			t.Cleanup(func() {
				if err := writer.Close(); err != nil {
					t.Errorf("close the SDK notification pipe: %v", err)
				}
			})

			method := strings.Repeat("x", tc.padding) + secret
			frame := `{"jsonrpc":"2.0","method":"` + method + `","params":{}}` + "\n"
			if _, err := io.WriteString(writer, frame); err != nil {
				t.Fatalf("write the SDK notification: %v", err)
			}
			testutil.Eventually(t, "the ignored notification log", 3*time.Second, func() bool {
				return strings.Contains(logs.String(), inboundNotificationIgnoredLog)
			})
			if !strings.Contains(logs.String(), `"method":"`+tc.want+`"`) {
				t.Fatal("the SDK logged an unexpected method or part of a credential")
			}
		})
	}

	t.Run("Should suppress escaped credentials without hiding short diagnostic text", func(t *testing.T) {
		t.Parallel()
		var logs lockedBuffer
		logger := newSDKLogger(withBearer(t), newConnectionLogger(slog.New(slog.NewJSONHandler(&logs, nil))))
		logger.Error("failed to parse incoming message",
			"raw", `test-session-to\u006ben`, "err", `test-session-to\x6ben`, "id", "test-session-to%6ben",
			"len", 32, "detail", "small frame... (2048 bytes)")
		output := logs.String()
		if strings.Contains(output, "test-session-to") || strings.Count(output, redact.Marker) != 3 ||
			!strings.Contains(output, "small frame... (2048 bytes)") {
			t.Fatal("the SDK must hide escaped credentials and keep the unrelated diagnostic")
		}
	})

	t.Run(
		"Should redact provider route secrets in unknown notification methods without MCP servers",
		func(t *testing.T) {
			t.Parallel()
			const routeSecret = "provider-route-ephemeral-secret"
			proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
			proc.setProviderRouteSecrets([]string{routeSecret})

			var logs lockedBuffer
			sink := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			reader, writer := io.Pipe()
			conn := acpsdk.NewConnection(proc.handleInbound, io.Discard, reader, acpsdk.WithNotificationBackpressure())
			conn.SetLogger(newSDKLogger(proc, newConnectionLogger(sink)))
			t.Cleanup(func() {
				if err := writer.Close(); err != nil {
					t.Errorf("close the SDK notification pipe: %v", err)
				}
			})

			truncatedMethod := strings.Repeat("x", 1025-len(routeSecret)) + routeSecret
			frames := `{"jsonrpc":"2.0","method":"provider/echo/` + routeSecret + `","params":{}}` + "\n" +
				`{"jsonrpc":"2.0","method":"` + truncatedMethod + `","params":{}}` + "\n" +
				`{"jsonrpc":"2.0","method":"provider/escaped/provider-route-ephemeral-secr%65t","params":{}}` + "\n" +
				`{"jsonrpc":"2.0","method":"provider/sentinel","params":{}}` + "\n"
			if _, err := io.WriteString(writer, frames); err != nil {
				t.Fatalf("write provider route notification frames: %v", err)
			}
			testutil.Eventually(t, "the ignored provider route notifications", 3*time.Second, func() bool {
				output := logs.String()
				return strings.Contains(output, `"method":"provider/echo/[redacted]"`) &&
					strings.Contains(output, `"method":"`+redact.Marker+`"`) &&
					strings.Contains(output, `"method":"provider/sentinel"`)
			})
			output := logs.String()
			if strings.Contains(output, routeSecret) || strings.Contains(output, "provider-route-ephemeral-secr") {
				t.Fatalf("provider route secret leaked into SDK notification log: %s", output)
			}
		},
	)
}
