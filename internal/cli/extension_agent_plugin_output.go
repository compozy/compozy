package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/spf13/cobra"
)

const extensionAgentPluginDiagnosticPrefix = "extension_agent_plugin_"

func extensionFormatLabel(format string) string {
	if strings.TrimSpace(format) == string(extensionpkg.FormatAgentPlugin) {
		return humanLabel(extensionAgentPluginValue)
	}
	return string(extensionpkg.FormatCompozy)
}

func extensionSkippedComponentCount(items []contract.DiagnosticItem) int {
	count := 0
	for _, item := range items {
		if isExtensionSkippedDiagnostic(item) {
			count++
		}
	}
	return count
}

func extensionDiagnosticsHuman(title string, items []contract.DiagnosticItem) string {
	rows := make([]keyValue, 0, len(items))
	for _, item := range items {
		scope := extensionDiagnosticScope(item)
		rows = append(rows, keyValue{
			Label: humanLabel(strings.ToUpper(strings.TrimSpace(item.Severity))) + " " + scope,
			Value: extensionDiagnosticReason(item, scope),
		})
	}
	if len(rows) == 0 {
		return ""
	}
	return renderHumanSection(title, rows)
}

func extensionSkippedDiagnosticsHuman(items []contract.DiagnosticItem) string {
	rows := make([][]string, 0, len(items))
	for _, item := range items {
		if !isExtensionSkippedDiagnostic(item) {
			continue
		}
		scope := extensionDiagnosticScope(item)
		component := extensionDiagnosticComponentFromScope(scope)
		if value, ok := item.Evidence[cliComponentKey].(string); ok && strings.TrimSpace(value) != "" {
			component = strings.TrimSpace(value)
		}
		rows = append(rows, []string{
			humanExtensionComponentKind(component),
			extensionDiagnosticNameFromScope(scope),
			extensionDiagnosticReason(item, scope),
		})
	}
	if len(rows) == 0 {
		return ""
	}
	return renderHumanTable("Skipped", []string{cliKindValue, cliNameValue, cliReasonValue}, rows)
}

func extensionLiveDiagnosticsHuman(items []contract.DiagnosticItem) string {
	live := make([]contract.DiagnosticItem, 0, len(items))
	for _, item := range items {
		if !isExtensionSkippedDiagnostic(item) {
			live = append(live, item)
		}
	}
	return extensionDiagnosticsHuman("Diagnostics", live)
}

func isExtensionSkippedDiagnostic(item contract.DiagnosticItem) bool {
	return item.Code == diagnosticcontract.CodeExtensionAgentPluginComponentSkipped
}

func extensionDiagnosticScope(item contract.DiagnosticItem) string {
	if value, ok := item.Evidence["scope"].(string); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(item.Code)
}

func extensionDiagnosticReason(item contract.DiagnosticItem, scope string) string {
	message := strings.TrimSpace(item.Message)
	if name, ok := strings.CutPrefix(scope, extensionMCPKind+":"); ok {
		prefix := fmt.Sprintf("mcp server %q: ", name)
		message = strings.TrimPrefix(message, prefix)
	}
	if name, ok := strings.CutPrefix(scope, extensionSkillKind+":"); ok {
		prefix := fmt.Sprintf("skill %q: ", name)
		message = strings.TrimPrefix(message, prefix)
	}
	return OutputHuman.extensionErrorText(message)
}

func extensionInstallSuccessBundle(item *ExtensionRecord, report *extensionpkg.ValidationReport) outputBundle {
	bundle := extensionBundle(item)
	if item.InstallEnableError != nil {
		response := contract.InstallExtensionResponse{Extension: *item, EnableError: item.InstallEnableError}
		bundle.jsonValue = response
		bundle.jsonl = func(cmd *cobra.Command) error { return writeJSONLine(cmd, response) }
	}
	bundle.human = func() (string, error) {
		portable := strings.TrimSpace(item.Format) == string(extensionpkg.FormatAgentPlugin)
		blocks := []string{fmt.Sprintf(humanLabel("✓ install %s"), strings.TrimSpace(item.Name))}
		if item.InstallEnableError != nil {
			blocks = append(
				blocks,
				humanLabel("Couldn't turn on: ")+item.InstallEnableError.Code+": "+item.InstallEnableError.Error,
				humanLabel("Retry: compozy extension enable ")+item.Name,
			)
		}
		if portable {
			if report == nil {
				blocks = append(blocks, humanLabel("warning: validation report is unavailable for ")+item.Name)
			} else {
				blocks = append(blocks, extensionPortableInstallReportHuman(report))
			}
		} else if report != nil && report.DualManifest {
			blocks = append(
				blocks,
				humanLabel(
					"note: directory carries both extension.toml and plugin.json; installed as a CompozyOS extension "+
						"(native manifest wins)",
				),
			)
		}
		next := humanLabel(extensionNextLabel) + extensionStatusCommandPrefix + strings.TrimSpace(item.Name)
		if portable && !item.Enabled {
			next = humanLabel(extensionNextLabel) + "compozy extension enable " + strings.TrimSpace(item.Name)
		}
		blocks = append(blocks, next, extensionHumanDetail(item, portable))
		return renderHumanBlocks(blocks...), nil
	}
	return bundle
}

func extensionUpdatesSuccessBundle(
	items []extensionUpdateItem,
	portable []extensionPortableUpdateOutput,
) outputBundle {
	bundle := extensionUpdateBundle(items)
	baseHuman := bundle.human
	bundle.human = func() (string, error) {
		table, err := baseHuman()
		if err != nil {
			return "", err
		}
		blocks := []string{table}
		for _, output := range portable {
			if output.Report == nil {
				return "", fmt.Errorf(
					humanLabel("cli: portable update report is unavailable for %q"),
					output.Update.Name,
				)
			}
			blocks = append(blocks,
				fmt.Sprintf(humanLabel("✓ update %s"), strings.TrimSpace(output.Update.Name)),
				extensionPortableInstallReportHuman(output.Report),
				humanLabel("note: data directory preserved (")+strings.TrimSpace(output.DataPath)+")",
				humanLabel(extensionNextLabel)+extensionStatusCommandPrefix+strings.TrimSpace(output.Update.Name),
			)
		}
		return renderHumanBlocks(blocks...), nil
	}
	return bundle
}

func extensionPortableInstallReportHuman(report *extensionpkg.ValidationReport) string {
	ingested := make([][]string, 0, len(report.WouldIngest))
	for _, item := range report.WouldIngest {
		ingested = append(ingested, []string{humanExtensionComponentKind(item.Kind), item.Name, item.Detail})
	}
	skipped := make([][]string, 0, len(report.Issues))
	for _, issue := range report.Issues {
		if issue.Severity == extensionpkg.IssueSeverityError {
			continue
		}
		skipped = append(skipped, []string{
			humanExtensionComponentKind(extensionDiagnosticComponentFromScope(issue.Scope)),
			extensionDiagnosticNameFromScope(issue.Scope),
			humanExtensionIssue(issue.Field, issue.Message),
		})
	}
	blocks := []string{
		humanLabel(cliFormatValue) + ": " + humanLabel(extensionAgentPluginValue),
		renderHumanTable("Ingested", []string{cliKindValue, cliNameValue, cliDetailValue}, ingested),
	}
	if len(skipped) > 0 {
		blocks = append(
			blocks,
			renderHumanTable("Skipped", []string{cliKindValue, cliNameValue, cliReasonValue}, skipped),
		)
	}
	return renderHumanBlocks(blocks...)
}

func humanExtensionComponentKind(kind string) string {
	switch kind {
	case extensionMCPServerKind, extensionSkillKind, "manifest":
		return humanState("extension_component.", kind)
	default:
		return kind
	}
}

func extensionDiagnosticComponentFromScope(scope string) string {
	switch {
	case strings.HasPrefix(scope, extensionMCPKind+":") || scope == extensionMCPKind:
		return extensionMCPServerKind
	case strings.HasPrefix(scope, extensionSkillKind+":") || scope == configSkillsKey:
		return extensionSkillKind
	default:
		return "manifest"
	}
}

func extensionDiagnosticNameFromScope(scope string) string {
	if _, name, ok := strings.Cut(scope, ":"); ok {
		return name
	}
	return scope
}

func extensionPortableValidationToon(report *extensionpkg.ValidationReport) (string, error) {
	wouldIngest, err := json.Marshal(report.WouldIngest)
	if err != nil {
		return "", fmt.Errorf("cli: marshal portable validation resources: %w", err)
	}
	issues, err := json.Marshal(report.Issues)
	if err != nil {
		return "", fmt.Errorf("cli: marshal portable validation issues: %w", err)
	}
	return renderToonObject("extension_validate", []string{
		automationStatusKey, cliFormatKey, automationNameKey, versionKey, "would_ingest", cliIssuesKey,
	}, []string{
		report.Status, report.Format, report.Name, report.Version, string(wouldIngest), string(issues),
	}), nil
}

func extensionInstallResultBundle(
	item *ExtensionRecord, report *extensionpkg.ValidationReport, enable bool,
) outputBundle {
	bundle := extensionInstallSuccessBundle(item, report)
	installed := item.InstallDependenciesInstalled
	if !enable && len(installed) == 0 {
		return bundle
	}
	// The response envelope carries enable_error and the experimental dependencies_installed.
	response := contract.InstallExtensionResponse{
		Extension: *item, EnableError: item.InstallEnableError, DependenciesInstalled: installed,
	}
	bundle.jsonValue = response
	bundle.jsonl = func(cmd *cobra.Command) error { return writeJSONLine(cmd, response) }
	if enable && item.InstallEnableError == nil {
		baseHuman := bundle.human
		bundle.human = func() (string, error) {
			text, err := baseHuman()
			notice := fmt.Sprintf(humanLabel("Installed %s %s and turned it on.\n"), item.Name, item.Version)
			return notice + text, err
		}
	}
	if len(installed) > 0 {
		baseHuman := bundle.human
		bundle.human = func() (string, error) {
			text, err := baseHuman()
			notice := fmt.Sprintf(humanLabel("Installed dependencies first: %s.\n"), strings.Join(installed, ", "))
			return notice + text, err
		}
	}
	return bundle
}
