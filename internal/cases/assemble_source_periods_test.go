package cases

import (
	"fmt"
	"testing"
)

func TestSourceSignalPeriods(t *testing.T) {
	t.Parallel()
	snapshot := flowSnapshot(t, "completed")
	snapshot.Summary.Origin.Signals = []Signal{{Key: "A"}, {Key: "B"}}
	snapshot.Outcomes = []OutcomeRecord{
		{ID: "a", SignalID: "a", SignalKey: "A", Outcome: Outcome{
			Kind: "resolved", StatedBy: "origin", At: "2026-01-02T00:00:00Z"}},
		{ID: "b", SignalID: "b", SignalKey: "B", Outcome: Outcome{
			Kind: "resolved", StatedBy: "origin", At: "2026-01-02T01:00:00Z"}},
	}
	snapshot.Sightings = []SightingRecord{{SignalKey: "A", At: "2026-01-03T00:00:00Z"}}
	got := Assemble(snapshot)
	if got.State != "regressed" || len(got.Periods) != 2 {
		t.Fatalf("return after full origin confirmation: %+v", got)
	}
	if got.Origin.Signals[0].Outcome != nil || got.Origin.Signals[1].Outcome == nil {
		t.Fatalf("signal outcomes cross occurrence boundaries: %+v", got.Origin.Signals)
	}
	snapshot.Attempts[1].Status = "running"
	snapshot.Attempts[1].StartedAt = "2026-01-04T00:00:00Z"
	if got := Assemble(snapshot); got.State != "in_progress" || len(got.Periods) != 2 {
		t.Fatalf("live work from the first period disappeared: %+v", got)
	}
	snapshot.Attempts[1].Status = "completed"
	later := snapshot.Attempts[0]
	later.ID, later.CallerAttemptID = "new-pick", ""
	later.StartedAt, later.EndedAt, later.Status = "2026-01-03T01:00:00Z", "", "running"
	snapshot.Attempts = append(snapshot.Attempts, later)
	got = Assemble(snapshot)
	if got.State != "in_progress" || len(got.Periods) != 2 {
		t.Fatalf("new work after regression: %+v", got)
	}
	triageSteps := 0
	for _, step := range got.Steps {
		if step.AgentName == "Triage" {
			triageSteps++
		}
	}
	if triageSteps != 2 {
		t.Fatalf("same agent crossed period boundaries: %d steps", triageSteps)
	}
	snapshot.Attempts = snapshot.Attempts[:2]
	snapshot.Outcomes = snapshot.Outcomes[:1]
	got = Assemble(snapshot)
	if len(got.Periods) != 1 || got.State == "resolved" || got.State == "regressed" {
		t.Fatalf("one resolved signal confirmed the entire case: %+v", got)
	}
}

func TestEarlierPeriodLiveWork(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, status, waitingOn, state string
		needsOperator                  bool
	}{
		{"Should ask for the operator", "waiting", "operator", "needs_operator", true},
		{"Should stay in progress", "running", "", "in_progress", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			snapshot := flowSnapshot(t, test.status)
			snapshot.Attempts[1].WaitingOn, snapshot.Attempts[1].EndedAt = test.waitingOn, ""
			snapshot.Outcomes = []OutcomeRecord{{ID: "fix", Outcome: Outcome{
				Kind: "resolved", StatedBy: "operator", At: "2026-01-02T00:00:00Z"}}}
			snapshot.Sightings = []SightingRecord{{SignalKey: "A", At: "2026-01-03T00:00:00Z"}}
			got := Assemble(snapshot)
			if got.State != test.state || got.NeedsOperator != test.needsOperator || len(got.Periods) != 2 {
				t.Fatalf("earlier live work: %+v", got)
			}
			if got.LastAgent == nil || got.LastAgent.AgentName != "Investigator" || got.ClosedAt != "" {
				t.Fatalf("current agent disagrees with the state: %+v", got)
			}
		})
	}
}

func TestSignalBatchStates(t *testing.T) {
	t.Parallel()
	snapshot := flowSnapshot(t, "failed")
	snapshot.Summary.Origin.Signals = []Signal{{Key: "A"}, {Key: "B"}, {Key: "C"}}
	snapshot.Attempts[0].SignalKeys = nil
	snapshot.Attempts[1].SignalKeys = []string{"A"}
	snapshot.Attempts[1].SignalEvidence = "derived"
	shared := snapshot.Attempts[1]
	shared.ID, shared.Shared, shared.SignalKeys = "shared", true, []string{"B", "C"}
	snapshot.Attempts = append(snapshot.Attempts, shared)
	snapshot.Outcomes = []OutcomeRecord{{ID: "c", SignalID: "c", SignalKey: "C", Outcome: Outcome{
		Kind: "resolved", StatedBy: "origin", At: "2026-01-02T00:00:00Z"}}}
	got := Assemble(snapshot)
	signals := got.Origin.Signals
	if signals[0].State != "failed" || signals[0].StateEvidence != "derived" || signals[1].State != "" ||
		signals[2].State != "resolved" || signals[2].Outcome == nil || got.State == "resolved" {
		t.Fatalf("batch signal states: %+v", signals)
	}
}

func TestSourceReturnAfterDelivery(t *testing.T) {
	t.Parallel()
	snapshot := flowSnapshot(t, "completed")
	snapshot.Outcomes = []OutcomeRecord{{ID: "delivery", Outcome: Outcome{
		Kind: "pull_request", Artifact: &Artifact{State: "open"}, At: "2026-01-02T00:00:00Z"}}}
	snapshot.Sightings = []SightingRecord{{SignalKey: "A", At: "2026-01-03T00:00:00Z"}}
	got := Assemble(snapshot)
	if got.State != "delivered" || len(got.Periods) != 1 || got.SeenAgain == nil || got.SeenAgain.Count != 1 {
		t.Fatalf("return after delivery became regression: %+v", got)
	}
}

func TestCaseSpecRecommendationGroup(t *testing.T) {
	t.Parallel()
	snapshot := flowSnapshot(t, "completed")
	for i := range 8 {
		attempt := snapshot.Attempts[1]
		attempt.ID = fmt.Sprintf("slice-%d", i)
		attempt.SessionID = fmt.Sprintf("session-slice-%d", i)
		attempt.AgentName, attempt.Role = "Implementer", "implementation"
		attempt.CallerAttemptID, attempt.CallerSessionID = "investigate", "session-investigator"
		attempt.StartedAt, attempt.EndedAt = "2026-01-01T02:00:00Z", "2026-01-01T03:00:00Z"
		snapshot.Attempts = append(snapshot.Attempts, attempt)
	}
	snapshot.Outcomes = []OutcomeRecord{{ID: "spec", Outcome: Outcome{
		Kind: "spec_recommended", StatedBy: "agent", AttemptID: "investigate",
		Label: "Handed to Spec Cycle", At: "2026-01-01T04:00:00Z"}}}
	got := Assemble(snapshot)
	if got.State != "delivered" || got.Outcome == nil || got.Outcome.Strength != 1 {
		t.Fatalf("spec recommendation lost its strength: %+v", got)
	}
	for _, step := range got.Steps {
		if step.AgentName == "Implementer" {
			if step.AttemptsTotal != 8 {
				t.Fatalf("slice group count=%d", step.AttemptsTotal)
			}
			return
		}
	}
	t.Fatal("linked slice group missing")
}
