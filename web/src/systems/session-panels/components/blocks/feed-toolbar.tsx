import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  Pill,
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
import {
  AtSign,
  Check,
  CircleCheck,
  Filter,
  OctagonX,
  Search,
  TriangleAlert,
  X,
} from "@compozy/ui/icons";

import { useRef, type ReactNode } from "react";

import type { PanelFeed } from "../../hooks/use-panel-feed";
import { panelScrollEdges } from "../../lib/panel-scroll";
import { PanelMemberAvatar } from "./panel-member-avatar";

const shortcuts = [
  { id: "kind:blocked", icon: TriangleAlert, color: "text-attn" },
  { id: "kind:error", icon: OctagonX, color: "text-destructive" },
  { id: "kind:done", icon: CircleCheck, color: "text-success" },
  { id: "mentions_me", icon: AtSign, color: "text-muted-foreground" },
];

/** Both the visible width and the width of the streamed filter set can change. */
function observeFilterRail(rail: HTMLDivElement | null) {
  if (!rail) return;
  const update = () => {
    const { canScrollLeft: left, canScrollRight: right } = panelScrollEdges(rail);
    const start = left ? "transparent, black 20px" : "black";
    const end = right ? "black calc(100% - 20px), transparent" : "black";
    rail.style.maskImage = left || right ? `linear-gradient(to right, ${start}, ${end})` : "";
  };
  update();
  const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
  observer?.observe(rail);
  if (rail.firstElementChild) observer?.observe(rail.firstElementChild);
  rail.addEventListener("scroll", update, { passive: true });
  return () => {
    observer?.disconnect();
    rail.removeEventListener("scroll", update);
  };
}

function FilterRail({
  children,
  label,
  className,
}: {
  children: ReactNode;
  label: string;
  className: string;
}) {
  return (
    <div
      aria-label={label}
      className="min-w-0 scroll-px-5 overflow-x-auto overscroll-x-contain [scrollbar-width:thin]"
      ref={observeFilterRail}
      role="group"
    >
      <div className={cn("flex w-max items-center", className)}>{children}</div>
    </div>
  );
}

function KindShortcuts({ feed }: { feed: PanelFeed }) {
  const locale = useLocale();

  const { filters } = feed;
  return (
    <FilterRail label={m.panels_filter_by_kind({}, { locale })} className="gap-1 py-1">
      {shortcuts.map(({ id, icon: Icon, color }) => {
        const kind = filters.kinds.find(option => option.id === id);
        if (!kind) return null;
        const active = filters.kind === id;
        return (
          <Button
            key={id}
            aria-pressed={active}
            className="shrink-0 focus-visible:shadow-focus-inset"
            onClick={() => filters.selectKind(active ? null : id)}
            size="xs"
            type="button"
            variant={active ? "secondary" : "quiet"}
          >
            <Icon aria-hidden="true" className={cn("size-3", color)} />
            {kind.label}
          </Button>
        );
      })}
    </FilterRail>
  );
}

function matchLabel(count: number, locale: Locale): string {
  return count === 1
    ? m.panels_1_match({}, { locale })
    : m.panels_value_matches({ value: count.toLocaleString(locale) }, { locale });
}

/** Search narrows the active filters and keeps them within reach. */
function SearchRow({ feed, onClose }: { feed: PanelFeed; onClose: () => void }) {
  const locale = useLocale();

  const { filters } = feed;
  return (
    <div className="flex min-h-11 shrink-0 items-center gap-2 bg-canvas px-4" data-mode="search">
      <SearchInput
        aria-label={m.panels_search({}, { locale })}
        autoFocus
        containerClassName="min-w-0 flex-1"
        data-testid="panel-feed-search"
        onChange={filters.setQuery}
        onKeyDown={event => {
          if (event.key !== "Escape" || event.nativeEvent.isComposing) return;
          event.preventDefault();
          event.stopPropagation();
          onClose();
        }}
        placeholder={m.panels_search_2({}, { locale })}
        value={filters.query}
      />
      {filters.query.trim() !== "" ? (
        <span
          className="shrink-0 text-micro text-subtle tabular-nums"
          data-testid="panel-feed-match-count"
        >
          {matchLabel(feed.matchCount, locale)}
        </span>
      ) : null}
      <Button
        aria-label={m.panels_close_search({}, { locale })}
        onClick={onClose}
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
  const locale = useLocale();

  const { filters } = feed;
  return (
    <FilterRail
      label={m.panels_filter_by_author({}, { locale })}
      className="gap-1.5 px-4 pt-2 pb-1"
    >
      <Pill
        active={filters.member === null && filters.kind === null}
        className="text-fg focus-visible:shadow-focus-inset"
        onClick={filters.selectEveryone}
        render={<button type="button" />}
      >
        {m.panels_everyone({}, { locale })}
      </Pill>
      {filters.members.map(member => {
        const active = filters.member === member.id;
        return (
          <Pill
            active={active}
            className={cn(
              "max-w-40 gap-1.5 ps-1.5 hover:text-fg focus-visible:shadow-focus-inset",
              active ? "text-fg-strong" : "bg-transparent text-muted-foreground"
            )}
            data-testid={`panel-feed-filter-${member.id}`}
            key={member.id}
            onClick={() => filters.selectMember(active ? null : member.id)}
            render={<button type="button" />}
            title={member.label}
          >
            <span aria-hidden="true">
              <PanelMemberAvatar name={member.label.replace(/^@/, "")} size={16} />
            </span>
            <span className="truncate">{member.label}</span>
          </Pill>
        );
      })}
    </FilterRail>
  );
}

function KindMenu({ feed }: { feed: PanelFeed }) {
  const locale = useLocale();

  const { filters } = feed;
  const active = filters.kinds.find(kind => kind.id === filters.kind);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label={
              active
                ? m.panels_filter_label({ label: active.label }, { locale })
                : m.panels_filter_by_kind({}, { locale })
            }
            className={cn(active && "bg-selected text-fg-strong")}
            data-testid="panel-feed-kind-trigger"
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Filter aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-40">
        {[{ id: null, label: m.panels_all_entries({}, { locale }) }, ...filters.kinds].map(
          option => (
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
          )
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Keep authors separate from the event types, which can be combined with any author. */
export function PanelFeedToolbar({ feed }: { feed: PanelFeed }) {
  const locale = useLocale();

  const { filters } = feed;
  const searchButton = useRef<HTMLButtonElement>(null);
  const hasFilters = filters.members.length > 0 || filters.kinds.length > 0;
  if (!hasFilters && !filters.searchable) return null;
  const hasShortcuts = shortcuts.some(shortcut =>
    filters.kinds.some(kind => kind.id === shortcut.id)
  );
  return (
    <div
      className="flex min-w-0 shrink-0 flex-col border-b border-line-soft bg-canvas"
      data-mode="filters"
      data-slot="panel-feed-toolbar"
    >
      {hasShortcuts && filters.members.length ? <MemberChips feed={feed} /> : null}
      <div className="flex min-h-10 items-center gap-1 pe-3">
        {hasShortcuts ? (
          <div className="min-w-0 flex-1 ps-3">
            <KindShortcuts feed={feed} />
          </div>
        ) : filters.members.length ? (
          <MemberChips feed={feed} />
        ) : (
          <div className="min-w-0 flex-1" />
        )}
        <div className="flex shrink-0 items-center gap-1">
          {filters.kinds.length > 0 ? <KindMenu feed={feed} /> : null}
          {filters.searchable ? (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    ref={searchButton}
                    aria-label={m.panels_search({}, { locale })}
                    data-testid="panel-feed-search-open"
                    aria-expanded={filters.searchOpen}
                    onClick={filters.searchOpen ? filters.closeSearch : filters.openSearch}
                    size="icon-sm"
                    type="button"
                    variant="quiet"
                  />
                }
              >
                <Search aria-hidden="true" className="size-3.5" />
              </TooltipTrigger>
              <TooltipContent>{m.panels_search({}, { locale })}</TooltipContent>
            </Tooltip>
          ) : null}
        </div>
      </div>
      {filters.searchable && filters.searchOpen ? (
        <SearchRow
          feed={feed}
          onClose={() => {
            filters.closeSearch();
            searchButton.current?.focus();
          }}
        />
      ) : null}
    </div>
  );
}

/** "Showing @api · Done · 12 entries" with Clear, while a filter is on. */
export function PanelFeedFilterBar({ feed }: { feed: PanelFeed }) {
  const locale = useLocale();

  const { filters } = feed;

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
        {m.panels_showing({}, { locale })}{" "}
        <span className="font-medium text-fg-strong">{shown.join(" · ")}</span>
        {" · "}
        {feed.matchCount === 1
          ? m.panels_1_entry({}, { locale })
          : m.panels_value_entries({ value: feed.matchCount.toLocaleString(locale) }, { locale })}
      </span>
      <Button onClick={filters.clearFilters} size="xs" type="button" variant="quiet">
        {m.panels_clear({}, { locale })}
      </Button>
    </div>
  );
}
