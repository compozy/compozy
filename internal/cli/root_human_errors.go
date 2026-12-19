package cli

import (
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/diagnosticcontract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
)

func renderHumanExecutionError(err error) (string, bool) {
	if removed, ok := errors.AsType[removedGatewayError](err); ok {
		return removed.message(OutputHuman), true
	}
	if usage, ok := errors.AsType[*cliUsageError](err); ok && usePortuguese() && usage.Error() == err.Error() {
		if message, found := portugueseOutput()[usage.message]; found {
			return humanLabel(humanErrorPrefix) + message, true
		}
	}
	if usePortuguese() {
		for _, promptErr := range []error{errExtensionInputPromptAborted, errExtensionDependenciesDeclined} {
			if errors.Is(err, promptErr) && err.Error() == promptErr.Error() {
				return humanLabel(humanErrorPrefix) + humanLabel(promptErr.Error()), true
			}
		}
	}
	renderers := []func(error) (string, bool){
		renderRetiredTaskExecutionError,
		renderComputerExecutionError,
		renderBrowserSetupExecutionError,
		renderAccountExecutionError,
		renderAppTokenExecutionError,
		renderSkillExposureExecutionError,
		renderSkillSourceExecutionError,
		renderProviderUsageExecutionError,
		renderProfileExecutionError,
		renderTerminalExecutionError,
		renderSessionExecutionError,
		renderSessionPanelExecutionError,
		renderHeartbeatExecutionError,
		renderToolApprovalExecutionError,
		renderToolCommandExecutionError,
		renderCmdPaletteExecutionError,
		renderUpdateExecutionError,
		renderLocalDatabaseExecutionError,
		renderWorktreeRemovalExecutionError,
		renderExtensionInputExecutionError,
		renderExtensionManifestExecutionError,
		renderExtensionComponentExecutionError,
		renderExtensionAPIExecutionError,
		renderCLIContextError,
	}
	for _, render := range renderers {
		if rendered, ok := render(err); ok {
			return rendered, true
		}
	}
	return renderHumanDiagnosticError(err)
}

func renderHumanDiagnosticError(err error) (string, bool) {
	item, ok := diagnosticspkg.ItemFromError(err)
	if !ok {
		return "", false
	}
	if item.ID == "agentidentity."+item.Code {
		item.Title = humanLabel(item.Title)
		item.Message = humanLabel(item.Message)
		item.SuggestedCommand = humanLabel(item.SuggestedCommand)
	}

	if item.Category == diagnosticcontract.CategoryExtension {
		item.Title = OutputHuman.extensionErrorText(item.Title)
		item.Message = OutputHuman.extensionErrorText(item.Message)
	}

	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = diagnosticspkg.Redact(err.Error())
	}
	lines := []string{humanLabel(humanErrorPrefix) + title}
	if detail := strings.TrimSpace(item.Message); detail != "" && detail != title {
		lines = append(lines, "  "+detail)
	}
	if command := strings.TrimSpace(item.SuggestedCommand); command != "" {
		lines = append(lines, humanLabel("try: ")+command)
	}
	return strings.Join(lines, "\n"), true
}
