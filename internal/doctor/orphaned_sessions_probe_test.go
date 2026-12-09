package doctor

import (
	"context"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
)

type orphanedSessionStub struct {
	rows []session.OrphanedSessionSummary
	err  error
}

func (s orphanedSessionStub) RetainedOrphanedSessions(
	context.Context,
) ([]session.OrphanedSessionSummary, error) {
	return s.rows, s.err
}

func TestOrphanedSessionsProbeReportsRetainedRows(t *testing.T) {
	t.Parallel()

	probe := &OrphanedSessionsProbe{Source: orphanedSessionStub{rows: []session.OrphanedSessionSummary{
		{ID: "sess-budget", Reason: "budget_unresolved",
			UpdatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)},
		{ID: "sess-main", Reason: "instance_main"},
	}}}
	items, err := probe.Run(t.Context(), &ProbeEnv{})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	for _, item := range items {
		if item.Code != contract.CodeSessionDirectoryMissing || item.Severity != contract.SeverityWarn {
			t.Fatalf("item = %+v, want session_directory_missing warn", item)
		}
	}
}

func TestOrphanedSessionsProbeReportsHealthyState(t *testing.T) {
	t.Parallel()

	probe := &OrphanedSessionsProbe{Source: orphanedSessionStub{}}
	items, err := probe.Run(t.Context(), &ProbeEnv{})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(items) != 1 || items[0].Severity != contract.SeverityOK {
		t.Fatalf("items = %+v, want one ok item", items)
	}
}
