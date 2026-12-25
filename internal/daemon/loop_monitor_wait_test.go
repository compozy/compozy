package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/worktree"
)

// Invariant: a parked monitor wait is observed once by the daemon and resumed with
// one envelope and monitor provenance; losing the claim never duplicates it.
func TestMonitorWaitRunnerShouldResumeWithEnvelope(t *testing.T) {
	t.Parallel()

	spec, err := json.Marshal(dsl.MonitorWait{Kind: dsl.MonitorKindTimer, Delay: "1s"})
	if err != nil {
		t.Fatal(err)
	}
	parked := looppkg.ParkedMonitorWait{
		WorkspaceID: "ws-1", ProfileID: "profile-1", LoopRunID: "run-1", LoopName: "delivery",
		Generation: 1, NodeID: "soak_wait", ItemIndex: 0, IssuedEpoch: 2, Spec: spec,
	}
	store := newFakeMonitorWaitStore(parked)
	runner := newFakeMonitorWaitRunner(t, store, map[string]MonitorWaiter{
		dsl.MonitorKindTimer: fakeMonitorWaiter{outcome: monitorWaitOutcome{
			Kind: dsl.MonitorKindTimer, Status: monitorWaitStatusSettled,
			Reason: monitorWaitReasonTimerElapsed, Timer: &monitorTimerOutcome{DelayMS: 1000},
		}},
	})
	if err := runner.Reconcile(t.Context()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	mutation := store.awaitResume(t)
	if mutation.WorkspaceID != looppkg.WorkspaceID("ws-1") ||
		mutation.RunID != looppkg.RunID("run-1") || mutation.NodeID != looppkg.NodeID("soak_wait") ||
		mutation.Generation != 1 || mutation.ItemIndex != 0 {
		t.Fatalf("resume identity = %#v, want the parked wait", mutation)
	}
	if mutation.ClaimedByKind != monitorWaitClaimedByKind ||
		mutation.ClaimedByID != parked.MonitorWaitIdentity() || mutation.AdmissionAttempts != 1 {
		t.Fatalf("resume provenance = %#v, want monitor identity", mutation)
	}
	var outcome monitorWaitOutcome
	if err := json.Unmarshal(mutation.Payload, &outcome); err != nil {
		t.Fatalf("decode resume payload error = %v", err)
	}
	if outcome.Kind != dsl.MonitorKindTimer || outcome.Status != monitorWaitStatusSettled ||
		outcome.Reason != monitorWaitReasonTimerElapsed || outcome.Timer == nil ||
		outcome.Timer.DelayMS != 1000 || outcome.ObservedAt.IsZero() {
		t.Fatalf("resume envelope = %#v, want settled timer envelope", outcome)
	}
	store.setParked()
	if err := runner.Reconcile(t.Context()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
}

func TestMonitorWaitRunnerShouldReconcileCapsCancelAndBoot(t *testing.T) {
	t.Parallel()

	t.Run("Should fail a wait over the per-run cap with a named cause", func(t *testing.T) {
		t.Parallel()
		spec, err := json.Marshal(dsl.MonitorWait{Kind: dsl.MonitorKindTimer, Delay: "1h"})
		if err != nil {
			t.Fatal(err)
		}
		release := make(chan struct{})
		started := make(chan struct{}, 1)
		blocking := fakeMonitorWaiter{wait: func(ctx context.Context) (monitorWaitOutcome, error) {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-ctx.Done():
				return monitorWaitOutcome{}, ctx.Err()
			case <-release:
				return monitorWaitOutcome{Kind: dsl.MonitorKindTimer, Status: monitorWaitStatusSettled}, nil
			}
		}}
		store := newFakeMonitorWaitStore(
			looppkg.ParkedMonitorWait{WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1,
				NodeID: "first", IssuedEpoch: 1, Spec: spec},
			looppkg.ParkedMonitorWait{WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1,
				NodeID: "second", IssuedEpoch: 1, Spec: spec},
		)
		runner := newFakeMonitorWaitRunner(t, store, map[string]MonitorWaiter{
			dsl.MonitorKindTimer: blocking,
		}, MonitorWaitCaps{MaxPerRun: 1, MaxPerWorkspace: 64, MaxPerDaemon: 256})
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("first watcher never started")
		}
		mutation := store.awaitResume(t)
		var outcome monitorWaitOutcome
		if err := json.Unmarshal(mutation.Payload, &outcome); err != nil {
			t.Fatalf("decode limit payload error = %v", err)
		}
		if mutation.NodeID != looppkg.NodeID("second") || outcome.Status != monitorWaitStatusFailed ||
			outcome.Reason != monitorWaitReasonLimit {
			t.Fatalf("limit resume = %s/%#v, want second failed with monitor_wait_limit",
				mutation.NodeID, outcome)
		}
		close(release)
		store.setParked()
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
	})

	t.Run("Should cancel a watcher whose wait is no longer parked", func(t *testing.T) {
		t.Parallel()
		spec, err := json.Marshal(dsl.MonitorWait{Kind: dsl.MonitorKindTerminal, TerminalID: "term-1"})
		if err != nil {
			t.Fatal(err)
		}
		canceled := make(chan struct{})
		started := make(chan struct{}, 1)
		store := newFakeMonitorWaitStore(looppkg.ParkedMonitorWait{
			WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "tests_wait",
			IssuedEpoch: 1, Spec: spec,
		})
		runner := newFakeMonitorWaitRunner(t, store, map[string]MonitorWaiter{
			dsl.MonitorKindTerminal: fakeMonitorWaiter{wait: func(ctx context.Context) (monitorWaitOutcome, error) {
				select {
				case started <- struct{}{}:
				default:
				}
				<-ctx.Done()
				close(canceled)
				return monitorWaitOutcome{}, ctx.Err()
			}},
		})
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("watcher never started")
		}
		store.setParked()
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile(after unpark) error = %v", err)
		}
		select {
		case <-canceled:
		case <-time.After(2 * time.Second):
			t.Fatal("watcher was not canceled after its wait left the parked set")
		}
	})

	t.Run("Should ignore a lost claim without resuming twice", func(t *testing.T) {
		t.Parallel()
		spec, err := json.Marshal(dsl.MonitorWait{Kind: dsl.MonitorKindTimer, Delay: "1s"})
		if err != nil {
			t.Fatal(err)
		}
		store := newFakeMonitorWaitStore(looppkg.ParkedMonitorWait{
			WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "soak",
			IssuedEpoch: 1, Spec: spec,
		})
		store.conflict = true
		runner := newFakeMonitorWaitRunner(t, store, map[string]MonitorWaiter{
			dsl.MonitorKindTimer: fakeMonitorWaiter{outcome: monitorWaitOutcome{
				Kind: dsl.MonitorKindTimer, Status: monitorWaitStatusSettled,
				Reason: monitorWaitReasonTimerElapsed,
			}},
		})
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		store.awaitAttempt(t)
		store.setParked()
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile(after conflict) error = %v", err)
		}
		store.assertNoExtraResume(t)
	})

	t.Run("Should re-arm parked waits at boot", func(t *testing.T) {
		t.Parallel()
		spec, err := json.Marshal(dsl.MonitorWait{Kind: dsl.MonitorKindTimer, Delay: "1s"})
		if err != nil {
			t.Fatal(err)
		}
		store := newFakeMonitorWaitStore(looppkg.ParkedMonitorWait{
			WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "boot",
			IssuedEpoch: 1, Spec: spec,
		})
		runner := newFakeMonitorWaitRunner(t, store, map[string]MonitorWaiter{
			dsl.MonitorKindTimer: fakeMonitorWaiter{outcome: monitorWaitOutcome{
				Kind: dsl.MonitorKindTimer, Status: monitorWaitStatusSettled,
				Reason: monitorWaitReasonTimerElapsed,
			}},
		})
		ready := make(chan struct{})
		close(ready)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if err := runner.Start(ctx, ready); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		mutation := store.awaitResume(t)
		if mutation.NodeID != looppkg.NodeID("boot") {
			t.Fatalf("boot resume = %#v, want the parked wait", mutation)
		}
		if err := runner.Shutdown(context.Background()); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
	})

	t.Run("Should forward the persisted creation time to a re-armed watcher", func(t *testing.T) {
		t.Parallel()
		spec, err := json.Marshal(dsl.MonitorWait{Kind: dsl.MonitorKindTimer, Delay: "1h"})
		if err != nil {
			t.Fatal(err)
		}
		createdAt := time.Now().Add(-29 * time.Minute)
		store := newFakeMonitorWaitStore(looppkg.ParkedMonitorWait{
			WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "soak",
			IssuedEpoch: 1, Spec: spec, CreatedAt: createdAt,
		})
		observed := make(chan monitorWaitTarget, 1)
		runner := newFakeMonitorWaitRunner(t, store, map[string]MonitorWaiter{
			dsl.MonitorKindTimer: fakeMonitorWaiter{
				target: func(target monitorWaitTarget) { observed <- target },
				outcome: monitorWaitOutcome{
					Kind: dsl.MonitorKindTimer, Status: monitorWaitStatusSettled,
					Reason: monitorWaitReasonTimerElapsed,
				},
			},
		})
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		select {
		case target := <-observed:
			if !target.CreatedAt.Equal(createdAt) {
				t.Fatalf("re-armed target created_at = %s, want %s", target.CreatedAt, createdAt)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("re-armed watcher never observed the parked wait")
		}
		store.awaitResume(t)
		store.setParked()
		if err := runner.Reconcile(t.Context()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
	})
}

func TestMonitorWaitWatchersShouldSettleAndFailClosed(t *testing.T) {
	t.Parallel()

	t.Run("Should settle a timer and report its delay", func(t *testing.T) {
		t.Parallel()
		outcome, err := (timerMonitorWaiter{}).Wait(t.Context(), monitorWaitTarget{
			Spec: dsl.MonitorWait{Kind: dsl.MonitorKindTimer, Delay: "5ms"},
		})
		if err != nil || outcome.Status != monitorWaitStatusSettled ||
			outcome.Reason != monitorWaitReasonTimerElapsed || outcome.Timer == nil ||
			outcome.Timer.DelayMS != 5 {
			t.Fatalf("timer outcome = %#v, %v", outcome, err)
		}
	})

	t.Run("Should retain timer deadline after rearming", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		outcome, err := (timerMonitorWaiter{}).Wait(ctx, monitorWaitTarget{
			CreatedAt: time.Now().Add(-2 * time.Hour),
			Spec:      dsl.MonitorWait{Kind: dsl.MonitorKindTimer, Delay: "1h"},
		})
		if err != nil || outcome.Reason != monitorWaitReasonTimerElapsed || outcome.Timer == nil ||
			outcome.Timer.DelayMS != time.Hour.Milliseconds() {
			t.Fatalf("rearmed timer outcome = %#v, %v", outcome, err)
		}
	})

	t.Run("Should settle terminal exit and match and fail absent terminals", func(t *testing.T) {
		t.Parallel()
		exitCode := 7
		handle := &fakeTerminalHandle{result: &terminalpkg.WaitResult{
			Reason: monitorWaitReasonExit, ExitCode: &exitCode, Screen: "done", Untrusted: true,
		}}
		outcome, err := (terminalMonitorWaiter{manager: func() terminalpkg.Manager {
			return &fakeTerminalManager{handle: handle}
		}}).Wait(t.Context(), monitorWaitTarget{
			WorkspaceID: "ws-1", ProfileID: "p", Spec: dsl.MonitorWait{
				Kind: dsl.MonitorKindTerminal, TerminalID: "term-1", Until: dsl.MonitorUntilExit,
			},
		})
		if err != nil || outcome.Status != monitorWaitStatusSettled ||
			outcome.Reason != monitorWaitReasonExit || outcome.Terminal == nil ||
			outcome.Terminal.ExitCode == nil || *outcome.Terminal.ExitCode != 7 ||
			outcome.Terminal.Screen != "done" || !outcome.Terminal.Untrusted {
			t.Fatalf("terminal exit outcome = %#v, %v", outcome, err)
		}
		if handle.condition.Until != dsl.MonitorUntilExit {
			t.Fatalf("terminal condition = %#v, want exit", handle.condition)
		}

		handle.result = &terminalpkg.WaitResult{Reason: monitorWaitReasonMatch, Screen: "ready"}
		handle.condition = terminalpkg.WaitCondition{}
		outcome, err = (terminalMonitorWaiter{manager: func() terminalpkg.Manager {
			return &fakeTerminalManager{handle: handle}
		}}).Wait(t.Context(), monitorWaitTarget{Spec: dsl.MonitorWait{
			Kind: dsl.MonitorKindTerminal, TerminalID: "term-1", Until: dsl.MonitorUntilMatch,
			Pattern: "ready",
		}})
		if err != nil || outcome.Status != monitorWaitStatusSettled ||
			outcome.Reason != monitorWaitReasonMatch {
			t.Fatalf("terminal match outcome = %#v, %v", outcome, err)
		}
		if handle.condition.Until != dsl.MonitorUntilMatch || handle.condition.Pattern != "ready" {
			t.Fatalf("terminal condition = %#v, want match/ready", handle.condition)
		}

		outcome, err = (terminalMonitorWaiter{manager: func() terminalpkg.Manager {
			return &fakeTerminalManager{err: errors.New("not found")}
		}}).Wait(t.Context(), monitorWaitTarget{Spec: dsl.MonitorWait{
			Kind: dsl.MonitorKindTerminal, TerminalID: "missing",
		}})
		if err != nil || outcome.Status != monitorWaitStatusFailed ||
			outcome.Reason != monitorWaitReasonTerminalUnavailable {
			t.Fatalf("absent terminal outcome = %#v, %v", outcome, err)
		}
	})

	t.Run("Should settle any and all session conditions and never count unknown", func(t *testing.T) {
		t.Parallel()
		statuses := []monitorpkg.TargetStatus{
			{SessionID: "sess-a", State: monitorpkg.TargetStateIdle},
			{SessionID: "sess-b", State: monitorpkg.TargetStateUnknown},
		}
		targets := &fakeSessionTargets{statuses: statuses}
		outcome, err := (sessionMonitorWaiter{targets: func() monitorpkg.SessionTargets {
			return targets
		}}).Wait(t.Context(), monitorWaitTarget{Spec: dsl.MonitorWait{
			Kind: dsl.MonitorKindSession, Targets: []string{"sess-a", "sess-b"},
			Until: dsl.MonitorUntilAny, States: []string{monitorpkg.TargetStateIdle},
		}})
		if err != nil || outcome.Status != monitorWaitStatusSettled ||
			outcome.Reason != monitorWaitReasonConditionMet || outcome.Session == nil ||
			len(outcome.Session.Targets) != 2 {
			t.Fatalf("session any outcome = %#v, %v", outcome, err)
		}
		if outcome.Session.Targets[0].SessionID != "sess-a" || !outcome.Session.Targets[0].Matched ||
			outcome.Session.Targets[1].Matched {
			t.Fatalf("session targets = %#v, want only idle matched", outcome.Session.Targets)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		_, err = (sessionMonitorWaiter{targets: func() monitorpkg.SessionTargets {
			return &fakeSessionTargets{statuses: statuses}
		}}).Wait(ctx, monitorWaitTarget{Spec: dsl.MonitorWait{
			Kind: dsl.MonitorKindSession, Targets: []string{"sess-a", "sess-b"},
			Until: dsl.MonitorUntilAll, States: []string{monitorpkg.TargetStateIdle},
		}})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("session all with unknown error = %v, want deadline", err)
		}
	})

	t.Run("Should never settle on a session outside the run scope", func(t *testing.T) {
		t.Parallel()

		// Invariant: a Loop wait observes only sessions of its own workspace and profile, so a
		// rendered target from another scope can never report state or satisfy the condition.
		stub := &monitorTargetManagerStub{
			reads: map[string]int{},
			infos: map[string]*session.Info{
				"sess-mine": {ID: "sess-mine", WorkspaceID: "ws-1", ProfileID: "p",
					State: session.StateActive},
				"sess-foreign": {ID: "sess-foreign", WorkspaceID: "ws-2", ProfileID: "p",
					State: session.StateActive},
			},
		}
		targets := monitorSessionTargets{sessions: func() any { return stub }}
		waiter := sessionMonitorWaiter{targets: func() monitorpkg.SessionTargets { return targets }}

		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err := waiter.Wait(ctx, monitorWaitTarget{
			WorkspaceID: "ws-1", ProfileID: "p", RunID: "run-1",
			Spec: dsl.MonitorWait{
				Kind: dsl.MonitorKindSession, Targets: []string{"sess-foreign"},
				Until: dsl.MonitorUntilAny, States: []string{monitorpkg.TargetStateIdle},
			},
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("foreign-only target error = %v, want the wait to keep observing", err)
		}

		outcome, err := waiter.Wait(t.Context(), monitorWaitTarget{
			WorkspaceID: "ws-1", ProfileID: "p", RunID: "run-1",
			Spec: dsl.MonitorWait{
				Kind: dsl.MonitorKindSession, Targets: []string{"sess-mine", "sess-foreign"},
				Until: dsl.MonitorUntilAny, States: []string{monitorpkg.TargetStateIdle},
			},
		})
		if err != nil || outcome.Status != monitorWaitStatusSettled || outcome.Session == nil {
			t.Fatalf("in-scope target outcome = %#v, %v", outcome, err)
		}
		var foreign *monitorSessionTarget
		for index := range outcome.Session.Targets {
			if outcome.Session.Targets[index].SessionID == "sess-foreign" {
				foreign = &outcome.Session.Targets[index]
			}
		}
		if foreign == nil || foreign.State != monitorpkg.TargetStateUnknown || foreign.Matched {
			t.Fatalf("foreign target report = %#v, want unknown and unmatched", foreign)
		}
	})

	t.Run("Should not spin on a closed change signal", func(t *testing.T) {
		t.Parallel()
		targets := &fakeClosedChangeTargets{}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err := (sessionMonitorWaiter{targets: func() monitorpkg.SessionTargets {
			return targets
		}}).Wait(ctx, monitorWaitTarget{Spec: dsl.MonitorWait{
			Kind: dsl.MonitorKindSession, Targets: []string{"sess-a"},
			Until: dsl.MonitorUntilAll, States: []string{monitorpkg.TargetStateIdle},
		}})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("closed signal error = %v, want deadline", err)
		}
		if reads := targets.reads.Load(); reads > 4 {
			t.Fatalf("closed change signal drove %d reads, want the sweep to bound them", reads)
		}
	})

	t.Run("Should classify pull request settle predicates", func(t *testing.T) {
		t.Parallel()
		payload := &contract.SessionPullRequestPayload{
			Checks: contract.SessionPullRequestChecksPayload{
				State: session.ChecksPassing, Passed: 1, Pending: 0,
			},
			ReviewDecision: session.ReviewApproved,
			Mergeable:      session.MergeableYes,
			ReadyToMerge:   true,
			State:          session.PullRequestOpen,
		}
		if !monitorPullRequestSettled(dsl.MonitorPRChecksSettled, payload) ||
			!monitorPullRequestSettled(dsl.MonitorPRReviewSettled, payload) ||
			!monitorPullRequestSettled(dsl.MonitorPRReadyToMerge, payload) {
			t.Fatalf("green payload did not settle checks/review/ready")
		}
		pending := *payload
		pending.Checks.Pending = 1
		if monitorPullRequestSettled(dsl.MonitorPRChecksSettled, &pending) {
			t.Fatal("pending checks settled checks_settled")
		}
		unknown := *payload
		unknown.Checks.State = session.ChecksUnknown
		if monitorPullRequestSettled(dsl.MonitorPRChecksSettled, &unknown) {
			t.Fatal("unknown checks settled checks_settled")
		}
		required := *payload
		required.ReviewDecision = session.ReviewRequired
		if monitorPullRequestSettled(dsl.MonitorPRReviewSettled, &required) {
			t.Fatal("review_required settled review_settled")
		}
		merged := *payload
		merged.State = session.PullRequestMerged
		if !monitorPullRequestSettled(dsl.MonitorPRMerged, &merged) ||
			!monitorPullRequestSettled(dsl.MonitorPRClosed, &merged) {
			t.Fatal("merged state did not settle merged/closed")
		}
		closed := *payload
		closed.State = session.PullRequestClosed
		closed.ReadyToMerge = false
		if !monitorPullRequestSettled(dsl.MonitorPRClosed, &closed) ||
			monitorPullRequestSettled(dsl.MonitorPRMerged, &closed) {
			t.Fatal("closed state settled the wrong predicates")
		}
		if monitorPullRequestSettled(dsl.MonitorPRReadyToMerge, &closed) {
			t.Fatal("closed payload settled ready_to_merge")
		}
	})

	t.Run("Should settle a pull request and fail closed on a persistent outage", func(t *testing.T) {
		t.Parallel()
		number := 42
		state := "open"
		draft := false
		entry := worktree.PullRequestEntry{
			LookupState: "ok",
			Facts: &worktree.ForgeStatus{
				Provider: "github", PRNumber: &number, PRState: &state,
				PRURL: "https://example.test/pull/42", Draft: &draft,
				Checks:         &worktree.ForgeChecks{State: "passing", Passed: 1},
				ReviewDecision: "approved", Mergeable: "mergeable", HeadSHA: "abc123",
			},
		}
		outcome, err := (pullRequestMonitorWaiter{
			reader: func() monitorPullRequestReader {
				return &fakeMonitorPullRequestReader{entry: entry}
			},
		}).Wait(t.Context(), monitorWaitTarget{Spec: dsl.MonitorWait{
			Kind: dsl.MonitorKindPullRequest, Branch: "feature/ci", Until: dsl.MonitorPRChecksSettled,
		}})
		if err != nil || outcome.Status != monitorWaitStatusSettled ||
			outcome.Reason != dsl.MonitorPRChecksSettled || outcome.PullRequest == nil ||
			outcome.PullRequest.Number != 42 || outcome.PullRequest.Checks.State != session.ChecksPassing ||
			!outcome.PullRequest.ReadyToMerge {
			t.Fatalf("pull request outcome = %#v, %v", outcome, err)
		}

		base := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
		calls := 0
		outcome, err = (pullRequestMonitorWaiter{
			reader: func() monitorPullRequestReader {
				return &fakeMonitorPullRequestReader{err: errors.New("forge down")}
			},
			poll: time.Millisecond,
			now: func() time.Time {
				calls++
				return base.Add(time.Duration(calls) * 20 * time.Minute)
			},
		}).Wait(t.Context(), monitorWaitTarget{Spec: dsl.MonitorWait{
			Kind: dsl.MonitorKindPullRequest, Branch: "feature/ci", Until: dsl.MonitorPRChecksSettled,
		}})
		if err != nil || outcome.Status != monitorWaitStatusFailed ||
			outcome.Reason != monitorWaitReasonForgeUnavailable {
			t.Fatalf("outage outcome = %#v, %v", outcome, err)
		}
	})

	// Invariant: a pull request wait settles only on the result of the current commit.
	t.Run("Should settle a pull request only on the current commit", func(t *testing.T) {
		t.Parallel()
		const oldHead, newHead = "aaaaaaaa11", "bbbbbbbb22"
		started := time.Date(2026, time.December, 9, 12, 0, 0, 0, time.UTC)
		observe := func(
			after time.Duration, head string, checks worktree.ForgeChecks,
		) worktree.PullRequestEntry {
			number, state, draft, fetchedAt := 42, "open", false, started.Add(after)
			return worktree.PullRequestEntry{
				LookupState: "ok",
				Facts: &worktree.ForgeStatus{
					Provider: "github", PRNumber: &number, PRState: &state,
					PRURL: "https://example.test/pull/42", Draft: &draft, Checks: &checks,
					ReviewDecision: "none", Mergeable: "mergeable", HeadSHA: head, FetchedAt: &fetchedAt,
				},
			}
		}
		passing := worktree.ForgeChecks{State: "passing", Passed: 1}
		pending := worktree.ForgeChecks{State: "pending", Pending: 1}
		none := worktree.ForgeChecks{State: "none"}
		// Each case must settle on its last observation and on none before it.
		tests := []struct {
			name         string
			until        string
			head         string
			observations []worktree.PullRequestEntry
		}{
			{
				name: "Should ignore a result from before the wait", until: dsl.MonitorPRChecksSettled,
				observations: []worktree.PullRequestEntry{
					observe(-time.Second, oldHead, passing), observe(time.Minute, newHead, passing),
				},
			},
			{
				name: "Should wait for the checks of a new commit", until: dsl.MonitorPRChecksSettled,
				observations: []worktree.PullRequestEntry{
					observe(0, newHead, none), observe(time.Minute, newHead, pending),
					observe(2*time.Minute, newHead, passing),
				},
			},
			{
				name: "Should accept a commit that stays without checks", until: dsl.MonitorPRChecksSettled,
				observations: []worktree.PullRequestEntry{
					observe(0, newHead, none), observe(time.Minute, newHead, none),
					observe(2*time.Minute, newHead, none),
				},
			},
			{
				name: "Should count the time without checks for each commit", until: dsl.MonitorPRChecksSettled,
				observations: []worktree.PullRequestEntry{
					observe(0, oldHead, none), observe(time.Minute, newHead, none),
					observe(2*time.Minute, newHead, none), observe(3*time.Minute, newHead, none),
				},
			},
			{
				name: "Should not merge a new commit before its checks exist", until: dsl.MonitorPRReadyToMerge,
				observations: []worktree.PullRequestEntry{
					observe(0, newHead, none), observe(2*time.Minute, newHead, none),
				},
			},
			{
				name: "Should wait until the forge reports the declared commit", until: dsl.MonitorPRChecksSettled,
				head: "BBBBBBB",
				observations: []worktree.PullRequestEntry{
					observe(0, oldHead, passing), observe(time.Minute, newHead, passing),
				},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				reader := &fakeMonitorPullRequestReader{sequence: tt.observations}
				outcome, err := (pullRequestMonitorWaiter{
					reader: func() monitorPullRequestReader { return reader },
					poll:   time.Millisecond,
				}).Wait(ctx, monitorWaitTarget{CreatedAt: started, Spec: dsl.MonitorWait{
					Kind: dsl.MonitorKindPullRequest, Branch: "feature/ci", Until: tt.until, Head: tt.head,
				}})
				if err != nil || outcome.Status != monitorWaitStatusSettled || outcome.PullRequest == nil ||
					outcome.PullRequest.HeadSHA != newHead {
					t.Fatalf("outcome = %#v, %v, want settled on %s", outcome, err, newHead)
				}
				if reader.reads != len(tt.observations) {
					t.Fatalf("settled after %d observations, want %d", reader.reads, len(tt.observations))
				}
				if !reader.since.Equal(started) {
					t.Fatalf("read since = %s, want the start of the wait %s", reader.since, started)
				}
			})
		}
	})
}

type fakeMonitorWaitStore struct {
	mu       sync.Mutex
	parked   []looppkg.ParkedMonitorWait
	resumes  chan looppkg.WaitResumeMutation
	attempts chan struct{}
	conflict bool
}

func newFakeMonitorWaitStore(parked ...looppkg.ParkedMonitorWait) *fakeMonitorWaitStore {
	return &fakeMonitorWaitStore{
		parked: parked, resumes: make(chan looppkg.WaitResumeMutation, 16),
		attempts: make(chan struct{}, 16),
	}
}

func (s *fakeMonitorWaitStore) ListParkedMonitorWaits(
	context.Context,
) ([]looppkg.ParkedMonitorWait, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]looppkg.ParkedMonitorWait(nil), s.parked...), nil
}

func (s *fakeMonitorWaitStore) ResumeWait(
	_ context.Context,
	mutation looppkg.WaitResumeMutation,
) (looppkg.WaitResumeResult, error) {
	select {
	case s.attempts <- struct{}{}:
	default:
	}
	if s.conflict {
		return looppkg.WaitResumeResult{}, fmt.Errorf("%w: already resolved", looppkg.ErrTransitionConflict)
	}
	s.resumes <- mutation
	return looppkg.WaitResumeResult{Won: true}, nil
}

func (s *fakeMonitorWaitStore) setParked(parked ...looppkg.ParkedMonitorWait) {
	s.mu.Lock()
	s.parked = parked
	s.mu.Unlock()
}

func (s *fakeMonitorWaitStore) awaitResume(t *testing.T) looppkg.WaitResumeMutation {
	t.Helper()
	select {
	case mutation := <-s.resumes:
		return mutation
	case <-time.After(2 * time.Second):
		t.Fatal("monitor wait was never resumed")
		return looppkg.WaitResumeMutation{}
	}
}

func (s *fakeMonitorWaitStore) awaitAttempt(t *testing.T) {
	t.Helper()
	select {
	case <-s.attempts:
	case <-time.After(2 * time.Second):
		t.Fatal("monitor wait resume was never attempted")
	}
}

func (s *fakeMonitorWaitStore) assertNoExtraResume(t *testing.T) {
	t.Helper()
	select {
	case mutation := <-s.resumes:
		t.Fatalf("unexpected duplicate resume = %#v", mutation)
	case <-time.After(100 * time.Millisecond):
	}
}

type fakeMonitorWaiter struct {
	outcome monitorWaitOutcome
	err     error
	wait    func(context.Context) (monitorWaitOutcome, error)
	target  func(monitorWaitTarget)
}

func (w fakeMonitorWaiter) Wait(ctx context.Context, target monitorWaitTarget) (monitorWaitOutcome, error) {
	if w.target != nil {
		w.target(target)
	}
	if w.wait != nil {
		return w.wait(ctx)
	}
	return w.outcome, w.err
}

func newFakeMonitorWaitRunner(
	t *testing.T,
	store monitorWaitStore,
	waiters map[string]MonitorWaiter,
	caps ...MonitorWaitCaps,
) *monitorWaitRunner {
	t.Helper()
	selected := defaultMonitorWaitCaps()
	if len(caps) > 0 {
		selected = caps[0]
	}
	runner, err := newMonitorWaitRunner(store, waiters, nil, selected, time.Now, nil)
	if err != nil {
		t.Fatalf("newMonitorWaitRunner() error = %v", err)
	}
	return runner
}

type fakeTerminalManager struct {
	terminalpkg.Manager
	handle terminalpkg.Handle
	err    error
}

func (m *fakeTerminalManager) Handle(
	context.Context,
	string,
	string,
	terminalpkg.ID,
) (terminalpkg.Handle, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.handle, nil
}

type fakeTerminalHandle struct {
	terminalpkg.Handle
	result    *terminalpkg.WaitResult
	err       error
	condition terminalpkg.WaitCondition
}

func (h *fakeTerminalHandle) Wait(
	_ context.Context,
	condition terminalpkg.WaitCondition,
) (*terminalpkg.WaitResult, error) {
	h.condition = condition
	return h.result, h.err
}

type fakeSessionTargets struct {
	statuses []monitorpkg.TargetStatus
}

func (s *fakeSessionTargets) ReadTargets(
	context.Context,
	monitorpkg.Spec,
) []monitorpkg.TargetStatus {
	return s.statuses
}

func (s *fakeSessionTargets) TargetChanges(
	context.Context,
	monitorpkg.Spec,
) (<-chan struct{}, func(), error) {
	return nil, func() {}, nil
}

// fakeClosedChangeTargets reports a catalog subscription that closed, which leaves a
// previously received channel ready forever.
type fakeClosedChangeTargets struct {
	reads atomic.Int64
}

func (s *fakeClosedChangeTargets) ReadTargets(
	context.Context,
	monitorpkg.Spec,
) []monitorpkg.TargetStatus {
	s.reads.Add(1)
	return []monitorpkg.TargetStatus{{SessionID: "sess-a", State: monitorpkg.TargetStateUnknown}}
}

func (s *fakeClosedChangeTargets) TargetChanges(
	context.Context,
	monitorpkg.Spec,
) (<-chan struct{}, func(), error) {
	closed := make(chan struct{})
	close(closed)
	return closed, func() {}, nil
}

// fakeMonitorPullRequestReader reports its sequence in order and then repeats the last entry.
type fakeMonitorPullRequestReader struct {
	entry    worktree.PullRequestEntry
	sequence []worktree.PullRequestEntry
	err      error
	reads    int
	since    time.Time
}

func (r *fakeMonitorPullRequestReader) Branch(context.Context, string, string) (string, error) {
	return "feature/ci", nil
}

func (r *fakeMonitorPullRequestReader) Read(
	_ context.Context,
	_, _, _ string,
	since time.Time,
) (worktree.PullRequestEntry, error) {
	r.since = since
	r.reads++
	if len(r.sequence) == 0 {
		return r.entry, r.err
	}
	return r.sequence[min(r.reads, len(r.sequence))-1], r.err
}
