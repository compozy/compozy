// Suite: extension CLI output contracts
// Invariant: extension bundles preserve machine parity while human output explains discovery, health, and next steps.
// Boundary IN: extension output bundle composition.
// Boundary OUT: daemon payload computation, owned by API and extension runtime suites.
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/spf13/cobra"
)

func TestExtensionInstallResultLanguage(t *testing.T) {
	item := &ExtensionRecord{
		Name: "active", Version: "1.2.3", Enabled: true, Format: string(extensionpkg.FormatAgentPlugin),
		InstallDependenciesInstalled: []string{"config", "running"},
	}
	for _, mode := range []OutputFormat{OutputHuman, OutputJSON, OutputJSONL, OutputToon} {
		t.Run("Should retain plugin data in "+string(mode)+" output", func(t *testing.T) {
			run := func(locale string) string {
				t.Helper()
				t.Setenv("COMPOZY_LANG", locale)
				got, err := renderExtensionOutput(t, extensionInstallResultBundle(item, nil, true), mode)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			english, portuguese := run(""), run(cliPortuguese)
			if mode != OutputHuman {
				if english != portuguese {
					t.Fatalf("%s changed from %q to %q", mode, english, portuguese)
				}
				return
			}
			const original = "Installed dependencies first: config, running.\nInstalled active 1.2.3 and turned it on.\n"
			const translated = "Dependências instaladas primeiro: config, running.\n" +
				"A extensão active 1.2.3 foi instalada e ativada.\n"
			if !strings.HasPrefix(english, original) || !strings.HasPrefix(portuguese, translated) {
				t.Fatalf("install confirmation = %q / %q", english, portuguese)
			}
		})
	}
}

func TestExtensionOutputLanguage(t *testing.T) {
	t.Run("Should explain a supervisor disable in both languages", func(t *testing.T) {
		item := ExtensionRecord{
			Name:                "notes",
			ConsecutiveFailures: 5,
			FailureCode:         "restart_limit_reached",
			LastError:           "exit 2",
		}
		for lang, want := range map[string]string{"": "Disabled after 5 failures", cliPortuguese: "Desativada após 5 falhas"} {
			t.Setenv("COMPOZY_LANG", lang)
			got, err := renderExtensionOutput(t, extensionListBundle([]ExtensionRecord{item}), OutputHuman)
			if err != nil || !strings.Contains(got, want) || !strings.Contains(got, "exit 2") ||
				!strings.Contains(got, "compozy extension enable notes") {
				t.Fatalf("list = %q, error = %v", got, err)
			}
		}
	})
	t.Run("Should localize the wait in both the detail and summary without changing TOON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		item := &ExtensionRecord{Name: "active", ConsecutiveFailures: 1, RestartBackoffMS: 1250,
			UptimeSeconds: 1234*3600 + 60}
		human, err := renderExtensionOutput(t, extensionBundle(item), OutputHuman)
		if err != nil || strings.Count(human, "1,25s") != 2 || !strings.Contains(human, "1.234h 1m") {
			t.Fatalf("extension output = %q, error = %v", human, err)
		}
		toon, err := renderExtensionOutput(t, extensionBundle(item), OutputToon)
		if err != nil || !strings.Contains(toon, "backoff 1.25s") || strings.Contains(toon, "1,25s") {
			t.Fatalf("extension TOON = %q, error = %v", toon, err)
		}
	})
	t.Run("Should preserve all milliseconds beyond the duration limit", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		if got := OutputHuman.extensionBackoff(math.MaxInt64); got != "9.223.372.036.854.775.807ms" {
			t.Fatalf("human backoff = %q", got)
		}
		if got := OutputToon.extensionBackoff(math.MaxInt64); got != "9223372036854775807ms" {
			t.Fatalf("TOON backoff = %q", got)
		}
	})
	t.Run("Should localize runtime status only for humans and preserve provider messages", func(t *testing.T) {
		item := ExtensionRecord{
			Name: "disabled", State: "running", Health: "healthy", HealthMessage: "running and healthy",
			Enabled: true, DaemonRunning: true, ConsecutiveFailures: 1234, RestartBackoffMS: 3000,
		}
		output := func(format OutputFormat) string {
			t.Helper()
			rendered, err := renderExtensionOutput(t, extensionBundle(&item), format)
			if err != nil {
				t.Fatal(err)
			}
			return rendered
		}
		t.Setenv("COMPOZY_LANG", "")
		formats := []OutputFormat{OutputJSON, OutputJSONL, OutputToon}
		original := make(map[OutputFormat]string, len(formats))
		for _, format := range formats {
			original[format] = output(format)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		human := output(OutputHuman)
		for _, want := range []string{"1.234 falhas", "nova tentativa em 3s", "disabled", "normal (running and healthy)"} {
			if !strings.Contains(human, want) {
				t.Fatalf("human output = %q, want %q", human, want)
			}
		}
		for _, format := range formats {
			if output(format) != original[format] {
				t.Fatalf("language changed %s output", format)
			}
		}
	})
}

func TestExtensionDurationFormatting(t *testing.T) {
	t.Parallel()

	t.Run("Should format uptime without overflowing time.Duration", func(t *testing.T) {
		t.Parallel()

		if got, want := formatExtensionUptime(math.MaxInt64), "2562047788015215h 30m"; got != want {
			t.Fatalf("formatExtensionUptime(MaxInt64) = %q, want %q", got, want)
		}
	})

	t.Run("Should normalize non-positive duration values", func(t *testing.T) {
		t.Parallel()

		if got := formatExtensionUptime(-1); got != "" {
			t.Fatalf("formatExtensionUptime(-1) = %q, want empty", got)
		}
		if got, want := OutputHuman.extensionBackoff(-1), "0s"; got != want {
			t.Fatalf("OutputHuman.extensionBackoff(-1) = %q, want %q", got, want)
		}
	})

	t.Run("Should preserve the exact backoff duration ceiling", func(t *testing.T) {
		t.Parallel()

		maximum := int64(math.MaxInt64) / int64(time.Millisecond)
		wantMaximum := (time.Duration(maximum) * time.Millisecond).String()
		if got := OutputHuman.extensionBackoff(maximum); got != wantMaximum {
			t.Fatalf("OutputHuman.extensionBackoff(maximum) = %q, want %q", got, wantMaximum)
		}
		wantOverflow := fmt.Sprintf("%dms", maximum+1)
		if got := OutputHuman.extensionBackoff(maximum + 1); got != wantOverflow {
			t.Fatalf("OutputHuman.extensionBackoff(maximum+1) = %q, want %q", got, wantOverflow)
		}
	})

	t.Run("Should keep oversized backoff truthful", func(t *testing.T) {
		t.Parallel()

		if got, want := OutputHuman.extensionBackoff(math.MaxInt64), "9223372036854775807ms"; got != want {
			t.Fatalf("OutputHuman.extensionBackoff(MaxInt64) = %q, want %q", got, want)
		}
	})
}

func TestExtensionSingleRecordBundlesEmitJSONL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		bundle outputBundle
	}{
		{name: "Should emit status as one JSON object", bundle: extensionBundle(&ExtensionRecord{Name: "alpha"})},
		{
			name:   "Should emit remove as one JSON object",
			bundle: extensionRemoveBundle(extensionRemoveItem{Name: "alpha", Status: "removed"}),
		},
		{
			name: "Should emit provenance as one JSON object",
			bundle: extensionProvenanceBundle(ExtensionProvenanceRecord{
				Slug: "acme/alpha", InstalledFrom: "github",
			}),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			output, err := renderExtensionOutput(t, test.bundle, OutputJSONL)
			if err != nil {
				t.Fatalf("writeCommandOutput(jsonl) error = %v", err)
			}
			lines := strings.Split(strings.TrimSpace(output), "\n")
			if len(lines) != 1 {
				t.Fatalf("jsonl lines = %d, want 1; output=%q", len(lines), output)
			}
			var decoded map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(jsonl) error = %v; output=%q", err, output)
			}
		})
	}
}

func TestExtensionLogsOutputCarriesTheStreamEpoch(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the paired cursor in every structured format", func(t *testing.T) {
		t.Parallel()

		epoch := "epoch-alpha"
		snapshot := ExtensionLogsRecord{
			StreamEpoch: epoch,
			Logs: []ExtensionLogRecord{{
				Sequence:    7,
				StreamEpoch: epoch,
				Timestamp:   time.Date(2026, time.July, 20, 10, 0, 0, 0, time.UTC),
				Message:     "ready",
			}},
		}
		bundle := extensionLogsBundle(snapshot)

		jsonOutput, err := renderExtensionOutput(t, bundle, OutputJSON)
		if err != nil {
			t.Fatalf("writeCommandOutput(json) error = %v", err)
		}
		var decodedSnapshot ExtensionLogsRecord
		if err := json.Unmarshal([]byte(jsonOutput), &decodedSnapshot); err != nil {
			t.Fatalf("json.Unmarshal(extension logs snapshot) error = %v", err)
		}
		if !reflect.DeepEqual(decodedSnapshot, snapshot) {
			t.Fatalf("extension logs JSON = %#v, want %#v", decodedSnapshot, snapshot)
		}

		jsonlOutput, err := renderExtensionOutput(t, bundle, OutputJSONL)
		if err != nil {
			t.Fatalf("writeCommandOutput(jsonl) error = %v", err)
		}
		var decodedEntry ExtensionLogRecord
		if err := json.Unmarshal([]byte(strings.TrimSpace(jsonlOutput)), &decodedEntry); err != nil {
			t.Fatalf("json.Unmarshal(extension logs JSONL) error = %v", err)
		}
		if decodedEntry.StreamEpoch != epoch || decodedEntry.Sequence != 7 {
			t.Fatalf("extension logs JSONL = %#v, want epoch %q and sequence 7", decodedEntry, epoch)
		}

		toonOutput, err := renderExtensionOutput(t, bundle, OutputToon)
		if err != nil {
			t.Fatalf("writeCommandOutput(toon) error = %v", err)
		}
		for _, want := range []string{"stream_epoch", epoch, "7", "ready"} {
			if !strings.Contains(toonOutput, want) {
				t.Fatalf("extension logs TOON = %q, want %q", toonOutput, want)
			}
		}
	})
}

func TestExtensionLogResetOutputPreservesAnEmptyReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve an identified empty replacement in every structured format", func(t *testing.T) {
		t.Parallel()

		bundle := extensionLogResetBundle(ExtensionLogsRecord{
			Logs: []ExtensionLogRecord{}, StreamEpoch: "epoch-empty",
		})
		for _, format := range []OutputFormat{OutputJSON, OutputJSONL} {
			output, err := renderExtensionOutput(t, bundle, format)
			if err != nil {
				t.Fatalf("writeCommandOutput(%s) error = %v", format, err)
			}
			var decoded extensionLogResetRecord
			if err := json.Unmarshal([]byte(strings.TrimSpace(output)), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(%s reset) error = %v", format, err)
			}
			if decoded.Event != "extension_log_reset" ||
				decoded.StreamEpoch != "epoch-empty" ||
				len(decoded.Logs) != 0 {
				t.Fatalf("extension log reset %s = %#v, want identified empty reset", format, decoded)
			}
		}

		toonOutput, err := renderExtensionOutput(t, bundle, OutputToon)
		if err != nil {
			t.Fatalf("writeCommandOutput(toon reset) error = %v", err)
		}
		for _, want := range []string{"extension_log_reset", "epoch-empty", "log_count", "(empty)"} {
			if !strings.Contains(toonOutput, want) {
				t.Fatalf("extension log reset TOON = %q, want %q", toonOutput, want)
			}
		}
	})
}

func TestExtensionListShowsPassiveUpdate(t *testing.T) {
	t.Parallel()

	t.Run("Should show the remote version without an update flag", func(t *testing.T) {
		t.Parallel()

		bundle := extensionListBundle([]ExtensionRecord{{
			Name: "alpha", Version: "0.1.0", UpdateAvailable: true, RemoteVersion: "0.2.0",
		}})
		output, err := bundle.human()
		if err != nil {
			t.Fatalf("extensionListBundle().human() error = %v", err)
		}
		for _, want := range []string{"Update", "→ 0.2.0"} {
			if !strings.Contains(output, want) {
				t.Fatalf("extension list output = %q, want %q", output, want)
			}
		}
	})
}

func TestExtensionSearchShowsPassiveUpdate(t *testing.T) {
	t.Parallel()

	t.Run("Should show the remote version without an update flag", func(t *testing.T) {
		t.Parallel()

		bundle := extensionSearchBundle(ExtensionSearchRecord{Items: []extensionSearchItem{{
			Slug: "acme/alpha", Name: "alpha", Version: "0.2.0", UpdateAvailable: true,
		}}})
		output, err := bundle.human()
		if err != nil {
			t.Fatalf("extensionSearchBundle().human() error = %v", err)
		}
		for _, want := range []string{"Update", "→ 0.2.0"} {
			if !strings.Contains(output, want) {
				t.Fatalf("extension search output = %q, want %q", output, want)
			}
		}
	})
}

func TestExtensionStatusShowsFailureSummary(t *testing.T) {
	t.Parallel()

	t.Run("Should explain failure count and restart backoff", func(t *testing.T) {
		t.Parallel()

		bundle := extensionBundle(&ExtensionRecord{
			Name:                "alpha",
			Enabled:             true,
			State:               "errored",
			Health:              "unhealthy",
			ConsecutiveFailures: 4,
			RestartBackoffMS:    8000,
		})
		output, err := bundle.human()
		if err != nil {
			t.Fatalf("extensionBundle().human() error = %v", err)
		}
		for _, want := range []string{
			"Consecutive Failures:",
			"4",
			"Restart Backoff:",
			"8s",
			"Summary:",
			"crash-looping (4 failures, backoff 8s)",
		} {
			if !strings.Contains(output, want) {
				t.Fatalf("extension status output = %q, want %q", output, want)
			}
		}
	})
}

func TestExtensionAgentPluginOutputContract(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve successful install output when home resolution fails", func(t *testing.T) {
		t.Parallel()
		deps := commandDeps{resolveHome: func() (compozyconfig.HomePaths, error) {
			return compozyconfig.HomePaths{}, fmt.Errorf("home unavailable")
		}}
		item := ExtensionRecord{Name: "acme.tools", Format: string(extensionpkg.FormatAgentPlugin)}
		report := extensionInstallValidationReport(deps, extensionInstallPlan{}, &item)
		if report != nil {
			t.Fatalf("install report = %+v, want unavailable", report)
		}
		bundle := extensionInstallSuccessBundle(&item, report)
		for _, format := range []OutputFormat{OutputHuman, OutputJSON, OutputJSONL, OutputToon} {
			output, err := renderExtensionOutput(t, bundle, format)
			if err != nil {
				t.Fatalf("install %s output error = %v", format, err)
			}
			if !strings.Contains(output, item.Name) {
				t.Fatalf("install %s output = %q, want installed identity", format, output)
			}
			if format == OutputHuman {
				for _, want := range []string{
					"✓ install acme.tools", "warning: validation report is unavailable",
					"next: compozy extension enable acme.tools", "Format:", "agent plugin",
				} {
					if !strings.Contains(output, want) {
						t.Fatalf("install human output = %q, want %q", output, want)
					}
				}
			}
		}
	})

	// Invariant: report reloads retain the approved client identity across source directory names.
	t.Run("Should report a root client plugin with its approved install identity", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if err := os.WriteFile(
			filepath.Join(root, "plugin.json"),
			[]byte(`{"name":"Display Name","version":"1.2.0"}`),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		item := ExtensionRecord{Name: "acme.tools", Format: string(extensionpkg.FormatAgentPlugin)}
		plan := extensionInstallPlan{Attempts: []InstallExtensionRequest{{
			Source: contract.InstallExtensionSourceLocalPath, Ref: root,
		}}}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		deps := commandDeps{resolveHome: func() (compozyconfig.HomePaths, error) { return homePaths, nil }}
		report := extensionInstallValidationReport(deps, plan, &item)
		if report == nil || report.Status != "valid" || report.Name != item.Name {
			t.Fatalf("install report = %+v, want valid approved identity %q", report, item.Name)
		}
		for _, format := range []OutputFormat{OutputHuman, OutputJSON} {
			output, err := renderExtensionOutput(t, extensionInstallSuccessBundle(&item, report), format)
			if err != nil || !strings.Contains(output, item.Name) {
				t.Fatalf("install %s output = %q, error = %v", format, output, err)
			}
		}
	})

	t.Run("Should retain native precedence without resolving plugin data", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for name, content := range map[string]string{
			"extension.toml": "[extension]\nname = \"acme@tools\"\nversion = \"1.0.0\"\nmin_compozy_version = \"0.3.0-beta.1\"\n",
			"plugin.json":    `{"name":"client"}`,
		} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		prepared, err := prepareExtensionInstall(root)
		if err != nil {
			t.Fatal(err)
		}
		item := ExtensionRecord{Name: prepared.Manifest.Name, Format: string(extensionpkg.FormatCompozy)}
		deps := commandDeps{resolveHome: func() (compozyconfig.HomePaths, error) {
			t.Error("native report must not resolve plugin data")
			return compozyconfig.HomePaths{}, fmt.Errorf("home unavailable")
		}}
		plan := extensionInstallPlan{Attempts: []InstallExtensionRequest{{
			Source: contract.InstallExtensionSourceLocalPath, Ref: root,
		}}}
		report := extensionInstallValidationReport(deps, plan, &item)
		if report == nil || report.Status != "valid" || !report.DualManifest {
			t.Fatalf("native install report = %+v, want valid dual manifest", report)
		}
		human, err := extensionInstallSuccessBundle(&item, report).human()
		if err != nil || strings.Count(human, "(native manifest wins)") != 1 {
			t.Fatalf("native install output = %q, %v; want one precedence note", human, err)
		}
	})

	t.Run("Should reject foreign root schemas consistently with local installation", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "plugin.json"),
			[]byte(`{"$schema":"https://example.com/foreign.schema.json","name":"foreign"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		report, validationErr := extensionpkg.ValidateBundleReport(root)
		if validationErr == nil && report.Status == "valid" {
			t.Fatalf("foreign schema accepted: %+v", report)
		}
		if _, err := prepareExtensionInstall(root); err == nil {
			t.Fatal("local installer accepted foreign schema")
		}
	})

	t.Run("Should accept root client manifests consistently with local installation", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "client")
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "plugin.json"),
			[]byte(`{"name":"Client Display Name"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		report, err := extensionpkg.ValidateBundleReport(root)
		if err != nil || report.Status != "valid" || report.Name != "client" {
			t.Fatalf("root client validation = %+v, %v", report, err)
		}
		prepared, err := prepareExtensionInstall(root)
		if err != nil || prepared.Manifest.Name != report.Name {
			t.Fatalf("local installer identity = %+v, %v", prepared.Manifest, err)
		}
	})

	t.Run("Should report MCP servers against installed data instead of source data", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "source", "plugins", "approved")
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "mcp.json"), []byte(
			`{"mcpServers":{"local":{"command":"node","cwd":"${CLAUDE_PLUGIN_DATA}/work"}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		sourceData := filepath.Join(filepath.Dir(filepath.Dir(root)), "extension-data", "approved")
		if err := os.MkdirAll(sourceData, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(sourceData, "work")); err != nil {
			t.Fatal(err)
		}
		preview, err := extensionpkg.ValidateBundleReport(root)
		if err != nil || len(preview.WouldIngest) != 0 || len(preview.Issues) == 0 {
			t.Fatalf("source validation = %+v, %v; want skipped server", preview, err)
		}
		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		deps := commandDeps{resolveHome: func() (compozyconfig.HomePaths, error) { return homePaths, nil }}
		item := ExtensionRecord{Name: "approved", Format: string(extensionpkg.FormatAgentPlugin)}
		plan := extensionInstallPlan{Attempts: []InstallExtensionRequest{{
			Source: contract.InstallExtensionSourceLocalPath, Ref: root,
		}}}
		report := extensionInstallValidationReport(deps, plan, &item)
		if report == nil || report.Status != "valid" || len(report.WouldIngest) != 1 || len(report.Issues) != 1 ||
			report.Issues[0].Code != "client_mcp_discovered" {
			t.Fatalf("installed report = %+v; want accepted MCP server", report)
		}
	})

	report := &extensionpkg.ValidationReport{
		Status: "valid", Format: string(extensionpkg.FormatAgentPlugin), Name: "acme.tools", Version: "1.2.0",
		WouldIngest: []contract.ExtensionValidationComponent{
			{Kind: "skill", Name: "deploy", Detail: "skills/deploy"},
			{Kind: "mcp_server", Name: "deployment-api", Transport: "streamable-http", Detail: "streamable-http"},
		},
		Issues: []contract.ValidationIssue{{
			Scope: "mcp:legacy-events", Message: "sse transport is not supported",
			Severity: contract.IssueSeverityWarn,
		}},
	}
	diagnostic := contract.DiagnosticItem{
		Code:     diagnosticcontract.CodeExtensionAgentPluginComponentSkipped,
		Severity: contract.SeverityWarn,
		Message:  "mcp server \"legacy-events\": sse transport is not supported",
		Evidence: map[string]any{"scope": "mcp:legacy-events", "component": "mcp_server"},
	}
	item := ExtensionRecord{
		Name: "acme.tools", Version: "1.2.0", Type: "resource", Format: string(extensionpkg.FormatAgentPlugin),
		Source: "user", Diagnostics: []contract.DiagnosticItem{diagnostic},
	}

	t.Run("Should render install format ingested skipped and portable next step", func(t *testing.T) {
		t.Parallel()

		human, err := extensionInstallSuccessBundle(&item, report).human()
		if err != nil {
			t.Fatalf("extensionInstallSuccessBundle().human() error = %v", err)
		}
		for _, want := range []string{
			"✓ install acme.tools", "Format: agent plugin", "Ingested", "skill", "deploy", "skills/deploy",
			"Skipped", "legacy-events", "sse transport is not supported",
			"next: compozy extension enable acme.tools", "Format:", "agent plugin",
		} {
			if !strings.Contains(human, want) {
				t.Fatalf("portable install output = %q, want %q", human, want)
			}
		}
		if strings.Index(human, "Ingested") > strings.Index(human, "next:") {
			t.Fatalf("portable install output orders report after next step: %q", human)
		}
	})

	t.Run("Should point an already enabled portable install to status", func(t *testing.T) {
		t.Parallel()

		enabled := item
		enabled.Enabled = true
		human, err := extensionInstallSuccessBundle(&enabled, report).human()
		if err != nil {
			t.Fatalf("extensionInstallSuccessBundle(enabled).human() error = %v", err)
		}
		if !strings.Contains(human, "next: compozy extension status acme.tools") ||
			strings.Contains(human, "next: compozy extension enable acme.tools") {
			t.Fatalf("enabled portable install output = %q, want status next step", human)
		}
	})

	t.Run("Should preserve native install human shape", func(t *testing.T) {
		t.Parallel()

		native := ExtensionRecord{Name: "native", Version: "1.0.0", Type: "resource", Format: "compozy"}
		human, err := extensionInstallSuccessBundle(&native, nil).human()
		if err != nil {
			t.Fatalf("extensionInstallSuccessBundle(native).human() error = %v", err)
		}
		want := renderHumanBlocks(
			"✓ install native",
			"next: compozy extension status native",
			extensionHumanDetail(&native, false),
		)
		if human != want || strings.Contains(human, "Format:") || strings.Contains(human, "Ingested") {
			t.Fatalf("native install output = %q, want legacy shape %q", human, want)
		}
	})

	t.Run("Should render dual manifest note exactly once", func(t *testing.T) {
		t.Parallel()

		dual := &extensionpkg.ValidationReport{DualManifest: true, Format: string(extensionpkg.FormatCompozy)}
		human, err := extensionInstallSuccessBundle(
			&ExtensionRecord{Name: "dual-target", Format: string(extensionpkg.FormatCompozy)}, dual,
		).human()
		if err != nil {
			t.Fatalf("extensionInstallSuccessBundle(dual).human() error = %v", err)
		}
		note := "note: directory carries both extension.toml and plugin.json; installed as a CompozyOS extension " +
			"(native manifest wins)"
		if strings.Count(human, note) != 1 {
			t.Fatalf("dual install output = %q, want one %q", human, note)
		}
	})

	t.Run("Should render install and validate in all four output modes", func(t *testing.T) {
		t.Parallel()

		bundles := []struct {
			name   string
			bundle outputBundle
		}{
			{name: "install", bundle: extensionInstallSuccessBundle(&item, report)},
			{name: "validate", bundle: extensionValidationBundle(report)},
		}
		for _, test := range bundles {
			t.Run("Should render "+test.name+" semantically", func(t *testing.T) {
				t.Parallel()

				for _, format := range []OutputFormat{OutputHuman, OutputJSON, OutputJSONL, OutputToon} {
					t.Run("Should render "+string(format)+" output", func(t *testing.T) {
						t.Parallel()

						output, err := renderExtensionOutput(t, test.bundle, format)
						if err != nil {
							t.Fatalf("writeCommandOutput(%s) error = %v", format, err)
						}
						if strings.TrimSpace(output) == "" {
							t.Fatalf("writeCommandOutput(%s) = empty", format)
						}
					})
				}
			})
		}
	})

	t.Run("Should render warn and fatal validation verdicts", func(t *testing.T) {
		t.Parallel()

		validHuman, err := extensionValidationBundle(report).human()
		if err != nil {
			t.Fatalf("extensionValidationBundle(valid).human() error = %v", err)
		}
		for _, want := range []string{"Status:", "valid", "Format:", "agent plugin", "WARN mcp:legacy-events"} {
			if !strings.Contains(validHuman, want) {
				t.Fatalf("portable validation output = %q, want %q", validHuman, want)
			}
		}
		if validationHasErrors(report.Issues) {
			t.Fatal("validationHasErrors(warn-only) = true, want false")
		}
		fatal := &extensionpkg.ValidationReport{
			Status: "invalid", Format: string(extensionpkg.FormatAgentPlugin),
			Issues: []contract.ValidationIssue{{
				Path: "plugin.json", Scope: "plugin.json", Message: "name is invalid",
				Severity: contract.IssueSeverityError,
			}},
		}
		fatalHuman, err := extensionValidationBundle(fatal).human()
		if err != nil {
			t.Fatalf("extensionValidationBundle(fatal).human() error = %v", err)
		}
		if !strings.Contains(fatalHuman, "Status:") || !strings.Contains(fatalHuman, "invalid") ||
			!strings.Contains(fatalHuman, "ERROR plugin.json") || !validationHasErrors(fatal.Issues) {
			t.Fatalf("fatal portable validation output = %q, want invalid ERROR verdict", fatalHuman)
		}
	})

	t.Run("Should summarize recorded degradation", func(t *testing.T) {
		t.Parallel()

		degraded := item
		degraded.Enabled = true
		degraded.DaemonRunning = true
		degraded.Health = "healthy"
		if got, want := extensionRuntimeSummary(&degraded, OutputHuman), "running (1 component skipped)"; got != want {
			t.Fatalf("extensionRuntimeSummary() = %q, want %q", got, want)
		}
	})

	t.Run("Should render ingestion reports for every portable batch update", func(t *testing.T) {
		t.Parallel()

		secondReport := *report
		secondReport.Name = "beta.tools"
		items := []extensionUpdateItem{
			{Name: "acme.tools", Status: "updated", Path: "/extensions/acme.tools"},
			{Name: "beta.tools", Status: "updated", Path: "/extensions/beta.tools"},
		}
		portable := []extensionPortableUpdateOutput{
			{Update: items[0], Report: report, DataPath: "/data/acme.tools"},
			{Update: items[1], Report: &secondReport, DataPath: "/data/beta.tools"},
		}
		human, err := extensionUpdatesSuccessBundle(items, portable).human()
		if err != nil {
			t.Fatalf("extensionUpdatesSuccessBundle().human() error = %v", err)
		}
		for _, want := range []string{
			"✓ update acme.tools", "✓ update beta.tools", "/data/acme.tools", "/data/beta.tools",
			"next: compozy extension status acme.tools", "next: compozy extension status beta.tools",
		} {
			if !strings.Contains(human, want) {
				t.Fatalf("portable batch update output = %q, want %q", human, want)
			}
		}
		if strings.Count(human, "Format: agent plugin") != 2 {
			t.Fatalf("portable batch update output = %q, want two ingestion reports", human)
		}
	})
}

func TestExtensionRemoveOutputReportsDataCleanup(t *testing.T) {
	t.Parallel()

	t.Run("Should report the install and data paths removed", func(t *testing.T) {
		t.Parallel()

		human, err := extensionRemoveBundle(extensionRemoveItem{
			Name: "acme.tools", Path: "/home/alex/.compozy/extensions/acme.tools",
			DataPath: "/home/alex/.compozy/extension-data/acme.tools", Status: "removed",
		}).human()
		if err != nil {
			t.Fatalf("extensionRemoveBundle().human() error = %v", err)
		}
		if strings.Count(human, "removed:") != 2 {
			t.Fatalf("remove output = %q, want two removed lines", human)
		}
		toon, err := extensionRemoveBundle(extensionRemoveItem{
			Name: "acme.tools", Path: "/home/alex/.compozy/extensions/acme.tools",
			DataPath: "/home/alex/.compozy/extension-data/acme.tools", Status: "removed",
		}).toon()
		if err != nil {
			t.Fatalf("extensionRemoveBundle().toon() error = %v", err)
		}
		if !strings.Contains(toon, "data_path") ||
			!strings.Contains(toon, "/home/alex/.compozy/extension-data/acme.tools") {
			t.Fatalf("remove TOON = %q, want data cleanup path", toon)
		}
	})

	t.Run("Should report quarantined data as a successful warning", func(t *testing.T) {
		t.Parallel()

		quarantine := "/home/alex/.compozy/extension-data/acme.tools.removed-1755280000"
		human, err := extensionRemoveBundle(extensionRemoveItem{
			Name: "acme.tools", Path: "/home/alex/.compozy/extensions/acme.tools",
			DataPath: "/home/alex/.compozy/extension-data/acme.tools", QuarantinePath: quarantine, Status: "removed",
		}).human()
		if err != nil {
			t.Fatalf("extensionRemoveBundle(quarantined).human() error = %v", err)
		}
		for _, want := range []string{"✓ remove acme.tools", "warning: data directory could not be removed", quarantine,
			"a fresh install of acme.tools starts empty"} {
			if !strings.Contains(human, want) {
				t.Fatalf("quarantined remove output = %q, want %q", human, want)
			}
		}
	})
}

func TestExtensionSuccessBundlesNameNextStep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		verb string
		next string
	}{
		{verb: "dev", next: "compozy extension logs alpha --follow"},
		{verb: "install", next: "compozy extension status alpha"},
		{verb: "reload", next: "compozy extension logs alpha --follow"},
	}
	for _, test := range tests {
		t.Run("Should render "+test.verb+" confirmation", func(t *testing.T) {
			t.Parallel()

			bundle := extensionSuccessBundle(test.verb, &ExtensionRecord{Name: "alpha"})
			output, err := bundle.human()
			if err != nil {
				t.Fatalf("extensionSuccessBundle(%s).human() error = %v", test.verb, err)
			}
			for _, want := range []string{"✓ " + test.verb + " alpha", "next: " + test.next} {
				if !strings.Contains(output, want) {
					t.Fatalf("extension success output = %q, want %q", output, want)
				}
			}

			jsonOutput, err := renderExtensionOutput(t, bundle, OutputJSON)
			if err != nil {
				t.Fatalf("writeCommandOutput(json) error = %v", err)
			}
			var decoded ExtensionRecord
			if err := json.Unmarshal([]byte(jsonOutput), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(success) error = %v", err)
			}
			if decoded.Name != "alpha" {
				t.Fatalf("structured success name = %q, want alpha", decoded.Name)
			}
		})
	}
}

func TestExtensionEnableOutputUsesTheActionResult(t *testing.T) {
	t.Parallel()

	t.Run("Should enumerate started automation and preserve JSON exactly", func(t *testing.T) {
		t.Parallel()

		result := ExtensionEnableRecord{
			Extension: ExtensionRecord{
				Name:       "alpha",
				Enabled:    true,
				State:      "active",
				MissingEnv: []string{"API_KEY"},
			},
			AutomationStarted: []string{"alpha/daily", "alpha/on-task"},
		}
		bundle := extensionEnableBundle(&result)
		human, err := bundle.human()
		if err != nil {
			t.Fatalf("extensionEnableBundle().human() error = %v", err)
		}
		for _, want := range []string{
			"✓ Enabled alpha",
			"Automation started",
			"alpha/daily, alpha/on-task",
			"compozy extension secrets set alpha --env API_KEY",
		} {
			if !strings.Contains(human, want) {
				t.Fatalf("enable human output = %q, want %q", human, want)
			}
		}
		encoded, err := renderExtensionOutput(t, bundle, OutputJSON)
		if err != nil {
			t.Fatalf("writeCommandOutput(json) error = %v", err)
		}
		var decoded ExtensionEnableRecord
		if err := json.Unmarshal([]byte(encoded), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(enable) error = %v", err)
		}
		if !reflect.DeepEqual(decoded, result) {
			t.Fatalf("enable JSON = %#v, want %#v", decoded, result)
		}
	})

	t.Run("Should suggest status when only the daemon supplies an input", func(t *testing.T) {
		t.Parallel()

		human, err := extensionEnableBundle(&ExtensionEnableRecord{
			Extension: ExtensionRecord{Name: "alpha", Enabled: true, DaemonEnv: []string{"REGION"}},
		}).human()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(human, "next: compozy extension status alpha") || !strings.Contains(human, "REGION") ||
			strings.Contains(human, "secrets set") {
			t.Fatalf("enable human output = %q, want status and the daemon-only name", human)
		}
	})

	t.Run("Should omit the automation section for an empty kit", func(t *testing.T) {
		t.Parallel()

		human, err := extensionEnableBundle(&ExtensionEnableRecord{
			Extension: ExtensionRecord{Name: "empty", Enabled: true},
		}).human()
		if err != nil {
			t.Fatalf("extensionEnableBundle().human() error = %v", err)
		}
		if strings.Contains(human, "Automation started") {
			t.Fatalf("empty enable output = %q, want no automation section", human)
		}
	})
}

func TestExtensionInventoryPreviewAndSecretsOutputParity(t *testing.T) {
	t.Parallel()

	inventory := ExtensionInventoryRecord{
		Extension: "alpha", Enabled: true,
		Items: []ExtensionKitItemRecord{{Kind: "agent", ID: "agent/alpha/writer", Name: "writer", Live: true}},
	}
	secrets := ExtensionSecretsRecord{
		DeclaredEnv:  []string{"API_KEY"},
		BoundEnvKeys: []string{"API_KEY", "OLD_KEY"},
		Bindings: []contract.ExtensionSecretBindingPayload{
			{EnvName: "API_KEY", MCPServer: "deployment-api", HeaderName: "X-Deployment-Key"},
			{EnvName: "OLD_KEY", Stale: true},
		},
	}

	testCases := []struct {
		name       string
		bundle     outputBundle
		wantHuman  []string
		wantTOON   []string
		newDecoded func() any
		want       any
	}{
		{
			name:       "Should render inventory",
			bundle:     extensionInventoryBundle(inventory),
			wantHuman:  []string{"Extension inventory", "writer", "agent/alpha/writer", "true"},
			wantTOON:   []string{"extension_inventory", "items", "writer"},
			newDecoded: func() any { return &ExtensionInventoryRecord{} },
			want:       inventory,
		},
		{
			name:   "Should render presence-only secrets",
			bundle: extensionSecretsBundle(secrets),
			wantHuman: []string{
				"Extension Secrets", "API_KEY", "remote-header deployment-api:X-Deployment-Key",
				"OLD_KEY", "Stale Bindings",
			},
			wantTOON: []string{
				"extension_secrets", "stale_env_keys", "OLD_KEY", "bindings", "deployment-api", "X-Deployment-Key",
			},
			newDecoded: func() any { return &ExtensionSecretsRecord{} },
			want:       secrets,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			human, err := testCase.bundle.human()
			if err != nil {
				t.Fatalf("human output error = %v", err)
			}
			for _, want := range testCase.wantHuman {
				if !strings.Contains(human, want) {
					t.Fatalf("human output = %q, want %q", human, want)
				}
			}
			for _, format := range []OutputFormat{OutputJSON, OutputJSONL} {
				t.Run("Should preserve the payload in "+string(format)+" output", func(t *testing.T) {
					t.Parallel()

					encoded, err := renderExtensionOutput(t, testCase.bundle, format)
					if err != nil {
						t.Fatalf("writeCommandOutput(%s) error = %v", format, err)
					}
					decoded := testCase.newDecoded()
					if err := json.Unmarshal([]byte(strings.TrimSpace(encoded)), decoded); err != nil {
						t.Fatalf("json.Unmarshal(%s) error = %v; output=%q", format, err, encoded)
					}
					if !reflect.DeepEqual(reflect.ValueOf(decoded).Elem().Interface(), testCase.want) {
						t.Fatalf("%s decoded = %#v, want %#v", format, decoded, testCase.want)
					}
				})
			}
			toon, err := renderExtensionOutput(t, testCase.bundle, OutputToon)
			if err != nil {
				t.Fatalf("writeCommandOutput(toon) error = %v", err)
			}
			for _, want := range testCase.wantTOON {
				if !strings.Contains(toon, want) {
					t.Fatalf("toon output = %q, want %q", toon, want)
				}
			}
		})
	}
}

func renderExtensionOutput(t *testing.T, bundle outputBundle, format OutputFormat) (string, error) {
	t.Helper()

	command := &cobra.Command{Use: "test"}
	command.Flags().StringP(outputFlagName, "o", string(format), "")
	command.Flags().Bool(jsonFlagName, false, "")
	var output bytes.Buffer
	command.SetOut(&output)
	err := writeCommandOutput(command, bundle)
	return output.String(), err
}

func TestExtensionInstallEnableFailureOutput(t *testing.T) {
	t.Parallel()
	t.Run("Should retain successful install and provide enable retry", func(t *testing.T) {
		t.Parallel()
		item := ExtensionRecord{
			Name:    "broken",
			Version: "1.0.0",
			InstallEnableError: &contract.ExtensionEnableError{
				Error: "couldn't turn on broken",
				Code:  "manifest_permission_denied",
			},
		}
		bundle := extensionInstallSuccessBundle(&item, nil)
		human, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(human, "couldn't turn on broken") ||
			!strings.Contains(human, "manifest_permission_denied") ||
			!strings.Contains(human, "Retry: compozy extension enable broken") {
			t.Fatalf("human output = %q", human)
		}
		data, err := json.Marshal(bundle.jsonValue)
		if err != nil {
			t.Fatal(err)
		}
		var payload contract.InstallExtensionResponse
		if err := json.Unmarshal(data, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Extension.Enabled || payload.EnableError == nil ||
			payload.EnableError.Code != "manifest_permission_denied" {
			t.Fatalf("json = %s", data)
		}
	})
}

func TestExtensionDevLanguage(t *testing.T) {
	t.Run("Should preserve log messages, cursor and event names across a reset", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		snapshot := ExtensionLogsRecord{
			StreamEpoch: "active",
			Logs: []ExtensionLogRecord{
				{StreamEpoch: "active", Sequence: 7, Timestamp: fixedTestNow, Message: "deleted"},
			},
		}
		bundle := extensionLogResetBundle(snapshot)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "Fluxo de logs da extensão reiniciado · active") ||
			!strings.Contains(got, "12:00:00 #7") || !strings.Contains(got, "deleted") {
			t.Fatalf("human log reset = %q, %v", got, err)
		}
		raw, err := json.Marshal(bundle.jsonValue)
		if err != nil || !strings.Contains(string(raw), "extension_log_reset") ||
			!strings.Contains(string(raw), "active") {
			t.Fatalf("machine log reset = %s, %v", raw, err)
		}
	})
	t.Run("Should name both cursor flags before opening a log stream", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), "extension", "logs", "active", "--after", "1")
		assertErrorContains(t, err, "--stream-epoch is required with --after")
		if got, ok := renderHumanExecutionError(
			err,
		); !ok ||
			!strings.Contains(got, "informe --stream-epoch ao usar --after") {
			t.Fatalf("cursor refusal = %q", got)
		}
	})
}

func TestExtensionManifestLanguage(t *testing.T) {
	t.Run("Should translate hook registration guidance and preserve the event name", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		invalid := &extensionpkg.ManifestValidationError{
			Field: "hook_events", Value: "input.pre_submit", Message: "Register a one-shot SDK hook handler.",
		}
		got, ok := renderHumanExecutionError(invalid)
		if !ok || !strings.Contains(got, invalid.Value) ||
			!strings.Contains(got, "Registre um handler de execução única") {
			t.Fatalf("localized hook refusal = %q", got)
		}
	})
	t.Run("Should preserve quoted values and field names in typed and reported manifest failures", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		invalid := &extensionpkg.ManifestValidationError{
			Field: "resources.tools.active", Value: "active\") queued", Message: "unknown field",
		}
		report := &extensionpkg.ValidationReport{Issues: []extensionpkg.ValidationIssue{{
			Path: "extension.toml", Line: 15, Column: 4, Field: invalid.Field, Message: invalid.Error(),
			Severity: extensionpkg.IssueSeverityError,
		}}}
		bundle := extensionValidationBundle(report)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "extension.toml:15:4") {
			t.Fatalf("human manifest report = %q, %v", got, err)
		}
		failure, ok := renderHumanExecutionError(invalid)
		if !ok || report.Issues[0].Message != invalid.Error() {
			t.Fatalf("manifest failure = %q, machine report = %#v", failure, report.Issues)
		}
		for _, text := range []string{got, failure} {
			if !strings.Contains(text, "resources.tools.active") || !strings.Contains(text, "campo desconhecido") ||
				!strings.Contains(text, fmt.Sprintf("%q", invalid.Value)) {
				t.Fatalf("localized manifest issue = %q", text)
			}
		}
	})
	t.Run("Should keep third-party validation details intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		report := &extensionpkg.ValidationReport{Format: string(extensionpkg.FormatAgentPlugin),
			Issues: []extensionpkg.ValidationIssue{
				{
					Path:     "plugin.json",
					Message:  "plugin.json must be a regular file",
					Severity: extensionpkg.IssueSeverityError,
				},
				{Path: "third-party", Message: "active", Severity: extensionpkg.IssueSeverityError},
			},
		}
		got, err := extensionValidationBundle(report).human()
		if err != nil || !strings.Contains(got, "plugin.json deve ser um arquivo regular") ||
			!strings.Contains(got, "third-party:  active") {
			t.Fatalf("portable report = %q, %v", got, err)
		}
	})
}

func TestTranscriptComponentLanguage(t *testing.T) {
	t.Run("Should render node counts and sizes without rewriting component data", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		preview := contract.RenderExtensionComponentResponse{Component: "ext.active", Nodes: 1, Bytes: 1536}
		preview.Block.Root.Type = transcriptblock.NodeText
		preview.Block.Root.Props = json.RawMessage("{\"text\":\"active\"}")
		bundle := extensionComponentRenderBundle(preview)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "ext.active  ok  1 nó  1,5 KiB") ||
			!strings.Contains(got, "text {\"text\":\"active\"}") {
			t.Fatalf("human preview = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "1536") || !strings.Contains(toon, "ext.active") {
			t.Fatalf("TOON preview = %q, %v", toon, err)
		}
	})
	t.Run("Should keep the props error code and pointer without printing the input", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := readExtensionComponentProps("private-marker")
		assertErrorContains(t, err, "component_props_invalid: /: expected valid JSON")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "component_props_invalid") ||
			!strings.Contains(got, "/: informe um JSON válido") ||
			strings.Contains(got, "private-marker") {
			t.Fatal("expected a localized component error without the supplied input")
		}
	})
}
