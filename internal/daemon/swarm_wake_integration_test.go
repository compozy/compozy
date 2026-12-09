//go:build integration && !windows

package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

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
		waitSwarmIdle(t, ctx, h, member)
		sendSwarmFixturePrompt(t, ctx, h, member, "Prime the cursor")
		db := openSwarmIntegrationDB(t, h)

		sendSwarmFixturePrompt(t, ctx, h, lead.ID, "Send the idle member a message")
		assertDeliveredWake(t, ctx, h, db, id, lead.ID, member, idleWakeMessage, 3)
		waitSwarmIdle(t, ctx, h, member)

		release := startHeldSwarmTurn(t, ctx, h, member, gate)
		sendSwarmFixturePrompt(t, ctx, h, lead.ID, "Send two messages while the member is working")
		assertQueuedSwarmWake(t, ctx, db, id)
		release()
		waitSwarmReply(t, ctx, h, member, "The older turn finished.")
		assertDeliveredWake(t, ctx, h, db, id, lead.ID, member, busyWakeMessage, 4)
		assertFeedResult(t, ctx, h, member, secondBusyMessage)

		sendSwarmFixturePrompt(t, ctx, h, lead.ID, "Send a message after the member reads")
		assertDeliveredWake(t, ctx, h, db, id, lead.ID, member, nextWakeMessage, 6)
	})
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
			Name: "wake", Match: acpmock.TurnMatch{RawUserTextContains: "Read them with ext__swarm__read."},
			Steps: []acpmock.Step{native("read", "feed", "{}")},
		},
	}
}

func sendSwarmFixturePrompt(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, session, text string) {
	t.Helper()
	if _, err := h.PromptSession(ctx, session, text); err != nil {
		t.Fatal(err)
	}
}

func waitSwarmReply(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member, text string) {
	t.Helper()
	testutil.Eventually(t, text, 30*time.Second, func() bool {
		page, err := h.SessionTranscript(ctx, member)
		return err == nil && transcriptHasText(page.Entries, "assistant", text)
	})
}

func waitSwarmIdle(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member string) {
	t.Helper()
	testutil.Eventually(t, "swarm member has no active turn", 30*time.Second, func() bool {
		session, err := h.GetUserSession(ctx, member)
		return err == nil && (session.Runtime.Activity == nil || session.Runtime.Activity.TurnID == "")
	})
}

func startHeldSwarmTurn(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member, fifo string) func() {
	t.Helper()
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
}

func assertFeedResult(t *testing.T, ctx context.Context, h *e2etest.RuntimeHarness, member, body string) {
	t.Helper()
	testutil.Eventually(t, "member feed includes "+body, 30*time.Second, func() bool {
		page, err := h.SessionTranscript(ctx, member)
		return err == nil && slices.ContainsFunc(page.Entries, func(entry transcript.Entry) bool {
			return slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
				return part.ToolCallID == "feed" && strings.Contains(string(part.Output), body)
			})
		})
	})
}
