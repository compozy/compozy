package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozyupdate "github.com/compozy/compozy/internal/update"
	compozyversion "github.com/compozy/compozy/internal/version"
	"github.com/spf13/cobra"
)

type bootstrapPhase string

const (
	bootstrapPhaseResolve    bootstrapPhase = "resolve"
	bootstrapPhaseAttach     bootstrapPhase = "attach"
	bootstrapPhaseProvision  bootstrapPhase = "provision"
	bootstrapPhaseStart      bootstrapPhase = "start"
	bootstrapPhaseReady      bootstrapPhase = "ready"
	bootstrapPhaseFailed     bootstrapPhase = "failed"
	bootstrapEventType                      = "bootstrap"
	bootstrapStatusStarted                  = "started"
	bootstrapStatusCompleted                = "completed"
	bootstrapStatusRetrying                 = "retrying"
	bootstrapStatusFailed                   = "failed"
	bootstrapBinaryName                     = "compozy"
)

type bootstrapDaemon struct {
	DaemonStatus
	Origin string `json:"origin"`
	Owned  bool   `json:"owned"`
}

type bootstrapEvent struct {
	Type           string              `json:"type"`
	Phase          bootstrapPhase      `json:"phase"`
	Status         string              `json:"status"`
	Resolution     bootstrapResolution `json:"resolution,omitempty"`
	Attempt        int                 `json:"attempt,omitzero"`
	BackoffMS      int64               `json:"backoff_ms,omitzero"`
	Classification bootstrapProbeClass `json:"classification,omitempty"`
	Message        string              `json:"message"`
	Stage          bootstrapStage      `json:"stage,omitempty"`
	Percent        *int                `json:"pct,omitempty"`
	// Completed and Total count a migrate stage's work; Total is 0 while the stage is still counting.
	Completed *int64 `json:"completed,omitempty"`
	Total     *int64 `json:"total,omitempty"`
	// Migration names the runtime's migration stage so the desktop can say what it counts.
	Migration     string                  `json:"migration,omitempty"`
	Versions      *bootstrapVersions      `json:"versions,omitzero"`
	Daemon        *bootstrapDaemon        `json:"daemon,omitzero"`
	Compatibility *bootstrapCompatibility `json:"compatibility,omitzero"`
	// Config is set only on a config load failure, which is terminal and never retried.
	Config *bootstrapConfigError `json:"config,omitzero"`
	// Upgrade is set when the copy-then-swap database upgrade fails or retries on database_in_use.
	Upgrade *bootstrapUpgradeError `json:"upgrade,omitzero"`
	// Readiness is the lifecycle phase and step of a daemon that reports them.
	Readiness *bootstrapReadiness `json:"readiness,omitzero"`
	// Wait is set while the bootstrap waits on another process instead of spending an attempt.
	Wait *bootstrapWait `json:"wait,omitzero"`
	// RuntimePath records the resolved binary path being started for boot diagnostics.
	RuntimePath string `json:"runtime_path,omitempty"`
}

// bootstrapVersions names the runtime transition a provisioning run performs. From is set only
// when the run replaces an installed runtime.
type bootstrapVersions struct {
	From string `json:"from,omitempty"`
	To   string `json:"to"`
}

type bootstrapCompatibility struct {
	Reason  string `json:"reason"`
	Runtime string `json:"runtime"`
	Needed  string `json:"needed"`
}

type bootstrapCompatibilityFailure struct {
	bootstrapCompatibility
	cause error
}

func (e *bootstrapCompatibilityFailure) Error() string { return e.cause.Error() }
func (e *bootstrapCompatibilityFailure) Unwrap() error { return e.cause }

type bootstrapOptions struct {
	bundlePath     string
	minimumRuntime string
	appVersion     string
	channel        string
	// readyPhase is the daemon lifecycle phase reported as ready; the default waits for `running`.
	readyPhase bootstrapReadyPhase
}

var daemonBootstrapAttemptGate bootstrapAttemptGate

func newDaemonBootstrapCommand(deps commandDeps) *cobra.Command {
	options := bootstrapOptions{}
	readyPhase := string(bootstrapReadyPhaseReady)
	cmd := &cobra.Command{
		Use:   bootstrapEventType,
		Short: "Resolve, provision, and start the desktop runtime",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			phase, err := parseBootstrapReadyPhase(readyPhase)
			if err != nil {
				return err
			}
			options.readyPhase = phase
			return runDaemonBootstrap(cmd, deps, options)
		},
	}
	cmd.Flags().StringVar(&options.bundlePath, "bundle-path", "", "Bundled runtime payload path")
	cmd.Flags().StringVar(&options.minimumRuntime, "minimum-runtime", ">=0.0.0", "Minimum compatible runtime version")
	cmd.Flags().StringVar(&options.appVersion, "app-version", "", "Desktop app version for compatibility checks")
	cmd.Flags().StringVar(&options.channel, "channel", "development", "Desktop app release channel")
	cmd.Flags().StringVar(
		&readyPhase, "ready-phase", readyPhase,
		"Daemon lifecycle phase reported as ready: ready, or serving to finish while sessions still resume",
	)
	return cmd
}

func runDaemonBootstrap(cmd *cobra.Command, deps commandDeps, options bootstrapOptions) error {
	if cmd == nil {
		return cliErrorf("cli: bootstrap command is required")
	}
	finishAttempt, err := daemonBootstrapAttemptGate.Begin()
	if err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err)
	}
	defer finishAttempt()
	// The desktop app keeps stderr as a log, so each output format has these lines.
	deps.progress = stderrProgress(cmd)
	homePaths, err := deps.resolveHome()
	if err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err)
	}
	if err := deps.ensureHome(homePaths); err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err)
	}
	bundlePath, err := resolveBootstrapBundlePath(deps, options.bundlePath)
	if err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err)
	}
	installedPath := bootstrapRuntimePath(homePaths)
	if err := writeBootstrapEvent(cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseResolve, Status: bootstrapStatusStarted,
		Message: "Resolving the CompozyOS runtime.",
	}); err != nil {
		return err
	}

	execution := bootstrapExecution{
		cmd: cmd, deps: deps, options: options, homePaths: homePaths,
		bundlePath: bundlePath, installedPath: installedPath,
		runtimeVersion: compozyversion.Current().Version,
	}
	return execution.resolveAndStart()
}

type bootstrapExecution struct {
	cmd           *cobra.Command
	deps          commandDeps
	options       bootstrapOptions
	homePaths     compozyconfig.HomePaths
	bundlePath    string
	installedPath string
	// runtimeVersion is the bundled runtime release this app provisions.
	runtimeVersion string
	// bundleRequired forces provisioning after a newer desktop runtime rejected this app.
	bundleRequired bool
	// servingReplacement is the daemon of a coordinated restart that ended before it was ready.
	servingReplacement *DaemonStatus
}

// resolveAndStart attaches to a compatible daemon or provisions and starts the selected runtime.
func (e *bootstrapExecution) resolveAndStart() error {
	probe := bootstrapDaemonProbe{deps: e.deps, homePaths: e.homePaths, readyPhase: e.options.readyPhase}
	if handled, err := e.attachUserService(&probe); handled || err != nil {
		return err
	}
	status, running, err := probe.status(e.cmd.Context())
	if err == nil && running {
		return e.attachRunning(status)
	}
	if _, ok := errors.AsType[*bootstrapConfigFailure](err); ok {
		return writeBootstrapFailure(e.cmd, bootstrapPhaseResolve, bootstrapProbeConfigInvalid, err)
	}
	if err := cleanupStaleBootstrapDaemonRecord(e.homePaths, e.deps); err != nil {
		return writeBootstrapFailure(e.cmd, bootstrapPhaseResolve, bootstrapProbeStaleRecord, err)
	}

	runtimePath, owned := resolveBootstrapRuntime(e.deps, e.homePaths, e.installedPath)
	installed := regularFileExists(runtimePath)
	resolution := resolveBootstrapAction(bootstrapProbe{Installed: installed})
	if installed && owned {
		replace, err := e.stoppedDesktopRuntimeNeedsProvision(runtimePath)
		if err != nil {
			return writeBootstrapFailure(
				e.cmd, bootstrapPhaseResolve, bootstrapProbeUnavailable, err,
			)
		}
		if replace {
			resolution = bootstrapResolutionProvision
		}
	} else if installed && !owned {
		if runtimePath != e.installedPath {
			if !e.pathRuntimeAcceptable(runtimePath) {
				resolution = bootstrapResolutionProvision
			}
		} else if err := e.validateUnownedInstalledRuntime(runtimePath); err != nil {
			return writeBootstrapFailure(
				e.cmd, bootstrapPhaseResolve, bootstrapProbeListeningUnhealthy, err,
			)
		}
	}
	if err := provisionBootstrapRuntime(e.cmd, &bootstrapProvisionRequest{
		resolution:    resolution,
		homePaths:     e.homePaths,
		bundlePath:    e.bundlePath,
		installedPath: e.installedPath,
		provenance:    e.provenance(),
	}); err != nil {
		return err
	}
	if resolution == bootstrapResolutionProvision {
		runtimePath = e.installedPath
		owned = true
	}
	return e.start(resolution, runtimePath, owned)
}

func resolveBootstrapRuntime(
	deps commandDeps,
	homePaths compozyconfig.HomePaths,
	installedPath string,
) (string, bool) {
	if regularFileExists(installedPath) {
		return installedPath, compozyupdate.RuntimeOwnedByDesktopApp(homePaths, installedPath)
	}
	operatorPath, err := deps.lookPath(bootstrapBinaryName)
	if err == nil && regularFileExists(operatorPath) && !isBootstrapScriptShim(operatorPath) {
		return operatorPath, false
	}
	return installedPath, false
}

func writeAttachedBootstrap(cmd *cobra.Command, options bootstrapOptions, status DaemonStatus) error {
	if err := validateBootstrapCompatibility(status, options.minimumRuntime, options.appVersion); err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseAttach, bootstrapProbeListeningUnhealthy, err)
	}
	daemon, err := bootstrapDaemonFromStatus(status, false)
	if err != nil {
		return writeBootstrapFailure(cmd, bootstrapPhaseAttach, bootstrapProbeListeningUnhealthy, err)
	}
	return writeBootstrapEvent(cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseReady, Status: bootstrapStatusCompleted,
		Resolution: bootstrapResolutionAttach, Message: "Attached to the running CompozyOS runtime.",
		Daemon: daemon, Readiness: bootstrapReadinessFromStatus(status),
	})
}

// start retries actual launch failures while preserving live daemons across readiness windows.
func (e *bootstrapExecution) start(resolution bootstrapResolution, runtimePath string, owned bool) error {
	if err := e.emitProactiveUpgrade(resolution); err != nil {
		return err
	}
	var lastErr error
	for attempt := 1; attempt <= bootstrapMaximumAttempts; attempt++ {
		if err := writeBootstrapEvent(e.cmd, bootstrapEvent{
			Type: bootstrapEventType, Phase: bootstrapPhaseStart, Status: bootstrapStatusStarted,
			Resolution: resolution, Attempt: attempt, RuntimePath: runtimePath,
			Message: "Starting the CompozyOS runtime.",
		}); err != nil {
			return err
		}
		status, startErr := e.launch(resolution, attempt, runtimePath)
		lastErr = startErr
		if lastErr == nil {
			return e.writeStarted(status, resolution, attempt, owned)
		}
		if busy, ok := errors.AsType[*bootstrapLockOwnerBusy](startErr); ok {
			return e.attachBootingOwner(busy.pid)
		}
		if class, terminal := e.terminalStartFailure(startErr); terminal != nil {
			return writeBootstrapFailure(e.cmd, bootstrapPhaseFailed, class, terminal)
		}
		if e.cmd.Context().Err() != nil || bootstrapShouldGiveUp(attempt) {
			break
		}
		delay := bootstrapBackoff(attempt)
		if err := writeBootstrapEvent(e.cmd, e.retryStartEvent(resolution, attempt, delay, lastErr)); err != nil {
			return err
		}
		if err := waitBootstrapBackoff(e.cmd.Context(), delay); err != nil {
			return err
		}
	}
	class, failure := e.exhaustedStartFailure(runtimePath, lastErr)
	return writeBootstrapFailure(e.cmd, bootstrapPhaseFailed, class, failure)
}

func (e *bootstrapExecution) writeStarted(
	status DaemonStatus,
	resolution bootstrapResolution,
	attempt int,
	owned bool,
) error {
	if err := validateBootstrapCompatibility(status, e.options.minimumRuntime, e.options.appVersion); err != nil {
		if e.restartRejectingDesktopRuntime(status, owned) {
			return e.resolveAndStart()
		}
		return writeBootstrapFailure(e.cmd, bootstrapPhaseReady, bootstrapProbeListeningUnhealthy, err)
	}
	daemon, err := bootstrapDaemonFromStatus(status, owned)
	if err != nil {
		return writeBootstrapFailure(e.cmd, bootstrapPhaseReady, bootstrapProbeListeningUnhealthy, err)
	}
	return writeBootstrapEvent(e.cmd, bootstrapEvent{
		Type: bootstrapEventType, Phase: bootstrapPhaseReady, Status: bootstrapStatusCompleted,
		Resolution: resolution, Attempt: attempt, Message: "The CompozyOS runtime is ready.",
		Daemon: daemon, Readiness: bootstrapReadinessFromStatus(status),
	})
}

func bootstrapDaemonFromStatus(status DaemonStatus, owned bool) (*bootstrapDaemon, error) {
	host := strings.TrimSpace(status.HTTPHost)
	ip := net.ParseIP(host)
	if (ip == nil || !ip.IsLoopback()) && !strings.EqualFold(host, "localhost") {
		return nil, cliErrorf("cli: daemon reported non-loopback HTTP host %q", host)
	}
	if status.HTTPPort < 1 || status.HTTPPort > 65535 {
		return nil, cliErrorf("cli: daemon reported invalid HTTP port %d", status.HTTPPort)
	}
	return &bootstrapDaemon{
		DaemonStatus: status,
		Origin:       "http://" + net.JoinHostPort(status.HTTPHost, fmt.Sprintf("%d", status.HTTPPort)),
		Owned:        owned,
	}, nil
}

func cleanupStaleBootstrapDaemonRecord(homePaths compozyconfig.HomePaths, deps commandDeps) error {
	info, running, err := daemonInfo(homePaths, deps)
	if err != nil {
		return err
	}
	if running || info.PID == 0 {
		return nil
	}
	if err := deps.removeFile(homePaths.DaemonInfo); err != nil && !errors.Is(err, os.ErrNotExist) {
		return wrapCLIError("cli: remove stale daemon record", err)
	}
	return nil
}

func resolveBootstrapBundlePath(deps commandDeps, override string) (string, error) {
	if value := strings.TrimSpace(override); value != "" {
		resolved, err := filepath.Abs(value)
		if err != nil {
			return "", wrapCLIError("cli: resolve bootstrap bundle override %q", err, value)
		}
		return resolved, nil
	}
	path, err := deps.executable()
	if err != nil {
		return "", wrapCLIError("cli: resolve bundled runtime", err)
	}
	resolved, err := filepath.Abs(path)
	if err != nil {
		return "", wrapCLIError("cli: resolve bootstrap executable bundle path %q", err, path)
	}
	return resolved, nil
}

func bootstrapRuntimePath(homePaths compozyconfig.HomePaths) string {
	name := bootstrapBinaryName
	if runtime.GOOS == platformWindows {
		name += ".exe"
	}
	return filepath.Join(homePaths.BinDir, name)
}

// runBootstrapDaemonDetached owns the startup mutation lock until readiness, exit, or cancellation.
func runBootstrapDaemonDetached(
	ctx context.Context,
	deps commandDeps,
	homePaths compozyconfig.HomePaths,
	binaryPath string,
	readyPhase bootstrapReadyPhase,
	observe bootstrapStartObserver,
) (status DaemonStatus, returnErr error) {
	updateLock, err := acquireDaemonStartUpdateLock(daemonStartUpdateLockPath(homePaths))
	if err != nil {
		return DaemonStatus{}, err
	}
	defer func() {
		returnErr = errors.Join(returnErr, updateLock.Release())
	}()
	if _, running, err := daemonInfo(homePaths, deps); err != nil {
		return DaemonStatus{}, err
	} else if running {
		probe := bootstrapDaemonProbe{deps: deps, homePaths: homePaths, readyPhase: readyPhase}
		status, healthy, probeErr := probe.status(ctx)
		if probeErr == nil && healthy {
			return status, nil
		}
		if _, ok := errors.AsType[*bootstrapConfigFailure](probeErr); ok {
			return DaemonStatus{}, probeErr
		}
		if _, ok := errors.AsType[*bootstrapStatusFailure](probeErr); ok {
			return DaemonStatus{}, errors.Join(cliErrorf("cli: daemon is listening but unhealthy"), probeErr)
		}
		if probeErr == nil {
			return DaemonStatus{}, cliErrorf("cli: the recorded daemon stopped before it answered")
		}
		return DaemonStatus{}, wrapCLIError("cli: probe the recorded daemon", probeErr)
	}
	child, err := deps.spawnBootstrapRuntime(ctx, homePaths, binaryPath)
	if err != nil {
		return DaemonStatus{}, classifyBootstrapSpawnFailure(err)
	}
	if child == nil {
		return DaemonStatus{}, cliErrorf("cli: detached daemon process is required")
	}
	status, err = waitForBootstrapDaemonStart(ctx, deps, child, observe)
	if err != nil && ctx.Err() == nil {
		return DaemonStatus{}, classifyBootstrapLockOwner(deps, homePaths, child.PID(), err)
	}
	return status, err
}

func validateBootstrapCompatibility(status DaemonStatus, minimumRuntime string, appVersion string) error {
	runtimeVersion, err := semver.NewVersion(strings.TrimPrefix(strings.TrimSpace(status.Version), "v"))
	if err != nil {
		return wrapCLIError("cli: runtime version %q is invalid; repair the runtime installation", err, status.Version)
	}
	constraint, err := semver.NewConstraint(strings.TrimSpace(minimumRuntime))
	if err != nil {
		return wrapCLIError("cli: minimum runtime constraint %q is invalid", err, minimumRuntime)
	}
	if !constraint.Check(runtimeVersion) {
		cause := cliErrorf("cli: runtime %s does not satisfy %s; repair or update the runtime before attaching",
			status.Version,
			minimumRuntime,
		)
		return &bootstrapCompatibilityFailure{
			Reason: "runtime_below_minimum", Runtime: status.Version, Needed: minimumRuntime,
			cause: cause,
		}
	}
	if strings.TrimSpace(appVersion) == "" || strings.TrimSpace(status.MinAppVersion) == "" {
		return nil
	}
	if err := compozyupdate.CheckRuntimeCompatibility(compozyupdate.Compatibility{
		RuntimeVersion: status.Version, MinAppVersion: status.MinAppVersion,
	}, compozyupdate.InstalledApp{Present: true, Version: appVersion}); err != nil {
		cause := bootstrapAppVersionError(err, status.Version, status.MinAppVersion, appVersion)
		return &bootstrapCompatibilityFailure{
			Reason: "app_below_minimum", Runtime: status.Version, Needed: status.MinAppVersion,
			cause: cause,
		}
	}
	return nil
}

func waitBootstrapBackoff(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
