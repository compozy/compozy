package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestTerminalAgentHandlersShouldPreserveUntrustedAndRedactedContracts(t *testing.T) { // IT-025
	t.Run("Should preserve untrusted reads and redacted answers", func(t *testing.T) {
		t.Parallel()
		gin.SetMode(gin.TestMode)
		handle := terminalHandleStub{
			screenResult: &terminalpkg.ReadResult{Content: "terminal bytes", Seq: 12, Untrusted: true},
			pending:      &terminalpkg.PendingInputRequest{ID: "input-a", Redacted: true},
			answer: &terminalpkg.InputOutcome{
				Outcome: "answered", Redacted: true, Length: 3, DeliveredBytes: 3,
			},
		}
		provider := &terminalProviderStub{Manager: terminalManagerStub{handle: handle}}
		handlers := NewBaseHandlers(&BaseHandlerConfig{TransportName: "udsapi", Terminal: provider})
		router := gin.New()
		router.GET("/api/workspaces/:workspace_id/terminals/:id/read", handlers.ReadTerminal)
		router.POST(
			"/api/workspaces/:workspace_id/terminals/:id/input-requests/:request_id/answer",
			handlers.AnswerTerminalInputRequest,
		)

		read := httptest.NewRecorder()
		router.ServeHTTP(
			read,
			httptest.NewRequestWithContext(
				testutil.Context(t),
				http.MethodGet,
				"/api/workspaces/workspace-a/terminals/term-a/read?view=tail",
				http.NoBody,
			),
		)
		if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), `"untrusted":true`) {
			t.Fatalf("read status/body = %d/%s", read.Code, read.Body.String())
		}

		invalid := httptest.NewRecorder()
		router.ServeHTTP(invalid, httptest.NewRequestWithContext(testutil.Context(t), http.MethodGet,
			"/api/workspaces/workspace-a/terminals/term-a/read?view=screen&include_modes=invalid", http.NoBody))
		assertTerminalResponseCode(t, invalid, http.StatusBadRequest, terminalTransportInvalidRequest)

		answer := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(testutil.Context(t),
			http.MethodPost,
			"/api/workspaces/workspace-a/terminals/term-a/input-requests/input-a/answer",
			strings.NewReader(`{"input":"secret"}`))

		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(answer, request)
		if answer.Code != http.StatusOK || !strings.Contains(answer.Body.String(), `"redacted":true`) ||
			!strings.Contains(answer.Body.String(), `"delivered_bytes":3`) {
			t.Fatalf("answer status/body = %d/%s", answer.Code, answer.Body.String())
		}
	})
}

func assertTerminalResponseCode(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var payload contract.TerminalErrorResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode terminal error: %v", err)
	}
	if response.Code != status || payload.Error.Code != code {
		t.Fatalf("status/code = %d/%q, want %d/%q", response.Code, payload.Error.Code, status, code)
	}
}

func TestTerminalJournalOutput(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, command, owner string
	}{
		{"Should reject a missing command", "missing", ""},
		{"Should return sanitized output for the selected profile", "cmd-a", store.DefaultProfileID},
		{"Should reject a different command in the same profile", "cmd-b", store.DefaultProfileID},
		{"Should reject output from another profile", "cmd-a", "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			journal := &terminalAgentJournalStub{}
			if tc.owner != "" {
				journal.entries = []terminalpkg.CommandRow{
					{
						ID:        "cmd-a",
						ProfileID: tc.owner,
						OutputTail: []terminalpkg.OutputSegment{
							{Kind: terminalpkg.OutputSegmentBytes, Text: "\x1b[31mbad\x1b[0m"},
						},
					},
				}
			}
			provider := &terminalProviderStub{Manager: &terminalAgentManagerStub{journal: journal}}
			handlers := NewBaseHandlers(&BaseHandlerConfig{TransportName: "udsapi", Terminal: provider})
			router := gin.New()
			router.GET(
				"/api/workspaces/:workspace_id/terminals/journal/:command_id/output",
				handlers.GetTerminalJournalOutput,
			)
			got := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(testutil.Context(t), http.MethodGet,
				"/api/workspaces/workspace-a/terminals/journal/"+tc.command+"/output", http.NoBody)
			router.ServeHTTP(got, request)
			if journal.query.CommandID != tc.command || journal.query.Limit != 1 || journal.scope.AllProfiles ||
				journal.scope.ProfileID != store.DefaultProfileID {
				t.Fatalf("unscoped output query: %#v, %#v", journal.query, journal.scope)
			}
			if tc.owner != store.DefaultProfileID || tc.command != "cmd-a" {
				assertTerminalResponseCode(t, got, http.StatusNotFound, string(terminalpkg.ErrorCodeNotFound))
				return
			}
			var output contract.TerminalJournalOutputResponse
			if err := json.Unmarshal(got.Body.Bytes(), &output); err != nil {
				t.Fatalf("decode journal output: %v", err)
			}
			if got.Code != http.StatusOK || got.Header().Get("Cache-Control") != "no-store" ||
				output.CommandID != tc.command || output.Content != "bad" || !output.Untrusted {
				t.Fatalf("output = %d, %s", got.Code, got.Body)
			}
		})
	}
}

func TestTerminalAgentHandlersShouldExecuteEveryUnregisteredBody(t *testing.T) { // IT-009, IT-029, IT-034, IT-037
	t.Parallel()
	gin.SetMode(gin.TestMode)
	handle := &terminalAgentHandleStub{pending: &terminalpkg.PendingInputRequest{ID: "input-a", Redacted: true}}
	journal := &terminalAgentJournalStub{
		entries: []terminalpkg.CommandRow{
			{
				ID:        "cmd-remote",
				ProfileID: store.DefaultProfileID,
				Actor: terminalpkg.Actor{
					Kind:   terminalpkg.ActorKindRemoteAgent,
					ID:     "agent",
					Remote: &terminalpkg.RemoteOwner{ComputerID: "studio", ComputerName: "Studio"},
				},
			},
		},
	}
	manager := &terminalAgentManagerStub{terminalManagerStub: terminalManagerStub{}, handle: handle, journal: journal}
	provider := &terminalProviderStub{Manager: manager}
	handlers := NewBaseHandlers(&BaseHandlerConfig{TransportName: "udsapi", Terminal: provider})
	router := gin.New()
	router.POST("/api/workspaces/:workspace_id/terminals/exec", handlers.ExecTerminal)
	router.POST("/api/workspaces/:workspace_id/terminals/:id/wait", handlers.WaitTerminal)
	router.POST("/api/workspaces/:workspace_id/terminals/:id/signal", handlers.SignalTerminal)
	router.GET("/api/workspaces/:workspace_id/terminal-input-requests", handlers.ListTerminalInputRequests)
	router.POST(
		"/api/workspaces/:workspace_id/terminals/:id/input-requests/:request_id/reject",
		handlers.RejectTerminalInputRequest,
	)
	router.POST("/api/workspaces/:workspace_id/terminals/:id/recording", handlers.ControlTerminalRecording)
	router.GET("/api/workspaces/:workspace_id/terminal-journal", handlers.QueryTerminalJournal)

	testCases := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantBody   []string
	}{
		{
			"exec",
			http.MethodPost,
			"/api/workspaces/workspace-a/terminals/exec",
			`{"command":"server","worktree":"wt-ready","yield_ms":250}`,
			http.StatusAccepted,
			[]string{
				`"exit_code":null`,
				`"signal":null`,
				`"output":""`,
				`"truncated":false`,
				`"untrusted":true`,
				`"duration_ms":0`,
				`"command_id":"cmd-a"`,
				`"still_running":true`,
				`"terminal_id":"term-a"`,
			},
		},
		{
			"wait",
			http.MethodPost,
			"/api/workspaces/workspace-a/terminals/term-a/wait",
			`{"until":"match","pattern":"ok"}`,
			http.StatusOK,
			[]string{`"reason":"match"`, `"screen":"ok"`, `"untrusted":true`},
		},
		{
			"signal",
			http.MethodPost,
			"/api/workspaces/workspace-a/terminals/term-a/signal",
			`{"signal":"TERM"}`,
			http.StatusOK,
			[]string{`"delivered":true`},
		},
		{
			"input requests",
			http.MethodGet,
			"/api/workspaces/workspace-a/terminal-input-requests?all_profiles=true",
			"",
			http.StatusOK,
			[]string{`"pending"`, `"resolved"`},
		},
		{
			"reject",
			http.MethodPost,
			"/api/workspaces/workspace-a/terminals/term-a/input-requests/input-a/reject",
			`{"reason":"later"}`,
			http.StatusOK,
			[]string{`"outcome":"rejected"`},
		},
		{
			"record start",
			http.MethodPost,
			"/api/workspaces/workspace-a/terminals/term-a/recording",
			`{"action":"start"}`,
			http.StatusOK,
			[]string{`"state":"recording"`},
		},
		{
			"record stop",
			http.MethodPost,
			"/api/workspaces/workspace-a/terminals/term-a/recording",
			`{"action":"stop"}`,
			http.StatusOK,
			[]string{`"state":"saved"`},
		},
		{
			"journal",
			http.MethodGet,
			"/api/workspaces/workspace-a/terminal-journal?all_profiles=true&limit=25&actor=remote_agent",
			"",
			http.StatusOK,
			[]string{`"entries"`, `"computer_id":"studio"`, `"computer_name":"Studio"`, `"kind":"remote_agent"`},
		},
	}
	for _, testCase := range testCases {
		t.Run("Should execute "+testCase.name, func(t *testing.T) {
			request := httptest.NewRequestWithContext(
				testutil.Context(t),
				testCase.method,
				testCase.path,
				strings.NewReader(testCase.body),
			)
			if testCase.body != "" {
				request.Header.Set("Content-Type", "application/json")
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != testCase.wantStatus {
				t.Fatalf("status/body = %d/%s, want %d", response.Code, response.Body.String(), testCase.wantStatus)
			}
			for _, expected := range testCase.wantBody {
				if !strings.Contains(response.Body.String(), expected) {
					t.Fatalf("body = %s, want field %s", response.Body.String(), expected)
				}
			}
		})
	}
	if manager.exec.Actor.Kind != terminalpkg.ActorKindHuman || manager.exec.Worktree != "wt-ready" ||
		handle.signal != terminalpkg.SignalTERM ||
		handle.rejected != "input-a" || handle.recordStarts != 1 || handle.recordStops != 1 {
		t.Fatalf("handler actor/effects = manager:%#v handle:%#v", manager, handle)
	}
	if !manager.inputScope.AllProfiles || !journal.scope.AllProfiles || journal.query.Limit != 25 ||
		journal.query.Actor != "remote_agent" {
		t.Fatalf(
			"aggregate scopes/query = input:%#v journal:%#v query:%#v",
			manager.inputScope,
			journal.scope,
			journal.query,
		)
	}
}

func TestTerminalExitCleanupOutcomes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		stopped, failed bool
	}{
		{"plain exit", false, false},
		{"forced cleanup", true, false},
		{"failed cleanup", false, true},
	} {
		t.Run("Should retain the command status after "+tc.name, func(t *testing.T) {
			t.Parallel()
			exit := &terminalpkg.Exit{
				Cause: "exited", Code: new(0), At: time.Unix(1, 0).UTC(),
				BackgroundProcessesStopped: tc.stopped, BackgroundCleanupFailed: tc.failed,
			}
			manager := &terminalContextManagerStub{info: terminalpkg.Info{
				ID:        "term-a",
				WS:        "workspace-a",
				ProfileID: store.DefaultProfileID,
				Mode:      terminalpkg.ModePipe,
				Exit:      exit,
			}}
			handlers := NewBaseHandlers(&BaseHandlerConfig{
				TransportName: "udsapi", Terminal: &terminalProviderStub{Manager: manager},
			})
			router := gin.New()
			router.GET("/api/workspaces/:workspace_id/terminals", handlers.ListTerminals)
			router.DELETE("/api/workspaces/:workspace_id/terminals/:id", handlers.DeleteTerminal)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(
				t.Context(),
				http.MethodDelete,
				"/api/workspaces/workspace-a/terminals/term-a?include_cleanup=true",
				http.NoBody,
			))
			var closeResult contract.TerminalExitResponse
			if err := json.Unmarshal(response.Body.Bytes(), &closeResult); err != nil ||
				response.Code != http.StatusOK || closeResult.Exit == nil {
				t.Fatalf("close returned %d %s, error = %v", response.Code, response.Body, err)
			}
			listResponse := httptest.NewRecorder()
			router.ServeHTTP(listResponse, httptest.NewRequestWithContext(
				t.Context(), http.MethodGet, "/api/workspaces/workspace-a/terminals?include_cleanup=true", http.NoBody,
			))
			var list contract.TerminalListResponse
			// The HTTP envelope excludes the native tool's filter counts.
			decoder := json.NewDecoder(listResponse.Body)
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&list); err != nil {
				t.Fatalf("decode terminal list: %v", err)
			}
			if listResponse.Code != http.StatusOK || len(list.Terminals) != 1 {
				t.Fatalf("list returned %d with %d terminals", listResponse.Code, len(list.Terminals))
			}
			for _, got := range []*contract.TerminalExitPayload{closeResult.Exit, list.Terminals[0].Exit} {
				if got == nil || got.Code == nil || *got.Code != 0 || got.Cause != "exited" ||
					got.BackgroundProcessesStopped != tc.stopped || got.BackgroundCleanupFailed != tc.failed {
					t.Fatalf("exit = %+v, want %+v", got, exit)
				}
			}
			exec := contract.TerminalExecResponseFromDomain(terminalpkg.ExecResult{
				ExitCode: exit.Code, BackgroundProcessesStopped: tc.stopped, BackgroundCleanupFailed: tc.failed,
			})
			wait := contract.TerminalWaitResponseFromDomain(terminalpkg.WaitResult{
				Reason:                     "exit",
				ExitCode:                   exit.Code,
				BackgroundProcessesStopped: tc.stopped,
				BackgroundCleanupFailed:    tc.failed,
			})
			if exec.BackgroundCleanupFailed != tc.failed || wait.BackgroundCleanupFailed != tc.failed ||
				exec.BackgroundProcessesStopped != tc.stopped || wait.BackgroundProcessesStopped != tc.stopped {
				t.Fatalf("exec = %+v, wait = %+v, want %+v", exec, wait, exit)
			}
			if !tc.stopped && !tc.failed && strings.Contains(response.Body.String(), "background_") {
				t.Fatalf("plain exit acquired cleanup fields: %s", response.Body)
			}
		})
	}
}

// Invariant: released clients reject unknown fields, so a terminal read without include_context keeps
// the released shape. The same read with include_context=true carries every session and activity field.
func TestTerminalContextIsOptIn(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)
	info := terminalpkg.Info{
		ID: "term-a", WS: "workspace-a", ProfileID: store.DefaultProfileID, Mode: terminalpkg.ModePTY,
		Owner: &terminalpkg.Owner{
			SessionID: "sess-child", HomeSessionID: "sess-home", OpenedBy: terminalpkg.ActorKindAgent,
		},
		Foreground: &terminalpkg.Foreground{Command: "vim", StartedAt: time.Unix(1, 0).UTC()},
	}
	terminalFields := []string{`"owner"`, `"foreground"`}
	pendingField := []string{`"input_pending"`}
	requestFields := []string{`"source"`, `"expires_at"`, `"session_id"`, `"home_session_id"`}
	const base = "/api/workspaces/workspace-a/terminals"

	for _, testCase := range []struct {
		name, method, path, body string
		status                   int
		fields                   []string
	}{
		{"list", http.MethodGet, base, "", http.StatusOK, terminalFields},
		{"get", http.MethodGet, base + "/term-a", "", http.StatusOK, terminalFields},
		{"create", http.MethodPost, base, `{}`, http.StatusCreated, terminalFields},
		{"All projects list", http.MethodGet, "/api/terminals?all_workspaces=true", "", http.StatusOK, terminalFields},
		{"read", http.MethodGet, base + "/term-a/read", "", http.StatusOK, pendingField},
		{"wait", http.MethodPost, base + "/term-a/wait", `{"until":"exit"}`, http.StatusOK, pendingField},
		{"input requests", http.MethodGet, base + "/input-requests", "", http.StatusOK, requestFields},
	} {
		t.Run("Should gate the context of "+testCase.name, func(t *testing.T) {
			t.Parallel()
			manager := &terminalContextManagerStub{info: info}
			router := terminalProjectionRouter(manager)
			serve := func(includeContext string) *httptest.ResponseRecorder {
				t.Helper()
				path := testCase.path
				if includeContext != "" {
					separator := "?"
					if strings.Contains(path, "?") {
						separator = "&"
					}
					path += separator + "include_context=" + includeContext
				}
				request := httptest.NewRequestWithContext(
					t.Context(), testCase.method, path, strings.NewReader(testCase.body),
				)
				request.Header.Set("Content-Type", "application/json")
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				return response
			}

			for _, value := range []string{"", "false"} {
				released := serve(value)
				if released.Code != testCase.status || !strings.Contains(released.Body.String(), "term-a") {
					t.Fatalf("status/body = %d/%s, want %d", released.Code, released.Body.String(), testCase.status)
				}
				for _, field := range testCase.fields {
					if strings.Contains(released.Body.String(), field) {
						t.Fatalf("include_context=%q body = %s, want no %s", value, released.Body.String(), field)
					}
				}
			}
			if manager.wait.ReturnOnInput {
				t.Fatal("a released client must not get an early wait result that it cannot explain")
			}
			full := serve("true")
			for _, field := range testCase.fields {
				if full.Code != testCase.status || !strings.Contains(full.Body.String(), field) {
					t.Fatalf("status/body = %d/%s, want %s", full.Code, full.Body.String(), field)
				}
			}
			manager.mutations = 0
			invalid := serve("sometimes")
			if invalid.Code < http.StatusBadRequest || invalid.Code >= http.StatusInternalServerError {
				t.Fatalf("invalid include_context status/body = %d/%s", invalid.Code, invalid.Body.String())
			}
			if manager.mutations != 0 {
				t.Fatal("an invalid include_context must be refused before the process starts")
			}
		})
	}
}

// A released Web client already asks for context. That request must not change its exit schema.
func TestTerminalRunProjection(t *testing.T) {
	t.Parallel()
	const base = "/api/workspaces/workspace-a/terminals"
	info := terminalpkg.Info{
		ID:        "term-a",
		WS:        "workspace-a",
		ProfileID: store.DefaultProfileID,
		Run:       2,
		State:     "exited",
		Ended:     &terminalpkg.Ended{Reason: "daemon_restarted", Output: "saved"},
	}
	for _, path := range []string{base, base + "/term-a", base + "/term-a/read", "/api/terminals?all_workspaces=true"} {
		t.Run("Should hide ended records from released clients on "+path, func(t *testing.T) {
			t.Parallel()
			router := terminalProjectionRouter(&terminalContextManagerStub{info: info})
			for _, query := range []string{"", "include_context=true&include_cleanup=true", "include_run=true", "include_run=false"} {
				request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
				if request.URL.RawQuery != "" {
					request.URL.RawQuery += "&"
				}
				request.URL.RawQuery += query
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				visible := query == "include_run=true"
				status := http.StatusOK
				if !visible && strings.Contains(path, "term-a") {
					status = http.StatusNotFound
				}
				body := response.Body.String()
				if response.Code != status || strings.Contains(body, `"term-a"`) != visible ||
					strings.Contains(body, `"run":2`) != visible ||
					strings.Contains(body, `"ended"`) != visible {
					t.Fatalf("query %s: %d %s", query, response.Code, body)
				}
			}
		})
	}
	// UT-011. Both handlers must reject an old client before the handle receives the request.
	for route, body := range map[string]string{"wait": `{"until":"exit"}`, "signal": `{"signal":"TERM"}`} {
		t.Run("Should refuse an old "+route+" after a relaunch", func(t *testing.T) {
			t.Parallel()
			manager := &terminalContextManagerStub{info: terminalpkg.Info{Run: 2, ProfileID: store.DefaultProfileID}}
			response := httptest.NewRecorder()
			terminalProjectionRouter(
				manager,
			).ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodPost, base+"/term-a/"+route, strings.NewReader(body)))
			assertTerminalResponseCode(t, response, http.StatusConflict, "terminal_run_changed")
			if manager.wait.Until != "" {
				t.Fatal("wait reached the next run")
			}
		})
	}
}

func TestTerminalCleanupIsOptIn(t *testing.T) {
	t.Parallel()
	const root = "/api/workspaces/workspace-a/terminals"
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
	}{
		{"list", http.MethodGet, root, "", http.StatusOK},
		{"All projects list", http.MethodGet, "/api/terminals?all_workspaces=true", "", http.StatusOK},
		{"get", http.MethodGet, root + "/term-a", "", http.StatusOK},
		{"create", http.MethodPost, root, `{}`, http.StatusCreated},
		{"close", http.MethodDelete, root + "/term-a", "", http.StatusOK},
		{"exec", http.MethodPost, root + "/exec", `{"command":"true"}`, http.StatusOK},
		{"wait", http.MethodPost, root + "/term-a/wait", `{"until":"exit"}`, http.StatusOK},
	} {
		t.Run("Should negotiate cleanup independently on "+tc.name, func(t *testing.T) {
			t.Parallel()
			manager := &terminalContextManagerStub{info: terminalpkg.Info{
				ID:        "term-a",
				WS:        "workspace-a",
				ProfileID: store.DefaultProfileID,
				Mode:      terminalpkg.ModePipe,
				Exit: &terminalpkg.Exit{
					Cause:                      "exited",
					Code:                       new(0),
					BackgroundProcessesStopped: true,
					BackgroundCleanupFailed:    true,
				},
			}}
			router := terminalProjectionRouter(manager)
			serve := func(query string) *httptest.ResponseRecorder {
				t.Helper()
				request := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, strings.NewReader(tc.body))
				request.Header.Set("Content-Type", "application/json")
				if request.URL.RawQuery != "" && query != "" {
					query = "&" + query
				}
				request.URL.RawQuery += query
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				return response
			}
			invalid := serve("include_cleanup=sometimes")
			assertTerminalResponseCode(t, invalid, http.StatusBadRequest, terminalTransportInvalidRequest)
			if manager.mutations != 0 {
				t.Fatalf("invalid cleanup query caused %d mutations", manager.mutations)
			}
			for _, query := range []string{"", "include_context=true", "include_cleanup=false",
				"include_cleanup=true", "include_context=true&include_cleanup=true"} {
				response := serve(query)
				body := response.Body.String()
				hasCode := strings.Contains(body, `"code":0`) || strings.Contains(body, `"exit_code":0`)
				if response.Code != tc.status || !hasCode {
					t.Fatalf("query %q lost the command result: %d %s", query, response.Code, body)
				}
				if strings.Contains(query, "include_cleanup=true") {
					if !strings.Contains(body, `"background_processes_stopped":true`) ||
						!strings.Contains(body, `"background_cleanup_failed":true`) {
						t.Fatalf("query %q lost cleanup details: %s", query, body)
					}
				} else if strings.Contains(body, `"background_`) {
					t.Fatalf("query %q returned unknown exit fields: %s", query, body)
				}
			}
		})
	}
}

func terminalProjectionRouter(manager *terminalContextManagerStub) *gin.Engine {
	handlers := NewBaseHandlers(&BaseHandlerConfig{
		TransportName: "udsapi",
		Terminal:      terminalContextProviderStub{&terminalProviderStub{Manager: manager}, manager.info},
		Workspaces: workspaceServiceStub{list: func(context.Context) ([]workspacepkg.Workspace, error) {
			return []workspacepkg.Workspace{{ID: "workspace-a"}}, nil
		}},
	})
	router := gin.New()
	router.GET("/api/terminals", handlers.ListTerminalAggregate)
	group := router.Group("/api/workspaces/:workspace_id/terminals")
	group.GET("", handlers.ListTerminals)
	group.POST("", handlers.CreateTerminal)
	group.GET("/input-requests", handlers.ListTerminalInputRequests)
	group.POST("/exec", handlers.ExecTerminal)
	group.GET("/:id", handlers.GetTerminal)
	group.DELETE("/:id", handlers.DeleteTerminal)
	group.GET("/:id/read", handlers.ReadTerminal)
	group.POST("/:id/wait", handlers.WaitTerminal)
	group.POST("/:id/signal", handlers.SignalTerminal)
	return router
}

type terminalContextProviderStub struct {
	*terminalProviderStub
	info terminalpkg.Info
}

func (p terminalContextProviderStub) ListAggregate(context.Context, store.ReadScope) ([]terminalpkg.Info, error) {
	return []terminalpkg.Info{p.info}, nil
}

// terminalContextManagerStub answers every read with all context fields set.
type terminalContextManagerStub struct {
	terminalManagerStub
	info      terminalpkg.Info
	wait      terminalpkg.WaitCondition
	mutations int
}

func (m *terminalContextManagerStub) Close(
	context.Context, string, terminalpkg.ID, terminalpkg.Actor, terminalpkg.Signal,
) (*terminalpkg.Exit, error) {
	m.mutations++
	return m.info.Exit, nil
}

func (m *terminalContextManagerStub) Exec(
	context.Context, terminalpkg.ExecRequest,
) (*terminalpkg.ExecResult, error) {
	m.mutations++
	exit := m.info.Exit
	return &terminalpkg.ExecResult{
		ExitCode: exit.Code, BackgroundProcessesStopped: exit.BackgroundProcessesStopped,
		BackgroundCleanupFailed: exit.BackgroundCleanupFailed,
	}, nil
}

func (m *terminalContextManagerStub) Open(
	context.Context, terminalpkg.OpenRequest,
) (terminalpkg.Handle, error) {
	m.mutations++
	return &terminalContextHandleStub{info: m.info, manager: m}, nil
}

func (m *terminalContextManagerStub) Handle(
	context.Context, string, string, terminalpkg.ID,
) (terminalpkg.Handle, error) {
	return &terminalContextHandleStub{
		info: m.info,
		screenResult: &terminalpkg.ReadResult{
			Run:          m.info.Run,
			Ended:        m.info.Ended != nil,
			Content:      "term-a",
			InputPending: true,
		},
		manager: m,
	}, nil
}

func (m *terminalContextManagerStub) Get(
	context.Context, string, string, terminalpkg.ID,
) (*terminalpkg.Info, error) {
	return &m.info, nil
}

func (m *terminalContextManagerStub) List(context.Context, string, store.ReadScope) ([]terminalpkg.Info, error) {
	return []terminalpkg.Info{m.info}, nil
}

func (m *terminalContextManagerStub) InputRequests(
	context.Context, string, store.ReadScope, terminalpkg.ID,
) ([]terminalpkg.PendingInputRequest, error) {
	return []terminalpkg.PendingInputRequest{{
		ID: "input-a", TerminalID: m.info.ID, ProfileID: m.info.ProfileID,
		Source: terminalpkg.InputSourceDetected, ExpiresAt: new(time.Unix(2, 0).UTC()),
		SessionID: m.info.Owner.SessionID, HomeSessionID: m.info.Owner.HomeSessionID,
	}}, nil
}

type terminalContextHandleStub struct {
	terminalHandleStub
	manager *terminalContextManagerStub
}

func (h *terminalContextHandleStub) Wait(
	_ context.Context, condition terminalpkg.WaitCondition,
) (*terminalpkg.WaitResult, error) {
	h.manager.wait = condition
	if exit := h.info.Exit; exit != nil {
		return &terminalpkg.WaitResult{
			Reason: "exit", ExitCode: exit.Code, BackgroundProcessesStopped: exit.BackgroundProcessesStopped,
			BackgroundCleanupFailed: exit.BackgroundCleanupFailed,
		}, nil
	}
	return &terminalpkg.WaitResult{Reason: "still_running", Screen: "term-a", InputPending: true}, nil
}

// IT-007, IT-008. Both transports enforce session identity before credential delivery.
func TestTerminalCredentialCallers(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{"httpapi", "udsapi"} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			handle := terminalHandleStub{
				pending: &terminalpkg.PendingInputRequest{ID: "input-a"},
				answer:  &terminalpkg.InputOutcome{Outcome: "answered"},
			}
			manager := &terminalAgentManagerStub{handle: &terminalAgentHandleStub{terminalHandleStub: handle}}
			provider := &terminalProviderStub{Manager: manager}
			sessions := sessionManagerStub{
				status: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{
						ID:          id,
						State:       session.StateActive,
						ProfileID:   store.DefaultProfileID,
						WorkspaceID: "workspace-a",
						AgentName:   "coder",
					}, nil
				},
				activePromptRun: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
					return session.PromptRunIdentity{
						WorkspaceID: "workspace-a",
						ProfileID:   store.DefaultProfileID,
						SessionID:   id,
						RunID:       "run-a",
						TurnID:      "turn-a",
						Generation:  1,
					}, nil
				},
			}
			workspaces := workspaceResolveServiceStub{
				resolve: func(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{ID: id, WorkspaceID: id}, nil
				},
			}
			h := NewBaseHandlers(
				&BaseHandlerConfig{
					TransportName: transport,
					Terminal:      provider,
					Sessions:      sessions,
					Workspaces:    workspaces,
				},
			)
			router := gin.New()
			router.POST("/api/workspaces/:workspace_id/terminals/exec", h.ExecTerminal)
			router.POST(
				"/api/workspaces/:workspace_id/terminals/:id/input-requests/:request_id/answer",
				h.AnswerTerminalInputRequest,
			)
			post := func(ctx context.Context, path, body string, agent bool) *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(
					ctx,
					http.MethodPost,
					"/api/workspaces/workspace-a/terminals/"+path,
					strings.NewReader(body),
				)
				req.Header.Set("Content-Type", "application/json")
				if agent {
					req.Header.Set(agentidentity.HeaderSessionID, "session-a")
					req.Header.Set(agentidentity.HeaderAgent, "coder")
				}
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				return res
			}
			const answer = "term-a/input-requests/input-a/answer"
			ctx := testutil.Context(t)
			for _, caller := range []context.Context{ctx, ContextWithAppToken(ctx, apptoken.Token{})} {
				for _, tc := range []struct{ path, body string }{
					{"exec", "{\"command\":\"tool\",\"credentials\":[{\"env\":\"KEY\",\"ref\":\"op://a/b/c\"}]}"},
					{answer, "{\"credential\":{\"ref\":\"op://a/b/c\"}}"},
				} {
					assertTerminalResponseCode(
						t,
						post(caller, tc.path, tc.body, false),
						http.StatusBadRequest,
						"credential_session_required",
					)
				}
			}

			exec := post(
				ctx,
				"exec",
				"{\"command\":\"tool\",\"credentials\":[{\"ref\":\"op://a/b/c\",\"env\":\"KEY\"}]}",
				true,
			)
			if exec.Code != http.StatusAccepted || len(manager.exec.Credentials) != 1 ||
				manager.exec.Credentials[0].Env != "KEY" ||
				manager.exec.Actor.SessionID != "session-a" || manager.exec.Actor.TurnID != "turn-a" {
				t.Fatalf("session exec: %d %s", exec.Code, exec.Body)
			}
			res := post(ctx, answer, "{\"credential\":{\"ref\":\"op://a/b/c\"}}", true)
			if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "\"delivered\":true") ||
				!strings.Contains(res.Body.String(), "\"redacted\":true") ||
				strings.Contains(res.Body.String(), "delivered_bytes") {
				t.Fatalf("credential answer: %s", res.Body)
			}
			mixed := post(ctx, answer, "{\"input\":\"\",\"credential\":{\"ref\":\"op://a/b/c\"}}", true)
			assertTerminalResponseCode(t, mixed, http.StatusBadRequest, "credential_binding_invalid")
			plain := post(ctx, answer, "{\"input\":\"\"}", false)
			if plain.Code != http.StatusOK || !strings.Contains(plain.Body.String(), "\"delivered_bytes\":0") {
				t.Fatalf("plain answer: %s", plain.Body.String())
			}
		})
	}
}
