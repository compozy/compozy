import { useState } from "react";
import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { createClientId } from "@/lib/client-id";

import { SessionApiError } from "../adapters/session-api-errors";
import {
  isAuthoritativeRewindRefusal,
  previewSessionRewind,
  type SessionRewindPreviewResponse,
  type SessionRewindRequest,
  type SessionRewindRestoredFile,
  type SessionRewindResult,
} from "../adapters/session-rewind-api";
import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import {
  useRecoverCheckoutRewind,
  useSessionRewindPreview,
} from "../hooks/use-session-checkpoints";
import { useSessionRewind } from "../hooks/use-session-rewind";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";
import { notifySessionRewindCommitted } from "../lib/session-rewind-committed";
import { mapRewindErrorToState } from "../lib/session-rewind-copy";
import type {
  RewindMode,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "../lib/session-rewind-types";
import { SessionRewindDialogView } from "./session-rewind-dialog-view";

export interface SessionRewindDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  sessionId: string;
  profileName?: string;
  /** Session working directory fallback for operator checkout recovery. */
  checkoutRoot?: string;
  target: SessionRewindTarget;
  /** Present when opened from `/rewind` picker; renders Back to Checkpoints. */
  onBack?: () => void;
  /** Optional callback invoked after a committed rewind succeeds. */
  onRewound?: (result: SessionRewindResult) => void;
}

interface LockedRewindAttempt {
  request: SessionRewindRequest;
  mode: RewindMode;
}

function defaultModeForPreview(preview: SessionRewindPreviewResponse): RewindMode {
  return preview.file_restore_eligible && preview.total_files_to_restore > 0
    ? "files"
    : "conversation";
}

function toViewPreview(
  raw: SessionRewindPreviewResponse,
  target: SessionRewindTarget,
  extraFiles: readonly SessionRewindRestoredFile[],
  fallbackCheckoutRoot?: string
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
    checkoutRoot: raw.checkout_root ?? target.checkoutRoot ?? fallbackCheckoutRoot,
  };
}

function buildLockedRequest(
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

function showRewindReceiptToast(
  result: SessionRewindResult,
  preview: SessionRewindPreviewResponse
) {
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
              void navigator.clipboard?.writeText(draftText);
              toast.message("Discarded prompt copied", { duration: 2500 });
            },
          },
        }
      : {}),
  });
}

/**
 * Stateful container for `SessionRewindDialogView` (`_uiux.md` S2).
 * Locks the displayed preview tuple into one immutable submit attempt and
 * releases it only on the explicit authoritative refusal allowlist.
 */
export function SessionRewindDialog({
  open,
  onOpenChange,
  workspaceId,
  sessionId,
  profileName,
  checkoutRoot,
  target,
  onBack,
  onRewound,
}: SessionRewindDialogProps) {
  const computerId = useCurrentComputerId();
  const runtime = useSessionRuntimeRenderContext();
  const rewindMutation = useSessionRewind(workspaceId);
  const recoverMutation = useRecoverCheckoutRewind(workspaceId, sessionId, profileName);
  const previewQuery = useSessionRewindPreview(workspaceId, sessionId, target.messageId, {
    profile: profileName,
    enabled: open && target.messageId.length > 0,
  });

  const [selectedMode, setSelectedMode] = useState<RewindMode | null>(null);
  const [lockedAttempt, setLockedAttempt] = useState<LockedRewindAttempt | null>(null);
  const [submitError, setSubmitError] = useState<SessionRewindErrorState | null>(null);
  const [extraFiles, setExtraFiles] = useState<SessionRewindRestoredFile[]>([]);
  const [nextFilesCursor, setNextFilesCursor] = useState<string | null>(null);
  const [allFilesLoaded, setAllFilesLoaded] = useState(false);
  const [loadingRemainingFiles, setLoadingRemainingFiles] = useState(false);

  const rawPreview = previewQuery.data ?? null;
  const effectiveMode: RewindMode =
    lockedAttempt?.mode ??
    selectedMode ??
    (rawPreview ? defaultModeForPreview(rawPreview) : "conversation");

  const effectiveCheckoutRoot =
    rawPreview?.checkout_root?.trim() ||
    target.checkoutRoot?.trim() ||
    checkoutRoot?.trim() ||
    "";
  const viewPreview = rawPreview
    ? toViewPreview(rawPreview, target, extraFiles, effectiveCheckoutRoot || undefined)
    : null;
  const activeError: SessionRewindErrorState | null =
    submitError ??
    (previewQuery.isError
      ? mapRewindErrorToState(previewQuery.error, {
          attemptLocked: false,
          mode: effectiveMode,
        })
      : null);

  const resetPagination = () => {
    setExtraFiles([]);
    setNextFilesCursor(null);
    setAllFilesLoaded(false);
  };

  const handleRefreshPreview = () => {
    if (lockedAttempt !== null) return;
    setSubmitError(null);
    setSelectedMode(null);
    resetPagination();
    void previewQuery.refetch();
  };

  const handleLoadRemainingFiles = async () => {
    if (!rawPreview || loadingRemainingFiles) return;
    const initialCursor = nextFilesCursor ?? rawPreview.files_next_cursor;
    if (!initialCursor) {
      setAllFilesLoaded(true);
      return;
    }
    setLoadingRemainingFiles(true);
    setSubmitError(null);
    const controller = new AbortController();
    let cursor = initialCursor;
    const collected: SessionRewindRestoredFile[] = [...extraFiles];
    try {
      while (cursor) {
        const page = await previewSessionRewind(
          workspaceId,
          sessionId,
          { message_id: target.messageId, files_limit: 200, files_cursor: cursor },
          controller.signal,
          computerId,
          profileName
        );
        collected.push(...page.files_to_restore);
        setExtraFiles([...collected]);
        if (!page.files_truncated || !page.files_next_cursor) {
          setNextFilesCursor(null);
          setAllFilesLoaded(true);
          return;
        }
        cursor = page.files_next_cursor;
        setNextFilesCursor(cursor);
      }
      setAllFilesLoaded(true);
    } catch (error) {
      if (error instanceof SessionApiError && error.code === "rewind_plan_changed") {
        // Discard all loaded file pages and refresh from page 1 (`_uiux.md` S2).
        resetPagination();
        setSubmitError(
          mapRewindErrorToState(error, { attemptLocked: false, mode: effectiveMode })
        );
        void previewQuery.refetch();
      } else {
        setSubmitError(
          mapRewindErrorToState(error, { attemptLocked: false, mode: effectiveMode })
        );
      }
    } finally {
      setLoadingRemainingFiles(false);
    }
  };

  const submitAttempt = async (attempt: LockedRewindAttempt) => {
    if (!rawPreview) return;
    setSubmitError(null);
    const controller = new AbortController();
    try {
      const result = await rewindMutation.mutateAsync({
        idempotencyKey: attempt.request.idempotency_key,
        messageId: attempt.request.message_id,
        sessionId,
        signal: controller.signal,
        lockedRequest: attempt.request,
      });
      setLockedAttempt(null);
      notifySessionRewindCommitted(sessionId);
      runtime?.resetRuntime?.();
      onOpenChange(false);
      showRewindReceiptToast(result, rawPreview);
      onRewound?.(result);
    } catch (error) {
      const authoritative = isAuthoritativeRewindRefusal(error);
      if (authoritative) {
        setLockedAttempt(null);
      }
      if (error instanceof SessionApiError && error.code === "rewind_plan_changed") {
        resetPagination();
        void previewQuery.refetch();
      }
      setSubmitError(
        mapRewindErrorToState(error, {
          attemptLocked: !authoritative,
          mode: attempt.mode,
        })
      );
    }
  };

  const handleConfirm = () => {
    if (!rawPreview || rewindMutation.isPending) return;
    const attempt: LockedRewindAttempt = lockedAttempt ?? {
      request: buildLockedRequest(rawPreview, effectiveMode),
      mode: effectiveMode,
    };
    if (!lockedAttempt) {
      setLockedAttempt(attempt);
    }
    void submitAttempt(attempt);
  };

  const handleRetryAttempt = () => {
    if (!lockedAttempt || rewindMutation.isPending) return;
    void submitAttempt(lockedAttempt);
  };

  const handleSwitchToConversationOnly = () => {
    if (lockedAttempt !== null) return;
    setSelectedMode("conversation");
    setSubmitError(null);
  };

  const handleRecoverCheckout = () => {
    if (!effectiveCheckoutRoot || recoverMutation.isPending) return;
    void recoverMutation
      .mutateAsync({ checkoutRoot: effectiveCheckoutRoot })
      .then(() => {
        toast.success("Checkout recovery cleared");
        setLockedAttempt(null);
        setSubmitError(null);
        resetPagination();
        void previewQuery.refetch();
      })
      .catch(error => {
        setSubmitError(
          mapRewindErrorToState(error, { attemptLocked: false, mode: effectiveMode })
        );
      });
  };

  return (
    <SessionRewindDialogView
      allFilesLoaded={allFilesLoaded}
      error={activeError}
      loading={previewQuery.isPending || (previewQuery.isFetching && !rawPreview)}
      loadingRemainingFiles={loadingRemainingFiles}
      mode={effectiveMode}
      modeSwitchDisabled={lockedAttempt !== null}
      onBack={onBack}
      onConfirm={handleConfirm}
      onLoadRemainingFiles={() => void handleLoadRemainingFiles()}
      onModeChange={nextMode => {
        if (lockedAttempt !== null) return;
        setSelectedMode(nextMode);
        if (nextMode === "conversation" && submitError?.canSwitchToConversationOnly) {
          setSubmitError(null);
        }
      }}
      onOpenChange={onOpenChange}
      onRecoverCheckout={effectiveCheckoutRoot ? handleRecoverCheckout : undefined}
      onRefreshPreview={handleRefreshPreview}
      onRetryAttempt={lockedAttempt ? handleRetryAttempt : undefined}
      onSwitchToConversationOnly={handleSwitchToConversationOnly}
      open={open}
      preview={viewPreview}
      recoveringCheckout={recoverMutation.isPending}
      submitting={rewindMutation.isPending}
      targetAttachmentCount={rawPreview?.target_attachment_count ?? target.attachmentCount}
      targetCheckpointIndex={target.checkpointIndex}
      targetCreatedAtLabel={target.createdAtLabel ?? ""}
      targetPromptPreview={rawPreview?.target_prompt_preview ?? target.promptPreview}
    />
  );
}
