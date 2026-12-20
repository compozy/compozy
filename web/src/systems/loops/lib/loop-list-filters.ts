import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { Filter, FilterFieldsConfig } from "@compozy/ui";

import { LOOP_RUN_STATUSES } from "@/generated/loop-enums";

import type { LoopRunStatus } from "../types";
import type { LoopCatalogFilter } from "./loop-catalog";
import { isLoopRunStatus, loopStatusLabel } from "./loop-formatters";
import type { LoopOutcomeValue } from "./loop-runs-view";
import { parseLoopCategoryFilter, parseLoopKindFilter } from "./loops-route-search";

export interface LoopStatusFilterOption {
  value: LoopRunStatus;
  label: string;
}

export interface LoopFilterHandlers {
  onFiltersChange: (next: LoopCatalogFilter) => void;
}

/**
 * Every status the daemon can report for a Loop's latest run, in contract order.
 *
 * Sourced from the generated enum rather than from the catalog facets: a status the
 * current page happens not to contain is still a legal `?status=` value, so filtering
 * for `canceled` on a roster with no canceled run must reach the truthful empty state
 * instead of the option silently disappearing.
 */
export function loopStatusFilterOptions(locale = getLocale()): LoopStatusFilterOption[] {
  return LOOP_RUN_STATUSES.map(value => ({ value, label: loopStatusLabel(value, locale) }));
}

/** Server-faceted categories and the full kind/status vocabularies. */
export function buildLoopFilterFields(
  categories: readonly string[],
  selectedCategory: string | null,
  locale = getLocale()
): FilterFieldsConfig<string> {
  const categoryOptions = [
    ...new Set([...categories, ...(selectedCategory ? [selectedCategory] : [])]),
  ].sort();
  return [
    {
      key: "kind",
      label: m.loops_kind({}, { locale }),
      type: "select",
      options: [
        { value: "read-only", label: m.loops_built_in({}, { locale }) },
        { value: "workspace", label: m.loops_custom({}, { locale }) },
      ],
    },
    {
      key: "category",
      label: m.loops_category({}, { locale }),
      type: "select",
      options: categoryOptions.map(value => ({ value, label: value })),
    },
    {
      key: "status",
      label: m.loops_status({}, { locale }),
      type: "select",
      options: loopStatusFilterOptions(locale),
    },
  ];
}

export function loopFiltersToChips(state: LoopCatalogFilter): Filter<string>[] {
  const chips: Filter<string>[] = [];
  if (state.kind !== "all") {
    chips.push({ id: "loop-filter-kind", field: "kind", operator: "is", values: [state.kind] });
  }
  if (state.category) {
    chips.push({
      id: "loop-filter-category",
      field: "category",
      operator: "is",
      values: [state.category],
    });
  }
  if (state.status) {
    chips.push({
      id: "loop-filter-status",
      field: "status",
      operator: "is",
      values: [state.status],
    });
  }
  return chips;
}

export function applyLoopFilterChips(chips: Filter<string>[], handlers: LoopFilterHandlers): void {
  const kind = chips.find(chip => chip.field === "kind")?.values[0];
  const category = chips.find(chip => chip.field === "category")?.values[0];
  const status = chips.find(chip => chip.field === "status")?.values[0];
  handlers.onFiltersChange({
    kind: parseLoopKindFilter(kind) ?? "all",
    category: parseLoopCategoryFilter(category) ?? null,
    status: isLoopRunStatus(status) ? status : null,
  });
}

export type LoopRunOriginFilter = "catalog" | "session";

export interface LoopRunFilterState {
  origin?: LoopRunOriginFilter;
  originSession?: string;
  outcome: LoopOutcomeValue;
}

export interface LoopRunFilterHandlers {
  onOriginFilterChange: (next: { origin?: LoopRunOriginFilter; originSession?: string }) => void;
  onOutcomeChange: (next: LoopOutcomeValue) => void;
}

function isLoopRunOriginFilter(value: unknown): value is LoopRunOriginFilter {
  return value === "catalog" || value === "session";
}

/**
 * Runs-roster chip-bar fields: origin (server query), session id (server query),
 * and outcome (client partition filter). The outcome select carries the full
 * generated status vocabulary and no counts — filtering for a status the loaded
 * window lacks must reach the truthful empty state, never a hidden option (SD-007).
 */
export function buildLoopRunFilterFields(locale = getLocale()): FilterFieldsConfig<string> {
  return [
    {
      key: "origin",
      label: m.loops_origin({}, { locale }),
      type: "select",
      options: [
        { value: "catalog", label: m.loops_catalog({}, { locale }) },
        { value: "session", label: m.loops_session({}, { locale }) },
      ],
    },
    { key: "origin_session", label: m.loops_session_id({}, { locale }), type: "text" },
    {
      key: "outcome",
      label: m.loops_outcome({}, { locale }),
      type: "select",
      options: loopStatusFilterOptions(locale),
    },
  ];
}

/**
 * Projects committed filter state into chips. A session id implies the session
 * origin, so it renders as the single session-id chip rather than a chip pair.
 */
export function loopRunFiltersToChips(state: LoopRunFilterState): Filter<string>[] {
  const chips: Filter<string>[] = [];
  if (state.originSession !== undefined && state.originSession !== "") {
    chips.push({
      id: "loop-run-filter-session",
      field: "origin_session",
      operator: "is",
      values: [state.originSession],
    });
  } else if (state.origin) {
    chips.push({
      id: "loop-run-filter-origin",
      field: "origin",
      operator: "is",
      values: [state.origin],
    });
  }
  if (state.outcome !== "all") {
    chips.push({
      id: "loop-run-filter-outcome",
      field: "outcome",
      operator: "is",
      values: [state.outcome],
    });
  }
  return chips;
}

/**
 * Resolves chips into filter state and dispatches it. A session-id chip forces
 * `origin=session` even while its text is empty (the pre-chip input behaved the
 * same way: clearing the id kept the origin); removing the chip clears both.
 */
export function applyLoopRunFilterChips(
  chips: Filter<string>[],
  handlers: LoopRunFilterHandlers
): LoopRunFilterState {
  const sessionChip = chips.find(chip => chip.field === "origin_session");
  const originValue = chips.find(chip => chip.field === "origin")?.values[0];
  const outcomeValue = chips.find(chip => chip.field === "outcome")?.values[0];
  const sessionText = typeof sessionChip?.values[0] === "string" ? sessionChip.values[0] : "";
  const outcome: LoopOutcomeValue = isLoopRunStatus(outcomeValue) ? outcomeValue : "all";
  const resolved: LoopRunFilterState = sessionChip
    ? {
        origin: "session",
        originSession: sessionText === "" ? undefined : sessionText,
        outcome,
      }
    : { origin: isLoopRunOriginFilter(originValue) ? originValue : undefined, outcome };
  handlers.onOriginFilterChange({ origin: resolved.origin, originSession: resolved.originSession });
  handlers.onOutcomeChange(resolved.outcome);
  return resolved;
}

export {
  parseLoopCategoryFilter,
  parseLoopKindFilter,
  parseLoopStatusFilter,
} from "./loops-route-search";
