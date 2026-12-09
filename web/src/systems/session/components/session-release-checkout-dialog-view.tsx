import { FileDiff, FolderGit2 } from "@compozy/ui/icons";

import { ConfirmDialog, Skeleton } from "@compozy/ui";

/** The release preview as the dialog reads it (`GET …/release-checkout/preview`). */
export type SessionReleaseCheckoutState =
  | "loading"
  | "clean"
  | "differs"
  | "stale"
  | "in-use"
  | "error";

export interface SessionReleaseCheckoutFile {
  path: string;
  additions?: number;
  deletions?: number;
}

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
  pending: boolean;
  onConfirm: () => void;
}

const MAX_FILES = 20;

function FileList({
  files,
  testId = "session-release-files",
}: {
  files: readonly SessionReleaseCheckoutFile[];
  testId?: string;
}) {
  const shown = files.slice(0, MAX_FILES);
  const more = files.length - shown.length;
  return (
    <ul className="flex flex-col gap-1.5" data-testid={testId}>
      {shown.map(file => {
        const slash = file.path.lastIndexOf("/");
        return (
          <li className="flex min-w-0 items-center gap-2.5 text-small-body" key={file.path}>
            <FileDiff aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <span className="min-w-0 flex-1 truncate font-mono text-mono-id">
              <span className="text-subtle">{file.path.slice(0, slash + 1)}</span>
              <span className="text-fg">{file.path.slice(slash + 1)}</span>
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
      {more > 0 ? <li className="pl-6 text-small-body text-muted-foreground">and {more} more</li> : null}
    </ul>
  );
}

function Body(props: SessionReleaseCheckoutDialogViewProps) {
  const { state, differingFiles, ignoredCount = 0, targetName } = props;
  const ignoredItems = props.ignoredItems ?? [];
  const regenerable = props.regenerableFolders ?? [];
  return (
    <div className="flex flex-col gap-4">
      <p className="flex min-w-0 items-center gap-2 text-small-body">
        <FolderGit2 aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <code className="min-w-0 truncate font-mono text-mono-id text-fg">{props.path}</code>
        <span className="shrink-0 text-muted-foreground tabular-nums">{props.sizeLabel}</span>
      </p>
      {state === "loading" ? (
        <div aria-busy="true" className="flex flex-col gap-2">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      ) : null}
      {state === "clean" ? (
        <p className="text-small-body text-muted-foreground">
          Nothing is lost. The same files exist on {targetName}.
        </p>
      ) : null}
      {(state === "differs" || state === "stale") && differingFiles.length > 0 ? (
        <div className="flex flex-col gap-2.5">
          <p className="text-small-body text-fg">
            {differingFiles.length} files here were not part of the move:
          </p>
          <FileList files={differingFiles} />
        </div>
      ) : null}
      {ignoredCount > 0 && state !== "loading" ? (
        <div className="flex flex-col gap-2.5">
          <p className="text-small-body text-muted-foreground">
            {ignoredCount} ignored items are deleted too.
          </p>
          {ignoredItems.length > 0 ? (
            <FileList
              files={ignoredItems.map(path => ({ path }))}
              testId="session-release-ignored"
            />
          ) : null}
        </div>
      ) : null}
      {regenerable.length > 0 && state !== "loading" ? (
        <p className="text-small-body text-muted-foreground">
          <span className="font-mono text-mono-id text-fg-2">{regenerable.join(", ")}</span> are
          deleted too. The project setup can make them again.
        </p>
      ) : null}
    </div>
  );
}

/**
 * Remove the worktree a moved session kept on its source (`_uiux.md` S10). It compares the
 * worktree with what moved, so the operator sees exactly which files would be lost. The safe
 * exit, Keep worktree, sits next to the destructive action.
 */
export function SessionReleaseCheckoutDialogView(props: SessionReleaseCheckoutDialogViewProps) {
  const { state, pending } = props;
  const blocked = state === "loading" || state === "in-use" || state === "error";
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
      confirmButtonProps={{ disabled: blocked || pending, "data-testid": "session-release-confirm" }}
      confirmLabel="Remove worktree"
      contentProps={{ "data-testid": "session-release-dialog", "data-state": state }}
      error={error}
      eyebrow="Operate · Session"
      icon={FolderGit2}
      isPending={pending}
      note={state === "stale" ? "The worktree changed. Review it again." : undefined}
      noteTone="warning"
      onConfirm={props.onConfirm}
      onOpenChange={props.onOpenChange}
      open={props.open}
      title="Remove the kept worktree?"
      tone="destructive"
    />
  );
}

/** The differing-files list, shared with the move dialog's "Release and move" block. */
export { FileList as SessionReleaseFileList };
