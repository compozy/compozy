import type { Locale } from "@compozy/i18n";

import {
  canSearchSessions,
  checkSearchFilters,
  openSearchFilter,
  sessionSearchSuggestions,
  sessionSearchText,
  suggestedSearchText,
  useSessionListAgentOptions,
  useSessionSearchCounts,
  type LinkedSearchScope,
  type SessionSearchFilterNames,
  type SessionSearchProjectOption,
} from "@/systems/session";
import { destinationCopy, type DataScope } from "@/systems/workspace";

import type { PaletteFilterSuggestion } from "../lib/palette-sessions-search";
import type { OsPaletteSessionsField } from "./use-os-palette-sessions-field";

type SearchReach = Pick<Parameters<typeof useSessionSearchCounts>[0], "local" | "remote">;

/** The value of the filter for the sessions outside every project. */
const USER_PROJECT = "user";

/** The projects that a filter can name. A search of one project knows no other one. */
function filterProjects(
  scope: DataScope | null,
  workspaces: readonly { readonly id: string; readonly name: string }[],
  locale: Locale
): SessionSearchProjectOption[] {
  const user = { value: USER_PROJECT, label: destinationCopy(locale).user };
  if (scope?.kind === "user") return [user];
  const inScope =
    scope?.kind === "project"
      ? workspaces.filter(workspace => workspace.id === scope.workspaceId)
      : workspaces;
  const names = [...new Set(inScope.map(workspace => workspace.name))];
  const projects = names.map(name => ({ value: name, label: name }));
  return scope?.kind === "project" ? projects : [...projects, user];
}

/** The names that a filter can match. `null`: not every name is here, so none is wrong. */
function filterNames(
  agents: readonly { readonly name: string }[],
  projects: readonly SessionSearchProjectOption[],
  linked: LinkedSearchScope,
  loaded: boolean
): SessionSearchFilterNames {
  const own = projects.flatMap(({ value }) => (value === USER_PROJECT ? [] : [value]));
  return {
    projects: loaded && linked.projects !== null ? [...own, ...linked.projects] : null,
    // A linked computer does not send the names of its agents.
    agents: agents.length === 0 || linked.linked ? null : agents.map(({ name }) => name),
  };
}

/** What the filters can name, and the values for the one that the operator types now. */
export function useOsPaletteSessionsSuggestions({
  field,
  linked,
  locale,
  reach,
  scope,
  workspaces,
}: {
  field: OsPaletteSessionsField;
  linked: LinkedSearchScope;
  locale: Locale;
  reach: SearchReach;
  scope: DataScope | null;
  workspaces: readonly { readonly id: string; readonly name: string }[];
}) {
  const agents = useSessionListAgentOptions();
  const projects = filterProjects(scope, workspaces, locale);
  const open = openSearchFilter(field.text);
  const options = sessionSearchSuggestions(open, { agents, projects }, locale);
  const suggested = options.map(option => ({
    value: `filter:${option.key}:${option.value}`,
    option,
    text: open === null ? "" : suggestedSearchText(field.chips, open, option),
  }));
  // Without a word there is no search, so nothing can count what a value leaves.
  const counts = useSessionSearchCounts({
    ...reach,
    texts: suggested.flatMap(({ text }) => (canSearchSessions(text) ? [text] : [])),
  });
  const suggestions: PaletteFilterSuggestion[] = suggested.map(suggestion => {
    const found = counts.get(suggestion.text);
    // A computer that no count includes can have more sessions.
    const partial = found !== undefined && linked.unanswered.length > 0;
    return { ...suggestion, found: partial ? { ...found, truncated: true } : found };
  });
  // A date that the operator still types is not wrong yet. A value that starts no name is.
  const checked = open === null ? sessionSearchText(field.chips, "") : field.query;
  return {
    sources: { agents, projects },
    /** How the filters read before a search does. */
    checks: checkSearchFilters(
      checked,
      filterNames(agents, projects, linked, workspaces.length > 0)
    ),
    suggestions,
    /** The field without the open filter, while its values are on screen. */
    before: suggestions.length > 0 ? (open?.before ?? "") : null,
  };
}
