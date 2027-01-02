package testutil_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	"github.com/compozy/compozy/internal/listcursor"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

// IT-018, UT-034: transport routing preserves scoped DTOs and cancellation semantics.
func TestSubagentHTTPUDSParity(t *testing.T) {
	t.Parallel()
	const processUnavailable = `{"error":"Session processes are unavailable.","code":"session_processes_unavailable"}`
	const invalidWithChildren = `query parameter \"with_children\" must be a boolean`
	for _, tc := range []struct {
		name, method, path, body, contains string
		status                             int
	}{
		{"list", "GET", "/api/workspaces/ws-public/sessions/parent/subagents", "", `"next_cursor":null`, 200},
		{"file return", "GET", "/api/workspaces/ws-public/subagents/sub-1", "", `"file_return":{"state":"returned"`, 200},
		{"file return in list", "GET", "/api/workspaces/ws-public/sessions/parent/subagents", "", `"file_return":{"state":"pending"`, 200},
		{"show", "GET", "/api/workspaces/ws-public/subagents/sub-1", "", `"result_preview":"answer"`, 200},
		{"cancel", "POST", "/api/workspaces/ws-public/subagents/sub-1/cancel", `{"reason":"done"}`, `"status":"cancel_requested"`, 202},
		{"return", "POST", "/api/workspaces/ws-public/subagents/sub-1/return", "", `"subagent_id":"sub-1"`, 202},
		{"expired return", "POST", "/api/workspaces/ws-public/subagents/expired/return", "", `"code":"return_expired"`, 409},
		{"foreign return", "POST", "/api/workspaces/ws-public/subagents/foreign/return",
			"", `"code":"subagent_not_found"`, 404},
		{"cancel without body", "POST", "/api/workspaces/ws-public/subagents/sub-1/cancel", "", `"status":"cancel_requested"`, 202},
		{"created timestamp", "GET", "/api/workspaces/ws-public/subagents/sub-1", "", `"created_at":"2026-10-09T00:00:00Z"`, 200},
		{"cancel terminal", "POST", "/api/workspaces/ws-public/subagents/completed/cancel", `{"reason":"done"}`, `"status":"completed"`, 202},
		{"valid filters", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?origin=delegated&status=completed,running&limit=20&cursor=opaque", "", `"next_cursor":"next"`, 200},
		{"empty limit", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?limit=", "", `"code":"invalid_request"`, 400},
		{"urgency order", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?order=urgency&cursor=urgent", "", `"next_cursor":"next"`, 200},
		{"unknown order", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?order=oldest", "", `"code":"invalid_request"`, 400},
		{"cancel native", "POST", "/api/workspaces/ws-public/subagents/native/cancel", `{}`, `"code":"subagent_not_cancelable"`, 409},
		{"delete", "DELETE", "/api/workspaces/ws-public/subagents/sub-1", "", "", 204},
		{"delete tree and keep processes", "DELETE", "/api/workspaces/ws-public/subagents/tree?with_children=true&processes=keep", "", "", 204},
		{"delete tree and terminate processes", "DELETE", "/api/workspaces/ws-public/subagents/tree?with_children=true&processes=terminate", "", "", 204},
		{"delete invalid tree value", "DELETE", "/api/workspaces/ws-public/subagents/sub-1?with_children=invalid", "", invalidWithChildren, 400},
		{"delete invalid process policy", "DELETE", "/api/workspaces/ws-public/subagents/sub-1?processes=invalid", "", "processes must be keep or terminate", 400},
		{"delete terminate with no process service", "DELETE", "/api/workspaces/ws-public/subagents/sub-1?processes=terminate", "", processUnavailable, 503},
		{"session delete terminate with no process service", "DELETE", "/api/workspaces/ws-public/sessions/idle-child?processes=terminate", "", processUnavailable, 503},
		{"delete native", "DELETE", "/api/workspaces/ws-public/subagents/native", "", `"code":"subagent_not_deletable"`, 409},
		{"delete unknown row", "DELETE", "/api/workspaces/ws-public/subagents/missing", "", `"code":"subagent_not_found"`, 404},
		{"delete foreign row", "DELETE", "/api/workspaces/ws-public/subagents/foreign", "", `"code":"subagent_not_found"`, 404},
		{"delete profile row", "DELETE", "/api/workspaces/ws-public/subagents/private?profile=design", "", "", 204},
		{"delete wrong profile", "DELETE", "/api/workspaces/ws-public/subagents/private?profile=default", "", `"code":"subagent_not_found"`, 404},
		{"delete aggregate profile", "DELETE", "/api/workspaces/ws-public/subagents/private?all_profiles=true", "", `"code":"subagent_not_found"`, 404},
		{"unknown parent", "GET", "/api/workspaces/ws-public/sessions/missing/subagents", "", `"code":"session_not_found"`, 404},
		{"inaccessible parent", "GET", "/api/workspaces/ws-public/sessions/foreign/subagents", "", `"code":"session_not_found"`, 404},
		{"unknown row", "GET", "/api/workspaces/ws-public/subagents/missing", "", `"code":"subagent_not_found"`, 404},
		{"foreign row", "GET", "/api/workspaces/ws-public/subagents/foreign", "", `"code":"subagent_not_found"`, 404},
		{"foreign cancel", "POST", "/api/workspaces/ws-public/subagents/foreign/cancel", `{}`, `"code":"subagent_not_found"`, 404},
		{"profile isolation", "GET", "/api/workspaces/ws-public/subagents/private", "", `"code":"subagent_not_found"`, 404},
		{"profile roster", "GET", "/api/workspaces/ws-public/sessions/private/subagents?profile=design", "", `"parent_session_id":"private"`, 200},
		{"aggregate profile roster", "GET", "/api/workspaces/ws-public/sessions/private/subagents?all_profiles=true", "", `"parent_session_id":"private"`, 200},
		{"wrong profile roster", "GET", "/api/workspaces/ws-public/sessions/private/subagents?profile=default", "", `"code":"session_not_found"`, 404},
		{"profile cancel", "POST", "/api/workspaces/ws-public/subagents/private/cancel?profile=design", `{}`, `"status":"cancel_requested"`, 202},
		{"wrong profile cancel", "POST", "/api/workspaces/ws-public/subagents/private/cancel?profile=default", `{}`, `"code":"subagent_not_found"`, 404},
		{"aggregate cancel refusal", "POST", "/api/workspaces/ws-public/subagents/private/cancel?all_profiles=true", `{}`, `"code":"subagent_not_found"`, 404},

		{"bad origin", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?origin=bad", "", `"code":"invalid_request"`, 400},
		{"bad status", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?status=running,bad", "", `"code":"invalid_request"`, 400},
		{"bad limit", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?limit=201", "", `"code":"invalid_request"`, 400},
		{"bad cursor", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?cursor=bad", "", `"code":"invalid_request"`, 400},
		{"malformed body", "POST", "/api/workspaces/ws-public/subagents/sub-1/cancel", `{`, `"code":"invalid_request"`, 400},
		{"refuse archive of busy child even with stop flag", "POST", "/api/workspaces/ws-public/sessions/child/archive?stop=true", "", `"code":"subagent_archive_requires_settled"`, 409},
		{"archive idle child without stop flag", "POST", "/api/workspaces/ws-public/sessions/idle-child/archive", "", `"archived_at":"2026-10-09T00:00:00Z"`, 200},
		{"restore child with archived parent", "POST", "/api/workspaces/ws-public/sessions/child/unarchive", "", `"code":"subagent_unarchive_parent_archived"`, 409},
		{"archive delegated row", "POST", "/api/workspaces/ws-public/subagents/completed/archive", "", `"archived_at":"2026-10-09T00:00:00Z"`, 200},
		{"restore delegated row", "POST", "/api/workspaces/ws-public/subagents/completed/unarchive", "", `"archived_at":null`, 200},
		{"archive native row", "POST", "/api/workspaces/ws-public/subagents/native/archive", "", `"code":"subagent_not_archivable"`, 409},
		{"restore native row", "POST", "/api/workspaces/ws-public/subagents/native/unarchive", "", `"code":"subagent_not_archivable"`, 409},
		{"rename delegated row", "PATCH", "/api/workspaces/ws-public/subagents/completed", `{"title":"Review"}`, `"title":"Review"`, 200},
		{"rename native row", "PATCH", "/api/workspaces/ws-public/subagents/native", `{"title":"Review"}`, `"code":"subagent_not_renamable"`, 409},
		{"rename wrong profile", "PATCH", "/api/workspaces/ws-public/subagents/private?profile=default", `{"title":"Review"}`, `"code":"subagent_not_found"`, 404},
		{"list invalid archive filter", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?archived=bad", "", `"code":"invalid_request"`, 400},
		{"list archived rows", "GET", "/api/workspaces/ws-public/sessions/parent/subagents?archived=only", "", `"subagent_id":"only"`, 200},
		{"list rows under archived parent", "GET", "/api/workspaces/ws-public/sessions/archived-parent/subagents", "", `"subagent_id":"include"`, 200},
	} {
		t.Run("Should match "+tc.name, func(t *testing.T) {
			t.Parallel()
			service := &subagentParityService{}
			var processes *subagentParityProcesses
			if tc.name == "delete tree and terminate processes" {
				processes = &subagentParityProcesses{}
				service.processes = processes
			}
			httpRouter, udsRouter := subagentParityRouters(t, service)
			a := testutil.PerformRequest(t, httpRouter, tc.method, tc.path, []byte(tc.body))
			b := testutil.PerformRequest(t, udsRouter, tc.method, tc.path, []byte(tc.body))
			if a.Code != tc.status || b.Code != tc.status || a.Body.String() != b.Body.String() ||
				!strings.Contains(a.Body.String(), tc.contains) {
				t.Fatalf(
					"HTTP = %d %s; UDS = %d %s; want %d containing %s",
					a.Code,
					a.Body,
					b.Code,
					b.Body,
					tc.status,
					tc.contains,
				)
			}
			if processes != nil && (processes.captures != 2 || processes.terminations != 2) {
				t.Fatalf("captures = %d, terminations = %d", processes.captures, processes.terminations)
			}
		})
	}
}

// IT-029 API half: filtering reaches the catalog and summaries are batched once per page.
func TestSubagentSessionCatalog(t *testing.T) {
	t.Parallel()
	for _, filter := range []string{"", "include", "exclude", "only", "bad"} {
		t.Run("Should pass and validate visibility "+filter, func(t *testing.T) {
			t.Parallel()
			service := &subagentParityService{}
			a, b := subagentParityRouters(t, service)
			path := "/api/workspaces/ws-public/sessions?limit=100"
			if filter != "" {
				path += "&subagents=" + filter
			}
			for _, router := range []http.Handler{a, b} {
				response := testutil.PerformRequest(t, router, "GET", path, nil)
				if filter == "bad" {
					if response.Code != 400 || !strings.Contains(response.Body.String(), `"code":"invalid_request"`) {
						t.Fatalf("invalid filter: %d %s", response.Code, response.Body)
					}
					continue
				}
				var page contract.SessionCatalogResponse
				if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
					t.Fatal(err)
				}
				if response.Code != 200 || len(page.Sessions) != 1 ||
					(page.Sessions[0].SubagentSummary == nil || page.Sessions[0].SubagentSummary.Total != 30) {
					t.Fatalf("page = %d %s", response.Code, response.Body)
				}
				if service.filter != filter {
					t.Fatalf("filter = %q, want %q", service.filter, filter)
				}
			}
			if filter != "bad" && service.summaries != 2 {
				t.Fatalf("summary calls = %d, want one per page", service.summaries)
			}
		})
	}
	t.Run("Should expose unavailable service explicitly", func(t *testing.T) {
		t.Parallel()
		a, b := subagentParityRouters(t, nil)
		for _, router := range []http.Handler{a, b} {
			response := testutil.PerformRequest(t, router, "GET", "/api/workspaces/ws-public/subagents/sub-1", nil)
			if response.Code != 503 || !strings.Contains(response.Body.String(), "feature_unavailable") {
				t.Fatalf("response = %d %s", response.Code, response.Body)
			}
		}
	})
}

type subagentParityProcesses struct {
	core.SessionProcessService
	captures     int
	terminations int
}

func (p *subagentParityProcesses) Refresh(context.Context) (sessionprocess.Snapshot, error) {
	p.captures++
	return sessionprocess.Snapshot{Supported: true}, nil
}

func (p *subagentParityProcesses) TerminateSessions(
	_ context.Context,
	ids []string,
	allow func(sessionprocess.Owner) bool,
) ([]sessionprocess.Result, error) {
	owner := sessionprocess.Owner{
		SessionID:   "child-tree",
		WorkspaceID: "ws-registry",
		ProfileID:   store.DefaultProfileID,
	}
	foreign := owner
	foreign.WorkspaceID = "other"
	if !slices.Equal(ids, []string{owner.SessionID}) || !allow(owner) || allow(foreign) {
		return nil, errors.New("unexpected process termination scope")
	}
	p.terminations++
	return nil, nil
}

type subagentParityService struct {
	session.SubagentService
	summaries int
	filter    string
	processes core.SessionProcessService
}

var _ session.SubagentService = (*subagentParityService)(nil)

func (s *subagentParityService) Get(_ context.Context, workspaceID, id string) (session.Subagent, error) {
	if id == "missing" {
		return session.Subagent{}, session.ErrSubagentNotFound
	}
	row := store.SessionSubagent{
		FileReturnJSON:  `{"state":"returned","path":"/files","files_total":1,"bytes":12}`,
		ID:              id,
		WorkspaceID:     workspaceID,
		ParentSessionID: "parent",
		Origin:          store.SubagentOriginDelegated,
		CreatedAt:       time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC),
		Result:          new("answer\nmore"),
	}
	if id == "native" {
		row.Origin = store.SubagentOriginProviderNative
	}
	if id == "foreign" || id == "private" {
		row.ParentSessionID = id
	}
	return session.Subagent{SessionSubagent: row}, nil
}

// List checks forwarded roster scope and filters at the service boundary for both transports.
func (s *subagentParityService) List(_ context.Context, q store.SubagentListQuery) (store.SubagentPage, error) {
	if q.Cursor == "bad" {
		return store.SubagentPage{}, listcursor.ErrInvalid
	}
	if q.Cursor == "urgent" {
		if q.Order != store.SubagentOrderUrgency {
			return store.SubagentPage{}, errors.New("order was not forwarded")
		}
		return store.SubagentPage{Items: []store.SessionSubagent{}, NextCursor: "next"}, nil
	}
	if q.Cursor == "opaque" {
		if q.Limit != 20 || len(q.Origins) != 1 || q.Origins[0] != "delegated" ||
			strings.Join(q.Statuses, ",") != "completed,running" {
			return store.SubagentPage{}, errors.New("filters were not forwarded")
		}
		return store.SubagentPage{Items: []store.SessionSubagent{}, NextCursor: "next"}, nil
	}
	if (q.ParentSessionID != "parent" && q.ParentSessionID != "private" && q.ParentSessionID != "archived-parent") ||
		q.WorkspaceID != "ws-registry" || q.Limit != 50 {
		return store.SubagentPage{}, errors.New("unexpected query")
	}
	return store.SubagentPage{
		Items: []store.SessionSubagent{
			{
				FileReturnJSON:  `{"state":"pending"}`,
				ID:              string(q.Archive),
				ParentSessionID: q.ParentSessionID,
				WorkspaceID:     q.WorkspaceID,
			},
		},
	}, nil
}

func (s *subagentParityService) Cancel(
	_ context.Context,
	actor session.SubagentActor,
	id, reason string,
) (session.SubagentCancelOutcome, error) {
	if actor.Kind != "operator" || (reason != "done" && reason != "") {
		return session.SubagentCancelOutcome{}, errors.New("unexpected cancel")
	}
	if id == "completed" {
		return session.SubagentCancelOutcome{ID: id, Status: "completed"}, nil
	}
	return session.SubagentCancelOutcome{ID: id, Status: "cancel_requested"}, nil
}

// Delete refuses a provider-native row exactly as the owner service does; the
// transport must surface that mapping identically on HTTP and UDS.
func (s *subagentParityService) Delete(
	ctx context.Context, _ session.SubagentActor, workspaceID, id string, opts session.SubagentDeleteOptions,
) error {
	if workspaceID != "ws-registry" {
		return errors.New("unexpected delete workspace")
	}
	if opts.WithChildren != (id == "tree") || (opts.BeforeDelete != nil) != (s.processes != nil) {
		return errors.New("unexpected delete options")
	}
	if id == "native" {
		return session.ErrSubagentNotDeletable
	}
	if opts.BeforeDelete != nil {
		return opts.BeforeDelete(
			ctx,
			&session.Info{ID: "child-tree", WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID},
		)
	}
	return nil
}
func (s *subagentParityService) SetArchived(
	ctx context.Context, _ session.SubagentActor, workspaceID, id string, archived bool,
) (session.Subagent, error) {
	if id == "native" {
		return session.Subagent{}, store.ErrSubagentNotArchivable
	}
	row, err := s.Get(ctx, workspaceID, id)
	if archived {
		row.ArchivedAt = new(row.CreatedAt)
	}
	return row, err
}

func (s *subagentParityService) Rename(
	ctx context.Context, _ session.SubagentActor, workspaceID, id, title string,
) (session.Subagent, error) {
	if id == "native" {
		return session.Subagent{}, store.ErrSubagentNotRenamable
	}
	row, err := s.Get(ctx, workspaceID, id)
	row.Title = title
	return row, err
}

func (s *subagentParityService) Summaries(_ context.Context, ids []string) (map[string]store.SubagentSummary, error) {
	s.summaries++
	if len(ids) == 1 {
		switch ids[0] {
		case "parent":
			return map[string]store.SubagentSummary{"parent": {Total: 30, Live: 3}}, nil
		case "idle-child":
			return nil, nil
		}
	}
	return nil, errors.New("unexpected summary ids")
}

// subagentParityRouters gives HTTP and UDS the same workspace and profile authorization fixtures.
func subagentParityRouters(t *testing.T, service *subagentParityService) (http.Handler, http.Handler) {
	t.Helper()
	lineage := &store.SessionLineage{ParentSessionID: "parent", SpawnRole: store.SubagentSpawnRole}
	manager := &testutil.StubSessionManager{
		ArchiveWithStopFn: func(_ context.Context, workspace, id string) (*session.Info, error) {
			if id == "idle-child" {
				return &session.Info{
					ID: id, WorkspaceID: workspace, ProfileID: store.DefaultProfileID, State: session.StateStopped,
					ArchivedAt: new(time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)), Lineage: lineage,
				}, nil
			}
			return nil, store.ErrSubagentArchiveRequiresSettled
		},
		UnarchiveFn: func(context.Context, string, string) (*session.Info, error) {
			return nil, store.ErrSubagentUnarchiveParentArchived
		},
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id == "missing" {
				return nil, session.ErrSessionNotFound
			}
			info := &session.Info{
				ID:          id,
				WorkspaceID: "ws-registry",
				ProfileID:   store.DefaultProfileID,
				State:       session.StateStopped,
			}
			if id == "foreign" {
				info.WorkspaceID = "elsewhere"
			}
			if id == "private" {
				info.ProfileID = "other-profile"
			}
			if id == "archived-parent" {
				info.ArchivedAt = new(time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC))
			}
			if id == "child" || id == "idle-child" {
				info.Lineage = lineage
			}
			if id == "idle-child" {
				info.State = session.StateActive
			}
			return info, nil
		},
		CatalogFacetsFn: func(_ context.Context, query session.ListQuery) (store.SessionCatalogFacetResult, error) {
			service.filter = query.Subagents
			total := 120
			if query.Subagents == "exclude" {
				total = 90
			}
			if query.Subagents == "only" {
				total = 30
			}
			facets := store.SessionCatalogFacets{All: total}
			return store.SessionCatalogFacetResult{
				Facets:      facets,
				ByWorkspace: []store.WorkspaceSessionCatalogFacets{{WorkspaceID: "ws-registry", Facets: facets}},
			}, nil
		},
		ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
			service.filter = query.Subagents
			return session.ListPage{
				Sessions: []*session.Info{
					{ID: "parent", WorkspaceID: "ws-registry", ProfileID: store.DefaultProfileID},
				},
				Total: 120,
				Limit: 100,
			}, nil
		},
	}
	var dependency session.SubagentService
	var processes core.SessionProcessService
	if service != nil {
		dependency = service
		processes = service.processes
	}
	home := newShortParityHomePaths(t)
	cfg := testutil.ConfigForTest(home)
	cfg.HTTP.Host, cfg.HTTP.Port = "127.0.0.1", 2123
	a, b := gin.New(), gin.New()
	workspaceService := parityWorkspaceService()
	workspaceService.GetFn = func(context.Context, string) (workspace.Workspace, error) {
		return workspace.Workspace{ID: "ws-registry", Name: "Parity", RootDir: "/repo"}, nil
	}
	profiles := parityProfileService{profiles: []profilepkg.WithCounts{
		{ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive},
		{ID: "other-profile", Name: "design", State: profilepkg.StateActive},
	}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := httpapi.New(
		httpapi.WithEngine(a),
		httpapi.WithHomePaths(home),
		httpapi.WithConfig(&cfg),
		httpapi.WithHost(cfg.HTTP.Host),
		httpapi.WithPort(cfg.HTTP.Port),
		httpapi.WithLogger(logger),
		httpapi.WithSessionManager(manager),
		httpapi.WithObserver(testutil.StubObserver{}),
		httpapi.WithWorkspaceResolver(workspaceService),
		httpapi.WithSubagentService(dependency),
		httpapi.WithSessionProcessService(processes),
		httpapi.WithProfileService(profiles),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := udsapi.New(
		udsapi.WithEngine(b),
		udsapi.WithHomePaths(home),
		udsapi.WithConfig(&cfg),
		udsapi.WithLogger(logger),
		udsapi.WithSessionManager(manager),
		udsapi.WithObserver(testutil.StubObserver{}),
		udsapi.WithWorkspaceResolver(workspaceService),
		udsapi.WithSubagentService(dependency),
		udsapi.WithSessionProcessService(processes),
		udsapi.WithProfileService(profiles),
	); err != nil {
		t.Fatal(err)
	}
	return a, b
}

// IT-029: facets preserve visibility filters at both transport boundaries.
func TestSubagentSessionFacets(t *testing.T) {
	t.Parallel()
	for _, filter := range []string{"", "include", "exclude", "only", "bad"} {
		t.Run("Should forward and validate facets visibility "+filter, func(t *testing.T) {
			t.Parallel()
			service := &subagentParityService{}
			a, b := subagentParityRouters(t, service)
			path := "/api/sessions/facets?workspace_id=ws-public"
			if filter != "" {
				path += "&subagents=" + filter
			}
			var previous string
			for _, router := range []http.Handler{a, b} {
				response := testutil.PerformRequest(t, router, "GET", path, nil)
				if previous != "" && previous != response.Body.String() {
					t.Fatalf("transport mismatch: %s vs %s", previous, response.Body)
				}
				previous = response.Body.String()
				if filter == "bad" {
					if response.Code != http.StatusBadRequest ||
						!strings.Contains(previous, `"code":"invalid_request"`) {
						t.Fatalf("invalid facets: %d %s", response.Code, previous)
					}
					continue
				}
				total := 120
				if filter == "exclude" {
					total = 90
				}
				if filter == "only" {
					total = 30
				}
				var payload contract.SessionCatalogFacetsResponse
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if response.Code != http.StatusOK || payload.Facets.All != total || len(payload.ByWorkspace) != 1 ||
					payload.ByWorkspace[0].Facets.All != total ||
					service.filter != filter {
					t.Fatalf(
						"facets: %d %s filter=%q; want total=%d filter=%q",
						response.Code,
						previous,
						service.filter,
						total,
						filter,
					)
				}
			}
		})
	}
}

func (s *subagentParityService) RetryReturn(ctx context.Context, workspace, id string) (session.Subagent, error) {
	if id == "expired" {
		return session.Subagent{}, session.ErrReturnExpired
	}
	return s.Get(ctx, workspace, id)
}
