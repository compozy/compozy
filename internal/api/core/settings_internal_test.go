package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	automationmodel "github.com/compozy/compozy/internal/automation/model"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/resources"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

func TestSettingsHelperFunctionsAndNilErrorWrappers(t *testing.T) {
	t.Parallel()

	if got := NewSettingsValidationError(nil); got != nil {
		t.Fatalf("NewSettingsValidationError(nil) = %v, want nil", got)
	}
	if got := NewSettingsNotFoundError(nil); got != nil {
		t.Fatalf("NewSettingsNotFoundError(nil) = %v, want nil", got)
	}
	if got := NewSettingsConflictError(nil); got != nil {
		t.Fatalf("NewSettingsConflictError(nil) = %v, want nil", got)
	}
	if got := NewSettingsForbiddenError(nil); got != nil {
		t.Fatalf("NewSettingsForbiddenError(nil) = %v, want nil", got)
	}

	if duration, err := parseOptionalDuration("", "path"); err != nil || duration != 0 {
		t.Fatalf("parseOptionalDuration(empty) = %v, %v", duration, err)
	}
	if duration, err := parseOptionalDuration("1m", "path"); err != nil || duration != time.Minute {
		t.Fatalf("parseOptionalDuration(valid) = %v, %v", duration, err)
	}
	if _, err := parseOptionalDuration("bad", "path"); err == nil {
		t.Fatal("parseOptionalDuration(invalid) error = nil, want non-nil")
	}

	if got := settingsLogTailPollInterval(0); got != defaultPollInterval {
		t.Fatalf("settingsLogTailPollInterval(0) = %v, want %v", got, defaultPollInterval)
	}
	if got := settingsLogTailPollInterval(15 * time.Millisecond); got != 15*time.Millisecond {
		t.Fatalf("settingsLogTailPollInterval(custom) = %v, want 15ms", got)
	}

	if _, ok := findSettingsProvider([]settingspkg.ProviderItem{{Name: "openai"}}, "openai"); !ok {
		t.Fatal("findSettingsProvider() = false, want true")
	}

	if providerSettingsPayloadEmpty(contract.SettingsProviderWritePayload{
		Models: &contract.SettingsProviderModelsPayload{},
	}) {
		t.Fatal("providerSettingsPayloadEmpty(empty models payload) = true, want false")
	}

	fireLimit := automationFireLimitFromPayload(automationmodel.FireLimitConfig{Max: 5, Window: "1m"})
	if fireLimit.Max != 5 || fireLimit.Window != "1m" {
		t.Fatalf("automationFireLimitFromPayload() = %#v", fireLimit)
	}
}

func TestSettingsLogTailFileHelpers(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "compozy.log")
	if err := os.WriteFile(path, []byte("existing\n"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	file, info, err := openSettingsLogTailFile(path)
	if err != nil {
		t.Fatalf("openSettingsLogTailFile() error = %v", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Errorf("file.Close() error = %v", closeErr)
		}
	}()

	rotated, err := settingsLogTailRotated(path, info, file)
	if err != nil {
		t.Fatalf("settingsLogTailRotated(no rotation) error = %v", err)
	}
	if rotated {
		t.Fatal("settingsLogTailRotated(no rotation) = true, want false")
	}

	if err := os.Remove(path); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	rotated, err = settingsLogTailRotated(path, info, file)
	if err != nil {
		t.Fatalf("settingsLogTailRotated(missing path) error = %v", err)
	}
	if !rotated {
		t.Fatal("settingsLogTailRotated(missing path) = false, want true")
	}
}

func TestSettingsConversionErrorBranches(t *testing.T) {
	t.Parallel()

	if _, err := SettingsSectionResponseFromEnvelope(settingspkg.SectionEnvelope{}); err == nil {
		t.Fatal("SettingsSectionResponseFromEnvelope(unknown) error = nil, want non-nil")
	}
	if _, err := SettingsCollectionResponseFromEnvelope(settingspkg.CollectionEnvelope{}); err == nil {
		t.Fatal("SettingsCollectionResponseFromEnvelope(unknown) error = nil, want non-nil")
	}
	if got := StatusForSettingsError(errors.New("settings exploded")); got != 500 {
		t.Fatalf("StatusForSettingsError(default) = %d, want 500", got)
	}
}

func TestSettingsCollectionResponseFromEnvelopeUsesEmptyArrays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		envelope   settingspkg.CollectionEnvelope
		assertList func(t *testing.T, payload any)
	}{
		{
			name:     "providers",
			envelope: settingspkg.CollectionEnvelope{Collection: settingspkg.CollectionProviders},
			assertList: func(t *testing.T, payload any) {
				t.Helper()
				response, ok := payload.(contract.SettingsProvidersResponse)
				if !ok {
					t.Fatalf("payload type = %T, want SettingsProvidersResponse", payload)
				}
				if response.Providers == nil || len(response.Providers) != 0 {
					t.Fatalf("Providers = %#v, want empty non-nil array", response.Providers)
				}
			},
		},
		{
			name:     "mcp servers",
			envelope: settingspkg.CollectionEnvelope{Collection: settingspkg.CollectionMCPServers},
			assertList: func(t *testing.T, payload any) {
				t.Helper()
				response, ok := payload.(contract.SettingsMCPServersResponse)
				if !ok {
					t.Fatalf("payload type = %T, want SettingsMCPServersResponse", payload)
				}
				if response.MCPServers == nil || len(response.MCPServers) != 0 {
					t.Fatalf("MCPServers = %#v, want empty non-nil array", response.MCPServers)
				}
			},
		},

		{
			name:     "hooks",
			envelope: settingspkg.CollectionEnvelope{Collection: settingspkg.CollectionHooks},
			assertList: func(t *testing.T, payload any) {
				t.Helper()
				response, ok := payload.(contract.SettingsHooksResponse)
				if !ok {
					t.Fatalf("payload type = %T, want SettingsHooksResponse", payload)
				}
				if response.Hooks == nil || len(response.Hooks) != 0 {
					t.Fatalf("Hooks = %#v, want empty non-nil array", response.Hooks)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run("Should return empty array for "+tc.name, func(t *testing.T) {
			t.Parallel()

			payload, err := SettingsCollectionResponseFromEnvelope(tc.envelope)
			if err != nil {
				t.Fatalf("SettingsCollectionResponseFromEnvelope() error = %v", err)
			}
			tc.assertList(t, payload)
		})
	}
}

func TestSettingsSectionResponseFromEnvelopeRequiresConcreteSectionPayload(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		envelope settingspkg.SectionEnvelope
		want     string
	}{
		{
			name:     "general",
			envelope: settingspkg.SectionEnvelope{Section: settingspkg.SectionGeneral},
			want:     "settings general section is required",
		},
		{
			name:     "skills",
			envelope: settingspkg.SectionEnvelope{Section: settingspkg.SectionSkills},
			want:     "settings skills section is required",
		},
		{
			name:     "automation",
			envelope: settingspkg.SectionEnvelope{Section: settingspkg.SectionAutomation},
			want:     "settings automation section is required",
		},

		{
			name:     "observability",
			envelope: settingspkg.SectionEnvelope{Section: settingspkg.SectionObservability},
			want:     "settings observability section is required",
		},
		{
			name:     "hooks extensions",
			envelope: settingspkg.SectionEnvelope{Section: settingspkg.SectionHooksExtensions},
			want:     "settings hooks-extensions section is required",
		},
		{
			name:     "Should reject a missing cmd-palette payload",
			envelope: settingspkg.SectionEnvelope{Section: settingspkg.SectionCmdPalette},
			want:     "settings cmd-palette section is required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := SettingsSectionResponseFromEnvelope(tc.envelope)
			if err == nil {
				t.Fatal("SettingsSectionResponseFromEnvelope() error = nil, want non-nil")
			}
			if err.Error() != tc.want {
				t.Fatalf("SettingsSectionResponseFromEnvelope() error = %q, want %q", err.Error(), tc.want)
			}
		})
	}
}

func TestSettingsPayloadHelpersRejectInvalidInputs(t *testing.T) {
	t.Parallel()

	if _, err := generalSettingsFromPayload(contract.SettingsGeneralConfigPayload{
		Limits:         contract.SettingsLimitsPayload{MaxConcurrentAgents: 2},
		Permissions:    contract.SettingsPermissionsPayload{Mode: contract.SettingsPermissionModeApproveReads},
		SessionTimeout: "bad",
		HTTP:           contract.SettingsHTTPPayload{Host: "127.0.0.1", Port: 2123},
		Daemon:         contract.SettingsDaemonPayload{Socket: "/tmp/compozy.sock"},
	}, true); err == nil {
		t.Fatal("generalSettingsFromPayload(invalid timeout) error = nil, want non-nil")
	}

	t.Run("Should reject an invalid daemon memory report interval", func(t *testing.T) {
		t.Parallel()

		validGeneral := contract.SettingsGeneralConfigPayload{
			Limits:         contract.SettingsLimitsPayload{MaxConcurrentAgents: 2},
			Permissions:    contract.SettingsPermissionsPayload{Mode: contract.SettingsPermissionModeApproveReads},
			SessionTimeout: "30m",
			HTTP:           contract.SettingsHTTPPayload{Host: "127.0.0.1", Port: 2123},
			Daemon: contract.SettingsDaemonPayload{
				Socket:               "/tmp/compozy.sock",
				MemoryReportInterval: "invalid",
			},
		}
		if _, err := generalSettingsFromPayload(validGeneral, true); err == nil {
			t.Fatal("generalSettingsFromPayload(invalid memory report interval) error = nil, want non-nil")
		}
	})

	if _, err := skillsConfigFromPayload(contract.SettingsSkillsConfigPayload{
		Enabled:      true,
		PollInterval: "bad",
	}); err == nil {
		t.Fatal("skillsConfigFromPayload(invalid interval) error = nil, want non-nil")
	}

	if _, err := extensionRateLimitConfigFromPayload(
		contract.SettingsExtensionRateLimitPayload{Requests: 1, Window: "bad"},
		"extensions.resources.snapshot_rate_limit",
	); err == nil {
		t.Fatal("extensionRateLimitConfigFromPayload(invalid window) error = nil, want non-nil")
	}

	if _, err := hookDeclarationFromPayload(contract.SettingsHookDeclarationPayload{
		Name:         "capture",
		Event:        hookspkg.HookToolPreCall,
		Mode:         hookspkg.HookModeAsync,
		ExecutorKind: hookspkg.HookExecutorSubprocess,
		Command:      "/bin/capture",
		Timeout:      "bad",
		Matcher: hookspkg.HookMatcher{
			ToolID: "compozy__read",
		},
	}); err == nil {
		t.Fatal("hookDeclarationFromPayload(invalid timeout) error = nil, want non-nil")
	}

	if _, err := parseSettingsTarget("invalid"); err == nil {
		t.Fatal("parseSettingsTarget(invalid) error = nil, want non-nil")
	}
	if _, err := requiredSettingsPathValue("", "name"); err == nil {
		t.Fatal("requiredSettingsPathValue(empty) error = nil, want non-nil")
	}
	if _, _, err := parseSettingsScope("invalid", ""); err == nil {
		t.Fatal("parseSettingsScope(invalid) error = nil, want non-nil")
	}

	if _, err := extensionsConfigFromPayload(contract.SettingsExtensionsConfigPayload{
		Trust: contract.SettingsExtensionTrustPayload{
			AllowUnverified: true,
		},
		Sources: contract.SettingsExtensionSourcesPayload{
			GitHub: contract.SettingsExtensionGitHubSourcePayload{
				Enabled: true,
				BaseURL: "https://api.github.com",
			},
			Git: contract.SettingsExtensionGitSourcePayload{Enabled: true},
		},
		Dev: contract.SettingsExtensionDevPayload{WatchInterval: "2s"},
		Resources: contract.SettingsExtensionResourcesPayload{
			AllowedKinds: []string{string(resources.ResourceKind("tool"))},
			MaxScope:     resources.ResourceScopeKindWorkspace,
			SnapshotRateLimit: contract.SettingsExtensionRateLimitPayload{
				Requests: 1,
				Window:   "1m",
			},
			OperatorWriteRateLimit: contract.SettingsExtensionRateLimitPayload{
				Requests: 1,
				Window:   "1m",
			},
		},
	}); err != nil {
		t.Fatalf("extensionsConfigFromPayload(valid) error = %v", err)
	}

	if _, err := automationSettingsFromPayload(contract.SettingsAutomationConfigPayload{
		Enabled:           true,
		Timezone:          "UTC",
		MaxConcurrentJobs: 1,
		DefaultFireLimit:  automationmodel.FireLimitConfig{Max: 1, Window: "1m"},
	}); err != nil {
		t.Fatalf("automationSettingsFromPayload(valid) error = %v", err)
	}

	if _, err := observabilityConfigFromPayload(contract.SettingsObservabilityConfigPayload{
		Enabled:        true,
		RetentionDays:  7,
		MaxGlobalBytes: 1024,
		Transcripts: contract.SettingsObservabilityTranscriptPayload{
			Enabled:            true,
			SegmentBytes:       2048,
			MaxBytesPerSession: 4096,
		},
	}); err != nil {
		t.Fatalf("observabilityConfigFromPayload(valid) error = %v", err)
	}
}

func TestExtensionsConfigFromPayload(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		allowedKinds []string
	}{
		{name: "Should preserve omitted allowed kinds as nil"},
		{name: "Should normalize explicit empty allowed kinds as nil", allowedKinds: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config, err := extensionsConfigFromPayload(contract.SettingsExtensionsConfigPayload{
				Resources: contract.SettingsExtensionResourcesPayload{
					AllowedKinds: tt.allowedKinds,
				},
			})
			if err != nil {
				t.Fatalf("extensionsConfigFromPayload() error = %v", err)
			}
			if config.Resources.AllowedKinds != nil {
				t.Fatalf("AllowedKinds = %#v, want nil", config.Resources.AllowedKinds)
			}
		})
	}
}

func TestGeneralSettingsPayloadRoundTripPreservesRedactionGate(t *testing.T) {
	t.Parallel()

	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should preserve enabled=%t", enabled), func(t *testing.T) {
			t.Parallel()

			terminal := compozyconfig.DefaultTerminalConfig()
			payload := contract.SettingsGeneralConfigPayload{
				Limits:         contract.SettingsLimitsPayload{MaxConcurrentAgents: 2},
				Permissions:    contract.SettingsPermissionsPayload{Mode: contract.SettingsPermissionModeApproveReads},
				SessionTimeout: "30m",
				HTTP:           contract.SettingsHTTPPayload{Host: "127.0.0.1", Port: 2123},
				Daemon:         contract.SettingsDaemonPayload{Socket: "/tmp/compozy.sock"},
				Redact:         contract.SettingsRedactPayload{Enabled: enabled},
				Terminal: contract.SettingsTerminalPayload{
					DefaultShell:           terminal.DefaultShell,
					ShellIntegration:       terminal.ShellIntegration,
					ScrollbackBytes:        terminal.ScrollbackBytes,
					DetachedTTL:            terminal.DetachedTTL.String(),
					ExitRetention:          terminal.ExitRetention.String(),
					Recording:              terminal.Recording,
					RecordingRetentionDays: terminal.RecordingRetentionDays,
					MaxPerWorkspace:        terminal.MaxPerWorkspace,
					MaxPerDaemon:           terminal.MaxPerDaemon,
					MaxSubscribers:         terminal.MaxSubscribers,
				},
			}
			settings, err := generalSettingsFromPayload(payload, true)
			if err != nil {
				t.Fatalf("generalSettingsFromPayload() error = %v", err)
			}
			if settings.Redact.Enabled != enabled {
				t.Fatalf("GeneralSettings.Redact.Enabled = %t, want %t", settings.Redact.Enabled, enabled)
			}
			if got := settingsGeneralConfigPayload(settings).Redact.Enabled; got != enabled {
				t.Fatalf("settingsGeneralConfigPayload().Redact.Enabled = %t, want %t", got, enabled)
			}
			if !settings.PreserveTerminalRelaunch {
				t.Fatal("legacy client must preserve automatic restart")
			}
			if !settings.PreserveTerminalSaveOutput {
				t.Fatal("legacy client must preserve the output setting")
			}
			if !settings.PreserveTerminalAppearance {
				t.Fatal("legacy client must preserve terminal appearance")
			}
			if !settings.PreserveTerminalAgentIdleTTL {
				t.Fatal("legacy client must preserve the agent idle ttl")
			}
			if settings.Terminal != terminal {
				t.Fatalf("GeneralSettings.Terminal = %#v, want %#v", settings.Terminal, terminal)
			}
			if got := settingsGeneralConfigPayload(settings).Terminal; got != payload.Terminal {
				t.Fatalf("settingsGeneralConfigPayload().Terminal = %#v, want %#v", got, payload.Terminal)
			}
		})
	}
}

func TestTerminalAppearancePayload(t *testing.T) {
	t.Parallel()
	t.Run("Should round-trip terminal appearance", func(t *testing.T) {
		t.Parallel()
		terminal := compozyconfig.DefaultTerminalConfig()
		terminal.Appearance = compozyconfig.TerminalAppearanceConfig{
			CursorStyle: "underline", CursorBlink: false, ScrollbackLines: 50000, MinimumContrastRatio: 4.5,
		}
		for _, enabled := range []bool{true, false} {
			terminal.Relaunch = enabled
			terminal.SaveOutput = enabled
			payload := settingsGeneralConfigPayload(settingspkg.GeneralSettings{Terminal: terminal})
			if payload.Terminal.Relaunch == nil || *payload.Terminal.Relaunch != enabled {
				t.Fatalf("missing relaunch=%t", enabled)
			}
			if payload.Terminal.SaveOutput == nil || *payload.Terminal.SaveOutput != enabled {
				t.Fatalf("terminal settings must include save_output=%t", enabled)
			}
			got, err := terminalSettingsFromPayload(payload.Terminal)
			if err != nil || got != terminal {
				t.Fatalf("terminal appearance round trip = %#v, %v, want %#v", got, err, terminal)
			}
		}
	})
}

func TestTerminalAgentIdleTTLPayload(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, raw string
		want      time.Duration
		preserve  bool
		wantErr   bool
	}{
		{name: "Should carry a configured value", raw: "30m", want: 30 * time.Minute},
		{name: "Should carry zero as the off value", raw: "0s"},
		{name: "Should keep the stored value when the key is absent", preserve: true,
			want: compozyconfig.DefaultTerminalAgentIdleTTL},
		{name: "Should reject an invalid duration", raw: "soon", wantErr: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			payload := contract.SettingsGeneralConfigPayload{
				Limits:         contract.SettingsLimitsPayload{MaxConcurrentAgents: 2},
				Permissions:    contract.SettingsPermissionsPayload{Mode: contract.SettingsPermissionModeApproveReads},
				SessionTimeout: "30m",
				HTTP:           contract.SettingsHTTPPayload{Host: "127.0.0.1", Port: 2123},
				Daemon:         contract.SettingsDaemonPayload{Socket: "/tmp/compozy.sock"},
				Terminal: settingsGeneralConfigPayload(settingspkg.GeneralSettings{
					Terminal: compozyconfig.DefaultTerminalConfig(),
				}).Terminal,
			}
			payload.Terminal.AgentIdleTTL = testCase.raw
			got, err := generalSettingsFromPayload(payload, true)
			if testCase.wantErr {
				if err == nil || !strings.Contains(err.Error(), "general.config.terminal.agent_idle_ttl") {
					t.Fatalf("generalSettingsFromPayload() error = %v, want the agent_idle_ttl path", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("generalSettingsFromPayload() error = %v", err)
			}
			if got.Terminal.AgentIdleTTL != testCase.want || got.PreserveTerminalAgentIdleTTL != testCase.preserve {
				t.Fatalf("agent idle ttl = %s preserve=%t, want %s preserve=%t", got.Terminal.AgentIdleTTL,
					got.PreserveTerminalAgentIdleTTL, testCase.want, testCase.preserve)
			}
		})
	}
}

func TestBrowserSettingsPayload(t *testing.T) {
	t.Parallel()
	t.Run("Should map the editable browser fields and reject invalid limits", func(t *testing.T) {
		t.Parallel()
		b := compozyconfig.DefaultBrowserConfig()
		b.TerminalOpen = true
		b.CookieImportEnabled = false
		b.FinishedTabTimeout = 0
		b.IdleTabTimeout = time.Hour
		b.HumanControlTimeout = 5 * time.Second
		b.DefaultZoom = 1.25
		b.Remote.Enabled = false
		b.ExecutablePath = "/private/browser"
		payload := settingsGeneralConfigPayload(settingspkg.GeneralSettings{Browser: &b})
		got, err := browserSettingsFromPayload(payload.Browser)
		if err != nil || got == nil || got.DefaultZoom != b.DefaultZoom || got.Remote != b.Remote ||
			!got.TerminalOpen || got.CookieImportEnabled || got.ExecutablePath != "" {
			t.Fatalf("browser payload = %+v, error = %v", got, err)
		}
		if got.FinishedTabTimeout != 0 || got.IdleTabTimeout != b.IdleTabTimeout ||
			got.HumanControlTimeout != b.HumanControlTimeout {
			t.Fatal(got)
		}
		for _, tc := range []struct {
			key   **string
			input string
		}{
			{&payload.Browser.IdleTabTimeout, "0s"},
			{&payload.Browser.HumanControlTimeout, "0s"},
			{&payload.Browser.FinishedTabTimeout, "25h"},
			{&payload.Browser.FinishedTabTimeout, ""},
		} {
			before := *tc.key
			*tc.key = &tc.input
			if _, err := browserSettingsFromPayload(payload.Browser); err == nil {
				t.Fatalf("Accepted invalid timeout %q", tc.input)
			}
			*tc.key = before
		}
		partial := *payload.Browser
		partial.IdleTabTimeout = nil
		partial.HumanControlTimeout = nil
		var settings settingspkg.GeneralSettings
		if err := applyBrowserSettingsPayload(&settings, &partial); err != nil {
			t.Fatal(err)
		}
		if !settings.PreserveIdleTabTimeout || !settings.PreserveHumanControlTimeout ||
			settings.PreserveFinishedTabTimeout ||
			settings.Browser.FinishedTabTimeout != 0 {
			t.Fatal("The update confused an omitted timeout with zero.")
		}
		payload.Browser.Remote.MaxQuality = 100
		if _, err := browserSettingsFromPayload(payload.Browser); err == nil {
			t.Fatal("The update accepted an invalid remote quality.")
		}
		if omitted, err := browserSettingsFromPayload(nil); err != nil || omitted != nil {
			t.Fatalf("omitted settings = %+v, error = %v", omitted, err)
		}
	})
}
