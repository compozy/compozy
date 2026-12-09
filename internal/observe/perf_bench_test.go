package observe

import (
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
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
