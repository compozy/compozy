import { ArrowRight, FolderGit2, GitFork } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { ComputerStatusChip } from "@/systems/computers/components/computer-status-chip";
import type { ComputerStatus } from "@/systems/computers/mocks/remote-computers-types";

import type { SessionMoveComputer } from "../lib/session-move-view";

/** Why the source kept its worktree after the move. */
export type SessionMovedWorktreeReason = "changed_after_move" | "shared" | "cleanup_failed";

const WORKTREE_REASON: Record<SessionMovedWorktreeReason, string> = {
  changed_after_move: "files changed after the move",
  shared: "another session uses it",
  cleanup_failed: "it could not be removed",
};

export interface SessionMovedBannerProps {
  target: SessionMoveComputer & {
    /** `unlinked` when the computer is no longer linked to this account. */
    status: ComputerStatus | "unlinked";
    /** The session moved on from the target; the last computer known to hold it. */
    lastSeen?: SessionMoveComputer | null;
    /** When an offline target was last seen, for example "Last seen 12 minutes ago". */
    lastSeenLabel?: string | null;
  };
  /** The computer this copy stays on. */
  sourceName: string;
  onOpen?: () => void;
  onFork?: () => void;
  worktree?: { reason: SessionMovedWorktreeReason; onRemove: () => void } | null;
  /** A quiet line about what Fork starts from, when the saved changes expired. */
  forkNote?: string | null;
}

function headline(target: SessionMovedBannerProps["target"]): string {
  if (target.status === "unlinked") {
    return `This session moved to ${target.name}, which is no longer linked.`;
  }
  return `This session moved to ${target.name}.`;
}

/**
 * The moved copy's composer slot (`_uiux.md` S5): one sentence, Open on the target, and Fork.
 * It keeps the composer's width and bottom edge, so the page does not jump. Every state keeps
 * at least one action: Fork stays when the target is offline or no longer linked.
 */
export function SessionMovedBanner({
  target,
  sourceName,
  onOpen,
  onFork,
  worktree = null,
  forkNote = null,
}: SessionMovedBannerProps) {
  const offline = target.status === "offline";
  const canOpen = target.status !== "unlinked" && onOpen !== undefined;
  const openName = target.lastSeen?.name ?? target.name;
  return (
    <div
      className="mx-auto flex w-full max-w-3xl px-3 pt-2 pb-4 sm:px-6 sm:pb-5"
      data-testid="session-moved-banner"
      role="status"
    >
      <div className="flex min-w-0 flex-1 flex-col rounded-lg border border-line bg-surface-2">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2.5 px-3.5 py-3 sm:flex-nowrap sm:px-4 sm:py-3.5">
          <div className="flex min-w-0 flex-1 basis-52 items-start gap-2.5 sm:items-center sm:gap-3">
            <ArrowRight
              aria-hidden="true"
              className="mt-0.5 size-4 shrink-0 text-muted-foreground sm:mt-0"
            />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="text-small-body text-fg">{headline(target)}</span>
              {target.lastSeen ? (
                <span className="text-meta text-muted-foreground">
                  Last seen on {target.lastSeen.name}
                </span>
              ) : offline ? (
                <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-meta text-muted-foreground">
                  <span>
                    {target.name} is offline.
                    {target.lastSeenLabel ? ` ${target.lastSeenLabel}.` : null}
                  </span>
                  <ComputerStatusChip status="offline" />
                </span>
              ) : null}
              {forkNote ? (
                <span className="text-meta text-muted-foreground">{forkNote}</span>
              ) : null}
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-2 max-sm:ml-auto">
            {onFork ? (
              <Button onClick={onFork} size="sm" type="button" variant="ghost">
                <GitFork aria-hidden="true" data-icon="inline-start" />
                Fork
              </Button>
            ) : null}
            {canOpen ? (
              <Button disabled={offline} onClick={onOpen} size="sm" type="button">
                Open on {openName}
              </Button>
            ) : null}
          </div>
        </div>
        {worktree ? (
          <div
            className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 border-t border-line-soft px-3.5 py-2.5 sm:flex-nowrap sm:px-4 sm:py-3"
            data-testid="session-moved-banner-worktree"
          >
            <div className="flex min-w-0 flex-1 basis-48 items-start gap-2.5 sm:items-center sm:gap-3">
              <FolderGit2
                aria-hidden="true"
                className="mt-0.5 size-4 shrink-0 text-subtle sm:mt-0"
              />
              <span className="min-w-0 flex-1 text-small-body text-muted-foreground">
                Worktree kept on {sourceName}: {WORKTREE_REASON[worktree.reason]}.
              </span>
            </div>
            <Button
              className="shrink-0 max-sm:ml-auto"
              onClick={worktree.onRemove}
              size="sm"
              type="button"
              variant="secondary"
            >
              Remove worktree
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}
