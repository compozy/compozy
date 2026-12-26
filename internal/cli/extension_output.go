package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func extensionListBundle(items []ExtensionRecord) outputBundle {
	return listBundle(
		items,
		items,
		"Extensions",
		[]string{
			automationNameValue,
			versionValue,
			extensionUpdateValue,
			sessionTypeValue,
			authoredContextStateValue,
			authoredContextSourceValue,
			"Missing Env",
			extensionCapabilitiesValue,
			extensionUnmetDependenciesValue,
		},
		"extensions",
		[]string{
			automationNameKey,
			versionKey,
			updateUpdateKey,
			extensionTypeKey,
			stateKey,
			automationSourceKey,
			extensionMissingEnvKey,
			extensionCapabilitiesKey,
			extensionUnmetDependenciesKey,
		},
		func(item ExtensionRecord) []string {
			return []string{
				stringOrDash(item.Name),
				stringOrDash(item.Version),
				stringOrDash(humanLabel(extensionUpdateLabel(item.UpdateAvailable, item.RemoteVersion))),
				stringOrDash(item.Type),
				extensionListState(&item),
				stringOrDash(item.Source),
				stringOrDash(strings.Join(item.MissingEnv, ", ")),
				stringOrDash(strings.Join(item.Capabilities, ", ")),
				stringOrDash(extensionUnmetDependenciesLabel(item.UnmetDependencies, OutputHuman)),
			}
		},
		func(item ExtensionRecord) []string {
			return []string{
				item.Name,
				item.Version,
				extensionUpdateLabel(item.UpdateAvailable, item.RemoteVersion),
				item.Type,
				item.State,
				item.Source,
				strings.Join(item.MissingEnv, "|"),
				strings.Join(item.Capabilities, "|"),
				extensionUnmetDependenciesLabel(item.UnmetDependencies, OutputToon),
			}
		},
	)
}

func extensionBundle(item *ExtensionRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, item)
		},
		human: func() (string, error) {
			return extensionHumanDetail(item, true), nil
		},
		toon: func() (string, error) {
			diagnosticsJSON, err := json.Marshal(item.Diagnostics)
			if err != nil {
				return "", fmt.Errorf("cli: marshal extension diagnostics output: %w", err)
			}
			return renderToonObject(extensionExtensionKey, []string{
				automationNameKey,
				versionKey,
				extensionTypeKey,
				cliFormatKey,
				automationSourceKey,
				extensionEnabledKey,
				stateKey,
				"daemon_running",
				cliPIDKey,
				"uptime_seconds",
				extensionHealthKey,
				"last_error",
				extensionCapabilitiesKey,
				configPermissionsKey,
				"requires_env",
				extensionMissingEnvKey,
				"consecutive_failures",
				"restart_backoff_ms",
				"summary",
				"diagnostics",
				extensionUnmetDependenciesKey,
			}, []string{
				item.Name,
				item.Version,
				item.Type,
				item.Format,
				item.Source,
				fmt.Sprintf("%t", item.Enabled),
				item.State,
				fmt.Sprintf("%t", item.DaemonRunning),
				fmt.Sprintf("%d", item.PID),
				fmt.Sprintf("%d", item.UptimeSeconds),
				joinExtensionHealth(item.Health, item.HealthMessage),
				item.LastError,
				strings.Join(item.Capabilities, "|"),
				strings.Join(item.Permissions, "|"),
				strings.Join(item.RequiresEnv, "|"),
				strings.Join(item.MissingEnv, "|"),
				fmt.Sprintf("%d", item.ConsecutiveFailures),
				fmt.Sprintf("%d", item.RestartBackoffMS),
				extensionRuntimeSummary(item, OutputToon),
				string(diagnosticsJSON),
				extensionUnmetDependenciesLabel(item.UnmetDependencies, OutputToon),
			}), nil
		},
	}
}

func extensionHumanDetail(item *ExtensionRecord, includeFormat bool) string {
	rows := []keyValue{
		{Label: automationNameValue, Value: stringOrDash(item.Name)},
		{Label: versionValue, Value: stringOrDash(item.Version)},
		{Label: sessionTypeValue, Value: stringOrDash(item.Type)},
	}
	if includeFormat {
		rows = append(rows, keyValue{Label: cliFormatValue, Value: extensionFormatLabel(item.Format)})
	}
	rows = append(
		rows,
		keyValue{Label: authoredContextSourceValue, Value: stringOrDash(item.Source)},
		keyValue{Label: extensionEnabledValue, Value: humanBool(item.Enabled)},
		keyValue{Label: authoredContextStateValue, Value: stringOrDash(humanLabel(item.State))},
		keyValue{Label: "Daemon", Value: humanLabel(boolLabel(item.DaemonRunning, "running", "offline"))},
		keyValue{Label: cliPIDValue, Value: intOrDash(item.PID)},
		keyValue{Label: cliUptimeValue, Value: stringOrDash(formatExtensionUptime(item.UptimeSeconds))},
		keyValue{
			Label: extensionHealthValue,
			Value: stringOrDash(joinExtensionHealth(humanLabel(item.Health), item.HealthMessage)),
		},
		keyValue{Label: extensionCapabilitiesValue, Value: stringOrDash(strings.Join(item.Capabilities, ", "))},
		keyValue{Label: installPermissionsValue, Value: stringOrDash(strings.Join(item.Permissions, ", "))},
		keyValue{Label: "Requires Env", Value: stringOrDash(strings.Join(item.RequiresEnv, ", "))},
		keyValue{Label: "Missing Env", Value: stringOrDash(strings.Join(item.MissingEnv, ", "))},
		keyValue{Label: "Consecutive Failures", Value: humanNumber(int64(item.ConsecutiveFailures))},
		keyValue{Label: "Restart Backoff", Value: OutputHuman.extensionBackoff(item.RestartBackoffMS)},
		keyValue{Label: "Summary", Value: extensionRuntimeSummary(item, OutputHuman)},
		keyValue{Label: cliLastErrorValue, Value: stringOrDash(item.LastError)},
	)
	if len(item.DaemonEnv) > 0 {
		note := extensionDaemonEnvNote(extensionPromptInput{Subprocess: true})
		rows = append(rows, keyValue{Label: "Daemon only", Value: strings.Join(item.DaemonEnv, ", ") + " · " + note})
	}
	if len(item.UnmetDependencies) > 0 {
		rows = append(rows, keyValue{
			Label: extensionUnmetDependenciesValue,
			Value: extensionUnmetDependenciesLabel(item.UnmetDependencies, OutputHuman),
		})
	}
	blocks := []string{renderHumanSection("Extension", rows)}
	if diagnostics := extensionDiagnosticsHuman("Diagnostics", item.Diagnostics); diagnostics != "" {
		blocks = append(blocks, diagnostics)
	}
	return renderHumanBlocks(blocks...)
}

func extensionEnableBundle(result *ExtensionEnableRecord) outputBundle {
	return outputBundle{
		jsonValue: result,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, result)
		},
		human: func() (string, error) {
			detail, err := extensionBundle(&result.Extension).human()
			if err != nil {
				return "", err
			}
			blocks := []string{fmt.Sprintf(humanLabel("✓ Enabled %s"), strings.TrimSpace(result.Extension.Name))}
			if len(result.AutomationStarted) > 0 {
				automation := renderHumanSection("Automation started", []keyValue{
					{Label: "Definitions", Value: strings.Join(result.AutomationStarted, ", ")},
				})
				blocks = append(blocks, automation)
			}
			blocks = append(blocks, extensionEnableNextStep(&result.Extension), detail)
			return renderHumanBlocks(blocks...), nil
		},
		toon: func() (string, error) {
			extensionJSON, err := json.Marshal(result.Extension)
			if err != nil {
				return "", fmt.Errorf("cli: marshal enabled extension output: %w", err)
			}
			return renderToonObject(
				"extension_enable",
				[]string{extensionExtensionKey, "automation_started"},
				[]string{string(extensionJSON), strings.Join(result.AutomationStarted, "|")},
			), nil
		},
	}
}

func extensionEnableNextStep(item *ExtensionRecord) string {
	if names := item.MissingEnv; len(names) > 0 {
		return humanLabel(extensionNextLabel) + "compozy extension secrets set " + strings.TrimSpace(item.Name) +
			" --env " + strings.TrimSpace(names[0])
	}
	return humanLabel(extensionNextLabel) + extensionStatusCommandPrefix + strings.TrimSpace(item.Name)
}

func extensionSuccessBundle(verb string, item *ExtensionRecord) outputBundle {
	bundle := extensionBundle(item)
	baseHuman := bundle.human
	bundle.human = func() (string, error) {
		detail, err := baseHuman()
		if err != nil {
			return "", err
		}
		return renderHumanBlocks(
			fmt.Sprintf("✓ %s %s", humanLabel(strings.TrimSpace(verb)), strings.TrimSpace(item.Name)),
			humanLabel(extensionNextLabel)+extensionSuccessNextCommand(verb, item.Name),
			detail,
		), nil
	}
	return bundle
}

func extensionSuccessNextCommand(verb string, name string) string {
	trimmedName := strings.TrimSpace(name)
	switch strings.TrimSpace(verb) {
	case extensionDevVerb, extensionReloadVerb:
		return "compozy extension logs " + trimmedName + " --follow"
	default:
		return extensionStatusCommandPrefix + trimmedName
	}
}

func extensionUpdateLabel(available bool, remoteVersion string) string {
	if !available {
		return ""
	}
	if version := strings.TrimSpace(remoteVersion); version != "" {
		return "→ " + version
	}
	return extensionUpdateAvailable
}

func (format OutputFormat) extensionBackoff(milliseconds int64) string {
	if milliseconds <= 0 {
		return "0s"
	}
	if milliseconds > math.MaxInt64/int64(time.Millisecond) {
		return format.number(milliseconds) + "ms"
	}
	duration := (time.Duration(milliseconds) * time.Millisecond).String()
	if format == OutputHuman {
		return humanDuration(duration)
	}
	return duration
}

func extensionListState(item *ExtensionRecord) string {
	if !item.Enabled && item.FailureCode == "restart_limit_reached" {
		return extensionRuntimeSummary(item, OutputHuman)
	}
	return stringOrDash(humanLabel(item.State))
}

func extensionRuntimeSummary(item *ExtensionRecord, format OutputFormat) string {
	localized := format == OutputHuman && usePortuguese()
	if !item.Enabled && item.FailureCode == "restart_limit_reached" && format == OutputHuman {
		return fmt.Sprintf(
			humanLabel("Disabled after %s failures. %s. Run compozy extension enable %s."),
			humanNumber(int64(item.ConsecutiveFailures)),
			item.LastError,
			item.Name,
		)
	}
	if item.ConsecutiveFailures > 0 {
		wait := format.extensionBackoff(item.RestartBackoffMS)
		if !localized {
			return fmt.Sprintf("crash-looping (%d failures, backoff %s)", item.ConsecutiveFailures, wait)
		}
		label := "crash-looping (%s failures, backoff %s)"
		if item.ConsecutiveFailures == 1 {
			label = "crash-looping (%s failure, backoff %s)"
		}
		return fmt.Sprintf(humanLabel(label), humanNumber(int64(item.ConsecutiveFailures)), wait)
	}
	state := strings.TrimSpace(item.State)
	switch {
	case !item.Enabled:
		state = daemonDisabledKey
	case item.DaemonRunning && strings.EqualFold(strings.TrimSpace(item.Health), "healthy"):
		if skipped := extensionSkippedComponentCount(item.Diagnostics); skipped > 0 {
			label := "running (%s components skipped)"
			if skipped == 1 {
				label = "running (%s component skipped)"
			}
			if localized {
				return fmt.Sprintf(humanLabel(label), humanNumber(int64(skipped)))
			}
			return fmt.Sprintf(label, fmt.Sprint(skipped))
		}
		state = "running and healthy"
	case state == "":
		state = extensionRuntimeUnknown
	}
	if localized {
		return humanLabel(state)
	}
	return state
}

func formatExtensionUptime(seconds int64) string {
	if seconds <= 0 {
		return ""
	}

	if seconds < int64(time.Minute/time.Second) {
		return fmt.Sprintf("%ds", seconds)
	}
	if seconds < int64(time.Hour/time.Second) {
		return fmt.Sprintf("%dm", seconds/int64(time.Minute/time.Second))
	}

	hours := seconds / int64(time.Hour/time.Second)
	minutes := seconds % int64(time.Hour/time.Second) / int64(time.Minute/time.Second)
	if minutes == 0 {
		return humanNumber(hours) + "h"
	}
	return fmt.Sprintf("%sh %dm", humanNumber(hours), minutes)
}

func joinExtensionHealth(health string, message string) string {
	if strings.TrimSpace(health) == "" {
		return ""
	}
	if strings.TrimSpace(message) == "" {
		return health
	}
	return health + " (" + message + ")"
}

func extensionProvenanceBundle(item ExtensionProvenanceRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, item)
		},
		human: func() (string, error) {
			return renderHumanSection("Extension Provenance", []keyValue{
				{Label: extensionMarketplaceSlugValue, Value: stringOrDash(item.Slug)},
				{Label: "Installed From", Value: stringOrDash(item.InstalledFrom)},
				{Label: "Source URL", Value: stringOrDash(item.SourceURL)},
				{Label: "Checksum", Value: stringOrDash(item.ChecksumSHA256)},
				{Label: "Checksum Verified", Value: humanBool(item.ChecksumVerified)},
				{Label: "Registry Tier", Value: stringOrDash(humanLabel(item.RegistryTier))},
				{Label: "Allow Unverified", Value: humanBool(item.AllowUnverified)},
				{Label: "Installed By", Value: stringOrDash(item.InstalledBy)},
				{Label: "Trust", Value: stringOrDash(humanLabel(extensionTrustDecisionLabel(item.Trust)))},
				{Label: "Permissions", Value: stringOrDash(strings.Join(item.Permissions, ", "))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("extension_provenance", []string{
				extensionMarketplaceSlugKey,
				"installed_from",
				"source_url",
				"checksum_sha256",
				"checksum_verified",
				"registry_tier",
				"allow_unverified",
				"installed_by",
				"trust",
				"permissions",
			}, []string{
				item.Slug,
				item.InstalledFrom,
				item.SourceURL,
				item.ChecksumSHA256,
				fmt.Sprintf("%t", item.ChecksumVerified),
				item.RegistryTier,
				fmt.Sprintf("%t", item.AllowUnverified),
				item.InstalledBy,
				extensionTrustDecisionLabel(item.Trust),
				strings.Join(item.Permissions, "|"),
			}), nil
		},
	}
}

func extensionTrustDecisionLabel(trust *contract.ExtensionTrustReportPayload) string {
	if trust == nil {
		return ""
	}
	return strings.TrimSpace(trust.Decision)
}

func boolLabel(value bool, whenTrue string, whenFalse string) string {
	if value {
		return whenTrue
	}
	return whenFalse
}

const (
	extensionStatusCommandPrefix    = "compozy extension status "
	extensionNextLabel              = "next: "
	extensionUnmetDependenciesValue = "Unmet Dependencies"
	extensionUnmetDependenciesKey   = "unmet_dependencies"
)

// extensionUnmetDependenciesLabel lists the experimental unmet dependencies as "name (state)".
func extensionUnmetDependenciesLabel(items []contract.ExtensionDependencyPayload, format OutputFormat) string {
	separator := "|"
	if format == OutputHuman {
		separator = ", "
	}
	labels := make([]string, 0, len(items))
	for _, item := range items {
		state := item.State
		if format == OutputHuman {
			state = humanLabel(state)
		}
		labels = append(labels, item.Name+" ("+state+")")
	}
	return strings.Join(labels, separator)
}
