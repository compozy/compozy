import type { FilterOption } from "@compozy/ui";
import { TriangleAlert } from "@compozy/ui/icons";

import { SESSION_SEARCH_DATE_FIELD } from "../../lib/session-search-query";
import type { SessionSearchQueryFilter } from "../../types";
import { SessionListFilterChipValues } from "../session-list/session-list-filter-values";

/** The values of a chip. The ones that the search could not apply have a warning mark. */
export function SessionSearchFilterChipValues({
  field,
  options,
  statuses,
  values,
}: {
  field: string;
  options: readonly FilterOption<string>[];
  statuses: readonly SessionSearchQueryFilter[];
  values: readonly string[];
}) {
  const shown = new Set(values);
  const refused = statuses.some(({ key, value, status }) => {
    if (status === "applied") return false;
    return field === SESSION_SEARCH_DATE_FIELD
      ? shown.has(`${key}:${value}`)
      : key === field && shown.has(value);
  });
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      {refused ? (
        <TriangleAlert
          aria-hidden="true"
          className="size-3.5 shrink-0 text-warning"
          data-slot="session-search-filter-warning"
        />
      ) : null}
      <SessionListFilterChipValues options={options} values={values} />
    </span>
  );
}
