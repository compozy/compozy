package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestGetSessionByIDReportsOrphanedCatalogRow(t *testing.T) {
	t.Parallel()

	orphaned := &session.Info{
		ID: "sess-orphan", AgentName: "coder", ProfileID: store.DefaultProfileID,
		WorkspaceID: "ws-orphan", Type: session.SessionTypeUser, State: session.StateOrphaned,
		CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}
	deleted := false
	fixture := newHandlerFixture(t, &testutil.StubSessionManager{
		ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
			return session.ListPage{Sessions: []*session.Info{orphaned}, Total: 1}, nil
		},
		DeleteFn: func(_ context.Context, id string) error {
			deleted = id == orphaned.ID
			return nil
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
		return workspacepkg.ResolvedWorkspace{
			WorkspaceID: orphaned.WorkspaceID,
			ID:          orphaned.WorkspaceID,
		}, nil
	}})

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/sessions/sess-orphan", http.NoBody)
	response := httptest.NewRecorder()
	fixture.Engine.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, want 200", response.Code, response.Body.String())
	}
	var payload contract.SessionResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if payload.Session.State != session.StateOrphaned {
		t.Fatalf("state = %q, want %q", payload.Session.State, session.StateOrphaned)
	}
	found := false
	for _, item := range payload.Session.Diagnostics {
		if item.Code == contract.CodeSessionDirectoryMissing {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %+v, want %q", payload.Session.Diagnostics, contract.CodeSessionDirectoryMissing)
	}

	for _, path := range []string{"/sessions?all_workspaces=true", "/workspaces/ws-orphan/sessions/sess-orphan"} {
		response = httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, body = %s", path, response.Code, response.Body.String())
		}
		if path == "/sessions?all_workspaces=true" {
			var catalog contract.SessionCatalogResponse
			if err := json.Unmarshal(
				response.Body.Bytes(),
				&catalog,
			); err != nil || len(catalog.Sessions) != 1 ||
				catalog.Sessions[0].State != payload.Session.State {
				t.Fatalf("catalog = %+v, error = %v", catalog, err)
			}
		} else {
			var detail contract.SessionResponse
			if err := json.Unmarshal(
				response.Body.Bytes(),
				&detail,
			); err != nil ||
				detail.Session.State != payload.Session.State {
				t.Fatalf("workspace detail = %+v, error = %v", detail, err)
			}
			found = false
			for _, item := range detail.Session.Diagnostics {
				found = found || item.Code == contract.CodeSessionDirectoryMissing
			}
			if !found {
				t.Fatalf("workspace diagnostics = %+v", detail.Session.Diagnostics)
			}
		}
	}
	response = httptest.NewRecorder()
	fixture.Engine.ServeHTTP(
		response,
		httptest.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			"/workspaces/ws-orphan/sessions/sess-orphan",
			http.NoBody,
		),
	)
	if response.Code != http.StatusNoContent || !deleted {
		t.Fatalf("DELETE status = %d, deleted = %v, body = %s", response.Code, deleted, response.Body.String())
	}
}

func TestGetSessionReportsOrphanedCatalogRowWithHealth(t *testing.T) {
	// Invariant: the web detail always asks for health, so an orphaned row must
	// answer 200 on both detail routes instead of failing the health read.
	// Owner: AC-2; canonical suite: orphaned session detail.
	t.Parallel()

	orphaned := &session.Info{
		ID: "sess-orphan-health", AgentName: "coder", ProfileID: store.DefaultProfileID,
		WorkspaceID: "ws-orphan-health", Type: session.SessionTypeUser, State: session.StateOrphaned,
		CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}
	health := heartbeat.SessionHealth{
		SessionID: orphaned.ID, WorkspaceID: orphaned.WorkspaceID, AgentName: orphaned.AgentName,
		State:  heartbeat.SessionHealthStateDetached,
		Health: heartbeat.SessionHealthUnknown, UpdatedAt: orphaned.UpdatedAt,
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
	fixture.Handlers.SessionHealth = sessionHealthReaderFunc(
		func(_ context.Context, id string) (heartbeat.SessionHealth, error) {
			if id != orphaned.ID {
				return heartbeat.SessionHealth{}, session.ErrSessionNotFound
			}
			return health, nil
		},
	)

	for _, path := range []string{
		"/sessions/sess-orphan-health?include_health=true",
		"/workspaces/ws-orphan-health/sessions/sess-orphan-health?include_health=true",
	} {
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(
			response,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, body = %s, want 200", path, response.Code, response.Body.String())
		}
		var payload contract.SessionResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("GET %s: json.Unmarshal() error = %v", path, err)
		}
		if payload.Session.State != session.StateOrphaned {
			t.Fatalf("GET %s: state = %q, want %q", path, payload.Session.State, session.StateOrphaned)
		}
		if payload.Session.Health == nil {
			t.Fatalf("GET %s: health = nil, want the residual row's health", path)
		}
		if payload.Session.Health.State != contract.SessionHealthStateDetached {
			t.Fatalf("GET %s: health state = %q, want %q", path,
				payload.Session.Health.State, contract.SessionHealthStateDetached)
		}
		found := false
		for _, item := range payload.Session.Diagnostics {
			found = found || item.Code == contract.CodeSessionDirectoryMissing
		}
		if !found {
			t.Fatalf("GET %s: diagnostics = %+v, want %q", path,
				payload.Session.Diagnostics, contract.CodeSessionDirectoryMissing)
		}
	}
}
