// Suite: Window-manager shared transport handlers.
// Invariants: WM-TRANSPORT-002 strict command schemas and status/body envelopes;
// WM-GO-014 workspace/client isolation; accepted commands survive client disconnection.
// Owning layer: shared HTTP/UDS core handlers. Canonical suite: this file.
// Boundary IN: strict wire decoding, path/body identity, and public error mapping.
// Boundary OUT: reducer, persistence, and topology semantics belong to internal/windowmanager.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette/corecmds"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func TestWindowManagerHandlers(t *testing.T) {
	for _, test := range []struct {
		name      string
		workspace string
		allowed   bool
	}{
		{"Should persist an accepted pin after the client disconnects", "workspace-a", true},
		{"Should refuse an unknown workspace after the client disconnects", "missing-workspace", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			repository := windowmanager.NewMemoryRepository()
			fixture := newWindowManagerHandlerFixtureWithRepository(t, repository)
			opened := performWindowManagerTestRequest(t, fixture.router, http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody("workspace-a", 0, "window.open",
					`{"window":{"id":"window-a","app":"tasks","desktop_id":"desktop-default",`+
						`"route":{"pathname":"/tasks","search":{}}}}`))
			requireWindowManagerStatus(t, opened, http.StatusOK)
			body := windowManagerTestCommandBody(test.workspace, 1, "window.pin",
				`{"window_id":"window-a","pinned":true}`)
			requestCtx, disconnect := context.WithCancel(t.Context())
			defer disconnect()
			request := httptest.NewRequestWithContext(requestCtx, http.MethodPost,
				windowManagerTestPath(test.workspace)+"/commands", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request.Body = &windowManagerDisconnectBody{ReadCloser: request.Body, disconnect: disconnect}
			response := httptest.NewRecorder()
			fixture.router.ServeHTTP(response, request)
			if !errors.Is(requestCtx.Err(), context.Canceled) {
				t.Fatal("request was not canceled after its complete body was read")
			}
			if test.allowed {
				requireWindowManagerStatus(t, response, http.StatusOK)
			} else {
				requireWindowManagerError(
					t,
					response,
					statusClientClosedRequest,
					contract.WindowManagerErrorWorkspaceNotFound,
				)
			}
			stored, err := repository.Load(t.Context(), "workspace-a")
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			for _, tab := range stored.Desktops[0].Tabs {
				if tab.ID == stored.Windows["window-a"].TabID {
					if tab.Pinned != test.allowed {
						t.Fatalf("persisted pin = %v, want %v", tab.Pinned, test.allowed)
					}
					return
				}
			}
			t.Fatal("persisted window tab is missing")
		})
	}

	// Invariant: accepted layout/client writes survive disconnects while revision CAS still rejects stale writes.
	// Owner: core HTTP/UDS mutation lifetime; canonical suite: TestWindowManagerHandlers.
	t.Run("Should detach accepted layout and client writes without bypassing CAS", func(t *testing.T) {
		t.Parallel()
		repository := &windowManagerMigrationRepositoryStub{
			Repository: windowmanager.NewMemoryRepository(),
			status:     windowmanager.MigrationStatus{State: "migrated", FromVersion: 5},
		}
		f := newWindowManagerHandlerFixtureWithRepository(t, repository)
		path := windowManagerTestPath("workspace-a")
		exported := performWindowManagerTestRequest(t, f.router, http.MethodGet, path+"/layout", "")
		requireWindowManagerStatus(t, exported, http.StatusOK)
		var document contract.WindowManagerLayoutDocument
		decodeWindowManagerTestBody(t, exported, &document)
		document.Desktops[0].Name = "After disconnect"
		body := marshalWindowManagerTestJSON(
			t,
			map[string]any{"workspace_id": "workspace-a", "expected_revision": 0, "document": document},
		)
		disconnected := func(method, path, body string) *httptest.ResponseRecorder {
			t.Helper()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Body = &windowManagerDisconnectBody{ReadCloser: r.Body, disconnect: cancel}
			response := httptest.NewRecorder()
			f.router.ServeHTTP(response, r)
			if ctx.Err() == nil {
				t.Fatal("body did not disconnect")
			}
			return response
		}
		requireWindowManagerStatus(t, disconnected(http.MethodPut, path+"/layout", body), http.StatusOK)
		requireWindowManagerError(
			t,
			disconnected(http.MethodPut, path+"/layout", body),
			statusClientClosedRequest,
			contract.WindowManagerErrorRevisionConflict,
		)
		requireWindowManagerStatus(
			t,
			disconnected(http.MethodPost, path+"/clients", `{"workspace_id":"workspace-a","client_id":"client"}`),
			http.StatusCreated,
		)
		if clients := listWindowManagerTestClients(t, f.router, "workspace-a"); len(clients.Clients) != 1 {
			t.Fatal("client not persisted")
		}
		requireWindowManagerStatus(
			t,
			disconnected(http.MethodPost, path+"/migration", `{"action":"ack"}`),
			http.StatusOK,
		)
		status, err := repository.Migration(t.Context(), "workspace-a", "", false)
		if err != nil || !status.Acknowledged {
			t.Fatalf("migration acknowledgement not applied after disconnect: %+v, %v", status, err)
		}
	})

	// Invariant: profile writes retain their version and scope guards after accepting the body.
	t.Run("Should finish accepted profile writes under a bounded lifetime", func(t *testing.T) {
		t.Parallel()
		f := newWindowManagerHandlerFixture(t)
		calledPut, calledDelete := false, false
		check := func(ctx context.Context) {
			t.Helper()
			deadline, ok := ctx.Deadline()
			if ctx.Err() != nil || !ok || time.Until(deadline) > windowManagerCommandTimeout {
				t.Error("profile mutation context is canceled or unbounded")
			}
		}
		f.handlers.Resources = stubResourceService{
			GetFn: func(ctx context.Context, _ resources.ResourceKind, _ string) (resources.RawRecord, error) {
				check(ctx)
				return resources.RawRecord{
					Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "workspace-a"},
				}, nil
			},
			PutFn: func(ctx context.Context, draft resources.RawDraft) (resources.RawRecord, error) {
				check(ctx)
				calledPut = true
				if draft.ExpectedVersion != 1 {
					t.Errorf("put version=%d", draft.ExpectedVersion)
				}
				return resources.RawRecord{}, nil
			},
			DeleteFn: func(ctx context.Context, _ resources.ResourceKind, _ string, expected int64) error {
				check(ctx)
				calledDelete = true
				if expected != 2 {
					t.Errorf("delete version=%d", expected)
				}
				return nil
			},
		}
		for _, tc := range []struct {
			method, body string
			status       int
		}{
			{http.MethodPut, `{"scope":{"kind":"workspace","id":"workspace-a"},"expected_version":1,"spec":{"version":1}}`, http.StatusOK},
			{http.MethodDelete, `{"expected_version":2}`, http.StatusNoContent},
		} {
			ctx, cancel := context.WithCancel(t.Context())
			r := httptest.NewRequestWithContext(
				ctx,
				tc.method,
				windowManagerTestPath("workspace-a")+"/layout-profiles/test",
				strings.NewReader(tc.body),
			)
			r.Header.Set("Content-Type", "application/json")
			r.Body = &windowManagerDisconnectBody{ReadCloser: r.Body, disconnect: cancel, afterRead: true}
			response := httptest.NewRecorder()
			f.router.ServeHTTP(response, r)
			if ctx.Err() == nil {
				t.Error("request did not disconnect")
			}
			cancel()
			requireWindowManagerStatus(t, response, tc.status)
		}
		if !calledPut || !calledDelete {
			t.Fatal("profile mutations not applied")
		}
	})

	t.Run("Should bound detached mutations and preserve request values", func(t *testing.T) {
		t.Parallel()
		type contextKey struct{}
		request, cancelRequest := context.WithCancel(context.WithValue(t.Context(), contextKey{}, "actor"))
		cancelRequest()
		ctx, cancel := windowManagerMutationContext(request)
		defer cancel()
		deadline, bounded := ctx.Deadline()
		if ctx.Err() != nil || !bounded || time.Until(deadline) > windowManagerCommandTimeout ||
			ctx.Value(contextKey{}) != "actor" {
			t.Fatal("mutation lifetime lost its bound or identity")
		}
	})

	t.Run("Should preview without writing, commit once, and expose revision conflicts", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)

		initial := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodGet,
			windowManagerTestPath("workspace-a"),
			"",
		)
		requireWindowManagerStatus(t, initial, http.StatusOK)
		var snapshot contract.WindowManagerSnapshot
		decodeWindowManagerTestBody(t, initial, &snapshot)
		if snapshot.WorkspaceID != "workspace-a" || snapshot.Revision != 0 || len(snapshot.Desktops) != 1 {
			t.Fatalf("initial snapshot = %+v", snapshot)
		}

		body := createDesktopCommandBody("workspace-a", 0, "desktop-second")
		preview := performWindowManagerTestRequest(
			t, fixture.router, http.MethodPost, windowManagerTestPath("workspace-a")+"/preview", body,
		)
		requireWindowManagerStatus(t, preview, http.StatusOK)
		var proposal contract.WindowManagerPreview
		decodeWindowManagerTestBody(t, preview, &proposal)
		if !proposal.Changed || proposal.Snapshot.Revision != 1 || len(proposal.Snapshot.Desktops) != 2 {
			t.Fatalf("preview = %+v", proposal)
		}

		unchanged := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodGet,
			windowManagerTestPath("workspace-a"),
			"",
		)
		requireWindowManagerStatus(t, unchanged, http.StatusOK)
		decodeWindowManagerTestBody(t, unchanged, &snapshot)
		if snapshot.Revision != 0 || len(snapshot.Desktops) != 1 {
			t.Fatalf("snapshot after preview = %+v", snapshot)
		}

		committed := performWindowManagerTestRequest(
			t, fixture.router, http.MethodPost, windowManagerTestPath("workspace-a")+"/commands", body,
		)
		requireWindowManagerStatus(t, committed, http.StatusOK)
		var result contract.WindowManagerResult
		decodeWindowManagerTestBody(t, committed, &result)
		if !result.Applied || result.Snapshot.Revision != 1 || len(result.Snapshot.Desktops) != 2 {
			t.Fatalf("command result = %+v", result)
		}

		stale := performWindowManagerTestRequest(
			t, fixture.router, http.MethodPost, windowManagerTestPath("workspace-a")+"/commands", body,
		)
		errorPayload := requireWindowManagerError(
			t, stale, http.StatusConflict, contract.WindowManagerErrorRevisionConflict,
		)
		if errorPayload.CurrentRevision == nil || *errorPayload.CurrentRevision != 1 {
			t.Fatalf("current_revision = %v", errorPayload.CurrentRevision)
		}
	})

	t.Run("Should reject unknown apps while translating retired app IDs on open", func(t *testing.T) {
		t.Parallel()
		for _, app := range []string{"unknown-window-app", "jobs"} {
			f := newWindowManagerHandlerFixture(t)
			payload := fmt.Sprintf(
				`{"window":{"id":"app-window","app":%q,"route":{"pathname":"/jobs","search":{}},"desktop_id":"desktop-default"}}`,
				app,
			)
			response := performWindowManagerTestRequest(t, f.router, http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody("workspace-a", 0, "window.open", payload))
			if app == "unknown-window-app" {
				requireWindowManagerError(t, response, http.StatusUnprocessableEntity,
					contract.WindowManagerErrorInvalidCommand)
				snapshot, err := f.manager.Snapshot(t.Context(), "workspace-a")
				if err != nil || snapshot.Revision != 0 || snapshot.Windows["app-window"].ID != "" {
					t.Fatalf("rejected app changed topology: %+v error=%v", snapshot, err)
				}
				continue
			}
			requireWindowManagerStatus(t, response, http.StatusOK)
			var result contract.WindowManagerResult
			decodeWindowManagerTestBody(t, response, &result)
			if result.Snapshot.Windows["app-window"].App != "automations" {
				t.Fatalf("retired app was not translated: %+v", result.Snapshot.Windows["app-window"])
			}
		}
	})

	t.Run("Should reject unknown, mismatched, trailing, and unsafe command input", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		valid := createDesktopCommandBody("workspace-a", 0, "desktop-second")
		cases := map[string]string{
			"unknown top-level field": strings.TrimSuffix(valid, "}") + `,"surprise":true}`,
			"mismatched payload": `{"workspace_id":"workspace-a","command_id":"layout.undo","expected_revision":0,` +
				`"actor":{"kind":"test","id":"actor"},"origin":"core-test","payload":{"desktop_id":"desktop-default"}}`,
			"unknown command":     strings.Replace(valid, `"desktop.create"`, `"desktop.unknown"`, 1),
			"trailing JSON value": valid + `{}`,
			"unsafe revision": strings.Replace(
				valid,
				`"expected_revision":0`,
				`"expected_revision":9007199254740992`,
				1,
			),
		}
		for name, body := range cases {
			t.Run("Should reject "+name, func(t *testing.T) {
				t.Parallel()
				response := performWindowManagerTestRequest(
					t, fixture.router, http.MethodPost, windowManagerTestPath("workspace-a")+"/commands", body,
				)
				requireWindowManagerError(
					t, response, http.StatusUnprocessableEntity, contract.WindowManagerErrorInvalidCommand,
				)
			})
		}
	})

	t.Run("Should open and navigate a durable route through the discriminated wire contract", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)

		opened := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			`{"workspace_id":"workspace-a","command_id":"window.open","expected_revision":0,`+
				`"actor":{"kind":"test","id":"actor"},"origin":"core-test","payload":{"window":{`+
				`"id":"window-a","app":"loops","route":{"pathname":"/loops","search":{"status":"active"}},`+
				`"desktop_id":"desktop-default","floating_rect":{"x":0.1,"y":0.1,"width":0.5,"height":0.5},`+
				`"insert_tiled":false}}}`,
		)
		requireWindowManagerStatus(t, opened, http.StatusOK)
		var result contract.WindowManagerResult
		decodeWindowManagerTestBody(t, opened, &result)
		window := result.Snapshot.Windows["window-a"]
		if window.Route.Pathname != "/loops" ||
			string(window.Route.Search["status"]) != `"active"` ||
			window.TabID == "" {
			t.Fatalf("opened window = %+v", window)
		}

		navigated := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			`{"workspace_id":"workspace-a","command_id":"window.navigate","expected_revision":1,`+
				`"actor":{"kind":"test","id":"actor"},"origin":"core-test",`+
				`"payload":{"window_id":"window-a","route":{"pathname":"/loops/detail",`+
				`"search":{"run_id":"run-123"}}}}`,
		)
		requireWindowManagerStatus(t, navigated, http.StatusOK)
		decodeWindowManagerTestBody(t, navigated, &result)
		window = result.Snapshot.Windows["window-a"]
		if !result.Applied ||
			result.Snapshot.Revision != 2 ||
			window.Route.Pathname != "/loops/detail" ||
			string(window.Route.Search["run_id"]) != `"run-123"` {
			t.Fatalf("navigate result = %+v", result)
		}

		for name, payload := range map[string]string{
			"legacy location":   `{"window_id":"window-a","location":"/legacy"}`,
			"non-object search": `{"window_id":"window-a","route":{"pathname":"/loops","search":[]}}`,
		} {
			t.Run("Should reject "+name, func(t *testing.T) {
				t.Parallel()
				response := performWindowManagerTestRequest(
					t,
					fixture.router,
					http.MethodPost,
					windowManagerTestPath("workspace-a")+"/commands",
					`{"workspace_id":"workspace-a","command_id":"window.navigate","expected_revision":2,`+
						`"actor":{"kind":"test","id":"actor"},"origin":"core-test","payload":`+payload+`}`,
				)
				requireWindowManagerError(
					t,
					response,
					http.StatusUnprocessableEntity,
					contract.WindowManagerErrorInvalidCommand,
				)
			})
		}
	})

	t.Run("Should execute the strict v3 tab command contract", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)

		for index, windowID := range []string{"window-a", "window-b"} {
			response := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody(
					"workspace-a",
					uint64(index),
					"window.open",
					fmt.Sprintf(
						`{"window":{"id":%q,"app":"tasks","route":{"pathname":%q,"search":{}},`+
							`"desktop_id":"desktop-default","floating_rect":{"x":0.1,"y":0.1,"width":0.5,"height":0.5},`+
							`"insert_tiled":false}}`,
						windowID,
						"/tasks/"+windowID,
					),
				),
			)
			requireWindowManagerStatus(t, response, http.StatusOK)
		}

		commands := []struct {
			id      string
			payload string
		}{
			{id: "window.stack.group", payload: `{"target_window_id":"window-a","window_ids":["window-b"]}`},
			{id: "window.stack.set_active", payload: `{"window_id":"window-a"}`},
			{id: "window.stack.reorder", payload: `{"window_id":"window-b","index":0}`},
			{id: "window.pin", payload: `{"window_id":"window-a","pinned":true}`},
			{
				id: "window.navigate",
				payload: `{"window_id":"window-b","mode":"push",` +
					`"route":{"pathname":"/tasks/detail","search":{"id":"123"}}}`,
			},
			{
				id: "window.navigate",
				payload: `{"window_id":"window-b","mode":"replace",` +
					`"route":{"pathname":"/tasks/replaced","search":{}}}`,
			},
			{id: "window.close", payload: `{"window_id":"window-b","minimize":false,"scope":"tab"}`},
			{id: "window.reopen", payload: `{}`},
		}
		revision := uint64(2)
		for _, command := range commands {
			response := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody("workspace-a", revision, command.id, command.payload),
			)
			requireWindowManagerStatus(t, response, http.StatusOK)
			var result contract.WindowManagerResult
			decodeWindowManagerTestBody(t, response, &result)
			if !result.Applied || result.Snapshot.Version != windowmanager.SnapshotVersion {
				t.Fatalf("%s result = %+v", command.id, result)
			}
			if command.id == "window.stack.group" && len(result.Snapshot.Desktops[0].Tabs) != 2 {
				t.Fatalf("group result = %+v, want one floating stack", result.Snapshot.Desktops[0])
			}
			revision = uint64(result.Snapshot.Revision)
		}

		var snapshot contract.WindowManagerSnapshot
		response := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodGet,
			windowManagerTestPath("workspace-a"),
			"",
		)
		requireWindowManagerStatus(t, response, http.StatusOK)
		decodeWindowManagerTestBody(t, response, &snapshot)
		if snapshot.ClosedEntryCount != 0 || len(snapshot.Windows) != 2 {
			t.Fatalf("final v3 snapshot = %+v", snapshot)
		}
	})

	t.Run("Should reject unknown fields and incompatible v3 tab command modes", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)

		strictCases := []struct {
			id      string
			payload string
		}{
			{
				id: "window.stack.group",
				payload: `{"target_window_id":"window-a","window_ids":["window-b"],` +
					`"surprise":true}`,
			},
			{id: "window.stack.reorder", payload: `{"window_id":"window-a","index":0,"surprise":true}`},
			{id: "window.stack.set_active", payload: `{"window_id":"window-a","surprise":true}`},
			{id: "window.pin", payload: `{"window_id":"window-a","pinned":true,"surprise":true}`},
			{id: "window.reopen", payload: `{"surprise":true}`},
		}
		for _, testCase := range strictCases {
			t.Run("Should reject unknown fields for "+testCase.id, func(t *testing.T) {
				t.Parallel()
				response := performWindowManagerTestRequest(
					t,
					fixture.router,
					http.MethodPost,
					windowManagerTestPath("workspace-a")+"/commands",
					windowManagerTestCommandBody("workspace-a", 0, testCase.id, testCase.payload),
				)
				requireWindowManagerError(
					t,
					response,
					http.StatusUnprocessableEntity,
					contract.WindowManagerErrorInvalidCommand,
				)
			})
		}
		opened := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			windowManagerTestCommandBody(
				"workspace-a",
				0,
				"window.open",
				`{"window":{"id":"window-a","app":"tasks","route":{"pathname":"/tasks","search":{}},`+
					`"desktop_id":"desktop-default","floating_rect":{"x":0.1,"y":0.1,"width":0.5,"height":0.5},`+
					`"insert_tiled":false}}`,
			),
		)
		requireWindowManagerStatus(t, opened, http.StatusOK)

		for name, command := range map[string]struct {
			id      string
			payload string
		}{
			"pop with route": {
				id: "window.navigate",
				payload: `{"window_id":"window-a","mode":"pop",` +
					`"route":{"pathname":"/not-allowed","search":{}}}`,
			},
			"unknown close scope": {
				id: "window.close", payload: `{"window_id":"window-a","scope":"invalid"}`,
			},
		} {
			t.Run("Should reject "+name, func(t *testing.T) {
				t.Parallel()
				response := performWindowManagerTestRequest(
					t,
					fixture.router,
					http.MethodPost,
					windowManagerTestPath("workspace-a")+"/commands",
					windowManagerTestCommandBody("workspace-a", 1, command.id, command.payload),
				)
				requireWindowManagerError(
					t,
					response,
					http.StatusUnprocessableEntity,
					contract.WindowManagerErrorInvalidCommand,
				)
			})
		}

		unsafeRevision := uint64(contract.WindowManagerMaxSafeRevision) + 1
		unsafe := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			windowManagerTestCommandBody(
				"workspace-a",
				unsafeRevision,
				"window.stack.group",
				`{"target_window_id":"window-a","window_ids":["window-b"]}`,
			),
		)
		requireWindowManagerError(
			t,
			unsafe,
			http.StatusUnprocessableEntity,
			contract.WindowManagerErrorInvalidCommand,
		)
	})

	t.Run("Should map tab topology failures to exact public codes", func(t *testing.T) {
		t.Parallel()

		for _, commandID := range []string{"window.stack.set_active", "window.stack.reorder"} {
			fixture := newWindowManagerHandlerFixture(t)
			opened := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody(
					"workspace-a",
					0,
					"window.open",
					`{"window":{"id":"window-a","app":"tasks","route":{"pathname":"/tasks","search":{}},`+
						`"desktop_id":"desktop-default","floating_rect":{"x":0.1,"y":0.1,"width":0.5,"height":0.5},`+
						`"insert_tiled":false}}`,
				),
			)
			requireWindowManagerStatus(t, opened, http.StatusOK)

			payload := `{"window_id":"window-a"}`
			if commandID == "window.stack.reorder" {
				payload = `{"window_id":"window-a","index":0}`
			}
			aliased := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/preview",
				windowManagerTestCommandBody("workspace-a", 1, commandID, payload),
			)
			requireWindowManagerStatus(t, aliased, http.StatusOK)
			var preview contract.WindowManagerPreview
			decodeWindowManagerTestBody(t, aliased, &preview)
			if len(preview.Deprecations) != 1 {
				t.Fatalf("alias deprecations = %+v", preview.Deprecations)
			}

			missingPayload := strings.Replace(payload, "window-a", "window-missing", 1)
			missing := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody("workspace-a", 1, commandID, missingPayload),
			)
			requireWindowManagerError(
				t,
				missing,
				http.StatusNotFound,
				contract.WindowManagerErrorWindowNotFound,
			)
		}

		fixture := newWindowManagerHandlerFixture(t)
		opened := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			windowManagerTestCommandBody(
				"workspace-a",
				0,
				"window.open",
				`{"window":{"id":"window-a","app":"tasks","route":{"pathname":"/tasks","search":{}},`+
					`"desktop_id":"desktop-default","floating_rect":{"x":0.1,"y":0.1,"width":0.5,"height":0.5},`+
					`"insert_tiled":false}}`,
			),
		)
		requireWindowManagerStatus(t, opened, http.StatusOK)
		pinned := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			windowManagerTestCommandBody(
				"workspace-a", 1, "window.pin", `{"window_id":"window-a","pinned":true}`,
			),
		)
		requireWindowManagerStatus(t, pinned, http.StatusOK)
		closed := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			windowManagerTestCommandBody(
				"workspace-a", 2, "window.close", `{"window_id":"window-a","minimize":false}`,
			),
		)
		requireWindowManagerError(
			t,
			closed,
			http.StatusUnprocessableEntity,
			contract.WindowManagerErrorWindowPinned,
		)
	})

	t.Run("Should serialize concurrent tab mutations through revision CAS and allow retry", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		for index, windowID := range []string{"window-a", "window-b", "window-c"} {
			opened := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody(
					"workspace-a",
					uint64(index),
					"window.open",
					fmt.Sprintf(
						`{"window":{"id":%q,"app":"tasks","route":{"pathname":%q,"search":{}},`+
							`"desktop_id":"desktop-default","floating_rect":{"x":0.1,"y":0.1,"width":0.5,"height":0.5},`+
							`"insert_tiled":false}}`,
						windowID,
						"/tasks/"+windowID,
					),
				),
			)
			requireWindowManagerStatus(t, opened, http.StatusOK)
		}

		groupBody := windowManagerTestCommandBody(
			"workspace-a",
			3,
			"window.stack.group",
			`{"target_window_id":"window-a","window_ids":["window-b"]}`,
		)
		closeBody := windowManagerTestCommandBody(
			"workspace-a",
			3,
			"window.close",
			`{"window_id":"window-c","minimize":false}`,
		)
		type raceResult struct {
			body     string
			response *httptest.ResponseRecorder
		}
		results := make(chan raceResult, 2)
		for _, body := range []string{groupBody, closeBody} {
			go func() {
				results <- raceResult{
					body: body,
					response: performWindowManagerTestRequest(
						t,
						fixture.router,
						http.MethodPost,
						windowManagerTestPath("workspace-a")+"/commands",
						body,
					),
				}
			}()
		}
		statuses := map[int]int{}
		var stale raceResult
		for range 2 {
			result := <-results
			statuses[result.response.Code]++
			if result.response.Code == http.StatusConflict {
				stale = result
				payload := requireWindowManagerError(
					t,
					result.response,
					http.StatusConflict,
					contract.WindowManagerErrorRevisionConflict,
				)
				if payload.CurrentRevision == nil || *payload.CurrentRevision != 4 {
					t.Fatalf("race current_revision = %v, want 4", payload.CurrentRevision)
				}
			}
		}
		if statuses[http.StatusOK] != 1 || statuses[http.StatusConflict] != 1 {
			t.Fatalf("race statuses = %+v, want one 200 and one 409", statuses)
		}
		retryBody := strings.Replace(stale.body, `"expected_revision":3`, `"expected_revision":4`, 1)
		retried := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			retryBody,
		)
		requireWindowManagerStatus(t, retried, http.StatusOK)
		var retriedResult contract.WindowManagerResult
		decodeWindowManagerTestBody(t, retried, &retriedResult)
		if !retriedResult.Applied || retriedResult.Snapshot.Revision != 5 {
			t.Fatalf("retried result = %+v", retriedResult)
		}
	})

	t.Run("Should require registered presentation clients and preserve workspace isolation", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)

		missingClient := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			`{"workspace_id":"workspace-a","command_id":"desktop.switch","expected_revision":0,`+
				`"actor":{"kind":"test","id":"actor"},"origin":"core-test",`+
				`"payload":{"desktop_id":"desktop-default"}}`,
		)
		requireWindowManagerError(t, missingClient, http.StatusNotFound, contract.WindowManagerErrorClientNotFound)

		registered := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/clients",
			`{"workspace_id":"workspace-a","client_id":" client-a "}`,
		)
		requireWindowManagerStatus(t, registered, http.StatusCreated)
		var client contract.WindowManagerClientView
		decodeWindowManagerTestBody(t, registered, &client)
		if client.WorkspaceID != "workspace-a" || client.ClientID != "client-a" ||
			client.PresentationRevision != 1 {
			t.Fatalf("registered client = %+v", client)
		}

		mismatch := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/clients",
			`{"workspace_id":"workspace-b","client_id":"client-b"}`,
		)
		requireWindowManagerError(
			t,
			mismatch,
			http.StatusUnprocessableEntity,
			contract.WindowManagerErrorInvalidCommand,
		)

		crossWorkspace := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodDelete,
			windowManagerTestPath("workspace-b")+"/clients/client-a",
			"",
		)
		requireWindowManagerError(t, crossWorkspace, http.StatusNotFound, contract.WindowManagerErrorClientNotFound)

		workspaceA := listWindowManagerTestClients(t, fixture.router, "workspace-a")
		workspaceB := listWindowManagerTestClients(t, fixture.router, "workspace-b")
		if len(workspaceA.Clients) != 1 || len(workspaceB.Clients) != 0 {
			t.Fatalf("client partitions: workspace-a=%+v workspace-b=%+v", workspaceA, workspaceB)
		}

		removed := performWindowManagerTestRequest(
			t, fixture.router, http.MethodDelete, windowManagerTestPath("workspace-a")+"/clients/client-a", "",
		)
		requireWindowManagerStatus(t, removed, http.StatusNoContent)
		if clients := listWindowManagerTestClients(t, fixture.router, "workspace-a"); len(clients.Clients) != 0 {
			t.Fatalf("clients after delete = %+v", clients)
		}
	})

	t.Run("Should serialize required empty arrays instead of null", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)

		snapshotResponse := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodGet,
			windowManagerTestPath("workspace-a"),
			"",
		)
		requireWindowManagerStatus(t, snapshotResponse, http.StatusOK)
		var snapshot struct {
			Desktops []struct {
				Tabs json.RawMessage `json:"tabs"`
			} `json:"desktops"`
		}
		decodeWindowManagerTestBody(t, snapshotResponse, &snapshot)
		if len(snapshot.Desktops) != 1 {
			t.Fatalf("snapshot desktops = %+v, want one", snapshot.Desktops)
		}
		// A desktop with no tabs encodes them as an empty array, never null (#1799).
		if string(snapshot.Desktops[0].Tabs) != "[]" {
			t.Fatalf("desktop tabs JSON = %s, want []", snapshot.Desktops[0].Tabs)
		}
		convertedSnapshot, err := contract.WindowManagerSnapshotFromDomain(windowmanager.Snapshot{
			WorkspaceID: "workspace-a",
			Desktops: []windowmanager.Desktop{{
				ID: "desktop-empty", Tabs: nil,
			}},
		})
		if err != nil {
			t.Fatalf("WindowManagerSnapshotFromDomain() error = %v", err)
		}
		convertedJSON, err := json.Marshal(convertedSnapshot)
		if err != nil {
			t.Fatalf("json.Marshal(converted snapshot) error = %v", err)
		}
		var converted struct {
			Desktops []struct {
				Tabs json.RawMessage `json:"tabs"`
			} `json:"desktops"`
		}
		if err := json.Unmarshal(convertedJSON, &converted); err != nil {
			t.Fatalf("json.Unmarshal(converted snapshot) error = %v", err)
		}
		if len(converted.Desktops) != 1 {
			t.Fatalf("converted snapshot desktops = %+v, want one", converted.Desktops)
		}
		if string(converted.Desktops[0].Tabs) != "[]" {
			t.Fatalf("converted desktop floating JSON = %s, want []", converted.Desktops[0].Tabs)
		}

		clientResponse := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/clients",
			`{"workspace_id":"workspace-a","client_id":"client-a"}`,
		)
		requireWindowManagerStatus(t, clientResponse, http.StatusCreated)
		var client struct {
			FocusOrder json.RawMessage `json:"focus_order"`
		}
		decodeWindowManagerTestBody(t, clientResponse, &client)
		// A fresh desktop has no window to focus (#1799): the order is an empty array, never null.
		if string(client.FocusOrder) != "[]" {
			t.Fatalf("client focus_order JSON = %s, want an array", client.FocusOrder)
		}
	})

	t.Run("Should export and validate a workspace-bound layout", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		exported := performWindowManagerTestRequest(
			t, fixture.router, http.MethodGet, windowManagerTestPath("workspace-a")+"/layout", "",
		)
		requireWindowManagerStatus(t, exported, http.StatusOK)
		var document contract.WindowManagerLayoutDocument
		decodeWindowManagerTestBody(t, exported, &document)
		if document.WorkspaceID != "workspace-a" || len(document.Desktops) != 1 {
			t.Fatalf("layout document = %+v", document)
		}

		validationBody := marshalWindowManagerTestJSON(t, contract.WindowManagerLayoutValidationRequest{
			WorkspaceID: "workspace-a", Document: document,
		})
		validated := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/layout/validate",
			validationBody,
		)
		requireWindowManagerStatus(t, validated, http.StatusOK)
		var validation contract.WindowManagerLayoutValidationResponse
		decodeWindowManagerTestBody(t, validated, &validation)
		if !validation.Valid || validation.WorkspaceID != "workspace-a" {
			t.Fatalf("layout validation = %+v", validation)
		}
	})

	t.Run(
		"Should reject empty desktops in validate and PUT layout without advancing revision then apply renamed desktop atomically",
		func(t *testing.T) {
			t.Parallel()
			fixture := newWindowManagerHandlerFixture(t)
			path := windowManagerTestPath("workspace-a")

			beforeSnap, err := fixture.manager.Snapshot(t.Context(), "workspace-a")
			if err != nil {
				t.Fatalf("Snapshot() error = %v", err)
			}
			exported := performWindowManagerTestRequest(t, fixture.router, http.MethodGet, path+"/layout", "")
			requireWindowManagerStatus(t, exported, http.StatusOK)
			var baseDoc contract.WindowManagerLayoutDocument
			decodeWindowManagerTestBody(t, exported, &baseDoc)

			invalidDoc := baseDoc
			invalidDoc.Desktops = []contract.WindowManagerDesktop{}
			invalidValidate := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				path+"/layout/validate",
				marshalWindowManagerTestJSON(t, contract.WindowManagerLayoutValidationRequest{
					WorkspaceID: "workspace-a", Document: invalidDoc,
				}),
			)
			requireWindowManagerStatus(t, invalidValidate, http.StatusOK)
			var invalidResult contract.WindowManagerLayoutValidationResponse
			decodeWindowManagerTestBody(t, invalidValidate, &invalidResult)
			if invalidResult.Valid || len(invalidResult.Diagnostics) == 0 {
				t.Fatalf("invalid validate = %+v, want valid=false with diagnostics", invalidResult)
			}

			invalidApply := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPut,
				path+"/layout",
				marshalWindowManagerTestJSON(t, map[string]any{
					"workspace_id":      "workspace-a",
					"expected_revision": beforeSnap.Revision,
					"document":          invalidDoc,
				}),
			)
			requireWindowManagerError(
				t,
				invalidApply,
				http.StatusUnprocessableEntity,
				contract.WindowManagerErrorInvalidTopology,
			)
			unchanged, err := fixture.manager.Snapshot(t.Context(), "workspace-a")
			if err != nil || unchanged.Revision != beforeSnap.Revision {
				t.Fatalf(
					"revision after rejected layout = %d (err=%v), want unchanged %d",
					unchanged.Revision,
					err,
					beforeSnap.Revision,
				)
			}

			validDoc := baseDoc
			validDoc.Desktops = append([]contract.WindowManagerDesktop(nil), baseDoc.Desktops...)
			validDoc.Desktops[0].Name = "Applied layout"
			validValidate := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPost,
				path+"/layout/validate",
				marshalWindowManagerTestJSON(t, contract.WindowManagerLayoutValidationRequest{
					WorkspaceID: "workspace-a", Document: validDoc,
				}),
			)
			requireWindowManagerStatus(t, validValidate, http.StatusOK)
			var validResult contract.WindowManagerLayoutValidationResponse
			decodeWindowManagerTestBody(t, validValidate, &validResult)
			if !validResult.Valid {
				t.Fatalf("valid validate = %+v, want valid=true", validResult)
			}

			applied := performWindowManagerTestRequest(
				t,
				fixture.router,
				http.MethodPut,
				path+"/layout",
				marshalWindowManagerTestJSON(t, map[string]any{
					"workspace_id":      "workspace-a",
					"expected_revision": beforeSnap.Revision,
					"document":          validDoc,
				}),
			)
			requireWindowManagerStatus(t, applied, http.StatusOK)
			var applyResult contract.WindowManagerResult
			decodeWindowManagerTestBody(t, applied, &applyResult)
			if !applyResult.Applied || uint64(applyResult.Snapshot.Revision) != uint64(beforeSnap.Revision)+1 ||
				len(applyResult.Snapshot.Desktops) == 0 || applyResult.Snapshot.Desktops[0].Name != "Applied layout" {
				t.Fatalf("apply result = %+v, want applied revision+1 and Applied layout", applyResult)
			}
		},
	)

	// Invariant: the shared validate response returns only valid canonical input, never live routes.
	for _, version := range []uint32{5, 6} {
		t.Run(
			fmt.Sprintf("Should return a canonical document only for valid v%d layout input", version),
			func(t *testing.T) {
				t.Parallel()
				fixture := newWindowManagerHandlerFixture(t)
				path := windowManagerTestPath("workspace-a")
				opened := performWindowManagerTestRequest(t, fixture.router, http.MethodPost, path+"/commands",
					windowManagerTestCommandBody("workspace-a", 0, "window.open",
						`{"window":{"id":"window-a","app":"tasks","desktop_id":"desktop-default",`+
							`"route":{"pathname":"/live","search":{}}}}`))
				requireWindowManagerStatus(t, opened, http.StatusOK)
				desktop := `{"id":"saved","name":"Saved","order":0,"groups":[],"floating":["window-a"],"floating_stacks":[]}`
				binding := `"placement":"floating"`
				if version == 6 {
					binding = `"tab_id":"tab-a"`
					desktop = `{"id":"saved","name":"Saved","order":0,"active_tab_id":"tab-a",` +
						`"tabs":[{"id":"tab-a","pinned":false,"root":{"id":"leaf-a","kind":"leaf","window_id":"window-a"}}]}`
				}
				document := fmt.Sprintf(`{"version":%d,"workspace_id":"workspace-a","desktops":[%s],
				"windows":{"window-a":{"id":"window-a","app":"tasks","desktop_id":"saved",%s,
				"route":{"pathname":"/imported","search":{"source":"file"}},
				"nav_stack":[{"pathname":"/import-history","search":{"source":"file"}}]}},"overrides":{}}`, version, desktop, binding)
				validated := performWindowManagerTestRequest(
					t,
					fixture.router,
					http.MethodPost,
					path+"/layout/validate",
					`{"workspace_id":"workspace-a","document":`+document+`}`,
				)
				requireWindowManagerStatus(t, validated, http.StatusOK)
				var validation contract.WindowManagerLayoutValidationResponse
				decodeWindowManagerTestBody(t, validated, &validation)
				if !validation.Valid || validation.Document == nil || validation.Document.Version != 6 {
					t.Fatalf("validation=%+v", validation)
				}
				window := validation.Document.Windows["window-a"]
				if window.Route.Pathname != "/imported" || string(window.Route.Search["source"]) != `"file"` ||
					len(window.NavStack) != 1 || window.NavStack[0].Pathname != "/import-history" ||
					string(window.NavStack[0].Search["source"]) != `"file"` {
					t.Fatalf("converted window=%+v", window)
				}
				validation.Document.Version = 99
				rejected := performWindowManagerTestRequest(t, fixture.router, http.MethodPost, path+"/layout/validate",
					marshalWindowManagerTestJSON(t, contract.WindowManagerLayoutValidationRequest{
						WorkspaceID: "workspace-a", Document: *validation.Document,
					}))
				requireWindowManagerStatus(t, rejected, http.StatusOK)
				var invalid map[string]json.RawMessage
				decodeWindowManagerTestBody(t, rejected, &invalid)
				if string(invalid["valid"]) != "false" || invalid["document"] != nil ||
					len(invalid["diagnostics"]) == 0 {
					t.Fatalf("invalid response=%s", rejected.Body.String())
				}
			},
		)
	}
	t.Run("Should accept retired override values before strict layout request decoding", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		path := windowManagerTestPath("workspace-a")
		exported := performWindowManagerTestRequest(t, fixture.router, http.MethodGet, path+"/layout", "")
		requireWindowManagerStatus(t, exported, http.StatusOK)
		var document map[string]json.RawMessage
		decodeWindowManagerTestBody(t, exported, &document)
		document["overrides"] = json.RawMessage(`{"focus_wrap":true,"new_window_policy":"floating",` +
			`"raise_on_focus":0,"drag_away_policy":false,"group_move_modifier":[],` +
			`"snap":{"edge_band":"ignored","repeat_ratios":42},"bindings":{"top_center":false}}`)
		body := marshalWindowManagerTestJSON(t, map[string]any{
			"workspace_id": "workspace-a", "expected_revision": 0, "document": document,
		})
		replaced := performWindowManagerTestRequest(t, fixture.router, http.MethodPut, path+"/layout", body)
		requireWindowManagerStatus(t, replaced, http.StatusOK)
		var result contract.WindowManagerResult
		decodeWindowManagerTestBody(t, replaced, &result)
		if result.Snapshot.Overrides.FocusWrap == nil || !*result.Snapshot.Overrides.FocusWrap ||
			result.Snapshot.Overrides.NewWindowPolicy == nil ||
			*result.Snapshot.Overrides.NewWindowPolicy != windowmanager.NewWindowTab {
			t.Fatalf("kept overrides were lost: %+v", result.Snapshot.Overrides)
		}
		encoded := marshalWindowManagerTestJSON(t, result.Snapshot.Overrides)
		if encoded != `{"new_window_policy":"tab","focus_wrap":true}` {
			t.Fatalf("effective overrides = %s", encoded)
		}
		document["overrides"] = json.RawMessage(`{"raise_on_focus":false,"drag_away_policy":"",` +
			`"group_move_modifier":"","snap":null,"bindings":null}`)
		validated := performWindowManagerTestRequest(t, fixture.router, http.MethodPost, path+"/layout/validate",
			marshalWindowManagerTestJSON(t, map[string]any{"workspace_id": "workspace-a", "document": document}))
		requireWindowManagerStatus(t, validated, http.StatusOK)
		var validation contract.WindowManagerLayoutValidationResponse
		decodeWindowManagerTestBody(t, validated, &validation)
		if !validation.Valid {
			t.Fatalf("v0.6 zero values rejected: %+v", validation)
		}
		document["overrides"] = json.RawMessage(`{"snap":{"unknown":true}}`)
		rejected := performWindowManagerTestRequest(t, fixture.router, http.MethodPost, path+"/layout/validate",
			marshalWindowManagerTestJSON(t, map[string]any{"workspace_id": "workspace-a", "document": document}))
		requireWindowManagerError(
			t,
			rejected,
			http.StatusUnprocessableEntity,
			contract.WindowManagerErrorInvalidCommand,
		)
	})

	t.Run("Should hand the resolved profile to the window-manager provider", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		path := windowManagerTestPath("workspace-a")

		// Named profile: the provider is asked for the resolved id, not the name.
		response := performWindowManagerTestRequest(t, fixture.router, http.MethodGet, path+"?profile=marketing", "")
		if response.Code != http.StatusOK {
			t.Fatalf("GET ?profile=marketing status = %d; body=%s", response.Code, response.Body.String())
		}
		// Omitted profile: the boundary resolves `default` rather than reading unscoped.
		response = performWindowManagerTestRequest(t, fixture.router, http.MethodGet, path, "")
		if response.Code != http.StatusOK {
			t.Fatalf("GET (no profile) status = %d; body=%s", response.Code, response.Body.String())
		}
		if got := fixture.providers.requestedProfiles(); !slices.Equal(
			got, []string{"profile-marketing", store.DefaultProfileID},
		) {
			t.Fatalf("requested profiles = %v, want [profile-marketing %s]", got, store.DefaultProfileID)
		}
	})

	t.Run("Should refuse an all-profiles view of one profile's desktops", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		response := performWindowManagerTestRequest(
			t, fixture.router, http.MethodGet,
			windowManagerTestPath("workspace-a")+"?all_profiles=true", "",
		)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("GET ?all_profiles=true status = %d; body=%s", response.Code, response.Body.String())
		}
		if !strings.Contains(response.Body.String(), "profile_selection_conflict") {
			t.Fatalf("GET ?all_profiles=true body = %s, want profile_selection_conflict", response.Body.String())
		}
		if got := fixture.providers.requestedProfiles(); len(got) != 0 {
			t.Fatalf("requested profiles = %v, want none for a refused read", got)
		}
	})

	t.Run("Should claim a client id through one atomic registration", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		body := `{"workspace_id":"workspace-a","client_id":"client:web","kind":"browser",` +
			`"context":{"workspace_trusted":true}}`
		response := performWindowManagerTestRequest(
			t, fixture.router, http.MethodPost,
			windowManagerTestPath("workspace-a")+"/clients?profile=marketing", body,
		)
		if response.Code != http.StatusCreated {
			t.Fatalf("POST /clients status = %d; body=%s", response.Code, response.Body.String())
		}
		// One call carries the whole claim: the transport never retires and registers
		// as two operations that another registration could interleave with.
		want := []claimedWindowManagerClient{
			{workspaceID: "workspace-a", clientID: "client:web", profileID: "profile-marketing"},
		}
		if got := fixture.providers.claimedClients(); !slices.Equal(got, want) {
			t.Fatalf("claimed clients = %+v, want %+v", got, want)
		}
		if got := fixture.providers.requestedProfiles(); len(got) != 0 {
			t.Fatalf("requested profiles = %v, want the claim to resolve its own runtime", got)
		}
	})

	t.Run("Should expose only global and route-workspace layout profiles", func(t *testing.T) {
		t.Parallel()
		fixture := newWindowManagerHandlerFixture(t)
		now := time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC)
		records := map[string]resources.RawRecord{
			"global-profile": {
				Kind: windowmanager.WindowLayoutResourceKind, ID: "global-profile", Version: 1,
				Scope:    resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				SpecJSON: []byte(`{"version":1}`), CreatedAt: now, UpdatedAt: now,
			},
			"workspace-a-profile": {
				Kind: windowmanager.WindowLayoutResourceKind, ID: "workspace-a-profile", Version: 2,
				Scope:    resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "workspace-a"},
				SpecJSON: []byte(`{"version":1}`), CreatedAt: now, UpdatedAt: now,
			},
			"workspace-b-profile": {
				Kind: windowmanager.WindowLayoutResourceKind, ID: "workspace-b-profile", Version: 3,
				Scope:    resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "workspace-b"},
				SpecJSON: []byte(`{"version":1}`), CreatedAt: now, UpdatedAt: now,
			},
		}
		putCalled := false
		fixture.handlers.Resources = stubResourceService{
			ListFn: func(_ context.Context, filter resources.ResourceFilter) ([]resources.RawRecord, error) {
				if filter.Kind != windowmanager.WindowLayoutResourceKind || filter.Scope == nil {
					t.Fatalf("layout-profile filter = %+v", filter)
				}
				if filter.Scope.Kind == resources.ResourceScopeKindUser {
					return []resources.RawRecord{records["global-profile"]}, nil
				}
				if filter.Scope.ID == "workspace-a" {
					return []resources.RawRecord{records["workspace-a-profile"]}, nil
				}
				return []resources.RawRecord{records["workspace-b-profile"]}, nil
			},
			GetFn: func(_ context.Context, _ resources.ResourceKind, id string) (resources.RawRecord, error) {
				record, ok := records[id]
				if !ok {
					return resources.RawRecord{}, resources.ErrNotFound
				}
				return record, nil
			},
			PutFn: func(_ context.Context, _ resources.RawDraft) (resources.RawRecord, error) {
				putCalled = true
				return resources.RawRecord{}, nil
			},
		}

		listed := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodGet,
			windowManagerTestPath("workspace-a")+"/layout-profiles",
			"",
		)
		requireWindowManagerStatus(t, listed, http.StatusOK)
		var payload contract.ResourcesResponse
		decodeWindowManagerTestBody(t, listed, &payload)
		if len(payload.Records) != 2 ||
			payload.Records[0].ID != "global-profile" ||
			payload.Records[1].ID != "workspace-a-profile" {
			t.Fatalf("visible layout profiles = %+v", payload.Records)
		}

		foreignPut := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodPut,
			windowManagerTestPath("workspace-a")+"/layout-profiles/foreign-profile",
			`{"scope":{"kind":"workspace","id":"workspace-b"},"expected_version":0,"spec":{"version":1}}`,
		)
		requireWindowManagerStatus(t, foreignPut, http.StatusForbidden)
		if putCalled {
			t.Fatal("foreign workspace profile reached ResourceService.Put")
		}

		foreignDelete := performWindowManagerTestRequest(
			t,
			fixture.router,
			http.MethodDelete,
			windowManagerTestPath("workspace-a")+"/layout-profiles/workspace-b-profile",
			`{"expected_version":3}`,
		)
		requireWindowManagerStatus(t, foreignDelete, http.StatusNotFound)
	})

	t.Run("Should map stream lifecycle failures to stable structured errors", func(t *testing.T) {
		t.Parallel()
		status, payload := windowManagerErrorPayload("workspace-a", windowmanager.ErrSlowConsumer)
		if status != http.StatusConflict || payload.Code != contract.WindowManagerErrorSlowConsumer {
			t.Fatalf("slow-consumer error = status %d payload %+v", status, payload)
		}
		status, payload = windowManagerErrorPayload(
			"workspace-a",
			windowmanager.ErrPresentationRevisionExhausted,
		)
		if status != http.StatusServiceUnavailable ||
			payload.Code != contract.WindowManagerErrorUnavailable {
			t.Fatalf("presentation-revision error = status %d payload %+v", status, payload)
		}
		status, payload = windowManagerErrorPayload("workspace-a", &windowmanager.SnapshotVersionError{Version: 7})
		if status != http.StatusServiceUnavailable || payload.Code != contract.WindowManagerErrorUnavailable ||
			len(payload.Diagnostics) != 1 || payload.Diagnostics[0].Path != "version" {
			t.Fatalf("future snapshot error = status %d payload %+v", status, payload)
		}

		status, payload = windowManagerErrorPayload("workspace-a", &windowmanager.SnapshotQuotaError{
			Cause: errors.New("client state key quota exceeded"),
		})
		if status != http.StatusServiceUnavailable || payload.Code != contract.WindowManagerErrorUnavailable ||
			len(payload.Diagnostics) != 1 || payload.Diagnostics[0].Code != "snapshot_key_quota" ||
			!strings.Contains(payload.Diagnostics[0].Message, "key quota exceeded") {
			t.Fatalf("quota error = status %d payload %+v", status, payload)
		}

		if !isExpectedWindowManagerSocketError(net.ErrClosed) {
			t.Fatal("net.ErrClosed was classified as an unexpected socket failure")
		}
	})
}

type windowManagerDisconnectBody struct {
	io.ReadCloser
	disconnect context.CancelFunc
	afterRead  bool
}

func (body *windowManagerDisconnectBody) Read(buffer []byte) (int, error) {
	count, err := body.ReadCloser.Read(buffer)
	if errors.Is(err, io.EOF) || (body.afterRead && count > 0) {
		body.disconnect()
	}
	return count, err
}

type windowManagerHandlerFixture struct {
	router    *gin.Engine
	handlers  *BaseHandlers
	manager   *windowmanager.Manager
	providers *singleProfileWindowManagers
}

func newWindowManagerHandlerFixture(t *testing.T) windowManagerHandlerFixture {
	t.Helper()
	return newWindowManagerHandlerFixtureWithRepository(t, windowmanager.NewMemoryRepository())
}

func newWindowManagerHandlerFixtureWithRepository(
	t *testing.T,
	repository windowmanager.Repository,
) windowManagerHandlerFixture {
	t.Helper()
	var sequence atomic.Int64
	// Placement-policy defaults belong to the windowmanager suite.
	config := windowmanager.DefaultConfig()
	manager, err := windowmanager.NewService(
		repository,
		windowmanager.NewMemoryWorkspaceResolver("workspace-a", "workspace-b"),
		nil,
		config,
		windowmanager.WithRegisteredApps(corecmds.RegisteredApp),
		windowmanager.WithClock(func() time.Time { return time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC) }),
		windowmanager.WithIDGenerator(func(kind string) (string, error) {
			return fmt.Sprintf("%s-%03d", kind, sequence.Add(1)), nil
		}),
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	providers := &singleProfileWindowManagers{manager: manager}
	handlers := NewBaseHandlers(&BaseHandlerConfig{
		WindowManager: providers,
		Profiles:      windowManagerProfileServiceStub{},
	})
	router := gin.New()
	registerWindowManagerTestRoutes(router, handlers)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Second)
		defer cancel()
		if shutdownErr := handlers.ShutdownWindowManagerStreams(ctx); shutdownErr != nil {
			t.Errorf("ShutdownWindowManagerStreams() error = %v", shutdownErr)
		}
		if closeErr := manager.Close(); closeErr != nil {
			t.Errorf("Manager.Close() error = %v", closeErr)
		}
	})
	return windowManagerHandlerFixture{
		router: router, handlers: handlers, manager: manager, providers: providers,
	}
}

func registerWindowManagerTestRoutes(router gin.IRouter, handlers *BaseHandlers) {
	manager := router.Group("/api/workspaces/:workspace_id/window-manager")
	manager.GET("", handlers.GetWindowManagerSnapshot)
	manager.GET("/migration", handlers.GetWindowManagerMigration)
	manager.POST("/migration", handlers.UpdateWindowManagerMigration)
	manager.POST("/preview", handlers.PreviewWindowManagerCommand)
	manager.POST("/commands", handlers.ExecuteWindowManagerCommand)
	manager.GET("/clients", handlers.ListWindowManagerClients)
	manager.POST("/clients", handlers.RegisterWindowManagerClient)
	manager.DELETE("/clients/:client_id", handlers.UnregisterWindowManagerClient)
	manager.GET("/layout", handlers.ExportWindowManagerLayout)
	manager.POST("/layout/validate", handlers.ValidateWindowManagerLayout)
	manager.PUT("/layout", handlers.ReplaceWindowManagerLayout)
	manager.GET("/layout-profiles", handlers.ListWindowManagerLayoutProfiles)
	manager.PUT("/layout-profiles/:profile_id", handlers.PutWindowManagerLayoutProfile)
	manager.DELETE("/layout-profiles/:profile_id", handlers.DeleteWindowManagerLayoutProfile)
	manager.GET("/stream", handlers.StreamWindowManager)
}

func windowManagerTestPath(workspaceID string) string {
	return "/api/workspaces/" + workspaceID + "/window-manager"
}

func createDesktopCommandBody(workspaceID string, revision uint64, desktopID string) string {
	return fmt.Sprintf(
		`{"workspace_id":%q,"command_id":"desktop.create","expected_revision":%d,`+
			`"actor":{"kind":"test","id":"actor"},"origin":"core-test",`+
			`"payload":{"desktop_id":%q,"name":"Second"}}`,
		workspaceID,
		revision,
		desktopID,
	)
}

func windowManagerTestCommandBody(workspaceID string, revision uint64, commandID string, payload string) string {
	return fmt.Sprintf(
		`{"workspace_id":%q,"command_id":%q,"expected_revision":%d,`+
			`"actor":{"kind":"test","id":"actor"},"origin":"core-test","payload":%s}`,
		workspaceID,
		commandID,
		revision,
		payload,
	)
}

func performWindowManagerTestRequest(
	t *testing.T,
	router http.Handler,
	method string,
	path string,
	body string,
) *httptest.ResponseRecorder {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequestWithContext() error = %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func requireWindowManagerStatus(t *testing.T, response *httptest.ResponseRecorder, want int) {
	t.Helper()
	if response.Code != want {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, want, response.Body.String())
	}
}

func requireWindowManagerError(
	t *testing.T,
	response *httptest.ResponseRecorder,
	status int,
	code contract.WindowManagerErrorCode,
) contract.WindowManagerErrorPayload {
	t.Helper()
	requireWindowManagerStatus(t, response, status)
	var payload contract.WindowManagerErrorPayload
	decodeWindowManagerTestBody(t, response, &payload)
	if payload.Code != code || payload.Error != string(code) {
		t.Fatalf("error payload = %+v, want code %q", payload, code)
	}
	return payload
}

func decodeWindowManagerTestBody(t *testing.T, response *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
		t.Fatalf("decode response body %q: %v", response.Body.String(), err)
	}
}

func TestWindowManagerRegistrationContext(t *testing.T) {
	t.Parallel()
	t.Run("Should clone global shortcuts into the registration context", func(t *testing.T) {
		t.Parallel()
		input := contract.WindowManagerClientContextInput{
			ScopeGlobal: true,
			GlobalShortcuts: []windowmanager.GlobalShortcutRegistration{{
				CommandID:     windowmanager.DefaultGlobalSummonCommandID,
				IntendedChord: windowmanager.DefaultGlobalSummonChord,
				Status:        windowmanager.GlobalShortcutRegistered,
			}},
		}
		got := windowManagerRegistrationContext(input)
		if !got.ScopeGlobal || len(got.GlobalShortcuts) != 1 ||
			got.GlobalShortcuts[0].CommandID != windowmanager.DefaultGlobalSummonCommandID ||
			got.GlobalShortcuts[0].IntendedChord != windowmanager.DefaultGlobalSummonChord {
			t.Fatalf("registration context = %#v, want cloned global shortcuts", got)
		}
		input.GlobalShortcuts[0].IntendedChord = "mutated"
		if got.GlobalShortcuts[0].IntendedChord != windowmanager.DefaultGlobalSummonChord {
			t.Fatal("registration context aliased the caller shortcut slice")
		}
	})
}

func marshalWindowManagerTestJSON(t *testing.T, value any) string {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return string(payload)
}

func listWindowManagerTestClients(
	t *testing.T,
	router http.Handler,
	workspaceID string,
) contract.WindowManagerClientsResponse {
	t.Helper()
	response := performWindowManagerTestRequest(
		t, router, http.MethodGet, windowManagerTestPath(workspaceID)+"/clients", "",
	)
	requireWindowManagerStatus(t, response, http.StatusOK)
	var clients contract.WindowManagerClientsResponse
	decodeWindowManagerTestBody(t, response, &clients)
	return clients
}

// singleProfileWindowManagers serves one manager for every profile and records the
// profile each request asked for.
//
// The partition itself is the daemon repository suite's subject; what the transport
// owes is that the profile it resolved is the one it hands the provider — recording
// it is the only way that can be asserted rather than assumed.
type singleProfileWindowManagers struct {
	manager WindowManagerService

	mu       sync.Mutex
	profiles []string
	claims   []claimedWindowManagerClient
}

type claimedWindowManagerClient struct {
	workspaceID string
	clientID    string
	profileID   string
}

func (s *singleProfileWindowManagers) WindowManagerFor(profileID string) (WindowManagerService, error) {
	s.mu.Lock()
	s.profiles = append(s.profiles, profileID)
	s.mu.Unlock()
	return s.manager, nil
}

func (s *singleProfileWindowManagers) ClaimClient(
	ctx context.Context,
	profileID string,
	registration windowmanager.ClientRegistration,
) (windowmanager.ClientView, error) {
	s.mu.Lock()
	s.claims = append(s.claims, claimedWindowManagerClient{
		workspaceID: string(registration.WorkspaceID),
		clientID:    string(registration.ClientID),
		profileID:   profileID,
	})
	s.mu.Unlock()
	return s.manager.RegisterClient(ctx, registration)
}

func (s *singleProfileWindowManagers) requestedProfiles() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.profiles...)
}

func (s *singleProfileWindowManagers) claimedClients() []claimedWindowManagerClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]claimedWindowManagerClient(nil), s.claims...)
}

// windowManagerProfileServiceStub resolves the one named profile these transport
// tests use, so the handler performs a real name → id resolution instead of the
// unavailable-service shortcut.
type windowManagerProfileServiceStub struct {
	ProfileService
}

func (windowManagerProfileServiceStub) Resolve(
	_ context.Context,
	in profilepkg.ResolveInput,
) (profilepkg.Resolution, error) {
	if in.Flag == "marketing" {
		return profilepkg.Resolution{
			Profile: profilepkg.Profile{
				ID: "profile-marketing", Name: "marketing", State: profilepkg.StateActive,
			},
			Source: profilepkg.ResolutionSourceFlag,
		}, nil
	}
	return profilepkg.Resolution{
		Profile: profilepkg.Profile{
			ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive,
		},
		Source: profilepkg.ResolutionSourceDefault,
	}, nil
}

func TestWindowManagerTabsCompatibility(t *testing.T) {
	for _, network := range []string{"tcp", "unix"} {
		t.Run("Should stream migration acknowledgements and retry failures over "+network, func(t *testing.T) {
			t.Parallel()
			repository := &windowManagerMigrationRepositoryStub{
				Repository: windowmanager.NewMemoryRepository(),
				status: windowmanager.MigrationStatus{
					State: "failed", FromVersion: 5,
					At:    time.Date(2026, time.November, 13, 0, 0, 0, 0, time.UTC),
					Error: &windowmanager.Diagnostic{Code: "migration.conversion_failed", Message: "original failure"},
				},
			}
			f := newWindowManagerHandlerFixtureWithRepository(t, repository)
			server := httptest.NewUnstartedServer(f.router)
			if network == "unix" {
				if err := server.Listener.Close(); err != nil {
					t.Fatal(err)
				}
				// The full test name in t.TempDir can exceed the Darwin socket limit.
				socketDir, err := os.MkdirTemp("", "wm-")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.RemoveAll(socketDir); err != nil {
						t.Errorf("remove socket directory: %v", err)
					}
				})
				var listenConfig net.ListenConfig
				listener, err := listenConfig.Listen(t.Context(), "unix", filepath.Join(socketDir, "s"))
				if err != nil {
					t.Fatal(err)
				}
				server.Listener = listener
			}
			server.Start()
			t.Cleanup(server.Close)
			dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, network, server.Listener.Addr().String())
			}
			transport := &http.Transport{DialContext: dial}
			t.Cleanup(transport.CloseIdleConnections)
			client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
			dialer := websocket.Dialer{NetDialContext: dial, HandshakeTimeout: 2 * time.Second}
			path := windowManagerTestPath("workspace-a")
			readSnapshot := func(connection *websocket.Conn) contract.WindowManagerSnapshotFrame {
				t.Helper()
				if err := connection.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
					t.Fatal(err)
				}
				var frame contract.WindowManagerSnapshotFrame
				if err := connection.ReadJSON(&frame); err != nil {
					t.Fatal(err)
				}
				if frame.Type != contract.WindowManagerFrameSnapshot ||
					frame.WorkspaceID != "workspace-a" || frame.Revision != 0 {
					t.Fatalf("migration frame = %+v", frame)
				}
				return frame
			}
			connections := []*websocket.Conn{}
			for range 2 {
				connection, response, err := dialer.DialContext(t.Context(), "ws://window-manager"+path+"/stream", nil)
				if err != nil {
					closeWindowManagerDialResponse(t, response)
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := connection.Close(); err != nil {
						t.Error(err)
					}
				})
				initial := readSnapshot(connection)
				if initial.Snapshot.Migration == nil || initial.Snapshot.Migration.State != "failed" {
					t.Fatalf("initial migration = %+v", initial.Snapshot.Migration)
				}
				connections = append(connections, connection)
			}
			for _, action := range []string{"ack", "retry"} {
				request, err := http.NewRequestWithContext(
					t.Context(), http.MethodPost, "http://window-manager"+path+"/migration",
					strings.NewReader(fmt.Sprintf(`{"action":%q}`, action)),
				)
				if err != nil {
					t.Fatal(err)
				}
				request.Header.Set("Content-Type", "application/json")
				response, err := client.Do(request)
				if err != nil {
					t.Fatal(err)
				}
				var status windowmanager.MigrationStatus
				decodeErr := json.NewDecoder(response.Body).Decode(&status)
				closeErr := response.Body.Close()
				if response.StatusCode != http.StatusOK || decodeErr != nil || closeErr != nil ||
					status.State != "failed" || status.Acknowledged != (action == "ack") {
					t.Fatalf("%s status=%d body=%+v decode=%v close=%v",
						action, response.StatusCode, status, decodeErr, closeErr)
				}
				for _, connection := range connections {
					frame := readSnapshot(connection)
					if action == "ack" {
						if frame.Snapshot.Migration != nil {
							t.Fatalf("ack snapshot migration = %+v", frame.Snapshot.Migration)
						}
					} else if !reflect.DeepEqual(frame.Snapshot.Migration, &status) ||
						status.Error == nil || status.Error.Message != "retry failure" {
						t.Fatalf("retry snapshot migration=%+v, response=%+v", frame.Snapshot.Migration, status)
					}
				}
			}
		})
	}

	t.Run("Should expose migration status and validate acknowledgement actions", func(t *testing.T) {
		t.Parallel()
		f := newWindowManagerHandlerFixture(t)
		path := windowManagerTestPath("workspace-a") + "/migration"
		for _, request := range []struct{ method, body string }{{http.MethodGet, ""}, {http.MethodPost, `{"action":"ack"}`}} {
			response := performWindowManagerTestRequest(t, f.router, request.method, path, request.body)
			requireWindowManagerStatus(t, response, http.StatusOK)
			var status windowmanager.MigrationStatus
			decodeWindowManagerTestBody(t, response, &status)
			if status.State != "none" {
				t.Fatalf("migration status = %+v", status)
			}
		}
		response := performWindowManagerTestRequest(t, f.router, http.MethodPost, path, `{"action":"discard"}`)
		requireWindowManagerError(
			t,
			response,
			http.StatusUnprocessableEntity,
			contract.WindowManagerErrorInvalidCommand,
		)
	})

	t.Run("Should split at member and root edges and unsplit over HTTP (IT-008)", func(t *testing.T) {
		t.Parallel()
		f := newWindowManagerHandlerFixture(t)
		revision := uint64(0)
		execute := func(id, payload string) contract.WindowManagerResult {
			t.Helper()
			r := performWindowManagerTestRequest(
				t,
				f.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody("workspace-a", revision, id, payload),
			)
			requireWindowManagerStatus(t, r, http.StatusOK)
			var result contract.WindowManagerResult
			decodeWindowManagerTestBody(t, r, &result)
			revision = uint64(result.Snapshot.Revision)
			return result
		}
		sourceTabs := make(map[string]windowmanager.TabID)
		for _, id := range []string{"a", "b", "c"} {
			opened := execute(
				"window.open",
				fmt.Sprintf(
					`{"window":{"id":%q,"app":"settings","route":{"pathname":"/settings","search":{}},"desktop_id":"desktop-default"}}`,
					id,
				),
			)
			sourceTabs[id] = opened.Snapshot.Windows[id].TabID
		}
		assertMoveChanges := func(result contract.WindowManagerResult, window string, from, to windowmanager.TabID) {
			t.Helper()
			wantTabs := []windowmanager.TabID{from, to}
			slices.Sort(wantTabs)
			if !slices.Equal(result.Changes.DesktopIDs, []windowmanager.DesktopID{"desktop-default"}) ||
				!slices.Equal(result.Changes.WindowIDs, []windowmanager.WindowID{windowmanager.WindowID(window)}) ||
				!slices.Equal(result.Changes.TabIDs, wantTabs) {
				t.Fatalf(
					"move %s changes=%+v, want its desktop, window and source/destination tabs %v",
					window,
					result.Changes,
					wantTabs,
				)
			}
		}
		assertSplitNodeChanges := func(result contract.WindowManagerResult, target windowmanager.TabID) {
			t.Helper()
			tabs := result.Snapshot.Desktops[0].Tabs
			index := slices.IndexFunc(
				tabs,
				func(candidate contract.WindowManagerTab) bool { return candidate.ID == target },
			)
			if index < 0 {
				t.Fatalf("split target tab %s missing from snapshot", target)
			}
			root := tabs[index].Root
			if root.Kind != windowmanager.NodeKindSplit ||
				!slices.Equal(result.Changes.NodeIDs, []windowmanager.NodeID{root.ID}) {
				t.Fatalf("split tab %s root=%+v changes=%+v", target, root, result.Changes)
			}
		}
		r := execute(
			"window.move",
			`{"window_id":"b","destination_desktop_id":"desktop-default","target_window_id":"a","placement":"right"}`,
		)
		tab := r.Snapshot.Windows["a"].TabID
		assertMoveChanges(r, "b", sourceTabs["b"], tab)
		assertSplitNodeChanges(r, tab)
		if len(r.Changes.TabSplit) != 1 || r.Changes.TabSplit[0] != tab || r.Snapshot.Windows["b"].TabID != tab {
			t.Fatalf("member split=%+v", r)
		}
		r = execute(
			"window.move",
			fmt.Sprintf(
				`{"window_id":"c","destination_desktop_id":"desktop-default","target_tab_id":%q,"placement":"top"}`,
				tab,
			),
		)
		assertMoveChanges(r, "c", sourceTabs["c"], tab)
		assertSplitNodeChanges(r, tab)
		if r.Snapshot.Windows["c"].TabID != tab || len(r.Changes.TabIDs) != 2 {
			t.Fatalf("root split=%+v", r)
		}
		r = execute("window.move", `{"window_id":"c","destination_desktop_id":"desktop-default","placement":"tab"}`)
		assertMoveChanges(r, "c", tab, r.Snapshot.Windows["c"].TabID)
		if len(r.Changes.TabSplit) != 0 || len(r.Changes.TabUnsplit) != 0 {
			t.Fatalf("partial unsplit transitions=%+v", r.Changes)
		}
		if r.Snapshot.Windows["c"].TabID == tab {
			t.Fatalf("unsplit=%+v", r)
		}
		r = execute("window.move", `{"window_id":"b","destination_desktop_id":"desktop-default","placement":"tab"}`)
		assertMoveChanges(r, "b", tab, r.Snapshot.Windows["b"].TabID)
		if len(r.Changes.TabSplit) != 0 {
			t.Fatalf("unsplit transitions=%+v", r.Changes)
		}
		if len(r.Changes.TabUnsplit) != 1 || r.Changes.TabUnsplit[0] != tab {
			t.Fatalf("unsplit changes=%+v", r.Changes)
		}
		response := performWindowManagerTestRequest(
			t,
			f.router,
			http.MethodPost,
			windowManagerTestPath("workspace-a")+"/commands",
			windowManagerTestCommandBody(
				"workspace-a",
				revision,
				"window.move",
				`{"window_id":"b","destination_desktop_id":"desktop-default","placement":"left"}`,
			),
		)
		requireWindowManagerError(
			t,
			response,
			http.StatusUnprocessableEntity,
			contract.WindowManagerErrorInvalidCommand,
		)
	})
	t.Run("Should decode actual v06 default and nonzero retired fields (IT-009)", func(t *testing.T) {
		t.Parallel()
		f := newWindowManagerHandlerFixture(t)
		revision := uint64(0)
		execute := func(id, payload string, want ...string) contract.WindowManagerResult {
			t.Helper()
			response := performWindowManagerTestRequest(
				t,
				f.router,
				http.MethodPost,
				windowManagerTestPath("workspace-a")+"/commands",
				windowManagerTestCommandBody("workspace-a", revision, id, payload),
			)
			requireWindowManagerStatus(t, response, http.StatusOK)
			var r contract.WindowManagerResult
			decodeWindowManagerTestBody(t, response, &r)
			revision = uint64(r.Snapshot.Revision)
			if r.Deprecations == nil || len(r.Deprecations) != len(want) {
				t.Fatalf("deprecations=%+v want=%v", r.Deprecations, want)
			}
			for i, surface := range want {
				if r.Deprecations[i].Surface != surface {
					t.Fatalf("deprecations=%+v want=%v", r.Deprecations, want)
				}
			}
			return r
		}
		execute(
			"window.open",
			`{"window":{"id":"a","app":"settings","route":{"pathname":"/settings","search":{}},"desktop_id":"desktop-default","floating_rect":{"x":0,"y":0,"width":0,"height":0},"insert_tiled":false}}`,
		)
		execute(
			"window.open",
			`{"window":{"id":"b","app":"settings","route":{"pathname":"/settings","search":{}},"desktop_id":"desktop-default","floating_rect":{"x":0,"y":0,"width":0,"height":0},"insert_tiled":false}}`,
		)
		execute(
			"layout.arrange",
			`{"desktop_id":"desktop-default","window_ids":["a","b"],"arrangement":"horizontal","frame":{"x":0,"y":0,"width":0,"height":0},"group_id":"","keep_frames":false}`,
		)
		r := execute(
			"window.move",
			`{"window_id":"b","destination_desktop_id":"desktop-default","placement":"floating","move_group":false}`,
			"window.move.placement=floating",
		)
		if r.Snapshot.Windows["a"].TabID == r.Snapshot.Windows["b"].TabID {
			t.Fatal("legacy move did not unsplit")
		}
		execute("window.move", `{"window_id":"b","destination_desktop_id":"desktop-default"}`,
			"window.move.placement=empty")
		r = execute("window.close", `{"window_id":"a","minimize":true,"scope":"tab"}`, "window.close.minimize")
		if r.Applied || r.Snapshot.Windows["a"].ID != "a" {
			t.Fatal("minimize closed window")
		}
		execute("window.close", `{"window_id":"b","minimize":false,"scope":"tab"}`)
		r = execute(
			"window.open",
			`{"window":{"id":"d","app":"settings","route":{"pathname":"/settings","search":{}},"desktop_id":"desktop-default","insert_tiled":true,"insert_edge":"bottom"}}`,
		)
		if tab := r.Snapshot.Windows["d"].TabID; tab != r.Snapshot.Windows["a"].TabID ||
			!slices.ContainsFunc(r.Snapshot.Desktops[0].Tabs, func(candidate contract.WindowManagerTab) bool {
				axis := candidate.Root.Axis
				return candidate.ID == tab && axis != nil && *axis == windowmanager.AxisVertical
			}) {
			t.Fatalf("insert_edge bottom did not split below the anchor: %+v", r.Snapshot.Desktops[0].Tabs)
		}
		execute("window.close", `{"window_id":"d","scope":"tab"}`)
		execute(
			"window.open",
			`{"window":{"id":"c","app":"settings","route":{"pathname":"/settings","search":{}},"desktop_id":"desktop-default","floating":true,"floating_rect":{"x":0,"y":0,"width":0.5,"height":0.5},"insert_tiled":false}}`,
			"window.open.window.floating",
			"window.open.window.floating_rect",
		)
	})
}

// Only the repository I/O is stubbed; route handling, manager publication and sockets are real.
type windowManagerMigrationRepositoryStub struct {
	windowmanager.Repository
	mu     sync.Mutex
	status windowmanager.MigrationStatus
}

var _ windowmanager.MigrationRepository = (*windowManagerMigrationRepositoryStub)(nil)

func (r *windowManagerMigrationRepositoryStub) Load(
	ctx context.Context,
	workspace windowmanager.WorkspaceID,
) (windowmanager.Snapshot, error) {
	snapshot, err := r.Repository.Load(ctx, workspace)
	if errors.Is(err, windowmanager.ErrSnapshotNotFound) {
		snapshot, err = windowmanager.DefaultSnapshot(workspace), nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if workspace == "workspace-a" && !r.status.Acknowledged {
		status := r.status
		snapshot.Migration = &status
	}
	return snapshot, err
}

func (r *windowManagerMigrationRepositoryStub) Migration(
	_ context.Context,
	_ windowmanager.WorkspaceID,
	action string,
	_ bool,
) (windowmanager.MigrationStatus, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch action {
	case "ack":
		r.status.Acknowledged = true
	case "retry":
		r.status.Acknowledged = false
		r.status.At = r.status.At.Add(time.Second)
		r.status.Error = &windowmanager.Diagnostic{Code: "migration.conversion_failed", Message: "retry failure"}
	case "":
	default:
		return r.status, windowmanager.ErrInvalidCommand
	}
	return r.status, nil
}
