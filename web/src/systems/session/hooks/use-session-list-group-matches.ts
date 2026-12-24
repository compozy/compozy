import { keepPreviousData, useQuery } from "@tanstack/react-query";

import {
  sessionListGroupMatchesOptions,
  sessionListGroupMatchReads,
  type SessionListGroupMatches,
} from "../lib/session-list-group-matches";
import type { SessionListGroupSpec } from "../lib/session-list-groups";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import type { SessionListViewModel } from "./use-session-list-view";

/**
 * The matches of the text in each group. `matches` is `null` while the list has no text and until
 * the first answer: the groups then stay as they are. A label filter resolves its ids per profile inside
 * each group's own read, so such a list also keeps every group.
 */
export function useSessionListGroupMatches(
  groups: readonly SessionListGroupSpec[],
  view: Pick<SessionListViewModel, "groupFilters" | "labelView" | "computerId">
): { matches: SessionListGroupMatches | null; settled: boolean } {
  const counted =
    Boolean(view.groupFilters.q?.trim()) &&
    !(view.labelView && hasActiveLabelFilters(view.labelView));
  const reads = counted ? sessionListGroupMatchReads(groups, view) : [];
  const { data, isPlaceholderData } = useQuery({
    ...sessionListGroupMatchesOptions(reads),
    enabled: reads.length > 0,
    placeholderData: keepPreviousData,
  });
  if (!counted) return { matches: null, settled: true };
  if (reads.length === 0) return { matches: {}, settled: true };
  return { matches: data ?? null, settled: !isPlaceholderData };
}
