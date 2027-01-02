// Types
export type {
  AgentInstanceAway,
  AgentInstanceCheckMode,
  AgentInstanceCheckParams,
  AgentInstanceOccurrence,
  AgentInstanceProposalDisposition,
  AgentInstanceReadStatus,
  AgentDayCard,
  AgentInstanceReport,
  AgentInstanceReportKind,
  CheckSummary,
  PreviewProposal,
  ReadEvidence,
  RequiredReadSpec,
  TriageRemediation,
  UnsatisfiedRead,
  AgentAggregateFilter,
  AgentCatalogFilter,
  AgentCatalogItem,
  AgentCatalogResponse,
  AgentCatalogStableFilter,
  AgentHeartbeatHistoryResponse,
  AgentHeartbeatPayload,
  AgentHeartbeatStatusPayload,
  AgentGroupedCatalogItem,
  AgentInstanceCheckIn,
  AgentInstancePayload,
  AgentInstanceWirePayload,
  AgentMCPServer,
  AgentPayload,
  AgentResponse,
  AgentSoulHistoryResponse,
  AgentSoulPayload,
  AgentsResponse,
  CreateAgentParams,
  DeleteAgentHeartbeatParams,
  DeleteAgentHeartbeatResponse,
  DeleteAgentResponse,
  DeleteAgentSoulParams,
  DeleteAgentSoulResponse,
  DuplicateAgentParams,
  PutAgentHeartbeatParams,
  PutAgentHeartbeatResponse,
  PutAgentSoulParams,
  PutAgentSoulResponse,
  RollbackAgentHeartbeatParams,
  RollbackAgentHeartbeatResponse,
  RollbackAgentSoulParams,
  RollbackAgentSoulResponse,
  SessionAgentMain,
  UpdateAgentParams,
  ValidateAgentHeartbeatParams,
  ValidateAgentHeartbeatResponse,
  ValidateAgentSoulParams,
  ValidateAgentSoulResponse,
  WakeAgentHeartbeatParams,
  WakeAgentHeartbeatResponse,
} from "./types";

// Script approvals (the shell's bell)
export {
  ScriptApprovalsBellSection,
  type ScriptApprovalsBellSectionProps,
} from "./components/script-approvals-bell-section";
export { useScriptApprovals, type UseScriptApprovals } from "./hooks/use-script-approvals";
export type { ScriptApprovalItem } from "./lib/agent-script-approvals";

// Editors
export { AgentCheckInsEditor } from "./components/agent-editors/agent-check-ins-editor";
export { AgentMemoryEditor } from "./components/agent-editors/agent-memory-editor";
export { AgentStartingInstructions } from "./components/agent-editors/agent-starting-instructions";
export { AgentWhatItDoesEditor } from "./components/agent-editors/agent-what-it-does-editor";
export { AgentPermissionsEditor } from "./components/agent-editors/agent-permissions-editor";

// Deliveries
export { AgentDeliveriesPage } from "./components/agent-deliveries/agent-deliveries-page";

// Adapters
export {
  AgentSkillReviewApiError,
  isSkillReviewStale,
  type AgentSkillReviewRef,
} from "./adapters/agent-skill-review-api";
export { AgentInstanceApiError } from "./adapters/agent-instance-error";
export type { AgentMove, AgentMoveEndpoint, AgentMoveItem } from "./agent-move-types";
export {
  cancelAgentMove,
  fetchAgentInstance,
  restoreAgentMove,
  startAgentMove,
} from "./adapters/agent-move-api";
export {
  agentInstanceOptions,
  agentMoveOptions,
  agentMovePlanOptions,
  agentMoveSettled,
  invalidateAgentMove,
} from "./lib/agent-move-query-options";
export {
  AgentResumeError,
  agentResumeFailureCopy,
  type AgentResumeFailure,
} from "./lib/agent-instance-resume";
export {
  AgentApiError,
  isAgentNotFound,
  AgentDigestConflictError,
  AgentTargetExistsError,
  createAgent,
  deleteAgent,
  duplicateAgent,
  fetchAgent,
  fetchAgentAggregate,
  fetchAgentCatalog,
  fetchAgents,
  isAgentDigestConflict,
  isAgentTargetExists,
  updateAgent,
} from "./adapters/agent-api";
export {
  deleteAgentSoul,
  fetchAgentSoul,
  fetchAgentSoulHistory,
  putAgentSoul,
  rollbackAgentSoul,
  validateAgentSoul,
} from "./adapters/agent-soul-api";
export {
  deleteAgentHeartbeat,
  fetchAgentHeartbeat,
  fetchAgentHeartbeatHistory,
  fetchAgentHeartbeatStatus,
  putAgentHeartbeat,
  rollbackAgentHeartbeat,
  validateAgentHeartbeat,
  wakeAgentHeartbeat,
  type FetchAgentHeartbeatStatusParams,
} from "./adapters/agent-heartbeat-api";

// Query infrastructure
export { agentKeys } from "./lib/query-keys";
export {
  agentAggregateOptions,
  agentCatalogOptions,
  agentDetailOptions,
  agentHeartbeatHistoryOptions,
  agentHeartbeatOptions,
  agentHeartbeatStatusOptions,
  agentSoulHistoryOptions,
  agentSoulOptions,
  agentsListOptions,
  agentSkillReviewOptions,
  agentTeamOptions,
  automaticDecisionOptions,
  agentAskRulesOptions,
  proposalKindsOptions,
  agentDayCardsOptions,
  agentInstanceAwayOptions,
  agentInstanceCheckInsOptions,
  agentInstanceOccurrenceOptions,
  agentInstancesOptions,
  agentInstanceIndeterminateReportsOptions,
  agentInstanceProjectedReportsOptions,
  agentInstanceReportsOptions,
  agentMemoryOptions,
  agentToolsOptions,
} from "./lib/query-options";
export { useUnavailableEvidenceSessions } from "./hooks/use-agent-skill-evidence";
export { useAgentSkillReview, type AgentSkillReviewView } from "./hooks/use-agent-skill-review";
export { AgentSkillViewerDialog, SkillInstallConflictAlert } from "./skill-review-view";
export type {
  SkillAutomaticItem,
  SkillAutomaticKind,
  SkillReviewFile,
} from "./lib/agent-skill-review";

// Lib
export {
  agentPermissionLevels,
  agentPermissionSummary,
  permissionLabel,
  type AgentPermissionLevel,
} from "./lib/agent-permissions";
export {
  inheritedAgentRuntimeFields,
  normalizeRuntimeSpeed,
  resolveAgentRuntimeValue,
  resolveAgentSessionRuntimeValue,
} from "./lib/agent-effective-runtime";
export {
  AGENT_CREATE_ADVANCED_FIELDS,
  appendAgentCreateTokens,
  buildCreateAgentParams,
  buildDraftFromAgentPayload,
  buildDuplicateAgentParams,
  createDefaultAgentCreateDraft,
  parseAgentCreateCategoryPath,
  removeAgentCreateToken,
  splitAgentCreateTokens,
  updateAgentCreateScope,
  validateAgentCreateDraft,
  type AgentCreateDialogDraft,
  type AgentCreatePermission,
  type AgentCreatePermissionChoice,
  type AgentCreateFieldKey,
  type AgentCreateScope,
  type AgentCreateValidation,
  type AgentCreateValidationContext,
} from "./lib/agent-create-draft";
export {
  getAgentSessionStatus,
  type AgentSessionStatus,
  type AgentSessionStatusKind,
} from "./lib/session-status";
export {
  AGENT_CATEGORY_FOLDER_ID_PREFIX,
  AGENT_CATEGORY_LEAF_ID_PREFIX,
  AGENT_CATEGORY_LABEL_SEPARATOR,
  buildAgentCategoryTree,
  formatCategoryLabel,
  getAgentCategoryFolderId,
  getAgentLeafId,
  isAgentRootLevel,
  joinAgentCategorySegments,
  type AgentCategoryFolderNode,
  type AgentCategoryLeafNode,
  type AgentCategoryNode,
} from "./lib/agent-category";
export {
  hasActiveAgentFleetFilters,
  validateAgentsFleetSearch,
  type AgentsFleetSearch,
} from "./lib/agent-fleet-search";
export {
  filterAgentSessionsByStatus,
  validateAgentDetailSearch,
  AGENT_SESSION_FILTERS,
  type AgentDetailSearch,
  type AgentSessionFilter,
} from "./lib/agent-detail-search";
export {
  agentSettingsDestination,
  agentTabDestination,
  resolveAgentSettingsSearch,
  validateAgentSettingsSearch,
  AGENT_SETTINGS_SECTIONS,
  type AgentLegacyDestination,
  type AgentSettingsSearch,
  type AgentSettingsSection,
} from "./lib/agent-settings-search";
export {
  AGENT_EDITOR_PAGES,
  AGENT_PROFILE_PANELS,
  type AgentEditorPage,
  type AgentProfilePanel,
} from "./lib/agent-profile";
export {
  buildSettingsDraftFromAgent,
  buildUpdateAgentParams,
  isAgentSettingsDraftDirty,
  isKnownPermission,
  validateAgentSettingsDraft,
  type AgentSettingsDraft,
  type AgentSettingsValidation,
} from "./lib/agent-settings-draft";
export {
  formatAbsentList,
  formatAbsentListLabels,
  formatAbsentOverride,
} from "./lib/agent-absent-value";
export {
  agentNowLine,
  agentOverallState,
  agentPlaceFromInstance,
  agentsByAttention,
  buildAgentTeam,
  buildAgentTeamFilterFields,
  matchesAgentFilters,
  matchesAgentFocus,
  type AgentTeamFocus,
  type AgentTeamMember,
  type AgentTeamPlace,
} from "./lib/agent-team";
export { agentPausePlain, agentPauseShort } from "./lib/agent-pause-copy";
export { AGENT_PLACE_LATER } from "./lib/agent-create-draft";
export { formatAgentOwner, isAgentReadOnly } from "./lib/agent-ownership";
export { agentReserveFixedByConfig, agentReserveRoutes } from "./lib/agent-reserve-models";

// Hooks
export {
  useAgentAggregate,
  useAgentCatalog,
  useAgent,
  useAgents,
  useCreateAgent,
  useDeleteAgent,
  useDuplicateAgent,
  useUpdateAgent,
  type CreateAgentVariables,
  type DeleteAgentVariables,
  type DuplicateAgentVariables,
  type UpdateAgentVariables,
} from "./hooks/use-agents";
export {
  useAgentCreateDialog,
  type AgentCreateDialogApi,
  type AgentCreateDialogState,
} from "./hooks/use-agent-create-dialog";
export { useAgentSessions } from "./hooks/use-agent-sessions";
export {
  useAgentCatalogMetrics,
  type AgentCatalogMetrics,
} from "./hooks/use-agent-catalog-metrics";
export { useAgentRuntimeEditor } from "./hooks/use-agent-runtime-editor";
export {
  useAgentSoul,
  useAgentSoulHistory,
  useDeleteAgentSoul,
  usePutAgentSoul,
  useRollbackAgentSoul,
  useValidateAgentSoul,
} from "./hooks/use-agent-soul";
export {
  useAgentHeartbeat,
  useAgentHeartbeatHistory,
  useAgentHeartbeatStatus,
  useDeleteAgentHeartbeat,
  usePutAgentHeartbeat,
  useRollbackAgentHeartbeat,
  useValidateAgentHeartbeat,
  useWakeAgentHeartbeat,
} from "./hooks/use-agent-heartbeat";
export {
  useRetainedEditorDraft,
  type RetainedDraftPolicy,
} from "./hooks/use-retained-editor-draft";
export { retainedDraftKey, retainedEditorDraft } from "./lib/retained-editor-drafts";
export {
  useUnsavedGuard,
  type UseUnsavedGuardOptions,
  type UseUnsavedGuardResult,
} from "./hooks/use-unsaved-guard";
export { useAgentSettingsPage } from "./hooks/use-agent-settings-page";
export { useAgentDeleteFlow, type UseAgentDeleteFlowResult } from "./hooks/use-agent-delete-flow";

// Components
export { AgentIcon } from "./components/agent-icon";
export { providerIconMap } from "./components/provider-icon-map";
export {
  AgentDiagnosticsBanner,
  type AgentDiagnosticsBannerProps,
} from "./components/agent-diagnostics-banner";
export {
  AgentCommandSelect,
  type AgentCommandSelectProps,
} from "./components/agent-command-select";
export {
  AgentCommandMultiSelect,
  type AgentCommandMultiSelectProps,
} from "./components/agent-command-multi-select";
export { AgentProfileOverflow } from "./components/agent-profile/agent-profile-overflow";
export { AgentProfileHome } from "./components/agent-profile/agent-profile-home";
export { AgentWhereItWorks, AgentAddPlace } from "./components/agent-profile/agent-where-it-works";
export { useAgentProfile, type UseAgentProfile } from "./hooks/use-agent-profile";
export { AgentCreateScreen, type AgentCreateScreenProps } from "./components/agent-create-screen";
export { AgentMark } from "./components/agent-mark";
export {
  AgentIdentityChip,
  AgentIdentityLabel,
  AgentIdentityMark,
} from "./components/agent-identity-mark";
export {
  AgentPicker,
  AgentScopePicker,
  type AgentPickerProps,
  type AgentPlaceOption,
  type AgentScopePickerProps,
} from "./components/agent-add-pickers";
export { TokenListField, type TokenListFieldProps } from "./components/token-list-field";
export {
  AgentCreateHostProvider,
  type AgentCreateHostProviderProps,
  type AgentCreateHostValue,
} from "./components/agent-create-host";
export { useAgentCreateHost } from "./hooks/use-agent-create-host";
export {
  AgentFleetNewSessionButton,
  type AgentFleetNewSessionButtonProps,
} from "./components/agent-fleet-new-session-button";
export {
  AgentTeamPage,
  type AgentTeamPageProps,
  type AgentTeamStatus,
} from "./components/agent-team/agent-team-page";
export {
  AgentTeamToolbar,
  type AgentTeamToolbarProps,
} from "./components/agent-team/agent-team-toolbar";
export type { AgentAddPlaceActions } from "./components/agent-team/agent-team-parts";
export { AgentFleetSkeleton } from "./components/agent-fleet-skeleton";
export { useAgentWindowScope } from "./hooks/use-agent-window-scope";
export {
  useAgentIdentityResolverView,
  useAgentIdentityView,
} from "./hooks/use-agent-identity-view";
export type { AgentIdentityScope } from "./lib/agent-identity-context";
export { AgentIdentityProvider } from "./components/agent-identity-provider";
export { agentAvatarAppearance, humanizeAgentSlug } from "@compozy/client-core/identity";
export {
  agentIdentityOf,
  resolveAgentIdentity,
  type AgentIdentity,
  type AgentIdentitySource,
} from "./lib/agent-identity";
export {
  applyAgentInstanceUpdate,
  invalidateAgentInstanceReads,
  invalidateAgentInstances,
  useAgentInstanceActions,
  useResumeAgentInstances,
  useAgentInstanceCapacity,
  useAgentInstances,
  useAgentInstancesState,
  useAgentInstanceInScope,
  useCreateAgentInstance,
  useAlwaysOnAgents,
  useMarkAgentInstanceSeen,
} from "./hooks/use-agent-instances";
export { useEnsureAgentMain, type EnsureAgentMainInput } from "./hooks/use-ensure-agent-main";
export { useMinuteClock } from "./hooks/use-minute-clock";
export { useSessionAgentMains } from "./hooks/use-session-agent-mains";
export {
  agentPauseCopy,
  agentAuthorityCopy,
  agentUnattendedSteps,
  agentNextWakeLine,
  agentInstancePausedUnattended,
  GLOBAL_SCOPE,
  agentInstanceAvatarState,
  agentInstanceBinding,
  alwaysOnMainInstance,
  agentInstanceCapacity,
  type AgentInstanceCapacity,
  agentInstanceDefinitionGone,
  agentInstanceMoving,
  agentInstanceResumeBlocked,
  agentInstancesByUrgency,
  agentScopeLabel,
} from "./lib/agent-instance";
export { formatRelativeClock } from "./lib/agent-time";
export { useAgentMemorySummary } from "./hooks/use-agent-memory";
export {
  useHeartbeatSourceCatalog,
  useHeartbeatSourceCatalogQuery,
} from "./hooks/use-heartbeat-sources";
export { checkInSourceRefTitle } from "./lib/agent-check-in-sources";
export { agentFromOrphanInstance } from "./lib/agent-instance-wire";
export { proposalPickFailure, useProposalPick } from "./hooks/use-proposal-pick";
export {
  proposalDispositionFailure,
  useProposalDispositions,
  type ProposalDispositionVariables,
  type ProposalSnoozeVariables,
} from "./hooks/use-proposal-dispositions";
export {
  CheckInHistoryToolCalls,
  CheckInToolCallRows,
  CheckInToolCallsDisclosure,
  IncompleteReadAlert,
  JobReadStatusPill,
  ReadEvidenceList,
} from "./components/check-in-tool-calls";
export { ReportToolCalls } from "./components/report-tool-calls";
export {
  blockedReason,
  readStatusMeta,
  summarizeToolCalls,
  toolCallLine,
  toolCallRows,
  toolCallSummaryHasErrors,
  unsatisfiedReadReasonLabel,
  type CheckInToolCall,
  type CheckInToolSummary,
  type ReadStatusDisplayKind,
  type ToolCallRowView,
} from "./lib/agent-check-in-tool-calls";
export {
  markAgentInstanceSeen,
  runAgentInstanceCheck,
  unarchiveAgentInstance,
  type AgentInstanceRef,
} from "./adapters/agent-instance-api";
export {
  AgentIdentityCatalogContext,
  AgentIdentityScopeContext,
  noAgentCatalog,
} from "./lib/agent-identity-context";
export { InlineCodeText } from "./components/inline-code-text";
export {
  dismissAgentInstanceProposal,
  runAgentInstanceReadPreview,
  snoozeAgentInstanceProposal,
  unsnoozeAgentInstanceProposal,
  type RunReadPreviewParams,
} from "./adapters/agent-instance-actions-api";
export { isMemoryRule, parseMemoryFile } from "./lib/agent-memory-notes";
export { checkInReason } from "./lib/agent-check-in-activity";
export { releaseProposalKind } from "./adapters/agent-check-in-controls";
export { setAgentAskRule } from "./adapters/agent-decision-api";
