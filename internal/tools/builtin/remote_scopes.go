package builtin

import (
	"strings"

	"github.com/compozy/compozy/internal/remoteproto"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// RemoteToolScope identifies the required device scope. The handler still checks the caller's authority.
func RemoteToolScope(id string) (remoteproto.Scope, bool) {
	toolID := toolspkg.ToolID(strings.TrimSpace(id))
	if remoteSessionTool(toolID) {
		return remoteproto.ScopeSessions, true
	}
	switch toolID {
	case toolspkg.ToolIDBrowserStatus,
		toolspkg.ToolIDBrowserList,
		toolspkg.ToolIDBrowserGet,
		toolspkg.ToolIDBrowserSnapshot,
		toolspkg.ToolIDBrowserWait,
		toolspkg.ToolIDBrowserLogs,
		toolspkg.ToolIDBrowserJournal,
		toolspkg.ToolIDBrowserProfiles:
		return remoteproto.ScopeBrowserR, true
	case toolspkg.ToolIDBrowserOpen,
		toolspkg.ToolIDBrowserClose,
		toolspkg.ToolIDBrowserReopen,
		toolspkg.ToolIDBrowserNavigate,
		toolspkg.ToolIDBrowserControl,
		toolspkg.ToolIDBrowserSaveScreenshot,
		toolspkg.ToolIDBrowserAct,
		toolspkg.ToolIDBrowserEvaluate,
		toolspkg.ToolIDBrowserRequestLogin:
		return remoteproto.ScopeBrowserW, true
	case toolspkg.ToolIDTerminalExec, toolspkg.ToolIDTerminalOpen, toolspkg.ToolIDTerminalRead,
		toolspkg.ToolIDTerminalWrite, toolspkg.ToolIDTerminalSignal, toolspkg.ToolIDTerminalClose,
		toolspkg.ToolIDTerminalWait, toolspkg.ToolIDTerminalList, toolspkg.ToolIDTerminalRequestInput:
		return remoteproto.ScopeTerminal, true
	case toolspkg.ToolIDSessionChanges,
		toolspkg.ToolIDWorktreeList,
		toolspkg.ToolIDWorktreeInspect,
		toolspkg.ToolIDLoopDiff:
		return remoteproto.ScopeFilesR, true
	case toolspkg.ToolIDWorktreeCreate, toolspkg.ToolIDWorktreeRemove, toolspkg.ToolIDSessionCheckpointsRecover:
		return remoteproto.ScopeFilesW, true
	case toolspkg.ToolIDToolList, toolspkg.ToolIDToolSearch, toolspkg.ToolIDToolInfo,
		toolspkg.ToolIDSkillList, toolspkg.ToolIDSkillSearch, toolspkg.ToolIDSkillView,
		toolspkg.ToolIDAgentList, toolspkg.ToolIDAgentCreate, toolspkg.ToolIDAgentDraftInstructions,
		toolspkg.ToolIDWorkspaceArchive, toolspkg.ToolIDWorkspaceUnarchive,
		toolspkg.ToolIDListLogs, toolspkg.ToolIDObserveSearch,
		toolspkg.ToolIDConfigShow, toolspkg.ToolIDConfigList, toolspkg.ToolIDConfigGet,
		toolspkg.ToolIDConfigDiff, toolspkg.ToolIDConfigPath,
		toolspkg.ToolIDHooksList, toolspkg.ToolIDHooksInfo, toolspkg.ToolIDHooksEvents, toolspkg.ToolIDHooksRuns,
		toolspkg.ToolIDHooksCreate, toolspkg.ToolIDHooksUpdate, toolspkg.ToolIDHooksDelete,
		toolspkg.ToolIDHooksEnable, toolspkg.ToolIDHooksDisable,
		toolspkg.ToolIDProviderModelsCurate, toolspkg.ToolIDProviderModelsRefresh,
		toolspkg.ToolIDProviderProxyStatus, toolspkg.ToolIDProviderUsageList, toolspkg.ToolIDProviderUsageRefresh,
		toolspkg.ToolIDProviderAdapterStatus, toolspkg.ToolIDProviderAdapterManage,
		toolspkg.ToolIDExtensionsList, toolspkg.ToolIDExtensionsInfo, toolspkg.ToolIDExtensionsInventory,
		toolspkg.ToolIDExtensionsInstall, toolspkg.ToolIDExtensionsUpdate, toolspkg.ToolIDExtensionsRemove,
		toolspkg.ToolIDExtensionsEnable, toolspkg.ToolIDExtensionsDisable, toolspkg.ToolIDExtensionsInit,
		toolspkg.ToolIDExtensionsBuild, toolspkg.ToolIDExtensionsValidate, toolspkg.ToolIDExtensionsDev,
		toolspkg.ToolIDExtensionsReload, toolspkg.ToolIDExtensionsLogs, toolspkg.ToolIDExtensionsSearch,
		toolspkg.ToolIDExtensionsProvenance, toolspkg.ToolIDExtensionsRestore, toolspkg.ToolIDExtensionsRemovedList,
		toolspkg.ToolIDMarketplaceCategories, toolspkg.ToolIDMarketplaceSearch, toolspkg.ToolIDMarketplaceSources,
		toolspkg.ToolIDResourcesList, toolspkg.ToolIDResourcesInfo, toolspkg.ToolIDResourcesSnapshot,
		toolspkg.ToolIDMCPList, toolspkg.ToolIDMCPImport, toolspkg.ToolIDMCPAllow, toolspkg.ToolIDMCPStatus,
		toolspkg.ToolIDMCPAuthStatus, toolspkg.ToolIDSessionMCPList:
		return remoteproto.ScopeSettings, true
	default:
		return "", false
	}
}

func remoteAgentInstanceTool(id toolspkg.ToolID) bool {
	switch id {
	case toolspkg.ToolIDAgentInstanceDecisions,
		toolspkg.ToolIDAgentInstanceAlwaysAsk,
		toolspkg.ToolIDAgentInstanceProposalKinds,
		toolspkg.ToolIDFollowUpList,
		toolspkg.ToolIDFollowUpAdd,
		toolspkg.ToolIDFollowUpUpdate,
		toolspkg.ToolIDAgentInstanceList, toolspkg.ToolIDAgentInstanceGet, toolspkg.ToolIDAgentInstanceReports,
		toolspkg.ToolIDAgentInstanceMovePropose,
		toolspkg.ToolIDAgentInstanceMoveStatus,
		toolspkg.ToolIDAgentInstanceDayCards,
		toolspkg.ToolIDAgentInstanceGoals,
		toolspkg.ToolIDAgentInstanceCheckIns, toolspkg.ToolIDAgentInstanceQuietCheckIns,
		toolspkg.ToolIDAgentInstanceCheck, toolspkg.ToolIDAgentInstanceChecks, toolspkg.ToolIDAgentInstanceOccurrence,
		toolspkg.ToolIDAgentInstanceCreate, toolspkg.ToolIDAgentInstanceEnsureMain, toolspkg.ToolIDAgentInstanceClearMain,
		toolspkg.ToolIDAgentInstancePause, toolspkg.ToolIDAgentInstanceResume,
		toolspkg.ToolIDAgentInstanceArchive, toolspkg.ToolIDAgentInstanceUnarchive,
		toolspkg.ToolIDAgentInstanceSkillAutoApprove, toolspkg.ToolIDAgentInstanceAway, toolspkg.ToolIDAgentInstanceSeen,
		toolspkg.ToolIDAgentInstanceProposalPick, toolspkg.ToolIDAgentInstanceProposalDismiss,
		toolspkg.ToolIDAgentInstanceProposalSnooze, toolspkg.ToolIDAgentInstanceProposalUnsnooze:
		return true
	default:
		return false
	}
}

func remoteSessionTool(id toolspkg.ToolID) bool {
	switch id {
	case toolspkg.ToolIDSessionList, toolspkg.ToolIDSessionCreate, toolspkg.ToolIDSessionPrompt,
		toolspkg.ToolIDSessionArchive, toolspkg.ToolIDSessionUnarchive, toolspkg.ToolIDSessionCleanup,
		toolspkg.ToolIDSessionLater, toolspkg.ToolIDSessionResumeLater,
		toolspkg.ToolIDSessionMarkSeen, toolspkg.ToolIDSessionMarkSeenBatch,
		toolspkg.ToolIDSessionPin, toolspkg.ToolIDSessionUnpin,
		toolspkg.ToolIDSessionRename, toolspkg.ToolIDSessionWait, toolspkg.ToolIDSessionClarifyAnswer,
		toolspkg.ToolIDSessionContinue, toolspkg.ToolIDSessionFork,
		toolspkg.ToolIDSessionReparent, toolspkg.ToolIDSessionMove, toolspkg.ToolIDSessionMoveToProfile,
		toolspkg.ToolIDSessionLabelCatalog,
		toolspkg.ToolIDSessionMessages,
		toolspkg.ToolIDSessionLabelManage,
		toolspkg.ToolIDSessionLabelsGet,
		toolspkg.ToolIDSessionLabelsUpdate,
		toolspkg.ToolIDSessionReorder, toolspkg.ToolIDSessionFolderList, toolspkg.ToolIDSessionFolderCreate,
		toolspkg.ToolIDSessionFolderRename, toolspkg.ToolIDSessionFolderDelete, toolspkg.ToolIDSessionFolderReorder,
		toolspkg.ToolIDSessionStatus, toolspkg.ToolIDSessionHistory, toolspkg.ToolIDSessionEvents,
		toolspkg.ToolIDSessionComputerMoveStatus, toolspkg.ToolIDSessionComputerMoveReleaseCheckout,
		toolspkg.ToolIDSessionPanelList, toolspkg.ToolIDSessionPanelRead,
		toolspkg.ToolIDSessionDescribe, toolspkg.ToolIDSessionSearch, toolspkg.ToolIDSessionSearchAll,
		toolspkg.ToolIDSessionOutline, toolspkg.ToolIDSessionTrace,
		toolspkg.ToolIDSessionStop, toolspkg.ToolIDSessionApprove, toolspkg.ToolIDSessionCompact,
		toolspkg.ToolIDSessionPromptCancel, toolspkg.ToolIDSessionPendingInteractions,
		toolspkg.ToolIDSessionInputsList, toolspkg.ToolIDSessionInputsClear, toolspkg.ToolIDSessionInputReplace,
		toolspkg.ToolIDSessionCheckpoints, toolspkg.ToolIDSessionRewindPreview,
		toolspkg.ToolIDSessionInputCancel, toolspkg.ToolIDSessionInputPromote, toolspkg.ToolIDSessionRewind,
		toolspkg.ToolIDSessionProcessesList, toolspkg.ToolIDSessionProcessesTerminate, toolspkg.ToolIDSessionHealth,
		toolspkg.ToolIDSessionRuntimeSet, toolspkg.ToolIDSessionRuntimeClear,
		toolspkg.ToolIDSessionWorktreeBind, toolspkg.ToolIDSessionWorktreeUnbind,
		toolspkg.ToolIDWorkspaceList, toolspkg.ToolIDWorkspaceInfo, toolspkg.ToolIDWorkspaceDescribe,
		toolspkg.ToolIDWorkspaceFolderList, toolspkg.ToolIDWorkspaceFolderCreate, toolspkg.ToolIDWorkspaceFolderRename,
		toolspkg.ToolIDWorkspaceFolderDelete, toolspkg.ToolIDWorkspaceFolderReorder,
		toolspkg.ToolIDWorkspaceMove, toolspkg.ToolIDWorkspaceReorder, toolspkg.ToolIDProfileList,
		toolspkg.ToolIDProfileCurrent, toolspkg.ToolIDProviderModelsList, toolspkg.ToolIDProviderModelsStatus,
		toolspkg.ToolIDVaultList, toolspkg.ToolIDToolArtifactRead, toolspkg.ToolIDObserveMetrics,
		toolspkg.ToolIDAutomationDiscardedEvents,
		toolspkg.ToolIDAutomationPrecheckTest,
		toolspkg.ToolIDAutomationTriggerTemplates,
		toolspkg.ToolIDAutomationJobsList, toolspkg.ToolIDAutomationJobsGet, toolspkg.ToolIDAutomationJobsCreate,
		toolspkg.ToolIDAutomationJobsUpdate, toolspkg.ToolIDAutomationJobsDelete, toolspkg.ToolIDAutomationJobsEnable,
		toolspkg.ToolIDAutomationJobsDisable, toolspkg.ToolIDAutomationJobsTrigger, toolspkg.ToolIDAutomationJobsHistory,
		toolspkg.ToolIDAutomationTriggersList, toolspkg.ToolIDAutomationTriggersGet,
		toolspkg.ToolIDAutomationTriggersCreate, toolspkg.ToolIDAutomationTriggersUpdate,
		toolspkg.ToolIDAutomationTriggersDelete, toolspkg.ToolIDAutomationTriggersEnable,
		toolspkg.ToolIDAutomationTriggersDisable, toolspkg.ToolIDAutomationTriggersHistory,
		toolspkg.ToolIDAutomationRunsList, toolspkg.ToolIDAutomationRunsGet, toolspkg.ToolIDAutomationRunsCancel,
		toolspkg.ToolIDAutomationSuggestionsList, toolspkg.ToolIDAutomationSuggestionsAccept,
		toolspkg.ToolIDAutomationSuggestionsDismiss,
		toolspkg.ToolIDLoopList, toolspkg.ToolIDLoopInspect, toolspkg.ToolIDLoopValidate, toolspkg.ToolIDLoopCreate,
		toolspkg.ToolIDLoopRun, toolspkg.ToolIDLoopStatus, toolspkg.ToolIDLoopRuns,
		toolspkg.ToolIDLoopExecutions, toolspkg.ToolIDLoopExecutionResult, toolspkg.ToolIDLoopTurns,
		toolspkg.ToolIDLoopCancel, toolspkg.ToolIDLoopNodes, toolspkg.ToolIDLoopNodePause, toolspkg.ToolIDLoopNodeResume,
		toolspkg.ToolIDLoopNodeCancel, toolspkg.ToolIDLoopNodeRequeue,
		toolspkg.ToolIDLoopNodesRequeue, toolspkg.ToolIDLoopNodesCancel, toolspkg.ToolIDLoopNodesAmend,
		toolspkg.ToolIDLoopPause, toolspkg.ToolIDLoopResume,
		toolspkg.ToolIDLoopConfigure, toolspkg.ToolIDLoopApprove, toolspkg.ToolIDLoopRequests, toolspkg.ToolIDLoopRequest,
		toolspkg.ToolIDLoopRespond, toolspkg.ToolIDLoopNodeAmend, toolspkg.ToolIDLoopRerun, toolspkg.ToolIDLoopFork,
		toolspkg.ToolIDLoopDelete:
		return true
	default:
		return remoteAgentInstanceTool(id)
	}
}
