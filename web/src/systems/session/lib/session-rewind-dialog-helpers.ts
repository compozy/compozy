import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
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
      throw new Error(
        m.session_management_clipboard_access_is_unavailable({}, { locale: getLocale() })
      );
    }
    await navigator.clipboard.writeText(draftText);
    toast.message(m.session_management_discarded_prompt_copied({}, { locale: getLocale() }), {
      duration: 2500,
    });
  } catch {
    toast.error(m.session_management_couldnt_copy_discarded_prompt({}, { locale: getLocale() }), {
      action: {
        label: m.session_management_try_again({}, { locale: getLocale() }),
        onClick: () => {
          void copyDiscardedPrompt(draftText);
        },
      },
    });
  }
}

export function showRewindReceiptToast(
  result: SessionRewindResult,
  preview: SessionRewindPreviewResponse,
  locale: Locale = getLocale()
): void {
  const turns = result.rewind.discarded_turns ?? preview.discarded_turns;
  const turnWord =
    turns === 1
      ? m.session_management_turn({}, { locale })
      : m.session_management_turns({}, { locale });
  const filesRestored = result.rewind.files_restored === true;
  const fileCount = result.rewind.restored_files?.length ?? preview.total_files_to_restore;
  const fileWord =
    fileCount === 1
      ? m.session_management_file({}, { locale })
      : m.session_management_files({}, { locale });
  const message = filesRestored
    ? m.session_management_rewound_turns_turn_word_and_restored_file_count(
        {
          turns,
          turn_word: turnWord,
          file_count: fileCount,
          file_word: fileWord,
        },
        { locale }
      )
    : m.session_management_rewound_turns_turn_word({ turns, turn_word: turnWord }, { locale });

  const draftText = result.rewind.draft_text;
  const hasDraftText = draftText.trim().length > 0;
  toast.success(
    message,
    hasDraftText
      ? {
          action: {
            label: m.session_management_copy_discarded_prompt({}, { locale }),
            onClick: () => {
              void copyDiscardedPrompt(draftText);
            },
          },
        }
      : {}
  );
}
