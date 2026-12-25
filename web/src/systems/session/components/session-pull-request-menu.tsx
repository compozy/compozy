import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { FolderGit2 } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  cn,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  MenuTreeItems,
  useRelativeTick,
} from "@compozy/ui";

import { copySessionText } from "../lib/session-copy";
import { pullRequestMenuTree, type PullRequestMenuTreeInput } from "../lib/pull-request-menu-tree";

export type SessionPullRequestMenuProps = Omit<
  PullRequestMenuTreeInput,
  "onCopy" | "testId" | "key" | "now"
> & {
  /** Summary above the actions (the head chip); rows keep the bare action list. */
  header?: ReactNode;
  /** Accessible name of the menu; a branch without a PR reads `Branch actions`. */
  label?: string;
  /** Opens the session's worktree details; the head chip shows it last. */
  onOpenWorktree?: () => void;
};

/**
 * The pull request menu of the topbar PR chip and of a Linked work row: one tree
 * (`pullRequestMenuTree`), the next action first. Items read
 * `session-pull-request-action-<id>`.
 */
export function SessionPullRequestMenu({
  header,
  label: providedLabel,
  onOpenWorktree,
  ...props
}: SessionPullRequestMenuProps) {
  const locale = useLocale();
  // The menu stays mounted beside its trigger, so its Refresh hint needs a clock that moves.
  const now = useRelativeTick(props.observedAt ?? "");
  const label = providedLabel ?? m.session_work_pull_request_actions({}, { locale });

  const nodes = pullRequestMenuTree(
    {
      ...props,
      now,
      onCopy: (text, kind) => void copySessionText(text, kind),
      testId: id => `session-pull-request-action-${id}`,
    },
    locale
  );
  return (
    <DropdownMenuContent
      align={header ? "end" : "start"}
      aria-label={label}
      className={cn(header ? "w-80 max-w-[calc(100vw-2rem)]" : "w-auto min-w-58")}
      data-testid="session-pull-request-menu"
    >
      {header ? (
        <>
          <div
            className="flex min-w-0 flex-col gap-2.5 px-2.5 py-2.5"
            data-slot="session-pull-request-menu-header"
          >
            {header}
          </div>
          <DropdownMenuSeparator />
        </>
      ) : null}
      <MenuTreeItems host="dropdown" nodes={nodes} />
      {onOpenWorktree ? (
        <DropdownMenuItem
          data-testid="session-pull-request-action-worktree-details"
          onClick={onOpenWorktree}
        >
          <FolderGit2 aria-hidden className="size-3" />
          {m.session_work_worktree_details({}, { locale })}
        </DropdownMenuItem>
      ) : null}
    </DropdownMenuContent>
  );
}
