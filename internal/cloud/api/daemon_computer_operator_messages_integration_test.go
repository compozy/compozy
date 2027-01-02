// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
	"github.com/compozy/compozy/internal/testutil/acpmock"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const reachMessageIDField = "message_id"

func reachMessage(target, key string) map[string]any {
	return map[string]any{
		"session_id":        target,
		"message":           "ok " + key,
		reachMessageIDField: key,
		"idempotency_key":   "retry-" + key,
	}
}

func (b *reachBridge) targetMessageID(id string) string {
	return remoteproto.RemoteID("cmp:"+string(b.sourceID)+"/"+b.source, id)
}

func TestDaemonComputerAgentMessage(t *testing.T) {
	t.Parallel()
	t.Run("Should record the signed sender and deliver its reply address to ACP (IT-001)", func(t *testing.T) {
		t.Parallel()
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveReads, false)
		holdReachTurn(t, b.controller, b.source)
		const key = "reach-first"
		const message = "ok " + key
		const originalKey = "retry-" + key
		reply := b.call(b.source, toolspkg.ToolIDSessionPrompt, reachMessage(b.target, key))
		reply.expect(t, http.StatusOK, reachMessageIDField)
		result := authJSON[contract.ToolInvokeResponse](t, reply)
		var sent struct {
			Prompt contract.SendPromptResultPayload `json:"prompt"`
			Retry  struct {
				MessageID      string `json:"message_id"`
				IdempotencyKey string `json:"idempotency_key"`
			} `json:"retry"`
		}
		if err := json.Unmarshal(result.Result.Structured, &sent); err != nil {
			t.Fatal(err)
		}
		wantID := b.targetMessageID(key)
		wantKey := b.targetMessageID(originalKey)
		if sent.Retry.MessageID != key || sent.Retry.IdempotencyKey != originalKey ||
			sent.Prompt.IdempotencyKey != wantKey || sent.Prompt.Replayed {
			t.Fatalf("wrong retry identity: %s", reply.body)
		}
		if sent.Prompt.MessageID != wantID || result.Meta == nil || result.Meta.ComputerID != b.computer {
			t.Fatalf("wrong delivery address or message ID: %s", reply.body)
		}
		record := reachPrompt(t, b.host, b.target, message)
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
		b.assertStoredSender(message, b.source, agent)
		retry := reachMessage(b.target, key)
		retry[reachMessageIDField], retry["idempotency_key"] = sent.Retry.MessageID, sent.Retry.IdempotencyKey
		var replay contract.SendPromptResultResponse
		b.forwarded(b.call(b.source, toolspkg.ToolIDSessionPrompt, retry), toolspkg.ToolIDSessionPrompt, &replay)
		if !replay.Prompt.Replayed || replay.Prompt.MessageID != wantID ||
			replay.Prompt.IdempotencyKey != sent.Prompt.IdempotencyKey {
			t.Fatalf("expected replay of %s, got %+v", wantID, replay.Prompt)
		}
		assertOneReachPrompt(t, &b.host, b.target, message)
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
			expect(t, http.StatusOK, reachMessageIDField)
		reachPrompt(t, b.host, b.target, "ok always-on")
		b.assertStoredSender("ok always-on", id, reachAlwaysOn)
	})
}

func reachStatus(t *testing.T, d daemonAccountFixture, id string) contract.SessionStatusResponse {
	t.Helper()
	return reachStatusAt(t, d, controllerSessions, id)
}

// The route for User sessions does not find a session of a project.
func reachProjectStatus(
	t *testing.T, d daemonAccountFixture, workspace, id string,
) contract.SessionStatusResponse {
	t.Helper()
	return reachStatusAt(t, d, "/api/workspaces/"+workspace+"/sessions", id)
}

func reachStatusAt(
	t *testing.T, d daemonAccountFixture, sessions, id string,
) contract.SessionStatusResponse {
	t.Helper()
	reply := d.uds(t, http.MethodGet, sessions+"/"+id+"/status", nil)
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
		}).expect(t, http.StatusOK, reachMessageIDField)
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
		prompt := func(message string, flags ...string) string {
			t.Helper()
			args := []string{"session", "prompt", b.target, "--computer", string(b.computer), message}
			code, stdout, stderr := runAccountFixtureCLI(t, b.controller.home, append(args, flags...)...)
			if code != 0 {
				t.Fatalf("session prompt exited with %d: %s", code, stderr)
			}
			return stdout
		}
		const operatorMessage = "ok operator-shell"
		prompt(operatorMessage)
		b.assertOperatorPrompt(operatorMessage)
		testutil.Eventually(t, "operator turn settles", 5*time.Second, func() bool {
			return !reachStatus(t, b.host, b.target).ActivePrompt
		})
		agent := reachAgent(config.PermissionModeApproveAll)
		holdReachTurn(t, b.controller, b.source)
		t.Setenv(agentidentity.EnvSessionID, b.source)
		t.Setenv(agentidentity.EnvAgent, agent)
		const message = "ok managed-shell"
		type receipt struct {
			Prompt               contract.SendPromptResultPayload `json:"prompt"`
			TargetMessageID      string                           `json:"target_message_id"`
			TargetIdempotencyKey string                           `json:"target_idempotency_key"`
		}
		var first, retry receipt
		if err := json.Unmarshal([]byte(prompt(message, "-o", "json")), &first); err != nil {
			t.Fatal(err)
		}
		id, key := first.Prompt.MessageID, first.Prompt.IdempotencyKey
		if id == "" || key == "" || first.Prompt.Replayed ||
			first.TargetMessageID != b.targetMessageID(id) || first.TargetIdempotencyKey != b.targetMessageID(key) {
			t.Fatalf("unexpected CLI identities: %+v", first)
		}
		reachPrompt(t, b.host, b.target, message)
		b.assertStoredSender(message, b.source, agent)
		out := prompt(message, "-o", "jsonl", "--message-id", id, "--idempotency-key", key)
		if err := json.Unmarshal([]byte(out), &retry); err != nil {
			t.Fatal(err)
		}
		if !retry.Prompt.Replayed || retry.Prompt.MessageID != id || retry.Prompt.IdempotencyKey != key ||
			retry.TargetMessageID != first.TargetMessageID || retry.TargetIdempotencyKey != first.TargetIdempotencyKey {
			t.Fatalf("expected a replay of %+v, got %+v", first, retry)
		}
		assertOneReachPrompt(t, &b.host, b.target, message)
	})
}

func assertOneReachPrompt(t *testing.T, d *daemonAccountFixture, sessionID, text string) {
	t.Helper()
	records, err := acpmock.ReadDiagnostics(filepath.Join(d.home, "reach.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, record := range acpmock.PromptDiagnostics(acpmock.DiagnosticsForCompozySession(records, sessionID)) {
		if strings.Contains(record.Prompt, text) {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one ACP prompt containing %q, got %d", text, count)
	}
}

func newRevocationBridge(t *testing.T, hold *atomic.Bool, entered chan<- struct{}) *reachBridge {
	t.Helper()
	return newReachBridge(
		t,
		config.PermissionModeApproveAll,
		config.PermissionModeApproveAll,
		false,
		func(r *http.Request) {
			if r.URL.Path != computerInvokePath(toolspkg.ToolIDSessionPrompt) || !hold.Load() {
				return
			}
			// The fence runs after the transaction callback and before the real device guard.
			ctx := store.ContextWithMutationCommitFence(r.Context(), func(ctx context.Context) error {
				caller := session.ActingRemoteCaller(ctx)
				if caller == nil || caller.VerifiedAt.IsZero() || ctx.Err() != nil ||
					!hold.CompareAndSwap(true, false) {
					return nil
				}
				close(entered)
				// Revocation cancels live calls before it acquires the SQLite writer.
				select {
				case <-ctx.Done():
				case <-time.After(10 * time.Second):
					t.Error("revocation did not cancel the pending commit")
				}
				return nil
			})
			*r = *r.WithContext(ctx)
		},
	)
}

func TestDaemonComputerAgentRevocation(t *testing.T) {
	t.Parallel()
	t.Run("Should end a remote command call and prevent a pending write after revocation (IT-007)", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the command uses a Unix FIFO")
		}
		entered := make(chan struct{})
		var hold atomic.Bool
		b := newRevocationBridge(t, &hold, entered)
		b.trustHost()
		holdReachTurn(t, b.controller, b.source)
		// Prove that the same device can commit a prompt before revocation.
		b.call(b.source, toolspkg.ToolIDSessionPrompt, reachMessage(b.target, "before-revoke")).
			expect(t, http.StatusOK, reachMessageIDField)
		reachPrompt(t, b.host, b.target, "ok before-revoke")
		before := reachReceipts(t, &b.host, "messages")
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
		testutil.Receive(t, "B reaches the verified prompt commit", 5*time.Second, entered)
		b.revokeSource()
		for _, reply := range []authReply{finish(), commit()} {
			if reply.StatusCode < 400 || reply.StatusCode == http.StatusGatewayTimeout ||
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
		b.assertNoRevokedWrites(before[0].ID)
	})
}

func (b *reachBridge) assertNoRevokedWrites(beforeID string) {
	t := b.t
	t.Helper()
	history := b.host.uds(t, http.MethodGet, controllerSessions+"/"+b.target+"/history", nil)
	history.expect(t, http.StatusOK, "history")
	if bytes.Contains(history.body, []byte("ok pending-write")) ||
		bytes.Contains(history.body, []byte("ok late-write")) {
		t.Fatal("B committed the revoked device's prompt")
	}
	if after := reachReceipts(t, &b.host, "messages"); len(after) != 1 || after[0].ID != beforeID {
		t.Fatalf("receipts changed after revocation: %+v", after)
	}

	db, err := store.OpenSQLiteReadPool(t.Context(), b.host.databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, key := range []string{"pending-write", "late-write"} {
		id := b.targetMessageID(key)
		var admissions, queued int
		err := db.QueryRowContext(t.Context(), `
			SELECT
				(SELECT count(*) FROM session_prompt_admissions
				 WHERE session_id = ?1 AND (message_id = ?2 OR authored_text = ?3)),
				(SELECT count(*) FROM session_input_queue
				 WHERE session_id = ?1 AND (message_id = ?2 OR text = ?3))`,
			b.target, id, "ok "+key).Scan(&admissions, &queued)
		if err != nil {
			t.Fatal(err)
		}
		if admissions != 0 || queued != 0 {
			t.Fatalf("%s committed after revocation: %d admissions, %d queue entries", key, admissions, queued)
		}
	}
}

func reachReceipts(t *testing.T, d *daemonAccountFixture, want string) []contract.SessionMessagePayload {
	t.Helper()
	receipts := d.uds(t, http.MethodGet, contract.SessionMessagesPath+"?workspace_id=@user", nil)
	receipts.expect(t, http.StatusOK, want)
	return authJSON[contract.SessionMessagesResponse](t, receipts).Messages
}
