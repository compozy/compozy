import { toast } from "@compozy/ui";

import { createClientId } from "@/lib/client-id";

import type {
  SessionRewindPreviewResponse,
  SessionRewindRequest,
  SessionRewindRestoredFile,
  SessionRewindResult,
} from "../adapters/session-rewind-api";
import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import type { RewindMode, SessionRewindPreview } from "./session-rewind-types";

export function previewVersionKey(preview: SessionRewindPreviewResponse): string {
  return [
    preview.target_message_id,
    preview.transcript_epoch,
    preview.generation,
    preview.max_sequence,
    preview.restore_plan_digest ?? "",
  ].join("|");
}

export function canRestoreFilesForPreview(preview: SessionRewindPreviewResponse): boolean {
  return (
    preview.file_restore_eligible &&
    preview.total_files_to_restore > 0 &&
    Boolean(preview.restore_plan_digest?.trim())
  );
}

export function defaultModeForPreview(preview: SessionRewindPreviewResponse): RewindMode {
  return canRestoreFilesForPreview(preview) ? "files" : "conversation";
}

export function toViewPreview(
  raw: SessionRewindPreviewResponse,
  target: SessionRewindTarget,
  extraFiles: readonly SessionRewindRestoredFile[]
): SessionRewindPreview {
  const combinedFiles =
    extraFiles.length > 0 ? [...raw.files_to_restore, ...extraFiles] : raw.files_to_restore;
  return {
    targetMessageId: raw.target_message_id,
    targetCheckpointIndex: target.checkpointIndex,
    targetCreatedAtLabel: target.createdAtLabel ?? "",
    targetPromptPreview: raw.target_prompt_preview || target.promptPreview,
    targetAttachmentCount: raw.target_attachment_count || target.attachmentCount,
    discardedTurns: raw.discarded_turns,
    discardedMessages: raw.discarded_messages,
    activeTurnRunning: raw.active_turn_running,
    hasOpenDecision: raw.has_open_decision,
    pendingInputs: raw.pending_inputs,
    fileRestoreEligible: raw.file_restore_eligible,
    fileRestoreIneligibleReason: raw.file_restore_ineligible_reason,
    hasHiddenConflicts: raw.has_hidden_conflicts,
    conflictingSessions: raw.conflicting_sessions.map(item => ({
      sessionId: item.session_id,
      title: item.title,
      state: item.state,
    })),
    headMoved: raw.head_moved,
    checkpointHeadSha: raw.checkpoint_head_sha,
    currentHeadSha: raw.current_head_sha,
    filesToRestore: combinedFiles,
    filesTruncated: raw.files_truncated,
    totalFilesToRestore: raw.total_files_to_restore,
    ...(raw.recovery_checkout_root ? { recoveryCheckoutRoot: raw.recovery_checkout_root } : {}),
    ...(raw.recovery_token ? { recoveryToken: raw.recovery_token } : {}),
  };
}

export function buildLockedRequest(
  preview: SessionRewindPreviewResponse,
  mode: RewindMode
): SessionRewindRequest {
  const restoreFiles = mode === "files";
  return {
    message_id: preview.target_message_id,
    idempotency_key: createClientId(),
    expected_epoch: preview.transcript_epoch,
    expected_generation: preview.generation,
    expected_max_sequence: preview.max_sequence,
    restore_files: restoreFiles,
    ...(restoreFiles && preview.restore_plan_digest
      ? { expected_restore_plan_digest: preview.restore_plan_digest }
      : {}),
    ...(preview.active_turn_running
      ? {
          stop_if_running: true,
          ...(preview.active_turn_id ? { expected_turn_id: preview.active_turn_id } : {}),
        }
      : {}),
  };
}

export async function copyDiscardedPrompt(draftText: string): Promise<void> {
  try {
    if (!navigator.clipboard?.writeText) {
      throw new Error("Clipboard access is unavailable.");
    }
    await navigator.clipboard.writeText(draftText);
    toast.message("Discarded prompt copied", { duration: 2500 });
  } catch {
    toast.error("Couldn't copy discarded prompt", {
      action: {
        label: "Try again",
        onClick: () => {
          void copyDiscardedPrompt(draftText);
        },
      },
    });
  }
}

export function showRewindReceiptToast(
  result: SessionRewindResult,
  preview: SessionRewindPreviewResponse
): void {
  const turns = result.rewind.discarded_turns ?? preview.discarded_turns;
  const turnWord = turns === 1 ? "turn" : "turns";
  const filesRestored = result.rewind.files_restored === true;
  const fileCount = result.rewind.restored_files?.length ?? preview.total_files_to_restore;
  const fileWord = fileCount === 1 ? "file" : "files";
  const message = filesRestored
    ? `Rewound ${turns} ${turnWord} and restored ${fileCount} ${fileWord}`
    : `Rewound ${turns} ${turnWord}`;

  const draftText = result.rewind.draft_text;
  const hasDraftText = draftText.trim().length > 0;
  toast.success(message, {
    ...(hasDraftText
      ? {
          action: {
            label: "Copy discarded prompt",
            onClick: () => {
              void copyDiscardedPrompt(draftText);
            },
          },
        }
      : {}),
  });
}
