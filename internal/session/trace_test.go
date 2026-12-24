package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

// traceRow is one stored event of a trace fixture.
type traceRow struct {
	turn    string
	kind    string
	at      time.Duration
	content map[string]any
}

type traceFixture struct {
	h       *harness
	session *Session
	db      *sessiondb.SessionDB
}

var traceStart = time.Date(2026, 12, 23, 14, 2, 10, 0, time.UTC)

func newTraceFixture(t *testing.T) traceFixture {
	t.Helper()
	h := newHarness(t)
	session := createTraceSession(t, h)
	db, ok := session.recorderHandle().(*sessiondb.SessionDB)
	if !ok {
		t.Fatal("missing session database")
	}
	return traceFixture{h: h, session: session, db: db}
}

// record stores the events and returns their sequences.
func (f traceFixture) record(t *testing.T, rows ...traceRow) []int64 {
	t.Helper()
	batch := make([]store.SessionEvent, 0, len(rows))
	for _, row := range rows {
		content := map[string]any{
			"schema": transcript.CanonicalSchema, "type": row.kind, "turn_id": row.turn,
			"timestamp": traceStart.Add(row.at),
		}
		maps.Copy(content, row.content)
		raw, err := json.Marshal(content)
		if err != nil {
			t.Fatal(err)
		}
		batch = append(batch, store.SessionEvent{
			TurnID: row.turn, Type: row.kind, AgentName: "coder",
			Content: string(raw), Timestamp: traceStart.Add(row.at),
		})
	}
	stored, err := f.db.RecordPersistedBatch(t.Context(), batch)
	if err != nil {
		t.Fatal(err)
	}
	sequences := make([]int64, len(stored))
	for index := range stored {
		sequences[index] = stored[index].Sequence
	}
	return sequences
}

func (f traceFixture) read(t *testing.T, query transcript.TraceQuery) transcript.TracePage {
	t.Helper()
	query.SessionID = f.session.ID
	page, err := f.h.manager.SessionTrace(t.Context(), query)
	if err != nil {
		t.Fatalf("SessionTrace(%+v) error = %v", query, err)
	}
	return page
}

// runTurn makes a turn the active turn of the session until the test ends.
func (f traceFixture) runTurn(t *testing.T, turn string) {
	t.Helper()
	set := func(value string) {
		f.session.mu.Lock()
		defer f.session.mu.Unlock()
		f.session.currentTurnID = value
	}
	set(turn)
	t.Cleanup(func() { set("") })
}

func traceUserRow(turn string) traceRow {
	return traceRow{turn: turn, kind: acp.EventTypeUserMessage, content: map[string]any{"text": "work"}}
}

func traceCallRow(turn, id string) traceRow {
	return traceRow{turn: turn, kind: acp.EventTypeToolCall, at: time.Second, content: map[string]any{
		"tool_call_id": id, "title": "Bash", "tool_name": "Bash", "tool_category": "execute",
	}}
}

func traceResultRow(turn, id, output string) traceRow {
	return traceRow{turn: turn, kind: acp.EventTypeToolResult, at: 2 * time.Second, content: map[string]any{
		"tool_call_id": id, "tool_result": map[string]any{"content": output},
	}}
}

func traceDoneRow(turn string, reason acp.PromptStopReason) traceRow {
	return traceRow{turn: turn, kind: acp.EventTypeDone, at: time.Minute, content: map[string]any{
		"prompt_stop_reason": reason,
	}}
}

func traceCalls(page transcript.TracePage) []transcript.TraceCall {
	var calls []transcript.TraceCall
	for _, turn := range page.Turns {
		calls = append(calls, turn.Calls...)
	}
	return calls
}

// mergeTrace applies a page as a client does: the higher changed sequence wins.
func mergeTrace(known map[string]transcript.TraceCall, page transcript.TracePage) {
	for _, call := range traceCalls(page) {
		if old, ok := known[call.ID]; !ok || call.ChangedSequence > old.ChangedSequence {
			known[call.ID] = call
		}
	}
}

func TestSessionTrace(t *testing.T) {
	t.Parallel()

	t.Run("Should return the turn with its calls, times and tokens [UT-030]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		f.record(t, traceUserRow("turn-6"), traceDoneRow("turn-6", acp.PromptStopReasonEndTurn))
		seq := f.record(t,
			traceRow{turn: "turn-7", kind: acp.EventTypeUserMessage, content: map[string]any{"text": "work"}},
			traceRow{turn: "turn-7", kind: acp.EventTypeToolCall, at: 8 * time.Second, content: map[string]any{
				"tool_call_id": "toolu_01", "tool_name": "Edit", "canonical_tool_id": "Edit", "tool_category": "edit",
				"tool_target": "internal/stream/stream.go", "tool_identity_strength": 3,
				"tool_input": map[string]any{"file_path": "internal/stream/stream.go", "new_string": "private input"},
			}},
			traceRow{turn: "turn-7", kind: acp.EventTypeToolResult, at: 9 * time.Second, content: map[string]any{
				"tool_call_id": "toolu_01", "tool_result": map[string]any{"content": "private output"},
			}},
			traceRow{turn: "turn-7", kind: acp.EventTypeToolCall, at: 10 * time.Second, content: map[string]any{
				"tool_call_id":           "toolu_02",
				"tool_name":              "Bash",
				"canonical_tool_id":      "Bash",
				"tool_category":          "execute",
				"tool_identity_strength": 3,
				"tool_input":             map[string]any{"command": "go test ./internal/stream"},
			}},
			traceRow{turn: "turn-7", kind: acp.EventTypeToolResult, at: 48 * time.Second, content: map[string]any{
				"tool_call_id": "toolu_02", "tool_error": true,
				"tool_result": map[string]any{"content": "private output", "error": "exit status 1"},
			}},
			traceRow{turn: "turn-7", kind: acp.EventTypeDone, at: 52 * time.Second, content: map[string]any{
				"prompt_stop_reason": acp.PromptStopReasonEndTurn, "usage": map[string]any{"TotalTokens": 18422},
			}},
		)

		page := f.read(t, transcript.TraceQuery{Limit: 2})
		if page.NextBefore == "" || page.NextAfter == "" {
			t.Fatalf("cursors = %q, %q, want both", page.NextBefore, page.NextAfter)
		}
		page.NextBefore, page.NextAfter = "", ""
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`{"session_id":%q,"has_more":false,"turns":[{
			"turn_id":"turn-7","sequence":%d,"changed_sequence":%d,
			"started_at":"2026-12-23T14:02:10Z","ended_at":"2026-12-23T14:03:02Z",
			"end_reason":"end_turn","tokens":18422,"calls":[
			{"id":"toolu_01","sequence":%d,"changed_sequence":%d,"tool":"Edit","kind":"edit",
			 "target":"internal/stream/stream.go","status":"done",
			 "started_at":"2026-12-23T14:02:18Z","ended_at":"2026-12-23T14:02:19Z"},
			{"id":"toolu_02","sequence":%d,"changed_sequence":%d,"tool":"Bash","kind":"run",
			 "target":"go test ./internal/stream","status":"failed","error":"exit status 1",
			 "started_at":"2026-12-23T14:02:20Z","ended_at":"2026-12-23T14:02:58Z"}]}]}`,
			f.session.ID, seq[0], seq[5], seq[1], seq[2], seq[3], seq[4])
		var gotBody, wantBody any
		if err := errors.Join(json.Unmarshal(raw, &gotBody), json.Unmarshal([]byte(want), &wantBody)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(gotBody, wantBody) {
			t.Fatalf("page = %s\nwant %s", raw, want)
		}
	})

	t.Run("Should page a turn that has more calls than one page [UT-031]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		rows := []traceRow{traceUserRow("turn")}
		for index := range 1001 {
			rows = append(rows, traceCallRow("turn", fmt.Sprintf("call-%04d", index)))
		}
		f.record(t, append(rows, traceDoneRow("turn", acp.PromptStopReasonEndTurn))...)

		newest := f.read(t, transcript.TraceQuery{Limit: transcript.MaxTraceLimit})
		calls := traceCalls(newest)
		if len(newest.Turns) != 1 || len(calls) != 1000 || calls[0].ID != "call-0001" ||
			calls[999].ID != "call-1000" || newest.NextBefore == "" {
			t.Fatalf("newest page = %d turns, %d calls, next_before %q",
				len(newest.Turns), len(calls), newest.NextBefore)
		}
		oldest := f.read(t, transcript.TraceQuery{Limit: transcript.MaxTraceLimit, Before: newest.NextBefore})
		calls = traceCalls(oldest)
		if len(oldest.Turns) != 1 || len(calls) != 1 || calls[0].ID != "call-0000" || oldest.NextBefore != "" {
			t.Fatalf("oldest page = %+v", oldest)
		}
		newest.Turns[0].Calls, oldest.Turns[0].Calls = nil, nil
		if !reflect.DeepEqual(newest.Turns[0], oldest.Turns[0]) {
			t.Fatalf("turn = %+v, want %+v", oldest.Turns[0], newest.Turns[0])
		}
	})

	t.Run("Should count a turn without a call as one unit [UT-031]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		var rows []traceRow
		for index := range 30 {
			turn := fmt.Sprintf("turn-%02d", index)
			rows = append(rows, traceUserRow(turn), traceDoneRow(turn, acp.PromptStopReasonEndTurn))
		}
		f.record(t, rows...)

		seen := make(map[string]bool)
		query := transcript.TraceQuery{Limit: 10}
		for number := range 3 {
			page := f.read(t, query)
			if len(page.Turns) != 10 || (page.NextBefore == "") != (number == 2) {
				t.Fatalf("page %d = %d turns, next_before %q", number, len(page.Turns), page.NextBefore)
			}
			for _, turn := range page.Turns {
				seen[turn.TurnID] = true
			}
			query.Before = page.NextBefore
		}
		if len(seen) != 30 {
			t.Fatalf("turns = %d, want 30", len(seen))
		}
	})

	t.Run("Should give the state of a call without a result [UT-032]", func(t *testing.T) {
		t.Parallel()
		turnEnd := traceStart.Add(time.Minute)
		for _, tc := range []struct {
			name   string
			active bool
			last   []traceRow
			status transcript.TraceStatus
			end    *time.Time
		}{
			{
				name:   "Should stop with an interrupted turn",
				last:   []traceRow{{turn: "turn", kind: eventspkg.SessionRestartInterrupted, at: time.Minute}},
				status: transcript.TraceStatusStopped, end: &turnEnd,
			},
			{
				name:   "Should stop with a cancelled turn",
				last:   []traceRow{traceDoneRow("turn", acp.PromptStopReasonCancelled)},
				status: transcript.TraceStatusStopped, end: &turnEnd,
			},
			{
				name: "Should stop with a failed turn",
				last: []traceRow{{
					turn: "turn", kind: acp.EventTypeError, at: time.Minute, content: map[string]any{"error": "failed"},
				}},
				status: transcript.TraceStatusStopped, end: &turnEnd,
			},
			{name: "Should run with the turn", active: true, status: transcript.TraceStatusRunning},
			{
				name:   "Should be unknown after a normal end",
				last:   []traceRow{traceDoneRow("turn", acp.PromptStopReasonEndTurn)},
				status: transcript.TraceStatusUnknown,
			},
			{
				name: "Should continue in the background after an async result",
				last: []traceRow{{
					turn: "turn", kind: acp.EventTypeToolResult, at: 2 * time.Second,
					content: map[string]any{"tool_call_id": "call", "provider_tool_async": true},
				}, traceDoneRow("turn", acp.PromptStopReasonEndTurn)},
				status: transcript.TraceStatusBackground,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				f := newTraceFixture(t)
				f.record(t, append([]traceRow{traceUserRow("turn"), traceCallRow("turn", "call")}, tc.last...)...)
				if tc.active {
					f.runTurn(t, "turn")
				}
				calls := traceCalls(f.read(t, transcript.TraceQuery{Limit: 10}))
				if len(calls) != 1 || calls[0].Status != tc.status || !reflect.DeepEqual(calls[0].EndedAt, tc.end) {
					t.Fatalf("calls = %+v, want status %s and end %v", calls, tc.status, tc.end)
				}
			})
		}
	})

	t.Run("Should name the field of a query that is not valid [UT-033]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		f.record(t, traceUserRow("turn-1"), traceCallRow("turn-1", "one"), traceCallRow("turn-1", "two"))
		page := f.read(t, transcript.TraceQuery{Limit: 1})
		for _, tc := range []struct {
			name  string
			query transcript.TraceQuery
			field string
		}{
			{"Should refuse a limit of zero", transcript.TraceQuery{}, "limit"},
			{"Should refuse a limit over the maximum", transcript.TraceQuery{Limit: 1001}, "limit"},
			{
				"Should refuse since after until",
				transcript.TraceQuery{Limit: 1, Since: traceStart.Add(time.Second), Until: traceStart}, "since",
			},
			{
				"Should refuse both cursors",
				transcript.TraceQuery{Limit: 1, Before: page.NextBefore, After: page.NextAfter}, "after",
			},
			{"Should refuse an unknown before", transcript.TraceQuery{Limit: 1, Before: "tr1.wrong"}, "before"},
			{
				"Should refuse the cursor of the other direction",
				transcript.TraceQuery{Limit: 1, After: page.NextBefore}, "after",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				tc.query.SessionID = f.session.ID
				_, err := f.h.manager.SessionTrace(t.Context(), tc.query)
				invalid, ok := errors.AsType[*transcript.TraceInputError](err)
				if !ok || invalid.Field != tc.field || invalid.Message == "" {
					t.Fatalf("SessionTrace() error = %#v, want field %q", err, tc.field)
				}
			})
		}
	})

	t.Run("Should redact and cut the target of a call [UT-034]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		const secret = "sk-ant-api03-abcdefghijklmnopqrstuv"
		target := func(id, value string) traceRow {
			row := traceCallRow("turn", id)
			row.content["tool_target"] = value
			return row
		}
		f.record(t, traceUserRow("turn"), target("secret", "deploy "+secret), target("long", strings.Repeat("é", 300)))
		calls := traceCalls(f.read(t, transcript.TraceQuery{Limit: 10}))
		if len(calls) != 2 {
			t.Fatalf("calls = %+v, want two", calls)
		}
		if !strings.HasPrefix(calls[0].Target, "deploy ") || strings.Contains(calls[0].Target, secret) {
			t.Fatalf("target = %q, want the secret redacted", calls[0].Target)
		}
		if calls[1].Target != strings.Repeat("é", 200) {
			t.Fatalf("target has %d characters, want 200", len([]rune(calls[1].Target)))
		}
	})

	t.Run("Should keep a late result with the turn that announced the call [UT-035]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		first := f.record(t, traceUserRow("turn-1"), traceCallRow("turn-1", "late"),
			traceDoneRow("turn-1", acp.PromptStopReasonEndTurn))
		f.record(t, traceUserRow("turn-2"), traceDoneRow("turn-2", acp.PromptStopReasonEndTurn))
		last := f.record(t, traceUserRow("turn-3"),
			traceRow{turn: "turn-3", kind: acp.EventTypeToolCall, content: map[string]any{
				"tool_call_id": "late", "status": "in_progress",
			}},
			traceRow{turn: "turn-3", kind: acp.EventTypeToolResult, content: map[string]any{
				"tool_call_id": "late", "tool_error": true, "tool_result": map[string]any{"error": "exit status 2"},
			}},
		)
		page := f.read(t, transcript.TraceQuery{Limit: 10})
		if len(page.Turns) != 3 || len(page.Turns[0].Calls) != 1 || len(traceCalls(page)) != 1 {
			t.Fatalf("page = %+v, want three turns with one call in the first", page)
		}
		call := page.Turns[0].Calls[0]
		if page.Turns[0].TurnID != "turn-1" || call.Sequence != first[1] || call.ChangedSequence != last[2] ||
			call.Status != transcript.TraceStatusFailed || call.Error != "exit status 2" || call.Tool != "Bash" {
			t.Fatalf("call = %+v in %s", call, page.Turns[0].TurnID)
		}
	})
}

func TestSessionTraceChanges(t *testing.T) {
	t.Parallel()

	t.Run("Should give each newest state through pages and changes [IT-022]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		callID := func(turn, index int) string { return fmt.Sprintf("call-%d-%03d", turn, index) }
		for turn := range 3 {
			name := fmt.Sprintf("turn-%d", turn)
			rows := []traceRow{traceUserRow(name)}
			for index := range 100 {
				rows = append(rows, traceCallRow(name, callID(turn, index)))
			}
			f.record(t, append(rows, traceDoneRow(name, acp.PromptStopReasonEndTurn))...)
		}
		results := func(turn, from, to int, output string) {
			t.Helper()
			rows := make([]traceRow, 0, to-from)
			for index := from; index < to; index++ {
				rows = append(rows, traceResultRow("late", callID(turn, index), output))
			}
			f.record(t, rows...)
		}

		known := make(map[string]transcript.TraceCall)
		first := f.read(t, transcript.TraceQuery{Limit: 100})
		mergeTrace(known, first)
		results(2, 0, 100, "first")
		second := f.read(t, transcript.TraceQuery{Limit: 100, Before: first.NextBefore})
		third := f.read(t, transcript.TraceQuery{Limit: 100, Before: second.NextBefore})
		mergeTrace(known, second)
		mergeTrace(known, third)
		if len(known) != 300 || third.NextBefore != "" {
			t.Fatalf("pages = %d calls, next_before %q, want 300 and the end", len(known), third.NextBefore)
		}
		delta := f.read(t, transcript.TraceQuery{Limit: 100, After: first.NextAfter})
		if got := len(traceCalls(delta)); got != 100 || delta.HasMore {
			t.Fatalf("late results = %d, has_more %t, want 100 in one answer", got, delta.HasMore)
		}
		mergeTrace(known, delta)

		results(0, 0, 100, "first")
		results(1, 0, 100, "first")
		results(2, 0, 50, "second")
		after := delta.NextAfter
		for answer, want := range []int{100, 100, 50} {
			page := f.read(t, transcript.TraceQuery{Limit: 100, After: after})
			if got := len(traceCalls(page)); got != want || page.HasMore != (answer < 2) {
				t.Fatalf("answer %d = %d changes, has_more %t, want %d", answer, got, page.HasMore, want)
			}
			mergeTrace(known, page)
			after = page.NextAfter
		}
		stored := f.read(t, transcript.TraceQuery{Limit: transcript.MaxTraceLimit})
		if got := len(traceCalls(stored)); got != 300 || len(known) != 300 {
			t.Fatalf("calls = %d stored and %d merged, want 300", got, len(known))
		}
		for _, call := range traceCalls(stored) {
			if !reflect.DeepEqual(known[call.ID], call) || call.Status != transcript.TraceStatusDone {
				t.Fatalf("merged call = %+v, want %+v", known[call.ID], call)
			}
		}
		idle := f.read(t, transcript.TraceQuery{Limit: 100, After: after})
		if len(idle.Turns) != 0 || idle.HasMore {
			t.Fatalf("answer without a change = %+v", idle)
		}
	})

	t.Run("Should return all the calls that one event stops [IT-022]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		rows := []traceRow{traceUserRow("turn")}
		for index := range 5 {
			rows = append(rows, traceCallRow("turn", fmt.Sprintf("parallel-%d", index)))
		}
		f.record(t, rows...)
		f.runTurn(t, "turn")
		page := f.read(t, transcript.TraceQuery{Limit: 10})
		done := f.record(t, traceDoneRow("turn", acp.PromptStopReasonCancelled))

		first := f.read(t, transcript.TraceQuery{Limit: 3, After: page.NextAfter})
		second := f.read(t, transcript.TraceQuery{Limit: 3, After: first.NextAfter})
		if len(traceCalls(first)) != 3 || !first.HasMore || len(traceCalls(second)) != 2 || second.HasMore {
			t.Fatalf("answers = %+v and %+v, want three and two calls", first, second)
		}
		for index, call := range append(traceCalls(first), traceCalls(second)...) {
			if call.ID != fmt.Sprintf("parallel-%d", index) || call.Status != transcript.TraceStatusStopped ||
				call.ChangedSequence != done[0] {
				t.Fatalf("call %d = %+v, want it stopped at %d", index, call, done[0])
			}
		}
	})

	t.Run("Should return a turn change once and only with a call in the range [IT-022]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		at := func(row traceRow, offset time.Duration) traceRow {
			row.at = offset
			return row
		}
		since := traceStart.Add(time.Minute)
		f.record(t,
			traceUserRow("before"), traceCallRow("before", "early"), traceResultRow("before", "early", "ok"),
			traceUserRow("across"), at(traceCallRow("across", "inside"), 2*time.Minute),
			at(traceResultRow("across", "inside", "ok"), 2*time.Minute),
		)
		page := f.read(t, transcript.TraceQuery{Limit: 10, Since: since})
		if calls := traceCalls(page); len(page.Turns) != 1 || len(calls) != 1 || calls[0].ID != "inside" {
			t.Fatalf("page = %+v, want only the call in the range", page)
		}

		f.record(t, at(traceDoneRow("before", acp.PromptStopReasonEndTurn), 3*time.Minute),
			at(traceDoneRow("across", acp.PromptStopReasonEndTurn), 3*time.Minute))
		ended := f.read(t, transcript.TraceQuery{Limit: 10, Since: since, After: page.NextAfter})
		if len(ended.Turns) != 1 || ended.Turns[0].TurnID != "across" || ended.Turns[0].EndedAt == nil {
			t.Fatalf("turn ends = %+v, want only the turn with a call in the range", ended)
		}

		f.record(t, at(traceUserRow("next"), 4*time.Minute))
		next := f.read(t, transcript.TraceQuery{Limit: 10, Since: since, After: ended.NextAfter})
		if len(next.Turns) != 1 || next.Turns[0].TurnID != "next" {
			t.Fatalf("answer after the turn ends = %+v, want only the new turn", next)
		}
	})

	t.Run("Should start again after a rewind [IT-022]", func(t *testing.T) {
		t.Parallel()
		f := newTraceFixture(t)
		for _, prompt := range []string{"keep", "cut"} {
			events, err := f.h.manager.Prompt(testutil.Context(t), f.session.ID, prompt)
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, events)
		}
		before := f.read(t, transcript.TraceQuery{Limit: 1})
		if len(before.Turns) != 1 || before.NextBefore == "" {
			t.Fatalf("page before the rewind = %+v", before)
		}
		messages, err := f.h.manager.TranscriptPage(t.Context(), f.session.ID, transcript.PageQuery{Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		target := ""
		for _, entry := range messages.Entries {
			if transcript.UIMessageText(entry.Message) == "cut" {
				target = entry.Message.ID
			}
		}
		if _, err := f.h.manager.RewindConversation(testutil.Context(t), f.session.ID, ConversationRewindOptions{
			MessageID: target, IdempotencyKey: "trace-rewind", ExpectedEpoch: f.session.Info().TranscriptEpoch,
			ExpectedGeneration: messages.Generation, ExpectedMaxSequence: messages.MaxSequence,
		}); err != nil {
			t.Fatal(err)
		}
		for _, query := range []transcript.TraceQuery{
			{Limit: 10, After: before.NextAfter}, {Limit: 10, Before: before.NextBefore},
		} {
			page := f.read(t, query)
			if !page.Reset || page.NextAfter == "" || len(page.Turns) != 1 ||
				page.Turns[0].TurnID == before.Turns[0].TurnID {
				t.Fatalf("page after the rewind = %+v, want a reset without the cut turn", page)
			}
		}
	})
}
