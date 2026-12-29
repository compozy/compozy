package core_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestBaseHandlersCmdPalette(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the reserved Global desktop partition without resolving a project", func(t *testing.T) {
		t.Parallel()
		registry := &cmdPaletteRegistryStub{}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.GET("/api/cmd-palette/commands", handlers.ListCmdPaletteCommands)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/cmd-palette/commands?workspace="+string(windowmanager.GlobalDesktopWorkspaceID),
			http.NoBody,
		)

		engine.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusOK ||
			registry.catalogWorkspace != cmdpalette.WorkspaceID(windowmanager.GlobalDesktopWorkspaceID) {
			t.Fatalf(
				"global catalog = status %d workspace %q body=%s",
				recorder.Code,
				registry.catalogWorkspace,
				recorder.Body.String(),
			)
		}
	})

	t.Run("Should carry scoped and aggregate profile lenses through the shared transport [IT-088]", func(t *testing.T) {
		t.Parallel()
		registry := &cmdPaletteRegistryStub{}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.GET("/api/cmd-palette/commands", handlers.ListCmdPaletteCommands)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet,
			"/api/cmd-palette/commands?workspace=alpha&all_profiles=true", http.NoBody,
		)
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK || registry.catalogProfileLens != cmdpalette.AggregateProfileLens() {
			t.Fatalf(
				"aggregate catalog = status %d lens %#v body=%s",
				recorder.Code,
				registry.catalogProfileLens,
				recorder.Body.String(),
			)
		}
		conflict := httptest.NewRecorder()
		request = httptest.NewRequestWithContext(
			t.Context(), http.MethodGet,
			"/api/cmd-palette/commands?workspace=alpha&profile=default&all_profiles=true", http.NoBody,
		)
		engine.ServeHTTP(conflict, request)
		if conflict.Code != http.StatusBadRequest {
			t.Fatalf("conflicting lens status = %d, want 400; body=%s", conflict.Code, conflict.Body.String())
		}
		// Attached clients belong to one profile, so the client directory takes the same lens.
		engine.GET("/api/cmd-palette/clients", handlers.ListCmdPaletteClients)
		clients := httptest.NewRecorder()
		request = httptest.NewRequestWithContext(
			t.Context(), http.MethodGet,
			"/api/cmd-palette/clients?workspace=alpha&all_profiles=true", http.NoBody,
		)
		engine.ServeHTTP(clients, request)
		if clients.Code != http.StatusOK || registry.clientsProfileLens != cmdpalette.AggregateProfileLens() {
			t.Fatalf(
				"aggregate clients = status %d lens %#v body=%s",
				clients.Code,
				registry.clientsProfileLens,
				clients.Body.String(),
			)
		}
	})

	t.Run("Should resolve list scope and flatten the canonical catalog wire", func(t *testing.T) {
		t.Parallel()
		registry := &cmdPaletteRegistryStub{catalog: cmdpalette.Catalog{
			Commands: []cmdpalette.ResolvedCommand{{
				ID: "window.close", Title: "Close window", Section: "Window", Icon: "x-square",
				Source:    cmdpalette.Source{Kind: cmdpalette.SourceKindCore},
				Action:    cmdpalette.Action{Kind: cmdpalette.ActionKindClientOp, Op: "window.close"},
				Arguments: []cmdpalette.Argument{},
				Available: true, Bindings: []string{"meta+KeyW"},
			}},
			Sources:  []cmdpalette.SourceStatus{{Source: "core", Status: cmdpalette.SourceHealthy}},
			Revision: "cr_test", ContextRevision: "ctx_4",
		}}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.GET("/api/cmd-palette/commands", handlers.ListCmdPaletteCommands)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/cmd-palette/commands?workspace=alpha&client=client-a",
			http.NoBody,
		)
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
		}
		var response contract.CmdPaletteCommandsResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("json.Unmarshal(response) error = %v", err)
		}
		if registry.catalogWorkspace != "workspace-canonical" || registry.catalogClient != "client-a" ||
			registry.catalogProfileLens.ID != cmdpalette.DefaultProfileLensID {
			t.Fatalf(
				"Catalog() scope = %q/%q, want workspace-canonical/client-a",
				registry.catalogWorkspace,
				registry.catalogClient,
			)
		}
		if len(response.Commands) != 1 || response.Commands[0].Source != "core" ||
			response.CatalogRevision != "cr_test" || response.ContextRevision != "ctx_4" {
			t.Fatalf("response = %#v, want flattened canonical catalog", response)
		}
	})

	t.Run("Should map invoke authorization and frozen domain errors", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name       string
			err        error
			wantStatus int
			wantCode   string
		}{
			{
				name:       "unknown",
				err:        cmdpalette.ErrCommandNotFound,
				wantStatus: http.StatusNotFound,
				wantCode:   "command_not_found",
			},
			{
				name:       "invalid arguments",
				err:        &cmdpalette.InvalidArgumentsError{Fields: map[string]string{"title": "required"}},
				wantStatus: http.StatusUnprocessableEntity,
				wantCode:   "invalid_arguments",
			},
			{
				name: "unavailable", err: &cmdpalette.UnavailableError{Reason: "needs two windows"},
				wantStatus: http.StatusPreconditionFailed, wantCode: "command_unavailable",
			},
			{
				name:       "no shell",
				err:        cmdpalette.ErrNoAttachedShell,
				wantStatus: http.StatusPreconditionFailed,
				wantCode:   "no_attached_shell",
			},
			{
				name:       "multiple clients",
				err:        &cmdpalette.MultipleClientsError{Clients: []cmdpalette.ClientID{"a", "b"}},
				wantStatus: http.StatusConflict,
				wantCode:   "multiple_clients",
			},
			{
				name:       "running",
				err:        cmdpalette.ErrAlreadyRunning,
				wantStatus: http.StatusConflict,
				wantCode:   "already_running",
			},
			{
				name:       "forged token",
				err:        cmdpalette.ErrClientUnauthorized,
				wantStatus: http.StatusUnauthorized,
				wantCode:   "client_unauthorized",
			},
		}
		for _, test := range tests {
			t.Run("Should map "+test.name, func(t *testing.T) {
				t.Parallel()
				registry := &cmdPaletteRegistryStub{invokeErr: test.err}
				handlers := newCmdPaletteHandlers(registry, nil)
				engine := gin.New()
				engine.POST("/api/cmd-palette/commands/:id/invoke", handlers.InvokeCmdPaletteCommand)
				body := bytes.NewBufferString(`{"workspace":"alpha","args":{},"client":"client-a"}`)
				request := httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/api/cmd-palette/commands/window.close/invoke",
					body,
				)
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("X-Compozy-Client-Token", "attachment-token")
				recorder := httptest.NewRecorder()
				engine.ServeHTTP(recorder, request)
				if recorder.Code != test.wantStatus {
					t.Fatalf("status = %d, want %d; body=%s", recorder.Code, test.wantStatus, recorder.Body.String())
				}
				var payload contract.CmdPaletteError
				if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
					t.Fatalf("json.Unmarshal(error) error = %v", err)
				}
				if payload.Error != test.wantCode {
					t.Fatalf("error = %q, want %q", payload.Error, test.wantCode)
				}
				if registry.invokeRequest.WorkspaceID != "workspace-canonical" ||
					registry.invokeRequest.Caller != cmdpalette.CallerAttachedClient ||
					registry.invokeRequest.ClientToken != "attachment-token" {
					t.Fatalf("Invoke() request = %#v, want canonical attached caller", registry.invokeRequest)
				}
			})
		}
	})

	t.Run("Should include the domain invocation id on a successful invoke", func(t *testing.T) {
		t.Parallel()
		registry := &cmdPaletteRegistryStub{invokeResult: cmdpalette.InvokeResult{
			Status: cmdpalette.InvokeStatusOK, InvocationID: "inv_test",
			Result: json.RawMessage(`{"note_id":"note-a"}`),
		}}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.POST("/api/cmd-palette/commands/:id/invoke", handlers.InvokeCmdPaletteCommand)
		body := bytes.NewBufferString(`{"workspace":"alpha","args":{"title":"Standup"}}`)
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/api/cmd-palette/commands/ext.notes.capture/invoke",
			body,
		)
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
		}
		var response contract.CmdPaletteInvokeResult
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("json.Unmarshal(invoke) error = %v", err)
		}
		if response.Status != cmdpalette.InvokeStatusOK || response.InvocationID != "inv_test" {
			t.Fatalf("invoke response = %#v, want invocation_id inv_test", response)
		}
	})

	t.Run("Should forward the client attachment header on invoke", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name       string
			token      string
			wantCaller cmdpalette.CallerKind
			wantToken  string
		}{
			{
				name: "attached client", token: "attachment-token",
				wantCaller: cmdpalette.CallerAttachedClient, wantToken: "attachment-token",
			},
			{
				name: "control plane", token: "",
				wantCaller: cmdpalette.CallerControlPlane, wantToken: "",
			},
		}
		for _, testCase := range cases {
			t.Run("Should classify "+testCase.name, func(t *testing.T) {
				t.Parallel()
				registry := &cmdPaletteRegistryStub{invokeResult: cmdpalette.InvokeResult{
					Status: cmdpalette.InvokeStatusOK, InvocationID: "inv_header",
				}}
				handlers := newCmdPaletteHandlers(registry, nil)
				engine := gin.New()
				engine.POST("/api/cmd-palette/commands/:id/invoke", handlers.InvokeCmdPaletteCommand)
				request := httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/api/cmd-palette/commands/window.close/invoke",
					bytes.NewBufferString(`{"workspace":"alpha","args":{},"client":"client-a"}`),
				)
				request.Header.Set("Content-Type", "application/json")
				if testCase.token != "" {
					request.Header.Set("X-Compozy-Client-Token", testCase.token)
				}
				recorder := httptest.NewRecorder()
				engine.ServeHTTP(recorder, request)
				if recorder.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
				}
				if registry.invokeRequest.WorkspaceID != "workspace-canonical" ||
					registry.invokeRequest.Caller != testCase.wantCaller ||
					registry.invokeRequest.ClientToken != testCase.wantToken {
					t.Fatalf(
						"Invoke() request = %#v, want caller %q token %q",
						registry.invokeRequest, testCase.wantCaller, testCase.wantToken,
					)
				}
			})
		}
	})

	t.Run("Should open admit stream and close a view session", func(t *testing.T) {
		t.Parallel()
		frames := make(chan cmdpalette.ViewFrame, 1)
		frames <- cmdpalette.ViewFrame{ViewSession: "vs_1", Revision: "vr_2", Handlers: []string{"submit"}}
		close(frames)
		registry := &cmdPaletteRegistryStub{
			openResult: cmdpalette.ViewSessionOpenResult{
				Token: cmdpalette.SessionToken{ViewSession: "vs_1", StreamToken: "vst_1"},
				FirstFrame: cmdpalette.ViewFrame{
					ViewSession: "vs_1", Revision: "vr_1", Handlers: []string{"submit"},
				},
			},
			subscribeReplay: cmdpalette.ViewFrame{
				ViewSession: "vs_1", Revision: "vr_1", Handlers: []string{"submit"},
			},
			subscribeFrames: frames,
		}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.POST("/api/cmd-palette/views/:id/open", handlers.OpenCmdPaletteViewSession)
		engine.GET("/api/cmd-palette/view-sessions/:session/stream", handlers.StreamCmdPaletteViewSession)
		engine.POST("/api/cmd-palette/view-sessions/:session/events", handlers.AdmitCmdPaletteViewSessionEvent)
		engine.DELETE("/api/cmd-palette/view-sessions/:session", handlers.CloseCmdPaletteViewSession)

		opened := httptest.NewRecorder()
		openRequest := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/api/cmd-palette/views/ext.notes.recent/open",
			bytes.NewBufferString(`{"workspace":"alpha","args":{"q":"n"}}`),
		)
		openRequest.Header.Set("Content-Type", "application/json")
		openRequest.Header.Set("X-Compozy-Client-Token", "attachment-token")
		engine.ServeHTTP(opened, openRequest)
		if opened.Code != http.StatusOK {
			t.Fatalf("open status = %d, want 200; body=%s", opened.Code, opened.Body.String())
		}
		var openResponse contract.CmdPaletteViewSessionOpenResponse
		if err := json.Unmarshal(opened.Body.Bytes(), &openResponse); err != nil {
			t.Fatalf("json.Unmarshal(open) error = %v", err)
		}
		if openResponse.ViewSession != "vs_1" || openResponse.StreamToken != "vst_1" ||
			registry.openRequest.Workspace != "workspace-canonical" ||
			registry.openRequest.View != "ext.notes.recent" ||
			registry.openRequest.AttachmentToken != "attachment-token" {
			t.Fatalf("open response/request = %#v / %#v", openResponse, registry.openRequest)
		}

		streamed := httptest.NewRecorder()
		engine.ServeHTTP(streamed, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/cmd-palette/view-sessions/vs_1/stream?token=vst_1",
			http.NoBody,
		))
		if streamed.Code != http.StatusOK ||
			!strings.Contains(streamed.Body.String(), "event: cmd_palette.view.frame") ||
			!strings.Contains(streamed.Body.String(), `"view_session":"vs_1"`) {
			t.Fatalf("stream = status %d body %q", streamed.Code, streamed.Body.String())
		}
		if registry.subscribeToken.ViewSession != "vs_1" || registry.subscribeToken.StreamToken != "vst_1" {
			t.Fatalf("subscribe token = %#v", registry.subscribeToken)
		}

		admitted := httptest.NewRecorder()
		admitRequest := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/api/cmd-palette/view-sessions/vs_1/events",
			bytes.NewBufferString(`{"handler":"submit","revision":"vr_1","seq":1}`),
		)
		admitRequest.Header.Set("Content-Type", "application/json")
		admitRequest.Header.Set("X-Compozy-Client-Token", "attachment-token")
		engine.ServeHTTP(admitted, admitRequest)
		if admitted.Code != http.StatusAccepted {
			t.Fatalf("admit status = %d, want 202; body=%s", admitted.Code, admitted.Body.String())
		}
		if registry.admitToken.ViewSession != "vs_1" ||
			registry.admitToken.AttachmentToken != "attachment-token" ||
			registry.admitEvent.Handler != "submit" {
			t.Fatalf("admit token/event = %#v / %#v", registry.admitToken, registry.admitEvent)
		}

		closed := httptest.NewRecorder()
		closeRequest := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			"/api/cmd-palette/view-sessions/vs_1",
			http.NoBody,
		)
		closeRequest.Header.Set("X-Compozy-Client-Token", "attachment-token")
		engine.ServeHTTP(closed, closeRequest)
		if closed.Code != http.StatusOK || !strings.Contains(closed.Body.String(), `"closed":true`) {
			t.Fatalf("close = status %d body %q", closed.Code, closed.Body.String())
		}
		if registry.closeToken.ViewSession != "vs_1" ||
			registry.closeToken.AttachmentToken != "attachment-token" {
			t.Fatalf("close token = %#v", registry.closeToken)
		}
	})

	t.Run("Should map typed view-session causes to transport status", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name   string
			err    error
			status int
			code   string
		}{
			{
				name:   "stale frame",
				err:    cmdpalette.ErrViewFrameStale,
				status: http.StatusBadRequest,
				code:   "invalid_request",
			},
			{
				name:   "validation",
				err:    &cmdpalette.ViewValidationError{Path: "revision", Message: "is required"},
				status: http.StatusUnprocessableEntity,
				code:   "invalid_view",
			},
			{
				name:   "busy",
				err:    cmdpalette.ErrViewBusy,
				status: http.StatusConflict,
				code:   "view_busy",
			},
			{
				name:   "invalid event",
				err:    cmdpalette.ErrViewEventInvalid,
				status: http.StatusBadRequest,
				code:   "invalid_request",
			},
			{
				name:   "event seq",
				err:    cmdpalette.ErrViewEventSeqNotIncreasing,
				status: http.StatusBadRequest,
				code:   "invalid_request",
			},
			{
				name:   "stale event revision",
				err:    cmdpalette.ErrViewEventRevisionStale,
				status: http.StatusBadRequest,
				code:   "invalid_request",
			},
		}
		for _, testCase := range cases {
			t.Run("Should classify "+testCase.name, func(t *testing.T) {
				t.Parallel()
				registry := &cmdPaletteRegistryStub{admitErr: testCase.err}
				handlers := newCmdPaletteHandlers(registry, nil)
				engine := gin.New()
				engine.POST(
					"/api/cmd-palette/view-sessions/:session/events",
					handlers.AdmitCmdPaletteViewSessionEvent,
				)
				recorder := httptest.NewRecorder()
				request := httptest.NewRequestWithContext(
					t.Context(),
					http.MethodPost,
					"/api/cmd-palette/view-sessions/vs_1/events",
					bytes.NewBufferString(`{"handler":"submit","revision":"vr_1","seq":1}`),
				)
				request.Header.Set("Content-Type", "application/json")
				engine.ServeHTTP(recorder, request)
				if recorder.Code != testCase.status || !strings.Contains(recorder.Body.String(), testCase.code) {
					t.Fatalf(
						"admit %s = status %d body %q, want %d %s",
						testCase.name, recorder.Code, recorder.Body.String(), testCase.status, testCase.code,
					)
				}
			})
		}
	})

	t.Run("Should expose and cancel tools-owned pending approvals", func(t *testing.T) {
		t.Parallel()
		expiresAt := time.Now().UTC().Add(time.Minute)
		coordinator := &approvalCoordinatorStub{status: toolspkg.ApprovalStatus{
			ApprovalID: "apr_test", ApprovalStatus: toolspkg.ApprovalPending, ExpiresAt: expiresAt,
		}}
		handlers := newCmdPaletteHandlers(nil, coordinator)
		engine := gin.New()
		engine.GET("/api/tools/approvals/:id", handlers.GetPendingToolApproval)
		engine.POST("/api/tools/approvals/:id/cancel", handlers.CancelPendingToolApproval)

		get := httptest.NewRecorder()
		engine.ServeHTTP(get, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/api/tools/approvals/apr_test", http.NoBody,
		))
		if get.Code != http.StatusOK {
			t.Fatalf("GET status = %d, want 200; body=%s", get.Code, get.Body.String())
		}
		cancel := httptest.NewRecorder()
		engine.ServeHTTP(cancel, httptest.NewRequestWithContext(
			t.Context(), http.MethodPost, "/api/tools/approvals/apr_test/cancel", http.NoBody,
		))
		if cancel.Code != http.StatusOK || coordinator.canceled != "apr_test" {
			t.Fatalf("cancel = status %d id %q; body=%s", cancel.Code, coordinator.canceled, cancel.Body.String())
		}
		if coordinator.statusProfile != store.DefaultProfileID ||
			coordinator.cancelProfile != store.DefaultProfileID {
			t.Fatalf(
				"approval profiles = status:%q cancel:%q, want %q",
				coordinator.statusProfile,
				coordinator.cancelProfile,
				store.DefaultProfileID,
			)
		}
		var response contract.ToolApprovalStatusResponse
		if err := json.Unmarshal(cancel.Body.Bytes(), &response); err != nil {
			t.Fatalf("json.Unmarshal(cancel) error = %v", err)
		}
		if response.ApprovalStatus != toolspkg.ApprovalCanceled {
			t.Fatalf("approval_status = %q, want canceled", response.ApprovalStatus)
		}
	})

	for _, decision := range []toolspkg.ApprovalOutcome{toolspkg.ApprovalApproved, toolspkg.ApprovalDenied} {
		t.Run("Should resolve a pending approval as "+string(decision), func(t *testing.T) {
			t.Parallel()
			coordinator := &approvalCoordinatorStub{status: toolspkg.ApprovalStatus{
				ApprovalID: "apr_test", ApprovalStatus: toolspkg.ApprovalPending,
			}}
			handlers := newCmdPaletteHandlers(nil, coordinator)
			engine := gin.New()
			engine.POST("/api/tools/approvals/:id/resolve", handlers.ResolvePendingToolApproval)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
				"/api/tools/approvals/apr_test/resolve?profile=default",
				strings.NewReader(`{"decision":"`+string(decision)+`"}`)))
			var status contract.ToolApprovalStatusResponse
			if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
				t.Fatalf("decode approval resolution: %v", err)
			}
			if response.Code != http.StatusOK || status.ApprovalStatus != decision ||
				coordinator.resolvedID != "apr_test" || coordinator.resolveProfile != store.DefaultProfileID {
				t.Fatalf("resolve = status %d body %s coordinator %#v", response.Code, response.Body, coordinator)
			}
		})
	}
	for _, testCase := range []struct {
		decision toolspkg.ApprovalOutcome
		status   int
	}{
		{decision: toolspkg.ApprovalApproved, status: http.StatusForbidden},
		{decision: toolspkg.ApprovalDenied, status: http.StatusOK},
	} {
		t.Run("Should limit the shell of an agent that answers "+string(testCase.decision), func(t *testing.T) {
			t.Parallel()
			coordinator := &approvalCoordinatorStub{status: toolspkg.ApprovalStatus{
				ApprovalID: "apr_test", ApprovalStatus: toolspkg.ApprovalPending,
			}}
			handlers := newCmdPaletteHandlers(nil, coordinator)
			handlers.Sessions = &testutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{
						ID: id, AgentName: "coder", ProfileID: store.DefaultProfileID, State: session.StateActive,
					}, nil
				},
			}
			engine := gin.New()
			engine.POST("/api/tools/approvals/:id/resolve", handlers.ResolvePendingToolApproval)
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
				"/api/tools/approvals/apr_test/resolve?profile=default",
				strings.NewReader(`{"decision":"`+string(testCase.decision)+`"}`))
			request.Header.Set(agentidentity.HeaderShellSession, "sess-agent")
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			if response.Code != testCase.status ||
				(coordinator.resolvedID != "") != (testCase.status == http.StatusOK) {
				t.Fatalf("resolve = %d %s, resolved = %q", response.Code, response.Body, coordinator.resolvedID)
			}
		})
	}
	for _, testCase := range []struct {
		name string
		body string
	}{
		{name: "Should reject a missing approval decision", body: `{}`},
		{name: "Should reject a runtime timeout as an operator decision", body: `{"decision":"timeout"}`},
		{name: "Should reject cancellation through the decision endpoint", body: `{"decision":"canceled"}`},
		{name: "Should reject a wrong-type approval decision", body: `{"decision":true}`},
		{name: "Should reject extra fields in an approval decision", body: `{"decision":"approved","args":{}}`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			coordinator := &approvalCoordinatorStub{status: toolspkg.ApprovalStatus{
				ApprovalID: "apr_test", ApprovalStatus: toolspkg.ApprovalPending,
			}}
			handlers := newCmdPaletteHandlers(nil, coordinator)
			engine := gin.New()
			engine.POST("/api/tools/approvals/:id/resolve", handlers.ResolvePendingToolApproval)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodPost,
				"/api/tools/approvals/apr_test/resolve", strings.NewReader(testCase.body)))
			var failure contract.CmdPaletteError
			if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
				t.Fatalf("decode approval refusal: %v", err)
			}
			if response.Code != http.StatusBadRequest || failure.Error != "invalid_request" ||
				coordinator.resolvedID != "" || coordinator.status.ApprovalStatus != toolspkg.ApprovalPending {
				t.Fatalf(
					"invalid decision = status %d body %s coordinator %#v",
					response.Code,
					response.Body,
					coordinator,
				)
			}
		})
	}

	t.Run("Should reconcile the catalog revision when an SSE stream opens", func(t *testing.T) {
		t.Parallel()
		updates := make(chan cmdpalette.Event)
		close(updates)
		registry := &cmdPaletteRegistryStub{
			catalog:      cmdpalette.Catalog{Revision: "cr_current"},
			eventUpdates: updates,
		}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.GET("/api/cmd-palette/stream", handlers.StreamCmdPalette)
		recorder := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/cmd-palette/stream?workspace=alpha",
			http.NoBody,
		)
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "text/event-stream" {
			t.Fatalf("stream = status %d content-type %q", recorder.Code, recorder.Header().Get("Content-Type"))
		}
		want := "event: cmd_palette.catalog.changed\n" +
			"data: {\"profile_lens\":{\"profile_lens_id\":\"00000000000000000000000000\",\"profile_name\":\"default\"}," +
			"\"workspace\":\"workspace-canonical\",\"catalog_revision\":\"cr_current\"}\n\n"
		if recorder.Body.String() != want {
			t.Fatalf("stream body = %q, want %q", recorder.Body.String(), want)
		}
	})

	t.Run("Should serve the frozen personalization route family on the shared handlers", func(t *testing.T) {
		t.Parallel()
		registry := &cmdPaletteRegistryStub{
			snapshot: cmdpalette.Snapshot{
				Weights: cmdpalette.WeightsV1,
				Usage: []cmdpalette.UsageSignal{{
					CommandID: "session.new", Weight: 2.5, LastUsedAt: 1765995000123,
				}},
				QueryHits: []cmdpalette.QueryHit{{Query: "ns", CommandID: "session.new", Weight: 1.5}},
				Pins:      []cmdpalette.Pin{{CommandID: "session.new", PinnedAt: 1}},
				Revision:  "ps_test",
			},
			summary: cmdpalette.PersonalizationSummary{
				Workspace: "workspace-canonical", Pins: []cmdpalette.CommandID{"session.new"},
				Recents: 1, FrecencyEntries: 1, QueryAssociations: 1,
			},
		}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.GET("/api/cmd-palette/rank-signals", handlers.GetCmdPaletteRankSignals)
		engine.POST("/api/cmd-palette/usage", handlers.RecordCmdPaletteUsage)
		engine.PUT("/api/cmd-palette/pins/:id", handlers.PinCmdPaletteCommand)
		engine.DELETE("/api/cmd-palette/pins/:id", handlers.UnpinCmdPaletteCommand)
		engine.GET("/api/cmd-palette/personalization", handlers.GetCmdPalettePersonalization)
		engine.DELETE("/api/cmd-palette/personalization", handlers.ResetCmdPalettePersonalization)

		rank := httptest.NewRecorder()
		engine.ServeHTTP(rank, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/cmd-palette/rank-signals?workspace=alpha",
			http.NoBody,
		))
		if rank.Code != http.StatusOK {
			t.Fatalf("rank signals status = %d, want 200; body=%s", rank.Code, rank.Body.String())
		}
		var signals contract.CmdPaletteRankSignalsResponse
		if err := json.Unmarshal(rank.Body.Bytes(), &signals); err != nil {
			t.Fatalf("json.Unmarshal(rank signals) error = %v", err)
		}
		if signals.Revision != "ps_test" || signals.Weights.Version != 1 ||
			len(signals.Pins) != 1 || signals.Pins[0] != "session.new" {
			t.Fatalf("rank signals = %#v, want frozen snapshot", signals)
		}

		usage := httptest.NewRecorder()
		usageRequest := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/api/cmd-palette/usage",
			bytes.NewBufferString(`{"workspace":"alpha","command_id":"session.new","query":"ns"}`),
		)
		usageRequest.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(usage, usageRequest)
		if usage.Code != http.StatusNoContent || usage.Body.Len() != 0 {
			t.Fatalf("usage response = status %d body %q, want 204/empty", usage.Code, usage.Body.String())
		}
		if registry.usage.WorkspaceID != "workspace-canonical" ||
			registry.usage.CommandID != "session.new" || registry.usage.Query != "ns" {
			t.Fatalf("usage domain request = %#v", registry.usage)
		}
		acceptedUsage := registry.usage
		aggregateUsage := httptest.NewRecorder()
		aggregateUsageRequest := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"/api/cmd-palette/usage?all_profiles=true",
			bytes.NewBufferString(`{"workspace":"alpha","command_id":"session.open"}`),
		)
		aggregateUsageRequest.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(aggregateUsage, aggregateUsageRequest)
		if aggregateUsage.Code != http.StatusBadRequest {
			t.Fatalf(
				"aggregate usage status = %d, want %d; body=%s",
				aggregateUsage.Code,
				http.StatusBadRequest,
				aggregateUsage.Body.String(),
			)
		}
		if registry.usage != acceptedUsage {
			t.Fatalf("aggregate usage mutated registry request to %#v, want %#v", registry.usage, acceptedUsage)
		}

		for _, method := range []string{http.MethodPut, http.MethodDelete} {
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, httptest.NewRequestWithContext(
				t.Context(),
				method,
				"/api/cmd-palette/pins/session.new?workspace=alpha",
				http.NoBody,
			))
			if recorder.Code != http.StatusOK {
				t.Fatalf("%s pin status = %d, want 200; body=%s", method, recorder.Code, recorder.Body.String())
			}
			var response contract.CmdPalettePinResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatalf("json.Unmarshal(%s pin) error = %v", method, err)
			}
			if response.Pinned != (method == http.MethodPut) {
				t.Fatalf("%s pin response = %#v", method, response)
			}
		}

		getSummary := httptest.NewRecorder()
		engine.ServeHTTP(getSummary, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/cmd-palette/personalization?workspace=alpha",
			http.NoBody,
		))
		if getSummary.Code != http.StatusOK {
			t.Fatalf("personalization status = %d, want 200; body=%s", getSummary.Code, getSummary.Body.String())
		}
		var summary contract.CmdPalettePersonalizationResponse
		if err := json.Unmarshal(getSummary.Body.Bytes(), &summary); err != nil {
			t.Fatalf("json.Unmarshal(personalization) error = %v", err)
		}
		if summary.Workspace != "workspace-canonical" || summary.QueryAssociations != 1 {
			t.Fatalf("personalization summary = %#v", summary)
		}

		reset := httptest.NewRecorder()
		engine.ServeHTTP(reset, httptest.NewRequestWithContext(
			t.Context(),
			http.MethodDelete,
			"/api/cmd-palette/personalization?workspace=alpha",
			http.NoBody,
		))
		if reset.Code != http.StatusOK || reset.Body.String() != "{\"status\":\"reset\"}" {
			t.Fatalf("reset response = status %d body %q", reset.Code, reset.Body.String())
		}
		if registry.resetWorkspace != "workspace-canonical" {
			t.Fatalf("reset workspace = %q, want workspace-canonical", registry.resetWorkspace)
		}
	})

	t.Run("Should serve a validated workspace-scoped declarative view", func(t *testing.T) {
		t.Parallel()
		registry := &cmdPaletteRegistryStub{viewSnapshot: cmdpalette.ViewSnapshot{
			Descriptor: cmdpalette.ViewDescriptor{
				ID: "ext.notes.recent", Title: "Recent notes", Kind: cmdpalette.ViewKindList,
			},
			Payload: cmdpalette.ViewPayload{
				View: cmdpalette.ViewContractVersion,
				Sections: []cmdpalette.Section{{Rows: []cmdpalette.Row{{
					ID: "note-1", Title: "Standup follow-ups",
				}}}},
			},
			Revision: "vr_1", StreamEpoch: "vse_1",
		}}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.GET("/api/cmd-palette/views/:id", handlers.GetCmdPaletteView)
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet,
			"/api/cmd-palette/views/ext.notes.recent?workspace=alpha", http.NoBody,
		))
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
		}
		var response contract.CmdPaletteViewEnvelope
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("json.Unmarshal(response) error = %v", err)
		}
		if response.ViewID != "ext.notes.recent" || response.Revision != "vr_1" ||
			len(response.Payload.Sections) != 1 {
			t.Fatalf("response = %#v, want validated view envelope", response)
		}
		if registry.viewWorkspace != "workspace-canonical" || registry.viewID != "ext.notes.recent" {
			t.Fatalf(
				"OpenSource() scope = %q/%q, want canonical workspace and view",
				registry.viewWorkspace,
				registry.viewID,
			)
		}
	})

	t.Run("Should guard view stream cursors and reset an epoch mismatch", func(t *testing.T) {
		t.Parallel()
		registry := &cmdPaletteRegistryStub{viewSnapshot: cmdpalette.ViewSnapshot{
			Descriptor:  cmdpalette.ViewDescriptor{ID: "ext.notes.recent", Kind: cmdpalette.ViewKindList},
			Payload:     cmdpalette.ViewPayload{View: cmdpalette.ViewContractVersion},
			Revision:    "vr_current",
			StreamEpoch: "vse_current",
		}}
		handlers := newCmdPaletteHandlers(registry, nil)
		engine := gin.New()
		engine.GET("/api/cmd-palette/views/:id/stream", handlers.StreamCmdPaletteView)

		guarded := httptest.NewRecorder()
		engine.ServeHTTP(guarded, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet,
			"/api/cmd-palette/views/ext.notes.recent/stream?workspace=alpha&after=4", http.NoBody,
		))
		if guarded.Code != http.StatusBadRequest ||
			!strings.Contains(guarded.Body.String(), "stream_epoch is required when after is greater than zero") {
			t.Fatalf("guard status = %d, want 400 epoch required; body=%s", guarded.Code, guarded.Body.String())
		}

		invalid := httptest.NewRecorder()
		engine.ServeHTTP(invalid, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet,
			"/api/cmd-palette/views/ext.notes.recent/stream?workspace=alpha&after=nope", http.NoBody,
		))
		if invalid.Code != http.StatusBadRequest || !strings.Contains(invalid.Body.String(), "invalid sequence") {
			t.Fatalf("invalid cursor = %d body %q, want 400 invalid sequence", invalid.Code, invalid.Body.String())
		}

		reset := httptest.NewRecorder()
		engine.ServeHTTP(reset, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet,
			"/api/cmd-palette/views/ext.notes.recent/stream?workspace=alpha&after=4&stream_epoch=vse_stale",
			http.NoBody,
		))
		if reset.Code != http.StatusOK || !strings.Contains(reset.Body.String(), "event: cmd_palette.view.reset") {
			t.Fatalf("reset stream = status %d body %q, want full reset event", reset.Code, reset.Body.String())
		}
		if !strings.Contains(reset.Body.String(), `"stream_epoch":"vse_current"`) ||
			!strings.Contains(reset.Body.String(), `"revision":"vr_current"`) {
			t.Fatalf("reset stream body = %q, want current fence", reset.Body.String())
		}
		if registry.viewSubscribeRequest.Workspace != "workspace-canonical" ||
			registry.viewSubscribeRequest.ViewID != "ext.notes.recent" ||
			registry.viewSubscribeRequest.After != 4 ||
			registry.viewSubscribeRequest.StreamEpoch != "vse_stale" {
			t.Fatalf(
				"SubscribeViewPatches() request = %#v, want cursor after=4 epoch=vse_stale",
				registry.viewSubscribeRequest,
			)
		}
	})
}

func newCmdPaletteHandlers(
	registry cmdpalette.Registry,
	coordinator toolspkg.ApprovalCoordinator,
) *core.BaseHandlers {
	return core.NewBaseHandlers(&core.BaseHandlerConfig{
		CmdPalette: registry, ApprovalCoordinator: coordinator,
		Workspaces: testutil.StubWorkspaceService{
			ResolveFn: func(_ context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
				if ref != "alpha" {
					return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
				}
				return workspacepkg.ResolvedWorkspace{
					ID: "workspace-canonical", Name: "alpha",
					WorkspaceID: "workspace-canonical",
				}, nil
			},
		},
	})
}

type cmdPaletteRegistryStub struct {
	catalog              cmdpalette.Catalog
	catalogProfileLens   cmdpalette.ProfileLens
	catalogWorkspace     cmdpalette.WorkspaceID
	catalogClient        cmdpalette.ClientID
	clientsProfileLens   cmdpalette.ProfileLens
	invokeRequest        cmdpalette.InvokeRequest
	invokeResult         cmdpalette.InvokeResult
	invokeErr            error
	eventUpdates         <-chan cmdpalette.Event
	snapshot             cmdpalette.Snapshot
	summary              cmdpalette.PersonalizationSummary
	usage                cmdpalette.Usage
	pinWorkspace         cmdpalette.WorkspaceID
	pinCommand           cmdpalette.CommandID
	pinned               bool
	resetWorkspace       cmdpalette.WorkspaceID
	viewSnapshot         cmdpalette.ViewSnapshot
	viewWorkspace        cmdpalette.WorkspaceID
	viewID               string
	viewEvents           <-chan cmdpalette.ViewPatchEvent
	viewSubscribeRequest cmdpalette.ViewPatchSubscribeRequest
	openRequest          cmdpalette.ViewSessionOpenRequest
	openResult           cmdpalette.ViewSessionOpenResult
	openErr              error
	admitToken           cmdpalette.SessionToken
	admitEvent           cmdpalette.ViewEvent
	admitErr             error
	closeToken           cmdpalette.SessionToken
	subscribeToken       cmdpalette.SessionToken
	subscribeReplay      cmdpalette.ViewFrame
	subscribeFrames      <-chan cmdpalette.ViewFrame
	subscribeErr         error
}

func (s *cmdPaletteRegistryStub) Catalog(
	_ context.Context,
	request cmdpalette.CatalogRequest,
) (cmdpalette.Catalog, error) {
	s.catalogProfileLens = request.ProfileLens
	s.catalogWorkspace = request.WorkspaceID
	s.catalogClient = request.ClientID
	return s.catalog, nil
}

func (s *cmdPaletteRegistryStub) Clients(
	_ context.Context,
	profileLens cmdpalette.ProfileLens,
	_ cmdpalette.WorkspaceID,
) ([]cmdpalette.Client, error) {
	s.clientsProfileLens = profileLens
	return []cmdpalette.Client{}, nil
}

func (s *cmdPaletteRegistryStub) Invoke(
	_ context.Context,
	request cmdpalette.InvokeRequest,
) (cmdpalette.InvokeResult, error) {
	s.invokeRequest = request
	return s.invokeResult, s.invokeErr
}

func (s *cmdPaletteRegistryStub) RecordUsage(_ context.Context, usage cmdpalette.Usage) error {
	s.usage = usage
	return nil
}

func (s *cmdPaletteRegistryStub) Personalization(
	context.Context,
	cmdpalette.ProfileLens,
	cmdpalette.WorkspaceID,
) (cmdpalette.Snapshot, error) {
	return s.snapshot, nil
}

func (s *cmdPaletteRegistryStub) PersonalizationSummary(
	context.Context,
	cmdpalette.ProfileLens,
	cmdpalette.WorkspaceID,
) (cmdpalette.PersonalizationSummary, error) {
	return s.summary, nil
}

func (s *cmdPaletteRegistryStub) ResetPersonalization(
	_ context.Context,
	_ cmdpalette.ProfileLens,
	workspaceID cmdpalette.WorkspaceID,
) error {
	s.resetWorkspace = workspaceID
	return nil
}

func (s *cmdPaletteRegistryStub) Pin(
	_ context.Context,
	_ cmdpalette.ProfileLens,
	workspaceID cmdpalette.WorkspaceID,
	commandID cmdpalette.CommandID,
) error {
	s.pinWorkspace = workspaceID
	s.pinCommand = commandID
	s.pinned = true
	return nil
}

func (s *cmdPaletteRegistryStub) Unpin(
	_ context.Context,
	_ cmdpalette.ProfileLens,
	workspaceID cmdpalette.WorkspaceID,
	commandID cmdpalette.CommandID,
) error {
	s.pinWorkspace = workspaceID
	s.pinCommand = commandID
	s.pinned = false
	return nil
}

func (s *cmdPaletteRegistryStub) SubscribeCmdPaletteEvents(
	context.Context,
	cmdpalette.ProfileLens,
	cmdpalette.WorkspaceID,
) (<-chan cmdpalette.Event, func(), error) {
	if s.eventUpdates != nil {
		return s.eventUpdates, func() {}, nil
	}
	updates := make(chan cmdpalette.Event)
	close(updates)
	return updates, func() {}, nil
}

func (s *cmdPaletteRegistryStub) ResolveView(
	_ context.Context,
	_ cmdpalette.ProfileLens,
	workspaceID cmdpalette.WorkspaceID,
	viewID string,
) (cmdpalette.ViewDescriptor, error) {
	s.viewWorkspace = workspaceID
	s.viewID = viewID
	if s.viewSnapshot.Descriptor.ID == "" {
		return cmdpalette.ViewDescriptor{}, &cmdpalette.ViewNotFoundError{ViewID: viewID}
	}
	return s.viewSnapshot.Descriptor, nil
}

func (s *cmdPaletteRegistryStub) OpenSource(
	_ context.Context,
	_ cmdpalette.ProfileLens,
	workspaceID cmdpalette.WorkspaceID,
	viewID string,
) (cmdpalette.ViewSnapshot, error) {
	s.viewWorkspace = workspaceID
	s.viewID = viewID
	if s.viewSnapshot.Descriptor.ID == "" {
		return cmdpalette.ViewSnapshot{}, &cmdpalette.ViewNotFoundError{ViewID: viewID}
	}
	return s.viewSnapshot, nil
}

func (s *cmdPaletteRegistryStub) SubscribeViewPatches(
	_ context.Context,
	request cmdpalette.ViewPatchSubscribeRequest,
) (cmdpalette.ViewSnapshot, <-chan cmdpalette.ViewPatchEvent, func(), error) {
	s.viewSubscribeRequest = request
	s.viewWorkspace = request.Workspace
	s.viewID = request.ViewID
	if request.After < 0 {
		return cmdpalette.ViewSnapshot{}, nil, nil, cmdpalette.ErrViewInvalidSequence
	}
	if request.After > 0 && strings.TrimSpace(request.StreamEpoch) == "" {
		return cmdpalette.ViewSnapshot{}, nil, nil, cmdpalette.ErrViewStreamEpochRequired
	}
	if s.viewSnapshot.Descriptor.ID == "" {
		return cmdpalette.ViewSnapshot{}, nil, nil, &cmdpalette.ViewNotFoundError{ViewID: request.ViewID}
	}
	if s.viewEvents != nil {
		return s.viewSnapshot, s.viewEvents, func() {}, nil
	}
	events := make(chan cmdpalette.ViewPatchEvent)
	close(events)
	return s.viewSnapshot, events, func() {}, nil
}

func (s *cmdPaletteRegistryStub) OpenSession(
	_ context.Context,
	request cmdpalette.ViewSessionOpenRequest,
) (cmdpalette.ViewSessionOpenResult, error) {
	s.openRequest = request
	return s.openResult, s.openErr
}

func (s *cmdPaletteRegistryStub) AdmitEvent(
	_ context.Context,
	token cmdpalette.SessionToken,
	event cmdpalette.ViewEvent,
) error {
	s.admitToken = token
	s.admitEvent = event
	return s.admitErr
}

func (s *cmdPaletteRegistryStub) PublishFrame(context.Context, cmdpalette.SessionToken, cmdpalette.ViewFrame) error {
	return nil
}

func (s *cmdPaletteRegistryStub) AckEffects(context.Context, cmdpalette.SessionToken, []string) error {
	return nil
}

func (s *cmdPaletteRegistryStub) SubscribeSessionFrames(
	_ context.Context,
	token cmdpalette.SessionToken,
) (cmdpalette.ViewFrame, <-chan cmdpalette.ViewFrame, func(), error) {
	s.subscribeToken = token
	if s.subscribeErr != nil {
		return cmdpalette.ViewFrame{}, nil, func() {}, s.subscribeErr
	}
	if s.subscribeFrames != nil {
		return s.subscribeReplay, s.subscribeFrames, func() {}, nil
	}
	frames := make(chan cmdpalette.ViewFrame)
	close(frames)
	return s.subscribeReplay, frames, func() {}, nil
}

func (s *cmdPaletteRegistryStub) CloseSession(
	_ context.Context,
	token cmdpalette.SessionToken,
	_ string,
) error {
	s.closeToken = token
	return nil
}

func (s *cmdPaletteRegistryStub) CloseClientSessions(
	context.Context,
	cmdpalette.ProfileLens,
	cmdpalette.WorkspaceID,
	cmdpalette.ClientID,
) error {
	return nil
}

func (s *cmdPaletteRegistryStub) InvalidateInstance(
	context.Context,
	cmdpalette.ProfileLens,
	cmdpalette.WorkspaceID,
	string,
	uint64,
) error {
	return nil
}

type approvalCoordinatorStub struct {
	status         toolspkg.ApprovalStatus
	canceled       string
	statusProfile  string
	cancelProfile  string
	resolveProfile string
	resolvedID     string
}

func (s *approvalCoordinatorStub) Begin(
	context.Context,
	toolspkg.ApprovalRequest,
) (toolspkg.ApprovalTicket, error) {
	return toolspkg.ApprovalTicket{}, errors.New("unexpected Begin call")
}

func (s *approvalCoordinatorStub) Resolve(ctx context.Context, id string, outcome toolspkg.ApprovalOutcome) error {
	profileID, err := toolspkg.ApprovalProfile(ctx)
	if err != nil {
		return err
	}
	s.resolveProfile = profileID
	if id != s.status.ApprovalID {
		return toolspkg.ErrApprovalNotFound
	}
	s.resolvedID = id
	s.status.ApprovalStatus = outcome
	return nil
}

func (s *approvalCoordinatorStub) Status(ctx context.Context, id string) (toolspkg.ApprovalStatus, error) {
	profileID, err := toolspkg.ApprovalProfile(ctx)
	if err != nil {
		return toolspkg.ApprovalStatus{}, err
	}
	s.statusProfile = profileID
	if id != s.status.ApprovalID {
		return toolspkg.ApprovalStatus{}, toolspkg.ErrApprovalNotFound
	}
	return s.status, nil
}

func (s *approvalCoordinatorStub) Cancel(ctx context.Context, id string) error {
	profileID, err := toolspkg.ApprovalProfile(ctx)
	if err != nil {
		return err
	}
	s.cancelProfile = profileID
	if id != s.status.ApprovalID {
		return toolspkg.ErrApprovalNotFound
	}
	s.canceled = id
	s.status.ApprovalStatus = toolspkg.ApprovalCanceled
	return nil
}

func (s *approvalCoordinatorStub) Recover(context.Context) error { return nil }
func (s *approvalCoordinatorStub) Close() error                  { return nil }

// The approval routes must not expose another session's input or the executor payload.
func TestHeldApprovalVisibility(t *testing.T) {
	t.Parallel()
	t.Run("Should hide unrelated sessions and private executor fields", func(t *testing.T) {
		t.Parallel()
		coordinator := &heldCoordinatorStub{
			approvalCoordinatorStub: approvalCoordinatorStub{status: toolspkg.ApprovalStatus{
				Origin:         toolspkg.ApprovalOriginHostedTool,
				ApprovalID:     "apr_mine",
				SessionID:      "mine",
				ApprovalStatus: toolspkg.ApprovalPending,
				Target: toolspkg.ApprovalTarget{
					ToolID:  "mcp__mail__send",
					Payload: json.RawMessage(`{"title":"Send email","caller_workspace":"private-binding"}`),
				},
				Args: json.RawMessage(`{"subject":"Report"}`),
			}},
		}
		handlers := newCmdPaletteHandlers(nil, coordinator)
		handlers.Sessions = &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID:        id,
					ProfileID: store.DefaultProfileID,
					AgentName: "coder",
					State:     session.StateActive,
				}, nil
			},
		}
		engine := gin.New()
		engine.GET("/approvals", handlers.ListPendingToolApprovals)
		engine.GET("/approvals/:id", handlers.GetPendingToolApproval)
		engine.POST("/approvals/:id/cancel", handlers.CancelPendingToolApproval)
		for _, tc := range []struct {
			method, path, caller string
			status               int
			wants                string
		}{
			{http.MethodGet, "/approvals", "mine", 200, "Report"},
			{http.MethodGet, "/approvals", "other", 200, `"approvals":[]`},
			{http.MethodGet, "/approvals/apr_mine", "other", 404, "approval_not_found"},
			{http.MethodPost, "/approvals/apr_mine/cancel", "other", 404, "approval_not_found"},
		} {
			req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, http.NoBody)
			req.Header.Set(agentidentity.HeaderShellSession, tc.caller)
			res := httptest.NewRecorder()
			engine.ServeHTTP(res, req)
			body := res.Body.String()
			if res.Code != tc.status || !strings.Contains(body, tc.wants) ||
				strings.Contains(body, "private-binding") ||
				(tc.caller == "other" && strings.Contains(body, "Report")) ||
				coordinator.resolvedID != "" {
				t.Fatalf(
					"%s %s as %s = %d %s, decision %q",
					tc.method,
					tc.path,
					tc.caller,
					res.Code,
					body,
					coordinator.resolvedID,
				)
			}
		}
	})
	t.Run("Should report a policy change after an asynchronous approval", func(t *testing.T) {
		t.Parallel()
		coordinator := &approvalCoordinatorStub{status: toolspkg.ApprovalStatus{
			ApprovalID:      "apr_failed",
			Origin:          toolspkg.ApprovalOriginHostedTool,
			ApprovalStatus:  toolspkg.ApprovalApproved,
			ExecutionStatus: toolspkg.ApprovalFailed,
			Error:           json.RawMessage(`{"code":"approval_no_longer_valid"}`),
		}}
		handlers := newCmdPaletteHandlers(nil, coordinator)
		engine := gin.New()
		engine.GET("/approvals/:id", handlers.GetPendingToolApproval)
		res := httptest.NewRecorder()
		engine.ServeHTTP(
			res,
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/approvals/apr_failed", http.NoBody),
		)
		if res.Code != http.StatusConflict ||
			!strings.Contains(res.Body.String(), `"error":"approval_no_longer_valid"`) {
			t.Fatalf("status %d %s", res.Code, res.Body)
		}
	})
}

type heldCoordinatorStub struct{ approvalCoordinatorStub }

func (s *heldCoordinatorStub) List(context.Context, toolspkg.ApprovalFilter) ([]toolspkg.ApprovalStatus, error) {
	return []toolspkg.ApprovalStatus{s.status}, nil
}
func (s *heldCoordinatorStub) ResolveWith(ctx context.Context, id string, r toolspkg.ApprovalResolution) error {
	return s.Resolve(ctx, id, r.Outcome)
}
