package cases

import "testing"

const statedAt = "2026-01-02T00:00:00Z"

func statement(id, kind, by, attempt, at string) OutcomeRecord {
	return OutcomeRecord{ID: id, Kind: kind, StatedBy: by, AttemptID: attempt, At: at}
}

// Invariant: statements rank by strength and time, retired ones stay only in the events, and a statement
// covers the stalls that began before it. Owner: assembler; suite: TestCaseStatedResults.
func TestCaseStatedResults(t *testing.T) {
	t.Parallel()
	t.Run("Should end at the investigator that stated no action [UT-003]", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{statement("a", StatementNoAction, "agent", "investigate", statedAt)}
		got := Assemble(&s)
		if got.State != "no_action" || got.Steps[2].ChosenAttemptID != "investigate" {
			t.Fatalf("state=%s steps=%+v", got.State, got.Steps)
		}
	})
	t.Run("Should count a stated rejection as a failure and the next attempt as a retry [UT-005 UT-043]",
		func(t *testing.T) {
			t.Parallel()
			s := flowSnapshot(t, "completed")
			next := s.Attempts[1]
			next.ID, next.SessionID, next.StartedAt, next.EndedAt = "second", "session-second",
				"2026-01-01T02:10:00Z", "2026-01-01T02:30:00Z"
			s.Attempts = append(s.Attempts, next)
			silent := Assemble(&s)
			if silent.Counts.Failures != 0 || silent.Counts.Again != 1 {
				t.Fatalf("counts without a statement = %+v", silent.Counts)
			}
			s.Attempts[1].Stated = &Stated{Kind: StatementRejected, By: "agent", At: statedAt}
			got := Assemble(&s)
			if got.Counts.Failures != 1 || got.Counts.Retries != 1 {
				t.Fatalf("counts = %+v", got.Counts)
			}
		})
	t.Run("Should read a recommendation as delivered [UT-008]", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{statement("a", StatementSpecRecommended, "agent", "investigate", statedAt)}
		if got := Assemble(&s); got.State != "delivered" {
			t.Fatalf("state = %s", got.State)
		}
	})
	t.Run("Should rank statements that disagree and keep the rest [UT-045]", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Outcomes = []OutcomeRecord{
			statement("o", StatementResolved, "operator", "", statedAt),
			statement("a", StatementNoAction, "agent", "investigate", "2026-01-03T00:00:00Z"),
		}
		got := Assemble(&s)
		if got.State != "resolved" || got.Outcome.StatedBy != "operator" || len(got.OtherOutcomes) != 1 {
			t.Fatalf("outcome=%+v others=%+v", got.Outcome, got.OtherOutcomes)
		}
		pr := statement("p", "pull_request", "forge", "investigate", statedAt)
		pr.Artifact = &Artifact{State: "open"}
		s.Outcomes = []OutcomeRecord{pr, statement("o", StatementNoAction, "operator", "", "2026-01-03T00:00:00Z")}
		if got := Assemble(&s); got.State != "delivered" {
			t.Fatalf("state = %s, want the pull request above no action", got.State)
		}
	})
	t.Run("Should ignore a retired statement and keep its event [UT-046]", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		old := statement("old", StatementNoAction, "agent", "investigate", statedAt)
		old.Retired = true
		s.Outcomes = []OutcomeRecord{old}
		got := Assemble(&s)
		if got.State != "settled" || got.Outcome != nil {
			t.Fatalf("state=%s outcome=%+v", got.State, got.Outcome)
		}
		events := 0
		for _, event := range got.Events {
			if event.ID == "old" {
				events++
			}
		}
		if events != 1 {
			t.Fatalf("events = %d, want 1", events)
		}
	})
	t.Run("Should keep live work in progress beside the stated result [UT-049]", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "running")
		s.Outcomes = []OutcomeRecord{statement("o", StatementResolved, "operator", "", statedAt)}
		got := Assemble(&s)
		if got.State != "in_progress" || got.Outcome == nil || got.ClosedAt != "" {
			t.Fatalf("state=%s closed=%s", got.State, got.ClosedAt)
		}
		s.Attempts[1].Status = "completed"
		if got := Assemble(&s); got.State != "resolved" || got.ClosedAt == "" {
			t.Fatalf("state=%s closed=%s", got.State, got.ClosedAt)
		}
	})
	for _, test := range []struct{ name, kind, by, stall, want string }{
		{"Should cover an earlier stall with resolved", "resolved", "operator", "2026-01-01T23:00:00Z", "resolved"},
		{"Should cover an earlier stall with no action", "no_action", "operator", "2026-01-01T23:00:00Z", "no_action"},
		{"Should cover an earlier stall with the origin", "resolved", "origin", "2026-01-01T23:00:00Z", "resolved"},
		{"Should count a later stall", "resolved", "operator", "2026-01-02T01:00:00Z", "stalled"},
		{"Should not hide a stall behind an agent", "no_action", "agent", "2026-01-01T23:00:00Z", "stalled"},
		{"Should count a stall without a statement", "", "", "2026-01-01T23:00:00Z", "stalled"},
	} {
		t.Run(test.name+" [UT-050]", func(t *testing.T) {
			t.Parallel()
			s := flowSnapshot(t, "stalled")
			s.Attempts[1].StallSince = test.stall
			if test.kind != "" {
				s.Outcomes = []OutcomeRecord{statement("s", test.kind, test.by, "", statedAt)}
			}
			got := Assemble(&s)
			if got.State != test.want || got.Counts.Stalls != 1 {
				t.Fatalf("state=%s counts=%+v", got.State, got.Counts)
			}
		})
	}
	t.Run("Should make one signal statement a case result only when all signals have one", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "completed")
		s.Summary.Origin.Signals = []Signal{{Key: "A"}, {Key: "B"}}
		s.Attempts[1].SignalKeys = []string{"A", "B"}
		first := statement("a", StatementNoAction, "agent", "investigate", statedAt)
		first.SignalID, first.SignalKey = "signal-a", "A"
		s.Outcomes = []OutcomeRecord{first}
		got := Assemble(&s)
		if got.Outcome != nil || got.Origin.Signals[0].Outcome == nil || got.Origin.Signals[1].Outcome != nil {
			t.Fatalf("outcome=%+v signals=%+v", got.Outcome, got.Origin.Signals)
		}
		second := first
		second.ID, second.SignalID, second.SignalKey = "b", "signal-b", "B"
		s.Outcomes = append(s.Outcomes, second)
		got = Assemble(&s)
		if got.State != "no_action" || got.Outcome == nil || len(got.OtherOutcomes) != 0 {
			t.Fatalf("state=%s outcome=%+v others=%+v", got.State, got.Outcome, got.OtherOutcomes)
		}
	})
	t.Run("Should not keep a signal in progress for a replaced attempt", func(t *testing.T) {
		t.Parallel()
		s := flowSnapshot(t, "running")
		s.Summary.Origin.Signals = []Signal{{Key: "A"}}
		s.Attempts[1].SignalKeys = []string{"A"}
		next := s.Attempts[1]
		next.ID, next.Status, next.StartedAt = "second", "completed", "2026-01-01T02:10:00Z"
		s.Attempts = append(s.Attempts, next)
		if got := Assemble(&s); got.Origin.Signals[0].State == "in_progress" {
			t.Fatalf("signals = %+v", got.Origin.Signals)
		}
	})
}
