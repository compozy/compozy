package daemon

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/trace"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profiling"
	exptrace "golang.org/x/exp/trace"
)

// The recorder and the two slow observers belong to the process.
func TestCapturePolicy(t *testing.T) {
	t.Run("Should create no worker or storage by default", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		cfg := config.DefaultWithHome(config.HomePaths{}).Observability
		if p := startCapturePolicy(t.Context(), cfg, home, slog.Default(), automaticTraceBytes); p != nil {
			p.stop(t.Context())
			t.Fatal("policy started")
		}
		if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
			t.Fatalf("idle storage = %v %v", entries, err)
		}
	})
	t.Run("Should require consecutive CPU samples and reset after a low sample", func(t *testing.T) {
		t.Parallel()
		cfg := config.CaptureConfig{CPUPercent: 80, Sustained: 2 * time.Second}
		var w cpuWindow
		for i, ms := range []int{0, 810, 1000, 1800, 2600} {
			high := w.sample(time.Unix(int64(i), 0), time.Duration(ms)*time.Millisecond, cfg)
			if high != (i == 4) {
				t.Fatalf("sample %d high = %v", i, high)
			}
		}
	})
	t.Run("Should ignore statements and drop duplicate requests and writes", func(t *testing.T) {
		t.Parallel()
		p := capturePolicy{pending: make(chan string, 1)}
		p.slowWrite("statement", time.Second)
		p.slowWrite("write", time.Second)
		p.slowRequest(time.Second)
		if len(p.pending) != 1 || <-p.pending != "write" {
			t.Fatal("wrong write trigger")
		}
		p.slowRequest(time.Second)
		if len(p.pending) != 0 {
			t.Fatal("trigger entered during capture")
		}
		p.busy.Store(false)
		p.slowRequest(time.Second)
		if len(p.pending) != 1 || <-p.pending != "request" {
			t.Fatal("request missing")
		}
	})
	t.Run("Should save profiles at the trace limit and include a complete trace after recovery", func(t *testing.T) {
		home := t.TempDir()
		cfg := config.DefaultWithHome(config.HomePaths{}).Observability
		cfg.Capture.Enabled = true
		cfg.Capture.Seconds = 1
		cfg.Capture.Heap = true
		cfg.Capture.CPUPercent = 100000
		cfg.Capture.Sustained = time.Hour
		cfg.Capture.Cooldown = time.Second
		var logs bytes.Buffer
		p := startCapturePolicy(t.Context(), cfg, home, slog.New(slog.NewJSONHandler(&logs, nil)), 512<<10)
		if p == nil {
			t.Fatal("capture worker missing")
		}
		defer p.stop(t.Context())
		payload := strings.Repeat("x", 900)
		for i := range 2048 {
			trace.Log(t.Context(), "capture-limit", fmt.Sprintf("%d-%s", i, payload))
		}
		p.slowRequest(time.Second)
		requireCaptureArchive(t, home, 1, "")
		waitForConditionWithin(t, "capture cooldown", 10*time.Second, func() bool { return !p.busy.Load() })

		const canary = "local-trace-after-limit"
		trace.Log(t.Context(), "test", canary)
		p.slowRequest(time.Second)
		requireCaptureArchive(t, home, 2, canary)
		p.stop(t.Context())
		select {
		case <-p.done:
		default:
			t.Fatal("capture worker active after stop")
		}
		if !bytes.Contains(logs.Bytes(), []byte(`"limit_bytes":524288`)) {
			t.Fatal("missing structured trace limit log")
		}
	})
}

func requireCaptureArchive(t *testing.T, home string, count int, canary string) {
	t.Helper()
	var saved []profiling.SavedCapture
	waitForConditionWithin(t, "automatic capture", 15*time.Second, func() bool {
		var err error
		saved, err = profiling.ListCaptures(home)
		if err != nil {
			t.Fatal(err)
		}
		return len(saved) >= count
	})
	if len(saved) != count || saved[count-1].Trigger != "request" {
		t.Fatalf("captures = %+v", saved)
	}
	archive, err := zip.OpenReader(filepath.Join(home, "captures", saved[count-1].Name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := archive.Close(); err != nil {
			t.Error(err)
		}
	})
	expected := []string{"cpu.pprof", "heap.pprof"}
	if canary != "" {
		expected = append(expected, "execution.trace")
	}
	var names []string
	for _, file := range archive.File {
		names = append(names, file.Name)
		if file.Mode().Perm() != 0o600 || file.UncompressedSize64 == 0 {
			t.Fatalf("invalid entry %s", file.Name)
		}
	}
	if !slices.Equal(names, expected) {
		t.Fatalf("entries = %v, want %v", names, expected)
	}
	if canary == "" {
		return
	}
	entry, err := archive.Open("execution.trace")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := entry.Close(); err != nil {
			t.Error(err)
		}
	})
	data, err := io.ReadAll(entry)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(canary)) {
		t.Fatal("trace missing the recovery annotation")
	}
	reader, err := exptrace.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for {
		_, err := reader.ReadEvent()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}
