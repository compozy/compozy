package cases

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAttemptRelations(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, status, session, role, start, want string }{
		{"Should retry a failed attempt", "failed", "second", "", "2026-01-01T04:00:00Z", "retry"},
		{"Should ask again after a normal end", "completed", "second", "", "2026-01-01T04:00:00Z", "again"},
		{"Should resume the same session", "failed", "session-investigator", "", "2026-01-01T04:00:00Z", "resumed"},
		{"Should separate overlapping work", "completed", "second", "", "2026-01-01T01:15:00Z", "separate"},
		{"Should keep a review in another step", "completed", "second", "review", "2026-01-01T04:00:00Z", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			snapshot := flowSnapshot(t, test.status)
			later := snapshot.Attempts[1]
			later.ID, later.SessionID, later.Role, later.StartedAt = "later", test.session, test.role, test.start
			later.EndedAt = "2026-01-01T05:00:00Z"
			snapshot.Attempts = append(snapshot.Attempts, later)
			got := Assemble(snapshot)
			for _, step := range got.Steps {
				for _, attempt := range step.Attempts {
					if attempt.ID == "later" {
						if test.want == "" {
							require.Nil(t, attempt.Relation)
						} else {
							require.NotNil(t, attempt.Relation)
							require.Equal(t, test.want, attempt.Relation.Kind)
						}
						return
					}
				}
			}
			t.Fatal("later attempt missing")
		})
	}
}

func TestSignalOutcomes(t *testing.T) {
	t.Parallel()
	t.Run("Should not attribute shared work to a signal state", func(t *testing.T) {
		t.Parallel()
		snapshot := flowSnapshot(t, "failed")
		snapshot.Summary.Origin.Signals = []Signal{{Key: "A"}, {Key: "B"}}
		snapshot.Attempts[0].SignalKeys = nil
		snapshot.Attempts[1].SignalKeys = []string{"A", "B"}
		snapshot.Attempts[1].Shared = true
		got := Assemble(snapshot)
		for _, signal := range got.Origin.Signals {
			require.Empty(t, signal.State)
			require.Nil(t, signal.Outcome)
		}
		require.Equal(t, 2, got.Counts.Attempts)
	})
	t.Run("Should require confirmation of every signal", func(t *testing.T) {
		t.Parallel()
		snapshot := flowSnapshot(t, "completed")
		snapshot.Summary.Origin.Signals = []Signal{{Key: "A"}, {Key: "B"}}
		snapshot.Outcomes = []OutcomeRecord{
			{
				ID:        "one",
				SignalID:  "signal-A",
				SignalKey: "A",
				Outcome:   Outcome{Kind: "resolved", StatedBy: "origin", At: "2026-01-02T00:00:00Z"},
			},
		}
		got := Assemble(snapshot)
		require.Equal(t, "settled", got.State)
		require.Equal(t, "resolved", got.Origin.Signals[0].State)
		require.Equal(t, "unknown", got.Origin.Signals[1].State)
		snapshot.Outcomes = append(
			snapshot.Outcomes,
			OutcomeRecord{
				ID:        "two",
				SignalID:  "signal-B",
				SignalKey: "B",
				Outcome:   Outcome{Kind: "resolved", StatedBy: "origin", At: "2026-01-02T01:00:00Z"},
			},
		)
		require.Equal(t, "resolved", Assemble(snapshot).State)
	})
	t.Run("Should let a closed pull request replace its earlier open snapshot", func(t *testing.T) {
		t.Parallel()
		snapshot := flowSnapshot(t, "completed")
		snapshot.Outcomes = []OutcomeRecord{
			{
				ID: "open",
				Outcome: Outcome{
					Kind:      "pull_request",
					AttemptID: "investigate",
					At:        "2026-01-02T00:00:00Z",
					URL:       "https://example.invalid/pr/1",
					Artifact:  &Artifact{Ref: "#1", State: "open"},
				},
			},
			{
				ID: "closed",
				Outcome: Outcome{
					Kind:      "pull_request",
					AttemptID: "investigate",
					At:        "2026-01-03T00:00:00Z",
					URL:       "https://example.invalid/pr/1",
					Artifact:  &Artifact{Ref: "#1", State: "closed"},
				},
			},
		}
		got := Assemble(snapshot)
		require.Equal(t, "failed", got.State)
		require.Zero(t, got.Outcome.Strength)
		require.Empty(t, got.OtherOutcomes)
		snapshot.Outcomes = append(snapshot.Outcomes, OutcomeRecord{ID: "other-repository", Outcome: Outcome{
			Kind: "pull_request", AttemptID: "investigate", At: "2026-01-04T00:00:00Z",
			URL: "https://example.invalid/other/pr/1", Artifact: &Artifact{Ref: "#1", State: "open"},
		}})
		got = Assemble(snapshot)
		require.Equal(t, "delivered", got.State)
		require.Equal(t, "https://example.invalid/other/pr/1", got.Outcome.URL)
		require.Len(t, got.OtherOutcomes, 1)
	})
}
