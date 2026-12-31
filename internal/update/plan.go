package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// PlanOperation verifies release identities and builds a durable acquisition request.
func (m *Manager) PlanOperation(
	ctx context.Context,
	actor Actor,
	targets []Target,
	holder Holder,
) (OperationRequest, error) {
	if err := validateOperationRequestIdentity(actor, targets, holder); err != nil {
		return OperationRequest{}, err
	}
	state, releases, err := m.checkAll(ctx, CheckOptions{ForceRefresh: true}, slices.Contains(targets, TargetApp))
	if err != nil {
		return OperationRequest{}, err
	}
	if releases.runtime == nil {
		return OperationRequest{}, errors.New("update: release metadata is unavailable")
	}
	if err := validatePlanTargets(state, targets); err != nil {
		return OperationRequest{}, err
	}
	if state.Runtime.InstallMethod == string(InstallMethodDesktopApp) && !state.Runtime.Managed &&
		slices.Contains(targets, TargetRuntime) && slices.Contains(targets, TargetApp) {
		// The replacement app provisions its owned runtime during bootstrap.
		targets = []Target{TargetApp}
	}
	request := OperationRequest{
		RequestedBy: actor,
		Targets:     slices.Clone(targets),
		Holder:      holder,
	}
	// A joint operation can use two signed catalogs. Verify a shared catalog only once.
	if len(targets) == 2 && releases.runtime != releases.app {
		if err := m.planRelease(ctx, &request, state, releases.runtime, []Target{TargetRuntime}); err != nil {
			return OperationRequest{}, err
		}
		targets = []Target{TargetApp}
	}
	release := releases.runtime
	if targets[0] == TargetApp {
		release = releases.app
	}
	if err := m.planRelease(ctx, &request, state, release, targets); err != nil {
		return OperationRequest{}, err
	}
	request.Deadline = m.now().Add(DefaultOperationDeadline)
	return request, nil
}

func (m *Manager) planRelease(
	ctx context.Context, request *OperationRequest, state MultiState, release *Release, targets []Target,
) (returnErr error) {
	if release == nil {
		return errors.New("update: release metadata is unavailable")
	}
	assets, err := m.resolvePlanReleaseAssets(release, slices.Contains(targets, TargetRuntime))
	if err != nil {
		return err
	}
	tempDir, err := os.MkdirTemp("", "compozy-update-plan-*")
	if err != nil {
		return fmt.Errorf("update: create plan temp directory: %w", err)
	}
	defer func() {
		returnErr = errors.Join(returnErr, os.RemoveAll(tempDir))
	}()
	// The signed catalog already has the archive digest. The coordinator downloads the archive once, in its
	// own phase, so a slow connection cannot outlive this request or the lease of its holder.
	catalog := assets
	catalog.archive = ReleaseAsset{}
	downloaded, err := m.downloadReleaseArtifacts(ctx, tempDir, catalog, nil)
	if err != nil {
		return err
	}
	if err := m.verifyReleaseArtifacts(ctx, downloaded, ""); err != nil {
		return err
	}
	compatibility, err := readCompatibility(downloaded.compatibilityPath)
	if err != nil {
		return err
	}
	if err := validateCompatibilityRelease(compatibility, release.Version); err != nil {
		return err
	}

	if slices.Contains(targets, TargetRuntime) && slices.Contains(request.Targets, TargetApp) {
		deferred, err := deferRuntime(compatibility, state.App.CurrentVersion)
		if err != nil {
			return err
		}
		if deferred {
			request.Targets = []Target{TargetApp}
			if !slices.Contains(targets, TargetApp) {
				return nil
			}
			targets = request.Targets
		}
	}
	var archivedApp *Operation
	if slices.Contains(targets, TargetApp) {
		archivedApp, err = m.operationStore.LatestArchivedApp(ctx)
		if err != nil {
			return err
		}
	}
	plan := operationPlan{
		state:       state,
		release:     release,
		downloaded:  downloaded,
		assets:      assets,
		archivedApp: archivedApp,
	}
	for _, target := range targets {
		if err := m.addPlannedTarget(ctx, request, target, plan); err != nil {
			return &TargetError{Target: target, Err: err}
		}
	}
	return nil
}

// deferRuntime reports that the installed app is too old for this runtime. A joint operation installs the runtime
// first, and the app installation can fail. The next check offers the runtime after the app installs.
func deferRuntime(compatibility Compatibility, installedApp string) (bool, error) {
	err := CheckRuntimeCompatibility(compatibility, InstalledApp{Present: true, Version: installedApp})
	if _, tooOld := errors.AsType[*appTooOldError](err); tooOld {
		return true, nil
	}
	return false, err
}

func validatePlanTargets(state MultiState, targets []Target) error {
	for _, target := range targets {
		switch target {
		case TargetRuntime:
			if state.Runtime.Status != StatusAvailable || state.Runtime.Managed {
				return errors.New("update: runtime is not eligible for in-place update")
			}
		case TargetApp:
			if state.App == nil || state.App.Status != StatusAvailable {
				return errors.New("update: desktop app update is not available")
			}
		default:
			return fmt.Errorf("update: invalid target %q", target)
		}
	}
	return nil
}

type operationPlan struct {
	state       MultiState
	release     *Release
	downloaded  downloadedReleaseArtifacts
	assets      releaseAssets
	archivedApp *Operation
}

func (m *Manager) addPlannedTarget(
	ctx context.Context,
	request *OperationRequest,
	target Target,
	plan operationPlan,
) error {
	switch target {
	case TargetRuntime:
		runtimeState, err := plannedRuntimeState(plan)
		request.Runtime = runtimeState
		return err
	case TargetApp:
		appState, err := m.plannedAppState(ctx, plan)
		request.App = appState
		return err
	default:
		return fmt.Errorf("update: invalid target %q", target)
	}
}

func plannedRuntimeState(plan operationPlan) (*RuntimeOperationState, error) {
	digest, err := ChecksumForAsset(plan.downloaded.checksumsPath, plan.assets.archive.Name)
	if err != nil {
		return nil, err
	}
	return &RuntimeOperationState{
		ArtifactIdentity: plannedArtifactIdentity(
			plan.state.Runtime.CurrentVersion,
			plan.release.Version,
			plan.assets.archive.Name,
			digest,
		),
		InstallMethod: InstallMethod(plan.state.Runtime.InstallMethod),
		Phase:         PhasePending,
	}, nil
}

func (m *Manager) plannedAppState(ctx context.Context, plan operationPlan) (*AppOperationState, error) {
	if plan.state.App == nil {
		return nil, errors.New("update: desktop app is not installed")
	}
	appAsset, err := m.resolveAppReleaseAsset(ctx, plan.release, plan.state.App.PackageType)
	if err != nil {
		return nil, err
	}
	digest, err := ChecksumForAsset(plan.downloaded.checksumsPath, appAsset.Name)
	if err != nil {
		return nil, err
	}
	attemptID, err := randomOperationID()
	if err != nil {
		return nil, err
	}
	return &AppOperationState{
		ArtifactIdentity: plannedArtifactIdentity(
			plan.state.App.CurrentVersion,
			plan.release.Version,
			appAsset.Name,
			digest,
		),
		AttemptID:           attemptID,
		Phase:               PhasePending,
		ConsecutiveFailures: consecutiveAppFailures(plan.state.App.CurrentVersion, plan.archivedApp),
	}, nil
}

func plannedArtifactIdentity(fromVersion, toVersion, asset, digest string) ArtifactIdentity {
	return ArtifactIdentity{
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		ReleaseTag:  toVersion,
		Asset:       asset,
		Digest:      "sha256:" + digest,
	}
}

func consecutiveAppFailures(currentVersion string, archived *Operation) int {
	return archivedAppFailureCount(currentVersion, archived)
}

// AcquireOperation publishes one verified update plan.
func (m *Manager) AcquireOperation(ctx context.Context, request OperationRequest) (*Operation, error) {
	return m.operationStore.Acquire(ctx, request)
}

// resolveAppReleaseAsset names the file electron-updater installs. On Linux the desktop's package type selects
// the format; a package install never receives another format.
func (m *Manager) resolveAppReleaseAsset(
	ctx context.Context, release *Release, packageType PackageType,
) (ReleaseAsset, error) {
	version := strings.TrimPrefix(strings.TrimSpace(release.Version), "v")
	var name string
	switch m.runtimeOS {
	case runtimeOSDarwin:
		arch := runtimeArchARM64
		if m.runtimeArch == runtimeArchAMD64 {
			arch = "x64"
			probeCtx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			output, err := m.runCommand(probeCtx, "/usr/sbin/sysctl", "-n", "hw.optional.arm64")
			if ctx.Err() != nil {
				return ReleaseAsset{}, ctx.Err()
			}
			if err == nil && strings.TrimSpace(output) == "1" {
				// electron-updater selects the native app architecture even when the runtime runs under Rosetta.
				arch = runtimeArchARM64
			}
		} else if m.runtimeArch != runtimeArchARM64 {
			return ReleaseAsset{}, fmt.Errorf("update: unsupported architecture %q", m.runtimeArch)
		}
		name = "CompozyOS-" + version + "-mac-" + arch + ".zip"
	case runtimeOSLinux:
		if m.runtimeArch != runtimeArchAMD64 {
			return ReleaseAsset{}, fmt.Errorf(
				"update: desktop app auto-update is unsupported on linux/%s",
				m.runtimeArch,
			)
		}
		switch packageType {
		case PackageTypeDeb:
			name = "CompozyOS-" + version + "-linux-x64.deb"
		case PackageTypePacman:
			name = "CompozyOS-" + version + "-linux-x64.pacman"
		case PackageTypeRPM:
			return ReleaseAsset{}, fmt.Errorf(
				"update: release %q does not publish a desktop rpm package for %s", release.Version, m.runtimeArch,
			)
		default:
			name = "CompozyOS-" + version + "-linux-x64.AppImage"
		}
	case runtimeOSWindows:
		if m.runtimeArch != runtimeArchAMD64 {
			return ReleaseAsset{}, fmt.Errorf(
				"update: desktop app auto-update is unsupported on windows/%s",
				m.runtimeArch,
			)
		}
		name = "CompozyOS-" + version + "-win-x64.exe"
	default:
		return ReleaseAsset{}, fmt.Errorf("update: desktop app auto-update is unsupported on %s", m.runtimeOS)
	}
	if asset, ok := release.findAsset(name); ok {
		return asset, nil
	}
	return ReleaseAsset{}, fmt.Errorf(
		"update: release %q does not publish %s for %s",
		release.Version,
		name,
		m.runtimeArch,
	)
}
