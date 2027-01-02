//go:build integration

package globaldb

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func TestInstanceReportsRecoveryAckMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve report recovery acknowledgement across migration and reopen", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefix, err := openGlobalMigrationPrefixDatabase(t, path, globalMigrationPrefixBefore(t, "00171_schema.sql"))
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		_, seedErr := prefix.ExecContext(ctx, `INSERT INTO agent_instances
   (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
   VALUES ('recovery-instance',?,'coder','active','human','operator','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`, store.DefaultProfileID)
		if seedErr == nil {
			_, seedErr = prefix.ExecContext(ctx, `INSERT INTO agent_instance_reports
    (id,instance_id,source_key,kind,payload,state,created_at)
    VALUES ('recovery-report','recovery-instance','occ:recovery','failure','{"reason":"uncertain"}','indeterminate','2026-11-01T00:00:00Z')`)
		}
		if err := errors.Join(seedErr, prefix.Close()); err != nil {
			t.Fatal(err)
		}
		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatal(err)
		}
		var payload string
		var noted int
		readErr := upgraded.DB().
			QueryRowContext(ctx, "SELECT payload,recovery_noted FROM agent_instance_reports WHERE id='recovery-report'").
			Scan(&payload, &noted)
		if readErr != nil || payload != `{"reason":"uncertain"}` || noted != 0 {
			t.Errorf("migrated payload=%q noted=%d error=%v", payload, noted, readErr)
		}
		ackErr := upgraded.MarkIndeterminateReportNoted(ctx, "recovery-report")
		if err := errors.Join(ackErr, upgraded.Close(ctx)); err != nil {
			t.Fatal(err)
		}
		reopened, err := reopenGlobalMigrationDB(t.Context(), t, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if err := reopened.DB().
			QueryRowContext(ctx, "SELECT recovery_noted FROM agent_instance_reports WHERE id='recovery-report'").
			Scan(&noted); err != nil ||
			noted != 1 {
			t.Fatalf("reopened acknowledgement=%d error=%v", noted, err)
		}
	})
}

// IT-018 exercises the same journal, source hold and destination admission as a real transfer.
func TestInstanceMoveRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should select only the archived generation of the local dynamic inventory", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		ctx := t.Context()
		for _, item := range []struct{ id, source, agent string }{
			{"original", "dynamic", "coder"}, {"managed", "config", "coder"}, {"unrelated", "dynamic", "other"},
		} {
			f.exec(
				t,
				f.a,
				`INSERT INTO resource_records(kind,id,version,scope_kind,scope_id,owner_kind,owner_id,
 source_kind,source_id,spec_json,created_at,updated_at)
 VALUES ('automation.job',?,3,'workspace',?,'daemon','automation',
 'daemon','automation',json_object('profile_id',?,'workspace_id',?,'target_kind','agent_instance',
 'agent_name',?,'source',?,'enabled',1),?,?)`,
				item.id,
				f.x.Source.WorkspaceID,
				store.DefaultProfileID,
				f.x.Source.WorkspaceID,
				item.agent,
				item.source,
				store.FormatTimestamp(f.now),
				store.FormatTimestamp(f.now),
			)
		}
		f.freeze(t)
		f.x.Generation++
		if err := f.a.Instances().ArchiveMove(ctx, &f.x); err != nil {
			t.Fatal(err)
		}
		f.exec(t, f.a, `UPDATE agent_instance_moves SET generation=?,phase='completed'`, f.x.Generation)
		f.x.Source, f.x.Target = f.x.Target, f.x.Source
		prior, err := f.a.Instances().PreviousMoveResources(ctx, &f.x)
		if err != nil || len(prior) != 1 || prior[0].ID != "original" || prior[0].Version != 3 ||
			prior[0].CreatedAt != store.FormatTimestamp(f.now) {
			t.Fatalf("local inventory = %+v, %v", prior, err)
		}
		f.exec(t, f.a, `UPDATE agent_instances SET owner_generation=owner_generation+1`)
		if prior, err := f.a.Instances().PreviousMoveResources(ctx, &f.x); err != nil || len(prior) != 0 {
			t.Fatalf("unrelated generation = %+v, %v", prior, err)
		}
	})
	t.Run("Should refuse a discarded body with a secret registered after ingestion", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		f.seedPending(t)
		const secret = "later-registered&discard-value"
		const escaped = `later-registered\u0026discard-value`
		const original = `{"note":"` + secret + `"}`
		f.exec(t, f.a, `INSERT INTO automation_discarded_events(id,trigger_id,delivery_id,rule_index,
 title,summary,content_digest,routing_json,payload,at) VALUES ('event','webhook','delivery',0,'','',
 'original','{}',?,?)`, []byte(original), store.FormatTimestamp(f.now))
		snap := f.freeze(t)
		f.export(t, snap)
		t.Cleanup(redact.RegisterDynamicSecret(secret))
		refused := func(code string) {
			t.Helper()
			payload, err := f.a.Instances().ExportMove(t.Context(), &f.x, snap, jsontext.Value(`{}`),
				func(context.Context, string, string, string) (bool, error) { return false, nil })
			if instancemove.Code(err) != code || len(payload.Data) != 0 || payload.Digest != "" ||
				strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), escaped) {
				t.Fatalf("unexpected export result: code %q, bytes %d", instancemove.Code(err), len(payload.Data))
			}
		}
		for _, body := range []string{
			original, "opaque " + secret,
			`{"note":"` + escaped + `","note":"public"}`,
			`{"` + escaped + `":false}`,
		} {
			f.exec(t, f.a, `UPDATE automation_discarded_events SET payload=?`, []byte(body))
			refused("move_discarded_event_secret")
			f.want(t, f.a, `SELECT content_digest||payload FROM automation_discarded_events`, "original"+body)
		}
		f.exec(t, f.a, `UPDATE automation_discarded_events SET payload=?`, []byte("opaque data"))
		f.export(t, snap)
		const report = `{"proposals":[{"title":"` + escaped + `"}]}`
		f.exec(t, f.a, `UPDATE agent_instance_reports SET payload=? WHERE id='report'`, report)
		refused(instancemove.Blocked)
		f.want(t, f.a, `SELECT payload FROM agent_instance_reports WHERE id='report'`, report)
	})
	t.Run("Should report one open Swarm before and after a member joins", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		repo := f.a.Instances()
		ctx := t.Context()
		res, err := repo.MoveResources(ctx, &f.x)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, f.a, `UPDATE sessions SET annotation_kind='lead' WHERE id='source-main'`)
		for i := range 2 {
			if i == 1 {
				_, member := registerHeartbeatWorkspaceAndSession(t, f.a, "member", "member-session")
				f.exec(
					t,
					f.a,
					`UPDATE sessions SET parent_session_id='source-main',agent_name='swarm-member' WHERE id=?`,
					member,
				)
			}
			plan, err := repo.MovePlan(ctx, &f.x, &res)
			if err != nil || len(plan.Blockers) != 1 ||
				plan.Blockers[0].Code != "swarm" || plan.Blockers[0].SessionID != "source-main" {
				t.Fatalf("Swarm with %d members: %+v, %v", i, plan.Blockers, err)
			}
		}
		f.exec(t, f.a, `UPDATE sessions SET annotation_outcome='completed' WHERE id='source-main'`)
		f.exec(t, f.a, `UPDATE sessions SET state='stopped' WHERE id='member-session'`)
		if plan, err := repo.MovePlan(ctx, &f.x, &res); err != nil || len(plan.Blockers) != 0 {
			t.Fatalf("closed Swarm: %+v, %v", plan.Blockers, err)
		}
	})
	t.Run("Should identify a human message and a terminal monitor before a freeze", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		stamp := store.FormatTimestamp(f.now)
		f.exec(t, f.a, `INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at)
 VALUES ('human-message','source-main','queued','queue','Please wait.',?,?)`, stamp, stamp)
		f.exec(t, f.a, `INSERT INTO session_monitors(id,session_id,workspace_id,profile_id,kind,description,status,
 created_at,deadline_at,version) VALUES ('build','source-main',?,?,'terminal','Build','active',?,?,1)`,
			f.x.Source.WorkspaceID, store.DefaultProfileID, stamp, stamp)
		repo := f.a.Instances()
		res, err := repo.MoveResources(t.Context(), &f.x)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := repo.MovePlan(t.Context(), &f.x, &res)
		if err != nil || len(plan.Blockers) != 2 {
			t.Fatalf("blockers = %+v, %v", plan.Blockers, err)
		}
		want := map[string]string{"queued_message": "human-message", "terminal_monitor": "build"}
		for _, b := range plan.Blockers {
			if b.SessionID != "source-main" || b.Count != 1 || want[b.Code] != b.ResourceID {
				t.Fatalf("blocker = %+v", b)
			}
			delete(want, b.Code)
		}
		if _, err := repo.FreezeMove(t.Context(), &f.x, "user"); err == nil {
			t.Fatal("Freeze accepted open work.")
		}
		f.want(t, f.a, `SELECT state FROM agent_instances`, "active")
	})
	t.Run("Should release a canceled move and preserve the earlier pause and waiting notices", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		ctx := t.Context()
		f.exec(t, f.a, `UPDATE agent_instances SET state='paused',pause_reason='operator' WHERE id=?`, f.x.InstanceID)
		f.freeze(t)
		f.want(t, f.a, `SELECT pause_reason FROM agent_instances`, "moving")
		f.want(t, f.a, `SELECT state FROM notice_pushes`, "canceled")
		for range 2 {
			if err := f.a.Instances().ReleaseMove(ctx, &f.x); err != nil {
				t.Fatal(err)
			}
		}
		f.want(t, f.a, `SELECT state||'/'||pause_reason FROM agent_instances`, "paused/operator")
		f.want(t, f.a, `SELECT state FROM notice_pushes`, "waiting")
	})
	t.Run("Should count a started pick without another dispatch and keep the other pick queued", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		f.seedPending(t)
		ctx := t.Context()
		f.exec(t, f.a, `UPDATE agent_instance_reports SET picks_tracked=1 WHERE id='report'`)
		payload, err := f.a.Instances().ExportMove(ctx, &f.x, f.freeze(t), jsontext.Value(`{}`),
			func(_ context.Context, _, _, message string) (bool, error) {
				return message == "pick:report:1" || message == "monitor:started", nil
			})
		if err != nil {
			t.Fatal(err)
		}
		arrival := f.prepare(t, payload)
		f.x.Generation++
		repo := f.b.Instances()
		if err := repo.ActivateMove(ctx, &f.x, arrival, "target-main", "binding", "user",
			map[string]string{"act-job": "revision"}); err != nil {
			t.Fatal(err)
		}
		f.want(t, f.b, `SELECT count(*) FROM session_input_queue WHERE message_id='pick:report:1'`, "0")
		f.want(t, f.b, `SELECT count(*) FROM session_input_queue WHERE message_id='pick:report:0'`, "1")
		f.want(
			t,
			f.b,
			`SELECT picked_at FROM agent_instance_proposal_picks WHERE report_id='report' AND proposal_index=1
 AND queue_entry_id IS NULL AND target_session_id='' AND event_id='check-event'`,
			store.FormatTimestamp(f.now),
		)
		for _, tc := range []struct {
			since time.Time
			want  int64
		}{{f.now.Add(-time.Hour), 1}, {f.now, 0}} {
			count, err := repo.readQueries.CountAutoPicks(ctx, sqlcgen.CountAutoPicksParams{
				InstanceID: f.x.InstanceID, PickedAt: store.FormatTimestamp(tc.since)})
			if err != nil || count != tc.want {
				t.Fatalf("auto picks = %d, want %d, error %v", count, tc.want, err)
			}
		}
		catalog, err := repo.InstanceCatalog(ctx, []string{f.x.InstanceID}, true)
		if err != nil || len(catalog) != 1 || catalog[0].Summary.PendingProposalsCount != 0 {
			t.Fatalf("catalog = %+v, error %v", catalog, err)
		}
	})
	t.Run("Should transfer each unstarted pick and wake once and defer one Act fire", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		ctx := t.Context()
		f.seedPending(t)
		f.checkPendingMovePlan(t)
		snap := f.freeze(t)
		f.want(t, f.a, `SELECT count(*) FROM session_input_queue WHERE dispatchable=1`, "0")
		if err := f.a.CheckMoveDispatch(ctx, "check-job"); !errors.Is(err, agentinstance.ErrInstanceMoving) {
			t.Fatalf("hold = %v", err)
		}
		payload := f.export(t, snap)
		f.prepare(t, payload)
		f.want(t, f.b, `SELECT state||'/'||pause_reason FROM agent_instances`, "paused/arriving")
		if err := f.b.Instances().RemoveMoveImport(ctx, &f.x); err != nil {
			t.Fatal(err)
		}
		if err := f.a.Instances().ReleaseMove(ctx, &f.x); err != nil {
			t.Fatal(err)
		}
		f.want(t, f.b, `SELECT count(*) FROM agent_instances`, "0")
		f.want(t, f.a, `SELECT count(*) FROM session_input_queue WHERE status='queued' AND dispatchable=1`, "4")
		f.want(t, f.a, `SELECT count(*) FROM agent_instance_proposal_picks WHERE target_session_id='source-main'`, "2")
		if err := f.a.CheckMoveDispatch(ctx, "check-job"); err != nil {
			t.Fatal(err)
		}
		if err := f.a.CheckMoveDispatch(ctx, "webhook"); err != nil {
			t.Fatalf("webhook after cancellation = %v", err)
		}
		f.want(t, f.a, `SELECT endpoint_slug FROM automation_triggers WHERE id='webhook'`, moveSourceSlug)
		for _, db := range []*GlobalDB{f.a, f.b} {
			f.exec(t, db, "UPDATE agent_instance_moves SET phase='canceled'")
		}
		f.x.MoveID = "second"
		f.journal(t)
		snap = f.freeze(t)
		payload = f.export(t, snap)
		arrival := f.prepare(t, payload)
		f.x.Generation = 2
		if err := f.a.Instances().ArchiveMove(ctx, &f.x); err != nil {
			t.Fatal(err)
		}
		f.want(
			t,
			f.a,
			`SELECT moved_to_computer_id||owner_generation FROM agent_instances WHERE archived_at IS NOT NULL`,
			"B2",
		)
		for range 2 {
			if err := f.b.Instances().ActivateMove(ctx, &f.x, arrival, "target-main", "binding", "user",
				map[string]string{"act-job": "revision"}); err != nil {
				t.Fatal(err)
			}
		}
		f.want(t, f.b, `SELECT state||ignore_after FROM agent_instances`, "active3")
		f.want(t, f.b, `SELECT count(*) FROM notice_pushes`, "0")
		f.want(
			t,
			f.b,
			`SELECT count(*) FROM session_input_queue WHERE session_id='target-main' AND status='queued'`,
			"4",
		)
		f.want(t, f.b, `SELECT count(*) FROM session_input_queue WHERE message_id='monitor:started'`, "0")
		f.want(t, f.b, `SELECT json_extract(synthetic_prompt_json,'$.metadata.wake_event_id') FROM session_input_queue
 WHERE message_id='monitor:pull:2'`, "pull")
		f.want(t, f.b, `SELECT count(*) FROM session_monitors WHERE session_id='target-main' AND status='active'
 AND description=id AND deadline_at IN ('2026-12-31','2027-01-01','2027-01-02')`, "3")
		f.want(t, f.b, `SELECT json_extract(metadata_json,'$.instance_event_instruction') FROM automation_runs
 WHERE id='check-run'`, "Read the original instruction.")
		f.want(t, f.b, `SELECT state||pending_run_id FROM automation_prechecks WHERE owner_id='check-job'`, "after")
		f.checkAct(t)
		f.checkPicks(t)
	})
}

func (f *moveFixture) checkPendingMovePlan(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	res, err := f.a.Instances().MoveResources(ctx, &f.x)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.a.Instances().MovePlan(ctx, &f.x, &res)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, item := range plan.Moves {
		counts[item.Code] += item.Count
	}
	if counts["reports"] != 1 || counts["timers"] != 3 || counts["jobs"] != 2 || res.Names["act-job"] != "Act" ||
		counts["triggers"] != 1 || len(plan.Missing) != 1 || plan.Missing[0].Name != "Local" ||
		plan.Missing[0].Code != "webhook_addresses" || !slices.Contains(plan.Stays, plan.Missing[0]) {
		t.Fatalf("unexpected move plan = %+v", plan)
	}
}

type moveFixture struct {
	a, b   *GlobalDB
	x      instancemove.Transfer
	now    time.Time
	action heartbeat.ActionDecl
}

func newMoveFixture(t *testing.T) *moveFixture {
	t.Helper()
	f := &moveFixture{a: openTestGlobalDB(t), b: openTestGlobalDB(t), now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		action: heartbeat.ActionDecl{ID: "report", Title: "Report", Instructions: "Write a report."}}
	source, main := registerHeartbeatWorkspaceAndSession(t, f.a, "source", "source-main")
	target, _ := registerHeartbeatWorkspaceAndSession(t, f.b, "target", "target-main")
	instance, err := f.a.Instances().
		Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder",
			WorkspaceID: source, PermissionCeiling: "{}", CreatedByKind: "human"}, main, 10)
	if err != nil {
		t.Fatal(err)
	}
	f.x = instancemove.Transfer{
		MoveID:          "first",
		AgentName:       "coder",
		InstanceID:      instance.ID,
		Generation:      1,
		MaxPayloadBytes: 1 << 20,
		Source:          instancemove.Endpoint{ComputerID: "A", ProfileID: instance.ProfileID, WorkspaceID: source},
		Target:          instancemove.Endpoint{ComputerID: "B", ProfileID: instance.ProfileID, WorkspaceID: target},
	}
	f.exec(t, f.a, `UPDATE agent_instances SET ignore_after=3 WHERE id=?`, instance.ID)
	f.exec(t, f.a, `INSERT INTO notice_pushes(notice_id,collapse_id,instance_id,profile_id,workspace_id,session_id,kind,
 title,body,urgent,created_at,updated_at) VALUES ('note','collapse',?,?,?,'source-main','direct','Title','Body',0,1,1)`,
		instance.ID, instance.ProfileID, source)
	f.journal(t)
	return f
}

func (f *moveFixture) journal(t *testing.T) {
	t.Helper()
	for _, side := range []struct {
		db   *GlobalDB
		role string
	}{{f.a, instancemove.Source}, {f.b, instancemove.Target}} {
		j := &instancemove.Journal{Transfer: f.x, Role: side.role, Phase: instancemove.Freeze, Attempt: 1}
		if err := side.db.Instances().InsertMove(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
}

func (*moveFixture) exec(t *testing.T, db *GlobalDB, query string, args ...any) {
	t.Helper()
	if _, err := db.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (*moveFixture) want(t *testing.T, db *GlobalDB, query, want string) {
	t.Helper()
	var got string
	if err := db.db.QueryRowContext(t.Context(), query).Scan(&got); err != nil || got != want {
		t.Fatalf("%s returned %q, want %q, error %v", query, got, want, err)
	}
}

func (f *moveFixture) freeze(t *testing.T) instancemove.Snapshot {
	t.Helper()
	snap, err := f.a.Instances().FreezeMove(t.Context(), &f.x, "user")
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

const moveSourceSlug = "source-secret"

func (f *moveFixture) export(t *testing.T, snap instancemove.Snapshot) instancemove.Payload {
	t.Helper()
	p, err := f.a.Instances().ExportMove(t.Context(), &f.x, snap, jsontext.Value(`{}`),
		func(_ context.Context, _, _, message string) (bool, error) { return message == "monitor:started", nil })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(p.Data), moveSourceSlug) || strings.Contains(string(p.Data), "wbh_original") {
		t.Fatal("The payload contains a local secret.")
	}
	return p
}

func (f *moveFixture) prepare(t *testing.T, p instancemove.Payload) instancemove.Snapshot {
	t.Helper()
	validate := func(jsontext.Value, []string, []string) error { return nil }
	bad := p
	bad.Digest = "wrong"
	if _, err := f.b.Instances().ImportMove(t.Context(), &f.x, bad, validate); !errors.Is(err, errMoveScope) {
		t.Fatalf("invalid digest = %v", err)
	}
	snap, err := f.b.Instances().ImportMove(t.Context(), &f.x, p, validate)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func (f *moveFixture) seedPending(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	stamp := store.FormatTimestamp(f.now)
	job := automationJobForTest(
		automation.AutomationScopeWorkspace,
		"Report",
		f.x.Source.WorkspaceID,
		automation.JobSourceDynamic,
	)
	job.ID, job.AgentName, job.TargetKind, job.DeliveryMode = "check-job", "coder", automation.TargetKindAgentInstance, "check"
	job.ActionID, job.ActionLinkedBy = "report", "operator"
	job, err := f.a.CreateJob(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	schedule := &agentinstance.PickSchedule{
		JobID:    job.ID,
		RunID:    "check-run",
		EventID:  "check-event",
		ActionID: job.ActionID,
		LinkedBy: job.ActionLinkedBy,
		Revision: automation.ScheduleRevision(&job, new(automation.ScheduleAction(f.action))),
	}
	job.WorkspaceID, job.TargetInstanceScope = f.x.Target.WorkspaceID, f.x.Target.WorkspaceID
	if _, err = f.b.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	f.exec(t, f.a, `INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,created_at)
 VALUES('report',?,'report-key','proposal','{"proposals":[{"title":"Manual"},{"title":"Linked","action":"report"}]}',?)`,
		f.x.InstanceID, stamp)
	for i, actor := range []string{pickActorOperator, pickActorAutoAccept} {
		req := agentinstance.PickRequest{
			Actor:         actor,
			InstanceID:    f.x.InstanceID,
			ReportID:      "report",
			ProposalIndex: i,
			QueueCap:      10,
		}
		proposal := agentinstance.ProposalPayload{Title: "Manual"}
		if i == 1 {
			req.Schedule = schedule
			proposal.Title = "Linked"
			proposal.Action = new(agentinstance.ActionSnapshot(f.action))
		}
		if _, err := insertInstancePick(ctx, f.a.db, req, proposal, f.now); err != nil {
			t.Fatal(err)
		}
	}
	f.exec(t, f.a, `INSERT INTO automation_runs(id,profile_id,job_id,status,metadata_json)
 VALUES ('check-run',?,'check-job','running','{"instance_event_instruction":"Read the original instruction."}')`, store.DefaultProfileID)
	f.exec(
		t,
		f.a,
		`INSERT INTO agent_instance_events(id,instance_id,trigger_id,run_id,summary,received_at,source_kind,job_id)
 VALUES ('check-event',?,'','check-run','Report',?,'job','check-job')`,
		f.x.InstanceID,
		stamp,
	)
	f.exec(t, f.a, `INSERT INTO automation_prechecks(owner_kind,owner_id,ref_digest,state,pending_state,pending_run_id)
 VALUES ('job','check-job','ref','before','after','check-run')`)
	f.exec(t, f.a, `INSERT INTO automation_triggers(id,profile_id,scope,name,agent_name,workspace_id,prompt,event,
 retry,fire_limit,created_at,updated_at,target_kind,endpoint_slug) VALUES
 ('webhook',?,'workspace','Local','coder',?,'Local','webhook','{}','{}',?,?,'agent_instance','source-secret')`,
		store.DefaultProfileID, f.x.Source.WorkspaceID, stamp, stamp)
	f.seedWakes(t)
}

func (f *moveFixture) seedWakes(t *testing.T) {
	t.Helper()
	stamp := store.FormatTimestamp(f.now)
	for _, deadline := range []string{"2026-12-31", "2027-01-01", "2027-01-02"} {
		f.exec(t, f.a, `INSERT INTO session_monitors(id,session_id,workspace_id,profile_id,kind,description,status,
 created_at,deadline_at,version) VALUES (?,'source-main',?,?,'timer',?,'active',?,?,1)`,
			deadline, f.x.Source.WorkspaceID, store.DefaultProfileID, deadline, stamp, deadline)
	}
	for _, msg := range []string{"monitor:fired", "monitor:started"} {
		prompt := &store.SessionInputSyntheticPrompt{
			RunID:    "run-" + msg,
			Metadata: []byte(`{"kind":"monitor","wake_event_id":"fired"}`),
		}
		text := "Started"
		if msg == "monitor:fired" {
			prompt.CoalesceKey = "monitor"
			prompt.CoalescedMessageIDs = []string{"monitor:pull:2"}
			text = "Timer" + coalesceWakeSeparator + "Pull request"
		}
		if _, err := insertSessionInputQueueEntry(t.Context(), f.a.db, store.SessionInputQueueInsert{
			ID:              "input-" + msg,
			MessageID:       msg,
			SessionID:       "source-main",
			TurnID:          "turn-" + msg,
			Now:             f.now,
			Mode:            "queue",
			Delivery:        "after_turn",
			Text:            text,
			SyntheticPrompt: prompt,
			OwnerKind:       store.SessionInputOwnerSynthetic,
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.exec(
		t,
		f.a,
		`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,workspace_id,prompt,retry,fire_limit,
 created_at,updated_at,target_kind,delivery_mode,authored_by,author_words_json)
 VALUES ('act-job',?,'workspace','Act','coder',?,'Act','{}','{}',?,?,'agent_instance','act','operator','[]')`,
		store.DefaultProfileID,
		f.x.Source.WorkspaceID,
		stamp,
		stamp,
	)
	f.exec(
		t,
		f.a,
		`INSERT INTO automation_scheduler_state(job_id,schedule_hash,updated_at) VALUES ('act-job','hash',?)`,
		stamp,
	)
	f.exec(t, f.a, `INSERT INTO automation_runs(id,profile_id,job_id,status,fire_id,scheduled_at,queue_session_id,
 turn_id,queue_message_id) VALUES ('act-run',?,'act-job','running','fire',?,'source-main','turn-act','job:act-run')`,
		store.DefaultProfileID, stamp)
}

func (f *moveFixture) checkAct(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	c := automation.SchedulerClaim{ProfileID: store.DefaultProfileID, WorkspaceID: f.x.Target.WorkspaceID,
		JobID: "act-job", RunID: "act-run", FireID: "fire", ScheduledAt: f.now, ClaimedAt: f.now, ScheduleHash: "hash"}
	claimed, err := f.b.ClaimScheduledRun(ctx, c)
	if err != nil || claimed.Run.ID != c.RunID || claimed.Skipped {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	if _, err := f.b.SetScheduledDeferral(ctx, c, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.b.ClaimScheduledRun(ctx, c); !errors.Is(err, automation.ErrScheduledFireAlreadyClaimed) {
		t.Fatalf("second claim = %v", err)
	}
}

func (f *moveFixture) checkPicks(t *testing.T) {
	t.Helper()
	f.want(t, f.b, `SELECT count(*) FROM agent_instance_proposal_picks WHERE target_session_id='target-main'`, "2")
	f.want(t, f.b, `SELECT count(*) FROM session_input_queue WHERE human_ingress=1 AND owner_kind IS NULL`, "1")
	f.exec(t, f.b, `UPDATE session_input_queue SET status='dispatching' WHERE message_id='pick:report:1'`)
	var entry string
	if err := f.b.db.QueryRowContext(t.Context(), `SELECT id FROM session_input_queue WHERE message_id='pick:report:1'`).
		Scan(&entry); err != nil {
		t.Fatal(err)
	}
	target := heartbeat.CheckTarget{DefinitionDir: t.TempDir()}
	target.Policy.Enabled = true
	target.Policy.Frontmatter.Actions = []heartbeat.ActionDecl{f.action}
	gate := PickAdmission{Repo: f.b.Instances(), SessionID: "target-main", EntryID: entry,
		Resolve: func(context.Context, string) (heartbeat.CheckTarget, error) { return target, nil }}
	if err := gate.AdmitAutoPick(t.Context(), "report", 1); !errors.Is(err, agentinstance.ErrAutoPickRefused) {
		t.Fatalf("admission = %v", err)
	}
	f.want(
		t,
		f.b,
		`SELECT json_extract(payload,'$.reason') FROM agent_instance_reports WHERE kind='failure'`,
		"unapproved",
	)
	f.want(t, f.b, `SELECT status FROM session_input_queue WHERE message_id='pick:report:0'`, "queued")
}
