import { useState } from "react";
import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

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
import {
  buildLockedRequest,
  defaultModeForPreview,
  previewVersionKey,
  showRewindReceiptToast,
  toViewPreview,
} from "../lib/session-rewind-dialog-helpers";
import type { RewindMode, SessionRewindErrorState } from "../lib/session-rewind-types";
import { SessionRewindDialogView } from "./session-rewind-dialog-view";

export interface UnresolvedRewindAttempt {
  target: SessionRewindTarget;
  request: SessionRewindRequest;
  mode: RewindMode;
  preview: SessionRewindPreviewResponse;
  extraFiles: SessionRewindRestoredFile[];
  error: SessionRewindErrorState;
}

export interface SessionRewindDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  sessionId: string;
  profileName?: string;
  target: SessionRewindTarget;
  /** Session-owned unresolved attempt persisted across dialog close/reopen (`CR-005`). */
  unresolvedAttempt?: UnresolvedRewindAttempt | null;
  onUnresolvedAttemptChange?: (attempt: UnresolvedRewindAttempt | null) => void;
  /** Present when opened from `/rewind` picker; renders Back to Checkpoints. */
  onBack?: () => void;
  /** Optional callback invoked after a committed rewind succeeds. */
  onRewound?: (result: SessionRewindResult) => void;
}

interface FilePaginationState {
  versionKey: string;
  extraFiles: SessionRewindRestoredFile[];
  nextCursor: string | null;
  allFilesLoaded: boolean;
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
  target,
  unresolvedAttempt,
  onUnresolvedAttemptChange,
  onBack,
  onRewound,
}: SessionRewindDialogProps) {
  const computerId = useCurrentComputerId();
  const runtime = useSessionRuntimeRenderContext();
  const rewindMutation = useSessionRewind(workspaceId);
  const recoverMutation = useRecoverCheckoutRewind(workspaceId, sessionId, profileName);

  const [localUnresolved, setLocalUnresolved] = useState<UnresolvedRewindAttempt | null>(null);
  const activeUnresolved =
    unresolvedAttempt !== undefined ? unresolvedAttempt : localUnresolved;
  const setActiveUnresolved = (next: UnresolvedRewindAttempt | null) => {
    if (unresolvedAttempt !== undefined) {
      onUnresolvedAttemptChange?.(next);
    } else {
      setLocalUnresolved(next);
    }
  };

  const previewQuery = useSessionRewindPreview(workspaceId, sessionId, target.messageId, {
    profile: profileName,
    enabled: open && target.messageId.length > 0 && activeUnresolved === null,
  });

  const [selectedMode, setSelectedMode] = useState<RewindMode | null>(null);
  const [submitError, setSubmitError] = useState<SessionRewindErrorState | null>(null);
  const [pagination, setPagination] = useState<FilePaginationState | null>(null);
  const [loadingRemainingFiles, setLoadingRemainingFiles] = useState(false);

  const rawPreview = activeUnresolved?.preview ?? previewQuery.data ?? null;
  const effectiveTarget = activeUnresolved?.target ?? target;
  const currentVersionKey = rawPreview ? previewVersionKey(rawPreview) : null;
  const matchingPagination =
    activeUnresolved === null &&
    currentVersionKey !== null &&
    pagination !== null &&
    pagination.versionKey === currentVersionKey
      ? pagination
      : null;
  const effectiveExtraFiles = activeUnresolved
    ? activeUnresolved.extraFiles
    : (matchingPagination?.extraFiles ?? []);
  const combinedFileCount = (rawPreview?.files_to_restore.length ?? 0) + effectiveExtraFiles.length;
  const effectiveAllFilesLoaded =
    activeUnresolved !== null ||
    (rawPreview !== null &&
      (!rawPreview.files_truncated ||
        (matchingPagination?.allFilesLoaded === true &&
          combinedFileCount >= rawPreview.total_files_to_restore)));

  const effectiveMode: RewindMode =
    activeUnresolved?.mode ??
    selectedMode ??
    (rawPreview ? defaultModeForPreview(rawPreview) : "conversation");

  const viewPreview = rawPreview
    ? toViewPreview(rawPreview, effectiveTarget, effectiveExtraFiles)
    : null;
  const activeError: SessionRewindErrorState | null =
    activeUnresolved?.error ??
    submitError ??
    (previewQuery.isError
      ? mapRewindErrorToState(previewQuery.error, {
          attemptLocked: false,
          mode: effectiveMode,
        })
      : null);
  // Only use the daemon's explicit, caller-authorized recovery target — never guess or trim a path (`CR-006`).
  const rawErrorRecoveryRoot = activeError?.recoveryCheckoutRoot;
  const rawPreviewRecoveryRoot = rawPreview?.recovery_checkout_root;
  const recoveryCheckoutRoot =
    typeof rawErrorRecoveryRoot === "string" && rawErrorRecoveryRoot.trim().length > 0
      ? rawErrorRecoveryRoot
      : typeof rawPreviewRecoveryRoot === "string" && rawPreviewRecoveryRoot.trim().length > 0
        ? rawPreviewRecoveryRoot
        : "";

  const resetPagination = () => {
    setPagination(null);
  };

  const handleRefreshPreview = () => {
    if (activeUnresolved !== null) return;
    setSubmitError(null);
    setSelectedMode(null);
    resetPagination();
    void previewQuery.refetch();
  };

  const handleLoadRemainingFiles = async () => {
    if (!rawPreview || activeUnresolved !== null || loadingRemainingFiles) return;
    const startedVersionKey = previewVersionKey(rawPreview);
    const initialCursor = matchingPagination?.nextCursor ?? rawPreview.files_next_cursor;
    if (!initialCursor) {
      if (combinedFileCount >= rawPreview.total_files_to_restore) {
        setPagination({
          versionKey: startedVersionKey,
          extraFiles: effectiveExtraFiles,
          nextCursor: null,
          allFilesLoaded: true,
        });
      }
      return;
    }
    setLoadingRemainingFiles(true);
    setSubmitError(null);
    const controller = new AbortController();
    let cursor = initialCursor;
    const collected: SessionRewindRestoredFile[] = [...effectiveExtraFiles];
    try {
      while (cursor) {
        const page = await previewSessionRewind(
          workspaceId,
          sessionId,
          { message_id: effectiveTarget.messageId, files_limit: 200, files_cursor: cursor },
          controller.signal,
          computerId,
          profileName
        );
        if (previewVersionKey(page) !== startedVersionKey) {
          // Reject late/mismatched page for another preview version (`CR-004`).
          resetPagination();
          setSubmitError(
            mapRewindErrorToState(
              new SessionApiError(
                "Workspace files changed since the preview. Refresh the preview and confirm again.",
                409,
                sessionId,
                { code: "rewind_plan_changed" }
              ),
              { attemptLocked: false, mode: effectiveMode }
            )
          );
          void previewQuery.refetch();
          return;
        }
        collected.push(...page.files_to_restore);
        const reachedEnd = !page.files_truncated || !page.files_next_cursor;
        const totalLoaded = rawPreview.files_to_restore.length + collected.length;
        setPagination({
          versionKey: startedVersionKey,
          extraFiles: [...collected],
          nextCursor: reachedEnd ? null : page.files_next_cursor,
          allFilesLoaded: reachedEnd && totalLoaded >= rawPreview.total_files_to_restore,
        });
        if (reachedEnd) {
          return;
        }
        cursor = page.files_next_cursor;
      }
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

  const submitAttempt = async (attempt: {
    target: SessionRewindTarget;
    request: SessionRewindRequest;
    mode: RewindMode;
    preview: SessionRewindPreviewResponse;
    extraFiles: SessionRewindRestoredFile[];
  }) => {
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
      setActiveUnresolved(null);
      notifySessionRewindCommitted(sessionId);
      runtime?.resetRuntime?.();
      onOpenChange(false);
      showRewindReceiptToast(result, attempt.preview);
      onRewound?.(result);
    } catch (error) {
      const authoritative = isAuthoritativeRewindRefusal(error);
      const mapped = mapRewindErrorToState(error, {
        attemptLocked: !authoritative,
        mode: attempt.mode,
      });
      if (authoritative) {
        setActiveUnresolved(null);
        setSubmitError(mapped);
        if (error instanceof SessionApiError && error.code === "rewind_plan_changed") {
          resetPagination();
          void previewQuery.refetch();
        }
      } else {
        // Persist unresolved attempt across close/reopen until an authoritative outcome arrives (`CR-005`).
        setActiveUnresolved({
          ...attempt,
          error: mapped,
        });
      }
    }
  };

  const handleConfirm = () => {
    if (!rawPreview || rewindMutation.isPending || recoverMutation.isPending) return;
    if (activeUnresolved !== null) {
      void submitAttempt(activeUnresolved);
      return;
    }
    if (effectiveMode === "files" && !effectiveAllFilesLoaded) return;
    const attempt = {
      target: effectiveTarget,
      request: buildLockedRequest(rawPreview, effectiveMode),
      mode: effectiveMode,
      preview: rawPreview,
      extraFiles: effectiveExtraFiles,
    };
    void submitAttempt(attempt);
  };

  const handleRetryAttempt = () => {
    if (!activeUnresolved || rewindMutation.isPending || recoverMutation.isPending) return;
    void submitAttempt(activeUnresolved);
  };

  const handleSwitchToConversationOnly = () => {
    if (activeUnresolved !== null || recoverMutation.isPending) return;
    setSelectedMode("conversation");
    setSubmitError(null);
  };

  const handleRecoverCheckout = () => {
    // Never run recovery while an unresolved rewind attempt is locked or a rewind is in flight (`CR-005`).
    if (
      !recoveryCheckoutRoot ||
      activeUnresolved !== null ||
      recoverMutation.isPending ||
      rewindMutation.isPending
    ) {
      return;
    }
    void recoverMutation
      .mutateAsync({ checkoutRoot: recoveryCheckoutRoot })
      .then(result => {
        const pendingCleanup = result.pending_cleanup_refs ?? 0;
        if (pendingCleanup > 0) {
          const refWord = pendingCleanup === 1 ? "ref" : "refs";
          toast.success(
            `Checkout recovery acknowledged (${pendingCleanup} safety ${refWord} pending cleanup)`
          );
        } else {
          toast.success("Checkout recovery acknowledged");
        }
        // Never release `activeUnresolved` here; only the rewind attempt's own result may release it.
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
      allFilesLoaded={effectiveAllFilesLoaded}
      error={activeError}
      loading={
        activeUnresolved === null &&
        (previewQuery.isPending || (previewQuery.isFetching && !rawPreview))
      }
      loadingRemainingFiles={loadingRemainingFiles}
      mode={effectiveMode}
      modeSwitchDisabled={activeUnresolved !== null}
      onBack={activeUnresolved !== null ? undefined : onBack}
      onConfirm={handleConfirm}
      onLoadRemainingFiles={() => void handleLoadRemainingFiles()}
      onModeChange={nextMode => {
        if (activeUnresolved !== null || recoverMutation.isPending) return;
        setSelectedMode(nextMode);
        if (nextMode === "conversation" && submitError?.canSwitchToConversationOnly) {
          setSubmitError(null);
        }
      }}
      onOpenChange={onOpenChange}
      onRecoverCheckout={
        recoveryCheckoutRoot && activeUnresolved === null ? handleRecoverCheckout : undefined
      }
      onRefreshPreview={handleRefreshPreview}
      onRetryAttempt={activeUnresolved ? handleRetryAttempt : undefined}
      onSwitchToConversationOnly={handleSwitchToConversationOnly}
      open={open}
      preview={viewPreview}
      recoveringCheckout={recoverMutation.isPending}
      recoveryCheckoutRoot={recoveryCheckoutRoot || undefined}
      submitting={rewindMutation.isPending}
      targetAttachmentCount={rawPreview?.target_attachment_count ?? effectiveTarget.attachmentCount}
      targetCheckpointIndex={effectiveTarget.checkpointIndex}
      targetCreatedAtLabel={effectiveTarget.createdAtLabel ?? ""}
      targetPromptPreview={rawPreview?.target_prompt_preview ?? effectiveTarget.promptPreview}
      workspaceId={workspaceId}
    />
  );
}
