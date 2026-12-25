package session

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/worktree"
)

func holdMoveTurn(t *testing.T, source *Session) func() {
	t.Helper()
	source.mu.Lock()
	source.promptSetupCount++
	source.mu.Unlock()
	release := sync.OnceFunc(func() {
		source.mu.Lock()
		source.promptSetupCount--
		source.mu.Unlock()
	})
	t.Cleanup(release)
	return release
}

// recordExitedProviderProcess replaces the fake provider PID 1 with a PID that has exited. After a
// daemon restart, the freeze proves the old provider exited. A probe of PID 1 cannot prove that.
func recordExitedProviderProcess(t *testing.T, source *Session) {
	t.Helper()
	metaPath := store.SessionMetaFile(source.SessionDir())
	meta, err := store.ReadSessionMeta(metaPath)
	requireMoveOK(t, err)
	if meta.Liveness == nil || meta.Liveness.SubprocessPID == 0 {
		return
	}
	exe, err := os.Executable()
	requireMoveOK(t, err)
	exited := exec.CommandContext(t.Context(), exe, "-test.run=^$")
	exited.Env = append(os.Environ(), "COMPOZY_TEST_SESSION_STOP_HELPER=1")
	requireMoveOK(t, exited.Run())
	meta.Liveness.SubprocessPID = exited.Process.Pid
	requireMoveOK(t, store.WriteSessionMeta(metaPath, &meta))
}

func fixtureMoveCapture(_ context.Context, input worktree.CaptureOptions) (worktree.MoveCapture, error) {
	data := []byte("fixture bundle")
	part := describeMovePart("bundle", data)
	return worktree.MoveCapture{MoveID: input.MoveID, Branch: "topic", BundlePath: input.BundlePath,
		BundleSHA256: part.SHA256, BundleBytes: part.Bytes}, fileutil.AtomicWriteFile(input.BundlePath, data, 0o600)
}

func TestPendingSessionMove(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		refusal error
	}{
		{"Should reject missing shallow history after the turn before stopping the source", worktree.ErrMoveShallowRepository},
		{"Should reject an open merge after the turn before stopping the source", worktree.ErrMoveOperationInProgress},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, source, moves, input := newMoveTestSource(t)
			release := holdMoveTurn(t, source)
			row, err := moves.Admit(t.Context(), input)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MovePending, row.Phase)
			moves.worktrees = moveTestWorktrees{historyErr: tc.refusal, capture: fixtureMoveCapture}
			release()
			requireMoveOK(t, moves.recoverMoveSource(t.Context(), &row, false))
			aborted := completedMoveSource(t, moves, store.MoveAborted)
			requireMoveEqual(t, tc.refusal.Error(), aborted.ErrorCode)
			snapshot, _, err := decodeMoveSource(&aborted)
			requireMoveOK(t, err)
			requireMoveEqual(t, false, snapshot.ProviderStopRequested)
			info, err := h.manager.Status(t.Context(), source.ID)
			requireMoveOK(t, err)
			requireMoveEqual(t, StateActive, info.State)
		})
	}

	// UT-030. The journal and the actual queue own the decision to start freezing.
	t.Run("Should freeze once after the running turn settles", func(t *testing.T) {
		t.Parallel()
		_, source, moves, input := newMoveTestSource(t)
		release := holdMoveTurn(t, source)
		var captures atomic.Int32
		moves.worktrees = moveTestWorktrees{
			capture: func(ctx context.Context, opts worktree.CaptureOptions) (worktree.MoveCapture, error) {
				captures.Add(1)
				return fixtureMoveCapture(ctx, opts)
			},
		}
		row, err := moves.Admit(t.Context(), input)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MovePending, row.Phase)
		requireMoveEqual(t, movePendingTurn, row.PendingReason)
		requireMoveEqual(t, true, row.DeadlineAt.IsZero())
		requireMoveOK(t, moves.Recover(t.Context()))
		requireMoveEqual(t, int32(0), captures.Load())
		release()

		var workers sync.WaitGroup
		for range 3 {
			workers.Go(func() {
				if err := moves.recoverMoveSource(t.Context(), &row, false); err != nil {
					t.Error(err)
				}
			})
		}
		workers.Wait()
		completedMoveSource(t, moves, store.MoveExporting)
		requireMoveEqual(t, int32(1), captures.Load())
	})

	// UT-031. Human ingress and autonomous freeze serialize on the source.
	t.Run("Should cancel pending when human input is queued directly on the source", func(t *testing.T) {
		t.Parallel()
		h, source, moves, input := newMoveTestSource(t)
		release := holdMoveTurn(t, source)
		_, err := moves.Admit(t.Context(), input)
		requireMoveOK(t, err)
		sent, err := h.manager.SendPrompt(t.Context(), source.ID, SendPromptOpts{
			Message: "Keep working here.", Mode: BusyInputModeQueue,
			Caller: PromptCaller{Kind: "human", ID: "operator", Source: "cli"},
		})
		requireMoveOK(t, err)
		requireMoveEqual(t, store.SessionPromptResultStatusQueued, sent.Status)
		row := completedMoveSource(t, moves, store.MoveAborted)
		requireMoveEqual(t, remoteproto.MoveCanceledByInputCode, row.ErrorCode)
		requireMoveEqual(t, "not_needed", row.RuntimeResume)
		release()
		h.manager.startNextQueuedInputPromptWithContext(t.Context(), source.ID)
		testutil.Eventually(t, "admitted human prompt runs on the source", 5*time.Second, func() bool {
			h.driver.mu.Lock()
			defer h.driver.mu.Unlock()
			return len(h.driver.promptCalls) == 1
		})
	})

	// UT-032. An interaction opened during the deferred turn blocks the eventual freeze.
	t.Run("Should abort before stopping the provider if a clarification remains open", func(t *testing.T) {
		t.Parallel()
		h, source, moves, input := newMoveTestSource(t)
		release := holdMoveTurn(t, source)
		_, err := moves.Admit(t.Context(), input)
		requireMoveOK(t, err)
		createMovePendingInteraction(t, source, moves, store.PendingInteractionKindClarify)
		release()
		requireMoveOK(t, moves.Recover(t.Context()))
		row := completedMoveSource(t, moves, store.MoveAborted)
		requireMoveEqual(t, "move_session_busy_interaction", row.ErrorCode)
		info, err := h.manager.Status(t.Context(), source.ID)
		requireMoveOK(t, err)
		requireMoveEqual(t, StateActive, info.State)
	})

	// UT-033. Monitor ingress shares the move admission lock and drains normally.
	t.Run("Should run a queued wake before freezing the session", func(t *testing.T) {
		t.Parallel()
		h, source, moves, input := newMoveTestSource(t)
		release := holdMoveTurn(t, source)
		moves.worktrees = moveTestWorktrees{capture: fixtureMoveCapture}
		_, err := moves.Admit(t.Context(), input)
		requireMoveOK(t, err)
		_, err = moves.Propose(t.Context(), source.ID, "", "Continue.", "")
		requireMoveOK(t, err)
		entry, err := h.manager.EnqueueSyntheticWake(t.Context(), source.ID, SyntheticPromptOpts{
			Message: "Timer elapsed.", MessageID: "move-wake",
			Metadata: acp.PromptSyntheticMeta{Kind: acp.PromptSyntheticKindMonitor, Reason: "monitor_timer"},
		})
		requireMoveOK(t, err)
		release()
		requireMoveOK(t, moves.Recover(t.Context()))
		row, err := moves.Journal(t.Context(), input.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MovePending, row.Phase)
		h.manager.startNextQueuedInputPromptWithContext(t.Context(), source.ID)
		db := moves.journal.(*globaldb.GlobalDB)
		testutil.Eventually(t, "the queued wake completes", 5*time.Second, func() bool {
			loaded, err := db.GetSessionInputQueueEntry(t.Context(), source.ID, entry.ID)
			return err == nil && loaded.Status == store.SessionInputQueueStatusSent &&
				!source.IsPrompting() && source.CurrentTurnID() == ""
		})
		// Wait for finishPromptPump's post-turn queue re-kick to release move admission.
		requireMoveOK(t, h.manager.WaitForPromptDrains(t.Context()))
		requireMoveOK(t, moves.Recover(t.Context()))
		completedMoveSource(t, moves, store.MoveExporting)
	})
}

// UT-031. Race input admission against the transition that closes the input gate.
func TestPendingSessionMoveInputRace(t *testing.T) {
	t.Parallel()
	t.Run("Should admit input or close the gate, once per race", func(t *testing.T) {
		t.Parallel()
		h, source, moves, input := newMoveTestSource(t)
		for range 200 {
			input.MoveID = "mv_" + ulid.Make().String()
			releaseTurn := holdMoveTurn(t, source)
			pending, err := moves.Admit(t.Context(), input)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MovePending, pending.Phase)
			releaseTurn()

			start := make(chan struct{})
			var (
				group               sync.WaitGroup
				promptErr, claimErr error
				claimed             bool
			)
			group.Go(func() {
				<-start
				ctx, release, err := h.manager.guardMove(t.Context(), source.ID, moveHumanPrompt)
				if err != nil {
					promptErr = err
					return
				}
				defer release()
				promptErr = moves.cancelMoveByInput(ctx, source.ID)
			})
			group.Go(func() {
				<-start
				claimed, claimErr = moves.claimPendingMove(t.Context(), &pending)
			})
			close(start)
			group.Wait()
			requireMoveOK(t, claimErr)
			row, err := moves.Journal(t.Context(), input.MoveID)
			requireMoveOK(t, err)
			if claimed {
				requireMoveError(t, promptErr, ErrSessionMoveInProgress)
				requireMoveEqual(t, store.MoveFreezing, row.Phase)
				_, err = moves.Decide(t.Context(), input.MoveID, MoveDecisionInput{Decision: "abort"})
				requireMoveOK(t, err)
			} else {
				requireMoveOK(t, promptErr)
				requireMoveEqual(t, remoteproto.MoveCanceledByInputCode, row.ErrorCode)
			}
		}
	})
}

func TestPendingSessionMoveReplaysAdmittedJSONAfterRestart(t *testing.T) {
	t.Parallel()
	// UT-034, UT-135 and UT-141. Recreate the runtime with the same durable rows.
	for _, tc := range []struct {
		name    string
		grant   MoveGrant
		allowed bool
		restart bool
	}{
		{name: "Should replay the admitted profile, prompt, preview and commits after restart", grant: MoveGrant{Local: true}, allowed: true, restart: true},
		{name: "Should abort a revoked device after restart", grant: remoteMoveTestGrant(), restart: true},
		{name: "Should abort after a source scope is removed during the turn", grant: remoteMoveTestGrant()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, source, moves, input := newMoveTestSource(t)
			release := holdMoveTurn(t, source)
			input.Grant = tc.grant
			input.Admission.ContinuationPrompt, input.Admission.PromptOrigin = "Use this reviewed instruction.", "dialog"
			input.Admission.Target.ProfileID = "profile-nondefault"
			input.Admission.KnownCommits = []string{"known-from-target"}
			input.Admission.ReleaseRetained = &MoveReleaseRetained{WorktreeID: "retained", PreviewDigest: "reviewed"}
			moves.env.MoveGrantChecker = func(_ context.Context, grant MoveGrant) bool {
				return tc.allowed && grant.DeviceID == tc.grant.DeviceID
			}
			moves.worktrees = moveTestWorktrees{
				capture: func(ctx context.Context, opts worktree.CaptureOptions) (worktree.MoveCapture, error) {
					if len(opts.KnownCommits) != 1 || opts.KnownCommits[0] != "known-from-target" {
						return worktree.MoveCapture{}, errors.New("known commits were reread")
					}
					return fixtureMoveCapture(ctx, opts)
				},
			}
			admitted, err := moves.Admit(t.Context(), input)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MovePending, admitted.Phase)
			release()
			if tc.restart {
				requireMoveOK(t, h.manager.Shutdown(t.Context()))
				recordExitedProviderProcess(t, source)
				restarted := *h
				restarted.driver = newFakeDriver()
				db := moves.journal.(*globaldb.GlobalDB)
				restarted.manager = newManagerWithHarness(
					t,
					&restarted,
					WithSessionCatalog(db),
					WithSessionInputQueueStore(db),
				)
				cleanupTestManager(t, restarted.manager)
				moveTestCrypto(t, restarted.manager)
				moves = NewMoveService(restarted.manager, db, moves.worktrees, moves.options, moves.env)
			}
			requireMoveOK(t, moves.Recover(t.Context()))
			if !tc.allowed {
				result := completedMoveSource(t, moves, store.MoveAborted)
				requireMoveEqual(t, "move_scope_missing", result.ErrorCode)
				requireMoveEqual(t, "not_needed", result.RuntimeResume)
				return
			}
			result := completedMoveSource(t, moves, store.MoveExporting)
			requireMoveEqual(t, admitted.AdmittedJSON, result.AdmittedJSON)
			manifest, err := moves.Export(t.Context(), input.MoveID, "", 1, false)
			requireMoveOK(t, err)
			requireMoveEqual(t, input.Admission.Target, manifest.Target)
			requireMoveEqual(t, input.Admission.ContinuationPrompt, manifest.ContinuationPrompt)
			requireMoveEqual(t, input.Admission.ReleaseRetained, manifest.ReleaseRetained)
		})
	}
}

func remoteMoveTestGrant() MoveGrant {
	return MoveGrant{DeviceID: "device", AccountID: "account",
		Scopes: []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeTerminal, remoteproto.ScopeFilesW}}
}

// UT-114. An approval applies only to the writer revision observed by the operator.
func TestPendingSessionMoveWriterConfirmation(t *testing.T) {
	t.Parallel()
	t.Run("Should freeze when an approved writer exits before the turn drains", func(t *testing.T) {
		t.Parallel()
		_, source, moves, input := newMoveTestSource(t)
		release := holdMoveTurn(t, source)
		approved := []MoveWriter{{ID: "exits", Kind: "process"}, {ID: "stays", Kind: "process"}}
		input.Admission.ConfirmedWriters = approved
		var exited atomic.Bool
		moves.env.ListWriters = func(context.Context, *Info) ([]MoveWriter, error) {
			if exited.Load() {
				return approved[1:], nil
			}
			return approved, nil
		}
		moves.env.StopWriter = func(_ context.Context, _ *Info, writer MoveWriter) error {
			if writer.ID != "stays" {
				return errors.New("attempted to stop the exited writer")
			}
			return nil
		}
		moves.worktrees = moveTestWorktrees{capture: fixtureMoveCapture}
		row, err := moves.Admit(t.Context(), input)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MovePending, row.Phase)
		exited.Store(true)
		release()
		requireMoveOK(t, moves.Recover(t.Context()))
		row = completedMoveSource(t, moves, store.MoveExporting)
		requireMoveEqual(t, approved[1:], ReadMoveJournalFacts(&row).StoppedWriters)
	})
	t.Run("Should let writers continue until a fresh revision is confirmed", func(t *testing.T) {
		t.Parallel()
		h, source, moves, input := newMoveTestSource(t)
		release := holdMoveTurn(t, source)
		var writers atomic.Int32
		var stopped atomic.Int32
		moves.env.ListWriters = func(ctx context.Context, _ *Info) ([]MoveWriter, error) {
			row, found, err := moves.journal.SessionMove(ctx, input.MoveID)
			if err != nil {
				return nil, err
			}
			if found && row.Phase == store.MoveFreezing {
				if _, unlock, err := h.manager.GuardSessionMoveWriter(ctx, source.ID); err == nil {
					unlock()
					return nil, errors.New("writer launch fence is open")
				}
			}
			list := []MoveWriter{{ID: "first", Kind: "process"}, {ID: "second", Kind: "terminal"}}
			return list[:writers.Load()], nil
		}
		moves.env.StopWriter = func(context.Context, *Info, MoveWriter) error { stopped.Add(1); return nil }
		moves.worktrees = moveTestWorktrees{capture: fixtureMoveCapture}
		_, err := moves.Admit(t.Context(), input)
		requireMoveOK(t, err)
		writers.Store(1)
		release()
		requireMoveOK(t, moves.Recover(t.Context()))
		pending := completedMoveSource(t, moves, store.MovePending)
		requireMoveEqual(t, movePendingWriters, pending.PendingReason)
		requireMoveEqual(t, int64(2), pending.WritersRevision)
		writers.Store(2)
		confirm := MoveWriterConfirmation{WritersRevision: 2, ConfirmedWriters: []string{"first"}}
		_, err = moves.Reconfirm(t.Context(), input.MoveID, "", confirm, input.Grant)
		changed, ok := errors.AsType[*ErrMoveWritersChanged](err)
		requireMoveEqual(t, true, ok)
		requireMoveEqual(t, int64(3), changed.Revision)
		requireMoveEqual(t, int32(0), stopped.Load())
		info, err := h.manager.Status(t.Context(), source.ID)
		requireMoveOK(t, err)
		requireMoveEqual(t, StateActive, info.State)
		confirm.WritersRevision, confirm.ConfirmedWriters = 3, []string{"first", "second"}
		_, err = moves.Reconfirm(t.Context(), input.MoveID, "", confirm, input.Grant)
		requireMoveOK(t, err)
		completedMoveSource(t, moves, store.MoveExporting)
		replay, err := moves.Reconfirm(t.Context(), input.MoveID, "", confirm, input.Grant)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MoveExporting, replay.Phase)
		requireMoveEqual(t, int32(2), stopped.Load())
		// The journal keeps the canonical admission bytes. JSON v2 writes a nil list as [].
		admitted, _, err := moveJSON(input.Admission)
		requireMoveOK(t, err)
		requireMoveEqual(t, string(admitted), replay.AdmittedJSON)
	})
}

// UT-033 and UT-114. Re-asking keeps wake delivery open and sets a source-owned deadline.
func TestPendingSessionMoveWriterDeadline(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver a wake during the writer re-ask and abort if no answer arrives", func(t *testing.T) {
		t.Parallel()
		clock := time.Now()
		var offset atomic.Int64
		h, source, moves, input := newMoveTestSource(t, WithNow(func() time.Time {
			return clock.Add(time.Duration(offset.Load()))
		}))
		release := holdMoveTurn(t, source)
		var changed atomic.Bool
		moves.env.ListWriters = func(context.Context, *Info) ([]MoveWriter, error) {
			if changed.Load() {
				return []MoveWriter{{ID: "new", Kind: "process"}}, nil
			}
			return nil, nil
		}
		_, err := moves.Admit(t.Context(), input)
		requireMoveOK(t, err)
		changed.Store(true)
		release()
		requireMoveOK(t, moves.Recover(t.Context()))
		row := completedMoveSource(t, moves, store.MovePending)
		requireMoveEqual(t, movePendingWriters, row.PendingReason)
		entry, err := h.manager.EnqueueSyntheticWake(t.Context(), source.ID, SyntheticPromptOpts{
			Message: "A second timer elapsed.", MessageID: "writers-wake",
			Metadata: acp.PromptSyntheticMeta{Kind: acp.PromptSyntheticKindMonitor, Reason: "monitor_timer"},
		})
		requireMoveOK(t, err)
		db := moves.journal.(*globaldb.GlobalDB)
		testutil.Eventually(t, "writer re-ask wake delivered", 5*time.Second, func() bool {
			loaded, err := db.GetSessionInputQueueEntry(t.Context(), source.ID, entry.ID)
			return err == nil && loaded.Status == store.SessionInputQueueStatusSent &&
				!source.IsPrompting() && source.CurrentTurnID() == ""
		})
		// Wait for finishPromptPump's post-turn queue re-kick to release move admission.
		requireMoveOK(t, h.manager.WaitForPromptDrains(t.Context()))
		stillPending, err := moves.Journal(t.Context(), input.MoveID)
		requireMoveOK(t, err)
		requireMoveEqual(t, movePendingWriters, stillPending.PendingReason)
		offset.Store(int64(row.DeadlineAt.Sub(clock) + time.Second))
		requireMoveOK(t, moves.Recover(t.Context()))
		aborted := completedMoveSource(t, moves, store.MoveAborted)
		requireMoveEqual(t, "move_writers_changed", aborted.ErrorCode)
		requireMoveEqual(t, "not_needed", aborted.RuntimeResume)
	})
}
