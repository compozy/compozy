package update

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"

	"strings"
	"time"
)

// Restore rolls back an applied binary swap using the preserved sibling backup.
func (m *Manager) Restore(applied AppliedBinary) error {
	if strings.TrimSpace(applied.BackupPath) == "" || strings.TrimSpace(applied.TargetPath) == "" {
		return errors.New("update: applied binary rollback paths are required")
	}
	backupInfo, err := os.Stat(applied.BackupPath)
	if err != nil {
		return fmt.Errorf("update: stat backup executable %q: %w", applied.BackupPath, err)
	}
	var metadata DesktopProvenanceMetadata
	var metadataErr error
	if applied.InstallMethod == InstallMethodDesktopApp {
		marker, readErr := readDesktopProvenance(desktopProvenancePath(m.homePaths, applied.TargetPath))
		if readErr != nil {
			metadataErr = readErr
		} else {
			metadata = marker.metadata()
			metadata.RuntimeVersion = strings.TrimSpace(applied.PreviousVersion)
			_, metadataErr = normalizeDesktopProvenanceMetadata(metadata)
		}
	}
	if err := m.binaryApplier.RestoreBinary(
		applied.BackupPath,
		applied.TargetPath,
		executableBinaryMode(backupInfo.Mode().Perm(), 0),
	); err != nil {
		return errors.Join(metadataErr, err)
	}
	if applied.InstallMethod == InstallMethodDesktopApp {
		if metadataErr != nil {
			return metadataErr
		}
		return rewriteDesktopProvenance(m.homePaths, applied.TargetPath, metadata)
	}
	return nil
}

// Finalize removes the preserved sibling backup after the full update flow succeeds.
func (m *Manager) Finalize(applied AppliedBinary) error {
	if strings.TrimSpace(applied.BackupPath) == "" {
		return nil
	}
	if err := os.Remove(applied.BackupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("update: remove backup binary %q: %w", applied.BackupPath, err)
	}
	removeOlderBackups(applied.BackupPath)
	return nil
}

// removeOlderBackups removes the recovery copies that earlier failed updates of this binary kept. The
// update succeeded, so a copy that stays behind is only reported.
func removeOlderBackups(backupPath string) {
	installPath, createdAt, ok := splitBackupPath(backupPath)
	if !ok {
		return
	}
	dir := filepath.Dir(backupPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		slog.Warn("update: list older recovery copies", "directory", dir, "error", err)
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		target, copiedAt, ok := splitBackupPath(path)
		if !ok || target != installPath || copiedAt >= createdAt || !entry.Type().IsRegular() {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("update: remove an older recovery copy", "path", path, "error", err)
		}
	}
}

func (m *Manager) composeState(install installInfo, latest *Release, checkedAt *time.Time) State {
	install.Method = cmp.Or(strings.TrimSpace(install.Method), string(InstallMethodUnknown))
	state := State{
		Managed:        install.Managed,
		InstallMethod:  install.Method,
		CurrentVersion: strings.TrimSpace(m.currentVersion),
		CheckedAt:      checkedAt,
	}
	if latest != nil {
		state.LatestVersion = strings.TrimSpace(latest.Version)
		state.ReleaseURL = strings.TrimSpace(latest.ReleaseURL)
	}

	switch {
	case isDevVersion(state.CurrentVersion):
		state.Status = StatusUnsupported
		state.Message = "CompozyOS self-update is unavailable for dev builds."
		state.Recommendation = "Install a tagged CompozyOS release binary or rebuild from source."
		return state
	case latest == nil || strings.TrimSpace(latest.Version) == "":
		state.Status = StatusFailed
		state.Message = "The latest CompozyOS release metadata for the active channel is unavailable."
		return state
	}

	comparison, err := compareVersions(state.CurrentVersion, latest.Version)
	if err != nil {
		state.Status = StatusUnsupported
		state.Message = "The running CompozyOS version cannot be compared against published releases."
		state.LastError = err.Error()
		return state
	}

	state.Available = comparison < 0
	supportedPlatform := supportsDirectBinarySelfUpdate(m.runtimeOS, m.runtimeArch)
	state.Supported = !state.Managed &&
		(state.InstallMethod == string(InstallMethodDirectBinary) ||
			state.InstallMethod == string(InstallMethodDesktopApp)) &&
		supportedPlatform

	switch {
	case m.blockedDirectUpdate(state):
		state.Supported = false
		state.Status = StatusUnsupported
		state.Message = "The installer cannot write to the program folder."
		state.Recommendation = "Ask the owner of `" + filepath.Dir(m.executablePath) +
			"` to update the program. Then run `compozy daemon restart`."
	case state.Managed && state.Available:
		state.Status = StatusAvailable
		state.Message = "A newer CompozyOS release is available through its managing install surface; " +
			"no local update was performed."
		state.Recommendation = m.updateRecommendation(install, latest)
	case state.Managed:
		state.Status = StatusUpToDate
		state.Message = "CompozyOS is already current on its release channel. " +
			"Managed installs stay on their owning update surface."
		state.Recommendation = m.updateRecommendation(install, latest)
	case !state.Supported && state.Available:
		state.Status = StatusUnsupported
		state.Message = "A newer CompozyOS release is available on the active channel, " +
			"but this install method does not support in-place updates."
		state.Recommendation = m.updateRecommendation(install, latest)
	case !state.Supported:
		state.Status = StatusUnsupported
		state.Message = "This CompozyOS install method does not support in-place self-update."
		state.Recommendation = m.updateRecommendation(install, latest)
	case state.Available:
		state.Status = StatusAvailable
		state.Message = "A newer CompozyOS release is available on the active channel."
		state.Recommendation = "Run `compozy update`."
	default:
		state.Status = StatusUpToDate
		state.Message = "CompozyOS is already current on its release channel."
	}

	if state.InstallMethod == string(InstallMethodDirectBinary) && !supportedPlatform {
		state.Recommendation = ManualDirectBinaryRecommendation(state.ReleaseURL, m.runtimeOS)
	}
	return state
}

func (m *Manager) blockedDirectUpdate(state State) bool {
	return state.Supported && state.Available && state.InstallMethod == string(InstallMethodDirectBinary) &&
		m.canReplaceBinary != nil && !m.canReplaceBinary(m.executablePath)
}

func (m *Manager) archiveBinaryName() string {
	if m.runtimeOS == runtimeOSWindows {
		return compozyWindowsBinaryName
	}
	return compozyBinaryName
}

func supportsDirectBinarySelfUpdate(runtimeOS string, runtimeArch string) bool {
	if runtimeOS != runtimeOSDarwin && runtimeOS != runtimeOSLinux {
		return false
	}
	return runtimeArch == runtimeArchAMD64 || runtimeArch == runtimeArchARM64
}

func (m *Manager) updateRecommendation(install installInfo, release *Release) string {
	releaseURL := ""
	releaseVersion := ""
	var assets []ReleaseAsset
	if release != nil {
		releaseURL = strings.TrimSpace(release.ReleaseURL)
		releaseVersion = strings.TrimSpace(release.Version)
		assets = release.Assets
	}
	installMethod := install.Method
	switch installMethod {
	case string(InstallMethodGoInstall):
		return m.goBinaryRecommendation(releaseURL, releaseVersion)
	case string(InstallMethodAPT), string(InstallMethodDNF), string(InstallMethodRPM), string(InstallMethodPacman):
		if !install.Declared {
			return linuxPackageRecommendation(installMethod, m.runtimeArch, assets, releaseURL)
		}
	}
	if m.releaseTrack == releaseTrackBeta {
		switch installMethod {
		case string(InstallMethodNPM):
			if isPrereleaseVersion(releaseVersion) {
				return "Use `npm install -g @compozy/cli@beta`."
			}
			return "Use `npm install -g @compozy/cli`."
		case string(InstallMethodDirectBinary):
			return ManualDirectBinaryRecommendation(releaseURL, m.runtimeOS)
		default:
			return "Install the latest release with `curl -fsSL https://compozy.com/install.sh | sh`."
		}
	}

	switch installMethod {
	case string(InstallMethodHomebrew):
		return "Use `brew upgrade compozy/compozy/compozy`."
	case string(InstallMethodNPM):
		return "Use `npm update -g @compozy/cli`."
	case string(InstallMethodAPT):
		return "Use `sudo apt update && sudo apt upgrade compozy`."
	case string(InstallMethodDNF):
		return "Use `sudo dnf upgrade compozy`."
	case string(InstallMethodRPM):
		return "Upgrade the installed RPM package through your system package tooling."
	case string(InstallMethodPacman):
		// pacman has no CompozyOS repository. A declared install may not own the running binary,
		// so it links the release page instead of one package file.
		return linuxPackageRecommendation(installMethod, m.runtimeArch, nil, releaseURL)
	case string(InstallMethodScoop):
		return "Use `scoop update compozy`."
	case string(InstallMethodDirectBinary):
		return ManualDirectBinaryRecommendation(releaseURL, m.runtimeOS)
	default:
		if strings.TrimSpace(installMethod) == "" {
			return ""
		}
		return "Use the package manager or installer that manages this CompozyOS binary instead of mutating it in place."
	}
}

// goBinaryRecommendation replaces the binary in its own directory. Go refuses to install a published
// CompozyOS module, and the directory can also be the default target of the hosted installer.
func (m *Manager) goBinaryRecommendation(releaseURL string, releaseVersion string) string {
	if m.runtimeOS == runtimeOSWindows {
		return ManualDirectBinaryRecommendation(releaseURL, m.runtimeOS)
	}
	dir := strings.ReplaceAll(filepath.Dir(m.executablePath), "'", `'\''`)
	return "Use `curl -fsSL https://compozy.com/install.sh | sh -s -- --version " + releaseVersion +
		" --skip-bootstrap --dir '" + dir + "'`."
}

// linuxPackageRecommendation uses the package files of the release. CompozyOS has no package repository.
func linuxPackageRecommendation(
	installMethod string,
	runtimeArch string,
	assets []ReleaseAsset,
	releaseURL string,
) string {
	asset, ok := linuxPackageAsset(installMethod, runtimeArch, assets)
	if !ok {
		return "Download the CompozyOS package for this computer from " +
			cmp.Or(releaseURL, "https://github.com/"+githubRepositorySlug+"/releases/latest") +
			" and install it with your package manager."
	}
	switch installMethod {
	case string(InstallMethodAPT):
		return "Use `curl -fLO " + asset.DownloadURL + " && sudo apt install ./" + asset.Name + "`."
	case string(InstallMethodDNF):
		return "Use `sudo dnf install " + asset.DownloadURL + "`."
	case string(InstallMethodPacman):
		// pacman requires a signature for a remote package file, and the release packages are unsigned.
		return "Use `curl -fLO " + asset.DownloadURL + " && sudo pacman -U ./" + asset.Name + "`."
	default:
		return "Use `sudo rpm -U " + asset.DownloadURL + "`."
	}
}

// linuxPackageAsset finds the package of the command. The desktop app adds its own Linux packages to the release.
func linuxPackageAsset(installMethod string, runtimeArch string, assets []ReleaseAsset) (ReleaseAsset, bool) {
	prefix, suffix := "compozy_", "_"+runtimeArch+".deb"
	if installMethod != string(InstallMethodAPT) {
		packageArch := map[string]string{runtimeArchAMD64: "x86_64", runtimeArchARM64: "aarch64"}[runtimeArch]
		prefix, suffix = "compozy-", "."+packageArch+".rpm"
		if installMethod == string(InstallMethodPacman) {
			suffix = "-" + packageArch + ".pkg.tar.zst"
		}
	}
	for _, asset := range assets {
		if strings.HasPrefix(asset.Name, prefix) && strings.HasSuffix(asset.Name, suffix) {
			return asset, true
		}
	}
	return ReleaseAsset{}, false
}

// ManualDirectBinaryRecommendation returns the recovery path when in-place update is unavailable.
func ManualDirectBinaryRecommendation(releaseURL string, runtimeOS string) string {
	if runtimeOS == runtimeOSWindows {
		if strings.TrimSpace(releaseURL) == "" {
			return "Download the latest CompozyOS Windows release archive and replace `compozy.exe` manually."
		}
		return "Download the latest CompozyOS Windows release archive from " + releaseURL + " and replace `compozy.exe` manually."
	}
	if strings.TrimSpace(releaseURL) == "" {
		return "Install the verified CompozyOS binary with `curl -fsSL https://compozy.com/install.sh | sh`."
	}
	return "Download the latest CompozyOS release archive from " + releaseURL + " and replace the binary manually."
}

func defaultRunCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
