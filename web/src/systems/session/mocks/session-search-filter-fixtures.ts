import { takeFinishedFilters, type SessionSearchFilterWord } from "../lib/session-search-query";
import { searchWords } from "../lib/session-search-text";
import type { SessionSearchQueryFilter } from "../types";
import {
  sessionListSearchProjects,
  type SearchableMessage,
  type SearchableSession,
  type SearchableTarget,
} from "./session-search-fixtures";

const DAY_MS = 24 * 60 * 60_000;
const AUTHORS: Readonly<Record<string, SearchableMessage["author"]>> = {
  me: "operator",
  agent: "agent",
};
const SHELVES = ["active", "archived", "later"];
const PROJECT_NAMES = new Map(sessionListSearchProjects.map(({ id, name }) => [id, name]));

/** A search text with its filters read as the daemon reads them. */
export interface SearchFixtureFilters {
  readonly words: readonly string[];
  readonly read: SessionSearchQueryFilter[];
  /** A title has no author and no date of its own, so these filters leave the messages alone. */
  readonly hasTitles: boolean;
  readonly targets: readonly { readonly kind: SearchableTarget["kind"]; readonly text: string }[];
  readonly hasSession: (entry: SearchableSession) => boolean;
  readonly hasMessage: (message: SearchableMessage) => boolean;
}

function shelfOf({ session }: SearchableSession): string {
  if (session.archived_at) return "archived";
  return session.later ? "later" : "active";
}

/** The start of a day, or an age in days or weeks. `NaN` when it is neither. */
function dateOf(value: string): number {
  const age = /^(\d+)([dw])$/.exec(value);
  if (age) return Date.now() - Number(age[1]) * (age[2] === "w" ? 7 : 1) * DAY_MS;
  return /^\d{4}-\d{2}-\d{2}$/.test(value) ? Date.parse(`${value}T00:00:00`) : Number.NaN;
}

function projectOf({ session }: SearchableSession): string {
  return session.workspace_id ? (PROJECT_NAMES.get(session.workspace_id) ?? "") : "user";
}

function agentOf({ session }: SearchableSession): string {
  return session.agent_name ?? "";
}

function statusOf(
  { key, value }: SessionSearchFilterWord,
  sessions: readonly SearchableSession[]
): SessionSearchQueryFilter["status"] {
  const wanted = value.toLowerCase();
  switch (key) {
    case "project":
      return wanted === "user" || sessions.some(entry => projectOf(entry).includes(wanted))
        ? "applied"
        : "unknown_value";
    case "agent":
      return sessions.some(entry => agentOf(entry).includes(wanted)) ? "applied" : "unknown_value";
    case "from":
      return wanted in AUTHORS ? "applied" : "invalid_value";
    case "is":
      return SHELVES.includes(wanted) ? "applied" : "invalid_value";
    case "before":
    case "after":
      return Number.isNaN(dateOf(wanted)) ? "invalid_value" : "applied";
    default:
      return "applied";
  }
}

/** Reads the filters of a text over the sessions of its scope. Two values of one key are "or". */
export function searchFixtureFilters(
  text: string,
  sessions: readonly SearchableSession[]
): SearchFixtureFilters {
  const { filters, text: rest } = takeFinishedFilters(text, { last: true });
  const valuesOf = (key: SessionSearchFilterWord["key"]) =>
    filters.filter(filter => filter.key === key).map(filter => filter.value.toLowerCase());
  const passes = (
    key: SessionSearchFilterWord["key"],
    matches: (value: string) => boolean
  ): boolean => {
    const values = valuesOf(key);
    return values.length === 0 || values.some(matches);
  };
  return {
    words: searchWords(rest),
    read: filters.map(filter => ({ ...filter, status: statusOf(filter, sessions) })),
    hasTitles: !filters.some(({ key }) => key === "from" || key === "before" || key === "after"),
    targets: [
      ...valuesOf("file").map(value => ({ kind: "file" as const, text: value })),
      ...valuesOf("cmd").map(value => ({ kind: "command" as const, text: value })),
    ],
    hasSession: entry =>
      passes("project", value => projectOf(entry).includes(value)) &&
      passes("agent", value => agentOf(entry).includes(value)) &&
      passes("is", value => shelfOf(entry) === value),
    hasMessage: ({ author, at }) =>
      passes("from", value => AUTHORS[value] === author) &&
      passes("after", value => Date.parse(at) >= dateOf(value)) &&
      passes("before", value => Date.parse(at) < dateOf(value)),
  };
}
