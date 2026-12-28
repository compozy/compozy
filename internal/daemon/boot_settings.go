package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

func (d *Daemon) bootSettings(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil {
		return errors.New("daemon: boot settings state is required")
	}

	surface, err := newSettingsRuntimeSurface(d, state)
	if err != nil {
		return fmt.Errorf("daemon: create settings runtime surface: %w", err)
	}
	refresh := surface.mcpStatusCache.start(ctx)
	state.runtimeWorkers.mcpStatusRefresh = refresh
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, mcpStatusRefreshLabel, refresh) })
	applyRecords := settingsApplyRecords(state.registry)
	scopeRevisions, ok := state.registry.(settingspkg.ShellScopeRevisionStore)
	if !ok {
		return errors.New("daemon: shell scope revision store is required")
	}
	// A registry wrapper that is not a *globaldb.GlobalDB boots without a profile manager;
	// keep the typed-nil pointer out of the interface so settings falls back to the global config.
	service, err := settingspkg.NewService(d.homePaths, settingspkg.Dependencies{
		ProjectConsent:          state,
		WorkspaceResolver:       state.workspaceResolver,
		RuntimeMCPInventory:     state.runtimeMCPInventory,
		ProfileResolver:         state.profiles,
		ActiveProfileResolver:   settingsActiveProfileResolver(state.profiles),
		AttentionWorkspaceMutes: state.registry,
		ShellScopeRevisions:     scopeRevisions,
		GeneralRuntime:          surface,
		SkillsRuntime:           state.skillsRegistry,
		AutomationRuntime:       surface,
		ObservabilityRuntime:    surface,
		Extensions:              surface,
		TransportParity:         surface,
		CmdPalette:              state.cmdPalette,
		MCPAuth:                 surface,
		MCPConsent:              settingsMCPConsent{state: state},
		WorkspaceMCPApprovals:   settingsMCPConsent{state: state},
		MCPRuntime:              surface,
		MCPExtensions:           settingsMCPExtensionDefinitions{state: state},
		MCPExtensionManagement:  settingsMCPExtensionDefinitions{state: state, auth: surface},
		MCPDefinitionRetirer:    state.mcpToolProvider,
		ModelCatalog:            state.modelCatalog,
		ProviderAuthVerdicts:    d.providerAuthVerdicts,
		RuntimeApplier: daemonSettingsRuntimeApplier{
			daemon: d,
			state:  state,
		},
		ProviderSecrets:        settingsProviderVaultDependency(state.providerVault),
		EventSummaries:         state.registry,
		ApplyRecords:           applyRecords,
		BootProfile:            bootProfileStateForSettings(state),
		RestartActionAvailable: true,
		LogTailAvailable:       strings.TrimSpace(d.homePaths.LogFile) != "",
	})
	if err != nil {
		return fmt.Errorf("daemon: create settings service: %w", err)
	}
	if applyRecords != nil {
		// The boot reconciles through the boot path: an unresolved profile layer must not
		// stop the daemon, because the operator's only recovery needs it running.
		if _, err := service.BootReload(settingspkg.WithMutationSource(ctx, "boot")); err != nil {
			return fmt.Errorf("daemon: reconcile desired config with active generation: %w", err)
		}
	}

	updateManager, err := newSettingsUpdateManager(d, state.logger)
	if err != nil {
		return fmt.Errorf("daemon: create settings update manager: %w", err)
	}
	if err := updateManager.PrimeInstallDetection(ctx); err != nil {
		return fmt.Errorf("daemon: detect settings update install method: %w", err)
	}

	if extensions, ok := state.deps.Extensions.(*daemonExtensionService); ok && extensions.mcpDetails != nil {
		extensions.mcpDetails.auth = surface
	}
	state.deps.Settings = service
	state.deps.SettingsRestart = settingsRestartController{daemon: d}
	state.deps.SettingsUpdate = newSettingsUpdateController(d, updateManager)
	state.updateManager = updateManager
	surface.startMCPAuthRenewal(ctx, d.readyCh, cleanup)
	return nil
}

// settingsActiveProfileResolver keeps a typed-nil profile manager out of the settings
// dependency so the active config stays global-only when boot skipped the profile manager.
func settingsActiveProfileResolver(profiles *profilepkg.Manager) settingspkg.ActiveProfileResolver {
	if profiles == nil {
		return nil
	}
	return profiles
}

// bootProfileStateForSettings carries the config the boot actually applied and the fallback
// decision into settings initialization, so BootReload preserves the boot snapshot when the
// unresolved profile layer fell back to the global config.
func bootProfileStateForSettings(state *bootState) *settingspkg.BootProfileState {
	if state == nil {
		return nil
	}
	return &settingspkg.BootProfileState{
		Global:   compozyconfig.CloneConfig(&state.profileFreeCfg),
		Config:   compozyconfig.CloneConfig(&state.cfg),
		Fallback: state.profileLayerFallback,
	}
}

func settingsApplyRecords(registry Registry) settingspkg.ApplyRecordStore {
	dbSource, ok := registry.(settingspkg.ApplyRecordDBSource)
	if !ok {
		return nil
	}
	return settingspkg.NewConfigApplyRecordRepository(
		dbSource.DB(),
		time.Now,
		settingspkg.WithConfigApplyReadDB(dbSource.ReadDB()),
	)
}
