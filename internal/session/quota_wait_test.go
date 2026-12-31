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

func newBoundTestProxyRouter(providerID, routeID string) *mutableTestProxyRouter {
	r := &mutableTestProxyRouter{}
	if strings.TrimSpace(providerID) != "" && strings.TrimSpace(routeID) != "" {
		r.SetRoute(providerID, acp.NewProviderRoute(
			routeID,
			"main",
			"anthropic",
			"http://127.0.0.1:8317",
			nil,
		))
	}
	return r
}

func openSessionQuotaTestDB(t testing.TB) *globaldb.GlobalDB {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(testutil.Context(t), filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatalf("globaldb.OpenGlobalDB() error = %v", err)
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

func TestQuotaRefusalDecisionTable(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should apply refusal decision table across pool states, owners, bound routes, and direct profiles (UT-020)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(45 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut020-decisions", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			rateLimitEvent := acp.AgentEvent{
				Type:  acp.EventTypeError,
				Error: "rate limited",
				ProviderError: &acp.ProviderErrorDiagnostic{
					Code:     acp.ProviderErrorRateLimited,
					Provider: "claude",
					Guidance: "rate limited",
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
			if evCopy.ProviderError.QuotaWait {
				t.Fatal("excluded turn must not set provider_error.quota_wait")
			}
			if rawExcluded, mErr := json.Marshal(evCopy.ProviderError); mErr != nil ||
				strings.Contains(string(rawExcluded), `"quota_wait"`) {
				t.Fatalf("excluded provider_error JSON must omit quota_wait: %s (err=%v)", rawExcluded, mErr)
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

			// Managed / Goal turn excluded.
			managedTurn := newPromptTurnDispatchState(sess, "turn-goal", TurnSourceSynthetic, "goal")
			managedTurn.managed = &managedInputExecution{}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), managedTurn, rateLimitEvent) {
				t.Fatal("managed Goal turn must not enter quota wait")
			}

			// Internal role session excluded.
			internalSess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut020-internal", Workspace: h.workspaceID,
				Lineage: &store.SessionLineage{SpawnRole: SpawnRoleAutoTitle},
			}))
			if err != nil {
				t.Fatalf("Create(internal) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, internalSess.ID) })
			internalTurn := newPromptTurnDispatchState(internalSess, "turn-internal", TurnSourceSynthetic, "title")
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), internalTurn, rateLimitEvent) {
				t.Fatal("internal role session must not enter quota wait")
			}

			// Direct active turn (empty bound route) while global proxy pool is waiting must NOT enter proxy wait.
			directRouter := newBoundTestProxyRouter("", "")
			hDirect, _ := newQuotaTestHarness(t, clock, pools, directRouter)
			directSess, err := hDirect.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut020-direct-turn", Workspace: hDirect.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(direct) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, hDirect, directSess.ID) })
			directTurn := newPromptTurnDispatchState(directSess, "turn-direct", TurnSourceUser, "work")
			if hDirect.manager.settleProviderQuotaTurn(testutil.Context(t), directTurn, rateLimitEvent) {
				t.Fatal("direct active turn with empty bound route must not enter proxy quota wait")
			}

			// bound_secret and none auth profiles bypass proxy even if pool is waiting.
			for _, authMode := range []compozyconfig.ProviderAuthMode{
				compozyconfig.ProviderAuthModeBoundSecret,
				compozyconfig.ProviderAuthModeNone,
			} {
				orig := sess.providerRoutingSnapshot()
				sess.mu.Lock()
				origEffective := sess.effectiveProviderAuthMode
				sess.effectiveProviderAuthMode = authMode
				sess.mu.Unlock()
				bypass := orig
				bypass.AuthMode = authMode
				sess.setProviderRouting(bypass)
				bypassTurn := newPromptTurnDispatchState(sess, "turn-bypass-"+string(authMode), TurnSourceUser, "work")
				entered := h.manager.settleProviderQuotaTurn(testutil.Context(t), bypassTurn, rateLimitEvent)
				sess.setProviderRouting(orig)
				sess.mu.Lock()
				sess.effectiveProviderAuthMode = origEffective
				sess.mu.Unlock()
				if entered {
					t.Fatalf("auth_mode=%q profile must not enter proxy quota wait", authMode)
				}
			}

			// Mismatched route identity (turn bound to r1, pool reports r2) must NOT match.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r2", ReopensAt: &reopens, ResumeSessions: true,
			})
			mismatchTurn := newPromptTurnDispatchState(sess, "turn-mismatch", TurnSourceUser, "work")
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), mismatchTurn, rateLimitEvent) {
				t.Fatal("mismatched route identity (r1 vs r2) must not enter quota wait")
			}

			// resume_sessions=false keeps failure but surfaces resume_off/until without writing auto-continue row.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: false,
			})
			offTurn := newPromptTurnDispatchState(sess, "turn-off", TurnSourceUser, "work")
			offEv := rateLimitEvent
			if h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, offTurn, &offEv) {
				t.Fatal("resume_sessions=false must not suppress failure marker")
			}
			if offEv.ProviderError.QuotaWait {
				t.Fatal("resume_sessions=false must not set provider_error.quota_wait")
			}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), offTurn, rateLimitEvent) {
				t.Fatal("resume_sessions=false must not auto-continue")
			}
			waitInfo, waiting, err := h.manager.QuotaWaitForSession(testutil.Context(t), sess.ID)
			if err != nil || !waiting || waitInfo == nil || waitInfo.Until == nil || !waitInfo.Until.Equal(reopens) ||
				waitInfo.State != QuotaWaitStateResumeOff || waitInfo.MessageWaiting {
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

			// Pool waiting + bound route r1 + resume_sessions=true enters quota wait and marks provider_error.quota_wait.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			okTurn := newPromptTurnDispatchState(sess, "turn-enter-ok", TurnSourceUser, "work")
			okEv := rateLimitEvent
			if !h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, okTurn, &okEv) ||
				!okEv.ProviderError.QuotaWait {
				t.Fatalf(
					"waiting pool refusal must suppress failure and set provider_error.quota_wait: %+v",
					okEv.ProviderError,
				)
			}
			if !h.manager.settleProviderQuotaTurn(testutil.Context(t), okTurn, okEv) ||
				!okTurn.quotaWaitEntered {
				t.Fatal("waiting pool with matching bound route should enter quota wait")
			}
			waitAfterEnter, okAfterEnter, err := h.manager.QuotaWaitForSession(testutil.Context(t), sess.ID)
			if err != nil || !okAfterEnter || waitAfterEnter == nil ||
				waitAfterEnter.State != QuotaWaitStateWaiting || !waitAfterEnter.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession after operator replay = (%+v, %t, %v), want waiting + message_waiting=true",
					waitAfterEnter,
					okAfterEnter,
					err,
				)
			}

			// Turning resume_sessions off while a replay row waits reports state=resume_off and keeps message_waiting=true.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: false,
			})
			waitResumeOff, okResumeOff, err := h.manager.QuotaWaitForSession(testutil.Context(t), sess.ID)
			if err != nil || !okResumeOff || waitResumeOff == nil ||
				waitResumeOff.State != QuotaWaitStateResumeOff || !waitResumeOff.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession with resume_sessions=false = (%+v, %t, %v), want resume_off + message_waiting=true",
					waitResumeOff,
					okResumeOff,
					err,
				)
			}

			// Synthetic wake replay wait reports message_waiting=false.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			synSess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut020-synthetic", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(synthetic) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, synSess.ID) })
			synTurn := newPromptTurnDispatchState(synSess, "turn-syn-1", TurnSourceSynthetic, "wake up")
			synTurn.quotaInput = &quotaTurnInputSnapshot{
				text:       "wake up",
				turnSource: TurnSourceSynthetic,
				synthetic:  &acp.PromptSyntheticMeta{Kind: subagentWakeKind},
			}
			if !h.manager.settleProviderQuotaTurn(testutil.Context(t), synTurn, rateLimitEvent) {
				t.Fatal("synthetic wake turn should enter quota wait")
			}
			synWait, synOK, err := h.manager.QuotaWaitForSession(testutil.Context(t), synSess.ID)
			if err != nil || !synOK || synWait == nil ||
				synWait.State != QuotaWaitStateWaiting || synWait.MessageWaiting {
				t.Fatalf("synthetic wake QuotaWaitForSession = (%+v, %t, %v), want waiting + message_waiting=false",
					synWait, synOK, err)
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

func TestSilentQuotaTurnCheck(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should persist wait row before cancel only on matching waiting route after 2m without tools permissions or questions (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolUnknown, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut021-silent", Workspace: h.workspaceID,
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

			// Guard 2: mismatched route identity (r1 vs r2) -> must NOT trigger.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r2", ResumeSessions: true,
			})
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("mismatched route triggered silent cancel (%d calls)", cancelCalls)
			}

			// Switch pool to waiting matching r1; open tool call -> must NOT trigger.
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

			// Guard 3: open permission -> must NOT trigger.
			sess.mu.Lock()
			sess.openToolCalls = nil
			sess.PendingPermissionCount = 1
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("open permission triggered silent cancel (%d calls)", cancelCalls)
			}

			// Guard 4: pending question / clarification -> must NOT trigger.
			sess.mu.Lock()
			sess.PendingPermissionCount = 0
			sess.PendingClarifyCount = 1
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("pending clarification triggered silent cancel (%d calls)", cancelCalls)
			}

			// Guard 5: progress only 1 minute ago -> must NOT trigger.
			sess.mu.Lock()
			sess.PendingClarifyCount = 0
			sess.supervisionProgressAt = now.Add(-1 * time.Minute)
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls != 0 {
				t.Fatalf("<2m silence triggered silent cancel (%d calls)", cancelCalls)
			}

			// Guard 6: direct-profile auth mode (bound_secret / none) -> must NOT trigger.
			sess.mu.Lock()
			sess.supervisionProgressAt = now.Add(-2 * time.Minute)
			sess.mu.Unlock()
			origRoute := sess.providerRoutingSnapshot()
			for _, mode := range []compozyconfig.ProviderAuthMode{
				compozyconfig.ProviderAuthModeBoundSecret,
				compozyconfig.ProviderAuthModeNone,
			} {
				bypass := origRoute
				bypass.AuthMode = mode
				sess.setProviderRouting(bypass)
				h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
				if cancelCalls != 0 {
					sess.setProviderRouting(origRoute)
					t.Fatalf("auth_mode=%q triggered silent cancel (%d calls)", mode, cancelCalls)
				}
			}
			sess.setProviderRouting(origRoute)

			// Guard 7: direct turn (no bound route) -> must NOT trigger.
			hDirect, _ := newQuotaTestHarness(t, clock, pools, nil)
			directSess, err := hDirect.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut021-direct-silent", Workspace: hDirect.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(direct) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, hDirect, directSess.ID) })
			var directCancels int
			hDirect.driver.cancelHook = func(_ *fakeProcess) error {
				directCancels++
				return nil
			}
			directSess.mu.Lock()
			directSess.currentTurnID = "turn-direct-silent"
			directSess.supervisionProgressAt = now.Add(-3 * time.Minute)
			directSess.mu.Unlock()
			hDirect.manager.checkSilentQuotaTurn(testutil.Context(t), directSess, nil, now)
			if directCancels != 0 {
				t.Fatalf("direct turn triggered silent cancel (%d calls)", directCancels)
			}

			// Passing case: >=2m silence + waiting pool matching r1 + no tool/permission/question -> writes row FIRST then cancels.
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

func TestBuildQuotaContinuePrompt(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should include fixed header, cap at 5 recent tool calls, redact secrets, and mark unknown results (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			h, _ := newQuotaTestHarness(t, clock, nil, nil)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut022-prompt", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			emptyPrompt := h.manager.buildQuotaContinuePrompt(testutil.Context(t), sess.ID)
			if emptyPrompt != quotaContinuePromptHeader {
				t.Fatalf("empty prompt = %q, want exact header %q", emptyPrompt, quotaContinuePromptHeader)
			}

			ctx := testutil.Context(t)
			for i := 1; i <= 7; i++ {
				callID := fmt.Sprintf("tc-%d", i)
				callEv := acp.AgentEvent{
					Type:       acp.EventTypeToolCall,
					SessionID:  sess.ID,
					TurnID:     "turn-1",
					ToolCallID: callID,
					Title:      fmt.Sprintf("run step %d with sk-ant-secret1234567890", i),
					Timestamp:  now.Add(time.Duration(i) * time.Second),
				}.WithTool(fmt.Sprintf("tool_%d", i), nil, false)
				rawCall, marshalErr := transcript.MarshalAgentEvent(callEv)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				if _, _, err := h.manager.appendDurableSessionEvent(ctx, sess.ID, store.SessionEvent{
					ID:        fmt.Sprintf("ev-call-%d", i),
					SessionID: sess.ID,
					TurnID:    "turn-1",
					Type:      acp.EventTypeToolCall,
					AgentName: "coder",
					Content:   rawCall,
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
					rawRes, marshalErr := transcript.MarshalAgentEvent(resEv)
					if marshalErr != nil {
						t.Fatal(marshalErr)
					}
					if _, _, err := h.manager.appendDurableSessionEvent(ctx, sess.ID, store.SessionEvent{
						ID:        fmt.Sprintf("ev-res-%d", i),
						SessionID: sess.ID,
						TurnID:    "turn-1",
						Type:      acp.EventTypeToolResult,
						AgentName: "coder",
						Content:   rawRes,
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
		"Should enforce probe-first FIFO release, row-bound permits, revocation on pool change, ordered proxy-off, and stale timer safety (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 15 * time.Millisecond
			h.manager.quotaGate.permitUnusedTTL = 40 * time.Millisecond

			dispatched := make(chan string, 16)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			h.manager.registerQuotaGateWait("s-new", key, now.Add(-1*time.Minute), time.Time{}, false, false, "in-new")
			h.manager.registerQuotaGateWait("s-old", key, now.Add(-10*time.Minute), time.Time{}, false, false, "in-old")
			h.manager.registerQuotaGateWait(
				"s-mid",
				key,
				now.Add(-5*time.Minute),
				now.Add(5*time.Minute),
				false,
				false,
				"in-mid",
			)

			// routeChanged with unknown or no_account or resume_sessions=false must NEVER release.
			for _, st := range []ProviderPoolState{
				{Status: ProviderPoolUnknown, RouteID: "r2", ResumeSessions: true},
				{Status: ProviderPoolNoAccount, RouteID: "r2", ResumeSessions: true},
				{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: false},
			} {
				pools.Set("claude", "sonnet", st)
				h.manager.ProviderPoolChanged("claude")
				select {
				case got := <-dispatched:
					t.Fatalf("state %+v unexpectedly released %q", st, got)
				default:
				}
			}

			// Pool opens -> evaluateQuotaGateForEntry without permit still holds (never self-grants).
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			unpermittedWait := &store.SessionInputQueueEntry{
				ID: "in-old", SessionID: "s-old",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-old",
					Provider: "claude", Model: "sonnet", RouteID: "r1",
					WaitStartedAt: now.Add(-10 * time.Minute), RefusedAt: now.Add(-10 * time.Minute), Attempt: 1,
				},
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, unpermittedWait); dec != quotaGateHold {
				t.Fatalf("unpermitted wait on open pool = %v, want quotaGateHold (no self-grant)", dec)
			}

			// ProviderPoolChanged releases s-old alone as probe.
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-old" {
				t.Fatalf("first released = %q, want s-old", got)
			}
			select {
			case got := <-dispatched:
				t.Fatalf("expected only probe s-old before first output, also got %q", got)
			default:
			}

			// Row-bound permit: in-old is allowed, later-arrived in-later is denied.
			laterWait := &store.SessionInputQueueEntry{
				ID: "in-later", SessionID: "s-old",
				QuotaWait: unpermittedWait.QuotaWait,
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, unpermittedWait); dec != quotaGateRun {
				t.Fatalf("permitted wait in-old = %v, want quotaGateRun", dec)
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, laterWait); dec != quotaGateHold {
				t.Fatalf("later arrival in-later under s-old permit = %v, want quotaGateHold", dec)
			}

			// s-old dispatches and produces first output -> next ready session (s-new, skipping not_before s-mid) releases.
			// Between permit grant and first output, continuing state stays active and clears on first output.
			h.manager.quotaGateOnDispatched("s-old", "in-old")
			h.manager.quotaGateSetContinuing("s-old", &QuotaWaitInfo{
				Provider: "claude", Since: now.Add(-10 * time.Minute), Attempt: 1,
				State: QuotaWaitStateContinuing, MessageWaiting: false,
			})
			if contInfo, contOK, contErr := h.manager.QuotaWaitForSession(
				testutil.Context(t),
				"s-old",
			); contErr != nil ||
				!contOK || contInfo == nil ||
				contInfo.State != QuotaWaitStateContinuing {
				t.Fatalf("QuotaWaitForSession during permit->first-output = (%+v, %t, %v), want continuing",
					contInfo, contOK, contErr)
			}
			h.manager.quotaGateOnFirstOutput("s-old")
			if afterFirst, afterOK, afterErr := h.manager.QuotaWaitForSession(
				testutil.Context(t),
				"s-old",
			); afterErr != nil ||
				afterOK ||
				afterFirst != nil {
				t.Fatalf("QuotaWaitForSession after first output = (%+v, %t, %v), want cleared",
					afterFirst, afterOK, afterErr)
			}
			if got := <-dispatched; got != "s-new" {
				t.Fatalf("second released = %q, want s-new (skipping not_before s-mid)", got)
			}

			// Exhausted wait row (attempt >= 5) must stay out of quotaGate completely.
			exhaustedWait := &store.SessionInputQueueEntry{
				ID: "in-exhaust", SessionID: "s-exhaust",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-exhaust",
					Provider: "claude", Model: "sonnet", RouteID: "r1",
					WaitStartedAt: now.Add(-20 * time.Minute), RefusedAt: now, Attempt: quotaGateMaxRefusals,
				},
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, exhaustedWait); dec != quotaGateKeep {
				t.Fatalf("exhausted wait gate decision = %v, want quotaGateKeep", dec)
			}
			h.manager.quotaGate.mu.Lock()
			_, exhaustedInGate := h.manager.quotaGate.sessions["s-exhaust"]
			h.manager.quotaGate.mu.Unlock()
			if exhaustedInGate {
				t.Fatal("attempts_ended session must not enter quotaGate or release order")
			}

			// Post-claim / pre-dispatch revocation: if pool turns unknown/waiting/resume_sessions=false,
			// s-new's previously granted permit is revoked and held/kept.
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolUnknown, RouteID: "r1", ResumeSessions: true,
			})
			sNewWait := &store.SessionInputQueueEntry{
				ID: "in-new", SessionID: "s-new",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-new",
					Provider: "claude", Model: "sonnet", RouteID: "r1",
					WaitStartedAt: now.Add(-1 * time.Minute), RefusedAt: now.Add(-1 * time.Minute), Attempt: 1,
				},
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, sNewWait); dec != quotaGateKeep {
				t.Fatalf("permit when pool turned unknown = %v, want quotaGateKeep", dec)
			}
			h.manager.quotaGate.mu.Lock()
			_, sNewStillPermitted := h.manager.quotaGate.permits["s-new"]
			h.manager.quotaGate.mu.Unlock()
			if sNewStillPermitted {
				t.Fatal("expected permit for s-new to be revoked when pool turned unknown")
			}

			// Stale pool timer & stale permit expiry timer are strict no-ops.
			h.manager.quotaGate.mu.Lock()
			stalePoolSeq := uint64(0)
			if p := h.manager.quotaGate.pools[key]; p != nil {
				stalePoolSeq = p.timerSeq
				p.timerSeq++
			}
			h.manager.quotaGate.mu.Unlock()
			h.manager.onQuotaGatePoolTimer(key, stalePoolSeq)
			select {
			case got := <-dispatched:
				t.Fatalf("stale pool timer unexpectedly dispatched %q", got)
			default:
			}

			// Refusal stops pool release and revokes unused permits.
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-new" {
				t.Fatalf("re-released = %q, want s-new", got)
			}
			h.manager.quotaGateOnRefusal(key, "s-old")
			h.manager.quotaGate.mu.Lock()
			_, sNewAfterRefusal := h.manager.quotaGate.permits["s-new"]
			h.manager.quotaGate.mu.Unlock()
			if sNewAfterRefusal {
				t.Fatal("expected refusal to revoke unused permit for s-new")
			}

			// Proxy turned off releases waiting sessions in ordered probe-first fashion (not burst).
			now = clock.Advance(6 * time.Minute)
			pools.Delete("claude", "sonnet")
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-mid" {
				t.Fatalf("first ordered proxy-off release = %q, want s-mid (older than s-new)", got)
			}
			select {
			case got := <-dispatched:
				t.Fatalf("proxy-off burst-released %q before probe s-mid settled", got)
			default:
			}

			// Unused permit expires and advances unsettled probe to s-new.
			h.manager.quotaGate.mu.Lock()
			sMidPermit := h.manager.quotaGate.permits["s-mid"]
			sMidSeq := sMidPermit.expirySeq
			h.manager.quotaGate.mu.Unlock()
			// Stale seq is a no-op.
			h.manager.expireUnusedQuotaPermit("s-mid", sMidPermit, sMidSeq-1)
			h.manager.quotaGate.mu.Lock()
			_, sMidStillHeld := h.manager.quotaGate.permits["s-mid"]
			h.manager.quotaGate.mu.Unlock()
			if !sMidStillHeld {
				t.Fatal("stale permit expiry seq revoked active permit")
			}
			// Matching seq expires s-mid and advances probe to s-new.
			h.manager.expireUnusedQuotaPermit("s-mid", sMidPermit, sMidSeq)
			if got := <-dispatched; got != "s-new" {
				t.Fatalf("probe advance after unused permit expiry = %q, want s-new", got)
			}

			// Permit covers one active turn at a time; dispatch failure clears activeTurn; turn finish revokes permit.
			h.manager.quotaGateOnDispatched("s-new", "in-new")
			if dec := h.manager.evaluateQuotaGateForEntry(nil, sNewWait); dec != quotaGateHold {
				t.Fatalf("wait row while activeTurn=true = %v, want quotaGateHold", dec)
			}
			h.manager.quotaGateOnDispatchFailed("s-new", "in-new")
			if dec := h.manager.evaluateQuotaGateForEntry(nil, sNewWait); dec != quotaGateRun {
				t.Fatalf("wait row after dispatch failure = %v, want quotaGateRun", dec)
			}
			h.manager.quotaGateOnDispatched("s-new", "in-new")
			h.manager.quotaGateOnTurnFinished("s-new", true)
			h.manager.quotaGate.mu.Lock()
			_, permitAfterConsumed := h.manager.quotaGate.permits["s-new"]
			h.manager.quotaGate.mu.Unlock()
			if permitAfterConsumed {
				t.Fatal("bound permit should be revoked once its only allowed entry finishes")
			}

			// Non-wait provider wake holds behind active release / waiting pool, and never starts/resumes on unknown.
			sessWake, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut022-wake", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sessWake.ID) })
			wakeEntry := &store.SessionInputQueueEntry{
				ID: "in-wake-1", SessionID: sessWake.ID, OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{RunID: "wake-1"},
				EnqueuedAt:      now,
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolUnknown, RouteID: "r1", ResumeSessions: true})
			if dec := h.manager.evaluateQuotaGateForEntry(sessWake, wakeEntry); dec != quotaGateRun {
				t.Fatalf("unregistered wake on unknown pool = %v, want quotaGateRun", dec)
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true})
			if dec := h.manager.evaluateQuotaGateForEntry(sessWake, wakeEntry); dec != quotaGateHold {
				t.Fatalf("wake on waiting pool = %v, want quotaGateHold", dec)
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolUnknown, RouteID: "r1", ResumeSessions: true})
			if dec := h.manager.evaluateQuotaGateForEntry(sessWake, wakeEntry); dec != quotaGateHold {
				t.Fatalf("registered wake when pool turns unknown = %v, want quotaGateHold", dec)
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			if dec := h.manager.evaluateQuotaGateForEntry(sessWake, wakeEntry); dec != quotaGateHold {
				t.Fatalf("registered wake on open pool without permit = %v, want quotaGateHold", dec)
			}

			// Cancel vs claim race on the same wait row yields exactly one winner.
			raceSess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut022-race", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, raceSess.ID) })
			if _, _, err := db.EnqueueQuotaWaitInput(testutil.Context(t), store.SessionInputQueueInsert{
				ID: "in-race", SessionID: raceSess.ID, MessageID: store.QuotaWaitMessageID("turn-race"),
				Text: "race prompt", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-race",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatal(err)
			}
			startRace := make(chan struct{})
			var cancelWon, claimWon bool
			var wg sync.WaitGroup
			wg.Go(func() {
				<-startRace
				res, cErr := h.manager.CancelQuotaWait(testutil.Context(t), raceSess.ID)
				if cErr == nil && res.CanceledCount == 1 {
					cancelWon = true
				}
			})
			wg.Go(func() {
				<-startRace
				_, found, clErr := db.ClaimNextSessionInput(testutil.Context(t), raceSess.ID, now)
				if clErr == nil && found {
					claimWon = true
				}
			})
			close(startRace)
			wg.Wait()
			if cancelWon == claimWon {
				t.Fatalf(
					"cancel vs claim race must have exactly one winner: cancelWon=%t claimWon=%t",
					cancelWon,
					claimWon,
				)
			}
		},
	)
}

func TestQuotaWorkSignalsBadgesIdleReleaseAndQuietTimer(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should prioritize provider_quota waiting_on, map to Waiting board column, allow idle release, reset quiet timer, and avoid early-stop false alarm (UT-024)",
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
					Provider:       "claude",
					Since:          now.Add(-5 * time.Minute),
					Until:          &until,
					Attempt:        1,
					State:          QuotaWaitStateWaiting,
					MessageWaiting: true,
				},
			}

			got := WaitingOnFor([]WorkSignal{
				{Kind: WorkSignalActiveMonitor},
				{Kind: WorkSignalActiveChild},
				quotaSignal,
			})
			if got != WaitingOnProviderQuota {
				t.Fatalf("WaitingOnFor() = %q, want %q", got, WaitingOnProviderQuota)
			}

			activeInfo := &Info{
				State:       StateActive,
				Supervision: &SupervisionState{WorkSignals: []WorkSignal{quotaSignal}},
			}
			if badge := BadgeForInfo(activeInfo); badge != BadgeWaiting {
				t.Fatalf("active quota wait badge = %q, want %q", badge, BadgeWaiting)
			}
			if col := BoardColumnFor(BadgeWaiting, ""); col != BoardWaiting {
				t.Fatalf("BoardColumnFor(BadgeWaiting, empty) = %q, want %q", col, BoardWaiting)
			}
			if col := BoardColumnFor(BadgeWaiting, PullRequestOpen); col != BoardWaiting {
				t.Fatalf("BoardColumnFor(BadgeWaiting, open PR) = %q, want %q", col, BoardWaiting)
			}
			stoppedInfo := &Info{
				State:      StateStopped,
				StopReason: store.StopShutdown,
				QuotaWait:  quotaSignal.QuotaWait,
			}
			if badge := BadgeForInfo(stoppedInfo); badge != BadgeWaiting {
				t.Fatalf("shutdown-stopped quota wait badge = %q, want %q", badge, BadgeWaiting)
			}
			// waiting, resume_off, and continuing are active waits; attempts_ended leaves badge and waiting_on untouched.
			for _, st := range []QuotaWaitState{
				QuotaWaitStateWaiting, QuotaWaitStateResumeOff, QuotaWaitStateContinuing,
			} {
				activeStateInfo := &Info{
					State:     StateActive,
					QuotaWait: &QuotaWaitInfo{Provider: "claude", Since: now, Attempt: 1, State: st},
				}
				if badge := BadgeForInfo(activeStateInfo); badge != BadgeWaiting {
					t.Fatalf("state=%q badge = %q, want %q", st, badge, BadgeWaiting)
				}
			}
			endedWait := &QuotaWaitInfo{
				Provider: "claude", Since: now.Add(-5 * time.Minute), Attempt: 5,
				State: QuotaWaitStateAttemptsEnded, MessageWaiting: true,
			}
			endedActive := &Info{State: StateActive, QuotaWait: endedWait}
			if badge := BadgeForInfo(endedActive); badge == BadgeWaiting {
				t.Fatalf("attempts_ended active badge = %q, must not be %q", badge, BadgeWaiting)
			}
			endedStopped := &Info{State: StateStopped, StopReason: store.StopShutdown, QuotaWait: endedWait}
			if badge := BadgeForInfo(endedStopped); badge == BadgeWaiting {
				t.Fatalf("attempts_ended stopped badge = %q, must not be %q", badge, BadgeWaiting)
			}
			authInfo := &Info{
				State:                  StateActive,
				PendingPermissionCount: 1,
				Supervision:            &SupervisionState{WorkSignals: []WorkSignal{quotaSignal}},
			}
			if badge := BadgeForInfo(authInfo); badge != BadgeWaitingForAuth {
				t.Fatalf("auth precedence badge = %q, want %q", badge, BadgeWaitingForAuth)
			}

			state := &SupervisionState{WorkSignals: []WorkSignal{quotaSignal}}
			if runtimeWorkPending(state.WorkSignals, false) {
				t.Fatal("runtimeWorkPending() = true during provider_quota wait, want false so idle release can run")
			}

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

			snap, held := earlyStopSnapshot(activeInfo)
			if held || supervisionProvesNoOpenWork(snap.Supervision) {
				t.Fatalf("earlyStopSnapshot stripped provider_quota or proved no open work: held=%t", held)
			}
		},
	)
}

func TestQuotaWaitRowConstructionAndReplayOrder(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should preserve replay input fields, keep replay ahead of later operator messages on re-refusal, and drop continue on operator input (UT-034)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut034-row", Workspace: h.workspaceID,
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
				mentions: []mention.Mention{
					{Kind: mention.KindFile, Token: "@file", Target: "a.go", Label: "a.go"},
				},
				skillInvocations: []commandpkg.Invocation{
					{
						Ref:   commandpkg.SkillRef{CommandID: "test-skill", Name: "test-skill"},
						Token: "/test-skill",
					},
				},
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
				WaitStartedAt: now, RefusedAt: now.Add(5 * time.Minute), Attempt: 2,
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
				replayInsert.MessageID != "quota:turn-orig-1" ||
				!replayInsert.Now.Equal(now) {
				t.Fatalf("replay insert lost fields or WaitStartedAt ordering: %+v", replayInsert)
			}

			// Replay dispatch marks inputRecorded=true so no duplicate user_message event is written.
			dispatchReq := promptRequest{}
			h.manager.prepareQueuedQuotaWaitDispatch(
				testutil.Context(t),
				sess.ID,
				&queuedInput{id: "in-rep-1", quotaWait: replayWait},
				&dispatchReq,
			)
			if !dispatchReq.inputRecorded {
				t.Fatal("replay dispatch must set inputRecorded=true to prevent duplicate user_message")
			}

			// Continue insert sets synthetic provider_quota_resume metadata.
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
			if err := synMeta.Validate(); err != nil {
				t.Fatalf("continue synthetic metadata Validate() error = %v", err)
			}

			// Original user_turn_id survives across repeated refusals while source_turn_id tracks each attempt turn.
			if got := quotaWaitUserTurnID(nil, "turn-orig-1"); got != "turn-orig-1" {
				t.Fatalf("quotaWaitUserTurnID(attempt 1) = %q, want turn-orig-1", got)
			}
			attempt1Wait := &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-orig-1",
				UserTurnID: "turn-orig-1", Provider: "claude", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
			}
			if got := quotaWaitUserTurnID(attempt1Wait, "turn-retry-2"); got != "turn-orig-1" {
				t.Fatalf("quotaWaitUserTurnID(attempt 2) = %q, want turn-orig-1", got)
			}
			if !quotaWaitEntryHoldsOperatorMessage(&store.SessionInputQueueEntry{
				HumanIngress: true, QuotaWait: attempt1Wait,
			}) {
				t.Fatal("operator replay row must report message_waiting=true")
			}
			if quotaWaitEntryHoldsOperatorMessage(&store.SessionInputQueueEntry{
				OwnerKind: store.SessionInputOwnerSynthetic,
				QuotaWait: attempt1Wait,
			}) {
				t.Fatal("synthetic replay row must report message_waiting=false")
			}
			if quotaWaitEntryHoldsOperatorMessage(&store.SessionInputQueueEntry{
				OwnerKind: store.SessionInputOwnerSynthetic,
				QuotaWait: continueWait,
			}) {
				t.Fatal("continue row must report message_waiting=false")
			}

			// A held replay wait row must NOT be skipped by selectUnblockedInput in favor of a later queued message.
			ctx := testutil.Context(t)
			firstRow, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-order-1", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("turn-order-1"),
				Text: "first waiting message", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-order-1",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "in-order-2", SessionID: sess.ID, Mode: store.SessionInputQueueModeQueue,
				Text: "second queued operator message", HumanIngress: true, Now: now.Add(time.Minute),
			}); err != nil {
				t.Fatal(err)
			}
			selected := firstRow
			_, ready, _ := h.manager.selectUnblockedInput(ctx, sess, &selected)
			if ready {
				t.Fatalf("selectUnblockedInput jumped past held replay row to %q", selected.ID)
			}
		},
	)
}

func TestQuotaWaitAttemptsProgressAndCompletion(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should double repeat backoff, reset on progress, stop on 5th refusal, and clear wait on turn completion (UT-035)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			reopens := now.Add(30 * time.Minute)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)

			sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut035-attempts", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			key := makeQuotaGateKey("r1", "claude", "")
			pool := ProviderPoolState{
				Status:         ProviderPoolWaiting,
				RouteID:        "r1",
				ReopensAt:      &reopens,
				ResumeSessions: true,
			}

			var prevWait *store.SessionInputQuotaWait
			wantDelays := []time.Duration{0, time.Minute, 2 * time.Minute, 4 * time.Minute}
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
				if !latest.WaitStartedAt.Equal(now) {
					t.Fatalf("attempt %d WaitStartedAt = %v, want preserved %v", i, latest.WaitStartedAt, now)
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
				if _, err := h.manager.inputQueue.CancelQuotaWaits(testutil.Context(t), sess.ID, ""); err != nil {
					t.Fatal(err)
				}
			}

			// 5th consecutive refusal without progress stops automatic attempts, keeps replay row with state=attempts_ended,
			// clears Waiting badge/work signals, and removes the session from quotaGate.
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
			wait5, ok5, err := h.manager.QuotaWaitForSession(testutil.Context(t), sess.ID)
			if err != nil || !ok5 || wait5 == nil || wait5.State != QuotaWaitStateAttemptsEnded ||
				wait5.Attempt != 5 || !wait5.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession after 5th refusal = (%+v, %t, %v), want attempts_ended attempt=5 message_waiting=true",
					wait5,
					ok5,
					err,
				)
			}
			if sigs, sErr := h.manager.QuotaWorkSignals(testutil.Context(t), sess.ID); sErr != nil || len(sigs) != 0 {
				t.Fatalf("QuotaWorkSignals after 5th refusal = (%+v, %v), want empty", sigs, sErr)
			}
			if info := sess.Info(); info.QuotaWait == nil || info.QuotaWait.State != QuotaWaitStateAttemptsEnded ||
				BadgeForInfo(info) == BadgeWaiting {
				t.Fatalf(
					"session info after 5th refusal = (quotaWait=%+v, badge=%q), want attempts_ended without Waiting badge",
					info.QuotaWait,
					BadgeForInfo(info),
				)
			}
			h.manager.quotaGate.mu.Lock()
			_, inGate5 := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if inGate5 {
				t.Fatal("attempts_ended session must not remain in quotaGate")
			}
			kept, err := h.manager.inputQueue.PendingQuotaWaits(testutil.Context(t), sess.ID)
			if err != nil || len(kept) != 1 || kept[0].QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay ||
				kept[0].QuotaWait.Attempt != 5 || kept[0].QuotaWait.UserTurnID != "turn-a-1" {
				t.Fatalf("kept replay rows = %+v, %v", kept, err)
			}

			// 5th refusal in continue mode removes the continue row so QuotaWaitForSession clears.
			if _, err := h.manager.inputQueue.CancelQuotaWaits(testutil.Context(t), sess.ID, ""); err != nil {
				t.Fatal(err)
			}
			ts5Cont := newPromptTurnDispatchState(sess, "turn-a-5-cont", TurnSourceUser, "work")
			ts5Cont.quotaWait = prevWait
			ts5Cont.recovery = &promptRecoveryState{workObserved: true}
			if ok := h.manager.enterQuotaWaitOnRefusal(testutil.Context(t), ts5Cont, key, pool, now); !ok ||
				!ts5Cont.quotaWaitExhausted {
				t.Fatalf("5th continue refusal should exhaust: ok=%t exhausted=%t", ok, ts5Cont.quotaWaitExhausted)
			}
			if contRows, qErr := h.manager.inputQueue.PendingQuotaWaits(
				testutil.Context(t), sess.ID,
			); qErr != nil || len(contRows) != 0 {
				t.Fatalf("5th continue refusal left rows: %+v, %v", contRows, qErr)
			}
			if waitAfterCont, okAfterCont, wErr := h.manager.QuotaWaitForSession(
				testutil.Context(t),
				sess.ID,
			); wErr != nil ||
				okAfterCont ||
				waitAfterCont != nil {
				t.Fatalf("QuotaWaitForSession after 5th continue refusal = (%+v, %t, %v), want cleared",
					waitAfterCont, okAfterCont, wErr)
			}

			// Progress resets the counter back to attempt 1.
			h.manager.quotaWaitTrack.resetProgress(sess.ID)
			tsReset := newPromptTurnDispatchState(sess, "turn-a-reset", TurnSourceUser, "work")
			tsReset.quotaProgressObserved = true
			attempt, _ := h.manager.advanceQuotaAttempt(sess.ID, tsReset, key, &reopens, now.Add(time.Hour))
			if attempt != 1 {
				t.Fatalf("attempt after progress = %d, want 1", attempt)
			}

			// Completed turn removes any pending quota wait row for the session.
			tsOk := newPromptTurnDispatchState(sess, "turn-done-ok", TurnSourceUser, "work")
			if ok := h.manager.enterQuotaWaitOnRefusal(testutil.Context(t), tsOk, key, pool, now); !ok {
				t.Fatal("failed to seed pending wait row")
			}
			h.manager.onQuotaTurnSucceeded(testutil.Context(t), tsOk)
			if rowsAfter, qErr := h.manager.inputQueue.PendingQuotaWaits(
				testutil.Context(t), sess.ID,
			); qErr != nil || len(rowsAfter) != 0 {
				t.Fatalf("pending rows after completed turn = (%+v, %v), want 0", rowsAfter, qErr)
			}
		},
	)
}

func TestSubagentQuotaWaitBehavior(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should keep child open with waiting_for_quota and until, skip recovery finalize, and return state on wait timeout (US-015.EC-2)",
		func(t *testing.T) {
			t.Parallel()
			s, db, rt := newSubagentTestService(t)
			until := time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC)

			row := requireSubagent(t, s, subagentTestRequest())
			childID := *row.ChildSessionID

			rt.mu.Lock()
			snap := rt.snapshots[childID]
			snap.Active = false
			snap.WaitingForQuota = true
			snap.QuotaWaitUntil = &until
			rt.snapshots[childID] = snap
			rt.mu.Unlock()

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

			timedOut, err := s.wait(testutil.Context(t), &storedRow, 5*time.Millisecond)
			if err != nil {
				t.Fatalf("wait() error = %v", err)
			}
			if !timedOut.WaitTimedOut || !timedOut.WaitingForQuota ||
				timedOut.QuotaWaitUntil == nil || !timedOut.QuotaWaitUntil.Equal(until) {
				t.Fatalf("wait() timeout result = %+v, want WaitTimedOut+WaitingForQuota+Until", timedOut)
			}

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
