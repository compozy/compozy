/** The grid of an island: isometric, with the leader one hill above the children. */
import type { GridPoint, PlaceMetrics, PlacePlan } from "../contract";

export interface Point {
  x: number;
  y: number;
}

/** A rectangle on the grid. */
export interface Area {
  u: number;
  v: number;
  width: number;
  depth: number;
}

export const HALF_WIDTH = 42;
export const HALF_HEIGHT = 23;
/** Pixels between the meadow and the top of the hill of a first leader. */
export const HILL = 64;
/** The shore lies this much below the meadow. */
export const SHORE_DROP = 13;
/** Pixels from the shore down to the water. */
export const CLIFF = 34;
/** Pixels from the meadow down to the water. */
export const WATER_DROP = SHORE_DROP + CLIFF;

export function project({ u, v, level }: GridPoint): Point {
  return { x: (u - v) * HALF_WIDTH, y: (u + v) * HALF_HEIGHT - level * HILL };
}

export const onGround = (u: number, v: number): Point => project({ u, v, level: 0 });

export const SEAT_PITCH = 2.4;
/** Grid cells of land between the seats and the edge of the place. */
export const MARGIN = 1;

export const metrics: PlaceMetrics = {
  seatPitch: { u: SEAT_PITCH, v: SEAT_PITCH },
  familyGap: 0.9,
  margin: MARGIN,
  minPlace: { width: 6.2, depth: 6.2 },
  maxChildren: 12,
  // A home stands on the flat land, so nobody takes it for the hill of a leader.
  homeLevel: 0,
  placeGap: 26,
  project,
  overflow: { top: 56, right: 44, bottom: 72, left: 44 },
};

const EMPTY_GREEN = SEAT_PITCH * 1.5;

/** The raised land of each family. An island without sessions has one green in its middle. */
export function greensOf({ families, width, depth }: PlacePlan): readonly Area[] {
  if (families.length > 0) return families.map(({ area }) => area);
  return [
    {
      u: (width - EMPTY_GREEN) / 2,
      v: (depth - EMPTY_GREEN) / 2,
      width: EMPTY_GREEN,
      depth: EMPTY_GREEN,
    },
  ];
}
