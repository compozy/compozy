package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
)

func TestLoopWatchEventsObserverShouldMatchAndWake(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		subscriber   string
		event        string
		eventProfile string
		want         int
	}{
		{"Should not deliver User events to project subscribers", "ws-1", "", "profile-marketing", 0},
		{"Should not deliver project events to User subscribers", "", "ws-1", "profile-marketing", 0},
		{"Should deliver User events to User subscribers of the same profile", "", "", "profile-marketing", 1},
		{"Should not deliver another profile's User events to User subscribers", "", "", "profile-personal", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixedNow := time.Date(2026, 7, 8, 17, 0, 0, 0, time.UTC)
			watchStore := newRecordingLoopWatchEventsStore()
			subscription := watchEventsParkedSubscriptionForTest("")
			subscription.WorkspaceID = tc.subscriber
			watchStore.setParked([]looppkg.ParkedWatchEventSubscription{subscription})
			observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)
			payload := watchEventsLoopNodeTerminalPayloadForTest(tc.event, "node-target", "failed", fixedNow)
			payload.ProfileID = tc.eventProfile
			if err := observer.OnLoopNodeTerminal(t.Context(), payload); err != nil {
				t.Fatal(err)
			}
			if got := len(watchStore.snapshotWakes()); got != tc.want {
				t.Fatalf("wake calls = %d, want %d", got, tc.want)
			}
		})
	}

	t.Run("Should enqueue one wake and coalesce the second matching doorbell", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 17, 0, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{
			watchEventsParkedSubscriptionForTest(
				`event.loop_run_id == inputs.target_loop_run_id && event.payload.run_status == "failed"`,
			),
		})
		backstop := &recordingWatchEventsBackstop{}
		observer := newLoopWatchEventsObserverForTest(t, watchStore, backstop, fixedNow)

		payload := watchEventsLoopNodeTerminalPayloadForTest("ws-1", "node-target", "failed", fixedNow)
		if err := observer.OnLoopNodeTerminal(t.Context(), payload); err != nil {
			t.Fatalf("OnLoopNodeTerminal(first) error = %v", err)
		}
		if err := observer.OnLoopNodeTerminal(t.Context(), payload); err != nil {
			t.Fatalf("OnLoopNodeTerminal(second) error = %v", err)
		}

		wakes := watchStore.snapshotWakes()
		if got, want := len(wakes), 2; got != want {
			t.Fatalf("wake calls = %d, want %d", got, want)
		}
		if got, want := wakes[0].idempotencyKey, "loop.coordinator.watch_events.loop-run-1.watch_loops"; got != want {
			t.Fatalf("wake key = %q, want %q", got, want)
		}
		if got, want := backstop.callCount(), 1; got != want {
			t.Fatalf("backstop calls = %d, want %d", got, want)
		}
		if got, want := countWatchEventSummaries(
			watchStore.snapshotSummaries(),
			loopWatchEventsWakeEnqueuedEvent,
		), 2; got != want {
			t.Fatalf("wake_enqueued summaries = %d, want %d", got, want)
		}
		for _, summary := range watchStore.snapshotSummaries() {
			if got, want := summary.ProfileID, "profile-marketing"; got != want {
				t.Fatalf("summary profile = %q, want %q", got, want)
			}
		}
	})

	t.Run("Should resume an event wait without enqueueing a parallel wake", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 17, 5, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		subscription := watchEventsParkedSubscriptionForTest("")
		subscription.NodeID = "wait_for_event"
		subscription.Cursors[looppkg.WatchEventsLoopStream] = 41
		subscription.Wait = &looppkg.ParkedNodeWaitEvent{ItemIndex: 2, AdmissionAttempts: 4}
		watchStore.setWaits([]looppkg.ParkedWatchEventSubscription{subscription})
		watchStore.setWaitResumeResult(looppkg.WaitResumeResult{
			Won: true,
			Coordinator: &execution.Execution{
				ID: "coordinator-after-wait",
			},
		})
		backstop := &recordingWatchEventsBackstop{}
		observer := newLoopWatchEventsObserverForTest(t, watchStore, backstop, fixedNow)
		event := looppkg.WatchEvent{
			Kind: string(hookspkg.HookLoopNodeTerminal), Seq: 42,
			Stream: looppkg.WatchEventsLoopStream, At: fixedNow.Format(time.RFC3339Nano),
			WorkspaceID: "ws-1", LoopRunID: "loop-run-source",
			Payload: map[string]any{"run_status": "failed"},
		}
		watchStore.appendLedger(event)

		if err := observer.matchAndWake(t.Context(), event); err != nil {
			t.Fatalf("matchAndWake(event wait) error = %v", err)
		}
		resumes := watchStore.snapshotWaitResumes()
		if len(resumes) != 1 {
			t.Fatalf("wait resume calls = %d, want 1", len(resumes))
		}
		resume := resumes[0]
		wantClaimedBy := looppkg.WatchEventsLoopStream + ":42"
		if resume.RunID != "loop-run-1" || resume.NodeID != "wait_for_event" || resume.ItemIndex != 2 ||
			resume.ClaimedByKind != "event" || resume.ClaimedByID != wantClaimedBy ||
			resume.AdmissionAttempts != 4 {
			t.Fatalf("wait resume mutation = %#v, want durable event provenance", resume)
		}
		if len(watchStore.snapshotWakes()) != 0 || backstop.callCount() != 1 {
			t.Fatalf("event wait side effects = %d wakes/%d backstops, want 0/1",
				len(watchStore.snapshotWakes()), backstop.callCount())
		}
		if err := observer.matchAndWake(t.Context(), event); err != nil {
			t.Fatalf("matchAndWake(after claim refresh) error = %v", err)
		}
		if len(watchStore.snapshotWaitResumes()) != 1 {
			t.Fatalf("wait resume calls after refresh = %d, want unchanged 1", len(watchStore.snapshotWaitResumes()))
		}
	})

	t.Run("Should ignore an event at the wait ahead cursor", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 17, 10, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		subscription := watchEventsParkedSubscriptionForTest("")
		subscription.Wait = &looppkg.ParkedNodeWaitEvent{ItemIndex: 0, AdmissionAttempts: 3}
		subscription.Cursors[looppkg.WatchEventsLoopStream] = 42
		watchStore.setWaits([]looppkg.ParkedWatchEventSubscription{subscription})
		observer := newLoopWatchEventsObserverForTest(
			t,
			watchStore,
			&recordingWatchEventsBackstop{},
			fixedNow,
		)

		if err := observer.matchAndWake(t.Context(), looppkg.WatchEvent{
			Kind: string(hookspkg.HookLoopNodeTerminal), Seq: 42,
			Stream: looppkg.WatchEventsLoopStream, WorkspaceID: "ws-1", LoopRunID: "loop-run-source",
		}); err != nil {
			t.Fatalf("matchAndWake(cursor-fenced event) error = %v", err)
		}
		if len(watchStore.snapshotWaitResumes()) != 0 {
			t.Fatalf("wait resume calls = %d, want cursor-fenced event ignored", len(watchStore.snapshotWaitResumes()))
		}
	})

	t.Run("Should let the ledger decide when a live event matches a wait only by its kind", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 17, 15, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setWaits([]looppkg.ParkedWatchEventSubscription{
			watchEventsParkedWaitForTest(
				"loop-run-1", `event.loop_run_id == nodes.start_child.output.loop_run_id`,
			),
		})
		observer := newLoopWatchEventsObserverForTest(
			t, watchStore, &recordingWatchEventsBackstop{}, fixedNow,
		)

		if err := observer.OnLoopNodeTerminal(
			t.Context(), watchEventsLoopNodeTerminalPayloadForTest("ws-1", "node-target", "failed", fixedNow),
		); err != nil {
			t.Fatalf("OnLoopNodeTerminal(foreign event) error = %v", err)
		}
		if resumes := watchStore.snapshotWaitResumes(); len(resumes) != 0 {
			t.Fatalf("wait resumes = %#v, want none because the ledger has no matching event", resumes)
		}
	})
}

func TestLoopWatchEventsObserverShouldRecoverParkedEventWaits(t *testing.T) {
	t.Parallel()

	fixedNow := time.Date(2026, 7, 8, 17, 20, 0, 0, time.UTC)

	t.Run("Should resume a wait whose event came before the live index knew it", func(t *testing.T) {
		t.Parallel()

		watchStore := newRecordingLoopWatchEventsStore()
		backstop := &recordingWatchEventsBackstop{}
		observer := newLoopWatchEventsObserverForTest(t, watchStore, backstop, fixedNow)
		watchStore.setWaits([]looppkg.ParkedWatchEventSubscription{watchEventsParkedWaitForTest("loop-run-1", "")})
		watchStore.setWaitResumeResult(looppkg.WaitResumeResult{Won: true})
		watchStore.appendLedger(watchEventsLedgerEventForTest(hookspkg.HookLoopNodeTerminal, 43))

		if err := observer.RecoverParkedEventWaits(t.Context()); err != nil {
			t.Fatalf("RecoverParkedEventWaits() error = %v", err)
		}
		resumes := watchStore.snapshotWaitResumes()
		if len(resumes) != 1 || resumes[0].RunID != "loop-run-1" ||
			resumes[0].ClaimedByID != looppkg.WatchEventsLoopStream+":43" {
			t.Fatalf("wait resumes = %#v, want the missed event 43", resumes)
		}
		if got := backstop.callCount(); got != 1 {
			t.Fatalf("coordinator starts = %d, want 1", got)
		}
	})

	t.Run("Should resume the next wait after one wait fails", func(t *testing.T) {
		t.Parallel()

		brokenErr := errors.New("stored wait is not readable")
		matchErr := errors.New("definition is not available")
		broken := looppkg.ParkedWatchEventSubscription{
			WorkspaceID: "ws-1", LoopRunID: "loop-run-broken", NodeID: "wait_for_event", Broken: brokenErr,
		}
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setWaits([]looppkg.ParkedWatchEventSubscription{
			broken,
			watchEventsParkedWaitForTest("loop-run-failing", ""),
			watchEventsParkedWaitForTest("loop-run-healthy", ""),
		})
		watchStore.setWaitMatchError("loop-run-failing", matchErr)
		watchStore.setWaitResumeResult(looppkg.WaitResumeResult{Won: true})
		watchStore.appendLedger(watchEventsLedgerEventForTest(hookspkg.HookLoopNodeTerminal, 43))
		observer := newLoopWatchEventsObserverForTest(
			t, watchStore, &recordingWatchEventsBackstop{}, fixedNow,
		)

		err := observer.RecoverParkedEventWaits(t.Context())
		if !errors.Is(err, brokenErr) || !errors.Is(err, matchErr) {
			t.Fatalf("RecoverParkedEventWaits() error = %v, want both wait failures", err)
		}
		resumes := watchStore.snapshotWaitResumes()
		if len(resumes) != 1 || resumes[0].RunID != "loop-run-healthy" {
			t.Fatalf("wait resumes = %#v, want only the healthy run", resumes)
		}
	})

	t.Run("Should reach every wait page by page and continue each read after its last position", func(t *testing.T) {
		t.Parallel()

		watchStore := newRecordingLoopWatchEventsStore()
		waits := make([]looppkg.ParkedWatchEventSubscription, 0, loopEventWaitScanPageSize+1)
		for idx := range loopEventWaitScanPageSize + 1 {
			waits = append(waits, watchEventsParkedWaitForTest(fmt.Sprintf("loop-run-%04d", idx), ""))
		}
		watchStore.setWaits(waits)
		watchStore.appendLedger(watchEventsLedgerEventForTest(hookspkg.HookLoopTerminal, 50))
		observer := newLoopWatchEventsObserverForTest(
			t, watchStore, &recordingWatchEventsBackstop{}, fixedNow,
		)

		for pass := range 3 {
			if err := observer.RecoverParkedEventWaits(t.Context()); err != nil {
				t.Fatalf("RecoverParkedEventWaits(%d) error = %v", pass, err)
			}
		}
		last := fmt.Sprintf("loop-run-%04d", loopEventWaitScanPageSize)
		if got, want := watchStore.snapshotWaitReads(last), []int64{41}; !slices.Equal(got, want) {
			t.Fatalf("read positions of the last wait = %v, want %v", got, want)
		}
		if got, want := watchStore.snapshotWaitReads("loop-run-0000"), []int64{41, 50}; !slices.Equal(got, want) {
			t.Fatalf("read positions of the first wait = %v, want %v", got, want)
		}
	})
}

func TestLoopWatchEventsObserverShouldApplyDoorbellIsolation(t *testing.T) {
	t.Parallel()

	t.Run("Should reject foreign workspace and User payloads for a project subscriber", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 17, 15, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{
			watchEventsParkedSubscriptionForTest(`event.loop_run_id == inputs.target_loop_run_id`),
		})
		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)

		foreign := watchEventsLoopNodeTerminalPayloadForTest("ws-2", "node-target", "failed", fixedNow)
		if err := observer.OnLoopNodeTerminal(t.Context(), foreign); err != nil {
			t.Fatalf("OnLoopNodeTerminal(foreign) error = %v", err)
		}
		user := watchEventsLoopNodeTerminalPayloadForTest("", "node-target", "failed", fixedNow)
		if err := observer.OnLoopNodeTerminal(t.Context(), user); err != nil {
			t.Fatalf("OnLoopNodeTerminal(user) error = %v", err)
		}

		if got := len(watchStore.snapshotWakes()); got != 0 {
			t.Fatalf("wake calls = %d, want none: an empty workspace is the User scope, never a wildcard", got)
		}
	})

	t.Run("Should degrade nodes filters to kind-only doorbell matches", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 17, 30, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{
			watchEventsParkedSubscriptionForTest(`{"candidate": nodes.previous.output.ok}.candidate == true`),
		})
		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)

		payload := watchEventsLoopNodeTerminalPayloadForTest("ws-1", "unrelated-node", "completed", fixedNow)
		if err := observer.OnLoopNodeTerminal(t.Context(), payload); err != nil {
			t.Fatalf("OnLoopNodeTerminal(nodes filter) error = %v", err)
		}
		if got, want := len(watchStore.snapshotWakes()), 1; got != want {
			t.Fatalf("wake calls = %d, want kind-only match", got)
		}
	})
}

func TestLoopWatchEventsObserverShouldNormalizeWakeErrors(t *testing.T) {
	t.Parallel()

	t.Run("Should swallow conflict wake errors", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 17, 45, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{watchEventsParkedSubscriptionForTest("")})
		watchStore.setWakeError(execution.ErrConflict)
		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)

		err := observer.OnLoopNodeTerminal(
			t.Context(),
			watchEventsLoopNodeTerminalPayloadForTest("ws-1", "node-target", "failed", fixedNow),
		)
		if err != nil {
			t.Fatalf("OnLoopNodeTerminal(conflict) error = %v, want nil", err)
		}
		if got := countWatchEventSummaries(watchStore.snapshotSummaries(), loopWatchEventsWakeErrorEvent); got != 0 {
			t.Fatalf("wake_error summaries = %d, want 0", got)
		}
	})

	t.Run("Should surface unexpected wake errors and emit wake_error", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 18, 0, 0, 0, time.UTC)
		errWake := errors.New("forced wake failure")
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{watchEventsParkedSubscriptionForTest("")})
		watchStore.setWakeError(errWake)
		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)

		err := observer.OnLoopNodeTerminal(
			t.Context(),
			watchEventsLoopNodeTerminalPayloadForTest("ws-1", "node-target", "failed", fixedNow),
		)
		if !errors.Is(err, errWake) {
			t.Fatalf("OnLoopNodeTerminal(unexpected) error = %v, want %v", err, errWake)
		}
		if got, want := countWatchEventSummaries(
			watchStore.snapshotSummaries(),
			loopWatchEventsWakeErrorEvent,
		), 1; got != want {
			t.Fatalf("wake_error summaries = %d, want %d", got, want)
		}
	})
}

func TestLoopWatchEventsObserverShouldRefreshIndex(t *testing.T) {
	t.Parallel()

	t.Run("Should hydrate from parked rows and remove entries after terminal refresh", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 18, 15, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)

		payload := watchEventsLoopNodeTerminalPayloadForTest("ws-1", "node-target", "failed", fixedNow)
		if err := observer.OnLoopNodeTerminal(t.Context(), payload); err != nil {
			t.Fatalf("OnLoopNodeTerminal(empty index) error = %v", err)
		}
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{watchEventsParkedSubscriptionForTest("")})
		if err := observer.OnLoopExecutionTerminal(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionCompleted,
			Timestamp:   fixedNow,
			WorkspaceID: "ws-1",
			ExecutionID: "coordinator-exec",
			Kind:        string(execution.KindCoordinator),
			LoopRunID:   "loop-run-1",
			Status:      string(execution.StatusCompleted),
		}); err != nil {
			t.Fatalf("OnLoopExecutionTerminal(park refresh) error = %v", err)
		}
		if err := observer.OnLoopNodeTerminal(t.Context(), payload); err != nil {
			t.Fatalf("OnLoopNodeTerminal(hydrated) error = %v", err)
		}
		if got, want := len(watchStore.snapshotWakes()), 1; got != want {
			t.Fatalf("wake calls after hydrate = %d, want %d", got, want)
		}

		watchStore.setParked(nil)
		if err := observer.OnLoopExecutionTerminal(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionCompleted,
			Timestamp:   fixedNow,
			WorkspaceID: "ws-1",
			ExecutionID: "coordinator-exec-2",
			Kind:        string(execution.KindCoordinator),
			LoopRunID:   "loop-run-1",
			Status:      string(execution.StatusCompleted),
		}); err != nil {
			t.Fatalf("OnLoopExecutionTerminal(unpark refresh) error = %v", err)
		}
		if err := observer.OnLoopNodeTerminal(t.Context(), payload); err != nil {
			t.Fatalf("OnLoopNodeTerminal(removed index) error = %v", err)
		}
		if got, want := len(watchStore.snapshotWakes()), 1; got != want {
			t.Fatalf("wake calls after removal = %d, want unchanged %d", got, want)
		}
		globalCalls, scopedCalls := watchStore.snapshotListCalls()
		if globalCalls != 1 || scopedCalls != 2 {
			t.Fatalf("parked index reads = global %d scoped %d, want global 1 scoped 2", globalCalls, scopedCalls)
		}
	})

	t.Run("Should not refresh the parked index for worker terminals", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 18, 20, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{watchEventsParkedSubscriptionForTest("")})
		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)

		if err := observer.OnLoopExecutionTerminal(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionCompleted,
			Timestamp:   fixedNow,
			WorkspaceID: "ws-1",
			ExecutionID: "worker-exec",
			Kind:        string(execution.KindWorker),
			LoopRunID:   "loop-run-1",
		}); err != nil {
			t.Fatalf("OnLoopExecutionTerminal(worker) error = %v", err)
		}
		globalCalls, scopedCalls := watchStore.snapshotListCalls()
		if globalCalls != 1 || scopedCalls != 0 {
			t.Fatalf(
				"parked index reads = global %d scoped %d, want initial global read only",
				globalCalls,
				scopedCalls,
			)
		}
	})

	t.Run("Should remove a terminal loop from memory without reading the store", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 18, 25, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		watchStore.setParked([]looppkg.ParkedWatchEventSubscription{watchEventsParkedSubscriptionForTest("")})
		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)

		if err := observer.OnLoopTerminal(t.Context(), hookspkg.LoopTerminalPayload{
			Event: hookspkg.HookLoopTerminal, Timestamp: fixedNow,
			WorkspaceID: "ws-1", LoopRunID: "loop-run-1",
		}); err != nil {
			t.Fatalf("OnLoopTerminal() error = %v", err)
		}
		if got := observer.subscriptionsForKind(hookspkg.HookLoopNodeTerminal); len(got) != 0 {
			t.Fatalf("loop node subscriptions = %#v, want terminal loop removed", got)
		}
		globalCalls, scopedCalls := watchStore.snapshotListCalls()
		if globalCalls != 1 || scopedCalls != 0 {
			t.Fatalf(
				"parked index reads = global %d scoped %d, want initial global read only",
				globalCalls,
				scopedCalls,
			)
		}
	})

	t.Run("Should paginate across multiple pages and skip wait entries when wait store is present", func(t *testing.T) {
		t.Parallel()

		fixedNow := time.Date(2026, 7, 8, 18, 28, 0, 0, time.UTC)
		watchStore := newRecordingLoopWatchEventsStore()
		entries := make([]looppkg.ParkedWatchEventSubscription, 0, loopWatchEventsHydratePageSize+6)
		for idx := range loopWatchEventsHydratePageSize + 5 {
			entry := watchEventsParkedSubscriptionForTest("")
			entry.LoopRunID = fmt.Sprintf("loop-run-%04d", idx)
			entry.NodeID = fmt.Sprintf("watch_%04d", idx)
			entries = append(entries, entry)
		}
		waitEntry := watchEventsParkedSubscriptionForTest("")
		waitEntry.LoopRunID = "loop-run-wait"
		waitEntry.NodeID = "wait_node"
		waitEntry.Wait = &looppkg.ParkedNodeWaitEvent{ItemIndex: 0, AdmissionAttempts: 1}
		entries = append(entries, waitEntry)
		watchStore.setParked(entries)
		watchStore.setWaits([]looppkg.ParkedWatchEventSubscription{waitEntry})

		observer := newLoopWatchEventsObserverForTest(t, watchStore, &recordingWatchEventsBackstop{}, fixedNow)
		got := observer.subscriptionsForKind(hookspkg.HookLoopNodeTerminal)
		if want := loopWatchEventsHydratePageSize + 6; len(got) != want {
			t.Fatalf("indexed subscriptions = %d, want %d without double-indexing wait entry", len(got), want)
		}
		globalCalls, scopedCalls := watchStore.snapshotListCalls()
		if globalCalls != 2 || scopedCalls != 0 {
			t.Fatalf("parked index reads = global %d scoped %d, want global 2 scoped 0", globalCalls, scopedCalls)
		}
	})
}

func TestLoopWatchEventsObserverShouldWakeForTypedWatchEvents(t *testing.T) {
	t.Parallel()

	fixedNow := time.Date(2026, 7, 8, 18, 30, 0, 0, time.UTC)
	cases := []struct {
		name     string
		kind     hookspkg.HookEvent
		stream   string
		filter   string
		dispatch func(context.Context, *loopWatchEventsObserver) error
	}{
		{
			name:   "Should wake from a completed loop execution payload",
			kind:   hookspkg.HookLoopExecutionCompleted,
			stream: looppkg.WatchEventsLoopStream,
			filter: `event.payload.execution_id == "exec-done" && event.loop_run_id == "loop-run-source"`,
			dispatch: func(ctx context.Context, observer *loopWatchEventsObserver) error {
				return observer.OnLoopExecutionTerminal(ctx, hookspkg.LoopExecutionTerminalPayload{
					Event:       hookspkg.HookLoopExecutionCompleted,
					Timestamp:   fixedNow,
					WorkspaceID: "ws-1",
					ExecutionID: "exec-done",
					LoopRunID:   "loop-run-source",
					LoopName:    "delivery",
					NodeID:      "node-1",
					Kind:        string(execution.KindWorker),
					Status:      string(execution.StatusCompleted),
					SessionID:   "session-1",
				})
			},
		},
		{
			name:   "Should wake from a failed loop execution payload",
			kind:   hookspkg.HookLoopExecutionFailed,
			stream: looppkg.WatchEventsLoopStream,
			filter: `event.payload.error == "boom" && event.loop_run_id == "loop-run-source"`,
			dispatch: func(ctx context.Context, observer *loopWatchEventsObserver) error {
				return observer.OnLoopExecutionTerminal(ctx, hookspkg.LoopExecutionTerminalPayload{
					Event:       hookspkg.HookLoopExecutionFailed,
					Timestamp:   fixedNow,
					WorkspaceID: "ws-1",
					ExecutionID: "exec-failed",
					LoopRunID:   "loop-run-source",
					LoopName:    "delivery",
					NodeID:      "node-1",
					Kind:        string(execution.KindWorker),
					Status:      string(execution.StatusFailed),
					SessionID:   "session-1",
					Error:       "boom",
				})
			},
		},
		{
			name:   "Should wake from a loop terminal payload",
			kind:   hookspkg.HookLoopTerminal,
			stream: looppkg.WatchEventsLoopStream,
			filter: `event.payload.details.done == true && event.loop_name == "delivery"`,
			dispatch: func(ctx context.Context, observer *loopWatchEventsObserver) error {
				return observer.OnLoopTerminal(ctx, hookspkg.LoopTerminalPayload{
					Event: hookspkg.HookLoopTerminal, Timestamp: fixedNow,
					LoopContext: watchEventsLoopContextForTest("terminal"),
					Status:      "done",
					Cause:       "completed",
					ReasonCode:  "ok",
					Details:     json.RawMessage(`{"done":true}`),
				})
			},
		},
		{
			name:   "Should wake from a failed loop node terminal payload",
			kind:   hookspkg.HookLoopNodeTerminal,
			stream: looppkg.WatchEventsLoopStream,
			filter: `event.payload.node_id == "node-1" && event.payload.error == "boom"`,
			dispatch: func(ctx context.Context, observer *loopWatchEventsObserver) error {
				return observer.OnLoopNodeTerminal(ctx, hookspkg.LoopNodeTerminalPayload{
					Event: hookspkg.HookLoopNodeTerminal, Timestamp: fixedNow,
					LoopContext: watchEventsLoopContextForTest("node-1"),
					RunStatus:   string(execution.StatusFailed),
					Error:       "boom",
					Details:     json.RawMessage(`{"attempt":"first"}`),
				})
			},
		},
		{
			name:   "Should wake from an automation run completion payload",
			kind:   hookspkg.HookAutomationRunCompleted,
			stream: looppkg.WatchEventsAutomationStream,
			filter: `event.run_id == "run-auto" && event.payload.job_id == "job-auto"`,
			dispatch: func(ctx context.Context, observer *loopWatchEventsObserver) error {
				return observer.OnAutomationRunCompleted(ctx, hookspkg.AutomationRunCompletedPayload{
					RunID:       "run-auto",
					JobID:       "job-auto",
					AgentName:   "researcher",
					WorkspaceID: "ws-1",
					SessionID:   "sess-auto",
					Attempt:     1,
					DurationMS:  42,
				})
			},
		},
		{
			name:   "Should wake from an automation run failure payload",
			kind:   hookspkg.HookAutomationRunFailed,
			stream: looppkg.WatchEventsAutomationStream,
			filter: `event.run_id == "run-auto-fail" && event.payload.error == "boom"`,
			dispatch: func(ctx context.Context, observer *loopWatchEventsObserver) error {
				return observer.OnAutomationRunFailed(ctx, hookspkg.AutomationRunFailedPayload{
					RunID:       "run-auto-fail",
					JobID:       "job-auto",
					AgentName:   "researcher",
					WorkspaceID: "ws-1",
					SessionID:   "sess-auto",
					Attempt:     1,
					Error:       "boom",
				})
			},
		},
		{
			name:   "Should wake from a content-excluded event post-record payload",
			kind:   hookspkg.HookEventPostRecord,
			stream: looppkg.WatchEventsSessionStreamForSession("sess-hot"),
			filter: `event.session_id == "sess-hot" && event.payload.record_type == "agent_message"`,
			dispatch: func(ctx context.Context, observer *loopWatchEventsObserver) error {
				return observer.OnEventPostRecord(ctx, hookspkg.EventPostRecordPayload{
					Event:       hookspkg.HookEventPostRecord,
					Timestamp:   fixedNow,
					SessionID:   "sess-hot",
					AgentName:   "coder",
					WorkspaceID: "ws-1",
					TurnID:      "turn-1",
					RecordType:  "agent_message",
					Sequence:    42,
					Content:     json.RawMessage(`{"secret":"do not leak"}`),
				})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			watchStore := newRecordingLoopWatchEventsStore()
			watchStore.setParked([]looppkg.ParkedWatchEventSubscription{
				watchEventsParkedSubscriptionForKindForTest(tc.kind, tc.stream, tc.filter),
			})
			observer := newLoopWatchEventsObserverForTest(
				t,
				watchStore,
				&recordingWatchEventsBackstop{},
				fixedNow,
			)

			if err := tc.dispatch(t.Context(), observer); err != nil {
				t.Fatalf("dispatch typed watch event error = %v", err)
			}

			if got, want := len(watchStore.snapshotWakes()), 1; got != want {
				t.Fatalf("wake calls = %d, want %d", got, want)
			}
			if got, want := countWatchEventSummaries(
				watchStore.snapshotSummaries(),
				loopWatchEventsMatchedEvent,
			), 1; got != want {
				t.Fatalf("matched summaries = %d, want %d", got, want)
			}
		})
	}
}

func TestHooksNotifierWatchEventsObserversShouldFailOpen(t *testing.T) {
	t.Parallel()

	t.Run("Should continue later loop execution terminal observers after an earlier panic", func(t *testing.T) {
		t.Parallel()

		notifier := newHooksNotifier(discardLogger(), time.Now)
		notifier.setRuntime(&fakeHookRuntime{}, nil)
		notifier.AddLoopExecutionTerminalObserver(panickingLoopExecutionTerminalObserver{})
		recorder := &recordingLoopExecutionTerminalObserver{}
		notifier.AddLoopExecutionTerminalObserver(recorder)

		if _, err := notifier.DispatchLoopExecutionCompleted(t.Context(), hookspkg.LoopExecutionTerminalPayload{
			Event:       hookspkg.HookLoopExecutionCompleted,
			Timestamp:   time.Now().UTC(),
			WorkspaceID: "ws-1",
			ExecutionID: "exec-1",
			LoopRunID:   "loop-run-1",
			Kind:        string(execution.KindWorker),
			Status:      string(execution.StatusCompleted),
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionCompleted() error = %v", err)
		}
		if !recorder.called {
			t.Fatal("later loop execution terminal observer did not run after earlier observer panic")
		}
	})

	t.Run("Should continue later loop node terminal observers after an earlier panic", func(t *testing.T) {
		t.Parallel()

		notifier := newHooksNotifier(discardLogger(), time.Now)
		notifier.setRuntime(&fakeHookRuntime{}, nil)
		notifier.AddLoopNodeTerminalObserver(panickingLoopNodeTerminalObserver{})
		recorder := &recordingLoopNodeTerminalObserver{}
		notifier.AddLoopNodeTerminalObserver(recorder)

		if _, err := notifier.DispatchLoopNodeTerminal(t.Context(), hookspkg.LoopNodeTerminalPayload{
			Event:       hookspkg.HookLoopNodeTerminal,
			Timestamp:   time.Now().UTC(),
			LoopContext: watchEventsLoopContextForTest("node-1"),
			RunStatus:   string(execution.StatusFailed),
		}); err != nil {
			t.Fatalf("DispatchLoopNodeTerminal() error = %v", err)
		}
		if !recorder.called {
			t.Fatal("later loop node terminal observer did not run after earlier observer panic")
		}
	})

	t.Run("Should notify automation watch observers from typed dispatch", func(t *testing.T) {
		t.Parallel()

		notifier := newHooksNotifier(discardLogger(), time.Now)
		notifier.setRuntime(&fakeHookRuntime{}, nil)
		automationRecorder := &recordingAutomationRunWatchObserver{}

		notifier.AddAutomationRunWatchObserver(automationRecorder)

		if _, err := notifier.DispatchAutomationRunCompleted(t.Context(), hookspkg.AutomationRunCompletedPayload{
			RunID:       "run-auto",
			WorkspaceID: "ws-1",
		}); err != nil {
			t.Fatalf("DispatchAutomationRunCompleted() error = %v", err)
		}

		if !automationRecorder.completed {
			t.Fatal("automation run observer was not called")
		}
	})
}

func newLoopWatchEventsObserverForTest(
	t *testing.T,
	watchStore *recordingLoopWatchEventsStore,
	backstop *recordingWatchEventsBackstop,
	now time.Time,
) *loopWatchEventsObserver {
	t.Helper()
	observer, err := newLoopWatchEventsObserver(
		watchStore, watchStore, backstop, func() time.Time { return now },
	)
	if err != nil {
		t.Fatalf("newLoopWatchEventsObserver() error = %v", err)
	}
	if err := observer.Hydrate(t.Context()); err != nil {
		t.Fatalf("Hydrate() error = %v", err)
	}
	return observer
}

func watchEventsParkedSubscriptionForTest(filter string) looppkg.ParkedWatchEventSubscription {
	return watchEventsParkedSubscriptionForKindForTest(
		hookspkg.HookLoopNodeTerminal,
		looppkg.WatchEventsLoopStream,
		filter,
	)
}

// watchEventsParkedWaitForTest is one event wait that already read the loop stream up to event 41.
func watchEventsParkedWaitForTest(loopRunID string, filter string) looppkg.ParkedWatchEventSubscription {
	wait := watchEventsParkedSubscriptionForTest(filter)
	wait.LoopRunID = loopRunID
	wait.NodeID = "wait_for_event"
	wait.Cursors[looppkg.WatchEventsLoopStream] = 41
	wait.Wait = &looppkg.ParkedNodeWaitEvent{AdmissionAttempts: 3}
	return wait
}

func watchEventsLedgerEventForTest(kind hookspkg.HookEvent, seq int64) looppkg.WatchEvent {
	return looppkg.WatchEvent{
		Kind: string(kind), Seq: seq, Stream: looppkg.WatchEventsLoopStream,
		WorkspaceID: "ws-1", LoopRunID: "loop-run-source",
	}
}

func watchEventsParkedSubscriptionForKindForTest(
	kind hookspkg.HookEvent,
	stream string,
	filter string,
) looppkg.ParkedWatchEventSubscription {
	return looppkg.ParkedWatchEventSubscription{
		WorkspaceID: "ws-1",
		ProfileID:   "profile-marketing",
		LoopRunID:   "loop-run-1",
		LoopName:    "delivery",
		NodeID:      "watch_loops",
		Generation:  1,
		Inputs: map[string]any{
			"target_loop_run_id": "loop-run-source",
			"target_node_id":     "node-target",
		},
		Subscriptions: []watchpkg.EventSubscriptionRef{{
			Kind:   string(kind),
			Filter: filter,
		}},
		Cursors:   map[string]int64{stream: 0},
		Contracts: watchEventsContractsForKindForTest(kind),
	}
}

func watchEventsContractsForKindForTest(
	kind hookspkg.HookEvent,
) map[hookspkg.HookEvent]looppkg.WatchEventsContract {
	contract, ok := looppkg.SupportedWatchEvents()[kind]
	if !ok {
		panic("unsupported watch-events contract in test fixture: " + string(kind))
	}
	return map[hookspkg.HookEvent]looppkg.WatchEventsContract{kind: contract}
}

func watchEventsLoopContextForTest(nodeID string) hookspkg.LoopContext {
	return hookspkg.LoopContext{
		WorkspaceID: "ws-1",
		LoopRunID:   "loop-run-source",
		LoopName:    "delivery",
		Generation:  1,
		ExecutionID: "exec-loop-node",
		RunID:       "exec-loop-node",
		NodeID:      nodeID,
		SessionID:   "session-1",
	}
}

func watchEventsLoopNodeTerminalPayloadForTest(
	workspaceID string,
	nodeID string,
	runStatus string,
	at time.Time,
) hookspkg.LoopNodeTerminalPayload {
	ctx := watchEventsLoopContextForTest(nodeID)
	ctx.WorkspaceID = workspaceID
	return hookspkg.LoopNodeTerminalPayload{
		Event:       hookspkg.HookLoopNodeTerminal,
		Timestamp:   at,
		LoopContext: ctx,
		RunStatus:   runStatus,
	}
}

type recordingLoopWatchEventsStore struct {
	mu              sync.Mutex
	parked          []looppkg.ParkedWatchEventSubscription
	waits           []looppkg.ParkedWatchEventSubscription
	wakes           []recordingWatchEventsWake
	waitResumes     []looppkg.WaitResumeMutation
	waitResume      looppkg.WaitResumeResult
	waitResumeErr   error
	ledger          []looppkg.WatchEvent
	waitMatchErrs   map[string]error
	waitReads       map[string][]int64
	summaries       []store.EventSummary
	wakeErr         error
	seenKeys        map[string]struct{}
	globalListCalls int
	scopedListCalls int
}

type recordingWatchEventsWake struct {
	loopRunID      string
	idempotencyKey string
	origin         actorpkg.Origin
	now            time.Time
}

func newRecordingLoopWatchEventsStore() *recordingLoopWatchEventsStore {
	return &recordingLoopWatchEventsStore{
		seenKeys: map[string]struct{}{}, waitMatchErrs: map[string]error{}, waitReads: map[string][]int64{},
	}
}

func (s *recordingLoopWatchEventsStore) setParked(entries []looppkg.ParkedWatchEventSubscription) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cloned := cloneParkedWatchEventSubscriptionsForTest(entries)
	slices.SortFunc(cloned, func(a, b looppkg.ParkedWatchEventSubscription) int {
		if cmp := strings.Compare(a.WorkspaceID, b.WorkspaceID); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.LoopRunID, b.LoopRunID); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.NodeID, b.NodeID)
	})
	s.parked = cloned
}

func (s *recordingLoopWatchEventsStore) setWaits(entries []looppkg.ParkedWatchEventSubscription) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waits = cloneParkedWatchEventSubscriptionsForTest(entries)
}

func (s *recordingLoopWatchEventsStore) setWaitResumeResult(result looppkg.WaitResumeResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waitResume = result
}

func (s *recordingLoopWatchEventsStore) setWaitMatchError(loopRunID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waitMatchErrs[loopRunID] = err
}

func (s *recordingLoopWatchEventsStore) appendLedger(event looppkg.WatchEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ledger = append(s.ledger, event)
}

// snapshotWaitReads returns the loop stream position of each ledger read for the wait of one run.
func (s *recordingLoopWatchEventsStore) snapshotWaitReads(loopRunID string) []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.waitReads[loopRunID])
}

func (s *recordingLoopWatchEventsStore) setWakeError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wakeErr = err
}

func (s *recordingLoopWatchEventsStore) ListParkedWatchEventSubscriptions(
	_ context.Context,
	cursor looppkg.ParkedWatchEventScanCursor,
	limit int,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.globalListCalls++
	var page []looppkg.ParkedWatchEventSubscription
	hasCursor := cursor.WorkspaceID != "" || cursor.LoopRunID != "" || cursor.NodeID != ""
	for i := range s.parked {
		if hasCursor && compareParkedCursor(s.parked[i], cursor) <= 0 {
			continue
		}
		page = append(page, cloneParkedWatchEventSubscription(&s.parked[i]))
		if limit > 0 && len(page) >= limit {
			break
		}
	}
	return page, nil
}

func compareParkedCursor(
	entry looppkg.ParkedWatchEventSubscription,
	cursor looppkg.ParkedWatchEventScanCursor,
) int {
	if cmp := strings.Compare(entry.WorkspaceID, cursor.WorkspaceID); cmp != 0 {
		return cmp
	}
	if cmp := strings.Compare(entry.LoopRunID, cursor.LoopRunID); cmp != 0 {
		return cmp
	}
	return strings.Compare(entry.NodeID, cursor.NodeID)
}

func (s *recordingLoopWatchEventsStore) ListParkedWatchEventSubscriptionsForLoopRun(
	_ context.Context,
	loopRunID string,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scopedListCalls++
	entries := make([]looppkg.ParkedWatchEventSubscription, 0)
	for _, entry := range s.parked {
		if entry.LoopRunID == loopRunID {
			entries = append(entries, entry)
		}
	}
	return cloneParkedWatchEventSubscriptionsForTest(entries), nil
}

func (s *recordingLoopWatchEventsStore) ListParkedLoopWaitEventSubscriptions(
	context.Context,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneParkedWatchEventSubscriptionsForTest(s.waits), nil
}

func (s *recordingLoopWatchEventsStore) ListParkedLoopWaitEventSubscriptionsForLoopRun(
	_ context.Context,
	loopRunID string,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := make([]looppkg.ParkedWatchEventSubscription, 0)
	for _, entry := range s.waits {
		if entry.LoopRunID == loopRunID {
			entries = append(entries, entry)
		}
	}
	return cloneParkedWatchEventSubscriptionsForTest(entries), nil
}

func (s *recordingLoopWatchEventsStore) ListParkedLoopEventWaitsPage(
	_ context.Context,
	after int64,
	limit int,
) ([]looppkg.ParkedWatchEventSubscription, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := min(int(after), len(s.waits))
	end := min(start+limit, len(s.waits))
	page := cloneParkedWatchEventSubscriptionsForTest(s.waits[start:end])
	if end-start < limit {
		return page, 0, nil
	}
	return page, int64(end), nil
}

// MatchParkedEventWait selects by the kind only, because the runner owns the filter.
func (s *recordingLoopWatchEventsStore) MatchParkedEventWait(
	_ context.Context,
	subscription *looppkg.ParkedWatchEventSubscription,
) (looppkg.ParkedEventWaitMatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waitReads[subscription.LoopRunID] = append(
		s.waitReads[subscription.LoopRunID], subscription.Cursors[looppkg.WatchEventsLoopStream],
	)
	if err := s.waitMatchErrs[subscription.LoopRunID]; err != nil {
		return looppkg.ParkedEventWaitMatch{}, err
	}
	cursors := maps.Clone(subscription.Cursors)
	for idx := range s.ledger {
		event := s.ledger[idx]
		if event.Seq <= cursors[event.Stream] {
			continue
		}
		if event.Kind == subscription.Subscriptions[0].Kind {
			return looppkg.ParkedEventWaitMatch{Event: &event, Cursors: cursors}, nil
		}
		cursors[event.Stream] = event.Seq
	}
	return looppkg.ParkedEventWaitMatch{Cursors: cursors}, nil
}

func (s *recordingLoopWatchEventsStore) ResumeWait(
	_ context.Context,
	mutation looppkg.WaitResumeMutation,
) (looppkg.WaitResumeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waitResumes = append(s.waitResumes, mutation)
	if s.waitResume.Won {
		kept := s.waits[:0]
		for _, entry := range s.waits {
			if entry.LoopRunID == string(mutation.RunID) && entry.NodeID == string(mutation.NodeID) &&
				entry.Generation == mutation.Generation && entry.Wait != nil &&
				entry.Wait.ItemIndex == mutation.ItemIndex {
				continue
			}
			kept = append(kept, entry)
		}
		s.waits = kept
	}
	return s.waitResume, s.waitResumeErr
}

func (s *recordingLoopWatchEventsStore) snapshotListCalls() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.globalListCalls, s.scopedListCalls
}

func (s *recordingLoopWatchEventsStore) EnqueueLoopCoordinatorWake(
	_ context.Context,
	loopRunID string,
	idempotencyKey string,
	origin actorpkg.Origin,
	now time.Time,
) (execution.Execution, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wakes = append(s.wakes, recordingWatchEventsWake{
		loopRunID:      loopRunID,
		idempotencyKey: idempotencyKey,
		origin:         origin,
		now:            now,
	})
	if s.wakeErr != nil {
		return execution.Execution{}, false, s.wakeErr
	}
	if _, ok := s.seenKeys[idempotencyKey]; ok {
		return execution.Execution{ID: "exec-coalesced", LoopRunID: loopRunID}, false, nil
	}
	s.seenKeys[idempotencyKey] = struct{}{}
	return execution.Execution{ID: "exec-watch-events", LoopRunID: loopRunID}, true, nil
}

func (s *recordingLoopWatchEventsStore) WriteEventSummary(
	_ context.Context,
	summary store.EventSummary,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summaries = append(s.summaries, summary)
	return nil
}

func (s *recordingLoopWatchEventsStore) snapshotWakes() []recordingWatchEventsWake {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordingWatchEventsWake(nil), s.wakes...)
}

func (s *recordingLoopWatchEventsStore) snapshotWaitResumes() []looppkg.WaitResumeMutation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]looppkg.WaitResumeMutation(nil), s.waitResumes...)
}

func (s *recordingLoopWatchEventsStore) snapshotSummaries() []store.EventSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]store.EventSummary(nil), s.summaries...)
}

type recordingWatchEventsBackstop struct {
	mu    sync.Mutex
	calls int
}

func (r *recordingWatchEventsBackstop) RunLoopCoordinatorBackstop(
	context.Context,
	time.Time,
	actorpkg.Context,
) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	return 1, nil
}

func (r *recordingWatchEventsBackstop) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

type panickingLoopExecutionTerminalObserver struct{}

func (panickingLoopExecutionTerminalObserver) OnLoopExecutionTerminal(
	context.Context,
	hookspkg.LoopExecutionTerminalPayload,
) error {
	panic("loop execution terminal observer failed")
}

type recordingLoopExecutionTerminalObserver struct {
	called bool
}

func (r *recordingLoopExecutionTerminalObserver) OnLoopExecutionTerminal(
	context.Context,
	hookspkg.LoopExecutionTerminalPayload,
) error {
	r.called = true
	return nil
}

type panickingLoopNodeTerminalObserver struct{}

func (panickingLoopNodeTerminalObserver) OnLoopNodeTerminal(
	context.Context,
	hookspkg.LoopNodeTerminalPayload,
) error {
	panic("loop node terminal observer failed")
}

type recordingLoopNodeTerminalObserver struct {
	called bool
}

func (r *recordingLoopNodeTerminalObserver) OnLoopNodeTerminal(
	context.Context,
	hookspkg.LoopNodeTerminalPayload,
) error {
	r.called = true
	return nil
}

type recordingAutomationRunWatchObserver struct {
	completed bool
	failed    bool
}

func (r *recordingAutomationRunWatchObserver) OnAutomationRunCompleted(
	context.Context,
	hookspkg.AutomationRunCompletedPayload,
) error {
	r.completed = true
	return nil
}

func (r *recordingAutomationRunWatchObserver) OnAutomationRunFailed(
	context.Context,
	hookspkg.AutomationRunFailedPayload,
) error {
	r.failed = true
	return nil
}

func countWatchEventSummaries(summaries []store.EventSummary, eventType string) int {
	count := 0
	for _, summary := range summaries {
		if summary.Type == eventType {
			count++
		}
	}
	return count
}

func cloneParkedWatchEventSubscriptionsForTest(
	entries []looppkg.ParkedWatchEventSubscription,
) []looppkg.ParkedWatchEventSubscription {
	if len(entries) == 0 {
		return nil
	}
	cloned := make([]looppkg.ParkedWatchEventSubscription, 0, len(entries))
	for i := range entries {
		cloned = append(cloned, cloneParkedWatchEventSubscription(&entries[i]))
	}
	return cloned
}
