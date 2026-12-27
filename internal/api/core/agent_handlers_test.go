package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

type activeProfileNameStub struct{ name string }

func (s activeProfileNameStub) ActiveProfileLayer(context.Context) (profilepkg.ActiveLayer, error) {
	return profilepkg.ActiveLayer{ProfileName: s.name}, nil
}

type settingsProfileResolverStub struct{}

func (settingsProfileResolverStub) AvailableProfileID(_ context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == compozyconfig.DefaultProfileDirName {
		return store.DefaultProfileID, nil
	}
	return "profile-" + name, nil
}

type settingsAttentionMuteStub struct{}

func (settingsAttentionMuteStub) ListAttentionWorkspaceMutes(context.Context, string) ([]string, error) {
	return nil, nil
}

func (settingsAttentionMuteStub) ReplaceAttentionWorkspaceMutes(context.Context, string, []string) error {
	return nil
}

// profileIsolationService resolves the resource-scope catalog profiles used by agent reads.
type profileIsolationService struct {
	core.ProfileService
	profiles []profilepkg.Profile
}

func (s profileIsolationService) Resolve(
	_ context.Context,
	in profilepkg.ResolveInput,
) (profilepkg.Resolution, error) {
	requested := strings.TrimSpace(in.Flag)
	source := profilepkg.ResolutionSourceFlag
	if requested == "" {
		requested, source = compozyconfig.DefaultProfileDirName, profilepkg.ResolutionSourceDefault
	}
	for _, profile := range s.profiles {
		if profile.Name == requested {
			return profilepkg.Resolution{Profile: profile, Source: source}, nil
		}
	}
	return profilepkg.Resolution{}, profilepkg.ErrNotFound
}

func (s profileIsolationService) ListIdentities(context.Context) ([]profilepkg.Profile, error) {
	return s.profiles, nil
}

func profileIsolationProfiles() []profilepkg.Profile {
	return []profilepkg.Profile{
		{ID: store.DefaultProfileID, Name: compozyconfig.DefaultProfileDirName, State: profilepkg.StateActive},
		{ID: "profile-pv1", Name: "pv1", State: profilepkg.StateActive},
		{ID: "profile-pv2", Name: "pv2", State: profilepkg.StateActive},
	}
}

type profileRuntimeFixture struct {
	Engine    *gin.Engine
	HomePaths compozyconfig.HomePaths
	Config    compozyconfig.Config
	Settings  settingspkg.Service
}

func newProfileRuntimeFixture(t *testing.T, activeProfile string) profileRuntimeFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	homePaths := testutil.NewTestHomePaths(t)
	writeProfileRuntimeFile(t, homePaths.ConfigFile, `
[defaults]
provider = "codex"

[agents.overrides.librarian]
model = "GLOBAL-MODEL"
`)
	writeProfileRuntimeFile(t, filepath.Join(homePaths.ProfilesDir, "pv1", compozyconfig.ConfigName), `
[agents.overrides.librarian]
model = "PROFILE-MODEL"
`)
	writeProfileRuntimeFile(t, filepath.Join(homePaths.ProfilesDir, "pv2", compozyconfig.ConfigName), `
[agents.overrides.librarian]
model = "PV2-MODEL"
`)
	globalConfig, err := compozyconfig.LoadForHome(homePaths)
	if err != nil {
		t.Fatalf("LoadForHome() error = %v", err)
	}
	settingsService, err := settingspkg.NewService(homePaths, settingspkg.Dependencies{
		ProfileResolver:         settingsProfileResolverStub{},
		ActiveProfileResolver:   activeProfileNameStub{name: activeProfile},
		AttentionWorkspaceMutes: settingsAttentionMuteStub{},
	})
	if err != nil {
		t.Fatalf("settings.NewService() error = %v", err)
	}
	workspaceConfig := compozyconfig.CloneConfig(&globalConfig)
	workspaceConfig.Agents.Overrides["librarian"] = compozyconfig.AgentOverride{Model: "WORKSPACE-MODEL"}
	workspaces := testutil.StubWorkspaceService{
		ResolveForProfileFn: func(
			_ context.Context, ref string, _ string,
		) (workspacepkg.ResolvedWorkspace, error) {
			workspace := workspacepkg.Workspace{Name: ref, ID: ref, RootDir: "/workspace"}
			return workspacepkg.ResolvedWorkspace{
				Workspace:   workspace,
				WorkspaceID: ref,
				Config:      workspaceConfig,
				Agents:      profileRuntimeAgents(),
			}, nil
		},
	}
	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
		TransportName: "api-core-test",
		Settings:      settingsService,
		Profiles:      profileIsolationService{profiles: profileIsolationProfiles()},
		AgentCatalog:  stubAgentCatalog{agents: profileRuntimeAgents()},
		Workspaces:    workspaces,
		HomePaths:     homePaths,
		Config:        compozyconfig.CloneConfig(&globalConfig),
		Logger:        testutil.DiscardLogger(),
	})
	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.GET("/agents", handlers.ListAgents)
	engine.GET("/agents/:name", handlers.GetAgent)
	return profileRuntimeFixture{
		Engine: engine, HomePaths: homePaths, Config: globalConfig, Settings: settingsService,
	}
}

func profileRuntimeAgents() []compozyconfig.AgentDef {
	return []compozyconfig.AgentDef{{Name: "librarian", Prompt: "Triage incoming work."}}
}

func writeProfileRuntimeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func getProfileRuntimeAgent(
	t *testing.T,
	fixture *profileRuntimeFixture,
	query string,
) contract.AgentPayload {
	t.Helper()
	response := httptest.NewRecorder()
	fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(
		t.Context(), http.MethodGet, "/agents/librarian"+query, http.NoBody,
	))
	if response.Code != http.StatusOK {
		t.Fatalf("GET /agents/librarian%s status = %d, body = %s", query, response.Code, response.Body)
	}
	var payload contract.AgentResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode agent response: %v", err)
	}
	return payload.Agent
}

func TestAgentReadsUseActiveProfileRuntime(t *testing.T) {
	t.Parallel()

	// Invariant: global agent reads resolve the runtime from the daemon active config, which
	// carries the active profile layer, while --profile keeps selecting the resource catalog.
	// Owner: API agent read projection; canonical suite: agent_handlers_test.go.
	t.Run("Should return the active profile runtime from agent info", func(t *testing.T) {
		t.Parallel()

		fixture := newProfileRuntimeFixture(t, "pv1")
		payload := getProfileRuntimeAgent(t, &fixture, "")
		if payload.EffectiveRuntime == nil {
			t.Fatal("EffectiveRuntime = nil, want the active profile projection")
		}
		if got, want := payload.EffectiveRuntime.Model, "PROFILE-MODEL"; got != want {
			t.Fatalf("agent info model = %q, want the active profile %q", got, want)
		}
	})

	t.Run("Should return the active profile runtime from agent list", func(t *testing.T) {
		t.Parallel()

		fixture := newProfileRuntimeFixture(t, "pv1")
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/agents", http.NoBody,
		))
		if response.Code != http.StatusOK {
			t.Fatalf("GET /agents status = %d, body = %s", response.Code, response.Body)
		}
		var payload contract.AgentsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode agents response: %v", err)
		}
		if len(payload.Agents) == 0 {
			t.Fatal("GET /agents returned no agents")
		}
		for i := range payload.Agents {
			agent := &payload.Agents[i]
			if agent.EffectiveRuntime == nil || agent.EffectiveRuntime.Model != "PROFILE-MODEL" {
				t.Fatalf("agent %q runtime = %#v, want the active profile model", agent.Name, agent.EffectiveRuntime)
			}
		}
	})

	t.Run("Should keep --profile as resource scope instead of a config layer", func(t *testing.T) {
		t.Parallel()

		fixture := newProfileRuntimeFixture(t, "pv1")
		payload := getProfileRuntimeAgent(t, &fixture, "?profile=pv2")
		if payload.EffectiveRuntime == nil {
			t.Fatal("EffectiveRuntime = nil, want the active profile projection")
		}
		if got, want := payload.EffectiveRuntime.Model, "PROFILE-MODEL"; got != want {
			t.Fatalf("agent info --profile pv2 model = %q, want the active profile %q", got, want)
		}
	})

	t.Run("Should keep the workspace runtime over the active profile", func(t *testing.T) {
		t.Parallel()

		fixture := newProfileRuntimeFixture(t, "pv1")
		payload := getProfileRuntimeAgent(t, &fixture, "?workspace=ws1")
		if payload.EffectiveRuntime == nil {
			t.Fatal("EffectiveRuntime = nil, want the workspace projection")
		}
		if got, want := payload.EffectiveRuntime.Model, "WORKSPACE-MODEL"; got != want {
			t.Fatalf("agent info --workspace model = %q, want the workspace value %q", got, want)
		}
	})
}
