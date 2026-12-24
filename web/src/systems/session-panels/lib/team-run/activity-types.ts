/** Types of the parts that only the Activity tab reads. */
import type { TeamLane, TeamMark, TeamSpan } from "./types";

/** One page of older entries. */
export interface TeamActivityPage {
  /** Time of the oldest entry of the page, or the start of the run when nothing is older. */
  from?: number;
  spans: readonly TeamSpan[];
  marks: readonly TeamMark[];
  lanes: readonly TeamLane[];
}
