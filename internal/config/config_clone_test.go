package config

import (
	"reflect"
	"testing"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/dsl"

	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/windowmanager"
)

func TestCloneConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the complete config value", func(t *testing.T) {
		t.Parallel()

		source := configCloneFixture()
		cloned := CloneConfig(&source)
		if !reflect.DeepEqual(cloned, source) {
			t.Fatalf("CloneConfig() = %#v, want %#v", cloned, source)
		}
	})

	t.Run("Should isolate every mutable config family", func(t *testing.T) {
		t.Parallel()

		source := configCloneFixture()
		cloned := CloneConfig(&source)

		*cloned.HTTP.Enabled = true
		cloned.ProviderUsage.Providers["claude"] = ProviderUsageProviderConfig{Enabled: false}
		cloned.WindowManager.Shortcuts["focus"][0] = "mutated"
		cloned.MCPServers[0].Args[0] = "mutated"
		cloned.MCPServers[0].Env["TOKEN"] = "mutated"
		cloned.MCPServers[0].Headers["X-Tenant"] = "mutated"
		cloned.MCPServers[0].SecretHeaders["Authorization"] = "mutated"
		cloned.MCPServers[0].Auth.Scopes[0] = "mutated"
		provider := cloned.Providers["codex"]
		provider.MCPServers[0].Env["TOKEN"] = "mutated"
		cloned.Providers["codex"] = provider
		*cloned.ModelCatalog.Sources.ModelsDev.Enabled = false
		cloned.Agents.Overrides["coder"].FallbackChain[0].Model = "mutated"
		cloned.Agents.Heartbeat.TriageModels["codex"] = "mutated"
		cloned.Agents.Heartbeat.Sources.EnvAllow[0] = "mutated"
		cloned.Roles.AutoTitle.FallbackChain[0].Model = "mutated"
		cloned.RoleSources[RoleAutoTitle][RoleFieldModel] = RoleFieldSourceWorkspace
		cloned.Skills.DisabledSkills[0] = "mutated"
		cloned.Observability.OTel.Headers["api-key"] = "mutated"
		cloned.Observability.OTel.env.headers["x-tenant"] = "mutated"
		cloned.Marketplace.PluginSources[0].Name = "mutated"
		*cloned.Marketplace.PluginSources[0].Enabled = false
		cloned.Extensions.Resources.AllowedKinds[0] = resources.ResourceKind("task")
		cloned.Tools.Policy.TrustedSources[0] = "mutated"
		cloned.Session.Attachments.AllowedMIME[0] = "mutated"
		cloned.Session.Supervision.compatibilityQuietPolicy.StopGrace = 99
		cloned.Worktrees.CopyList[0] = "mutated"
		cloned.Automation.Jobs[0].Task.Owner.Ref = "mutated"
		cloned.Automation.Jobs[0].LoopTarget.Inputs["nested"].(map[string]any)["value"] = "mutated"
		cloned.Automation.Jobs[0].LoopTarget.InputMapping["topic"] = "mutated"
		cloned.Automation.Triggers[0].Filter["branch"] = "mutated"
		cloned.Loops.Defaults.Delivery.RuntimeDefaults.Worker.Extra["token"] = "mutated"
		cloned.Loops.Defaults.Delivery.RuntimeRules[0].Match.Extra["scope"] = "mutated"
		cloned.Loops.Inputs["delivery"]["payload"].(map[string]any)["value"] = "mutated"
		cloned.Loops.inputSources["delivery"]["payload"] = RoleFieldSourceWorkspace
		cloned.Hooks.Declarations[0].Args[0] = "mutated"
		cloned.Hooks.Declarations[0].Env["TOKEN"] = "mutated"
		*cloned.Hooks.Declarations[0].Matcher.ToolReadOnly = false

		if want := configCloneFixture(); !reflect.DeepEqual(source, want) {
			t.Fatalf("source mutated through CloneConfig(): got %#v, want %#v", source, want)
		}
	})

	t.Run("Should return a zero config for nil", func(t *testing.T) {
		t.Parallel()

		if got := CloneConfig(nil); !reflect.DeepEqual(got, Config{}) {
			t.Fatalf("CloneConfig(nil) = %#v, want zero Config", got)
		}
	})

	t.Run("Should preserve DefaultWithHome empty slices and maps verbatim", func(t *testing.T) {
		t.Parallel()

		source := DefaultWithHome(HomePaths{HomeDir: "/tmp/compozy-clone-home"})
		cloned := CloneConfig(&source)
		if !reflect.DeepEqual(cloned, source) {
			t.Fatalf("CloneConfig(DefaultWithHome) diverged from source")
		}
	})
}

func configCloneFixture() Config {
	enabled := true
	toolReadOnly := true
	return Config{
		HTTP: HTTPConfig{Enabled: new(false)},
		ProviderUsage: ProviderUsageConfig{
			Providers: map[string]ProviderUsageProviderConfig{"claude": {Enabled: true, KeychainAccess: true}},
		},
		MCP: MCPConfig{OAuth: MCPOAuthConfig{ClientMetadataURL: "https://example.com/client.json"}},
		Marketplace: MarketplaceRuntimeConfig{
			Catalog: MarketplaceCatalogConfig{BaseURL: "file:///catalog"},
			PluginSources: []MarketplacePluginSourceConfig{
				{Name: "team", Source: "github:team/plugins", Enabled: &enabled},
			},
		},
		Redact: RedactConfig{Enabled: true},
		Observability: ObservabilityConfig{OTel: ObservabilityOTelConfig{
			Headers: map[string]string{"api-key": "vault:observability/nr"},
			env:     otelEnvironment{headers: map[string]string{"x-tenant": "acme"}},
		}},
		WindowManager: WindowManagerConfig{
			Shortcuts: map[string]windowmanager.ShortcutBinding{"focus": {"cmd+j"}},
		},
		MCPServers: []MCPServer{{
			Name: "github", Args: []string{"serve"}, Env: map[string]string{"TOKEN": "one"},
			Headers: map[string]string{"X-Tenant": "public"},
			SecretHeaders: map[string]string{
				"Authorization": "vault:extensions/github/env/GITHUB_TOKEN",
			},
			Auth: MCPAuthConfig{Scopes: []string{"repo:read"}},
		}},
		Providers: map[string]ProviderConfig{
			"codex": {
				SteerCapability: SteerCapabilityConcurrentPrompt,
				MCPServers:      []MCPServer{{Name: "provider", Env: map[string]string{"TOKEN": "one"}}},
			},
		},
		Agents: AgentsConfig{
			Overrides: map[string]AgentOverride{
				"coder":   {FallbackChain: []RoleFallback{{Provider: "codex", Model: "gpt-5.6"}}},
				"cleared": {FallbackChain: []RoleFallback{}},
			},
			Heartbeat: HeartbeatConfig{
				TriageModels: map[string]string{"codex": "gpt-5.6-luna"},
				Sources:      HeartbeatSourcesConfig{EnvAllow: []string{"SAFE_VAR"}},
			},
		},
		ModelCatalog: ModelCatalogConfig{Sources: ModelCatalogSourcesConfig{
			ModelsDev: ModelsDevSourceConfig{Enabled: &enabled},
		}},
		Roles: RolesConfig{AutoTitle: RoleConfig{
			FallbackChain: []RoleFallback{{Provider: "codex", Model: "gpt-5.6"}},
		}},
		RoleSources: RoleFieldSources{
			RoleAutoTitle: {RoleFieldModel: RoleFieldSourceGlobal},
		},
		Skills: SkillsConfig{
			DisabledSkills:          []string{"alpha"},
			AllowedMarketplaceHooks: []string{"trusted-hook"},
		},
		Extensions: ExtensionsConfig{Resources: ExtensionsResourcesConfig{
			AllowedKinds: []resources.ResourceKind{resources.ResourceKind("tool")},
		}},
		Tools: ToolsConfig{Policy: ToolsPolicyConfig{TrustedSources: []string{"bundled"}}},
		Session: SessionConfig{
			Attachments: SessionAttachmentsConfig{
				AllowedMIME: []string{"image/png"},
			},
			Supervision: SessionSupervisionConfig{
				compatibilityQuietPolicy: &QuietPolicy{WarningAfter: 1, StopGrace: 2, StopAfterQuiet: 3},
			},
		},
		Worktrees: WorktreesConfig{CopyList: []string{".env"}},
		Automation: AutomationConfig{
			Jobs: []AutomationJob{{
				Task: &automationpkg.JobTaskConfig{
					Owner: &automationpkg.JobTaskOwnership{Kind: "agent_session", Ref: "agent-1"},
				},
				LoopTarget: &automationpkg.LoopTarget{
					Inputs:       map[string]any{"nested": map[string]any{"value": "original"}},
					InputMapping: map[string]string{"topic": "input.topic"},
				},
			}},
			Triggers: []AutomationTrigger{{Filter: map[string]string{"branch": "main"}}},
		},
		Loops: LoopsConfig{
			Defaults: LoopsDefaultsConfig{Delivery: LoopDefaultConfig{
				RuntimeDefaults: dsl.RuntimeDefaults{Worker: dsl.RuntimeSpec{
					Extra: map[string]any{"token": "original"},
				}},
				RuntimeRules: []dsl.RuntimeRule{{
					Match: dsl.RuntimeMatch{Extra: map[string]any{"scope": "original"}},
				}},
			}},
			Inputs: LoopInputDefaults{
				"delivery": {"payload": map[string]any{"value": "original"}},
			},
			inputSources: LoopInputDefaultSources{
				"delivery": {"payload": RoleFieldSourceGlobal},
			},
		},
		Hooks: HooksConfig{Declarations: []hookspkg.HookDecl{{
			Name: "audit", Args: []string{"run"}, Env: map[string]string{"TOKEN": "one"},
			Matcher: hookspkg.HookMatcher{ToolReadOnly: &toolReadOnly},
		}}},
	}
}
