package daemon

import (
	"context"
	"testing"

	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// orphanRowCatalog serves one residual catalog row whose session directory is gone.
type orphanRowCatalog struct {
	store.SessionCatalog
	row store.SessionInfo
}

func (c *orphanRowCatalog) ListSessions(
	_ context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	if query.WorkspaceID != "" && query.WorkspaceID != c.row.WorkspaceID {
		return nil, nil
	}
	return []store.SessionInfo{c.row}, nil
}

func (c *orphanRowCatalog) SessionInstanceID(context.Context, string) (string, error) {
	return "", store.ErrSessionNotFound
}

func TestMonitorTargetReadsForeignOrphanedRowAsUnknown(t *testing.T) {
	// Invariant: a foreign orphaned row never settles a wait the caller cannot read.
	// The production read resolves the catalog row, so the scope guard runs before the
	// orphaned guard and the row stays unknown.
	// Owner: monitor target read; canonical suite: daemon monitor targets.
	t.Parallel()

	catalog := &orphanRowCatalog{
		row: store.SessionInfo{
			ID: "sess-orphan", WorkspaceID: "ws-foreign", ProfileID: store.DefaultProfileID,
			State: string(session.StateOrphaned),
		},
	}
	manager, err := session.NewManager(
		session.WithHomePaths(testHomePaths(t)),
		session.WithSessionCatalog(catalog),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})

	targets := monitorSessionTargets{sessions: func() any { return manager }}
	got := targets.ReadTargets(t.Context(), monitor.Spec{
		WorkspaceID: "ws-mine",
		ProfileID:   store.DefaultProfileID,
		Targets:     []string{"sess-orphan"},
	})
	want := []monitor.TargetStatus{{SessionID: "sess-orphan", State: monitor.TargetStateUnknown}}
	if len(got) != len(want) || got[0].State != want[0].State {
		t.Fatalf("ReadTargets() = %+v, want %+v", got, want)
	}
}
