package session

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/events"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

// Invariant: only the turn that consumed the message settles its watch; owner: session reply service.
func TestReplyWatchReconcile(t *testing.T) {
	for _, tc := range []struct {
		name, outcome, text string
		fail, canceled      bool
	}{
		{name: "Should return the last assistant message UT-040", outcome: "completed", text: "final answer"},
		{name: "Should use the failure summary UT-043", outcome: "failed", text: "provider failed", fail: true},
		{name: "Should preserve cancellation UT-043", outcome: "canceled", text: "partial answer", canceled: true},
		{name: "Should bound Unicode text UT-041", outcome: "completed", text: strings.Repeat("界", 12001)},
		{name: "Should supply an empty reply body UT-041", outcome: "completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, w := replyWatchFixtureWithTitle(t, "Original title", nil)
			if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
				t.Fatal(err)
			}
			recordReplyEvent(
				t,
				h,
				target,
				acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID),
			)
			if tc.fail {
				recordReplyEvent(
					t,
					h,
					target,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: "unsent draft"},
				)
			}
			if tc.text != "" && !tc.fail {
				recordReplyEvent(
					t,
					h,
					target,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: tc.text},
				)
			}
			recordReplyEvent(
				t,
				h,
				target,
				acp.AgentEvent{
					Type:   acp.EventTypeAgentMessage,
					TurnID: "watched",
					Text:   "nested output",
				}.WithProviderToolMetadata(
					"nested-tool",
					"",
					"",
				),
			)
			if tc.fail {
				recordReplyEvent(
					t,
					h,
					target,
					acp.AgentEvent{Type: acp.EventTypeError, TurnID: "watched", Error: tc.text},
				)
			}
			done := acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"}
			if tc.canceled {
				done.PromptStopReason = acp.PromptStopReasonCancelled
			}
			recordReplyEvent(t, h, target, done)
			// A different turn must never contribute text, even if it finished later.
			recordReplyEvent(
				t,
				h,
				target,
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "other", Text: "unrelated answer"},
			)
			service.OnTurnSettled(t.Context(), target.ID, "other")
			got, err := db.GetReplyWatch(t.Context(), w.ID)
			want := tc.text
			if want == "" {
				want = "(no reply text)"
			}
			cut := len([]rune(want)) > 12000
			if cut {
				want = string([]rune(want)[:12000])
			}
			if err != nil || got.State != "fired" || got.Outcome != tc.outcome || got.ReplyText != want ||
				got.ReplyTruncated != cut ||
				got.TurnID != "watched" {
				t.Fatalf("watch = %+v, %v", got, err)
			}
			if tc.text == "" || tc.fail {
				requireReplyMarkers(t, h, target.ID, 0)
			} else {
				marker := requireReplyMarkers(t, h, target.ID, 1)[0]
				if marker.MessageID != w.MessageID || marker.WatchID != w.ID || marker.TurnID != "watched" ||
					marker.SenderSessionID != sender.ID || marker.SenderWorkspaceID != h.workspaceID ||
					marker.SenderTitle != "Original title" || marker.Outcome != tc.outcome || marker.Interim || marker.AnswerID == "" {
					t.Fatalf("wrong reply marker: %+v", marker)
				}
			}
		})
	}
	t.Run("Should prefer a recorded turn over terminal queue evidence UT-043 UT-048", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID),
		)
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: "accepted"},
		)
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		entry := replyQueuedInput(t, h, db, target, w)
		if _, err := db.CancelSessionInput(t.Context(), target.ID, entry.ID, h.manager.now()); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() { service.OnTurnSettled(t.Context(), target.ID, "watched") })
		wg.Go(func() { service.OnQueueEntryTerminal(t.Context(), &entry) })
		wg.Wait()
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.Outcome != "completed" || got.ReplyText != "accepted" {
			t.Fatalf("precedence = %+v, %v", got, err)
		}
	})
	t.Run("Should retain queued input across a target stop then drop it on cancel UT-044 UT-043", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		entry := replyQueuedInput(t, h, db, target, w)
		h.manager.SetReplyWatchService(service)
		if err := h.manager.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "armed" {
			t.Fatalf("stopped queue = %+v, %v", got, err)
		}
		canceled, err := db.CancelSessionInput(t.Context(), target.ID, entry.ID, h.manager.now())
		if err != nil {
			t.Fatal(err)
		}
		service.OnQueueEntryTerminal(t.Context(), &canceled)
		got, err = db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.Outcome != "dropped" ||
			got.ReplyText != "The target canceled this message before dispatch." {
			t.Fatalf("drop = %+v, %v", got, err)
		}
		requireReplyMarkers(t, h, target.ID, 0)
	})
	t.Run("Should wait for settle before resolving uncertain dispatch UT-043", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(),
			h.workspaceID,
			target.ID,
			"reply-key",
			h.manager.now(),
		); err != nil {
			t.Fatal(err)
		}
		if err := db.MarkSessionPromptAdmissionIndeterminate(
			t.Context(),
			h.workspaceID,
			target.ID,
			"reply-key",
			"uncertain",
			h.manager.now(),
		); err != nil {
			t.Fatal(err)
		}
		service.OnSendResult(t.Context(), w.ID, store.ErrSessionPromptDispatchIndeterminate)
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "armed" {
			t.Fatalf("premature = %+v, %v", got, err)
		}
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "next"})
		service.OnTurnSettled(t.Context(), target.ID, "next")
		got, err = db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.Outcome != "unknown" ||
			got.ReplyText != "The message may not have been delivered; check the target session." {
			t.Fatalf("unknown = %+v, %v", got, err)
		}
	})
	t.Run("Should deliver a turn recorded after the first uncertain dispatch lookup", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		if err := db.CommitSessionPromptDispatch(
			t.Context(), h.workspaceID, target.ID, "reply-key", h.manager.now(),
		); err != nil {
			t.Fatal(err)
		}
		recorder := target.recorderHandle()
		target.setRecorder(&promptDeliveryQueryRecorder{
			EventRecorder: recorder,
			afterQueryRead: func(context.Context) error {
				recordReplyEvent(t, h, target,
					acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
				recordReplyCompletion(t, h, target, "watched", "late recorded answer", acp.EventTypeDone)
				return nil
			},
		})
		defer target.setRecorder(recorder)

		if err := service.Reconcile(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "completed") || !strings.Contains(wake.Text, "late recorded answer") {
			t.Fatalf("reply = %q", wake.Text)
		}
	})
	t.Run("Should abandon a precommit failure without a wake UT-043", func(t *testing.T) {
		t.Parallel()
		_, db, service, _, _, w := replyWatchFixture(t)
		service.OnSendResult(t.Context(), w.ID, errors.New("admission failed"))
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "abandoned" || got.AbandonReason != "send_failed" || got.DeliveredInputID != "" {
			t.Fatalf("failed send = %+v, %v", got, err)
		}
	})
	t.Run(
		"Should record a definitive send failure after a failed watch read and preserve a fired answer",
		func(t *testing.T) {
			t.Parallel()
			h, db, _, sender, target, w := replyWatchFixture(t)
			service, err := NewReplyWatchService(replyRefreshFailureStore{db}, h.manager)
			if err != nil {
				t.Fatal(err)
			}
			fired := registerReplyTestWatch(t, h, db, sender, target, "fired")
			changed, err := db.FireReplyWatch(t.Context(), fired.ID, store.ReplyWatchFire{
				Outcome: store.ReplyOutcomeCompleted, Text: "already answered",
			})
			if err != nil || !changed {
				t.Fatalf("fire answer = %t, %v", changed, err)
			}
			sendErr := errors.New("admission failed")
			service.OnSendResult(t.Context(), w.ID, sendErr)
			service.OnSendResult(t.Context(), fired.ID, sendErr)
			abandoned := requireReplyWatchState(t, db, w.ID, store.ReplyWatchAbandoned)
			answer := requireReplyWatchState(t, db, fired.ID, store.ReplyWatchFired)
			if abandoned.AbandonReason != "send_failed" || answer.ReplyText != "already answered" {
				t.Fatalf("failed watch = %+v; fired watch = %+v", abandoned, answer)
			}
		},
	)
}

func TestReplyWatchRecovery(t *testing.T) {
	t.Run("Should retire a pending marker when the receiver clears the conversation", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixtureWithTitle(t, "Original title", nil)
		ctx := t.Context()
		recordRawReplyEvent(t, h, target, "watched", "answer", acp.EventTypeAgentMessage, `{"text":"reply"}`)
		marker := store.SessionReplySent{
			WatchID: w.ID, MessageID: w.MessageID, SenderSessionID: sender.ID, SenderTitle: "Private later title",
			TurnID: "watched", AnswerID: "answer", Outcome: store.ReplyOutcomeCompleted,
		}
		fired, err := db.FireReplyWatch(ctx, w.ID, store.ReplyWatchFire{
			Outcome: marker.Outcome, Text: "reply", TurnID: marker.TurnID, Marker: &marker,
		})
		if err != nil || !fired {
			t.Fatalf("fire = %v, %v", fired, err)
		}
		rows, err := db.ListPendingReplyMarkers(ctx, w.ID)
		if err != nil || len(rows) != 1 {
			t.Fatalf("pending markers = %+v, %v", rows, err)
		}
		if err := json.Unmarshal(
			[]byte(rows[0].Content),
			&marker,
		); err != nil ||
			marker.SenderTitle != "Original title" {
			t.Fatalf("pending marker = %+v, %v", marker, err)
		}
		if _, err := h.manager.ClearConversation(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
		service.(*replyWatchService).drainReplyMarkers(ctx, "")
		if rows, err := db.ListPendingReplyMarkers(ctx, w.ID); err != nil || len(rows) != 0 {
			t.Fatalf("markers left after clear = %+v, %v", rows, err)
		}
		requireReplyMarkers(t, h, target.ID, 0)
	})

	t.Run("Should publish a committed marker once after its writer result times out", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 3*defaultLifecycleTimeout)
		defer cancel()
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyCompletion(t, h, target, "watched", "answer", acp.EventTypeDone)
		stream, unsubscribe, err := h.manager.SubscribeSessionEvents(ctx, target.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer unsubscribe()
		target.mu.Lock()
		original := target.recorder
		target.recorder = replyCommitTimeoutRecorder{original}
		target.mu.Unlock()
		defer func() { target.mu.Lock(); target.recorder = original; target.mu.Unlock() }()
		if err := service.Reconcile(ctx, w.ID); err != nil {
			t.Fatal(err)
		}
		requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		requireReplyMarkers(t, h, target.ID, 1)
		pending, err := db.ListPendingReplyMarkers(ctx, w.ID)
		if err != nil || len(pending) != 1 {
			t.Fatalf("missing retry after timeout: %+v, %v", pending, err)
		}
		service.(*replyWatchService).sweep(ctx)
		if err := service.(*replyWatchService).appendReplyMarker(ctx, pending[0]); err != nil {
			t.Fatal(err)
		}
		if rows, err := db.ListPendingReplyMarkers(ctx, w.ID); err != nil || len(rows) != 0 {
			t.Fatalf("pending after retry: %+v, %v", rows, err)
		}
		requireReplyMarkers(t, h, target.ID, 1)
		if len(stream) != 1 {
			t.Fatalf("received %d broadcasts, want one", len(stream))
		}
		if event := <-stream; event.Type != store.SessionReplySentEvent || event.Sequence == 0 {
			t.Fatalf("broadcast = %+v", event)
		}
	})

	t.Run("Should deliver both wakes while the receiver ledger cannot accept markers", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixtureWithTitle(t, "Original title", nil)
		var fail atomic.Bool
		fail.Store(true)
		target.mu.Lock()
		original := target.recorder
		target.recorder = &terminalWriteFailingRecorder{
			EventRecorder: original,
			fail:          &fail,
			eventType:     store.SessionReplySentEvent,
			writeErr:      errors.New("ledger unavailable"),
		}
		target.mu.Unlock()
		defer func() { target.mu.Lock(); target.recorder = original; target.mu.Unlock() }()
		open := settleReplyTestInterim(t, h, service, target, w)
		interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		open.Store(false)
		recordReplyCompletion(t, h, target, "wake", "completed work", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "wake")
		final := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if final.ID == interim.ID || !strings.Contains(final.Text, "completed work") {
			t.Fatalf("missing final answer: %+v", final)
		}
		requireReplyMarkers(t, h, target.ID, 0)
		fail.Store(false)
		service.(*replyWatchService).sweep(t.Context())
		markers := requireReplyMarkers(t, h, target.ID, 2)
		if markers[0].TurnID != "watched" || !markers[0].Interim || markers[1].TurnID != "wake" || markers[1].Interim ||
			markers[0].SenderTitle != "Original title" || markers[1].SenderTitle != "Original title" {
			t.Fatalf("recovered markers = %+v", markers)
		}
		assertReplyTestWakeCounts(t, h, sender.ID, interim.MessageID, final.MessageID)
	})

	t.Run("Should replay a pending fire once across both ledger commit boundaries", func(t *testing.T) {
		t.Parallel()
		h, db, _, sender, target, w := replyWatchFixtureWithTitle(t, "Original title", nil)
		ctx := t.Context()
		if err := h.manager.Stop(ctx, sender.ID); err != nil {
			t.Fatal(err)
		}
		recordRawReplyEvent(t, h, target, "watched", "answer", acp.EventTypeAgentMessage, `{"text":"actual reply"}`)
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		marker := store.SessionReplySent{
			WatchID:           w.ID,
			MessageID:         w.MessageID,
			SenderSessionID:   sender.ID,
			SenderTitle:       "Original title",
			SenderWorkspaceID: w.WorkspaceID,
			TurnID:            "watched",
			AnswerID:          "answer",
			Outcome:           store.ReplyOutcomeCompleted,
		}
		changed, err := db.FireReplyWatch(
			ctx,
			w.ID,
			store.ReplyWatchFire{Outcome: marker.Outcome, TurnID: marker.TurnID, Text: "actual reply", Marker: &marker},
		)
		if err != nil || !changed {
			t.Fatalf("fire = %t, %v", changed, err)
		}
		pending, err := db.ListPendingReplyMarkers(ctx, w.ID)
		if err != nil || len(pending) != 1 {
			t.Fatalf("pending markers = %+v, %v", pending, err)
		}
		if err := h.manager.Stop(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
		var fail atomic.Bool
		fail.Store(true)
		opener := h.manager.openStore
		h.manager.openStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (EventRecorder, error) {
			recorder, err := opener(ctx, owner, path)
			if err != nil {
				return nil, err
			}
			return &terminalCloseFailingRecorder{
				EventRecorder: recorder, fail: &fail, closeErr: store.ErrClosed, eventType: store.SessionReplySentEvent,
			}, nil
		}
		stream, cancel, err := h.manager.SubscribeSessionEvents(ctx, target.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		recovered, err := NewReplyWatchService(db, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		if err := recovered.OnSenderGone(ctx, sender.ID); err != nil {
			t.Fatal(err)
		}
		if err := recovered.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		if watch := requireReplyWatchState(
			t,
			db,
			w.ID,
			store.ReplyWatchAbandoned,
		); watch.DeliveredInputID != "" ||
			fail.Load() {
			t.Fatalf("unexpected wake or missing close failure: %+v", watch)
		}
		select {
		case event := <-stream:
			if event.Type != store.SessionReplySentEvent || event.Sequence == 0 {
				t.Fatalf("broadcast = %+v", event)
			}
		default:
			t.Fatal("missing durable marker broadcast")
		}
		if err := recovered.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		if rows, err := db.ListPendingReplyMarkers(ctx, ""); err != nil || len(rows) != 0 {
			t.Fatalf("markers left after recovery: %+v, %v", rows, err)
		}
		// Replay the snapshot a concurrent worker read before the marker acknowledgement.
		if err := recovered.(*replyWatchService).appendReplyMarker(ctx, pending[0]); err != nil {
			t.Fatal(err)
		}
		if got := requireReplyMarkers(t, h, target.ID, 1)[0]; got != marker {
			t.Fatalf("marker = %+v", got)
		}
		select {
		case event := <-stream:
			t.Fatalf("duplicate broadcast = %+v", event)
		default:
		}
		page, err := h.manager.TranscriptPage(ctx, target.ID, transcript.PageQuery{})
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range page.Entries {
			if entry.Message.ID == "watched" &&
				slices.Equal(entry.Message.SentReplies, []store.SessionReplySent{marker}) {
				return
			}
		}
		t.Fatalf("missing reply in projection: %+v", page.Entries)
	})

	t.Run("Should recover an unbound reply behind a full page of newer inputs", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, _ := replyWatchFixture(t)
		w := registerReplyTestWatch(t, h, db, sender, target, "older")
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{
				Type:   acp.EventTypeUserMessage,
				TurnID: "original",
				Text:   "question",
			}.WithMessageID(
				w.MessageID,
			),
		)
		recordReplyCompletion(t, h, target, "original", "original answer", acp.EventTypeDone)
		newer := store.SessionEvent{
			TurnID: "newer", Type: acp.EventTypeUserMessage, AgentName: target.AgentName,
			Content: `{"type":"user_message","text":"newer"}`, Timestamp: h.manager.now(),
		}
		inputs := slices.Repeat([]store.SessionEvent{newer}, 200)
		if _, err := recordPersistedSessionEventBatch(t.Context(), target.recorderHandle(), inputs); err != nil {
			t.Fatal(err)
		}
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "original answer") {
			t.Fatalf("recovered wake = %q", wake.Text)
		}
	})
	t.Run("Should deliver a deferred reply on resume UT-045", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID),
		)
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "fired" {
			t.Fatalf("deferred = %+v, %v", got, err)
		}
		if _, err := h.manager.Resume(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err = db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "delivered" || got.DeliveredInputID == "" {
			t.Fatalf("delivery = %+v, %v", got, err)
		}
		entry, err := db.GetSessionInputQueueEntry(t.Context(), sender.ID, got.DeliveredInputID)
		if err != nil || entry.MessageID != "prompt-reply:"+w.ID || entry.Priority != 1 ||
			!strings.Contains(entry.Text, "(no reply text)") {
			t.Fatalf("wake = %+v, %v", entry, err)
		}
		var meta acp.PromptSyntheticMeta
		if entry.SyntheticPrompt == nil || json.Unmarshal(entry.SyntheticPrompt.Metadata, &meta) != nil ||
			meta.Summary != "" {
			t.Fatalf("empty reply summary = %+v; want an empty typed summary", entry.SyntheticPrompt)
		}
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should recover a missing target without blocking boot", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		replyQueuedInput(t, h, db, target, w)
		if err := h.manager.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Delete(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "fired" || got.Outcome != "unknown" {
			t.Fatalf("deleted target = %+v, %v", got, err)
		}
		if _, err := h.manager.Resume(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err = db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "delivered" {
			t.Fatalf("deleted target delivery = %+v, %v", got, err)
		}
		entry, err := db.GetSessionInputQueueEntry(t.Context(), sender.ID, got.DeliveredInputID)
		if err != nil || !strings.Contains(entry.Text, `Session "a deleted session"`) {
			t.Fatalf("deleted target wake = %+v, %v", entry, err)
		}
	})
	for _, action := range []string{"archive", "delete"} {
		t.Run("Should abandon watches when the sender is removed by "+action+" UT-046", func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, _, w := replyWatchFixture(t)
			h.manager.SetReplyWatchService(service)
			if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
				t.Fatal(err)
			}
			if action == "archive" {
				if _, err := h.manager.Archive(t.Context(), h.workspaceID, sender.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := h.manager.Delete(t.Context(), sender.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := service.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetReplyWatch(t.Context(), w.ID)
			if err != nil || got.State != "abandoned" || got.AbandonReason != "sender_gone" {
				t.Fatalf("removed sender = %+v, %v", got, err)
			}
		})
	}
	t.Run("Should scope the pending watch list UT-047", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		for _, scope := range []struct {
			workspace, sender string
			count             int
		}{{h.workspaceID, sender.ID, 1}, {"foreign", sender.ID, 0}, {h.workspaceID, target.ID, 0}, {"", sender.ID, 0}} {
			rows, err := service.ListForSender(t.Context(), scope.workspace, scope.sender)
			if err != nil || len(rows) != scope.count {
				t.Fatalf("list = %+v, %v", rows, err)
			}
		}
		if _, err := db.AbandonReplyWatch(t.Context(), w.ID, "send_failed"); err != nil {
			t.Fatal(err)
		}
		rows, err := service.ListForSender(t.Context(), h.workspaceID, sender.ID)
		if err != nil || len(rows) != 0 {
			t.Fatalf("terminal list = %+v, %v", rows, err)
		}
	})
}

// Invariant: a full sender queue defers the durable wake until a retry can hand it off once.
// Owner: session delivery; this suite owns the wake text, priority and metadata contract.
func TestReplyWatchQueueRetry(t *testing.T) {
	t.Run("Should retry a full queue with one truncated prioritized wake UT-041 UT-049", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.busyInput.QueueCap = 2
		release := make(chan struct{})
		var once sync.Once
		t.Cleanup(func() { once.Do(func() { close(release) }) })
		h.driver.cancelHook = func(*fakeProcess) error { once.Do(func() { close(release) }); return nil }
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if req.Message != "active" {
				return completedSyntheticPromptEvents(req.TurnID), nil
			}
			events := make(chan acp.AgentEvent, 1)
			go func() {
				<-release
				events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
				close(events)
			}()
			return events, nil
		}
		active, err := h.manager.Prompt(t.Context(), sender.ID, "active")
		if err != nil {
			t.Fatal(err)
		}
		// The wake shares its cap pool with agent messages only, so agent rows fill it here.
		for _, id := range []string{"free-slot", "peer"} {
			if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
				ID: id, SessionID: sender.ID, Text: id, QueueCap: 2,
				Origin: []byte(`{"kind":"session","session_id":"sess-peer","workspace_id":"ws","hop":1}`),
			}); err != nil {
				t.Fatal(err)
			}
		}
		text := strings.Repeat("界", 12001)
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID),
		)
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: text})
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		service.OnTurnSettled(t.Context(), target.ID, "watched")
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "fired" || got.DeliveredInputID != "" {
			t.Fatalf("full queue = %+v, %v", got, err)
		}
		if _, err := db.CancelSessionInput(t.Context(), sender.ID, "free-slot", h.manager.now()); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() { service.OnSenderTurnSettled(t.Context(), sender.ID) })
		wg.Go(func() {
			if err := service.Recover(t.Context()); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		got, err = db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "delivered" {
			t.Fatalf("retry = %+v, %v", got, err)
		}
		rows, err := db.ListPendingSessionInputs(t.Context(), sender.ID)
		// Agent messages dispatch before synthetic wakes.
		if err != nil || len(rows) != 2 || rows[0].ID != "peer" || rows[1].ID != got.DeliveredInputID {
			t.Fatalf("priority = %+v, %v", rows, err)
		}
		wake := rows[1]
		want := fmt.Sprintf(
			"Session %q (%s) replied to your message %s: completed.\n---\n%s\n[Reply truncated at 12000 characters. Read compozy__session_history with session_id=%s, type=agent_message, turn_id=watched for the full reply.]",
			target.Info().Name,
			target.ID,
			w.MessageID,
			strings.Repeat("界", 12000),
			target.ID,
		)
		if wake.Text != want || wake.MessageID != "prompt-reply:"+w.ID || wake.SyntheticPrompt == nil {
			t.Fatalf("wake contract = %+v", wake)
		}
		var meta acp.PromptSyntheticMeta
		if err := json.Unmarshal(wake.SyntheticPrompt.Metadata, &meta); err != nil {
			t.Fatal(err)
		}
		if meta.Kind != acp.PromptSyntheticKindSessionReply || !meta.ReplyTruncated || meta.Hop != 0 ||
			meta.WakeEventID != w.ID {
			t.Fatalf("metadata = %+v", meta)
		}
		once.Do(func() { close(release) })
		for range active {
			continue
		}
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestReplyWatchSteerEvidence(t *testing.T) {
	t.Run(
		"Should keep pending injection and fallback open until the consuming turn settles UT-043",
		func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, w := replyWatchFixture(t, store.SessionInputQueueModeSteer)
			if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
				t.Fatal(err)
			}
			_, entry, _, err := db.StageAdmittedSessionSteer(t.Context(), store.SessionPromptAdmissionRequest{
				ID:                 w.AdmissionID,
				WorkspaceID:        h.workspaceID,
				SessionID:          target.ID,
				MessageID:          w.MessageID,
				IdempotencyKey:     "reply-key",
				Operation:          store.SessionPromptOperationPrompt,
				FingerprintVersion: "test/v1",
				RequestFingerprint: "reply-fingerprint",
				Mode:               store.SessionInputQueueModeSteer,
				AuthoredText:       "question",
				TurnID:             "admitted-turn",
				EventID:            "input-event",
				Now:                h.manager.now(),
			}, store.SessionInputQueueInsert{
				ID: "steer", SessionID: target.ID, Text: "question", TargetTurnID: "original",
				Delivery: store.SessionInputDeliveryInterruptThenPrompt, QueueCap: 8, Now: h.manager.now(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, reserved, err := db.ReserveSessionSteer(
				t.Context(),
				target.ID,
				entry.ID,
				h.manager.now(),
			); err != nil ||
				!reserved {
				t.Fatalf("reserve = %v, %v", reserved, err)
			}
			if _, err := db.ResolveSessionSteer(
				t.Context(),
				target.ID,
				entry.ID,
				store.SteerDeliveryPendingInjection,
				h.manager.now(),
			); err != nil {
				t.Fatal(err)
			}
			recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "original"})
			service.OnTurnSettled(t.Context(), target.ID, "original")
			got, err := db.GetReplyWatch(t.Context(), w.ID)
			if err != nil || got.State != "armed" {
				t.Fatalf("pending = %+v, %v", got, err)
			}
			if _, changed, err := db.SettlePendingSessionSteer(
				t.Context(),
				target.ID,
				entry.ID,
				store.SteerDeliveryInterruptFallback,
				h.manager.now(),
			); err != nil ||
				!changed {
				t.Fatalf("fallback = %v, %v", changed, err)
			}
			service.OnSteerResolved(t.Context(), target.ID, w.MessageID)
			got, err = db.GetReplyWatch(t.Context(), w.ID)
			if err != nil || got.State != "armed" {
				t.Fatalf("fallback watch = %+v, %v", got, err)
			}
			recordReplyEvent(
				t,
				h,
				target,
				acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "fallback"}.WithMessageID(w.MessageID),
			)
			recordReplyEvent(
				t,
				h,
				target,
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "fallback", Text: "fallback answer"},
			)
			recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "fallback"})
			service.OnTurnSettled(t.Context(), target.ID, "fallback")
			got, err = db.GetReplyWatch(t.Context(), w.ID)
			if err != nil || got.State != "fired" || got.TurnID != "fallback" || got.ReplyText != "fallback answer" {
				t.Fatalf("fallback result = %+v, %v", got, err)
			}
		},
	)
}

func requireReplyMarkers(t *testing.T, h *harness, target string, count int) []store.SessionReplySent {
	t.Helper()
	rows, err := h.manager.Events(
		t.Context(),
		target,
		store.EventQuery{Type: store.SessionReplySentEvent, Limit: 20, Forward: true},
	)
	if err != nil || len(rows) != count {
		t.Fatalf("reply events = %+v, %v, want %d", rows, err, count)
	}
	markers := make([]store.SessionReplySent, len(rows))
	for i, row := range rows {
		if err := json.Unmarshal([]byte(row.Content), &markers[i]); err != nil {
			t.Fatal(err)
		}
	}
	return markers
}

func replyWatchFixture(
	t *testing.T, mode ...string,
) (*harness, *globaldb.GlobalDB, ReplyWatchService, *Session, *Session, store.ReplyWatch) {
	t.Helper()
	return replyWatchFixtureWith(t, nil, mode...)
}

func replyWatchFixtureWith(
	t *testing.T, opts []Option, mode ...string,
) (*harness, *globaldb.GlobalDB, ReplyWatchService, *Session, *Session, store.ReplyWatch) {
	t.Helper()
	return replyWatchFixtureWithTitle(t, "", opts, mode...)
}

func replyWatchFixtureWithTitle(
	t *testing.T, title string, opts []Option, mode ...string,
) (*harness, *globaldb.GlobalDB, ReplyWatchService, *Session, *Session, store.ReplyWatch) {
	t.Helper()
	h, db, service, sender, target := newReplyWatchHarness(t, opts...)
	now := h.manager.now()
	admissionMode := store.SessionInputQueueModeQueue
	if len(mode) > 0 {
		admissionMode = mode[0]
	}
	var senderOrigin *acp.PromptOriginMeta
	if title != "" {
		senderOrigin = &acp.PromptOriginMeta{
			Kind: acp.PromptOriginKindSession, SessionID: sender.ID, WorkspaceID: h.workspaceID,
			TitleAtSend: title, Hop: 1, NotifyOnComplete: true,
		}
	}
	origin, err := encodePromptOrigin(senderOrigin)
	if err != nil {
		t.Fatal(err)
	}
	admission := store.SessionPromptAdmissionRequest{
		Origin:             origin,
		ID:                 "reply-admission",
		WorkspaceID:        h.workspaceID,
		SessionID:          target.ID,
		MessageID:          "reply-message",
		IdempotencyKey:     "reply-key",
		Operation:          store.SessionPromptOperationPrompt,
		FingerprintVersion: "test/v1",
		RequestFingerprint: "reply-fingerprint",
		Mode:               admissionMode,
		AuthoredText:       "question",
		TurnID:             "admitted-turn",
		EventID:            "input-event",
		Now:                now,
	}
	if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), admission); err != nil {
		t.Fatal(err)
	}
	w, err := db.InsertReplyWatchTx(
		t.Context(),
		db.DB(),
		store.ReplyWatchRegistration{
			WorkspaceID:       h.workspaceID,
			SenderSessionID:   sender.ID,
			TargetWorkspaceID: h.workspaceID,
			TargetSessionID:   target.ID,
			MessageID:         admission.MessageID,
			AdmissionID:       admission.ID,
			Hop:               1,
			CreatedAt:         now,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return h, db, service, sender, target, w
}

func newReplyWatchHarness(
	t *testing.T, opts ...Option,
) (*harness, *globaldb.GlobalDB, ReplyWatchService, *Session, *Session) {
	t.Helper()
	db := openManagerInputQueueStore(t)
	h := newHarness(t, append([]Option{WithSessionInputQueueStore(db), WithSessionCatalog(db)}, opts...)...)
	registerManagerInputQueueWorkspace(t, db, h)
	cleanupTestManager(t, h.manager)
	sender, target := createSession(t, h), createSession(t, h)
	t.Cleanup(func() {
		for _, id := range []string{sender.ID, target.ID} {
			if _, live := h.manager.Get(id); live {
				if err := h.manager.Stop(context.Background(), id); err != nil {
					t.Error(err)
				}
			}
		}
	})
	service, err := NewReplyWatchService(db, h.manager)
	if err != nil {
		t.Fatal(err)
	}
	return h, db, service, sender, target
}

func recordReplyEvent(t *testing.T, h *harness, target *Session, event acp.AgentEvent) {
	t.Helper()
	event.SessionID, event.Timestamp = target.ID, h.manager.now()
	if event.Type == acp.EventTypeUserMessage && event.MessageIDValue() == "reply-message" {
		if _, err := h.manager.recordPromptInputWithAuthoredText(
			t.Context(),
			target,
			event,
			event.Text,
			"input-event",
			false,
		); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := h.manager.recordEvent(t.Context(), target, event); err != nil {
		t.Fatal(err)
	}
}

func replyQueuedInput(
	t *testing.T,
	h *harness,
	db *globaldb.GlobalDB,
	target *Session,
	w store.ReplyWatch,
) store.SessionInputQueueEntry {
	t.Helper()
	// Join the already reserved admission exactly as the queue admission owner does.
	req := store.SessionPromptAdmissionRequest{
		ID:                 w.AdmissionID,
		WorkspaceID:        h.workspaceID,
		SessionID:          target.ID,
		MessageID:          w.MessageID,
		IdempotencyKey:     "reply-key",
		Operation:          store.SessionPromptOperationPrompt,
		FingerprintVersion: "test/v1",
		RequestFingerprint: "reply-fingerprint",
		Mode:               store.SessionInputQueueModeQueue,
		AuthoredText:       "question",
		TurnID:             "admitted-turn",
		EventID:            "input-event",
		Now:                h.manager.now(),
	}
	admitted, entry, _, _, err := db.EnqueueAdmittedSessionInput(
		t.Context(),
		req,
		store.SessionInputQueueInsert{
			ID:        "target-queue",
			SessionID: target.ID,
			Text:      "question",
			QueueCap:  8,
			Now:       h.manager.now(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if admitted.ID != w.AdmissionID {
		t.Fatalf("admission = %+v", admitted)
	}
	return entry
}

// Invariant: real admission faults preserve the dispatch boundary and never invent a reply.
// Owner: session admission/service; canonical reply suite (IT-019).
func TestReplyWatchAdmissionFaults(t *testing.T) {
	for _, fault := range []string{"precommit", "before input", "after input"} {
		t.Run("Should reconcile a real fault "+fault, func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, _ := replyWatchFixture(t)
			h.manager.SetReplyWatchService(service)
			if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "precommit":
				_, err := db.DB().
					ExecContext(t.Context(), `CREATE TRIGGER reject_reply_dispatch BEFORE UPDATE OF state ON session_prompt_admissions WHEN NEW.message_id='fault-message' AND NEW.state='dispatch_committed' BEGIN SELECT RAISE(ABORT, 'dispatch commit fault'); END`)
				if err != nil {
					t.Fatal(err)
				}
			case "before input":
				h.manager.hooks = fullHookSet(
					&spyHookDispatcher{
						dispatchInputPreSubmitFn: func(_ context.Context, p hookspkg.InputPreSubmitPayload) (hookspkg.InputPreSubmitPayload, error) {
							if p.SessionID == target.ID {
								return p, errors.New("input hook fault")
							}
							return p, nil
						},
					},
				)
			case "after input":
				h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					return nil, errors.New("provider dispatch fault")
				}
			}
			opts := SendPromptOpts{
				Message:          "question",
				MessageID:        "fault-message",
				IdempotencyKey:   "fault-key",
				NotifyOnComplete: true,
				Origin: &acp.PromptOriginMeta{
					Kind:        "session",
					SessionID:   sender.ID,
					WorkspaceID: h.workspaceID,
					Hop:         3,
				},
			}
			_, err := h.manager.SendPrompt(t.Context(), target.ID, opts)
			if err == nil {
				t.Fatal("fault did not fail the send")
			}
			id := store.ReplyWatchID(target.ID, "fault-message")
			watch, getErr := db.GetReplyWatch(t.Context(), id)
			if getErr != nil {
				t.Fatal(getErr)
			}
			if fault == "precommit" {
				if errors.Is(err, store.ErrSessionPromptDispatchIndeterminate) || watch.State != "abandoned" ||
					watch.AbandonReason != "send_failed" {
					t.Fatalf("precommit = %+v, %v", watch, err)
				}
				if _, err := db.DB().ExecContext(t.Context(), "DROP TRIGGER reject_reply_dispatch"); err != nil {
					t.Fatal(err)
				}
				h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					return completedSyntheticPromptEvents(req.TurnID), nil
				}
				result, err := h.manager.SendPrompt(t.Context(), target.ID, opts)
				if err != nil || result.ReplyWatch == nil || result.ReplyWatch.ID != id ||
					result.ReplyWatch.State == "abandoned" {
					t.Fatalf("retry = %+v, %v", result, err)
				}
				collectEvents(t, result.Events)
				waitForCondition(
					t,
					"retry settles",
					func() bool { w, err := db.GetReplyWatch(t.Context(), id); return err == nil && w.State == "fired" },
				)
				replay, err := h.manager.SendPrompt(t.Context(), target.ID, opts)
				if err != nil || replay.ReplyWatch.State != "fired" {
					t.Fatalf("replay state = %+v, %v", replay, err)
				}
				if _, err := h.manager.Resume(t.Context(), sender.ID); err != nil {
					t.Fatal(err)
				}
				waitForCondition(
					t,
					"retry delivers once",
					func() bool { w, err := db.GetReplyWatch(t.Context(), id); return err == nil && w.State == "delivered" },
				)
				if err := service.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				waitForCondition(t, "one retry wake", func() bool {
					rows, err := h.manager.Events(
						t.Context(),
						sender.ID,
						store.EventQuery{Type: acp.EventTypeSyntheticReentry, Limit: 100},
					)
					return err == nil && len(rows) == 1
				})
				return
			}
			if !errors.Is(err, store.ErrSessionPromptDispatchIndeterminate) || watch.State != "armed" {
				t.Fatalf("postcommit = %+v, %v", watch, err)
			}
			rows, err := h.manager.Events(
				t.Context(),
				target.ID,
				store.EventQuery{Type: acp.EventTypeUserMessage, Limit: 100},
			)
			if err != nil {
				t.Fatal(err)
			}
			wantInputs := 0
			if fault == "after input" {
				wantInputs = 1
			}
			if len(rows) != wantInputs {
				t.Fatalf("inputs = %d, want %d", len(rows), wantInputs)
			}
			// The refused send leaves a durable trace even when its HTTP answer is lost (issue #815).
			markers, err := h.manager.Events(
				t.Context(),
				target.ID,
				store.EventQuery{Type: events.TranscriptMarkerCreated, Limit: 100},
			)
			if err != nil {
				t.Fatal(err)
			}
			// Only the provider call makes the delivery uncertain. An earlier fault proves that the agent has nothing.
			wantSummary := promptUnsentSummary
			if fault == "after input" {
				wantSummary = promptUnconfirmedSummary
			}
			dropped := 0
			for _, marker := range markers {
				if strings.Contains(marker.Content, transcript.MarkerPromptDropped) &&
					strings.Contains(marker.Content, "prompt_dispatch_indeterminate") &&
					strings.Contains(marker.Content, wantSummary) &&
					strings.Contains(marker.Content, "fault-message") {
					dropped++
				}
			}
			if dropped != 1 {
				t.Fatalf("prompt_dropped indeterminate markers = %d, want 1 in %#v", dropped, markers)
			}
			if err := h.manager.Stop(t.Context(), target.ID); err != nil {
				t.Fatal(err)
			}
			waitForCondition(t, "reply reconciled after stop finalization", func() bool {
				current, err := db.GetReplyWatch(t.Context(), id)
				return err == nil && current.State == store.ReplyWatchFired
			})
			watch, err = db.GetReplyWatch(t.Context(), id)
			want := "unknown"
			if fault == "after input" {
				want = "canceled"
			}
			if err != nil || watch.State != "fired" || watch.Outcome != want {
				t.Fatalf("settled = %+v, %v", watch, err)
			}
			if fault == "before input" {
				if _, err := h.manager.Resume(t.Context(), sender.ID); err != nil {
					t.Fatal(err)
				}
				waitForCondition(t, "unknown wake delivered", func() bool {
					rows, err := h.manager.Events(
						t.Context(),
						sender.ID,
						store.EventQuery{Type: acp.EventTypeSyntheticReentry, Limit: 100},
					)
					return err == nil && len(rows) == 1 &&
						strings.Contains(
							rows[0].Content,
							"The message may not have been delivered; check the target session.",
						)
				})
			}
		})
	}
}

// The store decorator gates the result write, leaving real admission and event transactions intact.
type replyAdmissionCompletionBarrier struct {
	store.SessionPromptAdmissionStore
	beforeComplete func(context.Context) error
}

func (b replyAdmissionCompletionBarrier) CompleteSessionPromptAdmission(
	ctx context.Context,
	workspace, target, key string,
	result store.SessionPromptAdmissionResult,
	now time.Time,
) (store.SessionPromptAdmission, error) {
	if err := b.beforeComplete(ctx); err != nil {
		return store.SessionPromptAdmission{}, err
	}
	return b.SessionPromptAdmissionStore.CompleteSessionPromptAdmission(ctx, workspace, target, key, result, now)
}

// Invariant: settlement before the result receipt binds still fires exactly once (IT-017).
func TestReplyWatchFastSettlement(t *testing.T) {
	t.Run("Should reconcile a completed turn before returning its admission receipt", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, _ := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		id := store.ReplyWatchID(target.ID, "fast-message")
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 2)
			events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "fast answer"}
			events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
			close(events)
			return events, nil
		}
		h.manager.promptAdmissionStore = replyAdmissionCompletionBarrier{
			SessionPromptAdmissionStore: db,
			beforeComplete: func(ctx context.Context) error {
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					return err
				}
				w, err := db.GetReplyWatch(ctx, id)
				if err != nil {
					return err
				}
				if w.State != "fired" || w.ReplyText != "fast answer" {
					return fmt.Errorf("pre-receipt watch = %+v", w)
				}
				return nil
			},
		}
		result, err := h.manager.SendPrompt(
			t.Context(),
			target.ID,
			SendPromptOpts{
				Message:          "fast",
				MessageID:        "fast-message",
				IdempotencyKey:   "fast-key",
				NotifyOnComplete: true,
				Origin: &acp.PromptOriginMeta{
					Kind:        "session",
					SessionID:   sender.ID,
					WorkspaceID: h.workspaceID,
					Hop:         1,
				},
			},
		)
		if err != nil || result.ReplyWatch == nil || result.ReplyWatch.ID != id {
			t.Fatal(result, err)
		}
		for range result.Events {
			continue
		}
		replay, err := h.manager.SendPrompt(
			t.Context(),
			target.ID,
			SendPromptOpts{
				Message:          "fast",
				MessageID:        "fast-message",
				IdempotencyKey:   "fast-key",
				NotifyOnComplete: true,
				Origin: &acp.PromptOriginMeta{
					Kind:        "session",
					SessionID:   sender.ID,
					WorkspaceID: h.workspaceID,
					Hop:         1,
				},
			},
		)
		if err != nil || !replay.Replayed || replay.ReplyWatch == nil || *replay.ReplyWatch != *result.ReplyWatch {
			t.Fatal(replay, err)
		}
		if len(managerPromptCalls(h)) != 1 {
			t.Fatal("replay started another prompt")
		}
	})
}

// Invariant: an unconsumed pending steer follows fallback, or drops when stop supersedes it, never the old turn (IT-018).
func TestReplyWatchSteerSupersession(t *testing.T) {
	for _, requeue := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should resolve pending guidance with requeue=%t", requeue), func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, _ := replyWatchFixture(t)
			h.manager.SetReplyWatchService(service)
			if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
				t.Fatal(err)
			}
			target.processHandle().caps.SteerCapability = compozyconfig.SteerCapabilityExtension
			completion := make(chan error, 2)
			release := make(chan struct{})
			var once sync.Once
			t.Cleanup(func() { close(completion); once.Do(func() { close(release) }) })
			h.manager.driver = &steeringTestDriver{
				fakeDriver: h.driver,
				completion: completion,
				steer: func(context.Context, *AgentProcess, string, string) (acp.SteerAttempt, error) {
					return acp.SteerAttemptPendingInjection, nil
				},
			}
			h.driver.cancelHook = func(*fakeProcess) error { once.Do(func() { close(release) }); return nil }
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				events := make(chan acp.AgentEvent, 2)
				go func() {
					defer close(events)
					if req.Message == "hold" {
						<-release
					}
					events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "new turn answer"}
					events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
				}()
				return events, nil
			}
			held, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{Message: "hold"})
			if err != nil {
				t.Fatal(err)
			}
			original := target.CurrentTurnID()
			result, err := h.manager.SendPrompt(
				t.Context(),
				target.ID,
				SendPromptOpts{
					Message:          "guidance",
					MessageID:        "pending-message",
					IdempotencyKey:   "pending-key",
					Mode:             BusyInputModeSteer,
					NotifyOnComplete: true,
					Origin: &acp.PromptOriginMeta{
						Kind:        "session",
						SessionID:   sender.ID,
						WorkspaceID: h.workspaceID,
						Hop:         2,
					},
				},
			)
			if err != nil || result.SteerDelivery != store.SteerDeliveryPendingInjection || result.ReplyWatch == nil {
				t.Fatal(result, err)
			}
			watch, err := db.GetReplyWatch(t.Context(), result.ReplyWatch.ID)
			if err != nil || watch.State != "armed" {
				t.Fatal(watch, err)
			}
			if requeue {
				completion <- errors.New("pending injection superseded by provider")
				// An agent steer degrades to a queued turn, so it dispatches once the held turn ends.
				once.Do(func() { close(release) })
			} else {
				if err := h.manager.Stop(t.Context(), target.ID); err != nil {
					t.Fatal(err)
				}
				completion <- errors.New("pending injection superseded by stop")
			}
			waitForCondition(t, "pending watch resolved", func() bool {
				w, e := db.GetReplyWatch(t.Context(), result.ReplyWatch.ID)
				return e == nil && w.State == "fired"
			})
			watch, err = db.GetReplyWatch(t.Context(), result.ReplyWatch.ID)
			if err != nil {
				t.Fatal(err)
			}
			if requeue {
				if watch.Outcome != "completed" || watch.TurnID == original || watch.ReplyText != "new turn answer" {
					t.Fatal(watch)
				}
			} else if watch.Outcome != "dropped" || watch.TurnID != "" {
				t.Fatal(watch)
			}
			once.Do(func() { close(release) })
			for range held.Events {
				continue
			}
		})
	}
}

// Invariant: consecutive queued messages from other sessions dispatch as one attributed turn; each entry is
// marked sent with that turn, keeps its own input event and origin, and its reply watch binds to that turn.
// Owner: session reply-watch suite (#760).
func TestReplyWatchBatchedDispatch(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver one wake for all messages from one sender in the same turn UT-006", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, first := replyWatchFixture(t)
		h.manager.restartInputsHeld.Store(sender.ID, true)
		second := registerReplyTestWatch(t, h, db, sender, target, "other")
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "batch"}.WithMessageID(first.MessageID))
		recordRawReplyEvent(t, h, target, "batch", "other-input", acp.EventTypeUserMessage,
			`{"type":"user_message","text":"other question","message_id":"other-message"}`)
		recordReplyCompletion(t, h, target, "batch", "shared answer", acp.EventTypeDone)
		var races sync.WaitGroup
		for range 2 {
			races.Go(func() { service.OnTurnSettled(t.Context(), target.ID, "batch") })
		}
		races.Wait()
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		wake := requireReplyWake(t, h, db, sender, first.ID, store.ReplyWatchDelivered)
		other := requireReplyWatchState(t, db, second.ID, store.ReplyWatchDelivered)
		meta := requireReplyWakeFacts(t, &wake, false, first.ID, second.ID)
		if !slices.Contains(meta.ReplyWatchIDs, meta.WakeEventID) {
			t.Fatalf("missing primary watch in %+v", meta)
		}
		if other.DeliveredInputID != wake.ID || strings.Count(wake.Text, "shared answer") != 1 {
			t.Fatalf("wakes = %+v, %+v", wake, other)
		}
		for _, id := range []string{first.ID, second.ID, first.MessageID, second.MessageID} {
			if !strings.Contains(wake.Text, id) {
				t.Fatalf("missing %q in %q", id, wake.Text)
			}
		}
	})
	t.Run("Should identify the only interim watch in a shared reply UT-006", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, first := replyWatchFixture(t)
		h.manager.restartInputsHeld.Store(sender.ID, true)
		openReplyTestMonitor(h, target)
		acceptReplyTestWatch(t, h, db, service, first, "reply-key")
		second := registerReplyTestWatch(t, h, db, sender, target, "other")
		acceptReplyTestWatch(t, h, db, service, second, "other-key")
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "batch"}.WithMessageID(first.MessageID))
		recordRawReplyEvent(t, h, target, "batch", "other-input", acp.EventTypeUserMessage,
			`{"type":"user_message","text":"other question","message_id":"other-message"}`)
		recordReplyCompletion(t, h, target, "batch", "shared answer", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "batch")
		wake := requireReplyWake(t, h, db, sender, second.ID, store.ReplyWatchArmed)
		done := requireReplyWatchState(t, db, first.ID, store.ReplyWatchDelivered)
		meta := requireReplyWakeFacts(t, &wake, true, first.ID, second.ID)
		if meta.WakeEventID != second.ID {
			t.Fatalf("follow-up watch = %q, want %q", meta.WakeEventID, second.ID)
		}
		if done.DeliveredInputID != wake.ID || strings.Count(wake.Text, "shared answer") != 1 ||
			!strings.Contains(
				wake.Text,
				first.ID+"): completed",
			) || !strings.Contains(wake.Text, second.ID+"): interim") {
			t.Fatalf("mixed outcomes = %+v, %+v", wake, done)
		}
	})
	// Invariant: a refused turn is no answer. Each message is answered by the later turn that sends it again.
	t.Run("Should settle each watch of a refused batch from the turn that sends its message again", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, first := replyWatchFixture(t)
		h.manager.restartInputsHeld.Store(sender.ID, true)
		second := registerReplyTestWatch(t, h, db, sender, target, "other")
		if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
			ID: "other-row", SessionID: target.ID, Text: "other question",
			Mode: store.SessionInputQueueModeQueue, QueueCap: 8, Now: h.manager.now(),
		}); err != nil {
			t.Fatal(err)
		}
		// Only an admission can set the message identity of a queued row.
		if _, err := db.DB().ExecContext(t.Context(),
			`UPDATE session_input_queue SET message_id = ? WHERE id = 'other-row'`, second.MessageID,
		); err != nil {
			t.Fatal(err)
		}
		sendQuotaTestRow(t, db, target.ID, "other-row", "refused")
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "refused"}.WithMessageID(first.MessageID))
		recordRawReplyEvent(t, h, target, "refused", "other-input", acp.EventTypeUserMessage,
			`{"type":"user_message","text":"other question","message_id":"other-message"}`)
		seedQuotaReplay(t, db, target.ID, "refused", "replay", 1, "other-row")
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeError, TurnID: "refused", Error: "rate limited"})
		settle := func(turn string) {
			t.Helper()
			service.OnTurnSettled(t.Context(), target.ID, turn)
			if err := service.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
		}

		settle("refused")
		requireReplyWatchState(t, db, first.ID, store.ReplyWatchArmed)
		requireReplyWatchState(t, db, second.ID, store.ReplyWatchArmed)

		sendQuotaTestRow(t, db, target.ID, "wait-refused", "replay")
		recordReplyCompletion(t, h, target, "replay", "first answer", acp.EventTypeDone)
		settle("replay")
		wake := requireReplyWake(t, h, db, sender, first.ID, store.ReplyWatchDelivered)
		if done := requireReplyWatchState(t, db, first.ID, store.ReplyWatchDelivered); done.TurnID != "replay" ||
			done.Outcome != store.ReplyOutcomeCompleted || !strings.Contains(wake.Text, "first answer") {
			t.Fatalf("first watch = %+v, wake = %q; want the answer of the replay", done, wake.Text)
		}
		requireReplyWatchState(t, db, second.ID, store.ReplyWatchArmed)

		sendQuotaTestRow(t, db, target.ID, "other-row-again", "follower")
		recordReplyCompletion(t, h, target, "follower", "other answer", acp.EventTypeDone)
		settle("follower")
		wake = requireReplyWake(t, h, db, sender, second.ID, store.ReplyWatchDelivered)
		if done := requireReplyWatchState(t, db, second.ID, store.ReplyWatchDelivered); done.TurnID != "follower" ||
			done.Outcome != store.ReplyOutcomeCompleted || !strings.Contains(wake.Text, "other answer") {
			t.Fatalf("second watch = %+v, wake = %q; want the answer of the restored message", done, wake.Text)
		}
	})
	t.Run("Should fail the watch when only a person can send the refused message again", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.restartInputsHeld.Store(sender.ID, true)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "refused"}.WithMessageID(w.MessageID))
		seedQuotaReplay(t, db, target.ID, "refused", "replay", quotaGateMaxRefusals)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeError, TurnID: "refused", Error: "rate limited"})
		service.OnTurnSettled(t.Context(), target.ID, "refused")
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		done := requireReplyWatchState(t, db, w.ID, store.ReplyWatchDelivered)
		if done.Outcome != store.ReplyOutcomeFailed || done.TurnID != "refused" {
			t.Fatalf("watch = %+v, want the failure of the refused turn", done)
		}
	})
	t.Run("Should fail the watch when automatic resume is off and no release permit is active", func(t *testing.T) {
		t.Parallel()
		pools := newMutableTestProviderPools()
		h, db, service, sender, target, w := replyWatchFixtureWith(t, []Option{WithProviderPools(pools)})
		h.manager.restartInputsHeld.Store(sender.ID, true)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "refused"}.WithMessageID(w.MessageID))
		seedQuotaReplay(t, db, target.ID, "refused", "replay", 1)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeError, TurnID: "refused", Error: "rate limited"})
		pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1", ResumeSessions: true})
		service.OnTurnSettled(t.Context(), target.ID, "refused")
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)

		// A session that is already released continues, also when the setting changes.
		h.manager.quotaGate.mu.Lock()
		if h.manager.quotaGate.permits == nil {
			h.manager.quotaGate.permits = make(map[string]*quotaGatePermit)
		}
		h.manager.quotaGate.permits[target.ID] = &quotaGatePermit{
			sessionID: target.ID, key: makeQuotaGateKey("r1", "claude", ""),
		}
		h.manager.quotaGate.mu.Unlock()
		pools.Set("claude", "", ProviderPoolState{Status: ProviderPoolWaiting, RouteID: "r1"})
		service.(*replyWatchService).sweep(t.Context())
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)

		h.manager.quotaGate.mu.Lock()
		delete(h.manager.quotaGate.permits, target.ID)
		h.manager.quotaGate.mu.Unlock()
		service.(*replyWatchService).sweep(t.Context())
		done := requireReplyWatchState(t, db, w.ID, store.ReplyWatchDelivered)
		if done.Outcome != store.ReplyOutcomeFailed || done.TurnID != "refused" {
			t.Fatalf("watch = %+v, want the failure of the refused turn", done)
		}
	})
	t.Run("Should answer three queued agent messages in one turn and fire every watch from it", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, _ := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		other := createSession(t, h)
		for _, id := range []string{sender.ID, other.ID} {
			if err := h.manager.Stop(t.Context(), id); err != nil {
				t.Fatal(err)
			}
		}
		release := make(chan struct{})
		var once sync.Once
		t.Cleanup(func() { once.Do(func() { close(release) }) })
		dispatched := make(chan acp.PromptRequest, 4)
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 2)
			go func() {
				defer close(events)
				if req.Message == "hold" {
					<-release
				} else {
					dispatched <- req
				}
				events <- acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: req.TurnID, Text: "batch answer"}
				events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
			}()
			return events, nil
		}
		held, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{Message: "hold"})
		if err != nil {
			t.Fatal(err)
		}
		senders := map[string]string{"batch-1": sender.ID, "batch-2": sender.ID, "batch-3": other.ID}
		watches := map[string]string{}
		entries := map[string]string{}
		for _, id := range []string{"batch-1", "batch-2", "batch-3"} {
			result, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{
				Message: "question " + id, MessageID: id, IdempotencyKey: id + "-key",
				Mode: BusyInputModeQueue, NotifyOnComplete: true,
				Origin: &acp.PromptOriginMeta{
					Kind: "session", SessionID: senders[id], WorkspaceID: h.workspaceID, Hop: 1,
				},
			})
			if err != nil || result.ReplyWatch == nil || result.QueueEntryID == "" {
				t.Fatalf("SendPrompt(%s) = %#v, %v", id, result, err)
			}
			watches[id], entries[id] = result.ReplyWatch.ID, result.QueueEntryID
		}
		once.Do(func() { close(release) })
		for range held.Events {
			continue
		}
		var req acp.PromptRequest
		select {
		case req = <-dispatched:
		case <-time.After(5 * time.Second):
			t.Fatal("batched turn did not dispatch")
		}
		for id, from := range senders {
			if !strings.Contains(req.Message, "question "+id) || !strings.Contains(req.Message, from) {
				t.Fatalf("batched prompt lacks attributed %s from %s:\n%s", id, from, req.Message)
			}
		}
		waitForCondition(t, "every batched watch fired", func() bool {
			for _, watchID := range watches {
				w, err := db.GetReplyWatch(t.Context(), watchID)
				if err != nil || w.Outcome == "" {
					return false
				}
			}
			pending, err := db.ListPendingReplyMarkers(t.Context(), "")
			return err == nil && len(pending) == 0
		})
		for _, marker := range requireReplyMarkers(t, h, target.ID, 3) {
			if marker.SenderSessionID != senders[marker.MessageID] || marker.WatchID != watches[marker.MessageID] {
				t.Fatalf("wrong recipient: %+v", marker)
			}
		}
		for id, watchID := range watches {
			w, err := db.GetReplyWatch(t.Context(), watchID)
			if err != nil || w.Outcome != store.ReplyOutcomeCompleted || w.TurnID != req.TurnID ||
				w.ReplyText != "batch answer" {
				t.Fatalf("%s watch = %+v, %v; want completed from turn %s", id, w, err, req.TurnID)
			}
			entry, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, entries[id])
			if err != nil || entry.Status != store.SessionInputQueueStatusSent || entry.TurnID != req.TurnID {
				t.Fatalf("%s entry = %q/%q, %v; want sent in %s", id, entry.Status, entry.TurnID, err, req.TurnID)
			}
		}
		select {
		case extra := <-dispatched:
			t.Fatalf("batched messages produced another turn: %#v", extra)
		default:
		}
		inputs := map[string]string{}
		stored, err := h.manager.Events(t.Context(), target.ID, store.EventQuery{
			TurnID: req.TurnID, Type: acp.EventTypeUserMessage, Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range stored {
			decoded, err := transcript.UnmarshalAgentEvent(event.Content)
			if err != nil || decoded.PromptOrigin() == nil {
				t.Fatalf("batched input event = %#v, %v; want an attributed message", decoded, err)
			}
			inputs[decoded.MessageIDValue()] = decoded.PromptOrigin().SessionID
		}
		if len(inputs) != 3 || inputs["batch-1"] != sender.ID || inputs["batch-2"] != sender.ID ||
			inputs["batch-3"] != other.ID {
			t.Fatalf("turn inputs = %v, want one attributed input per batched message", inputs)
		}
	})
	t.Run("Should answer a queued agent message and a reply wake together in one turn", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		release := make(chan struct{})
		var once sync.Once
		t.Cleanup(func() { once.Do(func() { close(release) }) })
		dispatched := make(chan acp.PromptRequest, 4)
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 1)
			go func() {
				defer close(events)
				if req.Message == "hold" {
					<-release
				} else {
					dispatched <- req
				}
				events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
			}()
			return events, nil
		}
		held, err := h.manager.SendPrompt(t.Context(), sender.ID, SendPromptOpts{Message: "hold"})
		if err != nil {
			t.Fatal(err)
		}
		message, err := h.manager.SendPrompt(t.Context(), sender.ID, SendPromptOpts{
			Message: "status from peer", MessageID: "peer-status", IdempotencyKey: "peer-status-key",
			Mode: BusyInputModeQueue,
			Origin: &acp.PromptOriginMeta{
				Kind: "session", SessionID: target.ID, WorkspaceID: h.workspaceID, Hop: 1,
			},
		})
		if err != nil || message.QueueEntryID == "" {
			t.Fatalf("queued agent message = %#v, %v", message, err)
		}
		if _, err := db.FireReplyWatch(
			t.Context(), w.ID, store.ReplyWatchFire{Outcome: store.ReplyOutcomeCompleted, Text: "per job"},
		); err != nil {
			t.Fatal(err)
		}
		if err := service.Deliver(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		pending, err := db.ListPendingSessionInputs(t.Context(), sender.ID)
		if err != nil || len(pending) != 2 {
			t.Fatalf("pending = %#v, %v; want the agent message and the reply wake", pending, err)
		}
		once.Do(func() { close(release) })
		for range held.Events {
			continue
		}
		var req acp.PromptRequest
		select {
		case req = <-dispatched:
		case <-time.After(5 * time.Second):
			t.Fatal("batched turn did not dispatch")
		}
		if !strings.Contains(req.Message, "status from peer") || !strings.Contains(req.Message, "per job") {
			t.Fatalf("batched prompt lacks the agent message or the reply wake:\n%s", req.Message)
		}
		for index := range pending {
			waitForCondition(t, "batched entry sent", func() bool {
				entry, err := db.GetSessionInputQueueEntry(t.Context(), sender.ID, pending[index].ID)
				return err == nil && entry.Status == store.SessionInputQueueStatusSent && entry.TurnID == req.TurnID
			})
		}
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchDelivered {
			t.Fatalf("watch = %+v, %v; want delivered by the batched turn", got, err)
		}
		select {
		case extra := <-dispatched:
			t.Fatalf("the reply wake produced another turn: %#v", extra)
		default:
		}
	})
	t.Run("Should bind a watch through the sent receipt when the input event is missing", func(t *testing.T) {
		t.Parallel()
		h, db, service, _, target, w := replyWatchFixture(t)
		entry := replyQueuedInput(t, h, db, target, w)
		if _, ok, err := db.ClaimNextSessionInput(t.Context(), target.ID, h.manager.now()); err != nil || !ok {
			t.Fatalf("claim = %v, %v", ok, err)
		}
		// The follower was delivered in the head's turn, but its own input event was never written.
		err := db.MarkSessionInputSentInTurn(t.Context(), target.ID, entry.ID, "batch-turn", h.manager.now())
		if err != nil {
			t.Fatal(err)
		}
		if err := service.Reconcile(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.TurnID != "batch-turn" {
			t.Fatalf("watch = %+v, %v; want it bound to the consuming turn batch-turn", got, err)
		}
	})
	t.Run("Should not treat a steer still pending injection as consumed", func(t *testing.T) {
		t.Parallel()
		h, db, _, _, target, w := replyWatchFixture(t)
		admission, _, err := db.ReplyWatchEvidence(t.Context(), w)
		if err != nil {
			t.Fatal(err)
		}
		pending := []store.SessionInputQueueEntry{{
			ID: "pending-steer", SessionID: target.ID, Status: store.SessionInputQueueStatusSent,
			Mode: store.SessionInputQueueModeSteer, SteerDelivery: store.SteerDeliveryPendingInjection,
			TurnID: "live-turn",
		}}
		turn, err := h.manager.replyMessageTurn(t.Context(), w, admission, pending, false)
		if err != nil || turn != "" {
			t.Fatalf("replyMessageTurn() = %q, %v; want no consuming turn while injection is pending", turn, err)
		}
	})
	for _, tc := range []struct {
		name            string
		releaseFailures int32
	}{
		{name: "Should dispatch a released follower on its own after the batched head fails to start"},
		{name: "Should dispatch a follower whose first release fails after the batched head", releaseFailures: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			queueStore := &queueTransientFailureStore{}
			h, db, _, sender, target, _ := replyWatchFixtureWith(t, []Option{func(manager *Manager) {
				queueStore.GlobalDB = manager.inputQueueStore.(*globaldb.GlobalDB)
				manager.inputQueueStore = queueStore
			}})
			if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
				t.Fatal(err)
			}
			release := make(chan struct{})
			var once sync.Once
			t.Cleanup(func() { once.Do(func() { close(release) }) })
			dispatched := make(chan acp.PromptRequest, 4)
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				if strings.Contains(req.Message, "question head") {
					return nil, errors.New("provider start fault")
				}
				events := make(chan acp.AgentEvent, 1)
				go func() {
					defer close(events)
					if req.Message == "hold" {
						<-release
					} else {
						dispatched <- req
					}
					events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
				}()
				return events, nil
			}
			held, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{Message: "hold"})
			if err != nil {
				t.Fatal(err)
			}
			entries := map[string]string{}
			for _, id := range []string{"head", "follower"} {
				result, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{
					Message: "question " + id, MessageID: id, IdempotencyKey: id + "-key", Mode: BusyInputModeQueue,
					Origin: &acp.PromptOriginMeta{
						Kind: "session", SessionID: sender.ID, WorkspaceID: h.workspaceID, Hop: 1,
					},
				})
				if err != nil || result.QueueEntryID == "" {
					t.Fatalf("SendPrompt(%s) = %#v, %v", id, result, err)
				}
				entries[id] = result.QueueEntryID
			}
			queueStore.releaseFailures.Store(tc.releaseFailures)
			once.Do(func() { close(release) })
			for range held.Events {
				continue
			}
			var req acp.PromptRequest
			select {
			case req = <-dispatched:
			case <-time.After(5 * time.Second):
				t.Fatal("released follower did not dispatch on its own")
			}
			if !strings.Contains(req.Message, "question follower") || strings.Contains(req.Message, "question head") {
				t.Fatalf("follower prompt = %q, want the follower alone", req.Message)
			}
			waitForCondition(t, "follower sent in its own turn", func() bool {
				entry, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, entries["follower"])
				return err == nil && entry.Status == store.SessionInputQueueStatusSent && entry.TurnID == req.TurnID
			})
			stored, err := h.manager.Events(t.Context(), target.ID, store.EventQuery{
				Type: acp.EventTypeUserMessage, Limit: 20,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range stored {
				decoded, err := transcript.UnmarshalAgentEvent(event.Content)
				if err != nil {
					t.Fatal(err)
				}
				if decoded.MessageIDValue() == "follower" && event.TurnID != req.TurnID {
					t.Fatalf("follower input event in turn %q, want only its own turn %q", event.TurnID, req.TurnID)
				}
			}
		})
	}
	t.Run("Should dispatch the head without a follower whose input hook fails", func(t *testing.T) {
		t.Parallel()
		h, db, _, sender, target, _ := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.hooks = fullHookSet(&spyHookDispatcher{
			dispatchInputPreSubmitFn: func(
				_ context.Context, p hookspkg.InputPreSubmitPayload,
			) (hookspkg.InputPreSubmitPayload, error) {
				if strings.Contains(p.Message, "question bad") {
					return p, errors.New("follower hook fault")
				}
				return p, nil
			},
		})
		release := make(chan struct{})
		var once sync.Once
		t.Cleanup(func() { once.Do(func() { close(release) }) })
		dispatched := make(chan acp.PromptRequest, 4)
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 1)
			go func() {
				defer close(events)
				if req.Message == "hold" {
					<-release
				} else {
					dispatched <- req
				}
				events <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
			}()
			return events, nil
		}
		held, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{Message: "hold"})
		if err != nil {
			t.Fatal(err)
		}
		entries := map[string]string{}
		for _, id := range []string{"head", "bad", "tail"} {
			result, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{
				Message: "question " + id, MessageID: id, IdempotencyKey: id + "-key", Mode: BusyInputModeQueue,
				Origin: &acp.PromptOriginMeta{
					Kind: "session", SessionID: sender.ID, WorkspaceID: h.workspaceID, Hop: 1,
				},
			})
			if err != nil || result.QueueEntryID == "" {
				t.Fatalf("SendPrompt(%s) = %#v, %v", id, result, err)
			}
			entries[id] = result.QueueEntryID
		}
		once.Do(func() { close(release) })
		for range held.Events {
			continue
		}
		var req acp.PromptRequest
		select {
		case req = <-dispatched:
		case <-time.After(5 * time.Second):
			t.Fatal("head turn did not dispatch")
		}
		if !strings.Contains(req.Message, "question head") || !strings.Contains(req.Message, "question tail") ||
			strings.Contains(req.Message, "question bad") {
			t.Fatalf("batched prompt = %q, want head and tail without the failing follower", req.Message)
		}
		waitForCondition(t, "the failing follower settled as its own head", func() bool {
			entry, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, entries["bad"])
			return err == nil && entry.Status == store.SessionInputQueueStatusFailed
		})
		for _, id := range []string{"head", "tail"} {
			entry, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, entries[id])
			if err != nil || entry.Status != store.SessionInputQueueStatusSent || entry.TurnID != req.TurnID {
				t.Fatalf("%s entry = %q/%q, %v; want sent in %s", id, entry.Status, entry.TurnID, err, req.TurnID)
			}
		}
	})
}

// Invariant: reconciliation reads only the admitted input and its consuming turn (M-2).
func TestReplyWatchScopedEvidence(t *testing.T) {
	t.Run("Should ignore undecodable events outside the consuming turn", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID),
		)
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		recorder := target.recorderHandle()
		if err := recorder.Record(
			t.Context(),
			store.SessionEvent{
				ID:        "broken-other",
				SessionID: target.ID,
				AgentName: target.Info().AgentName,
				TurnID:    "other",
				Type:      acp.EventTypeUserMessage,
				Content:   `{"type":"user_message","synthetic":"invalid"}`,
				Timestamp: h.manager.now(),
			},
		); err != nil {
			t.Fatal(err)
		}
		target.mu.Lock()
		target.recorder = replyScopedRecorder{EventRecorder: recorder}
		target.mu.Unlock()
		defer func() { target.mu.Lock(); target.recorder = recorder; target.mu.Unlock() }()
		if err := service.Reconcile(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.Outcome != store.ReplyOutcomeCompleted || got.FollowUpAfter != 0 {
			t.Fatalf("watch = %+v, %v", got, err)
		}
	})
}

type replyScopedRecorder struct{ EventRecorder }

func (r replyScopedRecorder) Query(ctx context.Context, q store.EventQuery) ([]store.SessionEvent, error) {
	postTurnWake := q.Type == acp.EventTypeSyntheticReentry && q.AfterSequence > 0 && q.TopLevelOnly && q.Limit > 0
	if q.ID != "input-event" && q.TurnID != "watched" && !postTurnWake {
		return nil, fmt.Errorf("out-of-turn query: %+v", q)
	}
	return r.EventRecorder.Query(ctx, q)
}

func (r replyScopedRecorder) AppendEventIfAbsent(
	ctx context.Context,
	e store.SessionEvent,
) (store.SessionEvent, bool, error) {
	return r.EventRecorder.(idempotentSessionEventAppender).AppendEventIfAbsent(ctx, e)
}

// Invariant: one broken watch cannot prevent recovery of a healthy row (M-3).
func TestReplyWatchRecoveryIsolation(t *testing.T) {
	t.Run("Should retry another receiver when the oldest marker consumes the deadline", func(t *testing.T) {
		t.Parallel()
		h, db, _, sender, blocked, first := replyWatchFixture(t)
		service, err := NewReplyWatchService(db, h.manager, WithReplyWatchMarkerTimeout(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		healthy := createSession(t, h)
		for _, target := range []*Session{blocked, healthy} {
			recordRawReplyEvent(t, h, target, "watched", "answer", acp.EventTypeAgentMessage, `{"text":"answer"}`)
		}
		second := registerReplyTestWatch(t, h, db, sender, healthy, "second")
		for _, w := range []store.ReplyWatch{first, second} {
			marker := store.SessionReplySent{
				WatchID: w.ID, MessageID: w.MessageID, SenderSessionID: sender.ID,
				TurnID: "watched", AnswerID: "answer", Outcome: store.ReplyOutcomeCompleted,
			}
			fired, err := db.FireReplyWatch(t.Context(), w.ID, store.ReplyWatchFire{
				Outcome: marker.Outcome, Text: "answer", TurnID: marker.TurnID, Marker: &marker,
			})
			if err != nil || !fired {
				t.Fatalf("fire %s = %t, %v", w.ID, fired, err)
			}
		}
		blocked.mu.Lock()
		original := blocked.recorder
		blocked.recorder = stalledReplyMarkerRecorder{original}
		blocked.mu.Unlock()
		defer func() { blocked.mu.Lock(); blocked.recorder = original; blocked.mu.Unlock() }()

		ctx, cancel := context.WithTimeout(t.Context(), 3*defaultLifecycleTimeout)
		defer cancel()
		replies := service.(*replyWatchService)
		replies.drainReplyMarkers(ctx, "")
		requireReplyMarkers(t, h, healthy.ID, 0)
		replies.drainReplyMarkers(ctx, "")
		requireReplyMarkers(t, h, healthy.ID, 1)
		requireReplyMarkers(t, h, blocked.ID, 0)
		rows, err := db.ListPendingReplyMarkers(t.Context(), "")
		if err != nil || len(rows) != 1 || rows[0].WatchID != first.ID {
			t.Fatalf("pending markers = %+v, %v", rows, err)
		}
	})

	t.Run("Should deliver with the original context after a marker timeout", func(t *testing.T) {
		t.Parallel()
		h, db, _, sender, target, w := replyWatchFixture(t)
		service, err := NewReplyWatchService(
			stalledReplyMarkerStore{db},
			h.manager,
			WithReplyWatchMarkerTimeout(time.Second),
		)
		if err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyCompletion(t, h, target, "watched", "answer", acp.EventTypeDone)
		ctx, cancel := context.WithTimeout(t.Context(), 3*defaultLifecycleTimeout)
		defer cancel()
		if err := service.Reconcile(ctx, w.ID); err != nil {
			t.Fatal(err)
		}
		requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		requireReplyMarkers(t, h, target.ID, 0)
		service.(*replyWatchService).sweep(ctx)
		requireReplyMarkers(t, h, target.ID, 1)
	})

	t.Run("Should identify a failed reply input lookup and preserve the missing session error", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		_, err := h.manager.persistedMessageTurn(t.Context(), "missing", "message")
		if !errors.Is(err, ErrSessionNotFound) || !strings.Contains(err.Error(), "find reply input turn") {
			t.Fatalf("reply input lookup error = %v", err)
		}
	})
	t.Run("Should continue recovery after one watch fails", func(t *testing.T) {
		t.Parallel()
		h, db, _, sender, target, w := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID),
		)
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		service, err := NewReplyWatchService(replyRecoveryStore{ReplyWatchStore: db}, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "fired" {
			t.Fatalf("healthy watch = %+v, %v", got, err)
		}
	})
}

type stalledReplyMarkerRecorder struct{ EventRecorder }

func (r stalledReplyMarkerRecorder) AppendEventIfAbsent(
	ctx context.Context, event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	if event.Type != store.SessionReplySentEvent {
		return r.EventRecorder.(idempotentSessionEventAppender).AppendEventIfAbsent(ctx, event)
	}
	<-ctx.Done()
	return store.SessionEvent{}, false, ctx.Err()
}

type replyCommitTimeoutRecorder struct{ EventRecorder }

func (r replyCommitTimeoutRecorder) AppendEventIfAbsent(
	ctx context.Context, event store.SessionEvent,
) (store.SessionEvent, bool, error) {
	persisted, inserted, err := r.EventRecorder.(idempotentSessionEventAppender).AppendEventIfAbsent(ctx, event)
	if err == nil && inserted && event.Type == store.SessionReplySentEvent {
		// Model enqueueSessionWrite selecting cancellation after the writer committed.
		<-ctx.Done()
		return store.SessionEvent{}, false, ctx.Err()
	}
	return persisted, inserted, err
}

type stalledReplyMarkerStore struct{ store.ReplyWatchStore }

func (s stalledReplyMarkerStore) ListPendingReplyMarkers(
	ctx context.Context,
	watch string,
) ([]store.PendingReplyMarker, error) {
	if watch == "" {
		return s.ReplyWatchStore.ListPendingReplyMarkers(ctx, watch)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

type replyRecoveryStore struct{ store.ReplyWatchStore }

func (s replyRecoveryStore) ListReplyWatches(
	ctx context.Context,
	f store.ReplyWatchFilter,
) ([]store.ReplyWatch, error) {
	rows, err := s.ReplyWatchStore.ListReplyWatches(ctx, f)
	return append(
		[]store.ReplyWatch{
			{ID: "broken", State: store.ReplyWatchArmed, CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
		},
		rows...), err
}

// Invariant: disappearance of the target settles unconsumed watches immediately (M-4).
func TestReplyWatchTargetGone(t *testing.T) {
	for _, archive := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should settle target disappearance with archive=%t", archive), func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, w := replyWatchFixture(t)
			h.manager.SetReplyWatchService(service)
			if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
				t.Fatal(err)
			}
			replyQueuedInput(t, h, db, target, w)
			if err := h.manager.Stop(t.Context(), target.ID); err != nil {
				t.Fatal(err)
			}
			if archive {
				if _, err := h.manager.Archive(t.Context(), h.workspaceID, target.ID); err != nil {
					t.Fatal(err)
				}
			} else if err := h.manager.Delete(t.Context(), target.ID); err != nil {
				t.Fatal(err)
			}
			got, err := db.GetReplyWatch(t.Context(), w.ID)
			if err != nil || got.State != "fired" || got.Outcome != "unknown" {
				t.Fatalf("target gone = %+v, %v", got, err)
			}
		})
	}
}

// Invariant: an earlier settle cannot resolve a later uncertain dispatch (m-2).
func TestReplyWatchDispatchAnchor(t *testing.T) {
	t.Run("Should wait for a settle after the dispatch commit", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "earlier"})
		committed := h.manager.now().Add(time.Hour)
		if err := db.CommitSessionPromptDispatch(
			t.Context(),
			h.workspaceID,
			target.ID,
			"reply-key",
			committed,
		); err != nil {
			t.Fatal(err)
		}
		if err := service.Reconcile(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "armed" {
			t.Fatalf("premature settle = %+v, %v", got, err)
		}
	})
}

// UT-043: a failed queue dispatch without an input receipt produces one dropped reply.
func TestReplyWatchDispatchFailed(t *testing.T) {
	t.Run("Should settle dispatch failed queue evidence as dropped", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		entry := replyQueuedInput(t, h, db, target, w)
		if _, claimed, err := db.ClaimNextSessionInput(
			t.Context(),
			target.ID,
			h.manager.now(),
		); err != nil ||
			!claimed {
			t.Fatal(claimed, err)
		}
		if err := db.MarkSessionInputFailed(
			t.Context(),
			target.ID,
			entry.ID,
			"dispatch_failed",
			h.manager.now(),
		); err != nil {
			t.Fatal(err)
		}
		failed, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, entry.ID)
		if err != nil {
			t.Fatal(err)
		}
		service.OnQueueEntryTerminal(t.Context(), &failed)
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.Outcome != "dropped" || got.State != "fired" {
			t.Fatalf("dispatch failed = %+v, %v", got, err)
		}
	})
}

// m-1: an activation refusal abandons its watch before cancellation emits a terminal edge.
func TestReplyWatchActivationFailure(t *testing.T) {
	t.Run("Should return the send error without also delivering a dropped wake", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		entry := replyQueuedInput(t, h, db, target, w)
		origin, err := encodePromptOrigin(
			&acp.PromptOriginMeta{
				Kind:             "session",
				SessionID:        sender.ID,
				WorkspaceID:      h.workspaceID,
				Hop:              1,
				NotifyOnComplete: true,
				ReplyWatchID:     w.ID,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		entry.Origin = origin
		refused := errors.New("activation refused")
		err = h.manager.cleanupInterruptingInputActivationFailure(t.Context(), &entry, refused)
		if !errors.Is(err, refused) {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.State != "abandoned" || got.AbandonReason != "send_failed" || got.DeliveredInputID != "" {
			t.Fatalf("activation failure = %+v, %v", got, err)
		}
		canceled, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, entry.ID)
		if err != nil || canceled.Status != store.SessionInputQueueStatusCanceled {
			t.Fatalf("queue = %+v, %v", canceled, err)
		}
	})
	t.Run("Should still cancel the entry when its origin cannot be decoded", func(t *testing.T) {
		t.Parallel()
		h, db, service, _, target, w := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		entry := replyQueuedInput(t, h, db, target, w)
		entry.Origin = []byte(`{"kind":`)
		refused := errors.New("activation refused")
		err := h.manager.cleanupInterruptingInputActivationFailure(t.Context(), &entry, refused)
		if !errors.Is(err, refused) {
			t.Fatalf("cleanup error = %v, want the activation cause kept", err)
		}
		canceled, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, entry.ID)
		if err != nil || canceled.Status != store.SessionInputQueueStatusCanceled {
			t.Fatalf("queue = %+v, %v; want the undeliverable entry canceled", canceled, err)
		}
	})
}

type replyRefreshFailureStore struct{ *globaldb.GlobalDB }

func (s replyRefreshFailureStore) GetReplyWatch(context.Context, string) (store.ReplyWatch, error) {
	return store.ReplyWatch{}, errors.New("reply watch read fault")
}

// Invariant: a delivered notified send returns its receipt even when the post-dispatch watch read fails.
// Owner: session reply-watch suite (review N-1).
func TestReplyWatchReceiptRefresh(t *testing.T) {
	t.Run("Should keep the admission receipt when the watch state read fails", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, _ := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		h.manager.inputQueueStore = replyRefreshFailureStore{db}
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return completedSyntheticPromptEvents(req.TurnID), nil
		}
		result, err := h.manager.SendPrompt(t.Context(), target.ID, SendPromptOpts{
			Message:          "question",
			MessageID:        "refresh-message",
			IdempotencyKey:   "refresh-key",
			NotifyOnComplete: true,
			Origin: &acp.PromptOriginMeta{
				Kind:        "session",
				SessionID:   sender.ID,
				WorkspaceID: h.workspaceID,
				Hop:         1,
			},
		})
		if err != nil {
			t.Fatalf("send = %v", err)
		}
		if result.ReplyWatch == nil || result.ReplyWatch.ID != store.ReplyWatchID(target.ID, "refresh-message") ||
			result.ReplyWatch.State != store.ReplyWatchArmed {
			t.Fatalf("receipt = %+v", result.ReplyWatch)
		}
		collectEvents(t, result.Events)
	})
}

// Invariant: an open reply watch is work for its sender only while the answer can still arrive.
// Owner: session reply-watch suite (orchestrator inactivity stop, 2026-10-10 report).
func TestReplyWatchAwaitingReplySignals(t *testing.T) {
	t.Run("Should count armed watches on live targets and fired watches until delivered", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, live := replyWatchFixture(t)
		now := h.manager.now()
		stopped := createSession(t, h)
		if err := h.manager.Stop(t.Context(), stopped.ID); err != nil {
			t.Fatal(err)
		}
		admission := store.SessionPromptAdmissionRequest{
			ID: "stopped-admission", WorkspaceID: h.workspaceID, SessionID: stopped.ID,
			MessageID: "stopped-message", IdempotencyKey: "stopped-key", Operation: store.SessionPromptOperationPrompt,
			FingerprintVersion: "test/v1", RequestFingerprint: "stopped-fingerprint",
			Mode: store.SessionInputQueueModeQueue, AuthoredText: "question", TurnID: "stopped-turn",
			EventID: "stopped-event", Now: now,
		}
		if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), admission); err != nil {
			t.Fatal(err)
		}
		gone, err := db.InsertReplyWatchTx(t.Context(), db.DB(), store.ReplyWatchRegistration{
			WorkspaceID: h.workspaceID, SenderSessionID: sender.ID, TargetWorkspaceID: h.workspaceID,
			TargetSessionID: stopped.ID, MessageID: admission.MessageID, AdmissionID: admission.ID,
			Hop: 1, CreatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		until := now.Add(time.Minute)
		refs := func() []string {
			signals, err := service.AwaitingReplySignals(t.Context(), sender.ID, until)
			if err != nil {
				t.Fatal(err)
			}
			out := make([]string, 0, len(signals))
			for _, signal := range signals {
				if signal.Kind != WorkSignalAwaitingReply || !signal.ValidUntil.Equal(until) || signal.Since.IsZero() {
					t.Fatalf("signal = %#v", signal)
				}
				out = append(out, signal.Ref)
			}
			return out
		}
		if got := refs(); !slices.Equal(got, []string{live.ID}) {
			t.Fatalf("armed refs = %v, want only the live target %s", got, live.ID)
		}
		if _, err := db.FireReplyWatch(
			t.Context(), gone.ID, store.ReplyWatchFire{Outcome: store.ReplyOutcomeUnknown, Text: "unknown"},
		); err != nil {
			t.Fatal(err)
		}
		if got := refs(); len(got) != 2 || !slices.Contains(got, gone.ID) {
			t.Fatalf("fired refs = %v, want the undelivered fired watch", got)
		}
		if other := mustAwaitingReplySignals(t, service, target.ID, until); len(other) != 0 {
			t.Fatalf("target signals = %#v, want none for a session that sent nothing", other)
		}
	})
	t.Run("Should keep an orchestrator out of the inactivity stop while its target works", func(t *testing.T) {
		t.Parallel()
		var nowMu sync.Mutex
		now := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
		clock := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now }
		cfg := testSupervisionConfig()
		cfg.QuietAfter, cfg.StopGrace = time.Second, time.Second
		h, _, service, sender, target, _ := replyWatchFixtureWith(
			t, []Option{WithNow(clock), WithSessionSupervision(cfg)},
		)
		h.manager.SetReplyWatchService(service)
		installAbsentWorkSources(h.manager)
		h.manager.SetWorkSignalSources(
			// The target is busy with the question; only the sender's wait is under test.
			WorkSignalSource{Kind: WorkSignalToolRunning, Source: SignalSourceFunc(
				func(_ context.Context, id string) ([]WorkSignal, error) {
					if id != target.ID {
						return nil, nil
					}
					at := clock()
					return []WorkSignal{
						{
							Kind:       WorkSignalToolRunning,
							Since:      at.Add(-time.Minute),
							ValidUntil: at.Add(time.Hour),
							Ref:        "tool",
						},
					}, nil
				},
			)},
			WorkSignalSource{Kind: WorkSignalAwaitingReply, Source: SignalSourceFunc(
				func(ctx context.Context, id string) ([]WorkSignal, error) {
					return service.AwaitingReplySignals(ctx, id, clock().Add(time.Minute))
				},
			)},
		)
		for range 5 {
			if err := h.manager.Supervise(t.Context(), clock()); err != nil {
				t.Fatal(err)
			}
			nowMu.Lock()
			now = now.Add(time.Minute)
			nowMu.Unlock()
		}
		if info := sender.Info(); info.State != StateActive || info.Supervision.QuietWarning != nil {
			t.Fatalf("waiting orchestrator = %#v, want active without a quiet warning", info)
		}
		if target.Info().State != StateActive {
			t.Fatal("busy target was stopped")
		}
	})
}

func mustAwaitingReplySignals(t *testing.T, service ReplyWatchService, id string, until time.Time) []WorkSignal {
	t.Helper()
	signals, err := service.AwaitingReplySignals(t.Context(), id, until)
	if err != nil {
		t.Fatal(err)
	}
	return signals
}

// Invariant: a reply wakes an eligible sender and delivers once; other stops defer until resume.
// Owner: session reply-watch suite (orchestrator inactivity stop, 2026-10-10 report).
func TestReplyWatchWakesStoppedSender(t *testing.T) {
	t.Run("Should classify which stops a reply may resume", func(t *testing.T) {
		t.Parallel()
		archived := time.Now()
		for _, tc := range []struct {
			name string
			info *Info
			want bool
		}{
			{"inactivity", &Info{State: StateStopped, StopReason: store.StopTimeout}, true},
			{"shutdown", &Info{State: StateStopped, StopReason: store.StopShutdown}, true},
			{"crash", &Info{State: StateStopped, StopReason: store.StopAgentCrashed}, true},
			{"operator", &Info{State: StateStopped, StopReason: store.StopUserCanceled}, false},
			{"completed", &Info{State: StateStopped, StopReason: store.StopCompleted}, false},
			{"archived", &Info{State: StateStopped, StopReason: store.StopTimeout, ArchivedAt: &archived}, false},
			{"active", &Info{State: StateActive}, false},
		} {
			t.Run("Should classify "+tc.name, func(t *testing.T) {
				t.Parallel()
				if got := replySenderWakeable(tc.info); got != tc.want {
					t.Fatalf("%s = %t, want %t", tc.name, got, tc.want)
				}
			})
		}
	})
	t.Run("Should leave a sender whose provider runtime died stopped instead of retrying resume", func(t *testing.T) {
		t.Parallel()
		logs := newCaptureLogHandler()
		h, db, service, sender, _, w := replyWatchFixtureWith(t, []Option{WithLogger(slog.New(logs))})
		h.manager.SetReplyWatchService(service)
		if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		meta := readMeta(t, sender.MetaPath())
		crashed := store.StopAgentCrashed
		meta.StopReason = &crashed
		meta.Failure = &store.SessionFailure{Kind: store.FailureProcess, Summary: "provider exited"}
		if err := store.WriteSessionMeta(sender.MetaPath(), &meta); err != nil {
			t.Fatal(err)
		}
		if h.manager.replySenderResumable(t.Context(), sender.ID) {
			t.Fatal("a dead-runtime sender was reported resumable")
		}
		if _, err := db.FireReplyWatch(
			t.Context(), w.ID, store.ReplyWatchFire{Outcome: store.ReplyOutcomeCompleted, Text: "per job"},
		); err != nil {
			t.Fatal(err)
		}
		if err := service.Deliver(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		requireQuietReplyWatchSweeps(t, service, logs, w.ID)
		if err := service.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, live := h.manager.Get(sender.ID); live {
			t.Fatal("dead-runtime sender was resumed")
		}
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchFired {
			t.Fatalf("watch = %+v, %v; want fired until the operator recovers the sender", got, err)
		}
	})
	t.Run("Should not resume a sender once the service is closed for shutdown", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, _, w := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		if err := h.manager.RequestStopWithCause(t.Context(), sender.ID, CauseShutdown, ""); err != nil {
			t.Fatal(err)
		}
		if outcome, err := h.manager.AwaitStopped(t.Context(), sender.ID); err != nil || !outcome.Verified {
			t.Fatalf("sender stop = %#v, %v", outcome, err)
		}
		if err := h.manager.QuiesceReplyWatches(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.FireReplyWatch(
			t.Context(), w.ID, store.ReplyWatchFire{Outcome: store.ReplyOutcomeCompleted, Text: "per job"},
		); err != nil {
			t.Fatal(err)
		}
		if err := service.Deliver(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		if _, live := h.manager.Get(sender.ID); live {
			t.Fatal("a reply resumed a sender during shutdown")
		}
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchFired {
			t.Fatalf("watch = %+v, %v; want fired for the next boot", got, err)
		}
	})
	for _, cause := range []StopCause{CauseInactivity, CauseShutdown, CauseUserRequested, CauseCompleted} {
		t.Run(fmt.Sprintf("Should handle a sender stopped by %s", cause), func(t *testing.T) {
			t.Parallel()
			var nowMu sync.Mutex
			now := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
			clock := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now }
			cfg := testSupervisionConfig()
			cfg.QuietAfter, cfg.StopGrace = time.Second, time.Second
			logs := newCaptureLogHandler()
			h, db, service, sender, target, w := replyWatchFixtureWith(
				t, []Option{WithNow(clock), WithSessionSupervision(cfg), WithLogger(slog.New(logs))},
			)
			h.manager.SetReplyWatchService(service)
			h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				return completedSyntheticPromptEvents(req.TurnID), nil
			}
			if cause == CauseInactivity {
				// The target gives no evidence (absent sources), as when it stopped with the message queued:
				// the real supervisor stops the sender whose in-flight turn went quiet.
				installAbsentWorkSources(h.manager)
				markTurnInFlight(sender)
				for range 3 {
					if err := h.manager.Supervise(t.Context(), clock()); err != nil {
						t.Fatal(err)
					}
					nowMu.Lock()
					now = now.Add(time.Minute)
					nowMu.Unlock()
				}
				if err := h.manager.Stop(t.Context(), target.ID); err != nil {
					t.Fatal(err)
				}
			} else if err := h.manager.RequestStopWithCause(t.Context(), sender.ID, cause, ""); err != nil {
				t.Fatal(err)
			}
			if outcome, err := h.manager.AwaitStopped(t.Context(), sender.ID); err != nil || !outcome.Verified {
				t.Fatalf("sender stop = %#v, %v", outcome, err)
			}
			// The process watcher can notify reply watches after the stop receipt is ready.
			if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchArmed {
				t.Fatalf("watch before the reply = %+v, %v; want armed", got, err)
			}
			if _, err := db.FireReplyWatch(
				t.Context(), w.ID, store.ReplyWatchFire{Outcome: store.ReplyOutcomeCompleted, Text: "per job"},
			); err != nil {
				t.Fatal(err)
			}
			if !h.manager.replySenderResumable(t.Context(), sender.ID) {
				t.Fatal("a cleanly stopped sender was reported not resumable")
			}
			if cause == CauseUserRequested || cause == CauseCompleted {
				requireQuietReplyWatchSweeps(t, service, logs, w.ID)
				if _, live := h.manager.Get(sender.ID); live {
					t.Fatal("a sender waiting for resume was resumed by a reply")
				}
				if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchFired {
					t.Fatalf("watch = %+v, %v; want fired until the operator resumes", got, err)
				}
				if _, err := h.manager.Resume(t.Context(), sender.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				service.(*replyWatchService).sweep(t.Context())
			}
			waitForCondition(t, "reply resumes and delivers once", func() bool {
				got, err := db.GetReplyWatch(t.Context(), w.ID)
				_, live := h.manager.Get(sender.ID)
				return err == nil && got.State == store.ReplyWatchDelivered && live
			})
			if err := service.Deliver(t.Context(), w.ID); err != nil {
				t.Fatal(err)
			}
			waitForCondition(t, "one reply wake", func() bool {
				rows, err := h.manager.Events(
					t.Context(), sender.ID, store.EventQuery{Type: acp.EventTypeSyntheticReentry, Limit: 100},
				)
				return err == nil && len(rows) == 1
			})
		})
	}
}

func requireQuietReplyWatchSweeps(t *testing.T, service ReplyWatchService, logs *captureLogHandler, watchID string) {
	t.Helper()
	before := len(logs.Records())
	for range 2 {
		service.(*replyWatchService).sweep(t.Context())
	}
	for _, record := range logs.Records()[before:] {
		if record.Message == "reply_watch.delivery_deferred" && record.Attrs["id"] == watchID {
			t.Fatalf("periodic delivery deferral for a sender waiting for resume: %+v", record)
		}
	}
}

// Invariant: an armed watch past session.messaging.reply_watch_ttl (default 24h) fires once with the expired
// outcome and stops counting as awaited work; a younger watch, or any watch under an explicit 0, is untouched. Owner: session reply-watch suite (#760).
func TestReplyWatchTTLExpiry(t *testing.T) {
	t.Parallel()
	t.Run("Should expire a stale armed watch and wake the sender once", func(t *testing.T) {
		t.Parallel()
		var nowMu sync.Mutex
		now := time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC)
		clock := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now }
		cfg := compozyconfig.SessionMessagingConfig{ReplyWatchTTL: time.Hour}
		h, db, service, sender, _, w := replyWatchFixtureWith(
			t, []Option{WithNow(clock), WithSessionMessagingConfig(cfg)},
		)
		h.manager.SetReplyWatchService(service)
		replies := service.(*replyWatchService)
		replies.expireStale(t.Context())
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchArmed {
			t.Fatalf("young watch = %+v, %v; want armed", got, err)
		}
		nowMu.Lock()
		now = now.Add(2 * time.Hour)
		nowMu.Unlock()
		if signals := mustAwaitingReplySignals(t, service, sender.ID, clock().Add(time.Minute)); len(signals) != 0 {
			t.Fatalf("expired watch signals = %#v, want none", signals)
		}
		replies.expireStale(t.Context())
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.Outcome != store.ReplyOutcomeExpired || got.State != store.ReplyWatchDelivered ||
			!strings.Contains(got.ReplyText, "1h0m0s") {
			t.Fatalf("expired watch = %+v, %v; want a delivered expired outcome", got, err)
		}
		entry, err := db.GetSessionInputQueueEntry(t.Context(), sender.ID, got.DeliveredInputID)
		var meta acp.PromptSyntheticMeta
		if err != nil || entry.SyntheticPrompt == nil ||
			json.Unmarshal(entry.SyntheticPrompt.Metadata, &meta) != nil || meta.Reason != store.ReplyOutcomeExpired {
			t.Fatalf("expiry wake = %+v, %v; want a session_reply wake with reason expired", entry, err)
		}
		replies.expireStale(t.Context())
		if again, err := db.GetReplyWatch(
			t.Context(),
			w.ID,
		); err != nil ||
			again.DeliveredInputID != got.DeliveredInputID {
			t.Fatalf("second sweep = %+v, %v; want the single delivered wake", again, err)
		}
	})
	t.Run("Should expire an overdue watch whose target was deleted", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		cfg := compozyconfig.DefaultSessionMessagingConfig()
		cfg.ReplyWatchTTL = time.Minute
		h, db, service, sender, target, w := replyWatchFixtureWith(
			t, []Option{WithNow(clock), WithSessionMessagingConfig(cfg)},
		)
		if err := h.manager.Delete(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		advance(time.Minute)
		service.OnTargetGone(t.Context(), target.ID)
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "reply watch expired") {
			t.Fatalf("reply = %q", wake.Text)
		}
		if got := requireReplyWatchState(
			t,
			db,
			w.ID,
			store.ReplyWatchDelivered,
		); got.Outcome != store.ReplyOutcomeExpired {
			t.Fatalf("watch = %+v", got)
		}
	})
	t.Run("Should apply the documented messaging defaults without an explicit config", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		if cfg := h.manager.messagingConfig(); cfg != compozyconfig.DefaultSessionMessagingConfig() {
			t.Fatalf("messagingConfig() = %+v, want the documented defaults", cfg)
		}
	})
	t.Run("Should expire an armed watch after the default TTL", func(t *testing.T) {
		t.Parallel()
		var nowMu sync.Mutex
		now := time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC)
		clock := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now }
		h, db, service, sender, _, w := replyWatchFixtureWith(
			t,
			[]Option{WithNow(clock), WithSessionMessagingConfig(compozyconfig.DefaultSessionMessagingConfig())},
		)
		h.manager.SetReplyWatchService(service)
		advance := func(d time.Duration) { nowMu.Lock(); now = now.Add(d); nowMu.Unlock() }
		advance(23 * time.Hour)
		service.(*replyWatchService).expireStale(t.Context())
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchArmed {
			t.Fatalf("watch after 23h = %+v, %v; want armed under the 24h default", got, err)
		}
		advance(2 * time.Hour)
		service.(*replyWatchService).expireStale(t.Context())
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.Outcome != store.ReplyOutcomeExpired {
			t.Fatalf("watch after 25h = %+v, %v; want expired under the 24h default", got, err)
		}
		if signals := mustAwaitingReplySignals(t, service, sender.ID, clock()); len(signals) != 0 {
			t.Fatalf("expired default-config watch still keeps its sender awake: %+v", signals)
		}
	})
	t.Run("Should never expire an armed watch when the TTL is explicitly zero", func(t *testing.T) {
		t.Parallel()
		var nowMu sync.Mutex
		now := time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC)
		clock := func() time.Time { nowMu.Lock(); defer nowMu.Unlock(); return now }
		cfg := compozyconfig.DefaultSessionMessagingConfig()
		cfg.ReplyWatchTTL = 0
		h, db, service, sender, _, w := replyWatchFixtureWith(
			t, []Option{WithNow(clock), WithSessionMessagingConfig(cfg)},
		)
		h.manager.SetReplyWatchService(service)
		nowMu.Lock()
		now = now.Add(60 * 24 * time.Hour)
		nowMu.Unlock()
		service.(*replyWatchService).expireStale(t.Context())
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchArmed {
			t.Fatalf("watch after 60 days = %+v, %v; want armed", got, err)
		}
		if signals := mustAwaitingReplySignals(t, service, sender.ID, clock()); len(signals) == 0 {
			t.Fatal("never-expire watch stopped keeping its sender awake")
		}
	})
}

// Invariant: an explicit in_reply_to answer from the watched target never releases the watch, so an early
// "ack, starting" cannot cancel the sender's completion wake; the watch still fires from the turn that
// consumed the message. Owner: session reply-watch suite (#760).
func TestReplyWatchExplicitReplyKeepsCompletionWake(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the watch armed after an early in_reply_to and fire on completion", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		ack, err := h.manager.SendPrompt(t.Context(), sender.ID, SendPromptOpts{
			Message: "ack, starting", MessageID: "early-ack", IdempotencyKey: "early-ack-key",
			Origin: &acp.PromptOriginMeta{
				Kind: acp.PromptOriginKindSession, SessionID: target.ID, WorkspaceID: h.workspaceID, Hop: 1,
				InReplyTo: w.MessageID,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if ack.Events != nil {
			for range ack.Events {
				continue
			}
		}
		if got, err := db.GetReplyWatch(t.Context(), w.ID); err != nil || got.State != store.ReplyWatchArmed {
			t.Fatalf("watch after early ack = %+v, %v; want armed", got, err)
		}
		recordReplyEvent(
			t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID),
		)
		recordReplyEvent(t, h, target, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: "final result",
		})
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		if err := service.Reconcile(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetReplyWatch(t.Context(), w.ID)
		if err != nil || got.Outcome != store.ReplyOutcomeCompleted || got.ReplyText != "final result" ||
			got.State == store.ReplyWatchAbandoned {
			t.Fatalf("watch after completion = %+v, %v; want the completion wake", got, err)
		}
	})
}

// Invariant: a settled target wakes its idle sender through the periodic pass even when no hook runs.
func TestReplyWatchPeriodicSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, outcome, answer string
		corruptTerminal       bool
	}{
		{
			name:    "Should deliver a readable reply around a reload and an undecodable event",
			outcome: store.ReplyOutcomeCompleted, answer: "completed after reload",
		},
		{
			name:    "Should deliver unknown after a grace interval when the terminal receipt is unreadable",
			outcome: store.ReplyOutcomeUnknown, answer: replyResultUnreadable, corruptTerminal: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock, advance := replyTestClock()
			h, db, service, sender, target, w := replyWatchFixtureWith(t, []Option{WithNow(clock)})
			recordReplyEvent(t, h, target,
				acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
			recordRawReplyEvent(t, h, target, "watched", "mcp-reload", EventTypeMCPReloaded,
				`{"outcome":"applied","added":[],"removed":[],"reason":"","runtime":"Codex"}`)
			recordRawReplyEvent(t, h, target, "watched", "unreadable-event", acp.EventTypeThought,
				`{"schema":"compozy.session.event.v1","type":"agent_thought","usage":false}`)
			if tc.corruptTerminal {
				recordRawReplyEvent(t, h, target, "watched", "unreadable-done", acp.EventTypeDone,
					`{"schema":"compozy.session.event.v1","type":"done","runtime":"Codex"}`)
			} else {
				recordReplyEvent(t, h, target,
					acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: tc.answer})
				recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
			}
			replies := service.(*replyWatchService)
			replies.sweep(t.Context())
			if tc.corruptTerminal {
				requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
				advance(replyWatchSweepInterval)
				replies.sweep(t.Context())
			}
			wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
			if tc.corruptTerminal {
				requireReplyMarkers(t, h, target.ID, 0)
			}
			if !strings.Contains(wake.Text, tc.answer) || !strings.Contains(wake.Text, tc.outcome) {
				t.Fatalf("wake = %q", wake.Text)
			}
		})
	}
	for _, corrupt := range []bool{false, true} {
		name := "Should recover every chunk across several pages before the event window"
		if corrupt {
			name = "Should report an unreadable reply when a prefix page contains a corrupt answer chunk"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			clock, advance := replyTestClock()
			h, db, service, sender, target, w := replyWatchFixtureWith(t, []Option{WithNow(clock)})
			recordReplyEvent(t, h, target,
				acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
			recordReplyEvent(t, h, target,
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: "prefix:"})
			chunk := store.SessionEvent{
				TurnID: "watched", Type: acp.EventTypeAgentMessage, AgentName: target.AgentName,
				Content: `{"type":"agent_message","text":"x"}`, Timestamp: h.manager.now(),
			}
			// The middle prefix page is outside both the initial tail and the first forward page.
			chunks := slices.Repeat([]store.SessionEvent{chunk}, 4095+450)
			if corrupt {
				chunks[250].Content = `{"schema":"compozy.session.event.v1","type":"agent_message","usage":false}`
			}
			if _, err := recordPersistedSessionEventBatch(t.Context(), target.recorderHandle(), chunks); err != nil {
				t.Fatal(err)
			}
			recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
			replies := service.(*replyWatchService)
			replies.sweep(t.Context())
			if corrupt {
				requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
				advance(replyWatchSweepInterval)
				replies.sweep(t.Context())
				wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
				if !strings.Contains(wake.Text, replyResultUnreadable) ||
					!strings.Contains(wake.Text, store.ReplyOutcomeUnknown) {
					t.Fatalf("unexpected reply after unreadable chunk: %d bytes", len(wake.Text))
				}
				return
			}
			wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
			if !strings.Contains(wake.Text, "prefix:"+strings.Repeat("x", len(chunks))) {
				t.Fatalf("incomplete recovered reply of %d bytes", len(wake.Text))
			}
		})
	}
	t.Run("Should recover the whole interrupted answer without a turn terminal", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: "begin:"})
		chunk := store.SessionEvent{
			TurnID: "watched", Type: acp.EventTypeAgentMessage, AgentName: target.AgentName,
			Content: `{"type":"agent_message","text":"x"}`, Timestamp: h.manager.now(),
		}
		chunks := slices.Repeat([]store.SessionEvent{chunk}, 4096)
		if _, err := recordPersistedSessionEventBatch(t.Context(), target.recorderHandle(), chunks); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, store.ReplyOutcomeCanceled) ||
			!strings.Contains(wake.Text, "begin:"+strings.Repeat("x", len(chunks))) {
			t.Fatalf("interrupted reply incomplete or not canceled, got %d bytes", len(wake.Text))
		}
	})
	t.Run("Should find an answer outside the bounded turn window", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyEvent(t, h, target, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, TurnID: "watched", Text: "answer before the event window",
		})
		filler := store.SessionEvent{
			TurnID: "watched", Type: acp.EventTypeSystem, AgentName: target.AgentName,
			Content: `{"type":"system"}`, Timestamp: h.manager.now(),
		}
		following := slices.Repeat([]store.SessionEvent{filler}, 4096)
		if _, err := recordPersistedSessionEventBatch(t.Context(), target.recorderHandle(), following); err != nil {
			t.Fatal(err)
		}
		recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "watched"})
		service.(*replyWatchService).sweep(t.Context())
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "completed") || !strings.Contains(wake.Text, "answer before the event window") {
			t.Fatalf("reply = %q", wake.Text)
		}
	})
}

// Invariant: a watch remains visible and sends exactly one follow-up for the last settled turn.
func TestReplyWatchFollowUp(t *testing.T) {
	t.Run("Should read only metadata to identify the terminal after an interim reply", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target := createSession(t, h)
		if err := target.recorderHandle().Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		stub := &queryRecorderStub{
			events: []store.SessionEvent{{ID: "end", Type: EventTypeSessionStopped, Sequence: 7}},
		}
		target.setRecorder(stub)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
		service := &replyWatchService{manager: h.manager}
		w := store.ReplyWatch{TargetSessionID: target.ID, TurnID: "initial", FollowUpAfter: 6}
		terminal, err := service.latestReplyTerminal(t.Context(), w)
		if err != nil || terminal.ID != "end" || terminal.Sequence != 7 || len(stub.queryCalls) != 0 ||
			len(stub.metadataCalls) != 1 || stub.metadataCalls[0].SequenceFloor != w.FollowUpAfter {
			t.Fatalf(
				"terminal = %+v, queries = %v, metadata = %v, error = %v",
				terminal,
				stub.queryCalls,
				stub.metadataCalls,
				err,
			)
		}
		w.FollowUpAfter = 7
		if got, err := service.latestReplyTerminal(t.Context(), w); err != nil || got.ID != "" {
			t.Fatalf("terminal at the boundary = %+v, error = %v", got, err)
		}
	})
	t.Run("Should exclude a later direct message from a monitor reply", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w, open := replyFollowUpFixture(t)
		interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		if strings.Contains(interim.Text, ": completed.") {
			t.Fatalf("early completion: %q", interim.Text)
		}
		open.Store(false)
		recordReplyCompletion(t, h, target, "wake", "monitor answer", acp.EventTypeDone)
		recordReplyEvent(
			t,
			h,
			target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "other", Text: "another task"}.
				WithPromptOrigin(
					&acp.PromptOriginMeta{
						Kind:        "session",
						SessionID:   "another-sender",
						WorkspaceID: h.workspaceID,
						Hop:         1,
					},
				),
		)
		recordReplyCompletion(t, h, target, "other", "unrelated answer", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "other")
		final := requireReplyWatchState(t, db, w.ID, store.ReplyWatchDelivered)
		if final.TurnID != "wake" || final.ReplyText != "monitor answer" {
			t.Fatalf("wrong continuation: %+v", final)
		}
	})
	t.Run(
		"Should retain the watch across intermediate turns and deliver after restart without a settle hook UT-005",
		func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, w, open := replyFollowUpFixture(t)
			interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
			if meta := requireReplyWakeFacts(t, &interim, true); meta.WakeEventID != w.ID {
				t.Fatalf("interim watch = %q, want %q", meta.WakeEventID, w.ID)
			}
			if !strings.Contains(interim.Text, "interim reply") || !strings.Contains(interim.Text, "monitors") ||
				!strings.Contains(
					interim.Text,
					"still checking",
				) || !strings.Contains(interim.Text, "follow-up reply will arrive") {
				t.Fatalf("interim reply = %q", interim.Text)
			}
			rows, err := service.ListForSender(t.Context(), h.workspaceID, sender.ID)
			if err != nil || len(rows) != 1 || rows[0].ID != w.ID {
				t.Fatalf("status watches = %+v, %v", rows, err)
			}
			if signals := mustAwaitingReplySignals(
				t,
				service,
				sender.ID,
				h.manager.now().Add(time.Minute),
			); len(
				signals,
			) != 1 {
				t.Fatalf("awaiting follow-up signals = %+v", signals)
			}
			if header := h.manager.replyContinuationHeader(
				t.Context(),
				target.ID,
			); !strings.Contains(
				header,
				w.MessageID,
			) {
				t.Fatalf("continuation header = %q", header)
			}
			recordReplyCompletion(t, h, target, "intermediate", "checking another source", acp.EventTypeDone)
			service.OnTurnSettled(t.Context(), target.ID, "intermediate")
			if got := requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed); got.DeliveredInputID != interim.ID {
				t.Fatalf("intermediate turn changed the delivery: %+v", got)
			}
			recovered, err := NewReplyWatchService(db, h.manager)
			if err != nil {
				t.Fatal(err)
			}
			if err := recovered.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)

			open.Store(false)
			recordReplyCompletion(t, h, target, "continued", "checks passed", acp.EventTypeDone)
			recovered, err = NewReplyWatchService(db, h.manager)
			if err != nil {
				t.Fatal(err)
			}
			if err := recovered.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			final := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
			if meta := requireReplyWakeFacts(t, &final, false); meta.WakeEventID != w.ID {
				t.Fatalf("final watch = %q, want %q", meta.WakeEventID, w.ID)
			}
			if final.ID == interim.ID || final.MessageID != interim.MessageID+":follow-up" ||
				!strings.Contains(final.Text, "checks passed") || strings.Contains(final.Text, "interim reply") {
				t.Fatalf("follow-up = %+v", final)
			}
			recovered.OnTurnSettled(t.Context(), target.ID, "continued")
			if err := recovered.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := requireReplyWatchState(t, db, w.ID, store.ReplyWatchDelivered); got.DeliveredInputID != final.ID {
				t.Fatalf("follow-up redelivered: %+v", got)
			}
			if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
				t.Fatal(err)
			}
			assertReplyTestWakeCounts(t, h, sender.ID, interim.MessageID, final.MessageID)
			markers := requireReplyMarkers(t, h, target.ID, 2)
			if !markers[0].Interim || markers[1].Interim || markers[0].TurnID != "watched" ||
				markers[1].TurnID != "continued" || markers[0].WatchID != w.ID || markers[1].WatchID != w.ID {
				t.Fatalf("reply markers after recovery = %+v", markers)
			}
			if header := h.manager.replyContinuationHeader(t.Context(), target.ID); header != "" {
				t.Fatalf("settled watch still adds provider instructions: %q", header)
			}
		},
	)
	for _, terminal := range []struct{ name, outcome, event string }{
		{"Should deliver a canceled follow-up when the target stops", store.ReplyOutcomeCanceled, ""},
		{"Should deliver the last assistant message from a failed continuation", store.ReplyOutcomeFailed, acp.EventTypeError},
	} {
		t.Run(terminal.name, func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, w, open := replyFollowUpFixture(t)
			interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
			if terminal.event == "" {
				if err := h.manager.Stop(t.Context(), target.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				open.Store(false)
				recordReplyCompletion(t, h, target, "failed-continuation", "partial result", terminal.event)
				service.OnTurnSettled(t.Context(), target.ID, "failed-continuation")
			}
			final := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
			if final.ID == interim.ID || !strings.Contains(final.Text, terminal.outcome) ||
				(terminal.event != "" && !strings.Contains(final.Text, "partial result")) {
				t.Fatalf("terminal follow-up = %+v", final)
			}
		})
	}
	t.Run("Should keep the reply interim when a child registers a monitor after supervision", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		child, err := h.manager.Create(t.Context(), &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindProvenance, ParentSessionID: target.ID, NotifyCreator: true,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		monitor := openReplyTestMonitor(h, child)
		monitor.Store(false)
		noWork := SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) { return nil, nil })
		h.manager.SetWorkSignalSources(
			WorkSignalSource{Kind: WorkSignalAwaitingReply, Source: noWork},
			WorkSignalSource{Kind: WorkSignalScheduledWait, Source: noWork},
			WorkSignalSource{Kind: WorkSignalActiveChild, Source: SignalSourceFunc(
				func(_ context.Context, id string) ([]WorkSignal, error) {
					if id != target.ID {
						return nil, nil
					}
					now := h.manager.now()
					return []WorkSignal{{
						Kind: WorkSignalActiveChild, Ref: child.ID, Since: now, ValidUntil: now.Add(time.Hour),
					}}, nil
				},
			)},
		)
		if err := h.manager.Supervise(t.Context(), h.manager.now()); err != nil {
			t.Fatal(err)
		}
		monitor.Store(true)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyCompletion(t, h, target, "watched", "initial answer", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "watched")
		interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		if !strings.Contains(interim.Text, "subagents or child sessions") {
			t.Fatalf("interim reply = %q", interim.Text)
		}

		monitor.Store(false)
		recordReplyCompletion(t, h, target, "continued", "child work completed", acp.EventTypeDone)
		unreadable := SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
			return nil, errors.New("child reply work unavailable")
		})
		for _, source := range []SignalSource{nil, unreadable} {
			h.manager.SetWorkSignalSources(WorkSignalSource{Kind: WorkSignalAwaitingReply, Source: source})
			service.OnTurnSettled(t.Context(), target.ID, "continued")
			requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		}
		// Only a person can run a message kept at the quota attempt limit and the message behind it, so neither
		// holds the reply.
		now := h.manager.now()
		if _, _, err := db.EnqueueQuotaWaitInput(t.Context(), store.SessionInputQueueInsert{
			ID: "kept-at-limit", SessionID: child.ID, MessageID: store.QuotaWaitMessageID("refused"),
			TurnID: "not-started", Text: "kept message", Mode: store.SessionInputQueueModeQueue,
			QuotaWait: &store.SessionInputQuotaWait{
				Mode: store.SessionInputQuotaWaitModeReplay, SourceTurnID: "refused", Provider: "claude",
				WaitStartedAt: now, RefusedAt: now, Attempt: quotaGateMaxRefusals,
			},
			Now: now,
		}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
			ID: "behind-kept", SessionID: child.ID, Mode: store.SessionInputQueueModeQueue,
			Text: "message behind the kept message", QueueCap: 1, Now: now.Add(time.Millisecond),
		}); err != nil {
			t.Fatal(err)
		}
		h.manager.SetWorkSignalSources(WorkSignalSource{Kind: WorkSignalAwaitingReply, Source: noWork})
		service.OnTurnSettled(t.Context(), target.ID, "continued")
		final := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if final.MessageID != interim.MessageID+":follow-up" || !strings.Contains(final.Text, "child work completed") {
			t.Fatalf("follow-up = %+v", final)
		}
	})
	t.Run("Should drop the old follow-up when the same sender sends a newer watched message", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, older, open := replyFollowUpFixture(t)
		requireReplyWake(t, h, db, sender, older.ID, store.ReplyWatchArmed)
		newer := registerReplyTestWatch(t, h, db, sender, target, "newer")
		requireReplyWatchState(t, db, older.ID, store.ReplyWatchArmed)
		acceptReplyTestWatch(t, h, db, service, newer, "newer-key")
		got := requireReplyWatchState(t, db, older.ID, store.ReplyWatchAbandoned)
		if got.AbandonReason != "superseded" {
			t.Fatalf("abandon reason = %q", got.AbandonReason)
		}
		open.Store(false)
		recordRawReplyEvent(t, h, target, "watched", "newer-input", acp.EventTypeUserMessage,
			`{"type":"user_message","text":"newer request"}`)
		recordReplyCompletion(t, h, target, "watched", "newer answer", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "watched")
		wake := requireReplyWake(t, h, db, sender, newer.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "newer answer") {
			t.Fatalf("newer reply = %q", wake.Text)
		}
		requireReplyWatchState(t, db, older.ID, store.ReplyWatchAbandoned)
	})
	t.Run("Should keep the old follow-up when a newer send fails", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, older, open := replyFollowUpFixture(t)
		newer := registerReplyTestWatch(t, h, db, sender, target, "failed-newer")
		service.OnSendResult(t.Context(), newer.ID, errors.New("dispatch failed"))
		failed := requireReplyWatchState(t, db, newer.ID, store.ReplyWatchAbandoned)
		if failed.AbandonReason != "send_failed" {
			t.Fatalf("newer watch = %+v", failed)
		}
		requireReplyWatchState(t, db, older.ID, store.ReplyWatchArmed)
		open.Store(false)
		recordReplyCompletion(t, h, target, "continuation", "older follow-up", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "continuation")
		wake := requireReplyWake(t, h, db, sender, older.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "older follow-up") {
			t.Fatalf("follow-up = %q", wake.Text)
		}
	})
	t.Run("Should expire pending follow-ups at the original watch deadline", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		cfg := compozyconfig.DefaultSessionMessagingConfig()
		cfg.ReplyWatchTTL = time.Minute
		h, db, service, sender, target, w := replyWatchFixtureWith(
			t,
			[]Option{WithNow(clock), WithSessionMessagingConfig(cfg)},
		)
		advance(15 * time.Second)
		settleReplyTestInterim(t, h, service, target, w)
		requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		advance(44 * time.Second)
		service.(*replyWatchService).sweep(t.Context())
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		advance(time.Second)
		service.(*replyWatchService).sweep(t.Context())
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "No follow-up arrived") ||
			!strings.Contains(wake.Text, store.ReplyOutcomeExpired) {
			t.Fatalf("expired follow-up = %q", wake.Text)
		}
	})
	t.Run("Should deliver the interim answer when continuation work cannot be inspected", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		h, db, service, sender, target, w := replyWatchFixtureWith(t, []Option{WithNow(clock)})
		var unavailable atomic.Bool
		unavailable.Store(true)
		h.manager.SetWorkSignalSources(WorkSignalSource{
			Kind: WorkSignalActiveMonitor,
			Source: SignalSourceFunc(func(_ context.Context, id string) ([]WorkSignal, error) {
				if id == target.ID && unavailable.Load() {
					return nil, errors.New("monitor source unavailable")
				}
				return nil, nil
			}),
		})
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyCompletion(t, h, target, "watched", "readable answer", acp.EventTypeDone)
		if err := service.Reconcile(t.Context(), w.ID); err != nil {
			t.Fatal(err)
		}
		interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		if !strings.Contains(interim.Text, "readable answer") ||
			!strings.Contains(interim.Text, "The remaining work could not be inspected.") {
			t.Fatalf("interim reply = %q", interim.Text)
		}

		replies := service.(*replyWatchService)
		replies.sweep(t.Context())
		if got := requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed); got.DeliveredInputID != interim.ID {
			t.Fatalf("unavailable source changed the delivery: %+v", got)
		}
		unavailable.Store(false)
		replies.sweep(t.Context())
		advance(replyWatchSweepInterval)
		replies.sweep(t.Context())
		final := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if final.MessageID != interim.MessageID+":follow-up" ||
			!strings.Contains(final.Text, "The interim reply stands.") {
			t.Fatalf("follow-up = %q", final.Text)
		}
	})
	t.Run("Should resolve mutual reply waits without treating provider work as continuation work", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		h.manager.SetWorkSignalSources(WorkSignalSource{
			Kind: WorkSignalToolRunning, Source: SignalSourceFunc(func(context.Context, string) ([]WorkSignal, error) {
				now := h.manager.now()
				return []WorkSignal{{Kind: WorkSignalToolRunning, Since: now, ValidUntil: now.Add(time.Hour)}}, nil
			}),
		})
		registerReplyTestWatch(t, h, db, target, sender, "reciprocal")
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyCompletion(t, h, target, "watched", "settled", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "watched")
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if strings.Contains(wake.Text, "interim") {
			t.Fatalf("mutual wait did not resolve: %q", wake.Text)
		}
	})
}

func assertReplyTestWakeCounts(t *testing.T, h *harness, sender, interim, final string) {
	t.Helper()
	events, err := h.manager.Events(t.Context(), sender, store.EventQuery{Type: acp.EventTypeSyntheticReentry})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, stored := range events {
		event, err := transcript.UnmarshalAgentEvent(stored.Content)
		if err != nil {
			t.Fatal(err)
		}
		counts[event.MessageIDValue()]++
	}
	if counts[interim] != 1 || counts[final] != 1 {
		t.Fatalf("sender wake counts = %v; want one interim and one follow-up", counts)
	}
}

func replyFollowUpFixture(t *testing.T, opts ...Option) (
	*harness, *globaldb.GlobalDB, ReplyWatchService, *Session, *Session, store.ReplyWatch, *atomic.Bool,
) {
	t.Helper()
	h, db, service, sender, target, w := replyWatchFixtureWith(t, opts)
	open := settleReplyTestInterim(t, h, service, target, w)
	return h, db, service, sender, target, w, open
}

func settleReplyTestInterim(
	t *testing.T,
	h *harness,
	service ReplyWatchService,
	target *Session,
	w store.ReplyWatch,
) *atomic.Bool {
	t.Helper()
	open := openReplyTestMonitor(h, target)
	h.manager.SetReplyWatchService(service)
	recordReplyEvent(t, h, target,
		acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
	recordReplyCompletion(t, h, target, "watched", "still checking", acp.EventTypeDone)
	service.OnTurnSettled(t.Context(), target.ID, "watched")
	return open
}

// Invariant: only admitted synthetic wakes keep the consuming reply open for a continuation.
func TestReplyWatchAdmittedWake(t *testing.T) {
	for _, tc := range []struct {
		name, stage string
	}{
		{"Should keep the reply interim when a monitor wake is queued", "queued"},
		{"Should keep the reply interim when a monitor wake is dispatching", "dispatching"},
		{"Should keep the reply interim when a monitor wake is already running", "running"},
		{"Should deliver a final reply with only ordinary operator input queued", "operator"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, w := replyWatchFixture(t)
			recordReplyEvent(t, h, target,
				acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
			recordReplyCompletion(t, h, target, "watched", "initial answer", acp.EventTypeDone)
			clearInput := prepareAdmittedReplyTestInput(t, h, db, target, tc.stage)
			defer clearInput()
			service.OnTurnSettled(t.Context(), target.ID, "watched")
			wantState := store.ReplyWatchArmed
			if tc.stage == "operator" {
				wantState = store.ReplyWatchDelivered
			}
			wake := requireReplyWake(t, h, db, sender, w.ID, wantState)
			if !strings.Contains(wake.Text, "initial answer") ||
				strings.Contains(wake.Text, "monitor wakes") != (wantState == store.ReplyWatchArmed) {
				t.Fatalf("consuming reply = %q", wake.Text)
			}
			if wantState == store.ReplyWatchDelivered {
				return
			}
			service.OnTurnSettled(t.Context(), target.ID, "another")
			requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
			clearInput()
			recordReplyCompletion(t, h, target, "wake", "wake answer", acp.EventTypeDone)
			service.OnTurnSettled(t.Context(), target.ID, "wake")
			final := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
			if final.MessageID != wake.MessageID+":follow-up" || !strings.Contains(final.Text, "wake answer") {
				t.Fatalf("follow-up = %+v", final)
			}
		})
	}
	t.Run("Should keep both replies interim after a monitor wake has already settled", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		other := createSession(t, h)
		second := registerReplyTestWatch(t, h, db, other, target, "other")
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordRawReplyEvent(t, h, target, "watched", "other-input", acp.EventTypeUserMessage,
			`{"type":"user_message","text":"other question","message_id":"other-message"}`)
		recordReplyCompletion(t, h, target, "watched", "initial answer", acp.EventTypeDone)
		recordReplyEvent(t, h, target, acp.AgentEvent{
			Type: acp.EventTypeSyntheticReentry, TurnID: "wake",
			Synthetic: &acp.PromptSyntheticMeta{Kind: acp.PromptSyntheticKindMonitor, WakeEventID: "monitor-wake"},
		})
		recordReplyCompletion(t, h, target, "wake", "answer from the settled wake", acp.EventTypeDone)
		recipients := []struct {
			sender *Session
			watch  string
		}{{sender, w.ID}, {other, second.ID}}
		for _, r := range recipients {
			if err := service.Reconcile(t.Context(), r.watch); err != nil {
				t.Fatal(err)
			}
			interim := requireReplyWake(t, h, db, r.sender, r.watch, store.ReplyWatchArmed)
			if !strings.Contains(interim.Text, "initial answer") || !strings.Contains(interim.Text, "monitor wakes") {
				t.Fatalf("interim reply = %q", interim.Text)
			}
		}

		service.(*replyWatchService).sweep(t.Context())
		for _, r := range recipients {
			final := requireReplyWake(t, h, db, r.sender, r.watch, store.ReplyWatchDelivered)
			if final.MessageID != "prompt-reply:"+r.watch+":follow-up" ||
				!strings.Contains(final.Text, "answer from the settled wake") {
				t.Fatalf("follow-up = %q", final.Text)
			}
		}
		requireReplyMarkers(t, h, target.ID, 4)
	})
}

func prepareAdmittedReplyTestInput(
	t *testing.T, h *harness, db *globaldb.GlobalDB, target *Session, stage string,
) func() {
	t.Helper()
	meta := &acp.PromptSyntheticMeta{Kind: acp.PromptSyntheticKindMonitor, WakeEventID: "monitor-wake"}
	if stage == "running" {
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeSyntheticReentry, TurnID: "wake", Synthetic: meta})
		state := &promptTurnDispatchState{turnID: "wake", runID: "wake-run", generation: 1}
		if err := h.manager.publishOrReplaceActivePromptRun(target, state); err != nil {
			t.Fatal(err)
		}
		return func() { h.manager.clearActivePromptRunForState(target, state) }
	}
	entry := store.SessionInputQueueInsert{
		ID: "queued-input", SessionID: target.ID,
		Text: "pending input", Mode: store.SessionInputQueueModeQueue, QueueCap: 10, Now: h.manager.now(),
	}
	if stage != "operator" {
		data, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		entry.OwnerKind, entry.Priority = store.SessionInputOwnerSynthetic, 1
		entry.MessageID = "queued-message"
		entry.TurnID = "wake"
		entry.SyntheticPrompt = &store.SessionInputSyntheticPrompt{
			RunID: "monitor-wake", Delivery: store.SessionInputDeliveryAfterTurn, Metadata: data,
		}
	}
	if _, _, err := db.EnqueueSessionInput(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	if stage == "dispatching" {
		if _, claimed, err := db.ClaimNextSessionInput(
			t.Context(),
			target.ID,
			h.manager.now(),
		); err != nil ||
			!claimed {
			t.Fatalf("wake claim = %t, %v", claimed, err)
		}
	}
	return sync.OnceFunc(func() {
		if stage == "dispatching" {
			if err := db.MarkSessionInputSent(t.Context(), target.ID, entry.ID, h.manager.now()); err != nil {
				t.Error(err)
			}
		} else if _, err := db.CancelSessionInput(t.Context(), target.ID, entry.ID, h.manager.now()); err != nil {
			t.Error(err)
		}
	})
}

// Invariant: continuation reconciliation retains every top-level terminal that could answer the watch.
func TestReplyWatchFollowUpTerminalSelection(t *testing.T) {
	t.Run("Should select the newest eligible reply behind a page of peer turns", func(t *testing.T) {
		t.Parallel()
		h, db, service, _, target, w, open := replyFollowUpFixture(t)
		recordReplyCompletion(t, h, target, "earlier", "first answer", acp.EventTypeDone)
		recordReplyCompletion(t, h, target, "latest", "final answer", acp.EventTypeDone)
		for i := range 17 {
			turn := fmt.Sprintf("peer-%d", i)
			recordReplyEvent(t, h, target, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, TurnID: turn, Text: "another task",
			}.WithPromptOrigin(&acp.PromptOriginMeta{
				Kind: "session", SessionID: "peer", WorkspaceID: h.workspaceID, Hop: 1,
			}))
			recordReplyCompletion(t, h, target, turn, "unrelated answer", acp.EventTypeDone)
		}
		open.Store(false)
		service.(*replyWatchService).sweep(t.Context())
		final := requireReplyWatchState(t, db, w.ID, store.ReplyWatchDelivered)
		if final.TurnID != "latest" || final.ReplyText != "final answer" {
			t.Fatalf("wrong continuation: %+v", final)
		}
	})
	for _, tc := range []struct {
		name   string
		origin *acp.PromptOriginMeta
	}{
		{"operator", nil},
		{"component", &acp.PromptOriginMeta{Kind: acp.PromptOriginKindComponent}},
	} {
		t.Run("Should retain the "+tc.name+" answer after a peer steers the turn", func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, w, open := replyFollowUpFixture(t)
			open.Store(false)
			recordReplyEvent(t, h, target, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, TurnID: "mixed", Text: "finish the report",
			}.WithPromptOrigin(tc.origin))
			recordReplyEvent(t, h, target, acp.AgentEvent{
				Type: acp.EventTypeUserMessage, TurnID: "mixed", Text: "include the last run",
			}.WithPromptOrigin(&acp.PromptOriginMeta{
				Kind: "session", SessionID: "peer", WorkspaceID: h.workspaceID, Hop: 1,
			}))
			recordReplyCompletion(t, h, target, "mixed", "final report", acp.EventTypeDone)
			service.OnTurnSettled(t.Context(), target.ID, "mixed")
			wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
			if !strings.Contains(wake.Text, "final report") {
				t.Fatalf("follow-up = %q", wake.Text)
			}
		})
	}
	t.Run("Should wait for the quota replay of a refused continuation", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w, open := replyFollowUpFixture(t)
		open.Store(false)
		recordReplyEvent(t, h, target, acp.AgentEvent{
			Type: acp.EventTypeUserMessage, TurnID: "refused", Text: "finish the report",
		})
		seedQuotaReplay(t, db, target.ID, "refused", "replay", 1)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeError, TurnID: "refused", Error: "rate limited"})
		service.OnTurnSettled(t.Context(), target.ID, "refused")
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)

		sendQuotaTestRow(t, db, target.ID, "wait-refused", "replay")
		recordReplyCompletion(t, h, target, "replay", "final report", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "replay")
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "final report") {
			t.Fatalf("follow-up = %q, want the answer of the replay", wake.Text)
		}
	})
	t.Run("Should fail the follow-up when only a person can continue the refused continuation", func(t *testing.T) {
		t.Parallel()
		h, db, service, _, target, w, open := replyFollowUpFixture(t)
		open.Store(false)
		recordReplyEvent(t, h, target, acp.AgentEvent{
			Type: acp.EventTypeUserMessage, TurnID: "refused", Text: "finish the report",
		})
		seedQuotaReplay(t, db, target.ID, "refused", "replay", 1)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeError, TurnID: "refused", Error: "rate limited"})
		// The daemon start registers a wait in this way when auto_continue is false.
		h.manager.registerQuotaGateWait(
			target.ID, makeQuotaGateKey("r1", "claude", ""), h.manager.now(), time.Time{}, true, true, "wait-refused",
		)
		service.OnTurnSettled(t.Context(), target.ID, "refused")
		done := requireReplyWatchState(t, db, w.ID, store.ReplyWatchDelivered)
		if done.Outcome != store.ReplyOutcomeFailed || done.TurnID != "refused" {
			t.Fatalf("watch = %+v, want the failure of the refused continuation", done)
		}
	})
	t.Run("Should preserve a terminal committed during the work check", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w, _ := replyFollowUpFixture(t)
		recordReplyCompletion(t, h, target, "intermediate", "still working", acp.EventTypeDone)
		finishWork := sync.OnceFunc(func() {
			recordReplyCompletion(t, h, target, "final", "work finished during inspection", acp.EventTypeDone)
		})
		h.manager.SetWorkSignalSources(WorkSignalSource{
			Kind: WorkSignalActiveMonitor,
			Source: SignalSourceFunc(func(_ context.Context, id string) ([]WorkSignal, error) {
				if id != target.ID {
					return nil, nil
				}
				finishWork()
				return nil, nil
			}),
		})
		service.OnTurnSettled(t.Context(), target.ID, "intermediate")
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)

		service.OnTurnSettled(t.Context(), target.ID, "final")
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "work finished during inspection") {
			t.Fatalf("follow-up = %q", wake.Text)
		}
	})
	t.Run("Should retain the wake terminal until the delivering monitor settles", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w, open := replyFollowUpFixture(t)
		before := requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		recordReplyCompletion(t, h, target, "monitor-wake", "answer from the wake", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "monitor-wake")
		after := requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		if after.FollowUpAfter != before.FollowUpAfter {
			t.Fatalf("interim terminal changed from %d to %d", before.FollowUpAfter, after.FollowUpAfter)
		}
		open.Store(false)
		service.(*replyWatchService).sweep(t.Context())
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "answer from the wake") {
			t.Fatalf("follow-up = %q", wake.Text)
		}
	})
	t.Run("Should find the final reply behind a page of child terminals", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w, open := replyFollowUpFixture(t)
		open.Store(false)
		recordReplyCompletion(t, h, target, "final", "top-level answer", acp.EventTypeDone)
		for i := range 65 {
			recordReplyEvent(t, h, target, acp.AgentEvent{
				Type: acp.EventTypeDone, TurnID: fmt.Sprintf("child-%d", i),
			}.WithProviderToolMetadata("parent-tool", "", ""))
		}
		service.(*replyWatchService).sweep(t.Context())
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "top-level answer") {
			t.Fatalf("follow-up = %q", wake.Text)
		}
	})
}

// Invariant: only the same unreadable settlement can age out through the periodic grace.
func TestReplyWatchSettlementGrace(t *testing.T) {
	t.Run("Should restart grace when the condition or terminal changes", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		h, db, _, sender, target, w, open := replyFollowUpFixture(t, WithNow(clock))
		service, err := NewReplyWatchService(db, h.manager, WithReplyWatchSweepInterval(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		sweep := func() { service.(*replyWatchService).sweep(t.Context()) }
		open.Store(false)
		sweep()
		advance(time.Second)
		recordRawReplyEvent(t, h, target, "continuation", "malformed-terminal", acp.EventTypeDone, `{`)
		sweep()
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		advance(time.Second)
		recordRawReplyEvent(t, h, target, "continuation", "new-malformed-terminal", acp.EventTypeDone, `{`)
		sweep()
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		advance(time.Second)
		sweep()
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, replyResultUnreadable) {
			t.Fatalf("follow-up = %q", wake.Text)
		}
	})
}

// Invariant: an event from a turn settling after the deadline cannot replace the expiration wake.
func TestReplyWatchEventExpiry(t *testing.T) {
	t.Run("Should expire an armed follow-up before delivering a late answer", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		cfg := compozyconfig.DefaultSessionMessagingConfig()
		cfg.ReplyWatchTTL = time.Minute
		h, db, service, sender, target, w := replyWatchFixtureWith(
			t,
			[]Option{WithNow(clock), WithSessionMessagingConfig(cfg)},
		)
		advance(15 * time.Second)
		open := settleReplyTestInterim(t, h, service, target, w)
		requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		advance(44 * time.Second)
		service.OnTurnSettled(t.Context(), target.ID, "watched")
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		open.Store(false)
		advance(time.Second)
		recordReplyCompletion(t, h, target, "late", "late answer", acp.EventTypeDone)
		service.OnTurnSettled(t.Context(), target.ID, "late")
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if marker := requireReplyMarkers(t, h, target.ID, 1)[0]; marker.TurnID != "watched" || !marker.Interim {
			t.Fatalf("expired watch marked late answer: %+v", marker)
		}
		if !strings.Contains(wake.Text, store.ReplyOutcomeExpired) || strings.Contains(wake.Text, "late answer") {
			t.Fatalf("follow-up = %q", wake.Text)
		}
	})
}

func openReplyTestMonitor(h *harness, target *Session) *atomic.Bool {
	open := new(atomic.Bool)
	open.Store(true)
	h.manager.SetWorkSignalSources(WorkSignalSource{
		Kind: WorkSignalActiveMonitor,
		Source: SignalSourceFunc(func(_ context.Context, id string) ([]WorkSignal, error) {
			if id != target.ID || !open.Load() {
				return nil, nil
			}
			now := h.manager.now()
			return []WorkSignal{{Kind: WorkSignalActiveMonitor, Since: now, ValidUntil: now.Add(time.Hour)}}, nil
		}),
	})
	return open
}

func recordReplyCompletion(t *testing.T, h *harness, target *Session, turn, text, terminal string) {
	t.Helper()
	recordReplyEvent(t, h, target, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: turn, Text: text})
	recordReplyEvent(t, h, target, acp.AgentEvent{Type: terminal, TurnID: turn})
}

func recordRawReplyEvent(t *testing.T, h *harness, target *Session, turn, id, kind, content string) {
	t.Helper()
	if err := target.recorderHandle().Record(t.Context(), store.SessionEvent{
		ID: id, SessionID: target.ID, AgentName: target.Info().AgentName,
		TurnID: turn, Type: kind, Content: content, Timestamp: h.manager.now(),
	}); err != nil {
		t.Fatal(err)
	}
}

func requireReplyWatchState(t *testing.T, db *globaldb.GlobalDB, id, state string) store.ReplyWatch {
	t.Helper()
	w, err := db.GetReplyWatch(t.Context(), id)
	if err != nil || w.State != state {
		t.Fatalf("watch = %+v, %v; want state %s", w, err, state)
	}
	return w
}

func requireReplyWake(
	t *testing.T, h *harness, db *globaldb.GlobalDB, sender *Session, id, state string,
) store.SessionInputQueueEntry {
	t.Helper()
	if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := requireReplyWatchState(t, db, id, state)
	entry, err := db.GetSessionInputQueueEntry(t.Context(), sender.ID, w.DeliveredInputID)
	if err != nil || entry.SyntheticPrompt == nil {
		t.Fatalf("reply wake = %+v, %v", entry, err)
	}
	return entry
}

func requireReplyWakeFacts(
	t *testing.T, entry *store.SessionInputQueueEntry, interim bool, ids ...string,
) *acp.PromptSyntheticMeta {
	t.Helper()
	meta, err := syntheticPromptMeta(entry.SyntheticPrompt)
	if err != nil || meta == nil {
		t.Fatalf("reply metadata = %+v, %v", meta, err)
	}
	if err := meta.Validate(); err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(entry.SyntheticPrompt.Metadata, &fields); err != nil {
		t.Fatal(err)
	}
	_, hasInterim := fields["reply_interim"]
	_, hasIDs := fields["reply_watch_ids"]
	if meta.Kind != acp.PromptSyntheticKindSessionReply || meta.Reason != store.ReplyOutcomeCompleted ||
		hasInterim != interim || hasIDs != (len(ids) > 0) || (meta.PromptReplyMeta != nil) != (hasInterim || hasIDs) {
		t.Fatalf("reply metadata = %s, want interim %t and watches %v", entry.SyntheticPrompt.Metadata, interim, ids)
	}
	if meta.PromptReplyMeta == nil {
		return meta
	}
	if meta.ReplyInterim != interim || len(meta.ReplyWatchIDs) != len(ids) {
		t.Fatalf("reply facts = %+v, want interim %t and watches %v", meta.PromptReplyMeta, interim, ids)
	}
	for _, id := range ids {
		if !slices.Contains(meta.ReplyWatchIDs, id) {
			t.Fatalf("missing watch %q in %v", id, meta.ReplyWatchIDs)
		}
	}
	return meta
}

func registerReplyTestWatch(
	t *testing.T,
	h *harness,
	db *globaldb.GlobalDB,
	sender, target *Session,
	id string,
) store.ReplyWatch {
	t.Helper()
	req := store.SessionPromptAdmissionRequest{
		ID: id + "-admission", MessageID: id + "-message", EventID: id + "-input", IdempotencyKey: id + "-key",
		WorkspaceID: h.workspaceID, SessionID: target.ID, TurnID: "watched", RequestFingerprint: id,
		Operation: store.SessionPromptOperationPrompt, Mode: store.SessionInputQueueModeQueue,
		FingerprintVersion: "test/v1", AuthoredText: "question", Now: h.manager.now(),
	}
	if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	w, err := db.InsertReplyWatchTx(t.Context(), db.DB(), store.ReplyWatchRegistration{
		WorkspaceID: h.workspaceID, SenderSessionID: sender.ID, TargetWorkspaceID: h.workspaceID,
		TargetSessionID: target.ID, MessageID: req.MessageID, AdmissionID: req.ID, Hop: 1, CreatedAt: req.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func acceptReplyTestWatch(
	t *testing.T,
	h *harness,
	db *globaldb.GlobalDB,
	service ReplyWatchService,
	w store.ReplyWatch,
	key string,
) {
	t.Helper()
	if err := db.CommitSessionPromptDispatch(
		t.Context(),
		h.workspaceID,
		w.TargetSessionID,
		key,
		h.manager.now(),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CompleteSessionPromptAdmission(t.Context(), h.workspaceID, w.TargetSessionID, key,
		store.SessionPromptAdmissionResult{Status: "accepted"}, h.manager.now()); err != nil {
		t.Fatal(err)
	}
	service.OnSendResult(t.Context(), w.ID, nil)
}

func replyTestClock() (func() time.Time, func(time.Duration)) {
	var mu sync.Mutex
	now := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		}, func(d time.Duration) {
			mu.Lock()
			defer mu.Unlock()
			now = now.Add(d)
		}
}

// Invariant: supersession cancels only the follow-up. Each consuming turn keeps its own answer.
func TestReplyWatchPreservesConsumedAnswersOnSupersession(t *testing.T) {
	for _, tc := range []struct {
		name       string
		deferFirst bool
	}{
		{name: "Should preserve the first answer when the second admission precedes its fire"},
		{name: "Should preserve the first answer when the second admission follows a deferred fire", deferFirst: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, db, service, sender, target, first := replyWatchFixture(t)
			open := openReplyTestMonitor(h, target)
			var second store.ReplyWatch
			if tc.deferFirst {
				if err := h.manager.Stop(t.Context(), sender.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				second = registerReplyTestWatch(t, h, db, sender, target, "newer")
				acceptReplyTestWatch(t, h, db, service, second, "newer-key")
			}
			recordReplyEvent(t, h, target,
				acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "first"}.WithMessageID(first.MessageID))
			recordReplyCompletion(t, h, target, "first", "first answer", acp.EventTypeDone)
			service.OnTurnSettled(t.Context(), target.ID, "first")
			if tc.deferFirst {
				fired := requireReplyWatchState(t, db, first.ID, store.ReplyWatchFired)
				if fired.InterimWait == "" {
					t.Fatal("initially expected an undelivered interim")
				}
				second = registerReplyTestWatch(t, h, db, sender, target, "newer")
				acceptReplyTestWatch(t, h, db, service, second, "newer-key")
				if _, err := h.manager.Resume(t.Context(), sender.ID); err != nil {
					t.Fatal(err)
				}
				service.OnSessionResumed(t.Context(), sender.ID)
			}
			checkSupersessionReplies(t, h, db, service, sender, target, first, second, open)
		})
	}
}

func checkSupersessionReplies(
	t *testing.T, h *harness, db *globaldb.GlobalDB, service ReplyWatchService, sender, target *Session,
	first, second store.ReplyWatch, open *atomic.Bool,
) {
	t.Helper()
	firstWake := requireReplyWake(t, h, db, sender, first.ID, store.ReplyWatchDelivered)
	if !strings.Contains(firstWake.Text, "first answer") || strings.Contains(firstWake.Text, "interim reply") {
		t.Fatalf("first wake = %q", firstWake.Text)
	}
	recordRawReplyEvent(t, h, target, "second", "newer-input", acp.EventTypeUserMessage,
		`{"type":"user_message","text":"second request"}`)
	recordReplyCompletion(t, h, target, "second", "second answer", acp.EventTypeDone)
	service.OnTurnSettled(t.Context(), target.ID, "second")
	secondWake := requireReplyWake(t, h, db, sender, second.ID, store.ReplyWatchArmed)
	if !strings.Contains(secondWake.Text, "second answer") || !strings.Contains(secondWake.Text, "interim reply") {
		t.Fatalf("second wake = %q", secondWake.Text)
	}
	open.Store(false)
	recordReplyCompletion(t, h, target, "done", "follow-up answer", acp.EventTypeDone)
	service.OnTurnSettled(t.Context(), target.ID, "done")
	followUp := requireReplyWake(t, h, db, sender, second.ID, store.ReplyWatchDelivered)
	if !strings.Contains(followUp.Text, "follow-up answer") || followUp.MessageID != secondWake.MessageID+":follow-up" {
		t.Fatalf("follow-up wake = %+v", followUp)
	}
	got := requireReplyWatchState(t, db, first.ID, store.ReplyWatchDelivered)
	if got.DeliveredInputID != firstWake.ID || got.FollowUpAfter != 0 {
		t.Fatalf("first watch still had a follow-up: %+v", got)
	}
}

// Invariant: settlement without another turn confirms the interim answer instead of implying failed delivery.
func TestReplyWatchSettlesAfterCanceledWait(t *testing.T) {
	t.Run("Should close the follow-up truthfully when a monitor disappears without a wake", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		h, db, service, sender, _, w, open := replyFollowUpFixture(t, WithNow(clock))
		interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		open.Store(false)
		service.(*replyWatchService).sweep(t.Context())
		requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed)
		advance(replyWatchSweepInterval)
		service.(*replyWatchService).sweep(t.Context())
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if wake.ID == interim.ID ||
			!strings.Contains(wake.Text, "The target settled without a further answer. The interim reply stands.") {
			t.Fatalf("follow-up = %+v", wake)
		}
	})
}

// Invariant: known in-flight and durably queued inputs survive periodic reconciliation beyond the grace.
func TestReplyWatchPendingIngress(t *testing.T) {
	t.Run("Should keep the direct watch armed after commit and before the first input event", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		h, db, service, sender, target := newReplyWatchHarness(t, WithNow(clock))
		entered := make(chan struct{})
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		sendCtx, cancelSend := context.WithTimeout(t.Context(), 15*time.Second)
		var sends sync.WaitGroup
		defer func() {
			cancelSend()
			unblock()
			sends.Wait()
		}()
		h.manager.hooks = fullHookSet(&spyHookDispatcher{
			dispatchInputPreSubmitFn: func(
				ctx context.Context, p hookspkg.InputPreSubmitPayload,
			) (hookspkg.InputPreSubmitPayload, error) {
				if p.SessionID == target.ID {
					close(entered)
					select {
					case <-release:
					case <-ctx.Done():
						return p, ctx.Err()
					}
				}
				return p, nil
			},
		})
		type receipt struct {
			result SendPromptResult
			err    error
		}
		done := make(chan receipt, 1)
		sends.Go(func() {
			got, err := h.manager.SendPrompt(sendCtx, target.ID, watchedIngressOpts(h, sender))
			done <- receipt{result: got, err: err}
		})
		select {
		case <-entered:
		case got := <-done:
			t.Fatalf("send completed before the input hook: %+v", got)
		case <-sendCtx.Done():
			t.Fatal(sendCtx.Err())
		}
		id := store.ReplyWatchID(target.ID, "watched-ingress")
		w := requireReplyWatchState(t, db, id, store.ReplyWatchArmed)
		admission, inputs, err := db.ReplyWatchEvidence(t.Context(), w)
		if err != nil || admission.State != store.SessionPromptAdmissionDispatchCommitted ||
			len(inputs) != 0 || !h.manager.IsPrompting(target.ID) {
			t.Fatalf("commit gap = %+v, %v, %v", admission, inputs, err)
		}
		events, err := h.manager.Events(
			t.Context(),
			target.ID,
			store.EventQuery{Type: acp.EventTypeUserMessage, Limit: 1},
		)
		if err != nil || len(events) != 0 {
			t.Fatalf("events before input hook releases = %+v, %v", events, err)
		}
		assertReplySurvivesGrace(t, db, service, id, advance)
		unblock()
		var got receipt
		select {
		case got = <-done:
		case <-sendCtx.Done():
			t.Fatal(sendCtx.Err())
		}
		if got.err != nil {
			t.Fatal(got.err)
		}
		collectEvents(t, got.result.Events)
		service.(*replyWatchService).sweep(t.Context())
		requireReplyWake(t, h, db, sender, id, store.ReplyWatchDelivered)
	})
	for _, disposition := range []Disposition{DispositionLater, DispositionQueued} {
		t.Run("Should retain watched input with disposition "+string(disposition), func(t *testing.T) {
			t.Parallel()
			clock, advance := replyTestClock()
			h, db, service, sender, target := newReplyWatchHarness(t, WithNow(clock))
			if disposition == DispositionLater {
				if _, err := h.manager.MoveToLater(
					t.Context(), h.workspaceID, target.ID, LaterRequest{Reason: "Park for review"},
				); err != nil {
					t.Fatal(err)
				}
			} else {
				pauseReplyTestTarget(t, h, db, target)
			}
			got, err := h.manager.SendPrompt(t.Context(), target.ID, watchedIngressOpts(h, sender))
			if err != nil || got.Outcome().Disposition != disposition || got.ReplyWatch == nil {
				t.Fatalf("watched ingress = %+v, %v", got, err)
			}
			assertReplySurvivesGrace(t, db, service, got.ReplyWatch.ID, advance)
			entry, err := db.GetSessionInputQueueEntry(t.Context(), target.ID, got.QueueEntryID)
			if err != nil || entry.Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("parked input = %+v, %v", entry, err)
			}
		})
	}
}

func watchedIngressOpts(h *harness, sender *Session) SendPromptOpts {
	return SendPromptOpts{
		Message:          "answer this",
		MessageID:        "watched-ingress",
		IdempotencyKey:   "watched-ingress-key",
		NotifyOnComplete: true,
		Origin: &acp.PromptOriginMeta{
			Kind:        "session",
			SessionID:   sender.ID,
			WorkspaceID: h.workspaceID,
			Hop:         1,
		},
	}
}

func assertReplySurvivesGrace(
	t *testing.T, db *globaldb.GlobalDB, service ReplyWatchService, id string, advance func(time.Duration),
) {
	t.Helper()
	service.(*replyWatchService).sweep(t.Context())
	advance(2 * replyWatchSweepInterval)
	service.(*replyWatchService).sweep(t.Context())
	requireReplyWatchState(t, db, id, store.ReplyWatchArmed)
}

func pauseReplyTestTarget(t *testing.T, h *harness, db *globaldb.GlobalDB, target *Session) {
	t.Helper()
	instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
		ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: target.AgentName,
		PermissionCeiling: "{}", CreatedByKind: "human",
	}, target.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Instances().Pause(t.Context(), instance.ID, "manual"); err != nil {
		t.Fatal(err)
	}
}

// Invariant: a shutdown-stopped target with restored work still owes a follow-up to its consumed answer.
func TestReplyWatchShutdownConsumedAnswer(t *testing.T) {
	// Owner: reply watch lifecycle. Close joins callbacks that already entered the store.
	t.Run("Should join admitted callbacks and reject new callbacks during shutdown", func(t *testing.T) {
		t.Parallel()
		h, db, _, sender, target, watch := replyWatchFixture(t)
		ctx := testutil.Context(t)
		if _, err := db.FireReplyWatch(
			ctx, watch.ID, store.ReplyWatchFire{Outcome: store.ReplyOutcomeCompleted, Text: "answer"},
		); err != nil {
			t.Fatal(err)
		}
		entered, hold, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
		release := sync.OnceFunc(func() { close(hold) })
		defer release()
		blocking := &shutdownReplyWatchStore{ReplyWatchStore: db, entered: entered, hold: hold}
		service, err := NewReplyWatchService(blocking, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetReplyWatchService(service)
		go func() {
			defer close(finished)
			service.OnTurnSettled(ctx, target.ID, "")
		}()
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		expired, cancel := context.WithCancel(ctx)
		cancel()
		if err := service.Close(expired); !errors.Is(err, context.Canceled) {
			t.Fatalf("close with admitted callback = %v, want canceled", err)
		}
		service.OnTargetGone(ctx, target.ID)
		if err := service.Deliver(ctx, watch.ID); err != nil {
			t.Fatal(err)
		}
		release()
		if err := service.Close(ctx); err != nil {
			t.Fatalf("close after releasing callback: %v", err)
		}
		<-finished
		if calls := blocking.calls.Load(); calls != 1 {
			t.Fatalf("store callbacks = %d, want one admitted before shutdown", calls)
		}
		requireReplyWatchState(t, db, watch.ID, store.ReplyWatchFired)
		inputs, err := db.ListPendingSessionInputs(ctx, sender.ID)
		if err != nil || len(inputs) != 0 {
			t.Fatalf("pending wakes after quiescence = %v, %v", inputs, err)
		}
	})

	// A reply-driven resume may enter stop finalization before it leaves the wake group.
	t.Run("Should quiesce reconciliation from a resume that is still in flight", func(t *testing.T) {
		t.Parallel()
		h, _, service, _, _, _ := replyWatchFixture(t)
		h.manager.SetReplyWatchService(service)
		ctx := testutil.Context(t)
		reply := service.(*replyWatchService)
		result := make(chan error, 1)
		reply.wakes.Go(func() {
			result <- h.manager.QuiesceReplyWatches(ctx)
		})
		select {
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("reply watch quiescence waited for its own resume")
		}
		if err := service.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should recover an interim reply while a shutdown-stopped target still has work", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyCompletion(t, h, target, "watched", "initial answer before shutdown", acp.EventTypeDone)
		if err := h.manager.StopWithCause(t.Context(), target.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		openReplyTestMonitor(h, target)
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		interim := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchArmed)
		if !strings.Contains(interim.Text, "initial answer before shutdown") ||
			!strings.Contains(interim.Text, "waiting on monitors") {
			t.Fatalf("interim reply = %q", interim.Text)
		}
		if err := service.Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := requireReplyWatchState(t, db, w.ID, store.ReplyWatchArmed); got.DeliveredInputID != interim.ID {
			t.Fatalf("recovery changed interim delivery: %+v", got)
		}
		if marker := requireReplyMarkers(t, h, target.ID, 1)[0]; !marker.Interim || marker.TurnID != "watched" {
			t.Fatalf("stopped target marker = %+v", marker)
		}
	})
}

type shutdownReplyWatchStore struct {
	store.ReplyWatchStore
	entered chan<- struct{}
	hold    <-chan struct{}
	calls   atomic.Int32
}

func (s *shutdownReplyWatchStore) ListPendingReplyWatchesByTarget(
	ctx context.Context, _ string,
) ([]store.ReplyWatch, error) {
	if s.calls.Add(1) == 1 {
		close(s.entered)
		<-s.hold
	}
	return nil, ctx.Err()
}

// Invariant: archiving preserves a consumed answer available in the target ledger.
func TestReplyWatchArchivedConsumedAnswer(t *testing.T) {
	t.Run("Should read a known answer before falling back for the archived target", func(t *testing.T) {
		t.Parallel()
		h, db, service, sender, target, w := replyWatchFixture(t)
		recordReplyEvent(t, h, target,
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "watched"}.WithMessageID(w.MessageID))
		recordReplyCompletion(t, h, target, "watched", "answer before archiving", acp.EventTypeDone)
		if _, err := h.manager.ArchiveWithStop(t.Context(), h.workspaceID, target.ID); err != nil {
			t.Fatal(err)
		}
		service.OnTargetGone(t.Context(), target.ID)
		wake := requireReplyWake(t, h, db, sender, w.ID, store.ReplyWatchDelivered)
		if !strings.Contains(wake.Text, "answer before archiving") || !strings.Contains(wake.Text, "completed") {
			t.Fatalf("archived reply = %q", wake.Text)
		}
	})
}

// UT-010. The target owns settlement. The source commits one wake and receipt per contiguous revision.
func TestRemoteReplyWatch(t *testing.T) {
	t.Parallel()
	route := remoteproto.ReplyRoute{Computer: "target", SentAs: remoteproto.ReplyIdentityComputer}
	t.Run("Should recover an accepted send after a refused retry and an overlapping refusal", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db, service, sender, target := newReplyWatchHarness(t)
		s := service.(*replyWatchService)
		s.remote.transport = &replyTestTransport{target: s}
		h.manager.SetReplyWatchService(service)
		begin := func(hop int) string {
			t.Helper()
			id, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, "session:"+target.ID, "shared", hop)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		first := begin(1)
		other := begin(3)
		if first != other {
			t.Fatal("overlapping sends used different request IDs")
		}
		if err := h.manager.FailRemoteReply(ctx, first, 1); err != nil {
			t.Fatal(err)
		}
		w := admitRemoteReplyTest(t, h, db, target, other)
		h.manager.LostRemoteReply()
		retry := begin(3)
		if retry != other {
			t.Fatal("the first refusal removed the shared collector")
		}
		if err := h.manager.FailRemoteReply(ctx, retry, 3); err != nil {
			t.Fatal(err)
		}
		if err := s.findCollector(ctx, readReplyCollector(t, db, other)); err != nil {
			t.Fatal(err)
		}
		if got := readReplyCollector(t, db, other); got.RemoteWatchID != w.ID || got.State != store.RemoteReplyWaiting {
			t.Fatalf("recovered collector = %+v", got)
		}
	})
	t.Run("Should use the admitted retry hop after restart and reject an unattempted hop", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db, service, sender, target := newReplyWatchHarness(t)
		if err := h.manager.Stop(ctx, sender.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.SetReplyWatchService(service)
		begin := func(hop int) string {
			t.Helper()
			id, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, "session:"+target.ID, "retry", hop)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		req := begin(1)
		h.manager.LostRemoteReply()
		if begin(3) != req {
			t.Fatal("retry lost the first request ID")
		}
		w := admitRemoteReplyTest(t, h, db, target, req)
		if err := h.manager.BindRemoteReply(ctx, req, w.ID, target.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.FailRemoteReply(ctx, begin(3), 3); err != nil {
			t.Fatal(err)
		}
		restart, err := NewReplyWatchService(db, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		s := restart.(*replyWatchService)
		s.remote.transport = &replyTestTransport{target: s}
		fireRemoteReplyTest(t, db, s, w, true)
		page, err := s.replyPage(ctx, "cmp:source", []remoteproto.ReplyCursor{{WatchID: w.ID}})
		if err != nil || len(page.Replies) != 1 || page.Replies[0].Hop != 3 {
			t.Fatalf("page = %+v, %v", page, err)
		}
		apply := func() bool {
			t.Helper()
			c := readReplyCollector(t, db, req)
			return s.applyReplyPage(ctx, map[string]store.RemoteReplyCollector{w.ID: c}, page, map[string]int64{})
		}
		page.Replies[0].Hop = 2
		if apply() {
			t.Fatal("accepted an unattempted hop")
		}
		page.Replies[0].Hop = 3
		if !apply() || readReplyCollector(t, db, req).Hop != 3 {
			t.Fatal("failed to retain the admitted hop")
		}
		page.Replies[0].Revision = 2
		page.Replies[0].Hop = 1
		if apply() {
			t.Fatal("changed hop after the first revision")
		}
		entries, err := db.ListPendingSessionInputs(ctx, sender.ID)
		if err != nil || len(entries) != 1 || entries[0].SyntheticPrompt == nil {
			t.Fatalf("entries = %+v, %v", entries, err)
		}
		var meta acp.PromptSyntheticMeta
		if err := json.Unmarshal(entries[0].SyntheticPrompt.Metadata, &meta); err != nil || meta.Hop != 2 {
			t.Fatalf("wake = %+v, %v", meta, err)
		}
	})
	t.Run("Should collect one wake per computer for identical watch IDs and revisions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db, service, sender, _ := newReplyWatchHarness(t)
		if err := h.manager.Stop(ctx, sender.ID); err != nil {
			t.Fatal(err)
		}
		s := service.(*replyWatchService)
		link := &reconnectingReplyLink{acked: make(chan string, 4)}
		s.remote.transport = link
		h.manager.SetReplyWatchService(service)
		const watch = "shared-watch"
		page := remoteproto.ReplyPage{Replies: []remoteproto.RemoteReply{{
			WatchID: watch, Revision: 1, Hop: 1, Final: true, Text: "answer", Outcome: store.ReplyOutcomeCompleted,
			From: remoteproto.ReplySource{SessionID: "receiver"},
		}}}
		for _, computer := range []remoteproto.ComputerID{"target-b", "target-c"} {
			peer := remoteproto.ReplyRoute{Computer: computer, SentAs: remoteproto.ReplyIdentityDevice}
			id, err := h.manager.BeginRemoteReply(ctx, peer, sender.ID, "session:receiver", "same", 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.BindRemoteReply(ctx, id, watch, "receiver"); err != nil {
				t.Fatal(err)
			}
			c := readReplyCollector(t, db, id)
			apply := func() bool {
				return s.applyReplyPage(ctx, map[string]store.RemoteReplyCollector{watch: c}, page, map[string]int64{})
			}
			if !apply() || apply() {
				t.Fatal("missing or duplicate delivery")
			}
			if len(link.acked) != 1 || <-link.acked != watch {
				t.Fatal("acknowledgement changed the protocol ID")
			}
			receipt, err := db.GetSessionMessageReceipt(
				ctx,
				store.SessionAnswerReceiptID(store.RemoteReplyWatchID(string(computer), watch), 1),
			)
			if err != nil || receipt.SenderComputerID != string(computer) {
				t.Fatalf("receipt = %+v, %v", receipt, err)
			}
		}
		entries, err := db.ListPendingSessionInputs(ctx, sender.ID)
		if err != nil || len(entries) != 2 || entries[0].MessageID == entries[1].MessageID {
			t.Fatalf("wakes = %+v, %v", entries, err)
		}
		seen := map[string]bool{}
		for _, e := range entries {
			var meta acp.PromptSyntheticMeta
			if e.SyntheticPrompt == nil || json.Unmarshal(e.SyntheticPrompt.Metadata, &meta) != nil ||
				seen[meta.WakeEventID] ||
				meta.WakeEventID != store.RemoteReplyWakeID(meta.ChildComputerID, watch, 1) ||
				e.SyntheticPrompt.RunID != e.MessageID {
				t.Fatalf("wake identity = %+v", e)
			}
			seen[meta.WakeEventID] = true
		}
	})
	t.Run(
		"Should recover an admission and link both revisions across a lost final acknowledgement UT-005 AM-04",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, db, service, sender, target := newReplyWatchHarness(t)
			if err := h.manager.Stop(ctx, sender.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.Rename(ctx, h.workspaceID, target.ID, "Reviewer"); err != nil {
				t.Fatal(err)
			}
			s := service.(*replyWatchService)
			link := &replyTestTransport{target: s, loseFinal: true}
			s.remote.transport = link
			h.manager.SetReplyWatchService(service)
			req, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, "agent:work/ws/reviewer", "question", 3)
			if err != nil {
				t.Fatal(err)
			}
			c := readReplyCollector(t, db, req)
			if err := s.findCollector(ctx, c); err != nil {
				t.Fatal(err)
			}
			if got := readReplyCollector(t, db, req); got.State != store.RemoteReplySending {
				t.Fatalf("early absence: %+v", got)
			}
			w := admitRemoteReplyTest(t, h, db, target, req)
			if err := s.findCollector(ctx, c); err != nil {
				t.Fatal(err)
			}
			c = readReplyCollector(t, db, req)
			if c.RemoteWatchID != w.ID || c.TargetSessionID != target.ID || c.State != store.RemoteReplyWaiting {
				t.Fatalf("binding: %+v", c)
			}
			fireRemoteReplyTest(t, db, s, w, true)
			w, err = db.GetReplyWatch(ctx, w.ID)
			if err != nil || w.State != store.ReplyWatchArmed || w.LastRevision != 1 {
				t.Fatalf("rearm: %+v, %v", w, err)
			}
			fireRemoteReplyTest(t, db, s, w, false)
			cursors := []remoteproto.ReplyCursor{{WatchID: w.ID}}
			page, err := s.PollRemoteReplies(ctx, "cmp:source", cursors)
			if err != nil || len(page.Replies) != 2 || !page.Replies[0].Interim || !page.Replies[1].Final ||
				page.Replies[1].Revision != 2 {
				t.Fatalf("page: %+v, %v", page, err)
			}
			if found, err := s.FindRemoteReply(ctx, "dev:source", req); err != nil || found.Found {
				t.Fatalf("foreign find: %+v, %v", found, err)
			}
			if foreign, err := s.replyPage(
				ctx,
				"cmp:source2",
				cursors,
			); err != nil || len(foreign.Replies) > 0 || len(foreign.Closed) != 1 ||
				foreign.Closed[0].Reason != "not_found" {
				t.Fatalf("foreign page: %+v, %v", foreign, err)
			}
			if err := s.AckRemoteReply(ctx, "dev:source", w.ID, 2); !errors.Is(err, ErrRemoteWatchNotFound) {
				t.Fatalf("foreign ack: %v", err)
			}
			if err := s.AckRemoteReply(ctx, "cmp:source", w.ID, 3); err != nil {
				t.Fatal(err)
			}
			apply := func(p remoteproto.ReplyPage) bool {
				return s.applyReplyPage(ctx, map[string]store.RemoteReplyCollector{w.ID: c}, p, map[string]int64{})
			}
			if apply(remoteproto.ReplyPage{Replies: page.Replies[1:]}) {
				t.Fatal("accepted a gap")
			}
			committed := make(chan store.SessionMessageReceipt, 4)
			db.SetSessionMessageCommitSignal(func(_ string, r store.SessionMessageReceipt) { committed <- r })
			h.manager.busyInput.QueueCap = 1
			if _, _, err := db.EnqueueSessionInput(
				ctx,
				store.SessionInputQueueInsert{
					ID:        "busy",
					SessionID: sender.ID,
					Text:      "busy",
					QueueCap:  1,
					Origin:    []byte(`{"kind":"session","session_id":"peer","workspace_id":"ws","hop":1}`),
				},
			); err != nil {
				t.Fatal(err)
			}
			if apply(page) || len(committed) != 0 || readReplyCollector(t, db, req).LastRevision != 0 {
				t.Fatal("a full queue advanced the collector")
			}
			if _, err := db.CancelSessionInput(ctx, sender.ID, "busy", h.manager.now()); err != nil {
				t.Fatal(err)
			}
			h.manager.busyInput.QueueCap = 4
			if !apply(page) || apply(page) {
				t.Fatal("duplicate delivery or no progress")
			}
			closing := readReplyCollector(t, db, req)
			if closing.State != store.RemoteReplyClosing || closing.LastRevision != 2 || len(committed) != 2 {
				t.Fatalf("closing: %+v, receipts: %d", closing, len(committed))
			}
			for revision := int64(1); revision <= 2; revision++ {
				r := <-committed
				if r.Kind != "answer" ||
					r.ItemID != store.SessionAnswerReceiptID(store.RemoteReplyWatchID("target", w.ID), revision) ||
					r.SenderComputerID != "target" ||
					r.SenderTitle != "Reviewer" {
					t.Fatalf("receipt: %+v", r)
				}
			}
			entries, err := db.ListPendingSessionInputs(ctx, sender.ID)
			if err != nil || len(entries) != 2 {
				t.Fatalf("wakes: %+v, %v", entries, err)
			}
			expected := map[string]bool{
				store.RemoteReplyWakeID("target", w.ID, 1): true,
				store.RemoteReplyWakeID("target", w.ID, 2): false,
			}
			for i := range entries {
				entry := &entries[i]
				var meta acp.PromptSyntheticMeta
				if entry.SyntheticPrompt == nil || json.Unmarshal(entry.SyntheticPrompt.Metadata, &meta) != nil ||
					meta.Hop != 2 ||
					meta.ChildTitle != "Reviewer" ||
					meta.ChildComputerID != "target" {
					t.Fatalf("wake: %+v", entry)
				}
				interim, ok := expected[meta.WakeEventID]
				if !ok {
					t.Fatalf("unexpected remote wake %q", meta.WakeEventID)
				}
				assertRemoteReplyProjection(t, entry, &meta, w.ID, interim)
				requireReplyWakeFacts(t, entry, interim, w.ID)
				delete(expected, meta.WakeEventID)
			}
			recovered, err := NewReplyWatchService(db, h.manager)
			if err != nil {
				t.Fatal(err)
			}
			restart := recovered.(*replyWatchService)
			restart.remote.transport = link
			if err := restart.ackCollector(ctx, closing); err != nil {
				t.Fatal(err)
			}
			if _, err := db.GetRemoteReplyCollector(ctx, req); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("collector after ack: %v", err)
			}
			if rows, err := db.ListRemoteReplyOutbox(ctx, w.ID, 0, 10); err != nil || len(rows) != 0 {
				t.Fatalf("outbox: %+v, %v", rows, err)
			}
			ended, err := restart.replyPage(ctx, "cmp:source", cursors)
			if err != nil || len(ended.Closed) != 1 || ended.Closed[0].Reason != "ended" {
				t.Fatalf("ended watch: %+v, %v", ended, err)
			}
		},
	)
	t.Run("Should find the accepting session by request ID without resolving the current main", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db, service, sender, oldMain := newReplyWatchHarness(t)
		newMain := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), newMain.ID); err != nil {
				t.Error(err)
			}
		})
		s := service.(*replyWatchService)
		s.remote.transport = &replyTestTransport{target: s}
		h.manager.SetReplyWatchService(service)
		requests := make([]string, 2)
		for i, target := range []*Session{oldMain, newMain} {
			address := "agent:" + []string{"one", "two"}[i] + "/ws/reviewer"
			req, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, address, "same", 3)
			if err != nil {
				t.Fatal(err)
			}
			requests[i] = req
			admitRemoteReplyTest(t, h, db, target, req)
		}
		if requests[0] == requests[1] {
			t.Fatal("the profile did not separate the requests")
		}
		// No main lookup exists on the transport. Each Find uses only its durable request ID.
		for i, target := range []*Session{oldMain, newMain} {
			req := requests[i]
			if err := s.findCollector(ctx, readReplyCollector(t, db, req)); err != nil {
				t.Fatal(err)
			}
			if got := readReplyCollector(
				t,
				db,
				req,
			); got.TargetSessionID != target.ID ||
				got.RemoteWatchID != store.ReplyWatchID(target.ID, "msg-"+req) {
				t.Fatalf("wrong accepting session: %+v", got)
			}
		}
	})
	t.Run("Should isolate sender, identity and profile and require five minutes of uncertainty", func(t *testing.T) {
		t.Parallel()
		clock, advance := replyTestClock()
		ctx := t.Context()
		h, db, service, sender, other := newReplyWatchHarness(t, WithNow(clock))
		if err := h.manager.Stop(ctx, sender.ID); err != nil {
			t.Fatal(err)
		}
		s := service.(*replyWatchService)
		s.remote.transport = &replyTestTransport{target: s}
		h.manager.SetReplyWatchService(service)
		begin := func(id, profile string, identity remoteproto.ReplyIdentity) string {
			t.Helper()
			req, err := h.manager.BeginRemoteReply(
				ctx,
				remoteproto.ReplyRoute{Computer: route.Computer, SentAs: identity},
				id,
				"agent:"+profile+"/ws/same",
				"same",
				3,
			)
			if err != nil {
				t.Fatal(err)
			}
			return req
		}
		req := begin(sender.ID, "one", route.SentAs)
		if req != begin(sender.ID, "one", route.SentAs) {
			t.Fatal("retry lost its request ID")
		}
		for _, id := range []string{begin(other.ID, "one", route.SentAs), begin(sender.ID, "two", route.SentAs), begin(sender.ID, "one", remoteproto.ReplyIdentityDevice)} {
			if id == req {
				t.Fatal("different collectors share an ID")
			}
			if err := h.manager.FailRemoteReply(ctx, id, 3); err != nil {
				t.Fatal(err)
			}
		}
		advance(5*time.Minute - time.Second)
		c := readReplyCollector(t, db, req)
		if err := s.findCollector(ctx, c); err != nil {
			t.Fatal(err)
		}
		if len(mustAwaitingReplySignals(t, service, sender.ID, clock())) != 1 {
			t.Fatal("lost the pending signal")
		}
		advance(time.Second)
		if err := s.findCollector(ctx, c); err != nil {
			t.Fatal(err)
		}
		entries, err := db.ListPendingSessionInputs(ctx, sender.ID)
		if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Text, "The message may not have arrived") {
			t.Fatalf("unknown: %+v, %v", entries, err)
		}
		if len(mustAwaitingReplySignals(t, service, sender.ID, clock())) != 0 {
			t.Fatal("unknown still pending")
		}
	})
	t.Run(
		"Should retain an acknowledged interim counter and close a superseded watch without a wake",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			cfg := compozyconfig.DefaultSessionMessagingConfig()
			cfg.ReplyWatchTTL = 0
			h, db, service, sender, target := newReplyWatchHarness(t, WithSessionMessagingConfig(cfg))
			s := service.(*replyWatchService)
			s.remote.transport = &replyTestTransport{target: s}
			h.manager.SetReplyWatchService(service)
			req, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, "session:"+target.ID, "q", 3)
			if err != nil {
				t.Fatal(err)
			}
			w := admitRemoteReplyTest(t, h, db, target, req)
			if err := h.manager.BindRemoteReply(ctx, req, w.ID, target.ID); err != nil {
				t.Fatal(err)
			}
			fireRemoteReplyTest(t, db, s, w, true)
			if err := s.AckRemoteReply(ctx, "cmp:source", w.ID, 1); err != nil {
				t.Fatal(err)
			}
			newer := admitRemoteReplyTest(t, h, db, target, "newer")
			acceptReplyTestWatch(t, h, db, service, newer, "key-newer")
			restart, err := NewReplyWatchService(db, h.manager)
			if err != nil {
				t.Fatal(err)
			}
			page, err := restart.(*replyWatchService).replyPage(
				ctx,
				"cmp:source",
				[]remoteproto.ReplyCursor{{WatchID: w.ID, LastRevision: 1}},
			)
			if err != nil || len(page.Closed) != 1 || page.Closed[0].Reason != "superseded" {
				t.Fatalf("closed: %+v, %v", page, err)
			}
			s.applyReplyPage(
				ctx,
				map[string]store.RemoteReplyCollector{w.ID: readReplyCollector(t, db, req)},
				page,
				map[string]int64{},
			)
			if len(mustAwaitingReplySignals(t, service, sender.ID, h.manager.now())) != 0 {
				t.Fatal("closed watch still pending")
			}
			if entries, err := db.ListPendingSessionInputs(ctx, sender.ID); err != nil || len(entries) > 0 {
				t.Fatalf("closed wake: %+v, %v", entries, err)
			}
		},
	)
}

func readReplyCollector(t *testing.T, db *globaldb.GlobalDB, id string) store.RemoteReplyCollector {
	t.Helper()
	c, err := db.GetRemoteReplyCollector(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func remoteReplyTestAdmission(h *harness, target *Session, request string) store.SessionPromptAdmissionRequest {
	const origin = `{"kind":"session","session_id":"foreign","workspace_id":"ws","computer_id":"source","computer_name":"Source","agent_name":"writer","title_at_send":"Writer","hop":3,"notify_on_complete":true}`
	return store.SessionPromptAdmissionRequest{
		ID:                 "admit-" + request,
		WorkspaceID:        h.workspaceID,
		SessionID:          target.ID,
		MessageID:          "msg-" + request,
		IdempotencyKey:     "key-" + request,
		FingerprintVersion: sessionPromptFingerprintVersion,
		Operation:          store.SessionPromptOperationPrompt,
		RequestFingerprint: "fingerprint",
		Mode:               store.SessionInputQueueModeQueue,
		AuthoredText:       "question",
		TurnID:             "turn-" + request,
		EventID:            "input-" + request,
		Now:                h.manager.now(),
		Origin: []byte(
			origin,
		),
		OriginSenderKey:  "cmp:source/foreign",
		ReplyRequestID:   request,
		RemoteVerifiedAt: time.Now(),
	}
}

func admitRemoteReplyTest(
	t *testing.T,
	h *harness,
	db *globaldb.GlobalDB,
	target *Session,
	request string,
) store.ReplyWatch {
	t.Helper()
	req := remoteReplyTestAdmission(h, target, request)
	if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	w, err := db.GetRemoteReplyWatchByRequest(t.Context(), "cmp:source/", request)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func assertRemoteReplyProjection(
	t *testing.T, entry *store.SessionInputQueueEntry, meta *acp.PromptSyntheticMeta, watch string, interim bool,
) {
	t.Helper()
	event := acp.AgentEvent{
		Type: acp.EventTypeSyntheticReentry, TurnID: entry.TurnID, Text: entry.Text, Synthetic: meta,
	}.WithMessageID(entry.MessageID)
	content, err := transcript.MarshalAgentEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := transcript.ToUIMessages([]store.SessionEvent{{
		ID: entry.ID, SessionID: entry.SessionID, TurnID: entry.TurnID, Sequence: 1, Type: event.Type, Content: content,
	}})
	if err != nil || len(messages) != 1 {
		t.Fatalf("remote messages = %+v, %v", messages, err)
	}
	var projected struct {
		Synthetic struct {
			WatchIDs   []string `json:"reply_watch_ids"`
			WakeID     string   `json:"wake_event_id"`
			ComputerID string   `json:"child_computer_id"`
			Interim    bool     `json:"reply_interim"`
		} `json:"synthetic"`
	}
	if err := json.Unmarshal(messages[0].Metadata, &projected); err != nil {
		t.Fatal(err)
	}
	got := projected.Synthetic
	if !slices.Equal(got.WatchIDs, []string{watch}) || got.WakeID != meta.WakeEventID ||
		got.ComputerID != meta.ChildComputerID ||
		got.Interim != interim {
		t.Errorf("remote projection = %+v, want watch %q, wake %q, interim %t", got, watch, meta.WakeEventID, interim)
	}
}

func fireRemoteReplyTest(t *testing.T, db *globaldb.GlobalDB, s *replyWatchService, w store.ReplyWatch, interim bool) {
	t.Helper()
	result := store.ReplyWatchFire{Outcome: store.ReplyOutcomeCompleted, Text: "answer", ExpectedAfter: w.FollowUpAfter}
	if interim {
		result.InterimWait = "a child"
		result.FollowUpAfter = 8
	}
	if fired, err := db.FireReplyWatch(t.Context(), w.ID, result); err != nil || !fired {
		t.Fatalf("fire: %v, %v", fired, err)
	}
	if err := s.Deliver(t.Context(), w.ID); err != nil {
		t.Fatal(err)
	}
}

type replyTestTransport struct {
	target    *replyWatchService
	loseFinal bool
}

func (l *replyTestTransport) Find(
	ctx context.Context,
	_ remoteproto.ReplyRoute,
	id string,
) (remoteproto.FoundWatch, error) {
	return l.target.FindRemoteReply(ctx, "cmp:source", id)
}

func (l *replyTestTransport) Poll(
	ctx context.Context,
	_ remoteproto.ReplyRoute,
	cursors []remoteproto.ReplyCursor,
) (remoteproto.ReplyPage, error) {
	return l.target.replyPage(ctx, "cmp:source", cursors)
}
func (l *replyTestTransport) Ack(ctx context.Context, _ remoteproto.ReplyRoute, id string, revision int64) error {
	if l.loseFinal && revision == 2 {
		l.loseFinal = false
		return context.DeadlineExceeded
	}
	return l.target.AckRemoteReply(ctx, "cmp:source", id, revision)
}

func TestRemoteReplyRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should collect a device reply after reconnect while its computer has no key", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		h, db, service, sender, _ := newReplyWatchHarness(t)
		if err := h.manager.Stop(ctx, sender.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.SetReplyWatchService(service)
		for _, identity := range []remoteproto.ReplyIdentity{remoteproto.ReplyIdentityDevice, remoteproto.ReplyIdentityComputer} {
			route := remoteproto.ReplyRoute{Computer: "peer", SentAs: identity}
			req, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, "session:receiver", "same", 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.BindRemoteReply(ctx, req, string(identity), "receiver"); err != nil {
				t.Fatal(err)
			}
		}
		if err := service.Close(ctx); err != nil {
			t.Fatal(err)
		}
		link := &reconnectingReplyLink{
			offline:   make(chan struct{}),
			connected: make(chan struct{}),
			polled:    make(chan remoteproto.ReplyIdentity, 4),
			acked:     make(chan string, 1),
		}
		recovered, err := NewReplyWatchService(db, h.manager, WithReplyCollector(link, link))
		if err != nil {
			t.Fatal(err)
		}
		h.manager.SetReplyWatchService(recovered)
		defer func() {
			if err := recovered.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		select {
		case <-link.offline:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if len(link.polled) != 0 {
			t.Fatal("a poll ran offline")
		}
		close(link.connected)
		seen := map[remoteproto.ReplyIdentity]bool{}
		for len(seen) < 2 {
			select {
			case identity := <-link.polled:
				seen[identity] = true
			case <-ctx.Done():
				t.Fatalf("polls: %v", seen)
			}
		}
		select {
		case watch := <-link.acked:
			if watch != "device" {
				t.Fatalf("ack: %s", watch)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if len(mustAwaitingReplySignals(t, recovered, sender.ID, h.manager.now())) != 1 {
			t.Fatal("only the computer must still wait")
		}
		entries, err := db.ListPendingSessionInputs(ctx, sender.ID)
		if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Text, "device answer") {
			t.Fatalf("recovered wakes: %+v, %v", entries, err)
		}
	})

	t.Run("Should refuse a late admission before it can create a remote watch", func(t *testing.T) {
		t.Parallel()
		h, db, _, _, target := newReplyWatchHarness(t)
		req := remoteReplyTestAdmission(h, target, "late")
		req.RemoteVerifiedAt = time.Now().Add(-2*time.Minute - time.Second)
		if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), req); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("late admission: %v", err)
		}
		if _, err := db.GetRemoteReplyWatchByRequest(
			t.Context(),
			"cmp:source/",
			req.ReplyRequestID,
		); !errors.Is(
			err,
			sql.ErrNoRows,
		) {
			t.Fatalf("late watch: %v", err)
		}
	})
	t.Run(
		"Should retain target identity after deletion and continue the counter after an interim acknowledgement",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, db, service, _, target := newReplyWatchHarness(t)
			if _, err := h.manager.Rename(ctx, h.workspaceID, target.ID, "Original"); err != nil {
				t.Fatal(err)
			}
			first := admitRemoteReplyTest(t, h, db, target, "one")
			second := admitRemoteReplyTest(t, h, db, target, "two")
			if _, err := h.manager.Rename(ctx, h.workspaceID, target.ID, "Changed"); err != nil {
				t.Fatal(err)
			}
			s := service.(*replyWatchService)
			fireRemoteReplyTest(t, db, s, first, true)
			if err := s.AckRemoteReply(ctx, "cmp:source", first.ID, 1); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Stop(ctx, target.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Delete(ctx, target.ID); err != nil {
				t.Fatal(err)
			}
			restart, err := NewReplyWatchService(db, h.manager)
			if err != nil {
				t.Fatal(err)
			}
			if err := restart.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			page, err := restart.(*replyWatchService).replyPage(
				ctx,
				"cmp:source",
				[]remoteproto.ReplyCursor{{WatchID: first.ID, LastRevision: 1}, {WatchID: second.ID}},
			)
			if err != nil || len(page.Replies) != 2 {
				t.Fatalf("recovery: %+v, %v", page, err)
			}
			a, b := page.Replies[0], page.Replies[1]
			if a.Revision != 2 || a.Hop != 3 || a.From.Title != "Changed" || b.Revision != 1 ||
				b.From.Title != "Original" ||
				!a.Final ||
				!b.Final {
				t.Fatalf("lost source or revision: %+v", page)
			}
		},
	)
	t.Run("Should retain a remote sender on the answer marker without exposing its private key", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db, _, _, target := newReplyWatchHarness(t)
		w := admitRemoteReplyTest(t, h, db, target, "marker")
		fired, err := db.FireReplyWatch(ctx, w.ID, store.ReplyWatchFire{
			Outcome: store.ReplyOutcomeCompleted,
			Text:    "answer",
			TurnID:  "turn",
			Marker: &store.SessionReplySent{
				WatchID:         w.ID,
				SenderSessionID: w.SenderSessionID,
				TurnID:          "turn",
				AnswerID:        "answer",
			},
		})
		if err != nil || !fired {
			t.Fatalf("fire: %t, %v", fired, err)
		}
		rows, err := db.ListPendingReplyMarkers(ctx, w.ID)
		if err != nil || len(rows) != 1 {
			t.Fatalf("markers: %+v, %v", rows, err)
		}
		var marker store.SessionReplySent
		if err := json.Unmarshal([]byte(rows[0].Content), &marker); err != nil {
			t.Fatal(err)
		}
		if marker.SenderComputerID != "source" || marker.SenderComputerName != "Source" ||
			marker.SenderTitle != "Writer" ||
			marker.SenderAgentName != "writer" ||
			strings.Contains(rows[0].Content, w.SenderKey) {
			t.Fatalf("marker: %+v", marker)
		}
	})
	t.Run("Should keep a newer attempt when a stale Find reports absence", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		clock, advance := replyTestClock()
		h, db, service, sender, _ := newReplyWatchHarness(t, WithNow(clock))
		h.manager.SetReplyWatchService(service)
		s := service.(*replyWatchService)
		s.remote.transport = &replyTestTransport{target: s}
		route := remoteproto.ReplyRoute{Computer: "peer", SentAs: remoteproto.ReplyIdentityDevice}
		begin := func() string {
			t.Helper()
			id, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, "session:peer", "request", 1)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		id := begin()
		stale := readReplyCollector(t, db, id)
		advance(5 * time.Minute)
		if begin() != id {
			t.Fatal("retry changed request ID")
		}
		if err := s.findCollector(ctx, stale); err != nil {
			t.Fatal(err)
		}
		if got := readReplyCollector(t, db, id); got.State != store.RemoteReplySending {
			t.Fatalf("after Find = %+v", got)
		}
		for range 2 {
			if err := h.manager.FailRemoteReply(ctx, id, 1); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.GetRemoteReplyCollector(ctx, id); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("after both refusals = %v", err)
		}
	})
	for _, tc := range []struct {
		name string
		ttl  time.Duration
	}{
		{name: "Should release offline closing collectors at the configured deadline", ttl: time.Hour},
		{name: "Should bound ACK retries after an unlimited watch closes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			clock, advance := replyTestClock()
			cfg := compozyconfig.DefaultSessionMessagingConfig()
			cfg.ReplyWatchTTL = tc.ttl
			h, db, service, sender, _ := newReplyWatchHarness(t, WithNow(clock), WithSessionMessagingConfig(cfg))
			h.manager.SetReplyWatchService(service)
			s := service.(*replyWatchService)
			route := remoteproto.ReplyRoute{Computer: "offline", SentAs: remoteproto.ReplyIdentityDevice}
			begin := func(message string) string {
				t.Helper()
				id, err := h.manager.BeginRemoteReply(ctx, route, sender.ID, "session:peer", message, 1)
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			unbound, bound := begin("unbound"), begin("bound")
			if err := h.manager.BindRemoteReply(ctx, bound, "remote-watch", "peer"); err != nil {
				t.Fatal(err)
			}
			if err := s.closeSenderCollectors(ctx, sender.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.GetRemoteReplyCollector(ctx, unbound); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("unbound = %v", err)
			}
			ttl := tc.ttl
			if ttl == 0 {
				ttl = compozyconfig.DefaultSessionMessagingConfig().ReplyWatchTTL
			}
			advance(ttl - time.Second)
			s.sweepRemoteReplies(ctx)
			if c := readReplyCollector(t, db, bound); c.State != store.RemoteReplyClosing {
				t.Fatalf("before deadline = %+v", c)
			}
			advance(time.Second)
			s.sweepRemoteReplies(ctx)
			if _, err := db.GetRemoteReplyCollector(ctx, bound); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("expired closing = %v", err)
			}
			if entries, err := db.ListPendingSessionInputs(ctx, sender.ID); err != nil || len(entries) != 0 {
				t.Fatalf("closing wakes = %+v, %v", entries, err)
			}
		})
	}
	t.Run("Should expire an offline collector once without a remote acknowledgement", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		clock, advance := replyTestClock()
		cfg := compozyconfig.DefaultSessionMessagingConfig()
		cfg.ReplyWatchTTL = time.Hour
		h, db, service, sender, _ := newReplyWatchHarness(t, WithNow(clock), WithSessionMessagingConfig(cfg))
		if err := h.manager.Stop(ctx, sender.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.SetReplyWatchService(service)
		req, err := h.manager.BeginRemoteReply(
			ctx,
			remoteproto.ReplyRoute{Computer: "offline", SentAs: remoteproto.ReplyIdentityDevice},
			sender.ID,
			"session:peer",
			"question",
			1,
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.BindRemoteReply(ctx, req, "remote-watch", "peer"); err != nil {
			t.Fatal(err)
		}
		advance(time.Hour)
		s := service.(*replyWatchService)
		s.sweepRemoteReplies(ctx)
		s.sweepRemoteReplies(ctx)
		entries, err := db.ListPendingSessionInputs(ctx, sender.ID)
		if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Text, "expired") {
			t.Fatalf("expired: %+v, %v", entries, err)
		}
		if _, err := db.GetRemoteReplyCollector(ctx, req); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("expired collector: %v", err)
		}
	})
}

// The subscription announces one reconnection. The computer identity still lacks its signing key.
type reconnectingReplyLink struct {
	offline, connected chan struct{}
	once               sync.Once
	polled             chan remoteproto.ReplyIdentity
	acked              chan string
}

func (l *reconnectingReplyLink) WatchReplyLinks(ctx context.Context, refresh func()) {
	select {
	case <-ctx.Done():
	case <-l.connected:
		refresh()
	}
}
func (l *reconnectingReplyLink) ReplyLinkLive(context.Context, remoteproto.ComputerID) bool {
	select {
	case <-l.connected:
		return true
	default:
		l.once.Do(func() { close(l.offline) })
		return false
	}
}
func (*reconnectingReplyLink) ReplyComputerName(context.Context, remoteproto.ComputerID) string {
	return "Peer"
}
func (*reconnectingReplyLink) Find(context.Context, remoteproto.ReplyRoute, string) (remoteproto.FoundWatch, error) {
	return remoteproto.FoundWatch{}, errors.New("unexpected find for bound collector")
}

func (l *reconnectingReplyLink) Poll(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	cursors []remoteproto.ReplyCursor,
) (remoteproto.ReplyPage, error) {
	select {
	case l.polled <- route.SentAs:
	case <-ctx.Done():
		return remoteproto.ReplyPage{}, ctx.Err()
	}
	if route.SentAs != remoteproto.ReplyIdentityDevice {
		return remoteproto.ReplyPage{}, errors.New("no signing key")
	}
	if len(cursors) != 1 || cursors[0].WatchID != "device" {
		return remoteproto.ReplyPage{}, errors.New("mixed reply identities")
	}
	return remoteproto.ReplyPage{
		Replies: []remoteproto.RemoteReply{
			{
				WatchID:  "device",
				Revision: 1,
				Hop:      1,
				Final:    true,
				Outcome:  store.ReplyOutcomeCompleted,
				Text:     "device answer",
				From:     remoteproto.ReplySource{SessionID: "receiver"},
			},
		},
	}, nil
}

func (l *reconnectingReplyLink) Ack(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	id string,
	revision int64,
) error {
	if route.SentAs != remoteproto.ReplyIdentityDevice || revision != 1 {
		return errors.New("unexpected acknowledgement")
	}
	select {
	case l.acked <- id:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A remote watch must survive each receipt while the consuming turn is still active.
func TestRemoteReplyInteractions(t *testing.T) {
	t.Parallel()
	t.Run("Should report each open request once and still deliver the final result (UT-015)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db, service, _, target := newReplyWatchHarness(t)
		w := admitRemoteReplyTest(t, h, db, target, "interactions")
		state := &promptTurnDispatchState{turnID: "active-turn", runID: "active-run", generation: 1}
		if err := db.BindReplyWatch(ctx, w.ID, state.turnID, ""); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.publishOrReplaceActivePromptRun(target, state); err != nil {
			t.Fatal(err)
		}
		open := func(id, kind, turn string) {
			t.Helper()
			if _, err := h.manager.createPendingInteraction(ctx, store.PendingInteractionCreate{
				SessionID: target.ID, InteractionID: id, Kind: kind, ProviderRequestID: id,
				Title: "Need input", TurnID: turn, CreatedAt: h.manager.now(),
			}); err != nil {
				t.Fatal(err)
			}
		}
		answer := func(id string) {
			t.Helper()
			if _, err := h.manager.commitTransitionPendingInteraction(
				ctx,
				target.ID,
				store.PendingInteractionTransition{
					InteractionID: id,
					Status:        store.PendingInteractionStatusResolved,
					Resolution:    "allow",
					ResolvedBy:    "operator",
				},
			); err != nil {
				t.Fatal(err)
			}
		}
		s := service.(*replyWatchService)
		poll := func(after int64) []remoteproto.RemoteReply {
			t.Helper()
			page, err := s.replyPage(ctx, "cmp:source", []remoteproto.ReplyCursor{{WatchID: w.ID, LastRevision: after}})
			if err != nil {
				t.Fatal(err)
			}
			return page.Replies
		}
		open("resolved-first", store.PendingInteractionKindPermission, state.turnID)
		answer("resolved-first")
		if got := poll(0); len(got) != 0 {
			t.Fatalf("resolved request caused a wake: %+v", got)
		}
		open("question", store.PendingInteractionKindClarify, "clarify:question")
		for range 2 {
			got := poll(0)
			if len(got) != 1 || !got[0].Interim || got[0].Revision != 1 || !strings.Contains(got[0].Text, "question") {
				t.Fatalf("question before receipt: %+v", got)
			}
		}
		if err := s.AckRemoteReply(ctx, "cmp:source", w.ID, 1); err != nil {
			t.Fatal(err)
		}
		restarted, err := NewReplyWatchService(db, h.manager)
		if err != nil {
			t.Fatal(err)
		}
		s = restarted.(*replyWatchService)
		if got := poll(0); len(got) != 0 {
			t.Fatalf("question repeated after receipt: %+v", got)
		}
		answer("question")
		open("approval", store.PendingInteractionKindPermission, state.turnID)
		if got := poll(
			1,
		); len(got) != 1 || !got[0].Interim || got[0].Revision != 2 ||
			got[0].From.SessionID != target.ID {
			t.Fatalf("approval while the turn is open: %+v", got)
		}
		answer("approval")
		h.manager.clearActivePromptRunForState(target, state)
		fireRemoteReplyTest(t, db, s, w, false)
		got := poll(1)
		if len(got) != 2 || got[0].Revision != 2 || !got[0].Interim || got[1].Revision != 3 || !got[1].Final {
			t.Fatalf("lost receipt and final reply: %+v", got)
		}
	})
}
