package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/remoteproto"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	testPromptSender      = "cmp:source/sess-agent"
	testPromptMessageID   = "msg-answer"
	testPromptRetryKey    = "idem-answer"
	testPromptTarget      = "target"
	testPromptCaller      = "sess-agent"
	testPromptComputer    = "Studio"
	testPromptAnswer      = "answer"
	testPromptAccepted    = "accepted"
	testPromptFromSession = "--from-session"
)

func TestSessionPromptComputerOrigin(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"human", "toon"} {
		t.Run("Should show the retry and target IDs in "+format, func(t *testing.T) {
			t.Parallel()
			deps := newWorkspaceTestDeps(t, &stubClient{
				getSessionFn: func(context.Context, string) (SessionRecord, error) {
					return agentCommandSessionRecord(), nil
				},
				invokeToolFn: func(context.Context, string, ToolInvokeRequest) (ToolInvokeResponseRecord, error) {
					return computerPromptResponse(t, testPromptMessageID, testPromptRetryKey), nil
				},
			})
			deps.getenv = agentCommandEnv
			args := computerPromptArgs(
				format,
				"--message-id",
				testPromptMessageID,
				"--idempotency-key",
				testPromptRetryKey,
			)
			out, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{testPromptMessageID, testPromptRetryKey} {
				if !strings.Contains(out, id) || !strings.Contains(out, remoteproto.RemoteID(testPromptSender, id)) {
					t.Fatalf("missing retry or target identity for %q in %s", id, out)
				}
			}
		})
	}
	t.Run("Should emit one JSONL receipt with the generated identity", testComputerPromptReceipt)
	t.Run("Should return a tool refusal without a second submission", testComputerPromptRefusal)

	for _, tc := range []struct {
		name string
		args []string
		mode string
	}{
		{name: "Should send as the shell session by default", args: []string{"--provider", "codex", "--model", "model-1"}},
		{
			name: "Should keep the caller on a queued reply",
			args: []string{testPromptFromSession, "auto", "--queue"}, mode: "queue",
		},
		{name: "Should steer through the same tool", args: []string{"--steer"}, mode: "steer"},
		{
			name: "Should submit an interrupt as the caller",
			args: []string{testPromptFromSession, testPromptCaller, "--interrupt"}, mode: "interrupt",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testComputerPromptMode(t, tc.mode, tc.args)
		})
	}

	for _, sender := range []string{"none", "another-session"} {
		t.Run("Should refuse the sender "+sender+" before routing", func(t *testing.T) {
			t.Parallel()
			deps := newWorkspaceTestDeps(t, &stubClient{})
			deps.getenv = agentCommandEnv
			_, _, err := executeRootCommand(t, deps, computerPromptArgs("json", testPromptFromSession, sender)...)
			assertErrorContains(t, err, "--from-session auto")
		})
	}
}

func computerPromptArgs(format string, flags ...string) []string {
	args := []string{
		"session",
		"prompt",
		testPromptTarget,
		testPromptAnswer,
		"--computer",
		testPromptComputer,
		"-o",
		format,
	}
	return append(args, flags...)
}

func testComputerPromptMode(t *testing.T, mode string, argsForMode []string) {
	t.Helper()
	var calls int
	daemon := &daemonClient{
		target: LocalClientTarget("/tmp/compozy.sock"),
		httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			assertComputerPromptRequest(t, r, mode)
			result := computerPromptResponse(t, testPromptMessageID, testPromptRetryKey)
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			return newHTTPResponse(http.StatusOK, string(data)), nil
		})},
	}
	deps := newWorkspaceTestDeps(t, &stubClient{
		getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
			if id != testPromptCaller {
				t.Fatalf("local session lookup = %q", id)
			}
			return agentCommandSessionRecord(), nil
		},
		invokeToolFn: daemon.InvokeTool,
	})
	deps.getenv = agentCommandEnv
	args := computerPromptArgs("json",
		"--message-id", testPromptMessageID, "--idempotency-key", testPromptRetryKey, "--expected-turn", "turn-1",
		"--in-reply-to", "msg-question", "--supersede", "--attachment", "brief.md")
	out, stderr, err := executeRootCommand(t, deps, append(args, argsForMode...)...)
	if err != nil || stderr != "" || calls != 1 {
		t.Fatalf("prompt = %q, %q, %v, calls = %d", out, stderr, err, calls)
	}
	var record SessionPromptRecord
	decodeJSONOutput(t, out, &record)
	if record.Prompt.Status != testPromptAccepted || record.Prompt.MessageID != testPromptMessageID ||
		record.Prompt.IdempotencyKey != testPromptRetryKey ||
		record.TargetMessageID != remoteproto.RemoteID(testPromptSender, record.Prompt.MessageID) ||
		record.TargetIdempotencyKey != remoteproto.RemoteID(testPromptSender, record.Prompt.IdempotencyKey) {
		t.Fatalf("prompt result = %+v", record)
	}
}

func assertComputerPromptRequest(t *testing.T, r *http.Request, mode string) {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.Path != "/api/tools/compozy__session_prompt/invoke" ||
		r.Header.Get(agentidentity.HeaderSessionID) != testPromptCaller ||
		r.Header.Get(agentidentity.HeaderAgent) != "coder" ||
		r.Header.Get(agentidentity.HeaderShellSession) != testPromptCaller {
		t.Fatalf("invoke = %s %s, headers %v", r.Method, r.URL, r.Header)
	}
	var request ToolInvokeRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Fatal(err)
	}
	if request.SessionID != testPromptCaller || request.AgentName != "coder" ||
		request.RemoteCaller != nil {
		t.Fatalf("tool scope = %+v", request)
	}
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"computer": testPromptComputer, "session_id": testPromptTarget, "message": testPromptAnswer,
		"message_id": testPromptMessageID, "idempotency_key": testPromptRetryKey,
		"expected_turn_id": "turn-1", "in_reply_to": "msg-question", "supersede": true,
		"attachments": []any{"brief.md"},
	}
	if mode != "" {
		want["mode"] = mode
	} else {
		want["runtime"] = map[string]any{"provider": "codex", "model": "model-1"}
	}
	if !reflect.DeepEqual(input, want) {
		t.Fatalf("tool input = %#v, want %#v", input, want)
	}
}

func computerPromptResponse(t *testing.T, id, key string) ToolInvokeResponseRecord {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"prompt": SessionPromptResultRecord{
			Status:          testPromptAccepted,
			TargetSessionID: testPromptTarget,
			MessageID:       remoteproto.RemoteID(testPromptSender, id),
			IdempotencyKey:  remoteproto.RemoteID(testPromptSender, key),
		},
		"retry": map[string]string{"message_id": id, "idempotency_key": key},
	})
	if err != nil {
		t.Fatal(err)
	}
	return ToolInvokeResponseRecord{
		ToolID: toolspkg.ToolIDSessionPrompt,
		Result: toolspkg.ToolResult{Structured: data},
	}
}

func testComputerPromptReceipt(t *testing.T) {
	t.Parallel()
	var received computerPromptInput
	deps := newWorkspaceTestDeps(t, &stubClient{
		getSessionFn: func(context.Context, string) (SessionRecord, error) {
			return agentCommandSessionRecord(), nil
		},
		invokeToolFn: func(_ context.Context, _ string, request ToolInvokeRequest) (ToolInvokeResponseRecord, error) {
			if err := json.Unmarshal(request.Input, &received); err != nil {
				t.Fatal(err)
			}
			return computerPromptResponse(t, received.MessageID, received.IdempotencyKey), nil
		},
	})
	deps.getenv = agentCommandEnv
	out, stderr, err := executeRootCommand(t, deps, computerPromptArgs("jsonl")...)
	if err != nil || stderr != "" || strings.Count(out, "\n") != 1 {
		t.Fatalf("JSONL prompt = %q, %q, %v", out, stderr, err)
	}
	var record SessionPromptRecord
	decodeJSONOutput(t, out, &record)
	if received.MessageID == "" || received.IdempotencyKey == "" ||
		record.Prompt.MessageID != received.MessageID || record.Prompt.IdempotencyKey != received.IdempotencyKey ||
		record.TargetMessageID != remoteproto.RemoteID(testPromptSender, received.MessageID) ||
		record.TargetIdempotencyKey != remoteproto.RemoteID(testPromptSender, received.IdempotencyKey) {
		t.Fatalf("prompt = %+v, receipt = %+v", received, record)
	}
}

func testComputerPromptRefusal(t *testing.T) {
	t.Parallel()
	refused := errors.New("forward denied")
	var calls int
	deps := newWorkspaceTestDeps(t, &stubClient{
		getSessionFn: func(context.Context, string) (SessionRecord, error) {
			return agentCommandSessionRecord(), nil
		},
		invokeToolFn: func(context.Context, string, ToolInvokeRequest) (ToolInvokeResponseRecord, error) {
			calls++
			return ToolInvokeResponseRecord{}, refused
		},
		sendSessionPromptFn: func(context.Context, string, SessionPromptRequest) (SessionPromptRecord, error) {
			t.Fatal("unexpected operator submission")
			return SessionPromptRecord{}, nil
		},
	})
	deps.getenv = agentCommandEnv
	out, _, err := executeRootCommand(t, deps, "session", "prompt", testPromptTarget, "hi", "--computer", "local")
	if !errors.Is(err, refused) || calls != 1 || out != "" {
		t.Fatalf("prompt = %q, %v, calls = %d", out, err, calls)
	}
}
