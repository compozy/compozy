package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozyupdate "github.com/compozy/compozy/internal/update"
)

// replaceOutdatedDesktopRuntime replaces an older desktop runtime while preserving compatible newer versions.
func (e *bootstrapExecution) replaceOutdatedDesktopRuntime(status DaemonStatus, restart func() error) (bool, error) {
	newer := bootstrapRuntimeIsNewer(status.Version, e.provenance().RuntimeVersion)
	acceptsApp := bootstrapRuntimeAcceptsApp(status.MinAppVersion, e.options.appVersion)
	if newer && acceptsApp {
		return false, nil
	}
	if !regularFileExists(e.installedPath) ||
		!compozyupdate.RuntimeOwnedByDesktopApp(e.homePaths, e.installedPath) {
		return false, nil
	}
	provenance := e.provenance()
	matches, err := compozyupdate.DesktopRuntimeMatchesBundle(
		e.homePaths,
		e.installedPath,
		e.bundlePath,
		provenance,
	)
	if err != nil {
		return false, err
	}
	wantVersion := normalizedBootstrapVersion(provenance.RuntimeVersion)
	runningVersion := normalizedBootstrapVersion(status.Version)
	if matches && runningVersion == wantVersion {
		return false, nil
	}
	if restart == nil {
		restart = func() error { return e.bootstrapUpdateRuntime().RestartDaemon(e.cmd.Context()) }
	}
	if err := provisionBootstrapRuntime(e.cmd, &bootstrapProvisionRequest{
		resolution: bootstrapResolutionProvision,
		homePaths:  e.homePaths, bundlePath: e.bundlePath, installedPath: e.installedPath,
		provenance: provenance, fromVersion: status.Version,
		restart: restart,
	}); err != nil {
		return false, wrapCLIError("cli: replace outdated desktop runtime", err)
	}
	// A newer runtime that rejects this app would otherwise restart from the same binary and strand the
	// shell on version skew, so the bundled runtime must replace it.
	e.bundleRequired = newer
	return true, nil
}

func (e *bootstrapExecution) bootstrapUpdateRuntime() *cliUpdateRuntime {
	runtime := newCLIUpdateRuntime(e.deps, e.homePaths)
	runtime.restartProgress = func(progress contract.RestartProgress) {
		if err := writeBootstrapMigrationProgress(e.cmd, progress); err != nil {
			e.cmd.PrintErrf(commandLabel(e.cmd, "cli: report runtime data upgrade progress: %v\n"), err)
		}
	}
	runtime.restartStatus = func(status contract.RestartOperationStatus) {
		if err := writeBootstrapRestartStatus(e.cmd, status); err != nil {
			e.cmd.PrintErrf(commandLabel(e.cmd, "cli: report runtime readiness: %v\n"), err)
		}
	}
	if e.options.readyPhase == bootstrapReadyPhaseServing {
		probe := bootstrapServingProbe{execution: e}
		runtime.acceptServing = func(ctx context.Context, oldPID int) bool {
			status, ok := probe.status(ctx, 0)
			if !ok || status.PID == oldPID {
				return false
			}
			e.servingReplacement = &status
			return true
		}
	}
	return runtime
}

func (e *bootstrapExecution) stoppedDesktopRuntimeNeedsProvision(path string) (bool, error) {
	matches, err := compozyupdate.DesktopRuntimeMatchesBundle(e.homePaths, path, e.bundlePath, e.provenance())
	if err != nil || matches {
		return false, err
	}
	newer, err := compozyupdate.DesktopRuntimeNewerThanBundle(e.homePaths, path, e.provenance().RuntimeVersion)
	return !newer || e.bundleRequired, err
}

// restartRejectingDesktopRuntime re-resolves once when a started desktop-owned runtime rejects this app.
func (e *bootstrapExecution) restartRejectingDesktopRuntime(status DaemonStatus, owned bool) bool {
	return owned && !e.bundleRequired &&
		bootstrapRuntimeIsNewer(status.Version, e.provenance().RuntimeVersion) &&
		!bootstrapRuntimeAcceptsApp(status.MinAppVersion, e.options.appVersion)
}

// bootstrapRuntimeAcceptsApp mirrors the attach compatibility check for the runtime's minimum app version.
func bootstrapRuntimeAcceptsApp(minAppVersion, appVersion string) bool {
	if strings.TrimSpace(appVersion) == "" || strings.TrimSpace(minAppVersion) == "" {
		return true
	}
	return compozyupdate.CheckRuntimeCompatibility(compozyupdate.Compatibility{
		MinAppVersion: minAppVersion,
	}, compozyupdate.InstalledApp{Present: true, Version: appVersion}) == nil
}

// bootstrapRuntimeIsNewer compares release versions without treating development builds as newer.
func bootstrapRuntimeIsNewer(runningVersion, bundledVersion string) bool {
	running, runningErr := semver.NewVersion(normalizedBootstrapVersion(runningVersion))
	bundled, bundledErr := semver.NewVersion(normalizedBootstrapVersion(bundledVersion))
	return runningErr == nil && bundledErr == nil && running.GreaterThan(bundled)
}

func (e *bootstrapExecution) provenance() compozyupdate.DesktopProvenanceMetadata {
	return compozyupdate.DesktopProvenanceMetadata{
		AppVersion:     e.options.appVersion,
		Channel:        e.options.channel,
		RuntimeVersion: e.runtimeVersion,
	}
}

func normalizedBootstrapVersion(value string) string {
	return strings.TrimPrefix(strings.TrimSpace(value), "v")
}

const (
	defaultBootstrapVersionProbeTimeout   = 3 * time.Second
	defaultBootstrapVersionProbeWaitDelay = time.Second
	bootstrapStdioTailMaxBytes            = 512
)

// isBootstrapScriptShim reports whether a PATH candidate is a wrapper script (such as a
// Windows npm-global compozy.cmd shim) rather than a native daemon binary.
func isBootstrapScriptShim(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".cmd", ".bat", ".ps1", ".vbs", ".js", ".mjs", ".cjs", ".sh":
		return true
	default:
		return false
	}
}

func (e *bootstrapExecution) probeRuntimeVersion(candidatePath string) (string, error) {
	probe := e.deps.probeBootstrapRuntimeVersion
	if probe == nil {
		waitDelay := e.deps.bootstrapVersionProbeWaitDelay
		probe = func(ctx context.Context, binaryPath string) (string, error) {
			return probeBootstrapRuntimeVersionWithWaitDelay(ctx, binaryPath, waitDelay)
		}
	}
	timeout := e.deps.bootstrapVersionProbeTimeout
	if timeout <= 0 {
		timeout = defaultBootstrapVersionProbeTimeout
	}
	probeCtx, cancel := context.WithTimeout(e.cmd.Context(), timeout)
	defer cancel()
	return probe(probeCtx, candidatePath)
}

// pathRuntimeAcceptable checks whether an unowned PATH candidate satisfies the desktop
// minimum runtime constraint. Any probe failure or version mismatch causes desktop
// bootstrap to provision its bundled runtime instead.
func (e *bootstrapExecution) pathRuntimeAcceptable(candidatePath string) bool {
	versionText, err := e.probeRuntimeVersion(candidatePath)
	if err != nil {
		return false
	}
	candidate, err := semver.NewVersion(normalizedBootstrapVersion(versionText))
	if err != nil {
		return false
	}
	if minimum := strings.TrimSpace(e.options.minimumRuntime); minimum != "" {
		constraint, constraintErr := semver.NewConstraint(minimum)
		if constraintErr != nil || !constraint.Check(candidate) {
			return false
		}
	}
	return true
}

// validateUnownedInstalledRuntime prevents launching an operator-managed binary at the
// standard installation path when its version cannot be verified or violates --minimum-runtime,
// without overwriting a binary the desktop app does not own.
func (e *bootstrapExecution) validateUnownedInstalledRuntime(installedPath string) error {
	versionText, err := e.probeRuntimeVersion(installedPath)
	if err != nil {
		return wrapCLIError(
			"cli: inspect unowned runtime at %q before launch (existing binary preserved)",
			err, installedPath,
		)
	}
	return validateBootstrapCompatibility(
		DaemonStatus{Version: versionText},
		e.options.minimumRuntime,
		"",
	)
}

func probeBootstrapRuntimeVersionWithWaitDelay(
	ctx context.Context,
	binaryPath string,
	waitDelay time.Duration,
) (string, error) {
	if waitDelay <= 0 {
		waitDelay = defaultBootstrapVersionProbeWaitDelay
	}
	var probeErrs []error
	for _, args := range [][]string{{versionKey, "--json"}, {"--version"}} {
		if err := ctx.Err(); err != nil {
			probeErrs = append(probeErrs, err)
			break
		}
		cmd := exec.CommandContext(ctx, binaryPath, args...)
		// Close inherited stdio pipes promptly after cancellation so a lingering grandchild cannot stall bootstrap.
		cmd.WaitDelay = waitDelay
		output, err := cmd.Output()
		if err != nil {
			probeErrs = append(probeErrs, fmt.Errorf("%s: %w", strings.Join(args, " "), err))
			continue
		}
		if version := parseBootstrapProbedVersion(output); version != "" {
			return version, nil
		}
		probeErrs = append(
			probeErrs,
			cliErrorf("%s: output did not contain a valid semantic version", strings.Join(args, " ")),
		)
	}
	return "", wrapCLIError("cli: probe runtime version for %q failed", errors.Join(probeErrs...), binaryPath)
}

func parseBootstrapProbedVersion(output []byte) string {
	trimmed := strings.TrimSpace(string(output))
	if trimmed == "" {
		return ""
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(trimmed), &payload); err == nil {
		if version := normalizedBootstrapVersion(payload.Version); version != "" {
			if _, parseErr := semver.NewVersion(version); parseErr == nil {
				return version
			}
		}
	}
	for field := range strings.FieldsSeq(trimmed) {
		candidate := strings.Trim(field, "\",;()")
		version := normalizedBootstrapVersion(candidate)
		if version == "" {
			continue
		}
		if _, parseErr := semver.NewVersion(version); parseErr == nil {
			return version
		}
	}
	return ""
}

func enrichBootstrapStartFailure(
	homePaths compozyconfig.HomePaths,
	runtimePath string,
	attempts int,
	cause error,
) error {
	tail := readBootstrapStdioTail(homePaths)
	if tail != "" {
		tail = " (" + tail + ")"
	}
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		count, detail := fmt.Sprintf("%d attempts", attempts), cause.Error()
		if format == OutputHuman {
			count, detail = humanQuantity(int64(attempts), "1 attempt", "%s attempts"), humanCLIErrorText(cause)
		}
		message := format.label("cli: runtime %q did not become ready after %s")
		return fmt.Sprintf(message, runtimePath, count) + tail + ": " + detail
	}}
}

func readBootstrapStdioTail(homePaths compozyconfig.HomePaths) string {
	data, err := readFileTail(homePaths.DaemonStdioLogFile, bootstrapStdioTailMaxBytes)
	if err != nil {
		return ""
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(strings.Join(lines, " | "))
}

// readFileTail returns the last maxBytes of a file without a cut first line. A tail inside one long
// line keeps that line, because a cut reason tells more than none.
func readFileTail(path string, maxBytes int64) (data []byte, err error) {
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, file.Close())
	}()
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return nil, err
	}
	offset := info.Size() - maxBytes
	if offset <= 0 {
		return io.ReadAll(io.LimitReader(file, maxBytes))
	}
	// The byte before the tail tells whether the first line of the tail is complete.
	if _, err := file.Seek(offset-1, io.SeekStart); err != nil {
		return nil, err
	}
	data, err = io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if _, lines, found := bytes.Cut(data, []byte{'\n'}); found && len(lines) > 0 {
		return lines, nil
	}
	return data[min(1, len(data)):], nil
}
