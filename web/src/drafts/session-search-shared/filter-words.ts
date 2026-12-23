/** The words of a filter: typed `key:value`, the chip it becomes, and the values it can take. */
import type { Filter } from "@compozy/ui";

import { PROJECTS } from "../session-list-filter-kit/fixtures";
import { CORPUS } from "./corpus";
import { contains } from "./text";
import type { SearchFilter } from "./types";

export type SearchChip = Filter<string>;

export const AGENT_NAMES = [...new Set(CORPUS.map(entry => entry.session.agent_name ?? ""))].filter(
  Boolean
);
export const PROJECT_NAMES = Object.values(PROJECTS);

export function filterToken(filter: Pick<SearchFilter, "key" | "value">): string {
  return `${filter.key}:${/\s/.test(filter.value) ? `"${filter.value}"` : filter.value}`;
}

export function chipOf({ key, value }: Pick<SearchFilter, "key" | "value">): SearchChip {
  const dated = key === "before" || key === "after";
  return {
    id: `search-${dated ? "when" : key}`,
    field: dated ? "when" : key,
    operator: "is",
    values: [dated ? `${key}:${value}` : value],
  };
}

/** The words a chip stands for. A chip that waits for its value filters nothing. */
export function chipToken(chip: SearchChip): string {
  const [value] = chip.values;
  if (!value) return "";
  if (chip.field === "when") return value;
  return filterToken({ key: chip.field as SearchFilter["key"], value });
}

export interface FilterSuggestion {
  key: "project" | "agent" | "from" | "is";
  value: string;
}

const FIXED_VALUES = { from: ["me", "agent"], is: ["active", "archived", "later"] } as const;

/** The values the last word of the field can take, when it starts with a known key. */
export function filterSuggestions(text: string): FilterSuggestion[] {
  const open = /(?:^|\s)(project|agent|from|is):(\S*)$/.exec(text);
  if (!open) return [];
  const key = open[1] as FilterSuggestion["key"];
  const typed = open[2] ?? "";
  const values =
    key === "project" ? PROJECT_NAMES : key === "agent" ? AGENT_NAMES : FIXED_VALUES[key];
  const suggestions: FilterSuggestion[] = [];
  for (const value of values) {
    if (contains(value, typed)) suggestions.push({ key, value });
  }
  return suggestions;
}
