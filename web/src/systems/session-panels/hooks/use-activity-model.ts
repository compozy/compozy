import { useSelector } from "@xstate/store-react";

import { momentOf, shownEntries } from "../lib/team-run/activity-moment";
import { laneIntervals } from "../lib/team-run/activity-intervals";
import { activityPeople } from "../lib/team-run/activity-people";
import type { TeamRun } from "../lib/team-run/types";
import type { TeamActivityStore } from "../stores/team-activity-store";

/** The part that does not follow the clock. In its own hook, so a step of the clock keeps it. */
function useShownRun(store: TeamActivityStore, run: TeamRun) {
  const held = useSelector(store, snapshot => snapshot.context.held);
  const spans = laneIntervals(run, held.spans, held.marks);
  return { people: activityPeople(run, held.lanes), shown: shownEntries({ ...held, spans }) };
}

/** What every view of the tab shows: the same people, the same entries and the same moment. */
export function useActivityModel(store: TeamActivityStore, run: TeamRun, now: number) {
  const context = useSelector(store, snapshot => snapshot.context);
  const { clock } = context;
  const { people, shown } = useShownRun(store, run);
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
