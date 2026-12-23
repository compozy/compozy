package globaldb

import (
	"context"
	"fmt"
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
				if _, _, err := db.SessionRepo.ReserveSubagent(t.Context(), &row); err != nil {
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
			out, created, err := db.SessionRepo.ReserveSubagent(t.Context(), &row)
			if err != nil || !created || len(out.Warnings) != 1 {
				t.Fatalf("explicit delegation=%+v created=%t err=%v", out, created, err)
			}
			row.SignalKeys = []string{"ISSUE-5"}
			if _, created, err := db.SessionRepo.ReserveSubagent(t.Context(), &row); err != nil || created {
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
		})
	}
}
