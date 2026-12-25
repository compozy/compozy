//go:build integration && !windows

package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	idleWakeMessage   = "@api Validate the private invoice total."
	busyWakeMessage   = "@api Check the new queue entry."
	secondBusyMessage = "@api Follow-up during the older turn."
	nextWakeMessage   = "@api Confirm the queue is empty."
	leadNote          = "Reviewing the last invoice."
	memberReply       = "@lead The queue is empty."
)

func TestDaemonSwarmWakes(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver one pointer after an older turn and reserve a new wake after the read", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		h, gate := startSwarmWakeHarness(t, ctx)
		lead, err := h.CreateSession(ctx, contract.CreateSessionRequest{
			AgentName: "swarm-member", Name: "Lead", WorkspacePath: h.WorkspaceRoot,
		})
		if err != nil {
			t.Fatal(err)
		}
		sendSwarmFixturePrompt(t, ctx, h, lead.ID, "/swarm:swarm Audit the billing workspace")
		id, member := assertSwarmFeed(t, ctx, h, lead.ID)
		waitSwarmReply(t, ctx, h, member, "Billing brief received.")
		sendSwarmFixturePrompt(t, ctx, h, member, "Prime the cursor")
		db := openSwarmIntegrationDB(t, h)

		waitSwarmIdle(t, ctx, h, member)
		sendSwarmFixturePrompt(t, ctx, h, lead.ID, "Send the idle member a message")
		assertDeliveredWake(t, ctx, h, db, id, lead.ID, member, idleWakeMessage, 3)

		release := startHeldSwarmTurn(t, ctx, h, member, gate)
		sendSwarmFixturePrompt(t, ctx, h, lead.ID, "Send two messages while the member is working")
		assertQueuedSwarmWake(t, ctx, db, id)
		release()
		waitSwarmReply(t, ctx, h, member, "The older turn finished.")
		assertDeliveredWake(t, ctx, h, db, id, lead.ID, member, busyWakeMessage, 4)
		assertFeedResult(t, ctx, h, member, secondBusyMessage)

		sendSwarmFixturePrompt(t, ctx, h, lead.ID, "Send a message after the member reads")
		assertDeliveredWake(t, ctx, h, db, id, lead.ID, member, nextWakeMessage, 6)
		assertSwarmLeadReply(ctx, t, h, db, lead.ID, member)
	})
	t.Run("Should pause only queued swarm input and attribute resumed notices to Swarm [IT-030]", testDaemonSwarmPause)
}

func assertSwarmLeadReply(
	ctx context.Context, t *testing.T, h *e2etest.RuntimeHarness, db *sql.DB, lead, member string,
) {
	t.Helper()
	const cursor = "SELECT read_seq FROM members WHERE session_id = ?"
	const saved = "SELECT COUNT(*) FROM messages WHERE seq = ? AND author_name = ? AND text = ?"
	defer func() {
		if t.Failed() {
			logSwarmReplyTools(ctx, t, h, lead, member)
		}
	}()
	sendSwarmFixturePrompt(t, ctx, h, lead, "Read the feed and leave a note")
	if got := swarmDBCount(t, db, cursor, lead); got != 6 || swarmDBCount(t, db, saved, 7, "lead", leadNote) != 1 {
		t.Fatalf("expected a saved lead note at #7 after reading through #6, lead cursor = %d", got)
	}

	sendSwarmFixturePrompt(t, ctx, h, member, "Answer the lead")
	if swarmDBCount(t, db, saved, 8, "api", memberReply) != 1 {
		t.Fatal("member reply was not saved at #8")
	}
	var first, covered int
	var state, reason string
	err := db.QueryRowContext(ctx, `SELECT first_unread_seq, covered_seq, state, COALESCE(last_error,'')
		FROM outbox WHERE target_name = 'lead' AND reason = 'mention'`).Scan(&first, &covered, &state, &reason)
	if err != nil || first != 8 || covered != 8 || (state != "admitted" && state != "consumed") {
		t.Fatalf("reply wake = #%d through #%d, state = %q, reason = %q, err = %v", first, covered, state, reason, err)
	}

	const pointer = "New messages from #8 (from: api)"
	waitSwarmUserPrompt(t, ctx, h, lead, pointer)
	waitSwarmIdle(t, ctx, h, lead)
	page, err := h.SessionTranscript(ctx, lead)
	if err != nil {
		t.Fatal(err)
	}
	if got := swarmDBCount(t, db, cursor, lead); got != 8 || countSwarmPrompts(page, pointer) != 1 ||
		countSwarmPrompts(page, "New messages from #") != 1 {
		t.Fatalf("lead cursor = %d, wake count = %d", got, countSwarmPrompts(page, "New messages from #"))
	}
	if !swarmFeedContains(page, leadNote, memberReply) {
		t.Fatal("the lead's wake read did not return the note followed by the member reply")
	}
}

func logSwarmReplyTools(ctx context.Context, t *testing.T, h *e2etest.RuntimeHarness, sessions ...string) {
	t.Helper()
	for _, id := range sessions {
		if ctx.Err() != nil {
			return
		}
		page, err := h.SessionTranscript(ctx, id)
		if err != nil {
			t.Log(err)
			continue
		}
		for _, entry := range page.Entries {
			for _, part := range entry.Message.Parts {
				switch part.ToolCallID {
				case "prime-lead", "lead-note", "member-reply", "feed":
					t.Logf("%s %s %s: %.512s %.512s", id, part.ToolCallID, part.State, part.ErrorText, part.Output)
				}
			}
		}
	}
}

func testDaemonSwarmPause(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	h, gate := startSwarmWakeHarness(t, ctx)
	lead, member := startIntegrationSwarm(t, ctx, h)
	sendSwarmFixturePrompt(t, ctx, h, member, "Prime the cursor")
	release := startHeldSwarmTurn(t, ctx, h, member, gate)
	sendSwarmFixturePrompt(t, ctx, h, lead, "Send two messages while the member is working")
	path := "/api/workspaces/" + url.PathEscape(h.WorkspaceID) + "/sessions/" + url.PathEscape(member) + "/prompt"
	operator := queueSwarmOperatorInput(t, ctx, h, path)
	var paused struct {
		State string `json:"state"`
		Held  int    `json:"held_wakes"`
	}
	invokeSwarmControl(t, ctx, h, lead, "pause", "{}", &paused)
	if paused.State != "paused" || paused.Held != 1 {
		t.Fatalf("pause = %#v", paused)
	}
	queue := swarmInputQueue(t, ctx, h, path)
	if len(queue) != 1 || queue[0].ID != operator || queue[0].Text != "Keep this operator input" {
		t.Fatalf("queue after pause = %#v", queue)
	}
	release()
	waitSwarmReply(t, ctx, h, member, "The older turn finished.")
	waitSwarmReply(t, ctx, h, member, "Operator input delivered.")
	waitSwarmIdle(t, ctx, h, member)
	invokeSwarmControl(t, ctx, h, lead, "resume", "{}", &paused)
	if paused.State != "open" || paused.Held != 0 {
		t.Fatalf("resume = %#v", paused)
	}
	assertFeedResult(t, ctx, h, member, busyWakeMessage)
	waitSwarmIdle(t, ctx, h, member)
	assertResumedSwarmWake(t, h)
}

func queueSwarmOperatorInput(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, path string) string {
	t.Helper()
	var queued contract.SendPromptResultResponse
	in := contract.SendPromptRequest{
		Message: "Keep this operator input", Mode: contract.PromptModeQueue,
		MessageID: "swarm-operator-input", IdempotencyKey: "swarm-operator-input",
	}
	if err := h.HTTPJSON(ctx, http.MethodPost, path, in, &queued); err != nil {
		t.Fatal(err)
	}
	if queued.Prompt.Status != "queued" || queued.Prompt.QueueEntryID == "" {
		t.Fatalf("operator prompt = %#v", queued.Prompt)
	}
	queue := swarmInputQueue(t, ctx, h, path)
	if len(queue) != 2 || !slices.ContainsFunc(queue, func(item contract.SessionInputPayload) bool {
		return item.ID != queued.Prompt.QueueEntryID && strings.Contains(item.Text, "Read them with ext__swarm__read.")
	}) || !slices.ContainsFunc(queue, func(item contract.SessionInputPayload) bool {
		return item.ID == queued.Prompt.QueueEntryID
	}) {
		t.Fatalf("queue before pause = %#v", queue)
	}
	return queued.Prompt.QueueEntryID
}

func swarmInputQueue(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, path string,
) []contract.SessionInputPayload {
	t.Helper()
	var queue contract.SessionInputListResponse
	if err := h.HTTPJSON(ctx, http.MethodGet, path+"/queue", nil, &queue); err != nil {
		t.Fatal(err)
	}
	return queue.Inputs
}

func assertResumedSwarmWake(t *testing.T, h *e2etest.RuntimeHarness) {
	t.Helper()
	records, err := acpmock.ReadDiagnostics(filepath.Join(h.HomePaths.LogsDir, "swarm-fixture.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	wakes := slices.DeleteFunc(records, func(r acpmock.DiagnosticsRecord) bool { return r.TurnName != "wake" })
	if len(wakes) != 1 || wakes[0].PromptMeta.Origin == nil ||
		wakes[0].PromptMeta.Origin.Kind != acp.PromptOriginKindExtension ||
		wakes[0].PromptMeta.Origin.Provenance != "extension:swarm" ||
		!strings.Contains(wakes[0].Prompt, `[Automated message from extension "swarm"]`) {
		t.Fatalf("provider woke without one Swarm origin: %#v", wakes)
	}
}

func startSwarmWakeHarness(t *testing.T, ctx context.Context) (*e2etest.RuntimeHarness, string) {
	t.Helper()
	driver := acpmock.RequireDriver(t)
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{
			DefaultProvider: acpmock.ProviderName,
			PermissionMode:  config.PermissionModeApproveAll,
			Providers: map[string]config.ProviderConfig{
				acpmock.ProviderName: acpmock.ProviderConfig(driver),
			},
		},
	})
	fifo := filepath.Join(h.WorkspaceRoot, "finish-older-turn")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	configureSwarmFixture(t, ctx, h, driver, swarmWakeTurns(fifo)...)
	return h, fifo
}

func swarmWakeTurns(fifo string) []acpmock.TurnFixture {
	native := func(tool, id, input string) acpmock.Step {
		return acpmock.Step{
			Kind: acpmock.StepKindNativeToolCall, ToolID: "ext__swarm__" + tool,
			ToolCallID: id, RawInput: json.RawMessage(input),
		}
	}
	post := func(id, body string) acpmock.Step {
		return native("post", id, fmt.Sprintf(`{"text":%q,"request_id":%q}`, body, id))
	}
	return []acpmock.TurnFixture{
		{
			Name: "prime-cursor", Match: acpmock.TurnMatch{UserText: "Prime the cursor"},
			Steps: []acpmock.Step{native("read", "prime", "{}")},
		},
		{
			Name: "idle-post", Match: acpmock.TurnMatch{UserText: "Send the idle member a message"},
			Steps: []acpmock.Step{post("idle", idleWakeMessage)},
		},
		{
			Name: "older-turn", Match: acpmock.TurnMatch{UserText: "Keep the older turn open"},
			Steps: []acpmock.Step{
				{Kind: acpmock.StepKindCommand, Command: "cat", Args: []string{fifo}, ToolCallID: "gate"},
				{Kind: acpmock.StepKindAssistant, Text: "The older turn finished."},
			},
		},
		{
			Name: "busy-post", Match: acpmock.TurnMatch{UserText: "Send two messages while the member is working"},
			Steps: []acpmock.Step{
				post("busy", busyWakeMessage), native("status", "check-queue", "{}"),
				post("busy-follow-up", secondBusyMessage),
			},
		},
		{
			Name: "next-post", Match: acpmock.TurnMatch{UserText: "Send a message after the member reads"},
			Steps: []acpmock.Step{post("next", nextWakeMessage)},
		},
		{
			Name: "lead-note", Match: acpmock.TurnMatch{UserText: "Read the feed and leave a note"},
			Steps: []acpmock.Step{native("read", "prime-lead", "{}"), post("lead-note", leadNote)},
		},
		{
			Name: "member-reply", Match: acpmock.TurnMatch{UserText: "Answer the lead"},
			Steps: []acpmock.Step{post("member-reply", memberReply)},
		},
		{
			Name: "retry-start", Match: acpmock.TurnMatch{UserText: retryStartPrompt},
			Steps: []acpmock.Step{native("start", "retry-start", `{"objective":"Repair","request_id":"repair"}`)},
		},
		{
			Name: "operator-input", Match: acpmock.TurnMatch{UserText: "Keep this operator input"},
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Operator input delivered."}},
		},
		{
			Name: "spend", Match: acpmock.TurnMatch{UserText: spendPrompt},
			Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Text: "Totals checked."}},
			Usage: &acpmock.TurnUsage{InputTokens: 300, OutputTokens: 100, TotalTokens: new(400)},
		},
		{
			Name: "wake", Match: acpmock.TurnMatch{RawUserTextContains: "Read them with ext__swarm__read."},
			Steps: []acpmock.Step{
				native("read", "feed", "{}"),
				{Kind: acpmock.StepKindAssistant, Text: "Feed read."},
			},
		},
	}
}

func sendSwarmFixturePrompt(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, session, text string) {
	t.Helper()
	// Each scripted command needs its own turn. Busy sessions can accept a steer
	// without streaming the tool calls that the next assertion depends on.
	waitSwarmIdle(t, ctx, h, session)
	stream, err := h.PromptSession(ctx, session, text)
	if err != nil {
		t.Fatal(err)
	}
	assertSuccessfulExtensionPromptStream(t, stream, text)
}

func waitSwarmReply(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member, text string) {
	t.Helper()
	testutil.Eventually(t, text, 30*time.Second, func() bool {
		page, err := h.SessionTranscript(ctx, member)
		return err == nil && transcriptHasText(page.Entries, "assistant", text)
	})
}

func waitSwarmIdle(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, sessionID string) {
	t.Helper()
	path := swarmSessionPath(h, sessionID) + "/status"
	testutil.Eventually(t, "swarm session has no active turn or queued input", 30*time.Second, func() bool {
		var status contract.SessionStatusResponse
		if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &status); err != nil {
			return false
		}
		return !status.ActivePrompt && (status.Queue == nil || status.Queue.Entries == 0)
	})
}

func startHeldSwarmTurn(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member, fifo string) func() {
	t.Helper()
	waitSwarmIdle(t, ctx, h, member)
	finished := make(chan error, 1)
	go func() {
		_, err := h.PromptSession(ctx, member, "Keep the older turn open")
		finished <- err
	}()
	var writer *os.File
	testutil.Eventually(t, "older turn opens its FIFO", 30*time.Second, func() bool {
		var err error
		writer, err = os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		return err == nil
	})
	t.Cleanup(func() {
		if writer != nil {
			if err := writer.Close(); err != nil {
				t.Error(err)
			}
		}
	})
	return func() {
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		writer = nil
		select {
		case err := <-finished:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func assertQueuedSwarmWake(t *testing.T, ctx context.Context, db *sql.DB, id string) {
	t.Helper()
	var count int
	var state, entryID string
	err := db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(state), MAX(COALESCE(queue_entry_id,''))
		FROM outbox WHERE swarm_id = ? AND target_name = 'api' AND reason = 'mention'
		AND first_unread_seq >= 4`, id).Scan(&count, &state, &entryID)
	if err != nil || count != 1 || state != "admitted" || entryID == "" {
		t.Fatalf("queued wakes = %d, %q, %q, %v", count, state, entryID, err)
	}
}

func assertDeliveredWake(
	t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, db *sql.DB,
	id, lead, member, body string, seq int,
) {
	t.Helper()
	assertFeedResult(t, ctx, h, member, body)
	pointer := fmt.Sprintf("[swarm %s] New messages from #%d (from: lead). Read them with ext__swarm__read.", id, seq)
	var matches []acpmock.DiagnosticsRecord
	testutil.Eventually(t, pointer, 30*time.Second, func() bool {
		records, err := acpmock.ReadDiagnostics(filepath.Join(h.HomePaths.LogsDir, "swarm-fixture.jsonl"))
		if err != nil {
			return false
		}
		matches = slices.DeleteFunc(records, func(r acpmock.DiagnosticsRecord) bool {
			return r.TurnName != "wake" || !strings.Contains(r.Prompt, pointer)
		})
		return len(matches) != 0
	})
	if len(matches) != 1 || !strings.Contains(matches[0].Prompt, "[Message from session ") ||
		!strings.Contains(matches[0].Prompt, lead) || strings.Contains(matches[0].Prompt, body) ||
		matches[0].PromptMeta.Origin == nil || matches[0].PromptMeta.Origin.SessionID != lead {
		t.Fatalf("provider wakes = %#v, want one clean pointer from lead %s", matches, lead)
	}
	var state string
	err := db.QueryRowContext(ctx, `SELECT state FROM outbox WHERE swarm_id = ?
		AND first_unread_seq = ? AND target_name = 'api' AND reason = 'mention'`, id, seq).Scan(&state)
	if err != nil || state != "consumed" {
		t.Fatalf("wake #%d = %q, %v", seq, state, err)
	}
	// Wait for the member's wake turn to finish finishPromptPump (including any
	// synchronous creator-wake settlement) before the caller drives the next turn.
	waitSwarmIdle(t, ctx, h, member)
}

func assertFeedResult(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member, body string) {
	t.Helper()
	testutil.Eventually(t, "member feed includes "+body, 30*time.Second, func() bool {
		page, err := h.SessionTranscript(ctx, member)
		return err == nil && swarmFeedContains(page, body)
	})
}

func swarmFeedContains(page contract.SessionTranscriptResponse, bodies ...string) bool {
	return slices.ContainsFunc(page.Entries, func(entry transcript.Entry) bool {
		return slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
			if part.ToolCallID != "feed" {
				return false
			}
			remaining := string(part.Output)
			for _, body := range bodies {
				var found bool
				_, remaining, found = strings.Cut(remaining, body)
				if !found {
					return false
				}
			}
			return true
		})
	})
}
