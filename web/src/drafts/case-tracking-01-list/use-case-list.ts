/** The list, its query and the rows that are loaded. */
import { useState } from "react";

import type { Filter } from "@compozy/ui";

import { runQuery, type GroupBy, type ListQuery, type ListResult, type SortBy } from "./query";
import type { ListNotice, ListScenario } from "./scenarios";

const PAGE = 100;
/** Rows left below the last visible one when the next page starts to load. */
const AHEAD = 20;

export type Noise = "quiet" | "repeated";
const ALL_NOISE: readonly Noise[] = ["quiet", "repeated"];

export interface ViewChoices {
  sortBy: SortBy;
  groupBy: GroupBy;
  noise: readonly Noise[];
  /** Attempts of a step in a case. */
  groupsOpen: boolean;
}

const DEFAULTS: ViewChoices = {
  sortBy: "attention",
  groupBy: "none",
  noise: ALL_NOISE,
  groupsOpen: false,
};

export interface CaseListModel {
  text: string;
  setText: (text: string) => void;
  filters: Filter<string>[];
  setFilters: (filters: Filter<string>[]) => void;
  clear: () => void;
  noWork: boolean;
  toggleNoWork: () => void;
  choices: ViewChoices;
  change: (next: Partial<ViewChoices>) => void;
  /** `null`: every choice is the default one. */
  reset: (() => void) | null;
  result: ListResult;
  /** No case and no signal at all, whatever the query says. */
  empty: boolean;
  loaded: ListResult["items"];
  hasMore: boolean;
  showUpTo: (index: number) => void;
  notice: ListNotice | null;
  dismiss: () => void;
}

export function useCaseList(scenario: ListScenario): CaseListModel {
  const [cases] = useState(scenario.cases);
  const [text, setText] = useState(scenario.text ?? "");
  const [filters, setFilters] = useState<Filter<string>[]>(scenario.filters ?? []);
  const [noWork, setNoWork] = useState(scenario.noWork ?? false);
  const [choices, setChoices] = useState<ViewChoices>({
    ...DEFAULTS,
    groupBy: scenario.groupBy ?? DEFAULTS.groupBy,
  });
  const [count, setCount] = useState(PAGE);
  const [notice, setNotice] = useState<ListNotice | null>(scenario.notice ?? null);
  const query: ListQuery = { text, filters, noWork, ...choices };
  const result = runQuery(cases, query);
  const changed =
    choices.sortBy !== DEFAULTS.sortBy ||
    choices.groupBy !== DEFAULTS.groupBy ||
    choices.groupsOpen !== DEFAULTS.groupsOpen ||
    choices.noise.length !== ALL_NOISE.length;
  return {
    text,
    setText,
    filters,
    setFilters,
    clear: () => {
      setText("");
      setFilters([]);
    },
    noWork,
    toggleNoWork: () => setNoWork(shown => !shown),
    choices,
    change: next => setChoices(previous => ({ ...previous, ...next })),
    reset: changed ? () => setChoices(DEFAULTS) : null,
    result,
    empty: cases.length === 0,
    loaded: result.items.slice(0, count),
    hasMore: result.items.length > count,
    showUpTo: index => {
      if (index + AHEAD >= count && count < result.items.length) setCount(count + PAGE);
    },
    notice,
    dismiss: () => setNotice(null),
  };
}
