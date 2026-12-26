package daemon

import (
	"archive/zip"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profiling"
)

// The recorder and the two slow observers belong to the process.
func TestCapturePolicy(t *testing.T) {
	t.Run("Should create no worker or storage by default", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		cfg := config.DefaultWithHome(config.HomePaths{}).Observability
		if p := startCapturePolicy(t.Context(), cfg, home, slog.Default()); p != nil {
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
	t.Run("Should save a complete archive without OTLP and stop the recorder during cooldown", func(t *testing.T) {
		home := t.TempDir()
		cfg := config.DefaultWithHome(config.HomePaths{}).Observability
		cfg.Capture.Enabled = true
		cfg.Capture.Seconds = 1
		cfg.Capture.Heap = true
		p := startCapturePolicy(t.Context(), cfg, home, slog.New(slog.DiscardHandler))
		if p == nil {
			t.Fatal("capture worker missing")
		}
		defer p.stop(context.Background())
		p.slowRequest(time.Second)
		var saved []profiling.SavedCapture
		waitForConditionWithin(t, "automatic capture", 15*time.Second, func() bool {
			var err error
			saved, err = profiling.ListCaptures(home)
			if err != nil {
				t.Fatal(err)
			}
			return len(saved) > 0
		})
		if len(saved) != 1 || saved[0].Trigger != "request" || !p.busy.Load() {
			t.Fatalf("cooldown or trigger = %+v", saved)
		}
		archive, err := zip.OpenReader(filepath.Join(home, "captures", saved[0].Name))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := archive.Close(); err != nil {
				t.Error(err)
			}
		}()
		var names []string
		for _, file := range archive.File {
			names = append(names, file.Name)
			if file.Mode().Perm() != 0o600 || file.UncompressedSize64 == 0 {
				t.Fatalf("invalid entry %s", file.Name)
			}
		}
		if !slices.Equal(names, []string{"cpu.pprof", "heap.pprof", "execution.trace"}) {
			t.Fatalf("entries = %v", names)
		}
		p.stop(t.Context())
		if p.recorder.Enabled() {
			t.Fatal("recorder active after stop")
		}
	})
}
