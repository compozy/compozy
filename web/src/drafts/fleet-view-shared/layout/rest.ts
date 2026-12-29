/** Homes at rest of one place, for the one mark that stands for them far away. */
import type { FleetSnapshot, PlaceMetrics, PlacePlan, Seat } from "../contract";
import { isAtRest, sessionById } from "../data/selectors";
import type { Point } from "./curve";
import { seatPoint } from "./links";

export interface RestMark {
  computerId: string;
  /** The homes that the mark stands for, in start order. */
  seatIds: readonly string[];
  /** World pixels of the home nearest to the middle of them, so the mark covers no other seat. */
  at: Point;
  count: number;
}

/** A mark for fewer homes says less than the home itself. */
const LEAST = 2;

/** The homes of a place whose agents rest. The others stay separate at every zoom. */
export function restingHomes(plan: PlacePlan, snapshot: FleetSnapshot): readonly Seat[] {
  return plan.seats.filter(seat => {
    const session = seat.home ? sessionById(snapshot, seat.sessionIds[0] ?? "") : null;
    return session !== null && isAtRest(snapshot, session);
  });
}

/** One mark for the resting homes of a place, or null when fewer than two agents rest there. */
export function restMark(
  plan: PlacePlan,
  snapshot: FleetSnapshot,
  metrics: PlaceMetrics
): RestMark | null {
  const seats = restingHomes(plan, snapshot);
  if (seats.length < LEAST) return null;
  const points = seats.map(seat => seatPoint(plan, seat, metrics));
  const middle = {
    x: points.reduce((sum, { x }) => sum + x, 0) / points.length,
    y: points.reduce((sum, { y }) => sum + y, 0) / points.length,
  };
  const far = ({ x, y }: Point) => Math.hypot(x - middle.x, y - middle.y);
  return {
    computerId: plan.computerId,
    seatIds: seats.map(seat => seat.id),
    at: points.reduce((best, point) => (far(point) < far(best) ? point : best)),
    count: seats.length,
  };
}
