package sessiondb

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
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
			var before, after, written int64
			stop, stopped := make(chan struct{}), make(chan struct{})
			if converting {
				source, err := os.ReadFile("session_db_test.go")
				if err != nil {
					b.Fatal(err)
				}
				owner, path := benchmarkInlineDatabase(b, source, 400, 32<<10)
				old, err := os.ReadFile(path)
				if err != nil {
					b.Fatal(err)
				}
				go func() {
					defer close(stopped)
					before, after, written = convertBenchmarkCopies(b, owner, old, stop)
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
				b.ReportMetric(float64(written), "written-B")
			}
		})
	}
}

// BenchmarkSessionDBOpenDuringCompaction converts one database of about 500 MB and measures how long
// a session open waits when it starts during the compaction. Run it with -benchtime=1x. The times
// have no rest between the steps, and no limit fails the run.
func BenchmarkSessionDBOpenDuringCompaction(b *testing.B) {
	const probes = 8
	files, err := filepath.Glob("*.go")
	if err != nil {
		b.Fatal(err)
	}
	var source []byte
	for _, name := range files {
		contents, err := os.ReadFile(name)
		if err != nil {
			b.Fatal(err)
		}
		source = append(source, contents...)
	}
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	for b.Loop() {
		b.StopTimer()
		owner, path := benchmarkInlineDatabase(b, source, 800, 256<<10)
		openForRead := func() time.Duration {
			started := time.Now()
			db, err := OpenSessionDBReadOnly(b.Context(), owner, path)
			wait := time.Since(started)
			if err != nil {
				b.Fatalf("OpenSessionDBReadOnly() error = %v", err)
			}
			if err := db.Close(b.Context()); err != nil {
				b.Fatal(err)
			}
			return wait
		}
		openForWrite := func() time.Duration {
			started := time.Now()
			db, err := OpenSessionDB(b.Context(), owner, path)
			wait := time.Since(started)
			if err != nil {
				b.Fatalf("OpenSessionDB() error = %v", err)
			}
			if err := db.Close(b.Context()); err != nil {
				b.Fatal(err)
			}
			return wait
		}
		b.ReportMetric(ms(openForRead()), "old-read-open-ms")
		b.ReportMetric(ms(openForWrite()), "old-write-open-ms")

		conversion, err := NewContentConversion(owner, path)
		if err != nil {
			b.Fatal(err)
		}
		var rows, longest time.Duration
		for conversion.table < len(contentTables) {
			started := time.Now()
			if done, err := conversion.Step(b.Context()); done || err != nil {
				b.Fatalf("Step(rows) = %t, %v; want rows and then a compaction", done, err)
			}
			held := time.Since(started)
			rows, longest = rows+held, max(longest, held)
		}
		b.ReportMetric(ms(rows), "rows-ms")
		b.ReportMetric(ms(longest), "longest-row-step-ms")
		converted := filepath.Join(b.TempDir(), "converted.db")
		copyBenchmarkFile(b, path, converted)

		b.StartTimer()
		started := time.Now()
		if done, err := conversion.Step(b.Context()); !done || err != nil {
			b.Fatalf("Step(compaction) = %t, %v; want a finished conversion", done, err)
		}
		compaction := time.Since(started)
		b.StopTimer()
		b.ReportMetric(ms(compaction), "compaction-ms")
		before, after, written := conversion.Sizes()
		b.ReportMetric(float64(before), "old-B")
		b.ReportMetric(float64(after), "converted-B")
		b.ReportMetric(float64(written), "written-B")

		// Each probe starts from the same converted file.
		for _, use := range []struct {
			name string
			open func() time.Duration
		}{{"read", openForRead}, {"write", openForWrite}} {
			copyBenchmarkFile(b, converted, path)
			b.ReportMetric(ms(use.open()), "uncompacted-"+use.name+"-open-ms")
			var wait time.Duration
			for probe := range probes {
				copyBenchmarkFile(b, converted, path)
				conversion, err := NewContentConversion(owner, path)
				if err != nil {
					b.Fatal(err)
				}
				conversion.table = len(contentTables)
				stopped := make(chan error, 1)
				go func() {
					_, err := conversion.Step(b.Context())
					stopped <- err
				}()
				time.Sleep(compaction * time.Duration(probe) / probes)
				wait = max(wait, use.open())
				if err := <-stopped; err != nil && !errors.Is(err, ErrSessionDBInUse) {
					b.Fatalf("Step(compaction) error = %v", err)
				}
			}
			b.ReportMetric(ms(wait), "longest-"+use.name+"-open-ms")
		}
		// Without the pending state, the same open compacts the file in place.
		copyBenchmarkFile(b, converted, path)
		db, err := sql.Open("sqlite", path)
		if err != nil {
			b.Fatal(err)
		}
		if err := errors.Join(setCompactionPending(b.Context(), db, false), db.Close()); err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(ms(openForWrite()), "vacuum-write-open-ms")
		b.StartTimer()
	}
}

// copyBenchmarkFile syncs the copy, so its pages do not delay the next sync that is measured.
func copyBenchmarkFile(b *testing.B, from, to string) {
	b.Helper()
	source, err := os.Open(from)
	if err != nil {
		b.Fatal(err)
	}
	target, err := os.Create(to)
	if err != nil {
		b.Fatal(errors.Join(err, source.Close()))
	}
	_, err = io.Copy(target, source)
	if err := errors.Join(err, target.Sync(), target.Close(), source.Close()); err != nil {
		b.Fatal(err)
	}
}

// benchmarkInlineDatabase returns a closed database from before content blobs. Each output is a
// different part of source, which is Go code, so the compression ratio is that of code.
func benchmarkInlineDatabase(
	b *testing.B, source []byte, outputs, size int,
) (store.SessionDBOwner, string) {
	b.Helper()
	owner := testSessionDBOwner("sess-bench-convert")
	path := filepath.Join(b.TempDir(), store.SessionDatabaseName)
	db, err := OpenSessionDB(b.Context(), owner, path)
	if err != nil {
		b.Fatal(err)
	}
	for index := range outputs {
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
	return owner, path
}

// convertBenchmarkCopies converts copies of old until stop closes, and returns the sizes of the last one.
func convertBenchmarkCopies(
	b *testing.B, owner store.SessionDBOwner, old []byte, stop <-chan struct{},
) (before, after, written int64) {
	path := filepath.Join(b.TempDir(), store.SessionDatabaseName)
	for {
		if err := os.WriteFile(path, old, 0o600); err != nil {
			b.Errorf("copy old database: %v", err)
			return before, after, written
		}
		conversion, err := NewContentConversion(owner, path)
		if err != nil {
			b.Errorf("NewContentConversion() error = %v", err)
			return before, after, written
		}
		for done := false; !done; {
			started := time.Now()
			if done, err = conversion.Step(b.Context()); err != nil {
				b.Errorf("Step() error = %v", err)
				return before, after, written
			}
			select {
			case <-stop:
				if done {
					before, after, written = conversion.Sizes()
				}
				return before, after, written
			case <-time.After(3 * time.Since(started)):
			}
		}
		before, after, written = conversion.Sizes()
	}
}
