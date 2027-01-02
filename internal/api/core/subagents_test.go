package core_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

type stubUserScopeSubagentService struct {
	session.SubagentService
	calls        []store.SubagentListQuery
	rows         []store.SessionSubagent
	cancelActor  *session.SubagentActor
	deleteActor  *session.SubagentActor
	archiveActor *session.SubagentActor
	renameActor  *session.SubagentActor
	onArchive    func(context.Context)
	retryErr     error
}

func (s *stubUserScopeSubagentService) findRow(id string) (store.SessionSubagent, bool) {
	for i := range s.rows {
		if s.rows[i].ID == id {
			return s.rows[i], true
		}
	}
	return store.SessionSubagent{}, false
}

func (s *stubUserScopeSubagentService) Get(
	_ context.Context,
	workspaceID, id string,
) (session.Subagent, error) {
	row, ok := s.findRow(id)
	if !ok || row.WorkspaceID != workspaceID {
		return session.Subagent{}, session.ErrSubagentNotFound
	}
	return session.Subagent{SessionSubagent: row}, nil
}

func (s *stubUserScopeSubagentService) RetryReturn(
	ctx context.Context,
	workspace, id string,
) (session.Subagent, error) {
	if s.retryErr != nil {
		return session.Subagent{}, s.retryErr
	}
	row, err := s.Get(ctx, workspace, id)
	if err != nil {
		return session.Subagent{}, err
	}
	row.FileReturnJSON = `{"state":"returned","files":["report"],"files_total":1,"bytes":5}`
	return row, nil
}

func (s *stubUserScopeSubagentService) authorizeMutation(
	actor session.SubagentActor,
	workspaceID, id string,
) (store.SessionSubagent, error) {
	row, ok := s.findRow(id)
	if !ok || row.WorkspaceID != workspaceID {
		return store.SessionSubagent{}, session.ErrSubagentNotFound
	}
	switch actor.Kind {
	case session.SubagentActorOperator:
		return row, nil
	case session.SubagentActorAgent:
		if actor.Caller == nil ||
			actor.Caller.WorkspaceID != workspaceID ||
			row.ParentSessionID != actor.Caller.SessionID {
			return store.SessionSubagent{}, session.ErrSubagentNotFound
		}
		return row, nil
	default:
		return store.SessionSubagent{}, session.ErrSubagentNotFound
	}
}

func (s *stubUserScopeSubagentService) Cancel(
	_ context.Context,
	actor session.SubagentActor,
	id, _ string,
) (session.SubagentCancelOutcome, error) {
	s.cancelActor = &actor
	row, ok := s.findRow(id)
	if !ok {
		return session.SubagentCancelOutcome{}, session.ErrSubagentNotFound
	}
	switch actor.Kind {
	case session.SubagentActorOperator:
		return session.SubagentCancelOutcome{ID: row.ID, Status: "cancel_requested"}, nil
	case session.SubagentActorAgent:
		if actor.Caller == nil ||
			row.WorkspaceID != actor.Caller.WorkspaceID ||
			row.ParentSessionID != actor.Caller.SessionID {
			return session.SubagentCancelOutcome{}, session.ErrSubagentNotFound
		}
		return session.SubagentCancelOutcome{ID: row.ID, Status: "cancel_requested"}, nil
	default:
		return session.SubagentCancelOutcome{}, session.ErrSubagentNotFound
	}
}

func (s *stubUserScopeSubagentService) Delete(
	_ context.Context,
	actor session.SubagentActor,
	workspaceID, id string,
	_ session.SubagentDeleteOptions,
) error {
	s.deleteActor = &actor
	_, err := s.authorizeMutation(actor, workspaceID, id)
	return err
}

func (s *stubUserScopeSubagentService) SetArchived(
	ctx context.Context,
	actor session.SubagentActor,
	workspaceID, id string,
	archived bool,
) (session.Subagent, error) {
	s.archiveActor = &actor
	if s.onArchive != nil {
		s.onArchive(ctx)
	}
	row, err := s.authorizeMutation(actor, workspaceID, id)
	if err != nil {
		return session.Subagent{}, err
	}
	sub := session.Subagent{SessionSubagent: row}
	if archived {
		now := row.UpdatedAt
		sub.ArchivedAt = &now
	}
	return sub, nil
}

func (s *stubUserScopeSubagentService) Rename(
	_ context.Context,
	actor session.SubagentActor,
	workspaceID, id, title string,
) (session.Subagent, error) {
	s.renameActor = &actor
	row, err := s.authorizeMutation(actor, workspaceID, id)
	if err != nil {
		return session.Subagent{}, err
	}
	row.Title = title
	return session.Subagent{SessionSubagent: row}, nil
}

func (s *stubUserScopeSubagentService) List(
	_ context.Context,
	query store.SubagentListQuery,
) (store.SubagentPage, error) {
	s.calls = append(s.calls, query)
	items := make([]store.SessionSubagent, 0, len(s.rows))
	for i := range s.rows {
		if s.rows[i].WorkspaceID == query.WorkspaceID && s.rows[i].ParentSessionID == query.ParentSessionID {
			items = append(items, s.rows[i])
		}
	}
	return store.SubagentPage{Items: items}, nil
}

// Reproduces compozy/compozy#2357: listing subagents for a User-scope session via
// GET /api/workspaces/@user/sessions/:session_id/subagents returns 404 because
// ListSessionSubagents resolves "@user" through the workspace registry.
func TestListSessionSubagentsUserScope(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	childID := "sess-user-child"
	now := time.Date(2026, 12, 19, 3, 4, 27, 0, time.UTC)

	manager := &testutil.StubSessionManager{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			switch id {
			case "sess-user-parent":
				return &session.Info{
					ID:          id,
					WorkspaceID: "",
					ProfileID:   store.DefaultProfileID,
					Type:        session.SessionTypeUser,
					State:       session.StateActive,
				}, nil
			case "sess-project-parent":
				return &session.Info{
					ID:          id,
					WorkspaceID: "ws-registry",
					ProfileID:   store.DefaultProfileID,
					Type:        session.SessionTypeUser,
					State:       session.StateActive,
				}, nil
			default:
				return nil, session.ErrSessionNotFound
			}
		},
	}

	workspaces := testutil.StubWorkspaceService{
		ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
			if strings.TrimSpace(ref) == "ws-public" || strings.TrimSpace(ref) == "ws-registry" {
				return workspacepkg.ResolvedWorkspace{
					ID:          "ws-registry",
					WorkspaceID: "ws-public",
					Name:        "project",
					RootDir:     "/repo",
				}, nil
			}
			// "@user" is not a registered workspace.
			return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
		},
	}

	subagents := &stubUserScopeSubagentService{
		rows: []store.SessionSubagent{
			{
				ID:              "sub-user-1",
				WorkspaceID:     "",
				ParentSessionID: "sess-user-parent",
				ChildSessionID:  &childID,
				Origin:          store.SubagentOriginDelegated,
				Status:          store.SubagentStatusRunning,
				Title:           "User scope child",
				CreatedAt:       now,
				UpdatedAt:       now,
			},
			{
				ID:              "sub-project-1",
				WorkspaceID:     "ws-registry",
				ParentSessionID: "sess-project-parent",
				Origin:          store.SubagentOriginDelegated,
				Status:          store.SubagentStatusCompleted,
				Title:           "Project scope child",
				CreatedAt:       now,
				UpdatedAt:       now,
			},
		},
	}

	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		TransportName: "httpapi",
		Sessions:      manager,
		Workspaces:    workspaces,
		Subagents:     subagents,
		Logger:        slog.New(slog.DiscardHandler),
	})

	engine := gin.New()
	api := engine.Group("/api")
	api.Use(handlers.WorkspaceReferenceGuard)
	api.GET("/workspaces/:workspace_id/sessions/:session_id/subagents", handlers.ListSessionSubagents)

	for _, path := range []string{
		"/api/workspaces/@user/sessions/sess-user-parent/subagents",
		"/api/workspaces/@user/sessions/sess-user-parent/subagents?all_profiles=true&limit=200",
	} {
		t.Run("Should list User-scope subagents for "+path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
			engine.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d %s, want 200", path, rec.Code, rec.Body.String())
			}
			var payload contract.SubagentListPayload
			testutil.DecodeJSONResponse(t, rec, &payload)
			if len(payload.Subagents) != 1 || payload.Subagents[0].SubagentID != "sub-user-1" ||
				payload.Subagents[0].WorkspaceID != "" ||
				payload.Subagents[0].ParentSessionID != "sess-user-parent" ||
				payload.Subagents[0].ChildSessionID == nil || *payload.Subagents[0].ChildSessionID != childID {
				t.Fatalf("payload = %+v, want User-scope subagent sub-user-1", payload)
			}
		})
	}

	t.Run("Should list project-scope subagents via workspace id", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/workspaces/ws-public/sessions/sess-project-parent/subagents",
			http.NoBody,
		)
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET project subagents = %d %s, want 200", rec.Code, rec.Body.String())
		}
		var payload contract.SubagentListPayload
		testutil.DecodeJSONResponse(t, rec, &payload)
		if len(payload.Subagents) != 1 || payload.Subagents[0].SubagentID != "sub-project-1" {
			t.Fatalf("payload = %+v, want project-scope subagent sub-project-1", payload)
		}
	})

	t.Run("Should keep project and User session scopes isolated", func(t *testing.T) {
		for _, path := range []string{
			"/api/workspaces/@user/sessions/sess-project-parent/subagents",
			"/api/workspaces/ws-public/sessions/sess-user-parent/subagents",
		} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
			engine.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s = %d %s, want 404", path, rec.Code, rec.Body.String())
			}
		}
	})
}

func TestTargetSessionArchive(t *testing.T) {
	t.Parallel()
	child := testutil.NewSessionInfo("sess-target")
	child.ProfileID = store.DefaultProfileID
	child.WorkspaceID = "ws-workspace"
	child.Type = session.SessionTypeSpawned
	child.Lineage = &store.SessionLineage{
		Kind:          store.LineageKindSpawn,
		SpawnRole:     store.SubagentSpawnRole,
		SpawnDepth:    1,
		RootSessionID: child.ID,
	}
	child.StartedBy = store.SessionStartedBy{Kind: "computer", ComputerID: "source", SessionID: "sender"}
	live := true
	manager := &testutil.StubSessionManager{
		StatusFn: func(context.Context, string) (*session.Info, error) { return child, nil },
		ArchiveWithStopFn: func(context.Context, string, string) (*session.Info, error) {
			if live {
				return nil, store.ErrSubagentArchiveRequiresSettled
			}
			return child, nil
		},
		UnarchiveFn: func(context.Context, string, string) (*session.Info, error) { return child, nil },
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
	const path = "/workspaces/ws-workspace/sessions/sess-target/"
	response := performRequest(t, fixture.Engine, http.MethodPost, path+"archive", nil)
	if response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "subagent_archive_requires_settled") {
		t.Fatalf("live target = %d %s", response.Code, response.Body)
	}
	live = false
	child.State = session.StateStopped
	for _, action := range []string{"archive", "unarchive"} {
		response = performRequest(t, fixture.Engine, http.MethodPost, path+action, nil)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), child.ID) {
			t.Fatalf("%s = %d %s", action, response.Code, response.Body)
		}
	}
}

func TestUserScopeSubagentRoutesAndPolicy(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	childID := "sess-user-child"
	now := time.Date(2026, 12, 19, 3, 4, 27, 0, time.UTC)

	newFixture := func(policy workspaceaccess.Policy) (*gin.Engine, *stubUserScopeSubagentService) {
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				switch id {
				case "sess-user-parent":
					return &session.Info{
						ID:          id,
						WorkspaceID: "",
						ProfileID:   store.DefaultProfileID,
						AgentName:   "general",
						Type:        session.SessionTypeUser,
						State:       session.StateActive,
					}, nil
				case "sess-project-parent":
					return &session.Info{
						ID:          id,
						WorkspaceID: "ws-registry",
						ProfileID:   store.DefaultProfileID,
						AgentName:   "general",
						Type:        session.SessionTypeUser,
						State:       session.StateActive,
					}, nil
				case "sess-project-caller":
					return &session.Info{
						ID:          id,
						WorkspaceID: "ws-registry",
						ProfileID:   store.DefaultProfileID,
						AgentName:   "caller-agent",
						Type:        session.SessionTypeUser,
						State:       session.StateActive,
					}, nil
				default:
					return nil, session.ErrSessionNotFound
				}
			},
		}
		workspaces := testutil.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if strings.TrimSpace(ref) == "ws-public" || strings.TrimSpace(ref) == "ws-registry" {
					return workspacepkg.ResolvedWorkspace{
						ID:          "ws-registry",
						WorkspaceID: "ws-public",
						Name:        "project",
						RootDir:     "/repo",
					}, nil
				}
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
			},
		}
		subagents := &stubUserScopeSubagentService{
			rows: []store.SessionSubagent{
				{
					ID:              "sub-user-1",
					WorkspaceID:     "",
					ParentSessionID: "sess-user-parent",
					ChildSessionID:  &childID,
					Origin:          store.SubagentOriginDelegated,
					Status:          store.SubagentStatusRunning,
					Title:           "User scope child",
					CreatedAt:       now,
					UpdatedAt:       now,
				},
				{
					ID:              "sub-project-1",
					WorkspaceID:     "ws-registry",
					ParentSessionID: "sess-project-parent",
					Origin:          store.SubagentOriginDelegated,
					Status:          store.SubagentStatusCompleted,
					Title:           "Project scope child",
					CreatedAt:       now,
					UpdatedAt:       now,
				},
			},
		}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:   "httpapi",
			Sessions:        manager,
			Workspaces:      workspaces,
			Subagents:       subagents,
			WorkspaceAccess: policy,
			Logger:          slog.New(slog.DiscardHandler),
		})
		engine := gin.New()
		api := engine.Group("/api")
		api.Use(handlers.WorkspaceReferenceGuard)
		api.GET("/workspaces/:workspace_id/sessions/:session_id/subagents", handlers.ListSessionSubagents)
		const subagentPath = "/workspaces/:workspace_id/subagents/:subagent_id"
		api.GET(subagentPath, handlers.GetSubagent)
		api.POST(subagentPath+"/cancel", handlers.CancelSubagent)
		api.POST(subagentPath+"/return", handlers.ReturnSubagent)
		api.POST(subagentPath+"/archive", handlers.ArchiveSubagent)
		api.POST(subagentPath+"/unarchive", handlers.UnarchiveSubagent)
		api.PATCH(subagentPath, handlers.RenameSubagent)
		api.DELETE(subagentPath, handlers.DeleteSubagent)
		return engine, subagents
	}

	t.Run("Should distinguish a retained local return from an unavailable capture (UT-036)", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			cause  error
			status int
			code   string
		}{
			{nil, http.StatusAccepted, ""},
			{session.ErrReturnNotNeeded, http.StatusConflict, "return_not_needed"},
			{session.ErrReturnExpired, http.StatusConflict, "return_expired"},
		} {
			engine, service := newFixture(nil)
			service.retryErr = tc.cause
			service.rows[1].FileReturnJSON = `{"state":"failed"}`
			if errors.Is(tc.cause, session.ErrReturnNotNeeded) {
				response := httptest.NewRecorder()
				engine.ServeHTTP(
					response,
					httptest.NewRequestWithContext(
						t.Context(),
						http.MethodGet,
						"/api/workspaces/ws-public/subagents/sub-project-1",
						nil,
					),
				)
				var detail contract.SubagentPayload
				testutil.DecodeJSONResponse(t, response, &detail)
				if response.Code != http.StatusOK || detail.FileReturn == nil || detail.FileReturn.State != "failed" ||
					detail.FileReturn.ExpiresAt != nil {
					t.Fatal(response.Code, detail)
				}
			}
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				"/api/workspaces/ws-public/subagents/sub-project-1/return",
				nil,
			)
			engine.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("%v: %d %s", tc.cause, rec.Code, rec.Body.String())
			}
			if tc.cause != nil {
				var detail contract.ErrorPayload
				testutil.DecodeJSONResponse(t, rec, &detail)
				if detail.Code != tc.code {
					t.Fatal(detail)
				}
				continue
			}
			var got contract.SubagentPayload
			testutil.DecodeJSONResponse(t, rec, &got)
			if got.FileReturn == nil || got.FileReturn.State != "returned" || got.FileReturn.ExpiresAt != nil ||
				got.Status != store.SubagentStatusCompleted {
				t.Fatal(got)
			}
		}
	})

	t.Run("Should allow @user subagent detail and lifecycle routes while preserving isolation", func(t *testing.T) {
		t.Parallel()
		engine, _ := newFixture(nil)

		for _, tc := range []struct {
			method, path, body string
			wantStatus         int
		}{
			{http.MethodGet, "/api/workspaces/@user/subagents/sub-user-1", "", http.StatusOK},
			{http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/cancel", `{"reason":"done"}`, http.StatusAccepted},
			{http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/archive", "", http.StatusOK},
			{http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/unarchive", "", http.StatusOK},
			{http.MethodPatch, "/api/workspaces/@user/subagents/sub-user-1", `{"title":"Renamed"}`, http.StatusOK},
			{http.MethodDelete, "/api/workspaces/@user/subagents/sub-user-1", "", http.StatusNoContent},
			// Scope isolation between User and project workspaces.
			{http.MethodGet, "/api/workspaces/@user/subagents/sub-project-1", "", http.StatusNotFound},
			{http.MethodGet, "/api/workspaces/ws-public/subagents/sub-user-1", "", http.StatusNotFound},
			{http.MethodPost, "/api/workspaces/@user/subagents/sub-project-1/cancel", `{}`, http.StatusNotFound},
			{http.MethodDelete, "/api/workspaces/ws-public/subagents/sub-user-1", "", http.StatusNotFound},
			// Worktree selectors remain rejected on @user subagent routes.
			{http.MethodGet, "/api/workspaces/@user/subagents/sub-user-1?worktree=feature", "", http.StatusBadRequest},
			{http.MethodGet, "/api/workspaces/@user/subagents/sub-user-1?worktree_id=wt-1", "", http.StatusBadRequest},
		} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			engine.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("%s %s = %d %s, want %d", tc.method, tc.path, rec.Code, rec.Body.String(), tc.wantStatus)
			}
			if tc.wantStatus == http.StatusBadRequest {
				var errPayload contract.ErrorPayload
				testutil.DecodeJSONResponse(t, rec, &errPayload)
				if errPayload.Code != "user_scope_worktree_unsupported" {
					t.Fatalf(
						"%s %s error code = %q, want user_scope_worktree_unsupported",
						tc.method,
						tc.path,
						errPayload.Code,
					)
				}
			}
		}
	})

	t.Run("Should finish an archive change after the caller disconnects", func(t *testing.T) {
		t.Parallel()
		for _, verb := range []string{"archive", "unarchive"} {
			t.Run("Should finish "+verb+" after the caller disconnects", func(t *testing.T) {
				t.Parallel()
				engine, subagents := newFixture(nil)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				calls := 0
				var changeErr error
				subagents.onArchive = func(ctx context.Context) {
					cancel()
					calls++
					changeErr = ctx.Err()
				}
				engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(
					ctx, http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/"+verb, http.NoBody,
				))
				if calls != 1 || changeErr != nil {
					t.Fatalf("%s calls=%d ctxErr=%v", verb, calls, changeErr)
				}
			})
		}
	})

	t.Run("Should enforce TargetUser workspace access policy for agent callers on User scope", func(t *testing.T) {
		t.Parallel()

		for _, allow := range []bool{false, true} {
			var seen []workspaceaccess.Request
			policy := testutil.StubWorkspaceAccessPolicy{
				AuthorizeFn: func(_ context.Context, req workspaceaccess.Request) (workspaceaccess.Decision, error) {
					seen = append(seen, req)
					if allow {
						return workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourceAgentGrant}, nil
					}
					return workspaceaccess.Decision{Allowed: false, Source: workspaceaccess.SourceDenied}, nil
				},
			}
			engine, subagents := newFixture(policy)

			runReq := func(callerID, agent, method, path, body string, wantAllowedStatus int) {
				rec := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
				if body != "" {
					req.Header.Set("Content-Type", "application/json")
				}
				req.Header.Set(agentidentity.HeaderSessionID, callerID)
				req.Header.Set(agentidentity.HeaderAgent, agent)
				engine.ServeHTTP(rec, req)

				want := http.StatusNotFound
				if allow {
					want = wantAllowedStatus
				}
				if rec.Code != want {
					t.Fatalf(
						"allow=%v caller=%s %s %s = %d %s, want %d",
						allow,
						callerID,
						method,
						path,
						rec.Code,
						rec.Body.String(),
						want,
					)
				}
			}

			// User-scope parent owns sub-user-1 and may read and mutate it when TargetUser policy allows.
			for _, tc := range []struct {
				method, path, body string
				wantAllowedStatus  int
			}{
				{http.MethodGet, "/api/workspaces/@user/sessions/sess-user-parent/subagents", "", http.StatusOK},
				{http.MethodGet, "/api/workspaces/@user/sessions/sess-user-parent/subagents?all_profiles=true&limit=200", "", http.StatusOK},
				{http.MethodGet, "/api/workspaces/@user/subagents/sub-user-1", "", http.StatusOK},
				{http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/cancel", `{}`, http.StatusAccepted},
				{http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/archive", "", http.StatusOK},
				{http.MethodPatch, "/api/workspaces/@user/subagents/sub-user-1", `{"title":"Agent Rename"}`, http.StatusOK},
				{http.MethodDelete, "/api/workspaces/@user/subagents/sub-user-1", "", http.StatusNoContent},
			} {
				runReq("sess-user-parent", "general", tc.method, tc.path, tc.body, tc.wantAllowedStatus)
			}

			if allow {
				for _, actor := range []*session.SubagentActor{
					subagents.cancelActor,
					subagents.archiveActor,
					subagents.renameActor,
					subagents.deleteActor,
				} {
					if actor == nil || actor.Kind != session.SubagentActorAgent || actor.ID != "sess-user-parent" {
						t.Fatalf("expected agent actor sess-user-parent, got %+v", actor)
					}
				}
			}

			// Unrelated project caller may read under TargetUser grant, but mutations are rejected by parent/workspace ownership.
			for _, tc := range []struct {
				method, path, body string
				wantAllowedStatus  int
			}{
				{http.MethodGet, "/api/workspaces/@user/sessions/sess-user-parent/subagents", "", http.StatusOK},
				{http.MethodGet, "/api/workspaces/@user/subagents/sub-user-1", "", http.StatusOK},
				{http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/cancel", `{}`, http.StatusNotFound},
				{http.MethodPost, "/api/workspaces/@user/subagents/sub-user-1/archive", "", http.StatusNotFound},
				{http.MethodPatch, "/api/workspaces/@user/subagents/sub-user-1", `{"title":"Cross Workspace"}`, http.StatusNotFound},
				{http.MethodDelete, "/api/workspaces/@user/subagents/sub-user-1", "", http.StatusNotFound},
			} {
				runReq("sess-project-caller", "caller-agent", tc.method, tc.path, tc.body, tc.wantAllowedStatus)
			}

			if len(seen) == 0 {
				t.Fatalf("allow=%v expected WorkspaceAccess policy to be evaluated", allow)
			}
			for i, req := range seen {
				if req.Target.Kind != workspaceaccess.TargetUser {
					t.Fatalf("allow=%v policy call %d target = %+v, want TargetUser", allow, i, req.Target)
				}
			}
		}
	})
}
