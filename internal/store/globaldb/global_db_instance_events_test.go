package globaldb

import (
	"errors"
	"fmt"
	"testing"
	"time"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat"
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
	}{
		{"dynamic expiry", automation.JobSourceDynamic, true},
		{"config expiry", automation.JobSourceConfig, true},
		{"terminal failure", automation.JobSourceDynamic, false},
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
				for i := range 3 {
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
					settled, err := repo.Finish(
						ctx,
						heartbeat.FinishRequest{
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
