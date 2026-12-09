import { Button, Empty, Separator, Spinner, VirtualList } from "@compozy/ui";
import { ArrowDown, ChevronUp, MessageSquare, RotateCcw, SearchX, X } from "@compozy/ui/icons";

import { usePanelFeed, type PanelFeed } from "../../hooks/use-panel-feed";
import type { FeedRow } from "../../lib/panel-feed";
import type { PanelBlock } from "../../types";
import { PanelFeedItemRow } from "./feed-item-row";
import { PanelFeedToolbar } from "./feed-toolbar";
import { usePanelBlockHost } from "./panel-block-context";

function DayDivider({ label }: { label: string }) {
  return <Separator className="my-1.5 gap-2.5 py-0.5" label={label} lineClassName="bg-line-soft" />;
}

/** The unread divider; "Mark read" sits after the rule so the separator holds no control. */
function UnreadDivider({ count, onMarkRead }: { count: number; onMarkRead: () => void }) {
  return (
    <div
      className="mt-2 mb-1.5 flex items-center gap-2 py-0.5"
      data-testid="panel-feed-unread-divider"
    >
      <Separator
        className="min-w-0 flex-1 gap-2"
        label={`New entries · ${count} unread`}
        labelClassName="text-fg tabular-nums"
        lineClassName="bg-line-strong"
      />
      <button
        className="shrink-0 rounded-xs px-1 text-micro text-subtle outline-none hover:text-fg focus-visible:shadow-focus-ring"
        onClick={onMarkRead}
        type="button"
      >
        Mark read
      </button>
    </div>
  );
}

/** "Load earlier" above the first row: a button, a spinner while the range is out, or Retry. */
function EarlierControl({ feed }: { feed: PanelFeed }) {
  if (!feed.hasEarlier) return null;
  if (feed.earlierStatus === "loading") {
    return (
      <div
        aria-busy="true"
        className="mb-2 flex items-center justify-center gap-2 rounded-md border border-line-soft bg-canvas-soft py-2 text-micro text-muted-foreground"
        data-testid="panel-feed-loading-earlier"
      >
        <Spinner className="size-3" />
        <span>Loading earlier entries…</span>
      </div>
    );
  }
  if (feed.earlierStatus === "failed") {
    return (
      <div
        className="mb-2 flex items-center justify-between gap-2 border-b border-line py-1.5 text-micro text-destructive"
        role="alert"
      >
        <span>Couldn't load earlier entries.</span>
        <Button onClick={feed.loadEarlier} size="xs" type="button" variant="secondary">
          <RotateCcw aria-hidden="true" className="size-3" />
          Retry
        </Button>
      </div>
    );
  }
  return (
    <div className="mb-2 flex justify-center">
      <Button
        data-testid="panel-feed-load-earlier"
        onClick={feed.loadEarlier}
        size="xs"
        type="button"
        variant="secondary"
      >
        <ChevronUp aria-hidden="true" className="size-3.5" />
        {feed.earlierCount > 0
          ? `Load earlier (${feed.earlierCount.toLocaleString()} earlier)`
          : "Load earlier"}
      </Button>
    </div>
  );
}

function MarkedBand({ feed }: { feed: PanelFeed }) {
  if (feed.markedNumber === null) return null;
  return (
    <div
      className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2 px-3 py-1 text-micro text-muted-foreground"
      data-testid="panel-feed-marked"
    >
      <span>
        Cited entry{" "}
        <span className="font-mono font-medium text-fg-strong">#{feed.markedNumber}</span>
      </span>
      <Button
        aria-label="Clear highlight"
        onClick={feed.clearMark}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" className="size-3" />
      </Button>
    </div>
  );
}

function separatedFrom(previous: FeedRow | undefined, row: FeedRow): boolean {
  if (!previous || row.day || row.unread) return false;
  return previous.item.author !== row.item.author;
}

function FeedEmpty({ feed }: { feed: PanelFeed }) {
  if (feed.filtering) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center py-8">
        <Empty
          action={
            <Button onClick={feed.clearFilters} size="sm" type="button" variant="secondary">
              Clear filters
            </Button>
          }
          data-testid="panel-feed-no-match"
          description="Try a different filter or search word."
          icon={SearchX}
          size="compact"
          title="Nothing matches"
        />
      </div>
    );
  }
  return (
    <div className="flex min-h-0 flex-1 items-center justify-center py-8">
      <Empty
        data-testid="panel-feed-empty"
        icon={MessageSquare}
        size="compact"
        title="No entries yet"
      />
    </div>
  );
}

/**
 * `feed` (US-021, US-029 AC-3): a virtual window over the program's items, oldest to newest.
 * Earlier ranges load on demand, the unread divider marks the first unread item, long bodies
 * clamp, a citation jumps to its item and marks it, and new items never move a reader who
 * scrolled up; "Go to newest" brings them back.
 */
export function FeedBlock({ block }: { block: PanelBlock }) {
  const host = usePanelBlockHost();
  const feed = usePanelFeed(block, host.sendEvent);
  const { list, rows } = feed;
  const showNewest = rows.length > 0 && !list.isAtEnd;
  return (
    <div className="flex min-h-72 min-w-0 flex-1 flex-col" data-slot="panel-feed-block">
      <PanelFeedToolbar feed={feed} />
      <MarkedBand feed={feed} />
      {rows.length === 0 ? (
        <FeedEmpty feed={feed} />
      ) : (
        <div className="relative flex min-h-0 flex-1 flex-col">
          <VirtualList
            aria-label="Feed"
            className="flex-1 pt-2.5 pb-1.5"
            data-testid="panel-feed-viewport"
            header={<EarlierControl feed={feed} />}
            list={list}
            renderItem={(row, index) => (
              <>
                {row.day ? <DayDivider label={row.day} /> : null}
                {row.unread ? (
                  <UnreadDivider count={feed.unreadCount} onMarkRead={feed.markRead} />
                ) : null}
                <PanelFeedItemRow
                  assetUrl={host.assetUrl}
                  marked={row.number !== null && row.number === feed.markedNumber}
                  onCite={feed.jumpTo}
                  onName={feed.selectName}
                  row={row}
                  separated={separatedFrom(rows[index - 1], row)}
                />
              </>
            )}
          />
          {showNewest ? (
            <div className="pointer-events-none absolute right-0 bottom-2 left-0 z-20 flex justify-center">
              <Button
                className="pointer-events-auto rounded-pill shadow-pop"
                data-testid="panel-feed-go-newest"
                onClick={feed.goToNewest}
                size="xs"
                type="button"
                variant="primary"
              >
                <ArrowDown aria-hidden="true" className="size-3.5" />
                <span className="tabular-nums">
                  {list.newBelowCount > 0
                    ? `${list.newBelowCount} new · Go to newest`
                    : "Go to newest"}
                </span>
              </Button>
            </div>
          ) : null}
        </div>
      )}
    </div>
  );
}
