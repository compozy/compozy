// @compozy/client-core: pure session logic shared by the web app and the phone app.
// It imports no React, no DOM, and no React Native (`_spec.md` § Architectural Boundaries).

export {
  COMPUTER_SESSION_PAGE_LIMIT,
  OFFLINE_COMPUTER_STATUS,
  isComputerOffline,
  mergeSessionPages,
  parseTimestamp,
  type ComputerSessionPageInput,
  type MergeableSession,
  type MergedSessionRow,
  type MergeSessionComputer,
} from "./sessions/merge-sessions";
export {
  SESSION_ATTENTION_GROUP_IDS,
  filterSessionGroupsByComputer,
  mergeSessions,
  sessionAttentionGroup,
  type AttentionSession,
  type SessionAttentionGroup,
  type SessionAttentionGroupId,
} from "./sessions/attention-groups";
export {
  resolveSessionTitle,
  sessionTitleNamesAgent,
  type SessionAgentLabelOf,
  type SessionDisplayIdentity,
} from "./sessions/display-title";
export { restartReason, type RestartReason } from "./sessions/restart-reason";

export type {
  AgentEventPayload,
  CompozyPermissionData,
  PromptDeliveryPayload,
  RuntimeActivityPayload,
  SessionCompactionItemData,
  SessionReportData,
  TokenUsagePayload,
  ToolArtifactRef,
  ToolImageRef,
  ToolMetadata,
  ToolUseResult,
} from "./messages/event-payloads";
export {
  deliveryCheckAlert,
  deriveToolRowStatus,
  hasToolInput,
  isAgentEventPayload,
  isCompactionItemData,
  isDeliveryCheckPayload,
  isSessionReportData,
  isSilentDeliveryCheck,
  messageHasCompactionPart,
  messageHasReportPart,
  parseToolUseResult,
  resolveToolResult,
  toolResultIsEmpty,
  type DeliveryCheckAlert,
  type ToolRowState,
  type ToolRowStatus,
  type ToolRowStatusInput,
} from "./messages/message-parts";
export { parseProviderFailure, type ProviderFailureText } from "./messages/provider-failure";
export {
  toolCardDetails,
  type ToolCardDetails,
  type ToolEntryRevision,
} from "./messages/tool-details";
export { isToolImagePayload } from "./messages/tool-images";
export {
  PERMISSION_DECISIONS,
  decisionAgent,
  isAllowPermissionDecision,
  normalizePermissionDecision,
  permissionCancellationStatus,
  permissionDecisionOptions,
  permissionSubject,
  primaryPermissionSubject,
  toPermissionRequest,
  type DecisionAgent,
  type IncompletePermission,
  type PermissionDecision,
  type PermissionPartData,
  type PermissionRequest,
} from "./messages/permission-parts";
export { permissionParameters, type PermissionParameter } from "./messages/permission-parameters";
export {
  isReachRequest,
  reachQuestion,
  type ReachPlace,
  type ReachQuestion,
} from "./messages/reach-question";
export {
  deriveDecidedPermissionRequestIds,
  derivePendingPermissions,
  type PermissionMessageLike,
} from "./messages/pending-permissions";

export {
  commandPreview,
  inferShellIntent,
  leadingCdDir,
  stripLeadingCd,
  type ShellIntent,
} from "./timeline/shell-intent";
export {
  alignLines,
  fileDiffStatForTool,
  splitLines,
  type AlignedDiffLine,
  type ToolFileDiffStat,
} from "./timeline/line-diff";

export {
  numberFromEventID,
  parseStreamPayload,
  sessionStreamQuery,
  type SessionStreamCursor,
} from "./stream/stream-cursor";
export {
  shareTranscriptOrder,
  withoutSupersededEntries,
  type TranscriptEntry,
  type TranscriptMessageLike,
} from "./stream/transcript-entries";
export {
  appendSyntheticTranscriptMessage,
  applyTranscriptDelta,
  applyTranscriptSnapshot,
  flattenTranscriptEntries,
  nextTranscriptPageParam,
  reconcileAdmittedPrompt,
  reconcileRefetchedTranscriptHead,
  reconcileTranscriptTail,
  transcriptFrameCanApply,
  transcriptPageFromResponse,
  transcriptPageMatchesFence,
  transcriptPageRequest,
  transcriptStreamCursor,
  type OlderTranscriptPageParam,
  type TranscriptFence,
  type TranscriptPage,
  type TranscriptPageParam,
  type TranscriptPageResponse,
  type TranscriptPages,
} from "./stream/transcript-pages";
export {
  SESSION_MOVED_EVENT_TYPE,
  SESSION_MOVE_EVENT_TYPES,
  entriesSessionMoveEvents,
  parseSessionMoveEvent,
  type ComputerMoveWritersPayload,
  type SessionMoveEvent,
  type SessionMoveLocation,
} from "./stream/session-move-events";
export {
  AVAILABLE_TRANSCRIPT,
  INITIAL_TRANSCRIPT_STREAM_STATE,
  reduceTranscriptStream,
  transcriptAvailabilityAfterMoves,
  transcriptAvailabilityForRefusal,
  type TranscriptAvailability,
  type TranscriptConnection,
  type TranscriptStreamAction,
  type TranscriptStreamState,
} from "./stream/transcript-stream";

export {
  PENDING_INTERACTION_STATUSES,
  PERMISSION_INTERACTION_KIND,
  QUESTION_INTERACTION_KIND,
  blockingQuestionPending,
  interactionBlocksAgent,
  isPermissionOfInteraction,
  isEarlierQuestion,
  isPendingInteraction,
  pendingInteractionPermission,
  pendingInteractions,
  type PendingInteraction,
} from "./interactions/pending-interactions";
export {
  buildNeedsYouQueue,
  needsYouItemKey,
  type NeedsYouComputerInput,
  type NeedsYouItem,
  type NeedsYouQueue,
  type NeedsYouSession,
} from "./interactions/needs-you-queue";
export {
  isDestructivePermissionChoice,
  permissionCardModel,
  permissionFieldLabel,
  permissionDecisionBody,
  questionAnswerBody,
  questionCardModel,
  questionSteps,
  questionSetBody,
  stepAnswerBody,
  type QuestionStep,
  type StepAnswer,
  type ClarificationAnswerRequest,
  type ClarificationPending,
  type ClarifyItem,
  type PermissionCardModel,
  type PermissionChoice,
  type QuestionCardModel,
  type QuestionChoice,
  type QuestionSource,
} from "./interactions/interaction-cards";
export {
  CLARIFY_EVENT_TYPE,
  clarifyAnsweredItems,
  clarifyAnswerLabel,
  derivePendingClarifyRequestIds,
  isClarifyEventData,
  parseClarifyEvent,
  type ClarifyAnsweredItem,
  type ClarifyEventRequest,
  type ClarifyEventView,
  type ClarifyStatus,
} from "./interactions/clarify-event";
export {
  interactionAnswerState,
  interactionReadState,
  interactionResolver,
  interactionStateForRefusal,
  type InteractionAnswerResult,
  type InteractionRead,
  type InteractionReader,
  type InteractionResolver,
  type InteractionState,
} from "./interactions/interaction-outcome";

export {
  PROMPT_SEND_HEADERS,
  canSendPrompt,
  createPromptSend,
  failPromptSend,
  promptSendBody,
  retryPromptSend,
  settlePromptSend,
  type PromptAttachmentRef,
  type PromptSend,
  type PromptSendMode,
  type PromptSendStatus,
  type SendPromptRequest,
  type SendPromptResult,
} from "./prompts/prompt-send";
