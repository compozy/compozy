// Public API for the terminal system. Cross-system imports come through here
// and never reach into internals.

export {
  TerminalApiError,
  TerminalProtocolError,
  answerTerminalInputRequest,
  closeTerminal,
  controlTerminalRecording,
  createTerminal,
  fetchTerminalActivity,
  fetchTerminals,
  fetchTerminalsAggregate,
  fetchTerminalInputRequestProjection,
  rejectTerminalInputRequest,
  signalTerminal,
  waitTerminal,
} from "./adapters/terminal-api";
export { TerminalStoreProvider } from "./contexts/terminal-store-context";
export {
  useTerminalAttachment,
  type TerminalAttachment,
  type TerminalAttachmentSocketFactory,
  type UseTerminalAttachmentOptions,
} from "./hooks/use-terminal-attachment";
export { useTerminalReplay } from "./hooks/use-terminal-replay";
export { useTerminalCatalogLive } from "./hooks/use-terminal-catalog-live";
export { useTerminalStore } from "./hooks/use-terminal-store";

export {
  AsciicastPlayback,
  formatPlaybackClock,
  parseAsciicast,
  AsciicastParseError,
  type Asciicast,
  type AsciicastFrame,
} from "./lib/asciicast";
export {
  projectTerminalBadge,
  type TerminalBadgeInput,
  type TerminalBadgeProjection,
} from "./lib/terminal-badge";
export {
  parseTerminalCatalogEvent,
  reconcileTerminalCatalog,
  TERMINAL_CATALOG_EVENTS,
  TERMINAL_STREAM_EVENTS,
  type TerminalCatalogEvent,
} from "./lib/terminal-catalog-stream";
export {
  terminalApprovalCopy,
  terminalConfidenceCopy,
  terminalErrorCopy,
  terminalExitCopy,
  terminalGapCopy,
  terminalDisplayTitle,
  terminalInputOutcomeCopy,
} from "./lib/terminal-copy";
export { terminalJournalActorLabel } from "./lib/terminal-journal-actor";
export {
  terminalOpenedByLabel,
  terminalRemoteOwner,
  terminalSessionOwner,
  type TerminalRemoteOwner,
} from "./lib/terminal-owner";
export {
  copyTerminalJournalCommand,
  terminalJournalOutputSummary,
} from "./lib/terminal-journal-copy";
export { formatTerminalJournalClock } from "./lib/terminal-journal-clock";
export {
  shouldKeepTerminalJournalHost,
  type TerminalJournalHostRetention,
} from "./lib/terminal-journal-host";
export {
  buildTerminalQuote,
  copySourcedTerminalQuote,
  parseTerminalQuote,
  sourcedTerminalQuoteText,
  terminalQuoteFromSelection,
  terminalSelectionLines,
  type TerminalQuote,
} from "./lib/terminal-quote";
export {
  clearChooseSessionTerminalQuote,
  holdChooseSessionTerminalQuote,
  peekChooseSessionTerminalQuote,
  takeChooseSessionTerminalQuote,
} from "./lib/terminal-quote-choose";
export {
  clearPendingTerminalCommand,
  holdPendingTerminalCommand,
  takePendingTerminalCommand,
} from "./lib/terminal-pending-command";
export {
  clearPendingTerminalQuote,
  holdPendingTerminalQuote,
  peekPendingTerminalQuote,
  takePendingTerminalQuote,
} from "./lib/terminal-quote-pending";
export {
  TERMINAL_ALL_PROFILES_KEY,
  TERMINAL_JOURNAL_PAGE_SIZE,
  terminalJournalFiltersWithDefaults,
  terminalKeys,
} from "./lib/query-keys";
export {
  terminalCatalogQuery,
  terminalInputRequestsQuery,
  terminalJournalQuery,
  terminalRecordingQuery,
  terminalScope,
  type TerminalProfileQueryScope,
  type TerminalQueryScope,
} from "./lib/query-options";
export {
  terminalAggregateQuery,
  terminalAggregateScope,
  terminalAggregateStreamPath,
  type TerminalAggregateScope,
} from "./lib/aggregate-query";
export {
  useSessionTerminals,
  type SessionTerminalsResult,
  type SessionTerminalsScope,
} from "./hooks/use-session-terminals";
export {
  projectTerminals,
  sessionTerminals,
  sessionTerminalState,
  sessionTerminalTitle,
  terminalBelongsToSession,
  terminalFolderName,
  type SessionTerminal,
  type SessionTerminals,
  type SessionTerminalState,
} from "./lib/session-terminals";
export { terminalAttentionLocation } from "./lib/terminal-attention-location";
export {
  terminalInputAttentionTitle,
  terminalInputRequestTitle,
  terminalInputStackNeedsOrigin,
} from "./lib/terminal-input-identity";
export { terminalRedactedInputCopy } from "./lib/terminal-redacted-marker";
export { useTerminalInputAnswer } from "./hooks/use-terminal-input-answer";
export {
  TerminalProtocolClient,
  type TerminalStreamHandlers,
  type TerminalStreamSink,
  type TerminalStreamStatus,
} from "./lib/terminal-protocol-client";
export { terminalStoreLogic, type TerminalPaneState } from "./stores/terminal-store";
export { useTerminalJournalUnlocked } from "./hooks/use-terminal-journal-unlocked";
export { unlockTerminalJournal } from "./stores/terminal-journal-unlock-store";

export {
  SessionTerminalBlock,
  type SessionTerminalBlockProps,
} from "./components/session-terminal-block";
export {
  TerminalApprovalDetail,
  type TerminalApprovalDetailProps,
} from "./components/terminal-approval-detail";
export {
  TerminalEmptyState,
  TerminalExpiredState,
  TerminalNotFoundState,
} from "./components/terminal-empty-states";
export { TerminalGrantRow } from "./components/terminal-grant-row";
export {
  TerminalListRow,
  TerminalListRowLabel,
  type TerminalListRowLabelProps,
  type TerminalListRowProps,
} from "./components/terminal-list-row";
export {
  isTerminalBroaderDecisionForbidden,
  terminalGrantFromToolGrant,
  type TerminalGrant,
  type TerminalGrantKind,
} from "./lib/terminal-grant";
export {
  terminalAlwaysAllowLabel,
  terminalAskTitle,
  terminalAttentionReason,
  terminalGrantLabel,
  terminalIdFromDetail,
  terminalRejectOnceLabel,
} from "./lib/terminal-permission-copy";
export { useKnownTerminalTitle } from "./hooks/use-known-terminal-title";
export {
  isTerminalPermission,
  terminalBlockedRememberedDecisions,
  terminalPermissionDetail,
  type TerminalPermissionDetail,
  type TerminalPermissionRisk,
} from "./lib/terminal-permission";
export {
  terminalInstanceKey,
  terminalInstanceKeyInScope,
  terminalScopeKey,
} from "./lib/terminal-scope-key";
export { TerminalHeader } from "./components/terminal-header";
export {
  TerminalInputRequestCard,
  TerminalInputResolvedRow,
} from "./components/terminal-input-request";
export {
  TerminalInputRequestStack,
  type TerminalInputRequestStackProps,
} from "./components/terminal-input-request-stack";
export { TerminalJournalDetail } from "./components/terminal-journal-detail";
export {
  terminalJournalChipsFromFilters,
  terminalJournalFilterFields,
  terminalJournalFiltersFromChips,
} from "./lib/terminal-journal-filter-fields";
export {
  TerminalJournalHead,
  TerminalJournalPanel,
  type TerminalJournalPanelProps,
} from "./components/terminal-journal-panel";
export { TerminalGapSeam, TerminalStreamNotice } from "./components/terminal-notices";
export { TerminalPane } from "./components/terminal-pane";
export { TerminalPipeLogPane } from "./components/terminal-pipe-log-pane";
export { TerminalQuoteBlock, TerminalSelectionActions } from "./components/terminal-quote-block";
export { TerminalRecordingPlayer } from "./components/terminal-recording-player";
export {
  useTerminalCatalogStream,
  type TerminalCatalogEventSourceFactory,
  type UseTerminalCatalogStreamOptions,
} from "./hooks/use-terminal-catalog-stream";
export {
  useTerminalAggregateStream,
  type TerminalAggregateEventSourceFactory,
  type UseTerminalAggregateStreamOptions,
} from "./hooks/use-terminal-aggregate-stream";
export { useTerminalRecordings } from "./hooks/use-terminal-recordings";
export type { TerminalOwnerSession, TerminalRestart } from "./lib/terminal-window-actions";
export {
  applyRecordingStopSuccess,
  type TerminalRecordingMap,
} from "./lib/terminal-recording-state";
export {
  TerminalLimitDialog,
  type TerminalLimitDialogProps,
} from "./components/terminal-limit-dialog";
export {
  TerminalWindowApp,
  type TerminalWindowActions,
  type TerminalWindowAppProps,
} from "./components/terminal-window-app";
export {
  TerminalAggregateSkeleton,
  TerminalRecordingSkeleton,
  TerminalWindowSkeleton,
  type TerminalWindowSkeletonProps,
} from "./components/terminal-skeletons";

export type {
  TerminalActivity,
  TerminalApproval,
  TerminalDetectedBy,
  TerminalExit,
  TerminalInfo,
  TerminalInputOutcome,
  TerminalInputActorProjection,
  TerminalInputRequestProjection,
  TerminalPendingInputRequest,
  TerminalInputRequest,
  TerminalResolvedInputRequest,
  TerminalJournalEntry,
  TerminalJournalFilters,
  TerminalJournalPage,
  TerminalMode,
  TerminalScopeKey,
  TerminalScopeParams,
  TerminalSignal,
  TerminalViewerIdentity,
  TerminalWaitResult,
  TerminalWaitUntil,
} from "./types";
