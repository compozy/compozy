import { useSelector } from "@xstate/store-react";

import { pairsSince } from "../lib/team-run/activity-talk";
import type { TeamActivity, TeamMark, TeamPair } from "../lib/team-run/types";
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
const NO_MARKS: readonly TeamMark[] = [];

/**
 * The pairs that do not fit in the frame. The first page loads when the reader asks for it. A new message
 * changes the counts, and the loaded pages stay.
 */
export function useActivityPairs(store: TeamActivityStore, activity: TeamActivity): ActivityPairs {
  const snapshot = useSelector(store, ({ context }) => context.morePairs);
  const marks = useSelector(store, ({ context }) =>
    context.morePairs ? context.held.marks : NO_MARKS
  );
  const { pairsPart, pairsNext } = activity;
  const page = useTeamPart("pairs", snapshot ? pairsPart : undefined, snapshot?.next);
  const complete = page.status === "ready" && !page.more;
  return {
    pairs: snapshot ? pairsSince(snapshot, page.content ?? NO_PAIRS, marks, complete) : NO_PAIRS,
    more: Boolean(pairsPart) && (snapshot ? page.more : pairsNext !== undefined),
    loading: page.status === "loading",
    failed: page.status === "failed",
    loadMore: snapshot ? page.loadMore : () => store.trigger.morePairsRequested({ activity }),
    retry: page.retry,
  };
}
