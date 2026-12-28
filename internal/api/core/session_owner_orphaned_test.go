package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// TestGetSessionOwnerResolvesAnOrphanedCatalogRow proves the owner route answers a
// catalog row whose session directory is gone. The web deep link proves the session
// through this projection before it opens the detail, so a 404 here makes the route
// redirect to the agent page and the orphaned session never opens.
// Owner: AC-2; canonical suite: orphaned session detail.
func TestGetSessionOwnerResolvesAnOrphanedCatalogRow(t *testing.T) {
	t.Parallel()

	const (
		orphanedID  = "sess-orphan-owner"
		workspaceID = "ws-orphan-owner"
	)

	fixture := newOrphanedOwnerFixture(t, workspaceID, orphanedID)
	response := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/"+orphanedID+"/owner", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("owner status = %d, body = %s, want 200", response.Code, response.Body.String())
	}
	var owner contract.SessionOwner
	if err := json.Unmarshal(response.Body.Bytes(), &owner); err != nil {
		t.Fatalf("json.Unmarshal(owner) error = %v", err)
	}
	if owner.SessionID != orphanedID {
		t.Fatalf("owner.SessionID = %q, want %q", owner.SessionID, orphanedID)
	}
	if owner.WorkspaceID != workspaceID {
		t.Fatalf("owner.WorkspaceID = %q, want %q", owner.WorkspaceID, workspaceID)
	}
	if owner.WorkspaceName == "" {
		t.Fatal("owner.WorkspaceName is empty, want the resolved workspace name")
	}
}

// TestGetSessionOwnerKeepsAnotherProfileInvisible proves the catalog fallback does
// not widen visibility: the row answers with its own profile, and the route still
// compares that profile against the request's scope. A request that selects
// another profile stays a 404, exactly as it is for a row whose directory exists.
func TestGetSessionOwnerKeepsAnotherProfileInvisible(t *testing.T) {
	t.Parallel()

	const (
		foreignID    = "sess-orphan-foreign"
		workspaceID  = "ws-orphan-foreign"
		foreignScope = "01K34MARKETINGPROFILE00000"
	)

	fixture := newOrphanedOwnerFixture(t, workspaceID, foreignID, foreignScope)
	response := performRequest(
		t,
		fixture.Engine,
		http.MethodGet,
		"/sessions/"+foreignID+"/owner?profile=default",
		nil,
	)
	assertAPIErrorResponse(t, response, http.StatusNotFound, "session not found")
}

// newOrphanedOwnerFixture registers a catalog row whose session directory is
// gone and wires the real manager and catalog behind the owner route.
func newOrphanedOwnerFixture(
	t *testing.T,
	workspaceID, sessionID string,
	profileID ...string,
) handlerFixture {
	t.Helper()
	ctx := t.Context()
	home := testutil.NewTestHomePaths(t)
	db, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
		ID: workspaceID, Name: "project", RootDir: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	ownerProfile := store.DefaultProfileID
	if len(profileID) > 0 {
		ownerProfile = profileID[0]
		if ownerProfile != store.DefaultProfileID {
			insertOrphanedOwnerProfile(t, db, ownerProfile)
		}
	}
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	if err := db.RegisterSession(ctx, &store.SessionInfo{
		ID: sessionID, ProfileID: ownerProfile, WorkspaceID: workspaceID, AgentName: "coder",
		Provider: "claude", SessionType: "user", State: string(session.StateOrphaned),
		RuntimeStatus: store.SessionRuntimeUnbound, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	manager, err := session.NewManager(session.WithHomePaths(home), session.WithSessionCatalog(db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	// The session directory is gone: only the catalog row survives.
	if err := os.RemoveAll(filepath.Join(home.SessionsDir, sessionID)); err != nil {
		t.Fatal(err)
	}
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{},
		testutil.StubWorkspaceService{
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspacepkg.Workspace{ID: workspaceID, Name: "project"}, nil
			},
		},
	)
	// The real manager owns the route: its SessionOwner is the projection the web
	// deep link proves a session through.
	fixture.Handlers.Sessions = manager
	fixture.Handlers.Profiles = sessionProfileServiceStub{}
	return fixture
}

// insertOrphanedOwnerProfile registers the active profile a foreign-profile row
// belongs to. The catalog refuses a session whose profile is missing or archived.
func insertOrphanedOwnerProfile(t *testing.T, db *globaldb.GlobalDB, profileID string) {
	t.Helper()
	if _, err := db.DB().ExecContext(t.Context(), `
		INSERT INTO profiles (id, name, color, icon, state, created_at)
		VALUES (?, 'orphan-foreign', '#E8572A', 'briefcase', 'active', ?)`, profileID,
		store.FormatTimestamp(time.Now().UTC())); err != nil {
		t.Fatalf("insert profile %q error = %v", profileID, err)
	}
}
