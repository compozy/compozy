import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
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

export function ineligibleRewindMessage(
  preview: SessionRewindPreview,
  locale: Locale = getLocale()
): string {
  const reason: RewindFileIneligibleReason = preview.fileRestoreIneligibleReason;
  if (reason === "shared_workspace") {
    if (preview.conflictingSessions.length > 0) {
      const names = preview.conflictingSessions.map(item => item.title).join(", ");
      return m.session_management_file_restore_isnt_available_here_another_session_names(
        { names },
        { locale }
      );
    }
    return m.session_management_file_restore_isnt_available_here_another_session_shares(
      {},
      { locale }
    );
  }
  switch (reason) {
    case "not_git_repo":
      return m.session_management_file_restore_isnt_available_in_non_git_folders({}, { locale });
    case "broad_directory":
      return m.session_management_file_restore_isnt_available_in_this_directory_you({}, { locale });
    case "capture_failed":
    case "snapshot_failed":
    case "capture_timeout":
      return m.session_management_no_file_snapshot_was_saved_before_this_turn({}, { locale });
    case "pruned":
      return m.session_management_the_file_snapshot_for_this_older_checkpoint_was({}, { locale });
    case "checkout_mismatch":
      return m.session_management_this_session_moved_to_a_different_worktree_after({}, { locale });
    case "checkout_unavailable":
      return m.session_management_the_session_checkout_directory_is_no_longer_available(
        {},
        { locale }
      );
    case "mid_turn_boundary":
      return m.session_management_file_snapshots_are_captured_at_the_start_of({}, { locale });
    case "files_read_scope_required":
      return m.session_management_file_preview_requires_file_access_on_this_device({}, { locale });
    case "disabled":
    case "checkpoints_disabled":
      return m.session_management_file_checkpoints_are_turned_off_in_settings_you({}, { locale });
    case "user_scope":
      return m.session_management_file_restore_requires_a_workspace_checkout_you_can(
        {},
        { locale }
      );
    case "managed_session":
      return m.session_management_file_restore_isnt_available_in_managed_sessions_you(
        {},
        { locale }
      );
    case "skipped_path_conflict":
      return m.session_management_an_excluded_or_oversized_file_conflicts_with_file({}, { locale });
    case "files_unavailable":
      return m.session_management_no_file_snapshot_is_available_for_this_checkpoint({}, { locale });
    case "recovery_incomplete":
      return m.session_management_a_previous_file_restore_did_not_finish_recovering_2(
        {},
        { locale }
      );
    default:
      return m.session_management_file_restore_isnt_available_for_this_checkpoint_you(
        {},
        { locale }
      );
  }
}
