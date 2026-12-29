package globaldb

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Invariant: work that waits in the queue of a session hides nothing of the work that runs there. It takes
// over only when the queue sends it.
// Owner: globaldb attempt loader and turn attribution.
func TestCaseQueuedWork(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		whole    bool
		password bool
	}{
		{"Should keep the running turn current while a message waits", false, false},
		{"Should keep the running turn of a whole session current while a message waits", true, false},
		{"Should wait on the operator for a password request", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, tc.whole)
			if tc.password {
				if err := db.UpdateSessionState(t.Context(), store.SessionStateUpdate{
					ID: parent, State: "active", UpdatedAt: at,
				}); err != nil {
					t.Fatal(err)
				}
				insertCasePasswordRequest(t, db, workspace, parent, at)
			} else if _, err := db.DB().ExecContext(
				t.Context(), `UPDATE sessions SET state='active', pending_permission_count=1 WHERE id=?`, parent,
			); err != nil {
				t.Fatal(err)
			}
			entry := queueCaseMessage(t, db, workspace, parent, "waits", at.Add(time.Minute))
			requireWaitingPick(t, db, caseID)

			activity := &store.SessionLivenessMeta{Activity: &store.SessionActivityMeta{TurnID: "picked-turn"}}
			if err := db.RecordCaseActivity(t.Context(), parent, activity, at.Add(2*time.Minute)); err != nil {
				t.Fatal(err)
			}
			requireWaitingPick(t, db, caseID)

			sentAt := at.Add(3 * time.Minute)
			if err := db.RecordCaseTurnEnd(
				t.Context(), parent, "picked-turn", "completed", "", sentAt,
			); err != nil {
				t.Fatal(err)
			}
			if tc.password {
				requireWaitingPick(t, db, caseID)
			}
			sendWaitingCaseMessage(t, db, caseID, &entry, sentAt)
			if tc.password {
				requireEndedMessageWait(t, db, caseID, parent, sentAt.Add(time.Minute), true)
			}
		})
	}
	t.Run("Should exclude a password request between two attempts after the second turn ends", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
		if err := db.UpdateSessionState(
			ctx,
			store.SessionStateUpdate{ID: parent, State: "active", UpdatedAt: at},
		); err != nil {
			t.Fatal(err)
		}
		entry := queueCaseMessage(t, db, workspace, parent, "waits", at.Add(time.Minute))
		if err := db.RecordCaseTurnEnd(ctx, parent, "picked-turn", "completed", "", at.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
		insertCasePasswordRequest(t, db, workspace, parent, at.Add(3*time.Minute))
		sentAt := at.Add(4 * time.Minute)
		sendWaitingCaseMessage(t, db, caseID, &entry, sentAt)
		// A turn that rejected the injection of the message stays in the ledger as its turn.
		var attemptID string
		if err := db.DB().QueryRowContext(
			ctx, `SELECT id FROM case_attempts WHERE case_id = ? AND kind = 'prompted'`, caseID,
		).Scan(&attemptID); err != nil {
			t.Fatal(err)
		}
		if err := sqlcgen.New(db.DB()).InsertCaseAttemptTurn(ctx, sqlcgen.InsertCaseAttemptTurnParams{
			SessionID: parent,
			TurnID:    "rejected-turn",
			AttemptID: attemptID,
			Rule:      "message_turn",
			Outcome:   "completed",
			StartedAt: store.FormatTimestamp(
				at.Add(150 * time.Second),
			),
			EndedAt: store.FormatTimestamp(at.Add(200 * time.Second)),
		}); err != nil {
			t.Fatal(err)
		}
		requireEndedMessageWait(t, db, caseID, parent, sentAt.Add(time.Minute), false)
	})
	for _, tc := range []struct {
		name    string
		minutes int
		want    string
	}{
		{"Should keep the wait of a turn that a crash left without an end", 1, "operator"},
		{"Should exclude a later password request after a crash left the turn without an end", 3, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, parent, at := subagentFixture(t)
			// The message comes before the case, so its turn is unrelated work.
			entry := queueCaseMessage(t, db, workspace, parent, "unrelated", at)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, false)
			if err := db.UpdateSessionState(
				ctx,
				store.SessionStateUpdate{ID: parent, State: "active", UpdatedAt: at},
			); err != nil {
				t.Fatal(err)
			}
			sentAt := at.Add(2 * time.Minute)
			if _, ok, err := db.ClaimNextSessionInput(ctx, parent, sentAt); err != nil || !ok {
				t.Fatalf("claimed=%v err=%v", ok, err)
			}
			if err := db.MarkSessionInputSentInTurn(ctx, parent, entry.ID, "unrelated-turn", sentAt); err != nil {
				t.Fatal(err)
			}
			insertCasePasswordRequest(t, db, workspace, parent, at.Add(time.Duration(tc.minutes)*time.Minute))
			snapshot, err := db.Cases().Load(ctx, caseID)
			if err != nil || len(snapshot.Attempts) != 1 {
				t.Fatalf("attempts = %d, error = %v", len(snapshot.Attempts), err)
			}
			if pick := snapshot.Attempts[0]; pick.EndedAt != "" || pick.Status != "unknown" ||
				pick.WaitingOn != tc.want {
				t.Fatalf("pick without an end = %+v, want waiting on %q", pick, tc.want)
			}
		})
	}
	t.Run("Should keep the running turn current after the waiting message is canceled", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
		if _, err := db.DB().ExecContext(
			t.Context(), `UPDATE sessions SET state='active', pending_permission_count=1 WHERE id=?`, parent,
		); err != nil {
			t.Fatal(err)
		}
		entry := queueCaseMessage(t, db, workspace, parent, "canceled", at.Add(time.Minute))
		if _, err := db.DB().ExecContext(
			t.Context(), `UPDATE session_input_queue SET status='canceled', canceled_at=? WHERE id=?`,
			store.FormatTimestamp(at.Add(2*time.Minute)), entry.ID,
		); err != nil {
			t.Fatal(err)
		}
		requireWaitingPick(t, db, caseID)
	})
	t.Run(
		"Should keep a message that the queue sent before an older one replaced by the older one",
		func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, at := subagentFixture(t)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, parent, at, true)
			older := queueCaseMessage(t, db, workspace, parent, "older", at.Add(time.Minute))
			newer := queueCaseMessage(t, db, workspace, parent, "newer", at.Add(2*time.Minute))
			if _, err := db.DB().ExecContext(
				t.Context(), `UPDATE session_input_queue SET priority=priority+1 WHERE id=?`, newer.ID,
			); err != nil {
				t.Fatal(err)
			}
			for index, entry := range []store.SessionInputQueueEntry{newer, older} {
				sentAt := at.Add(time.Duration(index+3) * time.Minute)
				if _, ok, err := db.ClaimSelectedSessionInput(
					t.Context(), parent, entry.ID, sentAt,
				); err != nil || !ok {
					t.Fatalf("claimed=%v err=%v", ok, err)
				}
				if err := db.MarkSessionInputSentInTurn(
					t.Context(), parent, entry.ID, "turn-of-"+entry.ID, sentAt,
				); err != nil {
					t.Fatal(err)
				}
			}
			activity := &store.SessionLivenessMeta{Activity: &store.SessionActivityMeta{TurnID: "turn-of-" + older.ID}}
			if err := db.RecordCaseActivity(t.Context(), parent, activity, at.Add(5*time.Minute)); err != nil {
				t.Fatal(err)
			}
			if err := db.RecordCaseTurnEnd(
				t.Context(), parent, "turn-of-"+older.ID, "completed", "", at.Add(6*time.Minute),
			); err != nil {
				t.Fatal(err)
			}
			// A turn that no message started belongs to the work that the session did last.
			activity.Activity.TurnID = "continuation"
			if err := db.RecordCaseActivity(t.Context(), parent, activity, at.Add(7*time.Minute)); err != nil {
				t.Fatal(err)
			}
			snapshot, err := db.Cases().Load(t.Context(), caseID)
			if err != nil {
				t.Fatal(err)
			}
			first, last := &snapshot.Attempts[1], &snapshot.Attempts[2]
			if first.Superseded || !last.Superseded || last.TurnID != "turn-of-"+newer.ID ||
				first.TurnID != "continuation" {
				t.Fatalf("older=%+v newer=%+v", first, last)
			}
		},
	)
}

func queueCaseMessage(
	t *testing.T, db *GlobalDB, workspace, sessionID, name string, at time.Time,
) store.SessionInputQueueEntry {
	t.Helper()
	req := promptAdmissionRequest(workspace, sessionID, name, at)
	req.Origin = json.RawMessage(`{"kind":"operator"}`)
	_, entry, _, created, err := db.EnqueueAdmittedSessionInput(t.Context(), req, store.SessionInputQueueInsert{
		ID: name + "-entry", SessionID: sessionID, Text: name, QueueCap: 10, Now: at,
	})
	if err != nil || !created {
		t.Fatalf("queue the message: created=%t, error=%v", created, err)
	}
	return entry
}

// requireWaitingPick asks for a case that needs the operator for the current attempt.
func requireWaitingPick(t *testing.T, db *GlobalDB, caseID string) {
	t.Helper()
	snapshot, err := db.Cases().Load(t.Context(), caseID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Attempts) != 2 {
		t.Fatalf("attempts=%+v", snapshot.Attempts)
	}
	pick, message := &snapshot.Attempts[0], &snapshot.Attempts[1]
	if pick.Superseded || pick.WaitingOn != "operator" || !message.NotStarted || message.WaitingOn != "" {
		t.Fatalf("the waiting message hides the running turn: pick=%+v message=%+v", pick, message)
	}
	if value := cases.Assemble(&snapshot); !value.NeedsOperator {
		t.Fatalf("state=%s", value.State)
	}
	turns, err := db.SessionRepo.readQueries.ListCaseAttemptTurns(t.Context(), caseID)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(turns, func(turn sqlcgen.CaseAttemptTurn) bool { return turn.AttemptID == message.ID }) {
		t.Fatalf("a message in the queue has a turn: %+v", turns)
	}
}

func sendWaitingCaseMessage(
	t *testing.T,
	db *GlobalDB,
	caseID string,
	entry *store.SessionInputQueueEntry,
	sentAt time.Time,
) {
	t.Helper()
	ctx := t.Context()
	if _, ok, err := db.ClaimNextSessionInput(ctx, entry.SessionID, sentAt); err != nil || !ok {
		t.Fatalf("claimed=%v err=%v", ok, err)
	}
	if err := db.MarkSessionInputSentInTurn(ctx, entry.SessionID, entry.ID, "message-turn", sentAt); err != nil {
		t.Fatal(err)
	}
	snapshot, err := db.Cases().Load(ctx, caseID)
	if err != nil || len(snapshot.Attempts) != 2 {
		t.Fatalf("attempts = %d, error = %v", len(snapshot.Attempts), err)
	}
	pick, message := &snapshot.Attempts[0], &snapshot.Attempts[1]
	if !pick.Superseded || pick.Status != "completed" || pick.WaitingOn != "" ||
		message.Superseded || message.WaitingOn != "operator" || message.TurnID != "message-turn" {
		t.Fatalf("sent message did not take over: pick=%+v message=%+v", pick, message)
	}
}

func requireEndedMessageWait(t *testing.T, db *GlobalDB, caseID, sessionID string, end time.Time, want bool) {
	t.Helper()
	if err := db.RecordCaseTurnEnd(t.Context(), sessionID, "message-turn", "completed", "", end); err != nil {
		t.Fatal(err)
	}
	snapshot, err := db.Cases().Load(t.Context(), caseID)
	if err != nil || len(snapshot.Attempts) != 2 {
		t.Fatalf("attempts = %d, error = %v", len(snapshot.Attempts), err)
	}
	pick, message := snapshot.Attempts[0], snapshot.Attempts[1]
	if !pick.Superseded || pick.WaitingOn != "" || message.Superseded || (message.WaitingOn == "operator") != want ||
		message.Status != "completed" || message.EndedAt != store.FormatTimestamp(end) ||
		cases.Assemble(&snapshot).NeedsOperator != want {
		t.Fatalf("want operator wait = %t on the latest message only: pick=%+v message=%+v", want, pick, message)
	}
}

func insertCasePasswordRequest(t *testing.T, db *GlobalDB, workspace, session string, at time.Time) {
	t.Helper()
	clock := func() time.Time { return at }
	if err := db.CredentialTransaction(t.Context(), clock, func(tx credential.Transaction, now time.Time) error {
		return tx.Insert(credentialRow(workspace, session, "open", now))
	}); err != nil {
		t.Fatal(err)
	}
}

func credentialRow(workspace, session, id string, now time.Time) credential.Request {
	return credential.Request{
		RequestID:   id,
		SessionID:   session,
		WorkspaceID: workspace,
		ProfileID:   store.DefaultProfileID,
		Subject:     []byte("{}"),
		UseDigest:   id,
		CreatedAt:   now,
		ExpiresAt:   now.Add(time.Hour),
	}
}
