import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { ListFilter } from "@compozy/ui/icons";

import { Button, FiltersWithSearch, type Filter } from "@compozy/ui";

import {
  PROJECT_FILTER_FIELD,
  projectFilterChip,
  projectFilterValuesFromChips,
  type ProjectFilterModel,
} from "@/systems/workspace";

import {
  applyLoopRunFilterChips,
  buildLoopRunFilterFields,
  loopRunFiltersToChips,
  type LoopRunFilterHandlers,
  type LoopRunFilterState,
} from "../../lib/loop-list-filters";

export interface LoopRunsFiltersProps extends LoopRunFilterHandlers {
  origin: LoopRunFilterState["origin"];
  originSession: LoopRunFilterState["originSession"];
  outcome: LoopRunFilterState["outcome"];
  /** The shared listing Project filter; its field shows only under All projects. */
  projectFilter?: ProjectFilterModel;
}

function sameRunFilterState(a: LoopRunFilterState, b: LoopRunFilterState): boolean {
  return a.origin === b.origin && a.originSession === b.originSession && a.outcome === b.outcome;
}

/**
 * Keeps the chip bar truthful when origin and session-id chips coexist: a
 * session id implies the session origin, while explicitly re-picking an origin
 * is an exit from session filtering — the chip the user just touched wins.
 */
function reconcileRunChips(prev: Filter<string>[], next: Filter<string>[]): Filter<string>[] {
  const session = next.find(chip => chip.field === "origin_session");
  const origin = next.find(chip => chip.field === "origin");
  if (!session || !origin || origin.values[0] === "session") return next;
  const prevOriginValue = prev.find(chip => chip.field === "origin")?.values[0];
  if (prevOriginValue !== origin.values[0]) {
    return next.filter(chip => chip.field !== "origin_session");
  }
  return next.map(chip => (chip.field === "origin" ? { ...chip, values: ["session"] } : chip));
}

/**
 * Loop runs filter chip bar for composition inside ListingToolbar.Filters,
 * mirroring the catalog pattern. Origin and session id drive the server query;
 * outcome drives the client-side Active/Past partition.
 *
 * Chips live in local state so a freshly added session-id chip survives while
 * its text is still empty (route state cannot represent that draft); committed
 * filter state is reconciled during render, so URL-driven changes (back or
 * forward, deep links) still reset the bar.
 */
function LoopRunsFilters({
  origin,
  originSession,
  outcome,
  onOriginFilterChange,
  onOutcomeChange,
  projectFilter,
}: LoopRunsFiltersProps) {
  const locale = useLocale();

  const projectField = projectFilter?.field ?? null;
  const projectChip = projectField ? projectFilterChip(projectFilter?.values ?? []) : null;
  const committedFromProps: LoopRunFilterState = { origin, originSession, outcome };
  const [chips, setChips] = useState(() => loopRunFiltersToChips(committedFromProps));
  const [committed, setCommitted] = useState(committedFromProps);
  const [observed, setObserved] = useState(committedFromProps);
  // Local edits render before asynchronous route props catch up. Only an actual
  // prop change can acknowledge that edit or replace it with external navigation.
  if (!sameRunFilterState(observed, committedFromProps)) {
    setObserved(committedFromProps);
    if (!sameRunFilterState(committed, committedFromProps)) {
      setCommitted(committedFromProps);
      setChips(loopRunFiltersToChips(committedFromProps));
    }
  }

  const handleFiltersChange = (next: Filter<string>[]) => {
    if (projectField) projectFilter?.setValues(projectFilterValuesFromChips(next));
    const runChips = next.filter(chip => chip.field !== PROJECT_FILTER_FIELD);
    const effective = reconcileRunChips(chips, runChips);
    setChips(effective);
    setCommitted(applyLoopRunFilterChips(effective, { onOriginFilterChange, onOutcomeChange }));
  };

  return (
    <FiltersWithSearch<string>
      allowMultiple={false}
      fields={[...buildLoopRunFilterFields(locale), ...(projectField ? [projectField] : [])]}
      filters={[...chips, ...(projectChip ? [projectChip] : [])]}
      onChange={handleFiltersChange}
      size="sm"
      trigger={
        <Button
          aria-label={m.loops_add_filter({}, { locale })}
          data-testid="loop-runs-filters-add"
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

export { LoopRunsFilters };
