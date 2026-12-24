import { useSecondClock } from "@/hooks/use-second-clock";

import type { TeamRun, TeamTabId } from "../lib/team-run/types";

/** The replay needs each second. The other tabs show lengths, so their charts stay still between. */
const STEP_MS: Record<TeamTabId, number> = {
  overview: 10_000,
  activity: 1_000,
  messages: 10_000,
  members: 10_000,
};

/**
 * The live edge of a run. It stops at the end of a finished run. The time rounds up, so no entry of
 * the run is later than it.
 */
export function useTeamNow(run: TeamRun, tab: TeamTabId): number {
  const clock = useSecondClock(run.state !== "finished");
  if (run.state === "finished" && run.endedAt !== undefined) return run.endedAt;
  const step = STEP_MS[tab];
  return Math.ceil(clock / step) * step;
}
