package cases

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

type caseLedgerStub struct {
	Ledger
	snapshot Snapshot
	query    Query
	access   AccessFilter
}

func (s *caseLedgerStub) Load(context.Context, string) (Snapshot, error) { return s.snapshot, nil }
func (s *caseLedgerStub) Find(_ context.Context, q Query, a AccessFilter) (Page, error) {
	s.query, s.access = q, a
	return Page{}, nil
}

func TestCaseServiceAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should redact denied attempts without losing status and totals", func(t *testing.T) {
		t.Parallel()
		snapshot := flowSnapshot(t, "failed")
		snapshot.Origin = Origin{ProfileID: "profile", WorkspaceID: "visible"}
		snapshot.Attempts[0].ProfileID, snapshot.Attempts[0].WorkspaceID = "profile", "visible"
		snapshot.Attempts[1].ProfileID, snapshot.Attempts[1].WorkspaceID = "profile", "hidden"
		snapshot.Attempts[1].Title = "private title"
		snapshot.Attempts[1].Returned = "private response"
		snapshot.Outcomes = []OutcomeRecord{
			{ID: "private-result", Kind: "no_action", AttemptID: "investigate", Note: "private note"},
		}
		got, err := NewService(
			&caseLedgerStub{snapshot: snapshot},
		).Get(t.Context(), snapshot.Summary.ID, AccessFilter{ProfileID: "profile", WorkspaceIDs: []string{"visible"}})
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := got.Counts.Attempts; actual != 2 {
			t.Fatalf("got.Counts.Attempts = %#v, want %#v", actual, 2)
		}
		if actual := got.Counts.Failures; actual != 1 {
			t.Fatalf("got.Counts.Failures = %#v, want %#v", actual, 1)
		}
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if strings.Contains(string(encoded), "private") {
			t.Fatalf("string(encoded) = %q, want no substring %q", string(encoded), "private")
		}
		if strings.Contains(string(encoded), "Investigator") {
			t.Fatalf("string(encoded) = %q, want no substring %q", string(encoded), "Investigator")
		}
		if actual := got.LastAgent; actual != nil {
			t.Fatalf("got.LastAgent = %#v, want nil", actual)
		}
	})
	t.Run("Should withhold origin content when only a session is accessible", func(t *testing.T) {
		t.Parallel()
		snapshot := flowSnapshot(t, "completed")
		snapshot.Origin = Origin{Kind: "custom", ProfileID: "profile", WorkspaceID: "private"}
		snapshot.Summary.Title = "secret title"
		snapshot.Summary.CaseKey = "secret key"
		snapshot.Summary.Batch = &Batch{SignalCount: 9}
		for i := range snapshot.Attempts {
			snapshot.Attempts[i].ProfileID, snapshot.Attempts[i].WorkspaceID = "profile", "visible"
		}
		got, err := NewService(
			&caseLedgerStub{snapshot: snapshot},
		).Get(t.Context(), snapshot.Summary.ID, AccessFilter{ProfileID: "profile", WorkspaceIDs: []string{"visible"}})
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if actual := len(got.Title); actual != 0 {
			t.Fatalf("len(got.Title) = %d, want zero", actual)
		}
		if actual := len(got.CaseKey); actual != 0 {
			t.Fatalf("len(got.CaseKey) = %d, want zero", actual)
		}
		if actual := got.Origin.Accessible; actual {
			t.Fatalf("got.Origin.Accessible = %v, want false", actual)
		}
		if actual := got.Batch; actual != nil {
			t.Fatalf("got.Batch = %#v, want nil", actual)
		}
	})
	t.Run("Should hide an entirely inaccessible case as absent", func(t *testing.T) {
		t.Parallel()
		_, err := NewService(
			&caseLedgerStub{snapshot: flowSnapshot(t, "completed")},
		).Get(t.Context(), "case", AccessFilter{ProfileID: "unrelated"})
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want %v", err, ErrNotFound)
		}
	})
}

func TestCaseServiceQuery(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, search, session, stage, want string
		invalid                            bool
	}{
		{"Should default the catalog to work", "", "", "", "worked", false},
		{"Should search every stage", "signal", "", "", "all", false},
		{"Should find all cases of a session", "", "session", "", "all", false},
		{"Should preserve an explicit stage", "signal", "", "no_work", "no_work", false},
		{"Should reject an unknown stage", "", "", "invalid", "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ledger := &caseLedgerStub{}
			_, err := NewService(
				ledger,
			).List(t.Context(), Query{Search: test.search, SessionID: test.session, Stage: test.stage}, AccessFilter{})
			if test.invalid {
				if !errors.Is(err, ErrFilterInvalid) {
					t.Fatalf("err = %v, want %v", err, ErrFilterInvalid)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
				if actual := ledger.query.Stage; actual != test.want {
					t.Fatalf("ledger.query.Stage = %#v, want %#v", actual, test.want)
				}
			}
		})
	}
}

func TestCaseAttemptPages(t *testing.T) {
	t.Parallel()
	snapshot := flowSnapshot(t, "completed")
	snapshot.Attempts = nil
	for i := range 200 {
		snapshot.Attempts = append(
			snapshot.Attempts,
			AttemptRecord{

				ID:        fmt.Sprintf("a-%03d", i),
				Status:    "completed",
				StartedAt: fmt.Sprintf("2026-01-01T01:%02d:%02dZ", i/60, i%60),
				EndedAt:   "2026-01-01T02:00:00Z",
				Kind:      "pick",
				AgentName: "worker",
			},
		)
	}
	snapshot.Attempts[120].WaitingOn = "operator"
	snapshot.Attempts[120].Status = "waiting"
	snapshot.Outcomes = []OutcomeRecord{
		{
			ID:        "result",
			Kind:      "resolved",
			AttemptID: "a-150",
			Strength:  3,
			At:        "2026-01-01T02:00:00Z",
			Evidence:  "recorded",
		},
	}
	value := Assemble(&snapshot)
	page, err := pageCase(&value, 1, AccessFilter{}, "a-199")
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
	step := page.Steps[1]
	if actual := step.AttemptsTotal; actual != 200 {
		t.Fatalf("step.AttemptsTotal = %#v, want %#v", actual, 200)
	}
	if actual := step.StatusTotals["completed"]; actual != 199 {
		t.Fatalf("step.StatusTotals[\"completed\"] = %#v, want %#v", actual, 199)
	}
	if actual := step.WaitingOperator; actual != 1 {
		t.Fatalf("step.WaitingOperator = %#v, want %#v", actual, 1)
	}
	// The page adds the waiting, the selected and the result attempt to its first 20.
	if actual := len(step.Attempts); actual != 23 {
		t.Fatalf("len(step.Attempts) = %d, want %d", actual, 23)
	}
	if !slices.ContainsFunc(step.Attempts, func(a Attempt) bool { return a.ID == "a-150" }) {
		t.Fatal("the attempt that gave the result is not on the first page")
	}
	if actual := len(step.NextCursor); actual == 0 {
		t.Fatalf("len(step.NextCursor) = %d, want nonzero", actual)
	}
	_, err = pageCase(&value, 1, AccessFilter{}, "missing")
	if err != nil {
		t.Fatalf("unexpected error = %v, want nil", err)
	}
}
