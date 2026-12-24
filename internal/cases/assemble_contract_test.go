package cases

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"
)

func TestCaseStatePrecedence(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, status, waiting, kind, artifact, by, want string
	}{
		{"Should prioritize operator attention over live work", "running", "operator", "resolved", "", "operator", "needs_operator"},
		{"Should prioritize running work over resolution", "running", "", "resolved", "", "operator", "in_progress"},
		{"Should prioritize a stall over delivery", "stalled", "", "pull_request", "open", "forge", "stalled"},
		{"Should honor origin confirmation", "completed", "", "resolved", "", "origin", "resolved"},
		{"Should read a merge as delivered", "completed", "", "pull_request", "merged", "forge", "delivered"},
		{"Should preserve no action", "completed", "", "no_action", "", "agent", "no_action"},
		{"Should preserve a closed pull request failure", "completed", "", "pull_request", "closed", "forge", "failed"},
		{"Should not claim a draft as delivery", "completed", "", "pull_request", "draft", "forge", "settled"},
		{"Should not claim an unknown artifact as delivery", "completed", "", "pull_request", "unknown", "forge", "settled"},
		{"Should preserve an unknown attempt", "unknown", "", "", "", "", "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := flowSnapshot(t, test.status)
			s.Attempts[1].WaitingOn = test.waiting
			if test.kind != "" {
				s.Outcomes = []OutcomeRecord{
					{
						ID: "result",

						Kind:      test.kind,
						Artifact:  &Artifact{State: test.artifact},
						StatedBy:  test.by,
						AttemptID: "investigate",
						At:        "2026-01-01T04:00:00Z",
					},
				}
			}
			got := Assemble(&s)
			if actual := got.State; actual != test.want {
				t.Fatalf("got.State = %#v, want %#v", actual, test.want)
			}
			assertCaseTotals(t, &got)
		})
	}
}

func TestCasePathContract(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the complete delivery chain", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		parent := s.Attempts[1]
		for i, agent := range []string{"Orchestrator", "Implementer"} {
			a := parent
			a.ID, a.SessionID, a.AgentName = agent, "session-"+agent, agent
			a.CallerAttemptID, a.CallerSessionID = parent.ID, parent.SessionID
			a.StartedAt = fmt.Sprintf("2026-01-01T01:%d0:00Z", i+2)
			a.EndedAt = "2026-01-01T02:00:00Z"
			s.Attempts = append(s.Attempts, a)
			s.Links = append(
				s.Links,
				Link{
					ID:          "link-" + agent,
					From:        parent.ID,
					To:          a.ID,
					Kind:        "delegated",
					Evidence:    "recorded",
					SourceField: "case_attempts.caller_attempt_id",
				},
			)
			parent = a
		}
		s.Outcomes = []OutcomeRecord{{ID: "pr", Kind: "pull_request", AttemptID: parent.ID,
			Artifact: &Artifact{State: "open"}, At: parent.EndedAt, StatedBy: "forge"}}
		got := Assemble(&s)
		if actual := len(got.MainPath); actual != 6 {
			t.Fatalf("len(got.MainPath) = %d, want %d", actual, 6)
		}
		if actual := got.LastAgent.AgentName; actual != "Implementer" {
			t.Fatalf("got.LastAgent.AgentName = %#v, want %#v", actual, "Implementer")
		}
		if actual := got.State; actual != "delivered" {
			t.Fatalf("got.State = %#v, want %#v", actual, "delivered")
		}
		if actual := got.Counts.Attempts; actual != 4 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 4)
		}
		assertCaseTotals(t, &got)
	})
	t.Run("Should include completed siblings without fabricating a handoff", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		investigator := s.Attempts[1]
		investigator.EndedAt = "2026-01-01T01:20:00Z"
		s.Attempts[1] = investigator
		coder := investigator
		coder.ID, coder.SessionID, coder.AgentName = "code", "session-code", "Coder"
		coder.StartedAt, coder.EndedAt = "2026-01-01T01:30:00Z", "2026-01-01T02:00:00Z"
		s.Attempts = append(s.Attempts, coder)
		s.Outcomes = []OutcomeRecord{{ID: "pr",
			Kind: "pull_request", AttemptID: coder.ID, Artifact: &Artifact{State: "open"},
			At: coder.EndedAt, StatedBy: "forge"}}
		got := Assemble(&s)
		if actual := len(got.MainPath); actual != 5 {
			t.Fatalf("len(got.MainPath) = %d, want %d", actual, 5)
		}
		if actual := got.LastAgent.AgentName; actual != "Coder" {
			t.Fatalf("got.LastAgent.AgentName = %#v, want %#v", actual, "Coder")
		}
		if actual := got.State; actual != "delivered" {
			t.Fatalf("got.State = %#v, want %#v", actual, "delivered")
		}
		returns := 0
		for _, link := range got.Links {
			switch {
			case link.Kind == kindReturned && link.To == investigator.CallerAttemptID:
				returns++
			case link.Kind == "collected" && link.From == got.Steps[0].ID:
			default:
				t.Fatalf("got link %#v, want only returns to the caller and work from the origin", link)
			}
		}
		if returns != 2 {
			t.Fatalf("returns = %d, want one return per completed sibling", returns)
		}
		assertCaseTotals(t, &got)
	})
	t.Run("Should keep work inside the selected session as one attempt", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts = s.Attempts[:1]
		s.Outcomes = []OutcomeRecord{{ID: "pr",
			Kind: "pull_request", AttemptID: "pick", Artifact: &Artifact{State: "merged"},
			At: "2026-01-01T03:00:00Z", StatedBy: "forge"}}
		got := Assemble(&s)
		if actual := got.Counts.Attempts; actual != 1 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 1)
		}
		if actual := got.LastAgent.AgentName; actual != "Triage" {
			t.Fatalf("got.LastAgent.AgentName = %#v, want %#v", actual, "Triage")
		}
		if actual := got.State; actual != "delivered" {
			t.Fatalf("got.State = %#v, want %#v", actual, "delivered")
		}
		if actual := len(got.MainPath); actual != 3 {
			t.Fatalf("len(got.MainPath) = %d, want %d", actual, 3)
		}
		assertCaseTotals(t, &got)
	})
	t.Run("Should preserve an unfamiliar origin without changing the path", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Summary.Origin.Kind, s.Summary.Origin.Label = "custom_monitor", "Custom monitor"
		got := Assemble(&s)
		if actual := got.Origin.Kind; actual != "custom_monitor" {
			t.Fatalf("got.Origin.Kind = %#v, want %#v", actual, "custom_monitor")
		}
		if actual := got.Origin.Label; actual != "Custom monitor" {
			t.Fatalf("got.Origin.Label = %#v, want %#v", actual, "Custom monitor")
		}
		if actual := got.LastAgent.AgentName; actual != "Investigator" {
			t.Fatalf("got.LastAgent.AgentName = %#v, want %#v", actual, "Investigator")
		}
		assertCaseTotals(t, &got)
	})
	t.Run("Should rank equal outcomes by time and ID", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		for _, id := range []string{"z", "a", "m"} {
			s.Outcomes = append(
				s.Outcomes,
				OutcomeRecord{
					ID: id,

					Kind:      "custom",
					Strength:  2,
					Label:     id,
					At:        "2026-01-01T04:00:00Z",
					AttemptID: "investigate",
				},
			)
		}
		got := Assemble(&s)
		if actual := got.Outcome.Label; actual != "a" {
			t.Fatalf("got.Outcome.Label = %#v, want %#v", actual, "a")
		}
		if actual := len(got.OtherOutcomes); actual != 2 {
			t.Fatalf("len(got.OtherOutcomes) = %d, want %d", actual, 2)
		}
		if actual := got.State; actual != "delivered" {
			t.Fatalf("got.State = %#v, want %#v", actual, "delivered")
		}
	})
	t.Run("Should group the check and pick without inventing a retry", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		check := s.Attempts[0]
		check.ID, check.Kind, check.EndedAt = "check", "check", "2026-01-01T00:59:00Z"
		check.StartedAt = "2026-01-01T00:58:00Z"
		s.Attempts[0].CallerAttemptID, s.Attempts[0].CallerSessionID = check.ID, check.SessionID
		s.Attempts = append(s.Attempts, check)
		got := Assemble(&s)
		if actual := got.Steps[1].AttemptsTotal; actual != 2 {
			t.Fatalf("got.Steps[1].AttemptsTotal = %#v, want %#v", actual, 2)
		}
		if actual := len(got.Steps[1].RelationCounts); actual != 0 {
			t.Fatalf("len(got.Steps[1].RelationCounts) = %d, want zero", actual)
		}
		assertCaseTotals(t, &got)
	})
	t.Run("Should terminate cycles without losing attempts", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts[0].CallerAttemptID = "investigate"
		got := Assemble(&s)
		if actual := got.Counts.Attempts; actual != 2 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 2)
		}
		if actual := len(got.MainPath); actual > 3 {
			t.Fatalf("len(got.MainPath) = %v, want at most %v", actual, 3)
		}
		assertCaseTotals(t, &got)
	})
	t.Run("Should keep a missing caller as a gap without a fabricated link", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts[1].CallerAttemptID = "missing"
		got := Assemble(&s)
		if actual := got.Counts.Attempts; actual != 2 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 2)
		}
		if actual := got.Gaps[0].Kind; actual != "link_missing" {
			t.Fatalf("got.Gaps[0].Kind = %#v, want %#v", actual, "link_missing")
		}
		for _, link := range got.Links {
			if link.Kind != "collected" || link.From != got.Steps[0].ID || link.To != s.Attempts[0].ID {
				t.Fatalf("got link %#v, want only the origin of the first attempt", link)
			}
		}
	})
	t.Run("Should preserve totals and deterministic bytes across generated snapshots", func(t *testing.T) {
		t.Parallel()
		for n := 1; n <= 32; n++ {
			s := flowSnapshot(t, "completed")
			for i := range n {
				a := s.Attempts[1]
				a.ID, a.SessionID = fmt.Sprintf("child-%03d", i), fmt.Sprintf("session-%03d", i)
				if i%3 == 0 {
					a.Status = "failed"
				}
				if i%5 == 0 {
					a.Deleted = true
				}
				s.Attempts = append(s.Attempts, a)
			}
			got := Assemble(&s)
			assertCaseTotals(t, &got)
			first, err := json.Marshal(got, json.Deterministic(true))
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			slices.Reverse(s.Attempts)
			second, err := json.Marshal(Assemble(&s), json.Deterministic(true))
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			if actual := string(second); actual != string(first) {
				t.Fatalf("string(second) = %#v, want %#v", actual, string(first))
			}
		}
	})
}

func assertCaseTotals(t *testing.T, value *Case) {
	t.Helper()
	attempts, failures, attention := 0, 0, 0
	for _, step := range value.Steps {
		total := 0
		for _, count := range step.StatusTotals {
			total += count
		}
		if actual := total; actual != step.AttemptsTotal {
			t.Fatalf("total = %#v, want %#v", actual, step.AttemptsTotal)
		}
		attempts += total
		failures += step.StatusTotals["failed"]
		attention += step.WaitingOperator
		for _, attempt := range step.Attempts {
			if actual := statusRank(effectiveStatus(attempt)); actual < statusRank(step.WorstStatus) {
				t.Fatalf(
					"statusRank(effectiveStatus(attempt)) = %v, want at least %v",
					actual,
					statusRank(step.WorstStatus),
				)
			}
		}
	}
	if actual := attempts; actual != value.Counts.Attempts {
		t.Fatalf("attempts = %#v, want %#v", actual, value.Counts.Attempts)
	}
	if actual := failures; actual != value.Counts.Failures {
		t.Fatalf("failures = %#v, want %#v", actual, value.Counts.Failures)
	}
	if actual := attention; actual != value.Counts.WaitingOperator {
		t.Fatalf("attention = %#v, want %#v", actual, value.Counts.WaitingOperator)
	}
	for _, link := range value.Links {
		if link.Evidence == "recorded" {
			if actual := len(link.SourceField); actual == 0 {
				t.Fatalf("len(link.SourceField) = %d, want nonzero", actual)
			}
		}
		if link.Evidence == "derived" {
			if actual := len(link.Rule); actual == 0 {
				t.Fatalf("len(link.Rule) = %d, want nonzero", actual)
			}
		}
	}
}
