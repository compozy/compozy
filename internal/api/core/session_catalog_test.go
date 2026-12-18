package core_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const catalogWorkspace = "ws-catalog"

type instanceCatalogFixture struct {
	handlerFixture
	db      *globaldb.GlobalDB
	batches [][]string
}

func newInstanceCatalogFixture(t *testing.T) *instanceCatalogFixture {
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
	ws := workspacepkg.Workspace{ID: catalogWorkspace, Name: "project", RootDir: t.TempDir()}
	if err := db.InsertWorkspace(ctx, ws); err != nil {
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
	f := &instanceCatalogFixture{db: db}
	f.handlerFixture = newHandlerFixture(t, &testutil.StubSessionManager{
		ListPageFn: manager.ListPage, CatalogFacetsFn: manager.CatalogFacets,
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{ID: id, AgentName: "peer", WorkspaceID: ws.ID, ProfileID: store.DefaultProfileID,
				State: session.StateActive, EffectiveWorkspaceAccess: workspaceaccess.Unrestricted}, nil
		},
	}, testutil.StubObserver{}, testutil.StubWorkspaceService{
		GetFn:  func(context.Context, string) (workspacepkg.Workspace, error) { return ws, nil },
		ListFn: func(context.Context) ([]workspacepkg.Workspace, error) { return []workspacepkg.Workspace{ws}, nil },
	})
	f.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
		AuthorizeFn: func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error) {
			return workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourceAgentGrant}, nil
		},
	}
	f.Handlers.AgentInstances = &core.AgentInstanceAPI{
		Store: db.Instances(), Authority: agentinstance.Authority{Callers: db.Instances()},
		ReadCatalog: func(ctx context.Context, ids []string, details bool) ([]store.SessionInstanceProjection, error) {
			if details {
				f.batches = append(f.batches, slices.Clone(ids))
			}
			return db.Instances().InstanceCatalog(ctx, ids, details)
		},
	}
	f.Engine.GET("/api/sessions", f.Handlers.ListSessions)
	f.Engine.GET("/api/sessions/facets", f.Handlers.ListSessionFacets)
	return f
}

func (f *instanceCatalogFixture) register(t *testing.T, id, agent string) {
	t.Helper()
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	if err := f.db.RegisterSession(t.Context(), &store.SessionInfo{
		ID: id, AgentName: agent, ProfileID: store.DefaultProfileID, WorkspaceID: catalogWorkspace, Provider: "claude",
		State: "active", RuntimeStatus: store.SessionRuntimeUnbound, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *instanceCatalogFixture) adopt(t *testing.T, agent string) agentinstance.Instance {
	t.Helper()
	f.register(t, "sess-"+agent, agent)
	row, err := f.db.Instances().Adopt(t.Context(), agentinstance.Instance{
		ProfileID:         store.DefaultProfileID,
		WorkspaceID:       catalogWorkspace,
		AgentName:         agent,
		PermissionCeiling: "{}",
		CreatedByKind:     "human",
	}, "sess-"+agent, 10)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func (f *instanceCatalogFixture) exec(t *testing.T, statement string, args ...any) {
	t.Helper()
	if _, err := f.db.DB().ExecContext(t.Context(), statement, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *instanceCatalogFixture) read(t *testing.T, path, query string, peer bool, result any) {
	t.Helper()
	request := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/sessions"+path+"?workspace_id="+catalogWorkspace+query,
		nil,
	)
	if peer {
		request.Header.Set(agentidentity.HeaderSessionID, "sess-peer")
		request.Header.Set(agentidentity.HeaderAgent, "peer")
	}
	response := httptest.NewRecorder()
	f.Engine.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", request.URL, response.Code, response.Body.String())
	}
	decodeJSON(t, response.Body.Bytes(), result)
}

func TestSessionCatalogInstanceAuthority(t *testing.T) {
	t.Run("Should hydrate only the authorized archived main after rotation", func(t *testing.T) {
		t.Parallel()
		f := newInstanceCatalogFixture(t)
		main := f.adopt(t, "coder")
		f.adopt(t, "peer")
		const successor = "sess-coder-successor"
		f.register(t, successor, "coder")
		if err := f.db.Instances().PublishRotation(t.Context(), agentinstance.RotationPublication{
			InstanceID: main.ID, PredecessorID: main.MainSessionID, SuccessorID: successor,
		}); err != nil {
			t.Fatal(err)
		}
		f.exec(t, "UPDATE sessions SET state='stopped' WHERE instance_id=?", main.ID)
		if _, err := f.db.SetSessionArchived(t.Context(), catalogWorkspace, main.MainSessionID, true); err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.Instances().Archive(t.Context(), main.ID); err != nil {
			t.Fatal(err)
		}
		for _, peer := range []bool{false, true} {
			var page contract.SessionCatalogResponse
			f.read(t, "", "&archive=only", peer, &page)
			if len(page.Sessions) != 2 {
				t.Fatalf("archive: %+v", page.Sessions)
			}
			for i := range page.Sessions {
				row := &page.Sessions[i]
				if !peer && row.ID == successor {
					if row.InstanceSummary == nil || row.InstanceSummary.InstanceID != main.ID ||
						row.InstanceSummary.State != "archived" {
						t.Fatalf("archived main: %+v", row)
					}
				} else if row.InstanceSummary != nil {
					t.Fatalf("unexpected summary for %s: %+v", row.ID, row.InstanceSummary)
				}
			}
		}
		if len(f.batches) != 1 || !slices.Equal(f.batches[0], []string{main.ID}) {
			t.Fatalf("archive batches: %v", f.batches)
		}
	})
	t.Run("Should limit attention and hydration to the caller before counting and paging", func(t *testing.T) {
		t.Parallel()
		f := newInstanceCatalogFixture(t)
		main := f.adopt(t, "coder")
		peer := f.adopt(t, "peer")
		f.exec(t, `INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,created_at,picks_tracked)
			VALUES ('report',?,'occ:check','proposal','{"proposals":[{},{}]}',?,1)`, main.ID, store.FormatTimestamp(main.CreatedAt))
		var page contract.SessionCatalogResponse
		f.read(t, "", "&sort=attention", false, &page)
		if len(page.Sessions) != 2 || page.Page.Total == nil || *page.Page.Total != 2 ||
			page.Page.NeedsYou == nil || *page.Page.NeedsYou != 1 {
			t.Fatalf("operator totals: %+v", page.Page)
		}
		first, second := &page.Sessions[0], &page.Sessions[1]
		if first.ID != main.MainSessionID || first.InstanceSummary == nil ||
			first.InstanceSummary.PendingProposalsCount != 2 || second.InstanceSummary == nil ||
			second.InstanceSummary.InstanceID != peer.ID || second.BoardColumn != session.BoardWaiting {
			t.Fatalf("operator rows: %+v", page.Sessions)
		}
		if len(f.batches) != 1 || len(f.batches[0]) != 2 {
			t.Fatalf("expected one summary batch for both mains: %v", f.batches)
		}
		var one contract.SessionCatalogResponse
		f.read(t, "", "&board_column=needs_you&limit=1&exclude_instance_main=false", false, &one)
		if len(one.Sessions) != 1 || one.Sessions[0].ID != main.MainSessionID ||
			one.Sessions[0].Badge != session.BadgeNeedsAttention || len(f.batches) != 2 ||
			!slices.Equal(f.batches[1], []string{main.ID}) {
			t.Fatalf("board: %+v, batches %v", one, f.batches)
		}
		var granted contract.SessionCatalogResponse
		f.read(t, "", "&sort=attention", true, &granted)
		if len(granted.Sessions) != 2 || granted.Page.NeedsYou == nil || *granted.Page.NeedsYou != 0 ||
			len(f.batches) != 3 || !slices.Equal(f.batches[2], []string{peer.ID}) {
			t.Fatalf("agent: %+v, batches %v", granted, f.batches)
		}
		for i := range granted.Sessions {
			row := &granted.Sessions[i]
			if (row.InstanceSummary != nil) != (row.ID == peer.MainSessionID) ||
				row.BoardColumn == session.BoardNeedsYou ||
				row.Badge == session.BadgeNeedsAttention {
				t.Fatalf("agent row: %+v", row)
			}
		}
		for _, tc := range []struct {
			query      string
			peer       bool
			all, needs int
		}{
			{"", false, 2, 1}, {"", true, 2, 0}, {"&exclude_instance_main=true", false, 0, 0},
		} {
			var facets contract.SessionCatalogFacetsResponse
			f.read(t, "/facets", tc.query, tc.peer, &facets)
			if facets.Facets.All != tc.all || facets.Facets.NeedsYou != tc.needs ||
				facets.Facets.Board.NeedsYou != tc.needs ||
				(tc.peer && facets.Facets.InstancesNeedingAttention != 0) {
				t.Fatalf("facets %+v: %+v", tc, facets)
			}
		}
		for _, peer := range []bool{true, false} {
			query := "&exclude_instance_main=true"
			if peer {
				query = "&board_column=needs_you"
			}
			var empty contract.SessionCatalogResponse
			f.read(t, "", query, peer, &empty)
			if len(empty.Sessions) != 0 || empty.Page.Total == nil || *empty.Page.Total != 0 || len(f.batches) != 3 {
				t.Fatalf("empty page: %+v, batches %v", empty, f.batches)
			}
		}
	})
}
