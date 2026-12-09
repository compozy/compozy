package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	"github.com/compozy/compozy/internal/retired"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestRetiredTaskRoutesReturn410AcrossHTTPAndUDS(t *testing.T) {
	t.Parallel()

	type transportCase struct {
		name  string
		build func(*testing.T) http.Handler
	}
	transports := []transportCase{
		{
			name: "Should enforce 410 task_surface_removed on HTTP routes",
			build: func(t *testing.T) http.Handler {
				t.Helper()
				gin.SetMode(gin.TestMode)
				engine := gin.New()
				httpapi.RegisterRoutes(engine, &httpapi.Handlers{BaseHandlers: core.NewBaseHandlers(nil)})
				return engine
			},
		},
		{
			name: "Should enforce 410 task_surface_removed on UDS routes",
			build: func(t *testing.T) http.Handler {
				t.Helper()
				gin.SetMode(gin.TestMode)
				engine := gin.New()
				udsapi.RegisterRoutes(engine, &udsapi.Handlers{BaseHandlers: core.NewBaseHandlers(nil)})
				return engine
			},
		},
	}

	retiredRoutes := []struct {
		method      string
		path        string
		replacement string
	}{
		{http.MethodGet, "/api/tasks", core.RetiredReplacementLoopExecutions},
		{http.MethodPost, "/api/tasks", core.RetiredReplacementLoopExecutions},
		{http.MethodGet, "/api/tasks/123", core.RetiredReplacementLoopExecutions},
		{http.MethodPatch, "/api/tasks/123", core.RetiredReplacementLoopExecutions},
		{http.MethodDelete, "/api/tasks/123", core.RetiredReplacementLoopExecutions},
		{http.MethodGet, "/api/task-runs", core.RetiredReplacementLoopExecutions},
		{http.MethodPost, "/api/task-runs/run-1/cancel", core.RetiredReplacementLoopExecutions},
		{http.MethodGet, "/api/observe/tasks/inbox", core.RetiredReplacementObserveOverview},
		{http.MethodPost, "/api/agent/tasks/claim", core.RetiredReplacementAgentContext},
		{http.MethodGet, "/api/agent/coordinator/config", core.RetiredReplacementLoops},
		{http.MethodGet, "/api/scheduler/backlog", core.RetiredReplacementQueuedExecutions},
	}

	for _, transport := range transports {
		t.Run(transport.name, func(t *testing.T) {
			t.Parallel()
			router := transport.build(t)

			for _, route := range retiredRoutes {
				rec := httptest.NewRecorder()
				req := httptest.NewRequestWithContext(t.Context(), route.method, route.path, nil)
				router.ServeHTTP(rec, req)

				if rec.Code != http.StatusGone {
					t.Fatalf(
						"%s %s status = %d, want 410; body=%s",
						route.method, route.path, rec.Code, rec.Body.String(),
					)
				}
				var payload contract.RetiredSurfaceErrorPayload
				testutil.DecodeJSONResponse(t, rec, &payload)
				if payload.Code != core.RetiredTaskSurfaceCode {
					t.Fatalf(
						"%s %s code = %q, want %q",
						route.method, route.path, payload.Code, core.RetiredTaskSurfaceCode,
					)
				}
				if !strings.Contains(payload.Message, retired.RemovalVersion) {
					t.Fatalf(
						"%s %s message = %q, want version %q",
						route.method, route.path, payload.Message, retired.RemovalVersion,
					)
				}
				if payload.Replacement != route.replacement {
					t.Fatalf(
						"%s %s replacement = %q, want %q",
						route.method, route.path, payload.Replacement, route.replacement,
					)
				}
			}

			// Surviving scheduler route is never intercepted with 410.
			surviving := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/scheduler", nil)
			router.ServeHTTP(surviving, req)
			if surviving.Code == http.StatusGone {
				t.Fatalf("GET /api/scheduler returned 410 Gone; surviving route must not be retired")
			}
		})
	}
}

func TestUnifiedBellSafetyHookAndQuarantinedLoopNodeAttention(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should surface quarantined nodes on attention API and bell while skipping safety hook on clear all",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "global.db"))
			if err != nil {
				t.Fatalf("OpenGlobalDB() error = %v", err)
			}
			t.Cleanup(func() {
				if closeErr := db.Close(context.Background()); closeErr != nil {
					t.Errorf("close GlobalDB: %v", closeErr)
				}
			})

			at := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
			noticePayload, err := json.Marshal(store.RetiredPreClaimHookNotice{
				Event:       "task.run.pre_claim",
				Replacement: "loop.execution.pre_claim",
				Count:       1,
				Sources:     []string{"/home/user/.compozy/config.toml"},
			})
			if err != nil {
				t.Fatalf("marshal retired pre_claim notice: %v", err)
			}
			if _, err := db.DB().ExecContext(
				ctx,
				`INSERT INTO migration_notices (key, payload, created_at) VALUES (?, ?, ?)`,
				store.RetiredPreClaimHookNoticeKey,
				string(noticePayload),
				store.FormatTimestamp(at),
			); err != nil {
				t.Fatalf("seed migration_notices row: %v", err)
			}

			manager := attentionRouteSessionManager()
			manager.ListPageFn = func(context.Context, session.ListQuery) (session.ListPage, error) {
				return session.ListPage{}, nil
			}
			workspaces := testutil.StubWorkspaceService{
				ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
					return []workspacepkg.Workspace{{ID: "ws-1", Name: "Alpha"}}, nil
				},
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, workspaces)
			fixture.Handlers.Observer = notificationRouteObserver{
				Store:                   db,
				AutomationFailureReader: db,
			}
			fixture.Handlers.MigrationNotices = db
			fixture.Handlers.Terminal = notificationRouteTerminal{}

			quarantinedItem := contract.LoopNodeInventoryItem{
				WorkspaceID: "ws-1",
				State:       contract.LoopNodeInventoryQuarantined,
				LoopRunID:   "lr-quar-1",
				LoopName:    "release",
				Generation:  1,
				NodeID:      "step_gated",
				ItemIndex:   0,
				StateAt:     at,
			}
			var seenAttentionQueries []core.LoopNodeListQuery
			fixture.Handlers.Loops = &stubLoopService{
				listLoopNodesFn: func(
					_ context.Context,
					_ string,
					query core.LoopNodeListQuery,
				) (contract.LoopNodeInventoryResponse, error) {
					seenAttentionQueries = append(seenAttentionQueries, query)
					if query.State == "attention" || query.State == "quarantined" {
						return contract.LoopNodeInventoryResponse{
							Items: []contract.LoopNodeInventoryItem{quarantinedItem},
						}, nil
					}
					return contract.LoopNodeInventoryResponse{}, nil
				},
				listLoopRequestsFn: func(
					context.Context,
					string,
					core.LoopRequestListQuery,
				) (contract.LoopRequestsResponse, error) {
					return contract.LoopRequestsResponse{}, nil
				},
			}
			fixture.Engine.GET("/api/loop-nodes", fixture.Handlers.ListLoopNodes)
			fixture.Engine.GET("/api/workspaces/:workspace_id/loop-nodes", fixture.Handlers.ListLoopNodes)
			fixture.Engine.GET("/notifications/attention", fixture.Handlers.AttentionNotifications)
			fixture.Engine.POST(
				"/notifications/attention/acknowledge",
				fixture.Handlers.AcknowledgeAttentionNotifications,
			)

			// 1. GET /api/loop-nodes?attention=true returns quarantined nodes and rejects conflicting state filter.
			aggResp := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/api/loop-nodes?attention=true&all_workspaces=true",
				nil,
			)
			if aggResp.Code != http.StatusOK {
				t.Fatalf("GET /api/loop-nodes?attention=true status=%d body=%s", aggResp.Code, aggResp.Body.String())
			}
			var aggNodes contract.LoopNodeInventoryResponse
			testutil.DecodeJSONResponse(t, aggResp, &aggNodes)
			if len(aggNodes.Items) != 1 || aggNodes.Items[0].State != contract.LoopNodeInventoryQuarantined ||
				aggNodes.Items[0].NodeID != "step_gated" {
				t.Fatalf("GET /api/loop-nodes?attention=true items = %+v, want quarantined step_gated", aggNodes.Items)
			}
			if len(seenAttentionQueries) == 0 || seenAttentionQueries[0].State != "attention" {
				t.Fatalf("attention=true query forwarded state = %+v, want attention", seenAttentionQueries)
			}

			conflictResp := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/api/loop-nodes?attention=true&state=waiting&all_workspaces=true",
				nil,
			)
			if conflictResp.Code != http.StatusBadRequest {
				t.Fatalf("conflicting attention+state status=%d, want 400", conflictResp.Code)
			}

			// 2. Unified Bell surfaces both the quarantined Loop node and the retired pre_claim safety hook.
			bellResp := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/notifications/attention?profile=default",
				nil,
			)
			if bellResp.Code != http.StatusOK {
				t.Fatalf("GET /notifications/attention status=%d body=%s", bellResp.Code, bellResp.Body.String())
			}
			var before contract.AttentionNotificationsResponse
			testutil.DecodeJSONResponse(t, bellResp, &before)
			if before.Total != 2 || before.NeedsYou != 2 || before.Finished != 0 {
				t.Fatalf("bell before clear = %+v, want 2 needs_you items", before)
			}
			var safetyID string
			foundQuarantined := false
			for _, item := range before.Items {
				switch item.Kind {
				case "retired-hook":
					if item.SourceID == store.RetiredPreClaimHookNoticeKey {
						safetyID = item.ID
					}
				case "loop-node":
					if item.NodeID == "step_gated" && item.Detail == "quarantined" {
						foundQuarantined = true
					}
				}
			}
			if safetyID == "" || !foundQuarantined {
				t.Fatalf("bell items = %+v, want both retired-hook safety row and quarantined loop-node", before.Items)
			}

			// 3. Clear all (ID == "") clears the quarantined node while skipping retired_task_pre_claim_hook (IT-057).
			clearBody, err := json.Marshal(contract.AcknowledgeAttentionRequest{Snapshot: before.Snapshot})
			if err != nil {
				t.Fatalf("marshal clear-all request: %v", err)
			}
			clearResp := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/notifications/attention/acknowledge?profile=default&surface=bell",
				clearBody,
			)
			if clearResp.Code != http.StatusNoContent {
				t.Fatalf("clear-all status=%d body=%s", clearResp.Code, clearResp.Body.String())
			}

			afterClearResp := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/notifications/attention?profile=default",
				nil,
			)
			if afterClearResp.Code != http.StatusOK {
				t.Fatalf("bell after clear-all status=%d body=%s", afterClearResp.Code, afterClearResp.Body.String())
			}
			var afterClear contract.AttentionNotificationsResponse
			testutil.DecodeJSONResponse(t, afterClearResp, &afterClear)
			if afterClear.Total != 1 || len(afterClear.Items) != 1 || afterClear.Items[0].ID != safetyID {
				t.Fatalf("bell after clear-all = %+v, want only retired safety hook preserved", afterClear)
			}

			// 4. Individual dismiss (ID != "") marks retired_task_pre_claim_hook dismissed in SQLite (IT-057).
			dismissBody, err := json.Marshal(contract.AcknowledgeAttentionRequest{
				Snapshot: afterClear.Snapshot,
				ID:       safetyID,
			})
			if err != nil {
				t.Fatalf("marshal individual dismiss request: %v", err)
			}
			dismissResp := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/notifications/attention/acknowledge?profile=default&surface=bell",
				dismissBody,
			)
			if dismissResp.Code != http.StatusNoContent {
				t.Fatalf("individual dismiss status=%d body=%s", dismissResp.Code, dismissResp.Body.String())
			}

			finalResp := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/notifications/attention?profile=default",
				nil,
			)
			if finalResp.Code != http.StatusOK {
				t.Fatalf("final bell status=%d body=%s", finalResp.Code, finalResp.Body.String())
			}
			var finalBell contract.AttentionNotificationsResponse
			testutil.DecodeJSONResponse(t, finalResp, &finalBell)
			if finalBell.Total != 0 || len(finalBell.Items) != 0 {
				t.Fatalf("bell after individual dismiss = %+v, want empty", finalBell)
			}
			remainingNotices, err := db.ListMigrationNotices(ctx)
			if err != nil {
				t.Fatalf("ListMigrationNotices() after dismiss error = %v", err)
			}
			if len(remainingNotices) != 0 {
				t.Fatalf("remaining migration_notices after dismiss = %+v, want empty", remainingNotices)
			}
		})
}
