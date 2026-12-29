/** The angle, the heights and the seat plan of an office, and small helpers to draw on its grid. */
import type { GridPoint } from "../contract";

export const HALF_WIDTH = 42;
export const HALF_HEIGHT = 23;
/** Pixels of one height step. The platform of a first leader is this high. */
export const LEVEL = 64;
export const WALL_HEIGHT = 96;
/** Grid cells. */
export const WALL_THICKNESS = 0.24;
export const SLAB = 15;
/** Half the side of a leader's platform, in grid cells. */
export const PLATFORM = 1.06;
export const SEAT_PITCH = 2.7;
export const MARGIN = 0.75;

export interface Point {
  x: number;
  y: number;
}

export function project({ u, v, level }: GridPoint): Point {
  return { x: (u - v) * HALF_WIDTH, y: (u + v) * HALF_HEIGHT - level * LEVEL };
}

/** A grid point, `up` pixels above the floor. */
export function at(u: number, v: number, up = 0): Point {
  return { x: (u - v) * HALF_WIDTH, y: (u + v) * HALF_HEIGHT - up };
}

export function polygon(...points: readonly Point[]): string {
  return points.map(({ x, y }) => `${x.toFixed(1)},${y.toFixed(1)}`).join(" ");
}

/** A flat rectangle on the grid. */
export function tile(u: number, v: number, width: number, depth: number, up = 0): string {
  return polygon(
    at(u, v, up),
    at(u + width, v, up),
    at(u + width, v + depth, up),
    at(u, v + depth, up)
  );
}

export function line(from: Point, to: Point): string {
  return `M${from.x.toFixed(1)} ${from.y.toFixed(1)}L${to.x.toFixed(1)} ${to.y.toFixed(1)}`;
}

const FNV_OFFSET = 2_166_136_261;
const FNV_PRIME = 16_777_619;
const MIX_A = 2_246_822_507;
const MIX_B = 3_266_489_909;

/** A number from an id. The same id gives the same furniture on every visit. */
export function hashOf(text: string): number {
  let hash = FNV_OFFSET;
  for (const letter of text) hash = Math.imul(hash ^ letter.charCodeAt(0), FNV_PRIME);
  // The last letters alone must change every bit, because ids often differ only there.
  hash = Math.imul(hash ^ (hash >>> 16), MIX_A);
  hash = Math.imul(hash ^ (hash >>> 13), MIX_B);
  return (hash ^ (hash >>> 16)) >>> 0;
}

export function pick<T>(options: readonly T[], id: string): T {
  return options[hashOf(id) % options.length]!;
}
