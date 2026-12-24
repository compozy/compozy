package sessiondb

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
)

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
