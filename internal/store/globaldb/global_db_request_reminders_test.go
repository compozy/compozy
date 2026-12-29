package globaldb

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

func TestRequestReminderTransactions(t *testing.T) {
	ctx := t.Context()
	db := openTestGlobalDB(t)
	workspace := registerWorkspaceForGlobalTests(t, db, "reminders", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	later := now.Add(12 * time.Hour)
	session := sessionInfoForWorkspaceStateIndexTest("session", workspace, globalDBSessionStateActive, now)
	if err := db.RegisterSession(ctx, &session); err != nil {
		t.Fatal(err)
	}
	instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string, want int) {
		t.Helper()
		var got int
		if err := db.DB().QueryRowContext(ctx, query).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s returned %d, want %d", query, got, want)
		}
	}
	const question = `INSERT INTO session_pending_interactions(interaction_id,session_id,kind,provider_request_id,payload_json,status,created_at)
 VALUES(?,'session','clarify',?,?,'pending',?)`
	exec(question, "blocking", "b", `{}`, store.FormatTimestamp(now))
	count("SELECT count(*) FROM request_reminders", 0)
	exec(question, "question", "q", `{"mode":"nonblocking"}`, store.FormatTimestamp(now))
	exec(
		`INSERT INTO tool_approval_pending(approval_id,profile_id,workspace_id,invocation_id,target_kind,tool_id,args_json,
 approval_status,requested_at,expires_at,session_id,instance_id,origin,executor_key)
 VALUES('apr_mail',?,?,'mail','tool','mail','{}','pending',?,?, 'session',?,'hosted_tool','mail')`,
		store.DefaultProfileID,
		workspace,
		now.UnixMilli(),
		later.UnixMilli(),
		instance.ID,
	)
	exec(
		`INSERT INTO credential_requests(request_id,profile_id,workspace_id,session_id,status,subject,offered_seconds,subject_digest,
 fields_json,use_digest,created_at,expires_at) VALUES('secret',?,?,'session','pending',X'01','[]','','[]','',?,?)`,
		store.DefaultProfileID,
		workspace,
		now.Unix(),
		later.Unix(),
	)
	count("SELECT count(*) FROM request_reminders WHERE state='waiting'", 9)
	window := store.ReminderWindow{Now: now, FirstLimit: now.Unix(), SecondLimit: now.Unix()}
	rows, err := db.ReminderCandidates(ctx, window)
	if err != nil || len(rows) != 3 {
		t.Fatalf("initial notices: %+v, error %v", rows, err)
	}
	exec("DELETE FROM credential_requests WHERE request_id='secret'")
	count("SELECT count(*) FROM request_reminders WHERE request_id='secret' AND state='canceled'", 3)
	if claimed, err := db.ClaimReminders(ctx, "stale", rows); err != nil || claimed {
		t.Fatalf("claimed after deletion: %v, %v", claimed, err)
	}
	count("SELECT count(*) FROM request_reminders WHERE state='sending'", 0)
	rows, err = db.ReminderCandidates(ctx, window)
	if err != nil || len(rows) != 2 {
		t.Fatalf("remaining notices: %+v, error %v", rows, err)
	}
	if claimed, err := db.ClaimReminders(ctx, "group", rows); err != nil || !claimed {
		t.Fatalf("claim: %v, %v", claimed, err)
	}
	rows, err = db.ReminderCandidates(ctx, window)
	if err != nil || len(rows) != 2 || rows[0].EventID != "group" || rows[1].EventID != "group" {
		t.Fatalf("lost receipt: %+v, %v", rows, err)
	}
	if err := db.ConfirmReminder(ctx, "group"); err != nil {
		t.Fatal(err)
	}
	exec(
		"UPDATE session_pending_interactions SET status='resolved',resolved_at=? WHERE interaction_id='question'",
		store.FormatTimestamp(now),
	)
	exec(
		"UPDATE tool_approval_pending SET approval_status='timeout',resolved_at=? WHERE approval_id='apr_mail'",
		now.UnixMilli(),
	)
	count("SELECT count(*) FROM request_reminders WHERE state='canceled'", 9)
	count(
		"SELECT count(*) FROM request_reminders WHERE request_kind IN ('question_resolved','approval_resolved') AND state='waiting'",
		2,
	)
	exec(question, "snoozed", "s", `{"mode":"nonblocking"}`, store.FormatTimestamp(now))
	exec("UPDATE sessions SET state='stopped',parked_at=? WHERE id='session'", store.FormatTimestamp(now))
	count("SELECT count(*) FROM request_reminders WHERE request_id='snoozed' AND state='canceled'", 3)
	if err := db.PruneReminderHistory(ctx, now.Add(6*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	count("SELECT count(*) FROM request_reminders", 14)
	if err := db.PruneReminderHistory(ctx, now.Add(8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	count("SELECT count(*) FROM request_reminders", 3)
}
