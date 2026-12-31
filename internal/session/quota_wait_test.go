package session

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

type mutableTestProviderPools struct {
	mu    sync.RWMutex
	pools map[string]ProviderPoolState
}

func newMutableTestProviderPools() *mutableTestProviderPools {
	return &mutableTestProviderPools{pools: make(map[string]ProviderPoolState)}
}

func (p *mutableTestProviderPools) Set(providerID, model string, state ProviderPoolState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pools[providerPoolTestKey(providerID, model)] = state
}

func (p *mutableTestProviderPools) Delete(providerID, model string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.pools, providerPoolTestKey(providerID, model))
}

func (p *mutableTestProviderPools) ProviderPool(providerID, model string) (ProviderPoolState, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if state, ok := p.pools[providerPoolTestKey(providerID, model)]; ok {
		return state, true
	}
	if state, ok := p.pools[providerPoolTestKey(providerID, "")]; ok {
		return state, true
	}
	return ProviderPoolState{}, false
}

func providerPoolTestKey(providerID, model string) string {
	return compozyconfig.CanonicalProviderName(strings.TrimSpace(providerID)) + "\x00" + strings.TrimSpace(model)
}

func openSessionQuotaTestDB(t testing.TB) *globaldb.GlobalDB {
	t.Helper()
	db, err := globaldb.Open(testutil.Context(t), filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatalf("globaldb.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := db.Close(context.Background()); closeErr != nil {
			t.Errorf("globaldb.Close() error = %v", closeErr)
		}
	})
	return db
}

type testQuotaClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestQuotaClock(t time.Time) *testQuotaClock {
	return &testQuotaClock{now: t}
}

func (c *testQuotaClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testQuotaClock) Advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

func newQuotaTestHarness(
	t testing.TB,
	clock *testQuotaClock,
	pools ProviderPools,
	router ProviderProxyRouter,
	extraOpts ...Option,
) (*harness, *globaldb.GlobalDB) {
	t.Helper()
	db := openSessionQuotaTestDB(t)
	opts := []Option{
		WithSessionCatalog(db),
		WithSessionInputQueueStore(db),
		WithNow(clock.Now),
	}
	if pools != nil {
		opts = append(opts, WithProviderPools(pools))
	}
	if router != nil {
		opts = append(opts, WithProviderProxy(router))
	}
	opts = append(opts, extraOpts...)
	h := newHarness(t, opts...)
	h.manager.SetWorkSignalSources(WorkSignalSource{
		Kind:   WorkSignalProviderQuota,
		Source: SignalSourceFunc(h.manager.QuotaWorkSignals),
	})
	return h, db
}

func TestQuotaWaitRowConstructionAndAttempts(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should preserve complete replay input and set provider_quota_resume on continue (UT-020)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			h, _ := newQuotaTestHarness(t, clock, pools, nil)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut020-row", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			req := promptRequest{
				turnID:                 "turn-orig-1",
				target:                 sess.ID,
				message:                "expanded message",
				authoredMessage:        "authored @file",
				humanIngress:           true,
				browserAnnotationsJSON: `[{"id":"ann-1"}]`,
				mentions:               []mention.Mention{{Raw: "@file", Kind: mention.KindFile, Path: "a.go"}},
				skillInvocations:       []commandpkg.Invocation{{Name: "test-skill", Raw: "/test-skill"}},
				attachments: []AttachmentMeta{
					{ID: "att-1", Name: "shot.png", MIMEType: "image/png", Bytes: 12},
				},
				runtime: &RuntimeSelection{Provider: "claude", Model: "claude-sonnet-4-6"},
				meta: acp.PromptMeta{
					Origin: &acp.PromptOriginMeta{Kind: acp.PromptOriginKindOperator},
				},
			}
			turnState := newPromptRequestDispatchState(sess, req, req.message)
			replayWait := &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-orig-1",
				Provider: "claude", Model: "claude-sonnet-4-6", RouteID: "r1",
				WaitStartedAt: now, RefusedAt: now, Attempt: 1,
			}
			replayInsert, err := h.manager.buildQuotaWaitInsert(
				sess.ID, 1, turnState.quotaInput, turnState.userMessage, turnState.turnSource, replayWait,
			)
			if err != nil {
				t.Fatalf("buildQuotaWaitInsert(replay) error = %v", err)
			}
			if replayInsert.Text != "authored @file" || !replayInsert.HumanIngress ||
				len(replayInsert.Attachments) != 1 || len(replayInsert.SkillInvocations) != 1 ||
				replayInsert.BrowserAnnotationsJSON != `[{"id":"ann-1"}]` ||
				!strings.Contains(replayInsert.MentionsJSON, "a.go") ||
				replayInsert.MessageID != "quota:turn-orig-1" {
				t.Fatalf("replay insert lost fields: %+v", replayInsert)
			}

			// Replay dispatch marks inputRecorded=true so no duplicate user_message event is written.
			dispatchReq := promptRequest{}
			h.manager.prepareQueuedQuotaWaitDispatch(
				testutil.Context(t),
				sess.ID,
				&queuedInput{quotaWait: replayWait},
				&dispatchReq,
			)
			if !dispatchReq.inputRecorded {
				t.Fatal("replay dispatch must set inputRecorded=true to prevent duplicate user_message")
			}

			continueWait := &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-orig-2",
				Provider: "claude", Model: "claude-sonnet-4-6", RouteID: "r1",
				WaitStartedAt: now, RefusedAt: now, Attempt: 2,
			}
			continueInsert, err := h.manager.buildQuotaWaitInsert(
				sess.ID, 1, turnState.quotaInput, turnState.userMessage, turnState.turnSource, continueWait,
			)
			if err != nil {
				t.Fatalf("buildQuotaWaitInsert(continue) error = %v", err)
			}
			if continueInsert.OwnerKind != store.SessionInputOwnerSynthetic || continueInsert.SyntheticPrompt == nil {
				t.Fatalf("continue insert must be synthetic: %+v", continueInsert)
			}
			var synMeta acp.PromptSyntheticMeta
			if err := json.Unmarshal(continueInsert.SyntheticPrompt.Metadata, &synMeta); err != nil {
				t.Fatalf("unmarshal synthetic metadata error = %v", err)
			}
			if synMeta.Kind != store.ProviderQuotaResumeKind {
				t.Fatalf("synthetic kind = %q, want %q", synMeta.Kind, store.ProviderQuotaResumeKind)
			}
		},
	)

	t.Run("Should back off repeated refusals, reset on progress, and stop on 5th refusal (UT-020)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(now)
		pools := newMutableTestProviderPools()
		reopens := now.Add(30 * time.Minute)
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		h, _ := newQuotaTestHarness(t, clock, pools, nil)

		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Name: "ut020-attempts", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		key := makeQuotaGateKey("r1", "claude", "")
		pool := ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true}

		var prevWait *store.SessionInputQuotaWait
		wantDelays := []time.Duration{0, time.Minute, 5 * time.Minute, 15 * time.Minute}
		for i := 1; i <= 4; i++ {
			ts := newPromptTurnDispatchState(sess, fmt.Sprintf("turn-a-%d", i), TurnSourceUser, "work")
			ts.quotaWait = prevWait
			if ok := h.manager.enterQuotaWaitOnRefusal(testutil.Context(t), ts, key, pool, now); !ok {
				t.Fatalf("attempt %d did not enter quota wait", i)
			}
			waits, err := h.manager.inputQueue.PendingQuotaWaits(testutil.Context(t), sess.ID)
			if err != nil || len(waits) == 0 {
				t.Fatalf("attempt %d pending waits = (%+v, %v)", i, waits, err)
			}
			latest := waits[len(waits)-1].QuotaWait
			if latest.Attempt != i {
				t.Fatalf("attempt = %d, want %d", latest.Attempt, i)
			}
			if wantDelays[i-1] == 0 && latest.NotBefore != nil {
				t.Fatalf("attempt 1 NotBefore = %v, want nil", latest.NotBefore)
			}
			if wantDelays[i-1] > 0 {
				if latest.NotBefore == nil || !latest.NotBefore.Equal(now.Add(wantDelays[i-1])) {
					t.Fatalf("attempt %d NotBefore = %v, want %v", i, latest.NotBefore, now.Add(wantDelays[i-1]))
				}
			}
			prevWait = latest.Clone()
			_, _ = h.manager.inputQueue.CancelQuotaWaits(testutil.Context(t), sess.ID, "")
		}

		// 5th consecutive refusal without progress stops automatic attempts and clears Waiting badge.
		ts5 := newPromptTurnDispatchState(sess, "turn-a-5", TurnSourceUser, "work")
		ts5.quotaWait = prevWait
		if ok := h.manager.enterQuotaWaitOnRefusal(testutil.Context(t), ts5, key, pool, now); !ok {
			t.Fatal("5th refusal should be handled as quota exhaustion")
		}
		if !ts5.quotaWaitExhausted || ts5.quotaWaitEntered {
			t.Fatalf(
				"5th refusal state: exhausted=%t entered=%t, want true/false",
				ts5.quotaWaitExhausted,
				ts5.quotaWaitEntered,
			)
		}
		if wait, waiting, err := h.manager.QuotaWaitForSession(
			testutil.Context(t),
			sess.ID,
		); err != nil || waiting ||
			wait != nil {
			t.Fatalf("QuotaWaitForSession after 5th refusal = (%+v, %t, %v), want cleared", wait, waiting, err)
		}
		// Replay row is kept until operator acts.
		kept, err := h.manager.inputQueue.PendingQuotaWaits(testutil.Context(t), sess.ID)
		if err != nil || len(kept) != 1 || kept[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay ||
			kept[0].QuotaWait.Attempt != 5 {
			t.Fatalf("kept replay rows = %+v, %v", kept, err)
		}

		// Progress resets the counter back to attempt 1.
		h.manager.quotaWaitTrack.resetProgress(sess.ID)
		tsReset := newPromptTurnDispatchState(sess, "turn-a-reset", TurnSourceUser, "work")
		tsReset.quotaProgressObserved = true
		attempt, _ := h.manager.advanceQuotaAttempt(sess.ID, tsReset, key, &reopens, now.Add(time.Hour))
		if attempt != 1 {
			t.Fatalf("attempt after progress = %d, want 1", attempt)
		}
	})
}

func TestBuildQuotaContinuePrompt(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should include fixed header, cap at 5 recent tool calls, redact secrets, and mark unknown results (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			h, _ := newQuotaTestHarness(t, clock, nil, nil)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut021-prompt", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			// Without tool calls, returns exact fixed header.
			emptyPrompt := h.manager.buildQuotaContinuePrompt(testutil.Context(t), sess.ID)
			if emptyPrompt != quotaContinuePromptHeader {
				t.Fatalf("empty prompt = %q, want exact header %q", emptyPrompt, quotaContinuePromptHeader)
			}

			// Record 7 tool calls (first 6 with results, 7th without result).
			ctx := testutil.Context(t)
			for i := 1; i <= 7; i++ {
				callID := fmt.Sprintf("tc-%d", i)
				callEv := acp.AgentEvent{
					Type:       acp.EventTypeToolCall,
					SessionID:  sess.ID,
					TurnID:     "turn-1",
					ToolCallID: callID,
					Tool:       fmt.Sprintf("tool_%d", i),
					Title:      fmt.Sprintf("run step %d with sk-ant-secret1234567890", i),
					Timestamp:  now.Add(time.Duration(i) * time.Second),
				}
				rawCall, marshalErr := json.Marshal(callEv)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				if _, _, err := h.manager.appendDurableSessionEvent(ctx, sess.ID, store.SessionEvent{
					ID:        fmt.Sprintf("ev-call-%d", i),
					SessionID: sess.ID,
					TurnID:    "turn-1",
					Type:      acp.EventTypeToolCall,
					AgentName: "coder",
					Content:   string(rawCall),
					Timestamp: callEv.Timestamp,
				}); err != nil {
					t.Fatal(err)
				}
				if i <= 6 {
					resEv := acp.AgentEvent{
						Type:       acp.EventTypeToolResult,
						SessionID:  sess.ID,
						TurnID:     "turn-1",
						ToolCallID: callID,
						Text:       fmt.Sprintf("ok-%d", i),
						Timestamp:  now.Add(time.Duration(i)*time.Second + 500*time.Millisecond),
					}
					rawRes, marshalErr := json.Marshal(resEv)
					if marshalErr != nil {
						t.Fatal(marshalErr)
					}
					if _, _, err := h.manager.appendDurableSessionEvent(ctx, sess.ID, store.SessionEvent{
						ID:        fmt.Sprintf("ev-res-%d", i),
						SessionID: sess.ID,
						TurnID:    "turn-1",
						Type:      acp.EventTypeToolResult,
						AgentName: "coder",
						Content:   string(rawRes),
						Timestamp: resEv.Timestamp,
					}); err != nil {
						t.Fatal(err)
					}
				}
			}

			got := h.manager.buildQuotaContinuePrompt(ctx, sess.ID)
			if !strings.HasPrefix(got, quotaContinuePromptHeader) {
				t.Fatalf("prompt missing exact header: %q", got)
			}
			if strings.Contains(got, "tool_1") || strings.Contains(got, "tool_2") {
				t.Fatalf("prompt must cap at 5 most recent tool calls, got: %s", got)
			}
			for i := 3; i <= 7; i++ {
				if !strings.Contains(got, fmt.Sprintf("tool_%d", i)) {
					t.Fatalf("prompt missing tool_%d: %s", i, got)
				}
			}
			if !strings.Contains(got, quotaContinueUnknownResult) {
				t.Fatalf("prompt missing unknown-result text %q: %s", quotaContinueUnknownResult, got)
			}
			if strings.Contains(got, "sk-ant-secret1234567890") {
				t.Fatalf("prompt leaked secret token: %s", got)
			}
		},
	)
}

func TestQuotaGateSchedulingAndPermits(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should release oldest first with probe stagger, stop on refusal, honor not_before, and release on proxy off (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			h, _ := newQuotaTestHarness(t, clock, pools, nil)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 15 * time.Millisecond
			h.manager.quotaGate.permitUnusedTTL = 40 * time.Millisecond

			dispatched := make(chan string, 16)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			// Register 3 sessions: s-old (oldest), s-mid (not_before in future), s-new (newest).
			h.manager.registerQuotaGateWait("s-new", key, now.Add(-1*time.Minute), time.Time{}, false, false)
			h.manager.registerQuotaGateWait("s-old", key, now.Add(-10*time.Minute), time.Time{}, false, false)
			h.manager.registerQuotaGateWait("s-mid", key, now.Add(-5*time.Minute), now.Add(5*time.Minute), false, false)

			// Pool opens -> s-old (oldest ready) releases immediately as probe.
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-old" {
				t.Fatalf("first released = %q, want s-old", got)
			}

			// s-old dispatches and produces first output -> next ready session (s-new, since s-mid has not_before) releases.
			h.manager.quotaGateOnDispatched("s-old")
			h.manager.quotaGateOnFirstOutput("s-old")
			if got := <-dispatched; got != "s-new" {
				t.Fatalf("second released = %q, want s-new (skipping not_before s-mid)", got)
			}

			// Refusal revokes unused permit on s-new and stops pool release.
			h.manager.quotaGateOnRefusal(key, "s-old")
			h.manager.quotaGate.mu.Lock()
			_, sNewHasPermit := h.manager.quotaGate.permits["s-new"]
			h.manager.quotaGate.mu.Unlock()
			if sNewHasPermit {
				t.Fatal("expected refusal to revoke unused permit for s-new")
			}

			// Proxy turned off releases s-mid once its not_before passes.
			now = clock.Advance(6 * time.Minute)
			pools.Delete("claude", "sonnet")
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-mid" {
				t.Fatalf("released on proxy off = %q, want s-mid", got)
			}

			// Permit covers one active turn at a time; ordinary non-wait inputs bypass gate.
			h.manager.quotaGateOnDispatched("s-mid")
			ordinaryEntry := &store.SessionInputQueueEntry{ID: "in-ord", SessionID: "s-mid", Text: "hello"}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, ordinaryEntry); dec != quotaGateRun {
				t.Fatalf("ordinary input decision = %v, want quotaGateRun", dec)
			}
			waitEntry := &store.SessionInputQueueEntry{
				ID: "in-wait", SessionID: "s-mid",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-x",
					Provider: "claude", Model: "sonnet", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, waitEntry); dec != quotaGateHold {
				t.Fatalf("second wait row while activeTurn=true decision = %v, want quotaGateHold", dec)
			}
			h.manager.quotaGateOnTurnFinished("s-mid", true)
			if dec := h.manager.evaluateQuotaGateForEntry(nil, waitEntry); dec != quotaGateRun {
				t.Fatalf("wait row after turn finished with hasMoreRows decision = %v, want quotaGateRun", dec)
			}
			h.manager.quotaGateOnTurnFinished("s-mid", false)
			h.manager.quotaGate.mu.Lock()
			_, stillPermitted := h.manager.quotaGate.permits["s-mid"]
			h.manager.quotaGate.mu.Unlock()
			if stillPermitted {
				t.Fatal("expected permit to be revoked after turn finished with no more rows")
			}
		},
	)
}

func TestSilentQuotaTurnCheck(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should write wait row first and cancel turn only when pool is waiting and idle for 2 minutes (UT-024)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolUnknown, RouteID: "r1", ResumeSessions: true,
			})
			h, _ := newQuotaTestHarness(t, clock, pools, nil)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut024-silent", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			var cancelObservedWaitRow bool
			var cancelCalls int
			h.driver.cancelHook = func(_ *fakeProcess) error {
				cancelCalls++
				waits, qErr := h.manager.inputQueue.PendingQuotaWaits(testutil.Context(t), sess.ID)
				cancelObservedWaitRow = qErr == nil && len(waits) == 1
				return nil
			}

			// Simulate active turn with last progress 3 minutes ago.
			sess.mu.Lock()
			sess.currentTurnID = "turn-silent-1"
			sess.currentPromptMessage = "do the silent task"
			sess.supervisionProgressAt = now.Add(-3 * time.Minute)
			sess.mu.Unlock()

			// Guard 1: pool is unknown -> must NOT trigger.
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("unknown pool triggered silent cancel (%d calls)", cancelCalls)
			}

			// Switch pool to waiting, but open tool call -> must NOT trigger.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			sess.mu.Lock()
			sess.openToolCalls = map[string]bool{"tc-1": true}
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("open tool call triggered silent cancel (%d calls)", cancelCalls)
			}

			// Clear tool call, open permission -> must NOT trigger.
			sess.mu.Lock()
			sess.openToolCalls = nil
			sess.PendingPermissionCount = 1
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("open permission triggered silent cancel (%d calls)", cancelCalls)
			}

			// Clear permission, progress only 1 minute ago -> must NOT trigger.
			sess.mu.Lock()
			sess.PendingPermissionCount = 0
			sess.supervisionProgressAt = now.Add(-1 * time.Minute)
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("<2m silence triggered silent cancel (%d calls)", cancelCalls)
			}

			// Progress 2 minutes ago + pool waiting + no tool + no permission -> writes wait row FIRST then cancels.
			sess.mu.Lock()
			sess.supervisionProgressAt = now.Add(-2 * time.Minute)
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 1 {
				t.Fatalf("cancelCalls = %d, want 1", cancelCalls)
			}
			if !cancelObservedWaitRow {
				t.Fatal("wait row was not persisted BEFORE CancelPromptWithCause ran")
			}
			if !h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-silent-1") {
				t.Fatal("expected silent cancel flag to be recorded for turn-silent-1")
			}
		},
	)
}

func TestQuotaWorkSignalsBadgesIdleReleaseAndQuietTimer(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should prioritize provider_quota waiting_on, allow idle release, reset quiet timer, and avoid early-stop false alarm (UT-034)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			until := now.Add(time.Hour)
			quotaSignal := WorkSignal{
				Kind:           WorkSignalProviderQuota,
				Since:          now.Add(-5 * time.Minute),
				Ref:            "claude",
				OutsideRuntime: true,
				QuotaWait: &QuotaWaitInfo{
					Provider: "claude",
					Since:    now.Add(-5 * time.Minute),
					Until:    &until,
					Attempt:  1,
				},
			}

			// WaitingOn precedence: provider_quota > sessions > monitor.
			got := WaitingOnFor([]WorkSignal{
				{Kind: WorkSignalActiveMonitor},
				{Kind: WorkSignalActiveChild},
				quotaSignal,
			})
			if got != WaitingOnProviderQuota {
				t.Fatalf("WaitingOnFor() = %q, want %q", got, WaitingOnProviderQuota)
			}

			// BadgeForInfo returns waiting for active and shutdown-stopped quota-waiting sessions.
			activeInfo := &Info{
				State:       StateActive,
				Supervision: &SupervisionState{WorkSignals: []WorkSignal{quotaSignal}},
			}
			if badge := BadgeForInfo(activeInfo); badge != BadgeWaiting {
				t.Fatalf("active quota wait badge = %q, want %q", badge, BadgeWaiting)
			}
			stoppedInfo := &Info{
				State:      StateStopped,
				StopReason: store.StopShutdown,
				QuotaWait:  quotaSignal.QuotaWait,
			}
			if badge := BadgeForInfo(stoppedInfo); badge != BadgeWaiting {
				t.Fatalf("shutdown-stopped quota wait badge = %q, want %q", badge, BadgeWaiting)
			}
			// Higher-priority auth/input still wins.
			authInfo := &Info{
				State:                  StateActive,
				PendingPermissionCount: 1,
				Supervision:            &SupervisionState{WorkSignals: []WorkSignal{quotaSignal}},
			}
			if badge := BadgeForInfo(authInfo); badge != BadgeWaitingForAuth {
				t.Fatalf("auth precedence badge = %q, want %q", badge, BadgeWaitingForAuth)
			}

			// runtimeWorkPending returns false -> idle release allowed during quota wait.
			state := &SupervisionState{WorkSignals: []WorkSignal{quotaSignal}}
			if runtimeWorkPending(state) {
				t.Fatal("runtimeWorkPending() = true during provider_quota wait, want false so idle release can run")
			}

			// Quiet timer resets while provider_quota signal is present.
			sess := &Session{
				ID:                    "sess-quiet",
				State:                 StateActive,
				supervisionQuietSince: now.Add(-10 * time.Minute),
			}
			updateSupervisionQuietStateLocked(sess, state, compozyconfig.QuietPolicy{
				WarningAfter: time.Minute, StopAfterQuiet: 2 * time.Minute,
			}, now, true)
			if !sess.supervisionQuietSince.IsZero() || state.QuietWarning != nil {
				t.Fatalf("quiet state not reset during provider_quota wait: since=%v warning=%+v",
					sess.supervisionQuietSince, state.QuietWarning)
			}

			// earlyStopSnapshot preserves WorkSignalProviderQuota so supervisionProvesNoOpenWork is false.
			snap, held := earlyStopSnapshot(activeInfo)
			if held || supervisionProvesNoOpenWork(snap.Supervision) {
				t.Fatalf("earlyStopSnapshot stripped provider_quota or proved no open work: held=%t", held)
			}
		},
	)
}

func TestQuotaRefusalDecisionTable(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should exclude internal/loop/act owners, honor resume_sessions=false, and pick replay vs continue (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(45 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			h, _ := newQuotaTestHarness(t, clock, pools, nil)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut035-decisions", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			rateLimitEvent := acp.AgentEvent{
				Type: acp.EventTypeError,
				ProviderError: &acp.ProviderError{
					Code: acp.ProviderErrorRateLimited, Message: "rate limited",
				},
			}

			// Loop turn excluded; observe attaches pool ReopensAt onto RetryAt and does NOT suppress failure marker.
			loopTurn := newPromptTurnDispatchState(sess, "turn-loop", TurnSourceSynthetic, "loop")
			loopTurn.loopRunID = "loop-run-1"
			evCopy := rateLimitEvent
			if suppress := h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, loopTurn, &evCopy); suppress {
				t.Fatal("excluded loop turn must not suppress failure marker")
			}
			if evCopy.ProviderError.RetryAt == nil || !evCopy.ProviderError.RetryAt.Equal(reopens) {
				t.Fatalf("excluded turn RetryAt = %v, want pool ReopensAt %v", evCopy.ProviderError.RetryAt, reopens)
			}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), loopTurn, evCopy) {
				t.Fatal("excluded loop turn must not enter quota wait")
			}

			// Automation act turn excluded.
			actTurn := newPromptTurnDispatchState(sess, "turn-act", TurnSourceSynthetic, "act")
			actTurn.quotaInput = &quotaTurnInputSnapshot{syntheticKind: acp.PromptSyntheticKindAutomationAct}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), actTurn, rateLimitEvent) {
				t.Fatal("automation act turn must not enter quota wait")
			}

			// resume_sessions=false keeps failure but surfaces waiting/until without writing auto-continue row.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: false,
			})
			offTurn := newPromptTurnDispatchState(sess, "turn-off", TurnSourceUser, "work")
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), offTurn, rateLimitEvent) {
				t.Fatal("resume_sessions=false must not auto-continue")
			}
			waitInfo, waiting, err := h.manager.QuotaWaitForSession(testutil.Context(t), sess.ID)
			if err != nil || !waiting || waitInfo == nil || waitInfo.Until == nil || !waitInfo.Until.Equal(reopens) {
				t.Fatalf("resume_sessions=false QuotaWaitForSession = (%+v, %t, %v)", waitInfo, waiting, err)
			}
			if rows, qErr := h.manager.inputQueue.PendingQuotaWaits(
				testutil.Context(t),
				sess.ID,
			); qErr != nil ||
				len(rows) != 0 {
				t.Fatalf("resume_sessions=false wrote wait rows: %+v, %v", rows, qErr)
			}

			// Pool open/unknown/no_account keeps present behavior (returns false).
			for _, st := range []ProviderPoolStatus{ProviderPoolOpen, ProviderPoolUnknown, ProviderPoolNoAccount} {
				pools.Set("claude", "", ProviderPoolState{Status: st, RouteID: "r1", ResumeSessions: true})
				turn := newPromptTurnDispatchState(sess, "turn-"+string(st), TurnSourceUser, "work")
				if h.manager.settleProviderQuotaTurn(testutil.Context(t), turn, rateLimitEvent) {
					t.Fatalf("pool status %q must not enter quota wait", st)
				}
			}

			// Mode selection: before output -> replay; after output -> continue.
			turnBefore := newPromptTurnDispatchState(sess, "t-before", TurnSourceUser, "hi")
			if mode := quotaWaitModeForTurn(turnBefore); mode != store.SessionInputQuotaWaitModeReplay {
				t.Fatalf("mode before output = %q, want replay", mode)
			}
			turnAfter := newPromptTurnDispatchState(sess, "t-after", TurnSourceUser, "hi")
			turnAfter.recovery = &promptRecoveryState{workObserved: true}
			if mode := quotaWaitModeForTurn(turnAfter); mode != store.SessionInputQuotaWaitModeContinue {
				t.Fatalf("mode after output = %q, want continue", mode)
			}
		},
	)
}

func TestSubagentQuotaWaitBehavior(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should keep child open with waiting_for_quota and until, skip recovery finalize, and return state on wait timeout (UT-036)",
		func(t *testing.T) {
			t.Parallel()
			s, db, rt := newSubagentTestService(t)
			until := time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC)

			row := requireSubagent(t, s, subagentTestRequest())
			childID := *row.ChildSessionID

			// Child enters quota wait: turn ends (Active=false) while WaitingForQuota=true.
			rt.mu.Lock()
			snap := rt.snapshots[childID]
			snap.Active = false
			snap.WaitingForQuota = true
			snap.QuotaWaitUntil = &until
			rt.snapshots[childID] = snap
			rt.mu.Unlock()

			// Settlement keeps child open in waiting status and sends NO parent wake.
			if err := s.OnChildSettled(testutil.Context(t), childID); err != nil {
				t.Fatalf("OnChildSettled() error = %v", err)
			}
			got, err := s.Status(testutil.Context(t), subagentTestRequest().Caller, row.ID)
			if err != nil {
				t.Fatalf("Status() error = %v", err)
			}
			if store.IsSubagentStatusTerminal(got.Status) || got.Status != store.SubagentStatusWaiting ||
				!got.WaitingForQuota || got.QuotaWaitUntil == nil || !got.QuotaWaitUntil.Equal(until) {
				t.Fatalf("Status() while quota-waiting = %+v", got)
			}
			db.mu.Lock()
			wakeCount := len(db.wakes)
			db.mu.Unlock()
			if wakeCount != 0 {
				t.Fatalf("wakes created while child waits for quota = %d, want 0", wakeCount)
			}

			// Recovery skips finalizing a quota-waiting child.
			storedRow, err := db.GetSubagent(testutil.Context(t), "ws", row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.recoverChild(testutil.Context(t), &storedRow); err != nil {
				t.Fatalf("recoverChild() error = %v", err)
			}
			afterRecover, err := s.Get(testutil.Context(t), "ws", row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if store.IsSubagentStatusTerminal(afterRecover.Status) || !afterRecover.WaitingForQuota {
				t.Fatalf("recoverChild finalized quota-waiting subagent: %+v", afterRecover)
			}

			// mode=wait timeout returns current state with WaitTimedOut=true, WaitingForQuota=true, Until set.
			timedOut, err := s.wait(testutil.Context(t), &storedRow, 5*time.Millisecond)
			if err != nil {
				t.Fatalf("wait() error = %v", err)
			}
			if !timedOut.WaitTimedOut || !timedOut.WaitingForQuota ||
				timedOut.QuotaWaitUntil == nil || !timedOut.QuotaWaitUntil.Equal(until) {
				t.Fatalf("wait() timeout result = %+v, want WaitTimedOut+WaitingForQuota+Until", timedOut)
			}

			// Parent stop cancels child and produces at most one settlement.
			if err := s.OnParentStopped(testutil.Context(t), "parent"); err != nil {
				t.Fatalf("OnParentStopped() error = %v", err)
			}
			finalRow, err := s.Get(testutil.Context(t), "ws", row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if finalRow.Status != store.SubagentStatusCanceled {
				t.Fatalf("final status after parent stop = %q, want %q", finalRow.Status, store.SubagentStatusCanceled)
			}
			rt.mu.Lock()
			stopped := slices.Clone(rt.stopped)
			rt.mu.Unlock()
			if !slices.Contains(stopped, childID) {
				t.Fatalf("expected child %q to be stopped on parent stop; stopped=%v", childID, stopped)
			}
		},
	)
}

var _ = transcript.MarkerProviderQuotaWait
