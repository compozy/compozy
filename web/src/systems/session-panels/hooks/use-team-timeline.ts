import { useState } from "react";

import { activityPeople } from "../lib/team-run/activity-people";
import { workCounts } from "../lib/team-run/activity-moment";
import { mostAtOnce } from "../lib/team-run/run-facts";
import { workingAt } from "../lib/team-run/team-moment";
import type { TeamRun, TeamTimeline } from "../lib/team-run/types";

/** Points of the curve. A run of any length gets the same number. */
const CURVE_STEPS = 96;

export interface UseTeamTimelineInput {
  run: TeamRun;
  timeline: TeamTimeline;
  now: number;
  /** The moment that is held when the view opens. */
  defaultMoment?: number;
}

/** The clock of the team timeline. The pointer shows a moment, and a press holds it. */
export function useTeamTimeline({ run, timeline, now, defaultMoment }: UseTeamTimelineInput) {
  const [held, setHeld] = useState<number | null>(defaultMoment ?? null);
  const [preview, setPreview] = useState<number | null>(null);
  const range = { from: timeline.from, to: Math.max(timeline.from + 1, run.endedAt ?? now) };
  const moment = preview ?? held;
  const lead = run.members.find(member => member.role === "lead")?.name;
  const { counts } = workCounts(
    timeline.spans,
    activityPeople(run, timeline.lanes),
    range,
    CURVE_STEPS
  );
  return {
    range,
    counts,
    most: mostAtOnce(timeline, lead),
    held,
    moment,
    /** The names at work at the shown moment. */
    working: moment === null ? [] : workingAt(timeline, moment, lead),
    seek: (at: number) => {
      setPreview(null);
      setHeld(at);
    },
    preview: setPreview,
    release: () => {
      setPreview(null);
      setHeld(null);
    },
  };
}
