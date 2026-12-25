/** Search, filters and the total. Each active filter is a chip that removes on its own. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ListFilter } from "@compozy/ui/icons";
import type { RefObject } from "react";

import {
  Button,
  Filters,
  FiltersWithSearch,
  ListingToolbar,
  Pill,
  type FilterFieldsConfig,
} from "@compozy/ui";

import type { CaseListModel } from "../hooks/use-case-list";
import { plural } from "../lib/format";
import { caseFilterChips } from "../lib/list-filters";

export function ListToolbar({
  model,
  fields,
  searchRef,
}: {
  model: CaseListModel;
  fields: FilterFieldsConfig<string>;
  searchRef: RefObject<HTMLInputElement | null>;
}) {
  const locale = useLocale();
  const filters = caseFilterChips(model.search);
  const active = filters.length;
  const search = m.cases_search({}, { locale });
  return (
    <ListingToolbar className="w-full min-w-0 gap-x-2 gap-y-2">
      <ListingToolbar.Leading className="min-w-0 basis-56 gap-1.5">
        <ListingToolbar.Search
          aria-label={search}
          containerClassName="max-w-80 min-w-0 grow"
          onChange={model.setText}
          placeholder={search}
          ref={searchRef}
          value={model.text}
        />
        <ListingToolbar.Filters>
          <FiltersWithSearch<string>
            allowMultiple={false}
            fields={fields}
            filters={filters}
            onChange={model.setFilters}
            showChips={false}
            size="sm"
            trigger={
              <Button
                aria-label={
                  active > 0
                    ? plural(active, m.cases_filters_count_one, m.cases_filters_count_other, locale)
                    : m.cases_filter({}, { locale })
                }
                size="sm"
                type="button"
                variant="quiet"
              >
                <ListFilter aria-hidden="true" />
                <span className="@max-md/listing-toolbar:sr-only">
                  {m.cases_filter({}, { locale })}
                </span>
                <Pill.Count count={active} />
              </Button>
            }
          />
        </ListingToolbar.Filters>
      </ListingToolbar.Leading>
      <ListingToolbar.Trailing className="ml-auto gap-2">
        <span className="text-xs text-muted-foreground tabular-nums" role="status">
          {model.total === null
            ? null
            : plural(model.total, m.cases_list_total_one, m.cases_list_total_other, locale)}
        </span>
      </ListingToolbar.Trailing>
      {active > 0 ? (
        <ListingToolbar.Filters className="min-w-0 basis-full flex-wrap gap-1.5">
          <Filters<string>
            allowMultiple={false}
            className="contents"
            fields={fields}
            filters={filters}
            onChange={model.setFilters}
            showMenu={false}
            size="sm"
          />
          <Button onClick={model.clear} size="sm" type="button" variant="quiet">
            {m.cases_clear_filters({}, { locale })}
          </Button>
        </ListingToolbar.Filters>
      ) : null}
    </ListingToolbar>
  );
}
