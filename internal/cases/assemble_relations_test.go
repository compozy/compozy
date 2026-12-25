package cases

import (
	"testing"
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
			got := Assemble(&snapshot)
			for _, step := range got.Steps {
				for _, attempt := range step.Attempts {
					if attempt.ID == "later" {
						if test.want == "" {
							if actual := attempt.Relation; actual != nil {
								t.Fatalf("attempt.Relation = %#v, want nil", actual)
							}
						} else {
							if actual := attempt.Relation; actual == nil {
								t.Fatalf("attempt.Relation = %#v, want non-nil", actual)
							}
							if actual := attempt.Relation.Kind; actual != test.want {
								t.Fatalf("attempt.Relation.Kind = %#v, want %#v", actual, test.want)
							}
						}
						return
					}
				}
			}
			t.Fatal("later attempt missing")
		})
	}
}

// Invariant: a message never moves a session in the path. Its entry keeps the caller and the position (BR-02).
func TestWaitingAttempts(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, laterStatus, wantState string
		notStarted                   bool
	}{
		{"Should keep running work current while a later pick waits", "queued", "needs_operator", true},
		{"Should keep running work current after a later pick is canceled", "canceled", "needs_operator", true},
		{"Should let a later pick replace the work once it starts", "completed", "settled", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := flowSnapshot(t, "waiting")
			s.Attempts[1].WaitingOn, s.Attempts[1].EndedAt = actorOperator, ""
			later := AttemptRecord{
				ID: "later", Kind: "pick", AgentName: "Investigator", SessionID: "session-investigator",
				Status: test.laterStatus, StartedAt: "2026-01-01T02:10:00Z", NotStarted: test.notStarted,
			}
			if test.laterStatus != "queued" {
				later.EndedAt = "2026-01-01T02:20:00Z"
			}
			s.Attempts = append(s.Attempts, later)
			if got := Assemble(&s); got.State != test.wantState {
				t.Fatalf("got.State = %q, want %q", got.State, test.wantState)
			}
		})
	}
}

func TestSessionEntry(t *testing.T) {
	t.Parallel()
	entry := func() []AttemptRecord {
		return []AttemptRecord{
			graphAttempt("triage", "pick", "Triage", "s-triage", "", 1),
			graphAttempt("orchestrate", "delegated", "Orchestrator", "s-orchestrator", "triage", 2),
			graphAttempt("review", "delegated", "Reviewer", "s-reviewer", "orchestrate", 3),
		}
	}
	for _, test := range []struct {
		name, produced string
		later          []AttemptRecord
		attempts       int
	}{
		{
			name: "Should keep the entry when a later message produces the result", produced: "message",
			later:    []AttemptRecord{graphAttempt("message", "prompted", "Orchestrator", "s-orchestrator", "review", 4)},
			attempts: 2,
		},
		{
			name: "Should end a cycle of messages at the entries", produced: "again",
			later: []AttemptRecord{
				graphAttempt("message", "prompted", "Orchestrator", "s-orchestrator", "review", 4),
				graphAttempt("back", "prompted", "Reviewer", "s-reviewer", "message", 5),
				graphAttempt("again", "prompted", "Orchestrator", "s-orchestrator", "back", 6),
			},
			attempts: 3,
		},
		{
			name: "Should keep the entry when a message has the same time", produced: "a-message",
			later:    []AttemptRecord{graphAttempt("a-message", "prompted", "Orchestrator", "s-orchestrator", "review", 2)},
			attempts: 2,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			snapshot := graphSnapshot(append(entry(), test.later...)...)
			snapshot.Outcomes = []OutcomeRecord{{
				ID: "pr", Kind: "pull_request", Artifact: &Artifact{Ref: "#1", State: "open"}, StatedBy: "forge",
				AttemptID: test.produced, At: "2026-01-01T02:00:00Z", Evidence: "recorded",
			}}
			got := Assemble(&snapshot)
			agents := []Step{}
			for _, id := range got.MainPath {
				for _, step := range got.Steps {
					if step.ID == id && step.Kind == "agent" {
						agents = append(agents, step)
					}
				}
			}
			if len(agents) != 2 || agents[0].AgentName != "Triage" || agents[1].AgentName != "Orchestrator" {
				t.Fatalf("path = %+v, want Triage then Orchestrator", agents)
			}
			if agents[1].AttemptsTotal != test.attempts || agents[1].ChosenAttemptID != test.produced {
				t.Fatalf("orchestrator = %+v", agents[1])
			}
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
		got := Assemble(&snapshot)
		for _, signal := range got.Origin.Signals {
			if actual := len(signal.State); actual != 0 {
				t.Fatalf("len(signal.State) = %d, want zero", actual)
			}
			if actual := signal.Outcome; actual != nil {
				t.Fatalf("signal.Outcome = %#v, want nil", actual)
			}
		}
		if actual := got.Counts.Attempts; actual != 2 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 2)
		}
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
				Kind:      "resolved", StatedBy: "origin", At: "2026-01-02T00:00:00Z",
			},
		}
		got := Assemble(&snapshot)
		if actual := got.State; actual != "settled" {
			t.Fatalf("got.State = %#v, want %#v", actual, "settled")
		}
		if actual := got.Origin.Signals[0].State; actual != "resolved" {
			t.Fatalf("got.Origin.Signals[0].State = %#v, want %#v", actual, "resolved")
		}
		if actual := got.Origin.Signals[1].State; actual != "unknown" {
			t.Fatalf("got.Origin.Signals[1].State = %#v, want %#v", actual, "unknown")
		}
		snapshot.Outcomes = append(
			snapshot.Outcomes,
			OutcomeRecord{
				ID:        "two",
				SignalID:  "signal-B",
				SignalKey: "B",
				Kind:      "resolved", StatedBy: "origin", At: "2026-01-02T01:00:00Z",
			},
		)
		if actual := Assemble(&snapshot).State; actual != "resolved" {
			t.Fatalf("Assemble(&snapshot).State = %#v, want %#v", actual, "resolved")
		}
	})
	t.Run("Should let a closed pull request replace its earlier open snapshot", func(t *testing.T) {
		t.Parallel()
		snapshot := flowSnapshot(t, "completed")
		snapshot.Outcomes = []OutcomeRecord{
			{
				ID: "open",

				Kind:      "pull_request",
				AttemptID: "investigate",
				At:        "2026-01-02T00:00:00Z",
				URL:       "https://example.invalid/pr/1",
				Artifact:  &Artifact{Ref: "#1", State: "open"},
			},
			{
				ID: "closed",

				Kind:      "pull_request",
				AttemptID: "investigate",
				At:        "2026-01-03T00:00:00Z",
				URL:       "https://example.invalid/pr/1",
				Artifact:  &Artifact{Ref: "#1", State: "closed"},
			},
		}
		got := Assemble(&snapshot)
		if actual := got.State; actual != "failed" {
			t.Fatalf("got.State = %#v, want %#v", actual, "failed")
		}
		if actual := got.Outcome.Strength; actual != 0 {
			t.Fatalf("got.Outcome.Strength = %v, want zero", actual)
		}
		if actual := len(got.OtherOutcomes); actual != 0 {
			t.Fatalf("len(got.OtherOutcomes) = %d, want zero", actual)
		}
		snapshot.Outcomes = append(snapshot.Outcomes, OutcomeRecord{ID: "other-repository",
			Kind: "pull_request", AttemptID: "investigate", At: "2026-01-04T00:00:00Z",
			URL: "https://example.invalid/other/pr/1", Artifact: &Artifact{Ref: "#1", State: "open"}})
		got = Assemble(&snapshot)
		if actual := got.State; actual != "delivered" {
			t.Fatalf("got.State = %#v, want %#v", actual, "delivered")
		}
		if actual := got.Outcome.URL; actual != "https://example.invalid/other/pr/1" {
			t.Fatalf("got.Outcome.URL = %#v, want %#v", actual, "https://example.invalid/other/pr/1")
		}
		if actual := len(got.OtherOutcomes); actual != 1 {
			t.Fatalf("len(got.OtherOutcomes) = %d, want %d", actual, 1)
		}
	})
}
