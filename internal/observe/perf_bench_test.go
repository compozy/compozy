package observe

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actor"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

var (
	benchmarkObserveNow = time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	benchmarkEvent      = acp.AgentEvent{
		Type:       acp.EventTypePermission,
		Title:      "permission.request",
		Text:       "assistant requested filesystem access",
		Resource:   "/workspaces/acme/projects/demo/README.md",
		Decision:   "allow",
		StopReason: "completed",
		ToolCallID: "tool-call-42",
	}
	benchmarkExecutions = buildBenchmarkOpenExecutions(1024)
)

func BenchmarkSummarizeEventPermission(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		_ = summarizeEvent(benchmarkEvent)
	}
}

func BenchmarkSummarizeLoopExecutionHealthLarge(b *testing.B) {
	b.ReportAllocs()
	cfg := defaultExecutionHealthConfig()

	for b.Loop() {
		_ = summarizeLoopExecutionHealth(benchmarkExecutions, benchmarkObserveNow, cfg, 0)
	}
}

func BenchmarkObserverHealth(b *testing.B) {
	ctx := b.Context()
	homeDir := b.TempDir()
	homePaths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
	if err != nil {
		b.Fatal(err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		b.Fatal(err)
	}
	registry, err := globaldb.OpenGlobalDB(ctx, homePaths.DatabaseFile)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := registry.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	now := benchmarkObserveNow
	if err := registry.InsertWorkspace(ctx, compozyworkspace.Workspace{
		ID: "ws-health", Name: "Health", RootDir: filepath.Join(homeDir, "ws"),
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		b.Fatal(err)
	}
	// Seed 200 session directories and sessions (with 5 failures) to mirror real daemon disk/DB state.
	for i := range 200 {
		id := fmt.Sprintf("sess-health-%03d", i)
		dir := filepath.Join(homePaths.SessionsDir, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(store.SessionDBFile(dir), make([]byte, 4096), 0o644); err != nil {
			b.Fatal(err)
		}
		info := store.SessionInfo{
			ID:            id,
			ProfileID:     store.DefaultProfileID,
			Name:          id,
			AgentName:     "coder",
			Provider:      "claude",
			WorkspaceID:   "ws-health",
			State:         string(session.StateStopped),
			RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt:     now.Add(-time.Duration(i) * time.Minute),
			UpdatedAt:     now.Add(-time.Duration(i) * time.Minute),
		}
		if i < 5 {
			info.StopReason = store.StopError
			info.Failure = &store.SessionFailure{Kind: store.FailureProcess, Summary: "exited 1"}
		}
		if err := registry.RegisterSession(ctx, &info); err != nil {
			b.Fatal(err)
		}
	}

	observer, err := New(
		ctx,
		WithRegistry(registry),
		WithHomePaths(homePaths),
		WithNow(func() time.Time { return now }),
		WithSessionSource(&stubSessionSource{sessions: []*session.Info{
			{ID: "sess-live-1", AgentName: "coder", State: session.StateActive},
		}}),
	)
	if err != nil {
		b.Fatal(err)
	}

	b.Run("WarmCache", func(b *testing.B) {
		if _, err := observer.Health(ctx); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			health, err := observer.Health(ctx)
			if err != nil || health.Failures.Total != 5 || health.SessionDBSizeBytes != 200*4096 {
				b.Fatalf("Health() = (%+v, %v)", health, err)
			}
		}
	})

	b.Run("UncachedSessionDBSize", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			size, err := totalSessionDBSize(ctx, homePaths.SessionsDir)
			if err != nil || size != 200*4096 {
				b.Fatalf("totalSessionDBSize() = (%d, %v)", size, err)
			}
		}
	})
}

func buildBenchmarkOpenExecutions(count int) []execution.Execution {
	execs := make([]execution.Execution, 0, count)
	statuses := []execution.Status{
		execution.StatusQueued,
		execution.StatusClaimed,
		execution.StatusStarting,
		execution.StatusRunning,
	}
	origins := []actor.OriginKind{
		actor.OriginKindCLI,
		actor.OriginKindAutomation,
		actor.OriginKindDaemon,
		actor.OriginKindWeb,
	}
	for i := range count {
		nodeID := fmt.Sprintf("node-%02d", i%16)
		gen := int64(1)
		idx := int64(i % 4)
		execs = append(execs, execution.Execution{
			ID:          fmt.Sprintf("exec-%04d", i),
			WorkspaceID: fmt.Sprintf("ws-%02d", i%32),
			LoopRunID:   fmt.Sprintf("run-%03d", i%64),
			Kind:        execution.KindWorker,
			Generation:  &gen,
			NodeID:      &nodeID,
			ItemIndex:   &idx,
			Attempt:     int64((i % 3) + 1),
			Status:      statuses[i%len(statuses)],
			SessionID:   fmt.Sprintf("sess-%04d", i%128),
			Origin:      actor.Origin{Kind: origins[i%len(origins)], Ref: fmt.Sprintf("origin-%d", i)},
			QueuedAt:    benchmarkObserveNow.Add(-time.Duration(i+10) * time.Minute),
			ClaimedAt:   benchmarkObserveNow.Add(-time.Duration(i+8) * time.Minute),
			StartedAt:   benchmarkObserveNow.Add(-time.Duration(i+6) * time.Minute),
		})
	}
	return execs
}
