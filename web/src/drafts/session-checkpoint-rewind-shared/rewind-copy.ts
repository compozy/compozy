/**
 * Plain-language operator copy helpers for session checkpoint rewind (`COPY.md`, `_uiux.md`).
 */
import type { RewindFileIneligibleReason, SessionRewindPreview } from "./rewind-types";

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
    case "snapshot_failed":
      return "No file snapshot was saved before this turn. You can still rewind the conversation.";
    case "checkout_mismatch":
      return "This session moved to a different worktree after that checkpoint. Rewind the conversation only or switch back first.";
    case "mid_turn_boundary":
      return "File snapshots are captured at the start of each turn. You can still rewind the conversation to this message.";
    case "files_read_scope_required":
      return "File preview requires file access on this device. You can still rewind the conversation.";
    case "checkpoints_disabled":
      return "File checkpoints are turned off in settings. You can still rewind the conversation.";
    default:
      return "File restore isn't available for this checkpoint. You can still rewind the conversation.";
  }
}
