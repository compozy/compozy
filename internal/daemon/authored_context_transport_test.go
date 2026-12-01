package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

type authoredContextFixture struct {
	workspace     workspacepkg.ResolvedWorkspace
	userWorkspace *workspacepkg.ResolvedWorkspace
	soul          *fakeSoulAuthoring
	heartbeat     *fakeHeartbeatAuthoring
	status        core.HeartbeatStatusService
	wakeEvents    core.HeartbeatWakeEventReader
	wake          *fakeHeartbeatWake
	health        *fakeSessionHealth
}

func init() {
	gin.SetMode(gin.TestMode)
}

type fakeSoulAuthoring struct {
	validateFn func(context.Context, soul.ValidateRequest) (soul.ValidateResult, error)
	putFn      func(context.Context, soul.PutRequest) (soul.MutationResult, error)
}

func (f *fakeSoulAuthoring) Validate(
	ctx context.Context,
	req soul.ValidateRequest,
) (soul.ValidateResult, error) {
	if f.validateFn != nil {
		return f.validateFn(ctx, req)
	}
	return soul.ValidateResult{}, nil
}

func (f *fakeSoulAuthoring) Put(ctx context.Context, req soul.PutRequest) (soul.MutationResult, error) {
	if f.putFn != nil {
		return f.putFn(ctx, req)
	}
	return soul.MutationResult{}, nil
}

func (f *fakeSoulAuthoring) Delete(context.Context, soul.DeleteRequest) (soul.MutationResult, error) {
	return soul.MutationResult{}, nil
}

func (f *fakeSoulAuthoring) History(context.Context, soul.HistoryRequest) (soul.HistoryResult, error) {
	return soul.HistoryResult{}, nil
}

func (f *fakeSoulAuthoring) Rollback(context.Context, soul.RollbackRequest) (soul.MutationResult, error) {
	return soul.MutationResult{}, nil
}

type fakeHeartbeatAuthoring struct {
	validateFn func(context.Context, heartbeat.ValidateRequest) (heartbeat.ValidateResult, error)
	putFn      func(context.Context, heartbeat.PutRequest) (heartbeat.MutationResult, error)
	putCalls   atomic.Int64
}

func (f *fakeHeartbeatAuthoring) Validate(
	ctx context.Context,
	req heartbeat.ValidateRequest,
) (heartbeat.ValidateResult, error) {
	if f.validateFn != nil {
		return f.validateFn(ctx, req)
	}
	return heartbeat.ValidateResult{}, nil
}

func (f *fakeHeartbeatAuthoring) Put(
	ctx context.Context,
	req heartbeat.PutRequest,
) (heartbeat.MutationResult, error) {
	f.putCalls.Add(1)
	if f.putFn != nil {
		return f.putFn(ctx, req)
	}
	return heartbeat.MutationResult{}, nil
}

func (f *fakeHeartbeatAuthoring) Delete(
	context.Context,
	heartbeat.DeleteRequest,
) (heartbeat.MutationResult, error) {
	return heartbeat.MutationResult{}, nil
}

func (f *fakeHeartbeatAuthoring) History(
	context.Context,
	heartbeat.HistoryRequest,
) (heartbeat.HistoryResult, error) {
	return heartbeat.HistoryResult{}, nil
}

func (f *fakeHeartbeatAuthoring) Rollback(
	context.Context,
	heartbeat.RollbackRequest,
) (heartbeat.MutationResult, error) {
	return heartbeat.MutationResult{}, nil
}

type fakeHeartbeatWake struct {
	wakeFn func(context.Context, heartbeat.WakeRequest) (heartbeat.WakeDecision, error)
}

func (f *fakeHeartbeatWake) Wake(
	ctx context.Context,
	req heartbeat.WakeRequest,
) (heartbeat.WakeDecision, error) {
	if f.wakeFn != nil {
		return f.wakeFn(ctx, req)
	}
	return heartbeat.WakeDecision{}, nil
}

type fakeSessionHealth struct {
	getFn func(context.Context, string) (heartbeat.SessionHealth, error)
}

func (f *fakeSessionHealth) GetSessionHealth(
	ctx context.Context,
	sessionID string,
) (heartbeat.SessionHealth, error) {
	if f.getFn != nil {
		return f.getFn(ctx, sessionID)
	}
	return heartbeat.SessionHealth{}, heartbeat.ErrSessionHealthNotFound
}

func TestAuthoredContextTransportParity(t *testing.T) {
	t.Parallel()

	t.Run("Should return equivalent Soul read payloads over HTTP and UDS", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoredContextFixture(t)
		engines := map[string]*gin.Engine{
			"http": newHTTPAuthoredContextEngine(t, fixture),
			"uds":  newUDSAuthoredContextEngine(t, fixture),
		}
		responses := make(map[string]transportResponse, len(engines))
		for name, engine := range engines {
			responses[name] = performAuthoredRequest(
				engine,
				http.MethodGet,
				"/api/agents/coder/soul?workspace_id=ws-1",
				"",
				nil,
			)
		}
		assertTransportParity(t, responses, http.StatusOK)

		var payload contract.AgentSoulPayload
		if err := json.Unmarshal(responses["http"].body, &payload); err != nil {
			t.Fatalf("Unmarshal(AgentSoulPayload) error = %v", err)
		}
		if payload.AgentName != "coder" || payload.Body != "Stay precise." {
			t.Fatalf("Soul payload = %#v, want coder read model body", payload)
		}
		if bytes.Contains(responses["http"].body, []byte("raw_prompt_only")) {
			t.Fatalf("Soul response leaked forbidden prompt-only content: %s", responses["http"].body)
		}
	})

	t.Run("Should read User Heartbeat status without a workspace selector", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoredContextFixture(t)
		agent := fixture.workspace.Agents[0]
		agent.SourceLayer = "user"
		agent.Kind = compozyconfig.AgentKindAlwaysOn
		if err := os.WriteFile(agent.SourcePath,
			[]byte("---\nname: coder\nkind: always_on\n---\nCheck work.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		policyPath := filepath.Join(filepath.Dir(agent.SourcePath), heartbeat.FileName)
		if err := os.WriteFile(policyPath,
			[]byte("---\nversion: 1\nsummary: User heartbeat\n---\nCheck work.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		fixture.userWorkspace = &workspacepkg.ResolvedWorkspace{
			Scope:     workspacepkg.ScopeUser,
			RootDir:   t.TempDir(),
			ProfileID: store.DefaultProfileID,
			Config: compozyconfig.DefaultWithHome(
				testutil.NewTestHomePaths(t),
			),
			Agents: []compozyconfig.AgentDef{agent},
		}
		fixture.workspace.Agents = []compozyconfig.AgentDef{{Name: "workspace-only"}}
		db := openDaemonTestGlobalDB(t)
		if err := db.InsertWorkspace(t.Context(), workspacepkg.Workspace{
			ID: fixture.workspace.ID, Name: fixture.workspace.Name, RootDir: fixture.workspace.RootDir,
		}); err != nil {
			t.Fatal(err)
		}
		base := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
		for index, scope := range []struct{ workspace, session string }{{"", "sess-user"}, {"ws-1", "sess-1"}} {
			at := base.Add(time.Duration(index) * time.Minute)
			if err := db.RegisterSession(t.Context(), new(store.SessionInfo{
				ID: scope.session, ProfileID: store.DefaultProfileID, WorkspaceID: scope.workspace,
				AgentName: agent.Name, Provider: "codex", State: "active", RuntimeStatus: store.SessionRuntimeUnbound,
				CreatedAt: at, UpdatedAt: at,
			})); err != nil {
				t.Fatal(err)
			}
			if _, err := db.UpsertHeartbeatWakeState(t.Context(), heartbeat.WakeState{
				WorkspaceID: scope.workspace, AgentName: agent.Name, SessionID: scope.session,
				LastResult: heartbeat.WakeResultSkipped, LastReason: heartbeat.WakeReasonQuietWindow, UpdatedAt: at,
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := db.AppendHeartbeatWakeEvent(t.Context(), heartbeat.WakeEvent{
				ID:          "wake-" + scope.session,
				WorkspaceID: scope.workspace,
				AgentName:   agent.Name,
				SessionID:   scope.session,
				Source:      heartbeat.WakeSourceManual,
				Result:      heartbeat.WakeResultSkipped,
				Reason:      heartbeat.WakeReasonQuietWindow,
				CreatedAt:   at,
				ExpiresAt:   at.Add(time.Hour),
			}); err != nil {
				t.Fatal(err)
			}
		}
		status, err := heartbeat.NewManagedHeartbeatStatusService(db)
		if err != nil {
			t.Fatal(err)
		}
		fixture.status, fixture.wakeEvents = status, db
		engines := map[string]*gin.Engine{
			"http": newHTTPAuthoredContextEngine(t, fixture),
			"uds":  newUDSAuthoredContextEngine(t, fixture),
		}
		for _, test := range []struct {
			path   string
			status int
			body   string
		}{
			{
				"/api/agents/coder/heartbeat/status?include_recent_wake_events=true",
				http.StatusOK, `"summary":"User heartbeat"`,
			},
			{"/api/agents/coder/heartbeat/status?workspace_id=", http.StatusBadRequest, "workspace_id is required"},
			{"/api/agents/workspace-only/heartbeat/status", http.StatusBadRequest, "workspace_id is required"},
			{"/api/agents/coder/heartbeat/status?session_id=sess-1", http.StatusNotFound, "not found"},
		} {
			responses := make(map[string]transportResponse, len(engines))
			for name, engine := range engines {
				responses[name] = performAuthoredRequest(engine, http.MethodGet, test.path, "", nil)
			}
			assertTransportParity(t, responses, test.status)
			if !bytes.Contains(responses["http"].body, []byte(test.body)) {
				t.Fatalf("status for %s = %s, want %q", test.path, responses["http"].body, test.body)
			}
			if test.status == http.StatusOK {
				var payload contract.HeartbeatStatusResponse
				if err := json.Unmarshal(responses["http"].body, &payload); err != nil {
					t.Fatal(err)
				}
				if payload.WakeState == nil || payload.WakeState.SessionID != "sess-user" ||
					len(payload.WakeEvents) != 1 || payload.WakeEvents[0].ID != "wake-sess-user" {
					t.Fatalf("status included the wrong wake state or events: %s", responses["http"].body)
				}
			}
		}

		workspaces := workspaceResolverForFixture(fixture)
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			Workspaces: workspaces, WorkspaceResolver: workspaces,
			HeartbeatStatus: status, WakeEvents: db, Sessions: authoredContextSessionManager(),
			AgentResolver: new(resourceAgentCatalog),
		}, nativeApproveAllPolicyInputs())
		userCaller := toolspkg.Scope{SessionID: "sess-user", ProfileID: store.DefaultProfileID, AgentName: agent.Name}
		for _, caller := range []toolspkg.Scope{{Operator: true}, userCaller} {
			result, err := registry.Call(t.Context(), caller, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentHeartbeatStatus,
				Input: json.RawMessage(
					`{"agent_name":"coder","include_recent_wake_events":true,"result_view":"full"}`,
				),
			})
			if err != nil {
				t.Fatalf("Heartbeat status for caller %+v: %v", caller, err)
			}
			requireNativeStructuredContains(t, result, []byte(`"summary":"User heartbeat"`))
			requireNativeStructuredContains(t, result, []byte(`"id":"wake-sess-user"`))
			requireNativeStructuredExcludes(t, result, []byte(`"sess-1"`))
		}
		_, err = registry.Call(t.Context(), userCaller, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentHeartbeatStatus,
			Input:  json.RawMessage(`{"agent_name":"workspace-only"}`),
		})
		requireToolCode(t, err, toolspkg.ErrorCodeInvalidInput)
		if !strings.Contains(err.Error(), "workspace") {
			t.Fatalf("Heartbeat status error = %v, want workspace guidance", err)
		}
	})

	t.Run("Should return equivalent stale expected digest errors over HTTP and UDS", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoredContextFixture(t)
		fixture.soul.putFn = func(context.Context, soul.PutRequest) (soul.MutationResult, error) {
			return soul.MutationResult{}, fmt.Errorf("wrapped: %w", soul.ErrAuthoringConflict)
		}
		body := `{"workspace_id":"ws-1","body":"---\nrole: Reviewer\n---\nUpdated.","expected_digest":"old"}`
		engines := map[string]*gin.Engine{
			"http": newHTTPAuthoredContextEngine(t, fixture),
			"uds":  newUDSAuthoredContextEngine(t, fixture),
		}
		responses := make(map[string]transportResponse, len(engines))
		for name, engine := range engines {
			responses[name] = performAuthoredRequest(
				engine,
				http.MethodPut,
				"/api/agents/coder/soul",
				body,
				nil,
			)
		}
		assertTransportParity(t, responses, http.StatusConflict)
	})
}

func TestAPIHeartbeatWakePrompterShutdownClosesAdmissionAndJoinsDrains(t *testing.T) {
	t.Parallel()

	events := make(chan acp.AgentEvent)
	sessions := &fakeSessionManager{
		infos: []*session.Info{{ID: "sess-api-wake", State: session.StateActive}},
		syntheticPromptHook: func(
			context.Context,
			string,
			session.SyntheticPromptOpts,
		) (<-chan acp.AgentEvent, error) {
			return events, nil
		},
	}
	lifecycleCtx, cancel := context.WithCancel(t.Context())
	prompter := &apiHeartbeatWakePrompter{
		ctx:      lifecycleCtx,
		sessions: sessions,
		logger:   discardLogger(),
		workers:  newOwnedWorkerGroup(cancel),
	}
	req := heartbeat.SyntheticWakePromptRequest{
		SessionID:   "sess-api-wake",
		WakeEventID: "wake-api",
		TurnID:      "turn-api",
	}
	if _, err := prompter.PromptHeartbeatWake(t.Context(), req); err != nil {
		t.Fatalf("PromptHeartbeatWake() error = %v", err)
	}
	if err := prompter.shutdown(t.Context()); err != nil {
		t.Fatalf("shutdown() error = %v", err)
	}
	if err := prompter.shutdown(t.Context()); err != nil {
		t.Fatalf("shutdown(retry) error = %v", err)
	}
	if _, err := prompter.PromptHeartbeatWake(t.Context(), req); err == nil {
		t.Fatal("PromptHeartbeatWake(after shutdown) error = nil, want admission failure")
	}
	if got, want := sessions.syntheticPromptCount(), 1; got != want {
		t.Fatalf("synthetic prompt count = %d, want %d", got, want)
	}
}

func TestAuthoredContextCoreRouteBehavior(t *testing.T) {
	t.Parallel()

	t.Run("Should reject Heartbeat If-Match headers before service mutation", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoredContextFixture(t)
		engine := newUDSAuthoredContextEngine(t, fixture)
		headers := map[string]string{"If-Match": `"stale"`}
		response := performAuthoredRequest(
			engine,
			http.MethodPut,
			"/api/agents/coder/heartbeat",
			`{"workspace_id":"ws-1","body":"---\nversion: 1\nsummary: ok\n---\nWake."}`,
			headers,
		)
		if response.status != http.StatusBadRequest {
			t.Fatalf("status = %d, body = %s, want %d", response.status, response.body, http.StatusBadRequest)
		}
		if fixture.heartbeat.putCalls.Load() != 0 {
			t.Fatalf("Heartbeat Put calls = %d, want 0", fixture.heartbeat.putCalls.Load())
		}
		if !bytes.Contains(response.body, []byte("expected_digest")) {
			t.Fatalf("error body = %s, want expected_digest guidance", response.body)
		}
	})

	t.Run("Should expose closed session health reason", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoredContextFixture(t)
		engine := newUDSAuthoredContextEngine(t, fixture)
		response := performAuthoredRequest(
			engine,
			http.MethodGet,
			"/api/workspaces/ws-1/sessions/sess-1/health",
			"",
			nil,
		)
		if response.status != http.StatusOK {
			t.Fatalf("status = %d, body = %s, want %d", response.status, response.body, http.StatusOK)
		}
		var payload contract.SessionHealthResponse
		if err := json.Unmarshal(response.body, &payload); err != nil {
			t.Fatalf("Unmarshal(SessionHealthResponse) error = %v", err)
		}
		if payload.Health.Health != contract.SessionHealthDead ||
			payload.Health.IneligibilityReason != contract.SessionHealthReasonDead {
			t.Fatalf("health payload = %#v, want dead closed reason", payload.Health)
		}
	})

	t.Run("Should return ineligible wake decisions as conflicts", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoredContextFixture(t)
		engine := newUDSAuthoredContextEngine(t, fixture)
		response := performAuthoredRequest(
			engine,
			http.MethodPost,
			"/api/agents/coder/heartbeat/wake",
			`{"workspace_id":"ws-1","session_id":"sess-1","source":"manual"}`,
			nil,
		)
		if response.status != http.StatusConflict {
			t.Fatalf("status = %d, body = %s, want %d", response.status, response.body, http.StatusConflict)
		}
		var payload contract.HeartbeatWakeResponse
		if err := json.Unmarshal(response.body, &payload); err != nil {
			t.Fatalf("Unmarshal(HeartbeatWakeResponse) error = %v", err)
		}
		if payload.Decision.Result != contract.HeartbeatWakeResultSkipped ||
			payload.Decision.Reason != contract.HeartbeatWakeReasonSessionUnhealthy {
			t.Fatalf("wake decision = %#v, want skipped/session_unhealthy", payload.Decision)
		}
	})
}

type transportResponse struct {
	status int
	body   []byte
}

func newAuthoredContextFixture(t *testing.T) *authoredContextFixture {
	t.Helper()

	root := t.TempDir()
	agentDir := filepath.Join(root, ".compozy", "agents", "coder")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(agentDir) error = %v", err)
	}
	agentPath := filepath.Join(agentDir, "AGENT.md")
	if err := os.WriteFile(agentPath, []byte("name: coder\nprovider: test\n"), 0o600); err != nil {
		t.Fatalf("WriteFile(AGENT.md) error = %v", err)
	}
	cfg := compozyconfig.Config{}
	cfg.Agents.Soul = compozyconfig.DefaultSoulConfig()
	cfg.Agents.Heartbeat = compozyconfig.DefaultHeartbeatConfig()
	workspace := workspacepkg.ResolvedWorkspace{
		ID: "ws-1", RootDir: root, Name: "workspace",
		WorkspaceID: "ws-1",
		Config:      cfg,
		Agents:      []compozyconfig.AgentDef{{Name: "coder", Provider: "test", SourcePath: agentPath}},
	}
	resolvedSoul := parseTestSoul(t, root, filepath.Join(agentDir, soul.FileName), cfg.Agents.Soul)
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	return &authoredContextFixture{
		workspace: workspace,
		soul: &fakeSoulAuthoring{
			validateFn: func(context.Context, soul.ValidateRequest) (soul.ValidateResult, error) {
				return soul.ValidateResult{Soul: resolvedSoul}, nil
			},
		},
		heartbeat: &fakeHeartbeatAuthoring{},
		wake: &fakeHeartbeatWake{
			wakeFn: func(context.Context, heartbeat.WakeRequest) (heartbeat.WakeDecision, error) {
				return heartbeat.WakeDecision{
					WakeEventID: "wake-1",
					Result:      heartbeat.WakeResultSkipped,
					Reason:      heartbeat.WakeReasonSessionUnhealthy,
				}, nil
			},
		},
		health: &fakeSessionHealth{
			getFn: func(context.Context, string) (heartbeat.SessionHealth, error) {
				return heartbeat.SessionHealth{
					SessionID:           "sess-1",
					WorkspaceID:         "ws-1",
					AgentName:           "coder",
					State:               heartbeat.SessionHealthStateStopped,
					Health:              heartbeat.SessionHealthDead,
					Attachable:          false,
					EligibleForWake:     false,
					IneligibilityReason: string(heartbeat.SessionHealthReasonDead),
					UpdatedAt:           now,
				}, nil
			},
		},
	}
}

func parseTestSoul(
	t *testing.T,
	workspaceRoot string,
	sourcePath string,
	cfg compozyconfig.SoulConfig,
) soul.ResolvedSoul {
	t.Helper()

	content := []byte(strings.Join([]string{
		"---",
		"version: 1",
		"role: Reviewer",
		"tone:",
		"  - direct",
		"principles:",
		"  - protect correctness",
		"---",
		"Stay precise.",
	}, "\n"))
	resolved, err := soul.Parse(t.Context(), soul.ParseRequest{
		SourcePath:    sourcePath,
		WorkspaceRoot: workspaceRoot,
		Content:       content,
		Config:        cfg,
	})
	if err != nil {
		t.Fatalf("soul.Parse() error = %v", err)
	}
	return resolved
}

func newHTTPAuthoredContextEngine(t *testing.T, fixture *authoredContextFixture) *gin.Engine {
	t.Helper()

	engine := gin.New()
	_, err := httpapi.New(
		httpapi.WithEngine(engine),
		httpapi.WithSessionManager(authoredContextSessionManager()),
		httpapi.WithTaskService(&testutil.StubTaskManager{}),
		httpapi.WithObserver(testutil.StubObserver{}),
		httpapi.WithWorkspaceResolver(workspaceResolverForFixture(fixture)),
		httpapi.WithSoulAuthoring(fixture.soul),
		httpapi.WithHeartbeatAuthoring(fixture.heartbeat),
		httpapi.WithHeartbeatStatus(fixture.status),
		httpapi.WithHeartbeatWakeEventReader(fixture.wakeEvents),
		httpapi.WithHeartbeatWake(fixture.wake),
		httpapi.WithSessionHealthReader(fixture.health),
	)
	if err != nil {
		t.Fatalf("httpapi.New() error = %v", err)
	}
	return engine
}

func newUDSAuthoredContextEngine(t *testing.T, fixture *authoredContextFixture) *gin.Engine {
	t.Helper()

	engine := gin.New()
	socketPath := filepath.Join(
		os.TempDir(),
		fmt.Sprintf("compozy-%d-%d.sock", os.Getpid(), time.Now().UnixNano()),
	)
	t.Cleanup(func() {
		if err := os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Remove(%q) error = %v", socketPath, err)
		}
	})
	_, err := udsapi.New(
		udsapi.WithEngine(engine),
		udsapi.WithSocketPath(socketPath),
		udsapi.WithSessionManager(authoredContextSessionManager()),
		udsapi.WithTaskService(&testutil.StubTaskManager{}),
		udsapi.WithObserver(testutil.StubObserver{}),
		udsapi.WithWorkspaceResolver(workspaceResolverForFixture(fixture)),
		udsapi.WithSoulAuthoring(fixture.soul),
		udsapi.WithHeartbeatAuthoring(fixture.heartbeat),
		udsapi.WithHeartbeatStatus(fixture.status),
		udsapi.WithHeartbeatWakeEventReader(fixture.wakeEvents),
		udsapi.WithHeartbeatWake(fixture.wake),
		udsapi.WithSessionHealthReader(fixture.health),
	)
	if err != nil {
		t.Fatalf("udsapi.New() error = %v", err)
	}
	return engine
}

func workspaceResolverForFixture(fixture *authoredContextFixture) testutil.StubWorkspaceService {
	return testutil.StubWorkspaceService{
		ResolveUserFn: func(_ context.Context, profileID string) (workspacepkg.ResolvedWorkspace, error) {
			if fixture.userWorkspace == nil || profileID != fixture.userWorkspace.ProfileID {
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrUserScopeUnsupported
			}
			return *fixture.userWorkspace, nil
		},
		ResolveFn: func(ctx context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
			if err := ctx.Err(); err != nil {
				return workspacepkg.ResolvedWorkspace{}, err
			}
			if strings.TrimSpace(ref) != "ws-1" {
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
			}
			return fixture.workspace, nil
		},
	}
}

func authoredContextSessionManager() *testutil.StubSessionManager {
	return &testutil.StubSessionManager{
		StatusFn: func(ctx context.Context, id string) (*session.Info, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if strings.TrimSpace(id) == "sess-user" {
				return &session.Info{
					ID: "sess-user", ProfileID: store.DefaultProfileID, AgentName: "coder", State: session.StateActive,
				}, nil
			}
			if strings.TrimSpace(id) != "sess-1" {
				return nil, session.ErrSessionNotFound
			}
			return &session.Info{
				ID:          "sess-1",
				WorkspaceID: "ws-1",
				ProfileID:   store.DefaultProfileID,
				AgentName:   "coder",
			}, nil
		},
	}
}

func performAuthoredRequest(
	engine http.Handler,
	method string,
	path string,
	body string,
	headers map[string]string,
) transportResponse {
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequestWithContext(context.Background(), method, path, reader)
	request.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return transportResponse{status: recorder.Code, body: recorder.Body.Bytes()}
}

func assertTransportParity(t *testing.T, responses map[string]transportResponse, expectedStatus int) {
	t.Helper()

	httpResponse, ok := responses["http"]
	if !ok {
		t.Fatal("missing http response")
	}
	udsResponse, ok := responses["uds"]
	if !ok {
		t.Fatal("missing uds response")
	}
	if httpResponse.status != expectedStatus || udsResponse.status != expectedStatus {
		t.Fatalf(
			"statuses = http:%d uds:%d, want %d; bodies http=%s uds=%s",
			httpResponse.status,
			udsResponse.status,
			expectedStatus,
			httpResponse.body,
			udsResponse.body,
		)
	}
	if !bytes.Equal(httpResponse.body, udsResponse.body) {
		t.Fatalf("HTTP/UDS bodies differ:\nhttp: %s\nuds:  %s", httpResponse.body, udsResponse.body)
	}
}
