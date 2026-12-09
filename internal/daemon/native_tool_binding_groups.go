package daemon

import (
	"maps"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) registryToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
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

func (n *daemonNativeTools) sessionToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
	catalogAvailability *toolspkg.NativeAvailabilityGroup,
	runtimeAvailability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionList: {
			call:         n.sessionList,
			availability: catalogAvailability,
		},
		toolspkg.ToolIDSessionChanges: {call: n.sessionChanges, availability: availability},
		toolspkg.ToolIDCommandList: {
			call:         n.commandList,
			availability: availability,
		},
		toolspkg.ToolIDSessionArchive:        {call: n.sessionArchive, availability: catalogAvailability},
		toolspkg.ToolIDSessionUnarchive:      {call: n.sessionUnarchive, availability: catalogAvailability},
		toolspkg.ToolIDSessionCleanup:        {call: n.sessionCleanup, availability: catalogAvailability},
		toolspkg.ToolIDSessionArchiveStopped: {call: n.sessionArchiveStopped, availability: catalogAvailability},
		toolspkg.ToolIDSessionLink:           {call: n.sessionLink, availability: catalogAvailability},
		toolspkg.ToolIDSessionUnlink:         {call: n.sessionUnlink, availability: catalogAvailability},
		toolspkg.ToolIDSessionRename: {
			call:         n.sessionRename,
			availability: catalogAvailability,
		},
		toolspkg.ToolIDSessionReparent: {
			call:         n.sessionReparent,
			availability: catalogAvailability,
		},
		toolspkg.ToolIDSessionMoveToProfile: {
			call:         n.sessionMoveToProfile,
			availability: catalogAvailability,
		},
		toolspkg.ToolIDSessionCreate: {
			call:         n.sessionCreate,
			availability: n.sessionCreateAvailability(),
		},
		toolspkg.ToolIDSessionPrompt: {
			call:         n.sessionPrompt,
			availability: availability,
		},
		toolspkg.ToolIDSessionRewind: {
			call:         n.sessionRewind,
			availability: availability,
		},
		toolspkg.ToolIDSessionContinue: {
			call:         n.sessionContinue,
			availability: n.sessionContinueAvailability(),
		},
		toolspkg.ToolIDSessionSideOpen: {call: n.sessionSideOpen, availability: n.sessionContinueAvailability()},
		toolspkg.ToolIDSessionSideList: {call: n.sessionSideList, availability: n.sessionContinueAvailability()},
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

func (n *daemonNativeTools) taskToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	bindings := map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDTaskList: {
			call:         n.taskList,
			availability: availability,
		},
		toolspkg.ToolIDTaskRead: {
			call:         n.taskRead,
			availability: availability,
		},
		toolspkg.ToolIDTaskCreate: {
			call:         n.taskCreate,
			availability: availability,
		},
		toolspkg.ToolIDTaskChildCreate: {
			call:         n.taskChildCreate,
			availability: availability,
		},
		toolspkg.ToolIDTaskUpdate: {
			call:         n.taskUpdate,
			availability: availability,
		},
		toolspkg.ToolIDTaskCancel: {
			call:         n.taskCancel,
			availability: availability,
		},
		toolspkg.ToolIDTaskBlock: {
			call:         n.taskBlock,
			availability: availability,
		},
		toolspkg.ToolIDTaskUnblock: {
			call:         n.taskUnblock,
			availability: availability,
		},
		toolspkg.ToolIDTaskBlocks: {
			call:         n.taskBlocks,
			availability: availability,
		},
		toolspkg.ToolIDTaskRecover: {
			call:         n.taskRecover,
			availability: availability,
		},
		toolspkg.ToolIDTaskExecutionProfileGet: {
			call:         n.taskExecutionProfileGet,
			availability: availability,
		},
		toolspkg.ToolIDTaskExecutionProfileSet: {
			call:         n.taskExecutionProfileSet,
			availability: availability,
		},
		toolspkg.ToolIDTaskWorktreePolicySet: {
			call:         n.taskWorktreePolicySet,
			availability: availability,
		},
		toolspkg.ToolIDTaskExecutionProfileDelete: {
			call:         n.taskExecutionProfileDelete,
			availability: availability,
		},
	}
	mergeNativeToolBindings(bindings, n.taskRunToolBindings(availability))
	mergeNativeToolBindings(bindings, n.taskFanOutToolBindings(availability))
	return bindings
}

func mergeNativeToolBindings(
	dst map[toolspkg.ToolID]nativeToolBinding,
	src map[toolspkg.ToolID]nativeToolBinding,
) {
	maps.Copy(dst, src)
}

func (n *daemonNativeTools) taskFanOutToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDTaskFanOutRuns: {
			call:         n.taskFanOutRuns,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) autonomyToolBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDTaskRunClaimNext: {
			call:         n.autonomyClaimNext,
			availability: availability,
		},
		toolspkg.ToolIDTaskRunHeartbeat: {
			call:         n.autonomyHeartbeat,
			availability: availability,
		},
		toolspkg.ToolIDTaskRunComplete: {
			call:         n.autonomyComplete,
			availability: availability,
		},
		toolspkg.ToolIDTaskRunFail: {
			call:         n.autonomyFail,
			availability: availability,
		},
		toolspkg.ToolIDTaskRunRelease: {
			call:         n.autonomyRelease,
			availability: availability,
		},
		toolspkg.ToolIDTaskRunReviewSubmit: {
			call:         n.submitRunReview,
			availability: &toolspkg.NativeAvailabilityGroup{Check: n.submitRunReviewAvailability},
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
