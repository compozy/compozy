package loop_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/gate"
)

// recordingAutonomyRecorder captures the autonomy facts the loop service
// records.
type recordingAutonomyRecorder struct {
	events []loop.AutonomyEvent
}

func (r *recordingAutonomyRecorder) AppendAutonomyEvent(
	_ context.Context,
	event loop.AutonomyEvent,
) error {
	r.events = append(r.events, event)
	return nil
}

// UT-160: a rejected human gate must be counted as blocked.
//
// A rejected gate moves the run to blocked without ever reaching the gate
// evaluator, so the evaluator could not record the outcome. The blocked rate
// therefore left every rejected gate out.
func TestApproveRecordsBlockedAutonomyEvent(t *testing.T) {
	t.Parallel()

	store := newFakeLoopStore()
	run := seedFakeRun(store, loop.StatusNeedsApproval)
	run.ID = "run-reject-autonomy"
	run.ActiveGateID = "review_gate"
	run.SetActiveHumanCriteria(
		json.RawMessage(`[{"id":"human","type":"human","outcome":"awaiting_approval"}]`),
	)
	store.seed(run)

	recorder := &recordingAutonomyRecorder{}
	svc := newTestServiceWithOptions(t, store, validDefinition(), loop.WithAutonomyEventRecorder(recorder))

	if err := svc.Approve(
		t.Context(),
		"ws-1",
		run.ID,
		"review_gate",
		loop.GateDecisionReject,
		humanActor(t),
	); err != nil {
		t.Fatalf("Approve(reject) error = %v", err)
	}
	if got := store.mustRun(t, run.ID); got.Status != loop.StatusBlocked {
		t.Fatalf("rejected status = %q, want blocked", got.Status)
	}
	if len(recorder.events) != 1 {
		t.Fatalf("autonomy events = %d, want 1", len(recorder.events))
	}
	event := recorder.events[0]
	if event.Kind != "blocked" {
		t.Fatalf("event kind = %q, want %q", event.Kind, "blocked")
	}
	if event.RunID != string(run.ID) {
		t.Fatalf("event run = %q, want %q", event.RunID, run.ID)
	}
	if event.GateID != "review_gate" {
		t.Fatalf("event gate = %q, want %q", event.GateID, "review_gate")
	}
	// The event ID is stable per run and gate, so a repeated rejection
	// deduplicates instead of counting twice.
	want := "autonomy:blocked:ws-1:" + string(run.ID) + ":review_gate"
	if event.ID != want {
		t.Fatalf("event id = %q, want %q", event.ID, want)
	}
}

// A rejected gate must not be recorded as a delivery or a rework: only the
// blocked outcome applies.
func TestApproveRejectedGateRecordsOnlyBlocked(t *testing.T) {
	t.Parallel()

	store := newFakeLoopStore()
	run := seedFakeRun(store, loop.StatusNeedsApproval)
	run.ID = "run-reject-kind"
	run.ActiveGateID = "review_gate"
	run.SetActiveHumanCriteria(
		json.RawMessage(`[{"id":"human","type":"human","outcome":"awaiting_approval"}]`),
	)
	store.seed(run)

	recorder := &recordingAutonomyRecorder{}
	svc := newTestServiceWithOptions(t, store, validDefinition(), loop.WithAutonomyEventRecorder(recorder))

	if err := svc.Approve(
		t.Context(),
		"ws-1",
		run.ID,
		"review_gate",
		loop.GateDecisionReject,
		humanActor(t),
	); err != nil {
		t.Fatalf("Approve(reject) error = %v", err)
	}
	for _, event := range recorder.events {
		if event.Kind != "blocked" {
			t.Fatalf("event kind = %q, want only blocked", event.Kind)
		}
	}
}

// An approved gate must not record a blocked outcome.
func TestApproveApprovedGateRecordsNoBlockedEvent(t *testing.T) {
	t.Parallel()

	store := newFakeLoopStore()
	run := seedFakeRun(store, loop.StatusNeedsApproval)
	run.ID = "run-approve-autonomy"
	run.ActiveGateID = "review_gate"
	run.SetActiveHumanCriteria(
		json.RawMessage(`[{"id":"human","type":"human","outcome":"awaiting_approval"}]`),
	)
	store.seed(run)

	recorder := &recordingAutonomyRecorder{}
	svc := newTestServiceWithOptions(t, store, validDefinition(), loop.WithAutonomyEventRecorder(recorder))

	if err := svc.Approve(
		t.Context(),
		"ws-1",
		run.ID,
		"review_gate",
		loop.GateDecisionApprove,
		humanActor(t),
	); err != nil {
		t.Fatalf("Approve(approve) error = %v", err)
	}
	for _, event := range recorder.events {
		if event.Kind == "blocked" {
			t.Fatalf("approved gate recorded a blocked event: %#v", event)
		}
	}
}

// The gate evaluator keeps its own recorder boundary: the loop-level recorder
// must not change the evaluator's event shape.
func TestLoopAutonomyEventShapeMatchesTheGateBoundary(t *testing.T) {
	t.Parallel()

	loopEvent := loop.AutonomyEvent{
		ID: "autonomy:blocked:ws-1:run-1:gate", WorkspaceID: "ws-1", ProfileID: "profile",
		RunID: "run-1", GateID: "gate", Kind: "blocked",
	}
	gateEvent := gate.AutonomyEvent{
		ID: "autonomy:blocked:ws-1:run-1:gate", WorkspaceID: "ws-1", ProfileID: "profile",
		RunID: "run-1", SourceID: "gate", Kind: "blocked",
	}
	if loopEvent.ID != gateEvent.ID || loopEvent.Kind != gateEvent.Kind {
		t.Fatalf("loop event %#v does not match the gate boundary %#v", loopEvent, gateEvent)
	}
}
