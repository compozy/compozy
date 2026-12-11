package logger

import (
	"errors"
	"log/slog"
	"os"
	"testing"
)

func BenchmarkRuntimeLogSkillSuppression(b *testing.B) {
	log := runtimeBenchmarkLogger(b)
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		log.LogAttrs(ctx, slog.LevelInfo, "skills.injection.suppressed",
			slog.String("session_id", "sess-0123456789abcdef"),
			slog.String("skill", "eng-code-guidelines"),
			slog.String("source", "workspace"),
			slog.String("provider", "codex"),
		)
	}
}

func BenchmarkRuntimeLogMissingRoot(b *testing.B) {
	log := runtimeBenchmarkLogger(b)
	err := errors.New("workspace root directory no longer exists")
	b.ReportAllocs()
	for b.Loop() {
		log.Warn("session: resolve workspace root for metadata failed",
			"session_id", "sess-0123456789abcdef", "error", err)
	}
}

func runtimeBenchmarkLogger(b *testing.B) *slog.Logger {
	b.Helper()
	log, closeFn, err := New(WithLevel("info"), WithFile(os.DevNull), WithMirrorToStderr(false))
	if err != nil {
		b.Fatalf("New() error = %v", err)
	}
	b.Cleanup(func() {
		if err := closeFn(); err != nil {
			b.Errorf("closeFn() error = %v", err)
		}
	})
	return log
}

func BenchmarkRuntimeLogScoped(b *testing.B) {
	log := runtimeBenchmarkLogger(b).With("component", "session", "path", "/workspace/project").
		WithGroup("workspace").With("id", "ws-0123456789abcdef")
	b.ReportAllocs()
	for b.Loop() {
		log.Warn("missing root", "session_id", "sess-0123456789abcdef")
	}
}
