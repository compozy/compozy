package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/heartbeat"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/transcript"
)

func TestPromptActivitySupervisorReportPersistsHeartbeatWithoutEvent(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
	h := newHarness(t, WithNow(func() time.Time { return now }))
	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	supervisor := newPromptActivitySupervisor(
		testutil.Context(t),
		h.manager,
		session,
		newPromptTurnDispatchState(session, "turn-activity", TurnSourceUser, "hello"),
		testSupervisionConfig(),
	)
	supervisor.touch(now, runtimeActivityKindPromptStarted, "prompt started")
	supervisor.report(acp.PromptActivityReport{
		Timestamp: now.Add(5 * time.Second),
		Kind:      "agent_waiting",
		Detail:    "waiting for provider",
	})

	meta := readMeta(t, session.MetaPath())
	if meta.Liveness == nil || meta.Liveness.Activity == nil {
		t.Fatal("meta.Liveness.Activity = nil, want persisted activity")
	}
	if got, want := meta.Liveness.Activity.LastActivityKind, "agent_waiting"; got != want {
		t.Fatalf("activity kind = %q, want %q", got, want)
	}
	if got, want := meta.Liveness.Activity.LastActivityDetail, "waiting for provider"; got != want {
		t.Fatalf("activity detail = %q, want %q", got, want)
	}
	if meta.Liveness.Activity.LastActivityAt == nil ||
		!meta.Liveness.Activity.LastActivityAt.Equal(now) {
		t.Fatalf(
			"activity LastActivityAt = %#v, want last real activity timestamp",
			meta.Liveness.Activity.LastActivityAt,
		)
	}
	if got, want := meta.Liveness.Activity.IdleSeconds, int64(5); got != want {
		t.Fatalf("activity IdleSeconds = %d, want %d", got, want)
	}

	select {
	case event := <-supervisor.eventsChannel():
		t.Fatalf("unexpected runtime event from heartbeat-only report: %#v", event)
	default:
	}
}

// Invariant: waiting reports never renew work evidence. Owner: session; canonical activity/supervision suite.
func TestPromptActivitySupervisorWaitingHeartbeatDoesNotPreventTimeout(t *testing.T) {
	t.Run("Should stop a quiet in-flight turn whose agent only reports waiting", func(t *testing.T) {
		now := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
		config := testSupervisionConfig()
		config.QuietAfter, config.StopGrace = time.Second, time.Second
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(config))
		target := createSession(t, h)
		installAbsentWorkSources(h.manager)
		markTurnInFlight(target)
		supervisor := newPromptActivitySupervisor(t.Context(), h.manager, target,
			newPromptTurnDispatchState(target, "turn-heartbeat-timeout", TurnSourceUser, "hello"), config)
		supervisor.touch(now, runtimeActivityKindPromptStarted, "prompt started")
		if err := h.manager.Supervise(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			now = now.Add(time.Second)
			supervisor.report(
				acp.PromptActivityReport{
					Timestamp: now,
					Kind:      runtimeActivityKindAgentWaiting,
					Detail:    "waiting for provider",
				},
			)
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
		}
		outcome, err := h.manager.AwaitStopped(t.Context(), target.ID)
		if err != nil || !outcome.Verified || outcome.Cause != CauseInactivity {
			t.Fatalf("stop = %#v, %v", outcome, err)
		}
		meta := readMeta(t, target.MetaPath())
		if meta.StopReason == nil || *meta.StopReason != store.StopTimeout || meta.StopDetail != "inactivity" {
			t.Fatalf("stop reason = %#v, %q", meta.StopReason, meta.StopDetail)
		}
		for _, kind := range []string{eventspkg.SessionSupervisionWarning, eventspkg.SessionSupervisionStopped} {
			assertSupervisionEventCorrelation(t, h.manager, target, kind)
		}
	})
}

// Invariant: provider updates renew the quiet window without adding a second
// freshness window. Owner: session supervision; canonical prompt activity suite.
func TestSupervisionTracksQuietFromLatestProviderActivity(t *testing.T) {
	t.Run("Should refresh only the running row on progress and the catalog on a warning", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		var elapsed atomic.Int64
		now := func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
		cfg := testSupervisionConfig()
		cfg.QuietAfter = 3 * time.Minute
		h := newHarness(t, WithNow(now), WithSessionSupervision(cfg))
		installAbsentWorkSources(h.manager)
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		markTurnInFlight(target)
		activity := newPromptActivitySupervisor(t.Context(), h.manager, target,
			newPromptTurnDispatchState(target, target.CurrentTurnID(), TurnSourceUser, "review"), cfg)

		inspect := func(wantProgress bool) {
			t.Helper()
			events, cancel, err := h.manager.SubscribeSessionCatalogEvents(t.Context(), CatalogScope{
				ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			if err := h.manager.Supervise(t.Context(), now()); err != nil {
				t.Fatal(err)
			}
			select {
			case event := <-events:
				if event.Kind != CatalogEventUpserted || event.SessionID != target.ID ||
					event.TurnProgress != wantProgress {
					t.Fatalf("supervision wake = %+v, want turn progress %t", event, wantProgress)
				}
			default:
				t.Fatal("supervision did not publish a catalog change")
			}
		}
		for _, id := range []string{"first", "second"} {
			elapsed.Add(int64(15 * time.Second))
			activity.observeEvent(
				acp.AgentEvent{Type: acp.EventTypeToolCall, Title: "Inspect", ToolCallID: id, Timestamp: now()},
			)
			inspect(true)
		}
		elapsed.Add(int64(cfg.QuietAfter))
		inspect(false)
		if target.Info().Supervision.QuietWarning == nil {
			t.Fatal("the quiet turn did not report a warning")
		}
	})

	t.Run("Should renew the quiet window for every provider update", func(t *testing.T) {
		t.Parallel()

		startedAt := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		var elapsed atomic.Int64
		now := func() time.Time { return startedAt.Add(time.Duration(elapsed.Load())) }
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = 3*time.Minute, time.Minute
		h := newHarness(t, WithNow(now), WithSessionSupervision(cfg))
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		markTurnInFlight(target)
		activity := newPromptActivitySupervisor(t.Context(), h.manager, target,
			newPromptTurnDispatchState(target, target.CurrentTurnID(), TurnSourceUser, "hello"), cfg)

		for range 4 {
			activity.observeEvent(acp.AgentEvent{Type: acp.EventTypeThought, Timestamp: now(), Text: "working"})
			elapsed.Add(int64(2 * time.Minute))
			if err := h.manager.Supervise(t.Context(), now()); err != nil {
				t.Fatal(err)
			}
			if info := target.Info(); info.State != StateActive || info.Supervision.QuietWarning != nil {
				t.Fatalf("turn with ongoing provider activity: state = %s, warning = %+v",
					info.State, info.Supervision.QuietWarning)
			}
		}

		elapsed.Add(int64(time.Minute))
		if err := h.manager.Supervise(t.Context(), now()); err != nil {
			t.Fatal(err)
		}
		warning := target.Info().Supervision.QuietWarning
		if warning == nil || !warning.QuietSince.Equal(now().Add(-cfg.QuietAfter)) {
			t.Fatalf("quiet warning = %+v, want warning based on the last provider update", warning)
		}
		if warning.StopAt == nil || !warning.StopAt.Equal(now().Add(cfg.StopGrace)) {
			t.Fatalf("quiet warning = %+v, want inactivity stop after the configured grace", warning)
		}

		elapsed.Add(int64(cfg.StopGrace / 2))
		activity.observeEvent(acp.AgentEvent{Type: acp.EventTypeThought, Timestamp: now(), Text: "resumed work"})
		elapsed.Store(warning.StopAt.Sub(startedAt).Nanoseconds())
		if err := h.manager.Supervise(t.Context(), now()); err != nil {
			t.Fatal(err)
		}
		if info := target.Info(); info.State != StateActive || info.Supervision.QuietWarning != nil {
			t.Fatalf("turn at the previous stop time: state = %s, warning = %+v, want active without a warning",
				info.State, info.Supervision.QuietWarning)
		}
	})
}

func TestPromptActivitySupervisorProgressIsPersistedThroughPromptPump(t *testing.T) {
	h := newHarness(t,
		WithSessionSupervision(compozyconfig.SessionSupervisionConfig{
			ActivityHeartbeatInterval: time.Millisecond,
			ProgressNotifyInterval:    time.Millisecond,
			QuietAfter:                0,
			StopGrace:                 0,
			TimeoutCancelGrace:        time.Second,
		}),
	)
	session := createSession(t, h)
	source := make(chan acp.AgentEvent)
	h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		return source, nil
	}

	ctx, cancel := context.WithCancel(testutil.Context(t))
	events, err := h.manager.Prompt(ctx, session.ID, "long running")
	if err != nil {
		cancel()
		t.Fatalf("Prompt() error = %v", err)
	}
	defer cancel()

	progress := waitForPromptEvent(t, events, acp.EventTypeRuntimeProgress)
	if !strings.Contains(progress.Text, "Still working") {
		t.Fatalf("runtime progress text = %q, want Still working", progress.Text)
	}
	if progress.Runtime == nil {
		t.Fatal("runtime progress Runtime = nil, want activity payload")
	}

	source <- acp.AgentEvent{Type: acp.EventTypeDone}
	close(source)
	drainPromptEvents(t, events)
	stored := readStoredEvents(t, session)
	if !storedEventsContainType(stored, acp.EventTypeRuntimeProgress) {
		t.Fatalf("stored events = %#v, want runtime_progress persisted", stored)
	}

	meta := readMeta(t, session.MetaPath())
	if meta.Liveness != nil && meta.Liveness.Activity != nil {
		t.Fatalf("meta activity after prompt stream close = %#v, want cleared", meta.Liveness.Activity)
	}
}

// Invariant: warning is emitted once per quiet episode and real progress clears it. Owner: session; canonical activity suite.
func TestPromptActivitySupervisorWarningEmitsOnce(t *testing.T) {
	t.Run("Should warn once per quiet in-flight episode", func(t *testing.T) {
		now := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
		cfg := testSupervisionConfig()
		cfg.QuietAfter = time.Minute
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
		target := createSession(t, h)
		installAbsentWorkSources(h.manager)
		markTurnInFlight(target)
		for range 4 {
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Minute)
		}
		if countEventType(readStoredEvents(t, target), eventspkg.SessionSupervisionWarning) != 1 {
			t.Fatal("quiet episode must warn exactly once")
		}
		warning := target.Info().Supervision.QuietWarning
		if warning == nil || warning.StopAt != nil {
			t.Fatalf("warning-only policy = %#v", warning)
		}
		h.manager.recordWorkProgress(target, now)
		if target.Info().Supervision.QuietWarning != nil {
			t.Fatal("progress did not clear quiet warning")
		}
		now = now.Add(2*cfg.ActivityHeartbeatInterval + time.Second)
		if err := h.manager.Supervise(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Minute)
		if err := h.manager.Supervise(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		if countEventType(readStoredEvents(t, target), eventspkg.SessionSupervisionWarning) != 2 {
			t.Fatal("new quiet episode did not warn")
		}
		reportSessionStop(t, h, target.ID)
	})
}

// markTurnInFlight puts a turn in flight without a prompt pump: quiet supervision is a
// hung-turn watchdog and only applies while the session waits on its agent.
func markTurnInFlight(target *Session) {
	target.mu.Lock()
	target.currentTurnSource = TurnSourceUser
	target.currentTurnID = "turn-quiet"
	target.mu.Unlock()
}

func installAbsentWorkSources(manager *Manager) {
	for _, name := range WorkSignalKindValues() {
		if WorkSignalKind(name) == WorkSignalAgentProgress {
			continue
		}
		manager.SetWorkSignalSources(
			WorkSignalSource{
				Kind:   WorkSignalKind(name),
				Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) { return nil, nil }),
			},
		)
	}
}

func TestPromptActivityRuntimeEventDoesNotClearStallState(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
	h := newHarness(t, WithNow(func() time.Time { return now }))
	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	supervisor := newPromptActivitySupervisor(
		testutil.Context(t),
		h.manager,
		session,
		newPromptTurnDispatchState(session, "turn-stalled", TurnSourceUser, "hello"),
		testSupervisionConfig(),
	)
	supervisor.touch(now, runtimeActivityKindPromptStarted, "prompt started")
	session.markRuntimeStalled(store.SessionStallReasonActivityTimeout, now.Add(time.Second))

	supervisor.emitRuntimeEvent(acp.EventTypeRuntimeWarning, "Runtime activity timed out.", now.Add(2*time.Second), nil)

	meta := readMeta(t, session.MetaPath())
	if meta.Liveness == nil {
		t.Fatal("meta.Liveness = nil, want preserved stalled liveness")
	}
	if got, want := meta.Liveness.StallState, store.SessionStallStateDetected; got != want {
		t.Fatalf("meta.Liveness.StallState = %q, want %q", got, want)
	}
	if got, want := meta.Liveness.StallReason, store.SessionStallReasonActivityTimeout; got != want {
		t.Fatalf("meta.Liveness.StallReason = %q, want %q", got, want)
	}
	if meta.Liveness.Activity == nil {
		t.Fatal("meta.Liveness.Activity = nil, want runtime activity preserved")
	}
}

func TestPromptActivitySupervisorMarksUnhealthyProcessAsStalled(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	healthStore := newFakeSessionHealthStore()
	h := newHarness(t,
		WithNow(func() time.Time { return now }),
		WithSessionHealthStore(healthStore),
	)
	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	supervisor := newPromptActivitySupervisor(
		testutil.Context(t),
		h.manager,
		session,
		newPromptTurnDispatchState(session, "turn-unhealthy", TurnSourceUser, "hello"),
		testSupervisionConfig(),
	)
	supervisor.touch(now, runtimeActivityKindPromptStarted, "prompt started")

	proc := h.driver.lastProcess()
	if proc == nil {
		t.Fatal("lastProcess() = nil, want process")
	}
	proc.setHealth(subprocess.HealthState{
		Healthy:             false,
		LastCheckedAt:       now.Add(5 * time.Second),
		ConsecutiveFailures: 2,
		LastError:           "health_check: context deadline exceeded",
	})

	supervisor.evaluate(now.Add(6 * time.Second))

	meta := readMeta(t, session.MetaPath())
	if meta.Liveness == nil {
		t.Fatal("meta.Liveness = nil, want stalled liveness")
	}
	if got, want := meta.Liveness.StallState, store.SessionStallStateDetected; got != want {
		t.Fatalf("meta.Liveness.StallState = %q, want %q", got, want)
	}
	if got, want := meta.Liveness.StallReason, store.SessionStallReasonProcessUnhealthy; got != want {
		t.Fatalf("meta.Liveness.StallReason = %q, want %q", got, want)
	}
	if meta.Liveness.Activity == nil || meta.Liveness.Activity.LastActivityAt == nil ||
		!meta.Liveness.Activity.LastActivityAt.Equal(now) {
		t.Fatalf("meta.Liveness.Activity = %#v, want original prompt activity timestamp", meta.Liveness.Activity)
	}

	warning := readRuntimeEvent(t, supervisor.eventsChannel())
	if got, want := warning.Type, acp.EventTypeRuntimeWarning; got != want {
		t.Fatalf("warning event type = %q, want %q", got, want)
	}
	if !strings.Contains(warning.Text, "Runtime health check failed") {
		t.Fatalf("warning.Text = %q, want health failure text", warning.Text)
	}

	health, err := h.manager.storedSessionHealth(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("storedSessionHealth() error = %v", err)
	}
	if health.State != heartbeat.SessionHealthStatePrompting || health.Health != heartbeat.SessionHealthDegraded {
		t.Fatalf("storedSessionHealth() = %#v, want prompting/degraded", health)
	}
}

func TestPromptActivitySupervisorIgnoresSyntheticHeartbeatWhenProcessIsUnhealthy(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	healthStore := newFakeSessionHealthStore()
	h := newHarness(t,
		WithNow(func() time.Time { return now }),
		WithSessionHealthStore(healthStore),
	)
	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	supervisor := newPromptActivitySupervisor(
		testutil.Context(t),
		h.manager,
		session,
		newPromptTurnDispatchState(session, "turn-heartbeat", TurnSourceUser, "hello"),
		testSupervisionConfig(),
	)
	supervisor.touch(now, runtimeActivityKindPromptStarted, "prompt started")

	proc := h.driver.lastProcess()
	if proc == nil {
		t.Fatal("lastProcess() = nil, want process")
	}
	proc.setHealth(subprocess.HealthState{
		Healthy:             false,
		LastCheckedAt:       now.Add(5 * time.Second),
		ConsecutiveFailures: 2,
		LastError:           "health_check: context deadline exceeded",
	})

	supervisor.report(acp.PromptActivityReport{
		Timestamp: now.Add(10 * time.Second),
		Kind:      runtimeActivityKindAgentWaiting,
		Detail:    "waiting for provider",
	})

	meta := readMeta(t, session.MetaPath())
	if meta.Liveness == nil {
		t.Fatal("meta.Liveness = nil, want stalled liveness")
	}
	if got, want := meta.Liveness.StallReason, store.SessionStallReasonProcessUnhealthy; got != want {
		t.Fatalf("meta.Liveness.StallReason = %q, want %q", got, want)
	}
	if meta.Liveness.Activity == nil {
		t.Fatal("meta.Liveness.Activity = nil, want original activity preserved")
	}
	if got, want := meta.Liveness.Activity.LastActivityKind, runtimeActivityKindPromptStarted; got != want {
		t.Fatalf("meta.Liveness.Activity.LastActivityKind = %q, want %q", got, want)
	}
	if meta.Liveness.Activity.LastActivityAt == nil || !meta.Liveness.Activity.LastActivityAt.Equal(now) {
		t.Fatalf(
			"meta.Liveness.Activity.LastActivityAt = %#v, want original prompt activity timestamp",
			meta.Liveness.Activity.LastActivityAt,
		)
	}

	warning := readRuntimeEvent(t, supervisor.eventsChannel())
	if got, want := warning.Type, acp.EventTypeRuntimeWarning; got != want {
		t.Fatalf("warning event type = %q, want %q", got, want)
	}
}

func TestPromptActivitySupervisorIgnoresUnknownProcessHealthSnapshot(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	h := newHarness(t, WithNow(func() time.Time { return now }))
	session := createSession(t, h)
	t.Cleanup(func() {
		reportSessionStop(t, h, session.ID)
	})

	supervisor := newPromptActivitySupervisor(
		testutil.Context(t),
		h.manager,
		session,
		newPromptTurnDispatchState(session, "turn-unknown-health", TurnSourceUser, "hello"),
		testSupervisionConfig(),
	)
	supervisor.touch(now, runtimeActivityKindPromptStarted, "prompt started")

	proc := h.driver.lastProcess()
	if proc == nil {
		t.Fatal("lastProcess() = nil, want process")
	}
	proc.setHealth(subprocess.HealthState{})

	supervisor.evaluate(now.Add(5 * time.Second))

	meta := readMeta(t, session.MetaPath())
	if meta.Liveness == nil {
		t.Fatal("meta.Liveness = nil, want liveness")
	}
	if got := meta.Liveness.StallState; got != "" {
		t.Fatalf("meta.Liveness.StallState = %q, want empty", got)
	}
	if got := meta.Liveness.StallReason; got != "" {
		t.Fatalf("meta.Liveness.StallReason = %q, want empty", got)
	}

	select {
	case event := <-supervisor.eventsChannel():
		t.Fatalf("unexpected runtime event for unknown health snapshot: %#v", event)
	default:
	}
}

// Invariant: quiet grace settles through the shared verified stop ladder and emits a truthful terminal event.
// Owner: session lifecycle; this existing activity suite owns the supervision trigger.
func TestPromptActivitySupervisorTimeoutCancelsThenStopsSession(t *testing.T) {
	t.Run("Should settle a quiet in-flight turn through the verified stop ladder", func(t *testing.T) {
		now := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = time.Second, time.Second
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
		target := createSession(t, h)
		installAbsentWorkSources(h.manager)
		markTurnInFlight(target)
		for range 2 {
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
		}
		if countEventType(readStoredEvents(t, target), eventspkg.SessionSupervisionStopped) != 0 {
			t.Fatal("supervision stopped before settlement")
		}
		if err := h.manager.Supervise(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		outcome, err := h.manager.AwaitStopped(t.Context(), target.ID)
		if err != nil || !outcome.Verified || outcome.Cause != CauseInactivity {
			t.Fatalf("stop = %#v, %v", outcome, err)
		}
		if h.driver.cancelCalls != 1 || h.driver.stopCalls != 1 {
			t.Fatalf("cancel/stop = %d/%d", h.driver.cancelCalls, h.driver.stopCalls)
		}
		if countEventType(readStoredEvents(t, target), eventspkg.SessionSupervisionStopped) != 1 {
			t.Fatal("missing unique supervision settlement")
		}
	})
}

func TestPromptActivitySupervisorRecordsRecoveredMarker(t *testing.T) {
	t.Parallel()

	t.Run("Should persist recovered marker when activity clears a stalled session", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 22, 10, 15, 0, 0, time.UTC)
		h := newHarness(t, WithNow(func() time.Time { return now }))
		session := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})

		supervisor := newPromptActivitySupervisor(
			testutil.Context(t),
			h.manager,
			session,
			newPromptTurnDispatchState(session, "turn-recovered", TurnSourceUser, "hello"),
			testSupervisionConfig(),
		)
		session.markRuntimeStalled(store.SessionStallReasonProcessUnhealthy, now)
		supervisor.touch(now.Add(time.Second), runtimeActivityKindAgentWaiting, "provider responded")

		meta := readMeta(t, session.MetaPath())
		if meta.Liveness == nil {
			t.Fatal("meta.Liveness = nil, want liveness after recovery")
		}
		if meta.Liveness.StallState != "" || meta.Liveness.StallReason != "" {
			t.Fatalf("meta.Liveness stall = %#v, want cleared after recovery", meta.Liveness)
		}
		marker := requireTranscriptMarker(t, h.manager, session.ID, transcript.MarkerSessionRecovered)
		if got, want := marker.Evidence["stall_reason"], store.SessionStallReasonProcessUnhealthy; got != want {
			t.Fatalf("recovered marker stall_reason = %#v, want %q", got, want)
		}
	})

	t.Run("Should emit one recovered marker for repeated activity after one stall", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 22, 10, 20, 0, 0, time.UTC)
		h := newHarness(t, WithNow(func() time.Time { return now }))
		session := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})

		supervisor := newPromptActivitySupervisor(
			testutil.Context(t),
			h.manager,
			session,
			newPromptTurnDispatchState(session, "turn-recovered-once", TurnSourceUser, "hello"),
			testSupervisionConfig(),
		)
		session.markRuntimeStalled(store.SessionStallReasonActivityTimeout, now)
		supervisor.touch(now.Add(time.Second), runtimeActivityKindAgentWaiting, "provider responded")
		supervisor.touch(now.Add(2*time.Second), runtimeActivityKindAgentWaiting, "provider responded again")

		got := countTranscriptMarkers(
			t,
			h.manager,
			session.ID,
			transcript.MarkerSessionRecovered,
		)
		if want := 1; got != want {
			t.Fatalf("recovered marker count = %d, want %d", got, want)
		}
	})
}

func TestPromptActivitySupervisorPromptDeadlineStopsWithDeadlineDetail(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	h := newHarness(t, WithNow(func() time.Time { return now }))
	session := createSession(t, h)
	session.setCurrentTurnSource(TurnSourceUser)
	session.setCurrentPromptMeta(acp.PromptMeta{TurnSource: acp.PromptTurnSourceUser})

	config := testSupervisionConfig()
	config.TimeoutCancelGrace = 200 * time.Millisecond
	supervisor := newPromptActivitySupervisor(
		testutil.Context(t),
		h.manager,
		session,
		newPromptTurnDispatchState(session, "turn-deadline", TurnSourceUser, "hello"),
		config,
	)
	deadline := now.Add(time.Second)
	supervisor.deadlineAt = &deadline
	supervisor.touch(now, runtimeActivityKindPromptStarted, "prompt started")

	done := make(chan struct{})
	go func() {
		defer close(done)
		supervisor.handlePromptDeadline(now.Add(2 * time.Second))
	}()

	warning := readRuntimeEvent(t, supervisor.eventsChannel())
	if got, want := warning.Type, acp.EventTypeRuntimeWarning; got != want {
		t.Fatalf("warning event type = %q, want %q", got, want)
	}
	if warning.Runtime == nil {
		t.Fatal("warning.Runtime = nil, want runtime activity payload")
	}
	if warning.Runtime.DeadlineAt == nil || !warning.Runtime.DeadlineAt.Equal(deadline) {
		t.Fatalf("warning.Runtime.DeadlineAt = %#v, want %s", warning.Runtime.DeadlineAt, deadline)
	}
	if got, want := warning.Runtime.ElapsedMS, int64(2000); got != want {
		t.Fatalf("warning.Runtime.ElapsedMS = %d, want %d", got, want)
	}

	var raw map[string]any
	if err := json.Unmarshal(warning.Raw, &raw); err != nil {
		t.Fatalf("json.Unmarshal(warning.Raw) error = %v", err)
	}
	if got, want := raw["deadline_at"], deadline.Format(time.RFC3339Nano); got != want {
		t.Fatalf("warning.Raw deadline_at = %#v, want %#v", got, want)
	}
	if got, want := raw["elapsed_ms"], float64(2000); got != want {
		t.Fatalf("warning.Raw elapsed_ms = %#v, want %#v", got, want)
	}
	if got := h.driver.cancelCalls; got != 0 {
		t.Fatalf("driver cancel calls before runtime warning ack = %d, want 0", got)
	}
	if got := h.driver.stopCalls; got != 0 {
		t.Fatalf("driver stop calls before runtime warning ack = %d, want 0", got)
	}

	supervisor.ackPromptDeadlineWarning(warning)

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handlePromptDeadline() did not return after runtime warning ack")
	}

	if got := h.driver.cancelCalls; got != 1 {
		t.Fatalf("driver cancel calls = %d, want 1", got)
	}
	if got := h.driver.stopCalls; got != 1 {
		t.Fatalf("driver stop calls = %d, want 1", got)
	}

	meta := readMeta(t, session.MetaPath())
	if meta.StopReason == nil || *meta.StopReason != store.StopTimeout {
		t.Fatalf("meta.StopReason = %#v, want %q", meta.StopReason, store.StopTimeout)
	}
	if got, want := meta.StopDetail, store.SessionStallReasonPromptDeadlineExceeded; got != want {
		t.Fatalf("meta.StopDetail = %q, want %q", got, want)
	}
	if meta.Liveness == nil || meta.Liveness.Activity != nil {
		t.Fatalf("meta.Liveness = %#v, want cleared activity after forced stop", meta.Liveness)
	}
}

func TestPromptActivitySupervisorTimeoutStopDeadline(t *testing.T) {
	t.Parallel()

	defaultGrace := compozyconfig.DefaultSessionSupervisionConfig().TimeoutCancelGrace
	testCases := []struct {
		name       string
		supervisor *promptActivitySupervisor
		want       time.Duration
	}{
		{
			name:       "Should use default timeout cancel grace for nil supervisor",
			supervisor: nil,
			want:       defaultGrace,
		},
		{
			name: "Should use default timeout cancel grace for zero configured grace",
			supervisor: &promptActivitySupervisor{
				config: compozyconfig.SessionSupervisionConfig{},
			},
			want: defaultGrace,
		},
		{
			name: "Should use default timeout cancel grace for negative configured grace",
			supervisor: &promptActivitySupervisor{
				config: compozyconfig.SessionSupervisionConfig{
					TimeoutCancelGrace: -time.Millisecond,
				},
			},
			want: defaultGrace,
		},
		{
			name: "Should use lifecycle minimum for short configured grace",
			supervisor: &promptActivitySupervisor{
				config: compozyconfig.SessionSupervisionConfig{
					TimeoutCancelGrace: 42 * time.Millisecond,
				},
			},
			want: defaultLifecycleTimeout,
		},
		{
			name: "Should use configured timeout cancel grace above lifecycle minimum",
			supervisor: &promptActivitySupervisor{
				config: compozyconfig.SessionSupervisionConfig{
					TimeoutCancelGrace: defaultLifecycleTimeout + time.Second,
				},
			},
			want: defaultLifecycleTimeout + time.Second,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := tc.supervisor.timeoutStopDeadline(); got != tc.want {
				t.Fatalf("timeoutStopDeadline() = %s, want %s", got, tc.want)
			}
		})
	}
}

func testSupervisionConfig() compozyconfig.SessionSupervisionConfig {
	return compozyconfig.SessionSupervisionConfig{
		ActivityHeartbeatInterval: time.Hour,
		ProgressNotifyInterval:    0,
		QuietAfter:                0,
		StopGrace:                 0,
		TimeoutCancelGrace:        time.Second,
	}
}

func waitForPromptEvent(t *testing.T, events <-chan acp.AgentEvent, eventType string) acp.AgentEvent {
	t.Helper()

	deadline := time.After(time.Second)
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatalf("prompt events closed before %s", eventType)
			}
			if event.Type == eventType {
				return event
			}
		case <-deadline:
			t.Fatalf("timed out waiting for prompt event %s", eventType)
		}
	}
}

func readRuntimeEvent(t *testing.T, events <-chan acp.AgentEvent) acp.AgentEvent {
	t.Helper()

	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for runtime event")
	}
	return acp.AgentEvent{}
}

func drainPromptEvents(t *testing.T, events <-chan acp.AgentEvent) {
	t.Helper()

	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for prompt event channel to close")
		}
	}
}

func requireTranscriptMarker(t *testing.T, manager *Manager, sessionID string, kind string) transcript.Marker {
	t.Helper()

	eventsList, err := manager.Events(
		testutil.Context(t),
		sessionID,
		store.EventQuery{Type: eventspkg.TranscriptMarkerCreated},
	)
	if err != nil {
		t.Fatalf("Events(transcript marker) error = %v", err)
	}
	for _, event := range eventsList {
		agentEvent, err := transcript.UnmarshalAgentEvent(event.Content)
		if err != nil {
			t.Fatalf("transcript.UnmarshalAgentEvent(%s) error = %v", event.ID, err)
		}
		marker, ok := transcript.ParseMarker(agentEvent.Raw)
		if ok && marker.Kind == kind {
			return marker.Normalize()
		}
	}
	t.Fatalf("transcript marker %q not found in %#v", kind, eventsList)
	return transcript.Marker{}
}

func countTranscriptMarkers(t *testing.T, manager *Manager, sessionID string, kind string) int {
	t.Helper()

	eventsList, err := manager.Events(
		testutil.Context(t),
		sessionID,
		store.EventQuery{Type: eventspkg.TranscriptMarkerCreated},
	)
	if err != nil {
		t.Fatalf("Events(transcript marker) error = %v", err)
	}
	count := 0
	for _, event := range eventsList {
		agentEvent, err := transcript.UnmarshalAgentEvent(event.Content)
		if err != nil {
			t.Fatalf("transcript.UnmarshalAgentEvent(%s) error = %v", event.ID, err)
		}
		marker, ok := transcript.ParseMarker(agentEvent.Raw)
		if ok && marker.Kind == kind {
			count++
		}
	}
	return count
}

func storedEventsContainType(events []store.SessionEvent, eventType string) bool {
	for _, event := range events {
		if event.Type == eventType {
			return true
		}
	}
	return false
}

// Invariant: only fresh authoritative evidence protects a session; source failures remain explicit.
// Owner: session signal aggregation; canonical activity/supervision suite (UT-058..061, UT-123..126/130).
func TestWorkSignalRegistryFreshnessAndUnknownSources(t *testing.T) {
	t.Run("Should preserve real attention during fresh progress and clear it after recovery", func(t *testing.T) {
		now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
		registry := NewWorkSignalRegistry()
		attention := "Loop node is quarantined; retry after repairing the failure."
		for _, kind := range WorkSignalKindValues() {
			registry.Register(WorkSignalSource{Kind: WorkSignalKind(kind), Source: SignalSourceFunc(
				func(context.Context, string) ([]WorkSignal, error) { return nil, nil },
			)})
		}
		for _, kind := range []WorkSignalKind{WorkSignalAgentProgress, WorkSignalLoopRun} {
			registry.Register(
				WorkSignalSource{
					Kind: kind,
					Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
						signal := WorkSignal{Kind: kind, Since: now, ValidUntil: now.Add(time.Minute)}
						if kind == WorkSignalLoopRun {
							signal.AttentionReason = attention
						}
						return []WorkSignal{signal}, nil
					}),
				},
			)
		}
		if state := registry.Inspect(
			t.Context(),
			"session",
			now,
		); !supervisionNeedsAttention(state) ||
			len(state.WorkSignals) != 2 {
			t.Fatalf("fresh work hid real attention: %#v", state)
		}
		attention = ""
		if state := registry.Inspect(t.Context(), "session", now); supervisionNeedsAttention(state) {
			t.Fatalf("recovered run retained attention: %#v", state)
		}
	})

	now := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
	for _, name := range WorkSignalKindValues() {
		t.Run(name, func(t *testing.T) {
			kind := WorkSignalKind(name)
			registry := NewWorkSignalRegistry()
			for _, sourceKind := range WorkSignalKindValues() {
				registry.Register(
					WorkSignalSource{
						Kind: WorkSignalKind(sourceKind),
						Source: SignalSourceFunc(
							func(context.Context, string) ([]WorkSignal, error) { return nil, nil },
						),
					},
				)
			}
			registry.Register(
				WorkSignalSource{
					Kind: kind,
					Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
						return []WorkSignal{
							{
								Kind:       kind,
								Since:      now.Add(-time.Minute),
								ValidUntil: now,
								Ref:        "work",
								StaleAttention: kind == WorkSignalToolRunning || kind == WorkSignalActiveChild ||
									kind == WorkSignalLoopRun,
							},
						}, nil
					}),
				},
			)
			atBoundary := registry.Inspect(t.Context(), "session", now)
			strict := kind == WorkSignalTaskLease || kind == WorkSignalScheduledWait
			if (len(atBoundary.WorkSignals) == 0) != strict {
				t.Fatalf("boundary evidence = %#v", atBoundary)
			}
			stale := registry.Inspect(t.Context(), "session", now.Add(time.Nanosecond))
			if len(stale.WorkSignals) != 0 {
				t.Fatal("stale evidence remains present")
			}
			wantAttention := kind == WorkSignalToolRunning || kind == WorkSignalActiveChild || kind == WorkSignalLoopRun
			if supervisionNeedsAttention(stale) != wantAttention {
				t.Fatalf("stale attention = %#v", stale)
			}
			registry.Register(
				WorkSignalSource{
					Kind: kind,
					Source: SignalSourceFunc(
						func(context.Context, string) ([]WorkSignal, error) { return nil, errors.New("inspection failed") },
					),
				},
			)
			unknown := registry.Inspect(t.Context(), "session", now)
			if len(unknown.WorkSignals) != 0 || !supervisionNeedsAttention(unknown) {
				t.Fatalf("unknown = %#v", unknown)
			}
		})
	}
}

// Invariant: zero quiet disables both actions, and unknown inspection cannot trigger an automatic stop.
// Owner: session; canonical activity/supervision suite (UT-064, IT-025 decision boundary).
func TestSupervisionDisableAndSourceFailure(t *testing.T) {
	for _, mode := range []string{"disabled", "unknown", "valid", "stale"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
			cfg := testSupervisionConfig()
			cfg.QuietAfter, cfg.StopGrace = time.Second, time.Second
			if mode == "disabled" {
				cfg.QuietAfter = 0
			}
			h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
			target := createSession(t, h)
			installAbsentWorkSources(h.manager)
			markTurnInFlight(target)
			fixed := now
			if mode != "disabled" {
				h.manager.SetWorkSignalSources(
					WorkSignalSource{
						Kind: WorkSignalToolRunning,
						Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
							if mode == "unknown" {
								return nil, errors.New("registry unavailable")
							}
							until := fixed.Add(time.Hour)
							if mode == "stale" {
								until = fixed.Add(-time.Second)
							}
							return []WorkSignal{
								{
									Kind:           WorkSignalToolRunning,
									Since:          fixed.Add(-time.Minute),
									ValidUntil:     until,
									Ref:            "tool",
									StaleAttention: true,
								},
							}, nil
						}),
					},
				)
			}
			for range 3 {
				if err := h.manager.Supervise(t.Context(), now); err != nil {
					t.Fatal(err)
				}
				if mode != "stale" {
					now = now.Add(time.Minute)
				} else if target.Info().State == StateActive {
					now = now.Add(time.Second)
				}
			}
			if mode == "stale" {
				outcome, err := h.manager.AwaitStopped(t.Context(), target.ID)
				if err != nil || !outcome.Verified {
					t.Fatalf("stale work did not stop: %#v, %v", outcome, err)
				}
				return
			}
			if target.Info().State != StateActive || target.Info().Supervision.QuietWarning != nil {
				t.Fatalf("unexpected action: %#v", target.Info())
			}
			if mode == "unknown" {
				assertSupervisionEventCorrelation(t, h.manager, target, eventspkg.SessionSupervisionSourceError)
				if BadgeForInfo(target.Info()) != BadgeNeedsAttention {
					t.Fatal("source error did not surface attention")
				}
				if countEventType(readStoredEvents(t, target), eventspkg.SessionSupervisionSourceError) != 1 {
					t.Fatal("source error must emit once while unchanged")
				}
			}
			reportSessionStop(t, h, target.ID)
		})
	}
}

// Invariant: retrying a failed warning append keeps the same episode identity.
// Owner: session supervision; canonical activity suite, recorder I/O boundary.
func TestSupervisionWarningRetriesSameEpisode(t *testing.T) {
	for _, afterCommit := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should retry once after commit %t", afterCommit), func(t *testing.T) {
			now := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
			cfg := testSupervisionConfig()
			cfg.QuietAfter, cfg.StopGrace = time.Second, time.Hour
			h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
			target := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			installAbsentWorkSources(h.manager)
			markTurnInFlight(target)
			recorder := &quietWarningFailingRecorder{EventRecorder: target.recorderHandle(), afterCommit: afterCommit}
			recorder.fail.Store(true)
			target.mu.Lock()
			target.recorder = recorder
			target.mu.Unlock()
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
			if err := h.manager.Supervise(t.Context(), now); err == nil {
				t.Fatal("warning persistence failure was hidden")
			}
			first := target.Info().Supervision.QuietWarning
			if first == nil {
				t.Fatal("warning episode was discarded")
			}
			recorder.fail.Store(false)
			now = now.Add(time.Second)
			for range 2 {
				if err := h.manager.Supervise(t.Context(), now); err != nil {
					t.Fatal(err)
				}
			}
			current := target.Info().Supervision.QuietWarning
			if current == nil || !current.WarnedAt.Equal(first.WarnedAt) {
				t.Fatalf("warning changed identity: %+v", current)
			}
			if countEventType(readStoredEvents(t, target), eventspkg.SessionSupervisionWarning) != 1 {
				t.Fatal("warning was duplicated or lost")
			}
		})
	}
}

type quietWarningFailingRecorder struct {
	EventRecorder
	fail        atomic.Bool
	afterCommit bool
}

func (r *quietWarningFailingRecorder) AppendEventIfAbsent(
	ctx context.Context,
	event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	failing := event.Type == eventspkg.SessionSupervisionWarning && r.fail.Load()
	if failing && !r.afterCommit {
		return store.SessionEvent{}, false, errors.New("warning persistence failed")
	}
	persisted, inserted, err := r.EventRecorder.(idempotentSessionEventAppender).AppendEventIfAbsent(ctx, event)
	if failing {
		return persisted, inserted, errors.Join(err, errors.New("warning acknowledgement lost"))
	}
	return persisted, inserted, err
}

// Canonical supervision event coverage: lifecycle and failure paths above own emissions.
func assertSupervisionEventCorrelation(t *testing.T, manager *Manager, target *Session, kind string) {
	t.Helper()
	rows, err := manager.Events(t.Context(), target.ID, store.EventQuery{Type: kind})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("%s event count = %d", kind, len(rows))
	}
	event, err := transcript.UnmarshalAgentEvent(rows[0].Content)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(event.Raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["workspace_id"] != target.WorkspaceID || payload["session_id"] != target.ID ||
		payload["turn_id"] != rows[0].TurnID ||
		rows[0].TurnID == "" ||
		payload["actor_id"] != "daemon" ||
		payload["actor_kind"] != "system" ||
		event.ActorID != "daemon" ||
		event.ActorKind != "system" {
		t.Fatalf("%s correlation = %+v / %+v", kind, payload, event.EventCorrelation)
	}
}

func TestPromptActivitySupervisorEventBatch(t *testing.T) {
	t.Run(
		"Should coalesce repeated prose snapshots without delaying live activity or tool changes",
		func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
			h := newHarness(t, WithNow(func() time.Time { return now }))
			sess := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			s := newPromptActivitySupervisor(testutil.Context(t), h.manager, sess,
				newPromptTurnDispatchState(sess, "turn-stream", TurnSourceUser, "stream"), testSupervisionConfig())
			defer s.cancel()
			message := func(at time.Duration, text string) {
				s.observeEventBatch(
					[]acp.AgentEvent{{Type: acp.EventTypeAgentMessage, Text: text, Timestamp: now.Add(at)}},
				)
			}
			message(0, "first")
			message(100*time.Millisecond, "latest")
			if detail := s.runtimeActivity(now.Add(100 * time.Millisecond)).LastActivityDetail; detail != "latest" {
				t.Fatalf("live detail = %q", detail)
			}
			if detail := readMeta(t, sess.MetaPath()).Liveness.Activity.LastActivityDetail; detail != "first" {
				t.Fatalf("metadata changed between checkpoints: %q", detail)
			}
			message(time.Second, "checkpoint")
			if detail := readMeta(t, sess.MetaPath()).Liveness.Activity.LastActivityDetail; detail != "checkpoint" {
				t.Fatalf("checkpoint detail = %q", detail)
			}
			s.observeEvent(
				acp.AgentEvent{
					Type:       acp.EventTypeToolCall,
					ToolCallID: "tool",
					Timestamp:  now.Add(1100 * time.Millisecond),
				},
			)
			if id := readMeta(t, sess.MetaPath()).Liveness.Activity.ToolCallID; id != "tool" {
				t.Fatalf("missing tool transition: %q", id)
			}
		},
	)

	t.Run("Should retry a failed prose snapshot on the next fragment", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
		h := newHarness(t, WithNow(func() time.Time { return now }))
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		supervisor := newPromptActivitySupervisor(
			testutil.Context(t), h.manager, sess,
			newPromptTurnDispatchState(sess, "turn-retry", TurnSourceUser, "stream"), testSupervisionConfig(),
		)
		defer supervisor.cancel()
		message := func(at time.Duration, text string) {
			supervisor.observeEvent(acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, Text: text, Timestamp: now.Add(at),
			})
		}
		message(0, "initial")
		path := sess.MetaPath()
		// A directory at the metadata path prevents the next atomic file replacement.
		blocked := t.TempDir()
		sess.mu.Lock()
		sess.metaPath = blocked
		sess.mu.Unlock()
		message(time.Second, "failed save")
		sess.mu.Lock()
		sess.metaPath = path
		sess.mu.Unlock()
		if detail := readMeta(t, path).Liveness.Activity.LastActivityDetail; detail != "initial" {
			t.Fatalf("metadata after failed save = %q", detail)
		}
		message(1100*time.Millisecond, "retry")
		if detail := readMeta(t, path).Liveness.Activity.LastActivityDetail; detail != "retry" {
			t.Fatalf("next fragment did not repair the failed save: %q", detail)
		}
		message(1200*time.Millisecond, "later")
		if detail := readMeta(t, path).Liveness.Activity.LastActivityDetail; detail != "retry" {
			t.Fatalf("successful retry did not restart the save interval: %q", detail)
		}
	})

	t.Run("Should preserve tool transitions and latest activity across a batch", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
		h := newHarness(t, WithNow(func() time.Time { return now }))
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		supervisor := newPromptActivitySupervisor(
			testutil.Context(t), h.manager, sess,
			newPromptTurnDispatchState(sess, "turn-batch", TurnSourceUser, "batch"), testSupervisionConfig(),
		)
		supervisor.observeEvent(acp.AgentEvent{
			Type: acp.EventTypeToolCall, Title: "Old tool", ToolCallID: "old", Timestamp: now,
		})
		supervisor.observeEventBatch([]acp.AgentEvent{
			{Type: acp.EventTypeToolResult, ToolCallID: "old", Timestamp: now.Add(time.Second)},
			{Type: acp.EventTypeToolCall, ToolCallID: "new", Timestamp: now.Add(2 * time.Second)},
			{Type: acp.EventTypeAgentMessage, Text: "Still working", Timestamp: now.Add(3 * time.Second)},
		})
		meta := readMeta(t, sess.MetaPath())
		if meta.Liveness == nil || meta.Liveness.Activity == nil {
			t.Fatal("batch activity was not persisted")
		}
		activity := meta.Liveness.Activity
		if activity.CurrentTool != "" || activity.ToolCallID != "new" ||
			activity.LastActivityKind != acp.EventTypeAgentMessage || activity.LastActivityDetail != "Still working" ||
			activity.LastActivityAt == nil || !activity.LastActivityAt.Equal(now.Add(3*time.Second)) {
			t.Fatalf("batch activity = %#v, want newest tool identity without stale title and latest prose", activity)
		}
		supervisor.observeEventBatch([]acp.AgentEvent{
			{Type: acp.EventTypeToolResult, ToolCallID: "new", Timestamp: now.Add(4 * time.Second)},
			{Type: acp.EventTypeThought, Text: "Next step", Timestamp: now.Add(5 * time.Second)},
		})
		activity = readMeta(t, sess.MetaPath()).Liveness.Activity
		if activity.CurrentTool != "" || activity.ToolCallID != "" ||
			activity.LastActivityKind != acp.EventTypeThought {
			t.Fatalf("completed batch activity = %#v, want tool cleared with latest thought", activity)
		}
	})
}

// Invariant: quiet supervision is a hung-turn watchdog; a session waiting for the operator never warns or
// stops for inactivity. Owner: session supervision; canonical activity/supervision suite.
func TestSupervisionIgnoresSessionWaitingForOperator(t *testing.T) {
	// Invariant: held queue attention does not suppress the hung-turn watchdog.
	t.Run("Should warn about a silent in-flight turn while input is held", func(t *testing.T) {
		now := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = time.Second, time.Minute
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		installAbsentWorkSources(h.manager)
		h.manager.SetWorkSignalSources(WorkSignalSource{Kind: WorkSignalHeldInput,
			Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
				return []WorkSignal{{Kind: WorkSignalHeldInput, Since: now, ValidUntil: now.Add(time.Hour),
					AttentionReason: "Input held by paused instance: manual"}}, nil
			}),
		})
		markTurnInFlight(target)
		for range 2 {
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
		}
		if target.Info().Supervision.QuietWarning == nil {
			t.Fatal("held input suppressed quiet warning")
		}
	})

	t.Run("Should not warn or stop a session with no turn in flight", func(t *testing.T) {
		now := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = time.Second, time.Second
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		installAbsentWorkSources(h.manager)
		for range 4 {
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Minute)
		}
		info := target.Info()
		if info.State != StateActive || info.Supervision.QuietWarning != nil {
			t.Fatalf("idle session state = %s, warning = %#v", info.State, info.Supervision.QuietWarning)
		}
		if countEventType(readStoredEvents(t, target), eventspkg.SessionSupervisionWarning) != 0 {
			t.Fatal("idle session recorded a quiet warning")
		}
	})
	t.Run("Should not warn while the turn waits on a pending operator interaction", func(t *testing.T) {
		now := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = time.Second, time.Second
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
		target := createSession(t, h)
		installAbsentWorkSources(h.manager)
		markTurnInFlight(target)
		target.mu.Lock()
		target.PendingInteractions = []store.PendingInteraction{{InteractionID: "permission-1"}}
		target.mu.Unlock()
		for range 3 {
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Minute)
		}
		if info := target.Info(); info.State != StateActive || info.Supervision.QuietWarning != nil {
			t.Fatalf("pending interaction state = %s, warning = %#v", info.State, info.Supervision.QuietWarning)
		}
		target.mu.Lock()
		target.PendingInteractions = nil
		target.currentTurnSource, target.currentTurnID = "", ""
		target.mu.Unlock()
		reportSessionStop(t, h, target.ID)
	})
	t.Run("Should clear the quiet warning when the turn ends", func(t *testing.T) {
		now := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = time.Second, time.Minute
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		installAbsentWorkSources(h.manager)
		markTurnInFlight(target)
		for range 2 {
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
		}
		if target.Info().Supervision.QuietWarning == nil {
			t.Fatal("quiet in-flight turn did not warn")
		}
		target.mu.Lock()
		target.currentTurnSource, target.currentTurnID = "", ""
		target.mu.Unlock()
		for range 2 {
			if err := h.manager.Supervise(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Minute)
		}
		if info := target.Info(); info.State != StateActive || info.Supervision.QuietWarning != nil {
			t.Fatalf("ended turn state = %s, warning = %#v", info.State, info.Supervision.QuietWarning)
		}
	})
}

// Invariant: an idle runtime the agent can reload is released silently — the session stays active and idle —
// and the next prompt reloads the same ACP session, replaying the transcript only when the load fails.
// Owner: session supervision and runtime binding; canonical activity/supervision suite.
func TestSupervisionReleasesIdleRuntime(t *testing.T) {
	idleReleaseHarness := func(
		t *testing.T, configure func(*harness, *CreateOpts), opts ...Option,
	) (
		*harness, *Session, func() time.Time, func(time.Duration),
	) {
		t.Helper()
		var nowMu sync.Mutex
		now := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)
		clock := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now }
		advance := func(step time.Duration) { nowMu.Lock(); now = now.Add(step); nowMu.Unlock() }
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace, cfg.IdleReleaseAfter = time.Second, time.Second, time.Minute
		h := newHarness(t, append([]Option{WithNow(clock), WithSessionSupervision(cfg)}, opts...)...)
		start := &CreateOpts{AgentName: "coder", Name: "session", Workspace: h.workspaceID}
		if configure != nil {
			configure(h, start)
		}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		target, err := h.manager.Create(testutil.Context(t), start)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		installAbsentWorkSources(h.manager)
		return h, target, clock, advance
	}
	superviseFor := func(t *testing.T, h *harness, clock func() time.Time, advance func(time.Duration), ticks int) {
		t.Helper()
		for range ticks {
			if err := h.manager.Supervise(t.Context(), clock()); err != nil {
				t.Fatal(err)
			}
			advance(time.Minute)
		}
	}
	driverCounts := func(h *harness) (int, []acp.StartOpts) {
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		return h.driver.stopCalls, slices.Clone(h.driver.startCalls)
	}
	setStopHook := func(h *harness, hook func(*fakeProcess) error) {
		h.driver.mu.Lock()
		h.driver.stopHook = hook
		h.driver.mu.Unlock()
	}
	// superviseUntilReleaseError ticks the release window and returns its first failure.
	superviseUntilReleaseError := func(h *harness, clock func() time.Time, advance func(time.Duration)) error {
		for range 3 {
			if err := h.manager.Supervise(context.Background(), clock()); err != nil {
				return err
			}
			advance(time.Minute)
		}
		return nil
	}
	refusedStops := func(refusals int, err error) func(*fakeProcess) error {
		var remaining atomic.Int32
		remaining.Store(int32(refusals))
		return func(proc *fakeProcess) error {
			if remaining.Add(-1) >= 0 {
				return err
			}
			proc.exit()
			return nil
		}
	}

	for _, tc := range []struct {
		name            string
		disabled        bool
		staleTurn       bool
		staleGeneration bool
		unknown         bool
		toolRunning     bool
		release         bool
	}{
		{name: "Should release after completion despite fresh progress evidence", release: true},
		{name: "Should keep the completed runtime when idle release is disabled", disabled: true},
		{name: "Should keep the runtime of a later turn", staleTurn: true},
		{name: "Should keep a replacement runtime", staleGeneration: true},
		{name: "Should retain a completed runtime if a work source fails", unknown: true},
		{name: "Should retain a completed runtime with a live ACP tool", toolRunning: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testSupervisionConfig()
			cfg.IdleReleaseAfter = time.Hour
			if tc.disabled {
				cfg.IdleReleaseAfter = 0
			}
			h, target, clock, _ := idleReleaseHarness(t, nil, WithSessionSupervision(cfg))
			events, err := h.manager.Prompt(testutil.Context(t), target.ID, "child task")
			if err != nil {
				t.Fatal(err)
			}
			drainPromptEvents(t, events)
			target.mu.RLock()
			turn, generation := target.lastReleasedTurnID, target.RuntimeGeneration
			target.mu.RUnlock()
			if turn == "" {
				t.Fatal("the completed prompt has no turn ID")
			}
			if tc.staleTurn {
				turn = "older-turn"
			}
			if tc.staleGeneration {
				generation--
			}
			h.manager.recordWorkProgress(target, clock())
			h.manager.SetWorkSignalSources(WorkSignalSource{
				Kind: WorkSignalToolRunning,
				Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
					if tc.unknown {
						return nil, errors.New("tool registry unavailable")
					}
					if tc.toolRunning {
						return []WorkSignal{{
							Kind: WorkSignalToolRunning, Since: clock(), ValidUntil: clock().Add(time.Minute),
						}}, nil
					}
					return nil, nil
				}),
			})
			runtime := managerSubagentRuntime{m: h.manager}
			if err := runtime.ReleaseCompleted(t.Context(), target.ID, turn, generation); err != nil {
				t.Fatal(err)
			}
			info := target.Info()
			if tc.release {
				release := target.runtimeBindingSnapshot().runtimeRelease
				if release == nil || release.process != nil || release.acpSessionID != info.ACPSessionID {
					t.Fatal("the release must retain the ACP session ID and discard the verified process")
				}
			}
			if info.State != StateActive || (info.RuntimeStatus == RuntimeStatusUnbound) != tc.release ||
				(target.processHandle() == nil) != tc.release {
				t.Fatalf("completed session = %s/%s, want release = %t", info.State, info.RuntimeStatus, tc.release)
			}
		})
	}

	t.Run("Should retire the hosted launch before an idle process exits", func(t *testing.T) {
		t.Parallel()
		hosted := newRecordingReplayLauncher()
		h, target, clock, advance := idleReleaseHarness(t, nil, WithHostedMCPLauncher(hosted))
		setStopHook(h, func(proc *fakeProcess) error {
			if got := hosted.releaseSessionIDs(); !slices.Equal(got, []string{target.ID}) {
				t.Errorf("released launches before process exit = %v, want only %q", got, target.ID)
			}
			proc.exit()
			return nil
		})
		superviseFor(t, h, clock, advance, 3)
		if got := hosted.releaseSessionIDs(); !slices.Equal(got, []string{target.ID}) {
			t.Fatalf("released launches = %v, want only %q", got, target.ID)
		}
		h.manager.ReportHostedToolsUnavailable(t.Context(), target.ID)
		if got := countTranscriptMarkers(t, h.manager, target.ID, transcript.MarkerToolsUnavailable); got != 0 {
			t.Fatalf("idle release emitted %d tool loss markers", got)
		}
	})

	// Idle detachment must retain the latest provider observation, not startup confirmation.
	t.Run("Should preserve revoked Fast and reduced effort through idle release", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		snapshot := target.runtimeBindingSnapshot()
		selection := snapshot.selection
		selection.Speed, selection.ReasoningEffort = speedpkg.SpeedFast, "max"
		caps := acp.Caps{
			SupportsLoadSession: true,
			ConfigOptions: []acp.SessionConfigOption{
				{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "max"},
				{
					ID:          "fast",
					Category:    "model_config",
					Kind:        acp.SessionConfigOptionKindBoolean,
					CurrentBool: new(true),
				},
			},
			SpeedResolution: &speedpkg.Resolution{Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionApplied},
		}
		snapshot.process.setCaps(caps)
		target.completeRuntimeTransition(snapshot.process, selection, RuntimeTransitionInitialBind, clock())
		revoked := acp.CloneCaps(caps)
		revoked.ConfigOptions[0].CurrentValueID = "high"
		revoked.ConfigOptions[1].CurrentBool = new(false)
		revoked.SpeedResolution.Status = speedpkg.ResolutionRejected
		revoked.SpeedResolution.Reason = speedpkg.ReasonProviderRejected
		snapshot.process.setCaps(revoked)
		superviseFor(t, h, clock, advance, 3)
		info := target.Info()
		effective := info.EffectiveRuntime()
		if info.RuntimeStatus != RuntimeStatusUnbound || target.processHandle() != nil ||
			!isProcessDone(snapshot.process) {
			t.Fatal("idle release did not detach and stop the provider process")
		}
		if info.Speed != speedpkg.SpeedFast || info.ReasoningEffort != "max" ||
			effective.Speed != speedpkg.SpeedNormal || effective.ReasoningEffort != "high" ||
			info.SpeedResolution == nil || info.SpeedResolution.Status != speedpkg.ResolutionRejected {
			t.Fatalf("idle release restored stale controls: intent=%#v effective=%#v resolution=%#v",
				info.RequestedRuntime(), effective, info.SpeedResolution)
		}
		meta := readMeta(t, target.MetaPath())
		if meta.Speed != speedpkg.SpeedFast || meta.SpeedResolution == nil ||
			meta.SpeedResolution.Requested != speedpkg.SpeedFast || meta.SpeedResolution.Status != speedpkg.ResolutionRejected ||
			meta.Liveness.SubprocessPID != 0 {
			t.Fatalf("persisted idle release = %#v / %#v", meta.SpeedResolution, meta.Liveness)
		}
	})
	t.Run("Should release the runtime without stopping the session", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		acpSessionID := target.Info().ACPSessionID
		superviseFor(t, h, clock, advance, 3)
		info := target.Info()
		if info.State != StateActive || info.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("released session state = %s, runtime = %s", info.State, info.RuntimeStatus)
		}
		if badge := BadgeForInfo(info); badge != BadgeIdle {
			t.Fatalf("released session badge = %q, want %q", badge, BadgeIdle)
		}
		if stops, _ := driverCounts(h); stops != 1 {
			t.Fatalf("driver stop calls = %d, want the released process stopped once", stops)
		}
		stored := readStoredEvents(t, target)
		for _, kind := range []string{eventspkg.SessionSupervisionWarning, eventspkg.SessionSupervisionStopped} {
			if countEventType(stored, kind) != 0 {
				t.Fatalf("idle release recorded %s", kind)
			}
		}
		meta := readMeta(t, target.MetaPath())
		if meta.State != string(StateActive) || meta.RuntimeStatus != store.SessionRuntimeUnbound ||
			derefString(meta.ACPSessionID) != acpSessionID {
			t.Fatalf("released meta = %s/%s/%q", meta.State, meta.RuntimeStatus, derefString(meta.ACPSessionID))
		}

		events, err := h.manager.Prompt(testutil.Context(t), target.ID, "next")
		if err != nil {
			t.Fatalf("Prompt() after release error = %v", err)
		}
		drainPromptEvents(t, events)
		_, starts := driverCounts(h)
		if last := starts[len(starts)-1]; last.ResumeSessionID != acpSessionID {
			t.Fatalf("rebind ResumeSessionID = %q, want session/load of %q", last.ResumeSessionID, acpSessionID)
		}
		if info := target.Info(); info.RuntimeStatus != RuntimeStatusReady || info.ACPSessionID != acpSessionID {
			t.Fatalf("rebound runtime = %s, ACP session = %q", info.RuntimeStatus, info.ACPSessionID)
		}
	})
	t.Run("Should replay after a timed out released-session load with a renewed hosted launch", func(t *testing.T) {
		for _, tc := range []struct {
			name            string
			loadTimeout     bool
			replayFails     bool
			wantRebindError bool
			worktreeID      string
		}{
			{name: "timed out load replays with a re-minted hosted launch", loadTimeout: true},
			{name: "failed load retains the worktree during replay", worktreeID: "wt-replay"},
			{name: "timed out load reports a typed error when replay startup fails",
				loadTimeout: true, replayFails: true, wantRebindError: true},
			{name: "non-timeout load failure re-mints the hosted launch before replay"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				hosted := newRecordingReplayLauncher()
				resolver := &fakeSessionWorktreeResolver{id: tc.worktreeID, root: t.TempDir()}
				h, target, clock, advance := idleReleaseHarness(t, func(_ *harness, start *CreateOpts) {
					start.Worktree = tc.worktreeID
				}, WithHostedMCPLauncher(hosted), WithWorktreeResolver(resolver))
				acpSessionID := target.Info().ACPSessionID
				superviseFor(t, h, clock, advance, 3)
				requestsBefore := len(hosted.launchRequests())
				hosted.mu.Lock()
				cancelsBefore := len(hosted.cancels)
				hosted.mu.Unlock()

				loadCause := errors.New("provider refused to load the stored session")
				if tc.loadTimeout {
					loadCause = acp.ErrLoadSessionTimeout
				}
				replayCause := errors.New("replay process start failed")
				h.driver.mu.Lock()
				h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
					if opts.ResumeSessionID != "" {
						return nil, fmt.Errorf("%w: %w", acp.ErrLoadSessionFailed, loadCause)
					}
					if tc.replayFails {
						return nil, replayCause
					}
					return newFakeProcess(
						opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("replay-%d", sequence),
					), nil
				}
				h.driver.mu.Unlock()

				events, promptErr := h.manager.Prompt(testutil.Context(t), target.ID, "after idle release")
				if tc.wantRebindError {
					if promptErr == nil {
						t.Fatal("Prompt() error = nil, want typed session rebind timeout")
					}
					rebindErr, ok := errors.AsType[*RebindTimeoutError](promptErr)
					if !ok || rebindErr == nil || !errors.Is(promptErr, acp.ErrLoadSessionTimeout) ||
						!errors.Is(promptErr, replayCause) {
						t.Fatalf("Prompt() error = %v, want timeout and replay causes", promptErr)
					}
				} else {
					if promptErr != nil {
						t.Fatalf("Prompt() error = %v", promptErr)
					}
					drainPromptEvents(t, events)
				}

				requests := hosted.launchRequests()
				if wantRequests := requestsBefore + 2; len(requests) != wantRequests {
					t.Fatalf("hosted launch request count = %d, want %d; requests = %+v",
						len(requests), wantRequests, requests)
				}
				want := HostedMCPLaunchRequest{
					EagerTools: true, SessionID: target.ID, ProfileID: store.DefaultProfileID,
					WorkspaceID: h.workspaceID, WorktreeID: tc.worktreeID, AgentName: "coder",
				}
				for index, request := range requests {
					if request != want {
						t.Fatalf("hosted launch %d = %+v, want %+v", index, request, want)
					}
				}
				hosted.mu.Lock()
				canceled := slices.Clone(hosted.cancels[cancelsBefore:])
				hosted.mu.Unlock()
				if tc.replayFails && (!slices.Equal(canceled, []string{target.ID}) ||
					target.Info().RuntimeStatus != RuntimeStatusUnbound) {
					t.Fatalf("failed replay left runtime %s with canceled launches %v",
						target.Info().RuntimeStatus, canceled)
				}

				h.driver.mu.Lock()
				starts := slices.Clone(h.driver.startCalls)
				h.driver.mu.Unlock()
				if len(starts) < 3 || starts[len(starts)-2].ResumeSessionID != acpSessionID ||
					starts[len(starts)-1].ResumeSessionID != "" {
					t.Fatalf("released runtime starts = %+v, want load of %q followed by transcript replay",
						starts, acpSessionID)
				}
				lastServers := starts[len(starts)-1].MCPServers
				if len(lastServers) != 1 ||
					!slices.Contains(lastServers[0].Args, toolmeta.HostedBindNonceFlag) ||
					!slices.Contains(lastServers[0].Args, fmt.Sprintf("nonce-%d", len(requests))) {
					t.Fatalf("replay MCP servers = %+v, want launch nonce for request %d",
						lastServers, len(requests))
				}
			})
		}
	})
	// Invariant: an early-stop mark is attention state, so releasing the idle runtime keeps it.
	t.Run("Should keep an early-stop mark through idle release", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		h.manager.attentionStore = newPresenceAttentionStore()
		h.manager.setEndedEarly(testutil.Context(t), target, "turn-ended-early")
		superviseFor(t, h, clock, advance, 3)
		info := target.Info()
		if info.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("released runtime = %s, want unbound", info.RuntimeStatus)
		}
		if info.EndedEarlyTurnID != "turn-ended-early" || BadgeForInfo(info) != BadgeNeedsAttention {
			t.Fatalf("released badge = %s ended_early_turn_id = %q, want needs-attention kept",
				BadgeForInfo(info), info.EndedEarlyTurnID)
		}
	})
	t.Run("Should let the driver finish a stop that outlasts the cleanup deadline", func(t *testing.T) {
		t.Parallel()
		h, target, clock, advance := idleReleaseHarness(t, nil)
		acpSessionID := target.Info().ACPSessionID
		// Like the ACP driver, the fake forces the exit when the caller's deadline cuts it short.
		const budget, cooperativeExit = 8 * time.Second, 6 * time.Second
		var granted atomic.Int64
		h.driver.mu.Lock()
		h.driver.stopBudget = budget
		h.driver.stopWithContextHook = func(ctx context.Context, proc *fakeProcess) error {
			deadline, bounded := ctx.Deadline()
			remaining := time.Until(deadline)
			granted.Store(int64(remaining))
			proc.exit()
			if !bounded || remaining < cooperativeExit {
				return context.DeadlineExceeded
			}
			return nil
		}
		h.driver.mu.Unlock()
		if err := superviseUntilReleaseError(h, clock, advance); err != nil {
			t.Fatalf("Supervise() error = %v, want the release to wait for the cooperative exit", err)
		}
		if got := time.Duration(granted.Load()); got < cooperativeExit || got > budget {
			t.Fatalf("release stop deadline = %s, want the advertised %s stop budget", got, budget)
		}
		if stops, _ := driverCounts(h); stops != 1 {
			t.Fatalf("driver stop calls = %d, want one bounded stop", stops)
		}
		if meta := readMeta(t, target.MetaPath()); meta.Liveness == nil || meta.Liveness.SubprocessPID != 0 {
			t.Fatalf("released liveness = %#v, want the verified exit recorded", meta.Liveness)
		}
		events, err := h.manager.Prompt(testutil.Context(t), target.ID, "next")
		if err != nil {
			t.Fatalf("Prompt() after the release error = %v", err)
		}
		drainPromptEvents(t, events)
		_, starts := driverCounts(h)
		if last := starts[len(starts)-1]; last.ResumeSessionID != acpSessionID {
			t.Fatalf("rebind ResumeSessionID = %q, want session/load of %q", last.ResumeSessionID, acpSessionID)
		}
	})
	t.Run("Should keep the released process identity durable until its exit is verified", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		pid := readMeta(t, target.MetaPath()).Liveness.SubprocessPID
		entered, unblock := make(chan struct{}), make(chan struct{})
		setStopHook(h, func(proc *fakeProcess) error {
			close(entered)
			<-unblock
			proc.exit()
			return nil
		})
		released := make(chan error, 1)
		go func() { released <- superviseUntilReleaseError(h, clock, advance) }()
		select {
		case <-entered:
		case <-testutil.Context(t).Done():
			t.Fatal("idle release did not stop the runtime")
		}
		meta := readMeta(t, target.MetaPath())
		if meta.RuntimeStatus != store.SessionRuntimeUnbound || meta.Liveness == nil ||
			meta.Liveness.SubprocessPID != pid || meta.Liveness.SubprocessStartedAt == nil {
			t.Fatalf(
				"in-progress release meta = %s/%#v, want the process identity kept",
				meta.RuntimeStatus,
				meta.Liveness,
			)
		}
		close(unblock)
		if err := <-released; err != nil {
			t.Fatalf("Supervise() error = %v", err)
		}
		meta = readMeta(t, target.MetaPath())
		if meta.Liveness == nil || meta.Liveness.SubprocessPID != 0 || meta.Liveness.SubprocessStartedAt != nil {
			t.Fatalf("completed release liveness = %#v, want no subprocess", meta.Liveness)
		}
	})
	t.Run("Should persist the rollback when the release cannot be recorded", func(t *testing.T) {
		catalog := newRecordingSessionCatalog()
		catalogErr := errors.New("catalog unavailable")
		var failed atomic.Bool
		catalog.updateHook = func(update store.SessionStateUpdate) error {
			if update.RuntimeSet && update.RuntimeStatus == store.SessionRuntimeUnbound &&
				failed.CompareAndSwap(false, true) {
				return catalogErr
			}
			return nil
		}
		h, target, clock, advance := idleReleaseHarness(t, nil, WithSessionCatalog(catalog))
		if err := superviseUntilReleaseError(h, clock, advance); !errors.Is(err, catalogErr) {
			t.Fatalf("Supervise() error = %v, want the catalog failure", err)
		}
		if info := target.Info(); info.State != StateActive || info.RuntimeStatus != RuntimeStatusReady {
			t.Fatalf("rolled back session = %s/%s, want the runtime kept", info.State, info.RuntimeStatus)
		}
		if meta := readMeta(t, target.MetaPath()); meta.RuntimeStatus != store.SessionRuntimeReady {
			t.Fatalf("rolled back meta runtime = %s, want the rollback persisted", meta.RuntimeStatus)
		}
		if stops, _ := driverCounts(h); stops != 0 {
			t.Fatalf("driver stop calls = %d, want the kept runtime untouched", stops)
		}
		proc := target.processHandle()
		events, err := h.manager.Prompt(t.Context(), target.ID, "next")
		if err != nil {
			t.Fatalf("Prompt() after release rollback: %v", err)
		}
		drainPromptEvents(t, events)
		if proc == nil || target.processHandle() != proc {
			t.Fatal("prompt did not use the retained runtime")
		}
	})
	t.Run("Should reload a runtime that exits during a failed detach write", func(t *testing.T) {
		catalog := newRecordingSessionCatalog()
		h, target, clock, advance := idleReleaseHarness(t, nil, WithSessionCatalog(catalog))
		proc := h.driver.lastProcess()
		acpSessionID := target.Info().ACPSessionID
		var failed atomic.Bool
		catalog.mu.Lock()
		catalog.updateHook = func(update store.SessionStateUpdate) error {
			if update.RuntimeSet && update.RuntimeStatus == store.SessionRuntimeUnbound &&
				failed.CompareAndSwap(false, true) {
				proc.exit()
				return context.DeadlineExceeded
			}
			return nil
		}
		catalog.mu.Unlock()
		if err := superviseUntilReleaseError(h, clock, advance); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Supervise() error = %v, want the detach write timeout", err)
		}
		if info := target.Info(); info.State != StateActive || info.RuntimeStatus != RuntimeStatusUnbound ||
			target.processHandle() != nil {
			t.Fatalf("session after the process exit = %s/%s, want active and unbound", info.State, info.RuntimeStatus)
		}
		events, err := h.manager.Prompt(t.Context(), target.ID, "next")
		if err != nil {
			t.Fatalf("Prompt() after the process exited: %v", err)
		}
		drainPromptEvents(t, events)
		_, starts := driverCounts(h)
		if len(starts) != 2 || starts[1].ResumeSessionID != acpSessionID {
			t.Fatalf("runtime starts = %+v, want one new runtime using %q", starts, acpSessionID)
		}
	})
	t.Run("Should retry a catalog timeout after the idle process exits", func(t *testing.T) {
		catalog := newRecordingSessionCatalog()
		var completionWrites atomic.Int32
		catalog.updateHook = func(update store.SessionStateUpdate) error {
			if update.RuntimeSet && update.RuntimeStatus == store.SessionRuntimeUnbound &&
				update.Liveness != nil && update.Liveness.SubprocessPID == 0 && completionWrites.Add(1) == 1 {
				return context.DeadlineExceeded
			}
			return nil
		}
		h, target, clock, advance := idleReleaseHarness(t, nil, WithSessionCatalog(catalog))
		superviseFor(t, h, clock, advance, 3)
		if writes := completionWrites.Load(); writes != 2 {
			t.Fatalf("release completion writes = %d, want the timed out write and its retry", writes)
		}
		rows, err := catalog.ListSessions(t.Context(), store.SessionListQuery{ID: target.ID})
		if err != nil || len(rows) != 1 || rows[0].Liveness == nil || rows[0].Liveness.SubprocessPID != 0 {
			t.Fatalf("released catalog row = %#v, %v, want the cleared process identity", rows, err)
		}
		if stops, _ := driverCounts(h); stops != 1 {
			t.Fatalf("driver stop calls = %d, want one stop", stops)
		}
	})
	t.Run("Should block the rebind until a failed release stop verifies the old process exit", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		acpSessionID := target.Info().ACPSessionID
		stopErr := errors.New("stop refused")
		setStopHook(h, refusedStops(2, stopErr))
		if err := superviseUntilReleaseError(h, clock, advance); !errors.Is(err, stopErr) {
			t.Fatalf("Supervise() error = %v, want the refused stop", err)
		}
		if meta := readMeta(t, target.MetaPath()); meta.Liveness == nil || meta.Liveness.SubprocessPID == 0 {
			t.Fatalf("failed release liveness = %#v, want the unverified process identity kept", meta.Liveness)
		}
		release := target.runtimeBindingSnapshot().runtimeRelease
		if release == nil || release.unverifiedProcess() == nil {
			t.Fatal("the failed release lost ownership of its process")
		}
		_, before := driverCounts(h)
		if _, err := h.manager.Prompt(testutil.Context(t), target.ID, "too early"); !errors.Is(err, stopErr) {
			t.Fatalf("Prompt() while the released process runs error = %v, want the refused stop", err)
		}
		if _, starts := driverCounts(h); len(starts) != len(before) {
			t.Fatalf("start calls = %d, want no rebind while the released process may run", len(starts))
		}
		events, err := h.manager.Prompt(testutil.Context(t), target.ID, "next")
		if err != nil {
			t.Fatalf("Prompt() after the released process exit error = %v", err)
		}
		drainPromptEvents(t, events)
		if release.process != nil {
			t.Fatal("the verified retry retained the stopped process")
		}
		_, starts := driverCounts(h)
		if last := starts[len(starts)-1]; last.ResumeSessionID != acpSessionID {
			t.Fatalf("rebind ResumeSessionID = %q, want session/load of %q", last.ResumeSessionID, acpSessionID)
		}
	})
	// Invariant: Stop admission stays responsive while its worker joins an owned idle release.
	t.Run("Should admit Stop before an in-flight idle runtime release finishes", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		released := h.driver.lastProcess()
		entered, release := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		setStopHook(h, func(proc *fakeProcess) error {
			close(entered)
			<-release
			proc.exit()
			return nil
		})
		releaseDone := make(chan struct{})
		var releaseErr error
		go func() {
			defer close(releaseDone)
			releaseErr = superviseUntilReleaseError(h, clock, advance)
		}()
		defer func() { unblock(); <-releaseDone }()
		<-entered
		ctx, cancel := context.WithTimeout(testutil.Context(t), time.Second)
		defer cancel()
		requested, requestDone := make(chan error, 1), make(chan struct{})
		go func() {
			defer close(requestDone)
			requested <- h.manager.RequestStop(ctx, target.ID, CauseUserRequested)
		}()
		defer func() { unblock(); <-requestDone }()
		select {
		case err := <-requested:
			if err != nil {
				t.Fatalf("RequestStop() admission = %v", err)
			}
		case <-ctx.Done():
			t.Fatal("RequestStop blocked on idle runtime release")
		}
		cancel()
		if outcome, err := h.manager.AwaitStopped(
			ctx,
			target.ID,
		); !errors.Is(err, context.Canceled) ||
			outcome.Verified {
			t.Fatalf("canceled stop waiter = %+v, %v", outcome, err)
		}
		if isProcessDone(released.handle) || target.Info().State == StateStopped {
			t.Fatal("Stop released its owner before idle termination finished")
		}
		unblock()
		<-releaseDone
		if releaseErr != nil {
			t.Fatal(releaseErr)
		}
		if outcome, err := h.manager.AwaitStopped(testutil.Context(t), target.ID); err != nil ||
			!outcome.Verified || !isProcessDone(released.handle) {
			t.Fatalf("settled idle release Stop = %+v, %v", outcome, err)
		}
	})
	t.Run("Should stop the released process before a session stop verifies exit", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		released := h.driver.lastProcess()
		stopErr := errors.New("stop refused")
		setStopHook(h, refusedStops(1, stopErr))
		if err := superviseUntilReleaseError(h, clock, advance); !errors.Is(err, stopErr) {
			t.Fatalf("Supervise() error = %v, want the refused stop", err)
		}
		if err := h.manager.Stop(testutil.Context(t), target.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		if !isProcessDone(released.handle) {
			t.Fatal("session stop finished while the released process still ran")
		}
		if meta := readMeta(t, target.MetaPath()); meta.StopActor != stopActorHuman {
			t.Fatalf("operator stop of released runtime recorded actor %q", meta.StopActor)
		}
	})
	for _, tt := range []struct {
		name  string
		load  bool
		other WorkSignal
		held  bool
	}{
		{name: "Should release a reloadable runtime waiting on a monitor", load: true},
		{name: "Should retain a monitor runtime without session load", held: true},
		{
			name: "Should retain a runtime with a monitor and task lease", load: true,
			other: WorkSignal{Kind: WorkSignalTaskLease}, held: true,
		},
		{
			name: "Should retain a runtime with a monitor and scheduled wait", load: true,
			other: WorkSignal{Kind: WorkSignalScheduledWait}, held: true,
		},
		{
			name: "Should release a runtime with a monitor and held input", load: true,
			other: WorkSignal{Kind: WorkSignalHeldInput},
		},
		{
			name: "Should release a runtime while a daemon terminal runs", load: true,
			other: WorkSignal{Kind: WorkSignalToolRunning, Ref: "tool-1", OutsideRuntime: true},
		},
		{
			name: "Should retain a runtime while a provider process runs", load: true,
			other: WorkSignal{Kind: WorkSignalToolRunning, Ref: "tool-1"}, held: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h, target, clock, advance := idleReleaseHarness(t, nil)
			acpSessionID := target.Info().ACPSessionID
			target.mu.Lock()
			target.ACPCaps.SupportsLoadSession = tt.load
			target.mu.Unlock()
			h.manager.SetWorkSignalSources(WorkSignalSource{
				Kind: WorkSignalActiveMonitor,
				Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
					signals := []WorkSignal{
						{
							Kind:       WorkSignalActiveMonitor,
							Ref:        "monitor-1",
							Since:      clock(),
							ValidUntil: clock().Add(time.Hour),
						},
					}

					return signals, nil
				}),
			})
			if tt.other.Kind != "" {
				h.manager.SetWorkSignalSources(WorkSignalSource{
					Kind: tt.other.Kind,
					Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
						signal := tt.other
						signal.Since, signal.ValidUntil = clock(), clock().Add(time.Hour)
						return []WorkSignal{signal}, nil
					}),
				})
			}
			superviseFor(t, h, clock, advance, 3)
			if tt.other.Kind != "" &&
				!slices.ContainsFunc(target.Info().Supervision.WorkSignals, func(s WorkSignal) bool {
					return s.Kind == tt.other.Kind && s.Ref == tt.other.Ref
				}) {
				t.Fatalf("signal %q left the session view: %+v", tt.other.Kind, target.Info().Supervision)
			}
			if tt.held {
				if info := target.Info(); info.RuntimeStatus != RuntimeStatusReady {
					t.Fatalf("blocked runtime = %s", info.RuntimeStatus)
				}
				return
			}
			if info := target.Info(); info.State != StateActive || info.RuntimeStatus != RuntimeStatusUnbound {
				t.Fatalf("monitor wait runtime = %s/%s", info.State, info.RuntimeStatus)
			}
			if stops, _ := driverCounts(h); stops != 1 {
				t.Fatalf("stop calls = %d, want 1", stops)
			}
			events, err := h.manager.Prompt(t.Context(), target.ID, "monitor completed")
			if err != nil {
				t.Fatal(err)
			}
			drainPromptEvents(t, events)
			_, starts := driverCounts(h)
			if last := starts[len(starts)-1]; last.ResumeSessionID != acpSessionID {
				t.Fatalf("resumed session = %q, want %q", last.ResumeSessionID, acpSessionID)
			}
		})
	}
	t.Run("Should keep the runtime when the agent cannot reload its session", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		target.mu.Lock()
		target.ACPCaps.SupportsLoadSession = false
		target.mu.Unlock()
		superviseFor(t, h, clock, advance, 3)
		if info := target.Info(); info.RuntimeStatus != RuntimeStatusReady {
			t.Fatalf("runtime = %s, want the unloadable runtime kept", info.RuntimeStatus)
		}
		if stops, _ := driverCounts(h); stops != 0 {
			t.Fatalf("driver stop calls = %d, want none", stops)
		}
	})
	t.Run("Should keep the runtime while work or an operator interaction is pending", func(t *testing.T) {
		h, target, clock, advance := idleReleaseHarness(t, nil)
		target.mu.Lock()
		target.PendingInteractions = []store.PendingInteraction{{InteractionID: "clarify-1"}}
		target.mu.Unlock()
		superviseFor(t, h, clock, advance, 3)
		if info := target.Info(); info.RuntimeStatus != RuntimeStatusReady {
			t.Fatalf("runtime = %s, want the runtime kept for a pending interaction", info.RuntimeStatus)
		}
		target.mu.Lock()
		target.PendingInteractions = nil
		target.mu.Unlock()
		h.manager.SetWorkSignalSources(WorkSignalSource{
			Kind: WorkSignalTaskLease,
			Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
				lease := WorkSignal{Kind: WorkSignalTaskLease, Since: clock(), ValidUntil: clock().Add(time.Hour)}
				return []WorkSignal{lease}, nil
			}),
		})
		superviseFor(t, h, clock, advance, 3)
		if info := target.Info(); info.RuntimeStatus != RuntimeStatusReady {
			t.Fatalf("runtime = %s, want the runtime kept while a task lease is held", info.RuntimeStatus)
		}
	})
	t.Run("Should replay the transcript when the released session cannot be reloaded", func(t *testing.T) {
		loadFails := func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID != "" {
				return nil, fmt.Errorf("%w: session %s is gone", acp.ErrLoadSessionFailed, opts.ResumeSessionID)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-%d", sequence)), nil
		}
		h, target, clock, advance := idleReleaseHarness(t, func(h *harness, _ *CreateOpts) {
			h.driver.startHook = loadFails
		})
		acpSessionID := target.Info().ACPSessionID
		superviseFor(t, h, clock, advance, 3)
		if info := target.Info(); info.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("runtime = %s, want released", info.RuntimeStatus)
		}
		events, err := h.manager.Prompt(testutil.Context(t), target.ID, "next")
		if err != nil {
			t.Fatalf("Prompt() after a failed reload error = %v", err)
		}
		drainPromptEvents(t, events)
		_, starts := driverCounts(h)
		if len(starts) < 3 || starts[len(starts)-2].ResumeSessionID != acpSessionID ||
			starts[len(starts)-1].ResumeSessionID != "" {
			t.Fatalf("start calls = %d, want a failed load of %q then a fresh session", len(starts), acpSessionID)
		}
		info := target.Info()
		if info.State != StateActive || info.RuntimeStatus != RuntimeStatusReady || info.ACPSessionID == acpSessionID {
			t.Fatalf("fallback runtime = %s/%s, ACP session = %q", info.State, info.RuntimeStatus, info.ACPSessionID)
		}
	})
}

func TestSupervisionHeldPermission(t *testing.T) {
	t.Parallel()
	t.Run("Should keep an unattended permission active and remove its signal after resolution", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = time.Second, time.Second
		h := newHarness(t, WithNow(func() time.Time { return now }), WithSessionSupervision(cfg))
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		installAbsentWorkSources(h.manager)
		h.manager.SetWorkSignalSources(
			WorkSignalSource{Kind: WorkSignalHeldPermission, Source: SignalSourceFunc(h.manager.heldPermissionSignals)},
		)
		markTurnInFlight(target)
		target.mu.Lock()
		target.PendingInteractions = []store.PendingInteraction{
			{
				InteractionID: "held",
				Kind:          store.PendingInteractionKindPermission,
				Status:        store.PendingInteractionStatusPending,
				CreatedAt:     now,
			},
		}
		target.mu.Unlock()
		now = now.Add(11 * time.Hour)
		if err := h.manager.Supervise(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		info := target.Info()
		if info.State != StateActive || info.Supervision.QuietWarning != nil ||
			!slices.ContainsFunc(
				info.Supervision.WorkSignals,
				func(signal WorkSignal) bool { return signal.Kind == WorkSignalHeldPermission && signal.Ref == "held" },
			) {
			t.Fatalf("held supervision = %#v", info.Supervision)
		}
		target.mu.Lock()
		target.PendingInteractions = nil
		target.mu.Unlock()
		if err := h.manager.Supervise(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(
			target.Info().Supervision.WorkSignals,
			func(signal WorkSignal) bool { return signal.Kind == WorkSignalHeldPermission },
		) {
			t.Fatal("resolved permission retained a work signal")
		}
	})
}

func TestIdleReleaseRollbackCommands(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	target := createSession(t, h)
	proc := target.processHandle()
	latest := []store.SessionAdvertisedCommand{{Name: "compact"}}
	proc.commandsSnapshotFn = func() ([]store.SessionAdvertisedCommand, bool) { return latest, true }
	target.replaceAdvertisedCommands(latest, h.manager.now())
	release := newRuntimeRelease(target.Info().ACPSessionID, proc)
	target.mu.Lock()
	target.process = nil
	target.runtimeRelease = release
	target.mu.Unlock()
	latest = []store.SessionAdvertisedCommand{{Name: "compress"}}
	if !target.reattachIdleRuntime(release) {
		t.Fatal("rollback did not reattach")
	}
	if err := h.manager.persistSessionMetadataOnly(target); err != nil {
		t.Fatal(err)
	}
	persisted := readMeta(t, target.MetaPath())
	got := persisted.AdvertisedCommandsValue()
	if len(got) != 1 || got[0].Name != "compress" {
		t.Fatalf("rollback commands = %#v", got)
	}
	if commands := target.Info().AdvertisedCommands; len(commands) != 1 || commands[0].Name != "compress" {
		t.Fatalf("rollback memory = %#v", commands)
	}
}
