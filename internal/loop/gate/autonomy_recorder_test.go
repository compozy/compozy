package gate

import (
	"context"
	"testing"

	"github.com/compozy/compozy/internal/tools"
)

type recordingAutonomyRecorder struct{ events []AutonomyEvent }

func (r *recordingAutonomyRecorder) AppendAutonomyEvent(_ context.Context, event AutonomyEvent) error {
	r.events = append(r.events, event)
	return nil
}

func TestEvaluatorRecordsBlockedAutonomy(t *testing.T) {
	t.Parallel()
	recorder := new(recordingAutonomyRecorder)
	evaluator := NewEvaluator(WithAutonomyEventRecorder(recorder))
	evaluator.recordBlockedAutonomy(t.Context(), Gate{ID: "quality_gate"}, GateInput{
		LoopRunID: "run-1", ToolScope: tools.Scope{WorkspaceID: "workspace-1", ProfileID: "profile-1"},
	}, Verdict{Outcome: VerdictOutcomeBlocked})
	if got, want := len(recorder.events), 1; got != want {
		t.Fatalf("autonomy event count = %d, want %d", got, want)
	}
	if event := recorder.events[0]; event.Kind != "blocked" || event.RunID != "run-1" {
		t.Fatalf("autonomy event = %#v, want blocked run event", event)
	}
}
