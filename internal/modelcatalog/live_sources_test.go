package modelcatalog

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/vault"
	shellquote "github.com/kballard/go-shellquote"
)

const (
	openCodeV2DiscoveryFixture = `{"location":{"directory":"/tmp/opencode"},"data":[
{"providerID":"openrouter","id":"acme/coding-default","modelID":"acme/coder-api-v7","canonical":"acme/canon","name":"Coding default","enabled":true,"capabilities":{"tools":false},"limit":{"context":262144,"input":200000,"output":32768},"variants":[{"id":"high"},{"id":"low"},{"id":"default"},{"id":"provider-next"},{"id":"low"}],"settings":{"api_key":"sentinel-v2-settings"},"cost":[{"per_million":1.5}],"headers":{},"body":{}},
{"providerID":"other","id":"acme/coding-default","name":"Other default","enabled":true,"status":"deprecated"},
{"providerID":"openrouter","id":"minimal-model","enabled":true,"limit":{"context":0},"variants":[]},
{"providerID":"openrouter","id":"acme/coding-default","name":"Coding default duplicate","enabled":true,"capabilities":{"tools":false},"limit":{"context":262144,"input":200000,"output":32768},"variants":[{"id":"high"},{"id":"low"},{"id":"provider-next"}]},
{"providerID":"openrouter","id":"disabled-model","name":"Disabled","enabled":false}
]}`

	openCodeSettledDiscoveryFixture = `{"location":{"directory":"/tmp/opencode"},"data":[
{"providerID":"opencode-go","id":"deepseek-v4.1-flash","name":"DeepSeek V4.1 Flash 1214","enabled":true,"status":"active","limit":{"context":1000000,"input":333333,"output":384000},"capabilities":{"tools":true},"variants":[{"id":"low"},{"id":"high"},{"id":"max"}]},
{"providerID":"opencode","id":"big-pickle","name":"Big Pickle","enabled":true},
{"providerID":"opencode","id":"disabled-model","name":"Disabled","enabled":false},
{"providerID":"opencode","id":"deprecated-model","name":"Deprecated model","enabled":true,"status":"deprecated"}
]}`
)

// TestLiveProviderSources verifies discovery at provider I/O boundaries and source-specific capability ownership.
func TestLiveProviderSources(t *testing.T) {
	t.Parallel()

	t.Run("Should map Codex OpenAI list output into provider live rows", func(t *testing.T) {
		t.Parallel()

		var sawAuth atomic.Bool
		server := liveJSONServer(t, func(r *http.Request) string {
			if got, want := r.Header.Get("Authorization"), "Bearer sk-codex-test"; got == want {
				sawAuth.Store(true)
			}
			return `{"data":[{"id":"gpt-5.4","name":"GPT-5.4","supportsReasoning":true}]}`
		})
		provider := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
		provider.Models.Discovery.Endpoint = server.URL
		source := newLiveSourceForTest(t, "codex", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin", "OPENAI_API_KEY=ambient-secret"},
			SecretResolver: mapSecretResolver{"env:OPENAI_API_KEY": "sk-codex-test"},
		})

		rows, err := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "codex", Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		row := requireSingleRow(t, rows)
		if !sawAuth.Load() {
			t.Fatal("Authorization header was not populated from bound_secret credential")
		}
		if row.ProviderID != "codex" || row.ModelID != "gpt-5.4" || row.SourceID != "provider_live:codex" {
			t.Fatalf("row identity = %#v, want codex/gpt-5.4 provider_live:codex", row)
		}
		if row.Available == nil || !*row.Available {
			t.Fatalf("Available = %v, want true", row.Available)
		}
		if row.SupportsReasoning == nil || !*row.SupportsReasoning {
			t.Fatalf("SupportsReasoning = %v, want true", row.SupportsReasoning)
		}
		if len(row.ReasoningEfforts) != 0 {
			t.Fatalf("ReasoningEfforts = %#v, want no invented levels", row.ReasoningEfforts)
		}
	})

	t.Run("Should map Claude Anthropic supported models and drop unknown reasoning levels", func(t *testing.T) {
		t.Parallel()

		server := liveJSONServer(t, func(r *http.Request) string {
			if got, want := r.Header.Get("x-api-key"), "sk-ant-test"; got != want {
				t.Fatalf("x-api-key = %q, want %q", got, want)
			}
			if got := r.Header.Get("anthropic-version"); got == "" {
				t.Fatal("anthropic-version header is empty")
			}
			return `{"data":[{` +
				`"id":"claude-sonnet-4-6",` +
				`"displayName":"Claude Sonnet 4.6",` +
				`"supportsEffort":true,` +
				`"supportedEffortLevels":["low","max","xhigh"]` +
				`}]}`
		})
		provider := boundSecretProvider("ANTHROPIC_API_KEY", "env:ANTHROPIC_API_KEY")
		provider.Models.Discovery.Endpoint = server.URL
		source := newLiveSourceForTest(t, "claude", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{"env:ANTHROPIC_API_KEY": "sk-ant-test"},
		})

		rows, err := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "claude", Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		row := requireSingleRow(t, rows)
		if row.DisplayName != "Claude Sonnet 4.6" {
			t.Fatalf("DisplayName = %q, want Claude Sonnet 4.6", row.DisplayName)
		}
		if !slices.Equal(
			row.ReasoningEfforts,
			[]ReasoningEffort{ReasoningEffortLow, ReasoningEffortMax, ReasoningEffortXHigh},
		) {
			t.Fatalf("ReasoningEfforts = %#v, want low/max/xhigh", row.ReasoningEfforts)
		}
	})

	t.Run("Should retain exact Claude versions and discover only their own advertised effort", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.BuiltinProviders()["claude"]
		provider.Command = "claude-acp"
		provider.AuthMode = compozyconfig.ProviderAuthModeNone
		modelOption := acp.SessionConfigOption{ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
			CurrentValueID: "claude-fable-5-1[1m]", Values: []acp.SessionConfigOptionValue{
				{Value: "claude-fable-5-1[1m]", Label: "Fable 5.1"},
				{Value: "claude-fable-5-1", Label: "Fable 5.1"},
				{Value: "claude-fable-5", Label: "Fable 5"},
				{Value: "custom-deployment", Label: "Fable 5.1"},
			}}
		effort := acp.SessionConfigOption{
			ID:             "deliberation",
			Category:       "thought_level",
			Kind:           acp.SessionConfigOptionKindSelect,
			CurrentValueID: "high",
			Values: []acp.SessionConfigOptionValue{
				{Value: "default"},
				{Value: "low"},
				{Value: "high"},
				{Value: "future-effort"},
			},
		}
		probe := &fakeACPModelProbe{
			options: []acp.SessionConfigOption{modelOption},
			models: map[string][]acp.SessionConfigOption{
				"claude-fable-5-1": {modelOption, effort},
				"claude-fable-5-1[1m]": {modelOption, {ID: "effort", Kind: acp.SessionConfigOptionKindSelect,
					CurrentValueID: "max", Values: []acp.SessionConfigOptionValue{{Value: "max"}}}},
				"claude-fable-5":    {modelOption},
				"custom-deployment": {{ID: "mode", Category: "mode"}, {ID: "effort", ReadOnly: true}},
			},
		}
		source := newLiveSourceForTest(
			t,
			"claude",
			provider,
			&LiveProviderSourcesConfig{BaseEnv: []string{"PATH=/bin"}, ACPProbe: probe},
		)
		rows, err := source.ListModels(t.Context(), ListOptions{ProviderID: "claude", Now: testTime(0)})
		if err != nil {
			t.Fatal(err)
		}
		latest := requireModelRow(t, rows, "claude-fable-5-1")
		assertClaudeTransportBinding(t, latest, "claude-fable-5-1[1m]")
		preferred, ok := PreferredTransportBinding(latest.TransportBindings)
		if !ok || preferred.TransportModelID != "claude-fable-5-1" {
			t.Fatalf("preferred binding = %#v", preferred)
		}
		for _, binding := range latest.TransportBindings {
			if len(binding.ConfigOptions) != 2 {
				t.Fatalf("lost inspected options: %#v", binding)
			}
			if binding.TransportModelID == "claude-fable-5-1[1m]" && binding.ConfigOptions[1].CurrentValueID != "max" {
				t.Fatalf("sibling profile replaced: %#v", binding)
			}
		}
		if !slices.Equal(latest.ReasoningEfforts, []ReasoningEffort{"low", "high", "future-effort"}) ||
			latest.DefaultReasoningEffort == nil || *latest.DefaultReasoningEffort != "high" {
			t.Fatalf("latest profile = %#v", latest)
		}
		older := requireModelRow(t, rows, "claude-fable-5")
		if len(older.ReasoningEfforts) != 0 {
			t.Fatalf("leaked effort = %#v", older)
		}
		assertClaudeTransportBinding(t, requireModelRow(t, rows, "custom-deployment"), "custom-deployment")
		custom := requireModelRow(t, rows, "custom-deployment")
		if custom.TransportBindings[0].ConfigOptions == nil || len(custom.TransportBindings[0].ConfigOptions) != 0 {
			t.Fatalf("inspected empty snapshot lost: %#v", custom.TransportBindings)
		}
		// An advertised provider default must not inherit a static explicit effort.
		for i := range rows {
			if rows[i].ModelID == latest.ModelID {
				rows[i].DefaultReasoningEffort = nil
			}
		}
		rows = append(
			rows,
			ModelRow{
				ProviderID: "claude",
				ModelID:    latest.ModelID,
				SourceKind: SourceKindBuiltin,
				Priority:   PriorityBuiltin,
				DefaultReasoningEffort: new(
					ReasoningEffort("low"),
				),
			},
			ModelRow{
				ProviderID:        "claude",
				ModelID:           older.ModelID,
				SourceKind:        SourceKindBuiltin,
				Priority:          PriorityBuiltin,
				SupportsReasoning: new(true),
				ReasoningEfforts:  []ReasoningEffort{"max"},
			},
		)
		merged := MergeRows(rows, MergeOptions{ReasoningApply: map[string]bool{"claude": true}})
		for _, model := range merged {
			if model.ModelID == latest.ModelID && model.DefaultReasoningEffort != nil {
				t.Fatalf("provider default replaced by seed: %#v", model)
			}
			if model.ModelID == older.ModelID &&
				(len(model.ReasoningEfforts) != 0 || model.SupportsReasoning == nil || !*model.SupportsReasoning) {
				t.Fatalf("observed absence must override seed levels without denying reasoning: %#v", model)
			}
		}
	})

	t.Run("Should preserve Claude logical model ids and provider transport bindings", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.BuiltinProviders()["claude"]
		provider.Command = "claude-acp"
		provider.AuthMode = compozyconfig.ProviderAuthModeNone
		probe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID:       "model",
			Category: "model",
			Kind:     acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{
				{Value: "default", Label: "Default"},
				{Value: "sonnet", Label: "Sonnet 5"},
				{Value: "opus[1m]", Label: "Opus 5 1M"},
				{Value: "haiku", Label: "Haiku 4.5"},
				{Value: "claude-future-6", Label: "Claude Future 6"},
			},
		}}}
		source := newLiveSourceForTest(t, "claude", provider, &LiveProviderSourcesConfig{
			BaseEnv:  []string{"PATH=/bin"},
			ACPProbe: probe,
		})

		rows, err := source.ListModels(testutil.Context(t), ListOptions{
			ProviderID: "claude",
			Now:        testTime(0),
		})
		if err != nil {
			t.Fatalf("ListModels(Claude ACP) error = %v", err)
		}
		if got, want := rowModelIDs(rows), []string{
			"claude-future-6",
			"claude-haiku-4-5-20251001",
			"claude-opus-5",
			"claude-sonnet-5",
			"default",
		}; !slices.Equal(got, want) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		sonnet := requireModelRow(t, rows, "claude-sonnet-5")
		if sonnet.DisplayName != "Sonnet 5" {
			t.Fatalf("Claude Sonnet display name = %q, want canonical seed label", sonnet.DisplayName)
		}
		assertClaudeTransportBinding(t, requireModelRow(t, rows, "default"), "default")
		assertClaudeTransportBinding(t, sonnet, "sonnet")

		opus := requireModelRow(t, rows, "claude-opus-5")
		if opus.DisplayName != "Opus 5 1M" {
			t.Fatalf("Claude Opus display name = %q, want live label", opus.DisplayName)
		}
		assertClaudeTransportBinding(t, opus, "opus[1m]")
		future := requireModelRow(t, rows, "claude-future-6")
		assertClaudeTransportBinding(t, future, "claude-future-6")
	})

	t.Run("Should curate newly shipped Claude aliases under their advertised release ids", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.BuiltinProviders()["claude"]
		provider.Command = "claude-acp"
		provider.AuthMode = compozyconfig.ProviderAuthModeNone
		// Option list captured from claude-agent-acp after Opus 5.5 / Sonnet 5.5 / Fable 5.1
		// shipped: current models are advertised only as version aliases.
		probe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID:       "model",
			Category: "model",
			Kind:     acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{
				{Value: "default", Label: "Default (recommended)"},
				{Value: "opus", Label: "Opus 5.5"},
				{Value: "custom-deployment", Label: "Fable 5.1"},
				{Value: "fable", Label: "Fable 5.1"},
				{Value: "sonnet", Label: "Sonnet 5.5"},
				{Value: "haiku", Label: "Haiku 4.5"},
				{Value: "claude-sonnet-5", Label: "Sonnet 5"},
				{Value: "claude-opus-5", Label: "Opus 5"},
				{Value: "claude-fable-5", Label: "Fable 5"},
				{Value: "claude-opus-4-8", Label: "Opus 4.8"},
			},
		}}}
		source := newLiveSourceForTest(t, "claude", provider, &LiveProviderSourcesConfig{
			BaseEnv:  []string{"PATH=/bin"},
			ACPProbe: probe,
		})
		store := newMemoryStore()
		service := newTestService(t, store, []Source{NewBuiltinSource(), source})
		if _, err := service.Refresh(
			testutil.Context(t),
			RefreshOptions{ProviderID: "claude", Force: true, Now: testTime(0)},
		); err != nil {
			t.Fatalf("Refresh(claude) error = %v", err)
		}
		models, err := service.ListModels(testutil.Context(t), ListOptions{
			ProviderID: "claude",
			View:       CatalogViewCurated,
			Now:        testTime(1),
		})
		if err != nil {
			t.Fatalf("ListModels(curated claude) error = %v", err)
		}
		featured := make([]string, 0, len(models))
		curated := make(map[string]Model, len(models))
		for _, model := range models {
			curated[model.ModelID] = model
			if model.Featured {
				featured = append(featured, model.ModelID)
			}
		}
		slices.Sort(featured)
		if want := []string{
			"claude-fable-5-1", "claude-haiku-4-5-20251001", "claude-opus-5-5", "claude-sonnet-5-5",
		}; !slices.Equal(featured, want) {
			t.Fatalf("featured curated models = %#v, want provider aliases %#v", featured, want)
		}
		for _, pinned := range []string{"claude-opus-5", "claude-sonnet-5", "claude-fable-5", "claude-opus-4-8", "custom-deployment"} {
			if model, ok := curated[pinned]; !ok || model.Featured {
				t.Fatalf("pinned release %q = %#v (curated %v), want curated and not featured", pinned, model, ok)
			}
		}
		if _, ok := curated["default"]; ok {
			t.Fatal("provider default pointer was curated as a model")
		}
		if got := curated["claude-opus-5-5"].DisplayName; got != "Opus 5.5" {
			t.Fatalf("claude-opus-5-5 display name = %q, want live label", got)
		}
		if !strings.HasPrefix(models[0].ModelID, "claude-") || !models[0].Featured {
			t.Fatalf("first curated model = %#v, want a featured provider alias", models[0])
		}
		rows, err := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "claude", Now: testTime(2)})
		if err != nil {
			t.Fatalf("ListModels(Claude ACP) error = %v", err)
		}
		assertClaudeTransportBinding(t, requireModelRow(t, rows, "claude-opus-5-5"), "opus")
		assertClaudeTransportBinding(t, requireModelRow(t, rows, "claude-sonnet-5-5"), "sonnet")
		assertClaudeTransportBinding(t, requireModelRow(t, rows, "claude-fable-5-1"), "fable")
	})

	t.Run("Should publish advertised Claude models with unknown reasoning when option probes fail", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.BuiltinProviders()["claude"]
		provider.Command = "claude-acp"
		provider.AuthMode = compozyconfig.ProviderAuthModeNone
		probe := &fakeACPModelProbe{
			options: []acp.SessionConfigOption{{
				ID:       "model",
				Category: "model",
				Kind:     acp.SessionConfigOptionKindSelect,
				Values: []acp.SessionConfigOptionValue{
					{Value: "opus", Label: "Opus 5.5"},
					{Value: "claude-sonnet-5", Label: "Sonnet 5"},
					{Value: "claude-fable-5-1[1m]", Label: "Fable 5.1 1M"},
				},
			}},
			models: map[string][]acp.SessionConfigOption{"opus": {{
				ID:             "effort",
				Category:       "thought_level",
				Kind:           acp.SessionConfigOptionKindSelect,
				CurrentValueID: "high",
				Values:         []acp.SessionConfigOptionValue{{Value: "low"}, {Value: "high"}},
			}}},
			modelErrors: map[string]error{
				"claude-sonnet-5":      context.DeadlineExceeded,
				"claude-fable-5-1[1m]": errors.New("Couldn't confirm model with the API"),
			},
		}
		source := newLiveSourceForTest(t, "claude", provider, &LiveProviderSourcesConfig{
			BaseEnv:  []string{"PATH=/bin"},
			ACPProbe: probe,
		})
		// The builtin source seeds claude-sonnet-5 with static effort levels.
		service := newTestService(t, newMemoryStore(), []Source{NewBuiltinSource(), source})
		service.UpdateMergeOptions(MergeOptions{ReasoningApply: map[string]bool{"claude": true}})
		if _, err := service.Refresh(
			testutil.Context(t),
			RefreshOptions{ProviderID: "claude", Force: true, Now: testTime(0)},
		); err != nil {
			t.Fatalf("Refresh(claude) error = %v, want advertised rows despite failed probes", err)
		}
		models, err := service.ListModels(testutil.Context(t), ListOptions{
			ProviderID: "claude",
			View:       CatalogViewAll,
			Now:        testTime(1),
		})
		if err != nil {
			t.Fatalf("ListModels(claude) error = %v", err)
		}
		byID := make(map[string]Model, len(models))
		for _, model := range models {
			byID[model.ModelID] = model
		}
		opus := byID["claude-opus-5-5"]
		if !opus.ReasoningKnown || !slices.Equal(opus.ReasoningEfforts, []ReasoningEffort{"low", "high"}) {
			t.Fatalf("probed model = %#v, want observed low/high efforts", opus)
		}
		for _, modelID := range []string{"claude-sonnet-5", "claude-fable-5-1"} {
			model, ok := byID[modelID]
			if !ok || model.Stale || model.Available == nil || !*model.Available {
				t.Fatalf("unprobed model %q = %#v (listed %v), want fresh and available", modelID, model, ok)
			}
			if model.ReasoningKnown || len(model.ReasoningEfforts) != 0 || model.DefaultReasoningEffort != nil {
				t.Fatalf(
					"unprobed model %q reasoning = known %v efforts %#v default %v, want unknown without seed levels",
					modelID, model.ReasoningKnown, model.ReasoningEfforts, model.DefaultReasoningEffort,
				)
			}
			if !strings.Contains(model.LastError, "model options unavailable") {
				t.Fatalf("unprobed model %q LastError = %q, want probe failure provenance", modelID, model.LastError)
			}
		}
	})

	t.Run(
		"Should record unavailable Claude runtime when native CLI auth cannot satisfy HTTP discovery",
		func(t *testing.T) {
			t.Parallel()

			store := newMemoryStore()
			source := newLiveSourceForTest(t, "claude", compozyconfig.ProviderConfig{}, &LiveProviderSourcesConfig{
				BaseEnv: []string{"PATH=/bin", "ANTHROPIC_API_KEY=ambient-secret"},
			})
			service := newTestService(t, store, []Source{source})

			statuses, err := service.Refresh(
				testutil.Context(t),
				RefreshOptions{ProviderID: "claude", Force: true, Now: testTime(0)},
			)
			if !errors.Is(err, ErrAllSourcesFailed) {
				t.Fatalf("Refresh() error = %v, want ErrAllSourcesFailed", err)
			}
			status := requireStatus(t, statuses, "provider_live:claude")
			if status.RefreshState != RefreshStateFailed {
				t.Fatalf("RefreshState = %q, want failed", status.RefreshState)
			}
			if strings.Contains(status.LastError, "ambient-secret") {
				t.Fatalf("LastError = %q, want no ambient secret", status.LastError)
			}
		},
	)

	t.Run("Should preserve OpenRouter and Vercel provider model ids", func(t *testing.T) {
		t.Parallel()

		openRouterServer := liveJSONServer(t, func(r *http.Request) string {
			if got, want := r.Header.Get("Authorization"), "Bearer sk-router"; got != want {
				t.Fatalf("OpenRouter Authorization = %q, want %q", got, want)
			}
			return `{"data":[{"id":"anthropic/claude-sonnet-4-6","name":"Claude via OpenRouter"}]}`
		})
		openRouter := boundSecretProvider("OPENROUTER_API_KEY", "env:OPENROUTER_API_KEY")
		openRouter.Models.Discovery.Endpoint = openRouterServer.URL
		routerRows, err := newLiveSourceForTest(t, "openrouter", openRouter, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{"env:OPENROUTER_API_KEY": "sk-router"},
		}).ListModels(testutil.Context(t), ListOptions{ProviderID: "openrouter", Now: testTime(0)})
		if err != nil {
			t.Fatalf("OpenRouter ListModels() error = %v", err)
		}
		if got, want := requireSingleRow(t, routerRows).ModelID, "anthropic/claude-sonnet-4-6"; got != want {
			t.Fatalf("OpenRouter ModelID = %q, want %q", got, want)
		}

		vercelServer := liveJSONServer(t, func(_ *http.Request) string {
			return `{"data":[{` +
				`"id":"openai/gpt-5.4",` +
				`"name":"GPT-5.4",` +
				`"context_window":1000000,` +
				`"max_tokens":32000,` +
				`"pricing":{"input":"0.000001","output":0.000002}` +
				`}]}`
		})
		vercel := compozyconfig.ProviderConfig{}
		vercel.Models.Discovery.Endpoint = vercelServer.URL
		vercelRows, err := newLiveSourceForTest(t, "vercel-ai-gateway", vercel, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		}).ListModels(testutil.Context(t), ListOptions{ProviderID: "vercel-ai-gateway", Now: testTime(0)})
		if err != nil {
			t.Fatalf("Vercel ListModels() error = %v", err)
		}
		vercelRow := requireSingleRow(t, vercelRows)
		if vercelRow.ModelID != "openai/gpt-5.4" {
			t.Fatalf("Vercel ModelID = %q, want openai/gpt-5.4", vercelRow.ModelID)
		}
		if vercelRow.ContextWindow == nil || *vercelRow.ContextWindow != 1000000 {
			t.Fatalf("ContextWindow = %v, want 1000000", vercelRow.ContextWindow)
		}
		if vercelRow.CostInputPerMillion == nil || *vercelRow.CostInputPerMillion != 1 {
			t.Fatalf("CostInputPerMillion = %v, want 1", vercelRow.CostInputPerMillion)
		}
	})

	t.Run("Should parse Gemini model envelope fields", func(t *testing.T) {
		t.Parallel()

		server := liveJSONServer(t, func(r *http.Request) string {
			if got, want := r.Header.Get("x-goog-api-key"), "gemini-key"; got != want {
				t.Fatalf("x-goog-api-key = %q, want %q", got, want)
			}
			return `{"models":[{` +
				`"name":"models/gemini-3.1-pro",` +
				`"displayName":"Gemini 3.1 Pro",` +
				`"inputTokenLimit":1000000,` +
				`"outputTokenLimit":65536,` +
				`"supportedGenerationMethods":["generateContent"]` +
				`}]}`
		})
		provider := boundSecretProvider("GEMINI_API_KEY", "env:GEMINI_API_KEY")
		provider.Models.Discovery.Endpoint = server.URL
		rows, err := newLiveSourceForTest(t, "gemini", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{"env:GEMINI_API_KEY": "gemini-key"},
		}).ListModels(testutil.Context(t), ListOptions{ProviderID: "gemini", Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		row := requireSingleRow(t, rows)
		if row.ModelID != "gemini-3.1-pro" {
			t.Fatalf("ModelID = %q, want gemini-3.1-pro", row.ModelID)
		}
		if row.MaxInputTokens == nil || *row.MaxInputTokens != 1000000 {
			t.Fatalf("MaxInputTokens = %v, want 1000000", row.MaxInputTokens)
		}
		if row.SupportsTools == nil || !*row.SupportsTools {
			t.Fatalf("SupportsTools = %v, want true from generateContent capability", row.SupportsTools)
		}
	})

	t.Run("Should parse Ollama HTTP tags", func(t *testing.T) {
		t.Parallel()

		server := liveJSONServer(t, func(_ *http.Request) string {
			return `{"models":[{"name":"llama3:latest","model":"llama3:latest"}]}`
		})
		provider := compozyconfig.ProviderConfig{}
		provider.Models.Discovery.Endpoint = server.URL
		rows, err := newLiveSourceForTest(t, "ollama", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		}).ListModels(testutil.Context(t), ListOptions{ProviderID: "ollama", Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if got, want := requireSingleRow(t, rows).ModelID, "llama3:latest"; got != want {
			t.Fatalf("ModelID = %q, want %q", got, want)
		}
	})

	t.Run("Should classify blocked discovery as permanent and preflight it without probing", func(t *testing.T) {
		t.Parallel()

		var requests atomic.Int32
		server := liveJSONServer(t, func(_ *http.Request) string {
			requests.Add(1)
			return `{"data":[]}`
		})
		openRouter := boundSecretProvider("OPENROUTER_API_KEY", "env:OPENROUTER_API_KEY")
		openRouter.Models.Discovery.Endpoint = server.URL
		missingSecret := newLiveSourceForTest(t, "openrouter", openRouter, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{},
		})
		_, err := missingSecret.ListModels(testutil.Context(t), ListOptions{ProviderID: "openrouter", Now: testTime(0)})
		if !IsPermanentSourceFailure(err) {
			t.Fatalf("missing secret ListModels() error = %v, want permanent failure", err)
		}
		if err := missingSecret.DiscoveryPreflight(testutil.Context(t)); !errors.Is(err, vault.ErrMissingSecret) {
			t.Fatalf("missing secret DiscoveryPreflight() error = %v, want vault.ErrMissingSecret", err)
		}
		withSecret := newLiveSourceForTest(t, "openrouter", openRouter, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{"env:OPENROUTER_API_KEY": "sk-router"},
		})
		if err := withSecret.DiscoveryPreflight(testutil.Context(t)); err != nil {
			t.Fatalf("bound secret DiscoveryPreflight() error = %v, want nil", err)
		}
		if got := requests.Load(); got != 0 {
			t.Fatalf("discovery requests during preflight = %d, want 0", got)
		}

		unconfigured := newLiveSourceForTest(t, "pi", compozyconfig.ProviderConfig{}, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		})
		_, err = unconfigured.ListModels(testutil.Context(t), ListOptions{ProviderID: "pi", Now: testTime(0)})
		if !IsPermanentSourceFailure(err) || !strings.Contains(err.Error(), "no configured model discovery path") {
			t.Fatalf("unconfigured ListModels() error = %v, want permanent missing discovery path", err)
		}
		if err := unconfigured.DiscoveryPreflight(testutil.Context(t)); !IsPermanentSourceFailure(err) {
			t.Fatalf("unconfigured DiscoveryPreflight() error = %v, want permanent failure", err)
		}

		if runtime.GOOS == "windows" {
			return
		}
		binDir := t.TempDir()
		executor := &fakeDiscoveryExecutor{}
		commandProvider := compozyconfig.ProviderConfig{}
		commandProvider.Models.Discovery.Command = "compozy-discovery-fixture --json"
		missingBinary := newLiveSourceForTest(t, "ollama", commandProvider, &LiveProviderSourcesConfig{
			BaseEnv:         []string{"PATH=" + binDir},
			CommandExecutor: executor,
		})
		err = missingBinary.DiscoveryPreflight(testutil.Context(t))
		if !errors.Is(err, exec.ErrNotFound) || !IsPermanentSourceFailure(err) {
			t.Fatalf("missing binary DiscoveryPreflight() error = %v, want permanent exec.ErrNotFound", err)
		}
		if err := os.WriteFile(
			filepath.Join(binDir, "compozy-discovery-fixture"),
			[]byte("#!/bin/sh\n"),
			0o755,
		); err != nil {
			t.Fatalf("WriteFile(discovery fixture) error = %v", err)
		}
		if err := missingBinary.DiscoveryPreflight(testutil.Context(t)); err != nil {
			t.Fatalf("installed binary DiscoveryPreflight() error = %v, want nil", err)
		}
		if got := len(executor.requests); got != 0 {
			t.Fatalf("discovery commands during preflight = %d, want 0", got)
		}
	})

	t.Run("Should preflight the native CLI that ACP discovery resolves without probing", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("executable fixtures require Unix semantics")
		}
		install := func(t *testing.T, dir string, name string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatalf("WriteFile(%s fixture) error = %v", name, err)
			}
		}

		// Claude bridges through the npx launcher, which also needs the native CLI.
		claudeBin := t.TempDir()
		install(t, claudeBin, "npx")
		acpProbe := &fakeACPModelProbe{}
		claude := newLiveSourceForTest(t, "claude", compozyconfig.ProviderConfig{
			Command: "npx -y @agentclientprotocol/claude-agent-acp@latest",
		}, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=" + claudeBin, "HOME=" + t.TempDir()}, ACPProbe: acpProbe,
		})
		err := claude.DiscoveryPreflight(testutil.Context(t))
		if !errors.Is(err, exec.ErrNotFound) || !IsPermanentSourceFailure(err) {
			t.Fatalf("missing claude DiscoveryPreflight() error = %v, want permanent exec.ErrNotFound", err)
		}
		_, listErr := claude.ListModels(testutil.Context(t), ListOptions{ProviderID: "claude", Now: testTime(0)})
		if listErr == nil || listErr.Error() != err.Error() {
			t.Fatalf("ListModels() error = %v, want the preflight cause %v", listErr, err)
		}
		install(t, claudeBin, "claude")
		if err := claude.DiscoveryPreflight(testutil.Context(t)); err != nil {
			t.Fatalf("installed claude DiscoveryPreflight() error = %v, want nil", err)
		}

		// Native Codex discovery runs the CLI directly, so the unused npx launcher is not required.
		codexBin := t.TempDir()
		codexProbe := &recordingCodexProbe{}
		codex := newLiveSourceForTest(t, "codex", compozyconfig.BuiltinProviders()["codex"], &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=" + codexBin, "HOME=" + t.TempDir()}, CodexProbe: codexProbe,
		})
		err = codex.DiscoveryPreflight(testutil.Context(t))
		if !errors.Is(err, exec.ErrNotFound) || !IsPermanentSourceFailure(err) {
			t.Fatalf("missing codex DiscoveryPreflight() error = %v, want permanent exec.ErrNotFound", err)
		}
		install(t, codexBin, "codex")
		if err := codex.DiscoveryPreflight(testutil.Context(t)); err != nil {
			t.Fatalf("installed codex DiscoveryPreflight() error = %v, want nil without npx", err)
		}

		if got := len(acpProbe.requests); got != 0 {
			t.Fatalf("ACP probes = %d, want 0", got)
		}
		if got := codexProbe.calls.Load(); got != 0 {
			t.Fatalf("Codex probes = %d, want 0", got)
		}
	})

	t.Run("Should send only the credential that the profile resolves", func(t *testing.T) {
		t.Parallel()

		var authorizations []string
		server := liveJSONServer(t, func(r *http.Request) string {
			authorizations = append(authorizations, r.Header.Get("Authorization"))
			return `{"data":[{"id":"fixture-model"}]}`
		})
		provider := boundSecretProvider("OPENROUTER_API_KEY", "vault:providers/openrouter/api_key")
		provider.Models.Discovery.Endpoint = server.URL
		configured := newLiveSourceForTest(t, "openrouter", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{
				"vault:providers/openrouter/api_key":                    "user-key",
				"vault:profiles/marketing/providers/openrouter/api_key": "marketing-key",
				"vault:profiles/research/providers/openrouter/api_key":  "research-key",
			},
			CredentialSlots: profileSlotResolver{
				"profile-marketing": "vault:profiles/marketing/providers/openrouter/api_key",
				"profile-research":  "vault:profiles/research/providers/openrouter/api_key",
				"profile-sales":     "vault:providers/openrouter/api_key",
			},
		})
		// A configuration reload clones the source, and the clone keeps the credentials of each profile.
		source, _, err := configured.CloneWithProvider(provider)
		if err != nil {
			t.Fatal(err)
		}
		discover := func(profileID string) error {
			_, err := source.ListModels(testutil.Context(t), ListOptions{
				ProviderID: "openrouter", Now: testTime(0),
				ExecutionContext: CatalogExecutionContext{Scope: ExecutionScopeProfile, ProfileID: profileID},
			})
			return err
		}
		for _, profileID := range []string{"profile-marketing", "profile-research", "profile-sales"} {
			if err := discover(profileID); err != nil {
				t.Fatalf("ListModels(%s) error = %v", profileID, err)
			}
		}
		want := []string{"Bearer marketing-key", "Bearer research-key", "Bearer user-key"}
		if !slices.Equal(authorizations, want) {
			t.Fatalf("Authorization headers = %v, want %v", authorizations, want)
		}

		discoveryErr := discover("profile-missing")
		if !errors.Is(discoveryErr, errProfileFixtureMissing) || !IsPermanentSourceFailure(discoveryErr) {
			t.Fatalf("ListModels(missing profile) error = %v, want a permanent profile failure", discoveryErr)
		}
		if !slices.Equal(authorizations, want) {
			t.Fatalf("Authorization headers = %v, want no request for a missing profile", authorizations)
		}
		held := SourceStatus{LastError: RedactString(discoveryErr.Error())}
		if !held.HeldCauseUnchanged(source.ProfileDiscoveryPreflight(testutil.Context(t), "profile-missing")) {
			t.Fatal("HeldCauseUnchanged(missing profile) = false, want the source parked")
		}
		if err := source.ProfileDiscoveryPreflight(testutil.Context(t), "profile-marketing"); err != nil {
			t.Fatalf("ProfileDiscoveryPreflight(marketing) error = %v, want nil", err)
		}
	})

	t.Run("Should recover HTTP discovery at the next transient backoff", func(t *testing.T) {
		t.Parallel()

		var healthy atomic.Bool
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			if !healthy.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if _, err := fmt.Fprint(w, `{"data":[{"id":"gpt-fixture"}]}`); err != nil {
				t.Errorf("Fprint(response) error = %v", err)
			}
		}))
		t.Cleanup(server.Close)
		provider := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
		provider.Models.Discovery.Endpoint = server.URL
		source := newLiveSourceForTest(t, "openai", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"}, SecretResolver: mapSecretResolver{"env:OPENAI_API_KEY": "fixture-token"},
		})
		service := newTestService(t, newMemoryStore(), []Source{source})
		opts := RefreshOptions{ProviderID: "openai", SourceID: source.ID(), Now: testTime(0)}
		statuses, err := service.Refresh(testutil.Context(t), opts)
		if !errors.Is(err, ErrAllSourcesFailed) {
			t.Fatalf("Refresh(HTTP 503) error = %v, want ErrAllSourcesFailed", err)
		}
		failed := requireStatus(t, statuses, source.ID())
		if failed.PermanentFailureHeld() || !failed.NextRefresh.Equal(opts.Now.Add(source.TTL())) {
			t.Fatalf("failed status = %#v, want transient retry at TTL", failed)
		}
		healthy.Store(true)
		opts.Now = failed.NextRefresh.Add(-time.Second)
		if _, err := service.Refresh(testutil.Context(t), opts); err != nil {
			t.Fatalf("Refresh(inside backoff) error = %v", err)
		}
		if got := requests.Load(); got != 1 {
			t.Fatalf("HTTP requests during backoff = %d, want 1", got)
		}
		opts.Now = failed.NextRefresh
		statuses, err = service.Refresh(testutil.Context(t), opts)
		if err != nil {
			t.Fatalf("Refresh(recovered HTTP) error = %v", err)
		}
		if got := requireStatus(
			t,
			statuses,
			source.ID(),
		); got.RefreshState != RefreshStateSucceeded ||
			got.RowCount != 1 {
			t.Fatalf("recovered status = %#v, want one successful model row", got)
		}
		if got := requests.Load(); got != 2 {
			t.Fatalf("HTTP requests after recovery = %d, want 2", got)
		}
	})

	t.Run("Should retry an older live failure immediately after verified login", func(t *testing.T) {
		t.Parallel()

		probe := &fakeACPModelProbe{err: errors.New("ACP session/new failed: sign-in required")}
		source := newLiveSourceForTest(t, liveSourcesAgyKey, compozyconfig.BuiltinProviders()[liveSourcesAgyKey],
			&LiveProviderSourcesConfig{BaseEnv: []string{"PATH=/bin"}, ACPProbe: probe})
		service := newTestService(t, newMemoryStore(), []Source{source})
		opts := RefreshOptions{ProviderID: liveSourcesAgyKey, SourceID: source.ID(), Now: testTime(0)}
		statuses, err := service.Refresh(t.Context(), opts)
		if !errors.Is(err, ErrAllSourcesFailed) {
			t.Fatalf("Refresh(signed out) error = %v, want failed discovery", err)
		}
		failed := requireStatus(t, statuses, source.ID())
		opts.Now = failed.LastRefresh.Add(time.Second)
		if !failed.NextRefresh.After(opts.Now) {
			t.Fatalf("failed status = %#v, want active backoff", failed)
		}
		probe.err = nil
		probe.options = []acp.SessionConfigOption{{
			ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
			CurrentValueID: "gemini-fixture", Values: []acp.SessionConfigOptionValue{{Value: "gemini-fixture"}},
		}}
		if statuses, err := service.Refresh(t.Context(), opts); err != nil ||
			requireStatus(t, statuses, source.ID()).RefreshState != RefreshStateFailed {
			t.Fatalf("Refresh(during backoff) = %#v, %v, want prior failure", statuses, err)
		}
		opts.RetryFailedBefore = opts.Now
		statuses, err = service.Refresh(t.Context(), opts)
		if err != nil {
			t.Fatalf("Refresh(after login) error = %v", err)
		}
		if status := requireStatus(t, statuses, source.ID()); status.RefreshState != RefreshStateSucceeded ||
			status.RowCount != 1 {
			t.Fatalf("status after login = %#v, want successful discovery with one live model", status)
		}
		probe.err = errors.New("discovery should keep the successful snapshot")
		if _, err := service.Refresh(t.Context(), opts); err != nil {
			t.Fatalf("repeated login notification reran healthy discovery: %v", err)
		}
	})

	t.Run("Should name the provider in the ACP discovery sign-in hint", func(t *testing.T) {
		t.Parallel()
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		probe := SessionACPModelProbe{}
		_, err = probe.InspectModels(t.Context(), ACPModelProbeRequest{
			ProviderID: liveSourcesAgyKey,
			Command:    shellquote.Join(binary, "-test.run=^TestLiveDiscoveryHelperProcess$"),
			Cwd:        t.TempDir(),
			Env:        append(os.Environ(), "COMPOZY_LIVE_DISCOVERY_HELPER=auth-required"),
		})
		if err == nil || !strings.Contains(err.Error(), "compozy provider auth login agy") ||
			strings.Contains(err.Error(), "compozy-model-catalog") {
			t.Fatalf("InspectModels() error = %v, want real provider in its login hint", err)
		}
	})

	t.Run("Should wait for a deferred OpenCode ACP model catalog", func(t *testing.T) {
		t.Parallel()
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		probe := SessionACPModelProbe{}
		inspection, err := probe.InspectModels(testutil.Context(t), ACPModelProbeRequest{
			ProviderID: "opencode",
			Command:    shellquote.Join(binary, "-test.run=^TestLiveDiscoveryHelperProcess$"),
			Cwd:        t.TempDir(),
			Env:        append(os.Environ(), "COMPOZY_LIVE_DISCOVERY_HELPER=deferred-acp-catalog"),
		})
		if err != nil {
			t.Fatalf("InspectModels() error = %v", err)
		}
		model, ok := acp.ModelConfigOption(inspection.Options)
		if !ok {
			t.Fatalf("inspection options missing model option: %#v", inspection.Options)
		}
		values := make([]string, 0, len(model.Values))
		for _, value := range model.Values {
			values = append(values, value.Value)
		}
		if !slices.Equal(values, []string{"new-model", "other-model", "catalog-late-model"}) {
			t.Fatalf("inspected model values = %v, want the deferred catalog", values)
		}
		if _, ok := inspection.Models["catalog-late-model"]; !ok {
			t.Fatalf("deferred model options missing: %v", inspection.Models)
		}
		if err := inspection.ModelErrors["catalog-late-model"]; err != nil {
			t.Fatalf("ModelErrors[catalog-late-model] = %v, want none", err)
		}
	})

	t.Run("Should keep a missing command failure identical between preflight and real execution", func(t *testing.T) {
		t.Parallel()
		provider := compozyconfig.ProviderConfig{}
		provider.Models.Discovery.Command = filepath.Join(t.TempDir(), "missing-discovery") + " --json"
		source := newLiveSourceForTest(
			t,
			"ollama",
			provider,
			&LiveProviderSourcesConfig{BaseEnv: []string{"PATH=/bin"}},
		)
		preflightErr := source.DiscoveryPreflight(testutil.Context(t))
		if !errors.Is(preflightErr, exec.ErrNotFound) {
			t.Fatalf("DiscoveryPreflight() error = %v, want exec.ErrNotFound", preflightErr)
		}
		_, discoveryErr := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "ollama", Now: testTime(0)})
		if !errors.Is(discoveryErr, exec.ErrNotFound) || !IsPermanentSourceFailure(discoveryErr) {
			t.Fatalf("ListModels() error = %v, want permanent exec.ErrNotFound", discoveryErr)
		}
		service := newTestService(t, newMemoryStore(), []Source{source})
		statuses, err := service.Refresh(testutil.Context(t), RefreshOptions{
			ProviderID: "ollama", SourceID: source.ID(), Now: testTime(0),
		})
		if !errors.Is(err, ErrAllSourcesFailed) {
			t.Fatalf("Refresh() error = %v, want ErrAllSourcesFailed", err)
		}
		status := requireStatus(t, statuses, source.ID())
		if !status.PermanentFailureHeld() || !status.HeldCauseUnchanged(preflightErr) {
			t.Fatalf("status = %#v, want the unchanged real launch failure held by preflight", status)
		}
	})

	t.Run("Should back off a launch failure when the executable itself exists", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("requires a script interpreter fixture")
		}
		root := t.TempDir()
		command := filepath.Join(root, "discovery")
		if err := os.WriteFile(
			command,
			[]byte("#!"+filepath.Join(root, "missing-interpreter")+"\n"),
			0o755,
		); err != nil {
			t.Fatal(err)
		}
		provider := compozyconfig.ProviderConfig{}
		provider.Models.Discovery.Command = command
		source := newLiveSourceForTest(
			t,
			"ollama",
			provider,
			&LiveProviderSourcesConfig{BaseEnv: []string{"PATH=/bin"}},
		)
		if err := source.DiscoveryPreflight(testutil.Context(t)); err != nil {
			t.Fatalf("DiscoveryPreflight() error = %v, want existing executable", err)
		}
		_, err := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "ollama", Now: testTime(0)})
		if err == nil || !errors.Is(err, fs.ErrNotExist) || IsPermanentSourceFailure(err) {
			t.Fatalf("ListModels() error = %v, want transient missing-interpreter launch failure", err)
		}
		service := newTestService(t, newMemoryStore(), []Source{source})
		statuses, err := service.Refresh(testutil.Context(t), RefreshOptions{
			ProviderID: "ollama", SourceID: source.ID(), Now: testTime(0),
		})
		if !errors.Is(err, ErrAllSourcesFailed) {
			t.Fatalf("Refresh() error = %v, want ErrAllSourcesFailed", err)
		}
		if status := requireStatus(t, statuses, source.ID()); status.PermanentFailureHeld() ||
			!status.NextRefresh.Equal(testTime(0).Add(source.TTL())) {
			t.Fatalf("launch failure status = %#v, want transient backoff instead of a permanent hold", status)
		}
	})

	t.Run("Should park invalid discovery timeouts until configuration changes", func(t *testing.T) {
		t.Parallel()
		for _, timeout := range []string{"invalid", "0s", "-1s"} {
			t.Run("Should reject "+timeout, func(t *testing.T) {
				t.Parallel()
				provider := compozyconfig.BuiltinProviders()["codex"]
				provider.Models.Discovery.Timeout = timeout
				source := newLiveSourceForTest(t, "codex", provider, &LiveProviderSourcesConfig{})
				_, err := source.ListModels(t.Context(), ListOptions{ProviderID: "codex", Now: testTime(0)})
				if !IsPermanentSourceFailure(err) {
					t.Fatalf("ListModels() = %v, want permanent failure", err)
				}
				if err := source.DiscoveryPreflight(t.Context()); !IsPermanentSourceFailure(err) {
					t.Fatalf("preflight = %v", err)
				}
			})
		}
	})

	t.Run("Should classify permanent and transient discovery failures", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name      string
			err       error
			permanent bool
		}{
			{name: "HTTP 503", err: errors.New(`model catalog: live discovery for "opencode" returned HTTP 503`)},
			{name: "exit with 503 output", err: errors.New("exit status 1: HTTP 503 Service Unavailable")},
			{name: "timeout", err: fmt.Errorf("live discovery timed out: %w", context.DeadlineExceeded)},
			{name: "process crash", err: errors.New("signal: killed")},
			{name: "connection refused", err: errors.New("dial tcp 127.0.0.1:11434: connect: connection refused")},
			{name: "HTTP 403", err: errors.New(`model catalog: live discovery for "openai" returned HTTP 403`)},
			{name: "generic permission denied", err: errors.New("exit status 1: permission denied")},
			{
				name: "filesystem permission denied",
				err: fmt.Errorf("model catalog: read discovery cache: %w", &fs.PathError{
					Op: "open", Path: "/tmp/compozy-discovery-cache", Err: fs.ErrPermission,
				}),
			},
			{
				name:      "login required",
				err:       fmt.Errorf("exit status 1: %s", "Error: Authentication required. Run 'agent login' first."),
				permanent: true,
			},
			{
				name:      "executable not on PATH",
				err:       fmt.Errorf(`acp: start agent "compozy-model-catalog" subprocess: %w`, exec.ErrNotFound),
				permanent: true,
			},
			{
				name: "absolute executable missing",
				err: fmt.Errorf("acp: start: %w", &os.PathError{
					Op: "fork/exec", Path: filepath.Join(t.TempDir(), "missing-acp"), Err: os.ErrNotExist,
				}),
				permanent: true,
			},
		} {
			t.Run("Should classify "+tc.name, func(t *testing.T) {
				t.Parallel()
				if got := IsPermanentSourceFailure(tc.err); got != tc.permanent {
					t.Fatalf("IsPermanentSourceFailure(%s) = %t, want %t", tc.name, got, tc.permanent)
				}
			})
		}
	})

	t.Run("Should aggregate Cursor CLI aliases into logical models", func(t *testing.T) {
		t.Parallel()

		fixture, err := os.ReadFile("testdata/cursor-agent-models.txt")
		if err != nil {
			t.Fatalf("ReadFile(Cursor models fixture) error = %v", err)
		}
		executor := &fakeDiscoveryExecutor{result: DiscoveryCommandResult{Stdout: string(fixture)}}
		provider := compozyconfig.ProviderConfig{HomePolicy: compozyconfig.ProviderHomePolicyOperator}
		source := newLiveSourceForTest(t, "cursor", provider, &LiveProviderSourcesConfig{
			BaseEnv:         []string{"PATH=/bin", "HOME=/Users/operator"},
			CommandExecutor: executor,
		})

		rows, err := source.ListModels(testutil.Context(t), ListOptions{
			ProviderID: "cursor",
			Now:        testTime(0),
		})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if got, want := rowModelIDs(rows), []string{
			"claude-opus-5",
			"composer-2.5",
			"grok-4.5",
			"grok-4.6",
		}; !slices.Equal(got, want) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		if rows[0].DisplayName != "Claude Opus 5 1M" || rows[1].DisplayName != "Composer 2.5" ||
			rows[2].DisplayName != "Cursor Grok 4.5" || rows[3].DisplayName != "Cursor Grok 4.6" {
			t.Fatalf("display names = %#v, want logical model labels", []string{
				rows[0].DisplayName,
				rows[1].DisplayName,
				rows[2].DisplayName,
				rows[3].DisplayName,
			})
		}
		opus := rows[0]
		if opus.SupportsReasoning == nil || !*opus.SupportsReasoning {
			t.Fatalf("Opus 5 SupportsReasoning = %v, want true", opus.SupportsReasoning)
		}
		if !slices.Equal(opus.ReasoningEfforts, []ReasoningEffort{
			ReasoningEffortLow,
			ReasoningEffortMedium,
			ReasoningEffortHigh,
			ReasoningEffortXHigh,
			ReasoningEffortMax,
		}) {
			t.Fatalf("Opus 5 ReasoningEfforts = %#v, want all fixture efforts", opus.ReasoningEfforts)
		}
		if opus.DefaultReasoningEffort == nil || *opus.DefaultReasoningEffort != ReasoningEffortHigh {
			t.Fatalf("Opus 5 DefaultReasoningEffort = %v, want high", opus.DefaultReasoningEffort)
		}
		if len(opus.ConfigOptions) != 1 || opus.ConfigOptions[0].ID != "thinking" ||
			opus.ConfigOptions[0].Kind != ModelOptionKindBoolean ||
			opus.ConfigOptions[0].CurrentBool == nil || *opus.ConfigOptions[0].CurrentBool {
			t.Fatalf("Opus 5 ConfigOptions = %#v, want thinking=false", opus.ConfigOptions)
		}
		assertCursorBinding(t, opus, "claude-opus-5-thinking-high-fast", ReasoningEffortHigh, true, new(true))
		assertCursorBinding(t, opus, "claude-opus-5-low", ReasoningEffortLow, false, new(false))
		if got, want := len(opus.TransportBindings), 16; got != want {
			t.Fatalf("Opus 5 transport bindings = %d, want %d", got, want)
		}

		grok45 := rows[2]
		if grok45.SupportsReasoning == nil || !*grok45.SupportsReasoning ||
			!slices.Equal(grok45.ReasoningEfforts, []ReasoningEffort{
				ReasoningEffortLow,
				ReasoningEffortMedium,
				ReasoningEffortHigh,
			}) {
			t.Fatalf("Grok 4.5 reasoning profile = %#v, want low/medium/high", grok45)
		}
		assertCursorBinding(t, grok45, "cursor-grok-4.5-high-fast", ReasoningEffortHigh, true, nil)
		if got, want := len(grok45.TransportBindings), 6; got != want {
			t.Fatalf("Grok 4.5 transport bindings = %d, want %d", got, want)
		}

		grok46 := rows[3]
		if grok46.SupportsReasoning == nil || !*grok46.SupportsReasoning ||
			!slices.Equal(grok46.ReasoningEfforts, []ReasoningEffort{
				ReasoningEffortLow,
				ReasoningEffortMedium,
				ReasoningEffortHigh,
				ReasoningEffortXHigh,
			}) {
			t.Fatalf("Grok 4.6 reasoning profile = %#v, want low/medium/high/xhigh", grok46.ReasoningEfforts)
		}
		if grok46.DefaultReasoningEffort == nil || *grok46.DefaultReasoningEffort != ReasoningEffortHigh {
			t.Fatalf("Grok 4.6 DefaultReasoningEffort = %v, want high", grok46.DefaultReasoningEffort)
		}
		assertCursorBinding(t, grok46, "cursor-grok-4.6-xhigh-fast", ReasoningEffortXHigh, true, nil)
		if got, want := len(grok46.TransportBindings), 8; got != want {
			t.Fatalf("Grok 4.6 transport bindings = %d, want %d", got, want)
		}
		// Launch-argument providers apply effort through the discovered transport binding.
		projected := MergeRows(rows, MergeOptions{})
		for _, model := range projected {
			if model.ModelID == "grok-4.6" {
				requireReasoningProfile(t, model, true, grok46.ReasoningEfforts, ReasoningEffortHigh)
			}
		}

		if !source.BootstrapOnList() {
			t.Fatal("BootstrapOnList() = false, want true")
		}
		req := executor.singleRequest(t)
		if req.Command != "cursor-agent" || !slices.Equal(req.Args, []string{"models"}) {
			t.Fatalf("command = %q %v, want cursor-agent models", req.Command, req.Args)
		}
		if got := envValue(req.Env, "HOME"); got != "/Users/operator" {
			t.Fatalf("HOME = %q, want operator home", got)
		}
	})

	t.Run("Should resolve a missing Cursor effort default from supported bindings", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name   string
			output string
			want   ReasoningEffort
		}{
			{name: "Should choose the lowest supported effort independent of alias order", output: "gemini-3.8-flash-high - Gemini Flash High\ngemini-3.8-flash-low - Gemini Flash Low", want: ReasoningEffortLow},
			{name: "Should preserve the provider-marked default", output: "gemini-3.8-flash-high - Gemini Flash\ngemini-3.8-flash-low - Gemini Flash Low", want: ReasoningEffortHigh},
			{name: "Should preserve a bare provider-default binding", output: "gemini-3.8-flash - Gemini Flash\ngemini-3.8-flash-low - Gemini Flash Low", want: ""},
			{name: "Should preserve a bare Fast binding beside effort-specific normal bindings", output: "gemini-3.8-flash-high - Gemini Flash High\ngemini-3.8-flash-fast - Gemini Flash Fast", want: ""},
			{name: "Should ignore lower effort fast and thinking variants", output: "gemini-3.8-flash-high - Gemini Flash High\ngemini-3.8-flash-low-fast - Gemini Flash Low Fast\ngemini-3.8-flash-low-thinking - Gemini Flash Low Thinking", want: ReasoningEffortHigh},
			{name: "Should resolve fast-only models from their supported effort", output: "gemini-3.8-flash-high-fast - Gemini Flash High Fast\ngemini-3.8-flash-low-fast - Gemini Flash Low Fast", want: ReasoningEffortLow},
			{name: "Should resolve thinking-only models from their supported effort", output: "gemini-3.8-flash-high-thinking - Gemini Flash High Thinking\ngemini-3.8-flash-low-thinking - Gemini Flash Low Thinking", want: ReasoningEffortLow},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				rows, err := parseCursorModelRows("cursor", tc.output, testTime(0))
				if err != nil {
					t.Fatal(err)
				}
				models := MergeRows(rows, MergeOptions{})
				if len(models) != 1 {
					t.Fatalf("models = %#v, want one logical model", models)
				}
				got := models[0].DefaultReasoningEffort
				if tc.want == "" {
					if got != nil {
						t.Fatalf("default = %q, want provider default", *got)
					}
				} else if got == nil || *got != tc.want {
					t.Fatalf("default = %v, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("Should use the resolved native Claude executable for ACP discovery", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("executable symlink fixture requires Unix semantics")
		}

		binDir := t.TempDir()
		testExecutable, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable() error = %v", err)
		}
		claudeExecutable := filepath.Join(binDir, "claude")
		if err := os.Symlink(testExecutable, claudeExecutable); err != nil {
			t.Fatalf("Symlink(claude executable) error = %v", err)
		}
		probe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID: "model", Kind: acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{{Value: "claude-fable-5", Label: "Claude Fable 5"}},
		}}}
		provider := compozyconfig.ProviderConfig{
			Command: "npx -y @agentclientprotocol/claude-agent-acp@latest",
		}
		source := newLiveSourceForTest(t, "claude", provider, &LiveProviderSourcesConfig{
			BaseEnv:  []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
			ACPProbe: probe,
		})

		rows, err := source.ListModels(testutil.Context(t), ListOptions{
			ProviderID: "claude",
			Now:        testTime(0),
		})
		if err != nil {
			t.Fatalf("ListModels(Claude ACP) error = %v", err)
		}
		if got := requireSingleRow(t, rows).ModelID; got != "claude-fable-5" {
			t.Fatalf("ModelID = %q, want claude-fable-5", got)
		}
		req := probe.singleRequest(t)
		if req.Command != provider.Command {
			t.Fatalf("ACP discovery command = %q, want %q", req.Command, provider.Command)
		}
		if got := envValue(req.Env, "CLAUDE_CODE_EXECUTABLE"); got != claudeExecutable {
			t.Fatalf("CLAUDE_CODE_EXECUTABLE = %q, want %q", got, claudeExecutable)
		}
	})

	t.Run("Should reject a configured Cursor discovery endpoint", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.ProviderConfig{}
		provider.Models.Discovery.Endpoint = "https://models.example.test/cursor"
		source := newLiveSourceForTest(t, "cursor", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		})

		_, err := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "cursor", Now: testTime(0)})
		assertModelCatalogErrorContains(t, err, "requires a model discovery command")
	})

	t.Run("Should parse OpenCode model command output and apply effective env home policy", func(t *testing.T) {
		t.Parallel()

		executor := &fakeDiscoveryExecutor{}
		executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
			if slices.Equal(req.Args, []string{"--version"}) {
				return DiscoveryCommandResult{Stdout: "opencode v1.18.33\n"}, nil
			}
			return DiscoveryCommandResult{Stdout: "anthropic/claude-sonnet-4-6\nopenai/gpt-5.4\n"}, nil
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		provider := compozyconfig.BuiltinProviders()["opencode"]
		provider.EnvPolicy = compozyconfig.ProviderEnvPolicyIsolated
		provider.HomePolicy = compozyconfig.ProviderHomePolicyIsolated
		source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
			HomePaths:       homePaths,
			BaseEnv:         openCodeFixtureEnv(t, "OPENAI_API_KEY=ambient-secret"),
			CommandExecutor: executor,
		})

		rows, err := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "opencode", Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if got, want := rowModelIDs(
			rows,
		), []string{
			"anthropic/claude-sonnet-4-6",
			"openai/gpt-5.4",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		reqs := executor.allRequests(t)
		if len(reqs) != 2 {
			t.Fatalf("len(requests) = %d, want version then listing", len(reqs))
		}
		if !slices.Equal(reqs[0].Args, []string{"--version"}) {
			t.Fatalf("version args = %#v, want [--version]", reqs[0].Args)
		}
		if !slices.Equal(reqs[1].Args, []string{"models", "--verbose"}) {
			t.Fatalf("listing args = %#v, want [models --verbose]", reqs[1].Args)
		}
		for _, req := range reqs {
			if req.Command != reqs[0].Command || !filepath.IsAbs(req.Command) {
				t.Fatalf("request command = %#v, want shared absolute invocation", req.Command)
			}
			if req.Dir != source.workingDir {
				t.Fatalf("request dir = %q, want %q", req.Dir, source.workingDir)
			}
			if !slices.Equal(req.Env, reqs[0].Env) {
				t.Fatalf("request env differs between version and listing stages")
			}
		}
		req := reqs[1]
		if envValue(req.Env, "OPENAI_API_KEY") != "" {
			t.Fatalf("OPENAI_API_KEY = %q, want filtered", envValue(req.Env, "OPENAI_API_KEY"))
		}
		if got, want := envValue(req.Env, "HOME"), homePaths.HomeDir+"/providers/opencode"; got != want {
			t.Fatalf("HOME = %q, want %q", got, want)
		}
		if got := envValue(req.Env, "OPENCODE_CONFIG_DIR"); got == "" {
			t.Fatal("OPENCODE_CONFIG_DIR is empty, want isolated OpenCode config dir")
		}
	})

	t.Run("Should apply authored env assignments to both OpenCode discovery stages", func(t *testing.T) {
		t.Parallel()

		executor := &fakeDiscoveryExecutor{}
		executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
			if slices.Equal(req.Args, []string{"--version"}) {
				return DiscoveryCommandResult{Stdout: "opencode v1.18.33\n"}, nil
			}
			return DiscoveryCommandResult{Stdout: "anthropic/claude-sonnet-4-6\n"}, nil
		}
		provider := compozyconfig.BuiltinProviders()["opencode"]
		provider.Command = "OPENCODE_PRIVATE_MARKER=marker opencode acp"
		provider.CommandIsBuiltin = false
		source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
			BaseEnv:         openCodeFixtureEnv(t),
			CommandExecutor: executor,
		})
		rows, err := source.ListModels(testutil.Context(t), ListOptions{ProviderID: "opencode", Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if got, want := rowModelIDs(rows), []string{"anthropic/claude-sonnet-4-6"}; !slices.Equal(got, want) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		reqs := executor.allRequests(t)
		if len(reqs) != 2 {
			t.Fatalf("len(requests) = %d, want version then listing", len(reqs))
		}
		for index, req := range reqs {
			if got := envValue(req.Env, "OPENCODE_PRIVATE_MARKER"); got != "marker" {
				t.Fatalf("requests[%d] OPENCODE_PRIVATE_MARKER = %q, want authored assignment applied", index, got)
			}
		}
	})

	t.Run("Should preserve OpenCode verbose capabilities and advertised custom variants", func(t *testing.T) {
		t.Parallel()
		executor := &fakeDiscoveryExecutor{}
		executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
			if slices.Equal(req.Args, []string{"--version"}) {
				return DiscoveryCommandResult{Stdout: "opencode v1.18.33\n"}, nil
			}
			return DiscoveryCommandResult{Stdout: `openrouter/x-ai/grok-4.6
{"name":"Grok 4.6","capabilities":{"reasoning":true},"variants":{"low":{},"medium":{},"high":{},"xhigh":{},"provider-next":{}}}
opencode/provider-managed
{"capabilities":{"reasoning":true},"variants":{}}
`}, nil
		}
		source := newLiveSourceForTest(
			t,
			"opencode",
			compozyconfig.BuiltinProviders()["opencode"],
			&LiveProviderSourcesConfig{BaseEnv: openCodeFixtureEnv(t), CommandExecutor: executor},
		)
		rows, err := source.ListModels(t.Context(), ListOptions{Now: testTime(0)})
		if err != nil {
			t.Fatal(err)
		}
		reqs := executor.allRequests(t)
		if len(reqs) != 2 {
			t.Fatalf("len(requests) = %d, want version then listing", len(reqs))
		}
		if !slices.Equal(reqs[0].Args, []string{"--version"}) {
			t.Fatalf("version args = %#v, want [--version]", reqs[0].Args)
		}
		if !slices.Equal(reqs[1].Args, []string{"models", "--verbose"}) {
			t.Fatalf("args = %#v", reqs[1].Args)
		}
		models := MergeRows(rows, MergeOptions{ReasoningApply: map[string]bool{"opencode": true}})
		for _, model := range models {
			if model.SupportsReasoning == nil || !*model.SupportsReasoning || model.DefaultReasoningEffort != nil {
				t.Fatalf("profile = %#v", model)
			}
			if model.ModelID == "openrouter/x-ai/grok-4.6" {
				if !slices.Equal(
					model.ReasoningEfforts,
					[]ReasoningEffort{"low", "medium", "high", "xhigh", "provider-next"},
				) {
					t.Fatalf("efforts = %#v", model.ReasoningEfforts)
				}
			} else {
				if len(model.ReasoningEfforts) != 0 {
					t.Fatalf("invented efforts = %#v", model.ReasoningEfforts)
				}
			}
		}
		_, err = parseOpenCodeV1ModelRows("opencode", "provider/model\n{broken json", testTime(0))
		if err == nil {
			t.Fatal("malformed metadata published as a capability-free row")
		}
	})

	t.Run("Should classify Cursor auth without invalidating healthy models", func(t *testing.T) {
		t.Parallel()
		executor := &fakeDiscoveryExecutor{
			result: DiscoveryCommandResult{ExitCode: 1, Stderr: "Error: Authentication required. Run 'agent login'."},
			err:    errors.New("discovery command failed: exit status 1"),
		}
		source := newLiveSourceForTest(t, "cursor", compozyconfig.BuiltinProviders()["cursor"],
			&LiveProviderSourcesConfig{CommandExecutor: executor})
		store := newMemoryStore()
		service := newTestService(t, store, []Source{source, NewBuiltinSource()})
		statuses, err := service.Refresh(t.Context(), RefreshOptions{Force: true, Now: testTime(0)})
		if err != nil {
			t.Fatalf("Refresh() error = %v, want healthy sources to succeed", err)
		}
		status := requireStatus(t, statuses, "provider_live:cursor")
		if status.FailureReason() != "auth_required" || status.ProviderID != "cursor" {
			t.Fatalf("status = %#v, reason = %q", status, status.FailureReason())
		}
		stored, err := service.ListSourceStatus(t.Context(), StatusOptions{ProviderID: "cursor"})
		if err != nil || requireStatus(t, stored, source.ID()).FailureReason() != "auth_required" {
			t.Fatalf("persisted status = %#v, error = %v", stored, err)
		}
		models, err := service.ListModels(t.Context(), ListOptions{IncludeStale: true, Now: testTime(0)})
		if err != nil || len(models) == 0 {
			t.Fatalf("models = %#v, error = %v, want preserved builtin models", models, err)
		}
	})

	t.Run("Should record unavailable OpenCode command status", func(t *testing.T) {
		t.Parallel()

		executor := &fakeDiscoveryExecutor{
			result: DiscoveryCommandResult{Stderr: "api_key=opencode-secret missing"},
			err:    errors.New("exec: opencode not found"),
		}
		source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
			&LiveProviderSourcesConfig{
				BaseEnv:         openCodeFixtureEnv(t),
				CommandExecutor: executor,
			})
		store := newMemoryStore()
		service := newTestService(t, store, []Source{source})

		statuses, err := service.Refresh(
			testutil.Context(t),
			RefreshOptions{ProviderID: "opencode", Force: true, Now: testTime(0)},
		)
		if !errors.Is(err, ErrAllSourcesFailed) {
			t.Fatalf("Refresh() error = %v, want ErrAllSourcesFailed", err)
		}
		status := requireStatus(t, statuses, "provider_live:opencode")
		if status.RefreshState != RefreshStateFailed {
			t.Fatalf("RefreshState = %q, want failed", status.RefreshState)
		}
		if strings.Contains(status.LastError, "opencode-secret") || !strings.Contains(status.LastError, "[REDACTED]") {
			t.Fatalf("LastError = %q, want redacted command detail", status.LastError)
		}
	})

	t.Run("Should map settled OpenCode v2 models with clean names, metadata, and curation merge", func(t *testing.T) {
		t.Parallel()

		binDir := writeOpenCodeFixture(t)
		exeName := "opencode"
		if runtime.GOOS == "windows" {
			exeName += ".exe"
		}
		exePath := filepath.Join(binDir, exeName)
		workingDir := filepath.Join(t.TempDir(), "catalog café & #1")
		if err := os.MkdirAll(workingDir, 0o755); err != nil {
			t.Fatalf("MkdirAll() error = %v", err)
		}
		executor := &fakeDiscoveryExecutor{}
		executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
			if !slices.Equal(req.Args, []string{"--version"}) {
				t.Errorf("unexpected command request %#v for OpenCode v2", req)
				return DiscoveryCommandResult{}, errors.New("unexpected command")
			}
			return DiscoveryCommandResult{Stdout: "opencode v2.6.7\n"}, nil
		}
		probe := &fakeOpenCodeV2Probe{payload: openCodeSettledDiscoveryFixture}
		provider := compozyconfig.BuiltinProviders()["opencode"]
		provider.Command = "OPENCODE_PRIVATE_MARKER=marker " + shellquote.Join(exePath, "acp")
		provider.CommandIsBuiltin = false
		source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
			BaseEnv:         []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
			CommandExecutor: executor,
			OpenCodeV2Probe: probe,
			WorkingDir:      workingDir,
			DefaultTimeout:  37 * time.Second,
		})

		rows, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		versionReq := executor.singleRequest(t)
		if versionReq.Command != exePath || versionReq.Dir != workingDir ||
			versionReq.Timeout != 37*time.Second || !slices.Equal(versionReq.Args, []string{"--version"}) {
			t.Fatalf("version request = %#v, want absolute executable and shared timeout", versionReq)
		}
		if strings.Contains(versionReq.Command, "OPENCODE_PRIVATE_MARKER") {
			t.Fatalf("private env assignment leaked into command: %q", versionReq.Command)
		}
		probeReq := probe.singleRequest(t)
		if probeReq.ProviderID != "opencode" || probeReq.Executable != exePath ||
			!filepath.IsAbs(probeReq.Executable) || len(probeReq.Args) != 0 ||
			probeReq.Cwd != workingDir || probeReq.Timeout != 37*time.Second {
			t.Fatalf("probe request = %#v, want resolved %s with shared timeout and working dir", probeReq, exePath)
		}
		if slices.Contains(probeReq.Args, "serve") || slices.Contains(probeReq.Args, "acp") ||
			slices.Contains(probeReq.Args, "api") {
			t.Fatalf("probe request args include an operation: %#v", probeReq.Args)
		}
		if got := envValue(probeReq.Env, "OPENCODE_PRIVATE_MARKER"); got != "marker" {
			t.Fatalf("probe env OPENCODE_PRIVATE_MARKER = %q, want marker", got)
		}
		if !slices.Equal(probeReq.Env, versionReq.Env) {
			t.Fatalf("probe env differs from version env: %#v vs %#v", probeReq.Env, versionReq.Env)
		}

		if got, want := rowModelIDs(rows), []string{
			"opencode-go/deepseek-v4.1-flash",
			"opencode/big-pickle",
			"opencode/deprecated-model",
		}; !slices.Equal(got, want) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		deepseek := rows[0]
		if deepseek.ProviderID != "opencode" || deepseek.DisplayName != "DeepSeek V4.1 Flash 1214" ||
			deepseek.SourceID != "provider_live:opencode" || deepseek.Priority != PriorityProviderLive ||
			!deepseek.RefreshedAt.Equal(testTime(0)) {
			t.Fatalf("v2 provenance = %#v", deepseek)
		}
		if deepseek.Available == nil || !*deepseek.Available || deepseek.Deprecated != nil {
			t.Fatalf("deepseek availability/status = %#v", deepseek)
		}
		if deepseek.ContextWindow == nil || *deepseek.ContextWindow != 1000000 ||
			deepseek.MaxInputTokens == nil || *deepseek.MaxInputTokens != 333333 ||
			deepseek.MaxOutputTokens == nil || *deepseek.MaxOutputTokens != 384000 ||
			deepseek.SupportsTools == nil || !*deepseek.SupportsTools {
			t.Fatalf("deepseek limits/tools = %#v", deepseek)
		}
		if deepseek.SupportsReasoning == nil || !*deepseek.SupportsReasoning ||
			deepseek.DefaultReasoningEffort != nil ||
			!slices.Equal(deepseek.ReasoningEfforts, []ReasoningEffort{"low", "high", "max"}) {
			t.Fatalf("deepseek reasoning profile = %#v", deepseek)
		}
		bigPickle := rows[1]
		if bigPickle.DisplayName != "Big Pickle" || bigPickle.Available == nil || !*bigPickle.Available ||
			bigPickle.ContextWindow != nil || bigPickle.MaxInputTokens != nil ||
			bigPickle.MaxOutputTokens != nil || bigPickle.SupportsTools != nil ||
			bigPickle.SupportsReasoning != nil || len(bigPickle.ReasoningEfforts) != 0 ||
			bigPickle.DefaultReasoningEffort != nil || bigPickle.Deprecated != nil {
			t.Fatalf("big-pickle invented metadata: %#v", bigPickle)
		}
		deprecated := rows[2]
		if deprecated.Deprecated == nil || !*deprecated.Deprecated {
			t.Fatalf("deprecated status lost: %#v", deprecated)
		}

		ctxWindow, maxIn, maxOut := int64(99), int64(88), int64(77)
		modelsDevTools := false
		modelsDevContext, modelsDevInput, modelsDevOutput := int64(200000), int64(150000), int64(32000)
		enrichmentTools := true
		merged := MergeRows(append(rows,
			ModelRow{
				ProviderID:      "opencode",
				ModelID:         "opencode-go/deepseek-v4.1-flash",
				DisplayName:     "Models.dev DeepSeek",
				SourceID:        SourceIDModelsDev,
				SourceKind:      SourceKindModelsDev,
				Priority:        PriorityModelsDev,
				RefreshedAt:     testTime(0),
				ContextWindow:   &ctxWindow,
				MaxInputTokens:  &maxIn,
				MaxOutputTokens: &maxOut,
				SupportsTools:   &modelsDevTools,
			},
			ModelRow{
				ProviderID:      "opencode",
				ModelID:         "opencode/big-pickle",
				SourceID:        SourceIDModelsDev,
				SourceKind:      SourceKindModelsDev,
				Priority:        PriorityModelsDev,
				RefreshedAt:     testTime(0),
				ContextWindow:   &modelsDevContext,
				MaxInputTokens:  &modelsDevInput,
				MaxOutputTokens: &modelsDevOutput,
				SupportsTools:   &enrichmentTools,
			},
		), MergeOptions{ReasoningApply: map[string]bool{"opencode": true}})
		mergedDeepseek := requireMergedModel(t, merged, "opencode", "opencode-go/deepseek-v4.1-flash")
		if mergedDeepseek.DisplayName != "DeepSeek V4.1 Flash 1214" ||
			mergedDeepseek.ContextWindow == nil || *mergedDeepseek.ContextWindow != 1000000 ||
			mergedDeepseek.MaxInputTokens == nil || *mergedDeepseek.MaxInputTokens != 333333 ||
			mergedDeepseek.MaxOutputTokens == nil || *mergedDeepseek.MaxOutputTokens != 384000 ||
			mergedDeepseek.SupportsTools == nil || !*mergedDeepseek.SupportsTools ||
			!slices.Equal(mergedDeepseek.ReasoningEfforts, []ReasoningEffort{"low", "high", "max"}) {
			t.Fatalf("merged deepseek lost live truth: %#v", mergedDeepseek)
		}
		mergedBigPickle := requireMergedModel(t, merged, "opencode", "opencode/big-pickle")
		if mergedBigPickle.DisplayName != "Big Pickle" ||
			mergedBigPickle.ContextWindow == nil || *mergedBigPickle.ContextWindow != modelsDevContext ||
			mergedBigPickle.MaxInputTokens == nil || *mergedBigPickle.MaxInputTokens != modelsDevInput ||
			mergedBigPickle.MaxOutputTokens == nil || *mergedBigPickle.MaxOutputTokens != modelsDevOutput ||
			mergedBigPickle.SupportsTools == nil || !*mergedBigPickle.SupportsTools {
			t.Fatalf("models_dev enrichment lost on big-pickle: %#v", mergedBigPickle)
		}
	})

	t.Run("Should map OpenCode v2 selectable identity and metadata", func(t *testing.T) {
		t.Parallel()

		rows, err := parseOpenCodeV2ModelRows("opencode", openCodeV2DiscoveryFixture, testTime(0))
		if err != nil {
			t.Fatalf("parseOpenCodeV2ModelRows() error = %v", err)
		}
		if got, want := rowModelIDs(rows), []string{
			"openrouter/acme/coding-default",
			"openrouter/minimal-model",
			"other/acme/coding-default",
		}; !slices.Equal(got, want) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		coding := rows[0]
		if coding.ProviderID != "opencode" || coding.DisplayName != "Coding default" ||
			coding.SourceID != "provider_live:opencode" || coding.Priority != PriorityProviderLive ||
			!coding.RefreshedAt.Equal(testTime(0)) {
			t.Fatalf("v2 provenance = %#v", coding)
		}
		if coding.Available == nil || !*coding.Available {
			t.Fatalf("Available = %v, want explicit true", coding.Available)
		}
		if coding.SupportsTools == nil || *coding.SupportsTools {
			t.Fatalf("SupportsTools = %v, want explicit false", coding.SupportsTools)
		}
		if value := int64(262144); coding.ContextWindow == nil || *coding.ContextWindow != value {
			t.Fatalf("ContextWindow = %v, want %d", coding.ContextWindow, value)
		}
		if value := int64(200000); coding.MaxInputTokens == nil || *coding.MaxInputTokens != value {
			t.Fatalf("MaxInputTokens = %v, want %d", coding.MaxInputTokens, value)
		}
		if value := int64(32768); coding.MaxOutputTokens == nil || *coding.MaxOutputTokens != value {
			t.Fatalf("MaxOutputTokens = %v, want %d", coding.MaxOutputTokens, value)
		}
		if coding.SupportsReasoning == nil || !*coding.SupportsReasoning || coding.DefaultReasoningEffort != nil {
			t.Fatalf("reasoning profile = %#v, want supported without invented default", coding)
		}
		if !slices.Equal(coding.ReasoningEfforts, []ReasoningEffort{"low", "high", "provider-next"}) {
			t.Fatalf("efforts = %#v, want deduplicated ordered variants", coding.ReasoningEfforts)
		}
		if coding.CostInputPerMillion != nil || coding.CostOutputPerMillion != nil ||
			coding.CostCacheReadPerMillion != nil || coding.CostCacheWritePerMillion != nil ||
			coding.CostReasoningPerMillion != nil {
			t.Fatalf("tiered cost became a scalar price: %#v", coding)
		}
		if coding.Deprecated != nil {
			t.Fatalf("Deprecated = %v, want nil without reported status", coding.Deprecated)
		}
		minimal := rows[1]
		if minimal.ContextWindow != nil || minimal.MaxInputTokens != nil || minimal.MaxOutputTokens != nil ||
			minimal.SupportsTools != nil || minimal.SupportsReasoning != nil ||
			len(minimal.ReasoningEfforts) != 0 || minimal.DefaultReasoningEffort != nil {
			t.Fatalf("unknown v2 metadata invented values: %#v", minimal)
		}
		other := rows[2]
		if other.DisplayName != "Other default" || other.Deprecated == nil || !*other.Deprecated {
			t.Fatalf("reported deprecated status lost: %#v", other)
		}
	})

	t.Run("Should omit the default effort sentinel from OpenCode v2 rows", func(t *testing.T) {
		t.Parallel()

		rows, err := parseOpenCodeV2ModelRows(
			"opencode",
			`{"data":[{"providerID":"openrouter","id":"default-only","name":"Default only",`+
				`"enabled":true,"variants":[{"id":"default"},{"id":" default "}]}]}`,
			testTime(0),
		)
		if err != nil {
			t.Fatalf("parseOpenCodeV2ModelRows() error = %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("parseOpenCodeV2ModelRows() rows = %#v, want one row", rows)
		}
		row := rows[0]
		if row.DefaultReasoningEffort != nil || row.SupportsReasoning != nil || len(row.ReasoningEfforts) != 0 {
			t.Fatalf("default-only row = %#v, want no efforts or reasoning support", row)
		}
	})

	t.Run("Should reject incomplete and unsafe OpenCode v2 generations", func(t *testing.T) {
		t.Parallel()

		for _, test := range []struct {
			name   string
			output string
			want   string
		}{
			{"invalid JSON", "{oops", "model catalog: invalid OpenCode v2 model payload"},
			{"missing data", `{"location":{}}`, "model catalog: invalid OpenCode v2 model payload"},
			{"null data", `{"data":null}`, "model catalog: invalid OpenCode v2 model payload"},
			{"wrong-type data", `{"data":{}}`, "model catalog: invalid OpenCode v2 model payload"},
			{
				"empty data",
				`{"data":[]}`,
				"model catalog: OpenCode v2 returned no enabled model rows",
			},
			{
				"all disabled",
				`{"data":[{"providerID":"openrouter","id":"m","enabled":false}]}`,
				"model catalog: OpenCode v2 returned no enabled model rows",
			},
			{
				"missing enabled",
				`{"data":[{"providerID":"openrouter","id":"m","settings":{"k":"sentinel-secret"}}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"nonboolean enabled",
				`{"data":[{"providerID":"openrouter","id":"m","enabled":"yes"}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"blank identity",
				`{"data":[{"providerID":"","id":"m","enabled":true}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"provider slash",
				`{"data":[{"providerID":"a/b","id":"m","enabled":true}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"model hash",
				`{"data":[{"providerID":"a","id":"m#1","enabled":true}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"invalid variant",
				`{"data":[{"providerID":"a","id":"m","enabled":true,"variants":[{"id":"has space"}]}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"negative limit",
				`{"data":[{"providerID":"a","id":"m","enabled":true,"limit":{"context":-1}}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"wrong-type limit",
				`{"data":[{"providerID":"a","id":"m","enabled":true,"limit":{"context":"big"}}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
			{
				"valid then malformed",
				`{"data":[{"providerID":"a","id":"m","enabled":true},{"providerID":"a","id":"n"}]}`,
				"model catalog: invalid OpenCode v2 model payload",
			},
		} {
			t.Run("Should reject "+test.name, func(t *testing.T) {
				t.Parallel()

				rows, err := parseOpenCodeV2ModelRows("opencode", test.output, testTime(0))
				if err == nil || !strings.HasPrefix(err.Error(), test.want) {
					t.Fatalf("parseOpenCodeV2ModelRows() error = %v, want prefix %q", err, test.want)
				}
				if len(rows) != 0 {
					t.Fatalf("parseOpenCodeV2ModelRows() rows = %#v, want none", rows)
				}
				if strings.Contains(err.Error(), "sentinel-secret") {
					t.Fatalf("diagnostic leaks native settings: %v", err)
				}
			})
		}
	})

	t.Run("Should select exactly one native OpenCode catalog method per major version", func(t *testing.T) {
		t.Parallel()

		for _, test := range []struct {
			name    string
			version string
			major   uint64
		}{
			{"plain v1", "1.18.33\n", 1},
			{"prefixed v1", "v1.18.33", 1},
			{"native v1", "opencode v1.18.33", 1},
			{"native v2", "opencode v2.0.32\n", 2},
			{"plain v2", "2.0.32", 2},
			{"prerelease v2", "v2.1.0-beta.1+fixture", 2},
		} {
			t.Run("Should select "+test.name, func(t *testing.T) {
				t.Parallel()

				executor := &fakeDiscoveryExecutor{}
				executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
					switch {
					case slices.Equal(req.Args, []string{"--version"}):
						return DiscoveryCommandResult{Stdout: test.version}, nil
					case len(req.Args) > 0 && req.Args[0] == "models":
						return DiscoveryCommandResult{Stdout: "openrouter/acme/coding-default\n" +
							`{"name":"Coding default","capabilities":{"reasoning":true,"toolcall":true},` +
							`"limit":{"context":262144},"variants":{"high":{},"low":{}}}` + "\n"}, nil
					default:
						t.Errorf("unexpected listing command %#v for version %q", req.Args, test.version)
						return DiscoveryCommandResult{}, errors.New("unexpected listing command")
					}
				}
				probe := &fakeOpenCodeV2Probe{payload: openCodeSettledDiscoveryFixture}
				acpProbe := &fakeACPModelProbe{}
				workingDir := filepath.Join(t.TempDir(), "catalog café & #1")
				if err := os.MkdirAll(workingDir, 0o755); err != nil {
					t.Fatalf("MkdirAll() error = %v", err)
				}
				source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
					&LiveProviderSourcesConfig{
						BaseEnv:         openCodeFixtureEnv(t),
						CommandExecutor: executor,
						ACPProbe:        acpProbe,
						OpenCodeV2Probe: probe,
						WorkingDir:      workingDir,
					})
				rows, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
				if err != nil {
					t.Fatalf("ListModels() error = %v", err)
				}
				if len(rows) == 0 {
					t.Fatal("ListModels() returned no rows")
				}
				reqs := executor.allRequests(t)
				if test.major == 1 {
					if len(reqs) != 2 {
						t.Fatalf("len(requests) = %d, want version then models --verbose", len(reqs))
					}
					versionReq, listReq := reqs[0], reqs[1]
					if !slices.Equal(versionReq.Args, []string{"--version"}) {
						t.Fatalf("version args = %#v, want [--version]", versionReq.Args)
					}
					if versionReq.Command != listReq.Command || listReq.Dir != workingDir ||
						!slices.Equal(versionReq.Env, listReq.Env) || versionReq.Timeout != listReq.Timeout {
						t.Fatalf("version and listing stages disagree on invocation: %#v vs %#v", versionReq, listReq)
					}
					if !slices.Equal(listReq.Args, []string{"models", "--verbose"}) {
						t.Fatalf("v1 args = %#v, want [models --verbose]", listReq.Args)
					}
					if got := len(probe.allRequests()); got != 0 {
						t.Fatalf("v1 OpenCode v2 probe calls = %d, want 0", got)
					}
					if got := len(acpProbe.allRequests()); got != 0 {
						t.Fatalf("v1 ACP probe calls = %d, want 0", got)
					}
					if got, want := rowModelIDs(rows), []string{"openrouter/acme/coding-default"}; !slices.Equal(
						got,
						want,
					) {
						t.Fatalf("v1 rows = %#v, want %#v", rows, want)
					}
					row := rows[0]
					if row.DisplayName != "Coding default" ||
						row.ContextWindow == nil || *row.ContextWindow != 262144 ||
						row.SupportsTools == nil || !*row.SupportsTools ||
						!slices.Equal(row.ReasoningEfforts, []ReasoningEffort{"low", "high"}) {
						t.Fatalf("v1 metadata lost: %#v", row)
					}
					return
				}
				if len(reqs) != 1 || !slices.Equal(reqs[0].Args, []string{"--version"}) {
					t.Fatalf("v2 command requests = %#v, want only [--version]", reqs)
				}
				if got := len(acpProbe.allRequests()); got != 0 {
					t.Fatalf("v2 ACP probe calls = %d, want 0", got)
				}
				probeReq := probe.singleRequest(t)
				if probeReq.ProviderID != "opencode" ||
					!filepath.IsAbs(probeReq.Executable) ||
					probeReq.Executable != reqs[0].Command ||
					probeReq.Cwd != workingDir || !slices.Equal(probeReq.Env, reqs[0].Env) ||
					probeReq.Timeout != reqs[0].Timeout || len(probeReq.Args) != 0 {
					t.Fatalf("v2 probe request = %#v, want resolved invocation cwd=%q", probeReq, workingDir)
				}
				if got, want := rowModelIDs(rows), []string{
					"opencode-go/deepseek-v4.1-flash",
					"opencode/big-pickle",
					"opencode/deprecated-model",
				}; !slices.Equal(got, want) {
					t.Fatalf("v2 rows = %#v, want %#v", got, want)
				}
			})
		}
	})

	t.Run("Should reject undetectable and unsupported OpenCode versions without listing", func(t *testing.T) {
		t.Parallel()

		for _, test := range []struct {
			name    string
			version string
			want    string
		}{
			{"empty output", "", "model catalog: could not determine OpenCode version"},
			{"development build", "development", "model catalog: could not determine OpenCode version"},
			{"diagnostic text", "warning version 2.0.32", "model catalog: could not determine OpenCode version"},
			{
				"unsupported major",
				"opencode v3.0.0",
				"model catalog: unsupported OpenCode major version 3; supported versions are 1 and 2",
			},
		} {
			t.Run("Should reject "+test.name, func(t *testing.T) {
				t.Parallel()

				executor := &fakeDiscoveryExecutor{}
				executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
					if !slices.Equal(req.Args, []string{"--version"}) {
						t.Errorf("unexpected listing request %#v after version failure", req.Args)
					}
					return DiscoveryCommandResult{Stdout: test.version}, nil
				}
				probe := &fakeOpenCodeV2Probe{}
				source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
					&LiveProviderSourcesConfig{
						BaseEnv:         openCodeFixtureEnv(t),
						CommandExecutor: executor,
						OpenCodeV2Probe: probe,
					})
				_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
				if err == nil || err.Error() != test.want {
					t.Fatalf("ListModels() error = %v, want %q", err, test.want)
				}
				if got := len(executor.allRequests(t)); got != 1 {
					t.Fatalf("len(requests) = %d, want only the version probe", got)
				}
				if got := len(probe.allRequests()); got != 0 {
					t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
				}
			})
		}
	})

	t.Run("Should fail version execution without a model command", func(t *testing.T) {
		t.Parallel()

		executor := &fakeDiscoveryExecutor{
			result: DiscoveryCommandResult{Stderr: "boom"},
			err:    errors.New("discovery command failed: exit status 1"),
		}
		probe := &fakeOpenCodeV2Probe{}
		source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
			&LiveProviderSourcesConfig{
				BaseEnv:         openCodeFixtureEnv(t),
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
			})
		_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
		if err == nil || !strings.Contains(err.Error(), "model catalog: could not determine OpenCode version") {
			t.Fatalf("ListModels() error = %v, want version failure", err)
		}
		if got := len(executor.allRequests(t)); got != 1 {
			t.Fatalf("len(requests) = %d, want only the version probe", got)
		}
		if got := len(probe.allRequests()); got != 0 {
			t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
		}
	})

	t.Run("Should reject a version probe that prints a banner and exits nonzero", func(t *testing.T) {
		t.Parallel()

		executor := &fakeDiscoveryExecutor{}
		executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
			if !slices.Equal(req.Args, []string{"--version"}) {
				t.Errorf("unexpected listing request %#v after failed version probe", req.Args)
			}
			return DiscoveryCommandResult{Stdout: "opencode v2.0.32\n", ExitCode: 1}, nil
		}
		probe := &fakeOpenCodeV2Probe{}
		source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
			&LiveProviderSourcesConfig{
				BaseEnv:         openCodeFixtureEnv(t),
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
			})
		_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
		if err == nil || !strings.Contains(err.Error(), "could not determine OpenCode version") {
			t.Fatalf("ListModels() error = %v, want version rejection", err)
		}
		if got := len(executor.allRequests(t)); got != 1 {
			t.Fatalf("len(requests) = %d, want only the version probe", got)
		}
		if got := len(probe.allRequests()); got != 0 {
			t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
		}
	})

	t.Run("Should preserve the listing execution error identity without retrying", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name           string
			version        string
			wantCmd        int
			wantOpenCodeV2 int
		}{
			{"v1 models", "opencode v1.18.33\n", 2, 0},
			{"v2 probe", "opencode v2.6.7\n", 1, 1},
		} {
			t.Run("Should preserve the listing error for "+tc.name, func(t *testing.T) {
				t.Parallel()

				executor := &fakeDiscoveryExecutor{}
				executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
					if slices.Equal(req.Args, []string{"--version"}) {
						return DiscoveryCommandResult{Stdout: tc.version}, nil
					}
					return DiscoveryCommandResult{Stderr: "listing failed"}, context.DeadlineExceeded
				}
				probe := &fakeOpenCodeV2Probe{err: context.DeadlineExceeded}
				source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
					&LiveProviderSourcesConfig{
						BaseEnv:         openCodeFixtureEnv(t),
						CommandExecutor: executor,
						OpenCodeV2Probe: probe,
					})
				_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("ListModels() error = %v, want listing error identity", err)
				}
				if got := len(executor.allRequests(t)); got != tc.wantCmd {
					t.Fatalf("len(command requests) = %d, want %d", got, tc.wantCmd)
				}
				if got := len(probe.allRequests()); got != tc.wantOpenCodeV2 {
					t.Fatalf("len(OpenCode v2 requests) = %d, want %d", got, tc.wantOpenCodeV2)
				}
			})
		}
	})

	t.Run("Should reject a mismatched expected OpenCode invocation before execution", func(t *testing.T) {
		t.Parallel()

		executor := &fakeDiscoveryExecutor{}
		executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
			t.Errorf("unexpected discovery request %#v under mismatched fingerprint", req.Args)
			return DiscoveryCommandResult{}, errors.New("must not execute")
		}
		probe := &fakeOpenCodeV2Probe{}
		newSource := func(env []string) *LiveProviderSource {
			return newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
				&LiveProviderSourcesConfig{
					BaseEnv:         env,
					CommandExecutor: executor,
					OpenCodeV2Probe: probe,
				})
		}
		first := newSource(openCodeFixtureEnv(t))
		second := newSource(openCodeFixtureEnv(t))
		firstFingerprint, err := first.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint() error = %v", err)
		}
		secondFingerprint, err := second.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatalf("CatalogExecutionFingerprint() error = %v", err)
		}
		if firstFingerprint == "" || firstFingerprint == secondFingerprint {
			t.Fatal("distinct selectors share an execution fingerprint")
		}
		if got := len(executor.allRequests(t)); got != 0 {
			t.Fatalf("len(requests) = %d, want no subprocess during fingerprinting", got)
		}
		_, err = first.ListModels(testutil.Context(t), ListOptions{
			ExecutionContext: CatalogExecutionContext{CommandFingerprint: secondFingerprint},
			Now:              testTime(0),
		})
		want := "model catalog: OpenCode discovery invocation changed during refresh"
		if err == nil || err.Error() != want {
			t.Fatalf("ListModels() error = %v, want %q", err, want)
		}
		if got := len(executor.allRequests(t)); got != 0 {
			t.Fatalf("len(requests) = %d, want no execution after mismatch", got)
		}
		if got := len(probe.allRequests()); got != 0 {
			t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
		}
	})

	t.Run("Should fail OpenCode v2 discovery atomically without v1 or npm fallback", func(t *testing.T) {
		t.Parallel()

		timeoutErr := fmt.Errorf(
			"model catalog: OpenCode v2 discovery timed out after 50ms: %w",
			context.DeadlineExceeded,
		)
		cancelErr := fmt.Errorf("model catalog: OpenCode v2 discovery canceled: %w", context.Canceled)
		for _, tc := range []struct {
			name     string
			nilProbe bool
			payload  string
			err      error
			want     string
			wantErr  error
		}{
			{
				name:     "nil probe",
				nilProbe: true,
				want:     "model catalog: OpenCode v2 model probe is required",
			},
			{
				name: "startup error",
				err:  errors.New("model catalog: start OpenCode v2 server: boom"),
				want: "model catalog: start OpenCode v2 server: boom",
			},
			{
				name: "handshake error",
				err:  errors.New("model catalog: OpenCode v2 server did not report a loopback URL: boom"),
				want: "model catalog: OpenCode v2 server did not report a loopback URL: boom",
			},
			{
				name: "plugin readiness error",
				err:  errors.New("model catalog: OpenCode v2 plugin readiness check failed: HTTP 500"),
				want: "model catalog: OpenCode v2 plugin readiness check failed: HTTP 500",
			},
			{
				name: "model request error",
				err:  errors.New("model catalog: OpenCode v2 model request failed: HTTP 500"),
				want: "model catalog: OpenCode v2 model request failed: HTTP 500",
			},
			{
				name:    "timeout error",
				err:     timeoutErr,
				want:    timeoutErr.Error(),
				wantErr: context.DeadlineExceeded,
			},
			{
				name:    "cancellation error",
				err:     cancelErr,
				want:    cancelErr.Error(),
				wantErr: context.Canceled,
			},
			{
				name:    "malformed payload",
				payload: "{oops",
				want:    "model catalog: invalid OpenCode v2 model payload",
			},
			{
				name:    "empty payload",
				payload: `{"data":[]}`,
				want:    "model catalog: OpenCode v2 returned no enabled model rows",
			},
		} {
			t.Run("Should fail atomically on "+tc.name, func(t *testing.T) {
				t.Parallel()

				executor := &fakeDiscoveryExecutor{}
				executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
					if slices.Equal(req.Args, []string{"--version"}) {
						return DiscoveryCommandResult{Stdout: "opencode v2.6.7\n"}, nil
					}
					t.Errorf("unexpected fallback command %#v after OpenCode v2 failure", req.Args)
					return DiscoveryCommandResult{}, errors.New("unexpected fallback")
				}
				probe := &fakeOpenCodeV2Probe{payload: tc.payload, err: tc.err}
				source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
					&LiveProviderSourcesConfig{
						BaseEnv:         openCodeFixtureEnv(t),
						CommandExecutor: executor,
						OpenCodeV2Probe: probe,
					})
				if tc.nilProbe {
					source.openCodeV2Probe = nil
				}
				rows, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
				if err == nil || err.Error() != tc.want {
					t.Fatalf("ListModels() error = %v, want %q", err, tc.want)
				}
				if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
					t.Fatalf("ListModels() error = %v, want %v identity", err, tc.wantErr)
				}
				if strings.Contains(err.Error(), "ACP") || strings.Contains(err.Error(), "model options unavailable") {
					t.Fatalf("ListModels() returned removed ACP diagnostic: %v", err)
				}
				if len(rows) != 0 {
					t.Fatalf("ListModels() rows = %#v, want none", rows)
				}
				reqs := executor.allRequests(t)
				if len(reqs) != 1 || !slices.Equal(reqs[0].Args, []string{"--version"}) {
					t.Fatalf("command requests = %#v, want only [--version]", reqs)
				}
				if got, want := len(probe.allRequests()), 0; tc.nilProbe && got != want {
					t.Fatalf("OpenCode v2 probe calls = %d, want %d", got, want)
				} else if !tc.nilProbe {
					probe.singleRequest(t)
				}
			})
		}
	})

	t.Run("Should resolve npx fallback and quoted paths with private env for OpenCode v2", func(t *testing.T) {
		t.Parallel()

		const probePayload = `{"data":[{"providerID":"opencode-go","id":"model","name":"Model","enabled":true}]}`

		t.Run("Should use npx fallback when built-in native opencode is absent", func(t *testing.T) {
			t.Parallel()

			npxDir := t.TempDir()
			npxName := "npx"
			if runtime.GOOS == "windows" {
				npxName += ".exe"
			}
			npxPath := filepath.Join(npxDir, npxName)
			if err := os.WriteFile(npxPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatalf("WriteFile(npx fixture) error = %v", err)
			}
			workingDir := t.TempDir()
			executor := &fakeDiscoveryExecutor{}
			executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
				if slices.Equal(req.Args, []string{"-y", "opencode-ai@latest", "--version"}) {
					return DiscoveryCommandResult{Stdout: "opencode v2.6.7\n"}, nil
				}
				t.Errorf("unexpected command %#v", req)
				return DiscoveryCommandResult{}, errors.New("unexpected command")
			}
			probe := &fakeOpenCodeV2Probe{payload: probePayload}
			source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
				&LiveProviderSourcesConfig{
					BaseEnv:         []string{"PATH=" + npxDir, "HOME=" + t.TempDir()},
					CommandExecutor: executor,
					OpenCodeV2Probe: probe,
					WorkingDir:      workingDir,
				})
			rows, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			if err != nil {
				t.Fatalf("ListModels() error = %v", err)
			}
			if got := rowModelIDs(rows); !slices.Equal(got, []string{"opencode-go/model"}) {
				t.Fatalf("row ids = %#v", got)
			}
			versionReq := executor.singleRequest(t)
			if versionReq.Command != npxPath ||
				!slices.Equal(versionReq.Args, []string{"-y", "opencode-ai@latest", "--version"}) {
				t.Fatalf("versionReq = %#v, want npx -y opencode-ai@latest --version", versionReq)
			}
			probeReq := probe.singleRequest(t)
			if probeReq.ProviderID != "opencode" || probeReq.Executable != npxPath ||
				!slices.Equal(probeReq.Args, []string{"-y", "opencode-ai@latest"}) ||
				probeReq.Cwd != workingDir || probeReq.Timeout != versionReq.Timeout ||
				!slices.Equal(probeReq.Env, versionReq.Env) {
				t.Fatalf("probeReq = %#v, want npx base args without serve or acp suffix", probeReq)
			}
		})

		t.Run("Should quote executable path with spaces and keep private assignments in env only", func(t *testing.T) {
			t.Parallel()

			spaceDir := filepath.Join(t.TempDir(), "my opencode bin")
			if err := os.MkdirAll(spaceDir, 0o755); err != nil {
				t.Fatalf("MkdirAll() error = %v", err)
			}
			exeName := "opencode"
			if runtime.GOOS == "windows" {
				exeName += ".exe"
			}
			exePath := filepath.Join(spaceDir, exeName)
			if err := os.WriteFile(exePath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatalf("WriteFile(opencode fixture) error = %v", err)
			}
			workingDir := t.TempDir()
			executor := &fakeDiscoveryExecutor{}
			executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
				if slices.Equal(req.Args, []string{"--version"}) {
					return DiscoveryCommandResult{Stdout: "opencode v2.6.7\n"}, nil
				}
				t.Errorf("unexpected command %#v", req)
				return DiscoveryCommandResult{}, errors.New("unexpected command")
			}
			probe := &fakeOpenCodeV2Probe{payload: probePayload}
			provider := compozyconfig.BuiltinProviders()["opencode"]
			provider.Command = "FOO=bar " + shellquote.Join(exePath, "acp")
			provider.CommandIsBuiltin = false
			source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
				BaseEnv:         []string{"PATH=/bin", "HOME=" + t.TempDir()},
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
				WorkingDir:      workingDir,
			})
			if _, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)}); err != nil {
				t.Fatalf("ListModels() error = %v", err)
			}
			versionReq := executor.singleRequest(t)
			if versionReq.Command != exePath || envValue(versionReq.Env, "FOO") != "bar" {
				t.Fatalf("versionReq = %#v, want exePath=%q and FOO=bar in env", versionReq, exePath)
			}
			probeReq := probe.singleRequest(t)
			if probeReq.ProviderID != "opencode" || probeReq.Executable != exePath ||
				len(probeReq.Args) != 0 || probeReq.Cwd != workingDir ||
				envValue(probeReq.Env, "FOO") != "bar" {
				t.Fatalf("probeReq = %#v, want resolved exePath=%q and FOO=bar in env", probeReq, exePath)
			}
			if strings.Contains(probeReq.Executable, "FOO=bar") ||
				slices.Contains(probeReq.Args, "FOO=bar") {
				t.Fatalf("private assignment leaked into probe arguments: %#v", probeReq)
			}
		})
	})

	t.Run("Should keep OpenCode discovery opt-out and explicit overrides authoritative", func(t *testing.T) {
		t.Parallel()

		t.Run("Should keep disabled discovery command-free", func(t *testing.T) {
			t.Parallel()

			disabled := false
			provider := compozyconfig.BuiltinProviders()["opencode"]
			provider.Models.Discovery.Enabled = &disabled
			executor := &fakeDiscoveryExecutor{}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
				BaseEnv:         openCodeFixtureEnv(t),
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
			})
			_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			if !errors.Is(err, ErrSourceDisabled) {
				t.Fatalf("ListModels() error = %v, want disabled", err)
			}
			if got := len(executor.allRequests(t)); got != 0 {
				t.Fatalf("len(requests) = %d, want none", got)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})

		t.Run("Should execute an explicit discovery command unchanged without version probe", func(t *testing.T) {
			t.Parallel()

			provider := compozyconfig.BuiltinProviders()["opencode"]
			provider.Models.Discovery.Command = "opencode models --verbose"
			executor := &fakeDiscoveryExecutor{}
			executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
				if slices.Equal(req.Args, []string{"--version"}) {
					t.Error("explicit discovery must not probe versions")
				}
				return DiscoveryCommandResult{Stdout: "acme/model\n"}, nil
			}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
				BaseEnv:         openCodeFixtureEnv(t),
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
			})
			rows, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			if err != nil {
				t.Fatalf("ListModels() error = %v", err)
			}
			if got := rowModelIDs(rows); !slices.Equal(got, []string{"acme/model"}) {
				t.Fatalf("row ids = %#v", got)
			}
			req := executor.singleRequest(t)
			if req.Command != "opencode" || !slices.Equal(req.Args, []string{"models", "--verbose"}) {
				t.Fatalf("explicit request = %#v", req)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})

		t.Run(
			"Should execute an explicit discovery endpoint unchanged without version probe or v2 probe",
			func(t *testing.T) {
				t.Parallel()

				server := liveJSONServer(t, func(_ *http.Request) string {
					return `{"data":[{"id":"acme/endpoint-model","name":"Endpoint model"}]}`
				})
				provider := compozyconfig.BuiltinProviders()["opencode"]
				provider.Models.Discovery.Endpoint = server.URL
				executor := &fakeDiscoveryExecutor{}
				probe := &fakeOpenCodeV2Probe{}
				source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
					BaseEnv:         openCodeFixtureEnv(t),
					CommandExecutor: executor,
					OpenCodeV2Probe: probe,
				})
				rows, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
				if err != nil {
					t.Fatalf("ListModels() error = %v", err)
				}
				if got := rowModelIDs(rows); !slices.Equal(got, []string{"acme/endpoint-model"}) {
					t.Fatalf("row ids = %#v", got)
				}
				if got := len(executor.allRequests(t)); got != 0 {
					t.Fatalf("command requests = %d, want 0", got)
				}
				if got := len(probe.allRequests()); got != 0 {
					t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
				}
			})

		t.Run("Should keep an opaque wrapper with explicit override authoritative", func(t *testing.T) {
			t.Parallel()

			provider := compozyconfig.ProviderConfig{Command: "custom-acp-wrapper"}
			provider.Models.Discovery.Command = "custom-models --account secondary"
			executor := &fakeDiscoveryExecutor{
				result: DiscoveryCommandResult{Stdout: "acme/model\n"},
			}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
				BaseEnv:         openCodeFixtureEnv(t),
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
			})
			rows, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			if err != nil {
				t.Fatalf("ListModels() error = %v", err)
			}
			if got := rowModelIDs(rows); !slices.Equal(got, []string{"acme/model"}) {
				t.Fatalf("row ids = %#v", got)
			}
			req := executor.singleRequest(t)
			if req.Command != "custom-models" || !slices.Equal(req.Args, []string{"--account", "secondary"}) {
				t.Fatalf("override request = %#v", req)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})

		t.Run("Should fail an opaque wrapper without override actionably without probing", func(t *testing.T) {
			t.Parallel()

			binDir := writeOpenCodeFixture(t)
			provider := compozyconfig.ProviderConfig{Command: binDir + "/opencode acp --wrapper-only"}
			executor := &fakeDiscoveryExecutor{}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode", provider, &LiveProviderSourcesConfig{
				BaseEnv:         []string{"PATH=" + binDir, "HOME=" + t.TempDir()},
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
			})
			_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			want := "model catalog: OpenCode launch command requires an explicit " +
				"models.discovery.command or models.discovery.endpoint"
			if err == nil || err.Error() != want {
				t.Fatalf("ListModels() error = %v, want %q", err, want)
			}
			if got := len(executor.allRequests(t)); got != 0 {
				t.Fatalf("len(requests) = %d, want none", got)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})

		t.Run("Should keep the overlay explicit-path requirement without discovery", func(t *testing.T) {
			t.Parallel()

			provider := compozyconfig.ProviderConfig{RuntimeProvider: "opencode"}
			executor := &fakeDiscoveryExecutor{}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode-extra", provider, &LiveProviderSourcesConfig{
				BaseEnv:         openCodeFixtureEnv(t),
				CommandExecutor: executor,
				OpenCodeV2Probe: probe,
			})
			_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			if err == nil || !strings.Contains(err.Error(), "requires models.discovery.command") {
				t.Fatalf("ListModels() error = %v, want explicit discovery requirement", err)
			}
			if got := len(executor.allRequests(t)); got != 0 {
				t.Fatalf("len(requests) = %d, want none", got)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})
	})

	t.Run("Should preserve OpenCode discovery deadline, ordering, and redaction", func(t *testing.T) {
		t.Parallel()

		t.Run("Should retain deadline identity on version timeout without listing", func(t *testing.T) {
			t.Parallel()

			executor := &fakeDiscoveryExecutor{}
			executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
				if !slices.Equal(req.Args, []string{"--version"}) {
					t.Errorf("unexpected listing request %#v after deadline", req.Args)
				}
				return DiscoveryCommandResult{}, context.DeadlineExceeded
			}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
				&LiveProviderSourcesConfig{
					BaseEnv:         openCodeFixtureEnv(t),
					CommandExecutor: executor,
					OpenCodeV2Probe: probe,
					DefaultTimeout:  50 * time.Millisecond,
				})
			ctx, cancel := context.WithTimeout(testutil.Context(t), 50*time.Millisecond)
			defer cancel()
			_, err := source.ListModels(ctx, ListOptions{Now: testTime(0)})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("ListModels() error = %v, want deadline identity", err)
			}
			if got := len(executor.allRequests(t)); got != 1 {
				t.Fatalf("len(requests) = %d, want only the version probe", got)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})

		t.Run("Should start no second subprocess on cancellation between stages", func(t *testing.T) {
			t.Parallel()

			executor := &fakeDiscoveryExecutor{}
			ctx, cancel := context.WithCancel(testutil.Context(t))
			executor.handle = func(_ DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
				cancel()
				return DiscoveryCommandResult{Stdout: "opencode v2.0.32\n"}, nil
			}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
				&LiveProviderSourcesConfig{
					BaseEnv:         openCodeFixtureEnv(t),
					CommandExecutor: executor,
					OpenCodeV2Probe: probe,
				})
			_, err := source.ListModels(ctx, ListOptions{Now: testTime(0)})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("ListModels() error = %v, want cancellation", err)
			}
			if got := len(executor.allRequests(t)); got != 1 {
				t.Fatalf("len(requests) = %d, want only the version probe", got)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})

		t.Run("Should never fall back to npm on native permission failure", func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" {
				t.Skip("permission failure fixture requires Unix mode bits")
			}

			permDir := t.TempDir()
			if err := os.WriteFile(
				filepath.Join(permDir, "opencode"),
				[]byte("#!/bin/sh\nexit 0\n"),
				0o644,
			); err != nil {
				t.Fatalf("WriteFile() error = %v", err)
			}
			npxLog := filepath.Join(permDir, "npx-calls.log")
			npxScript := "#!/bin/sh\necho NPM-CALLED >> " + npxLog + "\nexit 1\n"
			if err := os.WriteFile(filepath.Join(permDir, "npx"), []byte(npxScript), 0o755); err != nil {
				t.Fatalf("WriteFile() error = %v", err)
			}
			executor := &fakeDiscoveryExecutor{}
			source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
				&LiveProviderSourcesConfig{
					BaseEnv:         []string{"PATH=" + permDir, "HOME=" + t.TempDir()},
					CommandExecutor: executor,
				})
			_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			if err == nil || !errors.Is(err, os.ErrPermission) {
				t.Fatalf("ListModels() error = %v, want native permission failure", err)
			}
			if got := len(executor.allRequests(t)); got != 0 {
				t.Fatalf("len(requests) = %d, want no subprocess after permission failure", got)
			}
			if raw, readErr := os.ReadFile(npxLog); readErr == nil && len(bytes.TrimSpace(raw)) != 0 {
				t.Fatalf("npm fallback executed after native permission failure: %q", raw)
			} else if readErr != nil && !os.IsNotExist(readErr) {
				t.Fatalf("ReadFile() error = %v", readErr)
			}
		})

		t.Run("Should never retry another version or installation on v1 listing failure", func(t *testing.T) {
			t.Parallel()

			executor := &fakeDiscoveryExecutor{}
			executor.handle = func(req DiscoveryCommandRequest) (DiscoveryCommandResult, error) {
				if slices.Equal(req.Args, []string{"--version"}) {
					return DiscoveryCommandResult{Stdout: "opencode v1.18.33\n"}, nil
				}
				return DiscoveryCommandResult{
					Stdout:   "SHOULD NOT ECHO STDOUT",
					Stderr:   "token=sentinel-list-secret leaked?",
					ExitCode: 1,
				}, nil
			}
			probe := &fakeOpenCodeV2Probe{}
			source := newLiveSourceForTest(t, "opencode", compozyconfig.BuiltinProviders()["opencode"],
				&LiveProviderSourcesConfig{
					BaseEnv:         openCodeFixtureEnv(t),
					CommandExecutor: executor,
					OpenCodeV2Probe: probe,
				})
			_, err := source.ListModels(testutil.Context(t), ListOptions{Now: testTime(0)})
			if err == nil || !strings.Contains(err.Error(), "exited 1") {
				t.Fatalf("ListModels() error = %v, want listing exit failure", err)
			}
			if strings.Contains(err.Error(), "sentinel-list-secret") ||
				strings.Contains(err.Error(), "SHOULD NOT ECHO STDOUT") {
				t.Fatalf("listing diagnostic leaks raw output: %v", err)
			}
			if got := len(executor.allRequests(t)); got != 2 {
				t.Fatalf("len(requests) = %d, want version plus one listing", got)
			}
			if got := len(probe.allRequests()); got != 0 {
				t.Fatalf("OpenCode v2 probe calls = %d, want 0", got)
			}
		})
	})

	t.Run("Should fail closed for Pi without configured discovery path", func(t *testing.T) {
		t.Parallel()

		source := newLiveSourceForTest(t, "pi", compozyconfig.ProviderConfig{}, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		})
		store := newMemoryStore()
		service := newTestService(t, store, []Source{source})

		statuses, err := service.Refresh(
			testutil.Context(t),
			RefreshOptions{ProviderID: "pi", Force: true, Now: testTime(0)},
		)
		if !errors.Is(err, ErrAllSourcesFailed) {
			t.Fatalf("Refresh() error = %v, want ErrAllSourcesFailed", err)
		}
		status := requireStatus(t, statuses, "provider_live:pi")
		if status.RefreshState != RefreshStateFailed {
			t.Fatalf("RefreshState = %q, want failed", status.RefreshState)
		}
		if !strings.Contains(status.LastError, "no configured model discovery") {
			t.Fatalf("LastError = %q, want no configured discovery path", status.LastError)
		}
	})

	t.Run("Should publish native Agy logical models with per-model ACP efforts", func(t *testing.T) {
		t.Parallel()

		// Shape recorded from Antigravity CLI 1.5.9: the `model` config option
		// advertises seven logical IDs while the legacy `models.availableModels`
		// list repeated 18 effort-suffixed transport aliases. Those aliases are
		// not picker entries. Selecting a model re-announces its own thought
		// levels: Argon offers three, Hydrogen four including `xhigh`, and `max`
		// is not offered. The counts are fixture data, not a catalog requirement.
		legacyAvailableModels := []string{
			"gemini-4-argon-low", "gemini-4-argon-medium", "gemini-4-argon-high",
			"gemini-4-hydrogen-low", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-high",
			"gemini-3.8-flash-low", "gemini-3.8-flash-medium", "gemini-3.8-flash-high",
			"gemini-pro-orchestrator-g1-pro-low", "gemini-pro-orchestrator-g1-pro-medium",
			"gemini-pro-orchestrator-g1-pro-high",
			"claude-opus-5-5-low", "claude-opus-5-5-medium", "claude-opus-5-5-high",
			"claude-sonnet-5-5-low", "claude-sonnet-5-5-medium", "claude-sonnet-5-5-high",
		}
		logicalModels := []struct {
			id, label  string
			efforts    []string
			current    string
			unobserved bool
		}{
			{id: "gemini-4-argon", label: "Gemini 4 Argon",
				efforts: []string{"low", "medium", "high"}, current: "medium"},
			{id: "gemini-4-hydrogen", label: "Gemini 4 Hydrogen",
				efforts: []string{"low", "medium", "high", "xhigh"}, current: "medium"},
			{id: "gemini-pro-orchestrator-g1-pro", label: "Gemini Pro Orchestrator", unobserved: true},
			{id: "gemini-3.8-flash", label: "Gemini 3.8 Flash",
				efforts: []string{"low", "medium", "high"}, current: "high"},
			{id: "claude-opus-5-5", label: "Claude Opus 5.5",
				efforts: []string{"low", "medium", "high"}, current: "medium"},
			{id: "claude-sonnet-5-5", label: "Claude Sonnet 5.5",
				efforts: []string{"low", "high"}, current: "high"},
			{id: "gpt-oss-120b-medium", label: "GPT-OSS 120B",
				efforts: []string{"low", "medium", "high"}, current: "medium"},
		}
		modelOption := func(current string) acp.SessionConfigOption {
			values := make([]acp.SessionConfigOptionValue, 0, len(logicalModels)+2)
			for _, model := range logicalModels {
				values = append(values, acp.SessionConfigOptionValue{Value: model.id, Label: model.label})
			}
			// Picker noise real providers repeat: the row set must stay deduplicated and blank-free.
			values = append(values,
				acp.SessionConfigOptionValue{Value: logicalModels[0].id, Label: logicalModels[0].label},
				acp.SessionConfigOptionValue{Value: "  ", Label: "Blank"},
			)
			return acp.SessionConfigOption{
				ID: "model", Label: "Model", Category: "model",
				Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: current, Values: values,
			}
		}
		thoughtLevel := func(current string, efforts []string) acp.SessionConfigOption {
			values := make([]acp.SessionConfigOptionValue, 0, len(efforts))
			for _, effort := range efforts {
				values = append(values, acp.SessionConfigOptionValue{Value: effort})
			}
			return acp.SessionConfigOption{
				ID: "thought_level", Label: "Thinking", Category: "thought_level",
				Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: current, Values: values,
			}
		}
		probe := &fakeACPModelProbe{
			options: []acp.SessionConfigOption{
				modelOption("gemini-4-argon"),
				thoughtLevel("medium", logicalModels[0].efforts),
			},
			models: make(map[string][]acp.SessionConfigOption, len(logicalModels)),
			modelErrors: map[string]error{
				"gemini-pro-orchestrator-g1-pro": errors.New("thinking levels unavailable"),
			},
		}
		for _, model := range logicalModels {
			if model.unobserved {
				continue
			}
			options := []acp.SessionConfigOption{modelOption(model.id)}
			if len(model.efforts) > 0 {
				options = append(options, thoughtLevel(model.current, model.efforts))
			}
			probe.models[model.id] = options
		}
		builtin := compozyconfig.BuiltinProviders()[liveSourcesAgyKey]
		if builtin.Models.Default != "" || len(builtin.Models.Curated) != 0 {
			t.Fatalf("builtin agy models = %#v, want no static seed", builtin.Models)
		}
		if strings.TrimSpace(builtin.RuntimeProvider) != "" {
			t.Fatalf("builtin agy runtime provider = %q, want no cross-provider merge", builtin.RuntimeProvider)
		}
		source := newLiveSourceForTest(t, liveSourcesAgyKey, builtin, &LiveProviderSourcesConfig{
			BaseEnv: []string{
				"PATH=/bin",
				"HOME=/tmp/operator-home",
				"OPENAI_API_KEY=ambient-secret",
				"GEMINI_API_KEY=ambient-gemini",
			},
			ACPProbe:   probe,
			WorkingDir: t.TempDir(),
		})
		rows, err := source.ListModels(testutil.Context(t), ListOptions{
			ProviderID: liveSourcesAgyKey,
			Now:        testTime(0),
		})
		if err != nil {
			t.Fatalf("ListModels(Agy ACP) error = %v", err)
		}
		wantIDs := make([]string, 0, len(logicalModels))
		for _, model := range logicalModels {
			wantIDs = append(wantIDs, model.id)
		}
		slices.Sort(wantIDs)
		if got := rowModelIDs(rows); !slices.Equal(got, wantIDs) {
			t.Fatalf("row ids = %#v, want the logical native config values %#v", got, wantIDs)
		}
		legacyIDs := make(map[string]struct{}, len(legacyAvailableModels))
		for _, alias := range legacyAvailableModels {
			legacyIDs[alias] = struct{}{}
		}
		for _, row := range rows {
			if row.ProviderID != liveSourcesAgyKey || row.SourceID != SourceKindProviderLiveID(liveSourcesAgyKey) {
				t.Fatalf("row identity = %#v, want agy/provider_live:agy", row)
			}
			if row.Available == nil || !*row.Available {
				t.Fatalf("row %q Available = %v, want true", row.ModelID, row.Available)
			}
			if _, duplicate := legacyIDs[row.ModelID]; duplicate {
				t.Fatalf("row %q duplicates a legacy effort-suffixed transport alias", row.ModelID)
			}
			if row.CostInputPerMillion != nil || row.CostOutputPerMillion != nil ||
				row.CostCacheReadPerMillion != nil || row.CostCacheWritePerMillion != nil ||
				row.CostReasoningPerMillion != nil || row.ContextWindow != nil ||
				row.MaxInputTokens != nil || row.MaxOutputTokens != nil || row.SupportsTools != nil ||
				len(row.TransportBindings) != 0 {
				t.Fatalf("row %q carries inferred capability metadata: %#v", row.ModelID, row)
			}
		}
		for _, model := range logicalModels {
			row := requireModelRow(t, rows, model.id)
			if model.unobserved {
				if len(row.ReasoningEfforts) != 0 || row.SupportsReasoning != nil ||
					row.DefaultReasoningEffort != nil || row.LastError == "" {
					t.Fatalf(
						"unobserved row %q = %#v, want reported unavailable options instead of borrowed levels",
						model.id,
						row,
					)
				}
				continue
			}
			wantEfforts := make([]ReasoningEffort, 0, len(model.efforts))
			for _, effort := range model.efforts {
				wantEfforts = append(wantEfforts, ReasoningEffort(effort))
			}
			if row.SupportsReasoning == nil || !*row.SupportsReasoning ||
				!slices.Equal(row.ReasoningEfforts, wantEfforts) ||
				row.DefaultReasoningEffort == nil ||
				*row.DefaultReasoningEffort != ReasoningEffort(model.current) {
				t.Fatalf(
					"row %q reasoning = %#v, want its own advertised levels %v and %q default",
					model.id,
					row,
					wantEfforts,
					model.current,
				)
			}
			option, ok := modelOptionByID(row.ConfigOptions, "thought_level")
			if !ok || option.Category != "thought_level" {
				t.Fatalf("row %q thought_level option = %#v, want the advertised category", model.id, row.ConfigOptions)
			}
			if got := modelOptionValueIDs(option); !slices.Equal(got, model.efforts) {
				t.Fatalf("row %q thought_level values = %#v, want %v", model.id, got, model.efforts)
			}
			if slices.Contains(model.efforts, "max") {
				t.Fatalf("row %q offers unsupported max", model.id)
			}
		}
		if got := requireModelRow(t, rows, "gemini-4-hydrogen").DisplayName; got != "Gemini 4 Hydrogen" {
			t.Fatalf("Hydrogen display name = %q, want live label", got)
		}
		merged := MergeRows(rows, MergeOptions{ReasoningApply: map[string]bool{liveSourcesAgyKey: true}})
		hydrogen := requireMergedModel(t, merged, liveSourcesAgyKey, "gemini-4-hydrogen")
		if hydrogen.ReasoningApply != string(compozyconfig.ReasoningApplyACPOption) ||
			!hydrogen.ReasoningKnown ||
			!slices.Equal(hydrogen.ReasoningEfforts, []ReasoningEffort{"low", "medium", "high", "xhigh"}) {
			t.Fatalf("merged Hydrogen = %#v, want acp_option with its four advertised levels", hydrogen)
		}
		if !source.BootstrapOnList() {
			t.Fatal("BootstrapOnList() = false, want true")
		}
		req := probe.singleRequest(t)
		if req.ProviderID != liveSourcesAgyKey || req.Command != strings.TrimSpace(builtin.Command) ||
			req.Cwd != source.workingDir {
			t.Fatalf("Agy execution = %#v, want final provider command and working dir", req)
		}
		if firstEnvValue(req.Env, "COMPOZY_PROVIDER") != liveSourcesAgyKey ||
			envValue(req.Env, "OPENAI_API_KEY") != "" || envValue(req.Env, "GEMINI_API_KEY") != "" ||
			envValue(req.Env, "HOME") != "/tmp/operator-home" {
			t.Fatalf("Agy environment leaks or drops operator home: %#v", req.Env)
		}
		// The discovery seam exposes only command/cwd/env/timeout: no prompt,
		// authenticate, tool, or MCP surface exists on the probe request.
		emptyProbe := &fakeACPModelProbe{}
		emptySource := newLiveSourceForTest(t, liveSourcesAgyKey, builtin, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"}, ACPProbe: emptyProbe,
		})
		if _, err := emptySource.ListModels(testutil.Context(t), ListOptions{
			ProviderID: liveSourcesAgyKey,
			Now:        testTime(1),
		}); err == nil || !strings.Contains(err.Error(), "did not advertise") {
			t.Fatalf("ListModels(empty Agy) error = %v, want missing model option", err)
		}

		disabled := false
		disabledProvider := builtin
		disabledProvider.Models.Discovery.Enabled = &disabled
		disabledSource := newLiveSourceForTest(t, liveSourcesAgyKey, disabledProvider, &LiveProviderSourcesConfig{
			BaseEnv:  []string{"PATH=/bin"},
			ACPProbe: probe,
		})
		store := newMemoryStore()
		service := newTestService(t, store, []Source{disabledSource})
		statuses, err := service.Refresh(
			testutil.Context(t),
			RefreshOptions{ProviderID: liveSourcesAgyKey, Force: true, Now: testTime(2)},
		)
		if err != nil {
			t.Fatalf("Refresh(disabled) error = %v", err)
		}
		if status := requireStatus(
			t,
			statuses,
			SourceKindProviderLiveID(liveSourcesAgyKey),
		); status.RefreshState != RefreshStateDisabled {
			t.Fatalf("RefreshState = %q, want disabled", status.RefreshState)
		}
		probe.singleRequest(t)
		models, err := service.ListModels(testutil.Context(t), ListOptions{
			ProviderID: liveSourcesAgyKey,
			View:       CatalogViewAll,
			Now:        testTime(3),
		})
		if err != nil {
			t.Fatalf("ListModels(disabled) error = %v", err)
		}
		if len(models) != 0 {
			t.Fatalf("disabled source published %d synthetic rows, want none", len(models))
		}
	})

	t.Run("Should discover Copilot models and per-model effort from its ACP options", func(t *testing.T) {
		t.Parallel()

		// Shape recorded from an authenticated paid-plan Copilot CLI 1.0.88
		// session/new: a "model" select plus a "reasoning_effort" select in the
		// thought_level category whose values depend on the selected model.
		modelOption := func(current string) acp.SessionConfigOption {
			return acp.SessionConfigOption{
				ID: "model", Label: "Model", Category: "model",
				Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: current,
				Values: []acp.SessionConfigOptionValue{
					{Value: "auto", Label: "Auto"},
					{Value: "gpt-5.6-luna", Label: "GPT-5.6 Luna"},
					{Value: "claude-sonnet-5", Label: "Claude Sonnet 5"},
				},
			}
		}
		effortOption := acp.SessionConfigOption{
			ID: "reasoning_effort", Label: "Reasoning Effort", Category: "thought_level",
			Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "medium",
			Values: []acp.SessionConfigOptionValue{
				{Value: "none"}, {Value: "low"}, {Value: "medium"},
				{Value: "high"}, {Value: "xhigh"}, {Value: "max"},
			},
		}
		sonnetEffort := effortOption
		sonnetEffort.CurrentValueID = "high"
		sonnetEffort.Values = []acp.SessionConfigOptionValue{{Value: "low"}, {Value: "medium"}, {Value: "high"}}
		probe := &fakeACPModelProbe{
			options: []acp.SessionConfigOption{modelOption("gpt-5.6-luna"), effortOption},
			models: map[string][]acp.SessionConfigOption{
				"auto":            {modelOption("auto")},
				"gpt-5.6-luna":    {modelOption("gpt-5.6-luna"), effortOption},
				"claude-sonnet-5": {modelOption("claude-sonnet-5"), sonnetEffort},
			},
		}
		builtin := compozyconfig.BuiltinProviders()[liveSourcesCopilotKey]
		if builtin.Models.Reasoning.Apply != compozyconfig.ReasoningApplyACPOption {
			t.Fatalf("builtin copilot reasoning apply = %q, want acp_option", builtin.Models.Reasoning.Apply)
		}
		source := newLiveSourceForTest(t, liveSourcesCopilotKey, builtin, &LiveProviderSourcesConfig{
			BaseEnv:    []string{"PATH=/bin", "HOME=/tmp/operator-home", "GH_TOKEN=ambient-secret"},
			ACPProbe:   probe,
			WorkingDir: t.TempDir(),
		})
		rows, err := source.ListModels(testutil.Context(t), ListOptions{
			ProviderID: liveSourcesCopilotKey,
			Now:        testTime(0),
		})
		if err != nil {
			t.Fatalf("ListModels(Copilot ACP) error = %v", err)
		}
		if got, want := rowModelIDs(
			rows,
		), []string{
			"auto",
			"claude-sonnet-5",
			"gpt-5.6-luna",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		luna := requireModelRow(t, rows, "gpt-5.6-luna")
		if luna.SupportsReasoning == nil || !*luna.SupportsReasoning ||
			!slices.Equal(luna.ReasoningEfforts, []ReasoningEffort{"none", "low", "medium", "high", "xhigh", "max"}) {
			t.Fatalf("gpt-5.6-luna reasoning = %v %#v, want advertised Copilot efforts", luna.SupportsReasoning,
				luna.ReasoningEfforts)
		}
		if sonnet := requireModelRow(t, rows, "claude-sonnet-5"); sonnet.SupportsReasoning == nil ||
			!*sonnet.SupportsReasoning ||
			!slices.Equal(sonnet.ReasoningEfforts, []ReasoningEffort{"low", "medium", "high"}) {
			t.Fatalf("claude-sonnet-5 reasoning = %v %#v, want its own advertised set", sonnet.SupportsReasoning,
				sonnet.ReasoningEfforts)
		}
		if auto := requireModelRow(t, rows, "auto"); len(auto.ReasoningEfforts) != 0 {
			t.Fatalf("auto efforts = %#v, want none when Copilot advertises no effort for Auto", auto.ReasoningEfforts)
		}
		req := probe.singleRequest(t)
		if req.Command != strings.TrimSpace(builtin.Command) || envValue(req.Env, "GH_TOKEN") != "" {
			t.Fatalf("Copilot discovery request = %#v, want builtin command without ambient tokens", req)
		}

		// A Copilot Free account resolves Auto to one model and advertises no
		// model select; discovery reports that instead of inventing a catalog.
		freeProbe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID: "allow_all", Category: "permissions", Kind: acp.SessionConfigOptionKindSelect,
			CurrentValueID: "off", Values: []acp.SessionConfigOptionValue{{Value: "on"}, {Value: "off"}},
		}}}
		freeSource := newLiveSourceForTest(t, liveSourcesCopilotKey, builtin, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"}, ACPProbe: freeProbe,
		})
		if _, err := freeSource.ListModels(testutil.Context(t), ListOptions{
			ProviderID: liveSourcesCopilotKey,
			Now:        testTime(1),
		}); err == nil || !strings.Contains(err.Error(), "did not advertise a model select option") {
			t.Fatalf("ListModels(Copilot Free) error = %v, want missing model option", err)
		}
	})

	t.Run("Should use configured Pi endpoint only when enabled", func(t *testing.T) {
		t.Parallel()

		server := liveJSONServer(t, func(_ *http.Request) string {
			return `{"data":[{"id":"anthropic/claude-sonnet-4-6"}]}`
		})
		enabled := true
		provider := compozyconfig.ProviderConfig{}
		provider.Models.Discovery.Enabled = &enabled
		provider.Models.Discovery.Endpoint = server.URL
		rows, err := newLiveSourceForTest(t, "pi", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
		}).ListModels(testutil.Context(t), ListOptions{ProviderID: "pi", Now: testTime(0)})
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if got, want := requireSingleRow(t, rows).ModelID, "anthropic/claude-sonnet-4-6"; got != want {
			t.Fatalf("ModelID = %q, want %q", got, want)
		}
	})

	t.Run("Should record live discovery timeout without blocking indefinitely", func(t *testing.T) {
		t.Parallel()

		timeoutObserved := make(chan error, 1)
		provider := compozyconfig.ProviderConfig{}
		provider.Models.Discovery.Endpoint = "https://models.example.test/discovery"
		provider.Models.Discovery.Timeout = "20ms"
		source := newLiveSourceForTest(t, "vercel-ai-gateway", provider, &LiveProviderSourcesConfig{
			BaseEnv: []string{"PATH=/bin"},
			HTTPClient: &http.Client{
				Timeout: time.Second,
				Transport: modelCatalogRoundTripFunc(func(request *http.Request) (*http.Response, error) {
					<-request.Context().Done()
					err := request.Context().Err()
					timeoutObserved <- err
					return nil, err
				}),
			},
		})
		store := newMemoryStore()
		service := newTestService(t, store, []Source{source})

		statuses, err := service.Refresh(
			testutil.Context(t),
			RefreshOptions{ProviderID: "vercel-ai-gateway", Force: true, Now: testTime(0)},
		)
		if !errors.Is(err, ErrAllSourcesFailed) {
			t.Fatalf("Refresh() error = %v, want ErrAllSourcesFailed", err)
		}
		if timeoutErr := <-timeoutObserved; !errors.Is(timeoutErr, context.DeadlineExceeded) {
			t.Fatalf("request context error = %v, want context deadline exceeded", timeoutErr)
		}
		status := requireStatus(t, statuses, "provider_live:vercel-ai-gateway")
		if status.RefreshState != RefreshStateFailed {
			t.Fatalf("RefreshState = %q, want failed", status.RefreshState)
		}
	})
}

func TestLiveProviderRefreshCoalescing(t *testing.T) {
	t.Parallel()

	t.Run("Should coalesce concurrent refreshes for the same provider", func(t *testing.T) {
		t.Parallel()

		source := newBlockingProviderSource("provider_live:codex", "codex")
		service := newTestService(t, newMemoryStore(), []Source{source})
		waiterReached := make(chan struct{}, 1)
		service.onFlightWait = func(string) {
			select {
			case waiterReached <- struct{}{}:
			default:
			}
		}
		ctx := testutil.Context(t)
		var wg sync.WaitGroup
		results := make([][]SourceStatus, 2)
		errs := make([]error, 2)
		startRefresh := func(index int) {
			wg.Go(func() {
				statuses, err := service.Refresh(ctx, RefreshOptions{
					ProviderID: "codex",
					Force:      true,
					Now:        testTime(0),
				})
				results[index] = statuses
				errs[index] = err
			})
		}
		startRefresh(0)
		waitForBlockingProviderSourceStart(t, source.started, "first provider refresh")
		startRefresh(1)
		select {
		case <-waiterReached:
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for second refresh to register as flight waiter")
		}
		source.release()
		wg.Wait()

		for index, err := range errs {
			if err != nil {
				t.Fatalf("Refresh[%d]() error = %v", index, err)
			}
		}
		if got := source.callCount(); got != 1 {
			t.Fatalf("source calls = %d, want 1", got)
		}
		if len(results[0]) != 1 || len(results[1]) != 1 {
			t.Fatalf("statuses = %#v / %#v, want one status each", results[0], results[1])
		}
		if results[0][0].LastRefresh != results[1][0].LastRefresh {
			t.Fatalf("LastRefresh differs: %s vs %s", results[0][0].LastRefresh, results[1][0].LastRefresh)
		}
	})

	t.Run("Should serialize different source scopes without sharing statuses", func(t *testing.T) {
		t.Parallel()

		firstSource := newBlockingProviderSource("provider_live:codex_a", "codex")
		secondSource := newBlockingProviderSource("provider_live:codex_b", "codex")
		service := newTestService(t, newMemoryStore(), []Source{firstSource, secondSource})
		ctx := testutil.Context(t)

		firstDone := make(chan []SourceStatus, 1)
		firstErr := make(chan error, 1)
		go func() {
			statuses, err := service.Refresh(ctx, RefreshOptions{
				ProviderID: "codex",
				SourceID:   firstSource.ID(),
				Force:      true,
				Now:        testTime(0),
			})
			firstDone <- statuses
			firstErr <- err
		}()
		waitForBlockingProviderSourceStart(t, firstSource.started, "first source refresh")

		secondDone := make(chan []SourceStatus, 1)
		secondErr := make(chan error, 1)
		secondRefreshStarted := make(chan struct{})
		go func() {
			close(secondRefreshStarted)
			statuses, err := service.Refresh(ctx, RefreshOptions{
				ProviderID: "codex",
				SourceID:   secondSource.ID(),
				Force:      true,
				Now:        testTime(1),
			})
			secondDone <- statuses
			secondErr <- err
		}()
		waitForBlockingProviderSourceStart(t, secondRefreshStarted, "second source refresh launch")
		assertBlockingProviderSourceNotStarted(t, secondSource.started, "second source before first release")

		firstSource.release()
		waitForBlockingProviderSourceStart(t, secondSource.started, "second source after first release")
		secondSource.release()

		firstStatuses := <-firstDone
		if err := <-firstErr; err != nil {
			t.Fatalf("first Refresh() error = %v", err)
		}
		secondStatuses := <-secondDone
		if err := <-secondErr; err != nil {
			t.Fatalf("second Refresh() error = %v", err)
		}
		if got, want := requireStatus(t, firstStatuses, firstSource.ID()).SourceID, firstSource.ID(); got != want {
			t.Fatalf("first status source = %q, want %q", got, want)
		}
		if got, want := requireStatus(t, secondStatuses, secondSource.ID()).SourceID, secondSource.ID(); got != want {
			t.Fatalf("second status source = %q, want %q", got, want)
		}
		if got := firstSource.callCount(); got != 1 {
			t.Fatalf("first source calls = %d, want 1", got)
		}
		if got := secondSource.callCount(); got != 1 {
			t.Fatalf("second source calls = %d, want 1", got)
		}
	})

	t.Run("Should keep stale fallback error text stable and redact details separately", func(t *testing.T) {
		t.Parallel()

		err := &StaleFallbackError{
			SourceID: "provider_live:codex",
			Err:      errors.New("upstream failure sk-secret-value"),
		}
		if got := err.Error(); strings.Contains(got, "sk-secret-value") {
			t.Fatalf("Error() = %q, want stable redacted context", got)
		}
		if got := sourceErrorText(err); strings.Contains(got, "sk-secret-value") {
			t.Fatalf("sourceErrorText() = %q, want redacted upstream details", got)
		}
		if got := sourceErrorText(err); !strings.Contains(got, "[REDACTED]") {
			t.Fatalf("sourceErrorText() = %q, want redaction marker", got)
		}
	})
}

// TestLiveProviderSourceRegistration verifies provider configuration and account-scoped source registration.
func TestLiveProviderSourceRegistration(t *testing.T) {
	t.Parallel()

	t.Run("Should exclude a resolvable disabled provider from live refresh", func(t *testing.T) {
		t.Parallel()

		var requests atomic.Int64
		server := liveJSONServer(t, func(_ *http.Request) string {
			requests.Add(1)
			return `{"models":[{"name":"available"}]}`
		})
		cfg := &compozyconfig.Config{Providers: map[string]compozyconfig.ProviderConfig{
			"ollama": {
				Command:  "ollama-acp",
				AuthMode: compozyconfig.ProviderAuthModeNone,
				Enabled:  new(false),
				Models: compozyconfig.ProviderModelsConfig{
					Discovery: compozyconfig.ProviderModelsDiscoveryConfig{Enabled: new(true), Endpoint: server.URL},
				},
			},
		}}
		if _, err := cfg.ResolveProvider("ollama"); err != nil {
			t.Fatalf("ResolveProvider(ollama) error = %v, want resolvable disabled provider", err)
		}
		sources, err := NewLiveProviderSources(&LiveProviderSourcesConfig{Providers: cfg.Providers})
		if err != nil {
			t.Fatalf("NewLiveProviderSources() error = %v", err)
		}
		sourceID := SourceKindProviderLiveID("ollama")
		ollamaSources := slices.DeleteFunc(sources, func(source Source) bool { return source.ID() != sourceID })
		if len(ollamaSources) != 0 {
			t.Errorf("registered %s for a disabled provider", sourceID)
		}
		service := newTestService(t, newMemoryStore(), ollamaSources)
		for _, providerID := range []string{"", "ollama"} {
			statuses, err := service.Refresh(t.Context(), RefreshOptions{
				ProviderID: providerID, Force: true, Now: testTime(0),
			})
			if err != nil || len(statuses) != 0 {
				t.Errorf("Refresh(%q) = %#v, %v, want no live statuses or error", providerID, statuses, err)
			}
		}
		if got := requests.Load(); got != 0 {
			t.Errorf("discovery requests = %d, want 0", got)
		}
	})

	t.Run("Should discover overlay models with its own execution and transport identity", func(t *testing.T) {
		t.Parallel()
		const overlay = "claude-secondary"
		command := "env CLAUDE_CONFIG_DIR=/account-secondary claude-acp"
		probe := &fakeACPModelProbe{options: []acp.SessionConfigOption{{
			ID: "model", Category: "model", Kind: acp.SessionConfigOptionKindSelect,
			Values: []acp.SessionConfigOptionValue{{Value: "haiku", Label: "Haiku 4.5"}},
		}}}
		providers := map[string]compozyconfig.ProviderConfig{overlay: {
			RuntimeProvider: "claude", Command: command, AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
			Harness: compozyconfig.ProviderHarnessACP,
		}}
		sources, err := NewLiveProviderSources(&LiveProviderSourcesConfig{
			Providers: providers, ACPProbe: probe, BaseEnv: []string{"PATH=/bin", "ANTHROPIC_API_KEY=ambient-secret"},
			WorkingDir: t.TempDir(),
		})
		if err != nil {
			t.Fatal(err)
		}
		var source *LiveProviderSource
		for _, candidate := range sources {
			if candidate.ID() == SourceKindProviderLiveID(overlay) {
				source = candidate.(*LiveProviderSource)
			}
		}
		if source == nil {
			t.Fatal("overlay live source is missing")
		}
		rows, err := source.ListModels(t.Context(), ListOptions{ProviderID: overlay, Now: testTime(0)})
		if err != nil {
			t.Fatal(err)
		}
		row := requireSingleRow(t, rows)
		if row.ProviderID != overlay || row.SourceID != SourceKindProviderLiveID(overlay) ||
			row.ModelID != "claude-haiku-4-5-20251001" {
			t.Fatalf("overlay row = %#v", row)
		}
		assertClaudeTransportBinding(t, row, "haiku")
		request := probe.singleRequest(t)
		if request.ProviderID != overlay || request.Command != command || request.Cwd != source.workingDir {
			t.Fatalf("overlay execution = %#v", request)
		}
		if firstEnvValue(request.Env, "COMPOZY_PROVIDER") != overlay ||
			firstEnvValue(request.Env, "ANTHROPIC_API_KEY") != "" {
			t.Fatalf("overlay environment = %#v", request.Env)
		}
		fingerprint, err := source.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatal(err)
		}
		changedProvider := providers[overlay]
		changedProvider.Command = "env CLAUDE_CONFIG_DIR=/account-other claude-acp"
		clone, changed, err := source.CloneWithProvider(changedProvider)
		if err != nil {
			t.Fatal(err)
		}
		nextFingerprint, err := clone.CatalogExecutionFingerprint()
		if err != nil {
			t.Fatal(err)
		}
		if !changed || fingerprint == nextFingerprint {
			t.Fatal("account command change reused discovery identity")
		}
	})

	t.Run("Should preserve builtin model mappings under a partial provider override", func(t *testing.T) {
		t.Parallel()

		builtin := compozyconfig.BuiltinProviders()["claude"]
		sources, err := NewLiveProviderSources(&LiveProviderSourcesConfig{
			Providers: map[string]compozyconfig.ProviderConfig{
				"claude": {
					AuthMode:     compozyconfig.ProviderAuthModeNone,
					NoneSecurity: compozyconfig.ProviderNoneSecurityLocalTransport,
				},
			},
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSources() error = %v", err)
		}
		for _, source := range sources {
			if source.ID() != SourceKindProviderLiveID("claude") {
				continue
			}
			liveSource, ok := source.(*LiveProviderSource)
			if !ok {
				t.Fatalf("Claude source type = %T, want *LiveProviderSource", source)
			}
			provider := liveSource.providerSnapshot()
			if provider.Models.Default != builtin.Models.Default ||
				len(provider.Models.Curated) != len(builtin.Models.Curated) {
				t.Fatalf("Claude models = %#v, want preserved builtin mappings", provider.Models)
			}
			if provider.Command == "" || provider.EffectiveAuthMode() != compozyconfig.ProviderAuthModeNone {
				t.Fatalf("Claude provider = %#v, want builtin command plus auth override", provider)
			}
			return
		}
		t.Fatal("Claude live source is missing")
	})

	t.Run("Should register core live provider sources", func(t *testing.T) {
		t.Parallel()

		sources, err := NewLiveProviderSources(&LiveProviderSourcesConfig{
			Providers: map[string]compozyconfig.ProviderConfig{
				"ollama": {Command: "ollama serve"},
				"openai": {
					Command:  "openai",
					AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
					CredentialSlots: []compozyconfig.ProviderCredentialSlot{
						{Name: "api_key", TargetEnv: "OPENAI_API_KEY", SecretRef: "env:OPENAI_API_KEY", Required: true},
					},
				},
			},
			BaseEnv: []string{"PATH=/bin"},
		})
		if err != nil {
			t.Fatalf("NewLiveProviderSources() error = %v", err)
		}
		sourceIDs := make([]string, 0, len(sources))
		for _, source := range sources {
			sourceIDs = append(sourceIDs, source.ID())
		}
		for _, want := range []string{
			"provider_live:agy",
			"provider_live:codex",
			"provider_live:cursor",
			"provider_live:claude",
			"provider_live:gemini",
			"provider_live:openrouter",
			"provider_live:vercel-ai-gateway",
			"provider_live:opencode",
			"provider_live:pi",
			"provider_live:ollama",
			"provider_live:openai",
		} {
			if !slices.Contains(sourceIDs, want) {
				t.Fatalf("source ids = %#v, want %q registered", sourceIDs, want)
			}
		}
		var cursorSource *LiveProviderSource
		for _, source := range sources {
			if source.ID() == SourceKindProviderLiveID("cursor") {
				var ok bool
				cursorSource, ok = source.(*LiveProviderSource)
				if !ok {
					t.Fatalf("Cursor live source type = %T, want *LiveProviderSource", source)
				}
				break
			}
		}
		if cursorSource == nil {
			t.Fatal("Cursor live source = nil, want registered source")
		}
		if !cursorSource.BootstrapOnList() {
			t.Fatal("Cursor BootstrapOnList() = false, want pre-session discovery")
		}
		target, targetErr := cursorSource.discoveryTarget(cursorSource.providerSnapshot())
		if targetErr != nil {
			t.Fatalf("Cursor discoveryTarget() error = %v", targetErr)
		}
		if target.kind != liveDiscoveryCommand || target.command != cursorModelsCommand {
			t.Fatalf("Cursor discovery target = %#v, want cursor-agent models command", target)
		}
	})

	t.Run("Should derive default endpoint from versioned base URL", func(t *testing.T) {
		t.Parallel()

		provider := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
		provider.BaseURL = "https://api.openai.test/v1"
		source := newLiveSourceForTest(t, "openai", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{"env:OPENAI_API_KEY": "sk-test"},
		})
		target, err := source.discoveryTarget(source.providerSnapshot())
		if err != nil {
			t.Fatalf("discoveryTarget() error = %v", err)
		}
		if got, want := target.endpoint, "https://api.openai.test/v1/models"; got != want {
			t.Fatalf("endpoint = %q, want %q", got, want)
		}
		if got, want := source.ProviderIDs(), []string{"openai"}; !slices.Equal(got, want) {
			t.Fatalf("ProviderIDs() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should retain an owned provider config snapshot", func(t *testing.T) {
		t.Parallel()

		enabled := true
		hidden := false
		provider := boundSecretProvider("OPENAI_API_KEY", "env:OPENAI_API_KEY")
		provider.Models.Discovery.Enabled = &enabled
		provider.Models.Discovery.Endpoint = "https://api.openai.test/v1/models"
		provider.Models.Curated = []compozyconfig.ProviderModelConfig{{
			ID:     "gpt-test",
			Hidden: &hidden,
		}}
		source := newLiveSourceForTest(t, "openai", provider, &LiveProviderSourcesConfig{
			BaseEnv:        []string{"PATH=/bin"},
			SecretResolver: mapSecretResolver{"env:OPENAI_API_KEY": "sk-test"},
		})
		enabled = false
		hidden = true
		provider.Models.Discovery.Endpoint = "https://mutated.invalid/models"

		target, err := source.discoveryTarget(source.providerSnapshot())
		if err != nil {
			t.Fatalf("discoveryTarget() error = %v", err)
		}
		if got, want := target.endpoint, "https://api.openai.test/v1/models"; got != want {
			t.Fatalf("snapshot discovery endpoint = %q, want %q", got, want)
		}
		model := source.provider.Models.Curated[0]
		if model.Hidden == nil || *model.Hidden {
			t.Fatalf("snapshot curated hidden = %v, want false", model.Hidden)
		}
	})
}

func TestLiveProviderParsingHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should parse object map model payload", func(t *testing.T) {
		t.Parallel()

		rows, err := parseLiveModelPayload(
			"custom",
			[]byte(
				`{"model-a":{"display_name":"Model A","supports_tools":true,"pricing":{"cache_read":0.0000005,"cache_write":0.000003,"reasoning":0.000004}},`+
					`"model-b":{`+
					`"name":"Model B",`+
					`"reasoning_efforts":["minimal","invalid effort","high"],`+
					`"default_reasoning_effort":"high"`+
					`}}`,
			),
			testTime(0),
		)
		if err != nil {
			t.Fatalf("parseLiveModelPayload() error = %v", err)
		}
		if got, want := rowModelIDs(rows), []string{"model-a", "model-b"}; !slices.Equal(got, want) {
			t.Fatalf("row ids = %#v, want %#v", got, want)
		}
		if rows[0].SupportsTools == nil || !*rows[0].SupportsTools {
			t.Fatalf("SupportsTools = %v, want true", rows[0].SupportsTools)
		}
		if rows[0].CostCacheReadPerMillion == nil || *rows[0].CostCacheReadPerMillion != 0.5 ||
			rows[0].CostCacheWritePerMillion == nil || *rows[0].CostCacheWritePerMillion != 3 ||
			rows[0].CostReasoningPerMillion == nil || *rows[0].CostReasoningPerMillion != 4 {
			t.Fatalf("live five-rate pricing = %#v, want cache-read 0.5/cache-write 3/reasoning 4", rows[0])
		}
		if !slices.Equal(rows[1].ReasoningEfforts, []ReasoningEffort{ReasoningEffortMinimal, ReasoningEffortHigh}) {
			t.Fatalf("ReasoningEfforts = %#v, want minimal/high", rows[1].ReasoningEfforts)
		}
		if rows[1].DefaultReasoningEffort == nil || *rows[1].DefaultReasoningEffort != ReasoningEffortHigh {
			t.Fatalf("DefaultReasoningEffort = %v, want high", rows[1].DefaultReasoningEffort)
		}
	})

	t.Run("Should reject empty live payload", func(t *testing.T) {
		t.Parallel()

		_, err := parseLiveModelPayload("custom", []byte("  "), testTime(0))
		if err == nil {
			t.Fatal("parseLiveModelPayload(empty) error = nil, want error")
		}
	})

	t.Run("Should reject Cursor output without parseable model rows", func(t *testing.T) {
		t.Parallel()

		_, err := parseCursorModelRows("cursor", "Available models\n\nTip: use --model <id>", testTime(0))
		if err == nil || !strings.Contains(err.Error(), "cursor model command returned no model rows") {
			t.Fatalf("parseCursorModelRows() error = %v, want missing model rows", err)
		}
	})
}

func TestLiveDiscoverySupportTypes(t *testing.T) {
	t.Parallel()

	t.Run("Should invalidate only Claude model mapping inputs", func(t *testing.T) {
		t.Parallel()

		claude := compozyconfig.BuiltinProviders()[liveSourcesClaudeKey]
		claudeSource := newLiveSourceForTest(t, liveSourcesClaudeKey, claude, &LiveProviderSourcesConfig{})
		metadataOnly := compozyconfig.CloneProviderConfig(claude)
		metadataOnly.Models.Curated[0].DisplayName = "Metadata-only label"
		if _, changed, err := claudeSource.CloneWithProvider(metadataOnly); err != nil {
			t.Fatalf("CloneWithProvider(Claude metadata) error = %v", err)
		} else if changed {
			t.Fatal("CloneWithProvider(Claude metadata) changed = true, want false")
		}

		mapping := compozyconfig.CloneProviderConfig(claude)
		mapping.Models.Curated[0].ID = "claude-remapped-model"
		if _, changed, err := claudeSource.CloneWithProvider(mapping); err != nil {
			t.Fatalf("CloneWithProvider(Claude mapping) error = %v", err)
		} else if !changed {
			t.Fatal("CloneWithProvider(Claude mapping) changed = false, want true")
		}

		cursor := compozyconfig.BuiltinProviders()[liveSourcesCursorKey]
		cursorSource := newLiveSourceForTest(t, liveSourcesCursorKey, cursor, &LiveProviderSourcesConfig{})
		cursorMetadata := compozyconfig.CloneProviderConfig(cursor)
		cursorMetadata.Models.Curated = append(cursorMetadata.Models.Curated, compozyconfig.ProviderModelConfig{
			ID: "metadata-only",
		})
		if _, changed, err := cursorSource.CloneWithProvider(cursorMetadata); err != nil {
			t.Fatalf("CloneWithProvider(Cursor metadata) error = %v", err)
		} else if changed {
			t.Fatal("CloneWithProvider(Cursor metadata) changed = true, want false")
		}
	})

	t.Run("Should apply the live refresh TTL without adding provider config state", func(t *testing.T) {
		t.Parallel()

		provider := compozyconfig.BuiltinProviders()["cursor"]
		defaultSource := newLiveSourceForTest(t, "cursor", provider, &LiveProviderSourcesConfig{})
		if got, want := defaultSource.TTL(), DefaultLiveDiscoveryTTL; got != want {
			t.Fatalf("TTL() = %s, want %s", got, want)
		}

		customTTL := 37 * time.Second
		customSource := newLiveSourceForTest(t, "cursor", provider, &LiveProviderSourcesConfig{
			RefreshTTL: customTTL,
		})
		if got := customSource.TTL(); got != customTTL {
			t.Fatalf("TTL() = %s, want %s", got, customTTL)
		}
	})

	t.Run("Should resolve env secret refs", func(t *testing.T) {
		t.Parallel()

		resolver := EnvSecretResolver{LookupEnv: func(key string) (string, bool) {
			return map[string]string{"OPENAI_API_KEY": "sk-env"}[key], key == "OPENAI_API_KEY"
		}}
		value, err := resolver.ResolveRef(testutil.Context(t), "env:OPENAI_API_KEY")
		if err != nil {
			t.Fatalf("ResolveRef() error = %v", err)
		}
		if value != "sk-env" {
			t.Fatalf("value = %q, want sk-env", value)
		}
	})

	t.Run("Should reject unsupported secret refs", func(t *testing.T) {
		t.Parallel()

		_, err := (EnvSecretResolver{}).ResolveRef(testutil.Context(t), "vault:providers/openai/api_key")
		if !errors.Is(err, vault.ErrUnsupportedSecretRef) {
			t.Fatalf("ResolveRef(vault) error = %v, want ErrUnsupportedSecretRef", err)
		}
	})

	t.Run("Should capture a large native catalog without truncating its final record", func(t *testing.T) {
		t.Parallel()
		result, err := (ExecDiscoveryCommandExecutor{}).RunDiscoveryCommand(
			t.Context(),
			DiscoveryCommandRequest{
				ProviderID: "helper",
				Command:    os.Args[0],
				Args:       []string{"-test.run=TestLiveDiscoveryHelperProcess"},
				Env:        append(os.Environ(), "COMPOZY_LIVE_DISCOVERY_HELPER=large"),
				Timeout:    time.Second,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		want := `[{"id":"` + strings.Repeat("x", 600000) + `"}]`
		if result.Stdout != want || result.ExitCode != 0 {
			t.Fatalf("captured %d bytes, want %d, exit %d", len(result.Stdout), len(want), result.ExitCode)
		}
	})

	t.Run("Should end a helper that holds the error pipe after the deadline", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		started := time.Now()
		_, err := (ExecDiscoveryCommandExecutor{}).RunDiscoveryCommand(ctx, DiscoveryCommandRequest{
			Command: "/bin/sh", Args: []string{"-c", "sleep 60 & wait"}, Dir: t.TempDir(),
		})
		if elapsed := time.Since(started); !errors.Is(err, context.DeadlineExceeded) || elapsed > 30*time.Second {
			t.Fatalf("RunDiscoveryCommand() = %v after %s, want its deadline", err, elapsed)
		}
	})

	t.Run("Should keep the output of a command that leaves a helper", func(t *testing.T) {
		t.Parallel()
		result, err := (ExecDiscoveryCommandExecutor{}).RunDiscoveryCommand(t.Context(), DiscoveryCommandRequest{
			Command: "/bin/sh", Args: []string{"-c", "printf catalog; sleep 5 &"}, Dir: t.TempDir(),
		})
		if err != nil || result.Stdout != "catalog" || result.ExitCode != 0 {
			t.Fatalf("RunDiscoveryCommand() = %+v, %v, want the complete output", result, err)
		}
	})
}

func TestLiveDiscoveryHelperProcess(t *testing.T) {
	t.Run("Should serve ACP discovery responses", func(t *testing.T) {
		mode := os.Getenv("COMPOZY_LIVE_DISCOVERY_HELPER")
		if mode != "auth-required" && mode != "copilot-duplicate-model" && mode != "deferred-acp-catalog" {
			return
		}
		const copilotModelOptions = `[{"id":"model","name":"Model","category":"model","type":"select",` +
			`"currentValue":%q,"options":[` +
			`{"group":"recommended","name":"Recommended","options":[{"value":"auto","name":"Auto"}]},` +
			`{"group":"all","name":"All","options":[{"value":"auto","name":"Duplicate Auto"},` +
			`{"value":"claude-sonnet-5","name":"Claude Sonnet 5"}]}]}]`
		deferredModelOptions := func(current string, includeLate bool) string {
			late := ""
			if includeLate {
				late = `,{"value":"catalog-late-model","name":"catalog-late-model"}`
			}
			return fmt.Sprintf(
				`[{"id":"model","name":"Model","category":"model","type":"select",`+
					`"currentValue":%q,"options":[{"value":"new-model","name":"new-model"},`+
					`{"value":"other-model","name":"other-model"}%s]}]`,
				current,
				late,
			)
		}
		var writeMu sync.Mutex
		write := func(format string, args ...any) error {
			writeMu.Lock()
			defer writeMu.Unlock()
			_, err := fmt.Fprintf(os.Stdout, format, args...)
			return err
		}
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			var request struct {
				ID     json.RawMessage
				Method string
				Params struct{ Value string }
			}
			if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
				t.Fatal(err)
			}
			var payload string
			switch request.Method {
			case "initialize":
				payload = `"result":{"protocolVersion":1,"agentCapabilities":{},"authMethods":[]}`
			case "session/new":
				switch mode {
				case "auth-required":
					payload = `"error":{"code":-32000,"message":"Authentication required"}`
				case "deferred-acp-catalog":
					payload = `"result":{"sessionId":"inspection","configOptions":` +
						deferredModelOptions("new-model", false) + `}`
				default:
					payload = `"result":{"sessionId":"inspection","configOptions":` +
						fmt.Sprintf(copilotModelOptions, "auto") + `}`
				}
			case "session/set_config_option":
				if mode == "deferred-acp-catalog" {
					payload = `"result":{"configOptions":` +
						deferredModelOptions(request.Params.Value, true) + `}`
				} else {
					payload = `"result":{"configOptions":` +
						fmt.Sprintf(copilotModelOptions, request.Params.Value) + `}`
				}
			default:
				continue
			}
			if err := write(
				"{\"jsonrpc\":\"2.0\",\"id\":%s,%s}\n",
				request.ID,
				payload,
			); err != nil {
				t.Fatal(err)
			}
			if request.Method == "session/new" && mode == "deferred-acp-catalog" {
				go func() {
					time.Sleep(150 * time.Millisecond)
					if err := write(
						"{\"jsonrpc\":\"2.0\",\"method\":\"session/update\",\"params\":{"+
							"\"sessionId\":\"inspection\",\"update\":{"+
							"\"sessionUpdate\":\"config_option_update\",\"configOptions\":%s}}}\n",
						deferredModelOptions("new-model", true),
					); err != nil {
						// Best-effort diagnostic: inspection may already have closed stdout.
						fmt.Fprintf(os.Stderr, "write deferred catalog update: %v\n", err)
					}
				}()
			}
		}
		if err := scanner.Err(); err != nil {
			t.Fatal(err)
		}
		os.Exit(0)
	})
	t.Run("Should emit the subprocess discovery fixture", func(t *testing.T) {
		mode := os.Getenv("COMPOZY_LIVE_DISCOVERY_HELPER")
		if mode != "large" {
			return
		}
		payload := `[{"id":"` + strings.Repeat("x", 600000) + `"}]`
		if _, err := fmt.Fprint(os.Stdout, payload); err != nil {
			t.Fatalf("Fprint(stdout) error = %v", err)
		}
		os.Exit(0)
	})
}

func TestStdioOpenCodeV2Probe(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should launch disposable serve server and fetch settled models through loopback Basic Auth",
		func(t *testing.T) {
			t.Parallel()

			req, logPath, workDir := newOpenCodeV2ProbeHelperRequest(
				t, "happy", 5*time.Second,
				"OPENCODE_SERVER_PASSWORD=inherited-password",
				"OPENCODE_SERVER_USERNAME=inherited-user",
			)
			probe := StdioOpenCodeV2Probe{}
			body, err := probe.FetchModels(testutil.Context(t), req)
			if err != nil {
				t.Fatalf("FetchModels() error = %v", err)
			}
			rows, err := parseOpenCodeV2ModelRows("opencode", body, testTime(0))
			if err != nil || len(rows) != 1 || rows[0].ModelID != "opencode-go/probe-model" ||
				rows[0].DisplayName != "Probe model" ||
				rows[0].ContextWindow == nil || *rows[0].ContextWindow != 1000 ||
				rows[0].SupportsTools == nil || !*rows[0].SupportsTools ||
				!slices.Equal(rows[0].ReasoningEfforts, []ReasoningEffort{"low", "high"}) {
				t.Fatalf("FetchModels() body = %q, rows = %#v, error = %v", body, rows, err)
			}

			lines := readOpenCodeV2HelperLog(t, logPath)
			argsJSON := openCodeV2HelperLogValue(t, lines, "args=")
			var gotArgs []string
			if err := json.Unmarshal([]byte(argsJSON), &gotArgs); err != nil {
				t.Fatalf("unmarshal helper args %q error = %v", argsJSON, err)
			}
			wantArgs := append(slices.Clone(req.Args), "serve", "--stdio", "--port", "0")
			if !slices.Equal(gotArgs, wantArgs) {
				t.Fatalf("helper args = %#v, want %#v", gotArgs, wantArgs)
			}
			assertOpenCodeV2HelperSameDir(t, openCodeV2HelperLogValue(t, lines, "cwd="), workDir)
			if got := openCodeV2HelperLogValue(t, lines, "env_marker="); got != "preserved" {
				t.Fatalf("helper filtered env = %q, want preserved", got)
			}
			if got := openCodeV2HelperLogValue(t, lines, "env_username="); got != "opencode" {
				t.Fatalf("helper OPENCODE_SERVER_USERNAME = %q, want opencode", got)
			}
			firstPassword := openCodeV2HelperLogValue(t, lines, "env_password=")
			if firstPassword == "" || firstPassword == "inherited-password" {
				t.Fatalf("helper OPENCODE_SERVER_PASSWORD = %q, want fresh value overriding inherited", firstPassword)
			}
			pluginLines := openCodeV2HelperRequestLines(lines, "/api/plugin")
			if len(pluginLines) != 3 {
				t.Fatalf("plugin requests = %d, want initial empty polls then ready: %#v", len(pluginLines), lines)
			}
			for _, line := range pluginLines {
				assertOpenCodeV2HelperRequestLine(t, line, workDir)
			}
			modelLines := openCodeV2HelperRequestLines(lines, "/api/model")
			if len(modelLines) != 1 {
				t.Fatalf("model requests = %d, want exactly one: %#v", len(modelLines), lines)
			}
			assertOpenCodeV2HelperRequestLine(t, modelLines[0], workDir)
			if got := openCodeV2HelperLogValue(t, lines, "plugin_polls="); got != "3" {
				t.Fatalf("helper plugin_polls = %q, want 3", got)
			}
			if got := openCodeV2HelperLogValue(t, lines, "model_calls="); got != "1" {
				t.Fatalf("helper model_calls = %q, want 1", got)
			}
			if len(openCodeV2HelperLogValues(lines, "exited-cleanly")) != 1 {
				t.Fatalf("helper did not exit cleanly after stdin EOF: %#v", lines)
			}
			pid, err := strconv.Atoi(openCodeV2HelperLogValue(t, lines, "pid="))
			if err != nil {
				t.Fatalf("parse helper pid error = %v", err)
			}
			waitForOpenCodeV2ProcessGone(t, pid, 2*time.Second)

			if _, err := probe.FetchModels(testutil.Context(t), req); err != nil {
				t.Fatalf("FetchModels(second) error = %v", err)
			}
			secondLines := readOpenCodeV2HelperLog(t, logPath)
			passwords := openCodeV2HelperLogValues(secondLines, "env_password=")
			if len(passwords) != 2 || passwords[0] == passwords[1] || slices.Contains(passwords, "inherited-password") {
				t.Fatalf("ephemeral passwords = %#v, want two distinct fresh values", passwords)
			}
			if got := len(openCodeV2HelperLogValues(secondLines, "exited-cleanly")); got != 2 {
				t.Fatalf("clean helper exits = %d, want 2: %#v", got, secondLines)
			}
		},
	)

	t.Run("Should fall through to model when plugin returns 404", func(t *testing.T) {
		t.Parallel()

		req, logPath, workDir := newOpenCodeV2ProbeHelperRequest(t, "plugin-404", 3*time.Second)
		body, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
		if err != nil {
			t.Fatalf("FetchModels() error = %v", err)
		}
		rows, err := parseOpenCodeV2ModelRows("opencode", body, testTime(0))
		if err != nil || len(rows) != 1 || rows[0].ModelID != "opencode-go/probe-model" {
			t.Fatalf("FetchModels() body = %q, rows = %#v, error = %v", body, rows, err)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		if got := len(openCodeV2HelperRequestLines(lines, "/api/plugin")); got != 1 {
			t.Fatalf("plugin requests = %d, want 1 for 404 fallback", got)
		}
		modelLines := openCodeV2HelperRequestLines(lines, "/api/model")
		if len(modelLines) != 1 {
			t.Fatalf("model requests = %d, want 1", len(modelLines))
		}
		assertOpenCodeV2HelperRequestLine(t, modelLines[0], workDir)
	})

	t.Run("Should reject plugin readiness failures", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name string
			mode string
			want string
		}{
			{
				name: "plugin 500",
				mode: "plugin-500",
				want: "model catalog: OpenCode v2 plugin readiness check failed: HTTP 500",
			},
			{
				name: "malformed plugin JSON",
				mode: "plugin-malformed",
				want: "model catalog: OpenCode v2 plugin readiness check failed: malformed readiness response",
			},
		} {
			t.Run("Should fail on "+tc.name, func(t *testing.T) {
				t.Parallel()

				req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, tc.mode, 3*time.Second)
				_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
				if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
					t.Fatalf("FetchModels() error = %v, want prefix %q", err, tc.want)
				}
				lines := readOpenCodeV2HelperLog(t, logPath)
				if got := len(openCodeV2HelperRequestLines(lines, "/api/plugin")); got != 1 {
					t.Fatalf("plugin requests = %d, want 1", got)
				}
				if got := len(openCodeV2HelperRequestLines(lines, "/api/model")); got != 0 {
					t.Fatalf("model requests = %d, want 0 after plugin failure", got)
				}
			})
		}
	})

	t.Run("Should reject model request status failures and return malformed bodies to the parser", func(t *testing.T) {
		t.Parallel()

		t.Run("Should fail on model 500", func(t *testing.T) {
			t.Parallel()

			req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, "model-500", 3*time.Second)
			_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
			want := "model catalog: OpenCode v2 model request failed: HTTP 500"
			if err == nil || err.Error() != want {
				t.Fatalf("FetchModels() error = %v, want %q", err, want)
			}
			lines := readOpenCodeV2HelperLog(t, logPath)
			if got := len(openCodeV2HelperRequestLines(lines, "/api/model")); got != 1 {
				t.Fatalf("model requests = %d, want 1", got)
			}
		})

		t.Run("Should return malformed model body for parser rejection", func(t *testing.T) {
			t.Parallel()

			req, _, _ := newOpenCodeV2ProbeHelperRequest(t, "model-malformed", 3*time.Second)
			body, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
			if err != nil || body != "{oops" {
				t.Fatalf("FetchModels() = %q, %v, want malformed body without probe error", body, err)
			}
			rows, err := parseOpenCodeV2ModelRows("opencode", body, testTime(0))
			if err == nil || err.Error() != "model catalog: invalid OpenCode v2 model payload" || len(rows) != 0 {
				t.Fatalf("parseOpenCodeV2ModelRows() = %#v, %v, want invalid payload", rows, err)
			}
		})
	})

	t.Run("Should reject invalid loopback URL handshakes", func(t *testing.T) {
		t.Parallel()

		for _, rawURL := range []string{
			"https://127.0.0.1:43210",
			"http://192.0.2.10:43210",
			"http://127.0.0.1",
			"http://127.0.0.1:0",
			"http://127.0.0.1:65536",
			"http://user:pass@127.0.0.1:43210",
			"http://127.0.0.1:43210/extra",
			"http://127.0.0.1:43210?x=1",
			"ftp://localhost:43210",
		} {
			t.Run("Should reject URL "+rawURL, func(t *testing.T) {
				t.Parallel()

				req, _, _ := newOpenCodeV2ProbeHelperRequest(
					t, "invalid-url", 2*time.Second,
					"COMPOZY_OPENCODE_V2_HELPER_URL="+rawURL,
				)
				_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
				if err == nil || err.Error() != "model catalog: OpenCode v2 server reported an invalid URL" {
					t.Fatalf("FetchModels() error = %v, want invalid URL", err)
				}
			})
		}
	})

	t.Run("Should redact missing URL stderr and replace inherited credentials", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(
			t, "exit-before-url", 2*time.Second,
			"OPENCODE_SERVER_PASSWORD=inherited-password",
			"OPENCODE_SERVER_USERNAME=inherited-user",
			"OPENAI_API_KEY=inherited-api-key",
		)
		_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
		prefix := "model catalog: OpenCode v2 server did not report a loopback URL"
		if err == nil || !strings.HasPrefix(err.Error(), prefix) {
			t.Fatalf("FetchModels() error = %v, want prefix %q", err, prefix)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		password := openCodeV2HelperLogValue(t, lines, "env_password=")
		if password == "" || password == "inherited-password" {
			t.Fatalf("child password = %q, want fresh value overriding inherited", password)
		}
		if got := openCodeV2HelperLogValue(t, lines, "env_username="); got != "opencode" {
			t.Fatalf("child username = %q, want opencode", got)
		}
		if !strings.Contains(err.Error(), "[REDACTED]") {
			t.Fatalf("FetchModels() error = %q, want redacted stderr detail", err)
		}
		for _, secret := range []string{
			password,
			"inherited-password",
			"inherited-user",
			"inherited-api-key",
			"sentinel-secret",
		} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("FetchModels() error leaks %q: %v", secret, err)
			}
		}
		for _, arg := range req.Args {
			if strings.Contains(arg, "inherited-password") || strings.Contains(arg, "inherited-user") ||
				strings.Contains(arg, password) {
				t.Fatalf("credentials leaked into args: %#v", req.Args)
			}
		}
	})

	t.Run("Should refuse redirects without following or forwarding credentials", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name string
			mode string
			want string
		}{
			{
				name: "plugin redirect",
				mode: "redirect-plugin",
				want: "model catalog: OpenCode v2 plugin readiness check failed: HTTP 302",
			},
			{
				name: "model redirect",
				mode: "redirect-model",
				want: "model catalog: OpenCode v2 model request failed: HTTP 302",
			},
		} {
			t.Run("Should refuse "+tc.name, func(t *testing.T) {
				t.Parallel()

				req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, tc.mode, 3*time.Second)
				_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
				if err == nil || err.Error() != tc.want {
					t.Fatalf("FetchModels() error = %v, want %q", err, tc.want)
				}
				lines := readOpenCodeV2HelperLog(t, logPath)
				if got := len(openCodeV2HelperLogValues(lines, "redirect-target=hit")); got != 0 {
					t.Fatalf("redirect target was followed: %#v", lines)
				}
				if tc.mode == "redirect-plugin" &&
					len(openCodeV2HelperRequestLines(lines, "/api/model")) != 0 {
					t.Fatalf("model requested after refused plugin redirect: %#v", lines)
				}
			})
		}
	})

	t.Run("Should ignore proxy environment variables for loopback requests", func(t *testing.T) {
		t.Parallel()

		var proxyHits atomic.Int64
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			proxyHits.Add(1)
			w.WriteHeader(http.StatusBadGateway)
		}))
		t.Cleanup(proxy.Close)
		req, _, _ := newOpenCodeV2ProbeHelperRequest(
			t, "happy", 5*time.Second,
			"HTTP_PROXY="+proxy.URL,
			"HTTPS_PROXY="+proxy.URL,
			"ALL_PROXY="+proxy.URL,
			"http_proxy="+proxy.URL,
			"https_proxy="+proxy.URL,
			"all_proxy="+proxy.URL,
		)
		if _, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req); err != nil {
			t.Fatalf("FetchModels() error = %v", err)
		}
		if got := proxyHits.Load(); got != 0 {
			t.Fatalf("proxy requests = %d, want 0", got)
		}
	})

	t.Run("Should cancel a hanging probe and kill its process group within the grace", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, "hang", 0)
		ctx, cancel := context.WithCancel(testutil.Context(t))
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := (StdioOpenCodeV2Probe{}).FetchModels(ctx, req)
			result <- err
		}()
		waitForOpenCodeV2HelperLog(t, logPath, "grandchild_pid=", 5*time.Second)
		cancel()
		started := time.Now()
		var err error
		select {
		case err = <-result:
		case <-time.After(6 * time.Second):
			t.Fatal("FetchModels() did not return after cancellation")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("FetchModels() error = %v, want context.Canceled", err)
		}
		if want := "model catalog: OpenCode v2 discovery canceled: context canceled"; err.Error() != want {
			t.Fatalf("FetchModels() error = %q, want %q", err, want)
		}
		if elapsed := time.Since(started); elapsed < 3*time.Second || elapsed > 5*time.Second {
			t.Fatalf("cleanup elapsed = %s, want bounded by 3s grace", elapsed)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		pid, parseErr := strconv.Atoi(openCodeV2HelperLogValue(t, lines, "pid="))
		if parseErr != nil {
			t.Fatalf("parse helper pid error = %v", parseErr)
		}
		grandchildPID, parseErr := strconv.Atoi(openCodeV2HelperLogValue(t, lines, "grandchild_pid="))
		if parseErr != nil {
			t.Fatalf("parse grandchild pid error = %v", parseErr)
		}
		waitForOpenCodeV2ProcessGone(t, pid, 2*time.Second)
		waitForOpenCodeV2ProcessGone(t, grandchildPID, 2*time.Second)
	})

	t.Run("Should time out a hanging probe and clean up its process group", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, "hang", time.Second)
		started := time.Now()
		_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
		elapsed := time.Since(started)
		want := "model catalog: OpenCode v2 discovery timed out after 1s: context deadline exceeded"
		if !errors.Is(err, context.DeadlineExceeded) || err == nil || err.Error() != want {
			t.Fatalf("FetchModels() error = %v, want %q", err, want)
		}
		if elapsed < time.Second || elapsed > 6*time.Second {
			t.Fatalf("FetchModels() elapsed = %s, want timeout plus bounded cleanup", elapsed)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		if got := openCodeV2HelperLogValue(t, lines, "grandchild_pid="); got != "" {
			grandchildPID, parseErr := strconv.Atoi(got)
			if parseErr != nil {
				t.Fatalf("parse grandchild pid error = %v", parseErr)
			}
			waitForOpenCodeV2ProcessGone(t, grandchildPID, 2*time.Second)
		}
		if got := openCodeV2HelperLogValue(t, lines, "pid="); got != "" {
			pid, parseErr := strconv.Atoi(got)
			if parseErr != nil {
				t.Fatalf("parse helper pid error = %v", parseErr)
			}
			waitForOpenCodeV2ProcessGone(t, pid, 2*time.Second)
		}
	})

	t.Run("Should cancel during plugin polling and kill its process group", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, "hang-plugin", 0)
		ctx, cancel := context.WithCancel(testutil.Context(t))
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := (StdioOpenCodeV2Probe{}).FetchModels(ctx, req)
			result <- err
		}()
		waitForOpenCodeV2HelperLog(t, logPath, "request method=GET path=/api/plugin", 5*time.Second)
		waitForOpenCodeV2HelperLog(t, logPath, "grandchild_pid=", 5*time.Second)
		cancel()
		started := time.Now()
		var err error
		select {
		case err = <-result:
		case <-time.After(6 * time.Second):
			t.Fatal("FetchModels() did not return after cancellation during plugin polling")
		}
		want := "model catalog: OpenCode v2 discovery canceled: context canceled"
		if err == nil || !errors.Is(err, context.Canceled) || err.Error() != want {
			t.Fatalf("FetchModels() error = %v, want %q", err, want)
		}
		if elapsed := time.Since(started); elapsed > 5*time.Second {
			t.Fatalf("cleanup elapsed = %s, want bounded by 3s grace", elapsed)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		if got := len(openCodeV2HelperRequestLines(lines, "/api/plugin")); got == 0 {
			t.Fatalf("plugin requests = 0, want polling before cancellation: %#v", lines)
		}
		if got := len(openCodeV2HelperRequestLines(lines, "/api/model")); got != 0 {
			t.Fatalf("model requests = %d, want 0 after plugin cancellation", got)
		}
		assertOpenCodeV2HelperProcessesGone(t, lines)
	})

	t.Run("Should time out during plugin polling and clean up its process group", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, "hang-plugin", time.Second)
		started := time.Now()
		_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
		elapsed := time.Since(started)
		want := "model catalog: OpenCode v2 discovery timed out after 1s: context deadline exceeded"
		if err == nil || !errors.Is(err, context.DeadlineExceeded) || err.Error() != want {
			t.Fatalf("FetchModels() error = %v, want %q", err, want)
		}
		if elapsed < time.Second || elapsed > 6*time.Second {
			t.Fatalf("FetchModels() elapsed = %s, want timeout plus bounded cleanup", elapsed)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		if got := len(openCodeV2HelperRequestLines(lines, "/api/plugin")); got == 0 {
			t.Fatalf("plugin requests = 0, want polling before timeout: %#v", lines)
		}
		if got := len(openCodeV2HelperRequestLines(lines, "/api/model")); got != 0 {
			t.Fatalf("model requests = %d, want 0 after plugin timeout", got)
		}
		assertOpenCodeV2HelperProcessesGone(t, lines)
	})

	t.Run("Should cancel during model fetch and kill its process group", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, "hang-model", 0)
		ctx, cancel := context.WithCancel(testutil.Context(t))
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := (StdioOpenCodeV2Probe{}).FetchModels(ctx, req)
			result <- err
		}()
		waitForOpenCodeV2HelperLog(t, logPath, "model-stall=flushed", 5*time.Second)
		waitForOpenCodeV2HelperLog(t, logPath, "grandchild_pid=", 5*time.Second)
		cancel()
		started := time.Now()
		var err error
		select {
		case err = <-result:
		case <-time.After(6 * time.Second):
			t.Fatal("FetchModels() did not return after cancellation during model fetch")
		}
		want := "model catalog: OpenCode v2 discovery canceled: context canceled"
		if err == nil || !errors.Is(err, context.Canceled) || err.Error() != want {
			t.Fatalf("FetchModels() error = %v, want %q", err, want)
		}
		if elapsed := time.Since(started); elapsed > 5*time.Second {
			t.Fatalf("cleanup elapsed = %s, want bounded by 3s grace", elapsed)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		if got := len(openCodeV2HelperRequestLines(lines, "/api/plugin")); got == 0 {
			t.Fatalf("plugin requests = 0, want readiness before model fetch: %#v", lines)
		}
		if got := len(openCodeV2HelperRequestLines(lines, "/api/model")); got == 0 {
			t.Fatalf("model requests = 0, want fetch before cancellation: %#v", lines)
		}
		assertOpenCodeV2HelperProcessesGone(t, lines)
	})

	t.Run("Should time out during model fetch and clean up its process group", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(t, "hang-model", time.Second)
		started := time.Now()
		_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
		elapsed := time.Since(started)
		want := "model catalog: OpenCode v2 discovery timed out after 1s: context deadline exceeded"
		if err == nil || !errors.Is(err, context.DeadlineExceeded) || err.Error() != want {
			t.Fatalf("FetchModels() error = %v, want %q", err, want)
		}
		if elapsed < time.Second || elapsed > 6*time.Second {
			t.Fatalf("FetchModels() elapsed = %s, want timeout plus bounded cleanup", elapsed)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		if got := len(openCodeV2HelperRequestLines(lines, "/api/plugin")); got == 0 {
			t.Fatalf("plugin requests = 0, want readiness before model timeout: %#v", lines)
		}
		if got := len(openCodeV2HelperRequestLines(lines, "/api/model")); got == 0 {
			t.Fatalf("model requests = 0, want fetch before timeout: %#v", lines)
		}
		assertOpenCodeV2HelperProcessesGone(t, lines)
	})

	t.Run("Should report missing URL when the server exits while a descendant holds stdout", func(t *testing.T) {
		t.Parallel()

		req, logPath, _ := newOpenCodeV2ProbeHelperRequest(
			t,
			"exit-before-url-open-stdout",
			8*time.Second,
			"OPENCODE_SERVER_PASSWORD=inherited-password",
			"OPENAI_API_KEY=inherited-api-key",
		)
		started := time.Now()
		_, err := (StdioOpenCodeV2Probe{}).FetchModels(testutil.Context(t), req)
		elapsed := time.Since(started)
		prefix := "model catalog: OpenCode v2 server did not report a loopback URL"
		if err == nil || !strings.HasPrefix(err.Error(), prefix) {
			t.Fatalf("FetchModels() error = %v, want prefix %q", err, prefix)
		}
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timed out") {
			t.Fatalf("FetchModels() error = %v, want missing URL instead of timeout", err)
		}
		if elapsed > 6*time.Second {
			t.Fatalf("FetchModels() elapsed = %s, want earlier than the 8s deadline", elapsed)
		}
		lines := readOpenCodeV2HelperLog(t, logPath)
		password := openCodeV2HelperLogValue(t, lines, "env_password=")
		if password == "" || password == "inherited-password" {
			t.Fatalf("child password = %q, want fresh value overriding inherited", password)
		}
		if !strings.Contains(err.Error(), "[REDACTED]") {
			t.Fatalf("FetchModels() error = %q, want redacted stderr detail", err)
		}
		for _, secret := range []string{
			password,
			"inherited-password",
			"inherited-api-key",
			"sentinel-secret",
		} {
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("FetchModels() error leaks %q: %v", secret, err)
			}
		}
		assertOpenCodeV2HelperProcessesGone(t, lines)
	})

	t.Run("Should close pipe handles when the server exits normally", func(t *testing.T) {
		t.Parallel()

		req, _, _ := newOpenCodeV2ProbeHelperRequest(t, "exit-before-url", 5*time.Second)
		opts := (StdioOpenCodeV2Probe{}).options()
		server, err := startOpenCodeV2Server(t.Context(), req, "test-password", opts)
		if err != nil {
			t.Fatalf("startOpenCodeV2Server() error = %v", err)
		}
		t.Cleanup(func() {
			if err := closeOpenCodeV2Files(server.stdin, server.stdout, server.stderr); err != nil {
				t.Errorf("close OpenCode v2 fixture pipes: %v", err)
			}
		})
		select {
		case <-server.waitDone:
		case <-time.After(5 * time.Second):
			t.Fatal("helper did not exit before deadline")
		}
		started := time.Now()
		if err := server.cleanup(t.Context(), opts); err != nil {
			t.Fatalf("cleanup() error = %v", err)
		}
		if elapsed := time.Since(started); elapsed > 500*time.Millisecond {
			t.Fatalf("cleanup() elapsed = %s, want reader completion before readTimer", elapsed)
		}
		for _, handle := range []struct {
			name string
			file *os.File
		}{
			{name: "stdin", file: server.stdin},
			{name: "stdout", file: server.stdout},
			{name: "stderr", file: server.stderr},
		} {
			if err := handle.file.Close(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("%s.Close() error = %v, want os.ErrClosed", handle.name, err)
			}
		}
	})

	t.Run("Should preserve error identity in redacted OpenCode v2 errors", func(t *testing.T) {
		t.Parallel()

		err := json.Unmarshal([]byte("{oops"), &struct{}{})
		if _, ok := errors.AsType[*json.SyntaxError](err); !ok {
			t.Fatalf("expected *json.SyntaxError, got %T: %v", err, err)
		}
		wrapped := openCodeV2RedactedError(
			"model catalog: OpenCode v2 plugin readiness check failed",
			fmt.Errorf("malformed readiness response: secret-token: %w", err),
			"secret-token",
			[]string{"OPENAI_API_KEY=secret-key"},
		)
		if strings.Contains(wrapped.Error(), "secret-token") {
			t.Fatalf("wrapped error leaked secret: %q", wrapped.Error())
		}
		if _, ok := errors.AsType[*json.SyntaxError](wrapped); !ok {
			t.Fatalf("wrapped error lost *json.SyntaxError identity: %T", wrapped)
		}
	})

	t.Run("Should apply default and overridden OpenCode v2 probe budgets", func(t *testing.T) {
		t.Parallel()

		defaults := (StdioOpenCodeV2Probe{}).options()
		if defaults.shutdownGrace != openCodeV2ShutdownGrace ||
			defaults.killWait != openCodeV2KillWait ||
			defaults.stderrLimit != openCodeV2StderrLimit ||
			defaults.pipeDrainTimeout != openCodeV2PipeDrainTimeout ||
			defaults.pluginPollInterval != openCodeV2PluginPollInterval {
			t.Fatalf("default options = %+v", defaults)
		}
		custom := (StdioOpenCodeV2Probe{
			ShutdownGrace:      2 * time.Second,
			KillWait:           3 * time.Second,
			StderrLimit:        1024,
			PipeDrainTimeout:   250 * time.Millisecond,
			PluginPollInterval: 10 * time.Millisecond,
		}).options()
		if custom.shutdownGrace != 2*time.Second ||
			custom.killWait != 3*time.Second ||
			custom.stderrLimit != 1024 ||
			custom.pipeDrainTimeout != 250*time.Millisecond ||
			custom.pluginPollInterval != 10*time.Millisecond {
			t.Fatalf("custom options = %+v", custom)
		}
	})
}

func newOpenCodeV2ProbeHelperRequest(
	t *testing.T,
	mode string,
	timeout time.Duration,
	extraEnv ...string,
) (OpenCodeV2ProbeRequest, string, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}
	workDir := filepath.Join(t.TempDir(), "probe work café & #1")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	logPath := filepath.Join(t.TempDir(), "probe-helper.log")
	env := []string{
		"COMPOZY_OPENCODE_V2_HELPER_MODE=" + mode,
		"COMPOZY_OPENCODE_V2_HELPER_LOG=" + logPath,
		"HOME=" + t.TempDir(),
		"PATH=" + os.Getenv("PATH"),
		"PROBE_FILTERED_ENV=preserved",
	}
	env = append(env, extraEnv...)
	req := OpenCodeV2ProbeRequest{
		ProviderID: "opencode",
		Executable: exe,
		Args:       []string{"-test.run=^TestOpenCodeV2ProbeHelperProcess$", "fixture-base", "--fixture-flag=1"},
		Cwd:        workDir,
		Env:        env,
		Timeout:    timeout,
	}
	return req, logPath, workDir
}

func readOpenCodeV2HelperLog(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(helper log) error = %v", err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func openCodeV2HelperLogValues(lines []string, prefix string) []string {
	var values []string
	for _, line := range lines {
		if value, ok := strings.CutPrefix(line, prefix); ok {
			values = append(values, value)
		}
	}
	return values
}

func openCodeV2HelperLogValue(t *testing.T, lines []string, prefix string) string {
	t.Helper()
	values := openCodeV2HelperLogValues(lines, prefix)
	if len(values) == 0 {
		t.Fatalf("helper log missing %q: %#v", prefix, lines)
	}
	return values[len(values)-1]
}

func openCodeV2HelperRequestLines(lines []string, path string) []string {
	prefix := "request method=GET path=" + path + " "
	var matches []string
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			matches = append(matches, line)
		}
	}
	return matches
}

func assertOpenCodeV2HelperRequestLine(t *testing.T, line string, workDir string) {
	t.Helper()
	if !strings.Contains(line, " auth=true ") || !strings.HasSuffix(line, " directory="+workDir) {
		t.Fatalf("helper request = %q, want authenticated request for %q", line, workDir)
	}
}

func assertOpenCodeV2HelperSameDir(t *testing.T, got string, want string) {
	t.Helper()
	gotInfo, err := os.Stat(got)
	if err != nil {
		t.Fatalf("os.Stat(helper cwd %q) error = %v", got, err)
	}
	wantInfo, err := os.Stat(want)
	if err != nil {
		t.Fatalf("os.Stat(want cwd %q) error = %v", want, err)
	}
	if !os.SameFile(gotInfo, wantInfo) {
		t.Fatalf("helper cwd = %q, want %q", got, want)
	}
}

func waitForOpenCodeV2HelperLog(t *testing.T, path string, prefix string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		raw, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(raw), prefix) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for helper log %q in %s: %v", prefix, path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForOpenCodeV2ProcessGone(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	if pid <= 0 {
		t.Fatalf("invalid pid %d", pid)
	}
	deadline := time.Now().Add(timeout)
	for procutil.Alive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d is still alive", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func assertOpenCodeV2HelperProcessesGone(t *testing.T, lines []string) {
	t.Helper()
	for _, prefix := range []string{"pid=", "grandchild_pid="} {
		raw := openCodeV2HelperLogValue(t, lines, prefix)
		pid, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatalf("parse helper %s error = %v", prefix, err)
		}
		waitForOpenCodeV2ProcessGone(t, pid, 2*time.Second)
	}
}

func TestOpenCodeV2ProbeHelperProcess(t *testing.T) {
	t.Run("Should serve OpenCode v2 probe fixture responses", func(_ *testing.T) {
		mode := os.Getenv("COMPOZY_OPENCODE_V2_HELPER_MODE")
		if mode == "" {
			return
		}
		logPath := os.Getenv("COMPOZY_OPENCODE_V2_HELPER_LOG")
		var logMu sync.Mutex
		logLine := func(format string, args ...any) {
			if logPath == "" {
				return
			}
			logMu.Lock()
			defer logMu.Unlock()
			file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				fmt.Fprintf(os.Stderr, "open helper log: %v\n", err)
				os.Exit(2)
			}
			if _, err := fmt.Fprintf(file, format+"\n", args...); err != nil {
				if closeErr := file.Close(); closeErr != nil {
					fmt.Fprintf(os.Stderr, "close helper log after write error: %v\n", closeErr)
				}
				fmt.Fprintf(os.Stderr, "write helper log: %v\n", err)
				os.Exit(2)
			}
			if err := file.Close(); err != nil {
				fmt.Fprintf(os.Stderr, "close helper log: %v\n", err)
				os.Exit(2)
			}
		}
		writeBody := func(w http.ResponseWriter, body string) {
			if _, err := fmt.Fprint(w, body); err != nil {
				fmt.Fprintf(os.Stderr, "write helper response: %v\n", err)
				os.Exit(2)
			}
		}
		writeStdoutLine := func(line string) {
			if _, err := fmt.Fprintln(os.Stdout, line); err != nil {
				fmt.Fprintf(os.Stderr, "write helper stdout: %v\n", err)
				os.Exit(2)
			}
		}
		argsJSON, err := json.Marshal(os.Args[1:])
		if err != nil {
			fmt.Fprintf(os.Stderr, "marshal helper args: %v\n", err)
			os.Exit(2)
		}
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "helper cwd: %v\n", err)
			os.Exit(2)
		}
		logLine("args=%s", argsJSON)
		logLine("cwd=%s", cwd)
		logLine("pid=%d", os.Getpid())
		logLine("env_password=%s", os.Getenv("OPENCODE_SERVER_PASSWORD"))
		logLine("env_username=%s", os.Getenv("OPENCODE_SERVER_USERNAME"))
		logLine("env_marker=%s", os.Getenv("PROBE_FILTERED_ENV"))

		spawnGrandchild := func() {
			exe, err := os.Executable()
			if err != nil {
				fmt.Fprintf(os.Stderr, "helper executable: %v\n", err)
				os.Exit(2)
			}
			child := exec.CommandContext(context.Background(), exe, "-test.run=^TestOpenCodeV2ProbeHelperProcess$")
			child.Env = append(
				os.Environ(),
				"COMPOZY_OPENCODE_V2_HELPER_MODE=grandchild-hang",
				"COMPOZY_OPENCODE_V2_HELPER_LOG=",
			)
			child.Stdout = os.Stdout
			child.Stderr = os.Stderr
			if err := child.Start(); err != nil {
				fmt.Fprintf(os.Stderr, "start grandchild: %v\n", err)
				os.Exit(2)
			}
			logLine("grandchild_pid=%d", child.Process.Pid)
		}
		switch mode {
		case "grandchild-hang":
			for {
				time.Sleep(time.Hour)
			}
		case "hang":
			spawnGrandchild()
			for {
				time.Sleep(time.Hour)
			}
		case "hang-plugin", "hang-model":
			spawnGrandchild()
		case "exit-before-url-open-stdout":
			spawnGrandchild()
			fmt.Fprintf(
				os.Stderr,
				"fatal token=sentinel-secret api_key=%s password=%s username=%s\n",
				os.Getenv("OPENAI_API_KEY"),
				os.Getenv("OPENCODE_SERVER_PASSWORD"),
				os.Getenv("OPENCODE_SERVER_USERNAME"),
			)
			os.Exit(1)
		case "exit-before-url":
			fmt.Fprintf(
				os.Stderr,
				"fatal token=sentinel-secret api_key=%s password=%s username=%s\n",
				os.Getenv("OPENAI_API_KEY"),
				os.Getenv("OPENCODE_SERVER_PASSWORD"),
				os.Getenv("OPENCODE_SERVER_USERNAME"),
			)
			os.Exit(1)
		case "invalid-url":
			payload, err := json.Marshal(map[string]string{"url": os.Getenv("COMPOZY_OPENCODE_V2_HELPER_URL")})
			if err != nil {
				fmt.Fprintf(os.Stderr, "marshal helper URL: %v\n", err)
				os.Exit(2)
			}
			writeStdoutLine("banner: starting disposable server")
			writeStdoutLine(string(payload))
			if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
				fmt.Fprintf(os.Stderr, "drain helper stdin: %v\n", err)
				os.Exit(2)
			}
			logLine("exited-cleanly")
			os.Exit(0)
		}

		expectedPassword := os.Getenv("OPENCODE_SERVER_PASSWORD")
		expectedUsername := os.Getenv("OPENCODE_SERVER_USERNAME")
		var lc net.ListenConfig
		listener, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintf(os.Stderr, "helper listen: %v\n", err)
			os.Exit(2)
		}
		var requestMu sync.Mutex
		pluginPolls, modelCalls := 0, 0
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			username, password, ok := r.BasicAuth()
			authOK := ok && username == expectedUsername && password == expectedPassword
			logLine(
				"request method=%s path=%s auth=%t raw_query=%s directory=%s",
				r.Method,
				r.URL.Path,
				authOK,
				r.URL.RawQuery,
				r.URL.Query().Get("location[directory]"),
			)
			if !authOK {
				w.Header().Set("WWW-Authenticate", `Basic realm="opencode"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			switch r.URL.Path {
			case "/redirect-target":
				logLine("redirect-target=hit")
				writeBody(w, `{"data":[{"id":"redirected"}]}`)
			case "/api/plugin":
				requestMu.Lock()
				pluginPolls++
				count := pluginPolls
				requestMu.Unlock()
				switch mode {
				case "plugin-404":
					http.NotFound(w, r)
				case "plugin-500":
					w.WriteHeader(http.StatusInternalServerError)
				case "plugin-malformed":
					writeBody(w, "not-json")
				case "redirect-plugin":
					http.Redirect(w, r, "http://"+r.Host+"/redirect-target", http.StatusFound)
				case "hang-plugin":
					writeBody(w, `{"data":[]}`)
				default:
					if count < 3 {
						writeBody(w, `{"data":[]}`)
					} else {
						writeBody(w, `{"data":[{"id":"plugin"}]}`)
					}
				}
			case "/api/model":
				requestMu.Lock()
				modelCalls++
				requestMu.Unlock()
				switch mode {
				case "model-500":
					w.WriteHeader(http.StatusInternalServerError)
				case "model-malformed":
					writeBody(w, "{oops")
				case "redirect-model":
					http.Redirect(w, r, "http://"+r.Host+"/redirect-target", http.StatusFound)
				case "hang-model":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					if _, err := io.WriteString(w, `{"data":[`); err != nil {
						return
					}
					if flusher, ok := w.(http.Flusher); ok {
						flusher.Flush()
					}
					logLine("model-stall=flushed")
					<-r.Context().Done()
				default:
					writeBody(w, `{"data":[{"providerID":"opencode-go","id":"probe-model","name":"Probe model",`+
						`"enabled":true,"limit":{"context":1000},"capabilities":{"tools":true},`+
						`"variants":[{"id":"low"},{"id":"high"}]}]}`)
				}
			default:
				http.NotFound(w, r)
			}
		})
		server := &http.Server{Handler: handler}
		go func() {
			if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				fmt.Fprintf(os.Stderr, "serve helper: %v\n", err)
			}
		}()
		writeStdoutLine("opencode banner ignoring non-JSON startup text")
		writeStdoutLine(`{"event":"boot"}`)
		payload, err := json.Marshal(map[string]string{"url": "http://" + listener.Addr().String()})
		if err != nil {
			fmt.Fprintf(os.Stderr, "marshal helper URL: %v\n", err)
			os.Exit(2)
		}
		writeStdoutLine(string(payload))
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			fmt.Fprintf(os.Stderr, "drain helper stdin: %v\n", err)
			os.Exit(2)
		}
		if err := server.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "close helper server: %v\n", err)
		}
		requestMu.Lock()
		pluginCount, modelCount := pluginPolls, modelCalls
		requestMu.Unlock()
		logLine("plugin_polls=%d", pluginCount)
		logLine("model_calls=%d", modelCount)
		logLine("exited-cleanly")
		os.Exit(0)
	})
}

func liveJSONServer(t *testing.T, body func(*http.Request) string) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, err := fmt.Fprint(w, body(r))
		if err != nil {
			t.Errorf("Fprint(response) error = %v", err)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func boundSecretProvider(targetEnv string, secretRef string) compozyconfig.ProviderConfig {
	return compozyconfig.ProviderConfig{
		AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
		CredentialSlots: []compozyconfig.ProviderCredentialSlot{
			{Name: "api_key", TargetEnv: targetEnv, SecretRef: secretRef, Required: true},
		},
	}
}

func newLiveSourceForTest(
	t *testing.T,
	providerID string,
	provider compozyconfig.ProviderConfig,
	cfg *LiveProviderSourcesConfig,
) *LiveProviderSource {
	t.Helper()

	source, err := NewLiveProviderSource(providerID, provider, cfg)
	if err != nil {
		t.Fatalf("NewLiveProviderSource() error = %v", err)
	}
	return source
}

var errProfileFixtureMissing = errors.New("profile was not found")

// profileSlotResolver maps a profile ID to the secret ref that its sessions use.
type profileSlotResolver map[string]string

func (r profileSlotResolver) ResolveCredentialSlots(
	_ context.Context,
	_ string,
	profileID string,
	slots []compozyconfig.ProviderCredentialSlot,
) ([]compozyconfig.ProviderCredentialSlot, error) {
	ref, ok := r[profileID]
	if !ok {
		return nil, errProfileFixtureMissing
	}
	resolved := slices.Clone(slots)
	resolved[0].SecretRef = ref
	return resolved, nil
}

type mapSecretResolver map[string]string

// ResolveRef supplies configured discovery credentials at the secret-store I/O boundary.
func (r mapSecretResolver) ResolveRef(ctx context.Context, ref string) (string, error) {
	if ctx == nil {
		return "", errors.New("context required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	normalized := vault.NormalizeRef(ref)
	value, ok := r[normalized]
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%w: %s", vault.ErrMissingSecret, normalized)
	}
	return value, nil
}

type fakeDiscoveryExecutor struct {
	mu       sync.Mutex
	result   DiscoveryCommandResult
	err      error
	handle   func(DiscoveryCommandRequest) (DiscoveryCommandResult, error)
	requests []DiscoveryCommandRequest
}

type fakeACPModelProbe struct {
	mu          sync.Mutex
	options     []acp.SessionConfigOption
	models      map[string][]acp.SessionConfigOption
	modelErrors map[string]error
	err         error
	requests    []ACPModelProbeRequest
}

// InspectModels supplies isolated per-model snapshots at the ACP discovery I/O boundary.
func (p *fakeACPModelProbe) InspectModels(
	_ context.Context,
	req ACPModelProbeRequest,
) (acp.SessionModelInspection, error) {
	p.mu.Lock()
	p.requests = append(p.requests, req)
	p.mu.Unlock()
	return acp.SessionModelInspection{
		Options:     acp.CloneSessionConfigOptions(p.options),
		Models:      p.models,
		ModelErrors: p.modelErrors,
	}, p.err
}

func (p *fakeACPModelProbe) singleRequest(t *testing.T) ACPModelProbeRequest {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) != 1 {
		t.Fatalf("len(requests) = %d, want 1", len(p.requests))
	}
	return p.requests[0]
}

func (p *fakeACPModelProbe) allRequests() []ACPModelProbeRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]ACPModelProbeRequest(nil), p.requests...)
}

type fakeOpenCodeV2Probe struct {
	mu       sync.Mutex
	payload  string
	err      error
	handle   func(OpenCodeV2ProbeRequest) (string, error)
	requests []OpenCodeV2ProbeRequest
}

// FetchModels supplies settled OpenCode v2 payloads at the probe I/O boundary.
func (p *fakeOpenCodeV2Probe) FetchModels(
	_ context.Context,
	req OpenCodeV2ProbeRequest,
) (string, error) {
	req.Args = slices.Clone(req.Args)
	req.Env = slices.Clone(req.Env)
	p.mu.Lock()
	p.requests = append(p.requests, req)
	handle := p.handle
	payload := p.payload
	err := p.err
	p.mu.Unlock()
	if handle != nil {
		return handle(req)
	}
	return payload, err
}

func (p *fakeOpenCodeV2Probe) singleRequest(t *testing.T) OpenCodeV2ProbeRequest {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) != 1 {
		t.Fatalf("len(OpenCode v2 probe requests) = %d, want 1", len(p.requests))
	}
	return p.requests[0]
}

func (p *fakeOpenCodeV2Probe) allRequests() []OpenCodeV2ProbeRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]OpenCodeV2ProbeRequest(nil), p.requests...)
}

func (e *fakeDiscoveryExecutor) RunDiscoveryCommand(
	_ context.Context,
	req DiscoveryCommandRequest,
) (DiscoveryCommandResult, error) {
	e.mu.Lock()
	e.requests = append(e.requests, req)
	handle := e.handle
	result := e.result
	err := e.err
	e.mu.Unlock()
	if handle != nil {
		return handle(req)
	}
	return result, err
}

func (e *fakeDiscoveryExecutor) singleRequest(t *testing.T) DiscoveryCommandRequest {
	t.Helper()

	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.requests) != 1 {
		t.Fatalf("len(requests) = %d, want 1", len(e.requests))
	}
	return e.requests[0]
}

func (e *fakeDiscoveryExecutor) allRequests(t *testing.T) []DiscoveryCommandRequest {
	t.Helper()

	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]DiscoveryCommandRequest(nil), e.requests...)
}

// writeCatalogBinaryFixture creates a resolvable native placeholder that nothing executes.
func writeCatalogBinaryFixture(t *testing.T, name string) string {
	t.Helper()

	binDir := t.TempDir()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(binDir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s fixture) error = %v", name, err)
	}
	return binDir
}

// writeOpenCodeFixture creates a resolvable native placeholder that nothing executes.
func writeOpenCodeFixture(t *testing.T) string {
	t.Helper()

	return writeCatalogBinaryFixture(t, "opencode")
}

func openCodeFixtureEnv(t *testing.T, extra ...string) []string {
	t.Helper()

	binDir := writeOpenCodeFixture(t)
	env := []string{"PATH=" + binDir, "HOME=" + t.TempDir()}
	return append(env, extra...)
}

type blockingProviderSource struct {
	id       string
	provider string
	started  chan struct{}
	released chan struct{}
	calls    atomic.Int64
	once     sync.Once
}

func newBlockingProviderSource(id string, provider string) *blockingProviderSource {
	return &blockingProviderSource{
		id:       id,
		provider: provider,
		started:  make(chan struct{}),
		released: make(chan struct{}),
	}
}

func (s *blockingProviderSource) ID() string {
	return s.id
}

func (s *blockingProviderSource) Kind() SourceKind {
	return SourceKindProviderLive
}

func (s *blockingProviderSource) Priority() int {
	return PriorityProviderLive
}

func (s *blockingProviderSource) CatalogExecutionFingerprint() (string, error) {
	return CatalogExecutionFingerprint(s.ID(), string(s.Kind())), nil
}

func (s *blockingProviderSource) ProviderIDs() []string {
	return []string{s.provider}
}

func (s *blockingProviderSource) ListModels(_ context.Context, _ ListOptions) ([]ModelRow, error) {
	s.calls.Add(1)
	s.once.Do(func() {
		close(s.started)
	})
	<-s.released
	available := true
	return []ModelRow{
		{
			ProviderID:  s.provider,
			ModelID:     "gpt-5.4",
			SourceID:    s.id,
			SourceKind:  SourceKindProviderLive,
			Priority:    PriorityProviderLive,
			Available:   &available,
			RefreshedAt: testTime(0),
		},
	}, nil
}

func (s *blockingProviderSource) release() {
	close(s.released)
}

func (s *blockingProviderSource) callCount() int64 {
	return s.calls.Load()
}

func waitForBlockingProviderSourceStart(t *testing.T, started <-chan struct{}, label string) {
	t.Helper()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatalf("timeout waiting for %s", label)
	}
}

func assertBlockingProviderSourceNotStarted(t *testing.T, started <-chan struct{}, label string) {
	t.Helper()

	select {
	case <-started:
		t.Fatalf("%s started unexpectedly", label)
	default:
	}
}

func envValue(env []string, key string) string {
	for _, entry := range env {
		currentKey, value, ok := strings.Cut(entry, "=")
		if ok && currentKey == key {
			return value
		}
	}
	return ""
}

func requireModelRow(t *testing.T, rows []ModelRow, modelID string) ModelRow {
	t.Helper()

	for _, row := range rows {
		if row.ModelID == modelID {
			return row
		}
	}
	t.Fatalf("model rows = %#v, want model %q", rowModelIDs(rows), modelID)
	return ModelRow{}
}

func requireMergedModel(t *testing.T, models []Model, providerID string, modelID string) Model {
	t.Helper()

	for _, model := range models {
		if model.ProviderID == providerID && model.ModelID == modelID {
			return model
		}
	}
	t.Fatalf("merged models = %#v, want %s/%s", models, providerID, modelID)
	return Model{}
}

func modelOptionByID(options []ModelOptionDescriptor, id string) (ModelOptionDescriptor, bool) {
	for _, option := range options {
		if option.ID == id {
			return option, true
		}
	}
	return ModelOptionDescriptor{}, false
}

func modelOptionValueIDs(option ModelOptionDescriptor) []string {
	values := make([]string, 0, len(option.Values))
	for _, value := range option.Values {
		values = append(values, value.ValueID)
	}
	return values
}

func assertClaudeTransportBinding(t *testing.T, row ModelRow, transportModelID string) {
	t.Helper()

	for _, binding := range row.TransportBindings {
		if binding.TransportModelID == transportModelID {
			return
		}
	}
	t.Fatalf("row %q missing Claude transport binding %q", row.ModelID, transportModelID)
}

func assertCursorBinding(
	t *testing.T,
	row ModelRow,
	transportModelID string,
	effort ReasoningEffort,
	fast bool,
	thinking *bool,
) {
	t.Helper()

	for _, binding := range row.TransportBindings {
		if binding.TransportModelID != transportModelID {
			continue
		}
		if binding.ReasoningEffort == nil || *binding.ReasoningEffort != effort {
			t.Fatalf("binding %q reasoning = %v, want %q", transportModelID, binding.ReasoningEffort, effort)
		}
		if binding.Fast == nil || *binding.Fast != fast {
			t.Fatalf("binding %q fast = %v, want %t", transportModelID, binding.Fast, fast)
		}
		if (binding.Thinking == nil) != (thinking == nil) ||
			(binding.Thinking != nil && *binding.Thinking != *thinking) {
			t.Fatalf("binding %q thinking = %v, want %v", transportModelID, binding.Thinking, thinking)
		}
		if thinking != nil {
			if len(binding.OptionSelections) != 1 || binding.OptionSelections[0].ID != "thinking" ||
				binding.OptionSelections[0].BoolValue == nil ||
				*binding.OptionSelections[0].BoolValue != *thinking {
				t.Fatalf(
					"binding %q option selections = %#v, want thinking=%t",
					transportModelID,
					binding.OptionSelections,
					*thinking,
				)
			}
		} else if len(binding.OptionSelections) != 0 {
			t.Fatalf(
				"binding %q option selections = %#v, want none",
				transportModelID,
				binding.OptionSelections,
			)
		}
		return
	}
	t.Fatalf("row %q missing transport binding %q", row.ModelID, transportModelID)
}

func assertModelCatalogErrorContains(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil {
		t.Fatalf("error = nil, want error containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want error containing %q", err, want)
	}
}

func TestCodexCatalogProtocol(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve per-model efforts and follow every native catalog page", func(t *testing.T) {
		t.Parallel()
		responses := `{"method":"model/updated"}
{"id":1,"result":{"data":[{"id":"gpt-6-astra","model":"gpt-6-astra","displayName":"GPT-6 Astra","isDefault":true,"supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"medium"},{"reasoningEffort":"high"},{"reasoningEffort":"xhigh"},{"reasoningEffort":"max"},{"reasoningEffort":"ultra"}],"defaultReasoningEffort":"medium"}],"nextCursor":"page-2"}}
{"id":"2","result":{"data":[{"id":"gpt-5.6-luna","supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"medium"},{"reasoningEffort":"max"}],"defaultReasoningEffort":"medium"}],"nextCursor":null}}
`
		var requests bytes.Buffer
		client := codexCatalogClient{
			writer: json.NewEncoder(&requests),
			reader: bufio.NewScanner(strings.NewReader(responses)),
		}
		metadata, err := client.listModels()
		if err != nil {
			t.Fatal(err)
		}
		if len(metadata) != 2 || metadata[0].DefaultReasoningEffort != "medium" ||
			len(metadata[0].SupportedReasoningEfforts) != 6 ||
			len(metadata[1].SupportedReasoningEfforts) != 3 {
			t.Fatalf("metadata = %#v", metadata)
		}
		if !strings.Contains(requests.String(), `"cursor":"page-2"`) {
			t.Fatalf("requests did not follow page: %s", requests.String())
		}
		source := newLiveSourceForTest(
			t,
			"codex",
			compozyconfig.BuiltinProviders()["codex"],
			&LiveProviderSourcesConfig{CodexProbe: fixedCodexProbe{models: metadata}},
		)
		rows, err := source.listCodex(t.Context(), nil, time.Second, testTime(0))
		if err != nil {
			t.Fatal(err)
		}
		models := MergeRows(rows, MergeOptions{ReasoningApply: map[string]bool{"codex": true}})
		for _, model := range models {
			if model.ModelID == "gpt-6-astra" {
				requireReasoningProfile(
					t,
					model,
					true,
					[]ReasoningEffort{
						ReasoningEffortLow,
						ReasoningEffortMedium,
						ReasoningEffortHigh,
						ReasoningEffortXHigh,
						ReasoningEffortMax,
						ReasoningEffortUltra,
					},
					ReasoningEffortMedium,
				)
				if !model.Curated || !model.Featured {
					t.Fatalf("new native default missing from browse: %#v", model)
				}
			}
		}
	})
	t.Run("Should retain future provider effort identifiers exactly", func(t *testing.T) {
		t.Parallel()
		var models []CodexModelMetadata
		if err := json.Unmarshal(
			[]byte(
				`[{"model":"future-model","supportedReasoningEfforts":[{"reasoningEffort":"Super-High"}],"defaultReasoningEffort":"Super-High"}]`,
			),
			&models,
		); err != nil {
			t.Fatal(err)
		}
		source := newLiveSourceForTest(
			t,
			"codex",
			compozyconfig.BuiltinProviders()["codex"],
			&LiveProviderSourcesConfig{CodexProbe: fixedCodexProbe{models: models}},
		)
		rows, err := source.listCodex(t.Context(), nil, time.Second, testTime(0))
		if err != nil {
			t.Fatal(err)
		}
		merged := MergeRows(rows, MergeOptions{ReasoningApply: map[string]bool{"codex": true}})
		requireReasoningProfile(t, requireSingleModel(t, merged), true, []ReasoningEffort{"Super-High"}, "Super-High")
	})
	t.Run("Should fail unexpected server requests without waiting for an unanswered request", func(t *testing.T) {
		t.Parallel()
		var requests bytes.Buffer
		client := codexCatalogClient{
			writer: json.NewEncoder(&requests),
			reader: bufio.NewScanner(strings.NewReader(`{"id":"server-1","method":"permission/request"}`)),
		}
		_, err := client.listModels()
		if err == nil || !strings.Contains(err.Error(), "unexpected Codex server request") {
			t.Fatalf("listModels() error = %v", err)
		}
	})
	t.Run("Should fail incomplete pagination instead of publishing a partial catalog", func(t *testing.T) {
		t.Parallel()
		responses := `{"id":1,"result":{"data":[{"id":"first"}],"nextCursor":"repeat"}}
{"id":2,"result":{"data":[],"nextCursor":"repeat"}}
`
		var requests bytes.Buffer
		client := codexCatalogClient{
			writer: json.NewEncoder(&requests),
			reader: bufio.NewScanner(strings.NewReader(responses)),
		}
		models, err := client.listModels()
		if err == nil || models != nil {
			t.Fatalf("listModels() = %#v, %v", models, err)
		}
	})
}

// recordingCodexProbe counts native Codex discovery starts at the process boundary.
type recordingCodexProbe struct{ calls atomic.Int32 }

func (p *recordingCodexProbe) InspectCodexModels(
	context.Context,
	DiscoveryCommandRequest,
) ([]CodexModelMetadata, error) {
	p.calls.Add(1)
	return nil, errors.New("codex probe fixture")
}

type fixedCodexProbe struct{ models []CodexModelMetadata }

func (p fixedCodexProbe) InspectCodexModels(context.Context, DiscoveryCommandRequest) ([]CodexModelMetadata, error) {
	return p.models, nil
}

func TestLiveDiscoveryEnvironmentInheritance(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell to report child environment")
	}
	driver := acpmock.RequireDriver(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DISCOVERY_PARENT_MARKER", "parent")
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{name: "Should inherit only when unspecified", want: "parent"},
		{name: "Should retain explicit empty through source preparation", env: []string{}, want: "absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := compozyconfig.BuiltinProviders()["cursor"]
			source := newLiveSourceForTest(t, "cursor", provider, &LiveProviderSourcesConfig{BaseEnv: tc.env})
			env, err := source.discoveryEnv(t.Context(), provider, "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.env != nil {
				for _, entry := range env {
					if strings.HasPrefix(entry, "HOME=") {
						t.Fatal("explicit empty source inherited HOME")
					}
				}
			}
			result, err := (ExecDiscoveryCommandExecutor{}).RunDiscoveryCommand(
				t.Context(),
				DiscoveryCommandRequest{
					Command: "/bin/sh",
					Args:    []string{"-c", `printf %s "${DISCOVERY_PARENT_MARKER:-absent}"`},
					Env:     env,
					Dir:     t.TempDir(),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if result.ExitCode != 0 || result.Stdout != tc.want {
				t.Fatalf("child marker=%q exit=%d, want %q", result.Stdout, result.ExitCode, tc.want)
			}
		})
	}
	t.Run("Should inherit unspecified environment in direct discovery executor", func(t *testing.T) {
		result, err := (ExecDiscoveryCommandExecutor{}).RunDiscoveryCommand(
			t.Context(),
			DiscoveryCommandRequest{
				Command: "/bin/sh",
				Args:    []string{"-c", `printf %s "${DISCOVERY_PARENT_MARKER:-absent}"`},
				Dir:     t.TempDir(),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if result.ExitCode != 0 || result.Stdout != "parent" {
			t.Fatalf("direct inherited marker=%q exit=%d", result.Stdout, result.ExitCode)
		}
	})
	t.Run("Should keep parent variables out of ACP inspection from an empty source", func(t *testing.T) {
		root := t.TempDir()
		fixture := filepath.Join(root, "fixture.json")
		if err := os.WriteFile(
			fixture,
			[]byte(
				`{"version":2,"agents":[{"name":"inspection","provider":"cursor","config_options":[{"id":"model","name":"Model","category":"model","current":"test-model","values":[{"value":"test-model","label":"Test model"}]}],"turns":[{"match":{"turn_source":"user","user_text":"unused"},"steps":[{"kind":"assistant","text":"unused"}]}]}]}`,
			),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		capture := filepath.Join(root, "environment.txt")
		script := filepath.Join(root, "inspect.sh")
		command := acpmock.BuildCommand(driver, fixture, "inspection", "")
		scriptBody := "#!/bin/sh\nprintf %s \"${DISCOVERY_PARENT_MARKER:-absent}\" > " + shellquote.Join(
			capture,
		) + "\nexec " + command + "\n"
		if err := os.WriteFile(script, []byte(scriptBody), 0o700); err != nil {
			t.Fatal(err)
		}
		provider := compozyconfig.BuiltinProviders()["cursor"]
		provider.Command = script
		source := newLiveSourceForTest(
			t,
			"cursor",
			provider,
			&LiveProviderSourcesConfig{BaseEnv: []string{}, WorkingDir: root},
		)
		env, err := source.discoveryEnv(t.Context(), provider, "")
		if err != nil {
			t.Fatal(err)
		}
		rows, err := source.listACP(t.Context(), provider, provider.Command, env, "", time.Second, testTime(0))
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ModelID != "test-model" {
			t.Fatalf("ACP models=%#v", rows)
		}
		output, err := os.ReadFile(capture)
		if err != nil {
			t.Fatal(err)
		}
		if string(output) != "absent" {
			t.Fatalf("ACP child marker=%q", output)
		}
	})

	t.Run("Should retain explicit empty in direct discovery executor", func(t *testing.T) {
		result, err := (ExecDiscoveryCommandExecutor{}).RunDiscoveryCommand(
			t.Context(),
			DiscoveryCommandRequest{
				Command: "/bin/sh",
				Args:    []string{"-c", `printf %s "${DISCOVERY_PARENT_MARKER:-absent}"`},
				Env:     []string{},
				Dir:     t.TempDir(),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if result.ExitCode != 0 || result.Stdout != "absent" {
			t.Fatalf("direct child marker=%q exit=%d", result.Stdout, result.ExitCode)
		}
	})
}
