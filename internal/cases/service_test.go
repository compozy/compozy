package cases

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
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
			{ID: "private-result", Outcome: Outcome{Kind: "no_action", AttemptID: "investigate", Note: "private note"}},
		}
		got, err := NewService(
			&caseLedgerStub{snapshot: snapshot},
		).Get(t.Context(), snapshot.Summary.ID, AccessFilter{ProfileID: "profile", WorkspaceIDs: []string{"visible"}})
		require.NoError(t, err)
		require.Equal(t, 2, got.Counts.Attempts)
		require.Equal(t, 1, got.Counts.Failures)
		encoded, err := json.Marshal(got)
		require.NoError(t, err)
		require.NotContains(t, string(encoded), "private")
		require.NotContains(t, string(encoded), "Investigator")
		require.Nil(t, got.LastAgent)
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
		require.NoError(t, err)
		require.Empty(t, got.Title)
		require.Empty(t, got.CaseKey)
		require.False(t, got.Origin.Accessible)
		require.Nil(t, got.Batch)
	})
	t.Run("Should hide an entirely inaccessible case as absent", func(t *testing.T) {
		t.Parallel()
		_, err := NewService(
			&caseLedgerStub{snapshot: flowSnapshot(t, "completed")},
		).Get(t.Context(), "case", AccessFilter{ProfileID: "unrelated"})
		require.ErrorIs(t, err, ErrNotFound)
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
				require.ErrorIs(t, err, ErrFilterInvalid)
			} else {
				require.NoError(t, err)
				require.Equal(t, test.want, ledger.query.Stage)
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
				Attempt: Attempt{
					ID:        fmt.Sprintf("a-%03d", i),
					Status:    "completed",
					StartedAt: fmt.Sprintf("2026-01-01T01:%02d:%02dZ", i/60, i%60),
					EndedAt:   "2026-01-01T02:00:00Z",
				},
				Kind:      "pick",
				AgentName: "worker",
			},
		)
	}
	snapshot.Attempts[120].WaitingOn = "operator"
	snapshot.Attempts[120].Status = "waiting"
	value := Assemble(snapshot)
	page, err := pageCase(value, 1, AccessFilter{}, "a-199")
	require.NoError(t, err)
	step := page.Steps[1]
	require.Equal(t, 200, step.AttemptsTotal)
	require.Equal(t, 199, step.StatusTotals["completed"])
	require.Equal(t, 1, step.WaitingOperator)
	require.Len(t, step.Attempts, 22)
	require.NotEmpty(t, step.NextCursor)
	_, err = pageCase(value, 1, AccessFilter{}, "missing")
	require.NoError(t, err)
}
