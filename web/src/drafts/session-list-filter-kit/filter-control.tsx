/**
 * The Filter control: its own toolbar button after the fold menu, and the active filters as chips
 * under the search field, where they read as part of what narrows the list. View options keeps
 * order, grouping and computers.
 */
import { ListFilter } from "@compozy/ui/icons";

import { Button, Filters, FiltersWithSearch, Icon, cn, type Filter } from "@compozy/ui";

import { activeCount, sessionFilterFields } from "./filter-model";

export interface SessionFilterProps {
  filters: Filter<string>[];
  onChange: (next: Filter<string>[]) => void;
  /** The list spans projects (All projects), so Project is a facet. */
  projects: boolean;
}

/** The toolbar trigger: a quiet icon that takes brand ink and a count while filters apply. */
export function SessionFilterButton({ filters, onChange, projects }: SessionFilterProps) {
  const count = activeCount(filters);
  return (
    <FiltersWithSearch<string>
      allowMultiple={false}
      fields={sessionFilterFields({ projects })}
      filters={filters}
      menuPopupClassName="w-60"
      onChange={onChange}
      showChips={false}
      size="sm"
      trigger={
        <Button
          aria-label={count > 0 ? `Filter, ${count} applied` : "Filter"}
          className={cn(
            "shrink-0 gap-0.5",
            count > 0 ? "w-auto px-1.5 text-brand-strong hover:text-brand-strong" : undefined
          )}
          data-testid="draft-rail-filter-trigger"
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <Icon as={ListFilter} size="sm" />
          {count > 0 ? <span className="text-micro font-medium tabular-nums">{count}</span> : null}
        </Button>
      }
    />
  );
}

/**
 * The applied filters under the search field, as small pills (the PillGroup sm geometry), so they
 * read as part of the search, not as a second toolbar. Clear ends the row; the group head
 * already counts what matches. Empty renders nothing.
 */
export function SessionFilterChips({ filters, onChange, projects }: SessionFilterProps) {
  if (activeCount(filters) === 0) return null;
  return (
    <div
      className="flex flex-wrap items-center gap-1 px-3 pb-2"
      data-testid="draft-rail-filter-chips"
    >
      <Filters<string>
        className="contents"
        fields={sessionFilterFields({ projects })}
        filters={filters}
        onChange={onChange}
        showMenu={false}
        size="xs"
      />
      <Button
        className="h-(--height-pill-group-segment-sm) px-1.5 text-micro text-subtle"
        data-testid="draft-rail-filter-clear"
        onClick={() => onChange([])}
        size="xs"
        type="button"
        variant="quiet"
      >
        Clear
      </Button>
    </div>
  );
}
