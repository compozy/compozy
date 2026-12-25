package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestClassifyProviderVertexConfigPaths(t *testing.T) {
	t.Parallel()

	cases := []struct {
		path    string
		kind    configSetValueKind
		wantErr bool
	}{
		{path: "providers.claude.vertex.enabled", kind: configSetBool},
		{path: "providers.claude.vertex.project", kind: configSetString},
		{path: "providers.claude.vertex.location", kind: configSetString},
		{path: "providers.claude.vertex.auth", kind: configSetString},
		{path: "providers.claude.vertex.credentials_file_ref", kind: configSetString},
		{path: "providers.gemini.vertex.api_key_ref", kind: configSetString},
		{path: "providers.gemini.vertex.express_discovery_endpoint", kind: configSetString},
		{path: "providers.gemini.vertex.unknown", wantErr: true},
	}

	for _, tc := range cases {
		t.Run("Should classify CLI mutation "+tc.path, func(t *testing.T) {
			t.Parallel()

			segments := strings.Split(tc.path, ".")
			kind, redacted, err := classifyConfigMutationPath(segments)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), tc.path) ||
					!strings.Contains(err.Error(), "not supported by config set") {
					t.Fatalf("classifyConfigMutationPath(%q) error = %v, want unsupported path", tc.path, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("classifyConfigMutationPath(%q) error = %v", tc.path, err)
			}
			if kind != tc.kind || redacted {
				t.Fatalf(
					"classifyConfigMutationPath(%q) = (%v, %v), want (%v, false)",
					tc.path,
					kind,
					redacted,
					tc.kind,
				)
			}
		})
	}
}

func TestConfigSetProviderVertexRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("Should round-trip Vertex settings through user-scoped CLI writes", func(t *testing.T) {
		t.Parallel()
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{})
		steps := [][]string{
			{"config", "set", "providers.claude.vertex.enabled", "false", "--scope", "user", "-o", "json"},
			{"config", "set", "providers.claude.vertex.project", "acme-vertex-prod", "--scope", "user", "-o", "json"},
			{"config", "set", "providers.claude.vertex.location", "us-east5", "--scope", "user", "-o", "json"},
			{"config", "set", "providers.claude.vertex.auth", "adc", "--scope", "user", "-o", "json"},
			{
				"config", "set", "providers.claude.vertex.credentials_file_ref",
				"env:GOOGLE_APPLICATION_CREDENTIALS", "--scope", "user", "-o", "json",
			},
			{"config", "set", "providers.claude.vertex.enabled", "true", "--scope", "user", "-o", "json"},
		}
		for _, args := range steps {
			if _, _, err := executeRootCommand(t, deps, args...); err != nil {
				t.Fatalf("compozy %s error = %v", strings.Join(args, " "), err)
			}
		}

		home, err := deps.resolveHome()
		if err != nil {
			t.Fatalf("resolveHome() error = %v", err)
		}
		cfg, err := compozyconfig.LoadGlobalConfig(home)
		if err != nil {
			t.Fatalf("LoadGlobalConfig() error = %v", err)
		}
		vertex := cfg.Providers["claude"].Vertex
		if vertex == nil || !vertex.EffectiveEnabled() ||
			vertex.Project != "acme-vertex-prod" ||
			vertex.Location != "us-east5" ||
			vertex.Auth != compozyconfig.ProviderVertexAuthADC ||
			vertex.CredentialsFileRef != "env:GOOGLE_APPLICATION_CREDENTIALS" {
			t.Fatalf("loaded providers.claude.vertex = %#v", vertex)
		}
	})
}

func TestProviderInspectVertexOutput(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should expose Vertex references in JSON and human inspect output without leaking secrets",
		func(t *testing.T) {
			t.Parallel()

			credsPath := filepath.Join(t.TempDir(), "vertex-service-account.json")
			if err := os.WriteFile(credsPath, []byte(`{"type":"service_account"}`), 0o600); err != nil {
				t.Fatalf("WriteFile(credsPath) error = %v", err)
			}
			client := &profileAwareStubClient{
				stubClient: withWorkspaceResolution(&stubClient{}),
				profileClientStub: &profileClientStub{profiles: []contract.Profile{
					{Name: "default", State: "active"},
				}},
			}
			deps := newTestDeps(t, client)
			deps.resolveProviderAuthCommand = func(_ context.Context, command string, _ []string, _ string) (string, error) {
				return "/usr/local/bin/" + command, nil
			}
			originalGetenv := deps.getenv
			deps.getenv = func(name string) string {
				if name == "VERTEX_SA_SECRET_CANARY" {
					return credsPath
				}
				return originalGetenv(name)
			}
			deps.loadConfig = func() (compozyconfig.Config, error) {
				cfg := compozyconfig.DefaultWithHome(mustTestHomePaths(t))
				cfg.Providers["claude"] = compozyconfig.ProviderConfig{
					Vertex: &compozyconfig.ProviderVertexConfig{
						Enabled:            new(true),
						Project:            "acme-vertex-prod",
						Location:           "us-east5",
						Auth:               compozyconfig.ProviderVertexAuthADC,
						CredentialsFileRef: "env:VERTEX_SA_SECRET_CANARY",
					},
				}
				return cfg, nil
			}

			stdout, _, err := executeRootCommand(t, deps, "provider", "inspect", "claude", "-o", "json")
			if err != nil {
				t.Fatalf("provider inspect -o json error = %v", err)
			}
			var record providerAuthStatusRecord
			if err := json.Unmarshal([]byte(stdout), &record); err != nil {
				t.Fatalf("json.Unmarshal(provider inspect) error = %v", err)
			}
			if got, want := record.State, "authenticated"; got != want {
				t.Fatalf("record.State = %q, want %q (message=%q)", got, want, record.Message)
			}
			if record.Vertex == nil || !record.Vertex.Enabled ||
				record.Vertex.Project != "acme-vertex-prod" ||
				record.Vertex.Location != "us-east5" ||
				record.Vertex.Auth != "adc" ||
				record.Vertex.CredentialsFileRef != "env:VERTEX_SA_SECRET_CANARY" ||
				record.Vertex.APIKeyRef != "" {
				t.Fatalf("record.Vertex = %#v", record.Vertex)
			}
			if strings.Contains(stdout, credsPath) {
				t.Fatalf("provider inspect json leaked env value %q: %s", credsPath, stdout)
			}

			human, _, err := executeRootCommand(t, deps, "provider", "inspect", "claude", "-o", "human")
			if err != nil {
				t.Fatalf("provider inspect -o human error = %v", err)
			}
			for _, want := range []string{
				"Vertex AI",
				"acme-vertex-prod",
				"us-east5",
				"adc",
				"env:VERTEX_SA_SECRET_CANARY",
			} {
				if !strings.Contains(human, want) {
					t.Fatalf("provider inspect human output missing %q:\n%s", want, human)
				}
			}
			if strings.Contains(human, credsPath) {
				t.Fatalf("provider inspect human leaked env value %q:\n%s", credsPath, human)
			}
		},
	)
}
