package session

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
)

func TestRewindTranscriptCheckpoints(t *testing.T) {
	t.Parallel()
	t.Run("Should search before pagination and archive only the selected suffix", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		s := createSession(t, h)
		stopCheckpointHarness(t, h, s.ID)
		first := strings.Repeat("a", 210) + "needle"
		checkpointPrompts(t, h, s.ID, first, "second", "third needle", "fourth")
		page := checkpointPage(t, h.manager, s.ID, 4)
		for i, cp := range page.Checkpoints {
			if cp.CheckpointIndex != int64(4-i) || cp.AttachmentCount != 0 || i > 0 && cp.Sequence >= page.Checkpoints[i-1].Sequence {
				t.Fatalf("row %d = %+v", i, cp)
			}
		}
		opts := ListCheckpointsOptions{Query: "NEEDLE", Limit: 1}
		older, err := h.manager.ListCheckpoints(t.Context(), s.ID, opts)
		if err != nil || len(older.Checkpoints) != 1 || older.Checkpoints[0].PromptPreview != "third needle" || older.NextCursor == "" {
			t.Fatalf("first page = %+v, %v", older, err)
		}
		opts.Cursor = older.NextCursor
		last, err := h.manager.ListCheckpoints(t.Context(), s.ID, opts)
		if err != nil || len(last.Checkpoints) != 1 || last.Checkpoints[0].CheckpointIndex != 1 || strings.Contains(last.Checkpoints[0].PromptPreview, "needle") {
			t.Fatalf("second page = %+v, %v", last, err)
		}
		p := checkpointPreviewFor(t, h.manager, s.ID, page.Checkpoints[2].MessageID)
		if p.DiscardedTurns != 3 || p.DiscardedMessages != 6 || p.Generation != page.Generation || p.MaxSequence != page.MaxSequence || p.TargetPromptPreview != "second" {
			t.Fatalf("preview = %+v", p)
		}
		req := checkpointRequest(p, "cut-second")
		result, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || result.TranscriptEpoch != 1 || result.DiscardedTurns != 3 || result.DiscardedMessages != p.DiscardedMessages || result.FilesRestored {
			t.Fatalf("rewind = %+v, %v", result, err)
		}
		if _, err := h.manager.ListCheckpoints(t.Context(), s.ID, opts); !errors.Is(err, ErrCheckpointCursorStale) {
			t.Fatalf("stale page = %v", err)
		}
		for filter, count := range map[store.EventArchiveFilter]int{store.EventArchiveUnarchived: 1, store.EventArchiveArchived: 3, store.EventArchiveAll: 4} {
			rows, err := h.manager.Events(t.Context(), s.ID, store.EventQuery{Type: acp.EventTypeUserMessage, Archive: filter})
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
			if _, err := h.manager.RewindConversation(t.Context(), s.ID, conflict); !errors.Is(err, store.ErrConversationRewindIdempotencyConflict) {
				t.Fatalf("receipt conflict = %v", err)
			}
		}
		req.RestoreFiles = true
		if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, ErrRewindPlanDigestRequired) {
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
			if err != nil || !got.Replayed || got.MaxSequence != first.MaxSequence || got.Generation != first.Generation || got.TranscriptEpoch != first.TranscriptEpoch || len(h.driver.startCalls) != calls {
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
		audits, err := h.manager.Events(t.Context(), s.ID, store.EventQuery{Type: events.SessionConversationRewound, Archive: store.EventArchiveArchived})
		if err != nil || len(audits) != 4 {
			t.Fatalf("audits = %d, %v", len(audits), err)
		}
		if _, err := h.manager.Resume(t.Context(), s.ID); err != nil {
			t.Fatal(err)
		}
		checkpointPrompts(t, h, s.ID, "new root")
		if got := h.driver.promptCalls[len(h.driver.promptCalls)-1].Message; strings.Contains(got, "<compozy_context_replay") {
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
		if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{ID: "held", SessionID: s.ID, Text: "pending", QueueCap: 2, Now: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		p := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		if p.PendingInputs != 1 {
			t.Fatalf("preview queue = %d", p.PendingInputs)
		}
		if _, err := h.manager.RewindConversation(t.Context(), s.ID, checkpointRequest(p, "queue")); !errors.Is(err, ErrConversationRewindPendingInputs) || h.driver.stopCalls != 0 {
			t.Fatalf("pending input = %v, stops = %d", err, h.driver.stopCalls)
		}
	})
}

func TestRewindTurnFences(t *testing.T) {
	t.Parallel()
	for _, running := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should serialize two rewind attempts when running is %t", running), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			s := createSession(t, h)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "target")
			target := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
			if running {
				stream := make(chan acp.AgentEvent)
				h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return stream, nil }
				h.driver.cancelHook = func(*fakeProcess) error { close(stream); return nil }
				if _, err := h.manager.Prompt(t.Context(), s.ID, "in flight"); err != nil {
					t.Fatal(err)
				}
			}
			p := checkpointPreviewFor(t, h.manager, s.ID, target.MessageID)
			req := checkpointRequest(p, "attempt")
			if running {
				if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, ErrConversationRewindBusy) {
					t.Fatalf("busy = %v", err)
				}
				req.StopIfRunning = true
				if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, ErrRewindExpectedTurnRequired) {
					t.Fatalf("missing turn = %v", err)
				}
				req.ExpectedTurnID = "old-turn"
				if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, ErrConversationRewindFenceConflict) || h.driver.cancelCalls != 0 {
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
			if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, store.ErrConversationRewindTargetNotFound) {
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
				if _, err := h.manager.RewindConversation(t.Context(), s.ID, req); !errors.Is(err, ErrConversationRewindFenceConflict) {
					t.Fatalf("stop=%t sequence=%d: %v", stop, seq, err)
				}
			}
		}
	})
}
