/** The search text of each window, and the catalog parameters of all filters of a window. */
import { createStore } from "@xstate/store";

import type { SessionListFilters } from "../types";
import { sessionListFacetParams, type SessionListFilterState } from "./session-list-filter";

/**
 * Each window's search text, by window scope. The list, the board and the map of one window read
 * the same text. Like the shelf, it is a way to look at the sessions now, so nothing stores it.
 */
export const sessionWindowSearchStore = createStore({
  context: { byScope: {} as Record<string, string> },
  on: {
    searchChanged: (context, event: { scopeId: string; search: string }) => {
      if ((context.byScope[event.scopeId] ?? "") === event.search) return context;
      return { byScope: { ...context.byScope, [event.scopeId]: event.search } };
    },
    /** Closed windows, as `pruneSessionSidebarScopes` resolves them for one partition. */
    scopesReleased: (context, event: { scopeIds: readonly string[] }) => {
      if (!event.scopeIds.some(scopeId => Object.hasOwn(context.byScope, scopeId))) return context;
      const byScope = { ...context.byScope };
      for (const scopeId of event.scopeIds) delete byScope[scopeId];
      return { byScope };
    },
  },
});

/**
 * The catalog parameters of the Filter and the search of a window, for a view that shows only the
 * active sessions. The label filters have their own parameters for each computer and profile.
 */
export function sessionWindowFilterParams(
  filters: SessionListFilterState,
  search: string
): SessionListFilters {
  const q = search.trim();
  return {
    ...sessionListFacetParams(filters),
    ...(q ? { q, search_fields: "title_agent" as const } : {}),
  };
}
