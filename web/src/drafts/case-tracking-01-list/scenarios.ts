/** What each state of the case list shows. */
import type { Filter } from "@compozy/ui";

import { CASES, manyCases, signalsWithoutWork } from "../case-tracking-shared/fixtures/cases";
import type { CaseSummary } from "../case-tracking-shared/model";
import type { GroupBy } from "./query";

export type ListNotice = "error" | "stale" | "new_items" | "paused";

export interface ListScenario {
  cases: () => readonly CaseSummary[];
  notice?: ListNotice;
  loading?: boolean;
  text?: string;
  filters?: Filter<string>[];
  groupBy?: GroupBy;
  noWork?: boolean;
  optionsOpen?: boolean;
}

const FEW = () => [...CASES, ...signalsWithoutWork(23)];

const filter = (field: string, ...values: string[]): Filter<string> => ({
  id: `f_${field}`,
  field,
  operator: values.length > 1 ? "is_any_of" : "is",
  values,
});

const SCENARIOS: Record<string, ListScenario> = {
  thousands: { cases: () => [...manyCases(), ...signalsWithoutWork(312)] },
  "other-signal": { cases: FEW, text: "certificate" },
  filtered: {
    cases: () => [...manyCases(), ...signalsWithoutWork(312)],
    filters: [filter("source", "Storefront errors"), filter("state", "failed", "stalled")],
  },
  grouped: { cases: FEW, groupBy: "source" },
  options: { cases: FEW, optionsOpen: true },
  "no-work": { cases: FEW, noWork: true },
  "no-match": { cases: FEW, text: "warehouse", filters: [filter("time", "week")] },
  "only-no-work": { cases: () => signalsWithoutWork(23) },
  "first-use": { cases: () => [] },
  loading: { cases: FEW, loading: true },
  error: { cases: () => [], notice: "error" },
  "error-kept": { cases: FEW, notice: "error" },
  stale: { cases: FEW, notice: "stale" },
  "new-items": { cases: FEW, notice: "new_items" },
  paused: { cases: FEW, notice: "paused" },
};

export const scenarioOf = (state: string): ListScenario =>
  SCENARIOS[state.replace(/-pt$/, "")] ?? { cases: FEW };
