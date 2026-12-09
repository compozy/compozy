import { Pill, SearchInput } from "@compozy/ui";

import type { PanelFeed } from "../../hooks/use-panel-feed";

/**
 * The single filter row of a feed: the program's filters as toggle chips, the search field and,
 * while a filter or a search is on, the number of matches the program counted (US-021 AC-3).
 */
export function PanelFeedToolbar({ feed }: { feed: PanelFeed }) {
  if (feed.filters.length === 0 && !feed.searchable) return null;
  return (
    <div
      className="flex h-10 shrink-0 items-center gap-1.5 border-b border-line"
      data-slot="panel-feed-toolbar"
    >
      <div
        aria-label="Filters"
        className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto [mask-image:linear-gradient(to_right,#000_calc(100%-20px),transparent)] pr-5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        role="group"
      >
        {feed.filters.map(filter => {
          const active = feed.activeFilter === filter.id;
          return (
            <Pill
              active={active}
              className="shrink-0 cursor-pointer"
              data-testid={`panel-feed-filter-${filter.id}`}
              key={filter.id}
              render={
                <button
                  onClick={() => feed.selectFilter(active ? null : filter.id)}
                  type="button"
                />
              }
              size="xs"
              tone="neutral"
            >
              {filter.label}
            </Pill>
          );
        })}
      </div>
      {feed.searchable ? (
        <SearchInput
          aria-label="Search"
          containerClassName="w-36 shrink-0"
          data-testid="panel-feed-search"
          onChange={feed.setQuery}
          placeholder="Search…"
          value={feed.query}
        />
      ) : null}
      {feed.filtering ? (
        <span
          className="shrink-0 text-micro text-subtle tabular-nums"
          data-testid="panel-feed-match-count"
        >
          {feed.matchCount === 1 ? "1 match" : `${feed.matchCount.toLocaleString()} matches`}
        </span>
      ) : null}
    </div>
  );
}
