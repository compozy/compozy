/**
 * S8 Messages feed parts: filter and citation banners, empty states, day and unread dividers,
 * the virtualized message viewport, and the "new below" jump control.
 */
import type { VirtualItem } from "@tanstack/react-virtual";
import { ArrowDown, ChevronUp, MessageSquare, SearchX, X } from "@compozy/ui/icons";
import type { UIEvent } from "react";

import { Button, Empty, cn } from "@compozy/ui";

import { FeedMessageRow } from "../swarm-shared/feed-message-row";
import type { SwarmMessage } from "../swarm-shared/model";
import { dayDividerLabel, dayKeyForIso } from "../swarm-shared/swarm-time-format";

const RUN_GAP_MS = 5 * 60 * 1000;

function sameRecipients(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  return a.every((name, idx) => name === b[idx]);
}

function isSameAuthorRun(prev: SwarmMessage | undefined, curr: SwarmMessage): boolean {
  if (!prev) return false;
  if (prev.kind === "system" || curr.kind === "system") return false;
  if (prev.author.name !== curr.author.name || prev.author.kind !== curr.author.kind) return false;
  return Math.abs(Date.parse(curr.time) - Date.parse(prev.time)) <= RUN_GAP_MS;
}

/** Grouping flags for one row relative to the row above it. */
function messageRowLayout(
  prev: SwarmMessage | undefined,
  msg: SwarmMessage,
  unreadFromSeq: number | undefined
) {
  const dayChanged = !prev || dayKeyForIso(prev.time) !== dayKeyForIso(msg.time);
  const showUnreadDivider = unreadFromSeq !== undefined && msg.seq === unreadFromSeq;
  const continued = !dayChanged && !showUnreadDivider && isSameAuthorRun(prev, msg);
  return {
    dayChanged,
    showUnreadDivider,
    continued,
    sameRecipientsAsPrev:
      continued && prev !== undefined && sameRecipients(prev.recipients, msg.recipients),
    separated: Boolean(prev) && !dayChanged && !showUnreadDivider && !continued,
  };
}

export function ActiveFilterBar({
  label,
  matchCount,
  onClear,
}: {
  label: string;
  matchCount: number;
  onClear: () => void;
}) {
  return (
    <div
      className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2/60 px-3 py-1 text-micro text-muted-foreground"
      data-testid="messages-active-filter-bar"
    >
      <span className="truncate tabular-nums">
        Showing <span className="font-medium text-fg-strong">{label}</span>
        {" · "}
        {matchCount === 1 ? "1 message" : `${matchCount} messages`}
      </span>
      <Button onClick={onClear} size="xs" type="button" variant="quiet">
        Clear
      </Button>
    </div>
  );
}

export function CitationJumpBanner({
  markedSeq,
  onLatest,
  onClear,
}: {
  markedSeq: number;
  onLatest: () => void;
  onClear: () => void;
}) {
  return (
    <div
      className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2 px-3 py-1.5 text-micro text-muted-foreground"
      data-testid="citation-jump-banner"
    >
      <span>
        Marked message <span className="font-mono font-medium text-fg-strong">#{markedSeq}</span>
      </span>
      <div className="flex items-center gap-1">
        <Button onClick={onLatest} size="xs" type="button" variant="quiet">
          Latest
        </Button>
        <Button
          aria-label="Clear marked message"
          onClick={onClear}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3" />
        </Button>
      </div>
    </div>
  );
}

/** "No messages yet" before anyone posts; "Nothing matches" when filters hide every message. */
export function MessagesEmptyState({
  noMessages,
  onClearFilters,
}: {
  noMessages: boolean;
  onClearFilters: () => void;
}) {
  return (
    <div className="flex min-h-0 flex-1 items-center justify-center p-6">
      {noMessages ? (
        <Empty
          data-testid="messages-empty"
          description="Members post here once they start."
          icon={MessageSquare}
          size="compact"
          title="No messages yet."
        />
      ) : (
        <Empty
          action={
            <Button onClick={onClearFilters} size="sm" type="button" variant="secondary">
              Clear filters
            </Button>
          }
          data-testid="messages-no-match"
          description="Try a different member, kind, or search word."
          icon={SearchX}
          size="compact"
          title="Nothing matches"
        />
      )}
    </div>
  );
}

function MessagesDayDivider({ time, first }: { time: string; first: boolean }) {
  return (
    <div
      className={cn(
        "pb-1.5 text-micro font-medium text-subtle",
        !first && "mt-4 border-t border-line-soft pt-3"
      )}
      data-testid={`messages-day-divider-${dayKeyForIso(time)}`}
      role="separator"
    >
      {dayDividerLabel(time)}
    </div>
  );
}

/** Unread marker row. It holds a "Mark read" button, so it is a plain row, not a separator. */
function MessagesUnreadDivider({ count, onMarkRead }: { count: number; onMarkRead: () => void }) {
  return (
    <div
      className="mt-3 mb-1.5 flex items-center gap-2 py-0.5"
      data-testid="messages-unread-divider"
    >
      <span aria-hidden="true" className="h-px flex-1 bg-line-strong" />
      <span className="shrink-0 text-micro font-medium text-fg-strong tabular-nums">
        New messages · {count} unread
      </span>
      <button
        className="shrink-0 rounded-xs px-1 text-micro text-subtle outline-none hover:text-fg focus-visible:shadow-focus-ring"
        onClick={onMarkRead}
        type="button"
      >
        Mark read
      </button>
      <span aria-hidden="true" className="h-px flex-1 bg-line-strong" />
    </div>
  );
}

export interface MessagesViewportProps {
  scrollRef: (node: HTMLDivElement | null) => void;
  onScroll: (event: UIEvent<HTMLDivElement>) => void;
  measureElement: (node: Element | null) => void;
  virtualItems: readonly VirtualItem[];
  totalSize: number;
  messages: readonly SwarmMessage[];
  bySeq: ReadonlyMap<number, SwarmMessage>;
  earlierCount: number;
  unreadFromSeq?: number;
  unreadCount: number;
  markedSeq: number | null;
  flashingSeq: number | null;
  searchQuery: string;
  onLoadOlder: () => void;
  onClearUnread: () => void;
  onJumpToSeq: (seq: number) => void;
  onSelectMember: (name: string | null) => void;
}

export function MessagesViewport({
  scrollRef,
  onScroll,
  measureElement,
  virtualItems,
  totalSize,
  messages,
  bySeq,
  earlierCount,
  unreadFromSeq,
  unreadCount,
  markedSeq,
  flashingSeq,
  searchQuery,
  onLoadOlder,
  onClearUnread,
  onJumpToSeq,
  onSelectMember,
}: MessagesViewportProps) {
  return (
    <div
      className="min-h-0 flex-1 overflow-y-auto px-3 py-2"
      data-testid="messages-scroll-viewport"
      onScroll={onScroll}
      ref={scrollRef}
    >
      {earlierCount > 0 ? (
        <div className="mb-2 flex justify-center">
          <Button
            data-testid="messages-load-older"
            onClick={onLoadOlder}
            size="xs"
            type="button"
            variant="secondary"
          >
            <ChevronUp aria-hidden="true" className="size-3.5" />
            Load older ({earlierCount} earlier)
          </Button>
        </div>
      ) : null}

      <div className="relative w-full" style={{ height: totalSize }}>
        {virtualItems.map(vItem => {
          const msg = messages[vItem.index];
          if (!msg) return null;
          const prev = vItem.index > 0 ? messages[vItem.index - 1] : undefined;
          const layout = messageRowLayout(prev, msg, unreadFromSeq);
          return (
            <div
              className="absolute top-0 left-0 w-full"
              data-index={vItem.index}
              key={msg.id}
              ref={measureElement}
              style={{ transform: `translateY(${vItem.start}px)` }}
            >
              {layout.dayChanged ? (
                <MessagesDayDivider first={vItem.index === 0} time={msg.time} />
              ) : null}
              {layout.showUnreadDivider ? (
                <MessagesUnreadDivider count={unreadCount} onMarkRead={onClearUnread} />
              ) : null}
              <FeedMessageRow
                continued={layout.continued}
                flashing={flashingSeq === msg.seq}
                highlightQuery={searchQuery}
                marked={markedSeq === msg.seq}
                message={msg}
                onJumpToSeq={onJumpToSeq}
                onSelectMember={onSelectMember}
                quotedMessage={msg.replyTo === undefined ? undefined : bySeq.get(msg.replyTo)}
                sameRecipientsAsPrev={layout.sameRecipientsAsPrev}
                separated={layout.separated}
              />
            </div>
          );
        })}
      </div>
    </div>
  );
}

export function JumpToNewestButton({ count, onJump }: { count: number; onJump: () => void }) {
  return (
    <div className="pointer-events-none absolute right-6 bottom-3 left-3 z-20 flex justify-center">
      <Button
        className="pointer-events-auto rounded-pill shadow-pop"
        data-testid="messages-jump-newest"
        onClick={onJump}
        size="xs"
        type="button"
        variant="primary"
      >
        <ArrowDown aria-hidden="true" className="size-3.5" />
        <span className="tabular-nums">{count} new</span>
      </Button>
    </div>
  );
}
