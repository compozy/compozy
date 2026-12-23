import { useQueries } from "@tanstack/react-query";

import { agentInstancesOptions, useAgentInstancesState } from "@/systems/agent";
import { profilesListOptions } from "@/systems/profiles";

import {
  alwaysOnKnownInstances,
  alwaysOnShelfInstances,
  alwaysOnShelfSignal,
  computerReadsAlwaysOnShelf,
} from "../lib/always-on-shelf";
import type { AlwaysOnScopeSignal } from "../lib/always-on-scope";
import type { SessionListViewModel } from "./use-session-list-view";
import type { useSessionListComputers } from "./use-session-list-computers";

type MultiComputerListState = ReturnType<typeof useSessionListComputers>;

/**
 * The Always-on toggle's count and signal (US-007 AC-1/AC-3, BR-9): the non-archived agents in
 * the list's scope on every computer it shows, from the instance reads (no catalog read). A remote
 * computer the shelf leaves out (its daemon predates `kind=always_on`), or a disconnected one the
 * shelf notes as offline, is not counted either. `undefined` until every counted computer's
 * instances are known, so no partial count reads as complete (US-007 EC-4).
 */
export function useAlwaysOnShelfAgents(
  view: Pick<SessionListViewModel, "scope">,
  multi: MultiComputerListState | null
): AlwaysOnScopeSignal | undefined {
  const scope = view.scope ?? null;
  const remoteSources = alwaysOnRemoteSources(multi);
  const localShown = multi === null || multi.scopedRemoteSource === null;
  const local = useAgentInstancesState(undefined, localShown);
  const profiles = useQueries({
    queries: remoteSources.map(source => profilesListOptions(source.read === "ok", source.key)),
  });
  const remote = useQueries({
    queries: remoteSources.map((source, index) => {
      const names = profiles[index]?.data?.map(profile => profile.name) ?? [];
      return {
        ...agentInstancesOptions("remote-all", names, source.key),
        enabled: source.read === "ok" && names.length > 0,
      };
    }),
  });
  const perComputer = remoteSources.map((source, index) => {
    if (source.read !== "ok") return [];
    const names = profiles[index]?.data;
    if (!names) return null;
    if (names.length === 0) return [];
    const known = alwaysOnKnownInstances(remote[index]?.data ?? {});
    return known && alwaysOnShelfInstances(known, scope, source.matchedWorkspaceIds);
  });
  if (localShown) {
    const known = local.settled && !local.failed ? alwaysOnKnownInstances(local) : null;
    perComputer.push(known && alwaysOnShelfInstances(known, scope));
  }
  return alwaysOnShelfSignal(perComputer);
}

/** The remote computers in view whose catalog the shelf reads. */
function alwaysOnRemoteSources(multi: MultiComputerListState | null) {
  if (!multi) return [];
  const shown = multi.scopedRemoteSource
    ? [multi.scopedRemoteSource]
    : multi.multiComputerVisible
      ? multi.computerSources.sources
      : [];
  return shown.filter(
    source => !source.isLocal && computerReadsAlwaysOnShelf(source.computer.version)
  );
}
