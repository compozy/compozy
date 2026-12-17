package sessiondb

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

func recordRewindEvent(t *testing.T, db *SessionDB, event acp.AgentEvent) store.SessionEvent {
	t.Helper()
	event.SessionID = db.owner.SessionID
	row, err := db.RecordPersisted(t.Context(), canonicalStoreEvent(t, event, "coder"))
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func recordRewindPrompt(t *testing.T, db *SessionDB, turn, id, text string) store.SessionEvent {
	t.Helper()
	return recordRewindEvent(t, db, acp.AgentEvent{
		Type: acp.EventTypeUserMessage, TurnID: turn, Text: text,
	}.WithMessageID(id))
}

func rewindRequest(t *testing.T, db *SessionDB, id string) store.ConversationRewindRequest {
	t.Helper()
	ctx := t.Context()
	target, err := db.ConversationRewindTarget(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	events, err := db.Query(ctx, EventQuery{
		Archive: store.EventArchiveUnarchived, BeforeSequence: target.StartSequence,
	})
	if err != nil {
		t.Fatal(err)
	}
	messages, err := transcript.Assemble(events)
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	return store.ConversationRewindRequest{
		MessageID: id, IdempotencyKey: "key-" + id, RequestHash: "hash-" + id,
		ExpectedGeneration: target.Generation, ExpectedMaxSequence: target.MaxSequence,
		TranscriptEpoch: target.Generation + 1, BaselineJSON: string(baseline),
	}
}

func testRepeatedRewind(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-repeated-rewind")
	appendTurn := func(i int) {
		t.Helper()
		id := fmt.Sprintf("m%d", i)
		turn := "turn-" + id
		recordRewindPrompt(t, db, turn, id, "prompt-"+id)
		recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: turn, Text: "reply-" + id})
	}
	for i := 1; i <= 4; i++ {
		appendTurn(i)
	}
	for _, id := range []string{"m3", "m5"} {
		req := rewindRequest(t, db, id)
		req.StoppedActiveTurn = true
		result, err := db.RewindConversation(ctx, req)
		if err != nil || result.DiscardedTurns != 2 || result.DiscardedMessages != 4 || result.ArchivedEventCount != 4 {
			t.Fatalf("rewind %s = %+v, %v", id, result, err)
		}
		if err := db.RewindBarrier(ctx); err != nil {
			t.Fatal(err)
		}
		pending, found, err := db.PendingRewind(ctx)
		if err != nil || !found || pending != result || pending.Finalized || !pending.StoppedActiveTurn {
			t.Fatalf("pending = %+v, %v, %v", pending, found, err)
		}
		if err := db.FinalizeRewind(ctx, req.IdempotencyKey, result.Generation, result.MaxSequence+1); err != nil {
			t.Fatal(err)
		}
		if err := db.FinalizeRewind(ctx, req.IdempotencyKey, result.Generation+1, result.MaxSequence); !errors.Is(err, store.ErrConversationRewindFenceConflict) {
			t.Fatalf("changed final coordinates = %v", err)
		}
		replay, err := db.RewindConversation(ctx, req)
		if err != nil || !replay.Replayed || !replay.Finalized || replay.MaxSequence != result.MaxSequence+1 ||
			replay.Generation != result.Generation || replay.DiscardedTurns != 2 || replay.DiscardedMessages != 4 {
			t.Fatalf("receipt = %+v, %v", replay, err)
		}
		if _, found, err := db.PendingRewind(ctx); err != nil || found {
			t.Fatalf("pending after finalization = %v, %v", found, err)
		}
		state, found, err := db.ConversationRewindState(ctx)
		if err != nil || !found || state.TargetMessageID != id || state.MessagesJSON != req.BaselineJSON ||
			!strings.Contains(state.MessagesJSON, "prompt-m1") || !strings.Contains(state.MessagesJSON, "reply-m2") ||
			strings.Contains(state.MessagesJSON, "prompt-m3") {
			t.Fatalf("baseline = %+v, %v, %v", state, found, err)
		}
		if id == "m3" {
			appendTurn(5)
			appendTurn(6)
		}
	}
	if _, err := db.RewindConversation(ctx, rewindRequest(t, db, "m2")); err != nil {
		t.Fatal(err)
	}
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil || len(page.Entries) != 2 || page.Entries[0].Message.ID != "m1" {
		t.Fatalf("prefix = %+v, %v", page, err)
	}
	archived, err := db.Query(ctx, EventQuery{Archive: store.EventArchiveArchived})
	if err != nil || len(archived) != 10 {
		t.Fatalf("archive = %+v, %v", archived, err)
	}
}

func testRewindTargetErrors(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-target-errors")
	recordRewindPrompt(t, db, "turn", "user", "start")
	recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn", Text: "answer"})
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil || len(page.Entries) != 2 {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if _, err := db.ConversationRewindTarget(ctx, page.Entries[1].Message.ID); !errors.Is(err, store.ErrConversationRewindTargetInvalid) {
		t.Fatalf("assistant target = %v", err)
	}
	if _, err := db.db.ExecContext(ctx, "UPDATE transcript_entries SET complete=0 WHERE message_id='user'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConversationRewindTarget(ctx, "user"); !errors.Is(err, store.ErrConversationRewindTargetInvalid) {
		t.Fatalf("incomplete target = %v", err)
	}
	if _, err := db.db.ExecContext(ctx, "UPDATE transcript_entries SET complete=1 WHERE message_id='user'"); err != nil {
		t.Fatal(err)
	}
	req := rewindRequest(t, db, "user")
	if _, err := db.RewindConversation(ctx, req); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"missing", "user"} {
		if _, err := db.ConversationRewindTarget(ctx, id); !errors.Is(err, store.ErrConversationRewindTargetNotFound) {
			t.Fatalf("absent %s = %v", id, err)
		}
	}
	req.IdempotencyKey = "other"
	if _, err := db.RewindConversation(ctx, req); !errors.Is(err, store.ErrConversationRewindFenceConflict) {
		t.Fatalf("stale request for archived target = %v", err)
	}
}

func testSteerRewind(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-steer")
	recordRewindPrompt(t, db, "turn", "first", "start")
	recordRewindPrompt(t, db, "turn", "batch", "follower")
	call := recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeToolCall, TurnID: "turn", ToolCallID: "late", Title: "Bash"})
	steer := recordRewindPrompt(t, db, "turn", "steer", "change direction")
	result := recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeToolResult, TurnID: "turn", ToolCallID: "late",
		Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"discarded-output"}}`)})
	list, err := db.ListCheckpoints(ctx, "", 0, 10)
	if err != nil || len(list) != 3 || list[0].UnavailableReason != "mid_turn_boundary" ||
		list[1].UnavailableReason != "mid_turn_boundary" || list[2].UnavailableReason == "mid_turn_boundary" {
		t.Fatalf("checkpoints = %+v, %v", list, err)
	}
	impact, err := db.ConversationRewindTarget(ctx, "first")
	if err != nil || impact.DiscardedTurns != 1 || impact.DiscardedMessages != 4 {
		t.Fatalf("impact = %+v, %v", impact, err)
	}
	if _, err := db.ArchiveEvents(ctx, store.EventArchiveRequest{FromSequence: steer.Sequence, ToSequence: result.Sequence}); err == nil {
		t.Fatal("ordinary archive split a tool entry")
	}
	if _, err := db.RewindConversation(ctx, rewindRequest(t, db, "steer")); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenSessionDB(ctx, db.owner, db.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	route, found, err := (projectionSQLResolver{db: reopened.readDB}).ToolEntryIdentity(ctx, "late")
	if err != nil || !found || route.StartSequence != call.Sequence || route.UpdatedSequence != call.Sequence {
		t.Fatalf("tool route = %+v, %v, %v", route, found, err)
	}
	page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil || len(page.Entries) != 3 || page.MaxSequence != call.Sequence {
		t.Fatalf("prefix = %+v, %v", page, err)
	}
	encoded, err := json.Marshal(page.Entries[2].Message)
	if err != nil || !bytes.Contains(encoded, []byte("late")) || bytes.Contains(encoded, []byte("discarded-output")) {
		t.Fatalf("retained call = %s, %v", encoded, err)
	}
	archived, err := reopened.Query(ctx, EventQuery{Archive: store.EventArchiveArchived})
	if err != nil || len(archived) != 2 || !strings.Contains(archived[1].Content, "discarded-output") {
		t.Fatalf("archived output = %+v, %v", archived, err)
	}
}

func testCheckpointSearch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-search")
	for i := 1; i <= 7; i++ {
		id := fmt.Sprintf("message-%d", i)
		prompt := "other"
		if i%2 == 1 && i < 7 {
			prompt = strings.Repeat("prefix ", 200) + "PÁTH_100%"
		}
		recordRewindPrompt(t, db, "turn-"+id, id, prompt)
	}
	first, err := db.ListCheckpoints(ctx, "páth_100%", 0, 2)
	if err != nil || len(first) != 2 || first[0].CheckpointIndex != 5 || first[1].CheckpointIndex != 3 {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	last, err := db.ListCheckpoints(ctx, "páth_100%", first[1].Sequence, 2)
	if err != nil || len(last) != 1 || last[0].CheckpointIndex != 1 || last[0].MessageID != "message-1" {
		t.Fatalf("second page = %+v, %v", last, err)
	}
	empty, err := db.ListCheckpoints(ctx, "message-1", 0, 10)
	if err != nil || len(empty) != 0 {
		t.Fatalf("metadata matched prompt text = %+v, %v", empty, err)
	}
	req := rewindRequest(t, db, "message-3")
	rewind, err := db.RewindConversation(ctx, req)
	if err != nil || rewind.Generation <= req.ExpectedGeneration {
		t.Fatalf("cursor generation = %+v, %v", rewind, err)
	}
	current, err := db.ListCheckpoints(ctx, "páth_100%", 0, 2)
	if err != nil || len(current) != 1 || current[0].MessageID != "message-1" {
		t.Fatalf("remaining = %+v, %v", current, err)
	}
}
