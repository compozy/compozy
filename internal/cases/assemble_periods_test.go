package cases

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAssemblePeriods(t *testing.T) {
	t.Parallel()
	t.Run("Should start a regressed period only after confirmation", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{
			{ID: "resolved", Outcome: Outcome{Kind: "resolved", StatedBy: "operator", At: "2026-01-02T00:00:00Z"}},
		}
		s.Sightings = []SightingRecord{{SignalKey: "issue", At: "2026-01-03T00:00:00Z"}}
		got := Assemble(s)
		require.Equal(t, "regressed", got.State)
		require.Len(t, got.Periods, 2)
		require.Equal(t, 1, got.Steps[1].Period)
		require.Nil(t, got.Outcome)
	})
	t.Run("Should keep later child work in the period of its caller", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{
			{ID: "resolved", Outcome: Outcome{Kind: "resolved", StatedBy: "operator", At: "2026-01-02T00:00:00Z"}},
		}
		s.Sightings = []SightingRecord{{SignalKey: "issue", At: "2026-01-03T00:00:00Z"}}
		s.Attempts[1].StartedAt = "2026-01-04T00:00:00Z"
		got := Assemble(s)
		require.Equal(t, 1, got.Steps[2].Period)
	})
	t.Run("Should count sightings after delivery without regression", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{
			{
				ID: "delivered",
				Outcome: Outcome{
					Kind:     "pull_request",
					Artifact: &Artifact{State: "merged"},
					At:       "2026-01-02T00:00:00Z",
				},
			},
		}
		s.Sightings = []SightingRecord{{SignalKey: "issue", At: "2026-01-03T00:00:00Z"}}
		got := Assemble(s)
		require.Equal(t, "delivered", got.State)
		require.Len(t, got.Periods, 1)
		require.Equal(t, 1, got.SeenAgain.Count)
	})
}
