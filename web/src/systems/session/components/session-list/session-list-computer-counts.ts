import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { useSessionListComputers } from "../../hooks/use-session-list-computers";
import type {
  SessionListTotals as Totals,
  SessionListViewModel,
} from "../../hooks/use-session-list-view";

/** The footer totals and the Later count of a list that shows one or several computers. */
function aggregateSourcesTotals(
  sources: readonly ComputerSessionsSource[],
  shelf: SessionListViewModel["shelf"]
): Totals | undefined {
  if (shelf !== "active") return undefined;
  let answered = false;
  let needsYou = 0;
  let working = 0;
  let idle = 0;
  for (const source of sources) {
    if (source.read !== "ok" && source.read !== "offline") continue;
    const facets = source.facets?.facets;
    if (!facets) continue;
    answered = true;
    needsYou += facets.needs_you;
    working += facets.working;
    idle += facets.idle;
  }
  return answered ? { needsYou, working, idle } : undefined;
}

function aggregateLaterCount(sources: readonly ComputerSessionsSource[]): number | undefined {
  let answered = false;
  let total = 0;
  for (const source of sources) {
    if (source.read !== "ok" && source.read !== "offline") continue;
    if (source.facets === undefined) continue;
    answered = true;
    total += source.laterCount;
  }
  return answered ? total : undefined;
}

export function listComputerCounts(
  view: SessionListViewModel,
  multi: ReturnType<typeof useSessionListComputers> | null,
  scoped: ComputerSessionsSource | null
) {
  if (multi?.multiComputerVisible) {
    const { sources } = multi.computerSources;
    return {
      effectiveTotals: aggregateSourcesTotals(sources, view.shelf) ?? view.totals,
      effectiveLaterCount: aggregateLaterCount(sources) ?? view.laterCount,
    };
  }
  return {
    effectiveTotals: scoped ? aggregateSourcesTotals([scoped], view.shelf) : view.totals,
    effectiveLaterCount: scoped?.laterCount ?? view.laterCount,
  };
}
