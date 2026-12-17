/**
 * Pure presentation view for `SessionRewindDialog` (`_uiux.md` S2).
 * Composes exclusively from `@compozy/ui` primitives so production Slice 4
 * can promote this view directly with zero structural rewrite.
 */
import {
  ChevronLeft,
  Clock,
  FilesIcon,
  GitCommitHorizontalIcon,
  MessageSquare,
  RefreshCw,
  RotateCcw,
  TriangleAlert,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Alert,
  AlertActions,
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

import { ineligibleRewindMessage } from "./rewind-copy";
import type { RewindMode, SessionRewindErrorState, SessionRewindPreview } from "./rewind-types";
import {
  RewindFilesSection,
  RewindLoadingBody,
  RewindTargetQuote,
} from "./session-rewind-dialog-parts";

export interface SessionRewindDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Target summary shown immediately even while the preview request is loading. */
  targetCheckpointIndex: number;
  targetCreatedAtLabel: string;
  targetPromptPreview: string;
  targetAttachmentCount: number;
  loading?: boolean;
  preview: SessionRewindPreview | null;
  mode: RewindMode;
  onModeChange: (mode: RewindMode) => void;
  /** Remaining files have been loaded when the initial preview truncated at 200 paths. */
  allFilesLoaded?: boolean;
  onLoadRemainingFiles?: () => void;
  submitting?: boolean;
  error?: SessionRewindErrorState | null;
  onRefreshPreview?: () => void;
  onSwitchToConversationOnly?: () => void;
  /** Present when opened from `/rewind` picker; renders a Back control in the footer. */
  onBack?: () => void;
  onConfirm: () => void;
}

function RewindReadyBody({
  preview,
  mode,
  onModeChange,
  allFilesLoaded,
  onLoadRemainingFiles,
  submitting,
  error,
  onRefreshPreview,
  onSwitchToConversationOnly,
}: {
  preview: SessionRewindPreview;
  mode: RewindMode;
  onModeChange: (mode: RewindMode) => void;
  allFilesLoaded: boolean;
  onLoadRemainingFiles?: () => void;
  submitting: boolean;
  error: SessionRewindErrorState | null;
  onRefreshPreview?: () => void;
  onSwitchToConversationOnly?: () => void;
}) {
  const queuedBlocked = preview.pendingInputs > 0;
  const filesEligible = preview.fileRestoreEligible && preview.totalFilesToRestore > 0;
  const turnLabel = preview.discardedTurns === 1 ? "turn" : "turns";
  const messageLabel = preview.discardedMessages === 1 ? "message" : "messages";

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
        <Alert data-testid="rewind-error-alert" variant="destructive">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>{error.title}</AlertTitle>
          <AlertDescription>{error.description}</AlertDescription>
          <AlertActions className="justify-start gap-2 pt-1.5">
            {onRefreshPreview ? (
              <Button
                className="bg-popover"
                disabled={submitting}
                onClick={onRefreshPreview}
                size="xs"
                type="button"
                variant="outline"
              >
                <RefreshCw aria-hidden="true" />
                Refresh preview
              </Button>
            ) : null}
            {error.canSwitchToConversationOnly && onSwitchToConversationOnly ? (
              <Button
                disabled={submitting}
                onClick={onSwitchToConversationOnly}
                size="xs"
                type="button"
                variant="outline"
              >
                Switch to conversation only
              </Button>
            ) : null}
          </AlertActions>
        </Alert>
      ) : null}

      <section className="flex flex-col gap-2">
        <Eyebrow className="text-subtle">What to rewind</Eyebrow>
        <ToggleGroup
          aria-label="Rewind scope"
          className="grid w-full grid-cols-2 rounded-lg bg-sunken p-1"
          data-testid="rewind-mode-toggle"
          onValueChange={next => {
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
            disabled={!filesEligible || queuedBlocked || submitting}
            value="files"
          >
            <FilesIcon aria-hidden="true" className="size-3.5" />
            Conversation and files
          </ToggleGroupItem>
          <ToggleGroupItem
            className="h-9 w-full justify-center gap-2 rounded-md border border-transparent text-small-body aria-pressed:border-line aria-pressed:bg-surface-2 aria-pressed:text-fg"
            data-testid="rewind-mode-conversation"
            disabled={queuedBlocked || submitting}
            value="conversation"
          >
            <MessageSquare aria-hidden="true" className="size-3.5" />
            Conversation only
          </ToggleGroupItem>
        </ToggleGroup>
      </section>

      {!preview.fileRestoreEligible ? (
        <Alert data-testid="rewind-file-ineligible-alert" role="status" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>{ineligibleRewindMessage(preview)}</AlertDescription>
        </Alert>
      ) : null}

      {mode === "files" && preview.fileRestoreEligible && preview.headMoved ? (
        <Alert data-testid="rewind-head-moved-alert" role="status" variant="warning">
          <GitCommitHorizontalIcon aria-hidden="true" />
          <AlertDescription>
            Commits were made since this checkpoint. Restoring files updates your working tree
            without resetting Git history.
          </AlertDescription>
          {preview.checkpointHeadSha && preview.currentHeadSha ? (
            <AlertMeta className="font-mono text-mono-id tabular-nums">
              <span>
                {preview.checkpointHeadSha} → {preview.currentHeadSha}
              </span>
            </AlertMeta>
          ) : null}
        </Alert>
      ) : null}

      {mode === "files" && filesEligible ? (
        <RewindFilesSection
          allFilesLoaded={allFilesLoaded}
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
  loading = false,
  preview,
  mode,
  onModeChange,
  allFilesLoaded = false,
  onLoadRemainingFiles,
  submitting = false,
  error = null,
  onRefreshPreview,
  onSwitchToConversationOnly,
  onBack,
  onConfirm,
}: SessionRewindDialogViewProps) {
  const activeTurnRunning = preview?.activeTurnRunning === true;
  const queuedBlocked = (preview?.pendingInputs ?? 0) > 0;
  const truncatedBlocked = mode === "files" && preview?.filesTruncated === true && !allFilesLoaded;
  const errorBlocksConfirm = error !== null && mode === "files";
  const primaryDisabled =
    loading || !preview || queuedBlocked || truncatedBlocked || errorBlocksConfirm || submitting;

  const primaryLabel: ReactNode = submitting
    ? activeTurnRunning
      ? "Stopping and rewinding…"
      : "Rewinding…"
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
        if (submitting && !next) return;
        onOpenChange(next);
      }}
      open={open}
    >
      <DialogContent
        aria-busy={loading || submitting || undefined}
        className={`grid-rows-[auto_minmax(0,1fr)_auto] text-fg ${dialogShellClass("sm")}`}
        data-testid="session-rewind-dialog"
        showCloseButton={false}
        unframed
      >
        <EntityDialogHeader
          description="Removes later turns so the agent continues cleanly from here."
          icon={RotateCcw}
          onClose={submitting ? undefined : () => onOpenChange(false)}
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

          {loading || !preview ? (
            <RewindLoadingBody />
          ) : (
            <RewindReadyBody
              allFilesLoaded={allFilesLoaded}
              error={error}
              mode={mode}
              onLoadRemainingFiles={onLoadRemainingFiles}
              onModeChange={onModeChange}
              onRefreshPreview={onRefreshPreview}
              onSwitchToConversationOnly={onSwitchToConversationOnly}
              preview={preview}
              submitting={submitting}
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
              disabled={submitting}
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
            disabled={submitting}
            onClick={() => onOpenChange(false)}
            type="button"
            variant="outline"
          >
            Cancel
          </Button>
          <Button
            data-testid="session-rewind-confirm"
            disabled={primaryDisabled}
            onClick={onConfirm}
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
