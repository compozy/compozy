package doctor

import (
	"context"
	"errors"
	"fmt"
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

	rows := []session.OrphanedSessionSummary{
		{ID: "sess-budget", Reason: "budget_unresolved", WorkspaceID: "ws-budget",
			ProfileID: "profile-budget", UpdatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)},
		{ID: "sess-main", Reason: "instance_main", WorkspaceID: "ws-main",
			ProfileID: "profile-main"},
		{ID: "sess-side-host", Reason: "side_chats", WorkspaceID: "ws-side",
			ProfileID: "profile-side"},
	}
	probe := &OrphanedSessionsProbe{Source: orphanedSessionStub{rows: rows}}
	items, err := probe.Run(t.Context(), &ProbeEnv{})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(items) != len(rows) {
		t.Fatalf("items = %d, want %d", len(items), len(rows))
	}
	byID := make(map[string]contract.DiagnosticItem, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	for _, row := range rows {
		item, ok := byID[OrphanedSessionsProbeID+":"+row.ID]
		if !ok {
			t.Fatalf("missing diagnostic for row %q: %+v", row.ID, items)
		}
		if item.Code != contract.CodeSessionDirectoryMissing || item.Severity != contract.SeverityWarn {
			t.Fatalf("item = %+v, want session_directory_missing warn", item)
		}
		title, message := orphanedSessionDiagnosticText(row.Reason)
		if item.Title != title || item.Message != message {
			t.Fatalf("item text = %q / %q, want %q / %q",
				item.Title, item.Message, title, message)
		}
		if item.Evidence["session_id"] != row.ID || item.Evidence["reason"] != row.Reason ||
			item.Evidence[orphanedEvidenceWorkspaceID] != row.WorkspaceID ||
			item.Evidence["profile_id"] != row.ProfileID {
			t.Fatalf("item evidence = %+v, want row identity %+v", item.Evidence, row)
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

func TestOrphanedSessionsProbeWrapsSourceError(t *testing.T) {
	t.Parallel()

	sourceErr := errors.New("catalog unavailable")
	probe := &OrphanedSessionsProbe{Source: orphanedSessionStub{err: sourceErr}}
	_, err := probe.Run(t.Context(), &ProbeEnv{})
	if !errors.Is(err, sourceErr) {
		t.Fatalf("Run() error = %v, want the source error preserved", err)
	}
	want := fmt.Sprintf("doctor: orphaned sessions probe %q: catalog unavailable", OrphanedSessionsProbeID)
	if err == nil || err.Error() != want {
		t.Fatalf("Run() error = %v, want %q", err, want)
	}
}
