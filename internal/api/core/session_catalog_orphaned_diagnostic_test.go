package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// TestSessionCatalogReportsTheOrphanedRowDiagnostic proves the list carries the same
// diagnostic the detail reports. A row that reads as `orphaned` in the list but
// carries no diagnostic tells the operator two different stories about one session.
// Owner: AC-2; canonical suite: orphaned session detail.
func TestSessionCatalogReportsTheOrphanedRowDiagnostic(t *testing.T) {
	t.Parallel()

	orphaned := &session.Info{
		ID: "sess-orphan-list", AgentName: "coder", ProfileID: store.DefaultProfileID,
		WorkspaceID: "ws-orphan-list", Type: session.SessionTypeUser, State: session.StateOrphaned,
		CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}
	fixture := newHandlerFixture(t, &testutil.StubSessionManager{
		ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
			return session.ListPage{Sessions: []*session.Info{orphaned}, Total: 1}, nil
		},
		ListAllFn: func(context.Context) ([]*session.Info, error) {
			return []*session.Info{orphaned}, nil
		},
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id == orphaned.ID {
				return orphaned, nil
			}
			return nil, session.ErrSessionNotFound
		},
		WorkingDirFn: func(context.Context, string) (string, error) {
			return "", session.ErrSessionNotFound
		},
		SessionFolderFn: func(context.Context, string) (string, error) { return "", nil },
	}, testutil.StubObserver{}, testutil.StubWorkspaceService{ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
		return workspacepkg.ResolvedWorkspace{WorkspaceID: orphaned.WorkspaceID, ID: orphaned.WorkspaceID}, nil
	}})

	response := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("catalog status = %d, body = %s, want 200", response.Code, response.Body.String())
	}
	var catalog contract.SessionCatalogResponse
	if err := json.Unmarshal(response.Body.Bytes(), &catalog); err != nil {
		t.Fatalf("json.Unmarshal(catalog) error = %v", err)
	}
	if len(catalog.Sessions) != 1 {
		t.Fatalf("catalog sessions = %+v, want exactly the orphaned row", catalog.Sessions)
	}
	row := catalog.Sessions[0]
	if row.State != session.StateOrphaned {
		t.Fatalf("row.State = %q, want %q", row.State, session.StateOrphaned)
	}
	found := false
	for _, item := range row.Diagnostics {
		found = found || item.Code == contract.CodeSessionDirectoryMissing
	}
	if !found {
		t.Fatalf("row.Diagnostics = %+v, want %q", row.Diagnostics, contract.CodeSessionDirectoryMissing)
	}
}
