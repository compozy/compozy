package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/appstatecontract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
)

type appStateSnapshot struct {
	ProcessToken  string    `json:"process_token,omitempty"`
	SchemaVersion int       `json:"schema_version"`
	PID           int       `json:"pid"`
	StartedAt     time.Time `json:"started_at"`
	AppVersion    string    `json:"app_version"`
	// PackageType is the desktop's electron-builder package type; absent for older desktops.
	PackageType string `json:"package_type,omitempty"`
}

// PackageType is how the desktop app was installed on Linux, as electron-builder names it.
type PackageType string

const (
	PackageTypeAppImage PackageType = "appimage"
	PackageTypeDeb      PackageType = "deb"
	PackageTypePacman   PackageType = "pacman"
	PackageTypeRPM      PackageType = "rpm"
)

// normalizePackageType drops unknown values so they keep the AppImage behavior.
func normalizePackageType(raw string) PackageType {
	switch value := PackageType(raw); value {
	case PackageTypeAppImage, PackageTypeDeb, PackageTypePacman, PackageTypeRPM:
		return value
	default:
		return ""
	}
}

type trackReleases struct {
	runtime *Release
	app     *Release
}

// CheckAll returns both projections and the runtime release. The planner retains both release identities.
func (m *Manager) CheckAll(ctx context.Context, opts CheckOptions) (MultiState, *Release, error) {
	state, releases, err := m.checkAll(ctx, opts, true)
	return state, releases.runtime, err
}

func (m *Manager) checkAll(ctx context.Context, opts CheckOptions, includeApp bool) (MultiState, trackReleases, error) {
	var releases trackReleases
	operation, err := m.liveOperation(ctx)
	if err != nil {
		return MultiState{}, releases, err
	}
	runtimeState, release, bundledApp, checkErr := m.checkRuntime(ctx, opts)
	if checkErr != nil && strings.TrimSpace(runtimeState.Message) == "" &&
		strings.TrimSpace(runtimeState.LastError) == "" {
		return MultiState{}, releases, checkErr
	}
	releases.runtime = release
	archivedRuntime, err := m.operationStore.LatestArchivedRuntime(ctx)
	if err != nil {
		return MultiState{}, releases, err
	}
	applyArchivedRuntimeOutcome(&runtimeState, archivedRuntime)
	if !includeApp {
		return ProjectMultiState(runtimeState, nil, operation), releases, checkErr
	}

	// A bundled Mac runtime already selected its release from this exact app snapshot.
	app := bundledApp
	var bridge bool
	if app == nil {
		app, err = m.readAppTrack(runtimeState.InstallMethod)
		if err == nil {
			bridge, err = m.needsMacBridge(app)
		}
		if err != nil {
			if checkErr != nil || release == nil || runtimeState.InstallMethod == string(InstallMethodDesktopApp) {
				return MultiState{}, releases, errors.Join(checkErr, err)
			}
			// Preserve the standalone result for the CLI and Settings. CheckAll still reports the app failure.
			return ProjectMultiState(runtimeState, uncheckedApp(app, err), operation), releases,
				&TargetError{Target: TargetApp, Err: err}
		}
	}
	if app != nil && release != nil {
		releases.app, err = m.appRelease(ctx, opts, bridge, release)
		if err != nil {
			// The bridge lookup serves only the app. The runtime release is already known.
			return ProjectMultiState(runtimeState, uncheckedApp(app, err), operation), releases,
				&TargetError{Target: TargetApp, Err: err}
		}
		packageType := app.PackageType
		app = composeAppTrack(app.CurrentVersion, app.Running, releases.app)
		app.PackageType = packageType
	}
	archivedApp, err := m.operationStore.LatestArchivedApp(ctx)
	if err != nil {
		return MultiState{}, releases, err
	}
	if releases.app != nil || release == nil {
		applyArchivedAppFailure(app, archivedApp, opts.ForceRefresh)
	}
	return ProjectMultiState(runtimeState, app, operation), releases, checkErr
}

func (m *Manager) liveOperation(ctx context.Context) (*Operation, error) {
	operation, err := m.operationStore.Read(ctx)
	if err != nil {
		return nil, err
	}
	blocked, err := m.operationStore.BlocksManualDaemonRestart(operation)
	if err != nil {
		return nil, err
	}
	if operation != nil && !blocked {
		// The durable holder stays available for recovery and executor fencing.
		operation.Holder = nil
	}
	return operation, nil
}

func (m *Manager) appRelease(
	ctx context.Context, opts CheckOptions, bridge bool, runtimeRelease *Release,
) (*Release, error) {
	if m.runtimeOS == runtimeOSWindows {
		if _, err := m.resolveAppReleaseAsset(ctx, runtimeRelease, ""); err != nil {
			return nil, nil
		}
	}
	if !bridge || runtimeRelease.Version == "v"+m.appleTeamBridge {
		return runtimeRelease, nil
	}
	promoted, err := m.bridgePromoted(runtimeRelease)
	if err != nil {
		return nil, err
	}
	if !promoted {
		return runtimeRelease, nil
	}
	result, err := m.lookupRelease(ctx, opts, true)
	if err != nil {
		return nil, err
	}
	if result.refreshErr != nil && (result.latest == nil || !opts.AllowCachedOnFailure) {
		return nil, result.refreshErr
	}
	return result.latest, nil
}

// applyArchivedRuntimeOutcome projects historical failures only until the installed runtime reaches their target.
func applyArchivedRuntimeOutcome(runtime *State, archived *Operation) {
	if runtime == nil || archived == nil || archived.Runtime == nil ||
		archived.Runtime.Phase != PhaseRolledBack {
		return
	}
	comparison, err := compareVersions(runtime.CurrentVersion, archived.Runtime.ToVersion)
	if err == nil && comparison >= 0 {
		return
	}
	runtime.Status = StatusFailed
	runtime.RestoredVersion = strings.TrimSpace(archived.Runtime.FromVersion)
	runtime.DaemonRestarted = archived.Runtime.DaemonRestarted
	runtime.LastError = strings.TrimSpace(archived.LastError)
	if runtime.LastError == "" {
		runtime.LastError = "The runtime update rolled back."
	}
	runtime.Message = "The runtime update failed and the previous version was restored."
}

func applyArchivedAppFailure(app *AppTrackState, archived *Operation, forceRefresh bool) {
	if forceRefresh || app == nil || archivedAppFailureCount(app.CurrentVersion, archived) == 0 {
		return
	}
	if comparison, err := compareVersions(app.LatestVersion, archived.App.ToVersion); err == nil && comparison > 0 {
		return
	}
	app.Status = StatusFailed
	app.LatestVersion = archived.App.ToVersion
	app.AttemptID = archived.App.AttemptID
	app.LastError = strings.TrimSpace(archived.LastError)
	if app.LastError == "" {
		app.LastError = "The previous app install did not complete."
	}
	app.Message = "Automatic app update checks are paused after the previous install failed. Retry manually."
}

// Snapshot preserves a usable runtime projection when the app state cannot be read.
func (m *Manager) Snapshot(ctx context.Context) (MultiState, error) {
	state, _, err := m.CheckAll(ctx, CheckOptions{AllowCachedOnFailure: true, MinimumRefreshInterval: time.Minute})
	if err != nil && strings.TrimSpace(state.Runtime.Message) == "" &&
		strings.TrimSpace(state.Runtime.LastError) == "" {
		return MultiState{}, err
	}
	return state, nil
}

// Refresh checks upstream at most once a minute across Settings clients.
// The shared check survives a disconnected client and completes within defaultHTTPTimeout.
func (m *Manager) Refresh(ctx context.Context) (MultiState, error) {
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultHTTPTimeout)
	defer cancel()
	if _, _, err := m.Check(refreshCtx, CheckOptions{
		ForceRefresh: true, AllowCachedOnFailure: true, MinimumRefreshInterval: time.Minute,
	}); err != nil {
		return MultiState{}, err
	}
	return m.Snapshot(refreshCtx)
}

// OperationStore exposes the single journal authority to composition roots.
func (m *Manager) OperationStore() *OperationStore { return m.operationStore }

// AppRunning reads only local desktop state; it never refreshes release metadata.
func (m *Manager) AppRunning() (bool, error) {
	app, err := m.readAppTrack("")
	return app != nil && app.Running, err
}

func (m *Manager) readAppTrack(installMethod string) (*AppTrackState, error) {
	appStatePath := firstPath(
		m.homePaths.AppStateFile,
		filepath.Join(m.homePaths.HomeDir, compozyconfig.AppStateFileName),
	)
	data, err := os.ReadFile(appStatePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if installMethod != string(InstallMethodDesktopApp) {
				return nil, nil
			}
			return composeAppTrack(m.currentVersion, false, nil), nil
		}
		return nil, fmt.Errorf("update: read desktop app state: %w", err)
	}
	var snapshot appStateSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("update: decode desktop app state: %w", err)
	}
	if snapshot.SchemaVersion != appstatecontract.SchemaVersion {
		return nil, fmt.Errorf("update: unsupported desktop app state schema version %d", snapshot.SchemaVersion)
	}
	running, err := procutil.MatchesProcessIdentity(snapshot.PID, snapshot.StartedAt, snapshot.ProcessToken)
	if err != nil {
		return nil, err
	}
	running = running && snapshot.PID > 0 && procutil.Alive(snapshot.PID)
	app := composeAppTrack(snapshot.AppVersion, running, nil)
	app.PackageType = normalizePackageType(snapshot.PackageType)
	return app, nil
}

// uncheckedApp keeps a failed app check distinct from an absent app. It does not change the aggregate status.
func uncheckedApp(app *AppTrackState, cause error) *AppTrackState {
	state := &AppTrackState{
		Status: StatusUnsupported, LastError: cause.Error(),
		Message: "The app update check did not complete. Check for updates again.",
	}
	if app != nil {
		state.CurrentVersion = app.CurrentVersion
		state.Running = app.Running
		state.PackageType = app.PackageType
	}
	return state
}

func composeAppTrack(currentVersion string, running bool, release *Release) *AppTrackState {
	state := &AppTrackState{
		Status: StatusUpToDate, Running: running, CurrentVersion: strings.TrimSpace(currentVersion),
		Message: "CompozyOS app is up to date.",
	}
	if release == nil {
		return state
	}
	state.LatestVersion = strings.TrimSpace(release.Version)
	state.ReleaseURL = strings.TrimSpace(release.ReleaseURL)
	comparison, err := compareVersions(state.CurrentVersion, state.LatestVersion)
	if err != nil {
		state.Status = StatusUnsupported
		state.LastError = err.Error()
		state.Message = "The installed app version cannot be compared with the release."
		return state
	}
	if comparison < 0 {
		state.Status = StatusAvailable
		state.Message = "CompozyOS app " + state.LatestVersion + " is available."
	}
	return state
}
