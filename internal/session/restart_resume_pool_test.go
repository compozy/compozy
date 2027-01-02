package session

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// Invariant: restart recovery resumes eligible ordinary sessions with bounded concurrency while
// instance mains go first, a parent settles before its child, and sessions sharing a worktree keep
// their serial order. Owner: session restart continuation.
func TestRestartResumePool(t *testing.T) {
	t.Parallel()
	t.Run("Should continue an upgraded turn once after admission opens", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var gate admission.Gate
		h, target := interruptedRestartSession(t, WithWorkAdmissionChecker(&gate))
		m := h.manager
		m.SetRestartPolicy(m.now(), time.Time{}, false)
		db := m.inputQueueStore.(*globaldb.GlobalDB)
		_, err := db.DB().ExecContext(ctx, `UPDATE session_interruptions SET
 id = 'upgrade-' || session_id, turn_id = '', restart_id = '', state = 'unchecked', reason = ''
 WHERE session_id = ? AND state = 'held'`, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		lease, err := gate.Acquire("update")
		if err != nil {
			t.Fatal(err)
		}
		if err := m.RunInterruptionUpgrade(ctx); err != nil {
			t.Fatal(err)
		}
		row, err := db.SessionInterruption(ctx, target.ID, "")
		if err != nil || row == nil || row.State != store.InterruptionHeld || row.TurnID == "" {
			t.Fatalf("upgraded interruption = %+v, %v", row, err)
		}
		attempts := func(want int) {
			t.Helper()
			rows, err := m.Events(ctx, target.ID, store.EventQuery{Type: restartAttemptEvent, Limit: 2})
			if err != nil || len(rows) != want {
				t.Fatalf("attempts = %d, want %d, error = %v", len(rows), want, err)
			}
		}
		attempts(0)
		if _, live := m.Get(target.ID); live || len(managerPromptCalls(h)) != 1 {
			t.Fatal("provider received work during drain")
		}
		if !lease.Release() {
			t.Fatal("lost drain lease")
		}
		m.ResumeQueuedInputDispatch()
		m.ResumeQueuedInputDispatch()
		waitForCondition(t, "upgraded continuation", func() bool { return len(managerPromptCalls(h)) >= 2 })
		if err := m.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := m.bootResumeAttempt(ctx, target.ID, false, &restartAttempt{number: 1}); err != nil {
			t.Fatal(err)
		}
		attempts(1)
		calls := managerPromptCalls(h)
		if len(calls) != 2 || !strings.Contains(calls[1].Message, "The daemon restarted") {
			t.Fatalf("provider calls = %+v", calls)
		}
	})
	// Recovery owns dispatch order even when input arrives before a provider exists.
	for _, tc := range []struct {
		name                                                                        string
		interrupted, disabled, stopped, paused, completedDuringDrain, operatorQueue bool
	}{
		{name: "Should keep inactive work open to manual input after an explicit stop", interrupted: true, stopped: true},
		{name: "Should accept a queued operator message after a daemon stop", interrupted: true, stopped: true, operatorQueue: true},
		{name: "Should admit manual input during a recovery pause", interrupted: true, paused: true},
		{name: "Should deliver queued input when the captured turn completes during drain", completedDuringDrain: true},
		{name: "Should reopen a settled shutdown session for queued work without repeating its turn"},
		{name: "Should continue the interrupted turn before queued input after two shutdowns", interrupted: true},
		{
			name:        "Should admit manual input before the pool when automatic continuation is disabled",
			interrupted: true, disabled: true,
		},
	} {
		interruptedTurn := tc.interrupted
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openManagerInputQueueStore(t)
			h := newHarness(
				t,
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
				WithDaemonShutdownTurnGrace(
					daemonShutdownTurnTerminalGrace,
				),
				WithSessionPromptAdmissionStore(db),
				WithSessionInputQueueStore(db),
			)
			registerManagerInputQueueWorkspace(t, db, h)
			target := createSession(t, h)
			registerManagerInputQueueSession(t, db, h, target)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			if interruptedTurn {
				h.driver.promptHook = restartPromptUntilProcessExit(t)
			}
			stream, err := h.manager.Prompt(ctx, target.ID, "initial work")
			if err != nil {
				t.Fatal(err)
			}
			if !interruptedTurn {
				collectEvents(t, stream)
				if tc.completedDuringDrain {
					meta := target.Meta()
					if err := h.manager.appendRestartEvent(
						ctx,
						&meta,
						restartInterruptedEvent,
						*meta.RestartBoundary,
						"Interrupted.",
					); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if interruptedTurn {
				collectEvents(t, stream)
			}
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			simulateDaemonRestart(h.manager)
			if tc.stopped || tc.paused {
				var cutoff time.Time
				if tc.stopped {
					if err := h.manager.PrepareDaemonShutdown(ctx, false); err != nil {
						t.Fatal(err)
					}
					cutoff = h.manager.now()
					simulateDaemonRestart(h.manager)
				}
				h.manager.SetRestartPolicy(h.manager.now(), cutoff, tc.paused)
			}
			if tc.disabled {
				h.resolver.mu.Lock()
				for key, workspace := range h.resolver.byRef {
					workspace.Config.Session.Restart.AutoContinue = false
					h.resolver.byRef[key] = workspace
				}
				h.resolver.mu.Unlock()
			}
			infos, err := h.manager.ListAll(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.CaptureRestartInterruptions(ctx, infos); err != nil {
				t.Fatal(err)
			}
			if tc.stopped || tc.paused {
				if _, held := h.manager.restartInputsHeld.Load(target.ID); held {
					t.Fatal("boot reserved input for a deferred interruption")
				}
				if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
					t.Fatal(err)
				}
				if settled, err := h.manager.RestartInterruptionSettled(ctx, target.ID); err != nil || settled {
					t.Fatalf("deferred interruption settled = %t, %v", settled, err)
				}
				if _, live := h.manager.Get(target.ID); live {
					t.Fatal("automatic recovery reopened a deferred session")
				}
			}
			if tc.disabled || tc.stopped || tc.paused {
				opts := SendPromptOpts{Message: "manual work"}
				if tc.operatorQueue {
					// A message from an agent or one that targets an old turn cannot reopen the session.
					for _, blocked := range []SendPromptOpts{
						{Message: "agent work", Caller: PromptCaller{Kind: "agent"}, Mode: BusyInputModeQueue},
						{Message: "stale work", Caller: PromptCaller{Kind: "human"}, Mode: BusyInputModeQueue, ExpectedTurnID: "old"},
					} {
						if _, err := h.manager.SendPrompt(
							ctx,
							target.ID,
							blocked,
						); !errors.Is(
							err,
							ErrSessionNotActive,
						) {
							t.Fatalf("explicit queue mode for %+v = %v", blocked.Caller, err)
						}
					}
					opts.Caller, opts.Mode = PromptCaller{Kind: "human"}, BusyInputModeQueue
				}
				result, err := h.manager.SendPrompt(ctx, target.ID, opts)
				if err != nil || result.Events == nil {
					t.Fatalf("manual input = %+v, %v", result, err)
				}
				collectEvents(t, result.Events)
				if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
					t.Fatal(err)
				}
				calls := managerPromptCalls(h)
				if len(calls) != 2 || !strings.Contains(calls[1].Message, "manual work") {
					t.Fatalf("unexpected provider calls: %+v", calls)
				}
				return
			}
			if interruptedTurn {
				_, err = h.manager.SendPrompt(
					ctx,
					target.ID,
					SendPromptOpts{Message: "stale work", Mode: BusyInputModeInterrupt, ExpectedTurnID: "turn-stale"},
				)
				if !errors.Is(err, ErrPromptNotInProgress) {
					t.Fatalf("turn-fenced input error = %v", err)
				}
				result, err := h.manager.SendPrompt(ctx, target.ID, SendPromptOpts{Message: "queued work"})
				if err != nil || result.Status != store.SessionPromptResultStatusQueued {
					t.Fatalf("boot input = %+v, %v", result, err)
				}
				if _, active := h.manager.Get(target.ID); active {
					t.Fatal("input reopened the provider before recovery")
				}
				if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
					t.Fatal(err)
				}
				simulateDaemonRestart(h.manager)
				if err := h.manager.CaptureRestartInterruptions(ctx, infos); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
					ID: "restart-queued", SessionID: target.ID, Text: "queued work", QueueCap: 3, Now: h.manager.now(),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
				t.Fatal(err)
			}
			attempts, err := h.manager.Events(ctx, target.ID, store.EventQuery{Type: restartAttemptEvent, Limit: 2})
			if err != nil || len(attempts) != 1 {
				t.Fatalf("restart attempts = %d, %v", len(attempts), err)
			}
			want := []string{"initial work", "queued work"}
			if interruptedTurn {
				want = []string{"initial work", "The daemon restarted", "queued work"}
			}
			waitForCondition(
				t,
				"restart queue dispatch",
				func() bool { return len(managerPromptCalls(h)) >= len(want) },
			)
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			calls := managerPromptCalls(h)
			if len(calls) != len(want) {
				t.Fatalf("provider calls = %d, want %d", len(calls), len(want))
			}
			for index, message := range want {
				if !strings.Contains(calls[index].Message, message) {
					t.Fatalf("prompt %d = %q, want %q", index, calls[index].Message, message)
				}
			}
		})
	}
	interrupted := func(id string, mutate ...func(*Info)) *Info {
		info := &Info{ID: id, Type: SessionTypeUser, StopReason: store.StopShutdown}
		for _, apply := range mutate {
			apply(info)
		}
		return info
	}
	childOf := func(parent string) func(*Info) {
		return func(info *Info) { info.Lineage = &store.SessionLineage{ParentSessionID: parent} }
	}
	inWorktree := func(id string) func(*Info) { return func(info *Info) { info.WorktreeID = id } }
	instanceMain := func(info *Info) { info.InstanceID = "inst-1" }

	t.Run("Should order mains first and record parent and worktree dependencies", func(t *testing.T) {
		t.Parallel()
		items := planRestartResumes([]*Info{
			interrupted("child", childOf("parent"), inWorktree("wt-1")),
			interrupted("plain"),
			nil,
			{ID: "explicit-stop", Type: SessionTypeUser, StopReason: store.StopUserCanceled},
			{ID: "spawned", Type: SessionTypeSpawned, StopReason: store.StopShutdown,
				Lineage: &store.SessionLineage{ParentSessionID: "parent", SpawnRole: DefaultSpawnRole}},
			{ID: "delegated", Type: SessionTypeSpawned, StopReason: store.StopShutdown,
				Lineage: &store.SessionLineage{SpawnRole: store.SubagentSpawnRole}},
			{ID: "internal", Type: SessionTypeSpawned, StopReason: store.StopShutdown,
				Lineage: &store.SessionLineage{SpawnRole: SpawnRoleAutoTitle}},
			interrupted("parent", inWorktree("wt-1")),
			interrupted("main", instanceMain),
			interrupted("sibling", inWorktree("wt-1")),
		})
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.id)
		}
		if want := []string{"main", "plain", "parent", "sibling", "child", "spawned"}; !slices.Equal(ids, want) {
			t.Fatalf("resume order = %v, want %v", ids, want)
		}
		wantAfter := [][]int{nil, nil, nil, {2}, {2, 3}, {2}}
		for index, item := range items {
			if !slices.Equal(item.after, wantAfter[index]) {
				t.Fatalf("item %q waits for %v, want %v", item.id, item.after, wantAfter[index])
			}
		}
	})

	t.Run("Should keep monitor owners under one unplanned parent in series", func(t *testing.T) {
		t.Parallel()
		items := planMonitorOwnerResumes([]*Info{
			interrupted("first", childOf("absent")),
			interrupted("alone"),
			interrupted("second", childOf("absent"), inWorktree("wt-1")),
			interrupted("third", childOf("absent"), inWorktree("wt-1")),
		})
		wantAfter := map[string][]int{"first": nil, "alone": nil, "second": {0}, "third": {2}}
		if len(items) != len(wantAfter) {
			t.Fatalf("planned items = %+v, want %d", items, len(wantAfter))
		}
		for _, item := range items {
			if !slices.Equal(item.after, wantAfter[item.id]) {
				t.Fatalf("owner %q waits for %v, want %v", item.id, item.after, wantAfter[item.id])
			}
		}
	})

	t.Run("Should bound concurrency and start dependents only after their owners settle", func(t *testing.T) {
		t.Parallel()
		items := []restartResumeItem{
			{id: "a"}, {id: "b"}, {id: "c"}, {id: "d", after: []int{0}}, {id: "e", after: []int{3}},
		}
		var mu sync.Mutex
		running, peak := 0, 0
		var settled []string
		release := make(chan struct{})
		entered := make(chan string, len(items))
		done := make(chan error, 1)
		go func() {
			done <- runRestartResumes(t.Context(), items, 2, func(_ context.Context, id string) {
				mu.Lock()
				running++
				peak = max(peak, running)
				for _, item := range items {
					if item.id != id {
						continue
					}
					for _, dependency := range item.after {
						if !slices.Contains(settled, items[dependency].id) {
							t.Errorf("%q started before %q settled", id, items[dependency].id)
						}
					}
				}
				mu.Unlock()
				entered <- id
				<-release
				mu.Lock()
				running--
				settled = append(settled, id)
				mu.Unlock()
			})
		}()
		first, second := <-entered, <-entered
		if got := []string{first, second}; !slices.Contains(got, "a") || !slices.Contains(got, "b") {
			t.Fatalf("first resumes = %v, want the two highest-priority sessions", got)
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatalf("runRestartResumes() error = %v", err)
		}
		if peak != 2 || len(settled) != len(items) {
			t.Fatalf("peak concurrency = %d, settled = %v; want 2 in flight and every session settled", peak, settled)
		}
	})

	t.Run("Should stop starting sessions once canceled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		var resumed []string
		err := runRestartResumes(ctx, []restartResumeItem{{id: "a"}, {id: "b"}}, 1,
			func(_ context.Context, id string) {
				resumed = append(resumed, id)
				cancel()
			})
		if !errors.Is(err, context.Canceled) || !slices.Equal(resumed, []string{"a"}) {
			t.Fatalf("runRestartResumes() = %v after resuming %v; want cancellation after the first", err, resumed)
		}
	})
}

// The session manager owns qualification. SQLite arbitrates the queue entry and the receipt.
func TestRestartClaimCompetition(t *testing.T) {
	t.Parallel()
	for _, replace := range []bool{false, true} {
		name := "Should admit one continuation during competing boot and Continue requests (UT-006)"
		if replace {
			name = "Should cancel the claimed input when an operator message wins before dispatch (UT-006)"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionPromptAdmissionStore(db), WithSessionInputQueueStore(db))
			registerManagerInputQueueWorkspace(t, db, h)
			target := createSession(t, h)
			registerManagerInputQueueSession(t, db, h, target)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			meta := target.Meta()
			cp := restartCheckpointFromMeta(&meta, "turn-interrupted")
			cp.InterruptedAt = h.manager.now()
			update := h.manager.interruptionUpdate(&meta, cp)
			if err := db.ProjectInterruption(ctx, update); err != nil {
				t.Fatal(err)
			}
			h.manager.reserveRestartInput(target.ID)
			defer h.manager.releaseBootReservations()
			var wg sync.WaitGroup
			for _, actor := range []string{"boot", "retry", "operator", "agent"} {
				wg.Go(func() {
					result, err := h.manager.admitRestartContinuation(
						ctx,
						target,
						cp,
						InterruptionClaim{Actor: actor, SessionID: target.ID, InterruptionID: update.ID},
					)
					if err != nil || result.QueueEntryID == "" {
						t.Errorf("%s admission = %+v, %v", actor, result, err)
					}
				})
			}
			wg.Wait()
			row, err := db.SessionInterruption(ctx, target.ID, "")
			if err != nil || row == nil || row.State != "claimed" || row.InputID == "" {
				t.Fatalf("claim = %+v, %v", row, err)
			}
			var count int
			if err := db.DB().
				QueryRowContext(ctx, "SELECT count(*) FROM session_input_queue WHERE session_id=? AND message_id=?", target.ID, "interruption:"+row.ID).
				Scan(&count); err != nil ||
				count != 1 {
				t.Fatalf("queue count = %d, %v", count, err)
			}
			t.Run(
				"Should reject an earlier interruption without changing the current claim (UT-008)",
				func(t *testing.T) {
					_, err := h.manager.ClaimInterruption(
						ctx,
						InterruptionClaim{SessionID: target.ID, Actor: "operator", InterruptionID: "int-older"},
					)
					refused, ok := errors.AsType[*InterruptionError](err)
					if !ok || refused.Code != "stale_interruption" {
						t.Fatalf("old claim = %v", err)
					}
					after, err := db.SessionInterruption(ctx, target.ID, "")
					if err != nil || after == nil || *after != *row {
						t.Fatalf("current interruption changed: %+v, %v", after, err)
					}
				},
			)
			if replace {
				result, err := h.manager.SendPrompt(
					ctx,
					target.ID,
					SendPromptOpts{
						Caller:         PromptCaller{Kind: "human"},
						Message:        "new work",
						MessageID:      "human-message",
						IdempotencyKey: "new-message",
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				if result.Events != nil {
					collectEvents(t, result.Events)
				}
				after, err := db.SessionInterruption(ctx, target.ID, row.ID)
				if err != nil || after == nil || after.Reason != "superseded" {
					t.Fatalf("supersession = %+v, %v", after, err)
				}
				var status string
				if err := db.DB().
					QueryRowContext(ctx, "SELECT status FROM session_input_queue WHERE id=?", row.InputID).
					Scan(&status); err != nil ||
					status != "canceled" {
					t.Fatalf("queue status = %s, %v", status, err)
				}
			}
		})
	}
}
