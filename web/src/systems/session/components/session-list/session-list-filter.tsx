/**
 * The session list's Filter control: its own toolbar button after the fold menu, and the applied
 * filters as chips under the search field, where they read as part of what narrows the list.
 * View options keeps order, grouping and computers.
 */
import { ListFilter, MessagesSquare } from "@compozy/ui/icons";

import { Button, Empty, Filters, FiltersWithSearch, Icon, cn, type Filter } from "@compozy/ui";

import { useSessionListViewFilter } from "../../hooks/use-session-list-view-filter";
import {
  DEFAULT_SESSION_LIST_FILTERS,
  sessionListFilterChips,
  sessionListFilterCount,
  sessionListFiltersFromChips,
  type SessionListFilterState,
} from "../../lib/session-list-filter";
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
  testIdPrefix,
}: SessionListFilterProps) {
  const fields = sessionListFilterFields({ agents, projects });
  const count = sessionListFilterCount(filters);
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
          aria-label={count > 0 ? `Filter, ${count} applied` : "Filter"}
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
  testIdPrefix,
}: SessionListFilterProps) {
  if (sessionListFilterChips(filters).length === 0) return null;
  const fields = sessionListFilterFields({ agents, projects });
  return (
    <div
      className="flex flex-wrap items-center gap-1 px-3 pb-2"
      data-testid={`${testIdPrefix}-filter-chips`}
    >
      <Filters<string>
        allowMultiple={false}
        className="contents"
        fields={fields}
        filters={chipsOf(filters)}
        onChange={chips => onChange(sessionListFiltersFromChips(chips))}
        showMenu={false}
        size="xs"
      />
      <Button
        className="h-(--height-pill-group-segment-sm) px-1.5 text-micro text-subtle"
        data-testid={`${testIdPrefix}-filter-clear`}
        onClick={() => onChange(DEFAULT_SESSION_LIST_FILTERS)}
        size="xs"
        type="button"
        variant="quiet"
      >
        Clear
      </Button>
    </div>
  );
}

/** Nothing matches the Filter: say so, and offer the way back to every session. */
export function SessionListFilterEmpty({
  onClear,
  testIdPrefix,
}: {
  onClear: () => void;
  testIdPrefix: string;
}) {
  return (
    <Empty
      action={
        <Button onClick={onClear} size="sm" type="button" variant="outline">
          Clear filters
        </Button>
      }
      className="px-6 py-10"
      data-testid={`${testIdPrefix}-filter-empty`}
      description="Remove a filter, or clear them all to see every session."
      fill={false}
      icon={MessagesSquare}
      size="compact"
      title="No sessions match these filters"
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
