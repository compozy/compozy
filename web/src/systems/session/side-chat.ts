/**
 * The session system's side chat surface (`_spec.md` side chat): the side panel's pure views, the
 * list/open/lifecycle hooks, the head toggle, and the window-scoped shortcut requests. Grouped so
 * the public barrel reads as one contract.
 */
export {
  type DeleteSessionSideResult,
  deleteSessionSide,
  fetchSessionSides,
  openSessionSide,
  type OpenSessionSideRequest,
  type OpenSessionSideResult,
  type PromoteSessionSideResult,
  promoteSessionSide,
  type SessionSideItem,
  type SessionSidesResponse,
} from "./adapters/session-side-api";
export { SessionSendToMainAction } from "./components/side-chat/session-send-to-main-action";
export { SessionSideCloseDialog } from "./components/side-chat/session-side-close-dialog";
export {
  SessionSideDeleteDialog,
  type SessionSideDeleteDialogProps,
} from "./components/side-chat/session-side-delete-dialog";
export {
  SessionSideDraftComposer,
  type SessionSideDraftComposerProps,
} from "./components/side-chat/session-side-draft-composer";
export {
  SessionSideHeader,
  SessionSideHeaderButton,
  SessionSideHeaderRow,
} from "./components/side-chat/session-side-header";
export type {
  SessionSideCurrent,
  SessionSideDraftTab,
  SessionSideHeaderModel,
} from "./components/side-chat/session-side-header-model";
export {
  SessionSidePanelBody,
  type SessionSideDraftHero,
  type SessionSidePanelBodyState,
} from "./components/side-chat/session-side-panel-body";
export { SessionSideQuestionNotice } from "./components/side-chat/session-side-question-notice";
export { SessionSideSignalMark } from "./components/side-chat/session-side-signal-mark";
export { SessionSideSubagentTitle } from "./components/side-chat/session-side-subagent-title";
export { SessionTranscriptSelectionToolbar } from "./components/side-chat/session-transcript-selection-toolbar";
export { SessionSideThreadBoundary } from "./components/side-chat/session-side-thread-boundary";
export type {
  SessionSideDraft,
  SessionSideDraftAttachment,
  SessionSideDrillIn,
  SessionSidePanelState,
} from "./contexts/session-side-panel-state";
export { isSideDraftEmpty, sideDraftSending } from "./contexts/session-side-panel-state";
export { SessionSideSendToMainContext } from "./contexts/session-side-send-to-main-context";
export { appendToSessionComposer } from "./lib/session-composer-append";
export { useCloseSideChat } from "./hooks/use-close-side-chat";
export {
  newSideChatKey,
  type SideChatOpenInput,
  type SideChatStagedFile,
  useOpenSideChat,
} from "./hooks/use-open-side-chat";
export {
  type SessionSidesModel,
  useSessionHasSideChats,
  useSessionSides,
} from "./hooks/use-session-sides";
export { type SideChatDeleteOutcome, useSideChatLifecycle } from "./hooks/use-side-chat-lifecycle";
export { type SideDraftComposerModel, useSideDraftComposer } from "./hooks/use-side-draft-composer";
export {
  appendToComposerDraft,
  canHostSideChats,
  closedSideChats,
  isSideChatSession,
  newSideDraftId,
  nextSideChatId,
  openSideChats,
  parseSideCommand,
  sideChatCopy,
  sideChatPanelToggle,
  SIDE_CHAT_QUOTE_MAX,
  SIDE_CHAT_TITLE_MAX,
  sideChatHostRefusal,
  sideChatQuote,
  sideChatTitle,
  sideChatTitleError,
  sideDraftTitle,
} from "./lib/session-side";
export {
  type SideChatSignal,
  type SideChatSignalKind,
  sideChatNeedsYou,
  sideChatRunning,
  sideChatSignal,
  sideChatStoppable,
  sideChatUnread,
} from "./lib/session-side-signal";
export { isSessionSidesQuery, sessionSidesOptions } from "./lib/session-side-query-options";
// The panel's focus handoff to the main session's composer or pending permission.
export {
  findSessionFocusTarget,
  SESSION_FOCUS_TARGET,
  type SessionFocusTarget,
} from "./lib/session-focus-target";
export {
  requestSessionNewSideChat,
  requestSessionSideToggle,
  subscribeSessionNewSideChat,
  subscribeSessionSideToggle,
} from "./lib/session-side-toggle-request";
