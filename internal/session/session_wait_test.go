// Suite: session badge waits
// Invariant: bounded waits observe every matching canonical badge edge without leaking registrations.
// Boundary IN: session manager wait registration, predicates, pinning, resume, limits, and terminal fan-out.
// Boundary OUT: HTTP/UDS/CLI/native wiring, owned by their existing route and command suites.

package session

import (
	"context"
	"errors"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	eventspkg "github.com/compozy/compozy/internal/events"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type waitCallResult struct {
	outcome WaitOutcome
	err     error
}

func TestWaitForBadgeHoldsIdleUntilPromptSlotRelease(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		until  []Badge
		reject bool
	}{
		{name: "Should block through setup and execution by default"},
		{name: "Should block an explicit idle wait through setup and execution", until: []Badge{BadgeIdle}},
		{name: "Should release an idle wait when setup fails before activity", until: []Badge{BadgeIdle}, reject: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			setupErr := errors.New("turn start rejected")
			dispatcher := &spyHookDispatcher{}
			settling := make(chan struct{})
			releaseSettlement := make(chan struct{})
			unblockSettlement := sync.OnceFunc(func() { close(releaseSettlement) })
			hooks := fullHookSet(dispatcher)
			hooks.Attention = attentionHookFunc(func(
				ctx context.Context, payload hookspkg.SessionAttentionChangedPayload,
			) (hookspkg.SessionAttentionChangedPayload, error) {
				if payload.From != string(BadgeRunning) || payload.To != string(BadgeIdle) {
					return payload, nil
				}
				close(settling)
				select {
				case <-releaseSettlement:
					return payload, nil
				case <-ctx.Done():
					return payload, ctx.Err()
				}
			})
			h, session, clock := newWaitTestHarness(t, WithHookSet(hooks))
			t.Cleanup(unblockSettlement)
			req := WaitRequest{SessionID: session.ID, Until: tc.until, Timeout: time.Minute}
			runningReq := WaitRequest{SessionID: session.ID, Until: []Badge{BadgeRunning}, Timeout: time.Minute}
			beforeSetup := session.Info()
			runningWait := startBadgeWait(t, h.manager, runningReq)
			awaitWaitTimerCount(t, clock, 1)
			var setupWait <-chan waitCallResult
			dispatcher.dispatchTurnStartFn = func(ctx context.Context, payload hookspkg.TurnStartPayload) (hookspkg.TurnStartPayload, error) {
				assertWaitPromptActivity(ctx, t, h.manager, session, false)
				for _, result := range []<-chan waitCallResult{runningWait, startBadgeWait(t, h.manager, runningReq)} {
					got := awaitWaitCall(t, result)
					if got.err != nil || got.outcome.Outcome != WaitResultStateReached ||
						got.outcome.State != BadgeRunning {
						t.Fatalf("WaitForBadge() = %#v, error = %v, want running during setup", got.outcome, got.err)
					}
				}
				setupWait = startBadgeWait(t, h.manager, req)
				awaitWaitTimerCount(t, clock, 1)
				h.manager.publishWaitBadgeEdge(beforeSetup, BadgeIdle)
				assertWaitsPending(t, h.manager.waitRegistry, session.ID, 1)
				if tc.reject {
					return payload, setupErr
				}
				return payload, nil
			}
			source := make(chan acp.AgentEvent, 1)
			closeSource := sync.OnceFunc(func() { close(source) })
			t.Cleanup(closeSource)
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				return source, nil
			}

			output, err := h.manager.Prompt(t.Context(), session.ID, "Read the workspace note")
			if tc.reject {
				if !errors.Is(err, setupErr) {
					t.Fatalf("Prompt() error = %v, want %v", err, setupErr)
				}
				assertWaitReachedIdle(t, setupWait)
				return
			}
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			assertWaitPromptActivity(t.Context(), t, h.manager, session, true)
			activeWait := startBadgeWait(t, h.manager, req)
			awaitWaitTimerCount(t, clock, 2)
			source <- acp.AgentEvent{Type: acp.EventTypeDone, StopReason: "end_turn"}
			closeSource()
			select {
			case <-settling:
			case <-time.After(2 * time.Second):
				t.Fatal("turn did not reach the settlement attention hook")
			}
			assertWaitPromptActivity(t.Context(), t, h.manager, session, false)
			endWait := startBadgeWait(t, h.manager, req)
			awaitWaitTimerCount(t, clock, 3)
			assertWaitsPending(t, h.manager.waitRegistry, session.ID, 3)
			unblockSettlement()
			collectEvents(t, output)
			for _, result := range []<-chan waitCallResult{setupWait, activeWait, endWait} {
				assertWaitReachedIdle(t, result)
			}
			health, err := h.manager.GetSessionHealth(t.Context(), session.ID)
			if err != nil || health.ActivePrompt {
				t.Fatalf("GetSessionHealth() active prompt = %t, error = %v, want settled", health.ActivePrompt, err)
			}
		})
	}

	t.Run("Should ignore an idle snapshot superseded by prompt setup", func(t *testing.T) {
		t.Parallel()

		waitCtx := testutil.Context(t)
		catalog := &waitSnapshotCatalog{
			recordingSessionCatalog: newRecordingSessionCatalog(),
			waitCtx:                 waitCtx,
			snapshotTaken:           make(chan struct{}),
			resumeSnapshot:          make(chan struct{}),
		}
		h, session, clock := newWaitTestHarness(t, WithSessionCatalog(catalog))
		resumeSnapshot := sync.OnceFunc(func() { close(catalog.resumeSnapshot) })
		t.Cleanup(resumeSnapshot)
		result := startBadgeWaitWithContext(waitCtx, t, h.manager, WaitRequest{
			SessionID: session.ID, Until: []Badge{BadgeIdle}, Timeout: time.Minute,
		})
		select {
		case <-catalog.snapshotTaken:
		case <-waitCtx.Done():
			t.Fatalf("wait did not capture the idle snapshot: %v", waitCtx.Err())
		}
		if _, err := session.beginExclusivePromptSetup(); err != nil {
			t.Fatalf("beginExclusivePromptSetup() error = %v", err)
		}
		settle := sync.OnceFunc(session.finishPromptSetup)
		defer settle()
		resumeSnapshot()
		awaitWaitTimerCount(t, clock, 1)
		assertWaitsPending(t, h.manager.waitRegistry, session.ID, 1)
		settle()
		assertWaitReachedIdle(t, result)
	})

	t.Run("Should hold idle until the daemon records turn cancellation", func(t *testing.T) {
		t.Parallel()

		receipt := make(chan struct{})
		releaseReceipt := make(chan struct{})
		dispatcher := &spyHookDispatcher{
			dispatchEventPreRecordFn: func(_ context.Context, payload hookspkg.EventPreRecordPayload) (hookspkg.EventPreRecordPayload, error) {
				if payload.RecordType == eventspkg.SessionTurnQuiesced {
					close(receipt)
					<-releaseReceipt
				}
				return payload, nil
			},
		}
		h, session, clock := newWaitTestHarness(t, WithHookSet(fullHookSet(dispatcher)))
		unblockReceipt := sync.OnceFunc(func() { close(releaseReceipt) })
		t.Cleanup(unblockReceipt)
		source := make(chan acp.AgentEvent)
		closeSource := sync.OnceFunc(func() { close(source) })
		t.Cleanup(closeSource)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return source, nil
		}
		h.driver.cancelHook = func(*fakeProcess) error {
			closeSource()
			return nil
		}
		output, err := h.manager.Prompt(t.Context(), session.ID, "Read the workspace note")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		turnID := session.CurrentTurnID()
		if err := h.manager.CancelTurn(t.Context(), session.ID, turnID, CauseUserRequested); err != nil {
			t.Fatalf("CancelTurn() error = %v", err)
		}
		select {
		case <-receipt:
		case <-time.After(2 * time.Second):
			t.Fatal("turn cancellation did not reach the receipt hook")
		}
		collectEvents(t, output)
		assertWaitPromptActivity(t.Context(), t, h.manager, session, false)
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID, Until: []Badge{BadgeIdle}, Timeout: time.Minute,
		})
		awaitWaitTimerCount(t, clock, 1)
		unblockReceipt()
		assertWaitReachedIdle(t, result)
	})
}

type waitSnapshotCatalog struct {
	*recordingSessionCatalog
	waitCtx        context.Context
	snapshotTaken  chan struct{}
	resumeSnapshot chan struct{}
}

func (c *waitSnapshotCatalog) SessionAnnotationsByIDs(
	ctx context.Context, _ []string,
) (map[string]store.SessionAnnotationEntry, error) {
	if ctx != c.waitCtx {
		return nil, nil
	}
	close(c.snapshotTaken)
	select {
	case <-c.resumeSnapshot:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func assertWaitsPending(t *testing.T, registry *sessionWaitRegistry, sessionID string, want int) {
	t.Helper()

	registry.mu.Lock()
	defer registry.mu.Unlock()
	waits := registry.bySession[sessionID]
	if len(waits) != want {
		t.Fatalf("pending wait registrations = %d, want %d", len(waits), want)
	}
	for _, wait := range waits {
		for _, edge := range wait.edges {
			if edge.gone || waitEdgeMatches(wait.until, edge) {
				t.Fatalf("wait has a matching edge before the turn ends: %#v", edge)
			}
		}
	}
}

func assertWaitPromptActivity(
	ctx context.Context,
	t *testing.T,
	manager *Manager,
	session *Session,
	wantActivity bool,
) {
	t.Helper()

	info := session.Info()
	hasActivity := info.Liveness != nil && info.Liveness.Activity != nil && info.Liveness.Activity.TurnID != ""
	if hasActivity != wantActivity {
		t.Fatalf("runtime turn activity = %t, want %t", hasActivity, wantActivity)
	}
	health, err := manager.GetSessionHealth(ctx, info.ID)
	if err != nil || !health.ActivePrompt || BadgeForHealth(info, health) != BadgeRunning {
		t.Fatalf("GetSessionHealth() = %#v, error = %v, want active prompt and running badge", health, err)
	}
}

func assertWaitReachedIdle(t *testing.T, wait <-chan waitCallResult) {
	t.Helper()

	got := awaitWaitCall(t, wait)
	if got.err != nil || got.outcome.Outcome != WaitResultStateReached || got.outcome.State != BadgeIdle {
		t.Fatalf("WaitForBadge() = %#v, error = %v, want idle", got.outcome, got.err)
	}
}

// TestWaitForBadgeMatchesSnapshotsAndEdges verifies badge waits against current state and subsequent lifecycle transitions.
func TestWaitForBadgeMatchesSnapshotsAndEdges(t *testing.T) {
	t.Parallel()

	t.Run("Should keep idle waits open until restart work settles (UT-009)", func(t *testing.T) {
		t.Parallel()
		until := map[Badge]struct{}{BadgeIdle: {}}
		info := &Info{ID: "child", State: StateStopped, StopReason: store.StopShutdown}
		for _, phase := range []string{"held", "claimed", "unchecked", "asking"} {
			info.Restart = restartProjection(info, &store.SessionInterruption{State: phase})
			if waitEdgeMatches(until, waitEdgeForBadge(info, BadgeForInfo(info))) {
				t.Fatalf("idle wait ended during %s", phase)
			}
		}
		info.Restart = restartProjection(info, nil)
		if !waitEdgeMatches(until, waitEdgeForBadge(info, BadgeForInfo(info))) {
			t.Fatal("idle wait did not end after release")
		}
	})
	t.Run("Should check the upgraded child before releasing its idle wait (UT-009)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openManagerInputQueueStore(t)
		h, child, _ := newWaitTestHarness(t, WithSessionInputQueueStore(db))
		registerManagerInputQueueWorkspace(t, db, h)
		registerManagerInputQueueSession(t, db, h, child)
		if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		meta := readMeta(t, child.MetaPath())
		if _, err := db.DB().ExecContext(ctx, `UPDATE sessions SET state = 'stopped', stop_seq = ?,
 stop_actor = ?, stop_reason = 'shutdown', stop_detail = ? WHERE id = ?`,
			meta.StopSeq, meta.StopActor, meta.StopDetail, child.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO session_interruptions
 (id,session_id,profile_id,workspace_id,interrupted_at,state,updated_at)
 SELECT 'upgrade',id,profile_id,workspace_id,updated_at,'unchecked',updated_at FROM sessions WHERE id = ?`,
			child.ID); err != nil {
			t.Fatal(err)
		}
		wait := startBadgeWait(
			t,
			h.manager,
			WaitRequest{SessionID: child.ID, Until: []Badge{BadgeIdle}, Timeout: time.Minute},
		)
		assertWaitReachedIdle(t, wait)
		if row, err := db.SessionInterruption(ctx, child.ID, ""); err != nil || row != nil {
			t.Fatalf("unchecked child after the idle wait = %+v, %v", row, err)
		}
	})
	t.Run("Should release an idle wait only after the claimed turn finishes (UT-009)", func(t *testing.T) {
		t.Parallel()
		db := openManagerInputQueueStore(t)
		h, child, clock := newWaitTestHarness(t, WithSessionInputQueueStore(db), WithSessionPromptAdmissionStore(db))
		registerManagerInputQueueWorkspace(t, db, h)
		registerManagerInputQueueSession(t, db, h, child)
		meta := child.Meta()
		cp := restartCheckpointFromMeta(&meta, "interrupted-child")
		if err := h.manager.appendRestartEvent(
			t.Context(),
			&meta,
			restartInterruptedEvent,
			cp,
			"Interrupted.",
		); err != nil {
			t.Fatal(err)
		}
		wait := startBadgeWait(
			t,
			h.manager,
			WaitRequest{SessionID: child.ID, Until: []Badge{BadgeIdle}, Timeout: time.Minute},
		)
		awaitWaitTimerCount(t, clock, 1)
		assertWaitsPending(t, h.manager.waitRegistry, child.ID, 1)
		hold := h.manager.claimRestartInput(child.ID)
		if hold == nil {
			t.Fatal("expected restart claim")
		}
		claim := InterruptionClaim{
			SessionID:      child.ID,
			InterruptionID: interruptionID(child.ID, cp.TurnID),
			Actor:          "boot",
		}
		if _, err := h.manager.admitRestartContinuation(t.Context(), child, cp, claim); err != nil {
			t.Fatal(err)
		}
		assertWaitsPending(t, h.manager.waitRegistry, child.ID, 1)
		h.manager.finishRestartInput(t.Context(), child.ID, hold, true, false)
		got := awaitWaitCall(t, wait)
		if got.err != nil || got.outcome.Outcome != WaitResultStateReached ||
			(got.outcome.State != BadgeIdle && got.outcome.State != BadgeDone) {
			t.Fatalf("wait after continuation = %+v", got)
		}
	})
	for _, failurePoint := range []string{"startup", "delivery"} {
		t.Run("Should publish idle after prompt "+failurePoint+" fails", func(t *testing.T) {
			t.Parallel()
			edges := make(chan hookspkg.SessionAttentionChangedPayload, 8)
			h, session, _ := newWaitTestHarness(t, WithHookSet(HookSet{
				Attention: attentionHookFunc(
					func(_ context.Context, event hookspkg.SessionAttentionChangedPayload) (hookspkg.SessionAttentionChangedPayload, error) {
						edges <- event
						return event, nil
					},
				),
			}))
			for len(edges) > 0 {
				<-edges
			}
			startupErr := errors.New("provider could not start prompt")
			var waiting <-chan waitCallResult
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				waiting = startBadgeWait(t, h.manager, WaitRequest{
					SessionID: session.ID, Until: []Badge{BadgeIdle}, Timeout: time.Minute,
				})
				awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
				if failurePoint == "startup" {
					return nil, startupErr
				}
				source := make(chan acp.AgentEvent)
				close(source)
				return source, nil
			}
			if _, err := h.manager.PromptWithOpts(t.Context(), session.ID, PromptOpts{
				Message:         "Read the workspace note",
				PrepareDelivery: func(context.Context, PromptDeliveryInfo) error { return startupErr },
			}); !errors.Is(err, startupErr) {
				t.Fatalf("Prompt() error = %v, want startup failure", err)
			}
			if len(edges) != 2 {
				t.Fatalf("attention edges = %d, want running and settled idle", len(edges))
			}
			<-edges
			settled := <-edges
			if settled.From != string(BadgeRunning) || settled.To != string(BadgeIdle) {
				t.Fatalf("settled edge = %s -> %s, want running -> idle", settled.From, settled.To)
			}
			if info := session.Info(); info.Liveness != nil && info.Liveness.Activity != nil {
				t.Fatal("failed prompt retained runtime activity after settlement")
			}
			got := awaitWaitCall(t, waiting)
			if got.err != nil || got.outcome.Outcome != WaitResultStateReached || got.outcome.State != BadgeIdle {
				t.Fatalf("WaitForBadge() = %#v, error = %v, want settled idle", got.outcome, got.err)
			}
		})
	}

	t.Run("Should publish one settled prompt edge with or without visible presence", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name    string
			visible bool
			want    Badge
		}{
			{name: "Should settle a visible prompt to idle", visible: true, want: BadgeIdle},
			{name: "Should settle an unseen prompt to done", want: BadgeDone},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				edges := make(chan hookspkg.SessionAttentionChangedPayload, 8)
				h, session, _ := newWaitTestHarness(t, WithHookSet(HookSet{
					Attention: attentionHookFunc(
						func(_ context.Context, event hookspkg.SessionAttentionChangedPayload) (hookspkg.SessionAttentionChangedPayload, error) {
							edges <- event
							return event, nil
						},
					),
				}))
				h.manager.attentionStore = newPresenceAttentionStore()
				if tc.visible {
					if _, err := h.manager.SessionPresence(t.Context(), session.ID, "", true); err != nil {
						t.Fatalf("SessionPresence() error = %v", err)
					}
				}
				for len(edges) > 0 {
					<-edges
				}
				source := make(chan acp.AgentEvent, 1)
				closeSource := sync.OnceFunc(func() { close(source) })
				t.Cleanup(closeSource)
				h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					return source, nil
				}
				running := startBadgeWait(t, h.manager, WaitRequest{
					SessionID: session.ID, Until: []Badge{BadgeRunning}, Timeout: time.Minute,
				})
				awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
				output, err := h.manager.Prompt(t.Context(), session.ID, "Read the workspace note")
				if err != nil {
					t.Fatalf("Prompt() error = %v", err)
				}
				started := awaitWaitCall(t, running)
				if started.err != nil || started.outcome.State != BadgeRunning {
					t.Fatalf("WaitForBadge(running) = %#v, error = %v", started.outcome, started.err)
				}
				wait := startBadgeWait(t, h.manager, WaitRequest{
					SessionID: session.ID, Until: []Badge{BadgeIdle}, Timeout: time.Minute,
				})
				awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
				source <- acp.AgentEvent{Type: acp.EventTypeDone, StopReason: "end_turn"}
				closeSource()
				collectEvents(t, output)
				got := awaitWaitCall(t, wait)
				if got.err != nil || got.outcome.Outcome != WaitResultStateReached || got.outcome.State != tc.want {
					t.Fatalf("WaitForBadge() = %#v, error = %v, want %s", got.outcome, got.err, tc.want)
				}
				if len(edges) != 2 {
					t.Fatalf("attention edges = %d, want one start and one settled transition", len(edges))
				}
				edge := <-edges
				if edge.From != string(BadgeIdle) || edge.To != string(BadgeRunning) {
					t.Fatalf("attention edge = %s -> %s, want idle -> running", edge.From, edge.To)
				}
				edge = <-edges
				if edge.From != string(BadgeRunning) || edge.To != string(tc.want) {
					t.Fatalf("attention edge = %s -> %s, want running -> %s", edge.From, edge.To, tc.want)
				}
			})
		}
	})

	t.Run("Should return immediately when the snapshot already satisfies the predicate", func(t *testing.T) {
		t.Parallel()

		logs := newCaptureLogHandler()
		h, session, _ := newWaitTestHarness(t, WithLogger(slog.New(logs)))
		outcome, err := h.manager.WaitForBadge(testutil.Context(t), WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeIdle},
			Timeout:   time.Minute,
		})
		if err != nil {
			t.Fatalf("WaitForBadge() error = %v", err)
		}
		if outcome.Outcome != WaitResultStateReached || outcome.State != BadgeIdle {
			t.Fatalf("WaitForBadge() = %#v, want immediate idle", outcome)
		}
		assertWaitCompletionLog(t, logs, WaitResultStateReached)
	})

	t.Run("Should preserve a matching edge that is left before the waiter runs", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
		})
		awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
		info := session.Info()
		h.manager.publishWaitBadgeEdge(info, BadgeWaitingForInput)
		h.manager.publishWaitBadgeEdge(info, BadgeRunning)

		got := awaitWaitCall(t, result)
		if got.err != nil {
			t.Fatalf("WaitForBadge() error = %v", got.err)
		}
		if got.outcome.Outcome != WaitResultStateReached || got.outcome.State != BadgeWaitingForInput {
			t.Fatalf("WaitForBadge() = %#v, want buffered waiting-for-input edge", got.outcome)
		}
	})

	t.Run("Should treat done as satisfying idle", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		session.mu.Lock()
		session.Liveness = &store.SessionLivenessMeta{
			Activity: &store.SessionActivityMeta{TurnID: "turn-running"},
		}
		session.mu.Unlock()
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeIdle},
			Timeout:   time.Minute,
		})
		awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
		h.manager.publishWaitBadgeEdge(session.Info(), BadgeDone)
		got := awaitWaitCall(t, result)
		if got.err != nil || got.outcome.State != BadgeDone {
			t.Fatalf("WaitForBadge(done satisfies idle) = %#v, error = %v", got.outcome, got.err)
		}
	})

	t.Run("Should release a wait for idle or failed after a failed turn", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		session.mu.Lock()
		session.EndedEarlyTurnID = store.FailedTurnMark("turn-1")
		session.mu.Unlock()
		failed := session.Info()
		outcome, err := h.manager.WaitForBadge(testutil.Context(t), WaitRequest{
			SessionID: session.ID, Until: []Badge{BadgeIdle}, Timeout: time.Minute,
		})
		if err != nil || outcome.Outcome != WaitResultStateReached || outcome.State != BadgeNeedsAttention {
			t.Fatalf("WaitForBadge(idle) = %#v, error = %v, want the failed turn", outcome, err)
		}

		session.mu.Lock()
		session.Liveness = &store.SessionLivenessMeta{
			Activity: &store.SessionActivityMeta{TurnID: "turn-running"},
		}
		session.mu.Unlock()
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID, Until: []Badge{BadgeFailed}, Timeout: time.Minute,
		})
		awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
		h.manager.publishWaitBadgeEdge(failed, BadgeForInfo(failed))
		got := awaitWaitCall(t, result)
		if got.err != nil || got.outcome.Outcome != WaitResultStateReached ||
			got.outcome.State != BadgeNeedsAttention {
			t.Fatalf("WaitForBadge(failed) = %#v, error = %v, want the failed turn", got.outcome, got.err)
		}
	})

	t.Run("Should use the settled set when until is omitted", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		outcome, err := h.manager.WaitForBadge(testutil.Context(t), WaitRequest{
			SessionID: session.ID,
			Timeout:   time.Minute,
		})
		if err != nil {
			t.Fatalf("WaitForBadge(default settled set) error = %v", err)
		}
		if outcome.Outcome != WaitResultStateReached || outcome.State != BadgeIdle {
			t.Fatalf("WaitForBadge(default settled set) = %#v, want idle", outcome)
		}
	})
}

func TestWaitForBadgeRejectsInvalidRequests(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		req  WaitRequest
	}{
		{
			name: "Should reject an unknown badge",
			req:  WaitRequest{SessionID: "sess", Until: []Badge{"sleeping"}, Timeout: time.Second},
		},
		{name: "Should reject a zero timeout", req: WaitRequest{SessionID: "sess", Timeout: 0}},
		{name: "Should reject a negative timeout", req: WaitRequest{SessionID: "sess", Timeout: -time.Second}},
		{
			name: "Should reject a timeout above the service cap",
			req:  WaitRequest{SessionID: "sess", Timeout: WaitTimeoutMax + time.Nanosecond},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			h, _, _ := newWaitTestHarness(t)
			_, err := h.manager.WaitForBadge(testutil.Context(t), test.req)
			if !errors.Is(err, ErrWaitValidation) {
				t.Fatalf("WaitForBadge() error = %v, want ErrWaitValidation", err)
			}
			if count := waitRegistrationCount(h.manager, test.req.SessionID); count != 0 {
				t.Fatalf("registered waits = %d, want 0", count)
			}
		})
	}
}

func TestWaitForBadgeHandlesIdentityConcurrencyAndCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should return session gone when the pinned transcript epoch changes", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		info := session.Info()
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
			Epoch:     info.TranscriptEpoch,
		})
		awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
		changed := *info
		changed.TranscriptEpoch++
		h.manager.publishWaitBadgeEdge(&changed, BadgeWaitingForInput)

		got := awaitWaitCall(t, result)
		if got.err != nil || got.outcome.Outcome != WaitResultSessionGone {
			t.Fatalf("WaitForBadge(epoch mismatch) = %#v, error = %v", got.outcome, got.err)
		}
	})

	t.Run("Should fan one transition out to concurrent waiters", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		first := startBadgeWait(
			t,
			h.manager,
			WaitRequest{SessionID: session.ID, Until: []Badge{BadgeWaitingForAuth}, Timeout: time.Minute},
		)
		second := startBadgeWait(
			t,
			h.manager,
			WaitRequest{SessionID: session.ID, Until: []Badge{BadgeWaitingForAuth}, Timeout: time.Minute},
		)
		awaitWaitRegistrationCount(t, h.manager, session.ID, 2)
		h.manager.publishWaitBadgeEdge(session.Info(), BadgeWaitingForAuth)

		for index, result := range []<-chan waitCallResult{first, second} {
			got := awaitWaitCall(t, result)
			if got.err != nil || got.outcome.State != BadgeWaitingForAuth {
				t.Fatalf("waiter %d = %#v, error = %v", index, got.outcome, got.err)
			}
		}
		awaitWaitRegistrationCount(t, h.manager, session.ID, 0)
	})

	t.Run("Should report cancellation during the initial status read", func(t *testing.T) {
		t.Parallel()

		logs := newCaptureLogHandler()
		h, session, _ := newWaitTestHarness(t, WithLogger(slog.New(logs)))
		ctx, cancel := context.WithCancel(testutil.Context(t))
		cancel()
		got, err := h.manager.WaitForBadge(ctx, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
		})
		if err != nil || got.Outcome != WaitResultCanceled {
			t.Fatalf("WaitForBadge() = %#v, error = %v", got, err)
		}
		if count := waitRegistrationCount(h.manager, session.ID); count != 0 {
			t.Fatalf("registered waits = %d, want 0", count)
		}
		assertWaitCompletionLog(t, logs, WaitResultCanceled)
	})

	t.Run("Should remove a canceled waiter", func(t *testing.T) {
		t.Parallel()

		logs := newCaptureLogHandler()
		h, session, _ := newWaitTestHarness(t, WithLogger(slog.New(logs)))
		ctx, cancel := context.WithCancel(testutil.Context(t))
		result := startBadgeWaitWithContext(ctx, t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
		})
		awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
		cancel()

		got := awaitWaitCall(t, result)
		if got.err != nil || got.outcome.Outcome != WaitResultCanceled {
			t.Fatalf("WaitForBadge(canceled) = %#v, error = %v", got.outcome, got.err)
		}
		awaitWaitRegistrationCount(t, h.manager, session.ID, 0)
		assertWaitCompletionLog(t, logs, WaitResultCanceled)
	})

	t.Run("Should report session gone when deletion fans out", func(t *testing.T) {
		t.Parallel()

		logs := newCaptureLogHandler()
		h, session, _ := newWaitTestHarness(t, WithLogger(slog.New(logs)))
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
		})
		awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
		h.manager.publishWaitSessionGone(session.Info())

		got := awaitWaitCall(t, result)
		if got.err != nil || got.outcome.Outcome != WaitResultSessionGone {
			t.Fatalf("WaitForBadge(gone) = %#v, error = %v", got.outcome, got.err)
		}
		awaitWaitRegistrationCount(t, h.manager, session.ID, 0)
		assertWaitCompletionLog(t, logs, WaitResultSessionGone)
	})
}

func TestWaitForBadgeEnforcesBoundsAndGaplessResume(t *testing.T) {
	t.Parallel()

	t.Run("Should reject the thirty-third concurrent wait", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		ctx, cancel := context.WithCancel(testutil.Context(t))
		defer cancel()
		results := make([]<-chan waitCallResult, 0, WaitMaxPerSession)
		for range WaitMaxPerSession {
			results = append(results, startBadgeWaitWithContext(ctx, t, h.manager, WaitRequest{
				SessionID: session.ID,
				Until:     []Badge{BadgeWaitingForInput},
				Timeout:   time.Minute,
			}))
		}
		awaitWaitRegistrationCount(t, h.manager, session.ID, WaitMaxPerSession)
		_, err := h.manager.WaitForBadge(testutil.Context(t), WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Second,
		})
		if !errors.Is(err, ErrWaitLimit) {
			t.Fatalf("WaitForBadge(33rd) error = %v, want ErrWaitLimit", err)
		}
		cancel()
		for _, result := range results {
			got := awaitWaitCall(t, result)
			if got.err != nil || got.outcome.Outcome != WaitResultCanceled {
				t.Fatalf("canceled bounded waiter = %#v, error = %v", got.outcome, got.err)
			}
		}
	})

	t.Run("Should keep a timed out registration gapless through resume", func(t *testing.T) {
		t.Parallel()

		h, session, clock := newWaitTestHarness(t)
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
		})
		awaitWaitTimerCount(t, clock, 1)
		clock.Advance(time.Minute)
		timedOut := awaitWaitCall(t, result)
		if timedOut.err != nil || timedOut.outcome.Outcome != WaitResultTimeout ||
			timedOut.outcome.Waited != time.Minute || timedOut.outcome.ResumeID == "" {
			t.Fatalf("WaitForBadge(timeout) = %#v, error = %v", timedOut.outcome, timedOut.err)
		}
		h.manager.publishWaitBadgeEdge(session.Info(), BadgeWaitingForInput)

		resumed, err := h.manager.WaitForBadge(testutil.Context(t), WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
			ResumeID:  timedOut.outcome.ResumeID,
		})
		if err != nil {
			t.Fatalf("WaitForBadge(resume) error = %v", err)
		}
		if resumed.Outcome != WaitResultStateReached || resumed.State != BadgeWaitingForInput {
			t.Fatalf("WaitForBadge(resume) = %#v, want buffered state", resumed)
		}
	})

	t.Run("Should expire a detached registration after the resume grace", func(t *testing.T) {
		t.Parallel()

		h, session, clock := newWaitTestHarness(t)
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
		})
		awaitWaitTimerCount(t, clock, 1)
		clock.Advance(time.Minute)
		timedOut := awaitWaitCall(t, result)
		awaitWaitTimerCount(t, clock, 1)
		clock.Advance(WaitResumeGrace)

		_, err := h.manager.WaitForBadge(testutil.Context(t), WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
			ResumeID:  timedOut.outcome.ResumeID,
		})
		if !errors.Is(err, ErrWaitExpired) {
			t.Fatalf("WaitForBadge(expired resume) error = %v, want ErrWaitExpired", err)
		}
	})

	t.Run("Should report overflow instead of silently dropping the sixty-fifth edge", func(t *testing.T) {
		t.Parallel()

		logs := newCaptureLogHandler()
		h, session, clock := newWaitTestHarness(t, WithLogger(slog.New(logs)))
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
		})
		awaitWaitTimerCount(t, clock, 1)
		clock.Advance(time.Minute)
		timedOut := awaitWaitCall(t, result)
		for index := range WaitEdgeBufferSize + 1 {
			badge := BadgeRunning
			if index%2 == 1 {
				badge = BadgeHung
			}
			h.manager.publishWaitBadgeEdge(session.Info(), badge)
		}

		resumed, err := h.manager.WaitForBadge(testutil.Context(t), WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeWaitingForInput},
			Timeout:   time.Minute,
			ResumeID:  timedOut.outcome.ResumeID,
		})
		if err != nil {
			t.Fatalf("WaitForBadge(overflow resume) error = %v", err)
		}
		if resumed.Outcome != WaitResultOverflow {
			t.Fatalf("WaitForBadge(overflow resume) = %#v, want overflow", resumed)
		}
		assertWaitCompletionLog(t, logs, WaitResultTimeout)
		assertWaitCompletionLog(t, logs, WaitResultOverflow)
	})

	t.Run("Should deliver stopped before removing the active registration", func(t *testing.T) {
		t.Parallel()

		h, session, _ := newWaitTestHarness(t)
		result := startBadgeWait(t, h.manager, WaitRequest{
			SessionID: session.ID,
			Until:     []Badge{BadgeStopped},
			Timeout:   time.Minute,
		})
		awaitWaitRegistrationCount(t, h.manager, session.ID, 1)
		h.manager.publishWaitBadgeEdge(session.Info(), BadgeStopped)
		got := awaitWaitCall(t, result)
		if got.err != nil || got.outcome.Outcome != WaitResultStateReached || got.outcome.State != BadgeStopped {
			t.Fatalf("WaitForBadge(stopped) = %#v, error = %v", got.outcome, got.err)
		}
		awaitWaitRegistrationCount(t, h.manager, session.ID, 0)
	})
}

func assertWaitCompletionLog(t *testing.T, logs *captureLogHandler, outcome WaitResult) {
	t.Helper()
	for _, record := range logs.Records() {
		if record.Message != "session.wait.completed" || record.Attrs["outcome"] != string(outcome) {
			continue
		}
		if record.Attrs["session_id"] == "" || record.Attrs["duration_ms"] == "" ||
			record.Attrs["predicate"] == "" {
			t.Fatalf("wait completion attrs = %#v, want session, duration, and predicate", record.Attrs)
		}
		return
	}
	t.Fatalf("wait completion outcome %q missing from records %#v", outcome, logs.Records())
}

func newWaitTestHarness(t *testing.T, opts ...Option) (*harness, *Session, *waitTestClock) {
	t.Helper()

	clock := newWaitTestClock(time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC))
	managerOpts := []Option{
		WithNow(clock.Now),
		func(manager *Manager) {
			manager.newWaitTimer = clock.NewTimer
			manager.newWaitAfterFunc = clock.AfterFunc
		},
	}
	managerOpts = append(managerOpts, opts...)
	h := newHarness(t, managerOpts...)
	cleanupTestManager(t, h.manager)
	session := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, session.ID) })
	return h, session, clock
}

func startBadgeWait(t *testing.T, manager *Manager, req WaitRequest) <-chan waitCallResult {
	t.Helper()
	return startBadgeWaitWithContext(testutil.Context(t), t, manager, req)
}

func startBadgeWaitWithContext(
	ctx context.Context,
	t *testing.T,
	manager *Manager,
	req WaitRequest,
) <-chan waitCallResult {
	t.Helper()
	result := make(chan waitCallResult, 1)
	go func() {
		outcome, err := manager.WaitForBadge(ctx, req)
		result <- waitCallResult{outcome: outcome, err: err}
	}()
	return result
}

func awaitWaitCall(t *testing.T, result <-chan waitCallResult) waitCallResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for badge wait result")
		return waitCallResult{}
	}
}

func awaitWaitRegistrationCount(t *testing.T, manager *Manager, sessionID string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if got := waitRegistrationCount(manager, sessionID); got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("wait registrations for %q did not reach %d", sessionID, want)
		}
		runtime.Gosched()
	}
}

func waitRegistrationCount(manager *Manager, sessionID string) int {
	manager.waitRegistry.mu.Lock()
	defer manager.waitRegistry.mu.Unlock()
	return len(manager.waitRegistry.bySession[sessionID])
}

type waitTestClock struct {
	mu     sync.Mutex
	now    time.Time
	timers map[*waitTestTimer]struct{}
}

type waitTestTimer struct {
	clock    *waitTestClock
	deadline time.Time
	channel  chan time.Time
	callback func()
	stopped  bool
}

func newWaitTestClock(now time.Time) *waitTestClock {
	return &waitTestClock{now: now, timers: make(map[*waitTestTimer]struct{})}
}

func (c *waitTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *waitTestClock) NewTimer(duration time.Duration) waitTimer {
	return c.addTimer(duration, nil)
}

func (c *waitTestClock) AfterFunc(duration time.Duration, callback func()) waitTimer {
	return c.addTimer(duration, callback)
}

func (c *waitTestClock) addTimer(duration time.Duration, callback func()) *waitTestTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &waitTestTimer{
		clock: c, deadline: c.now.Add(duration), channel: make(chan time.Time, 1), callback: callback,
	}
	c.timers[timer] = struct{}{}
	return timer
}

func (c *waitTestClock) Advance(duration time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(duration)
	now := c.now
	due := make([]*waitTestTimer, 0)
	for timer := range c.timers {
		if timer.stopped || timer.deadline.After(now) {
			continue
		}
		timer.stopped = true
		delete(c.timers, timer)
		due = append(due, timer)
	}
	c.mu.Unlock()
	for _, timer := range due {
		if timer.callback != nil {
			timer.callback()
			continue
		}
		timer.channel <- now
	}
}

func (c *waitTestClock) activeTimerCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}

func (t *waitTestTimer) Channel() <-chan time.Time {
	return t.channel
}

func (t *waitTestTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped {
		return false
	}
	t.stopped = true
	delete(t.clock.timers, t)
	return true
}

func awaitWaitTimerCount(t *testing.T, clock *waitTestClock, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if got := clock.activeTimerCount(); got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("active wait timers did not reach %d", want)
		}
		runtime.Gosched()
	}
}

func TestWaitingSignalsAtSettleAndClose(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		kind    WorkSignalKind
		seen    bool
		expired bool
	}{
		{name: "child closure", kind: WorkSignalActiveChild},
		{name: "reply closure", kind: WorkSignalAwaitingReply},
		{name: "monitor closure", kind: WorkSignalActiveMonitor},
		{name: "monitor expiration", kind: WorkSignalActiveMonitor, expired: true},
		{name: "already seen monitor closure", kind: WorkSignalActiveMonitor, seen: true},
	} {
		t.Run("Should revalidate before settle and publish one edge on "+tc.name, func(t *testing.T) {
			kind := tc.kind
			t.Parallel()
			edges := make(chan hookspkg.SessionAttentionChangedPayload, 32)
			h, target, _ := newWaitTestHarness(t, WithHookSet(HookSet{Attention: attentionHookFunc(
				func(_ context.Context, event hookspkg.SessionAttentionChangedPayload) (hookspkg.SessionAttentionChangedPayload, error) {
					edges <- event
					return event, nil
				},
			)}))
			h.manager.attentionStore = newPresenceAttentionStore()
			var open atomic.Bool
			h.manager.SetWorkSignalSources(WorkSignalSource{Kind: kind, Source: SignalSourceFunc(
				func(context.Context, string) ([]WorkSignal, error) {
					if !open.Load() {
						return nil, nil
					}
					now := h.manager.now()
					return []WorkSignal{{Kind: kind, Ref: "pending", Since: now, ValidUntil: now.Add(time.Hour)}}, nil
				},
			)})
			if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
				t.Fatal(err)
			}
			for len(edges) > 0 {
				<-edges
			}
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				open.Store(true)
				source := make(chan acp.AgentEvent, 1)
				source <- acp.AgentEvent{Type: acp.EventTypeDone, StopReason: "end_turn"}
				close(source)
				return source, nil
			}
			output, err := h.manager.Prompt(t.Context(), target.ID, "Wait for the pending work")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, output)
			if got := BadgeForInfo(target.Info()); got != BadgeWaiting {
				t.Fatalf("settled badge = %s", got)
			}
			outcome, err := h.manager.WaitForBadge(
				t.Context(),
				WaitRequest{SessionID: target.ID, Until: []Badge{BadgeIdle}, Timeout: time.Second},
			)
			if err != nil || outcome.State != BadgeWaiting || outcome.Outcome != WaitResultStateReached {
				t.Fatalf("idle wait = %#v, %v", outcome, err)
			}
			for range 3 {
				if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
					t.Fatal(err)
				}
			}
			for len(edges) > 0 {
				if edge := <-edges; edge.To == string(BadgeDone) {
					t.Fatal("finished while waiting")
				}
			}
			if tc.seen {
				lease, err := h.manager.SessionPresence(t.Context(), target.ID, "", true)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := h.manager.SessionPresence(t.Context(), target.ID, lease, false); err != nil {
					t.Fatal(err)
				}
			}
			now := h.manager.now()
			if tc.expired {
				now = now.Add(2 * time.Hour)
			} else {
				open.Store(false)
			}
			for range 3 {
				if err := h.manager.Supervise(t.Context(), now); err != nil {
					t.Fatal(err)
				}
			}
			want, class := BadgeDone, AttentionFinished
			if tc.seen {
				want, class = BadgeIdle, AttentionNone
			}
			if got := BadgeForInfo(target.Info()); got != want {
				t.Fatalf("closed badge = %s, want %s", got, want)
			}
			if len(edges) != 1 {
				t.Fatalf("closing edges = %d, want one", len(edges))
			}
			edge := <-edges
			if edge.From != string(BadgeWaiting) || edge.To != string(want) || edge.Class != string(class) {
				t.Fatalf("closing edge = %#v", edge)
			}
		})
	}
	t.Run("Should retain unknown inspection as attention at settle", func(t *testing.T) {
		t.Parallel()
		edges := make(chan hookspkg.SessionAttentionChangedPayload, 16)
		h, target, _ := newWaitTestHarness(t, WithHookSet(HookSet{Attention: attentionHookFunc(
			func(_ context.Context, event hookspkg.SessionAttentionChangedPayload) (hookspkg.SessionAttentionChangedPayload, error) {
				edges <- event
				return event, nil
			},
		)}))
		h.manager.attentionStore = newPresenceAttentionStore()
		h.manager.SetWorkSignalSources(
			WorkSignalSource{
				Kind: WorkSignalAwaitingReply,
				Source: SignalSourceFunc(
					func(context.Context, string) ([]WorkSignal, error) { return nil, errors.New("inspection unavailable") },
				),
			},
		)
		output, err := h.manager.Prompt(t.Context(), target.ID, "Wait for a reply")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, output)
		if got := BadgeForInfo(target.Info()); got != BadgeNeedsAttention {
			t.Fatalf("badge = %s", got)
		}
		for len(edges) > 0 {
			if edge := <-edges; edge.To == string(BadgeDone) {
				t.Fatal("failed inspection published finished")
			}
		}
	})
}
