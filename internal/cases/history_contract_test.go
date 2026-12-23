package cases

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
)

// Invariant: complete step totals survive pagination and extras never repeat.
// Owner: cases service; suite: TestCaseServiceAccess and TestAttemptRelations.
func TestCaseHistoryPages(t *testing.T) {
	t.Parallel()
	t.Run("Should include a selected attempt once across all 128 attempts", func(t *testing.T) {
		t.Parallel()
		snapshot := historySnapshot(t, 128)
		service := NewService(&caseLedgerStub{snapshot: snapshot})
		access := AccessFilter{AllProfiles: true, AllWorkspaces: true}
		value, err := service.Get(t.Context(), snapshot.Summary.ID, access, "attempt-047")
		if err != nil {
			t.Fatal(err)
		}
		step := value.Steps[1]
		if step.AttemptsTotal != 128 ||
			!slices.ContainsFunc(step.Attempts, func(a Attempt) bool { return a.ID == "attempt-047" }) {
			t.Fatalf("selected first page: %+v", step)
		}
		seen := map[string]bool{}
		cursor := ""
		for {
			page, err := service.Attempts(
				t.Context(),
				value.ID,
				AttemptsQuery{StepID: step.ID, AttemptID: "attempt-047", Cursor: cursor},
				access,
			)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != 128 {
				t.Fatalf("total=%d", page.Total)
			}
			for _, a := range page.Attempts {
				if seen[a.ID] {
					t.Fatalf("duplicate %s", a.ID)
				}
				seen[a.ID] = true
			}
			cursor = page.NextCursor
			if cursor == "" {
				break
			}
		}
		if len(seen) != 128 {
			t.Fatalf("read %d attempts", len(seen))
		}
		plain, err := service.Attempts(t.Context(), value.ID, AttemptsQuery{StepID: step.ID}, access)
		if err != nil {
			t.Fatal(err)
		}
		unknown, err := service.Attempts(
			t.Context(),
			value.ID,
			AttemptsQuery{StepID: step.ID, AttemptID: "foreign"},
			access,
		)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(plain, unknown) {
			t.Fatal("unknown selection changed the response")
		}
	})
	t.Run("Should bind event cursors to revision filters and access", func(t *testing.T) {
		t.Parallel()
		ledger := &caseLedgerStub{snapshot: historySnapshot(t, 4)}
		service := NewService(ledger)
		access := AccessFilter{AllProfiles: true, AllWorkspaces: true}
		page, err := service.Events(t.Context(), ledger.snapshot.Summary.ID, EventsQuery{Limit: 2}, access)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 8 || page.NextCursor == "" {
			t.Fatalf("page=%+v", page)
		}
		end, err := service.Events(t.Context(), ledger.snapshot.Summary.ID, EventsQuery{Limit: 2, From: "end"}, access)
		if err != nil {
			t.Fatal(err)
		}
		if len(end.Events) != 2 || end.NextCursor != "" || end.Events[1].AttemptID != "attempt-003" {
			t.Fatalf("end=%+v", end)
		}
		_, err = service.Events(
			t.Context(),
			ledger.snapshot.Summary.ID,
			EventsQuery{Cursor: page.NextCursor, Kinds: []string{"returned"}},
			access,
		)
		if !errors.Is(err, ErrCursorInvalid) {
			t.Fatalf("filter cursor error=%v", err)
		}
		ledger.snapshot.Revision++
		_, err = service.Events(t.Context(), ledger.snapshot.Summary.ID, EventsQuery{Cursor: page.NextCursor}, access)
		if !errors.Is(err, ErrCursorInvalid) {
			t.Fatalf("revision cursor error=%v", err)
		}
	})
	t.Run("Should preserve historical stalls without keeping a resumed case stalled", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 2)
		s.Attempts[0].Status, s.Attempts[0].EndedAt = "stalled", ""
		s.Attempts[1].SessionID = s.Attempts[0].SessionID
		got := Assemble(s)
		if got.State == "stalled" || got.Counts.Stalls != 1 {
			t.Fatalf("state=%s counts=%+v", got.State, got.Counts)
		}
		if got.Steps[1].Attempts[1].Relation.Kind != "resumed" {
			t.Fatalf("relation=%+v", got.Steps[1].Attempts[1].Relation)
		}
	})
	t.Run("Should redact event content from inaccessible attempts", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 1)
		s.Origin = Origin{ProfileID: "visible"}
		s.Attempts[0].ProfileID = "hidden"
		s.Events = []Event{
			{
				ID:        "private-event",
				Kind:      "rejected",
				AttemptID: s.Attempts[0].ID,
				Summary:   "secret-content",
				Evidence:  "recorded",
			},
		}
		page, err := NewService(
			&caseLedgerStub{snapshot: s},
		).Events(t.Context(), s.Summary.ID, EventsQuery{}, AccessFilter{ProfileID: "visible", AllWorkspaces: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range page.Events {
			if event.Summary != "" {
				t.Fatalf("leaked summary: %+v", event)
			}
		}
		if _, err := json.Marshal(page); err != nil {
			t.Fatal(err)
		}
	})
}

func historySnapshot(t *testing.T, n int) Snapshot {
	t.Helper()
	s := Snapshot{Summary: Summary{ID: "case-history", OpenedAt: "2026-01-01T00:00:00Z"}, Revision: 7}
	for i := range n {
		s.Attempts = append(
			s.Attempts,
			AttemptRecord{
				Attempt: Attempt{
					ID:        fmt.Sprintf("attempt-%03d", i),
					Status:    "completed",
					StartedAt: fmt.Sprintf("2026-01-01T%02d:%02d:00Z", i/60, i%60),
					EndedAt:   fmt.Sprintf("2026-01-01T%02d:%02d:30Z", i/60, i%60),
				},
				Kind:      "pick",
				SessionID: fmt.Sprintf("session-%03d", i),
				AgentName: "Triage",
			},
		)
	}
	return s
}

func TestCaseHistoryRelations(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		status     string
		explicit   bool
		overlap    bool
		signals    []string
		want, rule string
	}{
		{"Should use an explicit failed predecessor", "failed", true, true, nil, "retry", "prior_subagent"},
		{"Should retry an interrupted predecessor", "interrupted", false, false, nil, "retry", "follows_failed_attempt"},
		{"Should ask again after a normal end", "completed", false, false, nil, "again", "follows_completed_attempt"},
		{"Should separate concurrent work", "completed", false, true, nil, "separate", "overlaps_earlier"},
		{"Should separate disjoint signals", "failed", false, false, []string{"other"}, "separate", "different_signal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := historySnapshot(t, 2)
			s.Attempts[0].Status = tc.status
			s.Attempts[0].SignalKeys = []string{"first"}
			s.Attempts[1].SignalKeys = tc.signals
			if tc.explicit {
				s.Attempts[1].PriorAttemptID = s.Attempts[0].ID
			}
			if tc.overlap {
				s.Attempts[0].EndedAt = "2026-01-01T03:00:00Z"
			}
			got := Assemble(s).Steps[1].Attempts[1].Relation
			if got == nil || got.Kind != tc.want || got.Rule != tc.rule {
				t.Fatalf("relation=%+v, want %s/%s", got, tc.want, tc.rule)
			}
		})
	}
	t.Run("Should give six concurrent attempts no retries", func(t *testing.T) {
		t.Parallel()
		s := historySnapshot(t, 6)
		for i := range s.Attempts {
			s.Attempts[i].EndedAt = "2026-01-01T04:00:00Z"
		}
		got := Assemble(s)
		if got.Counts.Retries != 0 || got.Steps[1].RelationCounts["separate"] != 5 {
			t.Fatalf("counts=%+v step=%+v", got.Counts, got.Steps[1].RelationCounts)
		}
	})
}
