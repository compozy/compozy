package core_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

func TestWorkspaceUnknownConfigKeys(t *testing.T) {
	t.Parallel()
	for _, route := range []struct{ method, path, body string }{
		{http.MethodPost, "/workspaces", `{"root_dir":"/project"}`},
		{http.MethodPost, "/workspaces/resolve", `{"path":"/project"}`},
		{http.MethodGet, "/workspaces/ws_alpha", ""},
	} {
		t.Run("Should return actionable config rejection for "+route.method+" "+route.path, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			configPath := filepath.Join(root, ".compozy", "config.toml")
			if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(configPath, []byte("[defaults]\nide = 'codex'\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			home := testutil.NewTestHomePaths(t)
			_, configErr := compozyconfig.LoadForHome(home, compozyconfig.WithWorkspaceRoot(root))
			if configErr == nil {
				t.Fatal("expected invalid workspace configuration")
			}
			fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, testutil.StubObserver{},
				testutil.StubWorkspaceService{
					RegisterFn: func(context.Context, workspacepkg.RegisterOptions) (workspacepkg.Workspace, error) {
						return workspacepkg.Workspace{}, configErr
					},
					ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
						return workspacepkg.ResolvedWorkspace{}, configErr
					},
					ResolveOrRegisterFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
						return workspacepkg.ResolvedWorkspace{}, configErr
					},
				})
			resp := performRequest(t, fixture.Engine, route.method, route.path, []byte(route.body))
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, resp, &payload)
			if resp.Code != http.StatusUnprocessableEntity || payload.Code != "workspace_config_invalid" ||
				payload.ConfigPath != configPath || !slices.Equal(payload.UnknownKeys, []string{"defaults.ide"}) {
				t.Fatalf("response = %d %#v", resp.Code, payload)
			}
			if !strings.Contains(payload.Error, "rename or remove this file") {
				t.Fatalf("missing remediation: %s", payload.Error)
			}
			masked := core.ErrorPayloadForStatus(http.StatusInternalServerError, configErr, true)
			if !reflect.DeepEqual(masked, payload) {
				t.Fatalf("HTTP masked payload = %#v, want shared payload %#v", masked, payload)
			}
		})
	}
}

func TestWorkspaceHandlersDelegateToService(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (handlerFixture, workspacepkg.Workspace, workspacepkg.ResolvedWorkspace, *bool, *bool, *bool, string, string) {
		t.Helper()

		rootDir := filepath.Join(t.TempDir(), "root dir")
		addDir := filepath.Join(t.TempDir(), "add dir")
		if err := os.MkdirAll(rootDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(rootDir) error = %v", err)
		}
		if err := os.MkdirAll(addDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(addDir) error = %v", err)
		}
		workspace := workspacepkg.Workspace{
			ID:             "ws_alpha",
			RootDir:        rootDir,
			AdditionalDirs: []string{addDir},
			Name:           "alpha",
			DefaultAgent:   "coder",

			CreatedAt: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2026, 4, 3, 12, 1, 0, 0, time.UTC),
		}
		resolved := workspacepkg.ResolvedWorkspace{
			Workspace: workspace, WorkspaceID: workspace.ID,
			Config: compozyconfig.Config{
				Providers: map[string]compozyconfig.ProviderConfig{
					"alpha": {Command: "alpha --acp"},
				},
			},
			Agents: []compozyconfig.AgentDef{{
				Name:     "coder",
				Provider: "fake",
				Prompt:   "hello",
			}},
			Skills: []workspacepkg.SkillPath{{
				Dir:    filepath.Join(rootDir, ".skills", "build"),
				Source: "workspace",
			}},
		}
		updateCalled := false
		deleteCalled := false
		resolveCalled := false
		workspaces := testutil.StubWorkspaceService{
			RegisterFn: func(_ context.Context, opts workspacepkg.RegisterOptions) (workspacepkg.Workspace, error) {
				if opts.RootDir != rootDir || len(opts.AdditionalDirs) != 1 ||
					opts.AdditionalDirs[0] != addDir || opts.DefaultAgent != "coder" {
					t.Fatalf("Register opts = %#v", opts)
				}
				return workspace, nil
			},
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
				return []workspacepkg.Workspace{workspace}, nil
			},
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspace, nil
			},
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return resolved, nil
			},
			UpdateFn: func(_ context.Context, id string, opts workspacepkg.UpdateOptions) error {
				updateCalled = true
				if id != workspace.ID || opts.Name == nil || *opts.Name != "beta" {
					t.Fatalf("Update call = %q %#v", id, opts)
				}

				return nil
			},
			UnregisterFn: func(_ context.Context, id string) error {
				deleteCalled = true
				if id != workspace.ID {
					t.Fatalf("Unregister id = %q, want %q", id, workspace.ID)
				}
				return nil
			},
			ResolveOrRegisterFn: func(_ context.Context, path string) (workspacepkg.ResolvedWorkspace, error) {
				resolveCalled = true
				if path != rootDir {
					t.Fatalf("ResolveOrRegister path = %q, want %q", path, rootDir)
				}
				return resolved, nil
			},
		}
		manager := &testutil.StubSessionManager{
			ListForWorkspaceFn: func(_ context.Context, workspaceID string, _ store.ReadScope) ([]*session.Info, error) {
				if workspaceID != workspace.ID {
					t.Fatalf("ListForWorkspace id = %q, want %q", workspaceID, workspace.ID)
				}
				info := testutil.NewSessionInfo("sess-a")
				info.WorkspaceID = workspace.ID
				info.State = session.StateStopped
				return []*session.Info{info}, nil
			},
		}

		return newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			workspaces,
		), workspace, resolved, &updateCalled, &deleteCalled, &resolveCalled, rootDir, addDir
	}

	t.Run("Should create a workspace", func(t *testing.T) {
		t.Parallel()

		fixture, _, _, _, _, _, rootDir, addDir := setup(t)
		createBody, err := json.Marshal(contract.CreateWorkspaceRequest{
			RootDir:      rootDir,
			AddDirs:      []string{addDir},
			Name:         "alpha",
			DefaultAgent: "coder",
		})
		if err != nil {
			t.Fatalf("json.Marshal(create workspace request) error = %v", err)
		}
		createResp := performRequest(t, fixture.Engine, http.MethodPost, "/workspaces", createBody)
		if createResp.Code != http.StatusCreated {
			t.Fatalf("create workspace status = %d, want %d", createResp.Code, http.StatusCreated)
		}

		var payload struct {
			Workspace contract.WorkspacePayload `json:"workspace"`
		}
		testutil.DecodeJSONResponse(t, createResp, &payload)
		if payload.Workspace.RootDir != rootDir || len(payload.Workspace.AddDirs) != 1 ||
			payload.Workspace.AddDirs[0] != addDir {
			t.Fatalf("create workspace payload = %#v", payload.Workspace)
		}
	})

	t.Run("Should return default agent validation as a bad request", func(t *testing.T) {
		t.Parallel()

		rootDir := t.TempDir()
		validationMessage := `agent name "audio designer" must start with a lowercase letter, use only lowercase letters, numbers, hyphens, or underscores, and be at most 106 characters`
		validationErr := fmt.Errorf(
			"%w: %w",
			workspacepkg.ErrWorkspaceValidation,
			compozyconfig.ValidationError{
				Path:    "workspace.default_agent",
				Message: validationMessage,
			},
		)
		registerCalled := false
		workspaces := testutil.StubWorkspaceService{
			RegisterFn: func(context.Context, workspacepkg.RegisterOptions) (workspacepkg.Workspace, error) {
				registerCalled = true
				return workspacepkg.Workspace{}, validationErr
			},
		}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			workspaces,
		)

		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces",
			[]byte(`{"root_dir":"`+rootDir+`","name":"invalid-default-agent","default_agent":"audio designer"}`),
		)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body.String())
		}
		if !registerCalled {
			t.Fatal("Register() was not called")
		}

		var payload contract.ErrorPayload
		testutil.DecodeJSONResponse(t, response, &payload)
		wantError := "workspace validation failed: workspace.default_agent " + validationMessage
		if payload.Error != wantError {
			t.Fatalf("error = %q, want %q", payload.Error, wantError)
		}
	})

	t.Run("Should list workspaces", func(t *testing.T) {
		t.Parallel()

		fixture, _, _, _, _, _, _, _ := setup(t)
		listResp := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces", nil)
		if listResp.Code != http.StatusOK {
			t.Fatalf("list workspaces status = %d, want %d", listResp.Code, http.StatusOK)
		}

		var payload struct {
			Workspaces []contract.WorkspacePayload `json:"workspaces"`
		}
		testutil.DecodeJSONResponse(t, listResp, &payload)
		if len(payload.Workspaces) != 1 || payload.Workspaces[0].ID != "ws_alpha" {
			t.Fatalf("list workspaces payload = %#v", payload.Workspaces)
		}
	})

	// Invariant: a missing root omits profile providers without reporting a resolver failure.
	// Owner: workspace detail HTTP projection. Suite: TestWorkspaceHandlersDelegateToService.
	t.Run("Should retain missing workspace details and sessions", func(t *testing.T) {
		t.Parallel()
		fixture, workspace, _, _, _, _, _, _ := setup(t)
		fixture.Handlers.Workspaces = testutil.StubWorkspaceService{
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) { return workspace, nil },
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceRootMissing
			},
		}
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/"+workspace.ID+"?include_profile_providers=true",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("missing workspace = %d %s", response.Code, response.Body)
		}
		var payload contract.WorkspaceDetailPayload
		testutil.DecodeJSONResponse(t, response, &payload)
		if !payload.Workspace.RootMissing || len(payload.Sessions) != 1 || len(payload.Agents) != 0 ||
			payload.ProfileProviders != nil || payload.ProfileProvidersUnavailable {
			t.Fatalf("missing details = %#v", payload)
		}
	})

	// Invariant: a phone reads the workspace registration, never the settings data of the detail.
	// Owner: workspace detail HTTP projection. Suite: TestWorkspaceHandlersDelegateToService.
	t.Run("Should answer a phone with the workspace registration only", func(t *testing.T) {
		t.Parallel()
		fixture, workspace, _, _, _, _, _, _ := setup(t)
		request := testutil.NewRequest(
			t,
			http.MethodGet,
			"/workspaces/"+workspace.ID+"?registration_only=false&include_sessions=true",
			http.NoBody,
		).WithContext(testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions))
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("phone workspace = %d %s", response.Code, response.Body)
		}
		var payload map[string]json.RawMessage
		testutil.DecodeJSONResponse(t, response, &payload)
		if _, found := payload["workspace"]; !found || len(payload) != 1 {
			t.Fatalf("phone workspace fields = %v, want only workspace", slices.Collect(maps.Keys(payload)))
		}
	})

	t.Run("Should get a workspace with sessions", func(t *testing.T) {
		t.Parallel()

		fixture, workspace, resolved, _, _, _, _, _ := setup(t)
		resolved.WorkspaceID = "metadata-alpha"
		var refuseProfileProviders bool
		fixture.Handlers.Workspaces = testutil.StubWorkspaceService{
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) { return resolved, nil },
			GetFn:     func(context.Context, string) (workspacepkg.Workspace, error) { return workspace, nil },
			ResolveForProfileFn: func(_ context.Context, id, profile string) (workspacepkg.ResolvedWorkspace, error) {
				if id != workspace.ID || profile != "marketing" {
					t.Fatalf("resolve provider scope = %q, %q", id, profile)
				}
				if refuseProfileProviders {
					return workspacepkg.ResolvedWorkspace{}, fmt.Errorf("profile config unavailable")
				}
				profileWorkspace := resolved
				profileWorkspace.Config.Providers = map[string]compozyconfig.ProviderConfig{
					"marketing-runtime": {Command: "marketing-runtime --acp"},
				}
				return profileWorkspace, nil
			},
		}
		fixture.Handlers.Profiles = sessionProfileServiceStub{}
		sessionReads := 0
		fixture.Handlers.Sessions = &testutil.StubSessionManager{
			ListForWorkspaceFn: func(_ context.Context, id string, _ store.ReadScope) ([]*session.Info, error) {
				sessionReads++
				if id != workspace.ID {
					t.Fatalf("workspace id = %s", id)
				}
				own := testutil.NewSessionInfo("own")
				own.WorkspaceID = workspace.ID
				other := testutil.NewSessionInfo("other-profile")
				other.WorkspaceID = workspace.ID
				other.ProfileID = "profile-marketing"
				return []*session.Info{own, other}, nil
			},
		}
		// Invariant: profile providers are opt-in and an overlay failure preserves workspace detail.
		// Owner: HTTP workspace detail. Suite: TestWorkspaceHandlersDelegateToService.
		for _, scope := range []struct {
			name, query      string
			want             []string
			profileProviders bool
			refuse           bool
		}{
			{"Should include all profile owners", "?all_profiles=true", []string{"other-profile", "own"}, false, false},
			{"Should scope sessions and keep default providers", "?profile=marketing", []string{"other-profile"}, false, false},
			{"Should add profile providers on request", "?profile=marketing&include_profile_providers=true", []string{"other-profile"}, true, false},
			{"Should omit unavailable profile providers", "?profile=marketing&include_profile_providers=true", []string{"other-profile"}, false, true},
			{"Should keep sessions when asked for them", "?all_profiles=true&include_sessions=true", []string{"other-profile", "own"}, false, false},
			{"Should skip the session read when sessions are declined", "?all_profiles=true&include_sessions=false", []string{}, false, false},
		} {
			t.Run(scope.name, func(t *testing.T) {
				refuseProfileProviders = scope.refuse
				sessionReads = 0
				response := performRequest(
					t,
					fixture.Engine,
					http.MethodGet,
					"/workspaces/"+workspace.ID+scope.query,
					nil,
				)
				if response.Code != http.StatusOK {
					t.Fatalf("scoped workspace = %d %s", response.Code, response.Body)
				}
				var payload contract.WorkspaceDetailPayload
				testutil.DecodeJSONResponse(t, response, &payload)
				hasProvider := func(name string) bool {
					return slices.ContainsFunc(
						payload.Providers,
						func(provider contract.SessionProviderOptionPayload) bool {
							return provider.Name == name
						},
					)
				}
				if !hasProvider("alpha") || hasProvider("marketing-runtime") {
					t.Fatalf("provider options = %#v, want alpha", payload.Providers)
				}
				if payload.ProfileProvidersUnavailable != scope.refuse {
					t.Fatalf(
						"profile provider projection failure flag = %t, want %t",
						payload.ProfileProvidersUnavailable,
						scope.refuse,
					)
				}
				if scope.profileProviders {
					if payload.ProfileProviders == nil || !slices.ContainsFunc(
						*payload.ProfileProviders,
						func(provider contract.SessionProviderOptionPayload) bool { return provider.Name == "marketing-runtime" },
					) {
						t.Fatalf("profile providers = %v, want marketing-runtime", payload.ProfileProviders)
					}
				} else if payload.ProfileProviders != nil {
					t.Fatalf("profile providers = %v, want omitted", *payload.ProfileProviders)
				}
				ids := make([]string, 0, len(payload.Sessions))
				for _, item := range payload.Sessions {
					ids = append(ids, item.ID)
				}
				slices.Sort(ids)
				if !slices.Equal(ids, scope.want) {
					t.Fatalf("session owners = %v, want %v", ids, scope.want)
				}
				if wantRead := len(scope.want) > 0; (sessionReads > 0) != wantRead {
					t.Fatalf("session catalog reads = %d, want a read: %t", sessionReads, wantRead)
				}
			})
		}

		if refused := performRequest(
			t, fixture.Engine, http.MethodGet, "/workspaces/"+workspace.ID+"?include_sessions=maybe", nil,
		); refused.Code != http.StatusBadRequest {
			t.Fatalf("invalid include_sessions status = %d, want %d", refused.Code, http.StatusBadRequest)
		}

		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/"+workspace.ID, nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("get workspace status = %d, want %d", getResp.Code, http.StatusOK)
		}

		var getPayload contract.WorkspaceDetailPayload
		testutil.DecodeJSONResponse(t, getResp, &getPayload)
		if len(getPayload.Sessions) != 1 || getPayload.Sessions[0].WorkspaceID != workspace.ID {
			t.Fatalf("sessions payload = %#v", getPayload.Sessions)
		}
		if sessionPayload := getPayload.Sessions[0]; sessionPayload.ProfileID != store.DefaultProfileID ||
			sessionPayload.ProfileName != "default" {
			t.Fatalf("workspace session profile owner = %#v, want default identity", sessionPayload)
		}
		expectedProviders := core.SessionProviderOptionPayloadsFromConfig(&resolved.Config)
		if got, want := len(getPayload.Providers), len(expectedProviders); got != want {
			t.Fatalf("len(providers) = %d, want %d (%#v)", got, want, getPayload.Providers)
		}
		for i, want := range expectedProviders {
			if got := getPayload.Providers[i]; !reflect.DeepEqual(got, want) {
				t.Fatalf("providers[%d] = %#v, want %#v", i, got, want)
			}
		}
	})

	t.Run("Should merge projected catalog agents into workspace detail", func(t *testing.T) {
		t.Parallel()

		fixture, workspace, _, _, _, _, _, _ := setup(t)
		fixture.Handlers.AgentCatalog = stubAgentCatalog{
			agents: []compozyconfig.AgentDef{
				{
					Name:     "coder",
					Provider: "catalog-should-not-win",
					Prompt:   "global duplicate",
				},
				{
					Name:     "qa-extension-agent",
					Provider: "codex",
					Prompt:   "extension agent",
				},
				{
					Name:     "onboarding",
					Provider: "codex",
					Prompt:   "internal onboarding",
				},
			},
		}

		getResp := performRequest(t, fixture.Engine, http.MethodGet, "/workspaces/"+workspace.ID, nil)
		if getResp.Code != http.StatusOK {
			t.Fatalf("get workspace status = %d, want %d", getResp.Code, http.StatusOK)
		}

		var getPayload contract.WorkspaceDetailPayload
		testutil.DecodeJSONResponse(t, getResp, &getPayload)
		if got, want := len(getPayload.Agents), 3; got != want {
			t.Fatalf("len(agents) = %d, want %d: %#v", got, want, getPayload.Agents)
		}
		if got, want := getPayload.Agents[0].Name, "coder"; got != want {
			t.Fatalf("agents[0].name = %q, want %q", got, want)
		}
		if got, want := getPayload.Agents[0].Provider, "fake"; got != want {
			t.Fatalf("agents[0].provider = %q, want workspace-scoped provider %q", got, want)
		}
		if got, want := getPayload.Agents[1].Name, "onboarding"; got != want {
			t.Fatalf("agents[1].name = %q, want %q", got, want)
		}
		if got, want := getPayload.Agents[2].Name, "qa-extension-agent"; got != want {
			t.Fatalf("agents[2].name = %q, want %q", got, want)
		}
	})

	t.Run("Should update a workspace via the service", func(t *testing.T) {
		t.Parallel()

		fixture, workspace, _, updateCalled, _, _, _, _ := setup(t)
		updateResp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/workspaces/"+workspace.ID,
			[]byte(`{"name":"beta"}`),
		)
		if updateResp.Code != http.StatusOK || !*updateCalled {
			t.Fatalf("update status=%d called=%v", updateResp.Code, *updateCalled)
		}

		var payload struct {
			Workspace contract.WorkspacePayload `json:"workspace"`
		}
		testutil.DecodeJSONResponse(t, updateResp, &payload)
		if payload.Workspace.Name != "alpha" {
			t.Fatalf("update workspace payload = %#v", payload.Workspace)
		}
	})

	t.Run("Should delete a workspace via the service", func(t *testing.T) {
		t.Parallel()

		fixture, workspace, _, _, deleteCalled, _, _, _ := setup(t)
		fixture.Handlers.Sessions = &testutil.StubSessionManager{
			ListAllFn: func(context.Context) ([]*session.Info, error) {
				t.Fatal("DeleteWorkspace() called Sessions.ListAll")
				return nil, nil
			},
			DeleteFn: func(context.Context, string) error {
				t.Fatal("DeleteWorkspace() called Sessions.Delete")
				return nil
			},
		}
		deleteResp := performRequest(t, fixture.Engine, http.MethodDelete, "/workspaces/"+workspace.ID, nil)
		if deleteResp.Code != http.StatusNoContent || !*deleteCalled {
			t.Fatalf("delete status=%d called=%v", deleteResp.Code, *deleteCalled)
		}
	})

	t.Run("Should resolve a workspace path via the service", func(t *testing.T) {
		t.Parallel()

		fixture, _, _, _, _, resolveCalled, rootDir, _ := setup(t)
		resolveBody, err := json.Marshal(contract.ResolveWorkspaceRequest{Path: rootDir})
		if err != nil {
			t.Fatalf("json.Marshal(resolve workspace request) error = %v", err)
		}
		resolveResp := performRequest(t, fixture.Engine, http.MethodPost, "/workspaces/resolve", resolveBody)
		if resolveResp.Code != http.StatusOK || !*resolveCalled {
			t.Fatalf("resolve status=%d called=%v", resolveResp.Code, *resolveCalled)
		}

		var payload struct {
			Workspace contract.WorkspacePayload `json:"workspace"`
		}
		testutil.DecodeJSONResponse(t, resolveResp, &payload)
		if payload.Workspace.RootDir != rootDir {
			t.Fatalf("resolve workspace payload = %#v", payload.Workspace)
		}
	})
}

func TestWorkspaceUpdateSupportsAddDirsAndDefaultAgent(t *testing.T) {
	t.Parallel()

	t.Run("Should update add_dirs and default_agent", func(t *testing.T) {
		t.Parallel()

		rootDir := t.TempDir()
		addDir := t.TempDir()
		workspace := workspacepkg.Workspace{ID: "ws_alpha", RootDir: rootDir, Name: "alpha"}
		var captured workspacepkg.UpdateOptions
		workspaces := testutil.StubWorkspaceService{
			GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
				return workspace, nil
			},
			UpdateFn: func(_ context.Context, _ string, opts workspacepkg.UpdateOptions) error {
				captured = opts
				return nil
			},
		}
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, testutil.StubObserver{}, workspaces)

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPatch,
			"/workspaces/ws_alpha",
			[]byte(`{"add_dirs":["`+addDir+`"],"default_agent":"coder"}`),
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("update add_dirs/default_agent status = %d, want %d", resp.Code, http.StatusOK)
		}
		if captured.AdditionalDirs == nil || len(*captured.AdditionalDirs) != 1 ||
			(*captured.AdditionalDirs)[0] != addDir {
			t.Fatalf("captured add dirs = %#v", captured.AdditionalDirs)
		}
		if captured.DefaultAgent == nil || *captured.DefaultAgent != "coder" {
			t.Fatalf("captured default agent = %#v", captured.DefaultAgent)
		}
	})
}

func TestUserWorkspaceReferenceGuard(t *testing.T) {
	t.Parallel()
	t.Run("Should admit User workspace surfaces while rejecting worktrees", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		router := gin.New()
		router.Use(fixture.Handlers.WorkspaceReferenceGuard)
		for _, surface := range []string{
			"loops", "loop-runs", "loop-requests", "terminals", "goal", "session-order",
			"browsers", "browser-profiles", "browser-vault-policies", "browser-artifacts",
			"browser-journal", "browser-servers",
		} {
			path := "/workspaces/:workspace_id/" + surface
			router.GET(path, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			for _, suffix := range []string{"", "?worktree=feature"} {
				resp := performRequest(t, router, http.MethodGet, "/workspaces/@user/"+surface+suffix, nil)
				expected := http.StatusNoContent
				if suffix != "" {
					expected = http.StatusBadRequest
				}
				if resp.Code != expected {
					t.Fatalf("%s%s = %d", surface, suffix, resp.Code)
				}
			}
		}
	})

	t.Run("Should admit User selectors on agent, task, automation and Home reads", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		router := gin.New()
		router.Use(fixture.Handlers.WorkspaceReferenceGuard)
		for _, path := range []string{"/agents", "/agents/:name", "/agent-instances", "/tasks", "/automation/runs", "/observe/overview",
			"/browser/engine",
		} {
			router.GET(path, func(c *gin.Context) { c.Status(http.StatusNoContent) })
		}
		for _, target := range []string{
			"/agents?workspace=@user", "/agents/coder?workspace=@user", "/agent-instances?workspace=@user", "/tasks?workspace=@user",
			"/automation/runs?workspace_id=@user", "/observe/overview?workspace=@user", "/browser/engine?workspace_id=@user",
		} {
			if resp := performRequest(t, router, http.MethodGet, target, nil); resp.Code != http.StatusNoContent {
				t.Fatalf("%s = %d, want the User selector admitted", target, resp.Code)
			}
		}
	})

	for _, tc := range []struct{ path, code string }{
		{"/workspaces/@user", "user_scope_unsupported"},
		{"/workspaces/@user/worktrees", "user_scope_worktree_unsupported"},
		{"/catalog?workspace=@user", "user_scope_unsupported"},
		{"/catalog?workspace_id=@user&worktree=feature", "user_scope_worktree_unsupported"},
	} {
		t.Run("Should reject unsupported User reference "+tc.path, func(t *testing.T) {
			t.Parallel()
			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			router := gin.New()
			router.Use(fixture.Handlers.WorkspaceReferenceGuard)
			for _, path := range []string{"/workspaces/:workspace_id", "/workspaces/:workspace_id/worktrees", "/catalog"} {
				router.GET(path, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			}
			resp := performRequest(t, router, http.MethodGet, tc.path, nil)
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, resp, &payload)
			if resp.Code != http.StatusBadRequest || payload.Code != tc.code {
				t.Fatalf("response = %d %#v", resp.Code, payload)
			}
		})
	}
}

func TestUserSessionWorktreeReference(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a User worktree before resolving the workspace", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/sessions",
			[]byte(`{"workspace":"@user","agent_name":"general","worktree":"feature"}`),
		)
		var payload contract.ErrorPayload
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusBadRequest || payload.Code != "user_scope_worktree_unsupported" {
			t.Fatalf("response = %d %#v", resp.Code, payload)
		}
	})
}

func TestUserSessionScopeConflict(t *testing.T) {
	t.Run("Should reject conflicting scope before workspace or worktree resolution", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		router := gin.New()
		router.POST("/api/sessions", fixture.Handlers.CreateSession)
		for _, body := range []string{`{"scope":"user","workspace":"ws-a"}`, `{"scope":"user","worktree":"wt-a"}`, `{"scope":"user","new_worktree":{}}`, `{"scope":"user","workspace_path":"/tmp"}`} {
			resp := performRequest(t, router, http.MethodPost, "/api/sessions", []byte(body))
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, resp, &payload)
			if resp.Code != http.StatusBadRequest || payload.Code != "session_create_scope_conflict" {
				t.Fatalf("response=%d %+v", resp.Code, payload)
			}
		}
	})
}

func TestUserSessionCreate(t *testing.T) {
	t.Run("Should create a User session without resolving a registered workspace", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{
			CreateAcceptedFn: func(_ context.Context, optsInput *session.CreateAcceptedOpts) (*session.Info, error) {
				opts := *optsInput

				if opts.Session.Scope != workspacepkg.ScopeUser || opts.Session.Workspace != "" ||
					opts.Session.WorkspacePath != "" {
					t.Fatalf("opts=%+v", opts)
				}
				return &session.Info{
					ID:        "sess-user",
					ProfileID: store.DefaultProfileID,
					State:     session.StateActive,
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		router := gin.New()
		router.POST("/api/sessions", fixture.Handlers.CreateSession)
		resp := performRequest(
			t,
			router,
			http.MethodPost,
			"/api/sessions",
			[]byte(`{"scope":"user","agent_name":"general"}`),
		)
		var payload contract.SessionResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusCreated || payload.Session.Scope != "user" || payload.Session.WorkspaceID != "" {
			t.Fatalf("response=%d %+v", resp.Code, payload)
		}
	})
}

func TestUserLogsReferenceGuard(t *testing.T) {
	t.Parallel()
	t.Run("Should admit explicit User logs and preserve the selector", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		router := gin.New()
		router.Use(fixture.Handlers.WorkspaceReferenceGuard)
		router.GET("/logs", func(c *gin.Context) {
			query, err := core.ParseLogsQuery(c)
			if err != nil {
				t.Fatal(err)
			}
			c.JSON(http.StatusOK, gin.H{"workspace": query.WorkspaceID})
		})
		resp := performRequest(t, router, http.MethodGet, "/logs?workspace_id=@user", nil)
		var payload struct {
			Workspace string `json:"workspace"`
		}
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusOK || payload.Workspace != workspaceaccess.UserSelector {
			t.Fatalf("response = %d %#v", resp.Code, payload)
		}
	})
}

func TestUserSessionRouteAllProfilesRead(t *testing.T) {
	t.Parallel()
	t.Run("Should read one User session under the all-profiles lens through its own profile", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id != "sess-user" {
				return nil, session.ErrSessionNotFound
			}
			return &session.Info{
				ID:        id,
				ProfileID: store.DefaultProfileID,
				AgentName: "coder",
				State:     session.StateStopped,
			}, nil
		}}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/@user/sessions/sess-user?all_profiles=true",
			nil,
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("GET User session (all_profiles) = %d %s, want 200", resp.Code, resp.Body.String())
		}
	})
}

func TestWorkspaceArchiveHandlers(t *testing.T) {
	t.Run("Should return typed blockers without changing the workspace", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				SetArchivedFn: func(_ context.Context, ref string, archived bool) (workspacepkg.Workspace, error) {
					if ref != "ws_archive" || !archived {
						t.Fatalf("archive target = %q %v", ref, archived)
					}
					return workspacepkg.Workspace{}, &workspacepkg.BusyError{Blockers: []workspacepkg.ArchiveBlocker{
						{Kind: "session", ID: "sess_busy", Name: "Working"},
					}}
				},
			},
		)
		resp := performRequest(t, fixture.Engine, http.MethodPost, "/workspaces/ws_archive/archive", nil)
		var payload contract.ErrorPayload
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusConflict || payload.Code != "workspace_busy" ||
			len(payload.Blockers) != 1 || payload.Blockers[0].ID != "sess_busy" {
			t.Fatalf("response = %d %#v", resp.Code, payload)
		}
	})
	t.Run("Should separate active and archived catalogs and restore the same identity", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
					return []workspacepkg.Workspace{{ID: "ws_active"}, {ID: "ws_archive", ArchivedAt: &at}}, nil
				},
				SetArchivedFn: func(_ context.Context, ref string, archived bool) (workspacepkg.Workspace, error) {
					if archived {
						t.Fatal("unarchive requested archive")
					}
					return workspacepkg.Workspace{ID: ref}, nil
				},
			},
		)
		for _, test := range []struct{ path, id string }{
			{"/workspaces", "ws_active"}, {"/workspaces?archived=true", "ws_archive"},
		} {
			resp := performRequest(t, fixture.Engine, http.MethodGet, test.path, nil)
			var payload contract.WorkspacesResponse
			testutil.DecodeJSONResponse(t, resp, &payload)
			if resp.Code != http.StatusOK || len(payload.Workspaces) != 1 || payload.Workspaces[0].ID != test.id {
				t.Fatalf("catalog = %d %#v", resp.Code, payload)
			}
		}
		resp := performRequest(t, fixture.Engine, http.MethodPost, "/workspaces/ws_archive/unarchive", nil)
		var payload contract.WorkspaceResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusOK || payload.Workspace.ID != "ws_archive" || payload.Workspace.ArchivedAt != nil {
			t.Fatalf("unarchive = %d %#v", resp.Code, payload)
		}
	})
}

type mobileWorkspaceLayoutManager struct {
	*testutil.StubSessionManager
	core.WorkspaceLayoutManager
	layout store.WorkspaceLayout
}

func (m mobileWorkspaceLayoutManager) WorkspaceLayout(context.Context, string) (store.WorkspaceLayout, error) {
	return m.layout, nil
}

// Invariant: the phone picker lists the open workspaces in the profile's desktop order, with the
// workspace of the latest session first. The edit time of a workspace never counts as its use.
// Owning layer: api/core mobile session options.
func TestMobileSessionOptionsWorkspaces(t *testing.T) {
	t.Parallel()

	older := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	latest := time.Date(2026, 4, 2, 9, 0, 0, 0, time.UTC)
	registered := []workspacepkg.Workspace{
		{ID: "ws_unplaced", Name: "unplaced", UpdatedAt: latest.Add(time.Hour)},
		{ID: "ws_third", Name: "third", UpdatedAt: older},
		{ID: "ws_archived", Name: "archived", ArchivedAt: &older},
		{ID: "ws_second", Name: "second", UpdatedAt: older},
		{ID: "ws_missing", Name: "missing", RootMissing: true},
		{ID: "ws_first", Name: "first", UpdatedAt: older},
	}
	read := func(
		t *testing.T, placements []store.WorkspacePlacement, sessions ...*session.Info,
	) []contract.MobileWorkspaceOption {
		t.Helper()
		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if query.Sort != session.ListSortLastActivity || !query.AllWorkspaces ||
					query.ReadScope.AllProfiles || query.ReadScope.ProfileID == "" {
					t.Errorf("ListPage() query = %#v, want one profile by last activity", query)
				}
				return session.ListPage{Sessions: sessions}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) { return slices.Clone(registered), nil },
		})
		if placements != nil {
			fixture.Handlers.Sessions = mobileWorkspaceLayoutManager{
				StubSessionManager: manager, layout: store.WorkspaceLayout{Placements: placements},
			}
		}
		response := performRequest(t, fixture.Engine, http.MethodGet, "/mobile/session-options", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("session options status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.MobileSessionOptionsResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		return payload.Workspaces
	}
	ids := func(options []contract.MobileWorkspaceOption) []string {
		out := make([]string, 0, len(options))
		for _, option := range options {
			out = append(out, option.ID)
		}
		return out
	}
	placements := []store.WorkspacePlacement{
		{WorkspaceID: "ws_first", FolderID: "folder"},
		{WorkspaceID: "ws_second"},
		{WorkspaceID: "ws_third", Position: 1},
	}

	t.Run("Should put the last used workspace before the desktop order", func(t *testing.T) {
		t.Parallel()
		options := read(t, placements,
			&session.Info{
				ID: "sess-latest", WorkspaceID: "ws_third", UpdatedAt: older,
				Liveness: &store.SessionLivenessMeta{LastUpdateAt: &latest},
			},
			&session.Info{ID: "sess-older", WorkspaceID: "ws_first", UpdatedAt: older},
		)
		if got, want := ids(
			options,
		), []string{
			"ws_third",
			"ws_first",
			"ws_second",
			"ws_unplaced",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("workspace order = %v, want %v", got, want)
		}
		if options[0].LastUsedAt == nil || !options[0].LastUsedAt.Equal(latest) {
			t.Fatalf("last used at = %v, want %v", options[0].LastUsedAt, latest)
		}
		if options[1].LastUsedAt == nil || !options[1].LastUsedAt.Equal(older) {
			t.Fatalf("older use = %v, want %v", options[1].LastUsedAt, older)
		}
		if options[2].LastUsedAt != nil || options[3].LastUsedAt != nil {
			t.Fatalf("unused workspaces report a use: %#v", options[2:])
		}
	})

	t.Run("Should keep the desktop order before the first session", func(t *testing.T) {
		t.Parallel()
		got := ids(read(t, placements))
		if want := []string{"ws_first", "ws_second", "ws_third", "ws_unplaced"}; !slices.Equal(got, want) {
			t.Fatalf("workspace order = %v, want %v", got, want)
		}
	})

	t.Run("Should keep the registry order without a stored layout", func(t *testing.T) {
		t.Parallel()
		got := ids(read(t, nil))
		if want := []string{"ws_unplaced", "ws_third", "ws_second", "ws_first"}; !slices.Equal(got, want) {
			t.Fatalf("workspace order = %v, want %v", got, want)
		}
	})
}

// Invariant: the phone picker shows each agent with its face and the runtime that a new session
// starts on, whether the definition or the computer's defaults name that runtime.
// Owning layer: api/core mobile session options.
func TestMobileSessionOptionsAgents(t *testing.T) {
	t.Parallel()

	fixture := newHandlerFixture(
		t, &testutil.StubSessionManager{}, testutil.StubObserver{}, testutil.StubWorkspaceService{
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) { return nil, nil },
		},
	)
	fixture.Handlers.Config.Defaults.Provider = "codex"
	fixture.Handlers.Config.Defaults.Model = "gpt-5.6-terra"
	face := map[string]any{
		"version": 1, "avatar": "generated", "seed": "ledger-face", "generation": 1, "color": "#7c5cff",
	}
	fixture.Handlers.AgentCatalog = stubAgentCatalog{
		listForWorkspace: func(*workspacepkg.ResolvedWorkspace) ([]core.AgentCatalogEntry, error) {
			return []core.AgentCatalogEntry{
				{Def: compozyconfig.AgentDef{
					Name: "pinned", DisplayName: "Ledger", Provider: "codex", Model: "gpt-5.6-sol",
					ReasoningEffort: "high", Appearance: face, Prompt: "Keep the ledger.",
				}},
				{Def: compozyconfig.AgentDef{Name: "bolt", Prompt: "Help.", Appearance: map[string]any{
					"version": 1, "avatar": "character", "character": "robots/bolt",
				}}},
				{Def: compozyconfig.AgentDef{Name: "tinted", Prompt: "Help.", Appearance: map[string]any{
					"version": 1, "avatar": "character", "character": "robots/bolt", "color": "#123456",
				}}},
				{Def: compozyconfig.AgentDef{Name: "inherits", Prompt: "Help."}},
			}, nil
		},
	}
	response := performRequest(t, fixture.Engine, http.MethodGet, "/mobile/session-options", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("session options status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var payload contract.MobileSessionOptionsResponse
	testutil.DecodeJSONResponse(t, response, &payload)
	agents := make(map[string]contract.MobileAgentOption, len(payload.Agents))
	for _, agent := range payload.Agents {
		agents[agent.Name] = agent
	}

	t.Run("Should send each character with its selected or catalog color", func(t *testing.T) {
		t.Parallel()
		for name, color := range map[string]string{"bolt": "#4f8fe0", "tinted": "#123456"} {
			look := agents[name].Appearance
			if look["avatar"] != "character" || look["character"] != "robots/bolt" || look["color"] != color {
				t.Errorf("%s appearance = %#v, want robots/bolt with %s", name, look, color)
			}
		}
	})

	t.Run("Should report the face and the runtime that the definition names", func(t *testing.T) {
		t.Parallel()
		agent := agents["pinned"]
		if agent.DisplayName != "Ledger" || agent.Provider != "codex" || agent.Model != "gpt-5.6-sol" ||
			agent.ReasoningEffort != "high" {
			t.Fatalf("pinned agent = %#v, want Ledger on codex gpt-5.6-sol high", agent)
		}
		if agent.Appearance["avatar"] != "generated" || agent.Appearance["seed"] != "ledger-face" {
			t.Fatalf("pinned appearance = %#v, want the saved face", agent.Appearance)
		}
	})

	t.Run("Should report the default runtime and the default face", func(t *testing.T) {
		t.Parallel()
		agent := agents["inherits"]
		if agent.Provider != "codex" || agent.Model != "gpt-5.6-terra" {
			t.Fatalf("inheriting agent = %#v, want the defaults codex gpt-5.6-terra", agent)
		}
		if agent.Appearance["avatar"] != "generated" {
			t.Fatalf("default appearance = %#v, want the generated face", agent.Appearance)
		}
	})
}

// phoneAgentsFixture has two open workspaces and an archived one. Each open workspace has its own
// agent, and "platform" also replaces the global "shared" agent. Another profile has only "work".
func phoneAgentsFixture(t *testing.T, manager *testutil.StubSessionManager) handlerFixture {
	t.Helper()
	archived := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	own := map[string][]compozyconfig.AgentDef{
		"ws_platform": {
			{Name: "ledger", Prompt: "Keep the ledger."},
			{Name: "shared", DisplayName: "Platform Shared", Prompt: "Help the platform."},
		},
		"ws_store": {{Name: "frontend", Prompt: "Build the store."}},
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
		ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
			return []workspacepkg.Workspace{
				{ID: "ws_platform", Name: "platform"},
				{ID: "ws_store", Name: "store"},
				{ID: "ws_archived", Name: "archived", ArchivedAt: &archived},
			}, nil
		},
		ResolveForProfileFn: func(_ context.Context, ref, profile string) (workspacepkg.ResolvedWorkspace, error) {
			resolved := workspacepkg.ResolvedWorkspace{
				ID:          ref,
				Name:        ref,
				WorkspaceID: ref,
				ProfileName: profile,
				Agents:      own[ref],
			}
			if ref == "ws_platform" {
				resolved.Config.Defaults.Agent = "ledger"
			}
			return resolved, nil
		},
	})
	fixture.Handlers.Config.Defaults.Agent = ""
	fixture.Handlers.AgentCatalog = stubAgentCatalog{
		listForWorkspace: func(resolved *workspacepkg.ResolvedWorkspace) ([]core.AgentCatalogEntry, error) {
			name := "shared"
			if resolved.ProfileName != "default" {
				name = "work"
			}
			return []core.AgentCatalogEntry{{
				Def:    compozyconfig.AgentDef{Name: name, DisplayName: "Global Shared", Prompt: "Help."},
				Origin: contract.AgentOriginGlobal,
			}}, nil
		},
	}
	return fixture
}

// Invariant: the phone picker lists the agents that the desktop lists for the same workspace and
// profile, and does not open a workspace that it does not list.
// Owning layer: api/core mobile session options.
func TestMobileSessionOptionsWorkspaceAgents(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, query, defaultAgent string
		want                      map[string]string
	}{
		{
			name: "Should list only the global agents without a workspace",
			want: map[string]string{"shared": "Global Shared"},
		},
		{
			name:  "Should list only the global agents for the user scope",
			query: "?workspace_id=" + workspaceaccess.UserSelector,
			want:  map[string]string{"shared": "Global Shared"},
		},
		{
			name:         "Should put the agents of the workspace over the global ones",
			query:        "?workspace_id=ws_platform",
			defaultAgent: "ledger",
			want:         map[string]string{"ledger": "Ledger", "shared": "Platform Shared"},
		},
		{
			name:  "Should not list the agents of another workspace",
			query: "?workspace_id=ws_store",
			want:  map[string]string{"frontend": "Frontend", "shared": "Global Shared"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := phoneAgentsFixture(t, &testutil.StubSessionManager{})
			response := performRequest(
				t, fixture.Engine, http.MethodGet, "/mobile/session-options"+test.query, nil,
			)
			if response.Code != http.StatusOK {
				t.Fatalf("session options status = %d, want 200; body=%s", response.Code, response.Body.String())
			}
			var payload contract.MobileSessionOptionsResponse
			testutil.DecodeJSONResponse(t, response, &payload)
			got := make(map[string]string, len(payload.Agents))
			for _, agent := range payload.Agents {
				got[agent.Name] = agent.DisplayName
				if want := agent.Name == test.defaultAgent; agent.Default != want {
					t.Errorf("agent %s default = %t, want %t", agent.Name, agent.Default, want)
				}
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("agents = %v, want %v", got, test.want)
			}
		})
	}

	for _, workspace := range []string{"ws_archived", "ws_unknown"} {
		t.Run("Should not find "+workspace, func(t *testing.T) {
			t.Parallel()
			fixture := phoneAgentsFixture(t, &testutil.StubSessionManager{})
			response := performRequest(
				t, fixture.Engine, http.MethodGet, "/mobile/session-options?workspace_id="+workspace, nil,
			)
			if response.Code != http.StatusNotFound ||
				!strings.Contains(response.Body.String(), workspacepkg.ErrWorkspaceNotFound.Error()) {
				t.Fatalf("session options = %d %s, want 404", response.Code, response.Body.String())
			}
		})
	}
}

// Invariant: a phone starts a session only with an agent that the picker offers for the workspace
// of that session. Business Rule 18.
// Owning layer: api/core mobile admission.
func TestMobileCreateSessionAgent(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, workspace, agent string
		admitted               bool
	}{
		{name: "Should start an agent of the workspace", workspace: "ws_platform", agent: "ledger", admitted: true},
		{name: "Should find the workspace by its name", workspace: "platform", agent: "ledger", admitted: true},
		{name: "Should start a global agent", workspace: "ws_store", agent: "shared", admitted: true},
		{name: "Should refuse an agent of another workspace", workspace: "ws_store", agent: "ledger"},
		{name: "Should refuse an agent of another profile", workspace: "ws_platform", agent: "work"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			started := ""
			fixture := phoneAgentsFixture(t, &testutil.StubSessionManager{
				CreateAcceptedFn: func(_ context.Context, opts *session.CreateAcceptedOpts) (*session.Info, error) {
					started = opts.Session.AgentName
					info := testutil.NewSessionInfo("sess-phone")
					info.ProfileID = opts.Session.ProfileID
					return info, nil
				},
			})
			body, err := json.Marshal(map[string]string{"workspace": test.workspace, "agent_name": test.agent})
			if err != nil {
				t.Fatalf("Marshal() error = %v", err)
			}
			request := testutil.NewRequest(t, http.MethodPost, "/sessions", bytes.NewReader(body)).
				WithContext(testutil.MobileRemoteRequestContext(t, remoteproto.ScopeSessions))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, request)

			if test.admitted {
				if response.Code != http.StatusCreated || started != test.agent {
					t.Fatalf("create = %d %s with agent %q, want 201 with %q",
						response.Code, response.Body.String(), started, test.agent)
				}
				return
			}
			var refused contract.ErrorPayload
			testutil.DecodeJSONResponse(t, response, &refused)
			if response.Code != http.StatusForbidden || refused.Field != "agent_name" || started != "" {
				t.Fatalf("create = %d %#v with agent %q, want 403 for agent_name", response.Code, refused, started)
			}
		})
	}
}

// keyedCreates is a computer that counts the sessions of its create requests.
type keyedCreates struct {
	fixture handlerFixture
	mu      sync.Mutex
	created int
	// gone hides every session. failure is the answer of the next create.
	gone    bool
	failure error
	// hold keeps a create open until the channel closes.
	hold chan struct{}
}

func newKeyedCreates(t *testing.T) *keyedCreates {
	t.Helper()
	computer := &keyedCreates{}
	computer.fixture = newHandlerFixture(t, &testutil.StubSessionManager{
		CreateAcceptedFn: func(context.Context, *session.CreateAcceptedOpts) (*session.Info, error) {
			if computer.hold != nil {
				<-computer.hold
			}
			computer.mu.Lock()
			defer computer.mu.Unlock()
			if failure := computer.failure; failure != nil {
				computer.failure = nil
				return nil, failure
			}
			computer.created++
			return testutil.NewSessionInfo(fmt.Sprintf("sess-%d", computer.created)), nil
		},
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if computer.gone {
				return nil, session.ErrSessionNotFound
			}
			return testutil.NewSessionInfo(id), nil
		},
	}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
	return computer
}

func (k *keyedCreates) create(t *testing.T, agent string) (status int, sessionID, code string) {
	t.Helper()
	body := fmt.Sprintf(`{"workspace":"alpha","agent_name":%q,"idempotency_key":"start-1"}`, agent)
	response := performRequest(t, k.fixture.Engine, http.MethodPost, "/sessions", []byte(body))
	var payload struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
		Code string `json:"code"`
	}
	testutil.DecodeJSONResponse(t, response, &payload)
	return response.Code, payload.Session.ID, payload.Code
}

func (k *keyedCreates) want(t *testing.T, agent, sessionID string, created int) {
	t.Helper()
	status, got, _ := k.create(t, agent)
	if status != http.StatusCreated || got != sessionID || k.created != created {
		t.Fatalf("create = %d %q after %d sessions, want 201 %q after %d", status, got, k.created, sessionID, created)
	}
}

// Invariant: a repeated create request with the same idempotency key gets the first session, and
// the key never blocks a new session when that session does not exist.
// Owning layer: api/core create-session handler.
func TestCreateSessionIdempotencyKey(t *testing.T) {
	t.Parallel()

	t.Run("Should return the first session to a repeat", func(t *testing.T) {
		t.Parallel()
		computer := newKeyedCreates(t)
		computer.want(t, "coder", "sess-1", 1)
		computer.want(t, "coder", "sess-1", 1)
	})

	t.Run("Should wait for a create that still runs", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			computer := newKeyedCreates(t)
			computer.hold = make(chan struct{})
			ids := make([]string, 2)
			var requests sync.WaitGroup
			for i := range ids {
				requests.Go(func() { _, ids[i], _ = computer.create(t, "coder") })
			}
			// Both requests are in the handler now.
			synctest.Wait()
			close(computer.hold)
			requests.Wait()
			if want := []string{"sess-1", "sess-1"}; !slices.Equal(ids, want) || computer.created != 1 {
				t.Fatalf("sessions = %v after %d creates, want %v after 1", ids, computer.created, want)
			}
		})
	})

	t.Run("Should create the session after a failure", func(t *testing.T) {
		t.Parallel()
		computer := newKeyedCreates(t)
		computer.failure = errors.New("disk is full")
		if status, _, _ := computer.create(t, "coder"); status != http.StatusInternalServerError {
			t.Fatalf("failed create status = %d, want 500", status)
		}
		computer.want(t, "coder", "sess-1", 1)
	})

	t.Run("Should refuse the key for a different request", func(t *testing.T) {
		t.Parallel()
		computer := newKeyedCreates(t)
		computer.want(t, "coder", "sess-1", 1)
		status, _, code := computer.create(t, "writer")
		if status != http.StatusConflict || code != "idempotency_conflict" || computer.created != 1 {
			t.Fatalf("create = %d %q after %d sessions, want 409 idempotency_conflict after 1",
				status, code, computer.created)
		}
	})

	t.Run("Should create a new session when the first one is gone", func(t *testing.T) {
		t.Parallel()
		computer := newKeyedCreates(t)
		computer.want(t, "coder", "sess-1", 1)
		computer.gone = true
		computer.want(t, "coder", "sess-2", 2)
	})

	t.Run("Should forget the key after ten minutes", func(t *testing.T) {
		t.Parallel()
		computer := newKeyedCreates(t)
		computer.want(t, "coder", "sess-1", 1)
		started := computer.fixture.Handlers.Now()
		computer.fixture.Handlers.Now = func() time.Time { return started.Add(10 * time.Minute) }
		computer.want(t, "coder", "sess-2", 2)
	})
}
