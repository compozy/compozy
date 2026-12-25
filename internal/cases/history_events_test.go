package cases

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Invariant: chronology preserves untimed effects, outcome history and cycles.
// Owner: case assembler; suite: TestCaseHistoryPages.
func TestCaseHistoryEvents(t *testing.T) {
	t.Parallel()
	t.Run("Should place an untimed terminal event after its cause across pages", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 2)
		s.Attempts[0].Status, s.Attempts[0].EndedAt = "interrupted", ""
		s.Attempts[1].Status = "canceled"
		s.Events = []Event{{ID: "stall", Kind: "stalled", At: "2026-01-01T00:00:10Z", AttemptID: s.Attempts[0].ID}}
		service := NewService(&caseLedgerStub{snapshot: s})
		access := AccessFilter{AllProfiles: true, AllWorkspaces: true}
		first, err := service.Events(t.Context(), s.Summary.ID, EventsQuery{Limit: 2}, access)
		if err != nil {
			t.Fatal(err)
		}
		if first.Events[1].ID != "stall" {
			t.Fatalf("first=%+v", first)
		}
		next, err := service.Events(t.Context(), s.Summary.ID, EventsQuery{Limit: 2, Cursor: first.NextCursor}, access)
		if err != nil {
			t.Fatal(err)
		}
		if next.Events[0].Kind != "interrupted" || next.Events[0].At != "" || next.Events[0].Evidence != "unknown" {
			t.Fatalf("next=%+v", next)
		}
	})
	t.Run("Should quote the reply and not repeat the request", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 1)
		s.Attempts[0].Title, s.Attempts[0].Returned = "Find the cause", "The client waits 2 seconds"
		s.Attempts[0].Status, s.Attempts[0].EndedAt = "completed", "2026-01-01T00:05:00Z"
		page, err := NewService(&caseLedgerStub{snapshot: s}).Events(
			t.Context(), s.Summary.ID, EventsQuery{}, AccessFilter{AllProfiles: true, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatal(err)
		}
		end := slices.IndexFunc(page.Events, func(e Event) bool { return e.Kind == "returned" })
		if end < 0 || page.Events[end].Summary != "The client waits 2 seconds" {
			t.Fatalf("events=%+v", page.Events)
		}
	})
	t.Run("Should link a return only for work that ran", func(t *testing.T) {
		t.Parallel()
		for _, session := range []string{"", "child-session"} {
			s := historySnapshot(t, 2)
			s.Attempts[1].Kind, s.Attempts[1].CallerAttemptID = "delegated", s.Attempts[0].ID
			s.Attempts[1].SessionID, s.Attempts[1].EndedAt = session, "2026-01-01T00:05:00Z"
			linked := slices.ContainsFunc(Assemble(&s).Links, func(l Link) bool {
				return l.ID == "return_"+s.Attempts[1].ID
			})
			if linked != (session != "") {
				t.Fatalf("session %q: returned link = %v", session, linked)
			}
		}
	})
	t.Run("Should retain an outcome and its withdrawal with the stated result", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 1)
		o := Outcome{
			Kind:      "resolved",
			Label:     "Resolved",
			At:        "2026-01-01T00:01:00Z",
			AttemptID: s.Attempts[0].ID,
			StatedBy:  "operator",
			Evidence:  "recorded",
		}
		s.Outcomes = []OutcomeRecord{{ID: "result", Outcome: o}}
		s.Events = []Event{
			{
				ID:        "withdrawal",
				Kind:      "withdrawn",
				At:        "2026-01-01T00:02:00Z",
				AttemptID: o.AttemptID,
				Outcome:   &o,
				StatedBy:  "operator",
				Evidence:  "recorded",
			},
		}
		got := Assemble(&s)
		for _, kind := range []string{"outcome", "withdrawn"} {
			index := slices.IndexFunc(got.Events, func(e Event) bool { return e.Kind == kind })
			if index < 0 || got.Events[index].Outcome == nil || got.Events[index].Outcome.Kind != "resolved" {
				t.Fatalf("missing %s: %+v", kind, got.Events)
			}
		}
	})
	t.Run("Should visit each session once when a message closes a cycle", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 3)
		s.Attempts[1].CallerAttemptID = s.Attempts[0].ID
		s.Attempts[1].Kind = "delegated"
		s.Attempts[2].CallerAttemptID = s.Attempts[1].ID
		s.Attempts[2].Kind, s.Attempts[2].SessionID = "prompted", s.Attempts[0].SessionID
		got := readingPath(
			s.Attempts[2].ID,
			s.Attempts,
			map[string]int{s.Attempts[0].ID: 0, s.Attempts[1].ID: 1, s.Attempts[2].ID: 2},
			nil,
		)
		if len(got) != 2 {
			t.Fatalf("path=%v", got)
		}
	})
	t.Run("Should preserve late reply timestamps and operator attention after failure", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 2)
		s.Attempts[1].Kind, s.Attempts[1].CallerAttemptID = "delegated", s.Attempts[0].ID
		s.Attempts[1].Status, s.Attempts[1].WaitingOn = "failed", "operator"
		s.Attempts[1].WaitingFor = &WaitingFor{Since: "2026-01-01T00:01:00Z"}
		got := Assemble(&s)
		if !got.NeedsOperator || got.Counts.Failures != 1 {
			t.Fatalf("case=%+v", got)
		}
		index := slices.IndexFunc(got.Links, func(l Link) bool { return l.Kind == "returned" })
		if index < 0 || got.Links[index].At <= s.Attempts[0].EndedAt {
			t.Fatalf("late reply=%+v", got.Links)
		}
	})
	t.Run("Should keep what a denied attempt asked, and when, out of the case and its events", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 1)
		const asked = "2026-01-01T00:07:00Z"
		s.Attempts[0].Denied, s.Attempts[0].WaitingOn = true, "operator"
		s.Attempts[0].WaitingFor = &WaitingFor{Kind: "permission", Title: "Edit", Since: asked}
		s.Attempts[0].Waits = []Wait{{Kind: "clarify", StartedAt: asked, EndedAt: asked}}
		got, err := json.Marshal(Assemble(&s))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(got), asked) || strings.Contains(string(got), "waiting_for") {
			t.Fatalf("case = %s, want no trace of the request", got)
		}
	})
}
