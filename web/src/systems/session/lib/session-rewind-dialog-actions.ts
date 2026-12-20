import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
import { toast } from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../adapters/session-api-errors";
import {
  isAuthoritativeRewindRefusal,
  previewSessionRewind,
  type RecoverCheckoutRewindResponse,
  type SessionRewindPreviewResponse,
  type SessionRewindRequest,
  type SessionRewindRestoredFile,
  type SessionRewindResult,
} from "../adapters/session-rewind-api";
import type { SessionRewindDialogViewProps } from "../components/session-rewind-dialog-view";
import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import { notifySessionRewindCommitted } from "./session-rewind-committed";
import { mapRewindErrorToState } from "./session-rewind-copy";
import {
  buildLockedRequest,
  canRestoreFilesForPreview,
  defaultModeForPreview,
  previewVersionKey,
  showRewindReceiptToast,
  toViewPreview,
} from "./session-rewind-dialog-helpers";
import type {
  RewindMode,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "./session-rewind-types";

export interface UnresolvedRewindAttempt {
  target: SessionRewindTarget;
  request: SessionRewindRequest;
  mode: RewindMode;
  preview: SessionRewindPreviewResponse;
  extraFiles: SessionRewindRestoredFile[];
  error: SessionRewindErrorState;
}

export interface FilePaginationState {
  versionKey: string;
  extraFiles: SessionRewindRestoredFile[];
  nextCursor: string | null;
  allFilesLoaded: boolean;
}

export interface RewindDialogControllerParams {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  sessionId: string;
  profileName?: string;
  target: SessionRewindTarget;
  unresolvedAttempt?: UnresolvedRewindAttempt | null;
  onUnresolvedAttemptChange?: (attempt: UnresolvedRewindAttempt | null) => void;
  onBack?: () => void;
  onRewound?: (result: SessionRewindResult) => void;
}

export interface OwnedErrorController {
  error: SessionRewindErrorState | null;
  claimOwner: () => number;
  clearOwnedError: (owner: number) => void;
  setOwnedError: (owner: number, state: SessionRewindErrorState) => void;
}

export interface UnresolvedController {
  active: UnresolvedRewindAttempt | null;
  setActive: (next: UnresolvedRewindAttempt | null) => void;
}

export interface DerivedDialogSnapshot {
  rawPreview: SessionRewindPreviewResponse | null;
  effectiveTarget: SessionRewindTarget;
  matchingPagination: FilePaginationState | null;
  effectiveExtraFiles: SessionRewindRestoredFile[];
  combinedFileCount: number;
  effectiveAllFilesLoaded: boolean;
  effectiveMode: RewindMode;
  viewPreview: SessionRewindPreview | null;
  activeError: SessionRewindErrorState | null;
  recoveryCheckoutRoot: string;
  recoveryToken: string;
}

interface RewindSubmitInput {
  target: SessionRewindTarget;
  request: SessionRewindRequest;
  mode: RewindMode;
  preview: SessionRewindPreviewResponse;
  extraFiles: SessionRewindRestoredFile[];
}

export interface RewindDialogActionDeps {
  params: RewindDialogControllerParams;
  snap: DerivedDialogSnapshot;
  computerId: ComputerId;
  resetRuntime?: () => void;
  rewindPending: boolean;
  submitRewind: (vars: {
    idempotencyKey: string;
    messageId: string;
    sessionId: string;
    signal: AbortSignal;
    lockedRequest: SessionRewindRequest;
  }) => Promise<SessionRewindResult>;
  recoverPending: boolean;
  recoverCheckout: (vars: {
    checkoutRoot: string;
    recoveryToken: string;
  }) => Promise<RecoverCheckoutRewindResponse>;
  unresolved: UnresolvedController;
  errorState: OwnedErrorController;
  previewPending: boolean;
  previewFetching: boolean;
  refetchPreview: () => Promise<unknown>;
  loadingRemainingFiles: boolean;
  setSelectedMode: (mode: RewindMode | null) => void;
  setPagination: (next: FilePaginationState | null) => void;
  setLoadingRemainingFiles: (loading: boolean) => void;
}

function nonBlankString(value: string | undefined): string {
  return typeof value === "string" && value.trim().length > 0 ? value : "";
}

export function resolveDialogSnapshot(
  {
    activeUnresolved,
    target,
    previewData,
    previewIsError,
    previewError,
    selectedMode,
    submitError,
    pagination,
  }: {
    activeUnresolved: UnresolvedRewindAttempt | null;
    target: SessionRewindTarget;
    previewData: SessionRewindPreviewResponse | undefined;
    previewIsError: boolean;
    previewError: unknown;
    selectedMode: RewindMode | null;
    submitError: SessionRewindErrorState | null;
    pagination: FilePaginationState | null;
  },
  locale: Locale = getLocale()
): DerivedDialogSnapshot {
  const rawPreview = activeUnresolved?.preview ?? previewData ?? null;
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
  const filesEligibleForCurrentPreview = rawPreview ? canRestoreFilesForPreview(rawPreview) : false;
  const resolvedFreshMode: RewindMode =
    selectedMode === "files" && rawPreview !== null && !filesEligibleForCurrentPreview
      ? "conversation"
      : (selectedMode ?? (rawPreview ? defaultModeForPreview(rawPreview) : "conversation"));
  const effectiveMode: RewindMode = activeUnresolved?.mode ?? resolvedFreshMode;
  const viewPreview = rawPreview
    ? toViewPreview(rawPreview, effectiveTarget, effectiveExtraFiles)
    : null;
  const activeError: SessionRewindErrorState | null =
    activeUnresolved?.error ??
    submitError ??
    (previewIsError
      ? mapRewindErrorToState(previewError, { attemptLocked: false, mode: effectiveMode }, locale)
      : null);
  // Only use the daemon's explicit, caller-authorized recovery target & token — never guess or
  // trim paths, and never mix an error's recovery details with a stale preview's token (`CR-006`, `ARCH-2`).
  const useErrorRecovery = activeError?.canRecoverCheckout === true && !activeError.attemptLocked;
  const recoveryCheckoutRoot = useErrorRecovery
    ? nonBlankString(activeError.recoveryCheckoutRoot)
    : nonBlankString(rawPreview?.recovery_checkout_root);
  const recoveryToken = useErrorRecovery
    ? nonBlankString(activeError.recoveryToken)
    : nonBlankString(rawPreview?.recovery_token);

  return {
    rawPreview,
    effectiveTarget,
    matchingPagination,
    effectiveExtraFiles,
    combinedFileCount,
    effectiveAllFilesLoaded,
    effectiveMode,
    viewPreview,
    activeError,
    recoveryCheckoutRoot,
    recoveryToken,
  };
}

function showRecoveryAcknowledgedToast(
  result: RecoverCheckoutRewindResponse,
  locale: Locale = getLocale()
): void {
  const pendingCleanup = result.pending_cleanup_refs ?? 0;
  if (pendingCleanup > 0) {
    const refWord =
      pendingCleanup === 1
        ? m.session_management_ref({}, { locale })
        : m.session_management_refs({}, { locale });
    toast.success(
      m.session_management_checkout_recovery_acknowledged_pending_cleanup_safety_ref_word(
        {
          pending_cleanup: pendingCleanup,
          ref_word: refWord,
        },
        { locale }
      )
    );
    return;
  }
  toast.success(m.session_management_checkout_recovery_acknowledged({}, { locale }));
}

async function loadPreviewFilePages({
  workspaceId,
  sessionId,
  messageId,
  computerId,
  profileName,
  rawPreview,
  startedVersionKey,
  initialCursor,
  initialFiles,
  onProgress,
}: {
  workspaceId: string;
  sessionId: string;
  messageId: string;
  computerId: ComputerId;
  profileName?: string;
  rawPreview: SessionRewindPreviewResponse;
  startedVersionKey: string;
  initialCursor: string;
  initialFiles: readonly SessionRewindRestoredFile[];
  onProgress: (state: FilePaginationState) => void;
}): Promise<{ planChanged: boolean; error?: unknown }> {
  const controller = new AbortController();
  let cursor = initialCursor;
  const collected: SessionRewindRestoredFile[] = [...initialFiles];
  try {
    while (cursor) {
      const page = await previewSessionRewind(
        workspaceId,
        sessionId,
        { message_id: messageId, files_limit: 200, files_cursor: cursor },
        controller.signal,
        computerId,
        profileName
      );
      if (previewVersionKey(page) !== startedVersionKey) {
        return {
          planChanged: true,
          error: new SessionApiError(
            m.session_management_workspace_files_changed_since_the_preview_refresh_the(
              {},
              { locale: getLocale() }
            ),
            409,
            sessionId,
            { code: "rewind_plan_changed" }
          ),
        };
      }
      collected.push(...page.files_to_restore);
      const reachedEnd = !page.files_truncated || !page.files_next_cursor;
      const totalLoaded = rawPreview.files_to_restore.length + collected.length;
      onProgress({
        versionKey: startedVersionKey,
        extraFiles: [...collected],
        nextCursor: reachedEnd ? null : page.files_next_cursor,
        allFilesLoaded: reachedEnd && totalLoaded >= rawPreview.total_files_to_restore,
      });
      if (reachedEnd) return { planChanged: false };
      cursor = page.files_next_cursor;
    }
    return { planChanged: false };
  } catch (error) {
    const planChanged = error instanceof SessionApiError && error.code === "rewind_plan_changed";
    return { planChanged, error };
  }
}

async function runLoadRemainingFiles(deps: RewindDialogActionDeps): Promise<void> {
  const { rawPreview } = deps.snap;
  if (!rawPreview || deps.unresolved.active !== null || deps.loadingRemainingFiles) return;
  const startedVersionKey = previewVersionKey(rawPreview);
  const initialCursor = deps.snap.matchingPagination?.nextCursor ?? rawPreview.files_next_cursor;
  if (!initialCursor) {
    if (deps.snap.combinedFileCount >= rawPreview.total_files_to_restore) {
      deps.setPagination({
        versionKey: startedVersionKey,
        extraFiles: deps.snap.effectiveExtraFiles,
        nextCursor: null,
        allFilesLoaded: true,
      });
    }
    return;
  }
  const opOwner = deps.errorState.claimOwner();
  deps.errorState.clearOwnedError(opOwner);
  deps.setLoadingRemainingFiles(true);
  try {
    const outcome = await loadPreviewFilePages({
      workspaceId: deps.params.workspaceId,
      sessionId: deps.params.sessionId,
      messageId: deps.snap.effectiveTarget.messageId,
      computerId: deps.computerId,
      profileName: deps.params.profileName,
      rawPreview,
      startedVersionKey,
      initialCursor,
      initialFiles: deps.snap.effectiveExtraFiles,
      onProgress: deps.setPagination,
    });
    if (outcome.error !== undefined) {
      if (outcome.planChanged) {
        deps.setPagination(null);
        void deps.refetchPreview();
      }
      deps.errorState.setOwnedError(
        opOwner,
        mapRewindErrorToState(
          outcome.error,
          {
            attemptLocked: false,
            mode: deps.snap.effectiveMode,
          },
          getLocale()
        )
      );
    }
  } finally {
    deps.setLoadingRemainingFiles(false);
  }
}

async function runRewindSubmit(
  deps: RewindDialogActionDeps,
  attempt: RewindSubmitInput
): Promise<void> {
  const hadLockedAttempt = deps.unresolved.active !== null;
  const opOwner = deps.errorState.claimOwner();
  deps.errorState.clearOwnedError(opOwner);
  const controller = new AbortController();
  try {
    const result = await deps.submitRewind({
      idempotencyKey: attempt.request.idempotency_key,
      messageId: attempt.request.message_id,
      sessionId: deps.params.sessionId,
      signal: controller.signal,
      lockedRequest: attempt.request,
    });
    deps.unresolved.setActive(null);
    notifySessionRewindCommitted(deps.params.sessionId);
    deps.resetRuntime?.();
    deps.params.onOpenChange(false);
    showRewindReceiptToast(result, attempt.preview, getLocale());
    deps.params.onRewound?.(result);
  } catch (error) {
    const authoritative = isAuthoritativeRewindRefusal(error, {
      hasLockedAttempt: hadLockedAttempt,
    });
    const mapped = mapRewindErrorToState(
      error,
      {
        attemptLocked: !authoritative,
        mode: attempt.mode,
      },
      getLocale()
    );
    if (authoritative) {
      deps.unresolved.setActive(null);
      deps.errorState.setOwnedError(opOwner, mapped);
      if (error instanceof SessionApiError && error.code === "rewind_plan_changed") {
        deps.setPagination(null);
        void deps.refetchPreview();
      }
    } else {
      deps.unresolved.setActive({ ...attempt, error: mapped });
    }
  }
}

async function runCheckoutRecovery(deps: RewindDialogActionDeps): Promise<void> {
  const root = deps.snap.recoveryCheckoutRoot;
  const token = deps.snap.recoveryToken;
  if (
    !root ||
    !token ||
    deps.unresolved.active !== null ||
    deps.recoverPending ||
    deps.rewindPending
  ) {
    return;
  }
  const opOwner = deps.errorState.claimOwner();
  try {
    const result = await deps.recoverCheckout({ checkoutRoot: root, recoveryToken: token });
    showRecoveryAcknowledgedToast(result, getLocale());
    deps.errorState.clearOwnedError(opOwner);
    deps.setPagination(null);
    void deps.refetchPreview();
  } catch (error) {
    deps.errorState.setOwnedError(
      opOwner,
      mapRewindErrorToState(
        error,
        { attemptLocked: false, mode: deps.snap.effectiveMode },
        getLocale()
      )
    );
    if (
      error instanceof SessionApiError &&
      (error.code === "rewind_plan_changed" || error.code === "rewind_recovery_changed")
    ) {
      void deps.refetchPreview();
    }
  }
}

export function buildRewindDialogViewProps(
  deps: RewindDialogActionDeps
): SessionRewindDialogViewProps {
  const { params, snap, unresolved, errorState } = deps;
  const handleModeChange = (nextMode: RewindMode) => {
    if (unresolved.active !== null || deps.recoverPending) return;
    deps.setSelectedMode(nextMode);
    if (nextMode === "conversation" && errorState.error?.canSwitchToConversationOnly) {
      errorState.clearOwnedError(errorState.claimOwner());
    }
  };
  const handleConfirm = () => {
    if (!snap.rawPreview || deps.rewindPending || deps.recoverPending) return;
    if (unresolved.active !== null) {
      void runRewindSubmit(deps, unresolved.active);
      return;
    }
    const modeToSubmit: RewindMode =
      snap.effectiveMode === "files" && !canRestoreFilesForPreview(snap.rawPreview)
        ? "conversation"
        : snap.effectiveMode;
    if (modeToSubmit === "files" && !snap.effectiveAllFilesLoaded) return;
    void runRewindSubmit(deps, {
      target: snap.effectiveTarget,
      request: buildLockedRequest(snap.rawPreview, modeToSubmit),
      mode: modeToSubmit,
      preview: snap.rawPreview,
      extraFiles: snap.effectiveExtraFiles,
    });
  };
  const handleRefreshPreview = () => {
    if (unresolved.active !== null) return;
    errorState.clearOwnedError(errorState.claimOwner());
    deps.setSelectedMode(null);
    deps.setPagination(null);
    void deps.refetchPreview();
  };

  return {
    allFilesLoaded: snap.effectiveAllFilesLoaded,
    error: snap.activeError,
    loading:
      unresolved.active === null &&
      (deps.previewPending || (deps.previewFetching && !snap.rawPreview)),
    loadingRemainingFiles: deps.loadingRemainingFiles,
    mode: snap.effectiveMode,
    modeSwitchDisabled: unresolved.active !== null,
    onBack: unresolved.active !== null ? undefined : params.onBack,
    onConfirm: handleConfirm,
    onLoadRemainingFiles: () => void runLoadRemainingFiles(deps),
    onModeChange: handleModeChange,
    onOpenChange: params.onOpenChange,
    onRecoverCheckout:
      snap.recoveryCheckoutRoot && snap.recoveryToken && unresolved.active === null
        ? () => void runCheckoutRecovery(deps)
        : undefined,
    onRefreshPreview: handleRefreshPreview,
    onRetryAttempt: unresolved.active
      ? () => {
          if (!unresolved.active || deps.rewindPending || deps.recoverPending) return;
          void runRewindSubmit(deps, unresolved.active);
        }
      : undefined,
    onSwitchToConversationOnly: () => handleModeChange("conversation"),
    open: params.open,
    preview: snap.viewPreview,
    recoveringCheckout: deps.recoverPending,
    recoveryCheckoutRoot: snap.recoveryCheckoutRoot || undefined,
    recoveryToken: snap.recoveryToken || undefined,
    submitting: deps.rewindPending,
    targetAttachmentCount:
      snap.rawPreview?.target_attachment_count ?? snap.effectiveTarget.attachmentCount,
    targetCheckpointIndex: snap.effectiveTarget.checkpointIndex,
    targetCreatedAtLabel: snap.effectiveTarget.createdAtLabel ?? "",
    targetPromptPreview:
      snap.rawPreview?.target_prompt_preview ?? snap.effectiveTarget.promptPreview,
    workspaceId: params.workspaceId,
  };
}
