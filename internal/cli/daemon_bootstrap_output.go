package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func writeBootstrapEvent(cmd *cobra.Command, event bootstrapEvent) error {
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode == OutputJSON || mode == OutputJSONL {
		return writeJSONLineWithoutWorkspaceResolution(cmd, event)
	}
	phase := mode.domainLabel("bootstrap_phase.", string(event.Phase))
	message := event.Message
	if event.Status != bootstrapStatusFailed {
		message = mode.domainLabel("bootstrap_message.", message)
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", phase, message)
	return err
}

// bootstrapStage refines a phase for the desktop progress label.
type bootstrapStage string

// bootstrapStageMigrate reports that a replacement runtime is upgrading persisted data before readiness.
const bootstrapStageMigrate bootstrapStage = "migrate"

// writeBootstrapMigrationProgress tells the desktop the replacement is upgrading data, not failing to start.
func writeBootstrapMigrationProgress(cmd *cobra.Command, progress contract.RestartProgress) error {
	if progress.Stage == globaldb.MigrationStageDatabaseUpgrade {
		return writeBootstrapEvent(cmd, bootstrapEvent{
			Type:       bootstrapEventType,
			Phase:      bootstrapPhaseUpgrade,
			Status:     bootstrapStatusStarted,
			Resolution: bootstrapResolutionProvision,
			Message:    bootstrapUpgradeMessage,
		})
	}
	percent := restartProgressPercent(progress)
	message := commandLabel(cmd, "Upgrading CompozyOS data (%d%%).")
	if progress.Stage == globaldb.MigrationStageSessionRecovery {
		message = commandLabel(cmd, "Checking CompozyOS sessions (%d%%).")
	}
	completed, total := max(progress.Completed, 0), max(progress.Total, 0)
	return writeBootstrapEvent(cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseProvision, Status: bootstrapStatusStarted,
		Resolution: bootstrapResolutionProvision, Stage: bootstrapStageMigrate, Percent: &percent,
		Completed: &completed, Total: &total, Migration: progress.Stage,
		Message: fmt.Sprintf(message, percent),
	})
}

// writeBootstrapRestartStatus tells the desktop which runtime a replacement waits for: the previous one
// that stops, or the new one that starts.
func writeBootstrapRestartStatus(cmd *cobra.Command, status contract.RestartOperationStatus) error {
	var phase contract.DaemonReadinessPhase
	var message string
	switch status {
	case contract.RestartOperationStopping, contract.RestartOperationWaitingRelease:
		phase, message = contract.DaemonReadinessStopping, "The previous CompozyOS runtime is stopping."
	case contract.RestartOperationStarting:
		phase, message = contract.DaemonReadinessStarting, "The CompozyOS runtime is starting."
	default:
		return nil
	}
	return writeBootstrapEvent(cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseProvision, Status: bootstrapStatusStarted,
		Resolution: bootstrapResolutionProvision, Message: message,
		Readiness: &bootstrapReadiness{Phase: string(phase)},
	})
}

func writeBootstrapFailure(
	cmd *cobra.Command,
	phase bootstrapPhase,
	classification bootstrapProbeClass,
	cause error,
) error {
	event := bootstrapEvent{
		Type: bootstrapEventType, Phase: phase, Status: bootstrapStatusFailed, Classification: classification,
		Message: cause.Error(),
	}
	if localizedCommand(cmd) {
		event.Message = humanCLIErrorText(cause)
	}
	if compatibilityFailure, ok := errors.AsType[*bootstrapCompatibilityFailure](cause); ok {
		event.Compatibility = new(compatibilityFailure.bootstrapCompatibility)
	}
	if configFailure, ok := errors.AsType[*bootstrapConfigFailure](cause); ok {
		event.Classification = bootstrapProbeConfigInvalid
		event.Config = configFailure.detail()
	}
	if upgradeFailure, ok := errors.AsType[*bootstrapUpgradeFailure](cause); ok {
		event.Classification = bootstrapUpgradeProbeClass(upgradeFailure.Code)
		event.Upgrade = new(upgradeFailure.bootstrapUpgradeError)
	}
	if err := writeBootstrapEvent(cmd, event); err != nil {
		return err
	}
	return cause
}
