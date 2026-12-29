/**
 * The numbers of the City style. The painted buildings were made for exactly these sizes, so a
 * change here needs new art. Level 0 is the roof of a small building: the street is lower.
 */
import type { GridPoint, PlaceMetrics, Seat } from "../contract";

export const HALF_WIDTH = 42;
export const HALF_HEIGHT = 23;
/** World pixels from the roof of a small building down to the street. */
export const SHOP_HEIGHT = 54;
/** World pixels that a first leader stands above the small buildings. */
const LEVEL = 92;
/** Side of a building in grid units. */
export const SHOP_SIDE = 1.8;
export const TOWER_SIDE = 2.1;
/** Radius of the round home of an always-on agent, in grid units. */
export const HOME_RADIUS = 1.1424;
/** Every home has this height, so the building never changes when its agent leads sessions. */
export const HOME_LEVEL = 0.44;
export const PARAPET = 7;
export const CURB = 13;
/** World pixels from the ground point of a seat down to its name. */
export const NAME_DROP = { leader: 16, child: 12, home: 42 };
/** Width of the street along the two front sides, in grid units. */
export const ROAD = 1.2;

/** Side of the lot that a seat covers, in grid units. */
export function sideOf({ home, kind }: Pick<Seat, "home" | "kind">): number {
  if (home) return HOME_RADIUS * 2;
  return kind === "leader" ? TOWER_SIDE : SHOP_SIDE;
}

export interface Point {
  x: number;
  y: number;
}

/** A rectangle on the grid. */
export interface Lot {
  u: number;
  v: number;
  width: number;
  depth: number;
}

/** Grid to pixels at a height above the small roofs. */
export function at(u: number, v: number, up = 0): Point {
  return { x: (u - v) * HALF_WIDTH, y: (u + v) * HALF_HEIGHT - up };
}

/** Grid to pixels on the pavement. */
export function onStreet(u: number, v: number, up = 0): Point {
  return at(u, v, up - SHOP_HEIGHT);
}

export function rise(level: number): number {
  return level * LEVEL;
}

export function project({ u, v, level }: GridPoint): Point {
  return at(u, v, rise(level));
}

const round = (value: number) => Math.round(value * 10) / 10;
export const xy = ({ x, y }: Point) => `${round(x)} ${round(y)}`;

export function lotPath({ u, v, width, depth }: Lot, up = 0): string {
  const corners = [
    onStreet(u, v, up),
    onStreet(u + width, v, up),
    onStreet(u + width, v + depth, up),
    onStreet(u, v + depth, up),
  ];
  return `M${corners.map(xy).join("L")}Z`;
}

/** A lot with round corners. The projection keeps a quadratic curve quadratic. */
export function roundLotPath({ u, v, width, depth }: Lot, radius: number, up = 0): string {
  const [right, front] = [u + width, v + depth];
  const p = (a: number, b: number) => xy(onStreet(a, b, up));
  return (
    `M${p(u + radius, v)}L${p(right - radius, v)}Q${p(right, v)} ${p(right, v + radius)}` +
    `L${p(right, front - radius)}Q${p(right, front)} ${p(right - radius, front)}` +
    `L${p(u + radius, front)}Q${p(u, front)} ${p(u, front - radius)}` +
    `L${p(u, v + radius)}Q${p(u, v)} ${p(u + radius, v)}Z`
  );
}

export function inset({ u, v, width, depth }: Lot, by: number): Lot {
  return { u: u + by, v: v + by, width: width - by * 2, depth: depth - by * 2 };
}

const PITCH = 2.5;
const MARGIN = 0.45;
const SIDE_AIR = 32;

export const metrics: PlaceMetrics = {
  seatPitch: { u: PITCH, v: PITCH },
  familyGap: 0.7,
  margin: MARGIN,
  minPlace: { width: PITCH * 2 + MARGIN * 2, depth: PITCH * 2 + MARGIN * 2 },
  maxChildren: 12,
  placeGap: 34,
  homeLevel: HOME_LEVEL,
  project,
  // The streets fade before they meet another place, so the gap between two places holds them. The
  // name of a computer is wider than a small block, and the air at the two sides holds its ends.
  overflow: { top: 60, right: SIDE_AIR, bottom: SHOP_HEIGHT + CURB + 8, left: SIDE_AIR },
};
