import * as m from "@compozy/i18n/messages/session_list";
import * as sidebar from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Button, Filters, FiltersWithSearch, Icon } from "@compozy/ui";
import { ListFilter } from "@compozy/ui/icons";
import type { KeyboardEvent, ReactNode } from "react";

import type { SessionSearchChip } from "../../lib/session-search-query";
import {
  sessionSearchFilterFields,
  type SessionSearchFilterSources,
} from "./session-search-filter-fields";

export interface SessionSearchFilterProps extends SessionSearchFilterSources {
  readonly chips: readonly SessionSearchChip[];
  readonly onChange: (chips: SessionSearchChip[]) => void;
}

/** The list around the filters also reads the keyboard. Only `Escape` is for it here. */
function keepKeys(event: KeyboardEvent) {
  if (event.key !== "Escape") event.stopPropagation();
}

function FilterControls({ children, className }: { children: ReactNode; className: string }) {
  const locale = useLocale();
  return (
    <div
      aria-label={m.session_list_search_filters({}, { locale })}
      className={className}
      onKeyDown={keepKeys}
      role="group"
    >
      {children}
    </div>
  );
}

/** The menu of the filters, with the button of the session list. */
export function SessionSearchFilterButton({
  chips,
  onChange,
  ...sources
}: SessionSearchFilterProps) {
  const locale = useLocale();
  return (
    <FilterControls className="shrink-0">
      <FiltersWithSearch<string>
        allowMultiple={false}
        fields={sessionSearchFilterFields(sources, locale)}
        filters={[...chips]}
        menuPopupClassName="w-60"
        onChange={onChange}
        showChips={false}
        size="sm"
        trigger={
          <Button
            className="gap-1.5 text-fg-2"
            data-testid="session-search-filter-trigger"
            size="sm"
            type="button"
            variant="quiet"
          >
            <Icon as={ListFilter} size="sm" />
            {sidebar.session_sidebar_filter({}, { locale })}
          </Button>
        }
      />
    </FilterControls>
  );
}

/** The filters of the search, each one as a chip. Nothing without a filter. */
export function SessionSearchFilterChips({
  chips,
  onChange,
  ...sources
}: SessionSearchFilterProps) {
  const locale = useLocale();
  if (chips.length === 0) return null;
  return (
    <FilterControls className="flex flex-wrap items-center gap-2 px-5 pb-4">
      <Filters<string>
        allowMultiple={false}
        className="contents"
        fields={sessionSearchFilterFields(sources, locale)}
        filters={[...chips]}
        onChange={onChange}
        showMenu={false}
        size="sm"
      />
      <Button
        className="text-subtle"
        data-testid="session-search-filter-clear"
        onClick={() => onChange([])}
        size="sm"
        type="button"
        variant="quiet"
      >
        {sidebar.session_sidebar_clear({}, { locale })}
      </Button>
    </FilterControls>
  );
}
