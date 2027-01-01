package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/worktree"
)

type recordingSpawnWakeNotifier struct {
	mu      sync.Mutex
	events  []SpawnWakeEvent
	parents []string
	err     error
	deliver func(context.Context, string, SpawnWakeEvent) error
}

func (notifier *recordingSpawnWakeNotifier) WakeSpawnCreator(
	ctx context.Context,
	creatorSessionID string,
	event SpawnWakeEvent,
) error {
	notifier.mu.Lock()
	notifier.parents = append(notifier.parents, creatorSessionID)
	notifier.events = append(notifier.events, event)
	err, deliver := notifier.err, notifier.deliver
	notifier.mu.Unlock()
	if deliver != nil {
		return deliver(ctx, creatorSessionID, event)
	}
	return err
}

func (notifier *recordingSpawnWakeNotifier) calls() ([]string, []SpawnWakeEvent) {
	notifier.mu.Lock()
	defer notifier.mu.Unlock()
	return append([]string(nil), notifier.parents...), append([]SpawnWakeEvent(nil), notifier.events...)
}

func TestSpawnWakeEventContract(t *testing.T) {
	t.Parallel()

	t.Run("Should redact and bound wake detail before validation", func(t *testing.T) {
		t.Parallel()

		rawToken := "compozy_claim_secret-value"
		event := SpawnWakeEvent{
			ChildSessionID: " child-1 ",
			ChildAgentName: " researcher ",
			Reason:         " NEEDS_ATTENTION ",
			Badge:          " WAITING-FOR-INPUT ",
			Detail:         rawToken + strings.Repeat("界", 300),
			WakeEventID:    " wake-1 ",
		}.Normalize()

		if err := event.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		if strings.Contains(event.Detail, rawToken) || !strings.Contains(event.Detail, "compozy_claim_[REDACTED]") {
			t.Fatalf("Normalize().Detail = %q, want claim token redacted", event.Detail)
		}
		if got := len([]rune(event.Detail)); got > spawnWakeTextMaxRunes {
			t.Fatalf("wake detail runes = %d, want <= %d", got, spawnWakeTextMaxRunes)
		}
	})

	t.Run("Should keep other attention causes distinct from the early-stop occurrence", func(t *testing.T) {
		t.Parallel()
		info := spawnWakeTestInfo(true)
		info.State = StateActive
		info.PendingInteractions = nil
		info.EndedEarlyTurnID = "turn-early"
		earlyID := spawnWakeEventID(info, SpawnWakeReasonNeedsAttention)
		info.StopVerificationFailed = true
		info.AttentionRevision++
		failureID := spawnWakeEventID(info, SpawnWakeReasonNeedsAttention)
		if failureID == earlyID {
			t.Fatal("a new stop-verification failure reused the early-stop alarm identity")
		}
	})

	t.Run("Should reject a badge and reason mismatch", func(t *testing.T) {
		t.Parallel()

		err := (SpawnWakeEvent{
			ChildSessionID: "child-1",
			Reason:         SpawnWakeReasonStopped,
			Badge:          BadgeFailed,
			WakeEventID:    "wake-1",
		}).Validate()
		if !errors.Is(err, ErrSpawnWakeValidation) {
			t.Fatalf("Validate() error = %v, want ErrSpawnWakeValidation", err)
		}
	})
}

func TestSpawnWakeReasonForBadge(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		badge      Badge
		wantReason SpawnWakeReason
		wantOK     bool
	}{
		{name: "Should map stopped", badge: BadgeStopped, wantReason: SpawnWakeReasonStopped, wantOK: true},
		{name: "Should map failed", badge: BadgeFailed, wantReason: SpawnWakeReasonFailed, wantOK: true},
		{name: "Should map done to completed", badge: BadgeDone, wantReason: SpawnWakeReasonCompleted, wantOK: true},
		{
			name:       "Should map waiting for auth",
			badge:      BadgeWaitingForAuth,
			wantReason: SpawnWakeReasonNeedsAttention,
			wantOK:     true,
		},
		{
			name:       "Should map waiting for input",
			badge:      BadgeWaitingForInput,
			wantReason: SpawnWakeReasonNeedsAttention,
			wantOK:     true,
		},
		{
			name:       "Should map needs attention",
			badge:      BadgeNeedsAttention,
			wantReason: SpawnWakeReasonNeedsAttention,
			wantOK:     true,
		},
		{name: "Should not wake on plain idle", badge: BadgeIdle, wantOK: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			reason, ok := spawnWakeReasonForBadge(test.badge)
			if ok != test.wantOK || reason != test.wantReason {
				t.Fatalf(
					"spawnWakeReasonForBadge(%q) = (%q, %v), want (%q, %v)",
					test.badge, reason, ok, test.wantReason, test.wantOK,
				)
			}
		})
	}
}

func TestManagerDispatchSpawnWake(t *testing.T) {
	t.Parallel()
	for _, unavailable := range []string{"unreadable", "archived", "expired"} {
		t.Run("Should recover other shutdown wakes when one child is "+unavailable, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			notifier := &recordingSpawnWakeNotifier{}
			h := newHarness(t, WithSpawnWakeNotifier(notifier), WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
			parent := createSession(t, h)
			var infos []*Info
			for range 2 {
				child, err := h.manager.Spawn(t.Context(), &SpawnOpts{ParentSessionID: parent.ID,
					AgentName: "coder", TTL: time.Hour, NotifyCreator: true})
				if err != nil {
					t.Fatal(err)
				}
				if err := h.manager.StopWithCause(t.Context(), child.ID, CauseShutdown, "daemon restart"); err != nil {
					t.Fatal(err)
				}
				info, err := h.manager.Status(t.Context(), child.ID)
				if err != nil {
					t.Fatal(err)
				}
				infos = append(infos, info)
			}
			switch unavailable {
			case "archived":
				infos[0].ArchivedAt = new(h.manager.now())
			case "expired":
				infos[0].Lineage.TTLExpiresAt = new(h.manager.now().Add(-time.Second))
			}
			open := h.manager.openQueryStore
			h.manager.openQueryStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
				if unavailable == "unreadable" && owner.SessionID == infos[0].ID {
					return nil, errors.New("child transcript unavailable")
				}
				return open(ctx, owner, path)
			}
			if err := h.manager.recoverSpawnShutdownWakes(t.Context(), infos); err != nil {
				t.Fatal(err)
			}
			_, wakes := notifier.calls()
			if len(wakes) != 1 || wakes[0].ChildSessionID != infos[1].ID {
				t.Fatalf("recovered wakes = %+v, want only the readable child", wakes)
			}
			if unavailable == "unreadable" && (!strings.Contains(logs.String(), infos[0].ID) ||
				!strings.Contains(logs.String(), "child transcript unavailable")) {
				t.Fatalf("failed child recovery has no diagnostic: %s", logs.String())
			}
		})
	}
	t.Run("Should suppress a stale shutdown wake after the worker resumes", func(t *testing.T) {
		t.Parallel()
		notifier := &recordingSpawnWakeNotifier{}
		h := newHarness(t, WithSpawnWakeNotifier(notifier))
		cleanupTestManager(t, h.manager)
		parent := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
		ctx := t.Context()
		child, err := h.manager.Spawn(ctx, &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, NotifyCreator: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
		if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		stopped, err := h.manager.Status(ctx, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		outcome, err := ReadShutdownOutcome(ctx, h.manager, child.ID)
		if err != nil || outcome.StopID == "" {
			t.Fatalf("shutdown receipt = %+v, %v", outcome, err)
		}
		wake := &acp.PromptSyntheticMeta{ChildSessionID: child.ID, Reason: string(SpawnWakeReasonStopped),
			WakeEventID: shutdownWakePrefix(child.ID) + outcome.StopID}
		if err := h.manager.validateSpawnWake(ctx, parent.ID, wake); err != nil {
			t.Fatal(err)
		}
		resumed, err := h.manager.Resume(ctx, child.ID)
		if err != nil || resumed.Info().State != StateActive {
			t.Fatalf("worker did not resume: %v", err)
		}
		if err := h.manager.validateSpawnWake(ctx, parent.ID, wake); !errors.Is(err, errSpawnWakeStale) {
			t.Fatalf("queued shutdown wake after resume = %v", err)
		}
		for range 2 {
			if err := h.manager.recoverSpawnShutdownWakes(ctx, []*Info{stopped}); err != nil {
				t.Fatal(err)
			}
		}
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("resumed worker sent shutdown wakes: %+v", wakes)
		}
		meta := resumed.Meta()
		if err := h.manager.StopWithCause(
			ctx,
			child.ID,
			CauseShutdown,
			"Restart continuation needs review.",
		); err != nil {
			t.Fatal(err)
		}
		checkpoint := restartCheckpointFromMeta(&meta, "refused-turn")
		reason := "binding_changed_during_resume"
		err = h.manager.skipRestartContinuation(ctx, &meta, checkpoint, reason)
		if !errors.Is(err, ErrRestartContinuationSkipped) {
			t.Fatal(err)
		}
		for range 2 {
			if err := h.manager.recoverSpawnShutdownWakes(ctx, []*Info{stopped}); err != nil {
				t.Fatal(err)
			}
		}
		_, wakes := notifier.calls()
		if len(wakes) != 1 || wakes[0].WakeEventID == wake.WakeEventID || !strings.Contains(wakes[0].Detail, reason) {
			t.Fatalf("second stop wakes = %+v", wakes)
		}
		if err := h.manager.validateSpawnWake(ctx, parent.ID, wake); !errors.Is(err, errSpawnWakeStale) {
			t.Fatalf("old shutdown receipt after second stop = %v", err)
		}
	})
	for _, tc := range []struct {
		name          string
		order         []string
		reason        string
		wantRefusal   string
		wantContinued bool
	}{
		{
			name:   "Should retain a cancellation recorded before interruption capture",
			order:  []string{restartSkippedEvent, restartInterruptedEvent, EventTypeSessionStopped},
			reason: "turn_canceled", wantRefusal: "turn_canceled",
		},
		{
			name:   "Should retain a cancellation between interruption and stop",
			order:  []string{restartInterruptedEvent, restartSkippedEvent, EventTypeSessionStopped},
			reason: "turn_canceled", wantRefusal: "turn_canceled",
		},
		{
			name:          "Should retain a continuation between interruption and stop",
			order:         []string{restartInterruptedEvent, restartResumedEvent, EventTypeSessionStopped},
			wantContinued: true,
		},
		{
			name:   "Should exclude a previous boot refusal from the next idle stop",
			order:  []string{restartInterruptedEvent, EventTypeSessionStopped, restartSkippedEvent},
			reason: "turn_canceled", wantRefusal: "turn_canceled",
		},
		{
			name:          "Should exclude a previous boot continuation from the next idle stop",
			order:         []string{restartInterruptedEvent, EventTypeSessionStopped, restartResumedEvent},
			wantContinued: true,
		},
		{
			name:   "Should count a turn completed during shutdown as settled",
			order:  []string{restartInterruptedEvent, EventTypeSessionStopped, restartSkippedEvent},
			reason: "turn_completed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newHarness(t)
			cleanupTestManager(t, h.manager)
			active := createSession(t, h)
			meta := active.Meta()
			checkpoint := restartCheckpointFromMeta(&meta, "shutdown-turn")
			for _, eventType := range tc.order {
				switch eventType {
				case EventTypeSessionStopped:
					if err := h.manager.StopWithCause(ctx, active.ID, CauseShutdown, "restart"); err != nil {
						t.Fatal(err)
					}
				case restartSkippedEvent:
					err := h.manager.skipRestartContinuation(ctx, &meta, checkpoint, tc.reason)
					if !errors.Is(err, ErrRestartContinuationSkipped) {
						t.Fatal(err)
					}
				default:
					if err := h.manager.appendRestartEvent(ctx, &meta, eventType, checkpoint, eventType); err != nil {
						t.Fatal(err)
					}
				}
			}
			outcome, err := ReadShutdownOutcome(ctx, h.manager, active.ID)
			if err != nil || outcome.Pending || outcome.Continued != tc.wantContinued ||
				outcome.Refusal != tc.wantRefusal ||
				outcome.StopID == "" {
				t.Fatalf("shutdown outcome = %+v, %v", outcome, err)
			}
			if _, err := h.manager.Resume(ctx, active.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(ctx, active.ID, CauseShutdown, "idle restart"); err != nil {
				t.Fatal(err)
			}
			idle, err := ReadShutdownOutcome(ctx, h.manager, active.ID)
			if err != nil || idle.Pending || idle.Continued || idle.Refusal != "" ||
				idle.StopID == "" || idle.StopID == outcome.StopID {
				t.Fatalf("next idle shutdown outcome = %+v, %v", idle, err)
			}
		})
	}
	t.Run("Should retain a pending shutdown wake until a later boot refuses continuation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		notifier := &recordingSpawnWakeNotifier{}
		h := newHarness(t, WithSpawnWakeNotifier(notifier))
		parent := createSession(t, h)
		child, err := h.manager.Spawn(
			ctx,
			&SpawnOpts{ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, NotifyCreator: true},
		)
		if err != nil {
			t.Fatal(err)
		}
		h.driver.promptHook = restartPromptUntilProcessExit(t)
		stream, err := h.manager.Prompt(ctx, child.ID, "unfinished assignment")
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "restart"); err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		stopped, err := h.manager.Status(ctx, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.recoverSpawnShutdownWakes(ctx, []*Info{stopped}); err != nil {
			t.Fatal(err)
		}
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("premature wakes = %+v", wakes)
		}
		if err := h.manager.StopWithCause(ctx, parent.ID, CauseShutdown, "restart"); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		h.driver.promptHook = nil
		h.manager = newManagerWithHarness(t, h, WithSpawnWakeNotifier(notifier))
		cleanupTestManager(t, h.manager)
		if _, err := h.manager.Resume(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		meta, err := h.manager.readMetaWithContext(ctx, child.ID)
		if err != nil {
			t.Fatal(err)
		}
		checkpoint, pending, err := h.manager.pendingRestartCheckpoint(ctx, &meta)
		if err != nil || !pending {
			t.Fatalf("pending = %t, %v", pending, err)
		}
		var changes atomic.Int32
		h.manager.SetExtensionSessionCatalogObserver(func(event CatalogEvent) {
			if event.SessionID == child.ID && event.ActivityOnly {
				changes.Add(1)
			}
		})
		defer h.manager.SetExtensionSessionCatalogObserver(nil)
		for range 2 {
			err := h.manager.skipRestartContinuation(ctx, &meta, checkpoint, "binding_changed")
			if !errors.Is(err, ErrRestartContinuationSkipped) {
				t.Fatal(err)
			}
		}
		if got := changes.Load(); got != 1 {
			t.Fatalf("catalog changes for one refusal = %d, want 1", got)
		}
		for range 2 {
			if err := h.manager.recoverSpawnShutdownWakes(ctx, []*Info{stopped}); err != nil {
				t.Fatal(err)
			}
		}
		parents, wakes := notifier.calls()
		if len(wakes) != 1 || parents[0] != parent.ID || !strings.Contains(wakes[0].Detail, "binding_changed") {
			t.Fatalf("shutdown wakes = %+v", wakes)
		}
	})
	// Invariant: a shutdown wake is deferred and derived after manager replacement with a durable
	// identity; boot never revives a deliberately stopped parent. Owner: spawn wake recovery.
	for _, tc := range []struct {
		name          string
		parentStopped bool
		blockedParent bool
		blockedChild  bool
		err           error
	}{
		{name: "Should keep a blocked parent stopped when its child wakes from another worktree", blockedParent: true},
		{name: "Should deliver a durable wake from a blocked child to an eligible parent", blockedChild: true, err: ErrSpawnWakeRetryable},
		{name: "Should recover shutdown wake after retryable error", err: ErrSpawnWakeRetryable},
		{name: "Should recover shutdown wake after uncertain delivery", err: errors.New("delivery outcome unknown")},
		{name: "Should suppress shutdown wake for an explicitly stopped parent", parentStopped: true, err: ErrSpawnWakeRetryable},
	} {
		t.Run(
			tc.name,
			func(t *testing.T) {
				db := openManagerInputQueueStore(t)
				notifier := &recordingSpawnWakeNotifier{}
				opts := []Option{WithSessionCatalog(db), WithSessionInputQueueStore(db),
					WithSessionPromptAdmissionStore(db), WithSpawnWakeNotifier(notifier),
					WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond})}
				var childTree fakeSessionWorktreeResolver
				if tc.blockedParent || tc.blockedChild {
					childTree.id, childTree.root = "wt-wake-child", t.TempDir()
					opts = append(opts, WithWorktreeResolver(&childTree))
				}
				h := newHarness(t, opts...)
				registerManagerInputQueueWorkspace(t, db, h)
				if tc.blockedParent || tc.blockedChild {
					now := h.manager.now()
					if err := db.Worktrees.Insert(t.Context(), worktree.Worktree{
						ID: childTree.id, WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID,
						Name: "Wake child", Path: childTree.root, Branch: "wake-child", State: worktree.StateReady,
						Origin: worktree.OriginManual, SetupState: worktree.SetupNone, CreatedAt: now, UpdatedAt: now,
					}); err != nil {
						t.Fatal(err)
					}
				}
				parent := createSession(t, h)
				stream, err := h.manager.Prompt(t.Context(), parent.ID, "wait for the child")
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, stream)
				child, err := h.manager.Spawn(t.Context(), &SpawnOpts{ParentSessionID: parent.ID,
					AgentName: "coder", TTL: time.Hour, NotifyCreator: true, AutoStopOnParent: true,
					IsolatedWorktreeID: childTree.id})
				if err != nil {
					t.Fatal(err)
				}
				if err := h.manager.StopWithCause(t.Context(), child.ID, CauseShutdown, "daemon restart"); err != nil {
					t.Fatal(err)
				}
				cause := CauseShutdown
				if tc.parentStopped {
					cause = CauseUserRequested
				}
				if err := h.manager.StopWithCause(t.Context(), parent.ID, cause, ""); err != nil {
					t.Fatal(err)
				}
				if err := h.manager.Shutdown(t.Context()); err != nil {
					t.Fatal(err)
				}
				if _, wakes := notifier.calls(); len(wakes) != 0 {
					t.Fatal("shutdown delivered before recovery")
				}
				h.manager = newManagerWithHarness(t, h, opts...)
				t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
				notifier.err = tc.err
				filter := CheckpointResumeFilter{lookup: h.manager.sessionCheckoutRoot}
				if tc.blockedChild {
					filter.blockCheckout(child.CWD, child.ID)
					if !filter.blocks(t.Context(), child.ID) || filter.blocks(t.Context(), parent.ID) {
						t.Fatal("the recovery filter must block only the child checkout")
					}
				}
				if tc.blockedParent {
					filter.blockCheckout(parent.CWD, parent.ID)
					if !filter.blocks(t.Context(), parent.ID) ||
						filter.blocks(t.Context(), child.ID) {
						t.Fatal("the recovery filter must block only the parent checkout")
					}
				}
				for attempt := range 3 {
					if err := h.manager.ResumeInterruptedSessions(t.Context(), filter); err != nil {
						t.Fatal(err)
					}
					if attempt == 0 {
						notifier.mu.Lock()
						notifier.err = nil
						notifier.deliver = func(ctx context.Context, id string, wake SpawnWakeEvent) error {
							stream, err := h.manager.PromptSynthetic(ctx, id, SyntheticPromptOpts{
								MessageID: wake.WakeEventID, Message: "inspect the stopped child",
								Metadata: acp.PromptSyntheticMeta{
									ChildSessionID: wake.ChildSessionID, ChildAgentName: wake.ChildAgentName,
									Badge: string(wake.Badge), Reason: string(wake.Reason),
									Summary: wake.Detail, WakeEventID: wake.WakeEventID,
								},
							})
							if err == nil {
								drainPromptSource(stream)
							}
							return err
						}
						notifier.mu.Unlock()
					}
				}
				parents, wakes := notifier.calls()
				wantCalls := 2
				keepStopped := tc.parentStopped || tc.blockedParent
				if keepStopped {
					wantCalls = 0
				}
				if len(wakes) != wantCalls {
					t.Fatalf("shutdown wakes = %d, want %d", len(wakes), wantCalls)
				}
				for i, wake := range wakes {
					if parents[i] != parent.ID || wake.WakeEventID != wakes[0].WakeEventID ||
						wake.Reason != SpawnWakeReasonStopped || !strings.Contains(wake.Detail, "Daemon shutdown") {
						t.Fatalf("recovered shutdown identity changed: %+v", wake)
					}
				}
				_, live := h.manager.Get(parent.ID)
				if live == keepStopped {
					t.Fatalf("parent live = %t, want %t", live, !keepStopped)
				}
				if !keepStopped {
					if err := h.manager.StopWithCause(
						t.Context(),
						parent.ID,
						CauseShutdown,
						"next restart",
					); err != nil {
						t.Fatal(err)
					}
					if err := h.manager.Shutdown(t.Context()); err != nil {
						t.Fatal(err)
					}
					h.manager = newManagerWithHarness(t, h, opts...)
					starts := len(h.driver.startCalls)
					if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
						t.Fatal(err)
					}
					if len(h.driver.startCalls) != starts {
						t.Fatal("an already admitted shutdown wake reopened its idle parent")
					}
				}
			},
		)
	}
	// For non-shutdown wakes, pre-dispatch failures can retry, while
	// admitted or uncertain outcomes must retain duplicate suppression.
	for _, test := range []struct {
		name      string
		err       error
		wantCalls int
	}{
		{name: "Should retry a pre-dispatch lookup failure", err: fmt.Errorf("lookup: %w", ErrSpawnWakeRetryable), wantCalls: 2},
		{name: "Should retain an uncertain delivery reservation", err: errors.New("delivery outcome unknown"), wantCalls: 1},
		{name: "Should retain an admitted wake reservation", wantCalls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			notifier := &recordingSpawnWakeNotifier{err: test.err}
			manager := spawnWakeTestManager(notifier, nil)
			info := spawnWakeTestInfo(true)
			manager.dispatchSpawnWake(t.Context(), info, BadgeWaitingForInput)
			notifier.mu.Lock()
			notifier.err = nil
			notifier.mu.Unlock()
			manager.dispatchSpawnWake(t.Context(), info, BadgeWaitingForInput)
			manager.dispatchSpawnWake(t.Context(), info, BadgeWaitingForInput)
			_, events := notifier.calls()
			if len(events) != test.wantCalls {
				t.Fatalf("wake calls = %d, want %d", len(events), test.wantCalls)
			}
			for _, event := range events {
				if event.WakeEventID != events[0].WakeEventID {
					t.Fatal("retry changed the durable admission identity")
				}
			}
		})
	}

	// Invariant: a wake that the queue of the creator refused is offered again until the creator admits it
	// or the child advances.
	for _, test := range []struct {
		name      string
		badge     Badge
		wantCalls int
	}{
		{name: "Should deliver a refused result after the creator queue drains", badge: BadgeDone, wantCalls: 3},
		{name: "Should drop a refused alarm after its child stopped", badge: BadgeWaitingForInput, wantCalls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			notifier := &recordingSpawnWakeNotifier{err: ErrSpawnWakeRetryable}
			manager := spawnWakeTestManager(notifier, nil)
			manager.sessions = map[string]*Session{"child-1": {ID: "child-1", State: StateStopped}}
			supervise := func() {
				t.Helper()
				if err := manager.Supervise(t.Context(), time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			manager.dispatchSpawnWake(t.Context(), spawnWakeTestInfo(true), test.badge)
			supervise()
			notifier.mu.Lock()
			notifier.err = nil
			notifier.mu.Unlock()
			supervise()
			supervise()
			if _, events := notifier.calls(); len(events) != test.wantCalls {
				t.Fatalf("wake calls = %d, want %d", len(events), test.wantCalls)
			}
		})
	}

	// Invariant: a queue row that merges the results of several children never presents them as one child.
	t.Run("Should name no single child on a row that merges several results", func(t *testing.T) {
		t.Parallel()
		prompt := &store.SessionInputSyntheticPrompt{
			Metadata: []byte(`{"child_session_id":"child-1","child_agent_name":"researcher","badge":"done",` +
				`"reason":"completed","wake_event_id":"wake-1"}`),
			CoalesceKey: SpawnWakeCoalesceKey,
		}
		single, err := syntheticPromptMeta(prompt)
		if err != nil || single.InputKind() != acp.PromptSyntheticKindSessionChild ||
			single.ChildSessionID != "child-1" || single.Reason != "completed" || pendingCoalescedWakes(prompt) != 0 {
			t.Fatalf("single result = %+v, %v; want the child itself", single, err)
		}
		prompt.CoalescedMessageIDs = []string{"wake-2", "wake-3"}
		merged, err := syntheticPromptMeta(prompt)
		if err != nil || merged.InputKind() != acp.PromptSyntheticKindSessionChild ||
			merged.ChildSessionID != "" || merged.ChildAgentName != "" || merged.Badge != "" ||
			merged.Reason != "children_coalesced" || merged.Summary != "3 child sessions" ||
			pendingCoalescedWakes(prompt) != 3 {
			t.Fatalf("merged results = %+v, %v; want a neutral summary of three children", merged, err)
		}
	})

	// Invariant: child attention distinguishes sign-in, password requests and permissions.
	// Owner: session spawn wake; canonical dispatch suite.
	for _, tc := range []struct {
		name     string
		failure  *store.SessionFailure
		recovery *store.SessionRuntimeRecovery
		pending  int
		want     string
	}{
		{name: "Should describe provider sign in recovery", recovery: &store.SessionRuntimeRecovery{Reason: store.SessionRuntimeRecoveryProviderAuth}, want: "Waiting for the provider sign-in."},
		{name: "Should describe expired provider sign in", failure: &store.SessionFailure{Kind: store.FailureProviderAuth}, want: "Waiting for the provider sign-in."},
		{name: "Should describe a password request", pending: 1, want: "Waiting for a decision on a password request."},
		{name: "Should retain permission guidance for a pending permission", want: "Waiting for permission."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			notifier := &recordingSpawnWakeNotifier{}
			manager := spawnWakeTestManager(notifier, nil)
			info := spawnWakeTestInfo(true)
			info.Failure, info.RuntimeRecovery = tc.failure, tc.recovery
			info.PendingCredentialCount = tc.pending
			manager.dispatchSpawnWake(t.Context(), info, BadgeWaitingForAuth)
			_, events := notifier.calls()
			if len(events) != 1 || events[0].Detail != tc.want {
				t.Fatalf("wakes = %#v, want detail %q", events, tc.want)
			}
		})
	}

	t.Run("Should deliver one wake per cause episode", func(t *testing.T) {
		t.Parallel()

		notifier := &recordingSpawnWakeNotifier{}
		manager := spawnWakeTestManager(notifier, nil)
		info := spawnWakeTestInfo(true)

		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeWaitingForInput)
		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeWaitingForInput)

		parents, events := notifier.calls()
		if got, want := len(events), 1; got != want {
			t.Fatalf("wake calls = %d, want %d", got, want)
		}
		if parents[0] != "parent-1" || events[0].ChildSessionID != "child-1" ||
			events[0].Reason != SpawnWakeReasonNeedsAttention || events[0].Badge != BadgeWaitingForInput {
			t.Fatalf("wake delivery = parents %#v events %#v, want canonical child wake", parents, events)
		}
		if !strings.Contains(events[0].Detail, "Include vendored packages?") {
			t.Fatalf("wake detail = %q, want pending interaction title", events[0].Detail)
		}
	})

	t.Run("Should never wake the main session for a triage run", func(t *testing.T) {
		t.Parallel()

		notifier := &recordingSpawnWakeNotifier{}
		manager := spawnWakeTestManager(notifier, nil)
		info := spawnWakeTestInfo(true)
		info.Type = SessionTypeTriage

		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeDone)
		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeStopped)

		if _, events := notifier.calls(); len(events) != 0 {
			t.Fatalf("wake calls = %#v, want none", events)
		}
	})

	t.Run("Should never wake the source session for a side chat, even when it ended early", func(t *testing.T) {
		t.Parallel()

		notifier := &recordingSpawnWakeNotifier{}
		manager := spawnWakeTestManager(notifier, nil)
		info := spawnWakeTestInfo(true)
		info.Lineage.Kind = store.LineageKindSide
		info.EndedEarlyTurnID = "turn-early"

		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeNeedsAttention)
		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeDone)
		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeWaitingForInput)

		if _, events := notifier.calls(); len(events) != 0 {
			t.Fatalf("wake calls = %#v, want none", events)
		}
	})

	t.Run("Should deliver one completed wake for a done badge", func(t *testing.T) {
		t.Parallel()

		notifier := &recordingSpawnWakeNotifier{}
		manager := spawnWakeTestManager(notifier, nil)
		info := spawnWakeTestInfo(true)

		manager.dispatchSpawnWake(testutil.Context(t), info, BadgeDone)

		parents, events := notifier.calls()
		if got, want := len(events), 1; got != want {
			t.Fatalf("wake calls = %d, want %d", got, want)
		}
		if parents[0] != "parent-1" || events[0].ChildSessionID != "child-1" ||
			events[0].Reason != SpawnWakeReasonCompleted || events[0].Badge != BadgeDone {
			t.Fatalf("wake delivery = parents %#v events %#v, want completed wake", parents, events)
		}
	})

	t.Run("Should leave a completed turn to the creator's reply watch on that turn", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		notifier := &recordingSpawnWakeNotifier{}
		manager := spawnWakeTestManager(notifier, &logs)
		watches := &pendingReplyWatchStore{pending: []store.ReplyWatch{
			{ID: "rw-other", SenderSessionID: "parent-1", TargetSessionID: "child-2", TurnID: "turn-watched"},
			{ID: "rw-child", SenderSessionID: "parent-1", TargetSessionID: "child-1", TurnID: "turn-watched"},
		}}
		manager.replyWatches = &replyWatchService{store: watches, manager: manager}

		manager.dispatchSpawnWakeForTurn(testutil.Context(t), spawnWakeTestInfo(true), BadgeDone, "turn-watched")

		if _, events := notifier.calls(); len(events) != 0 {
			t.Fatalf("wake events = %#v, want the reply watch to carry the completed turn", events)
		}
		if watches.sender != "parent-1" {
			t.Fatalf("reply watch lookup sender = %q, want parent-1", watches.sender)
		}
		if got := logs.String(); !strings.Contains(got, "suppression_reason=reply_watch_covers") {
			t.Fatalf("wake audit log = %q, want reply_watch_covers suppression", got)
		}
	})

	t.Run("Should suppress only the completion already delivered by a creator reply", func(t *testing.T) {
		t.Parallel()
		notifier := &recordingSpawnWakeNotifier{}
		h, db, service, parent, child, watch := replyWatchFixtureWith(t, []Option{WithSpawnWakeNotifier(notifier)})
		h.manager.SetReplyWatchService(service)
		h.manager.restartInputsHeld.Store(parent.ID, true)
		input := acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched", Text: "report back"}.
			WithMessageID(watch.MessageID).WithPromptOrigin(&acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindSession, SessionID: parent.ID, WorkspaceID: h.workspaceID,
			Hop: 1, NotifyOnComplete: true, ReplyWatchID: watch.ID,
		})
		recordReplyEvent(t, h, child, input)
		laterInput := store.SessionEvent{
			TurnID: "watched", Type: acp.EventTypeUserMessage, AgentName: child.AgentName,
			Content: `{"type":"user_message","text":"later guidance"}`, Timestamp: h.manager.now(),
		}
		laterInputs := slices.Repeat([]store.SessionEvent{laterInput}, 200)
		if _, err := recordPersistedSessionEventBatch(t.Context(), child.recorderHandle(), laterInputs); err != nil {
			t.Fatal(err)
		}
		recordReplyCompletion(t, h, child, "watched", "child answer", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), child.ID, "watched")
		requireReplyWake(t, h, db, parent, watch.ID, store.ReplyWatchDelivered)

		info := child.Info()
		info.Lineage = &store.SessionLineage{ParentSessionID: parent.ID, NotifyCreator: true}
		h.manager.dispatchSpawnWakeForTurn(t.Context(), info, BadgeDone, "watched")
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("duplicate completion = %+v", wakes)
		}
		info.AttentionRevision++
		h.manager.dispatchSpawnWakeForTurn(t.Context(), info, BadgeDone, "later")
		if _, wakes := notifier.calls(); len(wakes) != 1 {
			t.Fatalf("later completion = %+v", wakes)
		}
	})

	t.Run("Should deliver an opted-in completion when queued input keeps the monitor waiting", func(t *testing.T) {
		t.Parallel()
		db := openManagerInputQueueStore(t)
		notifier := &recordingSpawnWakeNotifier{}
		h := newHarness(t, WithSessionInputQueueStore(db), WithSessionCatalog(db), WithSpawnWakeNotifier(notifier))
		registerManagerInputQueueWorkspace(t, db, h)
		cleanupTestManager(t, h.manager)
		parent := createSession(t, h)
		child, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{ParentSessionID: parent.ID, NotifyCreator: true}})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
			ID: "queued-follow-up", SessionID: child.ID, Text: "follow up", QueueCap: 2, Now: h.manager.now(),
		}); err != nil {
			t.Fatal(err)
		}
		h.manager.ConfigureSpawnWakeCoverage(func(string, *Info, Badge) bool { return true })
		h.manager.dispatchSpawnWakeForTurn(t.Context(), child.Info(), BadgeDone, "turn-completed")
		if _, events := notifier.calls(); len(events) != 1 || events[0].Reason != SpawnWakeReasonCompleted {
			t.Fatalf("creator wakes = %#v, want the completed turn's wake", events)
		}
	})

	t.Run("Should still wake for a completed turn a queued reply watch does not cover", func(t *testing.T) {
		t.Parallel()

		notifier := &recordingSpawnWakeNotifier{}
		manager := spawnWakeTestManager(notifier, nil)
		watches := &pendingReplyWatchStore{pending: []store.ReplyWatch{
			{ID: "rw-queued", SenderSessionID: "parent-1", TargetSessionID: "child-1"},
			{ID: "rw-earlier", SenderSessionID: "parent-1", TargetSessionID: "child-1", TurnID: "turn-earlier"},
		}}
		manager.replyWatches = &replyWatchService{store: watches, manager: manager}

		manager.dispatchSpawnWakeForTurn(testutil.Context(t), spawnWakeTestInfo(true), BadgeDone, "turn-unwatched")

		if _, events := notifier.calls(); len(events) != 1 || events[0].Reason != SpawnWakeReasonCompleted {
			t.Fatalf("wake events = %#v, want the unwatched turn's completed wake", events)
		}
	})

	tests := []struct {
		name        string
		notify      bool
		parentID    string
		notifierErr error
		wantReason  string
		wantLevel   slog.Level
	}{
		{
			name: "Should audit creator opt out", notify: false,
			parentID: "parent-1", wantReason: "wake_creator_disabled", wantLevel: slog.LevelDebug,
		},
		{
			name: "Should audit self wake", notify: true, parentID: "child-1",
			wantReason: "self_wake", wantLevel: slog.LevelDebug,
		},
		{
			name: "Should audit a creator that is not live", notify: true, parentID: "parent-1",
			notifierErr: ErrSpawnWakeSessionNotLive, wantReason: "session_not_live", wantLevel: slog.LevelWarn,
		},
		{
			name: "Should audit delivery failure", notify: true, parentID: "parent-1",
			notifierErr: errors.New("provider rejected compozy_claim_private-token"),
			wantReason:  "delivery_failed", wantLevel: slog.LevelWarn,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var logs bytes.Buffer
			notifier := &recordingSpawnWakeNotifier{err: test.notifierErr}
			manager := spawnWakeTestManager(notifier, &logs)
			info := spawnWakeTestInfo(test.notify)
			info.Lineage.ParentSessionID = test.parentID

			manager.dispatchSpawnWake(testutil.Context(t), info, BadgeWaitingForInput)

			if got := logs.String(); !strings.Contains(got, "session.spawn_wake.suppressed") ||
				!strings.Contains(got, "suppression_reason="+test.wantReason) {
				t.Fatalf("wake audit log = %q, want suppression %q", got, test.wantReason)
			} else if !strings.Contains(got, "level="+test.wantLevel.String()+" ") {
				t.Fatalf("wake audit log = %q, want level %s", got, test.wantLevel)
			} else if strings.Contains(got, "compozy_claim_private-token") {
				t.Fatalf("wake audit log leaked claim token: %q", got)
			}
		})
	}
}

// Parent enrollment recovery reads the original parent once per batch and keeps failed work pending.
func TestChildSettleRecoveryParentReads(t *testing.T) {
	t.Parallel()
	t.Run("Should inspect one parent for 801 children and retry an unreadable enrollment", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		notifier.err = ErrSpawnWakeRetryable
		stream, err := h.manager.Prompt(t.Context(), child.ID, "complete the assignment")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		notifier.mu.Lock()
		notifier.err = nil
		notifier.mu.Unlock()
		_, initialWakes := notifier.calls()
		before := len(initialWakes)
		if before != 1 {
			t.Fatalf("initial wake attempts = %d, want one refused attempt", before)
		}
		infos, err := h.manager.ListAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for i := range 800 {
			historical := child.Info()
			historical.ID = fmt.Sprintf("sess-unenrolled-%d", i)
			infos = append(infos, historical)
		}

		original := parent.recorderHandle()
		recorder := &childWakeRecoveryRecorder{
			EventRecorder: original, idempotentSessionEventAppender: original.(idempotentSessionEventAppender),
		}
		parent.setRecorder(recorder)
		defer parent.setRecorder(original)
		catalog := h.manager.sessionCatalog
		status := &childWakeRecoveryCatalog{SessionCatalog: catalog, parentID: parent.ID}
		h.manager.sessionCatalog = status
		defer func() { h.manager.sessionCatalog = catalog }()
		var authorityReads atomic.Int64
		h.manager.SetMCPAuthorityResolver(
			lineageAuthorityFunc(func(context.Context, string) (store.SessionPermissionPolicy, error) {
				authorityReads.Add(1)
				return store.SessionPermissionPolicy{}, nil
			}),
		)
		defer h.manager.SetMCPAuthorityResolver(nil)
		var logs bytes.Buffer
		logger := h.manager.logger
		h.manager.logger = slog.New(slog.NewTextHandler(&logs, nil))
		defer func() { h.manager.logger = logger }()

		recorder.unavailable.Store(true)
		h.manager.recoverAndRetryChildSettleWakes(t.Context(), infos)
		if recorder.reads.Load() != 1 || status.reads.Load() != 1 {
			t.Fatalf(
				"parent reads with an error = %d event, %d status, want one each",
				recorder.reads.Load(),
				status.reads.Load(),
			)
		}
		if _, wakes := notifier.calls(); len(wakes) != before ||
			strings.Count(logs.String(), "enrollment unavailable") != 1 {
			t.Fatal("failed enrollment was delivered or did not log its cause once")
		}
		// Only the real child's pending wake remains. A periodic retry must query its exact enrollment.
		h.manager.retryChildSettleWakes(t.Context())
		if recorder.reads.Load() != 2 || recorder.historyReads.Load() != 1 || status.reads.Load() != 2 {
			t.Fatalf("periodic retry read %d total, %d history, and %d status records, want 2, 1, 2",
				recorder.reads.Load(), recorder.historyReads.Load(), status.reads.Load())
		}
		recorder.unavailable.Store(false)
		for range 2 {
			h.manager.recoverAndRetryChildSettleWakes(t.Context(), infos)
		}
		if recorder.reads.Load() != 5 || status.reads.Load() != 4 || authorityReads.Load() != 0 {
			t.Fatalf("parent reads = %d event, %d status, %d authority, want 5, 4, 0",
				recorder.reads.Load(), status.reads.Load(), authorityReads.Load())
		}
		if _, wakes := notifier.calls(); len(wakes) != before+1 || wakes[before].WakeEventID != wakes[0].WakeEventID {
			t.Fatalf("wakes = %+v, want one replay of the refused admission", wakes)
		}
	})

	t.Run("Should deliver a wake from a child enrolled after the parent read", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		existing := createAlwaysOnWakeChild(t, h, parent.ID)
		parents := make(childWakeRecoveryParents)
		enrollment, err := h.manager.recoveryChildWake(ctx, existing.Info(), parents, true)
		if err != nil || !enrollment.eligible {
			t.Fatalf("read existing enrollment = %t, %v", enrollment.eligible, err)
		}
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		notifier.err = ErrSpawnWakeRetryable
		stream, err := h.manager.Prompt(ctx, child.ID, "complete the new assignment")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		notifier.mu.Lock()
		notifier.err = nil
		notifier.mu.Unlock()
		h.manager.retryChildSettleWakeBatch(ctx, parents)
		h.manager.retryChildSettleWakes(ctx)
		if _, wakes := notifier.calls(); len(wakes) != 2 || wakes[1].ChildSessionID != child.ID ||
			wakes[1].WakeEventID != wakes[0].WakeEventID {
			t.Fatalf("wakes = %+v, want one retry of the new child's wake", wakes)
		}
	})
}

type childWakeRecoveryRecorder struct {
	EventRecorder
	idempotentSessionEventAppender
	reads        atomic.Int64
	historyReads atomic.Int64
	unavailable  atomic.Bool
}

func (r *childWakeRecoveryRecorder) Query(ctx context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	loadHistory := slices.Contains(query.Types, childWakeRegisteredEvent)
	if loadHistory {
		r.historyReads.Add(1)
	}
	if loadHistory || strings.HasPrefix(query.ID, "child-watch:") ||
		strings.HasSuffix(query.ID, ":covered") {
		r.reads.Add(1)
		if r.unavailable.Load() {
			return nil, errors.New("enrollment unavailable")
		}
	}
	return r.EventRecorder.Query(ctx, query)
}

type childWakeRecoveryCatalog struct {
	store.SessionCatalog
	parentID string
	reads    atomic.Int64
}

func (c *childWakeRecoveryCatalog) SessionInstanceID(ctx context.Context, id string) (string, error) {
	if id == c.parentID {
		c.reads.Add(1)
	}
	return c.SessionCatalog.SessionInstanceID(ctx, id)
}

// Invariant: each settled provenance revision wakes its instance main once, survives
// restart, respects explicit stops and monitor coverage, and excludes ordinary creators.
// Owner: session lifecycle; canonical suite: spawn_wake_test.go.
func TestAlwaysOnChildSettleWake(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the child's completion receipt past nested tool turns", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		stream, err := h.manager.Prompt(t.Context(), child.ID, "complete the assignment")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		for _, kind := range []string{acp.EventTypeUserMessage, acp.EventTypeDone} {
			recordReplyEvent(t, h, child, acp.AgentEvent{Type: kind, TurnID: "nested-turn"}.
				WithProviderToolMetadata("nested-call", "", ""))
		}
		h.manager.retryChildSettleWake(t.Context(), child.Info())
		_, wakes := notifier.calls()
		if len(wakes) != 1 || wakes[0].settledTurnID == "nested-turn" {
			t.Fatalf("child wakes = %+v, want only the original completion", wakes)
		}
	})
	t.Run("Should not report a turn that a restart interrupted as completed", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		stream, err := h.manager.Prompt(t.Context(), child.ID, "complete the assignment")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		recordReplyEvent(t, h, child, acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "interrupted-turn"})
		recordReplyEvent(t, h, child, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "interrupted-turn",
			StopReason: string(store.StopShutdown), Text: "Interrupted by daemon restart."})
		h.manager.retryChildSettleWake(t.Context(), child.Info())
		if _, wakes := notifier.calls(); len(wakes) != 1 {
			t.Fatalf("child wakes = %+v, want only the completed turn", wakes)
		}
	})
	// Invariant: a same-badge completion survives lookup failure and an older reply watch.
	// Owner: session lifecycle receipt selection; canonical child-settle suite.
	for _, interleaving := range []string{"a failed lookup", "an older reply watch"} {
		t.Run("Should deliver a same-badge completion after "+interleaving, func(t *testing.T) {
			t.Parallel()
			h, parent, notifier := newAlwaysOnWakeHarness(t)
			child := createAlwaysOnWakeChild(t, h, parent.ID)
			stream, err := h.manager.Prompt(t.Context(), child.ID, "first assignment")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			before := child.Info()
			for _, kind := range []string{acp.EventTypeUserMessage, acp.EventTypeDone} {
				event := h.manager.normalizeEvent(child, "new-completion", acp.AgentEvent{
					Type: kind, TurnID: "new-completion", Timestamp: h.manager.now(),
				}).WithEventID(kind + ":new-completion")
				if err := h.manager.recordEvent(t.Context(), child, event); err != nil {
					t.Fatal(err)
				}
			}
			after := *before
			after.AttentionRevision++
			after.LastSettledRevision++
			catalog := h.manager.sessionCatalog
			defer func() { h.manager.sessionCatalog = catalog }()
			completedTurnID := "new-completion"
			if interleaving == "a failed lookup" {
				h.manager.sessionCatalog = &flakySpawnWakeCatalog{
					SessionCatalog: catalog, childID: parent.ID, failInstanceRead: true,
				}
			} else {
				completedTurnID = "older-completion"
				h.manager.replyWatches = &replyWatchService{manager: h.manager,
					store: &pendingReplyWatchStore{pending: []store.ReplyWatch{{
						ID: "old-reply", SenderSessionID: parent.ID, TargetSessionID: child.ID,
						TurnID: completedTurnID,
					}}}}
				defer func() { h.manager.replyWatches = nil }()
			}
			wake := h.manager.publishLifecycleAttentionTransitionWakeLocked(
				t.Context(), before, &after, settledTurn{id: completedTurnID},
			)
			if wake == nil {
				t.Fatal("same-badge completion did not schedule delivery")
			}
			wake()
			h.manager.sessionCatalog = catalog
			h.manager.retryChildSettleWakes(t.Context())
			_, wakes := notifier.calls()
			if len(wakes) != 2 || wakes[0].WakeEventID == wakes[1].WakeEventID {
				t.Fatalf("wakes=%+v, want each completion delivered once", wakes)
			}
		})
	}
	for _, outcome := range []string{"completed", "stopped", "failed", "seen"} {
		t.Run("Should wake once when a provenance child is "+outcome, func(t *testing.T) {
			t.Parallel()
			h, parent, notifier := newAlwaysOnWakeHarness(t)
			child, err := h.manager.Create(t.Context(), &CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Lineage: &store.SessionLineage{
					ParentSessionID: parent.ID, Kind: store.LineageKindProvenance,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if outcome == "seen" {
				if _, err := h.manager.SessionPresence(t.Context(), child.ID, "", true); err != nil {
					t.Fatal(err)
				}
			}
			switch outcome {
			case "completed", "seen":
				stream, err := h.manager.Prompt(t.Context(), child.ID, "finish the assigned work")
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, stream)
			case "stopped", "failed":
				cause := CauseCompleted
				if outcome == "failed" {
					cause = CauseFailed
				}
				if err := h.manager.StopWithCause(t.Context(), child.ID, cause, "child settled"); err != nil {
					t.Fatal(err)
				}
			}
			waitForCondition(t, "the child's settlement wake delivered", func() bool {
				_, events := notifier.calls()
				return len(events) > 0
			})
			info, err := h.manager.Status(t.Context(), child.ID)
			if err != nil {
				t.Fatal(err)
			}
			h.manager.dispatchSpawnWake(t.Context(), info, BadgeForInfo(info))
			parents, events := notifier.calls()
			if len(events) != 1 || parents[0] != parent.ID || !events[0].Automatic {
				t.Fatalf("wakes=%+v parents=%v, want one automatic wake", events, parents)
			}
			want := SpawnWakeReason(outcome)
			if outcome == "seen" {
				want = SpawnWakeReasonCompleted
			}
			if events[0].Reason != want {
				t.Fatalf("reason=%s, want %s", events[0].Reason, want)
			}
		})
	}
	for _, watched := range []bool{false, true} {
		name := "Should report the failed turn of an unattended provenance child"
		if watched {
			name = "Should report the failed turn of a watched provenance child"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, parent, notifier := newAlwaysOnWakeHarness(t)
			child := createAlwaysOnWakeChild(t, h, parent.ID)
			if watched {
				if _, err := h.manager.SessionPresence(t.Context(), child.ID, "", true); err != nil {
					t.Fatal(err)
				}
			}
			h.driver.mu.Lock()
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				events := make(chan acp.AgentEvent, 1)
				events <- acp.AgentEvent{Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
					TurnID: req.TurnID, Timestamp: h.manager.now(), Error: "The model refused the request."}
				close(events)
				return events, nil
			}
			h.driver.mu.Unlock()
			stream, err := h.manager.Prompt(t.Context(), child.ID, "finish the assigned work")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			info := child.Info()
			if got := TurnFailedAttention(info, BadgeForInfo(info)); got == watched || BadgeForInfo(info) == BadgeDone {
				t.Fatalf("badge = %s, failed attention = %t with a viewer = %t", BadgeForInfo(info), got, watched)
			}
			h.manager.forgetSpawnWakeEvents(child.ID)
			h.manager.retryChildSettleWakes(t.Context())
			_, wakes := notifier.calls()
			if len(wakes) != 1 || !wakes[0].Automatic || wakes[0].Reason != SpawnWakeReasonFailed ||
				wakes[0].Badge != BadgeFailed || !strings.Contains(wakes[0].Detail, "The model refused the request.") {
				t.Fatalf("wakes = %+v, want one automatic failed wake with the cause", wakes)
			}
			meta := &acp.PromptSyntheticMeta{Kind: SpawnWakeKindChildSettled, ChildSessionID: child.ID,
				WakeEventID: wakes[0].WakeEventID, Badge: string(wakes[0].Badge), Reason: string(wakes[0].Reason)}
			if err := h.manager.validateSpawnWake(t.Context(), parent.ID, meta); err != nil {
				t.Fatalf("queued failed wake validation = %v, want current", err)
			}
		})
	}
	t.Run("Should retain monitor coverage after cache eviction", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		h.manager.ConfigureSpawnWakeCoverage(func(string, *Info, Badge) bool { return true })
		child, err := h.manager.Create(t.Context(), &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Lineage: &store.SessionLineage{
				ParentSessionID: parent.ID, Kind: store.LineageKindProvenance,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream, err := h.manager.Prompt(t.Context(), child.ID, "finish")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		info := child.Info()
		h.manager.forgetSpawnWakeEvents(child.ID)
		h.manager.ConfigureSpawnWakeCoverage(nil)
		h.manager.dispatchSpawnWake(t.Context(), info, BadgeDone)
		if _, events := notifier.calls(); len(events) != 0 {
			t.Fatalf("covered child generated wakes: %+v", events)
		}
	})
	t.Run("Should discard a queued wake after the child starts newer work", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child, err := h.manager.Create(t.Context(), &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Lineage: &store.SessionLineage{
				ParentSessionID: parent.ID, Kind: store.LineageKindProvenance,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		stream, err := h.manager.Prompt(t.Context(), child.ID, "finish")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		_, events := notifier.calls()
		if len(events) != 1 {
			t.Fatalf("wakes=%+v", events)
		}
		wake := events[0]
		meta := &acp.PromptSyntheticMeta{Kind: SpawnWakeKindChildSettled, ChildSessionID: child.ID,
			WakeEventID: wake.WakeEventID, Badge: string(wake.Badge), Reason: string(wake.Reason)}
		if err := h.manager.validateSpawnWake(t.Context(), parent.ID, meta); err != nil {
			t.Fatal(err)
		}
		stream, err = h.manager.Prompt(t.Context(), child.ID, "new work")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		if err := h.manager.validateSpawnWake(t.Context(), parent.ID, meta); !errors.Is(err, errSpawnWakeStale) {
			t.Fatalf("old wake validation=%v, want stale", err)
		}
	})
	t.Run("Should wait while the child has an active prompt or pending input", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		providerEvents := make(chan acp.AgentEvent, 1)
		h.driver.mu.Lock()
		h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return providerEvents, nil
		}
		h.driver.mu.Unlock()
		stream, err := h.manager.Prompt(t.Context(), child.ID, "work is still running")
		if err != nil {
			t.Fatal(err)
		}
		h.manager.dispatchSpawnWake(t.Context(), child.Info(), BadgeForInfo(child.Info()))
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("active prompt generated wakes=%+v", wakes)
		}
		h.manager.restartInputsHeld.Store(child.ID, true)
		if _, err := h.manager.EnqueueSyntheticWake(t.Context(), child.ID, SyntheticPromptOpts{
			MessageID: "next-assignment", Message: "more work", Metadata: acp.PromptSyntheticMeta{Reason: "next"},
		}); err != nil {
			t.Fatal(err)
		}
		providerEvents <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: child.CurrentTurnID()}
		close(providerEvents)
		collectEvents(t, stream)
		h.manager.dispatchSpawnWake(t.Context(), child.Info(), BadgeForInfo(child.Info()))
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("pending work generated wakes=%+v", wakes)
		}
	})
	t.Run("Should keep a canceled child turn suppressed after restart", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		providerEvents := make(chan acp.AgentEvent, 1)
		var cancelOnce sync.Once
		h.driver.mu.Lock()
		h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return providerEvents, nil
		}
		h.driver.cancelHook = func(_ *fakeProcess) error {
			cancelOnce.Do(func() {
				providerEvents <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: child.CurrentTurnID(),
					PromptStopReason: acp.PromptStopReasonCancelled, StopReason: string(acp.PromptStopReasonCancelled)}
				close(providerEvents)
			})
			return nil
		}
		h.driver.mu.Unlock()
		stream, err := h.manager.Prompt(t.Context(), child.ID, "cancel this assignment")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.CancelPrompt(t.Context(), child.ID); err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("canceled turn generated wakes=%+v", wakes)
		}
		db, queue := h.manager.sessionCatalog, h.manager.inputQueueStore
		for _, id := range []string{child.ID, parent.ID} {
			if err := h.manager.StopWithCause(t.Context(), id, CauseShutdown, "restart"); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.manager.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		next := &recordingSpawnWakeNotifier{}
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(db), WithSessionInputQueueStore(queue),
			WithSpawnWakeNotifier(next))
		cleanupTestManager(t, h.manager)
		if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
			t.Fatal(err)
		}
		if _, wakes := next.calls(); len(wakes) != 0 {
			t.Fatalf("restart replayed canceled work: %+v", wakes)
		}
	})
	for _, outcome := range []string{"delivered", "undelivered", "covered", "refused"} {
		t.Run("Should recover a "+outcome+" completion across restart", func(t *testing.T) {
			t.Parallel()
			h, parent, notifier := newAlwaysOnWakeHarness(t)
			db := h.manager.sessionCatalog
			undelivered := outcome == "undelivered" || outcome == "refused"
			if undelivered {
				notifier.err = ErrSpawnWakeRetryable
			}
			if outcome == "covered" {
				h.manager.ConfigureSpawnWakeCoverage(func(string, *Info, Badge) bool { return true })
			}
			child := createAlwaysOnWakeChild(t, h, parent.ID)
			wantReason := SpawnWakeReasonCompleted
			if outcome == "refused" {
				wantReason = SpawnWakeReasonFailed
				h.driver.mu.Lock()
				h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					events := make(chan acp.AgentEvent, 1)
					events <- acp.AgentEvent{Type: acp.EventTypeError, SessionID: proc.handle.SessionID,
						TurnID: req.TurnID, Timestamp: h.manager.now(), Error: "The account has no quota."}
					close(events)
					return events, nil
				}
				h.driver.mu.Unlock()
			}
			stream, err := h.manager.Prompt(t.Context(), child.ID, "deliver the final report")
			if err != nil {
				t.Fatal(err)
			}
			events := collectEvents(t, stream)
			for _, id := range []string{child.ID, parent.ID} {
				if err := h.manager.StopWithCause(t.Context(), id, CauseShutdown, "restart"); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			if outcome == "refused" {
				// The last refusal kept the message for a person, and that message must not hide the failure.
				seedKeptQuotaInput(t, h, child.ID, events[len(events)-1].TurnID)
			}
			next := &recordingSpawnWakeNotifier{}
			h.manager = newManagerWithHarness(t, h, WithSessionCatalog(db),
				WithSessionInputQueueStore(h.manager.inputQueueStore), WithSpawnWakeNotifier(next))
			cleanupTestManager(t, h.manager)
			if undelivered {
				if err := h.manager.ResumeInterruptedSessions(
					t.Context(),
					*NewCheckpointResumeFilter(child.ID),
				); err != nil {
					t.Fatal(err)
				}
				if _, wakes := next.calls(); len(wakes) != 1 || wakes[0].ChildSessionID != child.ID ||
					wakes[0].Reason != wantReason {
					t.Fatalf("expected one pending %s wake from the blocked child, got %+v", wantReason, wakes)
				}
			}
			for range 2 {
				if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
					t.Fatal(err)
				}
			}
			_, wakes := next.calls()
			want := 0
			if undelivered {
				want = 1
			}
			if len(wakes) != want {
				t.Fatalf("recovered wakes=%+v, want %d", wakes, want)
			}
		})
	}
	// Invariant: a kept message does not hold the alarm of a live child at the attempt limit.
	// Owner: session lifecycle receipt selection; canonical child-settle suite.
	t.Run("Should alarm the creator once when a live child is at the attempt limit", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		recordReplyEvent(t, h, child, acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "limit-turn"})
		recordReplyEvent(t, h, child, acp.AgentEvent{
			Type: acp.EventTypeError, TurnID: "limit-turn", Error: "The account has no quota.",
		})
		seedKeptQuotaInput(t, h, child.ID, "limit-turn")
		if !h.manager.setEndedEarly(t.Context(), child, "limit-turn") {
			t.Fatal("the attempt limit was not marked")
		}
		for range 2 {
			info := child.Info()
			h.manager.dispatchSpawnWake(t.Context(), info, BadgeForInfo(info))
		}
		if _, wakes := notifier.calls(); len(wakes) != 1 || !wakes[0].EndedEarly {
			t.Fatalf("live wakes = %+v, want one alarm", wakes)
		}
	})
	for _, optOut := range []string{"ordinary creator", "explicit stop", "archive", "governed opt-out"} {
		t.Run("Should respect "+optOut, func(t *testing.T) {
			t.Parallel()
			h, parent, notifier := newAlwaysOnWakeHarness(t)
			parentID := parent.ID
			if optOut == "ordinary creator" {
				parentID = createSession(t, h).ID
			}
			child := createAlwaysOnWakeChild(t, h, parentID)
			if optOut == "governed opt-out" {
				var err error
				child, err = h.manager.Spawn(t.Context(), &SpawnOpts{ParentSessionID: parent.ID,
					AgentName: "coder", TTL: time.Hour, NotifyCreatorSet: true, NotifyCreator: false})
				if err != nil {
					t.Fatal(err)
				}
			}
			cause := CauseCompleted
			if optOut == "explicit stop" {
				cause = CauseUserRequested
			}
			if optOut == "archive" {
				cause = CauseShutdown
			}
			if err := h.manager.StopWithCause(t.Context(), child.ID, cause, "settled"); err != nil {
				t.Fatal(err)
			}
			if optOut == "archive" {
				if _, err := h.manager.Archive(t.Context(), h.workspaceID, child.ID); err != nil {
					t.Fatal(err)
				}
				info, err := h.manager.Status(t.Context(), child.ID)
				if err != nil {
					t.Fatal(err)
				}
				h.manager.dispatchSpawnWake(t.Context(), info, BadgeForInfo(info))
			}
			if _, wakes := notifier.calls(); len(wakes) != 0 {
				t.Fatalf("opt-out generated wakes=%+v", wakes)
			}
		})
	}
	for _, source := range []string{"historical", "adopted"} {
		t.Run("Should not recover a wake for an unenrolled "+source+" child", func(t *testing.T) {
			t.Parallel()
			var child *Session
			h, main, notifier := newAlwaysOnWakeHarness(t, func(h *harness, parent *Session) {
				if source == "historical" {
					child = createAlwaysOnWakeChild(t, h, parent.ID)
				}
			})
			if source == "adopted" {
				child = createSession(t, h)
				if _, err := h.manager.AdoptSession(t.Context(), h.workspaceID, child.ID, main.ID); err != nil {
					t.Fatal(err)
				}
			}
			stream, err := h.manager.Prompt(t.Context(), child.ID, "old report")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			infos, err := h.manager.ListAll(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			h.manager.recoverChildSettleWakes(t.Context(), infos)
			h.manager.retryChildSettleWakes(t.Context())
			if _, wakes := notifier.calls(); len(wakes) != 0 {
				t.Fatalf("unenrolled child generated wakes=%+v", wakes)
			}
		})
	}
	for _, operation := range []string{"clear", "rewind"} {
		t.Run("Should not wake for a conversation "+operation, func(t *testing.T) {
			t.Parallel()
			h, parent, notifier := newAlwaysOnWakeHarness(t)
			child := createAlwaysOnWakeChild(t, h, parent.ID)
			for _, prompt := range []string{"keep this report", "replace this report"} {
				stream, err := h.manager.Prompt(t.Context(), child.ID, prompt)
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, stream)
			}
			if operation == "clear" {
				if _, err := h.manager.ClearConversation(t.Context(), child.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				page, err := h.manager.TranscriptPage(t.Context(), child.ID, transcript.PageQuery{Limit: 20})
				if err != nil {
					t.Fatal(err)
				}
				var target string
				for _, entry := range page.Entries {
					if transcript.UIMessageText(entry.Message) == "replace this report" {
						target = entry.Message.ID
					}
				}
				if _, err := h.manager.RewindConversation(t.Context(), child.ID, ConversationRewindOptions{
					MessageID: target, IdempotencyKey: "rewind-child", ExpectedEpoch: child.Info().TranscriptEpoch,
					ExpectedGeneration: page.Generation, ExpectedMaxSequence: page.MaxSequence,
				}); err != nil {
					t.Fatal(err)
				}
			}
			h.manager.retryChildSettleWakes(t.Context())
			if _, wakes := notifier.calls(); len(wakes) != 2 {
				t.Fatalf("conversation operation generated wakes=%+v, want only the two reports", wakes)
			}
			stream, err := h.manager.Prompt(t.Context(), child.ID, "new report")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			if _, wakes := notifier.calls(); len(wakes) != 3 {
				t.Fatalf("new work generated wakes=%+v, want three reports", wakes)
			}
		})
	}
	t.Run("Should retry transient delivery and wake for three children independently", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		var attemptsMu sync.Mutex
		attempts := make(map[string]int)
		notifier.deliver = func(_ context.Context, _ string, event SpawnWakeEvent) error {
			attemptsMu.Lock()
			defer attemptsMu.Unlock()
			attempts[event.ChildSessionID]++
			if attempts[event.ChildSessionID] == 1 {
				return ErrSpawnWakeRetryable
			}
			return nil
		}
		childIDs := make([]string, 0, 3)
		for range 3 {
			child := createAlwaysOnWakeChild(t, h, parent.ID)
			childIDs = append(childIDs, child.ID)
			if err := h.manager.StopWithCause(t.Context(), child.ID, CauseCompleted, "final report"); err != nil {
				t.Fatal(err)
			}
		}
		waitForCondition(t, "each child's failed delivery retried", func() bool {
			h.manager.retryChildSettleWakes(t.Context())
			_, wakes := notifier.calls()
			return len(wakes) == 6
		})
		h.manager.retryChildSettleWakes(t.Context())
		_, wakes := notifier.calls()
		if len(wakes) != 6 {
			t.Fatalf("wakes=%+v, want one failed attempt and one delivery per child", wakes)
		}
		attemptsMu.Lock()
		defer attemptsMu.Unlock()
		for _, childID := range childIDs {
			if attempts[childID] != 2 {
				t.Fatalf("child %s had %d attempts, want one failure and one delivery", childID, attempts[childID])
			}
		}
	})
	t.Run("Should preserve badge-edge completion semantics for an ordinary creator", func(t *testing.T) {
		t.Parallel()
		h, _, notifier := newAlwaysOnWakeHarness(t)
		parent := createSession(t, h)
		child, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{ParentSessionID: parent.ID,
				Kind: store.LineageKindProvenance, NotifyCreator: true}})
		if err != nil {
			t.Fatal(err)
		}
		stream, err := h.manager.Prompt(t.Context(), child.ID, "finish without presence acknowledgement")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		before := child.Info()
		after := *before
		after.AttentionRevision++
		after.LastSettledRevision++
		if wake := h.manager.publishLifecycleAttentionTransitionWakeLocked(
			t.Context(),
			before,
			&after,
			settledTurn{id: "later-turn"},
		); wake != nil {
			wake()
		}
		if _, wakes := notifier.calls(); len(wakes) != 1 || wakes[0].Automatic {
			t.Fatalf("ordinary creator wakes=%+v, want one legacy badge edge", wakes)
		}
	})
	t.Run("Should not cover a real stop after a declined conversation reset", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		_, err := h.manager.guardedStopWithCauseReceipt(t.Context(), child.ID, CauseClearConversation, "reset",
			&stopGuard{check: func(context.Context, *Info) error { return errStopDeclined }}, nil)
		if !errors.Is(err, errStopDeclined) {
			t.Fatalf("guarded reset=%v, want declined", err)
		}
		if err := h.manager.StopWithCause(t.Context(), child.ID, CauseCompleted, "actual stop"); err != nil {
			t.Fatal(err)
		}
		// A stop joiner can return before the process watcher's wake callback.
		// Observe delivery before checking that the declined reset did not cover it.
		waitForCondition(t, "the real stop's automatic wake delivered", func() bool {
			_, wakes := notifier.calls()
			return len(wakes) > 0
		})
		h.manager.retryChildSettleWake(t.Context(), child.Info())
		parents, wakes := notifier.calls()
		if len(wakes) != 1 || !wakes[0].Automatic || parents[0] != parent.ID ||
			wakes[0].ChildSessionID != child.ID || wakes[0].Reason != SpawnWakeReasonStopped {
			t.Fatalf("real stop wakes=%+v parents=%v, want one automatic stopped wake to its main", wakes, parents)
		}
	})
	t.Run("Should recover a shutdown-interrupted child when continuation is refused", func(t *testing.T) {
		t.Parallel()
		h, parent, notifier := newAlwaysOnWakeHarness(t, func(h *harness, _ *Session) {
			WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace)(h.manager)
		})
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		h.driver.promptHook = restartPromptUntilProcessExit(t)
		stream, err := h.manager.Prompt(t.Context(), child.ID, "unfinished assignment")
		if err != nil {
			t.Fatal(err)
		}
		notifier.err = ErrSpawnWakeRetryable
		if err := h.manager.PrepareDaemonShutdown(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.StopWithCause(t.Context(), child.ID, CauseShutdown, "restart"); err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		if err := h.manager.StopWithCause(t.Context(), parent.ID, CauseShutdown, "restart"); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.driver.promptHook = nil
		h.resolver.mu.Lock()
		for key, workspace := range h.resolver.byRef {
			workspace.Config.Session.Restart.AutoContinue = false
			h.resolver.byRef[key] = workspace
		}
		h.resolver.mu.Unlock()
		next := &recordingSpawnWakeNotifier{}
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(h.manager.sessionCatalog),
			WithSessionInputQueueStore(h.manager.inputQueueStore), WithSpawnWakeNotifier(next))
		cleanupTestManager(t, h.manager)
		if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
			t.Fatal(err)
		}
		if _, wakes := next.calls(); len(wakes) != 1 || wakes[0].Reason != SpawnWakeReasonStopped ||
			!strings.Contains(wakes[0].Detail, restartDisabledReason) {
			t.Fatalf("unresumed child wakes=%+v, want one stopped wake", wakes)
		}
	})
}

// seedKeptQuotaInput stores the message that the last refusal of turnID kept for a person.
func seedKeptQuotaInput(t *testing.T, h *harness, sessionID, turnID string) {
	t.Helper()
	now := h.manager.now()
	if _, _, err := h.manager.inputQueueStore.(store.SessionInputQuotaWaitStore).EnqueueQuotaWaitInput(
		t.Context(), store.SessionInputQueueInsert{
			ID: "kept-at-limit", SessionID: sessionID, MessageID: store.QuotaWaitMessageID(turnID),
			TurnID: "not-started", Text: "kept message", Mode: store.SessionInputQueueModeQueue,
			QuotaWait: &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: turnID, Provider: "claude",
				WaitStartedAt: now, RefusedAt: now, Attempt: quotaGateMaxRefusals,
			},
			Now: now,
		},
	); err != nil {
		t.Fatal(err)
	}
}

func createAlwaysOnWakeChild(t *testing.T, h *harness, parentID string) *Session {
	t.Helper()
	child, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID,
		Lineage: &store.SessionLineage{ParentSessionID: parentID, Kind: store.LineageKindProvenance}})
	if err != nil {
		t.Fatal(err)
	}
	return child
}

func newAlwaysOnWakeHarness(
	t *testing.T,
	beforeBind ...func(*harness, *Session),
) (*harness, *Session, *recordingSpawnWakeNotifier) {
	t.Helper()
	db := openManagerInputQueueStore(t)
	notifier := &recordingSpawnWakeNotifier{}
	h := newHarness(t, WithSessionCatalog(db), WithSessionInputQueueStore(db),
		WithSessionPromptAdmissionStore(db), WithSpawnWakeNotifier(notifier))
	prs := &earlyStopPullRequests{saved: "fix/child", prBranch: "fix/child"}
	h.manager.ConfigurePullRequests(prs, prs)
	h.manager.ConfigureBranchSnapshotSaver(prs.saveBranch)
	registerManagerInputQueueWorkspace(t, db, h)
	cleanupTestManager(t, h.manager)
	parent := createSession(t, h)
	for _, prepare := range beforeBind {
		prepare(h, parent)
	}
	instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: parent.AgentName, WorkspaceID: h.workspaceID,
		PermissionCeiling: `{}`, CreatedByKind: "operator",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Instances().BindMain(t.Context(), instance.ID, parent.ID); err != nil {
		t.Fatal(err)
	}
	stream, err := h.manager.Prompt(t.Context(), parent.ID, "coordinate child work")
	if err != nil {
		t.Fatal(err)
	}
	collectEvents(t, stream)
	return h, parent, notifier
}

type pendingReplyWatchStore struct {
	store.ReplyWatchStore
	pending []store.ReplyWatch
	sender  string
}

func (s *pendingReplyWatchStore) ReplyWatchEvidence(
	context.Context,
	store.ReplyWatch,
) (store.SessionPromptAdmission, []store.SessionInputQueueEntry, error) {
	return store.SessionPromptAdmission{}, nil, nil
}

func (s *pendingReplyWatchStore) ListPendingReplyWatchesBySender(
	_ context.Context,
	sender string,
) ([]store.ReplyWatch, error) {
	s.sender = sender
	return s.pending, nil
}

func spawnWakeTestManager(notifier SpawnWakeNotifier, logs *bytes.Buffer) *Manager {
	if logs == nil {
		logs = &bytes.Buffer{}
	}
	return &Manager{
		logger:              slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		spawnWakeNotifier:   notifier,
		spawnWakeEventIDs:   make(map[string]struct{}),
		spawnWakeEventOrder: make([]string, 0),
	}
}

func spawnWakeTestInfo(notify bool) *Info {
	return &Info{
		ID:                "child-1",
		AgentName:         "researcher",
		WorkspaceID:       "workspace-1",
		TranscriptEpoch:   3,
		AttentionRevision: 7,
		Lineage: &store.SessionLineage{
			ParentSessionID: "parent-1",
			RootSessionID:   "parent-1",
			SpawnDepth:      1,
			NotifyCreator:   notify,
		},
		PendingInteractions: []store.PendingInteraction{{
			InteractionID: "interaction-1",
			Title:         "Include vendored packages?",
		}},
	}
}

// Invariant: the badge and the spawn wake report how the turn ended. A canceled child
// turn wakes nobody, and a failed turn never reports a completed result.
// Owner: spawn wake dispatch; canonical spawn_wake_test.go suite.
func TestFinishPromptPumpSpawnWakeCancelSuppression(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		canceled   bool
		failed     bool
		watched    bool
		stop       acp.PromptStopReason
		fatal      *store.SessionFailure
		wantReason SpawnWakeReason
		wantBadge  Badge
	}{
		{name: "Should suppress the completed wake for a canceled turn", canceled: true, wantBadge: BadgeDone},
		{
			name: "Should suppress the failed wake for an error that confirms a cancellation", canceled: true,
			failed: true, wantBadge: BadgeDone,
		},
		{
			name:       "Should deliver the completed wake for a normal turn",
			wantReason: SpawnWakeReasonCompleted, wantBadge: BadgeDone,
		},
		{
			name: "Should suppress the completed wake for a turn that the provider canceled",
			stop: acp.PromptStopReasonCancelled, wantBadge: BadgeDone,
		},
		{
			name: "Should deliver a failed wake for a failed turn", failed: true,
			wantReason: SpawnWakeReasonFailed, wantBadge: BadgeNeedsAttention,
		},
		{
			name: "Should deliver a failed wake for a failed turn with a viewer", failed: true, watched: true,
			wantReason: SpawnWakeReasonFailed, wantBadge: BadgeIdle,
		},
		{
			name:      "Should leave the report of a fatal turn to the stop of the session",
			fatal:     &store.SessionFailure{Kind: store.FailureProcess, Summary: "process exited"},
			wantBadge: BadgeDone,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			notifier := &recordingSpawnWakeNotifier{}
			manager, err := NewManager(
				WithHomePaths(testHomePaths(t)),
				WithSpawnWakeNotifier(notifier),
			)
			if err != nil {
				t.Fatalf("NewManager() error = %v", err)
			}
			cleanupTestManager(t, manager)
			manager.attentionStore = newPresenceAttentionStore()

			session := &Session{
				ID:          "child-1",
				AgentName:   "researcher",
				WorkspaceID: "ws-1",
				State:       StateActive,
				Lineage: &store.SessionLineage{
					ParentSessionID: "parent-1",
					RootSessionID:   "parent-1",
					SpawnDepth:      1,
					NotifyCreator:   true,
				},
				currentTurnID: "turn-1",
			}
			if test.canceled {
				session.currentPromptCancelTurn = "turn-1"
			}
			manager.mu.Lock()
			manager.sessions[session.ID] = session
			manager.mu.Unlock()
			if test.watched {
				if _, err := manager.SessionPresence(testutil.Context(t), session.ID, "", true); err != nil {
					t.Fatal(err)
				}
			}

			turnState := &promptTurnDispatchState{
				session: session, turnID: "turn-1", runID: "run-1", generation: 1,
				failed: test.failed, stopReason: test.stop,
			}
			if test.fatal != nil {
				turn := manager.settledPromptTurn(testutil.Context(t), session, turnState, test.fatal)
				manager.settlePromptAttention(testutil.Context(t), session, session.Info(), turn, nil)
			} else {
				manager.finishPromptPump(
					testutil.Context(t),
					session,
					turnState,
					nil,
					nil,
					nil,
					&promptPumpFatal{},
				)
			}

			if got := BadgeForInfo(session.Info()); got != test.wantBadge {
				t.Fatalf("badge = %s, want %s", got, test.wantBadge)
			}
			_, events := notifier.calls()
			if test.wantReason == "" {
				if len(events) != 0 {
					t.Fatalf("wakes = %#v, want none", events)
				}
				return
			}
			if len(events) != 1 || events[0].Reason != test.wantReason {
				t.Fatalf("wakes = %#v, want one %s wake", events, test.wantReason)
			}
		})
	}
}

// earlyStopPullRequests fakes the branch snapshot and pull request read model. saved is
// the stored branch, current the branch the saver records at settle, and refreshErr
// with refreshCause a failed forge refresh.
type earlyStopPullRequests struct {
	mu           sync.Mutex
	saved        string
	current      string
	prBranch     string
	refreshErr   error
	refreshCause string
}

func (r *earlyStopPullRequests) SessionBranches(_ context.Context, ids []string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		out[id] = r.saved
	}
	return out, nil
}

func (r *earlyStopPullRequests) PullRequests(_ context.Context, keys []BranchKey) map[BranchKey]PullRequestView {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[BranchKey]PullRequestView, len(keys))
	for _, key := range keys {
		if key.Branch == r.prBranch && r.refreshErr == nil {
			out[key] = PullRequestView{PullRequest: &PullRequest{Number: 7, State: PullRequestOpen}}
		}
	}
	return out
}

func (r *earlyStopPullRequests) RefreshBranch(_ context.Context, key BranchKey) (PullRequestView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refreshErr != nil {
		return PullRequestView{Lookup: PullRequestLookup{State: LookupError, Cause: r.refreshCause}}, r.refreshErr
	}
	if key.Branch == r.prBranch {
		return PullRequestView{PullRequest: &PullRequest{Number: 7, State: PullRequestOpen}}, nil
	}
	return PullRequestView{}, nil
}

func (r *earlyStopPullRequests) saveBranch(context.Context, *Info) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != "" {
		r.saved = r.current
	}
	return nil
}

// flakyEarlyStopAttentionStore fails the first early-stop writes, then delegates.
type flakyEarlyStopAttentionStore struct {
	store.SessionAttentionStore
	mu       sync.Mutex
	failures int
	count    int
}

func (s *flakyEarlyStopAttentionStore) MarkSessionEndedEarly(
	ctx context.Context, sessionID string, turnID string,
) (store.SessionAttentionCommit, error) {
	s.mu.Lock()
	s.count++
	fail := s.count <= s.failures
	s.mu.Unlock()
	if fail {
		return store.SessionAttentionCommit{}, errors.New("database is locked")
	}
	return s.SessionAttentionStore.MarkSessionEndedEarly(ctx, sessionID, turnID)
}

func (s *flakyEarlyStopAttentionStore) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count
}

type earlyStopQueueStore struct {
	*globaldb.GlobalDB
	unavailable atomic.Bool
}

func (s *earlyStopQueueStore) SessionInputQueueSummary(
	ctx context.Context, sessionID string,
) (store.SessionInputQueueSummary, error) {
	if s.unavailable.Load() {
		return store.SessionInputQueueSummary{}, errors.New("queue unavailable")
	}
	return s.GlobalDB.SessionInputQueueSummary(ctx, sessionID)
}

func earlyStopWorkSources(open WorkSignalKind) []WorkSignalSource {
	sources := make([]WorkSignalSource, 0, len(WorkSignalKindValues()))
	for _, name := range WorkSignalKindValues() {
		kind := WorkSignalKind(name)
		if kind == WorkSignalAgentProgress {
			continue
		}
		sources = append(sources, WorkSignalSource{
			Kind: kind,
			Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
				if kind != open {
					return nil, nil
				}
				now := time.Now().UTC()
				signal := WorkSignal{Kind: kind, Since: now, ValidUntil: now.Add(time.Hour), Ref: "open-work"}
				if kind == WorkSignalHeldInput {
					signal.AttentionReason = "Input held by paused instance"
				}
				return []WorkSignal{signal}, nil
			}),
		})
	}
	return sources
}

// Invariant: a child session whose turn ends with end_turn and nothing left to resume
// or deliver needs attention instead of reading done, durably across catalog reads, and
// wakes its parent once with the final answer even when the parent opted out of wakes.
// Owner: session supervision and spawn wake dispatch; canonical spawn_wake_test.go suite.
func TestManagerEarlyStopSupervision(t *testing.T) {
	t.Parallel()

	newEarlyStopHarness := func(
		t *testing.T, open WorkSignalKind, withParent bool, pullRequests *earlyStopPullRequests,
		overrides ...func(*globaldb.GlobalDB) store.SessionInputQueueStore,
	) (*harness, *globaldb.GlobalDB, *recordingSpawnWakeNotifier, *Session, *Session) {
		t.Helper()
		db := openManagerInputQueueStore(t)
		var queue store.SessionInputQueueStore = db
		if len(overrides) > 0 {
			queue = overrides[0](db)
		}
		notifier := &recordingSpawnWakeNotifier{}
		h := newHarness(t, WithSessionInputQueueStore(queue), WithSessionCatalog(db), WithSpawnWakeNotifier(notifier))
		registerManagerInputQueueWorkspace(t, db, h)
		cleanupTestManager(t, h.manager)
		h.manager.SetWorkSignalSources(earlyStopWorkSources(open)...)
		if pullRequests != nil {
			h.manager.ConfigurePullRequests(pullRequests, pullRequests)
			h.manager.ConfigureBranchSnapshotSaver(pullRequests.saveBranch)
		}
		parent := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
		var lineage *store.SessionLineage
		if withParent {
			lineage = &store.SessionLineage{
				ParentSessionID: parent.ID, RootSessionID: parent.ID, Kind: store.LineageKindProvenance,
			}
		}
		child, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Name: "executor", Workspace: h.workspaceID, Lineage: lineage,
		}))
		if err != nil {
			t.Fatalf("Create(child) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
		return h, db, notifier, parent, child
	}
	promptChild := func(t *testing.T, h *harness, child *Session) {
		t.Helper()
		events, err := h.manager.Prompt(testutil.Context(t), child.ID, "keep working until delivered")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, events)
	}

	t.Run("Should suppress the early-stop warning while a child awaits a password decision", func(t *testing.T) {
		t.Parallel()
		h, db, _, _, child := newEarlyStopHarness(t, "", true, nil)
		if _, err := db.DB().ExecContext(t.Context(),
			"UPDATE sessions SET pending_credential_count=1, attention_revision=attention_revision+1 WHERE id=?", child.ID,
		); err != nil {
			t.Fatal(err)
		}
		h.manager.PublishCredentialAttention(t.Context(), child.ID)
		promptChild(t, h, child)
		info := child.Info()
		if info.EndedEarlyTurnID != "" || info.PendingCredentialCount != 1 {
			t.Fatalf("ended early = %q, pending requests = %d", info.EndedEarlyTurnID, info.PendingCredentialCount)
		}
	})

	// Invariant: advancing an open attention revision replaces the creator wake even with the same badge.
	for _, kind := range []string{
		store.PendingInteractionKindPermission, store.PendingInteractionKindClarify,
	} {
		t.Run("Should replace queued attention after another "+kind, func(t *testing.T) {
			t.Parallel()
			h, _, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
			child.mu.Lock()
			child.Lineage.NotifyCreator = true
			child.mu.Unlock()
			h.manager.restartInputsHeld.Store(parent.ID, true)
			var entries []store.SessionInputQueueEntry
			notifier.deliver = func(ctx context.Context, creatorID string, event SpawnWakeEvent) error {
				entry, err := h.manager.EnqueueSyntheticWake(ctx, creatorID, SyntheticPromptOpts{
					MessageID: event.WakeEventID, Message: "Child needs input.",
					Metadata: acp.PromptSyntheticMeta{ChildSessionID: child.ID, WakeEventID: event.WakeEventID,
						Reason: string(event.Reason)},
				})
				if err == nil {
					entries = append(entries, entry)
				}
				return err
			}
			for _, id := range []string{"first", "second"} {
				if _, err := h.manager.createPendingInteraction(t.Context(), store.PendingInteractionCreate{
					SessionID: child.ID, InteractionID: id, ProviderRequestID: id, Kind: kind,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := h.manager.transitionPendingInteraction(
				t.Context(), child.ID, store.PendingInteractionTransition{
					InteractionID: "first", Status: store.PendingInteractionStatusResolved,
					Resolution: "allow", ResolvedBy: "operator",
				},
			); err != nil {
				t.Fatal(err)
			}
			if len(entries) != 3 {
				t.Fatalf("queued wakes = %d, want a replacement for each of three revisions", len(entries))
			}
			h.manager.restartInputsHeld.Delete(parent.ID)
			h.manager.startNextQueuedInputPrompt(parent.ID)
			for index, entry := range entries {
				want := store.SessionInputQueueStatusFailed
				if index == len(entries)-1 {
					want = store.SessionInputQueueStatusSent
				}
				waitForCondition(t, "revision wake settled", func() bool {
					row, err := h.manager.inputQueue.Get(t.Context(), parent.ID, entry.ID)
					return err == nil && row.Status == want
				})
			}
		})
	}

	// Invariant: only the current, uncovered attention revision reaches the creator.
	for _, covered := range []bool{false, true} {
		name := fmt.Sprintf("Should discard obsolete attention and honor monitor coverage %t", covered)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _, _, parent, child := newEarlyStopHarness(t, "", true, nil)
			h.manager.restartInputsHeld.Store(parent.ID, true)
			h.manager.ConfigureSpawnWakeCoverage(func(string, *Info, Badge) bool { return covered })
			var ids []string
			for revision := range 2 {
				child.mu.Lock()
				child.PendingClarifyCount = 1
				child.AttentionRevision = int64(revision + 1)
				child.mu.Unlock()
				wakeID := spawnWakeEventID(child.Info(), SpawnWakeReasonNeedsAttention)
				entry, err := h.manager.EnqueueSyntheticWake(t.Context(), parent.ID, SyntheticPromptOpts{
					MessageID: wakeID, Message: "Child needs input.",
					Metadata: acp.PromptSyntheticMeta{ChildSessionID: child.ID, WakeEventID: wakeID,
						Reason: string(SpawnWakeReasonNeedsAttention)},
				})
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, entry.ID)
			}
			h.manager.restartInputsHeld.Delete(parent.ID)
			h.manager.startNextQueuedInputPrompt(parent.ID)
			for index, id := range ids {
				want := store.SessionInputQueueStatusFailed
				if index == 1 && !covered {
					want = store.SessionInputQueueStatusSent
				}
				waitForCondition(t, "attention wake settled", func() bool {
					entry, err := h.manager.inputQueue.Get(t.Context(), parent.ID, id)
					return err == nil && entry.Status == want
				})
			}
		})
	}

	t.Run("Should exclude only the consumed batch while sent receipts are pending", func(t *testing.T) {
		t.Parallel()
		var receipts *queueSentFailureStore
		failReceipts := func(db *globaldb.GlobalDB) store.SessionInputQueueStore {
			receipts = &queueSentFailureStore{GlobalDB: db}
			return receipts
		}
		h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil, failReceipts)
		origin, err := encodePromptOrigin(&acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindSession, SessionID: parent.ID, WorkspaceID: h.workspaceID, Hop: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"head", "follower"} {
			if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
				ID: id, SessionID: child.ID,
				Origin: origin, Text: id, QueueCap: 8, Now: h.manager.now(),
			}); err != nil {
				t.Fatal(err)
			}
		}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			out := make(chan acp.AgentEvent, 1)
			out <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID, PromptStopReason: acp.PromptStopReasonEndTurn}
			close(out)
			return out, nil
		}
		h.manager.startNextQueuedInputPrompt(child.ID)
		waitForCondition(t, "unanswered batch alarm", func() bool {
			_, wakes := notifier.calls()
			return len(wakes) > 0
		})
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		if summary, err := db.SessionInputQueueSummary(
			t.Context(),
			child.ID,
		); err != nil ||
			summary.PendingLeased != 2 {
			t.Fatalf("expected two delayed receipts, got %+v, %v", summary, err)
		}
		if _, wakes := notifier.calls(); len(wakes) != 1 || !wakes[0].EndedEarly || len(managerPromptCalls(h)) != 1 {
			t.Fatalf("expected one alarm for one turn, got %+v", wakes)
		}
		// A slow receipt of the head must not move the start of the turn for the follower.
		waitForCondition(t, "receipt attempts of both entries", func() bool {
			return receipts.attempts.Load() >= 2*queuedInputSentAttempts
		})
		if receipts.mixedSentAt.Load() {
			t.Fatal("receipts of one batch carried different times")
		}
		ctx, now := t.Context(), h.manager.now()
		steer, err := db.StageSessionSteer(ctx, store.SessionInputQueueInsert{
			ID: "unconfirmed", SessionID: child.ID, TargetTurnID: child.Info().EndedEarlyTurnID,
			Origin: origin, Text: "later approval", QueueCap: 8, Now: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok, err := db.ReserveSessionSteer(ctx, child.ID, steer.ID, now); err != nil || !ok {
			t.Fatalf("reserve unconsumed steer = %v, %v", ok, err)
		}
		if err := h.manager.checkEarlyStopQueue(ctx, child.ID); !errors.Is(err, errSpawnWakeStale) {
			t.Fatalf("unconsumed lease did not block an alarm: %v", err)
		}
		if _, err := db.ResolveSessionSteer(
			ctx,
			child.ID,
			steer.ID,
			store.SteerDeliveryPendingInjection,
			now,
		); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.checkEarlyStopQueue(ctx, child.ID); !errors.Is(err, errSpawnWakeStale) {
			t.Fatalf("unconfirmed injection did not block an alarm: %v", err)
		}
	})

	t.Run("Should retry failed writes of an unchanged early-stop decision and its removal", func(t *testing.T) {
		t.Parallel()
		queue := &earlyStopQueueStore{}
		override := func(db *globaldb.GlobalDB) store.SessionInputQueueStore {
			queue.GlobalDB = db
			return queue
		}
		h, _, _, _, child := newEarlyStopHarness(t, "", true, nil, override)
		queue.unavailable.Store(true)
		ctx := t.Context()
		path := child.MetaPath()
		blocked := t.TempDir()
		for _, turn := range []string{"unanswered", ""} {
			before := readMeta(t, path).EarlyStopRetry
			child.supervisionInspectMu.Lock()
			child.mu.Lock()
			child.metaPath = blocked
			child.mu.Unlock()
			h.manager.updateEarlyStopRetry(ctx, child, turn)
			child.mu.Lock()
			child.metaPath = path
			child.mu.Unlock()
			child.supervisionInspectMu.Unlock()
			if got := readMeta(t, path).EarlyStopRetry; got != before || got.TurnID == turn {
				t.Fatalf("failed write changed durable retry from %+v to %+v", before, got)
			}
			if err := h.manager.Supervise(ctx, h.manager.now()); err != nil {
				t.Fatal(err)
			}
			child.mu.RLock()
			dirty := child.earlyStopRetryDirty
			child.mu.RUnlock()
			if got := readMeta(t, path).EarlyStopRetry; got.TurnID != turn || dirty {
				t.Fatalf("retry after supervision = %+v, dirty = %t, want saved turn %q", got, dirty, turn)
			}
		}
	})

	for _, outcome := range []string{
		"recovery", "settled monitor", "restart", "restart with monitor", "queued input", "new turn",
		"restart after clear", "restart with required parent", "restart twice",
		"async answer", "restart after async answer", "restart then dismiss", "failed setup",
		"restart after failed maintenance", "restart after failed agent command",
	} {
		t.Run("Should recheck an unanswered settlement after queue failure and "+outcome, func(t *testing.T) {
			t.Parallel()
			queue := &earlyStopQueueStore{}
			override := func(db *globaldb.GlobalDB) store.SessionInputQueueStore {
				queue.GlobalDB = db
				return queue
			}
			h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil, override)
			restart := strings.HasPrefix(outcome, "restart")
			if restart {
				promptChild(t, h, parent)
			}
			if outcome == "restart with required parent" {
				if err := h.manager.Stop(t.Context(), child.ID); err != nil {
					t.Fatal(err)
				}
				worker, err := h.manager.Spawn(t.Context(), &SpawnOpts{
					ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true,
					NotifyCreatorSet: true, NotifyCreator: false,
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { reportSessionStop(t, h, worker.ID) })
				child = worker
			}
			if outcome == "restart after clear" {
				cleared, err := h.manager.ClearConversation(t.Context(), child.ID)
				if err != nil {
					t.Fatal(err)
				}
				if err := waitForSessionStartRun(t.Context(), h.manager.sessionStartRun(cleared.ID)); err != nil {
					t.Fatal(err)
				}
				if cleared.Info().TranscriptEpoch == 0 {
					t.Fatal("clear did not advance the transcript epoch")
				}
				child = cleared
			}
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				queue.unavailable.Store(true)
				out := make(chan acp.AgentEvent, 1)
				out <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID,
					PromptStopReason: acp.PromptStopReasonEndTurn}
				close(out)
				return out, nil
			}
			promptChild(t, h, child)
			dispatched := child.Meta().RestartBoundary
			if dispatched == nil || dispatched.TurnID == "" {
				t.Fatal("missing dispatch checkpoint")
			}
			turnID := dispatched.TurnID
			if strings.HasSuffix(outcome, "async answer") {
				events := make(chan acp.AgentEvent, 1)
				starter := &resumeFakeStarter{events: events}
				if err := h.manager.handleAsyncClarifyResume(t.Context(), child.ID, starter, "Proceed"); err != nil {
					t.Fatal(err)
				}
				turnID = child.CurrentTurnID()
				prior := child.Meta().EarlyStopRetry
				events <- acp.AgentEvent{
					Type: acp.EventTypeDone, SessionID: child.ID, TurnID: turnID, Timestamp: h.manager.now(),
					StopReason: string(acp.PromptStopReasonEndTurn), PromptStopReason: acp.PromptStopReasonEndTurn,
				}
				starter.closeEvents()
				drain, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				if err := h.manager.WaitForPromptDrains(drain); err != nil {
					t.Fatal(err)
				}
				if turnID == "" || turnID == dispatched.TurnID || prior.TurnID != "" {
					t.Fatalf("async turn %q retained the previous decision: %+v", turnID, prior)
				}
			}
			supervise := func() {
				t.Helper()
				if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
					t.Fatal(err)
				}
			}
			supervise()
			if _, wakes := notifier.calls(); len(wakes) != 0 || child.Info().EndedEarlyTurnID != "" {
				t.Fatalf("premature alarm: %+v", wakes)
			}
			settled := child.Info()
			if settled.LastSettledRevision == 0 {
				t.Fatal("missing settled revision")
			}
			meta, err := h.manager.readMetaWithContext(t.Context(), child.ID)
			if err != nil || meta.RestartBoundary == nil || meta.RestartBoundary.TurnID != dispatched.TurnID ||
				meta.EarlyStopRetry.TurnID != turnID || meta.EarlyStopRetry.CreatorID != parent.ID {
				t.Fatalf(
					"dispatch = %+v, deferred classification = %+v, %v",
					meta.RestartBoundary,
					meta.EarlyStopRetry,
					err,
				)
			}
			queue.unavailable.Store(false)
			restartManager := func(ids ...string) {
				t.Helper()
				calls := len(managerPromptCalls(h))
				for _, id := range ids {
					if err := h.manager.StopWithCause(t.Context(), id, CauseShutdown, "restart"); err != nil {
						t.Fatal(err)
					}
				}
				if err := h.manager.Shutdown(t.Context()); err != nil {
					t.Fatal(err)
				}
				h.driver.promptHook = nil
				h.manager = newManagerWithHarness(t, h, WithSessionCatalog(db),
					WithSessionInputQueueStore(queue), WithSpawnWakeNotifier(notifier))
				cleanupTestManager(t, h.manager)
				h.manager.SetWorkSignalSources(earlyStopWorkSources("")...)
				if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
					t.Fatal(err)
				}
				resumed, ok := h.manager.Get(child.ID)
				_, creatorActive := h.manager.Get(parent.ID)
				required := outcome == "restart with required parent"
				if !ok || creatorActive != required || len(managerPromptCalls(h)) != calls {
					t.Fatalf("child active = %t, creator active = %t, required = %t, prompt replay = %t",
						ok, creatorActive, required, len(managerPromptCalls(h)) != calls)
				}
				child = resumed
				if got := child.Info().TranscriptEpoch; got != settled.TranscriptEpoch {
					t.Fatalf("restored transcript epoch = %d, want %d", got, settled.TranscriptEpoch)
				}
			}
			if outcome == "failed setup" || strings.HasPrefix(outcome, "restart after failed") {
				calls := len(managerPromptCalls(h))
				recorder := child.recorderHandle()
				readErr := errors.New("cannot open prompt delivery")
				child.setRecorder(&promptDeliveryQueryRecorder{EventRecorder: recorder, maxReadError: readErr})
				var delivery PromptDelivery
				var setupErr error
				switch outcome {
				case "restart after failed maintenance":
					delivery = PromptDeliveryMaintenance
					_, setupErr = h.manager.PromptWithOpts(t.Context(), child.ID, PromptOpts{
						Delivery: delivery, Message: "/compact",
					})
				case "restart after failed agent command":
					delivery = PromptDeliveryAgentCommand
					child.replaceAdvertisedCommands([]store.SessionAdvertisedCommand{{Name: "deploy"}}, h.manager.now())
					_, setupErr = h.manager.RequestAgentCommand(t.Context(), child.ID, AgentCommandRequest{
						Name: "deploy", Caller: PromptCaller{Kind: "human", ID: "operator", Source: "http"},
					})
				default:
					_, setupErr = h.manager.Prompt(t.Context(), child.ID, "replacement")
				}
				child.setRecorder(recorder)
				if !errors.Is(setupErr, readErr) || len(managerPromptCalls(h)) != calls {
					t.Fatalf("expected delivery setup failure before provider dispatch, got %v", setupErr)
				}
				attempt := readMeta(t, child.MetaPath())
				if attempt.RestartBoundary == nil || attempt.RestartBoundary.TurnID == dispatched.TurnID ||
					attempt.RestartBoundary.Delivery != string(delivery) ||
					!reflect.DeepEqual(attempt.EarlyStopRetry, meta.EarlyStopRetry) ||
					!reflect.DeepEqual(attempt.EarlyStopRetry.Boundary, dispatched) {
					t.Fatalf("replacement changed the pending warning: %+v", attempt.EarlyStopRetry)
				}
				dispatched = attempt.RestartBoundary
			}
			if restart {
				restartManager(child.ID, parent.ID)
			}
			want := 0
			switch outcome {
			case "settled monitor", "restart with monitor":
				h.manager.ConfigureSpawnWakeCoverage(func(creator string, info *Info, badge Badge) bool {
					return creator == parent.ID && info.ID == settled.ID && badge == BadgeDone &&
						info.TranscriptEpoch == settled.TranscriptEpoch &&
						info.LastSettledRevision == settled.LastSettledRevision
				})
			case "recovery", "restart", "async answer", "restart after async answer",
				"restart after clear", "restart with required parent", "restart twice", "failed setup",
				"restart after failed maintenance", "restart after failed agent command":
				want = 1
			case "queued input":
				if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
					ID: "later", SessionID: child.ID, Text: "more work", QueueCap: 8, Now: h.manager.now(),
				}); err != nil {
					t.Fatal(err)
				}
				supervise()
				if _, wakes := notifier.calls(); len(wakes) != 0 || child.Info().EndedEarlyTurnID != "" ||
					readMeta(t, child.MetaPath()).EarlyStopRetry.TurnID != turnID {
					t.Fatalf("pending input changed the deferred settlement: %+v", wakes)
				}
				h.manager.SetWorkSignalSources(earlyStopWorkSources(WorkSignalHeldInput)...)
				supervise()
				supervise()
				if _, wakes := notifier.calls(); len(wakes) != 0 || child.Info().EndedEarlyTurnID != "" ||
					readMeta(t, child.MetaPath()).EarlyStopRetry.TurnID != turnID {
					t.Fatalf("held input changed the deferred settlement: %+v", wakes)
				}
				if _, err := h.manager.CancelQueuedPrompt(t.Context(), child.ID, "later"); err != nil {
					t.Fatal(err)
				}
				h.manager.SetWorkSignalSources(earlyStopWorkSources("")...)
				want = 1
			case "new turn":
				h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					out := make(chan acp.AgentEvent, 1)
					out <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID,
						PromptStopReason: acp.PromptStopReasonCancelled}
					close(out)
					return out, nil
				}
				promptChild(t, h, child)
			}
			if restart && outcome != "restart with required parent" {
				supervise()
				if outcome == "restart then dismiss" {
					if child.Info().EndedEarlyTurnID != turnID {
						t.Fatal("missing alarm before dismissal")
					}
					if _, err := h.manager.MarkAttentionSeen(t.Context(), child.ID); err != nil {
						t.Fatal(err)
					}
				}
				if outcome == "restart twice" {
					if got := child.Info().EndedEarlyTurnID; got != turnID {
						t.Fatalf("mark before second restart = %q, want %q", got, turnID)
					}
					retry := readMeta(t, child.MetaPath()).EarlyStopRetry
					if !retry.AlarmPending || retry.TurnID != turnID || retry.CreatorID != parent.ID {
						t.Fatalf("missing durable warning before second restart: %+v", retry)
					}
					restartManager(child.ID)
					supervise()
				}
				if _, wakes := notifier.calls(); len(wakes) != 0 {
					t.Fatalf("wake sent to a dormant provenance parent: %+v", wakes)
				}
				if _, active := h.manager.Get(parent.ID); active {
					t.Fatal("supervision reopened an idle provenance parent")
				}
				if err := h.manager.ResumeWaitingSession(t.Context(), parent.ID); err != nil {
					t.Fatal(err)
				}
			}
			supervise()
			supervise()
			if _, wakes := notifier.calls(); len(wakes) != want || (want == 1 && !wakes[0].EndedEarly) {
				t.Fatalf("alarms after %s = %+v, want %d", outcome, wakes, want)
			}
			if mark := child.Info().EndedEarlyTurnID; (want == 0 && mark != "") ||
				(want == 1 && mark != turnID) {
				t.Fatalf("early-stop turn after %s = %q", outcome, mark)
			}
			current, err := h.manager.readMetaWithContext(t.Context(), child.ID)
			if err != nil || current.RestartBoundary == nil ||
				current.EarlyStopRetry != (store.SessionEarlyStopRetry{}) ||
				(outcome != "new turn" && current.RestartBoundary.TurnID != dispatched.TurnID) {
				t.Fatalf("unresolved classification: %+v, %v", current.EarlyStopRetry, err)
			}
		})
	}

	t.Run("Should retry an early stop until the creator accepts the same alarm", func(t *testing.T) {
		t.Parallel()
		h, _, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
		notifier.mu.Lock()
		notifier.err = ErrSpawnWakeRetryable
		notifier.mu.Unlock()
		promptChild(t, h, child)
		pending := readMeta(t, child.MetaPath()).EarlyStopRetry
		if !pending.AlarmPending || pending.TurnID == "" || pending.TurnID != child.Info().EndedEarlyTurnID ||
			pending.CreatorID != parent.ID {
			t.Fatalf("missing pending alarm after failed admission: %+v", pending)
		}
		notifier.mu.Lock()
		notifier.err = nil
		notifier.mu.Unlock()
		for range 2 {
			if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
				t.Fatal(err)
			}
		}
		if _, wakes := notifier.calls(); len(wakes) != 2 || !wakes[0].EndedEarly || !wakes[1].EndedEarly ||
			wakes[0].WakeEventID != wakes[1].WakeEventID {
			t.Fatalf("expected one failed attempt and one admission of the same warning, got %+v", wakes)
		}
		if retry := readMeta(t, child.MetaPath()).EarlyStopRetry; retry != (store.SessionEarlyStopRetry{}) {
			t.Fatalf("admitted alarm still pending: %+v", retry)
		}
	})

	for _, stale := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should retry an early stop lookup with stale occurrence %t", stale), func(t *testing.T) {
			t.Parallel()
			h, _, notifier, _, child := newEarlyStopHarness(t, "", true, nil)
			child.mu.Lock()
			child.EndedEarlyTurnID = "original"
			child.mu.Unlock()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			h.manager.dispatchSpawnWake(ctx, child.Info(), BadgeNeedsAttention)
			if _, wakes := notifier.calls(); len(wakes) != 0 {
				t.Fatalf("alarm before successful lookup: %+v", wakes)
			}
			want := 1
			if stale {
				child.mu.Lock()
				child.EndedEarlyTurnID = "newer"
				child.mu.Unlock()
				want = 0
			}
			for range 2 {
				if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
					t.Fatal(err)
				}
			}
			if _, wakes := notifier.calls(); len(wakes) != want {
				t.Fatalf("retried alarms = %+v, want %d", wakes, want)
			}
		})
	}

	t.Run("Should suppress early stop while an accepted wake or message waits", func(t *testing.T) {
		t.Parallel()
		h, db, notifier, _, child := newEarlyStopHarness(t, "", true, nil)
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			h.manager.restartInputsHeld.Store(child.ID, true)
			if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
				ID:        "monitor-wake",
				SessionID: child.ID,
				TurnID:    "wake-turn",
				MessageID: "monitor:early",
				Text:      "exit",
				OwnerKind: store.SessionInputOwnerSynthetic,
				Now:       h.manager.now(),
				QueueCap:  8,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{
					RunID:    "early",
					Metadata: []byte(`{"kind":"monitor"}`),
				},
			}); err != nil {
				return nil, err
			}
			out := make(chan acp.AgentEvent, 1)
			out <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID, PromptStopReason: acp.PromptStopReasonEndTurn}
			close(out)
			return out, nil
		}
		promptChild(t, h, child)
		ctx := t.Context()
		if summary, err := h.manager.InputQueueSummary(ctx, child.ID); err != nil || summary.PendingInputs != 1 {
			t.Fatalf("pending input = %+v, %v", summary, err)
		}
		if _, wakes := notifier.calls(); len(wakes) != 0 || child.Info().EndedEarlyTurnID != "" {
			t.Fatalf("pending monitor wake triggered early stop: %+v", wakes)
		}

		retry := readMeta(t, child.MetaPath()).EarlyStopRetry
		boundary := child.Meta().RestartBoundary
		if boundary == nil || retry.TurnID == "" || retry.TurnID != boundary.TurnID || retry.AlarmPending {
			t.Fatalf("missing deferred decision for the unanswered turn: %+v", retry)
		}
		if _, err := h.manager.CancelQueuedPrompt(ctx, child.ID, "monitor-wake"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := h.manager.Supervise(ctx, h.manager.now()); err != nil {
				t.Fatal(err)
			}
		}
		if _, wakes := notifier.calls(); len(wakes) != 1 || !wakes[0].EndedEarly ||
			child.Info().EndedEarlyTurnID != retry.TurnID || readMeta(t, child.MetaPath()).EarlyStopRetry.TurnID != "" {
			t.Fatalf("expected one alarm for the original turn after cancellation, got %+v", wakes)
		}
	})

	t.Run("Should retain a prepared alarm until the child input is canceled", func(t *testing.T) {
		t.Parallel()
		h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
		ctx := t.Context()
		if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
			ID: "monitor-wake", SessionID: child.ID, Text: "follow-up", QueueCap: 8, Now: h.manager.now(),
		}); err != nil {
			t.Fatal(err)
		}
		child.mu.Lock()
		child.EndedEarlyTurnID = "prior-turn"
		child.mu.Unlock()
		info := child.Info()
		meta := &acp.PromptSyntheticMeta{
			Kind:           SpawnWakeKindEndedEarly,
			ChildSessionID: child.ID,
			WakeEventID: spawnWakeEventID(
				info,
				SpawnWakeReasonNeedsAttention,
			),
			Reason: string(SpawnWakeReasonNeedsAttention),
		}
		h.manager.dispatchSpawnWake(ctx, info, BadgeNeedsAttention)
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("delivered an alarm with pending input: %+v", wakes)
		}
		if err := h.manager.validateSpawnWake(ctx, parent.ID, meta); !errors.Is(err, errSpawnWakeStale) {
			t.Fatalf("alarm with pending input = %v, want stale", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		err := h.manager.validateSpawnWake(canceled, parent.ID, meta)
		if !errors.Is(err, errSpawnWakeLookup) || !errors.Is(err, context.Canceled) {
			t.Fatalf("lookup failure = %v, want retryable cancellation", err)
		}
		if _, err := h.manager.CancelQueuedPrompt(ctx, child.ID, "monitor-wake"); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := h.manager.Supervise(ctx, h.manager.now()); err != nil {
				t.Fatal(err)
			}
		}
		if _, wakes := notifier.calls(); len(wakes) != 1 || wakes[0].WakeEventID != meta.WakeEventID {
			t.Fatalf("supervision lost the prepared alarm: %+v", wakes)
		}
		for range 2 {
			h.manager.dispatchSpawnWake(ctx, info, BadgeNeedsAttention)
		}
		if _, wakes := notifier.calls(); len(wakes) != 1 || wakes[0].WakeEventID != meta.WakeEventID {
			t.Fatalf("expected one alarm after cancellation, got %+v", wakes)
		}
	})

	// Invariant: only a session that owes its parent a delivery can stop before delivering.
	for _, tc := range []struct {
		name       string
		annotation string
		lineage    store.LineageKind
		wantMark   bool
	}{
		{name: "Should leave an extension group member to its own group", annotation: "member"},
		{name: "Should leave an extension group helper to its own group", annotation: "helper"},
		{
			name:       "Should keep supervising a child that leads an extension group",
			annotation: store.SessionAnnotationKindLead, wantMark: true,
		},
		{name: "Should not flag a forked session", lineage: store.LineageKindFork},
		{name: "Should not flag a continued session", lineage: store.LineageKindContinue},
		{name: "Should not flag a side chat", lineage: store.LineageKindSide},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
			promptChild(t, h, child)
			if child.Info().EndedEarlyTurnID == "" {
				t.Fatal("plain child was not flagged before the session changed owner")
			}
			if tc.annotation != "" {
				if err := db.CompareAndSetSessionAnnotation(t.Context(), store.SessionAnnotationUpdate{
					SessionID: child.ID, WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID,
					Namespace: "swarm",
					Annotation: &store.SessionAnnotation{
						Namespace: "swarm", Key: "sw_1", Kind: tc.annotation, Name: "executor",
					},
				}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.lineage != "" {
				child.mu.Lock()
				child.Lineage.Kind, child.Lineage.OriginAgentName = tc.lineage, "coder"
				child.mu.Unlock()
			}
			check := func(stage string, wantWakes int) {
				t.Helper()
				info := child.Info()
				attention, err := db.GetSessionAttention(t.Context(), child.ID)
				if err != nil {
					t.Fatal(err)
				}
				if (info.EndedEarlyTurnID != "") != tc.wantMark ||
					attention.EndedEarlyTurnID != info.EndedEarlyTurnID ||
					(BadgeForInfo(info) == BadgeNeedsAttention) != tc.wantMark {
					t.Fatalf("%s: badge = %s, live mark = %q, durable mark = %q, want mark %t", stage,
						BadgeForInfo(info), info.EndedEarlyTurnID, attention.EndedEarlyTurnID, tc.wantMark)
				}
				if _, wakes := notifier.calls(); len(wakes) != wantWakes {
					t.Fatalf("%s: parent wakes = %#v, want %d", stage, wakes, wantWakes)
				}
			}

			// A wake that waits in the creator's queue follows the current owner too.
			_, sent := notifier.calls()
			if len(sent) != 1 {
				t.Fatalf("parent wakes = %#v, want one before the session changed owner", sent)
			}
			err := h.manager.validateSpawnWake(t.Context(), parent.ID, &acp.PromptSyntheticMeta{
				Kind: SpawnWakeKindEndedEarly, ChildSessionID: child.ID,
				Reason: string(sent[0].Reason), WakeEventID: sent[0].WakeEventID,
			})
			if (tc.wantMark && err != nil) || (!tc.wantMark && !errors.Is(err, errSpawnWakeStale)) {
				t.Fatalf("queued wake validation = %v, want current %t", err, tc.wantMark)
			}

			// The mark an earlier daemon left on the settled session clears without a new turn.
			if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
				t.Fatal(err)
			}
			check("after supervision", 1)

			promptChild(t, h, child)
			wantWakes := 1
			if tc.wantMark {
				wantWakes = 2
			}
			check("after the next turn", wantWakes)
		})
	}

	annotateMember := func(ctx context.Context, h *harness, db *globaldb.GlobalDB, childID string) error {
		return db.CompareAndSetSessionAnnotation(ctx, store.SessionAnnotationUpdate{
			SessionID: childID, WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID, Namespace: "swarm",
			Annotation: &store.SessionAnnotation{Namespace: "swarm", Key: "sw_1", Kind: "member", Name: "executor"},
		})
	}

	// Invariant: a failed ownership read defers the decision, which then uses the current evidence.
	for _, tc := range []struct {
		name      string
		member    bool
		delivered bool
		wantMark  bool
	}{
		{name: "Should flag an ordinary child after a failed ownership read", wantMark: true},
		{name: "Should not flag a group member after a failed ownership read", member: true},
		{name: "Should not flag a child whose pull request appears after a failed ownership read", delivered: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pullRequests := &earlyStopPullRequests{saved: "fix/issue"}
			h, db, notifier, _, child := newEarlyStopHarness(t, "", true, pullRequests)
			catalog := &flakyAnnotationCatalog{GlobalDB: db}
			catalog.unavailable.Store(true)
			h.manager.sessionCatalog = catalog
			if tc.member {
				if err := annotateMember(t.Context(), h, db, child.ID); err != nil {
					t.Fatal(err)
				}
			}
			supervise := func() {
				t.Helper()
				if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
					t.Fatal(err)
				}
			}

			promptChild(t, h, child)
			supervise()
			if _, wakes := notifier.calls(); child.Info().EndedEarlyTurnID != "" || len(wakes) != 0 {
				t.Fatalf("decided with unknown ownership: mark = %q, wakes = %#v",
					child.Info().EndedEarlyTurnID, wakes)
			}

			if tc.delivered {
				pullRequests.mu.Lock()
				pullRequests.prBranch = pullRequests.saved
				pullRequests.mu.Unlock()
			}
			catalog.unavailable.Store(false)
			supervise()
			supervise()
			wantWakes := 0
			if tc.wantMark {
				wantWakes = 1
			}
			_, wakes := notifier.calls()
			if marked := child.Info().EndedEarlyTurnID != ""; marked != tc.wantMark || len(wakes) != wantWakes {
				t.Fatalf("after recovery: mark = %t, wakes = %#v, want mark %t", marked, wakes, tc.wantMark)
			}
		})
	}

	t.Run("Should not wake the parent when the child joins a group during the decision", func(t *testing.T) {
		t.Parallel()
		h, db, notifier, _, child := newEarlyStopHarness(t, "", true, nil)
		var joined atomic.Bool
		h.manager.ConfigureBranchSnapshotSaver(func(ctx context.Context, info *Info) error {
			if info.ID != child.ID || !joined.CompareAndSwap(false, true) {
				return nil
			}
			return annotateMember(ctx, h, db, child.ID)
		})

		promptChild(t, h, child)
		if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
			t.Fatal(err)
		}

		if _, wakes := notifier.calls(); !joined.Load() || len(wakes) != 0 {
			t.Fatalf("joined = %t, parent wakes = %#v, want none for a group member", joined.Load(), wakes)
		}
		if mark := child.Info().EndedEarlyTurnID; mark != "" {
			t.Fatalf("ended_early_turn_id = %q, want the mark cleared", mark)
		}
	})

	// Invariant: answering the creator's current input delivers a review turn without requiring a PR.
	name := "Should deliver a watched brief and an unwatched creator follow-up but flag an unanswered turn"
	t.Run(name, func(t *testing.T) {
		t.Parallel()
		h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
		service, err := NewReplyWatchService(db, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetReplyWatchService(service)
		h.manager.restartInputsHeld.Store(parent.ID, true)
		for _, watched := range []bool{true, false} {
			id := fmt.Sprintf("creator-message-%t", watched)
			result, err := h.manager.SendPrompt(t.Context(), child.ID, SendPromptOpts{
				Message: "Review and answer the creator.", MessageID: id, IdempotencyKey: id,
				NotifyOnComplete: watched,
				Origin: &acp.PromptOriginMeta{Kind: "session", SessionID: parent.ID,
					WorkspaceID: h.workspaceID, Hop: 1},
			})
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, result.Events)
			if watched {
				if _, err := db.GetReplyWatch(t.Context(), store.ReplyWatchID(child.ID, id)); err != nil {
					t.Fatalf("initial brief has no reply watch: %v", err)
				}
			}
			info := child.Info()
			if info.EndedEarlyTurnID != "" || BadgeForInfo(info) == BadgeNeedsAttention {
				t.Fatalf("answered creator input marked abandoned: %#v", info)
			}
		}
		if _, wakes := notifier.calls(); len(wakes) != 0 {
			t.Fatalf("answered review turns emitted attention wakes: %#v", wakes)
		}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			out := make(chan acp.AgentEvent, 1)
			out <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID,
				PromptStopReason: acp.PromptStopReasonEndTurn}
			close(out)
			return out, nil
		}
		result, err := h.manager.SendPrompt(t.Context(), child.ID, SendPromptOpts{
			Message: "Review this follow-up too.", MessageID: "unanswered", IdempotencyKey: "unanswered",
			Origin: &acp.PromptOriginMeta{Kind: "session", SessionID: parent.ID,
				WorkspaceID: h.workspaceID, Hop: 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, result.Events)
		if info := child.Info(); info.EndedEarlyTurnID == "" || BadgeForInfo(info) != BadgeNeedsAttention {
			t.Fatalf("unanswered creator input was not flagged: %#v", info)
		}
		if _, wakes := notifier.calls(); len(wakes) != 1 || !wakes[0].EndedEarly {
			t.Fatalf("unanswered turn wakes = %#v, want one early-stop alarm", wakes)
		}
	})

	t.Run("Should accept the answer of a quota replay to the creator input of its refused turn", func(t *testing.T) {
		t.Parallel()
		h, db, _, parent, child := newEarlyStopHarness(t, "", true, nil)
		recordReplyEvent(t, h, child, acp.AgentEvent{
			Type: acp.EventTypeUserMessage, TurnID: "refused", Text: "Review and answer the creator.",
		}.WithPromptOrigin(&acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindSession, SessionID: parent.ID, WorkspaceID: h.workspaceID, Hop: 1,
		}))
		seedQuotaReplay(t, db, child.ID, "refused", "replay", 1)
		recordReplyEvent(t, h, child,
			acp.AgentEvent{Type: acp.EventTypeError, TurnID: "refused", Error: "rate limited"})
		sendQuotaTestRow(t, db, child.ID, "wait-refused", "replay")
		if answered, err := h.manager.turnAnsweredCreator(
			t.Context(),
			child,
			parent.ID,
			"replay",
		); err != nil ||
			answered {
			t.Fatalf("turnAnsweredCreator() before the answer = %t, %v; want false", answered, err)
		}
		recordReplyCompletion(t, h, child, "replay", "The review is complete.", acp.EventTypeDone)
		if answered, err := h.manager.turnAnsweredCreator(
			t.Context(),
			child,
			parent.ID,
			"replay",
		); err != nil ||
			!answered {
			t.Fatalf("turnAnsweredCreator() after the answer = %t, %v; want true", answered, err)
		}
	})

	t.Run("Should flag the early stop durably and wake the parent with the final answer", func(t *testing.T) {
		t.Parallel()
		h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)

		promptChild(t, h, child)

		info := child.Info()
		if info.EndedEarlyTurnID == "" || BadgeForInfo(info) != BadgeNeedsAttention {
			t.Fatalf("child badge = %s ended_early_turn_id = %q, want needs-attention", BadgeForInfo(info),
				info.EndedEarlyTurnID)
		}
		if got := BoardColumnFor(BadgeForInfo(info), ""); got != BoardNeedsYou {
			t.Fatalf("board column = %s, want %s", got, BoardNeedsYou)
		}
		parents, events := notifier.calls()
		if len(events) != 1 || parents[0] != parent.ID {
			t.Fatalf("parent wakes = %#v to %#v, want one wake to %s", events, parents, parent.ID)
		}
		if events[0].Badge != BadgeNeedsAttention || events[0].Reason != SpawnWakeReasonNeedsAttention ||
			events[0].FinalAnswer != "reply" || events[0].Detail != endedEarlyWakeDetail {
			t.Fatalf("parent wake = %#v, want the early-stop wake carrying the final answer", events[0])
		}

		attention, err := db.GetSessionAttention(testutil.Context(t), child.ID)
		if err != nil || attention.EndedEarlyTurnID != info.EndedEarlyTurnID {
			t.Fatalf("durable attention = %#v, %v; want turn %q", attention, err, info.EndedEarlyTurnID)
		}
		durable, err := h.manager.durableSessionInfoForLifecycleTransition(testutil.Context(t), child.ID)
		if err != nil {
			t.Fatalf("durable catalog read error = %v", err)
		}
		if got := BadgeForInfo(durable); got != BadgeNeedsAttention {
			t.Fatalf("durable catalog badge = %s, want needs-attention after a runtime-less read", got)
		}
	})

	t.Run("Should settle under a creator completion monitor and flag the next unwatched turn", func(t *testing.T) {
		t.Parallel()
		h, _, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
		child.mu.Lock()
		child.Lineage.NotifyCreator = true
		child.mu.Unlock()
		matchesCompletion := func(creatorID string, info *Info, badge Badge) bool {
			return creatorID == parent.ID && info.ID == child.ID && badge == BadgeDone
		}
		h.manager.ConfigureSpawnWakeCoverage(func(creatorID string, info *Info, badge Badge) bool {
			if !matchesCompletion(creatorID, info, badge) {
				return false
			}
			observed := child.Info()
			// A monitor can fire as soon as the child reads as settled, fencing it to that revision.
			return BadgeForInfo(observed) == BadgeRunning ||
				(info.LastSettledRevision != 0 && info.LastSettledRevision == observed.LastSettledRevision)
		})

		promptChild(t, h, child)

		live := child.Info()
		durable, err := h.manager.durableSessionInfoForLifecycleTransition(t.Context(), child.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, info := range []*Info{live, durable} {
			badge, dismissible := BadgeForInfo(info), AttentionDismissible(info)
			if badge != BadgeDone || info.EndedEarlyTurnID != "" || dismissible {
				t.Fatalf(
					"covered child badge = %s, early-stop turn = %q, dismissible = %t; want done without attention",
					badge,
					info.EndedEarlyTurnID,
					dismissible,
				)
			}
		}
		if _, events := notifier.calls(); len(events) != 0 {
			t.Fatalf("creator wakes = %#v, want only the session monitor's wake", events)
		}

		settled := live.LastSettledRevision
		h.manager.ConfigureSpawnWakeCoverage(func(creatorID string, info *Info, badge Badge) bool {
			return matchesCompletion(creatorID, info, badge) && info.LastSettledRevision == settled
		})
		promptChild(t, h, child)
		info := child.Info()
		if badge := BadgeForInfo(info); badge != BadgeNeedsAttention || !AttentionDismissible(info) {
			t.Fatalf("unwatched child badge = %s, dismissible = %t; want dismissible needs-attention",
				badge, AttentionDismissible(info))
		}
		if _, events := notifier.calls(); len(events) != 1 || !events[0].EndedEarly {
			t.Fatalf("creator wakes = %#v, want one early-stop alarm for the unwatched turn", events)
		}
	})

	t.Run("Should leave an early-stop alarm to the creator session monitor", func(t *testing.T) {
		t.Parallel()
		h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
		h.manager.ConfigureSpawnWakeCoverage(func(creatorID string, info *Info, badge Badge) bool {
			return creatorID == parent.ID && info.ID == child.ID && badge == BadgeNeedsAttention
		})

		promptChild(t, h, child)

		attention, err := db.GetSessionAttention(t.Context(), child.ID)
		if err != nil || attention.EndedEarlyTurnID == "" {
			t.Fatalf("attention = %#v, %v; want the monitor to observe the early-stop state", attention, err)
		}
		if _, events := notifier.calls(); len(events) != 0 {
			t.Fatalf("creator wakes = %#v, want only the session monitor's wake", events)
		}
	})

	t.Run("Should synchronously deliver the settling child's alarm to an idle creator", func(t *testing.T) {
		t.Parallel()
		h, _, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
		var parentEvents <-chan acp.AgentEvent
		notifier.deliver = func(ctx context.Context, creatorID string, event SpawnWakeEvent) error {
			var err error
			parentEvents, err = h.manager.PromptSynthetic(ctx, creatorID, SyntheticPromptOpts{
				MessageID: event.WakeEventID, Message: "Review the child's answer.",
				Metadata: acp.PromptSyntheticMeta{Kind: SpawnWakeKindEndedEarly, ChildSessionID: child.ID,
					Reason: string(event.Reason), WakeEventID: event.WakeEventID},
			})
			return err
		}
		promptChild(t, h, child)
		if parentEvents == nil {
			t.Fatal("the idle creator received no wake stream")
		}
		collectEvents(t, parentEvents)
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		if len(h.driver.promptCalls) != 2 || h.driver.promptCalls[1].Meta.Synthetic == nil ||
			h.driver.promptCalls[1].Meta.Synthetic.ChildSessionID != child.ID {
			t.Fatalf("provider calls = %#v, want the child then its creator alarm", h.driver.promptCalls)
		}
		if parent.IsPrompting() {
			t.Fatal("the creator wake did not settle")
		}
	})

	for _, tc := range []struct {
		name    string
		advance bool
		during  string
		seen    bool
		pending string
	}{
		{name: "Should dispatch an early-stop wake while its child occurrence is current"},
		{name: "Should retain a queued alarm while the child has pending input", pending: "before claim"},
		{name: "Should release the alarm if child input arrives during dispatch", pending: "after claim"},
		{name: "Should retain the queued alarm when the operator views its child", seen: true},
		{name: "Should drop a queued early-stop wake after its child starts another turn", advance: true},
		{name: "Should revalidate the child after input hooks", during: "input"},
		{name: "Should revalidate the child after prompt augmentation", during: "augment"},
		{name: "Should revalidate the child after turn start hooks", during: "turn"},
		{name: "Should drop an alarm during newer child prompt setup", during: "child_setup"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
			promptChild(t, h, child)
			_, wakes := notifier.calls()
			if len(wakes) != 1 {
				t.Fatalf("child wakes = %#v, want one early-stop wake", wakes)
			}
			h.manager.restartInputsHeld.Store(parent.ID, true)
			wake := wakes[0]
			queued, err := h.manager.EnqueueSyntheticWake(t.Context(), parent.ID, SyntheticPromptOpts{
				MessageID: wake.WakeEventID, Message: "Child turn ended with no open work.",
				Metadata: acp.PromptSyntheticMeta{
					Kind: SpawnWakeKindEndedEarly, ChildSessionID: child.ID,
					Reason: string(wake.Reason), WakeEventID: wake.WakeEventID,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.seen {
				before := child.Info()
				if _, err := h.manager.SessionPresence(t.Context(), child.ID, "", true); err != nil {
					t.Fatal(err)
				}
				after := child.Info()
				if after.AttentionRevision <= before.AttentionRevision ||
					after.EndedEarlyTurnID != before.EndedEarlyTurnID {
					t.Fatalf("presence attention = %#v, want a seen revision of the same early-stop occurrence", after)
				}
			}
			if tc.advance {
				h.manager.SetWorkSignalSources(earlyStopWorkSources(WorkSignalActiveMonitor)...)
				promptChild(t, h, child)
			}
			var setupDone chan error
			var releaseSetup func()
			if tc.during == "child_setup" {
				entered, release := make(chan struct{}), make(chan struct{})
				releaseSetup = sync.OnceFunc(func() { close(release) })
				t.Cleanup(releaseSetup)
				setupDone = make(chan error, 1)
				h.manager.SetWorkSignalSources(earlyStopWorkSources(WorkSignalActiveMonitor)...)
				h.manager.hooks = fullHookSet(&spyHookDispatcher{dispatchTurnStartFn: func(
					_ context.Context, payload hookspkg.TurnStartPayload,
				) (hookspkg.TurnStartPayload, error) {
					if payload.SessionID == child.ID {
						close(entered)
						<-release
					}
					return payload, nil
				}})
				go func() {
					events, err := h.manager.Prompt(t.Context(), child.ID, "next child turn")
					if err == nil {
						for range events {
						}
					}
					setupDone <- err
				}()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Fatal("new child setup did not reach turn.start")
				}
				if info := child.Info(); info.EndedEarlyTurnID == "" || child.CurrentTurnID() == info.EndedEarlyTurnID {
					t.Fatalf("child setup = %+v, want newer current turn and uncleared early-stop mark", info)
				}
			}
			if tc.during != "" && tc.during != "child_setup" {
				advanceChild := func() {
					h.manager.SetWorkSignalSources(earlyStopWorkSources(WorkSignalActiveMonitor)...)
					promptChild(t, h, child)
				}
				dispatcher := &spyHookDispatcher{}
				if tc.during == "input" {
					dispatcher.dispatchInputPreSubmitFn = func(
						_ context.Context,
						payload hookspkg.InputPreSubmitPayload,
					) (hookspkg.InputPreSubmitPayload, error) {
						if payload.SessionID == parent.ID {
							advanceChild()
						}
						return payload, nil
					}
				}
				if tc.during == "turn" {
					dispatcher.dispatchTurnStartFn = func(
						_ context.Context,
						payload hookspkg.TurnStartPayload,
					) (hookspkg.TurnStartPayload, error) {
						if payload.SessionID == parent.ID {
							advanceChild()
						}
						return payload, nil
					}
				}
				h.manager.hooks = fullHookSet(dispatcher)
				if tc.during == "augment" {
					h.manager.inputAugmenter = func(
						_ context.Context,
						target *Session,
						message string,
					) (string, error) {
						if target.ID == parent.ID {
							advanceChild()
						}
						return message, nil
					}
				}
			}
			if tc.pending != "" {
				holdChildInput := sync.OnceFunc(func() {
					h.manager.restartInputsHeld.Store(child.ID, true)
					if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
						ID: "follow-up", SessionID: child.ID, Text: "continue", QueueCap: 8, Now: h.manager.now(),
					}); err != nil {
						t.Fatal(err)
					}
				})
				if tc.pending == "before claim" {
					holdChildInput()
				} else {
					h.manager.inputAugmenter = func(_ context.Context, target *Session, message string) (string, error) {
						if target.ID == parent.ID {
							holdChildInput()
						}
						return message, nil
					}
				}
			}
			h.manager.restartInputsHeld.Delete(parent.ID)
			h.manager.startNextQueuedInputPrompt(parent.ID)
			if tc.pending != "" {
				entry, err := h.manager.inputQueue.Get(t.Context(), parent.ID, queued.ID)
				if err != nil || entry.Status != store.SessionInputQueueStatusQueued ||
					entry.MessageID != wake.WakeEventID || (tc.pending == "before claim" && entry.AttemptCount != 0) ||
					len(managerPromptCalls(h)) != 1 {
					t.Fatalf("alarm changed while child input waited: %+v, %v", entry, err)
				}
				if _, err := h.manager.CancelQueuedPrompt(t.Context(), child.ID, "follow-up"); err != nil {
					t.Fatal(err)
				}
			}
			wantStatus := store.SessionInputQueueStatusSent
			if tc.advance || tc.during != "" {
				wantStatus = store.SessionInputQueueStatusFailed
			}
			waitForCondition(t, "the queued child wake to settle", func() bool {
				entry, readErr := h.manager.inputQueue.Get(t.Context(), parent.ID, queued.ID)
				return readErr == nil && entry.Status == wantStatus
			})
			if releaseSetup != nil {
				releaseSetup()
				if err := <-setupDone; err != nil {
					t.Fatal(err)
				}
			}
			h.driver.mu.Lock()
			defer h.driver.mu.Unlock()
			wakeCalls := 0
			for _, call := range h.driver.promptCalls {
				if call.Meta.Synthetic != nil && call.Meta.Synthetic.Kind == SpawnWakeKindEndedEarly {
					wakeCalls++
				}
			}
			wantCalls := 1
			if tc.advance || tc.during != "" {
				wantCalls = 0
			}
			if wakeCalls != wantCalls {
				t.Fatalf("early-stop provider calls = %d, want %d", wakeCalls, wantCalls)
			}
			if wantCalls == 0 {
				if countEventType(readStoredEvents(t, parent), acp.EventTypeSyntheticReentry) != 0 {
					t.Fatal("a discarded alarm left a replayable parent input")
				}
				parent.mu.RLock()
				hasRestartBoundary := parent.restartBoundary != nil
				parent.mu.RUnlock()
				if hasRestartBoundary {
					t.Fatal("a discarded alarm created a restart checkpoint")
				}
			}
		})
	}

	t.Run(
		"Should dispatch a sibling alarm before a held alarm and retry the original after cancellation",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, db, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
			sibling, err := h.manager.Create(ctx, &CreateOpts{
				AgentName: "coder", Name: "sibling", Workspace: h.workspaceID,
				Lineage: &store.SessionLineage{
					ParentSessionID: parent.ID, RootSessionID: parent.ID, Kind: store.LineageKindProvenance,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, sibling.ID) })
			h.manager.restartInputsHeld.Store(parent.ID, true)
			promptChild(t, h, child)
			promptChild(t, h, sibling)
			_, wakes := notifier.calls()
			if len(wakes) != 2 || wakes[0].ChildSessionID != child.ID || wakes[1].ChildSessionID != sibling.ID {
				t.Fatalf("expected two distinct child alarms, got %+v", wakes)
			}
			var ids []string
			for _, wake := range wakes {
				entry, enqueueErr := h.manager.EnqueueSyntheticWake(ctx, parent.ID, SyntheticPromptOpts{
					MessageID: wake.WakeEventID, Message: "Child turn ended with no open work.",
					Metadata: acp.PromptSyntheticMeta{
						Kind: SpawnWakeKindEndedEarly, ChildSessionID: wake.ChildSessionID,
						Reason: string(wake.Reason), WakeEventID: wake.WakeEventID,
					},
				})
				if enqueueErr != nil {
					t.Fatal(enqueueErr)
				}
				ids = append(ids, entry.ID)
			}
			if first, ok, peekErr := db.PeekNextSessionInput(
				ctx,
				parent.ID,
			); peekErr != nil || !ok ||
				first.ID != ids[0] {
				t.Fatalf("queue head = %q, want %q: %v", first.ID, ids[0], peekErr)
			}
			h.manager.restartInputsHeld.Store(child.ID, true)
			if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID: "held", SessionID: child.ID, Text: "continue", QueueCap: 8, Now: h.manager.now(),
			}); err != nil {
				t.Fatal(err)
			}
			inspectChild := func(kind WorkSignalKind) {
				t.Helper()
				h.manager.SetWorkSignalSources(earlyStopWorkSources(kind)...)
				if err := h.manager.superviseSession(ctx, child, h.manager.now()); err != nil {
					t.Fatal(err)
				}
			}
			inspectChild(WorkSignalHeldInput)
			h.manager.SetWorkSignalSources(earlyStopWorkSources("")...)
			h.manager.restartInputsHeld.Delete(parent.ID)
			h.manager.startNextQueuedInputPrompt(parent.ID)
			waitSent := func(id string) {
				t.Helper()
				waitForCondition(t, "the creator to receive the child alarm", func() bool {
					entry, readErr := h.manager.inputQueue.Get(ctx, parent.ID, id)
					return readErr == nil && entry.Status == store.SessionInputQueueStatusSent
				})
			}
			waitSent(ids[1])
			first, err := h.manager.inputQueue.Get(ctx, parent.ID, ids[0])
			if err != nil || first.Status != store.SessionInputQueueStatusQueued || first.AttemptCount != 0 ||
				first.MessageID != wakes[0].WakeEventID {
				t.Fatalf("held alarm changed during sibling dispatch: %+v, %v", first, err)
			}
			if _, err := h.manager.CancelQueuedPrompt(ctx, child.ID, "held"); err != nil {
				t.Fatal(err)
			}
			inspectChild("")
			waitSent(ids[0])
			var order []string
			for _, call := range managerPromptCalls(h) {
				if meta := call.Meta.Synthetic; meta != nil && meta.Kind == SpawnWakeKindEndedEarly {
					order = append(order, meta.WakeEventID)
				}
			}
			if !slices.Equal(order, []string{wakes[1].WakeEventID, wakes[0].WakeEventID}) {
				t.Fatalf("unexpected child alarm delivery order: %q", order)
			}
		},
	)

	t.Run("Should retry a transient durable child lookup without losing its alarm", func(t *testing.T) {
		t.Parallel()
		h, _, notifier, parent, child := newEarlyStopHarness(t, "", true, nil)
		promptChild(t, h, child)
		_, wakes := notifier.calls()
		if len(wakes) != 1 {
			t.Fatalf("wakes = %#v, want one alarm", wakes)
		}
		catalog := &flakySpawnWakeCatalog{SessionCatalog: h.manager.sessionCatalog, childID: child.ID}
		h.manager.sessionCatalog = catalog
		h.manager.mu.Lock()
		delete(h.manager.sessions, child.ID)
		h.manager.mu.Unlock()
		defer func() {
			h.manager.mu.Lock()
			h.manager.sessions[child.ID] = child
			h.manager.mu.Unlock()
		}()
		wake := wakes[0]
		queued, err := h.manager.EnqueueSyntheticWake(t.Context(), parent.ID, SyntheticPromptOpts{
			MessageID: wake.WakeEventID, Message: "Review the child's answer.",
			Metadata: acp.PromptSyntheticMeta{Kind: SpawnWakeKindEndedEarly, ChildSessionID: child.ID,
				Reason: string(wake.Reason), WakeEventID: wake.WakeEventID},
		})
		if err != nil {
			t.Fatal(err)
		}
		waitForCondition(t, "the child wake to retry its durable lookup and dispatch", func() bool {
			entry, err := h.manager.inputQueue.Get(t.Context(), parent.ID, queued.ID)
			return err == nil && entry.Status == store.SessionInputQueueStatusSent
		})
		catalog.mu.Lock()
		defer catalog.mu.Unlock()
		if catalog.calls < 2 {
			t.Fatalf("child lookups = %d, want a failed read and successful retry", catalog.calls)
		}
	})

	t.Run("Should clear the early stop when the next prompt starts", func(t *testing.T) {
		t.Parallel()
		h, db, notifier, _, child := newEarlyStopHarness(t, "", true, nil)
		promptChild(t, h, child)
		h.manager.SetWorkSignalSources(earlyStopWorkSources(WorkSignalActiveMonitor)...)

		promptChild(t, h, child)

		if info := child.Info(); info.EndedEarlyTurnID != "" || BadgeForInfo(info) != BadgeWaiting {
			t.Fatalf("child badge = %s ended_early_turn_id = %q, want waiting with the mark cleared",
				BadgeForInfo(info), info.EndedEarlyTurnID)
		}
		attention, err := db.GetSessionAttention(testutil.Context(t), child.ID)
		if err != nil || attention.EndedEarlyTurnID != "" {
			t.Fatalf("durable attention = %#v, %v; want the mark cleared", attention, err)
		}
		if _, events := notifier.calls(); len(events) != 1 {
			t.Fatalf("parent wakes = %#v, want only the first early-stop wake", events)
		}
	})

	t.Run("Should retry a failed early-stop write before settling attention", func(t *testing.T) {
		t.Parallel()
		h, db, notifier, _, child := newEarlyStopHarness(t, "", true, nil)
		flaky := &flakyEarlyStopAttentionStore{SessionAttentionStore: h.manager.attentionStore, failures: 1}
		h.manager.attentionStore = flaky

		promptChild(t, h, child)

		attention, err := db.GetSessionAttention(testutil.Context(t), child.ID)
		if err != nil || attention.EndedEarlyTurnID == "" || flaky.calls() < 2 {
			t.Fatalf("durable attention = %#v, %v after %d writes; want the retried mark",
				attention, err, flaky.calls())
		}
		if _, events := notifier.calls(); len(events) != 1 || !events[0].EndedEarly {
			t.Fatalf("parent wakes = %#v, want one early-stop wake after the retry", events)
		}
	})

	t.Run("Should flag a child whose remote cannot host a pull request", func(t *testing.T) {
		t.Parallel()
		h, _, notifier, _, child := newEarlyStopHarness(t, "", true, &earlyStopPullRequests{
			saved: "fix/issue", refreshErr: errors.New("no supported remote"), refreshCause: "unsupported_remote",
		})

		promptChild(t, h, child)

		if info := child.Info(); info.EndedEarlyTurnID == "" || BadgeForInfo(info) != BadgeNeedsAttention {
			t.Fatalf("child badge = %s ended_early_turn_id = %q, want needs-attention",
				BadgeForInfo(info), info.EndedEarlyTurnID)
		}
		if _, events := notifier.calls(); len(events) != 1 || !events[0].EndedEarly {
			t.Fatalf("parent wakes = %#v, want one early-stop wake", events)
		}
	})

	for _, tc := range []struct {
		name         string
		open         WorkSignalKind
		withParent   bool
		pullRequests *earlyStopPullRequests
		stopReason   acp.PromptStopReason
	}{
		{name: "Should not flag a child that registered a monitor", open: WorkSignalActiveMonitor, withParent: true},
		{name: "Should not flag a child that delegated work", open: WorkSignalActiveChild, withParent: true},
		{name: "Should not flag a child awaiting another session's reply", open: WorkSignalAwaitingReply, withParent: true},
		{
			name: "Should not flag a child with a linked pull request", withParent: true,
			pullRequests: &earlyStopPullRequests{saved: "fix/issue", prBranch: "fix/issue"},
		},
		{
			name: "Should not flag a child that opened a pull request on a new branch during its turn", withParent: true,
			pullRequests: &earlyStopPullRequests{current: "fix/new", prBranch: "fix/new"},
		},
		{
			name: "Should not flag a child when the pull request lookup fails transiently", withParent: true,
			pullRequests: &earlyStopPullRequests{
				saved: "fix/issue", refreshErr: errors.New("forge timeout"), refreshCause: "provider_failed",
			},
		},
		{
			name: "Should not flag a child whose turn stopped on the token limit", withParent: true,
			stopReason: acp.PromptStopReasonMaxTokens,
		},
		{name: "Should not flag a top-level session without a parent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, _, notifier, _, child := newEarlyStopHarness(t, tc.open, tc.withParent, tc.pullRequests)
			if tc.stopReason != "" {
				h.driver.mu.Lock()
				h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					events := make(chan acp.AgentEvent, 2)
					events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "partial"}
					events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID, PromptStopReason: tc.stopReason}
					close(events)
					return events, nil
				}
				h.driver.mu.Unlock()
			}

			promptChild(t, h, child)

			if info := child.Info(); info.EndedEarlyTurnID != "" || BadgeForInfo(info) == BadgeNeedsAttention {
				t.Fatalf("child badge = %s ended_early_turn_id = %q, want no early-stop flag",
					BadgeForInfo(info), info.EndedEarlyTurnID)
			}
			if _, events := notifier.calls(); len(events) != 0 {
				t.Fatalf("parent wakes = %#v, want none for an opted-out parent", events)
			}
		})
	}
}

// flakyAnnotationCatalog fails annotation reads while it is unavailable.
type flakyAnnotationCatalog struct {
	*globaldb.GlobalDB
	unavailable atomic.Bool
}

func (c *flakyAnnotationCatalog) SessionAnnotationsByIDs(
	ctx context.Context, ids []string,
) (map[string]store.SessionAnnotationEntry, error) {
	if c.unavailable.Load() {
		return nil, errors.New("temporary annotation read failure")
	}
	return c.GlobalDB.SessionAnnotationsByIDs(ctx, ids)
}

// flakySpawnWakeCatalog fails only the first child read at the durable I/O boundary.
type flakySpawnWakeCatalog struct {
	store.SessionCatalog
	mu               sync.Mutex
	childID          string
	calls            int
	failInstanceRead bool
}

func (c *flakySpawnWakeCatalog) SessionInstanceID(ctx context.Context, id string) (string, error) {
	if c.failInstanceRead && id == c.childID {
		c.mu.Lock()
		c.calls++
		fail := c.calls == 1
		c.mu.Unlock()
		if fail {
			return "", errors.New("temporary instance binding read failure")
		}
	}
	return c.SessionCatalog.SessionInstanceID(ctx, id)
}

func (c *flakySpawnWakeCatalog) ListSessions(
	ctx context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	if query.ID == c.childID {
		c.mu.Lock()
		c.calls++
		fail := c.calls == 1
		c.mu.Unlock()
		if fail {
			return nil, errors.New("temporary catalog read failure")
		}
	}
	return c.SessionCatalog.ListSessions(ctx, query)
}
