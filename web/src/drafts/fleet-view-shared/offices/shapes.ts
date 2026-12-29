/**
 * What a thing covers on the screen. A box on this grid has six sides, so four ranges describe it
 * exactly: `x`, `y`, and the two slanted directions of the grid. Two things touch when all four do.
 */
import { HALF_HEIGHT, HALF_WIDTH } from "./iso";

type Range = readonly [from: number, to: number];

export interface Shape {
  x: Range;
  y: Range;
  /** `y - x * SLOPE`: grows along v only. */
  s: Range;
  /** `y + x * SLOPE`: grows along u only. */
  t: Range;
}

/** How much a line along the grid falls for each pixel to the side. */
export const SLOPE = HALF_HEIGHT / HALF_WIDTH;
/** One grid cell along `s` or `t`. */
const CELL = HALF_HEIGHT * 2;

export type WallSide = "left" | "right";

export function overlaps(a: Shape, b: Shape): boolean {
  return (
    a.x[0] < b.x[1] &&
    b.x[0] < a.x[1] &&
    a.y[0] < b.y[1] &&
    b.y[0] < a.y[1] &&
    a.s[0] < b.s[1] &&
    b.s[0] < a.s[1] &&
    a.t[0] < b.t[1] &&
    b.t[0] < a.t[1]
  );
}

/** World pixels. A shape is about as wide as one column. */
const COLUMN = 90;

/** What is already covered. It looks only at the shapes near a new one, so a large office is fast. */
export class Cover {
  private readonly columns = new Map<number, Shape[]>();

  constructor(shapes: readonly Shape[]) {
    for (const shape of shapes) this.add(shape);
  }

  add(shape: Shape): void {
    const [from, to] = shape.x;
    for (let column = Math.floor(from / COLUMN); column * COLUMN < to; column += 1) {
      const shapes = this.columns.get(column);
      if (shapes) shapes.push(shape);
      else this.columns.set(column, [shape]);
    }
  }

  isClear(shape: Shape): boolean {
    const [from, to] = shape.x;
    for (let column = Math.floor(from / COLUMN); column * COLUMN < to; column += 1) {
      if (this.columns.get(column)?.some(other => overlaps(shape, other))) return false;
    }
    return true;
  }
}

/** An upright rectangle on the screen. World pixels. */
export function screenShape(left: number, top: number, right: number, bottom: number): Shape {
  return {
    x: [left, right],
    y: [top, bottom],
    s: [top - right * SLOPE, bottom - left * SLOPE],
    t: [top + left * SLOPE, bottom + right * SLOPE],
  };
}

export interface FloorBox {
  u: number;
  v: number;
  width: number;
  depth: number;
  /** World pixels above the floor. */
  height: number;
}

/** A box that stands on the floor, with `gap` grid cells around it. */
export function boxShape({ u, v, width, depth, height }: FloorBox, gap = 0): Shape {
  const [left, right] = [u - gap, u + width + gap];
  const [back, front] = [v - gap, v + depth + gap];
  return {
    x: [(left - front) * HALF_WIDTH, (right - back) * HALF_WIDTH],
    y: [(left + back) * HALF_HEIGHT - height, (right + front) * HALF_HEIGHT],
    s: [back * CELL - height, front * CELL],
    t: [left * CELL - height, right * CELL],
  };
}

export interface WallBox {
  side: WallSide;
  /** Grid cells from the back corner. */
  from: number;
  to: number;
  /** World pixels above the floor. */
  low: number;
  high: number;
}

/** A flat thing on one of the two walls. */
export function wallShape({ side, from, to, low, high }: WallBox): Shape {
  const along: Range = [from * CELL - high, to * CELL - low];
  const across: Range = [-high, -low];
  const y: Range = [from * HALF_HEIGHT - high, to * HALF_HEIGHT - low];
  return side === "left"
    ? { x: [-to * HALF_WIDTH, -from * HALF_WIDTH], y, s: along, t: across }
    : { x: [from * HALF_WIDTH, to * HALF_WIDTH], y, s: across, t: along };
}
