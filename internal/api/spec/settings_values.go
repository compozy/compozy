package spec

import (
	"github.com/compozy/compozy/internal/api/contract"

	"github.com/compozy/compozy/internal/resources"
)

func resourceScopeKindValues() []string {
	return []string{
		string(resources.ResourceScopeKindUser),
		string(resources.ResourceScopeKindWorkspace),
	}
}

func settingsScopeValues() []string {
	return []string{
		string(contract.SettingsScopeUser),
		string(contract.SettingsScopeProfile),
		string(contract.SettingsScopeWorkspace),
		string(contract.SettingsScopeAgent),
	}
}

func settingsUserScopeValues() []string {
	return []string{string(contract.SettingsUserScope)}
}

func settingsAgentScopeValues() []string {
	return []string{
		string(contract.SettingsAgentScopeUser),
		string(contract.SettingsAgentScopeAgent),
	}
}

func settingsLayeredScopeValues() []string {
	return []string{
		string(contract.SettingsLayeredScopeUser),
		string(contract.SettingsLayeredScopeProfile),
		string(contract.SettingsLayeredScopeWorkspace),
	}
}

func settingsUserWorkspaceScopeValues() []string {
	return []string{
		string(contract.SettingsWorkspaceScopeUser),
		string(contract.SettingsWorkspaceScopeWorkspace),
	}
}

func settingsSectionValues() []string {
	return []string{
		string(contract.SettingsSectionGeneral),
		string(contract.SettingsSectionPersona),
		string(contract.SettingsSectionRoles),
		string(contract.SettingsSectionSkills),
		string(contract.SettingsSectionAutomation),
		string(contract.SettingsSectionWindowManager),
		string(contract.SettingsSectionCmdPalette),
		string(contract.SettingsSectionAttention),
		string(contract.SettingsSectionShell),
		string(contract.SettingsSectionProviderUsage),
		string(contract.SettingsSectionProviderAdapters),
		string(contract.SettingsSectionAlwaysOn),
		string(contract.SettingsSectionObservability),
		string(contract.SettingsSectionHooksExtensions),
		string(contract.SettingsSectionMarketplace),
	}
}

func settingsApplyTargetValues() []string {
	return []string{
		string(contract.SettingsApplyTargetGeneral),
		string(contract.SettingsApplyTargetPersona),
		string(contract.SettingsApplyTargetRoles),
		string(contract.SettingsApplyTargetSkills),
		string(contract.SettingsApplyTargetAutomation),
		string(contract.SettingsApplyTargetWindowManager),
		string(contract.SettingsApplyTargetCmdPalette),
		string(contract.SettingsApplyTargetAttention),
		string(contract.SettingsApplyTargetShell),
		string(contract.SettingsApplyTargetProviderUsage),
		string(contract.SettingsApplyTargetProviderAdapters),
		string(contract.SettingsApplyTargetAlwaysOn),
		string(contract.SettingsApplyTargetObservability),
		string(contract.SettingsApplyTargetHooksExtensions),
		string(contract.SettingsApplyTargetMarketplace),
		string(contract.SettingsApplyTargetProviders),
		string(contract.SettingsApplyTargetMCPServers),
		string(contract.SettingsApplyTargetHooks),
	}
}

func settingsCollectionValues() []string {
	return []string{
		string(contract.SettingsCollectionProviders),
		string(contract.SettingsCollectionMCPServers),
		string(contract.SettingsCollectionHooks),
	}
}

func settingsWriteTargetValues() []string {
	return []string{
		string(contract.SettingsWriteTargetGlobalConfig),
		string(contract.SettingsWriteTargetProfileConfig),
		string(contract.SettingsWriteTargetWorkspaceConfig),
		string(contract.SettingsWriteTargetGlobalMCPSidecar),
		string(contract.SettingsWriteTargetProfileMCPSidecar),
		string(contract.SettingsWriteTargetWorkspaceMCPSidecar),
		string(contract.SettingsWriteTargetGlobalAgentFile),
		string(contract.SettingsWriteTargetWorkspaceAgentFile),
	}
}

func settingsTargetSelectorValues() []string {
	return []string{
		string(contract.SettingsTargetAuto),
		string(contract.SettingsTargetConfig),
		string(contract.SettingsTargetSidecar),
	}
}

func settingsMutationBehaviorValues() []string {
	return []string{
		string(contract.SettingsMutationBehaviorAppliedNow),
		string(contract.SettingsMutationBehaviorRestartRequired),
		string(contract.SettingsMutationBehaviorActionTrigger),
	}
}

func settingsApplyLifecycleValues() []string {
	return []string{
		string(contract.SettingsApplyLifecycleLive),
		string(contract.SettingsApplyLifecycleLiveAdd),
		string(contract.SettingsApplyLifecycleLiveRemoveIfUnused),
		string(contract.SettingsApplyLifecycleRestartRequired),
		string(contract.SettingsApplyLifecycleSessionRebind),
	}
}

func configApplyStatusValues() []string {
	return []string{
		string(contract.ConfigApplyStatusPendingApply),
		string(contract.ConfigApplyStatusApplied),
		string(contract.ConfigApplyStatusBlocked),
		string(contract.ConfigApplyStatusFailed),
	}
}

func settingsApplyNextActionValues() []string {
	return []string{
		string(contract.SettingsApplyNextActionNone),
		string(contract.SettingsApplyNextActionRestartDaemon),
		string(contract.SettingsApplyNextActionNewSession),
		string(contract.SettingsApplyNextActionRetry),
	}
}

func settingsPermissionModeValues() []string {
	return []string{
		string(contract.SettingsPermissionModeDenyAll),
		string(contract.SettingsPermissionModeApproveReads),
		string(contract.SettingsPermissionModeApproveEdits),
		string(contract.SettingsPermissionModeAuto),
		string(contract.SettingsPermissionModeApproveAll),
	}
}

func settingsSourceKindValues() []string {
	return []string{
		string(contract.SettingsSourceExtension),
		string(contract.SettingsSourceBuiltinProvider),
		string(contract.SettingsSourceGlobalConfig),
		string(contract.SettingsSourceProfileConfig),
		string(contract.SettingsSourceWorkspaceConfig),
		string(contract.SettingsSourceWorkspaceProfileConfig),
		string(contract.SettingsSourceGlobalMCPSidecar),
		string(contract.SettingsSourceProfileMCPSidecar),
		string(contract.SettingsSourceWorkspaceMCPSidecar),
		string(contract.SettingsSourceWorkspaceProfileMCPSidecar),
		string(contract.SettingsSourceGlobalAgentFile),
		string(contract.SettingsSourceWorkspaceAgentFile),
	}
}

func restartOperationStatusValues() []string {
	return []string{
		string(contract.RestartOperationPending),
		string(contract.RestartOperationStopping),
		string(contract.RestartOperationWaitingRelease),
		string(contract.RestartOperationStarting),
		string(contract.RestartOperationReady),
		string(contract.RestartOperationFailed),
	}
}

func settingsStreamTransportValues() []string {
	return []string{
		string(contract.SettingsStreamTransportSSE),
	}
}

func settingsUpdateStatusValues() []string {
	return []string{
		string(contract.SettingsUpdateStatusUpToDate),
		string(contract.SettingsUpdateStatusAvailable),
		string(contract.SettingsUpdateStatusAccepted),
		string(contract.SettingsUpdateStatusApplying),
		string(contract.SettingsUpdateStatusStaged),
		string(contract.SettingsUpdateStatusUpdated),
		string(contract.SettingsUpdateStatusBlocked),
		string(contract.SettingsUpdateStatusUnsupported),
		string(contract.SettingsUpdateStatusFailed),
		string(contract.SettingsUpdateStatusCanceled),
	}
}

func settingsUpdateTargetValues() []string {
	return []string{
		string(contract.SettingsUpdateTargetRuntime),
		string(contract.SettingsUpdateTargetApp),
	}
}

func settingsUpdateApplyStatusValues() []string {
	return []string{
		string(contract.SettingsUpdateApplyAccepted),
		string(contract.SettingsUpdateApplyBlocked),
		string(contract.SettingsUpdateApplyFailed),
	}
}

func settingsUpdatePhaseValues() []string {
	return []string{
		string(contract.SettingsUpdatePhasePending),
		string(contract.SettingsUpdatePhaseDownloading),
		string(contract.SettingsUpdatePhaseVerifying),
		string(contract.SettingsUpdatePhaseSwapping),
		string(contract.SettingsUpdatePhaseRestarting),
		string(contract.SettingsUpdatePhaseHealthChecking),
		string(contract.SettingsUpdatePhaseFinalized),
		string(contract.SettingsUpdatePhaseRolledBack),
		string(contract.SettingsUpdatePhaseFailed),
		string(contract.SettingsUpdatePhaseStaged),
		string(contract.SettingsUpdatePhaseApplying),
		string(contract.SettingsUpdatePhaseInstallerHandoff),
		string(contract.SettingsUpdatePhaseRestarted),
		string(contract.SettingsUpdatePhaseVerified),
	}
}

func settingsUpdateWaitingValues() []string {
	return []string{
		string(contract.SettingsUpdateWaitingNone),
		string(contract.SettingsUpdateWaitingForApp),
	}
}

func settingsUpdateActorValues() []string {
	return []string{
		string(contract.SettingsUpdateActorCLI),
		string(contract.SettingsUpdateActorDaemon),
		string(contract.SettingsUpdateActorWeb),
		string(contract.SettingsUpdateActorShell),
	}
}

func settingsUpdateInstallMethodValues() []string {
	return []string{
		string(contract.SettingsUpdateInstallDirectBinary),
		string(contract.SettingsUpdateInstallHomebrew),
		string(contract.SettingsUpdateInstallNPM),
		string(contract.SettingsUpdateInstallAPT),
		string(contract.SettingsUpdateInstallDNF),
		string(contract.SettingsUpdateInstallRPM),
		string(contract.SettingsUpdateInstallPacman),
		string(contract.SettingsUpdateInstallScoop),
		string(contract.SettingsUpdateInstallGo),
		string(contract.SettingsUpdateInstallDesktopApp),
		string(contract.SettingsUpdateInstallUnknown),
	}
}
