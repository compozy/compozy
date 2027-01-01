package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestStopTransitionsToStoppedAndNotifies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		cause       StopCause
		wantReason  store.StopReason
		wantFailure store.FailureKind
	}{
		{
			name: "Should retain operator cancellation", cause: CauseUserRequested,
			wantReason: store.StopUserCanceled, wantFailure: store.FailureCanceled,
		},
		{
			name:  "Should retain automatic owner release without inventing success or cancellation",
			cause: CauseOwnerReleased, wantReason: store.StopOwnerReleased,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			sess := createSession(t, h)
			var err error
			if tc.cause == CauseUserRequested {
				err = h.manager.Stop(t.Context(), sess.ID)
			} else {
				err = h.manager.StopWithCause(t.Context(), sess.ID, tc.cause, "Loop session cleanup: terminal")
			}
			if err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			if _, ok := h.manager.Get(sess.ID); ok {
				t.Fatalf("Get(%q) after Stop() = found, want missing", sess.ID)
			}
			if got := h.notifier.stoppedCount(); got != 1 {
				t.Fatalf("stopped notifications = %d, want 1", got)
			}
			meta := readMeta(t, sess.MetaPath())
			if meta.State != string(StateStopped) {
				t.Fatalf("meta state = %q, want %q", meta.State, StateStopped)
			}
			if meta.StopReason == nil || *meta.StopReason != tc.wantReason {
				t.Fatalf("meta.StopReason = %#v, want %q", meta.StopReason, tc.wantReason)
			}
			if got := sess.Info().StopReason; got != tc.wantReason {
				t.Fatalf("session.Info().StopReason = %q, want %q", got, tc.wantReason)
			}
			var failureKind store.FailureKind
			if meta.Failure != nil {
				failureKind = meta.Failure.Kind
			}
			if failureKind != tc.wantFailure {
				t.Fatalf("session failure = %#v, want kind %q", meta.Failure, tc.wantFailure)
			}
			stopEvent := storedEventByType(t, readStoredEvents(t, sess), EventTypeSessionStopped)
			stopPayload := decodeStoredEventPayload(t, stopEvent)
			if got, want := stopPayload["stop_reason"], string(tc.wantReason); got != want {
				t.Fatalf("session_stopped stop_reason = %v, want %q", got, want)
			}
			if tc.cause == CauseOwnerReleased {
				if got := countTranscriptMarkers(t, h.manager, sess.ID, transcript.MarkerPromptInterrupted); got != 0 {
					t.Fatalf("operator interruption markers = %d, want 0 for automatic cleanup", got)
				}
			}
		})
	}
}

func TestStoppedSessionDiscardsLatePromptEvents(t *testing.T) {
	t.Parallel()
	t.Run("Should discard batched usage when stop closes its cost baseline read", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		ctx := testutil.Context(t)
		var before *Info
		active.setRecorder(&promptDeliveryQueryRecorder{
			EventRecorder: active.recorderHandle(),
			afterQueryRead: func(ctx context.Context) error {
				if err := h.manager.Stop(ctx, active.ID); err != nil {
					return err
				}
				before = active.Info()
				return store.ErrClosed
			},
		})
		turn := &promptTurnDispatchState{session: active, turnID: "late-cost-turn"}
		out := make(chan acp.AgentEvent, 2)
		event := acp.AgentEvent{
			Type:  acp.EventTypeUsage,
			Usage: &acp.TokenUsage{CostAmount: new(3.0), CostCurrency: new("USD")},
		}
		failure, errorText, stopPump := h.manager.handlePromptPumpChunkBatch(
			ctx,
			ctx,
			active,
			turn,
			out,
			&promptPumpLoopState{},
			[]acp.AgentEvent{event},
			&promptPumpFatal{},
		)
		if failure != nil || errorText != "" || stopPump {
			t.Fatalf("closed baseline became prompt failure: %v %q stop=%t", failure, errorText, stopPump)
		}
		after := active.Info()
		if len(out) != 0 || before.State != StateStopped || after.State != StateStopped ||
			after.StopReason != before.StopReason ||
			!reflect.DeepEqual(after.Failure, before.Failure) {
			t.Fatalf("late usage changed terminal state: before=%+v after=%+v", before, after)
		}
		if got := countTranscriptMarkers(t, h.manager, active.ID, transcript.MarkerPostStop); got != 1 {
			t.Fatalf("post-stop markers=%d, want 1", got)
		}
	})
	for _, tc := range []struct{ batched, postRecord bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		batched := tc.batched
		t.Run(
			fmt.Sprintf(
				"Should discard delayed delivery when stop completes during a hook with batch %t and post-record %t",
				batched,
				tc.postRecord,
			),
			func(t *testing.T) {
				t.Parallel()
				entered, release := make(chan struct{}), make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				t.Cleanup(unblock)
				var enterOnce sync.Once
				waitForRelease := func(ctx context.Context, recordType string) error {
					if recordType != acp.EventTypeAgentMessage {
						return nil
					}
					enterOnce.Do(func() { close(entered) })
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				dispatcher := &spyHookDispatcher{}
				if tc.postRecord {
					dispatcher.dispatchEventPostRecordFn = func(ctx context.Context, payload hookspkg.EventPostRecordPayload) (hookspkg.EventPostRecordPayload, error) {
						return payload, waitForRelease(ctx, payload.RecordType)
					}
				} else {
					dispatcher.dispatchEventPreRecordFn = func(ctx context.Context, payload hookspkg.EventPreRecordPayload) (hookspkg.EventPreRecordPayload, error) {
						return payload, waitForRelease(ctx, payload.RecordType)
					}
				}
				h := newHarness(t, WithHookSet(fullHookSet(dispatcher)))
				active := createSession(t, h)
				ctx := testutil.Context(t)
				out := make(chan acp.AgentEvent, 2)
				finished := make(chan error, 1)
				go func() {
					turn := &promptTurnDispatchState{session: active, turnID: "overlap-turn"}
					loop := &promptPumpLoopState{}
					event := acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "delayed output"}
					var failure *store.SessionFailure
					var errorText string
					var stopPump bool
					if batched {
						failure, errorText, stopPump = h.manager.handlePromptPumpChunkBatch(
							ctx, ctx, active, turn, out, loop, []acp.AgentEvent{event}, &promptPumpFatal{},
						)
					} else {
						failure, errorText, stopPump = h.manager.handlePromptPumpEvent(
							ctx, ctx, active, turn, out, loop, event, false, &promptPumpFatal{},
						)
					}
					if failure != nil || errorText != "" || stopPump {
						finished <- fmt.Errorf("discard became prompt failure: %v %q stop=%t", failure, errorText, stopPump)
						return
					}
					finished <- nil
				}()
				select {
				case <-entered:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if err := h.manager.Stop(ctx, active.ID); err != nil {
					t.Fatal(err)
				}
				before := active.Info()
				unblock()
				select {
				case err := <-finished:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				after := active.Info()
				if len(out) != 0 || after.State != StateStopped || after.StopReason != before.StopReason ||
					!reflect.DeepEqual(after.Failure, before.Failure) {
					t.Fatalf("post-stop event changed consumer or terminal state: %#v", after)
				}
				if got := countAgentEvents(
					h.notifier.eventsForSession(active.ID),
					acp.EventTypeAgentMessage,
				); got != 0 {
					t.Fatalf("post-stop agent message notifications = %d, want 0", got)
				}
				if got := countTranscriptMarkers(t, h.manager, active.ID, transcript.MarkerPostStop); got != 1 {
					t.Fatalf("post-stop markers = %d, want 1", got)
				}
				terminal := storedEventByType(t, readStoredEvents(t, active), EventTypeSessionStopped)
				for _, stored := range readStoredEvents(t, active) {
					if stored.Type == acp.EventTypeAgentMessage &&
						(!tc.postRecord || stored.Sequence >= terminal.Sequence) {
						t.Fatal("post-stop event persisted as agent output")
					}
				}
			},
		)
	}
	for _, eventType := range []string{acp.EventTypeAgentMessage, acp.EventTypeError, "batch"} {
		batched := eventType == "batch"
		name := "Should discard a late " + eventType + " without changing the stopped session"
		if batched {
			name = "Should discard a late chunk batch without changing the stopped session"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := createSession(t, h)
			ctx := testutil.Context(t)
			if err := h.manager.Stop(ctx, active.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			catalog, cancelCatalog, err := h.manager.SubscribeSessionCatalogEvents(ctx,
				CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: h.workspaceID})
			if err != nil {
				t.Fatal(err)
			}
			defer cancelCatalog()
			before := active.Info()
			turn := &promptTurnDispatchState{session: active, turnID: "late-turn"}
			loop := &promptPumpLoopState{}
			out := make(chan acp.AgentEvent, 2)
			event := acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "late output"}
			if eventType == acp.EventTypeError {
				event = acp.AgentEvent{
					Type:    eventType,
					Error:   "late failure",
					Failure: &store.SessionFailure{Kind: store.FailureProcess, Summary: "late failure"},
				}
			}
			var failure *store.SessionFailure
			var errorText string
			var stopPump bool
			if batched {
				failure, errorText, stopPump = h.manager.handlePromptPumpChunkBatch(
					ctx, ctx, active, turn, out, loop, []acp.AgentEvent{event, event}, &promptPumpFatal{},
				)
			} else {
				failure, errorText, stopPump = h.manager.handlePromptPumpEvent(
					ctx, ctx, active, turn, out, loop, event, false, &promptPumpFatal{},
				)
			}
			if failure != nil || errorText != "" || stopPump {
				t.Fatalf("late event became a prompt failure: %#v, %q", failure, errorText)
			}
			if len(out) != 0 {
				t.Fatal("late output reached the consumer")
			}
			after := active.Info()
			if after.State != StateStopped || after.StopReason != before.StopReason ||
				!reflect.DeepEqual(after.Failure, before.Failure) ||
				!after.UpdatedAt.Equal(before.UpdatedAt) ||
				h.notifier.stoppedCount() != 1 {
				t.Fatalf("late event changed terminal state: before %#v, after %#v", before, after)
			}
			if got := countTranscriptMarkers(t, h.manager, active.ID, transcript.MarkerPostStop); got != 1 {
				t.Fatalf("post-stop markers = %d, want 1", got)
			}
			select {
			case wake := <-catalog:
				if wake.Kind != CatalogEventUpserted || wake.SessionID != active.ID ||
					wake.WorkspaceID != h.workspaceID {
					t.Fatalf("post-stop catalog wake = %#v", wake)
				}
			default:
				t.Fatal("durable post-stop marker did not wake catalog consumers")
			}
			for _, stored := range readStoredEvents(t, active) {
				if stored.Type == acp.EventTypeAgentMessage {
					t.Fatal("late output persisted as an agent message")
				}
			}
		})
	}
}

func TestCompletedSpawnReapKeepsCleanTerminalProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a settled TTL reap clean across lifecycle projections", func(t *testing.T) {
		t.Parallel()

		wakeNotifier := &recordingSpawnWakeNotifier{}
		h := newHarness(t, WithSpawnWakeNotifier(wakeNotifier), WithSessionCatalog(newRecordingSessionCatalog()))
		parent := createSession(t, h)
		child, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
			ParentSessionID: parent.ID,
			AgentName:       "coder",
			Name:            "spawned-child",
			TTL:             time.Minute,
		})
		if err != nil {
			t.Fatalf("Spawn() error = %v", err)
		}

		if err := h.manager.StopWithSpawnTTL(
			testutil.Context(t),
			child.ID,
			"spawn_reaper:ttl_expired",
		); err != nil {
			t.Fatalf("StopWithSpawnTTL() error = %v", err)
		}

		meta := readMeta(t, child.MetaPath())
		if meta.StopReason == nil || *meta.StopReason != store.StopCompleted {
			t.Fatalf("meta.StopReason = %#v, want %q", meta.StopReason, store.StopCompleted)
		}
		if got, want := meta.StopDetail, "spawn_reaper:ttl_expired"; got != want {
			t.Fatalf("meta.StopDetail = %q, want %q", got, want)
		}
		if meta.Failure != nil {
			t.Fatalf("meta.Failure = %#v, want nil for clean TTL reap", meta.Failure)
		}
		if got := countTranscriptMarkers(t, h.manager, child.ID, transcript.MarkerPromptTimeout); got != 0 {
			t.Fatalf("prompt timeout markers = %d, want 0 for clean TTL reap", got)
		}
		if got := h.notifier.stoppedCount(); got != 1 {
			t.Fatalf("stopped notifications = %d, want 1", got)
		}
		parents, events := wakeNotifier.calls()
		if len(events) != 1 || len(parents) != 1 {
			t.Fatalf("spawn wakes = parents %#v events %#v, want one clean wake", parents, events)
		}
		if parents[0] != parent.ID || events[0].Reason != SpawnWakeReasonStopped ||
			events[0].Badge != BadgeStopped {
			t.Fatalf("spawn wake = parents %#v events %#v, want stopped wake", parents, events)
		}
	})
}

func TestActivateAndWatchUpdatesStateAndStartsWatcher(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	sessionDir := filepath.Join(h.homePaths.SessionsDir, "sess-helper")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(sessionDir) error = %v", err)
	}

	dbPath := store.SessionDBFile(sessionDir)
	recorder, err := sessiondb.OpenSessionDB(
		testutil.Context(t),
		testSessionDBOwner("sess-helper", h.workspaceID),
		dbPath,
	)
	if err != nil {
		t.Fatalf("OpenSessionDB() error = %v", err)
	}

	session := &Session{
		ID:          "sess-helper",
		Name:        "helper",
		AgentName:   "coder",
		WorkspaceID: h.workspaceID,
		Workspace:   h.workspace,
		Type:        SessionTypeUser,
		State:       StateStarting,
		CreatedAt:   time.Date(2026, 4, 6, 23, 0, 0, 0, time.UTC),
		UpdatedAt:   time.Date(2026, 4, 6, 23, 0, 0, 0, time.UTC),
		sessionDir:  sessionDir,
		metaPath:    store.SessionMetaFile(sessionDir),
		dbPath:      dbPath,
		recorder:    recorder,
	}

	if err := h.manager.reserveStart(testutil.Context(t), session.ID, h.workspaceID); err != nil {
		t.Fatalf("reserveStart() error = %v", err)
	}

	proc, err := h.driver.Start(testutil.Context(t), acp.StartOpts{
		AgentName: "coder",
		Command:   "fake-agent",
		Cwd:       h.workspace,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if err := h.manager.activateAndWatch(
		testutil.Context(t),
		session,
		proc,
		false,
		compozyconfig.ResolvedAgent{Name: "coder"},
		hookspkg.HookSessionPostCreate,
		false,
	); err != nil {
		t.Fatalf("activateAndWatch() error = %v", err)
	}

	if got := session.Info().State; got != StateActive {
		t.Fatalf("session state = %q, want %q", got, StateActive)
	}
	if got := session.Info().ACPSessionID; got != proc.SessionID {
		t.Fatalf("session ACPSessionID = %q, want %q", got, proc.SessionID)
	}
	if got, ok := h.manager.Get(session.ID); !ok || got != session {
		t.Fatalf("Get(%q) = (%v, %v), want active session", session.ID, got, ok)
	}
	if got := h.notifier.createdCount(); got != 1 {
		t.Fatalf("created notifications = %d, want 1", got)
	}
	if meta := readMeta(t, session.MetaPath()); meta.State != string(StateActive) {
		t.Fatalf("meta state = %q, want %q", meta.State, StateActive)
	}

	h.driver.lastProcess().exit()
	h.notifier.waitForStopped(t, session.ID)
	if _, ok := h.manager.Get(session.ID); ok {
		t.Fatalf("Get(%q) found session after stopped notification", session.ID)
	}
}

func TestActivateAndWatchRollsBackOnMetaWriteFailure(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	sessionDir := filepath.Join(t.TempDir(), "session")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(sessionDir) error = %v", err)
	}
	blockingPath := filepath.Join(sessionDir, "blocked-parent")
	if err := os.WriteFile(blockingPath, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("WriteFile(blockingPath) error = %v", err)
	}

	recorder, err := h.manager.openStore(
		testutil.Context(t),
		testSessionDBOwner("sess-rollback", h.workspaceID),
		filepath.Join(sessionDir, "events.db"),
	)
	if err != nil {
		t.Fatalf("openStore() error = %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if closeErr := recorder.Close(closeCtx); closeErr != nil {
			t.Errorf("Close(rollback recorder) cleanup error = %v", closeErr)
		}
	})

	session := &Session{
		ID:          "sess-rollback",
		AgentName:   "coder",
		WorkspaceID: h.workspaceID,
		Workspace:   h.workspace,
		Type:        SessionTypeUser,
		State:       StateStarting,
		CreatedAt:   time.Date(2026, 4, 6, 23, 0, 0, 0, time.UTC),
		UpdatedAt:   time.Date(2026, 4, 6, 23, 0, 0, 0, time.UTC),
		sessionDir:  sessionDir,
		metaPath:    filepath.Join(blockingPath, "session.json"),
		dbPath:      filepath.Join(sessionDir, "events.db"),
		recorder:    recorder,
	}

	proc, err := h.driver.Start(testutil.Context(t), acp.StartOpts{
		AgentName: "coder",
		Command:   "fake-agent",
		Cwd:       h.workspace,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if err := h.manager.reserveStart(testutil.Context(t), session.ID, session.WorkspaceID); err != nil {
		t.Fatalf("reserveStart() error = %v", err)
	}

	if err := h.manager.activateAndWatch(
		testutil.Context(t),
		session,
		proc,
		false,
		compozyconfig.ResolvedAgent{Name: "coder"},
		hookspkg.HookSessionPostCreate,
		false,
	); err == nil {
		t.Fatal("activateAndWatch() error = nil, want non-nil")
	}
	if _, ok := h.manager.Get(session.ID); ok {
		t.Fatalf("Get(%q) = active session, want rollback", session.ID)
	}
	if got := session.Info().State; got != StateStarting {
		t.Fatalf("session state after rollback = %q, want %q", got, StateStarting)
	}
	if got := session.processHandle(); got != nil {
		t.Fatalf("session process after rollback = %#v, want nil", got)
	}
	if h.driver.stopCalls != 1 {
		t.Fatalf("driver stop calls = %d, want 1", h.driver.stopCalls)
	}
}

func TestCleanupFailedStartRemovesSessionDir(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	recorder := &fakeEventRecorder{}
	proc, err := h.driver.Start(testutil.Context(t), acp.StartOpts{AgentName: "coder"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	sessionDir := filepath.Join(t.TempDir(), "failed-session")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(sessionDir) error = %v", err)
	}

	if err := h.manager.cleanupFailedStart(sessionDir, recorder, proc); err != nil {
		t.Fatalf("cleanupFailedStart(with dir) error = %v", err)
	}
	if h.driver.stopCalls != 1 {
		t.Fatalf("driver stop calls = %d, want 1", h.driver.stopCalls)
	}
	if recorder.closeCalls != 1 {
		t.Fatalf("recorder close calls = %d, want 1", recorder.closeCalls)
	}
	if _, err := os.Stat(sessionDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Stat(sessionDir) error = %v, want os.ErrNotExist", err)
	}
}

func TestCleanupFailedStartWithoutSessionDirSkipsRemoval(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	recorder := &fakeEventRecorder{}
	proc, err := h.driver.Start(testutil.Context(t), acp.StartOpts{AgentName: "coder"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	if err := h.manager.cleanupFailedStart("", recorder, proc); err != nil {
		t.Fatalf("cleanupFailedStart(without dir) error = %v", err)
	}
	if h.driver.stopCalls != 1 {
		t.Fatalf("driver stop calls = %d, want 1", h.driver.stopCalls)
	}
	if recorder.closeCalls != 1 {
		t.Fatalf("recorder close calls = %d, want 1", recorder.closeCalls)
	}
}

func TestAgentExitClassification(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		storeTimeout bool
		shutdown     bool
		restart      bool
		wantReason   store.StopReason
		wantDetail   string
		wantFailure  store.FailureKind
		wantCrash    bool
		wantErrorEvt bool
	}{
		{
			name:         "Should classify an agent exit while the daemon runs as a crash",
			wantReason:   store.StopAgentCrashed,
			wantDetail:   "boom",
			wantFailure:  store.FailureProcess,
			wantCrash:    true,
			wantErrorEvt: true,
		},
		{
			name:         "Should settle the same crash after a catalog timeout",
			storeTimeout: true,
			wantReason:   store.StopAgentCrashed,
			wantDetail:   "boom",
			wantFailure:  store.FailureProcess,
			wantCrash:    true,
			wantErrorEvt: true,
		},
		{
			name:        "Should classify an agent exit during daemon shutdown as stopped by the daemon",
			shutdown:    true,
			wantReason:  store.StopUserCanceled,
			wantDetail:  "daemon stopped by user",
			wantFailure: store.FailureCanceled,
		},
		{
			name:       "Should classify an agent exit during daemon restart as a restart interruption",
			shutdown:   true,
			restart:    true,
			wantReason: store.StopShutdown,
			wantDetail: "Interrupted by daemon restart.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var crashedHooks atomic.Int32
			hooks := newNativeHookDispatcher(t,
				[]hookspkg.HookDecl{{
					Name:         "observe-agent-crash",
					Event:        hookspkg.HookAgentCrashed,
					Mode:         hookspkg.HookModeSync,
					ExecutorKind: hookspkg.HookExecutorNative,
				}},
				map[string]hookspkg.Executor{
					"observe-agent-crash": hookspkg.NewTypedNativeExecutor(
						func(
							context.Context, hookspkg.RegisteredHook, hookspkg.AgentCrashedPayload,
						) (hookspkg.AgentCrashedPatch, error) {
							crashedHooks.Add(1)
							return hookspkg.AgentCrashedPatch{}, nil
						},
					),
				},
			)
			logs := diagnostics.NewTailBuffer(64 << 10)
			opts := []Option{WithHookSet(fullHookSet(hooks)), WithLogger(slog.New(slog.NewJSONHandler(logs, nil)))}
			var failed atomic.Bool
			if tc.storeTimeout {
				catalog := newRecordingSessionCatalog()
				catalog.updateHook = func(update store.SessionStateUpdate) error {
					if update.State == string(StateStopped) && failed.CompareAndSwap(false, true) {
						return context.DeadlineExceeded
					}
					return nil
				}
				opts = append(opts, WithSessionCatalog(catalog))
			}
			h := newHarness(t, opts...)
			session := createSession(t, h)
			if tc.shutdown {
				if err := h.manager.PrepareDaemonShutdown(t.Context(), tc.restart); err != nil {
					t.Fatalf("PrepareDaemonShutdown() error = %v", err)
				}
			}

			h.driver.lastProcess().crash(errors.New("boom"), "stderr trace")
			h.notifier.waitForStopped(t, session.ID)
			if tc.storeTimeout && !failed.Load() {
				t.Fatal("the stopped catalog write did not use the injected timeout")
			}
			if _, ok := h.manager.Get(session.ID); ok {
				t.Fatalf("Get(%q) found session after stopped notification", session.ID)
			}

			meta := readMeta(t, session.MetaPath())
			if meta.State != string(StateStopped) {
				t.Fatalf("meta state = %q, want %q", meta.State, StateStopped)
			}
			if meta.StopReason == nil || *meta.StopReason != tc.wantReason {
				t.Fatalf("meta.StopReason = %#v, want %q", meta.StopReason, tc.wantReason)
			}
			if meta.StopDetail != tc.wantDetail {
				t.Fatalf("meta.StopDetail = %q, want %q", meta.StopDetail, tc.wantDetail)
			}
			gotFailure := store.FailureKind("")
			crashBundle := ""
			if meta.Failure != nil {
				gotFailure, crashBundle = meta.Failure.Kind, meta.Failure.CrashBundlePath
			}
			if gotFailure != tc.wantFailure {
				t.Fatalf("meta.Failure = %#v, want kind %q", meta.Failure, tc.wantFailure)
			}
			if got := crashBundle != ""; got != tc.wantCrash {
				t.Fatalf("crash bundle path = %q, want present %v", crashBundle, tc.wantCrash)
			}
			wantHooks := int32(0)
			if tc.wantCrash {
				wantHooks = 1
			}
			if contents := logs.String(); strings.Count(contents, `"msg":"session.stopped"`) != 1 ||
				!strings.Contains(contents, `"stop_reason":"`+string(tc.wantReason)+`"`) {
				t.Fatalf("missing classified stop log: %s", contents)
			}
			if got := crashedHooks.Load(); got != wantHooks {
				t.Fatalf("agent.crashed hook calls = %d, want %d", got, wantHooks)
			}

			events := readStoredEvents(t, session)
			if got := containsEventType(events, acp.EventTypeError); got != tc.wantErrorEvt {
				t.Fatalf("stored crash error event present = %v, want %v: %#v", got, tc.wantErrorEvt, events)
			}
			stopPayload := decodeStoredEventPayload(t, storedEventByType(t, events, EventTypeSessionStopped))
			if got, want := stopPayload["stop_reason"], string(tc.wantReason); got != want {
				t.Fatalf("session_stopped stop_reason = %v, want %q", got, want)
			}
		})
	}
}

func TestDaemonShutdownExitReclassification(t *testing.T) {
	t.Parallel()

	t.Run("Should capture live sessions without opening the history directory", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
			WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace))
		ctx := t.Context()
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		h.driver.promptHook = restartPromptUntilProcessExit(t)
		stream, err := h.manager.Prompt(ctx, active.ID, "capture this live turn")
		if err != nil {
			t.Fatal(err)
		}
		turn := active.CurrentTurnID()
		// A regular file at the inventory path makes a directory scan fail.
		path := filepath.Join(t.TempDir(), "unavailable")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		original := h.manager.homePaths.SessionsDir
		h.manager.homePaths.SessionsDir = path
		err = h.manager.PrepareDaemonShutdown(ctx, true)
		h.manager.homePaths.SessionsDir = original
		if err != nil {
			t.Fatal(err)
		}
		if captured, err := h.manager.restartEventExists(
			ctx,
			active.ID,
			turn,
			restartInterruptedEvent,
		); err != nil ||
			!captured {
			t.Fatalf("live turn captured = %t, %v", captured, err)
		}
		if err := h.manager.StopWithCause(ctx, active.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
	})

	t.Run("Should keep a retried shutdown exit finalization interrupted", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})
		h.manager.markDaemonShutdown(false)
		session.setStopCause(CauseProcessExited)
		exitErr := errors.New("acp subprocess exited: signal: terminated")

		for attempt := range 2 {
			if got := h.manager.classifyDaemonShutdownExit(session, exitErr); got != nil {
				t.Fatalf("classifyDaemonShutdownExit(attempt %d) = %v, want nil", attempt, got)
			}
		}
		cause, detail := session.stopCauseDetail()
		if cause != CauseUserRequested || detail != "daemon stopped by user" {
			t.Fatalf("stop cause = %v %q, want user_requested %q", cause, detail, "daemon stopped by user")
		}
	})

	t.Run("Should keep an agent exit after the daemon's own shutdown stop interrupted", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})
		h.manager.markDaemonShutdown(true)
		cause, _ := DaemonShutdownStopCause(true)
		session.setStopCause(cause)

		exitErr := errors.New("acp subprocess exited: signal: terminated")
		if got := h.manager.classifyDaemonShutdownExit(session, exitErr); got != nil {
			t.Fatalf("classifyDaemonShutdownExit() = %v, want nil", got)
		}
		if got, _ := session.stopCauseDetail(); got != CauseShutdown {
			t.Fatalf("stop cause = %v, want %v", got, CauseShutdown)
		}
	})

	t.Run("Should keep an agent exit after a manager shutdown stop interrupted", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})
		// A daemon the user stopped labels its own stops user_requested; a shutdown stop is still one.
		h.manager.BeginDaemonShutdown(false)
		session.setStopCause(CauseShutdown)

		exitErr := errors.New("acp subprocess exited: signal: terminated")
		if got := h.manager.classifyDaemonShutdownExit(session, exitErr); got != nil {
			t.Fatalf("classifyDaemonShutdownExit() = %v, want nil", got)
		}
	})

	t.Run("Should keep an agent exit after a non-shutdown stop a failure", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		t.Cleanup(func() {
			reportSessionStop(t, h, session.ID)
		})
		session.setStopCause(CauseProcessExited)

		exitErr := errors.New("boom")
		if got := h.manager.classifyDaemonShutdownExit(session, exitErr); !errors.Is(got, exitErr) {
			t.Fatalf("classifyDaemonShutdownExit() = %v, want %v while the daemon runs", got, exitErr)
		}
	})
}

// Invariant: once daemon shutdown has begun no provider is spawned, and a start it refuses is an
// interruption: no session failure and no failure transcript row is retained.
// Owner: session lifecycle; canonical suite: manager_lifecycle_contract_test.go.
func TestDaemonShutdownRefusesProviderStarts(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse a resume after shutdown began without retaining a start failure", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		before := readStoredEvents(t, session)
		metaBefore := readMeta(t, session.MetaPath())
		h.driver.mu.Lock()
		startsBefore := len(h.driver.startCalls)
		h.driver.mu.Unlock()

		h.manager.BeginDaemonShutdown(true)
		if _, err := h.manager.Resume(testutil.Context(t), session.ID); !errors.Is(err, ErrDaemonShuttingDown) {
			t.Fatalf("Resume() error = %v, want %v", err, ErrDaemonShuttingDown)
		}

		h.driver.mu.Lock()
		startsAfter := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if startsAfter != startsBefore {
			t.Fatalf("driver start calls = %d, want %d: no provider starts during shutdown", startsAfter, startsBefore)
		}
		if _, active := h.manager.Get(session.ID); active {
			t.Fatal("refused start left the session active")
		}
		meta := readMeta(t, session.MetaPath())
		if !reflect.DeepEqual(meta.Failure, metaBefore.Failure) {
			t.Fatalf("meta.Failure = %#v, want the pre-resume %#v: shutdown is not a start failure",
				meta.Failure, metaBefore.Failure)
		}
		if meta.State != string(StateStopped) {
			t.Fatalf("meta state = %q, want %q", meta.State, StateStopped)
		}
		after := readStoredEvents(t, session)
		if got, want := countEventType(
			after,
			acp.EventTypeError,
		), countEventType(
			before,
			acp.EventTypeError,
		); got != want {
			t.Fatalf("stored error events = %d, want %d: a refused start is not a failure row", got, want)
		}
	})

	// Invariant: a start whose failure settles as a shutdown interruption retains no session
	// failure, yet its start run still reports the failure to a Stop that joins it.
	t.Run("Should keep the start failure in the run result of an interrupted settlement", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		closeFail := new(atomic.Bool)
		closeFail.Store(true)
		accepted.storage.recorder = &terminalCloseFailingRecorder{
			EventRecorder: accepted.storage.recorder,
			fail:          closeFail,
			closeErr:      errors.New("recorder close failed"),
			terminal:      true,
		}
		h.manager.BeginDaemonShutdown(true)

		failure := errors.New("startup failed")
		err := h.manager.discardAcceptedSessionStart(t.Context(), accepted, failure)
		if !accepted.cleanupPending {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		if !errors.Is(err, failure) {
			t.Fatalf("discardAcceptedSessionStart() error = %v, want %v", err, failure)
		}
		if runErr := waitForSessionStartRun(testutil.Context(t), accepted.run); !errors.Is(runErr, failure) {
			t.Fatalf("start run result = %v, want %v for a joining Stop", runErr, failure)
		}
		if accepted.retainedFailure != nil {
			t.Fatal("shutdown interruption retained a start failure")
		}
		wantCause, _ := DaemonShutdownStopCause(true)
		if got, _ := accepted.session.stopCauseDetail(); got != wantCause {
			t.Fatalf("stop cause = %v, want %v", got, wantCause)
		}
	})
}

func TestStopAndProcessExitFinalizeOnlyOnce(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)

	proceed := make(chan struct{})
	h.driver.stopHook = func(proc *fakeProcess) error {
		proc.crash(errors.New("boom"), "stderr trace")
		<-proceed
		return nil
	}

	stopDone := make(chan error, 1)
	go func() {
		stopDone <- h.manager.Stop(testutil.Context(t), session.ID)
	}()

	h.notifier.waitForStopped(t, session.ID)
	close(proceed)

	if err := <-stopDone; err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if got := h.notifier.stoppedCount(); got != 1 {
		t.Fatalf("stopped notifications = %d, want 1", got)
	}

	reopened, err := sessiondb.OpenSessionDB(
		testutil.Context(t),
		testSessionDBOwner(session.ID, session.WorkspaceID),
		session.DBPath(),
	)
	if err != nil {
		t.Fatalf("OpenSessionDB(reopen) error = %v", err)
	}
	defer func() {
		if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
			t.Errorf("Close(reopened session DB) cleanup error = %v", closeErr)
		}
	}()

	events, err := reopened.Query(testutil.Context(t), store.EventQuery{})
	if err != nil {
		t.Fatalf("Query(reopened) error = %v", err)
	}
	if got := countEventType(events, EventTypeSessionStopped); got != 1 {
		t.Fatalf("countEventType(session_stopped) = %d, want 1", got)
	}
	meta := readMeta(t, session.MetaPath())
	if meta.StopReason == nil {
		t.Fatal("meta.StopReason = nil, want non-nil")
	}
	if *meta.StopReason != store.StopUserCanceled {
		t.Fatalf("meta.StopReason = %q, want %q", *meta.StopReason, store.StopUserCanceled)
	}
}

func TestStopWaitsForProcessDoneAfterSuccessfulDriverStop(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)

	release := make(chan struct{})
	h.driver.stopHook = func(proc *fakeProcess) error {
		go func() {
			<-release
			proc.exit()
		}()
		return nil
	}

	stopCtx, cancel := context.WithTimeout(testutil.Context(t), defaultLifecycleTimeout)
	defer cancel()

	stopDone := make(chan error, 1)
	go func() {
		stopDone <- h.manager.Stop(stopCtx, session.ID)
	}()

	select {
	case err := <-stopDone:
		t.Fatalf("Stop() completed early with %v, want it blocked on process exit", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)

	if err := <-stopDone; err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	h.notifier.waitForStopped(t, session.ID)
	if _, ok := h.manager.Get(session.ID); ok {
		t.Fatalf("Get(%q) found session after stopped notification", session.ID)
	}
	if got := readMeta(t, session.MetaPath()).State; got != string(StateStopped) {
		t.Fatalf("meta.State = %q, want %q", got, StateStopped)
	}
}

func TestConcurrentCreateStopGet(t *testing.T) {
	h := newHarness(t)

	done := make(chan struct{})
	var readers sync.WaitGroup
	readers.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
				_ = h.manager.List()
				for _, info := range h.manager.List() {
					h.manager.Get(info.ID)
				}
			}
		}
	})

	const total = 8
	var workers sync.WaitGroup
	for index := range total {
		workers.Go(func() {
			session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder",
				Name:      fmt.Sprintf("session-%d", index),
				Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Errorf("Create(%d) error = %v", index, err)
				return
			}
			if _, ok := h.manager.Get(session.ID); !ok {
				t.Errorf("Get(%q) = missing after Create()", session.ID)
			}
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop(%q) error = %v", session.ID, err)
			}
		})
	}

	workers.Wait()
	close(done)
	readers.Wait()

	if list := h.manager.List(); len(list) != 0 {
		t.Fatalf("List() after concurrent stop = %d, want 0", len(list))
	}
}

func TestStopRequiresVerifiedProcessExit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		ctx   func(context.Context) context.Context
		cause StopCause
		actor string
	}{
		{
			name:  "Should record an extension stop before archiving a recovered logical session",
			ctx:   func(ctx context.Context) context.Context { return WithExtensionStopActor(ctx, "swarm") },
			cause: CauseUserRequested, actor: stopActorExtension + "swarm",
		},
		{
			name:  "Should record an agent stop of a recovered logical session",
			ctx:   func(ctx context.Context) context.Context { return WithActingSession(ctx, "sender") },
			cause: CauseUserRequested, actor: actingSessionActorKind,
		},
		{
			name: "Should record an automation stop of a recovered logical session",
			ctx:  WithAutomationStopActor, cause: CauseCompleted, actor: stopActorAutomation,
		},
		{
			name:  "Should record an operator stop of a recovered logical session",
			cause: CauseUserRequested, actor: stopActorHuman,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, active := restartAfterAcceptance(t)
			preStops := 0
			h.manager.hooks = fullHookSet(&spyHookDispatcher{
				dispatchSessionPreStopFn: func(
					_ context.Context, payload hookspkg.SessionPreStopPayload,
				) (hookspkg.SessionPreStopPayload, error) {
					preStops++
					payload.SessionName = "Renamed by hook"
					return payload, nil
				},
			})
			ctx := t.Context()
			if tc.ctx != nil {
				ctx = tc.ctx(ctx)
			}
			if err := h.manager.StopWithCause(ctx, active.ID, tc.cause, ""); err != nil {
				t.Fatal(err)
			}
			meta := readMeta(t, active.MetaPath())
			if meta.State != string(StateStopped) || meta.StopActor != tc.actor || meta.StopSeq != 1 {
				t.Fatalf("state = %s, actor = %q, sequence = %d", meta.State, meta.StopActor, meta.StopSeq)
			}
			if preStops != 1 || meta.Name != "Renamed by hook" {
				t.Fatalf("pre-stop dispatches = %d, name = %q", preStops, meta.Name)
			}
			rows, err := h.db.ListSessions(t.Context(), store.SessionListQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, ID: active.ID, Limit: 1,
			})
			if err != nil || len(rows) != 1 || rows[0].Name != meta.Name {
				t.Fatalf("catalog = %+v, %v, want the name %q", rows, err, meta.Name)
			}
			_, err = h.manager.SendPrompt(t.Context(), active.ID, SendPromptOpts{
				Message: "Respect the recorded stop", RefuseIfStoppedBy: []string{tc.actor},
			})
			if !errors.Is(err, ErrSessionStoppedByActor) {
				t.Fatalf("prompt after stop by %s = %v, want ErrSessionStoppedByActor", tc.actor, err)
			}
			archived, err := h.manager.Archive(t.Context(), h.workspaceID, active.ID)
			if err != nil || archived.ArchivedAt == nil || archived.StopActor != tc.actor ||
				archived.Name != meta.Name || len(h.driver.startCalls) != 0 {
				t.Fatalf("Archive() = %+v, %v, starts = %d", archived, err, len(h.driver.startCalls))
			}
		})
	}
	t.Run("Should keep a recovered logical session active when session.pre_stop refuses the stop", func(t *testing.T) {
		t.Parallel()
		h, active := restartAfterAcceptance(t)
		refused := errors.New("stop refused by the hook")
		h.manager.hooks = fullHookSet(&spyHookDispatcher{
			dispatchSessionPreStopFn: func(
				_ context.Context, payload hookspkg.SessionPreStopPayload,
			) (hookspkg.SessionPreStopPayload, error) {
				return payload, refused
			},
		})
		defer func() { h.manager.hooks = HookSet{} }()
		ctx := WithExtensionStopActor(t.Context(), "swarm")
		if err := h.manager.StopWithCause(ctx, active.ID, CauseUserRequested, ""); !errors.Is(err, refused) {
			t.Fatalf("StopWithCause() = %v, want the hook error", err)
		}
		if meta := readMeta(t, active.MetaPath()); meta.State != string(StateActive) || meta.StopSeq != 0 {
			t.Fatalf("state = %s, sequence = %d", meta.State, meta.StopSeq)
		}
	})
	t.Run("Should keep a recovered logical session active on daemon stops", func(t *testing.T) {
		t.Parallel()
		h, active := restartAfterAcceptance(t)
		for _, cause := range []StopCause{CauseShutdown, CauseInactivity, CauseProcessExited, CauseUserRequested} {
			err := h.manager.StopWithCause(WithDaemonStopActor(t.Context()), active.ID, cause, "")
			if !errors.Is(err, ErrSessionNotActive) {
				t.Fatalf("StopWithCause(%s) = %v, want ErrSessionNotActive", cause, err)
			}
		}
		if meta := readMeta(t, active.MetaPath()); meta.State != string(StateActive) || meta.StopSeq != 0 {
			t.Fatalf("state = %s, sequence = %d", meta.State, meta.StopSeq)
		}
	})

	for _, reason := range []store.StopReason{
		store.StopUserCanceled, store.StopTimeout, store.StopCompleted, store.StopHookStopped,
	} {
		t.Run(
			"Should preserve "+string(reason)+" when archiving a recovered stop with released identity",
			func(t *testing.T) {
				t.Parallel()
				catalog := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
				h := newHarness(t, WithSessionCatalog(catalog))
				active := createSession(t, h)
				if err := h.manager.Stop(t.Context(), active.ID); err != nil {
					t.Fatal(err)
				}
				meta := readMeta(t, active.MetaPath())
				meta.StopReason = &reason
				meta.StopDetail = "saved stop classification"
				meta.Failure = &store.SessionFailure{Kind: store.FailureCanceled, Summary: "saved failure"}
				wantFailure := store.CloneSessionFailure(meta.Failure)
				meta.State = string(StateStopping)
				meta.StopVerificationFailed = true
				if meta.RuntimeStatus != store.SessionRuntimeUnbound || meta.Liveness.SubprocessPID != 0 ||
					meta.Liveness.SubprocessStartedAt != nil {
					t.Fatalf("exit classification did not release identity: %#v", meta.Liveness)
				}
				if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
					t.Fatal(err)
				}
				manager := newManagerWithHarness(t, h, WithSessionCatalog(catalog))
				cleanupTestManager(t, manager)
				if err := manager.Stop(t.Context(), active.ID); err != nil {
					t.Fatalf("retry recovered stop: %v", err)
				}
				info, err := manager.ArchiveWithStop(t.Context(), h.workspaceID, active.ID)
				if err != nil {
					t.Fatalf("archive recovered stop: %v", err)
				}
				if info.State != StateStopped || info.StopVerificationFailed || info.ArchivedAt == nil {
					t.Fatalf("recovered stop not archived: %#v", info)
				}
				if info.StopReason != reason {
					t.Fatalf("recovery changed the recorded stop cause: %s", info.StopReason)
				}
				persisted := readMeta(t, active.MetaPath())
				if persisted.StopDetail != meta.StopDetail || !reflect.DeepEqual(persisted.Failure, wantFailure) {
					t.Fatalf("recovery changed saved detail or failure: %#v", persisted)
				}
			},
		)
	}
	t.Run("Should report a repeated verification cause once across stop phases and retries", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		cause := errors.New("process identity unavailable")
		stopErr := errors.New("provider stop refused")
		h.driver.stopHook = func(*fakeProcess) error { return stopErr }
		h.driver.mu.Lock()
		h.driver.verifyExitHook = func(*AgentProcess) (bool, error) { return false, cause }
		h.driver.mu.Unlock()
		t.Cleanup(func() { h.driver.mu.Lock(); h.driver.verifyExitHook = nil; h.driver.mu.Unlock() })
		for range 2 {
			err := h.manager.Stop(t.Context(), active.ID)
			if !errors.Is(err, ErrStopVerificationFailed) || !errors.Is(err, cause) || !errors.Is(err, stopErr) {
				t.Fatalf("verification identity lost: %v", err)
			}
			if strings.Count(err.Error(), cause.Error()) != 1 || strings.Count(err.Error(), stopErr.Error()) != 1 {
				t.Fatalf("repeated verification cause: %v", err)
			}
		}
	})
	t.Run("Should settle a recovered unverified stop only after exit proof", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := seedRecoveredUnverifiedStop(t, h)
		ctx := t.Context()
		if err := h.manager.RecoverPendingStops(ctx); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.SweepUnverifiedStops(ctx); err != nil {
			t.Fatal(err)
		}
		meta := readMeta(t, active.MetaPath())
		if !meta.StopVerificationFailed || meta.State != string(StateStopping) {
			t.Fatalf("missing proof: %+v", meta)
		}
		// A released, unbound runtime has already cleared both process identity fields.
		meta.Liveness = nil
		meta.RuntimeStatus = store.SessionRuntimeUnbound
		if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
			t.Fatal(err)
		}
		_, release, err := h.manager.lockConversationOperation(ctx, active.ID)
		if err != nil {
			t.Fatal(err)
		}
		err = h.manager.SweepUnverifiedStops(ctx)
		waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		stopErr := h.manager.RequestStopWithCause(waitCtx, active.ID, CauseSpawnTTLExpired, "")
		cancel()
		release()
		if err != nil {
			t.Fatal(err)
		}
		if !errors.Is(stopErr, context.DeadlineExceeded) {
			t.Fatalf("stop during contention: %v", stopErr)
		}
		if _, err := h.manager.AwaitStopped(ctx, active.ID); !errors.Is(err, ErrStopVerificationFailed) {
			t.Fatalf("lost the unverified stop during contention: %v", err)
		}
		if err := h.manager.SweepUnverifiedStops(ctx); err != nil {
			t.Fatal(err)
		}
		if got := readMeta(t, active.MetaPath()); got.State != string(StateStopped) || got.StopVerificationFailed {
			t.Fatalf("after release: %+v", got)
		}
	})
	t.Run("Should preserve an acknowledged stop until a new request or verified exit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, _ := newMentionHarness(t)
		active := createSession(t, h)
		var exited atomic.Bool
		h.driver.mu.Lock()
		h.driver.verifyExitHook = func(*AgentProcess) (bool, error) { return exited.Load(), nil }
		h.driver.mu.Unlock()
		t.Cleanup(func() { h.driver.mu.Lock(); h.driver.verifyExitHook = nil; h.driver.mu.Unlock() })
		h.driver.stopHook = func(*fakeProcess) error { return errors.New("stop remains unverified") }
		failStop := func() {
			t.Helper()
			if err := h.manager.Stop(ctx, active.ID); !errors.Is(err, ErrStopVerificationFailed) {
				t.Fatalf("Stop: %v", err)
			}
			if !AttentionAcknowledgeable(active.Info()) {
				t.Fatal("new stop failure did not require attention")
			}
		}
		failStop()
		seen, err := h.manager.MarkAttentionSeenWithOptions(
			ctx,
			active.ID,
			AttentionSeenOptions{AcknowledgeBlockers: true},
		)
		if err != nil || !AttentionAcknowledged(seen) {
			t.Fatalf("mark stop seen: %+v, %v", seen, err)
		}
		for range 2 {
			if err := h.manager.SweepUnverifiedStops(ctx); err != nil {
				t.Fatal(err)
			}
			current := active.Info()
			if !AttentionAcknowledged(current) || current.BlockerRevision != seen.BlockerRevision ||
				!current.StopVerificationFailed ||
				current.State != StateStopping {
				t.Fatalf("recheck changed acknowledgement: %+v", current)
			}
		}
		if _, err := h.manager.Archive(ctx, h.workspaceID, active.ID); err == nil {
			t.Fatal("archived an unverified stop")
		}
		if err := h.manager.Delete(ctx, active.ID); err == nil {
			t.Fatal("deleted an unverified stop")
		}
		failStop()
		if active.Info().BlockerRevision <= seen.BlockerRevision {
			t.Fatal("a new stop request reused the acknowledged revision")
		}
		exited.Store(true)
		if err := h.manager.SweepUnverifiedStops(ctx); err != nil {
			t.Fatal(err)
		}
		if got := active.Info(); got.State != StateStopped || got.StopVerificationFailed {
			t.Fatalf("after verified exit: %+v", got)
		}
	})
	t.Run("Should retain stopping until process death is verified", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		h.driver.mu.Lock()
		h.driver.verifyExitHook = func(*AgentProcess) (bool, error) { return false, nil }
		h.driver.mu.Unlock()
		t.Cleanup(func() { h.driver.mu.Lock(); h.driver.verifyExitHook = nil; h.driver.mu.Unlock() })
		h.driver.stopHook = func(*fakeProcess) error {
			if !active.Info().StopEscalated || !readMeta(t, active.MetaPath()).StopEscalated {
				t.Error("forced signal preceded durable escalation")
			}
			if got := countEventType(readStoredEvents(t, active), eventspkg.SessionStopEscalated); got != 1 {
				t.Errorf("escalation events before forced signal = %d", got)
			}
			return errors.New("forced stop remains unverified")
		}
		err := h.manager.Stop(t.Context(), active.ID)
		if !errors.Is(err, ErrStopVerificationFailed) {
			t.Fatalf("Stop() = %v, want verification failure", err)
		}
		if active.Info().State != StateStopping {
			t.Fatalf("state = %s, want stopping", active.Info().State)
		}
		if !active.Info().StopEscalated || !readMeta(t, active.MetaPath()).StopEscalated {
			t.Fatal("exhausted stop escalation was not persisted")
		}
		if BadgeForInfo(active.Info()) != BadgeNeedsAttention ||
			ClassForBadge(BadgeForInfo(active.Info())) != AttentionNeedsYou {
			t.Fatal("unverified stop did not require nonterminal attention")
		}
		if !active.Info().StopVerificationFailed || !readMeta(t, active.MetaPath()).StopVerificationFailed {
			t.Fatal("exhausted stop attention was not persisted")
		}
		if meta := readMeta(t, active.MetaPath()); meta.State != string(StateStopping) {
			t.Fatalf("persisted state = %s, want stopping", meta.State)
		}
		if got := h.notifier.stoppedCount(); got != 0 {
			t.Fatalf("stopped notifications = %d", got)
		}
		events, err := active.recorderHandle().Query(t.Context(), store.EventQuery{})
		if err != nil {
			t.Fatal(err)
		}
		if got := countEventType(events, EventTypeSessionStopped); got != 0 {
			t.Fatalf("terminal events = %d", got)
		}
		if countEventType(events, eventspkg.SessionStopEscalated) != 2 ||
			countEventType(events, eventspkg.SessionStopVerificationFailed) != 1 {
			t.Fatal("exhausted stop did not persist both escalation phases and verification failure")
		}
		for _, stored := range events {
			if stored.Type != eventspkg.SessionStopEscalated && stored.Type != eventspkg.SessionStopVerificationFailed {
				continue
			}
			event, err := transcript.UnmarshalAgentEvent(stored.Content)
			if err != nil {
				t.Fatal(err)
			}
			var payload stopEventPayload
			if err := json.Unmarshal(event.Raw, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.WorkspaceID != active.WorkspaceID || payload.SessionID != active.ID ||
				payload.TurnID != stored.TurnID || payload.Scope != "session" || payload.Cause != CauseUserRequested {
				t.Fatalf("stop correlation = %#v", payload)
			}
			if stored.Type == eventspkg.SessionStopVerificationFailed &&
				payload.ReasonCode != "stop_verification_failed" {
				t.Fatalf("verification diagnostic = %#v", payload)
			}
		}

		if err := h.manager.WaitForFinalizations(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.driver.mu.Lock()
		h.driver.verifyExitHook = nil
		h.driver.mu.Unlock()
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatalf("verified retry: %v", err)
		}
		if active.Info().StopVerificationFailed || readMeta(t, active.MetaPath()).StopVerificationFailed {
			t.Fatal("verified retry retained stop attention")
		}
		if got := h.notifier.stoppedCount(); got != 1 {
			t.Fatalf("verified stopped notifications = %d, want 1", got)
		}
	})
}

// TestSharedSessionStopOperation verifies durable stop intent and shared recovery settlement.
func TestSharedSessionStopOperation(t *testing.T) {
	if os.Getenv("COMPOZY_TEST_LATE_ACP_CHILD") == "1" {
		// This child must stay alive until the manager terminates it.
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		<-timer.C
		return
	}
	// Invariant: failed activation cannot roll back an admitted Stop. Owner: Manager startup/Stop lifecycle.
	t.Run("Should converge Stop during failed activation persistence", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		accepted := prepareLifecycleStart(t, h)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		persistErr := errors.New("activation catalog write failed")
		catalog.registerHook = func(_ context.Context, info *store.SessionInfo) error {
			if info.State == string(StateActive) {
				close(entered)
				<-release
				return persistErr
			}
			return nil
		}
		created := make(chan error, 1)
		go func() { created <- h.manager.runAcceptedSessionStart(accepted) }()
		<-entered
		committed := make(chan struct{})
		stopped := make(chan error, 1)
		go func() {
			_, err := h.manager.requestGuardedSessionStop(
				t.Context(), accepted.session.ID, CauseUserRequested, "operator stop", nil,
				func() { close(committed) },
			)
			stopped <- err
		}()
		<-committed
		unblock()
		if err := <-stopped; err != nil {
			t.Fatal(err)
		}
		if err := <-created; err != nil {
			t.Fatalf("canceled activation = %v, want settled Stop", err)
		}
		outcome, err := h.manager.AwaitStopped(t.Context(), accepted.session.ID)
		if err != nil || !outcome.Verified || outcome.FinalState != StateStopped ||
			outcome.Cause != CauseUserRequested {
			t.Fatalf("stop after failed activation = %+v, %v", outcome, err)
		}
		if _, active := h.manager.Get(accepted.session.ID); active {
			t.Fatal("failed activation retained the stopped session")
		}
		meta := readMeta(t, accepted.session.MetaPath())
		if meta.State != string(StateStopped) || meta.StopReason == nil || *meta.StopReason != store.StopUserCanceled {
			t.Fatalf("failed activation lost stop classification: %+v", meta)
		}
		if countEventType(readStoredEvents(t, accepted.session), EventTypeSessionStopped) != 1 ||
			h.notifier.createdCount() != 0 || h.notifier.stoppedCount() != 1 {
			t.Fatal("failed activation did not publish exactly one terminal lifecycle")
		}
	})

	// Invariant: startup Stop admission holds the launch gate and dispatches pre_stop once.
	// Owner/canonical suite: shared Manager Stop lifecycle.
	for _, state := range []State{StateStarting, StateActive} {
		t.Run("Should route normal stop preparation through a pending startup gate "+string(state), func(t *testing.T) {
			t.Parallel()
			var preStops atomic.Int32
			hooks := &spyHookDispatcher{
				dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
					preStops.Add(1)
					return payload, nil
				},
			}
			h := newHarness(t, WithHookSet(fullHookSet(hooks)))
			accepted := prepareLifecycleStart(t, h)
			if state == StateActive {
				proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-uncommitted-active")
				h.driver.processes[proc.handle] = proc
				accepted.proc = proc.handle
				if err := accepted.session.activateWithProcess(proc.handle, h.manager.now(), true, false); err != nil {
					t.Fatal(err)
				}
			}
			run, owned := h.manager.claimSessionStopRun(accepted.session.ID)
			if !owned {
				t.Fatal("stop admission was not owned")
			}
			// Model a stop claimed on the preceding session before this replacement was admitted.
			h.manager.mu.Lock()
			run.session = &Session{ID: accepted.session.ID}
			h.manager.mu.Unlock()
			release, err := acquireSessionStartLaunchCommit(t.Context(), accepted.run)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			observed := &stopRecheckObservedContext{
				Context:   testutil.Context(t),
				entered:   make(chan struct{}),
				rechecked: make(chan struct{}),
			}
			prepared := make(chan struct{})
			go func() { h.manager.prepareSessionStopRun(observed, run, CauseUserRequested, ""); close(prepared) }()
			<-observed.rechecked
			if accepted.session.Info().State != state {
				t.Fatal("normal preparation bypassed the startup gate")
			}
			if preStops.Load() != 0 {
				t.Fatal("pre_stop escaped the launch gate")
			}
			worker := make(chan struct{})
			go func() {
				defer close(worker)
				<-accepted.run.ctx.Done()
				err := h.manager.settleAcceptedSessionStartFailure(accepted, context.Canceled)
				if !accepted.cleanupPending {
					h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
				}
			}()
			awaitCtx := &resumeWaitObservedContext{Context: testutil.Context(t), entered: make(chan struct{})}
			waited := make(chan error, 1)
			go func() {
				outcome, err := h.manager.AwaitStopped(awaitCtx, accepted.session.ID)
				if err == nil && !outcome.Verified {
					err = errors.New("retargeted stop was not verified")
				}
				waited <- err
			}()
			select {
			case <-awaitCtx.entered:
			case err := <-waited:
				t.Fatalf("wait rejected an in-progress retarget: %v", err)
			}
			release()
			<-prepared
			if err := <-waited; err != nil {
				t.Fatal(err)
			}
			outcome, err := h.manager.AwaitStopped(testutil.Context(t), accepted.session.ID)
			if err != nil || !outcome.Verified || outcome.Cause != CauseUserRequested {
				t.Fatalf("replacement startup stop = %+v, %v", outcome, err)
			}
			<-worker
			if countEventType(readStoredEvents(t, accepted.session), acp.EventTypeError) != 0 {
				t.Fatal("replacement cancellation became a startup failure")
			}
			wantPreStops := int32(0)
			if state == StateActive {
				wantPreStops = 1
			}
			if got := preStops.Load(); got != wantPreStops {
				t.Fatalf("pre_stop dispatches = %d, want %d", got, wantPreStops)
			}
		})
	}

	// Invariant: a verified captured process cannot block terminal recovery on a later lookup failure.
	t.Run("Should reuse exact process exit proof during canceled terminal recovery", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-exit-proof")
		proc.exit()
		h.driver.processes[proc.handle] = proc
		accepted.proc = proc.handle
		var calls atomic.Int32
		var lookupFailed atomic.Bool
		lookupFailed.Store(true)
		defer lookupFailed.Store(false)
		h.driver.verifyExitHook = func(*AgentProcess) (bool, error) {
			if calls.Add(1) > 1 && lookupFailed.Load() {
				return false, errors.New("process lookup unavailable after verified exit")
			}
			return true, nil
		}
		path := h.manager.recoveredStopReceiptPath(accepted.session.ID)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		remove := sync.OnceFunc(func() {
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
		})
		defer remove()
		if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		err := h.manager.settleAcceptedSessionStartFailure(accepted, context.Canceled)
		if !accepted.cleanupPending {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		if !accepted.cleanupPending || !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("terminal receipt failure lost its owner: %v", err)
		}
		remove()
		ctx, cancel := context.WithTimeout(testutil.Context(t), time.Second)
		defer cancel()
		if err := waitForSessionStartRun(ctx, accepted.run); err != nil {
			t.Fatal(err)
		}
		h.driver.mu.Lock()
		stops := h.driver.stopCalls
		h.driver.mu.Unlock()
		if calls.Load() != 1 || stops != 0 {
			t.Fatalf("verified process was reacquired: lookups=%d stops=%d", calls.Load(), stops)
		}
		if countEventType(readStoredEvents(t, accepted.session), EventTypeSessionStopped) != 1 {
			t.Fatal("terminal recovery did not persist one stop event")
		}
	})

	// Invariant: proof retained after a replacement must describe the process actually verified.
	// Owner/canonical suite: shared Manager Stop, through canceled-start recovery.
	t.Run("Should terminate replacement during canceled recovery after old exit proof", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		old := newFakeProcess("coder", "fake-agent", h.workspace, "acp-old-proof")
		replacement := newFakeProcess("coder", "fake-agent", h.workspace, "acp-replacement-proof")
		h.driver.processes[old.handle], h.driver.processes[replacement.handle] = old, replacement
		accepted.proc = old.handle
		if err := accepted.session.activateWithProcess(old.handle, h.manager.now(), true, false); err != nil {
			t.Fatal(err)
		}
		old.exit()
		var replaced atomic.Bool
		h.driver.verifyExitHook = func(proc *AgentProcess) (bool, error) {
			if proc == old.handle && replaced.CompareAndSwap(false, true) {
				accepted.session.mu.Lock()
				accepted.session.process = replacement.handle
				accepted.session.mu.Unlock()
			}
			return isProcessDone(proc), nil
		}
		defer replacement.exit()
		if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		err := h.manager.settleAcceptedSessionStartFailure(accepted, context.Canceled)
		if !accepted.cleanupPending {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		outcome, err := h.manager.AwaitStopped(testutil.Context(t), accepted.session.ID)
		if err != nil || !outcome.Verified || !isProcessDone(replacement.handle) {
			t.Fatalf("replacement recovery released a live process: %+v, %v", outcome, err)
		}
		if !signalClosed(accepted.run.done) || readMeta(t, accepted.session.MetaPath()).State != string(StateStopped) ||
			countEventType(readStoredEvents(t, accepted.session), EventTypeSessionStopped) != 1 {
			t.Fatal("replacement recovery did not persist and settle once")
		}
	})

	// Invariant: missing metadata cannot release an unverified process, with or without accepted Stop.
	for _, tc := range []struct {
		stopAccepted bool
		captured     string
	}{
		{false, "live"}, {true, "live"}, {false, "nil"}, {true, "nil"}, {false, "verified"}, {true, "verified"},
	} {
		stopAccepted := tc.stopAccepted
		t.Run(
			fmt.Sprintf(
				"Should retain canceled non-stop cleanup until process exit despite missing metadata and Stop %t captured %s",
				stopAccepted,
				tc.captured,
			),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t, WithSessionCatalog(newRecordingSessionCatalog()))
				accepted := prepareLifecycleStart(t, h)
				proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-missing-meta")
				h.driver.processes[proc.handle] = proc
				accepted.proc = proc.handle
				if tc.captured != "live" {
					accepted.session.mu.Lock()
					accepted.session.process = proc.handle
					accepted.session.mu.Unlock()
					accepted.proc = nil
					if tc.captured == "verified" {
						old := newFakeProcess("coder", "fake-agent", h.workspace, "acp-old-missing-meta")
						old.exit()
						accepted.proc = old.handle
						accepted.session.retainVerifiedStopOutcome(old.handle, StopOutcome{Verified: true})
					}
				}
				if stopAccepted {
					if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
						t.Fatal(err)
					}
				}
				if err := h.manager.cleanupFailedStart("", accepted.storage.recorder, nil); err != nil {
					t.Fatal(err)
				}
				accepted.storage.recorder = nil
				accepted.session.setRecorder(nil)
				if err := h.manager.sessionCatalog.DeleteSession(t.Context(), accepted.session.ID); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(accepted.session.MetaPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				entered, release := make(chan struct{}), make(chan struct{})
				unblock := sync.OnceFunc(func() { proc.exit(); close(release) })
				defer unblock()
				var calls atomic.Int32
				h.driver.stopHook = func(*fakeProcess) error {
					if calls.Add(1) == 3 {
						close(entered)
						<-release
					}
					return errors.New("forced stop refused")
				}
				h.driver.cancelHook = func(*fakeProcess) error { return errors.New("cooperative cancel refused") }
				h.driver.killHook = func(*fakeProcess) error { return errors.New("kill refused") }
				if !stopAccepted {
					accepted.run.cancel(errors.New("startup caller canceled without Stop"))
				}
				h.manager.deferFailedStartCleanup(accepted, errors.New("startup failed"))
				select {
				case <-entered:
				case <-accepted.run.done:
					t.Fatal("canceled startup released an unverified process")
				case <-t.Context().Done():
					t.Fatal(t.Context().Err())
				}
				if _, ok := h.manager.Get(accepted.session.ID); !ok {
					t.Fatal("missing metadata released process ownership")
				}
				unblock()
				if err := waitForSessionStartRun(
					testutil.Context(t),
					accepted.run,
				); !errors.Is(
					err,
					ErrRecoveryPersistence,
				) {
					t.Fatalf("missing metadata diagnostic = %v", err)
				}
			},
		)
	}

	// Invariant: Stop accepted during an in-flight cleanup must still reach bounded process termination.
	t.Run("Should yield an in-flight process join when Stop is accepted", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-inflight-join")
		h.driver.processes[proc.handle] = proc
		accepted.proc = proc.handle
		entered, release, killed := make(chan struct{}), make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { proc.exit(); close(release) })
		defer unblock()
		signalEntered := sync.OnceFunc(func() { close(entered) })
		signalKilled := sync.OnceFunc(func() { close(killed) })
		h.driver.stopHook = func(*fakeProcess) error { signalEntered(); <-release; return nil }
		h.driver.killHook = func(proc *fakeProcess) error { proc.exit(); signalKilled(); return nil }
		h.manager.deferFailedStartCleanup(accepted, errors.New("startup failed"))
		<-entered
		if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(testutil.Context(t), TerminationBudget(h.manager.stopConfig)+time.Second)
		defer cancel()
		select {
		case <-killed:
		case <-ctx.Done():
			t.Fatal("in-flight join prevented the accepted Stop from reaching Kill")
		}
		outcome, err := h.manager.AwaitStopped(ctx, accepted.session.ID)
		if err != nil || !outcome.Verified {
			t.Fatalf("in-flight join stop = %+v, %v", outcome, err)
		}
		pendingCtx, cancelPending := context.WithCancel(t.Context())
		cancelPending()
		if err := h.manager.WaitForPromptDrains(pendingCtx); !errors.Is(err, context.Canceled) {
			t.Fatalf("blocked Stop transport lost its owner: %v", err)
		}
		unblock()
		if err := h.manager.WaitForPromptDrains(testutil.Context(t)); err != nil {
			t.Fatal(err)
		}
	})

	// Invariant: a cached receipt cannot certify a replacement target selected after Stop was claimed.
	for _, sameSession := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should verify a retargeted stop despite a cached receipt with same session %t", sameSession),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				accepted := prepareLifecycleStart(t, h)
				proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-retarget-receipt")
				defer proc.exit()
				h.driver.processes[proc.handle] = proc
				if err := accepted.session.activateWithProcess(proc.handle, h.manager.now(), true, false); err != nil {
					t.Fatal(err)
				}
				accepted.run.activationCommitted.Store(true)
				h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, nil)
				run, owned := h.manager.claimSessionStopRun(accepted.session.ID)
				if !owned {
					t.Fatal("stop admission was not owned")
				}
				if sameSession {
					old := newFakeProcess("coder", "fake-agent", h.workspace, "acp-old-receipt")
					old.exit()
					accepted.session.retainVerifiedStopOutcome(old.handle, StopOutcome{Verified: true})
				} else {
					run.session = &Session{ID: accepted.session.ID}
				}
				run.outcome = StopOutcome{FinalState: StateStopped, Verified: true}
				h.manager.prepareSessionStopRun(testutil.Context(t), run, CauseUserRequested, "")
				outcome, err := h.manager.AwaitStopped(testutil.Context(t), accepted.session.ID)
				if err != nil || !outcome.Verified || !isProcessDone(proc.handle) {
					t.Fatalf("old receipt certified a live replacement target: %+v, %v", outcome, err)
				}
			},
		)
	}

	// Invariant: accepted Stop retries the bounded termination ladder rather than a blocking independent join.
	t.Run("Should yield already canceled startup cleanup to the bounded stop ladder", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-canceled-ladder")
		h.driver.processes[proc.handle] = proc
		accepted.proc = proc.handle
		retryEntered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { proc.exit(); close(release) })
		defer unblock()
		var stops, kills atomic.Int32
		h.driver.stopHook = func(*fakeProcess) error {
			if stops.Add(1) > 1 {
				<-release
			}
			return errors.New("forced stop transport refused")
		}
		h.driver.killHook = func(*fakeProcess) error {
			if kills.Add(1) == 2 {
				close(retryEntered)
			}
			return nil
		}
		if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		err := h.manager.settleAcceptedSessionStartFailure(accepted, context.Canceled)
		if !accepted.cleanupPending {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		ctx, cancel := context.WithTimeout(testutil.Context(t), TerminationBudget(h.manager.stopConfig)+time.Second)
		defer cancel()
		select {
		case <-retryEntered:
		case <-ctx.Done():
			t.Fatal("independent process join blocked the next kill attempt")
		}
		unblock()
		if err := waitForSessionStartRun(testutil.Context(t), accepted.run); err != nil {
			t.Fatal(err)
		}
	})

	// Invariant: ambiguous failure writes retain one owner and publish their persisted sequences.
	for _, tc := range []struct{ afterCommit, recordOnly bool }{
		{false, false}, {true, false}, {false, true}, {true, true},
	} {
		afterCommit := tc.afterCommit
		name := fmt.Sprintf("Should retry failed startup terminal persistence after commit %t", afterCommit)
		if tc.recordOnly {
			name += " using mandatory recorder methods"
		}
		t.Run(
			name,
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				accepted := prepareLifecycleStart(t, h)
				accepted.persistFailure = true
				stream, unsubscribe, err := h.manager.SubscribeSessionEvents(t.Context(), accepted.session.ID, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer unsubscribe()
				var fail atomic.Bool
				fail.Store(true)
				defer fail.Store(false)
				var writesAllowed atomic.Bool
				defer writesAllowed.Store(true)
				if tc.recordOnly {
					accepted.storage.recorder = &struct{ EventRecorder }{&retainedEventFailingRecorder{
						EventRecorder: accepted.storage.recorder,
						allowed:       &writesAllowed, err: syscall.ENOSPC, afterCommit: afterCommit,
						eventType: EventTypeSessionStopped,
					}}
				} else {
					accepted.storage.recorder = &terminalWriteFailingRecorder{
						EventRecorder: accepted.storage.recorder,
						fail:          &fail,
						writeErr:      syscall.ENOSPC,
						afterCommit:   afterCommit,
					}
				}
				accepted.session.setRecorder(accepted.storage.recorder)
				startupErr := errors.New("asynchronous startup failed")
				err = h.manager.settleAcceptedSessionStartFailure(accepted, startupErr)
				if !accepted.cleanupPending {
					h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
				}
				if !accepted.cleanupPending || signalClosed(accepted.run.done) {
					t.Fatalf("failed terminal write released startup ownership: %v", err)
				}
				fail.Store(false)
				writesAllowed.Store(true)
				if err := waitForSessionStartRun(testutil.Context(t), accepted.run); !errors.Is(err, startupErr) {
					t.Fatalf("startup failure diagnostic was lost: %v", err)
				}
				events := readStoredEvents(t, accepted.session)
				if countEventType(events, acp.EventTypeError) != 1 ||
					countEventType(events, EventTypeSessionStopped) != 1 {
					t.Fatal("failed-start persistence duplicated or lost terminal events")
				}
				var streamed []store.SessionEvent
			drain:
				for {
					select {
					case event, open := <-stream:
						if !open {
							break drain
						}
						streamed = append(streamed, event)
					default:
						break drain
					}
				}
				if countEventType(streamed, acp.EventTypeError) != 1 ||
					countEventType(streamed, EventTypeSessionStopped) != 1 {
					t.Fatalf("persisted failure events lost from sequence stream: %#v", streamed)
				}
				for _, event := range streamed {
					if event.Type != acp.EventTypeError && event.Type != EventTypeSessionStopped {
						continue
					}
					index := slices.IndexFunc(events, func(row store.SessionEvent) bool { return row.ID == event.ID })
					if index < 0 || event.Sequence <= 0 || events[index].Sequence != event.Sequence {
						t.Fatalf("streamed terminal event does not match its persisted sequence: %+v", event)
					}
				}
				if _, active := h.manager.Get(accepted.session.ID); active {
					t.Fatal("settled failed start retained active ownership")
				}
			},
		)
	}

	// Invariant: canceled startup ownership outlives a recorder close deadline and joins its captured cleanup.
	for _, optionalWaiter := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should join canceled recorder cleanup with optional waiter %t", optionalWaiter),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				accepted := prepareLifecycleStart(t, h)
				lease, err := sessiondb.AcquireFamilyLease(t.Context(), accepted.session.DBPath())
				if err != nil {
					t.Fatal(err)
				}
				defer lease.Release()
				closeCtx, cancel := context.WithCancel(t.Context())
				cancel()
				fail := new(atomic.Bool)
				wrapped := &terminalCloseFailingRecorder{
					EventRecorder: accepted.storage.recorder,
					fail:          fail,
					closeContext:  closeCtx,
				}
				accepted.storage.recorder = wrapped
				if !optionalWaiter {
					accepted.storage.recorder = &struct{ EventRecorder }{wrapped}
				}
				accepted.session.setRecorder(accepted.storage.recorder)
				if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
					t.Fatal(err)
				}
				err = h.manager.settleAcceptedSessionStartFailure(accepted, context.Canceled)
				if !accepted.cleanupPending {
					h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
				}
				if !accepted.cleanupPending || signalClosed(accepted.run.done) ||
					!errors.Is(err, store.ErrDrainTimeout) {
					t.Fatalf("recorder cleanup lost startup owner: %v", err)
				}
				ctx, cancelWait := context.WithCancel(t.Context())
				cancelWait()
				outcome, err := h.manager.AwaitStopped(ctx, accepted.session.ID)
				if !errors.Is(err, context.Canceled) || outcome.Verified {
					t.Fatalf("stop receipt escaped recorder cleanup: %+v, %v", outcome, err)
				}
				lease.Release()
				if err := waitForSessionStartRun(
					testutil.Context(t),
					accepted.run,
				); !errors.Is(
					err,
					store.ErrDrainTimeout,
				) {
					t.Fatalf("joined cleanup diagnostic = %v", err)
				}
				if !wrapped.CleanupComplete() {
					t.Fatal("startup finished before captured recorder cleanup")
				}
			},
		)
	}

	// Invariant: Stop accepted before failure settlement retains a storage-failed terminal owner.
	t.Run("Should retain early cancellation through terminal persistence recovery", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		var fail atomic.Bool
		fail.Store(true)
		defer fail.Store(false)
		wrap := func(recorder EventRecorder) EventRecorder {
			return &terminalWriteFailingRecorder{EventRecorder: recorder, fail: &fail, writeErr: syscall.ENOSPC}
		}
		opener := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := opener(ctx, owner, path)
			if err != nil {
				return nil, err
			}
			return wrap(recorder), nil
		}
		accepted.storage.recorder = wrap(accepted.storage.recorder)
		accepted.session.setRecorder(accepted.storage.recorder)
		if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		err := h.manager.settleAcceptedSessionStartFailure(accepted, context.Canceled)
		if !accepted.cleanupPending {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		if !accepted.cleanupPending || signalClosed(accepted.run.done) || !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("early cancellation lost terminal ownership: %v", err)
		}
		fail.Store(false)
		if err := waitForSessionStartRun(testutil.Context(t), accepted.run); err != nil {
			t.Fatal(err)
		}
		if countEventType(readStoredEvents(t, accepted.session), EventTypeSessionStopped) != 1 {
			t.Fatal("early cancellation did not persist exactly one stop")
		}
	})

	// Invariant: cancellation winning async failure arbitration retains an unverified terminal owner.
	t.Run("Should retry asynchronous cancellation after exit verification fails", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		accepted.persistFailure = true
		proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-late-verification")
		h.driver.processes[proc.handle] = proc
		accepted.proc = proc.handle
		retryEntered := make(chan struct{})
		var kills atomic.Int32
		h.driver.killHook = func(*fakeProcess) error {
			if kills.Add(1) == 2 {
				close(retryEntered)
			}
			return nil
		}
		var calls atomic.Int32
		var recovered atomic.Bool
		defer recovered.Store(true)
		h.driver.verifyExitHook = func(*AgentProcess) (bool, error) {
			if calls.Add(1) == 1 {
				if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
					return false, err
				}
				if err := accepted.session.retainStoppingProcess(proc.handle, h.manager.now()); err != nil {
					return false, err
				}
				return true, nil
			}
			return recovered.Load(), nil
		}
		err := h.manager.settleAcceptedSessionStartFailure(accepted, errors.New("startup failed"))
		if !accepted.cleanupPending {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		if !errors.Is(err, ErrStopVerificationFailed) || !accepted.cleanupPending || signalClosed(accepted.run.done) {
			t.Fatalf("async cancellation lost cleanup ownership: %v", err)
		}
		select {
		case <-retryEntered:
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		}
		recovered.Store(true)
		if err := waitForSessionStartRun(testutil.Context(t), accepted.run); err != nil {
			t.Fatal(err)
		}
		events := readStoredEvents(t, accepted.session)
		if countEventType(events, eventspkg.SessionStopEscalated) != 2 ||
			countEventType(events, eventspkg.SessionStopVerificationFailed) != 1 {
			t.Fatal("canceled retries repeated unchanged stop observations")
		}

		if accepted.session.Info().State != StateStopped ||
			countEventType(readStoredEvents(t, accepted.session), EventTypeSessionStopped) != 1 {
			t.Fatal("async cancellation did not settle once")
		}
	})

	// Invariant: verified canceled starts retain terminal-write ownership even while projected Stopped.
	t.Run("Should retry canceled terminal persistence before releasing startup ownership", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		var fail atomic.Bool
		fail.Store(true)
		defer fail.Store(false)
		opener := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := opener(ctx, owner, path)
			if err != nil {
				return nil, err
			}
			return &terminalWriteFailingRecorder{EventRecorder: recorder, fail: &fail, writeErr: syscall.ENOSPC}, nil
		}
		closeFail := new(atomic.Bool)
		closeFail.Store(true)
		accepted.storage.recorder = &terminalCloseFailingRecorder{
			EventRecorder: accepted.storage.recorder,
			fail:          closeFail,
			terminal:      true,
			beforeClose: sync.OnceFunc(func() {
				if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
					t.Error(err)
				}
			}),
		}
		err := h.manager.discardAcceptedSessionStart(t.Context(), accepted, errors.New("startup failed"))
		if !accepted.cleanupPending {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		if !accepted.cleanupPending || signalClosed(accepted.run.done) || !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("terminal write failure released startup owner: %v", err)
		}
		if accepted.session.Info().State != StateStopped {
			t.Fatalf("verified storage failure state = %s", accepted.session.Info().State)
		}
		fail.Store(false)
		if err := waitForSessionStartRun(testutil.Context(t), accepted.run); err != nil {
			t.Fatal(err)
		}
		if _, active := h.manager.Get(accepted.session.ID); active {
			t.Fatal("settled cancellation retained active ownership")
		}
		if countEventType(readStoredEvents(t, accepted.session), EventTypeSessionStopped) != 1 {
			t.Fatal("terminal persistence retry duplicated or omitted stop event")
		}
	})

	// Invariant: Stop accepted during failed-process verification owns the terminal classification.
	t.Run("Should arbitrate asynchronous startup failure after process verification", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		accepted.persistFailure = true
		proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-failed-start")
		h.driver.processes[proc.handle] = proc
		accepted.proc = proc.handle
		h.driver.verifyExitHook = func(*AgentProcess) (bool, error) {
			if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
				return false, err
			}
			return true, nil
		}
		startErr := errors.New("provider initialization failed")
		err := h.manager.settleAcceptedSessionStartFailure(accepted, startErr)
		h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		outcome, err := h.manager.AwaitStopped(testutil.Context(t), accepted.session.ID)
		if err != nil || !outcome.Verified || outcome.Cause != CauseUserRequested {
			t.Fatalf("canceled failed start = %+v, %v", outcome, err)
		}
		meta := readMeta(t, accepted.session.MetaPath())
		if meta.Failure == nil || meta.Failure.Kind != store.FailureCanceled ||
			meta.StopReason == nil || *meta.StopReason != store.StopUserCanceled {
			t.Fatalf("stop classification replaced by startup failure: %+v", meta)
		}
		if countEventType(readStoredEvents(t, accepted.session), acp.EventTypeError) != 0 {
			t.Fatal("canceled startup published a failure event")
		}
	})

	// Invariant: unregistered derived cleanup keeps its cooperative stop budget after Stop is requested.
	t.Run("Should keep the bounded stop attempt for uncommitted derived cleanup", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		accepted.spec.deriveReceipt = &store.SessionDerivationReceipt{}
		proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-derived-cleanup")
		defer proc.exit()
		h.driver.processes[proc.handle] = proc
		accepted.proc = proc.handle
		accepted.run.markStopRequested()
		h.driver.stopWithContextHook = func(ctx context.Context, proc *fakeProcess) error {
			<-ctx.Done()
			proc.exit()
			return ctx.Err()
		}
		failure := errors.New("derived registration failed")
		err := h.manager.discardUncommittedSessionStart(accepted, failure)
		if accepted.cleanupPending {
			err = waitForSessionStartRun(testutil.Context(t), accepted.run)
		} else {
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}
		if !errors.Is(err, failure) || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			t.Fatalf("derived stop lost its cleanup budget or original failure: %v", err)
		}
		if !isProcessDone(proc.handle) {
			t.Fatal("derived cleanup released a live process")
		}
	})

	// Invariant: an uncommitted derived child cannot release its run or directory while its recorder owns it.
	for _, optionalWaiter := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should join uncommitted derived cleanup with optional waiter %t", optionalWaiter),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				accepted := prepareLifecycleStart(t, h)
				accepted.spec.deriveReceipt = &store.SessionDerivationReceipt{}
				lease, err := sessiondb.AcquireFamilyLease(t.Context(), accepted.session.DBPath())
				if err != nil {
					t.Fatal(err)
				}
				defer lease.Release()
				closeCtx, cancel := context.WithCancel(t.Context())
				cancel()
				fail := new(atomic.Bool)
				fail.Store(true)
				wrapped := &terminalCloseFailingRecorder{
					EventRecorder: accepted.storage.recorder,
					fail:          fail,
					closeContext:  closeCtx,
				}
				accepted.storage.recorder = wrapped
				if !optionalWaiter {
					accepted.storage.recorder = &struct{ EventRecorder }{wrapped}
				}
				failure := errors.New("derived registration failed")
				if err := h.manager.discardAcceptedSessionStart(
					t.Context(),
					accepted,
					failure,
				); !errors.Is(
					err,
					failure,
				) {
					t.Fatal(err)
				}
				if !accepted.cleanupPending || signalClosed(accepted.run.done) {
					t.Fatal("uncommitted cleanup lost its start owner")
				}
				if _, err := os.Stat(accepted.storage.sessionDir); err != nil {
					t.Fatalf("live recorder directory removed: %v", err)
				}
				lease.Release()
				if err := waitForSessionStartRun(testutil.Context(t), accepted.run); !errors.Is(err, failure) {
					t.Fatal(err)
				}
				if _, err := os.Stat(accepted.storage.sessionDir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("uncommitted directory survived completed cleanup: %v", err)
				}
			},
		)
	}

	// Invariant: manager shutdown cancels an Active replacement whose activation has not committed.
	t.Run("Should cancel an uncommitted Active replacement during shutdown", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		if err := h.manager.activate(accepted.session); err != nil {
			t.Fatal(err)
		}
		if err := accepted.session.activateWithProcess(nil, h.manager.now(), false, false); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.persistSessionLifecycleState(t.Context(), accepted.session, true); err != nil {
			t.Fatal(err)
		}
		go func() {
			<-accepted.run.ctx.Done()
			err := h.manager.settleCanceledSessionStart(context.WithoutCancel(accepted.run.ctx), accepted)
			h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, err)
		}()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := h.manager.shutdownSessionStarts(ctx); err != nil {
			t.Fatal(err)
		}
		if accepted.session.Info().State != StateStopped {
			t.Fatal("shutdown left replacement running")
		}
	})

	// Invariant: activation winning the launch gate transfers shutdown to normal Stop.
	t.Run("Should stop a replacement that commits activation while shutdown waits", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		if err := h.manager.activate(accepted.session); err != nil {
			t.Fatal(err)
		}
		if err := accepted.session.activateWithProcess(nil, h.manager.now(), false, false); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.persistSessionLifecycleState(t.Context(), accepted.session, true); err != nil {
			t.Fatal(err)
		}
		release, err := acquireSessionStartLaunchCommit(t.Context(), accepted.run)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		ctx := &resumeWaitObservedContext{Context: testutil.Context(t), entered: make(chan struct{})}
		shutdown := make(chan error, 1)
		go func() { shutdown <- h.manager.shutdownSessionStarts(ctx) }()
		<-ctx.entered
		accepted.run.activationCommitted.Store(true)
		h.manager.finishSessionStartRun(accepted.session.ID, accepted.run, nil)
		release()
		if err := <-shutdown; err != nil {
			t.Fatal(err)
		}
		if accepted.session.Info().State != StateStopped {
			t.Fatal("shutdown missed the committed replacement")
		}
	})

	// Invariant: cancellation during recorder close retains cleanup ownership until process death is verified.
	t.Run("Should retain canceled startup cleanup until process verification recovers", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		accepted := prepareLifecycleStart(t, h)
		proc := newFakeProcess("coder", "fake-agent", h.workspace, "acp-close-stop")
		h.driver.processes[proc.handle] = proc
		accepted.proc = proc.handle
		var verified atomic.Bool
		h.driver.verifyExitHook = func(*AgentProcess) (bool, error) { return verified.Load(), nil }
		fail := new(atomic.Bool)
		wrapped := &terminalCloseFailingRecorder{
			EventRecorder: accepted.storage.recorder,
			fail:          fail,
			terminal:      true,
			beforeClose: sync.OnceFunc(func() {
				if err := h.manager.RequestStop(t.Context(), accepted.session.ID, CauseUserRequested); err != nil {
					t.Error(err)
				}
			}),
		}
		fail.Store(true)
		accepted.storage.recorder = wrapped
		failure := errors.New("launch failed")
		err := h.manager.discardAcceptedSessionStart(t.Context(), accepted, failure)
		if !accepted.cleanupPending || signalClosed(accepted.run.done) || !errors.Is(err, ErrStopVerificationFailed) {
			t.Fatalf("canceled process owner released: %v", err)
		}
		verified.Store(true)
		if err := waitForSessionStartRun(testutil.Context(t), accepted.run); err != nil {
			t.Fatal(err)
		}
		if accepted.session.Info().State != StateStopped {
			t.Fatal("canceled cleanup did not converge to stopped")
		}
	})

	// Invariant: a previous verified stop cannot prove that a later start owner
	// has released its resources. Owner: Manager Stop; canonical shared operation suite.
	t.Run("Should fence a cached stop receipt behind current startup cleanup", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
		start, err := h.manager.newSessionStartRun(h.manager.lifecycleCtx, active.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer h.manager.finishSessionStartRun(active.ID, start, nil)
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		waitCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		outcome, err := h.manager.AwaitStopped(waitCtx, active.ID)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || outcome.Verified {
			t.Fatalf("cached receipt escaped pending cleanup: %+v, %v", outcome, err)
		}
		waitCtx, cancel = context.WithTimeout(t.Context(), 20*time.Millisecond)
		err = h.manager.Stop(waitCtx, active.ID)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("blocking Stop escaped pending cleanup: %v", err)
		}
	})

	// Invariant: a waiter joins startup cleanup admitted while the old stop is still running.
	t.Run("Should recheck startup cleanup after waiting for an older stop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		h.driver.cancelHook = func(proc *fakeProcess) error { close(entered); <-release; proc.exit(); return nil }
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		<-entered
		waitCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		observed := &stopRecheckObservedContext{
			Context:   waitCtx,
			entered:   make(chan struct{}),
			rechecked: make(chan struct{}),
		}
		waited := make(chan error, 1)
		go func() { _, err := h.manager.AwaitStopped(observed, active.ID); waited <- err }()
		<-observed.entered
		start, err := h.manager.newSessionStartRun(h.manager.lifecycleCtx, active.ID)
		if err != nil {
			t.Fatal(err)
		}
		finish := sync.OnceFunc(func() { h.manager.finishSessionStartRun(active.ID, start, nil) })
		defer finish()
		unblock()
		h.manager.mu.RLock()
		stop := h.manager.stopRuns[active.ID]
		h.manager.mu.RUnlock()
		<-stop.done
		select {
		case <-observed.rechecked:
		case err := <-waited:
			t.Fatalf("receipt escaped the cleanup recheck: %v", err)
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		}
		cancel()
		if err := <-waited; !errors.Is(err, context.Canceled) {
			t.Fatalf("old stop escaped pending startup cleanup: %v", err)
		}
		finish()
	})

	// Invariant: a durably activated session uses normal stop finalization even
	// while its post-create hook is pending. Owner/canonical suite: shared Manager Stop.
	for _, tc := range []struct {
		name    string
		logical bool
	}{
		{"Should finalize stop during successful logical post-create", true},
		{"Should finalize stop during successful ACP post-create", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			entered, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			var postStops, nativeCreates, nativeStops atomic.Int32
			hooks := &spyHookDispatcher{
				dispatchSessionPostCreateFn: func(ctx context.Context, payload hookspkg.SessionPostCreatePayload) (hookspkg.SessionPostCreatePayload, error) {
					close(entered)
					<-release
					ObserveSessionLifecycle(ctx, true, func(*Session) { nativeCreates.Add(1) })
					return payload, nil
				},
				dispatchSessionPostStopFn: func(ctx context.Context, payload hookspkg.SessionPostStopPayload) (hookspkg.SessionPostStopPayload, error) {
					ObserveSessionLifecycle(ctx, false, func(stopped *Session) {
						// The native stop observer reads the classification the payload lacks.
						if stopped != nil && stopped.Info().StopCause == CauseUserRequested {
							nativeStops.Add(1)
						}
					})
					postStops.Add(1)
					return payload, nil
				},
			}
			h := newHarness(t, WithHookSet(fullHookSet(hooks)))
			created := make(chan error, 1)
			go func() {
				opts := CreateOpts{AgentName: "coder", Workspace: h.workspaceID}
				var err error
				if tc.logical {
					_, err = h.manager.CreateAccepted(t.Context(), &CreateAcceptedOpts{Session: opts})
				} else {
					_, err = h.manager.Create(t.Context(), &opts)
				}
				created <- err
			}()
			select {
			case <-entered:
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			}
			active, ok := h.manager.Get("sess-1")
			if !ok {
				t.Fatal("accepted activation missing")
			}
			if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
				t.Fatal(err)
			}
			outcome, err := h.manager.AwaitStopped(testutil.Context(t), active.ID)
			if err != nil || !outcome.Verified || outcome.FinalState != StateStopped ||
				outcome.Cause != CauseUserRequested {
				t.Fatalf("stop during successful activation = %+v, %v", outcome, err)
			}
			unblock()
			if err := <-created; err != nil {
				t.Fatalf("successful activation: %v", err)
			}
			if nativeCreates.Load() != 0 || nativeStops.Load() != 1 {
				t.Fatalf("native callbacks = created %d stopped %d", nativeCreates.Load(), nativeStops.Load())
			}
			h.notifier.mu.Lock()
			order := append([]string(nil), h.notifier.order...)
			h.notifier.mu.Unlock()
			stopped := false
			for _, event := range order {
				if event == "stopped:"+active.ID {
					stopped = true
				}
				if stopped && event == "created:"+active.ID {
					t.Fatalf("creation followed terminal notification: %v", order)
				}
			}
			if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 || postStops.Load() != 1 ||
				h.notifier.stoppedCount() != 1 {
				t.Fatalf(
					"stop effects = hook %d, notifications %d; want one terminal and one each",
					postStops.Load(),
					h.notifier.stoppedCount(),
				)
			}
		})
	}

	for _, tc := range []struct {
		reason store.StopReason
		detail string
	}{
		{store.StopUserCanceled, "user requested"},
		{store.StopMaxIterations, "max_iterations"},
		{store.StopLoopDetected, "loop_detected"},
		{store.StopBudgetExceeded, "budget_exceeded"},
	} {
		t.Run("Should preserve explicit "+string(tc.reason)+" intent during boot recovery", func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := seedRecoveredLocalStop(t, h)
			meta := readMeta(t, active.MetaPath())
			meta.StopReason, meta.StopDetail = new(tc.reason), tc.detail
			// Restore the bound, pre-finalization runtime rather than the seed's released runtime.
			meta.RuntimeStatus = store.SessionRuntimeReady
			meta.Failure = nil
			if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.RecoverPendingStops(t.Context()); err != nil {
				t.Fatal(err)
			}
			outcome, err := h.manager.AwaitStopped(t.Context(), active.ID)
			if err != nil || !outcome.Verified || outcome.Cause != CauseUserRequested {
				t.Fatalf("recovered stop = %#v, %v, want verified user-requested stop", outcome, err)
			}
			settled := readMeta(t, active.MetaPath())
			if settled.StopReason == nil || *settled.StopReason != tc.reason {
				t.Fatalf("recovered reason = %v, want %s", settled.StopReason, tc.reason)
			}
		})
	}
	// Invariant: Stop's durable Goal pause precedes settlement of a prompt setup it interrupts.
	// Owner/canonical suite: Manager stop lifecycle, with the Goal persistence I/O boundary held.
	t.Run("Should settle managed setup ambiguity only after the Goal pause is persisted", func(t *testing.T) {
		h := newHarness(t)
		active := createSession(t, h)
		entered, release := make(chan struct{}), make(chan struct{})
		enter := sync.OnceFunc(func() { close(entered) })
		unblock := sync.OnceFunc(func() { close(release) })
		t.Cleanup(unblock)
		h.manager.SetGoalCommandHandler(&stopGoalHandler{stop: func(context.Context, *Info) error {
			enter()
			<-release
			return nil
		}})
		stopped := make(chan error, 1)
		go func() { stopped <- h.manager.Stop(t.Context(), active.ID) }()
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("Stop did not reach Goal persistence")
		}
		lifecycle := newRecordingManagedInputLifecycle()
		settled := make(chan struct{})
		go func() {
			defer close(settled)
			h.manager.recordManagedInputAmbiguous(lifecycle, ManagedInputSubmission{
				Owner: ManagedInputOwner{SessionID: active.ID},
			}, managedInputReasonRecoveryAmbiguous, ErrSessionNotActive)
		}()
		select {
		case <-lifecycle.ambiguous:
			t.Error("prompt setup settled before Stop persisted its Goal pause")
		case <-time.After(50 * time.Millisecond):
		}
		unblock()
		if err := <-stopped; err != nil {
			t.Fatal(err)
		}
		select {
		case <-settled:
		case <-time.After(time.Second):
			t.Fatal("prompt setup did not settle after Goal pause persistence")
		}
		receipt := lifecycle.waitAmbiguous(t)
		if receipt.Owner.SessionID != active.ID || receipt.ReasonCode != managedInputReasonRecoveryAmbiguous {
			t.Fatalf("unexpected ambiguity receipt: %#v", receipt)
		}
	})
	// Invariant: verified exit remains terminal during storage loss; retained receipts settle before reuse or deletion.
	for _, tc := range []struct {
		action string
		cause  StopCause
	}{
		{"stop", CauseUserRequested}, {"resume", CauseUserRequested},
		{"delete", CauseUserRequested}, {"restart", CauseUserRequested},
		{"stop", CauseProcessExited}, {"restart", CauseProcessExited},
	} {
		action := tc.action
		t.Run("Should recover a storage-failed stop through "+action+" after "+tc.cause.String(), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := createSession(t, h)
			storageErr := os.ErrPermission
			if action == "stop" {
				storageErr = fmt.Errorf("create owner guard snapshot: %w", &os.PathError{
					Op: "mkdir", Path: "snapshot", Err: syscall.ENOSPC,
				})
			}
			var fail atomic.Bool
			fail.Store(true)
			openStore := h.manager.openStore
			h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
				if fail.Load() {
					return nil, storageErr
				}
				return openStore(ctx, owner, path)
			}
			active.setRecorder(&terminalWriteFailingRecorder{
				EventRecorder: active.recorderHandle(), fail: &fail, writeErr: storageErr,
			})
			if tc.cause == CauseProcessExited {
				active.processHandle().setWaitErrorOverride(errors.New("fixture agent crash"))
			}
			if err := h.manager.RequestStop(t.Context(), active.ID, tc.cause); err != nil {
				t.Fatal(err)
			}
			first, err := h.manager.AwaitStopped(t.Context(), active.ID)
			if !errors.Is(err, ErrRecoveryPersistence) || !first.Verified || first.FinalState != StateStopped {
				t.Fatalf("storage failure stop = %#v, %v", first, err)
			}
			meta := readMeta(t, active.MetaPath())
			if meta.State != string(StateStopped) || meta.StopReason == nil || *meta.StopReason != store.StopError ||
				meta.Failure == nil || meta.Failure.Kind != store.FailurePrompt {
				t.Fatalf("storage failure metadata = %+v", meta)
			}
			if !h.manager.hasPendingStopSettlement(active.ID) || h.notifier.stoppedCount() != 0 {
				t.Fatal("uncommitted history lost its recovery obligation or published a terminal event")
			}
			if action == "restart" {
				// The old daemon cannot retry settlement after the replacement boots.
				shutdownCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				if err := h.manager.Shutdown(shutdownCtx); err != nil {
					t.Fatal(err)
				}
			}
			fail.Store(false)
			switch action {
			case "stop":
				err = h.manager.Stop(t.Context(), active.ID)
			case "resume":
				service, rows, _ := newSubagentTestService(t)
				rows.rows["retained-native"] = store.SessionSubagent{
					ID: "retained-native", ParentSessionID: active.ID, WorkspaceID: active.WorkspaceID,
					Origin: store.SubagentOriginProviderNative, Status: store.SubagentStatusRunning,
				}
				h.manager.SetSubagentService(service)
				_, err = h.manager.Resume(t.Context(), active.ID)
				if rows.rows["retained-native"].Status != store.SubagentStatusRunning {
					t.Fatal("resume settlement initiated a new parent-stop cascade")
				}
			case "delete":
				err = h.manager.Delete(t.Context(), active.ID)
			case "restart":
				if err := h.manager.closeSessionRecorder(active); err != nil {
					t.Fatal(err)
				}
				h.manager.removeActive(active.ID)
				manager := newManagerWithHarness(t, h)
				cleanupTestManager(t, manager)
				err = manager.RecoverPendingStops(t.Context())
			}
			if err != nil {
				t.Fatalf("recover through %s: %v", action, err)
			}
			if action == "delete" {
				if _, err := os.Stat(active.MetaPath()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("deleted metadata remains: %v", err)
				}
				return
			}
			if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 {
				t.Fatal("recovery duplicated or omitted the retained terminal event")
			}
			if action != "resume" {
				meta := readMeta(t, active.MetaPath())
				wantReason, wantFailure := store.StopUserCanceled, store.FailureCanceled
				if tc.cause == CauseProcessExited {
					wantReason, wantFailure = store.StopAgentCrashed, store.FailureProcess
				}
				if meta.StopReason == nil || *meta.StopReason != wantReason || meta.Failure == nil ||
					meta.Failure.Kind != wantFailure {
					t.Fatalf("original stop classification not restored: %+v", meta)
				}
			}
		})
	}
	// Invariants: persistence shares the termination phase budget; actual write failures remain visible.
	// Owner: termination ladder; canonical suite: shared session stop operations.
	for _, observation := range []struct {
		name     string
		delay    time.Duration
		fail     bool
		deadline bool
	}{
		{"Should keep escalation persistence in the existing phase budget", 2 * time.Second, false, false},
		{"Should retain actual escalation persistence failures", 0, true, false},
		{"Should terminate while escalation persistence exhausts the phase budget", 2 * stopForcedGrace, false, true},
	} {
		t.Run(observation.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				manager := &Manager{
					now:          time.Now,
					promptDrains: make(map[chan struct{}]struct{}),
					stopConfig:   compozyconfig.SessionStopConfig{CooperativeGrace: time.Second},
				}
				done := make(chan struct{})
				proc := NewAgentProcess(AgentProcessOptions{PID: 123, Done: done})
				exit := sync.OnceFunc(func() { close(done) })
				failure := errors.New("escalation persistence failed")
				var persisted atomic.Bool
				var observationDeadline atomic.Int64
				result, err := manager.runTerminationLadder(t.Context(), proc, terminationTarget{
					cooperative: func(context.Context, *AgentProcess) error { return nil },
					forced: func(ctx context.Context, _ *AgentProcess) error {
						deadline, ok := ctx.Deadline()
						if !ok || deadline.UnixNano() != observationDeadline.Load() || time.Until(deadline) <= 0 ||
							time.Until(deadline) > stopForcedGrace {
							t.Error("persistence and termination did not share the original live phase deadline")
						}
						exit()
						return nil
					},
					kill:       func(context.Context, *AgentProcess) error { exit(); return nil },
					verifyExit: func(*AgentProcess) (bool, error) { return signalClosed(done), nil },
					beforeAction: func(ctx context.Context, phase StopPhase, _ time.Duration) error {
						if phase != StopPhaseForced {
							return errors.New("unexpected escalation")
						}
						deadline, ok := ctx.Deadline()
						if !ok {
							return errors.New("escalation persistence has no deadline")
						}
						observationDeadline.Store(deadline.UnixNano())
						timer := time.NewTimer(observation.delay)
						defer timer.Stop()
						select {
						case <-timer.C:
						case <-ctx.Done():
							return ctx.Err()
						}
						if observation.fail {
							return failure
						}
						persisted.Store(true)
						return nil
					},
				})
				if err != nil || !result.Verified || result.Phase != StopPhaseForced {
					t.Fatalf("termination = %#v, %v", result, err)
				}
				switch {
				case observation.deadline:
					if !errors.Is(result.observationErr, context.DeadlineExceeded) || persisted.Load() ||
						result.Elapsed > stopForcedGrace {
						t.Fatalf(
							"unsettled persistence lost its bounded failure: %#v persisted=%t",
							result,
							persisted.Load(),
						)
					}
				case observation.fail:
					if !errors.Is(result.observationErr, failure) {
						t.Fatalf("persistence error = %v, want %v", result.observationErr, failure)
					}
				case result.observationErr != nil || !persisted.Load():
					t.Fatalf(
						"verified stop lost its escalation receipt: persisted=%t error=%v",
						persisted.Load(),
						result.observationErr,
					)
				}
				if err := manager.WaitForPromptDrains(t.Context()); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
	t.Run("Should replay supervised work recovery from the same verified stop receipt", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		failure := errors.New("task recovery unavailable")
		var stopEventID string
		h.manager.SetSupervisedWorkRecovery(func(_ context.Context, info *Info, eventID string) error {
			if (info.State != StateStopped && info.State != StateStopping) || info.StopCause != CauseInactivity {
				t.Errorf("stop identity = %#v", info)
			}
			stopEventID = eventID
			return failure
		})
		active.mu.Lock()
		active.supervisionStopAt = h.manager.now().Add(-time.Second)
		active.mu.Unlock()
		if err := h.manager.StopWithCause(
			t.Context(),
			active.ID,
			CauseInactivity,
			"inactivity",
		); !errors.Is(err, failure) ||
			!errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("stop = %v", err)
		}
		if stopEventID == "" {
			t.Fatal("recovery did not receive the durable stop identity")
		}
		h.manager.removeActive(active.ID)
		manager := newManagerWithHarness(t, h)
		cleanupTestManager(t, manager)
		var replayed bool
		manager.SetSupervisedWorkRecovery(func(_ context.Context, info *Info, eventID string) error {
			replayed = true
			if info.StopCause != CauseInactivity || eventID != stopEventID {
				t.Errorf("replayed identity = %v/%q", info.StopCause, eventID)
			}
			return nil
		})
		if err := manager.RecoverPendingStops(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !replayed || manager.hasPendingStopSettlement(active.ID) {
			t.Fatal("supervised recovery did not settle")
		}
		if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 {
			t.Fatal("replay duplicated terminal stop")
		}
	})
	t.Run("Should never recover work after an explicit session cancellation", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		h.manager.SetSupervisedWorkRecovery(func(context.Context, *Info, string) error {
			return errors.New("explicit cancellation entered supervised recovery")
		})
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
	})
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should retry Goal cancellation settlement with restart %t", restart), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := createSession(t, h)
			cancelErr := errors.New("Goal cancellation unavailable")
			var fail atomic.Bool
			fail.Store(true)
			var calls atomic.Int32
			handler := &stopGoalHandler{stop: func(_ context.Context, info *Info) error {
				calls.Add(1)
				if info.ID != active.ID || (info.State != StateStopped && info.State != StateStopping) ||
					info.StopCause != CauseUserRequested {
					t.Errorf("Goal cancellation identity = %#v", info)
				}
				if fail.Load() {
					return cancelErr
				}
				return nil
			}}
			h.manager.SetGoalCommandHandler(handler)
			if err := h.manager.Stop(t.Context(), active.ID); !errors.Is(err, cancelErr) ||
				!errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("failed Goal cancellation = %v", err)
			}
			if _, err := os.Stat(h.manager.recoveredStopReceiptPath(active.ID)); err != nil {
				t.Fatalf("pending Goal cancellation lost its receipt: %v", err)
			}
			if err := h.manager.Delete(t.Context(), active.ID); !errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("delete bypassed Goal cancellation: %v", err)
			}
			manager := h.manager
			if restart {
				h.manager.removeActive(active.ID)
				manager = newManagerWithHarness(t, h, WithGoalCommandHandler(handler))
				cleanupTestManager(t, manager)
				if err := manager.RecoverPendingStops(t.Context()); !errors.Is(err, cancelErr) ||
					!errors.Is(err, ErrRecoveryPersistence) {
					t.Fatalf("boot lost pending Goal cancellation: %v", err)
				}
			}
			fail.Store(false)
			if err := manager.Stop(t.Context(), active.ID); err != nil {
				t.Fatalf("retry Goal cancellation: %v", err)
			}
			if calls.Load() < 2 || manager.hasPendingStopSettlement(active.ID) {
				t.Fatalf("Goal cancellation did not settle: calls=%d", calls.Load())
			}
			if _, err := os.Stat(manager.recoveredStopReceiptPath(active.ID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("settled receipt retained: %v", err)
			}
			if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 ||
				h.notifier.stoppedCount() != 1 {
				t.Fatal("Goal cancellation retry duplicated or omitted terminal settlement")
			}
		})
	}

	// Invariant: one stop that cannot settle never hides the stops after it, and the caller learns which
	// sessions they are.
	t.Run("Should try every pending stop and name each session that cannot settle", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		var fail atomic.Bool
		fail.Store(true)
		handler := &stopGoalHandler{stop: func(context.Context, *Info) error {
			if fail.Load() {
				return errors.New("Goal cancellation unavailable")
			}
			return nil
		}}
		h.manager.SetGoalCommandHandler(handler)
		var unsettled []string
		for range 2 {
			active := createSession(t, h)
			if err := h.manager.Stop(t.Context(), active.ID); !errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("Stop() error = %v, want an unsettled stop", err)
			}
			h.manager.removeActive(active.ID)
			unsettled = append(unsettled, active.ID)
		}
		manager := newManagerWithHarness(t, h, WithGoalCommandHandler(handler))
		cleanupTestManager(t, manager)

		err := manager.RecoverPendingStops(t.Context())
		recovery, ok := errors.AsType[*RecoveryError](err)
		if !ok {
			t.Fatalf("RecoverPendingStops() error = %v, want the sessions that did not settle", err)
		}
		var named []string
		for _, failure := range recovery.Failures {
			if failure.Cause != RecoveryCauseStopPending {
				t.Errorf("cause of %s = %q, want %q", failure.SessionID, failure.Cause, RecoveryCauseStopPending)
			}
			named = append(named, failure.SessionID)
		}
		slices.Sort(named)
		slices.Sort(unsettled)
		if !slices.Equal(named, unsettled) {
			t.Fatalf("unsettled sessions = %v, want %v", named, unsettled)
		}
		fail.Store(false)
		for _, id := range unsettled {
			if err := manager.Stop(t.Context(), id); err != nil {
				t.Fatalf("retry Goal cancellation: %v", err)
			}
		}
	})

	// Invariant: doctor reads the sessions that the last start held back, not the sessions that recovered
	// or that the operator deleted since.
	t.Run("Should list a held session until it runs again or is deleted", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		running := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, running.ID) })
		if err := os.MkdirAll(filepath.Join(h.homePaths.SessionsDir, "sess-held"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{running.ID, "sess-deleted", "sess-held"} {
			h.manager.RecordRecoveryFailure(NewRecoveryFailure(id, h.workspaceID, store.ErrSchemaAhead))
		}
		failures := h.manager.RecoveryFailures()
		if len(failures) != 1 || failures[0].SessionID != "sess-held" ||
			failures[0].Cause != RecoveryCauseSchemaAhead {
			t.Fatalf("RecoveryFailures() = %+v, want only the held session", failures)
		}
	})

	t.Run("Should defer the terminal event until its recovery receipt is durable", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		path := h.manager.recoveredStopReceiptPath(active.ID)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		removeObstruction := sync.OnceFunc(func() {
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
		})
		t.Cleanup(removeObstruction)
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		first, err := h.manager.AwaitStopped(t.Context(), active.ID)
		if !errors.Is(err, ErrRecoveryPersistence) || !first.Verified || first.FinalState != StateStopping {
			t.Fatalf("undurable receipt outcome = %#v, %v", first, err)
		}
		if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 0 || h.notifier.stoppedCount() != 0 {
			t.Fatal("terminal publication bypassed durable recovery receipt")
		}
		removeObstruction()
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		settled, err := h.manager.AwaitStopped(t.Context(), active.ID)
		if err != nil || !settled.Verified || settled.FinalState != StateStopped || settled.Phase != first.Phase {
			t.Fatalf("receipt retry = %#v, %v", settled, err)
		}
		if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 ||
			h.notifier.stoppedCount() != 1 {
			t.Fatal("receipt retry omitted or duplicated terminal publication")
		}
	})

	// Invariant: a watcher-first receipt and the stop driver retain the same verified outcome after restart.
	for _, stage := range []string{"event", "ack", "state", "event-watcher-first"} {
		t.Run("Should recover active stop after manager restart at "+stage+" persistence", func(t *testing.T) {
			t.Parallel()
			catalog := newRecordingSessionCatalog()
			h := newHarness(t, WithSessionCatalog(catalog))
			active := createSession(t, h)
			var fail atomic.Bool
			fail.Store(true)
			catalog.mu.Lock()
			catalog.updateHook = func(update store.SessionStateUpdate) error {
				if stage == "state" && update.State == string(StateStopped) && fail.Load() {
					return errors.New("catalog unavailable")
				}
				return nil
			}
			catalog.mu.Unlock()
			if stage != "state" {
				writeErr := errors.New("terminal writer unavailable")
				active.setRecorder(&terminalWriteFailingRecorder{
					EventRecorder: active.recorderHandle(),
					fail:          &fail,
					writeErr:      writeErr,
					afterCommit:   stage == "ack",
				})
				openStore := h.manager.openStore
				h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
					if fail.Load() {
						return nil, writeErr
					}
					return openStore(ctx, owner, path)
				}
			}
			if stage == "event-watcher-first" {
				h.driver.stopHook = func(proc *fakeProcess) error {
					proc.exit()
					return h.manager.handleProcessExit(t.Context(), active, proc.handle, nil)
				}
			}
			if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
				t.Fatal(err)
			}
			first, err := h.manager.AwaitStopped(t.Context(), active.ID)
			if !errors.Is(err, ErrRecoveryPersistence) || !first.Verified {
				t.Fatalf("pending stop = %#v, %v", first, err)
			}
			// Join the old daemon's watchers while persistence still fails, so only
			// the replacement manager can complete the durable receipt after restart.
			shutdownCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := h.manager.Shutdown(shutdownCtx); err != nil {
				t.Fatal(err)
			}
			fail.Store(false)
			if err := h.manager.closeSessionRecorder(active); err != nil {
				t.Fatal(err)
			}
			h.manager.removeActive(active.ID)
			manager := newManagerWithHarness(t, h)
			cleanupTestManager(t, manager)
			if err := manager.RecoverPendingStops(t.Context()); err != nil {
				t.Fatal(err)
			}
			settled, err := manager.AwaitStopped(t.Context(), active.ID)
			if err != nil || !settled.Verified || settled.FinalState != StateStopped || settled.Phase != first.Phase ||
				settled.Cause != first.Cause || settled.Elapsed != first.Elapsed {
				t.Fatalf("restarted settlement = %#v, %v", settled, err)
			}
			stoppedEvents := countEventType(readStoredEvents(t, active), EventTypeSessionStopped)
			stoppedNotifications := h.notifier.stoppedCount()
			if stoppedEvents != 1 || stoppedNotifications != 1 {
				t.Fatalf("restart terminal settlement: events = %d, notifications = %d; want 1 each",
					stoppedEvents, stoppedNotifications)
			}
			if _, err := os.Stat(manager.recoveredStopReceiptPath(active.ID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("settled receipt retained: %v", err)
			}
		})
	}

	for _, metadata := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should retry final stop state with metadata failure %t", metadata), func(t *testing.T) {
			t.Parallel()
			catalog := newRecordingSessionCatalog()
			h := newHarness(t, WithSessionCatalog(catalog))
			active := createSession(t, h)
			var fail atomic.Bool
			fail.Store(true)
			persistErr := errors.New("final stop state unavailable")
			backup := active.MetaPath() + ".saved"
			var metadataMoved atomic.Bool
			restoreMetadata := sync.OnceFunc(func() {
				if !metadataMoved.Load() {
					return
				}
				if err := os.Remove(active.MetaPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Error(err)
				}
				if err := os.Rename(backup, active.MetaPath()); err != nil {
					t.Error(err)
				}
			})
			t.Cleanup(restoreMetadata)
			catalog.mu.Lock()
			catalog.updateHook = func(update store.SessionStateUpdate) error {
				if !metadata && update.State == string(StateStopped) && fail.Load() {
					return persistErr
				}
				return nil
			}
			catalog.mu.Unlock()
			var cleanupCalls atomic.Int32
			h.notifier.mu.Lock()
			h.notifier.finalizingHook = func(context.Context, *Session) {
				cleanupCalls.Add(1)
				if metadata {
					if err := os.Rename(active.MetaPath(), backup); err != nil {
						t.Error(err)
						return
					}
					metadataMoved.Store(true)
					if err := os.Mkdir(active.MetaPath(), 0o700); err != nil {
						t.Error(err)
					}
				}
			}
			h.notifier.mu.Unlock()
			if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
				t.Fatal(err)
			}
			first, err := h.manager.AwaitStopped(t.Context(), active.ID)
			if !errors.Is(err, ErrRecoveryPersistence) || (!metadata && !errors.Is(err, persistErr)) ||
				!first.Verified || first.FinalState != StateStopping ||
				h.notifier.stoppedCount() != 0 {
				t.Fatalf("pending final state = %#v, %v", first, err)
			}
			if _, err := h.manager.Resume(t.Context(), active.ID); !errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("resume bypassed final-state persistence: %v", err)
			}
			if err := h.manager.Delete(t.Context(), active.ID); !errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("delete bypassed final-state persistence: %v", err)
			}
			fail.Store(false)
			restoreMetadata()
			if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
				t.Fatal(err)
			}
			settled, err := h.manager.AwaitStopped(t.Context(), active.ID)
			if err != nil || !settled.Verified || settled.FinalState != StateStopped || settled.Phase != first.Phase {
				t.Fatalf("final-state retry = %#v, %v", settled, err)
			}
			if cleanupCalls.Load() != 1 || h.notifier.stoppedCount() != 1 ||
				countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 {
				t.Fatal("final-state retry repeated cleanup or terminal publication")
			}
			if readMeta(t, active.MetaPath()).State != string(StateStopped) {
				t.Fatal("final state is not durable")
			}
		})
	}
	t.Run("Should persist the terminal event with a fresh writer when the prompt recorder fails", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		var fail atomic.Bool
		fail.Store(true)
		writeErr := errors.New("prompt recorder unavailable")
		active.setRecorder(
			&terminalWriteFailingRecorder{EventRecorder: active.recorderHandle(), fail: &fail, writeErr: writeErr},
		)
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		outcome, err := h.manager.AwaitStopped(t.Context(), active.ID)
		if !errors.Is(err, writeErr) || !outcome.Verified || outcome.FinalState != StateStopped {
			t.Fatalf("durable fallback outcome = %#v, %v", outcome, err)
		}
		if h.notifier.stoppedCount() != 1 || countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 {
			t.Fatal("fresh writer did not persist and publish one terminal outcome")
		}
	})
	for _, afterCommit := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should retry terminal event persistence with committed failure %t", afterCommit),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				active := createSession(t, h)
				var fail atomic.Bool
				fail.Store(true)
				persistErr := errors.New("terminal event unavailable")
				openStore := h.manager.openStore
				h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
					if fail.Load() {
						return nil, persistErr
					}
					return openStore(ctx, owner, path)
				}
				active.setRecorder(&terminalWriteFailingRecorder{
					EventRecorder: active.recorderHandle(), fail: &fail, writeErr: persistErr, afterCommit: afterCommit,
				})
				if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
					t.Fatal(err)
				}
				first, err := h.manager.AwaitStopped(t.Context(), active.ID)
				if !errors.Is(err, persistErr) || !first.Verified || first.FinalState != StateStopping {
					t.Fatalf("pending terminal write = %#v, %v", first, err)
				}
				if h.notifier.stoppedCount() != 0 {
					t.Fatal("failed write announced stopped")
				}
				fail.Store(false)
				if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
					t.Fatal(err)
				}
				settled, err := h.manager.AwaitStopped(t.Context(), active.ID)
				if err != nil || !settled.Verified || settled.FinalState != StateStopped ||
					settled.Phase != first.Phase {
					t.Fatalf("terminal retry = %#v, %v", settled, err)
				}
				if h.notifier.stoppedCount() != 1 ||
					countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 {
					t.Fatal("retry duplicated terminal event or notification")
				}
			},
		)
	}
	t.Run("Should retry active stop classification persistence without repeating termination", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		var postStops atomic.Int32
		dispatcher := &spyHookDispatcher{
			dispatchSessionPostStopFn: func(_ context.Context, payload hookspkg.SessionPostStopPayload) (hookspkg.SessionPostStopPayload, error) {
				postStops.Add(1)
				return payload, nil
			},
		}
		h := newHarness(t, WithSessionCatalog(catalog), WithHookSet(fullHookSet(dispatcher)))
		active := createSession(t, h)
		catalogErr := errors.New("stop classification unavailable")
		var fail atomic.Bool
		fail.Store(true)
		catalog.mu.Lock()
		catalog.updateHook = func(update store.SessionStateUpdate) error {
			if update.StopReason != nil && fail.Load() {
				return catalogErr
			}
			return nil
		}
		catalog.mu.Unlock()
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		first, err := h.manager.AwaitStopped(t.Context(), active.ID)
		if !errors.Is(err, catalogErr) || !first.Verified || first.FinalState != StateStopping {
			t.Fatalf("pending classification = %#v, %v", first, err)
		}
		if _, ok := h.manager.Get(active.ID); !ok || h.notifier.stoppedCount() != 0 {
			t.Fatal("failed classification removed or announced the terminal session")
		}
		if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 0 {
			t.Fatal("terminal event preceded durable classification")
		}
		h.driver.mu.Lock()
		cancels, stops, kills := h.driver.cancelCalls, h.driver.stopCalls, h.driver.killCalls
		h.driver.mu.Unlock()
		fail.Store(false)
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		settled, err := h.manager.AwaitStopped(t.Context(), active.ID)
		if err != nil || !settled.Verified || settled.FinalState != StateStopped || settled.Phase != first.Phase {
			t.Fatalf("settled classification = %#v, %v", settled, err)
		}
		h.driver.mu.Lock()
		repeated := h.driver.cancelCalls != cancels || h.driver.stopCalls != stops || h.driver.killCalls != kills
		h.driver.mu.Unlock()
		if repeated || postStops.Load() != 1 || h.notifier.stoppedCount() != 1 ||
			countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 1 {
			t.Fatal("classification retry repeated process termination or terminal publication")
		}
	})
	for _, persistFailure := range []bool{false, true} {
		name := "Should preserve unverified orphan attention while allowing boot after durable diagnosis"
		if persistFailure {
			name = "Should reject boot when unverified orphan diagnostics cannot persist"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := seedRecoveredUnverifiedStop(t, h)
			persistErr := errors.New("orphan diagnostic store unavailable")
			if persistFailure {
				h.manager.openStore = func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
					return nil, persistErr
				}
			}
			ctx := testutil.Context(t)
			err := h.manager.RecoverPendingStops(ctx)
			if persistFailure {
				if !errors.Is(err, ErrRecoveryPersistence) || !errors.Is(err, persistErr) {
					t.Fatalf("boot hid orphan diagnostic persistence failure: %v", err)
				}
			} else if err != nil {
				t.Fatalf("durable unverified attention blocked boot: %v", err)
			}
			outcome, err := h.manager.AwaitStopped(ctx, active.ID)
			if !errors.Is(err, ErrStopVerificationFailed) || outcome.Verified || outcome.FinalState != StateStopping {
				t.Fatalf("boot manufactured process exit proof: %#v, %v", outcome, err)
			}
			meta := readMeta(t, active.MetaPath())
			if meta.State != string(StateStopping) || !meta.StopVerificationFailed || h.notifier.stoppedCount() != 1 {
				t.Fatal("boot lost durable attention or notified a false terminal state")
			}
		})
	}

	for _, tc := range []struct {
		name        string
		mode        string
		wantSignals []syscall.Signal
		verified    bool
	}{
		{"Should skip signals for a reused orphan PID", "reused", nil, true},
		{"Should refuse signals when orphan identity lookup fails", "unknown", nil, false},
		{"Should stop after a verified graceful orphan exit", "graceful", []syscall.Signal{syscall.SIGTERM}, true},
		{"Should not kill a replacement orphan identity after TERM", "replacement", []syscall.Signal{syscall.SIGTERM}, true},
		{"Should attempt KILL after orphan TERM fails and retain unverified death", "failed", []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			started := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
			observed, exited := started, false
			if tc.mode == "reused" {
				observed = started.Add(time.Hour)
			}
			identityErr, signalErr := errors.New("identity unavailable"), errors.New("signal failed")
			verify := func(context.Context, *AgentProcess) (bool, error) {
				if tc.mode == "unknown" {
					return false, identityErr
				}
				return exited || !procutil.MatchesObservedStartTime(observed, started), nil
			}
			var signals []syscall.Signal
			signalProcess := func(_ context.Context, proc *AgentProcess, signal syscall.Signal) error {
				if proc.PID != 1001 {
					return fmt.Errorf("unexpected orphan signal target: %d", proc.PID)
				}
				signals = append(signals, signal)
				switch tc.mode {
				case "replacement":
					observed = started.Add(time.Hour)
				case "graceful":
					exited = true
				}
				if tc.mode == "failed" {
					return signalErr
				}
				return nil
			}
			proc := NewAgentProcess(AgentProcessOptions{Done: make(chan struct{})})
			proc.PID, proc.StartedAt = 1001, started
			outcome, err := h.manager.runTerminationLadder(testutil.Context(t), proc, terminationTarget{
				cooperative:       func(context.Context, *AgentProcess) error { return ErrSessionNotActive },
				forced:            recoveredProcessSignal(syscall.SIGTERM, verify, signalProcess),
				kill:              recoveredProcessSignal(syscall.SIGKILL, verify, signalProcess),
				verifyExitContext: verify,
			})
			if outcome.Verified != tc.verified || (err == nil) != tc.verified ||
				!slices.Equal(signals, tc.wantSignals) {
				t.Fatalf("orphan ladder signals=%v outcome=%#v error=%v", signals, outcome, err)
			}
			if tc.mode == "unknown" && !errors.Is(err, identityErr) {
				t.Fatal("orphan ladder lost identity lookup error")
			}
			if tc.mode == "failed" && (!errors.Is(err, signalErr) || !errors.Is(err, ErrStopVerificationFailed)) {
				t.Fatal("orphan ladder lost failed signal or unverified exit diagnostic")
			}
		})
	}

	t.Run("Should defer exit when a second group scan finds a surviving descendant", func(t *testing.T) {
		t.Parallel()
		scans := 0
		exited, err := verifyRecoveredGroupExit(t.Context(), func(context.Context) (recoveredGroupMembers, error) {
			scans++
			if scans == 1 {
				return recoveredGroupMembers{}, nil
			}
			return recoveredGroupMembers{owned: []procutil.ScannedProcess{{PID: 1002}}}, nil
		})
		if err != nil || exited {
			t.Fatalf("group exit verified = %v, error = %v", exited, err)
		}
	})

	t.Run("Should wait for another group scan when a new zombie appears", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
		first := recoveredGroupMembers{zombies: map[int]time.Time{1002: start}}
		second := recoveredGroupMembers{zombies: map[int]time.Time{1002: start, 1003: start.Add(time.Second)}}
		for _, tc := range []struct {
			observed recoveredGroupMembers
			want     bool
		}{
			{observed: first, want: false},
			{observed: second, want: true},
		} {
			scans := 0
			exited, err := verifyRecoveredGroupExit(t.Context(), func(context.Context) (recoveredGroupMembers, error) {
				scans++
				if scans == 1 {
					return tc.observed, nil
				}
				return second, nil
			})
			if err != nil || exited != tc.want {
				t.Fatalf("group exit verified = %v, error = %v; want %v", exited, err, tc.want)
			}
		}
	})

	for _, name := range []string{"workspace differs", "process predates launcher"} {
		t.Run("Should reject recovered ACP ownership when the "+name, func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 8, 11, 12, 0, 0, 0, time.UTC)
			group := recoveredACPGroup{home: "/compozy", meta: &store.SessionMeta{
				ID: "sess-owned", WorkspaceID: "ws-owned", ProfileID: "profile-owned",
				Liveness: &store.SessionLivenessMeta{SubprocessPID: 1001, SubprocessStartedAt: &start},
			}}
			observed := procutil.ScannedProcess{
				PID: os.Getpid() + 1, PGID: 1001, StartedAt: start, Home: group.home,
				SessionID: group.meta.ID, Workspace: group.meta.WorkspaceID, Profile: group.meta.ProfileID,
			}
			if observed.PID == observed.PGID {
				observed.PID++
			}
			if !group.owns(observed) {
				t.Fatal("fixture does not have ACP ownership")
			}
			if name == "workspace differs" {
				observed.Workspace = "ws-foreign"
			} else {
				observed.StartedAt = start.Add(-time.Minute)
			}
			if group.owns(observed) {
				t.Fatalf("accepted invalid ACP ownership: %+v", observed)
			}
		})
	}

	t.Run("Should keep a live launcher pending in a different process group", func(t *testing.T) {
		t.Parallel()
		if !scansRecoveredACPGroup() {
			t.Skip("requires Unix process attribution")
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cmd := exec.CommandContext(ctx, "sleep", "30")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := cmd.Wait(); err != nil {
				if _, ok := errors.AsType[*exec.ExitError](err); !ok {
					t.Errorf("wait for launcher fixture: %v", err)
				}
			}
		})
		launcher, err := procutil.InspectProcess(cmd.Process.Pid)
		if err != nil || launcher.PGID == launcher.PID {
			t.Fatalf("fixture requires a live launcher in a different group: %+v, %v", launcher, err)
		}
		m := newHarness(t).manager
		proc, target := m.recoveredTerminationTarget(&store.SessionMeta{Liveness: &store.SessionLivenessMeta{
			SubprocessPID: launcher.PID, SubprocessStartedAt: &launcher.StartedAt,
		}})
		if exited, err := target.verifyExitContext(t.Context(), proc); err != nil || exited {
			t.Fatalf("launcher exit verified = %v, error = %v", exited, err)
		}
	})

	t.Run("Should signal a late ACP descendant during the same stop phase", func(t *testing.T) {
		t.Parallel()
		if !scansRecoveredACPGroup() {
			t.Skip("requires Unix process attribution")
		}
		home := t.TempDir()
		ready, childFile := filepath.Join(home, "ready"), filepath.Join(home, "child")
		// Darwin can omit the environment of platform tools like /bin/sleep.
		// Use an application process so ACP ownership must be proved from
		// the same four inherited markers as in production.
		childExecutable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		// Keep the launcher context active until cleanup calls Wait.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), testutil.Scaled(t, 5*time.Second))
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, "sh", "-c", `
			trap '"$3" -test.run=^TestSharedSessionStopOperation$ & printf "%s\n" "$!" > "$2"; exit 0' TERM
			: > "$1"
			while :; do sleep 1; done`, "launcher", ready, childFile, childExecutable)
		cmd.Env = append(
			os.Environ(),
			"COMPOZY_TEST_LATE_ACP_CHILD=1",
			"COMPOZY_HOME="+home,
			"COMPOZY_SESSION_ID=sess-late-child",
			"COMPOZY_PROFILE_ID=profile-late-child",
			"COMPOZY_WORKSPACE_ID=ws-late-child",
		)
		procutil.ConfigureCommandProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := cmd.Wait(); err != nil {
				if _, ok := errors.AsType[*exec.ExitError](err); !ok {
					t.Errorf("wait for launcher fixture: %v", err)
				}
			}
		})
		testutil.Eventually(t, "launcher trap", time.Second, func() bool {
			_, err := os.Stat(ready)
			return err == nil
		})
		launcher, err := procutil.InspectProcess(cmd.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		m := Manager{homePaths: compozyconfig.HomePaths{HomeDir: home}}
		proc, target := m.recoveredTerminationTarget(&store.SessionMeta{
			ID: "sess-late-child", WorkspaceID: "ws-late-child", ProfileID: "profile-late-child",
			Liveness: &store.SessionLivenessMeta{SubprocessPID: launcher.PID, SubprocessStartedAt: &launcher.StartedAt},
		})
		phaseErr := target.forced(ctx, proc)
		data, err := os.ReadFile(childFile)
		if err != nil {
			t.Fatalf("read late child PID: %v, stop phase: %v", err, phaseErr)
		}
		childPID, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		child, err := procutil.InspectProcess(childPID)
		if err == nil && !child.Zombie && child.PGID == launcher.PID {
			t.Cleanup(func() {
				if err := procutil.SignalScannedGroupMembers(
					context.Background(), []procutil.ScannedProcess{child}, syscall.SIGKILL,
				); err != nil {
					t.Errorf("kill late fixture child: %v", err)
				}
			})
		}
		if phaseErr != nil || (!errors.Is(err, procutil.ErrProcessIdentityGone) && (err != nil || !child.Zombie)) {
			t.Fatalf("late child survived TERM: %+v, inspect: %v, stop phase: %v", child, err, phaseErr)
		}
	})

	unrecordedScan := func(complete bool, processes ...procutil.ScannedProcess) procutil.ProcessSnapshot {
		return procutil.ProcessSnapshot{Supported: true, Complete: complete, Processes: processes}
	}
	marked := procutil.ScannedProcess{PID: 1001, SessionID: "sess-unrecorded"}
	unmarked := procutil.ScannedProcess{PID: 1002, SessionID: "sess-other"}
	zombie := procutil.ScannedProcess{PID: 1003, SessionID: "sess-unrecorded", Zombie: true}
	for _, tc := range []struct {
		name string
		// The last snapshot repeats.
		snapshots []procutil.ProcessSnapshot
		scanErr   error
		wantScans int
		wantErr   string
	}{
		{
			name:      "prove exit after two clean scans",
			snapshots: []procutil.ProcessSnapshot{unrecordedScan(true, unmarked)},
			wantScans: 2,
		},
		{
			name: "restart the proof when a process disappears during the second scan",
			snapshots: []procutil.ProcessSnapshot{
				unrecordedScan(true), unrecordedScan(false), unrecordedScan(true),
			},
			wantScans: 4,
		},
		{
			name:      "restart the proof when a zombie appears",
			snapshots: []procutil.ProcessSnapshot{unrecordedScan(true), unrecordedScan(true, zombie)},
			wantScans: 4,
		},
		{
			name: "keep a detached grandchild whose parent disappeared during the second scan",
			snapshots: []procutil.ProcessSnapshot{
				unrecordedScan(true), unrecordedScan(false), unrecordedScan(true, marked),
			},
			wantScans: 3,
			wantErr:   "processes [1001] still carry the marker",
		},
		{
			name:      "keep a survivor in an incomplete scan",
			snapshots: []procutil.ProcessSnapshot{unrecordedScan(false, marked)},
			wantScans: 1,
			wantErr:   "processes [1001] still carry the marker",
		},
		{
			name:      "stop after a bounded number of incomplete scans",
			snapshots: []procutil.ProcessSnapshot{unrecordedScan(false)},
			wantScans: unrecordedLaunchScans,
			wantErr:   errUnrecordedLaunchScan.Error(),
		},
		{
			name:      "reject an unsupported scan",
			snapshots: []procutil.ProcessSnapshot{{Complete: true}},
			wantScans: 1,
			wantErr:   errUnrecordedLaunchScan.Error(),
		},
		{
			name:      "reject a failed scan",
			snapshots: []procutil.ProcessSnapshot{unrecordedScan(true)},
			scanErr:   errors.New("scan failed"),
			wantScans: 1,
			wantErr:   "scan for an unrecorded agent process: scan failed",
		},
	} {
		t.Run("Should "+tc.name+" for an unrecorded launch", func(t *testing.T) {
			t.Parallel()
			scans := 0
			exited, err := verifyUnrecordedLaunchExit(
				t.Context(), "sess-unrecorded", func(context.Context) (procutil.ProcessSnapshot, error) {
					snapshot := tc.snapshots[min(scans, len(tc.snapshots)-1)]
					scans++
					return snapshot, tc.scanErr
				},
			)
			if scans != tc.wantScans || exited != (tc.wantErr == "") {
				t.Fatalf(
					"exit verified = %v after %d scans, error = %v; want %d scans",
					exited,
					scans,
					err,
					tc.wantScans,
				)
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
			if tc.scanErr != nil && !errors.Is(err, tc.scanErr) {
				t.Fatalf("error = %v, want it to wrap %v", err, tc.scanErr)
			}
		})
	}

	for _, state := range []State{StateActive, StateStarting, StateStopping} {
		t.Run("Should settle an interrupted bind without a recorded process from "+string(state), func(t *testing.T) {
			t.Parallel()
			if !scansRecoveredACPGroup() {
				t.Skip("requires Unix process attribution")
			}
			catalog := WithSessionCatalog(&pagedRecordingSessionCatalog{
				recordingSessionCatalog: newRecordingSessionCatalog(),
			})
			h := newHarness(t, catalog)
			active := seedInterruptedBind(t, h, state)
			escalations := countEventType(readStoredEvents(t, active), eventspkg.SessionStopEscalated)
			manager := newManagerWithHarness(t, h, catalog)
			cleanupTestManager(t, manager)
			// Unrelated processes that exit during a real host scan would make this case flaky.
			manager.scanForExit = func(context.Context) (procutil.ProcessSnapshot, error) {
				return unrecordedScan(true, unmarked), nil
			}
			ctx := testutil.Context(t)
			if err := manager.RecoverPendingStops(ctx); err != nil {
				t.Fatal(err)
			}
			meta := readMeta(t, active.MetaPath())
			if meta.State != string(StateStopped) || meta.StopVerificationFailed || meta.StopEscalated {
				t.Fatalf("interrupted bind = %s, verification failed %t, escalated %t",
					meta.State, meta.StopVerificationFailed, meta.StopEscalated)
			}
			if got := countEventType(readStoredEvents(t, active), eventspkg.SessionStopEscalated); got != escalations {
				t.Fatalf("recovery without a process escalated %d times", got-escalations)
			}
			wantReason := store.StopAgentCrashed
			if state == StateStarting {
				wantReason = store.StopError
			}
			if sessionMetaStopReason(&meta) != wantReason {
				t.Fatalf("stop reason = %s, want %s", sessionMetaStopReason(&meta), wantReason)
			}
			if archived, err := manager.Archive(
				ctx,
				h.workspaceID,
				active.ID,
			); err != nil ||
				archived.ArchivedAt == nil {
				t.Fatalf("Archive() = %+v, %v", archived, err)
			}
		})
	}

	t.Run("Should keep an interrupted bind pending until its surviving process exits", func(t *testing.T) {
		t.Parallel()
		if !scansRecoveredACPGroup() {
			t.Skip("requires Unix process attribution")
		}
		// The host scan sees processes of parallel tests, so the session ID must be unique.
		h := newHarness(t, WithSessionIDGenerator(sequentialIDGenerator("sess-interrupted-survivor")))
		active := seedInterruptedBind(t, h, StateActive)
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		// Darwin can omit the environment of platform tools, so the survivor is this test binary.
		cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestSharedSessionStopOperation$")
		cmd.Env = append(os.Environ(), "COMPOZY_TEST_LATE_ACP_CHILD=1", "COMPOZY_SESSION_ID="+active.ID)
		procutil.ConfigureCommandProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		reap := sync.OnceFunc(func() {
			if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Errorf("kill survivor fixture: %v", err)
			}
			if err := cmd.Wait(); err != nil {
				if _, ok := errors.AsType[*exec.ExitError](err); !ok {
					t.Errorf("wait for survivor fixture: %v", err)
				}
			}
		})
		t.Cleanup(reap)
		ctx := testutil.Context(t)
		err = h.manager.Stop(ctx, active.ID)
		if !errors.Is(err, ErrStopVerificationFailed) || !strings.Contains(err.Error(), strconv.Itoa(cmd.Process.Pid)) {
			t.Fatalf("Stop() with a survivor = %v, want a verification failure that names PID %d", err, cmd.Process.Pid)
		}
		if meta := readMeta(t, active.MetaPath()); meta.State != string(StateStopping) || !meta.StopVerificationFailed {
			t.Fatalf("survivor was reported as %s, verification failed %t", meta.State, meta.StopVerificationFailed)
		}
		if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
			t.Fatalf("stop signaled a process without a recorded identity: %v", err)
		}
		reap()
		// A busy host can need more than one attempt to prove absence.
		testutil.Eventually(t, "stop after the survivor exits", 30*time.Second, func() bool {
			return h.manager.Stop(ctx, active.ID) == nil
		})
		if meta := readMeta(t, active.MetaPath()); meta.State != string(StateStopped) || meta.StopVerificationFailed {
			t.Fatalf("retry after exit = %s, verification failed %t", meta.State, meta.StopVerificationFailed)
		}
	})

	for _, tc := range []struct {
		previousState State
		restart       bool
	}{
		{"", false}, {StateStopping, false}, {StateActive, false}, {StateActive, true},
		{StateStarting, false}, {StateStarting, true}, {"starting-live", false}, {"starting-live", true},
	} {
		previousState := tc.previousState
		exitedBeforeBoot := previousState != "" && previousState != "starting-live"
		if previousState == "starting-live" {
			previousState = StateStarting
		}
		t.Run(
			fmt.Sprintf(
				"Should recover an orphan from %s with restart %t through shared settlement and retain crash attribution",
				tc.previousState,
				tc.restart,
			),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				active := seedRecoveredLocalStop(t, h)
				ctx := testutil.Context(t)
				if previousState != "" {
					meta := readMeta(t, active.MetaPath())
					if exitedBeforeBoot {
						if err := procutil.KillProcessGroupIDAndWait(
							meta.Liveness.SubprocessPID,
							time.Second,
						); err != nil {
							t.Fatal(err)
						}
					}
					meta.State = string(previousState)
					if previousState == StateStarting {
						meta.Failure = nil
					}
					if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
						t.Fatal(err)
					}
				}
				manager := h.manager
				if tc.restart {
					if !exitedBeforeBoot {
						if _, err := manager.ListAll(ctx); err != nil {
							t.Fatal(err)
						}
					} else {
						meta := readMeta(t, active.MetaPath())
						classified, changed := ClassifyInactiveMetaForRecovery(
							ctx,
							manager.now(),
							manager.homePaths.HomeDir,
							&meta,
						)
						if !changed {
							t.Fatal("expected interrupted metadata classification")
						}
						if err := manager.prepareClassifiedExitSettlement(&meta, &classified); err != nil {
							t.Fatal(err)
						}
						// Crash boundary: the receipt is durable while session metadata remains active.
					}
					manager = newManagerWithHarness(t, h)
					cleanupTestManager(t, manager)
				}
				before := h.notifier.stoppedCount()
				if err := manager.RecoverPendingStops(ctx); err != nil {
					t.Fatal(err)
				}
				outcome, err := manager.AwaitStopped(ctx, active.ID)
				wantCause, wantReason := CauseProcessExited, store.StopAgentCrashed
				if previousState == StateStarting {
					wantCause, wantReason = CauseFailed, store.StopError
				}
				if err != nil || !outcome.Verified || outcome.Escalated == exitedBeforeBoot ||
					outcome.Cause != wantCause {
					t.Fatalf("orphan recovery did not use verified shared stop: %#v, %v", outcome, err)
				}
				meta := readMeta(t, active.MetaPath())
				if meta.State != string(StateStopped) || meta.StopReason == nil ||
					*meta.StopReason != wantReason {
					t.Fatalf("orphan recovery lost crash attribution: %s, %v", meta.State, meta.StopReason)
				}
				if previousState == StateStarting && (meta.ACPSessionID != nil || meta.Failure == nil ||
					meta.Failure.Kind != store.FailureStartup || meta.StopDetail != resumeStopDetailStartIncomplete) {
					t.Fatalf("startup recovery lost failure or retained incomplete ACP identity: %#v", meta)
				}
				exited, err := procutil.VerifyProcessExit(
					meta.Liveness.SubprocessPID,
					*meta.Liveness.SubprocessStartedAt,
				)
				if err != nil || !exited {
					t.Fatalf("orphan remains alive after recovery: %v", err)
				}
				stored := readStoredEvents(t, active)
				escalations := 2
				if exitedBeforeBoot {
					escalations = 1
				}
				if countEventType(stored, eventspkg.SessionStopEscalated) != escalations ||
					countEventType(stored, EventTypeSessionStopped) != 2 || h.notifier.stoppedCount() != before+1 {
					t.Fatal("orphan recovery omitted canonical escalation, terminal event or notification")
				}
				if err := manager.RecoverPendingStops(ctx); err != nil {
					t.Fatal(err)
				}
				if h.notifier.stoppedCount() != before+1 || len(readStoredEvents(t, active)) != len(stored) {
					t.Fatal("repeated boot recovery duplicated settled events or notification")
				}
			},
		)
	}

	for _, invalid := range []string{"malformed", "version", "workspace", "generation"} {
		t.Run("Should preserve and reject a recovered stop receipt with invalid "+invalid, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := createSession(t, h)
			ctx := testutil.Context(t)
			if err := h.manager.Stop(ctx, active.ID); err != nil {
				t.Fatal(err)
			}
			meta := readMeta(t, active.MetaPath())
			receipt := recoveredStopReceipt{
				Version: 1, SessionID: meta.ID, WorkspaceID: meta.WorkspaceID,
				RuntimeGeneration: meta.RuntimeGeneration, CreatedAt: meta.CreatedAt,
				TurnID: "pending-stop", StartedAt: h.manager.now(),
				Outcome: StopOutcome{FinalState: StateStopped, Verified: true, Cause: CauseUserRequested},
			}
			switch invalid {
			case "version":
				receipt.Version++
			case "workspace":
				receipt.WorkspaceID = "another-workspace"
			case "generation":
				receipt.RuntimeGeneration++
			}
			content, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			if invalid == "malformed" {
				content = []byte("{")
			}
			path := h.manager.recoveredStopReceiptPath(active.ID)
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
			restarted := newManagerWithHarness(t, h)
			cleanupTestManager(t, restarted)
			if err := restarted.RecoverPendingStops(ctx); !errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("recovery accepted invalid receipt: %v", err)
			}
			if _, err := restarted.Resume(ctx, active.ID); !errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("resume accepted invalid receipt: %v", err)
			}
			preserved, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(preserved, content) {
				t.Fatalf("recovery discarded invalid receipt: %v", err)
			}
		})
	}

	t.Run("Should recover verified terminal settlement after manager restart", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := seedRecoveredLocalStop(t, h)
		ctx := testutil.Context(t)
		catalogErr := errors.New("terminal catalog unavailable before restart")
		catalog.mu.Lock()
		catalog.updateHook = func(update store.SessionStateUpdate) error {
			if update.State == string(StateStopped) {
				return catalogErr
			}
			return nil
		}
		catalog.mu.Unlock()
		if err := h.manager.RequestStop(ctx, active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		original, err := h.manager.AwaitStopped(ctx, active.ID)
		if !errors.Is(err, catalogErr) || !original.Verified {
			t.Fatalf("pre-restart terminal settlement = %#v, %v", original, err)
		}
		before := h.notifier.stoppedCount()
		catalog.mu.Lock()
		catalog.updateHook = nil
		catalog.mu.Unlock()
		restarted := newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, restarted)
		if _, err := restarted.Resume(ctx, active.ID); !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("direct resume bypassed durable pending settlement: %v", err)
		}
		if err := restarted.RecoverPendingStops(ctx); err != nil {
			t.Fatal(err)
		}
		if err := restarted.RequestStop(ctx, active.ID, CauseShutdown); err != nil {
			t.Fatal(err)
		}
		settled, err := restarted.AwaitStopped(ctx, active.ID)
		if err != nil || settled != original {
			t.Fatalf("restart lost original stop outcome: %#v, %v; want %#v", settled, err, original)
		}
		if h.notifier.stoppedCount() != before+1 ||
			countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 2 {
			t.Fatal("restart did not settle one durable terminal event and notification")
		}
	})

	t.Run("Should settle a committed recovered terminal event after recorder close fails", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := seedRecoveredLocalStop(t, h)
		ctx := testutil.Context(t)
		closeErr := errors.New("terminal recorder close failed after commit")
		var fail atomic.Bool
		fail.Store(true)
		opener := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := opener(ctx, owner, path)
			if err != nil {
				return nil, err
			}
			return &terminalCloseFailingRecorder{EventRecorder: recorder, fail: &fail, closeErr: closeErr}, nil
		}
		before := h.notifier.stoppedCount()
		if err := h.manager.RequestStop(ctx, active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		original, err := h.manager.AwaitStopped(ctx, active.ID)
		if !errors.Is(err, closeErr) || !original.Verified {
			t.Fatalf("committed terminal event lost close error or exit proof: %#v, %v", original, err)
		}
		committed := readStoredEvents(t, active)
		if countEventType(committed, EventTypeSessionStopped) != 2 || h.notifier.stoppedCount() != before {
			t.Fatal("failed close did not retain the committed event before notification")
		}
		if err := h.manager.RequestStop(ctx, active.ID, CauseShutdown); err != nil {
			t.Fatal(err)
		}
		settled, err := h.manager.AwaitStopped(ctx, active.ID)
		if err != nil || settled != original {
			t.Fatalf("committed terminal retry changed original outcome: %#v, %v", settled, err)
		}
		if got := readStoredEvents(t, active); !reflect.DeepEqual(got, committed) {
			t.Fatal("terminal retry changed or duplicated committed events")
		}
		if h.notifier.stoppedCount() != before+1 {
			t.Fatal("terminal retry did not notify exactly once")
		}
		if err := h.manager.Stop(ctx, active.ID); err != nil {
			t.Fatal(err)
		}
		if h.notifier.stoppedCount() != before+1 {
			t.Fatal("completed retry duplicated terminal notification")
		}
	})

	t.Run("Should retain recovered exit proof while terminal metadata is unavailable", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := seedRecoveredLocalStop(t, h)
		ctx := testutil.Context(t)
		metadataErr := errors.New("terminal metadata unavailable")
		var fail atomic.Bool
		fail.Store(true)
		h.manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			meta, err := store.ReadSessionMeta(path)
			if err != nil {
				return meta, err
			}
			if fail.Load() && meta.State == string(StateStopping) {
				exited, err := procutil.VerifyProcessExit(
					meta.Liveness.SubprocessPID,
					*meta.Liveness.SubprocessStartedAt,
				)
				if err == nil && exited {
					return store.SessionMeta{}, metadataErr
				}
			}
			return meta, nil
		}
		if err := h.manager.RequestStop(ctx, active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		original, err := h.manager.AwaitStopped(ctx, active.ID)
		if !errors.Is(err, metadataErr) || !original.Verified {
			t.Fatalf("metadata failure lost exit proof: %#v, %v", original, err)
		}
		fail.Store(false)
		restarted := newManagerWithHarness(t, h)
		cleanupTestManager(t, restarted)
		if err := restarted.RequestStop(ctx, active.ID, CauseShutdown); err != nil {
			t.Fatal(err)
		}
		settled, err := restarted.AwaitStopped(ctx, active.ID)
		if err != nil || settled != original {
			t.Fatalf("settlement retry changed original outcome: %#v, %v", settled, err)
		}
		meta := readMeta(t, active.MetaPath())
		if meta.State != string(StateStopped) || meta.StopReason == nil || *meta.StopReason != store.StopUserCanceled {
			t.Fatal("retry reclassified the original verified stop")
		}
	})

	t.Run("Should retry recovered terminal catalog persistence without repeating termination", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := seedRecoveredLocalStop(t, h)
		ctx := testutil.Context(t)
		catalogErr := errors.New("terminal catalog write failed")
		var fail atomic.Bool
		fail.Store(true)
		catalog.mu.Lock()
		catalog.updateHook = func(update store.SessionStateUpdate) error {
			if update.State == string(StateStopped) && fail.Load() {
				return catalogErr
			}
			return nil
		}
		catalog.mu.Unlock()
		before := h.notifier.stoppedCount()
		if err := h.manager.RequestStop(ctx, active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		original, err := h.manager.AwaitStopped(ctx, active.ID)
		if !errors.Is(err, catalogErr) || !original.Verified {
			t.Fatalf("failed terminal persistence = %#v, %v", original, err)
		}
		if _, err := h.manager.Resume(ctx, active.ID); !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("resume bypassed pending terminal persistence: %v", err)
		}
		if _, err := h.manager.ClearConversation(ctx, active.ID); !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("clear bypassed pending terminal persistence: %v", err)
		}
		if err := h.manager.Delete(ctx, active.ID); !errors.Is(err, ErrRecoveryPersistence) {
			t.Fatalf("delete bypassed pending terminal persistence: %v", err)
		}
		preparation, removalErr := h.manager.PrepareWorkspaceRemoval(ctx, h.workspaceID)
		if preparation != nil {
			if err := preparation.Rollback(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if !errors.Is(removalErr, ErrRecoveryPersistence) {
			t.Fatalf("workspace removal bypassed pending terminal persistence: %v", removalErr)
		}
		beforeRetry := readStoredEvents(t, active)
		fail.Store(false)
		if err := h.manager.RequestStop(ctx, active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		settled, err := h.manager.AwaitStopped(ctx, active.ID)
		if err != nil || !settled.Verified || settled.FinalState != StateStopped || settled.Phase != original.Phase {
			t.Fatalf("terminal persistence retry = %#v, %v", settled, err)
		}
		catalog.mu.Lock()
		state := catalog.sessions[active.ID].State
		catalog.mu.Unlock()
		if state != string(StateStopped) || h.notifier.stoppedCount() != before+1 {
			t.Fatal("terminal retry did not reconcile catalog and notification")
		}
		afterRetry := readStoredEvents(t, active)
		if countEventType(
			afterRetry,
			eventspkg.SessionStopEscalated,
		) != countEventType(
			beforeRetry,
			eventspkg.SessionStopEscalated,
		) ||
			countEventType(afterRetry, EventTypeSessionStopped) != 2 {
			t.Fatal("terminal retry repeated escalation or terminal events")
		}
	})

	t.Run("Should preserve recovered cleanup errors for concurrent stop waiters", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := seedRecoveredLocalStop(t, h)
		ctx := testutil.Context(t)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		t.Cleanup(unblock)
		cleanupErr := errors.New("recovered recorder close failed")
		var fail atomic.Bool
		fail.Store(true)
		opener := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := opener(ctx, owner, path)
			if err != nil {
				return nil, err
			}
			return &terminalCloseFailingRecorder{
				EventRecorder: recorder, fail: &fail, closeErr: cleanupErr,
				beforeClose: func() { close(entered); <-release },
			}, nil
		}
		if err := h.manager.RequestStop(ctx, active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		observed := &resumeWaitObservedContext{Context: ctx, entered: make(chan struct{})}
		waiter := make(chan error, 1)
		go func() { waiter <- h.manager.Stop(observed, active.ID) }()
		select {
		case <-observed.entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		unblock()
		if err := <-waiter; !errors.Is(err, cleanupErr) {
			t.Fatalf("concurrent recovered waiter lost cleanup error: %v", err)
		}
		outcome, err := h.manager.AwaitStopped(ctx, active.ID)
		if !errors.Is(err, cleanupErr) || !outcome.Verified || outcome.FinalState != StateStopped {
			t.Fatalf("recovered cleanup outcome = %#v, %v", outcome, err)
		}
		if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 2 {
			t.Fatal("recovered recorder cleanup lost or duplicated the durable terminal event")
		}
		if err := h.manager.Stop(ctx, active.ID); err != nil {
			t.Fatalf("already completed recovered stop: %v", err)
		}
	})

	t.Run("Should coalesce recovered requests admitted before metadata preparation completes", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := seedRecoveredUnverifiedStop(t, h)
		ctx := testutil.Context(t)
		metadataEntered, phaseEntered := make(chan struct{}), make(chan struct{})
		releaseMetadata, releasePhase := make(chan struct{}), make(chan struct{})
		var metadataOnce, phaseOnce sync.Once
		t.Cleanup(func() {
			metadataOnce.Do(func() { close(releaseMetadata) })
			phaseOnce.Do(func() { close(releasePhase) })
		})
		var reads atomic.Int32
		h.manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			switch reads.Add(1) {
			case 1:
				close(metadataEntered)
				<-releaseMetadata
			case 2:
				close(phaseEntered)
				<-releasePhase
			}
			return store.ReadSessionMeta(path)
		}
		first, second := make(chan error, 1), make(chan error, 1)
		go func() { first <- h.manager.RequestStop(ctx, active.ID, CauseUserRequested) }()
		select {
		case <-metadataEntered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		observed := &resumeWaitObservedContext{Context: ctx, entered: make(chan struct{})}
		go func() { second <- h.manager.RequestStop(observed, active.ID, CauseUserRequested) }()
		select {
		case <-observed.entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		metadataOnce.Do(func() { close(releaseMetadata) })
		select {
		case <-phaseEntered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		for _, accepted := range []<-chan error{first, second} {
			select {
			case err := <-accepted:
				if err != nil {
					t.Fatalf("coalesced request waited for termination: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("coalesced request did not return while the stop phase was blocked")
			}
		}
		resumeObserved := &resumeWaitObservedContext{Context: ctx, entered: make(chan struct{})}
		resumed := make(chan error, 1)
		go func() {
			_, err := h.manager.Resume(resumeObserved, active.ID)
			resumed <- err
		}()
		select {
		case <-resumeObserved.entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		select {
		case err := <-resumed:
			t.Fatalf("resume completed during recovered stop: %v", err)
		default:
		}
		phaseOnce.Do(func() { close(releasePhase) })
		if _, err := h.manager.AwaitStopped(ctx, active.ID); !errors.Is(err, ErrStopVerificationFailed) {
			t.Fatalf("recovered stop outcome: %v", err)
		}
		select {
		case err := <-resumed:
			if !errors.Is(err, ErrStopVerificationFailed) {
				t.Fatalf("resume after unverified recovered stop: %v", err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	})

	t.Run("Should stop a recovered local process and notify the verified terminal winner once", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := seedRecoveredLocalStop(t, h)
		ctx := testutil.Context(t)
		before := h.notifier.stoppedCount()
		if err := h.manager.RequestStop(ctx, active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		outcome, err := h.manager.AwaitStopped(ctx, active.ID)
		if err != nil || !outcome.Verified || outcome.FinalState != StateStopped || outcome.Phase != StopPhaseForced {
			t.Fatalf("recovered local stop = %#v, %v", outcome, err)
		}
		after := readMeta(t, active.MetaPath())
		if after.State != string(StateStopped) || after.StopVerificationFailed ||
			h.notifier.stoppedCount() != before+1 {
			t.Fatal("verified recovered stop did not persist and notify its terminal winner")
		}
		if countEventType(readStoredEvents(t, active), EventTypeSessionStopped) != 2 {
			t.Fatal("verified recovered stop did not append its terminal event")
		}
		if err := h.manager.Stop(ctx, active.ID); err != nil || h.notifier.stoppedCount() != before+1 {
			t.Fatalf("repeated recovered stop: %v", err)
		}
	})

	t.Run("Should use recovered process actions and identity proof through the shared ladder", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		proc := NewAgentProcess(AgentProcessOptions{PID: 123, Done: make(chan struct{})})
		var mu sync.Mutex
		var calls []StopPhase
		verified := false
		action := func(phase StopPhase, budget time.Duration) func(context.Context, *AgentProcess) error {
			return func(ctx context.Context, got *AgentProcess) error {
				deadline, ok := ctx.Deadline()
				if got != proc || !ok || time.Until(deadline) > budget {
					return errors.New("invalid recovered process phase context")
				}
				mu.Lock()
				defer mu.Unlock()
				calls = append(calls, phase)
				if phase == StopPhaseKilled {
					verified = true
					return nil
				}
				return errors.New("process remains alive")
			}
		}
		result, err := h.manager.runTerminationLadder(testutil.Context(t), proc, terminationTarget{
			cooperative: action(StopPhaseCooperative, h.manager.stopConfig.CooperativeGrace),
			forced:      action(StopPhaseForced, stopForcedGrace),
			kill:        action(StopPhaseKilled, stopKillGrace),
			verifyExit: func(got *AgentProcess) (bool, error) {
				mu.Lock()
				defer mu.Unlock()
				return got == proc && verified, nil
			},
		})
		if err != nil || !result.Verified || !result.Escalated || result.Phase != StopPhaseKilled {
			t.Fatalf("recovered termination = %#v, %v", result, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if !reflect.DeepEqual(calls, []StopPhase{StopPhaseCooperative, StopPhaseForced, StopPhaseKilled}) {
			t.Fatalf("recovered termination actions = %#v", calls)
		}
	})
	t.Parallel()

	t.Run("Should bound stop while the launcher ignores cancellation and settle after it returns", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			entered, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			t.Cleanup(unblock)
			h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
				close(entered)
				<-release
				return nil, ctx.Err()
			}
			created := make(chan error, 1)
			go func() {
				_, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
				created <- err
			}()
			<-entered
			if err := h.manager.RequestStop(t.Context(), "sess-1", CauseUserRequested); err != nil {
				t.Fatal(err)
			}
			budget := h.manager.stopConfig.CooperativeGrace + stopForcedGrace + stopKillGrace
			ctx, cancel := context.WithTimeout(t.Context(), budget+time.Second)
			defer cancel()
			pending, err := h.manager.AwaitStopped(ctx, "sess-1")
			if !errors.Is(err, ErrStopVerificationFailed) || pending.Verified || pending.FinalState != StateStopping {
				t.Fatalf("hung launcher stop = %#v, %v", pending, err)
			}
			active, ok := h.manager.Get("sess-1")
			if !ok || !readMeta(t, active.MetaPath()).StopVerificationFailed || h.notifier.stoppedCount() != 0 {
				t.Fatal("hung launcher did not retain durable stop attention")
			}
			unblock()
			if err := <-created; err != nil && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
				t.Fatal(err)
			}
			settled, err := h.manager.AwaitStopped(t.Context(), active.ID)
			if err != nil || !settled.Verified || settled.FinalState != StateStopped {
				t.Fatalf("late startup settlement = %#v, %v", settled, err)
			}
		})
	})
	for _, operation := range []string{"StopWithCause", "RequestStopWithCause"} {
		t.Run("Should cancel a pending resume through "+operation, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			session := createSession(t, h)
			if err := h.manager.Stop(t.Context(), session.ID); err != nil {
				t.Fatal(err)
			}
			entered, release := make(chan struct{}), make(chan struct{})
			h.driver.mu.Lock()
			h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
				close(entered)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-release:
					return nil, context.Canceled
				}
			}
			h.driver.mu.Unlock()
			done := make(chan struct{})
			go func() { defer close(done); _, _ = h.manager.Resume(t.Context(), session.ID) }()
			t.Cleanup(func() { close(release); <-done })
			awaitSideTestSignal(t, "provider startup", entered)
			stop := h.manager.StopWithCause
			if operation == "RequestStopWithCause" {
				stop = h.manager.RequestStopWithCause
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := stop(ctx, session.ID, CauseUserRequested, ""); err != nil {
				t.Fatal(err)
			}
			awaitSideTestSignal(t, "resume cancellation", done)
			outcome, err := h.manager.AwaitStopped(ctx, session.ID)
			if err != nil || !outcome.Verified || outcome.FinalState != StateStopped {
				t.Fatalf("resume stop = %+v, %v", outcome, err)
			}
		})
	}
	t.Run("Should cancel a resume that registers after stop starts waiting", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		session := createSession(t, h)
		if err := h.manager.Stop(t.Context(), session.ID); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		release := make(chan struct{})
		h.driver.mu.Lock()
		h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-release:
				return nil, context.Canceled
			}
		}
		h.driver.mu.Unlock()

		// Hold resume at start reservation until Stop waits on the same conversation.
		h.manager.lifecycleMu.Lock()
		unlock := sync.OnceFunc(h.manager.lifecycleMu.Unlock)
		var operations sync.WaitGroup
		defer func() {
			cancel()
			close(release)
			unlock()
			operations.Wait()
		}()
		conversationRefs := func() int {
			h.manager.conversationOperationMu.Lock()
			defer h.manager.conversationOperationMu.Unlock()
			if lock := h.manager.conversationOperationLocks[session.ID]; lock != nil {
				return lock.refs
			}
			return 0
		}
		operations.Go(func() { _, _ = h.manager.Resume(ctx, session.ID) })
		waitForCondition(t, "resume holds conversation", func() bool { return conversationRefs() == 1 })
		stopped := make(chan error, 1)
		operations.Go(func() { stopped <- h.manager.Stop(ctx, session.ID) })
		waitForCondition(t, "stop waits for resume", func() bool { return conversationRefs() == 2 })
		unlock()

		select {
		case err := <-stopped:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("stop did not cancel resume")
		}
		outcome, err := h.manager.AwaitStopped(ctx, session.ID)
		if err != nil || !outcome.Verified || outcome.FinalState != StateStopped {
			t.Fatalf("resume stop = %+v, %v", outcome, err)
		}
	})
	t.Run("Should settle a stop requested during startup as a resumable stop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		entered := make(chan struct{})
		h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		created := make(chan error, 1)
		go func() {
			_, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
			created <- err
		}()
		<-entered
		if err := h.manager.RequestStopWithCause(
			t.Context(), "sess-1", CauseUserRequested, "spawn_reaper:parent_stopped",
		); err != nil {
			t.Fatal(err)
		}
		outcome, err := h.manager.AwaitStopped(t.Context(), "sess-1")
		if err != nil || !outcome.Verified || outcome.FinalState != StateStopped {
			t.Fatalf("startup stop outcome = %#v, %v", outcome, err)
		}
		<-created
		meta := readMeta(t, store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, "sess-1")))
		if meta.State != string(StateStopped) || meta.Failure == nil ||
			meta.Failure.Kind != store.FailureCanceled ||
			meta.StopReason == nil || *meta.StopReason != store.StopUserCanceled {
			t.Fatalf("startup stop recorded state=%s failure=%#v reason=%v, want a canceled stop",
				meta.State, meta.Failure, meta.StopReason)
		}

		h.driver.mu.Lock()
		h.driver.startContextHook = nil
		h.driver.mu.Unlock()
		resumed, err := h.manager.Resume(t.Context(), "sess-1")
		if err != nil {
			t.Fatalf("Resume() after startup stop error = %v, want a resumable session", err)
		}
		if err := h.manager.Stop(t.Context(), resumed.ID); err != nil {
			t.Fatalf("Stop(resumed) error = %v", err)
		}
	})
	t.Run("Should retain an unverified process acquired after startup cancellation", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		t.Cleanup(unblock)
		late := newFakeProcess("coder", "fake-agent", h.workspace, "acp-late")
		h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
			close(entered)
			<-ctx.Done()
			<-release
			return late, nil
		}
		h.driver.stopHook = func(*fakeProcess) error { return errors.New("forced stop refused") }
		h.driver.killHook = func(*fakeProcess) error { return errors.New("kill refused") }
		created := make(chan error, 1)
		go func() {
			_, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
			created <- err
		}()
		<-entered
		if err := h.manager.RequestStop(t.Context(), "sess-1", CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		unblock()
		outcome, err := h.manager.AwaitStopped(t.Context(), "sess-1")
		if !errors.Is(err, ErrStopVerificationFailed) || outcome.Verified || outcome.FinalState != StateStopping {
			t.Fatalf("late process outcome = %#v, %v", outcome, err)
		}
		if err := <-created; !errors.Is(err, ErrStopVerificationFailed) {
			t.Fatalf("startup failure = %v", err)
		}
		active, ok := h.manager.Get("sess-1")
		if !ok || active.processHandle() != late.handle ||
			readMeta(t, active.MetaPath()).State != string(StateStopping) {
			t.Fatal("late live process was not retained for a retry")
		}
		if run := h.manager.sessionStartRun(active.ID); run == nil || signalClosed(run.done) {
			t.Fatal("early cancellation released its unverified startup owner")
		}

		h.driver.mu.Lock()
		h.driver.killHook = nil
		h.driver.mu.Unlock()
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatalf("retry late process stop: %v", err)
		}
		events := readStoredEvents(t, active)
		if countEventType(events, eventspkg.SessionStopEscalated) != 2 ||
			countEventType(events, eventspkg.SessionStopVerificationFailed) != 1 {
			t.Fatal("stop waiters duplicated canceled startup observations")
		}
	})
	t.Run("Should preserve creation identity when stop follows a canceled catalog registration", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, err := openSessionTestGlobalDB(ctx, filepath.Join(t.TempDir(), "global.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		h := newHarness(t, WithSessionCatalog(db))
		now := time.Now().UTC()
		if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID: h.workspaceID, RootDir: h.workspace, Name: h.workspaceName, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		spec, err := h.manager.prepareCreateStart(ctx, &CreateOpts{AgentName: "coder", Workspace: h.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		accepted, err := h.manager.acceptSessionStart(ctx, ctx, &spec)
		if err != nil {
			t.Fatal(err)
		}
		defer h.manager.finishSessionStartRun(spec.sessionID, accepted.run, nil)
		accepted.storage, err = h.manager.openSessionStartRecorder(ctx, &spec, accepted.storage)
		if err != nil {
			t.Fatal(err)
		}
		active := accepted.session
		active.setRecorder(accepted.storage.recorder)
		accepted.run.signalRecorderReady()
		if err := prepareStartCreationIdentityIfEnabled(&spec, accepted.runtime.agent); err != nil {
			t.Fatal(err)
		}
		if err := finalizeStartCreationIdentityIfEnabled(&spec, active); err != nil {
			t.Fatal(err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := h.manager.persistSessionLifecycleState(canceled, active, true); !errors.Is(err, context.Canceled) {
			t.Fatalf("interrupted registration = %v, want cancellation", err)
		}
		if _, _, handled, err := h.manager.prepareStartingSessionStop(
			ctx,
			active.ID,
			CauseShutdown,
			"manager shutdown",
			nil,
		); !handled ||
			err != nil {
			t.Fatalf("prepare stop = %t, %v", handled, err)
		}
		if err := h.manager.settleCanceledSessionStart(ctx, accepted); err != nil {
			t.Fatal(err)
		}
		identity, err := db.GetSessionCreationIdentity(ctx, active.ID)
		if err != nil || identity != *spec.creationIdentity {
			t.Fatalf("stopped creation identity = %+v, %v; want %+v", identity, err, *spec.creationIdentity)
		}
		infos, err := db.ListSessions(
			ctx,
			store.SessionListQuery{ID: active.ID, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}},
		)
		if err != nil || len(infos) != 1 || infos[0].State != string(StateStopped) {
			t.Fatalf("durable stopped session = %+v, %v", infos, err)
		}
	})
	t.Run("Should share an asynchronous stop while the provider is starting", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		t.Cleanup(unblock)
		h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
			close(entered)
			<-ctx.Done()
			close(canceled)
			<-release
			return nil, ctx.Err()
		}
		created := make(chan error, 1)
		go func() {
			_, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
			created <- err
		}()
		<-entered
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := h.manager.RequestStop(ctx, "sess-1", CauseUserRequested); err != nil {
			t.Fatalf("accept startup stop: %v", err)
		}
		<-canceled
		cancel()
		if _, err := h.manager.AwaitStopped(ctx, "sess-1"); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled startup waiter: %v", err)
		}
		unblock()
		outcome, err := h.manager.AwaitStopped(t.Context(), "sess-1")
		if err != nil || !outcome.Verified || outcome.FinalState != StateStopped ||
			outcome.Cause != CauseUserRequested {
			t.Fatalf("startup stop outcome = %#v, %v", outcome, err)
		}
		if err := <-created; err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("startup completion: %v", err)
		}
		replay, err := h.manager.AwaitStopped(t.Context(), "sess-1")
		if err != nil || replay != outcome {
			t.Fatalf("shared startup result = %#v, %v", replay, err)
		}
	})
	t.Run("Should distinguish turn quiescence from session process termination", func(t *testing.T) {
		t.Parallel()
		for _, turnOnly := range []bool{true, false} {
			t.Run(fmt.Sprintf("Should verify the requested scope with turnOnly %t", turnOnly), func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				active := createSession(t, h)
				proc := active.processHandle()
				promptDone := make(chan struct{})
				h.driver.cancelHook = func(*fakeProcess) error { close(promptDone); return nil }
				result, err := h.manager.runTerminationLadder(t.Context(), proc, terminationTarget{
					promptDone: promptDone, turnOnly: turnOnly,
				})
				if err != nil || !result.Verified || result.processExited == turnOnly {
					t.Fatalf("termination = %#v, %v", result, err)
				}
				if result.Escalated == turnOnly || isProcessDone(proc) == turnOnly {
					t.Fatalf("scope termination = %#v, process done = %t", result, isProcessDone(proc))
				}
				h.driver.mu.Lock()
				h.driver.cancelHook = nil
				h.driver.mu.Unlock()
				if err := h.manager.Stop(t.Context(), active.ID); err != nil {
					t.Fatal(err)
				}
			})
		}
	})
	t.Run("Should share one cooperative operation across concurrent requests", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		t.Cleanup(unblock)
		h.driver.cancelHook = func(proc *fakeProcess) error { close(entered); <-release; proc.exit(); return nil }
		if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
			t.Fatal(err)
		}
		<-entered
		var requests sync.WaitGroup
		for range 16 {
			requests.Go(func() {
				if err := h.manager.RequestStop(t.Context(), active.ID, CauseUserRequested); err != nil {
					t.Errorf("duplicate stop: %v", err)
				}
			})
		}
		requests.Wait()
		if active.Info().State != StateStopping {
			t.Fatalf("state = %s", active.Info().State)
		}
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := h.manager.AwaitStopped(canceled, active.ID); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled waiter: %v", err)
		}
		unblock()
		outcome, err := h.manager.AwaitStopped(t.Context(), active.ID)
		if err != nil || !outcome.Verified || outcome.Escalated || outcome.Phase != StopPhaseCooperative {
			t.Fatalf("cooperative outcome = %#v, %v", outcome, err)
		}
		if outcome.FinalState != StateStopped || readMeta(t, active.MetaPath()).State != string(StateStopped) {
			t.Fatalf("cooperative terminal state was not persisted: %#v", outcome)
		}
		replay, err := h.manager.AwaitStopped(t.Context(), active.ID)
		if err != nil || replay != outcome {
			t.Fatalf("shared result = %#v, %v", replay, err)
		}
		h.driver.mu.Lock()
		cancels, stops, kills := h.driver.cancelCalls, h.driver.stopCalls, h.driver.killCalls
		h.driver.mu.Unlock()
		if cancels != 1 || stops != 0 || kills != 0 {
			t.Fatalf("calls = cancel:%d stop:%d kill:%d", cancels, stops, kills)
		}
	})
	for _, phase := range []StopPhase{StopPhaseForced, StopPhaseKilled} {
		name := "Should advance after cooperative deadline to " + string(phase) + " when transport ignores cancellation"
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(
				t,
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: 20 * time.Millisecond}),
			)
			active := createSession(t, h)
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			t.Cleanup(unblock)
			h.driver.cancelHook = func(*fakeProcess) error { <-release; return nil }
			h.driver.stopHook = func(proc *fakeProcess) error {
				if phase == StopPhaseKilled {
					return errors.New("forced transport refused")
				}
				proc.exit()
				return nil
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := h.manager.Stop(ctx, active.ID); err != nil {
				t.Fatalf("bounded stop: %v", err)
			}
			outcome, err := h.manager.AwaitStopped(ctx, active.ID)
			if err != nil || !outcome.Verified || outcome.Phase != phase {
				t.Fatalf("outcome = %#v, %v", outcome, err)
			}
			if outcome.FinalState != StateStopped || readMeta(t, active.MetaPath()).State != string(StateStopped) {
				t.Fatalf("escalated terminal state was not persisted: %#v", outcome)
			}
			if outcome.Elapsed < h.manager.stopConfig.CooperativeGrace || !outcome.Escalated ||
				!readMeta(t, active.MetaPath()).StopEscalated {
				t.Fatalf("stop timing or persisted escalation does not match the ladder: %#v", outcome)
			}
			h.driver.mu.Lock()
			stops, kills := h.driver.stopCalls, h.driver.killCalls
			h.driver.mu.Unlock()
			wantKills := 0
			if phase == StopPhaseKilled {
				wantKills = 1
			}
			if stops != 1 || kills != wantKills {
				t.Fatalf("phase %s signals = stop:%d kill:%d", phase, stops, kills)
			}
			pendingCtx, cancelPending := context.WithCancel(t.Context())
			cancelPending()
			if err := h.manager.WaitForPromptDrains(pendingCtx); !errors.Is(err, context.Canceled) {
				t.Fatalf("pending transport must remain owned: %v", err)
			}
			unblock()
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatalf("transport join: %v", err)
			}
		})
	}
}

type terminalCloseFailingRecorder struct {
	EventRecorder
	eventType          string
	fail               *atomic.Bool
	closeErr           error
	terminal           bool
	beforeClose        func()
	persistentCloseErr bool
	closeContext       context.Context
}

type terminalWriteFailingRecorder struct {
	EventRecorder
	eventType   string
	fail        *atomic.Bool
	writeErr    error
	afterCommit bool
	// once makes the failure transient: the next write of the event succeeds.
	once bool
}

func (r *terminalWriteFailingRecorder) failing(eventType string) bool {
	want := r.eventType
	if want == "" {
		want = EventTypeSessionStopped
	}
	if eventType != want {
		return false
	}
	if r.once {
		return r.fail.Swap(false)
	}
	return r.fail.Load()
}

func (r *terminalWriteFailingRecorder) AppendEventIfAbsent(
	ctx context.Context,
	event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	if !r.afterCommit && r.failing(event.Type) {
		return store.SessionEvent{}, false, r.writeErr
	}
	persisted, inserted, err := r.EventRecorder.(idempotentSessionEventAppender).AppendEventIfAbsent(ctx, event)
	if r.afterCommit && r.failing(event.Type) {
		return persisted, inserted, errors.Join(err, r.writeErr)
	}
	return persisted, inserted, err
}

func (r *terminalCloseFailingRecorder) AppendEventIfAbsent(
	ctx context.Context, event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	persisted, inserted, err := r.EventRecorder.(idempotentSessionEventAppender).AppendEventIfAbsent(ctx, event)
	eventType := r.eventType
	if eventType == "" {
		eventType = EventTypeSessionStopped
	}
	r.terminal = err == nil && event.Type == eventType
	return persisted, inserted, err
}

func (r *terminalCloseFailingRecorder) Close(ctx context.Context) error {
	if r.terminal && r.fail.Load() && r.beforeClose != nil {
		r.beforeClose()
	}
	if r.closeContext != nil {
		ctx = r.closeContext
	}
	err := r.EventRecorder.Close(ctx)
	if r.terminal && (r.persistentCloseErr || r.fail.CompareAndSwap(true, false)) {
		return errors.Join(err, r.closeErr)
	}
	return err
}

func (r *terminalCloseFailingRecorder) CleanupComplete() bool {
	cleanup, ok := r.EventRecorder.(interface{ CleanupComplete() bool })
	return ok && cleanup.CleanupComplete()
}

func (r *terminalCloseFailingRecorder) WaitForCleanup(ctx context.Context) error {
	return r.EventRecorder.(interface{ WaitForCleanup(context.Context) error }).WaitForCleanup(ctx)
}

func seedRecoveredLocalStop(t *testing.T, h *harness) *Session {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Unix process-group lifecycle; Windows termination has its own procutil suite")
	}
	active := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
		t.Fatal(err)
	}
	seedRecoveredStoppingProcess(t, h, active)
	return active
}

// seedInterruptedBind rewrites a stopped session as one whose daemon crashed after it launched the
// agent and before it recorded the process identity.
func seedInterruptedBind(t *testing.T, h *harness, state State) *Session {
	t.Helper()
	active := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
		t.Fatal(err)
	}
	meta := readMeta(t, active.MetaPath())
	meta.State = string(state)
	meta.RuntimeStatus = store.SessionRuntimeBinding
	meta.Liveness = nil
	meta.StopReason, meta.StopDetail, meta.Failure = nil, "", nil
	meta.StopEscalated = false // The fixture stop above can escalate.
	if state == StateStopping {
		// The shape that an earlier recovery already left unverified.
		meta.StopReason = new(store.StopAgentCrashed)
		meta.StopVerificationFailed = true
	}
	if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
		t.Fatal(err)
	}
	h.manager.mu.Lock()
	delete(h.manager.stopRuns, active.ID)
	h.manager.mu.Unlock()
	return active
}

// seedRecoveredStoppingProcess rewrites a stopped session as one a previous daemon
// left stopping, with a live process this test owns.
func seedRecoveredStoppingProcess(t *testing.T, h *harness, active *Session) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sleep", "30")
	procutil.ConfigureCommandProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	t.Cleanup(func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("cleanup recovered process: %v", err)
		}
		if err := <-waited; err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				t.Errorf("wait recovered process: %v", err)
			}
		}
	})
	started, err := procutil.StartedAt(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	meta := readMeta(t, active.MetaPath())
	meta.State = string(StateStopping)
	meta.Liveness = &store.SessionLivenessMeta{SubprocessPID: cmd.Process.Pid, SubprocessStartedAt: &started}
	if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
		t.Fatal(err)
	}
	h.manager.mu.Lock()
	delete(h.manager.stopRuns, active.ID)
	h.manager.mu.Unlock()
}

// stopGoalHandler injects only the daemon cancellation I/O boundary.
type stopGoalHandler struct {
	GoalCommandHandler
	stop func(context.Context, *Info) error
}

func (h *stopGoalHandler) StopSessionGoals(ctx context.Context, info *Info) error {
	return h.stop(ctx, info)
}

func (h *stopGoalHandler) RemoveSessionGoals(ctx context.Context, info *Info) error {
	return h.stop(ctx, info)
}

func seedRecoveredUnverifiedStop(t *testing.T, h *harness) *Session {
	t.Helper()
	active := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
		t.Fatal(err)
	}
	meta := readMeta(t, active.MetaPath())
	meta.State = string(StateStopping)
	meta.Liveness = &store.SessionLivenessMeta{SubprocessPID: os.Getpid()}
	if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
		t.Fatal(err)
	}
	h.manager.mu.Lock()
	delete(h.manager.stopRuns, active.ID)
	h.manager.mu.Unlock()
	return active
}

// prepareLifecycleStart keeps startup uncommitted while exercising real recorder ownership.
func prepareLifecycleStart(t *testing.T, h *harness) *acceptedSessionStart {
	t.Helper()
	spec, err := h.manager.prepareCreateStart(t.Context(), &CreateOpts{AgentName: "coder", Workspace: h.workspaceID})
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := h.manager.acceptSessionStart(t.Context(), h.manager.lifecycleCtx, &spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.manager.prepareAcceptedSessionRecorder(accepted); err != nil {
		t.Fatal(err)
	}
	return accepted
}

type stopRecheckObservedContext struct {
	context.Context
	calls     atomic.Int32
	entered   chan struct{}
	rechecked chan struct{}
}

// Done signals both waits so cancellation cannot mask a missing cleanup recheck.
func (c *stopRecheckObservedContext) Done() <-chan struct{} {
	switch c.calls.Add(1) {
	case 1:
		close(c.entered)
	case 2:
		close(c.rechecked)
	}
	return c.Context.Done()
}
