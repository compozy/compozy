/**
 * The session system's checkpoint rewind surface: API contracts, query options,
 * hooks, pure presentation views, dialog containers, and palette/window routing.
 */
export {
  AUTHORITATIVE_REWIND_REFUSAL_CODES,
  isAuthoritativeRewindRefusal,
  listSessionCheckpoints,
  previewSessionRewind,
  recoverCheckoutRewind,
  rewindSession,
} from "./adapters/session-rewind-api";
export type {
  ListSessionCheckpointsParams,
  RecoverCheckoutRewindRequest,
  RecoverCheckoutRewindResponse,
  SessionCheckpointFileState,
  SessionCheckpointPayload,
  SessionCheckpointsResponse,
  SessionRewindConflictingSession,
  SessionRewindFileAction,
  SessionRewindPreviewRequest,
  SessionRewindPreviewResponse,
  SessionRewindRequest,
  SessionRewindRestoredFile,
  SessionRewindResult,
} from "./adapters/session-rewind-api";
export {
  DEFAULT_CHECKPOINTS_PAGE_LIMIT,
  DEFAULT_PREVIEW_FILES_LIMIT,
  sessionCheckpointsOptions,
  sessionRewindPreviewOptions,
} from "./lib/session-checkpoints-options";
export {
  SessionRewindContext,
  type SessionRewindRequestHandler,
  type SessionRewindTarget,
} from "./contexts/session-rewind-context-value";
export { SessionRewindToHereAction } from "./components/session-rewind-to-here-action";
export {
  SessionRewindDialog,
  type SessionRewindDialogProps,
} from "./components/session-rewind-dialog";
export {
  SessionRewindDialogView,
  type SessionRewindDialogViewProps,
} from "./components/session-rewind-dialog-view";
export {
  SessionCheckpointPickerDialog,
  type SessionCheckpointPickerDialogProps,
} from "./components/session-checkpoint-picker-dialog";
export {
  SessionCheckpointPickerDialogView,
  type SessionCheckpointPickerDialogViewProps,
} from "./components/session-checkpoint-picker-dialog-view";
export {
  canRewindSession,
  formatCheckpointRelativeTime,
  ineligibleRewindMessage,
  mapRewindErrorToState,
  parseRewindCommand,
  sessionRewindRefusal,
  shortCommitSha,
} from "./lib/session-rewind-copy";
export {
  notifySessionRewindCommitted,
  subscribeSessionRewindCommitted,
} from "./lib/session-rewind-committed";
export {
  requestSessionRewindPicker,
  requestWindowSessionRewindPicker,
  sessionRewindOfferStore,
  subscribeSessionRewindPicker,
  subscribeWindowSessionRewindPicker,
} from "./lib/session-rewind-request";
export type {
  RewindCheckpointFileState,
  RewindConflictingSession,
  RewindFileAction,
  RewindFileChange,
  RewindFileIneligibleReason,
  RewindMode,
  SessionCheckpointItem,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "./lib/session-rewind-types";
