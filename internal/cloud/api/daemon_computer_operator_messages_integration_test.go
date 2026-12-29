// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func reachMessage(target, key string) map[string]any {
	return map[string]any{
		"session_id":      target,
		"message":         "ok " + key,
		"message_id":      key,
		"idempotency_key": "retry-" + key,
	}
}

func TestDaemonComputerAgentMessage(t *testing.T) {
	t.Parallel()
	t.Run("Should record the signed sender and deliver its reply address to ACP (IT-001)", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveReads, false)
		holdReachTurn(t, b.controller, b.source)
		const key = "reach-first"
		reply := b.call(b.source, toolspkg.ToolIDSessionPrompt, reachMessage(b.target, key))
		reply.expect(t, http.StatusOK, "message_id")
		result := authJSON[contract.ToolInvokeResponse](t, reply)
		var sent contract.SendPromptResultResponse
		if err := json.Unmarshal(result.Result.Structured, &sent); err != nil {
			t.Fatal(err)
		}
		wantID := remoteproto.RemoteID("cmp:"+string(b.sourceID)+"/"+b.source, key)
		if sent.Prompt.MessageID != wantID || result.Meta == nil || result.Meta.ComputerID != b.computer {
			t.Fatalf("wrong delivery address or message ID: %s", reply.body)
		}
		record := reachPrompt(t, b.host, b.target, "ok "+key)
		name := readRemoteDaemonStatus(t, b.controller).Name
		agent := reachAgent(config.PermissionModeApproveAll)
		header := fmt.Sprintf(
			`[Message from session "Forwarding caller" (%s, agent %s) on computer %q via compozy__session_prompt — another agent, not the operator.`,
			b.source,
			agent,
			name,
		)
		address := fmt.Sprintf(`computer %q and session_id %q. Set in_reply_to to %q.`, b.sourceID, b.source, wantID)
		if name == "" || !strings.Contains(record.Prompt, header) || !strings.Contains(record.Prompt, address) {
			t.Fatalf("ACP prompt lacks the sender or reply address: %q", record.Prompt)
		}
		b.assertStoredSender("ok "+key, b.source, agent)
	})
}

func (b *reachBridge) assertStoredSender(message, sessionID, agent string) {
	b.t.Helper()
	origin := b.storedOrigin(message)
	if origin == nil || origin.Kind != acp.PromptOriginKindSession || origin.SessionID != sessionID ||
		origin.ComputerID != string(b.sourceID) || origin.AgentName != agent || origin.Hop != 1 {
		b.t.Fatalf("expected first-hop origin from %s for %q, got %+v", sessionID, message, origin)
	}
}

func (b *reachBridge) storedOrigin(message string) *contract.PromptOriginMeta {
	t := b.t
	t.Helper()
	history := b.host.uds(t, http.MethodGet, controllerSessions+"/"+b.target+"/history", nil)
	history.expect(t, http.StatusOK, message)
	for _, turn := range authJSON[contract.SessionHistoryResponse](t, history).History {
		for _, event := range turn.Events {
			if event.Type == acp.EventTypeUserMessage && bytes.Contains(event.Content, []byte(message)) {
				return event.Origin
			}
		}
	}
	t.Fatalf("no user message for %q in target history", message)
	return nil
}

func TestDaemonComputerAgentLevels(t *testing.T) {
	t.Parallel()
	t.Run("Should ask once per session at each middle level and enforce both extremes (IT-005)", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
		holdReachTurn(t, b.controller, b.source)
		b.call(b.source, toolspkg.ToolIDSessionList, nil).expect(t, http.StatusOK, b.target)
		for _, level := range []config.PermissionMode{
			config.PermissionModeApproveEdits, config.PermissionModeAuto, config.PermissionModeApproveReads,
		} {
			id := makeForwardingSource(t, b.controller, reachAgent(level))
			release := holdReachTurn(t, b.controller, id)
			before := b.arrivals.Load()
			finish := b.beginCall(id, toolspkg.ToolIDSessionList, nil, 12*time.Second)
			b.answerReach(id, before, "allow-session", nil)
			finish().expect(t, http.StatusOK, b.target)
			b.call(id, toolspkg.ToolIDSessionList, nil).expect(t, http.StatusOK, b.target)
			release()
			if b.arrivals.Load() != before+2 {
				t.Fatalf("%s did not send exactly two reads", level)
			}
		}
		denied := makeForwardingSource(t, b.controller, reachAgent(config.PermissionModeDenyAll))
		holdReachTurn(t, b.controller, denied)
		before := b.arrivals.Load()
		failure := b.call(denied, toolspkg.ToolIDSessionList, nil)
		failure.expect(t, http.StatusForbidden, "tool_forward_denied")
		if !bytes.Contains(failure.body, []byte("Deny all")) || b.arrivals.Load() != before ||
			len(reachStatus(t, b.controller, denied).PendingInteractions) != 0 {
			t.Fatalf("expected a level refusal on A: %s", failure.body)
		}
	})
	t.Run("Should ask again after the link changes during Allow once (IT-005)", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveReads, config.PermissionModeApproveAll, false)
		holdReachTurn(t, b.controller, b.source)
		before := b.arrivals.Load()
		first := b.beginCall(b.source, toolspkg.ToolIDSessionList, nil, 30*time.Second)
		b.answerReach(b.source, before, "allow-once", func() {
			b.setConnected(false)
			b.setConnected(true)
		})
		first().expect(t, http.StatusConflict, "computer_connection_changed")
		if got := b.arrivals.Load(); got != before {
			t.Fatalf("sent %d reads on the replaced link", got-before)
		}
		retry := b.beginCall(b.source, toolspkg.ToolIDSessionList, nil, 12*time.Second)
		b.answerReach(b.source, before, "allow-once", nil)
		retry().expect(t, http.StatusOK, b.target)
		if got := b.arrivals.Load(); got != before+1 {
			t.Fatalf("sent %d reads, want one after the second approval", got-before)
		}
	})
	t.Run("Should deliver a message from a Full access always-on main session (IT-005)", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
		const path = "/api/agent-instances"
		created := b.controller.uds(
			t,
			http.MethodPost,
			path,
			contract.AgentInstanceCreateRequest{Agent: reachAlwaysOn, Workspace: "@user"},
		)
		created.expect(t, http.StatusCreated, reachAlwaysOn)
		id := authJSON[contract.AgentInstanceResponse](t, created).Instance.MainSessionID
		if id == "" {
			t.Fatal("always-on instance has no main session")
		}
		testutil.Eventually(t, "always-on main session is active", 6*time.Second, func() bool {
			return reachStatus(t, b.controller, id).LifecycleState == session.StateActive
		})
		holdReachTurn(t, b.controller, id)
		b.call(id, toolspkg.ToolIDSessionPrompt, reachMessage(b.target, "always-on")).
			expect(t, http.StatusOK, "message_id")
		reachPrompt(t, b.host, b.target, "ok always-on")
		b.assertStoredSender("ok always-on", id, reachAlwaysOn)
	})
}

func reachStatus(t *testing.T, d daemonAccountFixture, id string) contract.SessionStatusResponse {
	t.Helper()
	reply := d.uds(t, http.MethodGet, controllerSessions+"/"+id+"/status", nil)
	reply.expect(t, http.StatusOK, id)
	return authJSON[contract.SessionStatusResponse](t, reply)
}

func (b *reachBridge) answerReach(id string, before int64, decision string, beforeAnswer func()) {
	t := b.t
	t.Helper()
	var question contract.PendingInteractionPayload
	testutil.Eventually(t, "one reach question on A", 6*time.Second, func() bool {
		pending := reachStatus(t, b.controller, id).PendingInteractions
		if len(pending) == 0 {
			return false
		}
		if len(pending) != 1 {
			t.Fatalf("pending questions: %+v", pending)
		}
		question = pending[0]
		return true
	})
	if b.arrivals.Load() != before || question.SessionID != id || question.Place["computer_id"] != string(b.computer) ||
		question.ToolID != toolspkg.ToolIDSessionList.String() || !slices.Contains(question.Decisions, decision) {
		t.Fatalf("unexpected reach question or premature delivery: %+v", question)
	}
	if beforeAnswer != nil {
		beforeAnswer()
	}
	b.controller.uds(t, http.MethodPost, "/api/workspaces/@user/sessions/"+id+"/approve", contract.ApproveSessionRequest{
		RequestID: question.ProviderRequestID, TurnID: question.TurnID, Decision: decision,
	}).
		expect(t, http.StatusOK, decision)
}

func TestDaemonComputerAgentCompatibility(t *testing.T) {
	t.Parallel()
	t.Run("Should read an old host but refuse a write before it reaches the host (IT-006)", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, true)
		holdReachTurn(t, b.controller, b.source)
		b.call(b.source, toolspkg.ToolIDSessionList, nil).expect(t, http.StatusOK, b.target)
		before := b.arrivals.Load()
		failure := b.call(b.source, toolspkg.ToolIDSessionPrompt, reachMessage(b.target, "old-host"))
		failure.expect(t, http.StatusConflict, "computer_update_required")
		name := readControllerComputer(t, b.controller, b.computer).Name
		if name == "" || !bytes.Contains(failure.body, []byte(name)) {
			t.Fatalf("missing computer name %q in update request: %s", name, failure.body)
		}
		if b.legacyProbes.Load() == 0 || before == 0 || b.arrivals.Load() != before {
			t.Fatalf("target invokes before and after refusal: %d and %d", before, b.arrivals.Load())
		}
	})
	t.Run("Should refuse outer destinations for a remote caller [UT-021]", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
		path := computerInvokePath(toolspkg.ToolIDSessionList)
		body := map[string]any{"remote_caller": b.reachCaller(), "input": map[string]string{"workspace": "@user"}}
		b.request(http.MethodPost, path, body).expect(t, http.StatusOK, b.target)
		requireOverride := func(field, location string, reply authReply) {
			t.Helper()
			if reply.StatusCode != http.StatusBadRequest ||
				authJSON[contract.ErrorPayload](t, reply).Code != "remote_caller_override_forbidden" {
				t.Fatalf("%s in %s: status %d, body %s", field, location, reply.StatusCode, reply.body)
			}
		}
		for _, field := range []string{"workspace", "workspace_id", "profile"} {
			body[field] = "outer"
			requireOverride(field, "body", b.request(http.MethodPost, path, body))
			delete(body, field)
			requireOverride(field, "query", b.request(http.MethodPost, path+"?"+field+"=outer", body))
		}
	})
	t.Run("Should accept the old envelope as an operator message (IT-006)", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
		// The legacy operator supplies its own destination and has no signed caller.
		input := reachMessage(b.target, "legacy-envelope")
		input["workspace"] = "@user"
		b.request(http.MethodPost, computerInvokePath(toolspkg.ToolIDSessionPrompt), map[string]any{
			"input": input,
		}).expect(t, http.StatusOK, "message_id")
		b.assertOperatorPrompt("ok legacy-envelope")
	})
}

func (b *reachBridge) reachCaller() remoteproto.RemoteCaller {
	t := b.t
	t.Helper()
	reply := b.request(http.MethodGet, contract.RemoteAgentReachPath, nil)
	reply.expect(t, http.StatusOK, "nonce")
	return remoteproto.RemoteCaller{
		Nonce:     authJSON[remoteproto.AgentReach](t, reply).Nonce,
		SessionID: b.source,
		ProfileID: store.DefaultProfileID,
		AgentName: reachAgent(config.PermissionModeApproveAll),
		Ceiling: remoteproto.CallerCeiling{
			Level:     string(config.PermissionModeApproveAll),
			Approvals: remoteproto.CallerApprovalsAny,
		},
	}
}

func (b *reachBridge) assertOperatorPrompt(message string) {
	t := b.t
	t.Helper()
	record := reachPrompt(t, b.host, b.target, message)
	if origin := b.storedOrigin(message); origin != nil && origin.Kind != acp.PromptOriginKindOperator {
		t.Fatalf("B stored an agent origin for an operator message: %+v", origin)
	}
	if (record.PromptMeta.Origin != nil && record.PromptMeta.Origin.Kind != acp.PromptOriginKindOperator) ||
		strings.Contains(record.Prompt, "another agent, not the operator") {
		t.Fatalf("operator message has an agent origin: %+v", record.PromptMeta.Origin)
	}
}

// The CLI reads the managed shell identity from the process environment.
func TestDaemonComputerAgentCLI(t *testing.T) {
	t.Run("Should attribute a managed shell and preserve an operator shell (IT-006)", func(t *testing.T) {
		for _, name := range []string{agentidentity.EnvSessionID, agentidentity.EnvAgent, "COMPOZY_WORKSPACE", "COMPOZY_PROFILE"} {
			t.Setenv(name, "")
		}
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
		prompt := func(message string) {
			t.Helper()
			code, _, stderr := runAccountFixtureCLI(
				t,
				b.controller.home,
				"session",
				"prompt",
				b.target,
				"--computer",
				string(b.computer),
				message,
			)
			if code != 0 {
				t.Fatalf("session prompt exited with %d: %s", code, stderr)
			}
		}
		prompt("ok operator-shell")
		b.assertOperatorPrompt("ok operator-shell")
		testutil.Eventually(t, "operator turn settles", 5*time.Second, func() bool {
			return !reachStatus(t, b.host, b.target).ActivePrompt
		})
		agent := reachAgent(config.PermissionModeApproveAll)
		holdReachTurn(t, b.controller, b.source)
		t.Setenv(agentidentity.EnvSessionID, b.source)
		t.Setenv(agentidentity.EnvAgent, agent)
		prompt("ok managed-shell")
		reachPrompt(t, b.host, b.target, "ok managed-shell")
		b.assertStoredSender("ok managed-shell", b.source, agent)
	})
}

// The tunnel authenticates the request before the operator handler reads its body.
// Hold that read so revocation races a real, admitted mutation.
type reachPendingBody struct {
	io.ReadCloser
	entered chan struct{}
	release chan struct{}
	expired *atomic.Bool
}

func (r *reachPendingBody) Read(dst []byte) (int, error) {
	if r.entered != nil {
		close(r.entered)
		r.entered = nil
		select {
		case <-r.release:
		case <-time.After(10 * time.Second):
			r.expired.Store(true)
			return 0, errors.New("timed out waiting for device revocation")
		}
	}
	return r.ReadCloser.Read(dst)
}

func TestDaemonComputerAgentRevocation(t *testing.T) {
	t.Parallel()
	t.Run("Should end a remote command call and prevent a pending write after revocation (IT-007)", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the command uses a Unix FIFO")
		}
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		var hold, expired atomic.Bool
		b := newReachBridge(
			t,
			config.PermissionModeApproveAll,
			config.PermissionModeApproveAll,
			false,
			func(r *http.Request) {
				if r.URL.Path == computerInvokePath(toolspkg.ToolIDSessionPrompt) && hold.CompareAndSwap(true, false) {
					r.Body = &reachPendingBody{
						ReadCloser: r.Body,
						entered:    entered,
						release:    release,
						expired:    &expired,
					}
				}
			},
		)
		holdReachTurn(t, b.controller, b.source)
		// Prove that the same device can commit a prompt before revocation.
		b.call(b.source, toolspkg.ToolIDSessionPrompt, reachMessage(b.target, "before-revoke")).
			expect(t, http.StatusOK, "message_id")
		reachPrompt(t, b.host, b.target, "ok before-revoke")
		before := b.targetReceipts()
		if len(before) != 1 || before[0].To.SessionID != b.target || before[0].ID == "" {
			t.Fatalf("expected one receipt before revocation, got %+v", before)
		}
		project := prepareOperatorProject(t, t.TempDir())
		prepareOperatorTerminalReplay(t, project)
		workspace := registerOperatorWorkspace(t, b.host, project)
		finish := b.beginCall(b.source, toolspkg.ToolIDTerminalExec, map[string]any{
			"workspace": workspace,
			"command":   "sh",
			"args":      []string{"-c", "printf started > ready && read line < resume"},
			"yield_ms":  30000,
		}, 15*time.Second)
		testutil.Eventually(t, "command starts on B before the first yield", 6*time.Second, func() bool {
			data, err := os.ReadFile(filepath.Join(project, "ready"))
			return err == nil && string(data) == "started"
		})
		hold.Store(true)
		commit := b.beginCall(
			b.source,
			toolspkg.ToolIDSessionPrompt,
			reachMessage(b.target, "pending-write"),
			12*time.Second,
		)
		testutil.Receive(t, "B admits the second request", 5*time.Second, entered)
		b.revokeSource()
		unblock()
		for _, reply := range []authReply{finish(), commit()} {
			if expired.Load() || reply.StatusCode < 400 || reply.StatusCode == http.StatusGatewayTimeout ||
				!bytes.Contains(reply.body, []byte(`"error"`)) {
				t.Fatalf("expected a terminated call before yield, got %d: %s", reply.StatusCode, reply.body)
			}
		}
		late := b.call(b.source, toolspkg.ToolIDSessionPrompt, reachMessage(b.target, "late-write"))
		if late.StatusCode < 400 || !bytes.Contains(late.body, []byte(`"error"`)) {
			t.Fatalf("expected refusal after revocation: %d %s", late.StatusCode, late.body)
		}
		// A can see a transport error before B returns from the request handler.
		testutil.Eventually(t, "B finishes the revoked calls", 5*time.Second, func() bool {
			return b.inFlight.Load() == 0
		})
		history := b.host.uds(t, http.MethodGet, controllerSessions+"/"+b.target+"/history", nil)
		history.expect(t, http.StatusOK, "history")
		if bytes.Contains(history.body, []byte("ok pending-write")) ||
			bytes.Contains(history.body, []byte("ok late-write")) {
			t.Fatal("B committed the revoked device's prompt")
		}
		if after := b.targetReceipts(); len(after) != 1 || after[0].ID != before[0].ID {
			t.Fatalf("receipts changed after revocation: %+v", after)
		}
	})
}

func (b *reachBridge) targetReceipts() []contract.SessionMessagePayload {
	t := b.t
	t.Helper()
	receipts := b.host.uds(t, http.MethodGet, contract.SessionMessagesPath+"?workspace_id=@user", nil)
	receipts.expect(t, http.StatusOK, "messages")
	return authJSON[contract.SessionMessagesResponse](t, receipts).Messages
}
