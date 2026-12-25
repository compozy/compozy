package cases

import (
	"testing"
)

func TestAssemblePeriods(t *testing.T) {
	t.Parallel()
	t.Run("Should start a regressed period only after confirmation", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{
			{ID: "resolved", Kind: "resolved", StatedBy: "operator", At: "2026-01-02T00:00:00Z"},
			{ID: "confirmed", Kind: "resolved", StatedBy: "operator", At: "2026-01-02T12:00:00Z"},
		}
		s.Sightings = []SightingRecord{{SignalKey: "issue", At: "2026-01-03T00:00:00Z"}}
		got := Assemble(&s)
		if actual := got.State; actual != "regressed" {
			t.Fatalf("got.State = %#v, want %#v", actual, "regressed")
		}
		if actual := len(got.Periods); actual != 2 {
			t.Fatalf("len(got.Periods) = %d, want %d", actual, 2)
		}
		if first := got.Periods[0]; first.ResolvedAt != "2026-01-02T00:00:00Z" ||
			first.EndedAt != "2026-01-03T00:00:00Z" || got.Periods[1].ResolvedAt != "" {
			t.Fatalf("periods = %+v, want the first result and the next sighting apart", got.Periods)
		}
		if actual := got.Steps[1].Period; actual != 1 {
			t.Fatalf("got.Steps[1].Period = %#v, want %#v", actual, 1)
		}
		if actual := got.Outcome; actual != nil {
			t.Fatalf("got.Outcome = %#v, want nil", actual)
		}
	})
	t.Run("Should keep later child work in the period of its caller", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{
			{ID: "resolved", Kind: "resolved", StatedBy: "operator", At: "2026-01-02T00:00:00Z"},
		}
		s.Sightings = []SightingRecord{{SignalKey: "issue", At: "2026-01-03T00:00:00Z"}}
		s.Attempts[1].StartedAt = "2026-01-04T00:00:00Z"
		got := Assemble(&s)
		if actual := got.Steps[2].Period; actual != 1 {
			t.Fatalf("got.Steps[2].Period = %#v, want %#v", actual, 1)
		}
	})
	t.Run("Should count sightings after delivery without regression", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{
			{
				ID: "delivered",

				Kind:     "pull_request",
				Artifact: &Artifact{State: "merged"},
				At:       "2026-01-02T00:00:00Z",
			},
		}
		s.Sightings = []SightingRecord{{SignalKey: "issue", At: "2026-01-03T00:00:00Z"}}
		got := Assemble(&s)
		if actual := got.State; actual != "delivered" {
			t.Fatalf("got.State = %#v, want %#v", actual, "delivered")
		}
		if actual := len(got.Periods); actual != 1 {
			t.Fatalf("len(got.Periods) = %d, want %d", actual, 1)
		}
		if actual := got.SeenAgain.Count; actual != 1 {
			t.Fatalf("got.SeenAgain.Count = %#v, want %#v", actual, 1)
		}
	})
}
