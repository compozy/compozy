import {
  AgentAvatar,
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  SearchInput,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Check, Filter, Search, X } from "@compozy/ui/icons";

import type { PanelFeed } from "../../hooks/use-panel-feed";

const CHIP =
  "inline-flex h-6 shrink-0 items-center rounded-pill border text-micro font-medium outline-none transition-colors focus-visible:shadow-focus-inset";
const CHIP_ON = "border-line-strong bg-selected text-fg-strong";

function matchLabel(count: number): string {
  return count === 1 ? "1 match" : `${count.toLocaleString()} matches`;
}

/** Search replaces the filter row in place: the field, the match count and Close. */
function SearchRow({ feed }: { feed: PanelFeed }) {
  const { filters } = feed;
  return (
    <div
      className="flex h-10 shrink-0 items-center gap-2 border-b border-line bg-canvas px-3"
      data-mode="search"
      data-slot="panel-feed-toolbar"
    >
      <SearchInput
        aria-label="Search"
        autoFocus
        containerClassName="min-w-0 flex-1"
        data-testid="panel-feed-search"
        onChange={filters.setQuery}
        placeholder="Search…"
        value={filters.query}
      />
      {filters.query.trim() !== "" ? (
        <span
          className="shrink-0 text-micro text-subtle tabular-nums"
          data-testid="panel-feed-match-count"
        >
          {matchLabel(feed.matchCount)}
        </span>
      ) : null}
      <Button
        aria-label="Close search"
        onClick={filters.closeSearch}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" className="size-3.5" />
      </Button>
    </div>
  );
}

function MemberChips({ feed }: { feed: PanelFeed }) {
  const { filters } = feed;
  const everyone = filters.member === null && filters.kind === null;
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto overscroll-x-contain [mask-image:linear-gradient(to_right,black_0,black_calc(100%-20px),transparent)] pr-5 focus-within:[mask-image:none] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      <button
        aria-pressed={everyone}
        className={cn(
          CHIP,
          "px-2",
          everyone ? CHIP_ON : "border-transparent bg-surface-2 text-muted-foreground hover:text-fg"
        )}
        onClick={filters.selectEveryone}
        type="button"
      >
        Everyone
      </button>
      {filters.members.map(member => {
        const active = filters.member === member.id;
        return (
          <button
            aria-pressed={active}
            className={cn(
              CHIP,
              "max-w-40 gap-1.5 px-1.5 pr-2",
              active
                ? CHIP_ON
                : "border-transparent bg-surface-2/80 text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            data-testid={`panel-feed-filter-${member.id}`}
            key={member.id}
            onClick={() => filters.selectMember(active ? null : member.id)}
            title={member.label}
            type="button"
          >
            <AgentAvatar
              appearance={{ avatar: "generated", seed: member.label.replace(/^@/, "") }}
              label={member.label}
              quietIdle
              size={16}
              state="idle"
            />
            <span className="truncate">{member.label}</span>
            {active ? (
              <span className="shrink-0 text-subtle tabular-nums">{feed.matchCount}</span>
            ) : null}
          </button>
        );
      })}
    </div>
  );
}

function KindMenu({ feed }: { feed: PanelFeed }) {
  const { filters } = feed;
  const active = filters.kinds.find(kind => kind.id === filters.kind);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={active ? `Filter: ${active.label}` : "Filter by kind"}
            className={cn(active && "bg-selected text-fg-strong")}
            data-testid="panel-feed-kind-trigger"
            size={active ? "xs" : "icon-xs"}
            type="button"
            variant="quiet"
          />
        }
      >
        <Filter aria-hidden="true" className="size-3.5" />
        {active ? (
          <span className="inline-flex items-center gap-1">
            <span>{active.label}</span>
            <span className="text-subtle tabular-nums">{feed.matchCount}</span>
          </span>
        ) : null}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-40">
        {[{ id: null, label: "All entries" }, ...filters.kinds].map(option => (
          <DropdownMenuItem
            data-testid={`panel-feed-kind-${option.id ?? "all"}`}
            key={option.id ?? "all"}
            onClick={() => filters.selectKind(option.id)}
          >
            <span className="flex-1">{option.label}</span>
            {filters.kind === option.id ? (
              <Check aria-hidden="true" className="size-3.5 text-fg-strong" />
            ) : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * The single 40 px filter row of a feed (`swarm-07-messages`): "Everyone" and one avatar chip per
 * member filter, the kind menu and the search button. Search replaces the row in place.
 */
export function PanelFeedToolbar({ feed }: { feed: PanelFeed }) {
  const { filters } = feed;
  const hasFilters = filters.members.length > 0 || filters.kinds.length > 0;
  if (!hasFilters && !filters.searchable) return null;
  if (filters.searchable && filters.searchOpen) return <SearchRow feed={feed} />;
  return (
    <div
      className="flex h-10 shrink-0 items-center gap-2 border-b border-line bg-canvas px-3"
      data-mode="filters"
      data-slot="panel-feed-toolbar"
    >
      {hasFilters ? <MemberChips feed={feed} /> : <div className="min-w-0 flex-1" />}
      <div className="flex shrink-0 items-center gap-1">
        {filters.kinds.length > 0 ? <KindMenu feed={feed} /> : null}
        {filters.searchable ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-label="Search"
                  data-testid="panel-feed-search-open"
                  onClick={filters.openSearch}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <Search aria-hidden="true" className="size-3.5" />
            </TooltipTrigger>
            <TooltipContent>Search</TooltipContent>
          </Tooltip>
        ) : null}
      </div>
    </div>
  );
}

/** "Showing @api · Done · 12 entries" with Clear, while a filter is on and search is closed. */
export function PanelFeedFilterBar({ feed }: { feed: PanelFeed }) {
  const { filters } = feed;
  if (filters.searchOpen) return null;
  const parts = [
    filters.members.find(member => member.id === filters.member)?.label,
    filters.kinds.find(kind => kind.id === filters.kind)?.label,
  ].filter((part): part is string => part !== undefined);
  if (parts.length === 0) return null;
  const shown = parts.map((part, index) =>
    index === 0 && filters.member !== null ? `@${part.replace(/^@/, "")}` : part
  );
  return (
    <div
      className="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-surface-2/60 px-3 py-1 text-micro text-muted-foreground"
      data-testid="panel-feed-filter-bar"
    >
      <span className="truncate tabular-nums">
        Showing <span className="font-medium text-fg-strong">{shown.join(" · ")}</span>
        {" · "}
        {feed.matchCount === 1 ? "1 entry" : `${feed.matchCount.toLocaleString()} entries`}
      </span>
      <Button onClick={filters.clearFilters} size="xs" type="button" variant="quiet">
        Clear
      </Button>
    </div>
  );
}
