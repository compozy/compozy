import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
/**
 * Pure presentation view for `SessionRewindDialog` (`_uiux.md` S2).
 * Promoted directly from the approved session-checkpoint-rewind prototype,
 * composing exclusively from `@compozy/ui` primitives.
 */
import { ChevronLeft, RotateCcw } from "@compozy/ui/icons";

import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogHeader,
  Spinner,
} from "@compozy/ui";

import type {
  RewindMode,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "../lib/session-rewind-types";
import { RewindErrorAlert } from "./session-rewind-dialog-alerts";
import { RewindReadyBody, type RewindReadyBodyProps } from "./session-rewind-dialog-body";
import { RewindLoadingBody, RewindTargetQuote } from "./session-rewind-dialog-parts";

export interface SessionRewindDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Target summary shown immediately even while the preview request is loading. */
  targetCheckpointIndex?: number;
  targetCreatedAtLabel: string;
  targetPromptPreview: string;
  targetAttachmentCount: number;
  workspaceId?: string;
  /** Exact, caller-authorized recovery checkout root supplied by the daemon (`CR-006`). */
  recoveryCheckoutRoot?: string;
  /** Deterministic digest of pending recovery records inspected for this checkout (`ARCH-2`). */
  recoveryToken?: string;
  loading?: boolean;
  preview: SessionRewindPreview | null;
  mode: RewindMode;
  onModeChange: (mode: RewindMode) => void;
  /** Disables switching modes while an ambiguous attempt remains locked (`_uiux.md` S2). */
  modeSwitchDisabled?: boolean;
  /** Remaining files have been loaded when the initial preview truncated at 200 paths. */
  allFilesLoaded?: boolean;
  loadingRemainingFiles?: boolean;
  onLoadRemainingFiles?: () => void;
  submitting?: boolean;
  recoveringCheckout?: boolean;
  error?: SessionRewindErrorState | null;
  onRefreshPreview?: () => void;
  onRetryAttempt?: () => void;
  onRecoverCheckout?: () => void;
  onSwitchToConversationOnly?: () => void;
  /** Present when opened from `/rewind` picker; renders a Back control in the footer. */
  onBack?: () => void;
  onConfirm: () => void;
}

function deriveRewindDialogViewState(
  {
    loading,
    preview,
    mode,
    allFilesLoaded,
    submitting,
    recoveringCheckout,
    error,
  }: {
    loading: boolean;
    preview: SessionRewindPreview | null;
    mode: RewindMode;
    allFilesLoaded: boolean;
    submitting: boolean;
    recoveringCheckout: boolean;
    error: SessionRewindErrorState | null;
  },
  locale: Locale = getLocale()
) {
  const attemptLocked = error?.attemptLocked === true;
  const busy = submitting || recoveringCheckout;
  const activeTurnRunning = preview?.activeTurnRunning === true;
  const queuedBlocked = (preview?.pendingInputs ?? 0) > 0;
  const truncatedBlocked =
    mode === "files" &&
    preview !== null &&
    preview.filesTruncated &&
    (!allFilesLoaded || preview.filesToRestore.length < preview.totalFilesToRestore);
  const errorBlocksConfirm =
    error !== null && !attemptLocked && (mode === "files" || error.blocksConfirm === true);
  const primaryDisabled =
    busy ||
    (!attemptLocked &&
      (loading || !preview || queuedBlocked || truncatedBlocked || errorBlocksConfirm));
  const primaryLabel = submitting
    ? activeTurnRunning
      ? m.session_dialogs_stopping_and_rewinding({}, { locale })
      : m.session_dialogs_rewinding({}, { locale })
    : attemptLocked
      ? m.session_dialogs_try_again({}, { locale })
      : activeTurnRunning
        ? m.session_dialogs_stop_and_rewind({}, { locale })
        : m.session_dialogs_rewind({}, { locale });
  const footerHint =
    truncatedBlocked && preview
      ? m.session_dialogs_load_all_value_files_before_restoring_files(
          {
            value: preview.totalFilesToRestore.toLocaleString(getLocale()),
          },
          { locale }
        )
      : null;

  return { attemptLocked, busy, primaryDisabled, primaryLabel, footerHint };
}

function RewindDialogBodySwitch({
  loading,
  preview,
  error,
  attemptLocked,
  readyProps,
}: {
  loading: boolean;
  preview: SessionRewindPreview | null;
  error: SessionRewindErrorState | null;
  attemptLocked: boolean;
  readyProps: Omit<RewindReadyBodyProps, "preview">;
}) {
  if (loading || (!preview && !error)) {
    return <RewindLoadingBody />;
  }
  if (!preview && error) {
    return (
      <RewindErrorAlert
        error={error}
        onRecoverCheckout={attemptLocked ? undefined : readyProps.onRecoverCheckout}
        onRefreshPreview={readyProps.onRefreshPreview}
        onRetryAttempt={readyProps.onRetryAttempt}
        onSwitchToConversationOnly={readyProps.onSwitchToConversationOnly}
        recoveringCheckout={readyProps.recoveringCheckout}
        recoveryCheckoutRoot={readyProps.recoveryCheckoutRoot}
        recoveryToken={readyProps.recoveryToken}
        submitting={readyProps.submitting}
        workspaceId={readyProps.workspaceId}
      />
    );
  }
  return <RewindReadyBody {...readyProps} preview={preview!} />;
}

function RewindDialogFooter({
  onBack,
  footerHint,
  busy,
  submitting,
  attemptLocked,
  primaryDisabled,
  primaryLabel,
  onCancel,
  onPrimaryClick,
}: {
  onBack?: () => void;
  footerHint: string | null;
  busy: boolean;
  submitting: boolean;
  attemptLocked: boolean;
  primaryDisabled: boolean;
  primaryLabel: string;
  onCancel: () => void;
  onPrimaryClick: () => void;
}) {
  const locale = useLocale();

  return (
    <DialogFooter className="min-h-editor-footer items-center gap-2 sm:flex-wrap" variant="ruled">
      {onBack ? (
        <Button
          className="me-auto"
          disabled={busy || attemptLocked}
          onClick={onBack}
          size="sm"
          type="button"
          variant="ghost"
        >
          <ChevronLeft aria-hidden="true" className="size-3.5" />
          {m.session_dialogs_checkpoints_2({}, { locale })}
        </Button>
      ) : footerHint ? (
        <span className="me-auto min-w-0 text-form-hint text-muted-foreground">{footerHint}</span>
      ) : null}

      <Button
        data-testid="session-rewind-cancel"
        disabled={busy}
        onClick={onCancel}
        type="button"
        variant="outline"
      >
        {m.session_dialogs_cancel({}, { locale })}
      </Button>
      <Button
        data-testid="session-rewind-confirm"
        disabled={primaryDisabled}
        onClick={onPrimaryClick}
        type="button"
        variant="destructive"
      >
        {submitting ? (
          <Spinner aria-hidden="true" className="size-3.5" />
        ) : (
          <RotateCcw aria-hidden="true" className="size-3.5" />
        )}
        {primaryLabel}
      </Button>
    </DialogFooter>
  );
}

/**
 * Confirmation dialog for rewinding conversation context and (when eligible)
 * workspace files to before a chosen checkpoint.
 */
export function SessionRewindDialogView(props: SessionRewindDialogViewProps) {
  const locale = useLocale();

  const loading = props.loading ?? false;
  const submitting = props.submitting ?? false;
  const recoveringCheckout = props.recoveringCheckout ?? false;
  const error = props.error ?? null;
  const viewState = deriveRewindDialogViewState(
    {
      loading,
      preview: props.preview,
      mode: props.mode,
      allFilesLoaded: props.allFilesLoaded ?? false,
      submitting,
      recoveringCheckout,
      error,
    },
    locale
  );
  const onPrimaryClick =
    viewState.attemptLocked && props.onRetryAttempt ? props.onRetryAttempt : props.onConfirm;

  return (
    <Dialog
      onOpenChange={next => {
        if (viewState.busy && !next) return;
        props.onOpenChange(next);
      }}
      open={props.open}
    >
      <DialogContent
        aria-busy={loading || viewState.busy || undefined}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="session-rewind-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description={m.session_dialogs_removes_later_turns_so_the_agent_continues_cleanly(
            {},
            { locale }
          )}
          icon={RotateCcw}
          onClose={viewState.busy ? undefined : () => props.onOpenChange(false)}
          title={m.session_dialogs_rewind_session({}, { locale })}
          tone="neutral"
        />

        <EntityDialogBody className="flex flex-col gap-4 pb-5">
          <RewindTargetQuote
            attachmentCount={props.targetAttachmentCount}
            checkpointIndex={props.targetCheckpointIndex}
            createdAtLabel={props.targetCreatedAtLabel}
            promptPreview={props.targetPromptPreview}
          />

          <RewindDialogBodySwitch
            attemptLocked={viewState.attemptLocked}
            error={error}
            loading={loading}
            preview={props.preview}
            readyProps={{
              allFilesLoaded: props.allFilesLoaded ?? false,
              attemptLocked: viewState.attemptLocked,
              error,
              loadingRemainingFiles: props.loadingRemainingFiles ?? false,
              mode: props.mode,
              modeSwitchDisabled: (props.modeSwitchDisabled ?? false) || viewState.attemptLocked,
              onLoadRemainingFiles: props.onLoadRemainingFiles,
              onModeChange: props.onModeChange,
              onRecoverCheckout: props.onRecoverCheckout,
              onRefreshPreview: props.onRefreshPreview,
              onRetryAttempt: props.onRetryAttempt,
              onSwitchToConversationOnly: props.onSwitchToConversationOnly,
              recoveringCheckout,
              recoveryCheckoutRoot: props.recoveryCheckoutRoot,
              recoveryToken: props.recoveryToken,
              submitting,
              workspaceId: props.workspaceId,
            }}
          />
        </EntityDialogBody>

        <RewindDialogFooter
          attemptLocked={viewState.attemptLocked}
          busy={viewState.busy}
          footerHint={viewState.footerHint}
          onBack={props.onBack}
          onCancel={() => props.onOpenChange(false)}
          onPrimaryClick={onPrimaryClick}
          primaryDisabled={viewState.primaryDisabled}
          primaryLabel={viewState.primaryLabel}
          submitting={submitting}
        />
      </DialogContent>
    </Dialog>
  );
}
