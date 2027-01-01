// What a loaded transcript says: messages between agents, steering, turn ends and timeline parts.
// Both apps read these facts. Each app writes the words.

export {
  indexMessagesById,
  resolveAgentMessageContent,
  resolveAgentMomentContent,
  type AgentMessageContent,
} from "./agent-message-content";
export {
  buildAgentMessageDrawerRows,
  type AgentMessageDrawerRow,
  type AgentMessageQuoteSpec,
} from "./agent-message-drawer-rows";
export {
  agentMessageSourcesById,
  canReuseAssistantTail,
  hasIdenticalPrefix,
  sameAgentMessageIndex,
  type TailDeltaSnapshot,
} from "./agent-message-equality";
export { messageIndexFacts } from "./agent-message-facts";
export { agentMessageIndex, EMPTY_AGENT_MESSAGE_INDEX } from "./agent-message-index";
export {
  agentMessageSectionSpan,
  nearestAgentMessageItem,
  resolveActiveItemKey,
  resolveMarkNavigation,
  summarizeAgentMessageMark,
  type AgentMessageMarkFaceSummary,
  type AgentMessageMarkSummary,
} from "./agent-message-marks";
export { contextOf, itemOfRow, talkOfTurn } from "./agent-message-queries";
export {
  agentMessageDeliveryKinds,
  agentMessageReplyOutcome,
  agentMessageShownOutcome,
  type AgentMessageDeliveryKind,
} from "./agent-message-status";
export {
  parseTranscriptRowKey,
  transcriptRowKey,
  type AgentMessageDerivedText,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessageMark,
  type AgentMessageMoment,
  type AgentMessagePeer,
  type AgentMessageRow,
  type AgentMessageSection,
  type AgentMessageSourceMessage,
  type AgentMessageSteerReceipt,
  type AgentMessageVerb,
  type TranscriptRowKey,
} from "./agent-message-types";
export { markdownLineToPlainText, stripMarkdownLineMarkers } from "./markdown-plain-text";
export {
  isProviderErrorEvent,
  isProviderFailureMarker,
  isProviderFailureRecord,
  isQuotaWaitRefusal,
  providerErrorDiagnostic,
  type ProviderErrorCode,
} from "./provider-error";
export {
  isFileMutationUnverifiedEvent,
  isOperationalStatusEvent,
  isQueueFailureMarker,
  isQueueRemovalMarker,
  isRuntimeActivityEvent,
  isSessionCancellationEvent,
  isSessionErrorEvent,
  isSilentTranscriptMarker,
  isTranscriptMarkerEvent,
  markerFromEvent,
  MCP_RELOADED_EVENT_TYPE,
} from "./runtime-activity-notice";
export {
  isRestartEvent,
  isRestartInterruption,
  type RestartOutcomes,
  restartOutcomes,
  type RestartRecord,
  restartRecord,
} from "./restart-event";
export {
  componentMessageOrigin,
  extensionMessageHost,
  isOperatorPrompt,
  queuedInputOrigin,
  SESSION_MESSAGE_PART_NAME,
  SESSION_PROMPT_TOOL_NAME,
  sessionMessageMetadata,
  sessionMessageOrigin,
  sessionMessageOriginFromPayload,
  sessionMonitorWakeMeta,
  sessionPromptMessageText,
  sessionReplyMeta,
  sessionSendKey,
  sessionSentMessagePart,
  type ComponentMessageOrigin,
  type SessionMessageMode,
  type SessionMessageOrigin,
  type SessionMonitorWakeMeta,
  type SessionMonitorWakeReason,
  type SessionReplyMeta,
  type SessionReplyOutcome,
  type SessionSentCallState,
  type SessionSentMessagePart,
} from "./session-message-payload";
export {
  messagePeerKey,
  sessionMessageReplyIndex,
  sessionReplyKey,
  sessionReplyTargetMessageId,
  sessionSentPeer,
  type SessionMessageReplyIndex,
  type SessionReplyPeer,
} from "./session-message-replies";
export {
  isSessionMoveMarker,
  parseSessionMoveArrival,
  sessionMoveArrivalBubbleText,
  sessionMoveArrivalKey,
  sessionMoveMarkerView,
  type SessionMoveArrivalLine,
  type SessionMoveCapture,
} from "./session-move-arrival";
export {
  isQuotaMarkerKind,
  isTurnNotSent,
  isVisibleQuotaMarker,
  quotaMarkerView,
  type QuotaMarkerView,
} from "./session-quota-marker";
export {
  replyRecipientKey,
  sentReplies,
  sentReplyRecipients,
  type ReplyRecipient,
} from "./session-sent-replies";
export {
  isInterruptedState,
  type SessionTimelineDataPart,
  type SessionTimelinePart,
  type SessionTimelineReasoningPart,
  type SessionTimelineTextPart,
  type SessionTimelineToolPart,
  type SessionTimelineWorkingPart,
} from "./session-timeline-parts";
export {
  deriveTurnOutcomes,
  emptyTurnOutcomes,
  type SessionTurnOutcome,
  type SessionTurnOutcomes,
} from "./session-turn-outcomes";
export {
  PROMPT_ACCEPTED_MARKER,
  PROMPT_STEERED_MARKER,
  PROMPT_SUPERSEDED_MARKER,
  steerMarker,
  type SteerMarker,
  type SteerMarkerKind,
} from "./steer-marker";
export {
  deriveSteerProvenance,
  emptySteerProvenance,
  type SteerMarkerRender,
  type SteerProvenance,
  type SteerProvenanceIndex,
} from "./steer-provenance";
export { steerProvenanceForMessages } from "./steer-provenance-cache";
export { createThreadStableValue, sameEntries } from "./thread-stable-value";
export { partTurnId, stringField, toTimelineParts } from "./timeline-message-parts";
export { isRecord } from "../internal/records";
export { toolMetadata, toolMetadataEqual } from "./tool-metadata";
export {
  instantMs,
  INTERRUPT_STOP_REASONS,
  isCompactionMessage,
  lastTurnParts,
  QUOTA_WAIT_CAUSE,
  SESSION_STOPPED_EVENT,
  sessionStopCause,
  SUPERVISION_STOPPED_EVENT,
  turnStopCause,
  type ThreadStatusMessage,
} from "./turn-stop";
