package providers

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
)

func TestVertexAuthClassificationAndPreStart(t *testing.T) {
	t.Parallel()
	t.Run("Should propagate cancellation instead of diagnosing missing ADC", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		provider := compozyconfig.ProviderConfig{
			Command: "gemini --acp",
			Vertex:  &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"},
		}
		env := &ProbeEnv{
			ProviderName: "gemini",
			ResolveCommand: func(context.Context, string, []string, string) (string, error) {
				cancel()
				return "/bin/gemini", nil
			},
		}
		if _, err := ClassifyDeclared(ctx, provider, env); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled readiness: %v", err)
		}
	})
	t.Run("Should check the declared team ADC directory instead of the operator account", func(t *testing.T) {
		t.Parallel()
		team, operator := t.TempDir(), t.TempDir()
		file := "application_default_credentials.json"
		operatorPath := filepath.Join(operator, file)
		if err := os.WriteFile(operatorPath, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		provider := compozyconfig.ProviderConfig{
			Command: "gemini --acp", Vertex: &compozyconfig.ProviderVertexConfig{Project: "demo", Location: "global"},
			SessionEnv: compozyconfig.SessionEnv{"CLOUDSDK_CONFIG": {Ref: "env:TEAM_DIR", Required: true}},
		}
		env := &ProbeEnv{
			ProviderName:   "gemini",
			CommandEnv:     []string{"GOOGLE_APPLICATION_CREDENTIALS=" + operatorPath, "CLOUDSDK_CONFIG=" + operator},
			LookupEnv:      func(k string) (string, bool) { return team, k == "TEAM_DIR" },
			ResolveCommand: func(context.Context, string, []string, string) (string, error) { return "/bin/gemini", nil },
		}
		status, err := ClassifyDeclared(t.Context(), provider, env)
		if err != nil || status.State != ProviderAuthStateNeedsLogin {
			t.Fatalf("missing team ADC: %v %v", status, err)
		}
		if err := os.WriteFile(filepath.Join(team, file), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		env.CommandEnv = nil
		status, err = ClassifyDeclared(t.Context(), provider, env)
		if err != nil || status.State != ProviderAuthStateAuthenticated || !status.Unverified {
			t.Fatalf("present team ADC: %v %v", status, err)
		}
	})

	t.Run("Should authenticate Claude on Vertex via local ADC without running claude auth status", func(t *testing.T) {
		t.Parallel()

		gcloudDir := t.TempDir()
		adcPath := filepath.Join(gcloudDir, "application_default_credentials.json")
		if err := os.WriteFile(adcPath, []byte(`{"type":"authorized_user"}`), 0o600); err != nil {
			t.Fatalf("write ADC fixture: %v", err)
		}

		provider := compozyconfig.ProviderConfig{
			Command:       "claude",
			AuthStatusCmd: "claude auth status",
			AuthLoginCmd:  "claude auth login",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:  "gcp-proj",
				Location: "global",
			},
		}

		statusCmdRan := false
		probeEnv := &ProbeEnv{
			ProviderName: "claude",
			CommandEnv:   []string{"CLOUDSDK_CONFIG=" + gcloudDir},
			LookPath:     func(string) (string, error) { return "/usr/local/bin/claude", nil },
			ResolveCommand: func(context.Context, string, []string, string) (string, error) {
				return "/usr/local/bin/claude", nil
			},
			RunCommand: func(context.Context, ProviderAuthCommandSpec) (ProviderAuthCommandResult, error) {
				statusCmdRan = true
				return ProviderAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
			},
		}

		classification, err := ClassifyDeclared(t.Context(), provider, probeEnv)
		if err != nil {
			t.Fatalf("ClassifyDeclared error = %v", err)
		}
		if classification.State != ProviderAuthStateAuthenticated {
			t.Fatalf(
				"State = %q, want %q (msg=%q)",
				classification.State,
				ProviderAuthStateAuthenticated,
				classification.Message,
			)
		}

		report := runPreStart(t.Context(), provider, probeEnv, nil)
		if report.Item != nil || report.Cause != nil {
			t.Fatalf("runPreStart = %#v, want clean success", report)
		}
		if statusCmdRan {
			t.Fatal("claude auth status ran for Vertex-enabled provider, want skipped")
		}

		probe, err := RunAuthStatusProbe(t.Context(), provider, probeEnv, time.Now)
		if err != nil {
			t.Fatalf("RunAuthStatusProbe error = %v", err)
		}
		if probe.Ran || probe.Classification.State != ProviderAuthStateAuthenticated {
			t.Fatalf("RunAuthStatusProbe = %#v, want declared authenticated without a live probe", probe)
		}

		descriptor := DescribeProviderLogin(provider, nil, classification)
		if descriptor.Configured {
			t.Fatalf("DescribeProviderLogin.Configured = true, want false for Vertex provider")
		}
	})

	t.Run("Should report needs_login when ADC file is missing", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			Command: "gemini --acp",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Project:  "gcp-proj",
				Location: "us-central1",
			},
		}
		probeEnv := &ProbeEnv{
			ProviderName: "gemini",
			CommandEnv:   []string{"CLOUDSDK_CONFIG=" + t.TempDir()},
			LookPath:     func(string) (string, error) { return "/usr/local/bin/gemini", nil },
			ResolveCommand: func(context.Context, string, []string, string) (string, error) {
				return "/usr/local/bin/gemini", nil
			},
		}

		classification, err := ClassifyDeclared(t.Context(), provider, probeEnv)
		if err != nil {
			t.Fatalf("ClassifyDeclared error = %v", err)
		}
		if classification.State != ProviderAuthStateNeedsLogin ||
			classification.Code != diagcontract.CodeProviderNotAuthenticated ||
			classification.Kind != ProviderFailureNotAuthenticated ||
			classification.Action != ProviderFailureActionLogin {
			t.Fatalf("State = %q, want %q", classification.State, ProviderAuthStateNeedsLogin)
		}
	})

	t.Run("Should validate Gemini Vertex Express Mode API key slot", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{
			Command: "gemini --acp",
			Vertex: &compozyconfig.ProviderVertexConfig{
				Auth:      compozyconfig.ProviderVertexAuthAPIKey,
				APIKeyRef: "env:VERTEX_EXPRESS_KEY",
			},
		}

		missingEnv := &ProbeEnv{
			ProviderName: "gemini",
			LookupEnv:    func(string) (string, bool) { return "", false },
			LookPath:     func(string) (string, error) { return "/usr/local/bin/gemini", nil },
			ResolveCommand: func(context.Context, string, []string, string) (string, error) {
				return "/usr/local/bin/gemini", nil
			},
		}
		missing, err := ClassifyDeclared(t.Context(), provider, missingEnv)
		if err != nil {
			t.Fatalf("ClassifyDeclared missing error = %v", err)
		}
		if missing.State != ProviderAuthStateMissingCredential ||
			missing.Code != diagcontract.CodeProviderCredentialUnresolved ||
			missing.Kind != ProviderFailureCredentialUnresolved ||
			missing.Action != ProviderFailureActionBindSecret {
			t.Fatalf("missing State = %q, want %q", missing.State, ProviderAuthStateMissingCredential)
		}

		presentEnv := &ProbeEnv{
			ProviderName: "gemini",
			LookupEnv: func(name string) (string, bool) {
				if name == "VERTEX_EXPRESS_KEY" {
					return "test-vertex-key", true
				}
				return "", false
			},
			LookPath: func(string) (string, error) { return "/usr/local/bin/gemini", nil },
			ResolveCommand: func(context.Context, string, []string, string) (string, error) {
				return "/usr/local/bin/gemini", nil
			},
		}
		present, err := ClassifyDeclared(t.Context(), provider, presentEnv)
		if err != nil {
			t.Fatalf("ClassifyDeclared present error = %v", err)
		}
		if present.State != ProviderAuthStateAuthenticated {
			t.Fatalf("present State = %q, want %q", present.State, ProviderAuthStateAuthenticated)
		}
	})
}

func TestVertexProfileAndRequiredBindings(t *testing.T) {
	t.Parallel()
	t.Run("Should classify the selected profile without changing the fallback", func(t *testing.T) {
		t.Parallel()
		ref := "vault:profiles/team/providers/gemini/vertex_api_key"
		provider := compozyconfig.ProviderConfig{
			Command: "gemini",
			Vertex:  &compozyconfig.ProviderVertexConfig{APIKeyRef: "vault:providers/gemini/key"},
		}
		effective, err := ProfileProviderConfig(
			t.Context(),
			"gemini",
			"team",
			provider,
			profileCredentialMetadata{ref: true},
		)
		if err != nil {
			t.Fatal(err)
		}
		if effective.Vertex.APIKeyRef != ref || provider.Vertex.APIKeyRef == ref {
			t.Fatal("profile reference was not isolated")
		}
		env := &ProbeEnv{
			ProviderName:   "gemini",
			Vault:          profileCredentialMetadata{ref: true},
			LookPath:       func(string) (string, error) { return "/bin/gemini", nil },
			ResolveCommand: func(context.Context, string, []string, string) (string, error) { return "/bin/gemini", nil },
		}
		got, err := ClassifyDeclared(t.Context(), effective, env)
		if err != nil || got.State != ProviderAuthStateAuthenticated {
			t.Fatalf("profile readiness = %#v, %v", got, err)
		}
		effective.CredentialSlots = []compozyconfig.ProviderCredentialSlot{
			{Name: "aux", TargetEnv: "AUX", SecretRef: "vault:providers/gemini/aux", Required: true},
		}
		got, err = ClassifyDeclared(t.Context(), effective, env)
		if err != nil || got.State != ProviderAuthStateMissingCredential {
			t.Fatalf("aux readiness = %#v, %v", got, err)
		}
	})
}

func TestVertexNativeBridgeReadiness(t *testing.T) {
	t.Parallel()
	t.Run("Should require Claude behind the adapter", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.ProviderConfig{
			Command: "npx -y @agentclientprotocol/claude-agent-acp@latest",
			Vertex:  &compozyconfig.ProviderVertexConfig{Project: "project", Location: "global"},
		}
		env := &ProbeEnv{
			ProviderName:   "claude",
			ResolveCommand: func(context.Context, string, []string, string) (string, error) { return "/bin/npx", nil },
			LookPath:       func(string) (string, error) { return "", exec.ErrNotFound },
		}
		got, err := ClassifyDeclared(t.Context(), provider, env)
		if err != nil || got.State != ProviderAuthStateMissingCLI {
			t.Fatalf("bridge readiness = %#v, %v", got, err)
		}
	})
}
