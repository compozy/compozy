package daemon

import (
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) registryToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDToolCall: {call: routerGuard, availability: availability},
		toolspkg.ToolIDToolList: {
			call:         n.toolList,
			availability: availability,
		},
		toolspkg.ToolIDToolSearch: {
			call:         n.toolSearch,
			availability: availability,
		},
		toolspkg.ToolIDToolInfo: {
			call:         n.toolInfo,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) skillToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSkillList: {
			call:         n.skillList,
			availability: availability,
		},
		toolspkg.ToolIDSkillSearch: {
			call:         n.skillSearch,
			availability: availability,
		},
		toolspkg.ToolIDSkillView: {
			call:         n.skillView,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) sessionCheckpointBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionCheckpoints:        {call: n.sessionCheckpoints, availability: availability},
		toolspkg.ToolIDSessionCheckpointsRecover: {call: n.sessionCheckpointsRecover, availability: availability},
		toolspkg.ToolIDSessionRewindPreview:      {call: n.sessionRewindPreview, availability: availability},
		toolspkg.ToolIDSessionRewind: {
			call:         n.sessionRewind,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) sessionToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
	catalogAvailability *toolspkg.NativeAvailabilityGroup,
	runtimeAvailability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	bindings := map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionChanges: {call: n.sessionChanges, availability: availability},
		toolspkg.ToolIDCommandList: {
			call:         n.commandList,
			availability: availability,
		},
		toolspkg.ToolIDSessionCreate: {
			call:         n.sessionCreate,
			availability: n.sessionCreateAvailability(),
		},
		toolspkg.ToolIDSessionPrompt: {
			call:         n.sessionPrompt,
			availability: availability,
		},
		toolspkg.ToolIDSessionContinue: {
			call:         n.sessionContinue,
			availability: n.sessionContinueAvailability(),
		},
		toolspkg.ToolIDSessionSideOpen:    {call: n.sessionSideOpen, availability: n.sessionContinueAvailability()},
		toolspkg.ToolIDSessionSidePromote: {call: n.sessionSideMutation, availability: n.sessionContinueAvailability()},
		toolspkg.ToolIDSessionSideDelete:  {call: n.sessionSideMutation, availability: n.sessionContinueAvailability()},
		toolspkg.ToolIDSessionSideList:    {call: n.sessionSideList, availability: n.sessionContinueAvailability()},
		toolspkg.ToolIDSessionFork: {
			call:         n.sessionFork,
			availability: n.sessionContinueAvailability(),
		},
		toolspkg.ToolIDSessionRuntimeSet: {
			call:         n.sessionRuntimeSet,
			availability: runtimeAvailability,
		},
		toolspkg.ToolIDSessionRuntimeClear: {
			call:         n.sessionRuntimeClear,
			availability: runtimeAvailability,
		},
		toolspkg.ToolIDSessionPendingInteractions: {call: n.sessionPending, availability: availability},
		toolspkg.ToolIDSessionStatus: {
			call:         n.sessionStatus,
			availability: availability,
		},
		toolspkg.ToolIDSessionHistory: {
			call:         n.sessionHistory,
			availability: availability,
		},
		toolspkg.ToolIDSessionEvents: {
			call:         n.sessionEvents,
			availability: availability,
		},
		toolspkg.ToolIDSessionDescribe: {
			call:         n.sessionDescribe,
			availability: availability,
		},
	}
	addNativeToolBindings(bindings, n.sessionCatalogBindings(catalogAvailability))
	addNativeToolBindings(bindings, n.sessionCheckpointBindings(availability))
	return bindings
}

func (n *daemonNativeTools) sessionCatalogBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionMessages: {call: n.sessionMessages, availability: availability},
		toolspkg.ToolIDSessionList: {
			call:         n.sessionList,
			availability: availability,
		},
		toolspkg.ToolIDSessionArchive:        {call: n.sessionArchive, availability: availability},
		toolspkg.ToolIDSessionUnarchive:      {call: n.sessionUnarchive, availability: availability},
		toolspkg.ToolIDSessionCleanup:        {call: n.sessionCleanup, availability: availability},
		toolspkg.ToolIDSessionArchiveStopped: {call: n.sessionArchiveStopped, availability: availability},
		toolspkg.ToolIDSessionLink:           {call: n.sessionLink, availability: availability},
		toolspkg.ToolIDSessionUnlink:         {call: n.sessionUnlink, availability: availability},
		toolspkg.ToolIDSessionRename: {
			call:         n.sessionRename,
			availability: availability,
		},
		toolspkg.ToolIDSessionReparent: {
			call:         n.sessionReparent,
			availability: availability,
		},
		toolspkg.ToolIDSessionMoveToProfile: {
			call:         n.sessionMoveToProfile,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) sessionComputerMoveToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionComputerMoveStart: {
			call:         n.startComputerMove,
			availability: availability,
		},
		toolspkg.ToolIDSessionComputerMoveReleaseCheckout: {
			call:         n.releaseComputerMoveCheckout,
			availability: availability,
		},
		toolspkg.ToolIDSessionComputerMoveStatus: {
			call:         n.statusComputerMove,
			availability: availability,
		},
		toolspkg.ToolIDSessionComputerMovePropose: {
			call:         n.proposeComputerMove,
			availability: availability,
		},
		toolspkg.ToolIDSessionComputerMoveConfirm: {
			call:         n.confirmComputerMove,
			availability: availability,
		},
		toolspkg.ToolIDSessionComputerMoveCancel: {
			call:         n.cancelComputerMove,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) authoredContextToolBindings(
	healthAvailability *toolspkg.NativeAvailabilityGroup,
	statusAvailability *toolspkg.NativeAvailabilityGroup,
	wakeAvailability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionHealth: {
			call:         n.sessionHealth,
			availability: healthAvailability,
		},
		toolspkg.ToolIDAgentHeartbeatSources: {
			call: n.agentHeartbeatSources,
			availability: n.dependencyAvailability(func() bool {
				return n.deps.AgentInstances != nil && n.deps.AgentInstances() != nil && n.deps.WorkspaceResolver != nil
			}),
		},
		toolspkg.ToolIDAgentHeartbeatStatus: {
			call:         n.agentHeartbeatStatus,
			availability: statusAvailability,
		},
		toolspkg.ToolIDAgentHeartbeatWake: {
			call:         n.agentHeartbeatWake,
			availability: wakeAvailability,
		},
	}
}

func (n *daemonNativeTools) worktreeToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDWorktreeList: {
			call: n.worktreeList, availability: availability,
		},
		toolspkg.ToolIDWorktreeInspect: {
			call: n.worktreeInspect, availability: availability,
		},
		toolspkg.ToolIDWorktreeCreate: {
			call: n.worktreeCreate, availability: availability,
		},
		toolspkg.ToolIDWorktreeRemove: {
			call: n.worktreeRemove, availability: availability,
		},
	}
}

func (n *daemonNativeTools) observeToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDDaemonRestarts: {
			call:         n.daemonRestarts,
			availability: n.dependencyAvailability(func() bool { return n.deps.RestartReports != nil }),
		},
		toolspkg.ToolIDDaemonRestartImpact: {
			call:         n.restartImpact,
			availability: n.dependencyAvailability(func() bool { return n.deps.RestartImpact != nil }),
		},
		toolspkg.ToolIDListLogs: {
			call:         n.listLogs,
			availability: availability,
		},
		toolspkg.ToolIDObserveMetrics: {
			call:         n.observeMetrics,
			availability: availability,
		},
		toolspkg.ToolIDObserveSearch: {
			call:         n.observeSearch,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) configToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDConfigShow: {
			call:         n.configShow,
			availability: availability,
		},
		toolspkg.ToolIDConfigList: {
			call:         n.configList,
			availability: availability,
		},
		toolspkg.ToolIDConfigGet: {
			call:         n.configGet,
			availability: availability,
		},
		toolspkg.ToolIDConfigSet: {
			call:         n.configSet,
			availability: availability,
		},
		toolspkg.ToolIDConfigUnset: {
			call:         n.configUnset,
			availability: availability,
		},
		toolspkg.ToolIDConfigDiff: {
			call:         n.configDiff,
			availability: availability,
		},
		toolspkg.ToolIDConfigPath: {
			call:         n.configPath,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) hookToolBindings(
	readAvailability *toolspkg.NativeAvailabilityGroup,
	mutationAvailability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDHooksList: {
			call:         n.hooksList,
			availability: readAvailability,
		},
		toolspkg.ToolIDHooksInfo: {
			call:         n.hooksInfo,
			availability: readAvailability,
		},
		toolspkg.ToolIDHooksEvents: {
			call:         n.hooksEvents,
			availability: readAvailability,
		},
		toolspkg.ToolIDHooksRuns: {
			call:         n.hooksRuns,
			availability: readAvailability,
		},
		toolspkg.ToolIDHooksCreate: {
			call:         n.hooksCreate,
			availability: mutationAvailability,
		},
		toolspkg.ToolIDHooksUpdate: {
			call:         n.hooksUpdate,
			availability: mutationAvailability,
		},
		toolspkg.ToolIDHooksDelete: {
			call:         n.hooksDelete,
			availability: mutationAvailability,
		},
		toolspkg.ToolIDHooksEnable: {
			call:         n.hooksEnable,
			availability: mutationAvailability,
		},
		toolspkg.ToolIDHooksDisable: {
			call:         n.hooksDisable,
			availability: mutationAvailability,
		},
	}
}

func (n *daemonNativeTools) sessionLayoutToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionLabelCatalog: {call: n.sessionLabels, availability: availability},
		toolspkg.ToolIDSessionLabelManage:  {call: n.sessionLabels, availability: n.sessionLabelManageAvailability()},
		toolspkg.ToolIDSessionLabelsGet:    {call: n.sessionLabels, availability: availability},
		toolspkg.ToolIDSessionLabelsUpdate: {call: n.sessionLabels, availability: availability},
		toolspkg.ToolIDSessionFolderList: {
			call:         n.sessionLayoutTool(sessionFolderList),
			availability: availability,
		},
		toolspkg.ToolIDSessionFolderCreate: {
			call:         n.sessionLayoutTool(sessionFolderCreate),
			availability: availability,
		},
		toolspkg.ToolIDSessionFolderRename: {
			call:         n.sessionLayoutTool(sessionFolderRename),
			availability: availability,
		},
		toolspkg.ToolIDSessionFolderDelete: {
			call:         n.sessionLayoutTool(sessionFolderDelete),
			availability: availability,
		},
		toolspkg.ToolIDSessionFolderReorder: {
			call:         n.sessionLayoutTool(sessionFolderReorder),
			availability: availability,
		},
		toolspkg.ToolIDSessionMove: {
			call:         n.sessionLayoutTool(sessionMove),
			availability: availability,
		},
		toolspkg.ToolIDSessionReorder: {
			call:         n.sessionLayoutTool(sessionReorder),
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) sessionWorktreeToolBindings() map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionWorktreeBind: {
			call:         n.sessionWorktreeBinding,
			availability: n.sessionWorktreeBindingAvailability(),
		},
		toolspkg.ToolIDSessionWorktreeUnbind: {
			call:         n.sessionWorktreeBinding,
			availability: n.sessionWorktreeBindingAvailability(),
		},
	}
}
