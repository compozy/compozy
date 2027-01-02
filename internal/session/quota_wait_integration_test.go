//go:build integration

package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

func hasTranscriptMarker(events []store.SessionEvent, kind, textSubstr string) bool {
	for _, ev := range events {
		if ev.Type != eventspkg.TranscriptMarkerCreated {
			continue
		}
		var agentEv acp.AgentEvent
		if err := json.Unmarshal([]byte(ev.Content), &agentEv); err != nil {
			continue
		}
		markerKind := agentEv.Title
		markerText := agentEv.Text
		if marker, ok := transcript.ParseMarker(agentEv.Raw); ok {
			markerKind = marker.Kind
			if marker.Summary != "" {
				markerText = marker.Summary
			}
		}
		if kind != "" && markerKind != kind {
			continue
		}
		if textSubstr != "" && !strings.Contains(markerText, textSubstr) {
			continue
		}
		return true
	}
	return false
}

func countUserMessageEvents(events []store.SessionEvent) int {
	n := 0
	for _, ev := range events {
		if ev.Type == "user_message" {
			n++
		}
	}
	return n
}

func quotaWaitErrorEvents(events []store.SessionEvent) []acp.AgentEvent {
	var out []acp.AgentEvent
	for _, ev := range events {
		if ev.Type != acp.EventTypeError {
			continue
		}
		agentEv, err := transcript.UnmarshalAgentEvent(ev.Content)
		if err != nil {
			continue
		}
		out = append(out, agentEv)
	}
	return out
}

func findTranscriptMarker(events []store.SessionEvent, kind string) (transcript.Marker, bool) {
	for _, ev := range events {
		if ev.Type != eventspkg.TranscriptMarkerCreated {
			continue
		}
		var agentEv acp.AgentEvent
		if err := json.Unmarshal([]byte(ev.Content), &agentEv); err != nil {
			continue
		}
		marker, ok := transcript.ParseMarker(agentEv.Raw)
		if ok && marker.Kind == kind {
			return marker, true
		}
	}
	return transcript.Marker{}, false
}

// assertExtensionTurn checks the turn that an extension reads for a session, live or stopped.
func assertExtensionTurn(t *testing.T, ctx context.Context, m *Manager, sessionID, wantTurnID, wantState string) {
	t.Helper()
	info, err := m.Status(ctx, sessionID)
	if err != nil {
		t.Fatalf("Status(%q) error = %v", sessionID, err)
	}
	turn, err := ReadExtensionSessionTurn(ctx, m, info)
	if err != nil || turn == nil || turn.ID != wantTurnID || turn.State != wantState {
		t.Fatalf("extension session turn = (%+v, %v), want %s turn %q", turn, err, wantState, wantTurnID)
	}
}

// Invariant: refusal before output replays once without duplicating user_message,
// refusal after partial output sends continue prompt with recent tool calls,
// silent turn persists wait row before cancel, and completed turn clears wait row.
func TestQuotaWaitRefusalReplayContinueAndCrashWindowIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should replay without duplicate user_message and emit waited marker on reopen (UT-034)", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(start)
		reopens := start.Add(112 * time.Minute)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		h, _ := newQuotaTestHarness(t, clock, pools, router)
		h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
		h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
		cleanupTestManager(t, h.manager)

		var promptCount atomic.Int32
		var mu sync.Mutex
		var seenMessages []string
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			n := promptCount.Add(1)
			mu.Lock()
			seenMessages = append(seenMessages, req.Message)
			mu.Unlock()
			ch := make(chan acp.AgentEvent, 4)
			if n == 1 {
				ch <- acp.AgentEvent{
					Type:      acp.EventTypeError,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Error:     "rate limited",
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
					},
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Text: "done after quota reopened", Timestamp: clock.Now(),
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Timestamp: clock.Now(),
			}
			close(ch)
			return ch, nil
		}

		ctx := testutil.Context(t)
		sess, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "it004-replay", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}

		stream, err := h.manager.Prompt(ctx, sess.ID, "ship the patch")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, stream)

		waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
		if err != nil || len(waits) != 1 || waits[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay {
			t.Fatalf("pending quota waits after refusal = (%+v, %v), want 1 replay row", waits, err)
		}
		waitInfo, waiting, err := h.manager.QuotaWaitForSession(ctx, sess.ID)
		if err != nil || !waiting || waitInfo == nil || waitInfo.State != QuotaWaitStateWaiting ||
			!waitInfo.MessageWaiting || waitInfo.Attempt != 1 {
			t.Fatalf("QuotaWaitForSession after replay refusal = (%+v, %t, %v), want waiting + message_waiting=true",
				waitInfo, waiting, err)
		}
		// An extension must not read a final result while the input of the turn still waits.
		assertExtensionTurn(t, ctx, h.manager, sess.ID, waits[0].QuotaWait.SourceTurnID, extensionTurnRunning)
		// With automatic resume off only a person can continue the wait, so the refusal is the result.
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: false,
		})
		assertExtensionTurn(t, ctx, h.manager, sess.ID, waits[0].QuotaWait.SourceTurnID, extensionTurnFailed)
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		assertExtensionTurn(t, ctx, h.manager, sess.ID, waits[0].QuotaWait.SourceTurnID, extensionTurnRunning)

		// Advance clock 1h 52m and open the pool.
		clock.Advance(112 * time.Minute)
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
		})
		h.manager.ProviderPoolChanged("claude")

		waitForCondition(t, "replay turn completes", func() bool {
			return promptCount.Load() == 2 && !sess.IsPrompting()
		})

		stored := readStoredEvents(t, sess)
		if got := countUserMessageEvents(stored); got != 1 {
			t.Fatalf("user_message count = %d, want 1 (no duplicate on replay)", got)
		}
		errEvs := quotaWaitErrorEvents(stored)
		if len(errEvs) != 1 || errEvs[0].ProviderError == nil || !errEvs[0].ProviderError.QuotaWait {
			t.Fatalf("stored refusal error events = %+v, want 1 event with provider_error.quota_wait=true", errEvs)
		}
		if !hasTranscriptMarker(stored, transcript.MarkerProviderQuotaWait, "Waited 1h 52m for quota, then continued") {
			t.Fatalf("expected waited marker with 'Waited 1h 52m for quota, then continued' in stored events")
		}
		// The parent of this session reads its result from the replay, not from the refused turn.
		replay, found, err := h.manager.inputQueue.QuotaWaitForSourceTurn(ctx, sess.ID, waits[0].QuotaWait.SourceTurnID)
		if err != nil || !found || replay.Status != store.SessionInputQueueStatusSent ||
			replay.TurnID == "" || replay.TurnID == waits[0].QuotaWait.SourceTurnID {
			t.Fatalf("replay row = (%+v, %t, %v), want a sent row with its own turn", replay, found, err)
		}
		receipt, found, err := h.manager.childTurnReceipt(ctx, sess.ID)
		if err != nil || !found || receipt.failed || receipt.turnID != replay.TurnID {
			t.Fatalf("child turn receipt = (%+v, %t, %v), want success on replay turn %q",
				receipt, found, err, replay.TurnID)
		}
		assertExtensionTurn(t, ctx, h.manager, sess.ID, replay.TurnID, extensionTurnCompleted)
		mu.Lock()
		msgs := slices.Clone(seenMessages)
		mu.Unlock()
		if len(msgs) != 2 || msgs[0] != "ship the patch" || msgs[1] != "ship the patch" {
			t.Fatalf("prompt messages = %#v, want original message replayed verbatim", msgs)
		}
	})

	t.Run("Should send continue prompt with recent tool calls after partial output (UT-034)", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(start)
		reopens := start.Add(20 * time.Minute)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		h, _ := newQuotaTestHarness(t, clock, pools, router)
		h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
		h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
		cleanupTestManager(t, h.manager)

		var promptCount atomic.Int32
		var mu sync.Mutex
		var continuePrompt string
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			n := promptCount.Add(1)
			ch := make(chan acp.AgentEvent, 8)
			if n == 1 {
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "starting migration", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeToolCall, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, ToolCallID: "tc-edit",
					Title: "update schema", Timestamp: clock.Now(),
				}.WithTool("edit_file", nil, false)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Error: "rate limited",
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
					},
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}
			mu.Lock()
			continuePrompt = req.Message
			mu.Unlock()
			ch <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Text: "continued cleanly", Timestamp: clock.Now(),
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Timestamp: clock.Now(),
			}
			close(ch)
			return ch, nil
		}

		ctx := testutil.Context(t)
		sess, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "it004-continue", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}

		stream, err := h.manager.Prompt(ctx, sess.ID, "migrate schema")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, stream)

		waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
		if err != nil || len(waits) != 1 || waits[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeContinue {
			t.Fatalf("pending waits = (%+v, %v), want 1 continue row", waits, err)
		}
		waitInfo, waiting, err := h.manager.QuotaWaitForSession(ctx, sess.ID)
		if err != nil || !waiting || waitInfo == nil || waitInfo.State != QuotaWaitStateWaiting ||
			waitInfo.MessageWaiting || waitInfo.Attempt != 1 {
			t.Fatalf("QuotaWaitForSession after continue refusal = (%+v, %t, %v), want waiting + message_waiting=false",
				waitInfo, waiting, err)
		}

		clock.Advance(20 * time.Minute)
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
		})
		h.manager.ProviderPoolChanged("claude")

		waitForCondition(t, "continue turn completes", func() bool {
			return promptCount.Load() == 2 && !sess.IsPrompting()
		})

		mu.Lock()
		gotPrompt := continuePrompt
		mu.Unlock()
		if !strings.HasPrefix(gotPrompt, quotaContinuePromptHeader) {
			t.Fatalf("continue prompt missing exact header: %q", gotPrompt)
		}
		if !strings.Contains(gotPrompt, "edit_file") || !strings.Contains(gotPrompt, quotaContinueUnknownResult) {
			t.Fatalf("continue prompt missing tool call / unknown result notice: %q", gotPrompt)
		}
	})

	t.Run(
		"Should clear wait row when a silent-checked turn still completes with a result (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(30 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			started := make(chan struct{})
			finish := make(chan struct{})
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				ch := make(chan acp.AgentEvent, 4)
				go func() {
					defer close(ch)
					close(started)
					<-finish
					ch <- acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Text: "completed despite slow upstream", Timestamp: clock.Now(),
					}
					ch <- acp.AgentEvent{
						Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Timestamp: clock.Now(),
					}
				}()
				return ch, nil
			}

			ctx := testutil.Context(t)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it004-crash-window", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			stream, err := h.manager.Prompt(ctx, sess.ID, "slow turn")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			<-started

			// Advance 3m so checkSilentQuotaTurn writes wait row before cancel, then let the turn finish cleanly.
			clock.Advance(3 * time.Minute)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, clock.Now())
			waitsBefore, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
			if err != nil || len(waitsBefore) != 1 {
				t.Fatalf("expected wait row written before cancel, got (%+v, %v)", waitsBefore, err)
			}

			close(finish)
			collectEvents(t, stream)

			waitsAfter, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
			if err != nil || len(waitsAfter) != 0 {
				t.Fatalf("expected completed turn to remove wait row, got (%+v, %v)", waitsAfter, err)
			}
		},
	)
}

// Invariant: multiple sessions waiting on the same pool resume oldest first with staggered release,
// and a new refusal during release stops remaining sessions in that pool.
func TestQuotaWaitMultiSessionPoolOrderAndStaggerIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should release waiting sessions oldest first and stop on refusal (UT-022)", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(start)
		reopens := start.Add(15 * time.Minute)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		h, _ := newQuotaTestHarness(t, clock, pools, router)
		h.manager.quotaGate.firstOutputTimeout = testutil.Scaled(t, quotaGateFirstOutputTimeout)
		h.manager.quotaGate.staggerSpacing = testutil.Scaled(t, quotaGateStaggerSpacing)
		cleanupTestManager(t, h.manager)

		var mu sync.Mutex
		refuseInitial := true
		var resumedOrder []string
		refuseOnSecondSession := false

		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			mu.Lock()
			initial := refuseInitial
			refuseSecond := refuseOnSecondSession
			mu.Unlock()
			ch := make(chan acp.AgentEvent, 4)
			if initial {
				ch <- acp.AgentEvent{
					Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Error: "rate limited",
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
					},
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}
			mu.Lock()
			resumedOrder = append(resumedOrder, req.Message)
			count := len(resumedOrder)
			mu.Unlock()
			if refuseSecond && count == 2 {
				pools.Set("claude", "", ProviderPoolState{
					Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
				})
				ch <- acp.AgentEvent{
					Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Error: "rate limited again",
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted again",
					},
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Text: "ok", Timestamp: clock.Now(),
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Timestamp: clock.Now(),
			}
			close(ch)
			return ch, nil
		}

		ctx := testutil.Context(t)
		sessions := make([]*Session, 3)
		for i := range 3 {
			s, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: fmt.Sprintf("it005-s%d", i+1), Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(%d) error = %v", i, err)
			}
			sessions[i] = s
			stream, err := h.manager.Prompt(ctx, s.ID, fmt.Sprintf("task-%d", i+1))
			if err != nil {
				t.Fatalf("Prompt(%d) error = %v", i, err)
			}
			collectEvents(t, stream)
			clock.Advance(time.Minute)
		}

		// Open pool: task-1 runs first, task-2 hits a refusal, task-3 must NOT be released while pool is waiting.
		mu.Lock()
		refuseInitial = false
		refuseOnSecondSession = true
		mu.Unlock()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
		})
		h.manager.ProviderPoolChanged("claude")

		waitForCondition(t, "first two sessions attempted in oldest-first order", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(resumedOrder) >= 2 && !sessions[0].IsPrompting() && !sessions[1].IsPrompting()
		})

		mu.Lock()
		gotOrder := slices.Clone(resumedOrder)
		mu.Unlock()
		if !slices.Equal(gotOrder, []string{"task-1", "task-2"}) {
			t.Fatalf("resumed order before second refusal = %v, want [task-1 task-2]", gotOrder)
		}
		waits3, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sessions[2].ID)
		if err != nil || len(waits3) != 1 {
			t.Fatalf("session 3 should still be waiting after session 2 refusal: (%+v, %v)", waits3, err)
		}

		// Reopen pool again -> task-3 resumes cleanly.
		mu.Lock()
		refuseOnSecondSession = false
		mu.Unlock()
		clock.Advance(10 * time.Minute)
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
		})
		h.manager.ProviderPoolChanged("claude")

		waitForCondition(t, "session 3 resumes after reopen", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return slices.Contains(resumedOrder, "task-3") && !sessions[2].IsPrompting()
		})
	})
}

// Invariant: daemon shutdown preserves quota wait rows, boot registers stopped sessions without
// starting processes until permit arrives, restart continuation ignores quota source_turn_id,
// auto_continue=false drops continue and keeps replay, and worker TTL shifts forward.
func TestQuotaWaitRestartRecoveryAndWorkerTTLIntegration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should recover shutdown quota waits on boot without eager launch and shift worker TTL (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(2 * time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond

			var promptCount atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				n := promptCount.Add(1)
				ch := make(chan acp.AgentEvent, 4)
				if n == 1 {
					ch <- acp.AgentEvent{
						Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Error: "rate limited",
						ProviderError: &acp.ProviderErrorDiagnostic{
							Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
						},
						Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "resumed after daemon restart", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			ttl := start.Add(10 * time.Minute)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-worker", Workspace: h.workspaceID,
				Lineage: &store.SessionLineage{
					TTLExpiresAt: &ttl,
				},
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			stream, err := h.manager.Prompt(ctx, sess.ID, "worker job")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			collectEvents(t, stream)

			waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
			if err != nil || len(waits) != 1 {
				t.Fatalf("pending waits before shutdown = (%+v, %v)", waits, err)
			}
			sourceTurnID := waits[0].QuotaWait.SourceTurnID

			// Daemon shutdown stops active sessions with CauseShutdown before releasing manager resources.
			if err := h.manager.StopWithCause(ctx, sess.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause() error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}
			waitsAfterShutdown, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waitsAfterShutdown) != 1 {
				t.Fatalf("wait rows after shutdown = (%+v, %v), want preserved", waitsAfterShutdown, err)
			}

			// Simulate daemon reboot with a fresh Manager over the same DB and homePaths.
			h.driver.mu.Lock()
			startsBeforeBoot := len(h.driver.startCalls)
			h.driver.mu.Unlock()

			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.SetWorkSignalSources(WorkSignalSource{
				Kind:   WorkSignalProviderQuota,
				Source: SignalSourceFunc(restarted.QuotaWorkSignals),
			})
			restarted.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			restarted.quotaGate.staggerSpacing = 10 * time.Millisecond
			cleanupTestManager(t, restarted)

			// Boot recovery while pool is still waiting must NOT start a provider process.
			restarted.recoverQuotaWaitSessionsForBoot(ctx)
			h.driver.mu.Lock()
			startsAfterBoot := len(h.driver.startCalls)
			h.driver.mu.Unlock()
			if startsAfterBoot != startsBeforeBoot {
				t.Fatalf("boot recovery started %d provider processes while pool was waiting, want 0",
					startsAfterBoot-startsBeforeBoot)
			}

			// Restart continuation must ignore a checkpoint matching the quota wait source_turn_id.
			storedMeta, err := restarted.readMetaWithContext(ctx, sess.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() error = %v", err)
			}
			if cp, ok, err := restarted.pendingRestartCheckpoint(ctx, &storedMeta); err != nil {
				t.Fatalf("pendingRestartCheckpoint() error = %v", err)
			} else if ok && cp.TurnID == sourceTurnID {
				t.Fatalf("pendingRestartCheckpoint() returned quota-owned source turn %q", sourceTurnID)
			}

			// Advance clock past original TTL (30m > 10m), open pool -> session reopens with shifted TTL and finishes.
			clock.Advance(30 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.ProviderPoolChanged("claude")

			waitForCondition(t, "restarted session reopens and completes turn", func() bool {
				if promptCount.Load() != 2 {
					return false
				}
				active, ok := restarted.Get(sess.ID)
				return ok && !active.IsPrompting()
			})

			reopened, ok := restarted.Get(sess.ID)
			if !ok {
				t.Fatal("expected reopened session to be active")
			}
			meta := reopened.Meta()
			wantTTL := ttl.Add(30 * time.Minute)
			if meta.Lineage == nil || meta.Lineage.TTLExpiresAt == nil || !meta.Lineage.TTLExpiresAt.Equal(wantTTL) {
				t.Fatalf("worker TTL after quota wait = %+v, want exact %v", meta.Lineage, wantTTL)
			}
		},
	)

	t.Run(
		"Should drop continue and keep replay on boot when session.restart.auto_continue is false (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			ws, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			ws.Config.Session.Restart.AutoContinue = false
			h.resolver.upsert(&ws)

			ctx := testutil.Context(t)
			sContinue, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-auto-off-continue", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			sReplay, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-auto-off-replay", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}

			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-cont", SessionID: sContinue.ID, Text: quotaContinuePromptHeader,
				TurnID: "turn-cont-resume", MessageID: "quota:t-cont", Mode: store.SessionInputQueueModeQueue,
				OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{
					RunID:    "run-cont",
					Metadata: json.RawMessage(`{"kind":"provider_quota_resume"}`),
				},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "t-cont",
					Provider: "claude", RouteID: "r1", WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-rep", SessionID: sReplay.ID, Text: "never-sent prompt",
				MessageID: "quota:t-rep", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-rep",
					Provider: "claude", RouteID: "r1", WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatal(err)
			}

			for _, ev := range []acp.AgentEvent{
				acp.AgentEvent{Type: acp.EventTypeUserMessage, Text: "never-sent prompt"}.WithMessageID("kept-message"),
				{Type: acp.EventTypeError, Error: "rate limited"},
			} {
				ev.SessionID, ev.TurnID, ev.Timestamp = sReplay.Info().ACPSessionID, "t-rep", start
				if err := h.manager.recordEvent(ctx, sReplay, ev); err != nil {
					t.Fatalf("recordEvent(%s) error = %v", ev.Type, err)
				}
			}
			assertExtensionTurn(t, ctx, h.manager, sReplay.ID, "t-rep", extensionTurnRunning)

			if err := h.manager.StopWithCause(ctx, sContinue.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(continue) error = %v", err)
			}
			if err := h.manager.StopWithCause(ctx, sReplay.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(replay) error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			cleanupTestManager(t, restarted)
			restarted.recoverQuotaWaitSessionsForBoot(ctx)

			contWaits, err := db.ListPendingQuotaWaitInputsForSession(ctx, sContinue.ID)
			if err != nil || len(contWaits) != 0 {
				t.Fatalf("continue waits after auto_continue=false boot = (%+v, %v), want 0", contWaits, err)
			}
			repWaits, err := db.ListPendingQuotaWaitInputsForSession(ctx, sReplay.ID)
			if err != nil || len(repWaits) != 1 {
				t.Fatalf("replay waits after auto_continue=false boot = (%+v, %v), want 1 kept", repWaits, err)
			}
			repInfo, repWaiting, err := restarted.QuotaWaitForSession(ctx, sReplay.ID)
			if err != nil || !repWaiting || repInfo == nil ||
				repInfo.State != QuotaWaitStateResumeOff || !repInfo.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession after auto_continue=false boot = (%+v, %t, %v), want resume_off + message_waiting=true",
					repInfo,
					repWaiting,
					err,
				)
			}
			if contInfo, contWaiting, err := restarted.QuotaWaitForSession(ctx, sContinue.ID); err != nil ||
				contWaiting || contInfo != nil {
				t.Fatalf("continue QuotaWaitForSession after auto_continue=false boot = (%+v, %t, %v), want nil",
					contInfo, contWaiting, err)
			}

			// Only a person can continue the kept message, so its readers get the refusal as the result.
			assertExtensionTurn(t, ctx, restarted, sReplay.ID, "t-rep", extensionTurnFailed)
			sender, err := restarted.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-auto-off-sender", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(sender) error = %v", err)
			}
			restarted.restartInputsHeld.Store(sender.ID, true)
			watches, err := NewReplyWatchService(db, restarted)
			if err != nil {
				t.Fatalf("NewReplyWatchService() error = %v", err)
			}
			watch := registerReplyTestWatch(t, h, db, sender, sReplay, "kept")
			if err := watches.Recover(ctx); err != nil {
				t.Fatalf("Recover() error = %v", err)
			}
			settled := requireReplyWatchState(t, db, watch.ID, store.ReplyWatchDelivered)
			if settled.Outcome != store.ReplyOutcomeFailed || settled.TurnID != "t-rep" {
				t.Fatalf("watch after auto_continue=false boot = %+v, want the failure of the refused turn", settled)
			}
		},
	)

	t.Run(
		"Should assign each interrupted turn to one recovery path before and after the wait row (UT-035, IT-016)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond

			var resumedMessages []string
			var resumeMu sync.Mutex
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				resumeMu.Lock()
				resumedMessages = append(resumedMessages, req.Message)
				resumeMu.Unlock()
				ch := make(chan acp.AgentEvent, 4)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "completed after crash recovery", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			// Session A: crash BEFORE the quota wait row (user_message recorded, no wait row, no terminal event).
			sBeforeRow, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-crash-before-row", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(before-row) error = %v", err)
			}
			if err := h.manager.recordRestartBoundary(sBeforeRow, promptRequest{
				turnID: "turn-crash-before-row",
			}); err != nil {
				t.Fatalf("recordRestartBoundary(before-row) error = %v", err)
			}
			if err := h.manager.recordEvent(ctx, sBeforeRow, acp.AgentEvent{
				Type:      acp.EventTypeUserMessage,
				SessionID: sBeforeRow.Info().ACPSessionID,
				TurnID:    "turn-crash-before-row",
				Text:      "work interrupted before row",
				Timestamp: start,
			}); err != nil {
				t.Fatalf("recordEvent(before-row) error = %v", err)
			}

			// Session B: crash AFTER the quota wait row and BEFORE recordEvent(error)
			// (user_message recorded + quota wait row persisted, NO error/done terminal event).
			sAfterRow, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-crash-after-row", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(after-row) error = %v", err)
			}
			if err := h.manager.recordRestartBoundary(sAfterRow, promptRequest{
				turnID: "turn-crash-after-row",
			}); err != nil {
				t.Fatalf("recordRestartBoundary(after-row) error = %v", err)
			}
			if err := h.manager.recordEvent(ctx, sAfterRow, acp.AgentEvent{
				Type:      acp.EventTypeUserMessage,
				SessionID: sAfterRow.Info().ACPSessionID,
				TurnID:    "turn-crash-after-row",
				Text:      "work interrupted after row",
				Timestamp: start,
			}); err != nil {
				t.Fatalf("recordEvent(after-row) error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-crash-after-row", SessionID: sAfterRow.ID, Text: "work interrupted after row",
				MessageID: "quota:turn-crash-after-row", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-crash-after-row",
					UserTurnID: "turn-crash-after-row", Provider: "claude", RouteID: "r1",
					WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(after-row) error = %v", err)
			}

			if err := h.manager.StopWithCause(ctx, sBeforeRow.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(before-row) error = %v", err)
			}
			if err := h.manager.StopWithCause(ctx, sAfterRow.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(after-row) error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			h.driver.mu.Lock()
			startsBeforeBoot := len(h.driver.startCalls)
			h.driver.mu.Unlock()

			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			restarted.quotaGate.staggerSpacing = 10 * time.Millisecond
			cleanupTestManager(t, restarted)

			infos, err := restarted.ListAll(ctx)
			if err != nil {
				t.Fatalf("ListAll() error = %v", err)
			}
			if err := restarted.CaptureRestartInterruptions(ctx, infos); err != nil {
				t.Fatalf("CaptureRestartInterruptions() error = %v", err)
			}

			// Crash before row -> restart recovery owns the turn.
			metaBefore, err := restarted.readMetaWithContext(ctx, sBeforeRow.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext(before-row) error = %v", err)
			}
			cpBefore, pendingBefore, err := restarted.pendingRestartCheckpoint(ctx, &metaBefore)
			if err != nil || !pendingBefore || cpBefore.TurnID != "turn-crash-before-row" {
				t.Fatalf(
					"crash-before-row pendingRestartCheckpoint = (%+v, %t, %v), want pending turn-crash-before-row",
					cpBefore,
					pendingBefore,
					err,
				)
			}
			if settledBefore, sErr := restarted.RestartInterruptionSettled(ctx, sBeforeRow.ID); sErr != nil ||
				settledBefore {
				t.Fatalf("crash-before-row RestartInterruptionSettled = (%t, %v), want false", settledBefore, sErr)
			}

			// Crash after row and before event -> restart recovery ignores the turn even without a terminal event.
			metaAfter, err := restarted.readMetaWithContext(ctx, sAfterRow.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext(after-row) error = %v", err)
			}
			if cpAfter, pendingAfter, pErr := restarted.pendingRestartCheckpoint(ctx, &metaAfter); pErr != nil ||
				pendingAfter {
				t.Fatalf("crash-after-row pendingRestartCheckpoint = (%+v, %t, %v), want false",
					cpAfter, pendingAfter, pErr)
			}
			if settledAfter, sErr := restarted.RestartInterruptionSettled(ctx, sAfterRow.ID); sErr != nil ||
				!settledAfter {
				t.Fatalf("crash-after-row RestartInterruptionSettled = (%t, %v), want true", settledAfter, sErr)
			}

			// Boot recovery registers sAfterRow without eager launch while pool is waiting.
			restarted.recoverQuotaWaitSessionsForBoot(ctx)
			h.driver.mu.Lock()
			startsAfterBoot := len(h.driver.startCalls)
			h.driver.mu.Unlock()
			if startsAfterBoot != startsBeforeBoot {
				t.Fatalf("boot recovery started %d processes while pool waiting, want 0",
					startsAfterBoot-startsBeforeBoot)
			}

			// Opening the pool reopens sAfterRow and replays its original prompt cleanly once.
			clock.Advance(30 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.ProviderPoolChanged("claude")
			waitForCondition(t, "crash-after-row session reopens and completes", func() bool {
				resumeMu.Lock()
				done := slices.Contains(resumedMessages, "work interrupted after row")
				resumeMu.Unlock()
				active, ok := restarted.Get(sAfterRow.ID)
				return done && ok && !active.IsPrompting()
			})
			resumeMu.Lock()
			defer resumeMu.Unlock()
			if len(resumedMessages) != 1 || resumedMessages[0] != "work interrupted after row" {
				t.Fatalf("unexpected recovery prompts: %q", resumedMessages)
			}
		},
	)

	t.Run(
		"Should propagate error and refuse restart continuation when quota source-turn read fails (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			pools := newMutableTestProviderPools()
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-source-turn-read-err", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if err := h.manager.recordRestartBoundary(sess, promptRequest{
				turnID: "turn-read-err",
			}); err != nil {
				t.Fatalf("recordRestartBoundary() error = %v", err)
			}
			if err := h.manager.recordEvent(ctx, sess, acp.AgentEvent{
				Type:      acp.EventTypeUserMessage,
				SessionID: sess.Info().ACPSessionID,
				TurnID:    "turn-read-err",
				Text:      "work with unreadable quota store",
				Timestamp: start,
			}); err != nil {
				t.Fatalf("recordEvent() error = %v", err)
			}
			if err := h.manager.StopWithCause(ctx, sess.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause() error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			readErr := errors.New("sqlite quota wait read failed")
			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			cleanupTestManager(t, restarted)
			failingQueue, err := inputqueue.New(
				&failingQuotaWaitInputStore{GlobalDB: db, hasSourceTurnErr: readErr},
				inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
				inputqueue.WithClock(clock.Now),
			)
			if err != nil {
				t.Fatalf("inputqueue.New() error = %v", err)
			}
			restarted.inputQueue = failingQueue

			infos, err := restarted.ListAll(ctx)
			if err != nil {
				t.Fatalf("ListAll() error = %v", err)
			}
			if err := restarted.CaptureRestartInterruptions(ctx, infos); !errors.Is(err, readErr) {
				t.Fatalf("CaptureRestartInterruptions() error = %v, want %v", err, readErr)
			}
			if settled, sErr := restarted.RestartInterruptionSettled(ctx, sess.ID); sErr != nil || !settled {
				t.Fatalf("RestartInterruptionSettled() after read failure = (%t, %v), want (true, nil)", settled, sErr)
			}

			// Even if an interruption event already existed, pendingRestartCheckpoint must return the read error
			// instead of starting a duplicate restart continuation.
			meta, err := restarted.readMetaWithContext(ctx, sess.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() error = %v", err)
			}
			if err := restarted.appendRestartEvent(
				ctx,
				&meta,
				restartInterruptedEvent,
				restartCheckpointFromMeta(&meta, "turn-read-err"),
				"Interrupted by CompozyOS restart.",
			); err != nil {
				t.Fatalf("appendRestartEvent() error = %v", err)
			}
			if _, pending, pErr := restarted.pendingRestartCheckpoint(
				ctx,
				&meta,
			); pending ||
				!errors.Is(pErr, readErr) {
				t.Fatalf("pendingRestartCheckpoint() = (pending=%t, err=%v), want (false, %v)",
					pending, pErr, readErr)
			}
		},
	)

	t.Run(
		"Should preserve waiting worker and gate registration when pending quota wait read fails (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(2 * time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond

			var promptCount atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				n := promptCount.Add(1)
				ch := make(chan acp.AgentEvent, 4)
				if n == 1 {
					ch <- acp.AgentEvent{
						Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Error: "rate limited",
						ProviderError: &acp.ProviderErrorDiagnostic{
							Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
						},
						Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "worker resumed after transient read failure", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			parent, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-parent-read-err", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(parent) error = %v", err)
			}
			worker, err := h.manager.Spawn(ctx, &SpawnOpts{
				ParentSessionID: parent.ID,
				AgentName:       "coder",
				Name:            "it006-worker-read-err",
				TTL:             10 * time.Minute,
			})
			if err != nil {
				t.Fatalf("Spawn() error = %v", err)
			}
			stream, err := h.manager.Prompt(ctx, worker.ID, "worker quota job")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			collectEvents(t, stream)

			readErr := errors.New("sqlite pending quota wait read failed")
			failingQueue, err := inputqueue.New(
				&failingQuotaWaitInputStore{GlobalDB: db, pendingWaitsErr: readErr},
				inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
				inputqueue.WithClock(clock.Now),
			)
			if err != nil {
				t.Fatalf("inputqueue.New() error = %v", err)
			}

			// 1. StopWithSpawnTTL must return the store error and keep the worker active.
			workingQueue := h.manager.inputQueue
			h.manager.inputQueue = failingQueue
			clock.Advance(30 * time.Minute)
			if err := h.manager.StopWithSpawnTTL(
				ctx, worker.ID, "spawn_reaper:ttl_expired",
			); !errors.Is(err, readErr) {
				t.Fatalf("StopWithSpawnTTL() error = %v, want %v", err, readErr)
			}
			if live, ok := h.manager.Get(worker.ID); !ok || live.Info().State != StateActive {
				t.Fatalf("worker stopped despite pending quota wait read error: ok=%t", ok)
			}
			h.manager.inputQueue = workingQueue

			if err := h.manager.StopWithCause(ctx, worker.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(worker) error = %v", err)
			}
			if err := h.manager.StopWithCause(ctx, parent.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(parent) error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			restarted.quotaGate.staggerSpacing = 10 * time.Millisecond
			cleanupTestManager(t, restarted)
			restarted.recoverQuotaWaitSessionsForBoot(ctx)

			restartedGoodQueue := restarted.inputQueue
			restarted.inputQueue = failingQueue

			// 2 & 4. Restart qualification returns the error; prompt receipt does not treat the worker as expired.
			meta, err := restarted.readMetaWithContext(ctx, worker.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() error = %v", err)
			}
			if reason, skipErr := restarted.restartSpawnSkipReason(ctx, &meta); reason != "" ||
				!errors.Is(skipErr, readErr) {
				t.Fatalf("restartSpawnSkipReason() = (%q, %v), want (\"\", %v)", reason, skipErr, readErr)
			}
			if restarted.childShutdownRequiresOperator(ctx, &meta) {
				t.Fatal("childShutdownRequiresOperator() = true on quota read error, want false")
			}

			// 3. Reopen returns false on read error while preserving gate registration for a later pass.
			if restarted.reopenStoppedQuotaWaitSessionWithPermit(ctx, worker.ID, nil) {
				t.Fatal("reopenStoppedQuotaWaitSessionWithPermit() = true on quota read error, want false")
			}
			restarted.quotaGate.mu.Lock()
			_, stillRegistered := restarted.quotaGate.sessions[worker.ID]
			restarted.quotaGate.mu.Unlock()
			if !stillRegistered {
				t.Fatal(
					"reopenStoppedQuotaWaitSessionWithPermit() unregistered session after temporary store read error",
				)
			}

			// Clearing the transient read error and firing ProviderPoolChanged reopens and completes the worker.
			restarted.inputQueue = restartedGoodQueue
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.ProviderPoolChanged("claude")
			waitForCondition(t, "worker reopens and completes after transient read error clears", func() bool {
				if promptCount.Load() != 2 {
					return false
				}
				active, ok := restarted.Get(worker.ID)
				return ok && !active.IsPrompting()
			})
		},
	)

	t.Run(
		"Should retry failed shutdown reopen via gate timer without pool change and without blocking peer session",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			var firstPrompts, peerPrompts atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				ch := make(chan acp.AgentEvent, 4)
				switch {
				case strings.Contains(req.Message, "first reopen job"):
					if firstPrompts.Add(1) == 1 {
						ch <- acp.AgentEvent{
							Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
							TurnID: req.TurnID, Error: "rate limited",
							ProviderError: &acp.ProviderErrorDiagnostic{
								Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
							},
							Timestamp: clock.Now(),
						}
						close(ch)
						return ch, nil
					}
					ch <- acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Text: "first recovered via timer", Timestamp: clock.Now(),
					}
				case strings.Contains(req.Message, "peer reopen job"):
					if peerPrompts.Add(1) == 1 {
						ch <- acp.AgentEvent{
							Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
							TurnID: req.TurnID, Error: "rate limited",
							ProviderError: &acp.ProviderErrorDiagnostic{
								Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
							},
							Timestamp: clock.Now(),
						}
						close(ch)
						return ch, nil
					}
					ch <- acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Text: "peer recovered immediately", Timestamp: clock.Now(),
					}
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			sFirst, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-reopen-first", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(first) error = %v", err)
			}
			stream1, err := h.manager.Prompt(ctx, sFirst.ID, "first reopen job")
			if err != nil {
				t.Fatalf("Prompt(first) error = %v", err)
			}
			collectEvents(t, stream1)

			clock.Advance(time.Minute)
			sPeer, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-reopen-peer", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(peer) error = %v", err)
			}
			stream2, err := h.manager.Prompt(ctx, sPeer.ID, "peer reopen job")
			if err != nil {
				t.Fatalf("Prompt(peer) error = %v", err)
			}
			collectEvents(t, stream2)

			if err := h.manager.StopWithCause(ctx, sFirst.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(first) error = %v", err)
			}
			if err := h.manager.StopWithCause(ctx, sPeer.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause(peer) error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			restarted.quotaGate.staggerSpacing = 10 * time.Millisecond
			restarted.quotaGate.repeatWait = func(attempt int) time.Duration {
				if attempt <= 1 {
					return 0
				}
				return 15 * time.Millisecond
			}
			cleanupTestManager(t, restarted)
			restarted.recoverQuotaWaitSessionsForBoot(ctx)

			var firstFailCount atomic.Int32
			hookedQueue, err := inputqueue.New(
				&failingQuotaWaitInputStore{
					GlobalDB: db,
					pendingWaitsHook: func(sessionID string) error {
						if sessionID == sFirst.ID && firstFailCount.Add(1) == 1 {
							return errors.New("transient sqlite busy on reopen")
						}
						return nil
					},
				},
				inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
				inputqueue.WithClock(clock.Now),
			)
			if err != nil {
				t.Fatalf("inputqueue.New() error = %v", err)
			}
			restarted.inputQueue = hookedQueue

			// Pool opens once; sFirst fails its first reopen while sPeer proceeds without waiting.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.ProviderPoolChanged("claude")

			waitForCondition(t, "peer completes without waiting for failed first reopen", func() bool {
				activePeer, ok := restarted.Get(sPeer.ID)
				if !ok || activePeer.IsPrompting() || peerPrompts.Load() != 2 {
					return false
				}
				restarted.quotaGate.mu.Lock()
				defer restarted.quotaGate.mu.Unlock()
				key, reg := restarted.quotaGate.sessions[sFirst.ID]
				pool := restarted.quotaGate.pools[key]
				return reg && restarted.quotaGate.reopenFailures[sFirst.ID] == 1 &&
					pool != nil && pool.releaseTimer != nil
			})

			// Failed reopen must not increment durable row Attempt.
			waitsBeforeRetry, err := db.ListPendingQuotaWaitInputsForSession(ctx, sFirst.ID)
			if err != nil || len(waitsBeforeRetry) != 1 || waitsBeforeRetry[0].QuotaWait == nil ||
				waitsBeforeRetry[0].QuotaWait.Attempt != 1 {
				t.Fatalf("durable wait row after failed reopen = (%+v, %v), want Attempt=1", waitsBeforeRetry, err)
			}

			// Advance injected clock past reopenNotBefore without calling ProviderPoolChanged again.
			clock.Advance(time.Minute)
			waitForCondition(t, "first session reopens on second pass via gate timer and sends row once", func() bool {
				activeFirst, ok := restarted.Get(sFirst.ID)
				return ok && !activeFirst.IsPrompting() && firstPrompts.Load() == 2
			})

			restarted.quotaGate.mu.Lock()
			remainingFailures := restarted.quotaGate.reopenFailures[sFirst.ID]
			restarted.quotaGate.mu.Unlock()
			if remainingFailures != 0 {
				t.Fatalf("reopenFailures after successful reopen = %d, want 0", remainingFailures)
			}
			if left, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, sFirst.ID); qErr != nil || len(left) != 0 {
				t.Fatalf("pending waits after timer reopen = (%+v, %v), want 0", left, qErr)
			}
			reopenedFirst, ok := restarted.Get(sFirst.ID)
			if !ok {
				t.Fatal("expected reopened first session to be active")
			}
			if got := countUserMessageEvents(readStoredEvents(t, reopenedFirst)); got != 1 {
				t.Fatalf("user_message count on reopened session = %d, want 1", got)
			}
		},
	)

	t.Run(
		"Should stop automatic reopen timer after quotaGateMaxRefusals failures while keeping registration and row",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			var promptCount atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				ch := make(chan acp.AgentEvent, 4)
				if promptCount.Add(1) == 1 {
					ch <- acp.AgentEvent{
						Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Error: "rate limited",
						ProviderError: &acp.ProviderErrorDiagnostic{
							Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
						},
						Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "reopened on later pool change", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-reopen-limit", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			stream, err := h.manager.Prompt(ctx, sess.ID, "limit reopen job")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			collectEvents(t, stream)

			if err := h.manager.StopWithCause(ctx, sess.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause() error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			restarted.quotaGate.staggerSpacing = 10 * time.Millisecond
			restarted.quotaGate.repeatWait = func(attempt int) time.Duration {
				if attempt <= 1 {
					return 0
				}
				return 15 * time.Millisecond
			}
			cleanupTestManager(t, restarted)
			restarted.recoverQuotaWaitSessionsForBoot(ctx)

			waitsAtBoot, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waitsAtBoot) != 1 || waitsAtBoot[0].QuotaWait == nil {
				t.Fatalf("durable wait row after boot = (%+v, %v), want 1", waitsAtBoot, err)
			}
			refusedTurnID := waitsAtBoot[0].QuotaWait.SourceTurnID
			assertExtensionTurn(t, ctx, restarted, sess.ID, refusedTurnID, extensionTurnRunning)

			catalog, cancelCatalog, err := restarted.SubscribeSessionCatalogEvents(ctx,
				CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true})
			if err != nil {
				t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
			}
			defer cancelCatalog()
			waitForCatalogUpsert := func(label string) {
				t.Helper()
				deadline := time.NewTimer(5 * time.Second)
				defer deadline.Stop()
				for {
					select {
					case ev := <-catalog:
						if ev.Kind == CatalogEventUpserted && ev.SessionID == sess.ID {
							return
						}
					case <-deadline.C:
						t.Fatalf("timed out waiting for catalog upsert (%s) for %s", label, sess.ID)
					}
				}
			}

			var failReopen atomic.Bool
			failReopen.Store(true)
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				if failReopen.Load() && opts.CompozySessionID == sess.ID {
					return nil, errors.New("agent runtime unavailable on reopen")
				}
				acpSessionID := fmt.Sprintf("acp-%d", sequence)
				if opts.ResumeSessionID != "" {
					acpSessionID = opts.ResumeSessionID
				}
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID), nil
			}

			// Open pool once and step through all quotaGateMaxRefusals failed reopens via injected clock.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.OnProviderProxyChange("claude")

			for want := 1; want <= quotaGateMaxRefusals; want++ {
				waitForCondition(t, fmt.Sprintf("reopen failure %d recorded", want), func() bool {
					restarted.quotaGate.mu.Lock()
					defer restarted.quotaGate.mu.Unlock()
					return restarted.quotaGate.reopenFailures[sess.ID] == want
				})
				if want < quotaGateMaxRefusals {
					restarted.quotaGate.mu.Lock()
					key := restarted.quotaGate.sessions[sess.ID]
					pool := restarted.quotaGate.pools[key]
					hasTimer := pool != nil && pool.releaseTimer != nil
					restarted.quotaGate.mu.Unlock()
					if !hasTimer {
						t.Fatalf("reopen failure %d did not arm pool release timer", want)
					}
					if want == quotaGateMaxRefusals-1 {
						for draining := true; draining; {
							select {
							case <-catalog:
							default:
								draining = false
							}
						}
					}
					clock.Advance(time.Minute)
				}
			}

			// At the limit, timer stops, registration stays paused, durable row stays untouched,
			// QuotaWaitForSession reports attempts_ended, and the non-live session view refreshes.
			waitForCatalogUpsert("reopen paused -> attempts_ended")
			restarted.quotaGate.mu.Lock()
			key, stillRegistered := restarted.quotaGate.sessions[sess.ID]
			_, hasPermit := restarted.quotaGate.permits[sess.ID]
			pool := restarted.quotaGate.pools[key]
			var paused, timerActive bool
			if pool != nil {
				if ge := pool.entries[sess.ID]; ge != nil {
					paused = ge.reopenPaused
				}
				timerActive = pool.releaseTimer != nil
			}
			restarted.quotaGate.mu.Unlock()
			if !stillRegistered || hasPermit || !paused || timerActive {
				t.Fatalf(
					"gate state at reopen limit = (registered=%t permit=%t paused=%t timer=%t), want (true, false, true, false)",
					stillRegistered,
					hasPermit,
					paused,
					timerActive,
				)
			}
			waitPaused, okPaused, err := restarted.QuotaWaitForSession(ctx, sess.ID)
			if err != nil || !okPaused || waitPaused == nil ||
				waitPaused.State != QuotaWaitStateAttemptsEnded || waitPaused.Until != nil ||
				!waitPaused.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession(reopen paused) = (%+v, %t, %v), want attempts_ended until=nil message_waiting=true",
					waitPaused,
					okPaused,
					err,
				)
			}
			infoPaused, err := restarted.Status(ctx, sess.ID)
			if err != nil || infoPaused.QuotaWait == nil ||
				infoPaused.QuotaWait.State != QuotaWaitStateAttemptsEnded ||
				BadgeForInfo(infoPaused) == BadgeWaiting {
				t.Fatalf(
					"Status(reopen paused) = (quotaWait=%+v badge=%q err=%v), want attempts_ended without Waiting",
					infoPaused.QuotaWait, BadgeForInfo(infoPaused), err,
				)
			}
			waitsAtLimit, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waitsAtLimit) != 1 || waitsAtLimit[0].QuotaWait == nil ||
				waitsAtLimit[0].QuotaWait.Attempt != 1 {
				t.Fatalf("durable wait row at reopen limit = (%+v, %v), want preserved Attempt=1", waitsAtLimit, err)
			}
			assertExtensionTurn(t, ctx, restarted, sess.ID, refusedTurnID, extensionTurnFailed)

			// A refusal of a peer session must NOT reset the paused reopen state of its peers.
			peerSess, err := restarted.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it006-reopen-peer-refusal", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(peer) error = %v", err)
			}
			peerTurn := newPromptTurnDispatchState(peerSess, "turn-peer-refusal-1", TurnSourceUser, "peer work")
			restarted.applyQuotaRefusalPlan(ctx, peerTurn, &quotaRefusalPlan{
				routed:        true,
				key:           makeQuotaGateKey("r1", "claude", ""),
				pool:          ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true},
				now:           clock.Now(),
				attempt:       1,
				waitStartedAt: clock.Now(),
				mode:          store.SessionInputQuotaWaitModeReplay,
				entryID:       "peer-refusal-entry-1",
				rowWritten:    true,
				rowCreated:    true,
			})
			restarted.unregisterQuotaGateSession(peerSess.ID)
			restarted.quotaGate.mu.Lock()
			peerRefusalFailures := restarted.quotaGate.reopenFailures[sess.ID]
			peerRefusalPaused := false
			if p := restarted.quotaGate.pools[restarted.quotaGate.sessions[sess.ID]]; p != nil &&
				p.entries[sess.ID] != nil {
				peerRefusalPaused = p.entries[sess.ID].reopenPaused
			}
			restarted.quotaGate.mu.Unlock()
			if !peerRefusalPaused || peerRefusalFailures != quotaGateMaxRefusals {
				t.Fatalf(
					"peer refusal reset paused reopen state: paused=%t failures=%d, want (true, %d)",
					peerRefusalPaused, peerRefusalFailures, quotaGateMaxRefusals,
				)
			}

			// Shutdown cancel must not count or arm a timer.
			shutCtx, cancelShut := context.WithCancel(ctx)
			cancelShut()
			restarted.handleQuotaReopenFailure(shutCtx, sess.ID, "resume", ErrDaemonShuttingDown)
			restarted.quotaGate.mu.Lock()
			failuresAfterShut := restarted.quotaGate.reopenFailures[sess.ID]
			restarted.quotaGate.mu.Unlock()
			if failuresAfterShut != quotaGateMaxRefusals {
				t.Fatalf(
					"shutdown cancel changed reopenFailures to %d, want %d",
					failuresAfterShut,
					quotaGateMaxRefusals,
				)
			}

			// A real proxy/pool change resets the pause, returns the state to waiting, and refreshes the
			// non-live session view.
			for draining := true; draining; {
				select {
				case <-catalog:
				default:
					draining = false
				}
			}
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			restarted.OnProviderProxyChange("claude")
			waitForCatalogUpsert("pool change -> waiting")
			waitReset, okReset, err := restarted.QuotaWaitForSession(ctx, sess.ID)
			if err != nil || !okReset || waitReset == nil || waitReset.State != QuotaWaitStateWaiting {
				t.Fatalf("QuotaWaitForSession(after pool reset) = (%+v, %t, %v), want waiting", waitReset, okReset, err)
			}
			// The pool change writes no session file, so a cached result would still be failed here.
			assertExtensionTurn(t, ctx, restarted, sess.ID, refusedTurnID, extensionTurnRunning)
			infoReset, err := restarted.Status(ctx, sess.ID)
			if err != nil || infoReset.QuotaWait == nil || infoReset.QuotaWait.State != QuotaWaitStateWaiting ||
				BadgeForInfo(infoReset) != BadgeWaiting {
				t.Fatalf(
					"Status(after pool reset) = (quotaWait=%+v badge=%q err=%v), want waiting + Waiting badge",
					infoReset.QuotaWait, BadgeForInfo(infoReset), err,
				)
			}

			// After outage clears and pool opens, a real proxy/pool change starts the preserved session and completes once.
			failReopen.Store(false)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.OnProviderProxyChange("claude")
			waitForCondition(t, "preserved session reopens on subsequent pool change", func() bool {
				active, ok := restarted.Get(sess.ID)
				return ok && !active.IsPrompting() && promptCount.Load() == 2
			})
			if left, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); qErr != nil || len(left) != 0 {
				t.Fatalf("pending waits after later pool change reopen = (%+v, %v), want 0", left, qErr)
			}
		},
	)

	t.Run("Should continue a replay that a daemon restart interrupted exactly once (UT-035)", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(start)
		reopens := start.Add(time.Hour)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		// The stop must join the interrupted turn, so the short grace of the harness is not sufficient.
		h, db := newQuotaTestHarness(t, clock, pools, router,
			WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace))

		var mu sync.Mutex
		var prompts []acp.PromptRequest
		holdReplay := restartPromptUntilProcessExit(t)
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			mu.Lock()
			prompts = append(prompts, req)
			n := len(prompts)
			mu.Unlock()
			if n == 2 {
				return holdReplay(proc, req)
			}
			ch := make(chan acp.AgentEvent, 1)
			event := acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID, TurnID: req.TurnID, Timestamp: clock.Now(),
			}
			if n == 1 {
				event.Type, event.Error = acp.EventTypeError, "rate limited"
				event.ProviderError = &acp.ProviderErrorDiagnostic{
					Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
				}
			}
			ch <- event
			close(ch)
			return ch, nil
		}
		sentPrompts := func() []acp.PromptRequest {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(prompts)
		}

		ctx := testutil.Context(t)
		sess, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "replay-interrupted", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		stream, err := h.manager.Prompt(ctx, sess.ID, "finish the migration")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, stream)

		clock.Advance(time.Hour)
		pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
		h.manager.ProviderPoolChanged("claude")
		var replayTurn string
		waitForCondition(t, "replay turn runs with its sent receipt", func() bool {
			sent := sentPrompts()
			if len(sent) != 2 {
				return false
			}
			replayTurn = sent[1].TurnID
			row, found, rowErr := db.GetQuotaWaitForSourceTurn(ctx, sess.ID, sent[0].TurnID)
			return rowErr == nil && found && row.Status == store.SessionInputQueueStatusSent &&
				row.TurnID == replayTurn
		})

		if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
			t.Fatalf("PrepareDaemonShutdown() error = %v", err)
		}
		if err := h.manager.StopWithCause(ctx, sess.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatalf("StopWithCause() error = %v", err)
		}
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		restarted := newManagerWithHarness(t, h,
			WithSessionCatalog(db),
			WithSessionInputQueueStore(db),
			WithSessionPromptAdmissionStore(db),
			WithNow(clock.Now),
			WithProviderPools(pools),
			WithProviderProxy(router),
		)
		cleanupTestManager(t, restarted)
		meta, err := restarted.readMetaWithContext(ctx, sess.ID)
		if err != nil {
			t.Fatalf("readMetaWithContext() error = %v", err)
		}
		checkpoint, pending, err := restarted.pendingRestartCheckpoint(ctx, &meta)
		if err != nil || !pending || checkpoint.TurnID != replayTurn {
			t.Fatalf("pending restart checkpoint = (%+v, %t, %v), want replay turn %q",
				checkpoint, pending, err, replayTurn)
		}
		if resumed, err := restarted.ResumeInterruptedSession(ctx, sess.ID); err != nil || !resumed {
			t.Fatalf("ResumeInterruptedSession() = (%t, %v), want the replay continued", resumed, err)
		}
		waitForCondition(t, "restart continuation completes", func() bool {
			active, ok := restarted.Get(sess.ID)
			return len(sentPrompts()) == 3 && ok && !active.IsPrompting()
		})
		if message := sentPrompts()[2].Message; !strings.Contains(message, restartContinueMessage) {
			t.Fatalf("continuation prompt = %q, want the restart continuation", message)
		}
		if resumed, err := restarted.ResumeInterruptedSession(ctx, sess.ID); err != nil || resumed {
			t.Fatalf("repeated ResumeInterruptedSession() = (%t, %v), want no second continuation", resumed, err)
		}
	})

	t.Run(
		"Should recover quota waits after abrupt exit for bound, released, stopping, and starting sessions (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond

			var refused atomic.Bool
			refused.Store(true)
			var mu sync.Mutex
			completed := make(map[string]int)
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				ch := make(chan acp.AgentEvent, 4)
				if refused.Load() {
					ch <- acp.AgentEvent{
						Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Error: "rate limited",
						ProviderError: &acp.ProviderErrorDiagnostic{
							Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
						},
						Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				mu.Lock()
				completed[req.Message]++
				mu.Unlock()
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "recovered after crash", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			sBound, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "crash-bound", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			sReleased, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "crash-released", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			sStopping, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "crash-stopping-daemon", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			sStarting, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "crash-starting", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			for _, pair := range []struct {
				id  string
				msg string
			}{
				{sBound.ID, "crash-bound-msg"},
				{sReleased.ID, "crash-released-msg"},
				{sStopping.ID, "crash-stopping-msg"},
				{sStarting.ID, "crash-starting-msg"},
			} {
				stream, pErr := h.manager.Prompt(ctx, pair.id, pair.msg)
				if pErr != nil {
					t.Fatalf("Prompt(%s) error = %v", pair.id, pErr)
				}
				collectEvents(t, stream)
			}

			// Release idle runtime on sReleased before simulating abrupt exit.
			sReleased.mu.RLock()
			progress := sReleased.supervisionProgressAt
			sReleased.mu.RUnlock()
			if err := h.manager.releaseIdleRuntime(ctx, sReleased, progress); err != nil {
				t.Fatalf("releaseIdleRuntime() error = %v", err)
			}

			// Snapshot pre-shutdown metadata, then stop h.manager cleanly to avoid leaked goroutines.
			boundMeta, err := h.manager.readMetaWithContext(ctx, sBound.ID)
			if err != nil {
				t.Fatal(err)
			}
			releasedMeta, err := h.manager.readMetaWithContext(ctx, sReleased.ID)
			if err != nil {
				t.Fatal(err)
			}
			stoppingMeta, err := h.manager.readMetaWithContext(ctx, sStopping.ID)
			if err != nil {
				t.Fatal(err)
			}
			startingMeta, err := h.manager.readMetaWithContext(ctx, sStarting.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("h.manager.Shutdown() error = %v", err)
			}

			pidStarted, err := procutil.StartedAt(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			exitedAt := pidStarted.Add(-time.Hour)
			// (a) Bound process record whose process already exited (power loss / crash).
			boundMeta.State = string(StateActive)
			boundMeta.RuntimeStatus = store.SessionRuntimeReady
			boundMeta.StopReason = nil
			boundMeta.StopActor = ""
			boundMeta.StopDetail = ""
			boundMeta.Failure = nil
			boundMeta.Liveness = &store.SessionLivenessMeta{
				SubprocessPID: os.Getpid(), SubprocessStartedAt: &exitedAt,
			}
			// (b) Released idle runtime active at abrupt exit.
			releasedMeta.State = string(StateActive)
			releasedMeta.RuntimeStatus = store.SessionRuntimeUnbound
			releasedMeta.StopReason = nil
			releasedMeta.StopActor = ""
			releasedMeta.StopDetail = ""
			releasedMeta.Failure = nil
			// (c) Interrupted explicit non-restart daemon stop left in StateStopping.
			stoppingMeta.State = string(StateStopping)
			stoppingMeta.StopVerificationFailed = true
			stoppingMeta.StopReason = new(store.StopUserCanceled)
			stoppingMeta.StopActor = stopActorDaemon
			stoppingMeta.StopDetail = daemonStoppedDetail
			stoppingMeta.Failure = nil
			stoppingMeta.Liveness = &store.SessionLivenessMeta{
				SubprocessPID: os.Getpid(), SubprocessStartedAt: &exitedAt,
			}

			// (d) Reopen for quota that the crash interrupted before the agent was ready.
			startingMeta.State = string(StateStarting)
			startingMeta.StopReason = nil
			startingMeta.StopActor = ""
			startingMeta.StopDetail = ""
			startingMeta.Failure = nil
			startingMeta.Liveness = &store.SessionLivenessMeta{
				SubprocessPID: os.Getpid(), SubprocessStartedAt: &exitedAt,
			}

			for _, m := range []*store.SessionMeta{&boundMeta, &releasedMeta, &stoppingMeta, &startingMeta} {
				metaPath := store.SessionMetaFile(filepath.Join(h.manager.homePaths.SessionsDir, m.ID))
				if err := store.WriteSessionMeta(metaPath, m); err != nil {
					t.Fatalf("WriteSessionMeta(%s) error = %v", m.ID, err)
				}
				if err := h.manager.persistRecoveryCatalog(ctx, m); err != nil {
					t.Fatalf("persistRecoveryCatalog(%s) error = %v", m.ID, err)
				}
			}

			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			restarted.quotaGate.staggerSpacing = 10 * time.Millisecond
			cleanupTestManager(t, restarted)

			if err := restarted.RecoverPendingStops(ctx); err != nil {
				t.Fatalf("RecoverPendingStops() error = %v", err)
			}
			// Replaying a daemon-stop settlement via StopWithCause must also preserve the wait row.
			if err := restarted.StopWithCause(
				WithDaemonStopActor(ctx),
				sStopping.ID,
				CauseUserRequested,
				daemonStoppedDetail,
			); err != nil {
				t.Fatalf("StopWithCause(daemon stop replay) error = %v", err)
			}
			for _, tc := range []struct {
				id         string
				wantReason store.StopReason
			}{
				{sBound.ID, store.StopShutdown},
				{sReleased.ID, store.StopShutdown},
				{sStopping.ID, store.StopUserCanceled},
				{sStarting.ID, store.StopError},
			} {
				info, stErr := restarted.StoredStatus(ctx, tc.id)
				if stErr != nil {
					t.Fatalf("StoredStatus(%s) error = %v", tc.id, stErr)
				}
				if info.State != StateStopped || info.StopReason != tc.wantReason {
					t.Fatalf("after RecoverPendingStops(%s): state=%q reason=%q, want stopped/%q",
						tc.id, info.State, info.StopReason, tc.wantReason)
				}
				if rows, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, tc.id); qErr != nil || len(rows) != 1 {
					t.Fatalf("wait rows after RecoverPendingStops(%s) = (%+v, %v), want 1", tc.id, rows, qErr)
				}
			}

			restarted.recoverQuotaWaitSessionsForBoot(ctx)
			refused.Store(false)
			clock.Advance(time.Hour)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.ProviderPoolChanged("claude")

			waitForCondition(t, "all crash-recovered quota waits reopen and complete", func() bool {
				clock.Advance(restarted.quotaGate.staggerSpacing) // The gate spaces the releases with this clock.
				mu.Lock()
				defer mu.Unlock()
				// The interrupted start lost its native thread, so its prompt can also carry the earlier context.
				starting := 0
				for message, count := range completed {
					if strings.Contains(message, "crash-starting-msg") {
						starting += count
					}
				}
				return completed["crash-bound-msg"] == 1 &&
					completed["crash-released-msg"] == 1 &&
					completed["crash-stopping-msg"] == 1 && starting == 1
			})
		},
	)
}

// Invariant: operator input cancels continue and runs immediately, preserves replay and runs it first,
// Don't continue records Not sent for replay, stop/archive/delete cancel waits, and proxy-off releases waits.
func TestQuotaWaitOperatorInputCancelLifecycleAndProxyOffIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should cancel continue on operator message and preserve replay order (UT-034)", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(start)
		reopens := start.Add(time.Hour)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		h, db := newQuotaTestHarness(t, clock, pools, router)
		cleanupTestManager(t, h.manager)

		var mu sync.Mutex
		var delivered []string
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			mu.Lock()
			delivered = append(delivered, req.Message)
			mu.Unlock()
			ch := make(chan acp.AgentEvent, 4)
			ch <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Text: "ack:" + req.Message, Timestamp: clock.Now(),
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Timestamp: clock.Now(),
			}
			close(ch)
			return ch, nil
		}

		ctx := testutil.Context(t)
		// Case 1: pending continue row -> new operator message drops continue and runs immediately.
		sCont, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "it007-op-continue", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
			ID: "in-op-cont", SessionID: sCont.ID, Text: quotaContinuePromptHeader,
			TurnID: "turn-op-cont-resume", MessageID: "quota:turn-op-1", Mode: store.SessionInputQueueModeQueue,
			OwnerKind: store.SessionInputOwnerSynthetic,
			SyntheticPrompt: &store.SessionInputSyntheticPrompt{
				RunID:    "run-op-cont",
				Metadata: json.RawMessage(`{"kind":"provider_quota_resume"}`),
			},
			QuotaWait: &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-op-1",
				Provider: "claude", RouteID: "r1", WaitStartedAt: start, RefusedAt: start, Attempt: 1,
			},
			Now: start,
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := h.manager.SendPrompt(ctx, sCont.ID, SendPromptOpts{
			Message: "fresh operator direction",
			Caller:  PromptCaller{Kind: "human", ID: "operator", Source: "test"},
		}); err != nil {
			t.Fatalf("SendPrompt(continue) error = %v", err)
		}
		waitForCondition(t, "operator message ran without continue prompt", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return slices.Contains(delivered, "fresh operator direction") && !sCont.IsPrompting()
		})
		waitsCont, err := db.ListPendingQuotaWaitInputsForSession(ctx, sCont.ID)
		if err != nil || len(waitsCont) != 0 {
			t.Fatalf("expected continue row canceled, got (%+v, %v)", waitsCont, err)
		}

		// Case 2: pending replay row -> operator message preserves replay and runs replay FIRST, then new message.
		mu.Lock()
		delivered = nil
		mu.Unlock()
		sRep, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "it007-op-replay", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
			ID: "in-op-rep", SessionID: sRep.ID, Text: "first original message",
			MessageID: "quota:turn-op-2", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
			QuotaWait: &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-op-2",
				Provider: "claude", RouteID: "r1", WaitStartedAt: start, RefusedAt: start, Attempt: 1,
			},
			Now: start,
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := h.manager.SendPrompt(ctx, sRep.ID, SendPromptOpts{
			Message: "second follow-up message",
			Caller:  PromptCaller{Kind: "human", ID: "operator", Source: "test"},
		}); err != nil {
			t.Fatalf("SendPrompt(replay) error = %v", err)
		}
		waitForCondition(t, "replay and follow-up both delivered in order", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(delivered) == 2 && !sRep.IsPrompting()
		})
		mu.Lock()
		gotReplayOrder := slices.Clone(delivered)
		mu.Unlock()
		if !slices.Equal(gotReplayOrder, []string{"first original message", "second follow-up message"}) {
			t.Fatalf("replay order = %v, want [first original message, second follow-up message]", gotReplayOrder)
		}
	})

	t.Run(
		"Should cancel wait on Don't continue with Not sent marker, cancel on lifecycle, and release on proxy off (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var proxyOffResumed atomic.Bool
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				if req.Message == "release when proxy off" {
					proxyOffResumed.Store(true)
				}
				ch := make(chan acp.AgentEvent, 4)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "ok", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			// Don't continue on replay records "Not sent" marker and is idempotent on repeat.
			sCancel, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it007-cancel", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-dc", SessionID: sCancel.ID, Text: "abandoned prompt",
				MessageID: "quota:turn-dc", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-dc",
					Provider: "claude", RouteID: "r1", WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatal(err)
			}
			res, err := h.manager.CancelQuotaWait(ctx, sCancel.ID)
			if err != nil || !res.Canceled || !res.CanceledReplay || res.CanceledCount != 1 {
				t.Fatalf("CancelQuotaWait() = (%+v, %v), want canceled replay count 1", res, err)
			}
			stored := readStoredEvents(t, sCancel)
			if !hasTranscriptMarker(stored, transcript.MarkerPromptNotSent, "Not sent") {
				t.Fatal("expected 'Not sent' transcript marker after canceling replay wait")
			}
			if marker, ok := findTranscriptMarker(stored, transcript.MarkerPromptNotSent); !ok ||
				marker.Evidence["user_turn_id"] != "turn-dc" {
				t.Fatalf("prompt_not_sent marker evidence = %+v (ok=%t), want user_turn_id=turn-dc",
					marker.Evidence, ok)
			}
			again, err := h.manager.CancelQuotaWait(ctx, sCancel.ID)
			if err != nil || again.Canceled || again.CanceledCount != 0 {
				t.Fatalf("repeat CancelQuotaWait() = (%+v, %v), want idempotent no-op", again, err)
			}

			// Stop cancels pending wait row.
			sStop, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it007-stop", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-stop", SessionID: sStop.ID, Text: "stop me",
				MessageID: "quota:turn-stop", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-stop",
					Provider: "claude", RouteID: "r1", WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Stop(ctx, sStop.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			if left, err := db.ListPendingQuotaWaitInputsForSession(ctx, sStop.ID); err != nil || len(left) != 0 {
				t.Fatalf("wait rows after Stop = (%+v, %v), want 0", left, err)
			}

			// Proxy turned off releases waiting sessions immediately.
			sProxyOff, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it007-proxy-off", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-proxy-off", SessionID: sProxyOff.ID, Text: "release when proxy off",
				MessageID: "quota:turn-po", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-po",
					Provider: "claude", RouteID: "r1", WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatal(err)
			}
			h.manager.registerQuotaGateWait(
				sProxyOff.ID,
				makeQuotaGateKey("r1", "claude", ""),
				start,
				time.Time{},
				false,
				false,
				"in-proxy-off",
			)

			router.SetRoute("claude", nil)
			pools.Delete("claude", "")
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "waiting session released when proxy turned off", func() bool {
				return proxyOffResumed.Load() && !sProxyOff.IsPrompting()
			})
		},
	)
}

type delayedQuotaReceiptStore struct {
	*globaldb.GlobalDB
	release <-chan struct{}
}

func (s *delayedQuotaReceiptStore) MarkSessionInputSentInTurn(
	ctx context.Context, sessionID, entryID, turnID string, now time.Time,
) error {
	entry, err := s.GetSessionInputQueueEntry(ctx, sessionID, entryID)
	if err != nil {
		return err
	}
	if entry.QuotaWait != nil {
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.GlobalDB.MarkSessionInputSentInTurn(ctx, sessionID, entryID, turnID, now)
}

// Invariant: a subagent child waiting on provider quota stays open with waiting_for_quota and until,
// does not wake the parent prematurely, resumes and delivers one result on reopen, and stops cleanly on parent stop.
func TestQuotaWaitSubagentLifecycleIntegration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should keep subagent open during quota wait and deliver single result on reopen (US-015.EC-2)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(40 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			release := make(chan struct{})
			releaseReceipt := sync.OnceFunc(func() { close(release) })
			h, db := newQuotaTestHarness(t, clock, pools, router, func(m *Manager) {
				m.inputQueueStore = &delayedQuotaReceiptStore{
					GlobalDB: m.inputQueueStore.(*globaldb.GlobalDB), release: release,
				}
			})
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
			cleanupTestManager(t, h.manager)
			t.Cleanup(releaseReceipt)

			svc, err := NewSubagentService(db, h.manager)
			if err != nil {
				t.Fatalf("NewSubagentService() error = %v", err)
			}
			h.manager.SetSubagentService(svc)

			var childPrompts, parentWakes atomic.Int32
			var replayTurn atomic.Value
			parentRelease := make(chan struct{})
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				ch := make(chan acp.AgentEvent, 4)
				if strings.Contains(req.Message, "parent hold for delegate") {
					go func() {
						<-parentRelease
						ch <- acp.AgentEvent{
							Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
							TurnID: req.TurnID, Text: "parent delegated", Timestamp: clock.Now(),
						}
						ch <- acp.AgentEvent{
							Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
							TurnID: req.TurnID, Timestamp: clock.Now(),
						}
						close(ch)
					}()
					return ch, nil
				}
				if strings.Contains(req.Message, "audit child quota task") {
					n := childPrompts.Add(1)
					if n == 1 {
						ch <- acp.AgentEvent{
							Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
							TurnID: req.TurnID, Error: "rate limited",
							ProviderError: &acp.ProviderErrorDiagnostic{
								Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
							},
							Timestamp: clock.Now(),
						}
						close(ch)
						return ch, nil
					}
					replayTurn.Store(req.TurnID)
					ch <- acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Text: "subagent completed after quota reopen", Timestamp: clock.Now(),
					}
					ch <- acp.AgentEvent{
						Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				if meta := req.Meta.Synthetic; meta != nil && meta.Kind == subagentWakeKind {
					parentWakes.Add(1)
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "parent ok", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			workspace, err := h.resolver.Resolve(ctx, h.workspaceID)
			if err != nil {
				t.Fatalf("Resolve(workspace) error = %v", err)
			}
			claudeProvider, err := workspace.Config.ResolveProvider("claude")
			if err != nil {
				t.Fatalf("ResolveProvider(claude) error = %v", err)
			}
			claudeProvider.Command = "go"
			workspace.Config.Providers["claude"] = claudeProvider
			h.resolver.upsert(&workspace)

			parent, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it009-parent", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}

			parentCh, err := h.manager.Prompt(ctx, parent.ID, "parent hold for delegate")
			if err != nil {
				t.Fatal(err)
			}
			waitForCondition(t, "parent turn active for delegation", func() bool {
				return parent.IsPrompting() && parent.CurrentTurnID() != ""
			})
			caller := SubagentCaller{
				WorkspaceID: h.workspaceID,
				SessionID:   parent.ID,
				TurnID:      parent.CurrentTurnID(),
				ToolCallID:  "tc-delegate",
			}
			parentReleased := false
			releaseParent := func() {
				if !parentReleased {
					parentReleased = true
					close(parentRelease)
				}
			}
			defer releaseParent()

			sub, err := svc.Delegate(ctx, SubagentRequest{
				Caller: caller,
				Task:   "audit child quota task",
				Title:  "Quota Audit",
				Role:   "general",
				Mode:   "async",
			})
			if err != nil {
				t.Fatalf("Delegate() error = %v", err)
			}

			waitForCondition(t, "child enters quota wait and stays open", func() bool {
				status, statusErr := svc.Status(ctx, caller, sub.ID)
				return statusErr == nil && status.WaitingForQuota && !store.IsSubagentStatusTerminal(status.Status)
			})

			statusWaiting, err := svc.Status(ctx, caller, sub.ID)
			if err != nil {
				t.Fatalf("Status() error = %v", err)
			}
			if !statusWaiting.WaitingForQuota || statusWaiting.QuotaWaitUntil == nil ||
				!statusWaiting.QuotaWaitUntil.Equal(reopens) {
				t.Fatalf(
					"waiting subagent status = %+v, want WaitingForQuota=true and Until=%v",
					statusWaiting,
					reopens,
				)
			}

			releaseParent()
			collectEvents(t, parentCh)

			// Open pool -> child resumes, finishes, and settles to completed once.
			clock.Advance(40 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if statusWaiting.ChildSessionID == nil {
				t.Fatal("waiting subagent has no child")
			}
			waitForCondition(t, "child finishes replay before the sent receipt", func() bool {
				child, ok := h.manager.Get(*statusWaiting.ChildSessionID)
				return ok && replayTurn.Load() != nil && !child.IsPrompting()
			})
			pending, err := svc.Get(ctx, h.workspaceID, sub.ID)
			if err != nil || !pending.WaitingForQuota || store.IsSubagentStatusTerminal(pending.Status) {
				t.Fatalf("subagent before replay receipt = (%+v, %v), want open quota wait", pending, err)
			}
			releaseReceipt()

			waitForCondition(t, "subagent completes after pool reopens", func() bool {
				status, statusErr := svc.Get(ctx, h.workspaceID, sub.ID)
				return statusErr == nil && store.IsSubagentStatusTerminal(status.Status) && !status.WaitingForQuota
			})
			settled, err := svc.Get(ctx, h.workspaceID, sub.ID)
			if err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			if settled.Status != store.SubagentStatusCompleted || settled.Error != nil ||
				settled.Result == nil || *settled.Result != "subagent completed after quota reopen" {
				t.Fatalf("settled subagent = %+v, want the completed result of the replay", settled)
			}
			result, err := managerSubagentRuntime{h.manager}.Result(ctx, *settled.ChildSessionID)
			if err != nil {
				t.Fatalf("Result() error = %v", err)
			}
			if !result.Completed || result.Error != "" || result.TurnID != replayTurn.Load() ||
				result.Text != "subagent completed after quota reopen" {
				t.Fatalf("child result = %+v, want the answer of replay turn %v", result, replayTurn.Load())
			}
			waitForCondition(t, "parent receives the replay result", func() bool { return parentWakes.Load() > 0 })
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got, wakes := childPrompts.Load(), parentWakes.Load(); got != 2 || wakes != 1 {
				t.Fatalf("child prompts = %d, parent wakes = %d, want 2 and 1", got, wakes)
			}
		},
	)

	for _, tc := range []struct {
		name     string
		silent   bool
		follower bool
		stopped  bool
		status   string
	}{
		{name: "Should settle an idle child one time after Don't continue", status: store.SubagentStatusFailed},
		{
			name:   "Should cancel a child with partial text from a silent turn after Don't continue",
			silent: true, status: store.SubagentStatusCanceled,
		},
		{
			name:     "Should settle a child with the answer of its queued message after Don't continue",
			follower: true, status: store.SubagentStatusCompleted,
		},
		{
			name:    "Should settle a child that a daemon stop ended after Don't continue",
			stopped: true, status: store.SubagentStatusInterrupted,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			first := quotaDelegateRefused
			if tc.silent {
				first = quotaDelegateSilentAfterText
			}
			f := newQuotaDelegateFixture(t, first)
			if tc.follower {
				if _, _, err := f.db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
					ID: "in-child-follower", QueueCap: 32, SessionID: f.childID, Text: quotaDelegateFollower,
					Mode: store.SessionInputQueueModeQueue, HumanIngress: true, Now: f.h.manager.now().UTC(),
				}); err != nil {
					t.Fatalf("EnqueueSessionInput() error = %v", err)
				}
			}
			if tc.stopped {
				if err := f.h.manager.StopWithCause(ctx, f.childID, CauseShutdown, "daemon shutdown"); err != nil {
					t.Fatalf("StopWithCause() error = %v", err)
				}
			}
			before, err := f.svc.Get(ctx, f.h.workspaceID, f.id)
			if err != nil || before.Status != store.SubagentStatusWaiting {
				t.Fatalf("subagent before Don't continue = (%+v, %v), want waiting", before, err)
			}

			res, err := f.h.manager.CancelQuotaWait(ctx, f.childID)
			// A silent turn with output waits to continue. Each other child waits to send its task again.
			if err != nil || !res.Canceled || res.CanceledReplay == tc.silent {
				t.Fatalf("CancelQuotaWait() = (%+v, %v), want a canceled wait with replay=%t", res, err, !tc.silent)
			}
			if tc.follower {
				// The follower turn is held, so only its end can settle the delegate.
				open, err := f.svc.Get(ctx, f.h.workspaceID, f.id)
				if err != nil || open.Status != store.SubagentStatusRunning {
					t.Fatalf("subagent with a queued message = (%+v, %v), want running", open, err)
				}
				f.releaseFollower()
			}
			waitForCondition(t, "delegate settles before the pool opens", func() bool {
				row, getErr := f.svc.Get(ctx, f.h.workspaceID, f.id)
				return getErr == nil && store.IsSubagentStatusTerminal(row.Status)
			})
			// The parent uses the same pool, so its wake waits for the quota too.
			f.pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			f.h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "parent receives the result", func() bool { return f.parentWakes.Load() > 0 })
			if err := f.h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			settled, err := f.svc.Get(ctx, f.h.workspaceID, f.id)
			if err != nil || settled.Status != tc.status || settled.WaitingForQuota {
				t.Fatalf("settled subagent = (%+v, %v), want status %q", settled, err, tc.status)
			}
			if tc.follower && (settled.Result == nil || *settled.Result != "follower answer") {
				t.Fatalf("settled result = %v, want the answer of the queued message", settled.Result)
			}
			if tc.silent && (settled.Error != nil || settled.Result == nil || *settled.Result != quotaDelegatePartial) {
				t.Fatalf("settled subagent = %+v, want the partial text without an error", settled)
			}
			if got := f.parentWakes.Load(); got != 1 {
				t.Fatalf("parent wakes = %d, want 1", got)
			}
			if got := f.taskPrompts.Load(); got != 1 {
				t.Fatalf("task prompts = %d, want no replay after Don't continue", got)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		first  quotaDelegateTurn
		end    quotaDelegateEnd
		status string
		result string
		// kept is the number of queued messages that only a person can run after the limit.
		kept int
	}{
		{
			name:  "Should fail a delegate when its replayed silent turn reaches the attempt limit",
			first: quotaDelegateSilent, status: store.SubagentStatusFailed, kept: 1,
		},
		{
			name:  "Should fail a delegate when another message waits behind its replay at the attempt limit",
			first: quotaDelegateSilent, status: store.SubagentStatusFailed, kept: 2,
		},
		{
			name:  "Should fail a delegate with its partial text when its continuation reaches the attempt limit",
			first: quotaDelegateSilentAfterText, status: store.SubagentStatusFailed, result: quotaDelegatePartial,
		},
		{
			name:  "Should fail a delegate when its agent reports the turn stopped at the attempt limit as completed",
			first: quotaDelegateSilentAfterText, end: quotaDelegateEndsCompleted,
			status: store.SubagentStatusFailed, result: quotaDelegatePartial,
		},
		{
			name:  "Should complete a delegate when its last turn answers during the stop at the attempt limit",
			first: quotaDelegateSilent, end: quotaDelegateEndsAnswered,
			status: store.SubagentStatusCompleted, result: quotaDelegateLateAnswer,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			f := newQuotaDelegateFixture(t, tc.first)
			if tc.kept == 2 {
				if _, _, err := f.db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
					ID:        "behind-replay",
					SessionID: f.childID,
					Mode:      store.SessionInputQueueModeQueue,
					Text:      quotaDelegateFollower,
					Origin:    json.RawMessage(`{"kind":"session","session_id":"sess-sender","hop":1}`),
					QueueCap:  1,
					// Messages with an equal time run in the order of their IDs, so this one arrives later.
					Now: f.clock.Advance(time.Second),
				}); err != nil {
					t.Fatalf("EnqueueSessionInput() error = %v", err)
				}
			}
			f.reachAttemptLimit(ctx, t, tc.end)
			waitForCondition(t, "delegate settles at the attempt limit", func() bool {
				row, err := f.svc.Get(ctx, f.h.workspaceID, f.id)
				return err == nil && store.IsSubagentStatusTerminal(row.Status)
			})
			f.pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			f.h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "parent receives the result", func() bool { return f.parentWakes.Load() > 0 })
			if err := f.h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if err := f.svc.OnChildSettled(ctx, f.childID); err != nil {
				t.Fatalf("OnChildSettled() again error = %v", err)
			}
			wantError, wantOutcome, wantTurn := "", store.ReplyOutcomeCompleted, extensionTurnCompleted
			if tc.status == store.SubagentStatusFailed {
				wantError, wantOutcome, wantTurn = quotaAttemptLimitError, store.ReplyOutcomeFailed, extensionTurnFailed
			}
			settled, err := f.svc.Get(ctx, f.h.workspaceID, f.id)
			if err != nil || settled.Status != tc.status || settled.Result == nil || *settled.Result != tc.result {
				t.Fatalf("settled subagent = (%+v, %v), want %s with %q", settled, err, tc.status, tc.result)
			}
			if gotError := settled.Error; (gotError != nil) != (wantError != "") ||
				(gotError != nil && *gotError != wantError) {
				t.Fatalf("settled error = %v, want %q", gotError, wantError)
			}
			if got := f.parentWakes.Load(); got != 1 {
				t.Fatalf("parent wakes = %d, want 1", got)
			}
			queue, err := f.h.manager.InputQueueSummary(ctx, f.childID)
			if err != nil || queue.PendingInputs != tc.kept || queue.RunnableInputs() != 0 {
				t.Fatalf("InputQueueSummary() = (%+v, %v), want %d messages kept for a person", queue, err, tc.kept)
			}
			// The message of a person is visible before its permit, and both facts make the kept messages run.
			endAction := f.h.manager.beginOperatorQuotaAction(f.childID)
			during, err := f.h.manager.InputQueueSummary(ctx, f.childID)
			endAction()
			if err != nil || during.RunnableInputs() != tc.kept {
				t.Fatalf("InputQueueSummary() during the action = (%+v, %v), want %d to run", during, err, tc.kept)
			}
			f.h.manager.grantOperatorQuotaPermit(ctx, f.childID)
			permitted, err := f.h.manager.InputQueueSummary(ctx, f.childID)
			f.h.manager.unregisterQuotaGateSession(f.childID)
			if err != nil || permitted.RunnableInputs() != tc.kept {
				t.Fatalf("InputQueueSummary() with a permit = (%+v, %v), want %d to run", permitted, err, tc.kept)
			}

			// A new daemon has only the stored facts, and each reader of the turn must agree.
			if err := f.h.manager.StopWithCause(ctx, f.childID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause() error = %v", err)
			}
			restarted := newManagerWithHarness(t, f.h,
				WithSessionCatalog(f.db),
				WithSessionInputQueueStore(f.db),
				WithNow(f.clock.Now),
				WithProviderPools(f.pools),
			)
			cleanupTestManager(t, restarted)
			result, err := managerSubagentRuntime{restarted}.Result(ctx, f.childID)
			if err != nil || result.Error != wantError || result.Text != tc.result {
				t.Fatalf("Result() after a daemon start = (%+v, %v), want error %q and text %q",
					result, err, wantError, tc.result)
			}
			reply, err := restarted.TurnResult(ctx, f.childID, result.TurnID)
			if err != nil || reply.Outcome != wantOutcome || reply.Error != wantError {
				t.Fatalf("TurnResult() = (%+v, %v), want outcome %q with error %q", reply, err, wantOutcome, wantError)
			}
			assertExtensionTurn(t, ctx, restarted, f.childID, result.TurnID, wantTurn)
		})
	}
}

// quotaDelegateTurn is the first turn of the child.
type quotaDelegateTurn int

const (
	quotaDelegateRefused quotaDelegateTurn = iota
	quotaDelegateSilent
	quotaDelegateSilentAfterText
)

// quotaDelegateEnd is the last output of a silent turn that CompozyOS stops.
type quotaDelegateEnd int

const (
	quotaDelegateEndsCanceled quotaDelegateEnd = iota
	quotaDelegateEndsCompleted
	quotaDelegateEndsAnswered
)

const (
	quotaDelegateTask     = "audit child quota task"
	quotaDelegateHold     = "parent hold for delegate"
	quotaDelegateFollower = "follower question"
	quotaDelegatePartial  = "partial findings"
	// quotaDelegateLateAnswer is the answer of a turn that CompozyOS already stops.
	quotaDelegateLateAnswer = "late answer"
)

// quotaDelegateFixture is a parent whose delegate waits for quota after one refusal or one silent turn.
type quotaDelegateFixture struct {
	h     *harness
	db    *globaldb.GlobalDB
	clock *testQuotaClock
	pools *mutableTestProviderPools
	// stopSilentTurn holds the function that ends the silent turn that runs now.
	stopSilentTurn  chan func()
	stopEnd         quotaDelegateEnd
	svc             SubagentService
	id, childID     string
	taskPrompts     atomic.Int32
	parentWakes     atomic.Int32
	releaseFollower func()
}

func newQuotaDelegateFixture(t *testing.T, first quotaDelegateTurn) *quotaDelegateFixture {
	t.Helper()
	ctx := testutil.Context(t)
	start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	clock := newTestQuotaClock(start)
	reopens := start.Add(40 * time.Minute)
	pools := newMutableTestProviderPools()
	pools.Set("claude", "", ProviderPoolState{
		Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
	})
	f := &quotaDelegateFixture{clock: clock, pools: pools, stopSilentTurn: make(chan func(), 1)}
	f.h, f.db = newQuotaTestHarness(t, clock, pools, newBoundTestProxyRouter("claude", "r1"))
	f.h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
	f.h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
	cleanupTestManager(t, f.h.manager)
	svc, err := NewSubagentService(f.db, f.h.manager)
	if err != nil {
		t.Fatalf("NewSubagentService() error = %v", err)
	}
	f.svc = svc
	f.h.manager.SetSubagentService(svc)

	parentHeld, followerHeld := make(chan struct{}), make(chan struct{})
	releaseParent := sync.OnceFunc(func() { close(parentHeld) })
	f.releaseFollower = sync.OnceFunc(func() { close(followerHeld) })
	t.Cleanup(releaseParent)
	t.Cleanup(f.releaseFollower)
	f.h.driver.cancelHook = func(*fakeProcess) error {
		select {
		case stop := <-f.stopSilentTurn:
			stop()
		default:
		}
		return nil
	}
	f.h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		events := make(chan acp.AgentEvent, 2)
		answer := func(text string, held <-chan struct{}) {
			defer close(events)
			if held != nil {
				<-held
			}
			events <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Text: text, Timestamp: clock.Now(),
			}
			events <- acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Timestamp: clock.Now(),
			}
		}
		switch {
		case strings.Contains(req.Message, quotaDelegateHold):
			go answer("parent delegated", parentHeld)
		case strings.Contains(req.Message, quotaDelegateFollower):
			go answer("follower answer", followerHeld)
		case strings.Contains(req.Message, quotaContinuePromptHeader):
			f.startSilentTurn(proc.handle.SessionID, req.TurnID, events)
		case strings.Contains(req.Message, quotaDelegateTask):
			f.taskPrompts.Add(1)
			if first == quotaDelegateSilentAfterText {
				events <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: quotaDelegatePartial, Timestamp: clock.Now(),
				}
			}
			if first != quotaDelegateRefused {
				f.startSilentTurn(proc.handle.SessionID, req.TurnID, events)
				return events, nil
			}
			events <- acp.AgentEvent{
				Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Error: "rate limited",
				ProviderError: &acp.ProviderErrorDiagnostic{
					Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
				},
				Timestamp: clock.Now(),
			}
			close(events)
		default:
			f.parentWakes.Add(1)
			answer("parent ok", nil)
		}
		return events, nil
	}

	workspace, err := f.h.resolver.Resolve(ctx, f.h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve(workspace) error = %v", err)
	}
	claudeProvider, err := workspace.Config.ResolveProvider("claude")
	if err != nil {
		t.Fatalf("ResolveProvider(claude) error = %v", err)
	}
	claudeProvider.Command = "go"
	workspace.Config.Providers["claude"] = claudeProvider
	f.h.resolver.upsert(&workspace)

	parent, err := f.h.manager.Create(ctx, new(CreateOpts{
		AgentName: "coder", Name: "quota-delegate-parent", Workspace: f.h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create(parent) error = %v", err)
	}
	parentEvents, err := f.h.manager.Prompt(ctx, parent.ID, quotaDelegateHold)
	if err != nil {
		t.Fatalf("Prompt(parent) error = %v", err)
	}
	waitForCondition(t, "parent turn active for delegation", func() bool {
		return parent.IsPrompting() && parent.CurrentTurnID() != ""
	})
	caller := SubagentCaller{
		WorkspaceID: f.h.workspaceID, SessionID: parent.ID, TurnID: parent.CurrentTurnID(), ToolCallID: "tc-delegate",
	}
	sub, err := svc.Delegate(ctx, SubagentRequest{
		Caller: caller, Task: quotaDelegateTask, Title: "Quota Audit", Role: "general", Mode: "async",
	})
	if err != nil {
		t.Fatalf("Delegate() error = %v", err)
	}
	f.id = sub.ID
	if first != quotaDelegateRefused {
		f.stopSilentChild(ctx, t, first == quotaDelegateSilentAfterText)
	}
	waitForCondition(t, "child waits for quota", func() bool {
		row, getErr := svc.Get(ctx, f.h.workspaceID, sub.ID)
		if getErr != nil || row.ChildSessionID == nil || row.Status != store.SubagentStatusWaiting {
			return false
		}
		f.childID = *row.ChildSessionID
		child, live := f.h.manager.Get(f.childID)
		return live && !child.IsPrompting()
	})
	releaseParent()
	collectEvents(t, parentEvents)
	return f
}

// startSilentTurn keeps a turn open until CompozyOS stops it. stopEnd then selects the last output of the turn.
func (f *quotaDelegateFixture) startSilentTurn(sessionID, turnID string, events chan<- acp.AgentEvent) {
	f.stopSilentTurn <- func() {
		defer close(events)
		done := acp.AgentEvent{
			Type: acp.EventTypeDone, SessionID: sessionID, TurnID: turnID, Timestamp: f.clock.Now(),
		}
		switch f.stopEnd {
		case quotaDelegateEndsCanceled:
			done.StopReason = string(acp.PromptStopReasonCancelled)
			done.PromptStopReason = acp.PromptStopReasonCancelled
		case quotaDelegateEndsCompleted:
			// The agent sends no cancel reason and no text.
		case quotaDelegateEndsAnswered:
			events <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sessionID, TurnID: turnID,
				Text: quotaDelegateLateAnswer, Timestamp: f.clock.Now(),
			}
		}
		events <- done
	}
}

// reachAttemptLimit opens and closes the pool until CompozyOS stops the last silent turn that it can start.
func (f *quotaDelegateFixture) reachAttemptLimit(ctx context.Context, t *testing.T, end quotaDelegateEnd) {
	t.Helper()
	child, live := f.h.manager.Get(f.childID)
	if !live {
		t.Fatal("quota delegate child is not live")
	}
	for attempt := 2; attempt <= quotaGateMaxRefusals; attempt++ {
		f.clock.Advance(providerLimitRepeatWait(attempt-1) + time.Second)
		f.pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
		})
		f.h.manager.ProviderPoolChanged("claude")
		waitForCondition(t, fmt.Sprintf("silent attempt %d starts", attempt), func() bool {
			return child.IsPrompting() && len(f.stopSilentTurn) == 1
		})
		reopens := f.clock.Now().Add(time.Hour)
		f.pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		if attempt == quotaGateMaxRefusals {
			f.stopEnd = end
		}
		waitForCondition(t, fmt.Sprintf("CompozyOS stops silent attempt %d", attempt), func() bool {
			if child.IsPrompting() {
				f.h.manager.checkSilentQuotaTurn(ctx, child, nil, f.clock.Advance(3*time.Minute))
			}
			return !child.IsPrompting()
		})
	}
}

// stopSilentChild keeps the child silent until CompozyOS stops its first turn. With afterText, the text of the
// turn is stored first. The progress of that text can carry a later clock value than its row, so each attempt
// advances the clock again.
func (f *quotaDelegateFixture) stopSilentChild(ctx context.Context, t *testing.T, afterText bool) {
	t.Helper()
	waitForCondition(t, "silent child turn enters the quota wait", func() bool {
		row, err := f.svc.Get(ctx, f.h.workspaceID, f.id)
		if err != nil || row.ChildSessionID == nil {
			return false
		}
		child, live := f.h.manager.Get(*row.ChildSessionID)
		turn, running := f.h.manager.quotaWaitTrack.activeTurn(*row.ChildSessionID)
		if !live || !running || turn.workObserved != afterText || len(f.stopSilentTurn) == 0 {
			return false
		}
		if afterText {
			sent, err := f.h.manager.Events(ctx, child.ID, store.EventQuery{
				TurnID: turn.turnID, Type: acp.EventTypeAgentMessage, Limit: 1,
			})
			if err != nil || len(sent) == 0 {
				return false
			}
		}
		f.h.manager.checkSilentQuotaTurn(ctx, child, nil, f.clock.Advance(3*time.Minute))
		waits, err := f.db.ListPendingQuotaWaitInputsForSession(ctx, child.ID)
		return err == nil && len(waits) == 1
	})
}

// Invariant: idle runtime release may release the provider process while a session waits on quota,
// keeping the native thread and reloading seamlessly when a permit arrives.
func TestQuotaWaitIdleRuntimeReleaseIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should release idle provider process during quota wait and reload on permit (UT-024)", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(start)
		reopens := start.Add(2 * time.Hour)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		h, _ := newQuotaTestHarness(t, clock, pools, router)
		h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
		h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
		cleanupTestManager(t, h.manager)

		var promptCount atomic.Int32
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			n := promptCount.Add(1)
			ch := make(chan acp.AgentEvent, 4)
			if n == 1 {
				ch <- acp.AgentEvent{
					Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Error: "rate limited",
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
					},
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Text: "reloaded after idle release", Timestamp: clock.Now(),
			}
			ch <- acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Timestamp: clock.Now(),
			}
			close(ch)
			return ch, nil
		}

		ctx := testutil.Context(t)
		sess, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "it011-idle", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatal(err)
		}

		stream, err := h.manager.Prompt(ctx, sess.ID, "idle-release work")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)

		origACP := sess.Info().ACPSessionID
		if origACP == "" {
			t.Fatal("expected ACPSessionID to be populated before idle release")
		}

		sess.mu.RLock()
		progress := sess.supervisionProgressAt
		sess.mu.RUnlock()
		if err := h.manager.releaseIdleRuntime(ctx, sess, progress); err != nil {
			t.Fatalf("releaseIdleRuntime() error = %v", err)
		}
		if info := sess.Info(); info.RuntimeStatus != RuntimeStatusUnbound || info.ACPSessionID != origACP {
			t.Fatalf("after idle release: RuntimeStatus=%q ACPSessionID=%q, want unbound + %q",
				info.RuntimeStatus, info.ACPSessionID, origACP)
		}

		// Open pool -> permit reloads the unbound session and finishes the turn.
		clock.Advance(2 * time.Hour)
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
		})
		h.manager.ProviderPoolChanged("claude")

		waitForCondition(t, "unbound quota-waiting session reloads and completes", func() bool {
			return promptCount.Load() == 2 && !sess.IsPrompting() && sess.Info().RuntimeStatus == RuntimeStatusReady
		})
	})
}

// Invariant: five consecutive refusals without progress stop automatic attempts, clear the Waiting badge,
// keep replay rows until the operator acts, and drop continue rows; progress resets the attempt counter.
func TestQuotaWaitAttemptExhaustionAndProgressResetIntegration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should stop after 5 refusals without progress, clear waiting badge, and keep replay row (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(5 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
			cleanupTestManager(t, h.manager)

			var promptCount atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCount.Add(1)
				nextReopens := clock.Now().Add(5 * time.Minute)
				pools.Set("claude", "", ProviderPoolState{
					Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &nextReopens, ResumeSessions: true,
				})
				ch := make(chan acp.AgentEvent, 4)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Error: "rate limited",
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
					},
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it013-exhaust", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}

			// Initial refusal (attempt 1).
			stream, err := h.manager.Prompt(ctx, sess.ID, "keep trying")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)

			// Reopen 4 more times past backoff delays -> attempts 2, 3, 4, and 5th refusal exhausts attempts.
			for expected := int32(2); expected <= 5; expected++ {
				clock.Advance(20 * time.Minute)
				pools.Set("claude", "", ProviderPoolState{
					Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
				})
				h.manager.ProviderPoolChanged("claude")
				waitForCondition(t, fmt.Sprintf("attempt %d finished", expected), func() bool {
					return promptCount.Load() == expected && !sess.IsPrompting()
				})
			}

			// Badge and QuotaWorkSignals must be cleared after 5th refusal while payload stays attempts_ended.
			waitInfo, waiting, err := h.manager.QuotaWaitForSession(ctx, sess.ID)
			if err != nil || !waiting || waitInfo == nil ||
				waitInfo.State != QuotaWaitStateAttemptsEnded || waitInfo.Attempt != 5 || !waitInfo.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession after 5th refusal = (%+v, %t, %v), want attempts_ended attempt=5 message_waiting=true",
					waitInfo,
					waiting,
					err,
				)
			}
			if sigs, sErr := h.manager.QuotaWorkSignals(ctx, sess.ID); sErr != nil || len(sigs) != 0 {
				t.Fatalf("QuotaWorkSignals after 5th refusal = (%+v, %v), want empty", sigs, sErr)
			}
			if info := sess.Info(); info.QuotaWait == nil || info.QuotaWait.State != QuotaWaitStateAttemptsEnded ||
				BadgeForInfo(info) == BadgeWaiting {
				t.Fatalf(
					"sess.Info() after 5th refusal = (quotaWait=%+v, badge=%q), want attempts_ended without Waiting badge",
					info.QuotaWait,
					BadgeForInfo(info),
				)
			}
			h.manager.quotaGate.mu.Lock()
			_, inGate := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if inGate {
				t.Fatal("attempts_ended session must not remain in quotaGate")
			}
			allErrs := quotaWaitErrorEvents(readStoredEvents(t, sess))
			if len(allErrs) != 5 {
				t.Fatalf("stored refusal error count = %d, want 5", len(allErrs))
			}
			for i, ev := range allErrs {
				if ev.ProviderError == nil || !ev.ProviderError.QuotaWait {
					t.Fatalf("refusal %d missing provider_error.quota_wait=true: %+v", i+1, ev.ProviderError)
				}
			}
			rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(rows) != 1 || rows[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay ||
				rows[0].QuotaWait.Attempt != 5 {
				t.Fatalf("pending rows after 5th refusal = (%+v, %v), want 1 replay row with attempt=5", rows, err)
			}
			assertExtensionTurn(t, ctx, h.manager, sess.ID, rows[0].QuotaWait.SourceTurnID, extensionTurnFailed)

			// Opening pool again must NOT automatically retry an exhausted session.
			clock.Advance(time.Hour)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if promptCount.Load() != 5 {
				t.Fatalf("promptCount after reopen on exhausted session = %d, want 5", promptCount.Load())
			}
		},
	)

	t.Run(
		"Should expose continuing before first output and keep original user_turn_id after two refusals followed by Don't continue (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(5 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
			cleanupTestManager(t, h.manager)

			var promptCount atomic.Int32
			attempt2Started := make(chan struct{})
			releaseAttempt2 := make(chan struct{})
			var releaseOnce sync.Once
			release2 := func() { releaseOnce.Do(func() { close(releaseAttempt2) }) }
			defer release2()
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				n := promptCount.Add(1)
				ch := make(chan acp.AgentEvent, 4)
				if n == 2 {
					go func() {
						defer close(ch)
						close(attempt2Started)
						<-releaseAttempt2
						nextReopens := clock.Now().Add(5 * time.Minute)
						pools.Set("claude", "", ProviderPoolState{
							Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &nextReopens, ResumeSessions: true,
						})
						ch <- acp.AgentEvent{
							Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
							TurnID: req.TurnID, Error: "rate limited",
							ProviderError: &acp.ProviderErrorDiagnostic{
								Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted again",
							},
							Timestamp: clock.Now(),
						}
					}()
					return ch, nil
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Error: "rate limited",
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
					},
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut022-two-refusals-cancel", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}

			stream, err := h.manager.Prompt(ctx, sess.ID, "cancel after two refusals")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)

			// Reopen pool to trigger attempt 2, observe continuing state before any output, then refuse again.
			clock.Advance(10 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			<-attempt2Started

			contWait, contOK, err := h.manager.QuotaWaitForSession(ctx, sess.ID)
			if err != nil || !contOK || contWait == nil ||
				contWait.State != QuotaWaitStateContinuing || !contWait.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession while continuing before first output = (%+v, %t, %v), want continuing + message_waiting=true",
					contWait,
					contOK,
					err,
				)
			}
			release2()
			waitForCondition(t, "second refusal settled back into waiting", func() bool {
				w, ok, qErr := h.manager.QuotaWaitForSession(ctx, sess.ID)
				return qErr == nil && ok && w != nil && w.Attempt == 2 && w.State == QuotaWaitStateWaiting &&
					!sess.IsPrompting()
			})

			res, err := h.manager.CancelQuotaWait(ctx, sess.ID)
			if err != nil || !res.Canceled || !res.CanceledReplay {
				t.Fatalf("CancelQuotaWait() after 2 refusals = (%+v, %v), want canceled replay", res, err)
			}

			stored := readStoredEvents(t, sess)
			var origUserTurnID string
			for _, ev := range stored {
				if ev.Type == "user_message" {
					origUserTurnID = ev.TurnID
					break
				}
			}
			if origUserTurnID == "" {
				t.Fatal("missing original user_message turn_id")
			}
			errEvs := quotaWaitErrorEvents(stored)
			if len(errEvs) != 2 {
				t.Fatalf("refusal error events = %d, want 2", len(errEvs))
			}
			for i, ev := range errEvs {
				if ev.ProviderError == nil || !ev.ProviderError.QuotaWait {
					t.Fatalf("refusal %d missing provider_error.quota_wait=true: %+v", i+1, ev.ProviderError)
				}
			}
			marker, ok := findTranscriptMarker(stored, transcript.MarkerPromptNotSent)
			if !ok {
				t.Fatal("missing prompt_not_sent marker after Don't continue")
			}
			if marker.Evidence["user_turn_id"] != origUserTurnID {
				t.Fatalf("prompt_not_sent user_turn_id = %v, want original user_message turn %q",
					marker.Evidence["user_turn_id"], origUserTurnID)
			}
			if marker.Evidence["source_turn_id"] == origUserTurnID {
				t.Fatalf("expected source_turn_id to differ from original user_turn_id after second refusal: %v",
					marker.Evidence["source_turn_id"])
			}
		},
	)
}

func TestQuotaWaitDispatchErrorTimerReleaseIntegration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should release a failed-start quota wait entry by gate timer on an open pool without another ProviderPoolChanged",
		func(t *testing.T) {
			t.Parallel()
			start := time.Now().UTC()
			clock := newTestQuotaClock(start)
			reopens := start.Add(5 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			// Use real wall-clock time so pool.releaseTimer (time.AfterFunc) and m.now() advance together.
			h, db := newQuotaTestHarness(t, clock, pools, router, WithNow(time.Now))
			h.manager.quotaGate.firstOutputTimeout = 40 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 15 * time.Millisecond
			h.manager.quotaGate.repeatWait = func(attempt int) time.Duration {
				if attempt <= 1 {
					return 0
				}
				return 25 * time.Millisecond
			}
			cleanupTestManager(t, h.manager)

			var promptCount atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				call := promptCount.Add(1)
				switch call {
				case 1:
					ch := make(chan acp.AgentEvent, 2)
					ch <- acp.AgentEvent{
						Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Error: "rate limited",
						ProviderError: &acp.ProviderErrorDiagnostic{
							Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
						},
						Timestamp: time.Now().UTC(),
					}
					close(ch)
					return ch, nil
				case 2:
					// Synchronous non-*promptRuntimeError dispatch failure on open pool.
					return nil, errors.New("transient bridge reset")
				default:
					ch := make(chan acp.AgentEvent, 3)
					ch <- acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Text: "recovered by gate timer",
						Timestamp: time.Now().UTC(),
					}
					ch <- acp.AgentEvent{
						Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Timestamp: time.Now().UTC(),
					}
					close(ch)
					return ch, nil
				}
			}

			ctx := testutil.Context(t)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it-dispatch-timer-release", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}

			// Initial turn gets rate-limited while pool is waiting -> writes replay wait row (attempt 1).
			stream, err := h.manager.Prompt(ctx, sess.ID, "retry via gate timer")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)

			waits1, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waits1) != 1 || waits1[0].QuotaWait == nil || waits1[0].QuotaWait.Attempt != 1 {
				t.Fatalf("pending waits after initial refusal = (%+v, %v), want 1 attempt=1 row", waits1, err)
			}

			// Pool opens once: Call 2 fails dispatch synchronously; NO second ProviderPoolChanged is called.
			// The gate's own releaseTimer must fire after repeatWait and dispatch Call 3.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")

			waitForCondition(t, "gate timer releases retry and completes turn on open pool", func() bool {
				return promptCount.Load() == 3 && !sess.IsPrompting()
			})

			if remaining, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); qErr != nil ||
				len(remaining) != 0 {
				t.Fatalf("remaining quota waits after timer recovery = (%+v, %v), want 0", remaining, qErr)
			}
			stored := readStoredEvents(t, sess)
			if countUserMessageEvents(stored) != 1 {
				t.Fatalf("user_message count = %d, want 1 (no duplicate on replay)", countUserMessageEvents(stored))
			}
			if !hasTranscriptMarker(stored, transcript.MarkerProviderFailure, "transient bridge reset") {
				t.Fatal("expected provider_failure marker showing failed start cause")
			}
			if hasTranscriptMarker(stored, transcript.MarkerPromptDropped, "") {
				t.Fatal("expected zero prompt_dropped markers for kept quota wait row")
			}
		},
	)

	t.Run("Should report the refused turn as running after a failed dispatch puts the wait back", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(start)
		reopens := start.Add(5 * time.Minute)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		h, db := newQuotaTestHarness(t, clock, pools, newBoundTestProxyRouter("claude", "r1"))
		cleanupTestManager(t, h.manager)

		var promptCount atomic.Int32
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if promptCount.Add(1) > 1 {
				return nil, errors.New("transient bridge reset")
			}
			ch := make(chan acp.AgentEvent, 1)
			ch <- acp.AgentEvent{
				Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
				TurnID: req.TurnID, Error: "rate limited",
				ProviderError: &acp.ProviderErrorDiagnostic{
					Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
				},
				Timestamp: clock.Now(),
			}
			close(ch)
			return ch, nil
		}

		ctx := testutil.Context(t)
		sess, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "it-dispatch-extension-turn", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		stream, err := h.manager.Prompt(ctx, sess.ID, "report the wait")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, stream)
		refused, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
		if err != nil || len(refused) != 1 || refused[0].QuotaWait == nil {
			t.Fatalf("pending waits after refusal = (%+v, %v), want 1", refused, err)
		}

		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
		})
		h.manager.ProviderPoolChanged("claude")
		// The injected clock does not advance, so the second attempt stays in its delay.
		var retried []store.SessionInputQueueEntry
		waitForCondition(t, "failed dispatch puts a new wait row in the queue", func() bool {
			retried, err = db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			return err == nil && len(retried) == 1 && retried[0].ID != refused[0].ID && !sess.IsPrompting()
		})
		refusedTurnID := refused[0].QuotaWait.SourceTurnID
		if retried[0].QuotaWait.SourceTurnID == refusedTurnID {
			t.Fatalf("retried wait row source turn = %q, want the turn that did not start", refusedTurnID)
		}
		assertExtensionTurn(t, ctx, h.manager, sess.ID, refusedTurnID, extensionTurnRunning)
	})
}

type silentPumpTurn struct {
	req       acp.PromptRequest
	sessionID string
	ch        chan acp.AgentEvent
	closeOnce sync.Once
}

func (st *silentPumpTurn) emit(ev acp.AgentEvent) {
	st.ch <- ev
}

func (st *silentPumpTurn) finish(ev acp.AgentEvent) {
	st.closeOnce.Do(func() {
		st.ch <- ev
		close(st.ch)
	})
}

type silentPumpController struct {
	mu    sync.Mutex
	turns []*silentPumpTurn
}

func (c *silentPumpController) add(sessionID string, req acp.PromptRequest) *silentPumpTurn {
	st := &silentPumpTurn{
		req:       req,
		sessionID: sessionID,
		ch:        make(chan acp.AgentEvent, 8),
	}
	c.mu.Lock()
	c.turns = append(c.turns, st)
	c.mu.Unlock()
	return st
}

func (c *silentPumpController) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.turns)
}

func (c *silentPumpController) latest() *silentPumpTurn {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.turns) == 0 {
		return nil
	}
	return c.turns[len(c.turns)-1]
}

func (c *silentPumpController) at(index int) *silentPumpTurn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.turns[index]
}

func newSilentPumpHarness(
	t *testing.T,
	start time.Time,
) (*harness, *globaldb.GlobalDB, *testQuotaClock, *mutableTestProviderPools, *silentPumpController) {
	t.Helper()
	clock := newTestQuotaClock(start)
	reopens := start.Add(15 * time.Minute)
	pools := newMutableTestProviderPools()
	pools.Set("claude", "", ProviderPoolState{
		Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
	})
	router := newBoundTestProxyRouter("claude", "r1")
	h, db := newQuotaTestHarness(t, clock, pools, router)
	cleanupTestManager(t, h.manager)

	ctrl := &silentPumpController{}
	h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		return ctrl.add(proc.handle.SessionID, req).ch, nil
	}
	h.driver.cancelHook = func(_ *fakeProcess) error {
		if turn := ctrl.latest(); turn != nil {
			turn.finish(acp.AgentEvent{
				Type:             acp.EventTypeDone,
				SessionID:        turn.sessionID,
				TurnID:           turn.req.TurnID,
				StopReason:       string(acp.PromptStopReasonCancelled),
				PromptStopReason: acp.PromptStopReasonCancelled,
				Timestamp:        clock.Now(),
			})
		}
		return nil
	}
	return h, db, clock, pools, ctrl
}

func startSilentPumpPrompt(
	t *testing.T,
	ctx context.Context,
	h *harness,
	sess *Session,
	ctrl *silentPumpController,
	prompt string,
) <-chan struct{} {
	t.Helper()
	stream, err := h.manager.Prompt(ctx, sess.ID, prompt)
	if err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range stream {
		}
	}()
	waitForCondition(t, "initial silent turn started", func() bool {
		return ctrl.count() == 1 && sess.CurrentTurnID() != ""
	})
	return done
}

func TestQuotaWaitSilentTurnConsecutiveAndLimitIntegration(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should retire spent permit, preserve wait_started_at, apply backoff, and resume after two silent waits",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			h, db, clock, pools, ctrl := newSilentPumpHarness(t, start)
			ctx := testutil.Context(t)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it-a03-two-silent-waits", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}

			turn1Done := startSilentPumpPrompt(t, ctx, h, sess, ctrl, "finish the task")

			// First silent wait (attempt 1).
			t1 := clock.Advance(3 * time.Minute)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, t1)
			<-turn1Done
			waitForCondition(t, "turn 1 settled into first silent wait", func() bool {
				return !sess.IsPrompting()
			})
			waits1, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waits1) != 1 || waits1[0].QuotaWait == nil {
				t.Fatalf("waits after 1st silent turn = (%+v, %v), want 1 row", waits1, err)
			}
			if waits1[0].QuotaWait.Attempt != 1 || !waits1[0].QuotaWait.WaitStartedAt.Equal(t1) ||
				waits1[0].QuotaWait.NotBefore != nil ||
				waits1[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay {
				t.Fatalf(
					"1st wait = %+v, want replay attempt=1 wait_started_at=%s not_before=nil",
					waits1[0].QuotaWait,
					t1,
				)
			}

			// First reopen dispatches turn 2 with an active permit.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "turn 2 dispatched after first reopen", func() bool {
				return ctrl.count() == 2 && sess.CurrentTurnID() != ""
			})
			h.manager.quotaGate.mu.Lock()
			permit2 := h.manager.quotaGate.permits[sess.ID]
			activePermit := permit2 != nil && permit2.dispatched && permit2.activeTurn
			h.manager.quotaGate.mu.Unlock()
			if !activePermit {
				t.Fatal("expected dispatched active permit during resumed turn 2")
			}

			// Pool returns to waiting while turn 2 stays silent without progress -> second silent wait.
			reopens2 := clock.Now().Add(10 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens2, ResumeSessions: true,
			})
			t2 := clock.Advance(3 * time.Minute)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, t2)
			waitForCondition(t, "turn 2 settled into second silent wait", func() bool {
				return !sess.IsPrompting()
			})

			// Spent permit must be retired and session registered again in quotaGate.
			h.manager.quotaGate.mu.Lock()
			spentPermit := h.manager.quotaGate.permits[sess.ID]
			_, registered2 := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if spentPermit != nil {
				t.Fatalf("spent permit survived second silent wait: %+v", spentPermit)
			}
			if !registered2 {
				t.Fatal("session must be registered in quotaGate after second silent wait")
			}

			waits2, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waits2) != 1 || waits2[0].QuotaWait == nil {
				t.Fatalf("waits after 2nd silent turn = (%+v, %v), want 1 row", waits2, err)
			}
			wantNotBefore := t2.Add(providerLimitRepeatWait(2))
			if waits2[0].QuotaWait.Attempt != 2 {
				t.Fatalf("2nd wait attempt = %d, want 2", waits2[0].QuotaWait.Attempt)
			}
			if !waits2[0].QuotaWait.WaitStartedAt.Equal(t1) {
				t.Fatalf("2nd wait WaitStartedAt = %s, want preserved %s", waits2[0].QuotaWait.WaitStartedAt, t1)
			}
			if waits2[0].QuotaWait.NotBefore == nil || !waits2[0].QuotaWait.NotBefore.Equal(wantNotBefore) {
				t.Fatalf("2nd wait NotBefore = %v, want %s", waits2[0].QuotaWait.NotBefore, wantNotBefore)
			}

			// Reopening before not_before holds turn 3.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if ctrl.count() != 2 {
				t.Fatalf("turn 3 started before not_before backoff (count=%d)", ctrl.count())
			}

			// Advancing past backoff and notifying pool resumes turn 3 and completes cleanly.
			clock.Advance(providerLimitRepeatWait(2) + time.Second)
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "turn 3 started after second reopen past backoff", func() bool {
				return ctrl.count() == 3 && sess.CurrentTurnID() != ""
			})
			turn3 := ctrl.at(2)
			turn3.emit(acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sess.ID,
				TurnID: turn3.req.TurnID, Text: "completed after second silent wait", Timestamp: clock.Now(),
			})
			turn3.finish(acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: sess.ID,
				TurnID: turn3.req.TurnID, Timestamp: clock.Now(),
			})
			waitForCondition(t, "turn 3 completed", func() bool {
				return !sess.IsPrompting()
			})

			if rem, rErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); rErr != nil || len(rem) != 0 {
				t.Fatalf("remaining waits after turn 3 completion = (%+v, %v), want 0", rem, rErr)
			}
			if countUserMessageEvents(readStoredEvents(t, sess)) != 1 {
				t.Fatalf("user_message count = %d, want 1", countUserMessageEvents(readStoredEvents(t, sess)))
			}
		},
	)

	t.Run(
		"Should release silent wait when pool reopens after its last check without starting before canceled turn ends",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			h, db, clock, pools, ctrl := newSilentPumpHarness(t, start)
			ctx := testutil.Context(t)

			cancelStarted := make(chan struct{})
			releaseCancel := make(chan struct{})
			var cancelOnce sync.Once
			h.driver.cancelHook = func(_ *fakeProcess) error {
				cancelOnce.Do(func() {
					close(cancelStarted)
					<-releaseCancel
					if turn := ctrl.latest(); turn != nil {
						turn.finish(acp.AgentEvent{
							Type:             acp.EventTypeDone,
							SessionID:        turn.sessionID,
							TurnID:           turn.req.TurnID,
							StopReason:       string(acp.PromptStopReasonCancelled),
							PromptStopReason: acp.PromptStopReasonCancelled,
							Timestamp:        clock.Now(),
						})
					}
				})
				return nil
			}
			hookStore := &failingQuotaWaitInputStore{
				GlobalDB: db,
				pendingWaitsHook: func(sessionID string) error {
					track := &h.manager.quotaWaitTrack
					track.mu.Lock()
					session := track.sessions[sessionID]
					committed := session != nil && session.attempt > 0
					track.mu.Unlock()
					if committed {
						// Pool reopens after the last pool check of the stop, before the release evaluation.
						pools.Set("claude", "", ProviderPoolState{
							Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
						})
					}
					return nil
				},
			}
			wrappedQueue, err := inputqueue.New(
				hookStore,
				inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
				inputqueue.WithClock(clock.Now),
			)
			if err != nil {
				t.Fatalf("inputqueue.New() error = %v", err)
			}
			h.manager.inputQueue = wrappedQueue

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it-a03-reopen-during-reg", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			turn1Done := startSilentPumpPrompt(t, ctx, h, sess, ctrl, "reopen race prompt")

			clock.Advance(3 * time.Minute)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, clock.Now())
			<-cancelStarted

			// Canceled turn 1 is still active: SourceTurnID guard must prevent turn 2 from starting early.
			if ctrl.count() != 1 {
				t.Fatalf("turn 2 started before canceled turn 1 finished (count=%d)", ctrl.count())
			}

			// Allow turn 1 cancellation to settle; post-registration pool recheck must release turn 2 automatically.
			close(releaseCancel)
			<-turn1Done
			waitForCondition(t, "turn 2 started automatically once canceled turn 1 finished", func() bool {
				return ctrl.count() == 2 && sess.CurrentTurnID() != ""
			})
			turn2 := ctrl.at(1)
			turn2.emit(acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sess.ID,
				TurnID: turn2.req.TurnID, Text: "released automatically", Timestamp: clock.Now(),
			})
			turn2.finish(acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: sess.ID,
				TurnID: turn2.req.TurnID, Timestamp: clock.Now(),
			})
			waitForCondition(t, "turn 2 finished", func() bool {
				return !sess.IsPrompting()
			})
			if rem, rErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); rErr != nil || len(rem) != 0 {
				t.Fatalf("remaining waits = (%+v, %v), want 0", rem, rErr)
			}
		},
	)

	t.Run(
		"Should reset attempt to 1 and switch to continue mode when progress occurs between two silent waits",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			h, db, clock, pools, ctrl := newSilentPumpHarness(t, start)
			ctx := testutil.Context(t)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "it-a03-progress-resets", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			turn1Done := startSilentPumpPrompt(t, ctx, h, sess, ctrl, "multi-step work")

			t1 := clock.Advance(3 * time.Minute)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, t1)
			<-turn1Done
			waitForCondition(t, "turn 1 settled", func() bool {
				return !sess.IsPrompting()
			})

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "turn 2 started", func() bool {
				return ctrl.count() == 2 && sess.CurrentTurnID() != ""
			})

			// Turn 2 makes observable progress before stalling again.
			turn2 := ctrl.at(1)
			turn2.emit(acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sess.ID,
				TurnID: turn2.req.TurnID, Text: "partial step complete", Timestamp: clock.Now(),
			})
			waitForCondition(t, "turn 2 progress observed", func() bool {
				snap, ok := h.manager.quotaWaitTrack.activeTurn(sess.ID)
				return ok && snap.turnID == turn2.req.TurnID && snap.workObserved
			})

			reopens2 := clock.Now().Add(10 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens2, ResumeSessions: true,
			})
			t2 := clock.Advance(3 * time.Minute)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, t2)
			waitForCondition(t, "turn 2 settled into reset silent wait", func() bool {
				return !sess.IsPrompting()
			})

			waits2, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waits2) != 1 || waits2[0].QuotaWait == nil {
				t.Fatalf("waits after progress silent turn = (%+v, %v), want 1 row", waits2, err)
			}
			w := waits2[0].QuotaWait
			if w.Attempt != 1 {
				t.Fatalf("attempt after progress = %d, want 1", w.Attempt)
			}
			if !w.WaitStartedAt.Equal(t2) || w.WaitStartedAt.Equal(t1) {
				t.Fatalf("WaitStartedAt after progress = %s, want fresh %s (not %s)", w.WaitStartedAt, t2, t1)
			}
			if w.NotBefore != nil {
				t.Fatalf("NotBefore after progress = %v, want nil", w.NotBefore)
			}
			if w.Mode != store.SessionInputQuotaWaitModeContinue {
				t.Fatalf("Mode after progress = %q, want %q", w.Mode, store.SessionInputQuotaWaitModeContinue)
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "turn 3 started with continue prompt", func() bool {
				return ctrl.count() == 3 && sess.CurrentTurnID() != ""
			})
			turn3 := ctrl.at(2)
			if !strings.Contains(turn3.req.Message, quotaContinuePromptHeader) {
				t.Fatalf("turn 3 prompt = %q, want continue header", turn3.req.Message)
			}
			turn3.emit(acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sess.ID,
				TurnID: turn3.req.TurnID, Text: "all done", Timestamp: clock.Now(),
			})
			turn3.finish(acp.AgentEvent{
				Type: acp.EventTypeDone, SessionID: sess.ID,
				TurnID: turn3.req.TurnID, Timestamp: clock.Now(),
			})
			waitForCondition(t, "turn 3 completed", func() bool {
				return !sess.IsPrompting()
			})
			if rem, rErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); rErr != nil || len(rem) != 0 {
				t.Fatalf("remaining waits = (%+v, %v), want 0", rem, rErr)
			}
		},
	)

	t.Run(
		"Should stop automatic resumes at 5 consecutive silent waits in replay and continue modes",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name            string
				initialProgress bool
				wantMode        string
				wantRowsAtLimit int
			}{
				{
					name:            "replay keeps exhausted row at attempt 5 without a 6th automatic start",
					initialProgress: false,
					wantMode:        store.SessionInputQuotaWaitModeReplay,
					wantRowsAtLimit: 1,
				},
				{
					name:            "continue drops wait row at attempt 5 without a 6th automatic start",
					initialProgress: true,
					wantMode:        store.SessionInputQuotaWaitModeContinue,
					wantRowsAtLimit: 0,
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
					h, db, clock, pools, ctrl := newSilentPumpHarness(t, start)
					ctx := testutil.Context(t)
					sess, err := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Name: "it-a03-attempt-limit", Workspace: h.workspaceID,
					}))
					if err != nil {
						t.Fatal(err)
					}
					turn1Done := startSilentPumpPrompt(t, ctx, h, sess, ctrl, "hit attempt limit")
					if tc.initialProgress {
						turn1 := ctrl.at(0)
						turn1.emit(acp.AgentEvent{
							Type: acp.EventTypeAgentMessage, SessionID: sess.ID,
							TurnID: turn1.req.TurnID, Text: "initial output", Timestamp: clock.Now(),
						})
						waitForCondition(t, "initial progress observed", func() bool {
							snap, ok := h.manager.quotaWaitTrack.activeTurn(sess.ID)
							return ok && snap.turnID == turn1.req.TurnID && snap.workObserved
						})
					}

					var firstWaitAt time.Time
					for attempt := 1; attempt <= quotaGateMaxRefusals; attempt++ {
						waitForCondition(t, fmt.Sprintf("turn %d active", attempt), func() bool {
							return ctrl.count() == attempt && sess.CurrentTurnID() != ""
						})
						reopens := clock.Now().Add(20 * time.Minute)
						pools.Set("claude", "", ProviderPoolState{
							Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
						})
						now := clock.Advance(3 * time.Minute)
						if attempt == 1 {
							firstWaitAt = now
						}
						h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)
						if attempt == 1 {
							<-turn1Done
						}
						waitForCondition(t, fmt.Sprintf("turn %d settled", attempt), func() bool {
							return !sess.IsPrompting()
						})

						waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
						if wErr != nil {
							t.Fatalf("attempt %d ListPendingQuotaWaitInputsForSession() error = %v", attempt, wErr)
						}
						if attempt < quotaGateMaxRefusals {
							if len(waits) != 1 || waits[0].QuotaWait == nil {
								t.Fatalf("attempt %d waits = %+v, want 1", attempt, waits)
							}
							if waits[0].QuotaWait.Attempt != attempt ||
								waits[0].QuotaWait.Mode != tc.wantMode ||
								!waits[0].QuotaWait.WaitStartedAt.Equal(firstWaitAt) {
								t.Fatalf("attempt %d wait = %+v, want mode=%s attempt=%d wait_started_at=%s",
									attempt, waits[0].QuotaWait, tc.wantMode, attempt, firstWaitAt)
							}
							clock.Advance(providerLimitRepeatWait(attempt) + time.Second)
							pools.Set("claude", "", ProviderPoolState{
								Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
							})
							h.manager.ProviderPoolChanged("claude")
							continue
						}

						if len(waits) != tc.wantRowsAtLimit {
							t.Fatalf("at attempt limit waits = %d, want %d", len(waits), tc.wantRowsAtLimit)
						}
						if tc.wantRowsAtLimit == 1 {
							w := waits[0].QuotaWait
							if w == nil || w.Attempt != quotaGateMaxRefusals || w.NotBefore != nil ||
								!w.WaitStartedAt.Equal(firstWaitAt) {
								t.Fatalf(
									"exhausted replay wait = %+v, want attempt=5 not_before=nil wait_started_at=%s",
									w,
									firstWaitAt,
								)
							}
						}
					}

					h.manager.quotaGate.mu.Lock()
					permitAfterLimit := h.manager.quotaGate.permits[sess.ID]
					_, registeredAfterLimit := h.manager.quotaGate.sessions[sess.ID]
					h.manager.quotaGate.mu.Unlock()
					if permitAfterLimit != nil || registeredAfterLimit {
						t.Fatalf("gate after limit: permit=%+v registered=%v, want nil and false",
							permitAfterLimit, registeredAfterLimit)
					}
					if !hasTranscriptMarker(
						readStoredEvents(t, sess),
						transcript.MarkerProviderQuotaWait,
						"Stopped automatic resume",
					) {
						t.Fatal("expected attempt_limit quota wait transcript marker at 5th silent wait")
					}

					// Reopening pool after attempt 5 must never start a 6th automatic turn.
					clock.Advance(2 * time.Hour)
					pools.Set("claude", "", ProviderPoolState{
						Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
					})
					h.manager.ProviderPoolChanged("claude")
					if ctrl.count() != quotaGateMaxRefusals {
						t.Fatalf("prompt count after attempt limit reopen = %d, want %d (no 6th start)",
							ctrl.count(), quotaGateMaxRefusals)
					}
				})
			}
		},
	)
}

// Invariant: worker lifetime shifts once by the exact wait duration when the wait ends before
// replay runs, never inflates on failed reopens, never double-shifts on completion, and never
// adds turn execution time.
// Owner: session quota wait lifetime accounting and dispatch admission (A-06).
func TestQuotaWaitWorkerLifetimeExactShift(t *testing.T) {
	t.Run(
		"Should shift worker TTL once by exact wait duration after failed reopen, successful reopen, and replay work",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			var (
				promptCount     atomic.Int32
				ttlMu           sync.Mutex
				ttlDuringReplay *time.Time
				restarted       *Manager
				sessID          string
			)
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				n := promptCount.Add(1)
				ch := make(chan acp.AgentEvent, 4)
				if n == 1 {
					ch <- acp.AgentEvent{
						Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Error: "rate limited",
						ProviderError: &acp.ProviderErrorDiagnostic{
							Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
						},
						Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				if live, ok := restarted.Get(sessID); ok {
					if m := live.Meta(); m.Lineage != nil && m.Lineage.TTLExpiresAt != nil {
						copied := m.Lineage.TTLExpiresAt.UTC()
						ttlMu.Lock()
						ttlDuringReplay = &copied
						ttlMu.Unlock()
					}
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "reopened worker completed", Timestamp: clock.Now(),
				}
				// Simulate 5m of work during replay execution; this must NOT extend TTLExpiresAt.
				clock.Advance(5 * time.Minute)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			ttl := start.Add(10 * time.Minute)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "a06-reopen-worker", Workspace: h.workspaceID,
				Lineage: &store.SessionLineage{TTLExpiresAt: &ttl},
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			sessID = sess.ID

			stream, err := h.manager.Prompt(ctx, sess.ID, "worker job")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			collectEvents(t, stream)

			if err := h.manager.StopWithCause(ctx, sess.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause() error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			restarted = newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			restarted.quotaGate.staggerSpacing = 10 * time.Millisecond
			restarted.quotaGate.repeatWait = func(int) time.Duration { return 10 * time.Minute }
			cleanupTestManager(t, restarted)
			restarted.recoverQuotaWaitSessionsForBoot(ctx)

			var failReopen atomic.Bool
			failReopen.Store(true)
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				if failReopen.Load() && opts.CompozySessionID == sess.ID {
					return nil, errors.New("transient reopen failure")
				}
				acpSessionID := fmt.Sprintf("acp-%d", sequence)
				if opts.ResumeSessionID != "" {
					acpSessionID = opts.ResumeSessionID
				}
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID), nil
			}

			// Attempt 1 fails after 20m wait: persisted TTL must stay unchanged at original ttl.
			clock.Advance(20 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.ProviderPoolChanged("claude")

			waitForCondition(t, "first reopen attempt fails", func() bool {
				restarted.quotaGate.mu.Lock()
				defer restarted.quotaGate.mu.Unlock()
				return restarted.quotaGate.reopenFailures[sess.ID] == 1
			})
			afterFailure, err := restarted.readMetaWithContext(ctx, sess.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() after failed reopen error = %v", err)
			}
			if afterFailure.Lineage == nil || afterFailure.Lineage.TTLExpiresAt == nil ||
				!afterFailure.Lineage.TTLExpiresAt.Equal(ttl) {
				t.Fatalf("worker TTL changed on failed reopen: got %+v, want unchanged %v", afterFailure.Lineage, ttl)
			}

			// Attempt 2 succeeds after 10m more wait (30m total wait) and runs 5m of replay work.
			failReopen.Store(false)
			clock.Advance(10 * time.Minute)
			restarted.ProviderPoolChanged("claude")

			waitForCondition(t, "reopened worker completes replay", func() bool {
				if promptCount.Load() != 2 {
					return false
				}
				active, ok := restarted.Get(sess.ID)
				return ok && !active.IsPrompting()
			})

			wantTTL := ttl.Add(30 * time.Minute)
			ttlMu.Lock()
			gotDuringReplay := ttlDuringReplay
			ttlMu.Unlock()
			if gotDuringReplay == nil || !gotDuringReplay.Equal(wantTTL) {
				t.Fatalf("worker TTL during replay = %v, want exact %v", gotDuringReplay, wantTTL)
			}
			reopened, ok := restarted.Get(sess.ID)
			if !ok {
				t.Fatal("expected reopened session to be active")
			}
			finalMeta := reopened.Meta()
			if finalMeta.Lineage == nil || finalMeta.Lineage.TTLExpiresAt == nil ||
				!finalMeta.Lineage.TTLExpiresAt.Equal(wantTTL) {
				t.Fatalf("final worker TTL = %+v, want exact %v", finalMeta.Lineage, wantTTL)
			}
			diskMeta, err := restarted.readMetaWithContext(ctx, sess.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() after completion error = %v", err)
			}
			if diskMeta.Lineage == nil || diskMeta.Lineage.TTLExpiresAt == nil ||
				!diskMeta.Lineage.TTLExpiresAt.Equal(wantTTL) {
				t.Fatalf("persisted worker TTL = %+v, want exact %v", diskMeta.Lineage, wantTTL)
			}
			if diskMeta.QuotaWaitTTL == nil || diskMeta.QuotaWaitTTL.TotalShifted != 30*time.Minute {
				t.Fatalf("persisted QuotaWaitTTL = %+v, want TotalShifted=30m", diskMeta.QuotaWaitTTL)
			}
		},
	)

	t.Run(
		"Should shift live worker TTL before replay runs and keep exact delta after work completes",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reopens := start.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			var (
				promptCount atomic.Int32
				releaseOnce sync.Once
			)
			firstOutputSent := make(chan struct{})
			releaseReplay := make(chan struct{})
			release := func() { releaseOnce.Do(func() { close(releaseReplay) }) }
			t.Cleanup(release)

			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				n := promptCount.Add(1)
				ch := make(chan acp.AgentEvent, 4)
				if n == 1 {
					ch <- acp.AgentEvent{
						Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Error: "rate limited",
						ProviderError: &acp.ProviderErrorDiagnostic{
							Code: acp.ProviderErrorRateLimited, Provider: "claude", Guidance: "quota exhausted",
						},
						Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				go func() {
					defer close(ch)
					ch <- acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Text: "mid-replay progress", Timestamp: clock.Now(),
					}
					close(firstOutputSent)
					<-releaseReplay
					ch <- acp.AgentEvent{
						Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Timestamp: clock.Now(),
					}
				}()
				return ch, nil
			}

			ctx := testutil.Context(t)
			ttl := start.Add(10 * time.Minute)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "a06-live-worker", Workspace: h.workspaceID,
				Lineage: &store.SessionLineage{TTLExpiresAt: &ttl},
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			stream, err := h.manager.Prompt(ctx, sess.ID, "live worker job")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			collectEvents(t, stream)

			// Advance past original 10m TTL while waiting (25m > 10m), then open pool.
			clock.Advance(25 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")

			select {
			case <-firstOutputSent:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for live worker replay first output")
			}

			// First output clears active wait and MarkSentInTurn clears pending row; TTL must already be shifted.
			waitForCondition(t, "replay marks row sent and clears active quota wait mid-replay", func() bool {
				rows, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
				return qErr == nil && len(rows) == 0 && !sess.Info().QuotaWait.IsActiveWait()
			})
			wantTTL := ttl.Add(25 * time.Minute)
			midMeta := sess.Meta()
			if midMeta.Lineage == nil || midMeta.Lineage.TTLExpiresAt == nil ||
				!midMeta.Lineage.TTLExpiresAt.Equal(wantTTL) {
				t.Fatalf("mid-replay worker TTL = %+v, want exact %v", midMeta.Lineage, wantTTL)
			}
			if !midMeta.Lineage.TTLExpiresAt.After(clock.Now()) {
				t.Fatalf("mid-replay worker TTL %v is not after now %v",
					midMeta.Lineage.TTLExpiresAt, clock.Now())
			}

			// Advance 3m during replay execution; completion must NOT add work time or shift again.
			clock.Advance(3 * time.Minute)
			release()
			waitForCondition(t, "live worker replay completes", func() bool {
				return promptCount.Load() == 2 && !sess.IsPrompting()
			})

			finalMeta := sess.Meta()
			if finalMeta.Lineage == nil || finalMeta.Lineage.TTLExpiresAt == nil ||
				!finalMeta.Lineage.TTLExpiresAt.Equal(wantTTL) {
				t.Fatalf("final live worker TTL = %+v, want exact %v", finalMeta.Lineage, wantTTL)
			}
			diskMeta, err := h.manager.readMetaWithContext(ctx, sess.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() error = %v", err)
			}
			if diskMeta.Lineage == nil || diskMeta.Lineage.TTLExpiresAt == nil ||
				!diskMeta.Lineage.TTLExpiresAt.Equal(wantTTL) {
				t.Fatalf("persisted live worker TTL = %+v, want exact %v", diskMeta.Lineage, wantTTL)
			}
			if delta := h.manager.shiftWorkerTTLForQuotaWait(
				ctx, sess, start, start, start.Add(25*time.Minute),
			); delta != 0 {
				t.Fatalf("idempotent re-shift delta = %v, want 0", delta)
			}
			if got := sess.Meta().Lineage.TTLExpiresAt; got == nil || !got.Equal(wantTTL) {
				t.Fatalf("worker TTL after idempotent re-shift = %v, want exact %v", got, wantTTL)
			}
		},
	)
}

// IT-016. The queue owns one continuation across restart. A reserve never becomes a personal preference.
func TestQuotaWaitTemporaryModelIntegration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                                           string
		direct, unknown, restart, stop, free, explicit bool
	}{
		{name: "Should continue on a direct route and return at reset", direct: true},
		{name: "Should return after a pool with no reset opens", unknown: true},
		{name: "Should reopen on the earliest reserve after restart", restart: true},
		{name: "Should keep the operator stop after every pool opens", stop: true},
		{name: "Should prefer a free proxy account over the reserve", free: true},
		{name: "Should keep a refused one-message selection on its own route", direct: true, explicit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			reset, early := start.Add(30*time.Minute), start.Add(20*time.Minute)
			pools := newMutableTestProviderPools()
			var router ProviderProxyRouter
			if !tc.direct {
				router = newBoundTestProxyRouter("claude", "r1")
				primary := ProviderPoolState{
					RouteID:        "r1",
					Status:         ProviderPoolWaiting,
					ResumeSessions: true,
					ReopensAt:      &reset,
				}
				if tc.unknown {
					primary.Status, primary.ReopensAt = ProviderPoolNoAccount, nil
				}
				if tc.free {
					primary.Status, primary.AccountsAvailable = ProviderPoolOpen, 1
				}
				pools.Set("claude", "", primary)
			}
			if tc.restart || tc.stop {
				pools.Set(
					"codex",
					"",
					ProviderPoolState{
						RouteID:        "r2",
						Status:         ProviderPoolWaiting,
						ResumeSessions: true,
						ReopensAt:      &early,
					},
				)
			}
			h, db := newQuotaTestHarness(t, clock, pools, router)
			installFallbackAgent(t, h, codexRoute(h))
			m := h.manager
			cleanupTestManager(t, m)
			var calls atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				ch := make(chan acp.AgentEvent, 2)
				if calls.Add(1) == 1 {
					ev := quotaTestRefusal()
					ev.SessionID, ev.TurnID, ev.Timestamp = proc.handle.SessionID, req.TurnID, clock.Now()
					if tc.direct {
						ev.ProviderError.RetryAt = &reset
					}
					ch <- ev
				} else {
					ch <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "done", Timestamp: clock.Now()}
					ch <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID, Timestamp: clock.Now()}
				}
				close(ch)
				return ch, nil
			}
			s, err := m.Create(ctx, &CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID, Name: "limit-test"})
			if err != nil {
				t.Fatal(err)
			}
			id := s.ID
			prompt := func(msg string) {
				t.Helper()
				stream, err := m.Prompt(ctx, id, msg)
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, stream)
			}
			if tc.explicit {
				chosen := s.Info().RequestedRuntime()
				result, err := m.SendPrompt(ctx, id, SendPromptOpts{
					Message:        "review on this model",
					MessageID:      "chosen",
					IdempotencyKey: "chosen-key",
					Runtime:        &chosen,
				})
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, result.Events)
				rows, err := m.inputQueue.PendingQuotaWaits(ctx, id)
				if err != nil || len(rows) != 0 || calls.Load() != 1 || s.Info().LimitFallback != nil {
					t.Fatalf("unexpected reserve after explicit selection: (%+v, %v)", rows, err)
				}
				return
			}
			prompt("review once")
			if tc.free {
				rows, err := m.inputQueue.PendingQuotaWaits(ctx, id)
				if err != nil || len(rows) != 0 || calls.Load() != 1 || s.Info().LimitFallback != nil {
					t.Fatalf("unexpected reserve with an open account: (%+v, %v)", rows, err)
				}
				return
			}
			if tc.stop || tc.restart {
				rows, err := m.inputQueue.PendingQuotaWaits(ctx, id)
				if err != nil || len(rows) != 1 || !limitSelectionPending(rows[0].QuotaWait) ||
					!rows[0].QuotaWait.LimitFallback.NextSelectionAt.Equal(early) {
					t.Fatalf("pending waits = (%+v, %v)", rows, err)
				}
				if tc.stop {
					if err := m.Stop(ctx, id); err != nil {
						t.Fatal(err)
					}
					pools.Delete("claude", "")
					pools.Delete("codex", "")
					m.ProviderPoolChanged("")
					left, err := m.inputQueue.PendingQuotaWaits(ctx, id)
					if err != nil || len(left) != 0 || calls.Load() != 1 {
						t.Fatalf("stopped waits = (%+v, %v)", left, err)
					}
					return
				}
				if err := m.StopWithCause(ctx, id, CauseShutdown, "daemon shutdown"); err != nil {
					t.Fatal(err)
				}
				if err := m.Shutdown(ctx); err != nil {
					t.Fatal(err)
				}
				m = newManagerWithHarness(
					t,
					h,
					WithSessionCatalog(db),
					WithSessionInputQueueStore(db),
					WithNow(clock.Now),
					WithProviderPools(pools),
					WithProviderProxy(router),
				)
				cleanupTestManager(t, m)
				m.recoverQuotaWaitSessionsForBoot(ctx)
				if calls.Load() != 1 {
					t.Fatal("a limited route started during boot")
				}
				clock.Advance(20 * time.Minute)
				pools.Delete("codex", "")
				m.ProviderPoolChanged("codex")
			}
			waitForCondition(t, "one completed continuation", func() bool {
				live, ok := m.Get(id)
				return ok && calls.Load() == 2 && !live.IsPrompting()
			})
			info, err := m.Status(ctx, id)
			if err != nil || info.LimitFallback == nil || info.RequestedRuntime().Provider != "claude" ||
				info.EffectiveRuntime().Provider != "codex" || info.SelectedRuntime != nil {
				t.Fatalf("reserve = (%+v, %v)", info, err)
			}
			if tc.unknown && (info.LimitFallback.ReturnState != "unknown" || !info.LimitFallback.Until.IsZero()) {
				t.Fatalf("unknown reset = %+v", info.LimitFallback)
			}
			wantCalls := int32(3)
			if tc.direct {
				exerciseTemporaryPromptModels(t, m, s, clock, reset)
				wantCalls += 3
			} else if !tc.unknown {
				clock.Advance(reset.Sub(clock.Now()))
			}
			if !tc.direct {
				pools.Set(
					"claude",
					"",
					ProviderPoolState{RouteID: "r1", Status: ProviderPoolOpen, ResumeSessions: true},
				)
				m.ProviderPoolChanged("claude")
			}
			prompt("next question")
			info, err = m.Status(ctx, id)
			if err != nil || info.LimitFallback != nil || info.Provider != "claude" || calls.Load() != wantCalls {
				t.Fatalf("original route = (%+v, %v), prompts = %d", info, err, calls.Load())
			}
			if marks := transcriptMarkersOfKind(t, m, id, transcript.MarkerRuntimeChanged); len(marks) != 2 {
				t.Fatalf("change and return markers = %+v", marks)
			}
		})
	}
}

// IT-016. Neither a composer snapshot nor a managed run can consume the return marker.
func exerciseTemporaryPromptModels(t *testing.T, m *Manager, s *Session, clock *testQuotaClock, reset time.Time) {
	t.Helper()
	ctx := testutil.Context(t)
	original := s.Info().RequestedRuntime()
	reserve := s.Info().EffectiveRuntime()
	send := func(id string, runtime *RuntimeSelection, snapshot bool) {
		t.Helper()
		result, err := m.SendPrompt(ctx, s.ID, SendPromptOpts{
			Message: id, MessageID: id, IdempotencyKey: id + "-key", Runtime: runtime, RuntimeSnapshot: snapshot,
		})
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, result.Events)
	}
	send("untouched-composer", &original, true)
	if got := s.Info(); got.Provider != reserve.Provider || got.LimitFallback == nil {
		t.Fatalf("composer displaced the reserve: %+v", got)
	}
	clock.Advance(reset.Sub(clock.Now()))
	chosen := RuntimeSelection{Provider: "codex", Model: "gpt-6-astra"}
	if chosen.Model == reserve.Model {
		chosen.Model = "gpt-5.6-sol"
	}
	send("one-message-choice", &chosen, false)
	if got := s.Info(); got.Model != chosen.Model || got.SelectedRuntime != nil || got.LimitFallback == nil {
		t.Fatalf("one-message choice = %+v", got)
	}
	stream, err := m.Prompt(WithManagedRun(ctx, "loop-run"), s.ID, "managed turn")
	if err != nil {
		t.Fatal(err)
	}
	collectEvents(t, stream)
	if got := s.Info(); got.Model != chosen.Model || got.LimitFallback == nil {
		t.Fatalf("managed model = %+v", got)
	}
	if marks := transcriptMarkersOfKind(t, m, s.ID, transcript.MarkerRuntimeChanged); len(marks) != 1 {
		t.Fatalf("premature return markers = %+v", marks)
	}
}

func TestSilentTemporaryModelIntegration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                   string
		completed, unconfirmed bool
	}{
		{name: "Should cancel a completed replay and its followers after restart", completed: true},
		{name: "Should continue partial work on the reserve after restart"},
		{name: "Should hold a write without a result after restart", unconfirmed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testReserveReplayAfterRestart(t, tc.completed, tc.unconfirmed)
		})
	}
	for _, tc := range []struct {
		name                string
		refusal, afterGrant bool
	}{
		{name: "Should send one silent continuation with refusal=false (IT-016)"},
		{name: "Should send one silent continuation with refusal=true (IT-016)", refusal: true},
		{name: "Should send one continuation when the refusal follows the reserve permit (IT-016)",
			refusal: true, afterGrant: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			stall := startSilentQuotaStall(t, &failingQuotaWaitInputStore{})
			h := stall.h
			ws, err := h.resolver.Resolve(ctx, h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			ws.Config.Agents.Overrides = map[string]compozyconfig.AgentOverride{
				"coder": {FallbackChain: []compozyconfig.RoleFallback{codexRoute(h)}},
			}
			h.resolver.upsert(&ws)
			reset := stall.clock.Now().Add(time.Hour)
			stall.pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1",
				ResumeSessions: true, ReopensAt: &reset})
			registered := make(chan struct{})
			if tc.refusal {
				h.driver.cancelHook = func(*fakeProcess) error {
					if tc.afterGrant {
						<-registered
					}
					stall.finishFirst(quotaTestRefusal())
					return nil
				}
			}
			h.manager.checkSilentQuotaTurn(ctx, stall.sess, nil, stall.clock.Now())
			if tc.afterGrant {
				wait, found, err := h.manager.QuotaWaitForSession(ctx, stall.sess.ID)
				close(registered)
				if err != nil || !found || wait.Provider != "codex" || wait.State != QuotaWaitStateContinuing {
					t.Fatalf("reserve before refusal = (%+v, %t, %v)", wait, found, err)
				}
			}
			<-stall.streamDone
			waitForCondition(t, "one reserve prompt", func() bool {
				return stall.promptCount.Load() == 2 && !stall.sess.IsPrompting()
			})
			events := readStoredEvents(t, stall.sess)
			if tc.refusal {
				failures := quotaWaitErrorEvents(events)
				if len(failures) != 1 || failures[0].ProviderError == nil || !failures[0].ProviderError.QuotaWait {
					t.Fatalf("expected one refusal in quota wait, got %+v", failures)
				}
			}
			row, found, err := h.manager.inputQueue.QuotaWaitForSourceTurn(ctx, stall.sess.ID, stall.turnID)
			if err != nil || !found || row.Status != store.SessionInputQueueStatusSent ||
				row.QuotaWait == nil || row.QuotaWait.Attempt != 1 || row.QuotaWait.Provider != "codex" ||
				stall.sess.Info().EffectiveRuntime().Provider != "codex" ||
				countUserMessageEvents(events) != 1 {
				t.Fatalf("silent continuation = (%+v, %t, %v)", row, found, err)
			}
		})
	}
}

// IT-016. The daemon stopped after the replay and late events reached disk, before the turn settled its wait.
func testReserveReplayAfterRestart(t *testing.T, completed, unconfirmed bool) {
	t.Helper()
	ctx := testutil.Context(t)
	clock := newTestQuotaClock(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	reset := clock.Now().Add(time.Hour)
	pools := newMutableTestProviderPools()
	pool := ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true, ReopensAt: &reset}
	pools.Set("claude", "", pool)
	router := newBoundTestProxyRouter("claude", "r1")
	h, db := newQuotaTestHarness(t, clock, pools, router)
	installFallbackAgent(t, h, codexRoute(h))
	m := h.manager
	cleanupTestManager(t, m)
	s, err := m.Create(ctx, &CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID, Name: "late-work"})
	if err != nil {
		t.Fatal(err)
	}
	const turn = "silent-source"
	recordReplyEvent(t, h, s, acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: turn, Text: "question"})
	const follower = "pending-question"
	if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
		ID: follower, SessionID: s.ID, Text: "other question", Mode: store.SessionInputQueueModeQueue,
		QueueCap: 8, Now: clock.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	sendQuotaTestRow(t, db, s.ID, follower, turn)
	seedQuotaReplay(t, db, s.ID, turn, "reserve-turn", 1, follower)
	row, found, err := m.inputQueue.QuotaWaitForSourceTurn(ctx, s.ID, turn)
	if err != nil || !found {
		t.Fatalf("replay = %+v, %v", row, err)
	}
	next := row.QuotaWait.Clone()
	key := makeQuotaGateKey(pool.RouteID, "claude", s.Info().Model)
	m.setLimitWaitRoute(next, m.planLimitFallback(ctx, s, key, pool, clock.Now(), nil))
	if next.Provider != "codex" {
		t.Fatal("missing reserve route")
	}
	if ok, err := m.inputQueue.UpdateQuotaWaitRoute(ctx, s.ID, row.ID, row.QuotaWait, next); err != nil || !ok {
		t.Fatalf("save reserve = %t, %v", ok, err)
	}
	call := acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: turn, ToolCallID: "late-write"}
	recordReplyEvent(t, h, s, call.WithTool("Write", nil, false).WithToolKind("edit"))
	if !unconfirmed {
		recordReplyEvent(t, h, s, acp.AgentEvent{
			Type: acp.EventTypeToolResult, TurnID: turn, ToolCallID: call.ToolCallID, Text: "saved",
		})
	}
	if completed {
		recordReplyEvent(t, h, s, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: turn})
	}
	if err := m.StopWithCause(ctx, s.ID, CauseShutdown, "daemon shutdown"); err != nil {
		t.Fatal(err)
	}
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.ListPendingSessionInputs(ctx, s.ID); err != nil || len(rows) != 2 {
		t.Fatalf("expected replay and follower before boot, got %+v, %v", rows, err)
	}

	prompts := make(chan string, 4)
	h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		prompts <- req.Message
		ch := make(chan acp.AgentEvent, 2)
		ch <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "done", Timestamp: clock.Now()}
		ch <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID, Timestamp: clock.Now()}
		close(ch)
		return ch, nil
	}
	restarted := newManagerWithHarness(t, h, WithSessionCatalog(db), WithSessionInputQueueStore(db),
		WithNow(clock.Now), WithProviderPools(pools), WithProviderProxy(router))
	cleanupTestManager(t, restarted)
	restarted.recoverQuotaWaitSessionsForBoot(ctx)
	if !completed && !unconfirmed {
		waitForCondition(t, "only the continuation reaches the reserve", func() bool {
			live, ok := restarted.Get(s.ID)
			return ok && !live.IsPrompting() && len(prompts) > 0
		})
		// The replayed history keeps the original question. The request after it must not repeat the question.
		msg := <-prompts
		_, request, replayed := strings.Cut(msg, resumeReplayCloseTag)
		if !replayed || !strings.HasPrefix(request, "\n\nUser request:\n\n"+quotaSwitchHeader) ||
			strings.Contains(request, "question") {
			t.Fatalf("reserve got the original input: %q", msg)
		}
	}
	rows, err := db.ListPendingSessionInputs(ctx, s.ID)
	if err != nil || len(prompts) != 0 {
		t.Fatalf("unexpected reserve prompts = %d, %v", len(prompts), err)
	}
	if unconfirmed {
		if len(rows) != 1 || rows[0].QuotaWait == nil || !rows[0].QuotaWait.UnconfirmedWrite ||
			rows[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeContinue ||
			restarted.evaluateQuotaGateForEntry(nil, &rows[0]) != quotaGateKeep {
			t.Fatalf("expected a held continuation, got %+v", rows)
		}
		info, found, err := restarted.QuotaWaitForSession(ctx, s.ID)
		if err != nil || !found || info.State != QuotaWaitStateResumeOff {
			t.Fatalf("held wait = %+v, %v", info, err)
		}
	} else if len(rows) != 0 {
		t.Fatalf("unexpected pending messages = %+v", rows)
	}
}
