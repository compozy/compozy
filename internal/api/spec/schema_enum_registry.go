package spec

import (
	"reflect"

	"github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/importer"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/modelcatalog"

	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/windowmanager"
)

const (
	specWaitingKey = "waiting"
	specRunningKey = "running"
	specDismissKey = "dismiss"
	specFailedKey  = "failed"
	specStoppedKey = "stopped"
	specNoneKey    = "none"
	specPendingKey = "pending"
	specUnknownKey = "unknown"
)

var browserRuntimeReasons = []string{
	"requested", "remote", "unattended", "visible_desktop",
	"desktop_unavailable", "attach_failed", "profile_lease", "runtime_switch",
}

var browserDownloadStates = []string{"ready"}

var schemaEnumValues = withSettingsWindowManagerSchemaEnumValues(
	withGoalSchemaEnumValues(map[reflect.Type][]string{
		reflect.TypeFor[browser.ActorKind](): {
			string(browser.ActorAgent), string(browser.ActorHuman), string(browser.ActorExtension),
			string(browser.ActorApp), string(browser.ActorSystem),
		},
		reflect.TypeFor[extensionprotocol.PanelPresentation](): extensionprotocol.PanelPresentationValues(),
		reflect.TypeFor[browser.TabState](): {
			"ready",
			"attaching",
			"switching",
			"closing",
			"dormant",
			"closed",
		},
		reflect.TypeFor[browser.ActionOutcome](): {
			"ok",
			specFailedKey,
			"interrupted",
			"applied_unrecorded",
		},
		reflect.TypeFor[browser.CloseReason](): {
			string(browser.CloseByUser), string(browser.CloseByAgent), string(browser.CloseByPage),
			string(browser.CloseBlocked), string(browser.CloseIdle),
			string(browser.CloseLoopCanceled), string(browser.CloseLoopEnded), string(browser.CloseProfileCleared),
			string(browser.CloseRuntimeSwitch), string(browser.CloseCrashed),
			string(browser.CloseSessionArchived), string(browser.CloseSessionDeleted),
		},
		reflect.TypeFor[browser.LoginImportAvailability](): {
			string(browser.LoginImportAvailable), string(browser.LoginImportImported),
			string(browser.LoginImportUnavailable),
		},
		reflect.TypeFor[browser.LoginCompletedBy](): {
			string(browser.LoginCompletedByOperator), string(browser.LoginCompletedByImport),
		},
		reflect.TypeFor[importer.State]():                importer.StateValues(),
		reflect.TypeFor[importer.OperationResult]():      importer.OperationResultValues(),
		reflect.TypeFor[browserdata.LoginPausedReason](): importer.PausedReasonValues(),
		reflect.TypeFor[browserdata.LoginRuntime](): {
			string(browserdata.LoginRuntimeDesktop), string(browserdata.LoginRuntimeHeadless),
		},
		reflect.TypeFor[agentinstance.ProposalDispositionState](): {"dismissed", "snoozed"},
		reflect.TypeFor[contract.AutoAcceptStatus](): {
			"picked",
			"limit",
			"queue_full",
			"unapproved",
			"no_main",
			"inactive",
			"none",
		},
		reflect.TypeFor[contract.SessionSearchIndexState]():   contract.SessionSearchIndexStateValues(),
		reflect.TypeFor[contract.SessionSearchFilterStatus](): contract.SessionSearchFilterStatusValues(),
		reflect.TypeFor[contract.SessionSearchAuthor]():       contract.SessionSearchAuthorValues(),
		reflect.TypeFor[contract.SessionSearchTargetKind]():   contract.SessionSearchTargetKindValues(),
		reflect.TypeFor[contract.SessionSearchTargetAction](): contract.SessionSearchTargetActionValues(),
		reflect.TypeFor[contract.SessionProcessAttribution](): {"env", "lineage"},
		reflect.TypeFor[contract.SessionProcessPolicy]():      {"keep", "terminate"},
		reflect.TypeFor[contract.SessionProcessKind]():        {"background", "tool", "terminal"},
		reflect.TypeFor[contract.SessionProcessOutcome](): {
			"terminated", "already_exited", "identity_mismatch", specFailedKey, "unproven",
		},
		reflect.TypeFor[session.Badge](): {
			specRunningKey,
			"idle",
			"unhealthy",
			"hung",
			"waiting-for-auth",
			"waiting-for-input",
			"done",
			specStoppedKey,
			specFailedKey,
			specUnknownKey,
			"needs-attention",
			specWaitingKey,
		},
		reflect.TypeFor[contract.SubagentChildActivity](): store.SubagentChildActivityValues(),
		reflect.TypeFor[session.BoardColumn](): {
			"needs_you",
			"working",
			specWaitingKey,
			"in_review",
			"done",
		},
		reflect.TypeFor[session.WaitingOn]():        {"sessions", "monitor", "provider_quota"},
		reflect.TypeFor[session.PullRequestState](): {"open", "closed", "merged"},
		reflect.TypeFor[session.ChecksState](): {
			"passing",
			"failing",
			specPendingKey,
			specNoneKey,
			specUnknownKey,
		},
		reflect.TypeFor[session.ReviewDecision](): {
			"approved", "changes_requested", "review_required", specNoneKey, specUnknownKey,
		},
		reflect.TypeFor[session.Mergeable]():                       {"mergeable", "conflicting", specUnknownKey},
		reflect.TypeFor[contract.SessionPullRequestLookupCause]():  extensioncontract.SessionPullRequestLookupCauses(),
		reflect.TypeFor[session.LookupState]():                     {"ok", specPendingKey, "error", "incomplete"},
		reflect.TypeFor[session.WorkSignalKind]():                  session.WorkSignalKindValues(),
		reflect.TypeFor[transcript.TraceStatus]():                  transcript.TraceStatusValues(),
		reflect.TypeFor[contract.SessionInputStatus]():             contract.SessionInputStatusValues(),
		reflect.TypeFor[contract.SessionFileKind]():                contract.SessionFileKindValues(),
		reflect.TypeFor[contract.SessionMentionKind]():             contract.SessionMentionKindValues(),
		reflect.TypeFor[config.SteerCapability]():                  config.SteerCapabilityValues(),
		reflect.TypeFor[session.Disposition]():                     session.DispositionValues(),
		reflect.TypeFor[store.SteerDeliveryMode]():                 store.SteerDeliveryModeValues(),
		reflect.TypeFor[store.LineageKind]():                       store.LineageKindValues(),
		reflect.TypeFor[store.SessionRuntimeRecoveryReason]():      store.SessionRuntimeRecoveryReasonValues(),
		reflect.TypeFor[contract.TerminalMode]():                   contract.TerminalModeValues(),
		reflect.TypeFor[contract.TerminalActorKind]():              contract.TerminalActorKindValues(),
		reflect.TypeFor[contract.TerminalSignal]():                 contract.TerminalSignalValues(),
		reflect.TypeFor[contract.TerminalActivityState]():          contract.TerminalActivityStateValues(),
		reflect.TypeFor[contract.TerminalActivityReason]():         contract.TerminalActivityReasonValues(),
		reflect.TypeFor[contract.TerminalState]():                  contract.TerminalStateValues(),
		reflect.TypeFor[contract.TerminalExitCause]():              contract.TerminalExitCauseValues(),
		reflect.TypeFor[contract.TerminalCommandDetection]():       contract.TerminalCommandDetectionValues(),
		reflect.TypeFor[contract.TerminalCommandApproval]():        contract.TerminalCommandApprovalValues(),
		reflect.TypeFor[contract.TerminalAttachMode]():             contract.TerminalAttachModeValues(),
		reflect.TypeFor[contract.TerminalRecordingAction]():        contract.TerminalRecordingActionValues(),
		reflect.TypeFor[contract.TerminalRecordingState]():         contract.TerminalRecordingStateValues(),
		reflect.TypeFor[contract.TerminalInputRejectOutcome]():     contract.TerminalInputRejectOutcomeValues(),
		reflect.TypeFor[contract.TerminalInputResolutionOutcome](): contract.TerminalInputResolutionOutcomeValues(),
		reflect.TypeFor[contract.TerminalInputSource]():            contract.TerminalInputSourceValues(),
		reflect.TypeFor[contract.TerminalErrorCode]():              contract.TerminalErrorCodeValues(),
		reflect.TypeFor[contract.ExtensionComponentStatus]():       contract.ExtensionComponentStatusValues(),
		reflect.TypeFor[contract.IssueSeverity]():                  contract.IssueSeverityValues(),
		reflect.TypeFor[contract.DrainState]():                     drainStateValues(),
		reflect.TypeFor[contract.SettingsShellSessionSort]():       settingsShellSessionSortValues(),
		reflect.TypeFor[contract.SettingsShellSessionGroupBy]():    {specNoneKey, "project", "profile"},
		reflect.TypeFor[contract.SettingsShellSessionComputers]():  settingsShellSessionComputersValues(),
		reflect.TypeFor[contract.SettingsShellSessionAlwaysOn]():   settingsShellSessionAlwaysOnValues(),
		reflect.TypeFor[contract.SessionCatalogInstanceThreads]():  contract.SessionCatalogInstanceThreadsValues(),
		reflect.TypeFor[contract.SettingsShellSessionScope]():      settingsShellSessionScopeValues(),
		reflect.TypeFor[contract.SettingsShellTextSize]():          settingsShellTextSizeValues(),
		reflect.TypeFor[contract.SettingsShellLetterSpacing]():     settingsShellLetterSpacingValues(),
		reflect.TypeFor[automationpkg.Scope]():                     automationScopeValues(),
		reflect.TypeFor[automationpkg.JobSource]():                 automationSourceValues(),
		reflect.TypeFor[automationpkg.ScheduleMode]():              automationScheduleModeValues(),
		reflect.TypeFor[automationpkg.SchedulerCatchUpPolicy]():    automationSchedulerCatchUpPolicyValues(),
		reflect.TypeFor[automationpkg.RetryStrategy]():             automationRetryStrategyValues(),
		reflect.TypeFor[automationpkg.RunStatus]():                 automationRunStatusValues(),
		reflect.TypeFor[actor.Kind]():                              actorKindValues(),
		reflect.TypeFor[actor.OriginKind]():                        actorOriginKindValues(),
		reflect.TypeFor[execution.Kind]():                          loopExecutionKindValues(),
		reflect.TypeFor[execution.Status]():                        loopExecutionStatusValues(),
		reflect.TypeFor[contract.AgentCreateScope]():               agentCreateScopeValues(),
		reflect.TypeFor[contract.AgentOrigin]():                    agentOriginValues(),
		reflect.TypeFor[contract.RoleResolutionMode]():             roleResolutionModeValues(),
		reflect.TypeFor[contract.LoopSource]():                     loopSourceValues(),
		reflect.TypeFor[contract.LoopRunStatus]():                  loopRunStatusValues(),
		reflect.TypeFor[contract.LoopCompletionState]():            contract.LoopCompletionStateValues(),
		reflect.TypeFor[contract.LoopRunTransitionCause]():         contract.LoopRunTransitionCauseValues(),
		reflect.TypeFor[contract.LoopRunEventKind]():               loopRunEventKindValues(),
		reflect.TypeFor[contract.LoopNodeInventoryState]():         contract.LoopNodeInventoryStateValues(),
		reflect.TypeFor[contract.LoopGenerationOrigin]():           contract.LoopGenerationOriginValues(),
		reflect.TypeFor[contract.LoopGateVerdictOutcome]():         contract.LoopGateVerdictOutcomeValues(),
		reflect.TypeFor[contract.LoopMetricDirection]():            contract.LoopMetricDirectionValues(),
		reflect.TypeFor[contract.LoopWatchEventKind]():             contract.LoopWatchEventKindValues(),
		reflect.TypeFor[contract.LoopNodeClass]():                  loopNodeClassValues(),
		reflect.TypeFor[contract.LoopReattemptStrategy]():          loopReattemptStrategyValues(),
		reflect.TypeFor[contract.LoopBudgetExceeded]():             loopBudgetExceededValues(),
		reflect.TypeFor[dsl.BudgetExceeded]():                      loopBudgetExceededValues(),
		reflect.TypeFor[dsl.MetricDirection](): {
			string(dsl.MetricMaximize),
			string(dsl.MetricMinimize),
		},
		reflect.TypeFor[contract.LoopEnvironmentMode]():              loopEnvironmentModeValues(),
		reflect.TypeFor[contract.LoopGateDecision]():                 loopGateDecisionValues(),
		reflect.TypeFor[contract.LoopLintSeverity]():                 loopLintSeverityValues(),
		reflect.TypeFor[dsl.InputType]():                             contract.LoopInputTypeValues(),
		reflect.TypeFor[dsl.InputRefKind]():                          contract.LoopInputRefKindValues(),
		reflect.TypeFor[dsl.EntityKind]():                            contract.LoopEntityKindValues(),
		reflect.TypeFor[contract.AuthoredValidationStatus]():         contract.AuthoredValidationStatusValues(),
		reflect.TypeFor[contract.AuthoredDiagnosticSeverity]():       contract.AuthoredDiagnosticSeverityValues(),
		reflect.TypeFor[contract.AgentSoulRevisionAction]():          contract.AgentSoulRevisionActionValues(),
		reflect.TypeFor[contract.HeartbeatRevisionOperation]():       contract.HeartbeatRevisionOperationValues(),
		reflect.TypeFor[contract.HeartbeatActorKind]():               contract.HeartbeatActorKindValues(),
		reflect.TypeFor[contract.SessionHealthState]():               contract.SessionHealthStateValues(),
		reflect.TypeFor[contract.SessionHealthStatus]():              contract.SessionHealthStatusValues(),
		reflect.TypeFor[contract.SessionHealthIneligibilityReason](): contract.SessionHealthIneligibilityReasonValues(),
		reflect.TypeFor[contract.HeartbeatWakeSource]():              contract.HeartbeatWakeSourceValues(),
		reflect.TypeFor[contract.HeartbeatWakeResult]():              contract.HeartbeatWakeResultValues(),
		reflect.TypeFor[contract.HeartbeatWakeReason]():              contract.HeartbeatWakeReasonValues(),
		reflect.TypeFor[contract.WindowManagerErrorCode]():           contract.WindowManagerErrorCodeValues(),
		reflect.TypeFor[contract.WindowManagerCommandID]():           contract.WindowManagerCommandIDValues(),
		reflect.TypeFor[windowmanager.NodeKind](): {
			string(windowmanager.NodeKindLeaf),
			string(windowmanager.NodeKindSplit),
		},
		reflect.TypeFor[windowmanager.Axis](): {
			string(windowmanager.AxisHorizontal),
			string(windowmanager.AxisVertical),
		},
		reflect.TypeFor[windowmanager.NavigateMode](): {
			"replace",
			string(windowmanager.NavigatePush),
			string(windowmanager.NavigatePop),
		},
		reflect.TypeFor[windowmanager.CloseScope](): {
			"tab",
			string(windowmanager.CloseScopeGroup),
			string(windowmanager.CloseScopeOthers),
			string(windowmanager.CloseScopeRight),
			string(windowmanager.CloseScopeLeft),
			string(windowmanager.CloseScopeAll),
		},
		reflect.TypeFor[windowmanager.FocusDirection](): {
			string(windowmanager.FocusLeft),
			string(windowmanager.FocusRight),
			string(windowmanager.FocusUp),
			string(windowmanager.FocusDown),
		},
		reflect.TypeFor[windowmanager.DropPlacement](): {
			string(windowmanager.DropTab),
			string(windowmanager.DropBefore),
			string(windowmanager.DropAfter),
			string(windowmanager.DropLeft),
			string(windowmanager.DropRight),
			string(windowmanager.DropTop),
			string(windowmanager.DropBottom),
			string(windowmanager.DropCenter),
		},
		reflect.TypeFor[windowmanager.Arrangement](): {
			string(windowmanager.ArrangementHorizontal),
			string(windowmanager.ArrangementVertical),
			string(windowmanager.ArrangementGrid),
			string(windowmanager.ArrangementMainStack),
		},
		reflect.TypeFor[contract.SkillDiagnosticState]():       skillDiagnosticStateValues(),
		reflect.TypeFor[contract.SkillActivationReasonCode]():  skillActivationReasonCodeValues(),
		reflect.TypeFor[contract.SkillVerificationStatus]():    skillVerificationStatusValues(),
		reflect.TypeFor[contract.SkillExposureStatus]():        skillExposureStatusValues(),
		reflect.TypeFor[hooks.HookEvent]():                     hookEventValues(),
		reflect.TypeFor[hooks.HookEventFamily]():               hookEventFamilyValues(),
		reflect.TypeFor[hooks.HookMode]():                      hookModeValues(),
		reflect.TypeFor[hooks.HookRunOutcome]():                hookOutcomeValues(),
		reflect.TypeFor[hooks.HookSkillSource]():               hookSkillSourceValues(),
		reflect.TypeFor[hooks.HookExecutorKind]():              hookExecutorKindValues(),
		reflect.TypeFor[hooks.HookSource]():                    hookSourceValues(),
		reflect.TypeFor[contract.SettingsScopeKind]():          settingsScopeValues(),
		reflect.TypeFor[contract.SettingsUserScopeKind]():      settingsUserScopeValues(),
		reflect.TypeFor[contract.SettingsAgentScopeKind]():     settingsAgentScopeValues(),
		reflect.TypeFor[contract.SettingsLayeredScopeKind]():   settingsLayeredScopeValues(),
		reflect.TypeFor[contract.SettingsWorkspaceScopeKind](): settingsUserWorkspaceScopeValues(),
		reflect.TypeFor[contract.SettingsSectionName]():        settingsSectionValues(),
		reflect.TypeFor[contract.SettingsApplyTargetName]():    settingsApplyTargetValues(),
		reflect.TypeFor[contract.SettingsCollectionName]():     settingsCollectionValues(),
		reflect.TypeFor[contract.SettingsWriteTargetKind]():    settingsWriteTargetValues(),
		reflect.TypeFor[contract.SettingsTargetSelector]():     settingsTargetSelectorValues(),
		reflect.TypeFor[contract.SettingsMutationBehavior]():   settingsMutationBehaviorValues(),
		reflect.TypeFor[contract.SettingsApplyLifecycle]():     settingsApplyLifecycleValues(),
		reflect.TypeFor[contract.ConfigApplyStatus]():          configApplyStatusValues(),
		reflect.TypeFor[contract.SettingsApplyNextAction]():    settingsApplyNextActionValues(),
		reflect.TypeFor[contract.SettingsPermissionMode]():     settingsPermissionModeValues(),
		reflect.TypeFor[contract.SettingsSourceKind]():         settingsSourceKindValues(),
		reflect.TypeFor[contract.RestartOperationStatus]():     restartOperationStatusValues(),
		reflect.TypeFor[contract.ScheduledRestartAction]():     {"restart", "update"},
		reflect.TypeFor[contract.RestartAnswer]():              {"restart_now", "keep_waiting", "cancel"},
		reflect.TypeFor[contract.RestartWaitReason](): {
			"running_turn",
			"running_subagent",
			"loop_claim",
			"queued_input",
			"automation_run",
			"continuation",
			"terminal_typing",
			"drain_active",
		},
		reflect.TypeFor[contract.RestartKind](): {"planned", "system", "crash", "operator_stop"},
		reflect.TypeFor[contract.RestartItemKind](): {
			"turn",
			"terminal",
			"question",
			"permission",
			"monitor",
			"process",
		},
		reflect.TypeFor[contract.RestartOutcome](): {
			"continued",
			"relaunched",
			"reopened",
			"ended",
			"needs_you",
			"pending",
		},
		reflect.TypeFor[contract.RestartContinueStatus](): {"continuing", "refused", "stale"},
		reflect.TypeFor[contract.RestartImpactEffect]():   {"continues", "reopens", "comes_back", "ends"},
		reflect.TypeFor[contract.ScheduledRestartState](): {
			specWaitingKey,
			"asking",
			"applying",
			"applied",
			"failed",
			"canceled",
			"superseded",
		},
		reflect.TypeFor[contract.RestartProgressPhase]():        {string(contract.RestartProgressMigrating)},
		reflect.TypeFor[contract.SettingsStreamTransport]():     settingsStreamTransportValues(),
		reflect.TypeFor[contract.SettingsUpdateStatusKind]():    settingsUpdateStatusValues(),
		reflect.TypeFor[contract.SettingsUpdateTarget]():        settingsUpdateTargetValues(),
		reflect.TypeFor[contract.SettingsUpdateApplyStatus]():   settingsUpdateApplyStatusValues(),
		reflect.TypeFor[contract.SettingsUpdatePhase]():         settingsUpdatePhaseValues(),
		reflect.TypeFor[contract.SettingsUpdateWaitingState]():  settingsUpdateWaitingValues(),
		reflect.TypeFor[contract.SettingsUpdateActor]():         settingsUpdateActorValues(),
		reflect.TypeFor[contract.SettingsUpdateInstallMethod](): settingsUpdateInstallMethodValues(),
		reflect.TypeFor[contract.ProviderLoginSource](): {
			string(contract.ProviderLoginSourceAuthLoginCommand),
			string(contract.ProviderLoginSourceAuthACPMethod),
		},
		reflect.TypeFor[contract.ProviderLoginPresence](): {
			string(contract.ProviderLoginPresencePresent),
			string(contract.ProviderLoginPresenceMissing),
			string(contract.ProviderLoginPresenceUnknown),
		},
		reflect.TypeFor[contract.ProviderRecommendedAction](): {
			string(contract.ProviderRecommendedActionInstallCLI),
			string(contract.ProviderRecommendedActionLogin),
			string(contract.ProviderRecommendedActionBindSecret),
			string(contract.ProviderRecommendedActionRetry),
			string(contract.ProviderRecommendedActionInspect),
			string(contract.ProviderRecommendedActionNoRetry),
		},
		reflect.TypeFor[contract.ProviderRuntimeStrategy](): {
			string(contract.ProviderRuntimeStrategySessionConfig),
			string(contract.ProviderRuntimeStrategyLaunchArg),
			string(contract.ProviderRuntimeStrategyProviderManaged),
		},
		reflect.TypeFor[contract.ProviderAdapterState](): {
			string(contract.ProviderAdapterStateNotInstalled),
			string(contract.ProviderAdapterStateCurrent),
			string(contract.ProviderAdapterStateUpdateAvailable),
			string(contract.ProviderAdapterStateInstalling),
			string(contract.ProviderAdapterStateFailed),
			string(contract.ProviderAdapterStateBlocked),
		},
		reflect.TypeFor[contract.ProviderRuntimeLiveApply](): {
			string(contract.ProviderRuntimeLiveApplyNextStep),
			string(contract.ProviderRuntimeLiveApplyNextTurn),
		},
		reflect.TypeFor[contract.SettingsMCPAuthBeginMode](): {
			string(contract.SettingsMCPAuthBeginModeAutomatic),
			string(contract.SettingsMCPAuthBeginModeManual),
		},
		reflect.TypeFor[resources.ResourceScopeKind]():  resourceScopeKindValues(),
		reflect.TypeFor[modelcatalog.ReasoningSource](): modelcatalog.ReasoningSourceValues(),
		reflect.TypeFor[speedpkg.Speed]():               speedpkg.Values(),
		reflect.TypeFor[speedpkg.ResolutionStatus]():    speedpkg.ResolutionStatusValues(),
		reflect.TypeFor[speedpkg.ResolutionReason]():    speedpkg.ResolutionReasonValues(),
		reflect.TypeFor[contract.SessionContextState](): {
			string(contract.SessionContextStateReported), string(contract.SessionContextStateEstimatedSize),
			string(contract.SessionContextStateUnknown), string(contract.SessionContextStateUnavailable),
		},
		reflect.TypeFor[modelcatalog.CostStatus]():            modelcatalog.CostStatusValues(),
		reflect.TypeFor[modelcatalog.CostSource]():            modelcatalog.CostSourceValues(),
		reflect.TypeFor[session.Type]():                       sessionTypeValues(),
		reflect.TypeFor[session.State]():                      sessionStateValues(),
		reflect.TypeFor[store.StopReason]():                   stopReasonValues(),
		reflect.TypeFor[tools.ToolSource]():                   toolSourceValues(),
		reflect.TypeFor[tools.BackendKind]():                  toolBackendKindValues(),
		reflect.TypeFor[tools.Visibility]():                   toolVisibilityValues(),
		reflect.TypeFor[tools.RiskClass]():                    toolRiskClassValues(),
		reflect.TypeFor[tools.ReasonCode]():                   toolReasonCodeValues(),
		reflect.TypeFor[tools.ErrorCode]():                    toolErrorCodeValues(),
		reflect.TypeFor[tools.ToolCallEventKind]():            toolCallEventKindValues(),
		reflect.TypeFor[tools.ApprovalGrantDecision]():        toolApprovalGrantDecisionValues(),
		reflect.TypeFor[tools.ApprovalGrantManagementScope](): toolApprovalGrantManagementScopeValues(),
		reflect.TypeFor[extensionprotocol.HostAPIMethod]():    hostAPIMethodValues(),
	}),
)

func roleResolutionModeValues() []string {
	return []string{
		string(contract.RoleResolutionModeBuiltin),
		string(contract.RoleResolutionModeCatalog),
		string(contract.RoleResolutionModeInherit),
	}
}

func drainStateValues() []string {
	return []string{string(contract.DrainStateActive), string(contract.DrainStateDraining)}
}

func toolApprovalGrantDecisionValues() []string {
	return []string{string(tools.ApprovalGrantAllow), string(tools.ApprovalGrantReject)}
}

func toolApprovalGrantManagementScopeValues() []string {
	return []string{string(tools.ApprovalGrantScopeAgent), string(tools.ApprovalGrantScopeTool)}
}
