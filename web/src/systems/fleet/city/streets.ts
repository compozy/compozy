/** The measures of the streets. */
import type { DrawnPlan } from "./drawn-plan";
import type { Lot } from "./geometry";

/** Grid units that a street goes past the back corner and past the crossing. */
export const ENDS = { back: 0.5, front: 1 };

/** The lane beside the parked cars: its middle and its dashes, in grid units from the curb. */
export const LANE = { parked: 0.29, drive: 0.9, line: 0.59 };

export type Side = "u" | "v";

/** A box along a street: `from` and `to` go along it, `low` and `high` go away from the curb. */
export function roadBox(
  { width, depth }: DrawnPlan,
  side: Side,
  from: number,
  to: number,
  low: number,
  high: number
): Lot {
  return side === "u"
    ? { u: from, v: depth + low, width: to - from, depth: high - low }
    : { u: width + low, v: from, width: high - low, depth: to - from };
}

export const lengthOf = ({ width, depth }: DrawnPlan, side: Side) => (side === "u" ? width : depth);
