/**
 * Pure presentation view for `SessionRewindDialog` (`_uiux.md` S2).
 * Promoted directly from the approved session-checkpoint-rewind prototype,
 * composing exclusively from `@compozy/ui` primitives.
 */
import {
  ChevronLeft,
  Clock,
  FilesIcon,
  GitCommitHorizontalIcon,
  MessageSquare,
  RotateCcw,
  TriangleAlert,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Alert,
  AlertDescription,
  AlertMeta,
  AlertTitle,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  dialogShellClass,
  EntityDialogBody,
  EntityDialogHeader,
  Eyebrow,
  Spinner,
  ToggleGroup,
  ToggleGroupItem,
} from "@compozy/ui";

import { ineligibleRewindMessage, shortCommitSha } from "../lib/session-rewind-copy";
import type {
  RewindMode,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "../lib/session-rewind-types";
import {
  RewindErrorAlert,
  RewindFilesSection,
  RewindLoadingBody,
  RewindRecoveryPanel,
  RewindTargetQuote,
} from "./session-rewind-dialog-parts";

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

function RewindReadyBody({
  preview,
  workspaceId,
  recoveryCheckoutRoot,
  attemptLocked,
  mode,
  onModeChange,
  modeSwitchDisabled,
  allFilesLoaded,
  loadingRemainingFiles,
  onLoadRemainingFiles,
  submitting,
  recoveringCheckout,
  error,
  onRefreshPreview,
  onRetryAttempt,
  onRecoverCheckout,
  onSwitchToConversationOnly,
}: {
  preview: SessionRewindPreview;
  workspaceId?: string;
  recoveryCheckoutRoot?: string;
  attemptLocked: boolean;
  mode: RewindMode;
  onModeChange: (mode: RewindMode) => void;
  modeSwitchDisabled: boolean;
  allFilesLoaded: boolean;
  loadingRemainingFiles: boolean;
  onLoadRemainingFiles?: () => void;
  submitting: boolean;
  recoveringCheckout: boolean;
  error: SessionRewindErrorState | null;
  onRefreshPreview?: () => void;
  onRetryAttempt?: () => void;
  onRecoverCheckout?: () => void;
  onSwitchToConversationOnly?: () => void;
}) {
  const queuedBlocked = preview.pendingInputs > 0;
  const filesEligible = preview.fileRestoreEligible && preview.totalFilesToRestore > 0;
  const turnLabel = preview.discardedTurns === 1 ? "turn" : "turns";
  const messageLabel = preview.discardedMessages === 1 ? "message" : "messages";
  const fromSha = shortCommitSha(preview.checkpointHeadSha);
  const toSha = shortCommitSha(preview.currentHeadSha);
  const resolvedRecoveryRoot = preview.recoveryCheckoutRoot ?? recoveryCheckoutRoot;
  const showPreviewRecoveryPanel =
    !preview.fileRestoreEligible &&
    preview.fileRestoreIneligibleReason === "recovery_incomplete" &&
    !(error?.canRecoverCheckout === true && !error.attemptLocked);

  return (
    <div className="flex flex-col gap-4">
      <p className="text-small-body text-fg-2 tabular-nums" data-testid="rewind-impact-summary">
        Discard{" "}
        <span className="font-medium text-fg">
          {preview.discardedTurns} {turnLabel}
        </span>{" "}
        ({preview.discardedMessages} {messageLabel}) from here onward.
      </p>

      {queuedBlocked ? (
        <Alert data-testid="rewind-queued-blocker" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>Queued messages are waiting to send</AlertTitle>
          <AlertDescription>Clear queued messages before rewinding this session.</AlertDescription>
        </Alert>
      ) : null}

      {preview.activeTurnRunning && !queuedBlocked ? (
        <div
          className="flex items-start gap-2.5 rounded-md bg-info-tint px-3.5 py-2.5 text-small-body text-fg-2"
          data-testid="rewind-stop-notice"
          role="status"
        >
          <Clock aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-info" />
          <div className="min-w-0 flex-1">
            <p className="font-medium text-fg">The current turn will stop before rewinding.</p>
            {preview.hasOpenDecision ? (
              <p className="mt-0.5 text-form-hint text-muted-foreground">
                The open approval prompt for this turn will also be canceled.
              </p>
            ) : null}
          </div>
        </div>
      ) : null}

      {error ? (
        <RewindErrorAlert
          error={error}
          onRecoverCheckout={attemptLocked ? undefined : onRecoverCheckout}
          onRefreshPreview={onRefreshPreview}
          onRetryAttempt={onRetryAttempt}
          onSwitchToConversationOnly={onSwitchToConversationOnly}
          recoveringCheckout={recoveringCheckout}
          recoveryCheckoutRoot={resolvedRecoveryRoot}
          submitting={submitting}
          workspaceId={workspaceId}
        />
      ) : null}

      <section className="flex flex-col gap-2">
        <Eyebrow className="text-subtle">What to rewind</Eyebrow>
        <ToggleGroup
          aria-label="Rewind scope"
          className="grid w-full grid-cols-2 rounded-lg bg-sunken p-1"
          data-testid="rewind-mode-toggle"
          onValueChange={next => {
            if (modeSwitchDisabled) return;
            const picked = next[0];
            if (picked === "files" || picked === "conversation") {
              onModeChange(picked);
            }
          }}
          spacing={1}
          value={[mode]}
        >
          <ToggleGroupItem
            className="h-9 w-full justify-center gap-2 rounded-md border border-transparent text-small-body aria-pressed:border-line aria-pressed:bg-surface-2 aria-pressed:text-fg"
            data-testid="rewind-mode-files"
            disabled={
              !filesEligible || queuedBlocked || submitting || recoveringCheckout || modeSwitchDisabled
            }
            value="files"
          >
            <FilesIcon aria-hidden="true" className="size-3.5" />
            Conversation and files
          </ToggleGroupItem>
          <ToggleGroupItem
            className="h-9 w-full justify-center gap-2 rounded-md border border-transparent text-small-body aria-pressed:border-line aria-pressed:bg-surface-2 aria-pressed:text-fg"
            data-testid="rewind-mode-conversation"
            disabled={queuedBlocked || submitting || recoveringCheckout || modeSwitchDisabled}
            value="conversation"
          >
            <MessageSquare aria-hidden="true" className="size-3.5" />
            Conversation only
          </ToggleGroupItem>
        </ToggleGroup>
      </section>

      {!preview.fileRestoreEligible ? (
        <div className="flex flex-col gap-3">
          <Alert data-testid="rewind-file-ineligible-alert" role="status" variant="warning">
            <TriangleAlert aria-hidden="true" />
            <AlertDescription>{ineligibleRewindMessage(preview)}</AlertDescription>
          </Alert>
          {showPreviewRecoveryPanel ? (
            <RewindRecoveryPanel
              disabled={submitting || attemptLocked}
              onRecoverCheckout={attemptLocked ? undefined : onRecoverCheckout}
              recoveringCheckout={recoveringCheckout}
              recoveryCheckoutRoot={resolvedRecoveryRoot}
              workspaceId={workspaceId}
            />
          ) : null}
        </div>
      ) : null}

      {mode === "files" && preview.fileRestoreEligible && preview.headMoved ? (
        <Alert data-testid="rewind-head-moved-alert" role="status" variant="warning">
          <GitCommitHorizontalIcon aria-hidden="true" />
          <AlertDescription>
            Commits were made since this checkpoint. Restoring files updates your working tree
            without resetting Git history.
          </AlertDescription>
          {fromSha && toSha ? (
            <AlertMeta className="font-mono text-mono-id tabular-nums">
              <span>
                {fromSha} → {toSha}
              </span>
            </AlertMeta>
          ) : null}
        </Alert>
      ) : null}

      {mode === "files" && filesEligible ? (
        <RewindFilesSection
          allFilesLoaded={allFilesLoaded}
          loadingRemainingFiles={loadingRemainingFiles}
          onLoadRemainingFiles={onLoadRemainingFiles}
          preview={preview}
        />
      ) : null}
    </div>
  );
}

/**
 * Confirmation dialog for rewinding conversation context and (when eligible)
 * workspace files to before a chosen checkpoint.
 */
export function SessionRewindDialogView({
  open,
  onOpenChange,
  targetCheckpointIndex,
  targetCreatedAtLabel,
  targetPromptPreview,
  targetAttachmentCount,
  workspaceId,
  recoveryCheckoutRoot,
  loading = false,
  preview,
  mode,
  onModeChange,
  modeSwitchDisabled = false,
  allFilesLoaded = false,
  loadingRemainingFiles = false,
  onLoadRemainingFiles,
  submitting = false,
  recoveringCheckout = false,
  error = null,
  onRefreshPreview,
  onRetryAttempt,
  onRecoverCheckout,
  onSwitchToConversationOnly,
  onBack,
  onConfirm,
}: SessionRewindDialogViewProps) {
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
    (!attemptLocked && (loading || !preview || queuedBlocked || truncatedBlocked || errorBlocksConfirm));

  const primaryLabel: ReactNode = submitting
    ? activeTurnRunning
      ? "Stopping and rewinding…"
      : "Rewinding…"
    : error?.attemptLocked
      ? "Try again"
      : activeTurnRunning
        ? "Stop and rewind"
        : "Rewind";

  const footerHint =
    truncatedBlocked && preview
      ? `Load all ${preview.totalFilesToRestore.toLocaleString("en-US")} files before restoring files.`
      : null;

  return (
    <Dialog
      onOpenChange={next => {
        if (busy && !next) return;
        onOpenChange(next);
      }}
      open={open}
    >
      <DialogContent
        aria-busy={loading || busy || undefined}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="session-rewind-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description="Removes later turns so the agent continues cleanly from here."
          icon={RotateCcw}
          onClose={busy ? undefined : () => onOpenChange(false)}
          title="Rewind session"
          tone="neutral"
        />

        <EntityDialogBody className="flex flex-col gap-4 pb-5">
          <RewindTargetQuote
            attachmentCount={targetAttachmentCount}
            checkpointIndex={targetCheckpointIndex}
            createdAtLabel={targetCreatedAtLabel}
            promptPreview={targetPromptPreview}
          />

          {loading ? (
            <RewindLoadingBody />
          ) : !preview && error ? (
            <RewindErrorAlert
              error={error}
              onRecoverCheckout={attemptLocked ? undefined : onRecoverCheckout}
              onRefreshPreview={onRefreshPreview}
              onRetryAttempt={onRetryAttempt}
              onSwitchToConversationOnly={onSwitchToConversationOnly}
              recoveringCheckout={recoveringCheckout}
              recoveryCheckoutRoot={recoveryCheckoutRoot}
              submitting={submitting}
              workspaceId={workspaceId}
            />
          ) : !preview ? (
            <RewindLoadingBody />
          ) : (
            <RewindReadyBody
              allFilesLoaded={allFilesLoaded}
              attemptLocked={attemptLocked}
              error={error}
              loadingRemainingFiles={loadingRemainingFiles}
              mode={mode}
              modeSwitchDisabled={modeSwitchDisabled || attemptLocked}
              onLoadRemainingFiles={onLoadRemainingFiles}
              onModeChange={onModeChange}
              onRecoverCheckout={attemptLocked ? undefined : onRecoverCheckout}
              onRefreshPreview={onRefreshPreview}
              onRetryAttempt={onRetryAttempt}
              onSwitchToConversationOnly={onSwitchToConversationOnly}
              preview={preview}
              recoveringCheckout={recoveringCheckout}
              recoveryCheckoutRoot={recoveryCheckoutRoot}
              submitting={submitting}
              workspaceId={workspaceId}
            />
          )}
        </EntityDialogBody>

        <DialogFooter
          className="min-h-editor-footer items-center gap-2 sm:flex-wrap"
          variant="ruled"
        >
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
              Checkpoints
            </Button>
          ) : footerHint ? (
            <span className="me-auto min-w-0 text-form-hint text-muted-foreground">
              {footerHint}
            </span>
          ) : null}

          <Button
            data-testid="session-rewind-cancel"
            disabled={busy}
            onClick={() => onOpenChange(false)}
            type="button"
            variant="outline"
          >
            Cancel
          </Button>
          <Button
            data-testid="session-rewind-confirm"
            disabled={primaryDisabled}
            onClick={error?.attemptLocked && onRetryAttempt ? onRetryAttempt : onConfirm}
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
      </DialogContent>
    </Dialog>
  );
}
