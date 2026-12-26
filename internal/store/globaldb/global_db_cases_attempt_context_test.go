package globaldb

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: what the sessions of a case recorded beside their turns reaches the attempt that did the work,
// and a missing record is a gap at that attempt. Owner: globaldb case loader.
func TestCaseAttemptContext(t *testing.T) {
	t.Parallel()
	exec := func(t *testing.T, db *GlobalDB, query string, args ...any) {
		t.Helper()
		if _, err := db.DB().ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	const request = `INSERT INTO session_pending_interactions
		(interaction_id,session_id,turn_id,kind,provider_request_id,title,status,created_at,resolved_at)
		VALUES (?,?,?,?,?,?,?,?,NULLIF(?,''))`
	t.Run("Should name the oldest open request and keep the time of each settled one", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		stamp := func(minutes int) string {
			return store.FormatTimestamp(at.Add(time.Duration(minutes) * time.Minute))
		}
		exec(t, db, request, "a", parent, "picked-turn", "clarify", "ra", "Which env?", "resolved", stamp(1), stamp(3))
		exec(
			t,
			db,
			request,
			"b",
			parent,
			"other-turn",
			"clarify",
			"rb",
			"Not this case",
			"resolved",
			stamp(4),
			stamp(5),
		)
		exec(t, db, request, "c", parent, "picked-turn", "clarify", "rc", "Lost", "orphaned", stamp(6), "")
		exec(
			t,
			db,
			request,
			"d",
			parent,
			"picked-turn",
			"permission",
			"rd",
			"Edit gateway.toml",
			"pending",
			stamp(7),
			"",
		)
		exec(t, db, request, "e", parent, "picked-turn", "clarify", "re", "Later", "pending", stamp(8), "")
		exec(t, db, `UPDATE sessions SET state='active', pending_permission_count=1 WHERE id=?`, parent)
		for index, turn := range []string{"picked-turn", "picked-turn", "other-turn"} {
			exec(
				t,
				db,
				`INSERT INTO session_subagents(id,workspace_id,parent_session_id,parent_turn_id,origin,
				idempotency_key,request_fingerprint,title,task_chars,depth,status,work_state,wake_policy,created_at,updated_at)
				VALUES (?,?,?,?,'provider_native',?,'print','Native',1,1,'completed','result_available','always',?,?)`,
				"native-"+string(
					rune('a'+index),
				),
				workspace,
				parent,
				turn,
				"key-"+string(rune('a'+index)),
				stamp(2),
				stamp(2),
			)
		}
		value := readStatedCase(t, db, id)
		attempt := caseAttemptOf(t, &value, "lifecycle-pick")
		if attempt.WaitingFor == nil || *attempt.WaitingFor != (cases.WaitingFor{
			Kind: "clarify", Title: "Lost", Since: stamp(6),
		}) {
			t.Fatalf(
				"waiting for = %+v, want the oldest open request, also when its process is gone",
				attempt.WaitingFor,
			)
		}
		if want := []cases.Wait{{Kind: "clarify", StartedAt: stamp(1), EndedAt: stamp(3)}}; !slices.Equal(
			attempt.Waits, want,
		) {
			t.Fatalf("waits = %+v, want %+v", attempt.Waits, want)
		}
		if attempt.NativeSubagents != 2 {
			t.Fatalf("native subagents = %d, want 2", attempt.NativeSubagents)
		}
	})
	t.Run("Should end an old pick at the receipt of its turn and keep its result unknown", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		read := func() cases.Attempt {
			value := readStatedCase(t, db, id)
			return caseAttemptOf(t, &value, "lifecycle-pick")
		}
		exec(t, db, `UPDATE case_attempts SET last_status='unknown' WHERE id='lifecycle-pick'`)
		if before := read(); before.EndedAt != "" {
			t.Fatalf("ended at %q with no receipt, want an open end", before.EndedAt)
		}
		end := store.FormatTimestamp(at.Add(9 * time.Minute))
		exec(t, db, `INSERT INTO token_usage_receipts(profile_id,session_id,turn_id,day,cost_status,created_at)
			VALUES (?,?,'picked-turn','2026-10-08','unknown',?)`, store.DefaultProfileID, parent, end)
		if after := read(); after.EndedAt != end || after.Status != "unknown" {
			t.Fatalf("ended at %q as %s, want %q as unknown", after.EndedAt, after.Status, end)
		}
	})
	t.Run("Should show the missing creator of a session that only a message ties to the case", func(t *testing.T) {
		t.Parallel()
		for _, test := range []struct {
			name, initiator string
			gaps            int
		}{
			{"Should name the gap of a session that a person started", "human", 1},
			{"Should not name a gap for a session that an automation started", "automation", 0},
		} {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				db, workspace, parent, at := subagentFixture(t)
				id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
				registerSubagentSession(t, db, workspace, "shell", "", "", at)
				exec(t, db, `UPDATE sessions SET initiator_kind=? WHERE id='shell'`, test.initiator)
				req := promptAdmissionRequest(workspace, "shell", "hello", at.Add(time.Minute))
				req.Origin = json.RawMessage(`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn"}`)
				if _, _, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil {
					t.Fatal(err)
				}
				if err := db.CommitSessionPromptDispatch(
					t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
				); err != nil {
					t.Fatal(err)
				}
				value := readStatedCase(t, db, id)
				gaps := slices.DeleteFunc(value.Gaps, func(g cases.Gap) bool { return g.Kind != "creator_missing" })
				if len(gaps) != test.gaps {
					t.Fatalf("%s: gaps = %+v, want %d", test.initiator, value.Gaps, test.gaps)
				}
				if test.gaps == 1 && (len(gaps[0].Between) != 2 || gaps[0].Between[0] != "lifecycle-pick" ||
					!strings.HasPrefix(gaps[0].Between[1], "prompted_")) {
					t.Fatalf("between = %v, want the sender and the session", gaps[0].Between)
				}
			})
		}
	})
	t.Run("Should count cases and name the sources of a bad key", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		id := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		if err := db.SessionRepo.withImmediateTransaction(t.Context(), "lost writes", func(tx globalSQLExecutor) error {
			for _, source := range []string{"one", "two"} {
				missing := caseMissingWrite{caseID: id, transition: "stall", sourceID: source}
				if err := recordCaseMissingWrite(t.Context(), sqlcgen.New(tx), missing, at); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		instance := adoptCheckedInstance(t, db, "mailbox")
		for source, detail := range map[string]string{
			"alerts": `["case_key_invalid","item_status_invalid"]`, "mail": `["case_key_conflict"]`, "broken": `not json`,
		} {
			exec(
				t,
				db,
				`INSERT INTO agent_instance_source_states(instance_id,source_id,ref_digest,last_error_detail,updated_at)
				VALUES (?,?,'digest',?,'2026-10-08T00:00:00Z')`,
				instance.ID,
				source,
				detail,
			)
		}
		for _, fact := range []string{"conflict-1", "conflict-2"} {
			exec(t, db, `INSERT INTO case_facts(id,case_id,kind,at,detail)
				VALUES (?,?,'key_conflict','2026-10-08T00:00:00Z','{}')`, fact, id)
		}
		health, err := db.Cases().Health(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if health.Unrecoverable != 1 || health.RepairPending != 0 {
			t.Fatalf("health = %+v, want one case with two lost writes", health)
		}
		if health.KeyConflicts != 1 {
			t.Fatalf("key conflicts = %d, want one case with two records", health.KeyConflicts)
		}
		if want := []cases.KeyWarning{
			{Code: "case_key_conflict", ProfileName: "default", AgentName: instance.AgentName, SourceID: "mail"},
			{Code: "case_key_invalid", ProfileName: "default", AgentName: instance.AgentName, SourceID: "alerts"},
		}; !slices.Equal(health.KeyWarnings, want) {
			t.Fatalf("warnings = %+v, want %+v", health.KeyWarnings, want)
		}
	})
}

func caseAttemptOf(t *testing.T, value *cases.Case, id string) cases.Attempt {
	t.Helper()
	for _, step := range value.Steps {
		for _, attempt := range step.Attempts {
			if attempt.ID == id {
				return attempt
			}
		}
	}
	t.Fatalf("attempt %s is not in the case", id)
	return cases.Attempt{}
}
