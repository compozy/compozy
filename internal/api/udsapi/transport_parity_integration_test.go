//go:build integration

package udsapi

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/httpapi"
	apispec "github.com/compozy/compozy/internal/api/spec"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/cases"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/credential/onepassword"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	transcriptpkg "github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const (
	transportUDSApprovalAgent    = "transport-uds-approver"
	transportUDSAutoTitleAgent   = "transport-uds-auto-title"
	transportUDSAutomationAgent  = "transport-uds-automation-runner"
	transportUDSFaultyAgent      = "transport-uds-faulty-runner"
	transportUDSObserveAgent     = "transport-uds-observe"
	transportUDSOverrideProvider = "qa-transport-override"
)

func TestUDSTransportCaseAccessMatchesHTTP(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should revoke origin access and return identical denied and missing responses over HTTP and UDS",
		func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "cases.db"))
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Errorf("db.Close error = %v, want nil", err)
				}
			})
			_, err = db.DB().
				ExecContext(t.Context(), `INSERT INTO profiles(id,name,color,icon,state,created_at) VALUES ('01K00000000000000000000091','Other','#123456','circle','active','2026-01-01T00:00:00Z')`)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			_, err = db.DB().
				ExecContext(t.Context(), `INSERT INTO cases(id,profile_id,workspace_id,origin_kind,title,opened_at,updated_at) VALUES ('other-profile-case','01K00000000000000000000091','public','synthetic','Foreign profile','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			for _, id := range []string{"private-only", "visible-attempt"} {
				_, err := db.DB().
					ExecContext(t.Context(), `INSERT INTO cases(id,profile_id,workspace_id,origin_kind,source_id,title,opened_at,updated_at)
				VALUES (?,?,'private','heartbeat_source','secret-source','Secret title','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, id, store.DefaultProfileID)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
				_, err = db.DB().
					ExecContext(t.Context(), `INSERT INTO case_signals(id,case_id,signal_key,title,url,first_seen_at,last_seen_at)
				VALUES (?,?,'SECRET-KEY','Secret signal','https://example.invalid/secret','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, "signal-"+id, id)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
			}
			_, err = db.DB().
				ExecContext(t.Context(), `INSERT INTO case_attempts(id,case_id,kind,workspace_id,profile_id,last_status,started_at,ended_at)
			VALUES ('visible-pick','visible-attempt','pick','public',?,'completed','2026-01-01T00:00:00Z','2026-01-01T00:01:00Z')`, store.DefaultProfileID)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			manager := &stubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{
					ID:          id,
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: "public",
					AgentName:   "coder",
					State:       session.StateActive,
				}, nil
			}}
			homePaths := newTestHomePaths(t)
			handlers := newTestHandlers(t, manager, stubObserver{}, homePaths)
			handlers.SessionCatalog = db
			handlers.Workspaces = apitestutil.StubWorkspaceService{
				ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
					return []workspacepkg.Workspace{{ID: "public"}, {ID: "private"}}, nil
				},
			}
			var allowed atomic.Bool
			allowed.Store(true)
			handlers.WorkspaceAccess = apitestutil.StubWorkspaceAccessPolicy{
				AuthorizeFn: func(_ context.Context, req workspaceaccess.Request) (workspaceaccess.Decision, error) {
					return workspaceaccess.Decision{
						Allowed: req.Target.Kind == workspaceaccess.TargetWorkspace &&
							req.Target.WorkspaceID == "private" &&
							allowed.Load(),
					}, nil
				},
			}
			udsEngine := newTestRouter(t, handlers)
			httpEngine := gin.New()
			cfg := testConfigForTest(homePaths)
			cfg.HTTP.Host = "127.0.0.1"
			_, err = httpapi.New(
				httpapi.WithEngine(httpEngine),
				httpapi.WithHomePaths(homePaths),
				httpapi.WithConfig(&cfg),
				httpapi.WithHost(cfg.HTTP.Host),
				httpapi.WithSessionManager(manager),
				httpapi.WithSessionCatalog(db),
				httpapi.WithObserver(stubObserver{}),
				httpapi.WithWorkspaceResolver(handlers.Workspaces),
				httpapi.WithWorkspaceAccessPolicy(handlers.WorkspaceAccess),
				httpapi.WithNow(handlers.Now),
			)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			httpServer := httptest.NewServer(httpEngine)
			t.Cleanup(httpServer.Close)
			socketDir, err := os.MkdirTemp("", "case-uds-")
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			t.Cleanup(func() {
				if err := os.RemoveAll(socketDir); err != nil {
					t.Errorf("os.RemoveAll error = %v, want nil", err)
				}
			})
			socket := filepath.Join(socketDir, "api.sock")
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatalf("unexpected error = %v, want nil", err)
			}
			udsServer := &http.Server{Handler: udsEngine, ReadHeaderTimeout: time.Second}
			serveDone := make(chan error, 1)
			go func() { serveDone <- udsServer.Serve(listener) }()
			t.Cleanup(
				func() {
					if err := udsServer.Close(); err != nil {
						t.Errorf("udsServer.Close error = %v, want nil", err)
					}
					if err := <-serveDone; !errors.Is(err, http.ErrServerClosed) {
						t.Errorf("<-serveDone = %v, want %v", err, http.ErrServerClosed)
					}
				},
			)
			transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			}}
			t.Cleanup(transport.CloseIdleConnections)
			udsClient := &http.Client{Transport: transport, Timeout: 5 * time.Second}
			get := func(client *http.Client, base, path string) (int, []byte) {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+path, nil)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
				req.Header.Set(agentidentity.HeaderSessionID, "caller")
				req.Header.Set(agentidentity.HeaderAgent, "coder")
				resp, err := client.Do(req)
				if err != nil {
					t.Fatalf("unexpected error = %v, want nil", err)
				}
				body, err := io.ReadAll(resp.Body)
				if err := errors.Join(err, resp.Body.Close()); err != nil {
					t.Fatalf("errors.Join error = %v, want nil", err)
				}
				return resp.StatusCode, body
			}
			for _, client := range []struct {
				client *http.Client
				base   string
			}{{httpServer.Client(), httpServer.URL}, {udsClient, "http://localhost"}} {
				status, body := get(client.client, client.base, "/api/cases/private-only")
				if actual := status; actual != http.StatusOK {
					t.Fatalf("status = %#v, want %#v; response = %s", actual, http.StatusOK, string(body))
				}
				if !strings.Contains(string(body), "SECRET-KEY") {
					t.Fatalf("string(body) = %q, want substring %q", string(body), "SECRET-KEY")
				}
			}
			allowed.Store(false)
			var parity []byte
			for _, client := range []struct {
				client *http.Client
				base   string
			}{{httpServer.Client(), httpServer.URL}, {udsClient, "http://localhost"}} {
				status, denied := get(client.client, client.base, "/api/cases/private-only")
				if actual := status; actual != http.StatusNotFound {
					t.Fatalf("status = %#v, want %#v; response = %s", actual, http.StatusNotFound, string(denied))
				}
				missingStatus, missing := get(client.client, client.base, "/api/cases/missing")
				if actual := missingStatus; actual != status {
					t.Fatalf("missingStatus = %#v, want %#v", actual, status)
				}
				if !jsonEqual([]byte(string(denied)), []byte(string(missing))) {
					t.Fatalf("JSON payloads differ: got %s, want %s", string(missing), string(denied))
				}
				foreignStatus, foreign := get(client.client, client.base, "/api/cases/other-profile-case")
				if actual := foreignStatus; actual != missingStatus {
					t.Fatalf("foreignStatus = %#v, want %#v", actual, missingStatus)
				}
				if !jsonEqual([]byte(string(missing)), []byte(string(foreign))) {
					t.Fatalf("JSON payloads differ: got %s, want %s", string(foreign), string(missing))
				}
				if parity != nil {
					if !jsonEqual([]byte(string(parity)), []byte(string(denied))) {
						t.Fatalf("JSON payloads differ: got %s, want %s", string(denied), string(parity))
					}
				}
				parity = denied
				status, body := get(client.client, client.base, "/api/cases/visible-attempt")
				if actual := status; actual != http.StatusOK {
					t.Fatalf("status = %#v, want %#v; response = %s", actual, http.StatusOK, string(body))
				}
				var value cases.Case
				if err := json.Unmarshal(body, &value); err != nil {
					t.Fatalf("json.Unmarshal error = %v, want nil", err)
				}
				if actual := value.Origin.Accessible; actual {
					t.Fatalf("value.Origin.Accessible = %v, want false", actual)
				}
				if actual := len(value.Origin.Signals); actual != 0 {
					t.Fatalf("len(value.Origin.Signals) = %d, want zero", actual)
				}
				if actual := value.Batch; actual != nil {
					t.Fatalf("value.Batch = %#v, want nil", actual)
				}
				for _, hidden := range []string{"SECRET-KEY", "Secret title", "Secret signal", "secret-source", "https://example.invalid/secret"} {
					if strings.Contains(string(body), hidden) {
						t.Fatalf("string(body) = %q, want no substring %q", string(body), hidden)
					}
				}
				for _, filter := range []string{"q=SECRET-KEY", "q=Secret%20title", "q=https%3A%2F%2Fexample.invalid%2Fsecret", "source=secret-source"} {
					status, body = get(client.client, client.base, "/api/cases?stage=all&"+filter)
					if actual := status; actual != http.StatusOK {
						t.Fatalf("status = %#v, want %#v; response = %s", actual, http.StatusOK, string(body))
					}
					var page cases.Page
					if err := json.Unmarshal(body, &page); err != nil {
						t.Fatalf("json.Unmarshal error = %v, want nil", err)
					}
					if actual := page.Total; actual != 0 {
						t.Fatalf("page.Total = %v, want zero", actual)
					}
					if actual := page.NoWorkTotal; actual != 0 {
						t.Fatalf("page.NoWorkTotal = %v, want zero", actual)
					}
					if actual := len(page.Cases); actual != 0 {
						t.Fatalf("len(page.Cases) = %d, want zero", actual)
					}
				}
			}
		},
	)
}

func TestUDSTransportSessionOwnerProjectionMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should return the same minimal session owner over HTTP and UDS", func(t *testing.T) {
		t.Parallel()

		runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
				FixtureAgent: "automation-runner",
				AgentName:    transportUDSAutomationAgent,
			}},
		})

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		sessionPayload, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName:     transportUDSAutomationAgent,
			WorkspacePath: runtimeHarness.WorkspaceRoot,
		})
		if err != nil {
			t.Fatalf("CreateSession() error = %v", err)
		}
		sessionPayload = waitForTransportSessionActive(t, ctx, runtimeHarness, sessionPayload)

		clients, err := runtimeHarness.TransportClients()
		if err != nil {
			t.Fatalf("TransportClients() error = %v", err)
		}
		path := "/api/sessions/" + url.PathEscape(sessionPayload.ID) + "/owner"
		httpResponse := mustUnixRequest(t, clients.HTTPClient, http.MethodGet, runtimeHarness.HTTPURL(path), nil, nil)
		udsResponse := mustUnixRequest(t, clients.UDSClient, http.MethodGet, runtimeHarness.UDSURL(path), nil, nil)
		httpBody := readAndCloseHTTPBody(t, httpResponse)
		udsBody := readAndCloseHTTPBody(t, udsResponse)

		if httpResponse.StatusCode != http.StatusOK || udsResponse.StatusCode != http.StatusOK {
			t.Fatalf(
				"owner status parity = HTTP %d / UDS %d, want %d; bodies=%s / %s",
				httpResponse.StatusCode,
				udsResponse.StatusCode,
				http.StatusOK,
				httpBody,
				udsBody,
			)
		}
		if !bytes.Equal(httpBody, udsBody) {
			t.Fatalf("owner payloads differ: HTTP=%s UDS=%s", httpBody, udsBody)
		}

		var fields map[string]json.RawMessage
		if err := json.Unmarshal(httpBody, &fields); err != nil {
			t.Fatalf("json.Unmarshal(owner fields) error = %v; body=%s", err, httpBody)
		}
		if len(fields) != 3 || fields["session_id"] == nil || fields["workspace_id"] == nil ||
			fields["workspace_name"] == nil {
			t.Fatalf("owner fields = %v, want exactly session_id workspace_id workspace_name", fields)
		}

		var owner compozycontract.SessionOwner
		if err := json.Unmarshal(httpBody, &owner); err != nil {
			t.Fatalf("json.Unmarshal(owner) error = %v", err)
		}
		if owner.SessionID != sessionPayload.ID || owner.WorkspaceID != sessionPayload.WorkspaceID ||
			strings.TrimSpace(owner.WorkspaceName) == "" {
			t.Fatalf(
				"owner = %#v, want session %q workspace %q and non-empty name",
				owner,
				sessionPayload.ID,
				sessionPayload.WorkspaceID,
			)
		}
	})
}

func TestUDSTransportSessionCommandsProjectionMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should return the same session command catalog and workspace fence over HTTP and UDS", func(t *testing.T) {
		t.Parallel()

		runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
				FixtureAgent: "automation-runner",
				AgentName:    transportUDSAutomationAgent,
			}},
		})

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		created, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName:     transportUDSAutomationAgent,
			WorkspacePath: runtimeHarness.WorkspaceRoot,
		})
		if err != nil {
			t.Fatalf("CreateSession() error = %v", err)
		}
		created = waitForTransportSessionActive(t, ctx, runtimeHarness, created)

		clients, err := runtimeHarness.TransportClients()
		if err != nil {
			t.Fatalf("TransportClients() error = %v", err)
		}
		path := transportHarnessSessionPath(t, runtimeHarness, created.ID, "/commands")
		httpResponse := mustUnixRequest(t, clients.HTTPClient, http.MethodGet, runtimeHarness.HTTPURL(path), nil, nil)
		udsResponse := mustUnixRequest(t, clients.UDSClient, http.MethodGet, runtimeHarness.UDSURL(path), nil, nil)
		httpBody := readAndCloseHTTPBody(t, httpResponse)
		udsBody := readAndCloseHTTPBody(t, udsResponse)
		if httpResponse.StatusCode != http.StatusOK || udsResponse.StatusCode != http.StatusOK {
			t.Fatalf(
				"session commands status parity = HTTP %d / UDS %d, want %d; bodies=%s / %s",
				httpResponse.StatusCode,
				udsResponse.StatusCode,
				http.StatusOK,
				httpBody,
				udsBody,
			)
		}
		if !jsonEqual(httpBody, udsBody) {
			t.Fatalf("session commands payloads differ: HTTP=%s UDS=%s", httpBody, udsBody)
		}

		var catalog compozycontract.SessionCommandsResponse
		if err := json.Unmarshal(httpBody, &catalog); err != nil {
			t.Fatalf("json.Unmarshal(session commands) error = %v; body=%s", err, httpBody)
		}
		if strings.TrimSpace(catalog.Revision) == "" || len(catalog.Commands) == 0 {
			t.Fatalf("session commands catalog = %#v, want non-empty revision and commands", catalog)
		}
		for _, command := range catalog.Commands {
			if strings.Contains(command.Source.Key, string(filepath.Separator)) ||
				strings.Contains(command.Source.Key, "/") {
				t.Fatalf("session command source key = %q, want path-free identity", command.Source.Key)
			}
		}

		foreignPath := "/api/workspaces/foreign-workspace/sessions/" + url.PathEscape(created.ID) + "/commands"
		httpForeign := mustUnixRequest(
			t,
			clients.HTTPClient,
			http.MethodGet,
			runtimeHarness.HTTPURL(foreignPath),
			nil,
			nil,
		)
		udsForeign := mustUnixRequest(
			t,
			clients.UDSClient,
			http.MethodGet,
			runtimeHarness.UDSURL(foreignPath),
			nil,
			nil,
		)
		httpForeignBody := readAndCloseHTTPBody(t, httpForeign)
		udsForeignBody := readAndCloseHTTPBody(t, udsForeign)
		if httpForeign.StatusCode != http.StatusNotFound || udsForeign.StatusCode != http.StatusNotFound {
			t.Fatalf(
				"foreign session commands status parity = HTTP %d / UDS %d, want %d; bodies=%s / %s",
				httpForeign.StatusCode,
				udsForeign.StatusCode,
				http.StatusNotFound,
				httpForeignBody,
				udsForeignBody,
			)
		}
		if !jsonEqual(httpForeignBody, udsForeignBody) {
			t.Fatalf("foreign session commands errors differ: HTTP=%s UDS=%s", httpForeignBody, udsForeignBody)
		}
	})
}

func TestUDSTransportSkillProjectionAndExposureErrorsMatchHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}
	tests := []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
	}{
		{name: "list fields", method: http.MethodGet, path: "/api/skills", wantStatus: http.StatusOK},
		{name: "detail fields", method: http.MethodGet, path: "/api/skills/compozy", wantStatus: http.StatusOK},
		{name: "expose refusal", method: http.MethodPost, path: "/api/skills/compozy/expose",
			body: []byte(`{"targets":["agents"]}`), wantStatus: http.StatusConflict},
		{name: "unexpose refusal", method: http.MethodPost, path: "/api/skills/compozy/unexpose",
			body: []byte(`{"targets":["agents"]}`), wantStatus: http.StatusConflict},
	}
	for _, test := range tests {
		t.Run("Should preserve "+test.name, func(t *testing.T) {
			t.Parallel()
			httpResponse := mustUnixRequest(
				t, clients.HTTPClient, test.method, runtimeHarness.HTTPURL(test.path), test.body, nil,
			)
			udsResponse := mustUnixRequest(
				t, clients.UDSClient, test.method, runtimeHarness.UDSURL(test.path), test.body, nil,
			)
			httpBody := readAndCloseHTTPBody(t, httpResponse)
			udsBody := readAndCloseHTTPBody(t, udsResponse)
			if httpResponse.StatusCode != test.wantStatus || udsResponse.StatusCode != test.wantStatus {
				t.Fatalf(
					"skill status parity = HTTP %d / UDS %d, want %d; bodies=%s / %s",
					httpResponse.StatusCode, udsResponse.StatusCode, test.wantStatus, httpBody, udsBody,
				)
			}
			if !jsonEqual(httpBody, udsBody) {
				t.Fatalf("skill payload parity differs: HTTP=%s UDS=%s", httpBody, udsBody)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(httpBody, &fields); err != nil {
				t.Fatalf("json.Unmarshal(skill parity fields) error = %v", err)
			}
			if test.wantStatus == http.StatusConflict {
				var failure compozycontract.SkillExposureFailureResponse
				if err := json.Unmarshal(httpBody, &failure); err != nil {
					t.Fatalf("json.Unmarshal(skill exposure failure) error = %v", err)
				}
				if failure.Error.Code != "expose_failed" || len(failure.Results) != 1 {
					t.Fatalf("skill exposure failure = %#v", failure)
				}
				return
			}
			if test.path == "/api/skills/compozy" {
				var detail compozycontract.SkillResponse
				if err := json.Unmarshal(httpBody, &detail); err != nil {
					t.Fatalf("json.Unmarshal(skill detail) error = %v", err)
				}
				if detail.Skill.Origin != "" || detail.Skill.Exposures == nil || len(*detail.Skill.Exposures) != 0 {
					t.Fatalf("skill detail = %#v, want explicit empty origin/exposures", detail)
				}
			}
		})
	}
}

func TestUDSTransportCmdPaletteViewRoutesMatchHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}
	workspace := url.QueryEscape(runtimeHarness.WorkspaceID)
	testCases := []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
		wantError  string
	}{
		{
			name:       "reject a missing declarative view",
			method:     http.MethodGet,
			path:       "/api/cmd-palette/views/ext.missing.recent?workspace=" + workspace,
			wantStatus: http.StatusNotFound,
			wantError:  "view_error",
		},
		{
			name:       "reject a stream cursor without an epoch",
			method:     http.MethodGet,
			path:       "/api/cmd-palette/views/ext.missing.recent/stream?workspace=" + workspace + "&after=1",
			wantStatus: http.StatusBadRequest,
			wantError:  "view_error",
		},
		{
			name:       "reject a program open without client identity",
			method:     http.MethodPost,
			path:       "/api/cmd-palette/views/ext.missing.browser/open",
			body:       []byte(`{"workspace":"` + runtimeHarness.WorkspaceID + `"}`),
			wantStatus: http.StatusUnauthorized,
			wantError:  "client_unauthorized",
		},
		{
			name:       "reject a missing program stream",
			method:     http.MethodGet,
			path:       "/api/cmd-palette/view-sessions/vs_missing/stream?token=vst_missing",
			wantStatus: http.StatusGone,
			wantError:  "session_gone",
		},
		{
			name:       "reject a missing program event",
			method:     http.MethodPost,
			path:       "/api/cmd-palette/view-sessions/vs_missing/events",
			body:       []byte(`{"handler":"h","revision":"vr_1","seq":1}`),
			wantStatus: http.StatusGone,
			wantError:  "session_gone",
		},
		{
			name:       "close a missing program session idempotently",
			method:     http.MethodDelete,
			path:       "/api/cmd-palette/view-sessions/vs_missing",
			wantStatus: http.StatusOK,
		},
	}
	for _, testCase := range testCases {
		t.Run("Should "+testCase.name, func(t *testing.T) {
			t.Parallel()
			httpResponse := mustUnixRequest(
				t, clients.HTTPClient, testCase.method, runtimeHarness.HTTPURL(testCase.path), testCase.body, nil,
			)
			udsResponse := mustUnixRequest(
				t, clients.UDSClient, testCase.method, runtimeHarness.UDSURL(testCase.path), testCase.body, nil,
			)
			httpBody := readAndCloseHTTPBody(t, httpResponse)
			udsBody := readAndCloseHTTPBody(t, udsResponse)
			if httpResponse.StatusCode != testCase.wantStatus || udsResponse.StatusCode != testCase.wantStatus {
				t.Fatalf(
					"status parity = HTTP %d / UDS %d, want %d; bodies=%s / %s",
					httpResponse.StatusCode, udsResponse.StatusCode, testCase.wantStatus, httpBody, udsBody,
				)
			}
			if testCase.wantError != "" {
				var httpErr, udsErr compozycontract.CmdPaletteError
				if err := json.Unmarshal(httpBody, &httpErr); err != nil {
					t.Fatalf("json.Unmarshal(HTTP error) error = %v body=%s", err, httpBody)
				}
				if err := json.Unmarshal(udsBody, &udsErr); err != nil {
					t.Fatalf("json.Unmarshal(UDS error) error = %v body=%s", err, udsBody)
				}
				if httpErr.Error != testCase.wantError || udsErr.Error != testCase.wantError {
					t.Fatalf(
						"error code = HTTP %q / UDS %q, want %q",
						httpErr.Error, udsErr.Error, testCase.wantError,
					)
				}
			}
			if !jsonEqual(httpBody, udsBody) {
				t.Fatalf("payload parity differs: HTTP=%s UDS=%s", httpBody, udsBody)
			}
		})
	}
}

func TestUDSTransportDaemonDrainMatchesHTTPAndCLI(t *testing.T) {
	t.Run("Should expose identical safe-to-stop readouts", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)

		runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		assertStatus := func(want compozycontract.DrainStatusResponse) {
			t.Helper()

			var httpStatus, udsStatus, cliStatus compozycontract.DrainStatusResponse
			if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, "/api/drain", nil, &httpStatus); err != nil {
				t.Fatalf("HTTP drain status error = %v", err)
			}
			if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, "/api/drain", nil, &udsStatus); err != nil {
				t.Fatalf("UDS drain status error = %v", err)
			}
			if err := runtimeHarness.CLI.RunJSON(ctx, &cliStatus, "drain", "--status", "-o", "json"); err != nil {
				t.Fatalf("CLI drain status error = %v", err)
			}
			if httpStatus != want || udsStatus != want || cliStatus != want {
				t.Fatalf(
					"read-only drain status = HTTP %#v UDS %#v CLI %#v, want %#v",
					httpStatus,
					udsStatus,
					cliStatus,
					want,
				)
			}
		}

		var httpDraining compozycontract.DrainStatusResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodPost, "/api/drain", nil, &httpDraining); err != nil {
			t.Fatalf("HTTP drain error = %v", err)
		}
		var udsDraining compozycontract.DrainStatusResponse
		if err := runtimeHarness.UDSJSON(ctx, http.MethodPost, "/api/drain", nil, &udsDraining); err != nil {
			t.Fatalf("UDS drain error = %v", err)
		}
		var cliDraining compozycontract.DrainStatusResponse
		if err := runtimeHarness.CLI.RunJSON(ctx, &cliDraining, "drain", "-o", "json"); err != nil {
			t.Fatalf("CLI drain error = %v", err)
		}
		if httpDraining.State != compozycontract.DrainStateDraining ||
			httpDraining != udsDraining || udsDraining != cliDraining {
			t.Fatalf("drain parity mismatch: HTTP=%#v UDS=%#v CLI=%#v", httpDraining, udsDraining, cliDraining)
		}
		if !httpDraining.AdmissionClosed ||
			!httpDraining.AuthoritativeClaimsSettled ||
			!httpDraining.SessionExecutionSettled ||
			!httpDraining.SafeToStop {
			t.Fatalf("drain safety status = %#v, want closed and safe to stop", httpDraining)
		}
		assertStatus(httpDraining)

		var cliActive compozycontract.DrainStatusResponse
		if err := runtimeHarness.CLI.RunJSON(ctx, &cliActive, "undrain", "-o", "json"); err != nil {
			t.Fatalf("CLI undrain error = %v", err)
		}
		var udsActive compozycontract.DrainStatusResponse
		if err := runtimeHarness.UDSJSON(ctx, http.MethodPost, "/api/undrain", nil, &udsActive); err != nil {
			t.Fatalf("UDS undrain error = %v", err)
		}
		var httpActive compozycontract.DrainStatusResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodPost, "/api/undrain", nil, &httpActive); err != nil {
			t.Fatalf("HTTP undrain error = %v", err)
		}
		if cliActive.State != compozycontract.DrainStateActive ||
			cliActive != udsActive || udsActive != httpActive {
			t.Fatalf("undrain parity mismatch: CLI=%#v UDS=%#v HTTP=%#v", cliActive, udsActive, httpActive)
		}
		if cliActive.AdmissionClosed || cliActive.SafeToStop {
			t.Fatalf("undrain safety status = %#v, want open and unsafe to stop", cliActive)
		}

		assertStatus(cliActive)
	})

	t.Run("Should release only admission owned by the updating CLI", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)

		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		for _, step := range []struct {
			path  string
			owner string
			state compozycontract.DrainState
		}{
			{"/api/drain", "", compozycontract.DrainStateDraining},
			{"/api/drain", "update", compozycontract.DrainStateDraining},
			{"/api/undrain", "update", compozycontract.DrainStateDraining},
			{"/api/undrain", "", compozycontract.DrainStateActive},
			{"/api/drain", "update", compozycontract.DrainStateDraining},
			{"/api/undrain", "other", compozycontract.DrainStateDraining},
			{"/api/undrain", "update", compozycontract.DrainStateActive},
			{"/api/drain", "update", compozycontract.DrainStateDraining},
			{"/api/drain", "", compozycontract.DrainStateDraining},
			{"/api/undrain", "update", compozycontract.DrainStateDraining},
		} {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, harness.UDSURL(step.path), nil)
			if err != nil {
				t.Fatal(err)
			}
			if step.owner != "" {
				req.Header.Set(compozycontract.DrainOwnerHeader, step.owner)
			}
			response, err := harness.UDSClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var status compozycontract.DrainStatusResponse
			decodeErr := json.NewDecoder(response.Body).Decode(&status)
			if err := errors.Join(decodeErr, response.Body.Close()); err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusOK || status.State != step.state {
				t.Fatalf(
					"%s owner %q = %d %#v, want %q",
					step.path,
					step.owner,
					response.StatusCode,
					status,
					step.state,
				)
			}
		}
	})
}

func TestUDSTransportRuntimeMemoryDoctorMatchesHTTPAndCLI(t *testing.T) {
	t.Run("Should return identical runtime memory data over HTTP UDS and CLI", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)

		runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		var httpPayload compozycontract.DoctorPayload
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, "/api/doctor", nil, &httpPayload); err != nil {
			t.Fatalf("HTTP doctor error = %v", err)
		}
		var udsPayload compozycontract.DoctorPayload
		if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, "/api/doctor", nil, &udsPayload); err != nil {
			t.Fatalf("UDS doctor error = %v", err)
		}
		var cliPayload compozycontract.DoctorPayload
		if err := runtimeHarness.CLI.RunJSON(ctx, &cliPayload, "doctor", "-o", "json"); err != nil {
			t.Fatalf("CLI doctor error = %v", err)
		}

		httpItem := transportDoctorItem(t, httpPayload, "runtime.memory")
		udsItem := transportDoctorItem(t, udsPayload, "runtime.memory")
		cliItem := transportDoctorItem(t, cliPayload, "runtime.memory")
		if !reflect.DeepEqual(httpItem, udsItem) || !reflect.DeepEqual(udsItem, cliItem) {
			t.Fatalf("runtime.memory parity mismatch: HTTP=%#v UDS=%#v CLI=%#v", httpItem, udsItem, cliItem)
		}
		if httpItem.Evidence["enabled"] != true || httpItem.Evidence["active"] != true ||
			httpItem.Evidence["resident_memory_available"] != true ||
			!transportPositiveNumber(httpItem.Evidence["resident_memory_bytes"]) ||
			!transportPositiveNumber(httpItem.Evidence["heap_alloc_bytes"]) ||
			!transportPositiveNumber(httpItem.Evidence["goroutines"]) {
			t.Fatalf("runtime.memory evidence = %#v, want populated daemon snapshot", httpItem.Evidence)
		}
		for _, name := range []string{
			"non_go_memory_bytes", "sqlite_cache_bytes", "tool_catalogs", "tool_catalog_bytes",
			"session_rows", "session_rows_bytes", "history_cache_bytes", "hosted_sessions_http", "hosted_sessions_stdio",
		} {
			if value, ok := httpItem.Evidence[name].(float64); !ok || value < 0 {
				t.Fatalf("runtime.memory %s = %v, want a nonnegative number", name, httpItem.Evidence[name])
			}
		}
	})
}

func TestUDSTransportWindowManagerMatchesHTTP(t *testing.T) {
	t.Run(
		"Should preserve window manager reads mutations clients layouts and errors across real transports",
		func(t *testing.T) {
			t.Parallel()
			acpmock.RequireDriver(t)

			runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				MockAgents: []e2etest.MockAgentSpec{{
					FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
					FixtureAgent: "automation-runner",
					AgentName:    transportUDSAutomationAgent,
				}},
			})
			clients, err := runtimeHarness.TransportClients()
			if err != nil {
				t.Fatalf("TransportClients() error = %v", err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()

			basePath := "/api/workspaces/" + url.PathEscape(runtimeHarness.WorkspaceID) + "/window-manager"
			var httpSnapshot compozycontract.WindowManagerSnapshot
			if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, basePath, nil, &httpSnapshot); err != nil {
				t.Fatalf("HTTP window manager snapshot error = %v", err)
			}
			var udsSnapshot compozycontract.WindowManagerSnapshot
			if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, basePath, nil, &udsSnapshot); err != nil {
				t.Fatalf("UDS window manager snapshot error = %v", err)
			}
			if !reflect.DeepEqual(httpSnapshot, udsSnapshot) {
				t.Fatalf("window manager snapshot parity mismatch: HTTP=%#v UDS=%#v", httpSnapshot, udsSnapshot)
			}

			createRequest := windowManagerTransportCreateDesktopRequest(
				runtimeHarness.WorkspaceID,
				httpSnapshot.Revision,
				"desktop-http",
			)
			var httpPreview compozycontract.WindowManagerPreview
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/preview",
				createRequest,
				&httpPreview,
			); err != nil {
				t.Fatalf("HTTP window manager preview error = %v", err)
			}
			var udsPreview compozycontract.WindowManagerPreview
			if err := runtimeHarness.UDSJSON(
				ctx,
				http.MethodPost,
				basePath+"/preview",
				createRequest,
				&udsPreview,
			); err != nil {
				t.Fatalf("UDS window manager preview error = %v", err)
			}
			if !reflect.DeepEqual(httpPreview, udsPreview) {
				t.Fatalf("window manager preview parity mismatch: HTTP=%#v UDS=%#v", httpPreview, udsPreview)
			}

			var httpMutation compozycontract.WindowManagerResult
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/commands",
				createRequest,
				&httpMutation,
			); err != nil {
				t.Fatalf("HTTP window manager command error = %v", err)
			}
			if !httpMutation.Applied || httpMutation.Snapshot.Revision != httpSnapshot.Revision+1 {
				t.Fatalf(
					"HTTP window manager mutation = %#v, want applied revision %d",
					httpMutation,
					httpSnapshot.Revision+1,
				)
			}

			udsCreateRequest := windowManagerTransportCreateDesktopRequest(
				runtimeHarness.WorkspaceID,
				httpMutation.Snapshot.Revision,
				"desktop-uds",
			)
			var udsMutation compozycontract.WindowManagerResult
			if err := runtimeHarness.UDSJSON(
				ctx,
				http.MethodPost,
				basePath+"/commands",
				udsCreateRequest,
				&udsMutation,
			); err != nil {
				t.Fatalf("UDS window manager command error = %v", err)
			}
			if !udsMutation.Applied || udsMutation.Snapshot.Revision != httpMutation.Snapshot.Revision+1 {
				t.Fatalf(
					"UDS window manager mutation = %#v, want applied revision %d",
					udsMutation,
					httpMutation.Snapshot.Revision+1,
				)
			}

			// Moving a tab places it immediately after its target.
			openRequest := func(
				revision compozycontract.WindowManagerRevision,
				windowID string,
			) compozycontract.WindowManagerCommandRequest {
				return windowManagerTransportCommandRequest(
					runtimeHarness.WorkspaceID,
					revision,
					compozycontract.WindowManagerCommandWindowOpen,
					json.RawMessage(fmt.Sprintf(
						`{"window":{"id":%q,"app":"settings","route":{"pathname":%q,"search":{}},`+
							`"desktop_id":"desktop-default","insert_tiled":false}}`,
						windowID,
						"/settings/"+windowID,
					)),
				)
			}
			var firstOpen compozycontract.WindowManagerResult
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/commands",
				openRequest(udsMutation.Snapshot.Revision, "window-a"),
				&firstOpen,
			); err != nil {
				t.Fatalf("HTTP window.open error = %v", err)
			}
			var secondOpen compozycontract.WindowManagerResult
			if err := runtimeHarness.UDSJSON(
				ctx,
				http.MethodPost,
				basePath+"/commands",
				openRequest(firstOpen.Snapshot.Revision, "window-b"),
				&secondOpen,
			); err != nil {
				t.Fatalf("UDS window.open error = %v", err)
			}
			groupRequest := windowManagerTransportCommandRequest(
				runtimeHarness.WorkspaceID,
				secondOpen.Snapshot.Revision,
				compozycontract.WindowManagerCommandWindowMove,
				json.RawMessage(
					`{"window_id":"window-b","destination_desktop_id":"desktop-default","target_window_id":"window-a","placement":"tab"}`,
				),
			)
			var httpGroupPreview compozycontract.WindowManagerPreview
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/preview",
				groupRequest,
				&httpGroupPreview,
			); err != nil {
				t.Fatalf("HTTP window.move preview error = %v", err)
			}
			var udsGroupPreview compozycontract.WindowManagerPreview
			if err := runtimeHarness.UDSJSON(
				ctx,
				http.MethodPost,
				basePath+"/preview",
				groupRequest,
				&udsGroupPreview,
			); err != nil {
				t.Fatalf("UDS window.move preview error = %v", err)
			}
			if !reflect.DeepEqual(httpGroupPreview, udsGroupPreview) {
				t.Fatalf(
					"window.move preview parity mismatch: HTTP=%#v UDS=%#v",
					httpGroupPreview,
					udsGroupPreview,
				)
			}
			var grouped compozycontract.WindowManagerResult
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/commands",
				groupRequest,
				&grouped,
			); err != nil {
				t.Fatalf("HTTP window.move error = %v", err)
			}
			groupedDesktop := requireWindowManagerDesktop(t, grouped.Snapshot, "desktop-default")
			if !grouped.Applied || grouped.Snapshot.Version != windowmanager.SnapshotVersion ||
				grouped.Snapshot.Windows["window-a"].TabID == grouped.Snapshot.Windows["window-b"].TabID ||
				len(groupedDesktop.Tabs) != 2 {
				t.Fatalf("window.move result = %#v", grouped)
			}

			var thirdOpen compozycontract.WindowManagerResult
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/commands",
				openRequest(grouped.Snapshot.Revision, "window-c"),
				&thirdOpen,
			); err != nil {
				t.Fatalf("HTTP third window.open error = %v", err)
			}

			var cliWindows []struct {
				ID       windowmanager.WindowID `json:"id"`
				TabID    windowmanager.TabID    `json:"tab_id"`
				TabIndex int                    `json:"tab_index"`
				Members  int                    `json:"members"`
				Active   bool                   `json:"active"`
			}
			if err := runtimeHarness.CLI.RunJSON(ctx, &cliWindows,
				"window", "list", "--workspace", runtimeHarness.WorkspaceID, "-o", "json",
			); err != nil {
				t.Fatalf("CLI window list error = %v", err)
			}
			if len(cliWindows) != len(thirdOpen.Snapshot.Windows) {
				t.Fatalf("CLI window list = %#v, want every snapshot window", cliWindows)
			}
			for _, item := range cliWindows {
				if item.TabID != thirdOpen.Snapshot.Windows[string(item.ID)].TabID || item.Members != 1 {
					t.Fatalf("CLI tab membership = %#v", item)
				}
			}

			assertCLIHTTPParity := func(label string, cliSnapshot compozycontract.WindowManagerSnapshot) {
				t.Helper()
				var current compozycontract.WindowManagerSnapshot
				if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, basePath, nil, &current); err != nil {
					t.Fatalf("HTTP snapshot after %s error = %v", label, err)
				}
				cliJSON, err := json.Marshal(cliSnapshot)
				if err != nil {
					t.Fatalf("json.Marshal(CLI snapshot after %s) error = %v", label, err)
				}
				httpJSON, err := json.Marshal(current)
				if err != nil {
					t.Fatalf("json.Marshal(HTTP snapshot after %s) error = %v", label, err)
				}
				if !bytes.Equal(cliJSON, httpJSON) {
					t.Fatalf("CLI/HTTP snapshot parity after %s mismatch: CLI=%s HTTP=%s", label, cliJSON, httpJSON)
				}
			}

			var cliGrouped compozycontract.WindowManagerResult
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&cliGrouped,
				"window",
				"move",
				"--id",
				"window-c",
				"--desktop",
				"desktop-default",
				"--target",
				"window-a",
				"--placement",
				"tab",
				"--workspace",
				runtimeHarness.WorkspaceID,
				"--revision",
				fmt.Sprint(thirdOpen.Snapshot.Revision),
				"-o",
				"json",
			); err != nil {
				t.Fatalf("CLI window move error = %v", err)
			}
			assertCLIHTTPParity("move", cliGrouped.Snapshot)

			cliDesktop := requireWindowManagerDesktop(t, cliGrouped.Snapshot, "desktop-default")
			indices := make(map[windowmanager.TabID]int, len(cliDesktop.Tabs))
			for i, tab := range cliDesktop.Tabs {
				indices[tab.ID] = i
			}
			if indices[cliGrouped.Snapshot.Windows["window-c"].TabID] != indices[cliGrouped.Snapshot.Windows["window-a"].TabID]+1 {
				t.Fatalf("CLI grouped tabs = %#v, want c immediately after a", cliDesktop.Tabs)
			}
			activateID := windowmanager.WindowID("window-a")
			var cliActivated compozycontract.WindowManagerResult
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&cliActivated,
				"window", "activate", string(activateID),
				"--workspace", runtimeHarness.WorkspaceID,
				"--revision", fmt.Sprint(cliGrouped.Snapshot.Revision),
				"-o", "json",
			); err != nil {
				t.Fatalf("CLI window activate error = %v", err)
			}
			assertCLIHTTPParity("activate", cliActivated.Snapshot)

			var cliPinned compozycontract.WindowManagerResult
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&cliPinned,
				"window", "pin", string(activateID),
				"--workspace", runtimeHarness.WorkspaceID,
				"--revision", fmt.Sprint(cliActivated.Snapshot.Revision),
				"-o", "json",
			); err != nil {
				t.Fatalf("CLI window pin error = %v", err)
			}
			assertCLIHTTPParity("pin", cliPinned.Snapshot)

			closeID := windowmanager.WindowID("window-c")
			if closeID == activateID {
				closeID = "window-b"
			}
			var cliClosed compozycontract.WindowManagerResult
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&cliClosed,
				"window", "close", "--id", string(closeID),
				"--workspace", runtimeHarness.WorkspaceID,
				"--revision", fmt.Sprint(cliPinned.Snapshot.Revision),
				"-o", "json",
			); err != nil {
				t.Fatalf("CLI window close error = %v", err)
			}
			var cliReopened compozycontract.WindowManagerResult
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&cliReopened,
				"window", "reopen",
				"--workspace", runtimeHarness.WorkspaceID,
				"--revision", fmt.Sprint(cliClosed.Snapshot.Revision),
				"-o", "json",
			); err != nil {
				t.Fatalf("CLI window reopen error = %v", err)
			}
			assertCLIHTTPParity("reopen", cliReopened.Snapshot)

			_, staleStderr, staleErr := runtimeHarness.CLI.Run(
				ctx,
				"window", "activate", string(activateID),
				"--workspace", runtimeHarness.WorkspaceID,
				"--revision", fmt.Sprint(cliGrouped.Snapshot.Revision),
				"-o", "json",
			)
			if staleErr == nil ||
				!strings.Contains(staleStderr, string(compozycontract.WindowManagerErrorRevisionConflict)) {
				t.Fatalf("stale CLI activation error = %v, stderr=%q", staleErr, staleStderr)
			}

			_, malformedStderr, malformedErr := runtimeHarness.CLI.Run(
				ctx,
				"window",
				"move",
				"--id",
				"window-b",
				"--target",
				"window-a",
				"--tab",
				"tab-a",
				"--desktop",
				"desktop-default",
				"--workspace",
				runtimeHarness.WorkspaceID,
				"--revision",
				fmt.Sprint(cliReopened.Snapshot.Revision),
				"-o",
				"json",
			)
			if malformedErr == nil || !strings.Contains(malformedStderr, "--tab and --target are mutually exclusive") {
				t.Fatalf("malformed CLI move error = %v, stderr=%q", malformedErr, malformedStderr)
			}

			var exported compozycontract.WindowManagerLayoutDocument
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&exported,
				"layout", "export", "--workspace", runtimeHarness.WorkspaceID, "-o", "json",
			); err != nil {
				t.Fatalf("CLI layout export error = %v", err)
			}
			exportedJSON, err := json.Marshal(exported)
			if err != nil {
				t.Fatalf("json.Marshal(exported layout) error = %v", err)
			}
			layoutPath := filepath.Join(t.TempDir(), "window-layout.json")
			if err := os.WriteFile(layoutPath, exportedJSON, 0o600); err != nil {
				t.Fatalf("os.WriteFile(%q) error = %v", layoutPath, err)
			}

			var cliClosedAgain compozycontract.WindowManagerResult
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&cliClosedAgain,
				"window", "close", "--id", string(closeID),
				"--workspace", runtimeHarness.WorkspaceID,
				"--revision", fmt.Sprint(cliReopened.Snapshot.Revision),
				"-o", "json",
			); err != nil {
				t.Fatalf("CLI second window close error = %v", err)
			}
			var cliApplied compozycontract.WindowManagerResult
			if err := runtimeHarness.CLI.RunJSON(
				ctx,
				&cliApplied,
				"layout", "apply", "--file", layoutPath,
				"--workspace", runtimeHarness.WorkspaceID,
				"--revision", fmt.Sprint(cliClosedAgain.Snapshot.Revision),
				"-o", "json",
			); err != nil {
				t.Fatalf("CLI layout apply error = %v", err)
			}
			assertCLIHTTPParity("layout apply", cliApplied.Snapshot)
			var appliedLayout compozycontract.WindowManagerLayoutDocument
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodGet,
				basePath+"/layout",
				nil,
				&appliedLayout,
			); err != nil {
				t.Fatalf("HTTP layout export after CLI apply error = %v", err)
			}
			if !reflect.DeepEqual(exported, appliedLayout) {
				t.Fatalf("layout round-trip mismatch: exported=%#v applied=%#v", exported, appliedLayout)
			}
			assertWindowManagerLayoutProfileRoundTrip(
				t,
				ctx,
				runtimeHarness,
				basePath,
				exported,
			)
			assertWindowManagerSessionReopenAcrossClients(
				t,
				ctx,
				runtimeHarness,
				basePath,
				cliApplied.Snapshot.Revision,
			)

			registration := compozycontract.WindowManagerClientRegistration{
				WorkspaceID: windowmanager.WorkspaceID(runtimeHarness.WorkspaceID),
				ClientID:    "transport-parity-client",
			}
			var httpClient compozycontract.WindowManagerClientView
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/clients",
				registration,
				&httpClient,
			); err != nil {
				t.Fatalf("HTTP window manager client registration error = %v", err)
			}
			var udsClient compozycontract.WindowManagerClientView
			if err := runtimeHarness.UDSJSON(
				ctx,
				http.MethodPost,
				basePath+"/clients",
				registration,
				&udsClient,
			); err != nil {
				t.Fatalf("UDS window manager client registration error = %v", err)
			}
			if httpClient.AttachmentToken == "" || udsClient.AttachmentToken == "" {
				t.Fatalf(
					"window manager registration tokens must be present: HTTP=%q UDS=%q",
					httpClient.AttachmentToken,
					udsClient.AttachmentToken,
				)
			}
			if httpClient.AttachmentToken == udsClient.AttachmentToken {
				t.Fatal("window manager client re-registration did not rotate the attachment token")
			}
			httpStableClient := httpClient
			udsStableClient := udsClient
			httpStableClient.AttachmentToken = ""
			udsStableClient.AttachmentToken = ""
			if !reflect.DeepEqual(httpStableClient, udsStableClient) {
				t.Fatalf("window manager client parity mismatch: HTTP=%#v UDS=%#v", httpStableClient, udsStableClient)
			}

			var httpLayout compozycontract.WindowManagerLayoutDocument
			if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, basePath+"/layout", nil, &httpLayout); err != nil {
				t.Fatalf("HTTP window manager layout export error = %v", err)
			}
			var udsLayout compozycontract.WindowManagerLayoutDocument
			if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, basePath+"/layout", nil, &udsLayout); err != nil {
				t.Fatalf("UDS window manager layout export error = %v", err)
			}
			if !reflect.DeepEqual(httpLayout, udsLayout) {
				t.Fatalf("window manager layout parity mismatch: HTTP=%#v UDS=%#v", httpLayout, udsLayout)
			}

			validationRequest := compozycontract.WindowManagerLayoutValidationRequest{
				WorkspaceID: windowmanager.WorkspaceID(runtimeHarness.WorkspaceID),
				Document:    httpLayout,
			}
			var httpValidation compozycontract.WindowManagerLayoutValidationResponse
			if err := runtimeHarness.HTTPJSON(
				ctx,
				http.MethodPost,
				basePath+"/layout/validate",
				validationRequest,
				&httpValidation,
			); err != nil {
				t.Fatalf("HTTP window manager layout validation error = %v", err)
			}
			var udsValidation compozycontract.WindowManagerLayoutValidationResponse
			if err := runtimeHarness.UDSJSON(
				ctx,
				http.MethodPost,
				basePath+"/layout/validate",
				validationRequest,
				&udsValidation,
			); err != nil {
				t.Fatalf("UDS window manager layout validation error = %v", err)
			}
			if !reflect.DeepEqual(httpValidation, udsValidation) || !httpValidation.Valid {
				t.Fatalf("window manager validation parity mismatch: HTTP=%#v UDS=%#v", httpValidation, udsValidation)
			}

			invalidRequest := windowManagerTransportCreateDesktopRequest(
				runtimeHarness.WorkspaceID,
				udsMutation.Snapshot.Revision,
				"desktop-invalid",
			)
			invalidRequest.CommandID = "desktop.unknown"
			invalidBody, err := json.Marshal(invalidRequest)
			if err != nil {
				t.Fatalf("json.Marshal(invalid window manager request) error = %v", err)
			}
			httpErrorResponse := mustUnixRequest(
				t,
				clients.HTTPClient,
				http.MethodPost,
				runtimeHarness.HTTPURL(basePath+"/commands"),
				invalidBody,
				nil,
			)
			udsErrorResponse := mustUnixRequest(
				t,
				clients.UDSClient,
				http.MethodPost,
				runtimeHarness.UDSURL(basePath+"/commands"),
				invalidBody,
				nil,
			)
			httpErrorBody := readAndCloseHTTPBody(t, httpErrorResponse)
			udsErrorBody := readAndCloseHTTPBody(t, udsErrorResponse)
			if httpErrorResponse.StatusCode != http.StatusUnprocessableEntity ||
				udsErrorResponse.StatusCode != http.StatusUnprocessableEntity ||
				!jsonEqual(httpErrorBody, udsErrorBody) {
				t.Fatalf(
					"window manager error parity mismatch: HTTP=(%d %s) UDS=(%d %s)",
					httpErrorResponse.StatusCode,
					httpErrorBody,
					udsErrorResponse.StatusCode,
					udsErrorBody,
				)
			}
		},
	)
}

func assertWindowManagerLayoutProfileRoundTrip(
	t *testing.T,
	ctx context.Context,
	runtimeHarness *e2etest.RuntimeHarness,
	basePath string,
	exported compozycontract.WindowManagerLayoutDocument,
) {
	t.Helper()

	const profileID = "transport-tabs-profile"
	profileDocument := exported
	profileDocument.WorkspaceID = ""
	profileSpec := windowManagerTransportPayload(t, windowmanager.LayoutResource{
		Version:        windowmanager.LayoutResourceVersion,
		ID:             profileID,
		DisplayName:    "Transport tabs profile",
		AspectVariant:  windowmanager.LayoutAspectAny,
		OverflowPolicy: windowmanager.LayoutOverflowStack,
		Document:       profileDocument.Domain(),
	})
	var stored compozycontract.ResourceResponse
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodPut,
		basePath+"/layout-profiles/"+profileID,
		compozycontract.PutResourceRequest{
			Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			Spec:  profileSpec,
		},
		&stored,
	); err != nil {
		t.Fatalf("HTTP layout profile put error = %v", err)
	}
	if stored.Record.ID != profileID || stored.Record.Scope.Kind != resources.ResourceScopeKindUser {
		t.Fatalf("stored layout profile = %#v, want user-scoped profile %q", stored.Record, profileID)
	}

	originalWorkspaceID := runtimeHarness.WorkspaceID
	defer func() { runtimeHarness.WorkspaceID = originalWorkspaceID }()
	freshWorkspace, err := runtimeHarness.ResolveWorkspace(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("ResolveWorkspace(fresh layout target) error = %v", err)
	}
	freshBasePath := "/api/workspaces/" + url.PathEscape(freshWorkspace.ID) + "/window-manager"
	var freshSnapshot compozycontract.WindowManagerSnapshot
	if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, freshBasePath, nil, &freshSnapshot); err != nil {
		t.Fatalf("HTTP fresh workspace snapshot error = %v", err)
	}
	applyRequest := windowManagerTransportCommandRequest(
		freshWorkspace.ID,
		freshSnapshot.Revision,
		compozycontract.WindowManagerCommandLayoutArrange,
		windowManagerTransportPayload(t, compozycontract.WindowManagerArrangeLayoutPayload{
			ResourceID: profileID,
		}),
	)
	var applied compozycontract.WindowManagerResult
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodPost,
		freshBasePath+"/commands",
		applyRequest,
		&applied,
	); err != nil {
		t.Fatalf("HTTP layout profile apply error = %v", err)
	}
	var reconstructed compozycontract.WindowManagerLayoutDocument
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodGet,
		freshBasePath+"/layout",
		nil,
		&reconstructed,
	); err != nil {
		t.Fatalf("HTTP reconstructed profile export error = %v", err)
	}
	wantReconstructed := exported
	wantReconstructed.WorkspaceID = windowmanager.WorkspaceID(freshWorkspace.ID)
	if !applied.Applied || !reflect.DeepEqual(reconstructed, wantReconstructed) {
		t.Fatalf(
			"profile reconstruction mismatch: applied=%t got=%#v want=%#v",
			applied.Applied,
			reconstructed,
			wantReconstructed,
		)
	}

	v2Document := reconstructed
	v2Document.Version = 2
	v2Revision := applied.Snapshot.Revision
	v2Body := windowManagerTransportPayload(t, compozycontract.WindowManagerLayoutReplaceRequest{
		WorkspaceID:      windowmanager.WorkspaceID(freshWorkspace.ID),
		ExpectedRevision: &v2Revision,
		Actor:            compozycontract.WindowManagerActor{Kind: "test", ID: "transport-parity"},
		Origin:           "transport-parity",
		Document:         v2Document,
	})
	response := mustUnixRequest(
		t,
		runtimeHarness.HTTPClient,
		http.MethodPut,
		runtimeHarness.HTTPURL(freshBasePath+"/layout"),
		v2Body,
		nil,
	)
	body := readAndCloseHTTPBody(t, response)
	var payload compozycontract.WindowManagerErrorPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("json.Unmarshal(v2 layout error) error = %v; body=%s", err, body)
	}
	if response.StatusCode != http.StatusUnprocessableEntity ||
		payload.Code != compozycontract.WindowManagerErrorInvalidTopology ||
		len(payload.Diagnostics) == 0 ||
		payload.Diagnostics[0].Code != "topology.unsupported_version" {
		t.Fatalf("v2 layout apply = status %d payload %#v", response.StatusCode, payload)
	}
}

func assertWindowManagerSessionReopenAcrossClients(
	t *testing.T,
	ctx context.Context,
	runtimeHarness *e2etest.RuntimeHarness,
	basePath string,
	revision compozycontract.WindowManagerRevision,
) {
	t.Helper()

	sessionPayload, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName:     transportUDSAutomationAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	})
	if err != nil {
		t.Fatalf("CreateSession(window tab identity) error = %v", err)
	}
	sessionPayload = waitForTransportSessionActive(t, ctx, runtimeHarness, sessionPayload)

	clientA := windowmanager.ClientID("session-tab-client-a")
	clientB := windowmanager.ClientID("session-tab-client-b")
	for _, clientID := range []windowmanager.ClientID{clientA, clientB} {
		var registered compozycontract.WindowManagerClientView
		if err := runtimeHarness.HTTPJSON(
			ctx,
			http.MethodPost,
			basePath+"/clients",
			compozycontract.WindowManagerClientRegistration{
				WorkspaceID: windowmanager.WorkspaceID(runtimeHarness.WorkspaceID),
				ClientID:    clientID,
			},
			&registered,
		); err != nil {
			t.Fatalf("HTTP register window client %q error = %v", clientID, err)
		}
	}

	instanceKey := sessionPayload.ID
	openRequest := windowManagerTransportCommandRequest(
		runtimeHarness.WorkspaceID,
		revision,
		compozycontract.WindowManagerCommandWindowOpen,
		windowManagerTransportPayload(t, compozycontract.WindowManagerOpenWindowPayload{
			Window: compozycontract.WindowManagerWindowSpecPayload{
				ID:          "window-session",
				App:         "session",
				InstanceKey: &instanceKey,
				Route: windowmanager.RouteIntent{
					Pathname: "/sessions/" + sessionPayload.ID,
					Search:   windowmanager.RouteSearch{},
				},
				DesktopID: "desktop-default",
			},
		}),
	)
	openRequest.ClientID = &clientA
	var opened compozycontract.WindowManagerResult
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodPost,
		basePath+"/commands",
		openRequest,
		&opened,
	); err != nil {
		t.Fatalf("HTTP session window open error = %v", err)
	}
	navigateRequest := windowManagerTransportCommandRequest(
		runtimeHarness.WorkspaceID,
		opened.Snapshot.Revision,
		compozycontract.WindowManagerCommandWindowNavigate,
		windowManagerTransportPayload(t, compozycontract.WindowManagerNavigateWindowPayload{
			WindowID: "window-session",
			Route: windowmanager.RouteIntent{
				Pathname: "/sessions/" + sessionPayload.ID + "/transcript",
				Search:   windowmanager.RouteSearch{"view": json.RawMessage(`"full"`)},
			},
			Mode: windowmanager.NavigatePush,
		}),
	)
	navigateRequest.ClientID = &clientA
	var navigated compozycontract.WindowManagerResult
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodPost,
		basePath+"/commands",
		navigateRequest,
		&navigated,
	); err != nil {
		t.Fatalf("HTTP session window navigate error = %v", err)
	}
	wantWindow := navigated.Snapshot.Windows["window-session"]

	sessionPath := "/api/sessions/" + url.PathEscape(sessionPayload.ID)
	var beforeClose compozycontract.SessionResponse
	if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, sessionPath, nil, &beforeClose); err != nil {
		t.Fatalf("HTTP session state before close error = %v", err)
	}
	closeRequest := windowManagerTransportCommandRequest(
		runtimeHarness.WorkspaceID,
		navigated.Snapshot.Revision,
		compozycontract.WindowManagerCommandWindowClose,
		windowManagerTransportPayload(t, compozycontract.WindowManagerCloseWindowPayload{
			WindowID: "window-session",
			Scope:    windowmanager.CloseScopeTab,
		}),
	)
	closeRequest.ClientID = &clientA
	var closed compozycontract.WindowManagerResult
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodPost,
		basePath+"/commands",
		closeRequest,
		&closed,
	); err != nil {
		t.Fatalf("HTTP session window close error = %v", err)
	}
	var afterClose compozycontract.SessionResponse
	if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, sessionPath, nil, &afterClose); err != nil {
		t.Fatalf("HTTP session state after close error = %v", err)
	}
	if beforeClose.Session.ID != afterClose.Session.ID ||
		beforeClose.Session.State != afterClose.Session.State ||
		beforeClose.Session.WorkspaceID != afterClose.Session.WorkspaceID ||
		beforeClose.Session.AgentName != afterClose.Session.AgentName {
		t.Fatalf("stable session identity changed when its tab closed: before=%#v after=%#v", beforeClose, afterClose)
	}

	reopenRequest := windowManagerTransportCommandRequest(
		runtimeHarness.WorkspaceID,
		closed.Snapshot.Revision,
		compozycontract.WindowManagerCommandWindowReopen,
		windowManagerTransportPayload(t, compozycontract.WindowManagerReopenWindowPayload{}),
	)
	reopenRequest.ClientID = &clientB
	var reopened compozycontract.WindowManagerResult
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodPost,
		basePath+"/commands",
		reopenRequest,
		&reopened,
	); err != nil {
		t.Fatalf("HTTP session window reopen from second client error = %v", err)
	}
	if !reopened.Applied || !reflect.DeepEqual(reopened.Snapshot.Windows["window-session"], wantWindow) {
		t.Fatalf(
			"reopened session window = %#v, want preserved route and nav stack %#v",
			reopened.Snapshot.Windows["window-session"],
			wantWindow,
		)
	}
}

func windowManagerTransportPayload(t *testing.T, payload any) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal(window manager transport payload) error = %v", err)
	}
	return raw
}

func requireWindowManagerDesktop(
	t testing.TB,
	snapshot compozycontract.WindowManagerSnapshot,
	desktopID windowmanager.DesktopID,
) compozycontract.WindowManagerDesktop {
	t.Helper()
	for _, desktop := range snapshot.Desktops {
		if desktop.ID == desktopID {
			return desktop
		}
	}
	t.Fatalf("desktop %q missing from snapshot %#v", desktopID, snapshot.Desktops)
	return compozycontract.WindowManagerDesktop{}
}

func windowManagerTransportCreateDesktopRequest(
	workspaceID string,
	revision compozycontract.WindowManagerRevision,
	desktopID string,
) compozycontract.WindowManagerCommandRequest {
	return windowManagerTransportCommandRequest(
		workspaceID,
		revision,
		compozycontract.WindowManagerCommandDesktopCreate,
		json.RawMessage(fmt.Sprintf(
			`{"desktop_id":%q,"name":%q}`,
			desktopID,
			desktopID,
		)),
	)
}

func windowManagerTransportCommandRequest(
	workspaceID string,
	revision compozycontract.WindowManagerRevision,
	commandID compozycontract.WindowManagerCommandID,
	payload json.RawMessage,
) compozycontract.WindowManagerCommandRequest {
	return compozycontract.WindowManagerCommandRequest{
		WorkspaceID:      windowmanager.WorkspaceID(workspaceID),
		CommandID:        commandID,
		ExpectedRevision: &revision,
		Actor:            compozycontract.WindowManagerActor{Kind: "test", ID: "transport-parity"},
		Origin:           "transport-parity",
		Payload:          payload,
	}
}

func jsonEqual(left []byte, right []byte) bool {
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

func TestUDSTransportAutomaticSessionTitlePersistsAndMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "auto_title_fixture.json"),
			FixtureAgent: "auto-title-agent",
			AgentName:    transportUDSAutoTitleAgent,
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	sessionPayload, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName:     transportUDSAutoTitleAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if sessionPayload.Name != "" {
		t.Fatalf("created session name = %q, want unnamed", sessionPayload.Name)
	}
	sessionPayload = waitForTransportSessionActive(t, ctx, runtimeHarness, sessionPayload)

	if _, err := runtimeHarness.PromptSessionHTTP(
		ctx,
		sessionPayload.ID,
		"Implement checkout retry fencing",
	); err != nil {
		t.Fatalf("PromptSessionHTTP() error = %v", err)
	}

	const generatedTitle = "Checkout Retry Fencing"
	httpCatalog, udsCatalog := waitForTransportSessionTitle(
		t,
		ctx,
		runtimeHarness,
		sessionPayload.ID,
		generatedTitle,
	)
	assertTransportCatalogTitle(t, "HTTP", httpCatalog, sessionPayload.ID, generatedTitle)
	assertTransportCatalogTitle(t, "UDS", udsCatalog, sessionPayload.ID, generatedTitle)

	metaPath := store.SessionMetaFile(filepath.Join(runtimeHarness.HomePaths.SessionsDir, sessionPayload.ID))
	meta, err := store.ReadSessionMeta(metaPath)
	if err != nil {
		t.Fatalf("ReadSessionMeta(%q) error = %v", metaPath, err)
	}
	if meta.Name != generatedTitle {
		t.Fatalf("session meta name = %q, want %q", meta.Name, generatedTitle)
	}
}

func TestUDSTransportApprovalFlowMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "permission_env_fixture.json"),
			FixtureAgent: "approver",
			AgentName:    transportUDSApprovalAgent,
		}},
	})

	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	session, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName:     transportUDSApprovalAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	session = waitForTransportSessionActive(t, ctx, runtimeHarness, session)

	var approvedRequestID string
	events, err := runtimeHarness.PromptSessionHTTPWithEvents(
		ctx,
		session.ID,
		"request permission",
		func(record e2etest.SSEEvent) error {
			payload, ok := e2etest.PermissionPayloadFromSSE(record)
			if !ok || payload.Decision != "" || approvedRequestID != "" {
				return nil
			}
			approvedRequestID = payload.RequestID

			resp := mustUnixRequest(
				t,
				clients.UDSClient,
				http.MethodPost,
				clients.UDSBaseURL+transportHarnessSessionPath(t, runtimeHarness, session.ID, "/approve"),
				[]byte(fmt.Sprintf(`{"request_id":"%s","decision":"allow-always"}`, payload.RequestID)),
				nil,
			)
			body, readErr := io.ReadAll(resp.Body)
			closeErr := resp.Body.Close()
			if readErr != nil && closeErr != nil {
				return errors.Join(
					fmt.Errorf("read UDS approval response: %w", readErr),
					fmt.Errorf("close UDS approval response body: %w", closeErr),
				)
			}
			if readErr != nil {
				return fmt.Errorf("read UDS approval response: %w", readErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close UDS approval response body: %w", closeErr)
			}
			if err := e2etest.ValidateUDSApprovalResponse(resp.StatusCode, body); err != nil {
				return err
			}
			return nil
		},
	)
	if err != nil {
		t.Fatalf("PromptSessionHTTPWithEvents() error = %v", err)
	}
	if approvedRequestID == "" {
		t.Fatal("approvedRequestID = empty, want pending permission request")
	}

	payloads := e2etest.PermissionPayloads(events)
	if got, want := len(payloads), 2; got != want {
		t.Fatalf("len(permission payloads) = %d, want %d; payloads=%#v", got, want, payloads)
	}
	if got, want := payloads[0].RequestID, approvedRequestID; got != want {
		t.Fatalf("payloads[0].RequestID = %q, want %q", got, want)
	}
	if got := payloads[len(payloads)-1].Decision; got != "allow-always" {
		t.Fatalf("final permission decision = %q, want %q", got, "allow-always")
	}
	if !e2etest.RecordsContainTextDelta(events, "allow-always") {
		t.Fatalf("prompt events = %#v, want allow-always text delta", events)
	}
}

func TestUDSTransportSessionRuntimeCreateReadMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			cfg.Session.Supervision.ActivityHeartbeatInterval = 100 * time.Millisecond
		}},
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
			FixtureAgent: "automation-runner",
			AgentName:    transportUDSAutomationAgent,
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	var created compozycontract.SessionResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodPost, "/api/sessions", compozycontract.CreateSessionRequest{
		AgentName:     transportUDSAutomationAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	}, &created); err != nil {
		t.Fatalf("UDS create session error = %v", err)
	}
	if created.Session.ID == "" {
		t.Fatal("UDS create session id = empty, want non-empty")
	}
	if created.Session.Runtime.Status != "unbound" || created.Session.Runtime.Effective != nil {
		t.Fatalf("UDS create runtime = %#v, want unbound without effective selection", created.Session.Runtime)
	}
	if created.Session.State != session.StateActive {
		t.Fatalf("UDS accepted create state = %q, want %q", created.Session.State, session.StateActive)
	}
	created.Session = waitForTransportSessionActive(t, ctx, runtimeHarness, created.Session)

	var udsDetail compozycontract.SessionResponse
	if err := runtimeHarness.UDSJSON(
		ctx,
		http.MethodGet,
		transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, ""),
		nil,
		&udsDetail,
	); err != nil {
		t.Fatalf("UDS get session error = %v", err)
	}
	if udsDetail.Session.Runtime.Status != created.Session.Runtime.Status ||
		udsDetail.Session.Runtime.Effective != nil {
		t.Fatalf(
			"UDS detail runtime = %#v, want unbound without effective selection",
			udsDetail.Session.Runtime,
		)
	}

	var httpDetail compozycontract.SessionResponse
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodGet,
		transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, ""),
		nil,
		&httpDetail,
	); err != nil {
		t.Fatalf("HTTP get session error = %v", err)
	}
	if httpDetail.Session.Runtime.Status != created.Session.Runtime.Status ||
		httpDetail.Session.Runtime.Effective != nil {
		t.Fatalf(
			"HTTP detail runtime = %#v, want unbound without effective selection",
			httpDetail.Session.Runtime,
		)
	}

	// Invariant IT-039: both transports expose the wired supervision registry (one inspected source per
	// work-signal kind), future steer delivery and durable queue capacity on the session resource.
	// Owner: public transport parity; canonical real-daemon suite.
	wantSources := len(session.WorkSignalKindValues())
	for httpDetail.Session.Supervision == nil || len(httpDetail.Session.Supervision.Sources) != wantSources {
		select {
		case <-ctx.Done():
			t.Fatal("supervision was not rebuilt", ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet,
			transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, ""), nil, &httpDetail); err != nil {
			t.Fatal(err)
		}
	}
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet,
		transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, ""), nil, &udsDetail); err != nil {
		t.Fatal(err)
	}
	for _, detail := range []compozycontract.SessionPayload{httpDetail.Session, udsDetail.Session} {
		if detail.BusyInput == nil || detail.BusyInput.SteerDelivery == "" ||
			detail.Queue == nil || detail.Queue.Entries != 0 || detail.Queue.Cap != 10 {
			t.Fatalf("incomplete admission projection: busy=%+v queue=%+v", detail.BusyInput, detail.Queue)
		}
		if detail.Supervision == nil || detail.Supervision.WorkSignals == nil ||
			len(detail.Supervision.Sources) != wantSources {
			t.Fatalf("incomplete supervision projection: %+v", detail.Supervision)
		}
		for _, source := range detail.Supervision.Sources {
			if source.State == "unknown" {
				t.Fatalf("unwired source: %+v", source)
			}
		}
	}

	assertTransportSessionProvenanceParity(t, ctx, runtimeHarness, created.Session)
}

func assertTransportSessionProvenanceParity(
	t *testing.T,
	ctx context.Context,
	runtimeHarness *e2etest.RuntimeHarness,
	parent compozycontract.SessionPayload,
) {
	t.Helper()

	var explicitChild compozycontract.SessionResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodPost, "/api/sessions", compozycontract.CreateSessionRequest{
		AgentName:       parent.AgentName,
		Name:            "ΟΣ İ",
		WorkspacePath:   runtimeHarness.WorkspaceRoot,
		ParentSessionID: parent.ID,
	}, &explicitChild); err != nil {
		t.Fatalf("UDS create explicit provenance child error = %v", err)
	}
	if explicitChild.Session.Type != session.SessionTypeUser {
		t.Fatalf("explicit child type = %q, want %q", explicitChild.Session.Type, session.SessionTypeUser)
	}
	if explicitChild.Session.Lineage == nil ||
		explicitChild.Session.Lineage.ParentSessionID != parent.ID ||
		explicitChild.Session.Lineage.RootSessionID != parent.ID ||
		explicitChild.Session.Lineage.SpawnDepth != 1 {
		t.Fatalf(
			"explicit child lineage = %#v, want parent/root %q depth 1",
			explicitChild.Session.Lineage,
			parent.ID,
		)
	}
	if explicitChild.Session.Lineage.TTLExpiresAt != nil || explicitChild.Session.Lineage.AutoStopOnParent {
		t.Fatalf("explicit child lineage = %#v, want no governance coupling", explicitChild.Session.Lineage)
	}

	createAsParent := func(workspacePath string) compozycontract.SessionResponse {
		t.Helper()
		body, err := json.Marshal(compozycontract.CreateSessionRequest{
			AgentName:     parent.AgentName,
			WorkspacePath: workspacePath,
		})
		if err != nil {
			t.Fatalf("marshal inferred create request error = %v", err)
		}
		response := mustUnixRequest(
			t,
			runtimeHarness.UDSClient,
			http.MethodPost,
			runtimeHarness.UDSURL("/api/sessions"),
			body,
			map[string]string{
				agentidentity.HeaderSessionID: parent.ID,
				agentidentity.HeaderAgent:     parent.AgentName,
			},
		)
		payload, readErr := io.ReadAll(response.Body)
		closeErr := response.Body.Close()
		if readErr != nil {
			t.Fatalf("read inferred create response error = %v", readErr)
		}
		if closeErr != nil {
			t.Errorf("close inferred create response error = %v", closeErr)
		}
		if response.StatusCode != http.StatusCreated {
			t.Fatalf(
				"inferred create status = %d, want %d; body=%s",
				response.StatusCode,
				http.StatusCreated,
				strings.TrimSpace(string(payload)),
			)
		}
		var created compozycontract.SessionResponse
		if err := json.Unmarshal(payload, &created); err != nil {
			t.Fatalf("decode inferred create response error = %v", err)
		}
		return created
	}
	inferredChild := createAsParent(runtimeHarness.WorkspaceRoot)
	if inferredChild.Session.Lineage == nil ||
		inferredChild.Session.Lineage.ParentSessionID != parent.ID {
		t.Fatalf(
			"identity-inferred child lineage = %#v, want caller parent %q",
			inferredChild.Session.Lineage,
			parent.ID,
		)
	}
	// Invariant: an inferred parent never refuses a creation in another workspace, and never crosses it.
	elsewhere := createAsParent(t.TempDir())
	if elsewhere.Session.WorkspaceID == parent.WorkspaceID ||
		(elsewhere.Session.Lineage != nil && elsewhere.Session.Lineage.ParentSessionID != "") {
		t.Fatalf(
			"session in another workspace = %q with lineage %#v, want no parent",
			elsewhere.Session.WorkspaceID,
			elsewhere.Session.Lineage,
		)
	}

	childIDs := []string{explicitChild.Session.ID, inferredChild.Session.ID}
	slices.Sort(childIDs)
	parentQuery := "/api/sessions?all_workspaces=true&parent=" + url.QueryEscape(parent.ID)
	rootQuery := "/api/sessions?all_workspaces=true&root=" + url.QueryEscape(parent.ID)

	var udsChildren compozycontract.SessionCatalogResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, parentQuery, nil, &udsChildren); err != nil {
		t.Fatalf("UDS list parent filter error = %v", err)
	}
	var httpChildren compozycontract.SessionCatalogResponse
	if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, parentQuery, nil, &httpChildren); err != nil {
		t.Fatalf("HTTP list parent filter error = %v", err)
	}
	udsChildIDs := transportSessionCatalogIDs(udsChildren)
	httpChildIDs := transportSessionCatalogIDs(httpChildren)
	if !slices.Equal(udsChildIDs, childIDs) || !slices.Equal(httpChildIDs, childIDs) {
		t.Fatalf(
			"parent filter ids uds=%#v http=%#v, want %#v on both transports",
			udsChildIDs,
			httpChildIDs,
			childIDs,
		)
	}
	if udsChildren.Page.Total == nil || *udsChildren.Page.Total != 2 || httpChildren.Page.Total == nil ||
		*httpChildren.Page.Total != 2 {
		t.Fatalf(
			"parent filter totals uds=%v http=%v, want 2 on both transports",
			udsChildren.Page.Total,
			httpChildren.Page.Total,
		)
	}

	var udsTree compozycontract.SessionCatalogResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, rootQuery, nil, &udsTree); err != nil {
		t.Fatalf("UDS list root filter error = %v", err)
	}
	var httpTree compozycontract.SessionCatalogResponse
	if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, rootQuery, nil, &httpTree); err != nil {
		t.Fatalf("HTTP list root filter error = %v", err)
	}
	wantTree := append([]string{parent.ID}, childIDs...)
	slices.Sort(wantTree)
	udsTreeIDs := transportSessionCatalogIDs(udsTree)
	httpTreeIDs := transportSessionCatalogIDs(httpTree)
	if !slices.Equal(udsTreeIDs, wantTree) || !slices.Equal(httpTreeIDs, wantTree) {
		t.Fatalf(
			"root filter ids uds=%#v http=%#v, want whole tree %#v on both transports",
			udsTreeIDs,
			httpTreeIDs,
			wantTree,
		)
	}
	if udsTree.Page.Total == nil || *udsTree.Page.Total != 3 || httpTree.Page.Total == nil ||
		*httpTree.Page.Total != 3 {
		t.Fatalf(
			"root filter totals uds=%v http=%v, want 3 on both transports",
			udsTree.Page.Total,
			httpTree.Page.Total,
		)
	}
	latest := httpTree.Sessions[0]
	for _, item := range httpTree.Sessions[1:] {
		if item.CreatedAt.After(latest.CreatedAt) || item.CreatedAt.Equal(latest.CreatedAt) && item.ID > latest.ID {
			latest = item
		}
	}
	// Invariant: metadata counts include each live tree member exactly once on both transports.
	facetQuery := "/api/sessions/facets?all_workspaces=true&root=" + url.QueryEscape(parent.ID)
	for _, read := range []struct {
		name    string
		request func(context.Context, string, string, any, any) error
	}{
		{name: "UDS", request: runtimeHarness.UDSJSON},
		{name: "HTTP", request: runtimeHarness.HTTPJSON},
	} {
		for _, path := range []string{
			"/api/sessions/rows?all_workspaces=true",
			"/api/workspaces/" + url.PathEscape(parent.WorkspaceID) + "/sessions/rows?include_capabilities=false",
		} {
			var rows compozycontract.SessionRowsResponse
			path += "&session_id=" + explicitChild.Session.ID + "&session_id=unknown&session_id=" + parent.ID +
				"&session_id=" + explicitChild.Session.ID
			if err := read.request(ctx, http.MethodGet, path, nil, &rows); err != nil {
				t.Fatalf("%s read session rows: %v", read.name, err)
			}
			if len(rows.Sessions) != 2 || rows.Sessions[0].ID != explicitChild.Session.ID ||
				rows.Sessions[1].ID != parent.ID || !slices.Equal(rows.Missing, []string{"unknown"}) ||
				rows.Sessions[1].Children == nil || rows.Sessions[1].Children.Total != 2 {
				t.Fatalf("%s unexpected session rows: %+v", read.name, rows)
			}
		}
		for _, text := range []string{"ος", "i̇ ος"} {
			var visibleMatches compozycontract.SessionCatalogResponse
			path := rootQuery + "&skip_total=true&search_fields=title_agent&q=" + url.QueryEscape(text)
			if err := read.request(ctx, http.MethodGet, path, nil, &visibleMatches); err != nil {
				t.Fatalf("%s Unicode search error=%v", read.name, err)
			}
			if len(visibleMatches.Sessions) != 1 || visibleMatches.Sessions[0].ID != explicitChild.Session.ID {
				t.Fatalf("%s Unicode query%q matches=%#v", read.name, text, visibleMatches)
			}
		}
		var createdPage compozycontract.SessionCatalogResponse
		if err := read.request(
			ctx,
			http.MethodGet,
			rootQuery+"&sort=created&skip_total=true&limit=1",
			nil,
			&createdPage,
		); err != nil {
			t.Fatalf("%s created read error=%v", read.name, err)
		}
		if len(createdPage.Sessions) != 1 || createdPage.Sessions[0].ID != latest.ID || createdPage.Page.Total != nil ||
			!createdPage.Page.HasMore {
			t.Fatalf("%s latest-created page=%#v", read.name, createdPage)
		}
		var navigatorPage compozycontract.SessionCatalogResponse
		if err := read.request(
			ctx,
			http.MethodGet,
			rootQuery+"&sort=navigator&skip_total=true&limit=1",
			nil,
			&navigatorPage,
		); err != nil {
			t.Fatalf("%s navigator read error=%v", read.name, err)
		}
		if len(navigatorPage.Sessions) != 1 || navigatorPage.Page.Total != nil || !navigatorPage.Page.HasMore ||
			navigatorPage.Page.NextCursor == "" {
			t.Fatalf("%s bounded navigator page=%#v", read.name, navigatorPage)
		}
		var facets compozycontract.SessionCatalogFacetsResponse
		if err := read.request(ctx, http.MethodGet, facetQuery, nil, &facets); err != nil {
			t.Fatalf("%s facets error=%v", read.name, err)
		}
		if facets.Facets.All != 3 || len(facets.ByWorkspace) != 1 || facets.ByWorkspace[0].Facets.All != 3 {
			t.Fatalf("%s tree facets=%#v, want three scoped live sessions", read.name, facets)
		}
	}
}

func transportSessionCatalogIDs(page compozycontract.SessionCatalogResponse) []string {
	ids := make([]string, 0, len(page.Sessions))
	for _, item := range page.Sessions {
		ids = append(ids, item.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestUDSTransportStoppedSessionRemainsUnattachable(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
			FixtureAgent: "automation-runner",
			AgentName:    transportUDSAutomationAgent,
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	var created compozycontract.SessionResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodPost, "/api/sessions", compozycontract.CreateSessionRequest{
		AgentName:     transportUDSAutomationAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	}, &created); err != nil {
		t.Fatalf("UDS create session error = %v", err)
	}
	created.Session = waitForTransportSessionActive(t, ctx, runtimeHarness, created.Session)

	stopResp := mustUnixRequest(
		t,
		runtimeHarness.UDSClient,
		http.MethodPost,
		runtimeHarness.UDSURL(transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, "/stop")),
		[]byte(`{"wait":true}`),
		map[string]string{"Content-Type": "application/json"},
	)
	body, readErr := io.ReadAll(stopResp.Body)
	closeErr := stopResp.Body.Close()
	if readErr != nil {
		t.Fatalf("read UDS stop body error = %v", readErr)
	}
	if closeErr != nil {
		t.Fatalf("close UDS stop body error = %v", closeErr)
	}
	if stopResp.StatusCode != http.StatusOK {
		t.Fatalf(
			"UDS stop session status = %d, want %d; body=%s",
			stopResp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var verifiedStop compozycontract.SessionStopPayload
	if err := json.Unmarshal(
		body,
		&verifiedStop,
	); err != nil || !verifiedStop.Verified ||
		verifiedStop.SessionID != created.Session.ID {
		t.Fatalf("verified stop = %+v, error = %v", verifiedStop, err)
	}

	// The same durable stop cause is available to the Web resource and native readers.
	for _, read := range []func(context.Context, string, string, any, any) error{
		runtimeHarness.HTTPJSON, runtimeHarness.UDSJSON,
	} {
		var detail compozycontract.SessionResponse
		if err := read(ctx, http.MethodGet,
			transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, ""), nil, &detail); err != nil {
			t.Fatal(err)
		}
		if detail.Session.State != session.StateStopped || detail.Session.StopCause != "user_requested" ||
			detail.Session.Verified == nil || !*detail.Session.Verified {
			t.Fatalf("stopped resource lost cause or verification: %#v", detail.Session)
		}
	}
	nativeInput, err := json.Marshal(map[string]any{
		"workspace": created.Session.WorkspaceID, "session_id": created.Session.ID, "limit": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	var native compozycontract.ToolInvokeResponse
	if err := runtimeHarness.CLI.RunJSON(ctx, &native,
		"tool", "invoke", "compozy__session_describe", "--input", string(nativeInput), "-o", "json"); err != nil {
		t.Fatal(err)
	}
	var nativeDetail compozycontract.SessionResponse
	if err := json.Unmarshal(native.Result.Structured, &nativeDetail); err != nil {
		t.Fatal(err)
	}
	if nativeDetail.Session.StopCause != "user_requested" || nativeDetail.Session.State != session.StateStopped {
		t.Fatalf("native stopped resource = %#v", nativeDetail.Session)
	}

	resumeResp := mustUnixRequest(
		t,
		runtimeHarness.UDSClient,
		http.MethodPost,
		runtimeHarness.UDSURL(transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, "/attach")),
		nil,
		nil,
	)
	resumeBody, resumeReadErr := io.ReadAll(resumeResp.Body)
	resumeCloseErr := resumeResp.Body.Close()
	if resumeReadErr != nil {
		t.Fatalf("read UDS resume body error = %v", resumeReadErr)
	}
	if resumeCloseErr != nil {
		t.Fatalf("close UDS resume body error = %v", resumeCloseErr)
	}
	if resumeResp.StatusCode != http.StatusConflict {
		t.Fatalf(
			"UDS attach status = %d, want %d; body=%s",
			resumeResp.StatusCode,
			http.StatusConflict,
			string(resumeBody),
		)
	}
	if !strings.Contains(string(resumeBody), created.Session.ID) {
		t.Fatalf("UDS attach body = %s, want session id %q", string(resumeBody), created.Session.ID)
	}
	if !strings.Contains(string(resumeBody), "not attachable") {
		t.Fatalf("UDS attach body = %s, want attachability context", string(resumeBody))
	}
}

func TestUDSTransportProjectionParityMatchesHTTPAndCLI(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{
			DefaultAgent: transportUDSAutomationAgent,
		},
		MockAgents: []e2etest.MockAgentSpec{
			{
				FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
				FixtureAgent: "automation-runner",
				AgentName:    transportUDSAutomationAgent,
			},
			{
				FixturePath:  transportMockFixturePath(t, "driver_fault_fixture.json"),
				FixtureAgent: "faulty",
				AgentName:    transportUDSFaultyAgent,
			},
		},
	})

	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	trigger, endpoint := seedTransportWebhookTrigger(t, ctx, runtimeHarness)
	delivery, err := runtimeHarness.DeliverGlobalWebhook(
		ctx,
		endpoint,
		"shared-secret",
		[]byte(`{"payload":"deploy","branch":"main"}`),
		"delivery-uds-transport",
		time.Now().UTC(),
	)
	if err != nil {
		t.Fatalf("DeliverGlobalWebhook() error = %v", err)
	}
	if got, want := len(delivery.Runs), 1; got != want {
		t.Fatalf("len(delivery.Runs) = %d, want %d; delivery=%#v", got, want, delivery)
	}

	runID := delivery.Runs[0].ID
	httpRun := waitForHTTPAutomationRun(t, ctx, runtimeHarness, runID)
	udsRun := waitForUDSAutomationRun(t, ctx, runtimeHarness, runID)
	cliRun := waitForCLIAutomationRun(t, ctx, clients.CLI, runID)

	if err := e2etest.ValidateWebhookRunProjection(delivery, httpRun, udsRun, cliRun); err != nil {
		t.Fatalf("ValidateWebhookRunProjection() error = %v", err)
	}
	if got, want := cliRun.TriggerID, trigger.ID; got != want {
		t.Fatalf("cliRun.TriggerID = %q, want %q", got, want)
	}

	for _, transport := range []string{"CLI", "HTTP"} {
		t.Run("Should return one running job over "+transport+" before the agent finishes", func(t *testing.T) {
			t.Parallel()
			assertPendingManualJob(t, runtimeHarness, transport)
		})
	}
}

func assertPendingManualJob(t *testing.T, harness *e2etest.RuntimeHarness, transport string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	job, err := harness.CreateAutomationJob(ctx, compozycontract.CreateJobRequest{
		Scope:       automationpkg.AutomationScopeWorkspace,
		WorkspaceID: harness.WorkspaceID,
		Name:        "manual-admission-" + strings.ToLower(transport),
		AgentName:   transportUDSFaultyAgent,
		Prompt:      "block until canceled",
		Enabled:     new(false),
		Schedule:    automationpkg.ScheduleSpec{Mode: automationpkg.ScheduleModeAt, Time: "2099-01-01T00:00:00Z"},
	})
	if err != nil {
		t.Fatalf("create the manual job: %v", err)
	}

	// Submit once. Read the history through the other transport before stopping the session.
	path := "/api/automation/jobs/" + url.PathEscape(job.ID)
	var receipt compozycontract.RunResponse
	var history compozycontract.RunsResponse
	if transport == "CLI" {
		if err := harness.CLI.RunJSON(
			ctx,
			&receipt.Run,
			"automation",
			"jobs",
			"trigger",
			job.ID,
			"-o",
			"json",
		); err != nil {
			t.Fatalf("trigger the job through the CLI: %v", err)
		}
		err = harness.HTTPJSON(ctx, http.MethodGet, path+"/runs", nil, &history)
	} else {
		if err := harness.HTTPJSON(ctx, http.MethodPost, path+"/trigger", nil, &receipt); err != nil {
			t.Fatalf("trigger the job through HTTP: %v", err)
		}
		err = harness.CLI.RunJSON(ctx, &history, "automation", "jobs", "history", job.ID, "-o", "json")
	}
	if err != nil {
		t.Fatalf("read history for job %q: %v", job.ID, err)
	}
	run := receipt.Run
	if run.ID == "" || run.SessionID == "" || run.JobID != job.ID || run.Attempt != 1 ||
		run.Status != automationpkg.RunRunning || run.EndedAt != nil {
		t.Fatalf("%s admission receipt = %+v, want the first running attempt for %q", transport, run, job.ID)
	}
	if len(history.Runs) != 1 || (history.Page != nil && history.Page.HasMore) {
		t.Fatalf("job history = %+v, want one run", history)
	}
	got := history.Runs[0]
	if got.ID != run.ID || got.SessionID != run.SessionID || got.JobID != job.ID || got.Attempt != run.Attempt ||
		got.Status != automationpkg.RunRunning || got.EndedAt != nil {
		t.Fatalf("job history = %+v, want the pending run from %+v", got, run)
	}
	healthPath := transportHarnessSessionPath(t, harness, run.SessionID, "/health")
	var current compozycontract.SessionHealthResponse
	if err := harness.UDSJSON(ctx, http.MethodGet, healthPath, nil, &current); err != nil {
		t.Fatalf("read the pending job session: %v", err)
	}
	if current.Health.SessionID != run.SessionID || !current.Health.ActivePrompt {
		t.Fatalf("session health = %+v, want an active prompt for %s", current.Health, run.SessionID)
	}
	if err := harness.StopSession(ctx, run.SessionID); err != nil {
		t.Fatalf("stop the pending job session: %v", err)
	}
}

func TestUDSTransportMarketplaceParityMatchesHTTPAndCLI(t *testing.T) {
	t.Parallel()

	catalogServer := newTransportMarketplaceCatalogServer(t)
	startMarketplaceHarness := func(t testing.TB) *e2etest.RuntimeHarness {
		t.Helper()
		return e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			ConfigSeed: e2etest.ConfigSeedOptions{
				Mutate: func(cfg *compozyconfig.Config) {
					cfg.Marketplace.Catalog.BaseURL = catalogServer.URL
					cfg.Marketplace.Catalog.TTL = time.Hour.String()
					cfg.Marketplace.Catalog.Timeout = time.Second.String()
				},
			},
		})
	}
	runtimeHarness := startMarketplaceHarness(t)
	// Establish one committed snapshot before comparing nonblocking reads across transports.
	var refreshed compozycontract.MarketplaceRefreshResponse
	if err := runtimeHarness.HTTPJSON(
		t.Context(),
		http.MethodPost,
		"/api/marketplace/refresh",
		nil,
		&refreshed,
	); err != nil {
		t.Fatalf("refresh parity fixture: %v", err)
	}

	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	t.Run("Should return the same catalog payload over HTTP, UDS, and CLI", func(t *testing.T) {
		path := "/api/marketplace?limit=20"
		var httpValue compozycontract.MarketplaceListResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, path, nil, &httpValue); err != nil {
			t.Fatalf("HTTPJSON(%s) error = %v", path, err)
		}
		var udsValue compozycontract.MarketplaceListResponse
		if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, path, nil, &udsValue); err != nil {
			t.Fatalf("UDSJSON(%s) error = %v", path, err)
		}
		var cliValue compozycontract.MarketplaceListResponse
		if err := clients.CLI.RunJSON(
			ctx,
			&cliValue,
			"marketplace",
			"search",
			"--limit",
			"20",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI marketplace search error = %v", err)
		}
		assertTransportMarketplaceParity(t, path, httpValue, udsValue, cliValue)
	})

	t.Run("Should return the same entry detail payload over HTTP, UDS, and CLI", func(t *testing.T) {
		path := "/api/marketplace/entries/bridge-github"
		var httpValue compozycontract.MarketplaceEntryResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, path, nil, &httpValue); err != nil {
			t.Fatalf("HTTPJSON(%s) error = %v", path, err)
		}
		var udsValue compozycontract.MarketplaceEntryResponse
		if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, path, nil, &udsValue); err != nil {
			t.Fatalf("UDSJSON(%s) error = %v", path, err)
		}
		var cliValue compozycontract.MarketplaceEntryResponse
		if err := clients.CLI.RunJSON(
			ctx,
			&cliValue,
			"marketplace",
			"info",
			"bridge-github",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI marketplace info error = %v", err)
		}
		assertTransportMarketplaceParity(t, path, httpValue, udsValue, cliValue)
	})

	t.Run("Should preserve the current extension search envelope across HTTP, UDS, and CLI", func(t *testing.T) {
		path := "/api/extensions/search?q=bridge&limit=20"
		var httpValue compozycontract.ExtensionSearchResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, path, nil, &httpValue); err != nil {
			t.Fatalf("HTTPJSON(%s) error = %v", path, err)
		}
		var udsValue compozycontract.ExtensionSearchResponse
		if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, path, nil, &udsValue); err != nil {
			t.Fatalf("UDSJSON(%s) error = %v", path, err)
		}
		var cliValue compozycontract.ExtensionSearchResponse
		if err := clients.CLI.RunJSON(
			ctx,
			&cliValue,
			"extension",
			"search",
			"bridge",
			"--limit",
			"20",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("CLI extension search error = %v", err)
		}
		assertTransportMarketplaceParity(t, path, httpValue, udsValue, cliValue)
		// The search unions live community results with the curated catalog, so
		// only the curated entry has a stable shape worth pinning.
		curated := slices.IndexFunc(cliValue.Items, func(item compozycontract.ExtensionSearchItem) bool {
			return item.Slug == "compozy/bridge-github"
		})
		if curated < 0 {
			t.Fatalf("CLI extension search items = %#v, want the curated entry", cliValue)
		}
		item := cliValue.Items[curated]
		if item.Name != "GitHub bridge" ||
			item.Description != "Connect GitHub events to Compozy" ||
			item.Version != "1.0.0" ||
			item.Source != "curated" ||
			item.Tier != "official" ||
			item.Integrity != "catalog_digest" {
			t.Fatalf("CLI extension search item = %#v, want current source-union fields", item)
		}
	})

	t.Run("Should refresh the same catalog source over guarded HTTP and unguarded UDS", func(t *testing.T) {
		path := "/api/marketplace/refresh"
		var httpValue compozycontract.MarketplaceRefreshResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodPost, path, nil, &httpValue); err != nil {
			t.Fatalf("HTTPJSON(%s) error = %v", path, err)
		}
		var udsValue compozycontract.MarketplaceRefreshResponse
		if err := runtimeHarness.UDSJSON(ctx, http.MethodPost, path, nil, &udsValue); err != nil {
			t.Fatalf("UDSJSON(%s) error = %v", path, err)
		}
		assertTransportMarketplaceParity(t, path, httpValue, udsValue)
	})
}

func newTransportMarketplaceCatalogServer(t testing.TB) *httptest.Server {
	t.Helper()
	manifest := `[extension]
name = "bridge-github"
version = "1.0.0"
description = "Connect GitHub events to Compozy"
min_compozy_version = "0.3.0-beta.25"

[capabilities]
provides = []

[permissions]
requires = []
`
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	writer := tar.NewWriter(compressed)
	if err := writer.WriteHeader(
		&tar.Header{Name: "bridge-github/extension.toml", Mode: 0o600, Size: int64(len(manifest))},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(writer, manifest); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/package.tgz":
			if _, err := response.Write(archive.Bytes()); err != nil {
				t.Errorf("write package: %v", err)
			}
		case "/v3/marketplaces.json":
			if _, err := io.WriteString(
				response,
				`{"manifest_version":3,"generated_at":"2026-09-13T00:00:00Z","entries":[]}`,
			); err != nil {
				t.Errorf("write presets: %v", err)
			}
		case "/v3/extensions.json":
			response.Header().Set("Content-Type", "application/json")
			document := `{"manifest_version":3,"generated_at":"2026-09-13T00:00:00Z","entries":[{` +
				`"entry_id":"bridge-github","name":"GitHub bridge","description":"Connect GitHub events to Compozy",` +
				`"version":"1.0.0","install_slug":"compozy/bridge-github",` +
				`"artifact_url":"http://` + request.Host + `/package.tgz",` +
				`"digest_sha256":"` + digest + `","tier":"official"}]}`
			if _, err := io.WriteString(response, document); err != nil {
				t.Errorf("write catalog: %v", err)
			}
		default:
			http.NotFound(response, request)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func assertTransportMarketplaceParity(t testing.TB, path string, values ...any) {
	t.Helper()
	if len(values) < 2 {
		t.Fatalf("%s transport values = %d, want at least 2", path, len(values))
	}
	expected := values[0]
	for index, value := range values[1:] {
		if reflect.DeepEqual(expected, value) {
			continue
		}
		expectedJSON, expectedErr := json.Marshal(expected)
		valueJSON, valueErr := json.Marshal(value)
		if expectedErr != nil || valueErr != nil {
			t.Fatalf(
				"%s parity mismatch at transport %d; expected marshal error = %v, value marshal error = %v",
				path,
				index+1,
				expectedErr,
				valueErr,
			)
		}
		t.Fatalf(
			"%s transport 0 payload = %s, want parity with transport %d payload %s",
			path,
			expectedJSON,
			index+1,
			valueJSON,
		)
	}
}

func TestUDSTransportPromptFailureProjectionUsesSharedRuntimeHarness(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "driver_fault_fixture.json"),
			FixtureAgent: "faulty",
			AgentName:    transportUDSFaultyAgent,
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	session, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName:     transportUDSFaultyAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	session = waitForTransportSessionActive(t, ctx, runtimeHarness, session)

	stream, err := runtimeHarness.PromptSession(ctx, session.ID, "trigger crash mid-stream")
	if err != nil {
		t.Fatalf("PromptSession() error = %v", err)
	}
	if !udsSSEContainsEvent(stream, "error") {
		t.Fatalf("UDS prompt stream = %#v, want error event", stream)
	}

	transcript, err := runtimeHarness.SessionTranscript(ctx, session.ID)
	if err != nil {
		t.Fatalf("SessionTranscript() error = %v", err)
	}
	messages := transcriptpkg.MessagesFromEntries(transcript.Entries)
	if !strings.Contains(joinTransportTranscript(messages), "partial before crash") {
		t.Fatalf("transcript = %#v, want partial assistant output", messages)
	}

	eventsResp, err := runtimeHarness.SessionEvents(ctx, session.ID)
	if err != nil {
		t.Fatalf("SessionEvents() error = %v", err)
	}
	if !udsSessionEventsContainType(eventsResp.Events, "error") {
		t.Fatalf("UDS session events = %#v, want error projection", eventsResp.Events)
	}
}

// Invariant: terminal process-exited sessions reject every attachment path before ACP session/load.
// Owning layer: HTTP/UDS session transport parity.
func TestUDSTransportTerminalProcessFailureRejectsAttachAndPromptBeforeACPResume(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should reject attach and prompt before ACP resume after a terminal process failure", func(t *testing.T) {
		t.Parallel()

		runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
			MockAgents: []e2etest.MockAgentSpec{{
				FixturePath:  transportMockFixturePath(t, "driver_fault_fixture.json"),
				FixtureAgent: "faulty",
				AgentName:    transportUDSFaultyAgent,
			}},
		})

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		created, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
			AgentName:     transportUDSFaultyAgent,
			WorkspacePath: runtimeHarness.WorkspaceRoot,
		})
		if err != nil {
			t.Fatalf("CreateSession() error = %v", err)
		}
		created = waitForTransportSessionActive(t, ctx, runtimeHarness, created)

		stream, err := runtimeHarness.PromptSession(ctx, created.ID, "trigger crash mid-stream")
		if err != nil {
			t.Fatalf("PromptSession() error = %v", err)
		}
		if !udsSSEContainsEvent(stream, "error") {
			t.Fatalf("UDS prompt stream = %#v, want error event", stream)
		}
		waitForTransportDeadSession(t, ctx, runtimeHarness, created.ID)

		clients, err := runtimeHarness.TransportClients()
		if err != nil {
			t.Fatalf("TransportClients() error = %v", err)
		}
		path := transportHarnessSessionPath(t, runtimeHarness, created.ID, "/attach")
		assertTransportDeadSessionRejection(t, clients.HTTPClient, runtimeHarness.HTTPURL(path), nil)
		assertTransportDeadSessionRejection(t, clients.UDSClient, runtimeHarness.UDSURL(path), nil)

		promptBody, err := json.Marshal(compozycontract.SendPromptRequest{
			Message:        "retry a dead session",
			MessageID:      "message-dead-session-retry",
			IdempotencyKey: "idempotency-dead-session-retry",
		})
		if err != nil {
			t.Fatalf("json.Marshal(dead session prompt) error = %v", err)
		}
		promptPath := transportHarnessSessionPath(t, runtimeHarness, created.ID, "/prompt")
		assertTransportDeadSessionRejection(t, clients.HTTPClient, runtimeHarness.HTTPURL(promptPath), promptBody)
		assertTransportDeadSessionRejection(t, clients.UDSClient, runtimeHarness.UDSURL(promptPath), promptBody)

		registration, ok := runtimeHarness.MockAgentRegistration(transportUDSFaultyAgent)
		if !ok {
			t.Fatalf("MockAgentRegistration(%q) not found", transportUDSFaultyAgent)
		}
		diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics(%q) error = %v", registration.DiagnosticsPath, err)
		}
		for _, diagnostic := range acpmock.ProtocolDiagnostics(
			acpmock.DiagnosticsForCompozySession(diagnostics, created.ID),
		) {
			if diagnostic.ProtocolMethod == "session/load" {
				t.Fatalf("terminal session diagnostics = %#v, want no session/load", diagnostics)
			}
		}
	})
}

func TestUDSTransportObserveHarnessLifecycleParityMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "multi_agent_fixture.json"),
			FixtureAgent: "alpha",
			AgentName:    transportUDSObserveAgent,
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	session, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName:     transportUDSObserveAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	session = waitForTransportSessionActive(t, ctx, runtimeHarness, session)

	stream, err := runtimeHarness.PromptSessionHTTP(ctx, session.ID, "hello alpha")
	if err != nil {
		t.Fatalf("PromptSessionHTTP() error = %v", err)
	}
	if len(stream) == 0 {
		t.Fatal("prompt stream = empty, want streamed events")
	}

	transcriptResp, err := runtimeHarness.SessionTranscript(ctx, session.ID)
	if err != nil {
		t.Fatalf("SessionTranscript() error = %v", err)
	}
	messages := transcriptpkg.MessagesFromEntries(transcriptResp.Entries)
	if !strings.Contains(joinTransportTranscript(messages), "alpha says hi") {
		t.Fatalf("transcript = %#v, want assistant reply", messages)
	}

	httpHarnessEvents := waitForTransportListLogs(
		t,
		ctx,
		"waitForHTTPListLogs",
		wantTransportObserveHarnessTypes(),
		func(fetchCtx context.Context) ([]compozycontract.LogEventPayload, error) {
			var response compozycontract.LogsListResponse
			err := runtimeHarness.HTTPJSON(
				fetchCtx,
				http.MethodGet,
				transportHarnessLogsPath(t, runtimeHarness, session.ID),
				nil,
				&response,
			)
			return response.Events, err
		},
	)
	udsHarnessEvents := waitForTransportListLogs(
		t,
		ctx,
		"waitForUDSListLogs",
		wantTransportObserveHarnessTypes(),
		func(fetchCtx context.Context) ([]compozycontract.LogEventPayload, error) {
			var response compozycontract.LogsListResponse
			err := runtimeHarness.UDSJSON(
				fetchCtx,
				http.MethodGet,
				transportHarnessLogsPath(t, runtimeHarness, session.ID),
				nil,
				&response,
			)
			return response.Events, err
		},
	)

	if !reflect.DeepEqual(httpHarnessEvents, udsHarnessEvents) {
		t.Fatalf("HTTP harness events = %#v, want UDS parity %#v", httpHarnessEvents, udsHarnessEvents)
	}
	if got, want := logEventTypes(httpHarnessEvents), wantTransportObserveHarnessTypes(); !slices.Equal(got, want) {
		t.Fatalf("harness event types = %#v, want %#v", got, want)
	}
	if !strings.Contains(httpHarnessEvents[0].Summary, "surface=startup") {
		t.Fatalf("startup summary = %q, want startup surface", httpHarnessEvents[0].Summary)
	}
	if !strings.Contains(httpHarnessEvents[1].Summary, "selected=") {
		t.Fatalf("section summary = %q, want selected sections", httpHarnessEvents[1].Summary)
	}
	if !strings.Contains(httpHarnessEvents[2].Summary, "surface=turn") {
		t.Fatalf("turn summary = %q, want turn surface", httpHarnessEvents[2].Summary)
	}
	for _, augmenter := range []string{"skills", "situation", "standing"} {
		if !slices.ContainsFunc(httpHarnessEvents[3:], func(event compozycontract.LogEventPayload) bool {
			return strings.Contains(event.Summary, "augmenter="+augmenter+" ")
		}) {
			t.Fatalf("harness events = %#v, want %q augmenter metadata", httpHarnessEvents, augmenter)
		}
	}
}

func transportHarnessSessionPath(
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	suffix string,
) string {
	t.Helper()

	workspaceID := strings.TrimSpace(harness.WorkspaceID)
	if workspaceID == "" {
		t.Fatal("runtime harness WorkspaceID = empty")
	}
	return "/api/workspaces/" + url.PathEscape(workspaceID) +
		"/sessions/" + url.PathEscape(sessionID) + suffix
}

func transportHarnessLogsPath(
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) string {
	t.Helper()

	workspaceID := strings.TrimSpace(harness.WorkspaceID)
	if workspaceID == "" {
		t.Fatal("runtime harness WorkspaceID = empty")
	}
	query := url.Values{}
	query.Set("workspace_id", workspaceID)
	query.Set("session_id", strings.TrimSpace(sessionID))
	query.Set("limit", "20")
	return "/api/logs?" + query.Encode()
}

func TestUDSTransportSettingsReadParityMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	workspaceID := runtimeHarness.WorkspaceID

	testCases := []struct {
		name   string
		path   string
		decode func() any
	}{
		{
			name:   "always-on section",
			path:   "/api/settings/always-on",
			decode: func() any { return &compozycontract.SettingsAlwaysOnResponse{} },
		},
		{
			name:   "general section",
			path:   "/api/settings/general",
			decode: func() any { return &compozycontract.SettingsGeneralResponse{} },
		},
		{
			name:   "providers collection",
			path:   "/api/settings/providers",
			decode: func() any { return &compozycontract.SettingsProvidersResponse{} },
		},
		{
			name:   "project declarations",
			path:   "/api/settings/project-declarations?workspace_id=" + url.QueryEscape(workspaceID),
			decode: func() any { return &compozycontract.ProjectDeclarationsResponse{} },
		},
		{
			name: "workspace mcp servers collection",
			path: "/api/settings/mcp-servers?scope=workspace&workspace_id=" + url.QueryEscape(workspaceID),
			decode: func() any {
				return &compozycontract.SettingsMCPServersResponse{}
			},
		},
		{
			name:   "hooks and extensions section",
			path:   "/api/settings/hooks-extensions",
			decode: func() any { return &compozycontract.SettingsHooksExtensionsResponse{} },
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assertSettingsReadParityEventually(t, ctx, runtimeHarness, tc.path, tc.decode)
		})
	}
	t.Run("Should preserve inspection and phone notice changes across HTTP and UDS", func(t *testing.T) {
		const path = "/api/settings/always-on"
		var initial compozycontract.SettingsAlwaysOnResponse
		if err := runtimeHarness.HTTPJSON(
			ctx,
			http.MethodGet,
			path,
			nil,
			&initial,
		); err != nil ||
			initial.Revision == "" {
			t.Fatalf("initial settings %+v: %v", initial, err)
		}
		patterns := []compozycontract.SettingsInspectionPattern{{Argv: []string{"fixture-read", "status"}}}
		patch := compozycontract.UpdateSettingsAlwaysOnRequest{
			ExpectedRevision: initial.Revision,
			Config:           compozycontract.SettingsAlwaysOnPatch{Inspection: &patterns, Notices: new(false)},
		}
		var applied compozycontract.SettingsApplyResponse
		if err := runtimeHarness.UDSJSON(
			ctx,
			http.MethodPatch,
			path,
			patch,
			&applied,
		); err != nil || !applied.Applied ||
			applied.RestartRequired {
			t.Fatalf("UDS inspection update %+v: %v", applied, err)
		}
		var current compozycontract.SettingsAlwaysOnResponse
		if err := runtimeHarness.HTTPJSON(
			ctx,
			http.MethodGet,
			path,
			nil,
			&current,
		); err != nil || current.Revision != applied.Revision ||
			current.Config.Notices || !reflect.DeepEqual(current.Config.Inspection, patterns) {
			t.Fatalf("HTTP inspection read %+v: %v", current, err)
		}
		patch.ExpectedRevision = current.Revision
		patch.Config.Inspection = &initial.Config.Inspection
		patch.Config.Notices = &initial.Config.Notices
		if err := runtimeHarness.HTTPJSON(
			ctx,
			http.MethodPatch,
			path,
			patch,
			&applied,
		); err != nil ||
			!applied.Applied {
			t.Fatalf("HTTP inspection update %+v: %v", applied, err)
		}
		if err := runtimeHarness.UDSJSON(
			ctx,
			http.MethodGet,
			path,
			nil,
			&current,
		); err != nil || current.Revision != applied.Revision ||
			!current.Config.Notices || !reflect.DeepEqual(current.Config.Inspection, initial.Config.Inspection) {
			t.Fatalf("UDS inspection read %+v: %v", current, err)
		}
	})
}

// Invariant: HTTP and UDS converge on the same settings projection after a concurrent live catalog
// revision settles; a revision committed between sequential reads is not a transport mismatch.
func assertSettingsReadParityEventually(
	t *testing.T,
	ctx context.Context,
	runtimeHarness *e2etest.RuntimeHarness,
	path string,
	decode func() any,
) {
	t.Helper()

	for {
		sampleStarted := time.Now()
		httpValue := decode()
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, path, nil, httpValue); err != nil {
			t.Fatalf("HTTPJSON(%s) error = %v", path, err)
		}

		udsValue := decode()
		if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, path, nil, udsValue); err != nil {
			t.Fatalf("UDSJSON(%s) error = %v", path, err)
		}
		assertAndNormalizeSettingsReadParityVolatileFields(
			t,
			httpValue,
			udsValue,
			time.Since(sampleStarted),
		)
		if reflect.DeepEqual(httpValue, udsValue) {
			return
		}

		select {
		case <-ctx.Done():
			httpPayload, err := json.Marshal(httpValue)
			if err != nil {
				t.Fatalf("json.Marshal(%s HTTP payload) error = %v", path, err)
			}
			udsPayload, err := json.Marshal(udsValue)
			if err != nil {
				t.Fatalf("json.Marshal(%s UDS payload) error = %v", path, err)
			}
			t.Fatalf("%s HTTP payload = %s, want UDS parity %s", path, httpPayload, udsPayload)
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func assertAndNormalizeSettingsReadParityVolatileFields(
	t *testing.T,
	httpValue,
	udsValue any,
	sampleDuration time.Duration,
) {
	t.Helper()

	httpGeneral, httpOK := httpValue.(*compozycontract.SettingsGeneralResponse)
	udsGeneral, udsOK := udsValue.(*compozycontract.SettingsGeneralResponse)
	if !httpOK || !udsOK {
		return
	}

	assertAndNormalizeSampledUptime(
		t,
		&httpGeneral.Runtime.UptimeSeconds,
		&udsGeneral.Runtime.UptimeSeconds,
		sampleDuration,
	)
}

func assertAndNormalizeSampledUptime(t *testing.T, httpUptime, udsUptime *int64, sampleDuration time.Duration) {
	t.Helper()
	maxDriftSeconds := int64(sampleDuration/time.Second) + 1
	uptimeDrift := *udsUptime - *httpUptime
	if *httpUptime < 0 || *udsUptime < 0 || uptimeDrift < 0 || uptimeDrift > maxDriftSeconds {
		t.Fatalf(
			"uptime HTTP=%ds UDS=%ds, want nonnegative values and UDS after HTTP within %ds sampling window",
			*httpUptime,
			*udsUptime,
			maxDriftSeconds,
		)
	}
	*httpUptime, *udsUptime = 0, 0
}

func TestUDSTransportSettingsDependencyExtensionParityMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run("Should preserve extension state and bound uptime drift across transports", func(t *testing.T) {
		t.Parallel()
		runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})

		clients, err := runtimeHarness.TransportClients()
		if err != nil {
			t.Fatalf("TransportClients() error = %v", err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()

		sampleStarted := time.Now()
		httpListResp := mustUnixRequest(
			t,
			clients.HTTPClient,
			http.MethodGet,
			transportSettingsHTTPURL(runtimeHarness, "/api/extensions"),
			nil,
			nil,
		)
		if httpListResp.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, httpListResp)
			t.Fatalf(
				"HTTP extension list status = %d, want %d; body=%s",
				httpListResp.StatusCode,
				http.StatusOK,
				string(body),
			)
		}
		var httpList compozycontract.ExtensionsResponse
		decodeHTTPJSON(t, httpListResp, &httpList)

		var udsList compozycontract.ExtensionsResponse
		if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, "/api/extensions", nil, &udsList); err != nil {
			t.Fatalf("UDSJSON(/api/extensions) error = %v", err)
		}
		sampleDuration := time.Since(sampleStarted)
		if len(httpList.Extensions) != len(udsList.Extensions) {
			t.Fatalf("HTTP extension count = %d, want UDS parity %d", len(httpList.Extensions), len(udsList.Extensions))
		}
		for i := range httpList.Extensions {
			assertAndNormalizeSampledUptime(
				t,
				&httpList.Extensions[i].UptimeSeconds,
				&udsList.Extensions[i].UptimeSeconds,
				sampleDuration,
			)
		}
		if !reflect.DeepEqual(httpList.Extensions, udsList.Extensions) {
			t.Fatalf("HTTP extensions = %#v, want UDS parity %#v", httpList.Extensions, udsList.Extensions)
		}
		if len(httpList.Extensions) == 0 {
			return
		}

		name := httpList.Extensions[0].Name
		sampleStarted = time.Now()
		httpStatusResp := mustUnixRequest(
			t,
			clients.HTTPClient,
			http.MethodGet,
			transportSettingsHTTPURL(runtimeHarness, "/api/extensions/"+url.PathEscape(name)),
			nil,
			nil,
		)
		if httpStatusResp.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, httpStatusResp)
			t.Fatalf(
				"HTTP extension status = %d, want %d; body=%s",
				httpStatusResp.StatusCode,
				http.StatusOK,
				string(body),
			)
		}
		var httpStatus compozycontract.ExtensionResponse
		decodeHTTPJSON(t, httpStatusResp, &httpStatus)

		var udsStatus compozycontract.ExtensionResponse
		if err := runtimeHarness.UDSJSON(
			ctx,
			http.MethodGet,
			"/api/extensions/"+url.PathEscape(name),
			nil,
			&udsStatus,
		); err != nil {
			t.Fatalf("UDSJSON(/api/extensions/%s) error = %v", name, err)
		}
		assertAndNormalizeSampledUptime(
			t,
			&httpStatus.Extension.UptimeSeconds,
			&udsStatus.Extension.UptimeSeconds,
			time.Since(sampleStarted),
		)
		if !reflect.DeepEqual(httpStatus.Extension, udsStatus.Extension) {
			t.Fatalf("HTTP extension = %#v, want UDS parity %#v", httpStatus.Extension, udsStatus.Extension)
		}
	})
}

func TestUDSTransportSettingsMutationsRemainPrivilegedWhenHTTPIsNonLoopback(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{
			Host: "0.0.0.0",
		},
	})

	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	workspaceID := runtimeHarness.WorkspaceID
	putPath := "/api/settings/mcp-servers/server-a?scope=workspace&workspace_id=" +
		url.QueryEscape(workspaceID) + "&target=sidecar"
	putBody, err := json.Marshal(compozycontract.PutSettingsMCPServerRequest{
		Server: compozycontract.SettingsMCPServerPayload{
			Name:    "server-a",
			Command: "mcpd",
			Args:    []string{"serve"},
		},
	})
	if err != nil {
		t.Fatalf("json.Marshal(put settings body) error = %v", err)
	}

	httpPutResp := mustUnixRequest(
		t,
		clients.HTTPClient,
		http.MethodPut,
		transportSettingsHTTPURL(runtimeHarness, putPath),
		putBody,
		nil,
	)
	if httpPutResp.StatusCode != http.StatusForbidden {
		body := readAndCloseHTTPBody(t, httpPutResp)
		t.Fatalf(
			"HTTP PUT settings status = %d, want %d; body=%s",
			httpPutResp.StatusCode,
			http.StatusForbidden,
			string(body),
		)
	}
	var forbidden compozycontract.ErrorPayload
	decodeHTTPJSON(t, httpPutResp, &forbidden)

	var udsMutation compozycontract.SettingsLayeredCollectionMutationResult
	if err := runtimeHarness.UDSJSON(
		ctx,
		http.MethodPut,
		putPath,
		compozycontract.PutSettingsMCPServerRequest{
			Server: compozycontract.SettingsMCPServerPayload{
				Name:    "server-a",
				Command: "mcpd",
				Args:    []string{"serve"},
			},
		},
		&udsMutation,
	); err != nil {
		t.Fatalf("UDSJSON(PUT %s) error = %v", putPath, err)
	}
	if udsMutation.Scope != compozycontract.SettingsLayeredScopeWorkspace || udsMutation.WorkspaceID != workspaceID {
		t.Fatalf("UDS mutation = %#v, want workspace-scoped result", udsMutation)
	}

	listPath := "/api/settings/mcp-servers?scope=workspace&workspace_id=" + url.QueryEscape(workspaceID)
	httpListResp := mustUnixRequest(
		t,
		clients.HTTPClient,
		http.MethodGet,
		transportSettingsHTTPURL(runtimeHarness, listPath),
		nil,
		nil,
	)
	if httpListResp.StatusCode != http.StatusForbidden {
		body := readAndCloseHTTPBody(t, httpListResp)
		t.Fatalf(
			"HTTP GET settings list status = %d, want %d; body=%s",
			httpListResp.StatusCode,
			http.StatusForbidden,
			string(body),
		)
	}
	var listForbidden compozycontract.ErrorPayload
	decodeHTTPJSON(t, httpListResp, &listForbidden)

	var udsList compozycontract.SettingsMCPServersResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, listPath, nil, &udsList); err != nil {
		t.Fatalf("UDSJSON(GET %s) error = %v", listPath, err)
	}
	if !settingsMCPServerPresent(udsList.MCPServers, "server-a") {
		t.Fatalf("UDS mcp list = %#v, want server-a after UDS mutation", udsList)
	}

	deletePath := "/api/settings/mcp-servers/server-a?scope=workspace&workspace_id=" +
		url.QueryEscape(workspaceID) + "&target=sidecar"
	var deleteResult compozycontract.SettingsLayeredCollectionMutationResult
	if err := runtimeHarness.UDSJSON(ctx, http.MethodDelete, deletePath, nil, &deleteResult); err != nil {
		t.Fatalf("UDSJSON(DELETE %s) error = %v", deletePath, err)
	}
	if deleteResult.Scope != compozycontract.SettingsLayeredScopeWorkspace ||
		deleteResult.WorkspaceID != workspaceID {
		t.Fatalf("deleteResult = %#v, want workspace-scoped delete result", deleteResult)
	}

	httpListResp = mustUnixRequest(
		t,
		clients.HTTPClient,
		http.MethodGet,
		transportSettingsHTTPURL(runtimeHarness, listPath),
		nil,
		nil,
	)
	if httpListResp.StatusCode != http.StatusForbidden {
		body := readAndCloseHTTPBody(t, httpListResp)
		t.Fatalf(
			"HTTP GET settings list after delete status = %d, want %d; body=%s",
			httpListResp.StatusCode,
			http.StatusForbidden,
			string(body),
		)
	}
	var listAfterDeleteForbidden compozycontract.ErrorPayload
	decodeHTTPJSON(t, httpListResp, &listAfterDeleteForbidden)

	var udsListAfterDelete compozycontract.SettingsMCPServersResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, listPath, nil, &udsListAfterDelete); err != nil {
		t.Fatalf("UDSJSON(GET %s after delete) error = %v", listPath, err)
	}
	if settingsMCPServerPresent(udsListAfterDelete.MCPServers, "server-a") {
		t.Fatalf("UDS mcp list after delete = %#v, want server-a removed", udsListAfterDelete)
	}
}

func TestUDSTransportLoopExecutionSurfaceMatchesHTTPAndDocumentedSpecOperations(t *testing.T) {
	t.Parallel()

	homePaths := newTestHomePaths(t)
	udsEngine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, homePaths))

	if got := apitestutil.RoutesFromEngine(udsEngine.Routes(), isDocumentedTaskRoute); len(got) != 0 {
		t.Fatalf("UDS retired task routes still registered: %v", got)
	}

	udsRoutes := apitestutil.RoutesFromEngine(udsEngine.Routes(), isDocumentedLoopExecutionOrSchedulerRoute)
	httpRoutes := apitestutil.DocumentedRoutesForTransport(
		apispec.TransportHTTP,
		isDocumentedLoopExecutionOrSchedulerRoute,
	)
	if !slices.Equal(udsRoutes, httpRoutes) {
		t.Fatalf("UDS loop-execution routes = %v, want documented HTTP routes %v", udsRoutes, httpRoutes)
	}

	specRoutes := apitestutil.DocumentedRoutesForTransport(
		apispec.TransportUDS,
		isDocumentedLoopExecutionOrSchedulerRoute,
	)
	if !slices.Equal(udsRoutes, specRoutes) {
		t.Fatalf("UDS loop-execution routes = %v, want documented UDS routes %v", udsRoutes, specRoutes)
	}
}

func TestUDSTransportProfileSurfaceMatchesHTTPAndDocumentedSpecOperations(t *testing.T) {
	t.Parallel()
	t.Run("Should match the HTTP and documented profile surfaces", func(t *testing.T) {
		t.Parallel()
		udsEngine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t)))
		udsRoutes := apitestutil.ProfileRoutesFromEngine(udsEngine.Routes())
		httpRoutes := apitestutil.DocumentedProfileRoutesForTransport(apispec.TransportHTTP)
		if !slices.Equal(udsRoutes, httpRoutes) {
			t.Fatalf("UDS profile routes = %v, want documented HTTP profile routes %v", udsRoutes, httpRoutes)
		}
		specRoutes := apitestutil.DocumentedProfileRoutesForTransport(apispec.TransportUDS)
		if !slices.Equal(udsRoutes, specRoutes) {
			t.Fatalf("UDS profile routes = %v, want documented profile routes %v", udsRoutes, specRoutes)
		}
	})
}

func waitForUDSAutomationRun(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
) compozycontract.RunPayload {
	t.Helper()

	return waitForTransportAutomationRun(
		t,
		ctx,
		runID,
		"waitForUDSAutomationRun",
		func(fetchCtx context.Context) (compozycontract.RunPayload, error) {
			return harness.GetAutomationRun(fetchCtx, runID)
		},
	)
}

func transportSettingsHTTPURL(harness *e2etest.RuntimeHarness, path string) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", harness.Config.HTTP.Port, path)
}

func settingsMCPServerPresent(items []compozycontract.SettingsMCPServerItemPayload, name string) bool {
	for _, item := range items {
		if item.Name == name {
			return true
		}
	}
	return false
}

func waitForCLIAutomationRun(
	t testing.TB,
	ctx context.Context,
	client *e2etest.CLIClient,
	runID string,
) compozycontract.RunPayload {
	t.Helper()

	return waitForTransportAutomationRun(
		t,
		ctx,
		runID,
		"waitForCLIAutomationRun",
		func(fetchCtx context.Context) (compozycontract.RunPayload, error) {
			var run compozycontract.RunPayload
			err := client.RunJSON(fetchCtx, &run, "automation", "runs", "get", runID, "-o", "json")
			return run, err
		},
	)
}

func seedTransportWebhookTrigger(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) (compozycontract.TriggerPayload, string) {
	t.Helper()

	state, err := harness.SeedAutomationFixtures(ctx, e2etest.AutomationFixtureSeed{
		Triggers: []compozycontract.CreateTriggerRequest{{
			Scope:              automationpkg.AutomationScopeGlobal,
			Name:               "deploy-review",
			AgentName:          transportUDSAutomationAgent,
			Prompt:             `Review payload {{ index .Data "payload" }} for {{ index .Data "branch" }}`,
			Event:              "webhook",
			EndpointSlug:       "deploy-review",
			WebhookSecretValue: "shared-secret",
		}},
	})
	if err != nil {
		t.Fatalf("SeedAutomationFixtures() error = %v", err)
	}
	if got, want := len(state.Triggers), 1; got != want {
		t.Fatalf("len(state.Triggers) = %d, want %d", got, want)
	}

	endpoint, err := automationpkg.FormatWebhookEndpoint(
		state.Triggers[0].EndpointSlug,
		state.Triggers[0].WebhookID,
	)
	if err != nil {
		t.Fatalf("FormatWebhookEndpoint() error = %v", err)
	}
	return state.Triggers[0], endpoint
}

func isDocumentedTaskRoute(path string) bool {
	return strings.HasPrefix(path, "/api/tasks") ||
		strings.HasPrefix(path, "/api/task-runs") ||
		strings.HasPrefix(path, "/api/observe/tasks")
}

func isDocumentedLoopExecutionOrSchedulerRoute(path string) bool {
	return strings.HasPrefix(path, "/api/loop-executions") ||
		strings.HasPrefix(path, "/api/loop-nodes") ||
		strings.HasPrefix(path, "/api/scheduler") ||
		path == "/api/sessions/finished-summary"
}

func waitForHTTPAutomationRun(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
) compozycontract.RunPayload {
	t.Helper()

	return waitForTransportAutomationRun(
		t,
		ctx,
		runID,
		"waitForHTTPAutomationRun",
		func(fetchCtx context.Context) (compozycontract.RunPayload, error) {
			var response compozycontract.RunResponse
			err := harness.HTTPJSON(
				fetchCtx,
				http.MethodGet,
				"/api/automation/runs/"+url.PathEscape(runID),
				nil,
				&response,
			)
			return response.Run, err
		},
	)
}

func waitForTransportAutomationRun(
	t testing.TB,
	ctx context.Context,
	runID string,
	label string,
	fetch func(context.Context) (compozycontract.RunPayload, error),
) compozycontract.RunPayload {
	t.Helper()

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	var (
		lastErr error
		lastRun compozycontract.RunPayload
	)
	for {
		run, err := fetch(waitCtx)
		if err == nil && run.ID == runID && run.EndedAt != nil {
			return run
		}
		lastErr = err
		lastRun = run
		select {
		case <-waitCtx.Done():
			t.Fatalf(
				"%s(%q) timed out: %v; last error=%v last run=%#v",
				label,
				runID,
				waitCtx.Err(),
				lastErr,
				lastRun,
			)
		case <-ticker.C:
		}
	}
}

func waitForTransportSessionTitle(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	wantTitle string,
) (compozycontract.SessionsResponse, compozycontract.SessionsResponse) {
	t.Helper()

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	path := "/api/sessions?workspace_id=" + url.QueryEscape(harness.WorkspaceID)

	var (
		httpCatalog compozycontract.SessionsResponse
		udsCatalog  compozycontract.SessionsResponse
		httpErr     error
		udsErr      error
	)
	for {
		httpCatalog = compozycontract.SessionsResponse{}
		httpErr = harness.HTTPJSON(waitCtx, http.MethodGet, path, nil, &httpCatalog)
		udsCatalog = compozycontract.SessionsResponse{}
		udsErr = harness.UDSJSON(waitCtx, http.MethodGet, path, nil, &udsCatalog)
		if httpErr == nil && udsErr == nil &&
			transportCatalogHasSingleTitle(httpCatalog, sessionID, wantTitle) &&
			transportCatalogHasSingleTitle(udsCatalog, sessionID, wantTitle) {
			return httpCatalog, udsCatalog
		}

		select {
		case <-waitCtx.Done():
			t.Fatalf(
				"automatic title %q for session %q timed out: %v; HTTP error=%v catalog=%#v; UDS error=%v catalog=%#v",
				wantTitle,
				sessionID,
				waitCtx.Err(),
				httpErr,
				httpCatalog,
				udsErr,
				udsCatalog,
			)
		case <-ticker.C:
		}
	}
}

func waitForTransportSessionActive(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	accepted compozycontract.SessionPayload,
) compozycontract.SessionPayload {
	t.Helper()
	active, err := harness.WaitForSessionActive(ctx, accepted.ID)
	if err != nil {
		t.Fatalf("WaitForSessionActive(%q) error = %v; accepted=%#v", accepted.ID, err, accepted)
	}
	return active
}

func waitForTransportDeadSession(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	sessionID string,
) {
	t.Helper()

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	path := transportHarnessSessionPath(t, harness, sessionID, "?include_health=true")
	var last compozycontract.SessionPayload
	var lastErr error
	for {
		var response compozycontract.SessionResponse
		if err := harness.UDSJSON(waitCtx, http.MethodGet, path, nil, &response); err == nil {
			last = response.Session
			if last.State == session.StateStopped &&
				last.Failure != nil && last.Failure.Kind == store.FailureProcess &&
				last.Health != nil && last.Health.Health == compozycontract.SessionHealthDead &&
				!last.Health.Attachable && !last.Health.EligibleForWake {
				return
			}
		} else {
			lastErr = err
		}

		select {
		case <-waitCtx.Done():
			t.Fatalf(
				"terminal session %q did not become dead and non-attachable: %v; last=%#v",
				sessionID,
				lastErr,
				last,
			)
		case <-ticker.C:
		}
	}
}

func assertTransportDeadSessionRejection(
	t *testing.T,
	client *http.Client,
	targetURL string,
	body []byte,
) {
	t.Helper()

	response := mustUnixRequest(t, client, http.MethodPost, targetURL, body, nil)
	payload := readAndCloseHTTPBody(t, response)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("POST %s status = %d, want %d; body=%s", targetURL, response.StatusCode, http.StatusConflict, payload)
	}
	var failure compozycontract.ErrorPayload
	if err := json.Unmarshal(payload, &failure); err != nil {
		t.Fatalf("json.Unmarshal(%s) error = %v; body=%s", targetURL, err, payload)
	}
	if !strings.Contains(failure.Error, "not attachable") {
		t.Fatalf("POST %s error = %q, want attachability context", targetURL, failure.Error)
	}
}

func transportCatalogHasSingleTitle(
	catalog compozycontract.SessionsResponse,
	sessionID string,
	wantTitle string,
) bool {
	return len(catalog.Sessions) == 1 &&
		catalog.Sessions[0].ID == sessionID &&
		catalog.Sessions[0].Name == wantTitle
}

func assertTransportCatalogTitle(
	t testing.TB,
	transport string,
	catalog compozycontract.SessionsResponse,
	sessionID string,
	wantTitle string,
) {
	t.Helper()

	if !transportCatalogHasSingleTitle(catalog, sessionID, wantTitle) {
		t.Fatalf(
			"%s session catalog = %#v, want exactly one session id=%q name=%q",
			transport,
			catalog.Sessions,
			sessionID,
			wantTitle,
		)
	}
}

func waitForTransportListLogs(
	t testing.TB,
	ctx context.Context,
	label string,
	wantTypes []string,
	fetch func(context.Context) ([]compozycontract.LogEventPayload, error),
) []compozycontract.LogEventPayload {
	t.Helper()

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	var (
		lastErr    error
		lastEvents []compozycontract.LogEventPayload
	)
	for {
		events, err := fetch(waitCtx)
		if err == nil {
			harnessEvents := filterHarnessListLogs(events)
			if slices.Equal(logEventTypes(harnessEvents), wantTypes) {
				return harnessEvents
			}
			lastEvents = harnessEvents
		} else {
			lastErr = err
		}

		select {
		case <-waitCtx.Done():
			t.Fatalf(
				"%s timed out: %v; last error=%v last harness events=%#v",
				label,
				waitCtx.Err(),
				lastErr,
				lastEvents,
			)
		case <-ticker.C:
		}
	}
}

func wantTransportObserveHarnessTypes() []string {
	// The shared turn pipeline records standing context even when it leaves an on-demand prompt unchanged.
	return []string{
		"harness.context_resolved",
		"harness.section_selected",
		"harness.context_resolved",
		"harness.augmenter_applied",
		"harness.augmenter_applied",
		"harness.augmenter_applied",
	}
}

func udsSSEContainsEvent(records []e2etest.SSEEvent, want string) bool {
	for _, record := range records {
		if record.Event == want {
			return true
		}
	}
	return false
}

func udsSessionEventsContainType(events []compozycontract.SessionEventPayload, want string) bool {
	for _, event := range events {
		var payload struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(event.Content, &payload); err == nil && payload.Type == want {
			return true
		}
	}
	return false
}

func filterHarnessListLogs(events []compozycontract.LogEventPayload) []compozycontract.LogEventPayload {
	filtered := make([]compozycontract.LogEventPayload, 0, len(events))
	for _, event := range events {
		if strings.HasPrefix(event.Type, "harness.") {
			filtered = append(filtered, event)
		}
	}
	return filtered
}

func logEventTypes(events []compozycontract.LogEventPayload) []string {
	types := make([]string, 0, len(events))
	for _, event := range events {
		types = append(types, event.Type)
	}
	return types
}

func joinTransportTranscript(messages []transcriptpkg.UIMessage) string {
	return transcriptpkg.JoinUIMessageText(messages)
}

func waitForTransportTranscriptText(
	t testing.TB,
	ctx context.Context,
	runtimeHarness *e2etest.RuntimeHarness,
	sessionID string,
	want ...string,
) {
	t.Helper()

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var (
		lastText string
		lastErr  error
	)
	for {
		page, err := runtimeHarness.SessionTranscript(waitCtx, sessionID)
		if err == nil {
			lastText = joinTransportTranscript(transcriptpkg.MessagesFromEntries(page.Entries))
			matched := true
			for _, expected := range want {
				if !strings.Contains(lastText, expected) {
					matched = false
					break
				}
			}
			if matched {
				return
			}
		} else {
			lastErr = err
		}

		select {
		case <-waitCtx.Done():
			t.Fatalf(
				"timed out waiting for session %q transcript text %q: %v; last error=%v transcript=%q",
				sessionID,
				want,
				waitCtx.Err(),
				lastErr,
				lastText,
			)
		case <-ticker.C:
		}
	}
}

func transportMockFixturePath(t testing.TB, name string) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "testutil", "acpmock", "testdata", name)
}

func writeTransportProviderOverrideConfig(
	t testing.TB,
	workspaceRoot string,
	providerName string,
	command string,
	includeProvider bool,
) {
	t.Helper()

	configDir := filepath.Join(workspaceRoot, compozyconfig.DirName)
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", configDir, err)
	}

	var builder strings.Builder
	if includeProvider {
		builder.WriteString("[providers." + providerName + "]\n")
		builder.WriteString(`command = "`)
		builder.WriteString(escapeTransportConfigString(command))
		builder.WriteString("\"\n")
		builder.WriteString("[providers." + providerName + ".models]\n")
		builder.WriteString(`default = "transport-override-model"` + "\n")
		builder.WriteString("[[providers." + providerName + ".credential_slots]]\n")
		builder.WriteString(`name = "api_key"` + "\n")
		builder.WriteString(`target_env = "TRANSPORT_OVERRIDE_API_KEY"` + "\n")
		builder.WriteString(`secret_ref = "env:TRANSPORT_OVERRIDE_API_KEY"` + "\n")
		builder.WriteString(`kind = "api_key"` + "\n")
		builder.WriteString(`required = false` + "\n")
	}

	configPath := filepath.Join(configDir, compozyconfig.ConfigName)
	if err := os.WriteFile(configPath, []byte(builder.String()), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", configPath, err)
	}
}

func escapeTransportConfigString(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return replacer.Replace(strings.TrimSpace(value))
}

func transportDoctorItem(
	t testing.TB,
	payload compozycontract.DoctorPayload,
	id string,
) compozycontract.DiagnosticItem {
	t.Helper()
	for _, item := range payload.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("doctor items = %#v, want %q", payload.Items, id)
	return compozycontract.DiagnosticItem{}
}

func transportPositiveNumber(value any) bool {
	number, ok := value.(float64)
	return ok && number > 0
}

// Invariant IT-040: navigation has identical structured results on HTTP, UDS,
// CLI and native tools, with bounded search and a canonical workspace binder.
func TestUDSTransportSessionNavigationMatchesAllPublicSurfaces(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should navigate older history with four-surface parity and workspace denial", func(t *testing.T) {
		t.Parallel()
		fixture := writeTransportNavigationFixture(t)
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{{
			FixturePath: fixture, FixtureAgent: "navigation-runner", AgentName: "navigation-runner",
		}}})
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		created, err := h.CreateSession(
			ctx,
			compozycontract.CreateSessionRequest{AgentName: "navigation-runner", WorkspacePath: h.WorkspaceRoot},
		)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 105 {
			if _, err := h.PromptSession(ctx, created.ID, fmt.Sprintf("question %03d", i)); err != nil {
				t.Fatalf("prompt %d: %v", i, err)
			}
		}
		for _, suffix := range []string{
			"search?q=question&limit=2", "search?q=question&limit=2&match=words", "outline",
		} {
			path := transportHarnessSessionPath(t, h, created.ID, "/transcript/"+suffix)
			var httpValue, udsValue any
			if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &httpValue); err != nil {
				t.Fatal(err)
			}
			if err := h.UDSJSON(ctx, http.MethodGet, path, nil, &udsValue); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(httpValue, udsValue) {
				t.Fatalf("HTTP/UDS navigation mismatch: %#v / %#v", httpValue, udsValue)
			}
			var cliValue any
			args := []string{"session", "outline", created.ID, "-o", "json"}
			nativeID := "compozy__session_outline"
			input := map[string]any{"workspace": created.WorkspaceID, "session_id": created.ID}
			if strings.HasPrefix(suffix, "search") {
				args = []string{"session", "search", created.ID, "question", "--limit", "2", "-o", "json"}
				nativeID = "compozy__session_search"
				input["q"], input["limit"] = "question", 2
				if strings.HasSuffix(suffix, "match=words") {
					args, input["match"] = append(args, "--match", "words"), "words"
				}
			}
			if err := h.CLI.RunJSON(ctx, &cliValue, args...); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(httpValue, cliValue) {
				t.Fatalf("CLI navigation mismatch: %#v / %#v", httpValue, cliValue)
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			var native compozycontract.ToolInvokeResponse
			if err := h.CLI.RunJSON(
				ctx,
				&native,
				"tool",
				"invoke",
				nativeID,
				"--input",
				string(raw),
				"-o",
				"json",
			); err != nil {
				t.Fatal(err)
			}
			var nativeValue any
			if err := json.Unmarshal(native.Result.Structured, &nativeValue); err != nil {
				t.Fatalf("native decode: %v result=%+v", err, native)
			}
			if !reflect.DeepEqual(httpValue, nativeValue) {
				t.Fatalf("native navigation mismatch: %#v / %#v", httpValue, nativeValue)
			}
		}
		var search compozycontract.SessionTranscriptSearchResponse
		if err := h.CLI.RunJSON(
			ctx,
			&search,
			"session",
			"search",
			created.ID,
			"question 000",
			"-o",
			"json",
		); err != nil {
			t.Fatal(err)
		}
		if len(search.Matches) != 1 || search.Truncated || search.Matches[0].Snippet != "question 000" {
			t.Fatalf("older history search = %#v", search)
		}
		if search.Matches[0].PartIndex == nil || *search.Matches[0].PartIndex != 0 ||
			search.Matches[0].Field != "text" {
			t.Fatalf("older history match source = %#v", search.Matches[0])
		}
		var outline compozycontract.SessionTranscriptOutlineResponse
		if err := h.CLI.RunJSON(ctx, &outline, "session", "outline", created.ID, "-o", "json"); err != nil {
			t.Fatal(err)
		}
		if len(outline.Entries) != 105 || outline.Entries[0].Preview != "question 000" ||
			outline.Entries[104].ReplyPreview != "reply 104" {
			t.Fatalf("full outline = %#v", outline)
		}
		assertTransportNavigationBoundaries(t, ctx, h, created)
		assertTransportSearchAcrossSessions(t, ctx, h, created)
	})
}

// assertTransportSearchAcrossSessions compares the sessions, and not the complete answers, because the
// score of a message changes with its age.
func assertTransportSearchAcrossSessions(
	t *testing.T,
	ctx context.Context,
	h *e2etest.RuntimeHarness,
	created compozycontract.SessionPayload,
) {
	t.Helper()
	other, err := h.CreateSession(
		ctx,
		compozycontract.CreateSessionRequest{AgentName: "navigation-runner", WorkspacePath: h.WorkspaceRoot},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.PromptSession(ctx, other.ID, "question 000"); err != nil {
		t.Fatal(err)
	}
	// A session is in one group: by its title when the title matches, or by its messages.
	counts := func(response *compozycontract.SessionSearchResponse) map[string]int {
		found := make(map[string]int)
		for index := range response.Sessions {
			if row := &response.Sessions[index]; row.Match != nil {
				found[row.Session.ID] = row.MatchCount
			}
		}
		for index := range response.Messages {
			found[response.Messages[index].Session.ID] = response.Messages[index].MatchCount
		}
		return found
	}
	want := map[string]int{created.ID: 105, other.ID: 1}
	path := "/api/sessions/search?q=question&workspace_id=" + url.QueryEscape(created.WorkspaceID)
	testutil.Eventually(t, "every message in the text index", 30*time.Second, func() bool {
		var response compozycontract.SessionSearchResponse
		err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &response)
		return err == nil && response.Index.State == compozycontract.SessionSearchIndexReady &&
			maps.Equal(counts(&response), want)
	})
	var overUDS, overCLI compozycontract.SessionSearchResponse
	if err := h.UDSJSON(ctx, http.MethodGet, path, nil, &overUDS); err != nil {
		t.Fatal(err)
	}
	if err := h.CLI.RunJSON(
		ctx, &overCLI, "session", "search", "--all", "question", "--workspace", created.WorkspaceID, "-o", "json",
	); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(counts(&overUDS), want) || !maps.Equal(counts(&overCLI), want) {
		t.Fatalf("UDS = %v, CLI = %v, want %v", counts(&overUDS), counts(&overCLI), want)
	}

	previewPath := "/api/sessions/search/preview?q=question&from=me&session_id=" + url.QueryEscape(created.ID)
	var first compozycontract.SessionSearchPreviewResponse
	if err := h.HTTPJSON(ctx, http.MethodGet, previewPath, nil, &first); err != nil {
		t.Fatal(err)
	}
	if len(first.Matches) != 50 || first.MatchOffset != 0 || first.MatchCount != 105 {
		t.Fatalf("preview = %d matches at %d of %d", len(first.Matches), first.MatchOffset, first.MatchCount)
	}
	previewPath += "&sequence=" + strconv.FormatInt(first.Matches[49].Sequence, 10)
	var next, nextOverUDS compozycontract.SessionSearchPreviewResponse
	if err := h.HTTPJSON(ctx, http.MethodGet, previewPath, nil, &next); err != nil {
		t.Fatal(err)
	}
	if err := h.UDSJSON(ctx, http.MethodGet, previewPath, nil, &nextOverUDS); err != nil {
		t.Fatal(err)
	}
	if next.MatchOffset != 24 || !reflect.DeepEqual(next, nextOverUDS) {
		t.Fatalf("next preview over HTTP = %+v, over UDS = %+v", next, nextOverUDS)
	}

	input, err := json.Marshal(map[string]any{"q": "question", "workspace": created.WorkspaceID})
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(caller string) map[string]int {
		t.Helper()
		var invoked compozycontract.ToolInvokeResponse
		if err := h.UDSJSON(
			ctx, http.MethodPost, "/api/tools/compozy__session_search_all/invoke",
			compozycontract.ToolInvokeRequest{SessionID: caller, WorkspaceID: created.WorkspaceID, Input: input},
			&invoked,
		); err != nil {
			t.Fatal(err)
		}
		var response compozycontract.SessionSearchToolResponse
		if err := json.Unmarshal(invoked.Result.Structured, &response); err != nil {
			t.Fatalf("decode tool result: %v, result = %+v", err, invoked)
		}
		found := make(map[string]int)
		for index := range response.Sessions {
			if row := &response.Sessions[index]; row.Match != nil {
				found[row.SessionID] = row.MatchCount
			}
		}
		for index := range response.Messages {
			found[response.Messages[index].SessionID] = response.Messages[index].MatchCount
		}
		return found
	}
	if got := invoke(""); !maps.Equal(got, want) {
		t.Fatalf("tool sessions = %v, want %v", got, want)
	}
	if got := invoke(created.ID); !maps.Equal(got, map[string]int{other.ID: 1}) {
		t.Fatalf("tool sessions for the caller = %v, want only the other session", got)
	}

	// The index belongs to the operator: an agent neither reads its totals nor starts a build.
	agent := map[string]string{
		agentidentity.HeaderSessionID: created.ID, agentidentity.HeaderAgent: created.AgentName,
	}
	for _, denied := range []struct{ method, path string }{
		{http.MethodGet, "/api/sessions/search/index"},
		{http.MethodPost, "/api/sessions/search/index/rebuild"},
	} {
		response := mustUnixRequest(t, h.UDSClient, denied.method, h.UDSURL(denied.path), nil, agent)
		var refusal compozycontract.ErrorPayload
		err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&refusal)
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil || response.StatusCode != http.StatusForbidden || refusal.Code != "agent_scope_denied" {
			t.Fatalf("%s %s = %d %+v, error = %v, want agent_scope_denied",
				denied.method, denied.path, response.StatusCode, refusal, err)
		}
	}
}

func writeTransportNavigationFixture(t *testing.T) string {
	t.Helper()
	turns := make([]map[string]any, 0, 105)
	for i := range 105 {
		turns = append(turns, map[string]any{
			"name":  fmt.Sprintf("navigation-%03d", i),
			"match": map[string]any{"turn_source": "user", "user_text": fmt.Sprintf("question %03d", i)},
			"steps": []map[string]any{{"kind": "assistant", "text": fmt.Sprintf("reply %03d", i)}},
		})
	}
	fixture := map[string]any{"version": 2, "agents": []map[string]any{
		{
			"name":        "navigation-runner",
			"provider":    "claude",
			"permissions": "approve-all",
			"prompt":      "Answer navigation fixtures.",
			"turns":       turns,
		},
	}}
	raw, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "navigation.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertTransportNavigationBoundaries(
	t *testing.T,
	ctx context.Context,
	h *e2etest.RuntimeHarness,
	created compozycontract.SessionPayload,
) {
	t.Helper()
	var other compozycontract.WorkspaceResponse
	if err := h.UDSJSON(
		ctx,
		http.MethodPost,
		"/api/workspaces",
		compozycontract.CreateWorkspaceRequest{RootDir: t.TempDir(), Name: "navigation-other"},
		&other,
	); err != nil {
		t.Fatal(err)
	}
	for _, transport := range []struct {
		client *http.Client
		url    func(string) string
	}{{h.HTTPClient, h.HTTPURL}, {h.UDSClient, h.UDSURL}} {
		for _, tc := range []struct {
			path   string
			status int
		}{
			{transportHarnessSessionPath(t, h, created.ID, "/transcript/search?q=x&limit=1001"), http.StatusBadRequest},
			{transportHarnessSessionPath(t, h, created.ID, "/transcript/search?q="), http.StatusBadRequest},
			{"/api/workspaces/" + other.Workspace.ID + "/sessions/" + created.ID + "/transcript/search?q=question", http.StatusNotFound},
			{"/api/workspaces/" + other.Workspace.ID + "/sessions/" + created.ID + "/transcript/outline", http.StatusNotFound},
		} {
			resp := mustUnixRequest(t, transport.client, http.MethodGet, transport.url(tc.path), nil, nil)
			body := readAndCloseHTTPBody(t, resp)
			if resp.StatusCode != tc.status || !strings.Contains(string(body), "error") {
				t.Fatalf("boundary %s = %d %s", tc.path, resp.StatusCode, body)
			}
		}
	}
	for _, nativeID := range []string{"compozy__session_search", "compozy__session_outline"} {
		input := map[string]any{"workspace": other.Workspace.ID, "session_id": created.ID}
		if strings.HasSuffix(nativeID, "search") {
			input["q"] = "question"
		}
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		stdout, stderr, err := h.CLI.Run(ctx, "tool", "invoke", nativeID, "--input", string(raw), "-o", "json")
		if err == nil {
			t.Fatalf("foreign workspace tool succeeded: %s %s", stdout, stderr)
		}
		if strings.Contains(stdout, "question 000") || strings.Contains(stdout, "reply 000") {
			t.Fatalf("foreign workspace leaked history: %s", stdout)
		}
	}
}

// Invariant: the session trace has the same body on HTTP, UDS, CLI and the native tool, and a
// session that the caller cannot read has the same answer as a missing one.
func TestUDSTransportSessionTraceMatchesAllPublicSurfaces(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should return one trace on four surfaces and hide other sessions [IT-010 IT-012]", func(t *testing.T) {
		t.Parallel()
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{{
			FixturePath: writeTransportTraceFixture(t), FixtureAgent: "trace-runner", AgentName: "trace-runner",
		}}})
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		created, err := h.CreateSession(
			ctx, compozycontract.CreateSessionRequest{AgentName: "trace-runner", WorkspacePath: h.WorkspaceRoot},
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.PromptSession(ctx, created.ID, "run the tools"); err != nil {
			t.Fatal(err)
		}

		path := transportHarnessSessionPath(t, h, created.ID, "/trace")
		var page compozycontract.SessionTraceResponse
		if err := h.HTTPJSON(ctx, http.MethodGet, path+"?limit=50", nil, &page); err != nil {
			t.Fatal(err)
		}
		if page.SessionID != created.ID || len(page.Turns) != 1 || page.Turns[0].EndedAt == nil {
			t.Fatalf("trace = %+v, want one finished turn", page)
		}
		statuses := make(map[string]transcriptpkg.TraceStatus)
		for _, call := range page.Turns[0].Calls {
			statuses[call.ID] = call.Status
		}
		wantStatuses := map[string]transcriptpkg.TraceStatus{
			"trace-edit": transcriptpkg.TraceStatusDone, "trace-run": transcriptpkg.TraceStatusFailed,
			"trace-read": transcriptpkg.TraceStatusDone,
		}
		if !reflect.DeepEqual(statuses, wantStatuses) {
			t.Fatalf("call states = %v, want %v", statuses, wantStatuses)
		}

		var httpValue, udsValue, cliValue, nativeValue any
		if err := h.HTTPJSON(ctx, http.MethodGet, path+"?limit=50", nil, &httpValue); err != nil {
			t.Fatal(err)
		}
		if err := h.UDSJSON(ctx, http.MethodGet, path+"?limit=50", nil, &udsValue); err != nil {
			t.Fatal(err)
		}
		if err := h.CLI.RunJSON(
			ctx, &cliValue, "session", "trace", created.ID, "--limit", "50", "-o", "json",
		); err != nil {
			t.Fatal(err)
		}
		input, err := json.Marshal(map[string]any{
			"workspace": created.WorkspaceID, "session_id": created.ID, "limit": 50,
		})
		if err != nil {
			t.Fatal(err)
		}
		var native compozycontract.ToolInvokeResponse
		if err := h.CLI.RunJSON(
			ctx, &native, "tool", "invoke", "compozy__session_trace", "--input", string(input), "-o", "json",
		); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(native.Result.Structured, &nativeValue); err != nil {
			t.Fatalf("native decode: %v result=%+v", err, native)
		}
		for surface, value := range map[string]any{"UDS": udsValue, "CLI": cliValue, "native": nativeValue} {
			if !reflect.DeepEqual(value, httpValue) {
				t.Fatalf("%s trace = %#v, want the HTTP body %#v", surface, value, httpValue)
			}
		}
		assertTransportTraceBoundaries(t, ctx, h, created)
	})
}

func writeTransportTraceFixture(t *testing.T) string {
	t.Helper()
	tool := func(id, title, kind, status string, input map[string]any) map[string]any {
		return map[string]any{
			"kind": "tool_call", "tool_call_id": id, "title": title, "tool_kind": kind, "status": status,
			"raw_input": input, "content_text": "output of " + id,
		}
	}
	raw, err := json.Marshal(map[string]any{"version": 2, "agents": []map[string]any{{
		"name": "trace-runner", "provider": "claude", "permissions": "approve-all", "prompt": "Run the tools.",
		"turns": []map[string]any{{
			"name":  "trace",
			"match": map[string]any{"turn_source": "user", "user_text": "run the tools"},
			"steps": []map[string]any{
				tool("trace-edit", "Edit", "edit", "completed", map[string]any{"file_path": "src/a.go"}),
				tool("trace-run", "Bash", "execute", "failed", map[string]any{"command": "go test ./..."}),
				tool("trace-read", "Read", "read", "completed", map[string]any{"file_path": "src/b.go"}),
				{"kind": "assistant", "text": "The tools ran."},
			},
		}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "trace.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertTransportTraceBoundaries(
	t *testing.T,
	ctx context.Context,
	h *e2etest.RuntimeHarness,
	created compozycontract.SessionPayload,
) {
	t.Helper()
	var other compozycontract.WorkspaceResponse
	if err := h.UDSJSON(
		ctx, http.MethodPost, "/api/workspaces",
		compozycontract.CreateWorkspaceRequest{RootDir: t.TempDir(), Name: "trace-other"}, &other,
	); err != nil {
		t.Fatal(err)
	}
	if err := h.UDSJSON(
		ctx, http.MethodPost, "/api/profiles", compozycontract.CreateProfileRequest{Name: "trace-other"}, nil,
	); err != nil {
		t.Fatal(err)
	}
	path := transportHarnessSessionPath(t, h, created.ID, "/trace")
	assertRefused := func(target string, status int, want compozycontract.ErrorPayload) {
		t.Helper()
		for _, transport := range []struct {
			client *http.Client
			url    string
		}{{h.HTTPClient, h.HTTPURL(target)}, {h.UDSClient, h.UDSURL(target)}} {
			resp := mustUnixRequest(t, transport.client, http.MethodGet, transport.url, nil, nil)
			body := readAndCloseHTTPBody(t, resp)
			var payload compozycontract.ErrorPayload
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("decode %s: %v body=%s", target, err, body)
			}
			if resp.StatusCode != status || payload.Code != want.Code || payload.Field != want.Field ||
				payload.Error == "" {
				t.Fatalf("GET %s = %d %s, want %d %+v", target, resp.StatusCode, body, status, want)
			}
		}
	}
	missing := compozycontract.ErrorPayload{Code: "session_not_found"}
	assertRefused(path+"?limit=1001", http.StatusBadRequest,
		compozycontract.ErrorPayload{Code: "invalid_input", Field: "limit"})
	assertRefused("/api/workspaces/"+other.Workspace.ID+"/sessions/"+created.ID+"/trace", http.StatusNotFound, missing)
	assertRefused(path+"?profile=trace-other", http.StatusNotFound, missing)

	invoke := func(workspaceID string) {
		t.Helper()
		input, err := json.Marshal(map[string]any{"workspace": workspaceID, "session_id": created.ID})
		if err != nil {
			t.Fatal(err)
		}
		stdout, stderr, err := h.CLI.Run(
			ctx, "tool", "invoke", "compozy__session_trace", "--input", string(input), "-o", "json",
		)
		if err == nil || strings.Contains(stdout, "trace-edit") {
			t.Fatalf("native trace for workspace %s = %v %s %s, want a refusal", workspaceID, err, stdout, stderr)
		}
	}
	invoke(other.Workspace.ID)

	if err := h.StopSession(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	deletePath := transportHarnessSessionPath(t, h, created.ID, "")
	if err := h.UDSJSON(ctx, http.MethodDelete, deletePath, nil, nil); err != nil {
		t.Fatal(err)
	}
	assertRefused(path, http.StatusNotFound, missing)
	invoke(created.WorkspaceID)
	stdout, _, err := h.CLI.Run(ctx, "session", "trace", created.ID, "-o", "json")
	if err == nil || strings.Contains(stdout, "trace-edit") {
		t.Fatalf("CLI trace of a deleted session = %v %s, want a refusal", err, stdout)
	}
}

// Compare the JSON fields to distinguish an absent label field from an empty or null value.
func assertTransportSessionRows(
	t *testing.T, transport string, listBody, rowBody []byte, want []string,
) {
	t.Helper()
	type response struct {
		Sessions []map[string]any `json:"sessions"`
		Missing  []string         `json:"missing"`
	}
	var list, rows response
	if err := json.Unmarshal(listBody, &list); err != nil {
		t.Fatalf("%s decode catalog: %v", transport, err)
	}
	if err := json.Unmarshal(rowBody, &rows); err != nil {
		t.Fatalf("%s decode rows: %v", transport, err)
	}
	if !slices.Equal(rows.Missing, []string{"absent"}) || len(rows.Sessions) != len(want) {
		t.Fatalf("%s row count = %d, missing = %v", transport, len(rows.Sessions), rows.Missing)
	}
	byID := make(map[string]map[string]any, len(list.Sessions))
	for _, row := range list.Sessions {
		id, ok := row["id"].(string)
		if !ok || id == "" {
			t.Fatalf("%s catalog row has no session ID", transport)
		}
		for _, field := range []string{"label_root_id", "label_revision", "session_labels", "label_sort_key", "label_last_activity_at"} {
			delete(row, field)
		}
		byID[id] = row
	}
	for index, id := range want {
		expected := byID[id]
		if expected == nil || !reflect.DeepEqual(rows.Sessions[index], expected) {
			t.Fatalf("%s row %s = %#v, want catalog fields %#v", transport, id, rows.Sessions[index], expected)
		}
	}
}

// Stop the test sessions before the two reads so supervision cannot change a field between requests.
func seedTransportSessionRows(t *testing.T, h *e2etest.RuntimeHarness) []string {
	t.Helper()
	var ids []string
	for _, name := range []string{"Parent", "Child"} {
		input := compozycontract.CreateSessionRequest{
			AgentName: transportUDSAutomationAgent, WorkspacePath: h.WorkspaceRoot, Name: name,
		}
		if len(ids) > 0 {
			input.ParentSessionID = ids[0]
		}
		created, err := h.CreateSession(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		waitForTransportSessionActive(t, t.Context(), h, created)
		ids = append(ids, created.ID)
	}
	slices.Reverse(ids)
	for _, id := range ids {
		if err := h.StopSession(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	return ids
}

func TestUDSTransportAppTokenLifecycleMatchesHTTP(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run(
		"Should manage one durable credential through both transports and enforce browser boundaries [IT-001 IT-002 IT-009]",
		func(t *testing.T) {
			t.Parallel()
			harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				MockAgents: []e2etest.MockAgentSpec{{
					FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
					FixtureAgent: "automation-runner", AgentName: transportUDSAutomationAgent,
				}},
			})
			clients, err := harness.TransportClients()
			if err != nil {
				t.Fatalf("TransportClients() error = %v", err)
			}
			request := func(uds bool, method, path, body string, headers map[string]string, status int) []byte {
				t.Helper()
				client, target := clients.HTTPClient, harness.HTTPURL(path)
				if uds {
					client, target = clients.UDSClient, harness.UDSURL(path)
				}
				response := mustUnixRequest(t, client, method, target, []byte(body), headers)
				payload := readAndCloseHTTPBody(t, response)
				if response.StatusCode != status {
					t.Fatalf("UDS=%t %s %s = %d/%s, want %d", uds, method, path, response.StatusCode, payload, status)
				}
				return payload
			}
			decodeError := func(body []byte, code string) {
				t.Helper()
				var payload compozycontract.ErrorPayload
				if err := json.Unmarshal(body, &payload); err != nil {
					t.Fatalf("decode error response: %v; body=%s", err, body)
				}
				if payload.Code != code || payload.Error == "" {
					t.Fatalf("error payload = %#v, want %s with message", payload, code)
				}
			}
			committed, err := os.ReadFile("../../../openapi/compozy.json")
			if err != nil {
				t.Fatal(err)
			}
			for _, uds := range []bool{false, true} {
				if body := request(
					uds,
					http.MethodGet,
					"/api/openapi.json",
					"",
					nil,
					http.StatusOK,
				); !bytes.Equal(
					body,
					committed,
				) {
					t.Fatalf("UDS=%t runtime OpenAPI differs from committed contract", uds)
				}
			}
			created := request(true, http.MethodPost, "/api/app-tokens",
				`{"name":"Transport browser","origins":["http://localhost:3000"]}`, nil, http.StatusCreated)
			var issued compozycontract.AppTokenIssuedResponse
			if err := json.Unmarshal(created, &issued); err != nil {
				t.Fatalf("decode issued token: %v", err)
			}
			if !strings.HasPrefix(issued.Token, "cpz_app_") || !strings.HasPrefix(issued.AppToken.ID, "apt_") ||
				issued.AppToken.Name != "Transport browser" || issued.AppToken.LastUsedAt != nil {
				t.Fatalf("issued token = %#v", issued.AppToken)
			}
			path := "/api/app-tokens/" + issued.AppToken.ID
			listed := request(false, http.MethodGet, "/api/app-tokens", "", nil, http.StatusOK)
			udsListed := request(true, http.MethodGet, "/api/app-tokens", "", nil, http.StatusOK)
			if !jsonEqual(listed, udsListed) {
				t.Fatalf("app token lists differ: HTTP=%s UDS=%s", listed, udsListed)
			}
			var tokens compozycontract.AppTokensResponse
			if err := json.Unmarshal(listed, &tokens); err != nil {
				t.Fatalf("decode listed tokens: %v", err)
			}
			if len(tokens.AppTokens) != 1 || tokens.AppTokens[0].ID != issued.AppToken.ID ||
				bytes.Contains(listed, []byte("cpz_app_")) {
				t.Fatalf("listed tokens = %s, want one secret-free credential", listed)
			}
			browserHeaders := map[string]string{
				"Origin":        "http://localhost:3000",
				"Authorization": "Bearer " + issued.Token,
			}
			preflight := mustUnixRequest(
				t,
				clients.HTTPClient,
				http.MethodOptions,
				harness.HTTPURL("/api/sessions"),
				nil,
				map[string]string{"Origin": browserHeaders["Origin"], "Access-Control-Request-Method": http.MethodGet},
			)
			preflightBody := readAndCloseHTTPBody(t, preflight)
			if preflight.StatusCode != http.StatusNoContent || len(preflightBody) != 0 ||
				preflight.Header.Get("Access-Control-Allow-Origin") != browserHeaders["Origin"] ||
				preflight.Header.Get("Access-Control-Allow-Credentials") != "" {
				t.Fatalf("preflight = %d/%s headers=%v", preflight.StatusCode, preflightBody, preflight.Header)
			}
			listPath := "/api/sessions?workspace_id=" + url.QueryEscape(harness.WorkspaceID)
			localBody := request(false, http.MethodGet, listPath, "", nil, http.StatusOK)
			ownOriginBody := request(
				false,
				http.MethodGet,
				listPath,
				"",
				map[string]string{"Origin": harness.HTTPBaseURL},
				http.StatusOK,
			)
			browserBody := request(false, http.MethodGet, listPath, "", browserHeaders, http.StatusOK)
			request(false, http.MethodGet, "/api/status/identity", "", browserHeaders, http.StatusOK)
			if !bytes.Equal(localBody, ownOriginBody) || !bytes.Equal(localBody, browserBody) {
				t.Fatalf("session reads differ across local, own-origin and app-token requests")
			}
			rowsPath := "/api/sessions/rows?workspace_id=" + url.QueryEscape(harness.WorkspaceID)
			for _, uds := range []bool{false, true} {
				decodeError(
					request(uds, http.MethodGet, rowsPath, "", nil, http.StatusBadRequest),
					"session_ids_required",
				)
				decodeError(request(uds, http.MethodGet, rowsPath+strings.Repeat("&session_id=s", 101),
					"", nil, http.StatusBadRequest), "session_ids_limit")
			}
			var rows compozycontract.SessionRowsResponse
			body := request(false, http.MethodGet, rowsPath+"&session_id=absent", "", browserHeaders, http.StatusOK)
			if err := json.Unmarshal(body, &rows); err != nil || rows.Sessions == nil || len(rows.Sessions) != 0 ||
				!slices.Equal(rows.Missing, []string{"absent"}) {
				t.Fatalf("app token session rows = %s, error = %v", body, err)
			}
			ids := seedTransportSessionRows(t, harness)
			selection := "&session_id=" + url.QueryEscape(ids[0]) + "&session_id=absent&session_id=" +
				url.QueryEscape(ids[1]) + "&session_id=" + url.QueryEscape(ids[0])
			for _, reader := range []struct {
				name    string
				uds     bool
				headers map[string]string
			}{
				{"HTTP", false, nil}, {"UDS", true, nil}, {"restricted app token", false, browserHeaders},
			} {
				for _, endpoint := range []struct {
					rows  string
					flags string
				}{
					{rowsPath, ""},
					{"/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/sessions/rows?include_capabilities=false", "&include_capabilities=false"},
				} {
					counted := request(
						reader.uds,
						http.MethodGet,
						listPath+"&include_labels=true"+endpoint.flags,
						"",
						reader.headers,
						http.StatusOK,
					)
					selected := request(
						reader.uds,
						http.MethodGet,
						endpoint.rows+selection,
						"",
						reader.headers,
						http.StatusOK,
					)
					assertTransportSessionRows(t, reader.name, counted, selected, ids)
				}
			}
			blocked := maps.Clone(browserHeaders)
			blocked["Origin"] = "https://other.example.com"
			decodeError(
				request(false, http.MethodGet, rowsPath+selection, "", blocked, http.StatusForbidden),
				"app_origin_not_allowed",
			)
			// Existing local privileges remain unchanged, including mutations and vault reads.
			resolveBody, err := json.Marshal(compozycontract.ResolveWorkspaceRequest{Path: harness.WorkspaceRoot})
			if err != nil {
				t.Fatal(err)
			}
			request(false, http.MethodPost, "/api/workspaces/resolve", string(resolveBody), nil, http.StatusOK)
			request(false, http.MethodGet, "/api/vault/secrets", "", nil, http.StatusOK)
			ownHeaders := map[string]string{"Origin": harness.HTTPBaseURL}
			for _, test := range []struct{ method, path, body string }{
				{http.MethodPost, "/api/sessions", `{}`},
				{http.MethodPatch, "/api/settings/general", `{}`},
			} {
				local := request(false, test.method, test.path, test.body, nil, http.StatusBadRequest)
				own := request(false, test.method, test.path, test.body, ownHeaders, http.StatusBadRequest)
				if !jsonEqual(local, own) {
					t.Fatalf(
						"own-origin %s %s differs from tokenless local: %s / %s",
						test.method,
						test.path,
						local,
						own,
					)
				}
			}
			settingsPath := "/api/settings/general"
			terminalsPath := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) + "/terminals"
			settingsSampleStart := time.Now()
			settingsBefore := request(false, http.MethodGet, settingsPath, "", nil, http.StatusOK)
			terminalsBefore := request(false, http.MethodGet, terminalsPath, "", nil, http.StatusOK)
			for _, test := range []struct{ method, path, body string }{
				{http.MethodPost, terminalsPath + "/exec", `{"command":"echo forbidden"}`},
				{http.MethodPatch, settingsPath, `{"config":{"limits":{"max_concurrent_agents":99}}}`},
				{http.MethodPost, "/api/tools/compozy__session_list/invoke", `{}`},
				{http.MethodPost, "/api/extensions", `{"source":"forbidden"}`},
				{http.MethodGet, "/api/agent/context", ``},
			} {
				decodeError(
					request(false, test.method, test.path, test.body, browserHeaders, http.StatusForbidden),
					"app_token_route_forbidden",
				)
			}
			settingsAfter := request(false, http.MethodGet, settingsPath, "", nil, http.StatusOK)
			var beforeSettings, afterSettings compozycontract.SettingsGeneralResponse
			if err := json.Unmarshal(settingsBefore, &beforeSettings); err != nil {
				t.Fatalf("decode settings before denied mutation: %v", err)
			}
			if err := json.Unmarshal(settingsAfter, &afterSettings); err != nil {
				t.Fatalf("decode settings after denied mutation: %v", err)
			}
			// A denied mutation preserves settings while the daemon's uptime keeps advancing.
			assertAndNormalizeSettingsReadParityVolatileFields(
				t, &beforeSettings, &afterSettings, time.Since(settingsSampleStart),
			)
			if !reflect.DeepEqual(beforeSettings, afterSettings) {
				t.Fatal("denied app mutation changed settings")
			}
			if after := request(
				false,
				http.MethodGet,
				terminalsPath,
				"",
				nil,
				http.StatusOK,
			); !jsonEqual(
				terminalsBefore,
				after,
			) {
				t.Fatal("denied app mutation created a terminal")
			}
			decodeError(request(
				false,
				http.MethodOptions,
				"/api/sessions",
				"",
				map[string]string{
					"Origin":                        "http://localhost:4000",
					"Access-Control-Request-Method": http.MethodGet,
				},
				http.StatusForbidden,
			), "app_origin_not_allowed")
			for _, endpoint := range []string{"/api/status", "/api/app-tokens", "/api/vault/secrets", "/api/migration-notices", "/api/agent/me", "/api/fs/browse"} {
				decodeError(
					request(false, http.MethodGet, endpoint, "", browserHeaders, http.StatusForbidden),
					"app_token_route_forbidden",
				)
			}
			decodeError(request(false, http.MethodPost, "/api/app-tokens",
				`{"name":"Forbidden"}`, browserHeaders, http.StatusForbidden), "app_token_route_forbidden")
			var udsUpdate compozycontract.AppTokenResponse
			if err := json.Unmarshal(request(true, http.MethodPatch, path,
				`{"name":"UDS browser"}`, nil, http.StatusOK), &udsUpdate); err != nil {
				t.Fatal(err)
			}
			if udsUpdate.AppToken.Name != "UDS browser" ||
				!slices.Equal(udsUpdate.AppToken.Origins, []string{"http://localhost:3000"}) {
				t.Fatalf("UDS app-token patch = %#v, want renamed token and preserved origins", udsUpdate.AppToken)
			}
			updated := request(false, http.MethodPatch, path,
				`{"name":"Updated browser","origins":["https://dash.example.com"]}`, nil, http.StatusOK)
			var update compozycontract.AppTokenResponse
			if err := json.Unmarshal(updated, &update); err != nil {
				t.Fatalf("decode updated token: %v", err)
			}
			if update.AppToken.Name != "Updated browser" ||
				!slices.Equal(update.AppToken.Origins, []string{"https://dash.example.com"}) ||
				update.AppToken.LastUsedAt == nil {
				t.Fatalf(
					"updated token = %#v, want origin replacement and successful-read attribution",
					update.AppToken,
				)
			}
			decodeError(
				request(false, http.MethodGet, "/api/sessions", "", browserHeaders, http.StatusForbidden),
				"app_origin_not_allowed",
			)
			decodeError(
				request(false, http.MethodOptions, "/api/sessions", "", browserHeaders, http.StatusForbidden),
				"app_origin_not_allowed",
			)
			newPreflight := request(
				false,
				http.MethodOptions,
				"/api/sessions",
				"",
				map[string]string{
					"Origin":                        "https://dash.example.com",
					"Access-Control-Request-Method": http.MethodGet,
				},
				http.StatusNoContent,
			)
			if len(newPreflight) != 0 {
				t.Fatalf("new-origin preflight body = %s, want empty", newPreflight)
			}
			for _, uds := range []bool{false, true} {
				decodeError(
					request(uds, http.MethodGet, "/api/app-tokens?state=expired", "", nil, http.StatusBadRequest),
					"app_token_state_invalid",
				)
			}
			revoked := request(true, http.MethodDelete, path, "", nil, http.StatusOK)
			var result compozycontract.AppTokenRevokeResponse
			if err := json.Unmarshal(revoked, &result); err != nil {
				t.Fatalf("decode revoked token: %v", err)
			}
			if !result.Changed || result.AppToken.RevokedAt == nil || result.AppToken.ID != issued.AppToken.ID {
				t.Fatalf("revoked response = %#v", result)
			}
			for _, uds := range []bool{false, true} {
				decodeError(
					request(uds, http.MethodPatch, path, `{"name":"Revoked update"}`, nil, http.StatusConflict),
					"app_token_revoked",
				)
				decodeError(
					request(uds, http.MethodDelete, "/api/app-tokens/apt_missing", "", nil, http.StatusNotFound),
					"app_token_not_found",
				)
				for _, state := range []string{"active", "revoked", "all"} {
					body := request(uds, http.MethodGet, "/api/app-tokens?state="+state, "", nil, http.StatusOK)
					if err := json.Unmarshal(body, &tokens); err != nil {
						t.Fatalf("decode state %s: %v", state, err)
					}
					want := 1
					if state == "active" {
						want = 0
					}
					if len(tokens.AppTokens) != want || bytes.Contains(body, []byte("cpz_app_")) {
						t.Fatalf("state %s = %s, want %d secret-free rows", state, body, want)
					}
				}
			}
			decodeError(request(
				false,
				http.MethodGet,
				"/api/sessions",
				"",
				map[string]string{
					"Origin":        "https://dash.example.com",
					"Authorization": "Bearer " + issued.Token,
				},
				http.StatusUnauthorized,
			),
				"app_token_revoked")
			var localOnly compozycontract.AppTokenIssuedResponse
			if err := json.Unmarshal(
				request(
					false,
					http.MethodPost,
					"/api/app-tokens",
					`{"name":"Local attribution"}`,
					nil,
					http.StatusCreated,
				),
				&localOnly,
			); err != nil {
				t.Fatal(err)
			}
			request(
				false,
				http.MethodGet,
				"/api/status",
				"",
				map[string]string{"Authorization": "Bearer " + localOnly.Token},
				http.StatusOK,
			)
			for _, origin := range []string{"https://dash.example.com", "http://localhost:3000", "null"} {
				decodeError(request(
					false,
					http.MethodOptions,
					"/api/sessions",
					"",
					map[string]string{
						"Origin":                        origin,
						"Access-Control-Request-Method": http.MethodGet,
					},
					http.StatusForbidden,
				), "app_origin_not_allowed")
				decodeError(request(
					false,
					http.MethodGet,
					"/api/sessions",
					"",
					map[string]string{
						"Origin":        origin,
						"Authorization": "Bearer " + localOnly.Token,
					},
					http.StatusForbidden,
				), "app_origin_not_allowed")
			}
			var limiterToken compozycontract.AppTokenIssuedResponse
			if err := json.Unmarshal(request(
				true,
				http.MethodPost,
				"/api/app-tokens",
				`{"name":"Rate isolation","origins":["http://a.test","http://b.test"]}`,
				nil,
				http.StatusCreated,
			), &limiterToken); err != nil {
				t.Fatal(err)
			}
			for range 10 {
				decodeError(request(
					false,
					http.MethodGet,
					"/api/status/identity",
					"",
					map[string]string{
						"Origin":        "http://a.test",
						"Authorization": "Bearer cpz_app_invalid",
					},
					http.StatusUnauthorized,
				), "app_token_unauthenticated")
			}
			decodeError(request(
				false,
				http.MethodGet,
				"/api/status/identity",
				"",
				map[string]string{
					"Origin":        "http://a.test",
					"Authorization": "Bearer " + limiterToken.Token,
				},
				http.StatusTooManyRequests,
			), "app_token_rate_limited")
			request(
				false,
				http.MethodGet,
				"/api/status/identity",
				"",
				map[string]string{
					"Origin":        "http://b.test",
					"Authorization": "Bearer " + limiterToken.Token,
				},
				http.StatusOK,
			)

		},
	)
}

// IT-016 uses a single profile and daemon so each transport observes the previous edit.
func TestUDSTransportSessionLabels(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should deny labeled lists and facets without the session list grant", func(t *testing.T) {
		t.Parallel()
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{{
			FixturePath: writeTransportNavigationFixture(t), FixtureAgent: "navigation-runner",
			AgentName: "catalog-reader", Tools: []string{"compozy__session_label_catalog"},
		}}})
		caller, err := h.CreateSession(t.Context(), compozycontract.CreateSessionRequest{
			AgentName: "catalog-reader", WorkspacePath: h.WorkspaceRoot,
		})
		if err != nil {
			t.Fatal(err)
		}
		headers := map[string]string{
			agentidentity.HeaderSessionID: caller.ID,
			agentidentity.HeaderAgent:     caller.AgentName,
		}
		for _, route := range []struct {
			client *http.Client
			url    func(string) string
		}{{h.HTTPClient, h.HTTPURL}, {h.UDSClient, h.UDSURL}} {
			for _, path := range []string{
				"/api/sessions?all_workspaces=true&unlabeled=true",
				"/api/workspaces/" + url.PathEscape(h.WorkspaceID) + "/sessions?unlabeled=true",
				"/api/sessions/facets?all_workspaces=true&unlabeled=true",
			} {
				resp := mustUnixRequest(t, route.client, http.MethodGet, route.url(path), nil, headers)
				var refusal compozycontract.ErrorPayload
				err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&refusal)
				if closeErr := resp.Body.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
				if err != nil || resp.StatusCode != http.StatusForbidden || refusal.Code != "session_label_forbidden" {
					t.Fatalf("%s: status %d, code %q, err %v", route.url(path), resp.StatusCode, refusal.Code, err)
				}
			}
		}
	})
	t.Run("Should continue ordinary and projected pages over UDS after pinning the HTTP boundary", func(t *testing.T) {
		t.Parallel()
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{
			{
				FixturePath:  writeTransportNavigationFixture(t),
				FixtureAgent: "navigation-runner",
				AgentName:    "navigation-runner",
			},
		}})
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		var ids []string
		for _, name := range []string{"First", "Boundary", "Newest"} {
			v, err := h.CreateSession(ctx, compozycontract.CreateSessionRequest{
				AgentName: "navigation-runner", WorkspacePath: h.WorkspaceRoot, Name: name,
			})
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, v.ID)
		}
		assertDisplacedLabelThread(t, h, ids)
		base := "/api/sessions?workspace_id=" + url.QueryEscape(h.WorkspaceID) + "&sort=created&limit=2&pinned=exclude"
		var paths []string
		for _, path := range []string{base, base + "&include_labels=true"} {
			var head compozycontract.SessionCatalogResponse
			if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &head); err != nil {
				t.Fatal(err)
			}
			if len(head.Sessions) != 2 || head.Sessions[0].ID != ids[2] || head.Sessions[1].ID != ids[1] ||
				!head.Page.HasMore || head.Page.NextCursor == "" {
				t.Fatalf(
					"unexpected HTTP page for %s: %d sessions, has_more=%v",
					path,
					len(head.Sessions),
					head.Page.HasMore,
				)
			}
			paths = append(paths, path+"&cursor="+url.QueryEscape(head.Page.NextCursor))
		}
		var pinned compozycontract.SessionResponse
		if err := h.HTTPJSON(
			ctx,
			http.MethodPost,
			transportHarnessSessionPath(t, h, ids[1], "/pin"),
			nil,
			&pinned,
		); err != nil {
			t.Fatal(err)
		}
		if pinned.Session.ID != ids[1] || pinned.Session.PinnedAt == nil {
			t.Fatal("boundary session was not pinned")
		}
		for i, path := range paths {
			var tail compozycontract.SessionCatalogResponse
			if err := h.UDSJSON(ctx, http.MethodGet, path, nil, &tail); err != nil {
				t.Fatalf("include_labels=%v: %v", i == 1, err)
			}
			if len(tail.Sessions) != 1 || tail.Sessions[0].ID != ids[0] || tail.Page.HasMore ||
				tail.Page.NextCursor != "" {
				t.Fatalf("include_labels=%v: expected only the oldest session after the pinned boundary", i == 1)
			}
		}
	})
	t.Run("Should preserve settled owner activity across renames and child-only pages", func(t *testing.T) {
		t.Parallel()
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  writeTransportNavigationFixture(t),
			FixtureAgent: "navigation-runner",
			AgentName:    "navigation-runner",
		}}})
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		create := func(name, parent string) string {
			t.Helper()
			v, err := h.CreateSession(ctx, compozycontract.CreateSessionRequest{
				AgentName: "navigation-runner", WorkspacePath: h.WorkspaceRoot, Name: name, ParentSessionID: parent,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.PromptSession(ctx, v.ID, "question 000"); err != nil {
				t.Fatal(err)
			}
			return v.ID
		}
		older := create("First project", "")
		// Freeze the owner's durable activity before starting a later turn on the live child.
		if err := h.StopSession(ctx, older); err != nil {
			t.Fatal(err)
		}
		child := create("Needle", older)
		newer := create("Second project", "")
		path := "/api/sessions?workspace_id=" + url.QueryEscape(h.WorkspaceID) + "&sort=last_activity&limit=1"
		read := func(query string, uds bool) compozycontract.SessionCatalogResponse {
			t.Helper()
			var page compozycontract.SessionCatalogResponse
			get := h.HTTPJSON
			if uds {
				get = h.UDSJSON
			}
			if err := get(ctx, http.MethodGet, path+query, nil, &page); err != nil || len(page.Sessions) == 0 {
				t.Fatalf("read %q returned %d sessions, err %v", query, len(page.Sessions), err)
			}
			return page
		}
		const threads = "&label_view=threads"
		before := read(threads+"&q=Needle", false)
		if len(before.Ancestors) != 1 || before.Ancestors[0].ID != older || before.Sessions[0].ID != child {
			t.Fatalf(
				"child-only search returned %d ancestors and first match %s",
				len(before.Ancestors),
				before.Sessions[0].ID,
			)
		}
		var renamed compozycontract.SessionResponse
		if err := h.UDSJSON(ctx, http.MethodPatch, transportHarnessSessionPath(t, h, older, ""),
			compozycontract.RenameSessionRequest{Name: "Edited metadata"}, &renamed); err != nil {
			t.Fatal(err)
		}
		head := read(threads, false)
		if head.Sessions[0].ID != newer || !head.Page.HasMore || head.Page.NextCursor == "" {
			t.Fatalf(
				"first thread %s, has more %v, want newer activity followed by renamed owner",
				head.Sessions[0].ID,
				head.Page.HasMore,
			)
		}
		next := read(threads+"&cursor="+url.QueryEscape(head.Page.NextCursor), true)
		owner := next.Sessions[0]
		recent := head.Sessions[0]
		t.Logf("settled owner activity=%v health=%v sort=%v updated=%v, newer sort=%v updated=%v",
			owner.Activity != nil, owner.Health != nil, owner.LabelLastActivityAt, owner.UpdatedAt,
			recent.LabelLastActivityAt, recent.UpdatedAt)
		if next.Page.HasMore || owner.ID != older || owner.Name != "Edited metadata" ||
			!owner.UpdatedAt.After(recent.UpdatedAt) || owner.Activity != nil ||
			owner.LabelLastActivityAt == nil || recent.LabelLastActivityAt == nil ||
			!owner.LabelLastActivityAt.Before(*recent.LabelLastActivityAt) ||
			!reflect.DeepEqual(owner.LabelLastActivityAt, before.Ancestors[0].LabelLastActivityAt) {
			t.Fatal("last_activity did not preserve the original owner key across the page boundary and rename")
		}
		row := read("&label_view=rows&q=Needle", true).Sessions[0]
		if row.ID != child || row.LabelLastActivityAt == nil ||
			!row.LabelLastActivityAt.After(*owner.LabelLastActivityAt) {
			t.Fatalf("row %s root %s activity %v updated %v, want child %s newer than %v",
				row.ID, row.LabelRootID, row.LabelLastActivityAt, row.UpdatedAt, child, owner.LabelLastActivityAt)
		}
		if ordinary := read("", false).Sessions[0]; ordinary.LabelLastActivityAt != nil {
			t.Fatal("ordinary page exposed label sort metadata")
		}
	})
	t.Run("Should reject descendant edits and conceal the root across HTTP and UDS", func(t *testing.T) {
		t.Parallel()
		fixture := transportMockFixturePath(t, "native_tool_delegate_fixture.json")
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{
			{FixturePath: fixture, FixtureAgent: "subagent-delegator", AgentName: "subagent-delegator"},
			{FixturePath: fixture, FixtureAgent: "subagent-worker", AgentName: "subagent-worker"},
			{
				FixturePath:  writeTransportNavigationFixture(t),
				FixtureAgent: "navigation-runner",
				AgentName:    "navigation-runner",
			},
			{
				FixturePath:  transportMockFixturePath(t, "attention_truth_fixture.json"),
				FixtureAgent: "attention",
				AgentName:    "attention",
			},
		}})
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		create := func(agent, parent string) compozycontract.SessionPayload {
			t.Helper()
			v, err := h.CreateSession(
				ctx,
				compozycontract.CreateSessionRequest{
					AgentName:       agent,
					WorkspacePath:   h.WorkspaceRoot,
					ParentSessionID: parent,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		root := create("subagent-delegator", "")
		child := create("navigation-runner", root.ID)
		grandchild := create("navigation-runner", child.ID)
		// Finish delegation before the child's early-stop alarm can start a synthetic turn on the root.
		if _, err := h.PromptSession(ctx, root.ID, "delegate child work"); err != nil {
			t.Fatal(err)
		}
		if _, err := h.PromptSession(ctx, child.ID, "question 000"); err != nil {
			t.Fatal(err)
		}
		var continued compozycontract.SessionDeriveResponse
		if err := h.UDSJSON(
			ctx,
			http.MethodPost,
			transportHarnessSessionPath(t, h, child.ID, "/continue"),
			compozycontract.ContinueSessionRequest{
				AgentName:      child.AgentName,
				IdempotencyKey: "label-child-continuation",
			},
			&continued,
		); err != nil || continued.Session == nil {
			t.Fatalf("continued child %+v %v", continued, err)
		}
		var roster compozycontract.SubagentListPayload
		if err := h.HTTPJSON(
			ctx,
			http.MethodGet,
			transportHarnessSessionPath(t, h, root.ID, "/subagents"),
			nil,
			&roster,
		); err != nil || len(roster.Subagents) != 1 ||
			roster.Subagents[0].ChildSessionID == nil {
			t.Fatalf("visible delegation %+v %v", roster, err)
		}
		for _, id := range []string{child.ID, grandchild.ID, continued.Session.ID, *roster.Subagents[0].ChildSessionID} {
			assertLabelTransportOwner(t, h, id, root.ID, nil)
		}
		foreign, err := h.CreateSession(
			ctx,
			compozycontract.CreateSessionRequest{Scope: "user", AgentName: "attention"},
		)
		if err != nil {
			t.Fatal(err)
		}
		headers := map[string]string{
			agentidentity.HeaderSessionID: foreign.ID,
			agentidentity.HeaderAgent:     foreign.AgentName,
		}
		assertLabelTransportOwner(t, h, grandchild.ID, root.ID, headers)
		assertLabelTransportOwner(t, h, "missing-child", root.ID, headers)
		for _, method := range []string{http.MethodGet, http.MethodPatch} {
			for _, route := range []struct {
				client *http.Client
				url    func(string) string
			}{{h.HTTPClient, h.HTTPURL}, {h.UDSClient, h.UDSURL}} {
				var previous []byte
				for _, id := range []string{grandchild.ID, "missing-child"} {
					var body []byte
					if method == http.MethodPatch {
						body = []byte(`{"catalog_revision":"c0","expected_revision":"r0","add":["missing"]}`)
					}
					response := mustUnixRequest(
						t,
						route.client,
						method,
						route.url("/api/workspaces/@user/sessions/"+id+"/labels"),
						body,
						nil,
					)
					data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
					if closeErr := response.Body.Close(); closeErr != nil {
						t.Fatal(closeErr)
					}
					if err != nil || response.StatusCode != http.StatusNotFound ||
						!bytes.Contains(data, []byte("session_label_not_found")) ||
						bytes.Contains(data, []byte(root.ID)) ||
						previous != nil && !bytes.Equal(data, previous) {
						t.Fatalf("User scope %s status %d %s %v", method, response.StatusCode, data, err)
					}
					previous = data
				}
			}
		}
		var state store.RootLabels
		if err := h.UDSJSON(
			ctx,
			http.MethodGet,
			transportHarnessSessionPath(t, h, root.ID, "/labels"),
			nil,
			&state,
		); err != nil || state.Revision != "r0" ||
			len(state.LabelIDs) != 0 {
			t.Fatalf("unchanged owner %+v %v", state, err)
		}
	})
	t.Run("Should share guarded edits and ranked threads across HTTP UDS CLI and native tools", func(t *testing.T) {
		t.Parallel()
		h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{
			{
				FixturePath: writeTransportNavigationFixture(
					t,
				),
				FixtureAgent: "navigation-runner",
				AgentName:    "navigation-runner",
			},
		}})
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		created, err := h.CreateSession(
			ctx,
			compozycontract.CreateSessionRequest{AgentName: "navigation-runner", WorkspacePath: h.WorkspaceRoot},
		)
		if err != nil {
			t.Fatal(err)
		}
		root := transportHarnessSessionPath(t, h, created.ID, "/labels")
		child, err := h.CreateSession(
			ctx,
			compozycontract.CreateSessionRequest{
				AgentName:       created.AgentName,
				WorkspacePath:   h.WorkspaceRoot,
				ParentSessionID: created.ID,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		assertLabelTransportOwner(t, h, child.ID, created.ID, nil)
		headers := map[string]string{
			agentidentity.HeaderSessionID: created.ID,
			agentidentity.HeaderAgent:     created.AgentName,
		}
		for _, action := range []struct {
			method, path string
			status       int
		}{{http.MethodGet, "/api/session-labels", 200}, {http.MethodPost, "/api/session-labels/edits", 403}} {
			resp := mustUnixRequest(
				t,
				h.UDSClient,
				action.method,
				h.UDSURL(action.path),
				[]byte(`{"op":"create_label","expected_revision":"c0","name":"Rejected"}`),
				headers,
			)
			body, err := io.ReadAll(resp.Body)
			if closeErr := resp.Body.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil || resp.StatusCode != action.status ||
				action.status == 403 && !bytes.Contains(body, []byte("session_label_forbidden")) {
				t.Fatalf("agent %s status %d %s %v", action.path, resp.StatusCode, body, err)
			}
		}

		cli := func(v any, args ...string) {
			t.Helper()
			if err := h.CLI.RunJSON(ctx, v, append(args, "-o", "json")...); err != nil {
				t.Fatal(err)
			}
		}
		invoke := func(v any, tool string, input map[string]any) {
			t.Helper()
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			var out compozycontract.ToolInvokeResponse
			cli(&out, "tool", "invoke", "compozy__session_"+tool, "--input", string(raw))
			if input["result_view"] == "compact" {
				var compact struct {
					Sessions []struct {
						IDs         []string             `json:"label_ids"`
						Definitions []store.SessionLabel `json:"session_labels"`
					} `json:"sessions"`
				}
				if err := json.Unmarshal(
					out.Result.Structured,
					&compact,
				); err != nil || len(compact.Sessions) != 2 || !slices.Equal(compact.Sessions[0].IDs, input["label"].([]string)) || compact.Sessions[0].Definitions != nil ||
					compact.Sessions[1].IDs != nil {
					t.Fatalf("compact labels %+v %v", compact, err)
				}
			}
			if err := json.Unmarshal(out.Result.Structured, v); err != nil {
				t.Fatalf("%s: %v (%+v)", tool, err, out)
			}
		}
		var g, first, second store.SessionLabelResult
		cli(&g, "session", "label-group", "create", "Priority", "--mode", "single")
		if g.Group == nil || g.Group.NameKey != "priority" || g.Revision != "c1" {
			t.Fatalf("group %+v", g)
		}
		cli(&first, "session", "label", "create", "High", "--group", g.Group.ID)
		invoke(
			&second,
			"label_manage",
			map[string]any{
				"op":                "create_label",
				"name":              "Urgent",
				"group_id":          g.Group.ID,
				"expected_revision": first.Revision,
			},
		)
		var catalog, uds, tools, commands store.SessionLabelCatalog
		if err := h.HTTPJSON(ctx, http.MethodGet, "/api/session-labels", nil, &catalog); err != nil {
			t.Fatal(err)
		}
		if err := h.UDSJSON(ctx, http.MethodGet, "/api/session-labels", nil, &uds); err != nil {
			t.Fatal(err)
		}
		invoke(&tools, "label_catalog", map[string]any{})
		cli(&commands, "session", "label", "list")
		if len(catalog.Labels) != 2 || catalog.Labels[1].NameKey != "urgent" || !reflect.DeepEqual(catalog, uds) ||
			!reflect.DeepEqual(tools, catalog) ||
			!reflect.DeepEqual(commands, catalog) {
			t.Fatalf("catalog mismatch %+v %+v %+v %+v", catalog, uds, tools, commands)
		}
		input := map[string]any{"workspace": created.WorkspaceID, "session_id": created.ID}
		var initial, changed, stored, actual store.RootLabels
		invoke(&initial, "labels_get", input)
		if initial.Revision != "r0" || initial.CatalogRevision != second.Revision {
			t.Fatalf("initial %+v", initial)
		}
		patch := store.RootLabelChange{
			ExpectedRevision: initial.Revision,
			CatalogRevision:  catalog.Revision,
			Add:              []string{first.Label.ID},
		}
		if err := h.UDSJSON(ctx, http.MethodPatch, root, patch, &changed); err != nil {
			t.Fatal(err)
		}
		if err := h.HTTPJSON(ctx, http.MethodGet, root, nil, &stored); err != nil {
			t.Fatal(err)
		}
		cli(&actual, "session", "labels", "get", created.ID)
		if changed.Revision != "r1" || !reflect.DeepEqual(changed, stored) || !reflect.DeepEqual(actual, stored) {
			t.Fatalf("root %+v %+v %+v", changed, stored, actual)
		}
		input["expected_revision"], input["catalog_revision"], input["add"] = "r1", catalog.Revision, []string{
			second.Label.ID,
		}
		invoke(&changed, "labels_update", input)
		if changed.Revision != "r2" || !slices.Equal(changed.LabelIDs, []string{second.Label.ID}) {
			t.Fatalf("update %+v", changed)
		}
		var page compozycontract.SessionCatalogResponse
		order := []string{second.Label.ID, first.Label.ID}
		cli(
			&page,
			"session",
			"list",
			"--label-view",
			"threads",
			"--label",
			second.Label.ID,
			"--sort",
			"label",
			"--label-sort-group",
			g.Group.ID,
			"--label-group-by",
			g.Group.ID,
			"--label-catalog-revision",
			catalog.Revision,
			"--label-sort-order",
			order[0],
			"--label-sort-order",
			order[1],
			"--limit",
			"1",
		)
		for _, view := range []string{"cli", "full", "compact"} {
			if view != "cli" {
				page = compozycontract.SessionCatalogResponse{}
				invoke(
					&page,
					"list",
					map[string]any{
						"workspace":              created.WorkspaceID,
						"label_view":             "threads",
						"label":                  []string{second.Label.ID},
						"sort":                   "label",
						"label_sort_group":       g.Group.ID,
						"label_group_by":         g.Group.ID,
						"label_catalog_revision": catalog.Revision,
						"label_sort_order":       order,
						"limit":                  1,
						"result_view":            view,
					},
				)
			}
			if page.Page.Unit != "thread" || page.LabelCatalogRevision != catalog.Revision ||
				len(page.LabelBuckets) != 3 ||
				len(page.Sessions) != 2 ||
				page.Sessions[1].LabelRootID != created.ID ||
				page.Sessions[0].LabelRootID != created.ID ||
				page.Sessions[0].LabelLastActivityAt != nil ||
				page.Sessions[0].LabelSortKey == nil ||
				page.Sessions[0].LabelSortKey.Position == nil ||
				*page.Sessions[0].LabelSortKey.Position != 0 {
				t.Fatalf("%s page %+v", view, page)
			}
		}
		var byActivity compozycontract.SessionCatalogResponse
		cli(&byActivity, "session", "list", "--label-view", "threads", "--sort", "last_activity", "--label", order[0])
		if len(byActivity.Sessions) != 2 || byActivity.Sessions[0].ID != created.ID ||
			byActivity.Sessions[0].LabelLastActivityAt == nil || byActivity.Sessions[1].LabelLastActivityAt != nil {
			t.Fatal("expected the thread activity key only on the owner in the CLI")
		}
		for _, view := range []string{"full", "compact"} {
			var native compozycontract.SessionCatalogResponse
			invoke(&native, "list", map[string]any{
				"workspace": created.WorkspaceID, "label_view": "threads", "sort": "last_activity",
				"label": []string{order[0]}, "result_view": view,
			})
			if len(native.Sessions) != 2 || native.Sessions[0].ID != created.ID ||
				!reflect.DeepEqual(
					native.Sessions[0].LabelLastActivityAt,
					byActivity.Sessions[0].LabelLastActivityAt,
				) ||
				native.Sessions[1].LabelLastActivityAt != nil {
				t.Fatalf("%s native owner key differs from the CLI", view)
			}
		}
		for _, tc := range []struct {
			patch  store.RootLabelChange
			status int
			code   string
		}{
			{patch, 409, "stale"},
			{store.RootLabelChange{ExpectedRevision: "r2", CatalogRevision: catalog.Revision, Add: []string{"missing"}}, 404, "not_found"},
			{store.RootLabelChange{ExpectedRevision: "r2", CatalogRevision: catalog.Revision, ClearGroup: g.Group.ID, Add: order}, 400, "invalid"},
		} {
			httpErr := h.HTTPJSON(ctx, http.MethodPatch, root, tc.patch, nil)
			udsErr := h.UDSJSON(ctx, http.MethodPatch, root, tc.patch, nil)
			if httpErr == nil || udsErr == nil {
				t.Fatalf("accepted %+v: %v %v", tc, httpErr, udsErr)
			}
			suffix := fmt.Sprintf(" status %d: ", tc.status)
			_, a, ok := strings.Cut(httpErr.Error(), suffix)
			_, b, _ := strings.Cut(udsErr.Error(), suffix)
			if !ok || a != b || !strings.Contains(a, "session_label_"+tc.code) {
				t.Fatalf("error mismatch %v %v", httpErr, udsErr)
			}
		}
		_, stderr, err := h.CLI.RunInDir(
			ctx,
			"",
			"session",
			"labels",
			"update",
			created.ID,
			"--if-revision",
			"r0",
			"--add",
			first.Label.ID,
		)
		if err == nil || !strings.Contains(stderr, "session_label_stale") {
			t.Fatalf("stale CLI %q %v", stderr, err)
		}

		for _, id := range []string{first.Label.ID, second.Label.ID} {
			var archived store.SessionLabelResult
			cli(&archived, "session", "label", "archive", id)
		}
		var archive store.SessionLabelCatalog
		invoke(&archive, "label_catalog", map[string]any{"archived": true, "limit": 1})
		if archive.Page == nil || !archive.Page.HasMore || archive.Page.NextCursor == "" || len(archive.Labels) != 1 {
			t.Fatalf("expected a paged archive, got %+v", archive)
		}
		cursor := archive.Page.NextCursor
		input = map[string]any{"archived": true, "limit": 1, "cursor": cursor}
		var next store.SessionLabelCatalog
		invoke(&next, "label_catalog", input)
		if len(next.Labels) != 1 || next.Labels[0].ID == archive.Labels[0].ID {
			t.Fatalf("wrong archive continuation %+v", next)
		}
		var restored store.SessionLabelResult
		cli(&restored, "session", "label", "restore", archive.Labels[0].ID)
		path := "/api/session-labels?archived=true&limit=1&cursor=" + url.QueryEscape(cursor)
		for _, request := range []func(context.Context, string, string, any, any) error{h.HTTPJSON, h.UDSJSON} {
			err := request(ctx, http.MethodGet, path, nil, nil)
			if err == nil || !strings.Contains(err.Error(), " status 400: ") ||
				!strings.Contains(err.Error(), listcursor.ErrInvalid.Error()) {
				t.Fatalf("expired archive continuation: %v", err)
			}
			err = request(
				ctx,
				http.MethodPost,
				"/api/tools/compozy__session_label_catalog/invoke",
				map[string]any{"input": input},
				nil,
			)
			if err == nil || !strings.Contains(err.Error(), " status 400: ") ||
				!strings.Contains(
					err.Error(),
					"tool_invalid_input",
				) || !strings.Contains(err.Error(), listcursor.ErrInvalid.Error()) {
				t.Fatalf("expired native archive continuation: %v", err)
			}
		}
	})
}

func assertDisplacedLabelThread(t *testing.T, h *e2etest.RuntimeHarness, ids []string) {
	t.Helper()
	ctx := t.Context()
	revision := "c0"
	edit := func(change store.SessionLabelEdit) store.SessionLabelResult {
		t.Helper()
		change.ExpectedRevision = revision
		var result store.SessionLabelResult
		if err := h.HTTPJSON(ctx, http.MethodPost, "/api/session-labels/edits", change, &result); err != nil {
			t.Fatal(err)
		}
		revision = result.Revision
		return result
	}
	group := edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
	urgent := edit(store.SessionLabelEdit{Op: "create_label", GroupID: &group.ID, Name: new("Urgent")}).Label
	high := edit(store.SessionLabelEdit{Op: "create_label", GroupID: &group.ID, Name: new("High")}).Label
	for i, id := range ids {
		value := high.ID
		if i == 0 {
			value = urgent.ID
		}
		change := store.RootLabelChange{ExpectedRevision: "r0", CatalogRevision: revision, Add: []string{value}}
		if err := h.HTTPJSON(
			ctx,
			http.MethodPatch,
			transportHarnessSessionPath(t, h, id, "/labels"),
			change,
			nil,
		); err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/sessions?workspace_id=" + url.QueryEscape(h.WorkspaceID) +
		"&label_view=threads&sort=label&label_sort_group=" + url.QueryEscape(group.ID) + "&limit=1"
	// Keep an independent chain whose first root will move only after the second is read.
	var delayed compozycontract.SessionCatalogResponse
	delayedPath := strings.Replace(base, "&limit=1", "&limit=2", 1)
	if err := h.HTTPJSON(ctx, http.MethodGet, delayedPath, nil, &delayed); err != nil ||
		len(delayed.Sessions) != 2 || delayed.Sessions[0].ID != ids[0] || delayed.Sessions[1].ID != ids[2] ||
		!delayed.Page.HasMore || delayed.Page.NextCursor == "" {
		t.Fatalf("delayed head %+v, err %v", delayed.Page, err)
	}
	delayedPath += "&cursor=" + url.QueryEscape(delayed.Page.NextCursor)
	path := base
	for i, want := range []string{ids[0], ids[2], ids[1]} {
		var httpPage, udsPage compozycontract.SessionCatalogResponse
		if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &httpPage); err != nil {
			t.Fatal(err)
		}
		if err := h.UDSJSON(ctx, http.MethodGet, path, nil, &udsPage); err != nil {
			t.Fatal(err)
		}
		for _, page := range []*compozycontract.SessionCatalogResponse{&httpPage, &udsPage} {
			if len(page.Sessions) != 1 || page.Sessions[0].ID != want || page.Page.Total == nil ||
				*page.Page.Total != 3 || page.Page.HasMore != (i < 2) || (page.Page.NextCursor != "") != (i < 2) {
				t.Fatalf("page %d: want only %s, total 3, more=%v, got %+v", i, want, i < 2, page.Page)
			}
		}
		if httpPage.Page.NextCursor != udsPage.Page.NextCursor {
			t.Fatalf("page %d: HTTP and UDS disagree on the label cursor", i)
		}
		if i == 0 {
			change := store.RootLabelChange{ExpectedRevision: "r1", CatalogRevision: revision, ClearGroup: group.ID}
			if err := h.UDSJSON(
				ctx,
				http.MethodPatch,
				transportHarnessSessionPath(t, h, want, "/labels"),
				change,
				nil,
			); err != nil {
				t.Fatal(err)
			}
		}
		path = base + "&cursor=" + url.QueryEscape(httpPage.Page.NextCursor)
	}
	for _, route := range []struct {
		client *http.Client
		url    func(string) string
	}{{h.HTTPClient, h.HTTPURL}, {h.UDSClient, h.UDSURL}} {
		resp := mustUnixRequest(t, route.client, http.MethodGet, route.url(delayedPath), nil, nil)
		var rejection compozycontract.ErrorPayload
		err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&rejection)
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil || resp.StatusCode != http.StatusConflict || rejection.Code != "session_label_stale" {
			t.Fatalf("delayed move: status %d, code %q, err %v", resp.StatusCode, rejection.Code, err)
		}
	}
}

func assertLabelTransportOwner(t *testing.T, h *e2etest.RuntimeHarness, child, root string, headers map[string]string) {
	t.Helper()
	path := transportHarnessSessionPath(t, h, child, "/labels")
	for _, route := range []struct {
		client *http.Client
		url    func(string) string
	}{{h.HTTPClient, h.HTTPURL}, {h.UDSClient, h.UDSURL}} {
		for _, method := range []string{http.MethodGet, http.MethodPatch} {
			var body []byte
			if method == http.MethodPatch {
				body = []byte(`{"catalog_revision":"c0","expected_revision":"r0","add":["missing"]}`)
			}
			resp := mustUnixRequest(t, route.client, method, route.url(path), body, headers)
			raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			if closeErr := resp.Body.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			var refusal compozycontract.ErrorPayload
			if err := json.Unmarshal(raw, &refusal); err != nil {
				t.Fatalf("%s %s decode %v", method, path, err)
			}
			if headers != nil {
				// An approve-reads caller lacks the write grant before target resolution.
				status, code := http.StatusNotFound, "session_label_not_found"
				if method == http.MethodPatch {
					status, code = http.StatusForbidden, "session_label_forbidden"
				}
				if resp.StatusCode != status || refusal.Code != code || refusal.CurrentRevision != "" ||
					len(refusal.Details) != 0 ||
					bytes.Contains(raw, []byte(root)) {
					t.Fatalf("concealed %s %s status %d %s", method, path, resp.StatusCode, raw)
				}
			} else if resp.StatusCode != http.StatusConflict || refusal.Code != "session_label_root_required" || refusal.Details["root_id"] != root {
				t.Fatalf("descendant %s %s status %d %s", method, path, resp.StatusCode, raw)
			}
		}
	}
}

type parityCredentialSource struct {
	credential.Source
	empty  bool
	failed *atomic.Bool
}

func (s parityCredentialSource) Pin() (credential.Source, func(), error) { return s, func() {}, nil }
func (s parityCredentialSource) Close()                                  {}
func (s parityCredentialSource) Check(context.Context) (credential.SourceInfo, error) {
	if s.failed.Load() {
		return credential.SourceInfo{}, credential.ErrSourceRateLimited
	}
	if s.empty {
		return credential.SourceInfo{}, nil
	}
	return credential.SourceInfo{
		Vaults:          []credential.Vault{{ID: "v", Name: "Agents", Items: 1}},
		WritePermission: true,
	}, nil
}
func (parityCredentialSource) Items(context.Context) ([]credential.Item, error) {
	return []credential.Item{{VaultID: "v", Vault: "Agents", ItemID: "i", Item: "Demo", Ref: "op://v/i"}}, nil
}
func (parityCredentialSource) Fields(_ context.Context, ref credential.Ref) ([]credential.Field, error) {
	if ref != "op://v/i" {
		return nil, credential.ErrRefInvalid
	}
	return []credential.Field{
		{
			ID: credential.FieldID{
				VaultID:   "v",
				ItemID:    "i",
				SectionID: "s",
				FieldID:   "f",
			},
			Label: "Code",
			Kind:  "one_time_code",
		},
	}, nil
}

type sourceTransport struct {
	db     *globaldb.GlobalDB
	client *http.Client
	base   string
}

func (s sourceTransport) call(t *testing.T, method, path, body string, status int) []byte {
	t.Helper()
	response := mustUnixRequest(t, s.client, method, s.base+path, []byte(body), nil)
	data := readAndCloseHTTPBody(t, response)
	if response.StatusCode != status || bytes.Contains(data, []byte("private-canary")) {
		t.Fatalf("%s %s returned status %d or disclosed a private value", method, path, response.StatusCode)
	}
	return data
}

func sourceTransports(t *testing.T, failed *atomic.Bool) []sourceTransport {
	t.Helper()
	paths := newTestHomePaths(t)
	db, err := globaldb.OpenGlobalDB(t.Context(), paths.DatabaseFile, globaldb.WithDaemonUpgradeAuthority(paths))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	secrets, err := vault.NewService(
		db,
		compozyconfig.NewVaultKeyProvider(filepath.Dir(paths.DatabaseFile), os.LookupEnv),
	)
	if err != nil {
		t.Fatal(err)
	}
	sources := onepassword.NewManager(
		db,
		secrets,
		func(_ context.Context, value credential.Secret) (onepassword.Client, error) {
			if value.Reveal() == "private-canary-rejected" {
				return nil, credential.ErrSourceRejected
			}
			return parityCredentialSource{empty: value.Reveal() == "private-canary-empty", failed: failed}, nil
		},
	)
	t.Cleanup(sources.Close)
	engine := credential.New(credential.Options{Store: db, Acquire: sources.Acquire})
	cfg := testConfigForTest(paths)
	cfg.HTTP.Host = "127.0.0.1"
	sessions := &stubSessionManager{}
	router := gin.New()
	_, err = httpapi.New(httpapi.WithEngine(router), httpapi.WithHomePaths(paths), httpapi.WithConfig(&cfg),
		httpapi.WithHost(cfg.HTTP.Host), httpapi.WithSessionManager(sessions), httpapi.WithObserver(stubObserver{}),
		httpapi.WithWorkspaceResolver(stubWorkspaceService{}), httpapi.WithVaultService(secrets),
		httpapi.WithCredentials(engine), httpapi.WithCredentialSources(sources))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	socket := shortSocketPath(t)
	uds, err := New(WithSocketPath(socket), WithHomePaths(paths), WithConfig(&cfg), WithSessionManager(sessions),
		WithObserver(stubObserver{}), WithWorkspaceResolver(stubWorkspaceService{}), WithVaultService(secrets),
		WithCredentials(engine), WithCredentialSources(sources))
	if err != nil {
		t.Fatal(err)
	}
	if err := uds.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := uds.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return []sourceTransport{{db, server.Client(), server.URL}, {db, newUnixClient(t, socket), "http://unix"}}
}

func TestUDSCredentialSourceMatchesHTTP(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should change the same protected source and expose only metadata on both transports (IT-006)",
		func(t *testing.T) {
			t.Parallel()
			var failed atomic.Bool
			transports := sourceTransports(t, &failed)
			const path = "/api/credentials/source"
			const body = `{"token":"private-canary-valid"}`
			for i, s := range transports {
				peer := transports[1-i]
				var before compozycontract.CredentialSourceResponse
				if err := json.Unmarshal(
					s.call(t, "GET", path, "", 200),
					&before,
				); err != nil ||
					before.Source != nil ||
					i == 0 && before.Admission != "never" {
					t.Fatal("incorrect disconnected state")
				}
				var saved compozycontract.PutCredentialSourceResponse
				if err := json.Unmarshal(
					s.call(t, "PUT", path, body, 200),
					&saved,
				); err != nil ||
					saved.Source.Revision == "" ||
					!slices.Contains(saved.Warnings, "write_permission") {
					t.Fatal("missing revision or warning")
				}
				if saved.Source.LastReadAt == nil || !saved.Source.LastReadAt.Equal(saved.Source.CheckedAt) {
					t.Fatal("connection did not return its successful read time")
				}
				for _, tc := range []struct{ suffix, code string }{
					{"rejected", "credential_source_rejected"}, {"empty", "credential_source_no_vault"},
				} {
					data := peer.call(t, "PUT", path, `{"token":"private-canary-`+tc.suffix+`"}`, 409)
					if !bytes.Contains(data, []byte(tc.code)) {
						t.Error("incorrect refusal")
					}
				}
				status := peer.call(t, "GET", path, "", 200)
				if !bytes.Contains(status, []byte(saved.Source.Revision)) {
					t.Fatal("failed replacement changed revision")
				}
				s.call(t, "PUT", path, body, 200) // Ignore the answer and reconcile with the other transport.
				status = peer.call(t, "GET", path, "", 200)
				if bytes.Contains(status, []byte(saved.Source.Revision)) || !bytes.Contains(status, []byte("csr_")) {
					t.Fatal("lost answer did not expose a new revision")
				}
				assertSourceCatalog(t, s, &failed)
				peer.call(t, "DELETE", path, "", 204)
				s.call(t, "GET", "/api/credentials/items", "", 409)
			}
		},
	)
}

func assertSourceCatalog(t *testing.T, s sourceTransport, failed *atomic.Bool) {
	t.Helper()
	const path = "/api/credentials/source"
	lastRead := time.Unix(123, 0).UTC()
	if _, err := s.db.DB().ExecContext(t.Context(),
		"UPDATE credential_sources SET checked_at = ?, last_read_at = ?", lastRead.Unix(), lastRead.Unix(),
	); err != nil {
		t.Fatal(err)
	}
	failed.Store(true)
	s.call(t, "POST", path+"/check", "{}", 429)
	var status compozycontract.CredentialSourceResponse
	if err := json.Unmarshal(s.call(t, "GET", path, "", 200), &status); err != nil || status.Source == nil {
		t.Fatal("missing source after a failed check", err)
	}
	source := status.Source
	if !source.CheckedAt.After(lastRead) || source.LastReadAt == nil || !source.LastReadAt.Equal(lastRead) {
		t.Fatal("a failed check must advance only the attempt time")
	}
	for _, url := range []string{path, "/api/doctor?only=runtime.credentials"} {
		data := s.call(t, "GET", url, "", 200)
		if !bytes.Contains(data, []byte("credential_source_rate_limited")) {
			t.Error("missing last error", url)
		}
	}
	failed.Store(false)
	assertSourceCheckRecovery(t, s, path)
	for _, tc := range []struct{ url, want string }{
		{"/api/credentials/items", "op://v/i"},
		{"/api/credentials/items/fields?ref=op://v/i", "op://v/i/s/f"},
		{"/api/doctor?only=runtime.credentials", "runtime.credentials.approvers"},
	} {
		data := s.call(t, "GET", tc.url, "", 200)
		if !bytes.Contains(data, []byte(tc.want)) || bytes.Contains(data, []byte("credential_source_rate_limited")) {
			t.Error("incorrect source metadata", tc.url)
		}
	}
	if bytes.Contains(s.call(t, "GET", "/api/vault/secrets", "", 200), []byte("vault:credentials/")) {
		t.Fatal("private record listed")
	}
	for _, ns := range []string{"unknown", "credentials"} {
		s.call(t, "GET", "/api/vault/secrets?namespace="+ns, "", 400)
	}
}

func assertSourceCheckRecovery(t *testing.T, s sourceTransport, path string) {
	t.Helper()
	if _, err := s.db.DB().ExecContext(t.Context(), "UPDATE credential_sources SET last_read_at = NULL"); err != nil {
		t.Fatal(err)
	}
	var unknown struct {
		Source map[string]json.RawMessage `json:"source"`
	}
	if err := json.Unmarshal(s.call(t, "GET", path, "", 200), &unknown); err != nil ||
		string(unknown.Source["last_read_at"]) != "null" {
		t.Fatal("an unknown read time must be null", err)
	}
	var checked compozycontract.CheckCredentialSourceResponse
	if err := json.Unmarshal(s.call(t, "POST", path+"/check", "", 200), &checked); err != nil {
		t.Fatal(err)
	}
	if checked.Source.LastReadAt == nil || !checked.Source.LastReadAt.Equal(checked.Source.CheckedAt) {
		t.Fatal("successful check did not update the read time")
	}
	var refreshed compozycontract.CredentialSourceResponse
	if err := json.Unmarshal(s.call(t, "GET", path, "", 200), &refreshed); err != nil ||
		refreshed.Source == nil || refreshed.Source.LastReadAt == nil ||
		!refreshed.Source.LastReadAt.Equal(checked.Source.CheckedAt) || refreshed.Source.LastErrorCode != "" {
		t.Fatal("successful check did not persist the read time and clear the error", err)
	}
}
