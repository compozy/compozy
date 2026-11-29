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
}

// CheckAll computes both installed tracks and the live operation from one release lookup.
func (m *Manager) CheckAll(ctx context.Context, opts CheckOptions) (MultiState, *Release, error) {
	operation, err := m.operationStore.Read(ctx)
	if err != nil {
		return MultiState{}, nil, err
	}
	blocked, err := m.operationStore.BlocksManualDaemonRestart(operation)
	if err != nil {
		return MultiState{}, nil, err
	}
	if operation != nil && !blocked {
		// The durable holder stays available for recovery and executor fencing.
		operation.Holder = nil
	}
	runtimeState, release, checkErr := m.Check(ctx, opts)
	if checkErr != nil && strings.TrimSpace(runtimeState.Message) == "" &&
		strings.TrimSpace(runtimeState.LastError) == "" {
		return MultiState{}, nil, checkErr
	}
	appRelease := release
	if release != nil && m.runtimeOS == runtimeOSWindows {
		if _, err := m.resolveAppReleaseAsset(ctx, release); err != nil {
			appRelease = nil
		}
	}
	app, err := m.readAppTrack(appRelease, runtimeState.InstallMethod)
	if err != nil {
		return MultiState{}, release, err
	}
	archivedRuntime, err := m.operationStore.LatestArchivedRuntime(ctx)
	if err != nil {
		return MultiState{}, release, err
	}
	applyArchivedRuntimeOutcome(&runtimeState, archivedRuntime)
	archivedApp, err := m.operationStore.LatestArchivedApp(ctx)
	if err != nil {
		return MultiState{}, release, err
	}
	if appRelease == release {
		applyArchivedAppFailure(app, archivedApp, opts.ForceRefresh)
	}
	return ProjectMultiState(runtimeState, app, operation), release, checkErr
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

// Snapshot returns the cached live projection, tolerating a recorded upstream refresh error.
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
	app, err := m.readAppTrack(nil, "")
	return app != nil && app.Running, err
}

func (m *Manager) readAppTrack(release *Release, installMethod string) (*AppTrackState, error) {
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
			return composeAppTrack(m.currentVersion, false, release), nil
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
	return composeAppTrack(snapshot.AppVersion, running, release), nil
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
