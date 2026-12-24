package sessiondb

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

// BenchmarkRuntimeStreamDB times eight independent writers. Each delta
// commits separately so History spans three chunks and changes reads
// reconstruct a growing message. Database setup and teardown are untimed.
func BenchmarkRuntimeStreamDB(b *testing.B) {
	const deltas = 600
	events := make([]store.SessionEvent, deltas)
	var text strings.Builder
	want := make([]string, deltas)
	at := time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
	for i := range events {
		event := acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, TurnID: "turn-stream",
			Text: fmt.Sprintf("delta-%03d ", i), Timestamp: at.Add(time.Duration(i) * time.Millisecond),
		}
		text.WriteString(event.Text)
		want[i] = text.String()
		content, err := transcript.MarshalAgentEvent(event)
		if err != nil {
			b.Fatal(err)
		}
		events[i] = store.SessionEvent{
			TurnID:    event.TurnID,
			Type:      "agent_message",
			AgentName: "coder",
			Content:   content,
			Timestamp: event.Timestamp,
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		benchmarkRuntimeStreamBatch(b.Context(), b, events, want)
		b.StartTimer()
	}
	b.ReportMetric(runtimeStreamCount*deltas, "deltas/op")
}

const runtimeStreamCount = 8

func benchmarkRuntimeStreamBatch(ctx context.Context, b *testing.B, events []store.SessionEvent, want []string) {
	b.Helper()
	var dbs [runtimeStreamCount]*SessionDB
	defer func() {
		for _, db := range dbs {
			if db != nil {
				if err := db.Close(context.WithoutCancel(ctx)); err != nil {
					b.Error(err)
				}
			}
		}
	}()
	for i := range dbs {
		owner := testSessionDBOwner(fmt.Sprintf("sess-stream-%d", i))
		db, err := OpenSessionDB(ctx, owner, filepath.Join(b.TempDir(), store.SessionDatabaseName))
		if err != nil {
			b.Fatal(err)
		}
		dbs[i] = db
	}
	var failures [runtimeStreamCount]error
	var writers sync.WaitGroup
	b.StartTimer()
	for i, db := range dbs {
		writers.Go(func() { failures[i] = benchmarkRuntimeStream(ctx, db, events, want) })
	}
	writers.Wait()
	b.StopTimer()
	for _, err := range failures {
		if err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkRuntimeStream(ctx context.Context, db *SessionDB, events []store.SessionEvent, want []string) error {
	var after int64
	for i := range events {
		if _, err := db.RecordPersistedBatch(ctx, events[i:i+1]); err != nil {
			return fmt.Errorf("write delta %d: %w", i, err)
		}
		if (i+1)%60 != 0 {
			continue
		}
		page, err := db.TranscriptChanges(ctx, transcript.ChangeQuery{AfterSequence: after, Limit: 1})
		if err != nil {
			return fmt.Errorf("read transcript after delta %d: %w", i, err)
		}
		if len(page.Entries) != 1 || page.NextAfter != int64(i+1) || page.HasMore ||
			transcript.UIMessageText(page.Entries[0].Message) != want[i] {
			return fmt.Errorf("unexpected transcript after delta %d", i)
		}
		after = page.NextAfter
	}
	history, err := db.History(ctx, store.EventQuery{Limit: 1})
	if err != nil {
		return fmt.Errorf("read history after %d deltas: %w", len(events), err)
	}
	if len(history) != 1 || len(history[0].Events) != len(events) {
		return fmt.Errorf("expected one complete turn with %d events", len(events))
	}
	return nil
}

// Read a single turn that spans eight complete chunks. The short control
// exercises the same query when it fits in one chunk.
func BenchmarkRuntimeLastTurn(b *testing.B) {
	for _, size := range []int{64, 2048} {
		b.Run(fmt.Sprintf("Events%d", size), func(b *testing.B) {
			db := openBenchmarkSessionDB(b, "sess-last-turn")
			seedBenchmarkSessionEvents(b, db, size, 1)
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				history, err := db.History(ctx, store.EventQuery{Limit: 1})
				if err != nil || len(history) != 1 || len(history[0].Events) != size {
					b.Fatalf(
						"History() returned %d turns and %v, want one turn with %d events",
						len(history),
						err,
						size,
					)
				}
				for i := range history[0].Events {
					if history[0].Events[i].Sequence != int64(i+1) {
						b.Fatalf("unexpected sequence at index %d", i)
					}
				}
			}
		})
	}
}

// Exercise the bounded page path with several fully represented turns in
// the newest event chunk and older turns outside it.
func BenchmarkRuntimeHistoryPage(b *testing.B) {
	const turns, eventsPerTurn, limit = 128, 16, 10
	db := openBenchmarkSessionDB(b, "sess-history-page")
	ctx := b.Context()
	events := make([]store.SessionEvent, turns*eventsPerTurn)
	for i := range events {
		events[i] = store.SessionEvent{
			TurnID: fmt.Sprintf("turn-%03d", i/eventsPerTurn),
			Type:   benchmarkSessionEventType(i), AgentName: benchmarkSessionAgentName(i),
			Content: fmt.Sprintf(`{"index":%d}`, i),
		}
	}
	if _, err := db.RecordPersistedBatch(ctx, events); err != nil {
		b.Fatal(err)
	}
	b.Run("Metadata", func(b *testing.B) {
		const size = 256
		b.ReportAllocs()
		for b.Loop() {
			rows, err := db.QueryEventMetadata(ctx, store.EventQuery{Limit: size})
			if err != nil || len(rows) != size {
				b.Fatalf("metadata returned %d rows, error = %v", len(rows), err)
			}
			for i, row := range rows {
				index := len(events) - size + i
				if row.Sequence != int64(index+1) || row.TurnID != events[index].TurnID ||
					row.Type != events[index].Type {
					b.Fatalf("incorrect metadata at index %d", i)
				}
			}
		}
	})
	for _, tc := range []struct {
		name  string
		after int
		want  int
	}{
		{name: "Newest", want: limit},
		{name: "AfterCursor", after: len(events) - 2*eventsPerTurn, want: 2},
	} {
		b.Run(tc.name, func(b *testing.B) {
			query := store.EventQuery{Limit: limit, AfterSequence: int64(tc.after)}
			b.ReportAllocs()
			for b.Loop() {
				page, err := db.History(ctx, query)
				if err != nil || len(page) != tc.want {
					b.Fatalf("History() returned %d turns, error = %v", len(page), err)
				}
				for i, turn := range page {
					first := (turns - tc.want + i) * eventsPerTurn
					if turn.TurnID != events[first].TurnID || len(turn.Events) != eventsPerTurn ||
						turn.Events[0].Sequence != int64(
							first+1,
						) || turn.Events[eventsPerTurn-1].Sequence != int64(first+eventsPerTurn) {
						b.Fatalf("incomplete or misplaced turn at index %d", i)
					}
				}
			}
		})
	}
}

// Usage summaries locate the finished turns of a window in each session, and each reader open
// checks the compacted entries. Both must stay cheap when the session holds large events.
func BenchmarkRuntimeSessionScans(b *testing.B) {
	const events, eventsPerTurn = 2048, 64
	ctx := b.Context()
	db := openBenchmarkSessionDB(b, "sess-session-scans")
	// A chunk of the maximum size does not coalesce, so each event keeps its own sequence.
	text := strings.Repeat("x", sessionEventCoalesceMaxTextBytes)
	from := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	batch := make([]store.SessionEvent, events)
	for i := range batch {
		event := acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, TurnID: fmt.Sprintf("turn-%03d", i/eventsPerTurn),
			Text: text, Timestamp: from.Add(time.Duration(i) * time.Second),
		}
		switch {
		case i == events-1:
			event.Type, event.Text = "session.compaction_fired", ""
			event.Raw = json.RawMessage(`{"from_sequence":1,"to_sequence":1024}`)
		case i%eventsPerTurn == eventsPerTurn-1:
			event.Type, event.Text = acp.EventTypeDone, ""
		}
		content, err := transcript.MarshalAgentEvent(event)
		if err != nil {
			b.Fatal(err)
		}
		batch[i] = store.SessionEvent{
			TurnID: event.TurnID, Type: event.Type, AgentName: "coder", Content: content, Timestamp: event.Timestamp,
		}
	}
	if _, err := db.RecordPersistedBatch(ctx, batch); err != nil {
		b.Fatal(err)
	}
	reader, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner("sess-session-scans"), db.Path())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := reader.Close(context.WithoutCancel(ctx)); err != nil {
			b.Error(err)
		}
	})
	b.Run("UsageWindow", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			first, last, err := reader.EventWindowSequences(ctx, acp.EventTypeDone, from, from.Add(time.Hour))
			if err != nil || first != eventsPerTurn || last != events-eventsPerTurn {
				b.Fatalf("window = %d..%d, error = %v", first, last, err)
			}
		}
	})
	b.Run("CompactionCheck", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			keys, err := sqlcgen.New(reader.db).ListMissingUnarchivedCompactionEntries(ctx)
			if err != nil || len(keys) != 0 {
				b.Fatalf("missing entries = %v, error = %v", keys, err)
			}
		}
	})
}

// BenchmarkSessionDBAppendDuringConversion measures prompt appends to one session while another
// database is converted with the pace of the daemon worker.
func BenchmarkSessionDBAppendDuringConversion(b *testing.B) {
	for _, converting := range []bool{false, true} {
		b.Run(fmt.Sprintf("converting=%t", converting), func(b *testing.B) {
			ctx := b.Context()
			db := openBenchmarkSessionDB(b, "sess-bench-prompt")
			var before, after, rewritten int64
			stop, stopped := make(chan struct{}), make(chan struct{})
			if converting {
				owner, old := benchmarkInlineDatabase(b)
				go func() {
					defer close(stopped)
					before, after, rewritten = convertBenchmarkCopies(b, owner, old, stop)
				}()
			} else {
				close(stopped)
			}
			var latencies []time.Duration
			for b.Loop() {
				b.StopTimer()
				time.Sleep(2 * time.Millisecond)
				b.StartTimer()
				started := time.Now()
				if err := db.Record(ctx, store.SessionEvent{
					TurnID: fmt.Sprintf("turn-%d", len(latencies)), Type: "user_message", AgentName: "coder",
					Content: `{"type":"user_message","text":"continue with the next step"}`,
				}); err != nil {
					b.Fatalf("Record() error = %v", err)
				}
				latencies = append(latencies, time.Since(started))
			}
			close(stop)
			<-stopped
			slices.Sort(latencies)
			b.ReportMetric(float64(latencies[len(latencies)*95/100].Nanoseconds()), "p95-ns")
			if converting {
				b.ReportMetric(float64(before), "old-B")
				b.ReportMetric(float64(after), "converted-B")
				b.ReportMetric(float64(rewritten), "rewritten-B")
			}
		})
	}
}

// benchmarkInlineDatabase returns the bytes of a database from before content blobs. Its output is
// source text of this package, so the compression ratio is that of code.
func benchmarkInlineDatabase(b *testing.B) (store.SessionDBOwner, []byte) {
	b.Helper()
	source, err := os.ReadFile("session_db_test.go")
	if err != nil {
		b.Fatal(err)
	}
	owner := testSessionDBOwner("sess-bench-convert")
	path := filepath.Join(b.TempDir(), store.SessionDatabaseName)
	db, err := OpenSessionDB(b.Context(), owner, path)
	if err != nil {
		b.Fatal(err)
	}
	const size = 32 << 10
	for index := range 400 {
		start := index * 499 % (len(source) - size)
		if err := db.Record(b.Context(), store.SessionEvent{
			TurnID:    "turn",
			Type:      "tool_result",
			AgentName: "coder",
			Content: fmt.Sprintf(
				`{"type":"tool_result","turn_id":"turn","tool_call_id":"call-%d","tool_result":{"content":%q}}`,
				index,
				strings.ToValidUTF8(string(source[start:start+size]), ""),
			),
		}); err != nil {
			b.Fatalf("Record(%d) error = %v", index, err)
		}
	}
	storeContentInline(b, db)
	if err := db.Close(b.Context()); err != nil {
		b.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	return owner, contents
}

// convertBenchmarkCopies converts copies of old until stop closes, and returns the sizes of the last one.
func convertBenchmarkCopies(
	b *testing.B, owner store.SessionDBOwner, old []byte, stop <-chan struct{},
) (before, after, rewritten int64) {
	path := filepath.Join(b.TempDir(), store.SessionDatabaseName)
	for {
		if err := os.WriteFile(path, old, 0o600); err != nil {
			b.Errorf("copy old database: %v", err)
			return before, after, rewritten
		}
		conversion, err := NewContentConversion(owner, path)
		if err != nil {
			b.Errorf("NewContentConversion() error = %v", err)
			return before, after, rewritten
		}
		for done := false; !done; {
			started := time.Now()
			if done, err = conversion.Step(b.Context()); err != nil {
				b.Errorf("Step() error = %v", err)
				return before, after, rewritten
			}
			select {
			case <-stop:
				if done {
					before, after, rewritten = conversion.Sizes()
				}
				return before, after, rewritten
			case <-time.After(3 * time.Since(started)):
			}
		}
		before, after, rewritten = conversion.Sizes()
	}
}
