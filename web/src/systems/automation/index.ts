// Types
export type {
  AutomationDiscardedEvent,
  AutomationFireLimit,
  AutomationJob,
  AutomationJobListFilter,
  AutomationJobsListResponse,
  AutomationJobStableFilter,
  AutomationRetry,
  AutomationRun,
  AutomationRunHistoryFilter,
  AutomationRunListFilter,
  AutomationRunStatus,
  AutomationSuggestion,
  AutomationSuggestionAcceptanceResponse,
  AutomationSuggestionDismissalResponse,
  AutomationSuggestionsListResponse,
  AutomationSuggestionStatus,
  AutomationSuggestionsSource,
  AutomationSchedule,
  AutomationScheduleMode,
  AutomationSchedulerState,
  AutomationScope,
  AutomationScopeFilter,
  AutomationSource,
  AutomationTrigger,
  AutomationTriggerFilter,
  AutomationTriggerListFilter,
  AutomationTriggersListResponse,
  AutomationTriggerStableFilter,
  CreateAutomationJobRequest,
  CreateAutomationTriggerRequest,
  UpdateAutomationJobRequest,
  UpdateAutomationTriggerRequest,
} from "./types";

// Adapters
export {
  AutomationApiError,
  createAutomationJob,
  createAutomationTrigger,
  deleteAutomationJob,
  deleteAutomationTrigger,
  getAutomationJob,
  getAutomationTrigger,
  listAutomationJobRuns,
  listAutomationJobs,
  listAutomationRuns,
  listAutomationTriggerRuns,
  listAutomationTriggers,
  triggerAutomationJob,
  updateAutomationJob,
  updateAutomationTrigger,
} from "./adapters/automation-api";
export {
  acceptAutomationSuggestion,
  dismissAutomationSuggestion,
  listAutomationSuggestions,
  listAutomationSuggestionsAggregate,
} from "./adapters/automation-suggestions-api";

// Query infrastructure
export { automationSuggestionsSource } from "./lib/automation-suggestions-source";
export { automationKeys } from "./lib/query-keys";
export {
  buildAutomationJobRequest,
  buildAutomationTriggerRequest,
} from "./lib/automation-requests";
export {
  automationJobDetailOptions,
  automationJobRunsOptions,
  automationJobsListOptions,
  automationRunsListOptions,
  automationSuggestionsListOptions,
  automationSuggestionsSourceOptions,
  automationTriggerDetailOptions,
  automationTriggerRunsOptions,
  automationTriggersListOptions,
} from "./lib/query-options";
export type { AutomationLoopTarget, AutomationTargetMode } from "./lib/automation-drafts";
export {
  LOOP_TARGET_KIND,
  RETIRED_TARGET_KIND,
  automationJobToDraft,
  automationJobUpdateFromDraft,
  automationTargetMode,
  automationTriggerToDraft,
  automationTriggerUpdateFromDraft,
  createAutomationJobDraft,
  createAutomationTriggerDraft,
  createLoopTargetJobDraft,
  createLoopTargetTriggerDraft,
  emptyLoopTarget,
  loopTargetWorkspaceId,
  normalizeAutomationRetry,
  retryDraftForStrategy,
  setJobTargetMode,
  setTriggerTargetMode,
} from "./lib/automation-drafts";
export type { AutomationDialogHandle } from "./lib/dialog-handle";
export { createAutomationDialogHandle } from "./lib/dialog-handle";
// Shared target projection for agent- and loop-backed automation surfaces.
export { projectAutomationTarget, type AutomationTargetProjection } from "./lib/automation-target";
export {
  automationSourceLabel,
  automationScopeLabel,
  automationLastRunLabel,
  automationLastRunMeta,
  automationRunStateGlyph,
  describeFireLimit,
  formatPromptPreview,
  formatRelativeTime,
  formatRunDuration,
} from "./lib/automation-formatters";
export {
  applyAutomationFilterChips,
  automationFiltersToChips,
  buildAutomationFilterFields,
} from "./lib/automation-list-filters";
export {
  automationListLoopFilter,
  automationRouteHasActiveFilters,
  parseAutomationEnabled,
  parseAutomationSource,
  automationEditorSeed,
  automationsStartView,
  automationDetailSearchFrom,
  automationListingSearch,
  parseAutomationTarget,
  validateAutomationDetailSearch,
  type AutomationEditorSeed,
  canonicalAutomationsSearch,
  validateAutomationsSearch,
  type AutomationDetailRouteSearch,
  type AutomationsRouteSearch,
} from "./lib/automation-route-search";
export { parseAutomationDetailPath } from "./lib/automation-detail-path";
export { AUTOMATION_START_ICON } from "./lib/automation-start-icon";
export type { AutomationEditorSection } from "./lib/automation-form-draft";
export {
  automationLocationLabel,
  automationTimeStat,
  compareAutomationViews,
  toAutomationView,
  type AutomationDoes,
  type AutomationFormDoes,
  type AutomationListTarget,
  type AutomationEntityKind,
  type AutomationLastRun,
  type AutomationStart,
  type AutomationView,
  type AutomationViewContext,
} from "./lib/automation-view";
export {
  automationSentenceIsIncomplete,
  automationSentenceText,
  describeAutomation,
  describeSchedule,
  isRetiredAutomationTarget,
  type AutomationDraft,
  type AutomationSentence,
  type AutomationSentenceSegment,
  type SentenceContext,
} from "./lib/automation-sentence";
export { automationLastRanAt } from "./lib/automation-detail";
export { automationReadStatusBadge, type JobReadStatusBadge } from "./lib/automation-read-status";
export type { AutomationEntity } from "./lib/automation-entity";
export {
  automationEditorWorkspaceId,
  automationMatchesActiveWorkspace,
  automationWorkspaceAccessError,
} from "./lib/workspace-access";
export type {
  AutomationFilterHandlers,
  AutomationFilterState,
} from "./lib/automation-list-filters";
// Hooks
export {
  useAutomationCheckTest,
  useAutomationDiscarded,
  type AutomationCheckTest,
  type AutomationDiscarded,
} from "./hooks/use-automation-checks";
export { useAutomationLinkedAction } from "./hooks/use-linked-actions";
export { automationTimeZoneOf, useAutomationTimeZone } from "./hooks/use-automation-time-zone";
export {
  useAutomationJob,
  useAutomationJobs,
  useAutomationJobRuns,
  useAutomationRuns,
  useAutomationTrigger,
  useAutomationTriggers,
  useAutomationTriggerRuns,
} from "./hooks/use-automation";
export {
  useCreateAutomationJob,
  useCreateAutomationTrigger,
  useDeleteAutomationJob,
  useDeleteAutomationTrigger,
  useTriggerAutomationJob,
  useUpdateAutomationJob,
  useUpdateAutomationTrigger,
} from "./hooks/use-automation-actions";
export {
  useAutomationEditor,
  type AutomationEditorCreateOptions,
  type AutomationSaveResult,
} from "./hooks/use-automation-editor";
export {
  useAcceptAutomationSuggestion,
  useDismissAutomationSuggestion,
} from "./hooks/use-automation-suggestion-actions";
export { useAutomationSuggestions } from "./hooks/use-automation-suggestions";

// Components
export {
  AutomationDetailPanel,
  type AutomationDetailPanelProps,
  type AutomationDetailStatus,
} from "./components/automation-detail/automation-detail-panel";
export { AutomationDeleteAction } from "./components/automation-delete-action";
export { AutomationInspectSheet } from "./components/automation-detail/automation-inspect-sheet";
export { AutomationEditorDialog } from "./components/automation-editor-dialog";
export { AutomationListFilters } from "./components/automation-list-filters";
export { AutomationCatalogShell } from "./components/automation-catalog-shell";
export { AutomationCatalogSkeleton } from "./components/automation-catalog-skeleton";
export { AutomationDetailSkeleton } from "./components/automation-detail/automation-detail-skeleton";
export { AutomationRow, type AutomationItemControls } from "./components/automation-row";
export { AutomationCard } from "./components/automation-card";
export { AutomationStartViews } from "./components/automation-start-views";
export {
  AutomationSuggestionsCard,
  type AutomationSuggestionsCardProps,
  type AutomationSuggestionPendingAction,
} from "./components/automation-suggestions-card";
export { AutomationSuggestionsPanel } from "./components/automation-suggestions-panel";
export { automationRunProject } from "./lib/automation-run-model";
