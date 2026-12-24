package daemon

import (
	"testing"

	"github.com/compozy/compozy/internal/cases"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func nativeCaseViewFixtures(t *testing.T) []nativeResultViewFixture {
	t.Helper()
	signal := cases.Signal{
		Untrusted: true, Key: "SHOP-482", Title: "Checkout fails", Summary: "Stack trace",
		URL: "https://errors.example.com/issues/SHOP-482", FirstSeenAt: "2026-03-02T09:02:00Z",
	}
	attempt := cases.Attempt{
		ID: "att-view", StepID: "implementer", Status: "failed", StartedAt: "2026-03-02T09:24:00Z",
		Session: &cases.SessionRef{Accessible: true, SessionID: "sess-view", AgentName: "Implementer"},
		Asked:   "Fix the alert", Returned: "No capacity",
		Error:    &cases.AttemptError{Code: "provider_capacity", Detail: "The model has no capacity"},
		Relation: &cases.Relation{Kind: "retry", To: "att-prior", Evidence: "derived", Rule: "follows_failed_attempt"},
	}
	outcome := &cases.Outcome{Kind: "pull_request", StatedBy: "forge", Evidence: "derived", Strength: 2}
	summary := cases.Summary{
		ID: "case-view", CaseKey: "SHOP-482", Title: "Checkout fails", State: "delivered",
		MainPath: []string{"origin", "implementer"}, Outcome: outcome,
		Origin:        cases.CaseOrigin{Kind: "heartbeat_source", Accessible: true, Signals: []cases.Signal{signal}},
		Counts:        cases.Counts{Sessions: 1, Attempts: 1, Failures: 1, Gaps: 1},
		MatchedSignal: &cases.MatchedSignal{Key: signal.Key, Title: signal.Title},
	}
	page := cases.Page{Cases: []cases.Summary{summary}, Stage: "all", Total: 1}
	detail := cases.Case{
		Summary: summary,
		Steps: []cases.Step{{
			ID: "implementer", Kind: "agent", Label: "Implementer", OnMainPath: true,
			Attempts: []cases.Attempt{attempt}, AttemptsTotal: 1, StatusTotals: map[string]int{"failed": 1},
		}},
		Gaps: []cases.Gap{{ID: "gap", Kind: "session_deleted", Detail: "deleted"}},
	}
	attempts := cases.AttemptsPage{Attempts: []cases.Attempt{attempt}, Total: 1}
	events := cases.EventsPage{
		Events: []cases.Event{{ID: "event", Kind: "failed", Summary: "No capacity", Evidence: "recorded"}},
		Total:  1, TotalUnfiltered: 1,
	}
	return []nativeResultViewFixture{
		{
			ToolID: toolspkg.ToolIDCaseList, Name: "rows",
			Result: func(v toolspkg.ResultView) (toolspkg.ToolResult, error) { return caseListViews.result(v, page) },
			MustKeep: []string{
				"cases.0.id", "cases.0.state", "cases.0.counts.failures", "total", "no_work_total", "next_cursor",
			},
		},
		{
			ToolID: toolspkg.ToolIDCaseGet, Name: "detail",
			Result: func(v toolspkg.ResultView) (toolspkg.ToolResult, error) {
				return caseDetailViews.result(v, detail)
			},
			MustKeep: []string{
				"state", "main_path", "counts.gaps", "outcome.evidence", "gaps.0.kind",
				"origin.signals.0.untrusted", "steps.0.attempts.0.session.session_id",
				"steps.0.attempts.0.relation.evidence",
			},
		},
		{
			ToolID: toolspkg.ToolIDCaseGet, Name: "attempts of a step",
			Result: func(v toolspkg.ResultView) (toolspkg.ToolResult, error) {
				return caseAttemptsViews.result(v, attempts)
			},
			MustKeep: []string{"attempts.0.id", "attempts.0.error.code", "total", "next_cursor"},
		},
		{
			ToolID: toolspkg.ToolIDCaseEvents, Name: "events",
			Result: func(v toolspkg.ResultView) (toolspkg.ToolResult, error) {
				return caseEventsViews.result(v, events)
			},
			MustKeep: []string{"events.0.kind", "events.0.evidence", "total", "total_unfiltered", "next_cursor"},
		},
	}
}
