package builtin

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func TestBrowserToolScopes(t *testing.T) {
	t.Parallel()
	for want, verbs := range map[remoteproto.Scope][]string{
		remoteproto.ScopeBrowserR: {"status", "list", "get", "snapshot", "wait", "logs", "journal", "profiles"},
		remoteproto.ScopeBrowserW: {"open", "close", "navigate", "control", "act", "save_screenshot", "request_login", "evaluate"},
		"":                        {"engine_install", "import", "vault_policy", "unknown"},
	} {
		for _, verb := range verbs {
			t.Run("Should restrict browser_"+verb, func(t *testing.T) {
				t.Parallel()
				if got, ok := RemoteToolScope("compozy__browser_" + verb); got != want || ok != (want != "") {
					t.Fatalf("scope = %q, allowed = %v", got, ok)
				}
			})
		}
	}
}

// UT-006 and UT-024. A person check can protect one option or the entire tool.
func TestForwardableCallerInventory(t *testing.T) {
	t.Parallel()
	classes := map[toolspkg.ToolID]string{}
	for class, ids := range map[string][]toolspkg.ToolID{
		"authority": {
			toolspkg.ToolIDAgentDraftInstructions,
			toolspkg.ToolIDAgentInstanceArchive,
			toolspkg.ToolIDAgentInstanceCheck,
			toolspkg.ToolIDAgentInstanceCheckIns,
			toolspkg.ToolIDAgentInstanceChecks,
			toolspkg.ToolIDAgentInstanceEnsureMain,
			toolspkg.ToolIDAgentInstanceGet,
			toolspkg.ToolIDAgentInstanceList,
			toolspkg.ToolIDAgentInstanceOccurrence,
			toolspkg.ToolIDAgentInstanceDecisions,
			toolspkg.ToolIDAgentInstanceAlwaysAsk,
			toolspkg.ToolIDAgentInstanceProposalKinds,
			toolspkg.ToolIDFollowUpList,
			toolspkg.ToolIDFollowUpAdd,
			toolspkg.ToolIDFollowUpUpdate,
			toolspkg.ToolIDAgentInstanceQuietCheckIns,
			toolspkg.ToolIDAgentInstanceMovePropose,
			toolspkg.ToolIDAgentInstanceMoveStatus,
			toolspkg.ToolIDAgentInstanceDayCards,
			toolspkg.ToolIDAgentInstanceGoals,
			toolspkg.ToolIDAgentInstanceReports,
			toolspkg.ToolIDAgentList,
			toolspkg.ToolIDAutomationJobsCreate,
			toolspkg.ToolIDAutomationJobsDelete,
			toolspkg.ToolIDAutomationJobsDisable,
			toolspkg.ToolIDAutomationJobsEnable,
			toolspkg.ToolIDAutomationDiscardedEvents,
			toolspkg.ToolIDAutomationPrecheckTest,
			toolspkg.ToolIDAutomationTriggerTemplates,
			toolspkg.ToolIDAutomationJobsGet,
			toolspkg.ToolIDAutomationJobsHistory,
			toolspkg.ToolIDAutomationJobsList,
			toolspkg.ToolIDAutomationJobsTrigger,
			toolspkg.ToolIDAutomationJobsUpdate,
			toolspkg.ToolIDAutomationRunsCancel,
			toolspkg.ToolIDAutomationRunsGet,
			toolspkg.ToolIDAutomationRunsList,
			toolspkg.ToolIDAutomationSuggestionsAccept,
			toolspkg.ToolIDAutomationSuggestionsDismiss,
			toolspkg.ToolIDAutomationSuggestionsList,
			toolspkg.ToolIDAutomationTriggersCreate,
			toolspkg.ToolIDAutomationTriggersDelete,
			toolspkg.ToolIDAutomationTriggersDisable,
			toolspkg.ToolIDAutomationTriggersEnable,
			toolspkg.ToolIDAutomationTriggersGet,
			toolspkg.ToolIDAutomationTriggersHistory,
			toolspkg.ToolIDAutomationTriggersList,
			toolspkg.ToolIDAutomationTriggersUpdate,
			toolspkg.ToolIDConfigDiff,
			toolspkg.ToolIDConfigGet,
			toolspkg.ToolIDConfigList,
			toolspkg.ToolIDConfigPath,
			toolspkg.ToolIDConfigShow,
			toolspkg.ToolIDExtensionsBuild,
			toolspkg.ToolIDExtensionsDev,
			toolspkg.ToolIDExtensionsDisable,
			toolspkg.ToolIDExtensionsEnable,
			toolspkg.ToolIDExtensionsInfo,
			toolspkg.ToolIDExtensionsInit,
			toolspkg.ToolIDExtensionsInstall,
			toolspkg.ToolIDExtensionsInventory,
			toolspkg.ToolIDExtensionsList,
			toolspkg.ToolIDExtensionsLogs,
			toolspkg.ToolIDExtensionsProvenance,
			toolspkg.ToolIDExtensionsReload,
			toolspkg.ToolIDExtensionsRemove,
			toolspkg.ToolIDExtensionsRemovedList,
			toolspkg.ToolIDExtensionsRestore,
			toolspkg.ToolIDExtensionsSearch,
			toolspkg.ToolIDExtensionsUpdate,
			toolspkg.ToolIDExtensionsValidate,
			toolspkg.ToolIDHooksCreate,
			toolspkg.ToolIDHooksDelete,
			toolspkg.ToolIDHooksDisable,
			toolspkg.ToolIDHooksEnable,
			toolspkg.ToolIDHooksEvents,
			toolspkg.ToolIDHooksInfo,
			toolspkg.ToolIDHooksList,
			toolspkg.ToolIDHooksRuns,
			toolspkg.ToolIDHooksUpdate,
			toolspkg.ToolIDListLogs,
			toolspkg.ToolIDLoopApprove,
			toolspkg.ToolIDLoopCancel,
			toolspkg.ToolIDLoopConfigure,
			toolspkg.ToolIDLoopCreate,
			toolspkg.ToolIDLoopDelete,
			toolspkg.ToolIDLoopDiff,
			toolspkg.ToolIDLoopExecutionResult,
			toolspkg.ToolIDLoopExecutions,
			toolspkg.ToolIDLoopFork,
			toolspkg.ToolIDLoopInspect,
			toolspkg.ToolIDLoopList,
			toolspkg.ToolIDLoopNodeAmend,
			toolspkg.ToolIDLoopNodeCancel,
			toolspkg.ToolIDLoopNodePause,
			toolspkg.ToolIDLoopNodeRequeue,
			toolspkg.ToolIDLoopNodeResume,
			toolspkg.ToolIDLoopNodes,
			toolspkg.ToolIDLoopNodesAmend,
			toolspkg.ToolIDLoopNodesCancel,
			toolspkg.ToolIDLoopNodesRequeue,
			toolspkg.ToolIDLoopPause,
			toolspkg.ToolIDLoopRequest,
			toolspkg.ToolIDLoopRequests,
			toolspkg.ToolIDLoopRerun,
			toolspkg.ToolIDLoopRespond,
			toolspkg.ToolIDLoopResume,
			toolspkg.ToolIDLoopRun,
			toolspkg.ToolIDLoopRuns,
			toolspkg.ToolIDLoopStatus,
			toolspkg.ToolIDLoopTurns,
			toolspkg.ToolIDLoopValidate,
			toolspkg.ToolIDMCPAuthStatus,
			toolspkg.ToolIDMCPImport,
			toolspkg.ToolIDMCPList,
			toolspkg.ToolIDMCPStatus,
			toolspkg.ToolIDMarketplaceCategories,
			toolspkg.ToolIDMarketplaceSearch,
			toolspkg.ToolIDMarketplaceSources,
			toolspkg.ToolIDObserveMetrics,
			toolspkg.ToolIDObserveSearch,
			toolspkg.ToolIDProfileCurrent,
			toolspkg.ToolIDProfileList,
			toolspkg.ToolIDProviderAdapterManage,
			toolspkg.ToolIDProviderAdapterStatus,
			toolspkg.ToolIDProviderModelsCurate,
			toolspkg.ToolIDProviderModelsList,
			toolspkg.ToolIDProviderModelsRefresh,
			toolspkg.ToolIDProviderModelsStatus,
			toolspkg.ToolIDProviderProxyStatus, toolspkg.ToolIDProviderUsageList,
			toolspkg.ToolIDProviderUsageRefresh,
			toolspkg.ToolIDResourcesInfo,
			toolspkg.ToolIDResourcesList,
			toolspkg.ToolIDResourcesSnapshot,
			toolspkg.ToolIDSessionChanges,
			toolspkg.ToolIDSessionCheckpoints,
			toolspkg.ToolIDSessionCleanup,
			toolspkg.ToolIDSessionCompact,
			toolspkg.ToolIDSessionComputerMoveStatus,
			toolspkg.ToolIDSessionContinue,
			toolspkg.ToolIDSessionCreate,
			toolspkg.ToolIDSessionDescribe,
			toolspkg.ToolIDSessionEvents,
			toolspkg.ToolIDSessionFolderCreate,
			toolspkg.ToolIDSessionFolderDelete,
			toolspkg.ToolIDSessionFolderList,
			toolspkg.ToolIDSessionFolderRename,
			toolspkg.ToolIDSessionFolderReorder,
			toolspkg.ToolIDSessionFork,
			toolspkg.ToolIDSessionHealth,
			toolspkg.ToolIDSessionHistory,
			toolspkg.ToolIDSessionInputsList,
			toolspkg.ToolIDSessionLabelCatalog,
			toolspkg.ToolIDSessionLabelManage,
			toolspkg.ToolIDSessionLabelsGet,
			toolspkg.ToolIDSessionLabelsUpdate,
			toolspkg.ToolIDSessionLater,
			toolspkg.ToolIDSessionList,
			toolspkg.ToolIDSessionMCPList,
			"compozy__session_messages",
			toolspkg.ToolIDSessionMove,
			toolspkg.ToolIDSessionMoveToProfile,
			toolspkg.ToolIDSessionOutline,
			toolspkg.ToolIDSessionPanelList,
			toolspkg.ToolIDSessionPanelRead,
			toolspkg.ToolIDSessionPendingInteractions,
			toolspkg.ToolIDSessionPin,
			toolspkg.ToolIDSessionProcessesList,
			toolspkg.ToolIDSessionProcessesTerminate,
			toolspkg.ToolIDSessionPrompt,
			toolspkg.ToolIDSessionPromptCancel,
			toolspkg.ToolIDSessionRename,
			toolspkg.ToolIDSessionReorder,
			toolspkg.ToolIDSessionResumeLater,
			toolspkg.ToolIDSessionRewind,
			toolspkg.ToolIDSessionRewindPreview,
			toolspkg.ToolIDSessionRuntimeClear,
			toolspkg.ToolIDSessionRuntimeSet,
			toolspkg.ToolIDSessionSearch,
			toolspkg.ToolIDSessionSearchAll,
			toolspkg.ToolIDSessionStatus,
			toolspkg.ToolIDSessionTrace,
			toolspkg.ToolIDSessionUnpin,
			toolspkg.ToolIDSessionWait,
			toolspkg.ToolIDSessionWorktreeBind,
			toolspkg.ToolIDSessionWorktreeUnbind,
			toolspkg.ToolIDSkillList,
			toolspkg.ToolIDSkillSearch,
			toolspkg.ToolIDSkillView,
			toolspkg.ToolIDTerminalClose,
			toolspkg.ToolIDTerminalExec,
			toolspkg.ToolIDTerminalList,
			toolspkg.ToolIDTerminalOpen,
			toolspkg.ToolIDTerminalRead,
			toolspkg.ToolIDTerminalRequestInput,
			toolspkg.ToolIDTerminalSignal,
			toolspkg.ToolIDTerminalWait,
			toolspkg.ToolIDTerminalWrite,
			toolspkg.ToolIDToolArtifactRead,
			toolspkg.ToolIDToolInfo,
			toolspkg.ToolIDToolList,
			toolspkg.ToolIDToolSearch,
			toolspkg.ToolIDVaultList,
			toolspkg.ToolIDWorkspaceArchive,
			toolspkg.ToolIDWorkspaceDescribe,
			toolspkg.ToolIDWorkspaceFolderCreate,
			toolspkg.ToolIDWorkspaceFolderDelete,
			toolspkg.ToolIDWorkspaceFolderList,
			toolspkg.ToolIDWorkspaceFolderRename,
			toolspkg.ToolIDWorkspaceFolderReorder,
			toolspkg.ToolIDWorkspaceInfo,
			toolspkg.ToolIDWorkspaceList,
			toolspkg.ToolIDWorkspaceMove,
			toolspkg.ToolIDWorkspaceReorder,
			toolspkg.ToolIDWorkspaceUnarchive,
			toolspkg.ToolIDWorktreeCreate,
			toolspkg.ToolIDWorktreeInspect,
			toolspkg.ToolIDWorktreeList,
			toolspkg.ToolIDWorktreeRemove,
		},
		"person": {
			toolspkg.ToolIDAgentCreate,
			toolspkg.ToolIDAgentInstanceAway,
			toolspkg.ToolIDAgentInstanceClearMain,
			toolspkg.ToolIDAgentInstanceCreate,
			toolspkg.ToolIDAgentInstancePause,
			toolspkg.ToolIDAgentInstanceProposalDismiss,
			toolspkg.ToolIDAgentInstanceProposalPick,
			toolspkg.ToolIDAgentInstanceProposalSnooze,
			toolspkg.ToolIDAgentInstanceProposalUnsnooze,
			toolspkg.ToolIDAgentInstanceResume,
			toolspkg.ToolIDAgentInstanceSeen,
			toolspkg.ToolIDAgentInstanceSkillAutoApprove,
			toolspkg.ToolIDAgentInstanceUnarchive,
			toolspkg.ToolIDBrowserAct,
			toolspkg.ToolIDBrowserClose,
			toolspkg.ToolIDBrowserControl,
			toolspkg.ToolIDBrowserEvaluate,
			toolspkg.ToolIDBrowserGet,
			toolspkg.ToolIDBrowserJournal,
			toolspkg.ToolIDBrowserList,
			toolspkg.ToolIDBrowserLogs,
			toolspkg.ToolIDBrowserNavigate,
			toolspkg.ToolIDBrowserOpen,
			toolspkg.ToolIDBrowserProfiles,
			toolspkg.ToolIDBrowserReopen,
			toolspkg.ToolIDBrowserRequestLogin,
			toolspkg.ToolIDBrowserSaveScreenshot,
			toolspkg.ToolIDBrowserSnapshot,
			toolspkg.ToolIDBrowserStatus,
			toolspkg.ToolIDBrowserWait,
			toolspkg.ToolIDMCPAllow,
			toolspkg.ToolIDSessionApprove,
			toolspkg.ToolIDSessionArchive,
			toolspkg.ToolIDSessionCheckpointsRecover,
			toolspkg.ToolIDSessionClarifyAnswer,
			toolspkg.ToolIDSessionComputerMoveReleaseCheckout,
			toolspkg.ToolIDSessionInputCancel,
			toolspkg.ToolIDSessionInputPromote,
			toolspkg.ToolIDSessionInputReplace,
			toolspkg.ToolIDSessionInputsClear,
			toolspkg.ToolIDSessionMarkSeen,
			toolspkg.ToolIDSessionMarkSeenBatch,
			toolspkg.ToolIDSessionReparent,
			toolspkg.ToolIDSessionStop,
			toolspkg.ToolIDSessionUnarchive,
		},
	} {
		for _, id := range ids {
			if classes[id] != "" {
				t.Fatalf("duplicate class for %s", id)
			}
			classes[id] = class
		}
	}
	descriptors := descriptorMap(NativeDescriptors())
	for id, descriptor := range descriptors {
		scope, allowed := RemoteToolScope(id.String())
		metadata := descriptor.ExecutionMetadata()
		if metadata.RemoteScope != scope || allowed != (scope != "") {
			t.Errorf("%s: registry scope %q, route scope %q, allowed %t", id, metadata.RemoteScope, scope, allowed)
		}
		if !allowed {
			continue
		}
		if !scope.Valid() || metadata.ComputerMode != "" {
			t.Errorf("%s: invalid forwarding mode %q or scope %q", id, metadata.ComputerMode, scope)
		}
		if classes[id] == "" {
			t.Errorf("missing caller class for %s", id)
		}
		if classes[id] == "authority" && descriptor.Visibility == toolspkg.VisibilityOperator {
			t.Errorf("%s needs a person", id)
		}
	}
	for id := range classes {
		if d, ok := descriptors[id]; !ok || d.ExecutionMetadata().RemoteScope == "" {
			t.Errorf("missing forwardable descriptor for %s", id)
		}
	}
}

// UT-024. The monitor stays on the source. Session links always belong to the calling session.
func TestSessionComputerScopes(t *testing.T) {
	t.Parallel()
	descriptors := descriptorMap(NativeDescriptors())
	t.Run("Should require the sessions scope for remote instance and session tools", func(t *testing.T) {
		t.Parallel()
		for id, d := range descriptors {
			switch id {
			case toolspkg.ToolIDSessionContinue, toolspkg.ToolIDSessionFork, toolspkg.ToolIDSessionWait,
				toolspkg.ToolIDSessionClarifyAnswer, "compozy__session_messages":
			default:
				if !strings.HasPrefix(id.String(), "compozy__agent_instance_") {
					continue
				}
			}
			if got := d.ExecutionMetadata().RemoteScope; got != remoteproto.ScopeSessions {
				t.Errorf("%s: scope = %q, want %q", id, got, remoteproto.ScopeSessions)
			}
		}
	})
	t.Run("Should keep monitor creation on the source", func(t *testing.T) {
		t.Parallel()
		d := descriptors[toolspkg.ToolIDMonitorCreate]
		metadata := d.ExecutionMetadata()
		if metadata.ComputerMode != toolspkg.ComputerModeSource || metadata.RemoteScope != "" {
			t.Fatalf("monitor mode = %q, scope = %q", metadata.ComputerMode, metadata.RemoteScope)
		}
	})
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDSessionLink, toolspkg.ToolIDSessionUnlink} {
		t.Run("Should keep "+id.String()+" local", func(t *testing.T) {
			t.Parallel()
			d := descriptors[id]
			scope := toolspkg.Scope{SessionID: "caller", ProfileID: "profile", WorkspaceID: "workspace"}
			var calls int
			provider, err := toolspkg.NewNativeProvider(Source(), toolspkg.NativeTool{
				Descriptor: d,
				Call: func(_ context.Context, caller toolspkg.Scope, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
					calls++
					if caller.SessionID != scope.SessionID || req.ForwardComputer != "" ||
						string(req.Input) != `{"branch":"main"}` {
						t.Fatalf(
							"caller = %q, computer = %q, input = %s",
							caller.SessionID,
							req.ForwardComputer,
							req.Input,
						)
					}
					return toolspkg.ToolResult{Structured: []byte(`{}`)}, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			policy := toolspkg.DefaultPolicyInputs()
			policy.SystemPermissionMode = toolspkg.PermissionModeApproveAll
			registry, err := toolspkg.NewRegistry(
				toolspkg.WithProviders(provider),
				toolspkg.WithPolicyInputs(policy, toolspkg.ToolsetCatalog{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			req := toolspkg.CallRequest{ToolID: id, Input: []byte(`{"computer":"local","branch":"main"}`)}
			bound, forwarded, err := registry.BindComputerApprovalInput(ctx, scope, d, req.Input)
			if err != nil || forwarded || string(bound) != `{"branch":"main"}` {
				t.Fatalf("bound = %s, forwarded = %t, error = %v", bound, forwarded, err)
			}
			if _, err := registry.Call(ctx, scope, req); err != nil || calls != 1 {
				t.Fatalf("local call = %v, local calls = %d", err, calls)
			}
			req.Input = []byte(`{"computer":"studio","branch":"main"}`)
			_, _, bindErr := registry.BindComputerApprovalInput(ctx, scope, d, req.Input)
			_, callErr := registry.Call(ctx, scope, req)
			for _, err := range []error{bindErr, callErr} {
				failure, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || failure.Code != toolspkg.ErrorCodeNotForwardable || calls != 1 {
					t.Fatalf("remote approval = %v, call = %v, local calls = %d", bindErr, callErr, calls)
				}
			}
		})
	}
}
