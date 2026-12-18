/**
 * Pure presentation types for `SessionRewindDialogView` and
 * `SessionCheckpointPickerDialogView` (`_dx.md`, `_uiux.md` S2–S3).
 */

export type RewindFileAction = "modified" | "deleted" | "created";

export interface RewindFileChange {
  path: string;
  action: RewindFileAction;
  insertions?: number;
  deletions?: number;
}

export interface RewindConflictingSession {
  sessionId: string;
  title: string;
  state: string;
}

export type RewindFileIneligibleReason =
  | ""
  | "shared_workspace"
  | "not_git_repo"
  | "broad_directory"
  | "capture_failed"
  | "snapshot_failed"
  | "capture_timeout"
  | "checkout_mismatch"
  | "checkout_unavailable"
  | "mid_turn_boundary"
  | "files_read_scope_required"
  | "disabled"
  | "checkpoints_disabled"
  | "user_scope"
  | "managed_session"
  | "skipped_path_conflict"
  | "files_unavailable"
  | "pruned"
  | "recovery_incomplete"
  | (string & {});

export type RewindMode = "files" | "conversation";

export type RewindCheckpointFileState = "ready" | "unavailable" | "failed" | "pruned";

export interface SessionCheckpointItem {
  messageId: string;
  turnId: string;
  checkpointIndex: number;
  createdAtLabel: string;
  promptPreview: string;
  attachmentCount: number;
  fileState: RewindCheckpointFileState;
  unavailableReason?: string;
  filesChanged: number;
  insertions: number;
  deletions: number;
  checkoutRoot?: string;
}

export interface SessionRewindPreview {
  targetMessageId: string;
  targetCheckpointIndex?: number;
  targetCreatedAtLabel: string;
  targetPromptPreview: string;
  targetAttachmentCount: number;
  discardedTurns: number;
  discardedMessages: number;
  activeTurnRunning: boolean;
  hasOpenDecision: boolean;
  pendingInputs: number;
  fileRestoreEligible: boolean;
  fileRestoreIneligibleReason: RewindFileIneligibleReason;
  hasHiddenConflicts: boolean;
  conflictingSessions: readonly RewindConflictingSession[];
  headMoved: boolean;
  checkpointHeadSha?: string;
  currentHeadSha?: string;
  filesToRestore: readonly RewindFileChange[];
  remainingFiles?: readonly RewindFileChange[];
  filesTruncated: boolean;
  totalFilesToRestore: number;
  /** Authorized exact recovery checkout root supplied by the daemon (`CR-006`). Never guessed. */
  recoveryCheckoutRoot?: string;
  /** Deterministic digest of pending recovery records inspected for this checkout (`ARCH-2`). */
  recoveryToken?: string;
}

export interface SessionRewindErrorState {
  code: string;
  title: string;
  description: string;
  /** True only after confirmed non-commit when conversation-only fallback makes sense. */
  canSwitchToConversationOnly: boolean;
  /** True when the error is an ambiguous outcome and the original immutable attempt stays locked. */
  attemptLocked?: boolean;
  /** True when the operator can acknowledge and clear an incomplete checkout recovery block. */
  canRecoverCheckout?: boolean;
  /** Authorized exact recovery checkout root from 409 error details (`CR-006`). Never guessed. */
  recoveryCheckoutRoot?: string;
  /** Deterministic recovery token from 409 error details (`ARCH-2`). */
  recoveryToken?: string;
  /** True when the error blocks confirming even in conversation-only mode until refreshed. */
  blocksConfirm?: boolean;
}
