package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: case observation never fails an admitted command and terminal turns
// cannot be reopened by unrelated main-session activity. Owner: globaldb ledger.
func TestCaseLedgerLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should join messages by sender turn and preserve a completed pick", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		registerSubagentSession(t, db, workspace, "recipient", "", "", at)
		req := promptAdmissionRequest(workspace, "recipient", "message", at.Add(time.Minute))
		req.Origin = json.RawMessage(
			`{"kind":"session","session_id":"parent","sender_turn_id":"picked-turn","workspace_id":"` + workspace + `","agent_name":"Triage","title_at_send":"Sender","hop":1}`,
		)
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("claim: created=%v err=%v", created, err)
		}
		before, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if len(before.Attempts) != 1 {
			t.Fatalf("a message that is only reserved became an attempt: %+v", before.Attempts)
		}
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || created {
			t.Fatalf("replay: created=%v err=%v", created, err)
		}
		after, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Revision != before.Revision {
			t.Fatal("admission replay dirtied the case")
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
		); err != nil {
			t.Fatal(err)
		}
		sent, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if len(sent.Attempts) != 2 {
			t.Fatalf("attempts=%+v", sent.Attempts)
		}
		if err := db.RecordCaseTurnEnd(
			t.Context(),
			parent,
			"picked-turn",
			"completed",
			"",
			at.Add(2*time.Minute),
		); err != nil {
			t.Fatal(err)
		}
		if err := db.RecordCaseActivity(
			t.Context(),
			parent,
			&store.SessionLivenessMeta{Activity: &store.SessionActivityMeta{TurnID: "unrelated"}},
			at.Add(3*time.Minute),
		); err != nil {
			t.Fatal(err)
		}
		row, err := db.SessionRepo.readQueries.GetCaseAttempt(t.Context(), "lifecycle-pick")
		if err != nil {
			t.Fatal(err)
		}
		if row.LastStatus != "completed" || row.EndedAt == "" {
			t.Fatalf("ended pick=%+v", row)
		}
		turns, err := db.SessionRepo.readQueries.ListCaseAttemptTurns(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(turns, func(turn sqlcgen.CaseAttemptTurn) bool { return turn.TurnID == "unrelated" }) {
			t.Fatal("unrelated turn joined case")
		}
	})
	t.Run("Should record a stall once at the last activity and clear it once", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		meta := &store.SessionLivenessMeta{
			StallState:  store.SessionStallStateDetected,
			StallReason: store.SessionStallReasonActivityTimeout,
			Activity:    &store.SessionActivityMeta{TurnID: "picked-turn", TurnStartedAt: &at, LastActivityAt: &at},
		}
		for range 2 {
			if err := db.RecordCaseActivity(t.Context(), parent, meta, at.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		facts, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, fact := range facts {
			if fact.Kind == "stall_detected" {
				count++
				if fact.At != store.FormatTimestamp(at.Add(time.Minute)) {
					t.Fatalf("stall at=%s", fact.At)
				}
				var detail struct {
					Since string `json:"since"`
				}
				if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
					t.Fatal(err)
				}
				if detail.Since != store.FormatTimestamp(at) {
					t.Fatalf("stall since=%s", detail.Since)
				}
			}
		}
		if count != 1 {
			t.Fatalf("stall facts=%d", count)
		}
		meta.StallState, meta.StallReason = "", ""
		for range 2 {
			if err := db.RecordCaseActivity(t.Context(), parent, meta, at.Add(2*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		facts, err = db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		count = 0
		for _, fact := range facts {
			if fact.Kind == "stall_cleared" {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("clear facts=%d", count)
		}
	})
	t.Run("Should preserve refusals and journal gaps after session deletion", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		r := store.CaseRefusal{
			ID:        "refusal",
			SessionID: parent,
			TurnID:    "picked-turn",
			AgentName: "Reviewer",
			Role:      "review",
			Title:     "Review",
			Error:     "capacity unavailable",
		}
		for range 2 {
			if err := db.RecordCaseRefusal(t.Context(), r); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.EnsureSessionTranscriptEpoch(
			t.Context(),
			store.SessionTranscriptEpochUpdate{SessionID: parent, Minimum: 1},
		); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(t.Context(), parent); err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Attempts) != 2 {
			t.Fatalf("attempts=%+v", snapshot.Attempts)
		}
		refused := snapshot.Attempts[1]
		if refused.Status != "failed" || refused.SessionID != "" || refused.Error == nil {
			t.Fatalf("refused=%+v", refused)
		}
		value := cases.Assemble(&snapshot)
		facts, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(facts, func(f sqlcgen.CaseFact) bool { return f.Kind == "handoff_refused" }) {
			t.Fatalf("missing refusal fact: %+v", facts)
		}
		if slices.ContainsFunc(value.Events, func(e cases.Event) bool { return e.Kind == "rejected" }) {
			t.Fatalf("refused hand-off became a stated refusal: %+v", value.Events)
		}
		for _, kind := range []string{"journal_cleared", "session_deleted"} {
			if !slices.ContainsFunc(value.Gaps, func(g cases.Gap) bool { return g.Kind == kind }) {
				t.Fatalf("missing %s: %+v", kind, value.Gaps)
			}
		}
	})
	t.Run("Should not join a case to a message without a sender session", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		if err := db.SessionRepo.withImmediateTransaction(
			t.Context(),
			"unbound delegation",
			func(exec globalSQLExecutor) error {
				return sqlcgen.New(exec).InsertCaseAttempt(t.Context(), sqlcgen.InsertCaseAttemptParams{
					ID: "unbound", CaseID: caseID, Kind: "delegated", ProfileID: store.DefaultProfileID,
					WorkspaceID: workspace, WholeSession: 1, LastStatus: "queued", StartedAt: store.FormatTimestamp(at),
				})
			},
		); err != nil {
			t.Fatal(err)
		}
		registerSubagentSession(t, db, workspace, "unrelated", "", "", at)
		req := promptAdmissionRequest(workspace, "unrelated", "operator", at.Add(time.Minute))
		req.HumanIngress = true
		if _, created, err := db.ClaimSessionPromptAdmission(t.Context(), req); err != nil || !created {
			t.Fatalf("claim: created=%v err=%v", created, err)
		}
		if err := db.CommitSessionPromptDispatch(
			t.Context(), workspace, req.SessionID, req.IdempotencyKey, req.Now,
		); err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Attempts) != 2 {
			t.Fatalf("unrelated message joined the case: %+v", snapshot.Attempts)
		}
	})
	t.Run("Should take the write lock only when there is something to record", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		registerSubagentSession(t, db, workspace, "outside", "", "", at)
		liveness := func(turn string) *store.SessionLivenessMeta {
			return &store.SessionLivenessMeta{Activity: &store.SessionActivityMeta{TurnID: turn}}
		}
		if err := db.RecordCaseActivity(t.Context(), parent, liveness("next-turn"), at); err != nil {
			t.Fatal(err)
		}
		if err := db.SessionRepo.withImmediateTransaction(
			t.Context(),
			"hold write lock",
			func(globalSQLExecutor) error {
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				if err := db.RecordCaseActivity(ctx, "outside", liveness("turn"), at); err != nil {
					t.Errorf("activity outside every case: %v", err)
				}
				if err := db.RecordCaseTurnEnd(ctx, "outside", "turn", "completed", "", at); err != nil {
					t.Errorf("turn end outside every case: %v", err)
				}
				if err := db.RecordCaseActivity(ctx, parent, liveness("next-turn"), at); err != nil {
					t.Errorf("repeated activity: %v", err)
				}
				if err := db.RecordCaseActivity(ctx, parent, liveness("third-turn"), at); err == nil {
					t.Error("a new turn of a case session did not ask for the write lock")
				}
				return nil
			},
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should read stated refusals and withdrawals under their event kinds", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		if err := db.SessionRepo.withImmediateTransaction(
			t.Context(),
			"statement facts",
			func(exec globalSQLExecutor) error {
				for _, kind := range []string{"attempt_rejected", "outcome_withdrawn"} {
					if err := sqlcgen.New(exec).InsertCaseFact(t.Context(), sqlcgen.InsertCaseFactParams{
						ID: kind, CaseID: caseID, AttemptID: sql.NullString{String: "lifecycle-pick", Valid: true},
						Kind: kind, At: store.FormatTimestamp(at), Detail: "{}",
					}); err != nil {
						return err
					}
				}
				return nil
			},
		); err != nil {
			t.Fatal(err)
		}
		snapshot, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"rejected", "withdrawn"} {
			if !slices.ContainsFunc(snapshot.Events, func(e cases.Event) bool { return e.Kind == kind }) {
				t.Fatalf("missing %s: %+v", kind, snapshot.Events)
			}
		}
	})
	t.Run("Should mark a case dirty on an attention change without adding a fact", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		before, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		facts, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SessionRepo.withImmediateTransaction(t.Context(), "attention", func(exec globalSQLExecutor) error {
			recordCaseAttentionChange(t.Context(), exec, parent, at.Add(time.Minute))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		after, err := db.Cases().Load(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		current, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Revision == before.Revision || len(current) != len(facts) {
			t.Fatalf("revision %d -> %d, facts %d -> %d", before.Revision, after.Revision, len(facts), len(current))
		}
	})
	t.Run("Should need the operator only while the open picked turn waits for a decision", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		if _, err := db.DB().ExecContext(
			t.Context(), `UPDATE sessions SET state = 'active' WHERE id = ?`, parent,
		); err != nil {
			t.Fatal(err)
		}
		revision := int64(0)
		assertState := func(want string, needs bool) {
			t.Helper()
			snapshot, err := db.Cases().Load(t.Context(), caseID)
			if err != nil {
				t.Fatal(err)
			}
			got := cases.Assemble(&snapshot)
			if got.State != want || got.NeedsOperator != needs {
				t.Fatalf("state=%s needs=%v, want %s", got.State, got.NeedsOperator, want)
			}
			// The list and the stream learn about the change only from a new revision.
			if snapshot.Revision == revision {
				t.Fatalf("revision stayed at %d for %s", revision, want)
			}
			revision = snapshot.Revision
		}
		assertState("in_progress", false)
		if _, err := db.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
			InteractionID: "case-permission", SessionID: parent, TurnID: "picked-turn",
			Kind: store.PendingInteractionKindPermission, ProviderRequestID: "case-request",
			Title: "Edit gateway.toml", CreatedAt: at.Add(time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
		assertState("needs_operator", true)
		if err := db.RecordCaseTurnEnd(
			t.Context(), parent, "picked-turn", "completed", "", at.Add(2*time.Minute),
		); err != nil {
			t.Fatal(err)
		}
		assertState("settled", false)
	})
	t.Run("Should not prompt another case when the operator picks during a running pick", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		running := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		other := seedBoundaryCase(t, db, workspace, "LIFECYCLE-2")
		generation, err := db.SessionRepo.readQueries.GetSessionInputGeneration(t.Context(), parent)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SessionRepo.withImmediateTransaction(
			t.Context(),
			"operator pick",
			func(exec globalSQLExecutor) error {
				return admitPickInput(t.Context(), exec, store.SessionInputQueueInsert{
					ID: "input-second", SessionID: parent, MessageID: "pick:report:1", Text: "Work the second case",
					Mode: store.SessionInputQueueModeQueue, Delivery: store.SessionInputDeliveryAfterTurn,
					SessionGeneration: generation, QueueCap: 10, Now: at.Add(time.Minute), HumanIngress: true,
				})
			},
		); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{running, other} {
			snapshot, err := db.Cases().Load(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(
				snapshot.Attempts,
				func(a cases.AttemptRecord) bool { return a.Kind == "prompted" },
			) {
				t.Fatalf("pick created a prompted attempt: %+v", snapshot.Attempts)
			}
		}
	})
	t.Run("Should retain an unrecoverable stall write gap without inventing repair", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		if _, err := db.db.ExecContext(
			t.Context(),
			`CREATE TRIGGER reject_case_stall BEFORE INSERT ON case_facts WHEN NEW.kind = 'stall_detected' BEGIN SELECT RAISE(FAIL,'fixture stall failure'); END`,
		); err != nil {
			t.Fatal(err)
		}
		meta := &store.SessionLivenessMeta{
			StallState:  store.SessionStallStateDetected,
			StallReason: store.SessionStallReasonActivityTimeout,
			Activity:    &store.SessionActivityMeta{TurnID: "picked-turn", LastActivityAt: &at},
		}
		if err := db.RecordCaseActivity(t.Context(), parent, meta, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.db.ExecContext(t.Context(), `DROP TRIGGER reject_case_stall`); err != nil {
			t.Fatal(err)
		}
		if err := db.SessionRepo.withImmediateTransaction(
			t.Context(),
			"repair fixture",
			func(exec globalSQLExecutor) error {
				return repairCaseFacts(t.Context(), exec, 100, at.Add(2*time.Minute))
			},
		); err != nil {
			t.Fatal(err)
		}
		facts, err := db.SessionRepo.readQueries.ListCaseFacts(t.Context(), caseID)
		if err != nil {
			t.Fatal(err)
		}
		missing := false
		for _, f := range facts {
			if f.Kind == "write_missing" {
				missing = true
			}
			if f.Kind == "write_repaired" {
				t.Fatal("unrecoverable stall marked repaired")
			}
		}
		if !missing {
			t.Fatal("missing gap was not durable")
		}
	})
}

func seedCaseLifecycleAttempt(
	t *testing.T,
	db *GlobalDB,
	workspace, sessionID string,
	at time.Time,
	whole bool,
) string {
	t.Helper()
	id := seedBoundaryCase(t, db, workspace, "LIFECYCLE-1")
	err := db.SessionRepo.withImmediateTransaction(
		t.Context(),
		"seed case lifecycle",
		func(exec globalSQLExecutor) error {
			q := sqlcgen.New(exec)
			if err := q.InsertCaseAttempt(
				t.Context(),
				sqlcgen.InsertCaseAttemptParams{
					ID:           "lifecycle-pick",
					CaseID:       id,
					Kind:         "pick",
					SessionID:    sessionID,
					ProfileID:    store.DefaultProfileID,
					WorkspaceID:  workspace,
					AgentName:    "Triage",
					WholeSession: boolInt64(whole),
					LastStatus:   "running",
					StartedAt:    store.FormatTimestamp(at),
				},
			); err != nil {
				return err
			}
			signals, err := q.ListCaseSignals(t.Context(), id)
			if err != nil {
				return err
			}
			if err := q.InsertCaseAttemptSignal(
				t.Context(),
				sqlcgen.InsertCaseAttemptSignalParams{
					AttemptID: "lifecycle-pick",
					SignalID:  signals[0].ID,
					Evidence:  "recorded",
					Rule:      "picked_turn",
				},
			); err != nil {
				return err
			}
			return q.InsertCaseAttemptTurn(
				t.Context(),
				sqlcgen.InsertCaseAttemptTurnParams{
					SessionID: sessionID,
					TurnID:    "picked-turn",
					AttemptID: "lifecycle-pick",
					Rule:      "picked_turn",
					StartedAt: store.FormatTimestamp(at),
				},
			)
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
