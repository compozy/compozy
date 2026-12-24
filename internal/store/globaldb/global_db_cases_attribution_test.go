package globaldb

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func TestCaseLedgerBatchAttribution(t *testing.T) {
	t.Parallel()
	for _, grouped := range []bool{false, true} {
		t.Run(fmt.Sprintf("grouped=%t", grouped), func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			ids := make(map[string]bool)
			err := store.ExecuteWriteOperation(
				t.Context(),
				db.db,
				"batch fixture",
				func(ctx context.Context, tx *store.WriteTx) error {
					q := sqlcgen.New(tx)
					for i := range 6 {
						item := cases.SignalSighting{Key: fmt.Sprintf("ISSUE-%d", i), Title: "Alert"}
						if grouped {
							item.CaseKey = "incident"
						}
						id, err := recordCaseSighting(ctx, q, cases.Origin{Kind: "heartbeat_source",
							ProfileID: store.DefaultProfileID, WorkspaceID: workspace, SourceID: "issues"}, item, at)
						if err != nil {
							return err
						}
						ids[id] = true
						pick := "pick-" + id
						if err := q.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
							ID: pick, CaseID: id, Kind: "pick", SessionID: parent, WholeSession: 1,
							ProfileID: store.DefaultProfileID, WorkspaceID: workspace, LastStatus: "completed",
							StartedAt: store.FormatTimestamp(at), EndedAt: store.FormatTimestamp(at),
						}); err != nil {
							return err
						}
						signal, err := q.GetCaseSignal(
							ctx,
							sqlcgen.GetCaseSignalParams{CaseID: id, SignalKey: item.Key},
						)
						if err != nil {
							return err
						}
						if err := q.InsertCaseAttemptSignal(ctx, sqlcgen.InsertCaseAttemptSignalParams{
							AttemptID: pick, SignalID: signal.ID, Evidence: "recorded", Rule: "picked_turn",
						}); err != nil {
							return err
						}
					}
					return nil
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			wantCases := 6
			if grouped {
				wantCases = 1
			}
			if len(ids) != wantCases {
				t.Fatalf("cases=%d, want %d", len(ids), wantCases)
			}
			for i := range 5 {
				title := fmt.Sprintf("Investigate ISSUE-%d", i)
				if i == 4 {
					title = "Investigate ISSUE-4 and ISSUE-5"
				}
				row := store.SessionSubagent{ID: fmt.Sprintf("child-%d", i), WorkspaceID: workspace,
					Depth: 1, WakePolicy: store.SubagentWakePolicyAlways,
					ParentSessionID: parent, ParentTurnID: "turn", Origin: store.SubagentOriginDelegated,
					IdempotencyKey: fmt.Sprintf("child-%d", i), RequestFingerprint: "fingerprint", Title: title,
					CreatedAt: at.Add(time.Second), UpdatedAt: at.Add(time.Second)}
				if _, _, err := db.ReserveSubagent(t.Context(), &row); err != nil {
					t.Fatal(err)
				}
			}
			for id := range ids {
				snapshot, err := db.Cases().Load(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				shared := 0
				for _, attempt := range snapshot.Attempts {
					if attempt.Shared {
						shared++
					}
				}
				if shared != 1 {
					t.Fatalf("case %s shared attempts=%d", id, shared)
				}
			}
			row := store.SessionSubagent{ID: "explicit", WorkspaceID: workspace, ParentSessionID: parent,
				Depth: 1, WakePolicy: store.SubagentWakePolicyAlways,
				ParentTurnID: "turn", Origin: store.SubagentOriginDelegated, IdempotencyKey: "explicit",
				RequestFingerprint: "fingerprint", Title: "Investigate", SignalKeys: []string{"ISSUE-0", "unknown"},
				CreatedAt: at.Add(time.Minute), UpdatedAt: at.Add(time.Minute)}
			out, created, err := db.ReserveSubagent(t.Context(), &row)
			if err != nil || !created || len(out.Warnings) != 1 {
				t.Fatalf("explicit delegation=%+v created=%t err=%v", out, created, err)
			}
			row.SignalKeys = []string{"ISSUE-5"}
			if _, created, err := db.ReserveSubagent(t.Context(), &row); err != nil || created {
				t.Fatalf("replay created=%t err=%v", created, err)
			}
			var key, evidence string
			err = db.db.QueryRowContext(t.Context(), `SELECT s.signal_key, l.evidence FROM case_attempt_signals l
JOIN case_signals s ON s.id=l.signal_id JOIN case_attempts a ON a.id=l.attempt_id WHERE a.subagent_id='explicit'`).Scan(&key, &evidence)
			if err != nil || key != "ISSUE-0" || evidence != "recorded" {
				t.Fatalf("replay attribution=%s/%s err=%v", key, evidence, err)
			}
			var extra int
			err = db.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM case_attempt_signals l
JOIN case_attempts a ON a.id=l.attempt_id WHERE a.subagent_id='explicit'`).Scan(&extra)
			if err != nil || extra != 1 {
				t.Fatalf("replay expanded attribution: %d, %v", extra, err)
			}
			maintainCaseLedger(t, db)
			if got := subagentCaseKeys(t, db, "explicit"); !slices.Equal(got, []string{"ISSUE-0"}) {
				t.Fatalf("backfill expanded an explicit delegation: %v", got)
			}

			if _, err := db.db.ExecContext(t.Context(), `CREATE TRIGGER fail_explicit BEFORE INSERT ON case_attempts
WHEN NEW.kind='delegated' BEGIN SELECT RAISE(FAIL,'delegation fixture'); END`); err != nil {
				t.Fatal(err)
			}
			failed := row
			failed.ID, failed.IdempotencyKey, failed.SignalKeys = "failed", "failed", []string{"ISSUE-0"}
			if _, created, err := db.ReserveSubagent(t.Context(), &failed); err != nil || !created {
				t.Fatalf("failed delegation created=%t err=%v", created, err)
			}
			if _, err := db.db.ExecContext(t.Context(), "DROP TRIGGER fail_explicit"); err != nil {
				t.Fatal(err)
			}
			maintainCaseLedger(t, db)
			// Grouped signals share one case, so an inferred repair would link all six here.
			if got := subagentCaseKeys(t, db, "failed"); !slices.Equal(got, []string{"ISSUE-0"}) {
				t.Fatalf("repair linked %v, want the named signal only", got)
			}
			var kept string
			if err := db.db.QueryRowContext(t.Context(), `SELECT json_extract(detail,'$.signal_keys') FROM case_facts
WHERE kind='write_missing' AND json_extract(detail,'$.source_id')='failed'`).Scan(&kept); err != nil ||
				kept != `["ISSUE-0"]` {
				t.Fatalf("kept signals=%q err=%v", kept, err)
			}
			var written string
			err = db.db.QueryRowContext(t.Context(), `SELECT group_concat(DISTINCT s.case_id) FROM case_attempts a
JOIN case_signals s ON s.case_id=a.case_id WHERE a.subagent_id='failed'`).Scan(&written)
			if err != nil {
				t.Fatal(err)
			}
			var want string
			err = db.db.QueryRowContext(t.Context(), "SELECT case_id FROM case_signals WHERE signal_key='ISSUE-0'").
				Scan(&want)
			if err != nil || written != want {
				t.Fatalf("repair wrote cases %q, want %q (err=%v)", written, want, err)
			}
		})
	}
}

func TestCaseDelegationMissingRecord(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		keys         []string
		unread, kept bool
	}{
		{name: "Should not keep an inferred signal as a named one", keys: []string{"other", "", "other"}},
		{name: "Should keep the named signal when the signals of the caller cannot be read",
			keys: []string{"LIFECYCLE-1"}, unread: true, kept: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
			broken, restored := `CREATE TRIGGER fail_missing BEFORE INSERT ON case_attempts
BEGIN SELECT RAISE(FAIL,'delegation fixture'); END`, "DROP TRIGGER fail_missing"
			if test.unread {
				broken, restored = "ALTER TABLE case_attempt_signals RENAME TO hidden_attempt_signals",
					"ALTER TABLE hidden_attempt_signals RENAME TO case_attempt_signals"
			}
			if _, err := db.db.ExecContext(t.Context(), broken); err != nil {
				t.Fatal(err)
			}
			if _, created, err := db.ReserveSubagent(t.Context(), &store.SessionSubagent{
				ID: "missing", WorkspaceID: workspace, ParentSessionID: parent, Depth: 1,
				WakePolicy: store.SubagentWakePolicyAlways, ParentTurnID: "turn", Origin: store.SubagentOriginDelegated,
				IdempotencyKey: "missing", RequestFingerprint: "fingerprint", Title: "Investigate",
				SignalKeys: test.keys, CreatedAt: at.Add(time.Minute), UpdatedAt: at.Add(time.Minute),
			}); err != nil || !created {
				t.Fatalf("created=%t err=%v", created, err)
			}
			if _, err := db.db.ExecContext(t.Context(), restored); err != nil {
				t.Fatal(err)
			}
			var kept bool
			if err := db.db.QueryRowContext(t.Context(), `SELECT json_extract(detail,'$.signal_keys') IS NOT NULL
FROM case_facts WHERE case_id=? AND kind='write_missing'`, caseID).Scan(&kept); err != nil || kept != test.kept {
				t.Fatalf("kept=%t err=%v, want %t", kept, err, test.kept)
			}
			maintainCaseLedger(t, db)
			var rule string
			if err := db.db.QueryRowContext(t.Context(), `SELECT l.rule FROM case_attempt_signals l
JOIN case_attempts a ON a.id=l.attempt_id WHERE a.subagent_id='missing'`).Scan(&rule); err != nil ||
				(rule == cases.RuleSignalKeys) != test.kept {
				t.Fatalf("repaired rule=%q err=%v", rule, err)
			}
		})
	}
}

// maintainCaseLedger runs enough passes for every backfill phase to see the ledger twice.
func maintainCaseLedger(t *testing.T, db *GlobalDB) {
	t.Helper()
	for range 8 {
		if err := db.Cases().Maintain(t.Context(), 100); err != nil {
			t.Fatalf("Maintain() error = %v, want nil", err)
		}
	}
}

func subagentCaseKeys(t *testing.T, db *GlobalDB, subagentID string) []string {
	t.Helper()
	rows, err := db.db.QueryContext(t.Context(), `SELECT s.signal_key FROM case_attempts a
JOIN case_attempt_signals l ON l.attempt_id=a.id JOIN case_signals s ON s.id=l.signal_id
WHERE a.subagent_id=? ORDER BY s.signal_key`, subagentID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	keys := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return keys
}
