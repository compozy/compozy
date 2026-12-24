package sessiondb

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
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

func testRewindStopImpact(t *testing.T) {
	t.Parallel()
	db := openTestSessionDB(t, "sess-stop-impact")
	recordRewindPrompt(t, db, "turn", "first", "prompt")
	recordRewindEvent(t, db, acp.AgentEvent{Type: events.SessionStopEscalated, TurnID: "turn"})
	assertImpact := func(want int64) {
		t.Helper()
		impact, err := db.ConversationRewindTarget(t.Context(), "first")
		if err != nil || impact.DiscardedTurns != 1 || impact.DiscardedMessages != want {
			t.Fatalf("impact = %+v, %v, want one turn and %d messages", impact, err, want)
		}
	}
	assertImpact(1)
	recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn", Text: "reply"})
	assertImpact(2)
}

// Invariant: a background MCP summary refresh neither moves the conversation fence nor counts as a message.
func testRewindBackgroundMCPImpact(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-mcp-impact")
	recordRewindPrompt(t, db, "turn", "first", "prompt")
	recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "turn", Text: "reply"})
	target := func() store.ConversationRewindTarget {
		t.Helper()
		got, err := db.ConversationRewindTarget(ctx, "first")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := target()
	if before.ConversationMaxSequence != before.MaxSequence || before.DiscardedMessages != 2 {
		t.Fatalf("before = %+v, want an equal fence and two messages", before)
	}
	if err := db.Record(ctx, SessionEvent{
		TurnID: "background", Type: "session.mcp_changed", AgentName: "coder",
		Content: `{"mcp_summary":{"usable":1}}`, Timestamp: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	summary := target()
	if summary.MaxSequence != before.MaxSequence+1 || summary.ConversationMaxSequence != before.MaxSequence ||
		summary.DiscardedMessages != before.DiscardedMessages || summary.DiscardedTurns != before.DiscardedTurns {
		t.Fatalf("after summary = %+v, before = %+v", summary, before)
	}
	recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "later", Text: "later reply"})
	later := target()
	if later.ConversationMaxSequence != later.MaxSequence || later.DiscardedMessages != before.DiscardedMessages+1 {
		t.Fatalf("after conversation content = %+v, want the fence and count to move", later)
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
		if err := db.FinalizeRewind(
			ctx,
			req.IdempotencyKey,
			result.Generation+1,
			result.MaxSequence,
		); !errors.Is(
			err,
			store.ErrConversationRewindFenceConflict,
		) {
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
			anchor, err := db.TranscriptUserAnchor(ctx, "m5")
			if err != nil || anchor.TurnID != "turn-m5" || anchor.StartSequence <= result.ArchivedToSequence {
				t.Fatalf("anchor after archive = %+v, %v", anchor, err)
			}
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
	if _, err := db.ConversationRewindTarget(
		ctx,
		page.Entries[1].Message.ID,
	); !errors.Is(
		err,
		store.ErrConversationRewindTargetInvalid,
	) {
		t.Fatalf("assistant target = %v", err)
	}
	if _, err := db.db.ExecContext(
		ctx,
		"UPDATE transcript_entries SET complete=0 WHERE message_id='user'",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConversationRewindTarget(ctx, "user"); !errors.Is(err, store.ErrConversationRewindTargetInvalid) {
		t.Fatalf("incomplete target = %v", err)
	}
	if _, err := db.db.ExecContext(
		ctx,
		"UPDATE transcript_entries SET complete=1 WHERE message_id='user'",
	); err != nil {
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
	retainedInput := strings.Repeat("long input ", 200)
	recordRewindPrompt(t, db, "turn", "first", "start")
	recordRewindPrompt(t, db, "turn", "batch", "follower")
	call := recordRewindEvent(
		t,
		db,
		acp.AgentEvent{
			Type: acp.EventTypeToolCall, TurnID: "turn", ToolCallID: "late", Title: "Bash",
			Raw: json.RawMessage(`{"rawInput":{"command":"` + retainedInput + `"}}`),
		},
	)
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
	if _, err := db.ArchiveEvents(
		ctx,
		store.EventArchiveRequest{FromSequence: steer.Sequence, ToSequence: result.Sequence},
	); err == nil || !strings.Contains(err.Error(), "archive range cuts an incomplete transcript entry") {
		t.Fatalf("ordinary archive at a crossing tool entry = %v", err)
	}
	// A rewind while no blob is readable must keep the references, not the notices of the reader.
	const toggleDamage = `UPDATE content_blobs SET encoding = -1 - encoding`
	if _, err := db.db.ExecContext(ctx, toggleDamage); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RewindConversation(ctx, rewindRequest(t, db, "steer")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, toggleDamage); err != nil {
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
	if err != nil || !bytes.Contains(encoded, []byte("late")) || !bytes.Contains(encoded, []byte(retainedInput)) ||
		bytes.Contains(encoded, []byte("discarded-output")) {
		t.Fatalf("retained call = %s, %v", encoded, err)
	}
	archived, err := reopened.Query(ctx, EventQuery{Archive: store.EventArchiveArchived})
	if err != nil || len(archived) != 2 || !strings.Contains(archived[1].Content, "discarded-output") {
		t.Fatalf("archived output = %+v, %v", archived, err)
	}
}

func testRewindReplyMarkers(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-reply-rewind")
	var markers []store.SessionEvent
	for _, turn := range []string{"first", "second", "cut"} {
		recordRewindPrompt(t, db, turn, turn, "question")
		answer := recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: turn, Text: turn})
		recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeDone, TurnID: turn})
		payload, err := json.Marshal(store.SessionReplySent{
			AnswerID: answer.ID, TurnID: turn, WatchID: "watch-" + turn, SenderSessionID: "sender",
			MessageID: turn, Outcome: store.ReplyOutcomeCompleted,
		})
		if err != nil {
			t.Fatal(err)
		}
		markers = append(markers, store.SessionEvent{
			ID: "marker-" + turn, TurnID: turn, Type: store.SessionReplySentEvent, Content: string(payload),
			AgentName: "daemon", Timestamp: time.Now().UTC(),
		})
	}
	for _, marker := range markers {
		if _, inserted, err := db.AppendEventIfAbsent(ctx, marker); err != nil || !inserted {
			t.Fatalf("append marker = %v, %v", inserted, err)
		}
	}
	if _, err := db.RewindConversation(ctx, rewindRequest(t, db, "cut")); err != nil {
		t.Fatal(err)
	}
	page, err := db.TranscriptPage(ctx, transcript.PageQuery{})
	if err != nil || len(page.Entries) != 4 {
		t.Fatalf("retained transcript = %+v, %v", page, err)
	}
	for i, marker := range markers[:2] {
		replies := page.Entries[2*i+1].Message.SentReplies
		if len(replies) != 1 || replies[0].TurnID != marker.TurnID {
			t.Fatalf("retained marker for %s = %+v", marker.TurnID, replies)
		}
		if _, inserted, err := db.AppendEventIfAbsent(ctx, marker); err != nil || inserted {
			t.Fatalf("retained marker replay = %v, %v", inserted, err)
		}
	}
	for _, id := range []string{"marker-cut", "never-committed"} {
		stale := markers[2]
		stale.ID = id
		if _, _, err := db.AppendEventIfAbsent(ctx, stale); !errors.Is(err, store.ErrReplyAnswerGone) {
			t.Fatalf("discarded marker %s = %v", id, err)
		}
	}
	active, err := db.Query(ctx, EventQuery{Type: store.SessionReplySentEvent, Archive: store.EventArchiveUnarchived})
	if err != nil || len(active) != 2 {
		t.Fatalf("active markers = %+v, %v", active, err)
	}
}

func testRetainedToolOwner(t *testing.T) {
	t.Parallel()
	db := openTestSessionDB(t, "sess-reused-tool")
	recordRewindPrompt(t, db, "a", "first", "first")
	call := func(turn, key string) store.SessionEvent {
		t.Helper()
		return recordRewindEvent(t, db, acp.AgentEvent{
			Type: acp.EventTypeToolCall, TurnID: turn, ToolCallID: key, Title: "Bash",
		})
	}
	call("a", "reused")
	call("a", "late")
	recordRewindPrompt(t, db, "b", "second", "second")
	newOwner := call("b", "reused")
	recordRewindPrompt(t, db, "c", "cut", "cut")
	recordRewindEvent(t, db, acp.AgentEvent{
		Type: acp.EventTypeToolResult, TurnID: "a", ToolCallID: "late",
		Raw: json.RawMessage(`{"status":"completed"}`),
	})
	if _, err := db.RewindConversation(t.Context(), rewindRequest(t, db, "cut")); err != nil {
		t.Fatal(err)
	}
	route, found, err := (projectionSQLResolver{db: db.readDB}).ToolEntryIdentity(t.Context(), "reused")
	if err != nil || !found || route.StartSequence != newOwner.Sequence {
		t.Fatalf("retained tool owner = %+v, found=%t, err=%v", route, found, err)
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
	reader, err := OpenSessionDBReadOnly(ctx, db.owner, db.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reader.Close(testutil.Context(t)); err != nil {
			t.Error(err)
		}
	})
	matches, err := reader.ListCheckpoints(ctx, "PáTh_100%", 0, 2)
	if err != nil || len(matches) != 1 || matches[0].MessageID != "message-1" {
		t.Fatalf("read-only Unicode search = %+v, %v", matches, err)
	}
}

func saveTestCheckpoint(t *testing.T, db *SessionDB, id string, at time.Time) store.SessionCheckpoint {
	t.Helper()
	turn := "turn-" + id
	event := recordRewindPrompt(t, db, turn, id, "prompt-"+id)
	cp := store.SessionCheckpoint{
		MessageID: id, TurnID: turn, Sequence: event.Sequence, CheckoutRoot: "/project", HeadSHA: "head",
		FileState: "ready", BaselineTreeOID: "shared-tree", BaselineRef: "refs/" + id + "/baseline",
		SkippedPathsJSON: `["cache"]`, BaselineIgnoreRulesJSON: `["*.log"]`,
		CreatedAt: at, UpdatedAt: at,
	}
	if err := db.SaveCheckpoint(t.Context(), cp); err != nil {
		t.Fatal(err)
	}
	cp.AfterTreeOID = "after"
	cp.AfterRef = "refs/" + id + "/after"
	cp.FilesChanged, cp.Insertions, cp.Deletions = 1, 7, 3
	cp.ChangedFilesJSON = `[{"path":"file.go"}]`
	cp.UpdatedAt = at.Add(time.Second)
	if err := db.SaveCheckpoint(t.Context(), cp); err != nil {
		t.Fatal(err)
	}
	return cp
}

func testCheckpointLifecycle(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-checkpoint-prune")
	var repo store.CheckpointRepository = db
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	recordRewindEvent(t, db, acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "legacy"}.
		WithMessageID("attachment").WithAttachments([]acp.EventAttachment{{
		ID: "file-1", Name: "image.png", MIMEType: "image/png", Kind: "image", Bytes: 12,
	}}))
	legacy, found, err := repo.CheckpointForTurn(ctx, "legacy")
	if err != nil || !found || legacy.FileState != "unavailable" || legacy.AttachmentCount != 1 ||
		legacy.DraftText != "" || legacy.CheckpointIndex != 1 {
		t.Fatalf("attachment = %+v, %v, %v", legacy, found, err)
	}
	first := saveTestCheckpoint(t, db, "one", at)
	second := saveTestCheckpoint(t, db, "two", at.Add(time.Hour))
	third := saveTestCheckpoint(t, db, "three", at.Add(2*time.Hour))
	recordRewindPrompt(t, db, third.TurnID, "steer", "steer")
	current, found, err := repo.CheckpointForTurn(ctx, third.TurnID)
	if err != nil || !found || current.MessageID != third.MessageID ||
		current.BaselineIgnoreRulesJSON != third.BaselineIgnoreRulesJSON ||
		current.SkippedPathsJSON != third.SkippedPathsJSON ||
		current.ChangedFilesJSON != third.ChangedFilesJSON ||
		current.CreatedAt != third.CreatedAt ||
		current.UpdatedAt != third.UpdatedAt ||
		current.FilesChanged != 1 ||
		current.Insertions != 7 ||
		current.Deletions != 3 ||
		current.AfterRef != third.AfterRef {
		t.Fatalf("turn checkpoint = %+v, %v, %v", current, found, err)
	}
	follower, found, err := repo.Checkpoint(ctx, "steer")
	if err != nil || !found || follower.FileState != "unavailable" ||
		follower.UnavailableReason != "mid_turn_boundary" {
		t.Fatalf("steer = %+v, %v, %v", follower, found, err)
	}
	if err := repo.SaveCheckpoint(ctx, follower); !errors.Is(err, store.ErrConversationRewindFenceConflict) {
		t.Fatalf("save follower = %v", err)
	}
	pruned, err := repo.PruneCheckpoints(ctx, time.Time{}, 2)
	if err != nil || len(pruned) != 1 || pruned[0] != first {
		t.Fatalf("cap = %+v, %v", pruned, err)
	}
	if err := repo.SaveCheckpoint(ctx, first); !errors.Is(err, store.ErrConversationRewindFenceConflict) {
		t.Fatalf("late checkpoint update = %v", err)
	}
	pruned, err = repo.PruneCheckpoints(ctx, third.CreatedAt, 10)
	if err != nil || len(pruned) != 1 || pruned[0] != second {
		t.Fatalf("expiry = %+v, %v", pruned, err)
	}
	page, err := repo.ListCheckpoints(ctx, "", third.Sequence, 3)
	if err != nil || len(page) != 3 || page[0].FileState != "pruned" || page[1].FileState != "pruned" ||
		page[0].FilesChanged != 1 || page[0].AfterRef != "" || page[2].MessageID != "attachment" {
		t.Fatalf("older targets = %+v, %v", page, err)
	}
	refs, err := repo.CheckpointRefs(ctx)
	if err != nil || len(refs) != 1 || refs[0] != third {
		t.Fatalf("remaining refs = %+v, %v", refs, err)
	}
	if err := db.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	refs, err = repo.CheckpointRefs(ctx)
	if err != nil || len(refs) != 0 {
		t.Fatalf("refs after clear = %+v, %v", refs, err)
	}
	if _, found, err := repo.Checkpoint(ctx, third.MessageID); err != nil || found {
		t.Fatalf("cleared checkpoint = %v, %v", found, err)
	}
}

func testCheckpointRewind(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestSessionDB(t, "sess-checkpoint-rewind")
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cp := saveTestCheckpoint(t, db, "discard", at)
	req := rewindRequest(t, db, cp.MessageID)
	req.FilesRestored = true
	req.RestorePlanDigest = "plan"
	req.RestoredFilesJSON = "["
	if _, err := db.RewindConversation(ctx, req); err == nil {
		t.Fatal("invalid receipt committed")
	}
	if current, found, err := db.Checkpoint(ctx, cp.MessageID); err != nil || !found || current.FileState != "ready" {
		t.Fatalf("checkpoint after failed cut = %+v, %v, %v", current, found, err)
	}
	req.RestoredFilesJSON = `["file.go"]`
	if _, err := db.RewindConversation(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, found, err := db.Checkpoint(ctx, cp.MessageID); err != nil || found {
		t.Fatalf("discarded checkpoint = %v, %v", found, err)
	}
	refs, err := db.CheckpointRefs(ctx)
	if err != nil || len(refs) != 1 || !refs[0].Rewound || refs[0].BaselineRef != cp.BaselineRef {
		t.Fatalf("pending cleanup = %+v, %v", refs, err)
	}
	if err := db.SaveCheckpoint(ctx, cp); !errors.Is(err, store.ErrConversationRewindFenceConflict) {
		t.Fatalf("save after cut = %v", err)
	}
	receipt, found, err := db.ConversationRewindReceipt(ctx, req.IdempotencyKey, req.RequestHash)
	if err != nil || !found || !receipt.FilesRestored || receipt.RestorePlanDigest != req.RestorePlanDigest ||
		receipt.RestoredFilesJSON != req.RestoredFilesJSON {
		t.Fatalf("receipt = %+v, %v, %v", receipt, found, err)
	}
	recordRewindPrompt(t, db, "fresh", cp.MessageID, "next")
	current, found, err := db.CheckpointForTurn(ctx, "fresh")
	if err != nil || !found || current.MessageID == cp.MessageID || current.FileState != "unavailable" {
		t.Fatalf("reused prompt id = %+v, %v, %v", current, found, err)
	}
	released, err := db.PruneCheckpoints(ctx, time.Time{}, 10)
	if err != nil || len(released) != 1 || released[0] != refs[0] {
		t.Fatalf("rewound refs = %+v, %v", released, err)
	}
}
