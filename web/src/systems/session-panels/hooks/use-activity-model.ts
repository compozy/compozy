import { useLocale } from "@compozy/i18n/react";
import { useSelector } from "@xstate/store-react";

import {
  entryMoments,
  lastMomentAt,
  momentOf,
  shownEntries,
} from "../lib/team-run/activity-moment";
import { laneIntervals } from "../lib/team-run/activity-intervals";
import { activityPeople } from "../lib/team-run/activity-people";
import { withCurrentMembers } from "../lib/team-run/activity-roster";
import { callMoments, type LaneTrace } from "../lib/team-run/activity-trace";
import { formatTeamClock } from "../lib/team-run/format";
import type { TeamRun } from "../lib/team-run/types";
import type { TeamActivityStore } from "../stores/team-activity-store";

type StoreContext = ReturnType<TeamActivityStore["getSnapshot"]>["context"];

/** Everything except the place of a held clock. */
function sameButCursor(before: StoreContext | undefined, next: StoreContext): boolean {
  if (before === undefined) return false;
  const { clock, ...rest } = next;
  return (
    before.clock.playing === clock.playing &&
    before.clock.waiting === clock.waiting &&
    before.clock.speed === clock.speed &&
    (before.clock.cursor === null) === (clock.cursor === null) &&
    (Object.keys(rest) as (keyof typeof rest)[]).every(key => before[key] === next[key])
  );
}

/** The entries of the tab. No clock moves them, and their own hook lets the compiler keep them. */
function useHeldEntries(store: TeamActivityStore, run: TeamRun) {
  const held = useSelector(store, ({ context }) => context.held);
  const team = withCurrentMembers(run, held);
  const spans = laneIntervals(team, held.spans, held.marks);
  const shown = shownEntries({ ...held, spans });
  return {
    people: activityPeople(team, held.lanes),
    shown,
    moments: entryMoments(shown),
  };
}

/** The last of the moments that the clock passed. */
function useSettled(store: TeamActivityStore, moments: readonly number[], now: number): number {
  return useSelector(store, ({ context }) => lastMomentAt(moments, context.clock.cursor ?? now));
}

/**
 * What every view of the tab shows: the same people, the same entries and the same moment. It changes
 * when an entry starts or ends, and not with each move of the clock. `useShownTime` gives the clock.
 */
export function useActivityModel(store: TeamActivityStore, run: TeamRun, now: number) {
  const context = useSelector(store, snapshot => snapshot.context, sameButCursor);
  const { people, shown, moments } = useHeldEntries(store, run);
  const settled = useSettled(store, moments, now);
  const { cursor, playing, waiting, speed } = context.clock;
  const live = cursor === null;
  return {
    ...context,
    clock: { held: !live, playing, waiting, speed },
    people,
    shown,
    moment: momentOf(shown, live ? now : Math.max(shown.from, settled), live),
    range: { from: shown.from, to: Math.max(shown.from + 1, now) },
    now,
    over: run.state === "finished",
  };
}

export type ActivityModel = ReturnType<typeof useActivityModel>;

/** The place of the clock. A component that uses it draws again with each move of a replay. */
export function useShownTime(store: TeamActivityStore, { now, shown }: ActivityModel): number {
  const cursor = useSelector(store, ({ context }) => context.clock.cursor);
  return cursor === null ? now : Math.max(shown.from, cursor);
}

/** The place of the clock in words. It changes one time for each minute of the run. */
export function useShownClock(store: TeamActivityStore, { now, shown }: ActivityModel): string {
  const locale = useLocale();
  return useSelector(store, ({ context: { clock } }) =>
    formatTeamClock(clock.cursor === null ? now : Math.max(shown.from, clock.cursor), locale)
  );
}

/** The moment of the model, for a view that also shows calls. It changes when a call starts or ends. */
export function useCallMoment(
  store: TeamActivityStore,
  { moment, now }: ActivityModel,
  traces: readonly (LaneTrace | undefined)[]
) {
  const settled = useSettled(store, callMoments(traces), now);
  return moment.live ? moment : { ...moment, at: Math.max(moment.at, settled) };
}
