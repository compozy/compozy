package globaldb

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"golang.org/x/sync/errgroup"
)

func statementAccess() cases.AccessFilter {
	return cases.AccessFilter{AllProfiles: true, AllWorkspaces: true}
}

func readStatedCase(t *testing.T, db *GlobalDB, id string) cases.Case {
	t.Helper()
	snapshot, err := db.Cases().Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return cases.Assemble(&snapshot)
}

func statementRows(t *testing.T, db *GlobalDB, id string) int {
	t.Helper()
	var count int
	if err := db.DB().QueryRowContext(
		t.Context(),
		`SELECT COUNT(*) FROM case_facts WHERE case_id=? AND stated_by IN ('operator','agent')`,
		id,
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// Invariant: a statement is appended once for each request and target, and a refusal writes nothing.
// Owner: globaldb case ledger; suite: TestCaseStatements.
func TestCaseStatements(t *testing.T) {
	t.Parallel()
	seed := func(t *testing.T) (*GlobalDB, *cases.Service, string) {
		t.Helper()
		db, workspace, parent, _ := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), false)
		return db, cases.NewService(db.Cases()), id
	}
	agent := func(kind, key string) cases.AgentStatement {
		return cases.AgentStatement{SessionID: "parent", TurnID: "picked-turn", Kind: kind, RequestKey: key}
	}
	t.Run("Should refuse an agent outside a case and never accept resolved [IT-034]", func(t *testing.T) {
		t.Parallel()
		db, service, id := seed(t)
		if _, err := service.ConcludeAttempt(t.Context(), agent("resolved", "")); !errors.Is(
			err, cases.ErrOutcomeOperatorOnly,
		) {
			t.Fatalf("err = %v", err)
		}
		outside := agent("no_action", "")
		outside.TurnID = "unrelated-turn"
		if _, err := service.ConcludeAttempt(t.Context(), outside); !errors.Is(err, cases.ErrOutcomeNotParticipant) {
			t.Fatalf("err = %v", err)
		}
		if rows := statementRows(t, db, id); rows != 0 {
			t.Fatalf("rows = %d, want 0", rows)
		}
	})
	t.Run("Should write one row for each repeated operator request [IT-041]", func(t *testing.T) {
		t.Parallel()
		db, service, id := seed(t)
		conclude := func(kind, key string) (cases.StatedResult, error) {
			return service.Conclude(
				t.Context(),
				cases.OperatorStatement{CaseID: id, Kind: kind, RequestKey: key},
				statementAccess(),
			)
		}
		first, err := conclude("no_action", "one")
		if err != nil || !first.Created {
			t.Fatalf("first=%+v err=%v", first, err)
		}
		for _, key := range []string{"one", "", "other"} {
			again, err := conclude("no_action", key)
			if err != nil || again.Created {
				t.Fatalf("key=%q again=%+v err=%v", key, again, err)
			}
		}
		if _, err := conclude("resolved", "one"); !errors.Is(err, cases.ErrOutcomeKeyConflict) {
			t.Fatalf("err = %v", err)
		}
		if _, err := conclude("resolved", "two"); err != nil {
			t.Fatal(err)
		}
		late, err := conclude("no_action", "one")
		if err != nil || late.Created {
			t.Fatalf("late=%+v err=%v", late, err)
		}
		if value := readStatedCase(t, db, id); value.State != "resolved" || len(value.OtherOutcomes) != 0 {
			t.Fatalf("state=%s others=%+v", value.State, value.OtherOutcomes)
		}
		older, err := service.Withdraw(t.Context(), id, first.Outcome.At, statementAccess())
		if err != nil || older.Withdrawn || older.Outcome == nil || older.Outcome.Kind != "resolved" {
			t.Fatalf("older=%+v err=%v, want the newer statement in place", older, err)
		}
		withdrawn, err := service.Withdraw(t.Context(), id, "", statementAccess())
		if err != nil || !withdrawn.Withdrawn || withdrawn.Outcome.Kind != "resolved" {
			t.Fatalf("withdrawn=%+v err=%v", withdrawn, err)
		}
		if value := readStatedCase(t, db, id); value.Outcome != nil {
			t.Fatalf("outcome = %+v, want none", value.Outcome)
		}
		again, err := service.Withdraw(t.Context(), id, "", statementAccess())
		if err != nil || again.Withdrawn {
			t.Fatalf("again=%+v err=%v", again, err)
		}
	})
	t.Run(
		"Should state the same result again after the signal came back and keep the earlier period",
		func(t *testing.T) {
			t.Parallel()
			db, service, id := seed(t)
			in := cases.OperatorStatement{CaseID: id, Kind: "resolved"}
			if _, err := service.Conclude(t.Context(), in, statementAccess()); err != nil {
				t.Fatal(err)
			}
			for _, query := range []string{
				`UPDATE case_facts SET at='2026-01-02T00:00:00Z' WHERE case_id=? AND stated_by='operator'`,
				`INSERT INTO case_facts(id,case_id,signal_id,kind,at)
			SELECT 'came-back',case_id,id,'signal_seen','2026-01-03T00:00:00Z' FROM case_signals WHERE case_id=?`,
			} {
				if _, err := db.DB().ExecContext(t.Context(), query, id); err != nil {
					t.Fatal(err)
				}
			}
			nothing, err := service.Withdraw(t.Context(), id, "", statementAccess())
			if err != nil || nothing.Withdrawn {
				t.Fatalf("withdrawn=%+v err=%v, want the earlier period untouched", nothing, err)
			}
			again, err := service.Conclude(t.Context(), in, statementAccess())
			if err != nil || !again.Created {
				t.Fatalf("again=%+v err=%v", again, err)
			}
			value := readStatedCase(t, db, id)
			if len(value.Periods) != 2 || value.Periods[0].OutcomeKind != "resolved" || value.State != "resolved" {
				t.Fatalf("state=%s periods=%+v", value.State, value.Periods)
			}
		},
	)
	t.Run("Should let a rejection and a result of one attempt replace each other [IT-042]", func(t *testing.T) {
		t.Parallel()
		db, service, id := seed(t)
		rejected, err := service.ConcludeAttempt(t.Context(), agent("rejected", "call-1"))
		if err != nil || !rejected.Created || len(rejected.Cases) != 1 {
			t.Fatalf("rejected=%+v err=%v", rejected, err)
		}
		if value := readStatedCase(t, db, id); value.Counts.Failures != 1 {
			t.Fatalf("counts = %+v", value.Counts)
		}
		retry, err := service.ConcludeAttempt(t.Context(), agent("rejected", "call-1"))
		if err != nil || retry.Created {
			t.Fatalf("retry=%+v err=%v", retry, err)
		}
		if _, err := service.ConcludeAttempt(t.Context(), agent("no_action", "call-2")); err != nil {
			t.Fatal(err)
		}
		value := readStatedCase(t, db, id)
		if value.Counts.Failures != 0 || value.Outcome == nil || value.Outcome.StatedBy != "agent" {
			t.Fatalf("counts=%+v outcome=%+v", value.Counts, value.Outcome)
		}
		if _, err := service.ConcludeAttempt(t.Context(), agent("withdraw", "call-3")); err != nil {
			t.Fatal(err)
		}
		if value := readStatedCase(t, db, id); value.Outcome != nil {
			t.Fatalf("outcome = %+v, want none", value.Outcome)
		}
	})
	t.Run("Should name the candidate signals and write one statement for each [IT-042]", func(t *testing.T) {
		t.Parallel()
		db, service, id := seed(t)
		for _, query := range []string{
			`INSERT INTO case_signals(id,case_id,signal_key,title,first_seen_at,last_seen_at)
			VALUES ('second',?,'LIFECYCLE-2','Second','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
			`INSERT INTO case_attempt_signals(attempt_id,signal_id,evidence)
			SELECT 'lifecycle-pick','second','recorded' FROM cases WHERE id=?`,
		} {
			if _, err := db.DB().ExecContext(t.Context(), query, id); err != nil {
				t.Fatal(err)
			}
		}
		_, err := service.ConcludeAttempt(t.Context(), agent("no_action", "call-1"))
		target, ok := errors.AsType[*cases.OutcomeTargetError](err)
		if !ok || len(target.SignalKeys) != 2 || statementRows(t, db, id) != 0 {
			t.Fatalf("err=%v rows=%d", err, statementRows(t, db, id))
		}
		both := agent("no_action", "call-2")
		both.SignalKeys = target.SignalKeys
		if _, err := service.ConcludeAttempt(t.Context(), both); err != nil {
			t.Fatal(err)
		}
		if rows := statementRows(t, db, id); rows != 2 {
			t.Fatalf("rows = %d, want 2", rows)
		}
	})
	t.Run("Should return the failure and hide the door from a reader without the origin [IT-044]",
		func(t *testing.T) {
			t.Parallel()
			db, service, id := seed(t)
			in := cases.OperatorStatement{CaseID: id, Kind: "resolved"}
			_, err := service.Conclude(t.Context(), in, cases.AccessFilter{ProfileID: "other"})
			if !errors.Is(err, cases.ErrNotFound) {
				t.Fatalf("err = %v", err)
			}
			if _, err := db.DB().ExecContext(t.Context(), `CREATE TRIGGER refuse_statement BEFORE INSERT ON case_facts
			BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := service.Conclude(t.Context(), in, statementAccess()); err == nil {
				t.Fatal("err = nil, want the write failure")
			}
			if value := readStatedCase(t, db, id); value.Outcome != nil {
				t.Fatalf("outcome = %+v, want none", value.Outcome)
			}
		})
	t.Run("Should write one row for requests that arrive together [IT-041 IT-051]", func(t *testing.T) {
		t.Parallel()
		db, service, id := seed(t)
		together := func(call func() (bool, error)) {
			t.Helper()
			var created atomic.Int64
			var group errgroup.Group
			for range 8 {
				group.Go(func() error {
					wrote, err := call()
					if wrote {
						created.Add(1)
					}
					return err
				})
			}
			if err := group.Wait(); err != nil {
				t.Fatal(err)
			}
			if created.Load() != 1 {
				t.Fatalf("created = %d, want 1", created.Load())
			}
		}
		together(func() (bool, error) {
			result, err := service.Conclude(
				t.Context(),
				cases.OperatorStatement{CaseID: id, Kind: "resolved", RequestKey: "same"},
				statementAccess(),
			)
			return result.Created, err
		})
		together(func() (bool, error) {
			result, err := service.ConcludeAttempt(t.Context(), agent("rejected", "same"))
			return result.Created, err
		})
		if rows := statementRows(t, db, id); rows != 2 {
			t.Fatalf("rows = %d, want 2", rows)
		}
	})
	t.Run("Should refuse a statement of a reader who sees only one step [IT-044]", func(t *testing.T) {
		t.Parallel()
		db, service, id := seed(t)
		if _, err := db.DB().ExecContext(
			t.Context(), `UPDATE cases SET workspace_id='hidden' WHERE id=?`, id,
		); err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.Cases().Load(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		reader := cases.AccessFilter{AllProfiles: true, WorkspaceIDs: []string{snapshot.Attempts[0].WorkspaceID}}
		_, err = service.Conclude(t.Context(), cases.OperatorStatement{CaseID: id, Kind: "resolved"}, reader)
		if !errors.Is(err, cases.ErrOutcomeOriginDenied) || statementRows(t, db, id) != 0 {
			t.Fatalf("err = %v, rows = %d", err, statementRows(t, db, id))
		}
	})
	t.Run("Should keep the statement of a deleted session without its note [IT-045]", func(t *testing.T) {
		t.Parallel()
		db, service, id := seed(t)
		in := agent("no_action", "call-1")
		in.Note = "Private words"
		if _, err := service.ConcludeAttempt(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(t.Context(), "parent"); err != nil {
			t.Fatal(err)
		}
		value := readStatedCase(t, db, id)
		if value.Outcome == nil || value.Outcome.Kind != "no_action" || value.Outcome.Note != "" {
			t.Fatalf("outcome = %+v, want the result with no note", value.Outcome)
		}
	})
}
