/**
 * Plain-language operator copy, eligibility, and error mapping helpers for
 * session checkpoint rewind (`COPY.md`, `_dx.md`, `_uiux.md`).
 */
import { SessionApiError, SessionNotFoundError } from "../adapters/session-api-errors";
import { isAuthoritativeRewindRefusal } from "../adapters/session-rewind-api";
import type { SessionPayload } from "../types";
import { sessionMoveIsSealed } from "./session-move-state";
import type {
  RewindFileIneligibleReason,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "./session-rewind-types";

/**
 * Client-side mirror of daemon rewind eligibility (`_spec.md` Business Rule 2).
 * Returns plain-language refusal copy when ineligible, or `null` when eligible.
 */
export function sessionRewindRefusal(
  session: Pick<SessionPayload, "archived_at" | "computer_move" | "lineage" | "type">,
  options: { hasLiveGoal?: boolean } = {}
): string | null {
  if (session.archived_at !== null) {
    return "Unarchive this session before rewinding.";
  }
  if (sessionMoveIsSealed(session.computer_move)) {
    return "This session moved to another computer.";
  }
  if (
    (session.type ?? "user") !== "user" ||
    session.lineage?.kind === "spawn" ||
    options.hasLiveGoal === true
  ) {
    return "Managed sessions cannot be rewound.";
  }
  return null;
}

export function canRewindSession(
  session: Pick<SessionPayload, "archived_at" | "computer_move" | "lineage" | "type">,
  options: { hasLiveGoal?: boolean } = {}
): boolean {
  return sessionRewindRefusal(session, options) === null;
}

/**
 * Matches `/rewind` with optional trailing search query in the composer.
 */
export function parseRewindCommand(text: string): { query: string } | null {
  const match = /^\/rewind(?:\s+([\s\S]*))?$/.exec(text.trim());
  if (!match) return null;
  return { query: (match[1] ?? "").trim() };
}

/** Compact relative age label for checkpoint rows (`just now`, `2m ago`, `3h ago`, `2d ago`). */
export function formatCheckpointRelativeTime(isoTimestamp: string, nowMs = Date.now()): string {
  const parsed = Date.parse(isoTimestamp);
  if (Number.isNaN(parsed)) return "";
  const diffSeconds = Math.max(0, Math.floor((nowMs - parsed) / 1000));
  if (diffSeconds < 45) return "just now";
  const minutes = Math.floor(diffSeconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  return `${days}d ago`;
}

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

const FILE_ONLY_FALLBACK_CODES: ReadonlySet<string> = new Set([
  "rewind_plan_changed",
  "rewind_shared_workspace",
  "rewind_files_unavailable",
  "rewind_checkout_mismatch",
  "rewind_checkout_unavailable",
  "rewind_skipped_path_conflict",
  "rewind_recovery_incomplete",
  "remote_scope_required",
]);

/** Maps a preview or commit failure into a structured dialog alert state. */
export function mapRewindErrorToState(
  error: unknown,
  options: { attemptLocked: boolean; mode: "files" | "conversation" }
): SessionRewindErrorState {
  if (error instanceof SessionNotFoundError) {
    return {
      code: "session_not_found",
      title: "Session not found",
      description: "This session is no longer available.",
      canSwitchToConversationOnly: false,
      attemptLocked: false,
      blocksConfirm: true,
    };
  }

  if (error instanceof SessionApiError) {
    const code = error.code ?? "unknown";
    const authoritative = isAuthoritativeRewindRefusal(error);
    const attemptLocked = options.attemptLocked && !authoritative;
    if (attemptLocked) {
      return {
        code,
        title: "Rewind outcome unconfirmed",
        description:
          error.message ||
          "Could not confirm whether the rewind completed. Try again to check the original request.",
        canSwitchToConversationOnly: false,
        attemptLocked: true,
        blocksConfirm: true,
      };
    }

    const canSwitchToConversationOnly =
      options.mode === "files" &&
      (FILE_ONLY_FALLBACK_CODES.has(code) ||
        (code === "rewind_file_restore_failed" && error.details?.rolled_back === "true"));

    switch (code) {
      case "session_not_found":
        return {
          code,
          title: "Session not found",
          description: "This session is no longer available.",
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_target_not_found":
        return {
          code,
          title: "Checkpoint no longer available",
          description: error.message || "Checkpoint message not found in this session.",
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_plan_changed":
        return {
          code,
          title: "Workspace files changed since the preview",
          description:
            error.message ||
            "Workspace files changed since the preview. Refresh the preview and confirm again.",
          canSwitchToConversationOnly: options.mode === "files",
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_fence_conflict":
        return {
          code,
          title: "The conversation changed",
          description: error.message || "The conversation changed. Refresh and try again.",
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_stop_timeout":
        return {
          code,
          title: "The active turn did not stop in time",
          description:
            error.message ||
            "The active turn did not stop in time. Wait for it to settle and try again.",
          canSwitchToConversationOnly: false,
          attemptLocked: false,
          blocksConfirm: true,
        };
      case "rewind_recovery_incomplete": {
        const rawRecoveryRoot = error.details?.recovery_checkout_root;
        const recoveryCheckoutRoot =
          typeof rawRecoveryRoot === "string" && rawRecoveryRoot.trim().length > 0
            ? rawRecoveryRoot
            : undefined;
        return {
          code,
          title: "Previous file restore needs recovery",
          description:
            error.message ||
            "A previous file restore did not finish recovering. Inspect the checkout before restoring files again.",
          canSwitchToConversationOnly: options.mode === "files",
          attemptLocked: false,
          canRecoverCheckout: true,
          ...(recoveryCheckoutRoot ? { recoveryCheckoutRoot } : {}),
          blocksConfirm: true,
        };
      }
      case "rewind_file_restore_failed": {
        const rolledBack = error.details?.rolled_back === "true";
        return {
          code,
          title: rolledBack ? "Could not restore workspace files" : "Rewind outcome unconfirmed",
          description:
            error.message ||
            (rolledBack
              ? "Could not restore workspace files from the checkpoint snapshot. No conversation changes were committed."
              : "Could not confirm whether workspace files were restored. Try again to check the original request."),
          canSwitchToConversationOnly,
          attemptLocked: !rolledBack && options.attemptLocked,
          canRecoverCheckout: !rolledBack,
          blocksConfirm: true,
        };
      }
      case "rewind_shared_workspace":
        return {
          code,
          title: "Another session shares this checkout",
          description:
            error.message ||
            "File restore requires an isolated checkout. Another session shares this checkout. Rewind conversation only instead.",
          canSwitchToConversationOnly: options.mode === "files",
          attemptLocked: false,
          blocksConfirm: true,
        };
      default:
        return {
          code,
          title: attemptLocked ? "Rewind status unconfirmed" : "Couldn't rewind this session",
          description:
            error.message ||
            (attemptLocked
              ? "The connection was interrupted before confirmation arrived. Try again to check the same rewind request."
              : "Refresh the preview and try again."),
          canSwitchToConversationOnly,
          attemptLocked,
          blocksConfirm: true,
        };
    }
  }

  return {
    code: "network_error",
    title: options.attemptLocked ? "Rewind status unconfirmed" : "Couldn't reach this session",
    description:
      error instanceof Error && error.message
        ? error.message
        : options.attemptLocked
          ? "The connection was interrupted before confirmation arrived. Try again to check the same rewind request."
          : "Check your connection and try again.",
    canSwitchToConversationOnly: false,
    attemptLocked: options.attemptLocked,
    blocksConfirm: true,
  };
}
