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
	if claimed, err := db.ClaimReminders(ctx, "stale", rows, now); err != nil || claimed {
		t.Fatalf("claimed after deletion: %v, %v", claimed, err)
	}
	count("SELECT count(*) FROM request_reminders WHERE state='sending'", 0)
	rows, err = db.ReminderCandidates(ctx, window)
	if err != nil || len(rows) != 2 {
		t.Fatalf("remaining notices: %+v, error %v", rows, err)
	}
	if claimed, err := db.ClaimReminders(ctx, "group", rows, now); err != nil || !claimed {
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

func TestReminderGroupTransfer(t *testing.T) {
	t.Parallel()
	t.Run("Should transfer a delivered notice", func(t *testing.T) { testReminderTransfer(t, true) })
	t.Run("Should ignore a late relay receipt after resolution", func(t *testing.T) { testReminderTransfer(t, false) })
	t.Run(
		"Should retain a newer delivery after a shared first reminder",
		func(t *testing.T) { testNewerReminder(t, 1, true) },
	)
	t.Run("Should retain a newer claim after a mixed group", func(t *testing.T) { testNewerReminder(t, 2, false) })
}

func testNewerReminder(t *testing.T, anchorStep int, delivered bool) {
	t.Helper()
	ctx := t.Context()
	db, now := newReminderPair(t)
	row := func(id string, step int) store.RequestReminder {
		member := store.ReminderMember{Kind: "question", ProfileID: store.DefaultProfileID, RequestID: id}
		return store.RequestReminder{ReminderMember: member, Step: step}
	}
	if err := db.SkipReminders(ctx, []store.RequestReminder{row("first", 0), row("second", 0)}); err != nil {
		t.Fatal(err)
	}
	group := []store.RequestReminder{row("first", anchorStep), row("second", 1)}
	if ok, err := db.ClaimReminders(ctx, "shared", group, now.Add(4*time.Hour)); err != nil || !ok {
		t.Fatalf("shared claim = %v, err = %v", ok, err)
	}
	if err := db.ConfirmReminder(ctx, "shared"); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.ClaimReminders(
		ctx,
		"later",
		[]store.RequestReminder{row("second", 2)},
		now.Add(5*time.Hour),
	); err != nil ||
		!ok {
		t.Fatalf("later claim = %v, err = %v", ok, err)
	}
	if delivered {
		if err := db.ConfirmReminder(ctx, "later"); err != nil {
			t.Fatal(err)
		}
	}
	at := now.Add(6 * time.Hour)
	if _, err := db.DB().ExecContext(ctx, `UPDATE session_pending_interactions SET status='resolved',resolved_at=?
 WHERE interaction_id='first'`, store.FormatTimestamp(at)); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ReminderCandidates(
		ctx,
		store.ReminderWindow{Now: at, FirstLimit: at.Unix(), SecondLimit: at.Unix()},
	)
	if err != nil {
		t.Fatal(err)
	}
	var retries int
	for i := range rows {
		r := &rows[i]
		if r.RequestID == "second" {
			if r.Step != 2 || r.EventID != "later" {
				t.Fatalf("reopened an older reminder: %+v", r)
			}
			retries++
		}
	}
	if (delivered && retries != 0) || (!delivered && retries != 1) {
		t.Fatalf("unexpected reminders after resolution: %+v", rows)
	}
}

func newReminderPair(t *testing.T) (*GlobalDB, time.Time) {
	t.Helper()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	workspace := registerWorkspaceForGlobalTests(t, db, "transfer", t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	for _, id := range []string{"first", "second"} {
		session := sessionInfoForWorkspaceStateIndexTest(id, workspace, globalDBSessionStateActive, now)
		if err := db.RegisterSession(ctx, &session); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO session_pending_interactions(
 interaction_id,session_id,kind,provider_request_id,title,payload_json,status,created_at)
 VALUES(?,?,'clarify',?,'Select the branch','{"mode":"nonblocking"}','pending',?)`, id, id, id, store.FormatTimestamp(now)); err != nil {
			t.Fatal(err)
		}
	}
	return db, now
}

func testReminderTransfer(t *testing.T, delivered bool) {
	t.Helper()
	ctx := t.Context()
	db, now := newReminderPair(t)
	read := func(at time.Time, want int) []store.RequestReminder {
		t.Helper()
		rows, err := db.ReminderCandidates(ctx, store.ReminderWindow{Now: at, FirstLimit: at.Unix()})
		if err != nil || len(rows) != want {
			t.Fatalf("candidates = %+v, want %d, err = %v", rows, want, err)
		}
		return rows
	}
	initial := read(now, 2)
	if initial[0].RequestTitle != "Select the branch" {
		t.Fatalf("preview = %q", initial[0].RequestTitle)
	}
	for i := range initial {
		row := &initial[i]
		id := "refused-" + row.RequestID
		if ok, err := db.ClaimReminders(ctx, id, initial[i:i+1], now); err != nil || !ok {
			t.Fatalf("claim = %v, err = %v", ok, err)
		}
		row.EventID = id
	}
	if err := db.SkipReminders(ctx, initial); err != nil {
		t.Fatal(err)
	}
	read(now, 0)
	due := now.Add(15 * time.Minute)
	group := read(due, 2)
	if ok, err := db.ClaimReminders(ctx, "shared", group, due); err != nil || !ok {
		t.Fatalf("claim = %v, err = %v", ok, err)
	}
	confirm := func() {
		t.Helper()
		if err := db.ConfirmReminder(ctx, "shared"); err != nil {
			t.Fatal(err)
		}
	}
	if delivered {
		confirm()
	}
	if _, err := db.DB().ExecContext(ctx, `UPDATE session_pending_interactions SET status='resolved',resolved_at=?
 WHERE interaction_id='first'`, store.FormatTimestamp(due)); err != nil {
		t.Fatal(err)
	}
	if !delivered {
		confirm()
	}
	rows := read(due, 2)
	for i := range rows {
		row := &rows[i]
		if row.RequestID == "second" && row.Kind == "question" && row.Step == 1 && row.EventID == "" &&
			row.DeliveryRequestID == "" && row.Silent && row.ClaimedAt.IsZero() {
			continue
		}
		if row.RequestID != "first" || row.Kind != "question_resolved" {
			t.Fatalf("unexpected reminder = %+v", row)
		}
		if ok, err := db.ClaimReminders(ctx, "withdraw", rows[i:i+1], due); err != nil || !ok {
			t.Fatalf("claim = %v, err = %v", ok, err)
		}
		row.EventID = "withdraw"
		if err := db.SkipReminders(ctx, rows[i:i+1]); err != nil {
			t.Fatal(err)
		}
	}
	open := read(due, 1)
	if open[0].RequestID != "second" {
		t.Fatal("lost the open request")
	}
	if ok, err := db.ClaimReminders(ctx, "transfer", open, due); err != nil || !ok {
		t.Fatalf("transfer claim = %v, err = %v", ok, err)
	}
	if retry := read(due, 1)[0]; retry.EventID != "transfer" || !retry.Silent || retry.ClaimedAt.IsZero() {
		t.Fatalf("transfer retry = %+v", retry)
	}
}

func TestHeldNotificationProfile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	const profile = "00000000000000000000000001"
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO profiles (id,name,color,icon,state,created_at)
 VALUES (?, 'other-reminders', '#E8572A', 'circle', 'active', ?)`, profile, store.FormatTimestamp(now)); err != nil {
		t.Fatal(err)
	}
	workspace := registerWorkspaceForGlobalTests(t, db, "other", t.TempDir())
	session := sessionInfoForWorkspaceStateIndexTest("other", workspace, globalDBSessionStateActive, now)
	session.ProfileID = profile
	if err := db.RegisterSession(ctx, &session); err != nil {
		t.Fatal(err)
	}
	instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
		ProfileID: profile, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().
		ExecContext(ctx, `INSERT INTO tool_approval_pending(approval_id,profile_id,workspace_id,invocation_id,target_kind,tool_id,args_json,
 approval_status,requested_at,expires_at,session_id,instance_id,origin,executor_key)
 VALUES('apr_other',?,?,'other','tool','mail','{}','pending',?,?, 'other',?,'hosted_tool','mail')`,
			profile, workspace, now.UnixMilli(), now.Add(12*time.Hour).UnixMilli(), instance.ID); err != nil {
		t.Fatal(err)
	}
	at := now.Add(5 * time.Hour)
	rows, err := db.ReminderCandidates(
		ctx,
		store.ReminderWindow{Now: at, FirstLimit: at.Unix(), SecondLimit: at.Unix()},
	)
	if err != nil || len(rows) != 0 {
		t.Fatalf("unreachable approvals = %+v, error = %v", rows, err)
	}
}
