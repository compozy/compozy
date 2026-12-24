package sessiondb

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func BenchmarkSessionDBQuery(b *testing.B) {
	b.ReportAllocs()

	sessionDB := openBenchmarkSessionDB(b, "sess-bench-query")
	ctx := b.Context()
	seedBenchmarkSessionEvents(b, sessionDB, 512, 64)

	b.ResetTimer()
	for b.Loop() {
		events, err := sessionDB.Query(ctx, store.EventQuery{Limit: 256})
		if err != nil {
			b.Fatalf("Query() error = %v", err)
		}
		if got, want := len(events), 256; got != want {
			b.Fatalf("len(Query()) = %d, want %d", got, want)
		}
	}
}

func BenchmarkSessionDBUsageChangeRead(b *testing.B) {
	db := openBenchmarkSessionDB(b, "sess-bench-usage-changes")
	content := fmt.Sprintf(`{"type":"tool_result","tool_result":{"content":%q}}`, strings.Repeat("x", 16*1024))
	events := make([]store.SessionEvent, 384)
	for index := range events {
		events[index] = store.SessionEvent{
			ID: fmt.Sprintf("event-%d", index), TurnID: fmt.Sprintf("turn-%d", index),
			Type: "tool_result", AgentName: "coder", Content: content,
			Timestamp: time.Date(2026, 10, 17, 0, 0, index, 0, time.UTC),
		}
	}
	if _, err := db.RecordPersistedBatch(b.Context(), events); err != nil {
		b.Fatal(err)
	}
	query := store.EventQuery{AfterSequence: 128}
	b.Run("full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			rows, err := db.Query(b.Context(), query)
			if err != nil || len(rows) != 256 {
				b.Fatalf("Query() rows=%d error=%v", len(rows), err)
			}
		}
		b.ReportMetric(float64(256*len(content)), "content-B/op")
	})
	b.Run("metadata", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			rows, err := db.QueryEventMetadata(b.Context(), query)
			if err != nil || len(rows) != 256 {
				b.Fatalf("QueryEventMetadata() rows=%d error=%v", len(rows), err)
			}
		}
		b.ReportMetric(0, "content-B/op")
	})
}

func BenchmarkSessionDBHistory(b *testing.B) {
	b.ReportAllocs()

	sessionDB := openBenchmarkSessionDB(b, "sess-bench-history")
	ctx := b.Context()
	seedBenchmarkSessionEvents(b, sessionDB, 512, 64)

	b.ResetTimer()
	for b.Loop() {
		turns, err := sessionDB.History(ctx, store.EventQuery{Limit: 256})
		if err != nil {
			b.Fatalf("History() error = %v", err)
		}
		if len(turns) == 0 {
			b.Fatal("History() returned no turns")
		}
	}
}

func openBenchmarkSessionDB(b *testing.B, sessionID string) *SessionDB {
	b.Helper()

	sessionDB, err := OpenSessionDB(
		b.Context(),
		testSessionDBOwner(sessionID),
		filepath.Join(b.TempDir(), store.SessionDatabaseName),
	)

	if err != nil {
		b.Fatalf("OpenSessionDB() error = %v", err)
	}
	b.Cleanup(func() {
		if err := sessionDB.Close(context.Background()); err != nil {
			b.Fatalf("Close() error = %v", err)
		}
	})
	return sessionDB
}

func seedBenchmarkSessionEvents(b *testing.B, sessionDB *SessionDB, eventCount int, turnCount int) {
	b.Helper()

	if turnCount <= 0 {
		turnCount = 1
	}

	base := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	callCount := 0
	sessionDB.now = func() time.Time {
		timestamp := base.Add(time.Duration(callCount) * time.Second)
		callCount++
		return timestamp
	}

	ctx := b.Context()
	for idx := range eventCount {
		event := store.SessionEvent{
			TurnID:    fmt.Sprintf("turn-%03d", idx%turnCount),
			Type:      benchmarkSessionEventType(idx),
			AgentName: benchmarkSessionAgentName(idx),
			Content:   fmt.Sprintf(`{"index":%d,"turn":"turn-%03d"}`, idx, idx%turnCount),
		}
		if err := sessionDB.Record(ctx, event); err != nil {
			b.Fatalf("Record(seed %d) error = %v", idx, err)
		}
	}
}

func benchmarkSessionEventType(idx int) string {
	switch idx % 3 {
	case 0:
		return "agent_message"
	case 1:
		return "tool_call"
	default:
		return "tool_result"
	}
}

func benchmarkSessionAgentName(idx int) string {
	if idx%2 == 0 {
		return "coder"
	}
	return "reviewer"
}

// BenchmarkSessionDBAppendLongAssistantTurn measures one append to an assistant
// turn of a fixed history size. Every iteration reopens a copy of the same
// seeded database and warms its writer with one untimed append.
func BenchmarkSessionDBAppendLongAssistantTurn(b *testing.B) {
	for _, workload := range []struct {
		name   string
		append func(*testing.B, *SessionDB, int)
	}{
		{"tools", recordLongTurnStep},
		{"text", recordLongTurnTextChunk},
	} {
		for _, history := range []int{200, 800} {
			b.Run(fmt.Sprintf("%s/history=%d", workload.name, history), func(b *testing.B) {
				benchmarkAppendLongAssistantTurn(b, history, workload.append)
			})
		}
	}
}

func benchmarkAppendLongAssistantTurn(b *testing.B, history int, appendEvent func(*testing.B, *SessionDB, int)) {
	b.ReportAllocs()

	ctx := b.Context()
	owner := testSessionDBOwner("sess-bench-long-turn")
	seedPath := filepath.Join(b.TempDir(), store.SessionDatabaseName)
	seed, err := OpenSessionDB(ctx, owner, seedPath)
	if err != nil {
		b.Fatalf("OpenSessionDB(seed) error = %v", err)
	}
	for index := range history {
		appendEvent(b, seed, index)
	}
	if err := seed.Close(ctx); err != nil {
		b.Fatalf("Close(seed) error = %v", err)
	}
	seedBytes, err := os.ReadFile(seedPath)
	if err != nil {
		b.Fatalf("read seed database: %v", err)
	}

	var walBytes int64
	for b.Loop() {
		b.StopTimer()
		path := filepath.Join(b.TempDir(), store.SessionDatabaseName)
		if err := os.WriteFile(path, seedBytes, 0o600); err != nil {
			b.Fatalf("copy seed database: %v", err)
		}
		sessionDB, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			b.Fatalf("OpenSessionDB(copy) error = %v", err)
		}
		// The two appends stay below the periodic checkpoint threshold. Keep idle maintenance out of the sample too.
		sessionDB.walMaintenanceDelayOverride.Store(int64(time.Hour))
		appendEvent(b, sessionDB, history)
		before, err := os.Stat(path + "-wal")
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		appendEvent(b, sessionDB, history+1)
		b.StopTimer()
		after, err := os.Stat(path + "-wal")
		if err != nil {
			b.Fatal(err)
		}
		if after.Size() <= before.Size() {
			b.Fatal("WAL did not grow during the measured write")
		}
		walBytes += after.Size() - before.Size()
		if err := sessionDB.Close(ctx); err != nil {
			b.Fatalf("Close(copy) error = %v", err)
		}
		b.StartTimer()
	}
	b.ReportMetric(float64(walBytes)/float64(b.N), "wal-B/op")
}

func recordLongTurnTextChunk(b *testing.B, db *SessionDB, index int) {
	b.Helper()
	chunk := fmt.Sprintf(`{"type":"agent_message","text":%q}`, strings.Repeat("streamed text\n", 144))
	if err := db.Record(b.Context(), store.SessionEvent{
		TurnID: "turn-long", Type: "agent_message", AgentName: "coder", Content: chunk,
	}); err != nil {
		b.Fatalf("Record(text %d) error = %v", index, err)
	}
}

func recordLongTurnStep(b *testing.B, sessionDB *SessionDB, index int) {
	b.Helper()

	payload := fmt.Sprintf(
		`{"type":"tool_call","turn_id":"turn-long","tool_call_id":"call-%d","title":"Bash","tool_input":{"command":"go test ./..."}}`,
		index,
	)
	if index%2 == 1 {
		payload = fmt.Sprintf(
			`{"type":"tool_result","turn_id":"turn-long","tool_call_id":"call-%d","tool_result":{"content":%q}}`,
			index-1, strings.Repeat("compiled ok\n", 400),
		)
	}
	if err := sessionDB.Record(b.Context(), store.SessionEvent{
		TurnID: "turn-long", Type: benchmarkLongTurnEventType(index), AgentName: "coder", Content: payload,
	}); err != nil {
		b.Fatalf("Record(%d) error = %v", index, err)
	}
}

func benchmarkLongTurnEventType(index int) string {
	if index%2 == 0 {
		return "tool_call"
	}
	return "tool_result"
}

// BenchmarkSessionDBTraceOlderPage reads the second page of one turn with 20 KB results. The page
// has 200 calls in each case, so the time must not follow the number of calls of the turn.
func BenchmarkSessionDBTraceOlderPage(b *testing.B) {
	const limit = 200
	body := strings.Repeat("x", 20*1024)
	for _, calls := range []int{500, 5000} {
		b.Run(fmt.Sprintf("calls=%d", calls), func(b *testing.B) {
			b.ReportAllocs()
			db := openBenchmarkSessionDB(b, "sess-bench-trace")
			at := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
			for start := 0; start < calls; start += 50 {
				batch := make([]store.SessionEvent, 0, 100)
				for index := start; index < start+50; index++ {
					batch = append(batch, store.SessionEvent{
						TurnID:    "turn-long",
						Type:      "tool_call",
						AgentName: "coder",
						Timestamp: at,
						Content: fmt.Sprintf(
							`{"schema":%q,"type":"tool_call","turn_id":"turn-long","tool_call_id":"call-%d",`+
								`"tool_name":"Read"}`,
							transcript.CanonicalSchema,
							index,
						),
					}, store.SessionEvent{
						TurnID:    "turn-long",
						Type:      "tool_result",
						AgentName: "coder",
						Timestamp: at.Add(time.Second),
						Content: fmt.Sprintf(
							`{"schema":%q,"type":"tool_result","turn_id":"turn-long","tool_call_id":"call-%d",`+
								`"tool_result":{"content":%q}}`,
							transcript.CanonicalSchema,
							index,
							body,
						),
					})
				}
				if _, err := db.RecordPersistedBatch(b.Context(), batch); err != nil {
					b.Fatal(err)
				}
			}
			query := transcript.TraceQuery{SessionID: "sess-bench-trace", Limit: limit}
			newest, err := db.SessionTrace(b.Context(), transcript.TraceRequest{Query: query})
			if err != nil {
				b.Fatal(err)
			}
			query.Before = newest.NextBefore
			b.ResetTimer()
			for b.Loop() {
				page, err := db.SessionTrace(b.Context(), transcript.TraceRequest{Query: query})
				if err != nil {
					b.Fatal(err)
				}
				if len(page.Turns) != 1 || len(page.Turns[0].Calls) != limit {
					b.Fatalf("older page has %d turns, want one turn with %d calls", len(page.Turns), limit)
				}
			}
		})
	}
}

func BenchmarkSessionDBTranscriptChanges(b *testing.B) {
	for _, entryCount := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("entries_%d", entryCount), func(b *testing.B) {
			b.ReportAllocs()
			db := openBenchmarkSessionDB(b, "sess-bench-changes")
			seedBenchmarkTranscriptEntries(b, db, entryCount)
			b.ResetTimer()
			for b.Loop() {
				page, err := db.TranscriptChanges(b.Context(), transcript.ChangeQuery{Limit: 20})
				if err != nil {
					b.Fatal(err)
				}
				if len(page.Entries) != 20 || !page.HasMore || page.NextAfter != 20 {
					b.Fatalf("unexpected change page: %#v", page)
				}
			}
		})
	}
}

func BenchmarkSessionDBReadOnlyProjectionOpen(b *testing.B) {
	for _, entryCount := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("entries_%d", entryCount), func(b *testing.B) {
			b.ReportAllocs()
			db := openBenchmarkSessionDB(b, "sess-bench-projection-open")
			seedBenchmarkTranscriptEntries(b, db, entryCount)
			b.ResetTimer()
			for b.Loop() {
				reader, err := OpenSessionDBReadOnlyWithProjectionUpgrade(b.Context(), db.owner, db.path)
				if err != nil {
					b.Fatal(err)
				}
				if err := reader.Close(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func seedBenchmarkTranscriptEntries(b *testing.B, db *SessionDB, count int) {
	b.Helper()
	events := make([]store.SessionEvent, count)
	at := time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)
	for index := range count {
		events[index] = store.SessionEvent{
			ID: fmt.Sprintf("event-%d", index), TurnID: fmt.Sprintf("turn-%d", index),
			Type: "user_message", AgentName: "user", Content: `{"type":"user_message","text":"benchmark"}`,
			Timestamp: at.Add(time.Duration(index) * time.Second),
		}
	}
	if _, err := db.RecordPersistedBatch(b.Context(), events); err != nil {
		b.Fatal(err)
	}
}

// BenchmarkTranscriptFoldRetainedHeap measures live heap after three long turns
// across four session writers. The cache contract retains the last two folds.
// Run with -benchtime=1x: the retained-B/cache metric is the measurement.
func BenchmarkTranscriptFoldRetainedHeap(b *testing.B) {
	for b.Loop() {
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		caches := make([]transcriptFoldCache, 4)
		for index := range caches {
			for turn := range 3 {
				identity := transcript.EntryIdentity{
					Key: fmt.Sprintf("entry-%d-%d", index, turn), Kind: transcript.EntryKindAssistant,
					LogicalID: fmt.Sprintf("turn-%d-%d", index, turn),
				}
				fold, err := transcript.NewEntryFold(identity)
				if err != nil {
					b.Fatal(err)
				}
				payload := fmt.Sprintf(`{"type":"agent_message","text":%q}`, strings.Repeat("x", 2*1024*1024))
				if err := fold.Append([]store.SessionEvent{{
					Sequence: 1, TurnID: identity.LogicalID, Type: "agent_message",
					Content: payload, Timestamp: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
				}}); err != nil {
					b.Fatal(err)
				}
				caches[index].stage(fold)
				caches[index].commit()
			}
		}
		runtime.GC()
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		b.ReportMetric(float64(after.HeapAlloc-before.HeapAlloc)/float64(len(caches)), "retained-B/cache")
		runtime.KeepAlive(caches)
	}
}

// BenchmarkProjectionMessageEncode measures encoding one large active assistant
// message, the work every append repeats for its entry. "marshal" is the
// json.Marshal plus string copy baseline; "writer-buffer" is the writer-owned
// encoder reused across appends.
func BenchmarkProjectionMessageEncode(b *testing.B) {
	message := transcript.UIMessage{ID: "msg-bench", Role: transcript.UIRoleAssistant}
	for index := range 400 {
		message.Parts = append(message.Parts, transcript.UIMessagePart{
			Type: "dynamic-tool", ToolCallID: fmt.Sprintf("call-%d", index), ToolName: "Bash",
			State:  "output-available",
			Input:  json.RawMessage(`{"command": "go test ./... && echo '<ok>'"}`),
			Output: json.RawMessage(fmt.Sprintf(`{"content":%q}`, strings.Repeat("compiled ok\n", 400))),
		})
	}
	b.Run("marshal", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			encoded, err := json.Marshal(message)
			if err != nil {
				b.Fatal(err)
			}
			benchmarkEncodedMessage = string(encoded)
		}
	})
	b.Run("writer-buffer", func(b *testing.B) {
		b.ReportAllocs()
		var encoder projectionMessageEncoder
		for b.Loop() {
			encoded, err := encoder.encode(&message)
			if err != nil {
				b.Fatal(err)
			}
			benchmarkEncodedMessage = encoded
		}
	})
}

var benchmarkEncodedMessage string
