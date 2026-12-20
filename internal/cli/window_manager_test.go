// Suite: Window manager CLI contract
// Invariant: public desktop, window, and layout verbs preserve workspace, revision, client, payload, and stream ordering.
// Boundary IN: Cobra parsing, CLI transport dispatch, structured output, and deterministic client-side validation.
// Boundary OUT: command reduction and topology persistence are owned by internal/windowmanager and daemon integration suites.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/gorilla/websocket"
)

func TestUnixSocketClientWindowManagerRoutes(t *testing.T) {
	t.Parallel()

	t.Run("Should target every canonical UDS route and verb", func(t *testing.T) {
		t.Parallel()

		type requestTarget struct {
			method string
			path   string
			body   any
		}
		encode := func(value any) string {
			t.Helper()
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("marshal response fixture: %v", err)
			}
			return string(data)
		}
		normalize := func(value any) any {
			t.Helper()
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatalf("marshal request fixture: %v", err)
			}
			var normalized any
			if err := json.Unmarshal(data, &normalized); err != nil {
				t.Fatalf("normalize request fixture: %v", err)
			}
			return normalized
		}

		snapshot := windowManagerTestSnapshot(7)
		result := windowManagerTestResult()
		document := windowManagerTestLayoutDocument()
		clientView := windowManagerTestClientView("browser-a")
		seen := make([]requestTarget, 0, 12)
		transport := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			var body any
			if req.Body != nil && req.Body != http.NoBody {
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatalf("decode %s %s request body: %v", req.Method, req.URL.EscapedPath(), err)
				}
			}
			seen = append(seen, requestTarget{method: req.Method, path: req.URL.EscapedPath(), body: body})
			switch {
			case req.URL.Path == "/api/workspaces/w1/window-manager/migration":
				return newHTTPResponse(http.StatusOK, encode(windowmanager.MigrationStatus{State: "migrated"})), nil
			case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/w1/window-manager":
				return newHTTPResponse(http.StatusOK, encode(snapshot)), nil
			case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/w1/window-manager/preview":
				return newHTTPResponse(http.StatusOK, encode(contract.WindowManagerPreview{Snapshot: snapshot})), nil
			case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/w1/window-manager/commands":
				return newHTTPResponse(http.StatusOK, encode(result)), nil
			case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/w1/window-manager/clients":
				response := contract.WindowManagerClientsResponse{WorkspaceID: "w1"}
				return newHTTPResponse(http.StatusOK, encode(response)), nil
			case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/w1/window-manager/clients":
				return newHTTPResponse(http.StatusOK, encode(clientView)), nil
			case req.Method == http.MethodDelete && req.URL.EscapedPath() == "/api/workspaces/w1/window-manager/clients/browser%2Fa":
				return newHTTPResponse(http.StatusNoContent, ""), nil
			case req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/w1/window-manager/layout":
				return newHTTPResponse(http.StatusOK, encode(document)), nil
			case req.Method == http.MethodPost && req.URL.Path == "/api/workspaces/w1/window-manager/layout/validate":
				response := contract.WindowManagerLayoutValidationResponse{WorkspaceID: "w1", Valid: true}
				return newHTTPResponse(http.StatusOK, encode(response)), nil
			case req.Method == http.MethodPut && req.URL.Path == "/api/workspaces/w1/window-manager/layout":
				return newHTTPResponse(http.StatusOK, encode(result)), nil
			default:
				t.Fatalf("unexpected request = %s %s", req.Method, req.URL.EscapedPath())
				return nil, errors.New("unexpected window-manager request")
			}
		})
		client := &daemonClient{
			target:     LocalClientTarget("/tmp/compozy-window-manager-test.sock"),
			httpClient: &http.Client{Transport: transport},
		}

		command := contract.WindowManagerCommandRequest{
			WorkspaceID: "w1",
			CommandID:   contract.WindowManagerCommandDesktopCreate,
			Payload:     json.RawMessage(`{"desktop_id":"d2"}`),
		}
		if _, err := client.GetWindowManagerSnapshot(t.Context(), "w1"); err != nil {
			t.Fatalf("GetWindowManagerSnapshot() error = %v", err)
		}
		if _, err := client.PreviewWindowManagerCommand(t.Context(), "w1", command); err != nil {
			t.Fatalf("PreviewWindowManagerCommand() error = %v", err)
		}
		if _, err := client.ExecuteWindowManagerCommand(t.Context(), "w1", command); err != nil {
			t.Fatalf("ExecuteWindowManagerCommand() error = %v", err)
		}
		if _, err := client.ListWindowManagerClients(t.Context(), "w1"); err != nil {
			t.Fatalf("ListWindowManagerClients() error = %v", err)
		}
		registration := contract.WindowManagerClientRegistration{
			WorkspaceID:     "w1",
			ClientID:        "browser-a",
			ActiveDesktopID: "d1",
		}
		if _, err := client.RegisterWindowManagerClient(t.Context(), "w1", registration); err != nil {
			t.Fatalf("RegisterWindowManagerClient() error = %v", err)
		}
		if err := client.UnregisterWindowManagerClient(t.Context(), "w1", "browser/a"); err != nil {
			t.Fatalf("UnregisterWindowManagerClient() error = %v", err)
		}
		if _, err := client.ExportWindowManagerLayout(t.Context(), "w1"); err != nil {
			t.Fatalf("ExportWindowManagerLayout() error = %v", err)
		}
		validation := contract.WindowManagerLayoutValidationRequest{WorkspaceID: "w1", Document: document}
		if _, err := client.ValidateWindowManagerLayout(t.Context(), "w1", validation); err != nil {
			t.Fatalf("ValidateWindowManagerLayout() error = %v", err)
		}
		replacement := contract.WindowManagerLayoutReplaceRequest{WorkspaceID: "w1", Document: document}
		if _, err := client.ApplyWindowManagerLayout(t.Context(), "w1", replacement); err != nil {
			t.Fatalf("ApplyWindowManagerLayout() error = %v", err)
		}

		for _, action := range []string{"", "ack", "retry"} {
			if _, err := client.WindowManagerMigration(t.Context(), "w1", action, action == "retry"); err != nil {
				t.Fatalf("WindowManagerMigration(%q): %v", action, err)
			}
		}

		want := []requestTarget{
			{method: http.MethodGet, path: "/api/workspaces/w1/window-manager"},
			{method: http.MethodPost, path: "/api/workspaces/w1/window-manager/preview", body: normalize(command)},
			{method: http.MethodPost, path: "/api/workspaces/w1/window-manager/commands", body: normalize(command)},
			{method: http.MethodGet, path: "/api/workspaces/w1/window-manager/clients"},
			{method: http.MethodPost, path: "/api/workspaces/w1/window-manager/clients", body: normalize(registration)},
			{method: http.MethodDelete, path: "/api/workspaces/w1/window-manager/clients/browser%2Fa"},
			{method: http.MethodGet, path: "/api/workspaces/w1/window-manager/layout"},
			{
				method: http.MethodPost,
				path:   "/api/workspaces/w1/window-manager/layout/validate",
				body:   normalize(validation),
			},
			{method: http.MethodPut, path: "/api/workspaces/w1/window-manager/layout", body: normalize(replacement)},
			{method: http.MethodGet, path: "/api/workspaces/w1/window-manager/migration"},
			{
				method: http.MethodPost,
				path:   "/api/workspaces/w1/window-manager/migration",
				body:   normalize(contract.WindowManagerMigrationRequest{Action: "ack"}),
			},
			{
				method: http.MethodPost,
				path:   "/api/workspaces/w1/window-manager/migration",
				body:   normalize(contract.WindowManagerMigrationRequest{Action: "retry", Replace: true}),
			},
		}
		if len(seen) != len(want) {
			t.Fatalf("request count = %d, want %d: %#v", len(seen), len(want), seen)
		}
		for index := range want {
			if !reflect.DeepEqual(seen[index], want[index]) {
				t.Fatalf("request %d = %#v, want %#v", index, seen[index], want[index])
			}
		}
	})

	t.Run("Should send the bound watch query and enforce the initial fence over a Unix socket", func(t *testing.T) {
		t.Parallel()

		socketDir, err := os.MkdirTemp("/tmp", "compozy-wm-cli-")
		if err != nil {
			t.Fatalf("os.MkdirTemp() error = %v", err)
		}
		t.Cleanup(func() {
			if removeErr := os.RemoveAll(socketDir); removeErr != nil {
				t.Errorf("os.RemoveAll(%q) error = %v", socketDir, removeErr)
			}
		})
		socketPath := filepath.Join(socketDir, "wm.sock")
		listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socketPath)
		if err != nil {
			t.Fatalf("Listen(unix) error = %v", err)
		}
		requests := make(chan *http.Request, 2)
		handlerResults := make(chan error, 2)
		upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			requests <- request.Clone(request.Context())
			connection, upgradeErr := upgrader.Upgrade(writer, request, nil)
			if upgradeErr != nil {
				handlerResults <- upgradeErr
				return
			}
			var handlerErr error
			defer func() {
				handlerResults <- errors.Join(handlerErr, connection.Close())
			}()

			if request.URL.Query().Get("client_id") == "" {
				handlerErr = connection.WriteJSON(contract.WindowManagerEventFrame{
					Type: contract.WindowManagerFrameEvent, WorkspaceID: "w1", Revision: 8,
				})
				return
			}
			clientView := windowManagerTestClientView("browser-a")
			frames := []any{
				contract.WindowManagerSnapshotFrame{
					Type: contract.WindowManagerFrameSnapshot, WorkspaceID: "w1", Revision: 7,
					Snapshot: windowManagerTestSnapshot(7), Client: &clientView,
				},
				contract.WindowManagerEventFrame{
					Type: contract.WindowManagerFrameEvent, WorkspaceID: "w1", Revision: 8,
					Event: contract.WindowManagerEvent{
						WorkspaceID: "w1", Revision: 8,
						CommandID: contract.WindowManagerCommandDesktopCreate,
					},
				},
				contract.WindowManagerClientFrame{
					Type: contract.WindowManagerFrameClient, WorkspaceID: "w1", Revision: 8,
					Client: clientView,
				},
			}
			for _, frame := range frames {
				if writeErr := connection.WriteJSON(frame); writeErr != nil {
					handlerErr = writeErr
					return
				}
			}
		})}
		serveResult := make(chan error, 1)
		go func() {
			serveResult <- server.Serve(listener)
		}()
		t.Cleanup(func() {
			shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Second)
			defer cancel()
			if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
				t.Errorf("server.Shutdown() error = %v", shutdownErr)
			}
			if serveErr := <-serveResult; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				t.Errorf("server.Serve() error = %v", serveErr)
			}
		})

		client := &daemonClient{target: LocalClientTarget(socketPath)}
		afterRevision := contract.WindowManagerRevision(4)
		clientID := windowmanager.ClientID("browser-a")
		stopWatch := errors.New("stop after client frame")
		seenFrames := make([]string, 0, 3)
		err = client.WatchWindowManager(
			t.Context(),
			"w1",
			&clientID,
			&afterRevision,
			WindowManagerStreamHandlers{
				Snapshot: func(contract.WindowManagerSnapshotFrame) error {
					seenFrames = append(seenFrames, contract.WindowManagerFrameSnapshot)
					return nil
				},
				Event: func(contract.WindowManagerEventFrame) error {
					seenFrames = append(seenFrames, contract.WindowManagerFrameEvent)
					return nil
				},
				Client: func(contract.WindowManagerClientFrame) error {
					seenFrames = append(seenFrames, contract.WindowManagerFrameClient)
					return stopWatch
				},
			},
		)
		if !errors.Is(err, stopWatch) {
			t.Fatalf("WatchWindowManager() error = %v, want callback stop", err)
		}
		if !reflect.DeepEqual(
			seenFrames,
			[]string{
				contract.WindowManagerFrameSnapshot,
				contract.WindowManagerFrameEvent,
				contract.WindowManagerFrameClient,
			},
		) {
			t.Fatalf("watch frames = %v, want snapshot event client", seenFrames)
		}
		boundRequest := <-requests
		if boundRequest.URL.EscapedPath() != "/api/workspaces/w1/window-manager/stream" ||
			boundRequest.URL.Query().Get("after_revision") != "4" ||
			boundRequest.URL.Query().Get("client_id") != "browser-a" {
			t.Fatalf("bound watch request = %s?%s", boundRequest.URL.EscapedPath(), boundRequest.URL.RawQuery)
		}

		err = client.WatchWindowManager(
			t.Context(),
			"w1",
			nil,
			nil,
			WindowManagerStreamHandlers{
				Snapshot: func(contract.WindowManagerSnapshotFrame) error { return nil },
				Event:    func(contract.WindowManagerEventFrame) error { return nil },
			},
		)
		if err == nil || !strings.Contains(err.Error(), "event arrived before snapshot") {
			t.Fatalf("unbound WatchWindowManager() error = %v, want initial-fence violation", err)
		}
		unboundRequest := <-requests
		if unboundRequest.URL.Query().Has("client_id") || unboundRequest.URL.Query().Has("after_revision") {
			t.Fatalf("unbound watch query = %q, want empty", unboundRequest.URL.RawQuery)
		}

		for range 2 {
			if handlerErr := <-handlerResults; handlerErr != nil && !errors.Is(handlerErr, net.ErrClosed) {
				t.Fatalf("window-manager WebSocket handler error = %v", handlerErr)
			}
		}
	})
}

func TestWindowManagerMutationCommands(t *testing.T) {
	// Invariant: deprecated --app values remain accepted with an actionable stderr warning; CLI suite owns flag behavior.
	t.Run("Should warn when opening a retired app [IT-014]", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		client.executeFn = func(_ context.Context, _ string, request contract.WindowManagerCommandRequest) (contract.WindowManagerResult, error) {
			if request.Actor.Kind != "cli" || !strings.Contains(string(request.Payload), `"app":"jobs"`) {
				t.Fatalf("request=%+v", request)
			}
			return windowManagerTestResult(), nil
		}
		stdout, stderr, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"window",
			"open",
			"--workspace",
			"w1",
			"--revision",
			"7",
			"--app",
			"jobs",
			"--pathname",
			"/jobs",
			"--search-json",
			"{}",
			"-o",
			"json",
		)
		if err != nil || stdout == "" ||
			!strings.Contains(
				stderr,
				`warning: app "jobs" is deprecated and will be removed in v0.5.0; use "automations"`,
			) {
			t.Fatalf("stdout=%s stderr=%s err=%v", stdout, stderr, err)
		}
	})
	t.Parallel()

	tests := []struct {
		name            string
		args            []string
		commandID       contract.WindowManagerCommandID
		expectedPayload string
		expectedClient  string
		expectedRoute   *windowmanager.RouteIntent
	}{
		{
			name:            "Should create a desktop",
			commandID:       contract.WindowManagerCommandDesktopCreate,
			expectedPayload: `{"desktop_id":"d2","name":"Build"}`,
			args: []string{
				"desktop",
				"create",
				"--workspace",
				"w1",
				"--revision",
				"7",
				"--id",
				"d2",
				"--name",
				"Build",
			},
		},
		{
			name:            "Should update a desktop",
			commandID:       contract.WindowManagerCommandDesktopUpdate,
			expectedPayload: `{"desktop_id":"d1","name":"Plan"}`,
			args: []string{
				"desktop",
				"update",
				"--workspace",
				"w1",
				"--revision",
				"7",
				"--id",
				"d1",
				"--name",
				"Plan",
			},
		},
		{
			name:            "Should reorder a desktop to zero",
			commandID:       contract.WindowManagerCommandDesktopReorder,
			expectedPayload: `{"desktop_id":"d2","order":0}`,
			args: []string{
				"desktop",
				"reorder",
				"--workspace",
				"w1",
				"--revision",
				"7",
				"--id",
				"d2",
				"--order",
				"0",
			},
		},
		{
			name:            "Should switch an explicit client desktop",
			commandID:       contract.WindowManagerCommandDesktopSwitch,
			expectedPayload: `{"desktop_id":"d2"}`,
			expectedClient:  "browser-a",
			args: []string{
				"desktop", "switch", "--workspace", "w1", "--revision", "7", "--client", "browser-a", "--id", "d2",
			},
		},
		{
			name:            "Should delete a desktop with a destination",
			commandID:       contract.WindowManagerCommandDesktopDelete,
			expectedPayload: `{"desktop_id":"d2","destination_id":"d1"}`,
			args: []string{
				"desktop", "delete", "--workspace", "w1", "--revision", "7", "--id", "d2", "--destination", "d1",
			},
		},
		{
			name:            "Should open a window",
			commandID:       contract.WindowManagerCommandWindowOpen,
			expectedPayload: `{"window":{"id":"win-3","app":"tasks","route":{"pathname":"/tasks","search":{"status":"open"}},"desktop_id":"d1","floating_rect":{"x":0.1,"y":0.2,"width":0.5,"height":0.6},"stack_target_window_id":"win-1"}}`,
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "7", "--id", "win-3", "--app", "tasks",
				"--desktop", "d1", "--rect", "0.1,0.2,0.5,0.6", "--pathname", "/tasks",
				"--search-json", `{"status":"open"}`, "--stack-target", "win-1",
			},
			expectedRoute: &windowmanager.RouteIntent{
				Pathname: "/tasks",
				Search:   windowmanager.RouteSearch{"status": json.RawMessage(`"open"`)},
			},
		},
		{
			name:            "Should preserve the active tiled insertion flag",
			commandID:       contract.WindowManagerCommandWindowOpen,
			expectedPayload: `{"window":{"app":"tasks","route":{"pathname":"/tasks","search":{}},"desktop_id":"","insert_tiled":true}}`,
			args: []string{
				"window",
				"open",
				"--workspace",
				"w1",
				"--revision",
				"7",
				"--app",
				"tasks",
				"--pathname",
				"/tasks",
				"--search-json",
				"{}",
				"--tiled",
			},
			expectedRoute: &windowmanager.RouteIntent{Pathname: "/tasks", Search: windowmanager.RouteSearch{}},
		},
		{
			name:            "Should open a tiled window below its anchor",
			commandID:       contract.WindowManagerCommandWindowOpen,
			expectedPayload: `{"window":{"app":"new-tab","route":{"pathname":"/new-tab","search":{}},"desktop_id":"","insert_tiled":true,"insert_edge":"bottom"}}`,
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "7", "--app", "new-tab",
				"--pathname", "/new-tab", "--search-json", "{}", "--tiled", "--edge", "bottom",
			},
			expectedRoute: &windowmanager.RouteIntent{Pathname: "/new-tab", Search: windowmanager.RouteSearch{}},
		},
		{
			name:            "Should open an explicit floating window",
			commandID:       contract.WindowManagerCommandWindowOpen,
			expectedPayload: `{"window":{"app":"tasks","route":{"pathname":"/tasks","search":{}},"desktop_id":"","floating":true}}`,
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "7", "--app", "tasks",
				"--pathname", "/tasks", "--search-json", "{}", "--floating",
			},
			expectedRoute: &windowmanager.RouteIntent{Pathname: "/tasks", Search: windowmanager.RouteSearch{}},
		},
		{
			name:            "Should group windows at an insertion index",
			commandID:       contract.WindowManagerCommandWindowStackGroup,
			expectedPayload: `{"target_window_id":"win-1","window_ids":["win-2","win-3"],"insert_index":1}`,
			args: []string{
				"window", "group", "--workspace", "w1", "--revision", "7", "--target", "win-1",
				"--windows", "win-2,win-3", "--insert-index", "1",
			},
		},
		{
			name:            "Should reorder a tab",
			commandID:       contract.WindowManagerCommandWindowTabReorder,
			expectedPayload: `{"window_id":"win-2","index":0}`,
			args: []string{
				"window",
				"reorder",
				"win-2",
				"--index",
				"0",
				"--workspace",
				"w1",
				"--revision",
				"7",
			},
		},
		{
			name:            "Should move to a tab root edge",
			commandID:       contract.WindowManagerCommandWindowMove,
			expectedPayload: `{"window_id":"win-1","destination_desktop_id":"d2","target_tab_id":"tab-2","placement":"left","move_group":false}`,
			args: []string{
				"window",
				"move",
				"--id",
				"win-1",
				"--desktop",
				"d2",
				"--tab",
				"tab-2",
				"--placement",
				"left",
				"--workspace",
				"w1",
				"--revision",
				"7",
			},
		},
		{
			name:            "Should close tabs on the left",
			commandID:       contract.WindowManagerCommandWindowClose,
			expectedPayload: `{"window_id":"win-1","scope":"left"}`,
			args: []string{
				"window",
				"close",
				"--id",
				"win-1",
				"--scope",
				"left",
				"--workspace",
				"w1",
				"--revision",
				"7",
			},
		},
		{
			name:            "Should close every unpinned tab",
			commandID:       contract.WindowManagerCommandWindowClose,
			expectedPayload: `{"window_id":"win-1","scope":"all"}`,
			args: []string{
				"window",
				"close",
				"--id",
				"win-1",
				"--scope",
				"all",
				"--workspace",
				"w1",
				"--revision",
				"7",
			},
		},
		{
			name: "Should balance a tab", commandID: contract.WindowManagerCommandLayoutBalance,
			expectedPayload: `{"tab_id":"tab-2"}`,
			args:            []string{"layout", "balance", "--tab", "tab-2", "--workspace", "w1", "--revision", "7"},
		},

		{
			name:            "Should activate a tab for an optional client",
			commandID:       contract.WindowManagerCommandWindowTabActivate,
			expectedPayload: `{"window_id":"win-2"}`,
			expectedClient:  "browser-a",
			args: []string{
				"window", "activate", "win-2", "--workspace", "w1", "--revision", "7", "--client", "browser-a",
			},
		},
		{
			name:            "Should pin a window",
			commandID:       contract.WindowManagerCommandWindowPin,
			expectedPayload: `{"window_id":"win-1","pinned":true}`,
			args:            []string{"window", "pin", "win-1", "--workspace", "w1", "--revision", "7"},
		},
		{
			name:            "Should unpin a window",
			commandID:       contract.WindowManagerCommandWindowPin,
			expectedPayload: `{"window_id":"win-1","pinned":false}`,
			args:            []string{"window", "unpin", "win-1", "--workspace", "w1", "--revision", "7"},
		},
		{
			name:            "Should reopen the newest closed entry",
			commandID:       contract.WindowManagerCommandWindowReopen,
			expectedPayload: `{}`,
			args:            []string{"window", "reopen", "--workspace", "w1", "--revision", "7"},
		},
		{
			name:            "Should navigate a window and optionally focus its client",
			commandID:       contract.WindowManagerCommandWindowNavigate,
			expectedPayload: `{"window_id":"win-1","route":{"pathname":"/tasks/detail","search":{"task_id":"task-123"}},"mode":"push"}`,
			expectedClient:  "browser-a",
			args: []string{
				"window", "navigate", "--workspace", "w1", "--revision", "7", "--client", "browser-a",
				"--id", "win-1", "--pathname", "/tasks/detail",
				"--search-json", `{"task_id":"task-123"}`, "--mode", "push",
			},
			expectedRoute: &windowmanager.RouteIntent{
				Pathname: "/tasks/detail",
				Search:   windowmanager.RouteSearch{"task_id": json.RawMessage(`"task-123"`)},
			},
		},
		{
			name:            "Should pop a window route without route flags",
			commandID:       contract.WindowManagerCommandWindowNavigate,
			expectedPayload: `{"window_id":"win-1","mode":"pop"}`,
			args: []string{
				"window", "navigate", "--workspace", "w1", "--revision", "7", "--id", "win-1", "--mode", "pop",
			},
		},
		{
			name:            "Should close a window",
			commandID:       contract.WindowManagerCommandWindowClose,
			expectedPayload: `{"window_id":"win-1","minimize":true}`,
			args: []string{
				"window",
				"close",
				"--workspace",
				"w1",
				"--revision",
				"7",
				"--id",
				"win-1",
				"--minimize",
			},
		},
		{
			name:            "Should close a window group",
			commandID:       contract.WindowManagerCommandWindowClose,
			expectedPayload: `{"window_id":"win-1","scope":"group"}`,
			args: []string{
				"window", "close", "--workspace", "w1", "--revision", "7", "--id", "win-1", "--scope", "group",
			},
		},
		{
			name:            "Should focus a window for an explicit client",
			commandID:       contract.WindowManagerCommandWindowFocus,
			expectedPayload: `{"window_id":"win-1"}`,
			expectedClient:  "browser-a",
			args: []string{
				"window", "focus", "--workspace", "w1", "--revision", "7", "--client", "browser-a", "--id", "win-1",
			},
		},
		{
			name:            "Should move a floating window",
			commandID:       contract.WindowManagerCommandWindowMove,
			expectedPayload: `{"window_id":"win-1","destination_desktop_id":"d2","placement":"floating","move_group":false}`,
			args: []string{
				"window", "move", "--workspace", "w1", "--revision", "7", "--id", "win-1", "--desktop", "d2",
				"--placement", "floating",
			},
		},
		{
			name:      "Should splice a whole frame beside a structural target",
			commandID: contract.WindowManagerCommandWindowMove,
			expectedPayload: `{"window_id":"win-1","destination_desktop_id":"d2",` +
				`"target_window_id":"win-2","placement":"right","move_group":true}`,
			args: []string{
				"window", "move", "--workspace", "w1", "--revision", "7", "--id", "win-1", "--desktop", "d2",
				"--group", "--target", "win-2", "--placement", "right",
			},
		},
		{
			name:      "Should accept an ignored rectangle while moving a tab",
			commandID: contract.WindowManagerCommandWindowMove,
			expectedPayload: `{"window_id":"win-1","destination_desktop_id":"d2","placement":"tab",` +
				`"floating_rect":{"x":0.1,"y":0.1,"width":0.5,"height":0.5},"move_group":true}`,
			args: []string{
				"window", "move", "--workspace", "w1", "--revision", "7", "--id", "win-1", "--desktop", "d2",
				"--group", "--rect", "0.1,0.1,0.5,0.5",
			},
		},
		{
			name:            "Should swap two windows",
			commandID:       contract.WindowManagerCommandWindowSwap,
			expectedPayload: `{"first_window_id":"win-1","second_window_id":"win-2"}`,
			args: []string{
				"window", "swap", "--workspace", "w1", "--revision", "7", "--first", "win-1", "--second", "win-2",
			},
		},
		{
			name:            "Should toggle floating placement",
			commandID:       contract.WindowManagerCommandWindowToggleFloating,
			expectedPayload: `{"window_id":"win-1"}`,
			args:            []string{"window", "float", "--workspace", "w1", "--revision", "7", "--id", "win-1"},
		},
		{
			name:            "Should zoom a window for an explicit client",
			commandID:       contract.WindowManagerCommandWindowZoom,
			expectedPayload: `{"window_id":"win-1"}`,
			expectedClient:  "browser-a",
			args: []string{
				"window", "zoom", "--workspace", "w1", "--revision", "7", "--client", "browser-a", "--id", "win-1",
			},
		},
		{
			name:            "Should arrange explicit windows",
			commandID:       contract.WindowManagerCommandLayoutArrange,
			expectedPayload: `{"desktop_id":"d1","window_ids":["win-1","win-2"],"arrangement":"horizontal"}`,
			args: []string{
				"layout", "arrange", "--workspace", "w1", "--revision", "7", "--desktop", "d1", "--window", "win-1",
				"--window", "win-2", "--arrangement", "horizontal",
			},
		},
		{
			name:            "Should arrange explicit windows keeping their tab frames whole",
			commandID:       contract.WindowManagerCommandLayoutArrange,
			expectedPayload: `{"desktop_id":"d1","window_ids":["win-1","win-2"],"arrangement":"main_stack","keep_frames":true}`,
			args: []string{
				"layout", "arrange", "--workspace", "w1", "--revision", "7", "--desktop", "d1", "--window", "win-1",
				"--window", "win-2", "--arrangement", "main_stack", "--keep-frames",
			},
		},
		{
			name:            "Should arrange from one declarative resource",
			commandID:       contract.WindowManagerCommandLayoutArrange,
			expectedPayload: `{"resource_id":"focused-work"}`,
			args: []string{
				"layout", "arrange", "--workspace", "w1", "--revision", "7", "--resource", "focused-work",
			},
		},
		{
			name:            "Should resize a shared boundary",
			commandID:       contract.WindowManagerCommandLayoutResize,
			expectedPayload: `{"split_id":"node-1","boundary_index":0,"delta":0.1}`,
			args: []string{
				"layout", "resize", "--workspace", "w1", "--revision", "7", "--split", "node-1", "--boundary", "0",
				"--delta", "0.1",
			},
		},
		{
			name:            "Should balance a group",
			commandID:       contract.WindowManagerCommandLayoutBalance,
			expectedPayload: `{"group_id":"group-1"}`,
			args: []string{
				"layout", "balance", "--workspace", "w1", "--revision", "7", "--group", "group-1",
			},
		},
		{
			name:            "Should undo one operation",
			commandID:       contract.WindowManagerCommandLayoutUndo,
			expectedPayload: `{}`,
			args:            []string{"layout", "undo", "--workspace", "w1", "--revision", "7"},
		},
		{
			name:            "Should redo one operation",
			commandID:       contract.WindowManagerCommandLayoutRedo,
			expectedPayload: `{}`,
			args:            []string{"layout", "redo", "--workspace", "w1", "--revision", "7"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var captured contract.WindowManagerCommandRequest
			client := newWindowManagerCommandStub()
			client.executeFn = func(
				_ context.Context,
				workspace string,
				request contract.WindowManagerCommandRequest,
			) (contract.WindowManagerResult, error) {
				if workspace != "w1" {
					t.Fatalf("workspace = %q, want w1", workspace)
				}
				captured = request
				return windowManagerTestResult(), nil
			}

			args := append(append([]string(nil), tt.args...), "-o", "json")
			stdout, _, err := executeRootCommand(t, newTestDeps(t, client), args...)
			if err != nil {
				t.Fatalf("command error = %v", err)
			}
			if captured.CommandID != tt.commandID || captured.WorkspaceID != "w1" ||
				captured.ExpectedRevision == nil || *captured.ExpectedRevision != 7 {
				t.Fatalf("request = %#v, want %s in w1 at revision 7", captured, tt.commandID)
			}
			if tt.expectedClient == "" {
				if captured.ClientID != nil {
					t.Fatalf("client = %v, want nil", captured.ClientID)
				}
			} else if captured.ClientID == nil || string(*captured.ClientID) != tt.expectedClient {
				t.Fatalf("client = %v, want %q", captured.ClientID, tt.expectedClient)
			}
			if !windowManagerJSONEqual(captured.Payload, []byte(tt.expectedPayload)) {
				t.Fatalf("payload = %s, want %s", captured.Payload, tt.expectedPayload)
			}
			if tt.expectedRoute != nil {
				route := decodeWindowManagerCommandRoute(t, captured.CommandID, captured.Payload)
				if !reflect.DeepEqual(route, *tt.expectedRoute) {
					t.Fatalf("route = %#v, want %#v", route, *tt.expectedRoute)
				}
			}
			var result contract.WindowManagerResult
			decodeWindowManagerCommandJSON(t, stdout, &result)
			if !result.Applied || result.Snapshot.Revision != 8 {
				t.Fatalf("result = %#v, want applied revision 8", result)
			}
		})
	}
}

func TestWindowManagerReadAndClientCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should infer a canonical workspace from nested cwd", func(t *testing.T) {
		t.Parallel()

		workspaceRoot := t.TempDir()
		nested := filepath.Join(workspaceRoot, "src", "feature")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatalf("MkdirAll(nested) error = %v", err)
		}
		client := newWindowManagerCommandStub()
		client.getWorkspaceFn = func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			if ref != nested {
				t.Fatalf("GetWorkspace() ref = %q, want nested cwd %q", ref, nested)
			}
			return WorkspaceDetailRecord{
				Workspace: WorkspaceRecord{ID: "ws-alpha", RootDir: workspaceRoot},
			}, nil
		}
		client.snapshotFn = func(_ context.Context, workspace string) (contract.WindowManagerSnapshot, error) {
			if workspace != "ws-alpha" {
				t.Fatalf("workspace = %q, want ws-alpha", workspace)
			}
			snapshot := windowManagerTestSnapshot(7)
			snapshot.WorkspaceID = "ws-alpha"
			return snapshot, nil
		}
		deps := newTestDeps(t, client)
		deps.getwd = func() (string, error) { return nested, nil }

		stdout, _, err := executeRootCommand(t, deps, "desktop", "list", "-o", "json")
		if err != nil {
			t.Fatalf("desktop list inferred cwd error = %v", err)
		}
		if !strings.Contains(stdout, `"resolution_source": "cwd"`) {
			t.Fatalf("desktop list output = %s, want cwd resolution provenance", stdout)
		}
	})

	t.Run("Should list desktops and windows from the authoritative snapshot", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		client.snapshotFn = func(_ context.Context, workspace string) (contract.WindowManagerSnapshot, error) {
			if workspace != "w1" {
				t.Fatalf("workspace = %q, want w1", workspace)
			}
			snapshot := windowManagerTestSnapshot(7)
			snapshot.Desktops[0].Tabs = []contract.WindowManagerTab{
				{
					ID:     "stack-1",
					Pinned: true,
					Root: contract.WindowManagerLayoutNode{
						ID:   "split-1",
						Kind: windowmanager.NodeKindSplit,
						Axis: new(windowmanager.AxisHorizontal),
						Children: []contract.WindowManagerLayoutNode{
							{
								ID:       "leaf-1",
								Kind:     windowmanager.NodeKindLeaf,
								WindowID: new(windowmanager.WindowID("win-1")),
							},
							{
								ID:       "leaf-2",
								Kind:     windowmanager.NodeKindLeaf,
								WindowID: new(windowmanager.WindowID("win-2")),
							},
						},
						Weights: []float64{.5, .5},
					},
				},
			}
			snapshot.Desktops[0].ActiveTabID = "stack-1"
			snapshot.Desktops[1].Tabs = nil
			first := snapshot.Windows["win-1"]
			first.DesktopID = "d1"
			first.TabID = "stack-1"
			first.NavStack = []windowmanager.RouteIntent{{Pathname: "/tasks/root", Search: windowmanager.RouteSearch{}}}
			snapshot.Windows["win-1"] = first
			second := snapshot.Windows["win-2"]
			second.DesktopID = "d1"
			second.TabID = "stack-1"
			snapshot.Windows["win-2"] = second
			return snapshot, nil
		}
		deps := newTestDeps(t, client)

		desktopOutput, _, err := executeRootCommand(t, deps, "desktop", "list", "--workspace", "w1", "-o", "json")
		if err != nil {
			t.Fatalf("desktop list error = %v", err)
		}
		var desktops []contract.WindowManagerDesktop
		decodeWindowManagerCommandJSON(t, desktopOutput, &desktops)
		if len(desktops) != 2 || desktops[1].ID != "d2" {
			t.Fatalf("desktops = %#v, want d1 and d2", desktops)
		}

		windowOutput, _, err := executeRootCommand(t, deps, "window", "list", "--workspace", "w1", "-o", "json")
		if err != nil {
			t.Fatalf("window list error = %v", err)
		}
		var windows []windowManagerWindowListItem
		decodeWindowManagerCommandJSON(t, windowOutput, &windows)
		if len(windows) != 2 || windows[0].ID != "win-1" || windows[1].ID != "win-2" {
			t.Fatalf("windows = %#v, want stable ID order", windows)
		}
		if windows[0].TabID != "stack-1" || windows[0].TabIndex != 0 || !windows[0].Active ||
			!windows[0].Pinned || windows[0].NavDepth != 1 || windows[0].Members != 2 ||
			windows[1].TabID != "stack-1" || windows[1].TabIndex != 0 || !windows[1].Active || windows[1].Members != 2 {
			t.Fatalf("window tab projection = %#v", windows)
		}
	})

	t.Run("Should print a reopen no-op without hiding applied false", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		client.executeFn = func(
			_ context.Context,
			workspace string,
			request contract.WindowManagerCommandRequest,
		) (contract.WindowManagerResult, error) {
			if workspace != "w1" || request.CommandID != contract.WindowManagerCommandWindowReopen {
				t.Fatalf("reopen request = %#v for workspace %q", request, workspace)
			}
			return contract.WindowManagerResult{Snapshot: windowManagerTestSnapshot(7), Applied: false}, nil
		}
		output, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"window", "reopen", "--workspace", "w1", "--revision", "7", "-o", "json",
		)
		if err != nil {
			t.Fatalf("window reopen error = %v", err)
		}
		var result contract.WindowManagerResult
		decodeWindowManagerCommandJSON(t, output, &result)
		if result.Applied || result.Snapshot.Revision != 7 {
			t.Fatalf("reopen result = %#v, want applied=false at revision 7", result)
		}
	})

	t.Run("Should register list and unregister explicit clients", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		view := windowManagerTestClientView("browser-a")
		client.registerClientFn = func(
			_ context.Context,
			workspace string,
			request contract.WindowManagerClientRegistration,
		) (contract.WindowManagerClientView, error) {
			if workspace != "w1" || request.WorkspaceID != "w1" || request.ClientID != "browser-a" ||
				request.ActiveDesktopID != "d2" {
				t.Fatalf("registration = %#v for workspace %q", request, workspace)
			}
			return view, nil
		}
		client.listClientsFn = func(_ context.Context, workspace string) (contract.WindowManagerClientsResponse, error) {
			return contract.WindowManagerClientsResponse{
				WorkspaceID: windowmanager.WorkspaceID(workspace),
				Clients:     []contract.WindowManagerClientView{view},
			}, nil
		}
		client.unregisterClientFn = func(_ context.Context, workspace string, clientID string) error {
			if workspace != "w1" || clientID != "browser-a" {
				t.Fatalf("unregister workspace/client = %q/%q", workspace, clientID)
			}
			return nil
		}
		deps := newTestDeps(t, client)

		if _, _, err := executeRootCommand(
			t,
			deps,
			"desktop",
			"clients",
			"register",
			"--workspace",
			"w1",
			"--client",
			"browser-a",
			"--desktop",
			"d2",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("clients register error = %v", err)
		}
		listOutput, _, err := executeRootCommand(
			t,
			deps,
			"desktop",
			"clients",
			"list",
			"--workspace",
			"w1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("clients list error = %v", err)
		}
		var clients []contract.WindowManagerClientView
		decodeWindowManagerCommandJSON(t, listOutput, &clients)
		if len(clients) != 1 || clients[0].ClientID != "browser-a" {
			t.Fatalf("clients = %#v, want browser-a", clients)
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"desktop",
			"clients",
			"unregister",
			"--workspace",
			"w1",
			"--client",
			"browser-a",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("clients unregister error = %v", err)
		}
	})
}

func TestWindowManagerLayoutRawCommands(t *testing.T) {
	t.Parallel()

	// Invariant: migration verbs preserve the requested action and replacement consent.
	// Owning layer: Cobra commands; canonical suite: raw window-manager layout commands.
	t.Run("Should inspect acknowledge and retry migration without a revision", func(t *testing.T) {
		t.Parallel()
		for _, action := range []string{"status", "ack", "retry"} {
			t.Run("Should execute migration "+action, func(t *testing.T) {
				t.Parallel()
				client := newWindowManagerCommandStub()
				var called bool
				client.migrationFn = func(_ context.Context, workspace, operation string, replace bool) (windowmanager.MigrationStatus, error) {
					called = true
					wantAction := action
					if action == "status" {
						wantAction = ""
					}
					if workspace != "w1" || operation != wantAction || replace != (action == "retry") {
						t.Fatalf("migration=%s/%s/%v", workspace, operation, replace)
					}
					return windowmanager.MigrationStatus{
						State:             "migrated",
						Acknowledged:      action == "ack",
						SupersededBackups: 2,
					}, nil
				}
				args := []string{"layout", "migration", action, "--workspace", "w1", "-o", "json"}
				if action == "retry" {
					args = append(args, "--replace")
				}
				stdout, stderr, err := executeRootCommand(t, newTestDeps(t, client), args...)
				if err != nil || stderr != "" || !called {
					t.Fatalf("called=%v stderr=%q err=%v", called, stderr, err)
				}
				var status windowmanager.MigrationStatus
				decodeWindowManagerCommandJSON(t, stdout, &status)
				if status.State != "migrated" || status.Acknowledged != (action == "ack") ||
					status.SupersededBackups != 2 || status.Error != nil {
					t.Fatalf("status=%+v", status)
				}
			})
		}
	})

	t.Run("Should show retained backup counts in migration text and JSON and omit zero", func(t *testing.T) {
		t.Parallel()
		for _, count := range []int{0, 2} {
			for _, format := range []string{"json", "human"} {
				client := newWindowManagerCommandStub()
				client.migrationFn = func(context.Context, string, string, bool) (windowmanager.MigrationStatus, error) {
					return windowmanager.MigrationStatus{State: "migrated", SupersededBackups: count}, nil
				}
				stdout, stderr, err := executeRootCommand(t, newTestDeps(t, client),
					"layout", "migration", "status", "--workspace", "w1", "-o", format)
				if err != nil || stderr != "" {
					t.Fatalf("migration status format=%s stdout=%s stderr=%s error=%v", format, stdout, stderr, err)
				}
				if strings.Contains(stdout, `"superseded_backups"`) != (count > 0) ||
					strings.Contains(stdout, `"error"`) {
					t.Fatalf("migration status count=%d output=%s", count, stdout)
				}
				if format == "json" {
					var status windowmanager.MigrationStatus
					decodeWindowManagerCommandJSON(t, stdout, &status)
					if status.SupersededBackups != count || status.State != "migrated" {
						t.Fatalf("migration status=%+v", status)
					}
				}
			}
		}
	})

	t.Run("Should preview a typed raw command", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		client.previewFn = func(
			_ context.Context,
			workspace string,
			request contract.WindowManagerCommandRequest,
		) (contract.WindowManagerPreview, error) {
			if workspace != "w1" || request.CommandID != contract.WindowManagerCommandWindowZoom ||
				request.ClientID == nil || *request.ClientID != "browser-a" || string(request.Payload) != `{"window_id":"win-1"}` {
				t.Fatalf("preview request = %#v payload=%s", request, request.Payload)
			}
			return contract.WindowManagerPreview{Snapshot: windowManagerTestSnapshot(8), Changed: true}, nil
		}
		output, _, err := executeRootCommand(
			t, newTestDeps(t, client), "layout", "preview", "--workspace", "w1", "--revision", "7",
			"--client", "browser-a", "--command", "window.zoom", "--payload", `{"window_id":"win-1"}`, "-o", "json",
		)
		if err != nil {
			t.Fatalf("layout preview error = %v", err)
		}
		var preview contract.WindowManagerPreview
		decodeWindowManagerCommandJSON(t, output, &preview)
		if !preview.Changed || preview.Snapshot.Revision != 8 {
			t.Fatalf("preview = %#v, want changed revision 8", preview)
		}
	})

	t.Run("Should export validate and apply the same declarative document", func(t *testing.T) {
		t.Parallel()
		document := windowManagerTestLayoutDocument()
		path := filepath.Join(t.TempDir(), "layout.json")

		client := newWindowManagerCommandStub()
		client.exportLayoutFn = func(_ context.Context, workspace string) (contract.WindowManagerLayoutDocument, error) {
			if workspace != "w1" {
				t.Fatalf("export workspace = %q, want w1", workspace)
			}
			return document, nil
		}
		client.validateLayoutFn = func(
			_ context.Context,
			workspace string,
			request contract.WindowManagerLayoutValidationRequest,
		) (contract.WindowManagerLayoutValidationResponse, error) {
			if workspace != "w1" || request.WorkspaceID != "w1" || request.Document.WorkspaceID != "w1" {
				t.Fatalf("validation request = %#v for workspace %q", request, workspace)
			}
			return contract.WindowManagerLayoutValidationResponse{WorkspaceID: "w1", Valid: true}, nil
		}
		client.applyLayoutFn = func(
			_ context.Context,
			workspace string,
			request contract.WindowManagerLayoutReplaceRequest,
		) (contract.WindowManagerResult, error) {
			if workspace != "w1" || request.ExpectedRevision == nil || *request.ExpectedRevision != 7 ||
				request.Document.WorkspaceID != "w1" {
				t.Fatalf("apply request = %#v for workspace %q", request, workspace)
			}
			return windowManagerTestResult(), nil
		}
		deps := newTestDeps(t, client)

		exportOutput, _, err := executeRootCommand(t, deps, "layout", "export", "--workspace", "w1", "-o", "json")
		if err != nil {
			t.Fatalf("layout export error = %v", err)
		}
		var exported contract.WindowManagerLayoutDocument
		decodeWindowManagerCommandJSON(t, exportOutput, &exported)
		if exported.WorkspaceID != "w1" || exported.Version != windowmanager.SnapshotVersion {
			t.Fatalf("exported = %#v, want current schema for workspace w1", exported)
		}
		if err := os.WriteFile(path, []byte(exportOutput), 0o600); err != nil {
			t.Fatalf("write exported layout document: %v", err)
		}
		validationOutput, _, err := executeRootCommand(
			t, deps, "layout", "validate", "--workspace", "w1", "--file", path, "-o", "json",
		)
		if err != nil {
			t.Fatalf("layout validate error = %v", err)
		}
		var validation contract.WindowManagerLayoutValidationResponse
		decodeWindowManagerCommandJSON(t, validationOutput, &validation)
		if !validation.Valid || validation.WorkspaceID != "w1" {
			t.Fatalf("layout validation = %#v, want valid workspace w1", validation)
		}

		applyOutput, _, err := executeRootCommand(
			t,
			deps,
			"layout",
			"apply",
			"--workspace",
			"w1",
			"--revision",
			"7",
			"--file",
			path,
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("layout apply error = %v", err)
		}
		var applied contract.WindowManagerResult
		decodeWindowManagerCommandJSON(t, applyOutput, &applied)
		if !applied.Applied || applied.Snapshot.Revision != 8 {
			t.Fatalf("layout apply result = %#v, want applied revision 8", applied)
		}
	})

	t.Run("Should render diagnostic codes paths and messages for an invalid layout", func(t *testing.T) {
		t.Parallel()
		document := windowManagerTestLayoutDocument()
		data, err := json.Marshal(document)
		if err != nil {
			t.Fatalf("json.Marshal(layout document) error = %v", err)
		}
		path := filepath.Join(t.TempDir(), "invalid-layout.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatalf("os.WriteFile(layout document) error = %v", err)
		}
		client := newWindowManagerCommandStub()
		client.validateLayoutFn = func(
			context.Context,
			string,
			contract.WindowManagerLayoutValidationRequest,
		) (contract.WindowManagerLayoutValidationResponse, error) {
			return contract.WindowManagerLayoutValidationResponse{
				WorkspaceID: "w1",
				Valid:       false,
				Diagnostics: []windowmanager.Diagnostic{{
					Code:    "window_manager_duplicate_window",
					Path:    "desktops[0].groups[0].root.children[1]",
					Message: "window win-1 appears more than once",
				}},
			}, nil
		}
		output, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"layout",
			"validate",
			"--workspace",
			"w1",
			"--file",
			path,
		)
		if err != nil {
			t.Fatalf("layout validate error = %v", err)
		}
		for _, fragment := range []string{
			"window_manager_duplicate_window",
			"desktops[0].groups[0].root.children[1]",
			"window win-1 appears more than once",
		} {
			if !strings.Contains(output, fragment) {
				t.Fatalf("layout validation output = %q, want %q", output, fragment)
			}
		}
	})
}

func TestWindowManagerWatchAndErrors(t *testing.T) {
	t.Parallel()

	t.Run("Should emit the snapshot fence before later events as JSON lines", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		client.watchFn = func(
			_ context.Context,
			workspace string,
			clientID *windowmanager.ClientID,
			after *contract.WindowManagerRevision,
			handlers WindowManagerStreamHandlers,
		) error {
			if workspace != "w1" || clientID != nil || after == nil || *after != 4 {
				t.Fatalf("watch workspace/client/after = %q/%v/%v, want w1/nil/4", workspace, clientID, after)
			}
			if err := handlers.Snapshot(contract.WindowManagerSnapshotFrame{
				Type: contract.WindowManagerFrameSnapshot, WorkspaceID: "w1", Revision: 7,
				Snapshot: windowManagerTestSnapshot(7),
			}); err != nil {
				return err
			}
			return handlers.Event(contract.WindowManagerEventFrame{
				Type: contract.WindowManagerFrameEvent, WorkspaceID: "w1", Revision: 8,
				Event: contract.WindowManagerEvent{
					WorkspaceID: "w1",
					Revision:    8,
					CommandID:   contract.WindowManagerCommandDesktopCreate,
				},
			})
		}
		output, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"layout",
			"watch",
			"--workspace",
			"w1",
			"--after-revision",
			"4",
			"-o",
			"jsonl",
		)
		if err != nil {
			t.Fatalf("layout watch error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(output), "\n")
		if len(lines) != 2 {
			t.Fatalf("watch output = %q, want snapshot and event", output)
		}
		var first, second struct {
			Type string `json:"type"`
		}
		decodeWindowManagerCommandJSON(t, lines[0], &first)
		decodeWindowManagerCommandJSON(t, lines[1], &second)
		if first.Type != contract.WindowManagerFrameSnapshot || second.Type != contract.WindowManagerFrameEvent {
			t.Fatalf("watch frame order = %q then %q", first.Type, second.Type)
		}
	})

	t.Run("Should emit a bound client fence and presentation frame as JSON lines", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		client.watchFn = func(
			_ context.Context,
			workspace string,
			clientID *windowmanager.ClientID,
			after *contract.WindowManagerRevision,
			handlers WindowManagerStreamHandlers,
		) error {
			if workspace != "w1" || clientID == nil || *clientID != "browser-a" || after != nil {
				t.Fatalf("watch workspace/client/after = %q/%v/%v, want w1/browser-a/nil", workspace, clientID, after)
			}
			view := windowManagerTestClientView("browser-a")
			view.PresentationRevision = 3
			if err := handlers.Snapshot(contract.WindowManagerSnapshotFrame{
				Type: contract.WindowManagerFrameSnapshot, WorkspaceID: "w1", Revision: 7,
				Snapshot: windowManagerTestSnapshot(7), Client: &view,
			}); err != nil {
				return err
			}
			view.PresentationRevision = 4
			return handlers.Client(contract.WindowManagerClientFrame{
				Type: contract.WindowManagerFrameClient, WorkspaceID: "w1", Revision: 7, Client: view,
			})
		}
		output, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"layout",
			"watch",
			"--workspace",
			"w1",
			"--client",
			"browser-a",
			"-o",
			"jsonl",
		)
		if err != nil {
			t.Fatalf("layout watch error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(output), "\n")
		if len(lines) != 2 {
			t.Fatalf("watch output = %q, want snapshot and client frame", output)
		}
		var fence contract.WindowManagerSnapshotFrame
		decodeWindowManagerCommandJSON(t, lines[0], &fence)
		var frame contract.WindowManagerClientFrame
		decodeWindowManagerCommandJSON(t, lines[1], &frame)
		if fence.Client == nil || fence.Client.PresentationRevision != 3 ||
			frame.Type != contract.WindowManagerFrameClient || frame.Client.PresentationRevision != 4 {
			t.Fatalf("bound watch frames = %#v / %#v", fence, frame)
		}
	})

	t.Run("Should render revision conflicts as structured errors", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		current := contract.WindowManagerRevision(9)
		client.executeFn = func(
			context.Context,
			string,
			contract.WindowManagerCommandRequest,
		) (contract.WindowManagerResult, error) {
			return contract.WindowManagerResult{}, &windowManagerAPIError{
				statusCode: http.StatusConflict,
				payload: contract.WindowManagerErrorPayload{
					Error: "revision conflict", Code: contract.WindowManagerErrorRevisionConflict,
					WorkspaceID: "w1", CurrentRevision: &current,
				},
			}
		}
		exitCode, _, stderr := executeRootCommandWithExit(
			t, newTestDeps(t, client), "desktop", "create", "--workspace", "w1", "--revision", "7", "-o", "json",
		)
		if exitCode == 0 {
			t.Fatalf("exit code = 0; stderr=%s", stderr)
		}
		var payload contract.WindowManagerErrorPayload
		decodeWindowManagerCommandJSON(t, stderr, &payload)
		if payload.Code != contract.WindowManagerErrorRevisionConflict || payload.CurrentRevision == nil ||
			*payload.CurrentRevision != 9 {
			t.Fatalf("error payload = %#v, want conflict at revision 9", payload)
		}
	})

	t.Run("Should preserve deterministic tab error codes and fail the command", func(t *testing.T) {
		t.Parallel()
		client := newWindowManagerCommandStub()
		client.executeFn = func(
			context.Context,
			string,
			contract.WindowManagerCommandRequest,
		) (contract.WindowManagerResult, error) {
			return contract.WindowManagerResult{}, &windowManagerAPIError{
				statusCode: http.StatusUnprocessableEntity,
				payload: contract.WindowManagerErrorPayload{
					Error:       string(contract.WindowManagerErrorNotStacked),
					Code:        contract.WindowManagerErrorNotStacked,
					WorkspaceID: "w1",
				},
			}
		}
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, client),
			"window", "activate", "win-1", "--workspace", "w1", "--revision", "7", "-o", "json",
		)
		if exitCode == 0 {
			t.Fatalf("exit code = 0; stderr=%s", stderr)
		}
		var payload contract.WindowManagerErrorPayload
		decodeWindowManagerCommandJSON(t, stderr, &payload)
		if payload.Code != contract.WindowManagerErrorNotStacked ||
			payload.Error != string(contract.WindowManagerErrorNotStacked) {
			t.Fatalf("error payload = %#v", payload)
		}
	})
}

func TestWindowManagerCommandsRejectInvalidInputBeforeTransport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		args          []string
		wantKind      windowManagerCLIValidationKind
		wantField     string
		wantError     string
		wantJSONCause bool
	}{
		{
			name:      "Should require revisions for mutations",
			args:      []string{"desktop", "create", "--workspace", "w1"},
			wantKind:  windowManagerCLIValidationRequired,
			wantField: cliRevisionKey,
			wantError: "--revision is required",
		},
		{
			name:     "Should require a client for desktop switching",
			args:     []string{"desktop", "switch", "--workspace", "w1", "--revision", "1", "--id", "d2"},
			wantKind: windowManagerCLIValidationRequired, wantField: windowManagerClientFlag,
			wantError: "--client is required for presentation commands",
		},
		{
			name: "Should reject ambiguous focus targets",
			args: []string{
				"window",
				"focus",
				"--workspace",
				"w1",
				"--revision",
				"1",
				"--client",
				"c1",
				"--id",
				"win-1",
				"--direction",
				"left",
			},
			wantKind: windowManagerCLIValidationConflicting, wantField: "focus_target",
			wantError: "exactly one of --id or --direction is required",
		},
		{
			name: "Should require a structural move target",
			args: []string{
				"window",
				"move",
				"--workspace",
				"w1",
				"--revision",
				"1",
				"--id",
				"win-1",
				"--desktop",
				"d1",
				"--placement",
				"left",
			},
			wantKind: windowManagerCLIValidationRequired, wantField: "target",
			wantError: "--target or --tab is required for structural placement",
		},
		{
			name: "Should reject rectangles outside the unit square",
			args: []string{
				"window",
				"open",
				"--workspace",
				"w1",
				"--revision",
				"1",
				"--app",
				"tasks",
				"--rect",
				"0.8,0.8,0.5,0.5",
				"--pathname",
				"/tasks",
				"--search-json",
				`{}`,
			},
			wantKind: windowManagerCLIValidationOutOfBounds, wantField: windowManagerRectFlag,
			wantError: "contained in the normalized unit square",
		},
		{
			name: "Should require a pathname when opening a window",
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "1", "--app", "tasks",
				"--search-json", `{}`,
			},
			wantKind: windowManagerCLIValidationRequired, wantField: windowManagerPathnameFlag,
			wantError: "--pathname is required",
		},
		{
			name: "Should reject external navigation pathnames",
			args: []string{
				"window", "navigate", "--workspace", "w1", "--revision", "1", "--id", "win-1",
				"--pathname", "//example.com/tasks", "--search-json", `{}`,
			},
			wantKind: windowManagerCLIValidationInvalidValue, wantField: windowManagerPathnameFlag,
			wantError: "invalid window route",
		},
		{
			name: "Should reject non-object navigation search state",
			args: []string{
				"window", "navigate", "--workspace", "w1", "--revision", "1", "--id", "win-1",
				"--pathname", "/tasks", "--search-json", `[]`,
			},
			wantKind: windowManagerCLIValidationInvalidValue, wantField: windowManagerSearchJSONFlag,
			wantError:     "decode --search-json",
			wantJSONCause: true,
		},
		{
			name: "Should reject route flags while popping navigation",
			args: []string{
				"window", "navigate", "--workspace", "w1", "--revision", "1", "--id", "win-1",
				"--mode", "pop", "--pathname", "/tasks", "--search-json", `{}`,
			},
			wantKind: windowManagerCLIValidationConflicting, wantField: "mode",
			wantError: "--mode pop cannot be combined with route flags",
		},
		{
			name: "Should reject an unsupported navigation mode",
			args: []string{
				"window", "navigate", "--workspace", "w1", "--revision", "1", "--id", "win-1", "--mode", "teleport",
			},
			wantKind: windowManagerCLIValidationInvalidValue, wantField: "mode",
			wantError: "unsupported --mode",
		},
		{
			name: "Should reject minimize with a group close scope",
			args: []string{
				"window", "close", "--workspace", "w1", "--revision", "1", "--id", "win-1",
				"--minimize", "--scope", "group",
			},
			wantKind: windowManagerCLIValidationConflicting, wantField: "scope",
			wantError: "--minimize cannot be combined with a non-tab --scope",
		},
		{
			name: "Should reject malformed window group lists",
			args: []string{
				"window", "group", "--workspace", "w1", "--revision", "1", "--target", "win-1",
				"--windows", "win-2,,win-3",
			},
			wantKind: windowManagerCLIValidationInvalidValue, wantField: "windows",
			wantError: "non-empty comma-separated IDs",
		},
		{
			name: "Should reject unknown preview commands",
			args: []string{
				"layout",
				"preview",
				"--workspace",
				"w1",
				"--revision",
				"1",
				"--command",
				"window.teleport",
				"--payload",
				`{}`,
			},
			wantKind: windowManagerCLIValidationUnsupported, wantField: "command",
			wantError: "unsupported --command",
		},
		{
			name: "Should reject mixed resource and inline arrangement modes",
			args: []string{
				"layout", "arrange", "--workspace", "w1", "--revision", "1", "--resource", "focused-work",
				"--desktop", "d1",
			},
			wantKind: windowManagerCLIValidationConflicting, wantField: windowManagerResourceFlag,
			wantError: "--resource cannot be combined with --desktop",
		},
		{
			name: "Should reject keep-frames with a declarative resource",
			args: []string{
				"layout", "arrange", "--workspace", "w1", "--revision", "1", "--resource", "focused-work",
				"--keep-frames",
			},
			wantKind: windowManagerCLIValidationConflicting, wantField: windowManagerResourceFlag,
			wantError: "--resource cannot be combined with --keep-frames",
		},
		{
			name: "Should reject incomplete inline arrangement mode",
			args: []string{
				"layout", "arrange", "--workspace", "w1", "--revision", "1", "--desktop", "d1", "--window", "win-1",
			},
			wantKind: windowManagerCLIValidationRequired, wantField: windowManagerArrangementFlag,
			wantError: "--arrangement is required",
		},
		{
			name: "Should reject an explicitly blank client registration",
			args: []string{
				"desktop", "clients", "register", "--workspace", "w1", "--client", " ",
			},
			wantKind:  windowManagerCLIValidationInvalidValue,
			wantField: windowManagerClientFlag,
			wantError: "--client must not be blank",
		},
		{
			name: "Should reject an explicit false tiled flag during restore",
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "1", "--restore", "win-1", "--tiled=false",
			},
			wantKind:  windowManagerCLIValidationConflicting,
			wantField: "restore",
			wantError: "--restore cannot be combined with new-window flags",
		},
		{
			name: "Should reject an edge without a tiled insert",
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "1", "--app", "tasks",
				"--pathname", "/tasks", "--search-json", "{}", "--edge", "bottom",
			},
			wantKind:  windowManagerCLIValidationRequired,
			wantField: "tiled",
			wantError: "--edge requires --tiled",
		},
		{
			name: "Should reject an unknown edge",
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "1", "--app", "tasks",
				"--pathname", "/tasks", "--search-json", "{}", "--tiled", "--edge", "center",
			},
			wantKind:  windowManagerCLIValidationInvalidValue,
			wantField: "edge",
			wantError: "--edge must be left, right, top or bottom",
		},
		{
			name: "Should reject an edge during restore",
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "1", "--restore", "win-1", "--edge", "right",
			},
			wantKind:  windowManagerCLIValidationConflicting,
			wantField: "restore",
			wantError: "--restore cannot be combined with new-window flags",
		},
		{
			name: "Should reject a stack target during restore",
			args: []string{
				"window", "open", "--workspace", "w1", "--revision", "1", "--restore", "win-1",
				"--stack-target", "win-2",
			},
			wantKind:  windowManagerCLIValidationConflicting,
			wantField: "restore",
			wantError: "--restore cannot be combined with new-window flags",
		},
		{
			name: "Should reject simultaneous window and tab targets",
			args: []string{
				"window", "move", "--workspace", "w1", "--revision", "1", "--id", "win-1",
				"--desktop", "d2", "--group", "--target", "win-2", "--tab", "tab-2",
			},
			wantKind:  windowManagerCLIValidationConflicting,
			wantField: "tab",
			wantError: "--tab and --target are mutually exclusive",
		},
		{
			name: "Should reject structural group placement without a target",
			args: []string{
				"window", "move", "--workspace", "w1", "--revision", "1", "--id", "win-1",
				"--desktop", "d2", "--group", "--placement", "right",
			},
			wantKind:  windowManagerCLIValidationRequired,
			wantField: automationTargetKey,
			wantError: "--target or --tab is required for structural placement",
		},
		{
			name: "Should reject a blank tab target",
			args: []string{
				"window",
				"move",
				"--workspace",
				"w1",
				"--revision",
				"1",
				"--id",
				"win-1",
				"--desktop",
				"d2",
				"--tab",
				" ",
			},
			wantKind:  windowManagerCLIValidationInvalidValue,
			wantField: "tab",
			wantError: "--tab must not be blank",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			called := false
			client := newWindowManagerCommandStub()
			client.executeFn = func(
				context.Context,
				string,
				contract.WindowManagerCommandRequest,
			) (contract.WindowManagerResult, error) {
				called = true
				return contract.WindowManagerResult{}, errors.New("unexpected execute")
			}
			client.previewFn = func(
				context.Context,
				string,
				contract.WindowManagerCommandRequest,
			) (contract.WindowManagerPreview, error) {
				called = true
				return contract.WindowManagerPreview{}, errors.New("unexpected preview")
			}
			_, _, err := executeRootCommand(t, newTestDeps(t, client), tt.args...)
			if err == nil {
				t.Fatal("command error = nil, want validation error")
			}

			validationErr, validationErrMatched := errors.AsType[*windowManagerCLIValidationError](err)
			if !validationErrMatched {
				t.Fatalf("command error = %T, want *windowManagerCLIValidationError", err)
			}
			if validationErr.Kind != tt.wantKind || validationErr.Field != tt.wantField {
				t.Fatalf(
					"validation identity = %q/%q, want %q/%q",
					validationErr.Kind,
					validationErr.Field,
					tt.wantKind,
					tt.wantField,
				)
			}
			if !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("command error = %q, want fragment %q", err, tt.wantError)
			}
			if tt.wantJSONCause {
				jsonErr, ok := errors.AsType[*json.UnmarshalTypeError](err)
				if !ok {
					t.Fatalf("command error = %v, want *json.UnmarshalTypeError", err)
				}
				if jsonErr.Value != "array" || jsonErr.Type.Kind() != reflect.Map {
					t.Fatalf(
						"JSON type error = value %q into %v, want array into map",
						jsonErr.Value,
						jsonErr.Type,
					)
				}
			}
			if called {
				t.Fatal("transport was called for invalid input")
			}
		})
	}
}

func TestWindowManagerHardCutCommandTree(t *testing.T) {
	t.Parallel()

	t.Run("Should expose only the new root command groups", func(t *testing.T) {
		t.Parallel()

		cmd := newRootCommand(commandDeps{}.withDefaults())
		if found, _, err := cmd.Find([]string{"desktop-state"}); err == nil && found != nil &&
			found.Name() == "desktop-state" {
			t.Fatal("legacy desktop-state command remains registered")
		}
	})
}

type windowManagerCommandStub struct {
	*stubClient
	migrationFn func(context.Context, string, string, bool) (windowmanager.MigrationStatus, error)
	snapshotFn  func(context.Context, string) (contract.WindowManagerSnapshot, error)
	previewFn   func(
		context.Context,
		string,
		contract.WindowManagerCommandRequest,
	) (contract.WindowManagerPreview, error)
	executeFn func(
		context.Context,
		string,
		contract.WindowManagerCommandRequest,
	) (contract.WindowManagerResult, error)
	listClientsFn    func(context.Context, string) (contract.WindowManagerClientsResponse, error)
	registerClientFn func(
		context.Context,
		string,
		contract.WindowManagerClientRegistration,
	) (contract.WindowManagerClientView, error)
	unregisterClientFn func(context.Context, string, string) error
	exportLayoutFn     func(context.Context, string) (contract.WindowManagerLayoutDocument, error)
	listProfilesFn     func(context.Context, string) (contract.ResourcesResponse, error)
	putProfileFn       func(
		context.Context,
		string,
		string,
		contract.PutResourceRequest,
	) (contract.ResourceResponse, error)
	deleteProfileFn  func(context.Context, string, string, contract.DeleteResourceRequest) error
	validateLayoutFn func(
		context.Context,
		string,
		contract.WindowManagerLayoutValidationRequest,
	) (contract.WindowManagerLayoutValidationResponse, error)
	applyLayoutFn func(
		context.Context,
		string,
		contract.WindowManagerLayoutReplaceRequest,
	) (contract.WindowManagerResult, error)
	watchFn func(
		context.Context,
		string,
		*windowmanager.ClientID,
		*contract.WindowManagerRevision,
		WindowManagerStreamHandlers,
	) error
}

func newWindowManagerCommandStub() *windowManagerCommandStub {
	return &windowManagerCommandStub{stubClient: &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			return WorkspaceDetailRecord{
				Workspace: WorkspaceRecord{ID: strings.TrimSpace(ref), RootDir: "/workspace/project"},
			}, nil
		},
	}}
}

func (s *windowManagerCommandStub) WindowManagerMigration(
	ctx context.Context,
	workspace, action string,
	replace bool,
) (windowmanager.MigrationStatus, error) {
	if s.migrationFn == nil {
		return windowmanager.MigrationStatus{}, errors.New("unexpected WindowManagerMigration call")
	}
	return s.migrationFn(ctx, workspace, action, replace)
}

func (s *windowManagerCommandStub) GetWindowManagerSnapshot(
	ctx context.Context,
	workspace string,
) (contract.WindowManagerSnapshot, error) {
	if s.snapshotFn == nil {
		return contract.WindowManagerSnapshot{}, errors.New("unexpected GetWindowManagerSnapshot call")
	}
	return s.snapshotFn(ctx, workspace)
}

func (s *windowManagerCommandStub) PreviewWindowManagerCommand(
	ctx context.Context,
	workspace string,
	request contract.WindowManagerCommandRequest,
) (contract.WindowManagerPreview, error) {
	if s.previewFn == nil {
		return contract.WindowManagerPreview{}, errors.New("unexpected PreviewWindowManagerCommand call")
	}
	return s.previewFn(ctx, workspace, request)
}

func (s *windowManagerCommandStub) ExecuteWindowManagerCommand(
	ctx context.Context,
	workspace string,
	request contract.WindowManagerCommandRequest,
) (contract.WindowManagerResult, error) {
	if s.executeFn == nil {
		return contract.WindowManagerResult{}, errors.New("unexpected ExecuteWindowManagerCommand call")
	}
	return s.executeFn(ctx, workspace, request)
}

func (s *windowManagerCommandStub) ListWindowManagerClients(
	ctx context.Context,
	workspace string,
) (contract.WindowManagerClientsResponse, error) {
	if s.listClientsFn == nil {
		return contract.WindowManagerClientsResponse{}, errors.New("unexpected ListWindowManagerClients call")
	}
	return s.listClientsFn(ctx, workspace)
}

func (s *windowManagerCommandStub) RegisterWindowManagerClient(
	ctx context.Context,
	workspace string,
	request contract.WindowManagerClientRegistration,
) (contract.WindowManagerClientView, error) {
	if s.registerClientFn == nil {
		return contract.WindowManagerClientView{}, errors.New("unexpected RegisterWindowManagerClient call")
	}
	return s.registerClientFn(ctx, workspace, request)
}

func (s *windowManagerCommandStub) UnregisterWindowManagerClient(
	ctx context.Context,
	workspace string,
	clientID string,
) error {
	if s.unregisterClientFn == nil {
		return errors.New("unexpected UnregisterWindowManagerClient call")
	}
	return s.unregisterClientFn(ctx, workspace, clientID)
}

func (s *windowManagerCommandStub) ExportWindowManagerLayout(
	ctx context.Context,
	workspace string,
) (contract.WindowManagerLayoutDocument, error) {
	if s.exportLayoutFn == nil {
		return contract.WindowManagerLayoutDocument{}, errors.New("unexpected ExportWindowManagerLayout call")
	}
	return s.exportLayoutFn(ctx, workspace)
}

func (s *windowManagerCommandStub) ValidateWindowManagerLayout(
	ctx context.Context,
	workspace string,
	request contract.WindowManagerLayoutValidationRequest,
) (contract.WindowManagerLayoutValidationResponse, error) {
	if s.validateLayoutFn == nil {
		return contract.WindowManagerLayoutValidationResponse{}, errors.New(
			"unexpected ValidateWindowManagerLayout call",
		)
	}
	return s.validateLayoutFn(ctx, workspace, request)
}

func (s *windowManagerCommandStub) ApplyWindowManagerLayout(
	ctx context.Context,
	workspace string,
	request contract.WindowManagerLayoutReplaceRequest,
) (contract.WindowManagerResult, error) {
	if s.applyLayoutFn == nil {
		return contract.WindowManagerResult{}, errors.New("unexpected ApplyWindowManagerLayout call")
	}
	return s.applyLayoutFn(ctx, workspace, request)
}

func (s *windowManagerCommandStub) ListWindowManagerLayoutProfiles(
	ctx context.Context,
	workspace string,
) (contract.ResourcesResponse, error) {
	if s.listProfilesFn == nil {
		return contract.ResourcesResponse{}, errors.New("unexpected ListWindowManagerLayoutProfiles call")
	}
	return s.listProfilesFn(ctx, workspace)
}

func (s *windowManagerCommandStub) PutWindowManagerLayoutProfile(
	ctx context.Context,
	workspace string,
	profileID string,
	request contract.PutResourceRequest,
) (contract.ResourceResponse, error) {
	if s.putProfileFn == nil {
		return contract.ResourceResponse{}, errors.New("unexpected PutWindowManagerLayoutProfile call")
	}
	return s.putProfileFn(ctx, workspace, profileID, request)
}

func (s *windowManagerCommandStub) DeleteWindowManagerLayoutProfile(
	ctx context.Context,
	workspace string,
	profileID string,
	request contract.DeleteResourceRequest,
) error {
	if s.deleteProfileFn == nil {
		return errors.New("unexpected DeleteWindowManagerLayoutProfile call")
	}
	return s.deleteProfileFn(ctx, workspace, profileID, request)
}

func (s *windowManagerCommandStub) WatchWindowManager(
	ctx context.Context,
	workspace string,
	clientID *windowmanager.ClientID,
	after *contract.WindowManagerRevision,
	handlers WindowManagerStreamHandlers,
) error {
	if s.watchFn == nil {
		return errors.New("unexpected WatchWindowManager call")
	}
	return s.watchFn(ctx, workspace, clientID, after, handlers)
}

func windowManagerTestSnapshot(revision contract.WindowManagerRevision) contract.WindowManagerSnapshot {
	return contract.WindowManagerSnapshot{
		Version: windowmanager.SnapshotVersion, WorkspaceID: "w1", Revision: revision,
		Desktops: []contract.WindowManagerDesktop{
			{
				ID:    "d1",
				Name:  "Desktop 1",
				Order: 0,
				Tabs: []contract.WindowManagerTab{
					{
						ID: "tab-win-1",
						Root: contract.WindowManagerLayoutNode{
							ID:       "leaf-1",
							Kind:     windowmanager.NodeKindLeaf,
							WindowID: new(windowmanager.WindowID("win-1")),
						},
					},
				},
				ActiveTabID: "tab-win-1",
			},
			{
				ID:    "d2",
				Name:  "Desktop 2",
				Order: 1,
				Tabs: []contract.WindowManagerTab{
					{
						ID: "tab-win-2",
						Root: contract.WindowManagerLayoutNode{
							ID:       "leaf-2",
							Kind:     windowmanager.NodeKindLeaf,
							WindowID: new(windowmanager.WindowID("win-2")),
						},
					},
				},
				ActiveTabID: "tab-win-2",
			},
		},
		Windows: map[string]contract.WindowManagerWindow{
			"win-2": {
				ID: "win-2", App: "settings", Route: windowmanager.RouteIntent{
					Pathname: "/settings", Search: windowmanager.RouteSearch{},
				}, DesktopID: "d2", TabID: "tab-win-2",
			},
			"win-1": {
				ID: "win-1", App: "tasks", Route: windowmanager.RouteIntent{
					Pathname: "/tasks", Search: windowmanager.RouteSearch{},
				}, DesktopID: "d1", TabID: "tab-win-1",
			},
		},
		UpdatedAt: time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC),
	}
}

func windowManagerTestResult() contract.WindowManagerResult {
	return contract.WindowManagerResult{Snapshot: windowManagerTestSnapshot(8), Applied: true}
}

func windowManagerTestClientView(clientID windowmanager.ClientID) contract.WindowManagerClientView {
	return contract.WindowManagerClientView{
		WorkspaceID: "w1", ClientID: clientID, ActiveDesktopID: "d2",
		FocusOrder: []windowmanager.WindowID{}, ConnectedAt: time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC),
	}
}

func windowManagerTestLayoutDocument() contract.WindowManagerLayoutDocument {
	snapshot := windowManagerTestSnapshot(7)
	return contract.WindowManagerLayoutDocument{
		Version: snapshot.Version, WorkspaceID: snapshot.WorkspaceID,
		Desktops: snapshot.Desktops, Windows: snapshot.Windows, Overrides: snapshot.Overrides,
	}
}

func decodeWindowManagerCommandRoute(
	t *testing.T,
	commandID contract.WindowManagerCommandID,
	payload json.RawMessage,
) windowmanager.RouteIntent {
	t.Helper()
	switch commandID {
	case contract.WindowManagerCommandWindowOpen:
		var decoded contract.WindowManagerOpenWindowPayload
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatalf("decode window.open payload: %v", err)
		}
		return decoded.Window.Route
	case contract.WindowManagerCommandWindowNavigate:
		var decoded contract.WindowManagerNavigateWindowPayload
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatalf("decode window.navigate payload: %v", err)
		}
		return decoded.Route
	default:
		t.Fatalf("command %q does not carry a route", commandID)
		return windowmanager.RouteIntent{}
	}
}

func windowManagerJSONEqual(left []byte, right []byte) bool {
	var leftValue any
	if err := json.Unmarshal(left, &leftValue); err != nil {
		return false
	}
	var rightValue any
	if err := json.Unmarshal(right, &rightValue); err != nil {
		return false
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func decodeWindowManagerCommandJSON(t *testing.T, value string, target any) {
	t.Helper()
	if err := json.Unmarshal([]byte(strings.TrimSpace(value)), target); err != nil {
		t.Fatalf("decode JSON: %v; value=%q", err, value)
	}
}

// IT-011: Cobra flags, warning channels and real command reduction share this CLI suite.
func TestWindowManagerTabCLICompatibility(t *testing.T) {
	t.Run("Should warn for float and execute tab reorder and default move", func(t *testing.T) {
		t.Parallel()
		manager, err := windowmanager.NewService(
			windowmanager.NewMemoryRepository(),
			windowmanager.NewMemoryWorkspaceResolver("w1"),
			nil,
			windowmanager.DefaultConfig(),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Close(); err != nil {
				t.Error(err)
			}
		})
		client := newWindowManagerCommandStub()
		client.executeFn = func(ctx context.Context, workspace string, wire contract.WindowManagerCommandRequest) (contract.WindowManagerResult, error) {
			request, err := wire.Domain(windowmanager.WorkspaceID(workspace))
			if err != nil {
				return contract.WindowManagerResult{}, err
			}
			result, err := manager.Execute(ctx, request)
			if err != nil {
				return contract.WindowManagerResult{}, err
			}
			return contract.WindowManagerResultFromDomain(&result)
		}
		deps := newTestDeps(t, client)
		run := func(args ...string) (contract.WindowManagerResult, string) {
			t.Helper()
			snapshot, err := manager.Snapshot(t.Context(), "w1")
			if err != nil {
				t.Fatal(err)
			}
			args = append(args, "--workspace", "w1", "--revision", fmt.Sprint(snapshot.Revision), "-o", "json")
			stdout, stderr, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("%v: %v; stderr=%s", args, err, stderr)
			}
			var result contract.WindowManagerResult
			if err := json.Unmarshal([]byte(stdout), &result); err != nil {
				t.Fatalf("stdout not JSON: %s: %v", stdout, err)
			}
			return result, stderr
		}
		opened, _ := run(
			"window",
			"open",
			"--id",
			"win-a",
			"--app",
			"terminal",
			"--pathname",
			"/terminal/a",
			"--search-json",
			"{}",
		)
		desktop := string(opened.Snapshot.Windows["win-a"].DesktopID)
		opened, _ = run(
			"window",
			"open",
			"--id",
			"win-b",
			"--app",
			"terminal",
			"--pathname",
			"/terminal/b",
			"--search-json",
			"{}",
		)
		before := opened.Snapshot.Revision
		noOp, warning := run("window", "float", "--id", "win-a")
		wantWarning := "warning: `window float` is deprecated and does nothing; floating windows were removed. It will be deleted in v0.8.0.\n"
		if warning != wantWarning || noOp.Applied || noOp.Snapshot.Revision != before || len(noOp.Deprecations) != 1 {
			t.Fatalf("no-op=%+v stderr=%q", noOp, warning)
		}
		reordered, warning := run("window", "reorder", "win-b", "--index", "0")
		if warning != "" || !reordered.Applied ||
			reordered.Snapshot.Desktops[0].Tabs[0].ID != reordered.Snapshot.Windows["win-b"].TabID {
			t.Fatalf("reorder=%+v stderr=%q", reordered, warning)
		}
		split, _ := run(
			"window",
			"move",
			"--id",
			"win-b",
			"--desktop",
			desktop,
			"--target",
			"win-a",
			"--placement",
			"right",
		)
		if split.Snapshot.Windows["win-a"].TabID != split.Snapshot.Windows["win-b"].TabID {
			t.Fatal("split did not join tab")
		}
		unsplit, warning := run("window", "move", "--id", "win-b", "--desktop", desktop)
		if warning != "" || len(unsplit.Deprecations) != 0 ||
			unsplit.Snapshot.Windows["win-a"].TabID == unsplit.Snapshot.Windows["win-b"].TabID {
			t.Fatalf("default move=%+v stderr=%q", unsplit, warning)
		}
	})
}

func TestWindowManagerReportLanguage(t *testing.T) {
	t.Run("Should translate the layout heading without changing the document", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		document := windowManagerTestLayoutDocument()
		document.Desktops[0].Name = "active"
		got, err := windowManagerLayoutDocumentBundle(document).human()
		if err != nil || !strings.HasPrefix(got, "Layout de janelas\n\n") {
			t.Fatalf("document = %q, %v", got, err)
		}
		var decoded contract.WindowManagerLayoutDocument
		if err := json.Unmarshal([]byte(strings.TrimPrefix(got, "Layout de janelas\n\n")), &decoded); err != nil ||
			len(decoded.Desktops) == 0 || decoded.Desktops[0].Name != "active" {
			t.Fatalf("layout = %+v, %v", decoded, err)
		}
	})
	t.Run("Should translate window flags but preserve routes and machine timestamps", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		windows := windowManagerWindowListBundle(windowManagerTestSnapshot(7))
		got, err := windows.human()
		if err != nil || !strings.Contains(got, "sim") || !strings.Contains(got, "não") ||
			!strings.Contains(got, "/settings") {
			t.Fatalf("windows = %q, %v", got, err)
		}
		toon, err := windows.toon()
		if err != nil || !strings.Contains(toon, "true,false,1,/settings") {
			t.Fatalf("windows TOON = %q, %v", toon, err)
		}
		clients := windowManagerClientListBundle(
			[]contract.WindowManagerClientView{windowManagerTestClientView("active")},
		)
		got, err = clients.human()
		if err != nil || !strings.Contains(got, "active") || !strings.Contains(got, "22/07/2026 12:00:00 +00:00") {
			t.Fatalf("clients = %q, %v", got, err)
		}
		toon, err = clients.toon()
		if err != nil || !strings.Contains(toon, "2026-07-22T12:00:00Z") {
			t.Fatalf("clients TOON = %q, %v", toon, err)
		}
	})
}

func TestWindowManagerInputLanguage(t *testing.T) {
	t.Run("Should retain the validation kind and field when the flag guidance changes", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, newWindowManagerCommandStub())
		_, _, err := executeRootCommand(t, deps, "desktop", "create", "--workspace", "w1")
		validation, ok := errors.AsType[*windowManagerCLIValidationError](err)
		if !ok || validation.Kind != windowManagerCLIValidationRequired || validation.Field != cliRevisionKey ||
			!strings.Contains(err.Error(), "--revision is required") {
			t.Fatalf("validation = %v", err)
		}
		message, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(message, "informe --revision") {
			t.Fatalf("revision message = %q", message)
		}
	})
	t.Run("Should preserve the coordinate and flag in translated rectangle errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseWindowManagerRectValue("rect", "0,active,1,1")
		if err == nil || !strings.Contains(err.Error(), "coordinate") {
			t.Fatalf("rectangle error = %v", err)
		}
		message, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(message, "coordenada de --rect") || !strings.Contains(message, "\"active\"") {
			t.Fatalf("rectangle message = %q", message)
		}
	})
}

func TestWindowManagerStreamLanguage(t *testing.T) {
	t.Run("Should preserve revisions and command IDs in the translated stream", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd, output := newOutputTestCommand(t, OutputHuman)
		handlers := windowManagerStreamHandlers(cmd, OutputHuman)
		if err := handlers.Snapshot(contract.WindowManagerSnapshotFrame{
			Revision: 1000, Snapshot: windowManagerTestSnapshot(1000),
		}); err != nil {
			t.Fatal(err)
		}
		if err := handlers.Event(contract.WindowManagerEventFrame{
			Revision: 1001, Event: contract.WindowManagerEvent{CommandID: contract.WindowManagerCommandDesktopCreate},
		}); err != nil {
			t.Fatal(err)
		}
		got := output.String()
		if !strings.Contains(got, "janelas=2\n") || !strings.Contains(got, "evento\trevisão=1001\t") ||
			!strings.Contains(got, string(contract.WindowManagerCommandDesktopCreate)) {
			t.Fatalf("layout watch = %q", got)
		}
	})
	t.Run("Should keep deprecation warnings in English for machine output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		warnings := []windowmanager.Deprecation{windowmanager.SurfaceDeprecation("window.toggle_floating")}
		cmd, output := newOutputTestCommand(t, OutputHuman)
		cmd.SetErr(output)
		warnWindowManagerDeprecations(cmd, warnings)
		if !strings.Contains(output.String(), "está obsoleto") || !strings.Contains(output.String(), "window float") {
			t.Fatalf("human warning = %q", output)
		}
		cmd, output = newOutputTestCommand(t, OutputJSON)
		cmd.SetErr(output)
		warnWindowManagerDeprecations(cmd, warnings)
		if !strings.Contains(output.String(), "is deprecated") {
			t.Fatalf("machine warning = %q", output)
		}
	})
}

func TestLayoutDiagnosticLanguage(t *testing.T) {
	t.Run("Should preserve paths, codes and unknown diagnostics", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		details := []windowmanager.Diagnostic{
			{Code: "topology.split_size", Path: "desktops[0]", Message: "split requires at least two children"},
			{Code: "future", Path: "windows", Message: "active"},
		}
		bundle := windowManagerValidationBundle(contract.WindowManagerLayoutValidationResponse{Diagnostics: details})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "pelo menos dois nós filhos") || !strings.Contains(got, "active") ||
			!strings.Contains(got, "topology.split_size") || !strings.Contains(got, "desktops[0]") ||
			details[0].Message != "split requires at least two children" {
			t.Fatalf("validation = %q, %v", got, err)
		}
	})
	t.Run("Should keep quoted shortcut IDs and keys even when they include delimiters", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const detail = "shortcut \"tab: next\": chord repeats modifier \"alt\": window manager invalid command"
		got := humanLayoutDiagnostic(detail)
		if !strings.Contains(got, "atalho \"tab: next\"") || !strings.Contains(got, "tecla modificadora \"alt\"") {
			t.Fatalf("shortcut diagnostic = %q", got)
		}
	})
}

func TestWindowManagerFrameLanguage(t *testing.T) {
	t.Run("Should keep the frame type when the stream has no snapshot", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		reader := windowManagerFrameReader{}
		err := reader.handle([]byte("{\"type\":\"event\"}"))
		assertErrorContains(t, err, "window-manager event arrived before snapshot")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "recebeu o frame event antes do snapshot") {
			t.Fatalf("snapshot error = %q", got)
		}
	})

	t.Run("Should retain the JSON parser cause in the human frame error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		reader := windowManagerFrameReader{}
		err := reader.handle([]byte("{"))
		assertErrorContains(t, err, "decode window-manager frame")
		cause, ok := errors.AsType[*json.SyntaxError](err)
		if !ok {
			t.Fatalf("frame error = %v", err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "frame do gerenciador de janelas: "+cause.Error()) {
			t.Fatalf("human frame error = %q", got)
		}
	})
}

func TestWindowManagerWarningLanguage(t *testing.T) {
	t.Setenv("COMPOZY_LANG", cliPortuguese)
	t.Run("Should name both app IDs and keep the requested route", func(t *testing.T) {
		client := newWindowManagerCommandStub()
		client.executeFn = func(_ context.Context, _ string, request contract.WindowManagerCommandRequest) (
			contract.WindowManagerResult, error,
		) {
			if !strings.Contains(string(request.Payload), `"app":"jobs"`) ||
				!strings.Contains(string(request.Payload), `"pathname":"/jobs"`) {
				t.Fatalf("open payload = %s", request.Payload)
			}
			return windowManagerTestResult(), nil
		}
		_, warning, err := executeRootCommand(t, newTestDeps(t, client), "window", "open",
			"--workspace", "w1", "--revision", "7", "--app", "jobs", "--pathname", "/jobs", "--search-json", "{}",
		)
		if err != nil || !strings.Contains(warning, `o app "jobs" está obsoleto`) ||
			!strings.Contains(warning, `Use "automations".`) {
			t.Fatalf("app warning = %q, error = %v", warning, err)
		}
	})
	t.Run("Should preserve retired layout keys and their wire values", func(t *testing.T) {
		cmd := newRootCommand(newTestDeps(t, &stubClient{}))
		if err := cmd.ParseFlags(nil); err != nil {
			t.Fatal(err)
		}
		var warning strings.Builder
		cmd.SetErr(&warning)
		cmd.SetIn(strings.NewReader(`{"version":6,"overrides":{"raise_on_focus":true,"new_window_policy":"floating"}}`))
		document, err := readWindowManagerDocument(cmd, "-")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(warning.String(), "chave descontinuada window_manager.raise_on_focus") ||
			!strings.Contains(warning.String(), `window_manager.new_window_policy = "floating" está obsoleto`) {
			t.Fatalf("layout warnings = %q", warning.String())
		}
		payload, err := json.Marshal(document)
		if err != nil || !strings.Contains(string(payload), `"raise_on_focus":true`) ||
			!strings.Contains(string(payload), `"new_window_policy":"floating"`) {
			t.Fatalf("layout = %s, error = %v", payload, err)
		}
	})
}
