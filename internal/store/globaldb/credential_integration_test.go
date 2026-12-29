//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func TestCredentialStore(t *testing.T) {
	t.Parallel()
	t.Run("Should find active and claimed grants by session on session end", func(t *testing.T) {
		t.Parallel()
		db, _, id, _ := subagentFixture(t)
		plan := explainQueryPlan(
			t,
			db.DB(),
			`UPDATE credential_grants SET state='ended',ended_at=unixepoch(),ended_by='session_ended'
 WHERE session_id=? AND state IN ('active','claimed')`,
			id,
		)
		if !strings.Contains(plan, "SEARCH credential_grants USING INDEX idx_credential_grants_active (session_id=?)") {
			t.Fatalf("session grant lookup: %s", plan)
		}
	})
	t.Run("Should withdraw an acknowledged request and suppress reminders without deciding it", func(t *testing.T) {
		t.Parallel()
		db, ws, id, _ := subagentFixture(t)
		ctx := t.Context()
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
			return tx.Insert(credentialRow(ws, id, "pending", at))
		}); err != nil {
			t.Fatal(err)
		}
		a, err := db.GetSessionAttention(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		fence := a.Fence()
		fence.AcknowledgeBlockers = true
		commit, err := db.DismissSessionAttention(ctx, id, fence, time.Now())
		if err != nil || commit.After.PendingCredentialCount != 1 {
			t.Fatalf("pending request: %+v, %v", commit, err)
		}
		now := time.Now()
		window := store.CredentialPushWindow{
			Now: now.Add(35 * time.Minute), Since: now.Add(-time.Minute),
			FirstCutoff: now.Add(5 * time.Minute), RetryCutoff: now.Add(30 * time.Minute),
		}
		if rows, err := db.CredentialPushes(ctx, window); err != nil || len(rows) != 1 || !rows[0].Withdrawal {
			t.Fatalf("withdrawal: %+v, %v", rows, err)
		}
		if err := db.CompleteCredentialWithdrawal(ctx, "pending"); err != nil {
			t.Fatal(err)
		}
		if rows, err := db.CredentialPushes(ctx, window); err != nil || len(rows) != 0 {
			t.Fatalf("unexpected reminder: %+v, %v", rows, err)
		}
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
			return tx.Insert(credentialRow(ws, id, "second", at))
		}); err != nil {
			t.Fatal(err)
		}
		current, err := db.GetSessionAttention(ctx, id)
		if err != nil || current.PendingCredentialCount != 2 || current.Acknowledged() {
			t.Fatalf("both requests must remain answerable: %+v, %v", current, err)
		}
		rows, err := db.CredentialPushes(ctx, window)
		if err != nil || len(rows) != 1 || rows[0].RequestID != "second" || rows[0].ReminderAt.IsZero() {
			t.Fatalf("only the second request should get a reminder: %+v, %v", rows, err)
		}
	})
	t.Run("Should expire an unacknowledged withdrawal only after 72 hours without a relay", func(t *testing.T) {
		t.Parallel()
		db, ws, id, _ := subagentFixture(t)
		ctx := t.Context()
		const requestID = "unacknowledged"
		if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
			return tx.Insert(credentialRow(ws, id, requestID, at.Add(-30*time.Minute)))
		}); err != nil {
			t.Fatal(err)
		}
		before := time.Now().Unix()
		if err := db.DeleteSession(ctx, id); err != nil {
			t.Fatal(err)
		}
		var deletedAt int64
		err := db.DB().
			QueryRowContext(ctx, "SELECT deleted_at FROM credential_withdrawals WHERE request_id=?", requestID).
			Scan(&deletedAt)
		if err != nil || deletedAt < before || deletedAt > time.Now().Unix() {
			t.Fatalf("withdrawal deletion time = %d, error = %v", deletedAt, err)
		}

		now := time.Unix(deletedAt, 0).UTC().Add(72 * time.Hour)
		clock := func() time.Time { return now }
		assertDue := func(want bool) {
			t.Helper()
			var due bool
			err := db.CredentialRead(ctx, clock, func(tx credential.Reader, _ time.Time) error {
				var readErr error
				due, readErr = tx.MaintenanceDue()
				return readErr
			})
			if err != nil || due != want {
				t.Fatalf("maintenance due at %v = %v, want %v, error = %v", now, due, want, err)
			}
		}
		maintain := func() {
			t.Helper()
			if err := db.CredentialTransaction(ctx, clock, func(tx credential.Transaction, _ time.Time) error {
				return tx.Maintain()
			}); err != nil {
				t.Fatal(err)
			}
		}
		assertDue(false)
		maintain()
		now = now.Add(time.Second)
		assertDue(true)
		maintain()
		assertDue(false)
		window := store.CredentialPushWindow{Now: now, Since: now.Add(-10 * time.Minute)}
		if rows, err := db.CredentialPushes(ctx, window); err != nil || len(rows) != 0 {
			t.Fatalf("after withdrawal expiry: %+v, %v", rows, err)
		}
	})
	t.Run("Should serialize the fifth slot and page pending and recent results by caller (IT-001)", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, _ := subagentFixture(t)
		ctx := t.Context()
		now := time.Now().UTC().Truncate(time.Second)
		registerSubagentSession(t, db, ws, "child", parent, store.SubagentSpawnRole, now)
		reserveSubagent(t, db, ws, parent, "job", now)
		if _, err := db.LinkChild(ctx, "job", "child", now); err != nil {
			t.Fatal(err)
		}
		const profile = "01J00000000000000000000009"
		insertAttentionTestProfile(t, db, profile, "isolated")
		other := sessionInfoForWorkspaceStateIndexTest("other", ws, globalDBSessionStateActive, now)
		other.ProfileID = profile
		if err := db.RegisterSession(ctx, &other); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET state='active' WHERE workspace_id=?", ws); err != nil {
			t.Fatal(err)
		}
		run := func(fn func(credential.Transaction, time.Time) error) error {
			return db.CredentialTransaction(ctx, func() time.Time { return now }, fn)
		}
		insert := func(id, digest string) error {
			return run(func(tx credential.Transaction, at time.Time) error {
				s, err := tx.Session(parent)
				if err != nil {
					return err
				}
				if s.Pending >= 5 {
					return credential.ErrRequestLimit
				}
				r := credentialRow(ws, parent, id, at)
				r.UseDigest = digest
				return tx.Insert(r)
			})
		}
		for _, id := range []string{"a", "b", "c", "d"} {
			if err := insert(id, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := insert("duplicate", "a"); err == nil {
			t.Fatal("duplicate open digest")
		}
		results := make(chan error, 2)
		for _, id := range []string{"e", "f"} {
			go func() { results <- insert(id, id) }()
		}
		first, second := <-results, <-results
		if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), credential.ErrRequestLimit) {
			t.Fatalf("slot race %v %v", first, second)
		}
		if err := run(func(tx credential.Transaction, at time.Time) error {
			if err := tx.Insert(credentialRow(ws, "child", "g", at)); err != nil {
				return err
			}
			r := credentialRow(ws, "other", "h", at)
			r.ProfileID = profile
			return tx.Insert(r)
		}); err != nil {
			t.Fatal(err)
		}
		e := credential.New(credential.Options{Store: db, Clock: func() time.Time { return now }})
		f := credential.Filter{Profile: store.DefaultProfileID, Session: parent, Limit: 2}
		rows, _, err := e.List(ctx, f)
		if err != nil || len(rows) != 3 || rows[1].RequestID != "b" {
			t.Fatal("first page plus lookahead", err)
		}
		if _, err := e.Cancel(ctx, credential.Caller{SessionID: parent}, "a"); err != nil {
			t.Fatal(err)
		}
		f.Stamp, f.Cursor = now.Unix(), "b"
		rows, recent, err := e.List(ctx, f)
		if err != nil || len(rows) != 3 || rows[0].RequestID != "c" || len(recent) != 0 {
			t.Fatal("page after settlement", err)
		}
		f = credential.Filter{Profile: store.DefaultProfileID, Session: parent, Children: true, Limit: 10}
		rows, recent, err = e.List(ctx, f)
		if err != nil || len(rows) != 5 || rows[4].SessionID != "child" || len(recent) != 1 ||
			recent[0].RequestID != "a" {
			t.Fatal("family", err)
		}
		f.Children = false
		rows, _, err = e.List(ctx, f)
		if err != nil || len(rows) != 4 {
			t.Fatal("session isolation", err)
		}
		f.Session = ""
		rows, _, err = e.List(ctx, f)
		if err != nil || len(rows) != 5 {
			t.Fatal("profile isolation", err)
		}
		now = now.Add(61 * time.Second)
		_, recent, err = e.List(ctx, f)
		if err != nil || len(recent) != 0 {
			t.Fatal("recent cutoff", err)
		}
	})
	t.Run("Should retain requests, wakes and grants only for shutdown and crash stops (IT-001)", func(t *testing.T) {
		t.Parallel()
		db, ws, id, _ := subagentFixture(t)
		ctx := t.Context()
		now := time.Now().UTC().Truncate(time.Second)
		if _, err := db.DB().ExecContext(ctx, "UPDATE sessions SET state='active' WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
		if err := db.CredentialTransaction(
			ctx,
			func() time.Time { return now },
			func(tx credential.Transaction, at time.Time) error {
				for _, key := range []string{"open", "approved"} {
					if err := tx.Insert(credentialRow(ws, id, key, at)); err != nil {
						return err
					}
				}
				if _, err := tx.Settle(
					"approved",
					credential.Decision{Status: "approved", Actor: "operator"},
				); err != nil {
					return err
				}
				g := credential.Grant{
					GrantID:   "g",
					SessionID: id,
					RequestID: "approved",
					Scope:     "session",
					CreatedAt: at,
					ExpiresAt: at.Add(time.Hour),
				}
				if err := tx.CreateGrant(g); err != nil {
					return err
				}
				if err := tx.Claim(g, credential.UseRecord{UseID: "use", GrantID: "g", SessionID: id}); err != nil {
					return err
				}
				return tx.Finish("use", "reading", credential.Receipt{Outcome: credential.NotStarted})
			},
		); err != nil {
			t.Fatal(err)
		}
		engine := credential.New(credential.Options{Store: db, Clock: func() time.Time { return now }})
		for _, reason := range []string{"shutdown", "agent_crashed", "user_canceled"} {
			if _, err := db.DB().
				ExecContext(ctx, "UPDATE sessions SET state='stopped',stop_reason=? WHERE id=?", reason, id); err != nil {
				t.Fatal(err)
			}
			if _, err := engine.Sweep(ctx, true, ""); err != nil {
				t.Fatal(err)
			}
			open, err := engine.Read(ctx, "open", credential.Caller{})
			if err != nil {
				t.Fatal(err)
			}
			decided, err := engine.Read(ctx, "approved", credential.Caller{})
			if err != nil || decided.Grant == nil {
				t.Fatal("grant", err)
			}
			if reason == "user_canceled" {
				if open.Reason != "session_ended" || open.WakeState != "none" || decided.WakeState != "dropped" ||
					decided.Grant.State != "ended" {
					t.Error("session end did not close access")
				}
			} else if open.Status != "pending" || decided.WakeState != "due" || decided.Grant.State != "active" {
				t.Error("restart lost access", reason)
			}
		}
		for _, days := range []int{89, 91} {
			at := now.Add(time.Duration(days) * 24 * time.Hour)
			if err := db.CredentialRead(
				ctx,
				func() time.Time { return at },
				func(tx credential.Reader, _ time.Time) error {
					due, err := tx.MaintenanceDue()
					if err != nil {
						return err
					}
					if due != (days == 91) {
						return errors.New("wrong maintenance deadline")
					}
					return nil
				},
			); err != nil {
				t.Fatal(err)
			}
			if days == 91 {
				if err := db.CredentialTransaction(
					ctx,
					func() time.Time { return at },
					func(tx credential.Transaction, _ time.Time) error { return tx.Maintain() },
				); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := engine.History(ctx, credential.Filter{Limit: 10})
			if err != nil || (len(rows) == 1) != (days == 89) {
				t.Error("history retention", days, err)
			}
		}
	})
}

// The case filter must follow a decision even if no hook observes it and no further turn starts.
func TestCredentialCaseAttention(t *testing.T) {
	t.Parallel()
	t.Run("Should include the last second of a check without a recorded turn", func(t *testing.T) {
		t.Parallel()
		db, workspace, id, at := subagentFixture(t)
		caseID := seedBoundaryCase(t, db, workspace, "CHECK-1")
		end := at.Add(time.Minute + time.Millisecond)
		if err := sqlcgen.New(db.DB()).InsertCaseAttempt(t.Context(), sqlcgen.InsertCaseAttemptParams{
			ID: "check", CaseID: caseID, Kind: caseKindCheck, SessionID: id,
			WorkspaceID: workspace, ProfileID: store.DefaultProfileID, LastStatus: "completed",
			StartedAt: store.FormatTimestamp(at), EndedAt: store.FormatTimestamp(end),
		}); err != nil {
			t.Fatal(err)
		}
		insertCasePasswordRequest(t, db, workspace, id, end.Add(time.Millisecond))
		assertCredentialCaseState(
			t,
			db,
			cases.NewService(db.Cases()),
			caseID,
			"needs_operator",
			store.FormatTimestamp(end),
		)
	})
	for _, tc := range []struct {
		name    string
		seconds int
		state   string
	}{
		{"Should exclude a request from before a message joined the running turn", 30, "settled"},
		{"Should include a request from after a message joined the running turn", 90, "needs_operator"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, workspace, id, at := subagentFixture(t)
			caseID := seedBoundaryCase(t, db, workspace, "STEER-1")
			q, end := sqlcgen.New(db.DB()), store.FormatTimestamp(at.Add(2*time.Minute))
			if err := q.InsertCaseAttempt(t.Context(), sqlcgen.InsertCaseAttemptParams{
				ID: "steered", CaseID: caseID, Kind: caseKindPrompted, SessionID: id,
				WorkspaceID: workspace, ProfileID: store.DefaultProfileID, LastStatus: "completed",
				StartedAt: store.FormatTimestamp(at.Add(time.Minute)), EndedAt: end,
			}); err != nil {
				t.Fatal(err)
			}
			if err := q.InsertCaseAttemptTurn(t.Context(), sqlcgen.InsertCaseAttemptTurnParams{
				SessionID: id, TurnID: "long-turn", AttemptID: "steered", Rule: "message_turn",
				StartedAt: store.FormatTimestamp(at), EndedAt: end, Outcome: "completed",
			}); err != nil {
				t.Fatal(err)
			}
			insertCasePasswordRequest(t, db, workspace, id, at.Add(time.Duration(tc.seconds)*time.Second))
			assertCredentialCaseState(t, db, cases.NewService(db.Cases()), caseID, tc.state, end)
		})
	}
	t.Run("Should keep a completed pick settled when unrelated work requests a password", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, id, _ := subagentFixture(t)
		at := time.Now().UTC().Truncate(time.Second).Add(-3*time.Minute - time.Microsecond)
		caseID := seedCaseLifecycleAttempt(t, db, workspace, id, at, false)
		end := at.Add(time.Minute)
		if err := db.RecordCaseTurnEnd(ctx, id, "picked-turn", "completed", "", end); err != nil {
			t.Fatal(err)
		}
		service := cases.NewService(db.Cases())
		assertCredentialCaseState(t, db, service, caseID, "settled", store.FormatTimestamp(end))
		before := caseRow(t, db, caseID)
		later := end.Add(time.Microsecond)
		if err := db.UpdateSessionState(ctx, store.SessionStateUpdate{
			ID: id, State: "active", UpdatedAt: later,
			Liveness: &store.SessionLivenessMeta{Activity: &store.SessionActivityMeta{TurnID: "unrelated"}},
		}); err != nil {
			t.Fatal(err)
		}
		insertCasePasswordRequest(t, db, workspace, id, later)
		assertCredentialCaseState(t, db, service, caseID, "settled", store.FormatTimestamp(end))
		if after := caseRow(t, db, caseID); after.UpdatedAt != before.UpdatedAt {
			t.Fatalf("unrelated work moved the case from %s to %s", before.UpdatedAt, after.UpdatedAt)
		}
		page, err := service.List(
			ctx,
			cases.Query{Stage: "all", States: []string{"needs_operator"}},
			cases.AccessFilter{
				AllProfiles: true, AllWorkspaces: true,
			},
		)
		if err != nil || len(page.Cases) != 0 {
			t.Fatalf("unrelated request returned %d cases in needs_operator, error = %v", len(page.Cases), err)
		}
	})
	for _, tc := range []struct {
		name        string
		whole, stop bool
	}{
		{"Should refresh the case of a completed pick after denial", false, false},
		{"Should refresh a whole-session case after denial", true, false},
		{"Should clear the case wait when the session ends without a hook", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, id, _ := subagentFixture(t)
			at := time.Now().UTC().Add(-2 * time.Minute)
			caseID := seedCaseLifecycleAttempt(t, db, workspace, id, at, tc.whole)
			if err := db.UpdateSessionState(
				ctx,
				store.SessionStateUpdate{ID: id, State: "active", UpdatedAt: at},
			); err != nil {
				t.Fatal(err)
			}
			service := cases.NewService(db.Cases())
			assertCredentialCaseState(t, db, service, caseID, "in_progress", "")
			insertCasePasswordRequest(t, db, workspace, id, at.Add(time.Second))
			assertCredentialCaseState(t, db, service, caseID, "needs_operator", "")
			end := at.Add(time.Minute)
			if err := db.RecordCaseTurnEnd(ctx, id, "picked-turn", "completed", "", end); err != nil {
				t.Fatal(err)
			}
			assertCredentialCaseState(t, db, service, caseID, "needs_operator", store.FormatTimestamp(end))
			if tc.stop {
				if err := db.UpdateSessionState(ctx, store.SessionStateUpdate{
					ID: id, State: "stopped", StopReasonSet: true, StopReason: new("shutdown"),
				}); err != nil {
					t.Fatal(err)
				}
				assertCredentialCaseState(t, db, service, caseID, "needs_operator", store.FormatTimestamp(end))
				if err := db.UpdateSessionState(ctx, store.SessionStateUpdate{
					ID: id, State: "stopped", StopReasonSet: true, StopReason: new("user_canceled"),
				}); err != nil {
					t.Fatal(err)
				}
			} else if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, _ time.Time) error {
				_, err := tx.Settle("open", credential.Decision{
					Status: credential.RequestDenied, Actor: credential.ActorOperator,
				})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			assertCredentialCaseState(t, db, service, caseID, "settled", store.FormatTimestamp(end))
		})
	}
}

func TestCredentialSessionDecisions(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"stop", "delete"} {
		t.Run("Should publish only committed decisions once without waking on "+end, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, ws, id, _ := subagentFixture(t)
			if err := db.CredentialTransaction(ctx, time.Now, func(tx credential.Transaction, at time.Time) error {
				for _, key := range []string{"open", "late"} {
					r := credentialRow(ws, id, key, at)
					r.Fields = []credential.Field{{Item: "account", Label: "password"}}
					if key == "late" {
						r.CreatedAt = at.Add(-time.Hour)
						r.ExpiresAt = at.Add(-time.Second)
					}
					if err := tx.Insert(r); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			seen := map[string]string{}
			db.SetCredentialDecisionCommitSignal(func(ctx context.Context, c credential.Change) {
				r := c.Request
				if r == nil || r.SessionID != id || r.WorkspaceID != ws || r.ProfileID != store.DefaultProfileID ||
					len(r.Fields) != 1 ||
					r.Fields[0].Item != "account" ||
					seen[r.RequestID] != "" {
					t.Fatalf("unexpected decision: %+v", r)
				}
				var status string
				err := db.DB().
					QueryRowContext(ctx, "SELECT status FROM credential_requests WHERE request_id=?", r.RequestID).
					Scan(&status)
				if end == "delete" && !errors.Is(err, sql.ErrNoRows) ||
					end == "stop" && (err != nil || status != r.Status) {
					t.Fatalf("decision before commit: %s %v", status, err)
				}
				seen[r.RequestID] = r.Status
			})
			rollback := errors.New("abort deletion")
			err := db.SessionRepo.withSessionDeleteTransaction(
				ctx,
				"abort delete",
				[]string{id},
				func(exec globalSQLExecutor) error {
					if _, err := exec.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", id); err != nil {
						return err
					}
					return rollback
				},
			)
			if !errors.Is(err, rollback) || len(seen) != 0 {
				t.Fatalf("rollback: %v, %v", seen, err)
			}
			for _, reason := range []string{"shutdown", "agent_crashed"} {
				if err := db.UpdateSessionState(
					ctx,
					store.SessionStateUpdate{ID: id, State: "stopped", StopReasonSet: true, StopReason: &reason},
				); err != nil {
					t.Fatal(err)
				}
			}
			if len(seen) != 0 {
				t.Fatal("restart emitted a decision")
			}
			if end == "delete" {
				if err := db.DeleteSession(ctx, id); err != nil {
					t.Fatal(err)
				}
				assertCredentialDeletionReplay(t, db, id, ws)
			} else {
				for range 2 {
					if err := db.UpdateSessionState(
						ctx,
						store.SessionStateUpdate{
							ID:            id,
							State:         "stopped",
							StopReasonSet: true,
							StopReason:    new("user_canceled"),
						},
					); err != nil {
						t.Fatal(err)
					}
				}
			}
			if len(seen) != 2 || seen["open"] != credential.RequestCanceled ||
				seen["late"] != credential.RequestExpired {
				t.Fatalf("decisions: %v", seen)
			}
			if wakes, err := db.DueCredentialWakes(ctx); err != nil || len(wakes) != 0 {
				t.Fatalf("wakes: %+v, %v", wakes, err)
			}
		})
	}
}

func assertCredentialCaseState(t *testing.T, db *GlobalDB, service *cases.Service, id, state, endedAt string) {
	t.Helper()
	ctx := t.Context()
	snapshot, err := db.Cases().Load(ctx, id)
	if err != nil || len(snapshot.Attempts) != 1 {
		t.Fatalf("attempts = %d, error = %v", len(snapshot.Attempts), err)
	}
	a := snapshot.Attempts[0]
	waiting := state == "needs_operator"
	if (a.WaitingOn == "operator") != waiting || a.EndedAt != endedAt || endedAt != "" && a.Status != "completed" {
		t.Fatalf(
			"status = %s, waiting on = %s, end = %q, want %s at %q",
			a.Status,
			a.WaitingOn,
			a.EndedAt,
			state,
			endedAt,
		)
	}
	refreshCases(t, service, 100)
	assertDirtyCases(t, db, 0)
	page, err := service.List(ctx, cases.Query{Stage: "all", States: []string{state}}, cases.AccessFilter{
		AllProfiles: true, AllWorkspaces: true,
	})
	if err != nil || len(page.Cases) != 1 || page.Cases[0].ID != id || page.Cases[0].NeedsOperator != waiting {
		t.Fatalf(
			"case %s missing or incorrect under filter %s, count = %d, error = %v",
			id,
			state,
			len(page.Cases),
			err,
		)
	}
}

func assertCredentialDeletionReplay(t *testing.T, db *GlobalDB, id, ws string) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().Add(time.Hour)
	window := store.CredentialPushWindow{Now: now, Since: now.Add(-10 * time.Minute)}
	for range 2 {
		rows, err := db.CredentialPushes(ctx, window)
		if err != nil || len(rows) != 2 {
			t.Fatalf("replay after delete: %+v, %v", rows, err)
		}
		for _, r := range rows {
			if !r.Withdrawal || r.SessionID != id || r.WorkspaceID != ws || r.ProfileID != store.DefaultProfileID ||
				r.SessionName != "" ||
				r.AgentName != "" {
				t.Fatalf("withdrawal: %+v", r)
			}
		}
	}
	for _, key := range []string{"late", "open"} {
		if err := db.CompleteCredentialWithdrawal(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := db.CredentialPushes(ctx, window); err != nil || len(rows) != 0 {
		t.Fatalf("after acceptance: %+v, %v", rows, err)
	}
}
