import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight, FolderGit2, GitFork } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { ComputerStatusChip } from "@/systems/computers/components/computer-status-chip";
import type { ComputerStatus } from "@/systems/computers/mocks/remote-computers-types";

import {
  sessionMovedWorktreeText,
  type SessionMovedWorktreeReason,
  type SessionMoveComputer,
} from "../lib/session-move-view";

export interface SessionMovedBannerProps {
  target: SessionMoveComputer & {
    /** `unlinked` when the computer is no longer linked to this account. */
    status: ComputerStatus | "unlinked";
    /** The session moved on from the target: the computer "Open on" opens instead. */
    openOn?: SessionMoveComputer | null;
    /** The chain stopped early: the last computer the resolver verified ("Last seen on"). */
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
  /** The move committed, but the target has not started the session yet. Only Fork is offered. */
  waiting?: boolean;
}

function headline(
  target: SessionMovedBannerProps["target"],
  waiting: boolean,
  locale: Locale = getLocale()
): string {
  if (waiting) {
    return m.session_moves_this_session_is_moving_to_destination_waiting_for(
      {
        destination: target.name,
        computer: target.name,
      },
      { locale }
    );
  }
  if (target.status === "unlinked") {
    return m.session_moves_this_session_moved_to_name_which_is_no(
      { name: target.name },
      { locale }
    );
  }
  return m.session_moves_this_session_moved_to_name({ name: target.name }, { locale });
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
  waiting = false,
}: SessionMovedBannerProps) {
  const locale = useLocale();

  const offline = target.status === "offline";
  const canOpen = !waiting && target.status !== "unlinked" && onOpen !== undefined;
  const openName = target.openOn?.name ?? target.name;
  return (
    <div
      className="mx-auto flex w-full max-w-3xl px-3 pt-2 pb-4 sm:px-6 sm:pb-5"
      data-state={waiting ? "waiting" : "moved"}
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
              <span className="text-small-body text-fg">{headline(target, waiting, locale)}</span>
              {target.lastSeen ? (
                <span
                  className="text-meta text-muted-foreground"
                  data-testid="session-moved-banner-last-seen"
                >
                  {m.session_moves_last_seen_on({}, { locale })} {target.lastSeen.name}
                </span>
              ) : null}
              {offline && !waiting ? (
                <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-meta text-muted-foreground">
                  <span>
                    {openName} {m.session_moves_is_offline({}, { locale })}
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
                {m.session_moves_fork({}, { locale })}
              </Button>
            ) : null}
            {canOpen ? (
              <Button disabled={offline} onClick={onOpen} size="sm" type="button">
                {m.session_moves_open_on({}, { locale })} {openName}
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
                {sessionMovedWorktreeText(worktree.reason, sourceName, locale)}
              </span>
            </div>
            <Button
              className="shrink-0 max-sm:ml-auto"
              onClick={worktree.onRemove}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.session_moves_remove_worktree({}, { locale })}
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}
