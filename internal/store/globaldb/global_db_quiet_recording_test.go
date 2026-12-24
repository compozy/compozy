package globaldb

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
)

func quietPolledSources(
	t *testing.T,
	repo *InstanceRepo,
	id string,
	now time.Time,
	names ...string,
) []heartbeat.PolledSource {
	t.Helper()
	refs := make([]source.Ref, len(names))
	for i, name := range names {
		refs[i] = source.Ref{ID: name, Script: "poll"}
	}
	states, err := repo.SourceStates(t.Context(), id, refs, false, now)
	if err != nil {
		t.Fatal(err)
	}
	polled := make([]heartbeat.PolledSource, len(refs))
	for i, ref := range refs {
		polled[i] = heartbeat.PolledSource{
			Ref:        ref,
			RefDigest:  states[i].RefDigest,
			Generation: states[i].Generation,
			Polled:     true,
		}
	}
	return polled
}

func testQuietRecordingBoundary(t *testing.T) {
	t.Helper()
	t.Run("Should record admitted checks without sources as complete evidence", func(t *testing.T) {
		t.Parallel()
		_, repo, id, now := quietCheckFixture(t)
		ok, err := repo.Admit(
			t.Context(),
			heartbeat.AdmitRequest{
				InstanceID:    id,
				OccurrenceID:  "no-sources",
				ManualCheck:   true,
				MaxConcurrent: 1,
				Now:           now,
				ExpiresAt:     now.Add(time.Hour),
			},
		)
		if err != nil || !ok {
			t.Fatalf("admit: %v %v", ok, err)
		}
		finished, err := repo.Finish(t.Context(), &heartbeat.FinishRequest{
			InstanceID:   id,
			OccurrenceID: "no-sources",
			Source:       "instance_check",
			Result:       "quiet",
			Reason:       "quiet",
			Now:          now.Add(time.Minute),
			ExpiresAt:    now.Add(time.Hour),
		})
		if err != nil || !finished.Changed {
			t.Fatalf("finish: %#v %v", finished, err)
		}
		checks, err := repo.ListCheckIns(t.Context(), id, "", 1)
		if err != nil || len(checks) != 1 || checks[0].Evidence != "recorded" || len(checks[0].Sources) != 0 {
			t.Fatalf("no sources: %#v %v", checks, err)
		}
		summary, err := repo.QuietCheckIns(t.Context(), id, agentinstance.CheckInFilter{})
		if err != nil || summary.RecordedTotal != 1 || summary.CalledModelTotal != 1 || summary.UnknownTotal != 0 ||
			len(summary.Groups) != 0 {
			t.Fatalf("summary: %#v %v", summary, err)
		}
	})
	t.Run("Should distinguish unpolled checks from lost outcomes and exclude legacy history", func(t *testing.T) {
		t.Parallel()
		db, repo, id, now := quietCheckFixture(t)
		insertQuietCheck(t, db, id, "legacy", "skipped", "digest_empty", now.Add(-time.Hour), false, false)
		if _, err := db.DB().
			ExecContext(t.Context(), "UPDATE agent_heartbeat_wake_events SET sources_asked=NULL WHERE id='legacy'"); err != nil {
			t.Fatal(err)
		}
		polled := quietPolledSources(t, repo, id, now, "alarms")
		for index, tc := range []struct {
			reason   string
			asked    int
			sources  []heartbeat.PolledSource
			evidence string
		}{
			{"quiet_window", 0, nil, "recorded"},
			{"digest_empty", 0, nil, "recorded"},
			{"quiet_window", 1, polled, "recorded"},
			{"triage_failed", 1, nil, "unknown"},
		} {
			at := now.Add(time.Duration(index) * time.Second)
			ok, err := repo.Skip(t.Context(), heartbeat.SkipRequest{
				InstanceID: id, ManualCheck: true, Reason: tc.reason, Now: at, ExpiresAt: at.Add(time.Hour),
				SourcesAsked: tc.asked, Sources: tc.sources,
			})
			if err != nil || !ok {
				t.Fatalf("skip: %v %v", ok, err)
			}
			checks, err := repo.ListCheckIns(t.Context(), id, "", 1)
			if err != nil || len(checks) != 1 || checks[0].Evidence != tc.evidence {
				t.Fatalf("evidence: %#v %v", checks, err)
			}
		}
		summary, err := repo.QuietCheckIns(t.Context(), id, agentinstance.CheckInFilter{})
		if err != nil || summary.RecordedTotal != 4 || summary.UnknownTotal != 1 ||
			summary.HistoryFrom != store.FormatTimestamp(now) {
			t.Fatalf("history boundary: %#v %v", summary, err)
		}
		for _, group := range summary.Groups {
			checks, err := repo.ListFilteredCheckIns(t.Context(), id, "", 100, agentinstance.CheckInFilter{
				QuietReason: group.Reason, RawReason: group.RawReason, Evidence: group.Evidence,
			})
			if err != nil || int64(len(checks)) != group.Count {
				t.Fatalf("group drilldown: %#v %v", checks, err)
			}
		}
		unknown, err := repo.ListFilteredCheckIns(
			t.Context(),
			id,
			"",
			100,
			agentinstance.CheckInFilter{Evidence: "unknown"},
		)
		if err != nil || len(unknown) != 1 {
			t.Fatalf("unknown drilldown: %#v %v", unknown, err)
		}
		all, err := repo.ListCheckIns(t.Context(), id, "", 100)
		if err != nil || len(all) != 5 || all[4].ID != "legacy" || all[4].Evidence != "unknown" {
			t.Fatalf("legacy retained: %#v %v", all, err)
		}
	})
	t.Run("Should finish a heartbeat when outcome expiry fails without retaining partial updates", func(t *testing.T) {
		t.Parallel()
		db, repo, id, now := quietCheckFixture(t)
		ok, err := repo.Admit(t.Context(), heartbeat.AdmitRequest{
			InstanceID:    id,
			OccurrenceID:  "finish-failure",
			ManualCheck:   true,
			MaxConcurrent: 1,
			Now:           now,
			ExpiresAt:     now.Add(time.Hour),
			Sources:       quietPolledSources(t, repo, id, now, "alarms", "healthy"),
		})
		if err != nil || !ok {
			t.Fatalf("admit: %v %v", ok, err)
		}
		if _, err := db.DB().ExecContext(t.Context(), `CREATE TRIGGER reject_outcome_expiry BEFORE UPDATE OF expires_at
   ON agent_heartbeat_source_outcomes WHEN NEW.source_id='healthy'
   BEGIN SELECT RAISE(ABORT, 'synthetic outcome expiry failure'); END`); err != nil {
			t.Fatal(err)
		}
		finished, err := repo.Finish(t.Context(), &heartbeat.FinishRequest{
			InstanceID: id, OccurrenceID: "finish-failure", Source: "instance_check", Result: "quiet", Reason: "quiet",
			Now: now.Add(time.Minute), ExpiresAt: now.Add(2 * time.Hour),
		})
		if err != nil || !finished.Changed {
			t.Fatalf("finish: %#v %v", finished, err)
		}
		checks, err := repo.ListCheckIns(t.Context(), id, "", 1)
		if err != nil || len(checks) != 1 || checks[0].Evidence != "unknown" || !checks[0].CalledModel ||
			len(checks[0].Sources) != 2 {
			t.Fatalf("finished evidence: %#v %v", checks, err)
		}
		var partial int
		if err := db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_heartbeat_source_outcomes WHERE expires_at<>?", store.FormatTimestamp(now.Add(time.Hour))).
			Scan(&partial); err != nil ||
			partial != 0 {
			t.Fatalf("partial expiry updates: %d %v", partial, err)
		}
		state, err := repo.WakeState(t.Context(), id)
		if err != nil || state.OccurrenceID != "" {
			t.Fatalf("unfinished occurrence: %#v %v", state, err)
		}
	})
}
