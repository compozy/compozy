import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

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
          <code className="font-mono text-mono-id">{branch}</code>{" "}
          {m.session_moves_is_held_by_a_kept_worktree_on({}, { locale })} {targetName}
        </span>
        <HelpTip label={m.session_moves_about_releasing_this_worktree({}, { locale })}>
          {m.session_moves_deleted_only_after_the_move_succeeds_if_the({}, { locale })} {targetName}
          .
        </HelpTip>
      </AlertTitle>
      <AlertDescription className="flex flex-col gap-2">
        {stale ? (
          <span className="font-medium text-fg" data-testid="session-move-release-stale">
            {m.session_moves_the_worktree_on({}, { locale })} {targetName}{" "}
            {m.session_moves_changed_review_it_again({}, { locale })}
          </span>
        ) : null}
        {files.length > 0 ? (
          <>
            <span>{m.session_moves_files_in_this_worktree_were_not_part_of({}, { locale })}</span>
            <SessionReleaseFileList
              files={files}
              maxHeightClassName="max-h-32"
              testId="session-move-release-files"
            />
          </>
        ) : (
          <span>
            {m.session_moves_nothing_in_the_kept_worktree_is_missing_from({}, { locale })}
          </span>
        )}
        {ignoredCount > 0 ? (
          <span className="text-meta text-muted-foreground">
            {m.session_moves_plus({}, { locale })} {ignoredCount}{" "}
            {m.session_moves_ignored({}, { locale })}{" "}
            {ignoredCount === 1
              ? m.session_moves_item({}, { locale })
              : m.session_moves_items({}, { locale })}{" "}
            {m.session_moves_deleted_with_it({}, { locale })}
          </span>
        ) : null}
      </AlertDescription>
    </Alert>
  );
}
