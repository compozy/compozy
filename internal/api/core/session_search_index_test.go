package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

type searchIndexStub struct {
	status     sessionsearch.Status
	rebuilds   int
	rebuildErr error
	// result and preview answer the reads. err replaces both.
	result   sessionsearch.Result
	preview  sessionsearch.Preview
	err      error
	searches []sessionsearch.Request
	previews []sessionsearch.PreviewRequest
	// removed is the thread that lost its text after the search.
	removed string
}

func (s *searchIndexStub) Search(
	_ context.Context, request sessionsearch.Request,
) (sessionsearch.Result, error) {
	s.searches = append(s.searches, request)
	return s.result, s.err
}

func (s *searchIndexStub) DropRemoved(result *sessionsearch.Result) {
	result.Sessions = slices.DeleteFunc(slices.Clone(result.Sessions), func(hit sessionsearch.SessionHit) bool {
		return hit.SessionID == s.removed
	})
	result.Messages = slices.DeleteFunc(slices.Clone(result.Messages), func(hit sessionsearch.MessageHit) bool {
		return hit.SessionID == s.removed
	})
	result.Targets = slices.DeleteFunc(slices.Clone(result.Targets), func(hit sessionsearch.TargetHit) bool {
		return hit.SessionID == s.removed
	})
}

func (s *searchIndexStub) Preview(
	_ context.Context, request sessionsearch.PreviewRequest,
) (sessionsearch.Preview, error) {
	s.previews = append(s.previews, request)
	return s.preview, s.err
}

func (s *searchIndexStub) Status(context.Context) (sessionsearch.Status, error) { return s.status, nil }

func (s *searchIndexStub) Rebuild(context.Context) error {
	s.rebuilds++
	return s.rebuildErr
}

func TestBaseHandlersSessionSearchIndex(t *testing.T) {
	t.Parallel()
	performAs := func(
		t *testing.T, service core.SessionSearchIndexService, method, path string, headers map[string]string,
	) *httptest.ResponseRecorder {
		t.Helper()
		gin.SetMode(gin.TestMode)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName: "uds-test", Sessions: &apitestutil.StubSessionManager{},
			StreamDone: make(chan struct{}), SessionSearchIndex: service,
		})
		router := gin.New()
		router.GET("/index", handlers.GetSessionSearchIndex)
		router.POST("/index/rebuild", handlers.RebuildSessionSearchIndex)
		request := httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody)
		for name, value := range headers {
			request.Header.Set(name, value)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}
	perform := func(
		t *testing.T, service core.SessionSearchIndexService, method, path string,
	) *httptest.ResponseRecorder {
		t.Helper()
		return performAs(t, service, method, path, nil)
	}

	for _, tc := range []struct {
		name, method, path string
		code, rebuilds     int
	}{
		{name: "read the index state", method: http.MethodGet, path: "/index", code: http.StatusOK},
		{
			name: "accept a rebuild", method: http.MethodPost, path: "/index/rebuild",
			code: http.StatusAccepted, rebuilds: 1,
		},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			service := &searchIndexStub{status: sessionsearch.Status{
				State: sessionsearch.StateDegraded, IndexedSessions: 7, TotalSessions: 9,
				FailedSessions: 2, SizeBytes: 4096, LastErrorCode: "transcript_unreadable",
			}}
			recorder := perform(t, service, tc.method, tc.path)
			if recorder.Code != tc.code || service.rebuilds != tc.rebuilds {
				t.Fatalf("status = %d, rebuilds = %d, body = %s", recorder.Code, service.rebuilds, recorder.Body)
			}
			var got contract.SessionSearchIndexStatus
			if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode status: %v", err)
			}
			want := contract.SessionSearchIndexStatus{
				State: contract.SessionSearchIndexDegraded, IndexedSessions: 7, TotalSessions: 9,
				FailedSessions: 2, SizeBytes: 4096, LastErrorCode: "transcript_unreadable",
			}
			if got != want {
				t.Fatalf("body = %#v, want %#v", got, want)
			}
		})

		t.Run("Should refuse an agent that asks to "+tc.name, func(t *testing.T) {
			t.Parallel()
			service := &searchIndexStub{status: sessionsearch.Status{TotalSessions: 9}}
			recorder := performAs(t, service, tc.method, tc.path, map[string]string{
				agentidentity.HeaderSessionID: "sess-agent", agentidentity.HeaderAgent: "coder",
			})
			var body contract.ErrorPayload
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if recorder.Code != http.StatusForbidden || body.Code != "agent_scope_denied" ||
				!strings.Contains(body.Error, "operator surface") || service.rebuilds != 0 {
				t.Fatalf("status = %d, rebuilds = %d, body = %s, want 403 without a rebuild",
					recorder.Code, service.rebuilds, recorder.Body)
			}
		})

		t.Run("Should refuse to "+tc.name+" without an index", func(t *testing.T) {
			t.Parallel()
			recorder := perform(t, nil, tc.method, tc.path)
			var body contract.ErrorPayload
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if recorder.Code != http.StatusServiceUnavailable || body.Error == "" {
				t.Fatalf("status = %d, body = %s, want 503 with an error", recorder.Code, recorder.Body)
			}
		})
	}

	t.Run("Should report a rebuild that the index refuses", func(t *testing.T) {
		t.Parallel()
		service := &searchIndexStub{rebuildErr: errors.New("index is closed")}
		recorder := perform(t, service, http.MethodPost, "/index/rebuild")
		if recorder.Code != http.StatusInternalServerError || recorder.Body.Len() == 0 {
			t.Fatalf("status = %d, body = %s, want 500 with an error", recorder.Code, recorder.Body)
		}
	})
}

// searchCatalogStub keeps the queries that select the permitted sessions and the rows.
type searchCatalogStub struct {
	*apitestutil.StubSessionManager
	rows    []*session.Info
	queries []session.ListQuery
	ids     []string
	// duringPage runs while the catalog reads the rows of an answer.
	duringPage func()
}

func (s *searchCatalogStub) SearchableSessions(
	_ context.Context, query session.ListQuery,
) (session.SearchableCatalog, error) {
	s.queries = append(s.queries, query)
	return session.SearchableCatalog{
		Sessions: []session.SearchableSession{{ID: "sess-a", RootID: "sess-a", TitleMatch: true}},
		Projects: map[string]string{"ws-a": "storefront"}, Agents: []string{"coder"},
	}, nil
}

func (s *searchCatalogStub) SearchResultPage(
	_ context.Context, query session.ListQuery, ids []string,
) (session.ListPage, error) {
	s.queries, s.ids = append(s.queries, query), ids
	if s.duringPage != nil {
		s.duringPage()
	}
	return session.ListPage{Sessions: s.rows}, nil
}

func newSearchFixture(t *testing.T, service *searchIndexStub, catalog *searchCatalogStub) handlerFixture {
	t.Helper()
	if catalog.StubSessionManager == nil {
		catalog.StubSessionManager = &apitestutil.StubSessionManager{}
	}
	f := newHandlerFixture(
		t, catalog.StubSessionManager, apitestutil.StubObserver{}, apitestutil.StubWorkspaceService{},
	)
	f.Handlers.Sessions, f.Handlers.SessionSearchIndex = catalog, service
	f.Engine.GET("/search", f.Handlers.SearchSessions)
	f.Engine.GET("/search/preview", f.Handlers.PreviewSessionSearch)
	return f
}

func decodeSearchError(t *testing.T, recorder *httptest.ResponseRecorder) contract.ErrorPayload {
	t.Helper()
	var body contract.ErrorPayload
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error: %v, body = %s", err, recorder.Body)
	}
	return body
}

// Invariant: the route gives the engine one resolved scope, answers with rows of that scope only, and
// names each refused parameter. Owner: the shared API handlers.
func TestBaseHandlersSearchSessions(t *testing.T) {
	t.Parallel()

	t.Run("Should search every shelf and drop a session that left the scope", func(t *testing.T) {
		t.Parallel()
		service := &searchIndexStub{result: sessionsearch.Result{
			Sessions: []sessionsearch.SessionHit{{SessionID: "sess-a", Title: "Needle", MatchCount: 2, Score: 9}},
			Messages: []sessionsearch.MessageHit{{SessionID: "sess-gone", Title: "Gone"}},
			Targets:  []sessionsearch.TargetHit{{SessionID: "sess-gone", Title: "Gone"}},
			Index:    sessionsearch.Status{State: sessionsearch.StateReady, IndexedSessions: 1, TotalSessions: 1},
		}}
		catalog := &searchCatalogStub{rows: []*session.Info{{
			ID: "sess-a", Name: "Needle", AgentName: "coder", ProfileID: store.DefaultProfileID,
			WorkspaceID: "ws-a", State: session.StateStopped,
		}}}
		f := newSearchFixture(t, service, catalog)
		recorder := performRequest(
			t,
			f.Engine,
			http.MethodGet,
			"/search?q=needle&all_workspaces=true&badge=running,idle",
			nil,
		)
		if recorder.Header().Get("X-Compozy-Session-Search-Filters") != "badge" {
			t.Fatal("search did not advertise the badge filter")
		}
		if recorder.Code != http.StatusOK || len(service.searches) != 1 {
			t.Fatalf("status = %d, searches = %d, body = %s", recorder.Code, len(service.searches), recorder.Body)
		}
		var body contract.SessionSearchResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Sessions) != 1 || body.Sessions[0].Session.ID != "sess-a" || body.Sessions[0].MatchCount != 2 ||
			body.Messages == nil || len(body.Messages) != 0 || body.Targets == nil || len(body.Targets) != 0 || body.Query.Filters == nil {
			t.Fatalf("body = %s, want sess-a only and empty lists", recorder.Body)
		}
		request := service.searches[0]
		if request.Text != "needle" || request.Limit != sessionsearch.DefaultLimit ||
			!slices.Equal(catalog.ids, []string{"sess-a", "sess-gone", "sess-gone"}) {
			t.Fatalf("request = %+v, rows = %v", request, catalog.ids)
		}
		population, err := request.Scope.SearchableSessions(t.Context(), "needle")
		if err != nil || len(population.Sessions) != 1 || population.Projects["ws-a"] != "storefront" ||
			!slices.Equal(population.Agents, []string{"coder"}) {
			t.Fatalf("population = %+v, %v, want the sessions and the names of the catalog", population, err)
		}
		for index := range catalog.queries {
			query := &catalog.queries[index]
			if !slices.Equal(query.Badges, []session.Badge{session.BadgeIdle, session.BadgeRunning}) {
				t.Fatalf("query %d badges = %v, want idle and running", index, query.Badges)
			}
			if query.ReadScope.ProfileID != store.DefaultProfileID || !query.AllWorkspaces ||
				query.Archive != session.ArchiveInclude || query.Later != session.LaterInclude {
				t.Fatalf("query %d = %+v, want one scope with every shelf", index, *query)
			}
		}
		if words := catalog.queries[1].Search; words != "needle" || catalog.queries[0].Search != "" {
			t.Fatalf("catalog words = %q, want the text only for the permitted sessions", words)
		}
	})

	t.Run("Should give small rows only to a reader that declines the capabilities", func(t *testing.T) {
		t.Parallel()
		service := &searchIndexStub{result: sessionsearch.Result{
			Sessions: []sessionsearch.SessionHit{{SessionID: "sess-a", Title: "Needle", MatchCount: 1}},
		}}
		catalog := &searchCatalogStub{rows: []*session.Info{{
			ID: "sess-a", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-a", State: session.StateStopped,
			AdvertisedCommands: []store.SessionAdvertisedCommand{{Name: "compact", Description: "Compact"}},
		}}}
		f := newSearchFixture(t, service, catalog)
		for query, want := range map[string]int{"": 1, "&include_capabilities=false": 0} {
			recorder := performRequest(
				t, f.Engine, http.MethodGet, "/search?q=needle&all_workspaces=true"+query, nil,
			)
			var body contract.SessionSearchResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if recorder.Code != http.StatusOK || len(body.Sessions) != 1 ||
				len(body.Sessions[0].Session.AvailableCommands) != want {
				t.Fatalf("search%s = %d %s, want %d commands", query, recorder.Code, recorder.Body, want)
			}
		}
	})

	t.Run("Should leave out a thread that loses its text while the rows are read", func(t *testing.T) {
		t.Parallel()
		var rows []*session.Info
		var result sessionsearch.Result
		for _, id := range []string{"sess-a", "sess-b"} {
			rows = append(rows, &session.Info{
				ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-a", State: session.StateStopped,
			})
			result.Sessions = append(result.Sessions, sessionsearch.SessionHit{SessionID: id, MatchCount: 1})
			result.Messages = append(result.Messages, sessionsearch.MessageHit{SessionID: id, MatchCount: 1})
			result.Targets = append(result.Targets, sessionsearch.TargetHit{SessionID: id, MatchCount: 1})
		}
		service := &searchIndexStub{result: result}
		catalog := &searchCatalogStub{rows: rows, duringPage: func() { service.removed = "sess-a" }}
		f := newSearchFixture(t, service, catalog)
		recorder := performRequest(t, f.Engine, http.MethodGet, "/search?q=needle&all_workspaces=true", nil)
		var body contract.SessionSearchResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != http.StatusOK || len(body.Sessions) != 1 || body.Sessions[0].Session.ID != "sess-b" ||
			len(body.Messages) != 1 || body.Messages[0].Session.ID != "sess-b" ||
			len(body.Targets) != 1 || body.Targets[0].Session.ID != "sess-b" {
			t.Fatalf("status = %d, body = %s, want only sess-b", recorder.Code, recorder.Body)
		}

		// The agent tool makes its answer from the same search.
		service.removed = ""
		answer, err := core.RunSessionSearch(
			t.Context(), service, catalog, f.Handlers.AgentInstances, &session.ListQuery{}, sessionsearch.Request{},
		)
		if err != nil {
			t.Fatalf("RunSessionSearch() error = %v", err)
		}
		payload := core.SessionSearchToolPayload(&answer)
		if len(payload.Sessions) != 1 || payload.Sessions[0].SessionID != "sess-b" ||
			len(payload.Messages) != 1 || payload.Messages[0].SessionID != "sess-b" ||
			len(payload.Targets) != 1 || payload.Targets[0].SessionID != "sess-b" {
			t.Fatalf("tool answer = %+v, want only sess-b", payload)
		}
	})

	t.Run("Should give the file of a session to the route and to the agent tool", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
		result := sessionsearch.Result{
			Targets: []sessionsearch.TargetHit{{
				SessionID: "sess-a", Title: "Styles", MatchCount: 2, Score: 1.5,
				Match: sessionsearch.TargetMatch{
					SessionID: "sess-child", SessionTitle: "Review", AgentName: "reviewer",
					Kind: "file", Action: "edit", Target: "ui/tokens.css", Uses: 3, Sequence: 42, At: at,
				},
			}},
			TargetsTruncated: true,
		}
		info := &session.Info{
			ID: "sess-a", Name: "Styles", AgentName: "coder", ProfileID: store.DefaultProfileID,
			WorkspaceID: "ws-a", State: session.StateStopped,
		}
		f := newSearchFixture(t, &searchIndexStub{result: result}, &searchCatalogStub{rows: []*session.Info{info}})
		recorder := performRequest(
			t, f.Engine, http.MethodGet, "/search?q=file:tokens.css&all_workspaces=true", nil,
		)
		var body contract.SessionSearchResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		want := contract.SessionSearchTargetMatch{
			SessionID: "sess-child", SessionTitle: "Review", AgentName: "reviewer",
			Kind: contract.SessionSearchTargetFile, Action: contract.SessionSearchTargetEdit,
			Target: "ui/tokens.css", Uses: 3, Sequence: 42, At: at,
		}
		if recorder.Code != http.StatusOK || len(body.Targets) != 1 || body.Targets[0].Session.ID != "sess-a" ||
			body.Targets[0].Match != want || body.Targets[0].MatchCount != 2 || !body.Truncated.Targets {
			t.Fatalf("status = %d, body = %s, want one target", recorder.Code, recorder.Body)
		}
		payload := core.SessionSearchToolPayload(&core.SessionSearchAnswer{
			Result: result, Page: session.ListPage{Sessions: []*session.Info{info}},
		})
		if len(payload.Targets) != 1 || payload.Targets[0].SessionID != "sess-a" ||
			payload.Targets[0].Title != "Styles" || payload.Targets[0].Match != want || !payload.Truncated.Targets {
			t.Fatalf("tool targets = %+v, want the same target", payload.Targets)
		}
	})

	t.Run("Should give the message of a title match to the route and to the agent tool", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
		result := sessionsearch.Result{Sessions: []sessionsearch.SessionHit{
			{
				SessionID: "sess-a", Title: "Payments", MatchCount: 2,
				Match: &sessionsearch.Match{
					SessionID:    "sess-child",
					SessionTitle: "Review",
					AgentName:    "reviewer",
					Sequence:     7,
					Author:       "agent",
					At:           at,
					Snippet:      "payments",
					Segments:     []searchtext.Segment{{Text: "payments", Hit: true}},
				},
			},
			{SessionID: "sess-b", Title: "Payments plan"},
		}}
		rows := []*session.Info{
			{ID: "sess-a", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-a", State: session.StateStopped},
			{ID: "sess-b", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-a", State: session.StateStopped},
		}
		f := newSearchFixture(t, &searchIndexStub{result: result}, &searchCatalogStub{rows: rows})
		recorder := performRequest(t, f.Engine, http.MethodGet, "/search?q=payments&all_workspaces=true", nil)
		var body contract.SessionSearchResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		want := contract.SessionSearchMatch{
			SessionID: "sess-child", SessionTitle: "Review", AgentName: "reviewer", Sequence: 7,
			Author: contract.SessionSearchAuthorAgent, At: at, Snippet: "payments",
			Segments: []contract.SessionSearchSegment{{Text: "payments", Hit: true}},
		}
		if len(body.Sessions) != 2 || body.Sessions[0].Match == nil ||
			!reflect.DeepEqual(*body.Sessions[0].Match, want) || body.Sessions[1].Match != nil {
			t.Fatalf("status = %d, body = %s, want the message of the first row only", recorder.Code, recorder.Body)
		}
		payload := core.SessionSearchToolPayload(&core.SessionSearchAnswer{
			Result: result, Page: session.ListPage{Sessions: rows},
		})
		wantCompact := contract.SessionSearchToolMatch{
			SessionID: "sess-child", SessionTitle: "Review", AgentName: "reviewer", Sequence: 7,
			Author: contract.SessionSearchAuthorAgent, At: at, Snippet: "payments",
		}
		if len(payload.Sessions) != 2 || payload.Sessions[0].Match == nil ||
			*payload.Sessions[0].Match != wantCompact || payload.Sessions[1].Match != nil {
			t.Fatalf("tool sessions = %+v, want the same message", payload.Sessions)
		}
	})

	for _, tc := range []struct {
		name, query, code, field string
		err                      error
	}{
		{
			name: "a text without a word", query: "q=from:me", err: sessionsearch.ErrQueryRequired,
			code: contract.SessionSearchQueryRequiredCode,
		},
		{
			name: "a long text", query: "q=a", err: sessionsearch.ErrQueryTooLong,
			code: contract.SessionSearchQueryTooLongCode,
		},
		{
			name: "a limit that is not a number", query: "q=a&limit=many",
			code: contract.SessionSearchParameterInvalidCode, field: "limit",
		},
		{
			name: "a limit out of range", query: "q=a&limit=51", err: sessionsearch.ErrLimitInvalid,
			code: contract.SessionSearchParameterInvalidCode, field: "limit",
		},
		{
			name: "an unknown shelf", query: "q=a&archive=all",
			code: contract.SessionSearchParameterInvalidCode, field: "archive",
		},
		{
			name: "a parameter of the session list", query: "q=a&cursor=x",
			code: contract.SessionSearchParameterInvalidCode, field: "cursor",
		},
		{
			name: "a capability choice that is not a boolean", query: "q=a&include_capabilities=maybe",
			code: contract.SessionSearchParameterInvalidCode, field: "include_capabilities",
		},
	} {
		t.Run("Should refuse "+tc.name, func(t *testing.T) {
			t.Parallel()
			f := newSearchFixture(t, &searchIndexStub{err: tc.err}, &searchCatalogStub{})
			recorder := performRequest(t, f.Engine, http.MethodGet, "/search?all_workspaces=true&"+tc.query, nil)
			body := decodeSearchError(t, recorder)
			if recorder.Code != http.StatusBadRequest || body.Code != tc.code || body.Field != tc.field ||
				body.Error == "" {
				t.Fatalf("status = %d, body = %+v, want 400 %s for %q", recorder.Code, body, tc.code, tc.field)
			}
		})
	}
}

// Invariant: a preview reads a session only when a search can show it to the caller.
// Owner: the shared API handlers.
func TestBaseHandlersPreviewSessionSearch(t *testing.T) {
	t.Parallel()
	newInfo := func(change func(*session.Info)) *session.Info {
		info := &session.Info{
			ID: "sess-a", AgentName: "coder", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-a",
			Type: session.SessionTypeUser, State: session.StateStopped,
		}
		change(info)
		return info
	}
	newFixture := func(t *testing.T, service *searchIndexStub, info *session.Info) handlerFixture {
		t.Helper()
		return newSearchFixture(t, service, &searchCatalogStub{StubSessionManager: &apitestutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) { return info, nil },
		}})
	}

	t.Run("Should give the engine the message, the text and every author", func(t *testing.T) {
		t.Parallel()
		service := &searchIndexStub{
			preview: sessionsearch.Preview{SessionID: "sess-a", MatchOffset: 25, MatchCount: 93},
		}
		f := newFixture(t, service, newInfo(func(*session.Info) {}))
		recorder := performRequest(
			t, f.Engine, http.MethodGet,
			"/search/preview?session_id=sess-a&sequence=7&q=needle&from=me&from=agent", nil,
		)
		var body contract.SessionSearchPreviewResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if recorder.Code != http.StatusOK || body.MatchOffset != 25 || body.MatchCount != 93 ||
			body.Messages == nil || body.Matches == nil {
			t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
		}
		if len(service.previews) != 1 || service.previews[0].Text != "needle" ||
			fmt.Sprint(service.previews[0].Authors) != "[operator agent]" ||
			service.previews[0].Sequence == nil || *service.previews[0].Sequence != 7 {
			t.Fatalf("previews = %+v", service.previews)
		}
	})

	for _, tc := range []struct {
		name   string
		change func(*session.Info)
	}{
		{"of another profile", func(info *session.Info) { info.ProfileID = "01ARZ3NDEKTSV4RRFFQ69G5FAV" }},
		{"that is a side chat", func(info *session.Info) {
			info.Lineage = &store.SessionLineage{ParentSessionID: "sess-b", Kind: store.LineageKindSide}
		}},
		{"that writes a title", func(info *session.Info) {
			info.Lineage = &store.SessionLineage{
				ParentSessionID: "sess-b", Kind: store.LineageKindSpawn, SpawnRole: session.SpawnRoleAutoTitle,
			}
		}},
		{"that checks other work", func(info *session.Info) {
			info.Type, info.VerdictOnly = session.SessionTypeSystem, true
		}},
	} {
		t.Run("Should not read a session "+tc.name, func(t *testing.T) {
			t.Parallel()
			service := &searchIndexStub{}
			f := newFixture(t, service, newInfo(tc.change))
			recorder := performRequest(t, f.Engine, http.MethodGet, "/search/preview?session_id=sess-a", nil)
			if body := decodeSearchError(t, recorder); recorder.Code != http.StatusNotFound || body.Error == "" {
				t.Fatalf("status = %d, body = %+v, want 404", recorder.Code, body)
			}
			if len(service.previews) != 0 {
				t.Fatalf("previews = %+v, want no read", service.previews)
			}
		})
	}

	// The two transports share the handlers and differ only in the origin of the caller.
	for _, transport := range []string{"httpapi", "udsapi"} {
		t.Run("Should give an agent only the projects that it can reach over "+transport, func(t *testing.T) {
			t.Parallel()
			service := &searchIndexStub{preview: sessionsearch.Preview{SessionID: "sess-a", MatchCount: 1}}
			projects := map[string]string{
				"sess-caller": "ws-a",
				"sess-near":   "ws-a",
				"sess-far":    "ws-b",
				"sess-user":   "",
			}
			f := newSearchFixture(t, service, &searchCatalogStub{StubSessionManager: &apitestutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					project, ok := projects[id]
					if !ok {
						return nil, fmt.Errorf("%w: %s", session.ErrSessionNotFound, id)
					}
					return newInfo(func(info *session.Info) {
						info.ID, info.WorkspaceID, info.State = id, project, session.StateActive
					}), nil
				},
			}})
			f.Handlers.TransportName = transport
			var asked []workspaceaccess.TargetRef
			reach := false
			f.Handlers.WorkspaceAccess = apitestutil.StubWorkspaceAccessPolicy{AuthorizeFn: func(
				_ context.Context, request workspaceaccess.Request,
			) (workspaceaccess.Decision, error) {
				if request.Actor.SessionID != "sess-caller" || !request.ReadOnly {
					t.Errorf("access request = %+v, want a read of the caller", request)
				}
				asked = append(asked, request.Target)
				return workspaceaccess.Decision{Allowed: reach}, nil
			}}
			read := func(id string) (int, string) {
				recorder := apitestutil.PerformRequestWithHeaders(
					t, f.Engine, http.MethodGet, "/search/preview?session_id="+id, nil, map[string]string{
						agentidentity.HeaderSessionID: "sess-caller", agentidentity.HeaderAgent: "coder",
					},
				)
				return recorder.Code, recorder.Body.String()
			}

			if code, body := read("sess-near"); code != http.StatusOK || len(asked) != 0 {
				t.Fatalf("same project = %d %s, want a preview", code, body)
			}
			missing, missingBody := read("sess-missing")
			for _, id := range []string{"sess-far", "sess-user"} {
				if code, body := read(id); code != http.StatusNotFound || code != missing || body != missingBody {
					t.Fatalf(
						"%s = %d %s, want the answer for a missing session: %d %s",
						id,
						code,
						body,
						missing,
						missingBody,
					)
				}
			}
			if len(service.previews) != 1 {
				t.Fatalf("previews = %+v, want only the readable session", service.previews)
			}
			want := []workspaceaccess.TargetRef{
				workspaceaccess.ScopeTarget("ws-b", store.DefaultProfileID),
				workspaceaccess.ScopeTarget("", store.DefaultProfileID),
			}
			if !slices.Equal(asked, want) {
				t.Fatalf("access targets = %+v, want %+v", asked, want)
			}
			reach = true
			if code, body := read("sess-far"); code != http.StatusOK {
				t.Fatalf("permitted project = %d %s, want a preview", code, body)
			}
		})
	}

	for _, tc := range []struct {
		name, query, code, field string
		err                      error
		status                   int
	}{
		{
			name: "a message that is gone", query: "session_id=sess-a&sequence=7", err: sessionsearch.ErrMatchGone,
			status: http.StatusConflict, code: contract.SessionSearchMatchGoneCode,
		},
		{
			name: "a request without a session", query: "q=needle", status: http.StatusBadRequest,
			code: contract.SessionSearchParameterInvalidCode, field: "session_id",
		},
		{
			name: "a sequence that is not a number", query: "session_id=sess-a&sequence=last",
			status: http.StatusBadRequest, code: contract.SessionSearchParameterInvalidCode, field: "sequence",
		},
		{
			name: "an author that the search does not know", query: "session_id=sess-a&q=needle&from=me&from=bob",
			status: http.StatusBadRequest, code: contract.SessionSearchParameterInvalidCode, field: "from",
		},
	} {
		t.Run("Should report "+tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, &searchIndexStub{err: tc.err}, newInfo(func(*session.Info) {}))
			recorder := performRequest(t, f.Engine, http.MethodGet, "/search/preview?"+tc.query, nil)
			body := decodeSearchError(t, recorder)
			if recorder.Code != tc.status || body.Code != tc.code || body.Field != tc.field {
				t.Fatalf("status = %d, body = %+v, want %d %s", recorder.Code, body, tc.status, tc.code)
			}
		})
	}

	t.Run("Should refuse a search and a preview without an index", func(t *testing.T) {
		t.Parallel()
		f := newSearchFixture(t, &searchIndexStub{}, &searchCatalogStub{})
		f.Handlers.SessionSearchIndex = nil
		for _, path := range []string{"/search?q=a&all_workspaces=true", "/search/preview?session_id=sess-a"} {
			recorder := performRequest(t, f.Engine, http.MethodGet, path, nil)
			if body := decodeSearchError(t, recorder); recorder.Code != http.StatusServiceUnavailable ||
				!strings.Contains(body.Error, "index") {
				t.Fatalf("%s = %d %+v, want 503", path, recorder.Code, body)
			}
		}
	})
}
