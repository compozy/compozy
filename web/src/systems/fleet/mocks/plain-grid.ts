/** The grid of the plain floor. */
import type { GridPoint } from "../contract";

const HALF_WIDTH = 42;
const HALF_HEIGHT = 23;
/** World pixels of one level. */
export const LEVEL = 64;
export const project = ({ u, v, level }: GridPoint) => ({
  x: (u - v) * HALF_WIDTH,
  y: (u + v) * HALF_HEIGHT - level * LEVEL,
});

export function corners(u: number, v: number, width: number, depth: number, level = 0) {
  return [
    project({ u, v, level }),
    project({ u: u + width, v, level }),
    project({ u: u + width, v: v + depth, level }),
    project({ u, v: v + depth, level }),
  ];
}
