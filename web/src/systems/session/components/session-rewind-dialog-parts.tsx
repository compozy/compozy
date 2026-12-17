/**
 * Shared sub-blocks for `SessionRewindDialogView`: target prompt quote,
 * affected file list with 200+ file pagination, and loading skeleton (`_uiux.md` S2).
 */
import { Paperclip, RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import { useId, useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Checkbox,
  cn,
  Eyebrow,
  HelpTip,
  Pill,
  ScrollArea,
  Skeleton,
  SkeletonRegion,
  SkeletonRows,
  SkeletonText,
  Spinner,
} from "@compozy/ui";

import type {
  RewindFileAction,
  RewindFileChange,
  SessionRewindErrorState,
  SessionRewindPreview,
} from "../lib/session-rewind-types";

function splitPath(path: string): { dir: string; name: string } {
  const index = path.lastIndexOf("/");
  if (index < 0) return { dir: "", name: path };
  return { dir: path.slice(0, index + 1), name: path.slice(index + 1) };
}

const FILE_ACTION_META: Record<RewindFileAction, { label: string; className: string }> = {
  modified: { label: "Modified", className: "text-muted-foreground" },
  deleted: { label: "Delete", className: "text-destructive" },
  created: { label: "Restore", className: "text-success" },
};

export function RewindTargetQuote({
  checkpointIndex,
  createdAtLabel,
  promptPreview,
  attachmentCount,
}: {
  checkpointIndex?: number;
  createdAtLabel: string;
  promptPreview: string;
  attachmentCount: number;
}) {
  const hasText = promptPreview.trim().length > 0;
  const attachmentLabel =
    attachmentCount === 1
      ? "[1 attachment]"
      : attachmentCount > 1
        ? `[${attachmentCount} attachments]`
        : "[Attachment]";
  const showIndex = checkpointIndex !== undefined && checkpointIndex > 0;
  const showTime = createdAtLabel.trim().length > 0;

  return (
    <div
      className="flex flex-col gap-1.5 rounded-lg bg-sunken px-3.5 py-3"
      data-testid="rewind-target-quote"
    >
      <div className="flex items-center gap-2 text-eyebrow text-subtle">
        {showIndex ? (
          <span className="font-mono font-medium text-muted-foreground tabular-nums">
            #{checkpointIndex}
          </span>
        ) : null}
        {showIndex && showTime ? (
          <span aria-hidden="true" className="text-faint">
            ·
          </span>
        ) : null}
        {showTime ? <span className="tabular-nums">{createdAtLabel}</span> : null}
        <span className="ms-auto text-faint">Rewind to before this message</span>
      </div>
      {hasText ? (
        <p className="line-clamp-2 text-small-body leading-relaxed text-fg">{promptPreview}</p>
      ) : (
        <p className="inline-flex items-center gap-1.5 text-small-body text-muted-foreground">
          <Paperclip aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span>{attachmentLabel}</span>
        </p>
      )}
    </div>
  );
}

function RewindFileRow({ file }: { file: RewindFileChange }) {
  const { dir, name } = splitPath(file.path);
  const actionMeta = FILE_ACTION_META[file.action];
  const insertions = file.insertions ?? 0;
  const deletions = file.deletions ?? 0;
  return (
    <li className="flex min-h-10 min-w-0 items-center gap-3 px-3 py-2 text-small-body">
      <span className="min-w-0 flex-1 truncate font-mono text-transcript-caption">
        {dir ? <span className="text-subtle">{dir}</span> : null}
        <span className="font-medium text-fg">{name}</span>
      </span>
      <span className={cn("shrink-0 text-eyebrow font-medium", actionMeta.className)}>
        {actionMeta.label}
      </span>
      <span className="flex w-18 shrink-0 items-center justify-end gap-1.5 font-mono text-transcript-caption tabular-nums">
        {insertions > 0 ? <span className="font-medium text-success">+{insertions}</span> : null}
        {deletions > 0 ? <span className="font-medium text-destructive">−{deletions}</span> : null}
      </span>
    </li>
  );
}

export function RewindFilesSection({
  preview,
  allFilesLoaded,
  loadingRemainingFiles = false,
  onLoadRemainingFiles,
}: {
  preview: SessionRewindPreview;
  allFilesLoaded: boolean;
  loadingRemainingFiles?: boolean;
  onLoadRemainingFiles?: () => void;
}) {
  const loadedFiles =
    allFilesLoaded && preview.remainingFiles
      ? [...preview.filesToRestore, ...preview.remainingFiles]
      : preview.filesToRestore;
  const truncatedPending = preview.filesTruncated && !allFilesLoaded;
  const loadedCount = truncatedPending ? loadedFiles.length : preview.totalFilesToRestore;
  const totalInsertions = loadedFiles.reduce((sum, file) => sum + (file.insertions ?? 0), 0);
  const totalDeletions = loadedFiles.reduce((sum, file) => sum + (file.deletions ?? 0), 0);

  return (
    <section className="flex flex-col gap-2" data-testid="rewind-files-section">
      <div className="flex items-center gap-1.5">
        <Eyebrow className="text-subtle">Files to restore</Eyebrow>
        <HelpTip label="About restored files" side="top">
          Ignored files such as .env, node_modules, and build outputs are never modified or deleted.
        </HelpTip>
        <div className="ms-auto flex items-center gap-2">
          <Pill className="tabular-nums" size="xs" tone="neutral">
            {preview.totalFilesToRestore.toLocaleString("en-US")}{" "}
            {preview.totalFilesToRestore === 1 ? "file" : "files"}
          </Pill>
          {totalInsertions > 0 || totalDeletions > 0 ? (
            <span className="flex items-center gap-1 font-mono text-transcript-caption tabular-nums">
              <span className="font-medium text-success">+{totalInsertions}</span>
              <span className="font-medium text-destructive">−{totalDeletions}</span>
            </span>
          ) : null}
        </div>
      </div>

      <div className="overflow-hidden rounded-md border border-line-soft bg-sunken/50">
        <ScrollArea
          className="overflow-hidden"
          viewportClassName={truncatedPending ? "max-h-36" : "max-h-52"}
        >
          <ul className="divide-y divide-line-soft" data-testid="rewind-files-list">
            {loadedFiles.map(file => (
              <RewindFileRow file={file} key={file.path} />
            ))}
          </ul>
        </ScrollArea>

        {truncatedPending ? (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-soft bg-sunken px-3 py-2">
            <span className="text-eyebrow text-muted-foreground tabular-nums">
              Showing {loadedCount.toLocaleString("en-US")} of{" "}
              {preview.totalFilesToRestore.toLocaleString("en-US")} files
            </span>
            <Button
              data-testid="rewind-load-remaining-files"
              disabled={loadingRemainingFiles}
              onClick={onLoadRemainingFiles}
              size="xs"
              type="button"
              variant="secondary"
            >
              {loadingRemainingFiles ? <Spinner aria-hidden="true" className="size-3" /> : null}
              Load remaining files ({loadedCount} of {preview.totalFilesToRestore})
            </Button>
          </div>
        ) : preview.filesTruncated && allFilesLoaded ? (
          <div className="flex items-center justify-between border-t border-line-soft bg-sunken px-3 py-2 text-eyebrow text-muted-foreground tabular-nums">
            <span>All {preview.totalFilesToRestore.toLocaleString("en-US")} files loaded</span>
            <span className="text-subtle">Ready to restore</span>
          </div>
        ) : null}
      </div>
    </section>
  );
}

export function RewindLoadingBody() {
  return (
    <SkeletonRegion className="flex flex-col gap-4" label="Loading rewind preview">
      <SkeletonText className="w-64 text-small-body" />

      <div className="flex flex-col gap-2">
        <Skeleton className="h-3 w-24" />
        <div className="grid grid-cols-2 gap-1 rounded-lg bg-sunken p-1">
          <Skeleton className="h-9 w-full rounded-md" />
          <Skeleton className="h-9 w-full rounded-md" />
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between">
          <Skeleton className="h-3 w-28" />
          <Skeleton className="h-4 w-20 rounded-pill" />
        </div>
        <div className="overflow-hidden rounded-md border border-line-soft bg-sunken/50">
          <SkeletonRows
            className="divide-y divide-line-soft"
            count={4}
            rowClassName="flex-row items-center justify-between gap-3 px-3 py-3"
          >
            <Skeleton className="h-3.5 w-3/5" />
            <Skeleton className="h-3.5 w-16" />
          </SkeletonRows>
        </div>
      </div>
    </SkeletonRegion>
  );
}

/**
 * Explicit operator inspection & acknowledgment panel for interrupted checkout recovery (`CR-006`,
 * `_dx.md` §4). Shared identically between fresh preview blocks and submit errors so the operator
 * always inspects disk state and confirms before `acknowledge: true` removes the safety pin.
 */
export function RewindRecoveryPanel({
  recoveryCheckoutRoot,
  workspaceId,
  disabled = false,
  recoveringCheckout,
  onRecoverCheckout,
}: {
  /** Exact, caller-authorized recovery checkout root from the daemon (`CR-006`). */
  recoveryCheckoutRoot?: string;
  workspaceId?: string;
  disabled?: boolean;
  recoveringCheckout: boolean;
  onRecoverCheckout?: () => void;
}) {
  const [acknowledged, setAcknowledged] = useState(false);
  const checkboxId = useId();
  const exactRoot =
    typeof recoveryCheckoutRoot === "string" && recoveryCheckoutRoot.trim().length > 0
      ? recoveryCheckoutRoot
      : "";
  const hasEdgeWhitespace = exactRoot !== exactRoot.trim();
  const canAcknowledgeInUi = exactRoot.length > 0 && (Boolean(onRecoverCheckout) || disabled);
  const cliWorkspace = workspaceId?.trim() || "<workspace-id>";

  return (
    <div
      className="flex flex-col gap-2.5 rounded-md border border-line bg-sunken/70 p-3 text-small-body"
      data-testid="rewind-recovery-panel"
    >
      <p className="font-medium text-fg">Inspect checkout before acknowledging recovery</p>
      <p className="text-form-hint text-muted-foreground">
        Acknowledging recovery clears the recovery lock and removes the safety pin. It does not
        repair or revert files on disk — inspect your checkout (for example,{" "}
        <code className="font-mono text-mono-id text-fg">git status</code>) first.
      </p>

      {canAcknowledgeInUi ? (
        <>
          <div className="rounded-sm border border-line-soft bg-surface-1 px-2.5 py-1.5">
            <span className="block text-eyebrow text-subtle">Affected checkout</span>
            <span className="inline-flex max-w-full items-baseline font-mono text-mono-id break-all text-fg">
              {hasEdgeWhitespace ? (
                <span aria-hidden="true" className="select-none text-subtle">
                  &ldquo;
                </span>
              ) : null}
              <code
                className="font-mono text-mono-id whitespace-pre-wrap break-all text-fg"
                data-testid="rewind-recovery-checkout-root"
              >
                {exactRoot}
              </code>
              {hasEdgeWhitespace ? (
                <span aria-hidden="true" className="select-none text-subtle">
                  &rdquo;
                </span>
              ) : null}
            </span>
            {hasEdgeWhitespace ? (
              <span
                className="mt-1 block text-eyebrow text-muted-foreground"
                data-testid="rewind-recovery-whitespace-hint"
              >
                Path contains leading or trailing whitespace.
              </span>
            ) : null}
          </div>
          <label
            className="flex cursor-pointer items-start gap-2 text-form-hint text-fg-2"
            htmlFor={checkboxId}
          >
            <Checkbox
              checked={acknowledged}
              className="mt-0.5 shrink-0"
              data-testid="rewind-recovery-acknowledge-checkbox"
              disabled={disabled || recoveringCheckout}
              id={checkboxId}
              onCheckedChange={checked => setAcknowledged(checked === true)}
            />
            <span>
              I inspected this checkout on disk and understand that acknowledging only removes the
              safety pin without repairing files.
            </span>
          </label>
          <div className="flex items-center gap-2 pt-0.5">
            <Button
              className="bg-popover"
              data-testid="rewind-recover-checkout"
              disabled={disabled || recoveringCheckout || !onRecoverCheckout || !acknowledged}
              onClick={onRecoverCheckout}
              size="xs"
              type="button"
              variant="outline"
            >
              {recoveringCheckout ? <Spinner aria-hidden="true" className="size-3" /> : null}
              Acknowledge recovery
            </Button>
          </div>
        </>
      ) : (
        <div
          className="flex flex-col gap-1.5 rounded-sm border border-line-soft bg-surface-1 px-2.5 py-2 text-form-hint text-muted-foreground"
          data-testid="rewind-recovery-cli-guidance"
        >
          <p>
            The exact affected checkout could not be confirmed for this session (for example, a
            nested checkout, an in-progress recovery, or another scope). Inspect the affected
            checkout on disk and acknowledge recovery from the CLI:
          </p>
          <code className="font-mono text-mono-id break-all text-fg">
            compozy session checkpoints recover --workspace {cliWorkspace} --checkout-root
            &lt;absolute-path&gt; --acknowledge
          </code>
        </div>
      )}
    </div>
  );
}

export function RewindErrorAlert({
  error,
  recoveryCheckoutRoot,
  workspaceId,
  submitting,
  recoveringCheckout,
  onRefreshPreview,
  onRetryAttempt,
  onRecoverCheckout,
  onSwitchToConversationOnly,
}: {
  error: SessionRewindErrorState;
  recoveryCheckoutRoot?: string;
  workspaceId?: string;
  submitting: boolean;
  recoveringCheckout: boolean;
  onRefreshPreview?: () => void;
  onRetryAttempt?: () => void;
  onRecoverCheckout?: () => void;
  onSwitchToConversationOnly?: () => void;
}) {
  const showTryAgain = error.attemptLocked === true && Boolean(onRetryAttempt);
  const showRefresh =
    !showTryAgain && Boolean(onRefreshPreview) && error.code !== "session_not_found";
  const showRecoveryPanel = error.canRecoverCheckout === true && !error.attemptLocked;
  const showSwitch =
    !error.attemptLocked &&
    error.canSwitchToConversationOnly &&
    Boolean(onSwitchToConversationOnly);
  const hasActions = showTryAgain || showRefresh || showSwitch;

  return (
    <div className="flex flex-col gap-3">
      <Alert data-testid="rewind-error-alert" variant="destructive">
        <TriangleAlert aria-hidden="true" />
        <AlertTitle>{error.title}</AlertTitle>
        <AlertDescription>{error.description}</AlertDescription>
        {hasActions ? (
          <AlertActions className="justify-start gap-2 pt-1.5">
            {showTryAgain ? (
              <Button
                className="bg-popover"
                data-testid="rewind-retry-attempt"
                disabled={submitting || recoveringCheckout}
                onClick={onRetryAttempt}
                size="xs"
                type="button"
                variant="outline"
              >
                <RefreshCw aria-hidden="true" />
                Try again
              </Button>
            ) : null}
            {showRefresh ? (
              <Button
                className="bg-popover"
                data-testid="rewind-refresh-preview"
                disabled={submitting || recoveringCheckout}
                onClick={onRefreshPreview}
                size="xs"
                type="button"
                variant="outline"
              >
                <RefreshCw aria-hidden="true" />
                Refresh preview
              </Button>
            ) : null}
            {showSwitch ? (
              <Button
                data-testid="rewind-switch-conversation-only"
                disabled={submitting || recoveringCheckout}
                onClick={onSwitchToConversationOnly}
                size="xs"
                type="button"
                variant="outline"
              >
                Switch to conversation only
              </Button>
            ) : null}
          </AlertActions>
        ) : null}
      </Alert>

      {showRecoveryPanel ? (
        <RewindRecoveryPanel
          disabled={submitting}
          onRecoverCheckout={onRecoverCheckout}
          recoveringCheckout={recoveringCheckout}
          recoveryCheckoutRoot={error.recoveryCheckoutRoot ?? recoveryCheckoutRoot}
          workspaceId={workspaceId}
        />
      ) : null}
    </div>
  );
}
