package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/redact"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// Invariant: a failure retained on an interrupted session blocks restart continuation only when it
// records a genuine agent failure. A start-infrastructure failure continues, and the successful
// resume clears it from persisted metadata.
// Owner: session manager; restart qualification. The ACP boundary is fake; checkpoints and admissions use SQLite.
func TestRestartContinuationRetainedFailure(t *testing.T) {
	for _, tc := range []struct {
		name       string
		failure    store.SessionFailure
		wantResume bool
	}{
		{
			name:       "Should continue past a hosted MCP bind deadline",
			failure:    store.SessionFailure{Kind: store.FailureTimeout, Summary: "hosted MCP bind deadline exceeded"},
			wantResume: true,
		},
		{
			name:       "Should continue past a start canceled by daemon shutdown",
			failure:    store.SessionFailure{Kind: store.FailureCanceled, Summary: "session start canceled"},
			wantResume: true,
		},
		{
			name: "Should continue past an adapter prepare failure",
			failure: store.SessionFailure{
				Kind: store.FailureStartup, ReasonCode: store.FailureReasonNPXPrepare, Summary: "adapter prepare failed",
			},
			wantResume: true,
		},
		{
			name: "Should continue past an initialize timeout",
			failure: store.SessionFailure{
				Kind: store.FailureHandshake, ReasonCode: store.FailureReasonNPXInitialize, Summary: "initialize timed out",
			},
			wantResume: true,
		},
		{
			name:       "Should continue past a provider transport loss during start",
			failure:    store.SessionFailure{Kind: store.FailureTransport, Summary: "provider closed the pipe"},
			wantResume: true,
		},
		{
			name:    "Should require operator input after an agent crash",
			failure: store.SessionFailure{Kind: store.FailureProcess, Summary: "agent exited"},
		},
		{
			name:    "Should require operator input after a prompt failure",
			failure: store.SessionFailure{Kind: store.FailurePrompt, Summary: "prompt failed"},
		},
		{
			name: "Should require operator input after an incomplete prompt stream",
			failure: store.SessionFailure{
				Kind:       store.FailureTransport,
				ReasonCode: store.FailureReasonPromptStreamIncomplete,
				Summary:    "prompt stream ended early",
			},
		},
		{
			name:    "Should require operator input after a provider authentication failure",
			failure: store.SessionFailure{Kind: store.FailureProviderAuth, Summary: "login required"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			admissions := openManagerInputQueueStore(t)
			h := newHarness(
				t,
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
				WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace),
				WithSessionPromptAdmissionStore(admissions),
				WithSessionInputQueueStore(admissions),
			)
			registerManagerInputQueueWorkspace(t, admissions, h)
			target, err := h.manager.Create(t.Context(), new(CreateOpts{
				AgentName: "coder", Name: "session", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			registerManagerInputQueueSession(t, admissions, h, target)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			h.driver.promptHook = restartPromptUntilProcessExit(t)
			stream, err := h.manager.PromptWithOpts(t.Context(), target.ID, PromptOpts{Message: "finish the work"})
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.PrepareDaemonShutdown(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(t.Context(), target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			infos, err := h.manager.ListAll(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.CaptureRestartInterruptions(t.Context(), infos); err != nil {
				t.Fatal(err)
			}
			// A start attempt between the interruption and this recovery left its failure behind.
			meta := readMeta(t, target.MetaPath())
			meta.Failure = new(tc.failure)
			if err := store.WriteSessionMeta(target.MetaPath(), &meta); err != nil {
				t.Fatal(err)
			}

			simulateDaemonRestart(h.manager)
			resumed, err := h.manager.ResumeInterruptedSession(t.Context(), target.ID)
			if resumed != tc.wantResume {
				t.Fatalf("resumed = %t, want %t; error %v", resumed, tc.wantResume, err)
			}
			after := readMeta(t, target.MetaPath())
			if tc.wantResume {
				if err != nil {
					t.Fatal(err)
				}
				if after.Failure != nil {
					t.Fatalf("meta failure after resume = %+v, want cleared", after.Failure)
				}
				return
			}
			if !errors.Is(err, ErrRestartContinuationSkipped) || !strings.Contains(err.Error(), "agent_failure") {
				t.Fatalf("continuation error = %v, want agent_failure skip", err)
			}
			if after.Failure == nil || after.Failure.Kind != tc.failure.Kind {
				t.Fatalf("meta failure after skip = %+v, want kind %q", after.Failure, tc.failure.Kind)
			}
		})
	}
}

// Invariant: maintenance commands and blocking decisions prevent restart continuation.
// An optional question leaves the independent turn eligible to resume.
// Owner: session manager; restart capture and qualification. The ACP boundary is fake; checkpoints and
// admissions use SQLite.
func TestRestartContinuationBoundaryDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, reason, state, checkpointReason string
		stopped                               bool
	}{
		{name: "Should repair a delegated turn without dispatch", state: store.InterruptionHeld},
		{name: "Should report a child after a crash loop", state: store.InterruptionNeedsYou, reason: restartCrashLoopReason},
		{name: "Should report an operator pause after capture", state: store.InterruptionNeedsYou, reason: store.RestartOperatorStop},
		{name: "Should ignore a session stopped by a person", stopped: true},
		{name: "Should ignore a checkpoint marked as a user stop", checkpointReason: restartUserStopReason},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			h := newDeriveHarness(t)
			child := interruptedChildBeforeProjection(t, h, tc.checkpointReason, tc.stopped)
			if row, err := h.db.SessionInterruption(ctx, child.ID, ""); err != nil || row != nil {
				t.Fatalf("interruption before boot = %+v, %v", row, err)
			}
			h.restartManager(t)
			const restart = "rst-child"
			var cutoff time.Time
			if tc.reason == store.RestartOperatorStop {
				cutoff = h.manager.now()
			}
			h.manager.SetRestartPolicy(h.manager.now(), cutoff, tc.reason == restartCrashLoopReason)
			h.manager.SetRestartLedger(restart, time.Time{})
			if err := h.db.OpenRestart(ctx, store.DaemonRestart{ID: restart, Kind: "crash"}); err != nil {
				t.Fatal(err)
			}
			if err := h.db.AttachRestartInterruptions(ctx, restart, tc.reason); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := h.manager.captureStoppedSession(ctx, child.ID); err != nil {
					t.Fatal(err)
				}
			}
			if _, held := h.manager.restartInputsHeld.Load(child.ID); held {
				t.Fatal("ordinary recovery reserved the child input")
			}
			row, err := h.db.SessionInterruption(ctx, child.ID, "")
			if tc.state == "" {
				if err != nil || row != nil {
					t.Fatalf("stopped session interruption = %+v, %v", row, err)
				}
				return
			}
			if err != nil || row == nil || row.ID != interruptionID(child.ID, "turn-child-before-crash") ||
				row.State != tc.state || row.Reason != tc.reason || row.RestartID != restart {
				t.Fatalf("child interruption = %+v, %v", row, err)
			}
			counts, err := h.db.RestartCounts(ctx, restart)
			if err != nil || counts.Pending+counts.NeedsYou != 1 || (counts.NeedsYou == 1) != (tc.reason != "") {
				t.Fatalf("child report = %+v, %v", counts, err)
			}
			if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
				t.Fatal(err)
			}
			if _, live := h.manager.Get(child.ID); live || len(managerPromptCalls(h.harness)) != 0 {
				t.Fatal("ordinary recovery resumed the child")
			}
		})
	}
	// A missing checkpoint must not turn a shutdown cancellation into a completed turn.
	for _, tc := range []struct {
		name, reason            string
		cancel, pending, repeat bool
	}{
		{"Should recover a canceled shutdown turn", string(acp.PromptStopReasonCancelled), false, true, false},
		{"Should recover a shutdown terminal", "shutdown", false, true, false},
		{"Should preserve the operator cancellation marker", string(acp.PromptStopReasonCancelled), true, false, false},
		{"Should preserve a completed turn", "end_turn", false, false, false},
		{"Should preserve a repeat guard stop", string(acp.PromptStopReasonCancelled), false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			h := newHarness(t)
			target := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			const turn = "turn-missed-capture"
			if err := h.manager.recordRestartBoundary(target, promptRequest{turnID: turn}); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.recordEvent(ctx, target, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, TurnID: turn, Text: "unfinished work", Timestamp: h.manager.now(),
			}); err != nil {
				t.Fatal(err)
			}
			if tc.cancel {
				h.manager.emitPromptCancelMarker(ctx, target, turn)
			}
			if tc.repeat {
				h.manager.emitTranscriptMarker(ctx, target, turn, transcript.MarkerPromptInterrupted, repeatDetail,
					map[string]any{transcriptMarkerEvidenceSourceKey: repeatStoppedSource})
			}
			if err := h.manager.recordEvent(ctx, target, acp.AgentEvent{
				Type: acp.EventTypeDone, TurnID: turn, StopReason: tc.reason, Timestamp: h.manager.now(),
			}); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.CaptureRestartInterruptions(
				ctx,
				[]*Info{{ID: target.ID, StopReason: store.StopShutdown}},
			); err != nil {
				t.Fatal(err)
			}
			pending, err := h.manager.HasPendingRestart(ctx, target.ID)
			if err != nil || pending != tc.pending {
				t.Fatalf("pending = %t, %v, want %t", pending, err, tc.pending)
			}
		})
	}
	t.Run("Should report a superseded turn and notify the next provider prompt once", func(t *testing.T) {
		ctx := t.Context()
		h := newHarness(t)
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		meta := target.Meta()
		checkpoint := restartCheckpointFromMeta(&meta, "turn-interrupted")
		if err := h.manager.appendRestartEvent(
			ctx,
			&meta,
			restartInterruptedEvent,
			checkpoint,
			"Interrupted.",
		); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"newer work", "next work", "later work"} {
			stream, err := h.manager.Prompt(ctx, target.ID, text)
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			if text == "newer work" {
				if pending, err := h.manager.HasPendingRestart(ctx, target.ID); err != nil || pending {
					t.Fatalf("pending = %t, %v", pending, err)
				}
				rows, err := h.manager.Events(ctx, target.ID, store.EventQuery{Type: restartSkippedEvent, Limit: 2})
				if err != nil || len(rows) != 1 {
					t.Fatalf("skip events = %d, %v", len(rows), err)
				}
				skipped, err := decodeRestartCheckpoint(rows[0])
				if err != nil || skipped.Reason != "superseded" {
					t.Fatalf("reason = %q, %v", skipped.Reason, err)
				}
				unrelated := restartCheckpointFromMeta(&meta, "turn-other")
				unrelated.Reason = restartDisabledReason
				if err := h.manager.appendRestartEvent(
					ctx,
					&meta,
					restartSkippedEvent,
					unrelated,
					"Disabled.",
				); err != nil {
					t.Fatal(err)
				}
			}
		}
		saved := readMeta(t, target.MetaPath())
		if saved.RestartBoundary == nil || saved.RestartBoundary.NoticeDeliveredFor != checkpoint.TurnID {
			t.Fatalf("missing durable notice acknowledgement: %+v", saved.RestartBoundary)
		}
		calls := managerPromptCalls(h)
		const notice = "A newer turn started before recovery"
		if len(calls) != 3 || strings.Contains(calls[0].Message, notice) ||
			!strings.Contains(calls[1].Message, notice) ||
			strings.Contains(calls[2].Message, notice) {
			t.Fatalf("unexpected interruption notice delivery: %+v", calls)
		}
	})
	t.Run("Should record the monitor refusal once without starting a turn", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target, err := h.manager.Create(
			t.Context(),
			&CreateOpts{AgentName: "coder", Name: "session", Workspace: h.workspaceID},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		for range 2 {
			if err := h.manager.ReportMonitorInterruption(
				t.Context(),
				target.ID,
				"mon-test",
				"owner_disabled",
			); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := h.manager.Events(t.Context(), target.ID, store.EventQuery{Type: restartSkippedEvent, Limit: 2})
		if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Content, "owner_disabled") {
			t.Fatalf("notices=%v error=%v", rows, err)
		}
	})

	for _, tc := range []struct {
		name       string
		delivery   string
		mode       string
		permission bool
		skipReason string
		wantResume bool
		age        time.Duration
		maxAge     time.Duration
		pause      bool
	}{
		{
			name: "Should apply the manager interruption limit", age: time.Hour, maxAge: time.Hour,
			delivery: store.SessionInputDeliveryAfterTurn, skipReason: "interruption_expired",
		}, {
			name: "Should skip work interrupted exactly one day before boot", age: 24 * time.Hour,
			delivery: store.SessionInputDeliveryAfterTurn, skipReason: "interruption_expired",
		}, {
			name: "Should leave a paused checkpoint open for a later boot", age: 24*time.Hour - time.Second,
			delivery: store.SessionInputDeliveryAfterTurn, pause: true, wantResume: true,
		}, {
			name:       "Should continue a turn whose boundary carries the after_turn queue ordering",
			delivery:   store.SessionInputDeliveryAfterTurn,
			wantResume: true,
		},
		{
			name:       "Should skip a maintenance turn as a maintenance command",
			delivery:   string(PromptDeliveryMaintenance),
			skipReason: "maintenance_command",
		},
		{
			name:       "Should continue after the restart cancels a permission request (UT-032)",
			delivery:   store.SessionInputDeliveryAfterTurn,
			permission: true,
			wantResume: true,
		},
		{
			name:       "Should continue independent work with a nonblocking question",
			delivery:   store.SessionInputDeliveryAfterTurn,
			mode:       toolspkg.ClarifyModeNonblocking,
			wantResume: true,
		},
		{
			name:       "Should skip the interrupted turn with a blocking question",
			delivery:   store.SessionInputDeliveryAfterTurn,
			mode:       toolspkg.ClarifyModeBlocking,
			skipReason: "pending_interaction",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			admissions := openManagerInputQueueStore(t)
			h := newHarness(
				t,
				WithRestartMaxAge(tc.maxAge),
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
				WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace),
				WithSessionPromptAdmissionStore(admissions),
				WithSessionCatalog(admissions),
				WithSessionInputQueueStore(admissions),
			)
			registerManagerInputQueueWorkspace(t, admissions, h)
			target, err := h.manager.Create(t.Context(), new(CreateOpts{
				AgentName: "coder", Name: "session", Workspace: h.workspaceID,
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			promptUntilExit := restartPromptUntilProcessExit(t)
			h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				// The boundary is recorded before the provider prompt; stamp the delivery a
				// persisted checkpoint from an earlier dispatch may carry.
				target.mu.Lock()
				defer target.mu.Unlock()
				if target.restartBoundary == nil {
					return nil, errors.New("restart boundary not recorded before the provider prompt")
				}
				target.restartBoundary.Delivery = tc.delivery
				return promptUntilExit(proc, req)
			}
			stream, err := h.manager.PromptWithOpts(t.Context(), target.ID, PromptOpts{Message: "finish the work"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.permission {
				if _, err := h.manager.createPendingInteraction(t.Context(), store.PendingInteractionCreate{
					SessionID: target.ID, TurnID: target.CurrentTurnID(), InteractionID: "restart-permission",
					Kind: store.PendingInteractionKindPermission, ProviderRequestID: "lost-provider-request",
				}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.mode != "" {
				now := h.manager.now()
				err := h.manager.PublishClarifyEvent(t.Context(), toolspkg.ClarifyEvent{
					Status: toolspkg.ClarifyStatusPending, At: now,
					Request: toolspkg.ClarifyPending{
						RequestID: "restart-question", SessionID: target.ID,
						WorkspaceID: h.workspaceID, AgentName: target.Info().AgentName,
						Mode: tc.mode, Question: "Which release?", AskedAt: now,
					},
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.PrepareDaemonShutdown(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(t.Context(), target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			infos, err := h.manager.ListAll(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.CaptureRestartInterruptions(t.Context(), infos); err != nil {
				t.Fatal(err)
			}

			if _, err := h.manager.ExpireRestartInteractions(t.Context(), target.ID); err != nil {
				t.Fatal(err)
			}
			simulateDaemonRestart(h.manager)
			if tc.age > 0 {
				rows, err := h.manager.Events(
					t.Context(),
					target.ID,
					store.EventQuery{Type: restartInterruptedEvent, Limit: 1},
				)
				if err != nil || len(rows) != 1 {
					t.Fatalf("interruption = %+v, %v", rows, err)
				}
				at := rows[0].Timestamp.Add(tc.age)
				if tc.pause {
					h.manager.SetRestartPolicy(at, time.Time{}, true)
					if err := h.manager.ResumeInterruptedSessions(
						t.Context(),
						*NewCheckpointResumeFilter(),
					); err != nil {
						t.Fatal(err)
					}
					pending, err := h.manager.HasPendingRestart(t.Context(), target.ID)
					_, held := h.manager.restartInputsHeld.Load(target.ID)
					if err != nil || !pending || held {
						t.Fatalf("pending=%t held=%t err=%v", pending, held, err)
					}
				}
				h.manager.SetRestartPolicy(at, time.Time{}, false)
			}
			resumed, err := h.manager.ResumeInterruptedSession(t.Context(), target.ID)
			if tc.mode == toolspkg.ClarifyModeBlocking {
				row, readErr := admissions.SessionInterruption(t.Context(), target.ID, "")
				if readErr != nil || row == nil || row.State != store.InterruptionAsking ||
					row.QuestionID == "" || row.Reason != tc.skipReason {
					t.Fatalf("waiting for answer = %+v, resumed %t, %v, %v", row, resumed, err, readErr)
				}
			}
			if resumed != tc.wantResume {
				t.Fatalf("resumed = %t, want %t; error %v", resumed, tc.wantResume, err)
			}
			if tc.wantResume {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, ErrRestartContinuationSkipped) || !strings.Contains(err.Error(), tc.skipReason) {
				t.Fatalf("continuation error = %v, want %s skip", err, tc.skipReason)
			}
		})
	}
}

// Invariant: resuming a crashed session keeps its crash stop classification for display but clears
// the retained failure once a runtime is bound, in memory and in persisted metadata.
// Owner: session manager; resume activation.
func TestResumeClearsRetainedCrashFailure(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the crash stop reason and drop the failure after a successful resume", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		meta := readMeta(t, session.MetaPath())
		meta.State = string(StateActive)
		meta.StopReason = nil
		meta.StopDetail = ""
		if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		prepareExitedResumeRecovery(t, h, session)

		resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })

		info := resumed.Info()
		if info.StopReason != store.StopAgentCrashed || info.Failure != nil {
			t.Fatalf("resumed stop reason = %q, failure = %+v; want crash reason without failure",
				info.StopReason, info.Failure)
		}
		persisted := readMeta(t, resumed.MetaPath())
		if persisted.StopReason == nil || *persisted.StopReason != store.StopAgentCrashed || persisted.Failure != nil {
			t.Fatalf("persisted stop reason = %v, failure = %+v; want crash reason without failure",
				persisted.StopReason, persisted.Failure)
		}
	})
}

// Invariant: a session that cannot be captured never hides the sessions after it.
// Owner: session manager; restart qualification.
func TestCaptureRestartInterruptionsReportsEachFailure(t *testing.T) {
	t.Parallel()
	t.Run("Should name every session that cannot be captured", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		err := h.manager.CaptureRestartInterruptions(t.Context(), []*Info{
			{ID: "sess-missing-a", StopReason: store.StopShutdown},
			{ID: "sess-missing-b", StopReason: store.StopShutdown},
		})
		for _, id := range []string{"sess-missing-a", "sess-missing-b"} {
			if !errors.Is(err, ErrSessionNotFound) || !strings.Contains(err.Error(), id) {
				t.Fatalf("CaptureRestartInterruptions() error = %v, want it to name %s", err, id)
			}
		}
	})
}

func TestRestartClaimQualification(t *testing.T) {
	t.Parallel()
	t.Run("Should use the boot instant for the age limit (UT-003)", func(t *testing.T) {
		t.Parallel()
		boot := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
		for _, age := range []time.Duration{24*time.Hour - time.Minute, 24 * time.Hour, 24*time.Hour + time.Minute} {
			if restartTooOld(boot, boot.Add(-age), 24*time.Hour) != (age >= 24*time.Hour) {
				t.Fatalf("unexpected age decision for %s", age)
			}
		}
	})
	t.Run("Should identify the missing project root or saved start directory (UT-004)", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "project")
		dir := filepath.Join(root, "billing")
		meta := &store.SessionMeta{}
		meta.SetCWD(dir)
		if path := missingRestartDirectory(root, meta); path != root {
			t.Fatalf("missing project = %q, want %q", path, root)
		}
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		if path := missingRestartDirectory(root, meta); path != dir {
			t.Fatalf("missing subdirectory = %q, want %q", path, dir)
		}
		if path := missingRestartDirectory("", meta); path != "" {
			t.Fatalf("hidden project exposed %q", path)
		}
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if path := missingRestartDirectory(root, meta); path != "" {
			t.Fatalf("restored directory reported as missing: %q", path)
		}
		status := &RestartStatus{Reason: "directory_missing", MissingPath: dir}
		if status.WithoutPath().MissingPath != "" || status.MissingPath != dir {
			t.Fatal("the compact view exposed a path or changed the detail view")
		}
	})
	t.Run("Should apply actor limits separately for each refusal (UT-004)", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			reason          string
			operator, agent bool
		}{
			{"interruption_expired", true, true}, {"interruption_too_old", true, true}, {"restart_limit", true, true}, {"attempt_limit", true, true},
			{"operator_stop", true, false}, {"daemon_stopped_by_user", true, false}, {"disabled", true, false}, {"crash_loop", true, false}, {"question_expired", true, false},
			{"archived", false, false}, {"permissions_changed", false, false}, {"provider_unavailable", false, false}, {"directory_missing", false, false}, {"worktree_missing", false, false},
			{"turn_completed", false, false}, {"turn_canceled", false, false}, {"superseded", false, false}, {"unknown", false, false},
		} {
			if restartOverride("operator", tc.reason) != tc.operator ||
				restartOverride("agent", tc.reason) != tc.agent ||
				restartOverride("boot", tc.reason) {
				t.Errorf("unexpected override for %s", tc.reason)
			}
		}
	})
}

func TestRestartNoteDelivery(t *testing.T) {
	t.Parallel()
	t.Run("Should use the current relaunch state at delivery (UT-024)", func(t *testing.T) {
		t.Parallel()
		item := RestartNoteItem{Kind: RestartTerminal, ID: "term-note", Run: 1}
		for state, want := range map[string]string{"pending": "starts again now", "starting": "starts again now", "ready": "runs again, ready on port 5173", "unconfirmed": "runs again, not confirmed ready", "stopped": "did not start again (port_in_use)"} {
			current := store.RestartNoteTerminal{
				Run:            2,
				State:          "live",
				Relaunch:       state,
				ReadyJSON:      `{"port":5173}`,
				RelaunchReason: "port_in_use",
			}
			if state == "pending" || state == "stopped" {
				current.State = "ended"
				current.Run = 1
			}
			if got := restartTerminalLine(
				item,
				current,
			); !strings.Contains(got, want) ||
				strings.Contains(got, "terminal_run_again") {
				t.Errorf("%s: %q, want %q", state, got, want)
			}
		}
	})
	t.Run("Should retry a canceled note until its turn completes (UT-020)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db, target := restartNoteSession(t)
		for range 2 {
			if err := h.manager.RecordCanceledPermission(ctx, target.ID, "permission-1"); err != nil {
				t.Fatal(err)
			}
		}
		h.driver.mu.Lock()
		h.driver.promptHook = func(proc *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			stream := make(chan acp.AgentEvent, 1)
			stream <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID, SessionID: proc.handle.SessionID, Timestamp: h.manager.now(),
				PromptStopReason: acp.PromptStopReasonCancelled, StopReason: string(acp.PromptStopReasonCancelled)}
			close(stream)
			return stream, nil
		}
		h.driver.mu.Unlock()
		for i, want := range []string{"pending", "delivered", "delivered"} {
			events, err := h.manager.Prompt(ctx, target.ID, "check my changes")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, events)
			waitForCondition(t, "note turn settles", func() bool { return !target.IsPrompting() })
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			var got string
			if err := db.DB().
				QueryRowContext(ctx, "SELECT state FROM session_restart_notes WHERE session_id = ?", target.ID).
				Scan(&got); err != nil ||
				got != want {
				t.Fatalf("turn %d note = %q, %v, want %q", i, got, err, want)
			}
			calls := managerPromptCalls(h)
			if len(calls) != i+1 ||
				strings.Count(calls[i].Message, "A permission request was canceled") != min(1, 2-i) {
				t.Fatalf("turn %d has wrong note count", i)
			}
		}
	})
	t.Run("Should merge restarts in chronological order (UT-021)", func(t *testing.T) {
		t.Parallel()
		h, db, target := restartNoteSession(t)
		at := h.manager.now()
		for _, i := range []int{2, 1} {
			item := fmt.Sprintf(`{"kind":"terminal","id":"term-%d","run":1}`, i)
			if err := db.AddRestartNoteItems(
				t.Context(),
				fmt.Sprintf("rst-%d", i),
				at.Add(time.Duration(i)*time.Hour),
				map[string][]string{target.ID: {item}},
			); err != nil {
				t.Fatal(err)
			}
		}
		state := newPromptTurnDispatchState(target, "turn-a", TurnSourceUser, "hello")
		request := acp.PromptRequest{Message: "hello"}
		for range 2 {
			if err := h.manager.injectRestartNotes(t.Context(), target.ID, state, &request); err != nil {
				t.Fatal(err)
			}
		}
		msg := request.Message
		if strings.Count(msg, restartNoteHeader) != 1 || !strings.Contains(msg, "term-1") ||
			strings.Index(msg, "term-1") >= strings.Index(msg, "term-2") ||
			!strings.HasSuffix(msg, "hello") {
			t.Fatalf("merged note = %q", msg)
		}
	})
	for _, tc := range []struct {
		name     string
		admitted bool
	}{
		{"Should omit only the run with a committed monitor wake (UT-022)", true},
		{"Should retain a terminal after wake refusal and redact its text (UT-022, UT-025)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, db, target := restartNoteSession(t)
			secret := "restart-note-secret-" + target.ID
			t.Cleanup(redact.RegisterDynamicSecret(secret))
			const monID = "mon-aaaaaaaaaaaa"
			const termID = "term-aaaaaaaaaaaa"
			now := h.manager.now()
			if err := db.SaveMonitor(ctx, monitor.Record{
				WorkspaceID: h.workspaceID,
				ProfileID:   store.DefaultProfileID,
				Version:     1,
				Monitor: monitor.Monitor{
					Kind:       monitor.KindTerminal,
					ID:         monID,
					TerminalID: termID,
					Run:        1,
					SessionID:  target.ID,
					Status:     monitor.StatusActive,
					CreatedAt:  now,
					DeadlineAt: now.Add(time.Hour),
				},
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().ExecContext(ctx, `INSERT INTO terminal_records
                (terminal_id,run,workspace_id,profile_id,session_id,owner_kind,owner_ref,instance_id,mode,state,title,command,cwd)
                VALUES(?,1,?,?,?,'session',?,'before','pipe','live',?,?,?)`,
				termID, h.workspaceID, store.DefaultProfileID, target.ID, target.ID, secret, "go test --token "+secret, "/work/"+secret); err != nil {
				t.Fatal(err)
			}
			if _, err := db.EndTerminalRuns(ctx, "before", terminal.DaemonRestarted, now); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.RecoverRestartNotes(ctx, nil); err != nil {
				t.Fatal(err)
			}
			if tc.admitted {
				if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
					ID:        "monitor-wake",
					SessionID: target.ID,
					MessageID: "monitor:" + monID,
					Priority:  1,
					OwnerKind: store.SessionInputOwnerSynthetic,
					Text:      "wake",
					TurnID:    "monitor-turn",
					Mode:      store.SessionInputQueueModeQueue,
					Delivery:  store.SessionInputDeliveryAfterTurn,
					QueueCap:  3,
					Now:       now,
					SyntheticPrompt: &store.SessionInputSyntheticPrompt{
						RunID:    "monitor:" + monID,
						Metadata: []byte(`{"kind":"monitor","reason":"monitor_daemon_restarted"}`),
					},
				}); err != nil {
					t.Fatal(err)
				}
			}
			state := newPromptTurnDispatchState(target, "turn-wake", TurnSourceSynthetic, "wake")
			req := acp.PromptRequest{Message: "wake"}
			if err := h.manager.injectRestartNotes(ctx, target.ID, state, &req); err != nil {
				t.Fatal(err)
			}
			if tc.admitted && req.Message != "wake" {
				t.Fatal("a committed monitor wake repeated the loss")
			}
			if !tc.admitted &&
				(!strings.Contains(req.Message, termID+" ended: go test") || strings.Contains(req.Message, secret)) {
				t.Fatal("missing terminal or unredacted restart note")
			}
		})
	}
}

func restartNoteSession(t *testing.T) (*harness, *globaldb.GlobalDB, *Session) {
	t.Helper()
	db := openManagerInputQueueStore(t)
	h := newHarness(t, WithSessionInputQueueStore(db), WithSessionPromptAdmissionStore(db))
	registerManagerInputQueueWorkspace(t, db, h)
	h.manager.SetRestartPolicy(h.manager.now(), time.Time{}, false)
	h.manager.SetRestartLedger("rst-test", time.Time{})
	target := createSession(t, h)
	registerManagerInputQueueSession(t, db, h, target)
	t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
	return h, db, target
}

// The provider is fake. The question, interruption, admission and queue share the production database.
func TestRestartBlockingQuestion(t *testing.T) {
	for _, scenario := range []string{"shutdown", "crash", "terminal process failure"} {
		t.Run(
			"Should dispatch the answer to a stopped session without an interruption (UT-030)/"+scenario,
			func(t *testing.T) {
				ctx := t.Context()
				db := openManagerInputQueueStore(t)
				h := newHarness(
					t,
					WithSessionCatalog(db),
					WithSessionInputQueueStore(db),
					WithSessionPromptAdmissionStore(db),
				)
				registerManagerInputQueueWorkspace(t, db, h)
				active := createSession(t, h)
				t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
				stream, err := h.manager.Prompt(ctx, active.ID, "complete the first turn")
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, stream)
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					t.Fatal(err)
				}
				at := h.manager.now().UTC()
				request := toolspkg.ClarifyPending{
					RequestID: "independent", SessionID: active.ID, AgentName: active.Info().AgentName,
					WorkspaceID: h.workspaceID, Mode: toolspkg.ClarifyModeBlocking,
					Question: "Which currency?", AskedAt: at, Deadline: at.Add(time.Hour),
				}
				if scenario != "shutdown" {
					request.Mode = toolspkg.ClarifyModeNonblocking
				}
				if err := h.manager.PublishClarifyEvent(ctx, toolspkg.ClarifyEvent{
					Status: toolspkg.ClarifyStatusPending, Request: request, At: at,
				}); err != nil {
					t.Fatal(err)
				}
				if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
					t.Fatal(err)
				}
				if err := h.manager.StopWithCause(ctx, active.ID, CauseShutdown, "daemon restart"); err != nil {
					t.Fatal(err)
				}
				simulateDaemonRestart(h.manager)
				if scenario != "shutdown" {
					meta := readMeta(t, active.MetaPath())
					meta.StopReason = new(store.StopAgentCrashed)
					meta.StopDetail = resumeStopDetailAgentCrashed
					if scenario == "terminal process failure" {
						meta.Failure = &store.SessionFailure{
							Kind:    store.FailureProcess,
							Summary: "Provider process exited.",
						}
					}
					if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
						t.Fatal(err)
					}
				}
				if row, err := db.SessionInterruption(ctx, active.ID, ""); err != nil || row != nil {
					t.Fatalf("unexpected interruption = %+v, %v", row, err)
				}
				scope := toolspkg.Scope{Operator: true, SessionID: active.ID, WorkspaceID: h.workspaceID}
				result, err := h.manager.ResolveOrphanedClarification(
					ctx,
					scope,
					request.RequestID,
					toolspkg.ClarifyAnswerRequest{Text: "BRL"},
				)
				if scenario == "terminal process failure" {
					if !errors.Is(err, store.ErrSessionNotAttachable) || result.Outcome != "" {
						t.Fatalf("answer on dead runtime = %+v, %v", result, err)
					}
					rows, err := db.ListPendingInteractions(ctx, active.ID, nil)
					if err != nil || len(rows) != 1 || rows[0].Status != store.PendingInteractionStatusOrphaned {
						t.Fatalf("refused answer changed the question = %+v, %v", rows, err)
					}
					if queued, err := db.ListPendingSessionInputs(ctx, active.ID); err != nil || len(queued) != 0 {
						t.Fatalf("refused answer queued input = %+v, %v", queued, err)
					}
					return
				}
				if err != nil || result.ResolvedAnswer != "BRL" {
					t.Fatalf("answer = %+v, %v", result, err)
				}
				testutil.Eventually(t, "dispatch the independent answer", 5*time.Second, func() bool {
					return len(managerPromptCalls(h)) >= 2
				})
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					t.Fatal(err)
				}
				if calls := managerPromptCalls(
					h,
				); len(calls) != 2 ||
					!strings.Contains(calls[1].Message, "Response: BRL") {
					t.Fatalf("provider prompts = %+v", calls)
				}
			},
		)
	}
	for _, tc := range []struct {
		action                          string
		done, boundary, cursor, planned bool
	}{
		{action: "answer"}, {action: "skip"}, {action: "replace"}, {action: "expire"},
		{action: "provider done"}, {action: "answer before stop"}, {action: "cancel before stop"},
		{action: "retry answer"}, {action: "retry skip"},
		{action: "retry answer", done: true}, {action: "retry skip", done: true},
		{action: "retry answer", done: true, cursor: true},
		{action: "retry answer", done: true, planned: true},
		{action: "retry answer", done: true, boundary: true}, {action: "retry skip", done: true, boundary: true},
	} {
		action, name := tc.action, tc.action
		if tc.done {
			name += " after provider completion"
		}
		if tc.planned {
			name += " with a failed cursor read and a planned restart before Continue"
		}
		if tc.cursor {
			name += " with a failed delivery cursor read on retry"
		}
		if tc.boundary {
			name += " with only a dispatch boundary"
		}
		t.Run("Should settle a question once on "+name+" (UT-030, UT-031, UT-033)", func(t *testing.T) {
			ctx := t.Context()
			db := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionCatalog(db), WithSessionInputQueueStore(db),
				WithSessionPromptAdmissionStore(db), WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace),
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}))
			registerManagerInputQueueWorkspace(t, db, h)
			active := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
			h.driver.promptHook = restartPromptUntilProcessExit(t)
			var provider chan acp.AgentEvent
			providerDone := tc.done || action == "provider done"
			if providerDone || action == "answer before stop" || action == "cancel before stop" {
				provider = make(chan acp.AgentEvent, 1)
				h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					return provider, nil
				}
			}
			stream, err := h.manager.Prompt(ctx, active.ID, "finish the refund")
			if err != nil {
				t.Fatal(err)
			}
			at := h.manager.now().UTC()
			deadline := at.Add(time.Hour)
			scope := toolspkg.Scope{
				Operator:    true,
				SessionID:   active.ID,
				WorkspaceID: h.workspaceID,
				AgentName:   active.Info().AgentName,
			}
			request := toolspkg.ClarifyPending{
				RequestID:   "refund",
				SessionID:   active.ID,
				AgentName:   scope.AgentName,
				WorkspaceID: h.workspaceID,
				Mode:        toolspkg.ClarifyModeBlocking,
				Question:    "Which currency?",
				AskedAt:     at,
				Deadline:    deadline,
			}
			if err := h.manager.PublishClarifyEvent(ctx, toolspkg.ClarifyEvent{
				Status: toolspkg.ClarifyStatusPending, Request: request, At: at,
			}); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
				t.Fatal(err)
			}
			if provider != nil {
				finishRestartQuestionTurn(t, h, active, request, provider, action)
				collectEvents(t, stream)
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.StopWithCause(ctx, active.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if provider == nil {
				collectEvents(t, stream)
			}
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			simulateDaemonRestart(h.manager)
			if _, err := h.manager.ExpireRestartInteractions(ctx, active.ID); err != nil {
				t.Fatal(err)
			}
			if provider != nil {
				pending, err := h.manager.HasPendingRestart(ctx, active.ID)
				if err != nil || pending != providerDone {
					t.Fatalf("pending after done = %t, %v", pending, err)
				}
				if !pending {
					rows, err := h.manager.PendingInteractions(ctx, active.ID, nil)
					if err != nil || len(rows) != 0 {
						t.Fatalf("settled question returned: %+v, %v", rows, err)
					}
					return
				}
			}
			row, err := db.SessionInterruption(ctx, active.ID, "")
			if err != nil || row == nil || row.State != store.InterruptionAsking {
				t.Fatalf("interruption = %+v, %v", row, err)
			}
			question, err := h.manager.interactionForResolution(
				ctx,
				active.ID,
				store.PendingInteractionKindClarify,
				"refund",
			)
			if err != nil || question.InteractionID != row.QuestionID ||
				question.Status != store.PendingInteractionStatusOrphaned ||
				question.ExpiresAt == nil ||
				!question.ExpiresAt.Equal(deadline) ||
				question.TurnID != row.TurnID {
				t.Fatalf("question = %+v, %v", question, err)
			}
			page, err := db.PageSessions(ctx, store.SessionCatalogPageQuery{
				ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID,
				Sort: "recent", Limit: 5, Badges: []string{string(BadgeWaitingForInput)},
			})
			if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != active.ID ||
				BadgeForInfo(InfoFromCatalog(&page.Sessions[0])) != BadgeWaitingForInput {
				t.Fatalf("waiting page = %+v, %v", page, err)
			}
			other := scope
			other.ProfileID = "unrelated"
			if _, err := h.manager.ResolveOrphanedClarification(
				ctx,
				other,
				"refund",
				toolspkg.ClarifyAnswerRequest{Cancel: true},
			); !errors.Is(
				err,
				toolspkg.ErrClarifyNotFound,
			) {
				t.Fatalf("other profile answered: %v", err)
			}
			want := "You asked: Which currency?\nThe operator skipped this question."
			switch action {
			case "retry answer", "retry skip":
				change := store.PendingInteractionTransition{
					InteractionID: row.QuestionID, At: h.manager.now(), ResolvedBy: "operator:control",
					Status: store.PendingInteractionStatusCanceled, Resolution: restartQuestionSkipped,
				}
				if action == "retry answer" {
					answer := toolspkg.ClarifyAnswer{Text: "BRL"}
					change.Status, change.Resolution = store.PendingInteractionStatusResolved, "BRL"
					change.Answer, change.AnswerText = storedClarifyAnswer(answer), clarifyAnswerText(&answer)
					want = "You asked: Which currency?\nThe operator answered: BRL"
				}
				if tc.planned {
					resumed, entry := leaseRestartInput(t, h.manager, row, &change)
					failed := failRecordedRestartInput(t, h.manager, resumed, &entry, true)
					restartAfterFailedInput(t, h.manager, failed, &entry, false)
					retryFailedRestart(t, h.manager, failed)
				} else {
					retryRestartQuestion(t, h.manager, row, &change, tc.done, tc.boundary, tc.cursor)
				}
			case "answer", "provider done":
				want = raceRestartAnswers(t, h.manager, scope)
			case "skip":
				result, err := h.manager.ResolveOrphanedClarification(
					ctx,
					scope,
					"refund",
					toolspkg.ClarifyAnswerRequest{Cancel: true},
				)
				if err != nil || !result.Canceled || result.ResolvedAnswer != "" {
					t.Fatalf("skip = %+v, %v", result, err)
				}
			case "expire":
				want = restartContinueMessage
				if err := h.manager.expireRestartQuestion(ctx, active.ID, row.QuestionID, deadline); err != nil {
					t.Fatal(err)
				}
				expired, err := db.SessionInterruption(ctx, active.ID, "")
				if err != nil || expired == nil || expired.Reason != store.RestartQuestionExpired ||
					expired.State != store.InterruptionNeedsYou {
					t.Fatalf("expired = %+v, %v", expired, err)
				}
				if _, err := h.manager.ClaimInterruption(
					ctx,
					InterruptionClaim{Actor: restartOperator, SessionID: active.ID, InterruptionID: row.ID},
				); err != nil {
					t.Fatal(err)
				}
			case "replace":
				want = "new work"
				result, err := h.manager.SendPrompt(ctx, active.ID, SendPromptOpts{
					Caller: PromptCaller{Kind: "human"}, Mode: BusyInputModeQueue,
					Message: want, MessageID: "replace", IdempotencyKey: "replace",
				})
				if err != nil {
					t.Fatal(err)
				}
				if result.Events != nil {
					collectEvents(t, result.Events)
				}
				closed, err := db.SessionInterruption(ctx, active.ID, row.ID)
				if err != nil || closed == nil || closed.State != store.InterruptionClosed ||
					closed.Reason != restartSupersededReason {
					t.Fatalf("replacement = %+v, %v", closed, err)
				}
			}
			testutil.Eventually(t, "one new provider prompt", 5*time.Second, func() bool {
				return len(managerPromptCalls(h)) >= 2
			})
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			calls := managerPromptCalls(h)
			if len(calls) != 2 || !strings.Contains(calls[1].Message, want) ||
				(action != "answer" && action != "retry answer" && action != "provider done" && strings.Contains(calls[1].Message, "The operator answered:")) {
				t.Fatalf("provider prompts = %+v", calls)
			}
			if action == "expire" && strings.Contains(calls[1].Message, "The operator skipped this question.") {
				t.Fatalf("expired question treated as Skip = %q", calls[1].Message)
			}
			final, err := h.manager.interactionForResolution(
				ctx,
				active.ID,
				store.PendingInteractionKindClarify,
				"refund",
			)
			expected := map[string]string{
				"answer":        "resolved",
				"retry answer":  "resolved",
				"retry skip":    "canceled",
				"provider done": "resolved",
				"skip":          "canceled",
				"expire":        "timed_out",
				"replace":       "canceled",
			}
			if err != nil || final.Status != expected[action] ||
				(action == "replace" && final.Resolution != "superseded") {
				t.Fatalf("final question = %+v, %v", final, err)
			}
			info, err := h.manager.Status(ctx, active.ID)
			if err != nil || len(info.PendingInteractions) != 0 || info.PendingClarifyCount != 0 {
				t.Fatalf("question still visible = %+v, %v", info, err)
			}
			requireRestartQuestionTranscript(t, h.manager, active.ID, final.Status)
		})
	}
}

func requireRestartQuestionTranscript(t *testing.T, m *Manager, sessionID, status string) {
	t.Helper()
	events, err := m.Events(t.Context(), sessionID, store.EventQuery{
		Type: EventTypeClarify, TurnID: "clarify:refund", Forward: true,
	})
	if err != nil || len(events) != 2 || events[1].ID != "refund-"+status {
		t.Fatalf("question transcript = %+v, %v", events, err)
	}
}

func retryRestartQuestion(
	t *testing.T, m *Manager, row *store.SessionInterruption, change *store.PendingInteractionTransition,
	crash, boundary, cursor bool,
) {
	t.Helper()
	ctx := t.Context()
	active, entry := leaseRestartInput(t, m, row, change)
	if boundary {
		if err := m.recordRestartBoundary(active, promptRequest{turnID: entry.TurnID}); err != nil {
			t.Fatal(err)
		}
	}
	var failed *store.SessionInterruption
	if crash {
		failed = captureFailedRestartInput(t, m, row, entry.ID)
		if started, err := m.ResumeInterruptedSession(ctx, row.SessionID); err != nil || started {
			t.Fatalf("automatic answer retry = %t, %v", started, err)
		}
	} else {
		// The normal answer path publishes the committed resolution before dispatch fails.
		winner, err := m.interactionForResolution(
			ctx,
			row.SessionID,
			store.PendingInteractionKindClarify,
			row.QuestionID,
		)
		if err != nil {
			t.Fatal(err)
		}
		m.applyPendingInteractionCommit(row.SessionID, &winner)
		if err := m.publishOrphanClarification(ctx, winner); err != nil {
			t.Fatal(err)
		}
		requireRestartQuestionTranscript(t, m, row.SessionID, change.Status)
		if err := m.inputQueue.MarkFailed(ctx, row.SessionID, entry.ID, "dispatch failed"); err != nil {
			t.Fatal(err)
		}
		m.releaseBootReservations()
		failed, err = m.interruptions().SessionInterruption(ctx, row.SessionID, row.ID)
		if err != nil || failed == nil || failed.Reason != restartDispatchFailed {
			t.Fatalf("failed receipt = %+v, %v", failed, err)
		}
	}
	if cursor {
		retry, next := leaseRestartInput(t, m, failed, nil)
		failed = failRecordedRestartInput(t, m, retry, &next, true)
	}
	retryFailedRestart(t, m, failed)
	skipped, err := m.restartEventExists(ctx, row.SessionID, row.TurnID, restartSkippedEvent)
	if err != nil || skipped {
		t.Fatalf("skipped answered turn = %t, %v", skipped, err)
	}
}

// The queue owner must record the failure after the input reaches the transcript.
// Fail one cursor read or let the test provider refuse the prompt.
func failRecordedRestartInput(
	t *testing.T, m *Manager, active *Session, entry *store.SessionInputQueueEntry, cursor bool,
) *store.SessionInterruption {
	t.Helper()
	ctx := t.Context()
	var fault atomic.Bool
	recorder := active.recorderHandle()
	if cursor {
		active.mu.Lock()
		active.recorder = &maxSequenceHookRecorder{
			EventRecorder: recorder,
			read: func(ctx context.Context) (int64, error) {
				if fault.CompareAndSwap(false, true) {
					return 0, errors.New("cannot read the delivery cursor")
				}
				return recorder.MaxEventSequence(ctx)
			},
		}
		active.mu.Unlock()
	}
	m.dispatchQueuedInput(ctx, func() {}, active.ID, active, queuedInputFromEntry(entry))
	if cursor {
		active.mu.Lock()
		active.recorder = recorder
		active.mu.Unlock()
	}
	m.releaseBootReservations()
	inputs, err := m.Events(ctx, active.ID, store.EventQuery{TurnID: entry.TurnID, Type: acp.EventTypeSyntheticReentry})
	if err != nil || len(inputs) != 1 || fault.Load() != cursor {
		t.Fatalf("saved inputs = %d, cursor failure = %t, %v", len(inputs), fault.Load(), err)
	}
	failed, err := m.interruptions().SessionInterruption(ctx, active.ID, "")
	if err != nil || failed == nil || failed.InputID != entry.ID || failed.Reason != restartDispatchFailed {
		t.Fatalf("failed dispatch = %+v, %v", failed, err)
	}
	return failed
}

func finishRestartQuestionTurn(
	t *testing.T,
	h *harness,
	active *Session,
	request toolspkg.ClarifyPending,
	provider chan acp.AgentEvent,
	action string,
) {
	t.Helper()
	if action == "answer before stop" || action == "cancel before stop" {
		event := toolspkg.ClarifyEvent{Status: toolspkg.ClarifyStatusResolved, Request: request,
			Answer: &toolspkg.ClarifyAnswer{Text: "BRL"}, At: h.manager.now().UTC()}
		if action == "cancel before stop" {
			event.Status, event.Answer = toolspkg.ClarifyStatusCanceled, nil
		}
		if err := h.manager.PublishClarifyEvent(t.Context(), event); err != nil {
			t.Fatal(err)
		}
	}
	provider <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: active.CurrentTurnID(),
		StopReason: string(acp.PromptStopReasonEndTurn), PromptStopReason: acp.PromptStopReasonEndTurn}
	close(provider)
}

func raceRestartAnswers(t *testing.T, manager *Manager, scope toolspkg.Scope) string {
	t.Helper()
	ctx := t.Context()
	results := make(chan toolspkg.ClarifyAnswerResult, 2)
	for _, currency := range []string{"BRL", "USD"} {
		go func() {
			result, err := manager.ResolveOrphanedClarification(
				ctx,
				scope,
				"refund",
				toolspkg.ClarifyAnswerRequest{Text: currency},
			)
			if err != nil {
				t.Errorf("answer = %v", err)
			}
			results <- result
		}()
	}
	a, b := <-results, <-results
	if a.Outcome == store.PendingInteractionOutcomeAlreadyResolved {
		a, b = b, a
	}
	if a.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart ||
		b.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
		a.ResolvedAnswer == "" ||
		a.ResolvedAnswer != b.ResolvedAnswer {
		t.Fatalf("concurrent answers = %+v, %+v", a, b)
	}
	return "You asked: Which currency?\nThe operator answered: " + a.ResolvedAnswer
}

// Persist only the event, as if the process exited before the catalog transaction.
func interruptedChildBeforeProjection(t *testing.T, h *deriveHarness, reason string, stopped bool) *Session {
	t.Helper()
	ctx := t.Context()
	parent := createSession(t, h.harness)
	child, err := h.manager.Create(ctx, &CreateOpts{
		AgentName: "coder", Name: "Child", Workspace: h.workspaceID, Type: SessionTypeSpawned,
		Lineage: &store.SessionLineage{
			Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole, SpawnDepth: 1,
			ParentSessionID: parent.ID, RootSessionID: parent.ID,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const turn = "turn-child-before-crash"
	if err := h.manager.recordRestartBoundary(child, promptRequest{turnID: turn}); err != nil {
		t.Fatal(err)
	}
	if err := h.manager.recordEvent(ctx, child, acp.AgentEvent{
		Type: acp.EventTypeUserMessage, TurnID: turn, Text: "unfinished work", Timestamp: h.manager.now(),
	}); err != nil {
		t.Fatal(err)
	}
	checkpoint := *child.Meta().RestartBoundary
	checkpoint.Reason, checkpoint.InterruptedAt = reason, h.manager.now()
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.manager.recordEvent(ctx, child, acp.AgentEvent{
		Type: restartInterruptedEvent, TurnID: turn, Raw: raw, Timestamp: checkpoint.InterruptedAt,
	}); err != nil {
		t.Fatal(err)
	}
	if stopped {
		err = h.manager.Stop(ctx, child.ID)
	} else {
		err = h.manager.StopWithCause(WithDaemonStopActor(ctx), child.ID, CauseShutdown, daemonRestartStopDetail)
	}
	if err != nil {
		t.Fatal(err)
	}
	return child
}

func interruptedRestartSession(t *testing.T, opts ...Option) (*harness, *Session) {
	t.Helper()
	return interruptedRestartWithBudget(t, compozyconfig.DefaultSessionRestartConfig(), nil, nil, opts...)
}

func interruptedRestartWithBudget(
	t *testing.T,
	cfg compozyconfig.SessionRestartConfig,
	queue *queueTransientFailureStore,
	beforeStop func(*harness, *Session),
	opts ...Option,
) (*harness, *Session) {
	t.Helper()
	ctx := t.Context()
	db := openManagerInputQueueStore(t)
	var inputs store.SessionInputQueueStore = db
	if queue != nil {
		queue.GlobalDB = db
		inputs = queue
	}
	h := newHarness(t, append(opts,
		WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
		WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace),
		WithSessionCatalog(db), WithSessionPromptAdmissionStore(db), WithSessionInputQueueStore(inputs),
	)...)
	workspace := h.resolver.byRef[h.workspaceID]
	workspace.Config.Session.Restart = cfg
	h.resolver.upsert(&workspace)
	registerManagerInputQueueWorkspace(t, db, h)
	target := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
	h.driver.promptHook = restartPromptUntilProcessExit(t)
	stream, err := h.manager.Prompt(ctx, target.ID, "finish the work")
	if err != nil {
		t.Fatal(err)
	}
	if beforeStop != nil {
		beforeStop(h, target)
	}
	if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
		t.Fatal(err)
	}
	collectEvents(t, stream)
	h.driver.mu.Lock()
	h.driver.promptHook = nil
	h.driver.mu.Unlock()
	simulateDaemonRestart(h.manager)
	return h, target
}

// The session manager binds recovery to the interrupted turn and preserves the next selection.
func TestRestartContinuationRuntime(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		replay bool
		retry  bool
	}{
		{name: "Should retry a failed fresh thread after the provider rejects native load", replay: true, retry: true},
		{name: "Should ignore a later steer when restoring the interrupted runtime"},
		{name: "Should keep the accepted model when native load requires replay", replay: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, target := interruptedRestartSession(t)
			previous := target.Info()
			next := RuntimeSelection{Provider: previous.Provider, Model: "claude-haiku-4-5"}
			if previous.Model == next.Model {
				t.Fatal("the test needs two distinct models")
			}
			if _, err := h.manager.SetRuntimeSelection(
				ctx,
				target.ID,
				next,
				previous.RuntimeSelectionRevision,
			); err != nil {
				t.Fatal(err)
			}
			meta := readMeta(t, target.MetaPath())
			if tc.replay {
				// A live change can update the effective model while the interrupted turn retains its own.
				meta.Model = next.Model
				if err := store.WriteSessionMeta(target.MetaPath(), &meta); err != nil {
					t.Fatal(err)
				}
				h.driver.mu.Lock()
				failReplay := tc.retry
				h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
					if opts.ResumeSessionID != "" {
						return nil, acp.ErrAgentDoesNotSupportSession
					}
					if failReplay {
						failReplay = false
						return nil, errors.New("temporary replay failure")
					}
					return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-replay"), nil
				}
				h.driver.mu.Unlock()
			} else {
				steer := acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: meta.RestartBoundary.TurnID,
					Text: "steer", Timestamp: h.manager.now()}.WithPromptRuntime(promptRuntimeFromSelection(next))
				if _, err := h.manager.recordInactivePromptInputEvent(
					ctx,
					target.ID,
					steer,
					steer.Text,
					"",
				); err != nil {
					t.Fatal(err)
				}
			}
			var resumed bool
			var err error
			if tc.retry {
				resumed, err = h.manager.bootResumeAttempt(ctx, target.ID, false, &restartAttempt{number: 1})
				if resumed || !restartCanRetry(err, 1) {
					t.Fatalf("failed replay = %t, %v", resumed, err)
				}
				stopped := readMeta(t, target.MetaPath())
				if sessionMetaStopReason(&stopped) != store.StopShutdown || stopped.ACPSessionID != nil ||
					stopped.RestartBoundary == nil || stopped.RestartBoundary.TurnID != meta.RestartBoundary.TurnID ||
					!sameRestartBinding(*meta.RestartBoundary, &stopped) {
					t.Fatal("failed replay lost the interruption or retained the rejected native ID")
				}
				resumed, err = h.manager.bootResumeAttempt(ctx, target.ID, false, &restartAttempt{number: 2})
			} else {
				resumed, err = h.manager.ResumeInterruptedSession(ctx, target.ID)
			}
			if err != nil || !resumed {
				t.Fatalf("resume = %t, %v", resumed, err)
			}
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			h.driver.mu.Lock()
			h.driver.startHook = nil
			h.driver.mu.Unlock()
			start := lastStartCall(h)
			got := envValue(start.Env, "COMPOZY_MODEL")
			if got != previous.Model || (start.ResumeSessionID == "") != tc.replay {
				t.Fatalf(
					"recovery model = %q, native ID = %q, want %q, replay = %t",
					got,
					start.ResumeSessionID,
					previous.Model,
					tc.replay,
				)
			}
			active, ok := h.manager.Get(target.ID)
			if !ok || active.Info().Model != previous.Model || len(managerPromptCalls(h)) != 2 {
				t.Fatalf("continuation did not use %q", previous.Model)
			}
			stream, err := h.manager.Prompt(ctx, target.ID, "next turn")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			if got := lastStartCall(h).PreferredModel; got != next.Model {
				t.Fatalf("next provider model = %q, want %q", got, next.Model)
			}
			if calls := managerPromptCalls(h); len(calls) != 3 || !strings.Contains(calls[2].Message, "next turn") {
				t.Fatalf("unexpected prompts: %+v", calls)
			}
			if got := active.Info().Model; got != next.Model {
				t.Fatalf("next model = %q, want %q", got, next.Model)
			}
		})
	}
	t.Run("Should restore the accepted fallback settings when the request used another model", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		requested := target.runtimeBindingSnapshot().selection
		target.mu.Lock()
		target.Model, target.ReasoningEffort, target.Speed = "accepted-fallback", "high", speedpkg.SpeedFast
		target.ACPOptions = []acp.SessionConfigOptionSelection{{ID: "budget", ValueID: "expanded"}}
		target.acceptedRoute = &store.SessionAcceptedRoute{Provider: target.Provider, Model: target.Model, Attempt: 1}
		target.mu.Unlock()
		req := promptRequest{turnID: "fallback", runtime: &requested}
		if err := h.manager.recordRestartBoundary(target, req); err != nil {
			t.Fatal(err)
		}
		meta := readMeta(t, target.MetaPath())
		checkpoint := store.CloneSessionRestartCheckpoint(meta.RestartBoundary)
		if checkpoint == nil || checkpoint.Runtime == nil || len(checkpoint.Runtime.ACPOptions) != 1 {
			t.Fatalf("missing dispatch settings: %+v", checkpoint)
		}
		meta.RestartBoundary.Runtime.ACPOptions[0].ValueID = "changed"
		spec := sessionStartSpec{sessionID: target.ID, runtimeSelectionRevision: checkpoint.RuntimeRevision + 1,
			model: "next-model", reasoningEffort: "low"}
		if err := h.manager.pinRestartRuntime(t.Context(), &spec, checkpoint); err != nil {
			t.Fatal(err)
		}
		if spec.model != "accepted-fallback" || spec.reasoningEffort != "high" || spec.speed != speedpkg.SpeedFast ||
			len(spec.acpOptions) != 1 || spec.acpOptions[0].ValueID != "expanded" {
			t.Fatalf(
				"recovered settings = %q, %q, %q, %+v",
				spec.model,
				spec.reasoningEffort,
				spec.speed,
				spec.acpOptions,
			)
		}
	})
	t.Run("Should recover the recorded runtime of a refused input and reject a missing source", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(db))
		registerManagerInputQueueWorkspace(t, db, h)
		target := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, target)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		current := target.runtimeBindingSnapshot().selection
		current.ReasoningEffort = "high"
		input := acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "refused", Text: "finish work",
			Timestamp: h.manager.now()}.WithPromptRuntime(promptRuntimeFromSelection(current))
		if err := h.manager.recordEvent(ctx, target, input); err != nil {
			t.Fatal(err)
		}
		seedQuotaReplay(t, db, target.ID, "refused", "replay", 1)
		sendQuotaTestRow(t, db, target.ID, "wait-refused", "replay")
		meta := target.Meta()
		checkpoint := restartCheckpointFromMeta(&meta, "replay")
		spec := sessionStartSpec{sessionID: target.ID, runtimeSelectionRevision: checkpoint.RuntimeRevision + 1,
			model: "new-model", reasoningEffort: "low"}
		if err := h.manager.pinRestartRuntime(ctx, &spec, &checkpoint); err != nil {
			t.Fatal(err)
		}
		if spec.model != current.Model || spec.reasoningEffort != current.ReasoningEffort {
			t.Fatalf("replay model and effort = %q, %q", spec.model, spec.reasoningEffort)
		}
		checkpoint.TurnID = "missing"
		err := h.manager.pinRestartRuntime(ctx, &spec, &checkpoint)
		refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err)
		if !ok || refusal.Reason != restartBindingUnknownReason {
			t.Fatalf("missing input refusal = %v", err)
		}
	})
}

// The session manager retries temporary failures after readiness. Only a final refusal needs attention.
func assertProviderRecovery(t *testing.T, manager *Manager, db *globaldb.GlobalDB, id, restartID, want string) {
	t.Helper()
	ctx := t.Context()
	counts, err := db.RestartCounts(ctx, restartID)
	if err != nil {
		t.Fatal(err)
	}
	info, err := manager.Status(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	row, err := db.SessionInterruption(ctx, id, "")
	if err != nil {
		t.Fatal(err)
	}
	switch want {
	case store.InterruptionHeld:
		if row == nil || row.State != want || counts.Pending != 1 || info.Restart == nil ||
			info.Restart.CanContinue || info.Restart.State != RestartStateContinuing || BadgeForInfo(info) != BadgeWaiting {
			t.Fatalf("retry = %+v, status = %+v, report = %+v", row, info.Restart, counts)
		}
	case store.InterruptionNeedsYou:
		if row == nil || row.State != want || row.Reason != "attempt_limit" || counts.NeedsYou != 1 ||
			info.Restart == nil || !info.Restart.CanContinue || info.Restart.State != RestartStateInterrupted ||
			BadgeForInfo(info) != BadgeNeedsAttention {
			t.Fatalf("refusal = %+v, status = %+v, report = %+v", row, info.Restart, counts)
		}
	case store.InterruptionContinued:
		if row != nil || counts.Continued != 1 || info.Restart != nil || info.State != StateActive {
			t.Fatalf("continued = %+v, status = %+v, report = %+v", row, info.Restart, counts)
		}
	}
}

func TestRestartContinuationRetry(t *testing.T) {
	t.Parallel()
	restart := func(h *harness, target *Session) restartJobs {
		return restartJobs{{info: target.Info(), run: func(ctx context.Context, attempt *restartAttempt) error {
			_, err := h.manager.bootResumeAttempt(ctx, target.ID, false, attempt)
			return err
		}}}
	}
	for _, action := range []string{"Continue", "a human message"} {
		t.Run("Should let "+action+" replace a pending provider retry once", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, target := interruptedRestartSession(t)
			jobs := restart(h, target)
			m := h.manager
			h.driver.mu.Lock()
			h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
				return nil, errors.New("handshake failed")
			}
			h.driver.mu.Unlock()
			if err := jobs.run(ctx); err != nil || len(jobs) != 1 {
				t.Fatalf("pending retry = %d, %v", len(jobs), err)
			}
			h.driver.mu.Lock()
			h.driver.startHook = nil
			h.driver.mu.Unlock()
			row, err := m.checkedInterruption(ctx, target.ID, false)
			if err != nil || row == nil || row.State != store.InterruptionHeld {
				t.Fatalf("held = %+v, %v", row, err)
			}
			want := "The daemon restarted"
			if action == "Continue" {
				_, err = m.ClaimInterruption(
					ctx,
					InterruptionClaim{SessionID: target.ID, InterruptionID: row.ID, Actor: restartOperator},
				)
			} else {
				want = "Use the new instructions."
				_, err = m.SendPrompt(
					ctx,
					target.ID,
					SendPromptOpts{Message: want, Mode: BusyInputModeQueue, Caller: PromptCaller{Kind: "human"}},
				)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := jobs.run(ctx); err != nil || len(jobs) != 0 {
				t.Fatalf("remaining retry = %d, %v", len(jobs), err)
			}
			if err := m.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			if calls := managerPromptCalls(h); len(calls) != 2 || !strings.Contains(calls[1].Message, want) {
				t.Fatalf("provider calls = %+v", calls)
			}
		})
	}
	t.Run("Should preserve the first attempt across move journal read failures", func(t *testing.T) {
		t.Parallel()
		h, target := interruptedRestartSession(t)
		jobs := restart(h, target)
		m := h.manager
		catalog := m.sessionCatalog
		t.Cleanup(func() { m.sessionCatalog = catalog })
		m.sessionCatalog = unavailableCheckpointGuard{SessionCatalog: catalog, err: errors.New("journal unavailable")}
		for range 3 {
			if err := jobs.run(t.Context()); err != nil || len(jobs) != 1 || jobs[0].attempt.number != 1 {
				t.Fatalf("deferred jobs = %+v, error = %v", jobs, err)
			}
		}
		m.sessionCatalog = catalog
		if err := jobs.run(t.Context()); err != nil || len(jobs) != 0 {
			t.Fatalf("pending jobs = %d, error = %v", len(jobs), err)
		}
		if err := m.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		calls := managerPromptCalls(h)
		if len(calls) != 2 || !strings.Contains(calls[1].Message, "The daemon restarted") {
			t.Fatalf("provider calls = %+v", calls)
		}
	})
	t.Run("Should persist a failed start before the next provider attempt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, target := interruptedRestartSession(t)
		jobs := restart(h, target)
		m := h.manager
		open := m.openStore
		m.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := open(ctx, owner, path)
			if err != nil {
				return nil, err
			}
			return &restartSkipFaultRecorder{EventRecorder: recorder, failType: restartAttemptFailedEvent}, nil
		}
		h.driver.mu.Lock()
		h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
			return nil, errors.New("temporary start failure")
		}
		h.driver.mu.Unlock()
		for range 2 {
			if err := jobs.run(ctx); err != nil || len(jobs) != 1 {
				t.Fatalf("pending jobs = %d, error = %v", len(jobs), err)
			}
		}
		m.openStore = open
		h.driver.mu.Lock()
		h.driver.startHook = nil
		h.driver.mu.Unlock()
		if err := jobs.run(ctx); err != nil || len(jobs) != 1 {
			t.Fatalf("event reconciliation = %v, pending jobs = %d", err, len(jobs))
		}
		for _, kind := range []string{restartAttemptEvent, restartAttemptFailedEvent} {
			rows, err := m.Events(ctx, target.ID, store.EventQuery{Type: kind, Limit: 3})
			if err != nil || len(rows) != 1 {
				t.Fatalf("%s count = %d, error = %v", kind, len(rows), err)
			}
		}
		if err := jobs.run(ctx); err != nil || len(jobs) != 0 {
			t.Fatalf("provider retry = %v, pending jobs = %d", err, len(jobs))
		}
		if err := m.WaitForPromptDrains(ctx); err != nil || len(managerPromptCalls(h)) != 2 {
			t.Fatalf("prompt count = %d, error = %v", len(managerPromptCalls(h)), err)
		}
	})
	for _, tc := range []struct {
		name           string
		limit, outages int
		blockCancel    bool
	}{
		{"Should allow recovery after three workspace failures with a five attempt budget", 5, 3, false},
		{"Should settle held manual input when two workspace failures exhaust the budget", 2, 2, false},
		{"Should accept new work while cancellation of a refused prompt retries", 2, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			cfg := compozyconfig.SessionRestartConfig{
				AutoContinue: true,
				MaxAttempts:  tc.limit,
				Window:       9 * time.Minute,
			}
			queue := &queueTransientFailureStore{}
			h, target := interruptedRestartWithBudget(t, cfg, queue, nil)
			m := h.manager
			jobs := restart(h, target)
			m.reserveRestartInput(target.ID)
			outage := func(err error) {
				h.resolver.mu.Lock()
				h.resolver.resolveErr = err
				h.resolver.mu.Unlock()
			}
			var manual SendPromptResult
			for i := range tc.outages {
				outage(errors.New("workspace unavailable"))
				err := jobs.run(ctx)
				outage(nil)
				if err != nil || (i+1 < tc.limit && len(jobs) != 1) {
					t.Fatalf("attempt %d, pending jobs = %d, error = %v", i+1, len(jobs), err)
				}
				if i == 0 && tc.outages == tc.limit {
					manual, err = m.SendPrompt(
						ctx,
						target.ID,
						// This queued input has no operator authority to replace the interruption.
						SendPromptOpts{Message: "manual work"},
					)
					if err != nil || manual.Status != store.SessionPromptResultStatusQueued {
						t.Fatalf("manual input = %+v, error = %v", manual, err)
					}
					queue.blockCancel.Store(tc.blockCancel)
					t.Cleanup(func() { queue.blockCancel.Store(false) })
				}
			}
			if tc.outages < tc.limit {
				if err := jobs.run(ctx); err != nil || len(jobs) != 0 {
					t.Fatalf("recovery = %v, pending jobs = %d", err, len(jobs))
				}
				if err := m.WaitForPromptDrains(ctx); err != nil || len(managerPromptCalls(h)) != 2 {
					t.Fatalf("prompt count = %d, error = %v", len(managerPromptCalls(h)), err)
				}
				return
			}
			if _, err := m.Resume(ctx, target.ID); err != nil {
				t.Fatal(err)
			}
			h.driver.mu.Lock()
			release := holdMentionActiveTurn(t, h)
			h.driver.mu.Unlock()
			caller := PromptCaller{Kind: "human"}
			result, err := m.SendPrompt(ctx, target.ID, SendPromptOpts{Message: "active", Caller: caller})
			if err != nil || result.Events == nil {
				t.Fatalf("new prompt status = %q, error = %v", result.Status, err)
			}
			queued, err := m.SendPrompt(ctx, target.ID, SendPromptOpts{
				Message: "new manual work", Mode: BusyInputModeQueue, Caller: caller,
			})
			if err != nil || queued.Status != store.SessionPromptResultStatusQueued {
				t.Fatalf("queued prompt = %+v, error = %v", queued, err)
			}
			release()
			collectEvents(t, result.Events)
			waitForCondition(t, "queued prompt before cancellation retry", func() bool {
				return len(managerPromptCalls(h)) >= 3
			})
			if tc.blockCancel {
				entry, err := m.inputQueue.Get(ctx, target.ID, manual.QueueEntryID)
				if err != nil || entry.Status != store.SessionInputQueueStatusQueued {
					t.Fatalf("refused prompt before retry = %q, error = %v", entry.Status, err)
				}
			}
			queue.blockCancel.Store(false)
			if err := m.WaitForPromptDrains(ctx); err != nil || len(jobs) != 0 {
				t.Fatalf("pending jobs = %d, error = %v", len(jobs), err)
			}
			rows, err := m.Events(ctx, target.ID, store.EventQuery{Type: restartSkippedEvent, Limit: 2})
			if err != nil || len(rows) != 1 {
				t.Fatalf("refusals = %d, error = %v", len(rows), err)
			}
			checkpoint, err := decodeRestartCheckpoint(rows[0])
			if err != nil || checkpoint.Reason != "restart_limit_workspace_unavailable" ||
				checkpoint.WindowNanos != cfg.Window.Nanoseconds() {
				t.Fatalf("refusal = %+v, error = %v", checkpoint, err)
			}
			entry, err := m.inputQueue.Get(ctx, target.ID, manual.QueueEntryID)
			if err != nil || entry.Status != store.SessionInputQueueStatusCanceled {
				t.Fatalf("held prompt = %q, error = %v", entry.Status, err)
			}
			calls := managerPromptCalls(h)
			const wantActive = "The daemon restart interrupted an earlier turn. A newer turn started before recovery. " +
				"Check the previous work before you repeat any action.\n\nactive"
			if len(calls) != 3 || calls[1].Message != wantActive || calls[2].Message != "new manual work" {
				t.Fatalf("provider calls after refusal = %+v", calls)
			}
		})
	}
	for _, tc := range []struct {
		name string
		kind store.LineageKind
		want int32
	}{
		{"Should hide a side descendant after a temporary parent read failure", store.LineageKindSide, 0},
		{"Should warn for a public child after a temporary parent read failure", store.LineageKindRoot, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, _ := newNotifyTestManager()
				m.promptDrains = make(map[chan struct{}]struct{})
				m.resumeLifecycle.retryCtx = t.Context()
				reads := 0
				var notices atomic.Int32
				m.readSessionMeta = func(string) (store.SessionMeta, error) {
					reads++
					if reads == 1 {
						return store.SessionMeta{}, errors.New("parent unavailable")
					}
					return store.SessionMeta{ID: "parent", ProfileID: store.DefaultProfileID, WorkspaceID: "ws",
						Lineage: &store.SessionLineage{Kind: tc.kind}}, nil
				}
				m.operatorNoticeOutbox = notifyWriteStub{enqueue: func(context.Context, OperatorNotification) error {
					notices.Add(1)
					return nil
				}}
				m.notifyRestartRefusal(t.Context(), &store.SessionMeta{
					ID:          "child",
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: "ws",
					SessionType: string(SessionTypeSpawned),
					Lineage:     &store.SessionLineage{Kind: store.LineageKindSpawn, ParentSessionID: "parent"},
				}, store.SessionRestartCheckpoint{TurnID: "turn", Reason: restartDisabledReason})
				synctest.Wait()
				if notices.Load() != 0 {
					t.Fatal("warning sent before ancestry was known")
				}
				time.Sleep(defaultSubagentRecoveryRetryDelay)
				synctest.Wait()
				if got := notices.Load(); reads != 2 || got != tc.want {
					t.Fatalf("parent reads = %d, warnings = %d", reads, got)
				}
			})
		})
	}
	t.Run("Should queue manual input while an interrupted delegated child waits for its parent", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, child := interruptedRestartSession(t)
		s, db, _ := newSubagentTestService(t)
		s.runtime = managerSubagentRuntime{m: h.manager}
		row := store.SessionSubagent{
			ID: "delegation", ParentSessionID: "parent", ChildSessionID: &child.ID,
			WorkspaceID: h.workspaceID, Status: store.SubagentStatusRunning,
		}
		db.rows[row.ID] = row
		var jobs restartJobs
		filter := CheckpointResumeFilter{delegated: &jobs}
		if err := s.recoverChild(filter.WithContext(ctx), &row); err != nil || len(jobs) != 1 {
			t.Fatalf("child enrollment = %d, %v", len(jobs), err)
		}
		jobs = append(jobs, &restartJob{
			info: &Info{ID: row.ParentSessionID},
			run:  func(context.Context, *restartAttempt) error { return errors.New("parent unavailable") },
		})
		h.manager.retainRestartInputs(ctx, jobs)
		if err := jobs.run(ctx); err != nil || len(jobs) != 2 {
			t.Fatalf("pending jobs = %d, %v", len(jobs), err)
		}
		if h.manager.needsPromptAdmission(&promptRequest{target: row.ParentSessionID, turnID: "idle"}) {
			t.Fatal("an idle parent received an input hold")
		}
		result, err := h.manager.SendPrompt(ctx, child.ID, SendPromptOpts{Message: "manual work", WhenBusyQueue: true})
		if err != nil || result.Status != store.SessionPromptResultStatusQueued || len(managerPromptCalls(h)) != 1 {
			t.Fatalf("manual input while the parent retries = %+v, %v", result, err)
		}
		retryCtx, cancel := context.WithCancel(ctx)
		cancel()
		jobs.retry(retryCtx, time.Second)
		if h.manager.needsPromptAdmission(&promptRequest{target: child.ID, turnID: "after"}) {
			t.Fatal("canceled child recovery retained its input hold")
		}
	})
	t.Run("Should hold manual input past the capture timeout until the retry settles", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			m := &Manager{restartInputTimeout: time.Second}
			const id = "interrupted"
			m.reserveRestartInput(id)
			m.reserveRestartInput("unclaimed")
			job := &restartJob{info: &Info{ID: id}, run: func(_ context.Context, attempt *restartAttempt) error {
				if attempt.number == 1 {
					claim := m.claimRestartInput(id)
					if claim == nil {
						t.Error("could not claim the captured turn")
					}
					m.holdRestartJob(id, claim, attempt)
					return errors.New("temporary start failure")
				}
				return nil
			}}
			jobs := restartJobs{job}
			m.retainRestartInputs(t.Context(), jobs)
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if !m.needsPromptAdmission(&promptRequest{target: id, turnID: "before"}) ||
				m.needsPromptAdmission(&promptRequest{target: "unclaimed", turnID: "abandoned"}) {
				t.Fatal("only an enrolled session must retain its input hold")
			}
			if err := jobs.run(t.Context()); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if !m.needsPromptAdmission(&promptRequest{target: id, turnID: "during"}) {
				t.Fatal("the retry released input before settlement")
			}
			if err := jobs.run(t.Context()); err != nil {
				t.Fatal(err)
			}
			if m.needsPromptAdmission(&promptRequest{target: id, turnID: "after"}) {
				t.Fatal("the settled job retained its input hold")
			}
		})
	})
	for _, tc := range []struct {
		name        string
		readFailure bool
		attempts    int
		reason      string
	}{
		{"Should retry a final metadata read without another provider attempt", true, 3, "restart_limit_recovery_failed"},
		{"Should retry a failed refusal write without counting the last failure twice", false, 3, "restart_limit_workspace_unavailable"},
		{"Should preserve an immediate refusal after a failed write", false, 0, restartArchivedReason},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			var notices []OperatorNotification
			h, target := interruptedRestartSession(
				t,
				WithAttentionWorkspaceMuteReader(notifyMuteReader{}),
				WithOperatorNoticeOutbox(
					notifyWriteStub{enqueue: func(_ context.Context, notice OperatorNotification) error {
						notices = append(notices, notice)
						return nil
					}},
				),
			)
			m := h.manager
			h.resolver.mu.Lock()
			h.resolver.resolveErr = errors.New("temporary workspace failure")
			if tc.reason == restartArchivedReason {
				h.resolver.resolveErr = store.ErrWorkspaceArchived
			}
			h.resolver.mu.Unlock()
			jobs := restart(h, target)
			for range tc.attempts - 1 {
				if err := jobs.run(ctx); err != nil || len(jobs) != 1 {
					t.Fatalf("temporary failure lost the pending job: %v", err)
				}
			}
			open, read := m.openStore, m.readSessionMeta
			if tc.readFailure {
				m.readSessionMeta = func(string) (store.SessionMeta, error) {
					return store.SessionMeta{}, errors.New("temporary metadata failure")
				}
			} else {
				meta := readMeta(t, target.MetaPath())
				skipID := restartEventID(meta.RestartBoundary.TurnID, restartSkippedEvent)
				m.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
					recorder, err := open(ctx, owner, path)
					if err != nil {
						return nil, err
					}
					return &restartSkipFaultRecorder{EventRecorder: recorder, skipID: skipID}, nil
				}
			}
			err := jobs.run(ctx)
			m.openStore, m.readSessionMeta = open, read
			if err != nil || len(jobs) != 1 || len(notices) != 0 {
				t.Fatalf("jobs after failed reconciliation = %d, notices = %d, %v", len(jobs), len(notices), err)
			}
			h.resolver.mu.Lock()
			h.resolver.resolveErr = nil
			h.resolver.mu.Unlock()
			if err := jobs.run(ctx); err != nil || len(jobs) != 0 {
				t.Fatalf("final reconciliation = %v, pending jobs = %d", err, len(jobs))
			}
			attempts, err := m.Events(ctx, target.ID, store.EventQuery{Type: restartAttemptEvent, Limit: 5})
			if err != nil || len(attempts) != tc.attempts || len(managerPromptCalls(h)) != 1 {
				t.Fatalf("attempts = %d, prompts = %d, %v", len(attempts), len(managerPromptCalls(h)), err)
			}
			skips, err := m.Events(ctx, target.ID, store.EventQuery{Type: restartSkippedEvent, Limit: 2})
			if err != nil || len(skips) != 1 || len(notices) != 1 || notices[0].Resource != tc.reason {
				t.Fatalf("refusals = %d, notices = %+v, %v", len(skips), notices, err)
			}
			if _, held := m.restartInputsHeld.Load(target.ID); held {
				t.Fatal("the recorded refusal did not release input")
			}
		})
	}
	t.Run("Should cancel deferred child retries before draining tasks at shutdown", func(t *testing.T) {
		t.Parallel()
		m, err := NewManager(WithHomePaths(testHomePaths(t)))
		if err != nil {
			t.Fatal(err)
		}
		jobs := restartJobs{{
			info: &Info{ID: "child"},
			run:  func(context.Context, *restartAttempt) error { return errRestartDeferred },
		}}
		err = m.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{delegated: &jobs})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if err := errors.Join(err, m.Shutdown(ctx)); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should retain a pending warning after the retry delay reaches its limit", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			m, _ := newNotifyTestManager()
			m.promptDrains = make(map[chan struct{}]struct{})
			m.resumeLifecycle.retryCtx = t.Context()
			restored := time.Now().Add(3 * time.Minute)
			var delivered []OperatorNotification
			m.operatorNoticeOutbox = notifyWriteStub{
				enqueue: func(_ context.Context, notice OperatorNotification) error {
					if time.Now().Before(restored) {
						return errors.New("outbox unavailable")
					}
					delivered = append(delivered, notice)
					return nil
				},
			}
			m.notifyRestartRefusal(t.Context(), &store.SessionMeta{
				ID:          "sess-retry",
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-retry",
				SessionType: string(SessionTypeUser),
			}, store.SessionRestartCheckpoint{TurnID: "turn-retry", Reason: restartDisabledReason})
			time.Sleep(4 * time.Minute)
			synctest.Wait()
			if len(delivered) != 1 || delivered[0].SessionID != "sess-retry" {
				t.Fatalf("warnings after outbox recovery = %+v", delivered)
			}
		})
	})
	t.Run("Should retry the same warning without repeating the refusal", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var ids []string
		h, target := interruptedRestartSession(
			t,
			WithAttentionWorkspaceMuteReader(notifyMuteReader{}),
			WithOperatorNoticeOutbox(
				notifyWriteStub{enqueue: func(_ context.Context, notice OperatorNotification) error {
					ids = append(ids, notice.NotificationID)
					if len(ids) == 1 {
						return errors.New("temporary outbox failure")
					}
					return nil
				}},
			),
		)
		h.resolver.mu.Lock()
		h.resolver.resolveErr = store.ErrWorkspaceArchived
		h.resolver.mu.Unlock()
		if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		rows, err := h.manager.Events(ctx, target.ID, store.EventQuery{Type: restartSkippedEvent, Limit: 2})
		if err != nil || len(rows) != 1 || len(managerPromptCalls(h)) != 1 {
			t.Fatalf("refusals = %d, prompts = %d, error = %v", len(rows), len(managerPromptCalls(h)), err)
		}
		if len(ids) != 2 || ids[0] == "" || ids[0] != ids[1] {
			t.Fatalf("warning IDs = %v", ids)
		}
	})
	t.Run("Should keep manual input queued through the retry decision", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, target := interruptedRestartSession(t)
		h.manager.reserveRestartInput(target.ID)
		reads := 0
		h.resolver.mu.Lock()
		h.resolver.resolveHook = func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
			reads++
			if !h.manager.needsPromptAdmission(&promptRequest{target: target.ID, turnID: "manual"}) {
				t.Error("manual input bypassed admission during the retry decision")
			}
			return workspacepkg.ResolvedWorkspace{}, errors.New("temporary resolution failure")
		}
		h.resolver.mu.Unlock()
		_, err := h.manager.bootResumeAttempt(ctx, target.ID, false, &restartAttempt{number: 1})
		h.resolver.mu.Lock()
		h.resolver.resolveHook = nil
		h.resolver.mu.Unlock()
		if !restartCanRetry(err, 1) || reads < 2 {
			t.Fatalf("workspace reads = %d, retry error = %v", reads, err)
		}
		result, err := h.manager.SendPrompt(ctx, target.ID, SendPromptOpts{Message: "manual work"})
		if err != nil || result.Status != store.SessionPromptResultStatusQueued {
			t.Fatalf("manual input = %+v, %v", result, err)
		}
		resumed, err := h.manager.bootResumeAttempt(ctx, target.ID, false, &restartAttempt{number: 2})
		if err != nil || !resumed {
			t.Fatalf("retry = %t, %v", resumed, err)
		}
		waitForCondition(t, "manual input after recovery", func() bool { return len(managerPromptCalls(h)) >= 3 })
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		calls := managerPromptCalls(h)
		if len(calls) != 3 || !strings.Contains(calls[1].Message, "The daemon restarted") ||
			!strings.Contains(calls[2].Message, "manual work") {
			t.Fatalf("provider order = %+v", calls)
		}
	})
	for _, tc := range []struct {
		name         string
		workspaceErr error
		final        string
	}{
		{name: "Should recover a temporary workspace failure", workspaceErr: errors.New("temporary workspace failure")},
		{name: "Should stop when the workspace directory is absent", workspaceErr: workspacepkg.ErrWorkspaceRootMissing, final: "directory_missing"},
		{name: "Should refuse an archived workspace immediately", workspaceErr: store.ErrWorkspaceArchived, final: "archived"},
		{name: "Should retry a provider start after readiness"},
		{name: "Should report the last cause at the configured limit", final: "restart_limit_resume_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			var notices []OperatorNotification
			h, target := interruptedRestartSession(
				t,
				WithAttentionWorkspaceMuteReader(notifyMuteReader{}),
				WithOperatorNoticeOutbox(
					notifyWriteStub{enqueue: func(_ context.Context, notice OperatorNotification) error {
						notices = append(notices, notice)
						return nil
					}},
				),
			)
			h.resolver.mu.Lock()
			for ref, workspace := range h.resolver.byRef {
				workspace.Config.Session.Restart.MaxAttempts = 2
				h.resolver.byRef[ref] = workspace
			}
			h.resolver.resolveErr = tc.workspaceErr
			h.resolver.mu.Unlock()
			const secret = "secret-provider-token"
			const restartID = "rst-provider"
			db := h.manager.inputQueueStore.(*globaldb.GlobalDB)
			if tc.workspaceErr == nil {
				h.manager.SetRestartLedger(restartID, time.Time{})
				if err := db.OpenRestart(ctx, store.DaemonRestart{ID: restartID, Kind: "crash"}); err != nil {
					t.Fatal(err)
				}
				if err := db.AttachRestartInterruptions(ctx, restartID, ""); err != nil {
					t.Fatal(err)
				}
				h.driver.mu.Lock()
				h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
					return nil, errors.New(secret)
				}
				h.driver.mu.Unlock()
			}
			events := func(kind string, want int) []store.SessionEvent {
				t.Helper()
				rows, err := h.manager.Events(ctx, target.ID, store.EventQuery{Type: kind, Limit: 4})
				if err != nil || len(rows) != want {
					t.Fatalf("%s events = %d, %v, want %d", kind, len(rows), err, want)
				}
				for _, row := range rows {
					if strings.Contains(row.Content, secret) {
						t.Fatal("restart event leaked the provider error")
					}
				}
				return rows
			}
			afterReady, err := h.manager.ResumeInterruptedSessionsForBoot(ctx, CheckpointResumeFilter{})
			if err != nil {
				t.Fatal(err)
			}
			if tc.workspaceErr == nil {
				events(restartAttemptFailedEvent, 1)
				assertProviderRecovery(t, h.manager, db, target.ID, restartID, store.InterruptionHeld)
			}
			permanent := tc.workspaceErr != nil && tc.final != ""
			if !permanent {
				events(restartSkippedEvent, 0)
				events(restartAttemptEvent, 1)
				if len(notices) != 0 {
					t.Fatal("temporary failure requested operator attention")
				}
			}
			clearFault := func() {
				h.resolver.mu.Lock()
				h.resolver.resolveErr = nil
				h.resolver.mu.Unlock()
				h.driver.mu.Lock()
				h.driver.startHook = nil
				h.driver.mu.Unlock()
			}
			if tc.final == "" {
				if _, held := h.manager.restartInputsHeld.Load(target.ID); !held {
					t.Fatal("input was released before the retry")
				}
				clearFault()
			}
			afterReady(ctx)
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.workspaceErr == nil {
				want := store.InterruptionContinued
				if tc.final != "" {
					want = store.InterruptionNeedsYou
				}
				assertProviderRecovery(t, h.manager, db, target.ID, restartID, want)
			}
			if tc.final == "" {
				events(restartAttemptEvent, 2)
				events(restartResumedEvent, 1)
				events(restartSkippedEvent, 0)
				if len(managerPromptCalls(h)) != 2 || len(notices) != 0 {
					t.Fatal("expected one continuation and no warning")
				}
				return
			}
			if permanent {
				events(restartAttemptEvent, 0)
			} else {
				events(restartAttemptEvent, 2)
				events(restartAttemptFailedEvent, 2)
			}
			checkpoint, err := decodeRestartCheckpoint(events(restartSkippedEvent, 1)[0])
			if err != nil || checkpoint.Reason != tc.final {
				t.Fatalf("reason = %q, %v", checkpoint.Reason, err)
			}
			clearFault()
			if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
				t.Fatal(err)
			}
			if len(notices) != 1 || notices[0].SessionID != target.ID || notices[0].Action != "review_restart" ||
				notices[0].Resource != tc.final {
				t.Fatalf("restart notices = %+v", notices)
			}
			result, err := h.manager.SendPrompt(ctx, target.ID, SendPromptOpts{Message: "continue manually"})
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, result.Events)
			if calls := managerPromptCalls(
				h,
			); len(calls) != 2 ||
				!strings.Contains(calls[1].Message, "continue manually") {
				t.Fatalf("unexpected provider calls: %+v", calls)
			}
		})
	}
}
