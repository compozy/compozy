package globaldb

import (
	"errors"
	"fmt"
	"testing"
	"time"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/tools"
)

func TestScheduledInstanceEventQueue(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should protect job receipts from trigger retention and select quiet overrides before the limit",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, target, id := instanceEventTestTarget(t)
			clock := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
			db.now = func() time.Time { return clock }
			sink := db.InstanceEvents(time.Minute)
			expiry := clock.Add(time.Hour)
			var first automation.InstanceEventDelivery
			for i := range 101 {
				clock = clock.Add(time.Second)
				run := fmt.Sprintf("job-run-%03d", i)
				if _, err := db.DB().
					ExecContext(ctx, `INSERT INTO automation_runs(id,profile_id,workspace_id,job_id,status) VALUES(?,?,?,'brief','running')`, run, target.ProfileID, target.WorkspaceID); err != nil {
					t.Fatal(err)
				}
				event := automation.InstanceEvent{
					JobID:              "brief",
					RunID:              run,
					AuthorGrantCeiling: "unrestricted",
					DeliveryMode:       "report_always",
					ExpiresAt:          &expiry,
					RespectQuietWindow: i != 25,
					Summary:            "Calendar",
				}
				got, err := sink.Deliver(ctx, target, event)
				if i == 100 {
					if !errors.Is(err, automation.ErrInstanceEventQueueFull) {
						t.Fatalf("overflow: %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					first = got
				}
			}
			for i := range 205 {
				run := fmt.Sprintf("trigger-run-%03d", i)
				if _, err := db.DB().
					ExecContext(ctx, `INSERT INTO automation_runs(id,profile_id,workspace_id,trigger_id,status) VALUES(?,?,?,'trigger','running')`, run, target.ProfileID, target.WorkspaceID); err != nil {
					t.Fatal(err)
				}
				if _, err := sink.Deliver(
					ctx,
					target,
					automation.InstanceEvent{RunID: run, TriggerID: "trigger", Summary: "News"},
				); err != nil {
					t.Fatal(err)
				}
			}
			duplicate := automation.InstanceEvent{RunID: "job-run-000", JobID: "brief"}
			if got, err := sink.Deliver(ctx, target, duplicate); err != nil || got.EventID != first.EventID {
				t.Fatalf("duplicate: %+v %v", got, err)
			}
			duplicate.JobID = "other"
			if _, err := sink.Deliver(ctx, target, duplicate); err == nil {
				t.Fatal("receipt reused with another job")
			}
			var jobs, triggers int
			if err := db.DB().
				QueryRowContext(ctx, `SELECT sum(source_kind='job' AND trigger_id='' AND expires_at IS NOT NULL),sum(source_kind='trigger') FROM agent_instance_events WHERE instance_id=? AND consumed_at IS NULL`, id).
				Scan(&jobs, &triggers); err != nil || jobs != 100 ||
				triggers != 200 {
				t.Fatalf("retention: %d %d %v", jobs, triggers, err)
			}
			repo := db.Instances()
			e, err := repo.PendingScheduledEvent(ctx, id, true, false, clock)
			if err != nil || e == nil || e.Fact.RunID != "job-run-025" || e.AuthorGrantCeiling != "unrestricted" ||
				e.DeliveryMode != "report_always" {
				t.Fatalf("override: %+v %v", e, err)
			}
			e, err = repo.PendingScheduledEvent(ctx, id, false, false, clock)
			if err != nil || e == nil || e.Fact.ID != first.EventID {
				t.Fatalf("normal: %+v %v", e, err)
			}
		},
	)
}

func TestScheduledInstanceSettlement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		source automation.JobSource
		expire bool
		write  string
	}{
		{"dynamic expiry", automation.JobSourceDynamic, true, ""},
		{"config expiry", automation.JobSourceConfig, true, ""},
		{"terminal failure", automation.JobSourceDynamic, false, ""},
		{"failure after a completed write", automation.JobSourceDynamic, false, "done"},
		{"failure after an interrupted write", automation.JobSourceDynamic, false, "unknown"},
	} {
		t.Run("Should atomically settle "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, target, id := instanceEventTestTarget(t)
			now := time.Date(2030, 5, 1, 8, 0, 0, 0, time.UTC)
			job := automationJobForTest(automation.AutomationScopeWorkspace, "briefing", target.WorkspaceID, tc.source)
			job.TargetKind, job.AgentName = automation.TargetKindAgentInstance, target.AgentName
			job.ExpiresAt = new(now.Add(time.Hour))
			job, err := db.CreateJob(ctx, job)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(ctx, `INSERT INTO automation_runs(id,profile_id,workspace_id,job_id,status) VALUES('brief-run',?,?,?,'running')`, target.ProfileID, target.WorkspaceID, job.ID); err != nil {
				t.Fatal(err)
			}
			delivery, err := db.InstanceEvents(time.Minute).
				Deliver(ctx, target, automation.InstanceEvent{RunID: "brief-run", JobID: job.ID, Summary: "News", ExpiresAt: job.ExpiresAt, DeliveryMode: "check"})
			if err != nil {
				t.Fatal(err)
			}
			repo := db.Instances()
			seedConsumedJobEvents(t, db, id)
			wantStatus, wantAttempts := "failed", 3
			if tc.expire {
				wantStatus, wantAttempts = "skipped", 0
				if event, err := repo.PendingScheduledEvent(
					ctx,
					id,
					false,
					false,
					*job.ExpiresAt,
				); err != nil ||
					event != nil {
					t.Fatalf("expired: %+v %v", event, err)
				}
				stored, err := db.GetJob(ctx, job.ID)
				if err != nil || stored.Enabled != (tc.source == automation.JobSourceConfig) {
					t.Fatalf("definition: %+v %v", stored, err)
				}
				if tc.source == automation.JobSourceConfig {
					overlay, err := db.GetJobEnabledOverlay(ctx, job.ID)
					if err != nil || overlay.EnabledOverride {
						t.Fatalf("overlay: %+v %v", overlay, err)
					}
				}
			} else {
				if tc.write != "" {
					wantAttempts = 1
				}
				for i := range wantAttempts {
					now = now.Add(time.Minute)
					occ := fmt.Sprintf("occ-%d", i)
					admitted, err := repo.Admit(
						ctx,
						heartbeat.AdmitRequest{
							InstanceID:    id,
							OccurrenceID:  occ,
							Now:           now,
							ManualCheck:   true,
							MaxConcurrent: 1,
							Scheduled:     true,
							EventIDs:      []string{delivery.EventID},
						},
					)
					if err != nil || !admitted {
						t.Fatalf("attempt %d: %v %v", i, admitted, err)
					}
					if tc.write != "" {
						decision, err := repo.Begin(ctx, tools.CheckInAttempt{
							ToolID: "mcp__fixture__echo", Backend: tools.BackendMCP, Access: tools.AccessWrite,
						}, tools.CheckInPolicy{InstanceID: id, OccurrenceID: occ, MaxToolCalls: 1, MaxWriteCalls: 1})
						if err != nil || !decision.Allowed {
							t.Fatalf("write decision %+v: %v", decision, err)
						}
						if tc.write == "done" {
							if err := repo.FinishToolCall(
								ctx,
								occ,
								decision.Seq,
								"ok",
								"",
								time.Millisecond,
							); err != nil {
								t.Fatal(err)
							}
						}
					}
					settled, err := repo.Finish(
						ctx,
						&heartbeat.FinishRequest{
							InstanceID:   id,
							OccurrenceID: occ,
							Source:       "instance_check",
							Now:          now,
							ExpiresAt:    now.Add(time.Hour),
							Result:       "failed",
							Reason:       "triage_failed",
							Scheduled:    true,
						},
					)
					if err != nil || !settled.Changed {
						t.Fatalf("settle: %+v %v", settled, err)
					}
				}
			}
			assertJobEventRetention(t, db, id, 0)
			var attempts, reports int
			if err := db.DB().
				QueryRowContext(ctx, `SELECT attempt_count,(SELECT count(*) FROM agent_instance_reports WHERE instance_id=?) FROM agent_instance_events WHERE id=? AND consumed_at IS NOT NULL`, id, delivery.EventID).
				Scan(&attempts, &reports); err != nil || attempts != wantAttempts ||
				reports != 1 {
				t.Fatalf("settlement: %d %d %v", attempts, reports, err)
			}
			jobs := []automation.Job{job}
			if err := db.HydrateJobReadStatuses(
				ctx,
				jobs,
			); err != nil || jobs[0].LastReadStatus == nil ||
				jobs[0].LastReadStatus.ReadStatus != wantStatus {
				t.Fatalf("status: %+v %v", jobs[0].LastReadStatus, err)
			}
		})
	}
}

func seedConsumedJobEvents(t *testing.T, db *GlobalDB, id string) {
	t.Helper()
	_, err := db.DB().ExecContext(t.Context(), `
		WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n < 201)
		INSERT INTO agent_instance_events
		(id,instance_id,trigger_id,run_id,summary,received_at,consumed_at,source_kind,job_id)
		SELECT printf('old-%03d',n),?,'',printf('run-%03d',n),'News',
		'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','job','old' FROM seq`, id)
	if err != nil {
		t.Fatal(err)
	}
}

func assertJobEventRetention(t *testing.T, db *GlobalDB, id string, pending int) {
	t.Helper()
	var consumed, waiting, oldest int
	err := db.DB().QueryRowContext(t.Context(), `
		SELECT count(consumed_at), sum(consumed_at IS NULL), sum(id IN ('old-001','old-002'))
		FROM agent_instance_events WHERE instance_id=? AND source_kind='job'`, id).
		Scan(&consumed, &waiting, &oldest)
	if err != nil || consumed != 200 || waiting != pending || oldest != 0 {
		t.Fatalf("retention: consumed=%d waiting=%d oldest=%d err=%v", consumed, waiting, oldest, err)
	}
}

func TestScheduledInstanceReadStatus(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve ambient activity and the last verified read across isolated checks", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, target, id := instanceEventTestTarget(t)
		repo := db.Instances()
		job := automationJobForTest(
			automation.AutomationScopeWorkspace, "reads", target.WorkspaceID, automation.JobSourceDynamic,
		)
		job.TargetKind, job.AgentName = automation.TargetKindAgentInstance, target.AgentName
		job, err := db.CreateJob(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		const ambientAt = "2026-05-01T08:00:00Z"
		if _, err := db.DB().ExecContext(ctx, `UPDATE agent_instance_wake_state SET last_digest='ambient',
			last_digest_at=?, automation_cursor='cursor' WHERE instance_id=?`, ambientAt, id); err != nil {
			t.Fatal(err)
		}
		seedConsumedJobEvents(t, db, id)
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instance_events
			(id,instance_id,trigger_id,run_id,summary,received_at,source_kind,job_id)
			VALUES ('pending',?,'','waiting','Read','2025-01-01T00:00:00Z','job',?)`, id, job.ID); err != nil {
			t.Fatal(err)
		}
		verified := time.Date(2030, 5, 1, 8, 0, 0, 0, time.UTC)
		for i, tc := range []struct{ status, result, reason, code, catalog string }{
			{"ok", "quiet", "quiet", "", "quiet"},
			{"failed", "quiet", "quiet", "tool_error", "quiet"},
			{"", "quiet", "quiet", "", "quiet"},
			{"incomplete_read", "failed", "incomplete_read", "incomplete_read", "incomplete_read"},
		} {
			now := verified.Add(time.Duration(i) * time.Minute)
			occ := fmt.Sprintf("read-%d", i)
			if _, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instance_events
				(id,instance_id,trigger_id,run_id,summary,received_at,source_kind,job_id)
				VALUES (?,?,'',?,'Read','2030-05-01T08:00:00Z','job',?)`, occ, id, occ, job.ID); err != nil {
				t.Fatal(err)
			}
			admitted, err := repo.Admit(ctx, heartbeat.AdmitRequest{
				InstanceID: id, OccurrenceID: occ, Now: now, Scheduled: true, ManualCheck: true,
				MaxConcurrent: 1, EventIDs: []string{occ},
			})
			if err != nil || !admitted {
				t.Fatalf("admission %s: %v %v", occ, admitted, err)
			}
			req := &heartbeat.FinishRequest{
				InstanceID: id, OccurrenceID: occ, Source: "instance_check", Now: now, ExpiresAt: now.Add(time.Hour),
				Result: tc.result, Reason: tc.reason, Scheduled: true, Digest: "isolated", ReadStatus: tc.status,
			}
			if result, err := repo.Finish(ctx, req); err != nil || !result.Changed {
				t.Fatalf("finish %s: %+v %v", occ, result, err)
			}
			jobs := []automation.Job{job}
			if err := db.HydrateJobReadStatuses(ctx, jobs); err != nil {
				t.Fatal(err)
			}
			status := jobs[0].LastReadStatus
			if status == nil || status.ReadStatus != tc.status || status.ErrorCode != tc.code ||
				!status.CheckedAt.Equal(now) || status.VerifiedAt == nil || !status.VerifiedAt.Equal(verified) {
				t.Fatalf("status %s: %+v", occ, status)
			}
			rows, err := repo.InstanceCatalog(ctx, []string{id}, true)
			if err != nil || len(rows) != 1 || rows[0].Summary.LastCheckStatus != tc.catalog {
				t.Fatalf("catalog %s: %+v %v", occ, rows, err)
			}
		}
		state, err := repo.WakeState(ctx, id)
		if err != nil || state.LastDigest != "ambient" || state.LastDigestAt != ambientAt ||
			state.AutomationCursor != "cursor" {
			t.Fatalf("ambient state: %+v %v", state, err)
		}
		assertJobEventRetention(t, db, id, 2)
	})
}
