/**
 * Convex shapes on the world plane, and the ground that one shape blocks for another. A place is
 * a diamond on the screen, so its box is half empty. These shapes let a neighbor use that half.
 */
import type { Point } from "./curve";

/** Corners clockwise on the screen, from the highest one and the left one of two. */
export type Shape = readonly Point[];

const EMPTY = 1e-9;

/** Above zero when the way from `a` to `b` and on to `c` turns right on the screen. */
function turn(a: Point, b: Point, c: Point): number {
  return (b.x - a.x) * (c.y - b.y) - (b.y - a.y) * (c.x - b.x);
}

/** The convex outline around points. */
export function outlineOf(points: readonly Point[]): Shape {
  const sorted = [...points].sort((a, b) => a.y - b.y || a.x - b.x);
  const side = (list: readonly Point[]) => {
    const chain: Point[] = [];
    for (const point of list) {
      while (chain.length > 1 && turn(chain.at(-2)!, chain.at(-1)!, point) <= EMPTY) chain.pop();
      chain.push(point);
    }
    return chain.slice(0, -1);
  };
  const right = side(sorted);
  return [...right, ...side(sorted.reverse())];
}

export function boxShape(x: number, y: number, width: number, height: number): Shape {
  return [
    { x, y },
    { x: x + width, y },
    { x: x + width, y: y + height },
    { x, y: y + height },
  ];
}

/** The sum of two shapes: `a` with a copy of `b` around each of its points. */
function sumOf(a: Shape, b: Shape): Shape {
  const points: Point[] = [];
  const edge = (shape: Shape, index: number): Point => {
    const from = shape[index % shape.length]!;
    const to = shape[(index + 1) % shape.length]!;
    return { x: to.x - from.x, y: to.y - from.y };
  };
  let [i, j] = [0, 0];
  let at = { x: a[0]!.x + b[0]!.x, y: a[0]!.y + b[0]!.y };
  while (i < a.length || j < b.length) {
    points.push(at);
    const [step, other] = [edge(a, i), edge(b, j)];
    const cross = step.x * other.y - step.y * other.x;
    const takesA = j >= b.length || (i < a.length && cross >= -EMPTY);
    const takesB = i >= a.length || (j < b.length && cross <= EMPTY);
    at = {
      x: at.x + (takesA ? step.x : 0) + (takesB ? other.x : 0),
      y: at.y + (takesA ? step.y : 0) + (takesB ? other.y : 0),
    };
    if (takesA) i += 1;
    if (takesB) j += 1;
  }
  return points;
}

/** The shape with free pixels around it. */
export function padded(shape: Shape, gap: Point): Shape {
  return sumOf(shape, boxShape(-gap.x, -gap.y, gap.x * 2, gap.y * 2));
}

/** Every step of `moving` that makes it touch `fixed`. */
export function blockedSteps(fixed: Shape, moving: Shape): Shape {
  let lowest = 0;
  for (let index = 1; index < moving.length; index += 1) {
    const [point, best] = [moving[index]!, moving[lowest]!];
    const lower = point.y - best.y;
    // A flat side can lean by a rounding step.
    const isEnd = Math.abs(lower) < EMPTY ? point.x > best.x : lower > 0;
    if (isEnd) lowest = index;
  }
  const turned = moving.map((_, index) => {
    const { x, y } = moving[(lowest + index) % moving.length]!;
    return { x: -x, y: -y };
  });
  return sumOf(fixed, turned);
}

export type Span = readonly [top: number, bottom: number];

/** The part of the vertical line at `x` inside the shape, or null. */
export function spanAt(shape: Shape, x: number): Span | null {
  let top = Number.POSITIVE_INFINITY;
  let bottom = Number.NEGATIVE_INFINITY;
  for (let index = 0; index < shape.length; index += 1) {
    const a = shape[index]!;
    const b = shape[index + 1 === shape.length ? 0 : index + 1]!;
    if ((a.x < x && b.x < x) || (a.x > x && b.x > x)) continue;
    const isUpright = Math.abs(b.x - a.x) < EMPTY;
    const share = isUpright ? 0 : (x - a.x) / (b.x - a.x);
    const y = a.y + (b.y - a.y) * share;
    top = Math.min(top, y, isUpright ? b.y : y);
    bottom = Math.max(bottom, y, isUpright ? b.y : y);
  }
  return bottom - top > EMPTY ? [top, bottom] : null;
}

/** True when the point is inside the shape, not on its edge. */
export function holds(shape: Shape, { x, y }: Point): boolean {
  const span = spanAt(shape, x);
  return span !== null && y > span[0] && y < span[1];
}
