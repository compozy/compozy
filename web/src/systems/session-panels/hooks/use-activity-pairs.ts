import { useSelector } from "@xstate/store-react";

import type { TeamActivity, TeamPair } from "../lib/team-run/types";
import type { TeamActivityStore } from "../stores/team-activity-store";
import { useTeamPart } from "./use-team-part";

export interface ActivityPairs {
  /** The loaded pairs after the heaviest ones. */
  pairs: readonly TeamPair[];
  more: boolean;
  loading: boolean;
  failed: boolean;
  loadMore: () => void;
  retry: () => void;
}

const NO_PAIRS: readonly TeamPair[] = [];

/** The pairs that do not fit in the frame. The first page loads when the reader asks for it. */
export function useActivityPairs(store: TeamActivityStore, activity: TeamActivity): ActivityPairs {
  const asked = useSelector(store, snapshot => snapshot.context.morePairs);
  const { pairsPart, pairsNext } = activity;
  const open = asked && pairsNext !== undefined;
  const page = useTeamPart("pairs", open ? pairsPart : undefined, open ? pairsNext : undefined);
  return {
    pairs: page.content ?? NO_PAIRS,
    more: Boolean(pairsPart) && (open ? page.more : pairsNext !== undefined),
    loading: page.status === "loading",
    failed: page.status === "failed",
    loadMore: open ? page.loadMore : () => store.trigger.morePairsRequested(),
    retry: page.retry,
  };
}
