package modelcatalog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func installFakeCatalogBinary(t *testing.T, dir, name string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) error = %v", path, err)
	}
}

type stubCatalogRouteSource struct {
	route    acp.ProviderRoute
	err      error
	owners   map[string]string
	activeID string
}

func (s stubCatalogRouteSource) Route(_ context.Context, _ string) (acp.ProviderRoute, error) {
	return s.route, s.err
}

func (s stubCatalogRouteSource) ModelOwners() map[string]string {
	return s.owners
}

func (s stubCatalogRouteSource) ActiveRouteIdentity(_ string) string {
	return s.activeID
}

type recordingACPModelProbe struct {
	called     int
	lastReq    ACPModelProbeRequest
	inspection acp.SessionModelInspection
	err        error
}

func (p *recordingACPModelProbe) InspectModels(
	_ context.Context,
	req ACPModelProbeRequest,
) (acp.SessionModelInspection, error) {
	p.called++
	p.lastReq = req
	return p.inspection, p.err
}

type failingCodexModelProbe struct {
	called int
}

func (p *failingCodexModelProbe) InspectCodexModels(
	_ context.Context,
	_ DiscoveryCommandRequest,
) ([]CodexModelMetadata, error) {
	p.called++
	return nil, errors.New("native codex app-server must not run when routed")
}

func TestLiveProviderSourceProviderProxyRouting(t *testing.T) {
	t.Parallel()

	codexProvider := compozyconfig.BuiltinProviders()["codex"]

	t.Run("Should discover routed Codex through ACP instead of codex app-server and filter owners", func(t *testing.T) {
		t.Parallel()
		route := acp.NewProviderRoute(
			"proxy-route-1",
			"openai",
			"openai",
			"http://127.0.0.1:8317/v1",
			map[string]string{"Authorization": "Bearer secret"},
		)
		owners := map[string]string{
			"gpt-5.4":           "openai",
			"claude-sonnet-4-6": "anthropic",
			"claude-opus-4-6":   "anthropic",
		}
		acpProbe := &recordingACPModelProbe{
			inspection: acp.SessionModelInspection{
				Options: []acp.SessionConfigOption{{
					ID:             "model",
					Category:       "model",
					Kind:           acp.SessionConfigOptionKindSelect,
					CurrentValueID: "claude-sonnet-4-6",
					Values: []acp.SessionConfigOptionValue{
						{Value: "gpt-5.4", Label: "GPT-5.4"},
						{Value: "claude-sonnet-4-6", Label: "Claude Sonnet"},
						{Value: "claude-opus-4-6", Label: "Claude Opus"},
						{Value: "custom-model", Label: "Custom"},
					},
				}},
			},
		}
		binDir := t.TempDir()
		installFakeCatalogBinary(t, binDir, "codex")
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		codexProbe := &failingCodexModelProbe{}
		source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			HomePaths:  homePaths,
			BaseEnv:    []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
			ACPProbe:   acpProbe,
			CodexProbe: codexProbe,
			ProviderRouteSource: stubCatalogRouteSource{
				route:    route,
				owners:   owners,
				activeID: "proxy-route-1",
			},
			WorkingDir: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}

		rows, err := source.ListModels(t.Context(), ListOptions{Now: time.Now()})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if codexProbe.called != 0 {
			t.Fatalf("native Codex probe called %d times, want 0", codexProbe.called)
		}
		if acpProbe.called != 1 || acpProbe.lastReq.ProviderRoute == nil {
			t.Fatalf("ACP probe called %d times with route %v", acpProbe.called, acpProbe.lastReq.ProviderRoute)
		}
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ModelID)
		}
		for _, want := range []string{"gpt-5.4", "claude-sonnet-4-6", "custom-model"} {
			if !slices.Contains(ids, want) {
				t.Fatalf("discovered models = %v, missing %q", ids, want)
			}
		}
		if slices.Contains(ids, "claude-opus-4-6") {
			t.Fatalf("discovered models = %v, should filter unselected anthropic model", ids)
		}
	})

	t.Run("Should fail routed discovery on proxy error without falling back to direct", func(t *testing.T) {
		t.Parallel()
		binDir := t.TempDir()
		installFakeCatalogBinary(t, binDir, "codex")
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		acpProbe := &recordingACPModelProbe{}
		codexProbe := &failingCodexModelProbe{}
		wantErr := errors.New("provider proxy unreachable")
		source, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			HomePaths:           homePaths,
			BaseEnv:             []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
			ACPProbe:            acpProbe,
			CodexProbe:          codexProbe,
			ProviderRouteSource: stubCatalogRouteSource{err: wantErr},
			WorkingDir:          t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		if _, err := source.ListModels(t.Context(), ListOptions{Now: time.Now()}); !errors.Is(err, wantErr) {
			t.Fatalf("ListModels() error = %v, want %v", err, wantErr)
		}
		if acpProbe.called != 0 || codexProbe.called != 0 {
			t.Fatalf("probes ran despite proxy route error: acp=%d codex=%d", acpProbe.called, codexProbe.called)
		}
	})

	t.Run("Should separate catalog execution fingerprints between direct and routed Codex", func(t *testing.T) {
		t.Parallel()
		directSource, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			WorkingDir: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("direct NewLiveProviderSource() error = %v", err)
		}
		routedSource, err := NewLiveProviderSource("codex", codexProvider, &LiveProviderSourcesConfig{
			ProviderRouteSource: stubCatalogRouteSource{activeID: "proxy-route-1"},
			WorkingDir:          directSource.workingDir,
		})
		if err != nil {
			t.Fatalf("routed NewLiveProviderSource() error = %v", err)
		}
		directFP, err := directSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("direct CatalogExecutionFingerprint() error = %v", err)
		}
		routedFP, err := routedSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("routed CatalogExecutionFingerprint() error = %v", err)
		}
		if directFP == routedFP {
			t.Fatalf("direct and routed fingerprints collided: %q", directFP)
		}
	})
}
