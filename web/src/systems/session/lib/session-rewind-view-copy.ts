/**
 * Pure presentation copy helpers for `SessionRewindDialogView` (`_dx.md`, `_uiux.md` S2).
 * Kept free of runtime/network imports so prototypes and Storybook can import views directly
 * without tripping `proto.config.ts` runtime guards.
 */
import type { RewindFileIneligibleReason, SessionRewindPreview } from "./session-rewind-types";

export function shortCommitSha(sha: string | undefined): string | undefined {
  if (!sha) return undefined;
  const trimmed = sha.trim();
  if (!trimmed) return undefined;
  return trimmed.length > 7 ? trimmed.slice(0, 7) : trimmed;
}

export function ineligibleRewindMessage(preview: SessionRewindPreview): string {
  const reason: RewindFileIneligibleReason = preview.fileRestoreIneligibleReason;
  if (reason === "shared_workspace") {
    if (preview.conflictingSessions.length > 0) {
      const names = preview.conflictingSessions.map(item => item.title).join(", ");
      return `File restore isn't available here. Another session (${names}) shares this checkout. You can still rewind the conversation.`;
    }
    return "File restore isn't available here. Another session shares this checkout. You can still rewind the conversation.";
  }
  switch (reason) {
    case "not_git_repo":
      return "File restore isn't available in non-Git folders. You can still rewind the conversation.";
    case "broad_directory":
      return "File restore isn't available in this directory. You can still rewind the conversation.";
    case "capture_failed":
    case "snapshot_failed":
    case "capture_timeout":
      return "No file snapshot was saved before this turn. You can still rewind the conversation.";
    case "pruned":
      return "The file snapshot for this older checkpoint was pruned. You can still rewind the conversation.";
    case "checkout_mismatch":
      return "This session moved to a different worktree after that checkpoint. Rewind the conversation only or switch back first.";
    case "checkout_unavailable":
      return "The session checkout directory is no longer available on disk. You can still rewind the conversation.";
    case "mid_turn_boundary":
      return "File snapshots are captured at the start of each turn. You can still rewind the conversation to this message.";
    case "files_read_scope_required":
      return "File preview requires file access on this device. You can still rewind the conversation.";
    case "disabled":
    case "checkpoints_disabled":
      return "File checkpoints are turned off in settings. You can still rewind the conversation.";
    case "user_scope":
      return "File restore requires a workspace checkout. You can still rewind the conversation.";
    case "managed_session":
      return "File restore isn't available in managed sessions. You can still rewind the conversation.";
    case "skipped_path_conflict":
      return "An excluded or oversized file conflicts with file restoration. You can still rewind the conversation.";
    case "files_unavailable":
      return "No file snapshot is available for this checkpoint. You can still rewind the conversation.";
    case "recovery_incomplete":
      return "A previous file restore did not finish recovering. Inspect the checkout on disk and acknowledge recovery before restoring files again, or rewind the conversation only.";
    default:
      return "File restore isn't available for this checkpoint. You can still rewind the conversation.";
  }
}
