package providers

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestVertexAuthClassificationAndPreStart(t *testing.T) {
	t.Parallel()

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
		if !probe.Ran || probe.Classification.State != ProviderAuthStateAuthenticated {
			t.Fatalf("RunAuthStatusProbe = %#v, want ran+authenticated", probe)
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
		if classification.State != ProviderAuthStateNeedsLogin {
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
		if missing.State != ProviderAuthStateMissingCredential {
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
