package cli

import (
	"context"
	"errors"
	"strings"

	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/spf13/cobra"
)

func reportRecoveredUpdate(
	cmd *cobra.Command,
	deps commandDeps,
	manager updateManager,
	operation *compozyupdate.Operation,
	record updateRecord,
) error {
	store := manager.OperationStore()
	archived, readErr := store.ReadArchived(cmd.Context(), operation.ID)
	if readErr != nil {
		return writeUpdateFailure(cmd, failedUpdateRecord(record, readErr, operation.Targets...), readErr)
	}
	if archived != nil {
		return writeRecoveredUpdate(cmd, record, archived)
	}
	timeout := operation.Deadline.Sub(deps.now())
	if timeout <= 0 {
		err := cliErrorf(
			"cli: update recovery is still unresolved; inspect `compozy update --check` before restarting the daemon",
		)
		return writeUpdateFailure(cmd, failedUpdateRecord(record, err, operation.Targets...), err)
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
	defer cancel()
	recovered, err := pollUntil(
		ctx, timeout, deps.pollInterval, nil,
		"cli: update recovery has not completed; inspect `compozy update --check` before restarting the daemon",
		func(ctx context.Context, _ pollEvent) (*compozyupdate.Operation, bool, error) {
			archived, readErr := store.ReadArchived(ctx, operation.ID)
			if readErr != nil || archived != nil {
				return archived, true, readErr
			}
			live, readErr := store.Read(ctx)
			if readErr != nil {
				return nil, true, readErr
			}
			if live != nil && live.ID == operation.ID && live.Waiting == compozyupdate.WaitingForApp {
				running, err := manager.AppRunning()
				if err != nil {
					return nil, true, err
				}
				if record.App != nil {
					record.App.Running = running
				}
				return live, !running, nil
			}
			return nil, false, nil
		},
	)
	if err != nil {
		return writeUpdateFailure(cmd, failedUpdateRecord(record, err, operation.Targets...), err)
	}
	return writeRecoveredUpdate(cmd, record, recovered)
}

func writeRecoveredUpdate(cmd *cobra.Command, record updateRecord, recovered *compozyupdate.Operation) error {
	record, err := recoveredUpdateRecord(record, recovered)
	if err != nil {
		return writeUpdateFailure(cmd, record, err)
	}
	return writeCommandOutput(cmd, updateBundle(record, nil))
}

func recoveredUpdateRecord(record updateRecord, operation *compozyupdate.Operation) (updateRecord, error) {
	if operation.Outcome == updateOutcomeCanceled {
		return canceledRecoveredUpdateRecord(record, operation), nil
	}
	var outcomeErr error
	if runtime := operation.Runtime; runtime != nil {
		record.Runtime.LatestVersion = runtime.ToVersion
		record.Runtime.DaemonRestarted = runtime.DaemonRestarted
		switch runtime.Phase {
		case compozyupdate.PhaseFinalized:
			record.Runtime.Status = compozyupdate.StatusUpdated
			record.Runtime.CurrentVersion = runtime.ToVersion
			record.Runtime.LastError = ""
			record.Runtime.Message = "Update recovery completed; no manual daemon restart is needed."
		default:
			if runtime.Phase == compozyupdate.PhaseRolledBack {
				record.Runtime.RestoredVersion = runtime.FromVersion
				record.Runtime.CurrentVersion = runtime.FromVersion
			}
			outcomeErr = updateRecoveryError(
				strings.TrimSpace(operation.LastError),
				"Runtime update recovery failed.",
				!runtime.DaemonRestarted,
			)
			record = failedUpdateRecord(record, outcomeErr, compozyupdate.TargetRuntime)
		}
	}
	record = applyArchivedAppOutcome(record, operation)
	if operation.App != nil && operation.App.Phase == compozyupdate.PhaseStaged && record.App != nil {
		record = completedUpdateRecord(record, compozyupdate.OperationRequest{App: operation.App}, nil)
	}
	if operation.App != nil && operation.App.Phase == compozyupdate.PhaseFailed {
		outcomeErr = errors.Join(
			outcomeErr,
			updateRecoveryError(operation.LastError, "App update recovery failed.", false),
		)
	}
	record.Operation = nil
	record.Status = compozyupdate.AggregateTerminalStatus(record.Runtime.Status, appUpdateStatus(record.App))
	return record, outcomeErr
}

func canceledRecoveredUpdateRecord(record updateRecord, operation *compozyupdate.Operation) updateRecord {
	const message = "The update operation was canceled; no manual daemon restart is needed."
	if operation.Runtime != nil {
		if operation.Runtime.Phase == compozyupdate.PhaseFinalized {
			record = completedUpdateRecord(record, compozyupdate.OperationRequest{Runtime: operation.Runtime}, nil)
		} else {
			record.Runtime.Status = compozyupdate.StatusCanceled
			record.Runtime.Message = message
			record.Runtime.LastError = ""
		}
	}
	if operation.App != nil && record.App != nil {
		record.App.Status = compozyupdate.StatusCanceled
		record.App.Message = message
		record.App.LastError = ""
	}
	record.Operation = nil
	record.Status = compozyupdate.StatusCanceled
	return record
}

// updateRecoveryConfirmed recognizes ownership loss and settled handoffs, not active same-executor conflicts.
func updateRecoveryConfirmed(
	ctx context.Context,
	store *compozyupdate.OperationStore,
	acquired *compozyupdate.Operation,
) (bool, error) {
	current, err := store.Read(ctx)
	if err != nil {
		return false, err
	}
	archived := current == nil || current.ID != acquired.ID
	if archived {
		current, err = store.ReadArchived(ctx, acquired.ID)
		if err != nil {
			return false, err
		}
	}
	if current == nil {
		return false, nil
	}
	if current.Holder == nil {
		return archived || current.Waiting == compozyupdate.WaitingForApp, nil
	}
	return acquired.Holder != nil && current.Holder.ExecutorGeneration != acquired.Holder.ExecutorGeneration, nil
}

func updateRecoveryError(message, fallback string, restart bool) error {
	return &cliContextError{render: func(format OutputFormat) string {
		text := message
		if text == "" {
			text = format.label(fallback)
		}
		if restart {
			text += format.label(updateRestartHint)
		}
		return text
	}}
}
