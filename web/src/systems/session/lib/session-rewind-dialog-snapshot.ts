import { type Locale } from "@compozy/i18n";
import {
  type SessionRewindPreviewResponse,
  type SessionRewindRestoredFile,
} from "../adapters/session-rewind-api";
import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import { mapRewindErrorToState } from "./session-rewind-copy";
import {
  canRestoreFilesForPreview,
  defaultModeForPreview,
  previewVersionKey,
  toViewPreview,
} from "./session-rewind-dialog-helpers";
import type {
  RewindMode,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "./session-rewind-types";
import {
  type UnresolvedRewindAttempt,
  type FilePaginationState,
} from "./session-rewind-dialog-actions";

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
  locale: Locale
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
