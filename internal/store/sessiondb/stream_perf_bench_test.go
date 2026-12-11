package sessiondb

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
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
		benchmarkRuntimeStreamBatch(b, events, want)
		b.StartTimer()
	}
	b.ReportMetric(runtimeStreamCount*deltas, "deltas/op")
}

const runtimeStreamCount = 8

func benchmarkRuntimeStreamBatch(b *testing.B, events []store.SessionEvent, want []string) {
	b.Helper()
	ctx := b.Context()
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
			return err
		}
		if (i+1)%60 != 0 {
			continue
		}
		page, err := db.TranscriptChanges(ctx, transcript.ChangeQuery{AfterSequence: after, Limit: 1})
		if err != nil {
			return err
		}
		if len(page.Entries) != 1 || page.NextAfter != int64(i+1) || page.HasMore ||
			transcript.UIMessageText(page.Entries[0].Message) != want[i] {
			return fmt.Errorf("unexpected transcript after delta %d", i)
		}
		after = page.NextAfter
	}
	history, err := db.History(ctx, store.EventQuery{Limit: 1})
	if err != nil {
		return err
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
