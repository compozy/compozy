package config

import (
	"strings"
	"testing"
)

// Invariant: [providers.<id>.vertex] configures Google Vertex AI cleanly for
// claude and gemini providers (and overlays), validates auth/project/location
// invariants, preserves disabled settings, and remains backward-compatible when omitted.
func TestProviderVertexResolution(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve claude built-in and overlay with ADC Vertex backend", func(t *testing.T) {
		t.Parallel()

		cfg := Config{
			Providers: map[string]ProviderConfig{
				"claude": {
					Vertex: &ProviderVertexConfig{
						Project:  "demo-gcp-project",
						Location: "us-east5",
					},
				},
				"claude-vertex": {
					Command:         "npx -y @agentclientprotocol/claude-agent-acp@latest",
					RuntimeProvider: "claude",
					Vertex: &ProviderVertexConfig{
						Enabled:            new(true),
						Project:            "team-gcp-project",
						Location:           "global",
						Auth:               ProviderVertexAuthADC,
						CredentialsFileRef: "env:GOOGLE_APPLICATION_CREDENTIALS",
					},
				},
			},
		}

		builtinClaude, err := cfg.ResolveProvider("claude")
		if err != nil {
			t.Fatalf("ResolveProvider(claude) error = %v", err)
		}
		if !builtinClaude.VertexEnabled() {
			t.Fatal("builtinClaude.VertexEnabled() = false, want true")
		}
		if got, want := builtinClaude.VertexRuntimeFamily("claude"), "claude"; got != want {
			t.Fatalf("VertexRuntimeFamily = %q, want %q", got, want)
		}
		if got := builtinClaude.Vertex.EffectiveAuth(); got != ProviderVertexAuthADC {
			t.Fatalf("EffectiveAuth = %q, want %q", got, ProviderVertexAuthADC)
		}
		if _, hasSlot := builtinClaude.VertexCredentialSlot(); hasSlot {
			t.Fatal("VertexCredentialSlot() = true, want false when credentials_file_ref is unset")
		}

		overlay, err := cfg.ResolveProvider("claude-vertex")
		if err != nil {
			t.Fatalf("ResolveProvider(claude-vertex) error = %v", err)
		}
		if got, want := overlay.VertexRuntimeFamily("claude-vertex"), "claude"; got != want {
			t.Fatalf("overlay VertexRuntimeFamily = %q, want %q", got, want)
		}
		slot, ok := overlay.VertexCredentialSlot()
		if !ok {
			t.Fatal("overlay VertexCredentialSlot() = false, want true")
		}
		if slot.TargetEnv != "GOOGLE_APPLICATION_CREDENTIALS" ||
			slot.SecretRef != "env:GOOGLE_APPLICATION_CREDENTIALS" {
			t.Fatalf("overlay VertexCredentialSlot = %#v, want GOOGLE_APPLICATION_CREDENTIALS", slot)
		}
	})

	t.Run("Should resolve gemini with Vertex Express Mode API key", func(t *testing.T) {
		t.Parallel()

		cfg := Config{
			Providers: map[string]ProviderConfig{
				"gemini-express": {
					Command:         "gemini --acp",
					RuntimeProvider: "gemini",
					Vertex: &ProviderVertexConfig{
						APIKeyRef: "vault:providers/gemini-express/api-key",
					},
				},
			},
		}

		resolved, err := cfg.ResolveProvider("gemini-express")
		if err != nil {
			t.Fatalf("ResolveProvider(gemini-express) error = %v", err)
		}
		if !resolved.VertexEnabled() {
			t.Fatal("VertexEnabled() = false, want true")
		}
		if got := resolved.Vertex.EffectiveAuth(); got != ProviderVertexAuthAPIKey {
			t.Fatalf("EffectiveAuth() = %q, want %q", got, ProviderVertexAuthAPIKey)
		}
		if resolved.EffectiveAuthMode() != ProviderAuthModeBoundSecret {
			t.Fatal("Vertex reference must infer bound_secret")
		}
		slot, ok := resolved.VertexCredentialSlot()
		if !ok {
			t.Fatal("VertexCredentialSlot() = false, want true")
		}
		if slot.TargetEnv != "GOOGLE_API_KEY" || slot.SecretRef != "vault:providers/gemini-express/api-key" {
			t.Fatalf("VertexCredentialSlot = %#v, want GOOGLE_API_KEY vault ref", slot)
		}
	})

	t.Run("Should keep saved vertex fields when enabled is explicitly false", func(t *testing.T) {
		t.Parallel()

		cfg := Config{
			Providers: map[string]ProviderConfig{
				"claude": {
					Vertex: &ProviderVertexConfig{
						Enabled:  new(false),
						Project:  "saved-project",
						Location: "global",
					},
				},
			},
		}
		resolved, err := cfg.ResolveProvider("claude")
		if err != nil {
			t.Fatalf("ResolveProvider(claude) error = %v", err)
		}
		if resolved.VertexEnabled() {
			t.Fatal("VertexEnabled() = true, want false")
		}
		if resolved.Vertex == nil || resolved.Vertex.Project != "saved-project" {
			t.Fatalf("Vertex = %#v, want preserved saved project", resolved.Vertex)
		}
	})
}

func TestProviderVertexValidationErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		provider string
		cfg      ProviderConfig
		wantErr  string
	}{
		{
			name:     "unsupported provider family",
			provider: "codex",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{Project: "p", Location: "global"},
			},
			wantErr: "supported only for claude and gemini",
		},
		{
			name:     "pi_acp harness rejected",
			provider: "custom-claude",
			cfg: ProviderConfig{
				Command:         "npx -y pi-acp@latest",
				Harness:         ProviderHarnessPiACP,
				RuntimeProvider: "claude",
				Vertex:          &ProviderVertexConfig{Project: "p", Location: "global"},
			},
			wantErr: `requires harness = "acp"`,
		},
		{
			name:     "adc missing project",
			provider: "claude",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{Location: "us-east5"},
			},
			wantErr: "vertex.project is required",
		},
		{
			name:     "adc missing location",
			provider: "gemini",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{Project: "my-proj"},
			},
			wantErr: "vertex.location is required",
		},
		{
			name:     "claude api_key rejected",
			provider: "claude",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{
					Auth:      ProviderVertexAuthAPIKey,
					APIKeyRef: "env:GOOGLE_API_KEY",
				},
			},
			wantErr: "supported only for gemini providers",
		},
		{
			name:     "api_key missing api_key_ref",
			provider: "gemini",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{Auth: ProviderVertexAuthAPIKey},
			},
			wantErr: "vertex.api_key_ref is required",
		},
		{
			name:     "adc with api_key_ref rejected",
			provider: "gemini",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{
					Auth:      ProviderVertexAuthADC,
					Project:   "my-proj",
					Location:  "global",
					APIKeyRef: "env:GOOGLE_API_KEY",
				},
			},
			wantErr: "api_key_ref cannot be set",
		},
		{
			name:     "api_key with credentials_file_ref rejected",
			provider: "gemini",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{
					Auth:               ProviderVertexAuthAPIKey,
					APIKeyRef:          "env:GOOGLE_API_KEY",
					CredentialsFileRef: "env:GOOGLE_APPLICATION_CREDENTIALS",
				},
			},
			wantErr: "credentials_file_ref cannot be set",
		},
		{
			name:     "invalid auth value",
			provider: "gemini",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{Auth: "oauth"},
			},
			wantErr: "must be one of adc or api_key",
		},
		{
			name:     "invalid secret ref",
			provider: "gemini",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{
					Auth:      ProviderVertexAuthAPIKey,
					APIKeyRef: "literal-key",
				},
			},
			wantErr: "must be env:VAR or vault:providers/<provider>/<slot>",
		},
		{
			name:     "whitespace in project",
			provider: "claude",
			cfg: ProviderConfig{
				Vertex: &ProviderVertexConfig{Project: "bad project", Location: "global"},
			},
			wantErr: "must not contain whitespace or control characters",
		},
	}

	for _, tc := range cases {
		t.Run("Should reject "+tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := Config{
				Providers: map[string]ProviderConfig{
					tc.provider: tc.cfg,
				},
			}
			_, err := cfg.ResolveProvider(tc.provider)
			if err == nil {
				t.Fatalf("ResolveProvider(%q) error = nil, want %q", tc.provider, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ResolveProvider(%q) error = %q, want substring %q", tc.provider, err.Error(), tc.wantErr)
			}
		})
	}
}

func TestProviderVertexToolConfigPaths(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		path []string
		kind ValueKind
	}{
		{[]string{"providers", "claude", "vertex", "enabled"}, ConfigValueBool},
		{[]string{"providers", "claude", "vertex", "project"}, ConfigValueString},
		{[]string{"providers", "claude", "vertex", "location"}, ConfigValueString},
		{[]string{"providers", "gemini", "vertex", "auth"}, ConfigValueString},
		{[]string{"providers", "claude", "vertex", "credentials_file_ref"}, ConfigValueString},
		{[]string{"providers", "gemini", "vertex", "api_key_ref"}, ConfigValueString},
		{[]string{"providers", "gemini", "vertex", "express_discovery_endpoint"}, ConfigValueString},
	} {
		t.Run("Should classify "+strings.Join(tc.path, "."), func(t *testing.T) {
			t.Parallel()

			policy, err := ClassifyToolConfigPath(tc.path)
			if err != nil {
				t.Fatalf("ClassifyToolConfigPath(%v) error = %v", tc.path, err)
			}
			if policy.Denial != ConfigPathAllowed {
				t.Fatalf("ClassifyToolConfigPath(%v) denial = %v, want allowed", tc.path, policy.Denial)
			}
			if policy.Kind != tc.kind {
				t.Fatalf("ClassifyToolConfigPath(%v) kind = %v, want %v", tc.path, policy.Kind, tc.kind)
			}
		})
	}
}

func TestVertexCredentialOwnership(t *testing.T) {
	t.Parallel()
	t.Run("Should validate env wrappers without rejecting unrelated variables", func(t *testing.T) {
		t.Parallel()
		provider := ProviderConfig{Vertex: &ProviderVertexConfig{Project: "demo", Location: "global"}}
		for _, command := range []string{
			"env GOOGLE_CLOUD_PROJECT=other gemini --acp",
			"/usr/bin/env -u GOOGLE_APPLICATION_CREDENTIALS gemini",
			"env --unset=GOOGLE_API_KEY gemini",
			"env -- A=B env -uGOOGLE_CLOUD_LOCATION gemini",
			"env CLAUDE_CODE_USE_BEDROCK=1 claude",
			"env -i gemini", "env -S 'GOOGLE_API_KEY=x gemini'",
		} {
			if err := provider.ValidateVertexCommand(
				"gemini",
				command,
			); err == nil ||
				!strings.Contains(err.Error(), "Vertex") {
				t.Fatalf("unexpected wrapper result for %q: %v", command, err)
			}
		}
		if err := provider.ValidateVertexCommand(
			"gemini",
			"KEEP=1 env -u QUIET -- LOG=debug gemini --acp",
		); err != nil {
			t.Fatal(err)
		}
		provider.Models.Discovery.Command = "env GOOGLE_CLOUD_PROJECT=other gemini --acp"
		if err := validateVertexBindings("gemini", provider); err != nil {
			t.Fatalf("unused direct discovery override blocked Vertex: %v", err)
		}
		provider.Command = provider.Models.Discovery.Command
		if err := validateVertexBindings(
			"gemini",
			provider,
		); err == nil ||
			!strings.Contains(err.Error(), "conflicts") {
			t.Fatalf("active Vertex session command must still be validated: %v", err)
		}
	})
	t.Run("Should require HTTPS for Express model discovery", func(t *testing.T) {
		t.Parallel()
		provider := ProviderConfig{Vertex: &ProviderVertexConfig{APIKeyRef: "env:VERTEX_TEST_KEY"}}
		provider.Vertex.ExpressDiscoveryEndpoint = "http://models.example.invalid/list"
		if err := validateProviderVertex("gemini", provider); err == nil || !strings.Contains(err.Error(), "HTTPS") {
			t.Fatalf("insecure Vertex endpoint: %v", err)
		}
		provider.Vertex.ExpressDiscoveryEndpoint = "https://models.example.invalid/list"
		if err := validateProviderVertex("gemini", provider); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should reject whitespace around reserved credential targets", func(t *testing.T) {
		t.Parallel()
		provider := ProviderConfig{
			Vertex: &ProviderVertexConfig{Project: "proj", Location: "global"},
			CredentialSlots: []ProviderCredentialSlot{
				{Name: "aux", TargetEnv: " GOOGLE_CLOUD_PROJECT ", SecretRef: "env:PROJECT"},
			},
		}
		if err := validateVertexBindings(
			"gemini",
			provider,
		); err == nil ||
			!strings.Contains(err.Error(), "credential_slots") {
			t.Fatalf("reserved credential slot: %v", err)
		}
		provider.CredentialSlots[0].TargetEnv = " AUX "
		if err := validateVertexBindings("gemini", provider); err != nil {
			t.Fatal(err)
		}
	})
	for _, source := range []string{"provider", "agent", "fallback"} {
		t.Run("Should reject a leading Vertex credential assignment on the "+source+" command", func(t *testing.T) {
			t.Parallel()
			const command = "KEEP=1 GOOGLE_APPLICATION_CREDENTIALS='private path' gemini --acp"
			provider := ProviderConfig{
				Vertex: &ProviderVertexConfig{Project: "demo", Location: "global", CredentialsFileRef: "env:ADC"},
			}
			agent := AgentDef{Provider: "gemini", Name: "reviewer", Prompt: "Review work.", Model: "gemini-2.5-pro"}
			var overrides RuntimeOverrides
			switch source {
			case "provider":
				provider.Command = command
			case "agent":
				agent.Command = command
			case "fallback":
				overrides.Command = command
			}
			cfg := Config{Providers: map[string]ProviderConfig{"gemini": provider}}
			_, err := cfg.ResolveSessionAgentWithRuntime(agent, overrides)
			if err == nil || !strings.Contains(err.Error(), "GOOGLE_APPLICATION_CREDENTIALS") ||
				strings.Contains(err.Error(), "private path") {
				t.Fatalf("expected a value-free command conflict, got %v", err)
			}
		})
	}
	for _, mode := range []ProviderAuthMode{ProviderAuthModeNativeCLI, ProviderAuthModeNone} {
		t.Run("Should reject Vertex bindings with "+string(mode), func(t *testing.T) {
			t.Parallel()
			cfg := Config{
				Providers: map[string]ProviderConfig{
					"gemini": {AuthMode: mode, Vertex: &ProviderVertexConfig{APIKeyRef: "env:VERTEX_KEY"}},
				},
			}
			if _, err := cfg.ResolveProvider(
				"gemini",
			); err == nil ||
				!strings.Contains(err.Error(), "credential_slots") {
				t.Fatalf("ownership error = %v", err)
			}
		})
	}
	t.Run("Should reject conflicting provider session environment", func(t *testing.T) {
		t.Parallel()
		provider := ProviderConfig{
			RuntimeProvider: "gemini",
			Vertex:          &ProviderVertexConfig{APIKeyRef: "env:VERTEX_KEY"},
			SessionEnv:      SessionEnv{"GOOGLE_API_KEY": {}},
		}
		if err := validateProviderVertex(
			"gemini",
			provider,
		); err == nil ||
			!strings.Contains(err.Error(), "session_env.GOOGLE_API_KEY") {
			t.Fatalf("conflict error = %v", err)
		}
	})
}

func TestVertexLaunchFingerprint(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve direct identity and isolate every Vertex route declaration", func(t *testing.T) {
		t.Parallel()
		direct := ResolvedAgent{Command: "gemini --acp", Provider: "gemini"}
		if direct.LaunchFingerprint() != CommandFingerprint(direct.Command) {
			t.Fatal("direct identity changed")
		}
		baseline := direct
		baseline.Vertex = &ProviderVertexConfig{
			Project:            "project-a",
			Location:           "global",
			CredentialsFileRef: "env:ADC_A",
		}
		if baseline.LaunchFingerprint() == direct.LaunchFingerprint() {
			t.Fatal("Vertex reused direct identity")
		}
		otherFamily := baseline
		otherFamily.RuntimeProvider = "claude"
		if otherFamily.LaunchFingerprint() == baseline.LaunchFingerprint() {
			t.Fatal("Vertex family reused native identity")
		}
		for _, mutate := range []func(*ProviderVertexConfig){
			func(v *ProviderVertexConfig) { v.Project = "project-b" },
			func(v *ProviderVertexConfig) { v.Location = "us-east5" },
			func(v *ProviderVertexConfig) { v.CredentialsFileRef = "env:ADC_B" },
			func(v *ProviderVertexConfig) {
				v.Auth = ProviderVertexAuthAPIKey
				v.APIKeyRef = "env:KEY"
				v.CredentialsFileRef = ""
			},
		} {
			changed := baseline
			changed.Vertex = baseline.Vertex.Clone()
			mutate(changed.Vertex)
			if baseline.LaunchFingerprint() == changed.LaunchFingerprint() {
				t.Fatal("changed Vertex route reused native identity")
			}
		}
		disabled := direct
		disabled.Vertex = baseline.Vertex.Clone()
		disabled.Vertex.Enabled = new(false)
		if disabled.LaunchFingerprint() != direct.LaunchFingerprint() {
			t.Fatal("disabled Vertex changed direct identity")
		}
	})
}
