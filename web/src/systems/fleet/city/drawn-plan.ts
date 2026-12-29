/**
 * The part of a plan that the City draws. The layout makes new plan objects for each change of the
 * fleet, and most of them draw the same block. Equal blocks share one object here, so the art of a
 * place renders again only when its plan really changes.
 */
import type { FamilyPlan, PlacePlan, Seat } from "../contract";

export type DrawnSeat = Omit<Seat, "sessionIds" | "familyId">;

export interface DrawnPlan extends Pick<PlacePlan, "computerId" | "width" | "depth"> {
  families: readonly Pick<FamilyPlan, "area">[];
  seats: readonly DrawnSeat[];
}

/** More blocks than the maps of some windows show at one time. */
const MOST_SHAPES = 64;

const drawnOf = new WeakMap<DrawnPlan, DrawnPlan>();
/** The block that was used last is at the end. */
const byShape = new Map<string, DrawnPlan>();

function shapeOf({ computerId, width, depth, families, seats }: DrawnPlan): string {
  return JSON.stringify([
    computerId,
    width,
    depth,
    families.map(({ area }) => [area.u, area.v, area.width, area.depth]),
    seats.map(({ id, kind, home, parentSeatId, at }) => [
      id,
      kind,
      home === true,
      parentSeatId,
      at.u,
      at.v,
      at.level,
    ]),
  ]);
}

/** The one object that stands for every plan with this drawing. */
export function drawnPlan(plan: DrawnPlan): DrawnPlan {
  const known = drawnOf.get(plan);
  if (known) return known;
  const shape = shapeOf(plan);
  const drawn = byShape.get(shape) ?? plan;
  byShape.delete(shape);
  byShape.set(shape, drawn);
  if (byShape.size > MOST_SHAPES) {
    const [oldest] = byShape.keys();
    if (oldest !== undefined) byShape.delete(oldest);
  }
  drawnOf.set(plan, drawn);
  return drawn;
}

/** Calculates a value one time for each drawing. */
export function perPlan<T>(make: (plan: DrawnPlan) => T): (plan: DrawnPlan) => T {
  const made = new WeakMap<DrawnPlan, { value: T }>();
  return plan => {
    const drawn = drawnPlan(plan);
    const known = made.get(drawn);
    if (known) return known.value;
    const value = make(drawn);
    made.set(drawn, { value });
    return value;
  };
}
