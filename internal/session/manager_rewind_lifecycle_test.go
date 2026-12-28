package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestRewindTranscriptCheckpoints(t *testing.T) {
	t.Parallel()
	t.Run("Should normalize final sigma before the checkpoint query and cursor binding", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "ΟΣ", "ος")
		p, err := h.manager.ListCheckpoints(t.Context(), s.ID, ListCheckpointsOptions{Query: "ΟΣ", Limit: 1})
		if err != nil || len(p.Checkpoints) != 1 || p.NextCursor == "" {
			t.Fatalf("search = %+v, %v", p, err)
		}
		end, err := h.manager.ListCheckpoints(
			t.Context(),
			s.ID,
			ListCheckpointsOptions{Query: "ος", Limit: 1, Cursor: p.NextCursor},
		)
		if err != nil || len(end.Checkpoints) != 1 || end.Checkpoints[0].PromptPreview != "ΟΣ" || end.NextCursor != "" {
			t.Fatalf("search continuation = %+v, %v", end, err)
		}
	})
	t.Run("Should search before pagination and archive only the selected suffix", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		first := strings.Repeat("a", 210) + "needle"
		checkpointPrompts(t, h, s.ID, first, "second", "third needle", "fourth")
		page := checkpointPage(t, h.manager, s.ID, 4)
		for i, cp := range page.Checkpoints {
			if cp.CheckpointIndex != int64(4-i) || cp.AttachmentCount != 0 ||
				i > 0 && cp.Sequence >= page.Checkpoints[i-1].Sequence {
				t.Fatalf("row %d = %+v", i, cp)
			}
		}
		opts := ListCheckpointsOptions{Query: "NEEDLE", Limit: 1}
		older, err := h.manager.ListCheckpoints(t.Context(), s.ID, opts)
		if err != nil || len(older.Checkpoints) != 1 || older.Checkpoints[0].PromptPreview != "third needle" ||
			older.NextCursor == "" {
			t.Fatalf("first page = %+v, %v", older, err)
		}
		opts.Cursor = older.NextCursor
		last, err := h.manager.ListCheckpoints(t.Context(), s.ID, opts)
		if err != nil || len(last.Checkpoints) != 1 || last.Checkpoints[0].CheckpointIndex != 1 ||
			strings.Contains(last.Checkpoints[0].PromptPreview, "needle") {
			t.Fatalf("second page = %+v, %v", last, err)
		}
		p := checkpointPreviewFor(t, h.manager, s.ID, page.Checkpoints[2].MessageID)
		if p.DiscardedTurns != 3 || p.DiscardedMessages != 6 || p.Generation != page.Generation ||
			p.MaxSequence != page.MaxSequence ||
			p.TargetPromptPreview != "second" {
			t.Fatalf("preview = %+v", p)
		}
		req := checkpointRequest(p, "cut-second")
		result, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || result.TranscriptEpoch != 1 || result.DiscardedTurns != 3 ||
			result.DiscardedMessages != p.DiscardedMessages ||
			result.FilesRestored {
			t.Fatalf("rewind = %+v, %v", result, err)
		}
		escalations, err := h.manager.Events(t.Context(), s.ID, store.EventQuery{
			Type: events.SessionStopEscalated, Archive: store.EventArchiveArchived,
		})
		if err != nil || len(escalations) == 0 {
			t.Fatalf("archived stop escalations = %d, %v", len(escalations), err)
		}
		if _, err := h.manager.ListCheckpoints(t.Context(), s.ID, opts); !errors.Is(err, ErrCheckpointCursorStale) {
			t.Fatalf("stale page = %v", err)
		}
		for filter, count := range map[store.EventArchiveFilter]int{store.EventArchiveUnarchived: 1, store.EventArchiveArchived: 3, store.EventArchiveAll: 4} {
			rows, err := h.manager.Events(
				t.Context(),
				s.ID,
				store.EventQuery{Type: acp.EventTypeUserMessage, Archive: filter},
			)
			if err != nil || len(rows) != count {
				t.Fatalf("archive %q = %d, %v", filter, len(rows), err)
			}
		}
		for _, change := range []func(*ConversationRewindOptions){
			func(r *ConversationRewindOptions) { r.StopIfRunning = true; r.ExpectedTurnID = "other" },
			func(r *ConversationRewindOptions) { r.ExpectedGeneration++ },
			func(r *ConversationRewindOptions) {
				r.RestoreFiles = true
				r.ExpectedRestorePlanDigest = "sha256:" + strings.Repeat("a", 64)
			},
		} {
			conflict := req
			change(&conflict)
			if _, err := h.manager.RewindConversation(
				t.Context(),
				s.ID,
				conflict,
			); !errors.Is(
				err,
				store.ErrConversationRewindIdempotencyConflict,
			) {
				t.Fatalf("receipt conflict = %v", err)
			}
		}
		req.RestoreFiles = true
		if _, err := h.manager.RewindConversation(
			t.Context(),
			s.ID,
			req,
		); !errors.Is(
			err,
			ErrRewindPlanDigestRequired,
		) {
			t.Fatalf("invalid retry = %v", err)
		}
	})

	t.Run("Should preserve the first receipt across consecutive cuts, stop and restart", func(t *testing.T) {
		t.Parallel()
		epoch := newFakeTranscriptEpochStore()
		h := newHarness(t, WithTranscriptEpochStore(epoch))
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "first", "second", "third", "fourth")
		var first ConversationRewindResult
		var original ConversationRewindOptions
		retry := func() {
			t.Helper()
			calls := len(h.driver.startCalls)
			got, err := h.manager.RewindConversation(t.Context(), s.ID, original)
			if err != nil || !got.Replayed || got.MaxSequence != first.MaxSequence ||
				got.Generation != first.Generation ||
				got.TranscriptEpoch != first.TranscriptEpoch ||
				len(h.driver.startCalls) != calls {
				t.Fatalf("receipt retry = %+v, %v", got, err)
			}
		}
		for index := 4; index > 0; index-- {
			page := checkpointPage(t, h.manager, s.ID, index)
			p := checkpointPreviewFor(t, h.manager, s.ID, page.Checkpoints[0].MessageID)
			req := checkpointRequest(p, fmt.Sprintf("cut-%d", index))
			result, err := h.manager.RewindConversation(t.Context(), s.ID, req)
			if err != nil || result.TranscriptEpoch != int64(5-index) || result.DiscardedTurns != 1 {
				t.Fatalf("cut %d = %+v, %v", index, result, err)
			}
			if index == 4 {
				first, original = result, req
				retry()
			}
		}
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		retry()
		h.manager = newManagerWithHarness(t, h, WithTranscriptEpochStore(epoch))
		retry()
		if _, active := h.manager.Get(s.ID); active {
			t.Fatal("retry restarted a stopped session")
		}
		audits, err := h.manager.Events(
			t.Context(),
			s.ID,
			store.EventQuery{Type: events.SessionConversationRewound, Archive: store.EventArchiveArchived},
		)
		if err != nil || len(audits) != 4 {
			t.Fatalf("audits = %d, %v", len(audits), err)
		}
		if _, err := h.manager.Resume(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		checkpointPrompts(t, h, s.ID, "new root")
		if got := h.driver.promptCalls[len(h.driver.promptCalls)-1].Message; strings.Contains(
			got,
			"<compozy_context_replay",
		) {
			t.Fatalf("unexpected replay: %s", got)
		}
	})

	t.Run("Should refuse pending inputs before stopping the session", func(t *testing.T) {
		t.Parallel()
		db := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(db))
		registerManagerInputQueueWorkspace(t, db, h)
		s := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, s)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "queued target")
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		if _, _, err := db.EnqueueSessionInput(
			t.Context(),
			store.SessionInputQueueInsert{
				ID:        "held",
				SessionID: s.ID,
				Text:      "pending",
				QueueCap:  2,
				Now:       time.Now().UTC(),
			},
		); err != nil {
			t.Fatal(err)
		}
		p := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		if p.PendingInputs != 1 {
			t.Fatalf("preview queue = %d", p.PendingInputs)
		}
		if _, err := h.manager.RewindConversation(
			t.Context(),
			s.ID,
			checkpointRequest(p, "queue"),
		); !errors.Is(err, ErrConversationRewindPendingInputs) ||
			h.driver.stopCalls != 0 {
			t.Fatalf("pending input = %v, stops = %d", err, h.driver.stopCalls)
		}
	})
}

func TestRewindTurnFences(t *testing.T) {
	t.Parallel()
	t.Run("Should report a pending password request between turns until it settles", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "target")
		id := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID

		h.manager.applyAttentionProjection(s.ID, store.SessionAttention{PendingCredentialCount: 1})
		p := checkpointPreviewFor(t, h.manager, s.ID, id)
		if !p.HasOpenDecision || p.ActiveTurnRunning || p.ActiveTurnID != "" || p.PendingInputs != 0 {
			t.Fatalf("idle preview with a pending password request = %+v", p)
		}
		h.manager.applyAttentionProjection(s.ID, store.SessionAttention{})
		if checkpointPreviewFor(t, h.manager, s.ID, id).HasOpenDecision {
			t.Fatal("preview still reports an open decision after the password request settled")
		}
	})
	t.Run("Should preview only surviving password requests after an agent crash", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openManagerInputQueueStore(t)
		var fault deriveAttentionFault
		h := newHarness(t, fault.option(db))
		registerManagerInputQueueWorkspace(t, db, h)
		cleanupTestManager(t, h.manager)
		s := createSession(t, h)
		checkpointPrompts(t, h, s.ID, "target")
		const requestID = "crq_rewind"
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
			return tx.Insert(credential.Request{
				RequestID: requestID, ProfileID: s.ProfileID, WorkspaceID: s.WorkspaceID, SessionID: s.ID,
				Subject: []byte("{}"), UseDigest: requestID, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
			})
		}); err != nil {
			t.Fatal(err)
		}

		proc := h.driver.lastProcess()
		proc.crash(errors.New("agent crashed"), "")
		h.notifier.waitForStopped(t, s.ID)
		if _, resident := h.manager.Get(s.ID); resident {
			t.Fatal("crashed session is still resident")
		}
		if meta := readMeta(t, s.MetaPath()); meta.StopReason == nil || *meta.StopReason != store.StopAgentCrashed {
			t.Fatalf("unexpected stop reason: %v", meta.StopReason)
		}
		id := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID
		if p := checkpointPreviewFor(t, h.manager, s.ID, id); !p.HasOpenDecision || p.ActiveTurnRunning {
			t.Fatalf("preview after crash = %+v", p)
		}
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, _ time.Time) error {
			_, err := tx.Settle(requestID, credential.Decision{
				Status: credential.RequestDenied, Actor: credential.ActorOperator,
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		// Simulate stale provider counts after the password request settles.
		if _, err := db.DB().ExecContext(ctx,
			"UPDATE sessions SET pending_permission_count=1, pending_clarify_count=1 WHERE id=?", s.ID,
		); err != nil {
			t.Fatal(err)
		}
		if checkpointPreviewFor(t, h.manager, s.ID, id).HasOpenDecision {
			t.Fatal("preview reported a stale decision after the password request settled")
		}

		fault.armed.Store(true)
		checkpointPage(t, h.manager, s.ID, 1)
		if fault.failed.Load() != 0 {
			t.Fatal("the checkpoint list read session attention")
		}
		_, err := h.manager.PreviewRewind(ctx, s.ID, PreviewRewindOptions{MessageID: id})
		fault.armed.Store(false)
		if !errors.Is(err, errDeriveInjectedCrash) {
			t.Fatalf("preview with unavailable attention = %v", err)
		}
		if _, resident := h.manager.Get(s.ID); resident || h.driver.lastProcess() != proc {
			t.Fatal("preview restarted the crashed session")
		}
	})
	t.Run("Should replay a finalized idle receipt without stopping a newer turn", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "target")
		id := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID
		req := checkpointRequest(checkpointPreviewFor(t, h.manager, s.ID, id), "idle")
		req.StopIfRunning = true
		first, err := h.manager.RewindConversation(ctx, s.ID, req)
		if err != nil {
			t.Fatal(err)
		}
		stream := make(chan acp.AgentEvent, 2)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return stream, nil }
		out, err := h.manager.Prompt(ctx, s.ID, "new")
		if err != nil {
			t.Fatal(err)
		}
		turn := first.Session.CurrentTurnID()
		h.driver.mu.Lock()
		cancelsBeforeRetry := h.driver.cancelCalls
		stopsBeforeRetry := h.driver.stopCalls
		h.driver.mu.Unlock()
		retry, err := h.manager.RewindConversation(ctx, s.ID, req)
		h.driver.mu.Lock()
		cancels, stops := h.driver.cancelCalls, h.driver.stopCalls
		h.driver.mu.Unlock()
		active := first.Session.CurrentTurnID()
		emitDonePromptEvents(stream, first.Session.Info().ACPSessionID, turn)
		close(stream)
		collectEvents(t, out)
		if err != nil || !retry.Replayed || retry.Generation != first.Generation || active == "" || active != turn ||
			cancels != cancelsBeforeRetry || stops != stopsBeforeRetry {
			t.Fatalf("retry=%+v, err=%v, active turn=%q, cancellations=%d, stops=%d",
				retry, err, active, cancels-cancelsBeforeRetry, stops-stopsBeforeRetry)
		}
	})
	for _, running := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should serialize two rewind attempts when running is %t", running), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			s := createSession(t, h)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "target")
			target := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
			if running {
				stream := make(chan acp.AgentEvent, 2)
				h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return stream, nil }
				closeStream := sync.OnceFunc(func() { close(stream) })
				h.driver.cancelHook = func(*fakeProcess) error {
					closeStream()
					return nil
				}
				if _, err := h.manager.Prompt(t.Context(), s.ID, "in flight"); err != nil {
					t.Fatal(err)
				}
			}
			p := checkpointPreviewFor(t, h.manager, s.ID, target.MessageID)
			req := checkpointRequest(p, "attempt")
			if running {
				if _, err := h.manager.RewindConversation(
					t.Context(),
					s.ID,
					req,
				); !errors.Is(
					err,
					ErrConversationRewindBusy,
				) {
					t.Fatalf("busy = %v", err)
				}
				req.StopIfRunning = true
				if _, err := h.manager.RewindConversation(
					t.Context(),
					s.ID,
					req,
				); !errors.Is(
					err,
					ErrRewindExpectedTurnRequired,
				) {
					t.Fatalf("missing turn = %v", err)
				}
				req.ExpectedTurnID = "old-turn"
				if _, err := h.manager.RewindConversation(
					t.Context(),
					s.ID,
					req,
				); !errors.Is(err, ErrConversationRewindFenceConflict) ||
					h.driver.cancelCalls != 0 {
					t.Fatalf("different turn = %v", err)
				}
				req.ExpectedTurnID = p.ActiveTurnID
			}
			completed := make(chan error, 2)
			for i := range 2 {
				go func() {
					attempt := req
					attempt.IdempotencyKey = fmt.Sprintf("attempt-%d", i)
					result, err := h.manager.RewindConversation(t.Context(), s.ID, attempt)
					if err == nil && result.StoppedActiveTurn != running {
						err = fmt.Errorf("stopped_active_turn = %t", result.StoppedActiveTurn)
					}
					completed <- err
				}()
			}
			a, b := <-completed, <-completed
			if a != nil {
				a, b = b, a
			}
			if a != nil || !errors.Is(b, ErrConversationRewindFenceConflict) {
				t.Fatalf("competing commits = %v / %v", a, b)
			}
			page := checkpointPage(t, h.manager, s.ID, 0)
			req.MessageID = "unknown"
			req.ExpectedEpoch, req.ExpectedGeneration, req.ExpectedMaxSequence = page.TranscriptEpoch, page.Generation, page.MaxSequence
			if _, err := h.manager.RewindConversation(
				t.Context(),
				s.ID,
				req,
			); !errors.Is(
				err,
				store.ErrConversationRewindTargetNotFound,
			) {
				t.Fatalf("fresh missing target = %v", err)
			}
		})
	}
	t.Run("Should reject idle and stopped requests with a stale or future sequence", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "first")
		p := checkpointPreviewFor(t, h.manager, s.ID, checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID)
		req := checkpointRequest(p, "stale")
		req.StopIfRunning, req.ExpectedTurnID = true, "expired"
		checkpointPrompts(t, h, s.ID, "later")
		for _, stop := range []bool{false, true} {
			if stop {
				if err := h.manager.Stop(t.Context(), s.ID); err != nil {
					t.Fatal(err)
				}
			}
			page := checkpointPage(t, h.manager, s.ID, 2)
			for _, seq := range []int64{p.MaxSequence, page.MaxSequence + 1} {
				req.ExpectedMaxSequence = seq
				if _, err := h.manager.RewindConversation(
					t.Context(),
					s.ID,
					req,
				); !errors.Is(
					err,
					ErrConversationRewindFenceConflict,
				) {
					t.Fatalf("stop=%t sequence=%d: %v", stop, seq, err)
				}
			}
		}
	})
	// Invariant: after an idle preview, only a background MCP summary refresh may advance the fence.
	for _, later := range []string{EventTypeMCPChanged, events.HookDispatchStart} {
		t.Run("Should decide an idle rewind after a later "+later+" event", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newHarness(t)
			s := createSession(t, h)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "target")
			id := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID
			p := checkpointPreviewFor(t, h.manager, s.ID, id)
			var err error
			if later == EventTypeMCPChanged {
				err = h.manager.RecordMCPChanged(ctx, s.ID, MCPSummary{Usable: 1})
			} else {
				_, _, err = h.manager.appendDurableSessionEvent(ctx, s.ID, store.SessionEvent{
					ID: "background", SessionID: s.ID, AgentName: s.AgentName, TurnID: "background",
					Type: later, Content: `{}`, Timestamp: time.Now().UTC(),
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			if page := checkpointPage(t, h.manager, s.ID, 1); page.MaxSequence != p.MaxSequence+1 {
				t.Fatalf("max sequence after %s = %d, preview = %d", later, page.MaxSequence, p.MaxSequence)
			}
			_, err = h.manager.RewindConversation(ctx, s.ID, checkpointRequest(p, "later"))
			if later != EventTypeMCPChanged {
				if !errors.Is(err, ErrConversationRewindFenceConflict) {
					t.Fatalf("rewind after %s = %v", later, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("rewind after %s = %v", later, err)
			}
			kept, err := h.manager.Events(ctx, s.ID, store.EventQuery{
				Type: EventTypeMCPChanged, Archive: store.EventArchiveUnarchived,
			})
			if err != nil || len(kept) != 0 {
				t.Fatalf("summary events kept after the cut = %+v, %v", kept, err)
			}
		})
	}
}

func TestRewindEligibility(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse a completed move before any transcript mutation", func(t *testing.T) {
		t.Parallel()
		f := newMovedForkFixture(t, false, nil)
		f.complete(t)
		_, err := f.h.manager.RewindConversation(
			t.Context(),
			f.source.ID,
			ConversationRewindOptions{MessageID: "target", IdempotencyKey: "moved"},
		)
		if _, ok := errors.AsType[*ErrSessionMoved](err); !ok {
			t.Fatalf("moved = %v", err)
		}
	})
	t.Run("Should preserve an archived session", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		s := h.newDeriveSource(t)
		req := h.rewindOpts(t, s.ID, "Start the migration", "archive")
		if err := h.manager.Stop(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, s.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, ErrSessionArchived) {
			t.Fatalf("archived = %v", err)
		}
		page := checkpointPage(t, h.manager, s.ID, 2)
		if page.RewindEligible || page.RewindIneligibleReason != "session_archived" {
			t.Fatalf("archive eligibility = %+v", page)
		}
	})
	for _, kind := range []string{"spawn", "goal", "system"} {
		t.Run("Should refuse a managed "+kind+" session in preview and commit", func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			s := createSession(t, h)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "managed target")
			switch kind {
			case "goal":
				_, _, err := h.manager.appendDurableSessionEvent(t.Context(), s.ID, store.SessionEvent{
					ID:        "goal",
					AgentName: s.AgentName,
					SessionID: s.ID,
					TurnID:    "goal-turn",
					Type:      EventTypeGoalSnapshotChanged,
					Content:   `{"run_id":"running"}`,
					Timestamp: time.Now().UTC(),
				})
				if err != nil {
					t.Fatal(err)
				}
			case "spawn":
				s.mu.Lock()
				s.Lineage = &store.SessionLineage{Kind: store.LineageKindSpawn, SpawnRole: "worker"}
				s.mu.Unlock()
			case "system":
				s.mu.Lock()
				s.Type = SessionTypeSystem
				s.mu.Unlock()
			}
			page := checkpointPage(t, h.manager, s.ID, 1)
			if page.RewindEligible || page.RewindIneligibleReason != "rewind_managed_session" {
				t.Fatalf("managed eligibility = %+v", page)
			}
			mid := page.Checkpoints[0].MessageID
			if _, err := h.manager.PreviewRewind(
				t.Context(),
				s.ID,
				PreviewRewindOptions{MessageID: mid},
			); !errors.Is(
				err,
				ErrConversationRewindManaged,
			) {
				t.Fatalf("preview = %v", err)
			}
			if _, err := h.manager.RewindConversation(
				t.Context(),
				s.ID,
				ConversationRewindOptions{MessageID: mid, IdempotencyKey: "managed"},
			); !errors.Is(err, ErrConversationRewindManaged) ||
				h.driver.stopCalls != 0 {
				t.Fatalf("commit = %v", err)
			}
		})
	}
}

func TestRewindRunningTurnBoundary(t *testing.T) {
	t.Parallel()
	t.Run("Should leave a newer steer intact without requesting cancellation", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		stream := make(chan acp.AgentEvent, 2)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return stream, nil }
		output, err := h.manager.Prompt(t.Context(), s.ID, "head")
		if err != nil {
			t.Fatal(err)
		}
		p := checkpointPreviewFor(t, h.manager, s.ID, checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID)
		req := checkpointRequest(p, "before-steer")
		req.StopIfRunning, req.ExpectedTurnID = true, p.ActiveTurnID
		input := func(name string) promptRequest {
			t.Helper()
			entry := store.SessionInputQueueEntry{
				ID:           name,
				SessionID:    s.ID,
				MessageID:    "message-" + name,
				Text:         name,
				EventID:      "event-" + name,
				TargetTurnID: p.ActiveTurnID,
			}
			r, err := h.manager.injectedSteerInputRequest(s, &entry)
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		h.manager.recordBatchedPromptInputs(
			t.Context(),
			s,
			"",
			[]batchedPromptInput{{request: input("follower"), message: "follower"}},
		)
		steer := input("steer")
		if err := h.manager.recordPromptInputEvent(t.Context(), s, &steer); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.RewindConversation(
			t.Context(),
			s.ID,
			req,
		); !errors.Is(err, ErrConversationRewindFenceConflict) ||
			h.driver.cancelCalls != 0 {
			t.Fatalf("steer race = %v", err)
		}
		page := checkpointPage(t, h.manager, s.ID, 3)
		for _, row := range page.Checkpoints[:2] {
			preview := checkpointPreviewFor(t, h.manager, s.ID, row.MessageID)
			if row.FileState != "unavailable" || row.UnavailableReason != "mid_turn_boundary" ||
				preview.FileRestoreEligible ||
				preview.FileRestoreIneligibleReason != "mid_turn_boundary" {
				t.Fatalf("boundary = %+v, preview = %+v", row, preview)
			}
		}
		emitDonePromptEvents(stream, s.Info().ACPSessionID, p.ActiveTurnID)
		close(stream)
		collectEvents(t, output)
	})
	// Invariant: the rewind accepts only the question that its own stop cancels.
	for _, status := range []toolspkg.ClarifyStatus{toolspkg.ClarifyStatusCanceled, toolspkg.ClarifyStatusResolved} {
		t.Run("Should decide a rewind whose stop records a "+string(status)+" question", func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			s := createSession(t, h)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "target")
			p := checkpointPreviewFor(
				t, h.manager, s.ID, checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID,
			)
			var published atomic.Bool
			h.manager.SetStopWaitCanceler(func(ctx context.Context, _ string) error {
				if published.Swap(true) {
					return nil
				}
				now := time.Now().UTC()
				var answer *toolspkg.ClarifyAnswer
				if status == toolspkg.ClarifyStatusResolved {
					answer = &toolspkg.ClarifyAnswer{Choice: new(0)}
				}
				return h.manager.PublishClarifyEvent(ctx, toolspkg.ClarifyEvent{
					Status: status, At: now, Answer: answer,
					Request: toolspkg.ClarifyPending{
						RequestID: "open-question", WorkspaceID: h.workspaceID, SessionID: s.ID,
						AgentName: s.Info().AgentName, Question: "Proceed?", Choices: []string{"Yes"}, AskedAt: now,
					},
				})
			})
			_, err := h.manager.RewindConversation(t.Context(), s.ID, checkpointRequest(p, "open-question"))
			if !published.Load() {
				t.Fatal("the stop did not cancel the open question")
			}
			if status == toolspkg.ClarifyStatusCanceled && err != nil {
				t.Fatalf("rewind after its own cancellation = %v", err)
			}
			if status != toolspkg.ClarifyStatusCanceled && !errors.Is(err, ErrConversationRewindFenceConflict) {
				t.Fatalf("rewind after an answered question = %v", err)
			}
		})
	}
	t.Run("Should retain history if cancellation does not settle before the deadline", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		stream := make(chan acp.AgentEvent, 2)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return stream, nil }
		h.driver.cancelHook = func(*fakeProcess) error { cancel(); return nil }
		output, err := h.manager.Prompt(t.Context(), s.ID, "still running")
		if err != nil {
			t.Fatal(err)
		}
		p := checkpointPreviewFor(t, h.manager, s.ID, checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0].MessageID)
		req := checkpointRequest(p, "cancel-timeout")
		req.StopIfRunning, req.ExpectedTurnID = true, p.ActiveTurnID
		_, err = h.manager.RewindConversation(ctx, s.ID, req)
		close(stream)
		collectEvents(t, output)
		if !errors.Is(err, ErrConversationRewindStopTimeout) {
			t.Fatalf("cancellation = %v", err)
		}
		checkpointPage(t, h.manager, s.ID, 1)
	})
}

func TestRewindReplayBudget(t *testing.T) {
	t.Parallel()
	for _, available := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should bound replay after two cuts with history access %t", available), func(t *testing.T) {
			t.Parallel()
			epoch := newFakeTranscriptEpochStore()
			h := newHarness(t, WithTranscriptEpochStore(epoch))
			s := createSession(t, h)
			stopCheckpointHarness(t, h, s.ID)
			for i := range 6 {
				checkpointPrompts(t, h, s.ID, fmt.Sprintf("retain-%d ", i)+strings.Repeat("x", 2000))
			}
			checkpointPrompts(t, h, s.ID, "drop-1", "drop-2")
			for n := 8; n > 6; n-- {
				cp := checkpointPage(t, h.manager, s.ID, n).Checkpoints[0]
				p := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
				if _, err := h.manager.RewindConversation(
					t.Context(),
					s.ID,
					checkpointRequest(p, cp.PromptPreview),
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.Stop(t.Context(), s.ID); err != nil {
				t.Fatal(err)
			}
			h.manager = newManagerWithHarness(t, h, WithTranscriptEpochStore(epoch))
			resumed, err := h.manager.Resume(t.Context(), s.ID)
			if err != nil {
				t.Fatal(err)
			}
			checkpointPage(t, h.manager, s.ID, 6)
			ws, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			ws.Config.Session.Derive.MaxReplayBytes = 8192
			ws.Config.Session.Derive.MaxMessageBytes = 16384
			block, _, err := h.manager.buildResumeReplay(
				t.Context(),
				resumed,
				rebuildReplayContext{workspace: &ws, historyAvailable: available, reason: "conversation_rewind"},
			)
			if err != nil {
				t.Fatal(err)
			}
			msgs := resumeReplayMessagesFromPrompt(t, block)
			if replayArrayBytes(msgs) > 8192 || !importedContains(msgs, "retain-0") ||
				!importedContains(msgs, "retain-5") || importedContains(msgs, "retain-1") ||
				strings.Contains(block, "drop-") ||
				strings.Contains(block, "compozy__session_history tool") != available {
				t.Fatalf("replay = %s", block)
			}
		})
	}
}
