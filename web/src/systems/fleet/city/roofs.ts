/** The things on the roofs of a block. */
import { perPlan } from "./drawn-plan";
import { at, type Point } from "./geometry";
import type { PropName } from "./prop-boxes";
import { modelOf } from "./sprites";
import { share } from "./stable";
import { themeOf } from "./themes";

export interface RoofThing {
  corner: keyof typeof CORNERS;
  name: PropName;
  at: Point;
}

/** The two free corners of a roof, in shares of its side. The character stands between them. */
const CORNERS = { left: { u: -0.33, v: 0.29 }, right: { u: 0.29, v: -0.33 } };
const ROOF = { seed: 21, both: 0.55, left: 0.78 };

/** One or two things on each roof, stable for the seat. Two neighbors start at other places. */
export const roofsOf = perPlan((plan): ReadonlyMap<string, readonly RoofThing[]> => {
  const { roofs } = themeOf(plan.computerId);
  return new Map(
    plan.seats.map((seat, index) => {
      const { side } = modelOf(seat.id, seat.at.level);
      const value = share(seat.id, ROOF.seed);
      const thing = (corner: RoofThing["corner"], step: number): RoofThing => {
        const { u, v } = CORNERS[corner];
        return { corner, name: roofs[(index + step) % roofs.length]!, at: at(u * side, v * side) };
      };
      return [
        seat.id,
        [
          ...(value < ROOF.left ? [thing("left", 0)] : []),
          ...(value < ROOF.both || value >= ROOF.left ? [thing("right", 3)] : []),
        ],
      ];
    })
  );
});
