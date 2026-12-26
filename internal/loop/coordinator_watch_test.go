package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
)

func TestCoordinatorRunnerWatchSource(t *testing.T) {
	t.Run("Should yield to watching when source is not ready", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusRunning, 0, now.Add(-time.Minute))
		coordinatorRun := watchCoordinatorRun(loopRun)
		poller := watchPollerFunc(func(_ context.Context, req watchpkg.PollRequest) (watchpkg.PollResponse, error) {
			if string(req.Spec) != `{"kind":"reviews","query":"open"}` {
				t.Fatalf("PollRequest.Spec = %s, want watch spec", string(req.Spec))
			}
			if req.ExpectedStateDigest != "" {
				t.Fatalf("ExpectedStateDigest = %q, want empty", req.ExpectedStateDigest)
			}
			return watchpkg.PollResponse{Ready: false, EventKey: "reviews:poll", StateDigest: "sha256:current"}, nil
		})
		runner := newWatchCoordinatorRunnerForTest(t, loopRun, &coordinatorRun, nil, coordinatorRunnerOutputs{}, poller)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal == nil {
			t.Fatal("Terminal = nil, want watching terminal")
		}
		if got, want := plan.Terminal.Status, string(StatusWatching); got != want {
			t.Fatalf("Terminal.Status = %q, want %q", got, want)
		}
		if got, want := plan.Terminal.Cause, string(TransitionCauseWatchPoll); got != want {
			t.Fatalf("Terminal.Cause = %q, want %q", got, want)
		}
		outputs := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		digest, err := watchpkg.ExpectedStateDigestFromOutputRef(outputs["watch_reviews"].OutputRef)
		if err != nil {
			t.Fatalf("ExpectedStateDigestFromOutputRef() error = %v", err)
		}
		if digest != "sha256:current" {
			t.Fatalf("pending digest = %q, want sha256:current", digest)
		}
		schedule, err := watchpkg.PollScheduleFromOutputRef(outputs["watch_reviews"].OutputRef)
		if err != nil {
			t.Fatalf("PollScheduleFromOutputRef() error = %v", err)
		}
		if !schedule.NextPollAt.After(now) {
			t.Fatalf("NextPollAt = %v, want a time after %v", schedule.NextPollAt, now)
		}
		if len(plan.NodeExecutions) != 0 {
			t.Fatalf("NodeRuns = %#v, want none while watching", plan.NodeExecutions)
		}
	})

	t.Run("Should render watch source spec templates before polling", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusRunning, 0, now.Add(-time.Minute))
		loopRun.Inputs = map[string]any{
			"label":         "review",
			"poll_interval": "30s",
			"pr":            42,
			"quiet_period":  "20s",
		}
		coordinatorRun := watchCoordinatorRun(loopRun)
		graph := watchSourceGraphForTest()
		graph.Nodes[0].WatchSpec = map[string]any{
			"kind":          "reviews",
			"labels":        []any{"{{ .inputs.label }}"},
			"poll_interval": "{{ .inputs.poll_interval }}",
			"pr":            "{{ .inputs.pr }}",
			"quiet_period":  "{{ .inputs.quiet_period }}",
		}
		poller := watchPollerFunc(func(_ context.Context, req watchpkg.PollRequest) (watchpkg.PollResponse, error) {
			var spec map[string]any
			if err := json.Unmarshal(req.Spec, &spec); err != nil {
				t.Fatalf("unmarshal PollRequest.Spec error = %v", err)
			}
			if got, want := spec["pr"], "42"; got != want {
				t.Fatalf("PollRequest.Spec[pr] = %#v, want %q", got, want)
			}
			if got, want := spec["poll_interval"], "30s"; got != want {
				t.Fatalf("PollRequest.Spec[poll_interval] = %#v, want %q", got, want)
			}
			if got, want := spec["quiet_period"], "20s"; got != want {
				t.Fatalf("PollRequest.Spec[quiet_period] = %#v, want %q", got, want)
			}
			labels, ok := spec["labels"].([]any)
			if !ok || len(labels) != 1 || labels[0] != "review" {
				t.Fatalf("PollRequest.Spec[labels] = %#v, want rendered label", spec["labels"])
			}
			return watchpkg.PollResponse{Ready: false, EventKey: "reviews:poll", StateDigest: "sha256:current"}, nil
		})
		runner := newWatchCoordinatorRunnerWithGraphForTest(
			t,
			loopRun,
			&coordinatorRun,
			nil,
			coordinatorRunnerOutputs{},
			graph,
			poller,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal == nil {
			t.Fatal("Terminal = nil, want watching terminal")
		}
		if got, want := plan.Terminal.Status, string(StatusWatching); got != want {
			t.Fatalf("Terminal.Status = %q, want %q", got, want)
		}
	})

	t.Run("Should re-claim watching source and enqueue downstream when ready", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-time.Minute))
		coordinatorRun := watchCoordinatorRun(loopRun)
		pendingRef, err := watchpkg.PendingOutputRef(
			watchpkg.PollResponse{StateDigest: "sha256:previous"},
			watchpkg.PollSchedule{NextPollAt: now},
		)
		if err != nil {
			t.Fatalf("PendingOutputRef() error = %v", err)
		}
		poller := watchPollerFunc(func(_ context.Context, req watchpkg.PollRequest) (watchpkg.PollResponse, error) {
			if req.ExpectedStateDigest != "sha256:previous" {
				t.Fatalf("ExpectedStateDigest = %q, want sha256:previous", req.ExpectedStateDigest)
			}
			return watchpkg.PollResponse{
				Ready:       true,
				EventKey:    "reviews:r1",
				StateDigest: "sha256:next",
				Payload:     json.RawMessage(`{"review":"r1"}`),
			}, nil
		})
		runner := newWatchCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			nil,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "watch_reviews", Status: generationOutputPending, OutputRef: pendingRef},
				{Generation: 1, NodeID: "fix_review", Status: generationOutputPending},
			}}},
			poller,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal != nil {
			t.Fatalf("Terminal = %#v, want nil", plan.Terminal)
		}
		if plan.Yield {
			t.Fatal("Yield = true, want downstream enqueue")
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("NodeRuns = %d, want %d", got, want)
		}
		if got, want := enqueueSpecCellID(plan.NodeExecutions[0]),
			coordinatorNodeCellID(loopRun.ID, 1, "fix_review", 0); got != want {
			t.Fatalf("NodeRuns[0].TaskID = %q, want %q", got, want)
		}
		snapshot := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		if got, want := snapshot["watch_reviews"].Status, generationOutputSucceeded; got != want {
			t.Fatalf("watch output status = %q, want %q", got, want)
		}
		post := outputsByNodeForTest(coordinatorPostReservePayloadForTest(t, plan).Outputs)
		if got, want := post["fix_review"].Status, generationOutputEnqueued; got != want {
			t.Fatalf("fix output status = %q, want %q", got, want)
		}
	})

	t.Run("Should wait for the stored time before the next poll", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-time.Minute))
		coordinatorRun := watchCoordinatorRun(loopRun)
		pendingRef, err := watchpkg.PendingOutputRef(
			watchpkg.PollResponse{StateDigest: "sha256:previous"},
			watchpkg.PollSchedule{NextPollAt: now.Add(time.Second)},
		)
		if err != nil {
			t.Fatalf("PendingOutputRef() error = %v", err)
		}
		runner := newWatchCoordinatorRunnerForTest(
			t, loopRun, &coordinatorRun, nil, watchSourceOutputsForTest(pendingRef),
			watchPollerFunc(func(context.Context, watchpkg.PollRequest) (watchpkg.PollResponse, error) {
				t.Error("Poll() ran before its stored time")
				return watchpkg.PollResponse{}, nil
			}),
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !plan.Yield || plan.Terminal != nil {
			t.Fatalf("plan Yield = %v, Terminal = %#v; want a yield", plan.Yield, plan.Terminal)
		}
	})

	t.Run("Should back off failed polls and end the run after the last one", func(t *testing.T) {
		t.Parallel()

		providerErr := errors.New("provider down")
		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-24*time.Hour))
		coordinatorRun := watchCoordinatorRun(loopRun)
		ref, err := watchpkg.PendingOutputRef(
			watchpkg.PollResponse{StateDigest: "sha256:previous"}, watchpkg.PollSchedule{},
		)
		if err != nil {
			t.Fatalf("PendingOutputRef() error = %v", err)
		}
		poll := func() (CoordinatorCompletionPlan, error) {
			runner := newWatchCoordinatorRunnerForTest(
				t, loopRun, &coordinatorRun, nil, watchSourceOutputsForTest(ref),
				watchPollerFunc(func(
					ctx context.Context,
					req watchpkg.PollRequest,
				) (watchpkg.PollResponse, error) {
					if _, bounded := ctx.Deadline(); !bounded {
						t.Error("Poll() context has no deadline")
					}
					if req.ExpectedStateDigest != "sha256:previous" {
						t.Errorf("ExpectedStateDigest = %q, want the last observed digest", req.ExpectedStateDigest)
					}
					return watchpkg.PollResponse{}, providerErr
				}),
			)
			runner.now = func() time.Time { return now }
			return runner.Run(t.Context(), coordinatorRun.ID)
		}

		for failure, wantDelay := range []time.Duration{
			time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute,
		} {
			plan, err := poll()
			if err != nil {
				t.Fatalf("Run(failure %d) error = %v, want the run to keep watching", failure+1, err)
			}
			if !plan.Yield || plan.Terminal != nil {
				t.Fatalf("failure %d: Yield = %v, Terminal = %#v; want a yield", failure+1, plan.Yield, plan.Terminal)
			}
			ref = outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)["watch_reviews"].OutputRef
			schedule, err := watchpkg.PollScheduleFromOutputRef(ref)
			if err != nil {
				t.Fatalf("PollScheduleFromOutputRef() error = %v", err)
			}
			if schedule.Failures != failure+1 || !schedule.NextPollAt.Equal(now.Add(wantDelay)) ||
				!strings.Contains(schedule.LastError, providerErr.Error()) {
				t.Fatalf("schedule after failure %d = %+v, want a delay of %s", failure+1, schedule, wantDelay)
			}
			now = schedule.NextPollAt
		}
		if _, err := poll(); !errors.Is(err, providerErr) {
			t.Fatalf("Run(last failure) error = %v, want %v", err, providerErr)
		}
	})

	t.Run("Should give a previously unscheduled watch exactly one silence window", func(t *testing.T) {
		t.Parallel()
		resumedAt := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, resumedAt.Add(-24*time.Hour))
		coordinatorRun := watchCoordinatorRun(loopRun)
		ref := `{"kind":"watch_source_pending","state_digest":"sha256:old"}`
		for i := range 3 {
			now := resumedAt.Add(time.Duration(i) * time.Minute)
			runner := newWatchCoordinatorRunnerForTest(
				t, loopRun, &coordinatorRun, nil, watchSourceOutputsForTest(ref),
				watchPollerFunc(func(_ context.Context, req watchpkg.PollRequest) (watchpkg.PollResponse, error) {
					if req.ExpectedStateDigest != "sha256:old" {
						t.Fatalf("lost source state: %+v", req)
					}
					return watchpkg.PollResponse{Ready: false, StateDigest: "sha256:old", EventKey: "reviews:poll"}, nil
				}),
			)
			runner.now = func() time.Time { return now }
			plan, err := runner.Run(t.Context(), coordinatorRun.ID)
			if err != nil {
				t.Fatal(err)
			}
			if i == 2 {
				if plan.Terminal == nil || plan.Terminal.ReasonCode != watchSourceSilenceReason {
					t.Fatalf("terminal after the new window = %+v", plan.Terminal)
				}
				continue
			}
			if !plan.Yield || plan.Terminal != nil {
				t.Fatalf("poll %d: yield = %v, terminal = %+v", i, plan.Yield, plan.Terminal)
			}
			ref = outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)["watch_reviews"].OutputRef
			schedule, err := watchpkg.PollScheduleFromOutputRef(ref)
			if err != nil || !schedule.PollingResumedAt.Equal(resumedAt) {
				t.Fatalf("poll %d: schedule = %+v, error = %v", i, schedule, err)
			}
		}
	})

	t.Run("Should stall watching source after silence window", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-3*time.Minute))
		coordinatorRun := watchCoordinatorRun(loopRun)
		poller := watchPollerFunc(func(context.Context, watchpkg.PollRequest) (watchpkg.PollResponse, error) {
			return watchpkg.PollResponse{Ready: false, EventKey: "reviews:poll", StateDigest: "sha256:old"}, nil
		})
		runner := newWatchCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			nil,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "watch_reviews", Status: generationOutputPending},
				{Generation: 1, NodeID: "fix_review", Status: generationOutputPending},
			}}},
			poller,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal == nil {
			t.Fatal("Terminal = nil, want stalled")
		}
		if got, want := plan.Terminal.Status, string(StatusStalled); got != want {
			t.Fatalf("Terminal.Status = %q, want %q", got, want)
		}
		if got, want := plan.Terminal.ReasonCode, watchSourceSilenceReason; got != want {
			t.Fatalf("Terminal.ReasonCode = %q, want %q", got, want)
		}
	})
}

func TestCoordinatorRunnerWatchEvents(t *testing.T) {
	t.Run("Should park with rendered subscriptions and initialized cursors when no events match", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusRunning, 0, now.Add(-24*time.Hour))
		coordinatorRun := watchCoordinatorRun(loopRun)
		ledger := &watchEventsLedgerForTest{
			cursors: map[string]int64{WatchEventsLoopStream: 12},
		}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{},
			compileCoordinatorControlDefinition(t, watchEventsDefinitionForTest("")),
			ledger,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Terminal == nil {
			t.Fatal("Terminal = nil, want watching terminal")
		}
		if got, want := plan.Terminal.Status, string(StatusWatching); got != want {
			t.Fatalf("Terminal.Status = %q, want %q", got, want)
		}
		if got, want := plan.Terminal.Cause, string(TransitionCauseWatchEvents); got != want {
			t.Fatalf("Terminal.Cause = %q, want %q", got, want)
		}
		outputs := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		pending := decodeWatchEventsOutputRefForTest(t, outputs["watch_tasks"].OutputRef)
		if got, want := pending.Kind, "watch_events_pending"; got != want {
			t.Fatalf("pending.Kind = %q, want %q", got, want)
		}
		if got, want := pending.Cursors[WatchEventsLoopStream], int64(12); got != want {
			t.Fatalf("pending cursor = %d, want %d", got, want)
		}
		if got, want := len(pending.Subscriptions), 1; got != want {
			t.Fatalf("subscriptions len = %d, want %d", got, want)
		}
		if got, want := pending.Subscriptions[0].Kind, string(hooks.HookLoopExecutionCompleted); got != want {
			t.Fatalf("subscription kind = %q, want %q", got, want)
		}
		if len(plan.NodeExecutions) != 0 {
			t.Fatalf("NodeRuns = %#v, want none while watching", plan.NodeExecutions)
		}
		if got, want := ledger.cursorQueries[0].Limit, LoopWatchEventPageLimit; got != want {
			t.Fatalf("cursor query Limit = %d, want %d", got, want)
		}
	})

	t.Run("Should yield already-watching run with unchanged cursors on spurious wake", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-24*time.Hour))
		coordinatorRun := watchCoordinatorRun(loopRun)
		pendingRef := watchEventsPendingRefForTest(t, int64(7), "")
		ledger := &watchEventsLedgerForTest{}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "watch_tasks", Status: generationOutputPending, OutputRef: pendingRef},
				{Generation: 1, NodeID: "summarize", Status: generationOutputPending},
			}}},
			compileCoordinatorControlDefinition(t, watchEventsDefinitionForTest("")),
			ledger,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !plan.Yield {
			t.Fatal("Yield = false, want yield on spurious wake")
		}
		if plan.Terminal != nil {
			t.Fatalf("Terminal = %#v, want nil", plan.Terminal)
		}
		outputs := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		pending := decodeWatchEventsOutputRefForTest(t, outputs["watch_tasks"].OutputRef)
		if got, want := pending.Cursors[WatchEventsLoopStream], int64(7); got != want {
			t.Fatalf("pending cursor = %d, want %d", got, want)
		}
	})

	t.Run("Should advance capped nonmatching streams and enqueue a continuation wake", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-time.Minute))
		coordinatorRun := watchCoordinatorRun(loopRun)
		filter := `event.execution_id == "task-target"`
		pendingRef := watchEventsPendingRefForTest(t, int64(1), filter)
		ledger := &watchEventsLedgerForTest{rows: watchLargeTaskStatusEventsForTest(2, LoopWatchEventPageLimit)}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "watch_tasks", Status: generationOutputPending, OutputRef: pendingRef},
				{Generation: 1, NodeID: "summarize", Status: generationOutputPending},
			}}},
			compileCoordinatorControlDefinition(t, watchEventsDefinitionForTest(filter)),
			ledger,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !plan.Yield {
			t.Fatal("Yield = false, want yield while no events match")
		}
		outputs := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		pending := decodeWatchEventsOutputRefForTest(t, outputs["watch_tasks"].OutputRef)
		wantCursor := int64(1 + LoopWatchEventPageLimit)
		if got := pending.Cursors[WatchEventsLoopStream]; got != wantCursor {
			t.Fatalf("pending cursor = %d, want %d", got, wantCursor)
		}
		if got, want := len(plan.PostCommitWakes), 1; got != want {
			t.Fatalf("PostCommitWakes len = %d, want %d", got, want)
		}
		if got, want := plan.PostCommitWakes[0].IdempotencyKey,
			watchEventsWakeKey(loopRun.ID, "watch_tasks"); got != want {
			t.Fatalf("wake key = %q, want %q", got, want)
		}
	})

	t.Run("Should expose empty optional event fields to CEL filters", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-time.Minute))
		coordinatorRun := watchCoordinatorRun(loopRun)
		filter := `event.run_id == ""`
		pendingRef := watchEventsPendingRefForTest(t, int64(7), filter)
		ledger := &watchEventsLedgerForTest{
			rows: []WatchEvent{watchTaskStatusEventForTest(8, "task-1", "blocked")},
		}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "watch_tasks", Status: generationOutputPending, OutputRef: pendingRef},
				{Generation: 1, NodeID: "summarize", Status: generationOutputPending},
			}}},
			compileCoordinatorControlDefinition(t, watchEventsDefinitionForTest(filter)),
			ledger,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Yield || plan.Terminal != nil {
			t.Fatalf("plan Yield=%v Terminal=%#v, want downstream enqueue", plan.Yield, plan.Terminal)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("NodeRuns = %d, want %d", got, want)
		}
	})

	t.Run("Should apply exact CEL and confirm only matched rows with advanced cursors", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-time.Minute))
		loopRun.Inputs = map[string]any{"parent_task_id": "task-1"}
		coordinatorRun := watchCoordinatorRun(loopRun)
		filter := `event.execution_id == inputs.parent_task_id && event.payload.to_status == "blocked"`
		pendingRef := watchEventsPendingRefForTest(t, int64(7), filter)
		ledger := &watchEventsLedgerForTest{
			rows: []WatchEvent{
				watchTaskStatusEventForTest(8, "task-1", "ready"),
				watchTaskStatusEventForTest(9, "task-1", "blocked"),
			},
		}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "watch_tasks", Status: generationOutputPending, OutputRef: pendingRef},
				{Generation: 1, NodeID: "summarize", Status: generationOutputPending},
			}}},
			compileCoordinatorControlDefinition(t, watchEventsDefinitionForTest(filter)),
			ledger,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if plan.Yield || plan.Terminal != nil {
			t.Fatalf("plan Yield=%v Terminal=%#v, want downstream enqueue", plan.Yield, plan.Terminal)
		}
		if got, want := len(plan.NodeExecutions), 1; got != want {
			t.Fatalf("NodeRuns = %d, want %d", got, want)
		}
		outputs := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		confirmed := decodeWatchEventsOutputRefForTest(t, outputs["watch_tasks"].OutputRef)
		if got, want := confirmed.Kind, "watch_events_confirmed"; got != want {
			t.Fatalf("confirmed.Kind = %q, want %q", got, want)
		}
		if got, want := confirmed.Cursors[WatchEventsLoopStream], int64(9); got != want {
			t.Fatalf("confirmed cursor = %d, want %d", got, want)
		}
		var events []WatchEvent
		if err := json.Unmarshal(confirmed.Events, &events); err != nil {
			t.Fatalf("Unmarshal confirmed events error = %v", err)
		}
		if got, want := len(events), 1; got != want {
			t.Fatalf("events len = %d, want %d", got, want)
		}
		if got, want := events[0].Seq, int64(9); got != want {
			t.Fatalf("event seq = %d, want %d", got, want)
		}
		if got, want := events[0].Payload["to_status"], "blocked"; got != want {
			t.Fatalf("event payload to_status = %v, want %q", got, want)
		}
	})

	t.Run("Should externalize large confirmed batch and enqueue self wake when stream is capped", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
		loopRun := watchLoopRun(StatusWatching, 1, now.Add(-time.Minute))
		coordinatorRun := watchCoordinatorRun(loopRun)
		pendingRef := watchEventsPendingRefForTest(t, int64(1), "")
		ledger := &watchEventsLedgerForTest{rows: watchLargeTaskStatusEventsForTest(2, LoopWatchEventPageLimit)}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "watch_tasks", Status: generationOutputPending, OutputRef: pendingRef},
				{Generation: 1, NodeID: "summarize", Status: generationOutputPending},
			}}},
			compileCoordinatorControlDefinition(t, watchEventsDefinitionForTest("")),
			ledger,
		)
		runner.now = func() time.Time { return now }

		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		outputs := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
		if !OutputRefLooksContentAddressed(outputs["watch_tasks"].OutputRef) {
			t.Fatalf("watch output_ref = %q, want content-addressed ref", outputs["watch_tasks"].OutputRef)
		}
		blobs := coordinatorSnapshotPayloadForTest(t, plan).OutputBlobs
		if got, want := len(blobs), 1; got != want {
			t.Fatalf("OutputBlobs len = %d, want %d", got, want)
		}
		if blobs[0].OutputRef != outputs["watch_tasks"].OutputRef {
			t.Fatalf("blob ref = %q, want %q", blobs[0].OutputRef, outputs["watch_tasks"].OutputRef)
		}
		confirmed := decodeWatchEventsOutputRefForTest(t, string(blobs[0].Payload))
		var events []WatchEvent
		if err := json.Unmarshal(confirmed.Events, &events); err != nil {
			t.Fatalf("Unmarshal blob events error = %v", err)
		}
		if got, want := len(events), LoopWatchEventPageLimit; got != want {
			t.Fatalf("blob events len = %d, want %d", got, want)
		}
		if got, want := len(plan.PostCommitWakes), 1; got != want {
			t.Fatalf("PostCommitWakes len = %d, want %d", got, want)
		}
		if got, want := plan.PostCommitWakes[0].IdempotencyKey,
			watchEventsWakeKey(loopRun.ID, "watch_tasks"); got != want {
			t.Fatalf("wake key = %q, want %q", got, want)
		}
	})

	for _, tt := range []struct {
		name       string
		policy     dsl.EvalErrorPolicy
		wantStatus string
		wantDone   bool
	}{
		{
			name:       "Should fail a broken event filter closed",
			wantStatus: generationOutputFailed,
		},
		{
			name:       "Should exit when a broken event filter requests it",
			policy:     dsl.EvalErrorExit,
			wantStatus: generationOutputSucceeded,
			wantDone:   true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			now := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
			loopRun := watchLoopRun(StatusWatching, 1, now.Add(-time.Minute))
			coordinatorRun := watchCoordinatorRun(loopRun)
			filter := `size(event.execution_id) / 0 > 1`
			definition := watchEventsDefinitionForTest(filter)
			definition.Graph.Nodes[0].OnEvalError = tt.policy
			runner := newWatchEventsCoordinatorRunnerForTest(
				t,
				loopRun,
				&coordinatorRun,
				coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
					{
						Generation: 1, NodeID: "watch_tasks", Status: generationOutputPending,
						OutputRef: watchEventsPendingRefForTest(t, 1, filter),
					},
					{Generation: 1, NodeID: "summarize", Status: generationOutputPending},
				}}},
				compileCoordinatorControlDefinition(t, definition),
				&watchEventsLedgerForTest{rows: []WatchEvent{
					watchTaskStatusEventForTest(2, "task-1", "blocked"),
				}},
			)
			runner.now = func() time.Time { return now }

			plan, err := runner.Run(t.Context(), coordinatorRun.ID)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			outputs := outputsByNodeForTest(coordinatorSnapshotPayloadForTest(t, plan).Outputs)
			if outputs["watch_tasks"].Status != tt.wantStatus {
				t.Fatalf("watch filter output status = %q, want %q", outputs["watch_tasks"].Status, tt.wantStatus)
			}
			if gotDone := plan.Terminal != nil && plan.Terminal.Status == string(StatusDone); gotDone != tt.wantDone {
				t.Fatalf("watch filter terminal = %#v, want done=%v", plan.Terminal, tt.wantDone)
			}
			payload := coordinatorSnapshotPayloadForTest(t, plan)
			if !slices.ContainsFunc(payload.Events, func(event GenerationLifecycleEventIntent) bool {
				return event.Kind == GenerationLifecycleEventPredicateDiagnostic &&
					event.DiagnosticCode == "predicate_evaluation_failed"
			}) {
				t.Fatalf("watch filter events = %#v, want predicate diagnostic", payload.Events)
			}
		})
	}
}

// Invariant: event waits consume a matching durable event on entry by default, while reject
// captures a durable per-stream fence so pre-entry rows cannot resume the wait later. This
// canonical watch-events suite owns ahead-arrival policy.
func TestCoordinatorRunnerEventWaitAheadArrival(t *testing.T) {
	t.Parallel()

	t.Run("Should consume the first matching ahead event on entry", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.August, 4, 16, 0, 0, 0, time.UTC)
		definition := eventWaitDefinitionForTest(dsl.WaitAheadConsumeOnEntry)
		definition.Graph.Nodes[0].NodeLifecycleState = &dsl.NodeLifecycleState{
			OnPause: []dsl.EffectSpec{{
				Emit: &dsl.EmitSpec{Kind: "wait_paused"},
			}},
		}
		resolved, err := NewCompiler().Compile(definition)
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		loopRun := controlLoopRun("looprun-event-wait-ahead-consume", nil)
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		ledger := &watchEventsLedgerForTest{rows: []WatchEvent{
			watchTaskStatusEventForTest(8, "task-42", "blocked"),
		}}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "wait_for_task", Status: generationOutputPending, Attempt: 1},
				{Generation: 1, NodeID: "summarize", Status: generationOutputPending, Attempt: 1},
			}}},
			resolved,
			ledger,
		)
		runner.now = func() time.Time { return now }
		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(plan.NodeExecutions) != 1 || len(ledger.matchQueries) != 1 {
			t.Fatalf("ahead consume plan runs=%d match queries=%d, want one each",
				len(plan.NodeExecutions), len(ledger.matchQueries))
		}
		payload := coordinatorSnapshotPayloadForTest(t, plan)
		outputs := outputsByNodeAndItemForTest(payload.Outputs)
		if outputs["wait_for_task/0"].Status != generationOutputSucceeded ||
			outputs["wait_for_task/0"].OutputRef == "" {
			t.Fatalf("ahead wait output = %#v, want succeeded payload ref", outputs["wait_for_task/0"])
		}
		if len(payload.Waits) != 1 || payload.Waits[0].ClaimState != WaitClaimResumed ||
			payload.Waits[0].ClaimedByKind != "ahead_event" ||
			payload.Waits[0].ClaimedByID != WatchEventsLoopStream+":8" {
			t.Fatalf("ahead wait intent = %#v, want durable resumed provenance", payload.Waits)
		}
		if len(payload.OutputBlobs) != 0 || len(payload.Events) != 2 {
			t.Fatalf(
				"ahead wait blobs/events = %d/%d, want inline output and two events",
				len(payload.OutputBlobs),
				len(payload.Events),
			)
		}
		for _, event := range payload.Events {
			if event.Kind == GenerationLifecycleEventNodeWaitStarted && len(event.Effects) != 0 {
				t.Fatalf("ahead-consumed wait start effects = %#v, want no on_pause delivery", event.Effects)
			}
		}
	})

	t.Run("Should fence every pre-entry event when ahead arrival is reject", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, time.August, 4, 17, 0, 0, 0, time.UTC)
		resolved, err := NewCompiler().Compile(eventWaitDefinitionForTest(dsl.WaitAheadReject))
		if err != nil {
			t.Fatalf("Compile() error = %v", err)
		}
		loopRun := controlLoopRun("looprun-event-wait-ahead-reject", nil)
		coordinatorRun := controlCoordinatorRun(loopRun, 1)
		ledger := &watchEventsLedgerForTest{
			cursors: map[string]int64{WatchEventsLoopStream: 8},
			rows:    []WatchEvent{watchTaskStatusEventForTest(8, "task-42", "blocked")},
		}
		runner := newWatchEventsCoordinatorRunnerForTest(
			t,
			loopRun,
			&coordinatorRun,
			coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
				{Generation: 1, NodeID: "wait_for_task", Status: generationOutputPending, Attempt: 1},
				{Generation: 1, NodeID: "summarize", Status: generationOutputPending, Attempt: 1},
			}}},
			resolved,
			ledger,
		)
		runner.now = func() time.Time { return now }
		plan, err := runner.Run(t.Context(), coordinatorRun.ID)
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !plan.Yield || !plan.GenerationInFlight || len(plan.NodeExecutions) != 0 ||
			len(ledger.matchQueries) != 0 || len(ledger.cursorQueries) != 1 {
			t.Fatalf("ahead reject plan = yield:%v live:%v runs:%d matches:%d cursors:%d",
				plan.Yield, plan.GenerationInFlight, len(plan.NodeExecutions), len(ledger.matchQueries),
				len(ledger.cursorQueries))
		}
		payload := coordinatorSnapshotPayloadForTest(t, plan)
		if len(payload.Waits) != 1 || payload.Waits[0].ClaimState != WaitClaimWaiting {
			t.Fatalf("ahead reject waits = %#v, want one waiting intent", payload.Waits)
		}
		fence, found, err := DecodeWaitEventFence(payload.Waits[0].AheadPayload)
		if err != nil || !found || fence.Policy != dsl.WaitAheadReject ||
			fence.Cursors[WatchEventsLoopStream] != 8 {
			t.Fatalf("ahead reject fence = %#v/%v/%v, want reject cursor 8", fence, found, err)
		}
		if len(payload.Events) != 1 || payload.Events[0].AheadArrival != string(dsl.WaitAheadReject) ||
			payload.Events[0].AheadCursors[WatchEventsLoopStream] != 8 {
			t.Fatalf("ahead reject event = %#v, want durable diagnostic fence", payload.Events)
		}
	})

	t.Run("Should read past the first page and skip an event that does not satisfy expect", func(t *testing.T) {
		t.Parallel()

		runStart := time.Date(2026, time.August, 4, 18, 0, 0, 0, time.UTC)
		rows := make([]WatchEvent, 0, LoopWatchEventPageLimit+2)
		for seq := range LoopWatchEventPageLimit {
			rows = append(rows, watchTaskStatusEventForTest(int64(seq+1), "task-other", "ready"))
		}
		rows = append(rows,
			watchTaskStatusEventForTest(LoopWatchEventPageLimit+1, "task-42", "ready"),
			watchTaskStatusEventForTest(LoopWatchEventPageLimit+2, "task-42", "blocked"),
		)
		ledger := &watchEventsLedgerForTest{rows: rows, honorCursors: true}
		payload := runEventWaitForTest(t, eventWaitForBlockedTaskForTest(), runStart, ledger)

		wantClaim := fmt.Sprintf("%s:%d", WatchEventsLoopStream, LoopWatchEventPageLimit+2)
		if len(payload.Waits) != 1 || payload.Waits[0].ClaimState != WaitClaimResumed ||
			payload.Waits[0].ClaimedByID != wantClaim {
			t.Fatalf("wait intent = %#v, want a resume by %s", payload.Waits, wantClaim)
		}
		if len(ledger.matchQueries) != 2 {
			t.Fatalf("ledger reads = %d, want 2 pages", len(ledger.matchQueries))
		}
		for idx := range ledger.matchQueries {
			if got := ledger.matchQueries[idx].Since; !got.Equal(runStart) {
				t.Fatalf("ledger read %d starts at %v, want the run start %v", idx, got, runStart)
			}
		}
	})

	t.Run("Should store the last read position when no event satisfies the wait", func(t *testing.T) {
		t.Parallel()

		runStart := time.Date(2026, time.August, 4, 19, 0, 0, 0, time.UTC)
		ledger := &watchEventsLedgerForTest{honorCursors: true, rows: []WatchEvent{
			watchTaskStatusEventForTest(7, "task-other", "blocked"),
			watchTaskStatusEventForTest(9, "task-42", "ready"),
		}}
		payload := runEventWaitForTest(t, eventWaitForBlockedTaskForTest(), runStart, ledger)

		if len(payload.Waits) != 1 || payload.Waits[0].ClaimState != WaitClaimWaiting {
			t.Fatalf("wait intent = %#v, want one parked wait", payload.Waits)
		}
		fence, found, err := DecodeWaitEventFence(payload.Waits[0].AheadPayload)
		if err != nil || !found || fence.Policy != dsl.WaitAheadConsumeOnEntry ||
			fence.Cursors[WatchEventsLoopStream] != 9 {
			t.Fatalf("wait fence = %#v/%v/%v, want the read position 9", fence, found, err)
		}
	})
}

// Invariant: the event ledger decides when a parked event wait resumes, with the same filter
// namespace as the wait entry. Owning layer: CoordinatorRunner. Canonical suite: this file.
func TestCoordinatorRunnerShouldMatchParkedEventWait(t *testing.T) {
	t.Parallel()

	const childFilter = `event.execution_id == nodes.start_child.output.task_id`

	t.Run("Should evaluate a node output filter for each event after the stored position", func(t *testing.T) {
		t.Parallel()

		match := matchParkedEventWaitForTest(t, childFilter, 5, []WatchEvent{
			watchTaskStatusEventForTest(4, "task-42", "blocked"),
			watchTaskStatusEventForTest(6, "task-other", "blocked"),
			watchTaskStatusEventForTest(7, "task-42", "blocked"),
		})
		if match.Event == nil || match.Event.Seq != 7 || match.Cursors[WatchEventsLoopStream] != 6 {
			t.Fatalf("parked wait match = %#v, want event 7 after position 6", match)
		}
	})

	t.Run("Should stay parked when only events of other tasks arrive", func(t *testing.T) {
		t.Parallel()

		match := matchParkedEventWaitForTest(t, childFilter, 5, []WatchEvent{
			watchTaskStatusEventForTest(6, "task-other", "blocked"),
		})
		if match.Event != nil || match.Cursors[WatchEventsLoopStream] != 6 {
			t.Fatalf("parked wait match = %#v, want no event and position 6", match)
		}
	})

	t.Run("Should continue after an event that the filter cannot evaluate", func(t *testing.T) {
		t.Parallel()

		withDetails := watchTaskStatusEventForTest(7, "task-42", "blocked")
		withDetails.Payload["details"] = "ready for review"
		match := matchParkedEventWaitForTest(t, `event.payload.details == "ready for review"`, 5, []WatchEvent{
			watchTaskStatusEventForTest(6, "task-42", "blocked"),
			withDetails,
		})
		if match.Event == nil || match.Event.Seq != 7 {
			t.Fatalf("parked wait match = %#v, want event 7", match)
		}
	})
}

func matchParkedEventWaitForTest(
	t *testing.T,
	filter string,
	position int64,
	rows []WatchEvent,
) ParkedEventWaitMatch {
	t.Helper()
	definition := eventWaitDefinitionForTest(dsl.WaitAheadConsumeOnEntry)
	definition.Graph.Nodes[0].Params["event"] = map[string]any{
		"kind": string(hooks.HookLoopExecutionCompleted), "filter": filter,
	}
	definition.Graph.Nodes = append(definition.Graph.Nodes, dsl.Node{
		ID: "start_child", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
		Params: dsl.NodeParams{"map": map[string]any{"task_id": map[string]any{"value": "task-42"}}},
	})
	definition.Graph.Edges = append(definition.Graph.Edges, dsl.Edge{From: "start_child", To: "wait_for_task"})
	resolved, err := NewCompiler().Compile(definition)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	loopRun := controlLoopRun("looprun-parked-event-wait", nil)
	coordinatorRun := controlCoordinatorRun(loopRun, 1)
	runner := newWatchEventsCoordinatorRunnerForTest(
		t,
		loopRun,
		&coordinatorRun,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
			{
				Generation: 1,
				NodeID:     "start_child",
				Status:     generationOutputSucceeded,
				OutputRef:  `{"task_id":"task-42"}`,
			},
			{Generation: 1, NodeID: "wait_for_task", Status: generationOutputWaiting, Epoch: 1},
			{Generation: 1, NodeID: "summarize", Status: generationOutputPending},
		}}},
		resolved,
		&watchEventsLedgerForTest{rows: rows, honorCursors: true},
	)
	match, err := runner.MatchParkedEventWait(t.Context(), &ParkedWatchEventSubscription{
		WorkspaceID: string(loopRun.WorkspaceID), LoopRunID: string(loopRun.ID), NodeID: "wait_for_task",
		Generation: 1,
		Subscriptions: []watchpkg.EventSubscriptionRef{{
			Kind: string(hooks.HookLoopExecutionCompleted), Filter: filter,
		}},
		Cursors:   map[string]int64{WatchEventsLoopStream: position},
		Contracts: resolved.WatchEventsContracts,
		Wait:      &ParkedNodeWaitEvent{IssuedEpoch: 1, AdmissionAttempts: 3},
	})
	if err != nil {
		t.Fatalf("MatchParkedEventWait() error = %v", err)
	}
	return match
}

// eventWaitForBlockedTaskForTest waits for task-42 and accepts only its blocked state.
func eventWaitForBlockedTaskForTest() dsl.Definition {
	definition := eventWaitDefinitionForTest(dsl.WaitAheadConsumeOnEntry)
	definition.Graph.Nodes[0].Params["expect"] = map[string]any{
		"type":     "object",
		"required": []any{"payload"},
		"properties": map[string]any{"payload": map[string]any{
			"type":       "object",
			"properties": map[string]any{"to_status": map[string]any{"const": "blocked"}},
		}},
	}
	return definition
}

func runEventWaitForTest(
	t *testing.T,
	definition dsl.Definition,
	runStart time.Time,
	ledger WatchEventsLedger,
) GenerationSnapshotPayload {
	t.Helper()
	resolved, err := NewCompiler().Compile(definition)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	loopRun := controlLoopRun("looprun-event-wait", nil)
	loopRun.CreatedAt = runStart
	coordinatorRun := controlCoordinatorRun(loopRun, 1)
	runner := newWatchEventsCoordinatorRunnerForTest(
		t,
		loopRun,
		&coordinatorRun,
		coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
			{Generation: 1, NodeID: "wait_for_task", Status: generationOutputPending, Attempt: 1},
			{Generation: 1, NodeID: "summarize", Status: generationOutputPending, Attempt: 1},
		}}},
		resolved,
		ledger,
	)
	runner.now = func() time.Time { return runStart.Add(time.Minute) }
	plan, err := runner.Run(t.Context(), coordinatorRun.ID)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return coordinatorSnapshotPayloadForTest(t, plan)
}

func eventWaitDefinitionForTest(ahead dsl.WaitAheadArrival) dsl.Definition {
	return dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{ID: "wait_for_task", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait),
					Params: dsl.NodeParams{
						"event": map[string]any{
							"kind":   string(hooks.HookLoopExecutionCompleted),
							"filter": `event.execution_id == "task-42"`,
						},
						"expect": map[string]any{"type": "object"}, "ahead_arrival": string(ahead),
					}},
				{ID: "summarize", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
					Params: dsl.NodeParams{"map": map[string]any{"ok": map[string]any{"value": true}}}},
			},
			Edges: []dsl.Edge{{From: "wait_for_task", To: "summarize"}},
		},
	}
}

func TestWatchEventsEvaluatorHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should reject invalid pending state", func(t *testing.T) {
		t.Parallel()

		contracts := SupportedWatchEvents()
		err := validateWatchEventsPendingState(watchpkg.EventsPendingState{}, contracts)
		if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "subscriptions are required") {
			t.Fatalf("validateWatchEventsPendingState(empty) error = %v, want subscriptions validation", err)
		}
		err = validateWatchEventsPendingState(watchpkg.EventsPendingState{
			Subscriptions: []watchpkg.EventSubscriptionRef{{Kind: string(hooks.HookLoopExecutionCompleted)}},
		}, contracts)
		if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "cursor for kind") {
			t.Fatalf("validateWatchEventsPendingState(no cursors) error = %v, want cursor validation", err)
		}
	})

	t.Run("Should reject invalid watch-events query state", func(t *testing.T) {
		t.Parallel()

		_, err := watchEventsQuery(Run{WorkspaceID: "ws-1"}, watchpkg.EventsPendingState{
			Subscriptions: []watchpkg.EventSubscriptionRef{{Kind: "unknown.event"}},
			Cursors:       map[string]int64{WatchEventsLoopStream: 1},
		}, SupportedWatchEvents())
		if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), `unsupported: "unknown.event"`) {
			t.Fatalf("watchEventsQuery(unknown kind) error = %v, want unsupported-kind validation", err)
		}
	})

	t.Run("Should build blocked terminal for invalid watch-events state", func(t *testing.T) {
		t.Parallel()

		terminal := watchEventsBlockedTerminal("bad_state")
		if terminal == nil {
			t.Fatal("watchEventsBlockedTerminal() = nil, want terminal")
			return
		}
		if got, want := terminal.Status, string(StatusBlocked); got != want {
			t.Fatalf("terminal status = %q, want %q", got, want)
		}
		if got, want := terminal.ReasonCode, "bad_state"; got != want {
			t.Fatalf("terminal reason = %q, want %q", got, want)
		}
	})
}

type watchPollerFunc func(context.Context, watchpkg.PollRequest) (watchpkg.PollResponse, error)

func (f watchPollerFunc) Poll(ctx context.Context, req watchpkg.PollRequest) (watchpkg.PollResponse, error) {
	return f(ctx, req)
}

func watchSourceOutputsForTest(pendingRef string) coordinatorRunnerOutputs {
	return coordinatorRunnerOutputs{outputs: map[int][]GenerationOutput{1: {
		{Generation: 1, NodeID: "watch_reviews", Status: generationOutputPending, OutputRef: pendingRef},
		{Generation: 1, NodeID: "fix_review", Status: generationOutputPending},
	}}}
}

func watchLoopRun(status Status, generation int, lastProgressAt time.Time) Run {
	return Run{
		ID:             "looprun-watch-source",
		ProfileID:      store.DefaultProfileID,
		WorkspaceID:    "ws-1",
		LoopName:       "watch-loop",
		Status:         status,
		Generation:     generation,
		LastProgressAt: lastProgressAt,
	}
}

func watchCoordinatorRun(run Run) execution.Execution {
	return execution.Execution{
		ID:        "run-coordinator-watch",
		Kind:      execution.KindCoordinator,
		LoopRunID: string(run.ID),
		Status:    execution.StatusClaimed,
	}
}

func newWatchCoordinatorRunnerForTest(
	t *testing.T,
	loopRun Run,
	coordinatorRun *execution.Execution,
	runs map[string]execution.Execution,
	outputs GenerationOutputReader,
	poller WatchPoller,
) *CoordinatorRunner {
	t.Helper()
	return newWatchCoordinatorRunnerWithGraphForTest(
		t,
		loopRun,
		coordinatorRun,
		runs,
		outputs,
		watchSourceGraphForTest(),
		poller,
	)
}

func newWatchCoordinatorRunnerWithGraphForTest(
	t *testing.T,
	loopRun Run,
	coordinatorRun *execution.Execution,
	runs map[string]execution.Execution,
	outputs GenerationOutputReader,
	graph dsl.Graph,
	poller WatchPoller,
) *CoordinatorRunner {
	t.Helper()
	if runs == nil {
		runs = map[string]execution.Execution{coordinatorRun.ID: *coordinatorRun}
	}
	resolved := resolvedCoordinatorDefinitionForTest(t, dsl.Definition{Graph: graph})
	loopRun, snapshot := pinCoordinatorResolvedForTest(
		t,
		loopRun,
		resolved,
		snapshotEffectiveConfig(),
	)
	runner, err := NewCoordinatorRunner(
		&coordinatorRunnerTaskRunReader{runs: runs},
		&coordinatorRunnerLoopStore{run: loopRun, snapshot: snapshot},
		outputs,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithCoordinatorWatchPoller(poller),
		WithCoordinatorWatchSilenceWindow(2*time.Minute),
	)
	if err != nil {
		t.Fatalf("NewCoordinatorRunner() error = %v", err)
	}
	return runner
}

func watchSourceGraphForTest() dsl.Graph {
	return dsl.Graph{
		Nodes: []dsl.Node{
			{
				ID:        "watch_reviews",
				Class:     dsl.NodeClassSource,
				Kind:      string(dsl.SourceWatchSource),
				WatchSpec: map[string]any{"kind": "reviews", "query": "open"},
			},
			{
				ID:    "fix_review",
				Class: dsl.NodeClassAction,
				Kind:  string(dsl.ActionTransform),
			},
		},
		Edges: []dsl.Edge{{From: "watch_reviews", To: "fix_review"}},
	}
}

type watchEventsLedgerForTest struct {
	cursors       map[string]int64
	rows          []WatchEvent
	cursorQueries []WatchEventsQuery
	matchQueries  []WatchEventsQuery
	// honorCursors returns one page of the rows after the cursors, as the durable ledger does.
	honorCursors bool
}

func (l *watchEventsLedgerForTest) ReadCursors(
	_ context.Context,
	query WatchEventsQuery,
) (map[string]int64, error) {
	l.cursorQueries = append(l.cursorQueries, cloneWatchEventsQueryForTest(query))
	return cloneInt64Map(l.cursors), nil
}

func (l *watchEventsLedgerForTest) ReadMatches(
	_ context.Context,
	query WatchEventsQuery,
) ([]WatchEvent, error) {
	l.matchQueries = append(l.matchQueries, cloneWatchEventsQueryForTest(query))
	if !l.honorCursors {
		return append([]WatchEvent(nil), l.rows...), nil
	}
	page := make([]WatchEvent, 0, query.Limit)
	for idx := range l.rows {
		if len(page) < query.Limit && l.rows[idx].Seq > query.Streams[l.rows[idx].Stream] {
			page = append(page, l.rows[idx])
		}
	}
	return page, nil
}

func cloneWatchEventsQueryForTest(query WatchEventsQuery) WatchEventsQuery {
	return WatchEventsQuery{
		WorkspaceID: query.WorkspaceID,
		ReadScope:   query.ReadScope,
		Streams:     cloneInt64Map(query.Streams),
		Kinds:       append([]string(nil), query.Kinds...),
		Limit:       query.Limit,
		Since:       query.Since,
	}
}

func newWatchEventsCoordinatorRunnerForTest(
	t *testing.T,
	loopRun Run,
	coordinatorRun *execution.Execution,
	outputs GenerationOutputReader,
	resolved *ResolvedDefinition,
	ledger WatchEventsLedger,
) *CoordinatorRunner {
	t.Helper()
	loopRun, snapshot := pinCoordinatorResolvedForTest(
		t,
		loopRun,
		resolved,
		snapshotEffectiveConfig(),
	)
	runner, err := NewCoordinatorRunner(
		&coordinatorRunnerTaskRunReader{runs: map[string]execution.Execution{coordinatorRun.ID: *coordinatorRun}},
		&coordinatorRunnerLoopStore{run: loopRun, snapshot: snapshot},
		outputs,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithCoordinatorWatchEventsLedger(ledger),
		WithCoordinatorWatchSilenceWindow(time.Minute),
	)
	if err != nil {
		t.Fatalf("NewCoordinatorRunner() error = %v", err)
	}
	return runner
}

func watchEventsDefinitionForTest(filter string) dsl.Definition {
	definition := dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "watch_tasks",
					Class: dsl.NodeClassSource,
					Kind:  string(dsl.SourceWatchEvents),
					Events: []dsl.EventSubscription{{
						Kind:   string(hooks.HookLoopExecutionCompleted),
						Filter: filter,
					}},
				},
				{
					ID:    "summarize",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"ok": map[string]any{"value": true}},
					},
				},
			},
			Edges: []dsl.Edge{{From: "watch_tasks", To: "summarize"}},
		},
	}
	if strings.Contains(filter, "inputs.parent_task_id") {
		definition.Inputs = map[string]dsl.Input{
			"parent_task_id": {Type: dsl.InputTypeString},
		}
	}
	return definition
}

func watchEventsPendingRefForTest(t *testing.T, cursor int64, filter string) string {
	t.Helper()
	ref, err := watchpkg.EventsPendingOutputRef(watchpkg.EventsPendingState{
		Subscriptions: []watchpkg.EventSubscriptionRef{{
			Kind:   string(hooks.HookLoopExecutionCompleted),
			Filter: strings.TrimSpace(filter),
		}},
		Cursors: map[string]int64{WatchEventsLoopStream: cursor},
	})
	if err != nil {
		t.Fatalf("EventsPendingOutputRef() error = %v", err)
	}
	return ref
}

func decodeWatchEventsOutputRefForTest(t *testing.T, ref string) watchpkg.OutputRef {
	t.Helper()
	var output watchpkg.OutputRef
	if err := json.Unmarshal([]byte(ref), &output); err != nil {
		t.Fatalf("Unmarshal watch-events output ref error = %v", err)
	}
	return output
}

func watchTaskStatusEventForTest(seq int64, taskID string, toStatus string) WatchEvent {
	return WatchEvent{
		Kind:        string(hooks.HookLoopExecutionCompleted),
		LedgerKind:  loopRunEventLedgerExecutionCompleted,
		Seq:         seq,
		Stream:      WatchEventsLoopStream,
		At:          time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC).Format(time.RFC3339),
		WorkspaceID: "ws-1",
		ExecutionID: taskID,
		Payload: map[string]any{
			"from_status": "ready",
			"to_status":   toStatus,
		},
	}
}

func watchLargeTaskStatusEventsForTest(firstSeq int64, count int) []WatchEvent {
	events := make([]WatchEvent, 0, count)
	for idx := range count {
		event := watchTaskStatusEventForTest(firstSeq+int64(idx), "task-large", "blocked")
		event.Payload["details"] = strings.Repeat("x", 512)
		events = append(events, event)
	}
	return events
}

func BenchmarkFilterWatchEventsRows(b *testing.B) {
	b.Run("Should evaluate a capped nonmatching batch", func(b *testing.B) {
		definition := watchEventsDefinitionForTest(`event.execution_id == "task-target"`)
		resolved, err := NewCompiler().Compile(definition)
		if err != nil {
			b.Fatalf("Compile() error = %v", err)
		}
		node, ok := graphNode(definition.Graph, "watch_tasks")
		if !ok {
			b.Fatal("watch_tasks node is missing")
		}
		run := watchLoopRun(StatusWatching, 1, time.Now())
		output := GenerationOutput{
			Generation: 1,
			NodeID:     string(node.ID),
			Status:     generationOutputPending,
		}
		outputs := []GenerationOutput{output, {
			Generation: 1,
			NodeID:     "summarize",
			Status:     generationOutputPending,
		}}
		state := watchpkg.EventsPendingState{
			Subscriptions: []watchpkg.EventSubscriptionRef{{
				Kind:   string(hooks.HookLoopExecutionCompleted),
				Filter: `event.execution_id == "task-target"`,
			}},
			Cursors: map[string]int64{WatchEventsLoopStream: 1},
		}
		rows := watchLargeTaskStatusEventsForTest(2, LoopWatchEventPageLimit)
		topology := newControlTopology(definition.Graph)

		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			if _, _, _, _, err := filterWatchEventsRows(
				&watchEventsEvaluationContext{
					control: controlEvalContext{
						run: run, generation: 1, resolved: resolved, topology: topology,
					},
					outputs: outputs,
				},
				output,
				node,
				state,
				SupportedWatchEvents(),
				false,
				rows,
			); err != nil {
				b.Fatalf("filterWatchEventsRows() error = %v", err)
			}
		}
	})
}
