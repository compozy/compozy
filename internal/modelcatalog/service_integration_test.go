//go:build integration

package modelcatalog_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	storepkg "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	shellquote "github.com/kballard/go-shellquote"
	_ "modernc.org/sqlite"
)

// TestCatalogServiceGlobalDBIntegration verifies source replacement, account isolation, and persisted capability recovery.
func TestCatalogServiceGlobalDBIntegration(t *testing.T) {
	t.Parallel()

	t.Run("Should persist Copilot live models when ACP repeats the Auto option", func(t *testing.T) {
		t.Parallel()
		const providerID = "copilot"
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		provider := compozyconfig.BuiltinProviders()[providerID]
		provider.Command = shellquote.Join(binary, "-test.run=^TestLiveDiscoveryHelperProcess$")
		source, err := modelcatalog.NewLiveProviderSource(providerID, provider, &modelcatalog.LiveProviderSourcesConfig{
			BaseEnv:    append(os.Environ(), "COMPOZY_LIVE_DISCOVERY_HELPER=copilot-duplicate-model"),
			WorkingDir: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		store, _ := openCatalogGlobalDB(t)
		service, err := modelcatalog.NewService(store, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		execution := modelcatalog.CatalogExecutionContext{
			Scope:     modelcatalog.ExecutionScopeProfile,
			ProfileID: "copilot-discovery-test",
		}
		statuses, err := service.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID: providerID, SourceID: source.ID(), ExecutionContext: execution,
			Force: true, Now: integrationTime(0),
		})
		if err != nil {
			t.Fatalf("Refresh(copilot) error = %v", err)
		}
		if len(statuses) != 1 || statuses[0].RefreshState != modelcatalog.RefreshStateSucceeded ||
			statuses[0].RowCount != 2 {
			t.Fatalf("refresh statuses = %#v, want two persisted live models", statuses)
		}
		models, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID: providerID, SourceID: source.ID(), ExecutionContext: execution,
			View: modelcatalog.CatalogViewAll, SkipRefreshIfEmpty: true, Now: integrationTime(0),
		})
		if err != nil {
			t.Fatalf("ListModels(copilot) error = %v", err)
		}
		if got, want := integrationModelIDs(models), []string{"auto", "claude-sonnet-5"}; !slices.Equal(got, want) {
			t.Fatalf("persisted models = %v, want %v", got, want)
		}
		for _, model := range models {
			options := model.ConfigOptions
			if len(options) != 1 || options[0].ID != "model" || options[0].CurrentValueID != model.ModelID ||
				len(options[0].Values) != 2 || options[0].Values[0].ValueID != "auto" {
				t.Fatalf("persisted model options for %s = %#v", model.ModelID, options)
			}
		}
	})

	t.Run("Should discover account scoped Claude overlays through ACP subprocesses and SQLite", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		driver := acpmock.RequireDriver(t)
		fixture := acpmock.Fixture{Version: acpmock.FixtureVersion}
		for _, name := range []string{"haiku", "sonnet"} {
			fixture.Agents = append(fixture.Agents, acpmock.AgentFixture{
				Name:     name,
				Provider: "claude",
				Model:    name,
				ConfigOptions: []acpmock.SessionConfigOptionFixture{
					{
						ID:       "model",
						Name:     "Model",
						Category: "model",
						Current:  name,
						Values: []acpmock.SessionConfigOptionValueFixture{
							{Value: name, Label: map[string]string{"haiku": "Haiku 4.5", "sonnet": "Sonnet 5"}[name]},
						},
					},
				},
				Turns: []acpmock.TurnFixture{
					{
						Match: acpmock.TurnMatch{UserText: "noop"},
						Steps: []acpmock.Step{{Kind: acpmock.StepKindAssistant, Chunks: []string{"noop"}}},
					},
				},
			})
			if name == "sonnet" {
				fixture.Agents[len(fixture.Agents)-1].ConfigOptions = append(
					fixture.Agents[len(fixture.Agents)-1].ConfigOptions,
					acpmock.SessionConfigOptionFixture{
						ID:       "deliberation",
						Name:     "Effort",
						Category: "thought_level",
						Current:  "future-effort",
						Values:   []acpmock.SessionConfigOptionValueFixture{{Value: "low"}, {Value: "future-effort"}},
					},
				)
			}
		}
		data, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		fixturePath := filepath.Join(t.TempDir(), "overlay-fixture.json")
		if err := os.WriteFile(fixturePath, data, 0o600); err != nil {
			t.Fatal(err)
		}
		store, _ := openCatalogGlobalDB(t)
		var sources []modelcatalog.Source
		for _, name := range []string{"haiku", "sonnet"} {
			providerID := "claude-" + name
			provider := compozyconfig.ProviderConfig{
				RuntimeProvider: "claude", Command: acpmock.BuildCommand(driver, fixturePath, name, ""),
				Harness: compozyconfig.ProviderHarnessACP, AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			}
			source, err := modelcatalog.NewLiveProviderSource(
				providerID,
				provider,
				&modelcatalog.LiveProviderSourcesConfig{
					BaseEnv: os.Environ(), WorkingDir: t.TempDir(),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			sources = append(sources, source)
		}
		service, err := modelcatalog.NewService(
			store,
			sources,
			modelcatalog.MergeOptions{ReasoningApply: map[string]bool{"claude-haiku": true, "claude-sonnet": true}},
		)
		if err != nil {
			t.Fatal(err)
		}
		execution := modelcatalog.CatalogExecutionContext{
			Scope:     modelcatalog.ExecutionScopeProfile,
			ProfileID: "overlay-test",
		}
		for _, test := range []struct{ provider, model, transport string }{
			{"claude-haiku", "claude-haiku-4-5-20251001", "haiku"},
			{"claude-sonnet", "claude-sonnet-5", "sonnet"},
		} {
			models, err := service.ListModels(
				ctx,
				modelcatalog.ListOptions{
					ProviderID:       test.provider,
					ExecutionContext: execution,
					Now:              integrationTime(0),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if len(models) != 1 || models[0].ProviderID != test.provider || models[0].ModelID != test.model ||
				models[0].AvailabilityState != modelcatalog.AvailabilityStateAvailableLive {
				t.Fatalf("account catalog = %#v", models)
			}
			if len(models[0].TransportBindings) != 1 ||
				models[0].TransportBindings[0].TransportModelID != test.transport {
				t.Fatalf("transport bindings = %#v", models[0].TransportBindings)
			}
			// A fresh service must recover the same model-specific profile from SQLite.
			persisted, err := modelcatalog.NewService(
				store,
				sources,
				modelcatalog.MergeOptions{ReasoningApply: map[string]bool{test.provider: true}},
			)
			if err != nil {
				t.Fatal(err)
			}
			reloaded, err := persisted.ListModels(
				ctx,
				modelcatalog.ListOptions{
					ProviderID:       test.provider,
					ExecutionContext: execution,
					Now:              integrationTime(0),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if len(reloaded) != 1 || !reflect.DeepEqual(reloaded[0].ConfigOptions, models[0].ConfigOptions) {
				t.Fatalf("reloaded model options = %#v, want %#v", reloaded, models[0].ConfigOptions)
			}
			var wantEfforts []modelcatalog.ReasoningEffort
			if test.transport == "sonnet" {
				wantEfforts = []modelcatalog.ReasoningEffort{"low", "future-effort"}
			}
			if !slices.Equal(reloaded[0].ReasoningEfforts, wantEfforts) {
				t.Fatalf(
					"reloaded effort for %s = %v, want %v",
					test.provider,
					reloaded[0].ReasoningEfforts,
					wantEfforts,
				)
			}
		}
	})

	t.Run("Should transition OpenCode versions and isolate invocation partitions", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("OpenCode integration fixture requires /bin/sh")
		}

		ctx := testutil.Context(t)
		fixtureDir := writeOpenCodeNativeFixture(t)
		workDir := t.TempDir()
		homeDir := t.TempDir()
		writeOpenCodeFixtureFile(t, fixtureDir, "version", "opencode v1.18.33\n")
		writeOpenCodeFixtureFile(t, fixtureDir, "v1.txt",
			"openrouter/acme/coding-default\n"+
				`{"name":"Coding default","capabilities":{"reasoning":true,"toolcall":true},`+
				`"limit":{"context":262144},"variants":{"high":{},"low":{}}}`+"\n")
		const settledV2Payload = `{"location":{"directory":"/tmp/opencode"},"data":[
{"providerID":"opencode-go","id":"deepseek-v4.1-flash","name":"DeepSeek V4.1 Flash 1214","enabled":true,"status":"active","limit":{"context":1000000,"input":333333,"output":384000},"capabilities":{"tools":true},"variants":[{"id":"low"},{"id":"high"},{"id":"max"}]},
{"providerID":"openrouter","id":"acme/coding-default","name":"Coding default","enabled":true,"limit":{"context":300000,"input":200000,"output":64000},"capabilities":{"tools":true},"variants":[{"id":"low"},{"id":"high"}]}
]}`
		writeOpenCodeFixtureFile(t, fixtureDir, "v2_model.json", settledV2Payload)
		provider := compozyconfig.BuiltinProviders()["opencode"]
		liveSource, err := modelcatalog.NewLiveProviderSource(
			"opencode",
			provider,
			&modelcatalog.LiveProviderSourcesConfig{
				BaseEnv: []string{
					"PATH=" + filepath.Join(fixtureDir, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
					"HOME=" + homeDir,
					"OPENCODE_FIXTURE_DIR=" + fixtureDir,
					"OPENCODE_FIXTURE_LOG=" + filepath.Join(fixtureDir, "calls.log"),
				},
				WorkingDir: workDir,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		configSource := modelcatalog.NewConfigSource(map[string]compozyconfig.ProviderConfig{
			"opencode": {Models: compozyconfig.ProviderModelsConfig{
				Curated: []compozyconfig.ProviderModelConfig{{ID: "openrouter/acme/coding-default"}},
			}},
		})
		store, dbPath := openCatalogGlobalDB(t)
		service, err := modelcatalog.NewService(
			store,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{ReasoningApply: map[string]bool{"opencode": true}},
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		execution := modelcatalog.CatalogExecutionContext{
			Scope:     modelcatalog.ExecutionScopeProfile,
			ProfileID: "it-opencode-transition",
		}
		if err := service.SetDefaultExecutionContext(execution); err != nil {
			t.Fatalf("SetDefaultExecutionContext() error = %v", err)
		}
		refreshOK := func(svc *modelcatalog.CatalogService, now time.Time) {
			t.Helper()
			if _, refreshErr := svc.Refresh(ctx, modelcatalog.RefreshOptions{
				ProviderID:       "opencode",
				ExecutionContext: execution,
				Force:            true,
				Now:              now,
			}); refreshErr != nil {
				t.Fatalf("Refresh() error = %v", refreshErr)
			}
		}
		listAll := func(svc *modelcatalog.CatalogService, now time.Time) []modelcatalog.Model {
			t.Helper()
			models, listErr := svc.ListModels(ctx, modelcatalog.ListOptions{
				ProviderID:       "opencode",
				ExecutionContext: execution,
				View:             modelcatalog.CatalogViewAll,
				IncludeStale:     true,
				Now:              now,
			})
			if listErr != nil {
				t.Fatalf("ListModels() error = %v", listErr)
			}
			return models
		}
		modelByID := func(models []modelcatalog.Model, modelID string) modelcatalog.Model {
			t.Helper()
			for _, model := range models {
				if model.ModelID == modelID {
					return model
				}
			}
			t.Fatalf("models %#v missing %q", integrationModelIDs(models), modelID)
			return modelcatalog.Model{}
		}
		requireSettleCalls := func(calls []string, want []string) {
			t.Helper()
			if !slices.Equal(calls, want) {
				t.Fatalf("fixture calls = %#v, want %#v", calls, want)
			}
			for _, call := range calls {
				if call == "acp" || strings.Contains(call, "api --standalone") {
					t.Fatalf("fixture calls include removed discovery command: %#v", calls)
				}
			}
		}

		// Step 1: v1 discovery persists a curated row with lossless metadata.
		refreshOK(service, integrationTime(40))
		requireSettleCalls(openCodeFixtureCalls(t, fixtureDir), []string{"--version", "models --verbose"})
		models := listAll(service, integrationTime(40))
		if got := integrationModelIDs(models); !slices.Equal(got, []string{"openrouter/acme/coding-default"}) {
			t.Fatalf("v1 model ids = %#v", got)
		}
		v1Coding := models[0]
		if !v1Coding.Curated || v1Coding.DisplayName != "Coding default" ||
			v1Coding.ContextWindow == nil || *v1Coding.ContextWindow != 262144 ||
			v1Coding.SupportsTools == nil || !*v1Coding.SupportsTools ||
			!slices.Equal(v1Coding.ReasoningEfforts, []modelcatalog.ReasoningEffort{"low", "high"}) {
			t.Fatalf("v1 metadata lost: %#v", v1Coding)
		}

		// Step 2: in-place v2 upgrade discovers settled metadata through serve --stdio.
		writeOpenCodeFixtureFile(t, fixtureDir, "version", "opencode v2.6.7\n")
		refreshOK(service, integrationTime(41))
		calls := openCodeFixtureCalls(t, fixtureDir)
		requireSettleCalls(calls, []string{
			"--version", "models --verbose",
			"--version", "serve --stdio --port 0",
		})
		models = listAll(service, integrationTime(41))
		if got, want := integrationModelIDs(models), []string{
			"openrouter/acme/coding-default",
			"opencode-go/deepseek-v4.1-flash",
		}; !slices.Equal(got, want) {
			t.Fatalf("v2 model ids = %#v, want %#v", got, want)
		}
		deepseek := modelByID(models, "opencode-go/deepseek-v4.1-flash")
		coding := modelByID(models, "openrouter/acme/coding-default")
		if deepseek.Curated || !coding.Curated {
			t.Fatalf("curation changed across version transition: %#v", models)
		}
		if deepseek.DisplayName != "DeepSeek V4.1 Flash 1214" ||
			deepseek.ContextWindow == nil || *deepseek.ContextWindow != 1000000 ||
			deepseek.MaxInputTokens == nil || *deepseek.MaxInputTokens != 333333 ||
			deepseek.MaxOutputTokens == nil || *deepseek.MaxOutputTokens != 384000 ||
			deepseek.SupportsTools == nil || !*deepseek.SupportsTools ||
			deepseek.SupportsReasoning == nil || !*deepseek.SupportsReasoning ||
			!slices.Equal(deepseek.ReasoningEfforts, []modelcatalog.ReasoningEffort{"low", "high", "max"}) ||
			deepseek.DefaultReasoningEffort != nil ||
			deepseek.AvailabilityState != modelcatalog.AvailabilityStateAvailableLive || deepseek.Stale {
			t.Fatalf("v2 deepseek row = %#v, want clean name, complete limits/tools, and ordered efforts", deepseek)
		}
		if coding.DisplayName != "Coding default" ||
			coding.ContextWindow == nil || *coding.ContextWindow != 300000 ||
			coding.MaxInputTokens == nil || *coding.MaxInputTokens != 200000 ||
			coding.MaxOutputTokens == nil || *coding.MaxOutputTokens != 64000 ||
			coding.SupportsTools == nil || !*coding.SupportsTools ||
			!slices.Equal(coding.ReasoningEfforts, []modelcatalog.ReasoningEffort{"low", "high"}) ||
			coding.DefaultReasoningEffort != nil {
			t.Fatalf("v2 coding row = %#v, want complete live metadata and no default effort", coding)
		}
		step2LiveRows := liveRowRefreshedAt(t, dbPath)

		// A warm cached read performs no further detection.
		if _, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID:       "opencode",
			ExecutionContext: execution,
			Now:              integrationTime(42),
		}); err != nil {
			t.Fatalf("ListModels(cached) error = %v", err)
		}
		if got := len(openCodeFixtureCalls(t, fixtureDir)); got != 4 {
			t.Fatalf("cached read executed %d discovery calls, want 4", got)
		}

		// Step 3: failing v2 model request preserves prior v2 rows atomically as stale.
		writeOpenCodeFixtureFile(t, fixtureDir, "v2_fail", "500\n")
		_, refreshErr := service.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID:       "opencode",
			ExecutionContext: execution,
			Force:            true,
			Now:              integrationTime(43),
		})
		if refreshErr == nil ||
			!strings.Contains(refreshErr.Error(), "model catalog: OpenCode v2 model request failed: HTTP 500") {
			t.Fatalf("Refresh() error = %v, want v2 model request failure", refreshErr)
		}
		requireSettleCalls(openCodeFixtureCalls(t, fixtureDir), []string{
			"--version", "models --verbose",
			"--version", "serve --stdio --port 0",
			"--version", "serve --stdio --port 0",
		})
		models = listAll(service, integrationTime(43))
		wantV2IDs := []string{"openrouter/acme/coding-default", "opencode-go/deepseek-v4.1-flash"}
		if got := integrationModelIDs(models); !slices.Equal(got, wantV2IDs) {
			t.Fatalf("stale model ids = %#v, want %#v", got, wantV2IDs)
		}
		for _, model := range models {
			if !model.Stale || model.AvailabilityState != modelcatalog.AvailabilityStateAvailableStale {
				t.Fatalf("stale model = %#v, want stale availability", model)
			}
		}
		if after := liveRowRefreshedAt(t, dbPath); !reflect.DeepEqual(step2LiveRows, after) {
			t.Fatalf("stale live rows changed across failure: %#v vs %#v", step2LiveRows, after)
		}
		statuses, err := service.ListSourceStatus(ctx, modelcatalog.StatusOptions{
			ProviderID:       "opencode",
			ExecutionContext: execution,
		})
		if err != nil {
			t.Fatalf("ListSourceStatus() error = %v", err)
		}
		failed := false
		for _, status := range statuses {
			if status.SourceID != "provider_live:opencode" {
				continue
			}
			failed = status.RefreshState == modelcatalog.RefreshStateFailed &&
				status.LastSuccess.Equal(integrationTime(41))
		}
		if !failed {
			t.Fatalf("source statuses = %#v, want failed with preserved last success", statuses)
		}

		// Step 4: close/reopen keeps stale rows and curation without new detection.
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 45*time.Second)
		closeErr := store.Close(closeCtx)
		closeCancel()
		if closeErr != nil {
			t.Fatalf("Close() error = %v", closeErr)
		}
		reopened, err := globaldb.OpenGlobalDB(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if closeErr := reopened.Close(closeCtx); closeErr != nil {
				t.Errorf("GlobalDB.Close() error = %v", closeErr)
			}
		})
		reopenedService, err := modelcatalog.NewService(
			reopened,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{ReasoningApply: map[string]bool{"opencode": true}},
		)
		if err != nil {
			t.Fatalf("NewService(reopened) error = %v", err)
		}
		if err := reopenedService.SetDefaultExecutionContext(execution); err != nil {
			t.Fatalf("SetDefaultExecutionContext(reopened) error = %v", err)
		}
		reopenedModels := listAll(reopenedService, integrationTime(44))
		if got := integrationModelIDs(reopenedModels); !slices.Equal(got, wantV2IDs) {
			t.Fatalf("reopened model ids = %#v, want %#v", got, wantV2IDs)
		}
		for _, model := range reopenedModels {
			if !model.Stale || model.AvailabilityState != modelcatalog.AvailabilityStateAvailableStale {
				t.Fatalf("reopened stale model = %#v, want stale availability", model)
			}
		}
		reopenedCoding := modelByID(reopenedModels, "openrouter/acme/coding-default")
		reopenedDeepseek := modelByID(reopenedModels, "opencode-go/deepseek-v4.1-flash")
		if !reopenedCoding.Curated || reopenedDeepseek.Curated {
			t.Fatalf("reopened curation changed: %#v", reopenedModels)
		}
		requireSettleCalls(openCodeFixtureCalls(t, fixtureDir), []string{
			"--version", "models --verbose",
			"--version", "serve --stdio --port 0",
			"--version", "serve --stdio --port 0",
		})

		// Step 5: a different selector's failed discovery cannot inherit stale rows.
		oldFingerprint, err := liveSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint() error = %v", err)
		}
		nextFixture := writeOpenCodeNativeFixture(t)
		writeOpenCodeFixtureFile(t, nextFixture, "version", "opencode v2.6.7\n")
		writeOpenCodeFixtureFile(t, nextFixture, "v2_fail", "500\n")
		nextProvider := compozyconfig.ProviderConfig{
			Command: filepath.Join(nextFixture, "bin", "opencode") + " acp",
		}
		nextSource, err := modelcatalog.NewLiveProviderSource(
			"opencode",
			nextProvider,
			&modelcatalog.LiveProviderSourcesConfig{
				BaseEnv: []string{
					"PATH=" + filepath.Join(nextFixture, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
					"HOME=" + homeDir,
					"OPENCODE_FIXTURE_DIR=" + nextFixture,
					"OPENCODE_FIXTURE_LOG=" + filepath.Join(nextFixture, "calls.log"),
				},
				WorkingDir: workDir,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		nextFingerprint, err := nextSource.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint(next) error = %v", err)
		}
		if nextFingerprint == oldFingerprint {
			t.Fatal("different selectors share an execution fingerprint")
		}
		if got := len(openCodeFixtureCalls(t, nextFixture)); got != 0 {
			t.Fatalf("fingerprinting executed %d discovery calls, want none", got)
		}
		nextService, err := modelcatalog.NewService(
			reopened,
			[]modelcatalog.Source{configSource, nextSource},
			modelcatalog.MergeOptions{ReasoningApply: map[string]bool{"opencode": true}},
		)
		if err != nil {
			t.Fatalf("NewService(next) error = %v", err)
		}
		if err := nextService.SetDefaultExecutionContext(execution); err != nil {
			t.Fatalf("SetDefaultExecutionContext(next) error = %v", err)
		}
		oldContext, err := execution.WithCommandFingerprint(oldFingerprint)
		if err != nil {
			t.Fatalf("WithCommandFingerprint() error = %v", err)
		}
		statuses, refreshErr = nextService.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID:               "opencode",
			ExecutionContext:         execution,
			PreviousExecutionContext: oldContext,
			Force:                    true,
			Now:                      integrationTime(47),
		})
		if refreshErr != nil {
			t.Fatalf("Refresh(next) error = %v, want masked partial success", refreshErr)
		}
		requireSettleCalls(openCodeFixtureCalls(t, nextFixture), []string{
			"--version", "serve --stdio --port 0",
		})
		failedTransfer := false
		for _, status := range statuses {
			if status.SourceID != "provider_live:opencode" {
				continue
			}
			failedTransfer = status.RefreshState == modelcatalog.RefreshStateFailed &&
				strings.Contains(status.LastError, "model catalog: OpenCode v2 model request failed: HTTP 500")
		}
		if !failedTransfer {
			t.Fatalf("source statuses = %#v, want failed live source without stale transfer", statuses)
		}
		isolated := listAll(nextService, integrationTime(47))
		for _, model := range isolated {
			for _, ref := range model.Sources {
				if ref.SourceID == "provider_live:opencode" {
					t.Fatalf("new invocation reads transferred live rows: %#v", isolated)
				}
			}
		}
		oldService, err := modelcatalog.NewService(
			reopened,
			[]modelcatalog.Source{configSource, liveSource},
			modelcatalog.MergeOptions{ReasoningApply: map[string]bool{"opencode": true}},
		)
		if err != nil {
			t.Fatalf("NewService(old) error = %v", err)
		}
		if err := oldService.SetDefaultExecutionContext(execution); err != nil {
			t.Fatalf("SetDefaultExecutionContext(old) error = %v", err)
		}
		retained := listAll(oldService, integrationTime(47))
		retainedLiveRows := 0
		for _, model := range retained {
			for _, ref := range model.Sources {
				if ref.SourceID == "provider_live:opencode" && ref.Stale &&
					ref.RefreshedAt.Equal(integrationTime(41)) {
					retainedLiveRows++
				}
			}
		}
		if retainedLiveRows != 2 {
			t.Fatalf("old-selector retained live rows = %d, want 2: %#v", retainedLiveRows, retained)
		}

		// Step 6: malformed /api/model payload fails atomically without leaking fixture secrets.
		if err := os.Remove(filepath.Join(fixtureDir, "v2_fail")); err != nil {
			t.Fatalf("Remove(v2_fail) error = %v", err)
		}
		writeOpenCodeFixtureFile(t, fixtureDir, "v2_model.json",
			`{"data":[{"providerID":"opencode-go","id":"bad-model","settings":{"api_key":"sentinel-fixture-secret"}}]}`)
		_, refreshErr = reopenedService.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID:       "opencode",
			ExecutionContext: execution,
			Force:            true,
			Now:              integrationTime(50),
		})
		if refreshErr == nil ||
			!strings.Contains(refreshErr.Error(), "model catalog: invalid OpenCode v2 model payload") {
			t.Fatalf("Refresh(malformed) error = %v, want invalid payload failure", refreshErr)
		}
		if strings.Contains(refreshErr.Error(), "sentinel-fixture-secret") {
			t.Fatalf("Refresh(malformed) error leaks fixture secret: %v", refreshErr)
		}
		requireSettleCalls(openCodeFixtureCalls(t, fixtureDir), []string{
			"--version", "models --verbose",
			"--version", "serve --stdio --port 0",
			"--version", "serve --stdio --port 0",
			"--version", "serve --stdio --port 0",
		})
		models = listAll(reopenedService, integrationTime(50))
		if got := integrationModelIDs(models); !slices.Equal(got, wantV2IDs) {
			t.Fatalf("stale model ids after malformed payload = %#v, want %#v", got, wantV2IDs)
		}
		for _, model := range models {
			if !model.Stale || model.AvailabilityState != modelcatalog.AvailabilityStateAvailableStale {
				t.Fatalf("model after malformed payload = %#v, want stale availability", model)
			}
		}
		if after := liveRowRefreshedAt(t, dbPath); !reflect.DeepEqual(step2LiveRows, after) {
			t.Fatalf("live rows changed across malformed payload: %#v vs %#v", step2LiveRows, after)
		}
		statuses, err = reopenedService.ListSourceStatus(ctx, modelcatalog.StatusOptions{
			ProviderID:       "opencode",
			ExecutionContext: execution,
		})
		if err != nil {
			t.Fatalf("ListSourceStatus() error = %v", err)
		}
		malformedStatus := false
		for _, status := range statuses {
			if status.SourceID != "provider_live:opencode" {
				continue
			}
			malformedStatus = status.RefreshState == modelcatalog.RefreshStateFailed &&
				strings.Contains(status.LastError, "model catalog: invalid OpenCode v2 model payload") &&
				!strings.Contains(status.LastError, "sentinel-fixture-secret") &&
				status.LastSuccess.Equal(integrationTime(41))
		}
		if !malformedStatus {
			t.Fatalf("source statuses = %#v, want failed malformed payload with preserved last success", statuses)
		}

		// Step 7: restoring a valid v2 payload recovers fresh rows on forced refresh.
		writeOpenCodeFixtureFile(t, fixtureDir, "v2_model.json", settledV2Payload)
		refreshOK(reopenedService, integrationTime(51))
		requireSettleCalls(openCodeFixtureCalls(t, fixtureDir), []string{
			"--version", "models --verbose",
			"--version", "serve --stdio --port 0",
			"--version", "serve --stdio --port 0",
			"--version", "serve --stdio --port 0",
			"--version", "serve --stdio --port 0",
		})
		recovered := listAll(reopenedService, integrationTime(51))
		if got := integrationModelIDs(recovered); !slices.Equal(got, wantV2IDs) {
			t.Fatalf("recovered model ids = %#v, want %#v", got, wantV2IDs)
		}
		for _, model := range recovered {
			if model.Stale || model.AvailabilityState != modelcatalog.AvailabilityStateAvailableLive {
				t.Fatalf("recovered model = %#v, want fresh live availability", model)
			}
			sawFreshLiveSource := false
			for _, ref := range model.Sources {
				if ref.SourceID != "provider_live:opencode" {
					continue
				}
				if ref.Stale || !ref.RefreshedAt.Equal(integrationTime(51)) {
					t.Fatalf("recovered live source for %s = %#v, want fresh timestamp", model.ModelID, ref)
				}
				sawFreshLiveSource = true
			}
			if !sawFreshLiveSource {
				t.Fatalf("recovered model %s has no live source: %#v", model.ModelID, model.Sources)
			}
		}
		recoveredLiveRows := liveRowRefreshedAt(t, dbPath)
		if len(recoveredLiveRows) != len(step2LiveRows) {
			t.Fatalf("recovered live rows = %#v, want %d rows", recoveredLiveRows, len(step2LiveRows))
		}
		for modelID, refreshedAt := range recoveredLiveRows {
			previous := step2LiveRows[modelID]
			if previous == "" || refreshedAt == "" || refreshedAt == previous {
				t.Fatalf("live row %s timestamp = %q (previous %q), want updated", modelID, refreshedAt, previous)
			}
		}
		statuses, err = reopenedService.ListSourceStatus(ctx, modelcatalog.StatusOptions{
			ProviderID:       "opencode",
			ExecutionContext: execution,
		})
		if err != nil {
			t.Fatalf("ListSourceStatus(recovered) error = %v", err)
		}
		recoveredStatus := false
		for _, status := range statuses {
			if status.SourceID != "provider_live:opencode" {
				continue
			}
			recoveredStatus = status.RefreshState == modelcatalog.RefreshStateSucceeded &&
				status.RowCount == 2 &&
				!status.Stale &&
				status.LastError == "" &&
				status.LastSuccess.Equal(integrationTime(51))
		}
		if !recoveredStatus {
			t.Fatalf("source statuses = %#v, want successful recovered live source", statuses)
		}
	})

	t.Run("Should retain custom OpenCode discovery partitions without transferring stale rows", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("OpenCode integration fixture requires /bin/sh")
		}
		ctx := t.Context()
		store, _ := openCatalogGlobalDB(t)
		const providerID = "opencode-work"
		execution := modelcatalog.CatalogExecutionContext{
			Scope:       modelcatalog.ExecutionScopeWorkspace,
			ProfileID:   "custom-opencode-profile",
			WorkspaceID: "custom-opencode-workspace",
		}
		type installation struct {
			dir     string
			source  *modelcatalog.LiveProviderSource
			service *modelcatalog.CatalogService
			context modelcatalog.CatalogExecutionContext
		}
		installations := make([]installation, 3)
		workDir, homeDir := t.TempDir(), t.TempDir()
		for index := range installations {
			dir := writeOpenCodeNativeFixture(t)
			writeOpenCodeFixtureFile(t, dir, "v1.txt", fmt.Sprintf("vendor/model-%d\n", index))
			provider := compozyconfig.BuiltinProviders()["opencode"]
			provider.RuntimeProvider = "opencode"
			provider.Models.Discovery.Command = filepath.Join(dir, "bin", "opencode") + " models --verbose"
			source, err := modelcatalog.NewLiveProviderSource(
				providerID,
				provider,
				&modelcatalog.LiveProviderSourcesConfig{
					WorkingDir: workDir,
					BaseEnv: []string{
						"PATH=" + os.Getenv("PATH"), "HOME=" + homeDir,
						"OPENCODE_FIXTURE_DIR=" + dir,
						"OPENCODE_FIXTURE_LOG=" + filepath.Join(dir, "calls.log"),
					},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			service, err := modelcatalog.NewService(store, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
			if err != nil {
				t.Fatal(err)
			}
			fingerprint, err := source.CatalogExecutionFingerprint()
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := execution.WithCommandFingerprint(fingerprint)
			if err != nil {
				t.Fatal(err)
			}
			installations[index] = installation{dir: dir, source: source, service: service, context: resolved}
		}
		a, b, c := installations[0], installations[1], installations[2]
		if _, err := a.service.Refresh(ctx, modelcatalog.RefreshOptions{
			ProviderID: providerID, ExecutionContext: execution, Force: true, Now: integrationTime(50),
		}); err != nil {
			t.Fatal(err)
		}
		plan, err := b.service.NewRefreshPlan()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := plan.Refresh(ctx, b.source, modelcatalog.RefreshOptions{
			ProviderID: providerID, ExecutionContext: execution, Force: true, Now: integrationTime(51),
		}); err != nil {
			t.Fatal(err)
		}
		if err := b.service.CommitRefreshPlan(ctx, plan); err != nil {
			t.Fatal(err)
		}

		// Provider-wide refresh wraps the source and must preserve its retention policy.
		writeOpenCodeFixtureFile(t, c.dir, "v1.txt", "vendor/model-2\n{broken json")
		statuses, refreshErr := c.service.Refresh(ctx, modelcatalog.RefreshOptions{
			ExecutionContext: execution, PreviousExecutionContext: b.context,
			Force: true, Now: integrationTime(52),
		})
		if refreshErr == nil || len(statuses) != 1 || statuses[0].RowCount != 0 || !statuses[0].LastSuccess.IsZero() {
			t.Fatalf(
				"new invocation statuses = %#v, error = %v; want failure without stale transfer",
				statuses,
				refreshErr,
			)
		}
		rows, err := store.ListRows(ctx, modelcatalog.ListOptions{
			ProviderID: providerID, SourceID: c.source.ID(), ExecutionContext: c.context, IncludeStale: true,
		})
		if err != nil || len(rows) != 0 {
			t.Fatalf("new invocation rows = %#v, error = %v; want no transferred rows", rows, err)
		}

		writeOpenCodeFixtureFile(t, a.dir, "v1.txt", "vendor/model-0\n{broken json")
		statuses, refreshErr = a.service.Refresh(ctx, modelcatalog.RefreshOptions{
			ExecutionContext: execution, PreviousExecutionContext: b.context,
			Force: true, Now: integrationTime(53),
		})
		if refreshErr == nil || len(statuses) != 1 || statuses[0].RowCount != 1 || !statuses[0].Stale ||
			!statuses[0].LastSuccess.Equal(integrationTime(50)) {
			t.Fatalf(
				"returning invocation statuses = %#v, error = %v; want its own stale generation",
				statuses,
				refreshErr,
			)
		}
		models, err := a.service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID: providerID, ExecutionContext: execution, View: modelcatalog.CatalogViewAll,
			IncludeStale: true, Now: integrationTime(53),
		})
		if err != nil || len(models) != 1 || models[0].ModelID != "vendor/model-0" ||
			models[0].AvailabilityState != modelcatalog.AvailabilityStateAvailableStale ||
			!models[0].RefreshedAt.Equal(integrationTime(50)) {
			t.Fatalf("returning invocation models = %#v, error = %v; want its preserved stale row", models, err)
		}
		rows, err = store.ListRows(ctx, modelcatalog.ListOptions{
			ProviderID: providerID, SourceID: b.source.ID(), ExecutionContext: b.context, IncludeStale: true,
		})
		if err != nil || len(rows) != 1 || rows[0].ModelID != "vendor/model-1" || rows[0].Stale {
			t.Fatalf("other invocation rows = %#v, error = %v; want its unchanged fresh row", rows, err)
		}
	})

	t.Run("Should refresh and list rows by provider with global DB store", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		store, _ := openCatalogGlobalDB(t)
		source := modelcatalog.NewConfigSource(map[string]compozyconfig.ProviderConfig{
			"codex": {
				Models: compozyconfig.ProviderModelsConfig{
					Default: "manual-model",
					Curated: []compozyconfig.ProviderModelConfig{
						{ID: "gpt-5.4", DisplayName: "GPT-5.4"},
					},
				},
			},
			"claude": {
				Models: compozyconfig.ProviderModelsConfig{
					Default: "claude-sonnet-4-6",
				},
			},
		})
		service, err := modelcatalog.NewService(store, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		if _, err := service.Refresh(
			ctx,
			modelcatalog.RefreshOptions{Force: true, Now: integrationTime(0)},
		); err != nil {
			t.Fatalf("Refresh() error = %v", err)
		}
		models, err := service.ListModels(ctx, modelcatalog.ListOptions{ProviderID: "codex", Now: integrationTime(1)})
		if err != nil {
			t.Fatalf("ListModels(codex) error = %v", err)
		}
		if got, want := len(models), 1; got != want {
			t.Fatalf("len(curated models) = %d, want %d: %#v", got, want, models)
		}
		if models[0].ProviderID != "codex" || models[0].ModelID != "gpt-5.4" ||
			!models[0].ExplicitlyCurated || !models[0].Curated {
			t.Fatalf("curated models = %#v, want explicit codex/gpt-5.4", models)
		}
		allModels, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID: "codex",
			View:       modelcatalog.CatalogViewAll,
			Now:        integrationTime(1),
		})
		if err != nil {
			t.Fatalf("ListModels(codex all) error = %v", err)
		}
		if got, want := integrationModelIDs(allModels), []string{"gpt-5.4", "manual-model"}; !slices.Equal(got, want) {
			t.Fatalf("all model ids = %#v, want %#v", got, want)
		}
		if allModels[1].ExplicitlyCurated || allModels[1].Curated {
			t.Fatalf("manual default curation = %#v, want default-only outside curated view", allModels[1])
		}
		claudeModels, err := service.ListModels(ctx, modelcatalog.ListOptions{
			ProviderID: "claude",
			Now:        integrationTime(1),
		})
		if err != nil {
			t.Fatalf("ListModels(claude) error = %v", err)
		}
		if len(claudeModels) != 1 || claudeModels[0].ModelID != "claude-sonnet-4-6" ||
			!claudeModels[0].Curated || claudeModels[0].ExplicitlyCurated {
			t.Fatalf("claude fallback models = %#v, want visible default-only fallback", claudeModels)
		}
	})

	t.Run("Should not persist raw models dev upstream payload", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		store, path := openCatalogGlobalDB(t)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, err := fmt.Fprint(w, `{
				"openai": {
					"models": {
						"gpt-5.4": {
							"name": "GPT-5.4",
							"unused_raw_marker": "raw_secret_marker_should_not_persist"
						}
					}
				}
			}`)
			if err != nil {
				t.Errorf("Fprint(response) error = %v", err)
			}
		}))
		t.Cleanup(server.Close)
		enabled := true
		source, err := modelcatalog.NewModelsDevSource(nil, compozyconfig.ModelsDevSourceConfig{
			Enabled:  &enabled,
			Endpoint: server.URL,
			TTL:      "1h",
			Timeout:  "1s",
		})
		if err != nil {
			t.Fatalf("NewModelsDevSource() error = %v", err)
		}
		service, err := modelcatalog.NewService(store, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		if _, err := service.Refresh(
			ctx,
			modelcatalog.RefreshOptions{ProviderID: "codex", Force: true, Now: integrationTime(0)},
		); err != nil {
			t.Fatalf("Refresh() error = %v", err)
		}

		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatalf("sql.Open() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := db.Close(); closeErr != nil {
				t.Errorf("db.Close() error = %v", closeErr)
			}
		})
		var matches int
		if err := db.QueryRowContext(
			ctx,
			`SELECT
				(SELECT COUNT(*) FROM model_catalog_rows
				 WHERE source_id LIKE ? OR provider_id LIKE ? OR model_id LIKE ? OR display_name LIKE ? OR last_error LIKE ?)
				+
				(SELECT COUNT(*) FROM model_catalog_sources
				 WHERE source_id LIKE ? OR provider_id LIKE ? OR last_error LIKE ?)`,
			"%raw_secret_marker%",
			"%raw_secret_marker%",
			"%raw_secret_marker%",
			"%raw_secret_marker%",
			"%raw_secret_marker%",
			"%raw_secret_marker%",
			"%raw_secret_marker%",
			"%raw_secret_marker%",
		).Scan(&matches); err != nil {
			t.Fatalf("QueryRowContext(raw marker) error = %v", err)
		}
		if matches != 0 {
			t.Fatalf("raw marker persisted in %d catalog fields, want 0", matches)
		}
	})

	t.Run("Should coalesce same provider refreshes without SQLite busy failures", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		store, _ := openCatalogGlobalDB(t)
		source := newIntegrationBlockingSource(map[string][]modelcatalog.ModelRow{
			"codex": {
				integrationRow("codex", "gpt-5.4", integrationTime(20)),
			},
		})
		service, err := modelcatalog.NewService(store, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		if err := service.SetDefaultExecutionContext(modelcatalog.CatalogExecutionContext{
			Scope: modelcatalog.ExecutionScopeProfile, ProfileID: storepkg.DefaultProfileID,
		}); err != nil {
			t.Fatalf("SetDefaultExecutionContext(): %v", err)
		}

		results := make(chan error, 2)
		for range 2 {
			go func() {
				_, refreshErr := service.Refresh(ctx, modelcatalog.RefreshOptions{
					ProviderID: "codex",
					SourceID:   source.ID(),
					Force:      true,
					Now:        integrationTime(20),
				})
				results <- refreshErr
			}()
		}
		source.waitForCalls(t, 1)
		source.requireCallCountStable(t, 1, 25*time.Millisecond)
		source.release()

		for range 2 {
			if err := <-results; err != nil {
				t.Fatalf("Refresh() error = %v", err)
			}
		}
		models, err := service.ListModels(ctx, modelcatalog.ListOptions{ProviderID: "codex", Now: integrationTime(21)})
		if err != nil {
			t.Fatalf("ListModels(codex) error = %v", err)
		}
		if got, want := integrationModelKeys(models), []string{"codex/gpt-5.4"}; !slices.Equal(got, want) {
			t.Fatalf("model keys = %#v, want %#v", got, want)
		}
	})

	t.Run("Should persist concurrent cross provider refreshes without SQLite busy failures", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		store, _ := openCatalogGlobalDB(t)
		source := newIntegrationBlockingSource(map[string][]modelcatalog.ModelRow{
			"claude": {
				integrationRow("claude", "claude-sonnet-4-6", integrationTime(30)),
			},
			"codex": {
				integrationRow("codex", "gpt-5.4", integrationTime(30)),
			},
		})
		service, err := modelcatalog.NewService(store, []modelcatalog.Source{source}, modelcatalog.MergeOptions{})
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}

		if err := service.SetDefaultExecutionContext(modelcatalog.CatalogExecutionContext{
			Scope: modelcatalog.ExecutionScopeProfile, ProfileID: storepkg.DefaultProfileID,
		}); err != nil {
			t.Fatalf("SetDefaultExecutionContext(): %v", err)
		}

		results := make(chan error, 2)
		for _, providerID := range []string{"codex", "claude"} {
			go func(providerID string) {
				_, refreshErr := service.Refresh(ctx, modelcatalog.RefreshOptions{
					ProviderID: providerID,
					SourceID:   source.ID(),
					Force:      true,
					Now:        integrationTime(30),
				})
				results <- refreshErr
			}(providerID)
		}
		source.waitForCalls(t, 2)
		source.release()

		for range 2 {
			if err := <-results; err != nil {
				t.Fatalf("Refresh() error = %v", err)
			}
		}
		models, err := service.ListModels(ctx, modelcatalog.ListOptions{Now: integrationTime(31)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if got, want := integrationModelKeys(
			models,
		), []string{
			"claude/claude-sonnet-4-6",
			"codex/gpt-5.4",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("model keys = %#v, want %#v", got, want)
		}
	})
}

func openCatalogGlobalDB(t *testing.T) (*globaldb.GlobalDB, string) {
	t.Helper()

	ctx := testutil.Context(t)
	path := filepath.Join(t.TempDir(), storepkg.GlobalDatabaseName)
	store, err := globaldb.OpenGlobalDB(ctx, path)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if closeErr := store.Close(closeCtx); closeErr != nil {
			t.Errorf("GlobalDB.Close() error = %v", closeErr)
		}
	})
	return store, path
}

func integrationTime(offset int) time.Time {
	return time.Date(2026, 5, 7, 13, offset, 0, 0, time.UTC)
}

// writeOpenCodeNativeFixture creates a native placeholder whose output changes per request.
func writeOpenCodeNativeFixture(t *testing.T) string {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}
	dir := t.TempDir()
	script := `#!/bin/sh
printf '%s
' "$*" >> "${OPENCODE_FIXTURE_LOG:?missing log}"
data="${OPENCODE_FIXTURE_DIR:?missing fixture dir}"
case "$1" in
  --version) cat "$data/version";;
  models) cat "$data/v1.txt";;
  serve)
    exec "$(cat "$data/helper")" -test.run=^TestOpenCodeV2FixtureHelperProcess$ "$@"
    ;;
  *) echo "unexpected discovery command: $*" >&2; exit 1;;
esac
`
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile(opencode fixture) error = %v", err)
	}
	writeOpenCodeFixtureFile(t, dir, "helper", exe)
	return dir
}

// TestOpenCodeV2FixtureHelperProcess serves the fixture's disposable serve --stdio HTTP endpoints.
func TestOpenCodeV2FixtureHelperProcess(t *testing.T) {
	t.Run("Should serve OpenCode v2 fixture HTTP endpoints", func(t *testing.T) {
		if !slices.Contains(os.Args[1:], "serve") {
			return
		}
		fixtureDir := os.Getenv("OPENCODE_FIXTURE_DIR")
		if fixtureDir == "" {
			t.Fatal("OPENCODE_FIXTURE_DIR is required")
		}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen() error = %v", err)
		}
		expectedPassword := os.Getenv("OPENCODE_SERVER_PASSWORD")
		writeBody := func(w http.ResponseWriter, body []byte) {
			if _, err := w.Write(body); err != nil {
				fmt.Fprintf(os.Stderr, "write fixture response: %v\n", err)
			}
		}
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			username, password, ok := r.BasicAuth()
			if !ok || username != "opencode" || password != expectedPassword {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			switch r.URL.Path {
			case "/api/plugin":
				w.Header().Set("Content-Type", "application/json")
				writeBody(w, []byte(`{"data":[{"id":"fixture-plugin"}]}`))
			case "/api/model":
				if _, err := os.Stat(filepath.Join(fixtureDir, "v2_fail")); err == nil {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				body, err := os.ReadFile(filepath.Join(fixtureDir, "v2_model.json"))
				if err != nil {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				writeBody(w, body)
			default:
				http.NotFound(w, r)
			}
		})
		server := &http.Server{Handler: handler}
		go func() {
			if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				fmt.Fprintf(os.Stderr, "serve fixture: %v\n", err)
			}
		}()
		fmt.Fprintln(os.Stdout, "opencode fixture banner")
		payload, err := json.Marshal(map[string]string{"url": "http://" + listener.Addr().String()})
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		fmt.Fprintln(os.Stdout, string(payload))
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			fmt.Fprintf(os.Stderr, "drain fixture stdin: %v\n", err)
			os.Exit(2)
		}
		if err := server.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "close fixture server: %v\n", err)
		}
		os.Exit(0)
	})
}

func writeOpenCodeFixtureFile(t *testing.T, dir string, name string, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%s) error = %v", name, err)
	}
}

func openCodeFixtureCalls(t *testing.T, dir string) []string {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("ReadFile(calls.log) error = %v", err)
	}
	var calls []string
	for line := range strings.Lines(strings.TrimSpace(string(raw))) {
		calls = append(calls, strings.TrimSpace(line))
	}
	return calls
}

// liveRowRefreshedAt snapshots persisted live-row timestamps without config-source rows.
func liveRowRefreshedAt(t *testing.T, dbPath string) map[string]string {
	t.Helper()

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("db.Close() error = %v", closeErr)
		}
	}()
	rows, err := db.QueryContext(
		context.Background(),
		`SELECT model_id, refreshed_at FROM model_catalog_rows
		 WHERE source_id = 'provider_live:opencode' AND provider_id = 'opencode'
		 ORDER BY model_id`,
	)
	if err != nil {
		t.Fatalf("QueryContext() error = %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Errorf("rows.Close() error = %v", closeErr)
		}
	}()
	snapshot := make(map[string]string)
	for rows.Next() {
		var modelID, refreshedAt string
		if err := rows.Scan(&modelID, &refreshedAt); err != nil {
			t.Fatalf("Scan() error = %v", err)
		}
		snapshot[modelID] = refreshedAt
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows.Err() = %v", err)
	}
	return snapshot
}

type integrationBlockingSource struct {
	mu             sync.Mutex
	rowsByProvider map[string][]modelcatalog.ModelRow
	calls          int
	callsCh        chan int
	releaseCh      chan struct{}
	releaseOnce    sync.Once
}

func newIntegrationBlockingSource(rowsByProvider map[string][]modelcatalog.ModelRow) *integrationBlockingSource {
	return &integrationBlockingSource{
		rowsByProvider: rowsByProvider,
		callsCh:        make(chan int, 16),
		releaseCh:      make(chan struct{}),
	}
}

func (*integrationBlockingSource) CatalogExecutionFingerprint() (string, error) {
	return modelcatalog.CatalogExecutionFingerprint("integration-blocking-source"), nil
}

func (s *integrationBlockingSource) ID() string {
	return "provider_live:integration"
}

func (s *integrationBlockingSource) Kind() modelcatalog.SourceKind {
	return modelcatalog.SourceKindProviderLive
}

func (s *integrationBlockingSource) Priority() int {
	return modelcatalog.PriorityProviderLive
}

func (s *integrationBlockingSource) ProviderIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	providers := make([]string, 0, len(s.rowsByProvider))
	for providerID := range s.rowsByProvider {
		providers = append(providers, providerID)
	}
	slices.Sort(providers)
	return providers
}

func (s *integrationBlockingSource) ListModels(
	ctx context.Context,
	opts modelcatalog.ListOptions,
) ([]modelcatalog.ModelRow, error) {
	s.mu.Lock()
	s.calls++
	calls := s.calls
	s.mu.Unlock()
	select {
	case s.callsCh <- calls:
	default:
	}

	select {
	case <-s.releaseCh:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	s.mu.Lock()
	rows := cloneIntegrationRows(s.rowsByProvider[opts.ProviderID])
	s.mu.Unlock()
	return rows, nil
}

func (s *integrationBlockingSource) waitForCalls(t *testing.T, want int) {
	t.Helper()

	deadline := time.After(time.Second)
	for {
		if s.callCount() >= want {
			return
		}
		select {
		case <-s.callsCh:
		case <-deadline:
			t.Fatalf("source calls = %d, want at least %d", s.callCount(), want)
		}
	}
}

func (s *integrationBlockingSource) requireCallCountStable(
	t *testing.T,
	want int,
	duration time.Duration,
) {
	t.Helper()

	timer := time.NewTimer(duration)
	defer timer.Stop()
	for {
		select {
		case <-s.callsCh:
			if got := s.callCount(); got > want {
				t.Fatalf("source calls = %d while first refresh was blocked, want at most %d", got, want)
			}
		case <-timer.C:
			return
		}
	}
}

func (s *integrationBlockingSource) release() {
	s.releaseOnce.Do(func() {
		close(s.releaseCh)
	})
}

func (s *integrationBlockingSource) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func integrationRow(providerID string, modelID string, refreshedAt time.Time) modelcatalog.ModelRow {
	return modelcatalog.ModelRow{
		SourceID:    "provider_live:integration",
		SourceKind:  modelcatalog.SourceKindProviderLive,
		Priority:    modelcatalog.PriorityProviderLive,
		ProviderID:  providerID,
		ModelID:     modelID,
		RefreshedAt: refreshedAt,
	}
}

func cloneIntegrationRows(rows []modelcatalog.ModelRow) []modelcatalog.ModelRow {
	return append([]modelcatalog.ModelRow(nil), rows...)
}

func integrationModelKeys(models []modelcatalog.Model) []string {
	keys := make([]string, 0, len(models))
	for _, model := range models {
		keys = append(keys, model.ProviderID+"/"+model.ModelID)
	}
	return keys
}

func integrationModelIDs(models []modelcatalog.Model) []string {
	ids := make([]string, 0, len(models))
	for _, model := range models {
		ids = append(ids, model.ModelID)
	}
	return ids
}
