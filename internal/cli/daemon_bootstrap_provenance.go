package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/spf13/cobra"
)

const bootstrapBackupPrefix = ".compozy-bootstrap-backup-"

type bootstrapProvisionRequest struct {
	resolution    bootstrapResolution
	homePaths     compozyconfig.HomePaths
	bundlePath    string
	installedPath string
	provenance    compozyupdate.DesktopProvenanceMetadata
	// fromVersion is the installed runtime this run replaces; empty on a first install.
	fromVersion string
	restart     func() error
}

// versions names the transition for the desktop, or nil when the bundle's version is unknown.
func (r *bootstrapProvisionRequest) versions() *bootstrapVersions {
	to := normalizedBootstrapVersion(r.provenance.RuntimeVersion)
	if to == "" {
		return nil
	}
	from := normalizedBootstrapVersion(r.fromVersion)
	if from == to {
		from = ""
	}
	return &bootstrapVersions{From: from, To: to}
}

type bootstrapRuntimeInstall struct {
	installed  bool
	mode       os.FileMode
	backupPath string
}

func provisionBootstrapRuntime(cmd *cobra.Command, request *bootstrapProvisionRequest) error {
	if request.resolution != bootstrapResolutionProvision {
		return nil
	}
	if request.fromVersion == "" {
		// A stopped desktop-owned runtime names the release it held; a first install stays empty.
		request.fromVersion = compozyupdate.DesktopRuntimeVersion(request.homePaths, request.installedPath)
	}
	if err := writeBootstrapEvent(cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseProvision, Status: bootstrapStatusStarted,
		Resolution: request.resolution, Message: "Provisioning the bundled CompozyOS runtime.",
		Versions: request.versions(),
	}); err != nil {
		return err
	}
	retainedBackups := retainedBootstrapBackups(request.installedPath)
	install, err := installBootstrapRuntime(request)
	if err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseProvision, bootstrapProbeUnavailable, err)
	}
	if err = compozyupdate.WriteDesktopProvenance(
		request.homePaths,
		request.installedPath,
		request.provenance,
	); err != nil {
		err = errors.Join(err, rollbackBootstrapRuntime(request, install))
		return writeBootstrapFailure(cmd, bootstrapPhaseProvision, bootstrapProbeUnavailable, err)
	}
	// The running binary may retain its backup on Windows until coordinated restart completes.
	if request.restart != nil {
		if err := runBootstrapProvisionRestart(cmd, request, install.backupPath); err != nil {
			return err
		}
	}
	if err := removeBootstrapBackup(install.backupPath); err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseProvision, bootstrapProbeUnavailable, err)
	}
	// This runtime replaces every copy that an earlier failed update kept for recovery.
	for _, path := range retainedBackups {
		if err := removeBootstrapBackup(path); err != nil {
			slog.WarnContext(cmd.Context(), "cli: remove an older runtime recovery copy", "path", path, "error", err)
		}
	}
	return writeBootstrapEvent(cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseProvision, Status: bootstrapStatusCompleted,
		Resolution: request.resolution, Message: "Provisioned the bundled CompozyOS runtime.",
	})
}

func runBootstrapProvisionRestart(
	cmd *cobra.Command,
	request *bootstrapProvisionRequest,
	backupPath string,
) error {
	if strings.TrimSpace(request.homePaths.DatabaseFile) != "" {
		if pending, _, probeErr := probeBootstrapUpgradePending(
			cmd.Context(),
			request.homePaths.DatabaseFile,
		); probeErr == nil && pending {
			if err := writeBootstrapEvent(cmd, bootstrapEvent{
				Type:       bootstrapEventType,
				Phase:      bootstrapPhaseUpgrade,
				Status:     bootstrapStatusStarted,
				Resolution: request.resolution,
				Message:    bootstrapUpgradeMessage,
			}); err != nil {
				return err
			}
		}
	}
	if err := request.restart(); err != nil {
		wrapped := wrapCLIError(
			"cli: coordinated restart failed; runtime recovery copy retained at %q",
			err, backupPath,
		)
		if upgradeErr := readBootstrapUpgradeFailure(request.homePaths, wrapped); upgradeErr != nil {
			return writeBootstrapFailure(
				cmd,
				bootstrapPhaseStart,
				bootstrapUpgradeProbeClass(upgradeErr.Code),
				upgradeErr,
			)
		}
		return writeBootstrapFailure(cmd, bootstrapPhaseStart, bootstrapProbeListeningUnhealthy, wrapped)
	}
	return nil
}

func installBootstrapRuntime(request *bootstrapProvisionRequest) (bootstrapRuntimeInstall, error) {
	installedInfo, err := os.Stat(request.installedPath)
	if errors.Is(err, os.ErrNotExist) {
		return bootstrapRuntimeInstall{}, provisionBundledRuntime(request.bundlePath, request.installedPath)
	}
	if err != nil {
		return bootstrapRuntimeInstall{}, err
	}
	if !compozyupdate.RuntimeOwnedByDesktopApp(request.homePaths, request.installedPath) {
		return bootstrapRuntimeInstall{}, cliErrorf("cli: refusing to replace a runtime not owned by the desktop app")
	}
	install := bootstrapRuntimeInstall{installed: true, mode: installedInfo.Mode().Perm()}
	install.backupPath, err = bootstrapReplacementBackupPath(request.installedPath)
	if err != nil {
		return bootstrapRuntimeInstall{}, err
	}
	if runtime.GOOS == platformLinux {
		return install, replaceBootstrapRuntimeKeepingPath(request, install)
	}
	if err := compozyupdate.ApplyBinaryReplacement(
		request.bundlePath,
		request.installedPath,
		install.backupPath,
		install.mode,
	); err != nil {
		return bootstrapRuntimeInstall{}, cleanupBootstrapBackupAfterApplyFailure(
			err,
			request.installedPath,
			install.backupPath,
		)
	}
	return install, nil
}

// Keep /proc/self/exe at the installation path for daemons released before executable-path caching.
func replaceBootstrapRuntimeKeepingPath(request *bootstrapProvisionRequest, install bootstrapRuntimeInstall) error {
	payload, err := os.ReadFile(request.bundlePath)
	if err != nil {
		return wrapCLIError("cli: read replacement runtime", err)
	}
	if err := os.Link(request.installedPath, install.backupPath); err != nil {
		return wrapCLIError("cli: preserve runtime recovery copy", err)
	}
	if err := writeBootstrapRuntimeFile(request.installedPath, payload, install.mode); err != nil {
		return errors.Join(err, rollbackBootstrapRuntime(request, install))
	}
	return nil
}

func writeBootstrapRuntimeFile(path string, payload []byte, mode os.FileMode) error {
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return wrapCLIError("cli: resolve runtime directory", err)
	}
	return fileutil.AtomicWriteFile(filepath.Join(parent, filepath.Base(path)), payload, mode)
}

func rollbackBootstrapRuntime(
	request *bootstrapProvisionRequest,
	install bootstrapRuntimeInstall,
) error {
	if !install.installed {
		if err := os.Remove(request.installedPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return wrapCLIError("cli: remove unowned provisioned runtime", err)
		}
		return nil
	}
	var restoreErr error
	if runtime.GOOS == platformLinux {
		var payload []byte
		payload, restoreErr = os.ReadFile(install.backupPath)
		if restoreErr == nil {
			restoreErr = writeBootstrapRuntimeFile(request.installedPath, payload, install.mode)
		}
	} else {
		restoreErr = compozyupdate.RestoreBinaryReplacement(
			install.backupPath,
			request.installedPath,
			install.mode,
		)
	}
	if restoreErr != nil {
		return errors.Join(
			restoreErr,
			cliErrorf("cli: desktop runtime recovery copy retained at %q", install.backupPath),
		)
	}
	return removeBootstrapBackup(install.backupPath)
}

func bootstrapReplacementBackupPath(targetPath string) (string, error) {
	dir := filepath.Dir(targetPath)
	info, err := os.Stat(dir)
	if err != nil {
		return "", wrapCLIError("cli: reserve desktop runtime backup path", err)
	}
	if !info.IsDir() {
		return "", cliErrorf("cli: reserve desktop runtime backup path: %q is not a directory", dir)
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", wrapCLIError("cli: reserve desktop runtime backup path", err)
	}
	return filepath.Join(dir, bootstrapBackupPrefix+hex.EncodeToString(suffix[:])), nil
}

// retainedBootstrapBackups lists the recovery copies that earlier runs left beside the runtime.
func retainedBootstrapBackups(installedPath string) []string {
	dir := filepath.Dir(installedPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("cli: list older runtime recovery copies", "directory", dir, "error", err)
		}
		return nil
	}
	var paths []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), bootstrapBackupPrefix) {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	return paths
}

func cleanupBootstrapBackupAfterApplyFailure(applyErr error, targetPath string, backupPath string) error {
	_, statErr := os.Stat(targetPath)
	switch {
	case statErr == nil:
		return errors.Join(applyErr, removeBootstrapBackup(backupPath))
	case errors.Is(statErr, os.ErrNotExist):
		return errors.Join(
			applyErr,
			cliErrorf("cli: desktop runtime recovery copy retained at %q", backupPath),
		)
	default:
		return errors.Join(applyErr, wrapCLIError("cli: inspect runtime after replacement failure", statErr))
	}
}

func removeBootstrapBackup(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return wrapCLIError("cli: remove desktop runtime bootstrap backup", err)
	}
	return nil
}
