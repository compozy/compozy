package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/diagnosticcontract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/service"
)

// executionErrorText renders an error that has no envelope. TOON keeps the original message.
func executionErrorText(args []string, err error) string {
	requested := requestedOutputFormat(args)
	machine := requested == OutputJSON || requested == OutputJSONL || requested == OutputToon
	format := OutputHuman
	if machine && usePortuguese() {
		format = requested
	}
	text, ok := format.renderExecutionError(err)
	if !ok {
		text = format.label(humanErrorPrefix) + err.Error()
	}
	if machine {
		return text
	}
	// The package prefix helps in a log. It means nothing to the person who typed the command.
	return strings.NewReplacer(": cli: ", ": ", "\ncli: ", "\n", "\n  cli: ", "\n  ").Replace(text)
}

func (format OutputFormat) renderExecutionError(err error) (string, bool) {
	if removed, ok := errors.AsType[removedGatewayError](err); ok {
		return removed.message(format), true
	}

	// Keep the original renderer order for English diagnostics and recovery commands.
	localize := format == OutputHuman && usePortuguese()
	var renderers []func(error) (string, bool)
	if localize {
		renderers = append(renderers,
			renderProjectApprovalError,
			renderUsageAndPromptError,
			renderRetiredTaskExecutionError,
			renderComputerExecutionError,
			renderBrowserSetupExecutionError,
		)
	}
	renderers = append(renderers,
		format.renderAccountExecutionError,
		format.renderAppTokenExecutionError,
		format.renderSkillExposureExecutionError,
		format.renderSkillSourceExecutionError,
	)
	if localize {
		renderers = append(renderers, renderProviderModelRefreshError, renderProviderUsageExecutionError)
	}
	renderers = append(renderers, format.renderProfileExecutionError, format.renderTerminalExecutionError)
	if localize {
		renderers = append(renderers,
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
		)
	}
	for _, render := range renderers {
		if rendered, ok := render(err); ok {
			return rendered, true
		}
	}
	return format.renderDiagnosticError(err)
}

func renderUsageAndPromptError(err error) (string, bool) {
	if usage, ok := errors.AsType[*cliUsageError](err); ok && usage.Error() == err.Error() {
		if message, found := portugueseOutput()[usage.message]; found {
			return humanLabel(humanErrorPrefix) + message, true
		}
	}
	for _, promptErr := range []error{errExtensionInputPromptAborted, errExtensionDependenciesDeclined} {
		if errors.Is(err, promptErr) && err.Error() == promptErr.Error() {
			return humanLabel(humanErrorPrefix) + humanLabel(promptErr.Error()), true
		}
	}
	return "", false
}

func (format OutputFormat) renderDiagnosticError(err error) (string, bool) {
	item, ok := diagnosticspkg.ItemFromError(err)
	if !ok {
		return "", false
	}
	if item.ID == "cli.daemon_unavailable" && format == OutputHuman && usePortuguese() {
		item.Title = format.label(item.Title)
		socket, hasSocket := item.Evidence["socket_path"].(string)
		method, hasMethod := item.Evidence[clientMethodKey].(string)
		path, hasPath := item.Evidence[automationPathKey].(string)
		if hasSocket && hasMethod && hasPath {
			item.Message = fmt.Sprintf(format.label(daemonUnavailableMessage), socket, method, path)
		}
	}
	if item.ID == clientTimeoutDiagnosticID {
		item.Title, item.Message = format.label(item.Title), format.clientTimeoutMessage(item.Evidence)
	}
	if item.ID == "agentidentity."+item.Code {
		item.Title = format.label(item.Title)
		item.Message = format.label(item.Message)
		item.SuggestedCommand = format.label(item.SuggestedCommand)
	}

	if item.Category == diagnosticcontract.CategoryExtension {
		item.Title = format.extensionErrorText(item.Title)
		item.Message = format.extensionErrorText(item.Message)
	}

	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = diagnosticspkg.Redact(err.Error())
	}
	lines := []string{format.label(humanErrorPrefix) + title}
	if detail := strings.TrimSpace(item.Message); detail != "" && detail != title {
		lines = append(lines, "  "+detail)
	}
	if command := strings.TrimSpace(item.SuggestedCommand); command != "" {
		lines = append(lines, format.label("try: ")+command)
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
