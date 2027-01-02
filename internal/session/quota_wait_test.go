package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type mutableTestProviderPools struct {
	mu       sync.RWMutex
	pools    map[string]ProviderPoolState
	readHook func()
}

// BeforeReads calls hook before each later pool read.
func (p *mutableTestProviderPools) BeforeReads(hook func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.readHook = hook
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
	hook := p.readHook
	p.mu.RUnlock()
	if hook != nil {
		hook()
	}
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
		r.SetRoute(providerID, newTestBoundProviderRoute(routeID, nil))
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

// seedQuotaReplay stores the queue rows that the refusal of refusedTurn writes. The wait row has the ID
// "wait-<refusedTurn>" and each follower gets the row "<id>-again".
func seedQuotaReplay(
	t testing.TB, db *globaldb.GlobalDB, sessionID, refusedTurn, replayTurn string, attempt int, followers ...string,
) {
	t.Helper()
	now := time.Now()
	refused := &store.SessionInputRefusedBatch{}
	for _, id := range followers {
		refused.Followers = append(refused.Followers, store.SessionInputRefusedFollower{
			EntryID: id, RestoredID: id + "-again", TurnID: id + "-again-turn",
		})
	}
	if _, created, err := db.EnqueueQuotaWaitInput(t.Context(), store.SessionInputQueueInsert{
		ID: "wait-" + refusedTurn, SessionID: sessionID, TurnID: replayTurn, Text: "question",
		QuotaWait: &store.SessionInputQuotaWait{
			Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: refusedTurn, Provider: "claude",
			WaitStartedAt: now, RefusedAt: now, Attempt: attempt,
		},
		Refused: refused, Now: now,
	}); err != nil || !created {
		t.Fatalf("EnqueueQuotaWaitInput(%s) = %t, %v; want a new wait row", refusedTurn, created, err)
	}
}

// sendQuotaTestRow records that turnID sent the queue row.
func sendQuotaTestRow(t testing.TB, db *globaldb.GlobalDB, sessionID, entryID, turnID string) {
	t.Helper()
	if _, err := db.DB().ExecContext(t.Context(),
		`UPDATE session_input_queue SET status = 'dispatching' WHERE id = ? AND session_id = ?`, entryID, sessionID,
	); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkSessionInputSentInTurn(t.Context(), sessionID, entryID, turnID, time.Now()); err != nil {
		t.Fatalf("MarkSessionInputSentInTurn(%s) error = %v", entryID, err)
	}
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
	if err := db.InsertWorkspace(testutil.Context(t), workspacepkg.Workspace{
		ID: h.workspaceID, Name: h.workspaceName, RootDir: h.workspace,
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}
	h.manager.SetWorkSignalSources(WorkSignalSource{
		Kind:   WorkSignalProviderQuota,
		Source: SignalSourceFunc(h.manager.QuotaWorkSignals),
	})
	return h, db
}

// quotaTestRefusal returns the rate-limit error that a provider sends for a refused turn.
func quotaTestRefusal() acp.AgentEvent {
	return acp.AgentEvent{
		Type: acp.EventTypeError, Error: "rate limited",
		ProviderError: &acp.ProviderErrorDiagnostic{Code: acp.ProviderErrorRateLimited, Provider: "claude"},
	}
}

func TestQuotaRefusalDecisionTable(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		attempts int
	}{
		{name: "Should show the provider error when the operator canceled the wait of the turn (UT-020)"},
		{
			name:     "Should show the provider error at the attempt limit when the operator canceled the wait (UT-020)",
			attempts: quotaGateMaxRefusals - 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			clock := newTestQuotaClock(time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC))
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			h, db := newQuotaTestHarness(t, clock, pools, newBoundTestProxyRouter("claude", "r1"))
			sess := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			seedQuotaReplay(t, db, sess.ID, "turn-canceled", "turn-canceled-replay", 1)
			if canceled, err := db.CancelQuotaWaitBySourceTurn(
				ctx, sess.ID, "turn-canceled", clock.Now(),
			); err != nil || !canceled {
				t.Fatalf("CancelQuotaWaitBySourceTurn() = (%t, %v), want canceled", canceled, err)
			}
			if tc.attempts > 0 {
				h.manager.commitQuotaAttempt(
					sess.ID, tc.attempts, clock.Now(), makeQuotaGateKey("r1", "claude", ""), nil,
				)
			}

			turnState := newPromptTurnDispatchState(sess, "turn-canceled", TurnSourceUser, "question")
			event := quotaTestRefusal()
			if h.manager.observeQuotaTurnEvent(ctx, sess, turnState, &event) || event.ProviderError.QuotaWait {
				t.Fatalf("refusal event = %+v, want a visible provider error without a quota wait", event.ProviderError)
			}
			if h.manager.settleProviderQuotaTurn(ctx, turnState, event) ||
				turnState.quotaWaitEntered || turnState.quotaWaitExhausted {
				t.Fatal("refused turn must not enter a wait that the operator canceled")
			}
			h.manager.quotaGate.mu.Lock()
			_, registered := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if registered {
				t.Fatal("canceled wait must not register in quotaGate")
			}
			row, found, err := db.GetQuotaWaitForSourceTurn(ctx, sess.ID, "turn-canceled")
			if err != nil || !found || row.Status != store.SessionInputQueueStatusCanceled {
				t.Fatalf("wait row = (%+v, %t, %v), want it canceled", row, found, err)
			}
		})
	}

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
			h.manager.settleProviderTurn(testutil.Context(t), loopTurn, nil, evCopy)
			if retryAt, limited := h.manager.sessionProviderLimit(sess); limited {
				t.Fatalf("excluded loop turn must not poison providerLimits: got (%v, true)", retryAt)
			}

			// Managed / Goal turn excluded.
			managedTurn := newPromptTurnDispatchState(sess, "turn-goal", TurnSourceSynthetic, "goal")
			managedTurn.managed = &managedInputExecution{}
			managedEv := rateLimitEvent
			if h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, managedTurn, &managedEv) {
				t.Fatal("managed Goal turn must not suppress failure marker")
			}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), managedTurn, managedEv) {
				t.Fatal("managed Goal turn must not enter quota wait")
			}
			h.manager.settleProviderTurn(testutil.Context(t), managedTurn, nil, managedEv)
			if retryAt, limited := h.manager.sessionProviderLimit(sess); limited {
				t.Fatalf("excluded managed turn must not poison providerLimits: got (%v, true)", retryAt)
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
			internalEv := rateLimitEvent
			if h.manager.observeQuotaTurnEvent(testutil.Context(t), internalSess, internalTurn, &internalEv) {
				t.Fatal("internal role session must not suppress failure marker")
			}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), internalTurn, internalEv) {
				t.Fatal("internal role session must not enter quota wait")
			}
			h.manager.settleProviderTurn(testutil.Context(t), internalTurn, nil, internalEv)
			if retryAt, limited := h.manager.sessionProviderLimit(sess); limited {
				t.Fatalf("excluded internal role turn must not poison providerLimits: got (%v, true)", retryAt)
			}

			// Automation act turn is excluded from quota wait, keeps providerLimits hold on refusal,
			// and releases when the routed pool opens.
			actTurn := newPromptTurnDispatchState(sess, "turn-act", TurnSourceSynthetic, "act")
			actTurn.quotaInput = &quotaTurnInputSnapshot{syntheticKind: acp.PromptSyntheticKindAutomationAct}
			actEv := rateLimitEvent
			if h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, actTurn, &actEv) {
				t.Fatal("automation act turn must not suppress failure marker")
			}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), actTurn, actEv) {
				t.Fatal("automation act turn must not enter quota wait")
			}
			h.manager.settleProviderTurn(testutil.Context(t), actTurn, nil, actEv)
			if retryAt, limited := h.manager.sessionProviderLimit(sess); !limited || !retryAt.Equal(reopens) {
				t.Fatalf("refused automation act providerLimits hold = (%v, %t), want (%v, true)",
					retryAt, limited, reopens)
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			h.manager.ProviderPoolChanged("claude")
			if retryAt, limited := h.manager.sessionProviderLimit(sess); limited {
				t.Fatalf("providerLimits hold must clear when routed pool opens: got (%v, true)", retryAt)
			}
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})

			// The subagent service retries a subagent wake. The turn gets no wait row, and it holds the
			// general provider limit only while no waiting pool gates that retry.
			for _, tc := range []struct {
				name   string
				status ProviderPoolStatus
				held   bool
			}{
				{name: "turn-subagent-gated", status: ProviderPoolWaiting, held: false},
				{name: "turn-subagent-ungated", status: ProviderPoolUnknown, held: true},
			} {
				pools.Set("claude", "", ProviderPoolState{
					Status: tc.status, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
				})
				wakeTurn := newPromptTurnDispatchState(sess, tc.name, TurnSourceSynthetic, "subagent result")
				wakeTurn.quotaInput = snapshotQuotaTurnInput(promptRequest{
					turnSource: TurnSourceSynthetic,
					meta: acp.PromptMeta{
						Synthetic: &acp.PromptSyntheticMeta{Kind: subagentWakeKind},
					},
				}, "subagent result")
				wakeEv := rateLimitEvent
				if h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, wakeTurn, &wakeEv) {
					t.Fatalf("%s: subagent wake must not suppress the failure marker", tc.name)
				}
				if wakeEv.ProviderError.QuotaWait || wakeEv.ProviderError.RetryAt == nil ||
					!wakeEv.ProviderError.RetryAt.Equal(reopens) {
					t.Fatalf("%s: provider error = %+v, want RetryAt %v without quota_wait",
						tc.name, wakeEv.ProviderError, reopens)
				}
				h.manager.settleProviderTurn(testutil.Context(t), wakeTurn, nil, wakeEv)
				rows, rowsErr := h.manager.inputQueue.PendingQuotaWaits(testutil.Context(t), sess.ID)
				if rowsErr != nil || len(rows) != 0 {
					t.Fatalf("%s: subagent wake wait rows = %+v, %v; want none", tc.name, rows, rowsErr)
				}
				if retryAt, limited := h.manager.sessionProviderLimit(sess); limited != tc.held {
					t.Fatalf("%s: providerLimits hold = (%v, %t), want held=%t", tc.name, retryAt, limited, tc.held)
				}
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			h.manager.ProviderPoolChanged("claude")
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})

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
			directEv := rateLimitEvent
			if hDirect.manager.observeQuotaTurnEvent(testutil.Context(t), directSess, directTurn, &directEv) {
				t.Fatal("direct active turn must not suppress failure marker")
			}
			if hDirect.manager.settleProviderQuotaTurn(testutil.Context(t), directTurn, directEv) {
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
				bypassEv := rateLimitEvent
				if h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, bypassTurn, &bypassEv) {
					sess.setProviderRouting(orig)
					sess.mu.Lock()
					sess.effectiveProviderAuthMode = origEffective
					sess.mu.Unlock()
					t.Fatalf("auth_mode=%q profile must not suppress failure marker", authMode)
				}
				entered := h.manager.settleProviderQuotaTurn(testutil.Context(t), bypassTurn, bypassEv)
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
			mismatchEv := rateLimitEvent
			if h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, mismatchTurn, &mismatchEv) {
				t.Fatal("mismatched route identity must not suppress failure marker")
			}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), mismatchTurn, mismatchEv) {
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
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), offTurn, offEv) {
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
				stEv := rateLimitEvent
				if h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, turn, &stEv) {
					t.Fatalf("pool status %q must not suppress failure marker", st)
				}
				if h.manager.settleProviderQuotaTurn(testutil.Context(t), turn, stEv) {
					t.Fatalf("pool status %q must not enter quota wait", st)
				}
			}

			// Pool waiting + bound route r1 + resume_sessions=true persists wait row during observe and marks quota_wait.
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
			if preRows, preErr := h.manager.inputQueue.PendingQuotaWaits(
				testutil.Context(t),
				sess.ID,
			); preErr != nil || len(preRows) != 1 {
				t.Fatalf("wait row must exist immediately after observe (before recordEvent): (%+v, %v)",
					preRows, preErr)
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
				synthetic:  &acp.PromptSyntheticMeta{Kind: acp.PromptSyntheticKindSessionReply},
			}
			synEv := rateLimitEvent
			if !h.manager.observeQuotaTurnEvent(testutil.Context(t), synSess, synTurn, &synEv) {
				t.Fatal("synthetic wake turn observe should write row and suppress failure marker")
			}
			if !h.manager.settleProviderQuotaTurn(testutil.Context(t), synTurn, synEv) {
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

	t.Run(
		"Should handle row write failure for attempt <5 (legacy hold) and attempt =5 replay (attempt_limit beside provider_failure) (UT-020)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(30 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			failingStore := &failingQuotaWaitInputStore{
				GlobalDB:   db,
				enqueueErr: errors.New("sqlite disk busy"),
			}
			failingQueue, err := inputqueue.New(
				failingStore,
				inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
				inputqueue.WithClock(clock.Now),
			)
			if err != nil {
				t.Fatalf("inputqueue.New() error = %v", err)
			}
			h.manager.inputQueue = failingQueue

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut020-write-fail", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			makeRefusal := func(turnID string) acp.AgentEvent {
				return acp.AgentEvent{
					Type:      acp.EventTypeError,
					SessionID: sess.Info().ACPSessionID,
					TurnID:    turnID,
					Error:     "rate limited",
					Failure:   &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"},
					ProviderError: &acp.ProviderErrorDiagnostic{
						Code: acp.ProviderErrorRateLimited,
					},
					Timestamp: now,
				}
			}

			// Attempt <5 write failure: no quota_wait flag, provider_failure marker emitted, legacy rate-limit hold applies.
			turn1 := newPromptTurnDispatchState(sess, "turn-write-fail-1", TurnSourceUser, "work")
			ev1 := makeRefusal(turn1.turnID)
			if err := h.manager.observeRecordAndNotifyPromptEvent(
				ctx, sess, turn1, &promptPumpLoopState{}, ev1, false,
			); err != nil {
				t.Fatalf("observeRecordAndNotifyPromptEvent(attempt 1) error = %v", err)
			}
			stored1 := readStoredEvents(t, sess)
			recordedErr1, ok := quotaStoredErrorEvent(stored1, turn1.turnID)
			if !ok || recordedErr1.ProviderError == nil || recordedErr1.ProviderError.QuotaWait {
				t.Fatalf("attempt 1 error event must omit quota_wait on write failure: ok=%t ev=%+v", ok, recordedErr1)
			}
			if !quotaStoredMarkerMatches(stored1, turn1.turnID, transcript.MarkerProviderFailure, "") {
				t.Fatal("attempt 1 write failure must record provider_failure marker")
			}
			if h.manager.settleProviderQuotaTurn(ctx, turn1, recordedErr1) {
				t.Fatal("attempt 1 write failure must return false so legacy rate-limit hold applies")
			}
			if turn1.quotaWaitEntered || turn1.quotaWaitExhausted {
				t.Fatalf("attempt 1 flags = (entered=%t exhausted=%t), want false/false",
					turn1.quotaWaitEntered, turn1.quotaWaitExhausted)
			}
			// Drive settleProviderTurn to verify legacy holdProviderRoute takes over.
			h.manager.settleProviderTurn(ctx, turn1, nil, recordedErr1)
			if retryAt, limited := h.manager.sessionProviderLimit(sess); !limited || !retryAt.Equal(reopens) {
				t.Fatalf("legacy rate-limit hold = (%v, %t), want (%v, true)", retryAt, limited, reopens)
			}

			// Attempt =5 replay write failure: no quota_wait flag, provider_failure marker AND attempt_limit marker both show.
			turn5 := newPromptTurnDispatchState(sess, "turn-write-fail-5", TurnSourceUser, "work")
			turn5.quotaWait = &store.SessionInputQuotaWait{
				Mode:          store.SessionInputQuotaWaitModeReplay,
				SourceTurnID:  "turn-write-fail-4",
				UserTurnID:    "turn-write-fail-1",
				Provider:      "claude",
				RouteID:       "r1",
				WaitStartedAt: now.Add(-15 * time.Minute),
				RefusedAt:     now.Add(-5 * time.Minute),
				Attempt:       4,
			}
			ev5 := makeRefusal(turn5.turnID)
			if err := h.manager.observeRecordAndNotifyPromptEvent(
				ctx, sess, turn5, &promptPumpLoopState{}, ev5, false,
			); err != nil {
				t.Fatalf("observeRecordAndNotifyPromptEvent(attempt 5) error = %v", err)
			}
			if !h.manager.settleProviderQuotaTurn(ctx, turn5, ev5) || !turn5.quotaWaitExhausted {
				t.Fatalf("attempt 5 replay write failure must settle as exhausted: exhausted=%t",
					turn5.quotaWaitExhausted)
			}
			stored5 := readStoredEvents(t, sess)
			recordedErr5, ok := quotaStoredErrorEvent(stored5, turn5.turnID)
			if !ok || recordedErr5.ProviderError == nil || recordedErr5.ProviderError.QuotaWait {
				t.Fatalf("attempt 5 replay write failure must omit quota_wait: ok=%t ev=%+v", ok, recordedErr5)
			}
			if !quotaStoredMarkerMatches(stored5, turn5.turnID, transcript.MarkerProviderFailure, "") {
				t.Fatal("attempt 5 replay write failure must record provider_failure marker")
			}
			if !quotaStoredMarkerMatches(stored5, turn5.turnID, transcript.MarkerProviderQuotaWait, "attempt_limit") {
				t.Fatal("attempt 5 replay write failure must also emit attempt_limit marker beside provider_failure")
			}
		},
	)

	t.Run(
		"Should cancel only this turn's created row on post-stop discard and preserve older or shutdown rows (UT-020)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(30 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			// Case 1: user stop races between row write and discardStoppedPromptEvent -> cancel only this turn's row.
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut020-stop-race", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-older", SessionID: sess.ID, Text: "older queued prompt",
				MessageID: "quota:turn-older", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-older",
					UserTurnID: "turn-older", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now.Add(-10 * time.Minute), RefusedAt: now.Add(-10 * time.Minute), Attempt: 1,
				},
				Now: now.Add(-10 * time.Minute),
			}); err != nil {
				t.Fatalf("seed older row error = %v", err)
			}

			origRecorder := sess.recorderHandle()
			var sawRowBeforeEvent bool
			sess.setRecorder(&quotaEventHookRecorder{
				EventRecorder: origRecorder,
				onRecord: func(ev store.SessionEvent) error {
					if ev.Type == acp.EventTypeError && ev.TurnID == "turn-stop-race" {
						rows, qErr := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
						if qErr == nil {
							for i := range rows {
								if rows[i].QuotaWait != nil && rows[i].QuotaWait.SourceTurnID == "turn-stop-race" {
									sawRowBeforeEvent = true
								}
							}
						}
						sess.mu.Lock()
						sess.State = StateStopped
						sess.stopReason = store.StopUserCanceled
						sess.mu.Unlock()
					}
					return nil
				},
			})

			raceTurn := newPromptTurnDispatchState(sess, "turn-stop-race", TurnSourceUser, "raced message")
			raceEv := acp.AgentEvent{
				Type:          acp.EventTypeError,
				SessionID:     sess.Info().ACPSessionID,
				TurnID:        raceTurn.turnID,
				Error:         "rate limited",
				Failure:       &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"},
				ProviderError: &acp.ProviderErrorDiagnostic{Code: acp.ProviderErrorRateLimited},
				Timestamp:     now,
			}
			err = h.manager.observeRecordAndNotifyPromptEvent(
				ctx, sess, raceTurn, &promptPumpLoopState{}, raceEv, false,
			)
			if !errors.Is(err, errPromptEventDiscardedAfterStop) {
				t.Fatalf(
					"observeRecordAndNotifyPromptEvent() error = %v, want %v",
					err,
					errPromptEventDiscardedAfterStop,
				)
			}
			if !sawRowBeforeEvent {
				t.Fatal("wait row was not persisted before recordEvent(error) ran")
			}
			remaining, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil {
				t.Fatalf("ListPendingQuotaWaitInputsForSession() error = %v", err)
			}
			if len(remaining) != 1 || remaining[0].QuotaWait == nil ||
				remaining[0].QuotaWait.SourceTurnID != "turn-older" {
				t.Fatalf("remaining waits after stop race = %+v, want only turn-older preserved", remaining)
			}

			// Case 2: daemon shutdown races between row write and discard -> preserve shutdown-owned wait row.
			shutSess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut020-shutdown-race", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(shutdown) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, shutSess.ID) })

			shutRecorder := shutSess.recorderHandle()
			shutSess.setRecorder(&quotaEventHookRecorder{
				EventRecorder: shutRecorder,
				onRecord: func(ev store.SessionEvent) error {
					if ev.Type == acp.EventTypeError && ev.TurnID == "turn-shutdown-race" {
						shutSess.mu.Lock()
						shutSess.State = StateStopped
						shutSess.stopReason = store.StopShutdown
						shutSess.mu.Unlock()
					}
					return nil
				},
			})

			shutTurn := newPromptTurnDispatchState(shutSess, "turn-shutdown-race", TurnSourceUser, "shutdown message")
			shutEv := acp.AgentEvent{
				Type:          acp.EventTypeError,
				SessionID:     shutSess.Info().ACPSessionID,
				TurnID:        shutTurn.turnID,
				Error:         "rate limited",
				Failure:       &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"},
				ProviderError: &acp.ProviderErrorDiagnostic{Code: acp.ProviderErrorRateLimited},
				Timestamp:     now,
			}
			err = h.manager.observeRecordAndNotifyPromptEvent(
				ctx, shutSess, shutTurn, &promptPumpLoopState{}, shutEv, false,
			)
			if !errors.Is(err, errPromptEventDiscardedAfterStop) {
				t.Fatalf("shutdown observeRecordAndNotifyPromptEvent() error = %v, want %v",
					err, errPromptEventDiscardedAfterStop)
			}
			shutRows, err := db.ListPendingQuotaWaitInputsForSession(ctx, shutSess.ID)
			if err != nil || len(shutRows) != 1 || shutRows[0].QuotaWait == nil ||
				shutRows[0].QuotaWait.SourceTurnID != "turn-shutdown-race" {
				t.Fatalf("shutdown-raced wait row must be preserved: (%+v, %v)", shutRows, err)
			}
		},
	)

	t.Run(
		"Should keep durable wait row and register in gate when recordEvent fails after row write (UT-020)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(30 * time.Minute)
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
				n := promptCount.Add(1)
				ch := make(chan acp.AgentEvent, 4)
				if n == 1 {
					ch <- acp.AgentEvent{
						Type:          acp.EventTypeError,
						SessionID:     proc.handle.SessionID,
						TurnID:        req.TurnID,
						Error:         "rate limited",
						Failure:       &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"},
						ProviderError: &acp.ProviderErrorDiagnostic{Code: acp.ProviderErrorRateLimited},
						Timestamp:     clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				ch <- acp.AgentEvent{
					Type:      acp.EventTypeAgentMessage,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Text:      "completed after record failure recovery",
					Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type:      acp.EventTypeDone,
					SessionID: proc.handle.SessionID,
					TurnID:    req.TurnID,
					Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut020-record-fail", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			var failedOnce atomic.Bool
			var rowExistedOnRecordFail atomic.Bool
			origRecorder := sess.recorderHandle()
			sess.setRecorder(&quotaEventHookRecorder{
				EventRecorder: origRecorder,
				onRecord: func(ev store.SessionEvent) error {
					if ev.Type == acp.EventTypeError && failedOnce.CompareAndSwap(false, true) {
						if rows, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); qErr == nil &&
							len(rows) == 1 {
							rowExistedOnRecordFail.Store(true)
						}
						return errors.New("simulated recorder write error")
					}
					return nil
				},
			})

			stream, err := h.manager.Prompt(ctx, sess.ID, "persist row before recordEvent")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			collectEvents(t, stream)

			if !failedOnce.Load() || !rowExistedOnRecordFail.Load() {
				t.Fatalf("expected wait row before failing recordEvent: failed=%t rowExisted=%t",
					failedOnce.Load(), rowExistedOnRecordFail.Load())
			}
			if info := sess.Info(); info == nil || info.State != StateActive {
				t.Fatalf("session state after recordEvent failure = %+v, want StateActive (not killed)", info)
			}
			waits, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waits) != 1 {
				t.Fatalf("pending waits after recordEvent failure = (%+v, %v), want 1 preserved row", waits, err)
			}
			h.manager.quotaGate.mu.Lock()
			_, inGate := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if !inGate {
				t.Fatal("session must be registered in quotaGate after recordEvent failure")
			}

			// Reopening the pool dispatches the preserved wait row cleanly.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "preserved row completes after pool opens", func() bool {
				return promptCount.Load() == 2 && !sess.IsPrompting()
			})
			left, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(left) != 0 {
				t.Fatalf("pending waits after reopen completion = (%+v, %v), want 0", left, err)
			}
		},
	)
}

// silentQuotaStall is a session whose first turn sends no output while its pool waits. Each later turn
// answers and ends.
type silentQuotaStall struct {
	h           *harness
	db          *globaldb.GlobalDB
	clock       *testQuotaClock
	pools       *mutableTestProviderPools
	sess        *Session
	turnID      string
	streamDone  chan struct{}
	promptCount atomic.Int32
	cancelCalls atomic.Int32
	finishOnce  sync.Once
	firstEvents chan acp.AgentEvent
	replayed    chan string
}

// startSilentQuotaStall starts the silent turn. With followers, the turn is a batch of agent messages.
func startSilentQuotaStall(
	t *testing.T, hookStore *failingQuotaWaitInputStore, followers ...string,
) *silentQuotaStall {
	t.Helper()
	ctx := testutil.Context(t)
	stall := &silentQuotaStall{
		clock:       newTestQuotaClock(time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)),
		pools:       newMutableTestProviderPools(),
		streamDone:  make(chan struct{}),
		firstEvents: make(chan acp.AgentEvent, 2),
		replayed:    make(chan string, 4),
	}
	stall.pools.Set("claude", "", ProviderPoolState{
		Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
	})
	stall.h, stall.db = newQuotaTestHarness(t, stall.clock, stall.pools, newBoundTestProxyRouter("claude", "r1"))
	cleanupTestManager(t, stall.h.manager)
	hookStore.GlobalDB = stall.db
	queue, err := inputqueue.New(
		hookStore,
		inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
		inputqueue.WithClock(stall.clock.Now),
	)
	if err != nil {
		t.Fatalf("inputqueue.New() error = %v", err)
	}
	stall.h.manager.inputQueue = queue
	const heldQuestion = "hold the queue"
	held := make(chan acp.AgentEvent, 1)
	stall.h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		if req.Message == heldQuestion {
			return held, nil
		}
		if stall.promptCount.Add(1) == 1 {
			return stall.firstEvents, nil
		}
		stall.replayed <- req.Message
		events := make(chan acp.AgentEvent, 2)
		events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "answer"}
		events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
		close(events)
		return events, nil
	}
	stall.h.driver.cancelHook = func(*fakeProcess) error {
		stall.cancelCalls.Add(1)
		stall.finishFirst(acp.AgentEvent{
			Type:             acp.EventTypeDone,
			StopReason:       string(acp.PromptStopReasonCancelled),
			PromptStopReason: acp.PromptStopReasonCancelled,
		})
		return nil
	}
	stall.sess, err = stall.h.manager.Create(ctx, new(CreateOpts{
		AgentName: "coder", Name: "ut021-silent-stall", Workspace: stall.h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	first := stalledQuestion
	if len(followers) > 0 {
		first = heldQuestion
	}
	stream, err := stall.h.manager.Prompt(ctx, stall.sess.ID, first)
	if err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	go func() {
		defer close(stall.streamDone)
		for range stream {
		}
	}()
	if len(followers) > 0 {
		// Messages from another session that wait together run in one turn.
		sender := createSession(t, stall.h)
		for index, message := range append([]string{stalledQuestion}, followers...) {
			id := fmt.Sprintf("stalled-%d", index)
			stall.clock.Advance(time.Second)
			if _, err := stall.h.manager.SendPrompt(ctx, stall.sess.ID, SendPromptOpts{
				Message: message, MessageID: id, IdempotencyKey: id + "-key", Mode: BusyInputModeQueue,
				Origin: &acp.PromptOriginMeta{
					Kind: acp.PromptOriginKindSession, SessionID: sender.ID, WorkspaceID: stall.h.workspaceID, Hop: 1,
				},
			}); err != nil {
				t.Fatalf("SendPrompt(%s) error = %v", id, err)
			}
		}
		held <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
		close(held)
	}
	// The silent check needs the input that the event pump records after the prompt starts.
	waitForCondition(t, "first turn active with its input", func() bool {
		turn, active := stall.h.manager.quotaWaitTrack.activeTurn(stall.sess.ID)
		if stall.promptCount.Load() != 1 || !active || turn.input == nil ||
			turn.turnID != stall.sess.CurrentTurnID() {
			return false
		}
		return len(followers) == 0 || turn.input.refused != nil && len(turn.input.refused.Followers) == len(followers)
	})
	stall.turnID = stall.sess.CurrentTurnID()
	stall.clock.Advance(3 * time.Minute)
	return stall
}

// finishFirst sends the last events of the first turn and closes its stream.
func (s *silentQuotaStall) finishFirst(events ...acp.AgentEvent) {
	s.finishOnce.Do(func() {
		for _, event := range events {
			event.TurnID, event.Timestamp = s.turnID, s.clock.Now()
			s.firstEvents <- event
		}
		close(s.firstEvents)
	})
}

func (s *silentQuotaStall) registered() bool {
	s.h.manager.quotaGate.mu.Lock()
	defer s.h.manager.quotaGate.mu.Unlock()
	_, registered := s.h.manager.quotaGate.sessions[s.sess.ID]
	return registered
}

const stalledQuestion = "question of the stalled turn"

// requireOneReplay proves that one queued wait holds the message and that it runs one time.
func (s *silentQuotaStall) requireOneReplay(ctx context.Context, t *testing.T) {
	t.Helper()
	if message := s.runOneWait(ctx, t, store.SessionInputQuotaWaitModeReplay); !strings.Contains(
		message, stalledQuestion,
	) {
		t.Fatalf("replayed message = %q, want the message of the stalled turn", message)
	}
}

// requireOneContinuation proves that one queued wait continues the turn and never sends its message again.
func (s *silentQuotaStall) requireOneContinuation(ctx context.Context, t *testing.T) {
	t.Helper()
	message := s.runOneWait(ctx, t, store.SessionInputQuotaWaitModeContinue)
	if !strings.Contains(message, quotaContinuePromptHeader) || strings.Contains(message, stalledQuestion) {
		t.Fatalf("message after the pool opened = %q, want only the continuation text", message)
	}
}

func (s *silentQuotaStall) openPool() {
	s.pools.Set("claude", "", ProviderPoolState{
		Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
	})
	s.h.manager.ProviderPoolChanged("claude")
}

// runOneWait opens the pool and returns the message that the one queued wait sent.
func (s *silentQuotaStall) runOneWait(ctx context.Context, t *testing.T, mode string) string {
	t.Helper()
	waits, err := s.db.ListPendingQuotaWaitInputsForSession(ctx, s.sess.ID)
	if err != nil || len(waits) != 1 || waits[0].Status != store.SessionInputQueueStatusQueued ||
		waits[0].QuotaWait.SourceTurnID != s.turnID || waits[0].QuotaWait.Mode != mode {
		t.Fatalf("waits after the turn ended = (%+v, %v), want one queued %s wait of %s", waits, err, mode, s.turnID)
	}
	if !s.registered() {
		t.Fatal("wait of the ended turn must stay registered in quotaGate")
	}
	s.openPool()
	waitForCondition(t, "message ran after the pool opened", func() bool {
		pending, err := s.db.ListPendingSessionInputs(ctx, s.sess.ID)
		return err == nil && len(pending) == 0 && s.promptCount.Load() == 2 && !s.sess.IsPrompting()
	})
	return <-s.replayed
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

			// The turn stop calls the driver in its own goroutine.
			waitRowAtCancel := make(chan bool, 4)
			var cancelCalls atomic.Int32
			h.driver.cancelHook = func(_ *fakeProcess) error {
				cancelCalls.Add(1)
				waits, qErr := h.manager.inputQueue.PendingQuotaWaits(testutil.Context(t), sess.ID)
				waitRowAtCancel <- qErr == nil && len(waits) == 1
				return nil
			}

			sess.mu.Lock()
			sess.currentTurnID = "turn-silent-1"
			sess.currentPromptMessage = "do the silent task"
			sess.supervisionProgressAt = now.Add(-3 * time.Minute)
			sess.mu.Unlock()

			// Guard 1: pool is unknown -> must NOT trigger.
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls.Load() != 0 {
				t.Fatalf("unknown pool triggered silent cancel (%d calls)", cancelCalls.Load())
			}

			// Guard 2: mismatched route identity (r1 vs r2) -> must NOT trigger.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r2", ResumeSessions: true,
			})
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls.Load() != 0 {
				t.Fatalf("mismatched route triggered silent cancel (%d calls)", cancelCalls.Load())
			}

			// Switch pool to waiting matching r1; open tool call -> must NOT trigger.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			sess.mu.Lock()
			sess.openToolCalls = map[string]bool{"tc-1": true}
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls.Load() != 0 {
				t.Fatalf("open tool call triggered silent cancel (%d calls)", cancelCalls.Load())
			}

			// Guard 3: open permission -> must NOT trigger.
			sess.mu.Lock()
			sess.openToolCalls = nil
			sess.PendingPermissionCount = 1
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls.Load() != 0 {
				t.Fatalf("open permission triggered silent cancel (%d calls)", cancelCalls.Load())
			}

			// Guard 4: pending question / clarification -> must NOT trigger.
			sess.mu.Lock()
			sess.PendingPermissionCount = 0
			sess.PendingClarifyCount = 1
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls.Load() != 0 {
				t.Fatalf("pending clarification triggered silent cancel (%d calls)", cancelCalls.Load())
			}

			// Guard 5: progress only 1 minute ago -> must NOT trigger.
			sess.mu.Lock()
			sess.PendingClarifyCount = 0
			sess.supervisionProgressAt = now.Add(-1 * time.Minute)
			sess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), sess, nil, now)
			if cancelCalls.Load() != 0 {
				t.Fatalf("<2m silence triggered silent cancel (%d calls)", cancelCalls.Load())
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
				if cancelCalls.Load() != 0 {
					sess.setProviderRouting(origRoute)
					t.Fatalf("auth_mode=%q triggered silent cancel (%d calls)", mode, cancelCalls.Load())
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
			select {
			case stored := <-waitRowAtCancel:
				if !stored {
					t.Fatal("wait row was not persisted BEFORE CancelPromptWithCause ran")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("silent turn was not canceled")
			}
			if got := cancelCalls.Load(); got != 1 {
				t.Fatalf("cancelCalls = %d, want 1", got)
			}
			if !h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-silent-1") {
				t.Fatal("expected silent cancel flag to be recorded for turn-silent-1")
			}
		},
	)

	t.Run(
		"Should anchor silent wait to max(turn start, real progress) and ignore heartbeats and UpdatedAt (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)

			// Case 1: First silent turn with zero supervisionProgressAt. An agent_waiting heartbeat moving
			// UpdatedAt forward (even ahead of clock.Now) must not delay the 2m silent cancel.
			firstSess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut021-first-silent-heartbeat", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(first) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, firstSess.ID) })

			var cancelCount atomic.Int32
			h.driver.cancelHook = func(_ *fakeProcess) error {
				cancelCount.Add(1)
				return nil
			}

			firstTurnStart := start
			firstSess.mu.Lock()
			firstSess.currentTurnID = "turn-first-silent"
			firstSess.currentPromptMessage = "first silent prompt"
			firstSess.supervisionProgressAt = time.Time{}
			firstSess.UpdatedAt = start.Add(-10 * time.Minute)
			// Stale Activity.TurnID with no progress must not fall back to UpdatedAt.
			staleStart := start.Add(-10 * time.Minute)
			firstSess.Liveness = &store.SessionLivenessMeta{
				Activity: &store.SessionActivityMeta{
					TurnID:        "turn-stale",
					TurnStartedAt: &staleStart,
				},
			}
			firstSess.mu.Unlock()
			h.manager.checkSilentQuotaTurn(testutil.Context(t), firstSess, nil, start)
			if cancelCount.Load() != 0 {
				t.Fatalf("stale Activity.TurnID + old UpdatedAt triggered silent cancel (%d calls)", cancelCount.Load())
			}

			// Simulate prompt start + repeated agent_waiting heartbeats advancing UpdatedAt past now.
			firstSess.observeRuntimeActivity(store.SessionActivityMeta{
				TurnID:           "turn-first-silent",
				TurnStartedAt:    &firstTurnStart,
				LastActivityAt:   &firstTurnStart,
				LastActivityKind: runtimeActivityKindAgentWaiting,
			}, start.Add(13*time.Hour))

			h.manager.checkSilentQuotaTurn(testutil.Context(t), firstSess, nil, start.Add(time.Minute))
			if cancelCount.Load() != 0 {
				t.Fatalf("first silent turn canceled at +1m (%d calls)", cancelCount.Load())
			}
			h.manager.checkSilentQuotaTurn(testutil.Context(t), firstSess, nil, start.Add(2*time.Minute))
			if cancelCount.Load() != 1 {
				t.Fatalf("first silent turn with heartbeat UpdatedAt cancelCount = %d, want 1", cancelCount.Load())
			}

			// Case 2: Later silent turn after an old turn whose supervisionProgressAt is 10m old must anchor
			// to the new turn's TurnStartedAt and not cancel before 2m into the new turn.
			secondSess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut021-second-turn-after-old-progress", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(second) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, secondSess.ID) })

			newTurnStart := start.Add(10 * time.Minute)
			secondSess.mu.Lock()
			secondSess.currentTurnID = "turn-second-silent"
			secondSess.currentPromptMessage = "second silent prompt"
			secondSess.supervisionProgressAt = start
			secondSess.mu.Unlock()
			secondSess.observeRuntimeActivity(store.SessionActivityMeta{
				TurnID:           "turn-second-silent",
				TurnStartedAt:    &newTurnStart,
				LastActivityAt:   &newTurnStart,
				LastActivityKind: runtimeActivityKindPromptStarted,
			}, newTurnStart)

			h.manager.checkSilentQuotaTurn(testutil.Context(t), secondSess, nil, newTurnStart.Add(time.Minute))
			if cancelCount.Load() != 1 {
				t.Fatalf("new turn after old progress canceled at +1m (cancelCount=%d, want 1)", cancelCount.Load())
			}
			h.manager.checkSilentQuotaTurn(testutil.Context(t), secondSess, nil, newTurnStart.Add(2*time.Minute))
			if cancelCount.Load() != 2 {
				t.Fatalf("new turn after old progress at +2m cancelCount = %d, want 2", cancelCount.Load())
			}
		},
	)

	newSilentRaceSession := func(
		t *testing.T,
		now time.Time,
		name string,
		turnID string,
		hookStore *failingQuotaWaitInputStore,
	) (*harness, *mutableTestProviderPools, *Session, *atomic.Int32) {
		t.Helper()
		clock := newTestQuotaClock(now)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		h, db := newQuotaTestHarness(t, clock, pools, router)
		hookStore.GlobalDB = db
		wrappedQueue, err := inputqueue.New(
			hookStore,
			inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
			inputqueue.WithClock(clock.Now),
		)
		if err != nil {
			t.Fatalf("inputqueue.New() error = %v", err)
		}
		h.manager.inputQueue = wrappedQueue
		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Name: name, Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		var cancelCalls atomic.Int32
		h.driver.cancelHook = func(_ *fakeProcess) error {
			cancelCalls.Add(1)
			return nil
		}
		sess.mu.Lock()
		sess.currentTurnID = turnID
		sess.currentPromptMessage = "silent race prompt"
		sess.supervisionProgressAt = now.Add(-3 * time.Minute)
		sess.mu.Unlock()
		return h, pools, sess, &cancelCalls
	}

	t.Run(
		"Should abort silent quota cancel when a tool starts after the first check (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			var sess *Session
			hookStore := &failingQuotaWaitInputStore{
				hasSourceTurnHook: func(_ context.Context, _, turnID string) error {
					sess.trackSteerToolEvent(acp.AgentEvent{
						Type: acp.EventTypeToolCall, TurnID: turnID, ToolCallID: "tc-late",
					}, turnID)
					return nil
				},
			}
			h, _, s, cancelCalls := newSilentRaceSession(t, now, "ut021-tool-race", "turn-tool-race", hookStore)
			sess = s
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			if cancelCalls.Load() != 0 {
				t.Fatalf("cancelCalls = %d, want 0 when tool started before claim", cancelCalls.Load())
			}
			if waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID); err != nil || len(waits) != 0 {
				t.Fatalf("pending waits = (%+v, %v), want 0", waits, err)
			}
			if sess.ownsTurnStop("turn-tool-race") ||
				h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-tool-race") {
				t.Fatal("late tool start must leave no turn stop claim or silent cancel flag")
			}
		},
	)

	t.Run(
		"Should abort silent quota cancel when a newer turn B is active at the claim (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			var sess *Session
			hookStore := &failingQuotaWaitInputStore{
				hasSourceTurnHook: func(_ context.Context, _, _ string) error {
					sess.mu.Lock()
					sess.currentTurnID = "turn-b"
					sess.currentPromptMessage = "newer turn b"
					sess.supervisionProgressAt = now
					sess.mu.Unlock()
					return nil
				},
			}
			h, _, s, cancelCalls := newSilentRaceSession(t, now, "ut021-turn-b-race", "turn-a", hookStore)
			sess = s
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			if cancelCalls.Load() != 0 {
				t.Fatalf("cancelCalls = %d, want 0 when turn B replaced turn A before claim", cancelCalls.Load())
			}
			if waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID); err != nil || len(waits) != 0 {
				t.Fatalf("pending waits = (%+v, %v), want 0", waits, err)
			}
			if sess.ownsTurnStop("turn-a") || sess.ownsTurnStop("turn-b") ||
				h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-a") {
				t.Fatal("turn B active at claim must leave no turn stop claim or silent cancel flag")
			}
		},
	)

	t.Run(
		"Should remove wait row and keep completion when turn completes with output before insert (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			var (
				h    *harness
				sess *Session
			)
			hookStore := &failingQuotaWaitInputStore{
				enqueueBeforeHook: func(ctx context.Context, req store.SessionInputQueueInsert) error {
					ts := newPromptTurnDispatchState(sess, req.QuotaWait.SourceTurnID, TurnSourceUser, "work")
					ts.quotaProgressObserved = true
					doneEv := acp.AgentEvent{
						Type:             acp.EventTypeDone,
						SessionID:        sess.ID,
						TurnID:           ts.turnID,
						PromptStopReason: acp.PromptStopReasonEndTurn,
						StopReason:       string(acp.PromptStopReasonEndTurn),
					}
					if h.manager.settleProviderQuotaTurn(ctx, ts, doneEv) {
						t.Error("completed turn with output must not enter quota wait")
					}
					return nil
				},
			}
			var cancelCalls *atomic.Int32
			h, _, sess, cancelCalls = newSilentRaceSession(
				t, now, "ut021-complete-before-insert", "turn-complete-before", hookStore,
			)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			if waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID); err != nil || len(waits) != 0 {
				t.Fatalf("pending waits after completion before insert = (%+v, %v), want 0", waits, err)
			}
			if cancelCalls.Load() != 0 {
				t.Fatalf("cancelCalls = %d, want 0 when completion beat insert", cancelCalls.Load())
			}
			if h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-complete-before") {
				t.Fatal("silent cancel flag must be cleared when completion beat insert")
			}
			h.manager.quotaGate.mu.Lock()
			_, registered := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if registered {
				t.Fatal("session must not remain registered in quotaGate after completion before insert")
			}
			// A subsequent turn starting must not overwrite turn-complete-before's completion fact.
			nextTurn := newPromptTurnDispatchState(sess, "turn-next", TurnSourceUser, "next")
			h.manager.quotaWaitTrack.beginTurn(sess, nextTurn)
			if !h.manager.quotaWaitTrack.isTurnCompleted(sess.ID, "turn-complete-before") {
				t.Fatal("subsequent turn must not overwrite earlier turn completion fact")
			}
		},
	)

	t.Run(
		"Should clear gate registration and claim when turn completes with output after insert (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			var (
				h    *harness
				sess *Session
			)
			hookStore := &failingQuotaWaitInputStore{
				enqueueAfterHook: func(ctx context.Context, entry store.SessionInputQueueEntry, _ bool) {
					ts := newPromptTurnDispatchState(sess, entry.QuotaWait.SourceTurnID, TurnSourceUser, "work")
					ts.quotaProgressObserved = true
					doneEv := acp.AgentEvent{
						Type:             acp.EventTypeDone,
						SessionID:        sess.ID,
						TurnID:           ts.turnID,
						PromptStopReason: acp.PromptStopReasonEndTurn,
						StopReason:       string(acp.PromptStopReasonEndTurn),
					}
					if h.manager.settleProviderQuotaTurn(ctx, ts, doneEv) {
						t.Error("completed turn with output must not enter quota wait")
					}
				},
			}
			var cancelCalls *atomic.Int32
			h, _, sess, cancelCalls = newSilentRaceSession(
				t, now, "ut021-complete-after-insert", "turn-complete-after", hookStore,
			)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			if waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID); err != nil || len(waits) != 0 {
				t.Fatalf("pending waits after completion after insert = (%+v, %v), want 0", waits, err)
			}
			if cancelCalls.Load() != 0 {
				t.Fatalf("cancelCalls = %d, want 0 when completion happened right after insert", cancelCalls.Load())
			}
			if h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-complete-after") {
				t.Fatal("silent cancel flag must be cleared when completion won after insert")
			}
			h.manager.quotaGate.mu.Lock()
			_, registered := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if registered {
				t.Fatal("session must not remain registered in quotaGate after completion after insert")
			}
		},
	)

	t.Run(
		"Should release claim and clear silent mark on wait row write failure so turn continues (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			hookStore := &failingQuotaWaitInputStore{
				enqueueErr: errors.New("sqlite disk full"),
			}
			h, _, sess, cancelCalls := newSilentRaceSession(
				t, now, "ut021-write-fail", "turn-write-fail", hookStore,
			)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			promptDone := make(chan struct{})
			var closeOnce sync.Once
			h.driver.cancelHook = func(_ *fakeProcess) error {
				cancelCalls.Add(1)
				closeOnce.Do(func() { close(promptDone) })
				return nil
			}
			sess.mu.Lock()
			sess.currentPromptDone = promptDone
			sess.mu.Unlock()

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			if cancelCalls.Load() != 0 {
				t.Fatalf("cancelCalls = %d, want 0 on wait row write failure", cancelCalls.Load())
			}
			if h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-write-fail") {
				t.Fatal("silent cancel mark must not remain after write failure")
			}
			sess.mu.RLock()
			staleClaim := sess.turnStop != nil || sess.turnStopPending ||
				sess.promptCancelRequested || sess.currentPromptCancelTurn != ""
			sess.mu.RUnlock()
			if staleClaim {
				t.Fatal("write failure must release unstarted turn stop claim so turn continues cleanly")
			}

			// Clearing the write error lets the next supervision tick succeed without a stale claim or row.
			hookStore.enqueueErr = nil
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)
			outcome, err := h.manager.AwaitTurnQuiesced(ctx, sess.ID, "turn-write-fail")
			if err != nil || !outcome.Quiesced {
				t.Fatalf("AwaitTurnQuiesced() after write recovery = (%+v, %v), want quiesced", outcome, err)
			}
			if cancelCalls.Load() != 1 {
				t.Fatalf("cancelCalls after write recovery = %d, want 1", cancelCalls.Load())
			}
		},
	)

	t.Run(
		"Should execute joined operator stop when silent quota wait row write fails (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			var (
				h    *harness
				sess *Session
			)
			writeErr := errors.New("sqlite write failed")
			hookStore := &failingQuotaWaitInputStore{
				enqueueBeforeHook: func(ctx context.Context, _ store.SessionInputQueueInsert) error {
					res, err := h.manager.CancelPrompt(ctx, sess.ID)
					if err != nil || res.Outcome != PromptCancelOutcomeCanceled ||
						res.TurnID != "turn-write-fail-joined" {
						t.Errorf("joined CancelPrompt() = (%+v, %v), want canceled turn-write-fail-joined", res, err)
					}
					return writeErr
				},
			}
			var cancelCalls *atomic.Int32
			h, _, sess, cancelCalls = newSilentRaceSession(
				t, now, "ut021-write-fail-joined", "turn-write-fail-joined", hookStore,
			)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			promptDone := make(chan struct{})
			var closeOnce sync.Once
			h.driver.cancelHook = func(_ *fakeProcess) error {
				cancelCalls.Add(1)
				closeOnce.Do(func() { close(promptDone) })
				return nil
			}
			sess.mu.Lock()
			sess.currentPromptDone = promptDone
			sess.mu.Unlock()

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			outcome, err := h.manager.AwaitTurnQuiesced(ctx, sess.ID, "turn-write-fail-joined")
			if err != nil || !outcome.Quiesced {
				t.Fatalf("AwaitTurnQuiesced() = (%+v, %v), want joined operator stop quiesced", outcome, err)
			}
			if cancelCalls.Load() != 1 {
				t.Fatalf("cancelCalls = %d, want 1 for joined operator stop", cancelCalls.Load())
			}
			if waits, wErr := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID); wErr != nil || len(waits) != 0 {
				t.Fatalf("pending waits = (%+v, %v), want 0", waits, wErr)
			}
			if h.manager.quotaWaitTrack.isSilentCancel(sess.ID, "turn-write-fail-joined") {
				t.Fatal("silent cancel flag must be cleared before executing joined operator stop")
			}
			if !quotaStoredMarkerMatches(
				readStoredEvents(t, sess), "turn-write-fail-joined", transcript.MarkerPromptCancel, "",
			) {
				t.Fatal("joined operator cancel must emit prompt_cancel marker")
			}
		},
	)

	t.Run(
		"Should honor operator stop and operator turn cancel arriving during wait row write (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)

			// 1. Operator session stop during a successful wait row write ends the wait and never resumes.
			var (
				hStop    *harness
				sessStop *Session
			)
			stopHookStore := &failingQuotaWaitInputStore{
				enqueueBeforeHook: func(ctx context.Context, _ store.SessionInputQueueInsert) error {
					if err := hStop.manager.RequestStopWithCause(
						ctx, sessStop.ID, CauseUserRequested, "",
					); err != nil {
						t.Errorf("RequestStopWithCause() error = %v", err)
					}
					return nil
				},
			}
			var poolsStop *mutableTestProviderPools
			hStop, poolsStop, sessStop, _ = newSilentRaceSession(
				t, now, "ut021-operator-stop-write", "turn-stop-during-write", stopHookStore,
			)
			ctx := testutil.Context(t)
			hStop.manager.checkSilentQuotaTurn(ctx, sessStop, nil, now)

			stopOutcome, err := hStop.manager.AwaitStopped(ctx, sessStop.ID)
			if err != nil || stopOutcome.FinalState != StateStopped {
				t.Fatalf("AwaitStopped() = (%+v, %v), want StateStopped", stopOutcome, err)
			}
			if waits, wErr := hStop.manager.inputQueue.PendingQuotaWaits(
				ctx, sessStop.ID,
			); wErr != nil || len(waits) != 0 {
				t.Fatalf("pending waits after operator stop during row write = (%+v, %v), want 0", waits, wErr)
			}
			hStop.manager.quotaGate.mu.Lock()
			_, stopRegistered := hStop.manager.quotaGate.sessions[sessStop.ID]
			hStop.manager.quotaGate.mu.Unlock()
			if stopRegistered {
				t.Fatal("operator-stopped session must not remain registered in quotaGate")
			}
			hStop.driver.mu.Lock()
			startsBefore := len(hStop.driver.startCalls)
			hStop.driver.mu.Unlock()
			poolsStop.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			hStop.manager.ProviderPoolChanged("claude")
			hStop.driver.mu.Lock()
			startsAfter := len(hStop.driver.startCalls)
			hStop.driver.mu.Unlock()
			if startsAfter != startsBefore {
				t.Fatalf("operator-stopped session resumed on pool open: starts %d -> %d", startsBefore, startsAfter)
			}

			// 2. Operator turn cancel joining during a successful row write cancels the row and runs the cancel.
			var (
				hCancel    *harness
				sessCancel *Session
			)
			cancelHookStore := &failingQuotaWaitInputStore{
				enqueueBeforeHook: func(ctx context.Context, _ store.SessionInputQueueInsert) error {
					res, cancelErr := hCancel.manager.CancelPrompt(ctx, sessCancel.ID)
					if cancelErr != nil || res.Outcome != PromptCancelOutcomeCanceled ||
						res.TurnID != "turn-cancel-during-write" {
						t.Errorf("CancelPrompt() = (%+v, %v), want canceled turn-cancel-during-write", res, cancelErr)
					}
					return nil
				},
			}
			var cancelCalls *atomic.Int32
			hCancel, _, sessCancel, cancelCalls = newSilentRaceSession(
				t, now, "ut021-operator-cancel-write", "turn-cancel-during-write", cancelHookStore,
			)
			t.Cleanup(func() { reportSessionStop(t, hCancel, sessCancel.ID) })
			promptDone := make(chan struct{})
			var closeOnce sync.Once
			hCancel.driver.cancelHook = func(_ *fakeProcess) error {
				cancelCalls.Add(1)
				closeOnce.Do(func() { close(promptDone) })
				return nil
			}
			sessCancel.mu.Lock()
			sessCancel.currentPromptDone = promptDone
			sessCancel.mu.Unlock()

			hCancel.manager.checkSilentQuotaTurn(ctx, sessCancel, nil, now)
			cancelOutcome, err := hCancel.manager.AwaitTurnQuiesced(ctx, sessCancel.ID, "turn-cancel-during-write")
			if err != nil || !cancelOutcome.Quiesced {
				t.Fatalf("AwaitTurnQuiesced() = (%+v, %v), want quiesced", cancelOutcome, err)
			}
			if cancelCalls.Load() != 1 {
				t.Fatalf("cancelCalls = %d, want 1", cancelCalls.Load())
			}
			if waits, wErr := hCancel.manager.inputQueue.PendingQuotaWaits(
				ctx, sessCancel.ID,
			); wErr != nil || len(waits) != 0 {
				t.Fatalf("pending waits after operator cancel during row write = (%+v, %v), want 0", waits, wErr)
			}
			if hCancel.manager.quotaWaitTrack.isSilentCancel(sessCancel.ID, "turn-cancel-during-write") {
				t.Fatal("silent cancel flag must be cleared when operator cancel joined during row write")
			}
		},
	)

	t.Run(
		"Should start a queued normal message when turn completes during silent wait row write (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var (
				mu         sync.Mutex
				firstTurn  chan acp.AgentEvent
				firstReq   acp.PromptRequest
				delivered  []string
				turn2Done  = make(chan struct{})
				streamDone = make(chan struct{})
			)
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				mu.Lock()
				delivered = append(delivered, req.Message)
				call := len(delivered)
				ch := make(chan acp.AgentEvent, 4)
				if call == 1 {
					firstTurn = ch
					firstReq = req
					mu.Unlock()
					return ch, nil
				}
				mu.Unlock()
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Text: "queued message handled", Timestamp: clock.Now(),
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				close(turn2Done)
				return ch, nil
			}

			var sess *Session
			hookStore := &failingQuotaWaitInputStore{
				GlobalDB: db,
				enqueueBeforeHook: func(_ context.Context, _ store.SessionInputQueueInsert) error {
					mu.Lock()
					ch, req := firstTurn, firstReq
					mu.Unlock()
					ch <- acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, SessionID: sess.ID,
						TurnID: req.TurnID, Text: "first turn done during write", Timestamp: clock.Now(),
					}
					ch <- acp.AgentEvent{
						Type: acp.EventTypeDone, SessionID: sess.ID,
						TurnID: req.TurnID, Timestamp: clock.Now(),
					}
					close(ch)
					<-streamDone
					waitForCondition(t, "first turn marked completed while claim held", func() bool {
						return h.manager.quotaWaitTrack.isTurnCompleted(sess.ID, req.TurnID) &&
							sess.CurrentTurnID() == ""
					})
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

			ctx := testutil.Context(t)
			sess, err = h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut021-queued-after-release", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			stream, err := h.manager.Prompt(ctx, sess.ID, "first turn prompt")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			go func() {
				defer close(streamDone)
				for range stream {
				}
			}()
			waitForCondition(t, "first turn active", func() bool {
				return sess.CurrentTurnID() != ""
			})
			if _, err := h.manager.SendPrompt(ctx, sess.ID, SendPromptOpts{
				Message: "queued normal follow-up",
				Mode:    BusyInputModeQueue,
				Caller:  PromptCaller{Kind: "human", ID: "op", Source: "test"},
			}); err != nil {
				t.Fatalf("SendPrompt(queue) error = %v", err)
			}

			clock.Advance(3 * time.Minute)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, clock.Now())

			select {
			case <-turn2Done:
			case <-ctx.Done():
				t.Fatal("queued normal message never started after releasing aborted silent turn claim")
			}
			waitForCondition(t, "queued normal turn finished", func() bool {
				return !sess.IsPrompting()
			})
			mu.Lock()
			got := slices.Clone(delivered)
			mu.Unlock()
			if !slices.Equal(got, []string{"first turn prompt", "queued normal follow-up"}) {
				t.Fatalf("delivered prompts = %v, want [first turn prompt, queued normal follow-up]", got)
			}
			if waits, wErr := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID); wErr != nil || len(waits) != 0 {
				t.Fatalf("pending quota waits = (%+v, %v), want 0", waits, wErr)
			}
		},
	)

	for _, tc := range []struct {
		name string
		// stop ends the turn after the permission closed.
		stop func(ctx context.Context, stall *silentQuotaStall)
	}{
		{
			name: "Should continue turn when a permission opens during wait row write, then wait after a second stall (UT-021)",
			stop: func(ctx context.Context, stall *silentQuotaStall) {
				stall.h.manager.checkSilentQuotaTurn(ctx, stall.sess, nil, stall.clock.Now())
			},
		},
		{
			name: "Should continue turn when a permission opens during wait row write, then wait after a refusal (UT-021)",
			stop: func(_ context.Context, stall *silentQuotaStall) {
				event := quotaTestRefusal()
				event.Failure = &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"}
				stall.finishFirst(event)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			var (
				stall          *silentQuotaStall
				permissionOnce sync.Once
			)
			stall = startSilentQuotaStall(t, &failingQuotaWaitInputStore{
				enqueueBeforeHook: func(context.Context, store.SessionInputQueueInsert) error {
					permissionOnce.Do(func() {
						stall.sess.mu.Lock()
						stall.sess.PendingPermissionCount = 1
						stall.sess.mu.Unlock()
					})
					return nil
				},
			})
			h, sess, turnID := stall.h, stall.sess, stall.turnID
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, stall.clock.Now())

			if calls := stall.cancelCalls.Load(); calls != 0 {
				t.Fatalf("cancelCalls = %d, want 0 when permission opened during wait row write", calls)
			}
			if row, found, err := stall.db.GetQuotaWaitForSourceTurn(ctx, sess.ID, turnID); err != nil || found {
				t.Fatalf("wait row of the continued turn = (%+v, %t, %v), want none in any status", row, found, err)
			}
			if h.manager.quotaWaitTrack.isSilentCancel(sess.ID, turnID) {
				t.Fatal("silent cancel flag must be cleared when permission opened during write")
			}
			if stall.registered() {
				t.Fatal("session must not stay registered in quotaGate when permission opened during write")
			}
			sess.mu.Lock()
			staleClaim := sess.turnStop != nil || sess.turnStopPending ||
				sess.promptCancelRequested || sess.currentPromptCancelTurn != ""
			stillActive := sess.currentTurnID == turnID
			sess.PendingPermissionCount = 0
			sess.mu.Unlock()
			if staleClaim {
				t.Fatal("turn stop claim must be released so turn continues after permission opens")
			}
			if !stillActive {
				t.Fatal("turn must remain active after permission opens during wait row write")
			}

			tc.stop(ctx, stall)
			<-stall.streamDone
			waitForCondition(t, "first turn ended", func() bool { return !sess.IsPrompting() })
			stall.requireOneReplay(ctx, t)
		})
	}

	for _, tc := range []struct {
		name string
		// events end the first turn after the row write and before the silent check continues.
		events     []acp.AgentEvent
		wantReplay bool
	}{
		{
			name:       "Should keep the wait when the turn ends without output during the row write (UT-021)",
			events:     []acp.AgentEvent{{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}},
			wantReplay: true,
		},
		{
			name:       "Should keep the wait when the stream closes without a result during the row write (UT-021)",
			wantReplay: true,
		},
		{
			name: "Should drop the wait when the turn ends with output during the row write (UT-021)",
			events: []acp.AgentEvent{
				{Type: acp.EventTypeAgentMessage, Text: "late answer"},
				{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			var stall *silentQuotaStall
			stall = startSilentQuotaStall(t, &failingQuotaWaitInputStore{
				enqueueAfterHook: func(context.Context, store.SessionInputQueueEntry, bool) {
					stall.finishFirst(tc.events...)
					<-stall.streamDone
					waitForCondition(t, "first turn released its slot", func() bool {
						return stall.sess.CurrentTurnID() == ""
					})
				},
			})

			stall.h.manager.checkSilentQuotaTurn(ctx, stall.sess, nil, stall.clock.Now())

			if calls := stall.cancelCalls.Load(); calls != 0 {
				t.Fatalf("cancelCalls = %d, want no stop of an ended turn", calls)
			}
			waitForCondition(t, "claim of the ended turn released", func() bool { return !stall.sess.IsPrompting() })
			if tc.wantReplay {
				stall.requireOneReplay(ctx, t)
				return
			}
			waits, err := stall.db.ListPendingQuotaWaitInputsForSession(ctx, stall.sess.ID)
			if err != nil || len(waits) != 0 || stall.registered() {
				t.Fatalf("waits = (%+v, %v), registered = %t; want no wait after a result",
					waits, err, stall.registered())
			}
		})
	}

	setPool := func(state ProviderPoolState) func(*mutableTestProviderPools) {
		return func(pools *mutableTestProviderPools) { pools.Set("claude", "", state) }
	}
	unknownPool := setPool(ProviderPoolState{Status: ProviderPoolUnknown, RouteID: "r1", ResumeSessions: true})
	for _, tc := range []struct {
		name string
		mode string
		// attempt is the attempt of the previous wait.
		attempt int
		// read is the pool read that sees the change. Zero applies the change during the row write.
		read   int32
		change func(*mutableTestProviderPools)
	}{
		{name: "Should continue turn when the pool becomes unknown during the row write (UT-021)", change: unknownPool},
		{
			name: "Should continue turn when the pool opens during the row write (UT-021)",
			change: setPool(ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			}),
		},
		{
			name:   "Should continue turn when automatic resume turns off during the row write (UT-021)",
			change: setPool(ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1"}),
		},
		{
			name: "Should continue turn when the runtime route changes during the row write (UT-021)",
			change: setPool(ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", RuntimeRouteID: "r2", ResumeSessions: true,
			}),
		},
		{
			name:   "Should continue turn when the route goes away during the row write (UT-021)",
			change: func(pools *mutableTestProviderPools) { pools.Delete("claude", "") },
		},
		{
			// Reads 1 and 2 precede the claim, and read 3 follows the row write.
			name: "Should continue turn when the pool becomes unknown during registration (UT-021)",
			read: 4, change: unknownPool,
		},
		{
			name:    "Should continue turn when the pool becomes unknown at the replay attempt limit (UT-021)",
			mode:    store.SessionInputQuotaWaitModeReplay,
			attempt: quotaGateMaxRefusals - 1, change: unknownPool,
		},
		{
			// The attempt limit writes no row in continue mode, so read 3 is the last check.
			name:    "Should continue turn when the pool becomes unknown at the continue attempt limit (UT-021)",
			mode:    store.SessionInputQuotaWaitModeContinue,
			attempt: quotaGateMaxRefusals - 1, read: 3, change: unknownPool,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const turnID = "turn-pool-change"
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			var pools *mutableTestProviderPools
			hookStore := &failingQuotaWaitInputStore{
				enqueueAfterHook: func(context.Context, store.SessionInputQueueEntry, bool) {
					if tc.read == 0 {
						tc.change(pools)
					}
				},
			}
			h, testPools, sess, cancelCalls := newSilentRaceSession(t, now, "ut021-pool-change", turnID, hookStore)
			pools = testPools
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			if tc.attempt > 0 {
				turnState := newPromptTurnDispatchState(sess, turnID, TurnSourceUser, "silent race prompt")
				turnState.quotaWait = &store.SessionInputQuotaWait{
					Mode: tc.mode, SourceTurnID: "turn-before", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now.Add(-time.Hour), RefusedAt: now.Add(-time.Hour), Attempt: tc.attempt,
				}
				h.manager.quotaWaitTrack.beginTurn(sess, turnState)
			}
			var reads atomic.Int32
			pools.BeforeReads(func() {
				if reads.Add(1) == tc.read {
					tc.change(pools)
				}
			})

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			if got := reads.Load(); got < max(tc.read, 3) {
				t.Fatalf("pool reads = %d, want a read after the claim", got)
			}
			if row, found, err := hookStore.GetQuotaWaitForSourceTurn(ctx, sess.ID, turnID); err != nil || found {
				t.Fatalf("wait row of the continued turn = (%+v, %t, %v), want none in any status", row, found, err)
			}
			if h.manager.quotaWaitTrack.isSilentCancel(sess.ID, turnID) {
				t.Fatal("silent cancel flag must be cleared when the turn continues")
			}
			h.manager.quotaGate.mu.Lock()
			_, registered := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if registered {
				t.Fatal("session must not stay registered in quotaGate when the turn continues")
			}
			sess.mu.RLock()
			claimed := sess.turnStop != nil || sess.turnStopPending || sess.promptCancelRequested
			active := sess.currentTurnID == turnID
			sess.mu.RUnlock()
			if claimed || !active || cancelCalls.Load() != 0 {
				t.Fatalf("turn claimed = %t, active = %t, cancelCalls = %d; want an active turn without a stop",
					claimed, active, cancelCalls.Load())
			}
			if quotaStoredMarkerMatches(readStoredEvents(t, sess), turnID, transcript.MarkerProviderQuotaWait, "") {
				t.Fatal("a turn that continues must not record a quota wait marker")
			}
		})
	}

	for _, tc := range []struct {
		name string
		// output reports that the provider sends text between the silent check and its refusal.
		output bool
		// limit starts the check at the attempt limit of a continuation, which writes no row. The refusal comes
		// after the limit decision.
		limit   bool
		mode    string
		text    string
		attempt int
	}{
		{
			name: "Should keep the wait row when a refusal takes it over before the silent check aborts (UT-021)",
			mode: store.SessionInputQuotaWaitModeReplay, text: "silent race prompt", attempt: 3,
		},
		{
			name:   "Should continue the turn when a refusal after output takes over the row of the silent check (UT-021)",
			output: true,
			mode:   store.SessionInputQuotaWaitModeContinue, text: quotaContinuePromptHeader, attempt: 1,
		},
		{
			name:   "Should keep the wait of a refusal after output when the silent check ends at the limit (UT-021)",
			output: true, limit: true,
			mode: store.SessionInputQuotaWaitModeContinue, text: quotaContinuePromptHeader, attempt: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const turnID = "turn-takeover"
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			var (
				h       *harness
				sess    *Session
				refused *promptTurnDispatchState
				entryID string
				event   = quotaTestRefusal()
			)
			refuse := func(ctx context.Context) {
				if tc.output {
					h.manager.observeQuotaTurnEvent(ctx, sess, refused, &acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, TurnID: turnID, Text: "partial answer",
					})
				}
				if !h.manager.observeQuotaTurnEvent(ctx, sess, refused, &event) {
					t.Error("refusal must enter a quota wait")
				}
			}
			hookStore := &failingQuotaWaitInputStore{
				enqueueAfterHook: func(ctx context.Context, entry store.SessionInputQueueEntry, _ bool) {
					// The write of the refusal calls this hook again.
					if entryID != "" {
						return
					}
					entryID = entry.ID
					if tc.limit {
						return
					}
					refuse(ctx)
					sess.mu.Lock()
					sess.PendingPermissionCount = 1
					sess.mu.Unlock()
				},
			}
			var cancelCalls *atomic.Int32
			h, _, sess, cancelCalls = newSilentRaceSession(t, now, "ut021-refusal-takeover", turnID, hookStore)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			refused = newPromptTurnDispatchState(sess, turnID, TurnSourceUser, "silent race prompt")
			refused.quotaWait = &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-before",
				Provider: "claude", RouteID: "r1",
				WaitStartedAt: now.Add(-time.Hour), RefusedAt: now.Add(-time.Hour), Attempt: 2,
			}
			ctx := testutil.Context(t)
			if tc.limit {
				refused.quotaWait.Mode = store.SessionInputQuotaWaitModeContinue
				refused.quotaWait.Attempt = quotaGateMaxRefusals - 1
				refusedAtLimit := false
				refuseAtLimit := func() {
					if !refusedAtLimit {
						refusedAtLimit = true
						refuse(ctx)
					}
				}
				// The refusal comes at the first step after the limit decision that does not hold the row lock.
				hookStore.cancelPendingWaitsHook = func(string, string) error {
					if h.manager.quotaWaitTrack.rowMu.TryLock() {
						h.manager.quotaWaitTrack.rowMu.Unlock()
						refuseAtLimit()
					}
					return nil
				}
				sess.setRecorder(&quotaEventHookRecorder{
					EventRecorder: sess.recorderHandle(),
					onRecord: func(ev store.SessionEvent) error {
						if quotaStoredMarkerMatches([]store.SessionEvent{ev}, turnID,
							transcript.MarkerProviderQuotaWait, quotaWaitEndedReasonAttemptLimit) {
							refuseAtLimit()
						}
						return nil
					},
				})
				promptDone := make(chan struct{})
				var closeOnce sync.Once
				h.driver.cancelHook = func(*fakeProcess) error {
					cancelCalls.Add(1)
					closeOnce.Do(func() { close(promptDone) })
					return nil
				}
				sess.mu.Lock()
				sess.currentPromptDone = promptDone
				sess.mu.Unlock()
			}
			h.manager.quotaWaitTrack.beginTurn(sess, refused)

			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)

			if entryID == "" || !h.manager.settleProviderQuotaTurn(ctx, refused, event) {
				t.Fatal("refused turn must enter its quota wait")
			}
			waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
			if err != nil || len(waits) != 1 || waits[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("pending waits = (%+v, %v), want the row of the refused turn", waits, err)
			}
			row := waits[0]
			if row.ID != entryID || row.Text != tc.text || row.QuotaWait.Mode != tc.mode ||
				row.QuotaWait.Attempt != tc.attempt {
				t.Fatalf("wait row = %+v with %+v, want entry %s, mode %s, attempt %d and text %q",
					row, row.QuotaWait, entryID, tc.mode, tc.attempt, tc.text)
			}
			if startedNow := row.QuotaWait.WaitStartedAt.Equal(now); startedNow != tc.output {
				t.Fatalf("wait started at %s, want a new start only after output", row.QuotaWait.WaitStartedAt)
			}
			h.manager.quotaGate.mu.Lock()
			_, registered := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if !registered {
				t.Fatal("session of the refused turn must stay registered for the pool release")
			}
			if !tc.limit && cancelCalls.Load() != 0 {
				t.Fatalf("cancelCalls = %d, want 0 for an ineligible turn", cancelCalls.Load())
			}
		})
	}

	for _, tc := range []struct {
		name string
		// events arrive after the stop of the silent turn started. The stream then closes.
		events []acp.AgentEvent
	}{
		{
			name: "Should continue a silent turn that sends text during its stop and ends as canceled (UT-021)",
			events: []acp.AgentEvent{
				{Type: acp.EventTypeAgentMessage, Text: "partial answer"},
				{
					Type:             acp.EventTypeDone,
					StopReason:       string(acp.PromptStopReasonCancelled),
					PromptStopReason: acp.PromptStopReasonCancelled,
				},
			},
		},
		{
			name:   "Should continue a silent turn that calls a tool during its stop and closes without a result (UT-021)",
			events: []acp.AgentEvent{{Type: acp.EventTypeToolCall, ToolCallID: "tc-late", Title: "write a file"}},
		},
		{
			name: "Should continue a silent turn that sends text during its stop and then fails (UT-021)",
			events: []acp.AgentEvent{
				{Type: acp.EventTypeAgentMessage, Text: "partial answer"},
				{
					Type: acp.EventTypeError, Error: "prompt failed",
					Failure: &store.SessionFailure{Kind: store.FailurePrompt, Summary: "prompt failed"},
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			stall := startSilentQuotaStall(t, &failingQuotaWaitInputStore{})
			stall.h.driver.cancelHook = func(*fakeProcess) error {
				stall.finishFirst(tc.events...)
				return nil
			}

			stall.h.manager.checkSilentQuotaTurn(ctx, stall.sess, nil, stall.clock.Now())

			<-stall.streamDone
			waitForCondition(t, "stopped turn ended", func() bool { return !stall.sess.IsPrompting() })
			if got := countQuotaStoredMarkers(
				readStoredEvents(t, stall.sess), transcript.MarkerProviderQuotaWait,
			); got != 1 {
				t.Fatalf("quota wait markers = %d, want one start of the wait", got)
			}
			stall.requireOneContinuation(ctx, t)
		})
	}

	for _, tc := range []struct {
		name string
		// cancelFails also fails the cancellation of the row, so only the dispatch guard holds the message.
		cancelFails bool
	}{
		{name: "Should end the wait of a turn with output when its continuation cannot be written (UT-021)"},
		{
			name:        "Should never send the message again when the cancellation of its row fails too (UT-021)",
			cancelFails: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			writeErr := errors.New("database is locked")
			const followerQuestion = "follower of the stalled turn"
			var followers []string
			if tc.cancelFails {
				followers = []string{followerQuestion}
			}
			var failing atomic.Bool
			failing.Store(tc.cancelFails)
			stall := startSilentQuotaStall(t, &failingQuotaWaitInputStore{
				enqueueBeforeHook: func(_ context.Context, req store.SessionInputQueueInsert) error {
					if req.ReplaceQueuedWait {
						return writeErr
					}
					return nil
				},
				cancelSourceTurnHook: func(string) error {
					if failing.Load() {
						return writeErr
					}
					return nil
				},
			}, followers...)
			stall.h.driver.cancelHook = func(*fakeProcess) error {
				stall.finishFirst(
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "partial answer"},
					acp.AgentEvent{
						Type:             acp.EventTypeDone,
						StopReason:       string(acp.PromptStopReasonCancelled),
						PromptStopReason: acp.PromptStopReasonCancelled,
					},
				)
				return nil
			}
			rowStatus := func() string {
				row, found, err := stall.db.GetQuotaWaitForSourceTurn(ctx, stall.sess.ID, stall.turnID)
				if err != nil || !found {
					t.Fatalf("GetQuotaWaitForSourceTurn() = (%+v, %t, %v), want the row", row, found, err)
				}
				return row.Status
			}

			stall.h.manager.checkSilentQuotaTurn(ctx, stall.sess, nil, stall.clock.Now())
			<-stall.streamDone
			waitForCondition(t, "stopped turn ended", func() bool { return !stall.sess.IsPrompting() })
			stall.openPool()
			stall.h.manager.startNextQueuedInputPrompt(stall.sess.ID)
			if tc.cancelFails {
				if got := rowStatus(); got != store.SessionInputQueueStatusQueued {
					t.Fatalf("row status = %q, want queued while each write fails", got)
				}
				rows, err := stall.db.ListPendingSessionInputs(ctx, stall.sess.ID)
				if err != nil || len(rows) != 2 || rows[1].Text != followerQuestion ||
					rows[1].RestoredTurnID != stall.turnID || rows[1].Status != store.SessionInputQueueStatusQueued {
					t.Fatalf("queue while each write fails = (%+v, %v), want the wait and its follower", rows, err)
				}
				failing.Store(false)
				stall.h.manager.startNextQueuedInputPrompt(stall.sess.ID)
			}
			waitForCondition(t, "wait row canceled", func() bool {
				return rowStatus() == store.SessionInputQueueStatusCanceled
			})
			if rows, err := stall.db.ListPendingSessionInputs(ctx, stall.sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("queue after the cancellation = (%+v, %v), want no message of the ended turn", rows, err)
			}

			stream, err := stall.h.manager.Prompt(ctx, stall.sess.ID, "next question")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			collectEvents(t, stream)
			message := <-stall.replayed
			if !strings.Contains(message, "next question") || strings.Contains(message, stalledQuestion) ||
				strings.Contains(message, followerQuestion) {
				t.Fatalf("message after the failed write = %q, want only the new message", message)
			}
			if got := stall.promptCount.Load(); got != 2 {
				t.Fatalf("prompts = %d, want the stalled turn and the new message", got)
			}
		})
	}

	t.Run(
		"Should keep the wait row when the agent exits after the silent check wrote it (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			const turnID = "turn-exit-during-write"
			var (
				h    *harness
				sess *Session
			)
			hookStore := &failingQuotaWaitInputStore{
				enqueueAfterHook: func(ctx context.Context, _ store.SessionInputQueueEntry, _ bool) {
					ended := newPromptTurnDispatchState(sess, turnID, TurnSourceUser, "silent race prompt")
					if settlement := h.manager.settleSilentQuotaWait(ctx, ended, true); !settlement.silent {
						t.Error("the ended turn must enter its silent quota wait")
					}
					sess.mu.Lock()
					sess.State, sess.stopCause = StateStopping, CauseProcessExited
					sess.mu.Unlock()
				},
			}
			h, _, sess, _ = newSilentRaceSession(t, now, "ut021-agent-exit", turnID, hookStore)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			ctx := testutil.Context(t)
			h.manager.checkSilentQuotaTurn(ctx, sess, nil, now)
			sess.mu.Lock()
			sess.State, sess.stopCause = StateActive, CauseNone
			sess.mu.Unlock()

			waits, err := h.manager.inputQueue.PendingQuotaWaits(ctx, sess.ID)
			if err != nil || len(waits) != 1 || waits[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("pending waits after an agent exit = (%+v, %v), want the row of the silent turn", waits, err)
			}
		},
	)

	t.Run(
		"Should end wait on operator CancelPrompt during stop ladder while preserving wait on steer join (UT-021)",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name          string
				triggerJoin   func(ctx context.Context, m *Manager, sessionID string) error
				wantWaitKept  bool
				wantAfterOpen int32
			}{
				{
					name: "operator CancelPrompt after startTurnStop ends wait",
					triggerJoin: func(ctx context.Context, m *Manager, sessionID string) error {
						res, err := m.CancelPrompt(ctx, sessionID)
						if err != nil {
							return err
						}
						if res.Outcome != PromptCancelOutcomeCanceled {
							return fmt.Errorf("CancelPrompt outcome = %q, want canceled", res.Outcome)
						}
						return nil
					},
					wantWaitKept:  false,
					wantAfterOpen: 1,
				},
				{
					name: "daemon steer fallback join after startTurnStop preserves wait",
					triggerJoin: func(ctx context.Context, m *Manager, sessionID string) error {
						res, err := m.CancelPromptWithCause(ctx, sessionID, PromptCancelSteerFallback)
						if err != nil {
							return err
						}
						if res.Outcome != PromptCancelOutcomeCanceled {
							return fmt.Errorf("CancelPromptWithCause outcome = %q, want canceled", res.Outcome)
						}
						return nil
					},
					wantWaitKept:  true,
					wantAfterOpen: 2,
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
					clock := newTestQuotaClock(start)
					pools := newMutableTestProviderPools()
					pools.Set("claude", "", ProviderPoolState{
						Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
					})
					router := newBoundTestProxyRouter("claude", "r1")
					h, db := newQuotaTestHarness(t, clock, pools, router)
					cleanupTestManager(t, h.manager)

					var (
						mu         sync.Mutex
						promptNum  atomic.Int32
						activeCh   chan acp.AgentEvent
						activeReq  acp.PromptRequest
						cancelOnce sync.Once
						joinErr    error
					)
					h.driver.promptHook = func(
						proc *fakeProcess, req acp.PromptRequest,
					) (<-chan acp.AgentEvent, error) {
						n := promptNum.Add(1)
						ch := make(chan acp.AgentEvent, 4)
						if n == 1 {
							mu.Lock()
							activeCh = ch
							activeReq = req
							mu.Unlock()
							return ch, nil
						}
						ch <- acp.AgentEvent{
							Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
							TurnID: req.TurnID, Text: "resumed after steer join", Timestamp: clock.Now(),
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
						AgentName: "coder", Name: "ut021-stop-ladder-join", Workspace: h.workspaceID,
					}))
					if err != nil {
						t.Fatalf("Create() error = %v", err)
					}
					h.driver.cancelHook = func(proc *fakeProcess) error {
						cancelOnce.Do(func() {
							// Join runs inside executeTurnStop, strictly after startTurnStop and before Done.
							joinErr = tc.triggerJoin(ctx, h.manager, sess.ID)
							mu.Lock()
							ch, req := activeCh, activeReq
							mu.Unlock()
							ch <- acp.AgentEvent{
								Type:             acp.EventTypeDone,
								SessionID:        proc.handle.SessionID,
								TurnID:           req.TurnID,
								StopReason:       string(acp.PromptStopReasonCancelled),
								PromptStopReason: acp.PromptStopReasonCancelled,
								Timestamp:        clock.Now(),
							}
							close(ch)
						})
						return nil
					}

					stream, err := h.manager.Prompt(ctx, sess.ID, "silent prompt canceled mid-ladder")
					if err != nil {
						t.Fatalf("Prompt() error = %v", err)
					}
					streamDone := make(chan struct{})
					go func() {
						defer close(streamDone)
						for range stream {
						}
					}()
					waitForCondition(t, "turn 1 active", func() bool {
						return promptNum.Load() == 1 && sess.CurrentTurnID() != ""
					})

					clock.Advance(3 * time.Minute)
					h.manager.checkSilentQuotaTurn(ctx, sess, nil, clock.Now())
					<-streamDone
					waitForCondition(t, "turn 1 quiesced", func() bool {
						return !sess.IsPrompting()
					})
					if joinErr != nil {
						t.Fatalf("join trigger error = %v", joinErr)
					}

					waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
					if wErr != nil {
						t.Fatalf("ListPendingQuotaWaitInputsForSession() error = %v", wErr)
					}
					if tc.wantWaitKept {
						if len(waits) != 1 {
							t.Fatalf("pending waits = %d, want 1 after daemon steer join", len(waits))
						}
					} else {
						if len(waits) != 0 {
							t.Fatalf("pending waits = %d, want 0 after operator CancelPrompt join", len(waits))
						}
						h.manager.quotaGate.mu.Lock()
						_, registered := h.manager.quotaGate.sessions[sess.ID]
						h.manager.quotaGate.mu.Unlock()
						if registered {
							t.Fatal("session must be unregistered from quotaGate after operator CancelPrompt join")
						}
					}

					pools.Set("claude", "", ProviderPoolState{
						Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
					})
					h.manager.ProviderPoolChanged("claude")
					if tc.wantWaitKept {
						waitForCondition(t, "preserved wait resumed on pool open", func() bool {
							return promptNum.Load() == tc.wantAfterOpen && !sess.IsPrompting()
						})
					} else if promptNum.Load() != tc.wantAfterOpen {
						t.Fatalf("prompt count after pool open = %d, want %d", promptNum.Load(), tc.wantAfterOpen)
					}
				})
			}
		},
	)

	for _, steerJoins := range []bool{false, true} {
		t.Run(
			fmt.Sprintf(
				"Should replay once when the silent quota turn stop fails with a steer join=%t [O-16]",
				steerJoins,
			),
			func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
				clock := newTestQuotaClock(now)
				reopens := now.Add(time.Hour)
				pools := newMutableTestProviderPools()
				pools.Set("claude", "", ProviderPoolState{
					Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
				})
				router := newBoundTestProxyRouter("claude", "r1")
				h, db := newQuotaTestHarness(t, clock, pools, router)
				cleanupTestManager(t, h.manager)

				var mgr *Manager
				inputs := &failingQuotaWaitInputStore{GlobalDB: db}
				if steerJoins {
					inputs.enqueueBeforeHook = func(ctx context.Context, req store.SessionInputQueueInsert) error {
						_, joinErr := mgr.CancelPromptWithCause(ctx, req.SessionID, PromptCancelSteerFallback)
						return joinErr
					}
				}
				mgr = newManagerWithHarness(t, h,
					WithSessionCatalog(db),
					WithSessionInputQueueStore(inputs),
					WithNow(clock.Now),
					WithProviderPools(pools),
					WithProviderProxy(router),
					WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: 10 * time.Millisecond}),
				)
				cleanupTestManager(t, mgr)

				var promptCalls, replayCalls atomic.Int32
				var failRebind atomic.Bool
				h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					n := promptCalls.Add(1)
					ch := make(chan acp.AgentEvent, 2)
					if n == 1 {
						go func() {
							defer close(ch)
							<-proc.done
						}()
						return ch, nil
					}
					if req.Message == "silent prompt whose cancel fails" {
						replayCalls.Add(1)
					}
					ch <- acp.AgentEvent{
						Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}
				h.driver.cancelHook = func(*fakeProcess) error {
					return errors.New("agent refused cancel")
				}
				h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
					if failRebind.Load() {
						return nil, errors.New("rebind runtime failed")
					}
					acpSessionID := fmt.Sprintf("acp-o16-%d", sequence)
					if opts.ResumeSessionID != "" {
						acpSessionID = opts.ResumeSessionID
					}
					return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID), nil
				}

				sess, err := mgr.Create(ctx, new(CreateOpts{
					AgentName: "coder", Name: "o16-silent-cancel-fail", Workspace: h.workspaceID,
				}))
				if err != nil {
					t.Fatalf("Create() error = %v", err)
				}

				streamDone := make(chan struct{})
				go func() {
					defer close(streamDone)
					stream, pErr := mgr.Prompt(ctx, sess.ID, "silent prompt whose cancel fails")
					if pErr != nil {
						return
					}
					for range stream {
					}
				}()
				waitForCondition(t, "silent turn active", func() bool {
					return promptCalls.Load() == 1 && sess.CurrentTurnID() != ""
				})

				failRebind.Store(true)
				clock.Advance(3 * time.Minute)
				mgr.checkSilentQuotaTurn(ctx, sess, nil, clock.Now())
				<-streamDone
				waitForCondition(t, "session stops after failed silent turn stop", func() bool {
					if _, live := mgr.Get(sess.ID); live {
						return false
					}
					info, stErr := mgr.StoredStatus(ctx, sess.ID)
					return stErr == nil && info != nil && info.State == StateStopped
				})

				info, stErr := mgr.StoredStatus(ctx, sess.ID)
				if stErr != nil || info == nil || info.StopReason != store.StopError {
					t.Fatalf(
						"StoredStatus after failed silent cancel = (%+v, %v), want StopError (not StopUserCanceled)",
						info,
						stErr,
					)
				}
				waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
				if wErr != nil || len(waits) != 1 || waits[0].Text != "silent prompt whose cancel fails" {
					t.Fatalf("pending waits after failed silent cancel = (%+v, %v), want 1 preserved wait", waits, wErr)
				}
				if got := countQuotaNotSentMarkers(t, mgr, sess.ID, "", ""); got != 0 {
					t.Fatalf("Not sent markers after failed silent cancel = %d, want 0", got)
				}

				failRebind.Store(false)
				pools.Set("claude", "", ProviderPoolState{
					Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
				})
				mgr.ProviderPoolChanged("claude")
				waitForCondition(t, "preserved silent wait replays once on pool open", func() bool {
					live, ok := mgr.Get(sess.ID)
					return ok && !live.IsPrompting() && replayCalls.Load() == 1
				})
				if err := mgr.WaitForPromptDrains(ctx); err != nil {
					t.Fatalf("WaitForPromptDrains() error = %v", err)
				}
				if got := replayCalls.Load(); got != 1 {
					t.Fatalf("replayCalls = %d, want 1", got)
				}
				if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
					t.Fatalf("pending waits after reopen replay = (%+v, %v), want 0", rows, err)
				}
			},
		)
	}

	t.Run(
		"Should end wait when operator CancelPrompt joins a failing silent quota turn stop [O-16]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			mgr := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: 10 * time.Millisecond}),
			)
			cleanupTestManager(t, mgr)

			var promptCalls, replayCalls atomic.Int32
			var failRebind atomic.Bool
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				n := promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 2)
				if n == 1 {
					go func() {
						defer close(ch)
						<-proc.done
					}()
					return ch, nil
				}
				if req.Message == "silent prompt joined by operator" {
					replayCalls.Add(1)
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				if failRebind.Load() {
					return nil, errors.New("rebind runtime failed")
				}
				acpSessionID := fmt.Sprintf("acp-o16-op-%d", sequence)
				if opts.ResumeSessionID != "" {
					acpSessionID = opts.ResumeSessionID
				}
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID), nil
			}

			sess, err := mgr.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "o16-operator-join-fail", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			var joinOnce sync.Once
			var joinErr error
			h.driver.cancelHook = func(*fakeProcess) error {
				joinOnce.Do(func() {
					_, joinErr = mgr.CancelPrompt(ctx, sess.ID)
				})
				return errors.New("agent refused cancel")
			}

			streamDone := make(chan struct{})
			go func() {
				defer close(streamDone)
				stream, pErr := mgr.Prompt(ctx, sess.ID, "silent prompt joined by operator")
				if pErr != nil {
					return
				}
				for range stream {
				}
			}()
			waitForCondition(t, "silent turn active for operator join", func() bool {
				return promptCalls.Load() == 1 && sess.CurrentTurnID() != ""
			})

			failRebind.Store(true)
			clock.Advance(3 * time.Minute)
			mgr.checkSilentQuotaTurn(ctx, sess, nil, clock.Now())
			<-streamDone
			waitForCondition(t, "session stops with user_canceled after operator join", func() bool {
				if _, live := mgr.Get(sess.ID); live {
					return false
				}
				info, stErr := mgr.StoredStatus(ctx, sess.ID)
				return stErr == nil && info != nil && info.State == StateStopped
			})
			if joinErr != nil {
				t.Fatalf("CancelPrompt() error = %v", joinErr)
			}
			info, stErr := mgr.StoredStatus(ctx, sess.ID)
			if stErr != nil || info == nil || info.StopReason != store.StopUserCanceled {
				t.Fatalf(
					"StoredStatus after operator-joined silent cancel = (%+v, %v), want StopUserCanceled",
					info,
					stErr,
				)
			}
			if waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); wErr != nil || len(waits) != 0 {
				t.Fatalf("pending waits after operator join = (%+v, %v), want 0", waits, wErr)
			}
			mgr.quotaGate.mu.Lock()
			_, registered := mgr.quotaGate.sessions[sess.ID]
			mgr.quotaGate.mu.Unlock()
			if registered {
				t.Fatal("session stayed registered in quotaGate after operator join")
			}

			failRebind.Store(false)
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			mgr.ProviderPoolChanged("claude")
			if err := mgr.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := replayCalls.Load(); got != 0 {
				t.Fatalf("replayCalls after operator join = %d, want 0", got)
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
			cleanupTestManager(t, h.manager)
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
			h.manager.quotaGateOnRefusal(key, "s-old", "turn-old")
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

			// Undispatched permit (activeTurn=false) ignores first-output and turn-finished callbacks from prior turns.
			h.manager.quotaGateOnFirstOutput("s-new")
			h.manager.quotaGateOnTurnFinished("s-new", false)
			h.manager.quotaGate.mu.Lock()
			sNewPermit := h.manager.quotaGate.permits["s-new"]
			sNewStillIntact := sNewPermit != nil && !sNewPermit.firstOutput && !sNewPermit.activeTurn
			h.manager.quotaGate.mu.Unlock()
			if !sNewStillIntact {
				t.Fatal("undispatched permit must ignore first-output and turn-finished callbacks")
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

			// Excluded automation_act synthetic entry must never be held by the non-wait quota gate.
			actMeta, err := json.Marshal(acp.PromptSyntheticMeta{
				Kind: acp.PromptSyntheticKindAutomationAct, Reason: "scheduled_job", WakeEventID: "act-ut022",
			})
			if err != nil {
				t.Fatal(err)
			}
			sessActGate, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "ut022-act", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sessActGate.ID) })
			actEntry := &store.SessionInputQueueEntry{
				ID: "in-act-1", SessionID: sessActGate.ID, OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{RunID: "act-1", Metadata: actMeta},
				EnqueuedAt:      now,
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true})
			if dec := h.manager.evaluateQuotaGateForEntry(sessActGate, actEntry); dec != quotaGateRun {
				t.Fatalf("automation_act entry on waiting pool = %v, want quotaGateRun", dec)
			}
			h.manager.quotaGate.mu.Lock()
			_, actRegistered := h.manager.quotaGate.sessions[sessActGate.ID]
			h.manager.quotaGate.mu.Unlock()
			if actRegistered {
				t.Fatal("excluded automation_act entry must not register in quotaGate")
			}
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})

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

	t.Run(
		"Should start queued follower once after Don't continue while never running canceled replay",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var canceledRuns, followerRuns atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				switch req.Message {
				case "canceled waiting prompt":
					canceledRuns.Add(1)
				case "queued follower after cancel":
					followerRuns.Add(1)
				}
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "cancel-starts-follower", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-cancel-replay", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-cancel-replay"),
				Text: "canceled waiting prompt", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-cancel-replay",
					UserTurnID: "t-cancel-replay", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}
			if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "in-cancel-follower", QueueCap: 32, SessionID: sess.ID,
				Text: "queued follower after cancel",
				Mode: store.SessionInputQueueModeQueue, HumanIngress: true, Now: now.Add(time.Second),
			}); err != nil {
				t.Fatalf("EnqueueSessionInput() error = %v", err)
			}

			res, err := h.manager.CancelQuotaWait(ctx, sess.ID)
			if err != nil || !res.Canceled || !res.CanceledReplay || res.CanceledCount != 1 {
				t.Fatalf("CancelQuotaWait() = (%+v, %v), want canceled replay count 1", res, err)
			}
			if got := countQuotaNotSentMarkers(t, h.manager, sess.ID, "", ""); got != 1 {
				t.Fatalf("Not sent markers before queued follower starts = %d, want 1", got)
			}
			waitForCondition(t, "queued follower runs once after Don't continue", func() bool {
				row, getErr := db.GetSessionInputQueueEntry(ctx, sess.ID, "in-cancel-follower")
				return getErr == nil && row.Status == store.SessionInputQueueStatusSent && !sess.IsPrompting()
			})
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := followerRuns.Load(); got != 1 {
				t.Fatalf("followerRuns = %d, want 1", got)
			}
			if got := canceledRuns.Load(); got != 0 {
				t.Fatalf("canceledRuns = %d, want 0", got)
			}
		},
	)

	t.Run(
		"Should continue release after later permit expiry and reset order on pool change or refusal (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 16)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			h.manager.registerQuotaGateWait("s1", key, now.Add(-3*time.Minute), time.Time{}, false, false, "in-1")
			h.manager.registerQuotaGateWait("s2", key, now.Add(-2*time.Minute), time.Time{}, false, false, "in-2")
			h.manager.registerQuotaGateWait("s3", key, now.Add(-1*time.Minute), time.Time{}, false, false, "in-3")

			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s1" {
				t.Fatalf("probe released = %q, want s1", got)
			}
			h.manager.quotaGateOnDispatched("s1", "in-1")
			h.manager.quotaGateOnFirstOutput("s1")
			if got := <-dispatched; got != "s2" {
				t.Fatalf("second released = %q, want s2", got)
			}

			// Later permit for s2 expires unused past spacing -> s3 releases now and s2 keeps its
			// registration to receive a permit after s3 once release spacing elapses.
			clock.Advance(3 * time.Second)
			h.manager.quotaGate.mu.Lock()
			s2Permit := h.manager.quotaGate.permits["s2"]
			s2Seq := s2Permit.expirySeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.expireUnusedQuotaPermit("s2", s2Permit, s2Seq)
			if got := <-dispatched; got != "s3" {
				t.Fatalf("release after later permit expiry = %q, want s3", got)
			}
			h.manager.quotaGate.mu.Lock()
			_, s2Registered := h.manager.quotaGate.sessions["s2"]
			pool := h.manager.quotaGate.pools[key]
			s2EntryPresent := pool != nil && pool.entries["s2"] != nil
			seqBeforeSpacing := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()
			if !s2Registered || !s2EntryPresent {
				t.Fatalf(
					"s2 lost registration after unused expiry: registered=%t entry=%t",
					s2Registered,
					s2EntryPresent,
				)
			}

			clock.Advance(time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqBeforeSpacing)
			select {
			case got := <-dispatched:
				t.Fatalf("s2 released before spacing elapsed: %q", got)
			default:
			}

			clock.Advance(time.Second)
			h.manager.quotaGate.mu.Lock()
			seqAtSpacing := h.manager.quotaGate.pools[key].timerSeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.onQuotaGatePoolTimer(key, seqAtSpacing)
			if got := <-dispatched; got != "s2" {
				t.Fatalf("expired session re-release after s3 = %q, want s2", got)
			}

			// Pool change resets expired deferral order back to oldest waitStartedAt.
			h.manager.unregisterQuotaGateSession("s2")
			h.manager.unregisterQuotaGateSession("s3")
			h.manager.registerQuotaGateWait("s-early", key, now.Add(-10*time.Minute), time.Time{}, false, false, "in-e")
			h.manager.registerQuotaGateWait("s-late", key, now.Add(-1*time.Minute), time.Time{}, false, false, "in-l")
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-early" {
				t.Fatalf("initial probe = %q, want s-early", got)
			}
			h.manager.quotaGate.mu.Lock()
			earlyPermit := h.manager.quotaGate.permits["s-early"]
			earlySeq := earlyPermit.expirySeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.expireUnusedQuotaPermit("s-early", earlyPermit, earlySeq)
			if got := <-dispatched; got != "s-late" {
				t.Fatalf("after s-early expiry = %q, want s-late", got)
			}

			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-early" {
				t.Fatalf("first released after pool change reset = %q, want s-early", got)
			}

			// New refusal also resets expired deferral order back to oldest waitStartedAt.
			h.manager.quotaGate.mu.Lock()
			earlyPermit2 := h.manager.quotaGate.permits["s-early"]
			earlySeq2 := earlyPermit2.expirySeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.expireUnusedQuotaPermit("s-early", earlyPermit2, earlySeq2)
			if got := <-dispatched; got != "s-late" {
				t.Fatalf("after second s-early expiry = %q, want s-late", got)
			}
			h.manager.quotaGateOnRefusal(key, "s-late", "turn-late")
			clock.Advance(providerLimitRepeatDelay)
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-early" {
				t.Fatalf("first released after refusal reset = %q, want s-early", got)
			}
		},
	)

	t.Run(
		"Should re-grant an expired single-session permit after release spacing rather than immediately (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			h.manager.registerQuotaGateWait(
				"s-only",
				key,
				now.Add(-5*time.Minute),
				time.Time{},
				false,
				false,
				"in-only",
			)
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-only" {
				t.Fatalf("initial single-session grant = %q, want s-only", got)
			}

			// Probe expiry on the only session must wait for release spacing, not loop immediately.
			h.manager.quotaGate.mu.Lock()
			p1 := h.manager.quotaGate.permits["s-only"]
			seq1 := p1.expirySeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.expireUnusedQuotaPermit("s-only", p1, seq1)
			select {
			case got := <-dispatched:
				t.Fatalf("single session re-granted immediately on expiry: %q", got)
			default:
			}
			h.manager.quotaGate.mu.Lock()
			pool := h.manager.quotaGate.pools[key]
			_, stillReg := h.manager.quotaGate.sessions["s-only"]
			timerArmed := pool != nil && pool.releaseTimer != nil
			tSeq1 := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()
			if !stillReg || !timerArmed {
				t.Fatalf("single-session state after expiry: registered=%t timerArmed=%t, want true/true",
					stillReg, timerArmed)
			}

			clock.Advance(time.Second)
			h.manager.onQuotaGatePoolTimer(key, tSeq1)
			select {
			case got := <-dispatched:
				t.Fatalf("single session re-granted before release spacing: %q", got)
			default:
			}

			clock.Advance(time.Second)
			h.manager.quotaGate.mu.Lock()
			tSeq2 := h.manager.quotaGate.pools[key].timerSeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.onQuotaGatePoolTimer(key, tSeq2)
			if got := <-dispatched; got != "s-only" {
				t.Fatalf("single session re-grant after spacing = %q, want s-only", got)
			}

			// Subsequent expiry when pool.releasing is false also waits for release spacing.
			clock.Advance(5 * time.Second)
			h.manager.quotaGate.mu.Lock()
			p2 := h.manager.quotaGate.permits["s-only"]
			seq2 := p2.expirySeq
			releasingBeforeSecondExpiry := h.manager.quotaGate.pools[key].releasing
			h.manager.quotaGate.mu.Unlock()
			if releasingBeforeSecondExpiry {
				t.Fatal("expected pool.releasing=false when no other waiting sessions remain")
			}
			h.manager.expireUnusedQuotaPermit("s-only", p2, seq2)
			select {
			case got := <-dispatched:
				t.Fatalf("single session re-granted immediately on non-probe expiry: %q", got)
			default:
			}
			clock.Advance(2 * time.Second)
			h.manager.quotaGate.mu.Lock()
			tSeq3 := h.manager.quotaGate.pools[key].timerSeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.onQuotaGatePoolTimer(key, tSeq3)
			if got := <-dispatched; got != "s-only" {
				t.Fatalf("single session re-grant after second expiry spacing = %q, want s-only", got)
			}
		},
	)

	t.Run(
		"Should enforce pool release spacing across unrelated ProviderPoolChanged callbacks",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			h.manager.registerQuotaGateWait("s1", key, now.Add(-3*time.Minute), time.Time{}, false, false, "in-1")
			h.manager.registerQuotaGateWait("s2", key, now.Add(-2*time.Minute), time.Time{}, false, false, "in-2")
			h.manager.registerQuotaGateWait("s3", key, now.Add(-1*time.Minute), time.Time{}, false, false, "in-3")

			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s1" {
				t.Fatalf("probe released = %q, want s1", got)
			}
			h.manager.quotaGateOnDispatched("s1", "in-1")
			h.manager.quotaGateOnFirstOutput("s1")
			if got := <-dispatched; got != "s2" {
				t.Fatalf("second released = %q, want s2", got)
			}

			// An unrelated provider change during the 2s interval must not grant s3 early.
			clock.Advance(500 * time.Millisecond)
			pools.Set("codex", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r-codex", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("")
			h.manager.ProviderPoolChanged("claude")
			select {
			case got := <-dispatched:
				t.Fatalf("unrelated pool change granted %q before 2s spacing", got)
			default:
			}

			clock.Advance(1499 * time.Millisecond)
			h.manager.ProviderPoolChanged("")
			select {
			case got := <-dispatched:
				t.Fatalf("pool change at 1999ms granted %q before 2s spacing", got)
			default:
			}

			// Once the 2s spacing elapses, the release timer grants s3.
			clock.Advance(time.Millisecond)
			h.manager.quotaGate.mu.Lock()
			tSeq := h.manager.quotaGate.pools[key].timerSeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.onQuotaGatePoolTimer(key, tSeq)
			if got := <-dispatched; got != "s3" {
				t.Fatalf("third released at 2s = %q, want s3", got)
			}
		},
	)

	t.Run(
		"Should reset reopen retry state only when the pool state changes in a relevant way",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second
			h.manager.quotaGate.repeatWait = func(int) time.Duration {
				return time.Minute
			}

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			h.manager.registerQuotaGateWait("s1", key, now.Add(-5*time.Minute), time.Time{}, false, true, "in-1")

			// First reopen failure sets failure count and backoff delay.
			ctx := testutil.Context(t)
			h.manager.handleQuotaReopenFailure(ctx, "s1", "resume", errors.New("sqlite busy"))
			wantNotBefore := now.Add(time.Minute)

			// Unrelated provider change or unchanged Claude callback must preserve delay and failure count.
			clock.Advance(10 * time.Second)
			pools.Set("codex", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r-codex", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("")
			h.manager.ProviderPoolChanged("claude")
			select {
			case got := <-dispatched:
				t.Fatalf("unchanged pool state granted %q while reopen delay active", got)
			default:
			}
			h.manager.quotaGate.mu.Lock()
			failuresAfterNoop := h.manager.quotaGate.reopenFailures["s1"]
			notBeforeAfterNoop := h.manager.quotaGate.pools[key].entries["s1"].reopenNotBefore
			h.manager.quotaGate.mu.Unlock()
			if failuresAfterNoop != 1 || !notBeforeAfterNoop.Equal(wantNotBefore) {
				t.Fatalf(
					"after unchanged callback: failures=%d notBefore=%s, want 1 and %s",
					failuresAfterNoop, notBeforeAfterNoop, wantNotBefore,
				)
			}

			// Reach pause limit; unchanged pool callbacks must keep pause intact.
			for range quotaGateMaxRefusals - 1 {
				h.manager.handleQuotaReopenFailure(ctx, "s1", "resume", errors.New("sqlite busy"))
			}
			h.manager.ProviderPoolChanged("")
			h.manager.ProviderPoolChanged("claude")
			select {
			case got := <-dispatched:
				t.Fatalf("unchanged pool state unpaused and granted %q", got)
			default:
			}
			h.manager.quotaGate.mu.Lock()
			pausedAfterNoop := h.manager.quotaGate.pools[key].entries["s1"].reopenPaused
			failuresAtPause := h.manager.quotaGate.reopenFailures["s1"]
			h.manager.quotaGate.mu.Unlock()
			if !pausedAfterNoop || failuresAtPause != quotaGateMaxRefusals {
				t.Fatalf(
					"after unchanged callback while paused: paused=%t failures=%d, want true and %d",
					pausedAfterNoop, failuresAtPause, quotaGateMaxRefusals,
				)
			}

			// A new client key keeps the saved route ID, and it clears pause, delay, and failures, and releases s1.
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", RuntimeRouteID: "r1:2", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s1" {
				t.Fatalf("release after relevant route transition = %q, want s1", got)
			}
			h.manager.quotaGate.mu.Lock()
			failuresAfterChange := h.manager.quotaGate.reopenFailures["s1"]
			entryAfterChange := h.manager.quotaGate.pools[key].entries["s1"]
			pausedAfterChange := entryAfterChange != nil && entryAfterChange.reopenPaused
			notBeforeAfterChange := time.Time{}
			if entryAfterChange != nil {
				notBeforeAfterChange = entryAfterChange.reopenNotBefore
			}
			h.manager.quotaGate.mu.Unlock()
			if failuresAfterChange != 0 || pausedAfterChange || !notBeforeAfterChange.IsZero() {
				t.Fatalf(
					"after relevant pool transition: failures=%d paused=%t notBefore=%s, want 0/false/zero",
					failuresAfterChange, pausedAfterChange, notBeforeAfterChange,
				)
			}
		},
	)

	t.Run(
		"Should recheck open pool after refusal delay when probe is refused on open snapshot without callback (A-19)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			s1, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "a19-probe", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, s1.ID) })

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			h.manager.registerQuotaGateWait(s1.ID, key, now.Add(-2*time.Minute), time.Time{}, false, false, "in-1")
			h.manager.registerQuotaGateWait("s2", key, now.Add(-1*time.Minute), time.Time{}, false, false, "in-2")

			openState := ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true}
			pools.Set("claude", "sonnet", openState)
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != s1.ID {
				t.Fatalf("probe released = %q, want %q", got, s1.ID)
			}
			h.manager.quotaGateOnDispatched(s1.ID, "in-1")

			// Probe hits a rate-limit refusal while the pool snapshot still reports open and no callback arrives.
			turnState := &promptTurnDispatchState{
				session: s1,
				turnID:  "turn-a19-open",
				quotaRefusal: &quotaRefusalPlan{
					routed: true,
					key:    key,
					pool:   openState,
					now:    clock.Now(),
				},
			}
			refusalEvent := acp.AgentEvent{
				Type: acp.EventTypeError, SessionID: s1.ID, TurnID: turnState.turnID, Error: "rate limited",
				ProviderError: &acp.ProviderErrorDiagnostic{
					Code: acp.ProviderErrorRateLimited, Provider: "claude",
				},
			}
			if settled := h.manager.settleProviderQuotaTurn(ctx, turnState, refusalEvent); settled {
				t.Fatal("settleProviderQuotaTurn() on open snapshot = true, want false")
			}

			// Registering another session with a later notBefore must not push back the refusal timer for s2.
			h.manager.quotaGate.mu.Lock()
			pool := h.manager.quotaGate.pools[key]
			if pool == nil || pool.releaseTimer == nil || !pool.timerAt.Equal(now.Add(providerLimitRepeatDelay)) {
				h.manager.quotaGate.mu.Unlock()
				t.Fatalf("refusal recheck timer = (pool=%v), want armed at %s", pool, now.Add(providerLimitRepeatDelay))
			}
			h.manager.registerQuotaGateWaitLocked(
				"s3-later", key, now, now.Add(5*time.Minute), false, false, "in-3",
			)
			h.manager.syncPoolTimerLocked(pool, now)
			timerAtAfterLater := pool.timerAt
			seqBeforeDelay := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()
			if !timerAtAfterLater.Equal(now.Add(providerLimitRepeatDelay)) {
				t.Fatalf("timerAt after later notBefore = %s, want %s",
					timerAtAfterLater, now.Add(providerLimitRepeatDelay))
			}

			// Before the refusal delay elapses, s2 must receive no permit (timer or unchanged callback).
			clock.Advance(providerLimitRepeatDelay - time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqBeforeDelay)
			h.manager.ProviderPoolChanged("")
			select {
			case got := <-dispatched:
				t.Fatalf("second session released before refusal delay: %q", got)
			default:
			}
			h.manager.quotaGate.mu.Lock()
			_, s2PermittedEarly := h.manager.quotaGate.permits["s2"]
			seqAtDelay := h.manager.quotaGate.pools[key].timerSeq
			h.manager.quotaGate.mu.Unlock()
			if s2PermittedEarly {
				t.Fatal("s2 must not hold a permit before refusal delay")
			}

			// Once the refusal delay elapses, the pool timer grants exactly one permit to s2.
			clock.Advance(time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqAtDelay)
			if got := <-dispatched; got != "s2" {
				t.Fatalf("release after refusal delay = %q, want s2", got)
			}
			select {
			case got := <-dispatched:
				t.Fatalf("unexpected extra dispatch after refusal delay: %q", got)
			default:
			}
		},
	)

	t.Run(
		"Should recheck an open pool after refusal delay when an exhausted plan leaves another session waiting (A-19)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			s1, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "a19-exhausted-probe", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, s1.ID) })

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			h.manager.registerQuotaGateWait(s1.ID, key, now.Add(-2*time.Minute), time.Time{}, false, false, "in-1")
			h.manager.registerQuotaGateWait("s2", key, now.Add(-1*time.Minute), time.Time{}, false, false, "in-2")

			openState := ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true}
			pools.Set("claude", "sonnet", openState)
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != s1.ID {
				t.Fatalf("probe released = %q, want %q", got, s1.ID)
			}
			h.manager.quotaGateOnDispatched(s1.ID, "in-1")

			// Plan captured a waiting snapshot and exhausted attempts, while live pool reopened with no new callback.
			turnState := &promptTurnDispatchState{
				session: s1,
				turnID:  "turn-a19-exhausted",
				quotaRefusal: &quotaRefusalPlan{
					routed:        true,
					key:           key,
					pool:          ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true},
					now:           clock.Now(),
					attempt:       quotaGateMaxRefusals,
					waitStartedAt: now.Add(-2 * time.Minute),
					mode:          store.SessionInputQuotaWaitModeReplay,
					exhausted:     true,
				},
			}
			refusalEvent := acp.AgentEvent{
				Type: acp.EventTypeError, SessionID: s1.ID, TurnID: turnState.turnID, Error: "rate limited",
				ProviderError: &acp.ProviderErrorDiagnostic{
					Code: acp.ProviderErrorRateLimited, Provider: "claude",
				},
			}
			if settled := h.manager.settleProviderQuotaTurn(ctx, turnState, refusalEvent); !settled ||
				!turnState.quotaWaitExhausted {
				t.Fatalf("settleProviderQuotaTurn(exhausted) = (settled=%t, exhausted=%t), want true/true",
					settled, turnState.quotaWaitExhausted)
			}

			h.manager.quotaGate.mu.Lock()
			pool := h.manager.quotaGate.pools[key]
			if pool == nil || pool.releaseTimer == nil || !pool.timerAt.Equal(now.Add(providerLimitRepeatDelay)) {
				h.manager.quotaGate.mu.Unlock()
				t.Fatalf("refusal timer after exhausted plan = (pool=%v), want armed at %s",
					pool, now.Add(providerLimitRepeatDelay))
			}
			seqBeforeDelay := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()

			// Before refusal delay, s2 must not receive a permit.
			clock.Advance(providerLimitRepeatDelay - time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqBeforeDelay)
			select {
			case got := <-dispatched:
				t.Fatalf("s2 released before refusal delay after exhausted plan: %q", got)
			default:
			}

			// After refusal delay, s2 receives exactly one permit and exhausted s1 stays out of the gate.
			clock.Advance(time.Second)
			h.manager.quotaGate.mu.Lock()
			seqAtDelay := h.manager.quotaGate.pools[key].timerSeq
			h.manager.quotaGate.mu.Unlock()
			h.manager.onQuotaGatePoolTimer(key, seqAtDelay)
			if got := <-dispatched; got != "s2" {
				t.Fatalf("release after exhausted plan delay = %q, want s2", got)
			}
			select {
			case got := <-dispatched:
				t.Fatalf("unexpected extra dispatch after exhausted plan: %q", got)
			default:
			}
		},
	)

	t.Run(
		"Should keep probe deadline when another session has earlier not_before (A-20)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			bNotBefore := now.Add(5 * time.Second)
			deadline := now.Add(30 * time.Second)
			h.manager.registerQuotaGateWait("s-probe", key, now.Add(-2*time.Minute), time.Time{}, false, false, "in-p")
			h.manager.registerQuotaGateWait("s-b", key, now.Add(-1*time.Minute), bNotBefore, false, false, "in-b")

			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-probe" {
				t.Fatalf("probe released = %q, want s-probe", got)
			}

			// Re-evaluating B with 5s left on not_before must not pull the timer ahead of the 30s probe deadline.
			waitB := &store.SessionInputQueueEntry{
				ID: "in-b", SessionID: "s-b",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-b",
					Provider: "claude", Model: "sonnet", RouteID: "r1",
					WaitStartedAt: now.Add(-1 * time.Minute), RefusedAt: now, NotBefore: &bNotBefore, Attempt: 1,
				},
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, waitB); dec != quotaGateHold {
				t.Fatalf("waitB during probe = %v, want quotaGateHold", dec)
			}

			h.manager.quotaGate.mu.Lock()
			pool := h.manager.quotaGate.pools[key]
			timerBefore := pool.timerAt
			seqBefore := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()
			if !timerBefore.Equal(deadline) {
				t.Fatalf("timerAt after B(5s) = %s, want probe deadline %s", timerBefore, deadline)
			}

			// At +5s, even if the timer callback runs early, probe must not settle and B must not start.
			clock.Advance(5 * time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqBefore)
			select {
			case got := <-dispatched:
				t.Fatalf("B started before probe deadline: %q", got)
			default:
			}
			h.manager.quotaGate.mu.Lock()
			settledEarly := pool.probeSettled
			timerReSync := pool.timerAt
			seqAtDeadline := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()
			if settledEarly || !timerReSync.Equal(deadline) {
				t.Fatalf("at +5s: probeSettled=%t timerAt=%s, want false and %s", settledEarly, timerReSync, deadline)
			}

			// At +30s (probe deadline), probe settles and B starts.
			clock.Advance(25 * time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqAtDeadline)
			if got := <-dispatched; got != "s-b" {
				t.Fatalf("release at probe deadline = %q, want s-b", got)
			}
		},
	)

	t.Run(
		"Should release ready session at probe deadline despite another session later not_before (A-20)",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			key := makeQuotaGateKey("r1", "claude", "sonnet")
			bNotBefore := now.Add(time.Minute)
			deadline := now.Add(30 * time.Second)
			h.manager.registerQuotaGateWait("s-probe", key, now.Add(-3*time.Minute), time.Time{}, false, false, "in-p")
			h.manager.registerQuotaGateWait("s-b", key, now.Add(-2*time.Minute), bNotBefore, false, false, "in-b")
			h.manager.registerQuotaGateWait("s-c", key, now.Add(-1*time.Minute), time.Time{}, false, false, "in-c")

			pools.Set("claude", "sonnet", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			if got := <-dispatched; got != "s-probe" {
				t.Fatalf("probe released = %q, want s-probe", got)
			}

			// Re-evaluating B with 1m left on not_before must not push the timer past the 30s probe deadline.
			waitB := &store.SessionInputQueueEntry{
				ID: "in-b", SessionID: "s-b",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "turn-b",
					Provider: "claude", Model: "sonnet", RouteID: "r1",
					WaitStartedAt: now.Add(-2 * time.Minute), RefusedAt: now, NotBefore: &bNotBefore, Attempt: 1,
				},
			}
			if dec := h.manager.evaluateQuotaGateForEntry(nil, waitB); dec != quotaGateHold {
				t.Fatalf("waitB during probe = %v, want quotaGateHold", dec)
			}

			h.manager.quotaGate.mu.Lock()
			pool := h.manager.quotaGate.pools[key]
			timerBefore := pool.timerAt
			seqAtDeadline := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()
			if !timerBefore.Equal(deadline) {
				t.Fatalf("timerAt after B(1m) = %s, want probe deadline %s", timerBefore, deadline)
			}

			// At +30s (probe deadline), ready C starts and B stays scheduled for +1m.
			clock.Advance(30 * time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqAtDeadline)
			if got := <-dispatched; got != "s-c" {
				t.Fatalf("release at probe deadline = %q, want s-c", got)
			}
			select {
			case got := <-dispatched:
				t.Fatalf("unexpected second dispatch before B not_before: %q", got)
			default:
			}
			h.manager.quotaGate.mu.Lock()
			timerForB := pool.timerAt
			seqForB := pool.timerSeq
			h.manager.quotaGate.mu.Unlock()
			if !timerForB.Equal(bNotBefore) {
				t.Fatalf("timerAt after C = %s, want B not_before %s", timerForB, bNotBefore)
			}

			clock.Advance(30 * time.Second)
			h.manager.onQuotaGatePoolTimer(key, seqForB)
			if got := <-dispatched; got != "s-b" {
				t.Fatalf("release at B not_before = %q, want s-b", got)
			}
		},
	)

	t.Run(
		"Should not hold wakes behind paused or keep-only entries and arm timer for eligible entries (A-25)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)
			h.manager.quotaGate.firstOutputTimeout = 30 * time.Second
			h.manager.quotaGate.staggerSpacing = 2 * time.Second
			h.manager.quotaGate.permitUnusedTTL = 60 * time.Second

			dispatched := make(chan string, 8)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			newLive := func(name string) *Session {
				s, err := h.manager.Create(ctx, new(CreateOpts{
					AgentName: "coder", Name: name, Workspace: h.workspaceID,
				}))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { reportSessionStop(t, h, s.ID) })
				return s
			}
			sessPaused := newLive("a25-paused")
			sessKeep := newLive("a25-keep")
			sessEligible := newLive("a25-eligible")
			sessLive := newLive("a25-live")

			newWake := func(sessionID, id string) *store.SessionInputQueueEntry {
				return &store.SessionInputQueueEntry{
					ID: id, SessionID: sessionID, OwnerKind: store.SessionInputOwnerSynthetic,
					SyntheticPrompt: &store.SessionInputSyntheticPrompt{RunID: "wake-" + id},
					EnqueuedAt:      now,
				}
			}

			// The wakes of a live session use its effective model, so the waits need the same key.
			_, key, routed := h.manager.nextTurnProviderPoolForSession(sessLive)
			if !routed {
				t.Fatal("the live session has no routed pool")
			}
			// 1. Paused A must not hold B, while A's own wake still holds and keeps A paused without a timer.
			h.manager.registerQuotaGateWait(sessPaused.ID, key, now.Add(-2*time.Minute), time.Time{}, false, true, "p1")
			for range quotaGateMaxRefusals {
				h.manager.handleQuotaReopenFailure(ctx, sessPaused.ID, "resume", errors.New("sqlite busy"))
			}
			if dec := h.manager.evaluateQuotaGateForEntry(sessLive, newWake(sessLive.ID, "w-b1")); dec != quotaGateRun {
				t.Fatalf("wake of B behind paused A = %v, want quotaGateRun", dec)
			}
			if dec := h.manager.evaluateQuotaGateForEntry(
				sessPaused, newWake(sessPaused.ID, "w-a1"),
			); dec != quotaGateHold {
				t.Fatalf("own wake of paused A = %v, want quotaGateHold", dec)
			}
			h.manager.quotaGate.mu.Lock()
			pausedPool := h.manager.quotaGate.pools[key]
			pausedStill, pausedTimer := false, false
			if pausedPool != nil {
				entry := pausedPool.entries[sessPaused.ID]
				pausedStill, pausedTimer = entry != nil && entry.reopenPaused, pausedPool.releaseTimer != nil
			}
			h.manager.quotaGate.mu.Unlock()
			if !pausedStill || pausedTimer {
				t.Fatalf("paused A after own wake: paused=%t timer=%t, want true and false", pausedStill, pausedTimer)
			}
			h.manager.unregisterQuotaGateSession(sessPaused.ID)

			// 2. Keep-only A must not hold B on an open pool.
			h.manager.registerQuotaGateWait(sessKeep.ID, key, now.Add(-2*time.Minute), time.Time{}, true, false, "k1")
			if dec := h.manager.evaluateQuotaGateForEntry(sessLive, newWake(sessLive.ID, "w-b2")); dec != quotaGateRun {
				t.Fatalf("wake of B behind keep-only A = %v, want quotaGateRun", dec)
			}
			h.manager.unregisterQuotaGateSession(sessKeep.ID)

			// 3. Eligible A in an idle open pool holds B, arms the timer, and releases A then B.
			h.manager.registerQuotaGateWait(
				sessEligible.ID, key, now.Add(-1*time.Minute), time.Time{}, false, false, "e1",
			)
			if dec := h.manager.evaluateQuotaGateForEntry(
				sessLive,
				newWake(sessLive.ID, "w-b3"),
			); dec != quotaGateHold {
				t.Fatalf("wake of B behind eligible A = %v, want quotaGateHold", dec)
			}
			select {
			case got := <-dispatched:
				if got != sessEligible.ID {
					t.Fatalf("first permit from idle open pool = %q, want %q", got, sessEligible.ID)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for idle open pool timer to release eligible A")
			}
			h.manager.quotaGateOnDispatched(sessEligible.ID, "e1")
			h.manager.quotaGateOnFirstOutput(sessEligible.ID)
			select {
			case got := <-dispatched:
				if got != sessLive.ID {
					t.Fatalf("second permit after probe first output = %q, want %q", got, sessLive.ID)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for held B to receive permit")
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

	t.Run("Should report a stored wait as present work without an attention source (UT-024)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(now)
		reopens := now.Add(41 * time.Minute)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		h, db := newQuotaTestHarness(t, clock, pools, newBoundTestProxyRouter("claude", "r1"))
		sess, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Name: "ut024-inspect", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		if _, _, err := db.EnqueueQuotaWaitInput(testutil.Context(t), store.SessionInputQueueInsert{
			ID: "in-ut024", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("turn-ut024"),
			Text: "review the notes", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
			QuotaWait: &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "turn-ut024",
				Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
			},
			Now: now,
		}); err != nil {
			t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
		}

		// The wait must stay valid work long after its start, not only at the refusal.
		inspectedAt := clock.Advance(30 * time.Minute)
		state := h.manager.workSignals.Inspect(testutil.Context(t), sess.ID, inspectedAt)
		wait := QuotaWaitFromSupervision(state)
		if wait == nil || wait.State != QuotaWaitStateWaiting || !wait.MessageWaiting {
			t.Fatalf("inspected quota wait = %+v, want waiting with the operator message", wait)
		}
		for _, source := range state.Sources {
			if source.Kind == WorkSignalProviderQuota && source.State != "present" {
				t.Fatalf("provider_quota source = %+v, want present", source)
			}
		}
	})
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
				ID: "in-order-2", QueueCap: 32, SessionID: sess.ID, Mode: store.SessionInputQueueModeQueue,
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

			rateLimitEvent := acp.AgentEvent{
				Type:          acp.EventTypeError,
				Error:         "rate limited",
				Failure:       &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"},
				ProviderError: &acp.ProviderErrorDiagnostic{Code: acp.ProviderErrorRateLimited},
				Timestamp:     now,
			}

			var prevWait *store.SessionInputQuotaWait
			wantDelays := []time.Duration{0, time.Minute, 2 * time.Minute, 4 * time.Minute}
			for i := 1; i <= 4; i++ {
				ts := newPromptTurnDispatchState(sess, fmt.Sprintf("turn-a-%d", i), TurnSourceUser, "work")
				ts.quotaWait = prevWait
				ev := rateLimitEvent
				ev.TurnID = ts.turnID
				if !h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, ts, &ev) ||
					!ev.ProviderError.QuotaWait {
					t.Fatalf("attempt %d observe did not persist wait row and mark quota_wait", i)
				}
				if ok := h.manager.settleProviderQuotaTurn(testutil.Context(t), ts, ev); !ok {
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
				if _, cancelErr := h.manager.inputQueue.CancelQuotaWaits(
					testutil.Context(t), sess.ID, "",
				); cancelErr != nil {
					t.Fatalf("CancelQuotaWaits(%d) error = %v", i, cancelErr)
				}
			}

			// 5th consecutive refusal in replay mode: persists replay row with attempt=5, sets quota_wait=true,
			// suppresses provider_failure, keeps row with attempts_ended, clears Waiting badge, and exits quotaGate.
			ts5 := newPromptTurnDispatchState(sess, "turn-a-5", TurnSourceUser, "work")
			ts5.quotaWait = prevWait
			ev5 := rateLimitEvent
			ev5.TurnID = ts5.turnID
			if err := h.manager.observeRecordAndNotifyPromptEvent(
				testutil.Context(t), sess, ts5, &promptPumpLoopState{}, ev5, false,
			); err != nil {
				t.Fatalf("observeRecordAndNotifyPromptEvent(5th replay) error = %v", err)
			}
			if ok := h.manager.settleProviderQuotaTurn(testutil.Context(t), ts5, ev5); !ok {
				t.Fatal("5th refusal should be handled as quota exhaustion")
			}
			if !ts5.quotaWaitExhausted || ts5.quotaWaitEntered {
				t.Fatalf(
					"5th refusal state: exhausted=%t entered=%t, want true/false",
					ts5.quotaWaitExhausted,
					ts5.quotaWaitEntered,
				)
			}
			storedReplay5 := readStoredEvents(t, sess)
			if errEv, ok := quotaStoredErrorEvent(storedReplay5, ts5.turnID); !ok ||
				errEv.ProviderError == nil || !errEv.ProviderError.QuotaWait {
				t.Fatalf("5th replay error event must set provider_error.quota_wait=true: ok=%t ev=%+v", ok, errEv)
			}
			if quotaStoredMarkerMatches(storedReplay5, ts5.turnID, transcript.MarkerProviderFailure, "") {
				t.Fatal("5th replay refusal with kept row must suppress provider_failure marker")
			}
			if !quotaStoredMarkerMatches(
				storedReplay5,
				ts5.turnID,
				transcript.MarkerProviderQuotaWait,
				"attempt_limit",
			) {
				t.Fatal("5th replay refusal must emit attempt_limit marker")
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

			// 5th refusal in continue mode keeps no row, omits provider_error.quota_wait, keeps provider_failure,
			// emits attempt_limit marker, and clears QuotaWaitForSession.
			if _, cancelErr := h.manager.inputQueue.CancelQuotaWaits(
				testutil.Context(t), sess.ID, "",
			); cancelErr != nil {
				t.Fatalf("CancelQuotaWaits(before continue 5) error = %v", cancelErr)
			}
			ts5Cont := newPromptTurnDispatchState(sess, "turn-a-5-cont", TurnSourceUser, "work")
			ts5Cont.quotaWait = prevWait
			ts5Cont.recovery = &promptRecoveryState{workObserved: true}
			ev5Cont := rateLimitEvent
			ev5Cont.TurnID = ts5Cont.turnID
			if err := h.manager.observeRecordAndNotifyPromptEvent(
				testutil.Context(t), sess, ts5Cont, &promptPumpLoopState{}, ev5Cont, false,
			); err != nil {
				t.Fatalf("observeRecordAndNotifyPromptEvent(5th continue) error = %v", err)
			}
			if ok := h.manager.settleProviderQuotaTurn(testutil.Context(t), ts5Cont, ev5Cont); !ok ||
				!ts5Cont.quotaWaitExhausted {
				t.Fatalf("5th continue refusal should exhaust: ok=%t exhausted=%t", ok, ts5Cont.quotaWaitExhausted)
			}
			storedCont5 := readStoredEvents(t, sess)
			if errEv, ok := quotaStoredErrorEvent(storedCont5, ts5Cont.turnID); !ok ||
				errEv.ProviderError == nil || errEv.ProviderError.QuotaWait {
				t.Fatalf("5th continue error event must omit provider_error.quota_wait: ok=%t ev=%+v", ok, errEv)
			}
			if !quotaStoredMarkerMatches(storedCont5, ts5Cont.turnID, transcript.MarkerProviderFailure, "") {
				t.Fatal("5th continue refusal must keep provider_failure marker")
			}
			if !quotaStoredMarkerMatches(
				storedCont5,
				ts5Cont.turnID,
				transcript.MarkerProviderQuotaWait,
				"attempt_limit",
			) {
				t.Fatal("5th continue refusal must emit attempt_limit marker")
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

			// Coalesced text is progress: it marks work on the active turn, signals first output, and resets the counter.
			tsReset := newPromptTurnDispatchState(sess, "turn-a-reset", TurnSourceUser, "work")
			h.manager.quotaWaitTrack.beginTurn(sess, tsReset)
			h.manager.quotaGate.mu.Lock()
			if h.manager.quotaGate.permits == nil {
				h.manager.quotaGate.permits = make(map[string]*quotaGatePermit)
			}
			h.manager.quotaGate.permits[sess.ID] = &quotaGatePermit{
				sessionID: sess.ID,
				key:       makeQuotaGateKey("r1", "claude", ""),
				// The replay of this turn already took the permit.
				dispatched: true, activeTurn: true,
			}
			h.manager.quotaGate.mu.Unlock()
			failure, errorText, stopPump := h.manager.handlePromptPumpChunkBatch(
				testutil.Context(t), testutil.Context(t), sess, tsReset, make(chan acp.AgentEvent, 2),
				&promptPumpLoopState{}, []acp.AgentEvent{
					{Type: acp.EventTypeAgentMessage, TurnID: tsReset.turnID, Text: "first ", Timestamp: now},
					{Type: acp.EventTypeAgentMessage, TurnID: tsReset.turnID, Text: "output", Timestamp: now},
				}, &promptPumpFatal{},
			)
			if failure != nil || errorText != "" || stopPump {
				t.Fatalf("handlePromptPumpChunkBatch() = (%v, %q, %t), want delivered", failure, errorText, stopPump)
			}
			if active, ok := h.manager.quotaWaitTrack.activeTurn(sess.ID); !ok || !active.workObserved {
				t.Fatalf("active turn after coalesced text = (%+v, %t), want observed work", active, ok)
			}
			h.manager.quotaGate.mu.Lock()
			resetPermit := h.manager.quotaGate.permits[sess.ID]
			resetFirstOutput := resetPermit != nil && resetPermit.firstOutput
			delete(h.manager.quotaGate.permits, sess.ID)
			h.manager.quotaGate.mu.Unlock()
			if !resetFirstOutput {
				t.Fatal("coalesced agent message batch must mark permit.firstOutput")
			}
			h.manager.quotaWaitTrack.endTurn(sess.ID, tsReset.turnID)
			resetAt := now.Add(time.Hour)
			attempt, waitStart := h.manager.peekQuotaAttempt(sess.ID, tsReset, resetAt)
			if attempt != 1 || !waitStart.Equal(resetAt) {
				t.Fatalf("peekQuotaAttempt after progress = (%d, %v), want (1, %v)", attempt, waitStart, resetAt)
			}

			// Completed turn removes any pending quota wait row for the session.
			tsOk := newPromptTurnDispatchState(sess, "turn-done-ok", TurnSourceUser, "work")
			evOk := rateLimitEvent
			evOk.TurnID = tsOk.turnID
			if !h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, tsOk, &evOk) ||
				!h.manager.settleProviderQuotaTurn(testutil.Context(t), tsOk, evOk) {
				t.Fatal("failed to seed pending wait row")
			}
			h.manager.onQuotaTurnSucceeded(testutil.Context(t), tsOk)
			if rowsAfter, qErr := h.manager.inputQueue.PendingQuotaWaits(
				testutil.Context(t), sess.ID,
			); qErr != nil || len(rowsAfter) != 0 {
				t.Fatalf("pending rows after completed turn = (%+v, %v), want 0", rowsAfter, qErr)
			}

			// Silent-cancel turn that completes with a result clears wait row, gate registration, and silent flag.
			tsSilentDone := newPromptTurnDispatchState(sess, "turn-silent-done", TurnSourceUser, "work")
			evSilentSeed := rateLimitEvent
			evSilentSeed.TurnID = tsSilentDone.turnID
			if !h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, tsSilentDone, &evSilentSeed) ||
				!h.manager.settleProviderQuotaTurn(testutil.Context(t), tsSilentDone, evSilentSeed) {
				t.Fatal("failed to seed silent-cancel wait row")
			}
			tsSilentDone.quotaWaitEntered = false
			tsSilentDone.quotaProgressObserved = true
			h.manager.quotaWaitTrack.markSilentCancel(sess.ID, tsSilentDone.turnID)
			doneOK := acp.AgentEvent{
				Type:             acp.EventTypeDone,
				SessionID:        sess.ID,
				TurnID:           tsSilentDone.turnID,
				PromptStopReason: acp.PromptStopReasonEndTurn,
				StopReason:       string(acp.PromptStopReasonEndTurn),
			}
			if h.manager.settleProviderQuotaTurn(testutil.Context(t), tsSilentDone, doneOK) {
				t.Fatal("completed silent-cancel turn must not enter quota wait")
			}
			if tsSilentDone.quotaWaitEntered || h.manager.quotaWaitTrack.isSilentCancel(sess.ID, tsSilentDone.turnID) {
				t.Fatal("completed silent-cancel turn must clear silentCancel and leave quotaWaitEntered false")
			}
			if rowsAfter, qErr := h.manager.inputQueue.PendingQuotaWaits(
				testutil.Context(t), sess.ID,
			); qErr != nil || len(rowsAfter) != 0 {
				t.Fatalf("pending rows after completed silent-cancel turn = (%+v, %v), want 0", rowsAfter, qErr)
			}
			h.manager.quotaGate.mu.Lock()
			_, stillRegistered := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if stillRegistered {
				t.Fatal("completed silent-cancel turn must unregister session from quotaGate")
			}

			// Silent-cancel turn without a result keeps its wait row, also when the agent reports completion.
			for index, reason := range []acp.PromptStopReason{
				acp.PromptStopReasonCancelled, acp.PromptStopReasonEndTurn,
			} {
				tsSilentCancel := newPromptTurnDispatchState(
					sess, fmt.Sprintf("turn-silent-canceled-%d", index), TurnSourceUser, "work",
				)
				evSeed := rateLimitEvent
				evSeed.TurnID = tsSilentCancel.turnID
				if !h.manager.observeQuotaTurnEvent(testutil.Context(t), sess, tsSilentCancel, &evSeed) ||
					!h.manager.settleProviderQuotaTurn(testutil.Context(t), tsSilentCancel, evSeed) {
					t.Fatalf("failed to seed the silent-cancel wait row for %q", reason)
				}
				tsSilentCancel.quotaWaitEntered = false
				h.manager.quotaWaitTrack.markSilentCancel(sess.ID, tsSilentCancel.turnID)
				done := acp.AgentEvent{
					Type:             acp.EventTypeDone,
					SessionID:        sess.ID,
					TurnID:           tsSilentCancel.turnID,
					PromptStopReason: reason,
					StopReason:       string(reason),
				}
				if !h.manager.settleProviderQuotaTurn(testutil.Context(t), tsSilentCancel, done) ||
					!tsSilentCancel.quotaWaitEntered {
					t.Fatalf("silent-cancel turn without a result (%q) must enter quota wait", reason)
				}
				rowsAfter, qErr := h.manager.inputQueue.PendingQuotaWaits(testutil.Context(t), sess.ID)
				if qErr != nil || len(rowsAfter) != 1 {
					t.Fatalf("pending rows after silent-cancel turn (%q) = (%+v, %v), want 1", reason, rowsAfter, qErr)
				}
				if _, qErr = h.manager.inputQueue.CancelQuotaWaits(testutil.Context(t), sess.ID, ""); qErr != nil {
					t.Fatalf("CancelQuotaWaits(%q) error = %v", reason, qErr)
				}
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
			// The parent stop returns before the background stop of its children.
			waitForCondition(t, "quota-waiting child stopped with its parent", func() bool {
				rt.mu.Lock()
				defer rt.mu.Unlock()
				return slices.Contains(rt.stopped, childID)
			})
		},
	)

	t.Run("Should settle a finished child only after its quota wait is readable [A-08]", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, _, rt := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			childID := *row.ChildSessionID
			readErr := errors.New("database is locked")
			setWait := func(err error) {
				rt.mu.Lock()
				defer rt.mu.Unlock()
				snap := rt.snapshots[childID]
				snap.Active, snap.quotaWaitErr = false, err
				rt.snapshots[childID] = snap
				rt.results[childID] = "the final answer"
			}

			setWait(readErr)
			if err := s.OnChildSettled(t.Context(), childID); !errors.Is(err, readErr) {
				t.Fatalf("OnChildSettled() error = %v, want %v", err, readErr)
			}
			// The first retry fails too, so the second one runs after the doubled delay.
			time.Sleep(s.recoveryRetryDelay)
			synctest.Wait()
			open, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || store.IsSubagentStatusTerminal(open.Status) {
				t.Fatalf("subagent with an unreadable quota wait = (%+v, %v), want it open", open, err)
			}

			setWait(nil)
			time.Sleep(2 * s.recoveryRetryDelay)
			synctest.Wait()
			settled, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || settled.Status != store.SubagentStatusCompleted ||
				settled.Result == nil || *settled.Result != "the final answer" {
				t.Fatalf("subagent after the retry = (%+v, %v), want its final answer", settled, err)
			}
		})
	})

	t.Run("Should settle a stopped child after Don't continue only without a queued message", func(t *testing.T) {
		t.Parallel()
		s, _, rt := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		childID := *row.ChildSessionID
		setChild := func(change func(*subagentSnapshot)) {
			rt.mu.Lock()
			defer rt.mu.Unlock()
			snap := rt.snapshots[childID]
			info := *snap.Info
			snap.Info = &info
			change(&snap)
			rt.snapshots[childID] = snap
		}
		requireStatus := func(label, want string) {
			t.Helper()
			got, err := s.Get(testutil.Context(t), "ws", row.ID)
			if err != nil || got.Status != want {
				t.Fatalf("subagent %s = (%+v, %v), want status %q", label, got, err, want)
			}
		}

		setChild(func(snap *subagentSnapshot) { snap.Active, snap.WaitingForQuota = false, true })
		if err := s.OnChildSettled(testutil.Context(t), childID); err != nil {
			t.Fatalf("OnChildSettled() error = %v", err)
		}
		requireStatus("during the wait", store.SubagentStatusWaiting)

		setChild(func(snap *subagentSnapshot) {
			snap.WaitingForQuota, snap.Queued = false, 1
			snap.Info.State, snap.Info.StopReason = StateStopped, store.StopShutdown
		})
		if err := s.onQuotaWaitCanceled(testutil.Context(t), childID); err != nil {
			t.Fatalf("onQuotaWaitCanceled(queued message) error = %v", err)
		}
		requireStatus("with a queued message", store.SubagentStatusRunning)

		setChild(func(snap *subagentSnapshot) { snap.Queued = 0 })
		// A daemon stop alone does not settle the child, because the next start opens it again.
		if err := s.OnChildSettled(testutil.Context(t), childID); err != nil {
			t.Fatalf("OnChildSettled(daemon stop) error = %v", err)
		}
		requireStatus("after a daemon stop", store.SubagentStatusRunning)
		if err := s.onQuotaWaitCanceled(testutil.Context(t), childID); err != nil {
			t.Fatalf("onQuotaWaitCanceled() error = %v", err)
		}
		requireStatus("after Don't continue", store.SubagentStatusInterrupted)
	})

	t.Run("Should settle a stopped child after Don't continue when the first read fails", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, _, rt := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			childID := *row.ChildSessionID
			readErr := errors.New("database is locked")
			setReadErr := func(err error) {
				rt.mu.Lock()
				defer rt.mu.Unlock()
				snap := rt.snapshots[childID]
				info := *snap.Info
				info.State, info.StopReason = StateStopped, store.StopShutdown
				snap.Info, snap.Active, snap.quotaWaitErr = &info, false, err
				rt.snapshots[childID] = snap
			}

			setReadErr(readErr)
			if err := s.onQuotaWaitCanceled(t.Context(), childID); !errors.Is(err, readErr) {
				t.Fatalf("onQuotaWaitCanceled() error = %v, want %v", err, readErr)
			}
			setReadErr(nil)
			time.Sleep(s.recoveryRetryDelay)
			synctest.Wait()
			settled, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || settled.Status != store.SubagentStatusInterrupted {
				t.Fatalf("subagent after the retry = (%+v, %v), want interrupted", settled, err)
			}
		})
	})

	for _, tc := range []struct {
		name       string
		stopped    bool
		settlement bool
		status     string
	}{
		{
			name:    "Should cancel the delegate of a stopped turn when an ordinary settlement runs before the retry",
			stopped: true, settlement: true, status: store.SubagentStatusCanceled,
		},
		{
			name:    "Should cancel the delegate of a stopped turn when the first read after Don't continue fails",
			stopped: true, status: store.SubagentStatusCanceled,
		},
		{
			name:   "Should keep the answer of a message that ran before the retry after Don't continue",
			status: store.SubagentStatusCompleted,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, _, rt := newSubagentTestService(t)
				row := requireSubagent(t, s, subagentTestRequest())
				childID := *row.ChildSessionID
				readErr := errors.New("database is locked")
				setChild := func(text string, stopped bool, err error) {
					rt.mu.Lock()
					defer rt.mu.Unlock()
					snap := rt.snapshots[childID]
					snap.Active, snap.quotaWaitErr = false, err
					rt.snapshots[childID] = snap
					rt.results[childID] = text
					rt.quotaStopped = map[string]bool{childID: stopped}
				}

				setChild("partial findings", true, readErr)
				if err := s.onQuotaWaitCanceled(t.Context(), childID); !errors.Is(err, readErr) {
					t.Fatalf("onQuotaWaitCanceled() error = %v, want %v", err, readErr)
				}
				text := "partial findings"
				if !tc.stopped {
					text = "answer of the next message"
				}
				setChild(text, tc.stopped, nil)
				if tc.settlement {
					if err := s.OnChildSettled(t.Context(), childID); err != nil {
						t.Fatalf("OnChildSettled() error = %v", err)
					}
				}
				time.Sleep(s.recoveryRetryDelay)
				synctest.Wait()
				settled, err := s.Get(t.Context(), "ws", row.ID)
				if err != nil || settled.Status != tc.status || settled.Result == nil || *settled.Result != text {
					t.Fatalf("subagent after the retry = (%+v, %v), want %s with %q", settled, err, tc.status, text)
				}
			})
		})
	}

	t.Run("Should keep a stopped child with a queued message open when two settlements could not read its wait",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, _, rt := newSubagentTestService(t)
				row := requireSubagent(t, s, subagentTestRequest())
				childID := *row.ChildSessionID
				readErr := errors.New("database is locked")
				setReadErr := func(err error) {
					rt.mu.Lock()
					defer rt.mu.Unlock()
					snap := rt.snapshots[childID]
					info := *snap.Info
					info.State, info.StopReason = StateStopped, store.StopAgentCrashed
					snap.Info, snap.Active, snap.Queued, snap.quotaWaitErr = &info, false, 1, err
					rt.snapshots[childID] = snap
				}

				setReadErr(readErr)
				if err := s.OnChildSettled(t.Context(), childID); !errors.Is(err, readErr) {
					t.Fatalf("OnChildSettled() error = %v, want %v", err, readErr)
				}
				if err := s.onQuotaWaitCanceled(t.Context(), childID); !errors.Is(err, readErr) {
					t.Fatalf("onQuotaWaitCanceled() error = %v, want %v", err, readErr)
				}
				setReadErr(nil)
				time.Sleep(s.recoveryRetryDelay)
				synctest.Wait()
				open, err := s.Get(t.Context(), "ws", row.ID)
				if err != nil || store.IsSubagentStatusTerminal(open.Status) {
					t.Fatalf("subagent with a queued message = (%+v, %v), want it open", open, err)
				}
			})
		})

	t.Run("Should fail a child at the attempt limit when a daemon start recovers its delegate", func(t *testing.T) {
		t.Parallel()
		s, db, rt := newSubagentTestService(t)
		row := requireSubagent(t, s, subagentTestRequest())
		childID := *row.ChildSessionID
		rt.mu.Lock()
		snap := rt.snapshots[childID]
		info := *snap.Info
		info.State, info.StopReason = StateStopped, store.StopShutdown
		snap.Info, snap.Active = &info, false
		rt.snapshots[childID] = snap
		rt.results[childID] = "partial findings"
		rt.turnErrors = map[string]string{childID: quotaAttemptLimitError}
		rt.attemptLimits = map[string]bool{childID: true}
		rt.mu.Unlock()

		stored, err := db.GetSubagent(t.Context(), "ws", row.ID)
		if err != nil {
			t.Fatalf("GetSubagent() error = %v", err)
		}
		if err := s.recoverChild(t.Context(), &stored); err != nil {
			t.Fatalf("recoverChild() error = %v", err)
		}
		settled, err := s.Get(t.Context(), "ws", row.ID)
		if err != nil || settled.Status != store.SubagentStatusFailed ||
			settled.Error == nil || *settled.Error != quotaAttemptLimitError ||
			settled.Result == nil || *settled.Result != "partial findings" {
			t.Fatalf("recovered subagent = (%+v, %v), want failed with the partial text", settled, err)
		}
		rt.mu.Lock()
		resumed := rt.snapshots[childID].Active
		rt.mu.Unlock()
		if resumed {
			t.Fatal("recovery resumed a child whose automatic resume stopped at the attempt limit")
		}
	})

	t.Run("Should recover a stopped child only after its quota wait is readable [A-08]", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, db, rt := newSubagentTestService(t)
			row := requireSubagent(t, s, subagentTestRequest())
			childID := *row.ChildSessionID
			readErr := errors.New("database is locked")
			rt.mu.Lock()
			snap := rt.snapshots[childID]
			info := *snap.Info
			info.State, info.StopReason = StateStopped, store.StopShutdown
			snap.Info, snap.Active, snap.quotaWaitErr = &info, false, readErr
			rt.snapshots[childID] = snap
			rt.errorResume = ErrRestartContinuationSkipped
			rt.mu.Unlock()

			stored, err := db.GetSubagent(t.Context(), "ws", row.ID)
			if err != nil {
				t.Fatalf("GetSubagent() error = %v", err)
			}
			if err := s.recoverChild(t.Context(), &stored); !errors.Is(err, readErr) {
				t.Fatalf("recoverChild() error = %v, want %v", err, readErr)
			}
			open, err := s.Get(t.Context(), "ws", row.ID)
			if err != nil || store.IsSubagentStatusTerminal(open.Status) {
				t.Fatalf("subagent with an unreadable quota wait = (%+v, %v), want it open", open, err)
			}

			rt.mu.Lock()
			snap = rt.snapshots[childID]
			snap.quotaWaitErr = nil
			rt.snapshots[childID] = snap
			rt.errorResume = nil
			rt.mu.Unlock()
			time.Sleep(s.recoveryRetryDelay)
			synctest.Wait()
			rt.mu.Lock()
			resumed := rt.snapshots[childID].Active
			rt.mu.Unlock()
			if !resumed {
				t.Fatal("stopped child was not recovered after its quota wait became readable")
			}
		})
	})

	t.Run("Should report an unreadable quota wait in the snapshot of a child [A-08]", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		clock := newTestQuotaClock(time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC))
		h, db := newQuotaTestHarness(t, clock, newMutableTestProviderPools(), nil)
		readErr := errors.New("database is locked")
		var unreadable atomic.Bool
		manager := newManagerWithHarness(t, h,
			WithSessionCatalog(db),
			WithSessionInputQueueStore(&failingQuotaWaitInputStore{GlobalDB: db, pendingWaitsHook: func(string) error {
				if unreadable.Load() {
					return readErr
				}
				return nil
			}}),
			WithNow(clock.Now),
		)
		cleanupTestManager(t, manager)
		sess, err := manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "unreadable-wait-snapshot", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Stop(testutil.Context(t), sess.ID); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})
		unreadable.Store(true)
		snap, err := managerSubagentRuntime{manager}.Snapshot(ctx, sess.ID)
		unreadable.Store(false)
		if err != nil {
			t.Fatalf("Snapshot() error = %v", err)
		}
		if !errors.Is(snap.quotaWaitErr, readErr) || snap.WaitingForQuota {
			t.Fatalf("snapshot = %+v, want the quota read error and no proven wait", snap)
		}
	})
}

type failingQuotaWaitInputStore struct {
	*globaldb.GlobalDB
	enqueueErr             error
	enqueueBeforeHook      func(ctx context.Context, req store.SessionInputQueueInsert) error
	enqueueAfterHook       func(ctx context.Context, entry store.SessionInputQueueEntry, created bool)
	hasSourceTurnErr       error
	hasSourceTurnHook      func(ctx context.Context, sessionID, sourceTurnID string) error
	pendingWaitsErr        error
	allPendingWaitsErr     error
	allPendingWaitsHook    func() error
	pendingWaitsHook       func(sessionID string) error
	listPendingHook        func(sessionID string) error
	releaseHook            func(sessionID, entryID string) error
	cancelSourceTurnHook   func(sourceTurnID string) error
	listStoppedHook        func() error
	cancelLifecycleHook    func(sessionID string) error
	cancelPendingWaitsHook func(sessionID, mode string) error
	cancelPendingWaitsErr  error
	cancelLifecycleErr     error
}

type quotaLockedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *quotaLockedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *quotaLockedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (s *failingQuotaWaitInputStore) CancelPendingQuotaWaitInputs(
	ctx context.Context,
	sessionID string,
	mode string,
	now time.Time,
) ([]store.SessionInputQueueEntry, error) {
	if s.cancelPendingWaitsHook != nil {
		if err := s.cancelPendingWaitsHook(sessionID, mode); err != nil {
			return nil, err
		}
	}
	if s.cancelPendingWaitsErr != nil {
		return nil, s.cancelPendingWaitsErr
	}
	return s.GlobalDB.CancelPendingQuotaWaitInputs(ctx, sessionID, mode, now)
}

func (s *failingQuotaWaitInputStore) CancelQuotaWaitBySourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
	now time.Time,
) (bool, error) {
	if s.cancelSourceTurnHook != nil {
		if err := s.cancelSourceTurnHook(sourceTurnID); err != nil {
			return false, err
		}
	}
	return s.GlobalDB.CancelQuotaWaitBySourceTurn(ctx, sessionID, sourceTurnID, now)
}

func (s *failingQuotaWaitInputStore) ListStoppedQuotaWaitSessionIDs(ctx context.Context) ([]string, error) {
	if s.listStoppedHook != nil {
		if err := s.listStoppedHook(); err != nil {
			return nil, err
		}
	}
	return s.GlobalDB.ListStoppedQuotaWaitSessionIDs(ctx)
}

func (s *failingQuotaWaitInputStore) CancelLifecycleQuotaWaitInputs(
	ctx context.Context,
	sessionID string,
	now time.Time,
) ([]store.SessionInputQueueEntry, error) {
	if s.cancelLifecycleHook != nil {
		if err := s.cancelLifecycleHook(sessionID); err != nil {
			return nil, err
		}
	}
	if s.cancelLifecycleErr != nil {
		return nil, s.cancelLifecycleErr
	}
	return s.GlobalDB.CancelLifecycleQuotaWaitInputs(ctx, sessionID, now)
}

func (s *failingQuotaWaitInputStore) EnqueueQuotaWaitInput(
	ctx context.Context,
	req store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	if s.enqueueBeforeHook != nil {
		if err := s.enqueueBeforeHook(ctx, req); err != nil {
			return store.SessionInputQueueEntry{}, false, err
		}
	}
	if s.enqueueErr != nil {
		return store.SessionInputQueueEntry{}, false, s.enqueueErr
	}
	entry, created, err := s.GlobalDB.EnqueueQuotaWaitInput(ctx, req)
	if err == nil && s.enqueueAfterHook != nil {
		s.enqueueAfterHook(ctx, entry, created)
	}
	return entry, created, err
}

func (s *failingQuotaWaitInputStore) HasQuotaWaitForSourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
) (bool, error) {
	if s.hasSourceTurnHook != nil {
		if err := s.hasSourceTurnHook(ctx, sessionID, sourceTurnID); err != nil {
			return false, err
		}
	}
	if s.hasSourceTurnErr != nil {
		return false, s.hasSourceTurnErr
	}
	return s.GlobalDB.HasQuotaWaitForSourceTurn(ctx, sessionID, sourceTurnID)
}

func (s *failingQuotaWaitInputStore) ListPendingQuotaWaitInputsForSession(
	ctx context.Context,
	sessionID string,
) ([]store.SessionInputQueueEntry, error) {
	if s.pendingWaitsHook != nil {
		if err := s.pendingWaitsHook(sessionID); err != nil {
			return nil, err
		}
	}
	if s.pendingWaitsErr != nil {
		return nil, s.pendingWaitsErr
	}
	return s.GlobalDB.ListPendingQuotaWaitInputsForSession(ctx, sessionID)
}

func (s *failingQuotaWaitInputStore) ListPendingSessionInputs(
	ctx context.Context,
	sessionID string,
) ([]store.SessionInputQueueEntry, error) {
	if s.listPendingHook != nil {
		if err := s.listPendingHook(sessionID); err != nil {
			return nil, err
		}
	}
	return s.GlobalDB.ListPendingSessionInputs(ctx, sessionID)
}

func (s *failingQuotaWaitInputStore) ListPendingQuotaWaitInputs(
	ctx context.Context,
) ([]store.SessionInputQueueEntry, error) {
	if s.allPendingWaitsHook != nil {
		if err := s.allPendingWaitsHook(); err != nil {
			return nil, err
		}
	}
	if s.allPendingWaitsErr != nil {
		return nil, s.allPendingWaitsErr
	}
	return s.GlobalDB.ListPendingQuotaWaitInputs(ctx)
}

func (s *failingQuotaWaitInputStore) ReleaseSessionInput(
	ctx context.Context,
	sessionID string,
	entryID string,
	now time.Time,
) error {
	if s.releaseHook != nil {
		if err := s.releaseHook(sessionID, entryID); err != nil {
			return err
		}
	}
	return s.GlobalDB.ReleaseSessionInput(ctx, sessionID, entryID, now)
}

type quotaEventHookRecorder struct {
	EventRecorder
	onRecord func(event store.SessionEvent) error
}

func (r *quotaEventHookRecorder) Record(ctx context.Context, event store.SessionEvent) error {
	if r.onRecord != nil {
		if err := r.onRecord(event); err != nil {
			return err
		}
	}
	return r.EventRecorder.Record(ctx, event)
}

func (r *quotaEventHookRecorder) RecordPersisted(
	ctx context.Context,
	event store.SessionEvent,
) (store.SessionEvent, error) {
	if r.onRecord != nil {
		if err := r.onRecord(event); err != nil {
			return store.SessionEvent{}, err
		}
	}
	if persisted, ok := r.EventRecorder.(persistedSessionEventRecorder); ok {
		return persisted.RecordPersisted(ctx, event)
	}
	if err := r.EventRecorder.Record(ctx, event); err != nil {
		return store.SessionEvent{}, err
	}
	return event, nil
}

func quotaStoredErrorEvent(events []store.SessionEvent, turnID string) (acp.AgentEvent, bool) {
	for _, event := range slices.Backward(events) {
		if event.Type != acp.EventTypeError || event.TurnID != turnID {
			continue
		}
		agentEv, err := transcript.UnmarshalAgentEvent(event.Content)
		if err != nil {
			continue
		}
		return agentEv, true
	}
	return acp.AgentEvent{}, false
}

func quotaStoredMarkerMatches(events []store.SessionEvent, turnID, kind, reason string) bool {
	for _, ev := range events {
		if ev.Type != eventspkg.TranscriptMarkerCreated || (turnID != "" && ev.TurnID != turnID) {
			continue
		}
		var agentEv acp.AgentEvent
		if err := json.Unmarshal([]byte(ev.Content), &agentEv); err != nil {
			continue
		}
		marker, ok := transcript.ParseMarker(agentEv.Raw)
		if !ok || marker.Kind != kind {
			continue
		}
		if reason != "" {
			if gotReason, hasReason := marker.Evidence["reason"].(string); !hasReason || gotReason != reason {
				continue
			}
		}
		return true
	}
	return false
}

func TestQuotaPoolOpensBetweenObserveAndSettleAndBatchGuard(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should settle pre-decided wait row and release immediately when pool opens between observe and settle (UT-022)",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(20 * time.Minute)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			dispatched := make(chan string, 4)
			h.manager.quotaGate.onDispatch = func(sessionID string) {
				dispatched <- sessionID
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut022-open-between", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			turn := newPromptTurnDispatchState(sess, "turn-open-between", TurnSourceUser, "work")
			ev := acp.AgentEvent{
				Type:          acp.EventTypeError,
				SessionID:     sess.Info().ACPSessionID,
				TurnID:        turn.turnID,
				Error:         "rate limited",
				Failure:       &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"},
				ProviderError: &acp.ProviderErrorDiagnostic{Code: acp.ProviderErrorRateLimited},
				Timestamp:     now,
			}
			if !h.manager.observeQuotaTurnEvent(ctx, sess, turn, &ev) || !ev.ProviderError.QuotaWait {
				t.Fatalf("observeQuotaTurnEvent() must write wait row and set quota_wait: %+v", ev.ProviderError)
			}
			rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(rows) != 1 {
				t.Fatalf("wait row before pool open = (%+v, %v), want 1 row", rows, err)
			}

			// Open source turn guard: batchableQueuedInput must never merge a quota wait row into another batch.
			quotaBatchCandidate := rows[0]
			quotaBatchCandidate.Delivery = store.SessionInputDeliveryAfterTurn
			quotaBatchCandidate.OriginClass = store.SessionInputOriginClassAgent
			quotaBatchCandidate.OwnerKind = ""
			if batchableQueuedInput(&quotaBatchCandidate) {
				t.Fatal("batchableQueuedInput() must return false for any entry carrying QuotaWait")
			}

			// Pool opens between observe and settle: settle must NOT re-decide, must register the row,
			// and must trigger gate release immediately.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			if !h.manager.settleProviderQuotaTurn(ctx, turn, ev) || !turn.quotaWaitEntered {
				t.Fatalf("settleProviderQuotaTurn() after pool opened must apply pre-decided wait: entered=%t",
					turn.quotaWaitEntered)
			}
			select {
			case got := <-dispatched:
				if got != sess.ID {
					t.Fatalf("gate dispatched %q, want %q", got, sess.ID)
				}
			default:
				t.Fatal("expected quotaGate to release waiting session immediately after settle saw open pool")
			}
		},
	)
}

func TestQuotaRefusedBatchKeepsFollowers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		progress bool
	}{
		{name: "Should run every message of a refused batch one time after the pool opens"},
		{name: "Should not send the followers again after the refused turn made progress", progress: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h, db := newQuotaTestHarness(t, clock, pools, newBoundTestProxyRouter("claude", "r1"))
			cleanupTestManager(t, h.manager)
			sender, target := createSession(t, h), createSession(t, h)

			release := make(chan struct{})
			var once sync.Once
			t.Cleanup(func() { once.Do(func() { close(release) }) })
			dispatched := make(chan acp.PromptRequest, 8)
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				if req.Message == "hold" {
					events := make(chan acp.AgentEvent, 1)
					go func() {
						defer close(events)
						<-release
						events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
					}()
					return events, nil
				}
				dispatched <- req
				events := make(chan acp.AgentEvent, 2)
				defer close(events)
				state, _ := pools.ProviderPool("claude", "")
				if state.Status == ProviderPoolWaiting {
					if tc.progress {
						events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "started"}
					}
					events <- acp.AgentEvent{
						Type: acp.EventTypeError, TurnID: req.TurnID, Error: "rate limited",
						Failure:       &store.SessionFailure{Kind: store.FailurePrompt, Summary: "rate limited"},
						ProviderError: &acp.ProviderErrorDiagnostic{Code: acp.ProviderErrorRateLimited},
					}
					return events, nil
				}
				events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "answer"}
				events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
				return events, nil
			}
			nextPrompt := func(label string) acp.PromptRequest {
				t.Helper()
				select {
				case req := <-dispatched:
					return req
				case <-time.After(10 * time.Second):
					t.Fatalf("%s did not dispatch", label)
					return acp.PromptRequest{}
				}
			}

			// A sender can use the text of a restored id in its own id. Only the stored origin marks a restored row.
			const heldID = "held:quota-retry:turn-other"
			held, err := h.manager.SendPrompt(ctx, target.ID, SendPromptOpts{
				Message: "hold", MessageID: heldID, IdempotencyKey: "held-key",
			})
			if err != nil {
				t.Fatal(err)
			}
			ids := []string{"batch-1", "batch-2:quota-retry:turn-other", "batch-3"}
			for _, id := range ids {
				clock.Advance(time.Second) // The queue orders its rows by time.
				if _, err := h.manager.SendPrompt(ctx, target.ID, SendPromptOpts{
					Message: "question " + id, MessageID: id, IdempotencyKey: id + "-key", Mode: BusyInputModeQueue,
					Origin: &acp.PromptOriginMeta{
						Kind: acp.PromptOriginKindSession, SessionID: sender.ID, WorkspaceID: h.workspaceID, Hop: 1,
					},
				}); err != nil {
					t.Fatalf("SendPrompt(%s) error = %v", id, err)
				}
			}
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			once.Do(func() { close(release) })
			for range held.Events {
				continue
			}
			if refused := nextPrompt("refused batch"); !strings.Contains(refused.Message, "question batch-3") {
				t.Fatalf("refused prompt = %q, want the full batch", refused.Message)
			}

			wantMode, wantFollowers := store.SessionInputQuotaWaitModeReplay, ids[1:]
			if tc.progress {
				wantMode, wantFollowers = store.SessionInputQuotaWaitModeContinue, nil
			}
			var rows []store.SessionInputQueueEntry
			waitForCondition(t, "refused batch waits for quota", func() bool {
				rows, err = db.ListPendingSessionInputs(ctx, target.ID)
				return err == nil && !target.IsPrompting() && len(rows) == 1+len(wantFollowers) &&
					rows[0].QuotaWait != nil && rows[0].QuotaWait.Mode == wantMode
			})
			for index, id := range wantFollowers {
				row := rows[index+1]
				var origin acp.PromptOriginMeta
				if err := json.Unmarshal(row.Origin, &origin); err != nil {
					t.Fatalf("decode the origin of %s: %v", id, err)
				}
				if row.RestoredTurnID == "" || row.OriginalMessageID() != id || row.MessageID == id ||
					row.Text != "question "+id || origin.SessionID != sender.ID ||
					row.Status != store.SessionInputQueueStatusQueued {
					t.Fatalf("follower %d = %+v, want %s back in the queue", index, row, id)
				}
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			first := nextPrompt("waiting turn")
			if strings.Contains(first.Message, "question batch-1") == tc.progress ||
				strings.Contains(first.Message, "question batch-2") {
				t.Fatalf("first prompt after the pool opened = %q", first.Message)
			}
			if !tc.progress {
				second := nextPrompt("restored followers")
				for _, id := range wantFollowers {
					if !strings.Contains(second.Message, "question "+id) ||
						!strings.Contains(second.Message, `"`+id+`"`) {
						t.Fatalf("follower prompt = %q, want %s with its original message id", second.Message, id)
					}
				}
			}
			waitForCondition(t, "queue drained", func() bool {
				rows, err = db.ListPendingSessionInputs(ctx, target.ID)
				return err == nil && len(rows) == 0 && !target.IsPrompting()
			})
			select {
			case extra := <-dispatched:
				t.Fatalf("a message ran again: %q", extra.Message)
			default:
			}
			stored, err := h.manager.Events(ctx, target.ID, store.EventQuery{
				Type: acp.EventTypeUserMessage, Limit: 20,
			})
			if err != nil {
				t.Fatal(err)
			}
			recorded := map[string]int{}
			for _, event := range stored {
				decoded, err := transcript.UnmarshalAgentEvent(event.Content)
				if err != nil {
					t.Fatal(err)
				}
				recorded[decoded.MessageIDValue()]++
			}
			for _, id := range append([]string{heldID}, ids...) {
				if recorded[id] != 1 {
					t.Fatalf("user messages = %v, want one for %s", recorded, id)
				}
			}
			if len(stored) != 1+len(ids) {
				t.Fatalf("user messages = %v, want the held message and one for each batched message", recorded)
			}
			var receipts int
			if err := db.DB().QueryRowContext(ctx,
				`SELECT COUNT(*) FROM session_message_receipts WHERE receiver_session_id = ?`, target.ID,
			).Scan(&receipts); err != nil {
				t.Fatal(err)
			}
			if receipts != len(ids) {
				t.Fatalf("delivery receipts = %d, want one for each batched message", receipts)
			}
		})
	}
}

func countQuotaStoredMarkers(events []store.SessionEvent, kind string) int {
	count := 0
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
			count++
		}
	}
	return count
}

func TestQuotaWaitDispatchErrorHandling(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should keep replay rows with pinned runtime, session origin, or non-promptRuntimeError cause and requeue with repeat backoff",
		func(t *testing.T) {
			t.Parallel()
			cases := []struct {
				name            string
				runtime         *store.SessionInputRuntime
				origin          json.RawMessage
				humanIngress    bool
				wantOriginClass string
				cause           error
			}{
				{
					name: "pinned runtime",
					runtime: &store.SessionInputRuntime{
						Provider:        "claude",
						Model:           "claude-sonnet-4-6",
						ReasoningEffort: "high",
					},
					humanIngress:    true,
					wantOriginClass: store.SessionInputOriginClassHuman,
					cause:           &promptRuntimeError{cause: errors.New("start failed for pinned model")},
				},
				{
					name:            "session origin child",
					origin:          json.RawMessage(`{"kind":"session","session_id":"parent-it007"}`),
					humanIngress:    false,
					wantOriginClass: store.SessionInputOriginClassAgent,
					cause:           &promptRuntimeError{cause: errors.New("child runtime unavailable")},
				},
				{
					name:            "non-promptRuntimeError cause",
					humanIngress:    true,
					wantOriginClass: store.SessionInputOriginClassHuman,
					cause:           errors.New("temporary transport write failure"),
				},
			}

			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					ctx := testutil.Context(t)
					now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
					clock := newTestQuotaClock(now)
					pools := newMutableTestProviderPools()
					pools.Set("claude", "", ProviderPoolState{
						Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
					})
					router := newBoundTestProxyRouter("claude", "r1")
					h, db := newQuotaTestHarness(t, clock, pools, router)
					cleanupTestManager(t, h.manager)

					sess, err := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Name: "dispatch-err-" + tc.name, Workspace: h.workspaceID,
					}))
					if err != nil {
						t.Fatalf("Create() error = %v", err)
					}
					t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

					waitStart := now.Add(-10 * time.Minute)
					inserted, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
						SessionID:    sess.ID,
						MessageID:    store.QuotaWaitMessageID("turn-orig-1"),
						Mode:         store.SessionInputQueueModeQueue,
						Delivery:     store.SessionInputDeliveryAfterTurn,
						Text:         "do not lose this message",
						Runtime:      tc.runtime,
						Origin:       tc.origin,
						HumanIngress: tc.humanIngress,
						QuotaWait: &store.SessionInputQuotaWait{
							Mode:          store.SessionInputQuotaWaitModeReplay,
							SourceTurnID:  "turn-orig-1",
							UserTurnID:    "turn-orig-1",
							Provider:      "claude",
							RouteID:       "r1",
							WaitStartedAt: waitStart,
							RefusedAt:     waitStart,
							Attempt:       1,
						},
						Now: waitStart,
					})
					if err != nil {
						t.Fatalf("EnqueueQuotaWait() error = %v", err)
					}

					h.manager.registerQuotaGateWait(
						sess.ID,
						makeQuotaGateKey("r1", "claude", ""),
						waitStart,
						time.Time{},
						false,
						false,
						inserted.ID,
					)
					h.manager.grantOperatorQuotaPermit(ctx, sess.ID)

					claimed, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sess.ID, inserted.ID)
					if err != nil || !ok {
						t.Fatalf("ClaimSelected() = (%+v, %t, %v), want claimed", claimed, ok, err)
					}
					entry := queuedInputFromEntry(&claimed)
					req := promptRequest{target: sess.ID, turnID: "turn-dispatch-2"}
					h.manager.quotaGateOnDispatched(sess.ID, entry.id)
					h.manager.prepareQueuedQuotaWaitDispatch(ctx, sess.ID, &entry, &req)

					h.manager.handleQueuedInputDispatchError(sess, sess.ID, entry, req, tc.cause)

					origRow, err := db.GetSessionInputQueueEntry(ctx, sess.ID, inserted.ID)
					if err != nil {
						t.Fatalf("GetSessionInputQueueEntry(orig) error = %v", err)
					}
					if origRow.Status != store.SessionInputQueueStatusCanceled {
						t.Fatalf("original replay row status = %q, want canceled", origRow.Status)
					}

					waits, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
					if err != nil || len(waits) != 1 {
						t.Fatalf("pending waits = (%+v, %v), want 1 queued replay row", waits, err)
					}
					kept := waits[0]
					if kept.Status != store.SessionInputQueueStatusQueued {
						t.Fatalf("kept row status = %q, want queued", kept.Status)
					}
					if kept.Text != "do not lose this message" || kept.OriginClass != tc.wantOriginClass {
						t.Fatalf("kept row text/originClass = (%q, %q), want (%q, %q)",
							kept.Text, kept.OriginClass, "do not lose this message", tc.wantOriginClass)
					}
					if tc.runtime != nil && (kept.Runtime.Model != tc.runtime.Model ||
						kept.Runtime.ReasoningEffort != tc.runtime.ReasoningEffort) {
						t.Fatalf("kept row runtime = %+v, want %+v", kept.Runtime, *tc.runtime)
					}
					if len(tc.origin) > 0 && string(kept.Origin) != string(tc.origin) {
						t.Fatalf("kept row origin = %s, want %s", string(kept.Origin), string(tc.origin))
					}
					wantNotBefore := now.Add(providerLimitRepeatWait(2))
					if kept.QuotaWait == nil || kept.QuotaWait.Attempt != 2 ||
						kept.QuotaWait.UserTurnID != "turn-orig-1" ||
						!kept.QuotaWait.WaitStartedAt.Equal(waitStart) ||
						kept.QuotaWait.NotBefore == nil || !kept.QuotaWait.NotBefore.Equal(wantNotBefore) {
						t.Fatalf("kept QuotaWait = %+v, want attempt=2 notBefore=%v", kept.QuotaWait, wantNotBefore)
					}

					h.manager.quotaGate.mu.Lock()
					gateKey, inGate := h.manager.quotaGate.sessions[sess.ID]
					_, hasPermit := h.manager.quotaGate.permits[sess.ID]
					pool := h.manager.quotaGate.pools[gateKey]
					var gateNotBefore time.Time
					var hasTimer bool
					if pool != nil {
						if ge := pool.entries[sess.ID]; ge != nil {
							gateNotBefore = ge.notBefore
						}
						hasTimer = pool.releaseTimer != nil
					}
					h.manager.quotaGate.mu.Unlock()
					if !inGate || hasPermit || !gateNotBefore.Equal(wantNotBefore) || !hasTimer {
						t.Fatalf(
							"quotaGate state = (inGate=%t permit=%t notBefore=%v timer=%t), want (true, false, %v, true)",
							inGate,
							hasPermit,
							gateNotBefore,
							hasTimer,
							wantNotBefore,
						)
					}

					stored := readStoredEvents(t, sess)
					if got := countQuotaStoredMarkers(stored, transcript.MarkerProviderFailure); got != 1 {
						t.Fatalf("provider_failure markers = %d, want 1", got)
					}
					if got := countQuotaStoredMarkers(stored, transcript.MarkerPromptDropped); got != 0 {
						t.Fatalf("prompt_dropped markers = %d, want 0", got)
					}
				})
			}
		},
	)

	t.Run(
		"Should preserve ErrPromptInProgress and shutdown context cancellation without counting attempts",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			lifecycleCtx, cancelLifecycle := context.WithCancel(ctx)
			defer cancelLifecycle()
			h, db := newQuotaTestHarness(t, clock, pools, router, WithLifecycleContext(lifecycleCtx))
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "dispatch-err-non-attempt", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

			inserted, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID: sess.ID,
				MessageID: store.QuotaWaitMessageID("turn-non-attempt"),
				Mode:      store.SessionInputQueueModeQueue,
				Delivery:  store.SessionInputDeliveryAfterTurn,
				Text:      "wait row kept intact",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  "turn-non-attempt",
					UserTurnID:    "turn-non-attempt",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now,
					RefusedAt:     now,
					Attempt:       1,
				},
				Now: now,
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait() error = %v", err)
			}

			// 1. ErrPromptInProgress releases the row back to queued without counting an attempt.
			claimed, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sess.ID, inserted.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(busy) = (%+v, %t, %v)", claimed, ok, err)
			}
			entry := queuedInputFromEntry(&claimed)
			h.manager.handleQueuedInputDispatchError(
				sess, sess.ID, entry, promptRequest{target: sess.ID, turnID: "turn-busy"}, ErrPromptInProgress,
			)
			rowAfterBusy, err := db.GetSessionInputQueueEntry(ctx, sess.ID, inserted.ID)
			if err != nil || rowAfterBusy.Status != store.SessionInputQueueStatusQueued ||
				rowAfterBusy.QuotaWait == nil || rowAfterBusy.QuotaWait.Attempt != 1 ||
				rowAfterBusy.QuotaWait.NotBefore != nil {
				t.Fatalf("row after ErrPromptInProgress = (%+v, %v), want queued attempt=1", rowAfterBusy, err)
			}

			// 2. Shutdown context cancellation returns the row without counting even when lifecycleCtx is canceled.
			claimed2, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sess.ID, inserted.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(shutdown) = (%+v, %t, %v)", claimed2, ok, err)
			}
			entry2 := queuedInputFromEntry(&claimed2)
			cancelLifecycle()
			h.manager.closeQuotaGate()
			h.manager.handleQueuedInputDispatchError(
				sess, sess.ID, entry2, promptRequest{target: sess.ID, turnID: "turn-shut"}, context.Canceled,
			)
			rowAfterShutdown, err := db.GetSessionInputQueueEntry(ctx, sess.ID, inserted.ID)
			if err != nil || rowAfterShutdown.Status != store.SessionInputQueueStatusQueued ||
				rowAfterShutdown.QuotaWait == nil || rowAfterShutdown.QuotaWait.Attempt != 1 ||
				rowAfterShutdown.QuotaWait.NotBefore != nil {
				t.Fatalf(
					"row after shutdown cancel = (%+v, %v), want queued attempt=1 notBefore=nil",
					rowAfterShutdown, err,
				)
			}

			// 3. During daemon shutdown, a non-context.Canceled process/connection error still releases the
			// dispatching row without counting an attempt (instead of leaving it dispatching for boot failure).
			h.manager.BeginDaemonShutdown(true)
			claimed3, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sess.ID, inserted.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(shutdown process err) = (%+v, %t, %v)", claimed3, ok, err)
			}
			entry3 := queuedInputFromEntry(&claimed3)
			h.manager.handleQueuedInputDispatchError(
				sess, sess.ID, entry3, promptRequest{target: sess.ID, turnID: "turn-shut-proc"},
				errors.New("agent process exited: broken pipe"),
			)
			rowAfterShutProc, err := db.GetSessionInputQueueEntry(ctx, sess.ID, inserted.ID)
			if err != nil || rowAfterShutProc.Status != store.SessionInputQueueStatusQueued ||
				rowAfterShutProc.QuotaWait == nil || rowAfterShutProc.QuotaWait.Attempt != 1 ||
				rowAfterShutProc.QuotaWait.NotBefore != nil {
				t.Fatalf(
					"row after shutdown process err = (%+v, %v), want queued attempt=1 notBefore=nil",
					rowAfterShutProc, err,
				)
			}

			// 4. If a session stop already canceled the row during daemon shutdown, Release sees not found
			// and the canceled row stays canceled.
			claimed4, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sess.ID, inserted.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(shutdown canceled) = (%+v, %t, %v)", claimed4, ok, err)
			}
			if _, cancelErr := h.manager.inputQueue.CancelLifecycleQuotaWaits(ctx, sess.ID); cancelErr != nil {
				t.Fatalf("CancelLifecycleQuotaWaits(shutdown) error = %v", cancelErr)
			}
			entry4 := queuedInputFromEntry(&claimed4)
			h.manager.handleQueuedInputDispatchError(
				sess, sess.ID, entry4, promptRequest{target: sess.ID, turnID: "turn-shut-canceled"},
				errors.New("agent process exited: signal killed"),
			)
			rowAfterShutCancel, err := db.GetSessionInputQueueEntry(ctx, sess.ID, inserted.ID)
			if err != nil || rowAfterShutCancel.Status != store.SessionInputQueueStatusCanceled {
				t.Fatalf("row after shutdown with canceled row = (%+v, %v), want canceled", rowAfterShutCancel, err)
			}
			stored := readStoredEvents(t, sess)
			if got := countQuotaStoredMarkers(stored, transcript.MarkerProviderFailure); got != 0 {
				t.Fatalf("non-attempt/shutdown provider_failure markers = %d, want 0", got)
			}
		},
	)

	t.Run(
		"Should exhaust at attempt limit for replay and continue dispatch errors and preserve ordinary entry failure",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			// A. Replay row at attempt 4 -> 5th dispatch failure keeps row with attempts_ended and EndedEarly.
			sReplay, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "dispatch-limit-replay", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(replay) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sReplay.ID) })

			repIns, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID: sReplay.ID,
				MessageID: store.QuotaWaitMessageID("turn-rep-4"),
				Mode:      store.SessionInputQueueModeQueue,
				Delivery:  store.SessionInputDeliveryAfterTurn,
				Text:      "saved operator prompt",
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  "turn-rep-4",
					UserTurnID:    "turn-rep-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now.Add(-30 * time.Minute),
					RefusedAt:     now.Add(-4 * time.Minute),
					Attempt:       4,
				},
				HumanIngress: true,
				Now:          now.Add(-30 * time.Minute),
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(replay 4) error = %v", err)
			}
			repClaimed, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sReplay.ID, repIns.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(replay 4) = (%+v, %t, %v)", repClaimed, ok, err)
			}
			repEntry := queuedInputFromEntry(&repClaimed)
			h.manager.handleQueuedInputDispatchError(
				sReplay, sReplay.ID, repEntry, promptRequest{target: sReplay.ID, turnID: "turn-rep-5"},
				errors.New("bridge process crashed"),
			)

			waitRep, okRep, err := h.manager.QuotaWaitForSession(ctx, sReplay.ID)
			if err != nil || !okRep || waitRep == nil || waitRep.State != QuotaWaitStateAttemptsEnded ||
				waitRep.Attempt != quotaGateMaxRefusals || !waitRep.MessageWaiting {
				t.Fatalf(
					"QuotaWaitForSession(replay 5) = (%+v, %t, %v), want attempts_ended attempt=5 message_waiting=true",
					waitRep, okRep, err,
				)
			}
			if info := sReplay.Info(); strings.TrimSpace(info.EndedEarlyTurnID) == "" ||
				BadgeForInfo(info) == BadgeWaiting {
				t.Fatalf(
					"replay info at limit = (endedEarly=%q badge=%q), want endedEarly set without Waiting",
					info.EndedEarlyTurnID, BadgeForInfo(info),
				)
			}
			repStored := readStoredEvents(t, sReplay)
			if countQuotaStoredMarkers(repStored, transcript.MarkerProviderFailure) != 1 ||
				countQuotaStoredMarkers(repStored, transcript.MarkerPromptDropped) != 0 ||
				!quotaStoredMarkerMatches(
					repStored,
					"turn-rep-5",
					transcript.MarkerProviderQuotaWait,
					"attempt_limit",
				) {
				t.Fatalf("unexpected markers on exhausted replay: failure=%d dropped=%d",
					countQuotaStoredMarkers(repStored, transcript.MarkerProviderFailure),
					countQuotaStoredMarkers(repStored, transcript.MarkerPromptDropped))
			}

			// B. Continue row: attempt 1 -> 2 stays queued with backoff; attempt 4 -> 5 ends cleanly.
			sCont, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "dispatch-limit-continue", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(continue) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sCont.ID) })

			contMeta, err := json.Marshal(acp.PromptSyntheticMeta{
				Kind:   store.ProviderQuotaResumeKind,
				Reason: quotaContinueSyntheticReason,
			})
			if err != nil {
				t.Fatal(err)
			}
			contIns1, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID:       sCont.ID,
				MessageID:       store.QuotaWaitMessageID("turn-cont-1"),
				TurnID:          "turn-cont-run-1",
				Mode:            store.SessionInputQueueModeQueue,
				Delivery:        store.SessionInputDeliveryAfterTurn,
				Text:            quotaContinuePromptHeader,
				OwnerKind:       store.SessionInputOwnerSynthetic,
				OriginClass:     store.SessionInputOriginClassSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{RunID: "run-cont-1", Metadata: contMeta},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeContinue,
					SourceTurnID:  "turn-cont-1",
					UserTurnID:    "turn-cont-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now,
					RefusedAt:     now,
					Attempt:       1,
				},
				Now: now,
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(continue 1) error = %v", err)
			}
			contClaimed1, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sCont.ID, contIns1.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(continue 1) = (%+v, %t, %v)", contClaimed1, ok, err)
			}
			h.manager.handleQueuedInputDispatchError(
				sCont, sCont.ID, queuedInputFromEntry(&contClaimed1),
				promptRequest{target: sCont.ID, turnID: "turn-cont-run-1"},
				errors.New("short start blip"),
			)
			contWaitsAfter2, err := db.ListPendingQuotaWaitInputsForSession(ctx, sCont.ID)
			if err != nil || len(contWaitsAfter2) != 1 || contWaitsAfter2[0].QuotaWait == nil ||
				contWaitsAfter2[0].QuotaWait.Attempt != 2 || contWaitsAfter2[0].QuotaWait.NotBefore == nil ||
				!contWaitsAfter2[0].QuotaWait.NotBefore.Equal(now.Add(providerLimitRepeatWait(2))) {
				t.Fatalf("continue waits after attempt 2 = (%+v, %v), want attempt=2 with 1m backoff",
					contWaitsAfter2, err)
			}

			// Now exhaust a continue row at attempt 4 -> 5.
			if _, cancelErr := h.manager.inputQueue.CancelQuotaWaits(ctx, sCont.ID, ""); cancelErr != nil {
				t.Fatal(cancelErr)
			}
			contIns4, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID:       sCont.ID,
				MessageID:       store.QuotaWaitMessageID("turn-cont-4"),
				TurnID:          "turn-cont-run-4",
				Mode:            store.SessionInputQueueModeQueue,
				Delivery:        store.SessionInputDeliveryAfterTurn,
				Text:            quotaContinuePromptHeader,
				OwnerKind:       store.SessionInputOwnerSynthetic,
				OriginClass:     store.SessionInputOriginClassSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{RunID: "run-cont-4", Metadata: contMeta},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeContinue,
					SourceTurnID:  "turn-cont-4",
					UserTurnID:    "turn-cont-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now,
					RefusedAt:     now,
					Attempt:       4,
				},
				Now: now,
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(continue 4) error = %v", err)
			}
			contClaimed4, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sCont.ID, contIns4.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(continue 4) = (%+v, %t, %v)", contClaimed4, ok, err)
			}
			h.manager.handleQueuedInputDispatchError(
				sCont, sCont.ID, queuedInputFromEntry(&contClaimed4),
				promptRequest{target: sCont.ID, turnID: "turn-cont-run-4"},
				errors.New("final start failure"),
			)
			contWaitsAfter5, err := db.ListPendingQuotaWaitInputsForSession(ctx, sCont.ID)
			if err != nil || len(contWaitsAfter5) != 0 {
				t.Fatalf("continue waits after attempt 5 = (%+v, %v), want 0", contWaitsAfter5, err)
			}
			if w, okW, qErr := h.manager.QuotaWaitForSession(ctx, sCont.ID); qErr != nil || okW || w != nil {
				t.Fatalf("QuotaWaitForSession(continue 5) = (%+v, %t, %v), want cleared", w, okW, qErr)
			}
			if info := sCont.Info(); strings.TrimSpace(info.EndedEarlyTurnID) == "" {
				t.Fatal("continue session at attempt limit must record EndedEarlyTurnID")
			}
			contStored := readStoredEvents(t, sCont)
			if countQuotaStoredMarkers(contStored, transcript.MarkerProviderFailure) != 2 ||
				countQuotaStoredMarkers(contStored, transcript.MarkerPromptDropped) != 0 ||
				!quotaStoredMarkerMatches(
					contStored, "turn-cont-run-4", transcript.MarkerProviderQuotaWait, "attempt_limit",
				) {
				t.Fatalf("unexpected markers on continue dispatch errors: failure=%d dropped=%d",
					countQuotaStoredMarkers(contStored, transcript.MarkerProviderFailure),
					countQuotaStoredMarkers(contStored, transcript.MarkerPromptDropped))
			}
			// The last attempt did not start, so the readers of the turn before it follow its wait row.
			for turnID, want := range map[string]bool{"turn-cont-4": true, "turn-cont-1": false} {
				limited, limitErr := h.manager.quotaAttemptLimitEnded(
					ctx, sCont.ID, turnID, h.manager.turnEvents(ctx, sCont.ID),
				)
				if limitErr != nil || limited != want {
					t.Fatalf("quotaAttemptLimitEnded(%q) = (%t, %v), want %t", turnID, limited, limitErr, want)
				}
			}

			// C. Ordinary entry without quota_wait keeps its exact present MarkFailed + prompt_dropped behavior.
			sOrdinary, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "dispatch-ordinary", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(ordinary) error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sOrdinary.ID) })

			ordEntry, _, err := h.manager.inputQueue.Enqueue(ctx, inputqueue.InputRequest{
				SessionID:    sOrdinary.ID,
				Text:         "ordinary pinned message",
				HumanIngress: true,
				Runtime:      store.SessionInputRuntime{Provider: "claude", Model: "claude-sonnet-4-6"},
			})
			if err != nil {
				t.Fatalf("Enqueue(ordinary) error = %v", err)
			}
			ordClaimed, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sOrdinary.ID, ordEntry.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(ordinary) = (%+v, %t, %v)", ordClaimed, ok, err)
			}
			h.manager.handleQueuedInputDispatchError(
				sOrdinary, sOrdinary.ID, queuedInputFromEntry(&ordClaimed),
				promptRequest{target: sOrdinary.ID, turnID: "turn-ord-1"},
				errors.New("ordinary dispatch failure"),
			)
			ordAfter, err := db.GetSessionInputQueueEntry(ctx, sOrdinary.ID, ordEntry.ID)
			if err != nil || ordAfter.Status != store.SessionInputQueueStatusFailed {
				t.Fatalf("ordinary entry after dispatch error = (%+v, %v), want failed", ordAfter, err)
			}
			ordStored := readStoredEvents(t, sOrdinary)
			if countQuotaStoredMarkers(ordStored, transcript.MarkerPromptDropped) != 1 {
				t.Fatalf("ordinary entry prompt_dropped markers = %d, want 1",
					countQuotaStoredMarkers(ordStored, transcript.MarkerPromptDropped))
			}
		},
	)

	t.Run(
		"Should settle dispatching quota wait row atomically across concurrent stop and crash boot recovery",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			wantNotBefore := now.Add(providerLimitRepeatWait(2))
			makeNextWait := func(sourceTurnID, userTurnID string) *store.SessionInputQuotaWait {
				notBefore := wantNotBefore
				return &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  sourceTurnID,
					UserTurnID:    userTurnID,
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now.Add(-10 * time.Minute),
					RefusedAt:     now,
					Attempt:       2,
					NotBefore:     &notBefore,
				}
			}

			// 1. Concurrent stop before replace: canceling the dispatching row prevents creating a replacement.
			sStopBefore, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "atomic-stop-before", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(stop-before) error = %v", err)
			}
			stopBeforeIns, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID:    sStopBefore.ID,
				MessageID:    store.QuotaWaitMessageID("turn-sb-1"),
				Mode:         store.SessionInputQueueModeQueue,
				Delivery:     store.SessionInputDeliveryAfterTurn,
				Text:         "stop before replace",
				HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  "turn-sb-1",
					UserTurnID:    "turn-sb-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now.Add(-10 * time.Minute),
					RefusedAt:     now.Add(-10 * time.Minute),
					Attempt:       1,
				},
				Now: now.Add(-10 * time.Minute),
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(stop-before) error = %v", err)
			}
			stopBeforeClaimed, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sStopBefore.ID, stopBeforeIns.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(stop-before) = (%+v, %t, %v)", stopBeforeClaimed, ok, err)
			}
			if _, cancelErr := h.manager.inputQueue.CancelLifecycleQuotaWaits(ctx, sStopBefore.ID); cancelErr != nil {
				t.Fatalf("CancelLifecycleQuotaWaits(stop-before) error = %v", cancelErr)
			}
			stopBeforeEntry := queuedInputFromEntry(&stopBeforeClaimed)
			if keptID := h.manager.replaceQuotaWaitRowForDispatchError(
				ctx, sStopBefore, sStopBefore.ID, &stopBeforeEntry,
				makeNextWait("turn-sb-2", "turn-sb-1"), now,
			); keptID != "" {
				t.Fatalf("replaceQuotaWaitRowForDispatchError(stop-before) = %q, want empty", keptID)
			}
			if waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sStopBefore.ID); wErr != nil ||
				len(waits) != 0 {
				t.Fatalf("pending waits after stop-before = (%+v, %v), want 0", waits, wErr)
			}

			// 2. Concurrent stop after replace: stop cancels the replacement row so 0 pending rows remain.
			sStopAfter, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "atomic-stop-after", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(stop-after) error = %v", err)
			}
			stopAfterIns, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID:    sStopAfter.ID,
				MessageID:    store.QuotaWaitMessageID("turn-sa-1"),
				Mode:         store.SessionInputQueueModeQueue,
				Delivery:     store.SessionInputDeliveryAfterTurn,
				Text:         "stop after replace",
				HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  "turn-sa-1",
					UserTurnID:    "turn-sa-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now.Add(-10 * time.Minute),
					RefusedAt:     now.Add(-10 * time.Minute),
					Attempt:       1,
				},
				Now: now.Add(-10 * time.Minute),
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(stop-after) error = %v", err)
			}
			stopAfterClaimed, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sStopAfter.ID, stopAfterIns.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(stop-after) = (%+v, %t, %v)", stopAfterClaimed, ok, err)
			}
			stopAfterEntry := queuedInputFromEntry(&stopAfterClaimed)
			replacedID := h.manager.replaceQuotaWaitRowForDispatchError(
				ctx, sStopAfter, sStopAfter.ID, &stopAfterEntry,
				makeNextWait("turn-sa-2", "turn-sa-1"), now,
			)
			if replacedID == "" || replacedID == stopAfterIns.ID {
				t.Fatalf("replaceQuotaWaitRowForDispatchError(stop-after) = %q, want new entry id", replacedID)
			}
			if stopErr := h.manager.Stop(ctx, sStopAfter.ID); stopErr != nil {
				t.Fatalf("Stop(stop-after) error = %v", stopErr)
			}
			if waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sStopAfter.ID); wErr != nil ||
				len(waits) != 0 {
				t.Fatalf("pending waits after stop-after = (%+v, %v), want 0", waits, wErr)
			}
			for _, id := range []string{stopAfterIns.ID, replacedID} {
				row, getErr := db.GetSessionInputQueueEntry(ctx, sStopAfter.ID, id)
				if getErr != nil || row.Status != store.SessionInputQueueStatusCanceled {
					t.Fatalf("row %q after stop-after = (%+v, %v), want canceled", id, row, getErr)
				}
			}

			// 3. Exhausted continue retirement settles dispatching -> canceled in one write (never queued or failed).
			sRetire, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "atomic-retire", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(retire) error = %v", err)
			}
			contMeta, err := json.Marshal(acp.PromptSyntheticMeta{
				Kind:   store.ProviderQuotaResumeKind,
				Reason: quotaContinueSyntheticReason,
			})
			if err != nil {
				t.Fatal(err)
			}
			retireIns, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID:       sRetire.ID,
				MessageID:       store.QuotaWaitMessageID("turn-ret-4"),
				TurnID:          "turn-ret-run-4",
				Mode:            store.SessionInputQueueModeQueue,
				Delivery:        store.SessionInputDeliveryAfterTurn,
				Text:            quotaContinuePromptHeader,
				OwnerKind:       store.SessionInputOwnerSynthetic,
				OriginClass:     store.SessionInputOriginClassSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{RunID: "run-ret-4", Metadata: contMeta},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeContinue,
					SourceTurnID:  "turn-ret-4",
					UserTurnID:    "turn-ret-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now,
					RefusedAt:     now,
					Attempt:       4,
				},
				Now: now,
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(retire) error = %v", err)
			}
			if _, ok, claimErr := h.manager.inputQueue.ClaimSelected(ctx, sRetire.ID, retireIns.ID); claimErr != nil ||
				!ok {
				t.Fatalf("ClaimSelected(retire) = (%t, %v)", ok, claimErr)
			}
			h.manager.retireDispatchingQuotaWaitRow(ctx, sRetire, sRetire.ID, retireIns.ID)
			retiredRow, err := db.GetSessionInputQueueEntry(ctx, sRetire.ID, retireIns.ID)
			if err != nil || retiredRow.Status != store.SessionInputQueueStatusCanceled {
				t.Fatalf("retired row = (%+v, %v), want canceled", retiredRow, err)
			}
			if waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sRetire.ID); wErr != nil ||
				len(waits) != 0 {
				t.Fatalf("pending waits after retire = (%+v, %v), want 0", waits, wErr)
			}

			// 4. Colliding replacement message id rolls back atomically instead of canceling the dispatching row.
			sCollide, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "atomic-collide", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(collide) error = %v", err)
			}
			collideIns, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID:    sCollide.ID,
				MessageID:    store.QuotaWaitMessageID("turn-col-1"),
				Mode:         store.SessionInputQueueModeQueue,
				Delivery:     store.SessionInputDeliveryAfterTurn,
				Text:         "collide check",
				HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  "turn-col-1",
					UserTurnID:    "turn-col-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now,
					RefusedAt:     now,
					Attempt:       1,
				},
				Now: now,
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(collide) error = %v", err)
			}
			if _, ok, claimErr := h.manager.inputQueue.ClaimSelected(
				ctx,
				sCollide.ID,
				collideIns.ID,
			); claimErr != nil ||
				!ok {
				t.Fatalf("ClaimSelected(collide) = (%t, %v)", ok, claimErr)
			}
			collideReplacement := store.SessionInputQueueInsert{
				SessionID:    sCollide.ID,
				MessageID:    store.QuotaWaitMessageID("turn-col-1"),
				Mode:         store.SessionInputQueueModeQueue,
				Delivery:     store.SessionInputDeliveryAfterTurn,
				Text:         "collide check",
				HumanIngress: true,
				QuotaWait:    makeNextWait("turn-col-1", "turn-col-1"),
				Now:          now,
			}
			if _, replaceErr := h.manager.inputQueue.ReplaceDispatchingQuotaWait(
				ctx, sCollide.ID, collideIns.ID, &collideReplacement,
			); replaceErr == nil {
				t.Fatal("ReplaceDispatchingQuotaWait(colliding message_id) = nil, want error")
			}
			collideRow, err := db.GetSessionInputQueueEntry(ctx, sCollide.ID, collideIns.ID)
			if err != nil || collideRow.Status != store.SessionInputQueueStatusDispatching {
				t.Fatalf("collide row after rollback = (%+v, %v), want dispatching", collideRow, err)
			}
			if _, cancelErr := h.manager.inputQueue.CancelLifecycleQuotaWaits(ctx, sCollide.ID); cancelErr != nil {
				t.Fatalf("CancelLifecycleQuotaWaits(collide) error = %v", cancelErr)
			}

			// 5. Crash immediately after the atomic replace write + boot recovery leaves exactly one pending row.
			sCrash, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "atomic-crash-boot", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(crash) error = %v", err)
			}
			crashIns, _, err := h.manager.inputQueue.EnqueueQuotaWait(ctx, store.SessionInputQueueInsert{
				SessionID:    sCrash.ID,
				MessageID:    store.QuotaWaitMessageID("turn-crash-1"),
				Mode:         store.SessionInputQueueModeQueue,
				Delivery:     store.SessionInputDeliveryAfterTurn,
				Text:         "survive crash after replace",
				HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode:          store.SessionInputQuotaWaitModeReplay,
					SourceTurnID:  "turn-crash-1",
					UserTurnID:    "turn-crash-1",
					Provider:      "claude",
					RouteID:       "r1",
					WaitStartedAt: now.Add(-10 * time.Minute),
					RefusedAt:     now.Add(-10 * time.Minute),
					Attempt:       1,
				},
				Now: now.Add(-10 * time.Minute),
			})
			if err != nil {
				t.Fatalf("EnqueueQuotaWait(crash) error = %v", err)
			}
			crashClaimed, ok, err := h.manager.inputQueue.ClaimSelected(ctx, sCrash.ID, crashIns.ID)
			if err != nil || !ok {
				t.Fatalf("ClaimSelected(crash) = (%+v, %t, %v)", crashClaimed, ok, err)
			}
			crashEntry := queuedInputFromEntry(&crashClaimed)
			// Stop right after the first store write (no in-memory gate update, no marker emission).
			crashKeptID := h.manager.replaceQuotaWaitRowForDispatchError(
				ctx, sCrash, sCrash.ID, &crashEntry,
				makeNextWait("turn-crash-2", "turn-crash-1"), now,
			)
			if crashKeptID == "" || crashKeptID == crashIns.ID {
				t.Fatalf("replaceQuotaWaitRowForDispatchError(crash) = %q, want new entry id", crashKeptID)
			}
			if stopErr := h.manager.StopWithCause(ctx, sCrash.ID, CauseShutdown, "daemon shutdown"); stopErr != nil {
				t.Fatalf("StopWithCause(crash) error = %v", stopErr)
			}
			if shutdownErr := h.manager.Shutdown(ctx); shutdownErr != nil {
				t.Fatalf("Shutdown() error = %v", shutdownErr)
			}

			staleFailed, err := db.FailStaleDispatchingSessionInputs(ctx, now.Add(time.Second))
			if err != nil || staleFailed != 0 {
				t.Fatalf("FailStaleDispatchingSessionInputs() = (%d, %v), want (0, nil)", staleFailed, err)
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

			crashOrigRow, err := db.GetSessionInputQueueEntry(ctx, sCrash.ID, crashIns.ID)
			if err != nil || crashOrigRow.Status != store.SessionInputQueueStatusCanceled ||
				crashOrigRow.FailureSummary != "" {
				t.Fatalf("crash original row after boot = (%+v, %v), want canceled without failure", crashOrigRow, err)
			}
			crashWaits, err := db.ListPendingQuotaWaitInputsForSession(ctx, sCrash.ID)
			if err != nil || len(crashWaits) != 1 {
				t.Fatalf("crash pending waits after boot = (%+v, %v), want exactly 1", crashWaits, err)
			}
			if crashWaits[0].ID != crashKeptID || crashWaits[0].Status != store.SessionInputQueueStatusQueued ||
				crashWaits[0].QuotaWait == nil || crashWaits[0].QuotaWait.Attempt != 2 ||
				crashWaits[0].QuotaWait.NotBefore == nil || !crashWaits[0].QuotaWait.NotBefore.Equal(wantNotBefore) {
				t.Fatalf("crash recovered row = %+v, want id=%q queued attempt=2 notBefore=%v",
					crashWaits[0], crashKeptID, wantNotBefore)
			}
			restarted.quotaGate.mu.Lock()
			gateKey, inGate := restarted.quotaGate.sessions[sCrash.ID]
			var recoveredNotBefore time.Time
			var hasKeptID bool
			if pool := restarted.quotaGate.pools[gateKey]; pool != nil {
				if ge := pool.entries[sCrash.ID]; ge != nil {
					recoveredNotBefore = ge.notBefore
					_, hasKeptID = ge.entryIDs[crashKeptID]
				}
			}
			restarted.quotaGate.mu.Unlock()
			if !inGate || !hasKeptID || !recoveredNotBefore.Equal(wantNotBefore) {
				t.Fatalf(
					"restarted quotaGate = (inGate=%t hasKeptID=%t notBefore=%v), want (true, true, %v)",
					inGate, hasKeptID, recoveredNotBefore, wantNotBefore,
				)
			}
		},
	)
}

func TestIsDaemonShutdownStop(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		reason store.StopReason
		actor  string
		detail string
		want   bool
	}{
		{
			name:   "Should match restart shutdown reason",
			reason: store.StopShutdown,
			actor:  stopActorDaemon,
			detail: daemonRestartStopDetail,
			want:   true,
		},
		{
			name:   "Should match explicit daemon stop with daemon actor and detail",
			reason: store.StopUserCanceled,
			actor:  stopActorDaemon,
			detail: daemonStoppedDetail,
			want:   true,
		},
		{
			name:   "Should reject operator session stop with user_canceled (Safety Invariant 8)",
			reason: store.StopUserCanceled,
			actor:  stopActorHuman,
			detail: "requested by user",
			want:   false,
		},
		{
			name:   "Should reject operator stop even if detail matches daemonStoppedDetail",
			reason: store.StopUserCanceled,
			actor:  stopActorHuman,
			detail: daemonStoppedDetail,
			want:   false,
		},
		{
			name:   "Should reject user_canceled with empty actor",
			reason: store.StopUserCanceled,
			actor:  "",
			detail: daemonStoppedDetail,
			want:   false,
		},
		{
			name:   "Should reject non-shutdown daemon stop such as spawn_reaper",
			reason: store.StopUserCanceled,
			actor:  stopActorDaemon,
			detail: "spawn_reaper:orphaned",
			want:   false,
		},
		{
			name:   "Should reject unrelated stop reasons",
			reason: store.StopCompleted,
			actor:  stopActorDaemon,
			detail: daemonStoppedDetail,
			want:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isDaemonShutdownStop(tc.reason, tc.actor, tc.detail); got != tc.want {
				t.Fatalf("isDaemonShutdownStop(%q, %q, %q) = %t, want %t",
					tc.reason, tc.actor, tc.detail, got, tc.want)
			}
		})
	}

	t.Run("Should cancel quota wait when operator stops a session during daemon shutdown", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
		clock := newTestQuotaClock(now)
		reopens := now.Add(time.Hour)
		pools := newMutableTestProviderPools()
		pools.Set("claude", "", ProviderPoolState{
			Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
		})
		router := newBoundTestProxyRouter("claude", "r1")
		h, db := newQuotaTestHarness(t, clock, pools, router)
		cleanupTestManager(t, h.manager)

		sOperator, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "op-during-shutdown", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create(sOperator) error = %v", err)
		}
		sDaemon, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: "daemon-during-shutdown", Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create(sDaemon) error = %v", err)
		}
		for _, id := range []string{sOperator.ID, sDaemon.ID} {
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-" + id, SessionID: id, MessageID: store.QuotaWaitMessageID("t-" + id),
				Text: "waiting msg", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-" + id,
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(%s) error = %v", id, err)
			}
		}

		// Begin non-restart daemon shutdown; operator stop must still cancel the wait row,
		// while the daemon's own shutdown stop preserves it (prior StopActor == "").
		h.manager.BeginDaemonShutdown(false)
		if err := h.manager.Stop(ctx, sOperator.ID); err != nil {
			t.Fatalf("Stop(operator during shutdown) error = %v", err)
		}
		if err := h.manager.StopWithCause(
			WithDaemonStopActor(ctx), sDaemon.ID, CauseUserRequested, daemonStoppedDetail,
		); err != nil {
			t.Fatalf("StopWithCause(daemon shutdown) error = %v", err)
		}
		for _, id := range []string{sOperator.ID, sDaemon.ID} {
			waitForCondition(t, "session "+id+" finalizes to stopped", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, id)
				return stErr == nil && info != nil && info.State == StateStopped
			})
		}
		if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sOperator.ID); err != nil || len(rows) != 0 {
			t.Fatalf("operator stop during daemon shutdown left wait rows = (%+v, %v), want 0", rows, err)
		}
		if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sDaemon.ID); err != nil || len(rows) != 1 {
			t.Fatalf("daemon shutdown stop wait rows = (%+v, %v), want 1 preserved", rows, err)
		}
	})

	t.Run(
		"Should preserve quota wait on non-restart daemon stop after an earlier operator stop and resume",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "prior-human-stop-resume", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			// Earlier operator stop records StopActor="human", which persists across Resume.
			if err := h.manager.Stop(ctx, sess.ID); err != nil {
				t.Fatalf("Stop(initial operator) error = %v", err)
			}
			waitForCondition(t, "initial operator stop finalizes", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, sess.ID)
				return stErr == nil && info != nil && info.State == StateStopped && info.StopActor == stopActorHuman
			})
			resumed, err := h.manager.Resume(ctx, sess.ID)
			if err != nil {
				t.Fatalf("Resume() error = %v", err)
			}
			if info := resumed.Info(); info.State != StateActive || info.StopActor != stopActorHuman {
				t.Fatalf("resumed info = (state=%q actor=%q), want (active, human)", info.State, info.StopActor)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-prior-human", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-prior-human"),
				Text: "waiting after resume", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-prior-human",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			// Non-restart daemon stop must read pendingStopActor ("daemon"), not stale StopActor ("human").
			h.manager.BeginDaemonShutdown(false)
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sess.ID, CauseUserRequested, daemonStoppedDetail,
			); err != nil {
				t.Fatalf("StopWithCause(daemon stop) error = %v", err)
			}
			waitForCondition(t, "non-restart daemon stop finalizes", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, sess.ID)
				return stErr == nil && info != nil && info.State == StateStopped && info.StopActor == stopActorDaemon
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 1 {
				t.Fatalf("wait rows after non-restart daemon stop = (%+v, %v), want 1 preserved", rows, err)
			}
		},
	)

	t.Run(
		"Should preserve quota wait without Not sent marker when agent exits first during non-restart daemon shutdown",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "agent-exits-first-shutdown", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			proc := h.driver.lastProcess()
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-exit-first", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-exit-first"),
				Text: "prompt preserved on shutdown exit", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-exit-first",
					UserTurnID: "t-exit-first", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			// Daemon shutdown begins, then agent process exits on its own before StopWithCause arrives.
			h.manager.BeginDaemonShutdown(false)
			proc.crash(errors.New("SIGTERM"), "")
			waitForCondition(t, "shutdown exit settles to stopped", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, sess.ID)
				return stErr == nil && info != nil && info.State == StateStopped
			})
			info, err := h.manager.StoredStatus(ctx, sess.ID)
			if err != nil || info.StopReason != store.StopUserCanceled || info.StopActor != stopActorDaemon {
				t.Fatalf("StoredStatus() = (%+v, %v), want user_canceled/daemon", info, err)
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 1 {
				t.Fatalf("wait rows after shutdown agent exit = (%+v, %v), want 1 preserved", rows, err)
			}
			evs, err := h.manager.Events(ctx, sess.ID, store.EventQuery{Limit: 50})
			if err != nil {
				t.Fatalf("Events() error = %v", err)
			}
			for _, ev := range evs {
				if ev.Type != eventspkg.TranscriptMarkerCreated {
					continue
				}
				var agentEv acp.AgentEvent
				if json.Unmarshal([]byte(ev.Content), &agentEv) != nil {
					continue
				}
				if marker, ok := transcript.ParseMarker(agentEv.Raw); ok &&
					marker.Kind == transcript.MarkerPromptNotSent {
					t.Fatalf("unexpected Not sent marker during daemon shutdown exit: %+v", marker)
				}
			}
		},
	)

	t.Run(
		"Should preserve waiting children on non-restart daemon stop and cancel them on operator parent stop",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name             string
				daemonStop       bool
				failedCancelOnce bool
				failedReads      int32
			}{
				{name: "non_restart_daemon_stop", daemonStop: true},
				{name: "operator_parent_stop_daemon_alive"},
				{name: "operator_parent_stop_after_failed_cancel", failedCancelOnce: true},
				{name: "operator_parent_stop_after_failed_reads", failedReads: 2},
			} {
				daemonStop := tc.daemonStop
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					ctx := testutil.Context(t)
					now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
					clock := newTestQuotaClock(now)
					reopens := now.Add(time.Hour)
					pools := newMutableTestProviderPools()
					pools.Set("claude", "", ProviderPoolState{
						Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
					})
					router := newBoundTestProxyRouter("claude", "r1")
					h, db := newQuotaTestHarness(t, clock, pools, router)
					cleanupTestManager(t, h.manager)

					parent, err := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Name: "cascade-parent", Workspace: h.workspaceID,
					}))
					if err != nil {
						t.Fatalf("Create(parent) error = %v", err)
					}
					boundChild, err := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Name: "cascade-bound-child", Workspace: h.workspaceID,
						Type: SessionTypeSpawned,
						Lineage: &store.SessionLineage{
							ParentSessionID: parent.ID, RootSessionID: parent.ID,
							SpawnDepth: 1, AutoStopOnParent: true,
							TTLExpiresAt: new(now.Add(24 * time.Hour)),
						},
					}))
					if err != nil {
						t.Fatalf("Create(boundChild) error = %v", err)
					}
					liveDelegate, err := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Name: "cascade-live-delegate", Workspace: h.workspaceID,
						Type: SessionTypeSpawned,
						Lineage: &store.SessionLineage{
							ParentSessionID: parent.ID, RootSessionID: parent.ID,
							SpawnDepth: 1, AutoStopOnParent: true, SpawnRole: store.SubagentSpawnRole,
						},
					}))
					if err != nil {
						t.Fatalf("Create(liveDelegate) error = %v", err)
					}
					stoppedDelegate, err := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Name: "cascade-stopped-delegate", Workspace: h.workspaceID,
						Type: SessionTypeSpawned,
						Lineage: &store.SessionLineage{
							ParentSessionID: parent.ID, RootSessionID: parent.ID,
							SpawnDepth: 1, AutoStopOnParent: true, SpawnRole: store.SubagentSpawnRole,
						},
					}))
					if err != nil {
						t.Fatalf("Create(stoppedDelegate) error = %v", err)
					}

					allIDs := []string{parent.ID, boundChild.ID, liveDelegate.ID, stoppedDelegate.ID}
					for _, id := range allIDs {
						if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
							ID: "in-" + id, SessionID: id, MessageID: store.QuotaWaitMessageID("t-" + id),
							Text: "waiting msg", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
							QuotaWait: &store.SessionInputQuotaWait{
								Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-" + id,
								Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
							},
							Now: now,
						}); err != nil {
							t.Fatalf("EnqueueQuotaWaitInput(%s) error = %v", id, err)
						}
					}

					// Pre-stop stoppedDelegate via shutdown so it starts StateStopped with a preserved wait row.
					if err := h.manager.StopWithCause(
						WithDaemonStopActor(ctx), stoppedDelegate.ID, CauseShutdown, daemonRestartStopDetail,
					); err != nil {
						t.Fatalf("StopWithCause(stoppedDelegate) error = %v", err)
					}
					waitForCondition(t, "stoppedDelegate reaches StateStopped", func() bool {
						info, stErr := h.manager.StoredStatus(ctx, stoppedDelegate.ID)
						return stErr == nil && info != nil && info.State == StateStopped
					})

					for _, child := range []*Session{liveDelegate, stoppedDelegate} {
						info := child.Info()
						row := store.SessionSubagent{
							ID: "sub-" + child.ID, WorkspaceID: h.workspaceID, ParentSessionID: parent.ID,
							ParentTurnID: "turn-cascade", Origin: store.SubagentOriginDelegated,
							IdempotencyKey: child.ID, RequestFingerprint: child.ID,
							Title: info.Name, Depth: 1, WakePolicy: store.SubagentWakePolicySettledOnly,
						}
						if _, _, err := db.ReserveSubagent(ctx, &row); err != nil {
							t.Fatalf("ReserveSubagent(%s) error = %v", child.ID, err)
						}
						if _, err := db.LinkChild(ctx, row.ID, child.ID, now); err != nil {
							t.Fatalf("LinkChild(%s) error = %v", child.ID, err)
						}
					}

					svc, err := NewSubagentService(db, h.manager)
					if err != nil {
						t.Fatalf("NewSubagentService() error = %v", err)
					}
					h.manager.SetSubagentService(svc)
					var delegateCancels, delegateReads atomic.Int32
					if tc.failedCancelOnce || tc.failedReads > 0 {
						queue, queueErr := inputqueue.New(&failingQuotaWaitInputStore{
							GlobalDB: db,
							cancelLifecycleHook: func(id string) error {
								if id == stoppedDelegate.ID && delegateCancels.Add(1) == 1 && tc.failedCancelOnce {
									return errors.New("wait cancellation failed")
								}
								return nil
							},
							listPendingHook: func(id string) error {
								if id == stoppedDelegate.ID && delegateReads.Add(1) <= tc.failedReads {
									return errors.New("queue read failed")
								}
								return nil
							},
						}, inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20}, inputqueue.WithClock(clock.Now))
						if queueErr != nil {
							t.Fatalf("inputqueue.New() error = %v", queueErr)
						}
						if err := h.manager.WaitForPromptDrains(ctx); err != nil {
							t.Fatalf("WaitForPromptDrains(before parent stop) error = %v", err)
						}
						h.manager.inputQueue = queue
					}
					// Route boundChild exclusively through reapBoundChildren so liveDelegate exercises subagentService.
					h.manager.SetSpawnStopHandler(func(stopCtx context.Context, _ *Info, child *Info) error {
						if child.ID != boundChild.ID {
							return nil
						}
						_, stopErr := h.manager.StopIfParentStopped(
							stopCtx, child.ID, "spawn_reaper:parent_stopped", nil,
						)
						return stopErr
					})

					if daemonStop {
						h.manager.BeginDaemonShutdown(false)
						if err := h.manager.StopWithCause(
							WithDaemonStopActor(ctx), parent.ID, CauseUserRequested, daemonStoppedDetail,
						); err != nil {
							t.Fatalf("StopWithCause(parent daemon stop) error = %v", err)
						}
					} else {
						if err := h.manager.Stop(ctx, parent.ID); err != nil {
							t.Fatalf("Stop(parent operator stop) error = %v", err)
						}
					}

					if err := h.manager.WaitForPromptDrains(ctx); err != nil {
						t.Fatalf("WaitForPromptDrains() error = %v", err)
					}
					for _, id := range []string{parent.ID, boundChild.ID, liveDelegate.ID} {
						waitForCondition(t, id+" finalizes to stopped", func() bool {
							info, stErr := h.manager.StoredStatus(ctx, id)
							return stErr == nil && info != nil && info.State == StateStopped
						})
					}

					wantRows := 0
					if daemonStop {
						wantRows = 1
					}
					for _, id := range allIDs {
						rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, id)
						if err != nil || len(rows) != wantRows {
							t.Fatalf("session %s pending wait rows = (%d, %v), want %d",
								id, len(rows), err, wantRows)
						}
					}
					if got := delegateCancels.Load(); tc.failedCancelOnce && got != 2 {
						t.Fatalf("cancellations for the stopped delegate = %d, want a failure and one retry", got)
					}
					if got := delegateReads.Load(); got <= tc.failedReads && tc.failedReads > 0 {
						t.Fatalf("reads of the stopped delegate = %d, want more than %d failures", got, tc.failedReads)
					}
				})
			}
		},
	)

	t.Run(
		"Should propagate cancel errors and block stop, archive, tree archive, and delete before mutating session",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			cancelErr := errors.New("sqlite cancel quota wait failed")
			failingStore := &failingQuotaWaitInputStore{GlobalDB: db, cancelLifecycleErr: cancelErr}
			failingQueue, err := inputqueue.New(
				failingStore,
				inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
				inputqueue.WithClock(clock.Now),
			)
			if err != nil {
				t.Fatalf("inputqueue.New() error = %v", err)
			}
			h.manager.inputQueue = failingQueue

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "cancel-err-prop", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-cancel-err", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-cancel-err"),
				Text: "waiting msg", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-cancel-err",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			// Live stop must fail before stopping the session.
			if err := h.manager.Stop(ctx, sess.ID); !errors.Is(err, cancelErr) {
				t.Fatalf("Stop() error = %v, want %v", err, cancelErr)
			}
			if active, ok := h.manager.Get(sess.ID); !ok || active.Info().State != StateActive {
				t.Fatalf("session mutated despite failed quota wait cancel: ok=%t", ok)
			}

			// Stop via daemon shutdown (preserves row), then verify stopped-stop, archive, tree archive, and delete fail.
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
			); err != nil {
				t.Fatalf("StopWithCause(shutdown) error = %v", err)
			}
			if err := h.manager.CancelStoppedSessionQuotaWaits(ctx, sess.ID); !errors.Is(err, cancelErr) {
				t.Fatalf("CancelStoppedSessionQuotaWaits() error = %v, want %v", err, cancelErr)
			}
			if _, err := h.manager.Archive(ctx, h.workspaceID, sess.ID); !errors.Is(err, cancelErr) {
				t.Fatalf("Archive() error = %v, want %v", err, cancelErr)
			}
			if info, err := h.manager.StoredStatus(ctx, sess.ID); err != nil || info.ArchivedAt != nil {
				t.Fatalf("Archive mutated session on cancel error: info=%+v err=%v", info, err)
			}
			if _, err := h.manager.ArchiveWithChildren(
				ctx, h.workspaceID, sess.ID, ArchiveTreeOptions{},
			); !errors.Is(err, cancelErr) {
				t.Fatalf("ArchiveWithChildren() error = %v, want %v", err, cancelErr)
			}
			if info, err := h.manager.StoredStatus(ctx, sess.ID); err != nil || info.ArchivedAt != nil {
				t.Fatalf("ArchiveWithChildren mutated session on cancel error: info=%+v err=%v", info, err)
			}
			if err := h.manager.Delete(ctx, sess.ID); !errors.Is(err, cancelErr) {
				t.Fatalf("Delete() error = %v, want %v", err, cancelErr)
			}
			if _, err := h.manager.StoredStatus(ctx, sess.ID); err != nil {
				t.Fatalf("Delete removed session despite cancel error: %v", err)
			}

			// Once DB errors clear, ArchiveWithChildren removes the wait row and archives the session.
			failingStore.cancelLifecycleErr = nil
			if _, err := h.manager.ArchiveWithChildren(
				ctx, h.workspaceID, sess.ID, ArchiveTreeOptions{},
			); err != nil {
				t.Fatalf("ArchiveWithChildren() after clearing error = %v", err)
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("ArchiveWithChildren left wait rows = (%+v, %v), want 0", rows, err)
			}
		},
	)

	hasNotSentMarker := func(t *testing.T, ctx context.Context, mgr *Manager, sessionID string) bool {
		t.Helper()
		evs, err := mgr.Events(ctx, sessionID, store.EventQuery{Limit: 50})
		if err != nil {
			t.Fatalf("Events(%s) error = %v", sessionID, err)
		}
		for _, ev := range evs {
			if ev.Type != eventspkg.TranscriptMarkerCreated {
				continue
			}
			var agentEv acp.AgentEvent
			if json.Unmarshal([]byte(ev.Content), &agentEv) != nil {
				continue
			}
			if marker, ok := transcript.ParseMarker(agentEv.Raw); ok &&
				marker.Kind == transcript.MarkerPromptNotSent {
				return true
			}
		}
		return false
	}

	t.Run(
		"Should preserve quota waits on unrequested process crash and remove them on requested non-operator stops",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var crashPromptCalls atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				crashPromptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 2)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(), Text: "replayed after crash",
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
					StopReason: string(acp.PromptStopReasonEndTurn),
				}
				close(ch)
				return ch, nil
			}

			// (a) Unrequested agent process crash while waiting keeps the wait row with no Not sent
			// marker and replays the message exactly once when the pool opens.
			sCrashed, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "agent-crash-waiting", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(sCrashed) error = %v", err)
			}
			crashedProc := h.driver.lastProcess()
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-agent-crash", SessionID: sCrashed.ID, MessageID: store.QuotaWaitMessageID("t-agent-crash"),
				Text: "unsent operator prompt", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-agent-crash",
					UserTurnID: "t-agent-crash", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(sCrashed) error = %v", err)
			}
			crashedProc.crash(errors.New("agent segfault"), "segfault")
			waitForCondition(t, "crashed session stops and registers at quota gate", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, sCrashed.ID)
				if stErr != nil || info == nil || info.State != StateStopped {
					return false
				}
				h.manager.quotaGate.mu.Lock()
				_, reg := h.manager.quotaGate.sessions[sCrashed.ID]
				h.manager.quotaGate.mu.Unlock()
				return reg
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sCrashed.ID); err != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("wait rows after agent crash = (%+v, %v), want 1 queued row", rows, err)
			}
			waitInfo, waiting, err := h.manager.QuotaWaitForSession(ctx, sCrashed.ID)
			if err != nil || !waiting || waitInfo == nil ||
				waitInfo.State != QuotaWaitStateWaiting || !waitInfo.MessageWaiting {
				t.Fatalf("QuotaWaitForSession after crash = (%+v, %t, %v), want waiting with message",
					waitInfo, waiting, err)
			}
			if hasNotSentMarker(t, ctx, h.manager, sCrashed.ID) {
				t.Fatal("unexpected Not sent marker on unrequested agent process crash")
			}
			if got := crashPromptCalls.Load(); got != 0 {
				t.Fatalf("prompt calls while pool closed = %d, want 0", got)
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "crashed session reopens and runs queued prompt once", func() bool {
				live, ok := h.manager.Get(sCrashed.ID)
				return ok && !live.IsPrompting() && crashPromptCalls.Load() == 1
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sCrashed.ID); err != nil || len(rows) != 0 {
				t.Fatalf("wait rows after reopen replay = (%+v, %v), want 0", rows, err)
			}
			if got := crashPromptCalls.Load(); got != 1 {
				t.Fatalf("prompt calls after reopen = %d, want 1", got)
			}
			if hasNotSentMarker(t, ctx, h.manager, sCrashed.ID) {
				t.Fatal("unexpected Not sent marker after crash reopen replay")
			}

			// (b) Non-operator requested stops (budget, loop, max_iterations, spawn_reaper, move) remove wait rows.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			nonOpStops := []struct {
				name   string
				cause  StopCause
				detail string
			}{
				{"budget_exceeded", CauseUserRequested, "budget_exceeded"},
				{"loop_detected", CauseUserRequested, "loop_detected"},
				{"max_iterations", CauseUserRequested, "max_iterations"},
				{"spawn_reaper", CauseUserRequested, "spawn_reaper:orphaned"},
				{"session_move", CauseMove, ""},
			}
			for _, tc := range nonOpStops {
				sess, createErr := h.manager.Create(ctx, new(CreateOpts{
					AgentName: "coder", Name: "nonop-" + tc.name, Workspace: h.workspaceID,
				}))
				if createErr != nil {
					t.Fatalf("Create(%s) error = %v", tc.name, createErr)
				}
				if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
					ID: "in-" + tc.name, SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-" + tc.name),
					Text: "waiting msg", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
					QuotaWait: &store.SessionInputQuotaWait{
						Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-" + tc.name,
						Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
					},
					Now: now,
				}); err != nil {
					t.Fatalf("EnqueueQuotaWaitInput(%s) error = %v", tc.name, err)
				}
				if err := h.manager.StopWithCause(WithDaemonStopActor(ctx), sess.ID, tc.cause, tc.detail); err != nil {
					t.Fatalf("StopWithCause(%s) error = %v", tc.name, err)
				}
				if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
					t.Fatalf("%s left wait rows = (%+v, %v), want 0", tc.name, rows, err)
				}
				if waitInfo, waiting, err := h.manager.QuotaWaitForSession(ctx, sess.ID); err != nil ||
					waiting || waitInfo != nil {
					t.Fatalf("%s QuotaWaitForSession = (%+v, %t, %v), want (nil, false, nil)",
						tc.name, waitInfo, waiting, err)
				}
			}
		},
	)

	t.Run(
		"Should preserve quota waits on unrequested clean exit and replay once when pool opens",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var promptCalls atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 2)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(), Text: "replayed after clean exit",
				}
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
					StopReason: string(acp.PromptStopReasonEndTurn),
				}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "agent-clean-exit-waiting", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			proc := h.driver.lastProcess()
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-clean-exit", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-clean-exit"),
				Text: "operator prompt before clean exit", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-clean-exit",
					UserTurnID: "t-clean-exit", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			proc.crash(nil, "")
			waitForCondition(t, "cleanly exited session stops and registers at quota gate", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, sess.ID)
				if stErr != nil || info == nil || info.State != StateStopped {
					return false
				}
				h.manager.quotaGate.mu.Lock()
				_, reg := h.manager.quotaGate.sessions[sess.ID]
				h.manager.quotaGate.mu.Unlock()
				return reg
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("wait rows after clean exit = (%+v, %v), want 1 queued row", rows, err)
			}
			if hasNotSentMarker(t, ctx, h.manager, sess.ID) {
				t.Fatal("unexpected Not sent marker on unrequested clean exit")
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "cleanly exited session reopens and runs queued prompt once", func() bool {
				live, ok := h.manager.Get(sess.ID)
				return ok && !live.IsPrompting() && promptCalls.Load() == 1
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("wait rows after reopen = (%+v, %v), want 0", rows, err)
			}
			if got := promptCalls.Load(); got != 1 {
				t.Fatalf("prompt calls = %d, want 1", got)
			}
		},
	)

	t.Run(
		"Should stop reopening after five failed attempts when session crashes at each reopen",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			h.manager.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			h.manager.quotaGate.staggerSpacing = 10 * time.Millisecond
			h.manager.quotaGate.repeatWait = func(attempt int) time.Duration {
				if attempt <= 1 {
					return 0
				}
				return 15 * time.Millisecond
			}
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "agent-crash-loop-reopen", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			initialProc := h.driver.lastProcess()
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-crash-loop", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-crash-loop"),
				Text: "operator prompt on crashing reopen", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-crash-loop",
					UserTurnID: "t-crash-loop", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			initialProc.crash(errors.New("initial segfault"), "initial segfault")
			waitForCondition(t, "initial crash stops session and registers at quota gate", func() bool {
				if _, live := h.manager.Get(sess.ID); live {
					return false
				}
				h.manager.quotaGate.mu.Lock()
				_, reg := h.manager.quotaGate.sessions[sess.ID]
				failures := h.manager.quotaGate.reopenFailures[sess.ID]
				h.manager.quotaGate.mu.Unlock()
				return reg && failures == 0
			})

			var reopenStarts atomic.Int32
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				reopenStarts.Add(1)
				acpSessionID := fmt.Sprintf("acp-%d", sequence)
				if opts.ResumeSessionID != "" {
					acpSessionID = opts.ResumeSessionID
				}
				proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID)
				proc.crash(errors.New("crash on reopen"), "reopen segfault")
				return proc, nil
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")

			for want := 1; want <= quotaGateMaxRefusals; want++ {
				waitForCondition(t, fmt.Sprintf("reopen crash failure %d recorded", want), func() bool {
					if _, live := h.manager.Get(sess.ID); live {
						return false
					}
					h.manager.quotaGate.mu.Lock()
					defer h.manager.quotaGate.mu.Unlock()
					return h.manager.quotaGate.reopenFailures[sess.ID] == want
				})
				if want < quotaGateMaxRefusals {
					h.manager.quotaGate.mu.Lock()
					key := h.manager.quotaGate.sessions[sess.ID]
					pool := h.manager.quotaGate.pools[key]
					hasTimer := pool != nil && pool.releaseTimer != nil
					h.manager.quotaGate.mu.Unlock()
					if !hasTimer {
						t.Fatalf("reopen crash failure %d did not arm pool release timer", want)
					}
					clock.Advance(time.Minute)
				}
			}

			h.manager.quotaGate.mu.Lock()
			key, stillRegistered := h.manager.quotaGate.sessions[sess.ID]
			_, hasPermit := h.manager.quotaGate.permits[sess.ID]
			pool := h.manager.quotaGate.pools[key]
			var paused, timerActive bool
			if pool != nil {
				if ge := pool.entries[sess.ID]; ge != nil {
					paused = ge.reopenPaused
				}
				timerActive = pool.releaseTimer != nil
			}
			h.manager.quotaGate.mu.Unlock()
			if !stillRegistered || hasPermit || !paused || timerActive {
				t.Fatalf(
					"gate state at crash limit = (registered=%t permit=%t paused=%t timer=%t), want (true, false, true, false)",
					stillRegistered,
					hasPermit,
					paused,
					timerActive,
				)
			}
			if got := reopenStarts.Load(); got != quotaGateMaxRefusals {
				t.Fatalf("reopen start count = %d, want %d", got, quotaGateMaxRefusals)
			}
			waitInfo, okWait, err := h.manager.QuotaWaitForSession(ctx, sess.ID)
			if err != nil || !okWait || waitInfo == nil ||
				waitInfo.State != QuotaWaitStateAttemptsEnded || !waitInfo.MessageWaiting {
				t.Fatalf("QuotaWaitForSession at limit = (%+v, %t, %v), want attempts_ended with message",
					waitInfo, okWait, err)
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("wait rows at crash limit = (%+v, %v), want 1 preserved queued row", rows, err)
			}
			if hasNotSentMarker(t, ctx, h.manager, sess.ID) {
				t.Fatal("unexpected Not sent marker after crash reopen limit")
			}
			clock.Advance(10 * time.Minute)
			if got := reopenStarts.Load(); got != quotaGateMaxRefusals {
				t.Fatalf("reopen start count after advancing clock = %d, want %d", got, quotaGateMaxRefusals)
			}
		},
	)

	t.Run(
		"Should cancel quota wait when operator stop arrives during crash finalization before row settlement",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var promptCalls atomic.Int32
			h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "op-stop-before-settle", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-op-before-settle", SessionID: sess.ID,
				MessageID: store.QuotaWaitMessageID("t-op-before-settle"),
				Text:      "operator prompt during crash", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-op-before-settle",
					UserTurnID: "t-op-before-settle", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			// Crash puts the session in StateStopping with CauseProcessExited; operator stop arrives before settlement.
			sess.setStopCause(CauseProcessExited)
			if err := sess.beginStopping(now); err != nil {
				t.Fatalf("beginStopping() error = %v", err)
			}
			if _, _, err := sess.prepareStopWithIdleGuard(
				now, CauseUserRequested, "operator stop", false, stopActorHuman,
			); err != nil {
				t.Fatalf("prepareStopWithIdleGuard() error = %v", err)
			}
			if cause, _ := sess.stopCauseDetail(); cause != CauseProcessExited {
				t.Fatalf("stopCause = %v, want CauseProcessExited preserved", cause)
			}
			if isUnrequestedProcessExit(sess) {
				t.Fatal("isUnrequestedProcessExit() = true after operator stop request, want false")
			}

			if err := h.manager.settleQuotaWaitsOnStop(ctx, sess); err != nil {
				t.Fatalf("settleQuotaWaitsOnStop() error = %v", err)
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("wait rows after operator stop before settlement = (%+v, %v), want 0", rows, err)
			}
			if waitInfo, waiting, err := h.manager.QuotaWaitForSession(ctx, sess.ID); err != nil ||
				waiting || waitInfo != nil {
				t.Fatalf("QuotaWaitForSession = (%+v, %t, %v), want (nil, false, nil)", waitInfo, waiting, err)
			}

			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			h.manager.ProviderPoolChanged("claude")
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := promptCalls.Load(); got != 0 {
				t.Fatalf("promptCalls after pool open = %d, want 0", got)
			}
		},
	)

	t.Run(
		"Should cancel quota wait when operator stop arrives between crash settlement and exit reconciliation",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var promptCalls atomic.Int32
			h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "op-stop-between-settle-reconcile", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID:           "in-op-between",
				SessionID:    sess.ID,
				MessageID:    store.QuotaWaitMessageID("t-op-between"),
				Text:         "operator prompt before late stop",
				Mode:         store.SessionInputQueueModeQueue,
				HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-op-between",
					UserTurnID: "t-op-between", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			// Crash settles rows while still unrequested, so the wait row survives settleQuotaWaitsOnStop.
			sess.setStopCause(CauseProcessExited)
			if err := sess.beginStopping(now); err != nil {
				t.Fatalf("beginStopping() error = %v", err)
			}
			if err := h.manager.settleQuotaWaitsOnStop(ctx, sess); err != nil {
				t.Fatalf("settleQuotaWaitsOnStop() error = %v", err)
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 1 {
				t.Fatalf("wait rows right after crash settlement = (%+v, %v), want 1", rows, err)
			}

			// Operator stop arrives after settlement and before exit reconciliation; markStopped clears pendingStopActor.
			if _, _, err := sess.prepareStopWithIdleGuard(
				now, CauseUserRequested, "operator stop", false, stopActorHuman,
			); err != nil {
				t.Fatalf("prepareStopWithIdleGuard() error = %v", err)
			}
			if err := sess.markStopped(now); err != nil {
				t.Fatalf("markStopped() error = %v", err)
			}
			h.manager.reconcileQuotaWaitAfterStoppedFinalization(ctx, sess)

			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("wait rows after reconciliation with late operator stop = (%+v, %v), want 0", rows, err)
			}
			h.manager.quotaGate.mu.Lock()
			_, registered := h.manager.quotaGate.sessions[sess.ID]
			h.manager.quotaGate.mu.Unlock()
			if registered {
				t.Fatal("session registered in quota gate despite late operator stop")
			}
			if waitInfo, waiting, err := h.manager.QuotaWaitForSession(ctx, sess.ID); err != nil ||
				waiting || waitInfo != nil {
				t.Fatalf("QuotaWaitForSession = (%+v, %t, %v), want (nil, false, nil)", waitInfo, waiting, err)
			}

			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			h.manager.ProviderPoolChanged("claude")
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := promptCalls.Load(); got != 0 {
				t.Fatalf("promptCalls after pool open = %d, want 0", got)
			}
		},
	)

	t.Run(
		"Should mark stale dispatching replay quota wait as Not sent on RecoverStaleInputDispatches",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "stale-dispatch-replay", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-stale-dispatch", SessionID: sess.ID,
				MessageID: store.QuotaWaitMessageID("t-stale-dispatch"),
				TurnID:    "turn-stale-ambiguous",
				Text:      "operator prompt lost in dispatch crash",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-stale-dispatch",
					UserTurnID: "t-stale-dispatch", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}
			claimed, found, err := db.ClaimNextSessionInput(ctx, sess.ID, now)
			if err != nil || !found {
				t.Fatalf("ClaimNextSessionInput() = (%t, %v), want (true, nil)", found, err)
			}
			// Durable RestartBoundary written before driver.Prompt makes the claim ambiguous.
			if err := h.manager.recordRestartBoundary(sess, promptRequest{
				turnID:   "turn-stale-ambiguous",
				delivery: PromptDeliveryNormal,
			}); err != nil {
				t.Fatalf("recordRestartBoundary() error = %v", err)
			}

			// Shut down the manager and recover on a fresh Manager where sess is NOT in active memory
			// so RecoverStaleInputDispatches exercises the real nil-session boot storage path.
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
			); err != nil {
				t.Fatalf("StopWithCause(shutdown) error = %v", err)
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
			cleanupTestManager(t, restarted)
			if _, active := restarted.Get(sess.ID); active {
				t.Fatal("session must not be active in fresh manager before RecoverStaleInputDispatches")
			}

			failed, err := restarted.RecoverStaleInputDispatches(ctx)
			if err != nil || failed != 1 {
				t.Fatalf("RecoverStaleInputDispatches() = (%d, %v), want (1, nil)", failed, err)
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("pending waits after RecoverStaleInputDispatches = (%+v, %v), want 0", rows, err)
			}
			// Assert RecoverStaleInputDispatches itself emitted the first Not sent marker.
			if got := countQuotaNotSentMarkers(
				t,
				restarted,
				sess.ID,
				"in-stale-dispatch",
				"t-stale-dispatch",
			); got != 1 {
				t.Fatalf("Not sent marker count after RecoverStaleInputDispatches = %d, want 1", got)
			}
			// Re-emitting for the same entry must be idempotent (deterministic event ID).
			restarted.emitQuotaReplayNotSentMarker(ctx, nil, sess.ID, &claimed)
			if got := countQuotaNotSentMarkers(
				t,
				restarted,
				sess.ID,
				"in-stale-dispatch",
				"t-stale-dispatch",
			); got != 1 {
				t.Fatalf("Not sent marker count after re-emit = %d, want 1", got)
			}
		},
	)

	t.Run(
		"Should restore provably unsent dispatching quota waits to queued and fail non-quota dispatches",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sReplay, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "unsent-dispatch-replay", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(replay) error = %v", err)
			}
			sContinue, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "unsent-dispatch-continue", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(continue) error = %v", err)
			}
			sPlain, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "stale-dispatch-plain", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(plain) error = %v", err)
			}

			replayNotBefore := now.Add(2 * time.Minute)
			replayWait := &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-replay-src",
				UserTurnID: "t-replay-src", Provider: "claude", RouteID: "r1",
				WaitStartedAt: now, RefusedAt: now, Attempt: 2, NotBefore: &replayNotBefore,
			}
			replayInsert, err := h.manager.buildReplayQuotaWaitInsert(
				sReplay.ID, 0, nil, "operator prompt before crash", TurnSourceUser, replayWait, now,
			)
			if err != nil || replayInsert.TurnID == "" || replayInsert.TurnID == replayWait.SourceTurnID {
				t.Fatalf("buildReplayQuotaWaitInsert() = (%q, %v), want distinct TurnID", replayInsert.TurnID, err)
			}
			replayInsert.ID = "in-unsent-replay"

			retryInsert, err := h.manager.buildQuotaWaitRetryInsert(sReplay.ID, &queuedInput{
				text:         "operator prompt before crash",
				humanIngress: true,
				originClass:  store.SessionInputOriginClassHuman,
			}, replayWait, now)
			if err != nil || retryInsert.TurnID == "" || retryInsert.TurnID == replayWait.SourceTurnID {
				t.Fatalf("buildQuotaWaitRetryInsert() = (%q, %v), want distinct TurnID", retryInsert.TurnID, err)
			}

			continueWait := &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "t-cont-src",
				Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 3,
			}
			continueInsert, err := h.manager.buildContinueQuotaWaitInsert(
				sContinue.ID, 0, nil, continueWait, now,
			)
			if err != nil || continueInsert.TurnID == "" || continueInsert.TurnID == continueWait.SourceTurnID {
				t.Fatalf("buildContinueQuotaWaitInsert() = (%q, %v), want distinct TurnID",
					continueInsert.TurnID, err)
			}
			continueInsert.ID = "in-unsent-continue"

			if _, _, err := db.EnqueueQuotaWaitInput(ctx, replayInsert); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(replay) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sReplay.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(replay) = (%t, %v), want (true, nil)", found, err)
			}
			// A later queued message must stay behind the restored replay wait row.
			if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "in-later-queued", QueueCap: 32, SessionID: sReplay.ID,
				Text: "follow-up message",
				Mode: store.SessionInputQueueModeQueue, HumanIngress: true, Now: now.Add(time.Minute),
			}); err != nil {
				t.Fatalf("EnqueueSessionInput(later) error = %v", err)
			}
			// Prior turn RestartBoundary does not mark the new target TurnID ambiguous.
			if err := h.manager.recordRestartBoundary(sReplay, promptRequest{
				turnID: "t-replay-src", delivery: PromptDeliveryNormal,
			}); err != nil {
				t.Fatalf("recordRestartBoundary(replay src) error = %v", err)
			}

			if _, _, err := db.EnqueueQuotaWaitInput(ctx, continueInsert); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(continue) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sContinue.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(continue) = (%t, %v), want (true, nil)", found, err)
			}
			if err := h.manager.recordRestartBoundary(sContinue, promptRequest{
				turnID: "t-cont-src", delivery: PromptDeliveryNormal,
			}); err != nil {
				t.Fatalf("recordRestartBoundary(continue src) error = %v", err)
			}

			if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "in-plain-dispatching", QueueCap: 32, SessionID: sPlain.ID,
				Text: "ordinary message",
				Mode: store.SessionInputQueueModeQueue, HumanIngress: true, Now: now,
			}); err != nil {
				t.Fatalf("EnqueueSessionInput(plain) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sPlain.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(plain) = (%t, %v), want (true, nil)", found, err)
			}

			for _, sess := range []*Session{sReplay, sContinue, sPlain} {
				if err := h.manager.StopWithCause(
					WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
				); err != nil {
					t.Fatalf("StopWithCause(%s) error = %v", sess.ID, err)
				}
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
			cleanupTestManager(t, restarted)

			failed, err := restarted.RecoverStaleInputDispatches(ctx)
			if err != nil || failed != 1 {
				t.Fatalf("RecoverStaleInputDispatches() = (%d, %v), want (1, nil)", failed, err)
			}

			if plainRows, err := db.ListPendingSessionInputs(ctx, sPlain.ID); err != nil || len(plainRows) != 0 {
				t.Fatalf("plain pending inputs after recovery = (%+v, %v), want 0", plainRows, err)
			}

			replayRows, err := db.ListPendingSessionInputs(ctx, sReplay.ID)
			if err != nil || len(replayRows) != 2 {
				t.Fatalf("replay pending inputs after recovery = (%+v, %v), want 2", replayRows, err)
			}
			restoredReplay := replayRows[0]
			if restoredReplay.ID != "in-unsent-replay" ||
				restoredReplay.Status != store.SessionInputQueueStatusQueued ||
				restoredReplay.TurnID != replayInsert.TurnID ||
				restoredReplay.QuotaWait == nil ||
				restoredReplay.QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay ||
				restoredReplay.QuotaWait.Attempt != 2 ||
				restoredReplay.QuotaWait.NotBefore == nil ||
				!restoredReplay.QuotaWait.NotBefore.Equal(replayNotBefore) {
				t.Fatalf("restored replay row = %+v, want queued attempt 2 with preserved wait and TurnID",
					restoredReplay)
			}
			if replayRows[1].ID != "in-later-queued" {
				t.Fatalf("second queued row = %q, want in-later-queued after restored replay", replayRows[1].ID)
			}
			if got := countQuotaNotSentMarkers(t, restarted, sReplay.ID, "", ""); got != 0 {
				t.Fatalf("restored replay Not sent marker count = %d, want 0", got)
			}

			continueRows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sContinue.ID)
			if err != nil || len(continueRows) != 1 {
				t.Fatalf("continue pending waits after recovery = (%+v, %v), want 1", continueRows, err)
			}
			restoredContinue := continueRows[0]
			if restoredContinue.ID != "in-unsent-continue" ||
				restoredContinue.Status != store.SessionInputQueueStatusQueued ||
				restoredContinue.TurnID != continueInsert.TurnID ||
				restoredContinue.QuotaWait == nil ||
				restoredContinue.QuotaWait.Mode != store.SessionInputQuotaWaitModeContinue ||
				restoredContinue.QuotaWait.Attempt != 3 {
				t.Fatalf("restored continue row = %+v, want queued attempt 3 with preserved TurnID",
					restoredContinue)
			}
			if got := countQuotaNotSentMarkers(t, restarted, sContinue.ID, "", ""); got != 0 {
				t.Fatalf("restored continue Not sent marker count = %d, want 0", got)
			}

			restarted.recoverQuotaWaitSessionsForBoot(ctx)
			restarted.quotaGate.mu.Lock()
			_, replayRegistered := restarted.quotaGate.sessions[sReplay.ID]
			_, continueRegistered := restarted.quotaGate.sessions[sContinue.ID]
			restarted.quotaGate.mu.Unlock()
			if !replayRegistered || !continueRegistered {
				t.Fatalf("quotaGate boot registration = (replay=%t, continue=%t), want (true, true)",
					replayRegistered, continueRegistered)
			}
		},
	)

	t.Run(
		"Should fail ambiguous dispatching quota waits with Not sent and keep unreadable or failed-list rows dispatching",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sContBoundary, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ambiguous-cont-boundary", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(cont-boundary) error = %v", err)
			}
			sReplayEvent, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ambiguous-replay-event", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(replay-event) error = %v", err)
			}
			sReplayLegacy, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ambiguous-replay-legacy", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(replay-legacy) error = %v", err)
			}
			sMetaErr, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "unreadable-meta-replay", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(meta-err) error = %v", err)
			}
			sEventsErr, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "unreadable-events-replay", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(events-err) error = %v", err)
			}

			// 1. Continue row with durable RestartBoundary -> ambiguous, failed without Not sent marker.
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-cont-boundary", SessionID: sContBoundary.ID,
				MessageID: store.QuotaWaitMessageID("t-cont-boundary-src"),
				TurnID:    "turn-cont-boundary",
				Text:      quotaContinuePromptHeader,
				Mode:      store.SessionInputQueueModeQueue,
				OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{
					RunID: "run-cont-boundary", Metadata: quotaContinueTestMetadata(t),
				},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "t-cont-boundary-src",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(cont-boundary) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sContBoundary.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(cont-boundary) = (%t, %v), want (true, nil)", found, err)
			}
			if err := h.manager.recordRestartBoundary(sContBoundary, promptRequest{
				turnID: "turn-cont-boundary", delivery: PromptDeliveryNormal,
			}); err != nil {
				t.Fatalf("recordRestartBoundary(cont-boundary) error = %v", err)
			}

			// 2. Replay row with a persisted SessionEvent for entry.TurnID -> ambiguous, failed + Not sent.
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-replay-event", SessionID: sReplayEvent.ID,
				MessageID: store.QuotaWaitMessageID("t-replay-event-src"),
				TurnID:    "turn-replay-event",
				Text:      "operator prompt with recorded turn event",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-replay-event-src",
					UserTurnID: "t-replay-event-src", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(replay-event) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sReplayEvent.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(replay-event) = (%t, %v), want (true, nil)", found, err)
			}
			if err := h.manager.recordRestartBoundary(sReplayEvent, promptRequest{
				turnID: "t-replay-event-src", delivery: PromptDeliveryNormal,
			}); err != nil {
				t.Fatalf("recordRestartBoundary(replay-event src) error = %v", err)
			}
			if _, _, err := h.manager.appendDurableSessionEvent(ctx, sReplayEvent.ID, store.SessionEvent{
				ID: "ev-replay-event", SessionID: sReplayEvent.ID, TurnID: "turn-replay-event",
				Type: acp.EventTypeSyntheticReentry, AgentName: "coder", Content: "{}", Timestamp: now,
			}); err != nil {
				t.Fatalf("appendDurableSessionEvent(replay-event) error = %v", err)
			}

			// 3. Legacy/unlinked replay row with empty TurnID -> ambiguous, failed + Not sent.
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-replay-legacy", SessionID: sReplayLegacy.ID,
				MessageID: store.QuotaWaitMessageID("t-replay-legacy-src"),
				Text:      "legacy unlinked operator prompt",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-replay-legacy-src",
					UserTurnID: "t-replay-legacy-src", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(replay-legacy) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sReplayLegacy.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(replay-legacy) = (%t, %v), want (true, nil)", found, err)
			}

			// 4. Replay row with distinct TurnID and unreadable session metadata -> retried, kept dispatching.
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-meta-err", SessionID: sMetaErr.ID,
				MessageID: store.QuotaWaitMessageID("t-meta-err-src"),
				TurnID:    "turn-meta-err",
				Text:      "operator prompt with unreadable meta",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-meta-err-src",
					UserTurnID: "t-meta-err-src", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(meta-err) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sMetaErr.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(meta-err) = (%t, %v), want (true, nil)", found, err)
			}

			// 4b. Replay row with distinct TurnID and unreadable events store -> retried, kept dispatching.
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-events-err", SessionID: sEventsErr.ID,
				MessageID: store.QuotaWaitMessageID("t-events-err-src"),
				TurnID:    "turn-events-err",
				Text:      "operator prompt with unreadable events",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-events-err-src",
					UserTurnID: "t-events-err-src", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(events-err) error = %v", err)
			}
			if _, found, err := db.ClaimNextSessionInput(ctx, sEventsErr.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(events-err) = (%t, %v), want (true, nil)", found, err)
			}

			for _, sess := range []*Session{sContBoundary, sReplayEvent, sReplayLegacy, sMetaErr, sEventsErr} {
				if err := h.manager.StopWithCause(
					WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
				); err != nil {
					t.Fatalf("StopWithCause(%s) error = %v", sess.ID, err)
				}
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
			cleanupTestManager(t, restarted)
			var metaAttempts, eventsAttempts atomic.Int32
			restarted.readSessionMeta = func(path string) (store.SessionMeta, error) {
				if strings.Contains(path, sMetaErr.ID) {
					metaAttempts.Add(1)
					return store.SessionMeta{}, errors.New("meta read failed")
				}
				return store.ReadSessionMeta(path)
			}
			origOpenQueryStore := restarted.openQueryStore
			restarted.openQueryStore = func(
				qCtx context.Context,
				owner store.SessionDBOwner,
				path string,
			) (EventReadCloser, error) {
				if strings.Contains(path, sEventsErr.ID) {
					eventsAttempts.Add(1)
					return nil, errors.New("events read failed")
				}
				return origOpenQueryStore(qCtx, owner, path)
			}

			failed, err := restarted.RecoverStaleInputDispatches(ctx)
			if err == nil || failed != 3 {
				t.Fatalf("RecoverStaleInputDispatches() = (%d, %v), want (3, non-nil error)", failed, err)
			}
			if got := metaAttempts.Load(); got != staleQuotaWaitRetryAttempts {
				t.Fatalf("meta read attempts = %d, want %d", got, staleQuotaWaitRetryAttempts)
			}
			if got := eventsAttempts.Load(); got != staleQuotaWaitRetryAttempts {
				t.Fatalf("events read attempts = %d, want %d", got, staleQuotaWaitRetryAttempts)
			}
			for _, id := range []string{sContBoundary.ID, sReplayEvent.ID, sReplayLegacy.ID} {
				if rows, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, id); qErr != nil || len(rows) != 0 {
					t.Fatalf("pending waits for %s after ambiguous recovery = (%+v, %v), want 0", id, rows, qErr)
				}
			}
			for _, tc := range []struct {
				label, sessionID, entryID string
			}{
				{"meta_read_error", sMetaErr.ID, "in-meta-err"},
				{"events_read_error", sEventsErr.ID, "in-events-err"},
			} {
				rows, qErr := db.ListPendingQuotaWaitInputsForSession(ctx, tc.sessionID)
				if qErr != nil || len(rows) != 1 || rows[0].ID != tc.entryID ||
					rows[0].Status != store.SessionInputQueueStatusDispatching {
					t.Fatalf("unreadable %s row = (%+v, %v), want kept dispatching", tc.label, rows, qErr)
				}
			}
			restarted.readSessionMeta = nil
			restarted.openQueryStore = origOpenQueryStore
			if got := countQuotaNotSentMarkers(t, restarted, sContBoundary.ID, "", ""); got != 0 {
				t.Fatalf("ambiguous continue Not sent marker count = %d, want 0", got)
			}
			if got := countQuotaNotSentMarkers(
				t, restarted, sReplayEvent.ID, "in-replay-event", "t-replay-event-src",
			); got != 1 {
				t.Fatalf("event-backed replay Not sent marker count = %d, want 1", got)
			}
			if got := countQuotaNotSentMarkers(
				t, restarted, sReplayLegacy.ID, "in-replay-legacy", "t-replay-legacy-src",
			); got != 1 {
				t.Fatalf("legacy unlinked replay Not sent marker count = %d, want 1", got)
			}
			if got := countQuotaNotSentMarkers(t, restarted, sMetaErr.ID, "", ""); got != 0 {
				t.Fatalf("unreadable meta Not sent marker count = %d, want 0", got)
			}
			if got := countQuotaNotSentMarkers(t, restarted, sEventsErr.ID, "", ""); got != 0 {
				t.Fatalf("unreadable events Not sent marker count = %d, want 0", got)
			}

			// 5. Persistent AllPendingQuotaWaits read error retries and returns error BEFORE FailStaleDispatches,
			// so neither the quota wait row nor any plain stale row is failed.
			hQueue, dbQueue := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, hQueue.manager)
			sQueueErr, err := hQueue.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "queue-read-err-replay", Workspace: hQueue.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(queue-err) error = %v", err)
			}
			sPlainQueueErr, err := hQueue.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "queue-read-err-plain", Workspace: hQueue.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(plain-queue-err) error = %v", err)
			}
			if _, _, err := dbQueue.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-queue-err", SessionID: sQueueErr.ID,
				MessageID: store.QuotaWaitMessageID("t-queue-err-src"),
				TurnID:    "turn-queue-err",
				Text:      "operator prompt when wait list fails",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-queue-err-src",
					UserTurnID: "t-queue-err-src", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(queue-err) error = %v", err)
			}
			if _, found, err := dbQueue.ClaimNextSessionInput(ctx, sQueueErr.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(queue-err) = (%t, %v), want (true, nil)", found, err)
			}
			if _, _, err := dbQueue.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "in-plain-queue-err", QueueCap: 32, SessionID: sPlainQueueErr.ID,
				Text: "plain input while wait list fails", Mode: store.SessionInputQueueModeQueue,
				HumanIngress: true, Now: now,
			}); err != nil {
				t.Fatalf("EnqueueSessionInput(plain-queue-err) error = %v", err)
			}
			if _, found, err := dbQueue.ClaimNextSessionInput(ctx, sPlainQueueErr.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(plain-queue-err) = (%t, %v), want (true, nil)", found, err)
			}
			for _, sess := range []*Session{sQueueErr, sPlainQueueErr} {
				if err := hQueue.manager.StopWithCause(
					WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
				); err != nil {
					t.Fatalf("StopWithCause(%s) error = %v", sess.ID, err)
				}
			}
			if err := hQueue.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown(queue-err) error = %v", err)
			}

			var listErrAttempts atomic.Int32
			restartedQueueErr := newManagerWithHarness(t, hQueue,
				WithSessionCatalog(dbQueue),
				WithSessionInputQueueStore(&failingQuotaWaitInputStore{
					GlobalDB: dbQueue,
					allPendingWaitsHook: func() error {
						listErrAttempts.Add(1)
						return errors.New("queue read error")
					},
				}),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			cleanupTestManager(t, restartedQueueErr)
			failedQueueErr, err := restartedQueueErr.RecoverStaleInputDispatches(ctx)
			if err == nil || failedQueueErr != 0 {
				t.Fatalf("RecoverStaleInputDispatches(queue read err) = (%d, %v), want (0, non-nil error)",
					failedQueueErr, err)
			}
			if got := listErrAttempts.Load(); got != staleQuotaWaitRetryAttempts {
				t.Fatalf("AllPendingQuotaWaits attempts = %d, want %d", got, staleQuotaWaitRetryAttempts)
			}
			if rows, qErr := dbQueue.ListPendingQuotaWaitInputsForSession(ctx, sQueueErr.ID); qErr != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusDispatching {
				t.Fatalf("quota wait after persistent list error = (%+v, %v), want kept dispatching", rows, qErr)
			}
			if rows, qErr := dbQueue.ListPendingSessionInputs(ctx, sPlainQueueErr.ID); qErr != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusDispatching {
				t.Fatalf("plain input after persistent list error = (%+v, %v), want kept dispatching", rows, qErr)
			}
			if got := countQuotaNotSentMarkers(t, restartedQueueErr, sQueueErr.ID, "", ""); got != 0 {
				t.Fatalf("persistent list error Not sent marker count = %d, want 0", got)
			}
		},
	)

	t.Run(
		"Should retry transient release and list errors and skip only persistent release failures on stale dispatch recovery",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			router := newBoundTestProxyRouter("claude", "r1")

			// (a) One failed Release followed by success restores the provably unsent replay and settles plain rows.
			hRetry, dbRetry := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, hRetry.manager)
			sRetryReplay, err := hRetry.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "transient-release-replay", Workspace: hRetry.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(transient-release-replay) error = %v", err)
			}
			sRetryPlain, err := hRetry.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "transient-release-plain", Workspace: hRetry.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(transient-release-plain) error = %v", err)
			}
			if _, _, err := dbRetry.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-retry-release", SessionID: sRetryReplay.ID,
				MessageID: store.QuotaWaitMessageID("t-retry-release-src"),
				TurnID:    "turn-retry-release",
				Text:      "operator prompt survives transient release error",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-retry-release-src",
					UserTurnID: "t-retry-release-src", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 2,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(retry-release) error = %v", err)
			}
			if _, found, err := dbRetry.ClaimNextSessionInput(ctx, sRetryReplay.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(retry-release) = (%t, %v), want (true, nil)", found, err)
			}
			if _, _, err := dbRetry.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "in-retry-plain", QueueCap: 32, SessionID: sRetryPlain.ID,
				Text: "plain stale input", Mode: store.SessionInputQueueModeQueue,
				HumanIngress: true, Now: now,
			}); err != nil {
				t.Fatalf("EnqueueSessionInput(retry-plain) error = %v", err)
			}
			if _, found, err := dbRetry.ClaimNextSessionInput(ctx, sRetryPlain.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(retry-plain) = (%t, %v), want (true, nil)", found, err)
			}
			for _, sess := range []*Session{sRetryReplay, sRetryPlain} {
				if err := hRetry.manager.StopWithCause(
					WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
				); err != nil {
					t.Fatalf("StopWithCause(%s) error = %v", sess.ID, err)
				}
			}
			if err := hRetry.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown(retry) error = %v", err)
			}

			var transientListAttempts, transientReleaseAttempts atomic.Int32
			restartedRetry := newManagerWithHarness(t, hRetry,
				WithSessionCatalog(dbRetry),
				WithSessionInputQueueStore(&failingQuotaWaitInputStore{
					GlobalDB: dbRetry,
					allPendingWaitsHook: func() error {
						if transientListAttempts.Add(1) == 1 {
							return errors.New("transient list error")
						}
						return nil
					},
					releaseHook: func(_, entryID string) error {
						if entryID == "in-retry-release" && transientReleaseAttempts.Add(1) == 1 {
							return errors.New("transient release error")
						}
						return nil
					},
				}),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			cleanupTestManager(t, restartedRetry)
			failedRetry, err := restartedRetry.RecoverStaleInputDispatches(ctx)
			if err != nil || failedRetry != 1 {
				t.Fatalf("RecoverStaleInputDispatches(transient retry) = (%d, %v), want (1, nil)",
					failedRetry, err)
			}
			if got := transientListAttempts.Load(); got != 2 {
				t.Fatalf("transient list attempts = %d, want 2", got)
			}
			if got := transientReleaseAttempts.Load(); got != 2 {
				t.Fatalf("transient release attempts = %d, want 2", got)
			}
			restoredRows, err := dbRetry.ListPendingQuotaWaitInputsForSession(ctx, sRetryReplay.ID)
			if err != nil || len(restoredRows) != 1 ||
				restoredRows[0].Status != store.SessionInputQueueStatusQueued ||
				restoredRows[0].QuotaWait == nil || restoredRows[0].QuotaWait.Attempt != 2 {
				t.Fatalf("restored replay row after transient retry = (%+v, %v), want queued attempt 2",
					restoredRows, err)
			}
			if plainRows, err := dbRetry.ListPendingSessionInputs(
				ctx,
				sRetryPlain.ID,
			); err != nil ||
				len(plainRows) != 0 {
				t.Fatalf("plain rows after transient retry = (%+v, %v), want 0", plainRows, err)
			}
			if got := countQuotaNotSentMarkers(t, restartedRetry, sRetryReplay.ID, "", ""); got != 0 {
				t.Fatalf("transient retry Not sent marker count = %d, want 0", got)
			}

			// (b) Persistent release failure keeps ONLY that row dispatching without Not sent while other rows settle.
			hSkip, dbSkip := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, hSkip.manager)
			sReleaseFail, err := hSkip.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "persistent-release-fail", Workspace: hSkip.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(release-fail) error = %v", err)
			}
			sReleaseOK, err := hSkip.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "persistent-release-ok", Workspace: hSkip.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(release-ok) error = %v", err)
			}
			sAmbiguous, err := hSkip.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "persistent-release-ambiguous", Workspace: hSkip.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(ambiguous) error = %v", err)
			}
			sPlain, err := hSkip.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "persistent-release-plain", Workspace: hSkip.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(plain) error = %v", err)
			}

			for _, item := range []struct {
				id, sessionID, srcTurn, turnID string
			}{
				{"in-release-fail", sReleaseFail.ID, "t-rel-fail-src", "turn-rel-fail"},
				{"in-release-ok", sReleaseOK.ID, "t-rel-ok-src", "turn-rel-ok"},
				{"in-release-ambiguous", sAmbiguous.ID, "t-rel-amb-src", ""},
			} {
				if _, _, err := dbSkip.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
					ID: item.id, SessionID: item.sessionID,
					MessageID: store.QuotaWaitMessageID(item.srcTurn),
					TurnID:    item.turnID,
					Text:      "operator prompt " + item.id,
					Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
					QuotaWait: &store.SessionInputQuotaWait{
						Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: item.srcTurn,
						UserTurnID: item.srcTurn, Provider: "claude", RouteID: "r1",
						WaitStartedAt: now, RefusedAt: now, Attempt: 1,
					},
					Now: now,
				}); err != nil {
					t.Fatalf("EnqueueQuotaWaitInput(%s) error = %v", item.id, err)
				}
				if _, found, err := dbSkip.ClaimNextSessionInput(ctx, item.sessionID, now); err != nil || !found {
					t.Fatalf("ClaimNextSessionInput(%s) = (%t, %v), want (true, nil)", item.id, found, err)
				}
			}
			if _, _, err := dbSkip.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "in-skip-plain", QueueCap: 32, SessionID: sPlain.ID,
				Text: "plain stale row", Mode: store.SessionInputQueueModeQueue,
				HumanIngress: true, Now: now,
			}); err != nil {
				t.Fatalf("EnqueueSessionInput(skip-plain) error = %v", err)
			}
			if _, found, err := dbSkip.ClaimNextSessionInput(ctx, sPlain.ID, now); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput(skip-plain) = (%t, %v), want (true, nil)", found, err)
			}
			for _, sess := range []*Session{sReleaseFail, sReleaseOK, sAmbiguous, sPlain} {
				if err := hSkip.manager.StopWithCause(
					WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
				); err != nil {
					t.Fatalf("StopWithCause(%s) error = %v", sess.ID, err)
				}
			}
			if err := hSkip.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown(skip) error = %v", err)
			}

			var persistentReleaseAttempts atomic.Int32
			restartedSkip := newManagerWithHarness(t, hSkip,
				WithSessionCatalog(dbSkip),
				WithSessionInputQueueStore(&failingQuotaWaitInputStore{
					GlobalDB: dbSkip,
					releaseHook: func(_, entryID string) error {
						if entryID == "in-release-fail" {
							persistentReleaseAttempts.Add(1)
							return errors.New("persistent release failure")
						}
						return nil
					},
				}),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			cleanupTestManager(t, restartedSkip)
			failedSkip, err := restartedSkip.RecoverStaleInputDispatches(ctx)
			if err == nil || failedSkip != 2 {
				t.Fatalf("RecoverStaleInputDispatches(persistent release err) = (%d, %v), want (2, non-nil error)",
					failedSkip, err)
			}
			if got := persistentReleaseAttempts.Load(); got != staleQuotaWaitRetryAttempts {
				t.Fatalf("persistent release attempts = %d, want %d", got, staleQuotaWaitRetryAttempts)
			}
			if rows, qErr := dbSkip.ListPendingQuotaWaitInputsForSession(ctx, sReleaseFail.ID); qErr != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusDispatching {
				t.Fatalf("failed-release row = (%+v, %v), want kept dispatching", rows, qErr)
			}
			if rows, qErr := dbSkip.ListPendingQuotaWaitInputsForSession(ctx, sReleaseOK.ID); qErr != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("succeeded-release row = (%+v, %v), want restored queued", rows, qErr)
			}
			if rows, qErr := dbSkip.ListPendingQuotaWaitInputsForSession(ctx, sAmbiguous.ID); qErr != nil ||
				len(rows) != 0 {
				t.Fatalf("ambiguous row after partial release failure = (%+v, %v), want failed (0 pending)", rows, qErr)
			}
			if rows, qErr := dbSkip.ListPendingSessionInputs(ctx, sPlain.ID); qErr != nil || len(rows) != 0 {
				t.Fatalf("plain row after partial release failure = (%+v, %v), want failed (0 pending)", rows, qErr)
			}
			if got := countQuotaNotSentMarkers(t, restartedSkip, sReleaseFail.ID, "", ""); got != 0 {
				t.Fatalf("failed-release Not sent marker count = %d, want 0", got)
			}
			if got := countQuotaNotSentMarkers(t, restartedSkip, sReleaseOK.ID, "", ""); got != 0 {
				t.Fatalf("succeeded-release Not sent marker count = %d, want 0", got)
			}
			if got := countQuotaNotSentMarkers(
				t, restartedSkip, sAmbiguous.ID, "in-release-ambiguous", "t-rel-amb-src",
			); got != 1 {
				t.Fatalf("ambiguous row Not sent marker count = %d, want 1", got)
			}
		},
	)

	t.Run(
		"Should hold a wait while its workspace is unreadable at boot and release it after a retry [O-05]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "unreadable-config-boot", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-unreadable-cont", SessionID: sess.ID,
				MessageID: store.QuotaWaitMessageID("t-unreadable-cont"),
				TurnID:    "turn-unreadable-cont",
				Text:      "continue work", Mode: store.SessionInputQueueModeQueue,
				OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{
					RunID: "run-unreadable-cont", Metadata: quotaContinueTestMetadata(t),
				},
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "t-unreadable-cont",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
			); err != nil {
				t.Fatalf("StopWithCause(shutdown) error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			var logs bytes.Buffer
			var resolveFailures atomic.Int32
			h.resolver.mu.Lock()
			h.resolver.resolveHook = func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				resolveFailures.Add(1)
				return workspacepkg.ResolvedWorkspace{}, errors.New("corrupt config.toml")
			}
			h.resolver.mu.Unlock()
			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
				WithLogger(slog.New(slog.NewTextHandler(&logs, nil))),
			)
			restarted.quotaBootScan.retryInitial = time.Hour
			cleanupTestManager(t, restarted)

			restarted.recoverQuotaWaitSessionsForBoot(ctx)

			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 1 {
				t.Fatalf("continue row after unreadable config boot = (%+v, %v), want 1 preserved", rows, err)
			}
			info, waiting, err := restarted.QuotaWaitForSession(ctx, sess.ID)
			if err != nil || !waiting || info.State != QuotaWaitStateWaiting {
				t.Fatalf("quota wait with unreadable config = (%+v, %t, %v), want waiting", info, waiting, err)
			}
			if !strings.Contains(logs.String(), "quota wait boot recovery is incomplete") ||
				!strings.Contains(logs.String(), "corrupt config.toml") {
				t.Fatalf("expected workspace resolution error log, got: %s", logs.String())
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			restarted.ProviderPoolChanged("claude")
			if err := restarted.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if _, live := restarted.Get(sess.ID); live {
				t.Fatal("session reopened despite unreadable workspace config at boot")
			}

			// The timer of the first retry is one hour away, so each pass runs from here.
			due := quotaBootScanDue{sessions: map[string]struct{}{sess.ID: {}}}
			failures := resolveFailures.Load()
			restarted.repeatQuotaBootScan(due, time.Hour)
			if resolveFailures.Load() == failures {
				t.Fatal("retry did not read the workspace again")
			}
			if _, live := restarted.Get(sess.ID); live {
				t.Fatal("session reopened while its workspace config was still unreadable")
			}
			h.resolver.mu.Lock()
			h.resolver.resolveHook = nil
			h.resolver.mu.Unlock()
			restarted.repeatQuotaBootScan(due, time.Hour)
			waitForCondition(t, "session reopens after its workspace is readable", func() bool {
				_, live := restarted.Get(sess.ID)
				return live
			})
		},
	)

	for _, tc := range []struct {
		name  string
		setup func(*failingQuotaWaitInputStore, *Manager, func() error)
	}{
		{"list of stopped sessions", func(s *failingQuotaWaitInputStore, _ *Manager, fail func() error) {
			s.listStoppedHook = fail
		}},
		{"wait row", func(s *failingQuotaWaitInputStore, _ *Manager, fail func() error) {
			s.pendingWaitsHook = func(string) error { return fail() }
		}},
		{"session metadata", func(_ *failingQuotaWaitInputStore, m *Manager, fail func() error) {
			read := m.readSessionMeta
			m.readSessionMeta = func(path string) (store.SessionMeta, error) {
				if err := fail(); err != nil {
					return store.SessionMeta{}, err
				}
				return read(path)
			}
		}},
	} {
		t.Run("Should replay a wait once after the "+tc.name+" was unreadable at boot [A-08]", func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			var replays atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				if req.Message == "message that waits" {
					replays.Add(1)
				}
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "unreadable-store-boot", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
			); err != nil {
				t.Fatalf("StopWithCause(shutdown) error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-unreadable-store", SessionID: sess.ID, TurnID: "turn-unreadable-replay",
				MessageID: store.QuotaWaitMessageID("t-unreadable-store"),
				Text:      "message that waits", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-unreadable-store",
					UserTurnID: "t-unreadable-store", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			var failures atomic.Int32
			var readable atomic.Bool
			fail := func() error {
				if readable.Load() {
					return nil
				}
				failures.Add(1)
				return errors.New("database is locked")
			}
			queue := &failingQuotaWaitInputStore{GlobalDB: db}
			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(queue),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			restarted.quotaBootScan.retryInitial = time.Millisecond
			cleanupTestManager(t, restarted)
			tc.setup(queue, restarted, fail)

			restarted.recoverQuotaWaitSessionsForBoot(ctx)
			waitForCondition(t, "boot scan fails again in the background", func() bool { return failures.Load() >= 3 })
			if _, live := restarted.Get(sess.ID); live || replays.Load() != 0 {
				t.Fatalf("session state before the store recovers = (live=%t replays=%d), want a stopped wait",
					live, replays.Load())
			}

			readable.Store(true)
			waitForCondition(t, "wait replays after the store recovers", func() bool {
				row, err := db.GetSessionInputQueueEntry(ctx, sess.ID, "in-unreadable-store")
				return err == nil && row.Status == store.SessionInputQueueStatusSent
			})
			if err := restarted.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := replays.Load(); got != 1 {
				t.Fatalf("replayed prompts = %d, want exactly 1", got)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		setup func(*failingQuotaWaitInputStore, *Manager, func() error)
	}{
		{"wait row", func(s *failingQuotaWaitInputStore, _ *Manager, fail func() error) {
			s.pendingWaitsHook = func(string) error { return fail() }
		}},
		{"session metadata", func(_ *failingQuotaWaitInputStore, m *Manager, fail func() error) {
			read := m.readSessionMeta
			m.readSessionMeta = func(path string) (store.SessionMeta, error) {
				if err := fail(); err != nil {
					return store.SessionMeta{}, err
				}
				return read(path)
			}
		}},
	} {
		t.Run(
			"Should replay a wait once after unrequested exit when the "+tc.name+" was unreadable [A-08]",
			func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
				clock := newTestQuotaClock(now)
				pools := newMutableTestProviderPools()
				pools.Set("claude", "", ProviderPoolState{
					Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
				})
				router := newBoundTestProxyRouter("claude", "r1")
				h, db := newQuotaTestHarness(t, clock, pools, router)
				cleanupTestManager(t, h.manager)

				var replays atomic.Int32
				h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					if req.Message == "message that waits" {
						replays.Add(1)
					}
					ch := make(chan acp.AgentEvent, 1)
					ch <- acp.AgentEvent{
						Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Timestamp: clock.Now(),
					}
					close(ch)
					return ch, nil
				}

				queue := &failingQuotaWaitInputStore{GlobalDB: db}
				mgr := newManagerWithHarness(t, h,
					WithSessionCatalog(db),
					WithSessionInputQueueStore(queue),
					WithNow(clock.Now),
					WithProviderPools(pools),
					WithProviderProxy(router),
				)
				mgr.quotaBootScan.retryInitial = time.Millisecond
				cleanupTestManager(t, mgr)

				sess, err := mgr.Create(ctx, new(CreateOpts{
					AgentName: "coder", Name: "unreadable-store-exit", Workspace: h.workspaceID,
				}))
				if err != nil {
					t.Fatalf("Create() error = %v", err)
				}
				proc := h.driver.lastProcess()
				if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
					ID: "in-unreadable-exit", SessionID: sess.ID, TurnID: "turn-unreadable-exit",
					MessageID: store.QuotaWaitMessageID("t-unreadable-exit"),
					Text:      "message that waits", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
					QuotaWait: &store.SessionInputQuotaWait{
						Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-unreadable-exit",
						UserTurnID: "t-unreadable-exit", Provider: "claude", RouteID: "r1",
						WaitStartedAt: now, RefusedAt: now, Attempt: 1,
					},
					Now: now,
				}); err != nil {
					t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
				}

				var failures atomic.Int32
				var readable atomic.Bool
				fail := func() error {
					if readable.Load() {
						return nil
					}
					failures.Add(1)
					return errors.New("database is locked")
				}
				tc.setup(queue, mgr, fail)

				proc.crash(errors.New("agent segfault"), "segfault")
				waitForCondition(t, "exit scan retry runs in background while unreadable", func() bool {
					_, live := mgr.Get(sess.ID)
					return !live && failures.Load() >= 3
				})
				mgr.quotaGate.mu.Lock()
				_, registered := mgr.quotaGate.sessions[sess.ID]
				mgr.quotaGate.mu.Unlock()
				if registered || replays.Load() != 0 {
					t.Fatalf("state before store recovers = (registered=%t replays=%d), want (false, 0)",
						registered, replays.Load())
				}

				readable.Store(true)
				waitForCondition(t, "wait replays after store recovers following crash", func() bool {
					row, err := db.GetSessionInputQueueEntry(ctx, sess.ID, "in-unreadable-exit")
					return err == nil && row.Status == store.SessionInputQueueStatusSent
				})
				if err := mgr.WaitForPromptDrains(ctx); err != nil {
					t.Fatalf("WaitForPromptDrains() error = %v", err)
				}
				if got := replays.Load(); got != 1 {
					t.Fatalf("replayed prompts = %d, want exactly 1", got)
				}
			},
		)
	}

	t.Run(
		"Should count fifth post-reopen exit after failed read and pause without sixth reopen [A-23]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var logs quotaLockedLogBuffer
			var failFifthExitRead atomic.Bool
			var failedReads atomic.Int32
			// The manager reads the hook from its goroutines, so it must exist before the manager does.
			// The hook reads mgr and sessionID only after failFifthExitRead publishes them.
			var mgr *Manager
			var sessionID string
			queue := &failingQuotaWaitInputStore{GlobalDB: db, pendingWaitsHook: func(id string) error {
				if !failFifthExitRead.Load() || id != sessionID {
					return nil
				}
				if _, live := mgr.Get(sessionID); !live &&
					!strings.Contains(logs.String(), "reconcile quota wait after process exit failed") {
					failedReads.Add(1)
					return errors.New("database is locked")
				}
				return nil
			}}
			mgr = newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(queue),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
				WithLogger(slog.New(slog.NewTextHandler(&logs, nil))),
			)
			mgr.quotaBootScan.retryInitial = time.Millisecond
			mgr.quotaGate.firstOutputTimeout = 20 * time.Millisecond
			mgr.quotaGate.staggerSpacing = 10 * time.Millisecond
			mgr.quotaGate.repeatWait = func(attempt int) time.Duration {
				if attempt <= 1 {
					return 0
				}
				return 10 * time.Millisecond
			}
			cleanupTestManager(t, mgr)

			sess, err := mgr.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "a23-fifth-exit-retry", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			sessionID = sess.ID
			initialProc := h.driver.lastProcess()
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-a23-exit", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-a23"),
				Text: "prompt across five crashes", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-a23",
					UserTurnID: "t-a23", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			initialProc.crash(errors.New("initial crash"), "initial-crash")
			waitForCondition(t, "initial crash registers session", func() bool {
				if _, live := mgr.Get(sess.ID); live {
					return false
				}
				mgr.quotaGate.mu.Lock()
				_, reg := mgr.quotaGate.sessions[sess.ID]
				mgr.quotaGate.mu.Unlock()
				return reg
			})

			var reopenStarts atomic.Int32
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				n := reopenStarts.Add(1)
				if n == quotaGateMaxRefusals {
					failFifthExitRead.Store(true)
				}
				acpSessionID := fmt.Sprintf("acp-a23-%d", sequence)
				if opts.ResumeSessionID != "" {
					acpSessionID = opts.ResumeSessionID
				}
				proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID)
				proc.crash(fmt.Errorf("reopen crash %d", n), fmt.Sprintf("crash-%d", n))
				return proc, nil
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			mgr.ProviderPoolChanged("claude")

			for want := 1; want < quotaGateMaxRefusals; want++ {
				waitForCondition(t, fmt.Sprintf("counted reopen crash %d", want), func() bool {
					if _, live := mgr.Get(sess.ID); live {
						return false
					}
					mgr.quotaGate.mu.Lock()
					defer mgr.quotaGate.mu.Unlock()
					return mgr.quotaGate.reopenFailures[sess.ID] == want
				})
				clock.Advance(time.Minute)
			}

			waitForCondition(t, "fifth crash counted via retry and session paused", func() bool {
				if _, live := mgr.Get(sess.ID); live {
					return false
				}
				mgr.quotaGate.mu.Lock()
				failures := mgr.quotaGate.reopenFailures[sess.ID]
				mgr.quotaGate.mu.Unlock()
				return failures == quotaGateMaxRefusals && mgr.quotaGateIsReopenPaused(sess.ID)
			})
			if failedReads.Load() < 1 {
				t.Fatalf("failedReads = %d, want >= 1", failedReads.Load())
			}
			if got := reopenStarts.Load(); got != quotaGateMaxRefusals {
				t.Fatalf("reopenStarts = %d, want %d (no sixth reopen)", got, quotaGateMaxRefusals)
			}
			clock.Advance(10 * time.Minute)
			if err := mgr.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := reopenStarts.Load(); got != quotaGateMaxRefusals {
				t.Fatalf("reopenStarts after advancing clock = %d, want %d", got, quotaGateMaxRefusals)
			}
			logText := logs.String()
			if !strings.Contains(logText, "reconcile quota wait after process exit failed") ||
				!strings.Contains(logText, "stopped automatic quota reopen timer after repeated failures") ||
				!strings.Contains(logText, "reopen crash 5") {
				t.Fatalf("expected retry + pause log with fifth exit cause, got: %s", logText)
			}

			// Dispatching rows in the retry path return without taking quotaReopen or counting.
			if _, found, err := db.ClaimNextSessionInput(ctx, sess.ID, clock.Now()); err != nil || !found {
				t.Fatalf("ClaimNextSessionInput() = (%t, %v), want (true, nil)", found, err)
			}
			mgr.quotaReopen.mark(sess.ID)
			if err := mgr.reconcileStoppedQuotaWaitExit(
				ctx,
				sess.ID,
				errors.New("dispatching-retry"),
				nil,
			); err != nil {
				t.Fatalf("reconcileStoppedQuotaWaitExit(dispatching) error = %v", err)
			}
			if !mgr.quotaReopen.take(sess.ID) {
				t.Fatal("reconcileStoppedQuotaWaitExit consumed quotaReopen for a dispatching row")
			}
		},
	)

	t.Run(
		"Should retry failed boot continue cancel under auto_continue false and keep replay row [A-24]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			ws, err := h.resolver.Resolve(ctx, h.workspaceID)
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			ws.Config.Session.Restart.AutoContinue = false
			h.resolver.upsert(&ws)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "a24-boot-cancel-retry", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-a24-cont", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-a24-cont"),
				Text: quotaContinuePromptHeader, Mode: store.SessionInputQueueModeQueue,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "t-a24-cont",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(continue) error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-a24-replay", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-a24-replay"),
				Text: "saved operator message", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-a24-replay",
					UserTurnID: "t-a24-replay", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now.Add(time.Second), RefusedAt: now.Add(time.Second), Attempt: 1,
				},
				Now: now.Add(time.Second),
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(replay) error = %v", err)
			}
			h.manager.BeginDaemonShutdown(true)
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
			); err != nil {
				t.Fatalf("StopWithCause(shutdown) error = %v", err)
			}
			waitForCondition(t, "session stopped for boot scan", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, sess.ID)
				return stErr == nil && info != nil && info.State == StateStopped
			})

			var cancelFailures atomic.Int32
			queue := &failingQuotaWaitInputStore{
				GlobalDB: db,
				cancelPendingWaitsHook: func(id, mode string) error {
					if id == sess.ID && mode == store.SessionInputQuotaWaitModeContinue &&
						cancelFailures.Add(1) == 1 {
						return errors.New("database is locked")
					}
					return nil
				},
			}
			var logs quotaLockedLogBuffer
			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(queue),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
				WithLogger(slog.New(slog.NewTextHandler(&logs, nil))),
			)
			restarted.quotaBootScan.retryInitial = time.Millisecond
			cleanupTestManager(t, restarted)

			restarted.recoverQuotaWaitSessionsForBoot(ctx)
			waitForCondition(t, "boot scan retry cancels continue row", func() bool {
				row, getErr := db.GetSessionInputQueueEntry(ctx, sess.ID, "in-a24-cont")
				return getErr == nil && row.Status == store.SessionInputQueueStatusCanceled
			})

			waits, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(waits) != 1 || waits[0].ID != "in-a24-replay" {
				t.Fatalf("pending waits after retry = (%+v, %v), want only in-a24-replay", waits, err)
			}
			if got := strings.Count(logs.String(), "automatic resume off"); got != 1 {
				t.Fatalf("automatic resume off log count = %d, want 1; logs:\n%s", got, logs.String())
			}
			// Repeating the scan does not duplicate the cancel log or drop the kept replay row.
			if _, err := restarted.scanStoppedQuotaWaits(
				ctx, quotaBootScanDue{sessions: map[string]struct{}{sess.ID: {}}}, true,
			); err != nil {
				t.Fatalf("repeat scanStoppedQuotaWaits() error = %v", err)
			}
			if got := strings.Count(logs.String(), "automatic resume off"); got != 1 {
				t.Fatalf("automatic resume off log count after repeat = %d, want 1", got)
			}
			if waits, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil ||
				len(waits) != 1 || waits[0].ID != "in-a24-replay" {
				t.Fatalf("pending waits after repeat scan = (%+v, %v), want in-a24-replay", waits, err)
			}
		},
	)

	t.Run(
		"Should preserve wait row on fatal non-process failure and enforce reopen limit [O-17]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			var replays, ownerReplays atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				switch req.Message {
				case "prompt before fatal transport error":
					replays.Add(1)
				case "prompt stopped by owner failure":
					ownerReplays.Add(1)
				}
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "o17-fatal-failed-keeps-wait", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-o17-fatal", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-o17"),
				Text: "prompt before fatal transport error", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-o17",
					UserTurnID: "t-o17", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			h.manager.stopSessionAfterFatalPromptFailure(
				ctx,
				sess,
				&store.SessionFailure{Kind: store.FailurePrompt, Summary: "transport handshake failed"},
				"transport handshake failed",
			)
			waitForCondition(t, "fatal prompt failure exit stops session and registers wait", func() bool {
				if _, live := h.manager.Get(sess.ID); live {
					return false
				}
				h.manager.quotaGate.mu.Lock()
				_, reg := h.manager.quotaGate.sessions[sess.ID]
				h.manager.quotaGate.mu.Unlock()
				return reg
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 1 {
				t.Fatalf("pending waits after fatal prompt failure = (%+v, %v), want 1 preserved", rows, err)
			}
			if got := countQuotaNotSentMarkers(t, h.manager, sess.ID, "", ""); got != 0 {
				t.Fatalf("Not sent markers after fatal prompt failure = %d, want 0", got)
			}

			// An owner stop with CauseFailed ends the wait and never reopens the session.
			sOwner, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "o17-owner-failed-ends-wait", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(sOwner) error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-o17-owner", SessionID: sOwner.ID, MessageID: store.QuotaWaitMessageID("t-o17-owner"),
				Text: "prompt stopped by owner failure", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-o17-owner",
					UserTurnID: "t-o17-owner", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(sOwner) error = %v", err)
			}
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sOwner.ID, CauseFailed, "automation owner recorded failure",
			); err != nil {
				t.Fatalf("StopWithCause(sOwner, CauseFailed) error = %v", err)
			}
			waitForCondition(t, "owner CauseFailed stops session", func() bool {
				_, live := h.manager.Get(sOwner.ID)
				return !live
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sOwner.ID); err != nil || len(rows) != 0 {
				t.Fatalf("pending waits after owner CauseFailed = (%+v, %v), want 0", rows, err)
			}
			h.manager.quotaGate.mu.Lock()
			_, ownerRegistered := h.manager.quotaGate.sessions[sOwner.ID]
			h.manager.quotaGate.mu.Unlock()
			if ownerRegistered {
				t.Fatal("owner CauseFailed stop left session registered in quotaGate")
			}

			// Fifth fatal prompt failure after a reopen still pauses automatic reopens.
			sLimit, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "o17-limit", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(sLimit) error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-o17-limit", SessionID: sLimit.ID, MessageID: store.QuotaWaitMessageID("t-o17-limit"),
				Text: "fifth failure prompt", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-o17-limit",
					UserTurnID: "t-o17-limit", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(sLimit) error = %v", err)
			}
			h.manager.quotaGate.mu.Lock()
			if h.manager.quotaGate.reopenFailures == nil {
				h.manager.quotaGate.reopenFailures = make(map[string]int)
			}
			h.manager.quotaGate.reopenFailures[sLimit.ID] = quotaGateMaxRefusals - 1
			h.manager.quotaGate.mu.Unlock()
			h.manager.quotaReopen.mark(sLimit.ID)
			h.manager.stopSessionAfterFatalPromptFailure(
				ctx,
				sLimit,
				&store.SessionFailure{Kind: store.FailurePrompt, Summary: "fatal prompt failure on reopen"},
				"fatal prompt failure on reopen",
			)
			waitForCondition(t, "fifth fatal prompt failure pauses reopen", func() bool {
				return h.manager.quotaGateIsReopenPaused(sLimit.ID)
			})

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "fatal prompt failure session reopens and replays once", func() bool {
				live, ok := h.manager.Get(sess.ID)
				return ok && !live.IsPrompting() && replays.Load() == 1
			})
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := replays.Load(); got != 1 {
				t.Fatalf("replays = %d, want 1", got)
			}
			if got := ownerReplays.Load(); got != 0 {
				t.Fatalf("ownerReplays = %d, want 0", got)
			}
			if _, ownerLive := h.manager.Get(sOwner.ID); ownerLive {
				t.Fatal("owner CauseFailed session reopened on pool open")
			}

			// Verify inverted stop-cause classification directly.
			for _, tc := range []struct {
				cause       StopCause
				initiated   bool
				fatalPrompt bool
				wantKeep    bool
			}{
				{CauseProcessExited, false, false, true},
				{CauseFailed, false, true, true},
				{CauseFailed, false, false, false},
				{CauseFailed, true, true, false},
				{CauseQuotaWait, false, false, true},
				{CauseNone, false, false, true},
				{CauseCompleted, false, false, true},
				{CauseCompleted, true, false, false},
				{CauseUserRequested, false, false, false},
				{CauseClearConversation, false, false, false},
				{CauseConversationRewind, false, false, false},
				{CauseMove, false, false, false},
				{CauseSpawnTTLExpired, false, false, false},
				{CauseOwnerReleased, false, false, false},
				{CauseHookDenied, false, false, false},
				{CauseTimeout, false, false, false},
				{CauseInactivity, false, false, false},
				{CauseShutdown, false, false, false},
			} {
				s := &Session{
					stopCause:          tc.cause,
					stopInitiated:      tc.initiated,
					fatalPromptFailure: tc.fatalPrompt,
				}
				if got := isUnrequestedProcessExit(s); got != tc.wantKeep {
					t.Errorf(
						"isUnrequestedProcessExit(cause=%v, initiated=%t, fatalPrompt=%t) = %t, want %t",
						tc.cause, tc.initiated, tc.fatalPrompt, got, tc.wantKeep,
					)
				}
			}
		},
	)

	t.Run(
		"Should keep continue wait row on live agent exit when auto_continue is false [O-18]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			ws, err := h.resolver.Resolve(ctx, h.workspaceID)
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			ws.Config.Session.Restart.AutoContinue = false
			h.resolver.upsert(&ws)

			var continueRuns atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				if strings.HasPrefix(req.Message, quotaContinuePromptHeader) {
					continueRuns.Add(1)
				}
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "o18-live-exit-auto-continue-off", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			proc := h.driver.lastProcess()
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-o18-cont", SessionID: sess.ID, MessageID: store.QuotaWaitMessageID("t-o18"),
				Text: quotaContinuePromptHeader, Mode: store.SessionInputQueueModeQueue,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "t-o18",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			proc.crash(errors.New("live agent exited"), "live-exit")
			waitForCondition(t, "live exit stops session and registers continue wait", func() bool {
				if _, live := h.manager.Get(sess.ID); live {
					return false
				}
				h.manager.quotaGate.mu.Lock()
				key, reg := h.manager.quotaGate.sessions[sess.ID]
				pool := h.manager.quotaGate.pools[key]
				keepOnly := pool != nil && pool.entries[sess.ID] != nil && pool.entries[sess.ID].keepOnly
				h.manager.quotaGate.mu.Unlock()
				return reg && !keepOnly
			})
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil ||
				len(rows) != 1 || rows[0].ID != "in-o18-cont" {
				t.Fatalf("continue waits after live exit with auto_continue=false = (%+v, %v), want 1 kept",
					rows, err)
			}

			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true,
			})
			h.manager.ProviderPoolChanged("claude")
			waitForCondition(t, "continue wait reopens and runs once when pool opens", func() bool {
				row, getErr := db.GetSessionInputQueueEntry(ctx, sess.ID, "in-o18-cont")
				return getErr == nil && row.Status == store.SessionInputQueueStatusSent
			})
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if got := continueRuns.Load(); got != 1 {
				t.Fatalf("continueRuns = %d, want 1", got)
			}

			// A daemon start with auto_continue = false still ends a continue row.
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
			})
			sBoot, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "o18-boot-ends-continue", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create(sBoot) error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-o18-boot-cont", SessionID: sBoot.ID, MessageID: store.QuotaWaitMessageID("t-o18-boot"),
				Text: quotaContinuePromptHeader, Mode: store.SessionInputQueueModeQueue,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeContinue, SourceTurnID: "t-o18-boot",
					Provider: "claude", RouteID: "r1", WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput(sBoot) error = %v", err)
			}
			h.manager.BeginDaemonShutdown(true)
			if err := h.manager.StopWithCause(
				WithDaemonStopActor(ctx), sBoot.ID, CauseShutdown, daemonRestartStopDetail,
			); err != nil {
				t.Fatalf("StopWithCause(sBoot, shutdown) error = %v", err)
			}
			waitForCondition(t, "sBoot stopped for daemon restart", func() bool {
				info, stErr := h.manager.StoredStatus(ctx, sBoot.ID)
				return stErr == nil && info != nil && info.State == StateStopped
			})
			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			cleanupTestManager(t, restarted)
			restarted.recoverQuotaWaitSessionsForBoot(ctx)
			row, err := db.GetSessionInputQueueEntry(ctx, sBoot.ID, "in-o18-boot-cont")
			if err != nil || row.Status != store.SessionInputQueueStatusCanceled {
				t.Fatalf("boot continue wait row = (%+v, %v), want canceled", row, err)
			}
		},
	)
}

func countQuotaNotSentMarkers(
	t *testing.T,
	mgr *Manager,
	sessionID string,
	entryID string,
	userTurnID string,
) int {
	t.Helper()
	evs, err := mgr.Events(testutil.Context(t), sessionID, store.EventQuery{Limit: 50})
	if err != nil {
		t.Fatalf("Events(%s) error = %v", sessionID, err)
	}
	count := 0
	for _, ev := range evs {
		if ev.Type != eventspkg.TranscriptMarkerCreated {
			continue
		}
		var agentEv acp.AgentEvent
		if json.Unmarshal([]byte(ev.Content), &agentEv) != nil {
			continue
		}
		if marker, ok := transcript.ParseMarker(agentEv.Raw); ok &&
			marker.Kind == transcript.MarkerPromptNotSent &&
			(userTurnID == "" || marker.Evidence["user_turn_id"] == userTurnID) &&
			(entryID == "" || ev.ID == "quota-not-sent:"+entryID) {
			count++
		}
	}
	return count
}

// quotaOnSteerResolvedSpy adds a hook to a real service, because each turn also calls the other methods.
type quotaOnSteerResolvedSpy struct {
	ReplyWatchService
	onSteerResolved func(sessionID, messageID string)
}

func (s *quotaOnSteerResolvedSpy) OnSteerResolved(_ context.Context, sessionID, messageID string) {
	if s.onSteerResolved != nil {
		s.onSteerResolved(sessionID, messageID)
	}
}

func TestQuotaWaitReopenAndPermitAdmissionFencing(t *testing.T) {
	t.Parallel()

	seedStoppedWaitingSession := func(
		t *testing.T,
		name string,
		now time.Time,
		pools *mutableTestProviderPools,
		router *mutableTestProxyRouter,
		hook func(restarted *Manager, sessID string, call int) error,
	) (*harness, *globaldb.GlobalDB, *Manager, *Session, *quotaGatePermit, *atomic.Int32, *atomic.Int32) {
		t.Helper()
		ctx := testutil.Context(t)
		clock := newTestQuotaClock(now)
		h, db := newQuotaTestHarness(t, clock, pools, router)
		cleanupTestManager(t, h.manager)

		sess, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Name: name, Workspace: h.workspaceID,
		}))
		if err != nil {
			t.Fatalf("Create(%s) error = %v", name, err)
		}
		if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
			ID: "in-" + name, SessionID: sess.ID,
			MessageID: store.QuotaWaitMessageID("t-" + name),
			TurnID:    "turn-replay-" + name,
			Text:      "operator prompt waiting for reopen",
			Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
			QuotaWait: &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-" + name,
				UserTurnID: "t-" + name, Provider: "claude", RouteID: "r1",
				WaitStartedAt: now, RefusedAt: now, Attempt: 1,
			},
			Now: now,
		}); err != nil {
			t.Fatalf("EnqueueQuotaWaitInput(%s) error = %v", name, err)
		}
		if err := h.manager.StopWithCause(
			WithDaemonStopActor(ctx), sess.ID, CauseShutdown, daemonRestartStopDetail,
		); err != nil {
			t.Fatalf("StopWithCause(%s) error = %v", name, err)
		}
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown(%s) error = %v", name, err)
		}

		var startCalls, promptCalls, pendingCalls atomic.Int32
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			startCalls.Add(1)
			acpSessionID := fmt.Sprintf("acp-%d", sequence)
			if opts.ResumeSessionID != "" {
				acpSessionID = opts.ResumeSessionID
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID), nil
		}
		h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			promptCalls.Add(1)
			ch := make(chan acp.AgentEvent, 1)
			ch <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
			close(ch)
			return ch, nil
		}

		var restarted *Manager
		wrappedStore := &failingQuotaWaitInputStore{
			GlobalDB: db,
			pendingWaitsHook: func(sessionID string) error {
				if sessionID != sess.ID || hook == nil || restarted == nil {
					return nil
				}
				return hook(restarted, sessionID, int(pendingCalls.Add(1)))
			},
		}
		restarted = newManagerWithHarness(t, h,
			WithSessionCatalog(db),
			WithSessionInputQueueStore(wrappedStore),
			WithNow(clock.Now),
			WithProviderPools(pools),
			WithProviderProxy(router),
		)
		cleanupTestManager(t, restarted)

		key := makeQuotaGateKey("r1", "claude", "")
		restarted.quotaGate.mu.Lock()
		restarted.registerQuotaGateWaitLocked(sess.ID, key, now, time.Time{}, false, false, "in-"+name)
		permit := restarted.grantPermitLocked(
			sess.ID, key, now, false, map[string]struct{}{"in-" + name: {}}, true, false,
		)
		restarted.quotaGate.mu.Unlock()
		return h, db, restarted, sess, permit, &startCalls, &promptCalls
	}

	t.Run(
		"Should abort reopen before process start when operator stop removes wait row between first check and resume",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			router := newBoundTestProxyRouter("claude", "r1")

			_, db, restarted, sess, permit, startCalls, promptCalls := seedStoppedWaitingSession(
				t, "stop-before-second-check", now, pools, router,
				func(mgr *Manager, sessionID string, call int) error {
					if call == 1 {
						// Operator stop arrives after the first check passes and before resume owns the session.
						if err := mgr.CancelStoppedSessionQuotaWaits(ctx, sessionID); err != nil {
							t.Errorf("CancelStoppedSessionQuotaWaits() error = %v", err)
						}
					}
					return nil
				},
			)

			if reopened := restarted.reopenStoppedQuotaWaitSessionWithPermit(ctx, sess.ID, permit); reopened {
				t.Fatal("reopenStoppedQuotaWaitSessionWithPermit() = true after operator stop, want false")
			}
			if startCalls.Load() != 0 || promptCalls.Load() != 0 {
				t.Fatalf("driver calls = (start=%d, prompt=%d), want (0, 0)", startCalls.Load(), promptCalls.Load())
			}
			if _, live := restarted.Get(sess.ID); live {
				t.Fatal("session must remain stopped after operator stop removed wait row")
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("pending waits after stop = (%+v, %v), want 0", rows, err)
			}
			restarted.quotaGate.mu.Lock()
			_, registered := restarted.quotaGate.sessions[sess.ID]
			failures := restarted.quotaGate.reopenFailures[sess.ID]
			restarted.quotaGate.mu.Unlock()
			if registered || failures != 0 {
				t.Fatalf("quotaGate state = (registered=%t, failures=%d), want (false, 0)", registered, failures)
			}
		},
	)

	t.Run(
		"Should keep wait row and skip process start when pool closes between first check and resume",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
			reopens := now.Add(time.Hour)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			router := newBoundTestProxyRouter("claude", "r1")

			_, db, restarted, sess, permit, startCalls, promptCalls := seedStoppedWaitingSession(
				t, "pool-closes-window", now, pools, router,
				func(_ *Manager, _ string, call int) error {
					if call == 1 {
						// Pool closes right after the first check passes and before the second check inside resume.
						pools.Set("claude", "", ProviderPoolState{
							Status: ProviderPoolWaiting, RouteID: "r1", ReopensAt: &reopens, ResumeSessions: true,
						})
					}
					return nil
				},
			)

			if reopened := restarted.reopenStoppedQuotaWaitSessionWithPermit(ctx, sess.ID, permit); reopened {
				t.Fatal("reopenStoppedQuotaWaitSessionWithPermit() = true after pool closed, want false")
			}
			if startCalls.Load() != 0 || promptCalls.Load() != 0 {
				t.Fatalf("driver calls = (start=%d, prompt=%d), want (0, 0)", startCalls.Load(), promptCalls.Load())
			}
			if _, live := restarted.Get(sess.ID); live {
				t.Fatal("session must remain stopped when pool closed in the reopen window")
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil ||
				len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("pending waits after pool close = (%+v, %v), want 1 queued row preserved", rows, err)
			}
			restarted.quotaGate.mu.Lock()
			_, registered := restarted.quotaGate.sessions[sess.ID]
			failures := restarted.quotaGate.reopenFailures[sess.ID]
			restarted.quotaGate.mu.Unlock()
			if !registered || failures != 0 {
				t.Fatalf("quotaGate state = (registered=%t, failures=%d), want (true, 0)", registered, failures)
			}
		},
	)

	t.Run(
		"Should abort reopen before process start when session is archived between first check and resume",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			router := newBoundTestProxyRouter("claude", "r1")

			var workspaceID string
			h, db, restarted, sess, permit, startCalls, promptCalls := seedStoppedWaitingSession(
				t, "archive-before-second-check", now, pools, router,
				func(mgr *Manager, sessionID string, call int) error {
					if call == 1 {
						if _, err := mgr.Archive(ctx, workspaceID, sessionID); err != nil {
							t.Errorf("Archive() error = %v", err)
						}
					}
					return nil
				},
			)
			workspaceID = h.workspaceID

			if reopened := restarted.reopenStoppedQuotaWaitSessionWithPermit(ctx, sess.ID, permit); reopened {
				t.Fatal("reopenStoppedQuotaWaitSessionWithPermit() = true after archive, want false")
			}
			if startCalls.Load() != 0 || promptCalls.Load() != 0 {
				t.Fatalf("driver calls = (start=%d, prompt=%d), want (0, 0)", startCalls.Load(), promptCalls.Load())
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("pending waits after archive = (%+v, %v), want 0", rows, err)
			}
			restarted.quotaGate.mu.Lock()
			_, registered := restarted.quotaGate.sessions[sess.ID]
			failures := restarted.quotaGate.reopenFailures[sess.ID]
			restarted.quotaGate.mu.Unlock()
			if registered || failures != 0 {
				t.Fatalf("quotaGate state = (registered=%t, failures=%d), want (false, 0)", registered, failures)
			}
		},
	)

	t.Run(
		"Should stop session with operator actor when operator stop arrives after second check during active reopen",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			router := newBoundTestProxyRouter("claude", "r1")

			h, db, restarted, sess, permit, _, promptCalls := seedStoppedWaitingSession(
				t, "stop-after-second-check", now, pools, router, nil,
			)
			startEntered := make(chan struct{})
			releaseStart := make(chan struct{})
			unblockStart := sync.OnceFunc(func() { close(releaseStart) })
			t.Cleanup(unblockStart)
			var enteredOnce sync.Once
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				enteredOnce.Do(func() { close(startEntered) })
				<-releaseStart
				acpSessionID := fmt.Sprintf("acp-%d", sequence)
				if opts.ResumeSessionID != "" {
					acpSessionID = opts.ResumeSessionID
				}
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, acpSessionID), nil
			}

			reopenDone := make(chan bool, 1)
			go func() {
				reopenDone <- restarted.reopenStoppedQuotaWaitSessionWithPermit(ctx, sess.ID, permit)
			}()

			// Wait deterministically until resume passed verifyQuotaWaitReopenAdmitted and entered driver.Start.
			<-startEntered
			starting, tracked := restarted.Get(sess.ID)
			if !tracked || starting.Info().State != StateStarting {
				t.Fatalf("session inside driver.Start: tracked = %t, want tracked in state %q", tracked, StateStarting)
			}
			if !restarted.HasActiveResumeOrLive(sess.ID) {
				t.Fatal("HasActiveResumeOrLive() = false during in-flight quota reopen, want true")
			}

			// Simulate the stopped-session operator stop path arriving while resume is active:
			// CancelStoppedSessionQuotaWaits clears the row, HasActiveResumeOrLive sees the resume,
			// and the stop falls through to RequestStop + AwaitStopped with the operator's actor.
			if err := restarted.CancelStoppedSessionQuotaWaits(ctx, sess.ID); err != nil {
				t.Fatalf("CancelStoppedSessionQuotaWaits() error = %v", err)
			}
			if !restarted.HasActiveResumeOrLive(sess.ID) {
				t.Fatal("HasActiveResumeOrLive() = false after wait cancel while resume still owns session")
			}

			type stopResult struct {
				outcome StopOutcome
				err     error
			}
			stopDone := make(chan stopResult, 1)
			go func() {
				if err := restarted.RequestStop(ctx, sess.ID, CauseUserRequested); err != nil {
					stopDone <- stopResult{err: err}
					return
				}
				outcome, err := restarted.AwaitStopped(ctx, sess.ID)
				stopDone <- stopResult{outcome: outcome, err: err}
			}()

			unblockStart()
			<-reopenDone
			res := <-stopDone
			if res.err != nil || !res.outcome.Verified ||
				res.outcome.FinalState != StateStopped || res.outcome.Cause != CauseUserRequested {
				t.Fatalf("operator stop result = (%+v, %v), want verified CauseUserRequested stopped",
					res.outcome, res.err)
			}
			if err := restarted.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if _, live := restarted.Get(sess.ID); live {
				t.Fatal("session remained live after operator stop during active reopen")
			}
			meta, err := restarted.readMetaWithContext(ctx, sess.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() error = %v", err)
			}
			if meta.StopReason == nil || *meta.StopReason != store.StopUserCanceled ||
				meta.StopActor != stopActorHuman {
				t.Fatalf("stored stop = %+v, want (%q, %q)", meta, store.StopUserCanceled, stopActorHuman)
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("pending waits after operator stop = (%+v, %v), want 0", rows, err)
			}
			if promptCalls.Load() != 0 {
				t.Fatalf("promptCalls = %d, want 0 after operator stop", promptCalls.Load())
			}
		},
	)

	t.Run(
		"Should release claimed wait row without submitting prompt when live permit is revoked before submission",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "live-permit-revoked-window", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			var promptCalls, steerResolvedCalls atomic.Int32
			h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
				close(ch)
				return ch, nil
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-live-revoked", SessionID: sess.ID,
				MessageID: store.QuotaWaitMessageID("t-live-revoked"),
				TurnID:    "turn-live-revoked",
				Text:      "operator prompt waiting for live permit",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-live-revoked",
					UserTurnID: "t-live-revoked", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			key := makeQuotaGateKey("r1", "claude", "")
			h.manager.quotaGate.mu.Lock()
			h.manager.registerQuotaGateWaitLocked(sess.ID, key, now, time.Time{}, false, false, "in-live-revoked")
			h.manager.grantPermitLocked(
				sess.ID, key, now, false, map[string]struct{}{"in-live-revoked": {}}, true, false,
			)
			h.manager.quotaGate.mu.Unlock()

			// Hook right between checkClaimedQuotaGate and admitQueuedInputQuotaGate inside dispatchQueuedInput:
			// flip the pool to Unknown and revoke the unused permit via ProviderPoolChanged.
			replyWatches, err := NewReplyWatchService(db, h.manager)
			if err != nil {
				t.Fatalf("NewReplyWatchService() error = %v", err)
			}
			h.manager.SetReplyWatchService(&quotaOnSteerResolvedSpy{
				ReplyWatchService: replyWatches,
				onSteerResolved: func(sessionID, _ string) {
					if sessionID != sess.ID {
						return
					}
					steerResolvedCalls.Add(1)
					pools.Set("claude", "", ProviderPoolState{
						Status: ProviderPoolUnknown, RouteID: "r1", ResumeSessions: true,
					})
					h.manager.ProviderPoolChanged("claude")
				},
			})
			defer h.manager.SetReplyWatchService(nil)

			h.manager.tryStartNextQueuedInputPrompt(ctx, sess.ID, 0)
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if steerResolvedCalls.Load() != 1 {
				t.Fatalf("steerResolvedCalls = %d, want 1 (claim check must have passed)", steerResolvedCalls.Load())
			}
			if promptCalls.Load() != 0 {
				t.Fatalf("promptCalls = %d, want 0 after permit revocation before submission", promptCalls.Load())
			}
			rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(rows) != 1 || rows[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("pending waits after revoked-permit release = (%+v, %v), want 1 queued row", rows, err)
			}
		},
	)

	t.Run(
		"Should re-evaluate open pool and run message once when permit expires between claim and admission",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)
			cleanupTestManager(t, h.manager)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "live-permit-expired-open-pool", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			var promptCalls, steerResolvedCalls atomic.Int32
			h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
				close(ch)
				return ch, nil
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-live-expired", SessionID: sess.ID,
				MessageID: store.QuotaWaitMessageID("t-live-expired"),
				TurnID:    "turn-live-expired",
				Text:      "operator prompt after permit expiry",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-live-expired",
					UserTurnID: "t-live-expired", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			key := makeQuotaGateKey("r1", "claude", "")
			h.manager.quotaGate.mu.Lock()
			h.manager.registerQuotaGateWaitLocked(sess.ID, key, now, time.Time{}, false, false, "in-live-expired")
			permit := h.manager.grantPermitLocked(
				sess.ID, key, now, false, map[string]struct{}{"in-live-expired": {}}, true, false,
			)
			expirySeq := permit.expirySeq
			h.manager.quotaGate.mu.Unlock()

			// Expire the unused permit once between claim check and admission while the pool stays open.
			replyWatches, err := NewReplyWatchService(db, h.manager)
			if err != nil {
				t.Fatalf("NewReplyWatchService() error = %v", err)
			}
			h.manager.SetReplyWatchService(&quotaOnSteerResolvedSpy{
				ReplyWatchService: replyWatches,
				onSteerResolved: func(sessionID, _ string) {
					if sessionID != sess.ID {
						return
					}
					if steerResolvedCalls.Add(1) == 1 {
						h.manager.expireUnusedQuotaPermit(sess.ID, permit, expirySeq)
					}
				},
			})
			defer h.manager.SetReplyWatchService(nil)

			h.manager.tryStartNextQueuedInputPrompt(ctx, sess.ID, 0)
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if steerResolvedCalls.Load() != 1 {
				t.Fatalf("steerResolvedCalls before spacing = %d, want 1 (no immediate retry loop)",
					steerResolvedCalls.Load())
			}
			if promptCalls.Load() != 0 {
				t.Fatalf("promptCalls before spacing = %d, want 0", promptCalls.Load())
			}
			rowsBefore, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(rowsBefore) != 1 || rowsBefore[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("pending waits after refused admission = (%+v, %v), want 1 queued row", rowsBefore, err)
			}
			h.manager.quotaGate.mu.Lock()
			_, hasPermitBefore := h.manager.quotaGate.permits[sess.ID]
			poolBefore := h.manager.quotaGate.pools[key]
			var expiredUntil time.Time
			var hasTimerBefore bool
			if poolBefore != nil {
				if ge := poolBefore.entries[sess.ID]; ge != nil {
					expiredUntil = ge.expiredNotBefore
				}
				hasTimerBefore = poolBefore.releaseTimer != nil
			}
			h.manager.quotaGate.mu.Unlock()
			if hasPermitBefore || !expiredUntil.After(now) || !hasTimerBefore {
				t.Fatalf(
					"gate state after expired admission refusal = (permit=%t expiredNotBefore=%v timer=%t), "+
						"want (false, > %v, true)",
					hasPermitBefore, expiredUntil, hasTimerBefore, now,
				)
			}

			// Advance past the unused-permit release spacing and evaluate the pool once: message runs once.
			clock.Advance(h.manager.quotaGate.spacing() + time.Millisecond)
			h.manager.evaluateQuotaPools("claude", false)
			waitForCondition(t, "message runs once after spacing", func() bool {
				return !sess.IsPrompting() && promptCalls.Load() == 1
			})
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() after spacing error = %v", err)
			}
			if steerResolvedCalls.Load() != 2 {
				t.Fatalf("steerResolvedCalls after spacing = %d, want 2 (refused first + single re-dispatch)",
					steerResolvedCalls.Load())
			}
			if promptCalls.Load() != 1 {
				t.Fatalf("promptCalls = %d, want 1 after open-pool re-evaluation", promptCalls.Load())
			}
			rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(rows) != 0 {
				t.Fatalf("pending waits after re-evaluated delivery = (%+v, %v), want 0", rows, err)
			}
		},
	)

	t.Run(
		"Should re-evaluate open pool and run message once when permit expires during stopped-session reopen",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(now)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolOpen, RouteID: "r1", ResumeSessions: true})
			router := newBoundTestProxyRouter("claude", "r1")
			h, db := newQuotaTestHarness(t, clock, pools, router)

			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "reopen-permit-expired-open-pool", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-reopen-expired", SessionID: sess.ID,
				MessageID: store.QuotaWaitMessageID("t-reopen-expired"),
				TurnID:    "turn-reopen-expired",
				Text:      "reopen message after permit expiry",
				Mode:      store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "t-reopen-expired",
					UserTurnID: "t-reopen-expired", Provider: "claude", RouteID: "r1",
					WaitStartedAt: now, RefusedAt: now, Attempt: 1,
				},
				Now: now,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}
			if err := h.manager.StopWithCause(ctx, sess.ID, CauseShutdown, "daemon shutdown"); err != nil {
				t.Fatalf("StopWithCause() error = %v", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}

			var promptCalls atomic.Int32
			h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 1)
				ch <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
				close(ch)
				return ch, nil
			}

			restarted := newManagerWithHarness(t, h,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			cleanupTestManager(t, restarted)

			key := makeQuotaGateKey("r1", "claude", "")
			restarted.quotaGate.mu.Lock()
			restarted.registerQuotaGateWaitLocked(sess.ID, key, now, time.Time{}, false, false, "in-reopen-expired")
			stalePermit := restarted.grantPermitLocked(
				sess.ID, key, now, false, map[string]struct{}{"in-reopen-expired": {}}, true, false,
			)
			staleSeq := stalePermit.expirySeq
			restarted.quotaGate.mu.Unlock()

			// Expire the reopen permit before the reopen attempt checks admission while the pool is open.
			restarted.expireUnusedQuotaPermit(sess.ID, stalePermit, staleSeq)

			if restarted.reopenStoppedQuotaWaitSessionWithPermit(ctx, sess.ID, stalePermit) {
				t.Fatal("stale permit reopen must defer and re-evaluate pool rather than succeed directly")
			}
			if err := restarted.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() error = %v", err)
			}
			if promptCalls.Load() != 0 {
				t.Fatalf("promptCalls before spacing = %d, want 0", promptCalls.Load())
			}
			if _, live := restarted.Get(sess.ID); live {
				t.Fatal("stopped session reopened before unused-permit release spacing elapsed")
			}
			rowsBefore, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if err != nil || len(rowsBefore) != 1 || rowsBefore[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("pending waits after deferred reopen = (%+v, %v), want 1 queued row", rowsBefore, err)
			}
			restarted.quotaGate.mu.Lock()
			_, hasPermitBefore := restarted.quotaGate.permits[sess.ID]
			poolBefore := restarted.quotaGate.pools[key]
			var expiredUntil time.Time
			var hasTimerBefore bool
			if poolBefore != nil {
				if ge := poolBefore.entries[sess.ID]; ge != nil {
					expiredUntil = ge.expiredNotBefore
				}
				hasTimerBefore = poolBefore.releaseTimer != nil
			}
			failuresBefore := restarted.quotaGate.reopenFailures[sess.ID]
			restarted.quotaGate.mu.Unlock()
			if hasPermitBefore || !expiredUntil.After(now) || !hasTimerBefore || failuresBefore != 0 {
				t.Fatalf(
					"gate state after deferred reopen = (permit=%t expiredNotBefore=%v timer=%t failures=%d), "+
						"want (false, > %v, true, 0)",
					hasPermitBefore, expiredUntil, hasTimerBefore, failuresBefore, now,
				)
			}

			// Advance past the unused-permit release spacing and evaluate the pool once: session reopens and runs once.
			clock.Advance(restarted.quotaGate.spacing() + time.Millisecond)
			restarted.evaluateQuotaPools("claude", false)
			waitForCondition(t, "stopped session reopens and runs message once after spacing", func() bool {
				live, ok := restarted.Get(sess.ID)
				return ok && !live.IsPrompting() && promptCalls.Load() == 1
			})
			if err := restarted.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("WaitForPromptDrains() after spacing error = %v", err)
			}
			if promptCalls.Load() != 1 {
				t.Fatalf("promptCalls = %d, want 1 after open-pool re-evaluation", promptCalls.Load())
			}
			if rows, err := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID); err != nil || len(rows) != 0 {
				t.Fatalf("pending waits after reopen recovery = (%+v, %v), want 0", rows, err)
			}
			restarted.quotaGate.mu.Lock()
			failures := restarted.quotaGate.reopenFailures[sess.ID]
			restarted.quotaGate.mu.Unlock()
			if failures != 0 {
				t.Fatalf("reopenFailures = %d, want 0 when permit expired before reopen", failures)
			}
		},
	)
}

func TestOperatorQuotaWaitAdmissionErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		admitted bool
		failKind string
		seedMode string
	}{
		{
			name:     "prepared entry point returns error on failed PendingQuotaWaits before direct submit",
			admitted: false,
			failKind: "list",
			seedMode: store.SessionInputQuotaWaitModeReplay,
		},
		{
			name:     "prepared entry point returns error on failed CancelQuotaWaits before direct submit",
			admitted: false,
			failKind: "cancel",
			seedMode: store.SessionInputQuotaWaitModeContinue,
		},
		{
			name:     "admitted entry point returns error on failed PendingQuotaWaits before direct submit",
			admitted: true,
			failKind: "list",
			seedMode: store.SessionInputQuotaWaitModeReplay,
		},
		{
			name:     "admitted entry point returns error on failed CancelQuotaWaits before direct submit",
			admitted: true,
			failKind: "cancel",
			seedMode: store.SessionInputQuotaWaitModeContinue,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			pools := newMutableTestProviderPools()
			pools.Set("claude", "", ProviderPoolState{
				Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true,
			})
			router := newBoundTestProxyRouter("claude", "r1")
			db := openSessionQuotaTestDB(t)
			h := newHarness(
				t,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithSessionPromptAdmissionStore(db),
				WithNow(clock.Now),
				WithProviderPools(pools),
				WithProviderProxy(router),
			)
			if err := db.InsertWorkspace(testutil.Context(t), workspacepkg.Workspace{
				ID: h.workspaceID, Name: h.workspaceName, RootDir: h.workspace,
			}); err != nil {
				t.Fatalf("InsertWorkspace() error = %v", err)
			}
			cleanupTestManager(t, h.manager)

			wantErr := errors.New("injected quota wait store failure")
			hookStore := &failingQuotaWaitInputStore{GlobalDB: db}
			wrappedQueue, err := inputqueue.New(
				hookStore,
				inputqueue.Config{QueueCap: 32, MaxTextBytes: 1 << 20},
				inputqueue.WithClock(clock.Now),
			)
			if err != nil {
				t.Fatalf("inputqueue.New() error = %v", err)
			}
			h.manager.inputQueue = wrappedQueue

			var promptCalls atomic.Int32
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				promptCalls.Add(1)
				ch := make(chan acp.AgentEvent, 2)
				ch <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: clock.Now(),
				}
				close(ch)
				return ch, nil
			}

			ctx := testutil.Context(t)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "ut-a05-admission-err", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			if _, _, err := db.EnqueueQuotaWaitInput(ctx, store.SessionInputQueueInsert{
				ID: "in-a05-wait", SessionID: sess.ID, Text: "saved original prompt",
				MessageID: "quota:turn-a05-1", Mode: store.SessionInputQueueModeQueue, HumanIngress: true,
				QuotaWait: &store.SessionInputQuotaWait{
					Mode: tc.seedMode, SourceTurnID: "turn-a05-1",
					Provider: "claude", RouteID: "r1",
					WaitStartedAt: start, RefusedAt: start, Attempt: 1,
				},
				Now: start,
			}); err != nil {
				t.Fatalf("EnqueueQuotaWaitInput() error = %v", err)
			}

			if tc.failKind == "list" {
				hookStore.pendingWaitsErr = wantErr
			} else {
				hookStore.cancelPendingWaitsErr = wantErr
			}

			opts := SendPromptOpts{
				Message: "new operator prompt",
				Caller:  PromptCaller{Kind: "human", ID: "operator", Source: "test"},
			}
			if tc.admitted {
				opts.MessageID = "msg-a05-" + tc.failKind
				opts.IdempotencyKey = "idem-a05-" + tc.failKind
			}
			_, sendErr := h.manager.SendPrompt(ctx, sess.ID, opts)
			if !errors.Is(sendErr, wantErr) {
				t.Fatalf("SendPrompt() error = %v, want %v", sendErr, wantErr)
			}
			if promptCalls.Load() != 0 {
				t.Fatalf("promptCalls = %d, want 0 when quota wait queue check/cancel fails", promptCalls.Load())
			}

			waits, wErr := db.ListPendingQuotaWaitInputsForSession(ctx, sess.ID)
			if wErr != nil || len(waits) != 1 || waits[0].ID != "in-a05-wait" {
				t.Fatalf("pending waits after failed admission = (%+v, %v), want preserved wait row", waits, wErr)
			}
		})
	}
}

type quotaTurnTimeoutSpySubagentService struct {
	SubagentService
	mu      sync.Mutex
	pauses  []time.Time
	resumes []time.Duration
}

func (s *quotaTurnTimeoutSpySubagentService) PauseTurnTimeout(_ string, pausedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pauses = append(s.pauses, pausedAt)
}

func (s *quotaTurnTimeoutSpySubagentService) ResumeTurnTimeout(_ string, delta time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resumes = append(s.resumes, delta)
}

// Invariant: worker TTL and turn-timeout shifts for a quota wait are accounted per segment across
// dispatch admission, operator cancellation, silent rollback, and restarts — never double-shifting
// a segment or adding execution time between repeated waits.
// Owner: session quota wait lifetime accounting (A-06).
func TestQuotaWaitWorkerTTLAccounting(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should exclude execution time between repeated waits on cancel, silent rollback, and second admission",
		func(t *testing.T) {
			t.Parallel()
			for _, mode := range []string{"dont_continue", "silent_rollback", "second_admission"} {
				t.Run(mode, func(t *testing.T) {
					t.Parallel()
					ctx := testutil.Context(t)
					start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
					clock := newTestQuotaClock(start)
					pools := newMutableTestProviderPools()
					router := newBoundTestProxyRouter("claude", "r1")
					h, db := newQuotaTestHarness(t, clock, pools, router)
					subagents, err := NewSubagentService(db, h.manager)
					if err != nil {
						t.Fatalf("NewSubagentService() error = %v", err)
					}
					timeoutSpy := &quotaTurnTimeoutSpySubagentService{SubagentService: subagents}
					h.manager.subagents = timeoutSpy

					ttl := start.Add(10 * time.Minute)
					sess, err := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Name: "a06-repeat-" + mode, Workspace: h.workspaceID,
						Lineage: &store.SessionLineage{TTLExpiresAt: &ttl},
					}))
					if err != nil {
						t.Fatalf("Create() error = %v", err)
					}

					// Segment 1: wait 10m (t=0..10m), then admitted.
					h.manager.pauseQuotaWaitLifetimes(ctx, sess, start, start)
					clock.Advance(10 * time.Minute)
					if delta := h.manager.shiftWorkerTTLForQuotaWait(
						ctx,
						sess,
						start,
						start,
						clock.Now(),
					); delta != 10*time.Minute {
						t.Fatalf("segment 1 admission delta = %v, want 10m", delta)
					}

					// Run 2m (t=10m..12m), then wait 1m in segment 2 (t=12m..13m).
					clock.Advance(2 * time.Minute)
					secondRefusalAt := clock.Now()
					h.manager.pauseQuotaWaitLifetimes(ctx, sess, start, secondRefusalAt)
					clock.Advance(1 * time.Minute)

					canceledRow := store.SessionInputQueueEntry{
						ID:        "in-repeat-wait",
						SessionID: sess.ID,
						QuotaWait: &store.SessionInputQuotaWait{
							Mode:          store.SessionInputQuotaWaitModeReplay,
							WaitStartedAt: start,
							RefusedAt:     secondRefusalAt,
							Attempt:       2,
						},
					}

					switch mode {
					case "dont_continue":
						// Mirrors CancelQuotaWait: clearSession runs before resumeQuotaWaitLifetimesForCanceled.
						h.manager.quotaWaitTrack.clearSession(sess.ID)
						h.manager.resumeQuotaWaitLifetimesForCanceled(
							ctx,
							sess,
							[]store.SessionInputQueueEntry{canceledRow},
						)
						// Duplicate cancel must be a no-op.
						h.manager.resumeQuotaWaitLifetimesForCanceled(
							ctx,
							sess,
							[]store.SessionInputQueueEntry{canceledRow},
						)
					case "silent_rollback":
						h.manager.resumeQuotaWaitLifetimes(ctx, sess)
						// Duplicate resume after pause cleared must be a no-op.
						h.manager.resumeQuotaWaitLifetimes(ctx, sess)
					case "second_admission":
						if delta := h.manager.shiftWorkerTTLForQuotaWait(
							ctx, sess, start, secondRefusalAt, clock.Now(),
						); delta != 1*time.Minute {
							t.Fatalf("segment 2 admission delta = %v, want 1m", delta)
						}
						// Cancel after already-accounted admission must not shift again.
						h.manager.resumeQuotaWaitLifetimesForCanceled(
							ctx,
							sess,
							[]store.SessionInputQueueEntry{canceledRow},
						)
					}

					// Total shift must be 11m (10m + 1m), excluding the 2m of run time.
					wantTTL := ttl.Add(11 * time.Minute)
					if got := sess.Meta().Lineage.TTLExpiresAt; got == nil || !got.Equal(wantTTL) {
						t.Fatalf("%s TTL = %v, want %v (shift 11m, not 13m)", mode, got, wantTTL)
					}
					diskMeta, err := h.manager.readMetaWithContext(ctx, sess.ID)
					if err != nil {
						t.Fatalf("readMetaWithContext() error = %v", err)
					}
					if diskMeta.Lineage == nil || diskMeta.Lineage.TTLExpiresAt == nil ||
						!diskMeta.Lineage.TTLExpiresAt.Equal(wantTTL) {
						t.Fatalf("%s persisted TTL = %+v, want %v", mode, diskMeta.Lineage, wantTTL)
					}
					if diskMeta.QuotaWaitTTL == nil || diskMeta.QuotaWaitTTL.TotalShifted != 11*time.Minute ||
						!diskMeta.QuotaWaitTTL.SegmentStartedAt.Equal(secondRefusalAt) ||
						diskMeta.QuotaWaitTTL.SegmentShifted != 1*time.Minute {
						t.Fatalf("%s persisted QuotaWaitTTL = %+v, want total=11m seg=1m at %v",
							mode, diskMeta.QuotaWaitTTL, secondRefusalAt)
					}

					timeoutSpy.mu.Lock()
					gotPauses := slices.Clone(timeoutSpy.pauses)
					gotResumes := slices.Clone(timeoutSpy.resumes)
					timeoutSpy.mu.Unlock()
					wantPauses := []time.Time{start, secondRefusalAt}
					wantResumes := []time.Duration{10 * time.Minute, 1 * time.Minute}
					if !slices.EqualFunc(gotPauses, wantPauses, time.Time.Equal) {
						t.Fatalf("%s PauseTurnTimeout calls = %v, want %v", mode, gotPauses, wantPauses)
					}
					if !slices.Equal(gotResumes, wantResumes) {
						t.Fatalf("%s ResumeTurnTimeout calls = %v, want %v", mode, gotResumes, wantResumes)
					}
				})
			}
		},
	)

	t.Run(
		"Should keep duplicate dispatch, incremental retry, stale segment, and new wait idempotent",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			start := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
			clock := newTestQuotaClock(start)
			pools := newMutableTestProviderPools()
			router := newBoundTestProxyRouter("claude", "r1")
			h, _ := newQuotaTestHarness(t, clock, pools, router)

			ttl := start.Add(10 * time.Minute)
			sess, err := h.manager.Create(ctx, new(CreateOpts{
				AgentName: "coder", Name: "a06-unit-worker", Workspace: h.workspaceID,
				Lineage: &store.SessionLineage{TTLExpiresAt: &ttl},
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			// Segment 1: wait 20m, shift at dispatch -> exact +20m.
			clock.Advance(20 * time.Minute)
			if delta := h.manager.shiftWorkerTTLForQuotaWait(
				ctx,
				sess,
				start,
				start,
				clock.Now(),
			); delta != 20*time.Minute {
				t.Fatalf("first shift delta = %v, want 20m", delta)
			}
			want := ttl.Add(20 * time.Minute)
			if got := sess.Meta().Lineage.TTLExpiresAt; got == nil || !got.Equal(want) {
				t.Fatalf("TTL after first shift = %v, want %v", got, want)
			}

			// Duplicate call for the same segment at the same timestamp must be a no-op.
			if delta := h.manager.shiftWorkerTTLForQuotaWait(ctx, sess, start, start, clock.Now()); delta != 0 {
				t.Fatalf("duplicate shift delta = %v, want 0", delta)
			}

			// Release-and-retry of the exact same segment 2m later adds only the incremental +2m.
			clock.Advance(2 * time.Minute)
			if delta := h.manager.shiftWorkerTTLForQuotaWait(
				ctx,
				sess,
				start,
				start,
				clock.Now(),
			); delta != 2*time.Minute {
				t.Fatalf("retry shift delta = %v, want 2m", delta)
			}
			want = ttl.Add(22 * time.Minute)
			if got := sess.Meta().Lineage.TTLExpiresAt; got == nil || !got.Equal(want) {
				t.Fatalf("TTL after incremental retry shift = %v, want %v", got, want)
			}

			// Attempt 1 ran for 3m, then hit a 2nd refusal (RefusedAt = start + 25m) and waited 4m (to start + 29m).
			clock.Advance(3 * time.Minute)
			secondRefusalAt := clock.Now()
			clock.Advance(4 * time.Minute)
			if delta := h.manager.shiftWorkerTTLForQuotaWait(
				ctx, sess, start, secondRefusalAt, clock.Now(),
			); delta != 4*time.Minute {
				t.Fatalf("second segment shift delta = %v, want 4m", delta)
			}
			want = ttl.Add(26 * time.Minute)
			if got := sess.Meta().Lineage.TTLExpiresAt; got == nil || !got.Equal(want) {
				t.Fatalf("TTL after second segment shift = %v, want %v", got, want)
			}

			// A stale call referencing segment 1 after segment 2 was already accounted must be a no-op.
			if delta := h.manager.shiftWorkerTTLForQuotaWait(ctx, sess, start, start, clock.Now()); delta != 0 {
				t.Fatalf("stale older segment shift delta = %v, want 0", delta)
			}

			// A distinct second wait starts later and shifts cleanly on its own.
			clock.Advance(5 * time.Minute)
			secondWaitStart := clock.Now()
			clock.Advance(7 * time.Minute)
			if delta := h.manager.shiftWorkerTTLForQuotaWait(
				ctx, sess, secondWaitStart, secondWaitStart, clock.Now(),
			); delta != 7*time.Minute {
				t.Fatalf("new wait shift delta = %v, want 7m", delta)
			}
			want = ttl.Add(33 * time.Minute)
			if got := sess.Meta().Lineage.TTLExpiresAt; got == nil || !got.Equal(want) {
				t.Fatalf("TTL after new wait = %v, want %v", got, want)
			}
			diskMeta, err := h.manager.readMetaWithContext(ctx, sess.ID)
			if err != nil {
				t.Fatalf("readMetaWithContext() error = %v", err)
			}
			if diskMeta.Lineage == nil || diskMeta.Lineage.TTLExpiresAt == nil ||
				!diskMeta.Lineage.TTLExpiresAt.Equal(want) {
				t.Fatalf("persisted TTL = %+v, want %v", diskMeta.Lineage, want)
			}
		},
	)
}

func quotaContinueTestMetadata(t *testing.T) json.RawMessage {
	t.Helper()
	metadata, err := json.Marshal(acp.PromptSyntheticMeta{
		Kind:   store.ProviderQuotaResumeKind,
		Reason: quotaContinueSyntheticReason,
	})
	if err != nil {
		t.Fatal(err)
	}
	return metadata
}

// UT-015. The submitted prompt must preserve completed tool work across a route change.
func TestQuotaWaitLimitContinuation(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cleanupTestManager(t, h.manager)
	s := createSession(t, h)
	ctx := testutil.Context(t)
	turn := &promptTurnDispatchState{session: s, turnID: "limit-turn"}
	const original = "apply the patch once"
	wait := &store.SessionInputQuotaWait{SourceTurnID: turn.turnID, Mode: quotaWaitModeForTurn(turn),
		Provider: "codex", LimitFallback: &store.SessionLimitFallback{Index: 1}}
	replay, err := h.manager.buildQuotaWaitInsert(s.ID, 1, nil, original, TurnSourceUser, wait)
	if err != nil || replay.Text != original || wait.Mode != store.SessionInputQuotaWaitModeReplay {
		t.Fatalf("unstarted work = (%+v, %v)", replay, err)
	}
	h.manager.observeQuotaTurnEvent(ctx, s, turn, &acp.AgentEvent{Type: acp.EventTypeToolCall, ToolCallID: "patch"})
	wait.Mode = quotaWaitModeForTurn(turn)
	next, err := h.manager.buildQuotaWaitInsert(s.ID, 1, nil, original, TurnSourceUser, wait)
	if err != nil || next.SyntheticPrompt == nil || wait.Mode != store.SessionInputQuotaWaitModeContinue {
		t.Fatalf("started work = (%+v, %v)", next, err)
	}
	req := promptRequest{message: original}
	h.manager.prepareQueuedQuotaWaitDispatch(ctx, s.ID, &queuedInput{quotaWait: next.QuotaWait}, &req)
	if !strings.HasPrefix(req.message, quotaSwitchHeader) || strings.Contains(req.message, original) ||
		strings.Contains(req.message, "available again") || req.message != req.authoredMessage {
		t.Fatalf("continuation = %q", req.message)
	}
}
