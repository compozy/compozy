package profiling

import (
	"bytes"
	"errors"
	"io"
	"runtime/trace"
	"testing"

	"github.com/google/pprof/profile"
	exptrace "golang.org/x/exp/trace"
)

// The Go runtime owns one trace writer and one flight recorder per process.
func TestExecutionTrace(t *testing.T) {
	t.Run("Should preserve readable flight and manual traces without annotation text", func(t *testing.T) {
		fr := trace.NewFlightRecorder(trace.FlightRecorderConfig{})
		if err := fr.Start(); err != nil {
			t.Fatal(err)
		}
		defer fr.Stop()
		const canary = "private-prompt-and-path"
		trace.Log(t.Context(), "message", canary)
		var snapshot, manual bytes.Buffer
		if err := Snapshot(fr, &snapshot); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(snapshot.Bytes(), []byte(canary)) {
			t.Fatal("annotation escaped")
		}
		if !Windowed("trace") {
			t.Fatal("trace must accept a duration")
		}
		if err := Capture(t.Context(), &manual, "trace", 1); err != nil {
			t.Fatal(err)
		}
		for _, data := range []*bytes.Buffer{&snapshot, &manual} {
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
	t.Run("Should refuse unknown trace versions", func(t *testing.T) {
		t.Parallel()
		var buf traceBuffer
		if _, err := buf.Write([]byte("unknown format")); !errors.Is(err, errTrace) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestProfilePrivacy(t *testing.T) {
	t.Parallel()
	t.Run("Should discard paths and unregistered labels before export", func(t *testing.T) {
		t.Parallel()
		p := profile.Profile{
			SampleType: []*profile.ValueType{{Type: "samples", Unit: "count"}},
			Mapping:    []*profile.Mapping{{ID: 1, File: "/private/executable", BuildID: "id"}},
			Function:   []*profile.Function{{ID: 1, Name: "worker", Filename: "/private/source.go"}},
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
		if err := sanitizeProfile(&dst, src.Bytes(), true); err != nil {
			t.Fatal(err)
		}
		got, err := profile.Parse(&dst)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Comments) != 0 || got.Mapping[0].File != "" || got.Mapping[0].BuildID != "" ||
			got.Function[0].Filename != "" {
			t.Fatal("private profile metadata escaped")
		}
		if labels := got.Sample[0].Label; len(labels) != 1 || len(labels["operation"]) != 1 ||
			labels["operation"][0] != "search.index" ||
			len(got.Sample[1].Label) != 0 {
			t.Fatalf("exported labels = %v", labels)
		}
	})
}
