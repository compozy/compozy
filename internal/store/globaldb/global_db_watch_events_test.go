package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/automation"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const watchEventsGenerationOutputEnqueuedForTest = "enqueued"

func TestGlobalDBWatchEventsReadMatches(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should read loop execution events strictly after cursor with join-scoped workspace projection",
		func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			globalDB := openLoopTestGlobalDB(t, "ws-a", "ws-b")
			base := time.Date(2026, 7, 8, 14, 0, 0, 0, time.UTC)
			localLoop := seedTargetLoopRunForWatchTest(
				ctx, t, globalDB, "watch-exec-local", "ws-a", store.DefaultProfileID, base,
			)
			foreignLoop := seedTargetLoopRunForWatchTest(
				ctx, t, globalDB, "watch-exec-foreign", "ws-b", store.DefaultProfileID, base,
			)
			appendLoopExecutionWatchEventForTest(
				ctx, t, globalDB, localLoop, "ws-a", "exec-local-1",
				loopRunEventExecutionCompleted, "plan", "", base,
			)
			appendLoopExecutionWatchEventForTest(
				ctx, t, globalDB, localLoop, "ws-a", "exec-local-2",
				loopRunEventExecutionCompleted, "build", "", base.Add(time.Minute),
			)
			appendLoopExecutionWatchEventForTest(
				ctx, t, globalDB, foreignLoop, "ws-b", "exec-foreign-1",
				loopRunEventExecutionFailed, "build", "foreign failure", base.Add(2*time.Minute),
			)

			execKinds := []string{loopRunEventExecutionCompleted, loopRunEventExecutionFailed}
			cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-a",
				Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
				Kinds:       execKinds,
				Limit:       10,
			})
			if err != nil {
				t.Fatalf("ReadCursors() error = %v", err)
			}
			if got, want := cursors[looppkg.WatchEventsLoopStream], int64(2); got != want {
				t.Fatalf("loop execution cursor = %d, want %d", got, want)
			}

			events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-a",
				Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 1},
				Kinds:       execKinds,
				Limit:       10,
			})
			if err != nil {
				t.Fatalf("ReadMatches() error = %v", err)
			}
			if got, want := len(events), 1; got != want {
				t.Fatalf("events len = %d, want %d: %#v", got, want, events)
			}
			event := events[0]
			if event.Seq != 2 ||
				event.Kind != loopRunEventExecutionCompleted ||
				event.ExecutionID != "exec-local-2" ||
				event.RunID != "exec-local-2" ||
				event.LoopRunID != string(localLoop) ||
				event.WorkspaceID != "ws-a" {
				t.Fatalf("loop execution event projection = %#v", event)
			}
			if got, want := event.Payload[loopRunEventPayloadKeyNodeID], "build"; got != want {
				t.Fatalf("node_id = %v, want %q", got, want)
			}
			assertWatchEventRFC3339UTC(t, event.At)

			appendLoopExecutionWatchEventForTest(
				ctx, t, globalDB, localLoop, "ws-a", "exec-local-3",
				loopRunEventExecutionFailed, "verify", "worker crashed", base.Add(3*time.Minute),
			)
			failedEvents, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-a",
				Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 2},
				Kinds:       execKinds,
				Limit:       10,
			})
			if err != nil {
				t.Fatalf("ReadMatches(failed) error = %v", err)
			}
			if got, want := len(failedEvents), 1; got != want {
				t.Fatalf("failed events len = %d, want %d: %#v", got, want, failedEvents)
			}
			failed := failedEvents[0]
			if failed.Kind != loopRunEventExecutionFailed ||
				failed.ExecutionID != "exec-local-3" ||
				failed.Payload[watchEventsPayloadErrorKey] != "worker crashed" {
				t.Fatalf("failed loop execution event = %#v", failed)
			}
		})

	t.Run("Should apply limit per stream without starving loop events", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		base := time.Date(2026, 7, 8, 15, 0, 0, 0, time.UTC)
		job, err := globalDB.CreateJob(
			ctx,
			automationJobForTest(
				automation.AutomationScopeWorkspace,
				"watch-hot-auto",
				"ws-a",
				automation.JobSourceDynamic,
			),
		)
		if err != nil {
			t.Fatalf("CreateJob() error = %v", err)
		}
		if _, err := globalDB.CreateRun(
			ctx,
			automationRunForJob(job.ID, automation.RunCompleted, 1, base),
		); err != nil {
			t.Fatalf("CreateRun(first) error = %v", err)
		}
		if _, err := globalDB.CreateRun(
			ctx,
			automationRunForJob(job.ID, automation.RunCompleted, 1, base.Add(time.Minute)),
		); err != nil {
			t.Fatalf("CreateRun(second) error = %v", err)
		}
		loopRun := testLoopRun("watch-loop-run", base, looppkg.StatusRunning)
		loopRun.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, loopRun, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		for index := range 256 {
			if err := appendLoopRunEventWithExecutor(
				ctx,
				globalDB.db,
				loopRun.ID,
				loopRun.WorkspaceID,
				loopRunEventStatusChanged,
				map[string]string{"from": "paused", "to": "running", "status": "running"},
				base.Add(time.Duration(index+1)*time.Millisecond),
			); err != nil {
				t.Fatalf("append non-terminal loop status event %d error = %v", index, err)
			}
		}
		if err := globalDB.CompareAndSwapLoopRunStatus(
			ctx,
			loopRun.ID,
			looppkg.StatusRunning,
			looppkg.StatusDone,
			looppkg.TransitionCauseContract,
			base.Add(2*time.Minute),
		); err != nil {
			t.Fatalf("CompareAndSwapLoopRunStatus() error = %v", err)
		}
		cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams: map[string]int64{
				looppkg.WatchEventsAutomationStream: 0,
				looppkg.WatchEventsLoopStream:       0,
			},
			Kinds: []string{
				string(hookspkg.HookAutomationRunCompleted),
				"status_changed",
			},
			Limit: 1,
		})
		if err != nil {
			t.Fatalf("ReadCursors(loop stream) error = %v", err)
		}
		if cursors[looppkg.WatchEventsLoopStream] == 0 {
			t.Fatalf("loop cursor = %d, want non-zero", cursors[looppkg.WatchEventsLoopStream])
		}

		events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams: map[string]int64{
				looppkg.WatchEventsAutomationStream: 0,
				looppkg.WatchEventsLoopStream:       0,
			},
			Kinds: []string{
				string(hookspkg.HookAutomationRunCompleted),
				"status_changed",
			},
			Limit: 1,
		})
		if err != nil {
			t.Fatalf("ReadMatches() error = %v", err)
		}
		counts := watchEventCountsByStream(events)
		if got, want := counts[looppkg.WatchEventsAutomationStream], 1; got != want {
			t.Fatalf("automation stream count = %d, want %d", got, want)
		}
		if got, want := counts[looppkg.WatchEventsLoopStream], 1; got != want {
			t.Fatalf("loop stream count = %d, want %d; events=%#v", got, want, events)
		}
		for _, event := range events {
			assertWatchEventRFC3339UTC(t, event.At)
			if event.Stream == looppkg.WatchEventsLoopStream && event.Payload["to"] != string(looppkg.StatusDone) {
				t.Fatalf("loop event payload = %#v, want terminal done status", event.Payload)
			}
		}
	})

	// Invariant: loop watch positions are durable, stream-global, workspace-scoped,
	// and drawn from exactly the rows the replay reader can return.
	// Owning layer: GlobalDB watch-event reader. Canonical suite: this test.
	t.Run("Should surface loop events from a fresh run after another run advanced the cursor", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		base := time.Date(2026, 7, 8, 17, 0, 0, 0, time.UTC)
		noisy := testLoopRun("watch-loop-noisy", base, looppkg.StatusRunning)
		noisy.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, noisy, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(noisy) error = %v", err)
		}
		for index := range 8 {
			if err := appendLoopRunEventWithExecutor(
				ctx,
				globalDB.db,
				noisy.ID,
				noisy.WorkspaceID,
				loopRunEventStatusChanged,
				map[string]string{"from": "paused", "to": "running", "status": "running"},
				base.Add(time.Duration(index+1)*time.Millisecond),
			); err != nil {
				t.Fatalf("append noisy status event %d error = %v", index, err)
			}
		}
		if err := globalDB.CompareAndSwapLoopRunStatus(
			ctx,
			noisy.ID,
			looppkg.StatusRunning,
			looppkg.StatusDone,
			looppkg.TransitionCauseContract,
			base.Add(time.Minute),
		); err != nil {
			t.Fatalf("CompareAndSwapLoopRunStatus(noisy) error = %v", err)
		}
		cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{"status_changed"},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(after noisy) error = %v", err)
		}
		armedCursor := cursors[looppkg.WatchEventsLoopStream]
		if armedCursor == 0 {
			t.Fatal("armed loop cursor = 0, want non-zero")
		}

		fresh := testLoopRun("watch-loop-fresh", base.Add(2*time.Minute), looppkg.StatusRunning)
		fresh.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, fresh, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(fresh) error = %v", err)
		}
		if err := globalDB.CompareAndSwapLoopRunStatus(
			ctx,
			fresh.ID,
			looppkg.StatusRunning,
			looppkg.StatusDone,
			looppkg.TransitionCauseContract,
			base.Add(3*time.Minute),
		); err != nil {
			t.Fatalf("CompareAndSwapLoopRunStatus(fresh) error = %v", err)
		}
		noisyMaxSeq := maxLoopRunEventSeqForTest(ctx, t, globalDB, noisy.ID)
		freshMaxSeq := maxLoopRunEventSeqForTest(ctx, t, globalDB, fresh.ID)
		if freshMaxSeq >= noisyMaxSeq {
			t.Fatalf(
				"fresh per-run seq = %d, want below noisy maximum %d so a per-run cursor would hide it",
				freshMaxSeq,
				noisyMaxSeq,
			)
		}

		events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: armedCursor},
			Kinds:       []string{"status_changed"},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(after fresh terminal) error = %v", err)
		}
		terminalSeen := false
		for _, event := range events {
			if event.LoopRunID == string(fresh.ID) && event.Payload["to"] == string(looppkg.StatusDone) {
				terminalSeen = true
			}
			if event.Seq <= armedCursor {
				t.Fatalf("loop event seq = %d, want > armed cursor %d: %#v", event.Seq, armedCursor, event)
			}
		}
		if !terminalSeen {
			t.Fatalf("fresh terminal event missing after armed cursor %d: %#v", armedCursor, events)
		}
		refreshed, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{"status_changed"},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(after fresh) error = %v", err)
		}
		if got := refreshed[looppkg.WatchEventsLoopStream]; got <= armedCursor {
			t.Fatalf("loop cursor after fresh terminal = %d, want > %d", got, armedCursor)
		}
	})

	t.Run("Should never reuse a delivered loop cursor after deleting the latest event", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		base := time.Date(2026, 7, 8, 17, 30, 0, 0, time.UTC)
		first := testLoopRun("watch-loop-delete-first", base, looppkg.StatusRunning)
		first.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, first, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(first) error = %v", err)
		}
		second := testLoopRun("watch-loop-delete-second", base.Add(time.Minute), looppkg.StatusRunning)
		second.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, second, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(second) error = %v", err)
		}
		if err := appendLoopRunEventWithExecutor(
			ctx,
			globalDB.db,
			first.ID,
			first.WorkspaceID,
			loopRunEventStatusChanged,
			map[string]string{"from": "running", "to": "done", "status": "done"},
			base.Add(2*time.Minute),
		); err != nil {
			t.Fatalf("append first terminal event error = %v", err)
		}
		cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(first terminal) error = %v", err)
		}
		deliveredCursor := cursors[looppkg.WatchEventsLoopStream]
		if deliveredCursor == 0 {
			t.Fatal("delivered loop cursor = 0, want durable position")
		}
		firstTerminalSeq := maxLoopRunEventSeqForTest(ctx, t, globalDB, first.ID)
		result, err := globalDB.db.ExecContext(
			ctx,
			`DELETE FROM loop_run_events WHERE loop_run_id = ? AND seq = ?`,
			first.ID,
			firstTerminalSeq,
		)
		if err != nil {
			t.Fatalf("delete first terminal event error = %v", err)
		}
		deleted, err := result.RowsAffected()
		if err != nil {
			t.Fatalf("delete first terminal RowsAffected error = %v", err)
		}
		if got, want := deleted, int64(1); got != want {
			t.Fatalf("deleted terminal rows = %d, want %d", got, want)
		}
		if err := appendLoopRunEventWithExecutor(
			ctx,
			globalDB.db,
			second.ID,
			second.WorkspaceID,
			loopRunEventStatusChanged,
			map[string]string{"from": "running", "to": "done", "status": "done"},
			base.Add(3*time.Minute),
		); err != nil {
			t.Fatalf("append second terminal event error = %v", err)
		}

		events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: deliveredCursor},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(after deletion) error = %v", err)
		}
		if got, want := len(events), 1; got != want || events[0].LoopRunID != string(second.ID) {
			t.Fatalf("events after deleted cursor = %#v, want second run %q", events, second.ID)
		}
		if events[0].Seq <= deliveredCursor {
			t.Fatalf("second cursor = %d, want > delivered cursor %d", events[0].Seq, deliveredCursor)
		}
	})

	t.Run("Should page loop rows without gaps after the limit", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		base := time.Date(2026, 7, 8, 17, 35, 0, 0, time.UTC)
		for index := range 5 {
			run := testLoopRun(
				fmt.Sprintf("watch-loop-page-%d", index),
				base.Add(time.Duration(index)*time.Minute),
				looppkg.StatusRunning,
			)
			run.WorkspaceID = "ws-a"
			if _, err := globalDB.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
				t.Fatalf("CreateLoopRunForStart(%d) error = %v", index, err)
			}
			if err := globalDB.CompareAndSwapLoopRunStatus(
				ctx,
				run.ID,
				looppkg.StatusRunning,
				looppkg.StatusDone,
				looppkg.TransitionCauseContract,
				base.Add(time.Duration(index)*time.Minute+time.Second),
			); err != nil {
				t.Fatalf("CompareAndSwapLoopRunStatus(%d) error = %v", index, err)
			}
		}
		cursor := int64(0)
		seen := make([]looppkg.WatchEvent, 0, 5)
		for page := range 3 {
			events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-a",
				Streams:     map[string]int64{looppkg.WatchEventsLoopStream: cursor},
				Kinds:       []string{loopRunEventStatusChanged},
				Limit:       2,
			})
			if err != nil {
				t.Fatalf("ReadMatches(page %d) error = %v", page, err)
			}
			wantPageSize := 2
			if page == 2 {
				wantPageSize = 1
			}
			if got := len(events); got != wantPageSize {
				t.Fatalf("page %d rows = %d, want %d: %#v", page, got, wantPageSize, events)
			}
			for _, event := range events {
				if event.Seq <= cursor {
					t.Fatalf("page %d cursor = %d after %d", page, event.Seq, cursor)
				}
				cursor = event.Seq
			}
			seen = append(seen, events...)
		}
		if got, want := len(seen), 5; got != want {
			t.Fatalf("paged rows = %d, want %d", got, want)
		}
		current, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       2,
		})
		if err != nil {
			t.Fatalf("ReadCursors(after pages) error = %v", err)
		}
		if got, want := current[looppkg.WatchEventsLoopStream], cursor; got != want {
			t.Fatalf("current cursor = %d, want last paged cursor %d", got, want)
		}
	})

	t.Run("Should keep loop cursor quiet for nonterminal-only rows", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		base := time.Date(2026, 7, 8, 17, 40, 0, 0, time.UTC)
		run := testLoopRun("watch-loop-nonterminal", base, looppkg.StatusRunning)
		run.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		query := looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		}
		before, err := globalDB.ReadCursors(ctx, query)
		if err != nil {
			t.Fatalf("ReadCursors(before nonterminal) error = %v", err)
		}
		if err := appendLoopRunEventWithExecutor(
			ctx,
			globalDB.db,
			run.ID,
			run.WorkspaceID,
			loopRunEventStatusChanged,
			map[string]string{"from": "paused", "to": "running", "status": "running"},
			base.Add(time.Minute),
		); err != nil {
			t.Fatalf("append nonterminal event error = %v", err)
		}
		after, err := globalDB.ReadCursors(ctx, query)
		if err != nil {
			t.Fatalf("ReadCursors(after nonterminal) error = %v", err)
		}
		if got, want := after[looppkg.WatchEventsLoopStream], before[looppkg.WatchEventsLoopStream]; got != want {
			t.Fatalf("cursor after nonterminal row = %d, want unchanged %d", got, want)
		}
		query.Streams[looppkg.WatchEventsLoopStream] = before[looppkg.WatchEventsLoopStream]
		events, err := globalDB.ReadMatches(ctx, query)
		if err != nil {
			t.Fatalf("ReadMatches(after nonterminal) error = %v", err)
		}
		if len(events) != 0 {
			t.Fatalf("nonterminal matches = %#v, want none", events)
		}
	})

	t.Run("Should keep loop cursor quiet for orphan rows", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		query := looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		}
		before, err := globalDB.ReadCursors(ctx, query)
		if err != nil {
			t.Fatalf("ReadCursors(before orphan) error = %v", err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			`INSERT INTO loop_run_events (
				id, loop_run_id, workspace_id, seq, kind, payload_json, at
			) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			"watch-loop-orphan-event",
			"watch-loop-missing-run",
			"ws-a",
			1,
			loopRunEventStatusChanged,
			`{"from":"running","to":"done","status":"done"}`,
			store.FormatTimestamp(time.Date(2026, 7, 8, 17, 50, 0, 0, time.UTC)),
		); err != nil {
			t.Fatalf("insert orphan loop event error = %v", err)
		}
		after, err := globalDB.ReadCursors(ctx, query)
		if err != nil {
			t.Fatalf("ReadCursors(after orphan) error = %v", err)
		}
		if got, want := after[looppkg.WatchEventsLoopStream], before[looppkg.WatchEventsLoopStream]; got != want {
			t.Fatalf("cursor after orphan row = %d, want unchanged %d", got, want)
		}
		query.Streams[looppkg.WatchEventsLoopStream] = before[looppkg.WatchEventsLoopStream]
		events, err := globalDB.ReadMatches(ctx, query)
		if err != nil {
			t.Fatalf("ReadMatches(after orphan) error = %v", err)
		}
		if len(events) != 0 {
			t.Fatalf("orphan matches = %#v, want none", events)
		}
	})

	t.Run("Should read the User scope of one profile for an empty workspace", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		at := time.Date(2026, 7, 8, 18, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		registerUserWatchSessionForTest(ctx, t, globalDB, "sess-watch-user")
		registerWatchSessionForTest(ctx, t, globalDB, "sess-watch-project", "ws-a", "coder")
		streams := map[string]int64{looppkg.WatchEventsLoopStream: 0}
		for _, sessionID := range []string{"sess-watch-user", "sess-watch-project"} {
			appendSessionWatchEventForTest(ctx, t, globalDB, sessionID, store.SessionEvent{
				TurnID: "turn-scope", Type: "agent_message", AgentName: "coder",
				Content: `{"text":"update"}`, Timestamp: at,
			})
			streams[looppkg.WatchEventsSessionStreamForSession(sessionID)] = 0
		}
		for _, seed := range []struct {
			id        string
			workspace looppkg.WorkspaceID
		}{{"watch-loop-user", ""}, {"watch-loop-project", "ws-a"}} {
			run := testLoopRun(seed.id, at, looppkg.StatusRunning)
			run.WorkspaceID = seed.workspace
			if _, err := globalDB.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
				t.Fatalf("CreateLoopRunForStart(%s) error = %v", seed.id, err)
			}
			if err := globalDB.CompareAndSwapLoopRunStatus(
				ctx, run.ID, looppkg.StatusRunning, looppkg.StatusDone,
				looppkg.TransitionCauseContract, at.Add(time.Minute),
			); err != nil {
				t.Fatalf("CompareAndSwapLoopRunStatus(%s) error = %v", seed.id, err)
			}
		}
		query := looppkg.WatchEventsQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			Streams:   streams,
			Kinds:     []string{loopRunEventStatusChanged, string(hookspkg.HookEventPostRecord)},
			Limit:     10,
		}

		events, err := globalDB.ReadMatches(ctx, query)
		if err != nil {
			t.Fatalf("ReadMatches(User scope) error = %v", err)
		}
		if len(events) != 2 {
			t.Fatalf("User scope events = %#v, want one run and one session event", events)
		}
		for _, event := range events {
			if event.WorkspaceID != "" ||
				(event.LoopRunID != "watch-loop-user" && event.SessionID != "sess-watch-user") {
				t.Fatalf("User scope event = %#v, want only User owners", event)
			}
		}
		cursors, err := globalDB.ReadCursors(ctx, query)
		if err != nil {
			t.Fatalf("ReadCursors(User scope) error = %v", err)
		}
		if cursors[looppkg.WatchEventsSessionStreamForSession("sess-watch-user")] != 1 ||
			cursors[looppkg.WatchEventsSessionStreamForSession("sess-watch-project")] != 0 {
			t.Fatalf("User scope cursors = %#v, want only the User session position", cursors)
		}

		query.ReadScope = store.ReadScope{ProfileID: "another-profile"}
		events, err = globalDB.ReadMatches(ctx, query)
		if err != nil || len(events) != 0 {
			t.Fatalf("ReadMatches(another profile) = %#v, %v, want no events", events, err)
		}
		query.ReadScope = store.ReadScope{AllProfiles: true}
		if _, err := globalDB.ReadMatches(ctx, query); !errors.Is(err, looppkg.ErrValidation) {
			t.Fatalf("ReadMatches(all profiles, no workspace) error = %v, want ErrValidation", err)
		}
	})

	t.Run("Should scope loop cursors and matches to the requested workspace", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a", "ws-b")
		base := time.Date(2026, 7, 8, 16, 0, 0, 0, time.UTC)
		firstLocal := testLoopRun("watch-loop-local-first", base, looppkg.StatusRunning)
		firstLocal.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, firstLocal, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(first local) error = %v", err)
		}
		if err := globalDB.CompareAndSwapLoopRunStatus(
			ctx,
			firstLocal.ID,
			looppkg.StatusRunning,
			looppkg.StatusDone,
			looppkg.TransitionCauseContract,
			base.Add(time.Minute),
		); err != nil {
			t.Fatalf("CompareAndSwapLoopRunStatus(first local) error = %v", err)
		}
		foreign := testLoopRun("watch-loop-foreign", base.Add(2*time.Minute), looppkg.StatusRunning)
		foreign.WorkspaceID = "ws-b"
		if _, err := globalDB.CreateLoopRunForStart(ctx, foreign, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(foreign) error = %v", err)
		}
		if err := globalDB.CompareAndSwapLoopRunStatus(
			ctx,
			foreign.ID,
			looppkg.StatusRunning,
			looppkg.StatusDone,
			looppkg.TransitionCauseContract,
			base.Add(3*time.Minute),
		); err != nil {
			t.Fatalf("CompareAndSwapLoopRunStatus(foreign) error = %v", err)
		}
		secondLocal := testLoopRun("watch-loop-local-second", base.Add(4*time.Minute), looppkg.StatusRunning)
		secondLocal.WorkspaceID = "ws-a"
		if _, err := globalDB.CreateLoopRunForStart(ctx, secondLocal, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(second local) error = %v", err)
		}
		if err := globalDB.CompareAndSwapLoopRunStatus(
			ctx,
			secondLocal.ID,
			looppkg.StatusRunning,
			looppkg.StatusDone,
			looppkg.TransitionCauseContract,
			base.Add(5*time.Minute),
		); err != nil {
			t.Fatalf("CompareAndSwapLoopRunStatus(second local) error = %v", err)
		}

		events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{"status_changed"},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(loop workspace) error = %v", err)
		}
		if got, want := len(events), 2; got != want {
			t.Fatalf("loop events len = %d, want %d: %#v", got, want, events)
		}
		if got := events[0]; got.WorkspaceID != "ws-a" || got.LoopRunID != string(firstLocal.ID) {
			t.Fatalf("first loop event = %#v, want first local workspace/run", got)
		}
		if got := events[1]; got.WorkspaceID != "ws-a" || got.LoopRunID != string(secondLocal.ID) {
			t.Fatalf("second loop event = %#v, want second local workspace/run", got)
		}
		cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{"status_changed"},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(loop workspace) error = %v", err)
		}
		if got, want := cursors[looppkg.WatchEventsLoopStream], events[1].Seq; got != want {
			t.Fatalf("loop cursor = %d, want latest local terminal seq %d", got, want)
		}
		afterFirst, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: events[0].Seq},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(after first local) error = %v", err)
		}
		if got, want := len(afterFirst), 1; got != want || afterFirst[0].LoopRunID != string(secondLocal.ID) {
			t.Fatalf("events after first local = %#v, want second local only", afterFirst)
		}
	})

	t.Run("Should read automation terminal rows with join-scoped workspace projection", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a", "ws-b")
		jobA, err := globalDB.CreateJob(
			ctx,
			automationJobForTest(
				automation.AutomationScopeWorkspace,
				"watch-auto-a",
				"ws-a",
				automation.JobSourceDynamic,
			),
		)
		if err != nil {
			t.Fatalf("CreateJob(ws-a) error = %v", err)
		}
		jobB, err := globalDB.CreateJob(
			ctx,
			automationJobForTest(
				automation.AutomationScopeWorkspace,
				"watch-auto-b",
				"ws-b",
				automation.JobSourceDynamic,
			),
		)
		if err != nil {
			t.Fatalf("CreateJob(ws-b) error = %v", err)
		}
		base := time.Date(2026, 7, 8, 20, 0, 0, 0, time.UTC)
		runningSeed := automationRunForJob(jobA.ID, automation.RunRunning, 1, base)
		runningSeed.EndedAt = nil
		running, err := globalDB.CreateRun(ctx, runningSeed)
		if err != nil {
			t.Fatalf("CreateRun(running) error = %v", err)
		}
		if _, err := globalDB.CreateRun(
			ctx,
			automationRunForJob(jobA.ID, automation.RunCompleted, 1, base.Add(time.Minute)),
		); err != nil {
			t.Fatalf("CreateRun(seed completed) error = %v", err)
		}
		cursorBefore, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsAutomationStream: 0},
			Kinds:       []string{string(hookspkg.HookAutomationRunCompleted)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(before terminal) error = %v", err)
		}
		running.Status = automation.RunCompleted
		running.SessionID = "sess-auto-watch"
		running.EndedAt = new(base.Add(3 * time.Minute))
		updated, err := globalDB.UpdateRun(ctx, running)
		if err != nil {
			t.Fatalf("UpdateRun(terminal) error = %v", err)
		}
		if _, err := globalDB.CreateRun(
			ctx,
			automationRunForJob(jobB.ID, automation.RunCompleted, 1, base.Add(4*time.Minute)),
		); err != nil {
			t.Fatalf("CreateRun(foreign completed) error = %v", err)
		}

		events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams: map[string]int64{
				looppkg.WatchEventsAutomationStream: cursorBefore[looppkg.WatchEventsAutomationStream],
			},
			Kinds: []string{string(hookspkg.HookAutomationRunCompleted)},
			Limit: 10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(automation) error = %v", err)
		}
		if got, want := len(events), 1; got != want {
			t.Fatalf("automation events len = %d, want %d: %#v", got, want, events)
		}
		event := events[0]
		if event.RunID != updated.ID || event.WorkspaceID != "ws-a" ||
			event.Seq <= cursorBefore[looppkg.WatchEventsAutomationStream] {
			t.Fatalf(
				"automation event projection = %#v, cursorBefore=%d",
				event,
				cursorBefore[looppkg.WatchEventsAutomationStream],
			)
		}
		if got, want := event.Payload[watchEventsPayloadJobIDKey], jobA.ID; got != want {
			t.Fatalf("automation job_id = %v, want %q", got, want)
		}
		if got, want := event.Payload[watchEventsPayloadDurationMSKey], (3 * time.Minute).Milliseconds(); got != want {
			t.Fatalf("automation duration_ms = %v, want %d", got, want)
		}
		assertWatchEventRFC3339UTC(t, event.At)

		failedJob := automationJobForTest(
			automation.AutomationScopeWorkspace,
			"watch-auto-failed",
			"ws-a",
			automation.JobSourceDynamic,
		)
		failedJob.Retry = automation.DefaultBackoffRetryConfig()
		createdFailedJob, err := globalDB.CreateJob(ctx, failedJob)
		if err != nil {
			t.Fatalf("CreateJob(failed automation) error = %v", err)
		}
		failedRun := automationRunForJob(createdFailedJob.ID, automation.RunFailed, 1, base.Add(5*time.Minute))
		failedRun.SessionID = "sess-auto-failed"
		failedRun.Error = "agent crashed"
		failed, err := globalDB.CreateRun(ctx, failedRun)
		if err != nil {
			t.Fatalf("CreateRun(failed automation) error = %v", err)
		}

		failedEvents, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsAutomationStream: 0},
			Kinds:       []string{string(hookspkg.HookAutomationRunFailed)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(automation failed) error = %v", err)
		}
		if got, want := len(failedEvents), 1; got != want {
			t.Fatalf("automation failed events len = %d, want %d: %#v", got, want, failedEvents)
		}
		failedEvent := failedEvents[0]
		if failedEvent.Kind != string(hookspkg.HookAutomationRunFailed) || failedEvent.RunID != failed.ID {
			t.Fatalf("automation failed event = %#v", failedEvent)
		}
		if got, want := failedEvent.Payload[watchEventsPayloadWillRetryKey], true; got != want {
			t.Fatalf("automation will_retry = %v, want %t", got, want)
		}
		if got, want := failedEvent.Payload[watchEventsPayloadErrorKey], "agent crashed"; got != want {
			t.Fatalf("automation error = %v, want %q", got, want)
		}
	})

	t.Run("Should preserve automation terminal events across run deletion and sequence reuse", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		job, err := globalDB.CreateJob(
			ctx,
			automationJobForTest(
				automation.AutomationScopeWorkspace,
				"watch-auto-durable-sequence",
				"ws-a",
				automation.JobSourceDynamic,
			),
		)
		if err != nil {
			t.Fatalf("CreateJob() error = %v", err)
		}
		base := time.Date(2026, 7, 8, 20, 20, 0, 0, time.UTC)
		first, err := globalDB.CreateRun(
			ctx,
			automationRunForJob(job.ID, automation.RunCompleted, 1, base),
		)
		if err != nil {
			t.Fatalf("CreateRun(first terminal) error = %v", err)
		}
		cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsAutomationStream: 0},
			Kinds:       []string{string(hookspkg.HookAutomationRunCompleted)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(first terminal) error = %v", err)
		}
		firstCursor := cursors[looppkg.WatchEventsAutomationStream]
		if firstCursor == 0 {
			t.Fatal("first automation cursor = 0, want durable sequence")
		}
		if err := globalDB.DeleteRun(ctx, first.ID); err != nil {
			t.Fatalf("DeleteRun(first terminal) error = %v", err)
		}
		preserved, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsAutomationStream: 0},
			Kinds:       []string{string(hookspkg.HookAutomationRunCompleted)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(after delete) error = %v", err)
		}
		if got, want := len(preserved), 1; got != want || preserved[0].RunID != first.ID {
			t.Fatalf("preserved automation events = %#v, want run %q", preserved, first.ID)
		}

		second, err := globalDB.CreateRun(
			ctx,
			automationRunForJob(job.ID, automation.RunCompleted, 1, base.Add(time.Minute)),
		)
		if err != nil {
			t.Fatalf("CreateRun(second terminal) error = %v", err)
		}
		resumed, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsAutomationStream: firstCursor},
			Kinds:       []string{string(hookspkg.HookAutomationRunCompleted)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(after sequence cursor) error = %v", err)
		}
		if got, want := len(resumed), 1; got != want || resumed[0].RunID != second.ID {
			t.Fatalf("resumed automation events = %#v, want run %q", resumed, second.ID)
		}
		if resumed[0].Seq <= firstCursor {
			t.Fatalf("second automation seq = %d, want > %d", resumed[0].Seq, firstCursor)
		}
	})

	t.Run("Should surface malformed automation retry metadata", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		job := automationJobForTest(
			automation.AutomationScopeWorkspace,
			"watch-auto-malformed-retry",
			"ws-a",
			automation.JobSourceDynamic,
		)
		job.Retry = automation.DefaultBackoffRetryConfig()
		createdJob, err := globalDB.CreateJob(ctx, job)
		if err != nil {
			t.Fatalf("CreateJob() error = %v", err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			`UPDATE automation_jobs SET retry = '{' WHERE id = ?`,
			createdJob.ID,
		); err != nil {
			t.Fatalf("corrupt automation retry error = %v", err)
		}
		if _, err := globalDB.CreateRun(
			ctx,
			automationRunForJob(
				createdJob.ID,
				automation.RunFailed,
				1,
				time.Date(2026, 7, 8, 20, 25, 0, 0, time.UTC),
			),
		); err != nil {
			t.Fatalf("CreateRun(failed) error = %v", err)
		}

		_, err = globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsAutomationStream: 0},
			Kinds:       []string{string(hookspkg.HookAutomationRunFailed)},
			Limit:       10,
		})
		if err == nil || !strings.Contains(err.Error(), "automation.watch_events.retry") {
			t.Fatalf("ReadMatches(malformed retry) error = %v, want retry decode context", err)
		}
	})

	t.Run("Should replay coordinator observe rows monotonically across restart", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 9, 9, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a", "ws-b")
		appendCoordinatorWatchSummaryForTest(
			ctx,
			t,
			globalDB,
			hookspkg.HookCoordinatorStopped,
			"ws-a",
			"coord-a-before",
			now,
		)
		cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsObserveStream: 0},
			Kinds:       []string{string(hookspkg.HookCoordinatorStopped)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(coordinator before restart) error = %v", err)
		}
		cursor := cursors[looppkg.WatchEventsObserveStream]
		if cursor == 0 {
			t.Fatal("coordinator observe cursor = 0, want rowid anchor")
		}
		path := globalDB.path
		if err := globalDB.Close(ctx); err != nil {
			t.Fatalf("Close(globalDB before restart) error = %v", err)
		}
		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(restart) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(reopened) error = %v", err)
			}
		})
		appendCoordinatorWatchSummaryForTest(
			ctx,
			t,
			reopened,
			hookspkg.HookCoordinatorStopped,
			"ws-a",
			"coord-a-after",
			now.Add(time.Second),
		)
		appendCoordinatorWatchSummaryForTest(
			ctx,
			t,
			reopened,
			hookspkg.HookCoordinatorStopped,
			"ws-b",
			"coord-b-after",
			now.Add(2*time.Second),
		)

		events, err := reopened.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsObserveStream: cursor},
			Kinds:       []string{string(hookspkg.HookCoordinatorStopped)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(coordinator after restart) error = %v", err)
		}
		if got, want := len(events), 1; got != want {
			t.Fatalf("coordinator events len = %d, want %d: %#v", got, want, events)
		}
		event := events[0]
		if event.Seq <= cursor ||
			event.Kind != string(hookspkg.HookCoordinatorStopped) ||
			event.Stream != looppkg.WatchEventsObserveStream ||
			event.WorkspaceID != "ws-a" ||
			event.SessionID != "coord-a-after" {
			t.Fatalf("coordinator event = %#v, want ws-a row after restart", event)
		}
		if got, want := event.Payload[watchEventsPayloadCoordinatorSessionIDKey], "coord-a-after"; got != want {
			t.Fatalf("coordinator_session_id = %v, want %q", got, want)
		}
		assertWatchEventRFC3339UTC(t, event.At)
	})

	t.Run("Should read session post-record rows without exposing content", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 9, 10, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a", "ws-b")
		registerWatchSessionForTest(ctx, t, globalDB, "sess-watch-a", "ws-a", "coder")
		registerWatchSessionForTest(ctx, t, globalDB, "sess-watch-b", "ws-b", "reviewer")
		appendSessionWatchEventForTest(
			ctx,
			t,
			globalDB,
			"sess-watch-a",
			store.SessionEvent{
				TurnID:    "turn-target-1",
				Type:      "agent_message",
				AgentName: "coder",
				Content:   `{"text":"do not leak target content"}`,
				Timestamp: now,
			},
		)
		appendSessionWatchEventForTest(
			ctx,
			t,
			globalDB,
			"sess-watch-b",
			store.SessionEvent{
				TurnID:    "turn-foreign-1",
				Type:      "agent_message",
				AgentName: "reviewer",
				Content:   `{"text":"do not leak foreign content"}`,
				Timestamp: now.Add(time.Second),
			},
		)
		stream := looppkg.WatchEventsSessionStreamForSession("sess-watch-a")
		cursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{stream: 0},
			Kinds:       []string{string(hookspkg.HookEventPostRecord)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadCursors(event.post_record) error = %v", err)
		}
		if got, want := cursors[stream], int64(1); got != want {
			t.Fatalf("session cursor = %d, want %d", got, want)
		}
		events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{stream: 0},
			Kinds:       []string{string(hookspkg.HookEventPostRecord)},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(event.post_record) error = %v", err)
		}
		if got, want := len(events), 1; got != want {
			t.Fatalf("session events len = %d, want %d: %#v", got, want, events)
		}
		event := events[0]
		if event.Kind != string(hookspkg.HookEventPostRecord) ||
			event.Stream != stream ||
			event.SessionID != "sess-watch-a" ||
			event.WorkspaceID != "ws-a" ||
			event.Seq != 1 {
			t.Fatalf("session event = %#v, want target session metadata", event)
		}
		if got, want := event.Payload[watchEventsPayloadRecordTypeKey], "agent_message"; got != want {
			t.Fatalf("record_type = %v, want %q", got, want)
		}
		if got, want := event.Payload[watchEventsPayloadTurnIDKey], "turn-target-1"; got != want {
			t.Fatalf("turn_id = %v, want %q", got, want)
		}
		if _, ok := event.Payload["content"]; ok {
			t.Fatalf("event.post_record payload leaked content field: %#v", event.Payload)
		}
		encoded, err := json.Marshal(event)
		if err != nil {
			t.Fatalf("Marshal(event) error = %v", err)
		}
		if strings.Contains(string(encoded), "do not leak") || strings.Contains(string(encoded), "content") {
			t.Fatalf("event.post_record encoded event leaked content: %s", encoded)
		}
	})

	t.Run("Should page session rows from the first row after the cursor", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 9, 10, 10, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		registerWatchSessionForTest(ctx, t, globalDB, "sess-watch-page", "ws-a", "coder")
		for index := range 3 {
			appendSessionWatchEventForTest(ctx, t, globalDB, "sess-watch-page", store.SessionEvent{
				TurnID: fmt.Sprintf("turn-%d", index), Type: "agent_message", AgentName: "coder",
				Content: `{"text":"update"}`, Timestamp: now.Add(time.Duration(index) * time.Second),
			})
		}
		stream := looppkg.WatchEventsSessionStreamForSession("sess-watch-page")
		events, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{stream: 0},
			Kinds:       []string{string(hookspkg.HookEventPostRecord)},
			Limit:       2,
		})
		if err != nil {
			t.Fatalf("ReadMatches(session page) error = %v", err)
		}
		if len(events) != 2 || events[0].Seq != 1 || events[1].Seq != 2 {
			t.Fatalf("session page = %#v, want the rows 1 and 2", events)
		}
	})

	t.Run("Should exclude rows older than the lower time limit on every stream", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		since := time.Date(2026, 7, 9, 11, 0, 0, 0, time.UTC)
		old := since.Add(-time.Second)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		loopRunID := seedTargetLoopRunForWatchTest(
			ctx, t, globalDB, "watch-since-loop", "ws-a", store.DefaultProfileID, old,
		)
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, loopRunID, "ws-a", "exec-old", loopRunEventExecutionCompleted, "build", "", old,
		)
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, loopRunID, "ws-a", "exec-new", loopRunEventExecutionCompleted, "build", "", since,
		)
		job, err := globalDB.CreateJob(ctx, automationJobForTest(
			automation.AutomationScopeWorkspace, "watch-since-auto", "ws-a", automation.JobSourceDynamic,
		))
		if err != nil {
			t.Fatalf("CreateJob() error = %v", err)
		}
		for _, startedAt := range []time.Time{since.Add(-time.Hour), since} {
			if _, err := globalDB.CreateRun(
				ctx, automationRunForJob(job.ID, automation.RunCompleted, 1, startedAt),
			); err != nil {
				t.Fatalf("CreateRun(%s) error = %v", startedAt, err)
			}
		}
		registerWatchSessionForTest(ctx, t, globalDB, "sess-watch-since", "ws-a", "coder")
		for _, at := range []time.Time{old, since} {
			appendCoordinatorWatchSummaryForTest(
				ctx, t, globalDB, hookspkg.HookCoordinatorStopped, "ws-a", "coord-since", at,
			)
			appendSessionWatchEventForTest(ctx, t, globalDB, "sess-watch-since", store.SessionEvent{
				TurnID: "turn-since", Type: "agent_message", AgentName: "coder",
				Content: `{"text":"update"}`, Timestamp: at,
			})
		}
		query := looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams: map[string]int64{
				looppkg.WatchEventsLoopStream:                                  0,
				looppkg.WatchEventsAutomationStream:                            0,
				looppkg.WatchEventsObserveStream:                               0,
				looppkg.WatchEventsSessionStreamForSession("sess-watch-since"): 0,
			},
			Kinds: []string{
				loopRunEventExecutionCompleted,
				string(hookspkg.HookAutomationRunCompleted),
				string(hookspkg.HookCoordinatorStopped),
				string(hookspkg.HookEventPostRecord),
			},
			Limit: 10,
		}
		for _, tc := range []struct {
			name  string
			since time.Time
			want  int
		}{
			{"without a limit", time.Time{}, 2},
			{"with a limit", since, 1},
		} {
			query.Since = tc.since
			events, err := globalDB.ReadMatches(ctx, query)
			if err != nil {
				t.Fatalf("ReadMatches(%s) error = %v", tc.name, err)
			}
			counts := watchEventCountsByStream(events)
			for stream := range query.Streams {
				if got := counts[stream]; got != tc.want {
					t.Fatalf("%s: %s rows = %d, want %d: %#v", tc.name, stream, got, tc.want, events)
				}
			}
		}
	})
}

// Invariant: watch-event cursors and matches never cross profile boundaries,
// even when both owners share one workspace and the underlying sequence is global.
// Owning layer: GlobalDB watch-event reader. Canonical suite: this file.
func TestGlobalDBWatchEventsProfileIsolation(t *testing.T) {
	t.Run("Should isolate cursors and matches across profile-owned streams", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 8, 23, 18, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		const marketingProfileID = "01JPROFILEWATCHMARKETING00"
		if _, err := globalDB.db.ExecContext(
			ctx,
			`INSERT INTO profiles (id, name, color, icon, state, created_at)
		 VALUES (?, 'marketing', '#E8572A', 'briefcase', 'active', ?)`,
			marketingProfileID,
			store.FormatTimestamp(now),
		); err != nil {
			t.Fatalf("insert marketing profile error = %v", err)
		}
		defaultScope := store.ReadScope{ProfileID: store.DefaultProfileID}
		marketingScope := store.ReadScope{ProfileID: marketingProfileID}

		defaultLoop := testLoopRun("watch-profile-loop-default", now, looppkg.StatusRunning)
		defaultLoop.WorkspaceID = "ws-a"
		marketingLoop := testLoopRun("watch-profile-loop-marketing", now.Add(time.Second), looppkg.StatusRunning)
		marketingLoop.ProfileID = marketingProfileID
		marketingLoop.WorkspaceID = "ws-a"
		for _, loopRun := range []looppkg.Run{defaultLoop, marketingLoop} {
			if _, err := globalDB.CreateLoopRunForStart(ctx, loopRun, dsl.ConcurrencyAllow); err != nil {
				t.Fatalf("CreateLoopRunForStart(%s) error = %v", loopRun.ID, err)
			}
			if err := globalDB.CompareAndSwapLoopRunStatus(
				ctx, loopRun.ID, looppkg.StatusRunning, looppkg.StatusDone,
				looppkg.TransitionCauseContract, now.Add(2*time.Second),
			); err != nil {
				t.Fatalf("CompareAndSwapLoopRunStatus(%s) error = %v", loopRun.ID, err)
			}
		}
		assertProfileWatchEventsForTest(ctx, t, globalDB, defaultScope, looppkg.WatchEventsLoopStream,
			[]string{loopRunEventStatusChanged},
			func(event looppkg.WatchEvent) bool { return event.LoopRunID == string(defaultLoop.ID) })
		assertProfileWatchEventsForTest(ctx, t, globalDB, marketingScope, looppkg.WatchEventsLoopStream,
			[]string{loopRunEventStatusChanged},
			func(event looppkg.WatchEvent) bool { return event.LoopRunID == string(marketingLoop.ID) })

		defaultJob := automationJobForTest(
			automation.AutomationScopeWorkspace, "watch-profile-job-default", "ws-a", automation.JobSourceDynamic,
		)
		marketingJob := automationJobForTest(
			automation.AutomationScopeWorkspace, "watch-profile-job-marketing", "ws-a", automation.JobSourceDynamic,
		)
		marketingJob.ProfileID = marketingProfileID
		createdDefaultJob, err := globalDB.CreateJob(ctx, defaultJob)
		if err != nil {
			t.Fatalf("CreateJob(default) error = %v", err)
		}
		createdMarketingJob, err := globalDB.CreateJob(ctx, marketingJob)
		if err != nil {
			t.Fatalf("CreateJob(marketing) error = %v", err)
		}
		defaultRun, err := globalDB.CreateRun(
			ctx, automationRunForJob(createdDefaultJob.ID, automation.RunCompleted, 1, now.Add(3*time.Second)),
		)
		if err != nil {
			t.Fatalf("CreateRun(default) error = %v", err)
		}
		marketingRun, err := globalDB.CreateRun(
			ctx, automationRunForJob(createdMarketingJob.ID, automation.RunCompleted, 1, now.Add(4*time.Second)),
		)
		if err != nil {
			t.Fatalf("CreateRun(marketing) error = %v", err)
		}
		assertProfileWatchEventsForTest(ctx, t, globalDB, defaultScope, looppkg.WatchEventsAutomationStream,
			[]string{string(hookspkg.HookAutomationRunCompleted)},
			func(event looppkg.WatchEvent) bool { return event.RunID == defaultRun.ID })
		assertProfileWatchEventsForTest(ctx, t, globalDB, marketingScope, looppkg.WatchEventsAutomationStream,
			[]string{string(hookspkg.HookAutomationRunCompleted)},
			func(event looppkg.WatchEvent) bool { return event.RunID == marketingRun.ID })

		for _, summary := range []EventSummary{
			{ProfileID: store.DefaultProfileID,
				SessionID:   "watch-profile-observe-default",
				WorkspaceID: "ws-a", Type: "profile.observe", AgentName: "coder",
				Outcome: "info", Timestamp: now.Add(5 * time.Second),
				CoordinatorSessionID: "watch-profile-observe-default"},
			{ProfileID: marketingProfileID,
				SessionID:   "watch-profile-observe-marketing",
				WorkspaceID: "ws-a", Type: "profile.observe", AgentName: "coder",
				Outcome: "info", Timestamp: now.Add(6 * time.Second),
				CoordinatorSessionID: "watch-profile-observe-marketing"},
		} {
			summary.SetContent([]byte(`{}`))
			if err := globalDB.WriteEventSummary(ctx, summary); err != nil {
				t.Fatalf("WriteEventSummary(%s) error = %v", summary.ProfileID, err)
			}
		}
		assertProfileWatchEventsForTest(ctx, t, globalDB, defaultScope, looppkg.WatchEventsObserveStream,
			[]string{"profile.observe"},
			func(event looppkg.WatchEvent) bool { return event.SessionID == "watch-profile-observe-default" })
		assertProfileWatchEventsForTest(ctx, t, globalDB, marketingScope, looppkg.WatchEventsObserveStream,
			[]string{"profile.observe"},
			func(event looppkg.WatchEvent) bool { return event.SessionID == "watch-profile-observe-marketing" })

		registerWatchSessionForTest(ctx, t, globalDB, "watch-profile-session-default", "ws-a", "coder")
		if err := globalDB.RegisterSession(ctx, new(SessionInfo{
			ProfileID: marketingProfileID,
			ID:        "watch-profile-session-marketing",
			Name:      "watch-profile-session-marketing", AgentName: "coder", Provider: "mock",
			RuntimeStatus: store.SessionRuntimeUnbound, WorkspaceID: "ws-a", SessionType: defaultSessionType,
			State:     globalDBSessionStateActive,
			Lineage:   store.NormalizeSessionLineage("watch-profile-session-marketing", nil),
			CreatedAt: now, UpdatedAt: now,
		})); err != nil {
			t.Fatalf("RegisterSession(marketing) error = %v", err)
		}
		appendSessionWatchEventForTest(ctx, t, globalDB, "watch-profile-session-default", store.SessionEvent{
			TurnID: "turn-default", Type: "agent_message", AgentName: "coder", Content: `{}`, Timestamp: now,
		})
		appendSessionWatchEventForTest(ctx, t, globalDB, "watch-profile-session-marketing", store.SessionEvent{
			TurnID: "turn-marketing", Type: "agent_message", AgentName: "coder", Content: `{}`, Timestamp: now,
		})
		defaultSessionStream := looppkg.WatchEventsSessionStreamForSession("watch-profile-session-default")
		marketingSessionStream := looppkg.WatchEventsSessionStreamForSession("watch-profile-session-marketing")
		assertProfileWatchEventsForTest(ctx, t, globalDB, defaultScope, defaultSessionStream,
			[]string{string(hookspkg.HookEventPostRecord)},
			func(event looppkg.WatchEvent) bool { return event.SessionID == "watch-profile-session-default" })
		assertProfileWatchEventsForTest(ctx, t, globalDB, marketingScope, marketingSessionStream,
			[]string{string(hookspkg.HookEventPostRecord)},
			func(event looppkg.WatchEvent) bool { return event.SessionID == "watch-profile-session-marketing" })
		foreignEvents, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   defaultScope,
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{marketingSessionStream: 0},
			Kinds:       []string{string(hookspkg.HookEventPostRecord)}, Limit: 10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(foreign session) error = %v", err)
		}
		if len(foreignEvents) != 0 {
			t.Fatalf("foreign session events = %#v, want none", foreignEvents)
		}
	})
}

func assertProfileWatchEventsForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	readScope store.ReadScope,
	stream string,
	kinds []string,
	matches func(looppkg.WatchEvent) bool,
) {
	t.Helper()
	query := looppkg.WatchEventsQuery{
		ReadScope:   readScope,
		WorkspaceID: "ws-a",
		Streams:     map[string]int64{stream: 0}, Kinds: kinds, Limit: 10,
	}
	events, err := globalDB.ReadMatches(ctx, query)
	if err != nil {
		t.Fatalf("ReadMatches(%s, %#v) error = %v", stream, readScope, err)
	}
	if len(events) != 1 || !matches(events[0]) {
		t.Fatalf("ReadMatches(%s, %#v) = %#v, want exactly the scoped owner", stream, readScope, events)
	}
	cursors, err := globalDB.ReadCursors(ctx, query)
	if err != nil {
		t.Fatalf("ReadCursors(%s, %#v) error = %v", stream, readScope, err)
	}
	if got := cursors[stream]; got != events[0].Seq {
		t.Fatalf("ReadCursors(%s, %#v) = %d, want scoped seq %d", stream, readScope, got, events[0].Seq)
	}
}
func TestGlobalDBWatchEventsCoordinatorIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should park then wake and enqueue downstream with confirmed batch", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 16, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		targetLoopID := seedTargetLoopRunForWatchTest(
			ctx, t, globalDB, "watch-integration-target-loop", "ws-a", store.DefaultProfileID, now,
		)
		const targetExecID = "exec-watch-integration-target"
		resolved := compileWatchEventsIntegrationDefinitionForTest(t)
		loopRun := testLoopRun("watch-events-integration", now, looppkg.StatusRunning)
		pinLoopRunDefinitionForTest(t, &loopRun, resolved)
		loopRun.WorkspaceID = "ws-a"
		loopRun.Inputs = map[string]any{"target_execution_id": targetExecID}
		created, err := globalDB.CreateLoopRunForStart(ctx, loopRun, dsl.ConcurrencyAllow)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		runner := newGlobalDBWatchEventsCoordinatorForTest(t, globalDB)
		actorCtx := coordinatorActorContextForTest()
		firstClaim, firstExec := claimCoordinatorExecutionForTest(ctx, t, globalDB, created.ID, now)

		firstPlan, err := runner.Run(ctx, firstExec.ID)
		if err != nil {
			t.Fatalf("Run(first) error = %v", err)
		}
		if firstPlan.Terminal == nil || firstPlan.Terminal.Status != string(looppkg.StatusWatching) {
			t.Fatalf("first terminal = %#v, want watching", firstPlan.Terminal)
		}
		firstResult, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
			Fence: claimFenceForTest(firstClaim),
			Plan:  firstPlan,
			Actor: actorCtx,
			At:    now.Add(time.Second),
		}, looppkg.NewStoreFinalizer())
		if err != nil {
			t.Fatalf("ApplyLoopCoordinatorPlan(first) error = %v", err)
		}
		if got, want := coordinatorResultStatus(t, &firstResult), string(looppkg.StatusWatching); got != want {
			t.Fatalf("first loop status = %q, want %q", got, want)
		}

		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, targetLoopID, "ws-a", targetExecID,
			loopRunEventExecutionCompleted, "build", "", now.Add(2*time.Second),
		)
		targetCursors, err := globalDB.ReadCursors(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
			Kinds:       []string{loopRunEventExecutionCompleted},
			Limit:       1,
		})
		if err != nil {
			t.Fatalf("ReadCursors(target event) error = %v", err)
		}
		targetCursor := targetCursors[looppkg.WatchEventsLoopStream]
		wakeExec, added, err := globalDB.EnqueueLoopCoordinatorWake(
			ctx,
			string(created.ID),
			"watch-events-integration-wake",
			actorCtx.Origin,
			now.Add(3*time.Second),
		)
		if err != nil {
			t.Fatalf("EnqueueLoopCoordinatorWake() error = %v", err)
		}
		if !added {
			t.Fatal("EnqueueLoopCoordinatorWake() added = false, want true")
		}
		secondClaim, secondExec := claimExactLoopExecutionForTest(
			ctx, t, globalDB, created, wakeExec.ID, now.Add(4*time.Second),
		)

		secondPlan, err := runner.Run(ctx, secondExec.ID)
		if err != nil {
			t.Fatalf("Run(second) error = %v", err)
		}
		if secondPlan.Terminal != nil || secondPlan.Yield {
			t.Fatalf(
				"second plan Terminal=%#v Yield=%v, want downstream enqueue",
				secondPlan.Terminal,
				secondPlan.Yield,
			)
		}
		if got, want := len(secondPlan.NodeExecutions), 1; got != want {
			t.Fatalf("second NodeExecutions = %d, want %d", got, want)
		}
		secondResult, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
			Fence: claimFenceForTest(secondClaim),
			Plan:  secondPlan,
			Actor: actorCtx,
			At:    now.Add(5 * time.Second),
		}, looppkg.NewStoreFinalizer())
		if err != nil {
			t.Fatalf("ApplyLoopCoordinatorPlan(second) error = %v", err)
		}
		if got, want := len(secondResult.EnqueuedExecutions), 1; got != want {
			t.Fatalf("second EnqueuedExecutions = %d, want %d", got, want)
		}
		outputs, err := globalDB.ListGenerationOutputs(ctx, created.WorkspaceID, created.ID, 1)
		if err != nil {
			t.Fatalf("ListGenerationOutputs() error = %v", err)
		}
		byNode := watchEventsGenerationOutputsByNode(outputs)
		watchOutput := byNode["watch_executions"]
		if watchOutput.Status != "succeeded" {
			t.Fatalf("watch output status = %q, want succeeded", watchOutput.Status)
		}
		confirmed := decodeWatchEventsConfirmedRefForTest(t, watchOutput.OutputRef)
		if got, want := confirmed.Cursors[looppkg.WatchEventsLoopStream], targetCursor; got != want {
			t.Fatalf("confirmed cursor = %d, want %d", got, want)
		}
		var events []looppkg.WatchEvent
		if err := json.Unmarshal(confirmed.Events, &events); err != nil {
			t.Fatalf("Unmarshal confirmed events error = %v", err)
		}
		if got, want := len(events), 1; got != want {
			t.Fatalf("confirmed events len = %d, want %d", got, want)
		}
		if events[0].Kind != string(hookspkg.HookLoopExecutionCompleted) ||
			events[0].ExecutionID != targetExecID ||
			events[0].Payload[loopRunEventPayloadKeyKind] != string(execution.KindWorker) {
			t.Fatalf("confirmed event = %#v, want target execution completed event", events[0])
		}
		downstream := byNode["summarize"]
		if downstream.Status != watchEventsGenerationOutputEnqueuedForTest || downstream.ExecutionID == "" {
			t.Fatalf("downstream output = %#v, want enqueued with execution", downstream)
		}
		storedExec, err := globalDB.GetExecution(ctx, downstream.ExecutionID)
		if err != nil {
			t.Fatalf("GetExecution(downstream) error = %v", err)
		}
		if storedExec.Status != execution.StatusQueued || storedExec.LoopRunID != string(created.ID) {
			t.Fatalf("downstream execution = %#v, want queued loop worker", storedExec)
		}
	})

	t.Run("Should wake automation subscriptions from terminal run rows", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 21, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		job, err := globalDB.CreateJob(
			ctx,
			automationJobForTest(
				automation.AutomationScopeWorkspace,
				"watch-auto-integration",
				"ws-a",
				automation.JobSourceDynamic,
			),
		)
		if err != nil {
			t.Fatalf("CreateJob(automation) error = %v", err)
		}
		created := parkWatchEventsLoopWithDefinitionForTest(
			ctx,
			t,
			globalDB,
			now,
			"watch-events-automation-integration",
			map[string]any{watchEventsPayloadJobIDKey: job.ID},
			compileAutomationWatchEventsIntegrationDefinitionForTest(t),
		)
		runningSeed := automationRunForJob(job.ID, automation.RunRunning, 1, now.Add(2*time.Second))
		runningSeed.EndedAt = nil
		running, err := globalDB.CreateRun(ctx, runningSeed)
		if err != nil {
			t.Fatalf("CreateRun(running automation) error = %v", err)
		}
		running.Status = automation.RunCompleted
		running.SessionID = "sess-auto-integration"
		running.EndedAt = new(now.Add(42 * time.Second))
		updated, err := globalDB.UpdateRun(ctx, running)
		if err != nil {
			t.Fatalf("UpdateRun(completed automation) error = %v", err)
		}
		actor := coordinatorActorContextForTest()
		wakeRun, added, err := globalDB.EnqueueLoopCoordinatorWake(
			ctx,
			string(created.ID),
			"watch-events-automation-integration-wake",
			actor.Origin,
			now.Add(43*time.Second),
		)
		if err != nil {
			t.Fatalf("EnqueueLoopCoordinatorWake(automation) error = %v", err)
		}
		if !added {
			t.Fatal("EnqueueLoopCoordinatorWake(automation) added = false, want true")
		}

		events, byNode := claimAndRunWatchEventsWakeForTest(
			ctx,
			t,
			globalDB,
			created,
			&wakeRun,
			now.Add(44*time.Second),
			"watch_automation",
		)
		if got, want := len(events), 1; got != want {
			t.Fatalf("automation confirmed events len = %d, want %d: %#v", got, want, events)
		}
		event := events[0]
		if event.Kind != string(hookspkg.HookAutomationRunCompleted) ||
			event.RunID != updated.ID ||
			event.WorkspaceID != "ws-a" ||
			event.Stream != looppkg.WatchEventsAutomationStream {
			t.Fatalf("automation confirmed event = %#v", event)
		}
		if got, want := event.Payload[watchEventsPayloadJobIDKey], job.ID; got != want {
			t.Fatalf("automation job_id = %v, want %q", got, want)
		}
		if got, want := event.Payload[watchEventsPayloadSessionIDKey], "sess-auto-integration"; got != want {
			t.Fatalf("automation session_id = %v, want %q", got, want)
		}
		downstream := byNode["summarize"]
		if downstream.Status != watchEventsGenerationOutputEnqueuedForTest || downstream.ExecutionID == "" {
			t.Fatalf("automation downstream output = %#v, want enqueued", downstream)
		}
	})
}

func TestGlobalDBWatchEventsParkedIndexAndRecovery(t *testing.T) {
	t.Parallel()

	t.Run("Should list parked subscriptions from durable pending output refs", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 18, 30, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		if _, err := globalDB.db.ExecContext(ctx, `
			INSERT INTO profiles (id, name, color, icon, state, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			"01JPROFILEMARKETING0000000", "marketing", "#E8572A", "briefcase", "active", now,
		); err != nil {
			t.Fatalf("insert marketing profile: %v", err)
		}
		created, _, targetExecID := parkWatchEventsLoopForRecoveryTest(
			ctx, t, globalDB, now, "01JPROFILEMARKETING0000000",
		)

		parked, err := globalDB.ListParkedWatchEventSubscriptions(
			ctx,
			looppkg.ParkedWatchEventScanCursor{},
			10,
		)
		if err != nil {
			t.Fatalf("ListParkedWatchEventSubscriptions() error = %v", err)
		}
		if got, want := len(parked), 1; got != want {
			t.Fatalf("parked len = %d, want %d", got, want)
		}
		subscription := parked[0]
		if got, want := subscription.LoopRunID, string(created.ID); got != want {
			t.Fatalf("LoopRunID = %q, want %q", got, want)
		}
		if got, want := subscription.ProfileID, "01JPROFILEMARKETING0000000"; got != want {
			t.Fatalf("ProfileID = %q, want %q", got, want)
		}
		if got, want := subscription.NodeID, "watch_executions"; got != want {
			t.Fatalf("NodeID = %q, want %q", got, want)
		}
		if got, want := subscription.Inputs["target_execution_id"], targetExecID; got != want {
			t.Fatalf("target_execution_id = %v, want %q", got, want)
		}
		if got, want := subscription.Cursors[looppkg.WatchEventsLoopStream], int64(0); got != want {
			t.Fatalf("loop cursor = %d, want %d", got, want)
		}
	})

	t.Run("Should scope and page parked subscriptions with a rotating cursor", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 18, 35, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		definition := compileWatchEventsIntegrationDefinitionForTest(t)
		loopIDs := []string{"watch-page-a", "watch-page-b", "watch-page-c"}
		for index, loopID := range loopIDs {
			parkWatchEventsLoopWithDefinitionForTest(
				ctx,
				t,
				globalDB,
				now.Add(time.Duration(index)*time.Minute),
				loopID,
				map[string]any{"target_execution_id": "exec-" + loopID},
				definition,
			)
		}

		scoped, err := globalDB.ListParkedWatchEventSubscriptionsForLoopRun(ctx, loopIDs[1])
		if err != nil {
			t.Fatalf("ListParkedWatchEventSubscriptionsForLoopRun() error = %v", err)
		}
		if got, want := len(scoped), 1; got != want || scoped[0].LoopRunID != loopIDs[1] {
			t.Fatalf("scoped parked subscriptions = %#v, want only %q", scoped, loopIDs[1])
		}

		first, err := globalDB.ListParkedWatchEventSubscriptionsPage(
			ctx,
			looppkg.ParkedWatchEventScanCursor{},
			2,
		)
		if err != nil {
			t.Fatalf("ListParkedWatchEventSubscriptionsPage(first) error = %v", err)
		}
		if got := parkedWatchEventLoopRunIDs(first); !slices.Equal(got, loopIDs[:2]) {
			t.Fatalf("first parked page loop IDs = %#v, want %#v", got, loopIDs[:2])
		}
		second, err := globalDB.ListParkedWatchEventSubscriptionsPage(
			ctx,
			parkedWatchEventScanCursor(first[len(first)-1]),
			2,
		)
		if err != nil {
			t.Fatalf("ListParkedWatchEventSubscriptionsPage(second) error = %v", err)
		}
		if got, want := parkedWatchEventLoopRunIDs(second), loopIDs[2:]; !slices.Equal(got, want) {
			t.Fatalf("second parked page loop IDs = %#v, want %#v", got, want)
		}

		runs, next, err := globalDB.EnqueueWatchEventsGapWakesPage(
			ctx,
			coordinatorActorContextForTest().Origin,
			now.Add(4*time.Minute),
			parkedWatchEventScanCursor(second[0]),
			2,
		)
		if err != nil {
			t.Fatalf("EnqueueWatchEventsGapWakesPage(wrap) error = %v", err)
		}
		if len(runs) != 0 {
			t.Fatalf("gap wake runs = %#v, want none without ledger gaps", runs)
		}
		if got, want := next.LoopRunID, loopIDs[1]; got != want {
			t.Fatalf("wrapped next loop run ID = %q, want %q", got, want)
		}
	})

	t.Run("Should advance past a malformed subscription and recover later gaps", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 18, 40, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		definition := compileWatchEventsIntegrationDefinitionForTest(t)
		recoveryTargetLoop := seedTargetLoopRunForWatchTest(
			ctx, t, globalDB, "watch-gap-recovery-target-loop", "ws-a", store.DefaultProfileID, now,
		)
		const recoveryExecID = "exec-watch-gap-recovery-target"
		poisonLoop := parkWatchEventsLoopWithDefinitionForTest(
			ctx,
			t,
			globalDB,
			now,
			"watch-gap-a-poison",
			map[string]any{"target_execution_id": "exec-watch-gap-poison-target"},
			definition,
		)
		recoveryLoop := parkWatchEventsLoopWithDefinitionForTest(
			ctx,
			t,
			globalDB,
			now.Add(time.Minute),
			"watch-gap-b-recovery",
			map[string]any{"target_execution_id": recoveryExecID},
			definition,
		)
		poisonRef, err := watchpkg.EventsPendingOutputRef(watchpkg.EventsPendingState{
			Subscriptions: []watchpkg.EventSubscriptionRef{{Kind: "unsupported.watch.event"}},
			Cursors:       map[string]int64{looppkg.WatchEventsLoopStream: 0},
		})
		if err != nil {
			t.Fatalf("EventsPendingOutputRef(poison) error = %v", err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			`UPDATE loop_generation_outputs SET output_ref = ? WHERE loop_run_id = ? AND node_id = ?`,
			poisonRef,
			poisonLoop.ID,
			"watch_executions",
		); err != nil {
			t.Fatalf("update poisoned watch-events output ref error = %v", err)
		}
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, recoveryTargetLoop, "ws-a", recoveryExecID,
			loopRunEventExecutionCompleted, "build", "", now.Add(2*time.Minute),
		)

		runs, next, err := globalDB.EnqueueWatchEventsGapWakesPage(
			ctx,
			coordinatorActorContextForTest().Origin,
			now.Add(3*time.Minute),
			looppkg.ParkedWatchEventScanCursor{},
			2,
		)
		if err == nil || !strings.Contains(err.Error(), "watch-events kind is unsupported") {
			t.Fatalf("EnqueueWatchEventsGapWakesPage() error = %v, want unsupported-kind error", err)
		}
		if got, want := next.LoopRunID, string(recoveryLoop.ID); got != want {
			t.Fatalf("next.LoopRunID = %q, want %q", got, want)
		}
		if got, want := len(runs), 1; got != want {
			t.Fatalf("gap wake runs = %d, want %d", got, want)
		}
		if got, want := runs[0].LoopRunID, string(recoveryLoop.ID); got != want {
			t.Fatalf("gap wake loop_run_id = %q, want %q", got, want)
		}
		if _, err := globalDB.ReconcileLoopCoordinatorsOnBoot(
			ctx, coordinatorActorContextForTest().Origin, now.Add(4*time.Minute),
		); err != nil {
			t.Fatalf("ReconcileLoopCoordinatorsOnBoot() error = %v, want the daemon start to continue", err)
		}
	})

	t.Run("Should enqueue idempotent gap wakes without claiming coordinator runs", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 18, 45, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		if _, err := globalDB.db.ExecContext(ctx, `
			INSERT INTO profiles (id, name, color, icon, state, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			"01JPROFILEMARKETING0000000", "marketing", "#E8572A", "briefcase", "active", now,
		); err != nil {
			t.Fatalf("insert marketing profile: %v", err)
		}
		created, targetLoopID, targetExecID := parkWatchEventsLoopForRecoveryTest(
			ctx, t, globalDB, now, "01JPROFILEMARKETING0000000",
		)
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, targetLoopID, "ws-a", targetExecID,
			loopRunEventExecutionCompleted, "build", "", now.Add(time.Second),
		)
		actorCtx := coordinatorActorContextForTest()

		runs, err := globalDB.EnqueueWatchEventsGapWakes(ctx, actorCtx.Origin, now.Add(2*time.Second))
		if err != nil {
			t.Fatalf("EnqueueWatchEventsGapWakes() error = %v", err)
		}
		if got, want := len(runs), 1; got != want {
			t.Fatalf("gap wake runs = %d, want %d", got, want)
		}
		if got, want := runs[0].LoopRunID, string(created.ID); got != want {
			t.Fatalf("gap wake loop_run_id = %q, want %q", got, want)
		}
		again, err := globalDB.EnqueueWatchEventsGapWakes(ctx, actorCtx.Origin, now.Add(3*time.Second))
		if err != nil {
			t.Fatalf("EnqueueWatchEventsGapWakes(second) error = %v", err)
		}
		if got := len(again); got != 0 {
			t.Fatalf("second gap wake runs = %d, want coalesced 0", got)
		}
		queued, err := globalDB.ListExecutionsByStatus(ctx, []execution.Status{execution.StatusQueued})
		if err != nil {
			t.Fatalf("ListExecutionsByStatus(queued) error = %v", err)
		}
		if got, want := len(queued), 1; got != want {
			t.Fatalf("queued coordinator executions = %d, want %d", got, want)
		}
		summaries, err := globalDB.ListEventSummaries(
			ctx,
			EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true}, Type: watchEventsWakeEnqueuedEvent},
		)
		if err != nil {
			t.Fatalf("ListEventSummaries(wake_enqueued) error = %v", err)
		}
		if got := len(summaries); got == 0 {
			t.Fatal("wake_enqueued summaries = 0, want at least one")
		}
		for _, summary := range summaries {
			if got, want := summary.ProfileID, "01JPROFILEMARKETING0000000"; got != want {
				t.Fatalf("wake_enqueued summary profile = %q, want %q", got, want)
			}
		}
		coalesced, err := globalDB.ListEventSummaries(
			ctx,
			EventSummaryQuery{ReadScope: store.ReadScope{AllProfiles: true},
				Type: "loop.watch_events.wake_coalesced",
			},
		)
		if err != nil {
			t.Fatalf("ListEventSummaries(wake_coalesced) error = %v", err)
		}
		if got, want := len(coalesced), 1; got != want {
			t.Fatalf("wake_coalesced summaries = %d, want %d", got, want)
		}
	})

	t.Run("Should wake a parked run again after its previous wake settled", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 18, 47, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		created, targetLoopID, targetExecID := parkWatchEventsLoopForRecoveryTest(
			ctx, t, globalDB, now, store.DefaultProfileID,
		)
		origin := coordinatorActorContextForTest().Origin
		seen := map[string]struct{}{}
		for event := 1; event <= 3; event++ {
			at := now.Add(time.Duration(event) * time.Minute)
			appendLoopExecutionWatchEventForTest(
				ctx, t, globalDB, targetLoopID, "ws-a", targetExecID,
				loopRunEventExecutionCompleted, "build", "", at,
			)
			runs, err := globalDB.EnqueueWatchEventsGapWakes(ctx, origin, at)
			if err != nil {
				t.Fatalf("EnqueueWatchEventsGapWakes(%d) error = %v", event, err)
			}
			if len(runs) != 1 || runs[0].LoopRunID != string(created.ID) {
				t.Fatalf("wakes for event %d = %#v, want one wake of %q", event, runs, created.ID)
			}
			if _, repeated := seen[runs[0].ID]; repeated {
				t.Fatalf("event %d returned the settled execution %q", event, runs[0].ID)
			}
			seen[runs[0].ID] = struct{}{}
			if _, err := globalDB.db.ExecContext(
				ctx,
				"UPDATE loop_executions SET status = 'completed', ended_at = ? WHERE id = ?",
				store.FormatTimestamp(at), runs[0].ID,
			); err != nil {
				t.Fatalf("settle wake %d: %v", event, err)
			}
		}
	})

	t.Run("Should enqueue wakes when another output is stored as a digest", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 18, 48, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		created, targetLoopID, targetExecID := parkWatchEventsLoopForRecoveryTest(
			ctx, t, globalDB, now, store.DefaultProfileID,
		)
		stored, err := globalDB.db.ExecContext(
			ctx,
			`UPDATE loop_generation_outputs SET output_ref = 'sha256:large-output'
			WHERE loop_run_id = ? AND node_id = 'summarize'`,
			string(created.ID),
		)
		if err != nil {
			t.Fatalf("store a content-addressed output: %v", err)
		}
		if rows, err := stored.RowsAffected(); err != nil || rows != 1 {
			t.Fatalf("content-addressed outputs = %d, error = %v; want 1 and no error", rows, err)
		}
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, targetLoopID, "ws-a", targetExecID,
			loopRunEventExecutionCompleted, "build", "", now.Add(time.Second),
		)
		runs, err := globalDB.EnqueueWatchEventsGapWakes(
			ctx, coordinatorActorContextForTest().Origin, now.Add(2*time.Second),
		)
		if err != nil {
			t.Fatalf("EnqueueWatchEventsGapWakes() error = %v", err)
		}
		if len(runs) != 1 || runs[0].LoopRunID != string(created.ID) {
			t.Fatalf("gap wakes = %#v, want one wake of %q", runs, created.ID)
		}
		parked, err := globalDB.ListParkedWatchEventSubscriptionsForLoopRun(ctx, string(created.ID))
		if err != nil {
			t.Fatalf("ListParkedWatchEventSubscriptionsForLoopRun() error = %v", err)
		}
		if len(parked) != 1 {
			t.Fatalf("parked subscriptions = %d, want 1", len(parked))
		}
	})

	t.Run("Should return committed wake runs when a later audit write fails", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 18, 50, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		definition := compileWatchEventsIntegrationDefinitionForTest(t)
		targetLoopID := seedTargetLoopRunForWatchTest(
			ctx, t, globalDB, "watch-partial-target-loop", "ws-a", store.DefaultProfileID, now,
		)
		firstLoop := parkWatchEventsLoopWithDefinitionForTest(
			ctx,
			t,
			globalDB,
			now,
			"watch-events-partial-a",
			map[string]any{"target_execution_id": "exec-watch-partial-target-a"},
			definition,
		)
		secondLoop := parkWatchEventsLoopWithDefinitionForTest(
			ctx,
			t,
			globalDB,
			now,
			"watch-events-partial-b",
			map[string]any{"target_execution_id": "exec-watch-partial-target-b"},
			definition,
		)
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, targetLoopID, "ws-a", "exec-watch-partial-target-a",
			loopRunEventExecutionCompleted, "build", "", now.Add(2*time.Second),
		)
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, targetLoopID, "ws-a", "exec-watch-partial-target-b",
			loopRunEventExecutionCompleted, "build", "", now.Add(3*time.Second),
		)
		if _, err := globalDB.telemetry.DB().ExecContext(ctx, `
			CREATE TRIGGER fail_second_watch_events_wake_audit
			BEFORE INSERT ON event_summaries
			WHEN NEW.type = 'loop.watch_events.wake_enqueued'
			 AND instr(NEW.content_json, '"loop_run_id":"watch-events-partial-b"') > 0
			BEGIN
				SELECT RAISE(ABORT, 'forced watch-events wake audit failure');
			END;
		`); err != nil {
			t.Fatalf("create wake audit failure trigger error = %v", err)
		}

		runs, err := globalDB.EnqueueWatchEventsGapWakes(
			ctx,
			coordinatorActorContextForTest().Origin,
			now.Add(4*time.Second),
		)
		if err == nil || !strings.Contains(err.Error(), "forced watch-events wake audit failure") {
			t.Fatalf("EnqueueWatchEventsGapWakes() error = %v, want forced audit failure", err)
		}
		if got, want := len(runs), 2; got != want {
			t.Fatalf("committed wake runs = %d, want %d", got, want)
		}
		gotLoopIDs := []string{runs[0].LoopRunID, runs[1].LoopRunID}
		wantLoopIDs := []string{string(firstLoop.ID), string(secondLoop.ID)}
		if !slices.Equal(gotLoopIDs, wantLoopIDs) {
			t.Fatalf("committed wake loop IDs = %#v, want %#v", gotLoopIDs, wantLoopIDs)
		}
	})

	t.Run("Should include watch-events gap wakes in boot reconcile", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 8, 19, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		created, targetLoopID, targetExecID := parkWatchEventsLoopForRecoveryTest(
			ctx, t, globalDB, now, store.DefaultProfileID,
		)
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, targetLoopID, "ws-a", targetExecID,
			loopRunEventExecutionCompleted, "build", "", now.Add(time.Second),
		)
		actorCtx := coordinatorActorContextForTest()

		runs, err := globalDB.ReconcileLoopCoordinatorsOnBoot(ctx, actorCtx.Origin, now.Add(2*time.Second))
		if err != nil {
			t.Fatalf("ReconcileLoopCoordinatorsOnBoot() error = %v", err)
		}
		if got, want := len(runs), 1; got != want {
			t.Fatalf("boot reconcile runs = %d, want %d", got, want)
		}
		if got, want := runs[0].LoopRunID, string(created.ID); got != want {
			t.Fatalf("boot reconcile loop_run_id = %q, want %q", got, want)
		}
	})

	t.Run(
		"Should reconcile execution failed subscriptions from loop events written while down",
		func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			now := time.Date(2026, 7, 9, 12, 0, 0, 0, time.UTC)
			globalDB := openLoopTestGlobalDB(t, "ws-a")
			targetLoopID := seedTargetLoopRunForWatchTest(
				ctx, t, globalDB, "watch-failed-target-loop", "ws-a", store.DefaultProfileID, now,
			)
			created := parkWatchEventsLoopWithDefinitionForTest(
				ctx,
				t,
				globalDB,
				now,
				"watch-events-exec-failed-recovery",
				map[string]any{"target_execution_id": "exec-target"},
				compileExecutionFailedWatchEventsIntegrationDefinitionForTest(t),
			)
			appendLoopExecutionWatchEventForTest(
				ctx, t, globalDB, targetLoopID, "ws-a", "exec-target",
				loopRunEventExecutionFailed, "verify", "worker crashed", now.Add(time.Second),
			)
			appendLoopExecutionWatchEventForTest(
				ctx, t, globalDB, targetLoopID, "ws-a", "exec-foreign",
				loopRunEventExecutionFailed, "verify", "worker crashed", now.Add(2*time.Second),
			)
			actorCtx := coordinatorActorContextForTest()
			runs, err := globalDB.ReconcileLoopCoordinatorsOnBoot(ctx, actorCtx.Origin, now.Add(3*time.Second))
			if err != nil {
				t.Fatalf("ReconcileLoopCoordinatorsOnBoot(execution.failed) error = %v", err)
			}
			if got, want := len(runs), 1; got != want {
				t.Fatalf("execution.failed boot reconcile runs = %d, want %d", got, want)
			}
			if got, want := runs[0].LoopRunID, string(created.ID); got != want {
				t.Fatalf("execution.failed boot reconcile loop_run_id = %q, want %q", got, want)
			}

			events, byNode := claimAndRunWatchEventsWakeForTest(
				ctx,
				t,
				globalDB,
				created,
				&runs[0],
				now.Add(4*time.Second),
				"watch_failed_executions",
			)
			if got, want := len(events), 1; got != want {
				t.Fatalf("execution.failed confirmed events len = %d, want %d: %#v", got, want, events)
			}
			event := events[0]
			if event.Kind != string(hookspkg.HookLoopExecutionFailed) ||
				event.WorkspaceID != "ws-a" ||
				event.ExecutionID != "exec-target" ||
				event.Stream != looppkg.WatchEventsLoopStream {
				t.Fatalf("execution.failed confirmed event = %#v", event)
			}
			if got, want := event.Payload[watchEventsPayloadErrorKey], "worker crashed"; got != want {
				t.Fatalf("execution.failed error = %v, want %q", got, want)
			}
			downstream := byNode["summarize"]
			if downstream.Status != watchEventsGenerationOutputEnqueuedForTest || downstream.ExecutionID == "" {
				t.Fatalf("execution.failed downstream output = %#v, want enqueued", downstream)
			}
		},
	)

	t.Run(
		"Should reconcile session-scoped event post-record subscriptions without content leakage",
		func(t *testing.T) {
			t.Parallel()

			ctx := testutil.Context(t)
			now := time.Date(2026, 7, 9, 12, 30, 0, 0, time.UTC)
			globalDB := openLoopTestGlobalDB(t, "ws-a")
			registerWatchSessionForTest(ctx, t, globalDB, "sess-target", "ws-a", "coder")
			registerWatchSessionForTest(ctx, t, globalDB, "sess-foreign", "ws-a", "reviewer")
			appendSessionWatchEventForTest(ctx, t, globalDB, "sess-target", store.SessionEvent{
				TurnID:    "turn-target-seed",
				Type:      "agent_message",
				AgentName: "coder",
				Content:   `{"text":"seed target content"}`,
				Timestamp: now,
			})
			appendSessionWatchEventForTest(ctx, t, globalDB, "sess-foreign", store.SessionEvent{
				TurnID:    "turn-foreign-seed",
				Type:      "agent_message",
				AgentName: "reviewer",
				Content:   `{"text":"seed foreign content"}`,
				Timestamp: now,
			})
			created := parkWatchEventsLoopWithDefinitionForTest(
				ctx,
				t,
				globalDB,
				now.Add(time.Second),
				"watch-events-session-recovery",
				map[string]any{watchEventsPayloadSessionIDKey: "sess-target"},
				compileEventPostRecordWatchEventsIntegrationDefinitionForTest(t),
			)
			target := appendSessionWatchEventForTest(ctx, t, globalDB, "sess-target", store.SessionEvent{
				TurnID:    "turn-target-after",
				Type:      "agent_message",
				AgentName: "coder",
				Content:   `{"text":"target content must not leak"}`,
				Timestamp: now.Add(2 * time.Second),
			})
			appendSessionWatchEventForTest(ctx, t, globalDB, "sess-foreign", store.SessionEvent{
				TurnID:    "turn-foreign-after",
				Type:      "agent_message",
				AgentName: "reviewer",
				Content:   `{"text":"foreign content must not leak"}`,
				Timestamp: now.Add(3 * time.Second),
			})
			actor := coordinatorActorContextForTest()
			runs, err := globalDB.ReconcileLoopCoordinatorsOnBoot(ctx, actor.Origin, now.Add(4*time.Second))
			if err != nil {
				t.Fatalf("ReconcileLoopCoordinatorsOnBoot(event.post_record) error = %v", err)
			}
			if got, want := len(runs), 1; got != want {
				t.Fatalf("event.post_record boot reconcile runs = %d, want %d", got, want)
			}
			if got, want := runs[0].LoopRunID, string(created.ID); got != want {
				t.Fatalf("event.post_record boot reconcile loop_run_id = %q, want %q", got, want)
			}

			events, byNode := claimAndRunWatchEventsWakeForTest(
				ctx,
				t,
				globalDB,
				created,
				&runs[0],
				now.Add(5*time.Second),
				"watch_session_events",
			)
			if got, want := len(events), 1; got != want {
				t.Fatalf("event.post_record confirmed events len = %d, want %d: %#v", got, want, events)
			}
			event := events[0]
			if event.Kind != string(hookspkg.HookEventPostRecord) ||
				event.WorkspaceID != "ws-a" ||
				event.SessionID != "sess-target" ||
				event.Stream != looppkg.WatchEventsSessionStreamForSession("sess-target") ||
				event.Seq != target.Sequence {
				t.Fatalf("event.post_record confirmed event = %#v", event)
			}
			if got, want := event.Payload[watchEventsPayloadTurnIDKey], "turn-target-after"; got != want {
				t.Fatalf("event.post_record turn_id = %v, want %q", got, want)
			}
			if _, ok := event.Payload["content"]; ok {
				t.Fatalf("event.post_record payload leaked content field: %#v", event.Payload)
			}
			encoded, err := json.Marshal(event)
			if err != nil {
				t.Fatalf("Marshal(event.post_record confirmed event) error = %v", err)
			}
			if strings.Contains(string(encoded), "must not leak") || strings.Contains(string(encoded), "content") {
				t.Fatalf("event.post_record confirmed event leaked content: %s", encoded)
			}
			downstream := byNode["summarize"]
			if downstream.Status != watchEventsGenerationOutputEnqueuedForTest || downstream.ExecutionID == "" {
				t.Fatalf("event.post_record downstream output = %#v, want enqueued", downstream)
			}
		},
	)
}

// Invariant: a watching run with a due watch-source poll gets one coordinator for each due time.
// Owning layer: the Loop store, which holds the only clock of a watch source.
func TestGlobalDBDueLoopWatchPolls(t *testing.T) {
	t.Parallel()

	t.Run("Should wake a parked watch source each time its poll is due", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Now().UTC().Truncate(time.Second)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		created := parkWatchSourceLoopForTest(ctx, t, globalDB, now, "watch-source-due")
		origin := coordinatorActorContextForTest().Origin
		scan := func(step string, at time.Time) []execution.Execution {
			t.Helper()
			runs, _, err := globalDB.EnqueueDueLoopWatchPollsPage(
				ctx, origin, at, looppkg.ParkedWatchEventScanCursor{}, 10,
			)
			if err != nil {
				t.Fatalf("EnqueueDueLoopWatchPollsPage(%s) error = %v", step, err)
			}
			return runs
		}

		if early := scan("before the poll time", now.Add(30*time.Second)); len(early) != 0 {
			t.Fatalf("wakes before the poll time = %#v, want none", early)
		}
		later := now.Add(time.Hour)
		first := scan("first due time", later)
		if len(first) != 1 || first[0].LoopRunID != string(created.ID) ||
			first[0].Kind != execution.KindCoordinator {
			t.Fatalf("wakes at the poll time = %#v, want one coordinator of %q", first, created.ID)
		}
		if open := scan("open coordinator", later); len(open) != 0 {
			t.Fatalf("wakes with an open coordinator = %#v, want none", open)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			"UPDATE loop_executions SET status = 'completed', ended_at = ? WHERE id = ?",
			store.FormatTimestamp(later), first[0].ID,
		); err != nil {
			t.Fatalf("settle the first wake: %v", err)
		}
		if second := scan("second due time", later); len(second) != 1 || second[0].ID == first[0].ID {
			t.Fatalf("wakes after the first wake settled = %#v, want one new coordinator", second)
		}
	})

	t.Run("Should poll a source without a stored time and skip a paused node", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Now().UTC().Truncate(time.Second)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		legacy := parkWatchSourceLoopForTest(ctx, t, globalDB, now, "watch-source-a-legacy")
		paused := parkWatchSourceLoopForTest(ctx, t, globalDB, now, "watch-source-b-paused")
		if _, err := globalDB.db.ExecContext(
			ctx,
			`UPDATE loop_generation_outputs SET output_ref = '{"kind":"watch_source_pending"}'
			WHERE node_id = 'watch_reviews'`,
		); err != nil {
			t.Fatalf("remove the poll times: %v", err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			`UPDATE loop_generation_outputs SET output_ref = 'sha256:large-output' WHERE node_id = 'fix_review'`,
		); err != nil {
			t.Fatalf("store content-addressed outputs: %v", err)
		}
		if _, err := globalDB.db.ExecContext(
			ctx,
			`INSERT INTO loop_node_controls (loop_run_id, node_id, paused, revision, updated_at)
			VALUES (?, 'watch_reviews', 1, 1, ?)`,
			string(paused.ID), now,
		); err != nil {
			t.Fatalf("pause the watch node: %v", err)
		}

		runs, next, err := globalDB.EnqueueDueLoopWatchPollsPage(
			ctx, coordinatorActorContextForTest().Origin, now, looppkg.ParkedWatchEventScanCursor{}, 1,
		)
		if err != nil {
			t.Fatalf("EnqueueDueLoopWatchPollsPage() error = %v", err)
		}
		if len(runs) != 1 || runs[0].LoopRunID != string(legacy.ID) {
			t.Fatalf("wakes = %#v, want one wake of %q", runs, legacy.ID)
		}
		want := looppkg.ParkedWatchEventScanCursor{
			WorkspaceID: "ws-a", LoopRunID: string(legacy.ID), NodeID: "watch_reviews",
		}
		if next != want {
			t.Fatalf("cursor of a full page = %+v, want %+v", next, want)
		}
		rest, next, err := globalDB.EnqueueDueLoopWatchPollsPage(
			ctx, coordinatorActorContextForTest().Origin, now, next, 1,
		)
		if err != nil {
			t.Fatalf("EnqueueDueLoopWatchPollsPage(next) error = %v", err)
		}
		if len(rest) != 0 || next != (looppkg.ParkedWatchEventScanCursor{}) {
			t.Fatalf("last page = %#v with cursor %+v, want no wake and an empty cursor", rest, next)
		}
	})
}

// Invariant: a parked event wait resumes from the durable ledger, with an event of its own run time,
// and one unreadable wait does not hide the others.
// Owning layer: GlobalDB event-wait listing with the coordinator runner. Canonical suite: this file.
func TestGlobalDBParkedLoopEventWaits(t *testing.T) {
	t.Parallel()

	t.Run("Should find an event that came after the wait read the ledger", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 9, 12, 0, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		target := seedTargetLoopRunForWatchTest(
			ctx, t, globalDB, "event-wait-target", "ws-a", store.DefaultProfileID, now,
		)
		const targetExecID = "exec-event-wait-target"
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, target, "ws-a", targetExecID,
			loopRunEventExecutionCompleted, "build", "", now.Add(-time.Hour),
		)
		created := parkEventWaitLoopForTest(ctx, t, globalDB, now, "event-wait-run", targetExecID)
		waits, _, err := globalDB.ListParkedLoopEventWaitsPage(ctx, 0, 10)
		if err != nil {
			t.Fatalf("ListParkedLoopEventWaitsPage() error = %v", err)
		}
		if len(waits) != 1 || waits[0].LoopRunID != string(created.ID) || waits[0].Broken != nil {
			t.Fatalf("parked waits = %#v, want the wait of %q", waits, created.ID)
		}
		runner := newGlobalDBWatchEventsCoordinatorForTest(t, globalDB)
		before, err := runner.MatchParkedEventWait(ctx, &waits[0])
		if err != nil {
			t.Fatalf("MatchParkedEventWait(before) error = %v", err)
		}
		if before.Event != nil {
			t.Fatalf("match before the event = %#v, want none because the only event is older than the run", before)
		}

		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, target, "ws-a", "exec-event-wait-other",
			loopRunEventExecutionCompleted, "build", "", now.Add(time.Minute),
		)
		appendLoopExecutionWatchEventForTest(
			ctx, t, globalDB, target, "ws-a", targetExecID,
			loopRunEventExecutionCompleted, "build", "", now.Add(2*time.Minute),
		)
		after, err := runner.MatchParkedEventWait(ctx, &waits[0])
		if err != nil {
			t.Fatalf("MatchParkedEventWait(after) error = %v", err)
		}
		if after.Event == nil || after.Event.ExecutionID != targetExecID ||
			after.Cursors[looppkg.WatchEventsLoopStream] != after.Event.Seq-1 {
			t.Fatalf("match after the event = %#v, want %q after the foreign event", after, targetExecID)
		}
	})

	t.Run("Should page past a wait that cannot be read", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 9, 12, 30, 0, 0, time.UTC)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		broken := parkEventWaitLoopForTest(ctx, t, globalDB, now, "event-wait-a-broken", "exec-a")
		healthy := parkEventWaitLoopForTest(ctx, t, globalDB, now, "event-wait-b-healthy", "exec-b")
		if _, err := globalDB.db.ExecContext(
			ctx,
			`UPDATE loop_node_waits SET ahead_payload_json = '{"policy":"reject","cursors":{"loop":-1}}'
			WHERE loop_run_id = ?`,
			string(broken.ID),
		); err != nil {
			t.Fatalf("break the first wait: %v", err)
		}

		first, next, err := globalDB.ListParkedLoopEventWaitsPage(ctx, 0, 1)
		if err != nil {
			t.Fatalf("ListParkedLoopEventWaitsPage(first) error = %v", err)
		}
		if len(first) != 1 || first[0].LoopRunID != string(broken.ID) ||
			!errors.Is(first[0].Broken, looppkg.ErrValidation) || next == 0 {
			t.Fatalf("first page = %#v with cursor %d, want the broken wait and a next page", first, next)
		}
		second, next, err := globalDB.ListParkedLoopEventWaitsPage(ctx, next, 1)
		if err != nil {
			t.Fatalf("ListParkedLoopEventWaitsPage(second) error = %v", err)
		}
		if len(second) != 1 || second[0].LoopRunID != string(healthy.ID) || second[0].Broken != nil {
			t.Fatalf("second page = %#v, want the healthy wait", second)
		}
		last, next, err := globalDB.ListParkedLoopEventWaitsPage(ctx, next, 1)
		if err != nil {
			t.Fatalf("ListParkedLoopEventWaitsPage(last) error = %v", err)
		}
		if len(last) != 0 || next != 0 {
			t.Fatalf("last page = %#v with cursor %d, want the end of the list", last, next)
		}
		indexed, err := globalDB.ListParkedLoopWaitEventSubscriptions(ctx)
		if err != nil {
			t.Fatalf("ListParkedLoopWaitEventSubscriptions() error = %v", err)
		}
		if len(indexed) != 2 || indexed[0].Broken == nil || indexed[1].Broken != nil {
			t.Fatalf("live index rows = %#v, want the broken wait and the healthy wait", indexed)
		}
	})
}

func parkEventWaitLoopForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	now time.Time,
	loopRunID string,
	targetExecutionID string,
) looppkg.Run {
	t.Helper()
	resolved, err := looppkg.NewCompiler().Compile(dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Inputs:     map[string]dsl.Input{"target_execution_id": {Type: dsl.InputTypeString}},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID: "wait_for_execution", Class: dsl.NodeClassControl, Kind: string(dsl.ControlWait),
					Params: dsl.NodeParams{"event": map[string]any{
						"kind":   string(hookspkg.HookLoopExecutionCompleted),
						"filter": "event.execution_id == inputs.target_execution_id",
					}},
				},
				{
					ID: "summarize", Class: dsl.NodeClassAction, Kind: string(dsl.ActionTransform),
					Params: dsl.NodeParams{"map": map[string]any{"ok": map[string]any{"value": true}}},
				},
			},
			Edges: []dsl.Edge{{From: "wait_for_execution", To: "summarize"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile(event wait) error = %v", err)
	}
	loopRun := testLoopRun(loopRunID, now, looppkg.StatusRunning)
	pinLoopRunDefinitionForTest(t, &loopRun, resolved)
	loopRun.WorkspaceID = "ws-a"
	loopRun.Inputs = map[string]any{"target_execution_id": targetExecutionID}
	created, err := globalDB.CreateLoopRunForStart(ctx, loopRun, dsl.ConcurrencyAllow)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart(%s) error = %v", loopRunID, err)
	}
	runner := newGlobalDBWatchEventsCoordinatorForTest(t, globalDB)
	claim, exec := claimCoordinatorExecutionForTest(ctx, t, globalDB, created.ID, now)
	plan, err := runner.Run(ctx, exec.ID)
	if err != nil {
		t.Fatalf("Run(%s) error = %v", loopRunID, err)
	}
	if !plan.Yield || !plan.GenerationInFlight || len(plan.NodeExecutions) != 0 {
		t.Fatalf("%s plan = yield:%v live:%v runs:%d, want one parked wait",
			loopRunID, plan.Yield, plan.GenerationInFlight, len(plan.NodeExecutions))
	}
	if _, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
		Fence: claimFenceForTest(claim),
		Plan:  plan,
		Actor: coordinatorActorContextForTest(),
		At:    now.Add(time.Second),
	}, looppkg.NewStoreFinalizer()); err != nil {
		t.Fatalf("ApplyLoopCoordinatorPlan(%s) error = %v", loopRunID, err)
	}
	return created
}

func parkWatchSourceLoopForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	now time.Time,
	loopRunID string,
) looppkg.Run {
	t.Helper()
	resolved, err := looppkg.NewCompiler().Compile(dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:        "watch_reviews",
					Class:     dsl.NodeClassSource,
					Kind:      string(dsl.SourceWatchSource),
					WatchSpec: map[string]any{"kind": "reviews"},
				},
				{
					ID:    "fix_review",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"ok": map[string]any{"value": true}},
					},
				},
			},
			Edges: []dsl.Edge{{From: "watch_reviews", To: "fix_review"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile(watch source) error = %v", err)
	}
	loopRun := testLoopRun(loopRunID, now, looppkg.StatusRunning)
	pinLoopRunDefinitionForTest(t, &loopRun, resolved)
	loopRun.WorkspaceID = "ws-a"
	created, err := globalDB.CreateLoopRunForStart(ctx, loopRun, dsl.ConcurrencyAllow)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart(%s) error = %v", loopRunID, err)
	}
	runner, err := looppkg.NewCoordinatorRunner(
		globalDB,
		globalDB,
		globalDB,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		looppkg.WithCoordinatorWatchPoller(watchpkg.PollerFunc(
			func(context.Context, watchpkg.PollRequest) (watchpkg.PollResponse, error) {
				return watchpkg.PollResponse{EventKey: "reviews:poll", StateDigest: "sha256:current"}, nil
			},
		)),
	)
	if err != nil {
		t.Fatalf("NewCoordinatorRunner(watch source) error = %v", err)
	}
	claim, exec := claimCoordinatorExecutionForTest(ctx, t, globalDB, created.ID, now)
	plan, err := runner.Run(ctx, exec.ID)
	if err != nil {
		t.Fatalf("Run(%s) error = %v", loopRunID, err)
	}
	result, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
		Fence: claimFenceForTest(claim),
		Plan:  plan,
		Actor: coordinatorActorContextForTest(),
		At:    now.Add(time.Second),
	}, looppkg.NewStoreFinalizer())
	if err != nil {
		t.Fatalf("ApplyLoopCoordinatorPlan(%s) error = %v", loopRunID, err)
	}
	if got, want := coordinatorResultStatus(t, &result), string(looppkg.StatusWatching); got != want {
		t.Fatalf("%s loop status = %q, want %q", loopRunID, got, want)
	}
	return created
}

func TestGlobalDBWatchEventsHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should decode watch event payload edge cases", func(t *testing.T) {
		t.Parallel()

		if payload, err := decodeWatchEventPayload(""); err != nil || len(payload) != 0 {
			t.Fatalf("decodeWatchEventPayload(empty) = (%#v, %v), want empty/nil", payload, err)
		}
		if payload, err := decodeWatchEventPayload("null"); err != nil || len(payload) != 0 {
			t.Fatalf("decodeWatchEventPayload(null) = (%#v, %v), want empty/nil", payload, err)
		}
		if _, err := decodeWatchEventPayload("{"); err == nil {
			t.Fatal("decodeWatchEventPayload(malformed) error = nil, want error")
		}
	})

	t.Run("Should build recovery coordinator wake keys", func(t *testing.T) {
		t.Parallel()

		got := watchEventsCoordinatorWakeKey(" loop-run-1 ", " watch_tasks ")
		want := "loop.coordinator.watch_events.loop-run-1.watch_tasks"
		if got != want {
			t.Fatalf("watchEventsCoordinatorWakeKey() = %q, want %q", got, want)
		}
	})

	t.Run("Should normalize benign recovery wake errors", func(t *testing.T) {
		t.Parallel()

		unexpected := errors.New("wake failed")
		cases := []struct {
			name    string
			err     error
			wantNil bool
		}{
			{name: "Should accept nil", err: nil, wantNil: true},
			{name: "Should swallow conflict", err: execution.ErrConflict, wantNil: true},
			{name: "Should swallow invalid transition", err: execution.ErrInvalidStatusTransition, wantNil: true},
			{name: "Should return unexpected errors", err: unexpected, wantNil: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				err := normalizeWatchEventsGapWakeError(tc.err)
				if (err == nil) != tc.wantNil {
					t.Fatalf("normalizeWatchEventsGapWakeError() = %v, wantNil %v", err, tc.wantNil)
				}
				if !tc.wantNil && !errors.Is(err, unexpected) {
					t.Fatalf("normalizeWatchEventsGapWakeError() = %v, want %v", err, unexpected)
				}
			})
		}
	})

	t.Run("Should summarize recovery event outcomes", func(t *testing.T) {
		t.Parallel()

		subscription := looppkg.ParkedWatchEventSubscription{NodeID: " watch_tasks "}
		cases := []struct {
			name      string
			eventType string
			want      string
		}{
			{
				name:      "Should summarize a matched gap",
				eventType: watchEventsMatchedEvent,
				want:      "watch-events gap matched for watch_tasks",
			},
			{
				name:      "Should summarize a wake error",
				eventType: watchEventsWakeErrorEvent,
				want:      "watch-events gap wake failed for watch_tasks",
			},
			{
				name:      "Should summarize a coalesced wake",
				eventType: watchEventsWakeCoalescedEvent,
				want:      "watch-events gap wake coalesced for watch_tasks",
			},
			{
				name:      "Should summarize an enqueued wake",
				eventType: watchEventsWakeEnqueuedEvent,
				want:      "watch-events gap wake enqueued for watch_tasks",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				if got := watchEventsGapSummary(tc.eventType, subscription); got != tc.want {
					t.Fatalf("watchEventsGapSummary() = %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("Should stringify optional recovery errors", func(t *testing.T) {
		t.Parallel()

		if got := watchEventsErrorString(nil); got != "" {
			t.Fatalf("watchEventsErrorString(nil) = %q, want empty", got)
		}
		if got, want := watchEventsErrorString(errors.New("boom")), "boom"; got != want {
			t.Fatalf("watchEventsErrorString(error) = %q, want %q", got, want)
		}
	})
}

func parkWatchEventsLoopForRecoveryTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	now time.Time,
	profileID string,
) (looppkg.Run, looppkg.RunID, string) {
	t.Helper()
	targetLoopID := seedTargetLoopRunForWatchTest(
		ctx, t, globalDB, "watch-recovery-target-loop", "ws-a", profileID, now,
	)
	const targetExecID = "exec-watch-recovery-target"
	resolved := compileWatchEventsIntegrationDefinitionForTest(t)
	loopRun := testLoopRun("watch-events-recovery", now, looppkg.StatusRunning)
	loopRun.ProfileID = profileID
	pinLoopRunDefinitionForTest(t, &loopRun, resolved)
	loopRun.WorkspaceID = "ws-a"
	loopRun.Inputs = map[string]any{"target_execution_id": targetExecID}
	created, err := globalDB.CreateLoopRunForStart(ctx, loopRun, dsl.ConcurrencyAllow)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart() error = %v", err)
	}
	runner := newGlobalDBWatchEventsCoordinatorForTest(t, globalDB)
	claim, exec := claimCoordinatorExecutionForTest(ctx, t, globalDB, created.ID, now)
	plan, err := runner.Run(ctx, exec.ID)
	if err != nil {
		t.Fatalf("Run(first) error = %v", err)
	}
	if plan.Terminal == nil || plan.Terminal.Status != string(looppkg.StatusWatching) {
		t.Fatalf("first terminal = %#v, want watching", plan.Terminal)
	}
	result, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
		Fence: claimFenceForTest(claim),
		Plan:  plan,
		Actor: coordinatorActorContextForTest(),
		At:    now.Add(time.Second),
	}, looppkg.NewStoreFinalizer())
	if err != nil {
		t.Fatalf("ApplyLoopCoordinatorPlan(first) error = %v", err)
	}
	if got, want := coordinatorResultStatus(t, &result), string(looppkg.StatusWatching); got != want {
		t.Fatalf("loop status = %q, want %q", got, want)
	}
	return created, targetLoopID, targetExecID
}

func parkWatchEventsLoopWithDefinitionForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	now time.Time,
	loopRunID string,
	inputs map[string]any,
	resolved *looppkg.ResolvedDefinition,
) looppkg.Run {
	t.Helper()
	loopRun := testLoopRun(loopRunID, now, looppkg.StatusRunning)
	pinLoopRunDefinitionForTest(t, &loopRun, resolved)
	loopRun.WorkspaceID = "ws-a"
	loopRun.Inputs = inputs
	created, err := globalDB.CreateLoopRunForStart(ctx, loopRun, dsl.ConcurrencyAllow)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart(%s) error = %v", loopRunID, err)
	}
	runner := newGlobalDBWatchEventsCoordinatorForTest(t, globalDB)
	claim, exec := claimCoordinatorExecutionForTest(ctx, t, globalDB, created.ID, now)
	plan, err := runner.Run(ctx, exec.ID)
	if err != nil {
		t.Fatalf("Run(%s first) error = %v", loopRunID, err)
	}
	if plan.Terminal == nil || plan.Terminal.Status != string(looppkg.StatusWatching) {
		t.Fatalf("%s first terminal = %#v, want watching", loopRunID, plan.Terminal)
	}
	result, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
		Fence: claimFenceForTest(claim),
		Plan:  plan,
		Actor: coordinatorActorContextForTest(),
		At:    now.Add(time.Second),
	}, looppkg.NewStoreFinalizer())
	if err != nil {
		t.Fatalf("ApplyLoopCoordinatorPlan(%s first) error = %v", loopRunID, err)
	}
	if got, want := coordinatorResultStatus(t, &result), string(looppkg.StatusWatching); got != want {
		t.Fatalf("%s loop status = %q, want %q", loopRunID, got, want)
	}
	return created
}

func claimAndRunWatchEventsWakeForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	loopRun looppkg.Run,
	wakeExec *execution.Execution,
	now time.Time,
	watchNodeID string,
) ([]looppkg.WatchEvent, map[string]looppkg.GenerationOutput) {
	t.Helper()
	runner := newGlobalDBWatchEventsCoordinatorForTest(t, globalDB)
	claim, claimed := claimExactLoopExecutionForTest(ctx, t, globalDB, loopRun, wakeExec.ID, now)
	plan, err := runner.Run(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("Run(%s) error = %v", wakeExec.ID, err)
	}
	if plan.Terminal != nil || plan.Yield {
		t.Fatalf("wake plan Terminal=%#v Yield=%v, want downstream enqueue", plan.Terminal, plan.Yield)
	}
	if got, want := len(plan.NodeExecutions), 1; got != want {
		t.Fatalf("wake NodeExecutions = %d, want %d", got, want)
	}
	result, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
		Fence: claimFenceForTest(claim),
		Plan:  plan,
		Actor: coordinatorActorContextForTest(),
		At:    now.Add(time.Second),
	}, looppkg.NewStoreFinalizer())
	if err != nil {
		t.Fatalf("ApplyLoopCoordinatorPlan(%s) error = %v", wakeExec.ID, err)
	}
	if got, want := len(result.EnqueuedExecutions), 1; got != want {
		t.Fatalf("wake EnqueuedExecutions = %d, want %d", got, want)
	}
	outputs, err := globalDB.ListGenerationOutputs(ctx, loopRun.WorkspaceID, loopRun.ID, 1)
	if err != nil {
		t.Fatalf("ListGenerationOutputs(%s) error = %v", loopRun.ID, err)
	}
	byNode := watchEventsGenerationOutputsByNode(outputs)
	watchOutput := byNode[watchNodeID]
	if watchOutput.Status != "succeeded" {
		t.Fatalf("%s output status = %q, want succeeded", watchNodeID, watchOutput.Status)
	}
	confirmed := decodeWatchEventsConfirmedRefForTest(t, watchOutput.OutputRef)
	var events []looppkg.WatchEvent
	if err := json.Unmarshal(confirmed.Events, &events); err != nil {
		t.Fatalf("Unmarshal confirmed events error = %v", err)
	}
	return events, byNode
}

func seedTargetLoopRunForWatchTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	id string,
	workspaceID string,
	profileID string,
	at time.Time,
) looppkg.RunID {
	t.Helper()
	if strings.TrimSpace(profileID) == "" {
		profileID = store.DefaultProfileID
	}
	ts := store.FormatTimestamp(at.UTC())
	if _, err := globalDB.db.ExecContext(
		ctx,
		`INSERT INTO loop_runs (
			id, profile_id, workspace_id, loop_name, status, last_progress_at,
			completed_at, inputs_json, created_at, started_at
		) VALUES (?, ?, ?, ?, 'done', ?, ?, '{}', ?, ?)`,
		id,
		profileID,
		workspaceID,
		id,
		ts,
		ts,
		ts,
		ts,
	); err != nil {
		t.Fatalf("seed target loop_runs(%s) error = %v", id, err)
	}
	return looppkg.RunID(id)
}

func appendLoopExecutionWatchEventForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	loopRunID looppkg.RunID,
	workspaceID string,
	execID string,
	kind string,
	nodeID string,
	errMsg string,
	at time.Time,
) {
	t.Helper()
	exec := &execution.Execution{
		ID:          execID,
		WorkspaceID: workspaceID,
		LoopRunID:   string(loopRunID),
		Kind:        execution.KindWorker,
		NodeID:      &nodeID,
		Attempt:     1,
		TokensUsed:  42,
		AgentName:   "coder",
	}
	if err := appendExecutionOutcomeEventWithExecutor(ctx, globalDB.db, exec, kind, errMsg, at); err != nil {
		t.Fatalf("appendExecutionOutcomeEventWithExecutor(%s) error = %v", execID, err)
	}
}

func appendCoordinatorWatchSummaryForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	event hookspkg.HookEvent,
	workspaceID string,
	coordinatorSessionID string,
	at time.Time,
) {
	t.Helper()
	content, err := json.Marshal(map[string]any{
		watchEventsPayloadAgentNameKey:            "coordinator-agent",
		watchEventsPayloadCoordinatorSessionIDKey: coordinatorSessionID,
		watchEventsPayloadWorkflowIDKey:           "wf-watch",
		watchEventsPayloadProviderKey:             "mock",
		watchEventsPayloadModelKey:                "mock-model",
		watchEventsPayloadDecisionKindKey:         "stop",
		watchEventsPayloadDecisionKey:             "stop after verification",
		watchEventsPayloadStopReasonKey:           "completed",
	})
	if err != nil {
		t.Fatalf("Marshal(coordinator watch content) error = %v", err)
	}
	summary := EventSummary{
		ProfileID:            store.DefaultProfileID,
		SessionID:            coordinatorSessionID,
		WorkspaceID:          workspaceID,
		Type:                 string(event),
		AgentName:            "coordinator-agent",
		Provider:             "mock",
		Outcome:              "info",
		HookEvent:            string(event),
		CoordinatorSessionID: coordinatorSessionID,
		WorkflowID:           "wf-watch",
		Summary:              "coordinator watch summary",
		Timestamp:            at,
	}
	summary.SetContent(content)
	if err := globalDB.WriteEventSummary(ctx, summary); err != nil {
		t.Fatalf("WriteEventSummary(%s) error = %v", event, err)
	}
}

func registerWatchSessionForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	sessionID string,
	workspaceID string,
	agentName string,
) {
	t.Helper()
	if err := globalDB.RegisterSession(ctx, new(SessionInfo{
		ProfileID:     store.DefaultProfileID,
		ID:            sessionID,
		Name:          sessionID,
		AgentName:     agentName,
		Provider:      "mock",
		RuntimeStatus: store.SessionRuntimeUnbound,
		WorkspaceID:   workspaceID,
		SessionType:   defaultSessionType,
		State:         globalDBSessionStateActive,
		Lineage:       store.NormalizeSessionLineage(sessionID, nil),
		CreatedAt:     time.Date(2026, 7, 9, 9, 30, 0, 0, time.UTC),
		UpdatedAt:     time.Date(2026, 7, 9, 9, 30, 0, 0, time.UTC),
	})); err != nil {
		t.Fatalf("RegisterSession(%s) error = %v", sessionID, err)
	}
}

// registerUserWatchSessionForTest registers one User session with the creation record that owns its event database.
func registerUserWatchSessionForTest(ctx context.Context, t *testing.T, globalDB *GlobalDB, sessionID string) {
	t.Helper()
	profile := store.SessionCreationProfile{
		Version: store.UserSessionCreationProfileVersion, AgentName: "coder", Provider: "claude",
		ProfileID: store.DefaultProfileID, WorkspaceID: workspaceaccess.UserSelector,
		CWD: t.TempDir(), Permissions: "approve-all",
	}
	ref, err := globalDB.PutSessionCreationProfile(ctx, profile)
	if err != nil {
		t.Fatalf("PutSessionCreationProfile(%s) error = %v", sessionID, err)
	}
	policy, err := profile.PolicySpecDigest()
	if err != nil {
		t.Fatalf("PolicySpecDigest(%s) error = %v", sessionID, err)
	}
	digest, err := profile.CreationDigest(store.SessionCreationOptions{SessionID: sessionID, SessionType: "user"})
	if err != nil {
		t.Fatalf("CreationDigest(%s) error = %v", sessionID, err)
	}
	info := sessionInfoForWorkspaceStateIndexTest(
		sessionID, "", globalDBSessionStateStopped, time.Date(2026, 7, 9, 9, 30, 0, 0, time.UTC),
	)
	if _, err := globalDB.RegisterSessionWithCreationIdentity(ctx, &info, store.SessionCreationIdentity{
		CreationProfileRef: ref, PolicySpecDigest: policy, CreationDigest: digest,
	}); err != nil {
		t.Fatalf("RegisterSessionWithCreationIdentity(%s) error = %v", sessionID, err)
	}
}

func appendSessionWatchEventForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	sessionID string,
	event store.SessionEvent,
) store.SessionEvent {
	t.Helper()
	sessionDir := filepath.Join(filepath.Dir(globalDB.path), "sessions", sessionID)
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", sessionDir, err)
	}
	owner, err := store.LookupSessionOwner(ctx, globalDB, globalDB, sessionID)
	if err != nil {
		t.Fatalf("LookupSessionOwner(%s) error = %v", sessionID, err)
	}
	writer, err := sessiondb.OpenSessionDB(ctx, owner.DatabaseOwner, store.SessionDBFile(sessionDir))
	if err != nil {
		t.Fatalf("OpenSessionDB(%s) error = %v", sessionID, err)
	}
	persisted, recordErr := writer.RecordPersisted(ctx, event)
	closeErr := writer.Close(ctx)
	if recordErr != nil {
		t.Fatalf("RecordPersisted(%s) error = %v", sessionID, recordErr)
	}
	if closeErr != nil {
		t.Fatalf("Close(session %s) error = %v", sessionID, closeErr)
	}
	return persisted
}

func compileWatchEventsIntegrationDefinitionForTest(t *testing.T) *looppkg.ResolvedDefinition {
	t.Helper()
	resolved, err := looppkg.NewCompiler().Compile(dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Inputs: map[string]dsl.Input{
			"target_execution_id": {Type: dsl.InputTypeString},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "watch_executions",
					Class: dsl.NodeClassSource,
					Kind:  string(dsl.SourceWatchEvents),
					Events: []dsl.EventSubscription{{
						Kind: string(hookspkg.HookLoopExecutionCompleted),
						Filter: "event.execution_id == inputs.target_execution_id" +
							" && " + `event.payload.kind == "worker"`,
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
			Edges: []dsl.Edge{{From: "watch_executions", To: "summarize"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile(watch-events integration) error = %v", err)
	}
	return resolved
}

func compileExecutionFailedWatchEventsIntegrationDefinitionForTest(t *testing.T) *looppkg.ResolvedDefinition {
	t.Helper()
	resolved, err := looppkg.NewCompiler().Compile(dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Inputs: map[string]dsl.Input{
			"target_execution_id": {Type: dsl.InputTypeString},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "watch_failed_executions",
					Class: dsl.NodeClassSource,
					Kind:  string(dsl.SourceWatchEvents),
					Events: []dsl.EventSubscription{{
						Kind: string(hookspkg.HookLoopExecutionFailed),
						Filter: "event.execution_id == inputs.target_execution_id" +
							" && " + `event.payload.error == "worker crashed"`,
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
			Edges: []dsl.Edge{{From: "watch_failed_executions", To: "summarize"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile(execution.failed watch-events integration) error = %v", err)
	}
	return resolved
}

func compileEventPostRecordWatchEventsIntegrationDefinitionForTest(t *testing.T) *looppkg.ResolvedDefinition {
	t.Helper()
	resolved, err := looppkg.NewCompiler().Compile(dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Inputs: map[string]dsl.Input{
			watchEventsPayloadSessionIDKey: {Type: dsl.InputTypeString},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "watch_session_events",
					Class: dsl.NodeClassSource,
					Kind:  string(dsl.SourceWatchEvents),
					Events: []dsl.EventSubscription{{
						Kind: string(hookspkg.HookEventPostRecord),
						Filter: "event.session_id == inputs.session_id" +
							" && " + `event.payload.record_type == "agent_message"`,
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
			Edges: []dsl.Edge{{From: "watch_session_events", To: "summarize"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile(event.post_record watch-events integration) error = %v", err)
	}
	return resolved
}

func compileAutomationWatchEventsIntegrationDefinitionForTest(t *testing.T) *looppkg.ResolvedDefinition {
	t.Helper()
	resolved, err := looppkg.NewCompiler().Compile(dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Inputs: map[string]dsl.Input{
			watchEventsPayloadJobIDKey: {Type: dsl.InputTypeString},
		},
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:    "watch_automation",
					Class: dsl.NodeClassSource,
					Kind:  string(dsl.SourceWatchEvents),
					Events: []dsl.EventSubscription{{
						Kind:   string(hookspkg.HookAutomationRunCompleted),
						Filter: "event.payload.job_id == inputs.job_id",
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
			Edges: []dsl.Edge{{From: "watch_automation", To: "summarize"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile(automation watch-events integration) error = %v", err)
	}
	return resolved
}

func newGlobalDBWatchEventsCoordinatorForTest(
	t *testing.T,
	globalDB *GlobalDB,
) *looppkg.CoordinatorRunner {
	t.Helper()
	runner, err := looppkg.NewCoordinatorRunner(
		globalDB,
		globalDB,
		globalDB,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		looppkg.WithCoordinatorWatchEventsLedger(globalDB),
	)
	if err != nil {
		t.Fatalf("NewCoordinatorRunner() error = %v", err)
	}
	return runner
}

func pinLoopRunDefinitionForTest(
	t *testing.T,
	run *looppkg.Run,
	resolved *looppkg.ResolvedDefinition,
) {
	t.Helper()
	if resolved == nil {
		t.Fatal("resolved Loop definition is required")
	}
	effective, err := looppkg.ResolveEffectiveConfig(
		resolved,
		looppkg.DefaultLoopDefaults(),
		nil,
		looppkg.LoopConfig{},
	)
	if err != nil {
		t.Fatalf("ResolveEffectiveConfig() error = %v", err)
	}
	snapshot, digest, err := looppkg.BuildExecutedDefinitionSnapshot(resolved, effective)
	if err != nil {
		t.Fatalf("BuildExecutedDefinitionSnapshot() error = %v", err)
	}
	run.DefinitionVersion = resolved.DefinitionVersion
	run.DefinitionDigest = digest
	run.DefinitionSnapshot = slices.Clone(snapshot)
}

func watchEventsGenerationOutputsByNode(
	outputs []looppkg.GenerationOutput,
) map[string]looppkg.GenerationOutput {
	byNode := make(map[string]looppkg.GenerationOutput, len(outputs))
	for _, output := range outputs {
		byNode[output.NodeID] = output
	}
	return byNode
}

type watchEventsConfirmedRefForTest struct {
	Kind    string           `json:"kind"`
	Events  json.RawMessage  `json:"events"`
	Cursors map[string]int64 `json:"cursors"`
}

func decodeWatchEventsConfirmedRefForTest(
	t *testing.T,
	ref string,
) watchEventsConfirmedRefForTest {
	t.Helper()
	var confirmed watchEventsConfirmedRefForTest
	if err := json.Unmarshal([]byte(ref), &confirmed); err != nil {
		t.Fatalf("Unmarshal watch-events confirmed ref error = %v", err)
	}
	if confirmed.Kind != "watch_events_confirmed" {
		t.Fatalf("watch-events ref kind = %q, want watch_events_confirmed", confirmed.Kind)
	}
	return confirmed
}

// maxLoopRunEventSeqForTest reads one run's persisted per-run ledger maximum so
// tests can pin preconditions about the per-run seq namespace.
func maxLoopRunEventSeqForTest(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	runID looppkg.RunID,
) int64 {
	t.Helper()
	var maxSeq int64
	if err := globalDB.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(seq), 0) FROM loop_run_events WHERE loop_run_id = ?`,
		runID,
	).Scan(&maxSeq); err != nil {
		t.Fatalf("read max loop run event seq for %q: %v", runID, err)
	}
	return maxSeq
}

func watchEventCountsByStream(events []looppkg.WatchEvent) map[string]int {
	counts := make(map[string]int)
	for _, event := range events {
		counts[event.Stream]++
	}
	return counts
}

func parkedWatchEventLoopRunIDs(entries []looppkg.ParkedWatchEventSubscription) []string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.LoopRunID)
	}
	return ids
}

func assertWatchEventRFC3339UTC(t *testing.T, value string) {
	t.Helper()
	if !strings.HasSuffix(value, "Z") {
		t.Fatalf("watch event at = %q, want UTC RFC3339 suffix", value)
	}
	if _, err := time.Parse(time.RFC3339Nano, value); err != nil {
		t.Fatalf("time.Parse(%q) error = %v", value, err)
	}
}

func TestGlobalDBWatchEventsReadMatchesShouldRejectInvalidQuery(t *testing.T) {
	t.Parallel()

	t.Run("Should reject missing or contradictory profile read scope", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		for _, test := range []struct {
			name      string
			readScope store.ReadScope
		}{
			{name: "missing", readScope: store.ReadScope{}},
			{
				name: "contradictory",
				readScope: store.ReadScope{
					ProfileID:   store.DefaultProfileID,
					AllProfiles: true,
				},
			},
		} {
			t.Run("Should reject "+test.name+" scope", func(t *testing.T) {
				t.Parallel()

				_, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
					ReadScope:   test.readScope,
					WorkspaceID: "ws-a",
					Streams:     map[string]int64{looppkg.WatchEventsLoopStream: 0},
					Kinds:       []string{loopRunEventExecutionCompleted},
					Limit:       1,
				})
				if !errors.Is(err, store.ErrReadScopeInvalid) {
					t.Fatalf("ReadMatches() error = %v, want %v", err, store.ErrReadScopeInvalid)
				}
			})
		}
	})

	t.Run("Should reject unsupported watch-events streams", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openLoopTestGlobalDB(t, "ws-a")
		_, err := globalDB.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-a",
			Streams:     map[string]int64{"unsupported": 0},
			Kinds:       []string{loopRunEventExecutionCompleted},
			Limit:       1,
		})
		if err == nil {
			t.Fatal("ReadMatches() error = nil, want validation error")
		}
	})
}
