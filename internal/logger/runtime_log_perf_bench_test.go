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
	type suppressedSkill struct{ Skill, Source, Reason string }
	skills := make([]suppressedSkill, 60)
	for i := range skills {
		skills[i] = suppressedSkill{Skill: "eng-code-guidelines", Source: "workspace", Reason: "provider_native"}
	}
	b.ReportAllocs()
	for b.Loop() {
		log.LogAttrs(ctx, slog.LevelInfo, "skills.injection.suppressed",
			slog.String("session_id", "sess-0123456789abcdef"),
			slog.String("provider", "claude"),
			slog.Int("count", len(skills)),
			slog.Any("skills", skills),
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

func BenchmarkRuntimeLogChildDisabledDebug(b *testing.B) {
	log := runtimeBenchmarkLogger(b).With("component", "session", "path", "/workspace/project").
		WithGroup("workspace").With("id", "ws-0123456789abcdef")
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		log.DebugContext(ctx, "disabled debug message", "session_id", "sess-0123456789abcdef")
	}
}

// BenchmarkRuntimeLogHookDispatch includes binding the scalar fields of Hooks.dispatchLogger.
func BenchmarkRuntimeLogHookDispatch(b *testing.B) {
	for _, tc := range []struct {
		name    string
		records int
	}{
		{"Single", 1},
		{"Burst4", 4},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var sink runtimeLogRecordSink
			handler := slog.NewJSONHandler(&sink, &slog.HandlerOptions{Level: slog.LevelDebug})
			log := WithRedaction(slog.New(handler))
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				scoped := log.With(
					"session_id", "sess-0123456789abcdef", "workspace_id", "ws-0123456789abcdef",
					"turn_id", "turn-001", "task_id", "task-001", "run_id", "run-001",
					"loop_run_id", "loop-001", "coordinator_session_id", "sess-0000000000000001",
					"actor_id", "actor-001",
				)
				for range tc.records {
					scoped.DebugContext(ctx, "hook.dispatch.started",
						"event", "event.pre_record", "dispatch_depth", 1, "sync_hooks", 1, "async_hooks", 0)
				}
			}
			if want := b.N * tc.records; sink.records != want {
				b.Fatalf("emitted %d records, want %d", sink.records, want)
			}
			b.ReportMetric(float64(sink.records)/float64(b.N), "records/op")
		})
	}
}

type runtimeLogRecordSink struct{ records int }

func (s *runtimeLogRecordSink) Write(p []byte) (int, error) {
	// slog.JSONHandler writes each complete record once.
	s.records++
	return len(p), nil
}
