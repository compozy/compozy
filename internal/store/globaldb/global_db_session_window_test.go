package globaldb

import (
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

// UT-160: the session catalog filters rows by creation time.
//
// The daily digest selects its sessions in the store instead of hydrating the
// whole catalog first, so the window has to reach the query.
func TestGlobalDBListSessionsFiltersByCreationWindow(t *testing.T) {
	t.Parallel()

	t.Run("Should return only the rows inside the window", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "window", t.TempDir())
		base := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		for _, entry := range []struct {
			id        string
			createdAt time.Time
		}{
			{id: "sess-window-before", createdAt: base.Add(-2 * time.Hour)},
			{id: "sess-window-inside", createdAt: base},
			{id: "sess-window-also-inside", createdAt: base.Add(time.Hour)},
			{id: "sess-window-after", createdAt: base.Add(3 * time.Hour)},
		} {
			if err := globalDB.RegisterSession(ctx, new(SessionInfo{
				ID: entry.id, WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID,
				AgentName: "general", Provider: "codex", RuntimeStatus: store.SessionRuntimeUnbound,
				State: "stopped", CreatedAt: entry.createdAt, UpdatedAt: entry.createdAt,
			})); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", entry.id, err)
			}
		}

		sessions, err := globalDB.ListSessions(ctx, SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			CreatedFrom: base,
			CreatedTo:   base.Add(2 * time.Hour),
		})
		if err != nil {
			t.Fatalf("ListSessions(window) error = %v", err)
		}
		if len(sessions) != 2 {
			t.Fatalf("window sessions = %d, want 2", len(sessions))
		}
		for _, info := range sessions {
			if info.CreatedAt.Before(base) || !info.CreatedAt.Before(base.Add(2*time.Hour)) {
				t.Fatalf("session %q created at %s is outside the window", info.ID, info.CreatedAt)
			}
		}
	})

	t.Run("Should leave a one-sided window unbounded on the other side", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "window-open", t.TempDir())
		base := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		for _, entry := range []struct {
			id        string
			createdAt time.Time
		}{
			{id: "sess-open-old", createdAt: base.Add(-48 * time.Hour)},
			{id: "sess-open-new", createdAt: base},
		} {
			if err := globalDB.RegisterSession(ctx, new(SessionInfo{
				ID: entry.id, WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID,
				AgentName: "general", Provider: "codex", RuntimeStatus: store.SessionRuntimeUnbound,
				State: "stopped", CreatedAt: entry.createdAt, UpdatedAt: entry.createdAt,
			})); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", entry.id, err)
			}
		}

		sessions, err := globalDB.ListSessions(ctx, SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			CreatedFrom: base,
		})
		if err != nil {
			t.Fatalf("ListSessions(open window) error = %v", err)
		}
		if len(sessions) != 1 || sessions[0].ID != "sess-open-new" {
			t.Fatalf("open window sessions = %#v, want only the newer session", sessions)
		}
	})

	t.Run("Should reject a window whose bounds are inverted", func(t *testing.T) {
		t.Parallel()

		query := SessionListQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			CreatedFrom: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
			CreatedTo:   time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		}
		if err := query.Validate(); err == nil {
			t.Fatal("Validate() error = nil, want an inverted window to be rejected")
		}
	})
}
