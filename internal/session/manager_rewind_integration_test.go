//go:build integration

package session

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

func TestManagerRewindAcrossArchivedSpans(t *testing.T) {
	t.Parallel()
	t.Run("Should rebuild the next provider prompt from the exact surviving messages", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "surviving request", "discard two", "discard three", "discard four")
		latest := checkpointPage(t, h.manager, s.ID, 4).Checkpoints[0]
		first := checkpointPreviewFor(t, h.manager, s.ID, latest.MessageID)
		if _, err := h.manager.RewindConversation(t.Context(), s.ID, checkpointRequest(first, "first")); err != nil {
			t.Fatal(err)
		}
		checkpointPrompts(t, h, s.ID, "discard after gap")
		cp := checkpointPage(t, h.manager, s.ID, 4).Checkpoints[2]
		p := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		if _, err := h.manager.RewindConversation(t.Context(), s.ID, checkpointRequest(p, "second")); err != nil {
			t.Fatal(err)
		}
		checkpointPrompts(t, h, s.ID, "replacement")
		got := h.driver.promptCalls[len(h.driver.promptCalls)-1].Message
		if !strings.Contains(got, "surviving request") || strings.Contains(got, "discard ") {
			t.Fatalf("provider replay = %q", got)
		}
	})
	t.Run("Should preserve all discarded spans across deeper cuts and restart", func(t *testing.T) {
		t.Parallel()
		epoch := newFakeTranscriptEpochStore()
		h := newHarness(t, WithTranscriptEpochStore(epoch))
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "surviving request", "discard two", "discard three")
		cut := func(size, index int, key string) {
			t.Helper()
			cp := checkpointPage(t, h.manager, s.ID, size).Checkpoints[index]
			p := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
			if _, err := h.manager.RewindConversation(t.Context(), s.ID, checkpointRequest(p, key)); err != nil {
				t.Fatal(err)
			}
		}
		cut(3, 0, "three")
		checkpointPrompts(t, h, s.ID, "discard four", "discard five")
		cut(4, 0, "five")
		checkpointPrompts(t, h, s.ID, "discard six")
		cut(4, 2, "two")
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		h.manager = newManagerWithHarness(t, h, WithTranscriptEpochStore(epoch))
		if _, err := h.manager.Resume(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		page := checkpointPage(t, h.manager, s.ID, 1)
		if page.Checkpoints[0].PromptPreview != "surviving request" || page.TranscriptEpoch != 3 {
			t.Fatalf("resumed history = %+v", page)
		}
		archive, err := h.manager.Events(
			t.Context(),
			s.ID,
			store.EventQuery{Archive: store.EventArchiveArchived, Type: acp.EventTypeUserMessage},
		)
		if err != nil || len(archive) != 5 {
			t.Fatalf("archived user messages = %d, %v", len(archive), err)
		}
	})
}

func TestManagerCheckpointRestore(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a stale plan and restore the exact pre-turn tree after a new preview", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		before := checkpointGit(t, root, "show-ref")
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			switch req.Message {
			case "first":
				checkpointWrite(t, root, "one.txt", "one\n")
			case "second":
				checkpointWrite(t, root, "one.txt", "changed\n")
				checkpointWrite(t, root, "two.txt", "new\n")
			case "third":
				if err := os.Remove(filepath.Join(root, "one.txt")); err != nil {
					return nil, err
				}
			}
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		checkpointPrompts(t, h, s.ID, "first", "second", "third")
		page := checkpointPage(t, h.manager, s.ID, 3)
		cp := page.Checkpoints[1]
		if cp.FileState != "ready" || cp.FilesChanged != 2 || cp.Insertions != 2 || cp.Deletions != 1 {
			t.Fatalf("checkpoint stats = %+v", cp)
		}
		p := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		if !p.FileRestoreEligible || p.TotalFilesToRestore != 2 || p.RestorePlanDigest == "" {
			t.Fatalf("restore preview = %+v", p)
		}
		checkpointWrite(t, root, "two.txt", "manual\n")
		if _, err := h.manager.RewindConversation(
			t.Context(),
			s.ID,
			checkpointRestoreRequest(p, "stale"),
		); !errors.Is(
			err,
			ErrRewindPlanChanged,
		) {
			t.Fatalf("stale plan = %v", err)
		}
		checkpointPage(t, h.manager, s.ID, 3)
		requireCheckpointFile(t, root, "two.txt", "manual\n")
		refreshed := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		req := checkpointRestoreRequest(refreshed, "apply")
		result, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || !result.FilesRestored || len(result.RestoredFiles) != 2 ||
			result.RestorePlanDigest != refreshed.RestorePlanDigest {
			t.Fatalf("restore = %+v, %v", result, err)
		}
		requireCheckpointFile(t, root, "one.txt", "one\n")
		if _, err := os.Stat(filepath.Join(root, "two.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("removed file = %v", err)
		}
		if after := checkpointGit(t, root, "show-ref"); after != before {
			t.Fatalf("source refs changed: %s", after)
		}
		checkpointPage(t, h.manager, s.ID, 1)
		checkpointWrite(t, root, "one.txt", "manual after commit")
		retry, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || !retry.Replayed || !retry.FilesRestored {
			t.Fatalf("retry = %+v, %v", retry, err)
		}
		requireCheckpointFile(t, root, "one.txt", "manual after commit")
	})
	t.Run("Should page legacy, disabled, pruned and ready entries from the active transcript", func(t *testing.T) {
		t.Parallel()
		h, s, _ := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		legacy := promptRequest{
			target:          s.ID,
			turnID:          "legacy-turn",
			messageID:       "legacy-message",
			message:         "legacy",
			authoredMessage: "legacy",
		}
		if err := h.manager.recordPromptInputEvent(t.Context(), s, &legacy); err != nil {
			t.Fatal(err)
		}
		cfg := config.DefaultSessionCheckpointsConfig()
		cfg.Enabled = false
		if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
			t.Fatal(err)
		}
		checkpointPrompts(t, h, s.ID, "disabled")
		cfg.Enabled = true
		if err := h.manager.SetSessionCheckpoints(cfg); err != nil {
			t.Fatal(err)
		}
		checkpointPrompts(t, h, s.ID, "pruned", "ready", "remove")
		repo, ok := s.recorderHandle().(store.CheckpointRepository)
		if !ok {
			t.Fatal("missing checkpoint repository")
		}
		freed, err := repo.PruneCheckpoints(t.Context(), s.Info().CreatedAt.Add(-1), 2)
		if err != nil || len(freed) != 1 {
			t.Fatalf("prune = %+v, %v", freed, err)
		}
		if err := h.manager.releaseCheckpointRefs(t.Context(), s.ID, freed); err != nil {
			t.Fatal(err)
		}
		target := checkpointPage(t, h.manager, s.ID, 5).Checkpoints[0]
		if _, err := h.manager.RewindConversation(
			t.Context(),
			s.ID,
			checkpointRequest(checkpointPreviewFor(t, h.manager, s.ID, target.MessageID), "remove"),
		); err != nil {
			t.Fatal(err)
		}
		var seen []Checkpoint
		query := ListCheckpointsOptions{Limit: 2}
		for range 2 {
			page, err := h.manager.ListCheckpoints(t.Context(), s.ID, query)
			if err != nil {
				t.Fatal(err)
			}
			seen = append(seen, page.Checkpoints...)
			query.Cursor = page.NextCursor
		}
		if len(seen) != 4 || query.Cursor != "" || seen[0].FileState != "ready" || seen[1].FileState != "pruned" ||
			seen[2].UnavailableReason != "disabled" ||
			seen[3].PromptPreview != "legacy" {
			t.Fatalf("active checkpoints = %+v", seen)
		}
	})
}

type rewindCommitFault struct {
	*sessiondb.SessionDB
	committed bool
}

func (f *rewindCommitFault) RewindConversation(
	ctx context.Context,
	req store.ConversationRewindRequest,
) (store.ConversationRewindResult, error) {
	if f.committed {
		if _, err := f.SessionDB.RewindConversation(ctx, req); err != nil {
			return store.ConversationRewindResult{}, err
		}
	}
	return store.ConversationRewindResult{}, context.DeadlineExceeded
}

type expiredRewindBarrier struct {
	*rewindCommitFault
}

func (r expiredRewindBarrier) RewindBarrier(context.Context) error {
	return context.DeadlineExceeded
}

type interruptedRewindFinalization struct {
	*sessiondb.SessionDB
	attempts *atomic.Int32
	failure  error
}

func (r *interruptedRewindFinalization) FinalizeRewind(
	ctx context.Context,
	key string,
	generation, sequence int64,
) error {
	if r.attempts.Add(1) == 1 {
		return r.failure
	}
	return r.SessionDB.FinalizeRewind(ctx, key, generation, sequence)
}

func TestManagerCheckpointCommitRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should finalize the pending receipt when Resume reuses an active session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "target")
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		req := checkpointRequest(checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID), "retry-finalization")
		open := h.manager.openStore
		var attempts atomic.Int32
		failure := errors.New("cannot finalize rewind")
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := open(ctx, owner, path)
			if db, ok := recorder.(*sessiondb.SessionDB); ok && err == nil {
				return &interruptedRewindFinalization{db, &attempts, failure}, nil
			}
			return recorder, err
		}
		if _, err := h.manager.RewindConversation(ctx, s.ID, req); !errors.Is(err, failure) {
			t.Fatalf("initial receipt error = %v", err)
		}
		live, ok := h.manager.Get(s.ID)
		if !ok || live.Info().State != StateActive {
			t.Fatal("replacement session was not active")
		}
		calls := len(h.driver.startCalls)
		resumed, err := h.manager.Resume(ctx, s.ID)
		if err != nil || resumed != live || attempts.Load() != 2 || len(h.driver.startCalls) != calls {
			t.Fatalf(
				"resume = %v, finalization attempts = %d, starts = %d",
				err,
				attempts.Load(),
				len(h.driver.startCalls),
			)
		}
		if _, pending, err := h.manager.pendingRewind(ctx, s.ID); err != nil || pending {
			t.Fatalf("pending receipt after resume = %t, %v", pending, err)
		}
	})
	t.Run(
		"Should recover a receipt committed after the boot proof and keep proven databases closed",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, s, _ := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "target")
			if err := h.manager.Stop(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
			req := checkpointRequest(checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID), "after-proof")
			if pending, err := h.manager.HasPendingRewind(ctx, s.ID); err != nil || pending {
				t.Fatalf("pending rewind before the cut = %t, %v", pending, err)
			}
			sessionDir := filepath.Join(h.homePaths.SessionsDir, s.ID)
			proof, found, err := store.StatSessionFiles(sessionDir)
			if err != nil || !found {
				t.Fatalf("StatSessionFiles() = %t, %v", found, err)
			}
			open := h.manager.openStore
			var attempts atomic.Int32
			failure := errors.New("crash before the receipt is final")
			h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
				recorder, err := open(ctx, owner, path)
				if db, ok := recorder.(*sessiondb.SessionDB); ok && err == nil {
					return &interruptedRewindFinalization{db, &attempts, failure}, nil
				}
				return recorder, err
			}
			if _, err := h.manager.RewindConversation(ctx, s.ID, req); !errors.Is(err, failure) {
				t.Fatalf("interrupted rewind error = %v", err)
			}
			if err := h.manager.Stop(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			if pending, err := h.manager.HasPendingRewind(ctx, s.ID); err != nil || !pending {
				t.Fatalf("pending rewind after the crash = %t, %v", pending, err)
			}
			if _, err := h.manager.RecoverCheckpointRewinds(ctx, func(string) bool {
				current, found, err := store.StatSessionFiles(sessionDir)
				return err == nil && found && proof.Equal(current)
			}); err != nil {
				t.Fatal(err)
			}
			if pending, err := h.manager.HasPendingRewind(ctx, s.ID); err != nil || pending || attempts.Load() != 2 {
				t.Fatalf(
					"pending rewind after recovery = %t, %v, finalization attempts = %d",
					pending,
					err,
					attempts.Load(),
				)
			}
			if err := h.manager.Stop(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			query := h.manager.openQueryStore
			var opened atomic.Int32
			h.manager.openQueryStore = func(
				ctx context.Context, owner store.SessionDBOwner, path string,
			) (EventReadCloser, error) {
				opened.Add(1)
				return query(ctx, owner, path)
			}
			for _, tc := range []struct {
				clear bool
				want  int32
			}{{clear: true, want: 0}, {clear: false, want: 1}} {
				opened.Store(0)
				if _, err := h.manager.RecoverCheckpointRewinds(
					ctx,
					func(string) bool { return tc.clear },
				); err != nil {
					t.Fatal(err)
				}
				if opened.Load() != tc.want {
					t.Fatalf("recovery with proof %t opened %d databases, want %d", tc.clear, opened.Load(), tc.want)
				}
			}
		},
	)
	t.Run("Should retain the exact retry after an unknown commit outcome", func(t *testing.T) {
		t.Parallel()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		req := checkoutRewindRequest(t, h, s)
		open := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := open(ctx, owner, path)
			if db, ok := recorder.(*sessiondb.SessionDB); ok && err == nil {
				return &expiredRewindBarrier{&rewindCommitFault{db, true}}, nil
			}
			return recorder, err
		}
		_, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if !errors.Is(err, ErrRewindOutcomeUnknown) || errors.Is(err, ErrRewindRecoveryIncomplete) {
			t.Fatalf("barrier failure = %v", err)
		}
		requireRestoredCheckout(t, root)
		h.manager.openStore = open
		retry, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || !retry.Replayed || !retry.FilesRestored {
			t.Fatalf("exact retry = %+v, %v", retry, err)
		}
		verifySettledCheckpoint(t, h, s, req, root)
	})
	for _, tc := range []struct {
		name           string
		committed      bool
		phase, content string
	}{
		{"Should roll back the proven writes when the receipt is absent", false, "rolled_back", "manual"},
		{"Should preserve a committed restore when its result times out", true, "committed", "initial\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, s, root := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "target")
			checkpointWrite(t, root, "tracked.txt", "manual")
			cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
			req := checkpointRestoreRequest(checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID), "deadline")
			logs := diagnostics.NewTailBuffer(64 << 10)
			h.manager.logger = slog.New(slog.NewJSONHandler(logs, nil))
			open := h.manager.openStore
			h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
				recorder, err := open(ctx, owner, path)
				if err != nil {
					return nil, err
				}
				db, ok := recorder.(*sessiondb.SessionDB)
				if !ok {
					return recorder, nil
				}
				return &rewindCommitFault{db, tc.committed}, nil
			}
			result, err := h.manager.RewindConversation(t.Context(), s.ID, req)
			if tc.committed {
				if err != nil || !result.FilesRestored {
					t.Fatalf("commit = %+v, %v", result, err)
				}
			} else if failure, ok := errors.AsType[*RewindError](err); !ok || failure.Details["rolled_back"] != "true" {
				t.Fatalf("restore failure = %v", err)
			} else if content := logs.String(); !strings.Contains(content, `"step":"commit"`) || !strings.Contains(content, `"cause":"deadline"`) {
				t.Fatalf("missing rewind failure reason: %s", content)
			}
			requireCheckpointFile(t, root, "tracked.txt", tc.content)
			row, found, err := h.manager.checkpoints.recovery.CheckoutRecovery(t.Context(), s.ID, req.IdempotencyKey)
			if err != nil || !found || row.Phase != tc.phase {
				t.Fatalf("journal = %+v, %v", row, err)
			}
		})
	}
}

func TestRewindPreparedJournalRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, applied, phase string }{
		{"Should preserve a manual edit after preparation and before any write", "[]", "rolled_back"},
		{"Should keep the safety ref when compensation would overwrite a manual edit", `["tracked.txt"]`, "recovery_incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, s, root := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "before recovery")
			row := checkpointJournalFixture(t, h, s, "prepared")
			row.AppliedPathsJSON = tc.applied
			if err := h.manager.persistRecovery(t.Context(), &row); err != nil {
				t.Fatal(err)
			}
			checkpointWrite(t, root, "tracked.txt", "manual after crash")
			if err := h.manager.Stop(t.Context(), s.ID); err != nil {
				t.Fatal(err)
			}
			repo := h.manager.checkpoints.recovery
			h.manager = newManagerWithHarness(
				t,
				h,
				WithSessionCheckpoints(
					CheckpointDependencies{
						Config:        config.DefaultSessionCheckpointsConfig(),
						History:       h.manager.checkpoints.history,
						Recovery:      repo,
						LiveProcesses: emptyCheckoutProcesses,
					},
				),
			)
			_, err := h.manager.RecoverCheckpointRewinds(t.Context(), nil)
			if tc.phase == "rolled_back" && err != nil ||
				tc.phase == "recovery_incomplete" && !errors.Is(err, ErrRewindRecoveryIncomplete) {
				t.Fatalf("reconciliation = %v", err)
			}
			got, found, err := repo.CheckoutRecovery(t.Context(), row.SessionID, row.IdempotencyKey)
			if err != nil || !found || got.Phase != tc.phase {
				t.Fatalf("recovery = %+v, %v", got, err)
			}
			requireCheckpointFile(t, root, "tracked.txt", "manual after crash")
			if strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) != (tc.phase == "recovery_incomplete") {
				t.Fatal("safety pin disagrees with journal")
			}
		})
	}
}
