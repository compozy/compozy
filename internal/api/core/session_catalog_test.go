package core_test

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/remoteproto"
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
	f.Engine.GET("/api/sessions/rows", f.Handlers.ListSessionRows)
	f.Engine.GET("/api/sessions/facets", f.Handlers.ListSessionFacets)
	f.Engine.GET("/api/sessions/:session_id", f.Handlers.GetSessionByID)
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

func TestSessionCatalogNestedInstanceThreads(t *testing.T) {
	t.Parallel()

	f := newInstanceCatalogFixture(t)
	// The outer main's id sorts before the inner main's, so only nearness can pick the inner one.
	outer, inner := f.adopt(t, "coder"), f.adopt(t, "reviewer")
	nest := func(id, parent, agent string, depth int) {
		t.Helper()
		if id != inner.MainSessionID {
			f.register(t, id, agent)
		}
		f.exec(t, "UPDATE sessions SET parent_session_id=?, root_session_id=?, spawn_depth=?, lineage_kind=? "+
			"WHERE id=?", parent, outer.MainSessionID, depth, string(store.LineageKindProvenance), id)
	}
	nest(inner.MainSessionID, outer.MainSessionID, "reviewer", 1)
	nest("sess-outer-child", outer.MainSessionID, "coder", 1)
	nest("sess-inner-child", inner.MainSessionID, "reviewer", 2)
	nest("sess-inner-grandchild", "sess-inner-child", "reviewer", 3)
	owners := map[string]string{
		outer.MainSessionID: outer.MainSessionID, "sess-outer-child": outer.MainSessionID,
		inner.MainSessionID: inner.MainSessionID, "sess-inner-child": inner.MainSessionID,
		"sess-inner-grandchild": inner.MainSessionID,
	}

	t.Run("Should name the nearest main on the detail read whatever the ids sort", func(t *testing.T) {
		for id, want := range owners {
			var detail contract.SessionResponse
			f.read(t, "/"+id, "", false, &detail)
			if got := detail.Session.InstanceThreadMainSessionID; got == nil || *got != want {
				t.Fatalf("%s instance_thread_main_session_id = %v, want %q", id, got, want)
			}
		}
	})

	t.Run("Should keep every nested session in the instance threads", func(t *testing.T) {
		var page contract.SessionCatalogResponse
		f.read(t, "", "&instance_threads=only", false, &page)
		got := make([]string, 0, len(page.Sessions))
		for i := range page.Sessions {
			got = append(got, page.Sessions[i].ID)
		}
		if want := slices.Sorted(maps.Keys(owners)); !slices.Equal(slices.Sorted(slices.Values(got)), want) {
			t.Fatalf("instance_threads=only page = %v, want %v", got, want)
		}
	})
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

func TestSessionCatalogInstanceThreads(t *testing.T) {
	t.Parallel()

	f := newInstanceCatalogFixture(t)
	main := f.adopt(t, "coder")
	f.register(t, "sess-ordinary", "peer")
	// Like real children, each row takes its parent's depth plus one under the main's
	// root, and a continuation or fork names the agent it derives from.
	nest := func(id, parent string, depth int, kind store.LineageKind) {
		t.Helper()
		f.register(t, id, "coder")
		origin := ""
		if kind.Derived() {
			origin = "coder"
		}
		f.exec(t, "UPDATE sessions SET parent_session_id=?, root_session_id=?, spawn_depth=?, lineage_kind=?, "+
			"origin_agent_name=? WHERE id=?", parent, main.MainSessionID, depth, string(kind), origin, id)
	}
	nest("sess-child", main.MainSessionID, 1, store.LineageKindProvenance)
	nest("sess-subagent", "sess-child", 2, store.LineageKindProvenance)
	nest("sess-child-continued", "sess-child", 2, store.LineageKindContinue)
	nest("sess-fork", main.MainSessionID, 1, store.LineageKindFork)
	nest("sess-fork-child", "sess-fork", 2, store.LineageKindProvenance)
	// A continuation whose source continuation was deleted keeps its place through
	// the retained receipt, but only a receipt in the member's workspace and profile,
	// and never one that continues the main itself.
	receipt := func(source, deleted, profile string) {
		t.Helper()
		f.exec(t, "INSERT INTO session_derivations(workspace_id,idempotency_key,profile_id,request_fingerprint,"+
			"source_session_id,child_session_id,kind,outcome_json,created_at,child_deleted_at) "+
			"VALUES(?,?,?,'hash',?,?,'continue','{}','2026-11-01T12:00:00Z','2026-11-02T12:00:00Z')",
			catalogWorkspace, "key-"+deleted, profile, source, deleted)
	}
	receipt("sess-child", "sess-gone", store.DefaultProfileID)
	nest("sess-after-gone", "sess-gone", 3, store.LineageKindContinue)
	receipt("sess-child", "sess-foreign-gone", "other-profile")
	nest("sess-after-foreign-gone", "sess-foreign-gone", 3, store.LineageKindContinue)
	receipt(main.MainSessionID, "sess-main-gone", store.DefaultProfileID)
	nest("sess-after-main-gone", "sess-main-gone", 2, store.LineageKindContinue)
	// A child the main started in another project stays an ordinary row of that project:
	// its drawer reads only its own project, so the thread never crosses a workspace.
	const otherWorkspace = "ws-catalog-other"
	if err := f.db.InsertWorkspace(t.Context(), workspacepkg.Workspace{
		ID: otherWorkspace, Name: "other", RootDir: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	nest("sess-foreign-child", main.MainSessionID, 1, store.LineageKindProvenance)
	nest("sess-foreign-grandchild", "sess-foreign-child", 2, store.LineageKindProvenance)
	f.exec(t, "UPDATE sessions SET workspace_id=? WHERE id IN (?, ?)",
		otherWorkspace, "sess-foreign-child", "sess-foreign-grandchild")

	// Membership is the invariant, so pages and expectations compare as sorted sets.
	thread := slices.Sorted(slices.Values([]string{
		main.MainSessionID, "sess-after-gone", "sess-child", "sess-child-continued", "sess-subagent",
	}))
	operator := slices.Sorted(slices.Values([]string{
		"sess-after-foreign-gone", "sess-after-main-gone", "sess-fork", "sess-fork-child", "sess-ordinary",
	}))
	everything := slices.Sorted(slices.Values(append(slices.Clone(thread), operator...)))
	ids := func(page *contract.SessionCatalogResponse) []string {
		out := make([]string, 0, len(page.Sessions))
		for i := range page.Sessions {
			out = append(out, page.Sessions[i].ID)
		}
		return slices.Sorted(slices.Values(out))
	}
	for _, tc := range []struct {
		name  string
		query string
		echo  contract.SessionCatalogInstanceThreads
		want  []string
	}{
		{"Should include every session by default", "", contract.SessionCatalogInstanceThreadsInclude, everything},
		{
			"Should leave out whole instance threads but keep forks of a main and their children",
			"&instance_threads=exclude", contract.SessionCatalogInstanceThreadsExclude, operator,
		},
		{
			"Should keep only instance threads with continuations of their members",
			"&instance_threads=only", contract.SessionCatalogInstanceThreadsOnly, thread,
		},
		{
			"Should keep the main under only even with exclude_instance_main",
			"&instance_threads=only&exclude_instance_main=true", contract.SessionCatalogInstanceThreadsOnly, thread,
		},
		{
			"Should let exclude win over exclude_instance_main",
			"&instance_threads=exclude&exclude_instance_main=true", contract.SessionCatalogInstanceThreadsExclude,
			operator,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var page contract.SessionCatalogResponse
			f.read(t, "", tc.query, false, &page)
			if got := ids(&page); !slices.Equal(got, tc.want) || page.Page.Total == nil ||
				*page.Page.Total != len(tc.want) || page.InstanceThreads != tc.echo {
				t.Fatalf("page = %v total %v echo %q, want %v echo %q",
					got, page.Page.Total, page.InstanceThreads, tc.want, tc.echo)
			}
			var facets contract.SessionCatalogFacetsResponse
			f.read(t, "/facets", tc.query, false, &facets)
			if facets.Facets.All != len(tc.want) || facets.InstanceThreads != tc.echo {
				t.Fatalf("facets = %+v, want all %d echo %q", facets, len(tc.want), tc.echo)
			}
		})
	}

	t.Run("Should name the owning main on the session detail read by the same membership", func(t *testing.T) {
		// The deleted continuation has no detail payload, so the server names the main for
		// sess-after-gone; forks, continuations of a main and foreign-scope receipts name none.
		for _, id := range everything {
			var detail contract.SessionResponse
			f.read(t, "/"+id, "", false, &detail)
			want := ""
			if slices.Contains(thread, id) {
				want = main.MainSessionID
			}
			if got := detail.Session.InstanceThreadMainSessionID; got == nil || *got != want {
				t.Fatalf("%s instance_thread_main_session_id = %v, want %q", id, got, want)
			}
		}
	})

	t.Run("Should keep a child the main started in another project out of its thread", func(t *testing.T) {
		read := func(mode store.SessionInstanceThreads) []string {
			t.Helper()
			page, err := f.db.PageSessions(t.Context(), store.SessionCatalogPageQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: otherWorkspace,
				Sort:        "recent",
				Limit:       50,
				Facets: &store.SessionListFacets{
					InstanceThreads: mode, InstanceThreadMainIDs: []string{main.MainSessionID},
				},
			})
			if err != nil {
				t.Fatalf("%s page: %v", mode, err)
			}
			out := make([]string, 0, len(page.Sessions))
			for i := range page.Sessions {
				out = append(out, page.Sessions[i].ID)
			}
			return slices.Sorted(slices.Values(out))
		}
		foreign := []string{"sess-foreign-child", "sess-foreign-grandchild"}
		if got := read(store.SessionInstanceThreadsOnly); len(got) != 0 {
			t.Fatalf("only = %v, want none", got)
		}
		if got := read(store.SessionInstanceThreadsExclude); !slices.Equal(got, foreign) {
			t.Fatalf("exclude = %v, want %v", got, foreign)
		}
		// A seed whose main session is gone answers with an empty scope instead of failing the read.
		members, err := f.db.InstanceThreadMembers(t.Context(), []string{main.MainSessionID, "sess-main-deleted"},
			append([]string{"sess-child", "sess-main-deleted"}, foreign...))
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(
			members,
			func(a, b store.SessionInstanceThreadMember) int { return strings.Compare(a.ID, b.ID) },
		)
		want := []store.SessionInstanceThreadMember{
			{ID: "sess-child", WorkspaceID: catalogWorkspace, ProfileID: store.DefaultProfileID},
			{ID: "sess-main-deleted"},
		}
		if !slices.Equal(members, want) {
			t.Fatalf("members = %+v, want %+v", members, want)
		}
		for _, id := range foreign {
			var detail contract.SessionResponse
			f.read(t, "/"+id, "", false, &detail)
			if got := detail.Session.InstanceThreadMainSessionID; got == nil || *got != "" {
				t.Fatalf("%s instance_thread_main_session_id = %v, want empty", id, got)
			}
		}
	})

	t.Run("Should reject a cursor replayed across instance thread modes", func(t *testing.T) {
		var first contract.SessionCatalogResponse
		f.read(t, "", "&instance_threads=exclude&limit=1", false, &first)
		if first.Page.NextCursor == "" {
			t.Fatalf("exclude page = %+v, want a next cursor", first.Page)
		}
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
			"/api/sessions?workspace_id="+catalogWorkspace+"&instance_threads=only&limit=1&cursor="+
				url.QueryEscape(first.Page.NextCursor), nil)
		response := httptest.NewRecorder()
		f.Engine.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("replayed cursor = %d %s, want 400", response.Code, response.Body.String())
		}
		var payload contract.ErrorPayload
		decodeJSON(t, response.Body.Bytes(), &payload)
		if !strings.Contains(payload.Error, session.ErrListCursorInvalid.Error()) {
			t.Fatalf("replayed cursor error = %q, want %q", payload.Error, session.ErrListCursorInvalid)
		}
	})
}

func TestSessionCatalogRows(t *testing.T) {
	t.Parallel()
	t.Run("Should return only requested rows in order with the same list projections and access", func(t *testing.T) {
		t.Parallel()
		f := newInstanceCatalogFixture(t)
		main := f.adopt(t, "coder")
		f.adopt(t, "peer")
		f.register(t, "child", "coder")
		f.exec(
			t,
			`UPDATE sessions SET parent_session_id=?, root_session_id=?, spawn_depth=1, lineage_kind=? WHERE id='child'`,
			main.MainSessionID,
			main.MainSessionID,
			string(store.LineageKindProvenance),
		)
		const foreign = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		stamp := store.FormatTimestamp(now)
		f.exec(t, `INSERT INTO profiles(id,name,color,icon,state,created_at)
			VALUES (?, 'foreign', '#8E8EB5', 'circle', 'active', ?)`, foreign, stamp)
		if err := f.db.RegisterSession(t.Context(), &store.SessionInfo{
			ProfileID: foreign, ID: "foreign", WorkspaceID: catalogWorkspace,
			AgentName: "coder", Provider: "claude", RuntimeStatus: store.SessionRuntimeUnbound,
			State: "active", CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		f.exec(t, `INSERT INTO session_folders(id,profile_id,workspace_id,name,position,created_at,updated_at)
			VALUES ('work',?1,?2,'Work',0,?3,?3)`, store.DefaultProfileID, catalogWorkspace, stamp)
		f.exec(t, `INSERT INTO session_placements(session_id,profile_id,workspace_id,folder_id,position,updated_at)
			VALUES (?,?,?,'work',7,?)`, main.MainSessionID, store.DefaultProfileID, catalogWorkspace, stamp)
		f.Handlers.SessionHealth = sessionHealthPageReaderStub{
			pageFn: func(_ context.Context, infos []*session.Info) (map[string]heartbeat.SessionHealth, error) {
				result := make(map[string]heartbeat.SessionHealth)
				for _, info := range infos {
					result[info.ID] = heartbeat.SessionHealth{
						SessionID: info.ID, WorkspaceID: catalogWorkspace, AgentName: info.AgentName,
						State: heartbeat.SessionHealthStateIdle, Health: heartbeat.SessionHealthHealthy, UpdatedAt: now,
					}
				}
				return result, nil
			},
		}
		for _, peer := range []bool{false, true} {
			for _, flags := range []string{"", "&include_health=true&include_capabilities=false"} {
				var list contract.SessionCatalogResponse
				f.read(t, "", flags, peer, &list)
				byID := map[string]*contract.SessionPayload{}
				for i := range list.Sessions {
					byID[list.Sessions[i].ID] = &list.Sessions[i]
				}
				var rows contract.SessionRowsResponse
				f.read(t, "/rows", flags+"&session_id=child&session_id=foreign&session_id="+main.MainSessionID+
					"&session_id=child&session_id=unknown&session_id=foreign", peer, &rows)
				if !slices.Equal(rows.Missing, []string{"foreign", "unknown"}) || len(rows.Sessions) != 2 {
					t.Fatalf("rows = %+v", rows)
				}
				for i, id := range []string{"child", main.MainSessionID} {
					row := &rows.Sessions[i]
					if !reflect.DeepEqual(row, byID[id]) || (row.Health != nil) != (flags != "") {
						t.Fatalf("row %s = %+v, list = %+v", id, row, byID[id])
					}
				}
				owner := &rows.Sessions[1]
				if (owner.InstanceSummary != nil) == peer || owner.FolderID != "work" || owner.Children == nil ||
					owner.Children.Total != 1 || owner.BoardColumn == "" {
					t.Fatalf("main projection for peer=%t: %+v", peer, owner)
				}
			}
		}
	})
	t.Run("Should omit all list label fields from a batch of 100 repeated IDs", func(t *testing.T) {
		t.Parallel()
		f := newInstanceCatalogFixture(t)
		f.register(t, "root", "coder")
		var rows struct {
			Sessions []map[string]any `json:"sessions"`
			Missing  []string         `json:"missing"`
		}
		f.read(t, "/rows", "&include_labels=true"+strings.Repeat("&session_id=root", 100), false, &rows)
		if len(rows.Sessions) != 1 || rows.Sessions[0]["id"] != "root" || rows.Missing == nil ||
			len(rows.Missing) != 0 {
			t.Fatalf("repeated rows = %+v", rows)
		}
		for _, field := range []string{"label_root_id", "label_revision", "session_labels", "label_sort_key", "label_last_activity_at"} {
			if _, ok := rows.Sessions[0][field]; ok {
				t.Fatalf("row includes %s", field)
			}
		}
	})
	t.Run("Should omit capabilities for phones and for readers that decline them", func(t *testing.T) {
		t.Parallel()
		f := newHandlerFixture(t, &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if !slices.Equal(query.Rows.IDs(), []string{"one"}) || !query.SkipTotal || query.Limit != 1 {
					t.Fatalf("unexpected lookup: %+v", query)
				}
				return session.ListPage{Sessions: []*session.Info{
					{
						ID:                 "one",
						ProfileID:          store.DefaultProfileID,
						WorkspaceID:        catalogWorkspace,
						State:              session.StateActive,
						AdvertisedCommands: []store.SessionAdvertisedCommand{{Name: "compact", Description: "Compact"}},
					},
				}}, nil
			},
		}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		f.Engine.GET("/api/sessions/rows", f.Handlers.ListSessionRows)
		for _, tc := range []struct {
			ctx   context.Context
			query string
			want  int
		}{
			{t.Context(), "", 1},
			{t.Context(), "&include_capabilities=false", 0},
			{testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions), "&include_capabilities=true", 0},
		} {
			r := httptest.NewRequestWithContext(tc.ctx, http.MethodGet,
				"/api/sessions/rows?all_workspaces=true&session_id=+one+&session_id=one"+tc.query, nil)
			resp := httptest.NewRecorder()
			f.Engine.ServeHTTP(resp, r)
			var rows contract.SessionRowsResponse
			decodeJSON(t, resp.Body.Bytes(), &rows)
			if resp.Code != http.StatusOK || len(rows.Sessions) != 1 ||
				len(rows.Sessions[0].AvailableCommands) != tc.want {
				t.Fatalf("capabilities = %d %s, want %d commands", resp.Code, resp.Body, tc.want)
			}
		}
	})
}
