package globaldb

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func quietCheckFixture(t *testing.T) (*GlobalDB, *InstanceRepo, string, time.Time) {
	t.Helper()
	db := openTestGlobalDB(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	id := "quiet-fixture"
	if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES (?,?,'quiet-agent','active','human','operator',?,?)`, id, store.DefaultProfileID, store.FormatTimestamp(now), store.FormatTimestamp(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().
		ExecContext(t.Context(), "INSERT INTO agent_instance_wake_state(instance_id) VALUES (?)", id); err != nil {
		t.Fatal(err)
	}
	instances := db.Instances()
	return db, instances, id, now
}

func insertQuietCheck(
	t *testing.T,
	db *GlobalDB,
	instance, id, result, reason string,
	at time.Time,
	outcome, failed bool,
) {
	t.Helper()
	if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events
 (id,workspace_id,agent_name,instance_id,source,result,reason,created_at,expires_at,sources_asked)
 VALUES (?,'','quiet-agent',?,'timer',?,?,?,?,1)`, id, instance, result, reason, store.FormatTimestamp(at), store.FormatTimestamp(at.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if outcome {
		status, code := "ok", ""
		if failed {
			status, code = "failing", "source_timeout"
		}
		if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_source_outcomes
  (check_id,instance_id,source_id,polled,result,error_code,created_at,expires_at)
  VALUES (?,?,'alarms',0,?,?,?,?)`, id, instance, status, code, store.FormatTimestamp(at), store.FormatTimestamp(at.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
}

func testQuietCheckInClassification(t *testing.T) {
	t.Helper()
	t.Run("Should classify every stored reason without treating missing evidence as silence", func(t *testing.T) {
		t.Parallel()
		db, repo, id, now := quietCheckFixture(t)
		reasons := []string{
			"wake_sent",
			"heartbeat_disabled",
			"heartbeat_invalid",
			"heartbeat_no_policy",
			"heartbeat_rate_limited",
			"heartbeat_no_eligible_session",
			"cooldown_active",
			"quiet_window",
			"session_not_found",
			"session_unhealthy",
			"session_not_attachable",
			"session_prompt_active",
			"session_prompt_active_race",
			"synthetic_prompt_failed",
			"wake_coalesced",
			"quiet",
			"reported",
			"cancelled", //nolint:misspell // stored wire enum
			"source_poll_in_flight",
			"digest_empty",
			"digest_unchanged",
			"policy_disabled",
			"definition_not_always_on",
			"definition_missing",
			"no_slot",
			"hook_cancelled", //nolint:misspell // stored wire enum
			"duplicate_suppressed",
			"triage_unsupported",
			"triage_output_invalid",
			"triage_timeout",
			"triage_interrupted",
			"triage_config_unavailable",
			"triage_failed",
			"incomplete_read",
			"scheduled_briefing",
			"outside_active_days",
		}
		for index, reason := range reasons {
			key, result, want := fmt.Sprintf("check-%02d", index), "skipped", "not_run"
			switch reason {
			case "quiet", "reported":
				result, want = reason, ""
			case "quiet_window", "outside_active_days":
				want = "outside_active_window"
			case "digest_empty":
				want = "nothing_found"
			case "digest_unchanged":
				want = "nothing_changed"
			}
			at := now.Add(time.Duration(index) * time.Second)
			insertQuietCheck(t, db, id, key, result, reason, at, true, false)
			checks, err := repo.ListCheckIns(t.Context(), id, "", 1)
			if err != nil || len(checks) != 1 {
				t.Fatalf("read %s: %#v %v", reason, checks, err)
			}
			if checks[0].QuietReason != want || checks[0].Evidence != "recorded" ||
				checks[0].CalledModel != (want == "") {
				t.Fatalf("classification %s: %#v", reason, checks[0])
			}
			if want == "not_run" {
				filtered, err := repo.ListFilteredCheckIns(
					t.Context(),
					id,
					"",
					2,
					agentinstance.CheckInFilter{QuietReason: want, RawReason: reason, Evidence: "recorded"},
				)
				if err != nil || len(filtered) != 1 || filtered[0].ID != key {
					t.Fatalf("raw reason %s: %#v %v", reason, filtered, err)
				}
			}
		}
		insertQuietCheck(t, db, id, "missing-outcome", "skipped", "digest_empty", now.Add(time.Hour), false, false)
		checks, err := repo.ListFilteredCheckIns(
			t.Context(),
			id,
			"",
			1,
			agentinstance.CheckInFilter{Evidence: "unknown"},
		)
		if err != nil || len(checks) != 1 || checks[0].ID != "missing-outcome" || checks[0].Evidence != "unknown" {
			t.Fatalf("missing outcome: %#v %v", checks, err)
		}
	})
	t.Run("Should prioritize failed sources including backoff over empty and unchanged digests", func(t *testing.T) {
		t.Parallel()
		db, repo, id, now := quietCheckFixture(t)
		for index := range 9 {
			insertQuietCheck(
				t,
				db,
				id,
				fmt.Sprintf("failed-%d", index),
				"skipped",
				"digest_empty",
				now.Add(time.Duration(index)*time.Second),
				true,
				true,
			)
		}
		insertQuietCheck(t, db, id, "model", "quiet", "quiet", now.Add(time.Minute), true, true)
		summary, err := repo.QuietCheckIns(t.Context(), id, agentinstance.CheckInFilter{})
		if err != nil || len(summary.Groups) != 1 || summary.Groups[0].Reason != "source_failed" ||
			summary.Groups[0].Count != 9 ||
			summary.RecordedTotal != 10 ||
			summary.CalledModelTotal != 1 {
			t.Fatalf("summary: %#v %v", summary, err)
		}
		filtered, err := repo.QuietCheckIns(t.Context(), id, agentinstance.CheckInFilter{QuietReason: "nothing_found"})
		if err != nil || len(filtered.Groups) != 0 || len(filtered.SourceFailures) != 1 ||
			filtered.SourceFailures[0].Count != 10 ||
			filtered.SourceFailures[0].CalledModelCount != 1 ||
			filtered.RecordedTotal != 10 {
			t.Fatalf("filtered summary: %#v %v", filtered, err)
		}
		rows, err := repo.ListFilteredCheckIns(
			t.Context(),
			id,
			"",
			20,
			agentinstance.CheckInFilter{FailedSource: "alarms"},
		)
		if err != nil || len(rows) != 10 || !rows[0].CalledModel || rows[0].Sources[0].Polled {
			t.Fatalf("failures: %#v %v", rows, err)
		}
	})
}

func testQuietCheckInPagination(t *testing.T) {
	t.Helper()
	t.Run("Should page overlapping evidence groups with inclusive start and exclusive end", func(t *testing.T) {
		t.Parallel()
		db, repo, id, now := quietCheckFixture(t)
		for index := range 12 {
			insertQuietCheck(
				t,
				db,
				id,
				fmt.Sprintf("page-%02d", index),
				"skipped",
				"digest_empty",
				now.Add(time.Duration(index)*time.Second),
				index%2 == 0,
				false,
			)
		}
		filter := agentinstance.CheckInFilter{
			Since: store.FormatTimestamp(now.Add(2 * time.Second)),
			Until: store.FormatTimestamp(now.Add(10 * time.Second)),
		}
		summary, err := repo.QuietCheckIns(t.Context(), id, filter)
		if err != nil || len(summary.Groups) != 2 || summary.RecordedTotal != 8 || summary.UnknownTotal != 4 {
			t.Fatalf("summary: %#v %v", summary, err)
		}
		for _, group := range summary.Groups {
			filter.QuietReason, filter.RawReason, filter.Evidence = group.Reason, group.RawReason, group.Evidence
			cursor, count := "", int64(0)
			seen := map[string]bool{}
			for {
				rows, err := repo.ListFilteredCheckIns(t.Context(), id, cursor, 1, filter)
				if err != nil {
					t.Fatal(err)
				}
				if len(rows) == 0 {
					break
				}
				if seen[rows[0].ID] || rows[0].Evidence != group.Evidence {
					t.Fatalf("wrong page: %#v", rows)
				}
				seen[rows[0].ID] = true
				count++
				cursor = rows[0].ID
			}
			if count != group.Count {
				t.Fatalf("pages=%d group=%d", count, group.Count)
			}
		}
		rows, err := repo.ListCheckIns(t.Context(), id, "", 20)
		if err != nil || len(rows) != 12 {
			t.Fatalf("unfiltered: %d %v", len(rows), err)
		}
	})
}

func testHeartbeatSourceOutcomeTransactions(t *testing.T) {
	t.Helper()
	t.Run("Should sanitize and bound source errors before persistence", func(t *testing.T) {
		t.Parallel()
		_, repo, id, now := quietCheckFixture(t)
		raw := "Authorization: Bearer synthetic-private-token " + strings.Repeat("x", 800)
		item := heartbeat.PolledSource{
			Ref: source.Ref{ID: "alarms"},
			Err: &source.Error{Code: "source_timeout", Detail: raw},
		}
		ok, err := repo.Skip(
			t.Context(),
			heartbeat.SkipRequest{
				InstanceID:  id,
				ManualCheck: true,
				Now:         now,
				ExpiresAt:   now.Add(time.Hour),
				Reason:      "digest_empty",
				Sources:     []heartbeat.PolledSource{item},
			},
		)
		if err != nil || !ok {
			t.Fatalf("skip: %v %v", ok, err)
		}
		rows, err := repo.readQueries.ListHeartbeatSourceOutcomes(
			t.Context(),
			sqlcgen.ListHeartbeatSourceOutcomesParams{InstanceID: id, CheckID: "missing"},
		)
		if err != nil || len(rows) != 0 {
			t.Fatalf("foreign check: %#v %v", rows, err)
		}
		checks, err := repo.ListCheckIns(t.Context(), id, "", 1)
		if err != nil || len(checks) != 1 || len(checks[0].Sources) != 1 {
			t.Fatalf("check: %#v %v", checks, err)
		}
		stored, err := repo.readQueries.ListHeartbeatSourceOutcomes(
			t.Context(),
			sqlcgen.ListHeartbeatSourceOutcomesParams{InstanceID: id, CheckID: checks[0].ID},
		)
		if err != nil || len(stored) != 1 || stored[0].ErrorDetail != source.Failure("source_timeout", raw).Detail ||
			len(stored[0].ErrorDetail) > 500 {
			t.Fatalf("stored error: %#v %v", stored, err)
		}
	})
	t.Run(
		"Should persist source outcomes on skip and admission and expire them with the completed wake",
		func(t *testing.T) {
			t.Parallel()
			db, repo, id, now := quietCheckFixture(t)
			refs := []source.Ref{{ID: "alarms", Script: "poll"}, {ID: "healthy", Script: "poll"}}
			states, err := repo.SourceStates(t.Context(), id, refs, false, now)
			if err != nil {
				t.Fatal(err)
			}
			batch := []heartbeat.PolledSource{
				{Ref: refs[0], Err: source.Failure("source_timeout", "failed"), Polled: false},
				{Ref: refs[1], RefDigest: states[1].RefDigest, Generation: states[1].Generation, Polled: true},
			}
			expiry := now.Add(time.Hour)
			ok, err := repo.Skip(
				t.Context(),
				heartbeat.SkipRequest{
					InstanceID:  id,
					ManualCheck: true,
					Now:         now,
					ExpiresAt:   expiry,
					Reason:      "digest_empty",
					Sources:     batch,
				},
			)
			if err != nil || !ok {
				t.Fatalf("skip: %v %v", ok, err)
			}
			states, err = repo.SourceStates(t.Context(), id, refs, true, now)
			if err != nil {
				t.Fatal(err)
			}
			batch[1].Generation = states[1].Generation
			ok, err = repo.Admit(
				t.Context(),
				heartbeat.AdmitRequest{
					InstanceID:    id,
					OccurrenceID:  "admitted",
					ManualCheck:   true,
					MaxConcurrent: 1,
					Now:           now,
					ExpiresAt:     expiry,
					Sources:       batch,
				},
			)
			if err != nil || !ok {
				t.Fatalf("admit: %v %v", ok, err)
			}
			before, err := repo.QuietCheckIns(t.Context(), id, agentinstance.CheckInFilter{})
			if err != nil || before.RecordedTotal != 1 {
				t.Fatalf("inflight appeared: %#v %v", before, err)
			}
			finishedAt := now.Add(time.Minute)
			_, err = repo.Finish(
				t.Context(),
				&heartbeat.FinishRequest{
					InstanceID:   id,
					OccurrenceID: "admitted",
					Source:       "instance_check",
					Result:       "quiet",
					Reason:       "quiet",
					Now:          finishedAt,
					ExpiresAt:    finishedAt.Add(time.Hour),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			summary, err := repo.QuietCheckIns(t.Context(), id, agentinstance.CheckInFilter{})
			if err != nil || summary.RecordedTotal != 2 || summary.CalledModelTotal != 1 ||
				summary.SourceFailures[0].Count != 2 ||
				summary.SourceFailures[0].CalledModelCount != 1 {
				t.Fatalf("finished: %#v %v", summary, err)
			}
			checks, err := repo.ListCheckIns(t.Context(), id, "", 10)
			if err != nil || len(checks) != 2 || len(checks[0].Sources) != 2 ||
				checks[0].Sources[1].LastSuccessAt != store.FormatTimestamp(now) {
				t.Fatalf("sources: %#v %v", checks, err)
			}
			if _, err := db.SweepHeartbeatWakeEvents(t.Context(), expiry.Add(time.Second), 100); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.DB().
				QueryRowContext(t.Context(), "SELECT count(*) FROM agent_heartbeat_source_outcomes").
				Scan(&count); err != nil ||
				count != 2 {
				t.Fatalf("retained outcomes: %d %v", count, err)
			}
			if _, err := db.SweepHeartbeatWakeEvents(t.Context(), finishedAt.Add(2*time.Hour), 100); err != nil {
				t.Fatal(err)
			}
			if err := db.DB().
				QueryRowContext(t.Context(), "SELECT count(*) FROM agent_heartbeat_source_outcomes").
				Scan(&count); err != nil ||
				count != 0 {
				t.Fatalf("expired outcomes: %d %v", count, err)
			}
		},
	)
	t.Run("Should roll back all outcomes without preventing a heartbeat when recording fails", func(t *testing.T) {
		t.Parallel()
		db, repo, id, now := quietCheckFixture(t)
		item := heartbeat.PolledSource{
			Ref: source.Ref{ID: "duplicate"},
			Err: source.Failure("source_timeout", "failed"),
		}
		for _, admit := range []bool{false, true} {
			var ok bool
			var err error
			if admit {
				ok, err = repo.Admit(
					t.Context(),
					heartbeat.AdmitRequest{
						InstanceID:    id,
						OccurrenceID:  "failed-recording",
						ManualCheck:   true,
						MaxConcurrent: 1,
						Now:           now,
						ExpiresAt:     now.Add(time.Hour),
						Sources:       []heartbeat.PolledSource{item, item},
					},
				)
			} else {
				ok, err = repo.Skip(
					t.Context(),
					heartbeat.SkipRequest{
						InstanceID:  id,
						ManualCheck: true,
						Now:         now,
						ExpiresAt:   now.Add(time.Hour),
						Reason:      "digest_empty",
						Sources:     []heartbeat.PolledSource{item, item},
					},
				)
			}
			if err != nil || !ok {
				t.Fatalf("heartbeat admit=%v: %v %v", admit, ok, err)
			}
		}
		var outcomes int
		if err := db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_heartbeat_source_outcomes").
			Scan(&outcomes); err != nil ||
			outcomes != 0 {
			t.Fatalf("partial outcomes: %d %v", outcomes, err)
		}
		finished, err := repo.Finish(t.Context(), &heartbeat.FinishRequest{
			InstanceID:   id,
			OccurrenceID: "failed-recording",
			Source:       "instance_check",
			Result:       "quiet",
			Reason:       "quiet",
			Now:          now.Add(time.Minute),
			ExpiresAt:    now.Add(time.Hour),
		})
		if err != nil || !finished.Changed {
			t.Fatalf("finish after failed recording: %#v %v", finished, err)
		}
		checks, err := repo.ListCheckIns(t.Context(), id, "", 10)
		if err != nil || len(checks) != 2 || checks[0].Evidence != "unknown" || checks[1].Evidence != "unknown" ||
			len(checks[0].Sources) != 0 {
			t.Fatalf("partial outcomes survived: %#v %v", checks, err)
		}
	})
	t.Run("Should mark missing sightings as unknown in the writer transaction", func(t *testing.T) {
		t.Parallel()
		db, repo, id, now := quietCheckFixture(t)
		insertQuietCheck(t, db, id, "missing", "skipped", "digest_empty", now, true, false)
		err := store.ExecuteWriteOperation(
			t.Context(),
			db.DB(),
			"mark missing sightings",
			func(ctx context.Context, tx *store.WriteTx) error {
				return RaiseHeartbeatSourceItemsMissing(ctx, tx, id, "missing", "alarms", 1)
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		checks, err := repo.ListCheckIns(t.Context(), id, "", 1)
		if err != nil || checks[0].Evidence != "unknown" || checks[0].Sources[0].ItemsMissing != 1 {
			t.Fatalf("missing evidence: %#v %v", checks, err)
		}
	})
}
