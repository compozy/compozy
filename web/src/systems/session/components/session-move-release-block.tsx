import { FolderGit2 } from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle } from "@compozy/ui";

import {
  SessionReleaseFileList,
  type SessionReleaseCheckoutFile,
} from "./session-release-checkout-dialog-view";

export interface SessionMoveReleaseBlockProps {
  branch: string;
  /** The computer that keeps the worktree, which is also the move target. */
  targetName: string;
  /** Files in the kept worktree that the target did not receive. The list shows 20. */
  files: readonly SessionReleaseCheckoutFile[];
  /** Ignored items that go with the worktree. */
  ignoredCount?: number;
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
}: SessionMoveReleaseBlockProps) {
  return (
    <Alert data-testid="session-move-release-block" role="status" variant="warning">
      <FolderGit2 aria-hidden="true" />
      <AlertTitle>
        <code className="font-mono text-mono-id">{branch}</code> is held by this session's kept
        worktree on {targetName}.
      </AlertTitle>
      <AlertDescription className="flex flex-col gap-3">
        {files.length > 0 ? (
          <>
            <span>
              These files on {targetName} were not part of the move. They are deleted after the
              move succeeds. If the move fails, the worktree stays.
            </span>
            <SessionReleaseFileList files={files} testId="session-move-release-files" />
          </>
        ) : (
          <span>
            The worktree has nothing the move does not bring. It is deleted after the move
            succeeds.
          </span>
        )}
        {ignoredCount > 0 ? <span>{ignoredCount} ignored items are deleted too.</span> : null}
      </AlertDescription>
    </Alert>
  );
}
