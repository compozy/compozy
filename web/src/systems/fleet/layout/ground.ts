/** The ground of one place: blocks of seats on its grid, and how the grid becomes world pixels. */
import type { PlaceMetrics, PlacePlan, Seat } from "../contract";
import type { Cell } from "./block";
import type { Rect } from "./pack";

/** A block of seat cells on the grid of a place. Its corner never moves. */
export interface Region {
  id: string;
  leaderSeatId: string | null;
  u: number;
  v: number;
  cols: number;
  rows: number;
}

/** The seats of one place before they become a plan. */
export interface Ground {
  width: number;
  depth: number;
  regions: readonly Region[];
  seats: ReadonlyMap<string, Seat>;
}

/**
 * The side where a place grows when it has no free ground. A place with homes grows at the front,
 * where the children of its homes stand.
 */
export type GrowthSide = "u" | "v";

const CELL_CENTER = 0.5;
const WHOLE = 1e-6;

export function growthSide(place: Pick<PlacePlan, "width" | "depth" | "seats">): GrowthSide {
  if (place.seats.some(seat => seat.home)) return "v";
  return place.width <= place.depth ? "u" : "v";
}

/** The most that one new session can add to a side. */
export function growthStep(side: GrowthSide, metrics: PlaceMetrics): number {
  return metrics.seatPitch[side] + metrics.familyGap;
}

export function regionRect(region: Region, metrics: PlaceMetrics): Rect {
  return {
    x: region.u,
    y: region.v,
    width: region.cols * metrics.seatPitch.u,
    height: region.rows * metrics.seatPitch.v,
  };
}

export function cellPoint(region: Region, cell: Cell, metrics: PlaceMetrics) {
  return {
    u: region.u + (cell.col + CELL_CENTER) * metrics.seatPitch.u,
    v: region.v + (cell.row + CELL_CENTER) * metrics.seatPitch.v,
  };
}

export function cellOf(region: Region, seat: Seat, metrics: PlaceMetrics): Cell {
  return {
    col: Math.round((seat.at.u - region.u) / metrics.seatPitch.u - CELL_CENTER),
    row: Math.round((seat.at.v - region.v) / metrics.seatPitch.v - CELL_CENTER),
  };
}

/** The regions of an earlier plan, or null when that plan used another seat pitch. */
export function regionsOf(plan: PlacePlan, metrics: PlaceMetrics): Region[] | null {
  const regions = plan.families.map(family => ({
    id: family.id,
    leaderSeatId: family.leaderSeatId,
    u: family.area.u,
    v: family.area.v,
    cols: family.area.width / metrics.seatPitch.u,
    rows: family.area.depth / metrics.seatPitch.v,
  }));
  const isWhole = (value: number) => Math.abs(value - Math.round(value)) < WHOLE;
  if (!regions.every(region => isWhole(region.cols) && isWhole(region.rows))) return null;
  return regions.map(region => ({
    ...region,
    cols: Math.round(region.cols),
    rows: Math.round(region.rows),
  }));
}

/**
 * Pixels that a place of this size draws, from its grid origin. The four corners count at the
 * ground and at the height of a leader, so the box does not change when a session becomes one.
 */
export function placeBounds(width: number, depth: number, metrics: PlaceMetrics): Rect {
  let [left, top] = [Number.POSITIVE_INFINITY, Number.POSITIVE_INFINITY];
  let [right, bottom] = [Number.NEGATIVE_INFINITY, Number.NEGATIVE_INFINITY];
  for (const u of [0, width]) {
    for (const v of [0, depth]) {
      for (const level of [0, 1]) {
        const { x, y } = metrics.project({ u, v, level });
        left = Math.min(left, x);
        right = Math.max(right, x);
        top = Math.min(top, y);
        bottom = Math.max(bottom, y);
      }
    }
  }
  const { overflow } = metrics;
  return {
    x: left - overflow.left,
    y: top - overflow.top,
    width: right - left + overflow.left + overflow.right,
    height: bottom - top + overflow.top + overflow.bottom,
  };
}
