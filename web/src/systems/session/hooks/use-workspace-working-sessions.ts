import { useQuery } from "@tanstack/react-query";

import { useProfileReadScope } from "@/systems/profiles";

import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { sessionListSubagentsParam } from "../lib/session-list-preferences";
import type { fetchSessionFacets } from "../adapters/session-catalog-api";

/** Working-session counts keyed by workspace id; an absent workspace has none. */
export type WorkspaceWorkingSessions = Readonly<Record<string, number>>;

type SessionFacets = Awaited<ReturnType<typeof fetchSessionFacets>>;

const NONE: WorkspaceWorkingSessions = {};

export function workingSessionsByWorkspace(
  facets: Pick<SessionFacets, "by_workspace"> | undefined
): WorkspaceWorkingSessions {
  if (!facets) return NONE;
  const counts: Record<string, number> = {};
  for (const row of facets.by_workspace) {
    if (row.facets.working > 0) counts[row.workspace_id] = row.facets.working;
  }
  return counts;
}

/** The switcher needs counts per workspace. The tray only needs the active profile's status. */
export function useWorkspaceWorkingSessions(
  switcherOpen: boolean,
  trayProfileIds?: readonly string[] | null
) {
  const { params, aggregate, destinationOwner } = useProfileReadScope();
  // Wait for the first summary. Fall back to facets if the working profile list is unavailable.
  const fallback = trayProfileIds === null;
  const facets = useQuery({
    ...sessionFacetsOptions({
      all_workspaces: true,
      // Same population as the sidebar's Working count: a parent row carries its subagents.
      subagents: sessionListSubagentsParam(undefined),
      ...params,
    }),
    enabled: switcherOpen || fallback,
  });
  const counts = workingSessionsByWorkspace(facets.data);
  const trayWorking = fallback
    ? Object.keys(counts).length > 0
    : (trayProfileIds?.some(id => aggregate || id === destinationOwner?.id) ?? false);
  return { workingSessionsByWorkspace: counts, trayWorking };
}
