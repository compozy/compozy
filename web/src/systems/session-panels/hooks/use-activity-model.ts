import { useSelector } from "@xstate/store-react";

import { momentOf, shownEntries } from "../lib/team-run/activity-moment";
import { activityPeople } from "../lib/team-run/activity-people";
import type { TeamRun } from "../lib/team-run/types";
import type { TeamActivityStore } from "../stores/team-activity-store";

/** What every view of the tab shows: the same people, the same entries and the same moment. */
export function useActivityModel(store: TeamActivityStore, run: TeamRun, now: number) {
  const context = useSelector(store, snapshot => snapshot.context);
  const { clock, held } = context;
  const people = activityPeople(run, held.lanes);
  const shown = shownEntries(held);
  const live = clock.cursor === null;
  const at = clock.cursor === null ? now : Math.max(shown.from, clock.cursor);
  return {
    ...context,
    people,
    shown,
    moment: momentOf(shown, at, live),
    range: { from: shown.from, to: Math.max(shown.from + 1, now) },
    over: run.state === "finished",
  };
}

export type ActivityModel = ReturnType<typeof useActivityModel>;
