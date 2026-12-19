import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, Empty, Separator, Spinner, VirtualList } from "@compozy/ui";
import { ArrowDown, ChevronUp, MessageSquare, RotateCcw, SearchX, X } from "@compozy/ui/icons";

import { usePanelFeed, type PanelFeed } from "../../hooks/use-panel-feed";
import { usePanelCitationTrace } from "../../hooks/use-panel-citation-trace";
import { FeedCitationTrace } from "./feed-citation-trace";
import type { FeedRow } from "../../lib/panel-feed";
import type { PanelBlock } from "../../types";
import { PanelFeedItemRow } from "./feed-item-row";
import { FeedPositionRail } from "./feed-position-rail";
import { PanelFeedFilterBar, PanelFeedToolbar } from "./feed-toolbar";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

function DayDivider({ label }: { label: string }) {
  return <Separator className="my-1.5 gap-2.5 py-0.5" label={label} lineClassName="bg-line-soft" />;
}

/** The unread divider; "Mark read" sits after the rule so the separator holds no control. */
function UnreadDivider({ count, onMarkRead }: { count: number; onMarkRead: () => void }) {
  const locale = useLocale();

  return (
    <div
      className="mt-2 mb-1.5 flex items-center gap-2 py-0.5"
      data-testid="panel-feed-unread-divider"
    >
      <Separator
        className="min-w-0 flex-1 gap-2"
        label={m.panels_new_entries_count_unread({ count }, { locale })}
        labelClassName="text-brand-strong tabular-nums"
        lineClassName="bg-brand-strong/50"
      />
      <button
        className="shrink-0 rounded-xs px-1 text-micro text-subtle outline-none hover:text-fg focus-visible:shadow-focus-ring"
        onClick={onMarkRead}
        type="button"
      >
        {m.panels_mark_read({}, { locale })}
      </button>
    </div>
  );
}

/** "Load earlier" above the first row: a button, a spinner while the range is out, or Retry. */
function EarlierControl({ feed }: { feed: PanelFeed }) {
  const locale = useLocale();

  if (!feed.hasEarlier) return null;
  if (feed.earlierStatus === "loading") {
    return (
      <div
        aria-busy="true"
        className="mb-2 flex items-center justify-center gap-2 rounded-md border border-line-soft bg-canvas-soft py-2 text-micro text-muted-foreground"
        data-testid="panel-feed-loading-earlier"
      >
        <Spinner className="size-3" />
        <span>{m.panels_loading_earlier_entries({}, { locale })}</span>
      </div>
    );
  }
  if (feed.earlierStatus === "failed") {
    return (
      <div
        className="mb-2 flex items-center justify-between gap-2 border-b border-line py-1.5 text-micro text-destructive"
        role="alert"
      >
        <span>{m.panels_couldnt_load_earlier_entries({}, { locale })}</span>
        <Button onClick={feed.loadEarlier} size="xs" type="button" variant="secondary">
          <RotateCcw aria-hidden="true" className="size-3" />
          {m.panels_retry({}, { locale })}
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
          ? m.panels_load_earlier_value_earlier(
              { value: feed.earlierCount.toLocaleString(locale) },
              { locale }
            )
          : m.panels_load_earlier({}, { locale })}
      </Button>
    </div>
  );
}

function MarkedBand({ feed }: { feed: PanelFeed }) {
  const locale = useLocale();

  if (feed.markedNumber === null) return null;
  return (
    <div
      className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2 px-3 py-1 text-micro text-muted-foreground"
      data-testid="panel-feed-marked"
    >
      <span>
        {m.panels_cited_entry({}, { locale })}{" "}
        <span className="font-mono font-medium text-fg-strong">#{feed.markedNumber}</span>
      </span>
      <Button
        aria-label={m.panels_clear_highlight({}, { locale })}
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

function FeedEmpty({ feed, block }: { feed: PanelFeed; block: PanelBlock }) {
  const locale = useLocale();

  if (feed.filters.filtering) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center py-8">
        <Empty
          action={
            <Button onClick={feed.filters.clearFilters} size="sm" type="button" variant="secondary">
              {m.panels_clear_filters({}, { locale })}
            </Button>
          }
          data-testid="panel-feed-no-match"
          description={m.panels_try_a_different_filter_or_search_word({}, { locale })}
          icon={SearchX}
          size="compact"
          title={m.panels_nothing_matches({}, { locale })}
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
        title={block.text ?? m.panels_no_entries_yet({}, { locale })}
        description={block.hint}
      />
    </div>
  );
}

/**
 * `feed` (US-021, US-029 AC-3): a virtual window over the program's items, oldest to newest.
 * Earlier ranges load on demand, the unread divider marks the first unread item, long bodies
 * clamp, a citation jumps to its item, flashes it and marks it, and new items never move a
 * reader who scrolled up; "Go to newest" brings them back. The feed runs edge to edge across the
 * panel body, as in `swarm-07-messages`; only its own container cancels the body padding.
 */
export function FeedBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const host = usePanelBlockHost();
  const citation = host.feedCitation?.block === block.id ? host.feedCitation?.number : undefined;
  const feed = usePanelFeed(block, host.sendEvent, citation);
  const { list, rows } = feed;
  const trace = usePanelCitationTrace(block);
  // In a work panel only the controls and a small reading area set the minimum.
  // Size containment keeps the virtual spacer out of that intrinsic measurement.
  return (
    <div
      className="relative -mx-4 flex min-h-72 min-w-0 flex-1 flex-col first:-mt-3 last:-mb-3 [[data-panel-layout=feed]>&]:min-h-auto [[data-panel-layout=feed]>&_[data-slot=panel-feed-scroll]]:min-h-24 [[data-panel-layout=feed]>&_[data-slot=panel-feed-scroll]]:[contain:size]"
      data-slot="panel-feed-block"
    >
      <section
        ref={trace.feedRef}
        aria-label={trace.enabled ? m.panels_swarm_messages({}, { locale }) : undefined}
        className="flex min-h-0 flex-1 flex-col focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
        inert={trace.origin !== null}
        tabIndex={trace.enabled ? -1 : undefined}
      >
        <PanelFeedToolbar feed={feed} />
        <PanelFeedFilterBar feed={feed} />
        <MarkedBand feed={feed} />
        {rows.length === 0 ? (
          <FeedEmpty block={block} feed={feed} />
        ) : (
          <div className="relative flex min-h-0 flex-1" data-slot="panel-feed-scroll">
            <VirtualList
              aria-label={m.panels_feed({}, { locale })}
              className="min-w-0 flex-1 px-3 py-2"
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
                    flashing={row.number !== null && row.number === feed.flashingNumber}
                    highlight={feed.filters.query}
                    marked={row.number !== null && row.number === feed.markedNumber}
                    onCite={feed.jumpTo}
                    onTrace={trace.actionFor(row.number)}
                    onFlashEnd={feed.endFlash}
                    onName={feed.filters.selectName}
                    row={row}
                    separated={separatedFrom(rows[index - 1], row)}
                  />
                </>
              )}
            />
            {block.rail ? (
              <FeedPositionRail
                activeKey={list.activeKey}
                markedNumber={feed.markedNumber}
                onJump={feed.jumpTo}
                rows={rows}
                visibleKeys={list.visibleKeys}
              />
            ) : null}
            {feed.showNewest ? (
              <div className="pointer-events-none absolute right-6 bottom-3 left-3 z-20 flex justify-center">
                <Button
                  aria-label={
                    block.label ||
                    m.panels_go_to_newest_new_below_count_new(
                      { new_below_count: list.newBelowCount },
                      { locale }
                    )
                  }
                  className="pointer-events-auto rounded-pill shadow-pop"
                  data-testid="panel-feed-go-newest"
                  onClick={feed.goToNewest}
                  size="xs"
                  type="button"
                  variant="primary"
                >
                  <ArrowDown aria-hidden="true" className="size-3.5" />
                  <span className="tabular-nums">
                    {block.label ||
                      m.panels_new_below_count_new(
                        { new_below_count: list.newBelowCount },
                        { locale }
                      )}
                  </span>
                </Button>
              </div>
            ) : null}
          </div>
        )}
      </section>
      {trace.origin !== null ? (
        <FeedCitationTrace
          origin={trace.origin}
          entries={trace.entries}
          onClose={trace.close}
          onJump={feed.jumpTo}
        />
      ) : null}
    </div>
  );
}
