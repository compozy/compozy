package session

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	atlasmigrate "ariga.io/atlas/sql/migrate"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/procutil"
	skillspkg "github.com/compozy/compozy/internal/skills"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func newSubagentRestartParent(t *testing.T, cause StopCause) (*deriveHarness, *Session, SubagentService) {
	t.Helper()
	h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option { return WithSessionInputQueueStore(db) })
	parent := createSession(t, h.harness)
	t.Cleanup(func() { reportSessionStop(t, h.harness, parent.ID) })
	stream, err := h.manager.Prompt(t.Context(), parent.ID, "wait for the result")
	if err != nil {
		t.Fatal(err)
	}
	collectEvents(t, stream)
	if err := h.manager.StopWithCause(t.Context(), parent.ID, cause, "test stop"); err != nil {
		t.Fatal(err)
	}
	service, err := NewSubagentService(h.db, h.manager)
	if err != nil {
		t.Fatal(err)
	}
	h.manager.SetSubagentService(service)
	return h, parent, service
}

func reserveRestartDelegate(t *testing.T, h *deriveHarness, parent string) store.SessionSubagent {
	t.Helper()
	row, _, err := h.db.ReserveSubagent(t.Context(), &store.SessionSubagent{
		ID: "sub-waiting", WorkspaceID: h.workspaceID, ParentSessionID: parent, ParentTurnID: "turn",
		Origin: store.SubagentOriginDelegated, IdempotencyKey: "delegate", RequestFingerprint: "task",
		Title: "Review", Depth: 1, WakePolicy: store.SubagentWakePolicyAlways,
	})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// Invariant: restart recovery admits one continuation per interrupted turn and honors explicit stops and opt-out.
// Owner: session manager; canonical resume suite. The ACP boundary is fake; checkpoints and admissions use SQLite.
func TestResumeInterruptedSession(t *testing.T) {
	t.Parallel()
	t.Run("Should classify restart failures without commands or private paths", func(t *testing.T) {
		t.Parallel()
		provider := telemetry.ProviderError(errors.New("private-provider-command --private-argument"))
		storage := &fs.PathError{Op: "read", Path: "/private-session", Err: fs.ErrPermission}
		refusal := errors.Join(provider, &restartRefusal{reason: restartDisabledReason})
		if !errors.Is(refusal, ErrRestartContinuationSkipped) {
			t.Fatal("lost the restart refusal")
		}
		for _, tc := range []struct {
			err           error
			class, reason string
		}{
			{provider, telemetry.ErrorProvider, ""},
			{storage, telemetry.ErrorPermissionDenied, ""},
			{refusal, telemetry.ErrorProvider, restartDisabledReason},
			{ErrMonitorOwnerStopped, telemetry.ErrorInternal, ""},
			{ErrRestartContinuationSkipped, telemetry.ErrorInternal, ""},
			{&restartRefusal{reason: provider.Error()}, telemetry.ErrorInternal, ""},
		} {
			logs := newCaptureLogHandler()
			manager := &Manager{logger: slog.New(logs)}
			manager.warnRestartFailure(t.Context(), "session-a", tc.err)
			record, found := logs.FindByMessage("session: restart continuation unavailable")
			reason, hasReason := record.Attrs["reason"]
			if !found || record.Level != slog.LevelWarn || record.Attrs["session_id"] != "session-a" ||
				record.Attrs["error_type"] != tc.class || reason != tc.reason || hasReason != (tc.reason != "") ||
				strings.Contains(fmt.Sprint(record.Attrs), "private") {
				t.Fatalf("restart warning = %+v, want class %q and reason %q", record, tc.class, tc.reason)
			}
		}
	})
	t.Run("Should recover only the interrupted Act turn after provider startup fails", testInterruptedActResume)
	t.Run(
		"Should deliver a held continuation and a child message once after two shutdowns",
		testQueuedChildContinuation,
	)
	t.Run("Should preserve a failed stop after child restart refusal", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		meta := store.SessionMeta{ID: "child"}
		refusal := &MonitorOwnerIneligibleError{Reason: restartInstanceInactiveReason}
		stopErr := errors.New("stop failed")
		err := h.manager.childRestartResult(t.Context(), &meta, errors.Join(refusal, stopErr))
		if !errors.Is(err, stopErr) {
			t.Fatalf("lost child cleanup failure: %v", err)
		}
	})
	for _, tc := range []struct {
		name    string
		refusal string
		prior   bool
	}{
		{name: "Should deliver the first queued prompt once after a worker shutdown"},
		{name: "Should explain a disabled worker restart once", refusal: restartDisabledReason},
		{name: "Should preserve a completed prompt after a restart refusal", refusal: restartDisabledReason, prior: true},
		{name: "Should report an idle worker refusal until the policy is restored", refusal: "permissions_changed", prior: true},
		{name: "Should keep an expired worker stopped before its first prompt", refusal: sessionStateExpired},
		{name: "Should report a required parent refusal until the parent resumes", refusal: "maintenance_command", prior: true},
		{name: "Should report a user stop until the required parent resumes", refusal: restartParentStoppedReason},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testQueuedWorkerPrompt(t, tc.refusal, tc.prior)
		})
	}
	t.Run("Should report an operator wait only after boot skips the interrupted child turn", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, parent, _ := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		stream, err := h.manager.Prompt(ctx, child.ID, "record the child binding")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		meta := readMeta(t, child.MetaPath())
		if meta.RestartBoundary == nil {
			t.Fatal("missing child restart binding")
		}
		checkpoint := *meta.RestartBoundary
		checkpoint.Reason = "pending_interaction"
		if err := h.manager.appendRestartEvent(
			ctx,
			&meta,
			restartInterruptedEvent,
			checkpoint,
			"interrupted",
		); err != nil {
			t.Fatal(err)
		}
		opts := SendPromptOpts{
			Message: "retained", MessageID: "retained", IdempotencyKey: "retained",
			Origin: acp.ExtensionPromptOrigin("swarm"),
		}
		pending, err := h.manager.SendPrompt(ctx, child.ID, opts)
		if err != nil || pending.Status != store.SessionPromptResultStatusQueued ||
			pending.Outcome().WaitingForOperator {
			t.Fatalf("receipt before recovery = %+v, %v", pending, err)
		}
		_, err = h.manager.resumeRestartCheckpoint(ctx, child.ID, &meta, checkpoint)
		if !errors.Is(err, ErrRestartContinuationSkipped) {
			t.Fatalf("expected skipped continuation, got %v", err)
		}
		replayed, err := h.manager.SendPrompt(ctx, child.ID, opts)
		if err != nil || !replayed.Replayed || replayed.QueueEntryID != pending.QueueEntryID ||
			!replayed.Outcome().WaitingForOperator || replayed.Outcome().StopReason != string(store.StopShutdown) {
			t.Fatalf("receipt after skipped recovery = %+v, %v", replayed, err)
		}
	})
	t.Run("Should hold child messages until checkout recovery permits the child and its parent", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, parent, _ := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		result, err := h.manager.SendPrompt(ctx, child.ID, SendPromptOpts{
			Message: "retained", MessageID: "retained", IdempotencyKey: "retained",
			Origin: acp.ExtensionPromptOrigin("swarm"),
		})
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
			return nil, errors.New("restart attempted before checkout recovery")
		})
		for _, filter := range []*CheckpointResumeFilter{
			nil, NewCheckpointResumeFilter(child.ID), NewCheckpointResumeFilter(parent.ID),
		} {
			h.manager.actRestartFilter.Store(filter)
			if err := h.manager.ReleaseInstanceChildInputs(ctx, child.ID); err != nil {
				t.Fatal(err)
			}
			entries, err := h.manager.ListPendingInputs(ctx, child.ID)
			if err != nil || len(entries) != 1 || entries[0].ID != result.QueueEntryID {
				t.Fatalf("pending checkout recovery = %+v, %v", entries, err)
			}
		}
	})
	// Invariant: an idle instance main reopens once without replay; a refused binding records its
	// cause, while ordinary idle sessions and explicit stops remain stopped. Owner: restart recovery.
	for _, tc := range []struct {
		name                                   string
		instance, disabled, explicit, wantLive bool
		blocked, independent                   bool
	}{
		{name: "Should reopen an idle instance main without replaying its completed turn", instance: true, wantLive: true},
		{name: "Should keep an overlapping checkout stopped", instance: true, blocked: true},
		{name: "Should reopen a disjoint checkout after a recovery failure", instance: true, independent: true, wantLive: true},
		{name: "Should record why an idle instance main cannot resume", instance: true, disabled: true},
		{name: "Should preserve an explicit idle instance stop", instance: true, explicit: true},
		{name: "Should preserve an explicit idle instance stop in a blocked checkout", instance: true, explicit: true, blocked: true},
		{name: "Should explain why an ordinary idle session has no continuation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := openManagerInputQueueStore(t)
			logs := newCaptureLogHandler()
			h := newHarness(t, WithSessionCatalog(db), WithSessionInputQueueStore(db),
				WithSessionPromptAdmissionStore(db), WithLogger(slog.New(logs)),
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}))
			registerManagerInputQueueWorkspace(t, db, h)
			main := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, main.ID) })
			stream, err := h.manager.Prompt(t.Context(), main.ID, "finish this turn")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			if tc.instance {
				if _, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
					ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: main.AgentName,
					PermissionCeiling: "{}", CreatedByKind: "human",
				}, main.ID, 10); err != nil {
					t.Fatal(err)
				}
			}
			cause := CauseShutdown
			if tc.explicit {
				cause = CauseUserRequested
			}
			if err := h.manager.StopWithCause(t.Context(), main.ID, cause, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if tc.disabled {
				h.resolver.mu.Lock()
				workspace := h.resolver.byRef[h.workspaceID]
				workspace.Config.Session.Restart.AutoContinue = false
				h.resolver.byRef[h.workspaceID] = workspace
				h.resolver.mu.Unlock()
			}
			filter := NewCheckpointResumeFilter()
			if tc.blocked {
				filter.blockCheckout(filepath.Join(main.CWD, "nested"), main.ID)
			}
			if tc.independent {
				filter.blockCheckout(t.TempDir(), main.ID)
			}
			for range 2 {
				if err := h.manager.ResumeInterruptedSessions(t.Context(), *filter); err != nil {
					t.Fatal(err)
				}
			}
			wantPending := (tc.blocked && !tc.explicit) || tc.disabled
			if filter.ResumePending(main.ID) != wantPending || filter.ResumePending("other") {
				t.Fatalf("Unexpected recovery state for %s", main.ID)
			}
			_, live := h.manager.Get(main.ID)
			if live != tc.wantLive || len(managerPromptCalls(h)) != 1 {
				t.Fatalf(
					"live=%t prompts=%d; want live=%t with no replay",
					live,
					len(managerPromptCalls(h)),
					tc.wantLive,
				)
			}
			if tc.disabled {
				record, found := logs.FindByMessage("session: restart continuation unavailable")
				if !found || record.Attrs["reason"] != restartDisabledReason || record.Attrs["error_type"] == "" ||
					record.Attrs["session_id"] != main.ID {
					t.Fatalf("missing boot refusal cause: %+v", logs.Records())
				}
				rows, err := h.manager.Events(t.Context(), main.ID, store.EventQuery{Type: restartSkippedEvent})
				if err != nil || len(rows) != 1 {
					t.Fatalf("restart refusal events=%d: %v", len(rows), err)
				}
				checkpoint, err := decodeRestartCheckpoint(rows[0])
				if err != nil || checkpoint.Reason != "disabled" {
					t.Fatalf("restart refusal=%+v: %v", checkpoint, err)
				}
			} else if !tc.instance {
				record, found := logs.FindByMessage("session: restart continuation skipped")
				if !found || record.Attrs["reason"] != "no_pending_interruption" {
					t.Fatalf("missing idle recovery explanation: %+v", logs.Records())
				}
			}
		})
	}
	t.Run("Should preserve a pause committed while the unbound main reopens", func(t *testing.T) {
		t.Parallel()
		db := openManagerInputQueueStore(t)
		var instanceID string
		dispatcher := &spyHookDispatcher{
			dispatchSessionPreResumeFn: func(
				ctx context.Context, payload hookspkg.SessionPreResumePayload,
			) (hookspkg.SessionPreResumePayload, error) {
				_, err := db.Instances().Pause(ctx, instanceID, "manual")
				return payload, err
			},
		}
		h := newHarness(t, WithSessionCatalog(db), WithEventLedger(db), WithHookSet(fullHookSet(dispatcher)))
		registerManagerInputQueueWorkspace(t, db, h)
		main, err := h.manager.CreateAccepted(t.Context(), new(CreateAcceptedOpts{Session: CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID,
		}}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, main.ID) })
		instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: main.AgentName,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, main.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		instanceID = instance.ID
		h.manager.SetInstanceCeilingReader(func(ctx context.Context, id, _ string) (*InstanceCeiling, error) {
			if id != main.ID {
				return nil, nil
			}
			current, err := db.Instances().Get(ctx, instanceID)
			if err != nil {
				return nil, err
			}
			return &InstanceCeiling{Main: true, ActiveMain: current.State == "active"}, nil
		})
		if err := h.manager.StopWithCause(t.Context(), main.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
			t.Fatal(err)
		}
		info, err := h.manager.Status(t.Context(), main.ID)
		if err != nil || info.State != StateStopped || info.StopReason != store.StopShutdown {
			t.Fatalf("main after a pause during recovery = %+v, %v", info, err)
		}
		rows, err := h.manager.Events(t.Context(), main.ID, store.EventQuery{Type: restartSkippedEvent})
		if err != nil || len(rows) != 1 {
			t.Fatalf("restart refusal = %+v, %v", rows, err)
		}
		checkpoint, err := decodeRestartCheckpoint(rows[0])
		if err != nil || checkpoint.Reason != restartInstanceInactiveReason {
			t.Fatalf("restart refusal reason = %q, %v", checkpoint.Reason, err)
		}
	})
	t.Run("Should preserve an explicit stop newer than the restart snapshot", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		main, err := h.manager.CreateAccepted(t.Context(), new(CreateAcceptedOpts{Session: CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID,
		}}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, main.ID) })
		h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
			return &InstanceCeiling{Main: true, ActiveMain: true}, nil
		})
		if err := h.manager.StopWithCause(t.Context(), main.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		shutdown, err := h.manager.readMetaWithContext(t.Context(), main.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Resume(t.Context(), main.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), main.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.resumeUnboundInstanceAfterRestart(
			t.Context(),
			&shutdown,
			resumeIdleInstanceMain,
		); !errors.Is(
			err,
			ErrMonitorOwnerStopped,
		) {
			t.Fatalf("restart with stale shutdown metadata = %v, want explicit-stop refusal", err)
		}
		info, err := h.manager.Status(t.Context(), main.ID)
		if err != nil || info.State != StateStopped || info.StopReason != store.StopUserCanceled {
			t.Fatalf("main after explicit stop = %+v, %v", info, err)
		}
	})
	t.Run("Should open only the histories that can hold an interrupted turn", func(t *testing.T) {
		t.Parallel()
		var mu sync.Mutex
		opened := make(map[string]int)
		h := newHarness(t, WithQueryStore(
			func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
				mu.Lock()
				opened[owner.SessionID]++
				mu.Unlock()
				return sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
			},
		))
		proven, unproven := createSession(t, h), createSession(t, h)
		for _, id := range []string{proven.ID, unproven.ID} {
			t.Cleanup(func() { reportSessionStop(t, h, id) })
			if err := h.manager.StopWithCause(t.Context(), id, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if settled, err := h.manager.RestartInterruptionSettled(t.Context(), id); err != nil || !settled {
				t.Fatalf("RestartInterruptionSettled(idle) = %t, %v, want settled", settled, err)
			}
		}
		mu.Lock()
		clear(opened)
		mu.Unlock()
		filter := NewCheckpointResumeFilter().WithSettledRestarts(func(id string) bool { return id == proven.ID })
		if err := h.manager.ResumeInterruptedSessions(t.Context(), filter); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if opened[proven.ID] != 0 || opened[unproven.ID] == 0 {
			t.Fatalf("history opens = %v, want only the session without proof", opened)
		}
	})
	for _, tc := range []struct {
		name                                                     string
		wake                                                     string
		userStop, renamedAfterStop, archived, paused, wantResume bool
	}{
		{name: "Should reopen an idle parent with an unfinished delegate", wantResume: true},
		{name: "Should reopen a parent with an open wake before input admission", wake: store.SubagentWakeStateOpen, wantResume: true},
		{name: "Should reopen a parent with a dispatched wake", wake: store.SubagentWakeStateDispatched, wantResume: true},
		{name: "Should leave a parent with a settled wake stopped", wake: store.SubagentWakeStateSettled},
		{name: "Should respect an explicit stop while a delegate runs", userStop: true},
		{name: "Should keep an idle parent stopped after a rename past the operator stop", renamedAfterStop: true},
		{name: "Should leave an archived parent stopped while a delegate runs", archived: true},
		{name: "Should leave a paused parent stopped while a delegate runs", paused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			cause := CauseShutdown
			if tc.userStop {
				cause = CauseUserRequested
			}
			h, parent, _ := newSubagentRestartParent(t, cause)
			if tc.renamedAfterStop {
				cutoff := h.manager.now()
				if _, err := h.manager.Rename(ctx, h.workspaceID, parent.ID, "Review after restart"); err != nil {
					t.Fatal(err)
				}
				h.manager.SetRestartPolicy(h.manager.now(), cutoff, false)
			}
			row := reserveRestartDelegate(t, h, parent.ID)
			if tc.wake != "" {
				if _, _, err := h.db.FinalizeSubagent(ctx, store.SubagentFinalize{
					ID: row.ID, Status: store.SubagentStatusCompleted,
				}); err != nil {
					t.Fatal(err)
				}
				wake, err := h.db.OpenOrJoinWake(ctx, parent.ID, []string{row.ID}, "wake")
				if err != nil {
					t.Fatal(err)
				}
				switch tc.wake {
				case store.SubagentWakeStateDispatched:
					if err := h.db.MarkWakeDispatched(ctx, wake.WakeMessageID); err != nil {
						t.Fatal(err)
					}
				case store.SubagentWakeStateSettled:
					if _, err := h.db.SettleWake(ctx, wake.WakeMessageID, false); err != nil {
						t.Fatal(err)
					}
				}
			}
			if tc.archived {
				if _, err := h.db.SetSessionArchived(ctx, h.workspaceID, parent.ID, true); err != nil {
					t.Fatal(err)
				}
			}
			if tc.paused {
				h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
					return &InstanceCeiling{Main: true}, nil
				})
			}
			filter := NewCheckpointResumeFilter().WithSettledRestarts(func(string) bool { return true })
			if err := h.manager.ResumeInterruptedSessions(ctx, filter); err != nil {
				t.Fatal(err)
			}
			_, live := h.manager.Get(parent.ID)
			if live != tc.wantResume || len(h.promptMessages()) != 1 {
				t.Fatalf("parent live = %t, prompts = %v", live, h.promptMessages())
			}
		})
	}
	t.Run("Should leave an idle parent stopped when its idle worker has no continuation", func(t *testing.T) {
		t.Parallel()
		db := openManagerInputQueueStore(t)
		opts := []Option{WithSessionCatalog(db), WithSessionInputQueueStore(db),
			WithSessionPromptAdmissionStore(db)}
		h := newHarness(t, opts...)
		registerManagerInputQueueWorkspace(t, db, h)
		parent := createSession(t, h)
		stream, err := h.manager.Prompt(t.Context(), parent.ID, "finished work")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		child, err := h.manager.Spawn(t.Context(), &SpawnOpts{ParentSessionID: parent.ID,
			AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.StopWithCause(t.Context(), child.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.StopWithCause(t.Context(), parent.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		h.manager = newManagerWithHarness(t, h, opts...)
		t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
		starts := len(h.driver.startCalls)
		for range 2 {
			if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
				t.Fatal(err)
			}
			if len(h.driver.startCalls) != starts {
				t.Fatal("idle worker reopened a parent without pending work")
			}
		}
	})
	for _, tc := range []struct {
		name          string
		restart       bool
		disabled      bool
		changed       string
		interaction   string
		queued        bool
		maintenance   bool
		permissions   compozyconfig.PermissionMode
		batched       bool
		completed     bool
		canceled      bool
		cancelRace    bool
		instance      string
		wantResume    bool
		spawned       bool
		expired       bool
		parentStop    bool
		userStop      bool
		archived      bool
		noParent      bool
		independent   bool
		budget        bool
		idleParent    bool
		blockedParent bool
	}{
		{name: "Should continue a spawned worker after restart", restart: true, spawned: true, wantResume: true},
		{
			name:    "Should retain an interrupted worker until its parent checkout recovers",
			restart: true, spawned: true, idleParent: true, blockedParent: true, wantResume: true,
		},
		{name: "Should reopen an idle shutdown parent before its worker", restart: true, spawned: true, idleParent: true, wantResume: true},
		{name: "Should leave an idle parent stopped when its worker completed during drain", restart: true, spawned: true, idleParent: true, completed: true},
		{name: "Should leave an idle parent stopped when its worker exhausted its budget", restart: true, spawned: true, idleParent: true, budget: true},
		{name: "Should keep an expired worker stopped", restart: true, spawned: true, expired: true},
		{name: "Should keep an archived worker stopped", restart: true, spawned: true, archived: true},
		{name: "Should keep a worker stopped when its auto-stop parent is missing", restart: true, spawned: true, noParent: true},
		{name: "Should continue an independent worker without its parent", restart: true, spawned: true, noParent: true, independent: true, wantResume: true},
		{name: "Should respect an exhausted child budget", restart: true, spawned: true, budget: true},
		{name: "Should keep a worker stopped when its auto-stop parent stopped", restart: true, spawned: true, parentStop: true},
		{name: "Should keep an explicitly stopped worker stopped", restart: true, spawned: true, userStop: true},
		{name: "Should resume an interrupted turn exactly once", restart: true, wantResume: true},
		{name: "Should preserve explicit permission overrides", restart: true, wantResume: true, permissions: compozyconfig.PermissionModeApproveReads},
		{name: "Should preserve policy checks after a later batched input", restart: true, changed: "policy", batched: true},
		{name: "Should drain queued inputs after continuation in their original order", restart: true, wantResume: true, queued: true},
		{name: "Should never repeat an interrupted maintenance command", restart: true, maintenance: true},
		{name: "Should never resume an explicit daemon stop"},
		{name: "Should honor automatic continuation opt-out", restart: true, disabled: true},
		{name: "Should refuse a changed tool policy", restart: true, changed: "policy"},
		{name: "Should refuse a changed provider command", restart: true, changed: "route"},
		{name: "Should require a new permission decision", restart: true, interaction: store.PendingInteractionKindPermission, wantResume: true},
		{name: "Should require a new clarification answer", restart: true, interaction: store.PendingInteractionKindClarify},
		{name: "Should not continue a turn that completed during drain", restart: true, completed: true},
		{name: "Should not continue a turn the user canceled during shutdown", restart: true, canceled: true},
		{name: "Should not continue a turn canceled before the shutdown scan captured it", restart: true, cancelRace: true},
		{name: "Should hold a paused instance continuation until resume", restart: true, instance: "paused", wantResume: true},
		{name: "Should count an active instance continuation once", restart: true, instance: "active", wantResume: true},
		{name: "Should not reopen a blocked instance as idle on the next recovery", restart: true,
			instance: "active", interaction: store.PendingInteractionKindClarify},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			admissions := openManagerInputQueueStore(t)
			h := newHarness(
				t,
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
				WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace),
				WithSessionPromptAdmissionStore(admissions),
				WithSessionInputQueueStore(admissions),
			)
			registerManagerInputQueueWorkspace(t, admissions, h)
			target, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "coder", Name: "session",
				Workspace: h.workspaceID, Permissions: tc.permissions}))
			if err != nil {
				t.Fatal(err)
			}
			var parent *Session
			if tc.spawned {
				parent = target
				if tc.budget {
					parent.Lineage.SpawnBudget.MaxChildren = 1
				}
				if tc.idleParent {
					registerManagerInputQueueSession(t, admissions, h, parent)
					stream, err := h.manager.Prompt(t.Context(), parent.ID, "wait for the worker")
					if err != nil {
						t.Fatal(err)
					}
					collectEvents(t, stream)
				}
				t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
				target, err = h.manager.Spawn(t.Context(), &SpawnOpts{ParentSessionID: parent.ID,
					AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true})
				if err != nil {
					t.Fatal(err)
				}
			}
			registerManagerInputQueueSession(t, admissions, h, target)
			if tc.interaction != "" {
				h.manager.attentionStore = admissions
			}
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			instanceID := ""
			if tc.instance != "" {
				instance, err := admissions.Instances().Adopt(t.Context(), agentinstance.Instance{
					ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: target.AgentName,
					PermissionCeiling: "{}", CreatedByKind: "human",
				}, target.ID, 10)
				if err != nil {
					t.Fatal(err)
				}
				instanceID = instance.ID
			}
			source := make(chan acp.AgentEvent)
			closeSource := sync.OnceFunc(func() { close(source) })
			h.driver.promptHook = func(proc *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				closeRestartPromptWhenProcessExits(t, proc, closeSource)
				return source, nil
			}
			opts := PromptOpts{Message: "finish the work"}
			if tc.maintenance {
				opts.Delivery = PromptDeliveryMaintenance
			}
			stream, err := h.manager.PromptWithOpts(t.Context(), target.ID, opts)
			if err != nil {
				t.Fatal(err)
			}
			originalACP := target.Info().ACPSessionID
			if tc.queued {
				for index, text := range []string{"first follow-up", "second follow-up"} {
					if _, _, err := admissions.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
						ID: fmt.Sprintf("restart-follow-up-%d", index), SessionID: target.ID, Text: text,
						QueueCap: 3, Now: h.manager.now().Add(time.Duration(index) * time.Millisecond),
					}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if tc.interaction != "" {
				if _, err := admissions.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
					InteractionID: "restart-decision", SessionID: target.ID, Kind: tc.interaction,
					ProviderRequestID: "provider-decision", TurnID: target.CurrentTurnID(),
					Title: "Review this action", CreatedAt: h.manager.now(),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.batched {
				if err := h.manager.recordEvent(t.Context(), target, acp.AgentEvent{
					Type:      acp.EventTypeUserMessage,
					TurnID:    target.CurrentTurnID(),
					Text:      "batched follower",
					Timestamp: h.manager.now(),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.instance == "paused" {
				if _, err := admissions.Instances().Pause(t.Context(), instanceID, "manual"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.cancelRace {
				// The cancellation lands after the scan passed its cancellation check but
				// before it wrote the interruption.
				h.manager.markDaemonShutdown(true)
				if err := h.manager.CancelTurn(t.Context(), target.ID, "", CauseUserRequested); err != nil {
					t.Fatal(err)
				}
				meta := target.Meta()
				if err := h.manager.captureRestartInterruption(t.Context(), &meta, ""); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.PrepareDaemonShutdown(t.Context(), tc.restart); err != nil {
				t.Fatal(err)
			}
			if tc.canceled {
				if err := h.manager.CancelTurn(t.Context(), target.ID, "", CauseUserRequested); err != nil {
					t.Fatal(err)
				}
			}
			if tc.completed {
				source <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
				closeSource()
				collectEvents(t, stream)
			}
			cause := CauseShutdown
			if tc.userStop {
				cause = CauseUserRequested
			}
			if err := h.manager.StopWithCause(t.Context(), target.ID, cause, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if !tc.completed {
				collectEvents(t, stream)
			}
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			var approved atomic.Int32
			if tc.interaction == store.PendingInteractionKindPermission {
				requestFreshPermission(t, h, &approved)
			}
			if tc.disabled || tc.changed != "" {
				h.resolver.mu.Lock()
				for key, workspace := range h.resolver.byRef {
					workspace.Config.Session.Restart.AutoContinue = !tc.disabled
					if tc.changed == "policy" {
						for i := range workspace.Agents {
							workspace.Agents[i].DenyTools = []string{"compozy__terminal_exec"}
						}
					}
					if tc.changed == "route" {
						provider := workspace.Config.Providers["claude"]
						provider.Command = "changed-acp-command"
						workspace.Config.Providers["claude"] = provider
					}
					h.resolver.byRef[key] = workspace
				}
				h.resolver.mu.Unlock()
			}
			infos, err := h.manager.ListAll(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.CaptureRestartInterruptions(t.Context(), infos); err != nil {
				t.Fatal(err)
			}
			simulateDaemonRestart(h.manager)
			if tc.expired {
				meta := readMeta(t, target.MetaPath())
				meta.Lineage.TTLExpiresAt = new(h.manager.now().Add(-time.Hour))
				if err := store.WriteSessionMeta(target.MetaPath(), &meta); err != nil {
					t.Fatal(err)
				}
			}
			if tc.noParent {
				meta := readMeta(t, target.MetaPath())
				meta.Lineage.ParentSessionID = "missing-parent"
				meta.Lineage.AutoStopOnParent = !tc.independent
				if err := store.WriteSessionMeta(target.MetaPath(), &meta); err != nil {
					t.Fatal(err)
				}
			}
			if tc.archived {
				info, err := h.manager.Status(t.Context(), target.ID)
				if err != nil {
					t.Fatal(err)
				}
				if err := admissions.RegisterSession(
					t.Context(),
					new(sessionCatalogInfoFromRuntime(info)),
				); err != nil {
					t.Fatal(err)
				}
				h.manager.sessionCatalog = admissions
				t.Cleanup(func() { h.manager.sessionCatalog = nil })
				if _, err := h.manager.Archive(t.Context(), h.workspaceID, target.ID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.budget {
				sibling, err := h.manager.Spawn(t.Context(), &SpawnOpts{ParentSessionID: parent.ID,
					AgentName: "coder", TTL: time.Hour})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { reportSessionStop(t, h, sibling.ID) })
			}
			if tc.idleParent {
				if err := h.manager.StopWithCause(t.Context(), parent.ID, CauseShutdown, "daemon restart"); err != nil {
					t.Fatal(err)
				}
			}
			if tc.parentStop {
				if err := h.manager.Stop(t.Context(), parent.ID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.blockedParent {
				// Only the parent belongs to the blocked checkout.
				blocked := NewCheckpointResumeFilter(parent.ID)
				if err := h.manager.ResumeInterruptedSessions(t.Context(), *blocked); err != nil {
					t.Fatal(err)
				}
				meta := readMeta(t, target.MetaPath())
				if _, pending, err := h.manager.pendingRestartCheckpoint(t.Context(), &meta); err != nil || !pending {
					t.Fatalf("worker interruption after parent deferral = %t, %v", pending, err)
				}
			}
			if tc.wantResume {
				if settled, err := h.manager.RestartInterruptionSettled(t.Context(), target.ID); err != nil || settled {
					t.Fatalf("interruption settled before recovery = %t, %v, want pending", settled, err)
				}
			}
			starts := len(h.driver.startCalls)
			var resumed bool
			switch {
			case tc.instance != "":
				h.manager.sessionCatalog = admissions
				err = h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{})
				_, resumed = h.manager.Get(target.ID)
				if err == nil && !tc.wantResume {
					err = h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{})
					_, resumed = h.manager.Get(target.ID)
				}
			case tc.spawned && (tc.wantResume || tc.idleParent):
				err = h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{})
				_, resumed = h.manager.Get(target.ID)
			default:
				resumed, err = h.manager.ResumeInterruptedSession(t.Context(), target.ID)
			}
			if err != nil && !errors.Is(err, ErrRestartContinuationSkipped) {
				t.Fatal(err)
			}
			if resumed != tc.wantResume {
				t.Fatalf("resumed = %t, want %t; error %v", resumed, tc.wantResume, err)
			}
			if tc.idleParent && !tc.wantResume && len(h.driver.startCalls) != starts {
				t.Fatal("refused worker reopened its idle parent")
			}
			if resumed {
				if got := h.driver.startCalls[len(h.driver.startCalls)-1].ResumeSessionID; got != originalACP {
					t.Fatalf("resumed ACP = %q, want %q", got, originalACP)
				}
			}
			if repeated, err := h.manager.ResumeInterruptedSession(t.Context(), target.ID); err != nil || repeated {
				t.Fatalf("repeated recovery = %t, %v", repeated, err)
			}
			if tc.wantResume {
				if settled, err := h.manager.RestartInterruptionSettled(
					t.Context(),
					target.ID,
				); err != nil ||
					!settled {
					t.Fatalf("interruption settled after recovery = %t, %v, want settled", settled, err)
				}
			}
			if tc.interaction == store.PendingInteractionKindPermission {
				assertRestartPermission(t, h, target.ID, &approved)
			}
			if tc.instance != "" && tc.wantResume {
				assertInstanceRestartContinuation(t, h, admissions, target.ID, instanceID, tc.instance == "paused")
			}
			if tc.queued {
				waitForCondition(
					t,
					"ordered restart follow-ups",
					func() bool { return len(managerPromptCalls(h)) == 4 },
				)
				if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
					t.Fatal(err)
				}
				calls := managerPromptCalls(h)
				origin, _, request, err := h.manager.DeliveryRequest(t.Context(), target.ID, calls[1].TurnID)
				if err != nil || origin != target.ID || request != "finish the work" {
					t.Fatalf("original request for continuation = %q, %q, %v", origin, request, err)
				}
				for index, text := range []string{"The daemon restarted", "first follow-up", "second follow-up"} {
					if !strings.Contains(calls[index+1].Message, text) {
						t.Fatalf("prompt %d = %q, want %q", index+1, calls[index+1].Message, text)
					}
				}
			}
			h.driver.mu.Lock()
			prompts := len(h.driver.promptCalls)
			h.driver.mu.Unlock()
			want := 1
			if tc.idleParent {
				want++
			}
			if tc.wantResume {
				want++
			}
			if tc.queued {
				want += 2
			}
			if prompts != want {
				t.Fatalf("provider prompts = %d, want %d", prompts, want)
			}
		})
	}
}

// Invariant: cancellation survives transient skip failures and never waits for skip persistence.
// Owner: session manager; canonical restart recovery suite with real SQLite and an I/O fault wrapper.
func TestDaemonShutdownResumeSkip(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		query bool
		slow  bool
	}{
		{name: "Should retry a failed skip append"},
		{name: "Should retry a failed skip query", query: true},
		{name: "Should cancel and quiesce without waiting for a slow skip append", slow: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			target := createSession(t, h)
			source := make(chan acp.AgentEvent)
			closeSource := sync.OnceFunc(func() { close(source) })
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				return source, nil
			}
			h.driver.cancelHook = func(*fakeProcess) error { closeSource(); return nil }
			stream, err := h.manager.Prompt(t.Context(), target.ID, "work until canceled")
			if err != nil {
				t.Fatal(err)
			}
			turnID := target.CurrentTurnID()
			if err := h.manager.PrepareDaemonShutdown(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			fault := &restartSkipFaultRecorder{EventRecorder: target.recorderHandle(),
				query: tc.query, slow: tc.slow, entered: make(chan struct{}), release: release,
				skipID: restartEventID(turnID, restartSkippedEvent)}
			target.setRecorder(fault)
			t.Cleanup(func() {
				unblock()
				closeSource()
				if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
					t.Error(err)
				}
				reportSessionStop(t, h, target.ID)
			})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			returned := make(chan error, 1)
			go func() { returned <- h.manager.CancelTurn(ctx, target.ID, turnID, CauseUserRequested) }()
			select {
			case err := <-returned:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("CancelTurn waited for skip persistence")
			}
			if tc.slow {
				select {
				case <-fault.entered:
				case <-ctx.Done():
					t.Fatal("skip append did not start")
				}
			}
			outcome, err := h.manager.AwaitTurnQuiesced(ctx, target.ID, turnID)
			if err != nil || !outcome.Quiesced {
				t.Fatalf("quiescence = %#v, %v", outcome, err)
			}
			if tc.slow {
				pending, err := h.manager.HasPendingRestart(ctx, target.ID)
				if err != nil || pending {
					t.Fatalf("restart pending while cancellation skip is blocked = %t, %v", pending, err)
				}
			}
			unblock()
			collectEvents(t, stream)
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			if !tc.slow && fault.attempts.Load() != 2 {
				t.Fatalf("skip attempts = %d, want 2", fault.attempts.Load())
			}
			rows, err := h.manager.Events(ctx, target.ID, store.EventQuery{ID: fault.skipID})
			if err != nil || len(rows) != 1 {
				t.Fatalf("durable skips = %d, %v", len(rows), err)
			}
			checkpoint, err := decodeRestartCheckpoint(rows[0])
			if err != nil || checkpoint.Reason != "turn_canceled" {
				t.Fatalf("skip = %#v, %v", checkpoint, err)
			}
			if pending, err := h.manager.HasPendingRestart(ctx, target.ID); err != nil || pending {
				t.Fatalf("pending restart = %t, %v", pending, err)
			}
			if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if resumed, err := h.manager.ResumeInterruptedSession(ctx, target.ID); resumed ||
				(err != nil && !errors.Is(err, ErrRestartContinuationSkipped)) {
				t.Fatalf("canceled turn resumed = %t, %v", resumed, err)
			}
		})
	}
}

// Invariant: cancellation claimed while interruption persistence is in flight prevents continuation.
// Owner: session manager; canonical restart suite, injecting the race at the SQLite append boundary.
func TestDaemonShutdownCaptureCancellation(t *testing.T) {
	t.Parallel()
	for _, pump := range []bool{false, true} {
		name := "Should settle cancellation claimed during the shutdown scan"
		if pump {
			name = "Should settle cancellation claimed during pump capture"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			target := createSession(t, h)
			source := make(chan acp.AgentEvent)
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return source, nil }
			stream, err := h.manager.Prompt(t.Context(), target.ID, "work until restart")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				close(source)
				collectEvents(t, stream)
				reportSessionStop(t, h, target.ID)
			})
			turnID := target.CurrentTurnID()
			target.setRecorder(&restartSkipFaultRecorder{EventRecorder: target.recorderHandle(), beforeCapture: func() {
				target.mu.Lock()
				target.promptCancelRequested, target.currentPromptCancelTurn = true, turnID
				target.mu.Unlock()
			}})
			if pump {
				h.manager.markDaemonShutdown(true)
				h.manager.captureDaemonShutdownTurn(t.Context(), target, turnID)
			} else if err := h.manager.PrepareDaemonShutdown(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			rows, err := h.manager.Events(
				t.Context(),
				target.ID,
				store.EventQuery{ID: restartEventID(turnID, restartSkippedEvent)},
			)
			if err != nil || len(rows) != 1 {
				t.Fatalf("durable skips = %d, %v", len(rows), err)
			}
			checkpoint, err := decodeRestartCheckpoint(rows[0])
			if err != nil || checkpoint.Reason != "turn_canceled" {
				t.Fatalf("skip = %#v, %v", checkpoint, err)
			}
		})
	}
}

type restartSkipFaultRecorder struct {
	EventRecorder
	query, slow   bool
	beforeCapture func()
	skipID        string
	failType      string
	attempts      atomic.Int32
	entered       chan struct{}
	release       <-chan struct{}
}

func (r *restartSkipFaultRecorder) Query(ctx context.Context, q store.EventQuery) ([]store.SessionEvent, error) {
	if r.query && q.ID == r.skipID && r.attempts.Add(1) == 1 {
		return nil, errors.New("transient restart skip read failure")
	}
	return r.EventRecorder.Query(ctx, q)
}

func (r *restartSkipFaultRecorder) AppendEventIfAbsent(
	ctx context.Context,
	event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	if event.Type == restartInterruptedEvent && r.beforeCapture != nil {
		r.beforeCapture()
	}
	if !r.query && (event.ID == r.skipID || event.Type == r.failType) && r.attempts.Add(1) == 1 {
		if !r.slow {
			return store.SessionEvent{}, false, errors.New("transient restart skip write failure")
		}
		close(r.entered)
		select {
		case <-r.release:
		case <-ctx.Done():
			return store.SessionEvent{}, false, ctx.Err()
		}
	}
	return r.EventRecorder.(idempotentSessionEventAppender).AppendEventIfAbsent(ctx, event)
}

// providerMismatchLoadError reproduces the session/load refusal codex-acp returns after
// `model_provider` changes, wrapped the way the ACP driver reports a failed load.
func providerMismatchLoadError(opts acp.StartOpts) error {
	return acp.WrapFailure(store.FailureLoad, "ACP session/load failed", fmt.Errorf(
		"%w: load session %q for %q: %w",
		acp.ErrLoadSessionFailed,
		opts.ResumeSessionID,
		opts.AgentName,
		acpsdk.NewInternalError(map[string]string{
			"details": "This chat uses openai, but your current provider is cliproxyapi. Switch to openai to continue.",
		}),
	))
}

// The provider must receive a fresh decision before it runs the action.
func requestFreshPermission(t *testing.T, h *harness, approved *atomic.Int32) {
	t.Helper()
	stream := make(chan acp.AgentEvent, 3)
	finish := sync.OnceFunc(func() { close(stream) })
	t.Cleanup(finish)
	h.driver.mu.Lock()
	defer h.driver.mu.Unlock()
	h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		stream <- acp.AgentEvent{Type: acp.EventTypePermission, TurnID: req.TurnID,
			Title: "Review this action", Timestamp: h.manager.now()}.WithRequestID("fresh-decision")
		return stream, nil
	}
	h.driver.approveHook = func(_ *fakeProcess, decision acp.ApproveRequest) error {
		if decision.RequestID != "fresh-decision" || decision.Decision != "allow-once" {
			return errors.New("unexpected approval")
		}
		if approved.Add(1) == 1 {
			stream <- acp.AgentEvent{Type: acp.EventTypePermission, Decision: decision.Decision}.WithRequestID(decision.RequestID)
			stream <- acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
			finish()
		}
		return nil
	}
}

func assertRestartPermission(t *testing.T, h *harness, id string, approved *atomic.Int32) {
	t.Helper()
	ctx := t.Context()
	waitForCondition(t, "new permission request", func() bool {
		rows, err := h.manager.PendingInteractions(ctx, id, []string{store.PendingInteractionStatusPending})
		return err == nil && len(rows) == 1 && rows[0].ProviderRequestID == "fresh-decision"
	})
	_, err := h.manager.ApprovePermission(
		ctx,
		id,
		acp.ApproveRequest{RequestID: "provider-decision", Decision: "allow-once"},
	)
	if !errors.Is(err, ErrPendingPermissionCanceled) || approved.Load() != 0 {
		t.Fatalf("late approval = %v, actions = %d", err, approved.Load())
	}
	_, err = h.manager.ApprovePermission(
		ctx,
		id,
		acp.ApproveRequest{RequestID: "fresh-decision", Decision: "allow-once"},
	)
	if err != nil || approved.Load() != 1 {
		t.Fatalf("new approval = %v, actions = %d", err, approved.Load())
	}
	drainDelivery(t, h.manager)
	old, err := h.manager.interactionForResolution(ctx, id, store.PendingInteractionKindPermission, "restart-decision")
	if err != nil || old.Status != store.PendingInteractionStatusCanceled {
		t.Fatalf("old permission = %+v, %v", old, err)
	}
}

func claimedRestartMessageID(t *testing.T, db *globaldb.GlobalDB, sessionID string) string {
	t.Helper()
	row, err := db.SessionInterruption(t.Context(), sessionID, "")
	if err != nil || row == nil || row.State != store.InterruptionClaimed || row.ID == "" {
		t.Fatalf("claimed interruption = %+v, %v", row, err)
	}
	return "interruption:" + row.ID
}

// assertInstanceRestartContinuation proves an instance lineage's continuation runs through the durable
// selector: held while paused (Paused Outcomes: restart continuation) and counted once when it runs.
func assertInstanceRestartContinuation(
	t *testing.T, h *harness, database *globaldb.GlobalDB, sessionID, instanceID string, paused bool,
) {
	t.Helper()
	ctx := t.Context()
	providerPrompts := func() int {
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		return len(h.driver.promptCalls)
	}
	if paused {
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		entries, err := h.manager.inputQueue.List(ctx, sessionID)
		if err != nil || len(entries) != 1 || entries[0].OwnerKind != store.SessionInputOwnerSynthetic ||
			entries[0].MessageID != claimedRestartMessageID(t, database, sessionID) ||
			entries[0].Status != store.SessionInputQueueStatusQueued {
			t.Fatalf("held continuation = %+v, %v", entries, err)
		}
		if got := providerPrompts(); got != 1 {
			t.Fatalf("paused continuation reached the provider: prompts = %d", got)
		}
		if wake, err := database.Instances().WakeState(ctx, instanceID); err != nil || wake.UnattendedTurns != 0 {
			t.Fatalf("held continuation counted = %+v, %v", wake, err)
		}
		if _, err := database.Instances().Resume(ctx, instanceID, 10, true); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.ReleaseInstanceInputs(ctx, sessionID); err != nil {
			t.Fatal(err)
		}
	}
	waitForCondition(t, "instance continuation dispatch", func() bool { return providerPrompts() == 2 })
	if err := h.manager.WaitForPromptDrains(ctx); err != nil {
		t.Fatal(err)
	}
	if wake, err := database.Instances().WakeState(ctx, instanceID); err != nil || wake.UnattendedTurns != 1 {
		t.Fatalf("continuation unattended turns = %+v, %v", wake, err)
	}
}

// Invariant: a restart-interrupted idle owner is readmitted for a recovered monitor only when the
// restart-continuation rules allow it against the binding captured while it was live, and never after a
// deliberate stop. Owner: session manager; canonical resume suite.
func TestResumeMonitorOwner(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a repaired idle owner stopped after a forced operator stop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}))
		ctx := t.Context()
		target, err := h.manager.Create(
			ctx,
			new(CreateOpts{AgentName: "coder", Name: "session", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		binding, err := h.manager.MonitorOwnerBinding(ctx, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		meta := target.Meta()
		if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		boot := h.manager.now().Add(-time.Minute)
		h.manager.SetRestartPolicy(boot, boot, false)
		meta.UpdatedAt = boot.Add(-time.Minute)
		meta.RuntimeStatus = store.SessionRuntimeUnbound
		meta.RuntimeTransition = store.SessionRuntimeTransitionNone
		meta.Liveness = &store.SessionLivenessMeta{}
		repaired, err := h.manager.repairInactiveMeta(ctx, target.MetaPath(), &meta)
		if err != nil || !repaired.UpdatedAt.After(boot) || sessionMetaStopReason(&repaired) != store.StopUserCanceled {
			t.Fatalf(
				"repair after operator stop: updated=%v reason=%v err=%v",
				repaired.UpdatedAt,
				sessionMetaStopReason(&repaired),
				err,
			)
		}
		if err := h.manager.ResumeMonitorOwner(ctx, target.ID, binding); !errors.Is(err, ErrMonitorOwnerStopped) {
			t.Fatalf("resume repaired owner = %v, want ErrMonitorOwnerStopped", err)
		}
	})
	for _, tc := range []struct {
		name         string
		cause        StopCause
		disabled     bool
		changed      string
		noBinding    bool
		fromBoundary bool
		spawned      bool
		expired      bool
		parentStop   bool
		idleParent   bool
		delivery     string
		wantResume   bool
		wantErr      string
	}{
		{name: "Should readmit an idle owner interrupted by a restart", cause: CauseShutdown, wantResume: true},
		{name: "Should readmit a spawned monitor owner after restart", cause: CauseShutdown, spawned: true, wantResume: true},
		{name: "Should reopen an idle shutdown parent for its worker monitor", cause: CauseShutdown, spawned: true, idleParent: true, wantResume: true},
		{name: "Should leave an idle parent stopped for an expired monitor owner", cause: CauseShutdown, spawned: true, idleParent: true, expired: true, wantErr: "expired"},
		{name: "Should leave an idle parent stopped for a changed monitor policy", cause: CauseShutdown, spawned: true, idleParent: true, changed: "policy", wantErr: "permissions_changed"},
		{name: "Should leave an idle parent stopped for a changed monitor route", cause: CauseShutdown, spawned: true, idleParent: true, changed: "route", wantErr: "route_changed"},
		{name: "Should leave an idle parent stopped for an explicitly stopped monitor owner", cause: CauseUserRequested, spawned: true, idleParent: true, wantErr: ErrMonitorOwnerStopped.Error()},
		{name: "Should keep an explicitly stopped spawned monitor owner stopped", cause: CauseUserRequested, spawned: true, wantErr: ErrMonitorOwnerStopped.Error()},
		{name: "Should refuse an expired spawned monitor owner", cause: CauseShutdown, spawned: true, expired: true, wantErr: "expired"},
		{name: "Should refuse a spawned monitor owner whose parent stopped", cause: CauseShutdown, spawned: true, parentStop: true, wantErr: "parent_stopped"},
		{
			name: "Should never revive an owner stopped on purpose", cause: CauseUserRequested,
			wantErr: ErrMonitorOwnerStopped.Error(),
		},
		{name: "Should honor automatic continuation opt-out", cause: CauseShutdown, disabled: true, wantErr: "disabled"},
		{name: "Should refuse a changed tool policy", cause: CauseShutdown, changed: "policy", wantErr: "permissions_changed"},
		{name: "Should refuse a changed provider command", cause: CauseShutdown, changed: "route", wantErr: "route_changed"},
		{name: "Should refuse an owner without a captured binding", cause: CauseShutdown, noBinding: true, wantErr: "binding_unknown"},
		{name: "Should resume a settled waiting session from its durable prompt binding", cause: CauseShutdown, fromBoundary: true, wantResume: true},
		{name: "Should honor restart opt-out for a settled waiting session", cause: CauseShutdown, fromBoundary: true, disabled: true, wantErr: "disabled"},
		{name: "Should refuse a changed policy for a settled waiting session", cause: CauseShutdown, fromBoundary: true, changed: "policy", wantErr: "permissions_changed"},
		{name: "Should refuse a changed route for a settled waiting session", cause: CauseShutdown, fromBoundary: true, changed: "route", wantErr: "route_changed"},
		{name: "Should preserve explicit stop for a settled waiting session", cause: CauseUserRequested, fromBoundary: true, wantErr: ErrMonitorOwnerStopped.Error()},
		{name: "Should refuse a waiting session without a durable binding", cause: CauseShutdown, fromBoundary: true, noBinding: true, wantErr: "binding_unknown"},
		{name: "Should resume a settled waiting session whose last turn was an after_turn wake", cause: CauseShutdown, fromBoundary: true, delivery: store.SessionInputDeliveryAfterTurn, wantResume: true},
		{name: "Should refuse a settled waiting session whose last turn was a maintenance command", cause: CauseShutdown, fromBoundary: true, delivery: string(PromptDeliveryMaintenance), wantErr: "maintenance_command"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(
				t, WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
			)
			target, err := h.manager.Create(
				t.Context(), new(CreateOpts{AgentName: "coder", Name: "session", Workspace: h.workspaceID}),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			if tc.spawned {
				parent := target
				if tc.idleParent {
					stream, err := h.manager.Prompt(t.Context(), parent.ID, "wait for worker progress")
					if err != nil {
						t.Fatal(err)
					}
					collectEvents(t, stream)
				}
				target, err = h.manager.Spawn(t.Context(), &SpawnOpts{ParentSessionID: parent.ID,
					AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
				t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			}
			if tc.fromBoundary && !tc.noBinding {
				stream, err := h.manager.Prompt(t.Context(), target.ID, "wait for external work")
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, stream)
			}
			binding, err := h.manager.MonitorOwnerBinding(t.Context(), target.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.noBinding {
				binding = ""
			}
			originalACP := target.Info().ACPSessionID
			if err := h.manager.StopWithCause(t.Context(), target.ID, tc.cause, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if tc.expired {
				meta := readMeta(t, target.MetaPath())
				meta.Lineage.TTLExpiresAt = new(h.manager.now().Add(-time.Hour))
				if err := store.WriteSessionMeta(target.MetaPath(), &meta); err != nil {
					t.Fatal(err)
				}
			}
			if tc.delivery != "" {
				// A boundary persisted by an earlier daemon may carry a queue ordering such as after_turn.
				meta := readMeta(t, target.MetaPath())
				meta.RestartBoundary.Delivery = tc.delivery
				if err := store.WriteSessionMeta(target.MetaPath(), &meta); err != nil {
					t.Fatal(err)
				}
			}
			if tc.parentStop {
				if err := h.manager.Stop(t.Context(), target.Info().Lineage.ParentSessionID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.idleParent {
				if err := h.manager.StopWithCause(t.Context(), target.Info().Lineage.ParentSessionID,
					CauseShutdown, "daemon restart"); err != nil {
					t.Fatal(err)
				}
				if err := h.manager.Shutdown(t.Context()); err != nil {
					t.Fatal(err)
				}
				h.manager = newManagerWithHarness(t, h,
					WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}))
				if err := h.manager.ResumeInterruptedSessions(t.Context(), CheckpointResumeFilter{}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.disabled || tc.changed != "" {
				h.resolver.mu.Lock()
				for key, workspace := range h.resolver.byRef {
					workspace.Config.Session.Restart.AutoContinue = !tc.disabled
					if tc.changed == "policy" {
						for i := range workspace.Agents {
							workspace.Agents[i].DenyTools = []string{"compozy__terminal_exec"}
						}
					}
					if tc.changed == "route" {
						provider := workspace.Config.Providers["claude"]
						provider.Command = "changed-acp-command"
						workspace.Config.Providers["claude"] = provider
					}
					h.resolver.byRef[key] = workspace
				}
				h.resolver.mu.Unlock()
			}
			resume := func() error { return h.manager.ResumeMonitorOwner(t.Context(), target.ID, binding) }
			if tc.fromBoundary {
				resume = func() error { return h.manager.ResumeWaitingSession(t.Context(), target.ID) }
			}
			err = resume()
			if tc.cause == CauseUserRequested && tc.fromBoundary {
				if _, fenceErr := h.manager.resume(t.Context(), target.ID, resumeWithoutDispatch); !errors.Is(
					fenceErr, ErrMonitorOwnerStopped,
				) {
					t.Fatalf("resume after a newer explicit stop = %v, want %v", fenceErr, ErrMonitorOwnerStopped)
				}
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				if got := h.driver.startCalls[len(h.driver.startCalls)-1].ResumeSessionID; got != originalACP {
					t.Fatalf("resumed ACP = %q, want %q", got, originalACP)
				}
				if err := resume(); err != nil {
					t.Fatalf("resuming a live owner error = %v, want nil", err)
				}
				wantStarts := 2
				if tc.spawned {
					wantStarts++
				}
				if tc.idleParent {
					wantStarts++
				}
				if len(h.driver.startCalls) != wantStarts {
					t.Fatalf("starts = %d, want the owner resumed once", len(h.driver.startCalls))
				}
				return
			}
			got := ""
			if ineligible, ok := errors.AsType[*MonitorOwnerIneligibleError](err); ok {
				got = ineligible.Reason
			} else if errors.Is(err, ErrMonitorOwnerStopped) {
				got = err.Error()
			}
			if got != tc.wantErr {
				t.Fatalf("error = %v, want %s", err, tc.wantErr)
			}
			wantStarts := 1
			if tc.spawned {
				wantStarts++
			}
			if len(h.driver.startCalls) != wantStarts {
				t.Fatalf("starts = %d, want the owner left stopped", len(h.driver.startCalls))
			}
		})
	}
	for _, tc := range []struct {
		name        string
		interrupted bool
	}{
		{name: "Should keep a skipped interruption staged for operator review", interrupted: true},
		{name: "Should keep the main of a paused instance stopped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newHarness(
				t,
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
			)
			target := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			stream, err := h.manager.Prompt(ctx, target.ID, "record the restart binding")
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if tc.interrupted {
				meta := readMeta(t, target.MetaPath())
				if meta.RestartBoundary == nil {
					t.Fatal("missing durable restart binding")
				}
				checkpoint := *meta.RestartBoundary
				if err := h.manager.appendRestartEvent(
					ctx,
					&meta,
					restartInterruptedEvent,
					checkpoint,
					"interrupted",
				); err != nil {
					t.Fatal(err)
				}
				checkpoint.Reason = "route_changed"
				if err := h.manager.appendRestartEvent(
					ctx,
					&meta,
					restartSkippedEvent,
					checkpoint,
					"skipped",
				); err != nil {
					t.Fatal(err)
				}
			} else {
				h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
					return &InstanceCeiling{Main: true}, nil
				})
			}
			err = h.manager.ResumeIdleSessionAfterRestart(ctx, target.ID)
			if tc.interrupted {
				if !errors.Is(err, ErrRestartContinuationSkipped) {
					t.Fatalf("ResumeIdleSessionAfterRestart() = %v, want operator review", err)
				}
			} else if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err); !ok ||
				refusal.Reason != restartInstanceInactiveReason {
				t.Fatalf("ResumeIdleSessionAfterRestart() = %v, want %s", err, restartInstanceInactiveReason)
			}
			if _, live := h.manager.Get(target.ID); live || len(h.driver.startCalls) != 1 {
				t.Fatalf("live = %t, starts = %d, want the owner to stay stopped", live, len(h.driver.startCalls))
			}
		})
	}
	t.Run("Should leave a bound main stopped when it pauses during activation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var paused atomic.Bool
		dispatcher := &spyHookDispatcher{
			dispatchSessionPreResumeFn: func(
				_ context.Context, payload hookspkg.SessionPreResumePayload,
			) (hookspkg.SessionPreResumePayload, error) {
				paused.Store(true)
				return payload, nil
			},
		}
		h := newHarness(t, WithHookSet(fullHookSet(dispatcher)),
			WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}))
		h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
			return &InstanceCeiling{
				Policy: store.SessionPermissionPolicy{WorkspacePaths: []string{h.workspace}},
				Main:   true, ActiveMain: !paused.Load(),
			}, nil
		})
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		stream, err := h.manager.Prompt(ctx, target.ID, "record the restart binding")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		err = h.manager.ResumeIdleSessionAfterRestart(ctx, target.ID)
		if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](
			err,
		); !ok ||
			refusal.Reason != restartInstanceInactiveReason {
			t.Fatalf("ResumeIdleSessionAfterRestart() = %v, want %s", err, restartInstanceInactiveReason)
		}
		info, err := h.manager.StoredStatus(ctx, target.ID)
		if err != nil || info == nil || info.State != StateStopped || info.StopReason != store.StopShutdown ||
			len(managerPromptCalls(h)) != 1 {
			t.Fatalf(
				"owner status after a pause during activation = %+v, %v, want stopped without another prompt",
				info,
				err,
			)
		}
	})

	t.Run("Should stop attempting to reopen an idle owner at the restart limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t, WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}))
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		stream, err := h.manager.Prompt(ctx, target.ID, "record the restart binding")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		h.resolver.mu.Lock()
		workspace := h.resolver.byRef[h.workspaceID]
		workspace.Config.Session.Restart.MaxAttempts = 1
		h.resolver.byRef[h.workspaceID] = workspace
		h.resolver.mu.Unlock()
		startErr := errors.New("provider start failed")
		h.driver.mu.Lock()
		h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) { return nil, startErr }
		h.driver.mu.Unlock()
		if err := h.manager.ResumeIdleSessionAfterRestart(ctx, target.ID); !errors.Is(err, startErr) {
			t.Fatalf("first resume error = %v, want provider start failure", err)
		}
		err = h.manager.ResumeIdleSessionAfterRestart(ctx, target.ID)
		if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err); !ok || refusal.Reason != "restart_limit" {
			t.Fatalf("second resume error = %v, want restart_limit", err)
		}
		if _, live := h.manager.Get(target.ID); live || len(h.driver.startCalls) != 2 {
			t.Fatalf("live = %t, starts = %d, want stopped after one retry", live, len(h.driver.startCalls))
		}
	})
}

// Invariant: an owner that is already live is still checked against the binding captured for its
// monitors, so a route or policy change after the restart never delivers an old monitor.
// Owner: session manager; canonical resume suite.
func TestResumeMonitorOwnerChecksLiveOwnerBinding(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse a live owner whose binding changed since the monitor was captured", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target, err := h.manager.Create(
			t.Context(), new(CreateOpts{AgentName: "coder", Name: "session", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		binding, err := h.manager.MonitorOwnerBinding(t.Context(), target.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.ResumeMonitorOwner(t.Context(), target.ID, binding); err != nil {
			t.Fatalf("unchanged live owner error = %v, want nil", err)
		}
		var changed map[string]any
		if err := json.Unmarshal([]byte(binding), &changed); err != nil {
			t.Fatal(err)
		}
		changed["cwd"] = "/somewhere/else"
		data, err := json.Marshal(changed)
		if err != nil {
			t.Fatal(err)
		}
		err = h.manager.ResumeMonitorOwner(t.Context(), target.ID, string(data))
		ineligible, ok := errors.AsType[*MonitorOwnerIneligibleError](err)
		if !ok || ineligible.Reason != "binding_changed" {
			t.Fatalf("changed live owner error = %v, want binding_changed", err)
		}
	})
}

// A paused instance can stop a second time after continuation admission but before dispatch.
func testQueuedChildContinuation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	h, parent, _ := newAlwaysOnWakeHarness(t, func(h *harness, _ *Session) {
		WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace)(h.manager)
	})
	h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
		return &InstanceCeiling{ActiveMainID: parent.ID,
			Policy: store.SessionPermissionPolicy{WorkspacePaths: []string{h.workspace}}}, nil
	})
	child := createAlwaysOnWakeChild(t, h, parent.ID)
	db := h.manager.inputQueueStore.(*globaldb.GlobalDB)
	instanceID, err := db.SessionInstanceID(ctx, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.driver.mu.Lock()
	h.driver.promptHook = restartPromptUntilProcessExit(t)
	h.driver.mu.Unlock()
	stream, err := h.manager.Prompt(ctx, child.ID, "interrupted task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Instances().Pause(ctx, instanceID, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "daemon restart"); err != nil {
		t.Fatal(err)
	}
	collectEvents(t, stream)
	h.driver.mu.Lock()
	h.driver.promptHook = nil
	h.driver.mu.Unlock()
	simulateDaemonRestart(h.manager)
	if resumed, err := h.manager.ResumeInterruptedSession(ctx, child.ID); err != nil || !resumed {
		t.Fatalf("first recovery = %v, %v", resumed, err)
	}
	drainDelivery(t, h.manager)
	held, err := h.manager.ListPendingInputs(ctx, child.ID)
	if err != nil || len(held) != 1 || held[0].MessageID != claimedRestartMessageID(t, db, child.ID) {
		t.Fatalf("held continuation = %+v, %v", held, err)
	}
	if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "second restart"); err != nil {
		t.Fatal(err)
	}
	result, err := h.manager.SendPrompt(ctx, child.ID, SendPromptOpts{
		Message: "queued follow-up", MessageID: "peer", IdempotencyKey: "peer",
		Origin: acp.ExtensionPromptOrigin("swarm"),
	})
	if err != nil || result.Status != store.SessionPromptResultStatusQueued || result.Outcome().WaitingForOperator {
		t.Fatalf("child receipt = %+v, %v", result, err)
	}
	if resumed, err := h.manager.ResumeInterruptedSession(ctx, child.ID); err != nil || resumed {
		t.Fatalf("repeated continuation admission = %v, %v", resumed, err)
	}
	if _, err := db.Instances().Resume(ctx, instanceID, 10, true); err != nil {
		t.Fatal(err)
	}
	h.manager.actRestartFilter.Store(NewCheckpointResumeFilter())
	for range 2 {
		if err := h.manager.ReleaseInstanceChildInputs(ctx, child.ID); err != nil {
			t.Fatal(err)
		}
	}
	waitForCondition(t, "original continuation and message dispatched", func() bool {
		for _, id := range []string{held[0].ID, result.QueueEntryID} {
			row, err := db.GetSessionInputQueueEntry(ctx, child.ID, id)
			if err != nil || row.Status != store.SessionInputQueueStatusSent {
				return false
			}
		}
		return !h.manager.IsPrompting(child.ID)
	})
	calls := managerPromptCalls(h)
	if len(calls) != 4 || !strings.Contains(calls[2].Message, "The daemon restarted") ||
		!strings.Contains(calls[3].Message, "queued follow-up") {
		t.Fatalf("provider prompts = %+v", calls)
	}
}

// Idle recovery must obey restart policy before and after the worker's first turn.
func testQueuedWorkerPrompt(t *testing.T, refusal string, prior bool) {
	t.Helper()
	ctx := t.Context()
	h, parent, _ := newAlwaysOnWakeHarness(t)
	h.manager.actRestartFilter.Store(NewCheckpointResumeFilter())
	h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
		return &InstanceCeiling{ActiveMainID: parent.ID,
			Policy: store.SessionPermissionPolicy{WorkspacePaths: []string{h.workspace}}}, nil
	})
	child, err := h.manager.Spawn(ctx, &SpawnOpts{ParentSessionID: parent.ID,
		AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true})
	if err != nil {
		t.Fatal(err)
	}
	if prior {
		done, err := h.manager.SendPrompt(ctx, child.ID, SendPromptOpts{
			Message: "finish work", MessageID: "completed", IdempotencyKey: "completed",
			Origin: &acp.PromptOriginMeta{Kind: acp.PromptOriginKindOperator},
		})
		if err != nil || done.Events == nil {
			t.Fatalf("prior prompt = %+v, %v", done, err)
		}
		collectEvents(t, done.Events)
	}
	if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "daemon restart"); err != nil {
		t.Fatal(err)
	}
	original, err := h.resolver.Resolve(ctx, h.workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	switch refusal {
	case sessionStateExpired:
		meta := readMeta(t, child.MetaPath())
		meta.Lineage.TTLExpiresAt = new(h.manager.now().Add(-time.Hour))
		if err := store.WriteSessionMeta(child.MetaPath(), &meta); err != nil {
			t.Fatal(err)
		}
	case restartDisabledReason:
		h.resolver.mu.Lock()
		workspace := h.resolver.byRef[h.workspaceID]
		workspace.Config.Session.Restart.AutoContinue = false
		h.resolver.byRef[h.workspaceID] = workspace
		h.resolver.mu.Unlock()
	}
	opts := SendPromptOpts{
		Message: "first task", MessageID: "first-task", IdempotencyKey: "first-task",
		Origin: &acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindSession, SessionID: parent.ID, WorkspaceID: h.workspaceID, Hop: 1,
		},
	}
	result, err := h.manager.SendPrompt(ctx, child.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	wait := refusal == sessionStateExpired || refusal == restartDisabledReason
	if outcome := result.Outcome(); outcome.Disposition != DispositionQueued ||
		outcome.WaitingForOperator != wait || (wait && outcome.StopReason != string(store.StopShutdown)) {
		t.Fatalf("worker receipt = %+v", outcome)
	}
	switch refusal {
	case restartParentStoppedReason:
		if err := h.manager.Stop(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
	case "maintenance_command":
		stream, err := h.manager.PromptWithOpts(ctx, parent.ID, PromptOpts{
			Message: "maintenance", Delivery: PromptDeliveryMaintenance,
		})
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		if err := h.manager.StopWithCause(ctx, parent.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
	case "permissions_changed":
		h.resolver.mu.Lock()
		workspace := h.resolver.byRef[h.workspaceID]
		for i := range workspace.Agents {
			workspace.Agents[i].DenyTools = []string{"compozy__terminal_exec"}
		}
		h.resolver.byRef[h.workspaceID] = workspace
		h.resolver.mu.Unlock()
	}
	for range 2 {
		if err := h.manager.ReleaseInstanceChildInputs(ctx, child.ID); err != nil {
			t.Fatal(err)
		}
	}
	assertDelivered := func() {
		t.Helper()
		waitForCondition(t, "queued worker prompt", func() bool {
			entry, err := h.manager.inputQueueStore.GetSessionInputQueueEntry(ctx, child.ID, result.QueueEntryID)
			return err == nil && entry.Status == store.SessionInputQueueStatusSent && !h.manager.IsPrompting(child.ID)
		})
		want := 2
		if prior {
			want++
		}
		if refusal == "maintenance_command" {
			want++
		}
		calls := managerPromptCalls(h)
		if len(calls) != want || !strings.Contains(calls[want-1].Message, "first task") {
			t.Fatalf("provider prompts = %+v", calls)
		}
	}
	if refusal == "" {
		assertDelivered()
		return
	}
	replay, err := h.manager.SendPrompt(ctx, child.ID, opts)
	if err != nil || !replay.Replayed || replay.QueueEntryID != result.QueueEntryID ||
		!replay.Outcome().WaitingForOperator || replay.Outcome().StopReason != string(store.StopShutdown) {
		t.Fatalf("worker receipt after refusal = %+v, %v", replay, err)
	}
	if prior {
		status, err := h.manager.PromptAdmissionStatus(ctx, h.workspaceID, child.ID, "completed")
		if err != nil || status.State != PromptAdmissionCompleted {
			t.Fatalf("completed prompt after refusal = %+v, %v", status, err)
		}
	}
	if info, err := h.manager.Status(ctx, child.ID); err != nil || info.State != StateStopped {
		t.Fatalf("worker after refusal = %+v, %v", info, err)
	}
	entry, err := h.manager.inputQueueStore.GetSessionInputQueueEntry(ctx, child.ID, result.QueueEntryID)
	if err != nil || entry.Status != store.SessionInputQueueStatusQueued {
		t.Fatalf("worker message after refusal = %+v, %v", entry, err)
	}
	rows, err := h.manager.Events(ctx, child.ID, store.EventQuery{Type: restartSkippedEvent})
	if err != nil {
		t.Fatal(err)
	}
	if refusal == restartParentStoppedReason {
		if len(rows) != 0 {
			t.Fatalf("parent stop recorded a worker restart refusal: %+v", rows)
		}
	} else {
		if len(rows) != 1 {
			t.Fatalf("worker restart refusal events = %d", len(rows))
		}
		checkpoint, err := decodeRestartCheckpoint(rows[0])
		if err != nil || checkpoint.Reason != refusal {
			t.Fatalf("worker restart refusal = %+v, %v", checkpoint, err)
		}
	}
	if refusal == sessionStateExpired {
		return
	}
	if refusal == "maintenance_command" || refusal == restartParentStoppedReason {
		if _, live := h.manager.Get(parent.ID); live {
			t.Fatal("receipt resumed the required parent")
		}
		if _, err := h.manager.Resume(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
	} else {
		h.resolver.mu.Lock()
		h.resolver.byRef[h.workspaceID] = original
		h.resolver.mu.Unlock()
	}
	replay, err = h.manager.SendPrompt(ctx, child.ID, opts)
	if err != nil || !replay.Replayed || replay.QueueEntryID != result.QueueEntryID ||
		replay.Outcome().WaitingForOperator || replay.Outcome().StopReason != "" {
		t.Fatalf("worker receipt after policy restoration = %+v, %v", replay, err)
	}
	if info, err := h.manager.Status(ctx, child.ID); err != nil || info.State != StateStopped {
		t.Fatalf("receipt resumed the worker = %+v, %v", info, err)
	}
	if err := h.manager.ReleaseInstanceChildInputs(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	assertDelivered()
}

func testInterruptedActResume(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		operator bool
	}{
		{"Should retry the continuation without repeating the instruction", false},
		{"Should expire the checkpoint after an operator turn", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openManagerInputQueueStore(t)
			opts := []Option{WithSessionInputQueueStore(db), WithSessionPromptAdmissionStore(db),
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
				WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace)}
			h := newHarness(t, opts...)
			registerManagerInputQueueWorkspace(t, db, h)
			target := createSession(t, h)
			registerManagerInputQueueSession(t, db, h, target)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			seedActRun(t, db)
			admit := func(context.Context, string, string) error { return nil }
			h.manager.SetAutomationActAdmission(admit)
			h.driver.promptHook = restartPromptUntilProcessExit(t)
			entry, err := h.manager.EnqueueAutomationAct(ctx, target.ID, "run", "Edit the file")
			if err != nil {
				t.Fatal(err)
			}
			waitForCondition(t, "Act dispatch", func() bool {
				row, err := db.AutomationActInput(ctx, "run")
				return err == nil && row.Status == store.SessionInputQueueStatusSent
			})
			if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			h.manager = newManagerWithHarness(t, h, opts...)
			h.manager.SetAutomationActAdmission(admit)
			startErr := errors.New("provider start failed")
			h.driver.mu.Lock()
			h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) { return nil, startErr }
			h.driver.mu.Unlock()
			if _, err := h.manager.ResumeInterruptedSession(ctx, target.ID); !errors.Is(err, startErr) {
				t.Fatalf("resume error=%v", err)
			}
			state, turn, err := h.manager.AutomationActReceipt(ctx, target.ID, "run")
			if err != nil || state != "interrupted" || turn != entry.TurnID {
				t.Fatalf("state=%q turn=%q err=%v", state, turn, err)
			}
			blocked := NewCheckpointResumeFilter(target.ID)
			h.manager.actRestartFilter.Store(blocked)
			if err := h.manager.ResumeInterruptedAct(ctx, target.ID, turn); !errors.Is(err, ErrActDeferred) {
				t.Fatalf("blocked checkout resumed: %v", err)
			}
			h.manager.actRestartFilter.Store(nil)
			h.driver.mu.Lock()
			h.driver.startHook = nil
			h.driver.promptHook = func(_ *fakeProcess, r acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				return completedSyntheticPromptEvents(r.TurnID), nil
			}
			h.driver.mu.Unlock()
			if tc.operator {
				if _, err := h.manager.Resume(ctx, target.ID); err != nil {
					t.Fatal(err)
				}
				stream, err := h.manager.Prompt(ctx, target.ID, "New task")
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, stream)
				state, turn, err = h.manager.AutomationActReceipt(ctx, target.ID, "run")
				if err != nil || state != "skipped" || turn != entry.TurnID {
					t.Fatalf("superseded state=%q turn=%q err=%v", state, turn, err)
				}
			} else {
				if err := h.manager.ResumeInterruptedAct(ctx, target.ID, turn); err != nil {
					t.Fatal(err)
				}
				drainDelivery(t, h.manager)
				state, turn, err = h.manager.AutomationActReceipt(ctx, target.ID, "run")
				if err != nil || state != receiptDone || turn != "turn-"+restartEventID(entry.TurnID, "continue") {
					t.Fatalf("continuation state=%q turn=%q err=%v", state, turn, err)
				}
			}
			if calls := managerPromptCalls(h); len(calls) != 2 || calls[0].TurnID == calls[1].TurnID {
				t.Fatalf("provider calls=%v", calls)
			}
		})
	}
}

// Invariant: repeated interruptions stop after the configured durable attempt budget, including across managers.
// Owner: session manager; canonical resume suite.
func TestResumeInterruptedSessionCrashLoop(t *testing.T) {
	t.Parallel()
	t.Run("Should skip the fourth continuation after the durable attempt budget is spent", func(t *testing.T) {
		t.Parallel()
		admissions := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionPromptAdmissionStore(admissions),
			WithSessionInputQueueStore(admissions),
			WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
			WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace))
		registerManagerInputQueueWorkspace(t, admissions, h)
		target := createSession(t, h)
		registerManagerInputQueueSession(t, admissions, h, target)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		h.driver.promptHook = restartPromptUntilProcessExit(t)
		stream, err := h.manager.Prompt(t.Context(), target.ID, "finish the work")
		if err != nil {
			t.Fatal(err)
		}
		for attempt := range 4 {
			if err := h.manager.PrepareDaemonShutdown(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(t.Context(), target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if attempt == 0 {
				collectEvents(t, stream)
			}
			if err := h.manager.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			h.manager = newManagerWithHarness(t, h, WithSessionPromptAdmissionStore(admissions),
				WithSessionInputQueueStore(admissions),
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
				WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace))
			resumed, err := h.manager.ResumeInterruptedSession(t.Context(), target.ID)
			if attempt < 3 {
				if err != nil || !resumed {
					t.Fatalf("attempt %d = %t, %v", attempt+1, resumed, err)
				}
			} else if resumed || !errors.Is(err, ErrRestartContinuationSkipped) || !strings.Contains(err.Error(), "restart_limit") {
				t.Fatalf("breaker did not stop fourth attempt: %t, %v", resumed, err)
			}
		}
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		if len(h.driver.promptCalls) != 4 {
			t.Fatalf("provider prompts = %d, want original plus three continuations", len(h.driver.promptCalls))
		}
	})
}

// Invariant: map iteration order cannot change restart policy eligibility; owner: resume qualification.
func TestRestartPolicyDigest(t *testing.T) {
	t.Parallel()
	t.Run("Should fingerprint identical MCP policies consistently", func(t *testing.T) {
		t.Parallel()
		agent := compozyconfig.AgentDef{MCPServers: []compozyconfig.MCPServer{{
			Name: "fixture", Env: map[string]string{"FIRST": "one", "SECOND": "two", "THIRD": "three"},
		}}}
		want, err := restartPolicyDigest(agent)
		if err != nil {
			t.Fatal(err)
		}
		for range 100 {
			got, err := restartPolicyDigest(agent)
			if err != nil || got != want {
				t.Fatalf("policy digest changed: %q != %q, %v", got, want, err)
			}
		}
	})
}

func TestResumeLoadsMetaAndPassesStoredACPSessionID(t *testing.T) {
	t.Parallel()

	t.Run("Should bind a runtime before resuming its stored ACP session", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		events, err := h.manager.Prompt(testutil.Context(t), session.ID, "bind the runtime")
		if err != nil {
			t.Fatalf("Prompt(bind runtime) error = %v", err)
		}
		collectEvents(t, events)
		originalACP := session.Info().ACPSessionID
		if originalACP == "" {
			t.Fatal("bound session ACP session id is empty")
		}

		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Errorf("Stop(resumed) error = %v", err)
			}
		})

		if got := h.driver.startCalls[1].ResumeSessionID; got != originalACP {
			t.Fatalf("resume start ResumeSessionID = %q, want %q", got, originalACP)
		}
		if got := resumed.Info().ACPSessionID; got != originalACP {
			t.Fatalf("resumed ACPSessionID = %q, want %q", got, originalACP)
		}
		if got := resumed.Info().State; got != StateActive {
			t.Fatalf("resumed state = %q, want %q", got, StateActive)
		}
		if got := resumed.Info().StopReason; got != "" {
			t.Fatalf("resumed stop reason = %q, want empty", got)
		}
		if got := resumed.Info().StopDetail; got != "" {
			t.Fatalf("resumed stop detail = %q, want empty", got)
		}
	})
}

func TestResumeRejectsTerminalProcessFailureBeforeStartingACP(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a dead process-exited session read-only", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		const sessionID = "dead-session-resume"
		writeStoppedSessionArtifacts(t, h, sessionID, true)
		metaPath := store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, sessionID))
		meta := readMeta(t, metaPath)
		meta.Failure = &store.SessionFailure{
			Kind:    store.FailureProcess,
			Summary: "Codex exited before the response completed",
		}
		if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
			t.Fatalf("WriteSessionMeta(%q) error = %v", metaPath, err)
		}

		if _, err := h.manager.Resume(testutil.Context(t), sessionID); !errors.Is(err, store.ErrSessionNotAttachable) {
			t.Fatalf("Resume(dead session) error = %v, want ErrSessionNotAttachable", err)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("Resume(dead session) started ACP %d times, want 0", got)
		}
	})
}

func TestResumeRepairsIncompleteStartAndStartsFreshACPClient(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	originalACP := session.Info().ACPSessionID

	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	meta := readMeta(t, session.MetaPath())
	meta.State = string(StateStarting)
	meta.StopReason = nil
	meta.StopDetail = ""
	meta.ACPSessionID = stringPointer(originalACP)
	if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
		t.Fatalf("WriteSessionMeta() error = %v", err)
	}

	prepareExitedResumeRecovery(t, h, session)

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume(incomplete start) error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, resumed.ID)
	})

	if got := h.driver.startCalls[1].ResumeSessionID; got != "" {
		t.Fatalf("resume start ResumeSessionID = %q, want empty for repaired start", got)
	}
	if got := resumed.Info().ACPSessionID; got == "" || got == originalACP {
		t.Fatalf("resumed ACPSessionID = %q, want fresh ACP session id distinct from %q", got, originalACP)
	}
	if got := resumed.Info().State; got != StateActive {
		t.Fatalf("resumed state = %q, want %q", got, StateActive)
	}
	if got := resumed.Info().StopReason; got != "" {
		t.Fatalf("resumed stop reason = %q, want empty", got)
	}
	if got := resumed.Info().StopDetail; got != "" {
		t.Fatalf("resumed stop detail = %q, want empty", got)
	}
}

func TestResumePreservesCrashStopClassificationFromRepairedMetadata(t *testing.T) {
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
	t.Cleanup(func() {
		reportSessionStop(t, h, resumed.ID)
	})

	if got := resumed.Info().State; got != StateActive {
		t.Fatalf("resumed state = %q, want %q", got, StateActive)
	}
	if got := resumed.Info().StopReason; got != store.StopAgentCrashed {
		t.Fatalf("resumed stop reason = %q, want %q", got, store.StopAgentCrashed)
	}
	if got := resumed.Info().StopDetail; got != resumeStopDetailAgentCrashed {
		t.Fatalf("resumed stop detail = %q, want %q", got, resumeStopDetailAgentCrashed)
	}

	repaired := readMeta(t, resumed.MetaPath())
	if repaired.StopReason == nil {
		t.Fatal("meta.StopReason = nil, want non-nil")
	}
	if *repaired.StopReason != store.StopAgentCrashed {
		t.Fatalf("meta.StopReason = %q, want %q", *repaired.StopReason, store.StopAgentCrashed)
	}
	if got := repaired.StopDetail; got != resumeStopDetailAgentCrashed {
		t.Fatalf("meta.StopDetail = %q, want %q", got, resumeStopDetailAgentCrashed)
	}
}

func TestResumeFallsBackToFreshStartWhenStoredACPSessionIsMissing(t *testing.T) {
	t.Parallel()

	logs := newCaptureLogHandler()
	h := newHarness(t, WithLogger(slog.New(logs)))
	session := createSession(t, h)
	originalACP := session.Info().ACPSessionID

	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
		if opts.ResumeSessionID != "" {
			return nil, fmt.Errorf(
				"%w: load session %q for %q: %w",
				acp.ErrLoadSessionFailed,
				opts.ResumeSessionID,
				opts.AgentName,
				&acpsdk.RequestError{
					Code:    -32002,
					Message: "Resource not found: " + opts.ResumeSessionID,
				},
			)
		}
		return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
	}

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume(missing ACP session) error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, resumed.ID)
	})

	if got := h.driver.startCalls[1].ResumeSessionID; got != originalACP {
		t.Fatalf("first resume start ResumeSessionID = %q, want %q", got, originalACP)
	}
	if got := h.driver.startCalls[2].ResumeSessionID; got != "" {
		t.Fatalf("fallback resume start ResumeSessionID = %q, want empty", got)
	}
	if got := resumed.Info().ACPSessionID; got == "" || got == originalACP {
		t.Fatalf("resumed ACPSessionID = %q, want fresh ACP session id distinct from %q", got, originalACP)
	}
	if got := resumed.Info().State; got != StateActive {
		t.Fatalf("resumed state = %q, want %q", got, StateActive)
	}
	if meta := readMeta(t, session.MetaPath()); meta.State != string(StateActive) {
		t.Fatalf("meta state after fallback resume = %q, want %q", meta.State, StateActive)
	}

	record, ok := logs.FindByMessage("session.resume.context_replay_fallback")
	if !ok {
		t.Fatalf("missing context_replay_fallback log: %#v", logs.Records())
	}
	if got, want := record.Level, slog.LevelInfo; got != want {
		t.Fatalf("fallback log level = %v, want %v", got, want)
	}
	assertCapturedLogAttr(t, record, "session_id", session.ID)
	assertCapturedLogAttr(t, record, "agent_name", "coder")
	assertCapturedLogAttr(t, record, "provider", "claude")
	assertCapturedLogAttr(t, record, "phase", "resume")
	assertCapturedLogAttr(t, record, "fallback_reason", "load_session_resource_missing")
}

func TestResumeMissingACPStateFallbackPreservesRecoveredCrashClassification(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	originalACP := session.Info().ACPSessionID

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

	h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
		if opts.ResumeSessionID != "" {
			return nil, fmt.Errorf(
				"%w: load session %q for %q: %w",
				acp.ErrLoadSessionFailed,
				opts.ResumeSessionID,
				opts.AgentName,
				&acpsdk.RequestError{
					Code:    -32002,
					Message: "Resource not found: " + opts.ResumeSessionID,
				},
			)
		}
		return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
	}

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume(missing ACP state after crash repair) error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, resumed.ID)
	})

	if got := h.driver.startCalls[1].ResumeSessionID; got != originalACP {
		t.Fatalf("first resume start ResumeSessionID = %q, want %q", got, originalACP)
	}
	if got := h.driver.startCalls[2].ResumeSessionID; got != "" {
		t.Fatalf("fallback resume start ResumeSessionID = %q, want empty", got)
	}
	if got := resumed.Info().StopReason; got != store.StopAgentCrashed {
		t.Fatalf("resumed StopReason = %q, want %q", got, store.StopAgentCrashed)
	}
	if got := resumed.Info().StopDetail; got != resumeStopDetailAgentCrashed {
		t.Fatalf("resumed StopDetail = %q, want %q", got, resumeStopDetailAgentCrashed)
	}
}

func TestResumeFailureRestoresStoppedMetadata(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	originalACP := session.Info().ACPSessionID

	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	metaBefore := readMeta(t, session.MetaPath())
	h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
		return nil, errors.New("start failed")
	}

	if _, err := h.manager.Resume(testutil.Context(t), session.ID); err == nil {
		t.Fatal("Resume(generic failure) error = nil, want non-nil")
	}

	metaAfter := readMeta(t, session.MetaPath())
	if got := metaAfter.State; got != string(StateStopped) {
		t.Fatalf("meta state after failed resume = %q, want %q", got, StateStopped)
	}
	if got := derefString(metaAfter.ACPSessionID); got != originalACP {
		t.Fatalf("meta ACPSessionID after failed resume = %q, want %q", got, originalACP)
	}
	assertOptionalStopReasonEqual(t, metaAfter.StopReason, metaBefore.StopReason)
	if got := metaAfter.StopDetail; got != metaBefore.StopDetail {
		t.Fatalf("meta stop detail after failed resume = %q, want %q", got, metaBefore.StopDetail)
	}

	// Invariant: a failed recorder open leaves a logical session durably stopped and resumable.
	// Owner: accepted resume settlement. Suite: TestResumeFailureRestoresStoppedMetadata.
	t.Run("Should restore a logical resume's catalog row when its recorder cannot open", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		failure := errors.New("recorder unavailable")
		var fail atomic.Bool
		h := newDeriveHarness(t, func(_ *globaldb.GlobalDB) Option {
			return WithStore(func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
				if fail.Load() {
					return nil, failure
				}
				return sessiondb.OpenSessionDB(ctx, owner, path)
			})
		}, func(_ *globaldb.GlobalDB) Option {
			return WithQueryStore(
				func(ctx context.Context, owner store.SessionDBOwner, path string) (EventReadCloser, error) {
					return sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
				},
			)
		})
		created, err := h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{Session: CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID,
		}}))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(ctx, created.ID); err != nil {
			t.Fatal(err)
		}
		fail.Store(true)
		_, err = h.manager.Resume(ctx, created.ID)
		fail.Store(false)
		if !errors.Is(err, failure) {
			t.Fatalf("Resume() error = %v, want recorder failure", err)
		}
		rows, err := h.db.ListSessions(ctx, store.SessionListQuery{
			ID: created.ID, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		})
		if err != nil || len(rows) != 1 || rows[0].State != string(StateStopped) {
			t.Fatalf("catalog after failed resume = %+v, %v, want stopped row", rows, err)
		}
		if _, err := h.manager.Resume(ctx, created.ID); err != nil {
			t.Fatalf("Resume() after recorder recovery = %v", err)
		}
	})
}

func TestResumeRejectsMissingWorktreeWithoutMutatingMetadata(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a missing worktree without mutating metadata", func(t *testing.T) {
		t.Parallel()

		worktreeRoot := filepath.Join(t.TempDir(), "worktree")
		if err := os.MkdirAll(worktreeRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(worktree root) error = %v", err)
		}
		resolver := &fakeSessionWorktreeResolver{id: "wt-resume", root: worktreeRoot}
		h := newHarness(t, WithWorktreeResolver(resolver))
		created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Worktree: "wt-resume",
		}))
		if err != nil {
			t.Fatalf("Create(bound) error = %v", err)
		}
		if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Stop(bound) error = %v", err)
		}

		metaBefore := readMeta(t, created.MetaPath())
		encodedBefore, err := json.Marshal(metaBefore)
		if err != nil {
			t.Fatalf("json.Marshal(meta before) error = %v", err)
		}
		missingErr := errors.New("worktree_missing")
		resolver.setError(missingErr)

		if _, err := h.manager.Resume(testutil.Context(t), created.ID); !errors.Is(err, missingErr) {
			t.Fatalf("Resume(missing worktree) error = %v, want %v", err, missingErr)
		}
		if got := len(h.driver.startCalls); got != 1 {
			t.Fatalf("driver starts after missing resume = %d, want original create only", got)
		}
		metaAfter := readMeta(t, created.MetaPath())
		encodedAfter, err := json.Marshal(metaAfter)
		if err != nil {
			t.Fatalf("json.Marshal(meta after) error = %v", err)
		}
		if !bytes.Equal(encodedAfter, encodedBefore) {
			t.Fatalf("metadata changed after missing resume:\nbefore: %s\nafter:  %s", encodedBefore, encodedAfter)
		}
	})
}

func TestResumeReplayFallback(t *testing.T) {
	t.Parallel()

	for _, historyAvailable := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should bound resume history with tool availability %t", historyAvailable),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				session := createSession(t, h)
				for index := range 300 {
					role := acp.EventTypeUserMessage
					if index%2 == 1 {
						role = acp.EventTypeAgentMessage
					}
					if err := h.manager.recordEvent(t.Context(), session, acp.AgentEvent{
						Type: role, TurnID: fmt.Sprintf("bounded-%d", index/2),
						Text:      fmt.Sprintf("message-%d ", index) + strings.Repeat("x", 1024),
						Timestamp: time.Now().UTC().Add(time.Duration(index) * time.Second),
					}); err != nil {
						t.Fatal(err)
					}
				}
				workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
				if err != nil {
					t.Fatal(err)
				}
				workspace.Config.Session.Derive = compozyconfig.SessionDeriveConfig{
					MaxReplayBytes:  8192,
					MaxMessageBytes: 16384,
				}
				h.resolver.upsert(&workspace)
				block, _, err := h.manager.buildResumeReplay(t.Context(), session, rebuildReplayContext{
					workspace: &workspace, historyAvailable: historyAvailable, reason: "test",
				})
				if err != nil {
					t.Fatal(err)
				}
				messages := resumeReplayMessagesFromPrompt(t, block)
				if replayArrayBytes(messages) > 8192 || !strings.HasPrefix(messages[0].Content, "message-0 ") ||
					messages[1].ID != deriveOmittedMessageID {
					t.Fatalf("bounded replay is invalid: bytes=%d messages=%+v", replayArrayBytes(messages), messages)
				}
				if !strings.Contains(block, deriveWorkspaceLine) ||
					strings.Contains(block, "compozy__session_history tool") != historyAvailable {
					t.Fatalf("header tool availability or workspace authority invalid: %s", block)
				}
				if historyAvailable && !strings.Contains(block, "session_id: "+session.ID) {
					t.Fatal("history pointer does not name the session")
				}
			},
		)
	}

	t.Run("Should bound the rewound baseline before replay", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		session := createSession(t, h)
		baseline := deriveTestMessages(300, 1024)
		encoded, err := json.Marshal(baseline)
		if err != nil {
			t.Fatal(err)
		}
		recorder := &rewindBaselineRecorder{fakeEventRecorder: &fakeEventRecorder{},
			state: store.ConversationRewindState{MessagesJSON: string(encoded), CoveredThroughSequence: 600}}
		session.mu.Lock()
		original := session.recorder
		session.recorder = recorder
		session.mu.Unlock()
		defer func() { session.mu.Lock(); session.recorder = original; session.mu.Unlock() }()
		block, _, err := h.manager.buildResumeReplay(t.Context(), session)
		if err != nil {
			t.Fatal(err)
		}
		messages := resumeReplayMessagesFromPrompt(t, block)
		if replayArrayBytes(messages) > compozyconfig.DefaultSessionDeriveMaxReplayBytes ||
			messages[0].ID != baseline[0].ID ||
			messages[1].ID != deriveOmittedMessageID ||
			messages[len(messages)-1].ID != baseline[len(baseline)-1].ID {
			t.Fatalf(
				"rewound replay lost bound, pin, or tail: bytes=%d messages=%d",
				replayArrayBytes(messages),
				len(messages),
			)
		}
	})

	t.Run("Should stage a pruned replay when session load is unsupported", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		recordResumeReplayFixture(t, h.manager, session, "local-only-context")
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		eventsBeforeResume := readStoredEvents(t, session)
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID != "" {
				return nil, fmt.Errorf(
					"%w: agent %q does not support session/load",
					acp.ErrAgentDoesNotSupportSession,
					opts.AgentName,
				)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
		}

		resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume(load unsupported) error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("Stop(resumed) error = %v", err)
			}
		})

		firstPrompt, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "continue after restart")
		if err != nil {
			t.Fatalf("Prompt(first resumed turn) error = %v", err)
		}
		collectEvents(t, firstPrompt)
		assertResumeReplayEqualsPrunedEvents(t, h.driver.promptCalls[0].Message, eventsBeforeResume)

		secondPrompt, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "continue again")
		if err != nil {
			t.Fatalf("Prompt(second resumed turn) error = %v", err)
		}
		collectEvents(t, secondPrompt)
		if strings.Contains(h.driver.promptCalls[1].Message, "<compozy_context_replay>") {
			t.Fatalf("second resumed prompt contains replay block: %q", h.driver.promptCalls[1].Message)
		}
		assertContextRebuiltMarkerCount(t, readStoredEvents(t, resumed), 1)
	})

	t.Run("Should stage a pruned replay when the stored ACP session is stale", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		recordResumeReplayFixture(t, h.manager, session, "stale-session-context")
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		eventsBeforeResume := readStoredEvents(t, session)
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID != "" {
				return nil, fmt.Errorf(
					"%w: load session %q for %q: %w",
					acp.ErrLoadSessionFailed,
					opts.ResumeSessionID,
					opts.AgentName,
					&acpsdk.RequestError{Code: -32002, Message: "Resource not found"},
				)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
		}

		resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume(stale ACP session) error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("Stop(resumed) error = %v", err)
			}
		})

		prompt, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "continue after stale load")
		if err != nil {
			t.Fatalf("Prompt(resumed) error = %v", err)
		}
		collectEvents(t, prompt)
		assertResumeReplayEqualsPrunedEvents(t, h.driver.promptCalls[0].Message, eventsBeforeResume)
		assertContextRebuiltMarkerCount(t, readStoredEvents(t, resumed), 1)
	})

	// Invariant: a provider account/backend mismatch is a permanent load failure. Repeated instance
	// wakes try the stored provider thread once, leave one failure row and one recovery notice, keep
	// the transcript, and drain the queue on a fresh thread. Owner: session resume; canonical suite:
	// manager_resume_test.go. The ACP boundary is fake; the queue and instance rows use real SQLite.
	t.Run("Should replace a provider thread owned by another backend once across repeated instance wakes",
		func(t *testing.T) {
			t.Parallel()

			admissions := openManagerInputQueueStore(t)
			h := newHarness(
				t,
				WithSessionPromptAdmissionStore(admissions),
				WithSessionInputQueueStore(admissions),
			)
			registerManagerInputQueueWorkspace(t, admissions, h)
			main := createSession(t, h)
			registerManagerInputQueueSession(t, admissions, h, main)
			t.Cleanup(func() { reportSessionStop(t, h, main.ID) })
			if _, err := admissions.Instances().Adopt(t.Context(), agentinstance.Instance{
				ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: main.AgentName,
				PermissionCeiling: "{}", CreatedByKind: "human",
			}, main.ID, 10); err != nil {
				t.Fatal(err)
			}
			recordResumeReplayFixture(t, h.manager, main, "provider-mismatch-context")
			originalACP := main.Info().ACPSessionID
			if err := h.manager.Stop(t.Context(), main.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			eventsBeforeResume := readStoredEvents(t, main)
			if _, _, err := admissions.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
				ID: "provider-mismatch-queued", SessionID: main.ID, Text: "queued instance work",
				QueueCap: 3, Now: h.manager.now(),
			}); err != nil {
				t.Fatal(err)
			}
			h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
				if opts.ResumeSessionID != "" {
					return nil, providerMismatchLoadError(opts)
				}
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
			}

			for wake := range 3 {
				if err := h.manager.ReleaseInstanceInputs(t.Context(), main.ID); err != nil {
					t.Fatalf("ReleaseInstanceInputs(wake %d) error = %v", wake, err)
				}
			}
			waitForCondition(t, "queued instance input after provider mismatch", func() bool {
				return len(managerPromptCalls(h)) == 1
			})
			if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
				t.Fatal(err)
			}

			h.driver.mu.Lock()
			starts := append([]acp.StartOpts(nil), h.driver.startCalls...)
			h.driver.mu.Unlock()
			if len(starts) != 3 || starts[1].ResumeSessionID != originalACP || starts[2].ResumeSessionID != "" {
				t.Fatalf(
					"provider starts = %d, want create, one load of %q and one fresh thread",
					len(starts),
					originalACP,
				)
			}
			prompt := managerPromptCalls(h)[0].Message
			if strings.Count(prompt, resumeReplayOpenTag) != 1 ||
				!strings.Contains(prompt, "provider-mismatch-context") ||
				!strings.Contains(prompt, "queued instance work") {
				t.Fatalf("drained prompt lacks replayed context or queued work: %q", prompt)
			}
			resumed, ok := h.manager.Get(main.ID)
			if !ok {
				t.Fatal("recovered instance main is not active")
			}
			if got := resumed.Info().ACPSessionID; got == "" || got == originalACP {
				t.Fatalf("recovered ACPSessionID = %q, want a fresh provider thread", got)
			}
			events := readStoredEvents(t, resumed)
			failures := 0
			for _, event := range events {
				if event.Type == acp.EventTypeError {
					failures++
				}
			}
			if failures != 1 {
				t.Fatalf("load failure rows = %d, want 1", failures)
			}
			for _, original := range eventsBeforeResume {
				if !slices.ContainsFunc(events, func(event store.SessionEvent) bool {
					return event.ID == original.ID && event.Content == original.Content
				}) {
					t.Fatalf("provider mismatch recovery lost durable event %q", original.ID)
				}
			}
			messages, err := transcript.Assemble(events)
			if err != nil {
				t.Fatalf("transcript.Assemble(events) error = %v", err)
			}
			notices := 0
			for _, message := range messages {
				if message.Role == transcript.RoleSystem && message.Content == providerMismatchMarkerSummary {
					notices++
				}
			}
			if notices != 1 {
				t.Fatalf("provider mismatch notices = %d, want 1", notices)
			}
		})

	// Invariant: an unclassified session/load failure is transient. Each resume retries the stored
	// provider thread and never rotates to a fresh one. Owner: session resume; canonical suite:
	// manager_resume_test.go.
	t.Run("Should keep retrying the stored provider thread after a transient load failure", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		originalACP := session.Info().ACPSessionID
		if err := h.manager.Stop(t.Context(), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		var healthy atomic.Bool
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID == "" {
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
			}
			if healthy.Load() {
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, opts.ResumeSessionID), nil
			}
			return nil, acp.WrapFailure(store.FailureLoad, "ACP session/load failed", fmt.Errorf(
				"%w: load session %q for %q: %w",
				acp.ErrLoadSessionFailed,
				opts.ResumeSessionID,
				opts.AgentName,
				&acpsdk.RequestError{Code: -32603, Message: "Internal error"},
			))
		}

		for attempt := range 2 {
			if _, err := h.manager.Resume(t.Context(), session.ID); !errors.Is(err, acp.ErrLoadSessionFailed) {
				t.Fatalf("Resume(attempt %d) error = %v, want %v", attempt, err, acp.ErrLoadSessionFailed)
			}
			if got := derefString(readMeta(t, session.MetaPath()).ACPSessionID); got != originalACP {
				t.Fatalf("meta ACPSessionID after transient failure = %q, want %q", got, originalACP)
			}
		}
		healthy.Store(true)
		resumed, err := h.manager.Resume(t.Context(), session.ID)
		if err != nil {
			t.Fatalf("Resume(after transient failures) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })

		h.driver.mu.Lock()
		starts := append([]acp.StartOpts(nil), h.driver.startCalls...)
		h.driver.mu.Unlock()
		if len(starts) != 4 {
			t.Fatalf("provider starts = %d, want create and three loads", len(starts))
		}
		for _, start := range starts[1:] {
			if start.ResumeSessionID != originalACP {
				t.Fatalf("retry ResumeSessionID = %q, want %q", start.ResumeSessionID, originalACP)
			}
		}
		if got := resumed.Info().ACPSessionID; got != originalACP {
			t.Fatalf("resumed ACPSessionID = %q, want %q", got, originalACP)
		}
		assertContextRebuiltMarkerCount(t, readStoredEvents(t, resumed), 0)
	})

	t.Run("Should not stage replay when session load succeeds", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		recordResumeReplayFixture(t, h.manager, session, "loaded-context")
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume(load succeeds) error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("Stop(resumed) error = %v", err)
			}
		})

		prompt, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "continue loaded session")
		if err != nil {
			t.Fatalf("Prompt(resumed) error = %v", err)
		}
		collectEvents(t, prompt)
		if strings.Contains(h.driver.promptCalls[0].Message, "<compozy_context_replay>") {
			t.Fatalf("successful load prompt contains replay block: %q", h.driver.promptCalls[0].Message)
		}
		assertContextRebuiltMarkerCount(t, readStoredEvents(t, resumed), 0)
	})

	t.Run("Should retain replay until prompt delivery is fully prepared", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		recordResumeReplayFixture(t, h.manager, session, "retry-context")
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		eventsBeforeResume := readStoredEvents(t, session)
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID != "" {
				return nil, fmt.Errorf("%w: unsupported", acp.ErrAgentDoesNotSupportSession)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
		}

		resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume(load unsupported) error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("Stop(resumed) error = %v", err)
			}
		})

		h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return nil, errors.New("prompt dispatch rejected")
		}
		if _, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "first attempt"); err == nil ||
			!strings.Contains(err.Error(), "prompt dispatch rejected") {
			t.Fatalf("Prompt(rejected) error = %v, want dispatch rejection", err)
		}
		assertResumeReplayEqualsPrunedEvents(t, h.driver.promptCalls[0].Message, eventsBeforeResume)
		if replay := h.manager.pendingResumeReplay(resumed.ID); replay == "" {
			t.Fatal("pending resume replay = empty after rejected dispatch")
		}

		h.driver.promptHook = nil
		prepareErr := errors.New("delivery preparation failed")
		if _, err := h.manager.PromptWithOpts(testutil.Context(t), resumed.ID, PromptOpts{
			Message: "delivery attempt",
			PrepareDelivery: func(context.Context, PromptDeliveryInfo) error {
				return prepareErr
			},
		}); !errors.Is(err, prepareErr) {
			t.Fatalf("PromptWithOpts(delivery failure) error = %v, want %v", err, prepareErr)
		}
		assertResumeReplayEqualsPrunedEvents(t, h.driver.promptCalls[1].Message, eventsBeforeResume)
		if replay := h.manager.pendingResumeReplay(resumed.ID); replay == "" {
			t.Fatal("pending resume replay = empty after delivery preparation failure")
		}

		retry, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "retry accepted")
		if err != nil {
			t.Fatalf("Prompt(retry) error = %v", err)
		}
		collectEvents(t, retry)
		assertResumeReplayEqualsPrunedEvents(t, h.driver.promptCalls[2].Message, eventsBeforeResume)
		if replay := h.manager.pendingResumeReplay(resumed.ID); replay != "" {
			t.Fatalf("pending resume replay = %q, want consumed after accepted dispatch", replay)
		}
	})

	t.Run("Should keep accepted replay consumed after a transient acknowledgment write failure", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		target := createSession(t, h)
		recordResumeReplayFixture(t, h.manager, target, "accepted-replay-history")
		block, _, err := h.manager.buildResumeReplay(t.Context(), target)
		if err != nil {
			t.Fatal(err)
		}
		h.manager.stageResumeReplay(target.ID, block)
		if err := h.manager.persistSessionMetadataOnly(target); err != nil {
			t.Fatal(err)
		}
		target.replaceAdvertisedCommands([]store.SessionAdvertisedCommand{{Name: "compact"}}, h.manager.now())
		_, maintenance, err := h.manager.RequestCompaction(t.Context(), target.ID)
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, maintenance)

		metaPath := target.MetaPath()
		backup := metaPath + ".before-consumption"
		blocked := false
		restore := func() error {
			if !blocked {
				return nil
			}
			if err := os.Remove(metaPath); err != nil {
				return err
			}
			if err := os.Rename(backup, metaPath); err != nil {
				return err
			}
			blocked = false
			return nil
		}
		t.Cleanup(func() {
			if err := restore(); err != nil {
				t.Errorf("restore metadata: %v", err)
			}
		})
		source := make(chan acp.AgentEvent, 1)
		h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return source, nil
		}
		delivered, err := h.manager.PromptWithOpts(t.Context(), target.ID, PromptOpts{
			Message: "accepted ordinary prompt",
			PrepareDelivery: func(context.Context, PromptDeliveryInfo) error {
				if err := os.Rename(metaPath, backup); err != nil {
					return err
				}
				if err := os.Mkdir(metaPath, 0o700); err != nil {
					return errors.Join(err, os.Rename(backup, metaPath))
				}
				blocked = true
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		durablePending := readMeta(t, backup)
		if durablePending.PendingResumeReplayValue() != block {
			t.Fatal("failed acknowledgment unexpectedly changed durable pending replay")
		}
		effective := target.Meta()
		if h.manager.pendingResumeReplay(target.ID) != "" || effective.PendingResumeReplayValue() != "" {
			t.Fatal("accepted replay became deliverable again after metadata failure")
		}
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		source <- acp.AgentEvent{Type: acp.EventTypeDone, Timestamp: h.manager.now(), PromptStopReason: acp.PromptStopReasonEndTurn}
		close(source)
		collectEvents(t, delivered)
		h.driver.promptHook = nil
		next, err := h.manager.Prompt(t.Context(), target.ID, "next ordinary prompt")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, next)
		h.driver.mu.Lock()
		requests := slices.Clone(h.driver.promptCalls)
		h.driver.mu.Unlock()
		if requests[0].Message != "/compact" || !strings.Contains(requests[1].Message, "accepted-replay-history") ||
			strings.Contains(requests[2].Message, resumeReplayOpenTag) {
			t.Fatalf("maintenance and ordinary deliveries=%#v", requests)
		}
		if err := h.manager.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		acknowledged := readMeta(t, metaPath)
		if acknowledged.PendingResumeReplayValue() != "" {
			t.Fatal("later lifecycle write did not persist accepted replay consumption")
		}
	})

	t.Run("Should isolate replay to the resumed session", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		localSession := createSession(t, h)
		recordResumeReplayFixture(t, h.manager, localSession, "local-session-secret")
		if err := h.manager.Stop(testutil.Context(t), localSession.ID); err != nil {
			t.Fatalf("Stop(local) error = %v", err)
		}

		foreignRoot := filepath.Join(h.homePaths.HomeDir, "foreign-workspace")
		if err := os.MkdirAll(foreignRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(foreign workspace) error = %v", err)
		}
		foreignWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve(primary workspace) error = %v", err)
		}
		foreignWorkspace.ID = "ws-foreign"
		foreignWorkspace.WorkspaceID = "ws-foreign"
		foreignWorkspace.RootDir = foreignRoot
		foreignWorkspace.Name = "foreign-workspace"
		h.resolver.upsert(&foreignWorkspace)

		foreignSession, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: "ws-foreign",
		}))
		if err != nil {
			t.Fatalf("Create(foreign session) error = %v", err)
		}
		recordResumeReplayFixture(t, h.manager, foreignSession, "foreign-session-secret")
		if err := h.manager.Stop(testutil.Context(t), foreignSession.ID); err != nil {
			t.Fatalf("Stop(foreign) error = %v", err)
		}

		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID != "" {
				return nil, fmt.Errorf("%w: unsupported", acp.ErrAgentDoesNotSupportSession)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
		}

		resumed, err := h.manager.Resume(testutil.Context(t), localSession.ID)
		if err != nil {
			t.Fatalf("Resume(local) error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("Stop(resumed) error = %v", err)
			}
		})

		prompt, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "continue isolated session")
		if err != nil {
			t.Fatalf("Prompt(resumed) error = %v", err)
		}
		collectEvents(t, prompt)
		replay := resumeReplayMessagesFromPrompt(t, h.driver.promptCalls[0].Message)
		encoded, err := json.Marshal(replay)
		if err != nil {
			t.Fatalf("json.Marshal(replay) error = %v", err)
		}
		if !strings.Contains(string(encoded), "local-session-secret") {
			t.Fatalf("replay = %s, want local session context", encoded)
		}
		if strings.Contains(string(encoded), "foreign-session-secret") {
			t.Fatalf("replay = %s, contains foreign session context", encoded)
		}
	})

	t.Run("Should release fallback resources when marker persistence fails", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		session := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		stopCallsBeforeResume := h.driver.stopCalls

		var loadRejected atomic.Bool
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			if opts.ResumeSessionID != "" {
				loadRejected.Store(true)
				return nil, fmt.Errorf("%w: unsupported", acp.ErrAgentDoesNotSupportSession)
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-new-%d", sequence)), nil
		}
		var fallbackRecorder *markerFailingRecorder
		h.manager = newManagerWithHarness(t, h)
		open := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := open(ctx, owner, path)
			if err != nil || !loadRejected.Load() {
				return recorder, err
			}
			fallbackRecorder = &markerFailingRecorder{
				EventRecorder: recorder,
				failErr:       errors.New("marker write failed"),
			}
			return fallbackRecorder, nil
		}

		if _, err := h.manager.Resume(testutil.Context(t), session.ID); err == nil ||
			!strings.Contains(err.Error(), "marker write failed") {
			t.Fatalf("Resume(marker failure) error = %v, want marker write failure", err)
		}
		if fallbackRecorder == nil {
			t.Fatal("fallback recorder = nil, want opened fallback recorder")
		}
		if got, want := fallbackRecorder.closeCalls, 1; got != want {
			t.Fatalf("fallback recorder close calls = %d, want %d", got, want)
		}
		if got, want := h.driver.stopCalls, stopCallsBeforeResume+1; got != want {
			t.Fatalf("driver stop calls = %d, want %d", got, want)
		}
		if _, ok := h.manager.Get(session.ID); ok {
			t.Fatalf("Get(%q) found failed fallback session", session.ID)
		}
		if replay := h.manager.pendingResumeReplay(session.ID); replay != "" {
			t.Fatalf("pending resume replay = %q, want empty after failed start", replay)
		}
		if meta := readMeta(t, session.MetaPath()); meta.State != string(StateStopped) {
			t.Fatalf("meta state after marker failure = %q, want %q", meta.State, StateStopped)
		}
	})
}

func TestResumeFailsWhenWorkspaceCannotBeResolved(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	h.resolver.resolveErr = workspacepkg.ErrWorkspaceNotFound
	if _, err := h.manager.Resume(testutil.Context(t), session.ID); err == nil {
		t.Fatal("Resume(missing workspace) error = nil, want non-nil")
	} else if !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
		t.Fatalf("Resume(missing workspace) error = %v, want ErrWorkspaceNotFound", err)
	}
}

func TestResumePassesMergedSkillMCPServers(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	skillRegistry := newFakeSkillRegistry()
	skillRegistry.setSkills(h.workspaceID, []*skillspkg.Skill{
		{
			Enabled: true,
			Source:  skillspkg.SourceUser,
			Meta:    skillspkg.SkillMeta{Name: "resume-skill"},
			MCPServers: []skillspkg.MCPServerDecl{
				{Name: "resume-extra", Command: "resume-extra-command"},
			},
		},
	})
	h.manager = newManagerWithHarness(
		t,
		h,
		WithSkillRegistry(skillRegistry),
		WithMCPResolver(skillspkg.NewMCPResolver(nil)),
	)

	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	t.Cleanup(func() {
		reportSessionStop(t, h, resumed.ID)
	})

	got := h.driver.startCalls[1].MCPServers
	if len(got) != 1 {
		t.Fatalf("resume start MCPServers = %#v, want 1 entry", got)
	}
	if got[0].Name != "resume-extra" || got[0].Command != "resume-extra-command" {
		t.Fatalf("resume MCP server = %#v", got[0])
	}
	if got := skillRegistry.callCount(); got != 2 {
		t.Fatalf("skill registry call count after resume = %d, want 2", got)
	}
}

// prepareExitedResumeRecovery supplies real identity proof and the boot boundary
// for tests whose invariant is resuming a definitively ended runtime.
func prepareExitedResumeRecovery(t *testing.T, h *harness, session *Session) {
	t.Helper()
	started, err := procutil.StartedAt(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	previousIdentity := started.Add(-time.Hour)
	meta := readMeta(t, session.MetaPath())
	meta.Liveness = &store.SessionLivenessMeta{SubprocessPID: os.Getpid(), SubprocessStartedAt: &previousIdentity}
	if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
		t.Fatal(err)
	}
	h.manager = newManagerWithHarness(t, h)
	cleanupTestManager(t, h.manager)
	if err := h.manager.RecoverPendingStops(testutil.Context(t)); err != nil {
		t.Fatal(err)
	}
}

// TestResumeUpgradesPreFeatureLineageMetadata owns IT-019: session directories whose
// metadata predates lineage kinds resume with the kind the catalog backfill writes,
// keep their history, and persist the kind only on the next lifecycle write.
func TestResumeUpgradesPreFeatureLineageMetadata(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		lineage func(parentID string) *store.SessionLineage
		want    store.LineageKind
	}{
		{
			name:    "Should resume a parented session as provenance",
			lineage: func(parentID string) *store.SessionLineage { return &store.SessionLineage{ParentSessionID: parentID} },
			want:    store.LineageKindProvenance,
		},
		{
			name:    "Should resume a spawn-role session as spawn",
			lineage: func(string) *store.SessionLineage { return &store.SessionLineage{SpawnRole: "worker"} },
			want:    store.LineageKindSpawn,
		},
		{
			name:    "Should resume a root session without a kind",
			lineage: func(string) *store.SessionLineage { return nil },
			want:    store.LineageKindRoot,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t)
			parent := createSession(t, h)
			child, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName: "coder", Name: "pre-feature", Workspace: h.workspaceID, Lineage: tt.lineage(parent.ID),
			}))
			if err != nil {
				t.Fatalf("Create(child) error = %v", err)
			}
			events, err := h.manager.Prompt(testutil.Context(t), child.ID, "history survives the upgrade")
			if err != nil {
				t.Fatalf("Prompt(child) error = %v", err)
			}
			collectEvents(t, events)
			if err := h.manager.Stop(testutil.Context(t), child.ID); err != nil {
				t.Fatalf("Stop(child) error = %v", err)
			}
			metaPath := child.MetaPath()
			stripLineageKind(t, metaPath)

			resumed, err := h.manager.Resume(testutil.Context(t), child.ID)
			if err != nil {
				t.Fatalf("Resume(pre-feature child) error = %v", err)
			}
			if got := resumed.Info().Lineage; got == nil || got.Kind != tt.want {
				t.Fatalf("resumed lineage = %#v, want kind %q", got, tt.want)
			}
			page, err := h.manager.TranscriptPage(testutil.Context(t), child.ID, transcript.PageQuery{Limit: 20})
			if err != nil {
				t.Fatalf("TranscriptPage(resumed) error = %v", err)
			}
			if !slices.ContainsFunc(page.Entries, func(entry transcript.Entry) bool {
				return transcript.UIMessageText(entry.Message) == "history survives the upgrade"
			}) {
				t.Fatalf("resumed transcript = %#v, want the pre-upgrade user message", page.Entries)
			}
			if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("Stop(resumed) error = %v", err)
			}
			if got := readRawLineageKind(t, metaPath); got != string(tt.want) {
				t.Fatalf("persisted lineage kind after lifecycle write = %q, want %q", got, tt.want)
			}
		})
	}
}

func stripLineageKind(t *testing.T, metaPath string) {
	t.Helper()

	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("ReadFile(meta) error = %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("json.Unmarshal(meta) error = %v", err)
	}
	if lineage, ok := document["lineage"].(map[string]any); ok {
		delete(lineage, "kind")
	}
	stripped, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatalf("json.MarshalIndent(meta) error = %v", err)
	}
	if err := os.WriteFile(metaPath, stripped, 0o644); err != nil {
		t.Fatalf("WriteFile(meta) error = %v", err)
	}
	if got := readRawLineageKind(t, metaPath); got != "" {
		t.Fatalf("stripped lineage kind = %q, want absent", got)
	}
}

func readRawLineageKind(t *testing.T, metaPath string) string {
	t.Helper()

	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("ReadFile(meta) error = %v", err)
	}
	var document struct {
		Lineage *struct {
			Kind string `json:"kind"`
		} `json:"lineage"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("json.Unmarshal(meta) error = %v", err)
	}
	if document.Lineage == nil {
		return ""
	}
	return document.Lineage.Kind
}

func setReviewerChain(t *testing.T, h *harness, chain ...compozyconfig.RoleFallback) {
	t.Helper()
	workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	for index := range workspace.Agents {
		if workspace.Agents[index].Name == "reviewer" {
			workspace.Agents[index].FallbackChain = chain
		}
	}
	h.resolver.upsert(&workspace)
}

func lastStartCall(h *harness) acp.StartOpts {
	h.driver.mu.Lock()
	defer h.driver.mu.Unlock()
	return h.driver.startCalls[len(h.driver.startCalls)-1]
}

// Invariant: resume loads the native id only on a configured route that matches the
// accepted binding record; otherwise the id is cleared and context replay runs on the
// primary route (IT-005, UT-026, UT-027, UT-029).
func TestResumeAcceptedRouteAffinity(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse resuming a historical coordinator session after persisted stop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		installFallbackAgent(t, h)
		route := claudeSeatOneRoute(h)
		created, err := h.manager.Create(t.Context(), new(CreateOpts{
			AgentName: "reviewer",
			Workspace: h.workspaceID,
			Type:      SessionTypeCoordinator,
			Lineage: &store.SessionLineage{
				SpawnRole:    string(SessionTypeCoordinator),
				TTLExpiresAt: new(h.manager.now().UTC().Add(time.Hour)),
			},
			Provider:   route.Provider,
			Model:      route.Model,
			Command:    route.Command,
			ChainOwner: ChainOwnerCaller,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), created.ID); err != nil {
			t.Fatal(err)
		}
		resumed, err := h.manager.Resume(t.Context(), created.ID)
		if resumed != nil || !errors.Is(err, ErrCoordinatorSessionRetired) {
			t.Fatalf("Resume(coordinator) = (%#v, %v), want nil and ErrCoordinatorSessionRetired", resumed, err)
		}
	})

	createOnSeatOne := func(t *testing.T, h *harness) *Session {
		t.Helper()
		installFallbackAgent(t, h, claudeSeatOneRoute(h), codexRoute(h))
		refuseStartCommands(h, map[string]error{fallbackSeatZero: rateLimitRefusal()})
		created, err := h.manager.Create(
			testutil.Context(t),
			new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatalf("Create(reviewer) error = %v", err)
		}
		meta := readMeta(t, created.MetaPath())
		if meta.AcceptedRoute == nil || meta.AcceptedRoute.Attempt != 1 || derefString(meta.ACPSessionID) != "acp-2" {
			t.Fatalf(
				"accepted route = %#v acp=%v, want seat one (attempt 1) with acp-2",
				meta.AcceptedRoute,
				meta.ACPSessionID,
			)
		}
		if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		return created
	}

	t.Run("Should resume on the matching route by record even when the chain is reordered", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createOnSeatOne(t, h)
		setReviewerChain(t, h, codexRoute(h), claudeSeatOneRoute(h))
		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.Command != fallbackSeatOne || call.ResumeSessionID != "acp-2" {
			t.Fatalf("resume start = %q/%q, want seat one loading acp-2", call.Command, call.ResumeSessionID)
		}
		meta := readMeta(t, resumed.MetaPath())
		if meta.AcceptedRoute == nil ||
			meta.AcceptedRoute.CommandFingerprint != providerCommandFingerprint(fallbackSeatOne) {
			t.Fatalf("accepted route after resume = %#v, want seat one", meta.AcceptedRoute)
		}
	})

	for _, tc := range []struct {
		name  string
		chain func(*harness) []compozyconfig.RoleFallback
	}{
		{name: "Should replay context on the primary route when the accepted route was removed", chain: func(h *harness) []compozyconfig.RoleFallback {
			return []compozyconfig.RoleFallback{codexRoute(h)}
		}},
		{name: "Should replay context on the primary route when the accepted route command changed", chain: func(h *harness) []compozyconfig.RoleFallback {
			edited := claudeSeatOneRoute(h)
			edited.Command = "SEAT=9 claude --acp"
			return []compozyconfig.RoleFallback{edited, codexRoute(h)}
		}},
		{name: "Should replay context when the accepted route session environment changed", chain: func(h *harness) []compozyconfig.RoleFallback {
			edited := claudeSeatOneRoute(h)
			edited.SessionEnv = compozyconfig.SessionEnv{
				"GH_TOKEN": {Ref: "env:OTHER_ACCOUNT_TOKEN", Required: true},
			}
			return []compozyconfig.RoleFallback{edited, codexRoute(h)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			logs := newCaptureLogHandler()
			h := newHarness(t, WithLogger(slog.New(logs)))
			created := createOnSeatOne(t, h)
			setReviewerChain(t, h, tc.chain(h)...)
			refuseStartCommands(h, nil)
			resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
			if err != nil {
				t.Fatalf("Resume() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
			call := lastStartCall(h)
			if call.Command != fallbackSeatZero || call.ResumeSessionID != "" {
				t.Fatalf(
					"resume start = %q/%q, want the primary route without a native id",
					call.Command,
					call.ResumeSessionID,
				)
			}
			record, ok := logs.FindByMessage("session.fallback.route_missing")
			if !ok || record.Level != slog.LevelInfo {
				t.Fatalf("route_missing log = %#v (found %t), want one info record", record, ok)
			}
			assertCapturedLogAttr(
				t,
				record,
				"accepted_route.command_fingerprint",
				providerCommandFingerprint(fallbackSeatOne),
			)
			marker := requireTranscriptMarker(t, h.manager, created.ID, transcript.MarkerSessionRecovered)
			if got := marker.Evidence["fallback_reason"]; got != acceptedRouteMissingReason {
				t.Fatalf("context rebuilt reason = %v, want %s", got, acceptedRouteMissingReason)
			}
			if _, found := logs.FindByMessage("session.resume.context_replay_fallback"); found {
				t.Fatal("recoverFailedResumeStart ran for an affinity mismatch")
			}
		})
	}

	t.Run("Should reset the removed route's speed and ACP options when resuming on the primary route",
		func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			seatOne := claudeSeatOneRoute(h)
			seatOne.Speed = speedpkg.SpeedFast
			seatOne.ACPOptions = []compozyconfig.ACPOptionSelection{{ID: "route_mode", ValueID: "seat_one"}}
			installFallbackAgent(t, h, seatOne, codexRoute(h))
			refuseStartCommands(h, map[string]error{fallbackSeatZero: rateLimitRefusal()})
			created, err := h.manager.Create(
				testutil.Context(t),
				new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
			)
			if err != nil {
				t.Fatalf("Create(reviewer) error = %v", err)
			}
			if call := lastStartCall(h); call.Command != fallbackSeatOne || call.Speed != speedpkg.SpeedFast ||
				!hasACPOption(call.ACPOptions, "route_mode") {
				t.Fatalf("accepted start = %q speed=%q options=%+v, want seat one fast with its option",
					call.Command, call.Speed, call.ACPOptions)
			}
			if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			setReviewerChain(t, h, codexRoute(h))
			refuseStartCommands(h, nil)
			resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
			if err != nil {
				t.Fatalf("Resume() error = %v", err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
			call := lastStartCall(h)
			if call.Command != fallbackSeatZero || call.ResumeSessionID != "" {
				t.Fatalf("resume start = %q/%q, want the primary route without a native id",
					call.Command, call.ResumeSessionID)
			}
			if call.Speed == speedpkg.SpeedFast || hasACPOption(call.ACPOptions, "route_mode") {
				t.Fatalf("primary resume speed=%q options=%+v, want the primary runtime without the removed route's",
					call.Speed, call.ACPOptions)
			}
		})

	t.Run("Should resume old metadata without an accepted route unchanged", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		session := createSession(t, h)
		originalACP := session.Info().ACPSessionID
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		meta := readMeta(t, session.MetaPath())
		meta.AcceptedRoute = nil
		if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		raw, err := os.ReadFile(session.MetaPath())
		if err != nil || strings.Contains(string(raw), "accepted_route") {
			t.Fatalf("previous-release meta fixture = %s (error %v), want no accepted_route", raw, err)
		}
		resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		if got := lastStartCall(h).ResumeSessionID; got != originalACP || originalACP == "" {
			t.Fatalf("resume ResumeSessionID = %q, want stored %q", got, originalACP)
		}
	})
}

// Invariant: a resume whose accepted route no longer matches keeps the logical session,
// transcript, and retained intent. A genuine selected runtime reconstructs the ACP options;
// without one, recorded options are retained verbatim because the old derived approval mode
// and an explicit selection of the same option are indistinguishable in storage. The native
// bind validates them and refuses an incompatible value with reselection guidance (IT-002).
func TestResumeRouteChangeRebuildsEffectiveOptions(t *testing.T) {
	t.Parallel()

	const (
		legacyRoute = "agy_acp_server.par --uid="
		nativeRoute = "agy acp"
	)
	createAgySession := func(
		t *testing.T,
		h *harness,
		permissions compozyconfig.PermissionMode,
		options []compozyconfig.ACPOptionSelection,
	) *Session {
		t.Helper()
		installAgyAgent(t, h, legacyRoute, "gemini-4-hydrogen", "xhigh", options)
		return createStoppedPromptSession(t, h, &CreateOpts{
			AgentName: agyResumeAgentName, Permissions: permissions,
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
			Speed: speedpkg.SpeedFast,
		})
	}

	t.Run("Should retain recorded options and keep authored options on a changed command", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createAgySession(
			t, h, compozyconfig.PermissionModeApproveAll,
			[]compozyconfig.ACPOptionSelection{{ID: "sandbox", ValueID: "strict"}},
		)
		before := readMeta(t, created.MetaPath())
		writeLegacyEffectiveOptions(t, created,
			store.SessionACPOptionSelection{ID: "mode", ValueID: "plan"},
			store.SessionACPOptionSelection{ID: "thought_level", ValueID: "xhigh"},
		)
		setResumeAgentCommand(t, h, agyResumeAgentName, nativeRoute)

		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.Command != nativeRoute || call.ResumeSessionID != "" {
			t.Fatalf("resume start = %q/%q, want the new route without a native id",
				call.Command, call.ResumeSessionID)
		}
		if acpOptionValue(call.ACPOptions, "mode") != "plan" {
			t.Fatalf("resume ACP options = %+v, want the recorded mode retained", call.ACPOptions)
		}
		if acpOptionValue(call.ACPOptions, "thought_level") != "xhigh" {
			t.Fatalf("resume ACP options = %+v, want the recorded option retained", call.ACPOptions)
		}
		if acpOptionValue(call.ACPOptions, "sandbox") != "strict" {
			t.Fatalf("resume ACP options = %+v, want the authored agent option", call.ACPOptions)
		}
		if call.ReasoningEffort != "xhigh" || call.Speed != speedpkg.SpeedFast {
			t.Fatalf("resume effort/speed = %q/%q, want xhigh/fast", call.ReasoningEffort, call.Speed)
		}
		assertTranscriptMessage(t, h.manager, created.ID, "keep the legacy transcript")
		marker := requireTranscriptMarker(t, h.manager, created.ID, transcript.MarkerSessionRecovered)
		if got := marker.Evidence["fallback_reason"]; got != acceptedRouteMissingReason {
			t.Fatalf("context rebuilt reason = %v, want %s", got, acceptedRouteMissingReason)
		}
		after := readMeta(t, created.MetaPath())
		if after.ID != before.ID || after.Model != "gemini-4-hydrogen" ||
			after.ReasoningEffort != "xhigh" || after.Speed != speedpkg.SpeedFast {
			t.Fatalf("resume metadata = %#v, want the logical session and typed intent", after)
		}
		if !creationRecordsUnchanged(&before, &after) {
			t.Fatalf(
				"creation records changed: before %#v after %#v",
				before.CreationProfileRef,
				after.CreationProfileRef,
			)
		}
		if after.AcceptedRoute == nil ||
			after.AcceptedRoute.CommandFingerprint != providerCommandFingerprint(nativeRoute) {
			t.Fatalf("accepted route after replay = %#v, want the new command", after.AcceptedRoute)
		}

		if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
			t.Fatalf("Stop(resumed) error = %v", err)
		}
		newID := derefString(readMeta(t, created.MetaPath()).ACPSessionID)
		restored, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume(new route) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, restored.ID) })
		if got := lastStartCall(h).ResumeSessionID; newID == "" || got != newID {
			t.Fatalf("second resume native id = %q, want the accepted %q", got, newID)
		}
	})

	t.Run("Should preserve an explicitly selected yolo for exact validation", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createAgySession(t, h, compozyconfig.PermissionModeApproveAll, nil)
		before := readMeta(t, created.MetaPath())
		writeLegacyEffectiveOptions(t, created,
			store.SessionACPOptionSelection{ID: "mode", ValueID: "yolo"},
		)
		selection := RuntimeSelection{
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
			Speed: speedpkg.SpeedFast,
			ACPOptions: []acp.SessionConfigOptionSelection{
				{ID: "mode", ValueID: "yolo"},
				{ID: "sandbox", ValueID: "explicit"},
			},
		}
		if _, err := h.manager.SetRuntimeSelection(testutil.Context(t), created.ID, selection, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		setResumeAgentCommand(t, h, agyResumeAgentName, nativeRoute)

		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.ResumeSessionID != "" {
			t.Fatalf("resume native id = %q, want replay on the new route", call.ResumeSessionID)
		}
		if acpOptionValue(call.ACPOptions, "mode") != "yolo" ||
			acpOptionValue(call.ACPOptions, "sandbox") != "explicit" {
			t.Fatalf("resume ACP options = %+v, want the explicit selection intact", call.ACPOptions)
		}
		if call.ReasoningEffort != "xhigh" {
			t.Fatalf("resume effort = %q, want xhigh without a lower-effort fallback", call.ReasoningEffort)
		}
		after := readMeta(t, created.MetaPath())
		selected, revision := store.SessionRuntimeSelectionStateValues(after.RuntimeSelectionValue())
		if revision != 1 || selected == nil || storeOptionValue(selected.ACPOptions, "mode") != "yolo" {
			t.Fatalf("persisted selection = %#v revision %d, want the explicit yolo retained", selected, revision)
		}
		if !creationRecordsUnchanged(&before, &after) {
			t.Fatal("an explicit option changed the creation records")
		}
	})

	t.Run("Should replay an AGY session that has no verifiable accepted route", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createAgySession(t, h, compozyconfig.PermissionModeApproveReads, nil)
		meta := readMeta(t, created.MetaPath())
		originalACP := derefString(meta.ACPSessionID)
		meta.AcceptedRoute = nil
		meta.SetACPOptions([]store.SessionACPOptionSelection{{ID: "sandbox", ValueID: "kept"}})
		if err := store.WriteSessionMeta(created.MetaPath(), &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}

		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.ResumeSessionID != "" || originalACP == "" {
			t.Fatalf("resume native id = %q, want replay instead of the unverified %q",
				call.ResumeSessionID, originalACP)
		}
		if got := acpOptionValue(call.ACPOptions, "sandbox"); got != "kept" {
			t.Fatalf("resume ACP options = %+v, want the recorded explicit option kept", call.ACPOptions)
		}
		assertTranscriptMessage(t, h.manager, created.ID, "keep the legacy transcript")
		marker := requireTranscriptMarker(t, h.manager, created.ID, transcript.MarkerSessionRecovered)
		if got := marker.Evidence["fallback_reason"]; got != unverifiedNativeRouteReason {
			t.Fatalf("context rebuilt reason = %v, want %s", got, unverifiedNativeRouteReason)
		}
	})

	t.Run("Should apply a confirmed selection over ambiguous options on an unverified route", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createAgySession(t, h, compozyconfig.PermissionModeApproveAll, nil)
		meta := readMeta(t, created.MetaPath())
		meta.AcceptedRoute = nil
		meta.SetACPOptions([]store.SessionACPOptionSelection{{ID: "mode", ValueID: "yolo"}})
		if err := store.WriteSessionMeta(created.MetaPath(), &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		if _, err := h.manager.SetRuntimeSelection(testutil.Context(t), created.ID, RuntimeSelection{
			Provider:        agyProviderName,
			Model:           "gemini-4-hydrogen",
			ReasoningEffort: "xhigh",
			ACPOptions:      []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}},
		}, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.ResumeSessionID != "" || acpOptionValue(call.ACPOptions, "mode") != "plan" {
			t.Fatalf("resume start = %q/%+v, want replay with the confirmed plan over the retained yolo",
				call.ResumeSessionID, call.ACPOptions)
		}
	})

	t.Run("Should retain all state when the new route reports missing auth before retry", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createAgySession(t, h, compozyconfig.PermissionModeApproveReads, nil)
		before := readMeta(t, created.MetaPath())
		setResumeAgentCommand(t, h, agyResumeAgentName, nativeRoute)
		h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
			// ACP reserves -32000 for auth_required.
			return nil, &acpsdk.RequestError{Code: -32000, Message: "authentication required"}
		}
		if _, err := h.manager.Resume(testutil.Context(t), created.ID); err == nil || !acp.IsAuthRequiredError(err) {
			t.Fatalf("Resume(missing auth) error = %v, want the auth-required failure", err)
		}
		after := readMeta(t, created.MetaPath())
		if derefString(after.ACPSessionID) != derefString(before.ACPSessionID) ||
			after.AcceptedRoute == nil || after.AcceptedRoute.CommandFingerprint != before.AcceptedRoute.CommandFingerprint {
			t.Fatalf("failed resume changed the binding: %#v", after.AcceptedRoute)
		}
		if after.Model != before.Model || after.ReasoningEffort != before.ReasoningEffort ||
			after.Speed != before.Speed || !creationRecordsUnchanged(&before, &after) {
			t.Fatal("failed resume changed the retained runtime intent")
		}
		assertTranscriptMessage(t, h.manager, created.ID, "keep the legacy transcript")

		h.driver.startHook = nil
		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume(retry) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		if got := lastStartCall(h).ResumeSessionID; got != "" {
			t.Fatalf("retry native id = %q, want replay on the new route", got)
		}
		assertTranscriptMessage(t, h.manager, created.ID, "keep the legacy transcript")
	})

	t.Run("Should keep a matching explicit standalone route eligible for native restore", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createAgySession(t, h, compozyconfig.PermissionModeApproveReads, nil)
		original := derefString(readMeta(t, created.MetaPath()).ACPSessionID)
		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if original == "" || call.ResumeSessionID != original || call.Command != legacyRoute {
			t.Fatalf("resume start = %q/%q, want the accepted standalone route %q",
				call.Command, call.ResumeSessionID, original)
		}
	})

	t.Run("Should retain a first-prompt user mode when no selected runtime was recorded", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		installAgyAgent(t, h, legacyRoute, "gemini-4-hydrogen", "xhigh", nil)
		accepted, err := h.manager.CreateAccepted(testutil.Context(t), &CreateAcceptedOpts{Session: CreateOpts{
			AgentName: agyResumeAgentName, Workspace: h.workspaceID,
		}})
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		result, err := h.manager.SendPrompt(testutil.Context(t), accepted.ID, SendPromptOpts{
			Message: "keep the legacy transcript",
			Runtime: &RuntimeSelection{
				Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
				Speed: speedpkg.SpeedNormal,
				ACPOptions: []acp.SessionConfigOptionSelection{
					{ID: "mode", ValueID: "plan"},
				},
			},
			Caller: PromptCaller{Kind: "human", ID: "operator", Source: "http"},
		})
		if err != nil {
			t.Fatalf("SendPrompt() error = %v", err)
		}
		collectEvents(t, result.Events)
		session, ok := h.manager.Get(accepted.ID)
		if !ok {
			t.Fatalf("Get(%q) = missing after the first prompt", accepted.ID)
		}
		if err := h.manager.Stop(testutil.Context(t), accepted.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		meta := readMeta(t, session.MetaPath())
		selected, revision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
		if selected != nil || revision != 0 {
			t.Fatalf("first-prompt selection = %#v revision %d, want no recorded selection", selected, revision)
		}
		if meta.Model != "gemini-4-hydrogen" || meta.ReasoningEffort != "xhigh" {
			t.Fatalf("first-prompt intent = %q/%q, want hydrogen/xhigh", meta.Model, meta.ReasoningEffort)
		}
		if got := storeOptionValue(meta.ACPOptionsValue(), "mode"); got != "plan" {
			t.Fatalf("first-prompt options = %+v, want the user mode recorded", meta.ACPOptionsValue())
		}
		setResumeAgentCommand(t, h, agyResumeAgentName, nativeRoute)

		resumed, err := h.manager.Resume(testutil.Context(t), accepted.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.Command != nativeRoute || call.ResumeSessionID != "" {
			t.Fatalf("resume start = %q/%q, want replay on the new route",
				call.Command, call.ResumeSessionID)
		}
		if got := acpOptionValue(call.ACPOptions, "mode"); got != "plan" {
			t.Fatalf("resume ACP options = %+v, want the first-prompt mode retained", call.ACPOptions)
		}
		if call.ReasoningEffort != "xhigh" || call.Speed != speedpkg.SpeedNormal {
			t.Fatalf("resume effort/speed = %q/%q, want xhigh/normal", call.ReasoningEffort, call.Speed)
		}
		assertTranscriptMessage(t, h.manager, accepted.ID, "keep the legacy transcript")
		after := readMeta(t, session.MetaPath())
		if after.Model != "gemini-4-hydrogen" || after.ReasoningEffort != "xhigh" {
			t.Fatalf("resume metadata = %q/%q, want the typed prompt intent",
				after.Model, after.ReasoningEffort)
		}
	})

	t.Run("Should keep a non-AGY recorded option across its own route change", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		setResumeAgentCommand(t, h, "coder", "claude-legacy --acp")
		created := createStoppedPromptSession(t, h, &CreateOpts{
			AgentName: "coder", Permissions: compozyconfig.PermissionModeApproveAll,
		})
		writeLegacyEffectiveOptions(t, created, store.SessionACPOptionSelection{ID: "sandbox", ValueID: "legacy"})
		setResumeAgentCommand(t, h, "coder", "claude --acp")

		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.Command != "claude --acp" || call.ResumeSessionID != "" {
			t.Fatalf("resume start = %q/%q, want the new non-AGY route without a native id",
				call.Command, call.ResumeSessionID)
		}
		if got := acpOptionValue(call.ACPOptions, "sandbox"); got != "legacy" {
			t.Fatalf("non-AGY resume ACP options = %+v, want the recorded option untouched", call.ACPOptions)
		}
	})

	t.Run("Should retain an explicit CreateOpts mode when no selected runtime was recorded", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		installAgyAgent(t, h, legacyRoute, "gemini-4-hydrogen", "xhigh", nil)
		created := createStoppedPromptSession(t, h, &CreateOpts{
			AgentName: agyResumeAgentName, Permissions: compozyconfig.PermissionModeApproveAll,
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
			Speed:      speedpkg.SpeedFast,
			ACPOptions: []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}},
		})
		before := readMeta(t, created.MetaPath())
		if selected, _ := store.SessionRuntimeSelectionStateValues(before.RuntimeSelectionValue()); selected != nil {
			t.Fatalf("fixture selected runtime = %#v, want no selection witness", selected)
		}
		if got := storeOptionValue(before.ACPOptionsValue(), "mode"); got != "plan" {
			t.Fatalf("persisted options = %+v, want the create request mode", before.ACPOptionsValue())
		}
		setResumeAgentCommand(t, h, agyResumeAgentName, nativeRoute)

		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		if got := acpOptionValue(lastStartCall(h).ACPOptions, "mode"); got != "plan" {
			t.Fatalf("resume ACP options = %+v, want the create request mode retained",
				lastStartCall(h).ACPOptions)
		}
		after := readMeta(t, created.MetaPath())
		if !creationRecordsUnchanged(&before, &after) {
			t.Fatal("the route change rewrote the creation record")
		}
	})

	t.Run("Should refuse incompatible retained options and guide runtime reselection", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		installAgyAgent(t, h, legacyRoute, "gemini-4-hydrogen", "xhigh", nil)
		// The agent's own level stays below the session's approve-all so the pre-native provider
		// mapping, removed by the co-shipped launch-policy change, cannot re-add the mode.
		setResumeAgentPermissions(t, h, agyResumeAgentName, compozyconfig.PermissionModeApproveReads)
		created := createStoppedPromptSession(t, h, &CreateOpts{
			AgentName: agyResumeAgentName, Permissions: compozyconfig.PermissionModeApproveAll,
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
			Speed:      speedpkg.SpeedFast,
			ACPOptions: []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}},
		})
		before := readMeta(t, created.MetaPath())
		if selected, _ := store.SessionRuntimeSelectionStateValues(before.RuntimeSelectionValue()); selected != nil {
			t.Fatalf("fixture selected runtime = %#v, want no selection witness", selected)
		}
		setResumeAgentCommand(t, h, agyResumeAgentName, nativeRoute)
		h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
			// The current route refuses a retained mode it does not advertise.
			return nil, fmt.Errorf("%w: config option %q does not allow value %q",
				acp.ErrSessionConfigOptionRejected, "mode", "plan")
		}

		_, err := h.manager.Resume(testutil.Context(t), created.ID)
		if !errors.Is(err, acp.ErrSessionConfigOptionRejected) ||
			!strings.Contains(err.Error(), "reselect this session's runtime") {
			t.Fatalf("Resume(refused) error = %v, want the reselection guidance", err)
		}
		call := lastStartCall(h)
		if call.Command != nativeRoute || acpOptionValue(call.ACPOptions, "mode") != "plan" {
			t.Fatalf("refused start = %q/%+v, want the recorded option retained",
				call.Command, call.ACPOptions)
		}
		after := readMeta(t, created.MetaPath())
		if derefString(after.ACPSessionID) != derefString(before.ACPSessionID) ||
			after.AcceptedRoute == nil || before.AcceptedRoute == nil ||
			after.AcceptedRoute.CommandFingerprint != before.AcceptedRoute.CommandFingerprint ||
			storeOptionValue(after.ACPOptionsValue(), "mode") != "plan" ||
			!creationRecordsUnchanged(&before, &after) {
			t.Fatalf("refused resume changed retained state: %#v", after)
		}
		selected, revision := store.SessionRuntimeSelectionStateValues(after.RuntimeSelectionValue())
		if selected != nil || revision != 0 {
			t.Fatalf("refused resume recorded a selection = %#v revision %d", selected, revision)
		}
		assertTranscriptMessage(t, h.manager, created.ID, "keep the legacy transcript")

		if _, err := h.manager.SetRuntimeSelection(testutil.Context(t), created.ID, RuntimeSelection{
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
			ACPOptions: nil,
		}, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		h.driver.startHook = nil
		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume(reselected) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call = lastStartCall(h)
		if call.Command != nativeRoute || call.ResumeSessionID != "" {
			t.Fatalf("reselected start = %q/%q, want a fresh native bind",
				call.Command, call.ResumeSessionID)
		}
		if acpOptionValue(call.ACPOptions, "mode") != "" {
			t.Fatalf("reselected ACP options = %+v, want the confirmed empty selection", call.ACPOptions)
		}
		if call.ReasoningEffort != "xhigh" {
			t.Fatalf("reselected effort = %q, want the confirmed xhigh", call.ReasoningEffort)
		}
		after = readMeta(t, created.MetaPath())
		confirmed, confirmedRevision := store.SessionRuntimeSelectionStateValues(after.RuntimeSelectionValue())
		if confirmedRevision != 1 || confirmed == nil || len(confirmed.ACPOptions) != 0 {
			t.Fatalf("confirmed selection = %#v revision %d, want the empty confirmed intent",
				confirmed, confirmedRevision)
		}
		if !creationRecordsUnchanged(&before, &after) {
			t.Fatal("the confirmed reselection rewrote the creation record")
		}
		assertTranscriptMessage(t, h.manager, created.ID, "keep the legacy transcript")
	})

	t.Run("Should point an agent-definition option refusal at the agent definition", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		installAgyAgent(t, h, legacyRoute, "gemini-4-hydrogen", "xhigh",
			[]compozyconfig.ACPOptionSelection{{ID: "mode", ValueID: "plan"}})
		created := createStoppedPromptSession(t, h, &CreateOpts{
			AgentName: agyResumeAgentName, Permissions: compozyconfig.PermissionModeApproveAll,
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
		})
		// A confirmed empty selection cannot remove the agent's own mode, so reselection is no repair.
		if _, err := h.manager.SetRuntimeSelection(testutil.Context(t), created.ID, RuntimeSelection{
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
		}, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		setResumeAgentCommand(t, h, agyResumeAgentName, nativeRoute)
		h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
			return nil, fmt.Errorf("%w: config option %q does not allow value %q",
				acp.ErrSessionConfigOptionRejected, "mode", "plan")
		}

		_, err := h.manager.Resume(testutil.Context(t), created.ID)
		if !errors.Is(err, ErrAgentACPOptionRejected) || !errors.Is(err, acp.ErrSessionConfigOptionRejected) ||
			strings.Contains(err.Error(), "reselect this session's runtime") {
			t.Fatalf("Resume(agent option refused) error = %v, want agent-definition guidance", err)
		}
		if got := acpOptionValue(lastStartCall(h).ACPOptions, "mode"); got != "plan" {
			t.Fatalf("refused start ACP options = %+v, want the agent's plan mode", lastStartCall(h).ACPOptions)
		}
	})

	t.Run("Should apply a confirmed AGY selection when the accepted route still matches", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		installAgyAgent(t, h, nativeRoute, "gemini-4-hydrogen", "xhigh", nil)
		created := createStoppedPromptSession(t, h, &CreateOpts{
			AgentName: agyResumeAgentName, Permissions: compozyconfig.PermissionModeApproveAll,
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
			ACPOptions: []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}},
		})
		if _, err := h.manager.SetRuntimeSelection(testutil.Context(t), created.ID, RuntimeSelection{
			Provider: agyProviderName, Model: "gemini-4-hydrogen", ReasoningEffort: "xhigh",
		}, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}

		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, resumed.ID) })
		call := lastStartCall(h)
		if call.Command != nativeRoute {
			t.Fatalf("resume command = %q, want the unchanged native route", call.Command)
		}
		if got := acpOptionValue(call.ACPOptions, "mode"); got != "" {
			t.Fatalf("resume ACP options = %+v, want the confirmed empty selection", call.ACPOptions)
		}
	})

	t.Run("Should apply a confirmed AGY selection when no native session was bound", func(t *testing.T) {
		t.Parallel()
		spec := &sessionStartSpec{
			startAction:     sessionStartActionResume,
			provider:        agyProviderName,
			acpOptions:      []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}},
			selectedRuntime: &RuntimeSelection{Provider: agyProviderName},
		}
		if err := (&Manager{}).applyResumeRouteAffinity(
			testutil.Context(t),
			spec,
			compozyconfig.AgentDef{},
		); err != nil {
			t.Fatal(err)
		}
		if len(spec.acpOptions) != 0 || spec.resumeReplay {
			t.Fatalf("resume spec = options %+v replay %v, want the confirmed empty selection without replay",
				spec.acpOptions, spec.resumeReplay)
		}
	})
}

// TestResumeOptionSourceGuidance proves an AGY option refusal names the repair that can clear
// it for every resume attempt, including the context-replay retry. Owner: session resume.
func TestResumeOptionSourceGuidance(t *testing.T) {
	t.Parallel()

	refusal := fmt.Errorf("%w: config option %q does not allow value %q",
		acp.ErrSessionConfigOptionRejected, "mode", "plan")
	modeRefusal := fmt.Errorf("%w: %w: apply session mode %q",
		acp.ErrSessionConfigOptionRejected, acp.ErrSessionModeRejected, "auto")
	plan := []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}}
	for _, tc := range []struct {
		name         string
		spec         *sessionStartSpec
		refusal      error
		wantReselect bool
		wantAgent    bool
	}{
		{
			name:         "Should guide reselection for retained options without a selection witness",
			spec:         &sessionStartSpec{provider: agyProviderName, acpOptions: plan},
			wantReselect: true,
		},
		{
			name: "Should guide the agent definition when the session supplies no options",
			spec: &sessionStartSpec{
				provider: agyProviderName, acpOptions: plan,
				selectedRuntime: &RuntimeSelection{Provider: agyProviderName},
			},
			wantAgent: true,
		},
		{
			name: "Should keep the raw refusal for confirmed session options",
			spec: &sessionStartSpec{
				provider:        agyProviderName,
				selectedRuntime: &RuntimeSelection{Provider: agyProviderName, ACPOptions: plan},
			},
		},
		{
			name: "Should leave other providers unchanged",
			spec: &sessionStartSpec{provider: "codex", acpOptions: plan},
		},
		{
			name: "Should not blame the agent definition for a refused policy mode",
			spec: &sessionStartSpec{
				provider:        agyProviderName,
				selectedRuntime: &RuntimeSelection{Provider: agyProviderName},
			},
			refusal: modeRefusal,
		},
		{
			name:    "Should not ask for reselection for a refused policy mode",
			spec:    &sessionStartSpec{provider: agyProviderName, acpOptions: plan},
			refusal: modeRefusal,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			input := tc.refusal
			if input == nil {
				input = refusal
			}
			err := captureResumeOptionSource(tc.spec).guide(input)
			if !errors.Is(err, acp.ErrSessionConfigOptionRejected) {
				t.Fatalf("guide() error = %v, want the original refusal kept", err)
			}
			if got := strings.Contains(err.Error(), "reselect this session's runtime"); got != tc.wantReselect {
				t.Fatalf("guide() reselection guidance = %v, want %v: %v", got, tc.wantReselect, err)
			}
			if got := errors.Is(err, ErrAgentACPOptionRejected); got != tc.wantAgent {
				t.Fatalf("guide() agent-definition guidance = %v, want %v: %v", got, tc.wantAgent, err)
			}
		})
	}
}

const agyResumeAgentName = "agy-coder"

func installAgyAgent(
	t *testing.T,
	h *harness,
	command, model, reasoningEffort string,
	options []compozyconfig.ACPOptionSelection,
) {
	t.Helper()
	workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	agent := compozyconfig.AgentDef{
		Name: agyResumeAgentName, Provider: agyProviderName, Model: model,
		ReasoningEffort: reasoningEffort, Command: command, Prompt: "Follow the user's response format.",
	}
	agent.SetACPOptions(options)
	workspace.Agents = append(workspace.Agents, agent)
	h.resolver.upsert(&workspace)
}

func setResumeAgentCommand(t *testing.T, h *harness, agentName, command string) {
	t.Helper()
	editResumeAgent(t, h, agentName, func(agent *compozyconfig.AgentDef) { agent.Command = command })
}

func setResumeAgentPermissions(
	t *testing.T,
	h *harness,
	agentName string,
	permissions compozyconfig.PermissionMode,
) {
	t.Helper()
	editResumeAgent(t, h, agentName, func(agent *compozyconfig.AgentDef) {
		agent.Permissions = string(permissions)
	})
}

// editResumeAgent applies one fixture edit to the named workspace agent and fails at the
// mutation site when no agent matches, so a renamed fixture cannot silently skip its setup.
func editResumeAgent(t *testing.T, h *harness, agentName string, edit func(*compozyconfig.AgentDef)) {
	t.Helper()
	workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	index := slices.IndexFunc(workspace.Agents, func(agent compozyconfig.AgentDef) bool {
		return agent.Name == agentName
	})
	if index < 0 {
		t.Fatalf("workspace agent %q not found for fixture edit", agentName)
	}
	edit(&workspace.Agents[index])
	h.resolver.upsert(&workspace)
}

// createStoppedPromptSession persists one prompt's transcript and stops the session, so a
// resume fixture starts from the same durable state the upgrade finds.
func createStoppedPromptSession(t *testing.T, h *harness, opts *CreateOpts) *Session {
	t.Helper()
	opts.Workspace = h.workspaceID
	created, err := h.manager.Create(testutil.Context(t), opts)
	if err != nil {
		t.Fatalf("Create(%s) error = %v", opts.AgentName, err)
	}
	events, err := h.manager.Prompt(testutil.Context(t), created.ID, "keep the legacy transcript")
	if err != nil {
		t.Fatalf("Prompt(%s) error = %v", opts.AgentName, err)
	}
	collectEvents(t, events)
	if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
		t.Fatalf("Stop(%s) error = %v", opts.AgentName, err)
	}
	return created
}

// writeLegacyEffectiveOptions records the effective options a previous resolver persisted for
// an already-bound session; only automatic defaults lived outside the explicit selection.
func writeLegacyEffectiveOptions(t *testing.T, session *Session, options ...store.SessionACPOptionSelection) {
	t.Helper()
	meta := readMeta(t, session.MetaPath())
	if derefString(meta.ACPSessionID) == "" {
		t.Fatal("legacy effective options require a bound session")
	}
	meta.SetACPOptions(options)
	if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
		t.Fatalf("WriteSessionMeta() error = %v", err)
	}
}

func creationRecordsUnchanged(before, after *store.SessionMeta) bool {
	if (before.CreationProfile == nil) != (after.CreationProfile == nil) ||
		before.PolicySpecDigest != after.PolicySpecDigest ||
		before.CreationDigest != after.CreationDigest {
		return false
	}
	if before.CreationProfile == nil {
		return before.CreationProfileRef == "" && after.CreationProfileRef == ""
	}
	beforeRef, err := before.CreationProfile.Ref()
	if err != nil {
		return false
	}
	afterRef, err := after.CreationProfile.Ref()
	if err != nil {
		return false
	}
	return beforeRef == afterRef && before.CreationProfileRef == after.CreationProfileRef
}

func assertTranscriptMessage(t *testing.T, manager *Manager, sessionID, want string) {
	t.Helper()
	page, err := manager.TranscriptPage(testutil.Context(t), sessionID, transcript.PageQuery{Limit: 50})
	if err != nil {
		t.Fatalf("TranscriptPage() error = %v", err)
	}
	if !slices.ContainsFunc(page.Entries, func(entry transcript.Entry) bool {
		return transcript.UIMessageText(entry.Message) == want
	}) {
		t.Fatalf("transcript = %#v, want the persisted message %q", page.Entries, want)
	}
}

func acpOptionValue(options []acp.SessionConfigOptionSelection, id string) string {
	for _, option := range options {
		if option.ID == id {
			return option.ValueID
		}
	}
	return ""
}

func storeOptionValue(options []store.SessionACPOptionSelection, id string) string {
	for _, option := range options {
		if option.ID == id {
			return option.ValueID
		}
	}
	return ""
}

func hasACPOption(options []acp.SessionConfigOptionSelection, id string) bool {
	for _, option := range options {
		if option.ID == id {
			return true
		}
	}
	return false
}

func TestResumeFailsWhenWorkspaceDirectoryMissing(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if err := os.RemoveAll(h.workspace); err != nil {
		t.Fatalf("os.RemoveAll(%q) error = %v", h.workspace, err)
	}

	if _, err := h.manager.Resume(testutil.Context(t), session.ID); err == nil {
		t.Fatal("Resume(missing workspace dir) error = nil, want non-nil")
	} else if !strings.Contains(err.Error(), h.workspace) {
		t.Fatalf("Resume(missing workspace dir) error = %v, want workspace path %q", err, h.workspace)
	}
}

func TestResumeFailsWhenAgentRemoved(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:      h.workspaceID,
		RootDir: h.workspace,
		Name:    h.workspaceName,
		Config:  h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     compozyconfig.DefaultAgentName,
			Provider: "claude",
			Prompt:   "You are a coding assistant.",
		}},
	})

	if _, err := h.manager.Resume(testutil.Context(t), session.ID); err == nil {
		t.Fatal("Resume(missing agent) error = nil, want non-nil")
	} else if !strings.Contains(err.Error(), "coder") {
		t.Fatalf("Resume(missing agent) error = %v, want agent name", err)
	}
}

func TestResumeFailsWhenEventStoreIsEmpty(t *testing.T) {
	t.Parallel()

	h := newHarness(t)

	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if err := os.WriteFile(session.DBPath(), nil, 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", session.DBPath(), err)
	}

	if _, err := h.manager.Resume(testutil.Context(t), session.ID); err == nil {
		t.Fatal("Resume(empty event store) error = nil, want non-nil")
	} else if !strings.Contains(err.Error(), session.DBPath()) || !strings.Contains(err.Error(), "file is empty") {
		t.Fatalf("Resume(empty event store) error = %v, want db path and empty-file detail", err)
	}
}

// Invariant: session events remain authoritative across provider restarts and
// failed resume attempts. The session-manager resume suite owns this boundary.
func TestSessionEventHistoryAcrossResume(t *testing.T) {
	t.Parallel()
	t.Run("Should restore an interrupted clear before opening the resume recorder", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		checkpointPrompts(t, h, s.ID, "before interrupted clear")
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		backupOwnedSessionDBForTest(t, testSessionDBOwner(s.ID, s.WorkspaceID), s.DBPath())
		h.manager = newManagerWithHarness(t, h)
		if _, err := h.manager.Resume(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		stopCheckpointHarness(t, h, s.ID)
		page := checkpointPage(t, h.manager, s.ID, 1)
		if page.Checkpoints[0].PromptPreview != "before interrupted clear" {
			t.Fatalf("restored checkpoint = %+v", page.Checkpoints[0])
		}
		if _, err := os.Stat(s.DBPath() + ".clear-backup"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("backup after resume = %v", err)
		}
	})
	t.Run("Should preserve durable event history across resume and stop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		first, err := h.manager.Prompt(testutil.Context(t), active.ID, "before resume")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, first)
		if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
			t.Fatal(err)
		}
		before := readStoredEvents(t, active)
		resumed, err := h.manager.Resume(testutil.Context(t), active.ID)
		if err != nil {
			t.Fatal(err)
		}
		second, err := h.manager.Prompt(testutil.Context(t), resumed.ID, "after resume")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, second)
		if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
			t.Fatal(err)
		}
		after := readStoredEvents(t, resumed)
		for _, original := range before {
			found := false
			for _, event := range after {
				if event.ID == original.ID && event.Content == original.Content {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("resume lost durable event %q", original.ID)
			}
		}
		foundPrompt := false
		for _, event := range after {
			if strings.Contains(event.Content, "after resume") {
				foundPrompt = true
			}
		}
		if !foundPrompt || countEventType(after, EventTypeSessionStopped) != 2 {
			t.Fatalf("resumed history lost its new prompt or terminal event: %#v", after)
		}
	})
	t.Run("Should preserve stopped history when provider resume fails", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		events, err := h.manager.Prompt(testutil.Context(t), active.ID, "before failed resume")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, events)
		if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
			t.Fatal(err)
		}
		before := readStoredEvents(t, active)
		startErr := errors.New("provider resume unavailable")
		h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) { return nil, startErr }
		if _, err := h.manager.Resume(testutil.Context(t), active.ID); !errors.Is(err, startErr) {
			t.Fatalf("Resume() error = %v, want %v", err, startErr)
		}
		after := readStoredEvents(t, active)
		for _, original := range before {
			found := false
			for _, event := range after {
				if event.ID == original.ID && event.Content == original.Content {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("failed resume lost durable event %q", original.ID)
			}
		}
		if meta := readMeta(t, active.MetaPath()); meta.State != string(StateStopped) {
			t.Fatalf("meta state after failed resume = %q, want %q", meta.State, StateStopped)
		}
	})
}

// Invariant: boot and lazy replay refresh a restored prefix once and retain the rewind exclusion.
// Owner: session replay; canonical suite: manager_resume_test.go.
func TestResumeReplayRefreshesMigratedRewindBaseline(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"boot", "lazy", "already-migrated"} {
		boot := mode != "lazy"
		name := "Should refresh a stale rewind baseline before lazy replay"
		if boot {
			name = "Should refresh a stale rewind baseline during retained database upgrade"
		}
		if mode == "already-migrated" {
			name = "Should refresh an already migrated stale baseline during retained database upgrade"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			accepted, err := h.manager.CreateAccepted(
				t.Context(),
				new(CreateAcceptedOpts{Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID}}),
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Stop(t.Context(), accepted.ID); err != nil {
				t.Fatal(err)
			}
			owner, err := h.manager.SessionOwner(t.Context(), accepted.ID)
			if err != nil {
				t.Fatal(err)
			}
			path := store.SessionDBFile(filepath.Join(h.manager.homePaths.SessionsDir, accepted.ID))
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			for _, suffix := range []string{"", "-wal", "-shm"} {
				if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
			dbOwner := store.SessionDBOwner{SessionID: owner.SessionID, WorkspaceID: owner.WorkspaceID}
			seedLegacyRewindDatabase(t, path, dbOwner)
			if mode == "already-migrated" {
				migrated, err := sessiondb.OpenSessionDB(t.Context(), dbOwner, path)
				if err != nil {
					t.Fatal(err)
				}
				if err := migrated.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if boot {
				if err := h.manager.UpgradeSessionDatabase(t.Context(), accepted.ID); err != nil {
					t.Fatal(err)
				}
			}
			db, err := sessiondb.OpenSessionDB(t.Context(), dbOwner, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			initial, found, err := db.ConversationRewindState(t.Context())
			if err != nil || !found || initial.BaselineStale == boot {
				t.Fatalf("before replay state=%+v found=%v boot=%v err=%v", initial, found, boot, err)
			}
			replaySession := &Session{
				ID:          accepted.ID,
				WorkspaceID: accepted.WorkspaceID,
				Workspace:   accepted.Workspace,
				AgentName:   accepted.AgentName,
				recorder:    db,
			}
			for range 2 {
				block, _, err := h.manager.buildResumeReplay(t.Context(), replaySession)
				if err != nil {
					t.Fatal(err)
				}
				messages := resumeReplayMessagesFromPrompt(t, block)
				if len(messages) != 149 {
					t.Fatalf("replay messages=%d want=149", len(messages))
				}
				for index, message := range messages {
					if got, want := message.Content, fmt.Sprintf("message-%03d", index+1); got != want {
						t.Fatalf("replay %d=%q want=%q", index, got, want)
					}
				}
				state, found, err := db.ConversationRewindState(t.Context())
				if err != nil || !found || state.BaselineStale {
					t.Fatalf("state=%+v found=%v err=%v", state, found, err)
				}
				rows, err := db.Query(
					t.Context(),
					store.EventQuery{BeforeSequence: 150, Archive: store.EventArchiveUnarchived},
				)
				if err != nil {
					t.Fatal(err)
				}
				expected, err := transcript.Assemble(rows)
				if err != nil {
					t.Fatal(err)
				}
				expected = transcript.Prune(expected, transcript.PruneOptions{Dedup: true})
				encoded, err := json.Marshal(expected)
				if err != nil {
					t.Fatal(err)
				}
				if state.MessagesJSON != string(encoded) {
					t.Fatalf("refreshed baseline differs from retained-prefix commit formula")
				}
			}
		})
	}
}

func seedLegacyRewindDatabase(t *testing.T, path string, owner store.SessionDBOwner) {
	t.Helper()
	stream := sessiondb.MigrationStream()
	files := fstest.MapFS{}
	directory := &atlasmigrate.MemDir{}
	entries, err := fs.ReadDir(stream.FS, stream.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") || entry.Name() >= "00009" {
			continue
		}
		data, err := fs.ReadFile(stream.FS, stream.Dir+"/"+entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[stream.Dir+"/"+entry.Name()] = &fstest.MapFile{Data: data}
		if err := directory.WriteFile(entry.Name(), data); err != nil {
			t.Fatal(err)
		}
	}
	checksum, err := directory.Checksum()
	if err != nil {
		t.Fatal(err)
	}
	data, err := checksum.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	files[stream.Dir+"/atlas.sum"] = &fstest.MapFile{Data: data}
	stream.FS, stream.Bootstrap = files, nil
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := store.Apply(t.Context(), db, stream); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(
		t.Context(),
		`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`,
		owner.SessionID,
		owner.WorkspaceID,
	); err != nil {
		t.Fatal(err)
	}
	at := "2026-09-01T00:00:00Z"
	retained := make([]store.SessionEvent, 0, 149)
	for seq := 1; seq <= 200; seq++ {
		archived := 0
		if seq >= 20 && seq <= 80 || seq >= 150 {
			archived = 1
		}
		content := fmt.Sprintf(`{"type":"user_message","text":"message-%03d","turn_id":"turn-%03d"}`, seq, seq)
		if archived == 0 && seq < 150 {
			retained = append(
				retained,
				store.SessionEvent{
					ID:        fmt.Sprintf("event-%d", seq),
					Sequence:  int64(seq),
					TurnID:    fmt.Sprintf("turn-%d", seq),
					Type:      "user_message",
					AgentName: "coder",
					Content:   content,
					Timestamp: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
				},
			)
		}
		if _, err := db.ExecContext(
			t.Context(),
			`INSERT INTO events (sequence,id,turn_id,type,agent_name,content,timestamp,archived) VALUES (?,?,?,?,?,?,?,?)`,
			seq,
			fmt.Sprintf("event-%d", seq),
			fmt.Sprintf("turn-%d", seq),
			"user_message",
			"coder",
			content,
			at,
			archived,
		); err != nil {
			t.Fatal(err)
		}
	}
	fixture, err := os.ReadFile("../store/sessiondb/testdata/legacy_compaction_fired.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(
		t.Context(),
		`INSERT INTO events (sequence,id,turn_id,type,agent_name,content,timestamp) VALUES (201,'legacy-fired','fixture-turn','session.compaction_fired','coder',?,?)`,
		string(fixture),
		at,
	); err != nil {
		t.Fatal(err)
	}
	messages, err := transcript.Assemble(retained)
	if err != nil {
		t.Fatal(err)
	}
	messages = transcript.Prune(messages, transcript.PruneOptions{Dedup: true})
	baseline, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(
		t.Context(),
		`INSERT INTO conversation_rewind_state (singleton,target_message_id,covered_through_sequence,messages_json,updated_at) VALUES (1,'message-150',149,?,?)`,
		string(baseline),
		at,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(
		t.Context(),
		`INSERT INTO conversation_rewind_receipts (idempotency_key,request_hash,target_message_id,archived_from_sequence,archived_to_sequence,archived_event_count,generation,max_sequence,transcript_epoch,draft_text,created_at) VALUES ('rewind','hash','message-150',150,200,51,1,149,1,'draft',?)`,
		at,
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentExecutionDirectory(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		current  bool
		creation bool
	}{
		{name: "Should use persisted current location instead of creation provenance", current: true, creation: true},
		{name: "Should retain creation location for old metadata", creation: true},
		{name: "Should use execution root when metadata has no location"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			meta := &store.SessionMeta{}
			want := root
			if tc.creation {
				creation := filepath.Join(root, "original")
				if err := os.Mkdir(creation, 0o700); err != nil {
					t.Fatal(err)
				}
				meta.CreationProfile = &store.SessionCreationProfile{CWD: creation}
				want = creation
			}
			if tc.current {
				current := filepath.Join(root, "current")
				if err := os.Mkdir(current, 0o700); err != nil {
					t.Fatal(err)
				}
				meta.SetCWD(current)
				want = current
			}
			got, err := resumeSessionCWD(meta, root)
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := filepath.EvalSymlinks(want)
			if err != nil {
				t.Fatal(err)
			}
			if got != resolved {
				t.Fatalf("resume cwd = %q, want %q", got, resolved)
			}
			if tc.current || tc.creation {
				if got := deriveSourceCWD(meta); got != want {
					t.Fatalf("derived cwd = %q, want %q", got, want)
				}
			}
		})
	}
}

func TestResumeReplayNativeAgyCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, command string
		quoted        bool
	}{
		{"Should protect native agy replay", "agy acp", true},
		{"Should protect native Antigravity replay", "antigravity --agent synthetic acp", true},
		{"Should preserve another provider replay", "codex-acp", false},
		{"Should preserve an agy wrapper replay", "wrapper agy acp", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			target := createSession(t, h)
			text := "/goal\nUse /compact and /tmp/file"
			if err := h.manager.recordEvent(t.Context(), target, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, Text: text, TurnID: "historical-turn",
				Timestamp: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
			}); err != nil {
				t.Fatal(err)
			}
			workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			options := rebuildReplayContext{workspace: &workspace, command: tc.command}
			block, _, err := h.manager.buildResumeReplay(t.Context(), target, options)
			if err != nil {
				t.Fatal(err)
			}
			want := text
			if tc.quoted {
				want = "/\u2060goal\nUse /\u2060compact and /tmp/file"
			}
			messages := resumeReplayMessagesFromPrompt(t, block)
			if len(messages) != 1 || messages[0].Content != want {
				t.Fatalf("replay = %#v, want content %q", messages, want)
			}
			rebound, _, err := h.manager.reboundResumeReplay(target, block, options)
			if err != nil || rebound != block {
				t.Fatalf("rebound replay changed: %q, error %v", rebound, err)
			}
			if tc.quoted {
				target.setPendingResumeReplay(block)
				pending := target.runtimeBindingSnapshot().pendingResumeReplay
				options.command = "codex-acp"
				relaunched, _, err := h.manager.reboundResumeReplay(target, pending, options)
				if err != nil {
					t.Fatal(err)
				}
				restored := resumeReplayMessagesFromPrompt(t, relaunched)
				if len(restored) != 1 || restored[0].Content != text {
					t.Fatalf("non-native replay = %#v, want canonical content %q", restored, text)
				}
			}
			rows, err := h.manager.Events(t.Context(), target.ID, store.EventQuery{Type: acp.EventTypeUserMessage})
			if err != nil || len(rows) != 1 {
				t.Fatalf("stored messages = %#v, error %v", rows, err)
			}
			event, err := transcript.UnmarshalAgentEvent(rows[0].Content)
			if err != nil || event.Text != text {
				t.Fatalf("stored text changed: %#v, error %v", event, err)
			}
		})
	}
}
