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
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestGetSessionByIDReportsOrphanedCatalogRow(t *testing.T) {
	t.Parallel()

	orphaned := &session.Info{
		ID: "sess-orphan", AgentName: "coder", ProfileID: store.DefaultProfileID,
		WorkspaceID: "ws-orphan", Type: session.SessionTypeUser, State: session.StateOrphaned,
		CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}
	fixture := newHandlerFixture(t, &testutil.StubSessionManager{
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
	}, testutil.StubObserver{}, testutil.StubWorkspaceService{})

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
}
