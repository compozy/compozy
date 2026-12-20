package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/diagnosticcontract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/service"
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
		renderSessionGoalExecutionError,
		renderSessionPanelExecutionError,
		renderHeartbeatExecutionError,
		renderAutomationInputError,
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
	if item.ID == "cli.daemon_unavailable" && usePortuguese() {
		item.Title = humanLabel(item.Title)
		socket, hasSocket := item.Evidence["socket_path"].(string)
		method, hasMethod := item.Evidence["method"].(string)
		path, hasPath := item.Evidence[automationPathKey].(string)
		if hasSocket && hasMethod && hasPath {
			item.Message = fmt.Sprintf(humanLabel(daemonUnavailableMessage), socket, method, path)
		}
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

func humanBootstrapErrorText(err error) (string, bool) {
	if errors.Is(err, service.ErrDaemonConflict) && err.Error() == service.ErrDaemonConflict.Error() {
		return humanLabel(err.Error()), true
	}
	if lock, ok := errors.AsType[*bootstrapLockOwnerBusy](err); ok && lock.Error() == err.Error() && lock.cause != nil {
		return fmt.Sprintf(
			humanLabel(
				"cli: CompozyOS daemon pid=%d owns the runtime lock: %v",
			),
			lock.pid,
			humanCLIErrorText(lock.cause),
		), true
	}
	if config, ok := errors.AsType[*bootstrapConfigFailure](err); ok && config.Error() == err.Error() {
		return humanLabel("cli: CompozyOS configuration could not be loaded: ") + humanCLIErrorText(config.cause), true
	}
	if launch, ok := errors.AsType[*bootstrapUnlaunchable](err); ok && launch.Error() == err.Error() {
		return humanLabel("cli: the CompozyOS runtime cannot be launched: ") + humanCLIErrorText(launch.cause), true
	}
	if upgrade, ok := errors.AsType[*bootstrapUpgradeFailure](
		err,
	); ok && upgrade.cause == nil &&
		upgrade.Error() == err.Error() {
		return humanLabel("cli: CompozyOS database upgrade failed: ") + upgrade.Code, true
	}
	return "", false
}
