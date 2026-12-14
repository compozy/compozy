export type {
  ACPCaps,
  AnswerClarificationBody,
  AnswerClarificationResult,
  ApproveSessionParams,
  ClarificationPending,
  SessionInteractionRecord,
  SessionInteractionStatus,
  SessionInteractionsResponse,
  CreateSessionParams,
  FetchSessionEventsParams,
  PermissionDecision,
  NormalizedSessionTranscriptResponse,
  SessionEventPayload,
  SessionFailurePayload,
  SessionApprovalResponse,
  SessionEventsResponse,
  SessionHistoryResponse,
  SessionInputPayload,
  SessionInputsResponse,
  SessionMessage,
  SessionByIDResponse,
  SessionOwnerResponse,
  SessionPayload,
  SessionListTarget,
  SessionSupervisionPayload,
  SessionWorkSignalPayload,
  SessionWorkSignalKind,
  SessionQuietWarningPayload,
  SessionAttachment,
  SessionBusyInputDraft,
  SessionBusyInputHandler,
  SessionPromptAttachment,
  SessionPromptPayload,
  SessionPromptRequest,
  SessionPromptResponse,
  SessionStopResult,
  SessionPromptDirectTurn,
  SessionPromptResult,
  SessionPromptSendResult,
  PromoteSessionInputRequest,
  ReplaceSessionInputRequest,
  SessionGoalCommandResult,
  SessionGoalContext,
  SessionGoalResponse,
  SessionGoalSnapshot,
  SessionGoalStatus,
  GoalPromptMeta,
  SessionAttachResponse,
  SessionBadge,
  SessionPendingInteraction,
  SessionAttentionEventPayload,
  SessionAttentionSummary,
  OperatorNotificationEventPayload,
  MCPAuthGrantRejectedEventPayload,
  SessionCatalogEventPayload,
  SessionCommandPayload,
  SessionCommandsResponse,
  SessionRecapPayload,
  SessionRecapResponse,
  SessionUsagePayload,
  SessionUsageResponse,
  SessionRepairPayload,
  SessionRepairQuery,
  SessionRepairResponse,
  RenameSessionRequest,
  SessionRuntimeSelection,
  SessionResponse,
  SessionState,
  SessionListFilters,
  SessionTranscriptPage,
  SessionsResponse,
  SessionsQuery,
  SetSessionRuntimeRequest,
  SessionTranscriptResponse,
  TranscriptMarkerPayload,
  SessionDataParts,
  TranscriptMessage,
  TranscriptMessageRole,
  TurnHistoryPayload,
  UIMessage,
  SessionSearchIndexSummary,
} from "./types";
export type { SessionPromptRuntimeSnapshot } from "./contexts/session-prompt-runtime-context-value";
export { isEditableTarget } from "./lib/editable-target";
export {
  SessionPromptRuntimeProvider,
  type SessionPromptRuntimeProviderProps,
} from "./contexts/session-prompt-runtime-context";
export {
  SessionPromptRuntimeSelector,
  type SessionPromptRuntimeSelectorProps,
} from "./components/session-prompt-runtime-selector";
export {
  answerSessionClarification,
  archiveSession,
  approveSession,
  cancelQueuedSessionPrompt,
  cancelSessionPrompt,
  clearSessionInputs,
  clearSessionRuntime,
  ClarificationNotAnswerableError,
  compactSession,
  createSession,
  fetchSessionClarifications,
  fetchSessionInteractions,
  deleteSession,
  fetchSession,
  fetchSessionCommands,
  fetchSessionEvents,
  fetchSessionHistory,
  fetchSessionInputs,
  fetchSessionGoal,
  mutateSessionGoal,
  fetchSessionRecap,
  fetchSessionUsage,
  fetchSessionUsageTurns,
  fetchSessionTranscript,
  fetchSessions,
  promoteSessionInputToSteer,
  repairSession,
  renameSession,
  replaceSessionInput,
  sendSessionPrompt,
  setSessionRuntime,
  SessionApiError,
  SessionNotFoundError,
  stopSession,
  unarchiveSession,
} from "./adapters/session-api";
// Checkpoint rewind surface — API, preview, dialogs, picker, and palette routing (./rewind).
export * from "./rewind";
export { sessionPromptCapability } from "./lib/session-prompt-capability";
export { resetSessionPromptRecovery, sessionPromptRecovery } from "./lib/session-prompt-recovery";
export type { SessionPromptCapability } from "./lib/session-prompt-capability";
// Attachment surface — byte URLs, prompt parts, item shaping, cards; ./attachments is the public list.
export * from "./attachments";
export { formatMessageTimestamp, formatMessageTimestampFull } from "./lib/format-timestamp";
export { isProviderErrorEvent } from "./lib/provider-error";
export * from "./lib/session-display-title";
export * from "./hooks/use-session-display-title";
// Attention surface — badges, pending-interaction reads, list preferences, presence (./attention).
export {
  acquireSessionPresence,
  DEFAULT_SESSION_LIST_PREFERENCES,
  isFinishedBadge,
  isNeedsYouBadge,
  maskedAttentionNote,
  pendingClarifyCount,
  pendingCredentialCount,
  pendingInteractionReason,
  pendingPermissionCount,
  releaseSessionPresence,
  renewSessionPresence,
  SESSION_BADGE_SIGNAL,
  SESSION_BADGES,
  SESSION_BOARD_SORTS,
  SESSION_LIST_GROUP_BYS,
  SESSION_LIST_SORTS,
  SessionBadgeGlyph,
  SessionBadgeMark,
  SessionArchivedToggle,
  sessionAttentionClass,
  sessionBadgeSignal,
  sessionBadgeWordClass,
  sessionBoardSort,
  sessionListSortParam,
  toSessionBadge,
  toSessionListGroupBy,
  toSessionListSort,
  useSessionListGroups,
  useSessionListPreferences,
  sessionListManualSortNote,
  useSessionListView,
  useSessionPresence,
  type SessionAttentionClass,
  type SessionBadgeGlyphProps,
  type SessionBadgeMarkProps,
  type SessionBadgeSignal,
  type SessionBadgeToken,
  type SessionListGroupBy,
  type SessionListGroupSpec,
  type SessionListGroupsModel,
  type SessionListPreferences,
  type SessionListPreferencesModel,
  type SessionListSort,
  type SessionListViewModel,
} from "./attention";
export * from "./queue";
export {
  isSessionTransportDisconnected,
  SESSION_TRANSPORT_GRACE_MS,
  SESSION_TRANSPORT_LIVE,
  sessionTransportChip,
  transportGraceElapsed,
  type SessionTransportChipModel,
  type SessionTransportFailure,
  type SessionTransportHistoryReset,
  type SessionTransportPhase,
  type SessionTransportSnapshot,
} from "./lib/session-transport";
export type { SessionTransportState } from "./lib/session-transcript-thread-context-value";
export { SessionTransportChip } from "./components/session-transport-chip";
export {
  SessionTransportFailureNotice,
  SessionTransportHistoryResetNotice,
} from "./components/session-transport-notices";
export { sessionKeys } from "./lib/query-keys";
export { invalidateSessionAttention } from "./lib/session-seen-invalidation";
export { sessionRowKey } from "./lib/session-row-ref";
export { sessionLaunchPreviewOptions } from "./lib/session-catalog-options";
export {
  cachedForeignSessionOwner,
  resolveForeignSessionOwner,
  resolveSessionOwner,
  sessionOwnerDialogState,
} from "./lib/session-owner-resolution";
export { fetchSessionOwner } from "./adapters/session-owner-api";
export { consumeSessionFindSearch, requestSessionFind } from "./lib/session-find-request";
export {
  SESSION_WORKSPACE_SWITCH_STATES,
  takeSessionFindTarget,
  validateSessionDeepLinkSearch,
  type SessionDeepLinkSearch,
  type SessionFindTarget,
  type SessionWorkspaceSwitchState,
} from "./lib/session-deeplink-search";
export {
  sessionOwnerKeys,
  sessionOwnerOptions,
  type SessionOwnerDialogState,
  sessionClarificationsOptions,
  sessionCommandsOptions,
  sessionExpiredInteractionsOptions,
  sessionResolvedInteractionsOptions,
  sessionInputsOptions,
  sessionAttentionSummaryOptions,
  sessionDetailOptions,
  sessionEventsOptions,
  sessionHistoryOptions,
  sessionGoalOptions,
  sessionRecapOptions,
  sessionUsageOptions,
  sessionTranscriptOptions,
  sessionAcrossProfilesOptions,
  sessionScopedDetailOptions,
  sessionsListOptions,
} from "./lib/query-options";
export {
  canPromptSession,
  hasUnrecoverableRuntime,
  hasRunningSession,
  idleAttachableAgentNames,
  isSessionRunning,
  isUserControllableSession,
  runningAgentNames,
} from "./lib/session-running";
export {
  invalidateSessionMutationQueries,
  invalidateSessionOwnerLabelReads,
} from "./lib/session-query-invalidation";
// Busy-input surface — default mode, steer delivery, refusals, send outcome (./busy-input).
export * from "./busy-input";
export type {
  SessionGoalFeedback,
  SessionStoreContext,
  SessionStore,
} from "./stores/session-store";
export { sessionStore } from "./stores/session-store";

export type {
  SessionTranscriptThreadState,
  SessionTranscriptThreadStatus,
} from "./lib/session-transcript-thread-context-value";
export { SessionCreateProvider } from "./contexts/session-create-context";
export { ProjectMenuHostProvider } from "./components/project-menu-host-provider";
export type { SessionCreateOpenOptions } from "./lib/session-create-target";
export { createSessionCreateStore, type SessionCreateStore } from "./stores/session-create-store";

export {
  SessionCreateDialog,
  type SessionCreateDialogProps,
} from "./components/session-create-dialog";
export { SessionCreateDialogHost } from "./components/session-create-dialog-host";
export { SessionLoadOlderButton } from "./components/session-load-older-button";
export {
  SessionResumeFailure,
  type SessionResumeFailureProps,
} from "./components/session-resume-failure";
export {
  SessionRuntimeRecoveryNotice,
  type SessionRuntimeRecoveryNoticeProps,
} from "./components/session-runtime-recovery-notice";
export {
  SessionDiagnosticsNotice,
  type SessionDiagnosticsNoticeProps,
} from "./components/session-diagnostics-notice";
export {
  SessionStopAttentionNotice,
  type SessionStopAttentionNoticeProps,
} from "./components/session-stop-attention-notice";
export {
  STOP_VERIFICATION_FAILED_ATTENTION,
  sessionStopAttention,
  type SessionStopAttention,
} from "./lib/session-stop-attention";
export { SessionPanelToggle } from "./components/session-panel-toggle";
export { SessionReviewPanel } from "./components/session-review-panel";
export { SessionThinkingRow } from "./components/session-thinking-row";
export {
  agentCountLabel,
  deriveWorkingStatus,
  formatFrozenDuration,
  formatWorkingElapsed,
  type SessionLastTurn,
  type SessionLastTurnCause,
  type SessionWorkingStatus,
  type SessionWorkingStatusInput,
} from "./lib/session-working-status";
export {
  assistantMessageHasContent,
  deriveThinkingState,
  THINKING_FLICKER_GUARD_MS,
  thinkingGuardRemainingMs,
  type SessionThinkingState,
} from "./lib/session-thinking-state";
export {
  liveToolLabel,
  parallelToolLabel,
  toolVisualKind,
  toolVisualState,
  toolVisualStatus,
  type SessionToolKind,
  type SessionToolVisualState,
  type SessionToolVisualStatus,
} from "./lib/session-tool-visual-state";
export { getToolIcon, humanizeToolId, resolveRegisteredToolName } from "./lib/tool-labels";
export { ToolDiffBody } from "./components/tool-renderers/tool-diff-body";
export {
  formatPayloadSize,
  PAYLOAD_PREVIEW_MAX_LINES,
  payloadTruncationNote,
  truncatePayload,
  type PayloadTruncation,
} from "./lib/session-payload-truncation";
export {
  releaseFarTranscriptPages,
  TRANSCRIPT_KEEP_PAGES,
  transcriptPageIndexOf,
} from "./lib/session-transcript-window";
export { steerMarkerView, type SteerMarkerKind, type SteerMarkerView } from "./lib/steer-marker";
export {
  deriveSteerProvenance,
  emptySteerProvenance,
  type SteerMarkerRender,
  type SteerProvenance,
  type SteerProvenanceIndex,
} from "./lib/steer-provenance";
export { SteerProvenanceProvider } from "./lib/steer-provenance-context";
export {
  deriveTurnOutcomes,
  emptyTurnOutcomes,
  type SessionTurnOutcome,
  type SessionTurnOutcomes,
} from "./lib/session-turn-outcomes";
export { SessionTurnOutcomesProvider } from "./lib/session-turn-outcomes-context";
export { formatQuietDuration, formatQuietDurationWords } from "./lib/session-quiet-warning";
export { SessionStatusLine, type SessionStatusLineProps } from "./components/session-status-line";
export {
  SessionDeleteDialog,
  type SessionDeleteDialogProps,
} from "./components/session-delete-dialog";
export {
  SessionRenameDialog,
  type SessionRenameDialogProps,
} from "./components/session-rename-dialog";
export { DeferredSessionLaterDialog } from "./components/deferred-session-later-dialog";
export { SessionRowActions, type SessionRowActionsProps } from "./components/session-row-actions";
export { SessionList, type SessionListProps } from "./components/session-list/session-list";
export { preloadSessionEntry } from "./lib/session-entry-preload";
export { SessionSidebarSkeleton } from "./components/session-list/session-list-skeleton";
export { SessionSidebar, type SessionSidebarProps } from "./components/session-sidebar";
export { SessionSidebarLayout } from "./components/session-sidebar-layout";
export { sessionThreadFolds } from "./lib/session-sidebar-scope";
export { walkSessionList } from "./lib/session-list-stops";
export * from "./composer-focus";
export {
  buildSessionTree,
  childSessionSignalState,
  collectThreadSessions,
  sessionTreeRootId,
} from "./lib/session-hierarchy";
export { visibleSessionOrder, type VisibleSessionOrderOptions } from "./lib/session-folders";
export {
  sessionListVisibleOrder,
  type SessionListOrderSource,
} from "./lib/session-list-visible-order";
export {
  SessionWorkspaceSwitchDialog,
  type SessionWorkspaceSwitchDialogProps,
} from "./components/session-workspace-switch-dialog";
export { SessionToolCallRow, type SessionToolCallRowProps } from "./components/tool-call-card";
export { SessionSummaryDisclosure } from "./components/session-summary-disclosure";
export {
  SessionChatRuntimeProvider,
  type SessionChatRuntimeProviderProps,
} from "./components/session-chat-runtime-provider";
export { ThinkingBlock, type ThinkingBlockProps } from "./components/thinking-block";
export {
  PermissionDataPart,
  PermissionExpiredReceipt,
  PermissionReceipt,
  type PermissionExpiredReceiptProps,
  type PermissionReceiptProps,
} from "./components/permission-data-part";
export { PermissionDock, type PermissionDockProps } from "./components/permission-dock";
export { SessionQuestionsPanelContext } from "@/systems/session/lib/session-questions-panel-context";
export {
  SessionQuestionnaireDock,
  SessionQuestionnairePanel,
  type SessionQuestionnaireDockProps,
  type SessionQuestionnairePanelProps,
} from "@/systems/session/components/session-questionnaire";
export {
  SessionDecisionDock,
  type SessionDecisionDockProps,
} from "./components/session-decision-dock";
export {
  SessionGoalControls,
  type SessionGoalControlsProps,
} from "./components/goal/session-goal-controls";
export { SessionGoalStrip, type SessionGoalStripProps } from "./components/goal/session-goal-strip";
export {
  ClarificationReceipt,
  type ClarificationReceiptProps,
} from "./components/clarification-receipt";
export {
  ClarificationDataPart,
  type ClarificationDataPartProps,
} from "./components/clarification-data-part";
export { RuntimeActivityNotice } from "./components/runtime-activity-notice";
export {
  SessionCompactionItem,
  type SessionCompactionItemProps,
} from "./components/session-compaction-item";
export {
  SessionInspector,
  type InspectorUsage,
  type SessionInspectorProps,
} from "./components/session-inspector";
export * from "./components/session-inspector-section";
// Environment surface — worktree binding, fork, target selection (./environment).
export * from "./environment";
// Derive surface — continue (and fork) plus origin display (./derive).
export * from "./derive";
export * from "./computer-move";
// Board surface — Sessions board plus its pull-request facts (./board).
export * from "./board";
export { sendFirstPrompt, getFirstPromptSendFailed } from "./lib/session-first-prompt";
export * from "./quote";
export * from "./mentions";
export type { SessionSendAction } from "./lib/session-busy-input";
export * from "./hooks";
// Context surface — context meter, usage turns, and activity (./context).
export * from "./context";
export { SessionComposerMonitors } from "./components/session-composer-monitors";
export { SessionComposerMCP } from "./components/session-composer-mcp";
export { SessionDraftRuntimeProvider } from "./contexts/session-draft-runtime-provider";
export { SessionPromptRuntimeContext } from "./contexts/session-prompt-runtime-context-value";
export type { SessionThreadBranchChange, SessionThreadSegment } from "./lib/session-thread-branch";
export * from "./subagents";
export * from "./side-chat";
export {
  requestSessionTerminalToggle,
  subscribeSessionTerminalToggle,
} from "./lib/session-terminal-toggle-request";
// Processes surface — what a session left running and the stop/keep choice (./processes).
export * from "./processes";
export * from "./board-drawer";
export * from "./always-on";
export { useRemoteSessionsFanout } from "./hooks/use-remote-sessions-fanout";
export * from "./hooks/use-linked-search-scope";
export { useSessionSearch } from "./hooks/use-session-search";
export { useSessionSearchCounts, type SessionSearchCount } from "./hooks/use-session-search-counts";
export {
  useSessionSearchPreview,
  type SessionSearchPreviewModel,
  type SessionSearchPreviewTarget,
} from "./hooks/use-session-search-preview";
export { useSessionListAgentOptions } from "./hooks/use-session-list-filter-sources";
export * from "./components/session-search";
export { sessionCatalogScopedFilters } from "./lib/session-catalog-scope";
export type {
  SessionSearchComputer,
  SessionSearchMessageRow,
  SessionSearchResults,
  SessionSearchSessionRow,
  SessionSearchTargetRow,
} from "./hooks/use-session-search";
export { useRootTurnSettled, type SessionTurnRoot } from "./hooks/use-root-turn-settled";
export { markSessionDraftSent, setSessionDraftComputer } from "./lib/session-create-draft";
export { RemoteOfflineComposerBanner } from "./components/remote-offline-composer-banner";
export * from "./transcript-components";
export * from "./labels";
