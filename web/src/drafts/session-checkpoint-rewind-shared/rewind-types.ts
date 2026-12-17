/**
 * Pure presentation types for the session checkpoint rewind prototype and its
 * reusable views (`SessionRewindDialogView`, `SessionCheckpointPickerDialogView`).
 * Mirrors `_dx.md` and `_uiux.md` without pulling runtime or query dependencies.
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
  state: "active" | "stopped";
}

export type RewindFileIneligibleReason =
  | ""
  | "shared_workspace"
  | "not_git_repo"
  | "snapshot_failed"
  | "checkout_mismatch"
  | "mid_turn_boundary"
  | "files_read_scope_required"
  | "checkpoints_disabled";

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
}

export interface SessionRewindPreview {
  targetMessageId: string;
  targetCheckpointIndex: number;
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
}

export interface SessionRewindErrorState {
  code:
    | "rewind_plan_changed"
    | "rewind_file_restore_failed"
    | "rewind_fence_conflict"
    | "rewind_stop_timeout"
    | "rewind_recovery_incomplete";
  title: string;
  description: string;
  canSwitchToConversationOnly: boolean;
}
