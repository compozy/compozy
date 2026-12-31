package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/apptoken"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
	"github.com/compozy/compozy/internal/providerusage"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/vault"
	"github.com/gin-gonic/gin"
)

func TestDaemonModelCatalogWiring(t *testing.T) {
	t.Parallel()
	t.Run("Should keep live discovery independent of the models dev deadline", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		daemon := newTestDaemon(t, home, &cfg)
		sources, err := daemon.modelCatalogSources(
			&bootState{cfg: cfg},
			&http.Client{Timeout: time.Second},
			modelcatalog.DefaultLiveDiscoveryTimeout,
		)
		if err != nil {
			t.Fatal(err)
		}
		runtime := &modelCatalogRuntime{
			timeout:     modelCatalogRefreshCleanupGrace,
			liveSources: make(map[string]*modelcatalog.LiveProviderSource),
		}
		for _, source := range sources {
			if live, ok := source.(*modelcatalog.LiveProviderSource); ok {
				runtime.liveSources[live.ProviderIDs()[0]] = live
			}
		}
		claude := runtime.liveSources["claude"]
		if claude == nil || claude.DiscoveryTimeout() != 60*time.Second {
			t.Fatalf("Claude discovery deadline = %#v", claude)
		}
		if got := runtime.refreshTimeout("claude"); got < claude.DiscoveryTimeout()+modelCatalogRefreshCleanupGrace {
			t.Fatalf("outer refresh deadline %s truncates live discovery", got)
		}
		provider := compozyconfig.BuiltinProviders()["claude"]
		provider.Models.Discovery.Timeout = "90s"
		custom, err := modelcatalog.NewLiveProviderSource("claude", provider, &modelcatalog.LiveProviderSourcesConfig{})
		if err != nil {
			t.Fatal(err)
		}
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"claude": custom, "cursor": claude}
		if got := runtime.refreshTimeout(""); got != 150*time.Second+modelCatalogRefreshCleanupGrace {
			t.Fatalf("aggregate refresh deadline = %s, want both sequential probe budgets", got)
		}

		if got := runtime.refreshTimeout("claude"); got != 90*time.Second+modelCatalogRefreshCleanupGrace {
			t.Fatalf("configured refresh deadline = %s", got)
		}
		service := newManuallyReleasedModelCatalogService()
		running, err := newModelCatalogRuntime(
			t.Context(),
			service,
			discardLogger(),
			nil,
			modelCatalogRefreshCleanupGrace,
		)
		if err != nil {
			t.Fatal(err)
		}
		running.liveSources = runtime.liveSources
		result := make(chan error, 1)
		go func() {
			_, err := running.Refresh(t.Context(), modelcatalog.RefreshOptions{Force: true})
			result <- err
		}()
		waitForCatalogTestSignal(t, service.started, "aggregate refresh start")
		refreshCtx := <-service.refreshCtx
		deadline, ok := refreshCtx.Deadline()
		close(service.release)
		if err := waitForCatalogTestError(t, result, "aggregate refresh completion"); err != nil {
			t.Error(err)
		}
		if err := running.Shutdown(t.Context()); err != nil {
			t.Error(err)
		}
		if !ok || time.Until(deadline) < 140*time.Second {
			t.Fatalf("aggregate execution deadline = %v, want both sequential discovery budgets", deadline)
		}
	})

	t.Run("Should give live HTTP discovery its provider deadline instead of the models dev client", func(t *testing.T) {
		t.Parallel()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{"models":[{"name":"confirmed"}]}`)); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(server.Close)
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		provider := compozyconfig.BuiltinProviders()["ollama"]
		provider.Command = "ollama-acp"
		provider.AuthMode = compozyconfig.ProviderAuthModeNone
		provider.Models.Discovery.Endpoint = server.URL
		provider.Models.Discovery.Enabled = new(true)
		provider.Models.Discovery.Timeout = "1s"
		cfg.Providers["ollama"] = provider
		daemon := newTestDaemon(t, home, &cfg)
		sources, err := daemon.modelCatalogSources(
			&bootState{cfg: cfg},
			&http.Client{Timeout: time.Nanosecond},
			modelcatalog.DefaultLiveDiscoveryTimeout,
		)
		if err != nil {
			t.Fatal(err)
		}
		for _, source := range sources {
			if source.ID() != modelcatalog.SourceKindProviderLiveID("ollama") {
				continue
			}
			rows, err := source.ListModels(t.Context(), modelcatalog.ListOptions{ProviderID: "ollama"})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || rows[0].ModelID != "confirmed" {
				t.Fatalf("live HTTP rows = %#v", rows)
			}
			return
		}
		t.Fatal("live HTTP source missing")
	})

	t.Run("Should resolve only the selected provider model context window", func(t *testing.T) {
		t.Parallel()
		catalog := &recordingModelCatalogService{models: []modelcatalog.Model{
			{ProviderID: "other", ModelID: "model-a", ContextWindow: new(int64(1))},
			{ProviderID: "claude", ModelID: "other-model", ContextWindow: new(int64(2))},
			{ProviderID: "claude", ModelID: "model-a", ContextWindow: new(int64(256000))},
		}}
		resolver := sessionContextWindowResolver{catalog: catalog}
		window, err := resolver.ContextWindow(t.Context(), "claude", "model-a")
		if err != nil {
			t.Fatal(err)
		}
		if window == nil || *window != 256000 || catalog.lastList.ProviderID != "claude" ||
			!catalog.lastList.SkipRefreshIfEmpty {
			t.Fatalf("window=%v opts=%#v", window, catalog.lastList)
		}
		unknown, err := resolver.ContextWindow(t.Context(), "claude", "missing")
		if err != nil || unknown != nil {
			t.Fatalf("unknown=%v error=%v", unknown, err)
		}
	})

	t.Run("Should register and remove overlay discovery during config reconciliation", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := testHomePaths(t)
		db, err := openDaemonTestGlobalDBAtPath(ctx, home.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		configSource := modelcatalog.NewConfigSource(nil)
		service, err := modelcatalog.NewService(db, []modelcatalog.Source{configSource}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), nil, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := runtime.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		runtime.configSource = configSource
		probe := &configReloadACPProbe{}
		runtime.liveSourceFactory = func(providers map[string]compozyconfig.ProviderConfig) ([]modelcatalog.Source, error) {
			sources := make([]modelcatalog.Source, 0, len(providers))
			for id, provider := range providers {
				source, err := modelcatalog.NewLiveProviderSource(id, provider, &modelcatalog.LiveProviderSourcesConfig{
					HomePaths: home, CommandExecutor: probe,
				})
				if err != nil {
					return nil, err
				}
				sources = append(sources, source)
			}
			return sources, nil
		}
		const overlay = "cursor-secondary"
		cfg := &compozyconfig.Config{Providers: map[string]compozyconfig.ProviderConfig{overlay: {
			RuntimeProvider: "cursor",
			Command:         "cursor-agent acp",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
			Models: compozyconfig.ProviderModelsConfig{
				Discovery: compozyconfig.ProviderModelsDiscoveryConfig{Command: "cursor-new"},
			},
		}}}
		if err := runtime.ReconcileConfig(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		models, err := runtime.ListModels(ctx, modelcatalog.ListOptions{ProviderID: overlay})
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 1 || models[0].ProviderID != overlay || models[0].ModelID != "new-model" {
			t.Fatalf("overlay models = %#v", models)
		}
		if request := probe.LastRequest(t); request.ProviderID != overlay {
			t.Fatalf("probe provider = %q", request.ProviderID)
		}
		callsBeforeDisable := probe.CallCount()
		provider := cfg.Providers[overlay]
		provider.Enabled = new(false)
		cfg.Providers[overlay] = provider
		if err := runtime.ReconcileConfig(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		statuses, err := runtime.Refresh(ctx, modelcatalog.RefreshOptions{ProviderID: overlay, Force: true})
		if err != nil {
			t.Fatalf("Refresh(disabled overlay) error = %v", err)
		}
		if status, ok := findSourceStatus(statuses, modelcatalog.SourceKindProviderLiveID(overlay)); ok {
			t.Errorf("disabled overlay still reports a live source: %#v", status)
		}
		if calls := probe.CallCount(); calls != callsBeforeDisable {
			t.Errorf("discovery calls after disable = %d, want %d", calls, callsBeforeDisable)
		}
		provider.Enabled = nil
		cfg.Providers[overlay] = provider
		if err := runtime.ReconcileConfig(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		if calls := probe.CallCount(); calls != callsBeforeDisable+1 {
			t.Errorf("discovery calls after re-enable = %d, want %d", calls, callsBeforeDisable+1)
		}
		if err := runtime.ReconcileConfig(ctx, &compozyconfig.Config{}); err != nil {
			t.Fatal(err)
		}
		models, err = runtime.ListModels(ctx, modelcatalog.ListOptions{ProviderID: overlay})
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 0 {
			t.Fatalf("removed overlay leaked rows: %#v", models)
		}
		for _, target := range runtime.dynamicRefreshTargets() {
			if target.providerID == overlay {
				t.Fatal("removed overlay still scheduled")
			}
		}

		probe.mu.Lock()
		probe.err = errors.New("overlay discovery offline")
		probe.mu.Unlock()
		if err := runtime.ReconcileConfig(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		models, err = runtime.ListModels(
			ctx,
			modelcatalog.ListOptions{ProviderID: overlay, View: modelcatalog.CatalogViewAll},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 0 {
			t.Fatalf("recreated offline overlay revived deleted account models: %#v", models)
		}
	})

	t.Run("Should preserve builtin model mappings while staging a partial provider override", func(t *testing.T) {
		t.Parallel()

		builtin := compozyconfig.BuiltinProviders()["claude"]
		source, err := modelcatalog.NewLiveProviderSource(
			"claude",
			builtin,
			&modelcatalog.LiveProviderSourcesConfig{},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		runtime := &modelCatalogRuntime{
			liveSources: map[string]*modelcatalog.LiveProviderSource{"claude": source},
		}
		staged, err := runtime.stageLiveProviderConfigs(map[string]compozyconfig.ProviderConfig{
			"claude": {
				AuthMode:     compozyconfig.ProviderAuthModeNone,
				NoneSecurity: compozyconfig.ProviderNoneSecurityLocalTransport,
			},
		})
		if err != nil {
			t.Fatalf("stageLiveProviderConfigs() error = %v", err)
		}
		provider := staged.effective["claude"]
		if provider.Models.Default != builtin.Models.Default ||
			len(provider.Models.Curated) != len(builtin.Models.Curated) {
			t.Fatalf("staged Claude models = %#v, want preserved builtin mappings", provider.Models)
		}
		if provider.Command == "" || provider.EffectiveAuthMode() != compozyconfig.ProviderAuthModeNone {
			t.Fatalf("staged Claude provider = %#v, want builtin command plus auth override", provider)
		}
	})

	t.Run("Should compose catalog service when global DB and config are available", func(t *testing.T) {
		t.Parallel()

		daemonInstance, httpDeps, udsDeps := bootModelCatalogTestDaemon(t, nil)
		if daemonInstance.modelCatalog == nil {
			t.Fatal("boot() modelCatalog = nil, want daemon-owned service")
		}
		if httpDeps.ModelCatalog == nil {
			t.Fatal("HTTP RuntimeDeps ModelCatalog = nil, want injected service")
		}
		if udsDeps.ModelCatalog == nil {
			t.Fatal("UDS RuntimeDeps ModelCatalog = nil, want injected service")
		}

		ctx := testutil.Context(t)
		models, err := httpDeps.ModelCatalog.ListModels(ctx, modelcatalog.ListOptions{ProviderID: "codex"})
		if err != nil {
			t.Fatalf("ModelCatalog.ListModels(codex) error = %v", err)
		}
		if !containsCatalogModel(models, "codex", "gpt-5.6-sol") {
			t.Fatalf("ModelCatalog.ListModels(codex) missing builtin gpt-5.6-sol row: %#v", models)
		}
	})

	t.Run("Should apply live discovery config without coupling metadata edits to provider access", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		provider, err := cfg.ResolveProvider("cursor")
		if err != nil {
			t.Fatalf("ResolveProvider(cursor) error = %v", err)
		}
		provider.Models.Discovery = compozyconfig.ProviderModelsDiscoveryConfig{
			Enabled: new(true),
			Command: "cursor-old",
			Timeout: "2s",
		}
		cfg.Providers = map[string]compozyconfig.ProviderConfig{"cursor": provider}

		probe := &configReloadACPProbe{}
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"cursor",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{
				HomePaths:       homePaths,
				CommandExecutor: probe,
				DefaultTimeout:  5 * time.Second,
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		configSource := modelcatalog.NewConfigSource(cfg.Providers)
		db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		service, err := modelcatalog.NewService(
			db,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{},
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), nil, 5*time.Second)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		runtime.configSource = configSource
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}
		t.Cleanup(func() {
			if shutdownErr := runtime.Shutdown(testutil.Context(t)); shutdownErr != nil {
				t.Fatalf("Shutdown() error = %v", shutdownErr)
			}
			if closeErr := db.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("CloseGlobalDB() error = %v", closeErr)
			}
		})

		if _, err := runtime.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID: "cursor",
			SourceID:   modelcatalog.SourceKindProviderLiveID("cursor"),
			Force:      true,
		}); err != nil {
			t.Fatalf("Refresh(initial cursor) error = %v", err)
		}

		next := cfg
		next.Providers = compozyconfig.CloneProviderConfigs(cfg.Providers)
		provider = next.Providers["cursor"]
		provider.Models.Discovery.Command = "cursor-new"
		provider.Models.Discovery.Timeout = "3s"
		next.Providers["cursor"] = provider
		if err := runtime.ReconcileConfig(ctx, &next); err != nil {
			t.Fatalf("ReconcileConfig(new discovery command) error = %v", err)
		}
		request := probe.LastRequest(t)
		if request.Command != "cursor-new" {
			t.Fatalf("discovery request = %#v, want cursor-new", request)
		}
		if request.Timeout != 3*time.Second {
			t.Fatalf("discovery timeout = %s, want 3s", request.Timeout)
		}
		models, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "cursor",
			View:               modelcatalog.CatalogViewAll,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(after live config) error = %v", err)
		}
		if !containsCatalogModel(models, "cursor", "new-model") ||
			containsCatalogModel(models, "cursor", "old-model") {
			t.Fatalf("ListModels(after live config) = %#v, want only new-model", models)
		}

		callsBeforeMetadata := probe.CallCount()
		provider = next.Providers["cursor"]
		provider.Models.Curated = append(provider.Models.Curated, compozyconfig.ProviderModelConfig{
			ID: "metadata-only",
		})
		next.Providers["cursor"] = provider
		if err := runtime.ReconcileConfig(ctx, &next); err != nil {
			t.Fatalf("ReconcileConfig(metadata only) error = %v", err)
		}
		if calls := probe.CallCount(); calls != callsBeforeMetadata {
			t.Fatalf("discovery calls after metadata edit = %d, want %d", calls, callsBeforeMetadata)
		}

		provider = next.Providers["cursor"]
		provider.Models.Discovery.Command = "cursor-offline"
		next.Providers["cursor"] = provider
		if err := runtime.ReconcileConfig(ctx, &next); err != nil {
			t.Fatalf("ReconcileConfig(offline discovery) error = %v", err)
		}
		models, err = service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "cursor",
			View:               modelcatalog.CatalogViewAll,
			IncludeStale:       true,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(offline discovery) error = %v", err)
		}
		statuses, err := service.ListSourceStatus(
			ctx,
			modelcatalog.StatusOptions{ProviderID: "cursor"},
		)
		if err != nil {
			t.Fatalf("ListSourceStatus(offline discovery) error = %v", err)
		}
		model, ok := findCatalogModel(models, "new-model")
		if !ok || !model.Stale {
			t.Fatalf("offline discovery model/statuses = %#v/%#v, want stale new-model", model, statuses)
		}
		status, ok := findSourceStatus(statuses, modelcatalog.SourceKindProviderLiveID("cursor"))
		if !ok || status.RefreshState != modelcatalog.RefreshStateFailed {
			t.Fatalf("offline live source status = %#v, want failed", status)
		}
		provider = next.Providers["cursor"]
		provider.Models.Discovery.Enabled = new(false)
		next.Providers["cursor"] = provider
		if err := runtime.ReconcileConfig(ctx, &next); err != nil {
			t.Fatalf("ReconcileConfig(disabled discovery) error = %v", err)
		}
		models, err = service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "cursor",
			View:               modelcatalog.CatalogViewAll,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(disabled discovery) error = %v", err)
		}
		if containsCatalogModel(models, "cursor", "new-model") {
			t.Fatalf("ListModels(disabled discovery) = %#v, want live row cleared", models)
		}
		statuses, err = service.ListSourceStatus(
			ctx,
			modelcatalog.StatusOptions{ProviderID: "cursor"},
		)
		if err != nil {
			t.Fatalf("ListSourceStatus(disabled discovery) error = %v", err)
		}
		status, ok = findSourceStatus(statuses, modelcatalog.SourceKindProviderLiveID("cursor"))
		if !ok || status.RefreshState != modelcatalog.RefreshStateDisabled {
			t.Fatalf("disabled live source status = %#v, want disabled", status)
		}
	})

	t.Run("Should publish config and live rows as one serialized generation", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		provider, err := cfg.ResolveProvider("cursor")
		if err != nil {
			t.Fatalf("ResolveProvider(cursor) error = %v", err)
		}
		provider.Models.Default = "config-a"
		provider.Models.Discovery = compozyconfig.ProviderModelsDiscoveryConfig{
			Enabled: new(true),
			Command: "cursor-a",
			Timeout: "2s",
		}
		cfg.Providers = map[string]compozyconfig.ProviderConfig{"cursor": provider}

		probe := newGenerationACPProbe()
		t.Cleanup(probe.releaseAll)
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"cursor",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{
				HomePaths:       homePaths,
				CommandExecutor: probe,
				DefaultTimeout:  5 * time.Second,
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		configSource := modelcatalog.NewConfigSource(cfg.Providers)
		db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		service, err := modelcatalog.NewService(
			db,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{},
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), nil, 5*time.Second)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		runtime.configSource = configSource
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}
		t.Cleanup(func() {
			if shutdownErr := runtime.Shutdown(testutil.Context(t)); shutdownErr != nil {
				t.Fatalf("Shutdown() error = %v", shutdownErr)
			}
			if closeErr := db.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("CloseGlobalDB() error = %v", closeErr)
			}
		})

		refreshA := make(chan error, 1)
		go func() {
			_, refreshErr := runtime.Refresh(ctx, modelcatalog.RefreshOptions{
				ProviderID: "cursor",
				SourceID:   modelcatalog.SourceKindProviderLiveID("cursor"),
				Force:      true,
			})
			refreshA <- refreshErr
		}()
		probe.waitForCommand(t, "cursor-a")

		next := cfg
		next.Providers = compozyconfig.CloneProviderConfigs(cfg.Providers)
		provider = next.Providers["cursor"]
		provider.Models.Default = "config-b"
		provider.Models.Discovery.Command = "cursor-b"
		next.Providers["cursor"] = provider
		reconcileB := make(chan error, 1)
		go func() {
			reconcileB <- runtime.ReconcileConfig(ctx, &next)
		}()

		probe.release("cursor-a")
		if refreshErr := waitForCatalogTestError(t, refreshA, "config A refresh"); refreshErr != nil {
			t.Fatalf("Refresh(config A) error = %v", refreshErr)
		}
		probe.waitForCommand(t, "cursor-b")

		type listResult struct {
			models []modelcatalog.Model
			err    error
		}
		readerStarted := make(chan struct{})
		readerResult := make(chan listResult, 1)
		go func() {
			close(readerStarted)
			models, listErr := runtime.ListModels(ctx, modelcatalog.ListOptions{
				ProviderID:         "cursor",
				View:               modelcatalog.CatalogViewAll,
				IncludeAll:         true,
				SkipRefreshIfEmpty: true,
			})
			readerResult <- listResult{models: models, err: listErr}
		}()
		<-readerStarted
		select {
		case result := <-readerResult:
			t.Fatalf("ListModels() returned during config B publication: %#v", result)
		default:
		}

		probe.release("cursor-b")
		if reconcileErr := waitForCatalogTestError(t, reconcileB, "config B reconcile"); reconcileErr != nil {
			t.Fatalf("ReconcileConfig(config B) error = %v", reconcileErr)
		}
		result := <-readerResult
		if result.err != nil {
			t.Fatalf("ListModels(after config B) error = %v", result.err)
		}
		if !containsCatalogModel(result.models, "cursor", "config-b") ||
			!containsCatalogModel(result.models, "cursor", "live-b") ||
			containsCatalogModel(result.models, "cursor", "config-a") ||
			containsCatalogModel(result.models, "cursor", "live-a") {
			t.Fatalf("ListModels(after config B) = %#v, want only generation B rows", result.models)
		}
		if got, want := probe.commands(), []string{"cursor-a", "cursor-b"}; !slices.Equal(got, want) {
			t.Fatalf("discovery commands = %#v, want %#v", got, want)
		}
	})

	t.Run("Should honor reconciliation cancellation while waiting for an active generation", func(t *testing.T) {
		t.Parallel()

		service := newBlockingModelCatalogService()
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			nil,
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		runtime.configSource = modelcatalog.NewConfigSource(map[string]compozyconfig.ProviderConfig{
			"cursor": {Models: compozyconfig.ProviderModelsConfig{Default: "old-model"}},
		})
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{}

		refreshResult := make(chan error, 1)
		go func() {
			_, refreshErr := runtime.Refresh(testutil.Context(t), modelcatalog.RefreshOptions{
				ProviderID: "cursor",
				Force:      true,
			})
			refreshResult <- refreshErr
		}()
		waitForCatalogTestSignal(t, service.started, "active model catalog refresh")

		alreadyCanceled, cancel := context.WithCancel(testutil.Context(t))
		cancel()
		err = runtime.ReconcileConfig(alreadyCanceled, &compozyconfig.Config{})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReconcileConfig(already canceled) error = %v, want context.Canceled", err)
		}

		canceled := newCancelWhenWaitedContext(testutil.Context(t))
		err = runtime.ReconcileConfig(canceled, &compozyconfig.Config{})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReconcileConfig(wait cancellation) error = %v, want context.Canceled", err)
		}
		if got, want := runtime.configSource.ProviderIDs(), []string{"cursor"}; !slices.Equal(got, want) {
			t.Fatalf("config source providers after canceled reconcile = %#v, want %#v", got, want)
		}

		if err := runtime.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		if refreshErr := waitForCatalogTestError(
			t,
			refreshResult,
			"active refresh shutdown",
		); !errors.Is(refreshErr, context.Canceled) {
			t.Fatalf("Refresh(shutdown) error = %v, want context.Canceled", refreshErr)
		}
	})

	t.Run("Should validate status context before and while waiting for a generation", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		provider, err := cfg.ResolveProvider("cursor")
		if err != nil {
			t.Fatalf("ResolveProvider(cursor) error = %v", err)
		}
		provider.Models.Discovery = compozyconfig.ProviderModelsDiscoveryConfig{
			Enabled: new(true),
			Command: "cursor-a",
			Timeout: "2s",
		}
		cfg.Providers = map[string]compozyconfig.ProviderConfig{"cursor": provider}
		probe := newGenerationACPProbe()
		t.Cleanup(probe.releaseAll)
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"cursor",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{
				HomePaths:       homePaths,
				CommandExecutor: probe,
				DefaultTimeout:  5 * time.Second,
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		configSource := modelcatalog.NewConfigSource(cfg.Providers)
		db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		service, err := modelcatalog.NewService(
			db,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{},
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), nil, 5*time.Second)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		runtime.configSource = configSource
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}
		t.Cleanup(func() {
			if shutdownErr := runtime.Shutdown(testutil.Context(t)); shutdownErr != nil {
				t.Fatalf("Shutdown() error = %v", shutdownErr)
			}
			if closeErr := db.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("CloseGlobalDB() error = %v", closeErr)
			}
		})

		next := cfg
		next.Providers = compozyconfig.CloneProviderConfigs(cfg.Providers)
		provider = next.Providers["cursor"]
		provider.Models.Discovery.Command = "cursor-b"
		next.Providers["cursor"] = provider
		reconcileResult := make(chan error, 1)
		go func() {
			reconcileResult <- runtime.ReconcileConfig(ctx, &next)
		}()
		probe.waitForCommand(t, "cursor-b")

		type statusResult struct {
			statuses []modelcatalog.SourceStatus
			err      error
		}
		nilResult := make(chan statusResult, 1)
		go func() {
			var missing context.Context
			statuses, statusErr := runtime.ListSourceStatus(
				missing,
				modelcatalog.StatusOptions{ProviderID: "cursor"},
			)
			nilResult <- statusResult{statuses: statuses, err: statusErr}
		}()
		select {
		case result := <-nilResult:
			if result.err == nil {
				t.Fatal("ListSourceStatus(nil context) error = nil, want validation error")
			}
		case <-time.After(time.Second):
			t.Fatal("ListSourceStatus(nil context) waited for generation lock")
		}

		canceledResult := make(chan statusResult, 1)
		go func() {
			statuses, statusErr := runtime.ListSourceStatus(
				newCancelWhenWaitedContext(ctx),
				modelcatalog.StatusOptions{ProviderID: "cursor"},
			)
			canceledResult <- statusResult{statuses: statuses, err: statusErr}
		}()
		select {
		case result := <-canceledResult:
			if !errors.Is(result.err, context.Canceled) {
				t.Fatalf("ListSourceStatus(wait cancellation) error = %v, want context.Canceled", result.err)
			}
		case <-time.After(time.Second):
			t.Fatal("ListSourceStatus(canceled context) waited for generation publication")
		}

		probe.release("cursor-b")
		if reconcileErr := waitForCatalogTestError(
			t,
			reconcileResult,
			"status generation reconcile",
		); reconcileErr != nil {
			t.Fatalf("ReconcileConfig() error = %v", reconcileErr)
		}
	})

	t.Run("Should keep the previous generation when a later provider publication fails", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		providers := make(map[string]compozyconfig.ProviderConfig, 2)
		for _, providerID := range []string{"claude", "codex"} {
			provider, err := cfg.ResolveProvider(providerID)
			if err != nil {
				t.Fatalf("ResolveProvider(%s) error = %v", providerID, err)
			}
			provider.Models = compozyconfig.ProviderModelsConfig{Default: "old-" + providerID}
			providers[providerID] = provider
		}
		cfg.Providers = providers
		configSource := modelcatalog.NewConfigSource(cfg.Providers)
		db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		service, err := modelcatalog.NewService(
			db,
			[]modelcatalog.Source{configSource},
			modelcatalog.MergeOptions{},
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		for _, providerID := range []string{"claude", "codex"} {
			if _, refreshErr := service.Refresh(ctx, modelcatalog.RefreshOptions{
				ProviderID: providerID,
				SourceID:   modelcatalog.SourceIDConfig,
				Force:      true,
			}); refreshErr != nil {
				t.Fatalf("Refresh(seed %s) error = %v", providerID, refreshErr)
			}
		}
		runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), nil, 5*time.Second)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		runtime.configSource = configSource
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{}
		t.Cleanup(func() {
			if shutdownErr := runtime.Shutdown(testutil.Context(t)); shutdownErr != nil {
				t.Fatalf("Shutdown() error = %v", shutdownErr)
			}
			if closeErr := db.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("CloseGlobalDB() error = %v", closeErr)
			}
		})

		next := cfg
		next.Providers = compozyconfig.CloneProviderConfigs(cfg.Providers)
		claude := next.Providers["claude"]
		claude.Models = compozyconfig.ProviderModelsConfig{Default: "new-claude"}
		next.Providers["claude"] = claude
		codex := next.Providers["codex"]
		codex.Models = compozyconfig.ProviderModelsConfig{
			Default: "new-codex",
			Curated: []compozyconfig.ProviderModelConfig{{
				ID:               "invalid-codex",
				ReasoningEfforts: []string{"high", "high"},
			}},
		}
		next.Providers["codex"] = codex
		err = runtime.ReconcileConfig(ctx, &next)
		if err == nil {
			t.Fatal("ReconcileConfig() error = nil, want later provider persistence failure")
		}

		models, listErr := runtime.ListModels(ctx, modelcatalog.ListOptions{
			View:               modelcatalog.CatalogViewAll,
			IncludeAll:         true,
			SkipRefreshIfEmpty: true,
		})
		if listErr != nil {
			t.Fatalf("ListModels(after failed generation) error = %v", listErr)
		}
		got := make([]string, 0, len(models))
		for _, model := range models {
			got = append(got, model.ProviderID+"/"+model.ModelID)
		}
		want := []string{"claude/old-claude", "codex/old-codex"}
		if !slices.Equal(got, want) {
			t.Fatalf("models after failed generation = %#v, want %#v", got, want)
		}
		for _, providerID := range []string{"claude", "codex"} {
			rows, sourceErr := configSource.ListModels(ctx, modelcatalog.ListOptions{ProviderID: providerID})
			if sourceErr != nil {
				t.Fatalf("config source ListModels(%s) error = %v", providerID, sourceErr)
			}
			if len(rows) != 1 || rows[0].ModelID != "old-"+providerID {
				t.Fatalf("config source rows for %s = %#v, want previous generation", providerID, rows)
			}
		}
	})

	t.Run("Should return live status persistence failures from config reconciliation", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		provider, err := cfg.ResolveProvider("cursor")
		if err != nil {
			t.Fatalf("ResolveProvider(cursor) error = %v", err)
		}
		provider.Models.Discovery = compozyconfig.ProviderModelsDiscoveryConfig{
			Enabled: new(true),
			Command: "cursor-old",
			Timeout: "2s",
		}
		cfg.Providers = map[string]compozyconfig.ProviderConfig{"cursor": provider}

		probe := &configReloadACPProbe{}
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"cursor",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{
				HomePaths:       homePaths,
				CommandExecutor: probe,
				DefaultTimeout:  5 * time.Second,
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		configSource := modelcatalog.NewConfigSource(cfg.Providers)
		db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		persistErr := errors.New("catalog persistence unavailable")
		store := &failingModelCatalogStore{
			Store:        db,
			failedSource: modelcatalog.SourceKindProviderLiveID("cursor"),
			err:          persistErr,
		}
		service, err := modelcatalog.NewService(
			store,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{},
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), nil, 5*time.Second)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		runtime.configSource = configSource
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}
		t.Cleanup(func() {
			if shutdownErr := runtime.Shutdown(testutil.Context(t)); shutdownErr != nil {
				t.Fatalf("Shutdown() error = %v", shutdownErr)
			}
			if closeErr := db.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("CloseGlobalDB() error = %v", closeErr)
			}
		})

		next := cfg
		next.Providers = compozyconfig.CloneProviderConfigs(cfg.Providers)
		provider = next.Providers["cursor"]
		provider.Models.Discovery.Command = "cursor-offline"
		next.Providers["cursor"] = provider
		err = runtime.ReconcileConfig(ctx, &next)
		if !errors.Is(err, persistErr) {
			t.Fatalf("ReconcileConfig() error = %v, want persistence identity", err)
		}
		statuses, statusErr := db.ListSourceStatus(
			ctx,
			modelcatalog.StatusOptions{ProviderID: "cursor"},
		)
		if statusErr != nil {
			t.Fatalf("ListSourceStatus(cursor) error = %v", statusErr)
		}
		if status, ok := findSourceStatus(statuses, modelcatalog.SourceKindProviderLiveID("cursor")); ok &&
			status.RefreshState == modelcatalog.RefreshStateFailed {
			t.Fatalf("live source status = %#v, want no unpersisted failure", status)
		}
		rows, sourceErr := liveSource.ListModels(ctx, modelcatalog.ListOptions{ProviderID: "cursor"})
		if sourceErr != nil {
			t.Fatalf("live source ListModels(after failed reconcile) error = %v", sourceErr)
		}
		if len(rows) != 1 || rows[0].ModelID != "old-model" {
			t.Fatalf("live source rows after failed reconcile = %#v, want old provider snapshot", rows)
		}
		if request := probe.LastRequest(t); request.Command != "cursor-old" {
			t.Fatalf("live source command after failed reconcile = %q, want cursor-old", request.Command)
		}
	})

	t.Run("Should rehydrate explicit curation before the first client list", func(t *testing.T) {
		t.Parallel()

		_, httpDeps, _ := bootModelCatalogTestDaemonWithSetup(
			t,
			func(cfg *compozyconfig.Config) {
				provider := cfg.Providers["codex"]
				// Rehydration must use persisted rows while the provider is unavailable.
				provider.Command = filepath.Join(t.TempDir(), "missing-codex")
				provider.Models = compozyconfig.ProviderModelsConfig{
					Default: "operator-default-only",
					Curated: []compozyconfig.ProviderModelConfig{{ID: "gpt-5.6-sol"}},
				}
				if cfg.Providers == nil {
					cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
				}
				cfg.Providers["codex"] = provider
			},
			seedPreExplicitCurationRows,
		)

		ctx := testutil.Context(t)
		curated, err := httpDeps.ModelCatalog.ListModels(ctx, modelcatalog.ListOptions{ProviderID: "codex"})
		if err != nil {
			t.Fatalf("ModelCatalog.ListModels(curated) error = %v", err)
		}
		sol, ok := findCatalogModel(curated, "gpt-5.6-sol")
		if !ok || !sol.ExplicitlyCurated || !sol.Curated {
			t.Fatalf("curated gpt-5.6-sol = %#v, want explicit curated row", sol)
		}
		if containsCatalogModel(curated, "codex", "operator-default-only") {
			t.Fatalf("curated models = %#v, want default-only config row excluded", curated)
		}
		if containsCatalogModel(curated, "codex", "provider-live-only") {
			t.Fatalf("curated models = %#v, want live-only row excluded", curated)
		}

		all, err := httpDeps.ModelCatalog.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID: "codex",
			View:       modelcatalog.CatalogViewAll,
		})
		if err != nil {
			t.Fatalf("ModelCatalog.ListModels(all) error = %v", err)
		}
		defaultOnly, ok := findCatalogModel(all, "operator-default-only")
		if !ok || defaultOnly.ExplicitlyCurated || defaultOnly.Curated {
			t.Fatalf("all default-only model = %#v, want non-explicit non-curated row", defaultOnly)
		}
		if _, ok := findCatalogModel(all, "provider-live-only"); !ok {
			t.Fatalf("all models = %#v, want live-only row preserved", all)
		}
	})

	t.Run("Should record live source status when optional dependency is missing", func(t *testing.T) {
		t.Parallel()

		missingOpenCode := filepath.Join(t.TempDir(), "missing-opencode")
		daemonInstance, _, _ := bootModelCatalogTestDaemon(t, func(cfg *compozyconfig.Config) {
			provider, err := cfg.ResolveProvider("opencode")
			if err != nil {
				t.Fatalf("ResolveProvider(opencode) error = %v", err)
			}
			provider.Models.Discovery.Command = missingOpenCode + " models --verbose"
			cfg.Providers["opencode"] = provider
		})
		ctx := testutil.Context(t)
		refreshStatuses, err := daemonInstance.modelCatalog.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID: "opencode",
			SourceID:   modelcatalog.SourceKindProviderLiveID("opencode"),
			Force:      true,
		})
		if !errors.Is(err, modelcatalog.ErrAllSourcesFailed) {
			t.Fatalf(
				"ModelCatalog.Refresh(opencode live) statuses/error = %#v/%v, want ErrAllSourcesFailed",
				refreshStatuses,
				err,
			)
		}
		if _, ok := findSourceStatus(
			refreshStatuses,
			modelcatalog.SourceKindProviderLiveID("opencode"),
		); !ok {
			t.Fatalf("ModelCatalog.Refresh(opencode live) statuses = %#v, want provider_live status", refreshStatuses)
		}

		statuses, err := daemonInstance.modelCatalog.ListSourceStatus(
			ctx,
			modelcatalog.StatusOptions{ProviderID: "opencode"},
		)
		if err != nil {
			t.Fatalf("ModelCatalog.ListSourceStatus(opencode) error = %v", err)
		}
		status, ok := findSourceStatus(statuses, modelcatalog.SourceKindProviderLiveID("opencode"))
		if !ok {
			t.Fatalf("ListSourceStatus(opencode) missing provider_live status: %#v", statuses)
		}
		if got, want := status.RefreshState, modelcatalog.RefreshStateFailed; got != want {
			t.Fatalf("provider_live refresh state = %q, want %q", got, want)
		}
		if status.LastError == "" {
			t.Fatal("provider_live LastError = empty, want redacted failure detail")
		}
	})

	t.Run("Should publish native Agy models inside the effective command context", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		provider, err := cfg.ResolveProvider("agy")
		if err != nil {
			t.Fatalf("ResolveProvider(agy) error = %v", err)
		}
		if provider.EffectiveHomePolicy() != compozyconfig.ProviderHomePolicyOperator {
			t.Fatalf("agy home policy = %q, want operator", provider.EffectiveHomePolicy())
		}
		// Antigravity CLI 1.5.9 shape: the `model` config option advertises seven
		// logical IDs while a separate legacy list repeats 18 effort-suffixed
		// transport aliases. Selecting each model re-announces its own thought
		// levels, so Argon's three must not cap Hydrogen's four.
		logicalModels := []struct {
			id      string
			efforts []string
			current string
		}{
			{id: "gemini-4-argon", efforts: []string{"low", "medium", "high"}, current: "medium"},
			{id: "gemini-4-hydrogen", efforts: []string{"low", "medium", "high", "xhigh"}, current: "medium"},
			{id: "gemini-pro-orchestrator-g1-pro", efforts: []string{"low", "medium", "high"}, current: "medium"},
			{id: "gemini-3.8-flash", efforts: []string{"low", "medium", "high"}, current: "high"},
			{id: "claude-opus-5-5", efforts: []string{"low", "medium", "high"}, current: "medium"},
			{id: "claude-sonnet-5-5", efforts: []string{"low", "high"}, current: "high"},
			{id: "gpt-oss-120b-medium", efforts: []string{"low", "medium", "high"}, current: "medium"},
		}
		modelValues := make([]acp.SessionConfigOptionValue, 0, len(logicalModels))
		for _, model := range logicalModels {
			modelValues = append(modelValues, acp.SessionConfigOptionValue{Value: model.id, Label: model.id})
		}
		modelOption := acp.SessionConfigOption{
			ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
			CurrentValueID: logicalModels[0].id, Values: modelValues,
		}
		thoughtLevel := func(current string, efforts []string) acp.SessionConfigOption {
			values := make([]acp.SessionConfigOptionValue, 0, len(efforts))
			for _, effort := range efforts {
				values = append(values, acp.SessionConfigOptionValue{Value: effort, Label: effort})
			}
			return acp.SessionConfigOption{
				ID: "thought_level", Category: "thought_level",
				Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: current, Values: values,
			}
		}
		probe := &recordingAgyACPProbe{
			options: []acp.SessionConfigOption{
				modelOption,
				thoughtLevel(logicalModels[0].current, logicalModels[0].efforts),
			},
			models: make(map[string][]acp.SessionConfigOption, len(logicalModels)),
		}
		for _, model := range logicalModels {
			selectedModel := modelOption
			selectedModel.CurrentValueID = model.id
			probe.models[model.id] = []acp.SessionConfigOption{
				selectedModel,
				thoughtLevel(model.current, model.efforts),
			}
		}
		workingDir := t.TempDir()
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"agy",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{
				HomePaths: homePaths,
				BaseEnv: []string{
					"PATH=/bin",
					"HOME=/tmp/agy-operator",
					"OPENAI_API_KEY=ambient-secret",
				},
				ACPProbe:       probe,
				WorkingDir:     workingDir,
				DefaultTimeout: 5 * time.Second,
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource(agy) error = %v", err)
		}
		if !liveSource.BootstrapOnList() {
			t.Fatal("agy BootstrapOnList() = false, want Hermes-style bootstrap on list")
		}
		configSource := modelcatalog.NewConfigSource(cfg.Providers)
		db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := db.Close(context.Background()); closeErr != nil {
				t.Fatalf("CloseGlobalDB() error = %v", closeErr)
			}
		})
		reasoningApply, err := effectiveCatalogReasoningApply(&cfg)
		if err != nil {
			t.Fatalf("effectiveCatalogReasoningApply() error = %v", err)
		}
		service, err := modelcatalog.NewService(
			db,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{ReasoningApply: reasoningApply},
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		executionContext := modelcatalog.CatalogExecutionContext{
			Scope:     modelcatalog.ExecutionScopeProfile,
			ProfileID: store.DefaultProfileID,
		}
		refresh := modelcatalog.RefreshOptions{
			ProviderID:       "agy",
			SourceID:         modelcatalog.SourceKindProviderLiveID("agy"),
			ExecutionContext: executionContext,
			Force:            true,
		}
		statuses, err := service.Refresh(ctx, refresh)
		if err != nil {
			t.Fatalf("Refresh(agy live) error = %v", err)
		}
		status, ok := findSourceStatus(statuses, modelcatalog.SourceKindProviderLiveID("agy"))
		if !ok || status.RefreshState != modelcatalog.RefreshStateSucceeded || status.RowCount != 7 {
			t.Fatalf("agy live status = %#v, want 7 succeeded logical rows", status)
		}
		// The discovery seam carries only command/cwd/env/timeout: inspection
		// sends no prompt, authenticate, tool, or MCP message through this path.
		req := probe.singleRequest(t)
		if req.ProviderID != "agy" || req.Command != strings.TrimSpace(provider.Command) ||
			req.Cwd != workingDir {
			t.Fatalf("agy discovery invocation = %#v, want final command and working dir", req)
		}
		if envValue(req.Env, "COMPOZY_PROVIDER") != "agy" ||
			envValue(req.Env, "OPENAI_API_KEY") != "" ||
			envValue(req.Env, "HOME") != "/tmp/agy-operator" {
			t.Fatalf("agy discovery env leaks or drops operator home: %#v", req.Env)
		}
		models, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "agy",
			View:               modelcatalog.CatalogViewAll,
			ExecutionContext:   executionContext,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(agy) error = %v", err)
		}
		wantIDs := make([]string, 0, len(logicalModels))
		for _, model := range logicalModels {
			wantIDs = append(wantIDs, model.id)
		}
		slices.Sort(wantIDs)
		if got := catalogModelIDs(models, "agy"); !slices.Equal(got, wantIDs) {
			t.Fatalf("agy models = %#v, want the logical advertised %#v", got, wantIDs)
		}
		wantReasoning := make(map[string]struct {
			efforts []modelcatalog.ReasoningEffort
			def     modelcatalog.ReasoningEffort
		}, len(logicalModels))
		for _, model := range logicalModels {
			efforts := make([]modelcatalog.ReasoningEffort, 0, len(model.efforts))
			for _, effort := range model.efforts {
				efforts = append(efforts, modelcatalog.ReasoningEffort(effort))
			}
			wantReasoning[model.id] = struct {
				efforts []modelcatalog.ReasoningEffort
				def     modelcatalog.ReasoningEffort
			}{efforts: efforts, def: modelcatalog.ReasoningEffort(model.current)}
		}
		for _, model := range models {
			want := wantReasoning[model.ModelID]
			if model.ReasoningApply != "acp_option" || !model.ReasoningKnown ||
				!slices.Equal(model.ReasoningEfforts, want.efforts) ||
				model.DefaultReasoningEffort == nil || *model.DefaultReasoningEffort != want.def {
				t.Fatalf(
					"agy model %q reasoning = %#v, want model-specific live levels %v and %q default",
					model.ModelID,
					model,
					want.efforts,
					want.def,
				)
			}
		}
		hydrogen := models[0]
		for _, model := range models {
			if model.ModelID == "gemini-4-hydrogen" {
				hydrogen = model
			}
		}
		if !slices.Equal(
			hydrogen.ReasoningEfforts,
			[]modelcatalog.ReasoningEffort{"low", "medium", "high", "xhigh"},
		) || slices.Contains(hydrogen.ReasoningEfforts, "max") {
			t.Fatalf("Hydrogen efforts = %#v, want its advertised four levels without max", hydrogen.ReasoningEfforts)
		}

		// Upgrade boundary: the previous standalone invocation keeps its own
		// command/home context. Refreshing it must not republish those three rows
		// as a fresh CLI observation, and the new context must not inherit them.
		oldProvider := provider
		oldProvider.Command = "/opt/legacy/agy_acp_server.par --uid="
		oldProbe := &recordingAgyACPProbe{options: []acp.SessionConfigOption{{
			ID:   "model",
			Kind: acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{
				{Value: "gemini-4-argon-medium"},
				{Value: "gemini-4-argon-high"},
				{Value: "gemini-3.8-flash-medium"},
			},
		}}}
		oldSource, err := modelcatalog.NewLiveProviderSource(
			"agy",
			oldProvider,
			&modelcatalog.LiveProviderSourcesConfig{
				HomePaths: homePaths,
				BaseEnv:   []string{"PATH=/bin", "HOME=/tmp/agy-operator"},
				ACPProbe:  oldProbe, WorkingDir: workingDir, DefaultTimeout: 5 * time.Second,
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource(legacy agy) error = %v", err)
		}
		oldFingerprint, err := oldSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint(legacy agy) error = %v", err)
		}
		newFingerprint, err := liveSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint(native agy) error = %v", err)
		}
		if oldFingerprint == newFingerprint {
			t.Fatal("legacy and native agy commands share an execution fingerprint")
		}
		oldService, err := modelcatalog.NewService(
			db,
			[]modelcatalog.Source{configSource, oldSource},
			modelcatalog.MergeOptions{ReasoningApply: reasoningApply},
		)
		if err != nil {
			t.Fatalf("NewService(legacy agy) error = %v", err)
		}
		oldStatuses, err := oldService.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID:       "agy",
			ExecutionContext: executionContext,
			Force:            true,
		})
		if err != nil {
			t.Fatalf("Refresh(legacy agy) error = %v", err)
		}
		oldStatus, ok := findSourceStatus(oldStatuses, modelcatalog.SourceKindProviderLiveID("agy"))
		if !ok || oldStatus.RefreshState != modelcatalog.RefreshStateSucceeded || oldStatus.RowCount != 3 {
			t.Fatalf("legacy agy status = %#v, want its own 3 succeeded rows", oldStatus)
		}
		isolatedNative, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "agy",
			View:               modelcatalog.CatalogViewAll,
			ExecutionContext:   executionContext,
			IncludeStale:       true,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(native agy) error = %v", err)
		}
		// The provider keeps one live slot, so the legacy refresh owns the stored rows.
		// The native context must not surface them, fresh or stale, after the command
		// identity changed: it lists nothing until its own refresh restores it below.
		if nativeIDs := catalogModelIDs(isolatedNative, "agy"); len(nativeIDs) != 0 {
			t.Fatalf("native agy context after the legacy refresh = %#v, want none of the legacy rows", nativeIDs)
		}
		retainedLegacy, err := oldService.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "agy",
			View:               modelcatalog.CatalogViewAll,
			ExecutionContext:   executionContext,
			IncludeStale:       true,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(legacy agy) error = %v", err)
		}
		if got, want := catalogModelIDs(retainedLegacy, "agy"), []string{
			"gemini-3.8-flash-medium",
			"gemini-4-argon-high",
			"gemini-4-argon-medium",
		}; !slices.Equal(got, want) {
			t.Fatalf("legacy agy models = %#v, want its own %#v", got, want)
		}
		if _, err := service.Refresh(ctx, refresh); err != nil {
			t.Fatalf("Refresh(native agy restore) error = %v", err)
		}
		restoredNative, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "agy",
			View:               modelcatalog.CatalogViewAll,
			ExecutionContext:   executionContext,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(native agy restore) error = %v", err)
		}
		if got := catalogModelIDs(restoredNative, "agy"); !slices.Equal(got, wantIDs) {
			t.Fatalf("native agy models after the restore = %#v, want exactly its own %#v", got, wantIDs)
		}

		cfg.Providers["agy"] = compozyconfig.ProviderConfig{Models: compozyconfig.ProviderModelsConfig{
			Reasoning: compozyconfig.ProviderReasoningConfig{Apply: compozyconfig.ReasoningApplyNone},
		}}
		reasoningApply, err = effectiveCatalogReasoningApply(&cfg)
		if err != nil {
			t.Fatalf("effectiveCatalogReasoningApply(opt-out) error = %v", err)
		}
		service.UpdateMergeOptions(modelcatalog.MergeOptions{ReasoningApply: reasoningApply})
		optOutModels, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID: "agy", View: modelcatalog.CatalogViewAll, ExecutionContext: executionContext,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(agy opt-out) error = %v", err)
		}
		if len(optOutModels) != len(models) {
			t.Fatalf("agy opt-out model count = %d, want %d", len(optOutModels), len(models))
		}
		for _, model := range optOutModels {
			if model.ReasoningApply != "none" || len(model.ReasoningEfforts) != 0 ||
				model.DefaultReasoningEffort != nil {
				t.Fatalf("agy model %q reasoning = %#v, want explicit opt-out", model.ModelID, model)
			}
		}

		probe.setErr(errors.New(
			"model catalog: inspect agy ACP model options: authentication required, run compozy provider auth login agy",
		))
		failedStatuses, refreshErr := service.Refresh(ctx, refresh)
		if refreshErr == nil {
			t.Fatal("Refresh(agy logged out) error = nil, want stale fallback failure")
		}
		failedStatus, ok := findSourceStatus(failedStatuses, modelcatalog.SourceKindProviderLiveID("agy"))
		if !ok || failedStatus.RefreshState != modelcatalog.RefreshStateFailed ||
			failedStatus.FailureReason() != "auth_required" {
			t.Fatalf("logged-out agy status = %#v, want failed auth_required", failedStatus)
		}
		staleModels, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "agy",
			View:               modelcatalog.CatalogViewAll,
			ExecutionContext:   executionContext,
			IncludeStale:       true,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(agy stale) error = %v", err)
		}
		if got := catalogModelIDs(staleModels, "agy"); !slices.Equal(got, wantIDs) {
			t.Fatalf("stale agy models = %#v, want the same-context prior %#v", got, wantIDs)
		}
		for _, model := range staleModels {
			if model.ProviderID != "agy" || !model.Stale {
				t.Fatalf("stale agy model = %#v, want same-context stale row", model)
			}
		}
		otherContext := modelcatalog.CatalogExecutionContext{
			Scope:       modelcatalog.ExecutionScopeWorkspace,
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: "unrelated-workspace",
		}
		isolated, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:         "agy",
			View:               modelcatalog.CatalogViewAll,
			ExecutionContext:   otherContext,
			SkipRefreshIfEmpty: true,
		})
		if err != nil {
			t.Fatalf("ListModels(agy isolated) error = %v", err)
		}
		if got := catalogModelIDs(isolated, "agy"); len(got) != 0 {
			t.Fatalf("isolated agy models = %#v, want no cross-context rows", got)
		}

		callsBeforeDisable := probe.callCount()
		disabledHome := testHomePaths(t)
		disabledProvider := provider
		disabledProvider.Models.Discovery.Enabled = new(false)
		disabledSource, err := modelcatalog.NewLiveProviderSource(
			"agy",
			disabledProvider,
			&modelcatalog.LiveProviderSourcesConfig{HomePaths: disabledHome, ACPProbe: probe},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource(disabled agy) error = %v", err)
		}
		disabledDB, err := openDaemonTestGlobalDBAtPath(ctx, disabledHome.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB(disabled) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := disabledDB.Close(context.Background()); closeErr != nil {
				t.Fatalf("CloseGlobalDB(disabled) error = %v", closeErr)
			}
		})
		disabledService, err := modelcatalog.NewService(
			disabledDB,
			[]modelcatalog.Source{disabledSource},
			modelcatalog.MergeOptions{},
		)
		if err != nil {
			t.Fatalf("NewService(disabled) error = %v", err)
		}
		disabledStatuses, err := disabledService.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID:       "agy",
			ExecutionContext: executionContext,
			Force:            true,
		})
		if err != nil {
			t.Fatalf("Refresh(disabled agy) error = %v", err)
		}
		disabledStatus, ok := findSourceStatus(
			disabledStatuses,
			modelcatalog.SourceKindProviderLiveID("agy"),
		)
		if !ok || disabledStatus.RefreshState != modelcatalog.RefreshStateDisabled {
			t.Fatalf("disabled agy status = %#v, want disabled", disabledStatus)
		}
		if got := probe.callCount(); got != callsBeforeDisable {
			t.Fatalf("agy probe calls = %d, want %d with no peer call while disabled", got, callsBeforeDisable)
		}
		// Native launch contract: discovery runs the installed CLI with its sole
		// `acp` argument and no standalone server fallback.
		if got := strings.TrimSpace(provider.Command); got != "agy acp" {
			t.Fatalf("agy discovery command = %q, want the native CLI ACP entry", got)
		}
	})

	t.Run("Should cancel and join refresh work on shutdown", func(t *testing.T) {
		t.Parallel()

		service := newBlockingModelCatalogService()
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			func() time.Time {
				return time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
			},
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}

		requestCtx, cancelRequest := context.WithCancel(testutil.Context(t))
		resultCh := make(chan error, 1)
		go func() {
			_, refreshErr := runtime.Refresh(requestCtx, modelcatalog.RefreshOptions{
				ProviderID: "codex",
				SourceID:   modelcatalog.SourceIDBuiltin,
				Force:      true,
			})
			resultCh <- refreshErr
		}()

		waitForCatalogTestSignal(t, service.started, "refresh start")
		cancelRequest()
		refreshErr := waitForCatalogTestError(t, resultCh, "refresh request cancellation")
		if !errors.Is(refreshErr, context.Canceled) {
			t.Fatalf("Refresh() error = %v, want context.Canceled", refreshErr)
		}
		select {
		case <-service.released:
			t.Fatal("refresh worker stopped on request cancellation; want daemon shutdown to own worker cancellation")
		default:
		}

		shutdownCtx, cancelShutdown := context.WithTimeout(testutil.Context(t), time.Second)
		defer cancelShutdown()
		if err := runtime.Shutdown(shutdownCtx); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		waitForCatalogTestSignal(t, service.released, "refresh release")
	})

	t.Run("Should return persisted models while live warmup is still running", func(t *testing.T) {
		t.Parallel()

		service := newBlockingModelCatalogListService()
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			time.Now,
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		provider, err := cfg.ResolveProvider("cursor")
		if err != nil {
			t.Fatalf("ResolveProvider(cursor) error = %v", err)
		}
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"cursor",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{
				HomePaths:       homePaths,
				CommandExecutor: &configReloadACPProbe{},
				DefaultTimeout:  5 * time.Second,
			},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}

		models, err := runtime.ListModels(testutil.Context(t), modelcatalog.ListOptions{})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if !containsCatalogModel(models, "codex", "persisted-model") {
			t.Fatalf("ListModels() = %#v, want persisted model before warmup completes", models)
		}
		waitForCatalogTestSignal(t, service.started, "live warmup start")

		if err := runtime.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		waitForCatalogTestSignal(t, service.released, "live warmup release")
		if _, err := runtime.ListModels(testutil.Context(t), modelcatalog.ListOptions{}); err == nil {
			t.Fatal("ListModels(after shutdown) error = nil, want admission failure")
		}
	})

	t.Run("Should revalidate live sources after every catalog read", func(t *testing.T) {
		t.Parallel()

		service := newCatalogReadRefreshService()
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			time.Now,
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		provider := compozyconfig.BuiltinProviders()["cursor"]
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"cursor",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}
		t.Cleanup(func() {
			if shutdownErr := runtime.Shutdown(testutil.Context(t)); shutdownErr != nil {
				t.Fatalf("Shutdown() error = %v", shutdownErr)
			}
		})

		for call := range 2 {
			models, listErr := runtime.ListModels(testutil.Context(t), modelcatalog.ListOptions{})
			if listErr != nil {
				t.Fatalf("ListModels(call %d) error = %v", call+1, listErr)
			}
			if !containsCatalogModel(models, "codex", "persisted-model") {
				t.Fatalf("ListModels(call %d) = %#v, want persisted model", call+1, models)
			}
			refresh := service.waitForRefresh(t)
			if refresh.ProviderID != "cursor" ||
				refresh.SourceID != modelcatalog.SourceKindProviderLiveID("cursor") ||
				refresh.Force {
				t.Fatalf("background refresh = %#v, want non-forced Cursor live refresh", refresh)
			}
			waitForCondition(t, "catalog background refresh completion", func() bool {
				runtime.backgroundRefreshMu.Lock()
				defer runtime.backgroundRefreshMu.Unlock()
				return !runtime.backgroundRefreshRunning
			})
		}
	})

	t.Run(
		"Should serve fixture reads without automatic provider discovery and allow explicit refresh",
		func(t *testing.T) {
			t.Parallel()
			service := newCatalogReadRefreshService()
			ctx := testutil.Context(t)
			runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), time.Now, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			source := catalogDynamicSource{id: "extension/acme"}
			runtime.dynamicSources = map[string]modelcatalog.Source{source.ID(): source}
			runtime.disableBackgroundRefresh = true
			for _, force := range []bool{false, true} {
				models, err := runtime.ListModels(ctx, modelcatalog.ListOptions{Refresh: force})
				if err != nil || !containsCatalogModel(models, "codex", "persisted-model") {
					t.Fatalf("list with refresh=%t: models=%v err=%v", force, models, err)
				}
				testutil.Eventually(t, "catalog sweep ends", time.Second, func() bool {
					runtime.backgroundRefreshMu.Lock()
					defer runtime.backgroundRefreshMu.Unlock()
					return !runtime.backgroundRefreshRunning
				})
			}
			if err := runtime.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			if count := len(service.refreshes); count != 1 {
				t.Fatalf("got %d refreshes, want only the explicit refresh", count)
			}
			if refresh := <-service.refreshes; !refresh.Force {
				t.Fatal("expected a forced refresh")
			}
		},
	)

	t.Run("Should coalesce catalog reads while a background refresh is active", func(t *testing.T) {
		t.Parallel()

		service := newBlockingCatalogReadRefreshService()
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			time.Now,
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		provider := compozyconfig.BuiltinProviders()["cursor"]
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"cursor",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{},
		)
		if err != nil {
			t.Fatalf("NewLiveProviderSource() error = %v", err)
		}
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}

		for call := range 2 {
			models, listErr := runtime.ListModels(testutil.Context(t), modelcatalog.ListOptions{})
			if listErr != nil {
				t.Fatalf("ListModels(call %d) error = %v", call+1, listErr)
			}
			if !containsCatalogModel(models, "codex", "persisted-model") {
				t.Fatalf("ListModels(call %d) = %#v, want persisted model", call+1, models)
			}
			if call == 0 {
				waitForCatalogTestSignal(t, service.started, "background refresh start")
			}
		}

		select {
		case <-service.secondStarted:
			t.Fatal("second background refresh started while the first was active")
		case <-time.After(50 * time.Millisecond):
		}
		close(service.release)
		waitForCatalogTestSignal(t, service.released, "background refresh release")
		if err := runtime.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
	})

	t.Run(
		"Should refresh provider and extension sources periodically and stop the ticker on shutdown",
		func(t *testing.T) {
			t.Parallel()

			service := newCatalogReadRefreshService()
			runtime, err := newModelCatalogRuntime(
				testutil.Context(t),
				service,
				discardLogger(),
				time.Now,
				5*time.Second,
			)
			if err != nil {
				t.Fatalf("newModelCatalogRuntime() error = %v", err)
			}
			provider := compozyconfig.BuiltinProviders()["cursor"]
			liveSource, err := modelcatalog.NewLiveProviderSource(
				"cursor",
				provider,
				&modelcatalog.LiveProviderSourcesConfig{},
			)
			if err != nil {
				t.Fatalf("NewLiveProviderSource() error = %v", err)
			}
			runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"cursor": liveSource}
			extensionSource := catalogDynamicSource{id: "extension/acme"}
			runtime.dynamicSources = map[string]modelcatalog.Source{
				liveSource.ID():      liveSource,
				extensionSource.ID(): extensionSource,
			}
			ticker := newManualModelCatalogRefreshTicker()
			runtime.newRefreshTicker = func(interval time.Duration) modelCatalogRefreshTicker {
				if interval != modelCatalogDynamicRefreshSweepInterval {
					t.Fatalf("refresh ticker interval = %s, want %s", interval, modelCatalogDynamicRefreshSweepInterval)
				}
				return ticker
			}
			runtime.startDynamicRefreshLoop()

			ticker.tick <- time.Now()
			refreshes := map[string]modelcatalog.RefreshOptions{}
			for range 2 {
				refresh := service.waitForRefresh(t)
				refreshes[refresh.SourceID] = refresh
			}
			cursorRefresh := refreshes[liveSource.ID()]
			if cursorRefresh.ProviderID != "cursor" || cursorRefresh.Force {
				t.Fatalf("periodic Cursor refresh = %#v, want non-forced provider refresh", cursorRefresh)
			}
			extensionRefresh := refreshes[extensionSource.ID()]
			if extensionRefresh.ProviderID != "" || extensionRefresh.Force {
				t.Fatalf("periodic extension refresh = %#v, want non-forced source refresh", extensionRefresh)
			}
			if err := runtime.Shutdown(testutil.Context(t)); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}
			waitForCatalogTestSignal(t, ticker.stopped, "model catalog refresh ticker stop")
		},
	)

	t.Run("Should skip sweep targets whose stored statuses are still fresh", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		service := newCatalogReadRefreshService()
		service.statuses = []modelcatalog.SourceStatus{
			{
				SourceID: "extension/acme", ProviderID: "acme",
				RefreshState: modelcatalog.RefreshStateSucceeded, NextRefresh: now.Add(time.Minute),
			},
			{
				SourceID: "extension/beta", ProviderID: "beta",
				RefreshState: modelcatalog.RefreshStateFailed, NextRefresh: now.Add(-time.Minute),
			},
		}
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			func() time.Time { return now },
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		runtime.dynamicSources = map[string]modelcatalog.Source{}
		for _, id := range []string{"extension/acme", "extension/beta", "extension/gamma"} {
			runtime.dynamicSources[id] = catalogDynamicSource{id: id}
		}

		runtime.refreshDynamicSourcesInBackground()
		refreshed := []string{service.waitForRefresh(t).SourceID, service.waitForRefresh(t).SourceID}
		if err := runtime.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		slices.Sort(refreshed)
		if want := []string{"extension/beta", "extension/gamma"}; !slices.Equal(refreshed, want) {
			t.Fatalf("refreshed targets = %#v, want %#v", refreshed, want)
		}
		if extra := len(service.refreshes); extra != 0 {
			t.Fatalf("extra refreshes = %d, want fresh target skipped", extra)
		}
	})

	t.Run("Should park permanently failed targets until their preflight cause changes", func(t *testing.T) {
		t.Parallel()

		start := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		var nowMu sync.Mutex
		now := start
		service := newCatalogReadRefreshService()
		// Parked statuses persisted by an earlier daemon process: the runtime below
		// starts with no in-memory state, as after a cold restart.
		parked := func(sourceID string, lastError string) modelcatalog.SourceStatus {
			return modelcatalog.SourceStatus{
				SourceID: sourceID, ProviderID: strings.TrimPrefix(sourceID, "extension/"),
				RefreshState: modelcatalog.RefreshStateFailed,
				LastRefresh:  start.Add(-time.Hour),
				LastError:    lastError,
			}
		}
		service.statuses = []modelcatalog.SourceStatus{
			parked("extension/held", "resolve provider credential: vault: secret value missing"),
			parked("extension/login", "exit status 1: Error: Authentication required. Run 'agent login' first."),
			parked("extension/fixed", "resolve provider credential: vault: secret value missing"),
			{
				SourceID: "extension/transient", ProviderID: "transient",
				RefreshState: modelcatalog.RefreshStateFailed,
				LastRefresh:  start.Add(-10 * time.Minute),
				NextRefresh:  start.Add(30 * time.Minute),
				LastError:    "HTTP 503",
			},
		}
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			func() time.Time {
				nowMu.Lock()
				defer nowMu.Unlock()
				return now
			},
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}
		held := &catalogPreflightSource{
			id:      "extension/held",
			outcome: errors.New("vault: secret value missing"),
		}
		login := &catalogPreflightSource{id: "extension/login"}
		// The secret was bound while the daemon was down: preflight now passes.
		fixed := &catalogPreflightSource{id: "extension/fixed"}
		transient := &catalogPreflightSource{
			id:      "extension/transient",
			outcome: errors.New("upstream unavailable"),
		}
		runtime.dynamicSources = map[string]modelcatalog.Source{
			held.ID(): held, login.ID(): login, fixed.ID(): fixed, transient.ID(): transient,
		}
		targets := runtime.dynamicRefreshTargets()
		if _, err := runtime.resolveCatalogExecutionContext(
			modelcatalog.CatalogExecutionContext{ProfileID: "other-profile"},
		); err != nil {
			t.Fatal(err)
		}
		executionContexts := runtime.catalogExecutionContexts()
		if len(executionContexts) == 0 {
			t.Fatal("catalogExecutionContexts() is empty, want the default context")
		}
		// Preflight is shared, but persisted causes remain local to each context.
		sweep := func() []string {
			holds := runtime.newHoldSweep()
			var due []string
			for _, executionContext := range executionContexts {
				for _, target := range runtime.dueRefreshTargets(executionContext, targets, holds) {
					due = append(due, target.sourceID)
				}
			}
			return due
		}
		// persistSuccess records the refresh outcome the service stores once discovery recovers.
		persistSuccess := func(sourceID string) {
			service.updateStatus(sourceID, func(status *modelcatalog.SourceStatus) {
				status.RefreshState = modelcatalog.RefreshStateSucceeded
				status.LastError = ""
				status.LastSuccess = start
				status.LastRefresh = start
				// A healthy TTL far past the simulated weeks keeps the recovered target out of the sweep.
				status.NextRefresh = start.Add(365 * 24 * time.Hour)
			})
		}
		if due := sweep(); !slices.Equal(due, []string{fixed.ID(), fixed.ID()}) {
			t.Fatalf("first sweep due = %#v, want only the target fixed since its persisted failure", due)
		}
		persistSuccess(fixed.ID())
		// Weeks pass: a parked target never comes due by time, and the recovered target
		// follows its persisted TTL. Only the transient target returns, once its backoff elapses.
		for index, elapsed := range []time.Duration{time.Minute, 48 * time.Hour, 21 * 24 * time.Hour} {
			nowMu.Lock()
			now = start.Add(elapsed)
			nowMu.Unlock()
			want := []string(nil)
			if elapsed > 30*time.Minute {
				want = []string{transient.ID(), transient.ID()}
			}
			if due := sweep(); !slices.Equal(due, want) {
				t.Fatalf("sweep %d due = %#v, want %#v with parked targets skipped", index, due, want)
			}
		}
		if got := held.preflightCalls(); got != 4 {
			t.Fatalf("held preflight calls = %d, want one per sweep", got)
		}
		if got := transient.preflightCalls(); got != 0 {
			t.Fatalf("transient preflight calls = %d, want backoff targets never preflighted", got)
		}

		held.setOutcome(nil)
		wantChanged := []string{held.ID(), transient.ID(), held.ID(), transient.ID()}
		if due := sweep(); !slices.Equal(due, wantChanged) {
			t.Fatalf("sweep after cause change due = %#v, want %#v", due, wantChanged)
		}
		persistSuccess(held.ID())
		wantSettled := []string{transient.ID(), transient.ID()}
		if due := sweep(); !slices.Equal(due, wantSettled) {
			t.Fatalf("sweep after acting on the change due = %#v, want %#v", due, wantSettled)
		}

		runtime.refreshDynamicSourcesInBackground()
		refreshedContexts := make(map[modelcatalog.CatalogExecutionContext]bool)
		for range executionContexts {
			refresh := service.waitForRefresh(t)
			if refresh.SourceID != transient.ID() || refresh.Force {
				t.Fatalf("background refresh = %#v, want only the transient target once its backoff elapsed", refresh)
			}
			refreshedContexts[refresh.ExecutionContext] = true
		}
		if err := runtime.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
		for _, executionContext := range executionContexts {
			if !refreshedContexts[executionContext] {
				t.Fatalf("missing refresh for execution context %#v", executionContext)
			}
		}
		if got := len(service.refreshes); got != 0 {
			t.Fatalf("extra refreshes = %d, want parked targets left alone", got)
		}
	})

	t.Run("Should keep a real missing command parked across sweeps and restart", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		provider := compozyconfig.ProviderConfig{}
		provider.Models.Discovery.Command = filepath.Join(t.TempDir(), "missing-discovery") + " --json"
		source, err := modelcatalog.NewLiveProviderSource("ollama", provider, &modelcatalog.LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, discoveryErr := source.ListModels(
			testutil.Context(t),
			modelcatalog.ListOptions{ProviderID: "ollama", Now: now},
		)
		if discoveryErr == nil || !modelcatalog.IsPermanentSourceFailure(discoveryErr) {
			t.Fatalf("ListModels() error = %v, want missing executable", discoveryErr)
		}
		service := newCatalogReadRefreshService()
		service.statuses = []modelcatalog.SourceStatus{{
			SourceID: source.ID(), ProviderID: "ollama", RefreshState: modelcatalog.RefreshStateFailed,
			LastRefresh: now, LastError: modelcatalog.RedactString(discoveryErr.Error()),
		}}
		for restart := range 2 {
			runtime, err := newModelCatalogRuntime(testutil.Context(t), service, discardLogger(), func() time.Time {
				return now.Add(24 * time.Hour)
			}, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			runtime.dynamicSources = map[string]modelcatalog.Source{source.ID(): source}
			for sweep := range 2 {
				due := runtime.dueRefreshTargets(
					runtime.catalogExecutionContexts()[0],
					runtime.dynamicRefreshTargets(),
					runtime.newHoldSweep(),
				)
				if len(due) != 0 {
					t.Fatalf(
						"restart %d sweep %d due = %#v, want the unchanged real launch failure held",
						restart,
						sweep,
						due,
					)
				}
			}
			if err := runtime.Shutdown(testutil.Context(t)); err != nil {
				t.Fatal(err)
			}
		}
		if got := len(service.refreshes); got != 0 {
			t.Fatalf("refresh attempts = %d, want none for an unchanged missing executable", got)
		}
	})

	t.Run("Should retry live discovery only for the profile verified through ACP", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			now := time.Now().UTC()
			home := testHomePaths(t)
			cfg := testConfig(t, home)
			provider, err := cfg.ResolveProvider("agy")
			if err != nil {
				t.Fatal(err)
			}
			source, err := modelcatalog.NewLiveProviderSource("agy", provider, &modelcatalog.LiveProviderSourcesConfig{
				WorkingDir: t.TempDir(),
			})
			if err != nil {
				t.Fatal(err)
			}
			service := newCatalogReadRefreshService()
			runtime, err := newModelCatalogRuntime(t.Context(), service, discardLogger(), func() time.Time {
				return now
			}, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"agy": source}
			profileContext := runtime.catalogExecutionContexts()[0]
			workspace, err := runtime.resolveCatalogExecutionContext(modelcatalog.CatalogExecutionContext{
				ProfileID: store.DefaultProfileID, WorkspaceID: "current-workspace",
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := runtime.resolveCatalogExecutionContext(modelcatalog.CatalogExecutionContext{
				ProfileID: "other-profile", WorkspaceID: "other-workspace",
			}); err != nil {
				t.Fatal(err)
			}
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
				Config:       cfg,
				HomePaths:    home,
				ModelCatalog: runtime,
				Now:          func() time.Time { return now },
				ProviderAuthCommandResolver: func(_ context.Context, command string, _ []string, _ string) (string, error) {
					return filepath.Join("bin", command), nil
				},
				ProviderACPProbe: func(context.Context, acp.SessionInspectionRequest) error { return nil },
			})
			router := gin.New()
			router.POST("/providers/:provider_id/auth/probe", handlers.ProbeProviderAuth)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(
				t.Context(), http.MethodPost, "/providers/agy/auth/probe", http.NoBody,
			))
			var probe contract.ProviderAuthProbeResponse
			if err := json.Unmarshal(response.Body.Bytes(), &probe); err != nil ||
				response.Code != http.StatusOK || probe.AuthStatus.State != contract.ProviderAuthStateAuthenticated {
				t.Fatalf("probe = %d %s, error = %v, want authenticated", response.Code, response.Body.String(), err)
			}

			synctest.Wait()
			got := make(map[modelcatalog.CatalogExecutionContext]bool)
			for range len(service.refreshes) {
				opts := <-service.refreshes
				if opts.ProviderID != "agy" || opts.SourceID != source.ID() || !opts.RetryFailedBefore.Equal(now) {
					t.Errorf("refresh = %#v, want only the agy live source and probe cutoff", opts)
				}
				got[opts.ExecutionContext] = true
			}
			if len(got) != 2 || !got[profileContext] || !got[workspace] {
				t.Fatalf("retried scopes = %v, want only the verified profile and its workspace", got)
			}
		})
	})

	t.Run("Should serve the execution contexts of one profile from one live discovery", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db, source, probe := newAgyDiscoveryFixture(t)
		service, err := modelcatalog.NewService(db, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		scopes := []modelcatalog.CatalogExecutionContext{
			{Scope: modelcatalog.ExecutionScopeProfile, ProfileID: store.DefaultProfileID},
		}
		for _, workspaceID := range []string{"workspace-a", "workspace-b", "workspace-c"} {
			scopes = append(scopes, modelcatalog.CatalogExecutionContext{
				Scope:       modelcatalog.ExecutionScopeWorkspace,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspaceID,
			})
		}
		start := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		refresh := func(
			scope modelcatalog.CatalogExecutionContext, now time.Time, opts modelcatalog.RefreshOptions,
		) (modelcatalog.SourceStatus, error) {
			t.Helper()
			opts.ProviderID, opts.SourceID, opts.ExecutionContext, opts.Now = "agy", source.ID(), scope, now
			statuses, err := service.Refresh(ctx, opts)
			status, _ := findSourceStatus(statuses, source.ID())
			return status, err
		}

		// Contexts come due at different times inside one freshness window.
		for index, scope := range scopes {
			now := start.Add(time.Duration(index) * time.Minute)
			status, err := refresh(scope, now, modelcatalog.RefreshOptions{})
			if err != nil {
				t.Fatalf("Refresh(%v) error = %v", scope, err)
			}
			if status.RefreshState != modelcatalog.RefreshStateSucceeded || status.RowCount != 1 ||
				!status.LastRefresh.Equal(start) || !status.NextRefresh.Equal(start.Add(source.TTL())) {
				t.Fatalf("status(%v) = %#v, want the first discovery and its expiry", scope, status)
			}
			models, err := service.ListModels(ctx, modelcatalog.ListOptions{
				ProviderID: "agy", View: modelcatalog.CatalogViewAll, ExecutionContext: scope,
				SkipRefreshIfEmpty: true, Now: now,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := catalogModelIDs(models, "agy"); !slices.Equal(got, []string{"gemini-4-argon"}) {
				t.Fatalf("models(%v) = %#v, want the discovered model", scope, got)
			}
		}
		if got := probe.callCount(); got != 1 {
			t.Fatalf("discoveries for %d contexts = %d, want 1", len(scopes), got)
		}

		// Another profile can use another account, so it never reuses this discovery.
		otherProfile := modelcatalog.CatalogExecutionContext{
			Scope: modelcatalog.ExecutionScopeWorkspace, ProfileID: "other-profile", WorkspaceID: "workspace-a",
		}
		otherStart := start.Add(time.Minute)
		status, err := refresh(otherProfile, otherStart, modelcatalog.RefreshOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := probe.callCount(); got != 2 || !status.LastRefresh.Equal(otherStart) {
			t.Fatalf("other profile discoveries = %d, status = %#v, want its own discovery", got, status)
		}

		// The window ends one TTL after the discovery, also for the context that reused it last.
		expired := start.Add(source.TTL())
		if _, err := refresh(scopes[3], expired, modelcatalog.RefreshOptions{}); err != nil {
			t.Fatal(err)
		}
		if got := probe.callCount(); got != 3 {
			t.Fatalf("discoveries after the TTL = %d, want 3", got)
		}
		if _, err := refresh(scopes[3], expired, modelcatalog.RefreshOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
		if got := probe.callCount(); got != 4 {
			t.Fatalf("discoveries after a forced refresh = %d, want 4", got)
		}

		// A failure withdraws the earlier success, so no context reports it afterwards.
		probe.setErr(errors.New("discovery offline"))
		if _, err := refresh(scopes[3], expired, modelcatalog.RefreshOptions{Force: true}); err == nil {
			t.Fatal("forced Refresh() error = nil, want the discovery failure")
		}
		status, err = refresh(scopes[0], expired, modelcatalog.RefreshOptions{})
		if err == nil || status.RefreshState != modelcatalog.RefreshStateFailed {
			t.Fatalf("Refresh() after failure = %#v, error = %v, want its own failed discovery", status, err)
		}
		if got := probe.callCount(); got != 6 {
			t.Fatalf("discoveries after a failure = %d, want 6", got)
		}
	})

	t.Run("Should share one live discovery when a refresh names no provider", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db, source, probe := newAgyDiscoveryFixture(t)
		service, err := modelcatalog.NewService(db, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		fingerprint, err := source.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatal(err)
		}
		start := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		for index, workspaceID := range []string{"workspace-a", "workspace-b"} {
			scope := modelcatalog.CatalogExecutionContext{
				Scope:       modelcatalog.ExecutionScopeWorkspace,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: workspaceID,
			}
			persisted, err := scope.WithCommandFingerprint(fingerprint)
			if err != nil {
				t.Fatal(err)
			}
			// An expired status of another provider makes the refresh visit that provider too.
			expired := start.Add(-2 * source.TTL())
			if err := db.ReplaceSourceRows(ctx, persisted, source.ID(), "codex", nil, modelcatalog.SourceStatus{
				SourceID: source.ID(), SourceKind: source.Kind(), ProviderID: "codex", Priority: source.Priority(),
				LastRefresh: expired, LastSuccess: expired, NextRefresh: expired.Add(source.TTL()),
				RefreshState: modelcatalog.RefreshStateSucceeded,
			}); err != nil {
				t.Fatal(err)
			}
			statuses, err := service.Refresh(ctx, modelcatalog.RefreshOptions{
				SourceID: source.ID(), ExecutionContext: scope, Now: start.Add(time.Duration(index) * time.Minute),
			})
			if err != nil {
				t.Fatalf("Refresh(%s) error = %v", workspaceID, err)
			}
			rowCounts := make(map[string]int, len(statuses))
			for _, status := range statuses {
				rowCounts[status.ProviderID] = status.RowCount
				if !status.LastRefresh.Equal(start) {
					t.Fatalf("status(%s) = %#v, want the time of the first discovery", workspaceID, status)
				}
			}
			if want := map[string]int{"agy": 1, "codex": 0}; len(statuses) != 2 || !maps.Equal(rowCounts, want) {
				t.Fatalf("rows by provider(%s) = %v, want %v", workspaceID, rowCounts, want)
			}
		}
		if got := probe.callCount(); got != 1 {
			t.Fatalf("discoveries for two contexts = %d, want 1", got)
		}
	})

	t.Run("Should discover with the key of each profile and again after a profile changes its key", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		home := testHomePaths(t)
		database := openDaemonTestGlobalDB(t)
		profiles, err := profilepkg.NewManager(profilepkg.WithStore(database), profilepkg.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		marketing, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "marketing"})
		if err != nil {
			t.Fatal(err)
		}
		sales, err := profiles.Create(ctx, profilepkg.CreateInput{Name: "sales"})
		if err != nil {
			t.Fatal(err)
		}
		secrets, err := vault.NewService(database.VaultRepo, vault.NewFileKeyProvider(t.TempDir(), nil))
		if err != nil {
			t.Fatal(err)
		}
		const (
			userRef    = "vault:providers/openrouter/api_key"
			profileRef = "vault:profiles/marketing/providers/openrouter/api_key"
		)
		for ref, value := range map[string]string{userRef: "user-key", profileRef: "profile-key"} {
			if _, err := secrets.PutSecret(ctx, ref, "api_key", value); err != nil {
				t.Fatalf("PutSecret(%s) error = %v", ref, err)
			}
		}

		modelByKey := map[string]string{
			"user-key": "user-model", "profile-key": "profile-model", "rotated-key": "rotated-model",
		}
		var requestsMu sync.Mutex
		requests := make(map[string]int)
		requestCount := func(key string) int {
			requestsMu.Lock()
			defer requestsMu.Unlock()
			return requests[key]
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			requestsMu.Lock()
			requests[key]++
			requestsMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if _, err := fmt.Fprintf(w, `{"data":[{"id":%q}]}`, modelByKey[key]); err != nil {
				t.Errorf("Fprintf(response) error = %v", err)
			}
		}))
		t.Cleanup(server.Close)

		cfg := testConfig(t, home)
		provider := compozyconfig.BuiltinProviders()["openrouter"]
		provider.CredentialSlots[0].SecretRef = userRef
		provider.CredentialSlots[0].Name = "api_key"
		provider.Models.Discovery.Endpoint = server.URL
		cfg.Providers["openrouter"] = provider
		daemonInstance := newTestDaemon(t, home, &cfg)
		sources, err := daemonInstance.modelCatalogLiveSources(
			&bootState{cfg: cfg, profiles: profiles, providerVault: secrets}, cfg.Providers, time.Minute,
		)
		if err != nil {
			t.Fatal(err)
		}
		var source *modelcatalog.LiveProviderSource
		for _, candidate := range sources {
			if live, ok := candidate.(*modelcatalog.LiveProviderSource); ok &&
				live.ID() == modelcatalog.SourceKindProviderLiveID("openrouter") {
				source = live
			}
		}
		if source == nil {
			t.Fatal("modelCatalogLiveSources() has no openrouter source")
		}
		service, err := modelcatalog.NewService(database, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		var elapsed atomic.Int64
		start := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		clock := func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
		runtime, err := newModelCatalogRuntime(ctx, service, discardLogger(), clock, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := runtime.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		runtime.disableBackgroundRefresh = true
		runtime.liveSources = map[string]*modelcatalog.LiveProviderSource{"openrouter": source}
		refreshed := make(chan modelcatalog.CatalogExecutionContext, 4)
		runtime.afterRefresh = func(_ context.Context, opts modelcatalog.RefreshOptions) {
			if !opts.DiscardBefore.IsZero() {
				refreshed <- opts.ExecutionContext
			}
		}
		list := func(profileID, workspaceID string, refresh bool) ([]string, error) {
			models, err := runtime.ListModels(ctx, modelcatalog.ListOptions{
				ProviderID: "openrouter", View: modelcatalog.CatalogViewAll, Refresh: refresh,
				ExecutionContext: modelcatalog.CatalogExecutionContext{ProfileID: profileID, WorkspaceID: workspaceID},
			})
			return catalogModelIDs(models, "openrouter"), err
		}

		for _, scope := range []struct{ profileID, workspaceID, want string }{
			{store.DefaultProfileID, "", "user-model"},
			{sales.ID, "", "user-model"},
			{marketing.ID, "", "profile-model"},
			{marketing.ID, "workspace-a", "profile-model"},
		} {
			got, err := list(scope.profileID, scope.workspaceID, true)
			if err != nil || !slices.Equal(got, []string{scope.want}) {
				t.Fatalf("models(%s, %q) = %v, %v; want %s", scope.profileID, scope.workspaceID, got, err, scope.want)
			}
		}
		userRequests := requestCount("user-key")
		if got, err := list("01ARZ3NDEKTSV4RRFFQ69G5FAV", "", true); err == nil || len(got) != 0 {
			t.Fatalf("models(missing profile) = %v, %v; want an error", got, err)
		}
		if got := requestCount("user-key"); got != userRequests {
			t.Fatalf("user key requests = %d, want %d: a missing profile used the key of the user", got, userRequests)
		}

		router := gin.New()
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			Config: cfg, HomePaths: home, ModelCatalog: runtime, Profiles: profiles, Vault: secrets,
			Logger: discardLogger(), Now: clock,
		})
		router.PUT("/vault/secrets", handlers.PutVaultSecret)
		router.DELETE("/vault/secrets", handlers.DeleteVaultSecret)
		for _, change := range []struct{ method, path, body, key, want string }{
			{
				method: http.MethodPut, path: "/vault/secrets",
				body: `{"ref":"` + profileRef + `","kind":"api_key","secret_value":"rotated-key"}`,
				key:  "rotated-key", want: "rotated-model",
			},
			{
				method: http.MethodDelete, path: "/vault/secrets?ref=" + profileRef,
				key: "user-key", want: "user-model",
			},
		} {
			// The stored and the shared results stay inside their freshness window.
			elapsed.Add(int64(time.Second))
			before := requestCount(change.key)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(
				ctx, change.method, change.path, strings.NewReader(change.body),
			))
			if response.Code >= http.StatusBadRequest {
				t.Fatalf("%s %s = %d %s", change.method, change.path, response.Code, response.Body.String())
			}
			for range 2 {
				if scope := testutil.Receive(
					t,
					"profile model refresh",
					10*time.Second,
					refreshed,
				); scope.ProfileID != marketing.ID {
					t.Fatalf("%s refreshed %#v, want only the changed profile", change.method, scope)
				}
			}
			if got := requestCount(change.key) - before; got != 1 {
				t.Fatalf("%s discoveries = %d, want one for the profile and its workspace", change.method, got)
			}
			for _, workspaceID := range []string{"", "workspace-a"} {
				got, err := list(marketing.ID, workspaceID, false)
				if err != nil || !slices.Equal(got, []string{change.want}) {
					t.Fatalf("%s models(%q) = %v, %v; want %s", change.method, workspaceID, got, err, change.want)
				}
			}
		}

		// A parked source is due again only for the profile that got a key.
		if err := secrets.DeleteSecret(ctx, userRef); err != nil {
			t.Fatal(err)
		}
		profileScope := func(profileID string) modelcatalog.CatalogExecutionContext {
			return modelcatalog.CatalogExecutionContext{Scope: modelcatalog.ExecutionScopeProfile, ProfileID: profileID}
		}
		for _, profileID := range []string{sales.ID, marketing.ID} {
			if _, err := runtime.Refresh(ctx, modelcatalog.RefreshOptions{
				ProviderID: "openrouter", SourceID: source.ID(), ExecutionContext: profileScope(profileID), Force: true,
			}); err == nil {
				t.Fatalf("Refresh(%s) error = nil, want a missing credential", profileID)
			}
		}
		if _, err := secrets.PutSecret(ctx, profileRef, "api_key", "profile-key"); err != nil {
			t.Fatal(err)
		}
		holds := runtime.newHoldSweep()
		for _, tc := range []struct {
			profileID string
			want      int
		}{{sales.ID, 0}, {marketing.ID, 1}} {
			due := runtime.dueRefreshTargets(profileScope(tc.profileID), runtime.dynamicRefreshTargets(), holds)
			if len(due) != tc.want {
				t.Fatalf("due targets of %s = %#v, want %d", tc.profileID, due, tc.want)
			}
		}
	})

	t.Run("Should evaluate parked causes separately across execution contexts", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		service := newCatalogReadRefreshService()
		runtime, err := newModelCatalogRuntime(testutil.Context(t), service, discardLogger(), func() time.Time {
			return now
		}, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		first := runtime.catalogExecutionContexts()[0]
		second, err := runtime.resolveCatalogExecutionContext(modelcatalog.CatalogExecutionContext{
			ProfileID: "other-profile", WorkspaceID: "other-workspace",
		})
		if err != nil {
			t.Fatal(err)
		}
		source := &catalogPreflightSource{id: "extension/held"}
		runtime.dynamicSources = map[string]modelcatalog.Source{source.ID(): source}
		status := modelcatalog.SourceStatus{
			SourceID: source.ID(), RefreshState: modelcatalog.RefreshStateFailed,
			LastRefresh: now.Add(-time.Hour), LastError: "Authentication required. Run 'agent login' first.",
		}
		fixed := status
		fixed.LastError = "vault: secret value missing"
		service.statusesByContext = map[modelcatalog.CatalogExecutionContext][]modelcatalog.SourceStatus{
			first: {status}, second: {fixed},
		}
		targets := runtime.dynamicRefreshTargets()
		for sweep := range 2 {
			holds := runtime.newHoldSweep()
			if due := runtime.dueRefreshTargets(first, targets, holds); len(due) != 0 {
				t.Fatalf("login context due = %#v, want explicit refresh required", due)
			}
			due := runtime.dueRefreshTargets(second, targets, holds)
			want := 0
			if sweep == 0 {
				want = 1
			}
			if len(due) != want {
				t.Fatalf("fixed context due on sweep %d = %#v, want %d", sweep, due, want)
			}
			// The fixed context's refresh persists success; the login context stays parked.
			recovered := fixed
			recovered.RefreshState = modelcatalog.RefreshStateSucceeded
			recovered.LastError = ""
			recovered.NextRefresh = now.Add(time.Hour)
			service.setContextStatuses(second, []modelcatalog.SourceStatus{recovered})
		}
		if got := source.preflightCalls(); got != 2 {
			t.Fatalf("preflight calls = %d, want once per sweep across contexts", got)
		}
		if err := runtime.Shutdown(testutil.Context(t)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should retry a changed parked cause until a refresh persists its outcome", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
		service := newCatalogReadRefreshService()
		service.refreshErr = context.DeadlineExceeded
		service.statuses = []modelcatalog.SourceStatus{{
			SourceID: "extension/held", ProviderID: "held",
			RefreshState: modelcatalog.RefreshStateFailed,
			LastRefresh:  now.Add(-time.Hour),
			LastError:    "resolve provider credential: vault: secret value missing",
		}}
		source := &catalogPreflightSource{
			id:      "extension/held",
			outcome: errors.New("vault: secret value missing"),
		}
		newRuntime := func() *modelCatalogRuntime {
			runtime, err := newModelCatalogRuntime(testutil.Context(t), service, discardLogger(), func() time.Time {
				return now
			}, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			runtime.dynamicSources = map[string]modelcatalog.Source{source.ID(): source}
			return runtime
		}
		runtime := newRuntime()
		executionContext := runtime.catalogExecutionContexts()[0]
		due := func(runtime *modelCatalogRuntime) []modelCatalogRefreshTarget {
			return runtime.dueRefreshTargets(executionContext, runtime.dynamicRefreshTargets(), runtime.newHoldSweep())
		}
		if got := due(runtime); len(got) != 0 {
			t.Fatalf("unchanged cause due = %#v, want parked", got)
		}

		// The secret is bound, but the refresh hits its deadline before persisting any status.
		source.setOutcome(nil)
		for attempt := range 2 {
			targets := due(runtime)
			if len(targets) != 1 || targets[0].sourceID != source.ID() {
				t.Fatalf("attempt %d due = %#v, want the changed target retried", attempt, targets)
			}
			if _, err := runtime.Refresh(testutil.Context(t), modelcatalog.RefreshOptions{
				SourceID: source.ID(), ProviderID: targets[0].providerID, ExecutionContext: executionContext,
			}); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("attempt %d Refresh() error = %v, want deadline", attempt, err)
			}
			service.waitForRefresh(t)
		}
		// A cold restart sees the same unpublished change.
		restarted := newRuntime()
		if got := due(restarted); len(got) != 1 {
			t.Fatalf("restarted due = %#v, want the changed target still retried", got)
		}

		// Recovery: the next refresh persists success, so the target leaves the hold.
		service.updateStatus(source.ID(), func(status *modelcatalog.SourceStatus) {
			status.RefreshState = modelcatalog.RefreshStateSucceeded
			status.LastError = ""
			status.LastSuccess = now
			status.LastRefresh = now
			status.NextRefresh = now.Add(5 * time.Minute)
		})
		if got := due(restarted); len(got) != 0 {
			t.Fatalf("recovered due = %#v, want fresh until its TTL", got)
		}
		for _, current := range []*modelCatalogRuntime{runtime, restarted} {
			if err := current.Shutdown(testutil.Context(t)); err != nil {
				t.Fatalf("Shutdown() error = %v", err)
			}
		}
	})

	t.Run("Should warn once per refresh failure cause", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		runtime := &modelCatalogRuntime{logger: slog.New(slog.NewTextHandler(&logs, nil))}
		opts := modelcatalog.RefreshOptions{ProviderID: "openrouter", SourceID: "provider_live:openrouter"}
		missing := errors.New("vault: secret value missing")
		runtime.logRefreshFailure(opts, missing)
		runtime.logRefreshFailure(opts, missing)
		if got := strings.Count(logs.String(), "level=WARN"); got != 1 {
			t.Fatalf("WARN lines after repeated cause = %d, want 1:\n%s", got, logs.String())
		}
		runtime.logRefreshFailure(opts, errors.New("HTTP 503"))
		if got := strings.Count(logs.String(), "level=WARN"); got != 2 {
			t.Fatalf("WARN lines after changed cause = %d, want 2:\n%s", got, logs.String())
		}
		runtime.failureCauses.clear(modelCatalogFailureScope(opts))
		runtime.logRefreshFailure(opts, errors.New("HTTP 503"))
		if got := strings.Count(logs.String(), "level=WARN"); got != 3 {
			t.Fatalf("WARN lines after recovery = %d, want 3:\n%s", got, logs.String())
		}
		opts.ExecutionContext = modelcatalog.CatalogExecutionContext{
			Scope:       modelcatalog.ExecutionScopeWorkspace,
			ProfileID:   "profile-b",
			WorkspaceID: "workspace-b",
		}
		runtime.logRefreshFailure(opts, errors.New("HTTP 503"))
		runtime.logRefreshFailure(opts, errors.New("HTTP 503"))
		if got := strings.Count(logs.String(), "level=WARN"); got != 4 {
			t.Fatalf("WARN lines after a different context = %d, want 4: %s", got, logs.String())
		}
	})

	t.Run("Should return shutdown deadline when refresh worker does not stop in time", func(t *testing.T) {
		t.Parallel()

		service := newManuallyReleasedModelCatalogService()
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			func() time.Time {
				return time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
			},
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}

		refreshErrCh := make(chan error, 1)
		go func() {
			_, refreshErr := runtime.Refresh(testutil.Context(t), modelcatalog.RefreshOptions{Force: true})
			refreshErrCh <- refreshErr
		}()
		waitForCatalogTestSignal(t, service.started, "manual refresh start")
		refreshCtx := <-service.refreshCtx

		shutdownCtx, cancelShutdown := context.WithTimeout(testutil.Context(t), time.Nanosecond)
		defer cancelShutdown()
		err = runtime.Shutdown(shutdownCtx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Shutdown(deadline) error = %v, want context.DeadlineExceeded", err)
		}
		if !errors.Is(refreshCtx.Err(), context.Canceled) {
			t.Fatalf("refresh context error = %v, want context.Canceled", refreshCtx.Err())
		}
		close(service.release)
		waitForCatalogTestSignal(t, service.released, "manual refresh release")
		refreshErr := waitForCatalogTestError(t, refreshErrCh, "manual refresh shutdown cancellation")
		if !errors.Is(refreshErr, context.Canceled) {
			t.Fatalf("Refresh(shutdown) error = %v, want context.Canceled", refreshErr)
		}
		if err := runtime.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown(retry) error = %v", err)
		}
		if _, err := runtime.Refresh(testutil.Context(t), modelcatalog.RefreshOptions{Force: true}); err == nil {
			t.Fatal("Refresh(after shutdown) error = nil, want admission failure")
		}
	})

	t.Run("Should apply runtime timeout to detached refresh work", func(t *testing.T) {
		t.Parallel()

		service := newBlockingModelCatalogService()
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			func() time.Time {
				return time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
			},
			20*time.Millisecond,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}

		_, err = runtime.Refresh(testutil.Context(t), modelcatalog.RefreshOptions{
			ProviderID: "codex",
			SourceID:   modelcatalog.SourceIDBuiltin,
			Force:      true,
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Refresh(timeout) error = %v, want context.DeadlineExceeded", err)
		}
		waitForCatalogTestSignal(t, service.released, "timed refresh release")
	})

	t.Run("Should redact source errors in refresh logs", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		runtime := &modelCatalogRuntime{
			logger: slog.New(slog.NewTextHandler(&logs, nil)),
		}
		runtime.logRefreshFailure(
			modelcatalog.RefreshOptions{
				ProviderID: "codex",
				SourceID:   modelcatalog.SourceIDModelsDev,
				RequestID:  "req-redaction",
			},
			errors.New("source failed with api_key=sk-super-secret-token-123"),
		)
		output := logs.String()
		if strings.Contains(output, "sk-super-secret-token-123") {
			t.Fatalf("log output = %q, want secret redacted", output)
		}
		if !strings.Contains(output, "[REDACTED]") {
			t.Fatalf("log output = %q, want redaction marker", output)
		}
	})

	t.Run("Should refresh before listing when list requests refresh", func(t *testing.T) {
		t.Parallel()

		service := &recordingModelCatalogService{
			models: []modelcatalog.Model{{ProviderID: "codex", ModelID: "gpt-5.4"}},
		}
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			service,
			discardLogger(),
			func() time.Time {
				return time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC)
			},
			5*time.Second,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime() error = %v", err)
		}

		models, err := runtime.ListModels(testutil.Context(t), modelcatalog.ListOptions{
			ProviderID: "codex",
			Refresh:    true,
		})
		if err != nil {
			t.Fatalf("ListModels(refresh) error = %v", err)
		}
		if !containsCatalogModel(models, "codex", "gpt-5.4") {
			t.Fatalf("ListModels(refresh) = %#v, want gpt-5.4", models)
		}
		if service.refreshCalls != 1 {
			t.Fatalf("Refresh calls = %d, want 1", service.refreshCalls)
		}
		if !service.lastRefresh.Force || service.lastRefresh.ProviderID != "codex" {
			t.Fatalf("Refresh opts = %#v, want forced codex refresh", service.lastRefresh)
		}
		if service.lastList.Refresh {
			t.Fatalf("List opts Refresh = true, want false after daemon refresh handoff")
		}
		if !service.lastList.SkipRefreshIfEmpty {
			t.Fatal("List opts SkipRefreshIfEmpty = false, want persisted read without implicit discovery")
		}
		if _, err := runtime.ListSourceStatus(
			testutil.Context(t),
			modelcatalog.StatusOptions{ProviderID: "codex"},
		); err != nil {
			t.Fatalf("ListSourceStatus() error = %v", err)
		}
	})

	t.Run("Should validate runtime dependencies", func(t *testing.T) {
		t.Parallel()

		if _, err := newModelCatalogRuntime(testutil.Context(t), nil, nil, nil, 0); err == nil {
			t.Fatal("newModelCatalogRuntime(nil service) error = nil, want validation error")
		}
		runtime, err := newModelCatalogRuntime(
			testutil.Context(t),
			&recordingModelCatalogService{},
			nil,
			nil,
			0,
		)
		if err != nil {
			t.Fatalf("newModelCatalogRuntime(defaults) error = %v", err)
		}
		if runtime.timeout != defaultModelCatalogRefreshTimeout {
			t.Fatalf("runtime timeout = %s, want %s", runtime.timeout, defaultModelCatalogRefreshTimeout)
		}
		if err := runtime.Shutdown(t.Context()); err != nil {
			t.Fatalf("Shutdown(context.Background()) error = %v", err)
		}
		var missingContext context.Context
		if err := runtime.Shutdown(missingContext); err == nil {
			t.Fatal("Shutdown(nil context) error = nil, want validation error")
		}
		var nilRuntime *modelCatalogRuntime
		if err := nilRuntime.Shutdown(t.Context()); err != nil {
			t.Fatalf("Shutdown(nil runtime) error = %v", err)
		}
		unavailable := &modelCatalogRuntime{}
		if _, err := unavailable.ListModels(testutil.Context(t), modelcatalog.ListOptions{}); err == nil {
			t.Fatal("ListModels(unavailable) error = nil, want validation error")
		}
		if _, err := unavailable.Refresh(testutil.Context(t), modelcatalog.RefreshOptions{}); err == nil {
			t.Fatal("Refresh(unavailable) error = nil, want validation error")
		}
		if _, err := unavailable.ListSourceStatus(
			testutil.Context(t),
			modelcatalog.StatusOptions{ProviderID: "codex"},
		); err == nil {
			t.Fatal("ListSourceStatus(unavailable) error = nil, want validation error")
		}
	})

	t.Run("Should disable catalog when registry does not expose store", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		daemonInstance := newTestDaemon(t, homePaths, &cfg)
		state := &bootState{
			cfg:      cfg,
			logger:   discardLogger(),
			registry: &recordingRegistry{path: homePaths.DatabaseFile},
		}
		if err := daemonInstance.bootModelCatalog(testutil.Context(t), state, &bootCleanup{}); err != nil {
			t.Fatalf("bootModelCatalog(non-store registry) error = %v", err)
		}
		if state.modelCatalog != nil {
			t.Fatalf("bootModelCatalog(non-store registry) modelCatalog = %#v, want nil", state.modelCatalog)
		}
	})

	t.Run("Should reject invalid timeouts during catalog boot", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		cfg.ModelCatalog.Sources.ModelsDev.Timeout = "not-a-duration"
		daemonInstance := newTestDaemon(t, homePaths, &cfg)
		state := &bootState{
			cfg: cfg,
			registry: &modelCatalogStoreRegistry{
				recordingRegistry: &recordingRegistry{path: homePaths.DatabaseFile},
			},
		}
		if err := daemonInstance.bootModelCatalog(testutil.Context(t), state, &bootCleanup{}); err == nil {
			t.Fatal("bootModelCatalog(invalid timeout) error = nil, want validation error")
		}

		cfg = testConfig(t, homePaths)
		cfg.ModelCatalog.Sources.ModelsDev.TTL = "not-a-duration"
		state = &bootState{cfg: cfg}
		if _, err := daemonInstance.modelCatalogSources(state, nil, defaultModelCatalogRefreshTimeout); err == nil {
			t.Fatal("modelCatalogSources(invalid ttl) error = nil, want validation error")
		}
	})

	t.Run("Should use env secret resolver when vault is unavailable", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		daemonInstance := newTestDaemon(t, homePaths, &cfg)
		daemonInstance.getenv = func(key string) string {
			if key == "MODEL_CATALOG_TEST_KEY" {
				return "secret-value"
			}
			return ""
		}
		value, err := daemonInstance.modelCatalogSecretResolver(&bootState{}).
			ResolveRef(testutil.Context(t), "env:MODEL_CATALOG_TEST_KEY")
		if err != nil {
			t.Fatalf("ResolveRef(env) error = %v", err)
		}
		if value != "secret-value" {
			t.Fatalf("ResolveRef(env) = %q, want secret-value", value)
		}
	})
}

func bootModelCatalogTestDaemon(
	t *testing.T,
	mutate func(*compozyconfig.Config),
) (*Daemon, RuntimeDeps, RuntimeDeps) {
	t.Helper()

	return bootModelCatalogTestDaemonWithSetup(t, mutate, nil)
}

func bootModelCatalogTestDaemonWithSetup(
	t *testing.T,
	mutate func(*compozyconfig.Config),
	setup func(*testing.T, compozyconfig.HomePaths, *compozyconfig.Config),
) (*Daemon, RuntimeDeps, RuntimeDeps) {
	t.Helper()

	homePaths := testHomePaths(t)
	cfg := testConfig(t, homePaths)
	cfg.Skills.Enabled = false
	cfg.ModelCatalog.Sources.ModelsDev.Enabled = new(false)
	if mutate != nil {
		mutate(&cfg)
	}
	if setup != nil {
		setup(t, homePaths, &cfg)
	}

	daemonInstance := newTestDaemon(t, homePaths, &cfg)
	daemonInstance.newSessionManager = func(_ context.Context, _ SessionManagerDeps) (SessionManager, error) {
		return &fakeSessionManager{}, nil
	}
	daemonInstance.newObserver = func(context.Context, RuntimeDeps) (Observer, error) {
		return &fakeObserver{}, nil
	}

	var httpDeps RuntimeDeps
	var udsDeps RuntimeDeps
	daemonInstance.httpFactory = func(_ context.Context, deps RuntimeDeps) (Server, error) {
		httpDeps = deps
		return &fakeServer{name: "http"}, nil
	}
	daemonInstance.udsFactory = func(_ context.Context, deps RuntimeDeps) (Server, error) {
		udsDeps = deps
		return &fakeServer{name: "uds"}, nil
	}

	if err := daemonInstance.boot(testutil.Context(t)); err != nil {
		t.Fatalf("boot() error = %v", err)
	}
	t.Cleanup(func() {
		if err := daemonInstance.Shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
	})
	return daemonInstance, httpDeps, udsDeps
}

func seedPreExplicitCurationRows(
	t *testing.T,
	homePaths compozyconfig.HomePaths,
	cfg *compozyconfig.Config,
) {
	t.Helper()

	ctx := testutil.Context(t)
	db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	refreshedAt := time.Now().UTC()
	liveExecutionContext := preExplicitCurationLiveExecutionContext(t, homePaths, cfg)
	persist := func(
		sourceID string,
		kind modelcatalog.SourceKind,
		priority int,
		rows []modelcatalog.ModelRow,
	) {
		t.Helper()
		executionContext := modelcatalog.GlobalCatalogExecutionContext()
		var nextRefresh time.Time
		if kind == modelcatalog.SourceKindProviderLive {
			executionContext = liveExecutionContext
			// Keep discovery fresh while this fixture verifies static rehydration.
			nextRefresh = refreshedAt.Add(time.Hour)
		}
		if err := db.ReplaceSourceRows(ctx, executionContext, sourceID, "codex", rows, modelcatalog.SourceStatus{
			SourceID:     sourceID,
			SourceKind:   kind,
			ProviderID:   "codex",
			Priority:     priority,
			LastRefresh:  refreshedAt,
			LastSuccess:  refreshedAt,
			NextRefresh:  nextRefresh,
			RefreshState: modelcatalog.RefreshStateSucceeded,
			RowCount:     len(rows),
		}); err != nil {
			t.Fatalf("ReplaceSourceRows(%s) error = %v", sourceID, err)
		}
	}
	persist(
		modelcatalog.SourceIDBuiltin,
		modelcatalog.SourceKindBuiltin,
		modelcatalog.PriorityBuiltin,
		[]modelcatalog.ModelRow{
			{
				ProviderID:  "codex",
				ModelID:     "gpt-5.6-sol",
				DisplayName: "stale builtin row",
				SourceID:    modelcatalog.SourceIDBuiltin,
				SourceKind:  modelcatalog.SourceKindBuiltin,
				Priority:    modelcatalog.PriorityBuiltin,
				RefreshedAt: refreshedAt,
			},
		},
	)
	persist(
		modelcatalog.SourceIDConfig,
		modelcatalog.SourceKindConfig,
		modelcatalog.PriorityConfig,
		[]modelcatalog.ModelRow{
			{
				ProviderID:  "codex",
				ModelID:     "operator-default-only",
				SourceID:    modelcatalog.SourceIDConfig,
				SourceKind:  modelcatalog.SourceKindConfig,
				Priority:    modelcatalog.PriorityConfig,
				RefreshedAt: refreshedAt,
			},
			{
				ProviderID:  "codex",
				ModelID:     "gpt-5.6-sol",
				SourceID:    modelcatalog.SourceIDConfig,
				SourceKind:  modelcatalog.SourceKindConfig,
				Priority:    modelcatalog.PriorityConfig,
				RefreshedAt: refreshedAt,
			},
		})
	liveSourceID := modelcatalog.SourceKindProviderLiveID("codex")
	persist(
		liveSourceID,
		modelcatalog.SourceKindProviderLive,
		modelcatalog.PriorityProviderLive,
		[]modelcatalog.ModelRow{
			{
				ProviderID:  "codex",
				ModelID:     "provider-live-only",
				SourceID:    liveSourceID,
				SourceKind:  modelcatalog.SourceKindProviderLive,
				Priority:    modelcatalog.PriorityProviderLive,
				Available:   new(true),
				RefreshedAt: refreshedAt,
			},
		},
	)
	if err := db.Close(ctx); err != nil {
		t.Fatalf("CloseGlobalDB() error = %v", err)
	}
}

func preExplicitCurationLiveExecutionContext(
	t *testing.T,
	homePaths compozyconfig.HomePaths,
	cfg *compozyconfig.Config,
) modelcatalog.CatalogExecutionContext {
	t.Helper()
	if cfg == nil {
		t.Fatal("model catalog test config is required")
	}
	sources, err := modelcatalog.NewLiveProviderSources(&modelcatalog.LiveProviderSourcesConfig{
		Providers: cfg.Providers,
		HomePaths: homePaths,
	})
	if err != nil {
		t.Fatalf("NewLiveProviderSources() error = %v", err)
	}
	for _, source := range sources {
		if source.ID() != modelcatalog.SourceKindProviderLiveID("codex") {
			continue
		}
		liveSource, ok := source.(*modelcatalog.LiveProviderSource)
		if !ok {
			t.Fatalf("codex source type = %T, want *modelcatalog.LiveProviderSource", source)
		}
		fingerprint, fingerprintErr := liveSource.CatalogExecutionFingerprint()
		if fingerprintErr != nil {
			t.Fatalf("CatalogExecutionFingerprint(codex) error = %v", fingerprintErr)
		}
		executionContext, contextErr := (modelcatalog.CatalogExecutionContext{
			Scope:     modelcatalog.ExecutionScopeProfile,
			ProfileID: store.DefaultProfileID,
		}).WithCommandFingerprint(fingerprint)
		if contextErr != nil {
			t.Fatalf("WithCommandFingerprint(codex) error = %v", contextErr)
		}
		return executionContext
	}
	t.Fatal("codex live model source is required")
	return modelcatalog.CatalogExecutionContext{}
}

func containsCatalogModel(models []modelcatalog.Model, providerID string, modelID string) bool {
	for _, model := range models {
		if model.ProviderID == providerID && model.ModelID == modelID {
			return true
		}
	}
	return false
}

func catalogModelIDs(models []modelcatalog.Model, providerID string) []string {
	ids := make([]string, 0, len(models))
	for _, model := range models {
		if model.ProviderID == providerID {
			ids = append(ids, model.ModelID)
		}
	}
	slices.Sort(ids)
	return ids
}

// newAgyDiscoveryFixture returns one live source whose discoveries the probe counts.
func newAgyDiscoveryFixture(
	t *testing.T,
) (*globaldb.GlobalDB, *modelcatalog.LiveProviderSource, *recordingAgyACPProbe) {
	t.Helper()

	ctx := testutil.Context(t)
	homePaths := testHomePaths(t)
	cfg := testConfig(t, homePaths)
	provider, err := cfg.ResolveProvider("agy")
	if err != nil {
		t.Fatal(err)
	}
	modelOption := acp.SessionConfigOption{
		ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
		CurrentValueID: "gemini-4-argon",
		Values:         []acp.SessionConfigOptionValue{{Value: "gemini-4-argon", Label: "gemini-4-argon"}},
	}
	probe := &recordingAgyACPProbe{
		options: []acp.SessionConfigOption{modelOption},
		models:  map[string][]acp.SessionConfigOption{"gemini-4-argon": {modelOption}},
	}
	source, err := modelcatalog.NewLiveProviderSource("agy", provider, &modelcatalog.LiveProviderSourcesConfig{
		HomePaths: homePaths, BaseEnv: []string{"PATH=/bin", "HOME=/tmp/agy-operator"},
		ACPProbe: probe, WorkingDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	db, err := openDaemonTestGlobalDBAtPath(ctx, homePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := db.Close(context.Background()); closeErr != nil {
			t.Errorf("CloseGlobalDB() error = %v", closeErr)
		}
	})
	return db, source, probe
}

// recordingAgyACPProbe isolates the ACP discovery I/O boundary: the catalog may
// only call InspectModels, which selects models to read options and never sends
// a prompt, authenticate, tool, or MCP message.
type recordingAgyACPProbe struct {
	mu       sync.Mutex
	options  []acp.SessionConfigOption
	models   map[string][]acp.SessionConfigOption
	err      error
	requests []modelcatalog.ACPModelProbeRequest
}

func (p *recordingAgyACPProbe) InspectModels(
	_ context.Context,
	req modelcatalog.ACPModelProbeRequest,
) (acp.SessionModelInspection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	if p.err != nil {
		return acp.SessionModelInspection{}, p.err
	}
	models := make(map[string][]acp.SessionConfigOption, len(p.models))
	for modelID, options := range p.models {
		models[modelID] = acp.CloneSessionConfigOptions(options)
	}
	return acp.SessionModelInspection{Options: acp.CloneSessionConfigOptions(p.options), Models: models}, nil
}

func (p *recordingAgyACPProbe) setErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *recordingAgyACPProbe) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

func (p *recordingAgyACPProbe) singleRequest(t *testing.T) modelcatalog.ACPModelProbeRequest {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) != 1 {
		t.Fatalf("agy discovery requests = %d, want 1", len(p.requests))
	}
	return p.requests[0]
}

func findCatalogModel(models []modelcatalog.Model, modelID string) (modelcatalog.Model, bool) {
	for _, model := range models {
		if model.ModelID == modelID {
			return model, true
		}
	}
	return modelcatalog.Model{}, false
}

func findSourceStatus(
	statuses []modelcatalog.SourceStatus,
	sourceID string,
) (modelcatalog.SourceStatus, bool) {
	for _, status := range statuses {
		if status.SourceID == sourceID {
			return status, true
		}
	}
	return modelcatalog.SourceStatus{}, false
}

type blockingModelCatalogService struct {
	started      chan struct{}
	released     chan struct{}
	startOnce    sync.Once
	releasedOnce sync.Once
}

type blockingModelCatalogListService struct {
	started      chan struct{}
	released     chan struct{}
	startOnce    sync.Once
	releasedOnce sync.Once
}

func newBlockingModelCatalogListService() *blockingModelCatalogListService {
	return &blockingModelCatalogListService{
		started:  make(chan struct{}),
		released: make(chan struct{}),
	}
}

type recordingModelCatalogService struct {
	listCalls    int
	models       []modelcatalog.Model
	refreshCalls int
	lastRefresh  modelcatalog.RefreshOptions
	lastList     modelcatalog.ListOptions
}

type catalogReadRefreshService struct {
	refreshes         chan modelcatalog.RefreshOptions
	refreshErr        error
	mu                sync.Mutex
	statuses          []modelcatalog.SourceStatus
	statusesByContext map[modelcatalog.CatalogExecutionContext][]modelcatalog.SourceStatus
}

type blockingCatalogReadRefreshService struct {
	started       chan struct{}
	secondStarted chan struct{}
	release       chan struct{}
	released      chan struct{}
	mu            sync.Mutex
	refreshCalls  int
	startOnce     sync.Once
	releasedOnce  sync.Once
}

type catalogDynamicSource struct {
	id string
}

func (s catalogDynamicSource) ID() string                  { return s.id }
func (catalogDynamicSource) Kind() modelcatalog.SourceKind { return modelcatalog.SourceKindExtension }
func (catalogDynamicSource) Priority() int                 { return modelcatalog.PriorityExtension }
func (catalogDynamicSource) TTL() time.Duration            { return modelcatalog.DefaultLiveDiscoveryTTL }
func (catalogDynamicSource) ListModels(
	context.Context,
	modelcatalog.ListOptions,
) ([]modelcatalog.ModelRow, error) {
	return nil, nil
}

// catalogPreflightSource reports a mutable discovery precondition at the preflight boundary.
type catalogPreflightSource struct {
	catalogDynamicSource
	mu      sync.Mutex
	outcome error
	calls   int
}

func (s *catalogPreflightSource) DiscoveryPreflight(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.outcome
}

func (s *catalogPreflightSource) setOutcome(outcome error) {
	s.mu.Lock()
	s.outcome = outcome
	s.mu.Unlock()
}

func (s *catalogPreflightSource) preflightCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type manualModelCatalogRefreshTicker struct {
	tick    chan time.Time
	stopped chan struct{}
	stop    sync.Once
}

func newManualModelCatalogRefreshTicker() *manualModelCatalogRefreshTicker {
	return &manualModelCatalogRefreshTicker{
		tick:    make(chan time.Time, 1),
		stopped: make(chan struct{}),
	}
}

func (t *manualModelCatalogRefreshTicker) C() <-chan time.Time {
	return t.tick
}

func (t *manualModelCatalogRefreshTicker) Stop() {
	t.stop.Do(func() { close(t.stopped) })
}

func newCatalogReadRefreshService() *catalogReadRefreshService {
	return &catalogReadRefreshService{refreshes: make(chan modelcatalog.RefreshOptions, 4)}
}

func newBlockingCatalogReadRefreshService() *blockingCatalogReadRefreshService {
	return &blockingCatalogReadRefreshService{
		started:       make(chan struct{}),
		secondStarted: make(chan struct{}),
		release:       make(chan struct{}),
		released:      make(chan struct{}),
	}
}

func (s *blockingCatalogReadRefreshService) ListModels(
	context.Context,
	modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	return []modelcatalog.Model{{ProviderID: "codex", ModelID: "persisted-model"}}, nil
}

func (s *blockingCatalogReadRefreshService) Refresh(
	ctx context.Context,
	_ modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.mu.Lock()
	s.refreshCalls++
	call := s.refreshCalls
	s.mu.Unlock()
	switch call {
	case 1:
		s.startOnce.Do(func() { close(s.started) })
	case 2:
		close(s.secondStarted)
	}
	select {
	case <-s.release:
		s.releasedOnce.Do(func() { close(s.released) })
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *blockingCatalogReadRefreshService) ListSourceStatus(
	context.Context,
	modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

func (s *catalogReadRefreshService) ListModels(
	context.Context,
	modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	return []modelcatalog.Model{{ProviderID: "codex", ModelID: "persisted-model"}}, nil
}

func (s *catalogReadRefreshService) Refresh(
	_ context.Context,
	opts modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.refreshes <- opts
	return nil, s.refreshErr
}

// updateStatus simulates the persisted outcome of a refresh for every execution context.
func (s *catalogReadRefreshService) updateStatus(sourceID string, update func(*modelcatalog.SourceStatus)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.statuses {
		if s.statuses[index].SourceID == sourceID {
			update(&s.statuses[index])
		}
	}
}

func (s *catalogReadRefreshService) setContextStatuses(
	executionContext modelcatalog.CatalogExecutionContext,
	statuses []modelcatalog.SourceStatus,
) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statusesByContext[executionContext] = statuses
}

func (s *catalogReadRefreshService) ListSourceStatus(
	_ context.Context,
	opts modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.statusesByContext != nil {
		return slices.Clone(s.statusesByContext[opts.ExecutionContext]), nil
	}
	return slices.Clone(s.statuses), nil
}

func (s *catalogReadRefreshService) waitForRefresh(
	t *testing.T,
) modelcatalog.RefreshOptions {
	t.Helper()
	return testutil.Receive(t, "catalog read refresh", time.Second, s.refreshes)
}

type configReloadACPProbe struct {
	err      error
	mu       sync.Mutex
	requests []modelcatalog.DiscoveryCommandRequest
}

type generationACPProbe struct {
	mu        sync.Mutex
	requests  []modelcatalog.DiscoveryCommandRequest
	started   chan modelcatalog.DiscoveryCommandRequest
	releaseA  chan struct{}
	releaseB  chan struct{}
	releaseAO sync.Once
	releaseBO sync.Once
}

func newGenerationACPProbe() *generationACPProbe {
	return &generationACPProbe{
		started:  make(chan modelcatalog.DiscoveryCommandRequest, 2),
		releaseA: make(chan struct{}),
		releaseB: make(chan struct{}),
	}
}

func (e *generationACPProbe) RunDiscoveryCommand(
	ctx context.Context,
	req modelcatalog.DiscoveryCommandRequest,
) (modelcatalog.DiscoveryCommandResult, error) {
	e.mu.Lock()
	e.requests = append(e.requests, req)
	e.mu.Unlock()
	e.started <- req

	var release <-chan struct{}
	var modelID string
	switch req.Command {
	case "cursor-a":
		release = e.releaseA
		modelID = "live-a"
	case "cursor-b":
		release = e.releaseB
		modelID = "live-b"
	default:
		return modelcatalog.DiscoveryCommandResult{}, fmt.Errorf(
			"unexpected discovery command %q",
			req.Command,
		)
	}
	select {
	case <-release:
	case <-ctx.Done():
		return modelcatalog.DiscoveryCommandResult{}, ctx.Err()
	}
	return modelcatalog.DiscoveryCommandResult{Stdout: modelID + " - " + modelID}, nil
}

func (e *generationACPProbe) waitForCommand(t *testing.T, want string) {
	t.Helper()
	ctx := testutil.Context(t)
	select {
	case req := <-e.started:
		if req.Command != want {
			t.Fatalf("discovery command = %q, want %q", req.Command, want)
		}
	case <-ctx.Done():
		t.Fatalf("timeout waiting for discovery command %q: %v", want, ctx.Err())
	}
}

func (e *generationACPProbe) release(command string) {
	switch command {
	case "cursor-a":
		e.releaseAO.Do(func() { close(e.releaseA) })
	case "cursor-b":
		e.releaseBO.Do(func() { close(e.releaseB) })
	}
}

func (e *generationACPProbe) releaseAll() {
	e.release("cursor-a")
	e.release("cursor-b")
}

func (e *generationACPProbe) commands() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	commands := make([]string, 0, len(e.requests))
	for _, req := range e.requests {
		commands = append(commands, req.Command)
	}
	return commands
}

type failingModelCatalogStore struct {
	modelcatalog.Store
	failedSource string
	err          error
}

var _ modelcatalog.Store = (*failingModelCatalogStore)(nil)

func (s *failingModelCatalogStore) ReplaceSourceRows(
	ctx context.Context,
	executionContext modelcatalog.CatalogExecutionContext,
	sourceID string,
	providerID string,
	rows []modelcatalog.ModelRow,
	status modelcatalog.SourceStatus,
) error {
	if sourceID == s.failedSource {
		return s.err
	}
	return s.Store.ReplaceSourceRows(ctx, executionContext, sourceID, providerID, rows, status)
}

func (s *failingModelCatalogStore) ReplaceSourceRowsBatch(
	ctx context.Context,
	replacements []modelcatalog.SourceRowsReplacement,
) error {
	for _, replacement := range replacements {
		if replacement.SourceID == s.failedSource {
			return s.err
		}
	}
	return s.Store.ReplaceSourceRowsBatch(ctx, replacements)
}

func (e *configReloadACPProbe) RunDiscoveryCommand(
	_ context.Context,
	req modelcatalog.DiscoveryCommandRequest,
) (modelcatalog.DiscoveryCommandResult, error) {
	e.mu.Lock()
	e.requests = append(e.requests, req)
	err := e.err
	e.mu.Unlock()
	if err != nil {
		return modelcatalog.DiscoveryCommandResult{}, err
	}
	if req.Command == "cursor-offline" {
		return modelcatalog.DiscoveryCommandResult{Stderr: "cursor discovery offline"},
			errors.New("cursor discovery offline")
	}
	modelID := "old-model"
	if req.Command == "cursor-new" {
		modelID = "new-model"
	}
	return modelcatalog.DiscoveryCommandResult{Stdout: modelID + " - " + modelID}, nil
}

func (e *configReloadACPProbe) LastRequest(
	t *testing.T,
) modelcatalog.DiscoveryCommandRequest {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.requests) == 0 {
		t.Fatal("discovery requests = empty")
	}
	return e.requests[len(e.requests)-1]
}

func (e *configReloadACPProbe) CallCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.requests)
}

func (s *recordingModelCatalogService) ListModels(
	_ context.Context,
	opts modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	s.listCalls++
	s.lastList = opts
	return append([]modelcatalog.Model(nil), s.models...), nil
}

func (s *recordingModelCatalogService) Refresh(
	_ context.Context,
	opts modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.refreshCalls++
	s.lastRefresh = opts
	return nil, nil
}

func (s *recordingModelCatalogService) ListSourceStatus(
	context.Context,
	modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

type manuallyReleasedModelCatalogService struct {
	started    chan struct{}
	release    chan struct{}
	released   chan struct{}
	refreshCtx chan context.Context
	once       sync.Once
}

func newManuallyReleasedModelCatalogService() *manuallyReleasedModelCatalogService {
	return &manuallyReleasedModelCatalogService{
		started:    make(chan struct{}),
		release:    make(chan struct{}),
		released:   make(chan struct{}),
		refreshCtx: make(chan context.Context, 1),
	}
}

func (s *manuallyReleasedModelCatalogService) ListModels(
	context.Context,
	modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	return nil, nil
}

func (s *manuallyReleasedModelCatalogService) Refresh(
	ctx context.Context,
	_ modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.refreshCtx <- ctx
	s.once.Do(func() {
		close(s.started)
	})
	<-s.release
	close(s.released)
	return nil, ctx.Err()
}

func (s *manuallyReleasedModelCatalogService) ListSourceStatus(
	context.Context,
	modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

type modelCatalogStoreRegistry struct {
	*recordingRegistry
}

type cancelWhenWaitedContext struct {
	context.Context
	done     chan struct{}
	cancel   sync.Once
	mu       sync.Mutex
	canceled bool
}

func newCancelWhenWaitedContext(parent context.Context) *cancelWhenWaitedContext {
	return &cancelWhenWaitedContext{Context: parent, done: make(chan struct{})}
}

func (c *cancelWhenWaitedContext) Done() <-chan struct{} {
	c.cancel.Do(func() {
		c.mu.Lock()
		c.canceled = true
		close(c.done)
		c.mu.Unlock()
	})
	return c.done
}

func (c *cancelWhenWaitedContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.canceled {
		return context.Canceled
	}
	return nil
}

func (r *modelCatalogStoreRegistry) ReplaceSourceRows(
	context.Context,
	modelcatalog.CatalogExecutionContext,
	string,
	string,
	[]modelcatalog.ModelRow,
	modelcatalog.SourceStatus,
) error {
	return nil
}

func (r *modelCatalogStoreRegistry) ReplaceSourceRowsBatch(
	context.Context,
	[]modelcatalog.SourceRowsReplacement,
) error {
	return nil
}

func (r *modelCatalogStoreRegistry) ListRows(
	context.Context,
	modelcatalog.ListOptions,
) ([]modelcatalog.ModelRow, error) {
	return nil, nil
}

func (r *modelCatalogStoreRegistry) ListRowOwners(
	context.Context,
	modelcatalog.ListOptions,
) ([]modelcatalog.SourceProviderKey, error) {
	return nil, nil
}

func (r *modelCatalogStoreRegistry) ListSourceStatus(
	context.Context,
	modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

func newBlockingModelCatalogService() *blockingModelCatalogService {
	return &blockingModelCatalogService{
		started:  make(chan struct{}),
		released: make(chan struct{}),
	}
}

func (s *blockingModelCatalogService) ListModels(
	context.Context,
	modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	return nil, nil
}

func (s *blockingModelCatalogService) Refresh(
	ctx context.Context,
	_ modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.startOnce.Do(func() {
		close(s.started)
	})
	<-ctx.Done()
	s.releasedOnce.Do(func() {
		close(s.released)
	})
	return nil, ctx.Err()
}

func (s *blockingModelCatalogService) ListSourceStatus(
	context.Context,
	modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

func (s *blockingModelCatalogListService) ListModels(
	ctx context.Context,
	opts modelcatalog.ListOptions,
) ([]modelcatalog.Model, error) {
	if opts.SkipRefreshIfEmpty {
		return []modelcatalog.Model{{ProviderID: "codex", ModelID: "persisted-model"}}, nil
	}
	s.startOnce.Do(func() { close(s.started) })
	<-ctx.Done()
	s.releasedOnce.Do(func() { close(s.released) })
	return nil, ctx.Err()
}

func (s *blockingModelCatalogListService) Refresh(
	ctx context.Context,
	_ modelcatalog.RefreshOptions,
) ([]modelcatalog.SourceStatus, error) {
	s.startOnce.Do(func() { close(s.started) })
	<-ctx.Done()
	s.releasedOnce.Do(func() { close(s.released) })
	return nil, ctx.Err()
}

func (s *blockingModelCatalogListService) ListSourceStatus(
	context.Context,
	modelcatalog.StatusOptions,
) ([]modelcatalog.SourceStatus, error) {
	return nil, nil
}

func waitForCatalogTestSignal(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("timeout waiting for %s", label)
	}
}

func waitForCatalogTestError(t *testing.T, ch <-chan error, label string) error {
	t.Helper()

	select {
	case err := <-ch:
		return err
	case <-time.After(time.Second):
		t.Fatalf("timeout waiting for %s", label)
	}
	return nil
}

func TestProviderUsageAuthAdmission(t *testing.T) {
	for _, id := range []string{"agy", "claude", "codex", "cursor", "gemini", "kimi-cli", "opencode", "openrouter", "vercel-ai-gateway", "zai", "moonshot"} {
		for _, mode := range []compozyconfig.ProviderAuthMode{compozyconfig.ProviderAuthModeNone, compozyconfig.ProviderAuthModeBoundSecret, compozyconfig.ProviderAuthModeNativeCLI} {
			native := id == "agy" || id == "claude" || id == "codex" || id == "cursor" || id == "gemini" ||
				id == "kimi-cli" || id == "opencode"
			if (native && mode == compozyconfig.ProviderAuthModeNativeCLI) ||
				(!native && mode == compozyconfig.ProviderAuthModeBoundSecret) {
				continue
			}
			t.Run("Should reject "+string(mode)+" auth for "+id, func(t *testing.T) {
				t.Parallel()
				home := testHomePaths(t)
				cfg := testConfig(t, home)
				cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
				provider := compozyconfig.ProviderConfig{AuthMode: mode}
				if mode == compozyconfig.ProviderAuthModeBoundSecret {
					provider.CredentialSlots = compozyconfig.BuiltinProviders()["openrouter"].CredentialSlots
				}
				cfg.Providers[id] = provider
				resolver := &providerUsageResolver{
					cfg:        cfg,
					home:       home,
					collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
				}
				targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
				if err != nil {
					t.Fatal(err)
				}

				found := false
				for _, target := range targets {
					if target.ProviderID != id {
						continue
					}
					found = true
					if target.Status != providerusage.StatusUnsupported || target.Error == nil ||
						target.Error.Code != providerusage.ErrorCodeNoCollector {
						t.Fatalf("unsupported auth accepted: status=%s", target.Status)
					}
				}
				if !found {
					t.Fatalf("missing target for %s", id)
				}
			})
		}
	}
}

func TestProviderUsageResolver(t *testing.T) {
	t.Run("Should discard partial targets when canceled during credential resolution", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		resolver := &providerUsageResolver{
			cfg: testConfig(t, home), home: home, baseEnv: []string{"HOME=" + home.HomeDir},
			collectors: providerusage.Registry{"openrouter": providerusage.NewOpenRouterCollector()},
			secrets: modelcatalog.EnvSecretResolver{LookupEnv: func(string) (string, bool) {
				cancel()
				return "", false
			}},
		}
		targets, err := resolver.Targets(ctx, store.DefaultProfileID)
		if !errors.Is(err, context.Canceled) || targets != nil {
			t.Fatalf("Targets returned %d targets and %v, want nil and context.Canceled", len(targets), err)
		}
	})

	t.Run("Should preserve raw alias order and isolate environments within and across reads", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		builtins := compozyconfig.BuiltinProviders()
		alias := compozyconfig.CloneProviderConfig(builtins["openrouter"])
		alias.CredentialSlots[0].TargetEnv = "TEAM_SETTING"
		cfg.Providers["first-team"] = alias
		cfg.Providers["openrouter-gateway"] = compozyconfig.ProviderConfig{}
		isolated := builtins["openrouter"]
		isolated.EnvPolicy = compozyconfig.ProviderEnvPolicyIsolated
		cfg.Providers["private-team"] = isolated
		value := "initial"
		resolver := &providerUsageResolver{
			cfg:        cfg,
			home:       home,
			baseEnv:    []string{"HOME=" + home.HomeDir, "TEAM_SETTING=public", "EXAMPLE_TOKEN=hidden"},
			collectors: providerusage.Registry{"openrouter": providerusage.NewOpenRouterCollector()},
			secrets:    modelcatalog.EnvSecretResolver{LookupEnv: func(string) (string, bool) { return value, true }},
		}
		read := func() map[string]providerusage.ResolvedRoute {
			t.Helper()
			targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
			if err != nil {
				t.Fatal(err)
			}
			routes := make(map[string]providerusage.ResolvedRoute)
			var previous string
			for _, target := range targets {
				if target.ProviderID <= previous {
					t.Fatalf("unordered or duplicate ID %q after %q", target.ProviderID, previous)
				}
				previous = target.ProviderID
				routes[target.ProviderID] = target.Route
			}
			for _, id := range []string{"first-team", "openrouter", "openrouter-gateway", "private-team"} {
				route := routes[id]
				if route.BoundSecrets["api_key"] != value || slices.Contains(route.Env, "EXAMPLE_TOKEN=hidden") {
					t.Fatalf("wrong credential routing for %s", id)
				}
			}
			return routes
		}
		routes := read()
		if slices.Contains(routes["first-team"].Env, "TEAM_SETTING=public") ||
			slices.Contains(routes["private-team"].Env, "TEAM_SETTING=public") {
			t.Fatal("credential removal or isolated policy ignored")
		}
		env := routes["openrouter"].Env
		if !slices.Contains(env, "TEAM_SETTING=public") {
			t.Fatal("another route changed the filtered environment")
		}
		clear(env)
		if !slices.Contains(routes["openrouter-gateway"].Env, "TEAM_SETTING=public") {
			t.Fatal("aliases shared a mutable environment")
		}
		value = "rotated"
		resolver.baseEnv[1] = "TEAM_SETTING=updated"
		if !slices.Contains(read()["openrouter"].Env, "TEAM_SETTING=updated") {
			t.Fatal("stale environment across resolutions")
		}
	})

	t.Run(
		"Should recover only a native account from verified usage without holding config reconciliation",
		func(t *testing.T) {
			t.Parallel()
			runtime := &providerUsageRuntime{}
			var calls int
			runtime.recoverAuth = func(profile, provider, fingerprint string) bool {
				calls++
				if profile != store.DefaultProfileID || provider != "claude" || fingerprint != "sha256:verified" {
					t.Errorf("wrong recovered route")
				}
				return true
			}
			runtime.mu.Lock()
			defer runtime.mu.Unlock()
			runtime.onAuthenticated(
				t.Context(),
				providerusage.Target{ProfileID: store.DefaultProfileID, ProviderID: "openrouter"},
			)
			runtime.onAuthenticated(
				t.Context(),
				providerusage.Target{
					ProfileID:            store.DefaultProfileID,
					ProviderID:           "claude",
					AuthRouteFingerprint: "sha256:verified",
				},
			)
			if calls != 1 {
				t.Fatalf("recoveries = %d, want only the native account proof", calls)
			}
		},
	)
	t.Run("Should resolve the route and bound secret", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		provider := compozyconfig.BuiltinProviders()["openrouter"]
		provider.CredentialSlots[0].SecretRef = "env:USAGE_TEST_KEY"
		cfg.Providers["openrouter"] = provider
		daemon := newTestDaemon(t, home, &cfg)
		daemon.getenv = func(key string) string {
			if key == "USAGE_TEST_KEY" {
				return "bound-value"
			}
			return ""
		}
		resolver := &providerUsageResolver{cfg: cfg, home: home,
			baseEnv:    []string{"HOME=" + t.TempDir(), "OPENROUTER_API_KEY=ambient-value"},
			secrets:    daemon.modelCatalogSecretResolver(&bootState{}),
			collectors: providerusage.Registry{"openrouter": providerusage.NewOpenRouterCollector()},
		}
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, target := range targets {
			if target.ProviderID != "openrouter" {
				if target.Status != providerusage.StatusUnsupported {
					t.Fatalf("unexpected state: %+v", target)
				}
				continue
			}
			found = true
			if target.Status != "" || target.Route.BoundSecrets["api_key"] != "bound-value" ||
				target.RouteFingerprint == "" {
				t.Fatalf("invalid resolved target: status=%s", target.Status)
			}
			for _, entry := range target.Route.Env {
				if strings.HasPrefix(entry, "OPENROUTER_API_KEY=") {
					t.Fatal("credential leaked into general environment")
				}
			}
		}
		if !found {
			t.Fatal("missing configured provider")
		}
	})
	t.Run("Should collect an alias through its runtime provider with its own config dir", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		aliasDir := filepath.Join(t.TempDir(), ".claude-mm1")
		cfg.Providers["claude-mm1"] = compozyconfig.ProviderConfig{
			DisplayName:     "Claude (mm1)",
			Harness:         compozyconfig.ProviderHarnessACP,
			RuntimeProvider: "claude",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
			HomePolicy:      compozyconfig.ProviderHomePolicyOperator,
			Command:         "env -u ARGV0 CLAUDE_CONFIG_DIR=" + aliasDir + " npx -y claude-agent-acp",
		}
		cfg.Providers["claude-unsupported"] = compozyconfig.ProviderConfig{
			Command:         "claude-agent-acp",
			RuntimeProvider: "claude",
			AuthMode:        compozyconfig.ProviderAuthModeNone,
		}
		resolver := &providerUsageResolver{cfg: cfg, home: home,
			baseEnv:    []string{"HOME=" + t.TempDir()},
			collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
		}
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]providerusage.Target, len(targets))
		for _, target := range targets {
			byID[target.ProviderID] = target
		}
		alias := byID["claude-mm1"]
		if alias.Status != "" || alias.Error != nil || alias.CollectorID != "claude" {
			t.Fatalf(
				"alias not routed to the Claude collector: status=%s collector=%s",
				alias.Status,
				alias.CollectorID,
			)
		}
		if !slices.Contains(alias.Route.Env, "CLAUDE_CONFIG_DIR="+aliasDir) {
			t.Fatal("alias route lost its own CLAUDE_CONFIG_DIR")
		}
		if alias.RouteFingerprint == "" || alias.RouteFingerprint == byID["claude"].RouteFingerprint {
			t.Fatal("alias shares the built-in Claude route")
		}
		if got := byID["claude"].CollectorID; got != "claude" {
			t.Fatalf("built-in Claude collector = %q", got)
		}
		if got := byID["moonshot"].CollectorID; got != "moonshot" {
			t.Fatalf("own collector must win over runtime_provider: %q", got)
		}
		if unsupported := byID["claude-unsupported"]; unsupported.Error == nil ||
			unsupported.Error.Code != providerusage.ErrorCodeNoCollector {
			t.Fatalf("unsupported auth alias accepted: status=%s", unsupported.Status)
		}
	})
	t.Run("Should apply env utility options to an alias route", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		accountDir := filepath.Join(t.TempDir(), ".claude-work")
		claudeAlias := func(command string) compozyconfig.ProviderConfig {
			return compozyconfig.ProviderConfig{
				Harness:         compozyconfig.ProviderHarnessACP,
				RuntimeProvider: "claude",
				AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
				HomePolicy:      compozyconfig.ProviderHomePolicyOperator,
				Command:         command,
			}
		}
		cfg.Providers["claude-chdir"] = claudeAlias(
			"env -C /tmp CLAUDE_CONFIG_DIR=" + accountDir + " npx -y claude-agent-acp",
		)
		cfg.Providers["claude-split"] = claudeAlias(
			"env -S 'CLAUDE_CONFIG_DIR=" + accountDir + " npx -y claude-agent-acp'",
		)
		cfg.Providers["claude-split-escaped"] = claudeAlias(
			`env -S 'CLAUDE_CONFIG_DIR="/accounts/work\_account" npx claude-agent-acp'`,
		)
		cfg.Providers["claude-split-expansion"] = claudeAlias(
			`env --split-string='CLAUDE_CONFIG_DIR=${HOME}/work npx claude-agent-acp'`,
		)
		isolated := claudeAlias(
			"env HOME=" + accountDir + " CLAUDE_CONFIG_DIR=" + accountDir + " npx -y claude-agent-acp",
		)
		isolated.HomePolicy = compozyconfig.ProviderHomePolicyIsolated
		cfg.Providers["claude-isolated"] = isolated
		cfg.Providers["openrouter-team"] = compozyconfig.ProviderConfig{
			Command:         "pi-acp",
			Harness:         compozyconfig.ProviderHarnessPiACP,
			RuntimeProvider: "openrouter",
			AuthMode:        compozyconfig.ProviderAuthModeBoundSecret,
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
				Name: "token", TargetEnv: "OPENROUTER_API_KEY", SecretRef: "env:TEAM_KEY", Required: true,
			}},
		}
		resolver := &providerUsageResolver{cfg: cfg, home: home,
			baseEnv:    []string{"HOME=" + t.TempDir(), "CLAUDE_CONFIG_DIR=/inherited/.claude"},
			collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
		}
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]providerusage.Target, len(targets))
		for _, target := range targets {
			byID[target.ProviderID] = target
		}
		for _, id := range []string{"claude-chdir", "claude-split"} {
			if !slices.Contains(byID[id].Route.Env, "CLAUDE_CONFIG_DIR="+accountDir) {
				t.Fatalf("%s route lost its own CLAUDE_CONFIG_DIR", id)
			}
		}
		for _, id := range []string{"claude-split-escaped", "claude-split-expansion"} {
			if escaped := byID[id]; escaped.Error == nil ||
				escaped.Error.Code != providerusage.ErrorCodeProviderUnavailable || len(escaped.Route.Env) != 0 {
				t.Fatal("ambiguous split string must fail explicitly without collecting from another account")
			}
		}
		// Session startup applies the home policy first, then the command's own environment.
		if !slices.Contains(byID["claude-isolated"].Route.Env, "HOME="+accountDir) {
			t.Fatal("isolated home policy replaced the launch command's HOME")
		}
		if team := byID["openrouter-team"]; team.CollectorID != "openrouter-team" || team.Error == nil ||
			team.Error.Code != providerusage.ErrorCodeNoCollector {
			t.Fatalf("bound-secret alias without an api_key slot collected: collector=%s", team.CollectorID)
		}
	})
	t.Run("Should fail closed for an alias without its own account selector", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		accountDir := filepath.Join(t.TempDir(), ".claude-mm1")
		alias := func(runtime, command string) compozyconfig.ProviderConfig {
			return compozyconfig.ProviderConfig{
				Harness:         compozyconfig.ProviderHarnessACP,
				RuntimeProvider: runtime,
				AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
				HomePolicy:      compozyconfig.ProviderHomePolicyOperator,
				Command:         command,
			}
		}
		resolve := func(baseEnv []string) map[string]providerusage.Target {
			cfg := testConfig(t, home)
			cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
			cfg.Providers["claude-mm1"] = alias(
				"claude", "env -u ARGV0 CLAUDE_CONFIG_DIR="+accountDir+" npx -y claude-agent-acp",
			)
			cfg.Providers["claude-none"] = alias("claude", "npx -y claude-agent-acp")
			cfg.Providers["claude-empty"] = alias("claude", "CLAUDE_CONFIG_DIR= npx -y claude-agent-acp")
			cfg.Providers["claude-unset"] = alias("claude", "env -u CLAUDE_CONFIG_DIR npx -y claude-agent-acp")
			isolated := alias("claude", "npx -y claude-agent-acp")
			isolated.HomePolicy = compozyconfig.ProviderHomePolicyIsolated
			cfg.Providers["claude-isolated"] = isolated
			cfg.Providers["cursor-alt"] = alias("cursor", "HOME="+accountDir+" cursor-agent acp")
			cfg.Providers["gemini-win"] = alias("gemini", "HOME= USERPROFILE="+accountDir+" gemini --acp")
			cfg.Providers["gemini-win-inherited"] = alias("gemini", "HOME= gemini --acp")
			cfg.Providers["openrouter-alt"] = compozyconfig.ProviderConfig{
				Command:         "pi-acp",
				Harness:         compozyconfig.ProviderHarnessPiACP,
				RuntimeProvider: "openrouter",
				AuthMode:        compozyconfig.ProviderAuthModeBoundSecret,
				CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
					Name: "api_key", TargetEnv: "OPENROUTER_API_KEY", SecretRef: "env:ALT_KEY",
				}},
			}
			resolver := &providerUsageResolver{cfg: cfg, home: home, baseEnv: baseEnv,
				collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
			}
			targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
			if err != nil {
				t.Fatal(err)
			}
			byID := make(map[string]providerusage.Target, len(targets))
			for _, target := range targets {
				byID[target.ProviderID] = target
			}
			return byID
		}
		requireGated := func(target providerusage.Target, key string) {
			t.Helper()
			want := "Set " + key + " in this provider's command so CompozyOS reads its own sign-in"
			if target.Status != providerusage.StatusSignedOut || target.Error == nil ||
				target.Error.Code != providerusage.ErrorCodeAuthMissing || target.Error.Message != want ||
				len(target.Route.Env) != 0 {
				t.Fatalf("%s not gated on %s: status=%s error=%+v", target.ProviderID, key, target.Status, target.Error)
			}
		}
		byID := resolve([]string{
			"HOME=" + t.TempDir(), "CLAUDE_CONFIG_DIR=/inherited/.claude", "XDG_CONFIG_HOME=/inherited/.config",
		})
		// UT-004: the alias's own selector collects through its route.
		if mm1 := byID["claude-mm1"]; mm1.Error != nil ||
			!slices.Contains(mm1.Route.Env, "CLAUDE_CONFIG_DIR="+accountDir) {
			t.Fatalf("alias with its own selector gated: %+v", mm1.Error)
		}
		// UT-005: missing, empty, unset, and isolated-home selectors read no credential.
		for _, id := range []string{"claude-none", "claude-empty", "claude-unset", "claude-isolated"} {
			requireGated(byID[id], "CLAUDE_CONFIG_DIR")
		}
		// UT-006: an inherited higher-precedence variable is the effective selector.
		requireGated(byID["cursor-alt"], "XDG_CONFIG_HOME")
		// UT-007: the family-ID provider and bound-secret aliases are exempt.
		for _, id := range []string{"claude", "openrouter-alt"} {
			if target := byID[id]; target.Error != nil {
				t.Fatalf("%s gated: %+v", id, target.Error)
			}
		}
		secure := resolve([]string{"HOME=" + t.TempDir(), "CLAUDE_SECURESTORAGE_CONFIG_DIR=/c"})
		requireGated(secure["claude-mm1"], "CLAUDE_SECURESTORAGE_CONFIG_DIR")
		// The Windows USERPROFILE fallback is the selector when HOME is empty.
		windows := resolve([]string{"HOME=" + t.TempDir(), "USERPROFILE=/inherited"})
		if target := windows["gemini-win"]; target.Error != nil {
			t.Fatalf("alias with its own USERPROFILE gated: %+v", target.Error)
		}
		requireGated(windows["gemini-win-inherited"], "USERPROFILE")
	})
	t.Run("Should log a missing alias selector once per change", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		cfg.Providers["claude-mm5"] = compozyconfig.ProviderConfig{
			Harness:         compozyconfig.ProviderHarnessACP,
			RuntimeProvider: "claude",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
			Command:         "npx -y claude-agent-acp",
		}
		var logs bytes.Buffer
		daemonHome := t.TempDir()
		resolver := &providerUsageResolver{cfg: cfg, home: home, baseEnv: []string{"HOME=" + daemonHome},
			collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
			logger:     slog.New(slog.NewTextHandler(&logs, nil)),
		}
		warnings := func(want int, step string) {
			t.Helper()
			for range 3 {
				if _, err := resolver.Targets(t.Context(), store.DefaultProfileID); err != nil {
					t.Fatal(err)
				}
			}
			if got := strings.Count(logs.String(), "provider_usage.alias_selector_missing"); got != want {
				t.Fatalf("%s: selector warnings = %d, want %d:\n%s", step, got, want, logs.String())
			}
		}
		warnings(1, "unchanged missing selector")
		resolver.baseEnv = append(resolver.baseEnv, "CLAUDE_SECURESTORAGE_CONFIG_DIR=/secure")
		warnings(2, "changed effective selector")
		resolver.baseEnv = []string{"HOME=" + daemonHome}
		owned := resolver.cfg.Providers["claude-mm5"]
		owned.Command = "CLAUDE_CONFIG_DIR=/accounts/mm5 npx -y claude-agent-acp"
		resolver.cfg.Providers["claude-mm5"] = owned
		warnings(2, "selector fixed")
		owned.Command = "npx -y claude-agent-acp"
		resolver.cfg.Providers["claude-mm5"] = owned
		warnings(3, "selector removed again")
		if !strings.Contains(logs.String(), "selector_key=CLAUDE_CONFIG_DIR") ||
			!strings.Contains(logs.String(), "selector_key=CLAUDE_SECURESTORAGE_CONFIG_DIR") ||
			strings.Contains(logs.String(), daemonHome) || strings.Contains(logs.String(), "/secure") {
			t.Fatalf("selector warning must name the key without values:\n%s", logs.String())
		}
	})
	t.Run("Should keep alias selector warnings apart per profile", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		resolver := &providerUsageResolver{
			collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
			logger:     slog.New(slog.NewTextHandler(&logs, nil)),
		}
		alias := compozyconfig.ProviderConfig{
			RuntimeProvider: "claude",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
		}
		env := []string{"CLAUDE_CONFIG_DIR=/accounts/b"}
		for range 3 {
			if resolver.aliasSelectorError("work", "claude-mm5", "claude", alias, env, nil) == nil {
				t.Fatal("profile without an owned selector was not gated")
			}
			owned := map[string]bool{"CLAUDE_CONFIG_DIR": true}
			if resolver.aliasSelectorError("personal", "claude-mm5", "claude", alias, env, owned) != nil {
				t.Fatal("profile with an owned selector was gated")
			}
		}
		if got := strings.Count(logs.String(), "provider_usage.alias_selector_missing"); got != 1 {
			t.Fatalf("selector warnings = %d across alternating profiles, want 1:\n%s", got, logs.String())
		}
		resolver.pruneSelectorWarnings([]string{"personal"})
		if _, kept := resolver.selectorWarned.Load("work\x00claude-mm5"); kept {
			t.Fatal("selector warning of a removed profile was kept")
		}
	})
	t.Run("Should report disabled providers", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		provider := compozyconfig.BuiltinProviders()["openrouter"]
		provider.CredentialSlots[0].SecretRef = "env:USAGE_TEST_KEY"
		cfg.Providers["openrouter"] = provider
		daemon := newTestDaemon(t, home, &cfg)
		daemon.getenv = func(key string) string {
			if key == "USAGE_TEST_KEY" {
				return "bound-value"
			}
			return ""
		}
		resolver := &providerUsageResolver{cfg: cfg, home: home,
			baseEnv:    []string{"HOME=" + t.TempDir(), "OPENROUTER_API_KEY=ambient-value"},
			secrets:    daemon.modelCatalogSecretResolver(&bootState{}),
			collectors: providerusage.Registry{"openrouter": providerusage.NewOpenRouterCollector()},
		}
		resolver.cfg.ProviderUsage.Enabled = false
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		for _, target := range targets {
			if target.Status != providerusage.StatusDisabled {
				t.Fatalf("disabled state: %s", target.Status)
			}
		}
	})
	t.Run("Should reject an unknown profile", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		provider := compozyconfig.BuiltinProviders()["openrouter"]
		provider.CredentialSlots[0].SecretRef = "env:USAGE_TEST_KEY"
		cfg.Providers["openrouter"] = provider
		daemon := newTestDaemon(t, home, &cfg)
		daemon.getenv = func(key string) string {
			if key == "USAGE_TEST_KEY" {
				return "bound-value"
			}
			return ""
		}
		resolver := &providerUsageResolver{cfg: cfg, home: home,
			baseEnv:    []string{"HOME=" + t.TempDir(), "OPENROUTER_API_KEY=ambient-value"},
			secrets:    daemon.modelCatalogSecretResolver(&bootState{}),
			collectors: providerusage.Registry{"openrouter": providerusage.NewOpenRouterCollector()},
		}
		if _, err := resolver.Targets(
			t.Context(),
			"foreign-profile",
		); err == nil ||
			providerusage.AsUsageError(err, "").Code != providerusage.ErrorCodeProfileNotFound {
			t.Fatal("unknown profile accepted")
		}
	})
}

func TestProviderUsageAliasSelector(t *testing.T) {
	t.Run("Should route OpenCode aliases to their selected account", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		binDir := t.TempDir()
		binName := "opencode"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		binary := filepath.Join(binDir, binName)
		if err := os.WriteFile(binary, []byte("fixture binary"), 0o700); err != nil {
			t.Fatal(err)
		}
		account := t.TempDir()
		alias := compozyconfig.ProviderConfig{
			Harness:         compozyconfig.ProviderHarnessACP,
			RuntimeProvider: "opencode",
			AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
			HomePolicy:      compozyconfig.ProviderHomePolicyOperator,
			Command:         fmt.Sprintf(`env XDG_DATA_HOME=%q %q acp`, account, binary),
		}
		cfg.Providers["opencode-work"] = alias
		alias.Command = fmt.Sprintf(`HOME=%q %q acp`, account, binary)
		cfg.Providers["opencode-inherited"] = alias
		alias.Command = fmt.Sprintf(`XDG_DATA_HOME=%q npx -y opencode-ai acp`, account)
		cfg.Providers["opencode-npm"] = alias
		alias.Command = fmt.Sprintf(`XDG_DATA_HOME=%q OPENCODE_DB= %q acp`, account, binary)
		cfg.Providers["opencode-empty-db"] = alias
		resolver := &providerUsageResolver{
			cfg:        cfg,
			home:       home,
			baseEnv:    []string{"HOME=" + t.TempDir(), "XDG_DATA_HOME=" + t.TempDir()},
			collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
		}
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		byID := make(map[string]providerusage.Target, len(targets))
		for _, target := range targets {
			byID[target.ProviderID] = target
		}
		work := byID["opencode-work"]
		if work.CollectorID != "opencode" || work.Error != nil || work.Route.NativeCommand != binary ||
			!slices.Contains(work.Route.Env, "XDG_DATA_HOME="+account) {
			t.Fatalf("work alias route = %+v", work)
		}
		inherited := byID["opencode-inherited"]
		if inherited.CollectorID != "opencode" || inherited.Status != providerusage.StatusSignedOut ||
			inherited.Error == nil || inherited.Error.Code != providerusage.ErrorCodeAuthMissing {
			t.Fatalf("alias with inherited selector = %+v", inherited)
		}
		npm := byID["opencode-npm"]
		if npm.CollectorID != "opencode" || npm.Status != providerusage.StatusError || npm.Error == nil ||
			npm.Error.Code != providerusage.ErrorCodeProviderUnavailable ||
			!strings.Contains(npm.Error.Message, "installed OpenCode 2 CLI") {
			t.Fatalf("alias with an npm command = %+v", npm)
		}
		emptyDB := byID["opencode-empty-db"]
		if emptyDB.CollectorID != "opencode" || emptyDB.Status != providerusage.StatusSignedOut ||
			emptyDB.Error == nil ||
			emptyDB.Error.Code != providerusage.ErrorCodeAuthMissing ||
			!strings.Contains(emptyDB.Error.Message, "OPENCODE_DB") {
			t.Fatalf("alias with an empty database override = %+v", emptyDB)
		}
	})

	t.Run("Should keep alias accounts apart and tag alias rows with their family IT-001 IT-002", func(t *testing.T) {
		t.Parallel()
		writeAccount := func(dir, token string) {
			t.Helper()
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			credential := fmt.Sprintf(
				`{"claudeAiOauth":{"accessToken":%q,"expiresAt":%d,"scopes":["user:profile","user:inference"]}}`,
				token, time.Now().Add(time.Hour).UnixMilli(),
			)
			if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(credential), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		daemonHome, accounts := t.TempDir(), t.TempDir()
		writeAccount(filepath.Join(daemonHome, ".claude"), "token-C")
		writeAccount(filepath.Join(accounts, "a"), "token-A")
		writeAccount(filepath.Join(accounts, "b"), "token-B")
		utilization := map[string]int{"Bearer token-A": 10, "Bearer token-B": 20}
		var mu sync.Mutex
		var seen []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen = append(seen, r.Header.Get("Authorization"))
			mu.Unlock()
			fmt.Fprintf(w, `{"five_hour":{"utilization":%d}}`, utilization[r.Header.Get("Authorization")])
		}))
		t.Cleanup(server.Close)
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		claude := compozyconfig.BuiltinProviders()["claude"]
		claude.Command = "env CLAUDE_CONFIG_DIR=" + filepath.Join(accounts, "a") + " " + claude.Command
		cfg.Providers["claude"] = claude
		alias := func(command string) compozyconfig.ProviderConfig {
			return compozyconfig.ProviderConfig{
				Harness:         compozyconfig.ProviderHarnessACP,
				RuntimeProvider: "claude",
				AuthMode:        compozyconfig.ProviderAuthModeNativeCLI,
				HomePolicy:      compozyconfig.ProviderHomePolicyOperator,
				Command:         command,
			}
		}
		cfg.Providers["claude-mm1"] = alias(
			"env -u ARGV0 CLAUDE_CONFIG_DIR=" + filepath.Join(accounts, "b") + " npx -y claude-agent-acp",
		)
		cfg.Providers["claude-mm5"] = alias("npx -y claude-agent-acp")
		cfg.Providers["claude-mm2"] = alias(
			"env CLAUDE_CONFIG_DIR=" + filepath.Join(accounts, "b") + " claude-agent-acp",
		)
		cfg.ProviderUsage.Providers = map[string]compozyconfig.ProviderUsageProviderConfig{
			"claude-mm2": {Enabled: false},
		}
		registry := providerusage.Registry{
			"claude": providerusage.NewClaudeCollector(providerusage.WithClaudeHTTP(server.URL, nil)),
		}
		resolver := &providerUsageResolver{cfg: cfg, home: home, baseEnv: []string{"HOME=" + daemonHome},
			collectors: registry,
		}
		service := providerusage.NewService(providerusage.Options{Resolver: resolver, Collectors: registry})
		t.Cleanup(func() {
			if err := service.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
		envelope, err := service.Refresh(t.Context(), providerusage.RefreshRequest{
			ProfileID: store.DefaultProfileID, Wait: 15 * time.Second, Intent: providerusage.IntentBackground,
			ProviderIDs: []string{"claude", "claude-mm1", "claude-mm5"},
		})
		if err != nil {
			t.Fatal(err)
		}
		byID := map[string]providerusage.Snapshot{}
		for _, snapshot := range envelope.Targets {
			byID[snapshot.ProviderID] = snapshot
		}
		for id, want := range map[string]float64{"claude": 10, "claude-mm1": 20} {
			snapshot := byID[id]
			if snapshot.Status != providerusage.StatusOK || len(snapshot.Windows) == 0 ||
				*snapshot.Windows[0].UsedPercent != want {
				t.Fatalf("%s snapshot = status %s windows %+v", id, snapshot.Status, snapshot.Windows)
			}
		}
		if mm5 := byID["claude-mm5"]; mm5.Status != providerusage.StatusSignedOut || mm5.Error == nil ||
			mm5.Error.Code != providerusage.ErrorCodeAuthMissing || len(mm5.Windows) != 0 {
			t.Fatalf("alias without selector = status %s error %+v", mm5.Status, mm5.Error)
		}
		mu.Lock()
		if slices.Contains(seen, "Bearer token-C") {
			t.Fatal("daemon default account token was sent for an alias")
		}
		mu.Unlock()
		full, err := service.Envelope(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(core.ProviderUsageEnvelopePayload(full))
		if err != nil {
			t.Fatal(err)
		}
		var wire struct {
			Targets []map[string]any `json:"targets"`
		}
		if err := json.Unmarshal(encoded, &wire); err != nil {
			t.Fatal(err)
		}
		collectors := map[string]any{}
		for _, row := range wire.Targets {
			collectors[row["provider_id"].(string)] = row["collector_id"]
		}
		// IT-002: ok, selector-rejected, and disabled aliases name their family; others omit it.
		for _, id := range []string{"claude-mm1", "claude-mm5", "claude-mm2"} {
			if collectors[id] != "claude" {
				t.Fatalf("%s collector_id = %v, want claude", id, collectors[id])
			}
		}
		for _, id := range []string{"claude", "opencode"} {
			if got, ok := collectors[id]; !ok || got != nil {
				t.Fatalf("%s collector_id = %v (listed %t), want omitted", id, got, ok)
			}
		}
		// IT-002: with collection off, the single-provider diagnostic row still names the family.
		for id, want := range map[string]string{"claude-mm1": "claude", "claude": ""} {
			view, err := core.ProviderUsageView(providerusage.Envelope{}, id, &cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(view.Targets) != 1 || view.Targets[0].Status != providerusage.StatusDisabled ||
				view.Targets[0].CollectorID != want {
				t.Fatalf("master-off %s view = %+v, want collector %q", id, view.Targets, want)
			}
		}
	})
}

func TestProviderUsageNativeProfile(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer work-key" {
			t.Error("wrong profile credential")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/key" {
			if _, err := w.Write([]byte(`{"data":{"limit":100,"usage":25}}`)); err != nil {
				t.Error(err)
			}
			return
		}
		if _, err := w.Write([]byte(`{"data":{"total_credits":100,"total_usage":25}}`)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(upstream.Close)
	catalog := &providerusage.TargetCatalog{}
	catalog.Replace(
		"work-id",
		[]providerusage.Target{
			{
				ProfileID:        "work-id",
				ProviderID:       "openrouter",
				ProviderName:     "OpenRouter",
				RouteFingerprint: "work-route",
				Route:            providerusage.ResolvedRoute{BoundSecrets: map[string]string{"api_key": "work-key"}},
			},
		},
	)
	service := providerusage.NewService(
		providerusage.Options{
			Resolver: catalog,
			Collectors: providerusage.Registry{
				"openrouter": providerusage.NewOpenRouterCollector(providerusage.WithCollectorBaseURL(upstream.URL)),
			},
		},
	)
	t.Cleanup(func() {
		if err := service.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	native := &daemonNativeTools{deps: &daemonNativeToolsDeps{ProviderUsage: service}}
	scope := toolspkg.Scope{ProfileID: "work-id"}
	t.Run("Should refresh and list the bound profile without leaking credentials", func(t *testing.T) {
		t.Parallel()
		refreshed, err := native.providerUsageRefresh(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderUsageRefresh,
				Input:  json.RawMessage(`{"provider_ids":["openrouter"]}`),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		var payload contract.ProviderUsageEnvelope
		if err := json.Unmarshal(refreshed.Structured, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ProfileID != "work-id" || len(payload.Targets) != 1 || payload.Targets[0].Status != "ok" {
			t.Fatalf("unexpected scope/result: %+v", payload)
		}
		listed, err := native.providerUsageList(
			t.Context(),
			scope,
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDProviderUsageList, Input: json.RawMessage(`{}`)},
		)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(listed.Structured), "work-key") {
			t.Fatal("credential leaked")
		}
	})
	t.Run("Should reject native intent escalation", func(t *testing.T) {
		t.Parallel()
		if _, err := native.providerUsageRefresh(
			t.Context(),
			scope,
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderUsageRefresh,
				Input:  json.RawMessage(`{"intent":"explicit"}`),
			},
		); !errors.Is(err, toolspkg.ErrToolInvalidInput) {
			t.Fatalf("native intent escalation error = %v, want invalid input", err)
		}
	})
}

type usageConsentProfiles struct{ core.ProfileService }

func (usageConsentProfiles) Resolve(_ context.Context, in profilepkg.ResolveInput) (profilepkg.Resolution, error) {
	if in.Flag == "default" {
		return profilepkg.Resolution{
			Profile: profilepkg.Profile{ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive},
		}, nil
	}
	if in.Flag != "work" {
		return profilepkg.Resolution{}, fmt.Errorf("unexpected profile %q", in.Flag)
	}
	return profilepkg.Resolution{
		Profile: profilepkg.Profile{ID: "work-id", Name: "work", State: profilepkg.StateActive},
	}, nil
}

type usageConsentSettings struct {
	core.SettingsService
	runtime *providerUsageRuntime
}

func (s usageConsentSettings) ApplySection(
	ctx context.Context,
	req settingspkg.SectionUpdateRequest,
) (settingspkg.ApplyResult, error) {
	s.runtime.ApplyConsent(ctx, compozyconfig.DefaultProviderUsageConfig(), *req.ProviderUsage)
	return settingspkg.ApplyResult{}, nil
}

func (s usageConsentSettings) Reload(ctx context.Context) (settingspkg.ApplyResult, error) {
	if _, local := core.ProviderUsageConsentProfile(ctx); local {
		return settingspkg.ApplyResult{}, fmt.Errorf("reload must not carry explicit consent")
	}
	previous := compozyconfig.DefaultProviderUsageConfig()
	next := previous.Clone()
	next.Providers = map[string]compozyconfig.ProviderUsageProviderConfig{
		"claude": {Enabled: true, KeychainAccess: true},
	}
	s.runtime.ApplyConsent(ctx, previous, next)
	return settingspkg.ApplyResult{}, nil
}

type usageConsentKeychain struct{ prompts chan string }

func (r usageConsentKeychain) Read(_ context.Context, _, account string, interactive bool) ([]byte, error) {
	if interactive {
		r.prompts <- account
	}
	return nil, os.ErrNotExist
}

func TestProviderUsageConsentProfile(t *testing.T) {
	for _, selection := range []struct {
		remote                    bool
		query, profileID, otherID string
	}{
		{false, "&collection_profile=work", "work-id", store.DefaultProfileID},
		{true, "&collection_profile=work", "work-id", store.DefaultProfileID},
		{false, "", store.DefaultProfileID, "work-id"},
		{true, "", store.DefaultProfileID, "work-id"},
	} {
		remote := selection.remote
		t.Run(
			fmt.Sprintf(
				"Should apply consent only for a local selected profile IT004 IT005 app_token=%t profile=%s",
				remote,
				selection.profileID,
			),
			func(t *testing.T) {
				t.Parallel()
				reader := usageConsentKeychain{prompts: make(chan string, 2)}
				catalog := &providerusage.TargetCatalog{}
				for _, id := range []string{store.DefaultProfileID, "work-id"} {
					home := t.TempDir()
					catalog.Replace(
						id,
						[]providerusage.Target{{ProfileID: id, ProviderID: "claude", ProviderName: "Claude",
							RouteFingerprint: id, Route: providerusage.ResolvedRoute{KeychainAccess: true,
								Env: []string{"HOME=" + home, "CLAUDE_CONFIG_DIR=" + home, "USER=" + id}}}},
					)
				}
				manager := providerusage.NewService(providerusage.Options{
					Resolver: catalog,
					Collectors: providerusage.Registry{
						"claude": providerusage.NewClaudeCollector(
							providerusage.WithClaudeKeychain(reader),
							providerusage.WithClaudePlatform("darwin"),
						),
					},
				})
				defer func() {
					if err := manager.Shutdown(context.Background()); err != nil {
						t.Error(err)
					}
				}()
				initial, err := manager.Refresh(
					t.Context(),
					providerusage.RefreshRequest{
						ProfileID: selection.profileID,
						Intent:    providerusage.IntentBackground,
						Wait:      15 * time.Second,
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				if initial.Targets[0].Error.Code != providerusage.ErrorCodeAuthMissing ||
					initial.Targets[0].Error.Action != string(providerusage.ActionSignIn) ||
					len(reader.prompts) != 0 {
					t.Fatal("background must report missing credentials without prompting")
				}
				before, err := manager.Envelope(t.Context(), selection.otherID)
				if err != nil {
					t.Fatal(err)
				}
				revisions, unsubscribe := manager.Subscribe(selection.profileID)
				defer unsubscribe()
				runtime := &providerUsageRuntime{Manager: manager}
				handlers := &core.BaseHandlers{
					Profiles:      usageConsentProfiles{},
					ProviderUsage: manager,
					Settings:      usageConsentSettings{runtime: runtime},
					TransportName: "http",
				}
				engine := gin.New()
				engine.PATCH("/api/settings/provider-usage", handlers.UpdateSettingsProviderUsage)
				engine.POST("/api/settings/reload", handlers.ReloadSettings)
				reload := httptest.NewRecorder()
				engine.ServeHTTP(
					reload,
					httptest.NewRequestWithContext(
						t.Context(),
						http.MethodPost,
						"/api/settings/reload?profile=work",
						http.NoBody,
					),
				)
				if reload.Code != http.StatusOK || len(reader.prompts) != 0 {
					t.Fatalf("reload granted consent: status=%d reads=%d", reload.Code, len(reader.prompts))
				}
				engine.POST("/api/provider-usage/refresh", handlers.RefreshProviderUsage)
				requestCtx := t.Context()
				if remote {
					requestCtx = core.ContextWithAppToken(requestCtx, apptoken.Token{})
				}
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, httptest.NewRequestWithContext(
					requestCtx,
					http.MethodPatch,
					"/api/settings/provider-usage?scope=user"+selection.query,
					strings.NewReader(
						`{"config":{"enabled":true,"refresh_interval":"5m","providers":{"claude":{"keychain_access":true}}}}`,
					),
				))
				if response.Code != http.StatusOK {
					t.Fatalf("PATCH: %d %s", response.Code, response.Body.String())
				}
				if remote {
					refreshResponse := httptest.NewRecorder()
					engine.ServeHTTP(
						refreshResponse,
						httptest.NewRequestWithContext(
							requestCtx,
							http.MethodPost,
							"/api/provider-usage/refresh?profile=work",
							strings.NewReader(
								`{"profile":"work","provider_ids":["claude"],"intent":"explicit","wait_ms":15000}`,
							),
						),
					)
					if refreshResponse.Code != http.StatusOK {
						t.Fatalf("refresh: %d %s", refreshResponse.Code, refreshResponse.Body.String())
					}
					if len(reader.prompts) != 0 ||
						!strings.Contains(refreshResponse.Body.String(), "auth_missing") {
						t.Fatalf("app token prompted: %s", refreshResponse.Body.String())
					}
					return
				}
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				for {
					env, err := manager.Envelope(ctx, selection.profileID)
					if err != nil {
						t.Fatal(err)
					}
					if len(env.Targets) == 1 && !env.Targets[0].Refreshing &&
						env.Targets[0].Status == providerusage.StatusSignedOut {
						break
					}
					select {
					case <-revisions:
					case <-ctx.Done():
						t.Fatal("selected profile collection did not finish")
					}
				}
				if len(reader.prompts) != 1 || <-reader.prompts != selection.profileID {
					t.Fatal("consent read another profile login")
				}
				after, err := manager.Envelope(ctx, selection.otherID)
				if err != nil {
					t.Fatal(err)
				}
				if after.Revision != before.Revision {
					t.Fatalf("unselected profile was changed: before=%d after=%d", before.Revision, after.Revision)
				}
			},
		)
	}
}

func TestProviderUsageResolverDisabledProviders(t *testing.T) {
	t.Parallel()

	for _, usageEnabled := range []bool{true, false} {
		t.Run(
			fmt.Sprintf("Should skip incomplete profile providers with usage enabled %t", usageEnabled),
			func(t *testing.T) {
				t.Parallel()
				home := testHomePaths(t)
				cfg := testConfig(t, home)
				cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
				cfg.ProviderUsage.Enabled = usageEnabled
				cfg.Providers["valid-alias"] = compozyconfig.ProviderConfig{Command: "custom-acp"}
				profileDir := filepath.Join(home.ProfilesDir, "default")
				if err := os.MkdirAll(profileDir, 0o700); err != nil {
					t.Fatal(err)
				}
				profileConfig := "[providers.ghost]\nenabled = false\n[providers.ghost-alias]\nenabled = false\nruntime_provider = \"claude\"\n"
				if err := os.WriteFile(
					filepath.Join(profileDir, "config.toml"),
					[]byte(profileConfig),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
				var logs bytes.Buffer
				resolver := &providerUsageResolver{
					cfg:    cfg,
					home:   home,
					logger: slog.New(slog.NewTextHandler(&logs, nil)),
				}
				targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
				if err != nil {
					t.Fatalf("Targets() error = %v", err)
				}
				want := compozyconfig.BuiltinProviders()
				want["valid-alias"] = cfg.Providers["valid-alias"]
				if len(targets) != len(want) {
					t.Fatalf("Targets() count = %d, want %d", len(targets), len(want))
				}
				for _, target := range targets {
					if _, ok := want[target.ProviderID]; !ok {
						t.Fatalf("unexpected target %q", target.ProviderID)
					}
					delete(want, target.ProviderID)
				}
				if !strings.Contains(logs.String(), "provider_usage.provider_unresolved") ||
					!strings.Contains(logs.String(), "provider=ghost") {
					t.Fatalf("missing unresolved provider warning: %s", logs.String())
				}
				if _, err := resolver.Targets(t.Context(), store.DefaultProfileID); err != nil {
					t.Fatal(err)
				}
				if got := strings.Count(logs.String(), "provider_usage.provider_unresolved"); got != 2 {
					t.Fatalf("warnings after repeated resolution = %d, want one per unresolved provider", got)
				}
				repaired := strings.Replace(
					profileConfig,
					"[providers.ghost]",
					"[providers.ghost]\ncommand = 'custom-acp'",
					1,
				)
				if err := os.WriteFile(filepath.Join(profileDir, "config.toml"), []byte(repaired), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := resolver.Targets(t.Context(), store.DefaultProfileID); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(
					filepath.Join(profileDir, "config.toml"),
					[]byte(profileConfig),
					0o600,
				); err != nil {
					t.Fatal(err)
				}
				if _, err := resolver.Targets(t.Context(), store.DefaultProfileID); err != nil {
					t.Fatal(err)
				}
				if got := strings.Count(logs.String(), "provider_usage.provider_unresolved"); got != 3 {
					t.Fatalf("warnings after recovery and recurrence = %d, want 3", got)
				}
				// Boot with collection disabled to avoid reading host provider credentials.
				if err := compozyconfig.ApplyProviderUsageProfile(home, "default", &cfg); err != nil {
					t.Fatal(err)
				}
				cfg.ProviderUsage.Enabled = false
				daemon := newTestDaemon(t, home, &cfg)
				t.Cleanup(func() {
					if err := daemon.Shutdown(context.Background()); err != nil {
						t.Error(err)
					}
				})
				if err := daemon.boot(t.Context()); err != nil {
					t.Fatalf("boot() error = %v", err)
				}
			},
		)
	}

	t.Run("Should resolve disabled providers to the disabled usage status per alias", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		cfg.Providers["gemini"] = compozyconfig.ProviderConfig{Enabled: new(false)}
		cfg.Providers["claude-mm2"] = compozyconfig.ProviderConfig{
			Command: "claude-agent-acp", RuntimeProvider: "claude", Enabled: new(false),
		}
		resolver := &providerUsageResolver{cfg: cfg, home: home}
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatalf("Targets() error = %v", err)
		}
		statuses := make(map[string]providerusage.Status, len(targets))
		for _, target := range targets {
			statuses[target.ProviderID] = target.Status
		}
		for _, id := range []string{"gemini", "claude-mm2"} {
			if statuses[id] != providerusage.StatusDisabled {
				t.Fatalf("target %s status = %q, want disabled", id, statuses[id])
			}
		}
		if statuses["claude"] == providerusage.StatusDisabled {
			t.Fatal("target claude disabled, want aliases independent")
		}
	})
}

func TestProviderUsageKeychainConsentRoutes(t *testing.T) {
	for _, consented := range []string{"agy", "claude"} {
		t.Run("Should route Keychain consent only to "+consented, func(t *testing.T) {
			t.Parallel()
			home := testHomePaths(t)
			cfg := testConfig(t, home)
			cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
			cfg.ProviderUsage.Providers = map[string]compozyconfig.ProviderUsageProviderConfig{
				consented: {Enabled: true, KeychainAccess: true},
			}
			resolver := &providerUsageResolver{
				cfg:        cfg,
				home:       home,
				collectors: providerusage.DefaultRegistry(providerusage.RegistryOptions{}),
			}
			targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
			if err != nil {
				t.Fatal(err)
			}
			seen := 0
			for _, target := range targets {
				if !compozyconfig.ProviderUsageKeychainProvider(target.ProviderID) {
					if target.Route.KeychainAccess {
						t.Fatalf("%s received Keychain consent", target.ProviderID)
					}
					continue
				}
				seen++
				if target.Error != nil {
					t.Fatalf("%s target error = %s", target.ProviderID, target.Error.Code)
				}
				if got, want := target.Route.KeychainAccess, target.ProviderID == consented; got != want {
					t.Fatalf("%s KeychainAccess = %t, want %t", target.ProviderID, got, want)
				}
			}
			if seen != 2 {
				t.Fatalf("Keychain provider targets = %d, want 2", seen)
			}
		})
	}
}

func TestNativeProviderProxyStatus(t *testing.T) {
	t.Parallel()
	t.Run("Should redact base_url and surface client_key_refused", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultProviderProxyConfig()
		cfg.BaseURL = "https://example.org"
		cfg.Enabled = true
		proxy := providerproxy.New(providerproxy.Options{Config: cfg})
		_, pollErr := proxy.Poll(t.Context())
		prob, ok := errors.AsType[*providerproxy.Problem](pollErr)
		if !ok || prob == nil || prob.Code != providerproxy.ProblemCodeClientKeyRefused {
			t.Fatalf(
				"Poll() error = %v, want *providerproxy.Problem(%q)",
				pollErr,
				providerproxy.ProblemCodeClientKeyRefused,
			)
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{ProviderProxy: proxy}}
		id := toolspkg.ToolIDProviderProxyStatus
		call := native.providerUsageToolBindings()[id].call
		result, err := call(
			t.Context(),
			toolspkg.Scope{},
			toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(`{}`)},
		)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(result.Structured, []byte("example.org")) ||
			bytes.Contains(result.Structured, []byte("base_url")) ||
			!bytes.Contains(result.Structured, []byte("client_key_refused")) {
			t.Fatal("unsafe or incomplete status")
		}
	})
}

// UT-018: routed providers use provider_proxy without touching direct auth, profile opt-outs stay
// isolated, and compozy__provider_usage_list / refresh expose pool + masked accounts only.
func TestProviderUsageProxyResolverAndTools(t *testing.T) {
	t.Parallel()
	t.Run("Should route proxy usage without touching direct auth and mask tool output", func(t *testing.T) {
		t.Parallel()
		upstream := proxytest.New(t)
		upstream.Set("/v1/models", proxytest.Response{
			Status: http.StatusOK,
			Body:   `{"data":[{"id":"claude-sonnet-4","owned_by":"anthropic"},{"id":"gpt-5.4","owned_by":"openai"}]}`,
		})
		upstream.Set("/v8/management/credentials", proxytest.Response{
			Status: http.StatusOK,
			Body: `{"files":[` +
				`{"provider":"claude","name":"claude-account-1","email":"alice@example.test","auth_index":"auth-idx-claude-1"},` +
				`{"provider":"codex","name":"codex-account-2","email":"bob@example.test","auth_index":"auth-idx-codex-2","id_token":{"chatgpt_account_id":"upstream-codex-2"}},` +
				`{"provider":"antigravity","name":"agy-account-3","email":"carol@example.test","auth_index":"auth-idx-agy-3"}` +
				`]}`,
		})
		codexBody, err := json.Marshal(map[string]any{
			"status_code": http.StatusOK,
			"body":        `{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":45,"limit_window_seconds":18000}}}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		upstream.Set("/v8/management/requests/api-call", proxytest.Response{
			Status: http.StatusOK,
			Body:   string(codexBody),
		})

		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		cfg.ProviderUsage.Providers = map[string]compozyconfig.ProviderUsageProviderConfig{
			"claude": {Enabled: false},
		}
		cfg.Providers["claude-work"] = compozyconfig.ProviderConfig{
			Command:         "CLAUDE_CONFIG_DIR=/tmp/work claude-agent-acp",
			RuntimeProvider: "claude",
		}

		proxy := providerproxy.New(providerproxy.Options{
			Config:    cfg.ProviderProxy,
			Providers: cfg.Providers,
			Save:      func(context.Context, compozyconfig.ProviderProxyConfig, map[string]string) error { return nil },
		})
		if _, err := proxy.Connect(t.Context(), providerproxy.ConnectRequest{
			BaseURL:       upstream.URL,
			ClientKey:     upstream.ClientKey,
			ManagementKey: upstream.ManagementKey,
		}); err != nil {
			t.Fatalf("proxy.Connect() error = %v", err)
		}

		registry := providerUsageCollectors(time.Now, proxy, cfg.ProviderUsage.RefreshInterval)
		resolver := &providerUsageResolver{
			cfg:        cfg,
			home:       home,
			collectors: registry,
			proxy:      proxy,
		}
		targets, err := resolver.Targets(t.Context(), store.DefaultProfileID)
		if err != nil {
			t.Fatalf("resolver.Targets() error = %v", err)
		}
		byID := make(map[string]providerusage.Target, len(targets))
		for _, target := range targets {
			byID[target.ProviderID] = target
		}
		if byID["codex"].CollectorID != providerusage.ProviderProxyCollectorID ||
			byID["codex"].AuthRouteFingerprint != "" || len(byID["codex"].Route.Env) != 0 {
			t.Fatalf(
				"codex target route mismatch: collector=%q has_auth_fp=%t env_len=%d",
				byID["codex"].CollectorID,
				byID["codex"].AuthRouteFingerprint != "",
				len(byID["codex"].Route.Env),
			)
		}
		if byID["claude"].Status != providerusage.StatusDisabled {
			t.Fatalf("opted-out claude status = %q, want disabled", byID["claude"].Status)
		}
		if byID["claude-work"].CollectorID != "claude" {
			t.Fatalf("alias claude-work collector = %q, want direct claude", byID["claude-work"].CollectorID)
		}

		manager := providerusage.NewService(providerusage.Options{
			Resolver:        resolver,
			Collectors:      registry,
			RefreshInterval: cfg.ProviderUsage.RefreshInterval,
		})
		t.Cleanup(func() {
			if shutdownErr := manager.Shutdown(context.Background()); shutdownErr != nil {
				t.Errorf("manager.Shutdown() error = %v", shutdownErr)
			}
		})

		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Config:        cfg,
			ProviderUsage: manager,
			ProviderProxy: proxy,
		}}
		bindings := native.providerUsageToolBindings()
		refreshOut, err := bindings[toolspkg.ToolIDProviderUsageRefresh].call(
			t.Context(),
			toolspkg.Scope{ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderUsageRefresh,
				Input:  json.RawMessage(`{"provider_ids":["codex"]}`),
			},
		)
		if err != nil {
			t.Fatalf("provider_usage_refresh error = %v", err)
		}
		listOut, err := bindings[toolspkg.ToolIDProviderUsageList].call(
			t.Context(),
			toolspkg.Scope{ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDProviderUsageList,
				Input:  json.RawMessage(`{"provider_id":"codex"}`),
			},
		)
		if err != nil {
			t.Fatalf("provider_usage_list error = %v", err)
		}

		forbiddenToolValues := []struct {
			field string
			value string
		}{
			{field: "account_email", value: "bob@example.test"},
			{field: "account_email", value: "alice@example.test"},
			{field: "client_key", value: upstream.ClientKey},
			{field: "management_key", value: upstream.ManagementKey},
		}
		for _, surface := range []struct {
			name string
			raw  []byte
		}{
			{name: "provider_usage_refresh", raw: refreshOut.Structured},
			{name: "provider_usage_list", raw: listOut.Structured},
		} {
			for _, forbidden := range forbiddenToolValues {
				if bytes.Contains(surface.raw, []byte(forbidden.value)) {
					t.Fatalf("%s structured output leaked forbidden %s", surface.name, forbidden.field)
				}
			}
		}
		var env contract.ProviderUsageEnvelope
		if err := json.Unmarshal(listOut.Structured, &env); err != nil {
			t.Fatal(err)
		}
		if len(env.Targets) != 1 || env.Targets[0].Pool == nil || len(env.Targets[0].Accounts) != 1 {
			hasPool := len(env.Targets) > 0 && env.Targets[0].Pool != nil
			accountsLen := 0
			if len(env.Targets) > 0 {
				accountsLen = len(env.Targets[0].Accounts)
			}
			t.Fatalf(
				"provider_usage_list envelope shape mismatch: targets=%d has_pool=%t accounts=%d",
				len(env.Targets),
				hasPool,
				accountsLen,
			)
		}
		if env.Targets[0].CollectorID != "" {
			t.Fatalf("collector_id = %q, want empty on canonical routed provider", env.Targets[0].CollectorID)
		}
		if env.Targets[0].Accounts[0].Label != "bo***@***.test" {
			t.Fatalf(
				"provider_usage_list account[0].label failed masked format check (present=%t)",
				env.Targets[0].Accounts[0].Label != "",
			)
		}

		adapter := newProviderUsageProxyAdapter(proxy)
		modelsSrc, ok := adapter.(providerusage.ProxyAgyModelsSource)
		if !ok {
			t.Fatal("providerUsageProxyAdapter does not implement ProxyAgyModelsSource")
		}
		agyAccounts := adapter.Accounts("agy")
		if len(agyAccounts) != 1 {
			t.Fatalf("agy proxy accounts = %d, want 1", len(agyAccounts))
		}
		agyModelsBody, err := json.Marshal(map[string]any{
			"status_code": http.StatusOK,
			"body": `{"models":{"gemini-2.5-pro":{"displayName":"Gemini 2.5 Pro",` +
				`"modelProvider":"GOOGLE","quotaInfo":{"remainingFraction":0.75}}}}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		upstream.ExpectUsage("https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels", "{}")
		upstream.Set("/v8/management/requests/api-call", proxytest.Response{
			Status: http.StatusOK,
			Body:   string(agyModelsBody),
		})
		agyResp, err := modelsSrc.ReadAgyModels(t.Context(), agyAccounts[0])
		if err != nil {
			t.Fatalf("ReadAgyModels() error = %v", err)
		}
		if agyResp.StatusCode != http.StatusOK || !bytes.Contains(agyResp.Body, []byte("gemini-2.5-pro")) {
			t.Fatalf(
				"ReadAgyModels() status = %d, has_expected_model = %t, want 200 with model",
				agyResp.StatusCode,
				bytes.Contains(agyResp.Body, []byte("gemini-2.5-pro")),
			)
		}
	})
}

func TestProviderUsageProxyStatusErrorCodes(t *testing.T) {
	t.Parallel()
	t.Run("Should emit provider_proxy error codes without leaking address or keys", func(t *testing.T) {
		t.Parallel()
		upstream := proxytest.New(t)
		home := testHomePaths(t)
		cfg := testConfig(t, home)
		cfg.ProviderUsage = compozyconfig.DefaultProviderUsageConfig()
		cfg.ProviderProxy.Enabled = true
		cfg.ProviderProxy.BaseURL = upstream.URL
		cfg.ProviderProxy.ClientKeyRef = providerproxy.ClientRef
		cfg.ProviderProxy.Providers = map[string]string{"codex": providerproxy.RouteAutomatic}

		proxy := providerproxy.New(providerproxy.Options{
			Config:    cfg.ProviderProxy,
			Providers: cfg.Providers,
			Resolve: func(_ context.Context, ref string) (string, error) {
				if ref == providerproxy.ClientRef {
					return upstream.ClientKey, nil
				}
				return "", nil
			},
			Save: func(context.Context, compozyconfig.ProviderProxyConfig, map[string]string) error { return nil },
		})
		registry := providerUsageCollectors(time.Now, proxy, cfg.ProviderUsage.RefreshInterval)
		resolver := &providerUsageResolver{cfg: cfg, home: home, collectors: registry, proxy: proxy}
		manager := providerusage.NewService(providerusage.Options{
			Resolver:        resolver,
			Collectors:      registry,
			RefreshInterval: cfg.ProviderUsage.RefreshInterval,
		})
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Errorf("manager.Shutdown() error = %v", err)
			}
		})

		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			Config:        cfg,
			ProviderUsage: manager,
			ProviderProxy: proxy,
		}}
		bindings := native.providerUsageToolBindings()
		readCodex := func(t *testing.T) contract.ProviderUsageTarget {
			t.Helper()
			if _, err := bindings[toolspkg.ToolIDProviderUsageRefresh].call(
				t.Context(),
				toolspkg.Scope{ProfileID: store.DefaultProfileID},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDProviderUsageRefresh,
					Input:  json.RawMessage(`{"provider_ids":["codex"]}`),
				},
			); err != nil {
				t.Fatalf("provider_usage_refresh error = %v", err)
			}
			out, err := bindings[toolspkg.ToolIDProviderUsageList].call(
				t.Context(),
				toolspkg.Scope{ProfileID: store.DefaultProfileID},
				toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDProviderUsageList,
					Input:  json.RawMessage(`{"provider_id":"codex"}`),
				},
			)
			if err != nil {
				t.Fatalf("provider_usage_list error = %v", err)
			}
			for _, forbidden := range []struct {
				field string
				value string
			}{
				{field: "proxy_url", value: upstream.URL},
				{field: "client_key", value: upstream.ClientKey},
				{field: "management_key", value: upstream.ManagementKey},
			} {
				if bytes.Contains(out.Structured, []byte(forbidden.value)) {
					t.Fatalf("provider_usage_list structured output leaked forbidden %s", forbidden.field)
				}
			}
			var env contract.ProviderUsageEnvelope
			if err := json.Unmarshal(out.Structured, &env); err != nil {
				t.Fatal(err)
			}
			if len(env.Targets) != 1 || env.Targets[0].Error == nil {
				hasErr := len(env.Targets) > 0 && env.Targets[0].Error != nil
				t.Fatalf(
					"provider_usage_list codex target shape mismatch: targets=%d has_error=%t",
					len(env.Targets),
					hasErr,
				)
			}
			return env.Targets[0]
		}

		// Checking takes priority over missing management key.
		checkingTarget := readCodex(t)
		if checkingTarget.Status != string(providerusage.StatusError) ||
			checkingTarget.Error.Code != string(providerusage.ErrorCodeProviderProxyChecking) ||
			checkingTarget.Error.Action != string(providerusage.ActionRetry) {
			t.Fatalf(
				"checking target status=%q code=%q action=%q, want error/provider_proxy_checking/retry",
				checkingTarget.Status,
				checkingTarget.Error.Code,
				checkingTarget.Error.Action,
			)
		}

		// Connected without management key reports provider_proxy_management_key_missing with configure action.
		if _, err := proxy.Poll(t.Context()); err != nil {
			t.Fatalf("proxy.Poll(connected without management key) error = %v", err)
		}
		missingKeyTarget := readCodex(t)
		if missingKeyTarget.Status != string(providerusage.StatusError) ||
			missingKeyTarget.Error.Code != string(providerusage.ErrorCodeProviderProxyManagementKeyMissing) ||
			missingKeyTarget.Error.Action != string(providerusage.ActionConfigure) {
			t.Fatalf(
				"missing key target status=%q code=%q action=%q, want error/provider_proxy_management_key_missing/configure",
				missingKeyTarget.Status,
				missingKeyTarget.Error.Code,
				missingKeyTarget.Error.Action,
			)
		}

		// Client key refusal takes priority over missing management key.
		upstream.Set("/v1/models", proxytest.Response{Status: http.StatusUnauthorized})
		if _, err := proxy.Poll(t.Context()); err == nil {
			t.Fatal("proxy.Poll(401) succeeded, want client_key_refused error")
		}
		refusedTarget := readCodex(t)
		if refusedTarget.Status != string(providerusage.StatusError) ||
			refusedTarget.Error.Code != string(providerusage.ErrorCodeProviderProxyClientKeyRefused) ||
			refusedTarget.Error.Action != string(providerusage.ActionConfigure) {
			t.Fatalf(
				"refused target status=%q code=%q action=%q, want error/provider_proxy_client_key_refused/configure",
				refusedTarget.Status,
				refusedTarget.Error.Code,
				refusedTarget.Error.Action,
			)
		}

		// Unreachable takes priority over missing management key and does not leak upstream.URL.
		upstream.Close()
		if _, err := proxy.Poll(t.Context()); err == nil {
			t.Fatal("proxy.Poll(after close) succeeded, want unreachable error")
		}
		unreachableTarget := readCodex(t)
		if unreachableTarget.Status != string(providerusage.StatusError) ||
			unreachableTarget.Error.Code != string(providerusage.ErrorCodeProviderProxyUnreachable) ||
			unreachableTarget.Error.Action != string(providerusage.ActionRetry) {
			t.Fatalf(
				"unreachable target status=%q code=%q action=%q, want error/provider_proxy_unreachable/retry",
				unreachableTarget.Status,
				unreachableTarget.Error.Code,
				unreachableTarget.Error.Action,
			)
		}

		// Adapter wraps upstream read errors with operation context while preserving typed problem matching.
		adapter := newProviderUsageProxyAdapter(proxy)
		_, usageErr := adapter.ReadUsage(t.Context(), providerusage.ProxyAccount{ID: "missing", Family: "codex"})
		prob, ok := errors.AsType[*providerproxy.Problem](usageErr)
		if !ok || prob.Code != providerproxy.ProblemCodeManagementKeyMissing ||
			!strings.Contains(usageErr.Error(), "provider usage proxy read usage") {
			code := ""
			if prob != nil {
				code = prob.Code
			}
			t.Fatalf(
				"adapter.ReadUsage() problem match=%t code=%q has_context=%t, want wrapped management_key_missing",
				ok,
				code,
				usageErr != nil && strings.Contains(usageErr.Error(), "provider usage proxy read usage"),
			)
		}
		modelsSrc, ok := adapter.(providerusage.ProxyAgyModelsSource)
		if !ok {
			t.Fatal("adapter does not implement ProxyAgyModelsSource")
		}
		_, modelsErr := modelsSrc.ReadAgyModels(t.Context(), providerusage.ProxyAccount{ID: "missing", Family: "agy"})
		prob, ok = errors.AsType[*providerproxy.Problem](modelsErr)
		if !ok || prob.Code != providerproxy.ProblemCodeManagementKeyMissing ||
			!strings.Contains(modelsErr.Error(), "provider usage proxy read agy models") {
			code := ""
			if prob != nil {
				code = prob.Code
			}
			t.Fatalf(
				"adapter.ReadAgyModels() problem match=%t code=%q has_context=%t, want wrapped management_key_missing",
				ok,
				code,
				modelsErr != nil && strings.Contains(modelsErr.Error(), "provider usage proxy read agy models"),
			)
		}
	})
}
