import { useSelector, useStore } from "@xstate/store-react";
import { useEffect } from "react";

import { useSecondClock } from "@/hooks/use-second-clock";

import type { TeamRun, TeamTabId, TeamTimeline } from "../lib/team-run/types";
import { teamClockLogic } from "../stores/team-clock-store";

/** The replay needs each second. The other tabs show lengths, so their charts stay still between. */
const STEP_MS: Record<TeamTabId, number> = {
  overview: 10_000,
  activity: 1_000,
  messages: 10_000,
  members: 10_000,
};

/**
 * The newest time that the program sent in the tab. A tab without its content is not new, and a range
 * without a turn does not follow the clock of the program.
 */
function newestTime(run: TeamRun, tab: TeamTabId): number | undefined {
  if (!run.tabs.some(({ id, status }) => id === tab && status === "ready")) return undefined;
  const timelines: Record<TeamTabId, TeamTimeline | undefined> = {
    overview: run.overview?.run,
    activity: run.activity?.timeline,
    messages: undefined,
    members: run.team?.run,
  };
  const timeline = timelines[tab];
  if (!timeline?.spans.some(span => span.kind === "work")) return undefined;
  return timeline.spans.reduce((end, span) => Math.max(end, span.to ?? 0), timeline.to);
}

/** How much later the clock of the program is than the clock of the browser. */
function useClockOffset(newest: number | undefined): number {
  const store = useStore(teamClockLogic);
  useEffect(() => {
    if (newest !== undefined) store.trigger.timeArrived({ newest, browser: Date.now() });
  }, [store, newest]);
  return useSelector(store, ({ context }) => context.offset);
}

/**
 * The live edge of a run, in the time of the program. It stops at the end of a finished run. The time
 * rounds up, so no entry of the run is later than it.
 */
export function useTeamNow(run: TeamRun, tab: TeamTabId): number {
  const open = run.state !== "finished";
  const clock = useSecondClock(open) + useClockOffset(open ? newestTime(run, tab) : undefined);
  if (!open && run.endedAt !== undefined) return run.endedAt;
  const step = STEP_MS[tab];
  return Math.ceil(clock / step) * step;
}
