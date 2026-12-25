/** What the list says for a text that only has filters. The search route refuses such a text. */
import type { Locale } from "@compozy/i18n";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionListAgentOption } from "../hooks/use-session-list-filter-sources";
import type { SessionListViewModel } from "../hooks/session-list-view-types";
import type { SessionSearchQueryFilter } from "../types";
import type { localMessageScopes, remoteMessageScopes } from "./session-list-message-scopes";
import { sessionSearchFilterProblem } from "./session-list-messages";
import { checkSearchFilters, type SessionSearchFilterNames } from "./session-search-filter-check";
import { openSearchFilter, takeFinishedFilters } from "./session-search-query";
import { sessionSearchSuggestions } from "./session-search-suggestions";

/** The value of the filter for the sessions outside every project. */
const OUTSIDE_PROJECTS = "user";

export interface SessionListSearchReach {
  readonly view: Pick<SessionListViewModel, "focusedWorkspaceId" | "workspaces">;
  readonly local: NonNullable<ReturnType<typeof localMessageScopes>>;
  readonly remote: ReturnType<typeof remoteMessageScopes>;
  /** The computers that the list shows. One without an entry in `remote` is not searched. */
  readonly listed: readonly ComputerSessionsSource[];
}

function ownProjects({ view, local }: SessionListSearchReach): string[] | null {
  if (local.length === 0) return [];
  const { focusedWorkspaceId, workspaces = [] } = view;
  if (workspaces.length === 0) return null;
  return workspaces.flatMap(({ id, name }) =>
    focusedWorkspaceId === null || id === focusedWorkspaceId ? [name] : []
  );
}

function linkedProjects({ view, remote, listed }: SessionListSearchReach): string[] | null {
  const linked = listed.filter(source => !source.isLocal);
  if (linked.some(source => source.workspacesLoading || source.workspacesError)) return null;
  return linked.flatMap(({ key, matchedWorkspaceIds, workspaces }) => {
    if (!remote.has(key)) return [];
    // Only All projects has no focus. With a focus and no match list, the scope is User.
    const matched = view.focusedWorkspaceId === null ? null : new Set(matchedWorkspaceIds);
    return workspaces.flatMap(({ id, name }) =>
      matched === null || matched.has(id) ? [name] : []
    );
  });
}

/** The names that a filter can match. `null`: not every name is here, so none is wrong. */
export function sessionListFilterNames(
  reach: SessionListSearchReach,
  agents: readonly SessionListAgentOption[]
): SessionSearchFilterNames {
  const own = ownProjects(reach);
  const linked = linkedProjects(reach);
  return {
    projects: own === null || linked === null ? null : [...own, ...linked],
    // A linked computer does not send the names of its agents.
    agents: agents.length === 0 || reach.remote.size > 0 ? null : agents.map(({ name }) => name),
  };
}

/**
 * The filters that the operator finished. The one that is still typed at the end counts only when no
 * value starts like it, because more letters do not repair it.
 */
function finishedFilters(
  text: string,
  names: SessionSearchFilterNames,
  agents: readonly SessionListAgentOption[],
  locale: Locale
): SessionSearchQueryFilter[] {
  const filters = checkSearchFilters(text, names);
  const open = openSearchFilter(text);
  const projects = [...(names.projects ?? []), OUTSIDE_PROJECTS].map(name => ({
    value: name,
    label: name,
  }));
  const hopeless =
    open !== null && sessionSearchSuggestions(open, { agents, projects }, locale).length === 0;
  return hopeless ? filters : filters.slice(0, takeFinishedFilters(text).filters.length);
}

/** Why the first bad filter of a text gives no result. `null` when each filter is valid. */
export function firstFilterProblem(
  text: string,
  names: SessionSearchFilterNames,
  agents: readonly SessionListAgentOption[],
  locale: Locale
): string | null {
  for (const filter of finishedFilters(text, names, agents, locale)) {
    const problem = sessionSearchFilterProblem(filter, locale);
    if (problem !== null) return problem;
  }
  return null;
}
