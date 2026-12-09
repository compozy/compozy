/**
 * `feed` block renderer (`_dx.md` §Block catalog (v1), US-029).
 * Single-row filter and search toolbar, earlier-range loading with skeleton/error Retry,
 * quiet calendar day dividers, unread divider, clamped long bodies, citation jump highlight,
 * floating "Go to newest", empty/no-match states, and optional attached `ComposerBlock`.
 */
import "../swarm.css";

import { AlertCircle, ArrowDown, ChevronUp, MessageSquare, RotateCcw, SearchX, X } from "@compozy/ui/icons";

import { Button, Empty, Pill, SearchInput, Skeleton, Spinner } from "@compozy/ui";

import { catalogDayKey, catalogDayLabel } from "./catalog-time";
import type { CatalogFeedItem } from "./catalog-types";
import { ComposerBlock } from "./composer-block";
import { FeedItemRow } from "./feed-item-row";
import { useCatalogFeed } from "./hooks/use-catalog-feed";

export interface FeedBlockProps {
  window: {
    first: number;
    last: number;
    total: number;
    hasEarlier: boolean;
    loadingEarlier?: boolean;
    earlierError?: string;
  };
  items: readonly CatalogFeedItem[];
  earlierItems?: readonly CatalogFeedItem[];
  unreadFrom?: number;
  filters: readonly string[];
  initialFilter?: string | null;
  search: string;
  initialMarkedNumber?: number | null;
  initialScrolledUp?: boolean;
  initialNewBelow?: number;
  composer?: {
    placeholder: string;
    mentions: readonly string[];
    submit: { action: string; field: string };
  };
  loading?: boolean;
  error?: string;
}

export function FeedBlock({
  window: win,
  items,
  earlierItems,
  unreadFrom,
  filters,
  initialFilter = null,
  search,
  initialMarkedNumber = null,
  initialScrolledUp = false,
  initialNewBelow = 0,
  composer,
  loading = false,
  error,
}: FeedBlockProps) {
  const feed = useCatalogFeed({
    initialItems: items,
    earlierItems,
    initialFilter,
    initialSearch: search,
    initialUnreadFrom: unreadFrom,
    initialMarkedNumber,
    initialScrolledUp,
    initialNewBelow,
    initialLoadingEarlier: win.loadingEarlier,
    initialEarlierError: win.earlierError,
  });

  if (loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-3 p-4" data-slot="catalog-feed-block">
        <Skeleton className="h-7 w-full rounded-md" />
        <Skeleton className="h-14 w-full rounded-md" />
        <Skeleton className="h-14 w-full rounded-md" />
      </div>
    );
  }

  if (error) {
    return (
      <div
        className="mx-4 flex items-center justify-between gap-2 border-b border-line py-2.5 text-meta text-destructive"
        data-slot="catalog-feed-block"
        role="alert"
      >
        <span className="flex min-w-0 items-center gap-2">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <span className="min-w-0 flex-1">{error}</span>
        </span>
      </div>
    );
  }

  const byNumber = new Map<number, CatalogFeedItem>();
  for (const item of feed.items) {
    if (item.number !== undefined) byNumber.set(item.number, item);
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col" data-slot="catalog-feed-block">
      <div className="flex shrink-0 items-center gap-1.5 border-b border-line px-3 py-1.5">
        <div className="swarm-edge-mask-right flex min-w-0 flex-1 items-center gap-1 overflow-x-auto pr-5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
          {filters.map(filter => {
            const active = feed.activeFilter?.toLowerCase() === filter.toLowerCase();
            return (
              <Pill
                active={active}
                className="shrink-0 cursor-pointer"
                key={filter}
                render={
                  <button
                    onClick={() => feed.setActiveFilter(active ? null : filter)}
                    type="button"
                  />
                }
                size="xs"
                tone="neutral"
              >
                {filter}
              </Pill>
            );
          })}
        </div>
        <SearchInput
          aria-label="Filter log"
          containerClassName="w-32 shrink-0"
          onChange={feed.setSearchQuery}
          placeholder="Search…"
          value={feed.searchQuery}
        />
        {feed.hasActiveFilter ? (
          <span className="shrink-0 text-micro text-subtle tabular-nums">
            {feed.visibleItems.length} of {feed.items.length}
          </span>
        ) : null}
      </div>

      {feed.markedNumber !== null ? (
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2 px-3 py-1 text-micro text-muted-foreground">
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
      ) : null}

      <div
        className="relative flex min-h-0 flex-1 flex-col overflow-y-auto px-3 pt-2.5 pb-1.5"
        ref={feed.scrollRef}
      >
        {feed.earlierCount > 0 || feed.loadingEarlier ? (
          <div className="mb-2 flex flex-col items-center gap-1.5">
            {feed.loadingEarlier ? (
              <div
                aria-busy="true"
                className="flex w-full items-center justify-center gap-2 rounded-md border border-line-soft bg-canvas-soft py-2 text-micro text-muted-foreground"
              >
                <Spinner className="size-3" />
                <span>Loading earlier entries…</span>
              </div>
            ) : (
              <Button onClick={feed.loadEarlier} size="xs" type="button" variant="secondary">
                <ChevronUp aria-hidden="true" className="size-3.5" />
                Load earlier ({feed.earlierCount} earlier)
              </Button>
            )}
            {feed.earlierError ? (
              <div
                className="flex w-full items-center justify-between gap-2 border-b border-line py-1.5 text-micro text-destructive"
                role="alert"
              >
                <span>{feed.earlierError}</span>
                <Button onClick={feed.loadEarlier} size="xs" type="button" variant="secondary">
                  <RotateCcw aria-hidden="true" className="size-3" />
                  Retry
                </Button>
              </div>
            ) : null}
          </div>
        ) : null}

        {feed.items.length === 0 ? (
          <div className="flex flex-1 items-center justify-center py-8">
            <Empty
              description="Entries appear here as checks run."
              icon={MessageSquare}
              size="compact"
              title="No entries yet"
            />
          </div>
        ) : feed.visibleItems.length === 0 ? (
          <div className="flex flex-1 items-center justify-center py-8">
            <Empty
              action={
                <Button onClick={feed.clearFilters} size="sm" type="button" variant="secondary">
                  Clear filters
                </Button>
              }
              description="Try a different filter chip or search word."
              icon={SearchX}
              size="compact"
              title="Nothing matches"
            />
          </div>
        ) : (
          <div className="flex flex-col pb-2">
            {feed.visibleItems.map((item, idx) => {
              const prev = idx > 0 ? feed.visibleItems[idx - 1] : undefined;
              const prevDay = prev ? catalogDayKey(prev.time) : "";
              const currDay = catalogDayKey(item.time);
              const showDayDivider = currDay !== "" && currDay !== prevDay;
              const showUnread =
                feed.unreadFrom !== undefined && item.number === feed.unreadFrom;
              const quoted = item.replyTo !== undefined ? byNumber.get(item.replyTo) : undefined;
              return (
                <div key={item.key}>
                  {showDayDivider ? (
                    <div
                      className="my-1.5 flex items-center gap-2.5 py-0.5 text-micro text-subtle"
                      role="separator"
                    >
                      <span aria-hidden="true" className="h-px flex-1 bg-line-soft" />
                      <span className="shrink-0 font-medium">{catalogDayLabel(item.time)}</span>
                      <span aria-hidden="true" className="h-px flex-1 bg-line-soft" />
                    </div>
                  ) : null}
                  {showUnread ? (
                    <div
                      className="mt-2 mb-1.5 flex items-center gap-2 py-0.5"
                      data-testid="catalog-feed-unread"
                      role="separator"
                    >
                      <span aria-hidden="true" className="h-px flex-1 bg-line-strong" />
                      <span className="shrink-0 text-micro font-medium text-fg tabular-nums">
                        New entries · {feed.unreadCount} unread
                      </span>
                      <button
                        className="shrink-0 rounded-xs px-1 text-micro text-subtle outline-none hover:text-fg focus-visible:shadow-focus-ring"
                        onClick={feed.clearUnread}
                        type="button"
                      >
                        Mark read
                      </button>
                      <span aria-hidden="true" className="h-px flex-1 bg-line-strong" />
                    </div>
                  ) : null}
                  <FeedItemRow
                    flashing={item.number !== undefined && feed.flashingNumber === item.number}
                    item={item}
                    marked={item.number !== undefined && feed.markedNumber === item.number}
                    onJumpToNumber={feed.markCited}
                    onSelectAuthor={author =>
                      feed.setActiveFilter(feed.activeFilter === author ? null : author)
                    }
                    quoted={quoted}
                    separated={Boolean(
                      prev && prev.author !== item.author && !showUnread && !showDayDivider
                    )}
                  />
                </div>
              );
            })}
          </div>
        )}

        {feed.scrolledUp && feed.visibleItems.length > 0 ? (
          <div className="sticky right-0 bottom-1 left-0 z-20 flex justify-center pt-1">
            <Button
              className="rounded-pill shadow-pop"
              onClick={feed.goToNewest}
              size="xs"
              type="button"
              variant="primary"
            >
              <ArrowDown aria-hidden="true" className="size-3.5" />
              <span>
                {feed.newBelow > 0 ? `${feed.newBelow} new · Go to newest` : "Go to newest"}
              </span>
            </Button>
          </div>
        ) : null}
      </div>

      {composer ? (
        <ComposerBlock
          mentions={composer.mentions}
          onSubmit={feed.appendNote}
          placeholder={composer.placeholder}
        />
      ) : null}
    </div>
  );
}
