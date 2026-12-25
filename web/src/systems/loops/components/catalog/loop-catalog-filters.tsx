import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { ListFilter } from "@compozy/ui/icons";

import { Button, FiltersWithSearch, type Filter } from "@compozy/ui";

import {
  projectFilterChip,
  projectFilterValuesFromChips,
  type ProjectFilterModel,
} from "@/systems/workspace";

import type { LoopCatalogFilter } from "../../lib/loop-catalog";
import {
  applyLoopFilterChips,
  buildLoopFilterFields,
  loopFiltersToChips,
} from "../../lib/loop-list-filters";

export interface LoopCatalogFiltersProps {
  filter: LoopCatalogFilter;
  categoryOptions: readonly string[];
  onFiltersChange: (next: LoopCatalogFilter) => void;
  /** The shared listing Project filter; its field shows only under All projects. */
  projectFilter?: ProjectFilterModel;
}

/**
 * Loop catalog filter chip bar for composition inside ListingToolbar.Filters.
 * Drives the server-side kind, category and status params, AND-combined with search.
 *
 * The option list is the daemon's full status vocabulary rather than the statuses
 * present on the loaded page, so `canceled` stays selectable on a roster that has
 * none — the answer is the truthful empty state, not a missing option.
 */
function LoopCatalogFilters({
  filter,
  categoryOptions,
  onFiltersChange,
  projectFilter,
}: LoopCatalogFiltersProps) {
  const locale = useLocale();

  const projectField = projectFilter?.field ?? null;
  const projectChip = projectField ? projectFilterChip(projectFilter?.values ?? []) : null;
  const fields = [
    ...buildLoopFilterFields(categoryOptions, filter.category, locale),
    ...(projectField ? [projectField] : []),
  ];
  const chips = [...loopFiltersToChips(filter), ...(projectChip ? [projectChip] : [])];

  const handleFiltersChange = (next: Filter<string>[]) => {
    if (projectField) projectFilter?.setValues(projectFilterValuesFromChips(next));
    applyLoopFilterChips(next, { onFiltersChange });
  };

  return (
    <FiltersWithSearch<string>
      allowMultiple={false}
      fields={fields}
      filters={chips}
      onChange={handleFiltersChange}
      size="sm"
      trigger={
        <Button
          aria-label={m.loops_add_filter({}, { locale })}
          data-testid="loop-catalog-filters-add"
          size="sm"
          type="button"
          variant="ghost"
        >
          <ListFilter aria-hidden="true" />
          {m.loops_filter({}, { locale })}
        </Button>
      }
    />
  );
}

export { LoopCatalogFilters };
