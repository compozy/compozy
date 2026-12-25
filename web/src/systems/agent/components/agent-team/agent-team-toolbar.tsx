import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { ListFilter } from "@compozy/ui/icons";
import type { RefObject } from "react";

import {
  Button,
  Eyebrow,
  Filters,
  FiltersWithSearch,
  ListingToolbar,
  PillGroup,
  type Filter,
  type FilterFieldsConfig,
  type ListingViewMode,
} from "@compozy/ui";

import type { AgentTeamFocus } from "../../lib/agent-team";

export interface AgentTeamToolbarProps {
  draftQuery: string;
  searchInputRef: RefObject<HTMLInputElement | null>;
  fields: FilterFieldsConfig<string>;
  chips: Filter<string>[];
  focus: AgentTeamFocus;
  focusItems: readonly { value: AgentTeamFocus; label: string; badge?: number }[];
  view: ListingViewMode;
  showFacets: boolean;
  /** All profiles: definitions resolve for one profile, so the toolbar names it. */
  definitionsFor?: string | null;
  onDraftQueryChange: (next: string) => void;
  onChipsChange: (next: Filter<string>[]) => void;
  onFocusChange: (next: AgentTeamFocus) => void;
  onViewChange: (next: ListingViewMode) => void;
}

export function AgentTeamToolbar({
  draftQuery,
  searchInputRef,
  fields,
  chips,
  focus,
  focusItems,
  view,
  showFacets,
  definitionsFor,
  onDraftQueryChange,
  onChipsChange,
  onFocusChange,
  onViewChange,
}: AgentTeamToolbarProps) {
  const locale = useLocale();

  return (
    <ListingToolbar
      className="w-full min-w-0 gap-x-2 gap-y-1.5"
      data-testid="agent-fleet-toolbar"
      data-wrap="true"
    >
      <ListingToolbar.Leading className="min-w-0 basis-56 flex-wrap gap-1.5">
        <ListingToolbar.Search
          ref={searchInputRef}
          aria-label={m.agent_search_agents_10({}, { locale })}
          containerClassName="max-w-56 grow basis-(--min-width-search-input-floor)"
          data-testid="agent-fleet-search"
          onChange={onDraftQueryChange}
          placeholder={m.agent_search_agents_10({}, { locale })}
          value={draftQuery}
        />
        {showFacets ? (
          <ListingToolbar.Filters>
            <FiltersWithSearch<string>
              allowMultiple={false}
              data-testid="agent-fleet-filters"
              fields={fields}
              filters={chips}
              onChange={onChipsChange}
              showChips={false}
              size="sm"
              trigger={
                <Button
                  aria-label={m.agent_add_filter({}, { locale })}
                  data-testid="agent-fleet-filters-add"
                  size="sm"
                  type="button"
                  variant="quiet"
                >
                  <ListFilter aria-hidden="true" />
                  {m.agent_filter({}, { locale })}
                </Button>
              }
            />
          </ListingToolbar.Filters>
        ) : null}
      </ListingToolbar.Leading>
      {definitionsFor ? (
        <Eyebrow
          className="min-w-0 max-w-full wrap-anywhere text-muted-foreground"
          data-testid="agent-fleet-definitions-for"
        >
          {m.agent_definitions_for({}, { locale })}
          {definitionsFor}
        </Eyebrow>
      ) : null}
      <ListingToolbar.Trailing className="max-w-full justify-between @max-md/listing-toolbar:has-[>:nth-child(2)]:w-full">
        {focusItems.length > 1 ? (
          <PillGroup
            aria-label={m.agent_agent_status({}, { locale })}
            className="min-w-0 flex-wrap"
            items={focusItems}
            onChange={onFocusChange}
            size="sm"
            value={focus}
          />
        ) : null}
        <ListingToolbar.ViewToggle className="shrink-0" onChange={onViewChange} value={view} />
      </ListingToolbar.Trailing>
      {showFacets && chips.length > 0 ? (
        <ListingToolbar.Filters className="min-w-0 basis-full flex-wrap gap-1.5 [&_[data-slot=button-group]]:max-w-full">
          <Filters<string>
            allowMultiple={false}
            className="contents [&_button:has(>div)]:h-auto [&_button:has(>div)]:shrink [&_button:has(>div)]:wrap-anywhere [&_button:has(>div)]:whitespace-normal"
            fields={fields}
            filters={chips}
            onChange={onChipsChange}
            showMenu={false}
            size="sm"
          />
        </ListingToolbar.Filters>
      ) : null}
    </ListingToolbar>
  );
}
