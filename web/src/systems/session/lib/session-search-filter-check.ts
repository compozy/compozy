/** Checks the filters of a search on this side, with the rules of the daemon. */
import type { SessionSearchQueryFilter } from "../types";
import { searchFilterKey, takeFinishedFilters } from "./session-search-query";

/** The names that a filter can have. `null`: they are not here yet, so no name is wrong. */
export interface SessionSearchFilterNames {
  readonly projects: readonly string[] | null;
  readonly agents: readonly string[] | null;
}

type FilterStatus = SessionSearchQueryFilter["status"];

const AUTHORS = new Set(["me", "agent"]);
const SHELVES = new Set(["active", "archived", "later"]);
/** The filter value for the sessions outside every project. */
const OUTSIDE_PROJECTS = "user";
/** The daemon reads the number of an age in 16 bits. */
const LONGEST_AGE = 32_767;

function isDay(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const day = new Date(`${value}T00:00:00Z`);
  // A day that the month does not have moves into the next month.
  return !Number.isNaN(day.getTime()) && day.toISOString().startsWith(value);
}

function isAge(value: string): boolean {
  const count = /^\+?(\d+)[dw]$/.exec(value)?.[1];
  return count !== undefined && Number(count) <= LONGEST_AGE;
}

/** A name matches in part. */
function isNamed(name: string, value: string): boolean {
  return searchFilterKey(name).includes(value);
}

function namedStatus(value: string, names: readonly string[] | null): FilterStatus {
  return names === null || names.some(name => isNamed(name, value)) ? "applied" : "unknown_value";
}

function valueStatus(key: string, value: string, names: SessionSearchFilterNames): FilterStatus {
  const valid = (known: boolean): FilterStatus => (known ? "applied" : "invalid_value");
  switch (key) {
    case "from":
      return valid(AUTHORS.has(value));
    case "is":
      return valid(SHELVES.has(value));
    case "before":
    case "after":
      return valid(isDay(value) || isAge(value));
    case "project":
      return value === OUTSIDE_PROJECTS ? "applied" : namedStatus(value, names.projects);
    case "agent":
      return namedStatus(value, names.agents);
    default:
      return "applied";
  }
}

/**
 * How the daemon reads each filter of a text. The search route refuses a text without a word, a
 * file or a command, so only this check can name a bad value there. A filter without a value is
 * not finished, and it is absent here.
 */
export function checkSearchFilters(
  text: string,
  names: SessionSearchFilterNames
): SessionSearchQueryFilter[] {
  return takeFinishedFilters(text, { last: true }).filters.map(({ key, value }) => ({
    key,
    value,
    status: valueStatus(key, searchFilterKey(value), names),
  }));
}
