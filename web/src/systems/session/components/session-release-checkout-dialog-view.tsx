import { CheckCircle2, File, FileDiff, FolderGit2, TriangleAlert } from "@compozy/ui/icons";

import { Alert, AlertDescription, cn, ConfirmDialog, HelpTip, Pill, Skeleton } from "@compozy/ui";

import { useReleaseConfirmArmed } from "../hooks/use-release-confirm-armed";
import type { SessionReleaseCheckoutFile } from "../lib/session-move-view";

/** The release preview as the dialog reads it (`GET …/release-checkout/preview`). */
export type SessionReleaseCheckoutState =
  | "loading"
  | "clean"
  | "differs"
  | "stale"
  | "in-use"
  | "error";

export interface SessionReleaseCheckoutDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  state: SessionReleaseCheckoutState;
  /** The worktree folder, for example `~/Code/storefront/.worktrees/fix-checkout-flake`. */
  path: string;
  /** "812 MB". */
  sizeLabel: string;
  /** The computer the session moved to. */
  targetName: string;
  /** Files here that differ from what moved. The dialog shows 20, then "and {n} more". */
  differingFiles: readonly SessionReleaseCheckoutFile[];
  /** Ignored items that go with the worktree. */
  ignoredCount?: number;
  /** The ignored items by path (Q19). The dialog shows 20, then "and {n} more". */
  ignoredItems?: readonly string[];
  /** Top-level folders the project setup makes again, such as `node_modules` (D-R1-2). */
  regenerableFolders?: readonly string[];
  /** The session that uses this worktree (`in-use`). */
  inUseBy?: string;
  /** The read or remove failure (`error`). */
  error?: string | null;
  /**
   * The digest of the preview on screen. Remove worktree sends it, so the daemon removes only
   * what the operator reviewed (`409 release_preview_stale` otherwise). Null while it loads.
   */
  previewDigest: string | null;
  pending: boolean;
  onConfirm: (previewDigest: string) => void;
}

const MAX_FILES = 20;

function splitPath(fullPath: string): { prefix: string; name: string } {
  const slash = fullPath.lastIndexOf("/");
  if (slash < 0) return { prefix: "", name: fullPath };
  return {
    prefix: fullPath.slice(0, slash + 1),
    name: fullPath.slice(slash + 1),
  };
}

function FileList({
  files,
  kind = "diff",
  maxHeightClassName = "max-h-36",
  testId = "session-release-files",
}: {
  files: readonly SessionReleaseCheckoutFile[];
  kind?: "diff" | "ignored";
  maxHeightClassName?: string;
  testId?: string;
}) {
  const shown = files.slice(0, MAX_FILES);
  const more = files.length - shown.length;
  const Icon = kind === "ignored" ? File : FileDiff;
  return (
    <ul
      className={cn(
        "divide-y divide-line-soft overflow-y-auto rounded-md border border-line-soft bg-sunken/50",
        maxHeightClassName
      )}
      data-testid={testId}
    >
      {shown.map(file => {
        const { prefix, name } = splitPath(file.path);
        return (
          <li
            className="flex min-w-0 items-center gap-2.5 px-3 py-1.5 text-small-body"
            key={file.path}
          >
            <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <span className="flex min-w-0 flex-1 items-baseline font-mono text-mono-id">
              {prefix ? <span className="min-w-0 truncate text-subtle">{prefix}</span> : null}
              <span className="shrink-0 text-fg">{name}</span>
            </span>
            {file.additions !== undefined ? (
              <span className="shrink-0 font-mono text-mono-id tabular-nums">
                <span className="text-success">+{file.additions}</span>{" "}
                <span className="text-destructive">−{file.deletions ?? 0}</span>
              </span>
            ) : null}
          </li>
        );
      })}
      {more > 0 ? (
        <li className="px-3 py-1.5 text-meta text-muted-foreground">and {more} more</li>
      ) : null}
    </ul>
  );
}

function SectionHeading({
  title,
  count,
  countTone = "neutral",
  helpLabel,
  helpContent,
}: {
  title: string;
  count: number;
  countTone?: "neutral" | "warning";
  helpLabel: string;
  helpContent: string;
}) {
  return (
    <div className="flex items-center gap-2">
      <span className="text-small-body font-medium text-fg">{title}</span>
      <Pill form="tint" size="sm" tone={countTone}>
        {count}
      </Pill>
      <HelpTip label={helpLabel}>{helpContent}</HelpTip>
    </div>
  );
}

function Body(props: SessionReleaseCheckoutDialogViewProps) {
  const { state, differingFiles, ignoredCount = 0, targetName } = props;
  const ignoredItems = props.ignoredItems ?? [];
  const regenerable = props.regenerableFolders ?? [];
  const { prefix, name } = splitPath(props.path);

  return (
    <div className="flex flex-col gap-4">
      {state === "stale" ? (
        <Alert data-testid="session-release-stale" role="status" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertDescription>The worktree changed. Review it again.</AlertDescription>
        </Alert>
      ) : null}

      <div
        className="flex min-w-0 items-center justify-between gap-2.5 rounded-md border border-line-soft bg-sunken px-3 py-2"
        data-testid="session-release-path"
      >
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <FolderGit2 aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <code className="flex min-w-0 flex-1 items-baseline font-mono text-mono-id">
            {prefix ? <span className="min-w-0 truncate text-subtle">{prefix}</span> : null}
            <span className="shrink-0 font-medium text-fg">{name}</span>
          </code>
        </div>
        <Pill className="shrink-0 font-mono tabular-nums" form="tint" size="sm" tone="neutral">
          {props.sizeLabel}
        </Pill>
      </div>

      {state === "loading" ? (
        <div aria-busy="true" className="flex flex-col gap-2">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      ) : null}

      {state === "clean" ? (
        <div className="flex items-center gap-2.5 rounded-md border border-line-soft bg-sunken/50 px-3 py-2.5 text-small-body text-muted-foreground">
          <CheckCircle2 aria-hidden="true" className="size-4 shrink-0 text-success" />
          <span>Nothing is lost. Every tracked file exists on {targetName}.</span>
        </div>
      ) : null}

      {(state === "differs" || state === "stale") && differingFiles.length > 0 ? (
        <section className="flex flex-col gap-2">
          <SectionHeading
            count={differingFiles.length}
            countTone="warning"
            helpContent="Files changed here after the move. Removing this worktree deletes them permanently."
            helpLabel="About files not on target"
            title={`Not on ${targetName}`}
          />
          <FileList files={differingFiles} />
        </section>
      ) : null}

      {ignoredCount > 0 && state !== "loading" ? (
        <section className="flex flex-col gap-2">
          <SectionHeading
            count={ignoredCount}
            helpContent="Ignored files are never copied during a move and are removed with this worktree."
            helpLabel="About ignored files"
            title="Ignored files"
          />
          {ignoredItems.length > 0 ? (
            <FileList
              files={ignoredItems.map(path => ({ path }))}
              kind="ignored"
              maxHeightClassName="max-h-32"
              testId="session-release-ignored"
            />
          ) : null}
        </section>
      ) : null}

      {regenerable.length > 0 && state !== "loading" ? (
        <div className="flex flex-wrap items-center gap-1.5 border-t border-line-soft pt-3 text-meta text-muted-foreground">
          <span>Also removes</span>
          {regenerable.map(folder => (
            <code
              className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-mono-id text-fg-2"
              key={folder}
            >
              {folder}
            </code>
          ))}
          <HelpTip label="About build folders">
            The project setup can create these folders again.
          </HelpTip>
        </div>
      ) : null}
    </div>
  );
}

/**
 * Remove the worktree a moved session kept on its source (`_uiux.md` S10). It compares the
 * worktree with what moved, so the operator sees exactly which files would be lost. The safe
 * exit, Keep worktree, sits next to the destructive action. Remove sends the digest of the list
 * on screen. After a stale refresh, the fresh list shows with the stale note and Remove re-arms
 * after a short pause.
 */
export function SessionReleaseCheckoutDialogView(props: SessionReleaseCheckoutDialogViewProps) {
  const { state, pending, previewDigest } = props;
  const armed = useReleaseConfirmArmed(state === "stale" ? previewDigest : null);
  const blocked =
    previewDigest === null ||
    !armed ||
    state === "loading" ||
    state === "in-use" ||
    state === "error";
  const error =
    state === "in-use" && props.inUseBy
      ? `${props.inUseBy} uses this worktree.`
      : state === "error"
        ? (props.error ?? "Couldn't read the worktree.")
        : null;
  return (
    <ConfirmDialog
      body={<Body {...props} />}
      cancelLabel="Keep worktree"
      confirmButtonProps={{
        disabled: blocked || pending,
        "data-testid": "session-release-confirm",
      }}
      confirmLabel="Remove worktree"
      contentProps={{
        initialFocus: undefined,
        className: "max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg",
        "data-testid": "session-release-dialog",
        "data-state": state,
      }}
      error={error}
      icon={FolderGit2}
      isPending={pending}
      onConfirm={() => {
        if (!blocked && previewDigest !== null) props.onConfirm(previewDigest);
      }}
      onOpenChange={props.onOpenChange}
      open={props.open}
      title="Remove the kept worktree?"
      tone="destructive"
    />
  );
}

/** The differing-files list, shared with the move dialog's "Release and move" block. */
export { FileList as SessionReleaseFileList };
