package cases

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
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
						Outcome: Outcome{
							Kind:      test.kind,
							Artifact:  &Artifact{State: test.artifact},
							StatedBy:  test.by,
							AttemptID: "investigate",
							At:        "2026-01-01T04:00:00Z",
						},
					},
				}
			}
			got := Assemble(s)
			require.Equal(t, test.want, got.State)
			assertCaseTotals(t, got)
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
		s.Outcomes = []OutcomeRecord{{ID: "pr", Outcome: Outcome{Kind: "pull_request", AttemptID: parent.ID,
			Artifact: &Artifact{State: "open"}, At: parent.EndedAt, StatedBy: "forge"}}}
		got := Assemble(s)
		require.Len(t, got.MainPath, 6)
		require.Equal(t, "Implementer", got.LastAgent.AgentName)
		require.Equal(t, "delivered", got.State)
		require.Equal(t, 4, got.Counts.Attempts)
		assertCaseTotals(t, got)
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
		s.Outcomes = []OutcomeRecord{{ID: "pr", Outcome: Outcome{
			Kind: "pull_request", AttemptID: coder.ID, Artifact: &Artifact{State: "open"},
			At: coder.EndedAt, StatedBy: "forge",
		}}}
		got := Assemble(s)
		require.Len(t, got.MainPath, 5)
		require.Equal(t, "Coder", got.LastAgent.AgentName)
		require.Equal(t, "delivered", got.State)
		require.Empty(t, got.Links)
		assertCaseTotals(t, got)
	})
	t.Run("Should keep work inside the selected session as one attempt", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts = s.Attempts[:1]
		s.Outcomes = []OutcomeRecord{{ID: "pr", Outcome: Outcome{
			Kind: "pull_request", AttemptID: "pick", Artifact: &Artifact{State: "merged"},
			At: "2026-01-01T03:00:00Z", StatedBy: "forge",
		}}}
		got := Assemble(s)
		require.Equal(t, 1, got.Counts.Attempts)
		require.Equal(t, "Triage", got.LastAgent.AgentName)
		require.Equal(t, "delivered", got.State)
		require.Len(t, got.MainPath, 3)
		assertCaseTotals(t, got)
	})
	t.Run("Should preserve an unfamiliar origin without changing the path", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Summary.Origin.Kind, s.Summary.Origin.Label = "custom_monitor", "Custom monitor"
		got := Assemble(s)
		require.Equal(t, "custom_monitor", got.Origin.Kind)
		require.Equal(t, "Custom monitor", got.Origin.Label)
		require.Equal(t, "Investigator", got.LastAgent.AgentName)
		assertCaseTotals(t, got)
	})
	t.Run("Should rank equal outcomes by time and ID", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		for _, id := range []string{"z", "a", "m"} {
			s.Outcomes = append(
				s.Outcomes,
				OutcomeRecord{
					ID: id,
					Outcome: Outcome{
						Kind:      "custom",
						Strength:  2,
						Label:     id,
						At:        "2026-01-01T04:00:00Z",
						AttemptID: "investigate",
					},
				},
			)
		}
		got := Assemble(s)
		require.Equal(t, "a", got.Outcome.Label)
		require.Len(t, got.OtherOutcomes, 2)
		require.Equal(t, "delivered", got.State)
	})
	t.Run("Should group the check and pick without inventing a retry", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		check := s.Attempts[0]
		check.ID, check.Kind, check.EndedAt = "check", "check", "2026-01-01T00:59:00Z"
		check.StartedAt = "2026-01-01T00:58:00Z"
		s.Attempts[0].CallerAttemptID, s.Attempts[0].CallerSessionID = check.ID, check.SessionID
		s.Attempts = append(s.Attempts, check)
		got := Assemble(s)
		require.Equal(t, 2, got.Steps[1].AttemptsTotal)
		require.Empty(t, got.Steps[1].RelationCounts)
		assertCaseTotals(t, got)
	})
	t.Run("Should terminate cycles without losing attempts", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts[0].CallerAttemptID = "investigate"
		got := Assemble(s)
		require.Equal(t, 2, got.Counts.Attempts)
		require.LessOrEqual(t, len(got.MainPath), 3)
		assertCaseTotals(t, got)
	})
	t.Run("Should keep a missing caller as a gap without a fabricated link", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts[1].CallerAttemptID = "missing"
		got := Assemble(s)
		require.Equal(t, 2, got.Counts.Attempts)
		require.Equal(t, "link_missing", got.Gaps[0].Kind)
		require.Empty(t, got.Links)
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
			got := Assemble(s)
			assertCaseTotals(t, got)
			first, err := json.Marshal(got, json.Deterministic(true))
			require.NoError(t, err)
			slices.Reverse(s.Attempts)
			second, err := json.Marshal(Assemble(s), json.Deterministic(true))
			require.NoError(t, err)
			require.Equal(t, string(first), string(second))
		}
	})
}

func assertCaseTotals(t *testing.T, value Case) {
	t.Helper()
	attempts, failures, attention := 0, 0, 0
	for _, step := range value.Steps {
		total := 0
		for _, count := range step.StatusTotals {
			total += count
		}
		require.Equal(t, step.AttemptsTotal, total)
		attempts += total
		failures += step.StatusTotals["failed"]
		attention += step.WaitingOperator
		for _, attempt := range step.Attempts {
			require.GreaterOrEqual(t, statusRank(effectiveStatus(attempt)), statusRank(step.WorstStatus))
		}
	}
	require.Equal(t, value.Counts.Attempts, attempts)
	require.Equal(t, value.Counts.Failures, failures)
	require.Equal(t, value.Counts.WaitingOperator, attention)
	for _, link := range value.Links {
		if link.Evidence == "recorded" {
			require.NotEmpty(t, link.SourceField)
		}
		if link.Evidence == "derived" {
			require.NotEmpty(t, link.Rule)
		}
	}
}
