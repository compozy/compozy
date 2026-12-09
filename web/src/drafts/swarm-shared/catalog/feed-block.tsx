/**
 * `feed` block renderer (`_dx.md` §Block catalog (v1), US-029).
 * Single-row filter and search toolbar, earlier-range loading with skeleton/error Retry,
 * quiet calendar day dividers, unread divider, clamped long bodies, citation jump highlight,
 * floating "Go to newest", empty/no-match states, and optional attached `ComposerBlock`.
 */
import "../swarm.css";

import {
  AlertCircle,
  ArrowDown,
  ChevronUp,
  MessageSquare,
  RotateCcw,
  SearchX,
  X,
} from "@compozy/ui/icons";

import { Button, Empty, Pill, SearchInput, Skeleton, Spinner } from "@compozy/ui";

import { catalogDayKey, catalogDayLabel } from "./catalog-time-format";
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

function FeedLoadingState() {
  return (
    <div aria-busy="true" className="flex flex-col gap-3 p-4" data-slot="catalog-feed-block">
      <Skeleton className="h-7 w-full rounded-md" />
      <Skeleton className="h-14 w-full rounded-md" />
      <Skeleton className="h-14 w-full rounded-md" />
    </div>
  );
}

function FeedErrorState({ error }: { error: string }) {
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

function FeedToolbar({
  filters,
  activeFilter,
  onFilterChange,
  searchQuery,
  onSearchChange,
  matchLabel,
}: {
  filters: readonly string[];
  activeFilter: string | null;
  onFilterChange: (filter: string | null) => void;
  searchQuery: string;
  onSearchChange: (query: string) => void;
  matchLabel: string | null;
}) {
  return (
    <div className="flex shrink-0 items-center gap-1.5 border-b border-line px-3 py-1.5">
      <div className="swarm-edge-mask-right flex min-w-0 flex-1 items-center gap-1 overflow-x-auto pr-5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
        {filters.map(filter => {
          const active = activeFilter?.toLowerCase() === filter.toLowerCase();
          return (
            <Pill
              active={active}
              className="shrink-0 cursor-pointer"
              key={filter}
              render={
                <button onClick={() => onFilterChange(active ? null : filter)} type="button" />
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
        onChange={onSearchChange}
        placeholder="Search…"
        value={searchQuery}
      />
      {matchLabel ? (
        <span className="shrink-0 text-micro text-subtle tabular-nums">{matchLabel}</span>
      ) : null}
    </div>
  );
}

function CitedEntryBanner({
  markedNumber,
  onClear,
}: {
  markedNumber: number | null;
  onClear: () => void;
}) {
  if (markedNumber === null) return null;
  return (
    <div className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2 px-3 py-1 text-micro text-muted-foreground">
      <span>
        Cited entry <span className="font-mono font-medium text-fg-strong">#{markedNumber}</span>
      </span>
      <Button
        aria-label="Clear highlight"
        onClick={onClear}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" className="size-3" />
      </Button>
    </div>
  );
}

function EarlierEntries({
  earlierCount,
  loadingEarlier,
  earlierError,
  onLoadEarlier,
}: {
  earlierCount: number;
  loadingEarlier: boolean;
  earlierError: string | null;
  onLoadEarlier: () => void;
}) {
  if (earlierCount === 0 && !loadingEarlier) return null;
  return (
    <div className="mb-2 flex flex-col items-center gap-1.5">
      {loadingEarlier ? (
        <div
          aria-busy="true"
          className="flex w-full items-center justify-center gap-2 rounded-md border border-line-soft bg-canvas-soft py-2 text-micro text-muted-foreground"
        >
          <Spinner className="size-3" />
          <span>Loading earlier entries…</span>
        </div>
      ) : (
        <Button onClick={onLoadEarlier} size="xs" type="button" variant="secondary">
          <ChevronUp aria-hidden="true" className="size-3.5" />
          Load earlier ({earlierCount} earlier)
        </Button>
      )}
      {earlierError ? (
        <div
          className="flex w-full items-center justify-between gap-2 border-b border-line py-1.5 text-micro text-destructive"
          role="alert"
        >
          <span>{earlierError}</span>
          <Button onClick={onLoadEarlier} size="xs" type="button" variant="secondary">
            <RotateCcw aria-hidden="true" className="size-3" />
            Retry
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function FeedDayDivider({ time }: { time: string }) {
  return (
    <div
      className="my-1.5 flex items-center gap-2.5 py-0.5 text-micro text-subtle"
      role="separator"
    >
      <span aria-hidden="true" className="h-px flex-1 bg-line-soft" />
      <span className="shrink-0 font-medium">{catalogDayLabel(time)}</span>
      <span aria-hidden="true" className="h-px flex-1 bg-line-soft" />
    </div>
  );
}

/** Unread marker row. It holds a "Mark read" button, so it is a plain row, not a separator. */
function FeedUnreadDivider({ count, onMarkRead }: { count: number; onMarkRead: () => void }) {
  return (
    <div className="mt-2 mb-1.5 flex items-center gap-2 py-0.5" data-testid="catalog-feed-unread">
      <span aria-hidden="true" className="h-px flex-1 bg-line-strong" />
      <span className="shrink-0 text-micro font-medium text-fg tabular-nums">
        New entries · {count} unread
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

/** "Nothing matches" when filters hide every entry; "No entries yet" when the feed is empty. */
function FeedEmptyState({
  hasItems,
  onClearFilters,
}: {
  hasItems: boolean;
  onClearFilters: () => void;
}) {
  return (
    <div className="flex flex-1 items-center justify-center py-8">
      {hasItems ? (
        <Empty
          action={
            <Button onClick={onClearFilters} size="sm" type="button" variant="secondary">
              Clear filters
            </Button>
          }
          description="Try a different filter chip or search word."
          icon={SearchX}
          size="compact"
          title="Nothing matches"
        />
      ) : (
        <Empty
          description="Entries appear here as checks run."
          icon={MessageSquare}
          size="compact"
          title="No entries yet"
        />
      )}
    </div>
  );
}

interface FeedEntryListProps {
  items: readonly CatalogFeedItem[];
  visibleItems: readonly CatalogFeedItem[];
  unreadFrom?: number;
  unreadCount: number;
  markedNumber: number | null;
  flashingNumber: number | null;
  activeFilter: string | null;
  onClearUnread: () => void;
  onMarkCited: (number: number) => void;
  onFilterChange: (filter: string | null) => void;
}

function FeedEntryList({
  items,
  visibleItems,
  unreadFrom,
  unreadCount,
  markedNumber,
  flashingNumber,
  activeFilter,
  onClearUnread,
  onMarkCited,
  onFilterChange,
}: FeedEntryListProps) {
  const byNumber = new Map<number, CatalogFeedItem>();
  for (const item of items) {
    if (item.number !== undefined) byNumber.set(item.number, item);
  }
  return (
    <div className="flex flex-col pb-2">
      {visibleItems.map((item, idx) => {
        const prev = idx > 0 ? visibleItems[idx - 1] : undefined;
        const prevDay = prev ? catalogDayKey(prev.time) : "";
        const currDay = catalogDayKey(item.time);
        const showDayDivider = currDay !== "" && currDay !== prevDay;
        const showUnread = unreadFrom !== undefined && item.number === unreadFrom;
        const quoted = item.replyTo !== undefined ? byNumber.get(item.replyTo) : undefined;
        return (
          <div key={item.key}>
            {showDayDivider ? <FeedDayDivider time={item.time} /> : null}
            {showUnread ? (
              <FeedUnreadDivider count={unreadCount} onMarkRead={onClearUnread} />
            ) : null}
            <FeedItemRow
              flashing={item.number !== undefined && flashingNumber === item.number}
              item={item}
              marked={item.number !== undefined && markedNumber === item.number}
              onJumpToNumber={onMarkCited}
              onSelectAuthor={author => onFilterChange(activeFilter === author ? null : author)}
              quoted={quoted}
              separated={Boolean(
                prev && prev.author !== item.author && !showUnread && !showDayDivider
              )}
            />
          </div>
        );
      })}
    </div>
  );
}

function GoToNewestButton({ newBelow, onClick }: { newBelow: number; onClick: () => void }) {
  return (
    <div className="sticky right-0 bottom-1 left-0 z-20 flex justify-center pt-1">
      <Button
        className="rounded-pill shadow-pop"
        onClick={onClick}
        size="xs"
        type="button"
        variant="primary"
      >
        <ArrowDown aria-hidden="true" className="size-3.5" />
        <span>{newBelow > 0 ? `${newBelow} new · Go to newest` : "Go to newest"}</span>
      </Button>
    </div>
  );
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
  const {
    scrollRef,
    items: feedItems,
    visibleItems,
    earlierCount,
    loadingEarlier,
    earlierError,
    activeFilter,
    setActiveFilter,
    searchQuery,
    setSearchQuery,
    hasActiveFilter,
    clearFilters,
    unreadFrom: feedUnreadFrom,
    unreadCount,
    clearUnread,
    markedNumber,
    flashingNumber,
    markCited,
    clearMark,
    scrolledUp,
    newBelow,
    goToNewest,
    loadEarlier,
    appendNote,
  } = useCatalogFeed({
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

  if (loading) return <FeedLoadingState />;
  if (error) return <FeedErrorState error={error} />;

  const hasVisible = visibleItems.length > 0;

  return (
    <div className="flex min-h-0 flex-1 flex-col" data-slot="catalog-feed-block">
      <FeedToolbar
        activeFilter={activeFilter}
        filters={filters}
        matchLabel={hasActiveFilter ? `${visibleItems.length} of ${feedItems.length}` : null}
        onFilterChange={setActiveFilter}
        onSearchChange={setSearchQuery}
        searchQuery={searchQuery}
      />

      <CitedEntryBanner markedNumber={markedNumber} onClear={clearMark} />

      <div
        className="relative flex min-h-0 flex-1 flex-col overflow-y-auto px-3 pt-2.5 pb-1.5"
        ref={scrollRef}
      >
        <EarlierEntries
          earlierCount={earlierCount}
          earlierError={earlierError}
          loadingEarlier={loadingEarlier}
          onLoadEarlier={loadEarlier}
        />

        {hasVisible ? (
          <FeedEntryList
            activeFilter={activeFilter}
            flashingNumber={flashingNumber}
            items={feedItems}
            markedNumber={markedNumber}
            onClearUnread={clearUnread}
            onFilterChange={setActiveFilter}
            onMarkCited={markCited}
            unreadCount={unreadCount}
            unreadFrom={feedUnreadFrom}
            visibleItems={visibleItems}
          />
        ) : (
          <FeedEmptyState hasItems={feedItems.length > 0} onClearFilters={clearFilters} />
        )}

        {scrolledUp && hasVisible ? (
          <GoToNewestButton newBelow={newBelow} onClick={goToNewest} />
        ) : null}
      </div>

      {composer ? (
        <ComposerBlock
          mentions={composer.mentions}
          onSubmit={appendNote}
          placeholder={composer.placeholder}
        />
      ) : null}
    </div>
  );
}
