package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cases"
)

func caseClockAt(hour, minute int) string {
	return time.Date(2026, 3, 2, hour, minute, 0, 0, time.Local).Format(time.RFC3339)
}

// Invariant: the human output of the case reads follows the documented columns, lines and footers.
// Owner: CLI adapter; suite: TestCaseOutput.
func TestCaseOutput(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 3, 2, 10, 44, 0, 0, time.Local)
	t.Run("Should list cases under headers and count the signals with no work", func(t *testing.T) {
		t.Parallel()
		page := &cases.Page{Total: 1, NoWorkTotal: 14, Cases: []cases.Summary{{
			ID: "case_7Qm2", State: "delivered", Title: "Checkout fails for empty carts",
			Origin:    cases.CaseOrigin{SourceID: "errors", Accessible: true},
			LastAgent: &cases.AgentRef{AgentName: "Implementer"}, Counts: cases.Counts{Failures: 1},
			UpdatedAt: caseClockAt(10, 32),
		}}}
		want := "CASE       STATE      TITLE                           SOURCE  AGENT        FAILURES  UPDATED\n" +
			"case_7Qm2  Delivered  Checkout fails for empty carts  errors  Implementer  1         12 min ago\n\n" +
			"1 case. 14 signals with no work started: add --stage no_work to list them.\n"
		if got := caseListText(page, "", false, now); got != want {
			t.Fatalf("list = %q, want %q", got, want)
		}
	})
	t.Run("Should name the search that matched no case", func(t *testing.T) {
		t.Parallel()
		if got := caseListText(&cases.Page{}, "SHOP-000", false, now); got != "No cases match \"SHOP-000\".\n" {
			t.Fatalf("list = %q", got)
		}
	})
	t.Run("Should name the step whose start has no record", func(t *testing.T) {
		t.Parallel()
		value := &cases.Case{Steps: []cases.Step{
			{Label: "Triage", Attempts: []cases.Attempt{{ID: "pick"}}},
			{Label: "Builder", Attempts: []cases.Attempt{{ID: "lost"}}},
		}}
		for between, want := range map[string]string{"lost": "Builder", "unloaded": "a step"} {
			got := caseGapAgent(value, cases.Gap{Kind: "link_missing", Between: []string{"pick", between}})
			if got != want {
				t.Fatalf("agent of %q = %q, want %q", between, got, want)
			}
		}
	})
	t.Run("Should show the result, the totals and the numbered path", func(t *testing.T) {
		t.Parallel()
		value := &cases.Case{
			ID:       "case_2Rt8",
			Title:    "Cart total is wrong with two coupons",
			State:    "settled",
			Worked:   true,
			PathKind: "last_tried",
			MainPath: []string{"origin", "triage", "investigator"},
			OpenedAt: caseClockAt(14, 0),
			ClosedAt: caseClockAt(14, 38),
			Origin: cases.CaseOrigin{Accessible: true, Signals: []cases.Signal{
				{Key: "SHOP-520", FirstSeenAt: caseClockAt(14, 0)},
			}},
			Batch:  &cases.Batch{SignalCount: 6},
			Counts: cases.Counts{Sessions: 3, Gaps: 1},
			Steps: []cases.Step{
				{ID: "origin", Kind: "origin", Label: "errors"},
				{ID: "triage", Kind: "agent", Label: "Triage", ChosenAttemptID: "pick", Attempts: []cases.Attempt{
					{ID: "pick", Status: "completed", StartedAt: caseClockAt(14, 1)},
				}},
				{
					ID: "investigator", Kind: "agent", Label: "Investigator", ChosenAttemptID: "second",
					StatusTotals: map[string]int{"failed": 1, "completed": 1},
					Attempts: []cases.Attempt{
						{ID: "second", Status: "completed", StartedAt: caseClockAt(14, 10)},
					},
				},
			},
			Links: []cases.Link{
				{From: "", To: "pick", Kind: "picked", Evidence: "recorded"},
				{From: "pick", To: "second", Kind: "delegated", Evidence: "derived", Rule: "unique_signal_key"},
			},
			Gaps: []cases.Gap{
				{Kind: "session_deleted", At: time.Date(2026, 3, 5, 12, 0, 0, 0, time.Local).Format(time.RFC3339)},
			},
		}
		want := "Cart total is wrong with two coupons\n" +
			"Ended, no result recorded\n" +
			"Open for 38 min · 3 sessions · 0 failures · 1 missing record\n\n" +
			"Last path tried\n" +
			"  1  errors        SHOP-520, first seen 14:00, in a batch of 6 signals\n" +
			"  2  Triage        picked at 14:01\n" +
			"  3  Investigator  asked by Triage  derived: unique_signal_key; 1 failed attempt behind it\n" +
			"  !  Missing record: session deleted on 5 Mar\n\n" +
			"Details: compozy case events case_2Rt8\n"
		if got := caseShowText(value, now); got != want {
			t.Fatalf("show = %q, want %q", got, want)
		}
	})
	t.Run("Should keep the time of the pick when the session resumed later", func(t *testing.T) {
		t.Parallel()
		value := &cases.Case{
			MainPath: []string{"triage"},
			Steps: []cases.Step{{
				ID: "triage", Kind: "agent", Label: "Triage", ChosenAttemptID: "resumed",
				Attempts: []cases.Attempt{
					{ID: "pick", Status: "interrupted", StartedAt: caseClockAt(10, 0)},
					{
						ID: "resumed", Status: "completed", StartedAt: caseClockAt(12, 0),
						Relation: &cases.Relation{Kind: "resumed", To: "pick"},
					},
				},
			}},
			Links: []cases.Link{{To: "pick", Kind: "picked", Evidence: "recorded"}},
		}
		if got := caseShowText(value, now); !strings.Contains(got, "picked at 10:00") {
			t.Fatalf("show = %q, want the time of the pick", got)
		}
	})
	t.Run("Should state the pull request and who said it", func(t *testing.T) {
		t.Parallel()
		value := &cases.Case{State: "delivered", Outcome: &cases.Outcome{
			Kind: "pull_request", Artifact: &cases.Artifact{Ref: "#318", State: "open"}, StatedBy: "forge",
		}}
		want := "Delivered. Pull request #318 is open. Stated by the forge."
		if got := caseResultLine(value); got != want {
			t.Fatalf("result = %q, want %q", got, want)
		}
	})
	t.Run("Should keep each attempt and its note on one line", func(t *testing.T) {
		t.Parallel()
		page := &cases.AttemptsPage{Total: 2, Attempts: []cases.Attempt{
			{
				ID: "att-1", Status: "failed", StartedAt: caseClockAt(9, 24), EndedAt: caseClockAt(9, 27),
				Session: &cases.SessionRef{Accessible: true, SessionID: "sess-demo-041"},
				Error:   &cases.AttemptError{Code: "provider_capacity", Detail: "the model has no capacity"},
			},
			{
				ID: "att-2", Status: "completed", StartedAt: caseClockAt(9, 31), EndedAt: caseClockAt(10, 31),
				Session: &cases.SessionRef{Accessible: true, SessionID: "sess-demo-042"},
				Relation: &cases.Relation{
					Kind: "retry", To: "att-1", Evidence: "derived", Rule: "follows_failed_attempt",
				},
			},
		}}
		want := "STATUS     STARTED  DURATION  SESSION        NOTE\n" +
			"Failed     09:24    3 min     sess-demo-041  provider_capacity: the model has no capacity\n" +
			"Completed  09:31    60 min    sess-demo-042  " +
			"Retry of the attempt at 09:24 (derived: follows_failed_attempt)\n"
		if got := caseAttemptsText(page); got != want {
			t.Fatalf("attempts = %q, want %q", got, want)
		}
	})
	t.Run("Should say how many events the filter hides", func(t *testing.T) {
		t.Parallel()
		page := &cases.EventsPage{Total: 2, TotalUnfiltered: 19, Events: []cases.Event{
			{Kind: "failed", At: caseClockAt(9, 27), Summary: "Implementer: provider_capacity"},
			{Kind: "retried", At: caseClockAt(9, 31), Summary: "Implementer"},
		}}
		want := "TIME   EVENT    WHAT\n" +
			"09:27  Failed   Implementer: provider_capacity\n" +
			"09:31  Retried  Implementer\n\n" +
			"2 of 19 events. 17 are hidden by --kind.\n"
		if got := caseEventsText(page); got != want {
			t.Fatalf("events = %q, want %q", got, want)
		}
	})
}
