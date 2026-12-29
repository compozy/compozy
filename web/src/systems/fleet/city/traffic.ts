/** The vehicles beside a block: some stand at the curb and one drives past. */
import type { DrawnPlan } from "./drawn-plan";
import { CURB, onStreet, ROAD, type Point } from "./geometry";
import type { PropName } from "./prop-boxes";
import { ENDS, LANE, lengthOf, roadBox, type Side } from "./streets";
import { pick, share } from "./stable";
import { themeOf } from "./themes";
import { turnName } from "./zone-kit";

export interface Parked {
  key: string;
  name: PropName;
  at: Point;
}

export interface Drive {
  name: PropName;
  from: Point;
  to: Point;
  seconds: number;
  /** Part of the loop that already ran, so two blocks never move together. */
  delay: number;
}

const SPACE = { step: 1.75, first: 1.7, crossing: 1.2, filled: 0.55 };
const SEEDS = { filled: 63, car: 27, side: 14, delay: 9 };
/** Grid units each second. */
const SPEED = { car: 0.62, tram: 0.42 };
/** The drive uses this part of the loop. The street is empty in the other part. */
const BUSY = 0.62;

function spot(plan: DrawnPlan, side: Side, along: number, lane: number): Point {
  const { u, v } = roadBox(plan, side, along, along, lane, lane);
  return onStreet(u, v, -CURB);
}

export function parkedOf(plan: DrawnPlan): readonly Parked[] {
  const { parked, traffic } = themeOf(plan.computerId);
  // The one that drives has a color of its own.
  const cars = parked.filter(name => name !== traffic);
  return (["v", "u"] as const).flatMap(side => {
    const spaces = Math.floor(
      (lengthOf(plan, side) - SPACE.first - SPACE.crossing) / SPACE.step + 1
    );
    return Array.from({ length: Math.max(0, spaces) }, (_, index) => index).flatMap(index => {
      const key = `${plan.computerId}:${side}:${index}`;
      if (share(key, SEEDS.filled) > SPACE.filled) return [];
      const name = pick(cars, key, SEEDS.car);
      return [
        {
          key,
          name: side === "u" ? name : turnName(name),
          at: spot(plan, side, SPACE.first + index * SPACE.step, LANE.parked),
        },
      ];
    });
  });
}

export function driveOf(plan: DrawnPlan): Drive {
  const { traffic } = themeOf(plan.computerId);
  const side: Side = share(plan.computerId, SEEDS.side) < 0.5 ? "u" : "v";
  const end = lengthOf(plan, side) + ROAD + ENDS.front;
  const speed = traffic.startsWith("tram") ? SPEED.tram : SPEED.car;
  const seconds = Math.round((end + ENDS.back) / speed / BUSY);
  return {
    name: side === "u" ? traffic : turnName(traffic),
    from: spot(plan, side, -ENDS.back, LANE.drive),
    to: spot(plan, side, end, LANE.drive),
    seconds,
    delay: Math.round(share(plan.computerId, SEEDS.delay) * seconds),
  };
}
