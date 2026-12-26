//go:build integration

package globaldb

import (
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
)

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

func TestCredentialStore(t *testing.T) {
	t.Parallel()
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
		registerSubagentSession(t, db, ws, "other", "", "", now)
		const profile = "01J00000000000000000000009"
		insertAttentionTestProfile(t, db, profile, "isolated")
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET state='active',profile_id=CASE WHEN id='other' THEN ? ELSE profile_id END WHERE workspace_id=?", profile, ws); err != nil {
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
