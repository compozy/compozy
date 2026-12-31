package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/spf13/cobra"
)

const (
	toolBoolTrue     = "true"
	cliOffValue      = "off"
	cliRemoveAction  = "remove"
	cliRefreshAction = "refresh"
	cliRevokedValue  = "revoked"
)

const (
	lifecycleManagedValue = "Managed"
	lifecycleManagerValue = "Manager"
	lifecycleMessageValue = "Message"
	lifecycleStatusValue  = "Status"
	lifecycleCommandKey   = "command"
	lifecycleDismissedKey = "dismissed"
	lifecycleManagedKey   = "managed"
	lifecycleManagerKey   = "manager"
	lifecycleMessageKey   = "message"
	lifecycleRemovedKey   = "removed"
	lifecycleStatusKey    = "status"
	lifecycleUninstallKey = "uninstall"
)

const (
	lifecycleStatusDeferred    = "deferred"
	lifecycleStatusUninstalled = "uninstalled"
)

type managedState struct {
	Managed bool   `json:"managed"`
	Manager string `json:"manager,omitempty"`
}

type lifecycleRecord struct {
	Command        string   `json:"command"`
	Status         string   `json:"status"`
	Managed        bool     `json:"managed"`
	Manager        string   `json:"manager,omitempty"`
	HomeDir        string   `json:"home_dir,omitempty"`
	Message        string   `json:"message"`
	Recommendation string   `json:"recommendation,omitempty"`
	DaemonStopped  bool     `json:"daemon_stopped,omitzero"`
	ServiceRemoved bool     `json:"service_removed,omitzero"`
	Removed        []string `json:"removed,omitempty"`
	Purged         bool     `json:"purged,omitzero"`
}

func detectManagedState(deps commandDeps) managedState {
	manager := ""
	if deps.getenv != nil {
		manager = strings.TrimSpace(deps.getenv(compozyupdate.ManagedEnvName))
	}
	return managedState{
		Managed: manager != "",
		Manager: manager,
	}
}

func requireUnmanagedForMutation(deps commandDeps, action string) error {
	state := detectManagedState(deps)
	if !state.Managed {
		return nil
	}
	return &cliContextError{render: func(format OutputFormat) string {
		const message = "cli: CompozyOS is managed by %s; refusing to %s through this binary. %s"
		return fmt.Sprintf(
			format.label(message),
			state.Manager,
			format.label(strings.TrimSpace(action)),
			format.label(managedRecommendation(state.Manager, action)),
		)
	}}
}

func managedRecommendation(manager string, action string) string {
	normalizedManager := strings.ToLower(strings.TrimSpace(manager))
	normalizedAction := cmp.Or(strings.ToLower(strings.TrimSpace(action)), "change CompozyOS")

	switch {
	case strings.Contains(normalizedManager, "brew") || strings.Contains(normalizedManager, "homebrew"):
		if strings.Contains(normalizedAction, lifecycleUninstallKey) {
			return "Use `brew uninstall compozy/compozy/compozy`."
		}
		return "Use `brew upgrade compozy/compozy/compozy`."
	case strings.Contains(normalizedManager, "npm") ||
		strings.Contains(normalizedManager, "node") ||
		strings.Contains(normalizedManager, "nodejs"):
		if strings.Contains(normalizedAction, lifecycleUninstallKey) {
			return "Use `npm uninstall -g @compozy/cli`."
		}
		return "Use `npm install -g @compozy/cli`."
	case strings.Contains(normalizedManager, "scoop"):
		if strings.Contains(normalizedAction, lifecycleUninstallKey) {
			return "Use `scoop uninstall compozy`."
		}
		return "Use `scoop update compozy`."
	case strings.Contains(normalizedManager, "nix"):
		return "Update or remove CompozyOS through your Nix configuration and run `nixos-rebuild switch`."
	case strings.Contains(normalizedManager, "apt"), strings.Contains(normalizedManager, "deb"):
		if strings.Contains(normalizedAction, lifecycleUninstallKey) {
			return "Use `sudo apt remove compozy` or the package name used to install CompozyOS."
		}
		return "Use `sudo apt update && sudo apt upgrade compozy` or the package name used to install CompozyOS."
	case strings.Contains(normalizedManager, "dnf"), strings.Contains(normalizedManager, "rpm"):
		if strings.Contains(normalizedAction, lifecycleUninstallKey) {
			return "Use `sudo dnf remove compozy` or the package name used to install CompozyOS."
		}
		return "Use `sudo dnf upgrade compozy` or the package name used to install CompozyOS."
	case strings.Contains(normalizedManager, "pacman"), strings.Contains(normalizedManager, "arch"):
		if strings.Contains(normalizedAction, lifecycleUninstallKey) {
			return "Use `sudo pacman -R compozy` or the package name used to install CompozyOS."
		}
		return "Download the latest CompozyOS package from https://github.com/compozy/compozy/releases/latest " +
			"and install it with `sudo pacman -U`."
	default:
		return "Use the package manager that set COMPOZY_MANAGED instead of mutating this install directly."
	}
}

func newUninstallCommand(deps commandDeps) *cobra.Command {
	var (
		purge, force, discardWorktrees bool
	)

	cmd := &cobra.Command{
		Use:   lifecycleUninstallKey,
		Short: "Stop CompozyOS and remove runtime launch artifacts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			state := detectManagedState(deps)
			if state.Managed {
				record := lifecycleRecord{
					Command:        lifecycleUninstallKey,
					Managed:        state.Managed,
					Manager:        state.Manager,
					Status:         lifecycleStatusDeferred,
					Message:        "CompozyOS is managed by an external package manager; no local uninstall changes were made.",
					Recommendation: managedRecommendation(state.Manager, "uninstall CompozyOS"),
				}
				return writeCommandOutput(cmd, lifecycleBundle("Uninstall", record))
			}

			if discardWorktrees && !purge {
				return cliErrorf("cli: --discard-worktrees requires --purge and --force")
			}
			if purge && !force {
				return cliErrorf("cli: --purge requires --force to remove CompozyOS home data")
			}

			return uninstallLocal(cmd, deps, state, purge, discardWorktrees)
		},
	}
	cmd.Flags().
		BoolVar(&purge, "purge", false,
			"Remove the home, sessions and backups. Protect changed, untracked and ignored files in worktrees")
	cmd.Flags().
		BoolVar(&discardWorktrees, "discard-worktrees", false,
			"Allow --purge --force to delete worktrees with changed, untracked, ignored or unreadable files")
	cmd.Flags().BoolVar(&force, "force", false, "Confirm permanent removal of CompozyOS home data")
	return cmd
}

func uninstallLocal(cmd *cobra.Command, deps commandDeps, state managedState, purge, discardWorktrees bool) error {
	runtime, err := loadRepairRuntimeContext(deps)
	if err != nil {
		return err
	}

	record := lifecycleRecord{
		Command: lifecycleUninstallKey,
		HomeDir: runtime.HomePaths.HomeDir,
		Managed: state.Managed,
		Manager: state.Manager,
	}

	if purge && !discardWorktrees {
		if err := checkPurgeWorktrees(cmd.Context(), runtime); err != nil {
			return err
		}
	}
	record.Recommendation = uninstallRecommendation(cmd.Context(), deps, runtime.HomePaths)
	stopped, err := stopDaemonForUninstall(cmd.Context(), deps, runtime)
	if err != nil {
		return err
	}
	record.DaemonStopped = stopped

	// Refuse before unregistering the service if an agent saved a file during shutdown.
	if stopped && purge && !discardWorktrees {
		if err := checkPurgeWorktrees(cmd.Context(), runtime); err != nil {
			return err
		}
	}

	record.ServiceRemoved, err = removeHomeUserService(cmd.Context(), deps, runtime.HomePaths)
	if err != nil {
		return err
	}
	if err := waitForDaemonRelease(cmd.Context(), deps, runtime); err != nil {
		return err
	}

	removed, err := removeRuntimeArtifacts(runtime.HomePaths)
	if err != nil {
		return err
	}
	record.Removed = removed

	if purge {
		// Check again immediately before deletion. Service removal can take time.
		if !discardWorktrees {
			if err := checkPurgeWorktrees(cmd.Context(), runtime); err != nil {
				return err
			}
		}
		if err := os.RemoveAll(runtime.HomePaths.HomeDir); err != nil {
			return wrapCLIError("cli: purge CompozyOS home %q", err, runtime.HomePaths.HomeDir)
		}
		record.Purged = true
	}

	record.Status = lifecycleStatusUninstalled
	record.Message = "CompozyOS removed the launch files. Your data and the program remain installed."
	if record.Purged {
		record.Message = "CompozyOS removed the launch files and home data. Programs outside the home remain installed."
	}
	return writeCommandOutput(cmd, lifecycleBundle("Uninstall", record))
}

func uninstallRecommendation(ctx context.Context, deps commandDeps, paths compozyconfig.HomePaths) string {
	manager, err := deps.newUpdateManager(paths)
	if err == nil {
		method, managed, detectErr := manager.InstallMethod(ctx)
		if detectErr == nil && managed && method != string(compozyupdate.InstallMethodGoInstall) {
			return managedRecommendation(method, "uninstall CompozyOS")
		}
		if detectErr == nil && method == string(compozyupdate.InstallMethodDesktopApp) {
			return "Remove the desktop app if you no longer need it."
		}
	}
	return "Locate the compozy executable in PATH before you remove it."
}

func stopDaemonForUninstall(ctx context.Context, deps commandDeps, runtime *runtimeContext) (bool, error) {
	info, running, err := daemonInfo(runtime.HomePaths, deps)
	if err != nil {
		return false, err
	}
	if !running {
		return false, nil
	}
	if _, err := requestDaemonStop(ctx, deps, runtime.HomePaths, info.PID); err != nil {
		if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
			return true, nil
		}
		return false, wrapCLIError("cli: stop daemon for uninstall", err)
	}
	if _, err := waitForDaemonStop(ctx, deps, runtime, info); err != nil {
		return false, err
	}
	return true, nil
}

func removeRuntimeArtifacts(homePaths compozyconfig.HomePaths) ([]string, error) {
	candidates := []string{
		homePaths.DaemonSocket,
		homePaths.DaemonLock,
		homePaths.DaemonInfo,
	}
	removed := make([]string, 0, len(candidates))
	for _, path := range candidates {
		deleted, err := removeFileIfExists(path)
		if err != nil {
			return nil, err
		}
		if deleted {
			removed = append(removed, path)
		}
	}
	return removed, nil
}

func removeFileIfExists(path string) (bool, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return false, nil
	}
	err := os.Remove(trimmed)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, os.ErrNotExist):
		return false, nil
	default:
		return false, wrapCLIError("cli: remove runtime artifact %q", err, trimmed)
	}
}

func lifecycleBundle(title string, record lifecycleRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			rows := []keyValue{
				{Label: lifecycleStatusValue, Value: stringOrDash(humanLabel(record.Status))},
				{Label: lifecycleManagedValue, Value: humanBool(record.Managed)},
				{Label: lifecycleManagerValue, Value: stringOrDash(record.Manager)},
				{Label: "Home", Value: stringOrDash(record.HomeDir)},
				{Label: lifecycleMessageValue, Value: stringOrDash(humanLabel(record.Message))},
			}
			if record.Recommendation != "" {
				rows = append(rows, keyValue{Label: "Recommendation", Value: humanLabel(record.Recommendation)})
			}
			if record.DaemonStopped {
				rows = append(rows, keyValue{Label: "Daemon Stopped", Value: humanBool(true)})
			}
			if record.ServiceRemoved {
				rows = append(rows, keyValue{Label: "Service Removed", Value: humanBool(true)})
			}
			if len(record.Removed) > 0 {
				rows = append(rows, keyValue{Label: "Removed", Value: strings.Join(record.Removed, ", ")})
			}
			rows = append(rows, keyValue{Label: "Purged", Value: humanBool(record.Purged)})

			return renderHumanSection(title, rows), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				strings.ToLower(title),
				[]string{
					lifecycleCommandKey,
					lifecycleStatusKey,
					lifecycleManagedKey,
					lifecycleManagerKey,
					"home_dir",
					lifecycleMessageKey,
					"recommendation",
					"daemon_stopped",
					lifecycleRemovedKey,
					"purged",
					"service_removed",
				},
				[]string{
					record.Command,
					record.Status,
					fmt.Sprintf("%t", record.Managed),
					record.Manager,
					record.HomeDir,
					record.Message,
					record.Recommendation,
					fmt.Sprintf("%t", record.DaemonStopped),
					strings.Join(record.Removed, ", "),
					fmt.Sprintf("%t", record.Purged),
					fmt.Sprintf("%t", record.ServiceRemoved),
				},
			), nil
		},
	}
}

func ensureWriteTargetParent(target compozyconfig.WriteTarget) error {
	path := strings.TrimSpace(target.Path())
	if path == "" {
		return cliErrorf("cli: config write target path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return wrapCLIError("cli: create config write target directory %q", err, filepath.Dir(path))
	}
	return nil
}
