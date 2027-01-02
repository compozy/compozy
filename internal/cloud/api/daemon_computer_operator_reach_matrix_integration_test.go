// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	stdjson "encoding/json"
	"encoding/json/v2"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (b *reachBridge) forwarded(reply authReply, id toolspkg.ToolID, dst any) {
	t := b.t
	t.Helper()
	reply.expect(t, http.StatusOK, id.String())
	result := authJSON[contract.ToolInvokeResponse](t, reply)
	if result.ToolID != id || result.Meta == nil || result.Meta.ComputerID != b.computer {
		t.Fatalf("unexpected destination or tool for %s: %s", id, reply.body)
	}
	if err := json.Unmarshal(result.Result.Structured, dst); err != nil {
		t.Fatalf("decode %s: %v: %s", id, err, reply.body)
	}
}

func TestDaemonComputerAgentReplies(t *testing.T) {
	t.Parallel()
	t.Run("Should isolate replies of two computers on one device (IT-002)", testReplyOwners)
	for _, tc := range []struct {
		name      string
		interrupt func(b *reachBridge, release func())
	}{
		{"Should wake the sender over a one-way link (IT-002)", nil},
		{"Should collect a pending answer after A restarts (IT-002)", (*reachBridge).restartSource},
		{"Should collect a pending answer after B restarts (IT-002)", (*reachBridge).restartTarget},
		{"Should collect a pending answer after reconnection (IT-002)", func(b *reachBridge, release func()) {
			b.setConnected(false)
			release()
			b.setConnected(true)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Do not let a fast poll deliver the answer before the interruption.
			var hold atomic.Bool
			hold.Store(tc.interrupt != nil)
			b := reachSetup{
				holdReplies: &hold,
			}.start(
				t,
				config.PermissionModeApproveAll,
				config.PermissionModeApproveAll,
				false,
			)
			release := holdReachTurn(t, b.controller, b.source)
			input := reachMessage(b.target, "answer")
			input["notify_on_complete"] = true
			input["runtime"] = map[string]string{"provider": acpmock.ProviderName}
			b.call(b.source, toolspkg.ToolIDSessionPrompt, input).expect(t, http.StatusOK, reachMessageIDField)
			reachPrompt(t, b.host, b.target, "ok answer")
			release()
			if tc.interrupt != nil {
				b.waitForAnswer(true)
				// Release the poll during the interruption, so the first poll after it collects the answer.
				tc.interrupt(b, func() { hold.Store(false) })
			}
			t.Cleanup(b.logSourceReplies)
			record := reachPrompt(t, b.controller, b.source, b.target)
			meta := record.PromptMeta.Synthetic
			if meta == nil || meta.Kind != acp.PromptSyntheticKindSessionReply || meta.ChildSessionID != b.target ||
				meta.ChildComputerID != string(b.computer) || meta.Reason != store.ReplyOutcomeCompleted ||
				meta.Summary != "ok" || !strings.Contains(record.Prompt, "ok") {
				t.Fatalf("unexpected reply wake: %+v, prompt: %s", meta, record.Prompt)
			}
			b.waitForAnswer(false)
			const answerKind = "answer"
			messages := reachReceipts(t, &b.controller, answerKind)
			if len(messages) != 1 || messages[0].Kind != answerKind ||
				messages[0].From.ComputerID != string(b.computer) ||
				messages[0].From.SessionID != b.target ||
				messages[0].To.SessionID != b.source {
				t.Fatalf("expected one answer from B to A, got %+v", messages)
			}
			assertOneReachPrompt(t, &b.controller, b.source, b.target)
		})
	}
}

func testReplyOwners(t *testing.T) {
	t.Helper()
	t.Parallel()
	b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
	status := b.controller.uds(t, http.MethodGet, contract.AccountPath, nil)
	status.expect(t, http.StatusOK, "signed_in")
	device := authJSON[contract.AccountStatusResponse](t, status).Device
	if device == nil {
		t.Fatal("missing controller device")
	}
	var account string
	if err := b.cloud.conn.QueryRow(t.Context(), "SELECT account_id FROM computers WHERE id = $1", b.computer).
		Scan(&account); err != nil {
		t.Fatal(err)
	}
	newSender := func(id remoteproto.ComputerID) replySender {
		t.Helper()
		return replySender{
			bridge: b, account: account, device: remoteproto.DeviceID(device.ID),
			computer: hostedComputer{id: id, key: b.cloud.db.SeedControlComputer(t, account, id, b.cloud.clock.Now())},
		}
	}
	owner, peer := newSender("cmp_owner"), newSender("cmp_peer")
	caller := b.reachCaller()
	caller.ReplyRequestID = "shared-device-request"
	input := reachMessage(b.target, "shared-device")
	input["notify_on_complete"] = true
	input["runtime"] = map[string]string{"provider": acpmock.ProviderName}
	id := toolspkg.ToolIDSessionPrompt
	owner.post(computerInvokePath(id), id.String(), &caller, input).expect(t, http.StatusOK, "message_id")
	reachPrompt(t, b.host, b.target, "ok shared-device")
	b.waitForAnswer(true)

	find := contract.RemoteReplyFindInput{Nonce: caller.Nonce, RequestID: caller.ReplyRequestID}
	found := owner.find(find)
	if !found.Found || found.SessionID != b.target || found.WatchID == "" {
		t.Fatalf("owner find = %+v", found)
	}
	if other := peer.find(find); other != (remoteproto.FoundWatch{}) {
		t.Fatalf("peer find = %+v", other)
	}
	poll := contract.RemoteReplyPollInput{
		Nonce:   caller.Nonce,
		Cursors: []remoteproto.ReplyCursor{{WatchID: found.WatchID}},
	}
	const notFound = "not_found"
	page := peer.poll(poll)
	if len(page.Replies) != 0 || len(page.Closed) != 1 || page.Closed[0].WatchID != found.WatchID ||
		page.Closed[0].Reason != notFound {
		t.Fatalf("peer poll = %+v", page)
	}
	ack := contract.RemoteReplyAckInput{Nonce: caller.Nonce, WatchID: found.WatchID, Revision: 1}
	denied := peer.ack(ack)
	denied.expect(t, http.StatusNotFound, notFound)
	if authJSON[contract.ErrorPayload](t, denied).Code != notFound {
		t.Fatalf("peer acknowledgement = %s", denied.body)
	}
	page = owner.poll(poll)
	if len(page.Closed) != 0 || len(page.Replies) != 1 || page.Replies[0].WatchID != found.WatchID ||
		!page.Replies[0].Final || page.Replies[0].Revision != ack.Revision || page.Replies[0].From.SessionID != b.target {
		t.Fatalf("owner poll after peer ack = %+v", page)
	}
	owner.ack(ack).expect(t, http.StatusNoContent, "")
	b.waitForAnswer(false)
}

type replySender struct {
	bridge   *reachBridge
	account  string
	device   remoteproto.DeviceID
	computer hostedComputer
}

func (s replySender) post(path, tool string, caller *remoteproto.RemoteCaller, input any) authReply {
	b := s.bridge
	t := b.t
	t.Helper()
	payload, err := stdjson.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var raw stdjson.RawMessage
	body := map[string]any{"request": stdjson.RawMessage(payload)}
	if caller != nil {
		raw, err = stdjson.Marshal(caller)
		if err != nil {
			t.Fatal(err)
		}
		body = map[string]any{"remote_caller": raw, "input": stdjson.RawMessage(payload)}
	}
	proof, err := remoteproto.SignAgentCall(s.computer.key, remoteproto.AgentCallProof{
		Protocol: remoteproto.AgentReachProtocol, AccountID: s.account, SourceComputerID: s.computer.id,
		TargetComputerID: b.computer, DeviceID: s.device, ID: rand.Text(), IssuedAt: b.cloud.clock.Now().Unix(),
		CallDigest: remoteproto.AgentCallDigest(tool, raw, payload),
	})
	if err != nil {
		t.Fatal(err)
	}
	body["computer_proof"] = proof
	return b.request(http.MethodPost, path, body)
}

func (s replySender) find(in contract.RemoteReplyFindInput) remoteproto.FoundWatch {
	t := s.bridge.t
	t.Helper()
	reply := s.post(contract.RemoteReplyFindPath, remoteproto.ReplyFindToolID, nil, in)
	reply.expect(t, http.StatusOK, "found")
	return authJSON[remoteproto.FoundWatch](t, reply)
}

func (s replySender) poll(in contract.RemoteReplyPollInput) remoteproto.ReplyPage {
	t := s.bridge.t
	t.Helper()
	reply := s.post(contract.RemoteReplyPollPath, remoteproto.ReplyPollToolID, nil, in)
	reply.expect(t, http.StatusOK, "replies")
	return authJSON[remoteproto.ReplyPage](t, reply)
}

func (s replySender) ack(in contract.RemoteReplyAckInput) authReply {
	s.bridge.t.Helper()
	return s.post(contract.RemoteReplyAckPath, remoteproto.ReplyAckToolID, nil, in)
}

// Only the outbox distinguishes a committed answer from a turn that is still settling.
func (b *reachBridge) waitForAnswer(pending bool) {
	t := b.t
	t.Helper()
	db, err := store.OpenSQLiteReadPool(t.Context(), b.host.databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	testutil.Eventually(t, "B commits or acknowledges the final answer", 10*time.Second, func() bool {
		var found bool
		err := db.QueryRowContext(
			t.Context(),
			"SELECT EXISTS (SELECT 1 FROM remote_reply_outbox WHERE from_session_id = ? AND final = 1)",
			b.target,
		).Scan(&found)
		if err != nil {
			t.Fatal(err)
		}
		return found == pending
	})
}

// logSourceReplies shows where an answer stopped on A when the test fails.
func (b *reachBridge) logSourceReplies() {
	t := b.t
	if !t.Failed() {
		return
	}
	// The test context ends before the cleanup.
	ctx := context.Background()
	db, err := store.OpenSQLiteReadPool(ctx, b.controller.databasePath)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	var state string
	if err := db.QueryRowContext(ctx, `SELECT json_object(
		'sender', (SELECT json_object('state', state, 'stop_reason', stop_reason) FROM sessions WHERE id = ?1),
		'collectors', (SELECT json_group_array(json_object('state', state, 'revision', last_revision))
			FROM remote_reply_collectors WHERE sender_session_id = ?1),
		'inputs', (SELECT json_group_array(json_object('status', status, 'generation', session_generation,
			'message', message_id)) FROM session_input_queue WHERE session_id = ?1))`, b.source).Scan(&state); err != nil {
		t.Error(err)
		return
	}
	t.Logf("source replies: %s", state)
}

func stopReachSession(t *testing.T, d daemonAccountFixture, id string) {
	t.Helper()
	reply := d.uds(t, http.MethodPost, "/api/workspaces/@user/sessions/"+id+"/stop",
		contract.StopSessionRequest{Wait: new(true)})
	reply.expect(t, http.StatusOK, id)
	stopped := authJSON[contract.SessionStopPayload](t, reply)
	if !stopped.Verified || stopped.State != session.StateStopped {
		t.Fatalf("session did not stop: %+v", stopped)
	}
}

func TestDaemonComputerAgentTerminal(t *testing.T) {
	t.Parallel()
	t.Run("Should record a remote command and let the operator close a live terminal (IT-003)", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the terminal fixture uses a Unix shell")
		}
		b := newReachBridge(t, config.PermissionModeApproveAll, config.PermissionModeApproveAll, false)
		holdReachTurn(t, b.controller, b.source)
		workspace := registerOperatorWorkspace(t, b.host, prepareOperatorProject(t, t.TempDir()))
		reply := b.call(b.source, toolspkg.ToolIDTerminalExec, map[string]any{
			"workspace": workspace,
			"command":   "sh",
			"args":      []string{"-c", "cat notes.txt && exit 7"},
			"yield_ms":  5000,
		})
		var result struct {
			contract.TerminalExecResponse
			WorkspaceID string `json:"workspace_id"`
		}
		b.forwarded(reply, toolspkg.ToolIDTerminalExec, &result)
		if result.WorkspaceID != workspace || result.ExitCode == nil || *result.ExitCode != 7 ||
			result.TerminalID == nil || *result.TerminalID == "" || !strings.Contains(result.Output, "remote project bytes") {
			t.Fatalf("unexpected command result: %+v", result)
		}
		base := "/api/workspaces/" + workspace + "/terminals"
		agent := reachAgent(config.PermissionModeApproveAll)
		testutil.Eventually(t, "B records the command and its remote actor", 6*time.Second, func() bool {
			journal := b.host.uds(t, http.MethodGet, base+"/journal?actor=remote_agent", nil)
			journal.expect(t, http.StatusOK, "entries")
			for _, row := range authJSON[contract.TerminalJournalResponse](t, journal).Entries {
				if row.ID == result.CommandID && row.TerminalID != nil && *row.TerminalID == *result.TerminalID {
					return row.Approval == contract.TerminalCommandApprovalSource &&
						row.Actor.Kind == "remote_agent" && row.Actor.ID == agent &&
						row.Actor.ComputerID == string(b.sourceID)
				}
			}
			return false
		})
		id := b.openReachShell(workspace)
		stopReachSession(t, b.controller, b.source)
		path := base + "/" + id
		live := b.host.uds(t, http.MethodGet, path+"?include_context=true", nil)
		live.expect(t, http.StatusOK, id)
		owner := authJSON[contract.TerminalResponse](t, live).Terminal.Owner
		if owner == nil || owner.Remote == nil || owner.Remote.SessionID != b.source ||
			owner.Remote.ComputerID != string(b.sourceID) || owner.Remote.AgentName != agent {
			t.Fatalf("wrong terminal owner: %s", live.body)
		}
		closed := b.host.uds(t, http.MethodDelete, path, nil)
		closed.expect(t, http.StatusOK, "exit")
		if exit := authJSON[contract.TerminalExitResponse](t, closed).Exit; exit == nil || exit.At.IsZero() {
			t.Fatalf("B did not report terminal exit: %s", closed.body)
		}
		assertOperatorTerminalProcessCompleted(t, b.host, path)
	})
}

func (b *reachBridge) openReachShell(workspace string) string {
	b.t.Helper()
	reply := b.call(b.source, toolspkg.ToolIDTerminalOpen, map[string]any{"workspace": workspace, "shell": "sh"})
	var opened struct {
		ID string `json:"terminal_id"`
	}
	b.forwarded(reply, toolspkg.ToolIDTerminalOpen, &opened)
	if opened.ID == "" {
		b.t.Fatal("B returned an empty terminal ID")
	}
	return opened.ID
}

func observeReachCall(t *testing.T, received *atomic.Pointer[contract.ToolInvokeRequest]) func(*http.Request) {
	t.Helper()
	return func(r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read forwarded call: %v", err)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var wire contract.ToolInvokeRequest
		if err := json.Unmarshal(body, &wire); err != nil {
			t.Errorf("decode forwarded call: %v", err)
			return
		}
		received.Store(&wire)
	}
}

// IT-004 exercises each family in builtin.RemoteToolScope. The inventory suite owns individual verbs.
func TestDaemonComputerAgentToolFamilies(t *testing.T) {
	t.Parallel()
	t.Run("Should carry a signed agent on every tool family through the tunnel (IT-004)", func(t *testing.T) {
		t.Parallel()
		var received atomic.Pointer[contract.ToolInvokeRequest]
		const level = config.PermissionModeApproveAll
		b := reachSetup{toolFamilies: true}.start(t, level, level, false, observeReachCall(t, &received))
		workspace := registerOperatorWorkspace(t, b.host, prepareOperatorProject(t, t.TempDir()))
		release := holdReachTurn(t, b.controller, b.source)
		instance := b.host.uds(t, http.MethodPost, "/api/agent-instances", contract.AgentInstanceCreateRequest{
			Agent: reachAlwaysOn, Workspace: "@user",
		})
		instance.expect(t, http.StatusCreated, reachAlwaysOn)
		project := map[string]any{"workspace": workspace}
		// Use a fresh target. Closing this agent's tabs requires no browser installation.
		for _, tc := range []struct {
			id    toolspkg.ToolID
			input map[string]any
		}{
			{toolspkg.ToolIDBrowserStatus, nil},
			{toolspkg.ToolIDBrowserClose, map[string]any{"mine": true}},
			{toolspkg.ToolIDTerminalList, project},
			{toolspkg.ToolIDWorktreeCreate, map[string]any{"workspace": workspace, "name": "reach-tree", "base_ref": "main"}},
			{toolspkg.ToolIDWorktreeList, project},
			{toolspkg.ToolIDToolInfo, map[string]any{"tool_id": toolspkg.ToolIDSessionStatus}},
			{toolspkg.ToolIDSkillList, nil},
			{toolspkg.ToolIDAgentList, nil},
			{toolspkg.ToolIDListLogs, project},
			{toolspkg.ToolIDObserveMetrics, nil},
			{toolspkg.ToolIDConfigPath, nil},
			{toolspkg.ToolIDHooksList, nil},
			{toolspkg.ToolIDProviderModelsStatus, nil},
			{toolspkg.ToolIDProviderUsageList, nil},
			{toolspkg.ToolIDProviderAdapterStatus, map[string]any{"provider_id": "codex"}},
			{toolspkg.ToolIDExtensionsList, nil},
			{toolspkg.ToolIDMarketplaceSources, nil},
			{toolspkg.ToolIDResourcesList, nil},
			{toolspkg.ToolIDMCPList, map[string]any{"include_runtimes": false}},
			{toolspkg.ToolIDMCPAuthStatus, map[string]any{"server_name": "reach-fixture"}},
			{toolspkg.ToolIDSessionStatus, map[string]any{"session_id": b.target}},
			{toolspkg.ToolIDSessionMessages, map[string]any{"workspace": workspaceaccess.UserSelector}},
			{toolspkg.ToolIDAgentInstanceList, nil},
			{toolspkg.ToolIDWorkspaceList, nil},
			{toolspkg.ToolIDProfileList, nil},
			{toolspkg.ToolIDVaultList, nil},
			{toolspkg.ToolIDAutomationJobsList, nil},
			{toolspkg.ToolIDLoopList, project},
			{toolspkg.ToolIDToolArtifactRead, map[string]any{"artifact_uri": toolspkg.ToolArtifactURIPrefix + "art_" + strings.Repeat("0", 64)}},
		} {
			reply := b.call(b.source, tc.id, tc.input)
			wire := received.Swap(nil)
			if wire == nil || wire.RemoteCaller == nil || wire.RemoteCaller.SessionID != b.source ||
				wire.RemoteCaller.AgentName != reachAgent(config.PermissionModeApproveAll) || wire.ComputerProof == "" {
				t.Errorf("%s: B did not receive A's signed agent (HTTP %d)", tc.id, reply.StatusCode)
			}
			// B has no retained result. Only its artifact store can give this reason.
			if tc.id == toolspkg.ToolIDToolArtifactRead {
				reply.expect(t, http.StatusNotFound, string(toolspkg.ReasonToolArtifactNotFound))
				continue
			}
			if reply.StatusCode != http.StatusOK {
				t.Errorf("%s: HTTP %d: %s", tc.id, reply.StatusCode, reply.body)
				continue
			}
			result := authJSON[contract.ToolInvokeResponse](t, reply)
			if tc.id == toolspkg.ToolIDAgentInstanceList &&
				!bytes.Contains(result.Result.Structured, []byte(reachAlwaysOn)) {
				t.Errorf("B did not return its always-on instance: %s", result.Result.Structured)
			}
			if result.Meta == nil || result.Meta.ComputerID != b.computer || result.ToolID != tc.id ||
				result.Status != "completed" || len(result.Result.Structured) == 0 {
				t.Errorf("%s: missing target result: %s", tc.id, reply.body)
			}
		}
		release()
	})
}

func TestDaemonComputerAgentCreator(t *testing.T) {
	t.Parallel()
	t.Run("Should replay Auto on the signed target and wake for each open request [IT-004]", testNativeAutoSession)
	t.Run("Should persist the remote creator and its limits without a stop cascade (IT-008)", func(t *testing.T) {
		t.Parallel()
		const level = config.PermissionModeApproveReads
		tools := []string{toolspkg.ToolIDSessionCreate.String()}
		b := reachSetup{sourceTools: tools}.start(t, level, config.PermissionModeApproveAll, false)
		holdReachTurn(t, b.controller, b.source)
		finish := b.beginCall(b.source, toolspkg.ToolIDSessionCreate, map[string]any{
			"agent": reachAgent(config.PermissionModeApproveAll), "workspace": "@user", "name": "Limited child",
		}, 15*time.Second)
		var question contract.PendingInteractionPayload
		testutil.Eventually(t, "A requests permission to create on B", 8*time.Second, func() bool {
			pending := reachStatus(t, b.controller, b.source).PendingInteractions
			if len(pending) != 1 {
				return false
			}
			question = pending[0]
			return true
		})
		if question.ToolID != toolspkg.ToolIDSessionCreate.String() ||
			question.Place["computer_id"] != string(b.computer) ||
			!slices.Contains(question.Decisions, "allow-once") ||
			b.arrivals.Load() != 0 {
			t.Fatalf("unexpected create approval: %+v", question)
		}
		b.controller.uds(t, http.MethodPost, "/api/workspaces/@user/sessions/"+b.source+"/approve", contract.ApproveSessionRequest{
			RequestID: question.ProviderRequestID, TurnID: question.TurnID, Decision: "allow-once",
		}).
			expect(t, http.StatusOK, "allow-once")
		var created contract.SessionResponse
		b.forwarded(finish(), toolspkg.ToolIDSessionCreate, &created)
		child := created.Session.ID
		if child == "" {
			t.Fatal("B returned an empty child ID")
		}
		testutil.Eventually(t, "the child becomes active on B", 8*time.Second, func() bool {
			return reachStatus(t, b.host, child).LifecycleState == session.StateActive
		})
		// Every session keeps the router. It checks the limits again for each tool that it calls.
		b.assertStoredCreator(child, level, append(tools, toolspkg.ToolIDToolCall.String()))
		holdReachTurn(t, b.host, child)
		stopReachSession(t, b.controller, b.source)
		if !reachStatus(t, b.host, child).ActivePrompt {
			t.Fatal("stopping A interrupted the child turn on B")
		}
		detail := b.host.uds(t, http.MethodGet, controllerSessions+"/"+child, nil)
		detail.expect(t, http.StatusOK, child)
		got := authJSON[contract.SessionResponse](t, detail).Session
		by := got.StartedBy
		if got.State != session.StateActive || got.EffectivePermissions != string(level) || by == nil ||
			by.Kind != "computer" || by.ComputerID != string(b.sourceID) || by.ComputerName == "" ||
			by.SessionID != b.source || by.Title != "Forwarding caller" {
			t.Fatalf("child state, level or attribution after creator stop: %s", detail.body)
		}
	})
}

func (b *reachBridge) assertStoredCreator(child string, level config.PermissionMode, tools []string) {
	t := b.t
	t.Helper()
	paths, err := config.ResolveHomePathsFrom(b.host.home)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := store.ReadSessionMeta(store.SessionMetaFile(filepath.Join(paths.SessionsDir, child)))
	if err != nil {
		t.Fatal(err)
	}
	limits, by := meta.CreatorLimits, meta.StartedBy
	if limits == nil || limits.Level != string(level) || limits.Tools == nil || !slices.Equal(*limits.Tools, tools) ||
		meta.EffectivePermissionsValue() != string(level) || meta.EffectiveWorkspaceAccess != "" ||
		meta.Lineage == nil || meta.Lineage.ParentSessionID != "" || meta.Lineage.PermissionPolicy.Thaw().ToolsMode != store.PermissionList ||
		!slices.Equal(meta.Lineage.PermissionPolicy.Thaw().Tools, tools) {
		t.Fatalf("unexpected creator limits or effective child policy: %+v %+v", limits, meta.Lineage)
	}
	if by.Kind != "computer" || by.ComputerID != string(b.sourceID) || by.SessionID != b.source ||
		by.Title != "Forwarding caller" {
		t.Fatalf("unexpected stored creator: %+v", by)
	}
}

func testNativeAutoSession(t *testing.T) {
	t.Helper()
	t.Parallel()
	const level = config.PermissionModeApproveReads
	b := reachSetup{placement: true}.start(t, config.PermissionModeApproveAll, level, false)
	source := registerPlacementProject(t, b.controller, "https://github.com/compozy/agent-placement.git")
	target := registerPlacementProject(t, b.host, "git@github.com:compozy/agent-placement.git")
	holdReachTurn(t, b.controller, b.source)
	raw, err := json.Marshal(map[string]string{"agent": reachAgent(level), "workspace": source, "computer": "auto"})
	if err != nil {
		t.Fatal(err)
	}
	call := contract.ToolInvokeRequest{SessionID: b.source, ToolCallID: "create-once", Input: raw}
	create := func() authReply {
		t.Helper()
		return b.controller.uds(t, http.MethodPost, computerInvokePath(toolspkg.ToolIDSessionCreate), call)
	}
	create().expect(t, http.StatusConflict, "computers.load_balancing")
	b.controller.uds(t, http.MethodPatch, contract.ComputersPath+"/local", contract.PatchLocalComputerRequest{
		LoadBalancing: new(true), LoadBalancingWeight: new(50),
	}).expect(t, http.StatusOK, "load_balancing")
	b.controller.uds(t, http.MethodPatch, computerAPI(b.computer), contract.PatchComputerRequest{Weight: new(100)}).
		expect(t, http.StatusOK, "load_balancing_weight")
	setLimit := func(limit int) {
		t.Helper()
		patch := contract.PatchHostLimitsRequest{AutomaticLimit: new(limit)}
		b.controller.uds(t, http.MethodPatch, contract.HostLimitsPath, patch).expect(t, http.StatusOK, "effective")
	}
	setLimit(4)
	var first, second contract.SessionResponse
	b.forwarded(create(), toolspkg.ToolIDSessionCreate, &first)
	child := first.Session.ID
	p := first.Session.Placement
	if child == "" || first.Session.WorkspaceID != target || p == nil || p.Reason != "preferred_computer" ||
		p.FromComputerID != b.sourceID || p.Limit != 4 || p.Occupied < 1 {
		t.Fatalf("unexpected placement on B: child=%q workspace=%q choice=%+v", child, first.Session.WorkspaceID, p)
	}
	setLimit(1)
	b.forwarded(create(), toolspkg.ToolIDSessionCreate, &second)
	if second.Session.ID != child || second.Session.Placement == nil || *second.Session.Placement != *p {
		t.Fatalf("repeat returned %s with %+v", second.Session.ID, second.Session.Placement)
	}
	testutil.Eventually(t, "the new session starts on B", 8*time.Second, func() bool {
		return reachProjectStatus(t, b.host, target, child).LifecycleState == session.StateActive
	})
	input := reachMessage(child, "review")
	input["message"] = "ask-before-edit"
	input["workspace"] = target
	input["notify_on_complete"] = true
	input["runtime"] = map[string]string{"provider": acpmock.ProviderName}
	b.call(b.source, toolspkg.ToolIDSessionPrompt, input).expect(t, http.StatusOK, reachMessageIDField)
	endTurn := func() {
		t.Helper()
		b.controller.uds(t, http.MethodPost, fixturePromptPath("", b.source)+"/cancel", nil).
			expect(t, http.StatusOK, "canceled")
	}
	endTurn()
	for _, step := range []struct {
		kind, marker string
		tool         toolspkg.ToolID
		field        string
		answer       any
	}{
		{store.PendingInteractionKindClarify, "Reviewing the question.", toolspkg.ToolIDSessionClarifyAnswer, "choice", 1},
		{
			store.PendingInteractionKindPermission, "Reviewing the approval.",
			toolspkg.ToolIDSessionApprove, "decision", "allow-once",
		},
	} {
		waitMoveFixtureTranscript(t, b.controller, workspaceaccess.UserSelector, b.source, step.marker)
		status := reachProjectStatus(t, b.host, target, child)
		if !status.ActivePrompt || len(status.PendingInteractions) != 1 ||
			status.PendingInteractions[0].Kind != step.kind {
			t.Fatalf("expected one open %s on B: %+v", step.kind, status.PendingInteractions)
		}
		pending := status.PendingInteractions[0]
		answer := map[string]any{
			"session_id": child, "request_id": pending.ProviderRequestID, step.field: step.answer,
		}
		b.call(b.source, step.tool, answer).expect(t, http.StatusOK, "outcome")
		endTurn()
		wake := reachPrompt(t, b.controller, b.source, pending.InteractionID).PromptMeta.Synthetic
		if wake == nil || wake.ChildComputerID != string(b.computer) || wake.ChildSessionID != child ||
			wake.Reason != step.kind {
			t.Fatalf("unexpected interim wake: %+v", wake)
		}
	}
	final := reachPrompt(t, b.controller, b.source, "ok reviewed").PromptMeta.Synthetic
	if final == nil || final.ChildSessionID != child || final.Reason != store.ReplyOutcomeCompleted {
		t.Fatalf("final wake: %+v", final)
	}
	for _, text := range []string{"needs an answer.", "needs an approval.", "ok reviewed"} {
		assertOneReachPrompt(t, &b.controller, b.source, text)
	}
}

func placementReviewTurns() []acpmock.TurnFixture {
	return []acpmock.TurnFixture{{
		Name:  "placement review",
		Match: acpmock.TurnMatch{UserTextContains: "ask-before-edit"},
		Steps: []acpmock.Step{
			{Kind: acpmock.StepKindNativeToolCall, ToolID: toolspkg.ToolIDClarify.String(), ToolCallID: "select-file",
				RawInput: stdjson.RawMessage(`{"question":"Which file?","choices":["A","B"]}`)},
			{
				Kind:           acpmock.StepKindPermission,
				ToolCallID:     "edit-file",
				ToolKind:       "edit",
				Title:          "Edit the selected file",
				Status:         "pending",
				Path:           "selected.txt",
				ExpectDecision: "allow-once",
			},
			{Kind: acpmock.StepKindAssistant, Text: "ok reviewed"},
		},
	}, {
		Name: "answer a question", Match: acpmock.TurnMatch{UserTextContains: "needs an answer."},
		Steps: []acpmock.Step{
			{Kind: acpmock.StepKindAssistant, Text: "Reviewing the question."},
			{
				Kind:          acpmock.StepKindDriverControl,
				DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlBlockUntilCancel},
			},
		},
	}, {
		Name: "review an approval", Match: acpmock.TurnMatch{UserTextContains: "needs an approval."},
		Steps: []acpmock.Step{
			{Kind: acpmock.StepKindAssistant, Text: "Reviewing the approval."},
			{
				Kind:          acpmock.StepKindDriverControl,
				DriverControl: &acpmock.DriverControlStep{Action: acpmock.DriverControlBlockUntilCancel},
			},
		},
	}}
}
