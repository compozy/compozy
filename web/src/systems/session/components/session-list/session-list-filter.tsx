import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
/**
 * The session list's Filter control: its own toolbar button after the fold menu, and the applied
 * filters as chips under the search field, where they read as part of what narrows the list.
 * View options keeps order, grouping and computers.
 */
import { ListFilter, MessagesSquare, Search, X } from "@compozy/ui/icons";

import { Button, Empty, Filters, FiltersWithSearch, Icon, cn, type Filter } from "@compozy/ui";

import { isSingular } from "@/lib/plural";

import { useSessionListViewFilter } from "../../hooks/use-session-list-view-filter";
import { activeLabelFilterCount, hasActiveLabelFilters } from "../../lib/session-labels-view-state";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  sessionListFilterChips,
  sessionListFilterCount,
  sessionListFiltersFromChips,
  type SessionListFilterState,
} from "../../lib/session-list-filter";
import { SessionLabelFilterChips } from "../session-labels/session-label-filter";
import {
  sessionListFilterFields,
  type SessionListFilterFieldSources,
} from "./session-list-filter-fields";

export interface SessionListFilterProps extends SessionListFilterFieldSources {
  filters: SessionListFilterState;
  onChange: (filters: SessionListFilterState) => void;
  testIdPrefix: string;
}

function chipsOf(filters: SessionListFilterState): Filter<string>[] {
  return sessionListFilterChips(filters) as Filter<string>[];
}

/** The toolbar trigger: a quiet icon that takes brand ink and a count while filters apply. */
export function SessionListFilterButton({
  filters,
  onChange,
  agents,
  projects,
  labels,
  testIdPrefix,
}: SessionListFilterProps) {
  const locale = useLocale();

  const fields = sessionListFilterFields({ agents, projects, labels }, locale);
  const count =
    sessionListFilterCount(filters) + (labels ? activeLabelFilterCount(labels.view) : 0);
  return (
    <FiltersWithSearch<string>
      allowMultiple={false}
      fields={fields}
      filters={chipsOf(filters)}
      menuPopupClassName="w-60"
      onChange={chips => onChange(sessionListFiltersFromChips(chips))}
      showChips={false}
      size="sm"
      trigger={
        <Button
          aria-label={
            count > 0
              ? isSingular(count, locale)
                ? m.session_sidebar_filters_applied_one({ count }, { locale })
                : m.session_sidebar_filters_applied_other({ count }, { locale })
              : m.session_sidebar_filter({}, { locale })
          }
          className={cn(
            "shrink-0 gap-0.5",
            // An applied filter reads as an active toggle: brand ink, no plate (DESIGN.md §9).
            count > 0 ? "w-auto px-1.5 text-brand-strong hover:text-brand-strong" : undefined
          )}
          data-testid={`${testIdPrefix}-filter-trigger`}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <Icon as={ListFilter} size="sm" />
          {count > 0 ? (
            <span className="text-micro font-medium tabular-nums @max-[225px]/sessions:hidden">
              {count}
            </span>
          ) : null}
        </Button>
      }
    />
  );
}

/**
 * The applied filters under the search field, as small pills, so they read as part of the
 * search, not as a second toolbar. Clear ends the row. Nothing applied renders nothing.
 */
export function SessionListFilterChips({
  filters,
  onChange,
  agents,
  projects,
  labels,
  search,
  testIdPrefix,
}: SessionListFilterProps & {
  /** The active search, for a view without the search field. */
  search?: { text: string; onClear: () => void };
}) {
  const locale = useLocale();

  const baseChips = sessionListFilterChips(filters);
  const hasLabels = labels ? hasActiveLabelFilters(labels.view) : false;
  const text = search?.text.trim() ?? "";
  if (baseChips.length === 0 && !hasLabels && text === "") return null;
  const fields = sessionListFilterFields({ agents, projects, labels }, locale);
  return (
    <div
      className="flex flex-wrap items-center gap-1 px-3 pb-2"
      data-testid={`${testIdPrefix}-filter-chips`}
    >
      {search && text !== "" ? (
        <span
          className="flex min-w-0 max-w-full items-center rounded-pill bg-surface-2"
          data-testid={`${testIdPrefix}-filter-search`}
        >
          <span className="flex min-w-0 items-center gap-1 pl-2 text-micro" title={text}>
            <Icon as={Search} size="sm" />
            <span className="truncate">{text}</span>
          </span>
          <Button
            aria-label={m.session_sidebar_clear_search({}, { locale })}
            onClick={search.onClear}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            <X />
          </Button>
        </span>
      ) : null}
      {baseChips.length > 0 ? (
        <Filters<string>
          allowMultiple={false}
          className="contents"
          fields={fields}
          filters={chipsOf(filters)}
          onChange={chips => onChange(sessionListFiltersFromChips(chips))}
          showMenu={false}
          size="xs"
        />
      ) : null}
      {labels && hasLabels ? (
        <SessionLabelFilterChips
          view={labels.view}
          facets={labels.facets}
          multiSource={labels.multiSource}
          hasLeadingChips={baseChips.length > 0}
          onChange={labels.onChange}
        />
      ) : null}
      <Button
        className="h-(--height-pill-group-segment-sm) px-1.5 text-micro text-subtle"
        data-testid={`${testIdPrefix}-filter-clear`}
        onClick={() => {
          onChange(DEFAULT_SESSION_LIST_FILTERS);
          labels?.onClear();
          search?.onClear();
        }}
        size="xs"
        type="button"
        variant="quiet"
      >
        {m.session_sidebar_clear({}, { locale })}
      </Button>
    </div>
  );
}

/** Nothing matches the Filter, or the text under it: say so, and offer the way back. */
export function SessionListFilterEmpty({
  onClear,
  testIdPrefix,
  title,
}: {
  onClear: () => void;
  testIdPrefix: string;
  /** Names the text that nothing matches. Without a text, the filters are the reason. */
  title?: string;
}) {
  const locale = useLocale();

  return (
    <Empty
      action={
        <Button onClick={onClear} size="sm" type="button" variant="outline">
          {m.session_sidebar_clear_filters({}, { locale })}
        </Button>
      }
      className="px-6 py-10"
      data-testid={`${testIdPrefix}-filter-empty`}
      description={m.session_sidebar_remove_a_filter_or_clear_them_all_to({}, { locale })}
      fill={false}
      icon={MessagesSquare}
      size="compact"
      title={title ?? m.session_sidebar_no_sessions_match_these_filters({}, { locale })}
    />
  );
}

/** The chips row of one session list view, under its search field. */
export function SessionListFilterChipsRow({
  view,
  testIdPrefix,
}: {
  view: Parameters<typeof useSessionListViewFilter>[0];
  testIdPrefix: string;
}) {
  const filter = useSessionListViewFilter(view);
  return <SessionListFilterChips {...filter} testIdPrefix={testIdPrefix} />;
}
