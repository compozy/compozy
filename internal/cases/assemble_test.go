package cases

import (
	"encoding/json/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAssemble(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, childStatus, wantState string }{
		{"Should end at the investigator although the caller replied last", "completed", "settled"},
		{"Should retain the child failure after its caller completes", "failed", "failed"},
		{"Should expose a current path for live work", "running", "in_progress"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := flowSnapshot(t, test.childStatus)
			got := Assemble(s)
			require.Equal(t, test.wantState, got.State)
			require.Equal(t, "Investigator", got.LastAgent.AgentName)
			require.Len(t, got.MainPath, 3)
			require.Equal(t, 2, got.Counts.Attempts)
			require.True(t, got.Worked)
			require.Equal(t, "investigate", got.Steps[2].ChosenAttemptID)
		})
	}
	t.Run("Should assemble the same bytes regardless of input order", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		first, err := json.Marshal(Assemble(s))
		require.NoError(t, err)
		slices.Reverse(s.Attempts)
		second, err := json.Marshal(Assemble(s))
		require.NoError(t, err)
		require.Equal(t, string(first), string(second))
	})
	t.Run("Should keep deleted attempts counted", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts[1].Deleted = true
		got := Assemble(s)
		require.Equal(t, 2, got.Counts.Attempts)
		require.Equal(t, 1, got.Counts.Gaps)
		require.Equal(t, "session_deleted", got.Gaps[0].Kind)
		require.Nil(t, got.Steps[2].Attempts[0].Session)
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
		got := Assemble(s)
		require.Equal(t, 152, got.Counts.Attempts)
		total := 0
		for _, step := range got.Steps {
			total += step.AttemptsTotal
			require.Equal(t, step.AttemptsTotal, len(step.Attempts))
		}
		require.Equal(t, got.Counts.Attempts, total)
	})
	t.Run("Should distinguish a check from work", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Attempts = s.Attempts[:1]
		s.Attempts[0].Kind = "check"
		got := Assemble(s)
		require.False(t, got.Worked)
		require.Equal(t, 1, got.Counts.Attempts)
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
			require.Equal(t, test.want, got)
		})
	}
}

func flowSnapshot(t *testing.T, status string) Snapshot {
	t.Helper()
	return Snapshot{
		Summary: Summary{ID: "case-demo", OpenedAt: "2026-01-01T01:00:00Z", UpdatedAt: "2026-01-01T03:00:00Z"},
		Attempts: []AttemptRecord{
			{
				Attempt: Attempt{
					ID:        "pick",
					Status:    "completed",
					StartedAt: "2026-01-01T01:00:00Z",
					EndedAt:   "2026-01-01T03:00:00Z",
				},
				Kind:      "pick",
				AgentName: "Triage",
				SessionID: "session-triage",
			},
			{
				Attempt: Attempt{
					ID:        "investigate",
					Status:    status,
					StartedAt: "2026-01-01T01:10:00Z",
					EndedAt:   "2026-01-01T02:00:00Z",
				},
				Kind:            "delegated",
				AgentName:       "Investigator",
				SessionID:       "session-investigator",
				CallerAttemptID: "pick",
				CallerSessionID: "session-triage",
			},
		},
	}
}
