package profiling

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"runtime/pprof"
	"runtime/trace"
	"sync"
	"testing"
	"time"

	"github.com/google/pprof/profile"
	exptrace "golang.org/x/exp/trace"
)

// The Go runtime owns one trace writer per process.
func TestExecutionTrace(t *testing.T) {
	t.Run("Should preserve readable flight and manual traces with source data", func(t *testing.T) {
		fr, err := StartFlightRecorder(t.Context(), time.Hour, maxTraceBytes, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		defer fr.Stop()
		const canary = "local-trace-annotation"
		trace.Log(t.Context(), "message", canary)
		snapshot := fr.Snapshot()
		if !bytes.Contains(snapshot, []byte(canary)) {
			t.Fatal("local trace lost its annotation")
		}
		if !Windowed("trace") {
			t.Fatal("trace must accept a duration")
		}
		var manual bytes.Buffer
		if err := Capture(t.Context(), &manual, "trace", 1); err != nil {
			t.Fatal(err)
		}
		const resumed = "trace-resumed-after-manual-capture"
		trace.Log(t.Context(), "message", resumed)
		recovered := fr.Snapshot()
		if !bytes.Contains(recovered, []byte(resumed)) {
			t.Fatal("flight recorder did not resume after manual capture")
		}
		for _, data := range []*bytes.Buffer{bytes.NewBuffer(snapshot), &manual, bytes.NewBuffer(recovered)} {
			reader, err := exptrace.NewReader(data)
			if err != nil {
				t.Fatal(err)
			}
			events := 0
			for {
				_, err := reader.ReadEvent()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				events++
			}
			if events == 0 {
				t.Fatal("empty execution trace")
			}
		}
	})
	t.Run("Should keep the preceding trace after a scheduled rotation", func(t *testing.T) {
		fr, err := StartFlightRecorder(t.Context(), time.Hour, maxTraceBytes, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		defer fr.Stop()
		const before = "before-scheduled-rotation"
		const after = "after-scheduled-rotation"
		trace.Log(t.Context(), "message", before)
		fr.rotateOnTick()
		trace.Log(t.Context(), "message", after)
		if got := fr.Snapshot(); !bytes.Contains(got, []byte(before)) || bytes.Contains(got, []byte(after)) {
			t.Fatal("snapshot did not preserve the preceding trace")
		}
		fr.rotateOnTick()
		if got := fr.Snapshot(); !bytes.Contains(got, []byte(after)) {
			t.Fatal("snapshot interrupted the active trace")
		}
	})
	t.Run("Should keep the preceding trace during manual capture after rotation", func(t *testing.T) {
		fr, err := StartFlightRecorder(t.Context(), time.Hour, maxTraceBytes, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(fr.Stop)
		const before = "before-rotation-and-manual-capture"
		trace.Log(t.Context(), "message", before)
		fr.rotateOnTick()
		trace.Log(t.Context(), "message", "short-window-before-manual-capture")

		ctx, cancel := context.WithCancel(t.Context())
		writer := &traceStartWriter{started: make(chan struct{})}
		done := make(chan struct{})
		var manualErr error
		t.Cleanup(func() {
			cancel()
			<-done
		})
		go func() {
			defer close(done)
			manualErr = Capture(ctx, writer, "trace", MaxSeconds)
		}()
		select {
		case <-done:
			t.Fatalf("manual trace stopped during startup: %v", manualErr)
		case <-time.After(15 * time.Second):
			t.Fatal("manual trace did not start")
		case <-writer.started:
		}
		if got := fr.Snapshot(); !bytes.Contains(got, []byte(before)) {
			t.Fatal("manual trace discarded the preceding trace")
		}
		cancel()
		<-done
		if !errors.Is(manualErr, context.Canceled) {
			t.Fatalf("manual trace returned %v", manualErr)
		}
		if got := fr.Snapshot(); !bytes.Contains(got, []byte(before)) {
			t.Fatal("resuming the recorder discarded the preceding trace")
		}
	})
	t.Run("Should discard writes beyond the flight window limit", func(t *testing.T) {
		t.Parallel()
		w := flightWindow{limit: 5}
		for _, data := range []string{"abc", "de", "f", "ghi"} {
			if n, err := w.Write([]byte(data)); n != len(data) || err != nil {
				t.Fatalf("write = %d, %v", n, err)
			}
			if cap(w.data) > w.limit {
				t.Fatalf("capacity = %d, limit = %d", cap(w.data), w.limit)
			}
		}
		if len(w.data) != 0 || w.rejected != 6 {
			t.Fatalf("retained %d bytes, rejected at %d bytes", len(w.data), w.rejected)
		}
	})
	t.Run("Should limit trace bytes without interpreting the runtime format", func(t *testing.T) {
		t.Parallel()
		var dst bytes.Buffer
		w := traceWriter{dst: &dst, remaining: 4}
		if _, err := w.Write([]byte("data")); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("more")); !errors.Is(err, errLimit) || dst.String() != "data" {
			t.Fatalf("bytes = %q, error = %v", dst.String(), err)
		}
	})
}

type traceStartWriter struct {
	once    sync.Once
	started chan struct{}
}

func (w *traceStartWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	return len(p), nil
}

func TestProfilePrivacy(t *testing.T) {
	t.Run("Should retain source names and session labels for local captures", func(t *testing.T) {
		var dst bytes.Buffer
		pprof.Do(t.Context(), pprof.Labels("session_id", "sess-local"), func(ctx context.Context) {
			if err := Capture(ctx, &dst, "goroutine", 1); err != nil {
				t.Fatal(err)
			}
		})
		got, err := profile.Parse(&dst)
		if err != nil {
			t.Fatal(err)
		}
		for _, sample := range got.Sample {
			if labels := sample.Label["session_id"]; len(labels) == 1 && labels[0] == "sess-local" {
				for _, loc := range sample.Location {
					for _, line := range loc.Line {
						if line.Function != nil && line.Function.Filename != "" {
							return
						}
					}
				}
			}
		}
		t.Fatal("missing local source names or session label")
	})
	t.Run("Should discard paths and unregistered labels before export", func(t *testing.T) {
		t.Parallel()
		p := profile.Profile{
			SampleType: []*profile.ValueType{{Type: "samples", Unit: "count"}},
			Mapping:    []*profile.Mapping{{ID: 1, File: "/private/executable", BuildID: "id"}},
			Function: []*profile.Function{
				{ID: 1, Name: "worker", Filename: "/private/source.go"},
				{ID: 2, Name: "read", Filename: "example.org/pkg/read.go"},
				{ID: 3, Name: "drive", Filename: "C:/private/source.go"},
				{ID: 4, Name: "rooted", Filename: `\private\source.go`},
			},
			Sample: []*profile.Sample{
				{
					Value: []int64{1},
					Label: map[string][]string{
						"operation":  {"search.index"},
						"session_id": {"private"},
						"prompt":     {"private"},
					},
				},
				{Value: []int64{2}, Label: map[string][]string{"operation": {"private"}}},
			},
			Comments: []string{"private"},
		}
		var src, dst bytes.Buffer
		if err := p.Write(&src); err != nil {
			t.Fatal(err)
		}
		if err := sanitizeProfile(&dst, src.Bytes()); err != nil {
			t.Fatal(err)
		}
		got, err := profile.Parse(&dst)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Comments) != 0 || got.Mapping[0].File != "" || got.Mapping[0].BuildID != "" ||
			got.Function[0].Filename != "" || got.Function[2].Filename != "" || got.Function[3].Filename != "" {
			t.Fatal("private profile metadata escaped")
		}
		if got.Function[1].Filename != "example.org/pkg/read.go" || got.Function[1].Name != "read" {
			t.Fatal("module source metadata lost")
		}
		if labels := got.Sample[0].Label; len(labels) != 1 || len(labels["operation"]) != 1 ||
			labels["operation"][0] != "search.index" ||
			len(got.Sample[1].Label) != 0 {
			t.Fatalf("exported labels = %v", labels)
		}
	})
}
