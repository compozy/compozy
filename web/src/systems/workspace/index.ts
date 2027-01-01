// Types
export type {
  SessionProviderOption,
  WorkspaceDetailPayload,
  WorkspacePayload,
  WorkspaceResponse,
  WorkspacesResponse,
} from "./types";
export type {
  DiscoveredWorktreePayload,
  RunWorktreeExitActionParams,
  WorktreeCatalogEventPayload,
  WorktreeDisplayState,
  WorktreeExitAction,
  WorktreeExitActionPlan,
  WorktreeExitCleanupEvidence,
  WorktreeExitCommitScope,
  WorktreeExitPlanPayload,
  WorktreeForgeCapabilities,
  WorktreeForgeStatus,
  WorktreeGitStatus,
  WorktreeInspectionPayload,
  WorktreePayload,
  WorktreeRepoState,
  WorktreesResponse,
  WorktreeStatusPayload,
} from "./types";

// Adapters
export {
  createWorkspace,
  deleteWorkspace,
  fetchWorkspace,
  fetchWorkspaces,
  resolveWorkspace,
} from "./adapters/workspace-api";
export type { CreateWorkspaceParams, ResolveWorkspaceParams } from "./adapters/workspace-api";

// Query infrastructure
export { contractHomePath } from "./lib/display-path";
export { copyWorktreePath } from "./lib/copy-worktree-path";
export { isOperatorHomeWorkspace } from "./lib/project-workspaces";
export type { WorkspaceHomeCandidate } from "./lib/project-workspaces";
export { resolveActiveWorkspace, workspaceMonogram } from "./lib/active-workspace";
export type { ActiveWorkspaceResolution, WorkspaceChipIdentity } from "./lib/active-workspace";
export {
  ALL_DATA_SCOPE,
  dataScopeForFocus,
  dataScopeFromSelector,
  desktopPartitionFor,
  focusedWorkspaceSelector,
  GLOBAL_DESKTOP_WORKSPACE_ID,
  isReservedDesktopPartition,
  ownerDataScope,
  sameDataScope,
  USER_DESKTOP_WORKSPACE_ID,
  USER_FOCUS,
  USER_SCOPE_SELECTOR,
  workspaceSelectorForScope,
  workspaceSelectorOrAll,
} from "./lib/destination";
export type { BreadthMode, DataScope, Focus, FocusedDataScope } from "./lib/destination";
export { toWorkspaceCommandSelectOptions } from "./lib/workspace-command-select-options";
export { workspaceProviderToOption } from "./lib/provider-runtime-option";
export { workspaceKeys, workspaceKeysFor } from "./lib/query-keys";
export {
  computerWorkspacesOptions,
  projectIdentitiesOptions,
  workspaceDetailOptions,
  worktreeDetailOptions,
  worktreeExitPlanOptions,
  worktreesAggregateOptions,
  worktreesListOptions,
  workspacesListOptions,
  worktreeStatusOptions,
} from "./lib/query-options";
export {
  allProjectsTooltipOn,
  destinationCopy,
  destinationLabel,
  focusLabel,
} from "./lib/workspace-scope-copy";
export type { DestinationKind } from "./lib/workspace-scope-copy";

// Worktree data layer
export {
  adoptWorktree,
  cancelWorktreeCreate,
  createWorktree,
  dismissWorktree,
  fetchWorktrees,
  fetchWorktreesAggregate,
  removeWorktree,
  WorktreeApiError,
} from "./adapters/worktree-api";
export type { AdoptWorktreeParams, CreateWorktreeParams } from "./adapters/worktree-api";
export {
  cancelWorktreeExitAction,
  fetchWorktreeExitPlan,
  fetchWorktreeStatus,
  inspectWorktree,
  runWorktreeExitAction,
} from "./adapters/worktree-exit-api";
export type { WorktreeStatusQuery } from "./adapters/worktree-exit-api";
export {
  commitScopeTotal,
  isCommitScopeEmpty,
  toWorktreeExitLadder,
} from "./lib/worktree-exit-ladder";
export type { WorktreeExitLadder, WorktreeExitLadderRow } from "./lib/worktree-exit-ladder";
export {
  isWorktreeExitProgressTerminal,
  reduceWorktreeExitEvent,
} from "./lib/worktree-exit-progress";
export type {
  WorktreeExitHookChunk,
  WorktreeExitPhaseState,
  WorktreeExitProgress,
  WorktreeExitProgressPhase,
  WorktreeExitProgressStatus,
} from "./lib/worktree-exit-progress";
export {
  parseWorktreeExitEvent,
  WORKTREE_EXIT_EVENTS,
  WORKTREE_EXIT_TERMINAL_EVENTS,
  WORKTREE_LIFECYCLE_EVENTS,
} from "./lib/worktree-events";
export type {
  WorktreeExitCTA,
  WorktreeExitEventName,
  WorktreeExitEventPayload,
  WorktreeExitPhase,
  WorktreeExitStepResult,
  WorktreeExitStream,
  WorktreeStreamEventName,
} from "./lib/worktree-events";
export { reconcileWorktreeList, removeWorktreeFromList } from "./lib/worktree-list-reconciliation";
export {
  canRemoveWorktree,
  isStaleDiscovered,
  toWorktreeDisplayState,
  toWorktreeNestEntries,
} from "./lib/worktree-display";
export type { WorktreeNestEntry } from "./lib/worktree-display";
export {
  adoptedWorktreeCount,
  runningAgentCount,
  sortWorktreeNestEntries,
} from "./lib/worktree-sort";
export {
  decodeWorktreeRefusal,
  refusalBranchHolder,
  WORKTREE_ERROR_CODES,
} from "./lib/worktree-refusal";
export type { WorktreeRefusal, WorktreeRemovalRisk } from "./lib/worktree-refusal";
export { describeBranchOutcome } from "./lib/worktree-branch-outcome";
export { groupWorkspaceTree } from "./lib/workspace-tree";
export type { WorkspaceTreeNode, WorktreeListingByWorkspace } from "./lib/workspace-tree";

// Hooks
export { useActiveWorkspace, useDataScope } from "./hooks/use-active-workspace";
export {
  useWindowBindingSearch,
  useWindowDataWorkspace,
  WindowDataBindingContext,
} from "./hooks/use-window-data-workspace";
export type { WindowDataBinding } from "./hooks/use-window-data-workspace";
export {
  itemBindingSearch,
  WINDOW_BINDING_SEARCH_KEY,
  windowBindingValue,
  windowDataScope,
} from "./lib/window-data-scope";
export {
  aggregateBreadthParams,
  automationBreadthParams,
  breadthQuery,
  loopBreadthTarget,
  sessionCatalogBreadthParams,
  USER_SCOPE,
} from "./lib/breadth-query";
export type { BreadthQuery, LoopBreadthTarget, ProjectFilterValue } from "./lib/breadth-query";
export {
  PROJECT_FILTER_FIELD,
  projectFilterChip,
  projectFilterField,
  projectFilterValuesFromChips,
} from "./lib/project-filter";
export { useProjectFilter } from "./hooks/use-project-filter";
export type { ProjectFilterModel } from "./hooks/use-project-filter";
export {
  activeWorkspaceStore,
  isActiveWorkspaceStoreHydrated,
  rehydrateActiveWorkspaceStore,
  useBreadthMode,
  useFocus,
  useSelectedWorkspaceId,
} from "./hooks/use-active-workspace-store";
export { useUserHomeDir } from "./hooks/use-user-home-dir";
export {
  ACTIVE_WORKSPACE_PERSIST_KEY,
  clearActiveWorkspaceSelection,
  clearActiveWorktreeSelection,
  disableAllProjects,
  enableAllProjects,
  focusDestination,
  focusUser,
  observeLegacySessionsScope,
  pruneWorktreeScopes,
  setActiveWorkspaceId,
  setActiveWorktreeId,
  SHELL_WORKTREE_SCOPE,
  effectiveWorktreeScopeId,
  toggleAllProjects,
} from "./stores/active-workspace-store";
export {
  useCreateWorkspace,
  useDeleteWorkspace,
  useResolveWorkspace,
  useWorkspace,
  useArchivedWorkspaces,
  useWorkspaces,
} from "./hooks/use-workspaces";
export {
  clearWorktreeForScope,
  selectWorktreeForScope,
  useActiveWorktree,
  useScopedWorktreeFilter,
  useSelectedWorktreeId,
  useWorktreeSelectionsByScope,
} from "./hooks/use-active-worktree";
export type {
  ActiveWorktreeSelection,
  ScopedWorktreeFilter,
  WorktreeFallbackReason,
} from "./hooks/use-active-worktree";
export {
  useAdoptWorktree,
  useCancelWorktreeCreate,
  useCreateWorktree,
  useDismissWorktree,
  useRemoveWorktree,
  useWorktreeAggregate,
  useWorktreeListings,
  useWorktrees,
} from "./hooks/use-worktrees";
export { useWorktreeCatalogStream } from "./hooks/use-worktree-catalog-stream";
export type {
  WorktreeCatalogEventSource,
  WorktreeCatalogEventSourceFactory,
  WorktreeCatalogStreamStatus,
} from "./hooks/use-worktree-catalog-stream";
export {
  invalidateWorktreeExitScope,
  useCancelWorktreeExitAction,
  useRefreshWorktreeStatus,
  useRunWorktreeExitAction,
  useWorktreeDetail,
  useWorktreeExitPlan,
  useWorktreeStatus,
} from "./hooks/use-worktree-exit";
export { useWorktreeMaterialization } from "./hooks/use-worktree-materialization";
export type {
  WorktreeMaterialization,
  WorktreeMaterializationStatus,
} from "./hooks/use-worktree-materialization";
export { useWorktreeExitLadder } from "./hooks/use-worktree-exit-ladder";
export type {
  UseWorktreeExitLadderOptions,
  WorktreeExitLadderModel,
} from "./hooks/use-worktree-exit-ladder";
export { useWorktreeStream, worktreeStreamURL } from "./hooks/use-worktree-stream";
export type {
  WorktreeEventSource,
  WorktreeEventSourceFactory,
  WorktreeExitEventHandler,
  WorktreeStreamStatus,
} from "./hooks/use-worktree-stream";

// Components
export { OptionCard } from "./components/option-card";
export type {
  OptionCardHeaderProps,
  OptionCardIconProps,
  OptionCardProps,
  OptionCardSize,
  OptionCardTone,
} from "./components/option-card";
export {
  WorkspaceCommandSelect,
  type WorkspaceCommandSelectOption,
  type WorkspaceCommandSelectProps,
} from "./components/workspace-command-select";
export { WorkspaceScopeStatement } from "./components/workspace-scope-statement";
export {
  CreateDestinationStatement,
  type CreateDestinationStatementProps,
} from "./components/create-destination";
export {
  SessionDestinationRow,
  type SessionDestinationAxis,
  type SessionDestinationRowProps,
} from "./components/create-destination-session";
export {
  CreateDestinationPicker,
  type CreateDestinationOption,
  type CreateDestinationPickerProps,
} from "./components/create-destination-picker";
export type {
  WorkspaceScopeStatementKind,
  WorkspaceScopeStatementProps,
  WorkspaceScopeStatementVariant,
} from "./components/workspace-scope-statement";
export { useCreateDestination } from "./hooks/use-create-destination";
export type { CreateDestination } from "./hooks/use-create-destination";
export { WorktreeRefSelect } from "./components/worktree-ref-select";
export type { WorktreeRefSelectProps } from "./components/worktree-ref-select";
export { worktreeStateLabel, type WorktreeChipState } from "./lib/worktree-state-label";
export { WorktreeStateChip } from "./components/worktree-state-chip";
export type { WorktreeStateChipProps } from "./components/worktree-state-chip";
export { WorktreeStateDot } from "./components/worktree-state-dot";
export type { WorktreeDotState, WorktreeStateDotProps } from "./components/worktree-state-dot";
export { WorktreeSignals } from "./components/worktree-signals";
export type { WorktreeSignalsProps } from "./components/worktree-signals";
export { WorktreeOriginSignal } from "./components/worktree-signal-parts";
export { WorktreeRow } from "./components/worktree-row";
export type { WorktreeRowProps } from "./components/worktree-row";
export { WorktreePath } from "./components/worktree-path";
export type { WorktreePathProps } from "./components/worktree-path";
export { WorktreeCreateDialog } from "./components/worktree-create-dialog";
export type { WorktreeCreateDialogProps } from "./components/worktree-create-dialog";
export { useWorktreeCreateDialog } from "./hooks/use-worktree-create-dialog";
export type {
  WorktreeCreateDialogModel,
  WorktreeCreateDraft,
} from "./hooks/use-worktree-create-dialog";
export { WorktreeAdoptDialog } from "./components/worktree-adopt-dialog";
export type { WorktreeAdoptDialogProps } from "./components/worktree-adopt-dialog";
export { WorktreeRemoveDialog } from "./components/worktree-remove-dialog";
export type { WorktreeRemoveDialogProps } from "./components/worktree-remove-dialog";
export { WorktreeMissingResolutionDialog } from "./components/worktree-missing-resolution-dialog";
export type { WorktreeMissingResolutionDialogProps } from "./components/worktree-missing-resolution-dialog";
export {
  buildWorktreeCreatePreview,
  deriveWorktreeBranch,
  deriveWorktreeParentDir,
  sanitizeWorktreeName,
} from "./lib/worktree-naming";
export { WorktreeAggregate } from "./components/worktree-aggregate";
export type { WorktreeAggregateProps } from "./components/worktree-aggregate";
export { WorkspaceWorkingDot } from "./components/workspace-working-dot";
export { WorkspaceBadge } from "./components/workspace-badge";
export type { WorkspaceBadgeProps } from "./components/workspace-badge";
export { unknownProjectIdentity, workspaceBadgeIdentity } from "./lib/workspace-badge-identity";
export type { WorkspaceBadgeIdentity } from "./lib/workspace-badge-identity";
export { workspaceWorkingLabel } from "./labels";
export type { WorkspaceWorkingDotProps } from "./components/workspace-working-dot";
export { WorktreeSubmenuPanel } from "./components/worktree-submenu-panel";
export { WORKTREE_SUBMENU_FRAME_CLASS } from "./components/worktree-submenu-constants";
export type { WorktreeSubmenuPanelProps } from "./components/worktree-submenu-panel";
export { WorktreeNest } from "./components/worktree-nest";
export type { WorktreeNestProps } from "./components/worktree-nest";
export { worktreeNestPresence } from "./lib/workspace-tree";
export type { WorktreeNestPresence } from "./lib/workspace-tree";
export { WorktreeNestRow } from "./components/worktree-nest-row";
export type { WorktreeNestRowProps } from "./components/worktree-nest-row";
export { WorktreeHoverSubmenu } from "./components/worktree-hover-submenu";
export type { WorktreeHoverSubmenuProps } from "./components/worktree-hover-submenu";
export { WorkspaceSetupDialog } from "./components/workspace-setup";
export type { WorkspaceSetupModel } from "./components/workspace-setup";
export { useWorkspaceSetupContent } from "./hooks/use-workspace-setup-content";
export type { WorkspaceSetupContent } from "./hooks/use-workspace-setup-content";
export type {
  WorkspaceSetupCollection,
  WorkspaceSetupDefaultsModel,
} from "./lib/workspace-setup-defaults";

// Assisted exit surface (Task 07)
export { WorktreeDetailDialog } from "./components/worktree-detail-dialog";
export { WorktreeExitProgressSurface } from "./components/worktree-exit-progress-surface";
export { WorktreeDetailHeader } from "./components/worktree-detail-header";
export { WorktreeStatusStrip } from "./components/worktree-status-strip";
export { WorktreeExitControl } from "./components/worktree-exit-control";
export { WorktreeCommitDialog } from "./components/worktree-commit-dialog";
export { AGENT_MESSAGE_PROMPT } from "./components/worktree-commit-dialog-copy";
export { WorktreeScopeBlock } from "./components/worktree-scope-block";
export { WorktreePrDialog } from "./components/worktree-pr-dialog";
export { WorktreePrActionRows } from "./components/worktree-pr-action-rows";
export type {
  WorktreePrActionKey,
  WorktreePrActionRow,
} from "./components/worktree-pr-action-rows";
export { WorktreeExitProgress as WorktreeExitProgressToast } from "./components/worktree-exit-progress";
export { WorktreePhaseSteps } from "./components/worktree-phase-steps";
export { WorktreeMergedEvidence } from "./components/worktree-merged-evidence";
export { useWorktreeDetailContext } from "./hooks/use-worktree-detail-context";
export type { WorktreeDetailModel } from "./hooks/use-worktree-detail-context";
export { toWorktreePrDialogModel } from "./lib/worktree-pr-rows";
export type { WorktreePrDialogMode, WorktreePrDialogModel } from "./lib/worktree-pr-rows";

export { useWorktreeRemovalSelection } from "./hooks/use-worktree-removal-selection";
export type { WorktreeRemovalBatch } from "./hooks/use-worktree-removal-selection";
export { WorktreeSelectionToolbar } from "./components/worktree-selection-toolbar";

export { WorktreeBulkRemoveDialog } from "./components/worktree-bulk-remove-dialog";

export {
  WorkspaceProjectActions,
  WorkspaceProjectContextMenu,
  WorkspaceProjectPointMenu,
  type WorkspaceProjectMenuPoint,
} from "./components/workspace-project-actions";
export { ProjectMenuHostContext, type ProjectMenuHost } from "./contexts/project-menu-host-context";
export type { ProjectMenuMove, ProjectMenuVerbs } from "./lib/project-menu";
export { WorkspaceManagement } from "./components/workspace-management";
