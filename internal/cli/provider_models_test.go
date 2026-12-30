package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func TestProviderModelsCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should list structured JSON with model source status fields", func(t *testing.T) {
		t.Parallel()

		available := true
		client := &stubClient{
			listProviderModelsFn: func(_ context.Context, query ProviderModelListQuery) (ProviderModelListRecord, error) {
				if got, want := query.ProviderID, "codex"; got != want {
					t.Fatalf("ProviderID = %q, want %q", got, want)
				}
				if got, want := query.SourceID, "config"; got != want {
					t.Fatalf("SourceID = %q, want %q", got, want)
				}
				if got, want := query.View, providerModelViewCurated; got != want {
					t.Fatalf("View = %q, want %q", got, want)
				}
				if !query.Refresh || !query.IncludeStale {
					t.Fatalf("query = %#v, want refresh and include-stale", query)
				}
				return ProviderModelListRecord{
					Models: []ProviderModelRecord{
						{
							ProviderID:        "codex",
							ModelID:           "gpt-5.4",
							Available:         &available,
							AvailabilityState: "available_live",
							Stale:             true,
							Sources: []contract.ModelCatalogSourceRefPayload{
								{SourceID: "config", SourceKind: "config", Stale: true},
							},
						},
					},
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"provider",
			"models",
			"list",
			"codex",
			"--source",
			"config",
			"--refresh",
			"--include-stale",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("provider models list error = %v", err)
		}
		var record ProviderModelListRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(list) error = %v", err)
		}
		if len(record.Models) != 1 || record.Models[0].Sources[0].SourceID != "config" || !record.Models[0].Stale {
			t.Fatalf("record = %#v, want model with source and stale fields", record)
		}
	})

	t.Run("Should request the complete view with list all", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProviderModelsFn: func(
				_ context.Context,
				query ProviderModelListQuery,
			) (ProviderModelListRecord, error) {
				if got, want := query.View, providerModelViewAll; got != want {
					t.Fatalf("View = %q, want %q", got, want)
				}
				return ProviderModelListRecord{Models: []ProviderModelRecord{
					{ProviderID: "codex", ModelID: "gpt-5.6-sol", Curated: true},
					{ProviderID: "codex", ModelID: "gpt-5.6-legacy", Deprecated: true},
				}}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"provider",
			"models",
			"list",
			"codex",
			"--all",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("provider models list --all error = %v", err)
		}
		var record ProviderModelListRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(list all) error = %v", err)
		}
		if got, want := len(record.Models), 2; got != want {
			t.Fatalf("model count = %d, want %d", got, want)
		}
	})

	t.Run("Should curate a model with explicit true and false flags", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			curateProviderModelFn: func(
				_ context.Context,
				providerID string,
				request ProviderModelCurationRequest,
			) (ProviderModelCurationRecord, error) {
				if providerID != "codex" || request.ModelID != "gpt-5.6-sol" {
					t.Fatalf("curation identity = %q/%q", providerID, request.ModelID)
				}
				if request.Hidden == nil || *request.Hidden || request.Featured == nil || !*request.Featured ||
					request.Deprecated == nil || *request.Deprecated || request.DefaultReasoningEffort == nil ||
					*request.DefaultReasoningEffort != "max" || request.DefaultSpeed == nil ||
					*request.DefaultSpeed != contract.Speed("fast") {
					t.Fatalf(
						"curation request = %#v, want hidden=false featured=true deprecated=false max fast",
						request,
					)
				}
				maxEffort := contract.ReasoningEffort("max")
				return ProviderModelCurationRecord{
					Model: contract.ProviderModelPayload{
						ProviderID:             "codex",
						ModelID:                "gpt-5.6-sol",
						Curated:                true,
						Featured:               true,
						DefaultReasoningEffort: &maxEffort,
					},
					Apply: contract.SettingsApplyResponse{
						Applied:          true,
						Lifecycle:        contract.SettingsApplyLifecycle("live"),
						ActiveGeneration: 2,
					},
					DefaultSpeed: contract.Speed("fast"),
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"provider",
			"models",
			"set",
			"codex",
			"gpt-5.6-sol",
			"--hidden=false",
			"--featured=true",
			"--deprecated=false",
			"--default-effort=max",
			"--default-speed=fast",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("provider models set error = %v", err)
		}
		var record ProviderModelCurationRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(curation) error = %v", err)
		}
		if !record.Model.Curated || !record.Model.Featured || !record.Apply.Applied ||
			record.DefaultSpeed != contract.Speed("fast") {
			t.Fatalf("curation record = %#v, want featured curated applied model", record)
		}
	})

	t.Run("Should render active_generation in curation toon output", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			curateProviderModelFn: func(
				_ context.Context,
				_ string,
				_ ProviderModelCurationRequest,
			) (ProviderModelCurationRecord, error) {
				return ProviderModelCurationRecord{
					Model: contract.ProviderModelPayload{
						ProviderID: "codex",
						ModelID:    "gpt-5.6-sol",
						Curated:    true,
					},
					Apply: contract.SettingsApplyResponse{
						Applied:          true,
						Lifecycle:        contract.SettingsApplyLifecycle("live"),
						ActiveGeneration: 2,
					},
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"provider",
			"models",
			"set",
			"codex",
			"gpt-5.6-sol",
			"--featured=true",
			"-o",
			"toon",
		)
		if err != nil {
			t.Fatalf("provider models set toon error = %v", err)
		}
		if !strings.Contains(stdout, "active_generation") || !strings.Contains(stdout, "2") {
			t.Fatalf("curation toon = %q, want active_generation field with value 2", stdout)
		}
	})

	t.Run("Should refresh and print source statuses", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			refreshProviderModelsFn: func(
				_ context.Context,
				providerID string,
				request ProviderModelRefreshRequest,
			) (ProviderModelRefreshRecord, error) {
				if got, want := providerID, "codex"; got != want {
					t.Fatalf("providerID = %q, want %q", got, want)
				}
				if got, want := request.SourceID, "models_dev"; got != want {
					t.Fatalf("SourceID = %q, want %q", got, want)
				}
				if !request.Force || request.RequestID != "req-1" {
					t.Fatalf("request = %#v, want force request req-1", request)
				}
				return ProviderModelRefreshRecord{
					Sources: []ProviderModelSourceStatusRecord{
						{
							ProviderID:   "codex",
							SourceID:     "models_dev",
							SourceKind:   "models_dev",
							RefreshState: "succeeded",
							RowCount:     2,
						},
					},
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"provider",
			"models",
			"refresh",
			"codex",
			"--source",
			"models_dev",
			"--force",
			"--request-id",
			"req-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("provider models refresh error = %v", err)
		}
		var record ProviderModelRefreshRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(refresh) error = %v", err)
		}
		if len(record.Sources) != 1 || record.Sources[0].RefreshState != "succeeded" {
			t.Fatalf("record = %#v, want source status", record)
		}
	})

	t.Run("Should separate sign-in guidance from diagnostic status", func(t *testing.T) {
		t.Parallel()
		source := ProviderModelSourceStatusRecord{
			ProviderID:    "cursor",
			SourceID:      "provider_live:cursor",
			RefreshState:  "failed",
			FailureReason: "auth_required",
			LastError:     "discovery command failed: exit status 1: Authentication required",
		}
		client := &stubClient{providerModelStatusFn: func(context.Context, string) (ProviderModelStatusRecord, error) {
			return ProviderModelStatusRecord{Sources: []ProviderModelSourceStatusRecord{source}}, nil
		}}
		human, _, err := executeRootCommand(t, newTestDeps(t, client), "provider", "models", "status", "cursor")
		if err != nil || !strings.Contains(human, "Sign in to update") || strings.Contains(human, "exit status") {
			t.Fatalf("human status = %q, error = %v", human, err)
		}
		structured, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"provider",
			"models",
			"status",
			"cursor",
			"-o",
			"json",
		)
		if err != nil || !strings.Contains(structured, "auth_required") ||
			!strings.Contains(structured, "exit status") {
			t.Fatalf("structured status = %q, error = %v", structured, err)
		}
	})

	t.Run("Should show status for provider", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			providerModelStatusFn: func(_ context.Context, providerID string) (ProviderModelStatusRecord, error) {
				if got, want := providerID, "codex"; got != want {
					t.Fatalf("providerID = %q, want %q", got, want)
				}
				return ProviderModelStatusRecord{
					Sources: []ProviderModelSourceStatusRecord{
						{ProviderID: "codex", SourceID: "config", RefreshState: "succeeded", RowCount: 1},
					},
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"provider",
			"models",
			"status",
			"codex",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("provider models status error = %v", err)
		}
		var record ProviderModelStatusRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("json.Unmarshal(status) error = %v", err)
		}
		if len(record.Sources) != 1 || record.Sources[0].SourceID != "config" {
			t.Fatalf("record = %#v, want config status", record)
		}
	})

	t.Run("Should surface daemon service unavailable errors", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProviderModelsFn: func(context.Context, ProviderModelListQuery) (ProviderModelListRecord, error) {
				return ProviderModelListRecord{}, errors.New("model catalog service unavailable")
			},
		}

		_, _, err := executeRootCommand(t, newTestDeps(t, client), "provider", "models", "list", "-o", "json")
		if err == nil {
			t.Fatal("provider models list error = nil, want service unavailable")
		}
		if !strings.Contains(err.Error(), "model catalog service unavailable") {
			t.Fatalf("provider models list error = %v, want service unavailable", err)
		}
	})
}

// UT-043: provider command output preserves usage semantics and rejects invalid waits.
func TestProviderUsageRendering(t *testing.T) {
	t.Run("Should render usage table values and statuses", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 20, 22, 10, 0, 0, time.UTC)
		measured, resets, percent := now.Add(-time.Minute), now.Add(50*time.Hour), 72.0
		envelope := contract.ProviderUsageEnvelope{Enabled: true, Targets: []contract.ProviderUsageTarget{
			{ProviderID: "codex", ProviderName: "Codex", Status: "ok", MeasuredAt: &measured,
				Windows: []contract.ProviderUsageWindow{{Label: "Weekly", UsedPercent: &percent, ResetsAt: &resets}}},
			{ProviderID: "cursor", ProviderName: "Cursor", Status: "signed_out"},
			{ProviderID: "pi", ProviderName: "Pi", Status: "unsupported"},
		}}
		output := renderProviderUsage(envelope, now)
		for _, want := range []string{"TIGHTEST WINDOW", "Codex", "72%", "2d 2h", "1m ago", "signed_out", "unsupported", providerUsageExperimental} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in %s", want, output)
			}
		}
	})
	t.Run("Should render the consent command for each Keychain provider", func(t *testing.T) {
		t.Parallel()
		consent := &contract.ProviderUsageError{Action: "allow_keychain"}
		agyConsent := &contract.ProviderUsageError{Action: "allow_keychain", Message: "Needs credential access"}
		envelope := contract.ProviderUsageEnvelope{Enabled: true, Targets: []contract.ProviderUsageTarget{
			{ProviderID: "claude", ProviderName: "Claude Code", Status: "needs_consent", Error: consent},
			{ProviderID: "agy", ProviderName: "Google Antigravity", Status: "needs_consent", Error: agyConsent},
		}}
		output := renderProviderUsage(envelope, time.Date(2026, 10, 20, 22, 10, 0, 0, time.UTC))
		for _, want := range []string{
			"Claude Code: Needs Keychain access. Allow it with: " +
				"compozy config set provider_usage.providers.claude.keychain_access true",
			"Google Antigravity: Needs credential access. Allow it with: " +
				"compozy config set provider_usage.providers.agy.keychain_access true",
		} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in %s", want, output)
			}
		}
	})
	t.Run("Should show Antigravity keyring recovery in the usage table", func(t *testing.T) {
		t.Parallel()
		const message = "Check D-Bus and Secret Service on the daemon host."
		envelope := contract.ProviderUsageEnvelope{Enabled: true, Targets: []contract.ProviderUsageTarget{
			{ProviderID: "agy", ProviderName: "Google Antigravity", Status: "error",
				Error: &contract.ProviderUsageError{Code: "provider_unavailable", Message: message, Action: "retry"}},
		}}
		output := renderProviderUsage(envelope, time.Date(2026, 10, 20, 22, 10, 0, 0, time.UTC))
		if !strings.Contains(output, message) {
			t.Fatalf("missing %q in %s", message, output)
		}
	})
	// UT-031: pooled rows, per-account table, hidden-names footer, and --show-accounts.
	t.Run("Should render pooled summary row and masked or full account table", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 20, 22, 10, 0, 0, time.UTC)
		measured := now.Add(-time.Minute)
		resets := now.Add(2*time.Hour + 10*time.Minute)
		soon := now.Add(42 * time.Minute)
		envelope := contract.ProviderUsageEnvelope{
			Enabled: true,
			Targets: []contract.ProviderUsageTarget{{
				ProviderID:   "claude",
				ProviderName: "Claude Code",
				Status:       "ok",
				Source:       &contract.ProviderUsageSource{Kind: "provider_proxy", Label: "Provider proxy"},
				Pool:         &contract.ProviderUsagePool{State: "open", AccountsTotal: 5, AccountsAvailable: 3},
				MeasuredAt:   &measured,
				Windows: []contract.ProviderUsageWindow{{
					ID: "pool", Label: "3 of 5 available", Kind: "other", UsedPercent: new(40.0), ResetsAt: &resets,
				}},
				Accounts: []contract.ProviderUsagePoolAccount{
					{
						ID: "a1", Label: "pe***@***.com", Plan: "max_20x", State: "available",
						Windows: []contract.ProviderUsageWindow{{
							ID: "session", Label: "Session", Kind: "session", UsedPercent: new(88.0), ResetsAt: &resets,
						}},
					},
					{
						ID: "a2", Label: "wo***@***.com", Plan: "max_20x", State: "waiting", AvailableAt: &soon,
						Windows: []contract.ProviderUsageWindow{{
							ID: "session", Label: "Session", Kind: "session", UsedPercent: new(100.0), ResetsAt: &soon,
						}},
					},
				},
			}},
		}
		summary := renderProviderUsage(envelope, now)
		for _, want := range []string{"Claude Code", "3 of 5 available", "40%", "2h 10m", "1m ago"} {
			if !strings.Contains(summary, want) {
				t.Fatalf("pooled summary missing %q in:\n%s", want, summary)
			}
		}
		if strings.Contains(summary, "pe***@***.com") {
			t.Fatalf("summary row should not list individual accounts:\n%s", summary)
		}
		masked := renderProviderUsageAccounts(envelope, now, false)
		for _, want := range []string{
			"PROVIDER", "ACCOUNT", "PLAN", "STATE", "TIGHTEST LIMIT", "USED", "RESETS IN",
			"pe***@***.com", "wo***@***.com", "max_20x", "available", "waiting", "88%", "100%", "42m",
			"Names are hidden. Use --show-accounts to show them.",
		} {
			if !strings.Contains(masked, want) {
				t.Fatalf("masked accounts missing %q in:\n%s", want, masked)
			}
		}
		shown := renderProviderUsageAccounts(envelope, now, true)
		if strings.Contains(shown, "Names are hidden.") {
			t.Fatalf("--show-accounts should omit hidden-names footer:\n%s", shown)
		}
	})
	t.Run("Should render the disabled feature message", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 20, 22, 10, 0, 0, time.UTC)
		if got := renderProviderUsage(
			contract.ProviderUsageEnvelope{},
			now,
		); got != "Provider usage is turned off. Enable it with: compozy config set provider_usage.enabled true" {
			t.Fatal(got)
		}
	})
	t.Run("Should reject waits beyond thirty seconds", func(t *testing.T) {
		t.Parallel()
		cmd := newProviderUsageAction(commandDeps{}, true)
		if err := cmd.Flags().Set("wait", "90s"); err != nil {
			t.Fatal(err)
		}
		if err := cmd.RunE(
			cmd,
			nil,
		); err == nil ||
			err.Error() != "--wait must be between 0s and 30s (invalid_request)" {
			t.Fatalf("invalid wait: %v", err)
		}
	})
}

func TestProviderModelsLanguage(t *testing.T) {
	t.Run("Should distinguish model and source IDs from availability and effort", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		model := ProviderModelRecord{
			ProviderID: "active", ModelID: "low", DefaultReasoningEffort: new(contract.ReasoningEffort("high")),
			Sources:           []contract.ModelCatalogSourceRefPayload{{SourceID: "running"}},
			AvailabilityState: "available_live", RefreshedAt: "2026-04-03T12:00:00Z",
		}
		bundle := providerModelListBundle(ProviderModelListRecord{Models: []ProviderModelRecord{model}})
		got, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"active", "low", "alto", "disponível (consulta atual)", "running", "03/04/2026"} {
			if !strings.Contains(got, want) {
				t.Fatalf("model list = %q, want %q", got, want)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "available_live") || !strings.Contains(toon, model.RefreshedAt) {
			t.Fatalf("model list TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should localize refresh guidance and leave provider diagnostics in machine output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		source := ProviderModelSourceStatusRecord{
			SourceID: "config", ProviderID: "active", SourceKind: "config", RefreshState: "failed",
			RowCount: 1234, FailureReason: "auth_required", LastError: "exit status 1",
		}
		bundle := providerModelStatusBundle(
			ProviderModelStatusRecord{Sources: []ProviderModelSourceStatusRecord{source}},
		)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "Faça login para atualizar a lista de modelos.") ||
			!strings.Contains(got, "1.234") || strings.Contains(got, source.LastError) {
			t.Fatalf("human model status = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, source.LastError) || !strings.Contains(toon, "1234") {
			t.Fatalf("status TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should preserve the applied generation and lifecycle in machine output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := providerModelCurationBundle(&ProviderModelCurationRecord{
			Apply: contract.SettingsApplyResponse{
				Applied: true, Lifecycle: contract.SettingsApplyLifecycleLive, ActiveGeneration: 1234,
			},
		})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "aplicação imediata") || !strings.Contains(got, "1234") {
			t.Fatalf("model change = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "live") || !strings.Contains(toon, "1234") {
			t.Fatalf("model change TOON = %q, %v", toon, err)
		}
	})
}

func TestProviderModelRefreshErrorLanguage(t *testing.T) {
	t.Run("Should localize only the guidance in human refresh failures", func(t *testing.T) {
		failure := &providerModelRefreshAPIError{payload: ProviderModelRefreshRecord{
			Error: "discovery command failed",
			Sources: []ProviderModelSourceStatusRecord{
				{ProviderID: "active", RefreshState: "failed", FailureReason: "auth_required"},
				{ProviderID: "local", RefreshState: "failed", FailureReason: "timeout"},
				{ProviderID: "other", RefreshState: "failed", LastError: "provider detail"},
				{ProviderID: "ready", RefreshState: "succeeded"},
			},
		}}
		args := []string{"provider", "models", "refresh"}
		t.Setenv("COMPOZY_LANG", "")
		english := failure.Error()
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var stderr bytes.Buffer
		code := writeExecutionError(&stderr, args, failure)
		const want = "erro: Não foi possível atualizar a lista de modelos. " +
			"active (auth_required): Faça login para atualizar a lista de modelos. " +
			"local (timeout): A atualização da lista de modelos demorou demais. Tente novamente. " +
			"other (refresh_failed): Não foi possível atualizar a lista de modelos. Tente novamente.\n"
		if code == 0 || stderr.String() != want || failure.Error() != english {
			t.Fatalf("refresh error = %q, exit = %d, cause = %v", stderr.String(), code, failure)
		}
		for _, mode := range []string{"json", "jsonl", "toon"} {
			flags := []string{"provider", "models", "refresh", "-o", mode}
			t.Setenv("COMPOZY_LANG", "")
			var original bytes.Buffer
			originalCode := writeExecutionError(&original, flags, failure)
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			stderr.Reset()
			got := writeExecutionError(&stderr, flags, failure)
			if got != originalCode || got != code || stderr.String() != original.String() {
				t.Fatalf("%s refresh error = %q, exit = %d", mode, stderr.String(), got)
			}
		}
	})
}

func TestProviderUsageLanguage(t *testing.T) {
	t.Run("Should format percentages, time and collector periods without translating model names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		now := time.Date(2026, 10, 20, 22, 10, 0, 0, time.UTC)
		usage := contract.ProviderUsageEnvelope{Enabled: true, Targets: []contract.ProviderUsageTarget{
			{ProviderID: "codex", ProviderName: "running", Status: "ok", MeasuredAt: new(now.Add(-time.Minute)),
				Windows: []contract.ProviderUsageWindow{{
					Kind: "model", ID: "model:active:weekly", Label: "Weekly · active",
					UsedPercent: new(72.5), ResetsAt: new(now.Add(50 * time.Hour)),
				}}},
			{ProviderID: "gemini", ProviderName: "Gemini", Status: "stale",
				Windows: []contract.ProviderUsageWindow{{
					Kind: "model", ID: "model:weekly", Label: "Weekly", UsedPercent: new(30.5),
				}}},
		}}
		got := renderProviderUsage(usage, now)
		for _, want := range []string{
			"running", "em dia", "72,5%", "2 d 2 h", "há 1 min", "Semanal · active", "Weekly", "desatualizado",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("usage = %q, want %q", got, want)
			}
		}
		if *usage.Targets[0].Windows[0].UsedPercent != 72.5 || usage.Targets[0].Windows[0].Label != "Weekly · active" {
			t.Fatalf("changed usage data = %#v", usage)
		}
	})
	t.Run("Should preserve the consent command and its provider key", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		usage := contract.ProviderUsageEnvelope{Enabled: true, Targets: []contract.ProviderUsageTarget{
			{ProviderID: "agy", ProviderName: "Antigravity", Status: "needs_consent",
				Error: &contract.ProviderUsageError{Action: "allow_keychain", Message: "Needs credential access"}},
		}}
		got := renderProviderUsage(usage, time.Time{})
		if !strings.Contains(got, "É preciso permitir o acesso às credenciais") ||
			!strings.Contains(got, "compozy config set provider_usage.providers.agy.keychain_access true") {
			t.Fatalf("usage consent = %q", got)
		}
	})
	t.Run("Should localize pooled summary and per-account table in Portuguese", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		now := time.Date(2026, 10, 20, 22, 10, 0, 0, time.UTC)
		resets := now.Add(42 * time.Minute)
		usage := contract.ProviderUsageEnvelope{
			Enabled: true,
			Targets: []contract.ProviderUsageTarget{{
				ProviderID: "claude", ProviderName: "Claude Code", Status: "ok",
				Windows: []contract.ProviderUsageWindow{{
					ID: "pool", Label: "3 of 5 available", Kind: "other", UsedPercent: new(40.0), ResetsAt: &resets,
				}},
				Accounts: []contract.ProviderUsagePoolAccount{{
					ID: "a1", Label: "pe***@***.com", Plan: "max_20x", State: "waiting",
					Windows: []contract.ProviderUsageWindow{{
						ID: "session", Label: "Session", Kind: "session", UsedPercent: new(100.0), ResetsAt: &resets,
					}},
				}},
			}},
		}
		summary := renderProviderUsage(usage, now)
		if !strings.Contains(summary, "3 de 5 disponíveis") {
			t.Fatalf("pt-BR pooled summary = %q", summary)
		}
		accounts := renderProviderUsageAccounts(usage, now, false)
		for _, want := range []string{
			"CONTA", "LIMITE MAIS PRÓXIMO", "aguardando", "Sessão",
			"Os nomes estão ocultos. Use --show-accounts para mostrá-los.",
		} {
			if !strings.Contains(accounts, want) {
				t.Fatalf("pt-BR accounts missing %q in:\n%s", want, accounts)
			}
		}
	})
	t.Run("Should retain the usage error code and original machine payload", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd := newProviderUsageAction(commandDeps{}, true)
		if err := cmd.Flags().Set("wait", "90s"); err != nil {
			t.Fatal(err)
		}
		err := cmd.RunE(cmd, nil)
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "--wait deve estar entre 0s e 30s (invalid_request)") ||
			err.Error() != "--wait must be between 0s and 30s (invalid_request)" {
			t.Fatalf("usage error = %q, machine = %v", got, err)
		}
	})
}
