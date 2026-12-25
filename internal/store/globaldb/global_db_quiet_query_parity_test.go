package globaldb

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func testQuietQueryParity(t *testing.T) {
	t.Helper()
	t.Run("Should keep list single totals groups sources and errors classifications aligned", func(t *testing.T) {
		t.Parallel()
		db, repo, instance, now := quietCheckFixture(t)
		cases := []struct {
			result, raw, reason, evidence                             string
			asked                                                     int
			outcome, failed, writeFailed, missing, occurrence, called bool
		}{
			{
				result:   "skipped",
				raw:      "quiet_window",
				reason:   "outside_active_window",
				evidence: "recorded",
				asked:    1,
				outcome:  true,
			},
			{result: "skipped", raw: "outside_active_days", reason: "outside_active_window", evidence: "recorded"},
			{result: "skipped", raw: "cooldown_active", reason: "not_run", evidence: "recorded"},
			{result: "skipped", raw: "no_slot", reason: "not_run", evidence: "recorded", asked: 1, outcome: true},
			{
				result:   "skipped",
				raw:      "digest_empty",
				reason:   "nothing_found",
				evidence: "recorded",
				asked:    1,
				outcome:  true,
			},
			{
				result:   "skipped",
				raw:      "digest_unchanged",
				reason:   "nothing_changed",
				evidence: "recorded",
				asked:    1,
				outcome:  true,
			},
			{result: "skipped", raw: "digest_empty", reason: "nothing_found", evidence: "unknown", asked: 1},
			{
				result:   "skipped",
				raw:      "digest_unchanged",
				reason:   "nothing_changed",
				evidence: "unknown",
				asked:    2,
				outcome:  true,
			},
			{
				result:      "skipped",
				raw:         "digest_empty",
				reason:      "nothing_found",
				evidence:    "unknown",
				asked:       1,
				outcome:     true,
				writeFailed: true,
			},
			{
				result:   "skipped",
				raw:      "digest_empty",
				reason:   "nothing_found",
				evidence: "unknown",
				asked:    1,
				outcome:  true,
				missing:  true,
			},
			{
				result:   "skipped",
				raw:      "quiet_window",
				reason:   "source_failed",
				evidence: "recorded",
				asked:    1,
				outcome:  true,
				failed:   true,
			},
			{
				result:   "skipped",
				raw:      "digest_empty",
				reason:   "source_failed",
				evidence: "unknown",
				asked:    2,
				outcome:  true,
				failed:   true,
			},
			{
				result:      "skipped",
				raw:         "digest_empty",
				reason:      "source_failed",
				evidence:    "unknown",
				asked:       1,
				outcome:     true,
				failed:      true,
				writeFailed: true,
			},
			{
				result:   "skipped",
				raw:      "digest_empty",
				reason:   "source_failed",
				evidence: "unknown",
				asked:    1,
				outcome:  true,
				failed:   true,
				missing:  true,
			},
			{result: "quiet", raw: "quiet", evidence: "recorded", asked: 1, outcome: true, failed: true, called: true},
			{
				result:   "reported",
				raw:      "reported",
				evidence: "unknown",
				asked:    2,
				outcome:  true,
				failed:   true,
				called:   true,
			},
			{
				result:     "failed",
				raw:        "triage_failed",
				evidence:   "recorded",
				asked:      1,
				outcome:    true,
				failed:     true,
				occurrence: true,
				called:     true,
			},
			//nolint:misspell // stored wire enum
			{result: "cancelled", raw: "triage_interrupted", evidence: "recorded", occurrence: true, called: true},
			{result: "failed", raw: "triage_unsupported", reason: "not_run", evidence: "recorded", occurrence: true},
			{
				result:     "failed",
				raw:        "triage_config_unavailable",
				reason:     "not_run",
				evidence:   "recorded",
				occurrence: true,
			},
			{result: "failed", raw: "triage_failed", reason: "not_run", evidence: "recorded"},
			{
				result:   "skipped",
				raw:      "digest_empty",
				reason:   "source_failed",
				evidence: "unknown",
				asked:    -1,
				outcome:  true,
				failed:   true,
			},
		}
		for i, tc := range cases {
			key := fmt.Sprintf("parity-%02d", i)
			at := now.Add(time.Duration(i) * time.Second)
			insertQuietCheck(t, db, instance, key, tc.result, tc.raw, at, tc.outcome, tc.failed)
			asked := sql.NullInt64{Int64: int64(tc.asked), Valid: tc.asked >= 0}
			occurrence := ""
			if tc.occurrence {
				occurrence = "occ-" + key
				if _, err := db.DB().ExecContext(t.Context(),
					"UPDATE agent_heartbeat_source_outcomes SET check_id = ? WHERE check_id = ?", occurrence, key); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.DB().ExecContext(t.Context(), `UPDATE agent_heartbeat_wake_events
 SET sources_asked = ?, source_outcomes_failed = ?, occurrence_id = ? WHERE id = ?`,
				asked, tc.writeFailed, occurrence, key); err != nil {
				t.Fatal(err)
			}
			if tc.missing {
				if _, err := db.DB().ExecContext(t.Context(),
					"UPDATE agent_heartbeat_source_outcomes SET items_missing = 1 WHERE check_id = ?", key); err != nil {
					t.Fatal(err)
				}
			}
		}
		for i, tc := range cases {
			key := fmt.Sprintf("parity-%02d", i)
			at := now.Add(time.Duration(i) * time.Second)
			since, until := store.FormatTimestamp(at), store.FormatTimestamp(at.Add(time.Second))
			rows, err := repo.readQueries.ListCheckInClassifications(
				t.Context(),
				sqlcgen.ListCheckInClassificationsParams{
					InstanceID: instance, Ids: fmt.Sprintf("[%q]", key),
				},
			)
			if err != nil || len(rows) != 1 {
				t.Fatalf("%s rows: %#v %v", key, rows, err)
			}
			one := rows[0]
			if one.QuietReason != tc.reason || one.Evidence != tc.evidence ||
				(one.CalledModel != 0) != tc.called {
				t.Fatalf("%s single: %#v %v", key, one, err)
			}
			summary, err := repo.QuietCheckIns(
				t.Context(),
				instance,
				agentinstance.CheckInFilter{Since: since, Until: until},
			)
			if err != nil {
				t.Fatal(err)
			}
			var recorded, unknown, called int64
			if tc.asked >= 0 {
				recorded = 1
				if tc.evidence == "unknown" {
					unknown = 1
				}
				if tc.called {
					called = 1
				}
			}
			if summary.RecordedTotal != recorded || summary.UnknownTotal != unknown ||
				summary.CalledModelTotal != called {
				t.Fatalf("%s totals: %#v", key, summary)
			}
			groups, err := repo.readQueries.ListQuietCheckInGroups(t.Context(), sqlcgen.ListQuietCheckInGroupsParams{
				InstanceID: instance, Since: since, Until: until,
			})
			if err != nil || int64(len(groups)) != recorded {
				t.Fatalf("%s aggregate rows: %#v %v", key, groups, err)
			}
			if recorded == 1 &&
				(groups[0].Reason != one.QuietReason || groups[0].Evidence != one.Evidence || groups[0].CalledModel != one.CalledModel || groups[0].Count != 1) {
				t.Fatalf("%s aggregate differs from single: %#v", key, groups[0])
			}
			if recorded == 1 && !tc.called {
				if len(summary.Groups) != 1 || summary.Groups[0].Reason != one.QuietReason ||
					summary.Groups[0].Evidence != one.Evidence ||
					summary.Groups[0].Count != 1 {
					t.Fatalf("%s groups: %#v", key, summary.Groups)
				}
				wantRaw := ""
				if tc.reason == "not_run" {
					wantRaw = tc.raw
				}
				if summary.Groups[0].RawReason != wantRaw {
					t.Fatalf("%s raw reason: %#v", key, summary.Groups[0])
				}
			} else if len(summary.Groups) != 0 {
				t.Fatalf("%s unexpected quiet group: %#v", key, summary.Groups)
			}
			if recorded == 1 && tc.failed {
				if len(summary.SourceFailures) != 1 || summary.SourceFailures[0].Count != 1 ||
					summary.SourceFailures[0].CalledModelCount != called {
					t.Fatalf("%s failures: %#v", key, summary.SourceFailures)
				}
			} else if len(summary.SourceFailures) != 0 {
				t.Fatalf("%s unexpected failures: %#v", key, summary.SourceFailures)
			}
			for _, reason := range []string{"", "source_failed", "outside_active_window", "not_run", "nothing_changed", "nothing_found"} {
				for _, evidence := range []string{"recorded", "unknown"} {
					matches := recorded == 1 && (reason == "" || reason == tc.reason) && evidence == tc.evidence
					rawReason := ""
					if reason == "not_run" {
						rawReason = tc.raw
					}
					filter := agentinstance.CheckInFilter{
						Since:       since,
						Until:       until,
						QuietReason: reason,
						Evidence:    evidence,
					}
					rows, err := repo.ListFilteredCheckIns(t.Context(), instance, "", 100, filter)
					if err != nil || len(rows) > 1 || (len(rows) == 1) != matches {
						t.Fatalf("%s list %s/%s: %#v %v", key, reason, evidence, rows, err)
					}
					if matches &&
						(rows[0].ID != key || rows[0].QuietReason != one.QuietReason || rows[0].Evidence != one.Evidence) {
						t.Fatalf("%s list differs from single: %#v", key, rows[0])
					}
					for _, failedOnly := range []int64{0, 1} {
						sources, err := repo.readQueries.ListQuietCheckInSources(
							t.Context(),
							sqlcgen.ListQuietCheckInSourcesParams{
								InstanceID: instance,
								Since:      since,
								Until:      until,
								Reason:     reason,
								RawReason:  rawReason,
								Evidence:   evidence,
								FailedOnly: failedOnly,
							},
						)
						wantSource := matches && tc.outcome && (failedOnly == 0 || tc.failed)
						if err != nil || len(sources) > 1 || (len(sources) == 1) != wantSource {
							t.Fatalf(
								"%s sources %s/%s failed=%d: %#v %v",
								key,
								reason,
								evidence,
								failedOnly,
								sources,
								err,
							)
						}
						if wantSource && (sources[0].Count != 1 || sources[0].CalledModelCount != called) {
							t.Fatalf("%s source counts: %#v", key, sources)
						}
					}
					last, err := repo.readQueries.ReadLatestQuietSourceError(
						t.Context(),
						sqlcgen.ReadLatestQuietSourceErrorParams{
							InstanceID: instance,
							SourceID:   "alarms",
							Since:      since,
							Until:      until,
							Reason:     reason,
							RawReason:  rawReason,
							Evidence:   evidence,
						},
					)
					if matches && tc.failed {
						if err != nil || last.ErrorCode != "source_timeout" {
							t.Fatalf("%s latest error: %#v %v", key, last, err)
						}
					} else if !errors.Is(err, sql.ErrNoRows) {
						t.Fatalf("%s unexpected error match: %#v %v", key, last, err)
					}
				}
			}
		}
	})
}
