// Narrow public entry for the terminal system.
//
// Everything exported here is free of the emulator, so a surface that merely
// *mentions* terminals — the session decision dock, the remembered-decisions
// section, the composer's quote slot — can import it without pulling the
// terminal chunk into a bundle its users may never open. The full barrel
// (`@/systems/terminal`) stays behind a lazy boundary.

export {
  TerminalApprovalDetail,
  type TerminalApprovalDetailProps,
} from "./components/terminal-approval-detail";
export { TerminalGrantRow } from "./components/terminal-grant-row";
export {
  TerminalListRow,
  TerminalListRowLabel,
  type TerminalListRowLabelProps,
  type TerminalListRowProps,
} from "./components/terminal-list-row";
export { useTerminalRunAgain } from "./hooks/use-terminal-run-again";
export { useTerminalRestartable } from "./hooks/use-terminal-restartable";
export { dismissTerminalRecord, runTerminalAgain } from "./adapters/terminal-runs-api";
export {
  terminalRunAgainLabel,
  terminalRunAgainRefusalNote,
  type TerminalRunAgainRefusal,
} from "./lib/terminal-ended";
export { terminalRunAgainRefusal } from "./lib/terminal-run-again-refusal";
export {
  terminalNeedsPerson,
  terminalRelaunchStop,
  terminalStartsAgainNow,
} from "./lib/terminal-relaunch";
export { terminalRun } from "./lib/terminal-run";
export { useKnownTerminalTitle } from "./hooks/use-known-terminal-title";
export {
  isTerminalBroaderDecisionForbidden,
  terminalGrantFromToolGrant,
  type TerminalGrant,
  type TerminalGrantKind,
  type ToolApprovalGrantLike,
} from "./lib/terminal-grant";
export {
  terminalAlwaysAllowLabel,
  terminalAskTitle,
  terminalAttentionReason,
  terminalGrantLabel,
  terminalIdFromDetail,
  terminalRejectOnceLabel,
} from "./lib/terminal-permission-copy";
export { TerminalQuoteBlock, TerminalSelectionActions } from "./components/terminal-quote-block";
export {
  isTerminalPermission,
  reachTerminalPermissionDetail,
  terminalBlockedRememberedDecisions,
  terminalPermissionDetail,
  type TerminalPermissionDetail,
  type TerminalPermissionRisk,
} from "./lib/terminal-permission";
export {
  buildTerminalQuote,
  copySourcedTerminalQuote,
  parseTerminalQuote,
  sourcedTerminalQuoteText,
  terminalQuoteFromSelection,
  terminalSelectionLines,
  type TerminalErrorPreview,
  type TerminalQuote,
} from "./lib/terminal-quote";
export {
  clearPendingTerminalQuote,
  holdPendingTerminalQuote,
  peekPendingTerminalQuote,
  takePendingTerminalQuote,
} from "./lib/terminal-quote-pending";
export {
  clearChooseSessionTerminalQuote,
  holdChooseSessionTerminalQuote,
  peekChooseSessionTerminalQuote,
  takeChooseSessionTerminalQuote,
} from "./lib/terminal-quote-choose";
export {
  terminalApprovalCopy,
  terminalConfidenceCopy,
  terminalExitCopy,
  terminalInputOutcomeCopy,
  terminalReplayFailedCopy,
} from "./lib/terminal-copy";
// The dock reads the badge without ever opening a terminal, so the projection
// belongs on the emulator-free entry alongside the other mention-only surfaces.
export {
  projectTerminalBadge,
  type TerminalBadgeInput,
  type TerminalBadgeProjection,
} from "./lib/terminal-badge";
// Session transcript blocks need replay and catalog types without opening the
// Terminal app.
export {
  clearPendingTerminalCommand,
  holdPendingTerminalCommand,
  takePendingTerminalCommand,
} from "./lib/terminal-pending-command";
export {
  closeTerminal,
  createTerminal,
  fetchTerminalActivity,
  signalTerminal,
  TerminalApiError,
  TerminalProtocolError,
  waitTerminal,
} from "./adapters/terminal-api";
export { useTerminalReplay } from "./hooks/use-terminal-replay";
export { useTerminalCatalogStream } from "./hooks/use-terminal-catalog-stream";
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
  terminalEndTime,
  terminalFolderName,
  type SessionTerminal,
  type SessionTerminals,
  type SessionTerminalState,
} from "./lib/session-terminals";
export { terminalCatalogQuery, terminalScope } from "./lib/catalog-query";
export { terminalKeys } from "./lib/query-keys";
// The conversation answers a terminal without the emulator: the same field, the same rules.
export {
  TerminalInputRequestForm,
  type TerminalInputRequestFormProps,
} from "./components/terminal-input-request-form";
export { TerminalInputRequestGlyph } from "./components/terminal-input-request";
export { useTerminalInputAnswer } from "./hooks/use-terminal-input-answer";
export { useTerminalInputExpiry } from "./hooks/use-terminal-input-expiry";
export { rejectTerminalInputRequest } from "./adapters/terminal-api";
export { terminalInputRequestTitle } from "./lib/terminal-input-identity";
export { terminalInputLateOutcome } from "./lib/terminal-input-settled";
export { terminalInputRequestsQuery } from "./lib/query-options";
export type {
  TerminalActivity,
  TerminalEnded,
  TerminalExit,
  TerminalInfo,
  TerminalInputOutcome,
  TerminalInputRequest,
  TerminalResolvedInputRequest,
  TerminalSignal,
  TerminalViewerIdentity,
} from "./types";
