import { FolderGit2 } from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle, HelpTip } from "@compozy/ui";

import type { SessionReleaseCheckoutFile } from "../lib/session-move-view";
import { SessionReleaseFileList } from "./session-release-checkout-dialog-view";

export interface SessionMoveReleaseBlockProps {
  branch: string;
  /** The computer that keeps the worktree, which is also the move target. */
  targetName: string;
  /** Files in the kept worktree that the target did not receive. The list shows 20. */
  files: readonly SessionReleaseCheckoutFile[];
  /** Ignored items that go with the worktree. */
  ignoredCount?: number;
  /** Start answered `409 release_preview_stale`: the list is the fresh preview. */
  stale?: boolean;
}

/**
 * The move dialog's "Release and move" block (`_uiux.md` S2, US-009 EC-2): the session's own
 * kept worktree on the target holds the branch. It lists the files that worktree has and the
 * move did not bring, so the operator confirms the deletion with the same list the release
 * preview shows.
 */
export function SessionMoveReleaseBlock({
  branch,
  targetName,
  files,
  ignoredCount = 0,
  stale = false,
}: SessionMoveReleaseBlockProps) {
  return (
    <Alert
      data-stale={stale ? "true" : undefined}
      data-testid="session-move-release-block"
      role="status"
      variant="warning"
    >
      <FolderGit2 aria-hidden="true" />
      <AlertTitle className="flex flex-wrap items-center gap-1.5">
        <span>
          <code className="font-mono text-mono-id">{branch}</code> is held by a kept worktree on{" "}
          {targetName}
        </span>
        <HelpTip label="About releasing this worktree">
          Deleted only after the move succeeds. If the move fails, the worktree stays on{" "}
          {targetName}.
        </HelpTip>
      </AlertTitle>
      <AlertDescription className="flex flex-col gap-2">
        {stale ? (
          <span className="font-medium text-fg" data-testid="session-move-release-stale">
            The worktree on {targetName} changed. Review it again.
          </span>
        ) : null}
        {files.length > 0 ? (
          <>
            <span>
              Files in this worktree were not part of the move and are deleted once it succeeds:
            </span>
            <SessionReleaseFileList
              files={files}
              maxHeightClassName="max-h-32"
              testId="session-move-release-files"
            />
          </>
        ) : (
          <span>
            Nothing in the kept worktree is missing from the move. It is deleted once the move
            succeeds.
          </span>
        )}
        {ignoredCount > 0 ? (
          <span className="text-meta text-muted-foreground">
            Plus {ignoredCount} ignored {ignoredCount === 1 ? "item" : "items"} deleted with it.
          </span>
        ) : null}
      </AlertDescription>
    </Alert>
  );
}
