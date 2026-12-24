package cases

import (
	"encoding/json/v2"
	"slices"
	"testing"
)

func TestAssemble(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the path of live work when the operator states a result", func(t *testing.T) {
		t.Parallel()
		snapshot := flowSnapshot(t, "running")
		snapshot.Attempts[1].EndedAt = ""
		snapshot.Outcomes = []OutcomeRecord{
			{
				ID:       "stated",
				Kind:     "resolved",
				StatedBy: "operator",
				Strength: 3,
				At:       "2026-01-01T02:30:00Z",
				Evidence: "recorded",
			},
		}
		value := Assemble(&snapshot)
		if value.PathKind != "main" {
			t.Fatalf("path kind = %q", value.PathKind)
		}
		for i := range value.Steps {
			if step := &value.Steps[i]; step.Kind == "agent" && !step.OnMainPath {
				t.Fatalf("step %q is not on the path: %+v", step.AgentName, value.MainPath)
			}
		}
	})
	for _, test := range []struct{ name, childStatus, wantState string }{
		{"Should end at the investigator although the caller replied last", "completed", "settled"},
		{"Should retain the child failure after its caller completes", "failed", "failed"},
		{"Should expose a current path for live work", "running", "in_progress"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := flowSnapshot(t, test.childStatus)
			got := Assemble(&s)
			if actual := got.State; actual != test.wantState {
				t.Fatalf("got.State = %#v, want %#v", actual, test.wantState)
			}
			if actual := got.LastAgent.AgentName; actual != "Investigator" {
				t.Fatalf("got.LastAgent.AgentName = %#v, want %#v", actual, "Investigator")
			}
			if actual := len(got.MainPath); actual != 3 {
				t.Fatalf("len(got.MainPath) = %d, want %d", actual, 3)
			}
			if actual := got.Counts.Attempts; actual != 2 {
				t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 2)
			}
			if actual := got.Worked; !actual {
				t.Fatalf("got.Worked = %v, want true", actual)
			}
			if actual := got.Steps[2].ChosenAttemptID; actual != "investigate" {
				t.Fatalf("got.Steps[2].ChosenAttemptID = %#v, want %#v", actual, "investigate")
			}
		})
	}
	t.Run("Should assemble the same bytes regardless of input order", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		first, err := json.Marshal(Assemble(&s))
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		slices.Reverse(s.Attempts)
		second, err := json.Marshal(Assemble(&s))
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := string(second); actual != string(first) {
			t.Fatalf("string(second) = %#v, want %#v", actual, string(first))
		}
	})
	t.Run("Should keep deleted attempts counted", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts[1].Deleted = true
		got := Assemble(&s)
		if actual := got.Counts.Attempts; actual != 2 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 2)
		}
		if actual := got.Counts.Gaps; actual != 1 {
			t.Fatalf("got.Counts.Gaps = %#v, want %#v", actual, 1)
		}
		if actual := got.Gaps[0].Kind; actual != "session_deleted" {
			t.Fatalf("got.Gaps[0].Kind = %#v, want %#v", actual, "session_deleted")
		}
		if actual := got.Steps[2].Attempts[0].Session; actual != nil {
			t.Fatalf("got.Steps[2].Attempts[0].Session = %#v, want nil", actual)
		}
	})
	t.Run("Should retain all totals for a large step", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		for i := range 150 {
			a := s.Attempts[1]
			a.ID = stableID("attempt", string(rune(i)))
			a.SessionID = a.ID
			s.Attempts = append(s.Attempts, a)
		}
		got := Assemble(&s)
		if actual := got.Counts.Attempts; actual != 152 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 152)
		}
		total := 0
		for _, step := range got.Steps {
			total += step.AttemptsTotal
			if actual := len(step.Attempts); actual != step.AttemptsTotal {
				t.Fatalf("len(step.Attempts) = %#v, want %#v", actual, step.AttemptsTotal)
			}
		}
		if actual := total; actual != got.Counts.Attempts {
			t.Fatalf("total = %#v, want %#v", actual, got.Counts.Attempts)
		}
	})
	t.Run("Should distinguish a check from work", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts = s.Attempts[:1]
		s.Attempts[0].Kind = "check"
		got := Assemble(&s)
		if actual := got.Worked; actual {
			t.Fatalf("got.Worked = %v, want false", actual)
		}
		if actual := got.Counts.Attempts; actual != 1 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 1)
		}
	})
}

func TestOutcomeStrength(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, kind, state, by string
		want                  int
	}{
		{"Should consider an open pull request delivered", "pull_request", "open", "forge", 2},
		{"Should never consider a merge resolved", "pull_request", "merged", "forge", 2},
		{"Should not consider a draft delivered", "pull_request", "draft", "forge", 0},
		{"Should not consider an unknown state delivered", "pull_request", "unknown", "forge", 0},
		{"Should not consider a closed pull request delivered", "pull_request", "closed", "forge", 0},
		{"Should accept operator confirmation", "resolved", "", "operator", 3},
		{"Should refuse agent confirmation", "resolved", "", "agent", 0},
		{"Should conclude no action", "no_action", "", "agent", 1},
		{"Should conclude a spec recommendation", "spec_recommended", "", "agent", 1},
		{"Should preserve an unknown kind without claiming success", "custom", "", "origin", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := outcomeStrength(Outcome{Kind: test.kind, Artifact: &Artifact{State: test.state}, StatedBy: test.by})
			if actual := got; actual != test.want {
				t.Fatalf("got = %#v, want %#v", actual, test.want)
			}
		})
	}
}

func flowSnapshot(t *testing.T, status string) Snapshot {
	t.Helper()
	return Snapshot{
		Summary: Summary{ID: "case-demo", OpenedAt: "2026-01-01T01:00:00Z", UpdatedAt: "2026-01-01T03:00:00Z"},
		Attempts: []AttemptRecord{
			{

				ID:        "pick",
				Status:    "completed",
				StartedAt: "2026-01-01T01:00:00Z",
				EndedAt:   "2026-01-01T03:00:00Z",
				Kind:      "pick",
				AgentName: "Triage",
				SessionID: "session-triage",
			},
			{

				ID:              "investigate",
				Status:          status,
				StartedAt:       "2026-01-01T01:10:00Z",
				EndedAt:         "2026-01-01T02:00:00Z",
				Kind:            "delegated",
				AgentName:       "Investigator",
				SessionID:       "session-investigator",
				CallerAttemptID: "pick",
				CallerSessionID: "session-triage",
			},
		},
	}
}
